package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// OCP registries: adding a CLI snippet renderer or a quota collector is a
// registration, not an edit to existing switch/collect logic.

// SnippetRenderer renders one CLI's MCP config snippet.
type SnippetRenderer func(mcpURL, token string) (string, error)

var snippetRenderers = map[string]SnippetRenderer{}

// RegisterSnippet adds (or replaces) a CLI snippet renderer.
func RegisterSnippet(cli string, r SnippetRenderer) { snippetRenderers[cli] = r }

func jsonSnippet(key string) SnippetRenderer {
	return func(mcpURL, token string) (string, error) {
		cfg := map[string]any{"mcpServers": map[string]any{
			"messenger": map[string]any{
				key:       mcpURL,
				"headers": map[string]any{"Authorization": "Bearer " + token},
			}}}
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		return string(raw), nil
	}
}

func init() {
	for _, cli := range []string{"claude", "claude-code", "cursor", "droid", "factory"} {
		RegisterSnippet(cli, jsonSnippet("url"))
	}
	RegisterSnippet("codex", func(mcpURL, token string) (string, error) {
		return fmt.Sprintf("[mcp_servers.messenger]\nurl = %q\nhttp_headers = { Authorization = \"Bearer %s\" }",
			mcpURL, token), nil
	})
	agy := jsonSnippet("serverUrl")
	for _, cli := range []string{"agy", "antigravity"} {
		RegisterSnippet(cli, func(mcpURL, token string) (string, error) {
			s, err := agy(mcpURL, token)
			return s + "\n# 주의: agy serverUrl 키는 추정 — doctor 실측 후 확정", err
		})
	}
}

// QuotaCollector collects normalized quota entries from one source.
// Implementations are interchangeable (LSP): command-based agent-profile
// collector today, API-based collectors later without touching sidecar.
type QuotaCollector interface {
	Collect() ([]map[string]any, error)
}

type commandQuotaCollector struct{ command string }

func (c commandQuotaCollector) Collect() ([]map[string]any, error) {
	parts := strings.Fields(c.command)
	// Fields is only a fallback; caller passes pre-split via quotaCmdFor.
	_ = parts
	return nil, fmt.Errorf("use NewCommandQuotaCollector")
}

// NewCommandQuotaCollector runs a usage command and parses its JSON with
// the registered parser (default: agent-profile usage schema).
func NewCommandQuotaCollector(command string, split func(string) []string,
	parse func([]byte, time.Time) ([]map[string]any, error)) QuotaCollector {
	return &cmdCollector{command: command, split: split, parse: parse}
}

type cmdCollector struct {
	command string
	split   func(string) []string
	parse   func([]byte, time.Time) ([]map[string]any, error)
}

func (c *cmdCollector) Collect() ([]map[string]any, error) {
	argv := c.split(c.command)
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty quota command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("quota command failed: %v %s", err, msg)
	}
	return c.parse(stdout.Bytes(), time.Now())
}
