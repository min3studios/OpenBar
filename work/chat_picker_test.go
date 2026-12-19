package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"candle/agentcli"
	"candle/lang"
)

const pickerLabel = "选择模型和推理强度"

// A rig whose machine has Claude Code (signed in) and Codex, and not OpenCode.
func pickerRig(t *testing.T, scripts ...chatScript) *fakeRig {
	r := newFakeRig(t, scripts...)
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}, "codex": {Installed: true}}
	return r
}

// The footer's button names the CLI, model and effort; its panel has a tab
// for each CLI with its state, the models with their lines, and the efforts;
// a pick is kept for new chats, and the button follows it.
func TestChatPickerChoosesModelAndEffort(t *testing.T) {
	r := pickerRig(t)
	file := filepath.Join(t.TempDir(), "settings.json")
	r.a.file = file
	tt := openChatDialog(t, r.chatRig)
	cs := r.cs
	if !tt.HasText("Claude Code · 默认") {
		t.Fatalf("the button says %v", tt.Texts())
	}
	click(t, tt, pickerLabel)
	for _, want := range []string{"Fable", "Opus", "Sonnet", "默认模型", "已登录", "推理强度", "低档", "超高档", "最高档", "最强的模型，适合复杂的任务"} {
		if !tt.HasText(want) {
			t.Errorf("the panel lacks %q: %v", want, tt.Texts())
		}
	}
	click(t, tt, "高档")
	if cs.effort != "high" || cs.live.Effort != "high" {
		t.Fatalf("effort %q", cs.effort)
	}
	click(t, tt, "Opus")
	if cs.provider != "claude" || cs.model != "opus" || cs.effort != "high" {
		t.Fatalf("picked %q %q %q", cs.provider, cs.model, cs.effort)
	}
	if _, ok := tt.Find("Sonnet"); ok {
		t.Error("the panel stayed open after a pick")
	}
	if !tt.HasText("Claude Code · Opus · 高档") {
		t.Errorf("the button says %v", tt.Texts())
	}
	if got := loadSettings(file).Chat; got != (chatPrefs{"claude", "opus", "high"}) {
		t.Errorf("kept %+v", got)
	}
	// The pick is what the next message asks for.
	typeText(t, tt, "消息", "hi")
	click(t, tt, "发送")
	r.settle(t, "the turn", func() bool { return len(r.ad.requests()) == 1 && !cs.busy })
	if req := r.ad.requests()[0]; req.Model != "opus" || req.Effort != "high" {
		t.Errorf("the CLI was asked for %q %q", req.Model, req.Effort)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
}

// Browsing another CLI's tab changes nothing until a model is picked there;
// an effort chosen first goes with it, and the old CLI's model does not.
func TestChatPickerSwitchesCLI(t *testing.T) {
	r := pickerRig(t)
	cs := r.cs
	tt := openChatDialog(t, r.chatRig)
	cs.setModel("opus")
	cs.setEffort("max")
	click(t, tt, pickerLabel)
	click(t, tt, "Codex")
	if cs.provider != "claude" {
		t.Fatal("browsing a tab switched the CLI")
	}
	if !tt.HasText("GPT-6.2 Astra") || tt.HasText("Fable") || !tt.HasText("已安装") {
		t.Errorf("Codex's tab shows %v", tt.Texts())
	}
	if _, ok := tt.Find("最高档"); ok {
		t.Error("Codex was offered Claude's max effort")
	}
	click(t, tt, "中档")
	if cs.effort != "max" {
		t.Error("an effort picked on another tab changed the current one")
	}
	click(t, tt, "GPT-6.2 Sol")
	if cs.provider != "codex" || cs.model != "gpt-6.2-sol" || cs.effort != "medium" || cs.live.Provider != "codex" {
		t.Errorf("picked %q %q %q", cs.provider, cs.model, cs.effort)
	}
	if !tt.HasText("Codex · GPT-6.2 Sol · 中档") {
		t.Errorf("the button says %v", tt.Texts())
	}
}

// A CLI that is not here is named so and its models cannot be picked; one
// that takes no effort has no efforts row; there is nowhere to type a model.
func TestChatPickerStates(t *testing.T) {
	r := pickerRig(t)
	cs := r.cs
	tt := openChatDialog(t, r.chatRig)
	click(t, tt, pickerLabel)
	click(t, tt, "OpenCode")
	if _, ok := tt.Find("低档"); !tt.HasText("未安装") || ok {
		t.Errorf("OpenCode's tab shows %v", tt.Texts())
	}
	if err := tt.Click("默认模型"); err == nil && cs.provider == "opencode" {
		t.Error("a CLI that is not installed was picked")
	}
	r.status["opencode"] = providerStatus{Installed: true}
	cs.checkProviders()
	r.drain()
	tt.Key(0, ui.KeyEscape) // the panel is made as it opens, with what is known then
	tt.Frame()
	click(t, tt, pickerLabel)
	click(t, tt, "OpenCode")
	click(t, tt, "默认模型")
	if cs.provider != "opencode" || cs.model != "" || cs.effort != "" {
		t.Errorf("pick: %q %q %q", cs.provider, cs.model, cs.effort)
	}
	click(t, tt, pickerLabel)
	for _, field := range []string{"模型名称", "自定义模型"} {
		if _, ok := tt.Find(field); ok {
			t.Errorf("%q: a model can be typed", field)
		}
	}
}

// Once a chat has a message another CLI cannot be picked, a model can, and
// nothing while a turn runs; a CLI that is signed out or missing still has
// the picker beside its card.
func TestChatPickerLocksAfterMessages(t *testing.T) {
	r := pickerRig(t, chatScript{events: []agentcli.Event{chatSay("Working")}, hang: true})
	cs := r.cs
	tt := openChatDialog(t, r.chatRig)
	typeText(t, tt, "消息", "go")
	click(t, tt, "发送")
	r.settle(t, "the first words", func() bool { return len(cs.shown.Messages) == 2 && len(cs.shown.Messages[1].Parts) > 0 })
	settleFrames(tt, r.chatRig)
	if err := tt.Click(pickerLabel); err == nil && tt.HasText("Fable") {
		t.Error("the picker opened while a turn runs")
	}
	click(t, tt, "停止")
	r.settle(t, "the stop", func() bool { return !cs.busy })
	settleFrames(tt, r.chatRig)
	click(t, tt, pickerLabel)
	if err := tt.Click("Codex"); err == nil && cs.provider == "codex" {
		t.Error("the CLI changed in a chat with messages")
	}
	if !cs.canEdit() && cs.provider != "claude" {
		t.Errorf("provider %q", cs.provider)
	}
	click(t, tt, "Sonnet")
	if cs.model != "sonnet" || cs.live.Model != "sonnet" {
		t.Errorf("model %q", cs.model)
	}

	r = pickerRig(t)
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true}, "codex": {Installed: true}}
	tt = openChatDialog(t, r.chatRig)
	if !tt.HasText("登录你的 Claude 账户") {
		t.Fatalf("no sign-in card: %v", tt.Texts())
	}
	click(t, tt, pickerLabel)
	if !tt.HasText("未登录") {
		t.Errorf("the tab does not say signed out: %v", tt.Texts())
	}
	click(t, tt, "Codex")
	click(t, tt, "GPT-6.2 Sol")
	settleFrames(tt, r.chatRig)
	if _, ok := tt.Find("消息"); !ok || r.cs.provider != "codex" {
		t.Errorf("picking Codex did not open its composer: %v", tt.Texts())
	}
}

