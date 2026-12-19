package agentcli

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// OpenInTerminal opens the user's own terminal window running argv, for
// sign-in (`claude auth login`) that the CLI completes itself. Nothing is
// captured: Flow never sees what is typed or any token the CLI stores.
func OpenInTerminal(argv []string) error {
	line, err := terminalArgv(runtime.GOOS, argv, exec.LookPath)
	if err != nil {
		return err
	}
	cmd := exec.Command(line[0], line[1:]...)
	setTerminalAttr(cmd, line)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("agentcli: open terminal: %w; run this yourself: %s", err, shellJoin(argv))
	}
	go cmd.Wait() // reap the launcher; the terminal window outlives it
	return nil
}

// terminalArgv returns the process that opens a terminal window running argv
// on goos, without starting anything. look resolves launcher names.
func terminalArgv(goos string, argv []string, look func(string) (string, error)) ([]string, error) {
	if len(argv) == 0 {
		return nil, errors.New("agentcli: nothing to run in a terminal")
	}
	switch goos {
	case "darwin":
		script := "do script " + appleScriptString(shellJoin(pauseWrap(argv)))
		return []string{"osascript", "-e", `tell application "Terminal"`, "-e", "activate", "-e", script, "-e", "end tell"}, nil
	case "windows":
		line, err := windowsLine(argv)
		if err != nil {
			return nil, err
		}
		// Elements are already quoted for cmd.exe; the launcher joins them as is.
		return []string{"cmd", "/c", "start", `""`, "cmd", "/k", `"` + line + `"`}, nil
	}
	run := pauseWrap(argv)
	for _, t := range []struct {
		name string
		pre  []string
	}{
		{"x-terminal-emulator", []string{"-e"}},
		{"gnome-terminal", []string{"--"}},
		{"konsole", []string{"-e"}},
		{"xfce4-terminal", []string{"-x"}},
		{"kitty", nil},
		{"alacritty", []string{"-e"}},
		{"xterm", []string{"-e"}},
	} {
		if p, err := look(t.name); err == nil {
			return append(append([]string{p}, t.pre...), run...), nil
		}
	}
	return nil, fmt.Errorf("agentcli: no terminal emulator found; run this in a terminal yourself: %s", shellJoin(argv))
}

// pauseWrap runs argv under sh and waits for Enter, so the window stays open
// long enough to read the result. argv is passed as positional parameters and
// never parsed by the shell.
func pauseWrap(argv []string) []string {
	return append([]string{"sh", "-c", `"$@"; s=$?; printf '\nPress Enter to close this window...'; read _; exit $s`, "flow-signin"}, argv...)
}

// shellJoin quotes argv for a POSIX shell.
func shellJoin(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = shellQuote(a)
	}
	return strings.Join(q, " ")
}

func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func appleScriptString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// windowsLine quotes argv for cmd.exe. Arguments containing characters that
// cmd expands even inside quotes are refused instead of escaped.
func windowsLine(argv []string) (string, error) {
	q := make([]string, len(argv))
	for i, a := range argv {
		if strings.ContainsAny(a, "\"%\r\n") {
			return "", fmt.Errorf("agentcli: cannot pass %q to cmd.exe safely", a)
		}
		if a == "" || strings.ContainsAny(a, " \t&()^|<>!") {
			a = `"` + a + `"`
		}
		q[i] = a
	}
	return strings.Join(q, " "), nil
}
