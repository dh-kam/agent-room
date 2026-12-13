package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dh-kam/agent-room/internal/adapter/herdr"
)

func TestOutboxOrderDedupeAndReplay(t *testing.T) {
	ob := &outbox{path: filepath.Join(t.TempDir(), "outbox.jsonl")}
	for _, key := range []string{"quota:1", "wake:1", "quota:2"} {
		added, err := ob.enqueue(outboxEntry{Key: key, Kind: "quota", Path: "/api/quota",
			Body: map[string]any{"idempotency_key": key}})
		if err != nil || !added {
			t.Fatalf("enqueue %s added=%v err=%v", key, added, err)
		}
	}
	if added, _ := ob.enqueue(outboxEntry{Key: "quota:1", Kind: "quota",
		Path: "/api/quota", Body: map[string]any{}}); added {
		t.Fatal("duplicate key must not enqueue")
	}
	// hub down: nothing sent, order kept, attempts bumped
	sent, err := ob.flush(func(e outboxEntry) error { return errors.New("down") })
	if sent != 0 || err == nil || ob.len() != 3 {
		t.Fatalf("flush down sent=%d err=%v len=%d", sent, err, ob.len())
	}
	// partial failure keeps remaining order
	var order []string
	sent, err = ob.flush(func(e outboxEntry) error {
		order = append(order, e.Key)
		if e.Key == "wake:1" {
			return errors.New("flap")
		}
		return nil
	})
	if sent != 1 || ob.len() != 2 {
		t.Fatalf("partial sent=%d len=%d order=%v", sent, ob.len(), order)
	}
	order = nil
	sent, err = ob.flush(func(e outboxEntry) error {
		order = append(order, e.Key)
		return nil
	})
	if err != nil || sent != 2 || fmt.Sprint(order) != "[wake:1 quota:2]" || ob.len() != 0 {
		t.Fatalf("replay sent=%d order=%v len=%d err=%v", sent, order, ob.len(), err)
	}
}

func TestInitSnippets(t *testing.T) {
	for cli, want := range map[string]string{
		"claude": `"mcpServers"`, "cursor": `"url"`, "droid": `"headers"`,
		"codex": "[mcp_servers.messenger]", "agy": `"serverUrl"`,
	} {
		snippet, err := mcpSnippet(cli, "http://127.0.0.1:8787", "tok123")
		if err != nil || !strings.Contains(snippet, want) ||
			!strings.Contains(snippet, "tok123") ||
			!strings.Contains(snippet, "http://127.0.0.1:8787/mcp") {
			t.Fatalf("snippet %s = %q err=%v", cli, snippet, err)
		}
	}
	if _, err := mcpSnippet("nope", "http://x", "t"); err == nil {
		t.Fatal("unknown cli must error")
	}
	agy, _ := mcpSnippet("agy", "http://127.0.0.1:8787", "t")
	if !strings.Contains(agy, "추정") {
		t.Fatalf("agy snippet must mark estimate: %q", agy)
	}
}

// DM wakes only the recipient, even if mentions list names others.

func TestDMWakeRecipientOnly(t *testing.T) {
	f := newWakeFixture(t)
	f.w.panes["claude"] = herdr.PaneTarget{Pane: "pane-9", Kind: "claude"}
	f.events = []map[string]any{{"type": "message", "author": "lead", "seq": float64(21),
		"payload": map[string]any{"text": "dm", "to": "claude",
			"mentions": []any{"codex", "claude"}}}}
	if _, err := f.w.poll(); err != nil {
		t.Fatal(err)
	}
	if len(f.w.pending) != 0 && f.prompts() == "" {
		t.Fatalf("pending=%+v", f.w.pending)
	}
	if strings.Contains(f.prompts(), "pane-3") {
		t.Fatalf("DM woke non-recipient codex: %q", f.prompts())
	}
	if !strings.Contains(f.prompts(), "pane-9") {
		t.Fatalf("DM did not wake recipient: %q pending=%+v", f.prompts(), f.w.pending)
	}
}
