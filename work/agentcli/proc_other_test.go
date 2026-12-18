//go:build windows

package agentcli

import "testing"

func waitGone(t *testing.T, pid int) { t.Skip("process-group kill is verified on unix only") }
