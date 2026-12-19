package agentcli

import (
	"slices"
	"testing"
)

// Effort reaches each CLI as the flag its own --help names, once, and is
// left out when empty.
func TestCommandEffort(t *testing.T) {
	for _, tc := range []struct {
		ad   Adapter
		want []string
	}{
		{Claude{binary{"/bin/claude"}}, []string{"--effort", "xhigh"}},
		{Codex{binary{"/bin/codex"}}, []string{"-c", `model_reasoning_effort="xhigh"`}},
		{OpenCode{binary{"/bin/opencode"}}, []string{"--variant", "xhigh"}},
	} {
		cmd, err := tc.ad.Command(Request{Prompt: "hi", Model: "m", Effort: "xhigh"})
		if err != nil {
			t.Fatalf("%s: %v", tc.ad.Name(), err)
		}
		if !containsRun(cmd.Args, tc.want) {
			t.Errorf("%s: %v lacks %v", tc.ad.Name(), cmd.Args, tc.want)
		}
		cmd, _ = tc.ad.Command(Request{Prompt: "hi", Model: "m"})
		if slices.Contains(cmd.Args, tc.want[0]) && tc.want[0] != "-c" {
			t.Errorf("%s: an effort flag without an effort: %v", tc.ad.Name(), cmd.Args)
		}
		if slices.Contains(cmd.Args, `model_reasoning_effort="xhigh"`) {
			t.Errorf("%s: an effort without a request: %v", tc.ad.Name(), cmd.Args)
		}
	}
}

// An effort that could be read as a flag or break the TOML is refused.
func TestCommandEffortRefusesOddValues(t *testing.T) {
	for _, e := range []string{"--model", "high\"", "Hi", "high effort", "a1"} {
		for _, ad := range []Adapter{Claude{binary{"/bin/claude"}}, Codex{binary{"/bin/codex"}}, OpenCode{binary{"/bin/opencode"}}} {
			if _, err := ad.Command(Request{Prompt: "hi", Effort: e}); err == nil {
				t.Errorf("%s accepted effort %q", ad.Name(), e)
			}
		}
	}
}

func containsRun(args, run []string) bool {
	for i := 0; i+len(run) <= len(args); i++ {
		if slices.Equal(args[i:i+len(run)], run) {
			return true
		}
	}
	return false
}
