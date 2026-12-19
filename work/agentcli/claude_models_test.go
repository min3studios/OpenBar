package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// claudeControl points Claude at this test binary acting as Claude Code's
// control channel (see controlHelper) and returns where it logs what it is
// sent. The response is testdata/claude_initialize.json, the real
// 2.1.346 models with the account and skills made up.
func claudeControl(t *testing.T, fixture string, extra ...string) (Claude, string) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "stdin.log")
	t.Setenv("AGENTCLI_HELPER", "1")
	abs, err := filepath.Abs(filepath.Join("testdata", fixture)) // the helper runs in another folder
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTCLI_CONTROL", abs)
	t.Setenv("AGENTCLI_LOG", log)
	for _, e := range extra {
		k, v, _ := strings.Cut(e, "=")
		t.Setenv(k, v)
	}
	return Claude{binary{os.Args[0]}}, log
}

func TestClaudeListModels(t *testing.T) {
	c, log := claudeControl(t, "claude_initialize.json")
	got, err := c.ListModels(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 13 {
		t.Fatalf("%d models: %+v", len(got), got)
	}
	all := []string{"low", "medium", "high", "xhigh", "max"}
	for i, want := range []Model{
		{ID: "", Name: "Default (recommended)", Description: "Opus 5.5 · For complex work and everyday tasks", Efforts: all},
		{ID: "opus", Name: "Opus 5.5", Description: "For complex work and everyday tasks", Efforts: all},
		{ID: "fable", Name: "Fable 5.2", Description: "For your toughest challenges", Efforts: all},
		{ID: "sonnet", Name: "Sonnet 5.5", Description: "Most efficient for simpler tasks", Efforts: all},
		{ID: "haiku", Name: "Haiku 5.5", Description: "Fastest for quick answers", Efforts: all},
		{ID: "claude-fable-5-1", Name: "Fable 5.1", Description: "For your toughest challenges", Efforts: all, Legacy: true},
		{ID: "claude-haiku-4-5-20251001", Name: "Haiku 4.5", Description: "Fastest for quick answers", Legacy: true}, // takes no effort
	} {
		if !reflect.DeepEqual(got[i], want) {
			t.Errorf("model %d = %+v\nwant     %+v", i, got[i], want)
		}
	}
	if last := got[12]; last.ID != "claude-opus-4-6" || !slices.Equal(last.Efforts, []string{"low", "medium", "high", "max"}) {
		t.Errorf("last = %+v", last)
	}
	// One initialize request, and nothing that is a message.
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"request_id":"flow-models-1"`) || !strings.Contains(lines[0], `"subtype":"initialize"`) || strings.Contains(lines[0], `"type":"user"`) {
		t.Errorf("the CLI was sent %q", lines)
	}
}

// Failures are errors, never an empty list: a refusal, silence, no models.
func TestClaudeListModelsFailures(t *testing.T) {
	for _, tc := range []struct {
		name, fixture, extra string
	}{
		{"refused", "claude_refused.json", ""},
		{"no models", "claude_empty.json", ""},
		{"silent", "claude_initialize.json", "AGENTCLI_SILENT=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func(d time.Duration) { modelsTimeout = d }(modelsTimeout)
			modelsTimeout = 300 * time.Millisecond
			var extra []string
			if tc.extra != "" {
				extra = append(extra, tc.extra)
			}
			c, _ := claudeControl(t, tc.fixture, extra...)
			start := time.Now()
			got, err := c.ListModels(context.Background(), t.TempDir())
			if err == nil || len(got) != 0 {
				t.Errorf("got %v, %v", got, err)
			}
			if time.Since(start) > 5*time.Second {
				t.Error("the process was not stopped")
			}
		})
	}
	if _, err := (Claude{binary{filepath.Join(t.TempDir(), "nope")}}).ListModels(context.Background(), ""); err == nil {
		t.Error("a missing binary listed models")
	}
}

func TestClaudeControlArgs(t *testing.T) {
	for _, bad := range []string{"--bare", "--dangerously-skip-permissions", "bypassPermissions"} {
		if slices.Contains(claudeControlArgs, bad) {
			t.Errorf("forbidden %s", bad)
		}
	}
	if !slices.Contains(claudeControlArgs, "--strict-mcp-config") || !slices.Contains(claudeControlArgs, "--no-session-persistence") {
		t.Errorf("args %v", claudeControlArgs)
	}
}

// A name made of an id, for a CLI that gives none.
func TestModelNameFromID(t *testing.T) {
	for id, want := range map[string]string{
		"claude-opus-5-5":            "Opus 5.5",
		"claude-haiku-4-5-20251001":  "Haiku 4.5",
		"claude-sonnet-5":            "Sonnet 5",
		"claude-3-5-sonnet-20241022": "Sonnet 3.5",
		"claude-fable-5-2":           "Fable 5.2",
		"opus":                       "Opus",
		"gpt-6.2-sol":                "gpt-6.2-sol",
		"":                           "",
	} {
		if got := ModelNameFromID(id); got != want {
			t.Errorf("ModelNameFromID(%q) = %q, want %q", id, got, want)
		}
	}
}
