package domain

// Identity is the token-bound principal. Authorship is stamped by the
// server from the identity, never taken from tool arguments.
type Identity struct {
	Agent     string
	Workspace string
	Role      string
	Machine   string
}

func (i *Identity) IsAdmin() bool { return i.Role == "admin" }

// TaskFlow is the task state machine enforced by the server.
var TaskFlow = map[string][]string{
	"draft":          {"ready"},
	"ready":          {"claimed", "blocked"},
	"claimed":        {"working", "ready", "blocked", "input_required"},
	"working":        {"submitted", "blocked", "ready", "input_required"},
	"submitted":      {"in_review", "working"},
	"in_review":      {"done", "working"},
	"blocked":        {"ready", "working"},
	"input_required": {"working", "ready", "blocked"},
	"done":           {},
}

func CanTransition(from, to string) bool {
	for _, s := range TaskFlow[from] {
		if s == to {
			return true
		}
	}
	return false
}

// VisibleMessage: broadcast (no "to") is visible to the whole workspace.
// A DM is visible only to sender, recipient and admin.
func VisibleMessage(id *Identity, author string, payload map[string]any) bool {
	to := StrField(payload, "to")
	if to == "" || id.IsAdmin() {
		return true
	}
	return id.Agent == author || id.Agent == to
}

func StrField(body map[string]any, key string) string {
	v, _ := body[key].(string)
	return v
}

func BodyOr(body map[string]any, key string, def any) any {
	if v, ok := body[key]; ok && v != nil {
		return v
	}
	return def
}
