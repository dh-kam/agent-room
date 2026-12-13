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

// doReact adds/removes a reaction. 👀 확인, 🔄 처리 중, ✅ 완료, ❓ 확인 필요;
// any emoji allowed. Same agent+message+reaction is stored once.
func (s *Service) DoReact(id *domain.Identity, body map[string]any) map[string]any {
	seqF, _ := body["seq"].(float64)
	seq := int64(seqF)
	reaction := domain.StrField(body, "reaction")
	if seq == 0 || reaction == "" {
		return map[string]any{"error": "seq and reaction required"}
	}
	var author, payloadRaw string
	err := s.store.DB().QueryRow("SELECT author,payload FROM events WHERE seq=? AND workspace=? AND type='message'",
		seq, id.Workspace).Scan(&author, &payloadRaw)
	if err != nil {
		return map[string]any{"error": "message not found"}
	}
	var payload map[string]any
	json.Unmarshal([]byte(payloadRaw), &payload)
	if !domain.VisibleMessage(id, author, payload) {
		return map[string]any{"error": "message not found"}
	}
	remove, _ := body["remove"].(bool)
	s.mu.Lock()
	var res interface{ RowsAffected() (int64, error) }
	if remove {
		r, _ := s.store.DB().Exec("DELETE FROM reactions WHERE seq=? AND agent=? AND reaction=?",
			seq, id.Agent, reaction)
		res = r
	} else {
		r, _ := s.store.DB().Exec("INSERT OR IGNORE INTO reactions(seq,agent,reaction,workspace,ts) VALUES(?,?,?,?,?)",
			seq, id.Agent, reaction, id.Workspace, nowFloat())
		res = r
	}
	s.mu.Unlock()
	changed := int64(0)
	if res != nil {
		changed, _ = res.RowsAffected()
	}
	if changed > 0 {
		typ := "reaction_added"
		if remove {
			typ = "reaction_removed"
		}
		s.appendEvent(id.Workspace, typ, id.Agent, "agent",
			map[string]any{"seq": seq, "reaction": reaction,
				"to": domain.StrField(payload, "to"), "msg_author": author}, nil)
	}
	return map[string]any{"seq": seq, "reaction": reaction, "removed": remove, "changed": changed > 0}
}

func (s *Service) DoPost(id *domain.Identity, body map[string]any) map[string]any {
	authorType := "agent"
	if id.Role == "admin" {
		authorType = "human"
	}
	to := domain.StrField(body, "to")
	mentionList, _ := body["mentions"].([]any)
	if to != "" {
		// DM: the recipient is the only wake target.
		mentionList = []any{to}
	}
	mentions := any(mentionList)
	if mentionList == nil {
		mentions = []any{}
	}
	var idem *string
	if v, ok := body["idempotency_key"].(string); ok && v != "" {
		idem = &v
	}
	seq, err := s.appendEvent(id.Workspace, "message", id.Agent, authorType,
		map[string]any{"text": domain.StrField(body, "text"), "mentions": mentions,
			"to": to, "task_id": body["task_id"]}, idem)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	out := map[string]any{"seq": seq, "to": to}
	for k, v := range domain.SummarizeMessage(domain.StrField(body, "text")).Fields() {
		out[k] = v
	}
	return out
}
