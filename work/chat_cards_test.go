package main

import (
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// hasComposer is whether the message field is on screen.
func hasComposer(tt *ui.Tester) bool {
	_, ok := tt.Find("消息")
	return ok
}

// A CLI that is not installed blocks the composer with a card that says how
// to install it; Check again opens the composer once it is there.
func TestChatNotInstalledCard(t *testing.T) {
	r := newFakeRig(t)
	r.status = map[string]providerStatus{}
	tt := openChatDialog(t, r.chatRig)
	if !tt.HasText("没有找到 Claude Code") || !tt.HasText("npm install -g @anthropic-ai/claude-code") {
		t.Errorf("no install card: %v", tt.Texts())
	}
	if hasComposer(tt) || tt.HasText("解释这个指标的作用") {
		t.Error("the composer or its prompts are open without a CLI")
	}
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}}
	click(t, tt, "重新检查")
	settleFrames(tt, r.chatRig)
	if !hasComposer(tt) || tt.HasText("没有找到 Claude Code") {
		t.Errorf("Check again did not open the composer: %v", tt.Texts())
	}
}

// Signed out, the card sends the user to the CLI's own sign-in in their
// terminal; Flow only opens the window and asks again afterwards.
func TestChatSignedOutCard(t *testing.T) {
	r := newFakeRig(t)
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true}}
	tt := openChatDialog(t, r.chatRig)
	for _, want := range []string{"登录你的 Claude 账户", "登录在 Claude Code 自己的终端窗口里完成，Flow 不会看到你的账号凭据。登录好后点“重新检查”。"} {
		if !tt.HasText(want) {
			t.Errorf("the sign-in card lacks %q", want)
		}
	}
	if hasComposer(tt) {
		t.Fatal("the composer is open while signed out")
	}
	click(t, tt, "打开终端登录")
	if len(r.terminal) != 1 || len(r.terminal[0]) != 3 || r.terminal[0][1] != "auth" || r.terminal[0][2] != "login" {
		t.Errorf("terminal opened with %v", r.terminal)
	}
	if len(r.ad.requests()) != 0 {
		t.Error("signing in started a CLI turn")
	}
	r.status = map[string]providerStatus{"claude": {Installed: true, AuthKnown: true, SignedIn: true}}
	click(t, tt, "重新检查")
	settleFrames(tt, r.chatRig)
	if !hasComposer(tt) {
		t.Errorf("signed in, but the composer stayed closed: %v", tt.Texts())
	}
}

// Where the watchlist is folded or in the band there is no panel to put the
// chat in: Alt+C and the Tools menu open the window, and while it is open the
// chart's letter keys do not start a symbol search.
func TestChatEntryPoints(t *testing.T) {
	r := newFakeRig(t)
	r.a.set.Chart.Watchlist = "bottom"
	tt := newTester(r.a, true)
	press(tt, ui.Alt, ui.KeyC)
	r.drain()
	tt.Frame()
	if !r.cs.open || !r.a.modalOpen() {
		t.Fatal("Alt+C did not open the AI assistant")
	}
	typeText(t, tt, "消息", "btc")
	if r.a.symSearch {
		t.Error("typing in the composer opened the symbol search")
	}
	click(t, tt, "关闭 AI 助手")
	if r.cs.open {
		t.Fatal("close did not close")
	}
	click(t, tt, "工具")
	click(t, tt, "AI 助手")
	if !r.cs.open {
		t.Error("the Tools menu did not open the AI assistant")
	}
}

// English shows no Chinese on either card.
func TestChatCardsEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	for _, st := range []map[string]providerStatus{{}, {"claude": {Installed: true, AuthKnown: true}}} {
		r := newFakeRig(t)
		r.status = st
		tt := openChatDialog(t, r.chatRig)
		for _, s := range tt.Texts() {
			for _, c := range s {
				if unicode.Is(unicode.Han, c) {
					t.Errorf("Chinese on a card: %q", s)
					break
				}
			}
		}
	}
}
