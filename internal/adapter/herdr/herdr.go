package herdr

import (
	"encoding/json"

	"fmt"
	"github.com/dh-kam/agent-room/internal/domain"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// herdr bridge guard (batch 3).
//
// Spike facts driving this: `herdr agent.prompt` is the wake path, the socket
// is unauthenticated (never expose over TCP), herdr itself only blocks
// injection into blocked panes, there is NO draft protection (a pointer
// appended to text a human is typing gets submitted with it), state detection
// is screen-scraping (false negatives + propagation delay), and only built-in
// agent kinds can be prompted (custom self-registered agents cannot).
//
// So the sidecar only injects when every guard passes, and holds + retries
// otherwise. The exact herdr CLI shape is unconfirmed until Kam's doctor
// report, so command execution sits behind HerdrRunner with configurable
// templates and is e2e-tested against a fake herdr script.

// Built-in herdr agent kinds that accept prompt injection (allowlist).
var BuiltinKinds = map[string]bool{
	"claude": true, "claude-code": true, "codex": true, "agy": true,
	"antigravity": true, "droid": true, "factory": true, "grok": true,
	"cursor": true, "cursor-agent": true, "muse": true, "opencode": true,
	"pi": true, "amp": true, "hermes": true, "copilot": true, "kimi": true,
	"devin": true, "aider": true, "gemini": true, "qwen": true,
}

type PaneTarget struct {
	Pane string `json:"pane"`
	Kind string `json:"kind,omitempty"` // optional; state command may report it
}

// panes file: {"agent":"pane-1"} or {"agent":{"pane":"pane-1","kind":"codex"}}
func ParsePanes(raw []byte) (map[string]PaneTarget, error) {
	var mixed map[string]json.RawMessage
	if err := json.Unmarshal(raw, &mixed); err != nil {
		return nil, err
	}
	out := map[string]PaneTarget{}
	for agent, v := range mixed {
		var s string
		if json.Unmarshal(v, &s) == nil {
			out[agent] = PaneTarget{Pane: s}
			continue
		}
		var t PaneTarget
		if err := json.Unmarshal(v, &t); err != nil || t.Pane == "" {
			return nil, fmt.Errorf("panes[%q]: want pane id string or {pane,kind}", agent)
		}
		out[agent] = t
	}
	return out, nil
}

// HerdrRunner abstracts every herdr invocation so tests can fake it.
type HerdrRunner interface {
	// AgentState returns detected kind and state (idle|working|blocked|done|unknown|...)
	AgentState(pane string) (kind, state string, err error)
	// Screen returns visible pane text (for empty-composer check).
	Screen(pane string) (string, error)
	// Prompt injects the fixed pointer text.
	Prompt(pane, text string) error
}

type ExecHerdr struct {
	StateCmd  string // template with {pane}
	ScreenCmd string // template with {pane}
	PromptCmd string // template with {pane} and {text}
}

func runTemplate(tmpl string, subs map[string]string) (string, error) {
	parts := SplitCmd(tmpl)
	if len(parts) == 0 {
		return "", fmt.Errorf("empty command template")
	}
	for i, p := range parts {
		for k, v := range subs {
			p = strings.ReplaceAll(p, "{"+k+"}", v)
		}
		parts[i] = p
	}
	out, err := exec.Command(parts[0], parts[1:]...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s: %w", parts[0], err)
	}
	return string(out), nil
}

func (h *ExecHerdr) AgentState(pane string) (string, string, error) {
	out, err := runTemplate(h.StateCmd, map[string]string{"pane": pane})
	if err != nil {
		return "", "", err
	}
	return parseAgentState(out, pane)
}

func (h *ExecHerdr) Screen(pane string) (string, error) {
	return runTemplate(h.ScreenCmd, map[string]string{"pane": pane})
}

func (h *ExecHerdr) Prompt(pane, text string) error {
	_, err := runTemplate(h.PromptCmd, map[string]string{"pane": pane, "text": text})
	return err
}

// parseAgentState tolerates JSON (object or list, nested) and plain text,
// since the real herdr output shape is not yet confirmed.
func parseAgentState(out, pane string) (string, string, error) {
	var parsed any
	if json.Unmarshal([]byte(out), &parsed) == nil {
		if kind, state, ok := findState(parsed, pane); ok {
			return kind, state, nil
		}
		return "", "", fmt.Errorf("state not found in herdr JSON output")
	}
	// plain text fallback: first known state word wins
	lower := strings.ToLower(out)
	for _, s := range []string{"blocked", "working", "idle", "done", "unknown"} {
		if strings.Contains(lower, s) {
			return "", s, nil
		}
	}
	return "", "", fmt.Errorf("unparseable herdr state output")
}

func findState(node any, pane string) (string, string, bool) {
	switch n := node.(type) {
	case []any:
		// prefer the entry matching our pane, else first with a state
		var fk, fs string
		var found bool
		for _, item := range n {
			k, s, ok := findState(item, pane)
			if !ok {
				continue
			}
			if m, isMap := item.(map[string]any); isMap && paneOf(m) == pane {
				return k, s, true
			}
			if !found {
				fk, fs, found = k, s, true
			}
		}
		return fk, fs, found
	case map[string]any:
		state := domain.StrField(n, "agent_status")
		if state == "" {
			state = domain.StrField(n, "state")
		}
		if state == "" {
			state = domain.StrField(n, "status")
		}
		if state != "" {
			kind := domain.StrField(n, "kind")
			if kind == "" {
				kind = domain.StrField(n, "agent")
			}
			if kind == "" {
				kind = domain.StrField(n, "type")
			}
			return kind, strings.ToLower(state), true
		}
		for _, v := range n {
			if k, s, ok := findState(v, pane); ok {
				return k, s, true
			}
		}
	}
	return "", "", false
}

func paneOf(m map[string]any) string {
	for _, k := range []string{"pane", "pane_id", "id"} {
		if v := domain.StrField(m, k); v != "" {
			return v
		}
	}
	return ""
}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// ComposerEmpty reports whether the pane's input line looks empty.
// Heuristic: find the last prompt-looking line (> ❯ › » or │ >) among the
// final lines; empty means nothing but the marker / placeholder after it.
// Returns ok=false when no prompt line is found (cannot judge -> hold).
func ComposerEmpty(screen string) (empty bool, ok bool) {
	screen = ansiRE.ReplaceAllString(screen, "")
	lines := strings.Split(screen, "\n")
	// scan from bottom, skipping blank lines and box-drawing borders
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-15; i-- {
		line := strings.TrimRight(lines[i], " \t│┃|")
		trimmed := strings.TrimSpace(strings.TrimLeft(line, " │┃|╭╰─"))
		if trimmed == "" {
			continue
		}
		for _, marker := range []string{">", "❯", "›", "»", "❱"} {
			if strings.HasPrefix(trimmed, marker) {
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, marker))
				return rest == "" || isPlaceholder(rest), true
			}
		}
		// a non-empty, non-prompt line near the bottom: could be draft
		// continuation or output; keep scanning a bit for the prompt line
	}
	return false, false
}

func isPlaceholder(s string) bool {
	lower := strings.ToLower(s)
	for _, p := range []string{"type a message", "ask anything", "message", "prompt",
		"메시지를 입력", "입력하세요", "try \"", "try '"} {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func Paused(pausePath string) bool {
	if pausePath == "" {
		return false
	}
	_, err := os.Stat(pausePath)
	return err == nil
}

// SplitCmd splits a command template respecting quotes.
func SplitCmd(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
