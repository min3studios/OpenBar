package main

import (
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill)).Children(func() {
					chatThreadView(t, k, cs)
				})
			})
		})
	}, closeChat)
}
