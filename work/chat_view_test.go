package main

import (
	"strconv"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"

	"candle/agentcli"
	"candle/lang"
)

// openChatDialog opens the screen on a rig and lays it out.
func openChatDialog(t *testing.T, r *chatRig) *ui.Tester {
	t.Helper()
	tt := newTester(r.a, true)
	r.a.openChatDialog()
	r.drain()
	tt.Frame()
	tt.Frame()
	return tt
}

// settleFrames drains what the CLI posted and shows it.
func settleFrames(tt *ui.Tester, r *chatRig) {
	r.drain()
	tt.Frame()
	tt.Frame()
}

func TestChatDialogTranscript(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("Done reading."))
	tt := openChatDialog(t, r.chatRig)
	if !r.a.modalOpen() {
		t.Fatal("the chat screen is open but chart keys would still fire")
	}
	r.cs.send("What is in notes.txt?")
	r.settle(t, "the turn", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	for _, want := range []string{"What is in notes.txt?", "Done reading.", "Read notes.txt"} {
		if !tt.HasText(want) {
			t.Errorf("transcript lacks %q", want)
		}
	}
	if tt.HasText("RESULT-BODY") {
		t.Error("a tool's result shows before the row is opened")
	}
	click(t, tt, "Read notes.txt")
	if !tt.HasText("RESULT-BODY") {
		t.Errorf("opening the tool row did not show its result: %v", tt.Texts())
	}
	click(t, tt, "关闭 AI 助手")
	if r.cs.open || r.a.modalOpen() {
		t.Error("the close button left the screen open")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
}

// The list shows the saved chats; a click opens one, New chat starts an
// empty one, and the trash and the pencil delete and rename.
func TestChatDialogChatList(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("first answer"), chatToolTurn("second answer"))
	tt := openChatDialog(t, r.chatRig)
	cs := r.cs
	cs.send("one")
	r.settle(t, "turn one", func() bool { return !cs.busy })
	first := cs.live.ID
	click(t, tt, "新对话")
	cs.send("two")
	r.settle(t, "turn two", func() bool { return !cs.busy })
	second := cs.live.ID
	r.settle(t, "two chats listed", func() bool { return len(cs.list) == 2 })
	settleFrames(tt, r.chatRig)
	if !tt.HasText("second answer") || tt.HasText("first answer") {
		t.Fatalf("shows the wrong chat: %v", tt.Texts())
	}
	click(t, tt, "one")
	if cs.live.ID != first || !tt.HasText("first answer") || tt.HasText("second answer") {
		t.Fatalf("clicking the list did not open the first chat: %v", tt.Texts())
	}
	click(t, tt, "重命名对话")
	typeText(t, tt, "对话名称", "Notes review")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if saved, _ := cs.store.Load(first); saved.Title != "Notes review" || !tt.HasText("Notes review") {
		t.Errorf("rename: saved %q", saved.Title)
	}
	settleFrames(tt, r.chatRig)
	click(t, tt, "删除对话 Notes review")
	r.settle(t, "one chat listed", func() bool { return len(cs.list) == 1 })
	settleFrames(tt, r.chatRig)
	if cs.live.ID == first || cs.live.ID == second || len(cs.shown.Messages) != 0 {
		t.Errorf("deleting the shown chat should leave an empty new one, got %q with %d messages", cs.live.ID, len(cs.shown.Messages))
	}
	click(t, tt, "two")
	if !tt.HasText("second answer") {
		t.Error("the other chat was lost")
	}
}

// typeText focuses the field and types.
func typeText(t *testing.T, tt *ui.Tester, field, text string) {
	t.Helper()
	if err := tt.Focus(field); err != nil {
		t.Fatal(err)
	}
	tt.Type(text)
	tt.Frame()
}

// A long turn follows its newest row, unless the user scrolled up.
func TestChatDialogFollowsTheNewest(t *testing.T) {
	var events []agentcli.Event
	for i := 1; i <= 40; i++ {
		id := strconv.Itoa(i)
		events = append(events,
			agentcli.Event{Kind: agentcli.KindToolCall, Tool: "Read", ToolID: id, Args: `{"file_path":"f` + id + `.txt"}`},
			agentcli.Event{Kind: agentcli.KindToolResult, Tool: "Read", ToolID: id, Result: "x"})
	}
	r := newFakeRig(t, chatScript{events: events})
	tt := openChatDialog(t, r.chatRig)
	r.cs.send("go")
	r.settle(t, "the turn", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	tt.Frame()
	view := findBounds(t, tt, "对话内容")
	inView := func(label string) bool {
		r := findBounds(t, tt, label)
		return r.Y >= view.Y-1 && r.Y+r.H <= view.Y+view.H+1
	}
	if !inView("Read f40.txt") {
		t.Fatalf("the newest row is out of view: row %v, transcript %v", findBounds(t, tt, "Read f40.txt"), view)
	}
	tt.Wheel(testPoint(view.X+view.W/2, view.Y+view.H/2), 0, -4000, false, 0)
	tt.Frame()
	tt.Frame()
	before := findBounds(t, tt, "Read f1.txt")
	r.cs.syncShown() // more of the turn arrives
	r.cs.rev++
	r.a.publishUI()
	tt.Frame()
	tt.Frame()
	if after := findBounds(t, tt, "Read f1.txt"); after != before {
		t.Errorf("the transcript moved from %v to %v while the user read earlier text", before, after)
	}
}

// A running turn shows its text as it comes and a status line; Stop keeps
// the words and marks the message stopped. A failed turn says so in red.
func TestChatDialogRunningStoppedAndFailed(t *testing.T) {
	r := newFakeRig(t,
		chatScript{events: []agentcli.Event{chatSay("Working on **it**")}, hang: true},
		chatScript{events: []agentcli.Event{{Kind: agentcli.KindError, Err: "model overloaded"}}})
	tt := openChatDialog(t, r.chatRig)
	cs := r.cs
	cs.send("go")
	r.settle(t, "the first words", func() bool { return len(cs.shown.Messages) == 2 && len(cs.shown.Messages[1].Parts) > 0 })
	settleFrames(tt, r.chatRig)
	if !tt.HasText("Working on") || !tt.HasText("● "+lang.T("正在思考…")) {
		t.Errorf("a running turn shows %v", tt.Texts())
	}
	cs.stop()
	r.settle(t, "the stop", func() bool { return !cs.busy })
	settleFrames(tt, r.chatRig)
	if !tt.HasText("已停止") || tt.HasText("● "+lang.T("正在思考…")) || !tt.HasText("Working on") {
		t.Errorf("a stopped turn shows %v", tt.Texts())
	}
	cs.send("again")
	r.settle(t, "the failure", func() bool { return !cs.busy })
	settleFrames(tt, r.chatRig)
	if !tt.HasText("出错了：model overloaded") {
		t.Errorf("a failed turn shows %v", tt.Texts())
	}
}

// English shows no Chinese in the screen.
func TestChatDialogEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	r := newFakeRig(t, chatToolTurn("Done."), chatScript{events: []agentcli.Event{{Kind: agentcli.KindError, Err: "x"}}})
	tt := openChatDialog(t, r.chatRig)
	r.cs.send("hi")
	r.settle(t, "turn", func() bool { return !r.cs.busy })
	r.cs.send("again")
	r.settle(t, "turn", func() bool { return !r.cs.busy })
	settleFrames(tt, r.chatRig)
	click(t, tt, "Read notes.txt")
	for _, s := range tt.Texts() {
		for _, c := range s {
			if unicode.Is(unicode.Han, c) {
				t.Errorf("Chinese in the English screen: %q", s)
				break
			}
		}
	}
}
