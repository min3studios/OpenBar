package main

// The market map: Binance's most traded coins, each as large as its turnover
// and colored by today's move; or the same coins as a table to sort. Its
// filter narrows both.

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// mktRow is one coin of the map as the day stands: Change is a percent,
// Amount its turnover in USDT.
type mktRow struct {
	ID, Code, Name string
	Last, Change   float64
	Amount         float64
}

// mktPrefs are the map's choices as last made, kept in the settings. ""
// is each one's first choice.
type mktPrefs struct {
	List    bool   `json:",omitempty"` // the table rather than the map
	Move    string `json:",omitempty"` // mktFilters' keys
	SortCol string `json:",omitempty"` // a mktCols key, "" the turnover
	SortAsc bool   `json:",omitempty"`
}

type mktState struct {
	Open    bool
	Rows    []mktRow
	Loading bool
	Err     string
	At      time.Time // when Rows came
	gen     int
	stop    func()
	timer   *time.Timer
	// at is the pointer on the map, tiles where its coins were last
	// drawn, for the click.
	at    ui.Point
	over  bool
	tiles []mktTile
	shown []mktRow
	snap  *mktSnap                                    // the board as it last came, once read
	fetch func(ctx context.Context) ([]mktRow, error) // nil for the real feed; the tests'
}

// mktSnap is the board as it last came. It is kept on disk too, so that the
// map shows at once, and while Binance does not answer.
type mktSnap struct {
	At   time.Time
	Rows []mktRow
}

// mktEvery is how often the board is asked for again.
const mktEvery = time.Minute

// mktCoins is how many of the most traded coins the map shows.
const mktCoins = 150

type mktChoice struct {
	key, label string
	keeps      func(mktRow) bool
}

// mktFilters are the filters' groups: what each narrows to, by its key in
// mktPrefs.
var mktFilters = []struct {
	name string
	pick func(*mktPrefs) *string
	opts []mktChoice
}{
	{"涨跌", func(p *mktPrefs) *string { return &p.Move }, []mktChoice{
		{"", "不限", nil},
		{"up", "上涨", func(s mktRow) bool { return s.Change > 0 }},
		{"down", "下跌", func(s mktRow) bool { return s.Change < 0 }},
		{"up3", "涨超 3%", func(s mktRow) bool { return s.Change >= 3 }},
		{"down3", "跌超 3%", func(s mktRow) bool { return s.Change <= -3 }},
	}},
}

type mktCol struct {
	key, label string // key "" the turnover, the first sort
	w          float32
	val        func(mktRow) float64
	text       func(mktRow) string
}

// mktCols are the table's columns after the name.
var mktCols = []mktCol{
	{"last", "最新价", 84, func(s mktRow) float64 { return s.Last }, func(s mktRow) string { return formatPrice(s.Last, -1) }},
	{"change", "涨跌", 76, func(s mktRow) float64 { return s.Change }, func(s mktRow) string { return signedPct(s.Change) }},
	{"", "成交额", 92, func(s mktRow) float64 { return s.Amount }, func(s mktRow) string { return formatMoney(s.Amount) }},
}

func signedPct(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64) + "%"
	if v > 0 {
		s = "+" + s
	}
	return s
}

