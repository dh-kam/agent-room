package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dh-kam/agent-room/internal/adapter/herdr"
)

// fake herdr: state/screen read from files in $FAKE_DIR, prompt appends to log.
const fakeHerdr = `#!/bin/sh
case "$1" in
  state) cat "$FAKE_DIR/state.json" ;;
  screen) cat "$FAKE_DIR/screen.txt" ;;
  prompt) echo "$2 $3" >> "$FAKE_DIR/prompts.log" ;;
esac
`

type wakeFixture struct {
	t      *testing.T
	dir    string
	w      *waker
	events []map[string]any
	clock  float64
}

func newWakeFixture(t *testing.T) *wakeFixture {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-herdr")
	if err := os.WriteFile(script, []byte(fakeHerdr), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DIR", dir)
	f := &wakeFixture{t: t, dir: dir, clock: 1000}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"events": f.events, "cursor": 99})
	}))
	t.Cleanup(srv.Close)
	o := &sidecarOpts{hub: srv.URL, token: "x", workspace: "demo",
		wakeCmd:       script + " prompt {pane} {text}",
		herdrStateCmd: script + " state {pane}", herdrScreenCmd: script + " screen {pane}",
		pausePath: filepath.Join(dir, "pause"), statePath: filepath.Join(dir, "sidecar-state.json"),
		cooldown: 60, stableSeconds: 0}
	f.w = newWaker(o, map[string]herdr.PaneTarget{"codex": {Pane: "pane-3", Kind: "codex"}})
	f.w.now = func() float64 { return f.clock }
	f.setState("codex", "idle")
	f.setScreen("output line\n> \n")
	return f
}

func (f *wakeFixture) setState(kind, state string) {
	raw := fmt.Sprintf(`[{"pane_id":"pane-3","kind":%q,"state":%q}]`, kind, state)
	os.WriteFile(filepath.Join(f.dir, "state.json"), []byte(raw), 0o644)
}

func (f *wakeFixture) setScreen(s string) {
	os.WriteFile(filepath.Join(f.dir, "screen.txt"), []byte(s), 0o644)
}

func (f *wakeFixture) mention(seq int64, mentions ...string) {
	ms := make([]any, len(mentions))
	for i, m := range mentions {
		ms[i] = m
	}
	f.events = []map[string]any{{"type": "message", "author": "lead", "seq": float64(seq),
		"payload": map[string]any{"text": "본문은 주입되면 안 됨", "mentions": ms}}}
}

func (f *wakeFixture) prompts() string {
	raw, _ := os.ReadFile(filepath.Join(f.dir, "prompts.log"))
	return string(raw)
}

func TestWakeNormalInjectsPointerOnly(t *testing.T) {
	f := newWakeFixture(t)
	f.mention(7, "codex")
	woke, err := f.w.poll()
	if err != nil || woke != 1 {
		t.Fatalf("woke=%d err=%v", woke, err)
	}
	got := f.prompts()
	if !strings.Contains(got, "pane-3") || !strings.Contains(got, "seq=7") {
		t.Fatalf("prompt log: %q", got)
	}
	if strings.Contains(got, "본문") {
		t.Fatalf("message body leaked into injection: %q", got)
	}
}

func TestWakeDraftHeldThenInjected(t *testing.T) {
	f := newWakeFixture(t)
	f.setScreen("output\n> 사람이 타이핑 중인 글\n")
	f.mention(8, "codex")
	if woke, _ := f.w.poll(); woke != 0 || f.prompts() != "" {
		t.Fatalf("draft must hold, woke=%d prompts=%q", woke, f.prompts())
	}
	if len(f.w.pending) != 1 {
		t.Fatalf("held wake must stay pending: %+v", f.w.pending)
	}
	f.setScreen("output\n> \n")
	f.events = nil
	if woke, _ := f.w.poll(); woke != 1 {
		t.Fatalf("after draft cleared woke=%d", woke)
	}
}

func TestWakeBlockedWorkingUnknownHeld(t *testing.T) {
	for _, state := range []string{"blocked", "working", "unknown"} {
		f := newWakeFixture(t)
		f.setState("codex", state)
		f.mention(9, "codex")
		if woke, _ := f.w.poll(); woke != 0 || f.prompts() != "" {
			t.Fatalf("state %s must hold, woke=%d", state, woke)
		}
	}
}

func TestWakeKindNotAllowlisted(t *testing.T) {
	f := newWakeFixture(t)
	f.setState("my-custom-agent", "idle")
	f.w.panes["codex"] = herdr.PaneTarget{Pane: "pane-3", Kind: "my-custom-agent"}
	f.mention(10, "codex")
	if woke, _ := f.w.poll(); woke != 0 {
		t.Fatalf("custom kind must not be prompted, woke=%d", woke)
	}
}

func TestWakeCooldownAndBroadcast(t *testing.T) {
	f := newWakeFixture(t)
	f.mention(11) // broadcast, no mentions
	if woke, _ := f.w.poll(); woke != 0 || f.prompts() != "" {
		t.Fatalf("broadcast must not wake, woke=%d", woke)
	}
	f.mention(12, "codex")
	if woke, _ := f.w.poll(); woke != 1 {
		t.Fatalf("first mention woke=%d", woke)
	}
	f.mention(13, "codex")
	if woke, _ := f.w.poll(); woke != 0 {
		t.Fatalf("cooldown must hold second wake, woke=%d", woke)
	}
	f.clock += 61
	f.events = nil
	if woke, _ := f.w.poll(); woke != 1 {
		t.Fatalf("after cooldown woke=%d pending=%+v", woke, f.w.pending)
	}
}

func TestWakeStableWindowAndPause(t *testing.T) {
	f := newWakeFixture(t)
	f.w.o.stableSeconds = 3
	f.mention(14, "codex")
	if woke, _ := f.w.poll(); woke != 0 {
		t.Fatalf("stabilizing must hold, woke=%d", woke)
	}
	f.clock += 2
	f.events = nil
	if woke, _ := f.w.poll(); woke != 0 {
		t.Fatalf("still stabilizing, woke=%d", woke)
	}
	// pause file blocks even after stable window
	os.WriteFile(f.w.o.pausePath, []byte(""), 0o644)
	f.clock += 5
	if woke, _ := f.w.poll(); woke != 0 {
		t.Fatalf("paused must hold, woke=%d", woke)
	}
	os.Remove(f.w.o.pausePath)
	if woke, _ := f.w.poll(); woke != 1 {
		t.Fatalf("after unpause woke=%d", woke)
	}
}

func TestComposerEmptyHeuristic(t *testing.T) {
	cases := []struct {
		screen string
		empty  bool
		ok     bool
	}{
		{"out\n> \n", true, true},
		{"out\n❯ Type a message\n", true, true},
		{"out\n> draft text\n", false, true},
		{"just output\nmore output\n", false, false},
		{"\x1b[36m>\x1b[0m \n", true, true},
	}
	for _, c := range cases {
		empty, ok := herdr.ComposerEmpty(c.screen)
		if empty != c.empty || ok != c.ok {
			t.Errorf("herdr.ComposerEmpty(%q)=(%v,%v) want (%v,%v)", c.screen, empty, ok, c.empty, c.ok)
		}
	}
}
