package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"

	"candle/market"
)

// The markets beyond the coins come from where they are timely: A shares and
// Hong Kong's from Eastmoney; each goes in its own section and reads as its
// code and Chinese name, with its exchange.
func TestListedMarkets(t *testing.T) {
	a := testApp()
	for sym, want := range map[string]string{
		"SSE:600795": "market.Eastmoney", "HKEX:HSI": "market.Eastmoney", "SZSE:399006": "market.Eastmoney",
		"BTCUSDT": "market.Binance", "BTCUSDT.P": "market.Perp",
	} {
		if got := fmt.Sprintf("%T", a.feedOf(sym)); got != want {
			t.Errorf("%s from %s, want %s", sym, got, want)
		}
	}
	if g := byFeed([]string{"SSE:600795", "BTCUSDT", "HKEX:HSI"}); len(g) != 2 ||
		!slices.Equal(g[0], []string{"BTCUSDT"}) || !slices.Equal(g[1], []string{"SSE:600795", "HKEX:HSI"}) {
		t.Fatalf("by feed: %v", g)
	}
	for _, c := range []struct{ sym, section, venue, unit, after string }{
		{"SSE:600795", "cn", "上交所", "股", ""},
		{"SSE:000001", "cn", "上交所", "", " 上证指数"},
		{"SZSE:000001", "cn", "深交所", "股", ""},
		{"HKEX:00700", "hk", "港交所", "股", ""},
		{"HKEX:HSI", "hk", "港交所", "", " 恒生指数"},
	} {
		if s, v, u, af := sectionOf(c.sym), venue(c.sym), a.volumeUnit(c.sym), a.after(c.sym); s != c.section || v != c.venue || u != c.unit || af != c.after {
			t.Errorf("%s: section %q, venue %q, unit %q, after %q", c.sym, s, v, u, af)
		}
	}
	a.infos["SSE:600795"] = market.Symbol{Name: "SSE:600795", Base: "600795", Tick: 0.01, Desc: "国电电力"}
	if base, quote := a.names("SSE:600795"); base != "600795" || quote != "" || a.after("SSE:600795") != " 国电电力" {
		t.Fatalf("600795 reads %q %q %q", base, quote, a.after("SSE:600795"))
	}
}

// On the chart: an A share, live, its exchange in the legend, its day lines
// at 9:30 in Shanghai; the watchlist's sections.
func TestListedOnTheChart(t *testing.T) {
	var spawned int
	a := shownApp("SSE:600795", "1h", 3_600_000)
	a.spawn = func(func()) { spawned++ }
	a.infos["SSE:600795"] = market.Symbol{Name: "SSE:600795", Base: "600795", Tick: 0.01, Desc: "国电电力"}
	a.set.Watch = []string{"SSE:600795", "HKEX:HSI"}
	for i, s := range a.set.Watch {
		a.quotes[s] = market.Ticker{Symbol: s, Open: 100, Last: 101 + float64(i)}
	}
	tt := newTester(a, true)
	for _, want := range []string{" 国电电力", "  ·  1小时  ·  上交所", "实时", "A股", "港股", " 恒生指数"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q", want)
		}
	}
	if tt.HasText("加密货币") || a.icons.listing || a.icons.urls != nil || spawned != 0 {
		t.Fatalf("coins: a section %v, their icons looked for %v, %d started", tt.HasText("加密货币"), a.icons.listing, spawned)
	}
	// Its name reads as a stock's does, after the code, small and muted, not
	// as a pair's quote asset.
	if title, _ := a.legendSpans(paletteFor(true), len(a.bars)-1); title[1].Text != " 国电电力" || s.Resolve(title[1].Style).FontSize() != 12 || s.Resolve(title[1].Style).FontWeight() != 0 {
		t.Fatalf("legend: %+v", title[:2])
	}
	sh, _ := time.LoadLocation("Asia/Shanghai")
	t0 := time.Date(2026, 10, 29, 14, 0, 0, 0, sh).UnixMilli()
	if got := a.dayOf()(t0); got != time.Date(2026, 10, 29, 9, 30, 0, 0, sh).UnixMilli() {
		t.Fatalf("Shanghai's day begins at %s", time.UnixMilli(got).In(sh))
	}
	if a.countsDown(86_400_000) || !a.countsDown(3_600_000) {
		t.Fatal("an A share's day counts down")
	}
}

