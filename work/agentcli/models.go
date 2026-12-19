package agentcli

import (
	"context"
	"regexp"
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
