package of

import (
	"math"

	"candle/market"
)

// EMA is the exponential moving average of src over n values, with weight
// 2/(n+1), as the chart's EMA indicator works it out (ta.ema): the SMA of the
// first n values, then each value weighed in. NaN until there is one, and
// from a NaN in src until n values after it. The value at i is the same
// whether or not later values are given.
func EMA(src []float64, n int) []float64 {
	out := nans(len(src))
	if n < 1 {
		return out
	}
	alpha := 2 / float64(n+1)
	seed := 0
	for i := range src {
		out[i] = smooth(out, src, i, n, alpha, &seed)
	}
	return out
}

// smooth is the chart's step: the SMA of the first n values, then
// alpha*value + (1-alpha)*the one before. Copied from indicator.go, whose
// arithmetic it has to repeat to the bit.
func smooth(out, src []float64, i, n int, alpha float64, nextSeed *int) float64 {
	v := src[i]
	if math.IsNaN(v) {
		*nextSeed = i + n
		return math.NaN()
	}
	if i > 0 && !math.IsNaN(out[i-1]) {
		return alpha*v + (1-alpha)*out[i-1]
	}
	if i < *nextSeed || i < n-1 {
		return math.NaN()
	}
	s := 0.0
	for j := i - n + 1; j <= i; j++ {
		s += src[j]
	}
	return s / float64(n)
}

// SMA is the mean of the last n values of src, NaN before there are n and
// while a NaN is among them. It adds them as the chart's MA indicator does,
// in blocks n long anchored at the first value, so that the two agree to the
// bit and a value does not depend on what follows it.
func SMA(src []float64, n int) []float64 {
	out := nans(len(src))
	if n < 1 {
		return out
	}
	prefix := make([]float64, n)
	for base := 0; base < len(src); base += n {
		end := min(len(src), base+n)
		right := 0.0
		for i := base; i < end; i++ {
			right += src[i]
			prefix[i-base] = right
		}
		left := 0.0
		for i := base + n - 1; i >= max(base, n-1); i-- {
			if i < base+n-1 {
				left += src[i-n+1]
			}
			if i < end {
				out[i] = (left + prefix[i-base]) / float64(n)
			}
		}
	}
	return out
}

// SessionHL is, for each bar, the high and low of its session so far (out[0],
// out[1]: the bar included) and the high and low of the session before it
// (out[2], out[3]), the one with bars just before this one's, which is the
// day before unless the market was shut. Bars are ivMs long, in time order.
//
// A session the bars join part way through, as the first of them may, is
// not known whole: its own values are NaN and so are the next session's prior
// ones. A session's values are known at bar close, its prior session's from
// the start of it.
func SessionHL(bars []market.Bar, s Session, ivMs int64, out [][]float64) {
	var hi, lo, prevHi, prevLo float64
	day, whole := int64(math.MinInt64), false
	for i, b := range bars {
		if d := s.OpenOfBar(b.T, ivMs); d != day {
			prevHi, prevLo = math.NaN(), math.NaN()
			if whole && i > 0 {
				prevHi, prevLo = hi, lo
			}
			day, whole = d, i > 0 || b.T == d
			hi, lo = b.H, b.L
		} else {
			hi, lo = math.Max(hi, b.H), math.Min(lo, b.L)
		}
		out[2][i], out[3][i] = prevHi, prevLo
		if whole {
			out[0][i], out[1][i] = hi, lo
		}
	}
}

// A Swing is a swing high or low: a bar whose high (low) is above (below) the
// k bars on each side of it. It is only known k bars later: Confirmed is the
// close of the k-th bar after it, and a rule that uses it before then looks
// ahead.
type Swing struct {
	Index     int   // of the bar
	T         int64 // the bar's open
	High      bool  // a swing high, else a low
	Price     float64
	Confirmed int64 // when it can be known: Unix ms, a bar close
}

// Swings are the swing highs and lows among bars that k bars on each side
// confirm, ivMs long, by bar and highs before lows: the high (low) must be
// strictly above (below) every one of the k bars before it and after it, so
// a flat top of equal highs is no swing. A bar within k of the last has not
// been confirmed and is not listed: more bars after the last only add swings.
func Swings(bars []market.Bar, k int, ivMs int64) []Swing {
	var out []Swing
	if k < 1 {
		return nil
	}
	for i := k; i < len(bars)-k; i++ {
		high, low := true, true
		for j := i - k; j <= i+k && (high || low); j++ {
			if j == i {
				continue
			}
			high = high && bars[i].H > bars[j].H
			low = low && bars[i].L < bars[j].L
		}
		at := bars[i+k].T + ivMs
		if high {
			out = append(out, Swing{Index: i, T: bars[i].T, High: true, Price: bars[i].H, Confirmed: at})
		}
		if low {
			out = append(out, Swing{Index: i, T: bars[i].T, Price: bars[i].L, Confirmed: at})
		}
	}
	return out
}

// ConfirmedBy are the swings known by time t, in their order.
func ConfirmedBy(swings []Swing, t int64) []Swing {
	var out []Swing
	for _, s := range swings {
		if s.Confirmed <= t {
			out = append(out, s)
		}
	}
	return out
}
