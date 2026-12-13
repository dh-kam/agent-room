package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/dh-kam/agent-room/internal/adapter/herdr"
	"github.com/dh-kam/agent-room/internal/domain"
)

var (
	_ = json.Marshal
	_ = fmt.Sprint
	_ = os.Stderr
	_ = strings.TrimSpace
	_ = time.Now
	_ = herdr.Paused
	_ = domain.ParseAgentProfileUsage
)

func collectQuota(o *sidecarOpts) int {
	collector := NewCommandQuotaCollector(o.quotaCmd, herdr.SplitCmd, domain.ParseAgentProfileUsage)
	entries, err := collector.Collect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[quota] %v\n", err)
		return 0
	}
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, "[quota] no entries parsed; check output shape with doctor --quota")
		return 0
	}
	// Enqueue first, then flush: ordering vs older queued reports is kept,
	// and a hub outage leaves the report in the outbox for replay.
	rawEntries, _ := json.Marshal(entries)
	sum := sha256.Sum256(append([]byte(o.workspace+"|"+o.machine+"|"), rawEntries...))
	body := map[string]any{"workspace": o.workspace, "entries": entries,
		"machine": o.machine, "idempotency_key": "quota:" + hex.EncodeToString(sum[:])}
	ob := o.outbox()
	if _, err := ob.enqueue(outboxEntry{Key: body["idempotency_key"].(string),
		Kind: "quota", Path: "/api/quota", Body: body}); err != nil {
		fmt.Fprintf(os.Stderr, "[quota] outbox: %v\n", err)
		return 0
	}
	sent, err := o.flushOutbox()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[quota] hub unreachable, %d queued in outbox: %v\n", ob.len(), err)
		return 0
	}
	fmt.Printf("[quota] sent %d queued report(s), %d entries\n", sent, len(entries))
	return len(entries)
}
