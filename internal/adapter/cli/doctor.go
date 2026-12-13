package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var doctorCLIs = map[string][]string{
	"claude":        {"claude", "--version"},
	"agy":           {"agy", "--version"},
	"codex":         {"codex", "--version"},
	"droid":         {"droid", "--version"},
	"grok":          {"grok", "--version"},
	"cursor":        {"cursor-agent", "--version"},
	"herdr":         {"herdr", "--version"},
	"codexbar":      {"codexbar", "--version"},
	"agent-profile": {"agent-profile", "--help"},
}

var doctorConfigPaths = map[string][]string{
	"claude": {"~/.claude.json", "~/.claude/settings.json"},
	"codex":  {"~/.codex/config.toml"},
	"agy":    {"~/.gemini/settings.json", "~/.config/agy/mcp.json", "~/.agy/mcp.json"},
	"droid":  {"~/.factory/mcp.json", "~/.factory/settings.json"},
	"grok":   {"~/.grok/config.toml", "~/.grok/mcp.json"},
	"cursor": {"~/.cursor/mcp.json"},
	"herdr":  {"~/.config/herdr/config.toml"},
}

var secretRe = regexp.MustCompile(`(sk-[A-Za-z0-9_-]{8,}|ghp_[A-Za-z0-9]{8,}|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|Bearer\s+\S+)`)

func redact(s string) string { return secretRe.ReplaceAllString(s, "[redacted]") }

func doctorRun(cmd []string, timeout time.Duration) map[string]any {
	exe, err := exec.LookPath(cmd[0])
	if err != nil {
		return map[string]any{"found": false}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	var buf bytes.Buffer
	c.Stdout, c.Stderr = &buf, &buf
	runErr := c.Run()
	out := redact(strings.TrimSpace(buf.String()))
	if len(out) > 2000 {
		out = out[:2000]
	}
	res := map[string]any{"found": true, "path": exe, "output": out}
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			res["exit"] = ee.ExitCode()
		} else {
			res["error"] = runErr.Error()
		}
	} else {
		res["exit"] = 0
	}
	return res
}

func jsonShape(obj any, depth int) any {
	if depth > 3 {
		return fmt.Sprintf("%T", obj)
	}
	switch n := obj.(type) {
	case map[string]any:
		keys := make([]string, 0, len(n))
		for k := range n {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > 40 {
			keys = keys[:40]
		}
		out := map[string]any{}
		for _, k := range keys {
			out[k] = jsonShape(n[k], depth+1)
		}
		return out
	case []any:
		if len(n) == 0 {
			return []any{}
		}
		return []any{jsonShape(n[0], depth+1)}
	case string:
		return "str"
	case float64:
		return "float"
	case bool:
		return "bool"
	case nil:
		return "NoneType"
	}
	return fmt.Sprintf("%T", obj)
}

func quotaProbe(cmd []string) map[string]any {
	r := doctorRun(cmd, 30*time.Second)
	if r["found"] != true {
		return r
	}
	var parsed any
	if err := json.Unmarshal([]byte(r["output"].(string)), &parsed); err == nil {
		r["json_shape"] = jsonShape(parsed, 0)
		r["output"] = "[json parsed, values omitted]"
	} else if len(r["output"].(string)) > 500 {
		r["output"] = r["output"].(string)[:500]
	}
	return r
}

func RunDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	quota := fs.Bool("quota", false, "also run quota probes (agy/grok usage --json, codexbar, agent-profile)")
	stdout := fs.Bool("stdout", false, "print report to stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := map[string]any{
		"versions":     map[string]any{},
		"config_files": map[string]any{},
		"herdr":        map[string]any{},
		"env":          map[string]any{},
		"quota":        map[string]any{},
	}
	versions := report["versions"].(map[string]any)
	for name, cmd := range doctorCLIs {
		versions[name] = doctorRun(cmd, 15*time.Second)
	}
	configFiles := report["config_files"].(map[string]any)
	home, _ := os.UserHomeDir()
	for name, paths := range doctorConfigPaths {
		m := map[string]any{}
		for _, p := range paths {
			expanded := strings.Replace(p, "~", home, 1)
			_, err := os.Stat(expanded)
			m[p] = err == nil
		}
		configFiles[name] = m
	}
	if _, err := exec.LookPath("herdr"); err == nil {
		herdr := report["herdr"].(map[string]any)
		herdr["agent_list"] = doctorRun([]string{"herdr", "agent", "list", "--json"}, 15*time.Second)
		herdr["workspace_list"] = doctorRun([]string{"herdr", "workspace", "list", "--json"}, 15*time.Second)
	}
	env := report["env"].(map[string]any)
	for _, key := range []string{"HERDR_PANE_ID", "HERDR_WORKSPACE_ID", "HERDR_TAB_ID", "TERM_PROGRAM"} {
		if v := os.Getenv(key); v != "" {
			env[key] = v
		}
	}
	if *quota {
		q := report["quota"].(map[string]any)
		q["agy"] = quotaProbe([]string{"agy", "usage", "--json"})
		q["grok"] = quotaProbe([]string{"grok", "usage", "--json"})
		q["codexbar"] = quotaProbe([]string{"codexbar", "usage", "--format", "json"})
		q["agent-profile"] = quotaProbe([]string{"agent-profile", "usage", "--format", "json"})
	}
	raw, _ := json.MarshalIndent(report, "", "  ")
	if *stdout {
		fmt.Println(string(raw))
		return nil
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	if cwd, err := os.Getwd(); err == nil {
		dir = cwd
	}
	jsonPath := filepath.Join(dir, "doctor-report.json")
	mdPath := filepath.Join(dir, "doctor-report.md")
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		return err
	}
	names := make([]string, 0, len(versions))
	for n := range versions {
		names = append(names, n)
	}
	sort.Strings(names)
	var lines []string
	lines = append(lines, "# doctor report", "")
	for _, name := range names {
		v := versions[name].(map[string]any)
		out := "not found"
		if v["found"] == true {
			out = fmt.Sprint(v["output"])
		}
		lines = append(lines, fmt.Sprintf("- %s: %s", name, out))
	}
	if err := os.WriteFile(mdPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s and %s\n", jsonPath, mdPath)
	fmt.Println("review before sharing: values are redacted, quota values omitted")
	return nil
}
