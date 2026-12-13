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

func (s *Service) SyncPayload(id *domain.Identity, after int64) map[string]any {
	ws := id.Workspace
	evRows, _ := s.store.DB().Query(
		"SELECT seq,ts,type,author,author_type,payload FROM events WHERE workspace=? AND seq>? ORDER BY seq LIMIT 200", ws, after)
	events := rowsToMaps(evRows)
	taskRows, _ := s.store.DB().Query("SELECT * FROM tasks WHERE workspace=?", ws)
	tasks := rowsToMaps(taskRows)
	agentRows, _ := s.store.DB().Query("SELECT * FROM agents WHERE workspace=?", ws)
	agents := rowsToMaps(agentRows)
	quotaRows, _ := s.store.DB().Query("SELECT * FROM quotas WHERE workspace=? ORDER BY tool,profile,pool", ws)
	quotas := rowsToMaps(quotaRows)
	cursor := after
	if len(events) > 0 {
		cursor = events[len(events)-1]["seq"].(int64)
	}
	visible := events[:0]
	for _, e := range events {
		var p any
		json.Unmarshal([]byte(e["payload"].(string)), &p)
		e["payload"] = p
		// DM visibility: sender, recipient and admin only. Cursor above
		// already advanced past hidden DMs so clients do not stall.
		if e["type"] == "message" || e["type"] == "reaction_added" || e["type"] == "reaction_removed" {
			if pm, ok := p.(map[string]any); ok {
				author := fmt.Sprint(e["author"])
				if ma := domain.StrField(pm, "msg_author"); ma != "" {
					author = ma
				}
				if !domain.VisibleMessage(id, author, pm) {
					continue
				}
			}
		}
		visible = append(visible, e)
	}
	events = visible
	for _, t := range tasks {
		var cl, fl any
		json.Unmarshal([]byte(t["checklist"].(string)), &cl)
		json.Unmarshal([]byte(t["files"].(string)), &fl)
		t["checklist"], t["files"] = cl, fl
	}
	for _, q := range quotas {
		var d any
		json.Unmarshal([]byte(q["detail"].(string)), &d)
		q["detail"] = d
		updated, _ := q["updated"].(float64)
		state, _ := q["state"].(string)
		q["state"], q["stale"] = domain.QuotaState(q["percent"], state, updated, nowFloat())
	}
	s.recordReads(id, events)
	s.enrichMessages(id, events, agents)
	domain.EnrichAgents(agents, tasks)
	return map[string]any{"events": events, "tasks": tasks, "agents": agents,
		"message_status": s.messageStatus(id, agents),
		"quotas":         quotas, "cursor": cursor,
		"attention": s.attention(id, tasks, agents, quotas),
		"board":     domain.BoardSummary(tasks)}
}

// recordReads: fetching a message via sync is the read receipt. Admin
// oversight does not mark agents' messages read.
func (s *Service) recordReads(id *domain.Identity, events []map[string]any) {
	if id.Role == "admin" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range events {
		if e["type"] == "message" && fmt.Sprint(e["author"]) != id.Agent {
			s.store.DB().Exec("INSERT OR IGNORE INTO reads(seq,agent,workspace,ts) VALUES(?,?,?,?)",
				e["seq"], id.Agent, id.Workspace, nowFloat())
		}
	}
}

// messageReaders computes readers/unreaders/reactions for one message.
// Broadcast audience = workspace agents minus author; DM audience = recipient.
func (s *Service) messageReaders(author string, payload map[string]any, seq any, agents []map[string]any) map[string]any {
	readRows, _ := s.store.DB().Query("SELECT agent FROM reads WHERE seq=? ORDER BY ts", seq)
	readers := []string{}
	readSet := map[string]bool{}
	for _, r := range rowsToMaps(readRows) {
		readers = append(readers, fmt.Sprint(r["agent"]))
		readSet[fmt.Sprint(r["agent"])] = true
	}
	audience := []string{}
	if to := domain.StrField(payload, "to"); to != "" {
		audience = []string{to}
	} else {
		for _, a := range agents {
			if name := fmt.Sprint(a["agent"]); name != author {
				audience = append(audience, name)
			}
		}
	}
	unreaders := []string{}
	for _, name := range audience {
		if !readSet[name] {
			unreaders = append(unreaders, name)
		}
	}
	reactionRows, _ := s.store.DB().Query(
		"SELECT reaction,agent FROM reactions WHERE seq=? ORDER BY ts", seq)
	byReaction := map[string][]string{}
	order := []string{}
	for _, r := range rowsToMaps(reactionRows) {
		reaction := fmt.Sprint(r["reaction"])
		if _, ok := byReaction[reaction]; !ok {
			order = append(order, reaction)
		}
		byReaction[reaction] = append(byReaction[reaction], fmt.Sprint(r["agent"]))
	}
	reactions := []map[string]any{}
	for _, reaction := range order {
		reactions = append(reactions, map[string]any{"reaction": reaction,
			"agents": byReaction[reaction], "count": len(byReaction[reaction])})
	}
	return map[string]any{"readers": readers, "unreaders": unreaders, "reactions": reactions}
}

func (s *Service) enrichMessages(id *domain.Identity, events, agents []map[string]any) {
	for _, e := range events {
		if e["type"] != "message" {
			continue
		}
		payload, _ := e["payload"].(map[string]any)
		st := s.messageReaders(fmt.Sprint(e["author"]), payload, e["seq"], agents)
		e["readers"], e["unreaders"], e["reactions"] = st["readers"], st["unreaders"], st["reactions"]
		for k, v := range domain.SummarizeMessage(domain.StrField(payload, "text")).Fields() {
			e[k] = v
		}
	}
}

// messageStatus covers recent messages so UIs can refresh read/reaction
// badges for messages already on screen (cursor only delivers new events).
func (s *Service) messageStatus(id *domain.Identity, agents []map[string]any) map[string]any {
	rows, err := s.store.DB().Query(`SELECT seq,author,payload FROM events
		WHERE workspace=? AND type='message' ORDER BY seq DESC LIMIT 100`, id.Workspace)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for _, e := range rowsToMaps(rows) {
		var payload map[string]any
		json.Unmarshal([]byte(fmt.Sprint(e["payload"])), &payload)
		if !domain.VisibleMessage(id, fmt.Sprint(e["author"]), payload) {
			continue
		}
		out[fmt.Sprint(e["seq"])] = s.messageReaders(fmt.Sprint(e["author"]), payload, e["seq"], agents)
	}
	return out
}
