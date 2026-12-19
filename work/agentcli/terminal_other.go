//go:build !windows

package agentcli

import "os/exec"

func setTerminalAttr(*exec.Cmd, []string) {}
