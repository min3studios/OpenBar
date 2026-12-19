package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// AuthState is whether the user's own Claude Code is signed in. It carries
// only the documented, non-secret fields of `claude auth status`.
type AuthState struct {
	SignedIn  bool
	Method    string // authMethod: none, claude.ai, oauth_token, api_key, api_key_helper, third_party
	ExpiresAt string // loginExpiresAt as the CLI prints it, empty when absent
}

// authTimeout bounds `claude auth status`; a variable so tests can shorten it.
var authTimeout = 5 * time.Second

// AuthStatus runs `claude auth status` (JSON) and reports whether Claude Code
// is signed in. Exit status 1 with parseable JSON means signed out, which is an
// answer and not an error; a missing binary returns ErrNotInstalled. Flow never
// reads a credential: the command is run with the inherited environment and
// only the documented fields of its output are kept.
func (c Claude) AuthStatus(ctx context.Context) (AuthState, error) {
	path, err := c.resolve("claude")
	if err != nil {
		return AuthState{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "auth", "status")
	cmd.WaitDelay = time.Second
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return AuthState{}, fmt.Errorf("agentcli: claude auth status: %w", ctx.Err())
	}
	var raw struct {
		AuthMethod     string          `json:"authMethod"`
		LoginExpiresAt json.RawMessage `json:"loginExpiresAt"`
	}
	parsed := json.Unmarshal(stdout.Bytes(), &raw) == nil
	if runErr != nil {
		var exit *exec.ExitError
		if errors.As(runErr, &exit) && parsed {
			return AuthState{Method: raw.AuthMethod}, nil // signed out
		}
		return AuthState{}, fmt.Errorf("agentcli: claude auth status: %w", runErr)
	}
	st := AuthState{SignedIn: raw.AuthMethod != "none", Method: raw.AuthMethod}
	if e := strings.TrimSpace(string(raw.LoginExpiresAt)); e != "null" {
		st.ExpiresAt = strings.Trim(e, `"`)
	}
	return st, nil
}

// SignInCommand is the command that signs the user in with Anthropic's own
// flow: `claude auth login`, using the binary Probe finds (the bare name when it
// is not installed, so OpenInTerminal can say what to run). Flow never shows
// its own login form; hand this to OpenInTerminal.
func (c Claude) SignInCommand() []string {
	path, err := c.resolve("claude")
	if err != nil {
		path = "claude"
	}
	return []string{path, "auth", "login"}
}

// DetectWithAuth is Detect plus the sign-in state of Claude Code, which costs
// one extra process run; Detect alone stays fast. Info.Auth stays nil when the
// state cannot be read.
func DetectWithAuth(ctx context.Context) []Info {
	infos := Detect(ctx)
	for i, info := range infos {
		if info.Name != "claude" {
			continue
		}
		if st, err := (Claude{binary{info.Path}}).AuthStatus(ctx); err == nil {
			infos[i].Auth = &st
		}
	}
	return infos
}
