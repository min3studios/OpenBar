package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"candle/agentcli"
	"candle/chat"
	"candle/lang"
)

// The AI chat screen's state. Everything here belongs to the main thread:
// the chat.Controller's goroutines call OnChange, which hands the thread's id
// over with a.post, and the screen reads the running thread only through
// Controller.Snapshot (see syncShown). Slow work, the provider probes and the
// list of saved chats, runs off the main thread and posts its result back.

// chatWorkspace is the folder the agent starts in, beside the settings: empty,
// Flow's own, never the user's home or a repository.
const chatWorkspace = "chat-workspace"

// chatTurnTimeout bounds one turn of the CLI.
const chatTurnTimeout = 15 * time.Minute

type chatState struct {
	a *application

	// Wiring. The zero values are the real thing; tests replace them before
	// the screen opens.
	dir          string                                     // where chats and the workspace live; the settings' folder when empty
	adapter      func(name string) (agentcli.Adapter, bool) // finds a CLI's adapter
	probe        func(ctx context.Context) map[string]providerStatus
	openTerminal func(argv []string) error                                             // opens the user's own terminal window
	signInArgv   func() []string                                                       // what signs Claude Code in
	listModels   func(ctx context.Context, name, dir string) ([]agentcli.Model, error) // asks a CLI for its models; the adapter's when nil
	async        func(func())                                                          // runs work off the main thread; the app's spawn when nil

	wired bool
	store *chat.Store // nil without a folder to keep chats in
	ctl   *chat.Controller

	open     bool
	list     []chat.Summary
	listSeq  int // the list asked for last, and the one shown
	listShow int

	live    *chat.Thread            // the thread shown; owned by the controller while its turn runs
	loaded  map[string]*chat.Thread // every thread opened or started, so a turn running in one stays reachable
	shown   *chat.Thread            // a copy of live that only the screen reads
	ids     []string                // shown's message ids
	idsRev  int                     // bumps when ids change
	byID    map[string]int          // a message's place in shown
	ver     map[string]int          // by message id, bumps when its content changes
	shapes  map[string]string       // by message id, what its rows are made of: they are made anew when it changes
	rev     int                     // bumps whenever what is shown changes
	listRev int                     // bumps whenever list changes
	tools   map[string]bool         // tool rows the user opened, by tool call id
	busy    bool                    // a turn of the shown thread runs
	stick   bool                    // scroll to the newest content at the next change

	// What the shown thread asks of its CLI: the picker's choice. Opening
	// a thread sets them from it; a new thread starts from the settings'.
	provider, model, effort string
	draft                   string
	fills                   int  // bumps when the draft is set from outside the composer
	asks                    int  // bumps when the composer is asked to take the cursor
	focused                 bool // the cursor is in the composer

	lists     map[string]*chatListState // each CLI's model list
	modelsRev int                       // bumps whenever a list or its state changes

	status   map[string]providerStatus
	probed   bool
	checking bool
	probeGen int

	notice string // the last thing that went wrong, said under the transcript
}

// openChat is Alt+C and the Tools menu's entry: the right-hand panel's AI tab
// where there is one, the full window where there is not.
func (a *application) openChat() {
	defer a.publishUI()
	if a.aiTabAvailable() {
		a.setWatchTab(watchTabAI)
		a.chat.asks++
		return
	}
	a.chat.show()
}

// openChatDialog is the chat in the full window, on the thread the panel shows.
func (a *application) openChatDialog() {
	defer a.publishUI()
	a.chat.show()
}

// wire builds what the screen needs from the real world, once.
func (cs *chatState) wire() {
	if cs.wired {
		return
	}
	cs.wired = true
	if cs.adapter == nil {
		cs.adapter = func(name string) (agentcli.Adapter, bool) {
			for _, p := range chatProviders {
				if p.name == name {
					return agentcli.ByName(name)
				}
			}
			return nil, false
		}
	}
	if cs.probe == nil {
		cs.probe = probeChatProviders
	}
	if cs.openTerminal == nil {
		cs.openTerminal = agentcli.OpenInTerminal
	}
	if cs.signInArgv == nil {
		cs.signInArgv = agentcli.Claude{}.SignInCommand
	}
	if cs.dir == "" && cs.a.file != "" {
		cs.dir = filepath.Dir(cs.a.file)
	}
	if cs.dir != "" {
		cs.store = chat.NewStore(cs.dir)
	}
	cs.ctl = &chat.Controller{
		Adapter: cs.adapter,
		Store:   cs.store,
		OnChange: func(id string) {
			cs.a.post(func() { cs.changed(id) })
		},
		OnSaveError: func(_ string, err error) {
			cs.a.post(func() { cs.notice = lang.F("对话保存失败：%v", err) })
		},
	}
	cs.loaded = map[string]*chat.Thread{}
	cs.ver, cs.shapes, cs.byID, cs.tools = map[string]int{}, map[string]string{}, map[string]int{}, map[string]bool{}
	cs.status = map[string]providerStatus{}
	cs.lists = map[string]*chatListState{}
	cs.provider, cs.model, cs.effort = cs.preferred()
}

