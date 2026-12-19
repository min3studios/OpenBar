package main

import (
	"slices"
	"strings"

	"candle/agentcli"
	"candle/lang"
)

// What each CLI is offered in the chat's picker: the models it lists itself
// (see chat_catalog.go) and, for each, the reasoning efforts it takes. The
// tables below are only the built-in "defaults", shown until a CLI has been
// asked and when it cannot be, so the picker is never empty. They are checked
// against the CLIs themselves:
//
//   - Claude Code 2.1.346, `claude --help`:
//     --model <model>  "Use an alias for the latest model (e.g. 'fable', 'opus', or 'sonnet') or a model's full name"
//     --effort <level> "(low, medium, high, xhigh, max)"
//   - Codex 0.177.1, `codex debug models --bundled` (offline): gpt-6.2-astra,
//     gpt-6.2-sol, gpt-6.1-terra, gpt-6-luna and gpt-5.5, each taking low,
//     medium, high and xhigh (some also max and ultra).
//   - OpenCode 1.18.1: the models depend on the providers the user set up,
//     and the variants differ by model, so there are none built in.

// catalogState is where a catalog came from.
type catalogState int

const (
	catalogDefaults catalogState = iota // the built-in table
	catalogSaved                        // the list saved on disk by an earlier run
	catalogLive                         // the CLI's answer, this run
)

// chatCatalog is what one CLI offers.
type chatCatalog struct {
	models []agentcli.Model // an entry with an empty ID describes the CLI's own default
	state  catalogState
}

// The built-in tables. Descriptions are lang text; a CLI's own are not, and
// lang.T leaves them as they are.
var defaultCatalogs = map[string][]agentcli.Model{
	"claude": {
		{ID: "fable", Name: "Fable", Description: "最强的模型，适合复杂的任务"},
		{ID: "opus", Name: "Opus", Description: "深度推理，适合长时间的复杂工作"},
		{ID: "sonnet", Name: "Sonnet", Description: "速度与能力均衡，适合日常使用"},
	},
	"codex": {
		{ID: "gpt-6.2-astra", Name: "GPT-6.2 Astra", Description: "最强的模型，适合复杂的编程和专业工作"},
		{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Description: "快速的主力模型，适合编程和日常工作"},
		{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Description: "高效，擅长看图和操作电脑"},
		{ID: "gpt-6-luna", Name: "GPT-6 Luna", Description: "快速又便宜，适合较简单的任务"},
		{ID: "gpt-5.5", Name: "GPT-5.5", Description: "旧版模型", Legacy: true},
	},
	"opencode": nil,
}

// defaultEfforts are what a CLI is taken to accept for a model its list does
// not describe (the default model, one saved by an older run).
var defaultEfforts = map[string][]string{
	"claude":   {"low", "medium", "high", "xhigh", "max"},
	"codex":    {"low", "medium", "high", "xhigh"},
	"opencode": nil,
}

func init() { // the built-in models take the CLI's usual efforts
	for name, ms := range defaultCatalogs {
		for i := range ms {
			ms[i].Efforts = defaultEfforts[name]
		}
	}
}

// chatEffortLabels name the efforts the CLIs report; one not here is shown as it is.
var chatEffortLabels = map[string]string{
	"none": "关闭推理", "minimal": "极低档", "low": "低档", "medium": "中档", "high": "高档", "xhigh": "超高档", "max": "最高档", "ultra": "极限档",
}

// chatPrefs are the provider, model and effort last chosen in the picker:
// where the next new chat starts. Kept apart from any thread, which keeps
// its own.
type chatPrefs struct {
	Provider string `json:",omitempty"`
	Model    string `json:",omitempty"`
	Effort   string `json:",omitempty"`
}

// knownProvider is whether this version of Flow can drive the CLI.
func knownProvider(name string) bool {
	return slices.ContainsFunc(chatProviders, func(p chatProvider) bool { return p.name == name })
}

// effortLabel is how the picker names an effort; "" is the CLI's own.
func chatEffortLabel(id string) string {
	if id == "" {
		return lang.T("默认")
	}
	if l, ok := chatEffortLabels[id]; ok {
		return lang.T(l)
	}
	return id
}

// find is the catalog's entry for a model id.
func (c chatCatalog) find(id string) (agentcli.Model, bool) {
	i := slices.IndexFunc(c.models, func(m agentcli.Model) bool { return m.ID == id })
	if i < 0 {
		return agentcli.Model{}, false
	}
	return c.models[i], true
}

// effortsOf are the efforts the model takes: its own list, or the CLI's usual
// ones for a model the list does not describe.
func (c chatCatalog) effortsOf(provider, model string) []string {
	if m, ok := c.find(model); ok {
		return m.Efforts
	}
	return defaultEfforts[provider]
}

// takesEffort is whether the model can be asked for effort: "" always.
func (c chatCatalog) takesEffort(provider, model, effort string) bool {
	return effort == "" || slices.Contains(c.effortsOf(provider, model), effort)
}

// modelName is how the picker names a model: the CLI's name for it, the id
// when the list lacks it (a model saved by an earlier run), "Default" for none.
func (c chatCatalog) modelName(id string) string {
	if id == "" {
		return lang.T("默认")
	}
	if m, ok := c.find(id); ok {
		return m.Name
	}
	return id
}

// choice is what the picker's button says: provider, model and, when one is
// set, the effort.
func (cs *chatState) choice(provider, model, effort string) string {
	c := cs.catalog(provider)
	parts := []string{chatProviderOf(provider).label, c.modelName(model)}
	if effort != "" && c.takesEffort(provider, model, effort) {
		parts = append(parts, chatEffortLabel(effort))
	}
	return strings.Join(parts, " · ")
}

// legacyHas is whether id is one of the catalog's older models.
func (c chatCatalog) legacyHas(id string) bool {
	m, ok := c.find(id)
	return ok && m.Legacy
}

// chatGroupNames are the providers OpenCode fronts, as people write them;
// one not here is made of its id.
var chatGroupNames = map[string]string{
	"opencode": "OpenCode", "opencode-go": "OpenCode Go", "openai": "OpenAI", "anthropic": "Anthropic", "google": "Google",
	"github-copilot": "GitHub Copilot", "openrouter": "OpenRouter", "xai": "xAI", "deepseek": "DeepSeek", "ollama": "Ollama",
}

// chatGroupName is a provider's id, said as its name: "opencode-go" is "OpenCode Go".
func chatGroupName(id string) string {
	if n, ok := chatGroupNames[id]; ok {
		return n
	}
	words := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
