package main

import (
	"path/filepath"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"

	"candle/agentcli"
	"candle/lang"
)

// openChatPanel is a window on a rig with the right-hand panel on its AI tab.
func openChatPanel(t *testing.T, r *chatRig) *ui.Tester {
	t.Helper()
	r.a.set.WatchTab = watchTabAI
	tt := newTester(r.a, true)
	settleFrames(tt, r)
	return tt
}

func hasPanelComposer(tt *ui.Tester) bool {
	_, ok := tt.Find("消息")
	return ok
}

// The panel starts on the watchlist; the AI tab swaps its body for the chat,
// the choice is kept, and the other way back brings the watchlist.
func TestChatPanelTabSwitchAndPersist(t *testing.T) {
	r := newFakeRig(t)
	file := filepath.Join(t.TempDir(), "settings.json")
	r.a.file = file
	tt := newTester(r.a, true)
	if hasPanelComposer(tt) || r.a.set.WatchTab != watchTabList {
		t.Fatal("the chat shows before it is chosen")
	}
	if !tt.HasText("自选列表") || !tt.HasText("AI 助手") {
		t.Fatal("the panel has no tabs")
	}
	click(t, tt, "AI 助手")
	settleFrames(tt, r.chatRig)
	if !hasPanelComposer(tt) || !tt.HasText("向 AI 助手提问") || r.a.set.WatchTab != watchTabAI {
		t.Fatalf("the AI tab did not show the chat: %v", tt.Texts())
	}
	if _, ok := tt.Find("切换自选列表"); ok {
		t.Error("the watchlist's bar stayed under the chat")
	}
	if got := loadSettings(file).WatchTab; got != watchTabAI {
		t.Errorf("saved tab %q", got)
	}
	if w := r.a.watchWidth(); w < chatPanelMinW {
		t.Errorf("the panel is %v wide on the chat tab, want %v at least", w, chatPanelMinW)
	}
	click(t, tt, "返回自选列表")
	if _, ok := tt.Find("切换自选列表"); hasPanelComposer(tt) || !ok || r.a.set.WatchTab != watchTabList {
		t.Errorf("back did not bring the watchlist: %v", tt.Texts())
	}
	if loadSettings(file).WatchTab != watchTabList {
		t.Error("the way back was not kept")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
}

// A settings file from before the tab loads on the watchlist, one with the
// tab on the chat opens on it, and an unknown tab is the watchlist.
func TestChatPanelTabSettings(t *testing.T) {
	if s := parseSettings([]byte(`{"Watch":["BTCUSDT"]}`)); s.WatchTab != watchTabList || defaultSettings().WatchTab != watchTabList {
		t.Errorf("an old file opens on %q", s.WatchTab)
	}
	if s := parseSettings([]byte(`{"WatchTab":"ai"}`)); s.WatchTab != watchTabAI {
		t.Errorf("tab %q", s.WatchTab)
	}
	if s := parseSettings([]byte(`{"WatchTab":"nope"}`)); s.WatchTab != watchTabList {
		t.Errorf("tab %q", s.WatchTab)
	}
	r := newFakeRig(t)
	tt := openChatPanel(t, r.chatRig)
	if !hasPanelComposer(tt) || !r.a.aiTab() {
		t.Errorf("a window opened on the AI tab shows %v", tt.Texts())
	}
}

// In the band under the charts, or folded away, the panel has no AI tab and
// Alt+C opens the window; in the column it opens the tab.
func TestChatPanelAvailability(t *testing.T) {
	r := newFakeRig(t)
	tt := newTester(r.a, true)
	press(tt, ui.Alt, ui.KeyC)
	settleFrames(tt, r.chatRig)
	if !r.a.aiTab() || r.cs.open || !hasPanelComposer(tt) {
		t.Fatalf("Alt+C beside the watchlist: tab %v, window %v", r.a.aiTab(), r.cs.open)
	}
	if err := tt.Focus("消息"); err != nil {
		t.Errorf("Alt+C left the cursor out of the composer: %v", err)
	}

	r = newFakeRig(t)
	r.a.set.WatchTab = watchTabAI
	r.a.set.Chart.Watchlist = "bottom"
	tt = newTester(r.a, true)
	if r.a.aiTab() || hasPanelComposer(tt) {
		t.Error("the band has an AI tab")
	}
	press(tt, ui.Alt, ui.KeyC)
	r.drain()
	if !r.cs.open {
		t.Error("Alt+C in the band did not open the window")
	}

	r = newFakeRig(t)
	r.a.set.WatchTab = watchTabAI
	r.a.set.Chart.WatchFolded = true
	tt = newTester(r.a, true)
	if r.a.aiTab() || hasPanelComposer(tt) {
		t.Error("the folded column has an AI tab")
	}
	click(t, tt, "工具")
	click(t, tt, "AI 助手")
	if !r.cs.open {
		t.Error("the Tools menu did not open the window with the column folded")
	}
}

// The panel and the window are one conversation: the text typed, the thread
// and the turn running are the same in both, and there is never a second turn.
func TestChatPanelAndDialogShareOneConversation(t *testing.T) {
	r := newFakeRig(t, chatScript{events: []agentcli.Event{chatSay("Streaming")}, hang: true})
	tt := openChatPanel(t, r.chatRig)
	typeText(t, tt, "消息", "first question")
	click(t, tt, "发送")
	r.settle(t, "the first words", func() bool { return len(r.cs.shown.Messages) == 2 && len(r.cs.shown.Messages[1].Parts) > 0 })
	settleFrames(tt, r.chatRig)
	if !tt.HasText("Streaming") || !tt.HasText("first question") {
		t.Fatalf("the panel shows %v", tt.Texts())
	}
	id := r.cs.live.ID
	typeText(t, tt, "消息", "second, not sent yet")
	click(t, tt, "在完整窗口中打开")
	settleFrames(tt, r.chatRig)
	if !r.cs.open || r.cs.live.ID != id || !tt.HasText("Streaming") {
		t.Fatalf("the window shows another conversation: %v", tt.Texts())
	}
	if !tt.HasText(lang.T("对话已在完整窗口中打开。")) {
		t.Error("the panel does not say the window has the chat")
	}
	if got, ok := tt.Find("消息"); !ok || got.W == 0 || r.cs.draft != "second, not sent yet" {
		t.Errorf("the draft was not carried over: %q", r.cs.draft)
	}
	if n := len(r.ad.requests()); n != 1 {
		t.Errorf("%d turns started", n)
	}
	click(t, tt, "停止")
	r.settle(t, "the stop", func() bool { return !r.cs.busy })
	click(t, tt, "关闭 AI 助手")
	settleFrames(tt, r.chatRig)
	if r.cs.open || !hasPanelComposer(tt) || !tt.HasText("已停止") || !tt.HasText("Streaming") {
		t.Errorf("back in the panel: %v", tt.Texts())
	}
	if n := len(r.ad.requests()); n != 1 {
		t.Errorf("%d turns after the stop", n)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
}

// A turn started in the panel streams on in the window as it opens; the
// panel's menu starts and switches chats.
func TestChatPanelMenu(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("first answer"), chatToolTurn("second answer"))
	tt := openChatPanel(t, r.chatRig)
	cs := r.cs
	cs.send("one")
	r.settle(t, "turn one", func() bool { return !cs.busy })
	first := cs.live.ID
	r.settle(t, "listed", func() bool { return len(cs.list) == 1 })
	click(t, tt, "切换对话")
	click(t, tt, "新对话")
	if cs.live.ID == first || len(cs.shown.Messages) != 0 {
		t.Fatal("New chat did not start an empty one")
	}
	cs.send("two")
	r.settle(t, "turn two", func() bool { return !cs.busy })
	r.settle(t, "both listed", func() bool { return len(cs.list) == 2 })
	settleFrames(tt, r.chatRig)
	click(t, tt, "切换对话")
	click(t, tt, "one")
	settleFrames(tt, r.chatRig)
	if cs.live.ID != first || !tt.HasText("first answer") || tt.HasText("second answer") {
		t.Errorf("the menu did not open the first chat: %v", tt.Texts())
	}
}

// While the cursor is in the panel's composer the chart's keys are quiet:
// letters and digits do not open the symbol search or the bar size picker.
func TestChatPanelQuietsTheChartKeys(t *testing.T) {
	r := newFakeRig(t)
	tt := openChatPanel(t, r.chatRig)
	if r.a.typing() {
		t.Fatal("typing before anything is focused")
	}
	if err := tt.Focus("消息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !r.a.typing() {
		t.Error("the cursor is in the composer but the chart's keys are not told")
	}
	tt.Type("btc 15")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if r.a.symSearch || r.a.ivq.open || r.cs.draft != "btc 1" {
		t.Errorf("search %v, bar size picker %v, draft %q", r.a.symSearch, r.a.ivq.open, r.cs.draft)
	}
	tt.ClickAt(testPoint(300, 300)) // the chart takes the cursor back
	tt.Frame()
	if r.a.typing() {
		t.Error("the chart's keys stay quiet after the cursor left the composer")
	}
}

// English shows no Chinese in the panel.
func TestChatPanelEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	r := newFakeRig(t, chatToolTurn("Done."))
	tt := openChatPanel(t, r.chatRig)
	r.cs.send("hi")
	r.settle(t, "turn", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	click(t, tt, "Switch chat")
	check := func() {
		for _, s := range tt.Texts() {
			for _, c := range s {
				if unicode.Is(unicode.Han, c) {
					t.Errorf("Chinese in the English panel: %q", s)
					break
				}
			}
		}
	}
	check()
	click(t, tt, "Open in the full window")
	check()
}

func TestChatPanelShot(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("The **RSI** divergence indicator marks where price makes a new high while the RSI does not."))
	tt := openChatPanel(t, r.chatRig)
	shot(t, tt, "chat-panel-empty")
	r.cs.send("Explain RSI divergence")
	r.settle(t, "turn", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	shot(t, tt, "chat-panel")
}
