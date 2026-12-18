package snap

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"candle/market"
	"candle/of"
)

const (
	iv    = int64(300_000)
	day0  = int64(1_797_379_200_000) // 2026-12-16 00:00 UTC
	dayMs = int64(86_400_000)
	t0    = day0 + 2*dayMs + 14*3_600_000 + 32*60_000 + 20_000 // 2026-12-18 14:32:20 UTC, in the 14:30 bar
)

// bars are three UTC days of 5-minute bars from day0, a random walk.
func bars() []market.Bar {
	r := rand.New(rand.NewPCG(4, 9))
	p := 96000.0
	out := make([]market.Bar, 3*288)
	for i := range out {
		o := p
		p += (r.Float64() - 0.5) * 60
		out[i] = market.Bar{T: day0 + int64(i)*iv, O: o, C: p, H: max(o, p) + r.Float64()*10, L: min(o, p) - r.Float64()*10, V: 50 + r.Float64()*100}
	}
	return out
}

func input() Input {
	return Input{Symbol: "BTCUSDT.P", Venue: "binance-usdm", Interval: "5m", IntervalMs: iv, Tick: 0.1, FpStep: 5,
		T0: t0, Side: "long", Entry: 96422, Stop: 96371.5, Target: 96655, Bars: bars(), Session: of.UTC,
		Indicators: []IndicatorReq{{Kind: "ema", Params: []float64{33}, Shown: true, LastN: 3}}, Note: "swept the lows"}
}

func TestValidate(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(*Input)
		want error
	}{
		{"unknown side", func(in *Input) { in.Side = "flat" }, ErrSide},
		{"long stop above entry", func(in *Input) { in.Stop = in.Entry + 1 }, ErrStop},
		{"long stop at entry", func(in *Input) { in.Stop = in.Entry }, ErrStop},
		{"short stop below entry", func(in *Input) { in.Side, in.Target, in.Stop = "short", 96000, 96400 }, ErrStop},
		{"long target below entry", func(in *Input) { in.Target = in.Entry - 1 }, ErrTarget},
		{"short target above entry", func(in *Input) { in.Side, in.Stop, in.Target = "short", 96500, 96500 }, ErrTarget},
		{"no bars", func(in *Input) { in.Bars = nil }, ErrNoBars},
		{"t0 before the bars", func(in *Input) { in.T0 = day0 - 1 }, ErrT0},
		{"t0 after the bars", func(in *Input) { in.T0 = day0 + 3*dayMs }, ErrT0},
		{"t0 in a gap", func(in *Input) { in.Bars = append(in.Bars[:100:100], in.Bars[102:]...); in.T0 = day0 + 100*iv + 5 }, ErrT0},
		{"bars out of order", func(in *Input) { in.Bars[10], in.Bars[11] = in.Bars[11], in.Bars[10] }, ErrBars},
		{"no tick", func(in *Input) { in.Tick = 0 }, ErrInput},
		{"NaN entry", func(in *Input) { in.Entry = math.NaN() }, ErrInput},
	} {
		in := input()
		c.edit(&in)
		if err := in.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%s: error %v, want %v", c.name, err, c.want)
		}
	}
	// A short with its stop above and a long with no target are fine.
	in := input()
	in.Side, in.Stop, in.Target = "short", 96500, 0
	if err := in.Validate(); err != nil {
		t.Errorf("short: %v", err)
	}
}

func TestIDAndNum(t *testing.T) {
	if a, b := ID("BTCUSDT.P", t0), ID("BTCUSDT.P", t0); a != b || a != "snap_20261218_143220_btcusdtp" {
		t.Errorf("ID = %q", a)
	}
	if id := ID("../ETH/USDT", t0+7); id != "snap_20261218_143220_007_ethusdt" || strings.ContainsAny(id, "./\\") {
		t.Errorf("ID = %q", id)
	}
	b, _ := json.Marshal([]Num{Num(math.NaN()), Num(math.Inf(1)), 96388.4000000001, -0.0, 1e-9, 12})
	if string(b) != `[null,null,96388.4,0,0,12]` {
		t.Errorf("Num JSON = %s", b)
	}
	var back []Num
	if err := json.Unmarshal([]byte(`[null,1.5]`), &back); err != nil || !math.IsNaN(float64(back[0])) || back[1] != 1.5 {
		t.Errorf("Num back = %v, %v", back, err)
	}
}
