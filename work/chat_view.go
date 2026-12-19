package main

import (
	"strings"
	"time"
	"unicode/utf8"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/chat"
	"candle/lang"
)

// chatDialog is the AI chat screen: the chats on the left, the shown one on
// the right. Its parts take (theme, palette, state) alone so another place
// can mount them.
func (a *application) chatDialog(t *ui.Theme, k palette) {
	c := ui.Current()
	cs := &a.chat
	if !cs.open {
		return
	}
	size := c.Size()
	closeChat := func() { cs.close(); a.publishUI() }
	dialogBase(&cs.open, func(backdrop, panel ui.Element) {
		backdrop.Style(mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.45)))
		panel.Style(mygostyle.Width(func() float32 { return min(1080, size.Get().Width-48) }), mygostyle.Height(func() float32 { return min(720, size.Get().Height-48) })).
			Style(mygostyle.Radius(10), mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 40, Color: mygostyle.RGBA(0, 0, 0, 0.35)})).Label(lang.T("AI 助手"))
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
			dialogHeader(t, k, "AI 助手", "关闭 AI 助手", closeChat)
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.BorderWidth(1, 0, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
				chatSidebar(t, k, cs)
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill)).Children(func() { chatConversation(t, k, cs) })
			})
		})
	}, closeChat)
}

// chatConversation is the shown chat: its name and provider, the messages
// (or the empty state) and the composer.
func chatConversation(t *ui.Theme, k palette, cs *chatState) {
	chatTitleBar(t, k, cs)
	chatBody(t, k, cs, true)
}

// chatBody is what the dialog and the side panel share: the messages (or the
// empty state) and the composer. focus puts the cursor in the composer as it
// is made.
func chatBody(t *ui.Theme, k palette, cs *chatState, focus bool) {
	empty := modelValue(cs.a, func() bool { return cs.shown == nil || len(cs.shown.Messages) == 0 })
	ui.Show(empty.Get, func() { chatEmptyState(t, k, cs) })
	ui.Show(func() bool { return !empty.Get() }, func() { chatThreadView(t, k, cs) })
	chatComposer(t, k, cs, focus)
}

// chatListKey is what the list of chats shows: when it or the open chat
// changes, it is made again.
type chatListKey struct {
	rev    int
	active string
}

func (cs *chatState) activeID() string {
	if cs.live == nil {
		return ""
	}
	return cs.live.ID
}

func chatSidebar(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	key := modelValue(a, func() chatListKey { return chatListKey{cs.listRev, cs.activeID()} })
	ui.Column().Style(mygostyle.Width(240), mygostyle.NoShrink(true), mygostyle.Height(mygostyle.Fill), mygostyle.BorderWidth(0, 1, 0, 0), mygostyle.BorderColor(k.line)).Children(func() {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(12)).Children(func() {
			ui.PrimaryButton(lang.T("新对话")).Key("chat-new").Label(lang.T("新对话")).Style(mygostyle.Width(mygostyle.Fill)).OnClick(func() { cs.newChat(); a.publishUI() })
		})
		ui.ScrollView().Key("chat-list").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0)).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, 8, 12, 8), mygostyle.Gap(2)).Children(func() {
				ui.DynamicOn(key.Get, func(chatListKey) {
					if len(cs.list) == 0 {
						ui.Text(lang.T("还没有对话")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(8))
					}
					for _, s := range cs.list {
						chatListRow(t, k, cs, s)
					}
				})
			})
		})
	})
}

func chatListRow(t *ui.Theme, k palette, cs *chatState, s chat.Summary) {
	a := cs.a
	title := s.Title
	if title == "" {
		title = lang.T("新对话")
	}
	row := ui.Row().Key("chat-row-"+s.ID).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center))
	row.Group()
	if s.ID == cs.activeID() {
		row.Style(mygostyle.Background(k.chosen))
	} else {
		row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	}
	row.Children(func() {
		ui.ButtonBase().Key("chat-thread-"+s.ID).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Padding(7, 4, 7, 10), mygostyle.Cursor(mygostyle.CursorPointer)).Label(title).Children(func() {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(2)).Children(func() {
				ui.Text(title).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
				ui.Text(chatProviderOf(s.Provider).label+" · "+agoText(s.Updated, time.Now())).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
			})
		}).OnClick(func() { cs.openThread(s.ID); a.publishUI() })
		del := ui.ButtonBase().Key("chat-del-"+s.ID).Style(mygostyle.Width(26), mygostyle.Height(26), mygostyle.NoShrink(true), mygostyle.Margin(0, 4, 0, 0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.F("删除对话 %s", title)).Tooltip(lang.T("删除对话"))
		del.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		del.Children(func() {
			ui.Icon(trashIcon).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(t.TextMuted))
		}).OnClick(func() { cs.deleteThread(s.ID); a.publishUI() })
	})
}

// chatTitle is what the title bar shows: the name, or the field renaming it.
type chatTitle struct {
	edit  bool
	title string
}

