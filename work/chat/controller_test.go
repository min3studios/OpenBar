package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"candle/agentcli"
)

// No test runs a real CLI. The test binary re-executes itself as the fake one
// (the pattern agentcli's tests use): TestMain sees CHAT_HELPER, prints the
// scripted events as JSON lines, optionally hangs, and exits.
func TestMain(m *testing.M) {
	if os.Getenv("CHAT_HELPER") != "" {
		fmt.Print(os.Getenv("CHAT_SCRIPT"))
		if os.Getenv("CHAT_HANG") != "" {
			time.Sleep(time.Minute)
		}
		code, _ := strconv.Atoi(os.Getenv("CHAT_EXIT"))
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// script is what one fake turn does.
type script struct {
	events []agentcli.Event
	hang   bool // stay alive after the events, until stopped
	exit   int
}

// fakeAdapter runs script n of its list for the n-th turn and records the requests.
type fakeAdapter struct {
	mu      sync.Mutex
	scripts []script
	reqs    []agentcli.Request
	failCmd error
}

func (f *fakeAdapter) Name() string { return "fake" }
func (f *fakeAdapter) Probe(context.Context) (agentcli.Info, error) {
	return agentcli.Info{Name: "fake", Installed: true}, nil
}
func (f *fakeAdapter) NewParser() agentcli.Parser                  { return jsonParser{} }
func (f *fakeAdapter) lookup(name string) (agentcli.Adapter, bool) { return f, name == "fake" }
func (f *fakeAdapter) requests() []agentcli.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agentcli.Request(nil), f.reqs...)
}

func (f *fakeAdapter) Command(req agentcli.Request) (*exec.Cmd, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failCmd != nil {
		return nil, f.failCmd
	}
	var s script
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
	cmd.Env = append(os.Environ(), "CHAT_HELPER=1", "GORACE=atexit_sleep_ms=0", "CHAT_SCRIPT="+sb.String(), "CHAT_EXIT="+strconv.Itoa(s.exit))
	if s.hang {
		cmd.Env = append(cmd.Env, "CHAT_HANG=1")
	}
	return cmd, nil
}

type jsonParser struct{}

func (jsonParser) Feed(line []byte) []agentcli.Event {
	var e agentcli.Event
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	return []agentcli.Event{e}
}

func text(s string) agentcli.Event { return agentcli.Event{Kind: agentcli.KindText, Text: s} }

type harness struct {
	c       *Controller
	f       *fakeAdapter
	store   *Store
	mu      sync.Mutex
	changes []string
}

func newHarness(t *testing.T, scripts ...script) *harness {
	t.Helper()
	h := &harness{f: &fakeAdapter{scripts: scripts}, store: NewStore(t.TempDir())}
	h.c = &Controller{Adapter: h.f.lookup, Store: h.store,
		OnChange: func(id string) { h.mu.Lock(); h.changes = append(h.changes, id); h.mu.Unlock() }}
	t.Cleanup(h.c.StopAll)
	return h
}

func wait(t *testing.T, c *Controller, id string) {
	t.Helper()
	done := make(chan struct{})
	go func() { c.Wait(id); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("turn never ended")
	}
}

