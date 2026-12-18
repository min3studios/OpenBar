// Command candleshim is OpenBar.exe and Candle.exe in Flow's Windows builds.
// Flow was OpenBar, and Candle up to 0.6.1: those versions' updaters put
// Flow.exe beside the executable they ran from and start it again, and so do
// the shortcuts their users made. This starts Flow.exe instead. tools/release.go
// builds it before mygo build:
//
//	GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H=windowsgui" -o resources/windows-amd64/OpenBar.exe ./cmd/candleshim
package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(exe), "Flow.exe"), os.Args[1:]...)
	if err := cmd.Start(); err != nil {
		os.Exit(1)
	}
}
