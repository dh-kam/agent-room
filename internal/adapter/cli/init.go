package cli

// init (batch 6): issue an agent token from the hub and print the MCP
// config snippet for the chosen CLI, so onboarding is one command.
// Local-only deployment for now; --hub just takes a base URL, so pointing
// at a hub on another machine later needs no code change.

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// mcpSnippet renders the config for one CLI via the snippet registry.
func mcpSnippet(cli, hubURL, token string) (string, error) {
	r, ok := snippetRenderers[cli]
	if !ok {
		return "", fmt.Errorf("unknown cli %q (claude|cursor|droid|codex|agy)", cli)
	}
	return r(strings.TrimRight(hubURL, "/")+"/mcp", token)
}

func RunInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	hubURL := fs.String("hub", "http://127.0.0.1:8787", "hub base URL")
	adminToken := fs.String("admin-token", os.Getenv("HUB_ADMIN_TOKEN"), "admin token (to issue agent token)")
	token := fs.String("token", "", "existing agent token (skip issuance)")
	agent := fs.String("agent", "", "agent name, e.g. codex")
	workspace := fs.String("workspace", "default", "workspace")
	role := fs.String("role", "agent", "agent|orchestrator")
	hostname, _ := os.Hostname()
	machine := fs.String("machine", hostname, "machine name bound to the token")
	cli := fs.String("cli", "claude", "claude|cursor|droid|codex|agy")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *agent == "" {
		return fmt.Errorf("--agent required")
	}
	agentToken := *token
	if agentToken == "" {
		if *adminToken == "" {
			return fmt.Errorf("--admin-token (or HUB_ADMIN_TOKEN) required to issue a token, or pass --token")
		}
		res, err := httpJSON("POST", strings.TrimRight(*hubURL, "/")+"/api/tokens", *adminToken,
			map[string]any{"agent": *agent, "workspace": *workspace,
				"role": *role, "machine": *machine})
		if err != nil {
			return fmt.Errorf("token issuance failed (is the hub running?): %w", err)
		}
		agentToken, _ = res["token"].(string)
		if agentToken == "" {
			return fmt.Errorf("hub returned no token: %v", res)
		}
	}
	snippet, err := mcpSnippet(*cli, *hubURL, agentToken)
	if err != nil {
		return err
	}
	fmt.Printf("# agent=%s workspace=%s role=%s machine=%s cli=%s\n", *agent, *workspace, *role, *machine, *cli)
	fmt.Println("# 토큰이 들어 있으니 이 스니펫은 비밀로 취급하세요.")
	fmt.Println(snippet)
	fmt.Printf("\n# sidecar (이 머신에서):\n# agent-room sidecar --hub %s --token <위 토큰> --workspace %s --machine %s --panes panes.json\n",
		strings.TrimRight(*hubURL, "/"), *workspace, *machine)
	return nil
}
