package agentcli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The tests never run a real CLI. They re-execute the test binary as a fake one
// (the os/exec test pattern): TestMain sees AGENTCLI_HELPER and plays the role
// the environment asks for, then exits.
func TestMain(m *testing.M) {
	helperMain()
	os.Exit(m.Run())
}

func helperMain() {
	if os.Getenv("AGENTCLI_HELPER") == "" {
		return
	}
	fmt.Fprint(os.Stdout, os.Getenv("AGENTCLI_STDOUT"))
	if n, _ := strconv.Atoi(os.Getenv("AGENTCLI_BIG")); n > 0 {
		fmt.Fprintln(os.Stdout, strings.Repeat("x", n))
	}
	if os.Getenv("AGENTCLI_ECHO_STDIN") != "" {
		b, _ := io.ReadAll(os.Stdin)
		fmt.Fprintf(os.Stdout, "stdin:%s\n", b)
	}
	fmt.Fprint(os.Stderr, os.Getenv("AGENTCLI_STDERR"))
	if pf := os.Getenv("AGENTCLI_PIDFILE"); pf != "" {
		// leader plus a grandchild that both just sleep
		child := exec.Command(os.Args[0])
		child.Env = []string{"AGENTCLI_HELPER=1", "AGENTCLI_SLEEP=1"}
		_ = child.Start()
		_ = os.WriteFile(pf, []byte(fmt.Sprintf("%d %d", os.Getpid(), child.Process.Pid)), 0o644)
	}
	if os.Getenv("AGENTCLI_SLEEP") != "" {
		time.Sleep(time.Minute)
	}
	code, _ := strconv.Atoi(os.Getenv("AGENTCLI_EXIT"))
	os.Exit(code)
}

// fake is an Adapter whose "CLI" is this test binary; env selects its behavior.
type fake struct {
	env []string
}

func (f fake) Name() string                        { return "fake" }
func (f fake) Probe(context.Context) (Info, error) { return Info{Name: "fake", Installed: true}, nil }
func (f fake) NewParser() Parser                   { return lineParser{} }
func (f fake) Command(req Request) (*exec.Cmd, error) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append([]string{"AGENTCLI_HELPER=1", "GORACE=atexit_sleep_ms=0"}, f.env...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	return cmd, nil
}

// lineParser turns every line into a text event.
type lineParser struct{}

func (lineParser) Feed(line []byte) []Event { return []Event{{Kind: KindText, Text: string(line)}} }
