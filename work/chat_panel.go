package main

import (
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// The AI chat as a tab of the right-hand panel, beside the watchlist. It is
// the dialog's own conversation, thread, composer and all: both show
// chatState, so a turn started in one streams in the other, and only one of
// them is ever made at a time.

const (
	watchTabList  = ""   // settings.WatchTab: the watchlist
	watchTabAI    = "ai" // the AI chat
	chatPanelMinW = 360  // the column's narrowest while it shows the chat
)

// aiTabAvailable is whether the panel has the AI tab: the watchlist is a
// column on the right and not folded away. In the band under the charts,
// hidden or folded, the chat is the full window.
func (a *application) aiTabAvailable() bool {
	return a.set.Chart.Watchlist == "" && !a.set.Chart.WatchFolded
}

// aiTab is whether the panel shows the chat.
func (a *application) aiTab() bool { return a.set.WatchTab == watchTabAI && a.aiTabAvailable() }

// setWatchTab chooses what the right-hand panel shows, and keeps it.
func (a *application) setWatchTab(tab string) {
	if tab == watchTabAI {
		a.chat.prepare()
	}
	if a.set.WatchTab != tab {
		a.set.WatchTab = tab
		a.save()
	}
}

// watchLowestW is how narrow the column drags.
func (a *application) watchLowestW() float32 {
	if a.aiTab() {
		return chatPanelMinW
	}
	return watchMinW
}

// watchTabs is the switch at the top of the column: the watchlist or the chat.
func (a *application) watchTabs(t *ui.Theme, k palette) {
	chosen := modelValue(a, func() int {
		if a.aiTab() {
			return 1
		}
		return 0
	})
	pick := ui.NewSignal(chosen.Peek())
	ui.Watch(chosen.Get, func(v, _ int) {
		if pick.Peek() != v {
			pick.Set(v)
		}
	})
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Padding(0, 8, 4, 8)).Children(func() {
		ui.Segmented(pick, lang.T("自选列表"), lang.T("AI 助手")).FillEqually().Key("watch-tabs").Label(lang.T("右侧面板")).OnChange(func() {
			if pick.Peek() == 1 {
				a.setWatchTab(watchTabAI)
				a.chat.asks++
			} else {
				a.setWatchTab(watchTabList)
			}
			a.publishUI()
		})
	})
}

// chatPanel is the conversation in the column, under a bar of its own.
func (a *application) chatPanel(t *ui.Theme, k palette) {
	cs := &a.chat
	a.post(cs.prepare) // a panel kept from the last run is ready as it shows
	dialog := modelValue(a, func() bool { return cs.open })
	ui.Column().Key("chat-panel").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0)).Children(func() {
		chatPanelBar(t, k, cs)
		ui.DynamicOn(dialog.Get, func(open bool) {
			if open { // the window has the conversation
				ui.Text(lang.T("对话已在完整窗口中打开。")).Key("chat-panel-away").Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(16))
				return
			}
			chatBody(t, k, cs, false)
		})
	})
}

// chatPanelBar is the shown chat's name, a menu of the others, and the
// buttons that open it in the window and go back to the watchlist.
func chatPanelBar(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	button := func(key, label string, icon *ui.SVG, do func()) {
		b := ui.ButtonBase().Key(key).Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label).Tooltip(label)
		b.Group().Style(mygostyle.Hover(mygostyle.Background(k.hover)))
		b.Children(func() {
			ui.Icon(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(t.TextMuted), mygostyle.GroupHover(mygostyle.TextColor(t.Text)))
		}).OnClick(do)
	}
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(36), mygostyle.NoShrink(true), mygostyle.Padding(0, 8), mygostyle.Gap(2), mygostyle.Align(mygostyle.Center), mygostyle.BorderWidth(0, 0, 1, 0), mygostyle.BorderColor(k.line)).Children(func() {
		chatThreadMenu(t, k, cs)
		button("chat-expand", lang.T("在完整窗口中打开"), maximizeIcon, a.openChatDialog)
		button("chat-panel-close", lang.T("返回自选列表"), closeIcon, func() { a.setWatchTab(watchTabList); a.publishUI() })
	})
}

// chatThreadMenu names the shown chat and opens the list of the saved ones,
// with the way to start another.
func chatThreadMenu(t *ui.Theme, k palette, cs *chatState) {
	a := cs.a
	open := ui.NewSignal(false)
	title := modelValue(a, func() string {
		if cs.shown == nil || cs.shown.Title == "" {
			return lang.T("新对话")
		}
		return cs.shown.Title
	})
	b := ui.ButtonBase().Key("chat-threads").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Radius(6), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).
		Label(lang.T("切换对话")).Tooltip(lang.T("切换对话"))
	b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	b.Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(title.Get).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.Shrink(1))
			ui.Icon(chevronIcon).Style(mygostyle.Width(9), mygostyle.Height(9), mygostyle.NoShrink(true), mygostyle.TextColor(t.TextMuted), mygostyle.Rotate(90))
		})
	}).OnClick(func() { open.Set(!open.Peek()) })
	key := modelValue(a, func() chatListKey { return chatListKey{cs.listRev, cs.activeID()} })
	ui.Popover(b, open, func(panel ui.Element) {
		ui.Column().Style(mygostyle.Width(280), mygostyle.Padding(4), mygostyle.Gap(1)).Children(func() {
			item := func(id, label, sub string, active bool, do func()) {
				row := ui.ButtonBase().Key(id).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(6, 10), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label)
				if active {
					row.Style(mygostyle.Background(k.chosen))
				} else {
					row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
				}
				row.Children(func() {
					ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(1)).Children(func() {
						ui.Text(label).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.Text), mygostyle.SingleLine(true))
						if sub != "" {
							ui.Text(sub).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
						}
					})
				}).OnClick(func() { do(); open.Set(false); a.publishUI() })
			}
			item("chat-menu-new", lang.T("新对话"), "", false, cs.newChat)
			ui.DynamicOn(key.Get, func(chatListKey) {
				for _, s := range cs.list[:min(len(cs.list), chatMenuRows)] {
					name := s.Title
					if name == "" {
						name = lang.T("新对话")
					}
					item("chat-menu-"+s.ID, name, chatProviderOf(s.Provider).label+" · "+agoText(s.Updated, time.Now()), s.ID == cs.activeID(), func() { cs.openThread(s.ID) })
				}
			})
		})
	})
}

// chatMenuRows is how many saved chats the menu lists; the window has them all.
const chatMenuRows = 12
