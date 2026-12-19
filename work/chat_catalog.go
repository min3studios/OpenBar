package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"candle/agentcli"
)

// The models each CLI lists. They come from the CLIs (agentcli.ModelLister),
// asked off the main thread and never with a prompt. A list that was got is
// kept in memory and on disk with the version of the CLI it came from, so the
// picker has something to show before the CLI has answered, and when it
// cannot; with nothing at all it shows the built-in defaults.

// chatModelsFile is where the lists are kept, beside the chats.
const chatModelsFile = "chat-models.json"

// chatModelsTTL is how long a list got this run is trusted before the picker
// asks again as it opens.
const chatModelsTTL = 5 * time.Minute

// chatModelsTimeout bounds one request for a list.
const chatModelsTimeout = 20 * time.Second

// chatList is one CLI's list as it is saved.
type chatList struct {
	Version string // the CLI's version it came from
	At      time.Time
	Models  []agentcli.Model
}

// chatListState is what the screen holds of one CLI's list.
type chatListState struct {
	list    chatList
	state   catalogState
	loading bool      // a request is out
	failed  bool      // the last request failed: what is shown is an older list
	gotAt   time.Time // when the CLI last answered, this run
}

// catalog is what the named CLI is offered now.
func (cs *chatState) catalog(provider string) chatCatalog {
	if l := cs.lists[provider]; l != nil && l.state != catalogDefaults {
		return chatCatalog{models: l.list.Models, state: l.state}
	}
	return chatCatalog{models: defaultCatalogs[provider]}
}

// listStatus is what the picker says about the list shown.
func (cs *chatState) listStatus(provider string) (state catalogState, loading, failed bool) {
	l := cs.lists[provider]
	if l == nil {
		return catalogDefaults, false, false
	}
	return l.state, l.loading, l.failed
}

// fetchChatModels asks the CLI for its models through its adapter.
func fetchChatModels(adapter func(string) (agentcli.Adapter, bool)) func(ctx context.Context, name, dir string) ([]agentcli.Model, error) {
	return func(ctx context.Context, name, dir string) ([]agentcli.Model, error) {
		a, ok := adapter(name)
		if !ok {
			return nil, agentcli.ErrNotInstalled
		}
		l, ok := a.(agentcli.ModelLister)
		if !ok {
			return nil, agentcli.ErrUnsupported
		}
		return l.ListModels(ctx, dir)
	}
}

// loadModels brings the named CLI's list up to date in the background: the
// saved one at once when nothing is held, then the CLI's answer when it is
// ready to be asked. A list got lately, of the CLI's version now, is left.
func (cs *chatState) loadModels(name string) {
	cs.wire()
	if !knownProvider(name) {
		return
	}
	l := cs.lists[name]
	if l == nil {
		l = &chatListState{}
		cs.lists[name] = l
	}
	version := cs.status[name].Version
	ask := cs.gate(name) == gateReady
	if l.state == catalogLive && !l.failed && time.Since(l.gotAt) < chatModelsTTL && (version == "" || version == l.list.Version) {
		return
	}
	needSaved := l.state == catalogDefaults
	if l.loading || (!ask && !needSaved) {
		return
	}
	l.loading = true
	dir, fetch := cs.dir, cs.listModels
	if fetch == nil {
		fetch = fetchChatModels(cs.adapter)
	}
	work := ""
	if ask {
		work = cs.workspace()
	}
	cs.run(func() {
		if needSaved {
			if saved, ok := readSavedList(dir, name); ok {
				cs.a.post(func() { cs.applyList(name, saved, catalogSaved) })
			}
		}
		if !ask {
			cs.a.post(func() { cs.listDone(name, false) })
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), chatModelsTimeout)
		defer cancel()
		models, err := fetch(ctx, name, work)
		if err != nil || len(models) == 0 {
			cs.a.post(func() { cs.listDone(name, true) })
			return
		}
		got := chatList{Version: version, At: time.Now(), Models: models}
		_ = writeSavedList(dir, name, got) // a list that cannot be kept is still shown
		cs.a.post(func() { cs.applyList(name, got, catalogLive) })
	})
}

// listDone ends a request that brought no list.
func (cs *chatState) listDone(name string, failed bool) {
	l := cs.lists[name]
	l.loading, l.failed = false, failed
	cs.modelsRev++
}

// applyList shows a list, saved or live. A live one ends the request, and may
// drop a model the CLI no longer offers (see fitChoice).
func (cs *chatState) applyList(name string, got chatList, state catalogState) {
	l := cs.lists[name]
	if state == catalogSaved && l.state == catalogLive {
		return
	}
	l.list, l.state = got, state
	if state == catalogLive {
		l.loading, l.failed, l.gotAt = false, false, time.Now()
		cs.fitChoice(name)
	}
	cs.modelsRev++
}

// fitChoice makes the choice of a chat that has no messages fit the CLI's list
// once it is known: a model it does not offer goes back to the CLI's own, and
// an effort that model does not take to the default. A chat with messages
// keeps what it has; the picker shows the model as it is saved.
func (cs *chatState) fitChoice(name string) {
	if cs.live == nil || cs.provider != name || !cs.canEdit() {
		return
	}
	c := cs.catalog(name)
	model, effort := cs.model, cs.effort
	if _, ok := c.find(model); !ok && model != "" {
		model = ""
	}
	if !c.takesEffort(name, model, effort) {
		effort = ""
	}
	cs.choose(name, model, effort)
}

// readSavedList reads one CLI's list from the file, if it holds one.
func readSavedList(dir, name string) (chatList, bool) {
	all := readSavedLists(dir)
	l, ok := all[name]
	return l, ok && len(l.Models) > 0
}

func readSavedLists(dir string) map[string]chatList {
	all := map[string]chatList{}
	if b, err := os.ReadFile(filepath.Join(dir, chatModelsFile)); err == nil {
		_ = json.Unmarshal(b, &all) // a damaged file is no list
	}
	return all
}

var savedListsMu sync.Mutex // the requests of the CLIs write one file

// writeSavedList keeps one CLI's list in the file beside the others.
func writeSavedList(dir, name string, l chatList) error {
	if dir == "" {
		return errors.New("no folder")
	}
	savedListsMu.Lock()
	defer savedListsMu.Unlock()
	all := readSavedLists(dir)
	all[name] = l
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, chatModelsFile)
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
