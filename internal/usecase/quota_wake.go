package usecase

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
)

var (
	_ = sql.ErrNoRows
	_ = json.Marshal
	_ = fmt.Sprint
	_ = math.Round
	_ = time.Now
	_ = domain.StrField
)

func (s *Service) DoQuota(id *domain.Identity, body map[string]any) map[string]any {
	entries, _ := body["entries"].([]any)
	ws := id.Workspace
	if id.Role == "admin" {
		if v := domain.StrField(body, "workspace"); v != "" {
			ws = v
		}
	}
	machine := domain.StrField(body, "machine")
	if machine == "" {
		machine = id.Machine
	}
	var idem *string
	if v := domain.StrField(body, "idempotency_key"); v != "" {
		idem = &v
		seq, dup, err := s.appendEventDup(ws, "quota_updated", id.Agent, "agent",
			map[string]any{"count": len(entries), "machine": machine}, idem)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		if dup {
			return map[string]any{"stored": 0, "duplicate": true, "seq": seq, "workspace": ws}
		}
	}
	s.mu.Lock()
	for _, e := range entries {
		m, _ := e.(map[string]any)
		detail, _ := json.Marshal(domain.BodyOr(m, "detail", map[string]any{}))
		tool := fmt.Sprint(domain.BodyOr(m, "tool", "unknown"))
		profile := fmt.Sprint(domain.BodyOr(m, "profile", "default"))
		pool := fmt.Sprint(domain.BodyOr(m, "pool", "default"))
		state := fmt.Sprint(domain.BodyOr(m, "state", "unknown"))
		if m["percent"] == nil {
			state = "unknown" // unknown never becomes exhausted
		}
		s.store.DB().Exec(`INSERT INTO quotas(workspace,tool,profile,pool,account,percent,remaining_percent,reset_at,state,observed_at,detail,updated,machine)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(workspace,tool,profile,pool) DO UPDATE SET account=excluded.account,
			percent=excluded.percent, remaining_percent=excluded.remaining_percent,
			reset_at=excluded.reset_at, state=excluded.state, observed_at=excluded.observed_at,
			detail=excluded.detail, updated=excluded.updated,
			machine=CASE WHEN excluded.machine<>'' THEN excluded.machine ELSE quotas.machine END`,
			ws, tool, profile, pool, fmt.Sprint(domain.BodyOr(m, "account", "")),
			m["percent"], m["remaining_percent"], m["reset_at"], state,
			m["observed_at"], string(detail), nowFloat(), machine)
	}
	s.mu.Unlock()
	if idem == nil {
		s.appendEvent(ws, "quota_updated", id.Agent, "agent",
			map[string]any{"count": len(entries), "machine": machine}, nil)
	}
	return map[string]any{"stored": len(entries), "workspace": ws}
}

// doWake records a sidecar wake pointer (batch 6 outbox replay target).
// Body: {agent, seq, status, machine, idempotency_key}. The pointer carries
// no message body, matching the herdr injection rule.
func (s *Service) DoWake(id *domain.Identity, body map[string]any) map[string]any {
	ws := id.Workspace
	if id.Role == "admin" {
		if v := domain.StrField(body, "workspace"); v != "" {
			ws = v
		}
	}
	machine := domain.StrField(body, "machine")
	if machine == "" {
		machine = id.Machine
	}
	agent := domain.StrField(body, "agent")
	status := domain.StrField(body, "status")
	if status == "" {
		status = "injected"
	}
	key := domain.StrField(body, "idempotency_key")
	if key == "" {
		key = fmt.Sprintf("wake:%s:%s:%v:%s", ws, agent, body["seq"], status)
	}
	seq, dup, err := s.appendEventDup(ws, "wake_pointer", id.Agent, "agent",
		map[string]any{"agent": agent, "mention_seq": body["seq"],
			"status": status, "machine": machine}, &key)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{"seq": seq, "duplicate": dup}
}
