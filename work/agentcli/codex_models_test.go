package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// scriptCLI writes a script that stands in for a CLI and prints, for the
// argument list it is run with, the file named for it in table.
func scriptCLI(t *testing.T, table map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\ncase \"$*\" in\n")
	for args, file := range table {
		abs, _ := filepath.Abs(filepath.Join("testdata", file))
		if file == "FAIL" {
			sb.WriteString("\"" + args + "\") echo boom >&2; exit 3;;\n")
			continue
		}
		sb.WriteString("\"" + args + "\") cat '" + abs + "';;\n")
	}
	sb.WriteString("*) exit 9;;\nesac\n")
	p := filepath.Join(dir, "cli")
	if err := os.WriteFile(p, []byte(sb.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(ms []Model) (out []string) {
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return
}

// Codex's own catalog of the account is used, the bundled one when that
// fails; only models Codex lists are offered, in its order.
func TestCodexListModels(t *testing.T) {
	skipWithoutShell(t)
	live := scriptCLI(t, map[string]string{"debug models": "codex_models_live.json", "debug models --bundled": "codex_models_bundled.json"})
	got, err := Codex{binary{live}}.ListModels(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gpt-6-luna", "gpt-5.6-luna"}; !slices.Equal(ids(got), want) {
		t.Fatalf("live %v, want %v", ids(got), want)
	}
	all := []string{"low", "medium", "high", "xhigh", "max"}
	if want := (Model{ID: "gpt-6-luna", Name: "GPT-6-Luna", Description: "Fast and affordable model for easier tasks.", Efforts: all}); !reflect.DeepEqual(got[0], want) {
		t.Errorf("first = %+v", got[0])
	}
	if !got[1].Legacy || got[0].Legacy {
		t.Errorf("legacy: %+v", got)
	}

	bundled := scriptCLI(t, map[string]string{"debug models": "FAIL", "debug models --bundled": "codex_models_bundled.json"})
	got, err = Codex{binary{bundled}}.ListModels(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "gpt-5.5"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("bundled %v\nwant %v", ids(got), want)
	}
	if !slices.Equal(got[0].Efforts, append(slices.Clone(all), "ultra")) || !slices.Equal(got[10].Efforts, []string{"low", "medium", "high", "xhigh"}) || !got[10].Legacy || got[0].Legacy || !got[3].Legacy {
		t.Errorf("sol %+v, 5.5 %+v", got[0], got[10])
	}

	both := scriptCLI(t, map[string]string{"debug models": "FAIL", "debug models --bundled": "FAIL"})
	if got, err := (Codex{binary{both}}).ListModels(context.Background(), ""); err == nil || len(got) != 0 || !strings.Contains(err.Error(), "boom") {
		t.Errorf("both failing: %v, %v", got, err)
	}
	if _, err := (Codex{binary{filepath.Join(t.TempDir(), "nope")}}).ListModels(context.Background(), ""); err == nil {
		t.Error("a missing binary listed models")
	}
}
