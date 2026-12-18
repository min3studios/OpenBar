package of

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"candle/market"
)

const (
	start = 1_704_067_200_000 + 18*3_600_000 // 2024-01-01 18:00 UTC
	iv    = int64(300_000)
)

// fixture is 2.5 UTC days of 5-minute bars and their trades, with a gap and
// a stretch of bars with no trade.
func fixture() (bars []market.Bar, trades []market.Trade) {
	r := rand.New(rand.NewPCG(21, 8))
	price, id := 80000.0, int64(1)
	for i := range 720 {
		if i >= 300 && i < 312 {
			continue
		}
		t0 := start + int64(i)*iv
		b := market.Bar{T: t0, O: price, L: price, H: price}
		n := 3 + r.IntN(10)
		if i >= 500 && i < 506 {
			n = 0
		}
		ts := make([]int64, n)
		for j := range ts {
			ts[j] = t0 + r.Int64N(iv)
		}
		slices.Sort(ts)
		for _, t := range ts {
			price = math.Round((price+(r.Float64()-0.5)*8)*10) / 10
			qty := math.Round((0.01+r.ExpFloat64()*0.3)*1000) / 1000
			if r.IntN(25) == 0 {
				qty *= 12
			}
			trades = append(trades, market.Trade{ID: id, T: t, Price: price, Qty: qty, Buy: r.Float64() < 0.5+0.2*math.Sin(float64(i)/40)})
			id++
			b.H, b.L, b.V = max(b.H, price), min(b.L, price), b.V+qty
		}
		b.C = price
		bars = append(bars, b)
	}
	return bars, trades
}

// absTrades is a tape at 100 with, every 15th ten-second window, a burst of
// selling into 99 that holds, and 7 windows later one of buying into 102.
func absTrades() []market.Trade {
	r := rand.New(rand.NewPCG(3, 5))
	var out []market.Trade
	add := func(t int64, price, qty float64, buy bool) {
		out = append(out, market.Trade{ID: int64(len(out) + 1), T: t, Price: price, Qty: qty, Buy: buy})
	}
	for w := range int64(72) {
		base := start + w*10_000
		for i := range int64(25) {
			add(base+i*400, 100+float64(r.IntN(3)), 0.5+r.Float64(), r.IntN(2) == 0)
		}
		switch w % 15 {
		case 14:
			for i := range int64(20) {
				add(base+9_000+i*40, 99, 2, false)
			}
			add(base+9_900, 100, 0.1, true)
		case 7:
			for i := range int64(20) {
				add(base+9_000+i*40, 102, 2, true)
			}
			add(base+9_900, 101, 0.1, false)
		}
	}
	return out
}

func tr(price, qty float64, buy bool, t int64) market.Trade {
	return market.Trade{T: t, Price: price, Qty: qty, Buy: buy}
}

func TestSessionOpen(t *testing.T) {
	cst := time.FixedZone("cst", 8*3600)
	const day = dayMs
	d2 := int64(1_704_153_600_000) // 2024-01-02 00:00 UTC
	for _, c := range []struct {
		name string
		s    Session
		t    int64
		want int64
	}{
		{"utc", UTC, d2 + 5*3_600_000, d2},
		{"empty is utc", Session{}, d2 + day - 1, d2},
		{"on the open", UTC, d2, d2},
		{"before the epoch", UTC, -1, -day},
		{"zone, same day", Session{"zone", cst}, d2 + 3*3_600_000, d2 - 8*3_600_000},
		{"zone, past its midnight", Session{"zone", cst}, d2 + 17*3_600_000, d2 + 16*3_600_000},
		{"zone, nil zone is utc", Session{DayStart: "zone"}, d2 + 5*3_600_000, d2},
		{"utc ignores a zone", Session{"utc", cst}, d2 + 17*3_600_000, d2},
	} {
		if got := c.s.Open(c.t); got != c.want {
			t.Errorf("%s: Open(%d) = %d, want %d", c.name, c.t, got, c.want)
		}
	}
	if got := UTC.OpenOfBar(d2+3_600_000, 3_600_000); got != d2 {
		t.Errorf("an hour bar: %d", got)
	}
	if got := UTC.OpenOfBar(d2+7*day/2, day); got != d2+7*day/2 {
		t.Errorf("a day bar is its own session: %d", got)
	}
}

