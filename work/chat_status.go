package main

import (
	"context"
	"time"

	"candle/agentcli"
)

// Which CLIs the chat screen can drive, and whether each is ready: found on
// this machine and, for Claude Code, signed in. The probes run processes, so
// they run off the main thread.

// chatProvider is a CLI Flow can drive, as the screen names it. The names are
// the tools' own, said as the user knows them.
type chatProvider struct {
	name, label string
	install     string // the command that installs it
	mark        string // its two letters on the picker's rail
}

var chatProviders = []chatProvider{
	{"claude", "Claude Code", "npm install -g @anthropic-ai/claude-code", "CC"},
	{"codex", "Codex", "npm install -g @openai/codex", "CX"},
	{"opencode", "OpenCode", "npm install -g opencode-ai", "OC"},
}

// providerStatus is what a probe found of one CLI.
type providerStatus struct {
	Installed bool
	AuthKnown bool // SignedIn says something: only Claude Code can be asked
	SignedIn  bool
	Version   string
}

// probeChatProviders asks the CLIs on this machine which are installed and,
// for Claude Code, whether it is signed in. It runs processes: never on the
// main thread.
func probeChatProviders(ctx context.Context) map[string]providerStatus {
	out := map[string]providerStatus{}
	for _, info := range agentcli.DetectWithAuth(ctx) {
		st := providerStatus{Installed: true, Version: info.Version}
		if info.Auth != nil {
			st.AuthKnown, st.SignedIn = true, info.Auth.SignedIn
		}
		out[info.Name] = st
	}
	return out
}

// chatGate is why the composer is or is not open for a provider.
type chatGate int

const (
	gateChecking     chatGate = iota // no probe has answered yet
	gateNotInstalled                 // the CLI is not on this machine
	gateSignedOut                    // installed, and signed out
	gateReady
)

// gate is whether the provider can take a message.
func (cs *chatState) gate(name string) chatGate {
	if !cs.probed {
		return gateChecking
	}
	st := cs.status[name]
	switch {
	case !st.Installed:
		return gateNotInstalled
	case st.AuthKnown && !st.SignedIn:
		return gateSignedOut
	}
	return gateReady
}

// detected are the providers found on this machine, in display order.
func (cs *chatState) detected() []chatProvider {
	var out []chatProvider
	for _, p := range chatProviders {
		if cs.status[p.name].Installed {
			out = append(out, p)
		}
	}
	return out
}

// checkProviders probes the CLIs again, off the main thread. An answer that
// a later check overtook is dropped.
func (cs *chatState) checkProviders() {
	cs.wire()
	cs.probeGen++
	gen, probe := cs.probeGen, cs.probe
	cs.checking = true
	cs.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st := probe(ctx)
		cs.a.post(func() {
			if gen != cs.probeGen {
				return
			}
			cs.status, cs.probed, cs.checking = st, true, false
			defer cs.loadModels(cs.provider)                // after the provider is settled below
			if !st[cs.provider].Installed && cs.canEdit() { // not remembered: only the user's pick is
				if found := cs.detected(); len(found) > 0 {
					cs.provider, cs.model, cs.effort = found[0].name, "", ""
					cs.live.Provider, cs.live.Model, cs.live.Effort = cs.provider, "", ""
					cs.syncShown()
				}
			}
		})
	})
}

// signIn opens Claude Code's own sign-in in the user's terminal. Flow sees
// nothing of it: the user checks again when it is done.
func (cs *chatState) signIn() {
	cs.wire()
	if err := cs.openTerminal(cs.signInArgv()); err != nil {
		cs.notice = err.Error()
		return
	}
	cs.notice = ""
}
