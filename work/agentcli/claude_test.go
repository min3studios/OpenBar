package agentcli

import (
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Fixture status: ASSUMED. The claude binary is not installed on the machine
// this was written on. The line types (system/init, system/api_retry,
// stream_event text deltas, assistant and user messages, the final result)
// are the ones Anthropic's headless docs name; the exact content-block shapes,
// the stream_event envelope and the permission_denied fields are not
// documented there and are modeled on the Anthropic API streaming events.
const claudeFixture = `
{"type":"system","subtype":"init","session_id":"sess-1","model":"m","tools":["Read"],"mcp_servers":[{"name":"flow","status":"connected"},{"name":"other","status":"failed"}],"mcp_server_errors":[{"name":"other","type":"stdio","message":"spawn failed"}]}
{"type":"assistant","session_id":"sess-1","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Checking."},{"type":"tool_use","id":"toolu_1","name":"mcp__flow__capture_setup","input":{"id":"s1"}}]}}
{"type":"user","session_id":"sess-1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"snap"},{"type":"text","text":"shot"}]}]}}
{"type":"user","session_id":"sess-1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_2","content":"nope","is_error":true}]}}
{"type":"assistant","session_id":"sess-1","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}
{"type":"result","subtype":"success","is_error":false,"result":"Done.","session_id":"sess-1","usage":{"input_tokens":30,"output_tokens":5}}
{"type":"result","subtype":"error_max_turns","is_error":true,"result":"","session_id":"sess-1","usage":{"input_tokens":1,"output_tokens":1}}
`

func TestClaudeParser(t *testing.T) {
	got := feedAll(Claude{}.NewParser(), claudeFixture)
	var kinds []Kind
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	want := []Kind{KindSession, KindThinking, KindText, KindToolCall, KindToolResult, KindToolResult, KindText, KindUsage, KindUsage, KindError}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %v\nwant    %v", kinds, want)
	}
	if got[0].SessionID != "sess-1" || !reflect.DeepEqual(got[0].MCP, []MCPStatus{{"flow", "connected"}, {"other", "failed"}}) ||
		!reflect.DeepEqual(got[0].MCPErrors, []string{"other: spawn failed"}) {
		t.Errorf("session = %+v", got[0])
	}
	if got[3].Tool != "mcp__flow__capture_setup" || got[3].Args != `{"id":"s1"}` || got[4].Tool != "mcp__flow__capture_setup" || got[4].Result != "snap\nshot" {
		t.Errorf("tool = %+v %+v", got[3], got[4])
	}
	if got[5].Err != "nope" || got[7].InputTokens != 30 || got[9].Err != "error_max_turns" || got[9].Auth {
		t.Errorf("err/usage = %+v %+v %+v", got[5], got[7], got[9])
	}
}

