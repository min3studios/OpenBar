package agentcli

import (
	"os/exec"
	"strings"
	"syscall"
)

// setTerminalAttr passes the pre-quoted line to cmd.exe verbatim (Go's own
// argument escaping would mangle the quotes) and hides the launcher's console;
// `start` opens the visible window.
func setTerminalAttr(cmd *exec.Cmd, line []string) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: strings.Join(line, " "), CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
