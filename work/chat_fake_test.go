package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"candle/agentcli"
)

// No test runs a real CLI or opens a real terminal. The test binary
// re-executes itself as the fake CLI (as the chat and agentcli tests do):
// TestMain sees FLOW_CHAT_HELPER, prints the scripted events as JSON lines,
// optionally stays alive, and exits.
func TestMain(m *testing.M) {
	if os.Getenv("FLOW_CHAT_HELPER") != "" {
		fmt.Print(os.Getenv("FLOW_CHAT_SCRIPT"))
		if os.Getenv("FLOW_CHAT_HANG") != "" {
			time.Sleep(time.Minute)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// chatScript is what one fake turn says; hang keeps the process alive until
// the turn is stopped.
type chatScript struct {
	events []agentcli.Event
	hang   bool
}

// fakeChatAdapter plays its scripts in turn and records the requests.
type fakeChatAdapter struct {
	mu      sync.Mutex
	scripts []chatScript
	reqs    []agentcli.Request
}

func (f *fakeChatAdapter) Name() string { return "claude" }
func (f *fakeChatAdapter) Probe(context.Context) (agentcli.Info, error) {
	return agentcli.Info{Name: "claude", Installed: true}, nil
}
func (f *fakeChatAdapter) NewParser() agentcli.Parser { return fakeJSONParser{} }
func (f *fakeChatAdapter) lookup(name string) (agentcli.Adapter, bool) {
	return f, name == "claude"
}
func (f *fakeChatAdapter) requests() []agentcli.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agentcli.Request(nil), f.reqs...)
}

func (f *fakeChatAdapter) Command(req agentcli.Request) (*exec.Cmd, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var s chatScript
	if n := len(f.reqs); n < len(f.scripts) {
		s = f.scripts[n]
	}
	f.reqs = append(f.reqs, req)
	var sb strings.Builder
	for _, e := range s.events {
		b, _ := json.Marshal(e)
		sb.Write(b)
		sb.WriteByte('\n')
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "FLOW_CHAT_HELPER=1", "GORACE=atexit_sleep_ms=0", "FLOW_CHAT_SCRIPT="+sb.String())
	if s.hang {
		cmd.Env = append(cmd.Env, "FLOW_CHAT_HANG=1")
	}
	return cmd, nil
}

type fakeJSONParser struct{}

func (fakeJSONParser) Feed(line []byte) []agentcli.Event {
	var e agentcli.Event
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	return []agentcli.Event{e}
}

func chatSay(s string) agentcli.Event { return agentcli.Event{Kind: agentcli.KindText, Text: s} }

// chatToolTurn is a turn that reads a tool, answers, and ends.
func chatToolTurn(answer string) chatScript {
	return chatScript{events: []agentcli.Event{
		{Kind: agentcli.KindToolCall, Tool: "Read", ToolID: "t1", Args: `{"file_path":"notes.txt"}`},
		{Kind: agentcli.KindToolResult, Tool: "Read", ToolID: "t1", Result: "RESULT-BODY"},
		chatSay(answer),
	}}
}

// fakeRig is a chatRig whose CLI is the fake one.
type fakeRig struct {
	*chatRig
	ad *fakeChatAdapter
}

func newFakeRig(t *testing.T, scripts ...chatScript) *fakeRig {
	t.Helper()
	r := &fakeRig{chatRig: newChatRig(t), ad: &fakeChatAdapter{scripts: scripts}}
	r.cs.adapter = r.ad.lookup
	return r
}
