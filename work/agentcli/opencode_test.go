package agentcli

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Fixture status: PARTLY VERIFIED. From the installed opencode 1.18.1 bundle:
// `run --format json` prints one JSON object per line with types text,
// reasoning, tool_use, step_start and step_finish, text only once its part has
// ended, and errors as {"error":{"name":..,"data":{"message":..}}}. The inner
// part field layout (state.input/output, tokens) is ASSUMED from OpenCode's SDK
// types. No model run was made.
const opencodeFixture = `
{"type":"step_start","timestamp":1,"sessionID":"ses_abc","part":{"type":"step-start"}}
{"type":"reasoning","timestamp":2,"sessionID":"ses_abc","part":{"type":"reasoning","text":"thinking it over"}}
{"type":"tool_use","timestamp":3,"sessionID":"ses_abc","part":{"type":"tool","tool":"flow_capture_setup","callID":"call_1","state":{"status":"completed","input":{"id":"s1"},"output":"snap"}}}
{"type":"tool_use","timestamp":4,"sessionID":"ses_abc","part":{"type":"tool","tool":"edit","callID":"call_2","state":{"status":"error","input":{"file":"a.pine"},"error":"permission denied"}}}
{"type":"text","timestamp":5,"sessionID":"ses_abc","part":{"type":"text","text":"Done."}}
not json at all
{"type":"step_finish","timestamp":6,"sessionID":"ses_abc","part":{"type":"step-finish","tokens":{"input":50,"output":9,"reasoning":0,"cache":{"read":0,"write":0}},"cost":0}}
{"type":"error","timestamp":7,"sessionID":"ses_abc","error":{"name":"APIError","data":{"message":"bad key"}}}
`

func TestOpenCodeParser(t *testing.T) {
	got := feedAll(OpenCode{}.NewParser(), opencodeFixture)
	var kinds []Kind
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	want := []Kind{KindSession, KindThinking, KindToolCall, KindToolResult, KindToolCall, KindToolResult, KindText, KindUsage, KindError}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %v\nwant    %v", kinds, want)
	}
	if got[0].SessionID != "ses_abc" || got[2].Tool != "flow_capture_setup" || got[2].Args != `{"id":"s1"}` || got[3].Result != "snap" {
		t.Errorf("session/tool = %+v %+v %+v", got[0], got[2], got[3])
	}
	if got[5].Err != "permission denied" || got[7].InputTokens != 50 || got[7].OutputTokens != 9 || got[8].Err != "bad key" {
		t.Errorf("error/usage = %+v %+v %+v", got[5], got[7], got[8])
	}
}

func TestOpenCodeCommand(t *testing.T) {
	o := OpenCode{binary{"/bin/opencode"}}
	cmd, err := o.Command(Request{Prompt: "-x $(y)", Dir: "/ind", MCPURL: "http://127.0.0.1:19836/mcp", SessionID: "ses_1", Model: "anthropic/claude", Policy: PolicyEdit})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/bin/opencode", "run", "--format", "json", "-s", "ses_1", "-m", "anthropic/claude", "\n-x $(y)"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("argv = %q", cmd.Args)
	}
	if cmd.Dir != "/ind" {
		t.Errorf("Dir = %q", cmd.Dir)
	}
	extra := cmd.Env[len(os.Environ()):]
	if len(extra) != 1 || !strings.HasPrefix(extra[0], "OPENCODE_CONFIG_CONTENT=") {
		t.Fatalf("env additions = %q", extra)
	}
	var cfg struct {
		MCP        map[string]map[string]any `json:"mcp"`
		Permission map[string]string         `json:"permission"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(extra[0], "OPENCODE_CONFIG_CONTENT=")), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.MCP["flow"]["url"] != "http://127.0.0.1:19836/mcp" || cfg.MCP["flow"]["type"] != "remote" || cfg.Permission["edit"] != "allow" || cfg.Permission["bash"] != "deny" {
		t.Errorf("config = %+v", cfg)
	}
}

func TestOpenCodeReadOnlyAndLimits(t *testing.T) {
	o := OpenCode{binary{"/bin/opencode"}}
	cmd, _ := o.Command(Request{Prompt: "hi"})
	if !strings.Contains(cmd.Env[len(cmd.Env)-1], `"edit":"deny"`) || strings.Contains(cmd.Env[len(cmd.Env)-1], `"mcp"`) {
		t.Errorf("default must be read-only with no MCP: %q", cmd.Env[len(cmd.Env)-1])
	}
	if _, err := o.Command(Request{Prompt: strings.Repeat("a", maxArgPrompt+1)}); err == nil {
		t.Error("oversized prompt accepted")
	}
	if _, err := o.Command(Request{MCPURL: "http://example.com/mcp"}); err == nil {
		t.Error("remote MCP accepted")
	}
}
