package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"candle/market"
)

// The order flow kinds' values on fixed synthetic trades, as digests: the
// chart draws these numbers, so a change to how they are worked out, or to
// where they are worked out, must not move them.

const goldenStart = 1_704_067_200_000 + 18*3_600_000 // 2024-01-01 18:00 UTC: the first day is half over

// goldenData is 2.5 UTC days of 5-minute bars and a few thousand trades:
// a gap of an hour in both, and a stretch of bars with no trade in them.
func goldenData() (bars []market.Bar, trades []market.Trade) {
	const iv = 300_000
	r := rand.New(rand.NewPCG(7, 11))
	price := 80000.0
	id := int64(1)
	for i := range 720 {
		if i >= 300 && i < 312 {
			continue // the gap
		}
		t0 := goldenStart + int64(i)*iv
		b := market.Bar{T: t0, O: price, L: price, H: price}
		n := 3 + r.IntN(10)
		if i >= 500 && i < 506 {
			n = 0 // bars with no trade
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
			buy := r.Float64() < 0.5+0.2*math.Sin(float64(i)/40)
			trades = append(trades, market.Trade{ID: id, T: t, Price: price, Qty: qty, Buy: buy})
			id++
			b.H, b.L = max(b.H, price), min(b.L, price)
			b.V += qty
		}
		b.C = price
		bars = append(bars, b)
	}
	return bars, trades
}

// digest sums each plot up: its values' count and a hash of them to 7
// significant digits: the VWAP bands subtract two large numbers, and a fused
// multiply-add on arm64 moves their last digits.
func digest(out [][]float64) string {
	var parts []string
	for _, o := range out {
		h, n := fnv.New64a(), 0
		for _, v := range o {
			if math.IsNaN(v) {
				h.Write([]byte("n,"))
				continue
			}
			n++
			fmt.Fprintf(h, "%.7g,", v)
		}
		parts = append(parts, fmt.Sprintf("%d/%d:%016x", n, len(o), h.Sum64()))
	}
	return strings.Join(parts, " ")
}

func TestOrderFlowGolden(t *testing.T) {
	bars, trades := goldenData()
	for _, c := range []struct {
		name, key, interval string
		params              []float64
		holeBar             int // the bar from which a dropped stream's trades are missing, 0 for none
		want                string
	}{
		{"cvd", "cvd", "5m", []float64{60}, 0, "668/708:b07e1be0a719a5e5 7/708:d6b5435897734c0f 9/708:a6d68110dea9e729"},
		{"cvd short window", "cvd", "5m", []float64{6}, 0, "668/708:b07e1be0a719a5e5 45/708:3b3d15742031be2b 38/708:c3c6340f80eb92d9"},
		{"cvd no divergence", "cvd", "5m", []float64{0}, 0, "668/708:b07e1be0a719a5e5 0/708:3dbb8d66aab20e25 0/708:3dbb8d66aab20e25"},
		{"cvd hole", "cvd", "5m", []float64{20}, 600, "560/708:edb01421636d4317 17/708:c2d4951890313d6d 20/708:c64c4bcb8da625dc"},
		{"svwap", "svwap", "5m", nil, 0, "636/708:be912aba6faea02e 636/708:a2129f0cdc296562 636/708:5623f7cbc02d2773 636/708:3fe6ba7f23172393 636/708:f6cbb73e67b23cdc"},
		{"svwap hole", "svwap", "5m", nil, 400, "328/708:d227514058ddbdd2 328/708:af291df0042b9e79 328/708:44e407c68f611fc9 328/708:44b98aeacffdeb57 328/708:f0c2b09649c6c76d"},
		{"bigtrades", "bigtrades", "5m", []float64{5}, 0, "59/708:67e5ceb949bd4cdd 51/708:c0012dc32e2d6ee6 59/708:575f35a5dc348eaf 51/708:8ec1ebcd3b5a4f6d"},
		{"bigtrades 2x", "bigtrades", "5m", []float64{2}, 0, "172/708:83bdbd6d29915342 168/708:f0d059207f5ecbef 172/708:315f25fb453282e4 168/708:5f7bf68fcc2fc952"},
		{"cvd daily", "cvd", "1d", []float64{2}, 0, "4/4:95838227d23b40b6 0/4:93cf1b7d456a7e25 0/4:93cf1b7d456a7e25"},
		{"svwap daily", "svwap", "1d", nil, 0, "4/4:be9718669a27f1cb 4/4:4530c5754a7eed8a 4/4:139f6a49aeae6dac 4/4:2f7595ec52eaa81e 4/4:5b725cda4264c77e"},
		{"bigtrades daily", "bigtrades", "1d", []float64{2}, 0, "4/4:b30fbff7c8e482b8 4/4:94e22218f07fc6dd 4/4:d07d63ebadd84289 4/4:6c578496978f3ea0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := testApp()
			a.interval = c.interval
			iv := a.intervalMs()
			use := bars
			if iv >= dayMs { // a bar a day, the trades regrouped
				use = nil
				for _, b := range bars {
					day := b.T - b.T%dayMs
					if n := len(use); n == 0 || use[n-1].T != day {
						use = append(use, market.Bar{T: day, O: b.O, C: b.C, H: b.H, L: b.L})
					}
					last := &use[len(use)-1]
					last.C, last.H, last.L = b.C, max(last.H, b.H), min(last.L, b.L)
				}
			}
			fp := newFootprint(a.gen, 1)
			a.fp = fp
			from := 40 // the first trades came in the middle of the first day
			if iv >= dayMs {
				from = 0
			}
			fp.add(trades, use, iv)
			fp.cover(use[from].T - 1)
			if c.holeBar > 0 {
				fp.openHole(use[c.holeBar].T)
			}
			k, ok := kindOf(c.key)
			if !ok {
				t.Fatalf("no kind %q", c.key)
			}
			p := c.params
			if p == nil {
				p = make([]float64, len(k.params))
			}
			out := make([][]float64, len(k.plots))
			for i := range out {
				out[i] = make([]float64, len(use))
				for j := range out[i] {
					out[i][j] = math.NaN()
				}
			}
			k.live.fill(a, use, p, out)
			if got := digest(out); got != c.want {
				t.Errorf("digest\n got %s\nwant %s", got, c.want)
			}
		})
	}
}