// formatMoney is a turnover: 1.25万亿 or 1.25T.
func formatMoney(v float64) string {
	if lang.English() {
		for _, u := range []struct {
			n float64
			s string
		}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}} {
			if v >= u.n {
				return strconv.FormatFloat(v/u.n, 'f', 2, 64) + u.s
			}
		}
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	for _, u := range []struct {
		n float64
		s string
	}{{1e12, "万亿"}, {1e8, "亿"}, {1e4, "万"}} {
		if v >= u.n {
			return strconv.FormatFloat(v/u.n, 'f', 2, 64) + u.s
		}
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

func (p mktPrefs) keeps(s mktRow) bool {
	for _, f := range mktFilters {
		key := *f.pick(&p)
		for _, o := range f.opts {
			if o.key == key && o.keeps != nil && !o.keeps(s) {
				return false
			}
		}
	}
	return true
}

// mktShown are the coins the filter leaves, in the table's order.
func (a *application) mktShown() []mktRow {
	p := a.set.Market
	var out []mktRow
	for _, s := range a.mkt.Rows {
		if p.keeps(s) {
			out = append(out, s)
		}
	}
	i := max(0, slices.IndexFunc(mktCols, func(c mktCol) bool { return c.key == p.SortCol }))
	val := mktCols[i].val
	slices.SortStableFunc(out, func(x, y mktRow) int {
		if p.SortAsc {
			return cmp.Compare(val(x), val(y))
		}
		return cmp.Compare(val(y), val(x))
	})
	return out
}

func (a *application) openMarketMap() {
	defer a.publishUI()
	a.setPopup(&a.toolsMenu, false)
	a.mkt.Open = true
	a.runMarketMap(false)
}

func (a *application) closeMarketMap() {
	defer a.publishUI()
	a.mkt.Open = false
	a.stopMarketMap()
}

func (a *application) stopMarketMap() {
	a.mkt.gen++
	if a.mkt.stop != nil {
		a.mkt.stop()
		a.mkt.stop = nil
	}
	if a.mkt.timer != nil {
		a.mkt.timer.Stop()
		a.mkt.timer = nil
	}
}

// runMarketMap shows the board as it last came, and asks for it when that is
// mktEvery old or force says to, then mktEvery after each answer while the
// map is open.
func (a *application) runMarketMap(force bool) {
	a.stopMarketMap()
	gen := a.mkt.gen
	file := a.marketCacheFile("market-map-crypto.json")
	if a.mkt.snap == nil {
		a.mkt.snap = &mktSnap{}
		if data, err := os.ReadFile(file); err == nil {
			json.Unmarshal(data, a.mkt.snap)
		}
	}
	snap := *a.mkt.snap
	a.mkt.Rows, a.mkt.At = snap.Rows, snap.At
	after := func(d time.Duration) {
		a.mkt.timer = time.AfterFunc(d, func() {
			a.post(func() {
				if a.mkt.gen == gen && a.mkt.Open {
					a.runMarketMap(true)
				}
			})
		})
	}
	if age := time.Since(snap.At); !force && age < mktEvery {
		after(mktEvery - age)
		return
	}
	a.mkt.Loading = true
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	a.mkt.stop = stop
	fetch := a.mkt.fetch
	if fetch == nil {
		fetch = a.fetchCoins
	}
	a.spawn(func() {
		rows, err := fetch(ctx)
		a.post(func() {
			if a.mkt.gen != gen {
				return
			}
			defer a.publishUI()
			a.mkt.Loading = false
			if err != nil {
				a.mkt.Err = shorten(errText(err), 80)
			} else {
				snap := mktSnap{At: time.Now(), Rows: rows}
				a.mkt.snap = &snap
				a.mkt.Rows, a.mkt.At, a.mkt.Err = snap.Rows, snap.At, ""
				if data, err := json.Marshal(snap); err == nil && file != "" {
					writeFile(file, data)
				}
			}
			after(mktEvery)
		})
	})
}

// fetchCoins gets the board from Binance.
func (a *application) fetchCoins(ctx context.Context) ([]mktRow, error) {
	all, err := a.allFetch(ctx)
	if err != nil {
		return nil, err
	}
	return cryptoRows(all, mktCoins), nil
}

// cryptoRows are the n Binance coins most traded against USDT, the
// stablecoins left out.
func cryptoRows(all []market.Ticker, n int) []mktRow {
	var out []mktRow
	for _, t := range all {
		base, ok := strings.CutSuffix(t.Symbol, "USDT")
		if !ok || base == "" || strings.Contains(base, "USD") || base == "DAI" || base == "EUR" || t.QuoteVolume <= 0 {
			continue
		}
		out = append(out, mktRow{ID: t.Symbol, Code: base, Name: base, Last: t.Last, Change: t.Change() * 100, Amount: t.QuoteVolume})
	}
	slices.SortFunc(out, func(x, y mktRow) int { return cmp.Compare(y.Amount, x.Amount) })
	return out[:min(n, len(out))]
}

// mktRamp are the tile colors, from down 3% and more to up 3% and more.
var mktRamp = [7]mygostyle.Color{
	mygostyle.Hex("#f23645"), mygostyle.Hex("#b22833"), mygostyle.Hex("#801922"), mygostyle.Hex("#303030"),
	mygostyle.Hex("#1a3326"), mygostyle.Hex("#056636"), mygostyle.Hex("#089950"),
}

// mktColor is a tile's color: the move rounded to a whole
// percent, red down and green up, the other way round where the chart's
// up is red (红涨绿跌), a color convention the settings keep.
func mktColor(change float64, k palette) mygostyle.Color {
	i := int(math.Round(min(max(change, -3), 3))) + 3
	if k.up.R > k.up.G {
		i = 6 - i
	}
	return mktRamp[i]
}

// mktLegend is the strip under the map that keys its colors.
const mktLegend = 26

func mktDark(k palette) bool { return int(k.bg.R)+int(k.bg.G)+int(k.bg.B) < 3*128 }

func (a *application) drawMarketMap(p *ui.Painter, r ui.Rect, k palette) {
	m := &a.mkt
	m.shown = a.mktShown()
	m.tiles = layoutMarketMap(m.shown, func(s mktRow) float64 { return s.Amount }, ui.Rect{W: r.W, H: r.H - mktLegend})
	// Black between the tiles, or white in the light.
	page := mygostyle.RGB(0, 0, 0)
	if !mktDark(k) {
		page = mygostyle.RGB(255, 255, 255)
	}
	p.Fill(r, page, 0)
	hover := -1
	for _, t := range m.tiles {
		s := m.shown[t.i]
		tr := ui.Rect{X: r.X + t.r.X + 0.5, Y: r.Y + t.r.Y + 0.5, W: t.r.W - 1, H: t.r.H - 1}
		if tr.W <= 0 || tr.H <= 0 {
			continue
		}
		p.Fill(tr, mktColor(s.Change, k), 0)
		if m.over && t.r.Contains(m.at) {
			hover = t.i
			p.Border(tr, mygostyle.RGB(255, 255, 255), 1.5, 0)
		}
		p.Clip(tr, 0, func() { drawMarketTile(p, tr, s.Code, signedPct(s.Change)) })
	}
	drawMarketLegend(p, ui.Rect{X: r.X, Y: r.Y + r.H - mktLegend, W: r.W, H: mktLegend}, k)
	if hover >= 0 {
		a.drawMarketTip(p, r, k, m.shown[hover])
	}
}

// drawMarketTile writes a tile: its name over its move, as large as the
// tile lets them be. Sizes are whole: span keeps a style for each, and a
// few hundred tiles of fractional ones would wear its cache out every
// frame.
func drawMarketTile(p *ui.Painter, tr ui.Rect, name, pct string) {
	white := mygostyle.RGB(255, 255, 255)
	side := float64(min(tr.W, tr.H))
	size := math.Round(min(max(side*0.13+3, 9), 18))
	nameSp, pctSp := span(name, float32(size), white, 600), span(pct, float32(size), white, 500)
	nameW, nameH := paintTextSize(p, 0, nameSp)
	pctW, pctH := paintTextSize(p, 0, pctSp)
	if tr.H < nameH+pctH+4 {
		pctW, pctH = 0, 0
	}
	if max(nameW, pctW) > tr.W-4 || nameH+pctH > tr.H-2 {
		return
	}
	top := tr.Y + (tr.H-nameH-pctH)/2
	p.RichText(tr.X+(tr.W-nameW)/2, top, 0, nameSp)
	if pctH > 0 {
		p.RichText(tr.X+(tr.W-pctW)/2, top+nameH, 0, pctSp)
	}
}

// drawMarketLegend is the key of the colors: seven steps of a
// percent, under the map on its left.
func drawMarketLegend(p *ui.Painter, r ui.Rect, k palette) {
	const step = 44
	for i := range mktRamp {
		pct := i - 3
		if k.up.R > k.up.G {
			pct = 3 - i
		}
		x := r.X + 2 + float32(i)*step
		label := strconv.Itoa(pct) + "%"
		lw, _ := paintTextSize(p, 0, span(label, 10, k.muted, 500))
		p.RichText(x+(step-lw)/2, r.Y+5, 0, span(label, 10, k.muted, 500))
		p.Fill(ui.Rect{X: x, Y: r.Y + r.H - 6, W: step - 2, H: 4}, mktRamp[i], 0)
	}
}

// drawMarketTip is the coin under the pointer told in full, beside it.
func (a *application) drawMarketTip(p *ui.Painter, r ui.Rect, k palette, s mktRow) {
	lines := [][]ui.Span{{span(s.Code, 12.5, k.text, 600)}}
	add := func(label, v string) {
		lines = append(lines, []ui.Span{span(lang.T(label)+"  ", 11.5, k.muted, 400), span(v, 11.5, k.text, 500)})
	}
	add("涨跌", signedPct(s.Change))
	add("最新价", formatPrice(s.Last, -1))
	add("成交额", formatMoney(s.Amount))
	var w, h float32
	for _, l := range lines {
		lw, lh := float32(0), float32(0)
		for _, sp := range l {
			sw, sh := paintTextSize(p, 0, sp)
			lw, lh = lw+sw, max(lh, sh)
		}
		w, h = max(w, lw), h+lh+2
	}
	at := a.mkt.at
	box := ui.Rect{X: r.X + at.X + 14, Y: r.Y + at.Y + 14, W: w + 20, H: h + 14}
	if box.X+box.W > r.X+r.W {
		box.X = r.X + at.X - 14 - box.W
	}
	if box.Y+box.H > r.Y+r.H {
		box.Y = r.Y + at.Y - 14 - box.H
	}
	p.Fill(box, k.bg, 6)
	p.Border(box, k.line, 1, 6)
	y := box.Y + 7
	for _, l := range lines {
		x, lh := box.X+10, float32(0)
		for _, sp := range l {
			sw, sh := p.RichText(x, y, 0, sp)
			x, lh = x+sw, max(lh, sh)
		}
		y += lh + 2
	}
}

// clickMarketMap opens the coin under the pointer.
func (a *application) clickMarketMap() {
	m := &a.mkt
	for _, t := range m.tiles {
		if t.r.Contains(m.at) {
			id := m.shown[t.i].ID
			a.closeMarketMap()
			a.openSynced(id, a.interval)
			return
		}
	}
}

func (a *application) setMarketPrefs(change func(*mktPrefs)) {
	defer a.publishUI()
	change(&a.set.Market)
	a.save()
}

func (a *application) marketMapDialog(t *ui.Theme, k palette) {
	c := ui.Current()
	if !a.mkt.Open {
		return
	}
	size := c.Size()
	dialogBase(&a.mkt.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.45)))
		panel.Style(mygostyle.Width(func() float32 { return min(1240, size.Get().Width-48) })).Style(mygostyle.Height(func() float32 { return min(820, size.Get().Height-48) })).Style(mygostyle.Radius(10), mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 40, Color: mygostyle.RGBA(0, 0, 0, 0.35)})).Label(lang.T("市场热力图"))
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
			dialogHeader(t, k, "市场热力图", "关闭市场热力图", a.closeMarketMap)
			type state struct {
				prefs   mktPrefs
				loading bool
				err     string
				at      time.Time
				rows    int
			}
			st := modelValue(a, func() state {
				return state{a.set.Market, a.mkt.Loading, a.mkt.Err, a.mkt.At, len(a.mkt.Rows)}
			})
			ui.DynamicOn(st.Get, func(state) {
				a.marketMapControls(t, k)
				if a.set.Market.List {
					a.marketTable(t, k)
					return
				}
				box := ui.Box().Key("mkt-map").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Margin(0, 16, 16, 16), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T("热力图区域"))
				box.OnHover(func(in bool) { a.mkt.over = in; box.Repaint() }).
					OnPointerMove(func(x, y float32) { a.mkt.at = ui.Point{X: x, Y: y}; box.Repaint() }).
					OnClick(a.clickMarketMap).
					Draw(func(p *ui.Painter, r ui.Rect) { a.drawMarketMap(p, r, k) })
				if msg := a.marketMapEmpty(); msg != "" {
					box.Children(func() {
						ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
							ui.Text(msg).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.TextMuted))
						})
					})
				}
			})
		})
	}, a.closeMarketMap)
}