// The search finds the indices without asking anyone, by code, Chinese name
// and pinyin, under their markets' headings; the stocks Eastmoney finds by a
// code in digits after them.
func TestSearchFindsListed(t *testing.T) {
	pairs := []market.Ticker{{Symbol: "BTCUSDT", QuoteVolume: 9e9}, {Symbol: "HSIUSDT", QuoteVolume: 1e5}}
	ids := func(q string, found []market.Instrument) (s []string) {
		for _, h := range searchAll(q, pairs, localMarkets, found, 10) {
			s = append(s, h.Symbol)
		}
		return s
	}
	found := market.Found([]market.Suggestion{{Code: "000001", Name: "平安银行", Market: 0}, {Code: "600795", Name: "国电电力", Market: 1}})
	for _, c := range []struct {
		q     string
		found []market.Instrument
		want  []string
	}{
		{"hsi", nil, []string{"HSIUSDT", "HKEX:HSI"}}, // the coin first, as BTC
		{"恒生", nil, []string{"HKEX:HSI", "HKEX:HSTECH"}},
		{"上证指数", nil, []string{"SSE:000001"}},
		{"szzs", nil, []string{"SSE:000001"}},
		{"000001", found[:1], []string{"SSE:000001", "SZSE:000001"}},
		{"600795", found[1:], []string{"SSE:600795"}},
	} {
		if got := ids(c.q, c.found); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.q, got, c.want)
		}
	}
	var heads []string
	for _, g := range groupHits(searchAll("恒生", pairs, localMarkets, nil, 10), nil) {
		heads = append(heads, g.sec.label)
	}
	if !slices.Equal(heads, []string{"港股"}) {
		t.Fatalf("恒生 under %v", heads)
	}
}

// A code in digits asks Eastmoney, as a Chinese name does; the A share it
// finds shows with its name.
func TestSearchAsksEastmoneyForCodes(t *testing.T) {
	prevZh := searchZhDelay
	searchZhDelay = 15 * time.Millisecond
	t.Cleanup(func() { searchZhDelay = prevZh })
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/suggest/get":
			fmt.Fprint(w, `{"QuotationCodeTable":{"Data":[{"Code":"600795","Name":"国电电力","PinYin":"GDDL","MktNum":"1","SecurityTypeName":"沪A"}],"Status":0}}`)
		case "/api/qt/ulist.np/get":
			fmt.Fprint(w, `{"rc":0,"data":{"diff":[{"f2":5.38,"f12":"600795","f13":1,"f18":5.26}]}}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	queue := make(chan func(), 100)
	a := testApp()
	a.east = market.Eastmoney{HTTP: srv.Client(), Base: srv.URL, His: srv.URL, Push: srv.URL}
	a.spawn = func(f func()) { go f() }
	a.post = func(f func()) { queue <- f }
	tt := newTester(a, true)
	a.openSymSearch("600795")
	tt.Frame()
	deadline := time.After(3 * time.Second)
	for len(a.zhFound["600795"]) == 0 {
		select {
		case f := <-queue:
			f()
			tt.Frame()
		case <-deadline:
			t.Fatalf("nothing found; asked %v", asked)
		}
	}
	tt.Frame()
	tt.Frame()
	if !symbolRowShown(t, a, tt, "SSE:600795") || !tt.HasText("国电电力") {
		t.Fatal("国电电力 not found by its code")
	}
}

// An A share's days are 前复权 until 不复权 is picked on the top bar, which
// loads them again as traded; on its hours both are greyed, and an index
// has neither.
func TestAdjustButtons(t *testing.T) {
	a := testApp()
	a.open("SSE:600795", "1d")
	a.loading, a.bars = false, fakeBars(300, 86_400_000)
	tt := newTester(a, true)
	if _, ok := tt.Find("前复权"); !ok {
		t.Fatal("no 前复权 on an A share's days")
	}
	if e := a.barFeed("SSE:600795").(market.Eastmoney); e.Raw || strings.HasSuffix(a.share.key, " raw") {
		t.Fatalf("raw before 不复权 was picked: %v, feed %q", e.Raw, a.share.key)
	}
	gen := a.gen
	click(t, tt, "不复权")
	if e := a.barFeed("SSE:600795").(market.Eastmoney); !a.set.Unadjusted || a.gen == gen || !e.Raw || a.share.key != "SSE:600795 1d raw" {
		t.Fatalf("不复权: set %v, reloaded %v, raw %v, feed %q", a.set.Unadjusted, a.gen != gen, e.Raw, a.share.key)
	}

	a.open("SSE:600795", "1h")
	tt.Frame()
	tt.Frame()
	click(t, tt, "前复权")
	if !a.set.Unadjusted {
		t.Fatal("前复权 switched on an A share's hours")
	}

	a.open("SSE:000001", "1d")
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("前复权"); ok {
		t.Fatal("前复权 on an index")
	}
}
