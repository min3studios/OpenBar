package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ListModels asks OpenCode for the models of the providers the user has set
// up: `opencode models --verbose`, which prints no prompt and calls no model.
// Observed against OpenCode 1.18.1 (about 1 s), it lists only the providers
// that are connected (`opencode auth list`), as a "provider/model" line
// followed by that model's metadata as indented JSON, repeated:
//
//	opencode/claude-fable-5-2
//	{
//	  "id": "claude-fable-5-2", "providerID": "opencode", "name": "Claude Fable 5.2",
//	  "status": "active", "release_date": "...",
//	  "variants": {"low": {"reasoningEffort": "low"}, "high": {...}, ...},
//	  ...cost, limits and capabilities...
//	}
//
// The line is what -m takes; name is shown; the variants are the reasoning
// efforts --variant takes, which differ by model (none, minimal, low ... max,
// thinking); a status other than "active" or "beta" marks an older model.
// The list can run to hundreds of models, so each carries its provider as
// Group.
func (o OpenCode) ListModels(ctx context.Context, dir string) ([]Model, error) {
	path, err := o.resolve("opencode")
	if err != nil {
		return nil, err
	}
	out, err := runForOutput(ctx, path, []string{"models", "--verbose"}, dir)
	if err != nil {
		return nil, errors.New("agentcli: opencode models: " + err.Error())
	}
	return parseOpenCodeModels(out)
}

func parseOpenCodeModels(out []byte) ([]Model, error) {
	var models []Model
	var head string
	var body bytes.Buffer
	inObject := false
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case inObject:
			body.WriteString(line + "\n")
			if line == "}" {
				inObject = false
				if m, ok := openCodeModel(head, body.Bytes()); ok {
					models = append(models, m)
				}
			}
		case line == "{":
			inObject = true
			body.Reset()
			body.WriteString("{\n")
		case strings.Contains(line, "/") && !strings.ContainsAny(line, " \t"):
			head = line
		}
	}
	if len(models) == 0 {
		return nil, errors.New("agentcli: opencode lists no models")
	}
	return models, nil
}

func openCodeModel(head string, body []byte) (Model, bool) {
	var d struct {
		ID         string                     `json:"id"`
		ProviderID string                     `json:"providerID"`
		Name       string                     `json:"name"`
		Status     string                     `json:"status"`
		Variants   map[string]json.RawMessage `json:"variants"`
	}
	if json.Unmarshal(body, &d) != nil || d.ProviderID == "" || d.ID == "" {
		return Model{}, false
	}
	m := Model{ID: d.ProviderID + "/" + d.ID, Name: firstNonEmpty(d.Name, d.ID), Group: d.ProviderID, Legacy: d.Status != "" && d.Status != "active" && d.Status != "beta"}
	for v := range d.Variants {
		m.Efforts = append(m.Efforts, v)
	}
	m.Efforts = sortEfforts(m.Efforts)
	if head != "" && head != m.ID {
		m.ID = head // the printed line is what -m takes
	}
	return m, true
}