// The panel on the side has the same picker.
func TestChatPickerInThePanel(t *testing.T) {
	r := pickerRig(t)
	tt := openChatPanel(t, r.chatRig)
	click(t, tt, pickerLabel)
	click(t, tt, "Sonnet")
	if r.cs.model != "sonnet" || !tt.HasText("Claude Code · Sonnet") {
		t.Errorf("model %q: %v", r.cs.model, tt.Texts())
	}
}

// English shows no Chinese in the picker.
func TestChatPickerEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	r := pickerRig(t)
	r.status["opencode"] = providerStatus{Installed: true}
	r.serve(map[string][]agentcli.Model{"opencode": fakeOpenCodeList()})
	tt := openChatDialog(t, r.chatRig)
	click(t, tt, "Choose model and reasoning effort")
	settleFrames(tt, r.chatRig)
	click(t, tt, "Codex")
	click(t, tt, "More models (1)")
	click(t, tt, "OpenCode")
	settleFrames(tt, r.chatRig)
	typeText(t, tt, "Search models", "zzz")
	for _, want := range []string{"No matching models", "Search models"} {
		if !tt.HasText(want) {
			t.Errorf("the panel lacks %q", want)
		}
	}
	click(t, tt, "Claude Code")
	settleFrames(tt, r.chatRig)
	if !tt.HasText("Showing the built-in defaults") {
		t.Errorf("no note: %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		for _, c := range s {
			if c >= 0x4e00 && c <= 0x9fff {
				t.Errorf("Chinese in the English picker: %q", s)
				break
			}
		}
	}
}

