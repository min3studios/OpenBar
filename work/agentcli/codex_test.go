package agentcli

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func feedAll(p Parser, lines string) []Event {
	var out []Event
	for _, l := range strings.Split(strings.TrimSpace(lines), "\n") {
		out = append(out, p.Feed([]byte(l))...)
	}
	return out
}

// Fixture status: ASSUMED. The event names (thread.started, turn.started,
// turn.completed, turn.failed, item.started/updated/completed and the item
// types agent_message, command_execution, mcp_tool_call, todo_list) were
// confirmed to exist in the installed codex 0.177.1 binary; the field layout
// follows Codex's published `codex exec --json` documentation. No model run was
// made, so none of these lines is a captured real transcript.
const codexFixture = `
{"type":"thread.started","thread_id":"0199a213-81c0-7800-8aa1-bbab2a035a53"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_0","type":"reasoning","text":"Looking at the setup"}}
{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"bash -lc ls","aggregated_output":"","status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"bash -lc ls","aggregated_output":"a.pine\n","exit_code":2,"status":"completed"}}
{"type":"item.started","item":{"id":"item_2","type":"mcp_tool_call","server":"flow","tool":"capture_setup","arguments":{"id":"s1"},"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_2","type":"mcp_tool_call","server":"flow","tool":"capture_setup","arguments":{"id":"s1"},"result":{"content":[{"type":"text","text":"snap"}]},"status":"completed"}}
{"type":"item.completed","item":{"id":"item_3","type":"agent_message","text":"All done."}}
{"type":"item.updated","item":{"id":"item_4","type":"todo_list","items":[]}}
this line is not json
{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":7}}
`

func TestCodexParser(t *testing.T) {
	got := feedAll(Codex{}.NewParser(), codexFixture)
	var kinds []Kind
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	want := []Kind{KindSession, KindThinking, KindToolCall, KindToolResult, KindToolCall, KindToolResult, KindText, KindUsage}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %v\nwant    %v", kinds, want)
	}
	if got[0].SessionID != "0199a213-81c0-7800-8aa1-bbab2a035a53" {
		t.Errorf("session = %q", got[0].SessionID)
	}
	if got[2].Tool != "shell" || got[2].Args != "bash -lc ls" || got[3].Result != "a.pine\n" || got[3].Err != "exit code 2" {
		t.Errorf("shell call/result = %+v / %+v", got[2], got[3])
	}
	if got[4].Tool != "flow.capture_setup" || got[4].Args != `{"id":"s1"}` || got[5].Result != "snap" || got[5].ToolID != "item_2" {
		t.Errorf("mcp call/result = %+v / %+v", got[4], got[5])
	}
	if got[7].InputTokens != 100 || got[7].OutputTokens != 7 {
		t.Errorf("usage = %+v", got[7])
	}
}

func TestCodexParserErrors(t *testing.T) {
	got := feedAll(Codex{}.NewParser(), `
{"type":"turn.failed","error":{"message":"not logged in"}}
{"type":"error","message":"stream broke"}
{"type":"item.completed","item":{"id":"i","type":"mcp_tool_call","server":"flow","tool":"x","error":{"message":"denied"}}}`)
	if len(got) != 4 || got[0].Err != "not logged in" || got[1].Err != "stream broke" || got[3].Err != "denied" {
		t.Errorf("events = %+v", got)
	}
}

func TestCodexCommand(t *testing.T) {
	c := Codex{binary{"/bin/codex"}}
	cmd, err := c.Command(Request{Prompt: "-rf $(x)", Dir: "/ind", MCPURL: "http://127.0.0.1:19836/mcp", Model: "gpt-x", SystemPrompt: "Be brief.", Env: []string{"A=1"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/bin/codex", "exec", "--json", "--skip-git-repo-check", "-s", "read-only", "-m", "gpt-x",
		"-c", `mcp_servers.flow.url="http://127.0.0.1:19836/mcp"`,
		"-c", `mcp_servers.flow.default_tools_approval_mode="approve"`, "-"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("argv = %q\nwant   %q", cmd.Args, want)
	}
	if cmd.Dir != "/ind" {
		t.Errorf("Dir = %q", cmd.Dir)
	}
	b, _ := io.ReadAll(cmd.Stdin)
	if string(b) != "Be brief.\n\n-rf $(x)" {
		t.Errorf("stdin = %q", b)
	}
	if want := append(os.Environ(), "A=1"); !reflect.DeepEqual(cmd.Env, want) {
		t.Errorf("env must be the inherited environment plus A=1 only")
	}
}

func TestCodexResumeAndEditPolicy(t *testing.T) {
	cmd, err := Codex{binary{"/bin/codex"}}.Command(Request{SessionID: "abc", Policy: PolicyEdit, Prompt: "more"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/bin/codex", "exec", "resume", "--json", "--skip-git-repo-check", "-c", `sandbox_mode="workspace-write"`, "abc", "-"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("argv = %q", cmd.Args)
	}
}

func TestCodexRejectsRemoteMCP(t *testing.T) {
	for _, u := range []string{"https://evil.example/mcp", "http://10.0.0.5:1/mcp", "file:///etc/passwd"} {
		if _, err := (Codex{binary{"/bin/codex"}}).Command(Request{MCPURL: u}); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}
