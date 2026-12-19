package chat

import (
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"candle/agentcli"
)

// fixClock makes ids and times deterministic for the test.
func fixClock(t *testing.T) {
	t.Helper()
	oldNow, oldID := now, newID
	var n atomic.Int64
	now = func() time.Time { return time.UnixMilli(1_700_000_000_000 + n.Add(1)) }
	var ids atomic.Int64
	newID = func() string { return "id" + strconv.FormatInt(ids.Add(1), 10) }
	t.Cleanup(func() { now, newID = oldNow, oldID })
}

func turn(prompt string, evs ...Event) *Thread {
	th := NewThread("claude", "", "")
	th.BeginTurn(prompt, nil)
	for _, e := range evs {
		th.Apply(e)
	}
	return th
}

func asst(th *Thread) Message { return th.Messages[len(th.Messages)-1] }

func texts(m Message) []string {
	var out []string
	for _, p := range m.Parts {
		if p.Kind == PartText {
			out = append(out, p.Text)
		}
	}
	return out
}

func TestApplyText(t *testing.T) {
	tests := []struct {
		name string
		evs  []Event
		want []string
	}{
		{"deltas coalesce", []Event{{Kind: EvText, Text: "Hel", Delta: true}, {Kind: EvText, Text: "lo", Delta: true}}, []string{"Hello"}},
		{"full after deltas is kept once", []Event{{Kind: EvText, Text: "Hel", Delta: true}, {Kind: EvText, Text: "lo", Delta: true}, {Kind: EvText, Text: "Hello"}}, []string{"Hello"}},
		{"full differing only in trailing space", []Event{{Kind: EvText, Text: "Hi", Delta: true}, {Kind: EvText, Text: "Hi\n"}}, []string{"Hi\n"}},
		{"full longer than streamed replaces it", []Event{{Kind: EvText, Text: "Hel", Delta: true}, {Kind: EvText, Text: "Hello there"}}, []string{"Hello there"}},
		{"full messages are paragraphs", []Event{{Kind: EvText, Text: "a"}, {Kind: EvText, Text: "b"}}, []string{"a\n\nb"}},
		{"tool splits text", []Event{{Kind: EvText, Text: "a"}, {Kind: EvToolCall, Tool: "Read", ToolID: "1"}, {Kind: EvText, Text: "b"}}, []string{"a", "b"}},
		{"deltas around a tool then fulls", []Event{
			{Kind: EvText, Text: "one", Delta: true}, {Kind: EvToolCall, Tool: "Read", ToolID: "1"},
			{Kind: EvText, Text: "two", Delta: true}, {Kind: EvText, Text: "one"}, {Kind: EvText, Text: "two"}}, []string{"one", "two"}},
		{"empty text ignored", []Event{{Kind: EvText}}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := texts(asst(turn("q", tc.evs...)))
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("texts = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestApplyToolLifecycle(t *testing.T) {
	th := turn("q",
		Event{Kind: EvToolCall, Tool: "Read", ToolID: "a", Args: `{"file_path":"/x/main.go"}`},
		Event{Kind: EvToolCall, Tool: "Grep", ToolID: "b", Args: `{"pattern":"ema"}`},
		Event{Kind: EvToolResult, ToolID: "b", Result: "3 hits"},
	)
	tools := func() []*ToolCall {
		var out []*ToolCall
		for _, p := range asst(th).Parts {
			if p.Tool != nil {
				out = append(out, p.Tool)
			}
		}
		return out
	}
	if g := tools(); len(g) != 2 || g[0].State != ToolRunning || g[1].State != ToolOK || g[1].Result != "3 hits" || g[0].Summary != "Read main.go" || g[1].Summary != `Grep "ema"` {
		t.Fatalf("tools after b = %+v %+v", g[0], g[1])
	}
	th.Apply(Event{Kind: EvToolResult, ToolID: "a", Err: "denied"})
	if g := tools(); g[0].State != ToolError || g[0].Result != "denied" {
		t.Errorf("a = %+v", g[0])
	}
	th.Apply(Event{Kind: EvToolResult, ToolID: "zzz", Tool: "Bash", Result: "orphan"})
	if g := tools(); len(g) != 3 || g[2].Name != "Bash" || g[2].State != ToolOK {
		t.Errorf("orphan result = %+v", g)
	}
}

func TestApplyToolResultWithoutIDMatchesByName(t *testing.T) {
	th := turn("q", Event{Kind: EvToolCall, Tool: "Read"}, Event{Kind: EvToolCall, Tool: "Grep"},
		Event{Kind: EvToolResult, Tool: "Read", Result: "ok"})
	if p := asst(th).Parts; p[0].Tool.State != ToolOK || p[1].Tool.State != ToolRunning || p[0].Tool.ID == "" {
		t.Errorf("parts = %+v %+v", p[0].Tool, p[1].Tool)
	}
}

func TestToolResultTruncatedOnRuneBoundary(t *testing.T) {
	big := strings.Repeat("é", MaxResultBytes) // two bytes each
	th := turn("q", Event{Kind: EvToolCall, Tool: "Read", ToolID: "a"}, Event{Kind: EvToolResult, ToolID: "a", Result: big})
	tc := asst(th).Parts[0].Tool
	if !tc.Truncated || len(tc.Result) > MaxResultBytes || strings.ToValidUTF8(tc.Result, "") != tc.Result {
		t.Errorf("truncated=%v len=%d", tc.Truncated, len(tc.Result))
	}
}

func TestApplyErrorAndDone(t *testing.T) {
	th := turn("q",
		Event{Kind: EvStatus, Text: "thinking"}, Event{Kind: EvStatus, Text: "still thinking"},
		Event{Kind: EvText, Text: "partial", Delta: true},
		Event{Kind: EvToolCall, Tool: "Read", ToolID: "a"},
		Event{Kind: EvError, Err: "boom"},
		Event{Kind: EvSession, SessionID: "s1"},
		Event{Kind: EvDone, Err: "boom", CostUSD: 0.02, SessionID: "s2"},
	)
	m := asst(th)
	if m.Streaming || m.Err != "boom" || m.Cost != 0.02 || th.CLISession != "s2" || m.Stopped {
		t.Errorf("message = %+v session %q", m, th.CLISession)
	}
	if len(m.Parts) != 2 || m.Parts[0].Text != "partial" || m.Parts[1].Tool.State != ToolError {
		t.Errorf("parts after done = %+v", m.Parts)
	}
	th.Apply(Event{Kind: EvDone}) // a second done changes nothing
	if len(th.Messages) != 2 {
		t.Errorf("messages = %d", len(th.Messages))
	}
}

func TestStoppedIsNotAnError(t *testing.T) {
	m := asst(turn("q", Event{Kind: EvText, Text: "x"}, Event{Kind: EvDone, Err: "context canceled", Stopped: true}))
	if !m.Stopped || m.Err != "" {
		t.Errorf("message = %+v", m)
	}
}

func TestErrorWithoutTurnStartsMessage(t *testing.T) {
	th := NewThread("claude", "", "")
	th.Apply(Event{Kind: EvError, Err: "no cli"})
	th.Apply(Event{Kind: EvDone})
	if len(th.Messages) != 1 || th.Messages[0].Err != "no cli" || th.Messages[0].Streaming {
		t.Errorf("messages = %+v", th.Messages)
	}
}

func TestBeginTurn(t *testing.T) {
	fixClock(t)
	th := NewThread("claude", "opus", "/w")
	data := map[string]any{"symbol": "BTCUSDT.P"}
	th.BeginTurn("  \n  Why did price reject here?\nsecond line", []Attachment{{Kind: "symbol", Label: "BTCUSDT.P", Data: data}})
	data["symbol"] = "changed"
	if th.Title != "Why did price reject here?" || len(th.Messages) != 2 {
		t.Fatalf("title %q messages %d", th.Title, len(th.Messages))
	}
	u := th.Messages[0]
	if u.Role != RoleUser || len(u.Parts) != 2 || u.Parts[1].Attach.Data["symbol"] != "BTCUSDT.P" {
		t.Errorf("user = %+v", u)
	}
	if a := th.Messages[1]; a.Role != RoleAssistant || !a.Streaming {
		t.Errorf("assistant = %+v", a)
	}
	th.BeginTurn("other", nil)
	if th.Title != "Why did price reject here?" {
		t.Errorf("title changed to %q", th.Title)
	}
}

func TestDeriveTitle(t *testing.T) {
	long := strings.Repeat("ab ", 40)
	tests := map[string]string{"": "", " \n\t": "", "hi  there\nbye": "hi there", "\n\nsecond": "second"}
	for in, want := range tests {
		if got := DeriveTitle(in); got != want {
			t.Errorf("DeriveTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if got := DeriveTitle(long); len([]rune(got)) != MaxTitleRunes || !strings.HasSuffix(got, "…") {
		t.Errorf("long title = %q (%d runes)", got, len([]rune(got)))
	}
}

func TestFromAgent(t *testing.T) {
	for _, tc := range []struct {
		in   agentcli.Event
		want EventKind
		ok   bool
	}{
		{agentcli.Event{Kind: agentcli.KindText, Text: "x"}, EvText, true},
		{agentcli.Event{Kind: agentcli.KindThinking, Text: "x"}, EvStatus, true},
		{agentcli.Event{Kind: agentcli.KindToolCall}, EvToolCall, true},
		{agentcli.Event{Kind: agentcli.KindToolResult, Err: "e"}, EvToolResult, true},
		{agentcli.Event{Kind: agentcli.KindSession, SessionID: "s"}, EvSession, true},
		{agentcli.Event{Kind: agentcli.KindError}, EvError, true},
		{agentcli.Event{Kind: agentcli.KindDone}, EvDone, true},
		{agentcli.Event{Kind: agentcli.KindUsage}, "", false},
		{agentcli.Event{Kind: agentcli.KindUsage, CostUSD: 0.02}, EvCost, true},
		{agentcli.Event{Kind: agentcli.KindStatus, Text: "retrying"}, EvStatus, true},
		{agentcli.Event{Kind: agentcli.KindPermissionDenied, Tool: "Bash"}, EvToolResult, true},
		{agentcli.Event{Kind: "from_the_future"}, "", false},
	} {
		if got, ok := FromAgent(tc.in); ok != tc.ok || got.Kind != tc.want {
			t.Errorf("FromAgent(%q) = %q, %v", tc.in.Kind, got.Kind, ok)
		}
	}
}

func TestCloneSharesNothing(t *testing.T) {
	th := turn("q", Event{Kind: EvToolCall, Tool: "Read", ToolID: "a"})
	th.Messages[0].Parts = append(th.Messages[0].Parts, Part{Kind: PartAttachment, Attach: &Attachment{Kind: "note", Data: map[string]any{"k": 1}}})
	c := th.Clone()
	c.Messages[1].Parts[0].Tool.State = ToolOK
	c.Messages[0].Parts[1].Attach.Data["k"] = 2
	c.Messages[0].Parts[0].Text = "changed"
	if th.Messages[1].Parts[0].Tool.State != ToolRunning || th.Messages[0].Parts[1].Attach.Data["k"] != 1 || th.Messages[0].Parts[0].Text != "q" {
		t.Error("clone aliases the original")
	}
}

func TestToolCallNeverStoresSecrets(t *testing.T) {
	th := turn("q", Event{Kind: EvToolCall, Tool: "Bash", ToolID: "a", Args: `{"command":"deploy --token s3cr3t","secret":"s3cr3t"}`})
	tc := asst(th).Parts[0].Tool
	if strings.Contains(tc.ArgsJSON+tc.Summary, "s3cr3t") {
		t.Errorf("secret leaked: %+v", tc)
	}
}

func TestAgentDeltaCostAndDenial(t *testing.T) {
	th := NewThread("claude", "", "")
	th.BeginTurn("q", nil)
	for _, in := range []agentcli.Event{
		{Kind: agentcli.KindText, Text: "Hel", Delta: true},
		{Kind: agentcli.KindText, Text: "lo", Delta: true},
		{Kind: agentcli.KindText, Text: "Hello"},
		{Kind: agentcli.KindPermissionDenied, Tool: "Bash"},
		{Kind: agentcli.KindUsage, CostUSD: 0.03},
		{Kind: agentcli.KindDone},
	} {
		if ev, ok := FromAgent(in); ok {
			th.Apply(ev)
		}
	}
	m := th.Messages[len(th.Messages)-1]
	if m.Cost != 0.03 {
		t.Errorf("cost = %v", m.Cost)
	}
	var texts, denied int
	for _, p := range m.Parts {
		if p.Kind == PartText && p.Text == "Hello" {
			texts++
		}
		if p.Tool != nil && p.Tool.Name == "Bash" && p.Tool.State == ToolError {
			denied++
		}
	}
	if texts != 1 || denied != 1 {
		t.Errorf("text once = %d, denied row = %d, parts %+v", texts, denied, m.Parts)
	}
}
