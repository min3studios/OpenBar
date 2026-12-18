package agentcli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// Grok is a placeholder: Flow cannot drive it yet.
type Grok struct{}

func (Grok) Name() string { return "grok" }

var errGrok = fmt.Errorf("%w: grok has no structured non-interactive output mode Flow can parse", ErrUnsupported)

func (Grok) Probe(context.Context) (Info, error) { return Info{Name: "grok"}, errGrok }
func (Grok) Command(Request) (*exec.Cmd, error)  { return nil, errGrok }

func (Grok) NewParser() Parser { return nopParser{} }

type nopParser struct{}

func (nopParser) Feed([]byte) []Event { return nil }

// All lists every adapter, supported or not, in display order.
func All() []Adapter { return []Adapter{Codex{}, OpenCode{}, Claude{}, Grok{}} }

// ByName returns the adapter called name.
func ByName(name string) (Adapter, bool) {
	for _, a := range All() {
		if a.Name() == name {
			return a, true
		}
	}
	return nil, false
}

// Detect reports which supported CLIs are installed, found on PATH or in the
// common install dirs. It runs only `--version` for each and nothing else.
func Detect(ctx context.Context) []Info { return detect(ctx, All()) }

func detect(ctx context.Context, adapters []Adapter) []Info {
	infos := make([]Info, len(adapters))
	var wg sync.WaitGroup
	for i, a := range adapters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := a.Probe(ctx)
			if errors.Is(err, ErrUnsupported) || errors.Is(err, ErrNotInstalled) || info.Path == "" {
				return
			}
			info.Installed = true // found, even if --version failed
			infos[i] = info
		}()
	}
	wg.Wait()
	var found []Info
	for _, info := range infos {
		if info.Installed {
			found = append(found, info)
		}
	}
	return found
}

// SetupHint is the one command that registers Flow's MCP server in the CLI's
// own global config. Flow does not need it, since every run injects the server
// for that invocation only; it is for people who also want the lab tools in
// that CLI's normal sessions. It returns "" for CLIs Flow cannot drive.
func SetupHint(name, mcpURL string) string {
	switch name {
	case "claude":
		return "claude mcp add --transport http " + mcpName + " " + mcpURL
	case "codex":
		return "codex mcp add " + mcpName + " --url " + mcpURL
	case "opencode":
		return `add to ~/.config/opencode/opencode.json: {"mcp":{"` + mcpName + `":{"type":"remote","url":"` + strings.ReplaceAll(mcpURL, `"`, "") + `","enabled":true}}}`
	}
	return ""
}
