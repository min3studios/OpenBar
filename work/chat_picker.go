package main

import (
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/agentcli"
	"candle/lang"
)

// The picker in the composer's footer: a button that says which CLI, model
// and effort the next message goes to, and the panel it opens. The panel has
// a rail with a tab for each CLI, down its left edge; the models the CLI
// shown lists, as rows with a line on each, grouped by provider and with a
// search box when there are many; and the reasoning efforts the chosen model
// takes along the bottom. Browsing another CLI's tab changes nothing until a
// model is picked there, and an effort chosen first goes with it. Nothing
// here takes a model name typed: only what the CLI lists can be picked.

// chatPickerKey is what the button says: it is made anew when it changes.
type chatPickerKey struct {
	provider, model, effort string
	busy                    bool
	rev                     int // the lists changed
}

// chatSearchFrom is how many models a list has before it gets a search box.
const chatSearchFrom = 12

// chatPicker is the button and its panel.
func chatPicker(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	open := ui.NewSignal(false)
	key := modelValue(a, func() chatPickerKey { return chatPickerKey{cs.provider, cs.model, cs.effort, cs.busy, cs.modelsRev} })
	b := ui.ButtonBase().Key("chat-picker").Style(mygostyle.Height(28), mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.Padding(0, 8), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).
		Label(lang.T("选择模型和推理强度")).Tooltip(lang.T("选择模型和推理强度")).Disabled(func() bool { return key.Get().busy })
	b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	b.Children(func() {
		ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0)).Children(func() {
			ui.DynamicOn(func() string { return key.Get().provider }, func(p string) { chatMark(t, p, 14, false) })
			ui.Text(func() string { c := key.Get(); return cs.choice(c.provider, c.model, c.effort) }).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.Shrink(1))
			ui.Icon(chevronIcon).Style(mygostyle.Width(9), mygostyle.Height(9), mygostyle.NoShrink(true), mygostyle.TextColor(t.TextMuted), mygostyle.Rotate(90))
		})
	}).OnClick(func() {
		if !open.Peek() {
			cs.loadModels(cs.provider)
		}
		open.Set(!open.Peek())
		a.publishUI()
	})
	ui.Popover(b, open, func(panel ui.Element) { chatPickerPanel(t, k, cs, open) }, ui.Placement{Side: ui.SideTop})
}

// chatStateText is the line a CLI's tab says about its account.
func (cs *chatState) stateText(name string) (text string, ink func(*ui.Theme, palette) mygostyle.Color) {
	switch cs.gate(name) {
	case gateChecking:
		return lang.T("正在检查…"), func(t *ui.Theme, _ palette) mygostyle.Color { return t.TextMuted }
	case gateNotInstalled:
		return lang.T("未安装"), func(t *ui.Theme, _ palette) mygostyle.Color { return t.TextMuted }
	case gateSignedOut:
		return lang.T("未登录"), func(_ *ui.Theme, k palette) mygostyle.Color { return k.amber }
	}
	if cs.status[name].AuthKnown {
		return lang.T("已登录"), func(_ *ui.Theme, k palette) mygostyle.Color { return k.up }
	}
	return lang.T("已安装"), func(_ *ui.Theme, k palette) mygostyle.Color { return k.up }
}

// listNote is what the panel says about the list it shows, or nothing when
// it is the CLI's own and current.
func (cs *chatState) listNote(name string) string {
	state, loading, _ := cs.listStatus(name)
	switch {
	case state == catalogLive:
		return ""
	case loading:
		return lang.T("正在加载模型…")
	case state == catalogSaved:
		return lang.T("显示的是已保存的列表")
	}
	return lang.T("显示的是内置的默认列表")
}

// chatTabKey is what the panel's models are made of: the tab, the lists and
// the search.
type chatTabKey struct {
	name  string
	rev   int
	query string
}

