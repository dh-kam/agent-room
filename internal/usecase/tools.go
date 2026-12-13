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

func (s *Service) CallTool(id *domain.Identity, name string, args map[string]any) map[string]any {
	s.TouchAgent(id)
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "sync":
		after := int64(0)
		if v, ok := args["after"].(float64); ok {
			after = int64(v)
		}
		return s.SyncPayload(id, after)
	case "post_message":
		return s.DoPost(id, args)
	case "create_task":
		return s.DoCreateTask(id, args)
	case "react":
		return s.DoReact(id, args)
	case "claim_task":
		return s.DoClaim(id, args)
	case "update_task":
		return s.DoUpdateTask(id, args)
	}
	return map[string]any{"error": "unknown tool " + name}
}
