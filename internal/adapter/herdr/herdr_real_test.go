package herdr

import "testing"

func TestParseRealHerdrAgentList(t *testing.T) {
	out := `{"id":"cli:agent:list","result":{"agents":[{"agent":"codex","agent_status":"working","pane_id":"w1:p6"},{"agent":"agy","agent_status":"idle","pane_id":"w1:pJ"}],"type":"agent_list"}}`
	kind, state, err := parseAgentState(out, "w1:pJ")
	if err != nil || kind != "agy" || state != "idle" {
		t.Fatalf("got %q %q %v", kind, state, err)
	}
}
