package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ListModels asks Codex for the models its signed-in account can use:
// `codex debug models` renders the catalog Codex itself holds (it refreshes
// it from its own server first), and `codex debug models --bundled` the one
// shipped inside the binary, offline, when that cannot be done. Neither sends
// a prompt. Observed against Codex 0.177.1, both print
//
//	{"models":[{"slug":"gpt-6-luna","display_name":"GPT-6-Luna",
//	  "description":"Fast and affordable model for easier tasks.",
//	  "visibility":"list","priority":2,"default_reasoning_level":"medium",
//	  "supported_reasoning_levels":[{"effort":"low","description":"..."},...],
//	  ...base_instructions and more, hundreds of KB...}]}
//
// visibility "list" is what Codex's own picker shows ("hide" is for internal
// and opt-in models), priority is its order. The live catalog is the shorter
// and the more accurate: the bundled one lists models the account may not
// have. Nothing marks a model as older, so one whose description starts
// "Legacy" or "Previous generation" is taken to be.
func (c Codex) ListModels(ctx context.Context, dir string) ([]Model, error) {
	path, err := c.resolve("codex")
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, args := range [][]string{{"debug", "models"}, {"debug", "models", "--bundled"}} {
		out, err := runForOutput(ctx, path, args, dir)
		if err == nil {
			var models []Model
			if models, err = parseCodexModels(out); err == nil {
				return models, nil
			}
		}
		errs = append(errs, fmt.Errorf("codex %s: %w", strings.Join(args, " "), err))
	}
	return nil, errors.Join(errs...)
}

func parseCodexModels(out []byte) ([]Model, error) {
	var cat struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Description string `json:"description"`
			Visibility  string `json:"visibility"`
			Priority    int    `json:"priority"`
			Levels      []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(out, &cat); err != nil {
		return nil, err
	}
	type ranked struct {
		Model
		priority int
	}
	var list []ranked
	for _, m := range cat.Models {
		if m.Visibility != "list" || m.Slug == "" {
			continue
		}
		r := ranked{Model{ID: m.Slug, Name: firstNonEmpty(m.DisplayName, m.Slug), Description: m.Description, Legacy: codexLegacy(m.Description)}, m.Priority}
		for _, l := range m.Levels {
			r.Efforts = append(r.Efforts, l.Effort)
		}
		r.Efforts = sortEfforts(r.Efforts)
		list = append(list, r)
	}
	if len(list) == 0 {
		return nil, errors.New("no listed models")
	}
	slices.SortStableFunc(list, func(a, b ranked) int { return a.priority - b.priority })
	out2 := make([]Model, len(list))
	for i, r := range list {
		out2[i] = r.Model
	}
	return out2, nil
}

func codexLegacy(desc string) bool {
	d := strings.ToLower(desc)
	return strings.HasPrefix(d, "legacy") || strings.HasPrefix(d, "previous generation")
}