// matches is whether the model is what the search asks for.
func chatModelMatches(m agentcli.Model, query string) bool {
	if query == "" {
		return true
	}
	q := strings.ToLower(query)
	for _, s := range []string{m.Name, m.ID, m.Description, chatGroupName(m.Group)} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

func chatPickerPanel(t *ui.Theme, k palette, cs *chatState, open *ui.Signal[bool]) {
	a := cs.a
	browsing := ui.NewSignal(cs.provider)
	query := ui.NewSignal("")
	rev := modelValue(a, func() int { return cs.modelsRev })
	tabKey := ui.NewMemo(func() chatTabKey { return chatTabKey{browsing.Get(), rev.Get(), strings.TrimSpace(query.Get())} })
	listKey := ui.NewMemo(func() chatTabKey { return chatTabKey{browsing.Get(), rev.Get(), ""} })
	pending := ui.NewSignal("") // an effort picked before the model of another CLI
	cur := cs.catalog(cs.provider)
	_, known := cur.find(cs.model)
	moreOpen := ui.NewSignal(cur.legacyHas(cs.model) || cs.model != "" && !known)
	modelOf := func(name string) string { // the model the efforts are those of
		if name == cs.provider {
			return cs.model
		}
		return ""
	}
	count := func(name string) int {
		n := 0
		for _, m := range cs.catalog(name).models {
			if m.ID != "" {
				n++
			}
		}
		return n
	}

	ui.Column().Style(mygostyle.Width(380)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(380), mygostyle.Align(mygostyle.Stretch)).Children(func() {
			// The rail: a tab for each CLI.
			ui.Column().Key("chat-rail").Style(mygostyle.NoShrink(true), mygostyle.Justify(mygostyle.Start), mygostyle.Padding(6), mygostyle.Gap(4), mygostyle.BorderWidth(0, 1, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
				for _, p := range chatProviders {
					state, ink := cs.stateText(p.name)
					locked := p.name != cs.provider && !cs.canEdit()
					tab := ui.ButtonBase().Key("chat-tab-"+p.name).Style(mygostyle.Width(36), mygostyle.Height(36), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(8), mygostyle.Cursor(mygostyle.CursorPointer)).
						Label(p.label).Tooltip(p.label + " · " + state).Disabled(func() bool { return locked })
					tab.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
					tab.Style(mygostyle.When(func() bool { return browsing.Get() == p.name }, mygostyle.Background(k.chosen)))
					tab.Children(func() {
						chatMark(t, p.name, 20, locked || cs.gate(p.name) == gateNotInstalled)
						ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(4), mygostyle.Top(4), mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.Background(ink(t, k)))
					}).OnClick(func() {
						browsing.Set(p.name)
						pending.Set("")
						query.Set("")
						cs.loadModels(p.name)
						a.publishUI()
					})
				}
			})
			ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MinHeight(0)).Children(func() {
				ui.DynamicOn(listKey.Get, func(tk chatTabKey) {
					name := tk.name
					state, ink := cs.stateText(name)
					ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 14, 4, 14), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
						chatMark(t, name, 16, false)
						ui.Text(chatProviderOf(name).label).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.Text), mygostyle.Grow(1), mygostyle.SingleLine(true))
						ui.Text(state).Key("chat-state").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(ink(t, k)), mygostyle.SingleLine(true))
					})
					if note := cs.listNote(name); note != "" {
						ui.Text(note).Key("chat-list-note").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(0, 14, 4, 14), mygostyle.Width(mygostyle.Fill))
					}
					if count(name) > chatSearchFrom {
						in := ui.TextInput(query).Placeholder(lang.T("搜索模型"))
						in.Key("chat-model-search").Style(mygostyle.Height(30), mygostyle.FontSize(12.5), mygostyle.Background(k.field), mygostyle.Margin(2, 10, 6, 10)).Label(lang.T("搜索模型"))
					}
				})
				ui.ScrollView().Key("chat-models").Style(mygostyle.Grow(1), mygostyle.MinHeight(0)).Children(func() {
					ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(2, 6, 6, 6), mygostyle.Gap(2)).Children(func() {
						ui.DynamicOn(tabKey.Get, func(tk chatTabKey) {
							chatModelRows(t, k, cs, tk, open, pending, moreOpen)
						})
					})
				})
			})
		})
		// The reasoning efforts the model takes.
		ui.DynamicOn(listKey.Get, func(tk chatTabKey) {
			name := tk.name
			efforts := cs.catalog(name).effortsOf(name, modelOf(name))
			if len(efforts) == 0 {
				return
			}
			ui.Row().Key("chat-efforts").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 12), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
				ui.Text(lang.T("推理强度")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.NoShrink(true))
				ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(2), mygostyle.Justify(mygostyle.End), mygostyle.Wrap(true)).Children(func() {
					current := func() string {
						if name == cs.provider {
							return cs.effort
						}
						return pending.Get()
					}
					chip := func(id, label string) {
						b := ui.ButtonBase().Key("chat-effort-"+cmpDefault(id)).Style(mygostyle.Height(24), mygostyle.Padding(0, 6), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label).Disabled(func() bool { return cs.gate(name) == gateNotInstalled })
						b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
						on := modelValue(a, func() bool { return current() == id })
						b.Style(mygostyle.When(on.Get, mygostyle.Background(k.chosen)))
						b.Children(func() {
							ui.Text(label).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(func() mygostyle.Color {
								if on.Get() {
									return t.Text
								}
								return t.TextMuted
							}), mygostyle.FontWeight(func() mygostyle.Weight {
								if on.Get() {
									return 600
								}
								return 400
							}), mygostyle.SingleLine(true))
						}).OnClick(func() {
							if name == cs.provider {
								cs.setEffort(id)
							} else {
								pending.Set(id)
							}
							a.publishUI()
						})
					}
					chip("", lang.T("默认"))
					for _, e := range efforts {
						chip(e, chatEffortLabel(e))
					}
				})
			})
		})
	})
}

