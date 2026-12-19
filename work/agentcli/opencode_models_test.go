package agentcli

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"
)

func skipWithoutShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a shell script")
	}
}

// testdata/opencode_models_verbose.txt is `opencode models --verbose` of
// OpenCode 1.18.1 with the cost, limit and capability fields cut out; the
// status of amazon-ergo-1.0 was changed to "deprecated" to have an older model.
func TestOpenCodeListModels(t *testing.T) {
	skipWithoutShell(t)
	cli := scriptCLI(t, map[string]string{"models --verbose": "opencode_models_verbose.txt"})
	got, err := OpenCode{binary{cli}}.ListModels(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"opencode/amazon-ergo-1.0", "opencode/big-pickle", "opencode/claude-fable-5-2", "opencode/subq-savant-1.4-free", "opencode-go/beam-contributor", "opencode-go/claude-haiku-5-5"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("ids %v", ids(got))
	}
	if g := got[0]; g.Name != "Amazon Ergo 1.0" || g.Group != "opencode" || !g.Legacy || !reflect.DeepEqual(g.Efforts, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("first %+v", g)
	}
	if g := got[1]; g.Efforts != nil || g.Legacy || g.Name != "Big Pickle" {
		t.Errorf("no variants: %+v", g)
	}
	if g := got[5]; g.Group != "opencode-go" || g.ID != "opencode-go/claude-haiku-5-5" {
		t.Errorf("second provider: %+v", g)
	}
	if g := got[3]; g.Legacy { // beta is not old
		t.Errorf("beta %+v", g)
	}
	empty := scriptCLI(t, map[string]string{"models --verbose": "claude_empty.json"})
	if got, err := (OpenCode{binary{empty}}).ListModels(context.Background(), ""); err == nil || got != nil {
		t.Errorf("no models: %v %v", got, err)
	}
	if _, err := (OpenCode{binary{os.DevNull}}).ListModels(context.Background(), ""); err == nil {
		t.Error("a CLI that cannot run listed models")
	}
}

// A CLI that hangs is stopped at the timeout.
func TestRunForOutputTimeout(t *testing.T) {
	skipWithoutShell(t)
	defer func(d time.Duration) { modelsTimeout = d }(modelsTimeout)
	modelsTimeout = 200 * time.Millisecond
	start := time.Now()
	_, err := runForOutput(context.Background(), "/bin/sh", []string{"-c", "sleep 30"}, "")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("err %v after %v", err, time.Since(start))
	}
}

func TestSortEfforts(t *testing.T) {
	got := sortEfforts([]string{"max", "thinking", "low", "none", "high", "minimal"})
	if want := []string{"none", "minimal", "low", "high", "max", "thinking"}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}
