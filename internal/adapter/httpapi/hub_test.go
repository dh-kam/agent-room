package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func reqJSON(t *testing.T, base, path, token string, body any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", base+path, bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func mcpCall(t *testing.T, base, token, name string, args map[string]any) map[string]any {
	t.Helper()
	d := reqJSON(t, base, "/mcp", token, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	result := d["result"].(map[string]any)
	content := result["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	out := map[string]any{}
	json.Unmarshal([]byte(text), &out)
	return out
}

func TestHubE2E(t *testing.T) {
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

	init := reqJSON(t, srv.URL, "/mcp", lead, map[string]any{
		"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": map[string]any{}})
	serverInfo := init["result"].(map[string]any)["serverInfo"].(map[string]any)
	if serverInfo["name"] != "agent-room" {
		t.Fatalf("serverInfo = %v", serverInfo)
	}

	task := mcpCall(t, srv.URL, lead, "create_task", map[string]any{
		"title": "로그인 버그 수정",
		"checklist": []any{
			map[string]any{"label": "재현"},
			map[string]any{"label": "수정"},
			map[string]any{"label": "테스트"},
		}})
	if task["status"] != "ready" {
		t.Fatalf("task = %v", task)
	}
	tid := task["task_id"].(string)

	claim := mcpCall(t, srv.URL, worker, "claim_task", map[string]any{"task_id": tid})
	if claim["status"] != "claimed" {
		t.Fatalf("claim = %v", claim)
	}

	post := mcpCall(t, srv.URL, lead, "post_message", map[string]any{
		"text": "@codex 이거 부탁해", "mentions": []any{"codex"}, "task_id": tid})
	if post["seq"] == nil {
		t.Fatalf("post = %v", post)
	}

	update := mcpCall(t, srv.URL, worker, "update_task", map[string]any{
		"task_id": tid, "status": "working",
		"checklist": []any{
			map[string]any{"label": "재현", "done": true},
			map[string]any{"label": "수정"},
			map[string]any{"label": "테스트"},
		}})
	if update["progress"] != float64(33) {
		t.Fatalf("update = %v, want progress 33", update)
	}

	syncRes := mcpCall(t, srv.URL, worker, "sync", map[string]any{"after": 0})
	events := syncRes["events"].([]any)
	wantTypes := []string{"task_created", "task_claimed", "message", "task_updated"}
	if len(events) != len(wantTypes) {
		t.Fatalf("events = %v", events)
	}
	for i, want := range wantTypes {
		if got := events[i].(map[string]any)["type"]; got != want {
			t.Fatalf("event %d type = %v, want %s", i, got, want)
		}
	}
	tasks := syncRes["tasks"].([]any)
	if tasks[0].(map[string]any)["status"] != "working" ||
		tasks[0].(map[string]any)["progress"] != float64(33) {
		t.Fatalf("tasks = %v", tasks)
	}
	if len(syncRes["agents"].([]any)) != 2 {
		t.Fatalf("agents = %v", syncRes["agents"])
	}

	bad := mcpCall(t, srv.URL, worker, "update_task", map[string]any{
		"task_id": tid, "status": "done"})
	if bad["error"] != "invalid transition working -> done" {
		t.Fatalf("bad transition = %v", bad)
	}

	// agent role creates draft, unauthorized rejected
	draft := mcpCall(t, srv.URL, worker, "create_task", map[string]any{"title": "제안"})
	if draft["status"] != "draft" {
		t.Fatalf("draft = %v", draft)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/sync", nil)
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 401 {
		t.Fatalf("unauthorized status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

// Batch 2 real-client fixes: MCP ping, protocol negotiation, GET 405,
// structuredContent, and UI escaping/workspace handling.
func TestMCPClientCompat(t *testing.T) {
	h, err := openTestHub(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()

	init := reqJSON(t, srv.URL, "/mcp", "test-admin", map[string]any{
		"jsonrpc": "2.0", "id": 0, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-06-18"}})
	if got := init["result"].(map[string]any)["protocolVersion"]; got != "2025-06-18" {
		t.Fatalf("protocolVersion = %v", got)
	}

	ping := reqJSON(t, srv.URL, "/mcp", "test-admin", map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "ping"})
	if _, ok := ping["result"]; !ok {
		t.Fatalf("ping = %v", ping)
	}

	req, _ := http.NewRequest("GET", srv.URL+"/mcp", nil)
	req.Header.Set("Authorization", "Bearer test-admin")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 405 {
		t.Fatalf("GET /mcp status = %d, want 405", resp.StatusCode)
	}
	resp.Body.Close()

	call := reqJSON(t, srv.URL, "/mcp", "test-admin", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "sync", "arguments": map[string]any{"after": 0}}})
	if _, ok := call["result"].(map[string]any)["structuredContent"]; !ok {
		t.Fatalf("structuredContent missing: %v", call)
	}

	resp2, _ := http.Get(srv.URL + "/")
	body, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	html := string(body)
	for _, want := range []string{"esc(t.title)", "encodeURIComponent($('ws').value)"} {
		found := false
		for i := 0; i+len(want) <= len(html); i++ {
			if html[i:i+len(want)] == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("UI missing %q", want)
		}
	}
}
