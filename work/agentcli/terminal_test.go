package agentcli

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// No test here starts a process or opens a window: terminalArgv only builds
// the argv, and lookups go through a fake PATH.
func fakePath(names ...string) func(string) (string, error) {
	return func(n string) (string, error) {
		for _, have := range names {
			if have == n {
				return "/fake/bin/" + n, nil
			}
		}
		return "", errors.New("not found")
	}
}

var signIn = []string{"/opt/my claude/claude", "auth", "login"}

func TestTerminalArgvLinuxOrderAndFlags(t *testing.T) {
	wrap := pauseWrap(signIn)
	for _, tc := range []struct {
		have []string
		want []string
	}{
		{[]string{"xterm", "gnome-terminal", "kitty"}, append([]string{"/fake/bin/gnome-terminal", "--"}, wrap...)},
		{[]string{"xterm", "x-terminal-emulator"}, append([]string{"/fake/bin/x-terminal-emulator", "-e"}, wrap...)},
		{[]string{"alacritty", "xfce4-terminal"}, append([]string{"/fake/bin/xfce4-terminal", "-x"}, wrap...)},
		{[]string{"alacritty", "kitty"}, append([]string{"/fake/bin/kitty"}, wrap...)},
		{[]string{"konsole"}, append([]string{"/fake/bin/konsole", "-e"}, wrap...)},
		{[]string{"xterm"}, append([]string{"/fake/bin/xterm", "-e"}, wrap...)},
	} {
		got, err := terminalArgv("linux", signIn, fakePath(tc.have...))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("have %v: got %q, %v\nwant %q", tc.have, got, err, tc.want)
		}
	}
	// The command is passed as positional parameters, never spliced into the shell text.
	if w := pauseWrap(signIn); w[0] != "sh" || w[1] != "-c" || strings.Contains(w[2], "claude") || !reflect.DeepEqual(w[4:], signIn) {
		t.Errorf("wrap = %q", w)
	}
}

func TestTerminalArgvNoTerminal(t *testing.T) {
	_, err := terminalArgv("linux", signIn, fakePath())
	if err == nil || !strings.Contains(err.Error(), `'/opt/my claude/claude' auth login`) {
		t.Errorf("err = %v, want the command to run by hand", err)
	}
	if _, err := terminalArgv("linux", nil, fakePath("xterm")); err == nil {
		t.Error("empty argv accepted")
	}
}

func TestTerminalArgvDarwin(t *testing.T) {
	got, err := terminalArgv("darwin", []string{"/p/claude", "auth", "it's \"x\""}, fakePath())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"osascript", "-e", `tell application "Terminal"`, "-e", "activate", "-e",
		`do script "sh -c '\"$@\"; s=$?; printf '\\''\\nPress Enter to close this window...'\\''; read _; exit $s' flow-signin /p/claude auth 'it'\\''s \"x\"'"`,
		"-e", "end tell"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestTerminalArgvWindows(t *testing.T) {
	got, err := terminalArgv("windows", []string{`C:\Users\A B\claude.exe`, "auth", "login"}, fakePath())
	want := []string{"cmd", "/c", "start", `""`, "cmd", "/k", `""C:\Users\A B\claude.exe" auth login"`}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, %v\nwant %q", got, err, want)
	}
	for _, bad := range []string{`a"b`, "%PATH%", "a\nb"} {
		if _, err := terminalArgv("windows", []string{"claude", bad}, fakePath()); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{"plain-1.2/x": "plain-1.2/x", "": "''", "a b": "'a b'", "$(x)": "'$(x)'", "it's": `'it'\''s'`} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}
