package agentcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Model is one model a CLI can be asked to use, as the CLI itself lists it.
type Model struct {
	ID          string   // what --model takes; "" is the CLI's own default
	Name        string   // the display name, as the CLI says it ("Opus 5.5")
	Description string   // the CLI's one-line description
	Efforts     []string // reasoning efforts this model takes, in the CLI's order; none when it takes none
	Group       string   // the provider a model belongs to, for CLIs that front several (OpenCode)
	Legacy      bool     // an older model the CLI keeps listed, shown under "More models"
}

// ModelLister is implemented by adapters that can ask their CLI for its model
// list. It never sends a prompt and so costs nothing; dir is the folder to
// run in (Flow's empty chat workspace). An error means the CLI could not be
// asked (missing, signed out, slow): the caller keeps what it had.
type ModelLister interface {
	ListModels(ctx context.Context, dir string) ([]Model, error)
}

// modelsTimeout bounds one list request; a variable so tests can shorten it.
var modelsTimeout = 10 * time.Second

// effortOrder is how the CLIs' efforts rank from least to most; one a CLI
// reports that is not here goes after these, in the order it came.
var effortOrder = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

var versionNameRE = regexp.MustCompile(`^\d{1,3}$`)

// ModelNameFromID makes a readable name of a Claude model id when the CLI
// gives no display name: claude-opus-5-5 is "Opus 5.5", claude-haiku-4-5-20251001
// "Haiku 4.5", claude-3-5-sonnet-20241022 "Sonnet 3.5". An id it does not
// understand is returned as it is.
func ModelNameFromID(id string) string {
	parts := strings.Split(strings.TrimPrefix(id, "claude-"), "-")
	var family string
	var nums []string
	for _, p := range parts {
		switch {
		case p == "":
		case versionNameRE.MatchString(p):
			nums = append(nums, p)
		case allDigits(p): // a release date such as 20251001
		case family == "":
			family = strings.ToUpper(p[:1]) + p[1:]
		default:
			return id
		}
	}
	if family == "" {
		return id
	}
	if len(nums) == 0 {
		return family
	}
	return family + " " + strings.Join(nums, ".")
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// sortEfforts puts efforts in effortOrder; unknown ones follow, in the order given.
func sortEfforts(efforts []string) []string {
	rank := func(e string) int {
		for i, o := range effortOrder {
			if o == e {
				return i
			}
		}
		return len(effortOrder)
	}
	out := append([]string(nil), efforts...)
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

// outputLimit caps what a listing may print: far more than any catalog.
const outputLimit = 16 << 20

// runForOutput runs a CLI to completion for its stdout, in its own process
// group, within modelsTimeout.
func runForOutput(ctx context.Context, path string, args []string, dir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	cmd := newCmd(path, args, Request{Dir: dir})
	cmd.WaitDelay = killGrace
	setProcAttr(cmd)
	stderr := &tailBuffer{max: stderrCap}
	cmd.Stderr = stderr
	var out bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &out, left: outputLimit}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	finished := make(chan struct{})
	defer close(finished)
	go func() { // stop the whole group on timeout, as the runner does
		select {
		case <-ctx.Done():
			killGroup(cmd)
		case <-finished:
		}
	}()
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out.Bytes(), nil
}

// limitedWriter fails once more than left bytes are written.
type limitedWriter struct {
	w    io.Writer
	left int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if len(p) > l.left {
		return 0, errors.New("output too long")
	}
	l.left -= len(p)
	return l.w.Write(p)
}