func TestSendStreamsIntoThreadAndSaves(t *testing.T) {
	h := newHarness(t, script{events: []agentcli.Event{
		{Kind: agentcli.KindSession, SessionID: "S1"},
		{Kind: agentcli.KindToolCall, Tool: "mcp__flow__chart_state", ToolID: "t1", Args: `{}`},
		{Kind: agentcli.KindToolResult, ToolID: "t1", Result: "{}"},
		{Kind: agentcli.KindUsage, InputTokens: 5},
		{Kind: "from_the_future"},
		text("Price rejected the POC."),
	}})
	th := NewThread("fake", "", "")
	attach := []Attachment{{Kind: "symbol", Label: "BTCUSDT.P", Data: map[string]any{"interval": "5m"}}}
	opt := SendOptions{Dir: "/w", MCPURL: "http://127.0.0.1:1/mcp", Model: "m1", Effort: "high", Policy: agentcli.PolicyEdit}
	if err := h.c.Send(context.Background(), th, "Why?", attach, opt); err != nil {
		t.Fatal(err)
	}
	wait(t, h.c, th.ID)

	if th.CLISession != "S1" || th.Model != "m1" || th.Effort != "high" || th.Dir != "/w" || th.Title != "Why?" {
		t.Errorf("thread = %+v", th)
	}
	m := th.Messages[1]
	if m.Streaming || m.Err != "" || len(m.Parts) != 2 || m.Parts[0].Tool.State != ToolOK || m.Parts[1].Text != "Price rejected the POC." {
		t.Errorf("assistant = %+v", m)
	}
	req := h.f.requests()[0]
	if !strings.HasPrefix(req.Prompt, "Why?\n\n<flow-context>\n- symbol: BTCUSDT.P {\"interval\":\"5m\"}\n</flow-context>") ||
		req.Dir != "/w" || req.MCPURL != opt.MCPURL || req.Model != "m1" || req.Effort != "high" || req.Policy != agentcli.PolicyEdit ||
		req.SystemPrompt != SystemPrompt() || req.SessionID != "" {
		t.Errorf("request = %+v", req)
	}
	got, err := h.store.Load(th.ID)
	if err != nil || got.CLISession != "S1" || got.Effort != "high" || got.Messages[1].Streaming || len(got.Messages[1].Parts) != 2 {
		t.Errorf("stored = %+v, %v", got, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.changes) < 2 || h.changes[0] != th.ID {
		t.Errorf("changes = %v", h.changes)
	}
}

func TestUserMessageIsOnDiskBeforeTheCLIAnswers(t *testing.T) {
	h := newHarness(t, script{hang: true})
	th := NewThread("fake", "", "")
	if err := h.c.Send(context.Background(), th, "do not lose me", nil, SendOptions{}); err != nil {
		t.Fatal(err)
	}
	got, err := h.store.Load(th.ID) // read back from disk, before any event
	if err != nil {
		t.Fatal(err)
	}
	if got.Messages[0].Parts[0].Text != "do not lose me" {
		t.Errorf("stored = %+v", got.Messages)
	}
	if !h.c.Stop(th.ID) {
		t.Fatal("Stop = false")
	}
	wait(t, h.c, th.ID)
	got, _ = h.store.Load(th.ID)
	if m := got.Messages[1]; !m.Stopped || m.Err != "" || m.Streaming {
		t.Errorf("stopped message = %+v", m)
	}
	if h.c.Stop(th.ID) {
		t.Error("Stop on an idle thread = true")
	}
}

func TestSecondSendWhileRunningIsBusy(t *testing.T) {
	h := newHarness(t, script{hang: true}, script{events: []agentcli.Event{text("fine")}})
	th := NewThread("fake", "", "")
	if err := h.c.Send(context.Background(), th, "one", nil, SendOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := h.c.Send(context.Background(), th, "two", nil, SendOptions{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second Send = %v", err)
	}
	if !h.c.Running(th.ID) || h.c.Snapshot(th.ID) == nil || len(h.c.Snapshot(th.ID).Messages) != 2 {
		t.Error("the busy Send changed the thread")
	}
	h.c.Stop(th.ID)
	wait(t, h.c, th.ID)
	if err := h.c.Send(context.Background(), th, "three", nil, SendOptions{}); err != nil {
		t.Fatalf("Send after stop = %v", err)
	}
	wait(t, h.c, th.ID)
	if len(th.Messages) != 4 || th.Messages[3].Parts[0].Text != "fine" {
		t.Errorf("messages = %d", len(th.Messages))
	}
}

func TestSecondTurnResumesTheCLISession(t *testing.T) {
	h := newHarness(t,
		script{events: []agentcli.Event{{Kind: agentcli.KindSession, SessionID: "S9"}, text("a")}},
		script{events: []agentcli.Event{text("b")}})
	th := NewThread("fake", "", "")
	for _, q := range []string{"first", "second"} {
		if err := h.c.Send(context.Background(), th, q, nil, SendOptions{}); err != nil {
			t.Fatal(err)
		}
		wait(t, h.c, th.ID)
	}
	reqs := h.f.requests()
	if reqs[0].SessionID != "" || reqs[1].SessionID != "S9" {
		t.Errorf("sessions = %q, %q", reqs[0].SessionID, reqs[1].SessionID)
	}
	if reqs[1].Prompt != "second" {
		t.Errorf("prompt without attachments = %q", reqs[1].Prompt)
	}
}
