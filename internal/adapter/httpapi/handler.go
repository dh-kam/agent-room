package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
	"github.com/dh-kam/agent-room/internal/usecase"
)

func authReq(auth usecase.Authenticator, r *http.Request) *domain.Identity {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return nil
	}
	return auth.Authenticate(h[7:])
}

var Tools = []map[string]any{
	{"name": "sync", "description": "Get new messages, tasks and agents since cursor. Call at each work step boundary.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"after": map[string]any{"type": "integer", "default": 0}}}},
	{"name": "post_message", "description": "Post to the workspace room. Without 'to' it is a broadcast everyone sees; with 'to' it is a 1:1 DM visible only to sender, recipient and admin. Mentions (or the DM recipient) wake the named agents.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"text":     map[string]any{"type": "string"},
			"to":       map[string]any{"type": "string", "description": "DM recipient agent; omit for broadcast"},
			"mentions": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"task_id":  map[string]any{"type": "string"}}, "required": []string{"text"}}},
	{"name": "create_task", "description": "Propose a task (draft unless orchestrator/human).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"title":     map[string]any{"type": "string"},
			"checklist": map[string]any{"type": "array"},
			"files":     map[string]any{"type": "array"}}, "required": []string{"title"}}},
	{"name": "react", "description": "React to a message by seq: 👀 seen, 🔄 working, ✅ done, ❓ need input (any emoji allowed). Set remove=true to cancel.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"seq":      map[string]any{"type": "integer"},
			"reaction": map[string]any{"type": "string"},
			"remove":   map[string]any{"type": "boolean"}}, "required": []string{"seq", "reaction"}}},
	{"name": "claim_task", "description": "Claim a ready task.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"task_id": map[string]any{"type": "string"}}, "required": []string{"task_id"}}},
	{"name": "update_task", "description": "Move task status, update checklist, attach evidence (commit sha, test result).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"task_id":   map[string]any{"type": "string"},
			"status":    map[string]any{"type": "string"},
			"checklist": map[string]any{"type": "array"},
			"note":      map[string]any{"type": "string"},
			"evidence":  map[string]any{"type": "object"}}, "required": []string{"task_id"}}},
}

func sendJSON(w http.ResponseWriter, obj any, code int) {
	raw, _ := json.Marshal(obj)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.WriteHeader(code)
	w.Write(raw)
}

func readJSON(r *http.Request) map[string]any {
	raw, _ := io.ReadAll(r.Body)
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	return out
}

