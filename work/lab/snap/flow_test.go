package snap

import (
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"

	"candle/market"
	"candle/of"
)

var (
	tapeOnce   sync.Once
	tapeBars   []market.Bar
	tapeTrades []market.Trade
)

// tape is three UTC days of trades, a trade every 2.5 s with the odd big one,
// and the 5-minute bars made of them. Every 37th bar, and the one two before
// the entry bar, has a 10 s window in which sellers hit one price for 120
// and are held: an absorption on the bid.
func tape() ([]market.Bar, []market.Trade) {
	tapeOnce.Do(func() {
		r := rand.New(rand.NewPCG(8, 2))
		p, id := 96000.0, int64(1)
		for i := range 3 * 288 {
			b := market.Bar{T: day0 + int64(i)*iv, O: p}
			put := func(at int64, price, qty float64, buy bool) {
				tapeTrades = append(tapeTrades, market.Trade{ID: id, T: at, Price: price, Qty: qty, Buy: buy})
				id++
				b.H, b.L, b.C, b.V = max(b.H, price), min(b.L, price), price, b.V+qty
				if buy {
					b.Buy += qty
				}
			}
			b.H, b.L = p, p
			for k := range int(iv / 2500) {
				at := b.T + int64(k)*2500
				if (i%37 == 5 || i == 748) && at >= b.T+100_000 && at < b.T+110_000 {
					for j := range int64(10) {
						put(at+j*250, p, 3, false)
					}
					continue
				}
				p = math.Round((p+(r.Float64()-0.5)*0.8)*10) / 10
				qty := 0.01 + r.ExpFloat64()*0.2
				if r.IntN(40) == 0 {
					qty *= 15
				}
				put(at, p, qty, r.IntN(2) == 0)
			}
			tapeBars = append(tapeBars, b)
		}
	})
	return slices.Clone(tapeBars), slices.Clone(tapeTrades)
}

// tapeInput is input() on the tape, its trades from the start of the first day, with
// every kind of indicator shown.
func tapeInput() Input {
	in := input()
	in.Bars, in.Trades = tape()
	in.TradesFrom = day0
	in.Indicators = []IndicatorReq{{Kind: "ema", Params: []float64{33}, Shown: true, LastN: 2}, {Kind: "ma", Params: []float64{20}, Shown: true},
		{Kind: "svwap", Shown: true}, {Kind: "cvd", Shown: true}, {Kind: "bigtrades", Shown: true}, {Kind: "volz", Shown: true}, {Kind: "vpvr", Shown: true}}
	return in
}

// The no-lookahead guarantee: whatever follows t0 changes nothing, to the byte.
func TestBuildAsOfGolden(t *testing.T) {
	const h = int64(3_600_000)
	for _, at := range []int64{t0, day0 + 2*dayMs + 14*h + 30*60_000, day0 + 2*dayMs + 14*h + 35*60_000 - 1, day0 + 2*dayMs + 3_000, day0 + dayMs + 11*h} {
		full := tapeInput()
		full.T0 = at
		want := jsonOf(t, mustBuild(t, full))

		cut := tapeInput()
		cut.T0 = at
		e := of.BarAt(cut.Bars, iv, at)
		cut.Bars = cut.Bars[:e+1]
		cut.Bars[e] = market.Bar{T: cut.Bars[e].T, O: 1, H: 2, L: 0, C: 1, V: 9} // the open bar is only part of itself then
		cut.Trades = cut.Trades[:slices.IndexFunc(cut.Trades, func(x market.Trade) bool { return x.T > at })]
		if got := jsonOf(t, mustBuild(t, cut)); got != want {
			t.Errorf("t0 %d: data cut at t0 gives\n%s\nall of it gives\n%s", at, got, want)
		}
	}
	s := mustBuild(t, tapeInput())
	kinds := map[string]int{}
	for _, e := range s.OrderFlow.Events {
		kinds[e.Kind]++
	}
	if !s.OrderFlow.Complete || s.OrderFlow.EntryBar == nil || s.Context.Profiles.PriorSession == nil || kinds["absorption"] == 0 || kinds["bigTrade"] == 0 {
		t.Errorf("the golden input is not rich enough: %+v, events %v", s.OrderFlow, kinds)
	}
	if v := s.Indicators[2]; v.Kind != "svwap" || math.IsNaN(float64(v.AtT0[0])) || v.AtT0[1] <= v.AtT0[0] {
		t.Errorf("svwap = %+v", v)
	}
	for _, e := range s.OrderFlow.Events {
		if max(e.End, e.T) > t0 {
			t.Errorf("event after t0: %+v", e)
		}
	}
}