// The models, names and efforts are the CLI's own: with the lists, Claude
// Code names its models with their numbers, the older ones are behind "More
// models", the default row says which model that is, and a model that takes
// no effort has no efforts row.
func TestChatPickerListsFromCLI(t *testing.T) {
	r, _ := listRig(t, fakeClaudeList())
	tt := openChatPanel(t, r.chatRig)
	click(t, tt, pickerLabel)
	for _, want := range []string{"Opus 5.5", "Fable 5.2", "Sonnet 5.5", "Opus 5.5 · For complex work and everyday tasks", "更多模型 (2)", "最高档"} {
		if !tt.HasText(want) {
			t.Errorf("the panel lacks %q: %v", want, tt.Texts())
		}
	}
	for _, not := range []string{"Opus 4.6", "Haiku 4.5", "显示的是内置的默认列表", "正在加载模型…"} {
		if tt.HasText(not) {
			t.Errorf("the panel shows %q: %v", not, tt.Texts())
		}
	}
	click(t, tt, "更多模型 (2)")
	click(t, tt, "Haiku 4.5")
	if r.cs.model != "claude-haiku-4-5-20251001" || !tt.HasText("Claude Code · Haiku 4.5") {
		t.Errorf("model %q: %v", r.cs.model, tt.Texts())
	}
	click(t, tt, pickerLabel)
	if _, ok := tt.Find("chat-efforts"); ok || slices.Contains(tt.Texts(), "推理强度") {
		t.Errorf("a model that takes no effort has an efforts row: %v", tt.Texts())
	}
	if _, ok := tt.Find("模型名称"); ok {
		t.Error("a model name can be typed")
	}
}

// While the CLI is being asked the panel says so, and shows the list when it
// comes, without being reopened; when the CLI cannot answer it says which
// list it shows instead, the saved one or the built-in defaults.
func TestChatPickerLoadingAndNotes(t *testing.T) {
	r, _ := listRig(t, fakeClaudeList())
	var held []func()
	r.cs.async = func(f func()) { held = append(held, f) } // a goroutine not yet run
	tt := openChatPanel(t, r.chatRig)
	step := func() {
		jobs := held
		held = nil
		for _, f := range jobs {
			f()
		}
		settleFrames(tt, r.chatRig)
	}
	step() // the probe answers, and the request for the models is made
	click(t, tt, pickerLabel)
	if !tt.HasText("正在加载模型…") || !tt.HasText("Fable") || tt.HasText("Fable 5.2") {
		t.Fatalf("while loading: %v", tt.Texts())
	}
	step()
	if tt.HasText("正在加载模型…") || !tt.HasText("Fable 5.2") || !tt.HasText("Opus 5.5") {
		t.Errorf("the list did not replace the defaults in the open panel: %v", tt.Texts())
	}

	// A later run, the CLI silent: the saved list.
	r2, _ := listRig(t, nil)
	r2.cs.dir = r.cs.dir
	tt = openChatPanel(t, r2.chatRig)
	click(t, tt, pickerLabel)
	settleFrames(tt, r2.chatRig) // opening asks the CLI again
	if !tt.HasText("显示的是已保存的列表") || !tt.HasText("Fable 5.2") {
		t.Errorf("saved list: %v", tt.Texts())
	}
	// Nothing saved: the defaults, and they say so.
	r3, _ := listRig(t, nil)
	tt = openChatPanel(t, r3.chatRig)
	click(t, tt, pickerLabel)
	settleFrames(tt, r3.chatRig)
	if !tt.HasText("显示的是内置的默认列表") || !tt.HasText("Fable") || tt.HasText("Fable 5.2") {
		t.Errorf("defaults: %v", tt.Texts())
	}
}