// preferred is where a new chat starts: the choice last made in the picker,
// or the first CLI's own defaults when the settings hold none, or one this
// version does not know.
func (cs *chatState) preferred() (provider, model, effort string) {
	p := cs.a.set.Chat
	if !knownProvider(p.Provider) {
		return chatProviders[0].name, "", ""
	}
	if !cs.catalog(p.Provider).takesEffort(p.Provider, p.Model, p.Effort) {
		p.Effort = ""
	}
	return p.Provider, p.Model, p.Effort
}

// remember keeps the choice for new chats, in the settings.
func (cs *chatState) remember() {
	cs.a.set.Chat = chatPrefs{Provider: cs.provider, Model: cs.model, Effort: cs.effort}
	cs.a.save()
}

func (cs *chatState) run(f func()) {
	if cs.async != nil {
		cs.async(f)
		return
	}
	cs.a.spawn(f)
}

// prepare gets the chat ready to be shown, in the panel or the window: the
// saved chats, which CLIs are here and a thread to write in. Nothing is
// redone once it has been.
func (cs *chatState) prepare() {
	cs.wire()
	cs.refreshList()
	if !cs.probed && !cs.checking {
		cs.checkProviders()
	}
	if cs.live == nil {
		cs.newChat()
	}
}

// show opens the window: on the thread shown last, or a new one.
func (cs *chatState) show() {
	cs.prepare()
	cs.open = true
}

func (cs *chatState) close() { cs.open = false }

// shutdown stops the turns still running when the window closes.
func (cs *chatState) shutdown() {
	if cs.ctl != nil {
		cs.ctl.StopAll()
	}
}

// root is where the chat folders go.
func (cs *chatState) root() string {
	if cs.dir != "" {
		return cs.dir
	}
	return os.TempDir()
}

