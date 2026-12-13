package httpapi

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
)

// Batch 7: bubble summaries, markdown expansion, SSE streaming.
func TestSummarizeMessage(t *testing.T) {
	short := domain.SummarizeMessage("짧은 메시지")
	if short.Summary != "짧은 메시지" || short.Truncated || short.Expandable {
		t.Fatalf("short = %+v", short)
	}
	long := domain.SummarizeMessage("# 제목\n\n본문 첫 줄\n- 항목\n```go\ncode()\n```")
	if long.Summary != "제목" || !long.Truncated || !long.Expandable || !long.HasCode || long.Lines != 6 {
		t.Fatalf("long = %+v", long)
	}
	code := domain.SummarizeMessage("```python\nprint(1)\n```")
	if code.Summary != "코드 블록 (python)" || !code.Expandable {
		t.Fatalf("code = %+v", code)
	}
	oneLine := domain.SummarizeMessage(strings.Repeat("가", 200))
	if !oneLine.Truncated || len([]rune(oneLine.Summary)) != domain.SummaryMaxRunes+1 {
		t.Fatalf("oneLine summary runes = %d", len([]rune(oneLine.Summary)))
	}
	if empty := domain.SummarizeMessage("  \n "); empty.Summary != "(빈 메시지)" {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestSyncCarriesSummary(t *testing.T) {
	h, err := openTestHub(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	worker := reqJSON(t, srv.URL, "/api/tokens", "test-admin",
		map[string]any{"agent": "codex", "workspace": "demo"})["token"].(string)

	post := mcpCall(t, srv.URL, worker, "post_message", map[string]any{
		"text": "# 결과 보고\n\n**완료**했어요.\n```go\nfmt.Println(1)\n```"})
	if post["summary"] != "결과 보고" || post["expandable"] != true || post["has_code"] != true {
		t.Fatalf("post summary = %v", post)
	}
	syncRes := mcpCall(t, srv.URL, worker, "sync", map[string]any{"after": 0})
	found := false
	for _, ev := range syncRes["events"].([]any) {
		e := ev.(map[string]any)
		if e["type"] == "message" {
			found = true
			if e["summary"] != "결과 보고" || e["summary_truncated"] != true ||
				e["line_count"] != float64(5) {
				t.Fatalf("event summary fields = %v", e)
			}
		}
	}
	if !found {
		t.Fatal("message event missing")
	}
}

func TestMarkdownRendererEscapes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	start := strings.Index(UIHTML, "// __MD_START__")
	end := strings.Index(UIHTML, "// __MD_END__")
	if start < 0 || end < 0 {
		t.Fatal("markdown renderer markers missing")
	}
	escStart := strings.Index(UIHTML, "var esc=")
	escEnd := strings.Index(UIHTML[escStart:], "\n")
	script := UIHTML[escStart:escStart+escEnd] + "\n" + UIHTML[start:end] + `
var cases = {
  xss: renderMarkdown('<script>alert(1)</' + 'script> **굵게**'),
  jslink: renderMarkdown('[클릭](javascript:alert(1))'),
  link: renderMarkdown('[문서](https://example.com)'),
  code: renderMarkdown('\x60\x60\x60go\nif a < b { go() }\n\x60\x60\x60'),
  list: renderMarkdown('- 하나\n- 둘\n\n1. 첫째'),
  head: renderMarkdown('# 제목\n본문 \x60code\x60'),
};
for (var k in cases) console.log(k + '=' + cases[k]);
`
	f := filepath.Join(t.TempDir(), "md.js")
	os.WriteFile(f, []byte(script), 0o600)
	out, err := exec.Command(node, f).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{
		"&lt;script&gt;", "<strong>굵게</strong>",
		`<a href="https://example.com"`, "if a &lt; b", "복사",
		"<ul><li>하나</li><li>둘</li></ul>", "<ol><li>첫째</li></ol>",
		"<h1>제목</h1>", "<code>code</code>",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<script>alert") || strings.Contains(got, `href="javascript:`) {
		t.Fatalf("XSS hole in renderer:\n%s", got)
	}
}

func TestUIBubbleStreaming(t *testing.T) {
	for _, want := range []string{"appendMessage", "renderMarkdown", "펼쳐서 전체 보기",
		"/api/events", "startStream", "summary", "codeblock", "복사됨"} {
		if !strings.Contains(UIHTML, want) {
			t.Fatalf("UI missing %q", want)
		}
	}
	for _, banned := range []string{"cdn", "https://cdn", "<script src"} {
		if strings.Contains(UIHTML, banned) {
			t.Fatalf("UI must not load external assets: %q", banned)
		}
	}
}

func TestSSEStreamsMessage(t *testing.T) {
	h, err := openTestHub(filepath.Join(t.TempDir(), "test.sqlite"), "test-admin")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	worker := reqJSON(t, srv.URL, "/api/tokens", "test-admin",
		map[string]any{"agent": "codex", "workspace": "demo"})["token"].(string)
	mcpCall(t, srv.URL, worker, "post_message", map[string]any{"text": "# 스트리밍\n본문"})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET",
		srv.URL+"/api/events?workspace=demo&after=0", nil)
	req.Header.Set("Authorization", "Bearer test-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %s", ct)
	}
	reader := bufio.NewReader(resp.Body)
	var body strings.Builder
	for !strings.Contains(body.String(), "스트리밍") {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("sse read: %v body=%s", err, body.String())
		}
		body.WriteString(line)
	}
	if !strings.Contains(body.String(), `"summary":"스트리밍"`) {
		t.Fatalf("sse event missing summary: %s", body.String())
	}
	_, _ = io.Copy(io.Discard, strings.NewReader(""))
}
