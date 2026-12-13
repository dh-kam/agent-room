package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/dh-kam/agent-room/internal/adapter/herdr"
	"github.com/dh-kam/agent-room/internal/domain"
)

var (
	_ = json.Marshal
	_ = fmt.Sprint
	_ = os.Stderr
	_ = strings.TrimSpace
	_ = time.Now
	_ = herdr.Paused
	_ = domain.ParseAgentProfileUsage
)

type pendingWake struct {
	Agent string `json:"agent"`
	Seq   int64  `json:"seq"`
}

type waker struct {
	o        *sidecarOpts
	panes    map[string]herdr.PaneTarget
	herdr    herdr.HerdrRunner // nil = dry-run (no injection, no guard checks)
	cursor   int64
	lastWake map[string]float64
	pending  []pendingWake
	stable   map[string]float64 // agent -> first time seen idle/done
	now      func() float64
}

func newWaker(o *sidecarOpts, panes map[string]herdr.PaneTarget) *waker {
	w := &waker{o: o, panes: panes, lastWake: map[string]float64{},
		stable: map[string]float64{}, now: func() float64 { return float64(time.Now().UnixNano()) / 1e9 }}
	if o.wakeCmd != "" {
		w.herdr = &herdr.ExecHerdr{StateCmd: o.herdrStateCmd, ScreenCmd: o.herdrScreenCmd, PromptCmd: o.wakeCmd}
	}
	if raw, err := os.ReadFile(o.statePath); err == nil {
		var st struct {
			Cursor   int64              `json:"cursor"`
			LastWake map[string]float64 `json:"last_wake"`
			Pending  []pendingWake      `json:"pending"`
		}
		if json.Unmarshal(raw, &st) == nil {
			w.cursor = st.Cursor
			w.pending = st.Pending
			if st.LastWake != nil {
				w.lastWake = st.LastWake
			}
		}
	}
	return w
}

func (w *waker) save() {
	raw, _ := json.Marshal(map[string]any{"cursor": w.cursor, "last_wake": w.lastWake, "pending": w.pending})
	os.WriteFile(w.o.statePath, raw, 0o644)
}

// guard decides whether injecting into agent's pane is safe right now.
// Returns "" when safe, else the hold reason. Held wakes stay pending.
func (w *waker) guard(agent string) string {
	if herdr.Paused(w.o.pausePath) {
		return "paused"
	}
	target := w.panes[agent]
	kind, state, err := w.herdr.AgentState(target.Pane)
	if err != nil {
		return "state-unreadable: " + err.Error()
	}
	if kind == "" {
		kind = target.Kind
	}
	if kind == "" {
		kind = agent // fall back to the agent name as kind guess
	}
	if !herdr.BuiltinKinds[strings.ToLower(kind)] {
		return "kind-not-allowlisted: " + kind
	}
	if state != "idle" && state != "done" {
		delete(w.stable, agent)
		return "state-" + state
	}
	now := w.now()
	if since, ok := w.stable[agent]; !ok {
		w.stable[agent] = now
		if w.o.stableSeconds > 0 {
			return "stabilizing"
		}
	} else if now-since < float64(w.o.stableSeconds) {
		return "stabilizing"
	}
	screen, err := w.herdr.Screen(target.Pane)
	if err != nil {
		return "screen-unreadable: " + err.Error()
	}
	empty, ok := herdr.ComposerEmpty(screen)
	if !ok {
		return "composer-unknown"
	}
	if !empty {
		return "draft-present"
	}
	return ""
}

// attempt tries every pending wake once; returns how many injected.
func (w *waker) attempt() int {
	woke := 0
	keep := w.pending[:0]
	for _, p := range w.pending {
		if w.now()-w.lastWake[p.Agent] < float64(w.o.cooldown) {
			fmt.Printf("[wake] %s held (cooldown)\n", p.Agent)
			keep = append(keep, p)
			continue
		}
		// fixed template + id pointer only; message body never injected
		text := fmt.Sprintf("[messenger] 새 멘션이 있어요 (seq=%d). sync 도구로 확인해줘.", p.Seq)
		if w.herdr == nil {
			fmt.Printf("[wake:dry-run] %s pane=%s text=%q\n", p.Agent, w.panes[p.Agent].Pane, text)
		} else {
			if reason := w.guard(p.Agent); reason != "" {
				fmt.Printf("[wake] %s held (%s)\n", p.Agent, reason)
				keep = append(keep, p)
				continue
			}
			if err := w.herdr.Prompt(w.panes[p.Agent].Pane, text); err != nil {
				fmt.Printf("[wake] %s prompt failed: %v\n", p.Agent, err)
				keep = append(keep, p)
				continue
			}
			fmt.Printf("[wake] %s pane=%s injected\n", p.Agent, w.panes[p.Agent].Pane)
			w.o.reportWake(p.Agent, p.Seq)
		}
		w.lastWake[p.Agent] = w.now()
		delete(w.stable, p.Agent)
		woke++
	}
	w.pending = keep
	return woke
}

func (w *waker) poll() (int, error) {
	u := fmt.Sprintf("%s/api/sync?after=%d&workspace=%s", w.o.hub, w.cursor, url.QueryEscape(w.o.workspace))
	data, err := httpJSON("GET", u, w.o.token, nil)
	if err != nil {
		return 0, err
	}
	events, _ := data["events"].([]any)
	for _, ev := range events {
		e, _ := ev.(map[string]any)
		if e["type"] != "message" {
			continue
		}
		payload, _ := e["payload"].(map[string]any)
		mentions, _ := payload["mentions"].([]any)
		if to, _ := payload["to"].(string); to != "" {
			mentions = []any{to} // DM wakes the recipient only
		}
		// no mentions = broadcast: never wakes anyone
		for _, m := range mentions {
			agent := fmt.Sprint(m)
			if agent == fmt.Sprint(e["author"]) {
				continue
			}
			if _, ok := w.panes[agent]; !ok {
				continue
			}
			seq := int64(0)
			if v, ok := e["seq"].(float64); ok {
				seq = int64(v)
			}
			dup := false
			for _, p := range w.pending {
				if p.Agent == agent && p.Seq == seq {
					dup = true
				}
			}
			if !dup {
				w.pending = append(w.pending, pendingWake{Agent: agent, Seq: seq})
			}
		}
	}
	if v, ok := data["cursor"].(float64); ok {
		w.cursor = int64(v)
	}
	woke := w.attempt()
	w.save()
	return woke, nil
}
