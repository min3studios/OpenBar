package agentcli

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCancelKillsProcessGroup(t *testing.T) {
	pidfile := t.TempDir() + "/pids"
	ctx := context.Background()
	r, err := Start(ctx, fake{env: []string{"AGENTCLI_PIDFILE=" + pidfile, "AGENTCLI_SLEEP=1"}}, Request{})
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && len(pids) != 2 {
		if b, err := os.ReadFile(pidfile); err == nil {
			pids = nil
			for _, f := range strings.Fields(string(b)) {
				n, _ := strconv.Atoi(f)
				pids = append(pids, n)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(pids) != 2 {
		t.Fatal("helper never wrote its pids")
	}
	r.Cancel()
	evs := collect(t, r)
	if err := r.Wait(); err != context.Canceled {
		t.Errorf("Wait = %v, want context.Canceled", err)
	}
	if last := evs[len(evs)-1]; last.Kind != KindDone || last.Err == "" {
		t.Errorf("last event = %+v, want done with an error", last)
	}
	for _, pid := range pids {
		waitGone(t, pid)
	}
}

func TestTimeoutStopsRun(t *testing.T) {
	r, _ := Start(context.Background(), fake{env: []string{"AGENTCLI_SLEEP=1"}}, Request{Timeout: 200 * time.Millisecond})
	collect(t, r)
	if err := r.Wait(); err != context.DeadlineExceeded {
		t.Errorf("Wait = %v, want deadline exceeded", err)
	}
}
