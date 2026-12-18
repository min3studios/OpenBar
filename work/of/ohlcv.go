package of

import (
	"math"
	"sort"

	"candle/market"
)

// Closes is the bars' closing prices, the source the moving averages run on.
func Closes(bars []market.Bar) []float64 {
	out := make([]float64, len(bars))
	for i, b := range bars {
		out[i] = b.C
	}
	return out
}

// BarAt is the index of the bar holding time t, the one opening at or before
// it and ivMs long, or -1 when none does (before the first, after the last, or
// in a gap). Bars are in time order.
func BarAt(bars []market.Bar, ivMs, t int64) int {
	i := sort.Search(len(bars), func(i int) bool { return bars[i].T > t }) - 1
	if i < 0 || t >= bars[i].T+ivMs {
		return -1
	}
	return i
}

// ClosedBy is how many bars have closed at or by time t: bars[:ClosedBy] is
// all that is known of the bars at t, the bar t falls in still being open.
func ClosedBy(bars []market.Bar, ivMs, t int64) int {
	return sort.Search(len(bars), func(i int) bool { return bars[i].T+ivMs > t })
}

// nans is n NaN values.
func nans(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	return out
}
