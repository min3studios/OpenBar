package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"candle/agentcli"
)

// chatRig is an app whose chat screen runs on fakes: the adapter, the probe
// and the terminal. The app's post queues, and drain runs the queue on the
// test's goroutine, as the window's thread would.
type chatRig struct {
	a        *application
	cs       *chatState
	mu       sync.Mutex
	queue    []func()
	terminal [][]string
	status   map[string]providerStatus
}

func newChatRig(t *testing.T) *chatRig {
	t.Helper()
	r := &chatRig{a: testApp(),
		status: map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}}}
	r.cs = &r.a.chat
	r.a.post = func(fn func()) {
		r.mu.Lock()
		r.queue = append(r.queue, func() { fn(); r.a.publishUI() })
		r.mu.Unlock()
	}
	r.cs.dir = t.TempDir()
	r.cs.adapter = func(string) (agentcli.Adapter, bool) { // never the real CLI
		t.Error("a CLI was asked for")
		return nil, false
	}
	r.cs.listModels = func(context.Context, string, string) ([]agentcli.Model, error) { // never the real CLI
		return nil, errors.New("no list in this test")
	}
	r.cs.probe = func(context.Context) map[string]providerStatus { return r.status }
	r.cs.async = func(f func()) { f() }
	r.cs.openTerminal = func(argv []string) error { r.terminal = append(r.terminal, argv); return nil }
	r.cs.signInArgv = func() []string { return []string{"claude", "auth", "login"} }
	t.Cleanup(r.cs.shutdown)
	return r
}

// drain runs what background work posted.
func (r *chatRig) drain() {
	for {
		r.mu.Lock()
		q := r.queue
		r.queue = nil
		r.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}

// settle drains until cond holds. It waits on real processes, so it polls.
func (r *chatRig) settle(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		r.drain()
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A provider that is not installed or is signed out takes no message, and
// checking again picks up the change.
func TestChatSessionGates(t *testing.T) {
	r := newChatRig(t)
	cs := r.cs
	r.status = map[string]providerStatus{}
	cs.show()
	if cs.gate("claude") != gateChecking {
		t.Fatalf("before the probe answers: %v", cs.gate("claude"))
	}
	r.drain()
	if cs.gate("claude") != gateNotInstalled || len(cs.detected()) != 0 {
		t.Fatalf("nothing installed: %v", cs.gate("claude"))
	}
	cs.send("hello")
	if len(cs.shown.Messages) != 0 {
		t.Fatal("a message went to a CLI that is not installed")
	}
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true}}
	cs.checkProviders()
	r.drain()
	if cs.gate("claude") != gateSignedOut {
		t.Fatalf("signed out: %v", cs.gate("claude"))
	}
	cs.send("hello")
	if len(cs.shown.Messages) != 0 {
		t.Fatal("a message went to a signed-out CLI")
	}
	cs.signIn()
	if len(r.terminal) != 1 || strings.Join(r.terminal[0], " ") != "claude auth login" {
		t.Errorf("terminal %v", r.terminal)
	}
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}}
	cs.checkProviders()
	r.drain()
	if cs.gate("claude") != gateReady {
		t.Fatalf("signed in: %v", cs.gate("claude"))
	}
}

// With the chosen CLI missing and another found, the screen takes the other.
func TestChatSessionPicksAFoundProvider(t *testing.T) {
	r := newChatRig(t)
	r.status = map[string]providerStatus{"codex": {Installed: true}}
	r.cs.show()
	r.drain()
	if r.cs.provider != "codex" || r.cs.live.Provider != "codex" || r.cs.gate("codex") != gateReady {
		t.Fatalf("provider %q, thread %q", r.cs.provider, r.cs.live.Provider)
	}
}
