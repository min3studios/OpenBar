package main

import (
	"slices"
	"strings"

	"candle/lang"
)

// What each CLI is offered in the chat's picker: the models worth a button
// and the reasoning efforts it takes. It is data, checked against the CLIs
// themselves, because none of them is asked over the network.
//
//   - Claude Code 2.1.346, `claude --help`:
//     --model <model>  "Use an alias for the latest model (e.g. 'fable', 'opus', or 'sonnet') or a model's full name"
//     --effort <level> "(low, medium, high, xhigh, max)"
//   - Codex 0.177.1, `codex exec --help`: -m, --model <MODEL>; the effort is
//     the config key model_reasoning_effort (named there, under --remote),
//     and `codex debug models --bundled` (offline) lists gpt-6.2-astra,
//     gpt-6.2-sol, gpt-6.1-terra, gpt-6-luna and gpt-5.5, each taking low,
//     medium, high and xhigh (some also max and ultra, which are left out).
//   - OpenCode 1.18.1, `opencode run --help`: -m provider/model, and
//     --variant, "provider-specific reasoning effort". The variants differ
//     by model, so no effort is offered; the adapter still passes one.

// chatModel is one model a CLI is offered by name.
type chatModel struct {
	id, name, note string // note is a line of lang text; empty has none
	more           bool   // listed under "More models"
}

// chatEffort is one reasoning effort.
type chatEffort struct{ id, label string }

// chatCatalog is what one CLI offers. A CLI with no efforts takes none.
type chatCatalog struct {
	models  []chatModel
	efforts []chatEffort
}

var chatCatalogs = map[string]chatCatalog{
	"claude": {
		models: []chatModel{
			{id: "fable", name: "Fable", note: "最强的模型，适合复杂的任务"},
			{id: "opus", name: "Opus", note: "深度推理，适合长时间的复杂工作"},
			{id: "sonnet", name: "Sonnet", note: "速度与能力均衡，适合日常使用"},
		},
		efforts: []chatEffort{{"low", "低强度"}, {"medium", "中强度"}, {"high", "高强度"}, {"xhigh", "超高强度"}, {"max", "最高强度"}},
	},
	"codex": {
		models: []chatModel{
			{id: "gpt-6.2-astra", name: "GPT-6.2 Astra", note: "最强的模型，适合复杂的编程和专业工作"},
			{id: "gpt-6.2-sol", name: "GPT-6.2 Sol", note: "快速的主力模型，适合编程和日常工作"},
			{id: "gpt-6.1-terra", name: "GPT-6.1 Terra", note: "高效，擅长看图和操作电脑"},
			{id: "gpt-6-luna", name: "GPT-6 Luna", note: "快速又便宜，适合较简单的任务"},
			{id: "gpt-5.5", name: "GPT-5.5", note: "旧版模型", more: true},
		},
		efforts: []chatEffort{{"low", "低强度"}, {"medium", "中强度"}, {"high", "高强度"}, {"xhigh", "超高强度"}},
	},
	"opencode": {},
}

// chatPrefs are the provider, model and effort last chosen in the picker:
// where the next new chat starts. Kept apart from any thread, which keeps
// its own.
type chatPrefs struct {
	Provider string `json:",omitempty"`
	Model    string `json:",omitempty"`
	Effort   string `json:",omitempty"`
}

// catalog is what the named provider offers.
func chatCatalogOf(provider string) chatCatalog { return chatCatalogs[provider] }

// effortLabel is how the picker names an effort; "" is the CLI's own.
func (c chatCatalog) effortLabel(id string) string {
	if i := slices.IndexFunc(c.efforts, func(e chatEffort) bool { return e.id == id }); i >= 0 {
		return lang.T(c.efforts[i].label)
	}
	return lang.T("默认")
}

// takesEffort is whether the provider can be asked for id: "" always.
func (c chatCatalog) takesEffort(id string) bool {
	return id == "" || slices.ContainsFunc(c.efforts, func(e chatEffort) bool { return e.id == id })
}

// modelName is how the picker names a model: its own name when the catalog
// has it, the typed name otherwise, "Default" for none.
func (c chatCatalog) modelName(id string) string {
	if id == "" {
		return lang.T("默认")
	}
	if i := slices.IndexFunc(c.models, func(m chatModel) bool { return m.id == id }); i >= 0 {
		return c.models[i].name
	}
	return id
}

// chatChoice is what the picker's button says: provider, model and, when
// one is set, the effort.
func chatChoice(provider, model, effort string) string {
	c := chatCatalogOf(provider)
	parts := []string{chatProviderOf(provider).label, c.modelName(model)}
	if effort != "" && c.takesEffort(effort) {
		parts = append(parts, c.effortLabel(effort))
	}
	return strings.Join(parts, " · ")
}
