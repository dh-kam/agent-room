package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dh-kam/agent-room/internal/adapter/herdr"
)

func httpJSON(method, url, token string, body any) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	if resp.StatusCode >= 400 {
		return out, fmt.Errorf("hub %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	return out, nil
}

type sidecarOpts struct {
	hub, token, workspace, panesPath, wakeCmd, quotaCmd, statePath string
	herdrStateCmd, herdrScreenCmd, pausePath                       string
	machine, outboxPath                                            string
	noQuota, once                                                  bool
	cooldown, poll, quotaInterval, stableSeconds                   int
}

func (o *sidecarOpts) outbox() *outbox {
	path := o.outboxPath
	if path == "" {
		path = o.statePath + ".outbox.jsonl"
		if o.statePath == "" {
			path = "sidecar-outbox.jsonl"
		}
	}
	return &outbox{path: path}
}

// flushOutbox replays queued quota/wake reports in order.
func (o *sidecarOpts) flushOutbox() (int, error) {
	return o.outbox().flush(func(e outboxEntry) error {
		_, err := httpJSON("POST", o.hub+e.Path, o.token, e.Body)
		return err
	})
}

// reportWake queues a wake pointer for the hub (idempotent) and tries to
// send it immediately; offline it stays in the outbox.
func (o *sidecarOpts) reportWake(agent string, seq int64) {
	key := fmt.Sprintf("wake:%s:%s:%d:injected", o.workspace, agent, seq)
	body := map[string]any{"workspace": o.workspace, "agent": agent, "seq": seq,
		"status": "injected", "machine": o.machine, "idempotency_key": key}
	ob := o.outbox()
	if _, err := ob.enqueue(outboxEntry{Key: key, Kind: "wake", Path: "/api/wake", Body: body}); err != nil {
		fmt.Fprintf(os.Stderr, "[wake] outbox: %v\n", err)
		return
	}
	if _, err := o.flushOutbox(); err != nil {
		fmt.Fprintf(os.Stderr, "[wake] pointer queued in outbox (%d): %v\n", ob.len(), err)
	}
}

func RunSidecar(args []string) error {
	fs := flag.NewFlagSet("sidecar", flag.ContinueOnError)
	o := &sidecarOpts{}
	fs.StringVar(&o.hub, "hub", "http://127.0.0.1:8787", "hub base URL")
	fs.StringVar(&o.token, "token", os.Getenv("HUB_TOKEN"), "hub token")
	fs.StringVar(&o.workspace, "workspace", "default", "workspace")
	fs.StringVar(&o.panesPath, "panes", "", "JSON file: {agent: herdr_pane_id}")
	fs.StringVar(&o.wakeCmd, "wake-cmd", "", "herdr prompt template with {pane} and {text}; omit for dry-run")
	fs.StringVar(&o.herdrStateCmd, "herdr-state-cmd", "herdr agent list --json", "herdr state template with {pane}")
	fs.StringVar(&o.herdrScreenCmd, "herdr-screen-cmd", "herdr pane read {pane}", "herdr screen template with {pane}")
	fs.StringVar(&o.pausePath, "pause-file", "sidecar-pause", "while this file exists, no wakes are injected")
	fs.IntVar(&o.stableSeconds, "stable-seconds", 3, "idle/done must hold this long before injecting")
	fs.StringVar(&o.quotaCmd, "quota-cmd", "agent-profile usage --format json", "quota command")
	fs.BoolVar(&o.noQuota, "no-quota", false, "skip quota collection")
	fs.IntVar(&o.cooldown, "cooldown", 60, "per-agent wake cooldown seconds")
	fs.IntVar(&o.poll, "poll", 5, "poll interval seconds")
	fs.IntVar(&o.quotaInterval, "quota-interval", 300, "quota interval seconds")
	fs.StringVar(&o.statePath, "state", "sidecar-state.json", "state file")
	hostname, _ := os.Hostname()
	fs.StringVar(&o.machine, "machine", hostname, "machine name reported to hub")
	fs.StringVar(&o.outboxPath, "outbox", "", "offline outbox file (default: <state>.outbox.jsonl)")
	fs.BoolVar(&o.once, "once", false, "run once and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if o.token == "" {
		return fmt.Errorf("token required (--token or HUB_TOKEN)")
	}
	panes := map[string]herdr.PaneTarget{}
	if o.panesPath != "" {
		raw, err := os.ReadFile(o.panesPath)
		if err != nil {
			return err
		}
		var err2 error
		if panes, err2 = herdr.ParsePanes(raw); err2 != nil {
			return err2
		}
	}
	w := newWaker(o, panes)
	var lastQuota float64
	for {
		if sent, err := o.flushOutbox(); err == nil && sent > 0 {
			fmt.Printf("[outbox] replayed %d queued report(s)\n", sent)
		}
		if !o.noQuota && float64(time.Now().UnixNano())/1e9-lastQuota >= float64(o.quotaInterval) {
			collectQuota(o)
			lastQuota = float64(time.Now().UnixNano()) / 1e9
		}
		if _, err := w.poll(); err != nil {
			fmt.Fprintf(os.Stderr, "[wake] %v\n", err)
		}
		if o.once {
			break
		}
		time.Sleep(time.Duration(o.poll) * time.Second)
	}
	return nil
}
