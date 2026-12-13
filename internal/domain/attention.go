package domain

import "fmt"

// Attention Inbox aggregation (batch 5). Computed server-side and added to
// the sync payload as extra fields; existing fields are unchanged.
// "Who is waiting for me": mentions of the viewer, tasks needing a human
// decision (draft approval, review, blocked, input_required), quotas about
// to run out, and working tasks whose assignee went silent.

var BoardOrder = []string{"draft", "ready", "claimed", "working", "input_required",
	"blocked", "submitted", "in_review", "done"}

func BoardSummary(tasks []map[string]any) map[string]any {
	counts := map[string]any{}
	ids := map[string]any{}
	for _, s := range BoardOrder {
		counts[s] = 0
		ids[s] = []string{}
	}
	for _, t := range tasks {
		status, _ := t["status"].(string)
		if _, ok := counts[status]; !ok {
			counts[status] = 0
			ids[status] = []string{}
		}
		counts[status] = counts[status].(int) + 1
		ids[status] = append(ids[status].([]string), fmt.Sprint(t["id"]))
	}
	return map[string]any{"order": BoardOrder, "counts": counts, "task_ids": ids}
}

func EnrichAgents(agents, tasks []map[string]any) {
	for _, a := range agents {
		name, _ := a["agent"].(string)
		mine := []string{}
		active := 0
		for _, t := range tasks {
			if t["assignee"] == name && t["status"] != "done" {
				mine = append(mine, fmt.Sprint(t["id"]))
				if t["status"] == "working" || t["status"] == "claimed" {
					active++
				}
			}
		}
		a["task_ids"] = mine
		a["active_tasks"] = active
	}
}
