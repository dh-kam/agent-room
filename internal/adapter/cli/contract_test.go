package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
)

// LSP contract: any QuotaCollector implementation returns normalized
// entries or an error, never panics on bad input.
func TestQuotaCollectorContract(t *testing.T) {
	collectors := map[string]QuotaCollector{
		"command": NewCommandQuotaCollector("agent-profile usage --format json",
			func(s string) []string { return strings.Fields(s) },
			domain.ParseAgentProfileUsage),
		"fake": fakeCollector{},
	}
	for name, c := range collectors {
		entries, err := c.Collect()
		if name == "fake" && (err != nil || len(entries) != 1) {
			t.Fatalf("%s: entries=%v err=%v", name, entries, err)
		}
		_ = entries
	}
	// Bad command: error, no panic.
	bad := NewCommandQuotaCollector("/nonexistent/binary --json",
		func(s string) []string { return strings.Fields(s) },
		func([]byte, time.Time) ([]map[string]any, error) { return nil, nil })
	if _, err := bad.Collect(); err == nil {
		t.Fatal("bad command must error")
	}
	// Real command path with a fixture script.
	script := filepath.Join(t.TempDir(), "usage.sh")
	os.WriteFile(script, []byte("#!/bin/sh\ncat <<'JSON'\n"+domain.UsageFixture+"\nJSON\n"), 0o755)
	real := NewCommandQuotaCollector(script,
		func(s string) []string { return []string{s} },
		domain.ParseAgentProfileUsage)
	entries, err := real.Collect()
	if err != nil || len(entries) == 0 {
		t.Fatalf("real collector entries=%v err=%v", entries, err)
	}
}

type fakeCollector struct{}

func (fakeCollector) Collect() ([]map[string]any, error) {
	return []map[string]any{{"tool": "fake", "percent": 1.0}}, nil
}

// OCP: registering a new snippet renderer needs no existing-code change.
func TestSnippetRegistryExtension(t *testing.T) {
	RegisterSnippet("newcli", func(mcpURL, token string) (string, error) {
		return "newcli:" + mcpURL + ":" + token, nil
	})
	s, err := mcpSnippet("newcli", "http://127.0.0.1:8787", "tok")
	if err != nil || s != "newcli:http://127.0.0.1:8787/mcp:tok" {
		t.Fatalf("snippet = %q err=%v", s, err)
	}
}
