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

func (s *Service) DoCreateTask(id *domain.Identity, body map[string]any) map[string]any {
	tid := "t-" + randHex(4)
	status := "draft"
	if id.Role == "admin" || id.Role == "orchestrator" {
		status = "ready"
	}
	checklist, _ := json.Marshal(domain.BodyOr(body, "checklist", []any{}))
	files, _ := json.Marshal(domain.BodyOr(body, "files", []any{}))
	s.mu.Lock()
	_, err := s.store.DB().Exec("INSERT INTO tasks(id,workspace,title,status,checklist,files,updated) VALUES(?,?,?,?,?,?,?)",
		tid, id.Workspace, domain.StrField(body, "title"), status, string(checklist), string(files), nowFloat())
	s.mu.Unlock()
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	s.appendEvent(id.Workspace, "task_created", id.Agent, "agent",
		map[string]any{"task_id": tid, "title": domain.StrField(body, "title"), "status": status}, nil)
	return map[string]any{"task_id": tid, "status": status}
}

func (s *Service) DoClaim(id *domain.Identity, body map[string]any) map[string]any {
	tid := domain.StrField(body, "task_id")
	s.mu.Lock()
	var status string
	var lease sql.NullFloat64
	err := s.store.DB().QueryRow("SELECT status,lease_until FROM tasks WHERE id=? AND workspace=?",
		tid, id.Workspace).Scan(&status, &lease)
	if err != nil {
		s.mu.Unlock()
		return map[string]any{"error": "task not found"}
	}
	if status != "ready" && !(lease.Valid && lease.Float64 < nowFloat()) {
		s.mu.Unlock()
		return map[string]any{"error": fmt.Sprintf("cannot claim from %s", status)}
	}
	s.store.DB().Exec("UPDATE tasks SET status='claimed',assignee=?,lease_until=?,updated=? WHERE id=?",
		id.Agent, nowFloat()+3600, nowFloat(), tid)
	s.mu.Unlock()
	s.appendEvent(id.Workspace, "task_claimed", id.Agent, "agent", map[string]any{"task_id": tid}, nil)
	return map[string]any{"task_id": tid, "status": "claimed"}
}

func (s *Service) DoUpdateTask(id *domain.Identity, body map[string]any) map[string]any {
	tid := domain.StrField(body, "task_id")
	status := domain.StrField(body, "status")
	s.mu.Lock()
	var curStatus, checklistRaw string
	var progress int64
	err := s.store.DB().QueryRow("SELECT status,progress,checklist FROM tasks WHERE id=? AND workspace=?",
		tid, id.Workspace).Scan(&curStatus, &progress, &checklistRaw)
	if err != nil {
		s.mu.Unlock()
		return map[string]any{"error": "task not found"}
	}
	if status != "" {
		ok := false
		for _, s := range domain.TaskFlow[curStatus] {
			if s == status {
				ok = true
			}
		}
		if !ok {
			s.mu.Unlock()
			return map[string]any{"error": fmt.Sprintf("invalid transition %s -> %s", curStatus, status)}
		}
	}
	var checklist []any
	if v, ok := body["checklist"].([]any); ok {
		checklist = v
	} else {
		json.Unmarshal([]byte(checklistRaw), &checklist)
	}
	if len(checklist) > 0 {
		done := 0
		for _, item := range checklist {
			if m, ok := item.(map[string]any); ok {
				if d, ok := m["done"].(bool); ok && d {
					done++
				}
			}
		}
		progress = int64(math.Round(100 * float64(done) / float64(len(checklist))))
	}
	newStatus := status
	if newStatus == "" {
		newStatus = curStatus
	}
	raw, _ := json.Marshal(checklist)
	s.store.DB().Exec("UPDATE tasks SET status=?,progress=?,checklist=?,lease_until=?,updated=? WHERE id=?",
		newStatus, progress, string(raw), nowFloat()+3600, nowFloat(), tid)
	s.mu.Unlock()
	var statusVal any
	if status != "" {
		statusVal = status
	}
	s.appendEvent(id.Workspace, "task_updated", id.Agent, "agent",
		map[string]any{"task_id": tid, "status": statusVal, "note": domain.StrField(body, "note"),
			"evidence": domain.BodyOr(body, "evidence", map[string]any{})}, nil)
	return map[string]any{"task_id": tid, "status": newStatus, "progress": progress}
}
