package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"candle/agentcli"
)

func TestFailedTurnKeepsTheErrorAndSaves(t *testing.T) {
	h := newHarness(t, script{events: []agentcli.Event{text("partial"), {Kind: agentcli.KindError, Err: "rate limited"}}, exit: 1})
	th := NewThread("fake", "", "")
	if err := h.c.Send(context.Background(), th, "q", nil, SendOptions{}); err != nil {
		t.Fatal(err)
	}
	wait(t, h.c, th.ID)
	got, _ := h.store.Load(th.ID)
	m := got.Messages[1]
	if m.Streaming || !strings.Contains(m.Err, "rate limited") || !strings.Contains(m.Err, "exit status 1") || m.Parts[0].Text != "partial" {
		t.Errorf("message = %+v", m)
	}
}

func TestStartFailureIsOnTheThreadAndNotBusy(t *testing.T) {
	h := newHarness(t)
	h.f.failCmd = agentcli.ErrNotInstalled
	th := NewThread("fake", "", "")
	err := h.c.Send(context.Background(), th, "q", nil, SendOptions{})
	if !errors.Is(err, agentcli.ErrNotInstalled) {
		t.Fatalf("Send = %v", err)
	}
	if m := th.Messages[1]; m.Streaming || !strings.Contains(m.Err, "not installed") {
		t.Errorf("message = %+v", m)
	}
	if h.c.Running(th.ID) {
		t.Error("still running")
	}
	if got, err := h.store.Load(th.ID); err != nil || got.Messages[0].Parts[0].Text != "q" {
		t.Errorf("stored = %v", err)
	}
}

func TestSendRefusals(t *testing.T) {
	h := newHarness(t)
	th := NewThread("nope", "", "")
	if err := h.c.Send(context.Background(), th, "q", nil, SendOptions{}); !errors.Is(err, ErrNoProvider) {
		t.Errorf("unknown provider = %v", err)
	}
	th.Provider = "fake"
	if err := h.c.Send(context.Background(), th, " \n", nil, SendOptions{}); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty = %v", err)
	}
	if len(th.Messages) != 0 || len(h.f.requests()) != 0 {
		t.Error("a refused Send changed something")
	}
}

func TestSnapshotWhileStreamingIsRaceFree(t *testing.T) {
	var evs []agentcli.Event
	for i := 0; i < 300; i++ {
		evs = append(evs, text("x"))
	}
	h := newHarness(t, script{events: evs})
	var mu sync.Mutex
	var running []bool
	h.c.OnChange = func(id string) { mu.Lock(); running = append(running, h.c.Running(id)); mu.Unlock() }
	th := NewThread("fake", "", "")
	if err := h.c.Send(context.Background(), th, "q", nil, SendOptions{}); err != nil {
		t.Fatal(err)
	}
	for h.c.Running(th.ID) {
		if s := h.c.Snapshot(th.ID); s != nil {
			_ = len(s.Messages[1].Parts)
		}
	}
	wait(t, h.c, th.ID)
	if got := strings.Count(th.Messages[1].Parts[0].Text, "x"); got != 300 {
		t.Errorf("x count = %d", got)
	}
	time.Sleep(2 * notifyEvery) // a late timer must not call again
	mu.Lock()
	defer mu.Unlock()
	if n := len(running); n < 2 || n > 300 || running[n-1] {
		t.Errorf("OnChange called %d times, last while running = %v", n, running[n-1])
	}
}
