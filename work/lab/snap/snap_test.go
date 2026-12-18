package snap

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"candle/market"
	"candle/of"
)

func mustBuild(t *testing.T, in Input) Snapshot {
	t.Helper()
	s, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func jsonOf(t *testing.T, s Snapshot) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBuildCore(t *testing.T) {
	in := input()
	s := mustBuild(t, in)
	e := int((t0 - day0) / iv) // the 14:30 bar
	if s.ID != "snap_20261218_143220_btcusdtp" || s.Version != Version || s.T0 != t0 || s.Note != "swept the lows" {
		t.Errorf("header: %+v", s)
	}
	if s.Position.PlacedOnBar != in.Bars[e].T || s.Position.PlacedOnBar != day0+2*dayMs+14*3_600_000+30*60_000 {
		t.Errorf("placed on %d", s.Position.PlacedOnBar)
	}
	if s.Bars != (Bars{From: day0, To: in.Bars[e-1].T, Count: e, Source: "klines"}) {
		t.Errorf("bars = %+v", s.Bars)
	}
	// The shown EMA 33 is the primitive on the closes of the closed bars, and the
	// background has the 200 but not a second 33.
	ema := of.EMA(of.Closes(in.Bars[:e]), 33)
	if len(s.Indicators) != 2 || s.Indicators[0].Kind != "ema" || !s.Indicators[0].Shown || s.Indicators[1].Shown || s.Indicators[1].Params[0] != 200 {
		t.Fatalf("indicators = %+v", s.Indicators)
	}
	got := s.Indicators[0]
	if float64(got.AtT0[0]) != ema[e-1] || got.LastN != 3 || len(got.Last[0]) != 3 || float64(got.Last[0][0]) != ema[e-3] {
		t.Errorf("ema 33 = %+v, want %v", got, ema[e-1])
	}
	if s.Context.Session != (Session{Day: "2026-12-18", DayStart: "utc", Zone: "UTC"}) {
		t.Errorf("session = %+v", s.Context.Session)
	}
	// The session's high and low are those of the bars closed since its open, the
	// prior ones the day before's.
	hi, lo, phi, plo := math.Inf(-1), math.Inf(1), math.Inf(-1), math.Inf(1)
	for i, b := range in.Bars[:e] {
		if i >= 2*288 {
			hi, lo = max(hi, b.H), min(lo, b.L)
		} else if i >= 288 {
			phi, plo = max(phi, b.H), min(plo, b.L)
		}
	}
	if l := s.Context.Levels; float64(l.SessionHigh) != hi || float64(l.SessionLow) != lo ||
		float64(l.PriorHigh) != phi || float64(l.PriorLow) != plo {
		t.Errorf("levels = %+v, want %v %v %v %v", l, hi, lo, phi, plo)
	}
	if !strings.Contains(jsonOf(t, s), `"orderFlow":{"tradesFrom":0,"complete":false,"priorBars":6,"events":[]}`) {
		t.Errorf("order flow of no trades: %s", jsonOf(t, s))
	}
}

// Nothing of the entry bar's own prices, and nothing after it, is used.
func TestBuildIgnoresTheOpenBarAndAfter(t *testing.T) {
	in := input()
	want := jsonOf(t, mustBuild(t, in))
	e := int((t0 - day0) / iv)
	cut, wild := input(), input()
	cut.Bars = cut.Bars[:e+1]
	wild.Bars = append([]market.Bar{}, in.Bars...)
	for i := e; i < len(wild.Bars); i++ {
		wild.Bars[i] = market.Bar{T: wild.Bars[i].T, O: 1, H: 1e9, L: -1e9, C: 7, V: 1e12}
	}
	for name, c := range map[string]Input{"cut at the entry bar": cut, "entry bar and after changed": wild} {
		if got := jsonOf(t, mustBuild(t, c)); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
		}
	}
}

func TestBuildHindsight(t *testing.T) {
	e := int((t0 - day0) / iv)
	bar := func(i int) int64 { return day0 + int64(i)*iv }
	pt := func(ts ...int64) []Point {
		var out []Point
		for _, t := range ts {
			out = append(out, Point{T: t, P: 96400})
		}
		return out
	}
	in := input()
	in.Drawings = []DrawingIn{
		{ID: 1, Kind: "hline", Pts: pt(bar(e - 10))},
		{ID: 2, Kind: "fib", Pts: pt(bar(e-20), t0+1)},
		{ID: 3, Kind: "hline", Pts: pt(t0)},
		{ID: 4, Kind: "vprange", Pts: pt(bar(e - 30)), Visible: true},
		// a swing's confirmation is the close of the k-th bar after it
		{ID: 5, Kind: "hline", Pts: pt(bar(e - 3)), Swing: 2}, // closes with bar e-1, before t0
		{ID: 6, Kind: "hline", Pts: pt(bar(e - 2)), Swing: 2}, // closes with bar e: after t0
		{ID: 7, Kind: "hline", Pts: pt(bar(e-4) + 1234), Swing: 3},
		{ID: 8, Kind: "hline", Pts: pt(bar(e - 2)), Swing: 1}, // closes with bar e-1
	}
	in.Indicators = append(in.Indicators, IndicatorReq{Kind: "vpvr", Shown: true})
	s := mustBuild(t, in)
	want := map[int]bool{1: false, 2: true, 3: false, 4: true, 5: false, 6: true, 7: false, 8: false}
	for _, d := range s.Drawings {
		if d.Hindsight != want[d.ID] {
			t.Errorf("drawing %d hindsight = %v, want %v", d.ID, d.Hindsight, want[d.ID])
		}
	}
	if len(s.Drawings) != len(want) || len(s.Drawings[1].Pts) != 2 {
		t.Errorf("drawings = %+v", s.Drawings)
	}
	if v := s.Indicators[1]; v.Kind != "vpvr" || !v.Hindsight || len(v.AtT0) != 0 || !v.Shown {
		t.Errorf("vpvr = %+v", v)
	}
	if v := s.Indicators[0]; v.Hindsight {
		t.Errorf("ema is hindsight")
	}
}

func TestBuildZoneSession(t *testing.T) {
	z, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skip(err)
	}
	in := input()
	in.Session = of.Session{DayStart: "zone", Zone: z}
	s := mustBuild(t, in)
	if s.Context.Session != (Session{Day: "2026-12-18", DayStart: "zone", Zone: "Asia/Shanghai"}) {
		t.Errorf("session = %+v", s.Context.Session)
	}
	if utc := mustBuild(t, input()); s.Context.Levels == utc.Context.Levels {
		t.Error("another zone's day has the UTC day's levels")
	}
}

func TestBuildRefusesWhatValidateRefuses(t *testing.T) {
	in := input()
	in.Stop = in.Entry + 1
	if _, err := Build(in); !errors.Is(err, ErrStop) {
		t.Errorf("error %v", err)
	}
	for _, r := range []IndicatorReq{{Kind: "rsi"}, {Kind: "ema"}, {Kind: "volz", Params: []float64{1, 3}}} {
		in = input()
		in.Indicators = []IndicatorReq{r}
		if _, err := Build(in); !errors.Is(err, ErrInput) {
			t.Errorf("%+v: error %v", r, err)
		}
	}
	in = input()
	in.ID = "mine"
	if mustBuild(t, in).ID != "mine" {
		t.Error("the id given was not kept")
	}
}
