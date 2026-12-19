package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/agentcli"
	"candle/lang"
)

// An empty chat explains itself and offers prompts; one typed and sent shows
// both sides of the exchange, with Enter sending and Shift+Enter a new line.
func TestChatComposerSendsOnEnter(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("Done reading."), chatScript{events: []agentcli.Event{chatSay("Second answer")}})
	tt := openChatDialog(t, r.chatRig)
	for _, want := range []string{"向 AI 助手提问", "解释这个指标的作用", "写一个 Pine Script 的 RSI 背离指标", "检查我的策略是否过拟合"} {
		if !tt.HasText(want) {
			t.Errorf("the empty chat lacks %q", want)
		}
	}
	if err := tt.Click("发送"); err == nil && len(r.cs.shown.Messages) > 0 {
		t.Error("Send worked with nothing written")
	}
	typeText(t, tt, "消息", "What is in notes.txt?")
	click(t, tt, "发送")
	r.settle(t, "the turn", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	for _, want := range []string{"What is in notes.txt?", "Done reading.", "Read notes.txt"} {
		if !tt.HasText(want) {
			t.Errorf("transcript lacks %q", want)
		}
	}
	if tt.HasText("向 AI 助手提问") || r.cs.draft != "" {
		t.Errorf("the empty state or the draft stayed after sending: draft %q", r.cs.draft)
	}

	typeText(t, tt, "消息", "line one")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("line two")
	if len(r.ad.requests()) != 1 || r.cs.draft != "line one\nline two" {
		t.Fatalf("Shift+Enter sent or lost the text: draft %q, %d requests", r.cs.draft, len(r.ad.requests()))
	}
	tt.Key(0, ui.KeyEnter)
	r.settle(t, "the second turn", func() bool { return len(r.ad.requests()) == 2 && !r.cs.busy })
	settleFrames(tt, r.chatRig)
	if q := r.ad.requests()[1].Prompt; q != "line one\nline two" || !tt.HasText("Second answer") {
		t.Errorf("Enter sent %q", q)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
	if u := tt.StaticEffects(); len(u) > 0 {
		t.Errorf("effects that read no signal: %v", u)
	}
}

// Send turns into Stop while a turn runs, and back when it ends.
func TestChatComposerStopWhileRunning(t *testing.T) {
	r := newFakeRig(t, chatScript{events: []agentcli.Event{chatSay("Working")}, hang: true})
	tt := openChatDialog(t, r.chatRig)
	typeText(t, tt, "消息", "go")
	click(t, tt, "发送")
	r.settle(t, "the first words", func() bool { return len(r.cs.shown.Messages) == 2 && len(r.cs.shown.Messages[1].Parts) > 0 })
	settleFrames(tt, r.chatRig)
	if _, ok := tt.Find("发送"); ok {
		t.Error("Send is still there while the turn runs")
	}
	click(t, tt, "停止")
	r.settle(t, "the stop", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	if _, ok := tt.Find("停止"); ok || !tt.HasText("已停止") {
		t.Errorf("Stop stayed after the turn ended: %v", tt.Texts())
	}
	if _, ok := tt.Find("发送"); !ok {
		t.Error("Send did not come back")
	}
}

// A suggestion goes into the composer to be edited, not sent.
func TestChatComposerSuggestion(t *testing.T) {
	r := newFakeRig(t)
	tt := openChatDialog(t, r.chatRig)
	click(t, tt, "检查我的策略是否过拟合")
	if r.cs.draft != "检查我的策略是否过拟合" || len(r.ad.requests()) != 0 {
		t.Errorf("draft %q, %d requests", r.cs.draft, len(r.ad.requests()))
	}
	if err := tt.Click("发送"); err != nil {
		t.Errorf("Send is not enabled for the suggestion: %v", err)
	}
}

// The picker lists the CLIs found and names the rest; it is fixed once the
// chat has a message.
func TestChatProviderPicker(t *testing.T) {
	r := newFakeRig(t)
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}, "codex": {Installed: true}}
	tt := openChatDialog(t, r.chatRig)
	click(t, tt, "选择 AI 命令行")
	if !tt.HasText(lang.F("未安装：%s", "OpenCode")) {
		t.Errorf("the picker does not name what is missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("OpenCode"); ok {
		t.Error("a CLI that is not installed can be chosen")
	}
	click(t, tt, "Codex")
	if r.cs.live.Provider != "codex" || r.cs.provider != "codex" {
		t.Errorf("provider %q", r.cs.live.Provider)
	}
}