func TestBuildTradeCoverage(t *testing.T) {
	const h = int64(3_600_000)
	open, prior := day0+2*dayMs, day0+dayMs
	for _, c := range []struct {
		name                                  string
		from                                  int64
		complete, entry, hasEvents, priorProf bool
		svwap                                 bool
	}{
		{"no trades", 0, false, false, false, false, false},
		{"from the prior session's open", prior, true, true, true, true, true},
		{"from this session's open", open, true, true, true, false, true},
		{"from an hour into it", open + h, false, true, true, false, false},
		{"from after the entry bar opened", t0 - 1000, false, false, false, false, false},
	} {
		in := tapeInput()
		in.TradesFrom = c.from
		s := mustBuild(t, in)
		o := s.OrderFlow
		if o.TradesFrom != c.from || o.Complete != c.complete || (o.EntryBar != nil) != c.entry || (len(o.Events) > 0) != c.hasEvents ||
			(s.Context.Profiles.PriorSession != nil) != c.priorProf || !math.IsNaN(float64(s.Indicators[2].AtT0[0])) != c.svwap {
			t.Errorf("%s: %+v, prior %+v, svwap %v", c.name, o, s.Context.Profiles.PriorSession, s.Indicators[2].AtT0)
		}
	}
}

// The entry bar's trades to the millisecond of t0, the prior session's profile.
func TestBuildEntryBarAndProfile(t *testing.T) {
	in := input()
	e := of.BarAt(in.Bars, iv, t0)
	prior, bar := day0+dayMs, in.Bars[e].T
	tr := func(at int64, price, qty float64, buy bool) market.Trade {
		return market.Trade{T: at, Price: price, Qty: qty, Buy: buy}
	}
	in.TradesFrom = prior
	in.Trades = []market.Trade{
		tr(prior+1000, 96400, 10, true), tr(prior+2000, 96405, 1, false), // the prior session's: POC 96400 holds 10 of 11
		tr(bar-1, 96000, 5, true), // the bar before
		tr(bar+10_000, 96415, 2, true), tr(bar+20_000, 96418, 1, false), tr(bar+60_000, 96425, 3, true),
		tr(bar+139_000, 96410, 1.5, false), tr(t0, 96420, 1, true), // a trade at t0 is known
		tr(t0+1, 90000, 100, false), // one after it is not
	}
	s := mustBuild(t, in)
	eb := s.OrderFlow.EntryBar
	want := []Row{{96410, 1.5, 0}, {96415, 1, 2}, {96420, 0, 1}, {96425, 0, 3}}
	if eb == nil || eb.Delta != 3.5 || eb.POC != 96415 || !slices.Equal(eb.Rows, want) { // 96415 and 96425 tie: the lower
		t.Errorf("entry bar = %+v, want rows %+v", eb, want)
	}
	if p := s.Context.Profiles.PriorSession; p == nil || *p != (Profile{96400, 96400, 96400}) {
		t.Errorf("prior session = %+v", p)
	}
	// Its day's high and low so far take in the entry bar's trades, not the later one.
	if l := s.Context.Levels; l.SessionLow > 96410 || l.SessionLow == 90000 || l.SessionHigh < 96425 {
		t.Errorf("levels = %+v", l)
	}
}
