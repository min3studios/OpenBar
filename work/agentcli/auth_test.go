package agentcli

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

// helperClaude points Claude at this test binary acting as `claude auth status`
// (see helper_test.go); the helper ignores its arguments.
func helperClaude(t *testing.T, stdout string, exit int) Claude {
	t.Helper()
	t.Setenv("AGENTCLI_HELPER", "1")
	t.Setenv("AGENTCLI_STDOUT", stdout)
	t.Setenv("AGENTCLI_EXIT", string(rune('0'+exit)))
	return Claude{binary{os.Args[0]}}
}

// Fixture status: ASSUMED output shape. Anthropic documents the fields
// authMethod, loginExpiresAt and configDirectory and exit 0 / 1; the sample
// values are made up.
func TestAuthStatus(t *testing.T) {
	signedIn := `{"loggedIn":true,"authMethod":"claude.ai","loginExpiresAt":"2030-01-02T03:04:05Z","configDirectory":"/home/u/.claude"}`
	signedOut := `{"loggedIn":false,"authMethod":"none","configDirectory":"/home/u/.claude"}`
	for _, tc := range []struct {
		name   string
		stdout string
		exit   int
		want   AuthState
		fail   bool
	}{
		{"signed in", signedIn, 0, AuthState{true, "claude.ai", "2030-01-02T03:04:05Z"}, false},
		{"api key without expiry", `{"authMethod":"api_key","loginExpiresAt":null}`, 0, AuthState{true, "api_key", ""}, false},
		{"signed out is not an error", signedOut, 1, AuthState{Method: "none"}, false},
		{"exit 1 with no JSON is an error", "usage: claude auth", 1, AuthState{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := helperClaude(t, tc.stdout, tc.exit).AuthStatus(context.Background())
			if (err != nil) != tc.fail || got != tc.want {
				t.Errorf("AuthStatus = %+v, %v; want %+v (fail=%v)", got, err, tc.want, tc.fail)
			}
		})
	}
}

func TestAuthStatusNeverReturnsConfigDirectory(t *testing.T) {
	got, _ := helperClaude(t, `{"authMethod":"oauth_token","configDirectory":"/secret/place"}`, 0).AuthStatus(context.Background())
	if (got != AuthState{SignedIn: true, Method: "oauth_token"}) {
		t.Errorf("got %+v", got)
	}
}

func TestAuthStatusMissingAndTimeout(t *testing.T) {
	t.Cleanup(func(old []string, d time.Duration) func() { return func() { systemDirs, authTimeout = old, d } }(systemDirs, authTimeout))
	systemDirs = nil
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if _, err := (Claude{}).AuthStatus(context.Background()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v, want ErrNotInstalled", err)
	}
	authTimeout = 200 * time.Millisecond
	t.Setenv("AGENTCLI_HELPER", "1")
	t.Setenv("AGENTCLI_SLEEP", "1")
	if _, err := (Claude{binary{os.Args[0]}}).AuthStatus(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline exceeded", err)
	}
}

func TestSignInCommand(t *testing.T) {
	if got := (Claude{binary{"/opt/claude"}}).SignInCommand(); !reflect.DeepEqual(got, []string{"/opt/claude", "auth", "login"}) {
		t.Errorf("SignInCommand = %q", got)
	}
	t.Cleanup(func(old []string) func() { return func() { systemDirs = old } }(systemDirs))
	systemDirs = nil
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if got := (Claude{}).SignInCommand(); !reflect.DeepEqual(got, []string{"claude", "auth", "login"}) {
		t.Errorf("not installed: SignInCommand = %q", got)
	}
}
