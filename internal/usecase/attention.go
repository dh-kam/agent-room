package usecase

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
)

func (s *Service) attention(id *domain.Identity, tasks, agents, quotas []map[string]any) []map[string]any {
	items := []map[string]any{}
	now := float64(time.Now().UnixNano()) / 1e9
	add := func(kind, severity, title, detail string, taskID any, agent string, seq any, ts any) {
		items = append(items, map[string]any{"kind": kind, "severity": severity,
			"title": title, "detail": detail, "task_id": taskID, "agent": agent,
			"seq": seq, "ts": ts})
	}

	// Mentions of the viewer (admin also answers to human/kam mentions).
	rows, err := s.store.DB().Query(`SELECT seq,ts,author,payload FROM events
		WHERE workspace=? AND type='message' ORDER BY seq DESC LIMIT 100`, id.Workspace)
	if err == nil {
		for _, e := range rowsToMaps(rows) {
			if e["author"] == id.Agent {
				continue
			}
			var p map[string]any
			json.Unmarshal([]byte(fmt.Sprint(e["payload"])), &p)
			if !domain.VisibleMessage(id, fmt.Sprint(e["author"]), p) {
				continue // DM not addressed to viewer: no attention leak
			}
			mentions, _ := p["mentions"].([]any)
			for _, m := range mentions {
				name := fmt.Sprint(m)
				if name == id.Agent || (id.Role == "admin" && (name == "admin" || name == "human" || name == "kam")) {
					add("mention", "high", fmt.Sprint(e["author"])+" 멘션",
						domain.SummarizeMessage(domain.StrField(p, "text")).Summary, p["task_id"], fmt.Sprint(e["author"]), e["seq"], e["ts"])
				}
			}
		}
	}

	lastSeen := map[string]float64{}
	for _, a := range agents {
		if v, ok := a["last_seen"].(float64); ok {
			lastSeen[fmt.Sprint(a["agent"])] = v
		}
	}
	for _, t := range tasks {
		title, status := fmt.Sprint(t["title"]), fmt.Sprint(t["status"])
		assignee, _ := t["assignee"].(string)
		switch status {
		case "draft":
			add("approval", "medium", "승인 대기: "+title, "에이전트 제안 작업", t["id"], assignee, nil, t["updated"])
		case "submitted", "in_review":
			add("review", "medium", "검토 대기: "+title, status, t["id"], assignee, nil, t["updated"])
		case "blocked":
			add("blocked", "high", "막힘: "+title, "담당 "+assignee, t["id"], assignee, nil, t["updated"])
		case "input_required":
			add("input_required", "high", "입력 필요: "+title, "담당 "+assignee, t["id"], assignee, nil, t["updated"])
		case "working", "claimed":
			if seen, ok := lastSeen[assignee]; ok && assignee != "" && now-seen > 600 {
				add("stale_agent", "medium", "응답 없음: "+assignee,
					fmt.Sprintf("%s · %d분째 조용함", title, int((now-seen)/60)), t["id"], assignee, nil, t["updated"])
			}
		}
	}

	for _, q := range quotas {
		state, _ := q["state"].(string)
		if state == "unknown" {
			continue // unknown is never treated as exhausted
		}
		remaining, has := quotaRemaining(q)
		label := fmt.Sprintf("%s %s · %s", q["tool"], q["profile"], q["pool"])
		if state == "exhausted" || (has && remaining <= 0) {
			add("quota_exhausted", "high", "쿼터 소진: "+label, resetText(q), nil, "", nil, q["updated"])
		} else if has && remaining <= 20 {
			add("quota_low", "medium", fmt.Sprintf("쿼터 임박: %s (%.0f%% 남음)", label, remaining),
				resetText(q), nil, "", nil, q["updated"])
		}
	}

	rank := map[string]int{"high": 0, "medium": 1, "low": 2}
	sort.SliceStable(items, func(i, j int) bool {
		return rank[items[i]["severity"].(string)] < rank[items[j]["severity"].(string)]
	})
	return items
}

func quotaRemaining(q map[string]any) (float64, bool) {
	if v, ok := q["remaining_percent"].(float64); ok {
		return v, true
	}
	if v, ok := q["percent"].(float64); ok {
		return 100 - v, true
	}
	return 0, false
}

func resetText(q map[string]any) string {
	if v, ok := q["reset_at"].(string); ok && v != "" {
		return "초기화 " + v
	}
	return ""
}