// chatModelRows are the rows of one CLI's models: the CLI's own default,
// the models, grouped by provider where the CLI has several, and the older
// ones under "More models" or, when a search is on, among the matches.
func chatModelRows(t *ui.Theme, k palette, cs *chatState, tk chatTabKey, open *ui.Signal[bool], pending *ui.Signal[string], moreOpen *ui.Signal[bool]) {
	a, name := cs.a, tk.name
	c := cs.catalog(name)
	usable := cs.gate(name) != gateNotInstalled
	pick := func(model string) {
		effort := pending.Peek()
		if name == cs.provider && effort == "" {
			effort = cs.effort // the effort in use stays with a model of the same CLI
		}
		cs.choose(name, model, effort)
		open.Set(false)
		a.publishUI()
	}
	row := func(id, model, title, note string) {
		selected := name == cs.provider && cs.model == model
		r := ui.ButtonBase().Key(id).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(7, 10), mygostyle.Radius(8), mygostyle.Cursor(mygostyle.CursorPointer)).Label(title).Disabled(func() bool { return !usable })
		r.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		r.Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(1)).Children(func() {
					ui.Text(title).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
					if note != "" {
						ui.Text(note).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
					}
				})
				if selected {
					ui.Icon(checkIcon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.NoShrink(true), mygostyle.TextColor(k.accent))
				}
			})
		}).OnClick(func() { pick(model) })
	}
	modelRow := func(m agentcli.Model) {
		note := lang.T(m.Description)
		if note == "" {
			note = m.ID
		}
		row("chat-model-"+m.ID, m.ID, m.Name, note)
	}
	searching := tk.query != ""
	if !searching {
		note := lang.T("由命令行自己选择")
		if d, ok := c.find(""); ok && d.Description != "" {
			note = lang.T(d.Description) // Claude Code says which model that is
		}
		row("chat-model-default", "", lang.T("默认模型"), note)
		if _, ok := c.find(cs.model); name == cs.provider && cs.model != "" && !ok {
			row("chat-model-saved", cs.model, cs.model, lang.T("不在当前列表中")) // saved by an earlier run
		}
	}
	var current, older []agentcli.Model
	grouped := false
	for _, m := range c.models {
		if m.ID == "" || !chatModelMatches(m, tk.query) {
			continue
		}
		grouped = grouped || m.Group != ""
		if m.Legacy && !searching && !grouped {
			older = append(older, m)
		} else {
			current = append(current, m)
		}
	}
	if grouped {
		var last string
		for _, m := range current {
			if m.Group != last {
				last = m.Group
				ui.Text(chatGroupName(m.Group)).Key("chat-group-"+m.Group).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(8, 10, 2, 10))
			}
			modelRow(m)
		}
	} else {
		for _, m := range current {
			modelRow(m)
		}
	}
	if searching && len(current) == 0 {
		ui.Text(lang.T("没有匹配的模型")).Key("chat-no-match").Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(10))
	}
	if len(older) > 0 {
		heading := lang.F("更多模型 (%d)", len(older))
		toggle := ui.ButtonBase().Key("chat-more").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(6, 8), mygostyle.Radius(6), mygostyle.Margin(2, 0, 0, 0), mygostyle.Cursor(mygostyle.CursorPointer)).Label(heading)
		toggle.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		toggle.Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Icon(chevronIcon).Style(mygostyle.Width(9), mygostyle.Height(9), mygostyle.TextColor(t.TextMuted), mygostyle.Rotate(func() float32 {
					if moreOpen.Get() {
						return 90
					}
					return 0
				}))
				ui.Text(heading).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(t.TextMuted))
			})
		}).OnClick(func() { moreOpen.Set(!moreOpen.Peek()) })
		ui.Show(moreOpen.Get, func() {
			for _, m := range older {
				modelRow(m)
			}
		})
	}
}

// cmpDefault names the CLI's own effort in a key.
func cmpDefault(id string) string {
	if id == "" {
		return "default"
	}
	return id
}