func TestFlows(t *testing.T) {
	bars := []market.Bar{{T: 0}, {T: 100}, {T: 300}}
	trades := []market.Trade{tr(10, 2, true, 5), tr(11, 1, false, 99), tr(12, 4, true, 100), tr(9, 1, false, 150),
		tr(5, 1, true, 250), tr(7, 3, true, -1), tr(8, 1, false, 450)}
	fl := Flows(bars, 100, trades, 100) // 250 is between bars, -1 and 450 outside them
	if fl[0] != nil {
		t.Fatalf("the bar before the trades are covered has flow: %+v", fl[0])
	}
	if got, want := *fl[1], (BarFlow{Buy: 4, Sell: 1, N: 2, PQ: 48 + 9, P2Q: 4*144 + 81, BigBuy: trades[2], BigSell: trades[3]}); got != want {
		t.Errorf("bar 1: %+v, want %+v", got, want)
	}
	if got := *fl[2]; got != (BarFlow{}) {
		t.Errorf("a bar with no trade: %+v", got)
	}
}

func TestDivergence(t *testing.T) {
	for _, c := range []struct {
		price, cvd, vol float64
		want            int
	}{
		{-3, 20, 100, 1}, {3, -20, 100, -1}, {3, 20, 100, 0},
		{-1, 20, 100, 0}, {-3, 5, 100, 0}, {-3, 20, 0, 0},
	} {
		if got := Divergence(c.price, c.cvd, c.vol, 1); got != c.want {
			t.Errorf("price %+v, CVD %+v of %v: %d, want %d", c.price, c.cvd, c.vol, got, c.want)
		}
	}
}

// The CVD starts over after a bar with no flow, and marks a divergence once
// where it begins.
func TestCVD(t *testing.T) {
	bars := make([]market.Bar, 8)
	fl := make([]*BarFlow, 8)
	for i := range bars {
		bars[i].C = 100 - float64(i)*3 // falling
		fl[i] = &BarFlow{Buy: 7, Sell: 1}
	}
	fl[5] = nil
	out := NewOut(8, 3)
	CVD(bars, fl, 2, 1, out)
	want := []float64{6, 12, 18, 24, 30, math.NaN(), 6, 12}
	for i, w := range want {
		if g := out[0][i]; g != w && !(math.IsNaN(g) && math.IsNaN(w)) {
			t.Errorf("CVD[%d] = %v, want %v", i, g, w)
		}
	}
	// Price fell 6 over 2 bars as the CVD rose 12 on 16 traded: bullish
	// from bar 2, once. The run after the missing bar is too short to tell.
	for i, v := range out[1] {
		if i == 2 && v != 18 || i != 2 && !math.IsNaN(v) {
			t.Errorf("bullish mark on bar %d: %v", i, v)
		}
	}
	for i, v := range out[2] {
		if !math.IsNaN(v) {
			t.Errorf("bearish mark on bar %d", i)
		}
	}
}

// A session counts from its open only: a zone's midnight cuts the day where
// the zone does, and a session whose first bar has no flow has none.
func TestSessionVWAPByZone(t *testing.T) {
	cst := time.FixedZone("cst", 8*3600)
	d2 := int64(1_704_153_600_000)
	const h = int64(3_600_000)
	var bars []market.Bar
	var fl []*BarFlow
	for i := int64(0); i < 24; i++ {
		bars = append(bars, market.Bar{T: d2 - 12*h + i*h})
		fl = append(fl, &BarFlow{Buy: 1, N: 1, PQ: float64(100 + i), P2Q: float64((100 + i) * (100 + i))})
	}
	for _, c := range []struct {
		s     Session
		first int // the bar the VWAP starts at: the session's open
	}{{UTC, 12}, {Session{"zone", cst}, 4}} {
		out := NewOut(len(bars), 5)
		SessionVWAP(bars, fl, c.s, h, out)
		for i := range bars {
			if i == c.first && out[0][i] != float64(100+i) {
				t.Errorf("%v: VWAP at the open (bar %d) = %v, want %d", c.s.DayStart, i, out[0][i], 100+i)
			}
			if i < c.first && !math.IsNaN(out[0][i]) {
				t.Errorf("%v: VWAP of a session opening before the data (bar %d) = %v", c.s.DayStart, i, out[0][i])
			}
		}
	}
}

