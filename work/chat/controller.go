package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"candle/agentcli"
)

// What Send refuses for.
var (
	ErrBusy       = errors.New("chat: this thread already has a turn running")
	ErrEmpty      = errors.New("chat: nothing to send")
	ErrNoProvider = errors.New("chat: no such provider")
)

// SendOptions is how one turn runs.
type SendOptions struct {
	Dir          string // the CLI's working directory; empty keeps the thread's
	MCPURL       string // Flow's loopback MCP endpoint
	Model        string // empty keeps the thread's
	Effort       string // empty keeps the thread's
	SystemPrompt string // empty means SystemPrompt()
	Policy       agentcli.Policy
	AllowedTools []string
	Timeout      time.Duration
}

const (
	notifyEvery = 40 * time.Millisecond // repaint rate while text streams
	saveEvery   = 2 * time.Second       // how stale the file may get mid-turn
)

// Controller runs turns of threads through the user's own CLI, one at a time
// per thread. Set the exported fields before the first Send.
//
// While a turn runs the Controller owns its Thread: its goroutine changes it
// as events arrive. Read it only through View or Snapshot until the turn is
// over, which is when OnChange has been called for it with Running false.
// OnChange is called from the controller's goroutines, never with a lock held;
// a UI must hand the id to its own thread and call Snapshot there.
type Controller struct {
	// Adapter finds the CLI adapter for a provider name.
	Adapter func(name string) (agentcli.Adapter, bool)
	// Store, when set, keeps every thread: at turn start (so nothing typed is
	// lost), every few seconds during the turn, and when it ends or is stopped.
	Store *Store
	// OnChange is told a thread changed. Optional.
	OnChange func(threadID string)
	// OnSaveError is told when a save failed. Optional.
	OnSaveError func(threadID string, err error)

	mu   sync.Mutex
	runs map[string]*run
}

// run is one turn in flight.
type run struct {
	mu       sync.Mutex // guards t, stopped and lastSave
	t        *Thread
	stopped  bool
	lastSave time.Time
	cancel   context.CancelFunc
	done     chan struct{}
}

