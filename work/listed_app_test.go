package main

import (
	"fmt"
	"testing"

	"candle/market"
)

// China's futures come from Shinnytech, each in the futures section and read
// as its code and Chinese name, with its exchange.
func TestListedMarkets(t *testing.T) {
	a := testApp()
	for sym, want := range map[string]string{
		"SHFE:au": "*market.TqSdk", "BTCUSDT": "market.Binance", "BTCUSDT.P": "market.Perp",
	} {
		if got := fmt.Sprintf("%T", a.feedOf(sym)); got != want {
			t.Errorf("%s from %s, want %s", sym, got, want)
		}
	}
	for _, c := range []struct{ sym, section, venue, unit, after string }{
		{"SHFE:au", "futures", "上期所", "手", " 黄金"},
		{"DCE:i", "futures", "大商所", "手", " 铁矿石"},
		{"BTCUSDT", "crypto", "Binance", "BTC", ""},
	} {
		if s, v, u, af := sectionOf(c.sym), venue(c.sym), a.volumeUnit(c.sym), a.after(c.sym); s != c.section || v != c.venue || u != c.unit || (c.after != "" && af != c.after) {
			t.Errorf("%s: section %q, venue %q, unit %q, after %q", c.sym, s, v, u, af)
		}
	}
	// The markets of Eastmoney, which OpenBar no longer quotes, are nobody's.
	for _, sym := range []string{"SSE:600795", "SZSE:000001", "HKEX:00700"} {
		if !market.IsRetired(sym) || market.IsListed(sym) {
			t.Errorf("%s is not retired", sym)
		}
	}
}