// A trade is big against the session's average trade, once the session has
// had 50 trades, and the count starts over each session and after a bar with
// no flow.
func TestBigTradesWarmup(t *testing.T) {
	const h = int64(3_600_000)
	day := start - start%dayMs
	bars := []market.Bar{{T: day}, {T: day + h}, {T: day + 2*h}}
	big := tr(100, 30, true, 0)
	for _, c := range []struct {
		name string
		fl   []*BarFlow
		want [3]bool // a big buy on each bar
	}{
		{"warmed at 50", []*BarFlow{{Buy: 49, N: 49, BigBuy: big}, {Buy: 31, N: 1, BigBuy: big}, {Buy: 1, N: 1, BigBuy: big}}, [3]bool{false, true, true}},
		{"a missing bar starts over", []*BarFlow{{Buy: 49, N: 49}, nil, {Buy: 31, N: 1, BigBuy: big}}, [3]bool{false, false, false}},
		{"not big enough", []*BarFlow{{Buy: 49, N: 49}, {Buy: 5, N: 1, BigBuy: tr(100, 5, true, 0)}, {}}, [3]bool{false, false, false}},
	} {
		out := NewOut(3, 4)
		BigTrades(bars, c.fl, UTC, h, 5, out)
		for i, w := range c.want {
			if got := !math.IsNaN(out[0][i]); got != w {
				t.Errorf("%s: bar %d big %v, want %v", c.name, i, got, w)
			}
		}
	}
	// Each session counts for itself.
	bars = []market.Bar{{T: day + 23*h}, {T: day + 24*h}}
	out := NewOut(2, 4)
	BigTrades(bars, []*BarFlow{{Buy: 60, N: 60}, {Buy: 31, N: 1, BigBuy: big}}, UTC, h, 5, out)
	if !math.IsNaN(out[0][1]) {
		t.Errorf("the new session was warm: %v", out[0])
	}
}

// lib/engine/microstructure.ts's samples: heavy selling into a bid that
// held flags an absorption once six windows have warmed the average up;
// the price trading three rows through it flags none.
func TestAbsorption(t *testing.T) {
	run := func(last float64) []Event {
		d := Absorber{Opt: DefaultAbsorption}
		for w := range int64(6) {
			for i := range int64(10) {
				d.OnTrade(tr(100+float64(i%2), 1, i%2 == 1, w*10_000+i*500), 1)
			}
		}
		for i := range int64(30) {
			d.OnTrade(tr(100, 1, false, 60_000+i*100), 1)
		}
		d.OnTrade(tr(last, 1, last > 100, 69_000), 1)
		return d.OnTrade(tr(last, 1, last > 100, 70_000), 1) // closes the window
	}
	ev := run(101)
	if len(ev) != 1 || !ev[0].Bid || ev[0].Price != 100 || ev[0].Volume != 30 || math.Abs(ev[0].Ratio-3) > 1e-9 || ev[0].Time != 70_000 {
		t.Fatalf("held: %+v", ev)
	}
	if ev := run(97); len(ev) != 0 {
		t.Fatalf("traded through: %+v", ev)
	}
}

