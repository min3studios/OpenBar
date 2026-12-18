package of

import (
	"cmp"
	"math"
	"slices"

	"candle/market"
)

// ValueAreaShare is the share of a profile's volume its value area holds.
const ValueAreaShare = 0.7

// A Row is the trades at one price: Bid is what was sold into the bid (the
// sellers hit it), Ask what was bought at the ask. Price is the row's, its
// lower edge, as the footprint chart labels a row.
type Row struct{ Price, Bid, Ask float64 }

// Vol is the row's volume.
func (r Row) Vol() float64 { return r.Bid + r.Ask }

// RowKey is the number of the row holding price, step high, as the footprint
// chart numbers them.
func RowKey(price, step float64) int64 { return int64(math.Floor(price/step + 1e-9)) }

// Rows sums trades into rows step high, lowest price first: a trade's volume
// goes to the row its price is in, whole. step must be above 0.
func Rows(trades []market.Trade, step float64) []Row {
	if step <= 0 {
		return nil
	}
	by := map[int64]*Row{}
	for _, t := range trades {
		k := RowKey(t.Price, step)
		r := by[k]
		if r == nil {
			r = &Row{Price: float64(k) * step}
			by[k] = r
		}
		if t.Buy {
			r.Ask += t.Qty
		} else {
			r.Bid += t.Qty
		}
	}
	out := make([]Row, 0, len(by))
	for _, r := range by {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b Row) int { return cmp.Compare(a.Price, b.Price) })
	return out
}

// Levels are a profile's point of control (the row with the most volume) and
// its value area's edges: the highest and lowest rows in it, as row prices.
type Levels struct{ POC, VAH, VAL, Volume float64 }

// Area is the point of control and value area of rows, the lowest first and
// step apart (a row with no trades may be missing): the area grows from the
// POC one row at a time, each time by the row next to it, above or below, with
// more volume (the one above on a tie), until it holds share of the volume.
// The POC is the row with the most volume, the lowest of equals. ok is false
// for no volume.
func Area(rows []Row, step, share float64) (l Levels, ok bool) {
	if len(rows) == 0 || step <= 0 {
		return l, false
	}
	vol := map[int64]float64{}
	poc, total := rows[0], 0.0
	lo, hi := RowKey(rows[0].Price, step), RowKey(rows[0].Price, step)
	for _, r := range rows {
		k := RowKey(r.Price, step)
		vol[k] += r.Vol()
		total += r.Vol()
		lo, hi = min(lo, k), max(hi, k)
		if r.Vol() > poc.Vol() {
			poc = r
		}
	}
	if total <= 0 {
		return l, false
	}
	a, b := RowKey(poc.Price, step), RowKey(poc.Price, step)
	held := vol[a]
	for held < share*total && (a > lo || b < hi) {
		up, down := math.Inf(-1), math.Inf(-1) // a side with no row left never wins
		if b < hi {
			up = vol[b+1]
		}
		if a > lo {
			down = vol[a-1]
		}
		if up >= down {
			b++
			held += vol[b]
		} else {
			a--
			held += vol[a]
		}
	}
	return Levels{POC: poc.Price, VAH: float64(b) * step, VAL: float64(a) * step, Volume: total}, true
}

// Profile is the volume profile of the session that opened at day (as
// s.Open gives it) from trades: its rows step high, and their Area at
// ValueAreaShare. Trades of other sessions are left out; it is built from
// the trades themselves, not from bars spread over their range. A profile
// is whole at the session's end, so before then it is the developing one.
func Profile(trades []market.Trade, s Session, day int64, step float64) (Levels, bool) {
	var in []market.Trade
	for _, t := range trades {
		if s.Open(t.T) == day {
			in = append(in, t)
		}
	}
	return Area(Rows(in, step), step, ValueAreaShare)
}
