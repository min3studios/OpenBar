// Ported from https://github.com/zadescoxp/order-flow-screener (Apache-2.0, commit d65197f): lib/engine/microstructure.ts, rewritten in Go and changed.

package of

import (
	"maps"
	"math"
	"slices"

	"candle/market"
)

// absKeep is how many windows the average window is over.
const absKeep = 30

// AbsorptionOptions tune the absorption detector.
type AbsorptionOptions struct {
	WindowMs int64   // the windows the trades are summed in
	MinRatio float64 // a row's volume at least this many average windows' total
	MinShare float64 // and this share of the window's volume on its side
	Slack    int64   // the price may trade this many rows through it
	Warmup   int     // the windows the average needs before any
}

// DefaultAbsorption is Order Flow Screener's settings. Replayed on two
// twenty-minute recordings of BTC's perpetual it found no event, and
// loosened it held no more often than the price did anyway.
var DefaultAbsorption = AbsorptionOptions{WindowMs: 10_000, MinRatio: 1, MinShare: 0.5, Slack: 1, Warmup: 6}

// Event is an absorption found: the side that held (Bid: buyers absorbed
// the selling), at Price, from Start to Time (Unix ms), the Volume traded
// into it, and its Ratio to the average window's.
type Event struct {
	Bid         bool
	Price       float64
	Start, Time int64
	Volume      float64
	Ratio       float64
}

type absWindow struct {
	start               int64
	buy, sell           map[int64]float64 // by row
	buyTotal, sellTotal float64
	high, low, closeRow int64
}

// Absorber finds absorptions in trades as they come, in time order: heavy
// aggressive volume at one price that fails to move the price through it.
// An event is returned by the trade that opens the window after the one it
// is in, so what the newest window holds is not yet found.
type Absorber struct {
	Opt    AbsorptionOptions
	w      *absWindow
	totals []float64
}

// OnTrade counts trade t, rows tick high, and returns the absorptions of the
// window it closes: those selling into a bid first, by price, then those
// buying into an offer.
func (d *Absorber) OnTrade(t market.Trade, tick float64) []Event {
	start := t.T - t.T%d.Opt.WindowMs
	var out []Event
	if d.w != nil && start > d.w.start {
		out = d.close(tick)
		d.w = nil
	}
	if d.w == nil {
		d.w = &absWindow{start: start, buy: map[int64]float64{}, sell: map[int64]float64{}, high: math.MinInt64, low: math.MaxInt64}
	}
	w := d.w
	row := int64(math.Round(t.Price / tick))
	if t.Buy {
		w.buy[row] += t.Qty
		w.buyTotal += t.Qty
	} else {
		w.sell[row] += t.Qty
		w.sellTotal += t.Qty
	}
	w.high, w.low, w.closeRow = max(w.high, row), min(w.low, row), row
	return out
}

func (d *Absorber) close(tick float64) []Event {
	w := d.w
	ready := len(d.totals) >= d.Opt.Warmup
	avg := 0.0
	for _, v := range d.totals {
		avg += v
	}
	if ready {
		avg /= float64(len(d.totals))
	}
	d.totals = append(d.totals, w.buyTotal+w.sellTotal)
	if len(d.totals) > absKeep {
		d.totals = d.totals[1:]
	}
	if !ready || avg <= 0 {
		return nil
	}
	var out []Event
	o := d.Opt
	end := w.start + o.WindowMs
	for _, row := range slices.Sorted(maps.Keys(w.sell)) { // sellers hitting one bid while the price holds at or above it
		v := w.sell[row]
		if v < avg*o.MinRatio || v < w.sellTotal*o.MinShare || w.low < row-o.Slack || w.closeRow < row {
			continue
		}
		out = append(out, Event{Bid: true, Price: float64(row) * tick, Start: w.start, Time: end, Volume: v, Ratio: v / avg})
	}
	for _, row := range slices.Sorted(maps.Keys(w.buy)) { // buyers lifting one offer while it holds at or below it
		v := w.buy[row]
		if v < avg*o.MinRatio || v < w.buyTotal*o.MinShare || w.high > row+o.Slack || w.closeRow > row {
			continue
		}
		out = append(out, Event{Price: float64(row) * tick, Start: w.start, Time: end, Volume: v, Ratio: v / avg})
	}
	return out
}

// Absorptions replays trades, in time order and rows tick high, through a
// fresh Absorber: the events it would have found streaming them one by one.
func Absorptions(trades []market.Trade, tick float64, opt AbsorptionOptions) []Event {
	d := Absorber{Opt: opt}
	var out []Event
	for _, t := range trades {
		out = append(out, d.OnTrade(t, tick)...)
	}
	return out
}