// marketMapEmpty says why nothing shows, "" when something does.
func (a *application) marketMapEmpty() string {
	switch {
	case len(a.mkt.Rows) == 0 && a.mkt.Loading:
		return lang.T("正在加载…")
	case len(a.mkt.Rows) == 0 && a.mkt.Err != "":
		return lang.F("没加载上：%s", a.mkt.Err)
	case len(a.mktShown()) == 0:
		return lang.T("当前筛选条件下没有匹配的品种")
	}
	return ""
}

// mktPill is one choice of a row of them; label names it for the tests and
// screen readers where its text alone repeats another row's.
func mktPill(t *ui.Theme, k palette, key, text, label string, chosen bool, do func()) {
	b := ui.ButtonBase().Key(key).Style(mygostyle.Height(26), mygostyle.Padding(0, 9), mygostyle.Align(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.BorderWidth(1)).Label(label)
	ink := t.TextMuted
	if chosen {
		b.Style(mygostyle.Background(k.chip), mygostyle.BorderColor(k.chip))
		ink = t.Text
	} else {
		b.Style(mygostyle.Background(k.field), mygostyle.BorderColor(k.line))
		b.Group().Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	}
	b.Children(func() {
		fixedText(ui.Span{Text: text, Style: mygostyle.Of(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(ink))})
	}).OnClick(func() {
		if !chosen {
			do()
		}
	})
}

func mktGap(w float32) { ui.Box().Style(mygostyle.Width(w), mygostyle.NoShrink(true)) }

func (a *application) marketMapControls(t *ui.Theme, k palette) {
	p := a.set.Market
	row := func(key string, fn func()) {
		ui.Row().Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Padding(0, 24, 10, 24), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(fn)
	}
	row("mkt-controls", func() {
		for _, v := range []struct {
			label string
			list  bool
		}{{"热力图", false}, {"列表", true}} {
			mktPill(t, k, "mkt-view-"+v.label, lang.T(v.label), lang.T(v.label), p.List == v.list, func() {
				a.setMarketPrefs(func(p *mktPrefs) { p.List = v.list })
			})
		}
		status := ""
		switch {
		case a.mkt.Loading && len(a.mkt.Rows) == 0:
		case a.mkt.Err != "" && len(a.mkt.Rows) > 0:
			status = lang.F("没刷新上，显示的是 %s 的数据，稍后自动再试", a.mkt.At.Format("01-02 15:04"))
		case !a.mkt.At.IsZero():
			status = lang.F("%d 个 · %s 更新", len(a.mktShown()), a.mkt.At.Format("15:04:05"))
		}
		ui.Text(status).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.TextAlign(mygostyle.End), mygostyle.SingleLine(true), mygostyle.MinWidth(0))
		ui.Button(lang.T("刷新")).Key("mkt-refresh").OnClick(func() {
			defer a.publishUI()
			a.runMarketMap(true)
		})
	})
	row("mkt-filters", func() {
		for _, f := range mktFilters {
			ui.Text(lang.T(f.name)).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
			for _, o := range f.opts {
				label := lang.F("%s：%s", lang.T(f.name), lang.T(o.label))
				mktPill(t, k, "mkt-"+f.name+"-"+o.key, lang.T(o.label), label, *f.pick(&p) == o.key, func() {
					a.setMarketPrefs(func(p *mktPrefs) { *f.pick(p) = o.key })
				})
			}
			mktGap(10)
		}
	})
}

