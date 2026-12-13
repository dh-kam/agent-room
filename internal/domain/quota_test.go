package domain

import (
	"testing"
	"time"
)

func TestParseAgentProfileUsage(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 5, 0, 0, time.UTC)
	entries, err := ParseAgentProfileUsage([]byte(UsageFixture), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("entries = %d: %v", len(entries), entries)
	}
	byPool := map[string]map[string]any{}
	for _, e := range entries {
		byPool[e["tool"].(string)+"/"+e["pool"].(string)] = e
	}
	codex5h := byPool["codex/5h"]
	if codex5h["percent"] != 42.0 || codex5h["remaining_percent"] != 58.0 || codex5h["state"] != "ok" {
		t.Fatalf("codex 5h = %v", codex5h)
	}
	if codex5h["reset_at"] != "2026-12-13T06:00:00Z" || codex5h["observed_at"] != "2026-12-13T00:00:00Z" {
		t.Fatalf("codex times = %v %v", codex5h["reset_at"], codex5h["observed_at"])
	}
	if byPool["codex/weekly"]["state"] != "exhausted" {
		t.Fatalf("weekly = %v", byPool["codex/weekly"])
	}
	if byPool["agy/5h"]["percent"] != 20.0 {
		t.Fatalf("agy group window = %v", byPool["agy/5h"])
	}
	cur := byPool["cursor/default"]
	if cur["state"] != "unknown" || cur["percent"] != nil || cur["remaining_percent"] != nil {
		t.Fatalf("unknown must not become exhausted: %v", cur)
	}
	// single-object form
	one, err := ParseAgentProfileUsage([]byte(`{"tool":"grok","profile":"work","status":"Active","primary_window":{"label":"daily","remaining_percent":25,"used_percent":75}}`), now)
	if err != nil || len(one) != 1 || one[0]["percent"] != 75.0 {
		t.Fatalf("single = %v %v", one, err)
	}
}
