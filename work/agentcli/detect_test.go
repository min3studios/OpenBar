//go:build !windows

package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeCLI(t *testing.T, dir, name, output string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	script := "#!/bin/sh\n[ \"$1\" = \"--version\" ] || { echo unexpected args \"$@\" >&2; exit 9; }\necho '" + output + "'\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDetectFindsPathAndInstallDirs(t *testing.T) {
	t.Cleanup(func(old []string) func() { return func() { systemDirs = old } }(systemDirs))
	systemDirs = nil
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	codex := fakeCLI(t, bin, "codex", "codex-cli 9.8.7")
	opencode := fakeCLI(t, filepath.Join(home, ".opencode", "bin"), "opencode", "1.2.3")
	// claude is not installed anywhere; grok is unsupported even if present.
	fakeCLI(t, bin, "grok", "grok 1.0.0")

	got := Detect(context.Background())
	if len(got) != 2 {
		t.Fatalf("Detect = %+v", got)
	}
	if got[0] != (Info{Name: "codex", Path: codex, Version: "9.8.7", Installed: true}) {
		t.Errorf("codex = %+v", got[0])
	}
	if got[1] != (Info{Name: "opencode", Path: opencode, Version: "1.2.3", Installed: true}) {
		t.Errorf("opencode = %+v", got[1])
	}
}

func TestDetectNothingInstalled(t *testing.T) {
	t.Cleanup(func(old []string) func() { return func() { systemDirs = old } }(systemDirs))
	systemDirs = nil
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if got := Detect(context.Background()); len(got) != 0 {
		t.Errorf("Detect = %+v", got)
	}
}

func TestGrokIsUnsupported(t *testing.T) {
	g, ok := ByName("grok")
	if !ok {
		t.Fatal("grok missing from registry")
	}
	if _, err := g.Command(Request{}); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("Command err = %v", err)
	}
	if _, err := Start(context.Background(), g, Request{}); err == nil {
		t.Error("Start should fail for grok")
	}
}

func TestSetupHint(t *testing.T) {
	const u = "http://127.0.0.1:19836/mcp"
	cases := map[string]string{
		"claude":   "claude mcp add --transport http flow http://127.0.0.1:19836/mcp",
		"codex":    "codex mcp add flow --url http://127.0.0.1:19836/mcp",
		"opencode": `add to ~/.config/opencode/opencode.json: {"mcp":{"flow":{"type":"remote","url":"http://127.0.0.1:19836/mcp","enabled":true}}}`,
		"grok":     "",
	}
	for name, want := range cases {
		if got := SetupHint(name, u); got != want {
			t.Errorf("SetupHint(%s) = %q, want %q", name, got, want)
		}
	}
}

func TestDetectWithAuthFillsOnlyClaude(t *testing.T) {
	t.Cleanup(func(old []string) func() { return func() { systemDirs = old } }(systemDirs))
	systemDirs = nil
	bin := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin)
	script := "#!/bin/sh\ncase \"$1\" in --version) echo 'claude 2.1.0';; auth) echo '{\"authMethod\":\"claude.ai\"}';; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeCLI(t, bin, "codex", "codex-cli 1.0.0")

	plain := Detect(context.Background())
	got := DetectWithAuth(context.Background())
	if len(got) != 2 || plain[0].Auth != nil || plain[1].Auth != nil {
		t.Fatalf("plain = %+v, got = %+v", plain, got)
	}
	for _, info := range got {
		switch info.Name {
		case "claude":
			if info.Auth == nil || *info.Auth != (AuthState{SignedIn: true, Method: "claude.ai"}) {
				t.Errorf("claude auth = %+v", info.Auth)
			}
		default:
			if info.Auth != nil {
				t.Errorf("%s has auth %+v", info.Name, info.Auth)
			}
		}
	}
}
