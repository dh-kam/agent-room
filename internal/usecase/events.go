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

func (s *Service) appendEvent(workspace, typ, author, authorType string, payload any, idem *string) (int64, error) {
	raw, _ := json.Marshal(payload)
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.store.DB().Exec(
		"INSERT INTO events(ts,workspace,type,author,author_type,payload,idempotency_key) VALUES(?,?,?,?,?,?,?)",
		nowFloat(), workspace, typ, author, authorType, string(raw), idem)
	if err != nil {
		if idem != nil {
			var seq int64
			if e := s.store.DB().QueryRow("SELECT seq FROM events WHERE idempotency_key=?", *idem).Scan(&seq); e == nil {
				return seq, nil
			}
		}
		return 0, err
	}
	return res.LastInsertId()
}

// appendEventDup is appendEvent plus whether the idempotency key already
// existed (outbox replay, batch 6).
func (s *Service) appendEventDup(workspace, typ, author, authorType string, payload any, idem *string) (int64, bool, error) {
	if idem != nil {
		var seq int64
		if err := s.store.DB().QueryRow("SELECT seq FROM events WHERE idempotency_key=?", *idem).Scan(&seq); err == nil {
			return seq, true, nil
		}
	}
	seq, err := s.appendEvent(workspace, typ, author, authorType, payload, idem)
	return seq, false, err
}

func (s *Service) TouchAgent(id *domain.Identity) {
	if id.Role == "admin" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store.DB().Exec(`INSERT INTO agents(agent,workspace,last_seen,machine) VALUES(?,?,?,?)
		ON CONFLICT(agent,workspace) DO UPDATE SET last_seen=excluded.last_seen,
		machine=CASE WHEN excluded.machine<>'' THEN excluded.machine ELSE agents.machine END`,
		id.Agent, id.Workspace, nowFloat(), id.Machine)
}

func rowsToMaps(rows *sql.Rows) []map[string]any {
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		rows.Scan(ptrs...)
		m := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out
}
