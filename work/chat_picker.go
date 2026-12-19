package main

import (
	"slices"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/agentcli"
	"candle/lang"
)

// The picker in the composer's footer: a button that says which CLI, model
// and effort the next message goes to, and the panel it opens. The panel has
// a rail with a tab for each CLI, down its left edge; the models of the CLI
// shown, as rows with a line on each; and the reasoning efforts along the
// bottom, for the CLIs that take one. Browsing another CLI's tab changes
// nothing until a model is picked there, and an effort chosen first goes
// with it.

// chatPickerKey is what the button says: it is made anew when it changes.
type chatPickerKey struct {
	provider, model, effort string
	busy                    bool
	rev                     int // the lists changed
}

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

// chatTabKey is what the panel's models are made of: the tab and the lists.
type chatTabKey struct {
	name string
	rev  int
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

func chatPickerPanel(t *ui.Theme, k palette, cs *chatState, open *ui.Signal[bool]) {
	a := cs.a
	browsing := ui.NewSignal(cs.provider)
	tabKey := modelValue(a, func() chatTabKey { return chatTabKey{browsing.Peek(), cs.modelsRev} }) // clicks publish
	pending := ui.NewSignal("")                                                                     // an effort picked before the model of another CLI
	takes := ui.NewMemo(func() bool {
		name := tabKey.Get().name
		model := ""
		if name == cs.provider {
			model = cs.model
		}
		return len(cs.catalog(name).effortsOf(name, model)) > 0
	})
	listed := func(m agentcli.Model) bool { return !m.Legacy }
	cur := cs.catalog(cs.provider)
	_, known := cur.find(cs.model)
	moreOpen := ui.NewSignal(cur.legacyHas(cs.model) || cs.model != "" && !known)

	ui.Column().Style(mygostyle.Width(352)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(380), mygostyle.Align(mygostyle.Stretch)).Children(func() {
			// The rail: a tab for each CLI.
			ui.Column().Key("chat-rail").Style(mygostyle.NoShrink(true), mygostyle.Justify(mygostyle.Start), mygostyle.Padding(6), mygostyle.Gap(4), mygostyle.BorderWidth(0, 1, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
				for _, p := range chatProviders {
					state, ink := cs.stateText(p.name)
					locked := p.name != cs.provider && !cs.canEdit()
					tab := ui.ButtonBase().Key("chat-tab-"+p.name).Style(mygostyle.Width(34), mygostyle.Height(34), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(8), mygostyle.Cursor(mygostyle.CursorPointer)).
						Label(p.label).Tooltip(p.label + " · " + state).Disabled(func() bool { return locked })
					tab.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
					tab.Style(mygostyle.When(func() bool { return browsing.Get() == p.name }, mygostyle.Background(k.chosen)))
					tab.Children(func() {
						ui.Text(p.mark).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(700), mygostyle.TextColor(func() mygostyle.Color {
							if locked {
								return t.TextMuted
							}
							return t.Text
						}))
						ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(5), mygostyle.Top(5), mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.Background(ink(t, k)))
					}).OnClick(func() { browsing.Set(p.name); pending.Set(""); cs.loadModels(p.name); a.publishUI() })
				}
			})
			ui.ScrollView().Key("chat-models").Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
					ui.DynamicOn(tabKey.Get, func(tk chatTabKey) {
						name := tk.name
						c := cs.catalog(name)
						state, ink := cs.stateText(name)
						ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 8, 6, 8), mygostyle.Align(mygostyle.Center)).Children(func() {
							ui.Text(chatProviderOf(name).label).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.SingleLine(true))
							ui.Text(state).Key("chat-state").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(ink(t, k)), mygostyle.SingleLine(true))
						})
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
										ui.Text(note).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
									})
									if selected {
										ui.Icon(checkIcon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.NoShrink(true), mygostyle.TextColor(k.accent))
									}
								})
							}).OnClick(func() { pick(model) })
						}
						row("chat-model-default", "", lang.T("默认模型"), lang.T("由命令行自己选择"))
						for _, m := range c.models {
							if m.ID != "" && listed(m) {
								row("chat-model-"+m.ID, m.ID, m.Name, lang.T(m.Description))
							}
						}
						// More models: the rest of the catalog, and any name typed.
						more := slices.DeleteFunc(slices.Clone(c.models), func(m agentcli.Model) bool { return m.ID == "" || listed(m) })
						heading := lang.T("自定义模型")
						if len(more) > 0 {
							heading = lang.F("更多模型 (%d)", len(more))
						}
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
							for _, m := range more {
								row("chat-model-"+m.ID, m.ID, m.Name, lang.T(m.Description))
							}
							var shown string // a model typed before stays in the field
							if name == cs.provider && !known {
								shown = cs.model
							}
							typed := ui.NewSignal(shown)
							in := ui.TextInput(typed).Placeholder(lang.T("输入模型名称，按 Enter 确认")).OnSubmit(func() { pick(typed.Peek()) })
							in.Key("chat-model-name").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(30), mygostyle.FontSize(12.5), mygostyle.Background(k.field), mygostyle.Margin(2, 4, 2, 4)).Label(lang.T("模型名称")).Disabled(func() bool { return !usable })
						})
					})
				})
			})
		})
		// The reasoning efforts, for a CLI that takes one.
		ui.Show(takes.Get, func() {
			ui.Row().Key("chat-efforts").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 12), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
				ui.Text(lang.T("推理强度")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.NoShrink(true))
				ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(2), mygostyle.Justify(mygostyle.End), mygostyle.Wrap(true)).Children(func() {
					ui.DynamicOn(tabKey.Get, func(tk chatTabKey) {
						name := tk.name
						c := cs.catalog(name)
						model := func() string {
							if name == cs.provider {
								return cs.model
							}
							return ""
						}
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
						for _, e := range c.effortsOf(name, model()) {
							chip(e, chatEffortLabel(e))
						}
					})
				})
			})
		})
	})
}

// cmpDefault names the CLI's own effort in a key.
func cmpDefault(id string) string {
	if id == "" {
		return "default"
	}
	return id
}
