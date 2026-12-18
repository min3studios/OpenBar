package agentcli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	maxLine   = 16 << 20 // longer stdout lines are dropped
	stderrCap = 8 << 10  // bytes of stderr tail kept
	killGrace = 1500 * time.Millisecond
	eventBuf  = 256
)

// Run is one running CLI process.
type Run struct {
	events chan Event
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	stderr *tailBuffer
}

// Start launches the CLI for req. The caller must drain Events (or Cancel) so
// the process is never blocked on a full channel.
func Start(ctx context.Context, a Adapter, req Request) (*Run, error) {
	cmd, err := a.Command(req)
	if err != nil {
		return nil, err
	}
	var cancel context.CancelFunc
	if req.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}

	outR, outW := io.Pipe()
	r := &Run{events: make(chan Event, eventBuf), cancel: cancel, done: make(chan struct{}), stderr: &tailBuffer{max: stderrCap}}
	cmd.Stdout, cmd.Stderr = outW, r.stderr
	cmd.WaitDelay = 2 * killGrace
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("agentcli: start %s: %w", a.Name(), err)
	}

	exited := make(chan struct{})
	readerDone := make(chan struct{})
	parser := a.NewParser()

	send := func(e Event) {
		select {
		case r.events <- e:
		case <-ctx.Done(): // consumer gone or run canceled: drop
		}
	}
	go func() {
		defer close(readerDone)
		scanLines(outR, maxLine, func(line []byte) {
			for _, e := range parser.Feed(line) {
				e.Raw = append([]byte(nil), line...)
				send(e)
			}
		}, func() {
			send(Event{Kind: KindError, Err: "agentcli: output line over 16 MiB dropped"})
		})
	}()

	go func() { // kill the whole process group on cancel or timeout
		select {
		case <-exited:
			return
		case <-ctx.Done():
		}
		select {
		case <-exited:
			return
		default:
		}
		terminateGroup(cmd)
		select {
		case <-exited:
		case <-time.After(killGrace):
		}
		killGroup(cmd) // also reaps grandchildren that outlived the leader
	}()

	go func() {
		waitErr := cmd.Wait()
		close(exited)
		outW.Close()
		<-readerDone
		ctxErr := ctx.Err()
		if errors.Is(waitErr, exec.ErrWaitDelay) {
			killGroup(cmd)
		}

		done := Event{Kind: KindDone}
		switch {
		case ctxErr != nil:
			r.err = ctxErr
			done.Err = ctxErr.Error()
		case waitErr != nil:
			r.err = waitErr
			done.Err = waitErr.Error()
		}
		if r.err != nil {
			if tail := strings.TrimSpace(r.stderr.String()); tail != "" {
				r.finalSend(ctx, Event{Kind: KindError, Err: tail})
			}
		}
		r.finalSend(ctx, done)
		close(r.events)
		close(r.done)
		cancel()
	}()
	return r, nil
}

// finalSend delivers trailing events: blocking while the run is live (the
// consumer is draining), best-effort after cancellation.
func (r *Run) finalSend(ctx context.Context, e Event) {
	if ctx.Err() != nil {
		select {
		case r.events <- e:
		default:
		}
		return
	}
	select {
	case r.events <- e:
	case <-ctx.Done():
	}
}

// Events delivers normalized events and is closed after the single KindDone.
func (r *Run) Events() <-chan Event { return r.events }

// Wait blocks until the process and all readers are finished. It returns nil on
// a clean exit, the context error after Cancel or timeout, or the exit error.
func (r *Run) Wait() error {
	<-r.done
	return r.err
}

// Cancel stops the process group. It is safe to call repeatedly.
func (r *Run) Cancel() { r.cancel() }

// Stderr returns the tail of the process's stderr.
func (r *Run) Stderr() string { return r.stderr.String() }

// scanLines calls fn for every newline-terminated line (and a final
// unterminated one) up to max bytes; longer lines call tooLong instead.
func scanLines(r io.Reader, max int, fn func([]byte), tooLong func()) {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	over := false
	for {
		chunk, isPrefix, err := br.ReadLine()
		if !over {
			if len(buf)+len(chunk) > max {
				over, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if !isPrefix && (len(chunk) > 0 || len(buf) > 0 || over) {
			switch {
			case over:
				tooLong()
			case len(buf) > 0:
				fn(buf)
			}
			buf, over = buf[:0], false
		}
		if err != nil {
			return
		}
	}
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}