// Send starts a turn: the user's words and attachments are added to t, saved,
// and sent to t.Provider's CLI, resuming t.CLISession when there is one. It
// returns once the CLI has started; events then flow into t until the turn
// ends. ctx bounds the turn, not just this call. A second Send for the same
// thread while a turn runs returns ErrBusy and changes nothing.
func (c *Controller) Send(ctx context.Context, t *Thread, prompt string, attach []Attachment, opt SendOptions) error {
	if strings.TrimSpace(prompt) == "" && len(attach) == 0 {
		return ErrEmpty
	}
	ad, ok := c.Adapter(t.Provider)
	if !ok {
		return fmt.Errorf("%w: %q", ErrNoProvider, t.Provider)
	}
	if t.ID == "" {
		t.ID = "c" + newID()
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &run{t: t, cancel: cancel, done: make(chan struct{}), lastSave: time.Now()}
	c.mu.Lock()
	if c.runs[t.ID] != nil {
		c.mu.Unlock()
		cancel()
		return ErrBusy
	}
	if c.runs == nil {
		c.runs = map[string]*run{}
	}
	c.runs[t.ID] = r
	c.mu.Unlock()

	r.mu.Lock()
	if opt.Model != "" {
		t.Model = opt.Model
	}
	if opt.Effort != "" {
		t.Effort = opt.Effort
	}
	if opt.Dir != "" {
		t.Dir = opt.Dir
	}
	req := agentcli.Request{
		Prompt: BuildPrompt(prompt, attach), Dir: t.Dir, MCPURL: opt.MCPURL, SessionID: t.CLISession, Model: t.Model, Effort: t.Effort,
		SystemPrompt: cmpOr(opt.SystemPrompt, SystemPrompt()), Policy: opt.Policy, AllowedTools: opt.AllowedTools, Timeout: opt.Timeout,
	}
	t.BeginTurn(prompt, attach)
	c.save(r)
	r.mu.Unlock()
	c.changed(t.ID)

	ag, err := agentcli.Start(ctx, ad, req)
	if err != nil {
		r.mu.Lock()
		t.Apply(Event{Kind: EvError, Err: err.Error()})
		t.Apply(Event{Kind: EvDone})
		c.save(r)
		r.mu.Unlock()
		c.finish(r)
		return err
	}
	go c.pump(r, ag)
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// pump moves one run's events into its thread.
func (c *Controller) pump(r *run, ag *agentcli.Run) {
	id := r.t.ID
	n := &notifier{fire: func() { c.changed(id) }}
	for ev := range ag.Events() {
		ce, ok := FromAgent(ev)
		if !ok {
			continue // a kind that changes nothing, or one this build does not know
		}
		r.mu.Lock()
		if r.stopped {
			if ce.Kind == EvError {
				r.mu.Unlock()
				continue // the killed CLI's stderr, not a failure
			}
			if ce.Kind == EvDone && ce.Err != "" {
				ce.Err, ce.Stopped = "", true
			}
		}
		r.t.Apply(ce)
		urgent := ce.Kind != EvText && ce.Kind != EvStatus
		if ce.Kind == EvError || ce.Kind == EvDone || time.Since(r.lastSave) >= saveEvery {
			c.save(r)
		}
		r.mu.Unlock()
		n.poke(urgent)
	}
	_ = ag.Wait()
	r.mu.Lock()
	if m := r.t.current(false); m != nil { // the stream ended without a done
		d := Event{Kind: EvDone, Err: "the CLI ended without finishing the turn", Stopped: r.stopped}
		if r.stopped {
			d.Err = ""
		}
		r.t.Apply(d)
	}
	c.save(r)
	r.mu.Unlock()
	n.close()
	c.finish(r)
}

// finish ends the run: later reads of the thread need no lock, and OnChange
// is told one last time.
func (c *Controller) finish(r *run) {
	r.cancel()
	c.mu.Lock()
	delete(c.runs, r.t.ID)
	c.mu.Unlock()
	close(r.done)
	c.changed(r.t.ID)
}

// save writes the run's thread; the caller holds r.mu.
func (c *Controller) save(r *run) {
	r.lastSave = time.Now()
	if c.Store == nil {
		return
	}
	if err := c.Store.Save(r.t); err != nil && c.OnSaveError != nil {
		c.OnSaveError(r.t.ID, err)
	}
}

func (c *Controller) changed(id string) {
	if c.OnChange != nil {
		c.OnChange(id)
	}
}

// Stop ends the running turn of a thread, keeping what it said so far and
// saving it. It reports whether a turn was running. Wait for the turn to
// settle with Wait.
func (c *Controller) Stop(threadID string) bool {
	r := c.get(threadID)
	if r == nil {
		return false
	}
	r.mu.Lock()
	r.stopped = true
	c.save(r)
	r.mu.Unlock()
	r.cancel()
	return true
}

// StopAll stops every running turn, for when the app quits.
func (c *Controller) StopAll() {
	c.mu.Lock()
	ids := make([]string, 0, len(c.runs))
	for id := range c.runs {
		ids = append(ids, id)
	}
	c.mu.Unlock()
	for _, id := range ids {
		c.Stop(id)
	}
}

// Running reports whether a turn of the thread is in flight.
func (c *Controller) Running(threadID string) bool { return c.get(threadID) != nil }

// Wait blocks until no turn of the thread is running.
func (c *Controller) Wait(threadID string) {
	if r := c.get(threadID); r != nil {
		<-r.done
	}
}

func (c *Controller) get(id string) *run {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runs[id]
}

// View calls fn with the thread of a running turn while holding its lock, and
// reports true. With no turn running it reports false and does not call fn:
// the thread is then the caller's alone.
func (c *Controller) View(threadID string, fn func(*Thread)) bool {
	r := c.get(threadID)
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(r.t)
	return true
}

// Snapshot is a copy of a running thread that the caller may keep and read
// freely, or nil when no turn is running.
func (c *Controller) Snapshot(threadID string) *Thread {
	var out *Thread
	c.View(threadID, func(t *Thread) { out = t.Clone() })
	return out
}

// notifier turns a burst of changes into at most one call per notifyEvery,
// with a trailing call so the last change is always shown.
type notifier struct {
	fire   func()
	mu     sync.Mutex
	last   time.Time
	timer  *time.Timer
	closed bool
}

func (n *notifier) poke(now bool) {
	n.mu.Lock()
	wait := notifyEvery - time.Since(n.last)
	switch {
	case n.closed:
		n.mu.Unlock()
	case now || wait <= 0:
		n.last = time.Now()
		n.mu.Unlock()
		n.fire()
	case n.timer == nil:
		n.timer = time.AfterFunc(wait, func() {
			n.mu.Lock()
			n.timer = nil
			stop := n.closed
			n.last = time.Now()
			n.mu.Unlock()
			if !stop {
				n.fire()
			}
		})
		n.mu.Unlock()
	default:
		n.mu.Unlock()
	}
}

func (n *notifier) close() {
	n.mu.Lock()
	n.closed = true
	if n.timer != nil {
		n.timer.Stop()
	}
	n.mu.Unlock()
}