// chatTitleBar is the shown chat's name, which the pencil renames.
func chatTitleBar(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	editing := ui.NewSignal(false)
	title := modelValue(a, func() string {
		if cs.shown == nil {
			return ""
		}
		return cs.shown.Title
	})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(48), mygostyle.NoShrink(true), mygostyle.Padding(0, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(k.line)).Children(func() {
		ui.DynamicOn(func() chatTitle { return chatTitle{editing.Get(), title.Get()} }, func(st chatTitle) {
			if st.edit {
				draft := ui.NewSignal(st.title)
				commit := func() {
					if editing.Peek() {
						editing.Set(false)
						cs.rename(draft.Peek())
						a.publishUI()
					}
				}
				in := ui.TextInput(draft).OnSubmit(commit).Placeholder(lang.T("对话名称"))
				in.Key("chat-title-input").Style(mygostyle.Grow(1), mygostyle.Height(30), mygostyle.FontSize(14), mygostyle.Background(k.field)).Label(lang.T("对话名称")).OnFocus(func(on bool) {
					if !on {
						commit()
					}
				})
				in.Focus()
				in.SetTextSelection(0, utf8.RuneCountInString(st.title))
				return
			}
			shown, ink := st.title, t.Text
			if shown == "" {
				shown, ink = lang.T("新对话"), t.TextMuted
			}
			ui.Text(shown).Style(mygostyle.FontSize(14), mygostyle.FontWeight(600), mygostyle.TextColor(ink), mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.Shrink(1))
			rename := ui.ButtonBase().Key("chat-rename").Style(mygostyle.Width(26), mygostyle.Height(26), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T("重命名对话")).Tooltip(lang.T("重命名对话"))
			rename.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
			rename.Children(func() {
				ui.Icon(editIcon).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(t.TextMuted))
			}).OnClick(func() { editing.Set(true) })
		})
		ui.Box().Style(mygostyle.Grow(1))
		chatProviderPicker(t, k, cs)
		chatModelField(t, k, cs)
	})
}

// chatProviderPicker chooses which CLI answers a chat that has no messages
// yet: the ones found on this machine, and a line naming the ones not.
func chatProviderPicker(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	open := ui.NewSignal(false)
	label := modelValue(a, func() string {
		if cs.live == nil {
			return ""
		}
		return chatProviderOf(cs.live.Provider).label
	})
	canEdit := modelValue(a, cs.canEdit)
	found := modelValue(a, func() string {
		var names []string
		for _, p := range cs.detected() {
			names = append(names, p.name)
		}
		return strings.Join(names, ",")
	})
	b := ui.ButtonBase().Key("chat-provider").Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Gap(6), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Cursor(mygostyle.CursorPointer)).
		Label(lang.T("选择 AI 命令行")).Tooltip(lang.T("选择 AI 命令行")).Disabled(func() bool { return !canEdit.Get() })
	b.Group().Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	b.Children(func() {
		ui.Text(label.Get).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
		ui.Icon(chevronIcon).Style(mygostyle.Width(9), mygostyle.Height(9), mygostyle.TextColor(t.TextMuted), mygostyle.Rotate(90))
	}).OnClick(func() { open.Set(!open.Peek()) })
	ui.Popover(b, open, func(panel ui.Element) {
		ui.Column().Style(mygostyle.Width(230), mygostyle.Padding(4)).Children(func() {
			ui.DynamicOn(found.Get, func(string) {
				var missing []string
				for _, p := range chatProviders {
					if !cs.status[p.name].Installed {
						missing = append(missing, p.label)
						continue
					}
					row := ui.ButtonBase().Key("chat-provider-"+p.name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(30), mygostyle.Padding(0, 10), mygostyle.Radius(4), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(p.label)
					row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
					row.Children(func() {
						ui.Text(p.label).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.Text), mygostyle.Grow(1))
						if cs.live != nil && cs.live.Provider == p.name {
							ui.Icon(checkIcon).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(k.accent))
						}
					}).OnClick(func() { cs.setProvider(p.name); open.Set(false); a.publishUI() })
				}
				if len(missing) > 0 {
					ui.Text(lang.F("未安装：%s", strings.Join(missing, " / "))).Key("chat-provider-missing").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(8, 10, 6, 10), mygostyle.Width(mygostyle.Fill))
				}
			})
		})
	})
}

// chatModelField is the model the CLI is asked for; empty is its own default.
func chatModelField(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	model := ui.NewSignal(cs.model)
	shown := modelValue(a, func() string { return cs.model })
	ui.Watch(shown.Get, func(v, _ string) {
		if v != model.Peek() {
			model.Set(v)
		}
	})
	apply := func() { cs.setModel(model.Peek()); a.publishUI() } // kept in the settings: not at every key
	ui.TextInput(model).Placeholder(lang.T("默认模型")).OnSubmit(apply).OnFocus(func(on bool) {
		if !on {
			apply()
		}
	}).
		Key("chat-model").Style(mygostyle.Width(140), mygostyle.Height(28), mygostyle.FontSize(12.5), mygostyle.Background(k.field)).Label(lang.T("模型"))
}

// chatProviderOf is how the screen names a provider.
func chatProviderOf(name string) chatProvider {
	for _, p := range chatProviders {
		if p.name == name {
			return p
		}
	}
	return chatProvider{name: name, label: name}
}

// agoText says how long ago ms was, as the list shows it.
func agoText(ms int64, now time.Time) string {
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return lang.T("刚刚")
	case d < time.Hour:
		return lang.F("%d 分钟前", int(d/time.Minute))
	case d < 24*time.Hour:
		return lang.F("%d 小时前", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return lang.F("%d 天前", int(d/(24*time.Hour)))
	}
	return time.UnixMilli(ms).Format("2006-01-02")
}