func Handler(svc *usecase.Service, auth usecase.Authenticator, issuer usecase.TokenIssuer) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			sendJSON(w, map[string]any{"error": "not found"}, 404)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, UIHTML)
	})
	mux.HandleFunc("/api/sync", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		svc.TouchAgent(id)
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		if id.Role == "admin" {
			if ws := r.URL.Query().Get("workspace"); ws != "" {
				id.Workspace = ws
			}
		}
		sendJSON(w, svc.SyncPayload(id, after), 200)
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		svc.TouchAgent(id)
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		if id.Role == "admin" {
			if ws := r.URL.Query().Get("workspace"); ws != "" {
				id.Workspace = ws
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		flusher, _ := w.(http.Flusher)
		fmt.Fprint(w, ": connected\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		for {
			d := svc.SyncPayload(id, after)
			for _, e := range d["events"].([]map[string]any) {
				raw, _ := json.Marshal(e)
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e["seq"].(int64), raw)
			}
			if flusher != nil {
				flusher.Flush()
			}
			after = d["cursor"].(int64)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
		}
	})
	mux.HandleFunc("/api/tokens", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		if id.Role != "admin" {
			sendJSON(w, map[string]any{"error": "admin only"}, 403)
			return
		}
		body := readJSON(r)
		token, err := issuer.IssueToken(domain.StrField(body, "agent"),
			fmt.Sprint(domain.BodyOr(body, "workspace", "default")),
			fmt.Sprint(domain.BodyOr(body, "role", "agent")), domain.StrField(body, "machine"))
		if err != nil {
			sendJSON(w, map[string]any{"error": err.Error()}, 500)
			return
		}
		sendJSON(w, map[string]any{"token": token, "agent": body["agent"],
			"workspace": domain.BodyOr(body, "workspace", "default"),
			"role":      domain.BodyOr(body, "role", "agent"),
			"machine":   domain.StrField(body, "machine")}, 200)
	})
	mux.HandleFunc("/api/post", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		body := readJSON(r)
		if id.Role == "admin" {
			if ws := domain.StrField(body, "workspace"); ws != "" {
				id.Workspace = ws
			}
		}
		sendJSON(w, svc.DoPost(id, body), 200)
	})
	mux.HandleFunc("/api/task", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		body := readJSON(r)
		if id.Role == "admin" {
			if ws := domain.StrField(body, "workspace"); ws != "" {
				id.Workspace = ws
			}
		}
		svc.TouchAgent(id)
		switch domain.StrField(body, "action") {
		case "create":
			sendJSON(w, svc.DoCreateTask(id, body), 200)
		case "claim":
			sendJSON(w, svc.DoClaim(id, body), 200)
		case "update", "":
			sendJSON(w, svc.DoUpdateTask(id, body), 200)
		default:
			sendJSON(w, map[string]any{"error": "unknown action"}, 400)
		}
	})
	mux.HandleFunc("/api/quota", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		sendJSON(w, svc.DoQuota(id, readJSON(r)), 200)
	})
	mux.HandleFunc("/api/react", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		body := readJSON(r)
		if id.Role == "admin" {
			if ws := domain.StrField(body, "workspace"); ws != "" {
				id.Workspace = ws
			}
		}
		svc.TouchAgent(id)
		sendJSON(w, svc.DoReact(id, body), 200)
	})
	mux.HandleFunc("/api/wake", func(w http.ResponseWriter, r *http.Request) {
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		svc.TouchAgent(id)
		sendJSON(w, svc.DoWake(id, readJSON(r)), 200)
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			// Stateless server: no server-initiated SSE stream on GET.
			w.Header().Set("Allow", "POST")
			sendJSON(w, map[string]any{"error": "method not allowed"}, 405)
			return
		}
		id := authReq(auth, r)
		if id == nil {
			sendJSON(w, map[string]any{"error": "unauthorized"}, 401)
			return
		}
		req := readJSON(r)
		method := domain.StrField(req, "method")
		var result any
		switch {
		case method == "initialize":
			params, _ := req["params"].(map[string]any)
			version := "2025-03-26"
			if v := domain.StrField(params, "protocolVersion"); v == "2025-06-18" || v == "2025-03-26" || v == "2024-11-05" {
				version = v
			}
			result = map[string]any{"protocolVersion": version,
				"capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo":   map[string]any{"name": "agent-room", "version": "0.1.0"}}
		case method == "ping":
			result = map[string]any{}
		case method == "tools/list":
			result = map[string]any{"tools": Tools}
		case method == "tools/call":
			params, _ := req["params"].(map[string]any)
			args, _ := params["arguments"].(map[string]any)
			out := svc.CallTool(id, domain.StrField(params, "name"), args)
			raw, _ := json.Marshal(out)
			_, isErr := out["error"]
			result = map[string]any{
				"content":           []map[string]any{{"type": "text", "text": string(raw)}},
				"structuredContent": out,
				"isError":           isErr}
		case strings.HasPrefix(method, "notifications/"):
			w.WriteHeader(202)
			return
		default:
			sendJSON(w, map[string]any{"jsonrpc": "2.0", "id": req["id"],
				"error": map[string]any{"code": -32601, "message": "method not found"}}, 200)
			return
		}
		sendJSON(w, map[string]any{"jsonrpc": "2.0", "id": req["id"], "result": result}, 200)
	})
	return mux
}