func (a *application) marketTable(t *ui.Theme, k palette) {
	p := a.set.Market
	cell := func(text string, w float32, ink mygostyle.Color, weight int) {
		ui.Text(text).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(mygostyle.Weight(weight)), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink), mygostyle.Width(w), mygostyle.NoShrink(true), mygostyle.TextAlign(mygostyle.End), mygostyle.SingleLine(true))
	}
	ui.Row().Key("mkt-header").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(32), mygostyle.NoShrink(true), mygostyle.Padding(0, 24), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.BorderColor(k.line), mygostyle.BorderWidth(1, 0, 1, 0)).Children(func() {
		ui.Text(lang.T("名称")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(t.TextMuted), mygostyle.Grow(1), mygostyle.MinWidth(120), mygostyle.SingleLine(true))
		for _, col := range mktCols {
			label, active := lang.T(col.label), p.SortCol == col.key
			text := label
			if active {
				text += map[bool]string{true: " ▲", false: " ▼"}[p.SortAsc]
			}
			ink := t.TextMuted
			if active {
				ink = t.Text
			}
			ui.Row().Key("mkt-sort-"+col.label).Style(mygostyle.Width(col.w), mygostyle.NoShrink(true), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.End), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label).Children(func() {
				ui.Text(text).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(mygostyle.Weight(map[bool]int{true: 600, false: 500}[active])), mygostyle.TextColor(ink), mygostyle.SingleLine(true))
			}).OnClick(func() {
				a.setMarketPrefs(func(p *mktPrefs) {
					if p.SortCol == col.key {
						p.SortAsc = !p.SortAsc
					} else {
						p.SortCol, p.SortAsc = col.key, false
					}
				})
			})
		}
	})
	shown := a.mktShown()
	ui.ScrollView().Key("mkt-rows").Style(mygostyle.Grow(1), mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(0)).Children(func() {
		if msg := a.marketMapEmpty(); msg != "" {
			ui.Text(msg).Style(mygostyle.FontSize(13), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(48, 24))
			return
		}
		for _, s := range shown {
			name := s.Code
			row := ui.Row().Key("mkt-row-"+s.ID).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(34), mygostyle.Padding(0, 24), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(name)
			row.Group().Style(mygostyle.Hover(mygostyle.Background(k.hover)))
			row.Children(func() {
				ui.Text(name).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(120))
				for _, col := range mktCols {
					ink, weight := t.Text, 400
					if col.key == "change" {
						if v := col.val(s); v > 0 {
							ink, weight = k.upInk, 600
						} else if v < 0 {
							ink, weight = k.downInk, 600
						}
					}
					cell(col.text(s), col.w, ink, weight)
				}
			}).OnClick(func() {
				id := s.ID
				a.closeMarketMap()
				a.openSynced(id, a.interval)
			})
		}
	})
}