// The volume z-score is worked out from the bars alone.
func TestVolumeZGolden(t *testing.T) {
	bars, _ := goldenData()
	for _, c := range []struct {
		params []float64
		want   string
	}{
		{[]float64{20, 3}, "698/708:139e4e0eb70fe93b 31/708:ab24de8ca472b750"},
		{[]float64{5, 1.5}, "703/708:ae16e816485af1d4 109/708:3d369ff1493ec551"},
	} {
		if got := digest(values(t, "volz", bars, c.params...)); got != c.want {
			t.Errorf("volz %v\n got %s\nwant %s", c.params, got, c.want)
		}
	}
}

// absorptionTrades is 12 minutes of a tape at 1 a row, a trade every 400 ms
// about 100, and every 15th ten-second window a burst of selling into one
// row that holds or of buying into one that holds.
func absorptionTrades() []market.Trade {
	r := rand.New(rand.NewPCG(3, 5))
	var out []market.Trade
	id := int64(1)
	add := func(t int64, price, qty float64, buy bool) {
		out = append(out, market.Trade{ID: id, T: t, Price: price, Qty: qty, Buy: buy})
		id++
	}
	for w := range int64(72) {
		base := goldenStart + w*10_000
		for i := range int64(25) {
			add(base+i*400, 100+float64(r.IntN(3)), 0.5+r.Float64(), r.IntN(2) == 0)
		}
		switch {
		case w%15 == 14: // sellers into the bid at 99, which holds
			for i := range int64(20) {
				add(base+9_000+i*40, 99, 2, false)
			}
			add(base+9_900, 100, 0.1, true)
		case w%15 == 7: // buyers into the offer at 102, which holds
			for i := range int64(20) {
				add(base+9_000+i*40, 102, 2, true)
			}
			add(base+9_900, 101, 0.1, false)
		}
	}
	return out
}

// What the detector finds in the trades as the chart gets them, in the
// batches the stream brings.
func TestAbsorptionGolden(t *testing.T) {
	a := testApp()
	fp := newFootprint(a.gen, 1)
	a.fp = fp
	trades := absorptionTrades()
	for len(trades) > 0 {
		n := min(len(trades), 37)
		a.microTrades(fp, trades[:n])
		trades = trades[n:]
	}
	ev := slices.Clone(fp.micro.events)
	slices.SortFunc(ev, func(x, y microEvent) int {
		if x.time != y.time {
			return int(x.time - y.time)
		}
		return int(x.price - y.price)
	})
	h := fnv.New64a()
	for _, e := range ev {
		fmt.Fprintf(h, "%v,%v,%.7g,%d,%d,%.7g,%.7g;", e.iceberg, e.bid, e.price, e.start, e.time, e.volume, e.ratio)
	}
	got := fmt.Sprintf("%d:%016x", len(ev), h.Sum64())
	if want := "9:004b130a71331769"; got != want {
		t.Errorf("absorptions\n got %s\nwant %s", got, want)
	}
}
