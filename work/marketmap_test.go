package main

import (
	"context"
	"path/filepath"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// marketMapApp is testApp whose board comes from three coins, the fetch
// answered at once while the map is open.
func marketMapApp(t *testing.T) (*application, *int) {
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	asked := new(int)
	a.allFetch = func(context.Context) ([]market.Ticker, error) {
		*asked++
		return []market.Ticker{
			{Symbol: "BTCUSDT", Open: 80000, Last: 81600, QuoteVolume: 2e9},
			{Symbol: "USDCUSDT", Open: 1, Last: 1, QuoteVolume: 5e9},
			{Symbol: "ETHUSDT", Open: 3000, Last: 2940, QuoteVolume: 1e9},
			{Symbol: "SOLUSDT", Open: 100, Last: 104, QuoteVolume: 5e8},
		}, nil
	}
	a.spawn = func(fn func()) {
		if a.mkt.Open {
			fn()
		}
	}
	t.Cleanup(a.stopMarketMap)
	return a, asked
}

// mktPoint is where the coin id is drawn, in the window.
func mktPoint(t *testing.T, tt *ui.Tester, a *application, id string) (float32, float32) {
	t.Helper()
	box, ok := tt.Find("热力图区域")
	if !ok {
		t.Fatalf("no map in %v", tt.Texts())
	}
	for _, tl := range a.mkt.tiles {
		if a.mkt.shown[tl.i].ID == id {
			return box.X + tl.r.X + tl.r.W/2, box.Y + tl.r.Y + tl.r.H/2
		}
	}
	t.Fatalf("%s is not on the map", id)
	return 0, 0
}

func TestMarketMap(t *testing.T) {
	a, _ := marketMapApp(t)
	tt := newTester(a, true)
	click(t, tt, "工具")
	click(t, tt, "市场热力图")
	if !a.mkt.Open || !a.modalOpen() || len(a.mkt.Rows) != 3 {
		t.Fatalf("Tools → 市场热力图: open %v, %d coins", a.mkt.Open, len(a.mkt.Rows))
	}
	for _, want := range []string{"热力图", "列表", "3 个", "涨跌：上涨"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	// The A shares and Hong Kong's, which Eastmoney gave, are gone from it.
	for _, gone := range []string{"A股", "港股", "按市值", "市盈率：亏损", "换手率：不限"} {
		if tt.HasText(gone) {
			t.Errorf("the map still offers %q", gone)
		}
	}
	shot(t, tt, "market-map-dark")
	// The stablecoins are left off; the rest are Binance's by turnover.
	if got := a.mktShown(); len(got) != 3 || got[0].ID != "BTCUSDT" || got[1].ID != "ETHUSDT" || got[2].ID != "SOLUSDT" {
		t.Errorf("coins %+v, want BTC, ETH and SOL by turnover", got)
	}

	// The filter narrows the map, and is kept.
	click(t, tt, "涨跌：上涨")
	for _, s := range a.mktShown() {
		if s.Change <= 0 {
			t.Errorf("上涨 kept %s at %v%%", s.ID, s.Change)
		}
	}
	if got := loadSettings(a.file).Market.Move; got != "up" {
		t.Errorf("saved %q, want the up filter", got)
	}
	click(t, tt, "涨跌：不限")

	// The table sorts by a column, and a row opens its coin.
	click(t, tt, "列表")
	if !a.set.Market.List || !tt.HasText("ETH") {
		t.Fatalf("list view %v: %v", a.set.Market.List, tt.Texts())
	}
	shot(t, tt, "market-map-list")
	click(t, tt, "涨跌")
	if got := a.mktShown(); got[0].ID != "SOLUSDT" || got[len(got)-1].ID != "ETHUSDT" {
		t.Errorf("by 涨跌 %v … %v, want SOL first, ETH last", got[0].ID, got[len(got)-1].ID)
	}
	click(t, tt, "涨跌 ▼")
	if got := a.mktShown(); got[0].ID != "ETHUSDT" {
		t.Errorf("涨跌 again starts at %v, want ETH", got[0].ID)
	}
	click(t, tt, "SOL")
	if a.mkt.Open || a.symbol != "SOLUSDT" {
		t.Fatalf("a row: open %v, chart on %q, want SOLUSDT", a.mkt.Open, a.symbol)
	}

	// On the map, a coin's tile opens it.
	click(t, tt, "工具")
	click(t, tt, "市场热力图")
	click(t, tt, "热力图")
	x, y := mktPoint(t, tt, a, "ETHUSDT")
	tt.ClickAt(testPoint(x, y))
	tt.Frame()
	if a.mkt.Open || a.symbol != "ETHUSDT" {
		t.Fatalf("ETH's tile: open %v, chart on %q", a.mkt.Open, a.symbol)
	}
}

func TestMarketMapEnglish(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	a, _ := marketMapApp(t)
	tt := newTester(a, false)
	a.openMarketMap()
	tt.Frame()
	tt.Frame()
	check := func(view string) {
		for _, s := range tt.Texts() {
			if han(s) {
				t.Errorf("%s: %q", view, s)
			}
		}
	}
	check("map")
	shot(t, tt, "market-map-en-light")
	a.setMarketPrefs(func(p *mktPrefs) { p.List = true })
	tt.Frame()
	tt.Frame()
	check("list")
}

// A board asked for again within the minute is not, and one that does not
// answer shows as it last came.
func TestMarketMapKeepsLastData(t *testing.T) {
	a, asked := marketMapApp(t)
	tt := newTester(a, true)
	click(t, tt, "工具")
	click(t, tt, "市场热力图")
	a.closeMarketMap()
	a.openMarketMap()
	tt.Frame()
	tt.Frame()
	if *asked != 1 {
		t.Errorf("asked %d times, want the board once", *asked)
	}
	fetch := a.allFetch
	a.allFetch = func(context.Context) ([]market.Ticker, error) { return nil, market.ErrThrottled }
	click(t, tt, "刷新")
	if len(a.mkt.Rows) != 3 || !tt.HasText("没刷新上，显示的是") {
		t.Errorf("unanswered: %d coins, %v", len(a.mkt.Rows), tt.Texts())
	}
	a.allFetch = fetch
	click(t, tt, "刷新")
	if tt.HasText("没刷新上") || !tt.HasText("3 个") {
		t.Errorf("answered again: %v", tt.Texts())
	}
}

// The tiles take seven colors, the move rounded to a whole
// percent; red and green change places where up is red.
func TestMarketMapColors(t *testing.T) {
	k := themePalette(true)
	for _, c := range []struct {
		change float64
		want   string
	}{{-5, "#f23645"}, {-1.86, "#b22833"}, {-1.18, "#801922"}, {-0.44, "#303030"}, {0.49, "#303030"}, {1.06, "#1a3326"}, {2.84, "#089950"}, {5, "#089950"}} {
		if got := mktColor(c.change, k); got != mygostyle.Hex(c.want) {
			t.Errorf("%v%%: %+v, want %s", c.change, got, c.want)
		}
	}
	k.up, k.down = k.down, k.up
	if got := mktColor(3, k); got != mygostyle.Hex("#f23645") {
		t.Errorf("up 3%% where up is red: %+v", got)
	}
}