func TestClaudeCommand(t *testing.T) {
	cmd, err := Claude{binary{"/bin/claude"}}.Command(Request{Prompt: "--evil $(x)", Dir: "/ind", MCPURL: "http://127.0.0.1:19836/mcp",
		SessionID: "sess-1", Model: "sonnet", SystemPrompt: "Use Flow.", Policy: PolicyEdit, AllowedTools: []string{"WebFetch"},
		MaxTurns: 7, Env: []string{"A=1"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/bin/claude", "-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", "acceptEdits", "--strict-mcp-config",
		"--mcp-config", `{"mcpServers":{"flow":{"type":"http","url":"http://127.0.0.1:19836/mcp"}}}`,
		"--allowedTools", "Read,Grep,Glob,mcp__flow,WebFetch", "--max-turns", "7",
		"--resume", "sess-1", "--model", "sonnet", "--append-system-prompt", "Use Flow."}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("argv = %q\nwant   %q", cmd.Args, want)
	}
	if b, _ := io.ReadAll(cmd.Stdin); string(b) != "--evil $(x)" {
		t.Errorf("stdin = %q", b)
	}
	if cmd.Dir != "/ind" || !reflect.DeepEqual(cmd.Env, append(os.Environ(), "A=1")) {
		t.Errorf("Dir = %q, env must be inherited plus A=1 only", cmd.Dir)
	}
}

func TestClaudeDefaultsAreReadOnly(t *testing.T) {
	cmd, _ := Claude{binary{"/bin/claude"}}.Command(Request{Prompt: "hi"})
	want := []string{"/bin/claude", "-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", "default", "--strict-mcp-config", "--allowedTools", "Read,Grep,Glob", "--disallowedTools", "Bash"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("argv = %q", cmd.Args)
	}
	for _, a := range cmd.Args {
		if a == "bypassPermissions" || a == "--dangerously-skip-permissions" || a == "--bare" {
			t.Errorf("forbidden flag %q", a)
		}
	}
	if _, err := (Claude{binary{"/bin/claude"}}).Command(Request{MCPURL: "https://example.com/mcp"}); err == nil {
		t.Error("remote MCP accepted")
	}
}

func TestClaudeEditKeepsBashOff(t *testing.T) {
	cmd, _ := Claude{binary{"/bin/claude"}}.Command(Request{Policy: PolicyEdit})
	for _, a := range cmd.Args {
		if a == "Bash" || strings.Contains(a, "Bash") {
			t.Errorf("Bash must not be allowed: %q", cmd.Args)
		}
	}
}

// Fixture status: ASSUMED envelope (see claudeFixture).
const claudeStreamFixture = `
{"type":"system","subtype":"init","session_id":"s2","mcp_servers":[{"name":"flow","status":"failed"}]}
{"type":"stream_event","session_id":"s2","parent_tool_use_id":null,"event":{"type":"message_start","message":{"role":"assistant"}}}
{"type":"stream_event","session_id":"s2","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}
{"type":"stream_event","session_id":"s2","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}}
{"type":"stream_event","session_id":"s2","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}}
{"type":"stream_event","session_id":"s2","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{"}}}
{"type":"assistant","session_id":"s2","message":{"content":[{"type":"text","text":"Hello"}]}}
{"type":"assistant","session_id":"s2","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"a"}}]}}
{"type":"stream_event","session_id":"s2","event":{"type":"message_start"}}
{"type":"assistant","session_id":"s2","message":{"content":[{"type":"text","text":"No partials here"}]}}
{"type":"system","subtype":"api_retry","attempt":2,"max_retries":5,"retry_delay_ms":1000,"error_status":529,"error":"overloaded","session_id":"s2"}
{"type":"system","subtype":"permission_denied","tool_name":"Bash","session_id":"s2"}
{"type":"future_thing","x":1}
not json
{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login","session_id":"s2","total_cost_usd":0.0123,"usage":{"input_tokens":3,"output_tokens":4}}
{"type":"result","subtype":"success","is_error":true,"result":"Rate limit reached","session_id":"s2"}
`

func TestClaudeParserStreaming(t *testing.T) {
	got := feedAll(Claude{}.NewParser(), claudeStreamFixture)
	type row struct {
		K     Kind
		Text  string
		Delta bool
	}
	var rows []row
	for _, e := range got {
		rows = append(rows, row{e.Kind, e.Text, e.Delta})
	}
	want := []row{
		{KindSession, "", false}, {KindError, "", false},
		{KindText, "Hel", true}, {KindText, "lo", true}, // the repeated "Hello" is suppressed
		{KindToolCall, "", false},
		{KindText, "No partials here", false}, // never streamed, so kept
		{KindStatus, "retrying (attempt 2 of 5)", false},
		{KindPermissionDenied, "", false},
		{KindUsage, "", false}, {KindError, "", false},
		{KindUsage, "", false}, {KindError, "", false},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %+v\nwant   %+v", rows, want)
	}
	if got[1].Err != "MCP server flow: failed" || got[7].Tool != "Bash" {
		t.Errorf("mcp/denied = %+v %+v", got[1], got[7])
	}
	if got[8].CostUSD != 0.0123 || got[8].OutputTokens != 4 {
		t.Errorf("usage = %+v", got[8])
	}
	if !got[9].Auth || got[9].Err != "Not logged in · Please run /login" {
		t.Errorf("auth error = %+v", got[9])
	}
	if got[11].Auth || got[11].Err != "Rate limit reached" {
		t.Errorf("rate limit error = %+v", got[11])
	}
}

func TestMissingBinary(t *testing.T) {
	t.Cleanup(func(old []string) func() { return func() { systemDirs = old } }(systemDirs))
	systemDirs = nil
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if _, err := (Claude{}).Command(Request{}); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v, want ErrNotInstalled", err)
	}
}
