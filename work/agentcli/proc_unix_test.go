//go:build !windows

package agentcli

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func waitGone(t *testing.T, pid int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		// A killed child may linger as a zombie until its parent reaps it; signal 0
		// still succeeds then, so also accept a process that is no longer ours to signal.
		if err := syscall.Kill(pid, 0); err != nil {
			return
		}
		if zombie(pid) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Errorf("process %d still alive after cancel", pid)
}

// zombie reports whether pid is a defunct process (Linux; false elsewhere).
func zombie(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndex(s, ") ")
	return i >= 0 && i+2 < len(s) && s[i+2] == 'Z'
}