// Replayed from history, the detector finds what it found streaming: the
// same events in the same order however the trades were batched.
func TestAbsorptionsReplay(t *testing.T) {
	trades := absTrades()
	want := Absorptions(trades, 1, DefaultAbsorption)
	if len(want) != 9 {
		t.Fatalf("%d events, want the 9 bursts: %+v", len(want), want)
	}
	for range 20 { // map order must not show
		if got := Absorptions(trades, 1, DefaultAbsorption); !reflect.DeepEqual(got, want) {
			t.Fatalf("a second replay differs:\n%+v\n%+v", got, want)
		}
	}
	var d Absorber
	d.Opt = DefaultAbsorption
	var got []Event
	for len(trades) > 0 {
		n := min(len(trades), 37)
		for _, tr := range trades[:n] {
			got = append(got, d.OnTrade(tr, 1)...)
		}
		trades = trades[n:]
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("streamed:\n%+v\nreplayed:\n%+v", got, want)
	}
	for _, e := range want[:2] {
		if e.Bid != (e.Price == 99) || e.Time-e.Start != 10_000 {
			t.Errorf("event %+v", e)
		}
	}
}

// Whatever is cut off after t changes nothing up to t: bars closed by t
// have the same values, and absorptions the same events, whether or not the
// later trades and bars are there.
func TestAsOf(t *testing.T) {
	bars, trades := fixture()
	ats := absTrades()
	run := func(bars []market.Bar, trades []market.Trade) [][]float64 {
		fl := Flows(bars, iv, trades, bars[40].T)
		out := NewOut(len(bars), 3+5+4+2)
		CVD(bars, fl, 6, 0.1, out[0:3])
		SessionVWAP(bars, fl, UTC, iv, out[3:8])
		BigTrades(bars, fl, UTC, iv, 2, out[8:12])
		VolZ(bars, 20, 3, 0, out[12:14])
		return out
	}
	full := run(bars, trades)
	fullEv := Absorptions(ats, 1, DefaultAbsorption)
	for _, cut := range []int{41, 100, 299, 301, 312, 360, 361, 500, 507, 700} {
		at := bars[cut].T // bars before cut are closed by it
		kept := trades[:sort.Search(len(trades), func(i int) bool { return trades[i].T >= at })]
		got := run(bars[:cut], kept)
		for p := range got {
			for i := range got[p] {
				if g, w := got[p][i], full[p][i]; g != w && !(math.IsNaN(g) && math.IsNaN(w)) {
					t.Fatalf("cut at bar %d: plot %d bar %d is %v, whole is %v", cut, p, i, g, w)
				}
			}
		}
		akept := ats[:sort.Search(len(ats), func(i int) bool { return ats[i].T >= at })]
		var want []Event
		for _, e := range fullEv {
			if j := sort.Search(len(ats), func(i int) bool { return ats[i].T >= e.Time }); ats[j].T < at {
				want = append(want, e)
			}
		}
		if got := Absorptions(akept, 1, DefaultAbsorption); !reflect.DeepEqual(got, want) {
			t.Fatalf("cut at %d: absorptions %+v, want %+v", at, got, want)
		}
	}
}

func TestPrimitives(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Primitives() {
		if seen[p.Name] || p.Name == "" || p.Knowable == "" || p.Notes == "" {
			t.Errorf("primitive %+v: duplicate or missing a field", p)
		}
		seen[p.Name] = true
		if !slices.Contains([]string{KindLevel, KindEvent, KindOrderFlow, KindContext}, p.Kind) {
			t.Errorf("%s has kind %q", p.Name, p.Kind)
		}
	}
	defaults := map[string]float64{"big_trade/ratio": BigTradeRatio, "absorption/window_ms": 10_000, "absorption/min_ratio": 1,
		"absorption/min_share": 0.5, "absorption/slack": 1, "absorption/warmup": 6, "cvd/window": 60, "volume_zscore/window": 20,
		"volume_zscore/threshold": 3, "ema/period": 12, "sma/period": 5, "swing/k": 3, "profile/value_area": 0.7}
	n := 0
	for _, p := range Primitives() {
		for _, a := range p.Params {
			if want, ok := defaults[p.Name+"/"+a.Name]; !ok || a.Default != want {
				t.Errorf("%s %s defaults to %v", p.Name, a.Name, a.Default)
			}
			n++
		}
	}
	if n != len(defaults) {
		t.Errorf("%d parameters listed, %d expected", n, len(defaults))
	}
	Primitives()[0].Name = "changed"
	if Primitives()[0].Name == "changed" {
		t.Error("the list is shared")
	}
}
