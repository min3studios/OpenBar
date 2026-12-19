package chat

import (
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

func TestBuildPrompt(t *testing.T) {
	if got := BuildPrompt("hi", nil); got != "hi" {
		t.Errorf("no attachments = %q", got)
	}
	got := BuildPrompt("hi", []Attachment{
		{Kind: "symbol", Label: "BTCUSDT.P"},
		{Kind: "range", Label: "visible\nrange", Data: map[string]any{"to": 2, "from": 1}},
		{Kind: "note", Label: "big", Data: map[string]any{"x": strings.Repeat("y", 5000)}},
	})
	lines := strings.Split(got, "\n")
	if lines[0] != "hi" || lines[2] != "<flow-context>" || lines[3] != "- symbol: BTCUSDT.P" ||
		lines[4] != `- range: visible {"from":1,"to":2}` || !strings.HasSuffix(lines[5], "…") || len(lines[5]) > 2200 || lines[6] != "</flow-context>" {
		t.Errorf("prompt = %q", got)
	}
}

func TestSystemPromptGolden(t *testing.T) {
	got := SystemPrompt() + "\n"
	golden := "testdata/system_prompt.golden"
	if *update {
		_ = os.WriteFile(golden, []byte(got), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	// Windows checkouts may convert the golden to CRLF.
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("system prompt changed; rerun with -update if intended:\n%s", got)
	}
	for _, must := range []string{"read-only", "never", "<flow-context>", "missing"} {
		if !strings.Contains(strings.ToLower(got), strings.ToLower(must)) {
			t.Errorf("system prompt lost %q", must)
		}
	}
}
