package agentcli

import (
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
)

// Fixture status: ASSUMED. The claude binary is not installed on the machine
// this was written on. The lines follow Claude Code's documented
// `--output-format stream-json` messages (system/init, assistant and user
// messages with content blocks, and the final result).
const claudeFixture = `
{"type":"system","subtype":"init","session_id":"sess-1","model":"m","tools":["Read"],"mcp_servers":[{"name":"flow","status":"connected"},{"name":"other","status":"failed"}]}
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
	want := []Kind{KindSession, KindError, KindThinking, KindText, KindToolCall, KindToolResult, KindToolResult, KindText, KindUsage, KindUsage, KindError}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %v\nwant    %v", kinds, want)
	}
	if got[0].SessionID != "sess-1" || got[1].Err != "MCP server other: failed" {
		t.Errorf("session/mcp = %+v %+v", got[0], got[1])
	}
	if got[4].Tool != "mcp__flow__capture_setup" || got[4].Args != `{"id":"s1"}` || got[5].Tool != "mcp__flow__capture_setup" || got[5].Result != "snap\nshot" {
		t.Errorf("tool = %+v %+v", got[4], got[5])
	}
	if got[6].Err != "nope" || got[8].InputTokens != 30 || got[10].Err != "error_max_turns" {
		t.Errorf("err/usage = %+v %+v %+v", got[6], got[8], got[10])
	}
}

func TestClaudeCommand(t *testing.T) {
	cmd, err := Claude{binary{"/bin/claude"}}.Command(Request{Prompt: "--evil $(x)", Dir: "/ind", MCPURL: "http://127.0.0.1:19836/mcp",
		SessionID: "sess-1", Model: "sonnet", SystemPrompt: "Use Flow.", Policy: PolicyEdit, AllowedTools: []string{"WebFetch"}, Env: []string{"A=1"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/bin/claude", "-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits",
		"--mcp-config", `{"mcpServers":{"flow":{"type":"http","url":"http://127.0.0.1:19836/mcp"}}}`,
		"--allowedTools", "Read,Grep,Glob,mcp__flow,WebFetch", "--resume", "sess-1", "--model", "sonnet", "--append-system-prompt", "Use Flow."}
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
	want := []string{"/bin/claude", "-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "default", "--allowedTools", "Read,Grep,Glob"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("argv = %q", cmd.Args)
	}
	if _, err := (Claude{binary{"/bin/claude"}}).Command(Request{MCPURL: "https://example.com/mcp"}); err == nil {
		t.Error("remote MCP accepted")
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
