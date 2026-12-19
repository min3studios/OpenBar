package agentcli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// mcpName is how Flow's MCP server is named inside each CLI.
const mcpName = "flow"

// binary resolves a CLI's executable. Path overrides the lookup (used by tests).
type binary struct{ Path string }

func (b binary) resolve(name string) (string, error) {
	if b.Path != "" {
		return b.Path, nil
	}
	if p, ok := findBinary(name); ok {
		return p, nil
	}
	return "", fmt.Errorf("%w: %s", ErrNotInstalled, name)
}

// systemDirs are the non-home install dirs; a variable so tests can empty it.
var systemDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// searchDirs are the install dirs checked after PATH.
func searchDirs() []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		for _, d := range []string{".local/bin", ".local/npm/bin", ".bun/bin", ".opencode/bin", ".claude/local"} {
			dirs = append(dirs, filepath.Join(home, d))
		}
	}
	if runtime.GOOS == "windows" {
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			dirs = append(dirs, filepath.Join(appdata, "npm"))
		}
	} else {
		dirs = append(dirs, systemDirs...)
	}
	return dirs
}

// findBinary looks name up on PATH, then in the common install dirs.
func findBinary(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat"}
	}
	for _, d := range searchDirs() {
		for _, e := range exts {
			p := filepath.Join(d, name+e)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, true
			}
		}
	}
	return "", false
}

var versionRE = regexp.MustCompile(`\d+(\.\d+)+[0-9A-Za-z.+-]*`)

// probe runs `<bin> --version` and nothing else.
func probe(ctx context.Context, name string, b binary) (Info, error) {
	path, err := b.resolve(name)
	if err != nil {
		return Info{Name: name}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return Info{Name: name, Path: path}, fmt.Errorf("agentcli: %s --version: %w", name, err)
	}
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0])
	ver := versionRE.FindString(line)
	if ver == "" {
		ver = line
	}
	return Info{Name: name, Path: path, Version: ver, Installed: true}, nil
}

// checkMCPURL accepts only a loopback http URL: Flow's MCP server never leaves the machine.
func checkMCPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return fmt.Errorf("agentcli: MCP URL %q must be http on loopback", raw)
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return nil
	}
	return errors.New("agentcli: MCP URL must be loopback (127.0.0.1), got " + u.Hostname())
}

var effortPattern = regexp.MustCompile(`^[a-z]{1,16}$`)

// checkEffort accepts a reasoning effort as the CLIs spell it (low, high,
// xhigh...): lower-case letters only, so it cannot be read as a flag or
// break the TOML a CLI parses it from.
func checkEffort(e string) error {
	if !effortPattern.MatchString(e) {
		return fmt.Errorf("agentcli: invalid reasoning effort %q", e)
	}
	return nil
}

// newCmd builds the process: no shell, the working dir, the inherited
// environment plus extras. HOME and the CLI's own config are left alone.
func newCmd(path string, args []string, req Request, extraEnv ...string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Dir = req.Dir
	cmd.Env = append(append(os.Environ(), extraEnv...), req.Env...)
	return cmd
}
