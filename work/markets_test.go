package main

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"candle/market"
)

// The search finds every source's markets: a coin's pair before a future of
// the same code, futures by code, Chinese name or pinyin, stocks Eastmoney
// found by their Chinese names.
func TestSearchAll(t *testing.T) {
	pairs := []market.Ticker{{Symbol: "BTCUSDT", QuoteVolume: 9e9}, {Symbol: "WBTCUSDT", QuoteVolume: 1e8}, {Symbol: "RBUSDT", QuoteVolume: 1e6}}
	found := map[string][]market.Instrument{
		"茅台": {{ID: "SSE:600519", Code: "600519", Alias: "贵州茅台"}},
		"腾讯": {{ID: "HKEX:00700", Code: "00700", Alias: "腾讯控股"}},
	}
	ids := func(ts []market.Ticker) (s []string) {
		for _, t := range ts {
			s = append(s, t.Symbol)
		}
		return s
	}
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"btc", []string{"BTCUSDT", "WBTCUSDT"}},
		{"rb", []string{"RBUSDT", "SHFE:rb"}},
		{"螺纹钢", []string{"SHFE:rb"}},
		{"黄金", []string{"SHFE:au"}},
		{"huangjin", []string{"SHFE:au"}}, // by pinyin, typed with the input method off
		{"茅台", []string{"SSE:600519"}},
		{"腾讯", []string{"HKEX:00700"}},
		{"", nil},
	} {
		if got := ids(searchAll(c.q, pairs, market.CnFutures, found[c.q], 10)); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.q, got, c.want)
		}
	}
}

// shownApp is testApp showing hourly bars of sym on the 0.25 tick.
func shownApp(sym, iv string, ivMs int64) *application {
	a := testApp()
	a.open(sym, iv)
	bars := fakeBars(600, ivMs)
	for i := range bars {
		b := &bars[i]
		for _, p := range []*float64{&b.O, &b.H, &b.L, &b.C} {
			*p = float64(int(*p*4)) / 4
		}
	}
	a.loading, a.bars, a.atStart, a.stream = false, bars, true, live
	return a
}

// A stock's day lines open its sessions, at 9:30 Shanghai time, whatever the
// chart's zone.
func TestSessionLines(t *testing.T) {
	sh, _ := time.LoadLocation("Asia/Shanghai")
	day := func(d int, h, m int) int64 { return time.Date(2026, 10, d, h, m, 0, 0, sh).UnixMilli() }
	var bars []market.Bar
	for d := 26; d <= 28; d++ {
		for k := range 4 { // 9:30 … 12:30
			bars = append(bars, market.Bar{T: day(d, 9, 30) + int64(k)*3_600_000})
		}
	}
	a := testApp()
	a.symbol = "SSE:600519"
	a.set.Chart.Zone = "America/New_York"
	got := dayBreaks(bars, 0, len(bars)-1, 3_600_000, a.dayOf())
	if !slices.Equal(got, []dayBreak{{4, 0}, {8, 0}}) {
		t.Fatalf("stock: %v", got)
	}
}

// The watchlist's quotes come from both: Binance's pairs on its stream, the
// rest from Eastmoney, each asked for once.
func TestByFeed(t *testing.T) {
	got := byFeed([]string{"SSE:600519", "BTCUSDT", "HKEX:00700", "ETHUSDT"})
	if len(got) != 2 || !slices.Equal(got[0], []string{"BTCUSDT", "ETHUSDT"}) || !slices.Equal(got[1], []string{"SSE:600519", "HKEX:00700"}) {
		t.Fatalf("%v", got)
	}
	a := testApp()
	if _, ok := a.feedOf("SSE:600519").(market.Eastmoney); !ok {
		t.Fatal("an A share from Binance")
	}
	if _, ok := a.feedOf("BTCUSDT").(market.Binance); !ok {
		t.Fatal("BTCUSDT from Eastmoney")
	}
}

func TestCountsDown(t *testing.T) {
	a := testApp()
	for _, c := range []struct {
		sym  string
		ivMs int64
		want bool
	}{{"BTCUSDT", 86_400_000, true}, {"SHFE:au", 3_600_000, true}, {"SHFE:au", 86_400_000, false}, {"SSE:600519", 604_800_000, false}} {
		a.symbol = c.sym
		if got := a.countsDown(c.ivMs); got != c.want {
			t.Errorf("%s every %dms: counts down %v", c.sym, c.ivMs, got)
		}
	}
}

// burst is a feed whose quotes all come at once, then nothing until ctx ends,
// as Eastmoney's every few seconds.
type burst struct{ market.Feed }

func (burst) Watch(ctx context.Context, syms []string, fn func(market.Ticker)) error {
	for _, s := range syms {
		fn(market.Ticker{Symbol: s, Open: 1, Last: 2})
	}
	<-ctx.Done()
	return ctx.Err()
}

// Every quote of a burst is passed on within half a second, not only the first.
func TestFollowPassesEveryQuote(t *testing.T) {
	prevFlush := followFlushDelay
	followFlushDelay = 20 * time.Millisecond
	t.Cleanup(func() { followFlushDelay = prevFlush })
	got := make(chan map[string]market.Ticker, 10)
	a := testApp()
	a.quotes = map[string]market.Ticker{}
	a.post = func(f func()) { f(); got <- maps.Clone(a.quotes) }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.follow(ctx, burst{}, []string{"SHFE:au", "SHFE:ag", "SSE:600519"})
	select {
	case q := <-got:
		if len(q) != 3 {
			t.Fatalf("passed on %v", q)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing passed on")
	}
}

// tickFeed has bars for Klines, then streams ticks and ends the feed.
type tickFeed struct {
	market.Feed
	bars, ticks []market.Bar
	stop        context.CancelFunc
}

func (f tickFeed) Klines(context.Context, string, string, int64, int) ([]market.Bar, error) {
	return slices.Clone(f.bars), nil
}

func (f tickFeed) Stream(ctx context.Context, _, _ string, fn func(market.Bar, bool, int64)) error {
	for _, b := range f.ticks {
		fn(b, false, 0)
	}
	f.stop()
	return ctx.Err()
}

// The chart's stream keeps the watchlist's quote of its market in step.
func TestStreamKeepsTheQuote(t *testing.T) {
	a := shownApp("SSE:600519", "4h", 4*3_600_000)
	hours := func(last float64, opens ...int64) []market.Bar {
		var bars []market.Bar
		for _, at := range opens {
			bars = append(bars, market.Bar{T: at, O: 320, H: 321, L: 315, C: 318, V: 1})
		}
		bars[len(bars)-1].C = last
		return bars
	}
	t0 := time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC).UnixMilli()
	ctx, cancel := context.WithCancel(context.Background())
	old, now := hours(318.5, t0)[0], hours(320.25, t0, t0+3_600_000)[1]
	a.quotes["SSE:600519"] = market.Ticker{Symbol: "SSE:600519", Open: 344.08, Last: 319}
	a.feed(ctx, a.share, tickFeed{bars: hours(318, t0), ticks: []market.Bar{old, now}, stop: cancel}, "SSE:600519", "4h", false)
	if q := a.quotes["SSE:600519"]; q.Last != 320.25 || q.Open != 344.08 {
		t.Fatalf("quote after the stream: %+v", q)
	}
	if last, _, _, _, _ := a.lastPrice(); last != 320.25 {
		t.Fatalf("the chart's price %v, the watchlist's 320.25", last)
	}
}
