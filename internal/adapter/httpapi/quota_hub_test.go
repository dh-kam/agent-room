package httpapi

import (
	"net/http/httptest"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
	"path/filepath"
	"testing"
)

func TestQuotaHubStaleUnknown(t *testing.T) {
	h, store, err := openTestHubStore(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	entries, _ := domain.ParseAgentProfileUsage([]byte(domain.UsageFixture), time.Now())
	reqJSON(t, srv.URL, "/api/quota", "test-admin",
		map[string]any{"workspace": "demo", "entries": entries})
	// age one row past the stale threshold
	store.DB().Exec("UPDATE quotas SET updated=? WHERE tool='codex' AND pool='5h'", float64(time.Now().UnixNano())/1e9-3600)
	sync := reqJSON(t, srv.URL, "/api/sync?workspace=demo", "test-admin", nil)
	quotas := sync["quotas"].([]any)
	if len(quotas) != 4 {
		t.Fatalf("quotas = %v", quotas)
	}
	seen := map[string]map[string]any{}
	for _, q := range quotas {
		m := q.(map[string]any)
		seen[m["tool"].(string)+"/"+m["pool"].(string)] = m
	}
	if seen["codex/5h"]["stale"] != true || seen["codex/5h"]["state"] != "ok" {
		t.Fatalf("stale row = %v", seen["codex/5h"])
	}
	if seen["codex/weekly"]["state"] != "exhausted" || seen["codex/weekly"]["stale"] != false {
		t.Fatalf("exhausted row = %v", seen["codex/weekly"])
	}
	if seen["cursor/default"]["state"] != "unknown" || seen["cursor/default"]["percent"] != nil {
		t.Fatalf("unknown row = %v", seen["cursor/default"])
	}
}
