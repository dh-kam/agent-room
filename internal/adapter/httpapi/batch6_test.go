package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func batch6Hub(t *testing.T) (string, map[string]string) {
	t.Helper()
	h, err := openTestHub(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	tokens := map[string]string{"admin": "test-admin"}
	for agent, machine := range map[string]string{
		"lead": "mac-1", "codex": "mac-1", "claude": "linux-2"} {
		role := "agent"
		if agent == "lead" {
			role = "orchestrator"
		}
		res := reqJSON(t, srv.URL, "/api/tokens", "test-admin", map[string]any{
			"agent": agent, "workspace": "demo", "role": role, "machine": machine})
		tokens[agent] = res["token"].(string)
		if res["machine"] != machine {
			t.Fatalf("token machine = %v", res)
		}
		// register in agents table
		mcpCall(t, srv.URL, tokens[agent], "sync", map[string]any{"after": 0})
	}
	return srv.URL, tokens
}

func msgTexts(syncRes map[string]any) []string {
	out := []string{}
	for _, e := range syncRes["events"].([]any) {
		m := e.(map[string]any)
		if m["type"] == "message" {
			out = append(out, m["payload"].(map[string]any)["text"].(string))
		}
	}
	return out
}

func TestDMBroadcastVisibilityAndReads(t *testing.T) {
	base, tok := batch6Hub(t)

	dm := mcpCall(t, base, tok["lead"], "post_message",
		map[string]any{"text": "비밀 DM", "to": "codex"})
	dmSeq := int64(dm["seq"].(float64))
	bc := mcpCall(t, base, tok["lead"], "post_message",
		map[string]any{"text": "전체 방송", "mentions": []any{"codex", "claude"}})
	bcSeq := int64(bc["seq"].(float64))

	// third party: broadcast only, DM invisible in events, status, attention
	claudeSync := mcpCall(t, base, tok["claude"], "sync", map[string]any{"after": 0})
	if got := msgTexts(claudeSync); len(got) != 1 || got[0] != "전체 방송" {
		t.Fatalf("claude messages = %v, want broadcast only", got)
	}
	if _, ok := claudeSync["message_status"].(map[string]any)[fmt.Sprint(dmSeq)]; ok {
		t.Fatal("DM leaked into third-party message_status")
	}
	for _, a := range claudeSync["attention"].([]any) {
		if strings.Contains(fmt.Sprint(a), "비밀") {
			t.Fatalf("DM leaked into attention: %v", a)
		}
	}
	// cursor advanced past hidden DM
	if int64(claudeSync["cursor"].(float64)) < bcSeq {
		t.Fatalf("cursor = %v", claudeSync["cursor"])
	}

	// recipient sees DM; sender and admin see everything
	codexSync := mcpCall(t, base, tok["codex"], "sync", map[string]any{"after": 0})
	if got := msgTexts(codexSync); len(got) != 2 {
		t.Fatalf("codex messages = %v", got)
	}
	adminSync := reqJSON(t, base, "/api/sync?workspace=demo&after=0", tok["admin"], nil)
	// reqJSON posts; use GET via sync tool with admin identity instead
	_ = adminSync
	adminMCP := mcpCall(t, base, tok["admin"], "sync", map[string]any{"after": 0})
	// admin workspace is *, so check via REST helper below
	_ = adminMCP
	req, _ := http.NewRequest("GET", base+"/api/sync?workspace=demo&after=0", nil)
	req.Header.Set("Authorization", "Bearer "+tok["admin"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var adminRes map[string]any
	json.NewDecoder(resp.Body).Decode(&adminRes)
	resp.Body.Close()
	if got := msgTexts(adminRes); len(got) != 2 {
		t.Fatalf("admin messages = %v, want DM+broadcast", got)
	}

	// reads: codex+claude synced broadcast; DM read by codex only.
	// lead syncs to observe.
	leadSync := mcpCall(t, base, tok["lead"], "sync", map[string]any{"after": 0})
	status := leadSync["message_status"].(map[string]any)
	dmSt := status[fmt.Sprint(dmSeq)].(map[string]any)
	if fmt.Sprint(dmSt["readers"]) != "[codex]" || len(dmSt["unreaders"].([]any)) != 0 {
		t.Fatalf("DM read status = %v", dmSt)
	}
	bcSt := status[fmt.Sprint(bcSeq)].(map[string]any)
	readers := fmt.Sprint(bcSt["readers"])
	if !strings.Contains(readers, "codex") || !strings.Contains(readers, "claude") {
		t.Fatalf("broadcast readers = %v", bcSt)
	}
	if len(bcSt["unreaders"].([]any)) != 0 {
		t.Fatalf("broadcast unreaders = %v", bcSt)
	}

	// machine shown on agent cards
	machines := map[string]string{}
	for _, a := range leadSync["agents"].([]any) {
		m := a.(map[string]any)
		machines[m["agent"].(string)] = fmt.Sprint(m["machine"])
	}
	if machines["lead"] != "mac-1" || machines["claude"] != "linux-2" {
		t.Fatalf("machines = %v", machines)
	}
}

func TestReactions(t *testing.T) {
	base, tok := batch6Hub(t)
	post := mcpCall(t, base, tok["lead"], "post_message",
		map[string]any{"text": "작업 시작해줘", "to": "codex"})
	seq := post["seq"].(float64)

	r1 := mcpCall(t, base, tok["codex"], "react",
		map[string]any{"seq": seq, "reaction": "🔄"})
	if r1["changed"] != true {
		t.Fatalf("react = %v", r1)
	}
	// duplicate prevented
	r2 := mcpCall(t, base, tok["codex"], "react",
		map[string]any{"seq": seq, "reaction": "🔄"})
	if r2["changed"] != false {
		t.Fatalf("duplicate react = %v", r2)
	}
	mcpCall(t, base, tok["codex"], "react", map[string]any{"seq": seq, "reaction": "✅"})
	// third party cannot react to (or see) the DM
	r3 := mcpCall(t, base, tok["claude"], "react",
		map[string]any{"seq": seq, "reaction": "👀"})
	if r3["error"] == nil {
		t.Fatalf("third-party DM react must fail: %v", r3)
	}

	leadSync := mcpCall(t, base, tok["lead"], "sync", map[string]any{"after": 0})
	st := leadSync["message_status"].(map[string]any)[fmt.Sprint(int64(seq))].(map[string]any)
	reactions := fmt.Sprint(st["reactions"])
	if !strings.Contains(reactions, "🔄") || !strings.Contains(reactions, "✅") ||
		!strings.Contains(reactions, "codex") {
		t.Fatalf("reactions = %v", st)
	}
	// reaction events also hidden from third party
	claudeSync := mcpCall(t, base, tok["claude"], "sync", map[string]any{"after": 0})
	for _, e := range claudeSync["events"].([]any) {
		if strings.HasPrefix(fmt.Sprint(e.(map[string]any)["type"]), "reaction") {
			t.Fatalf("DM reaction leaked: %v", e)
		}
	}
	// cancel
	r4 := mcpCall(t, base, tok["codex"], "react",
		map[string]any{"seq": seq, "reaction": "🔄", "remove": true})
	if r4["changed"] != true {
		t.Fatalf("remove react = %v", r4)
	}
	leadSync = mcpCall(t, base, tok["lead"], "sync", map[string]any{"after": 0})
	st = leadSync["message_status"].(map[string]any)[fmt.Sprint(int64(seq))].(map[string]any)
	if strings.Contains(fmt.Sprint(st["reactions"]), "🔄") {
		t.Fatalf("reaction not removed: %v", st)
	}
}

func TestQuotaAndWakeIdempotentReplay(t *testing.T) {
	base, tok := batch6Hub(t)
	body := map[string]any{"workspace": "demo", "machine": "mac-1",
		"idempotency_key": "quota:test1",
		"entries": []any{map[string]any{"tool": "codex", "profile": "default",
			"pool": "primary", "percent": 40.0, "remaining_percent": 60.0, "state": "ok"}}}
	first := reqJSON(t, base, "/api/quota", tok["codex"], body)
	second := reqJSON(t, base, "/api/quota", tok["codex"], body)
	if first["stored"] != float64(1) || second["duplicate"] != true {
		t.Fatalf("quota replay first=%v second=%v", first, second)
	}
	wake := map[string]any{"workspace": "demo", "agent": "codex", "seq": 3,
		"machine": "mac-1", "idempotency_key": "wake:demo:codex:3:injected"}
	w1 := reqJSON(t, base, "/api/wake", tok["codex"], wake)
	w2 := reqJSON(t, base, "/api/wake", tok["codex"], wake)
	if w1["duplicate"] != false || w2["duplicate"] != true || w1["seq"] != w2["seq"] {
		t.Fatalf("wake replay %v %v", w1, w2)
	}
}

func TestMachineMigrationOldDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// pre-batch-6 schema (no machine columns, no reads/reactions)
	_, err = db.Exec(`
CREATE TABLE tokens(hash TEXT PRIMARY KEY, agent TEXT NOT NULL, workspace TEXT NOT NULL,
  role TEXT NOT NULL, created REAL NOT NULL);
CREATE TABLE agents(agent TEXT NOT NULL, workspace TEXT NOT NULL, last_seen REAL NOT NULL,
  PRIMARY KEY(agent, workspace));
INSERT INTO agents VALUES('codex','demo',1);`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	h, err := openTestHub(path, "test-admin")
	if err != nil {
		t.Fatalf("open old db: %v", err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	res := reqJSON(t, srv.URL, "/api/tokens", "test-admin", map[string]any{
		"agent": "codex", "workspace": "demo", "machine": "mac-9"})
	mcpCall(t, srv.URL, res["token"].(string), "sync", map[string]any{"after": 0})
	syncRes := mcpCall(t, srv.URL, res["token"].(string), "sync", map[string]any{"after": 0})
	agents := syncRes["agents"].([]any)
	if len(agents) != 1 || agents[0].(map[string]any)["machine"] != "mac-9" {
		t.Fatalf("migrated agents = %v", agents)
	}
}
