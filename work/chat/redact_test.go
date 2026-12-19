package chat

import (
	"strings"
	"testing"
)

func TestSummarize(t *testing.T) {
	tests := []struct{ name, args, want string }{
		{"Read", `{"file_path":"/home/u/proj/main.go"}`, "Read main.go"},
		{"Read", `{"file_path":"C:\\proj\\main.go"}`, "Read main.go"},
		{"Edit", `{"file_path":"/a/b.pine","old_string":"x"}`, "Edit b.pine"},
		{"Grep", `{"pattern":"ema(33)","path":"."}`, `Grep "ema(33)"`},
		{"Glob", `{"pattern":"**/*.pine"}`, `Glob "**/*.pine"`},
		{"Bash", `{"command":"go test ./...\nsecond"}`, "Run go test ./..."},
		{"Bash", `{"command":"curl -H 'Authorization: Bearer abc123' x"}`, "Run curl -H 'Authorization: [redacted]' x"},
		{"WebSearch", `{"query":"btc funding"}`, `Search "btc funding"`},
		{"mcp__flow__chart_state", `{}`, "Read chart_state"},
		{"mcp__flow__get_labels", `{"symbol":"ETHUSDT.P"}`, "Read get_labels ETHUSDT.P"},
		{"mcp__flow__backtest_spec", ``, "Call backtest_spec"},
		{"command_execution", `ls -la`, "Run ls -la"},
		{"Mystery", `{"file_path":"/x/y.txt"}`, "Mystery /x/y.txt"},
		{"Mystery", `not json`, "Mystery not json"},
		{"Read", `{"api_key":"sk-aaaaaaaaaaaaaaaaaaaaaa"}`, "Read"},
		{"Read", `{"file_path":"` + strings.Repeat("d/", 50) + `f.go"}`, "Read f.go"},
		{"Bash", `{"command":"` + strings.Repeat("x", 100) + `"}`, "Run " + strings.Repeat("x", 59) + "…"},
	}
	for _, tc := range tests {
		if got := Summarize(tc.name, tc.args); got != tc.want {
			t.Errorf("Summarize(%q, %q) = %q, want %q", tc.name, tc.args, got, tc.want)
		}
	}
}

func TestRedactArgs(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"nothing secret is byte for byte", `{"a": 1,  "b":"x"}`, `{"a": 1,  "b":"x"}`},
		{"keys by name", `{"apiKey":"v1","Token":"v2","my_secret":{"x":1},"PASSWORD":"v3","Authorization":"Bearer v4","ok":"fine"}`,
			`{"Authorization":"[redacted]","PASSWORD":"[redacted]","Token":"[redacted]","apiKey":"[redacted]","my_secret":"[redacted]","ok":"fine"}`},
		{"nested and arrays", `{"env":[{"GITHUB_TOKEN":"v"},{"n":1.50}]}`, `{"env":[{"GITHUB_TOKEN":"[redacted]"},{"n":1.50}]}`},
		{"strings scrubbed", `{"command":"curl --api-key abc -H \"Authorization: Bearer xyz\" TOKEN=q"}`,
			`{"command":"curl --api-key [redacted] -H \"Authorization: [redacted]\" TOKEN=[redacted]"}`},
		{"command line", `run --password hunter2 --user bob`, `run --password [redacted] --user bob`},
		{"sk token", `echo sk-abcdefghijklmnopqrstuvwx`, `echo [redacted]`},
		{"html not escaped", `{"k":"a<b>&","key":"v"}`, `{"k":"a<b>&","key":"[redacted]"}`},
	}
	for _, tc := range tests {
		if got := RedactArgs(tc.in); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}