// OpenCode's models, many of them, are grouped by provider and found by a
// search that only narrows what the CLI listed.
func TestChatPickerGroupsAndSearches(t *testing.T) {
	r, _ := listRig(t, fakeClaudeList())
	r.status["opencode"] = providerStatus{Installed: true, Version: "1.18.1"}
	r.serve(map[string][]agentcli.Model{"claude": fakeClaudeList(), "opencode": fakeOpenCodeList()})
	tt := openChatPanel(t, r.chatRig)
	click(t, tt, pickerLabel)
	if _, ok := tt.Find("搜索模型"); ok {
		t.Error("a short list has a search box")
	}
	click(t, tt, "OpenCode")
	settleFrames(tt, r.chatRig)
	for _, want := range []string{"OpenCode", "OpenCode Go", "Big Pickle", "MiniMax M3", "搜索模型"} {
		if !tt.HasText(want) {
			t.Errorf("the panel lacks %q: %v", want, tt.Texts())
		}
	}
	typeText(t, tt, "搜索模型", "kimi")
	if !tt.HasText("Kimi K3") || tt.HasText("Big Pickle") || tt.HasText("MiniMax M3") {
		t.Errorf("search kimi: %v", tt.Texts())
	}
	typeText(t, tt, "搜索模型", "zzz")
	if !tt.HasText("没有匹配的模型") || tt.HasText("Kimi K3") {
		t.Errorf("search zzz: %v", tt.Texts())
	}
	if r.cs.provider != "claude" {
		t.Error("searching changed the CLI")
	}
}

// A model saved by an earlier run that the list lacks stays selected, named
// as saved, in a chat that has messages.
func TestChatPickerSavedModelNotListed(t *testing.T) {
	r, _ := listRig(t, nil, chatScript{events: []agentcli.Event{chatSay("ok")}})
	r.a.set.Chat = chatPrefs{"claude", "my-typed-model", ""}
	tt := openChatPanel(t, r.chatRig)
	typeText(t, tt, "消息", "hi")
	click(t, tt, "发送")
	r.settle(t, "the turn", func() bool { return !r.cs.busy })
	r.serve(map[string][]agentcli.Model{"claude": fakeClaudeList()})
	r.cs.lists["claude"].gotAt = time.Time{}
	settleFrames(tt, r.chatRig)
	click(t, tt, pickerLabel)
	if !tt.HasText("不在当前列表中") || !tt.HasText("Claude Code · my-typed-model") || r.cs.model != "my-typed-model" {
		t.Errorf("model %q: %v", r.cs.model, tt.Texts())
	}
}

func TestChatPickerShot(t *testing.T) {
	r, _ := listRig(t, fakeClaudeList())
	r.status["opencode"] = providerStatus{Installed: true, Version: "1.18.1"}
	r.serve(map[string][]agentcli.Model{"claude": fakeClaudeList(), "codex": fakeCodexList(), "opencode": fakeOpenCodeList()})
	tt := openChatPanel(t, r.chatRig)
	r.cs.setModel("opus")
	r.cs.setEffort("high")
	settleFrames(tt, r.chatRig)
	click(t, tt, pickerLabel)
	settleFrames(tt, r.chatRig)
	shot(t, tt, "chat-picker2")
	click(t, tt, "Codex")
	settleFrames(tt, r.chatRig)
	shot(t, tt, "chat-picker-codex")
	click(t, tt, "OpenCode")
	settleFrames(tt, r.chatRig)
	typeText(t, tt, "搜索模型", "claude")
	shot(t, tt, "chat-picker-opencode")
}