// workspace is the folder the agent works in, made as it is needed.
func (cs *chatState) workspace() string {
	dir := filepath.Join(cs.root(), chatWorkspace)
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// canEdit is whether the shown thread is still free to take a provider or a
// model: nothing was sent in it and no turn runs.
func (cs *chatState) canEdit() bool {
	return cs.live != nil && len(cs.shown.Messages) == 0 && !cs.busy
}

func (cs *chatState) newChat() {
	if cs.live != nil && cs.canEdit() && cs.live.Title == "" {
		cs.stick = true
		return // the empty chat shown is the new one
	}
	provider, model, effort := cs.preferred()
	if !cs.status[provider].Installed {
		if found := cs.detected(); len(found) > 0 {
			provider, model, effort = found[0].name, "", ""
		}
	}
	t := chat.NewThread(provider, model, cs.workspace())
	t.Effort = effort
	cs.use(t)
}

// use shows t.
func (cs *chatState) use(t *chat.Thread) {
	cs.loaded[t.ID] = t
	cs.live, cs.shown = t, nil
	cs.provider, cs.model, cs.effort = t.Provider, t.Model, t.Effort
	cs.notice, cs.stick = "", true
	cs.syncShown()
}

func (cs *chatState) openThread(id string) {
	if cs.live != nil && cs.live.ID == id {
		return
	}
	t := cs.loaded[id]
	if t == nil && cs.store != nil {
		var err error
		if t, err = cs.store.Load(id); err != nil {
			cs.notice = lang.F("无法打开对话：%v", err)
			return
		}
	}
	if t == nil {
		return
	}
	cs.use(t)
}

// deleteThread removes a saved chat; one whose turn runs is stopped first.
func (cs *chatState) deleteThread(id string) {
	if cs.ctl.Running(id) {
		return
	}
	if cs.store != nil {
		if err := cs.store.Delete(id); err != nil {
			cs.notice = lang.F("无法删除对话：%v", err)
			return
		}
	}
	delete(cs.loaded, id)
	cs.list = slices.DeleteFunc(slices.Clone(cs.list), func(s chat.Summary) bool { return s.ID == id })
	cs.listRev++
	if cs.live != nil && cs.live.ID == id {
		cs.live, cs.shown = nil, nil
		cs.newChat()
	}
	cs.refreshList() // overtakes a read that began before the delete
}

// rename gives the shown chat a title, saved with it.
func (cs *chatState) rename(title string) {
	title = strings.Join(strings.Fields(title), " ")
	if r := []rune(title); len(r) > chat.MaxRenameRunes {
		title = string(r[:chat.MaxRenameRunes])
	}
	if title == "" || cs.live == nil || cs.busy {
		return
	}
	cs.live.Title = title
	if len(cs.live.Messages) > 0 && cs.store != nil {
		if err := cs.store.Save(cs.live); err != nil {
			cs.notice = lang.F("对话保存失败：%v", err)
		}
	}
	cs.syncShown()
	cs.refreshList()
}

// choose sets what the shown thread asks of its CLI and keeps it for new
// chats. The CLI may change only while the chat has no messages, and nothing
// changes while a turn runs; a model and an effort that mean nothing to the
// CLI go back to its defaults.
func (cs *chatState) choose(provider, model, effort string) {
	model = strings.TrimSpace(model)
	if cs.live == nil || cs.busy || (provider != cs.provider && !cs.canEdit()) {
		return
	}
	if !knownProvider(provider) {
		return
	}
	if !cs.catalog(provider).takesEffort(provider, model, effort) {
		effort = ""
	}
	if provider == cs.provider && model == cs.model && effort == cs.effort {
		return
	}
	cs.provider, cs.model, cs.effort = provider, model, effort
	cs.live.Provider, cs.live.Model, cs.live.Effort = provider, model, effort
	cs.syncShown()
	cs.remember()
}

// setProvider chooses which CLI answers a chat with no messages yet, on its
// own defaults.
func (cs *chatState) setProvider(name string) { cs.choose(name, "", "") }

// setModel asks for another model from the next message on; "" is the CLI's own.
func (cs *chatState) setModel(model string) { cs.choose(cs.provider, model, cs.effort) }

// setEffort asks for another reasoning effort from the next message on; ""
// is the CLI's own.
func (cs *chatState) setEffort(effort string) { cs.choose(cs.provider, cs.model, effort) }

// send starts a turn of the shown thread with text and reports whether it
// did; the thread, or a CLI that is not ready, may refuse.
func (cs *chatState) send(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || cs.live == nil || cs.busy || cs.gate(cs.live.Provider) != gateReady {
		return false
	}
	cs.notice, cs.stick = "", true
	err := cs.ctl.Send(context.Background(), cs.live, text, nil, chat.SendOptions{
		Dir: cs.workspace(), Model: cs.model, Effort: cs.effort, Timeout: chatTurnTimeout, // read-only, no MCP: the zero values
	})
	cs.draft = ""
	if err != nil {
		cs.notice = lang.F("发送失败：%v", err)
	}
	cs.syncShown()
	cs.refreshList()
	return err == nil
}

// fill puts text in the composer, for the user to finish and send.
func (cs *chatState) fill(text string) {
	cs.draft = text
	cs.fills++
}

// stop ends the turn of the shown thread, keeping what it said.
func (cs *chatState) stop() {
	if cs.live != nil {
		cs.ctl.Stop(cs.live.ID)
	}
}

// changed hears, on the main thread, that a thread did.
func (cs *chatState) changed(id string) {
	if cs.live != nil && cs.live.ID == id {
		cs.syncShown()
	}
	if !cs.ctl.Running(id) {
		cs.refreshList()
	}
}

// syncShown makes what the screen reads match the thread: a copy taken
// through the controller while its turn runs, since the controller's
// goroutine is writing it.
func (cs *chatState) syncShown() {
	if cs.live == nil {
		return
	}
	snap := cs.ctl.Snapshot(cs.live.ID)
	cs.busy = snap != nil
	if snap == nil {
		snap = cs.live.Clone() // no turn runs: the thread is ours alone
	}
	old := cs.shown
	cs.shown = snap
	ids := make([]string, len(snap.Messages))
	clear(cs.byID)
	for i, m := range snap.Messages {
		ids[i], cs.byID[m.ID] = m.ID, i
		// A finished message never changes again; compare the rest.
		if old != nil && i < len(old.Messages) && old.Messages[i].ID == m.ID && !old.Messages[i].Streaming && !m.Streaming {
			continue
		}
		if old == nil || i >= len(old.Messages) || !reflect.DeepEqual(old.Messages[i], m) {
			cs.ver[m.ID]++
			cs.shapes[m.ID] = chatShape(m)
		}
	}
	if !slices.Equal(ids, cs.ids) {
		cs.ids = ids
		cs.idsRev++
	}
	cs.rev++
}

// refreshList reads the saved chats, off the main thread.
func (cs *chatState) refreshList() {
	if cs.store == nil {
		return
	}
	cs.listSeq++
	seq, store := cs.listSeq, cs.store
	cs.run(func() {
		list, _ := store.List() // a damaged file is left out of the list
		cs.a.post(func() {
			if seq > cs.listShow {
				cs.list, cs.listShow = list, seq
				cs.listRev++
			}
		})
	})
}
