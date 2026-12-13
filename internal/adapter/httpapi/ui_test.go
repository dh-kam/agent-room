package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// Batch 5: Attention Inbox aggregation, board summary, web message/task paths.
func TestAttentionAndBoard(t *testing.T) {
	h, err := openTestHub(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()

	lead := reqJSON(t, srv.URL, "/api/tokens", "test-admin",
		map[string]any{"agent": "lead", "workspace": "demo", "role": "orchestrator"})["token"].(string)
	worker := reqJSON(t, srv.URL, "/api/tokens", "test-admin",
		map[string]any{"agent": "codex", "workspace": "demo"})["token"].(string)

	// draft proposal (approval), blocked task, mention of lead, low quota
	mcpCall(t, srv.URL, worker, "create_task", map[string]any{"title": "제안 작업"})
	task := mcpCall(t, srv.URL, lead, "create_task", map[string]any{"title": "막힌 작업"})
	tid := task["task_id"].(string)
	mcpCall(t, srv.URL, worker, "claim_task", map[string]any{"task_id": tid})
	mcpCall(t, srv.URL, worker, "update_task", map[string]any{"task_id": tid, "status": "blocked"})
	mcpCall(t, srv.URL, worker, "post_message", map[string]any{
		"text": "@lead 결정 필요해요", "mentions": []any{"lead"}, "task_id": tid})
	reqJSON(t, srv.URL, "/api/quota", "test-admin", map[string]any{
		"workspace": "demo", "entries": []any{
			map[string]any{"tool": "codex", "profile": "default", "pool": "weekly",
				"percent": 92.0, "remaining_percent": 8.0, "state": "ok"},
			map[string]any{"tool": "droid", "profile": "default", "pool": "default",
				"state": "unknown"},
		}})

	syncRes := mcpCall(t, srv.URL, lead, "sync", map[string]any{"after": 0})
	kinds := map[string]bool{}
	for _, item := range syncRes["attention"].([]any) {
		kinds[item.(map[string]any)["kind"].(string)] = true
	}
	for _, want := range []string{"mention", "approval", "blocked", "quota_low"} {
		if !kinds[want] {
			t.Fatalf("attention missing %s: %v", want, syncRes["attention"])
		}
	}
	if kinds["quota_exhausted"] {
		t.Fatalf("unknown quota must not become exhausted: %v", syncRes["attention"])
	}
	board := syncRes["board"].(map[string]any)
	counts := board["counts"].(map[string]any)
	if counts["draft"] != float64(1) || counts["blocked"] != float64(1) {
		t.Fatalf("board counts = %v", counts)
	}
	// existing contract fields still present
	for _, field := range []string{"events", "tasks", "agents", "quotas", "cursor"} {
		if _, ok := syncRes[field]; !ok {
			t.Fatalf("sync missing %s", field)
		}
	}
	// agent card enrichment
	found := false
	for _, a := range syncRes["agents"].([]any) {
		agent := a.(map[string]any)
		if agent["agent"] == "codex" && len(agent["task_ids"].([]any)) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("agent enrichment missing: %v", syncRes["agents"])
	}

	// web paths: admin posts a message and moves the blocked task
	post := reqJSON(t, srv.URL, "/api/post", "test-admin", map[string]any{
		"workspace": "demo", "text": "@codex 재개해줘", "mentions": []any{"codex"}})
	if post["seq"] == nil {
		t.Fatalf("web post = %v", post)
	}
	upd := reqJSON(t, srv.URL, "/api/task", "test-admin", map[string]any{
		"workspace": "demo", "action": "update", "task_id": tid, "status": "working"})
	if upd["status"] != "working" {
		t.Fatalf("web task update = %v", upd)
	}
	created := reqJSON(t, srv.URL, "/api/task", "test-admin", map[string]any{
		"workspace": "demo", "action": "create", "title": "웹에서 만든 작업"})
	if created["status"] != "ready" {
		t.Fatalf("web task create = %v", created)
	}
	// input_required is a valid stop from working
	ir := reqJSON(t, srv.URL, "/api/task", "test-admin", map[string]any{
		"workspace": "demo", "action": "update", "task_id": tid, "status": "input_required"})
	if ir["status"] != "input_required" {
		t.Fatalf("input_required = %v", ir)
	}
}

func TestUIServed(t *testing.T) {
	h, err := openTestHub(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	html := string(raw)
	for _, want := range []string{"Attention Inbox", "작업 보드", "단체방",
		"esc(a.title)", "esc(t.title)", "localStorage.token", "/api/task", "/api/post"} {
		if !strings.Contains(html, want) {
			t.Fatalf("UI missing %q", want)
		}
	}
	if strings.Contains(html, "prompt(") {
		t.Fatal("UI still uses prompt() for token/workspace")
	}
}
