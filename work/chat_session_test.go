package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"candle/agentcli"
	"candle/chat"
)

func lastAssistantText(th *chat.Thread) string {
	var sb strings.Builder
	for _, m := range th.Messages {
		if m.Role != chat.RoleAssistant {
			continue
		}
		for _, p := range m.Parts {
			if p.Kind == chat.PartText {
				sb.WriteString(p.Text)
			}
		}
	}
	return sb.String()
}

// A turn runs in the empty workspace, read-only and without MCP; what the
// CLI said arrives through the main thread's queue and is saved and listed.
func TestChatSessionTurn(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("Done reading."))
	cs := r.cs
	cs.show()
	r.drain()
	if !cs.open || cs.live == nil || !cs.probed || cs.gate("claude") != gateReady {
		t.Fatalf("open=%v live=%v probed=%v gate=%v", cs.open, cs.live, cs.probed, cs.gate("claude"))
	}
	cs.send("  What is in notes.txt?  ")
	cs.settle(t, r.chatRig)
	th := cs.shown
	if len(th.Messages) != 2 || th.Title != "What is in notes.txt?" {
		t.Fatalf("thread %q with %d messages", th.Title, len(th.Messages))
	}
	asst := th.Messages[1]
	if asst.Streaming || len(asst.Parts) != 2 || asst.Parts[0].Tool == nil || asst.Parts[0].Tool.State != chat.ToolOK || asst.Parts[0].Tool.Result != "RESULT-BODY" {
		t.Fatalf("assistant message %+v", asst)
	}
	if got := lastAssistantText(th); got != "Done reading." {
		t.Errorf("assistant said %q", got)
	}
	reqs := r.ad.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	want := filepath.Join(cs.dir, chatWorkspace)
	if q := reqs[0]; q.Dir != want || q.MCPURL != "" || q.Policy != agentcli.PolicyReadOnly || q.Prompt != "What is in notes.txt?" {
		t.Errorf("request dir=%q mcp=%q policy=%v prompt=%q", q.Dir, q.MCPURL, q.Policy, q.Prompt)
	}
	if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
		t.Errorf("the workspace was not made: %v", err)
	}
	r.settle(t, "the list", func() bool { return len(cs.list) == 1 })
	if cs.list[0].ID != th.ID || cs.list[0].Snippet != "Done reading." {
		t.Errorf("list %+v", cs.list)
	}
	if saved, err := cs.store.Load(th.ID); err != nil || len(saved.Messages) != 2 {
		t.Errorf("saved thread: %v %+v", err, saved)
	}
}

func (cs *chatState) settle(t *testing.T, r *chatRig) {
	t.Helper()
	r.settle(t, "the turn to end", func() bool { return !cs.busy && !cs.ctl.Running(cs.live.ID) })
}

// Stop ends a running turn and keeps what was said; it shows as stopped.
func TestChatSessionStop(t *testing.T) {
	r := newFakeRig(t, chatScript{events: []agentcli.Event{chatSay("Working on")}, hang: true})
	cs := r.cs
	cs.show()
	r.drain()
	cs.send("go")
	if !cs.busy {
		t.Fatal("the turn is not running")
	}
	r.settle(t, "the first words", func() bool { return strings.Contains(lastAssistantText(cs.shown), "Working on") })
	cs.send("again") // one turn at a time
	if len(r.ad.requests()) != 1 {
		t.Fatal("a second turn started in the same thread")
	}
	cs.stop()
	cs.settle(t, r.chatRig)
	if m := cs.shown.Messages[1]; !m.Stopped || m.Err != "" || cs.busy {
		t.Errorf("stopped message %+v", m)
	}
}

// New chat, switching, renaming and deleting keep the saved list right.
func TestChatSessionThreads(t *testing.T) {
	r := newFakeRig(t, chatToolTurn("first answer"), chatToolTurn("second answer"))
	cs := r.cs
	cs.show()
	r.drain()
	cs.newChat()
	empty := cs.live.ID
	cs.newChat()
	if cs.live.ID != empty {
		t.Error("New chat made a second empty chat")
	}
	cs.send("one")
	cs.settle(t, r.chatRig)
	first := cs.live.ID
	cs.newChat()
	if cs.live.ID == first || len(cs.shown.Messages) != 0 {
		t.Fatal("New chat did not start an empty chat")
	}
	cs.send("two")
	cs.settle(t, r.chatRig)
	second := cs.live.ID
	r.settle(t, "two chats listed", func() bool { return len(cs.list) == 2 })
	if cs.list[0].ID != second || cs.list[1].ID != first {
		t.Fatalf("list %+v", cs.list)
	}
	cs.openThread(first)
	if cs.live.ID != first || lastAssistantText(cs.shown) != "first answer" {
		t.Fatalf("opened %q: %q", cs.live.ID, lastAssistantText(cs.shown))
	}
	cs.rename("  Notes   review ")
	if saved, _ := cs.store.Load(first); saved.Title != "Notes review" || cs.shown.Title != "Notes review" {
		t.Errorf("renamed to %q, shown %q", saved.Title, cs.shown.Title)
	}
	cs.deleteThread(first)
	if cs.live.ID == first || len(cs.shown.Messages) != 0 {
		t.Error("deleting the shown chat did not leave a new one")
	}
	r.settle(t, "one chat listed", func() bool { return len(cs.list) == 1 && cs.list[0].ID == second })
	if _, err := cs.store.Load(first); err == nil {
		t.Error("the deleted chat is still saved")
	}
}
