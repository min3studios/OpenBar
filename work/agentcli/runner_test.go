package agentcli

import (
	"context"
	"strings"
	"testing"
	"time"
)

func collect(t *testing.T, r *Run) []Event {
	t.Helper()
	var out []Event
	timeout := time.After(20 * time.Second)
	for {
		select {
		case e, ok := <-r.Events():
			if !ok {
				return out
			}
			out = append(out, e)
		case <-timeout:
			t.Fatal("events never closed")
		}
	}
}

func TestRunStreamsLinesAndFinishes(t *testing.T) {
	r, err := Start(context.Background(), fake{env: []string{"AGENTCLI_STDOUT=one\ntwo\nlast-no-newline"}}, Request{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	evs := collect(t, r)
	if err := r.Wait(); err != nil {
		t.Fatalf("Wait = %v", err)
	}
	var texts []string
	for _, e := range evs {
		if e.Kind == KindText {
			texts = append(texts, e.Text)
			if string(e.Raw) != e.Text {
				t.Errorf("Raw = %q, want %q", e.Raw, e.Text)
			}
		}
	}
	if got := strings.Join(texts, "|"); got != "one|two|last-no-newline" {
		t.Errorf("texts = %q", got)
	}
	last := evs[len(evs)-1]
	if last.Kind != KindDone || last.Err != "" {
		t.Errorf("last event = %+v, want clean done", last)
	}
}

func TestRunPromptGoesOnStdinNotShell(t *testing.T) {
	prompt := "$(touch /tmp/pwned); `x` -rf --flag 'q' \"d\"\nsecond line"
	r, _ := Start(context.Background(), fake{env: []string{"AGENTCLI_ECHO_STDIN=1"}}, Request{Prompt: prompt})
	var got string
	for _, e := range collect(t, r) {
		if e.Kind == KindText {
			got += e.Text + "\n"
		}
	}
	if want := "stdin:" + prompt + "\n"; got != want {
		t.Errorf("stdin round trip = %q, want %q", got, want)
	}
}

func TestRunFailureSurfacesStderr(t *testing.T) {
	r, err := Start(context.Background(), fake{env: []string{"AGENTCLI_STDERR=boom: not logged in\n", "AGENTCLI_EXIT=3"}}, Request{})
	if err != nil {
		t.Fatal(err)
	}
	evs := collect(t, r)
	if r.Wait() == nil {
		t.Fatal("Wait should report the exit error")
	}
	var gotErr, gotDone bool
	for _, e := range evs {
		if e.Kind == KindError && strings.Contains(e.Err, "not logged in") {
			gotErr = true
		}
		if e.Kind == KindDone && strings.Contains(e.Err, "exit status 3") {
			gotDone = true
		}
	}
	if !gotErr || !gotDone {
		t.Errorf("stderr error=%v done=%v in %+v", gotErr, gotDone, evs)
	}
	if !strings.Contains(r.Stderr(), "not logged in") {
		t.Errorf("Stderr() = %q", r.Stderr())
	}
}

func TestRunStderrOnSuccessIsNotAnError(t *testing.T) {
	r, _ := Start(context.Background(), fake{env: []string{"AGENTCLI_STDERR=warning noise\n"}}, Request{})
	for _, e := range collect(t, r) {
		if e.Kind == KindError {
			t.Errorf("unexpected error event %+v", e)
		}
	}
}

func TestRunStderrIsBounded(t *testing.T) {
	tb := &tailBuffer{max: 8}
	tb.Write([]byte("0123456789abcdef"))
	if got := tb.String(); got != "89abcdef" {
		t.Errorf("tail = %q", got)
	}
}

func TestRunLargeLine(t *testing.T) {
	r, _ := Start(context.Background(), fake{env: []string{"AGENTCLI_BIG=3000000"}}, Request{})
	var n int
	for _, e := range collect(t, r) {
		if e.Kind == KindText {
			n = len(e.Text)
		}
	}
	if n != 3000000 {
		t.Errorf("large line length = %d", n)
	}
}

func TestScanLinesDropsOversize(t *testing.T) {
	var got []string
	var dropped int
	in := "ok\n" + strings.Repeat("z", 100) + "\nafter\n"
	scanLines(strings.NewReader(in), 10, func(b []byte) { got = append(got, string(b)) }, func() { dropped++ })
	if strings.Join(got, ",") != "ok,after" || dropped != 1 {
		t.Errorf("got %q dropped %d", got, dropped)
	}
}
