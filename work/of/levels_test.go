package of

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"candle/market"
)

// refSMA and refEMA are the chart's own arithmetic, copied from
// work/indicator.go (sma, smooth, rollingWindow, movingAverage, calcEMA) with
// the closure sources kept, so that EMA and SMA can be held to them to the
// bit. If indicator.go changes, this is what has to be changed with it.
func refSMA(src func(int) float64, i, n int) float64 {
	if n < 1 || i < n-1 {
		return math.NaN()
	}
	s := 0.0
	for j := i - n + 1; j <= i; j++ {
		s += src(j)
	}
	return s / float64(n)
}

func refSmooth(out []float64, src func(int) float64, i, n int, alpha float64, nextSeed *int) float64 {
	v := src(i)
	if math.IsNaN(v) {
		*nextSeed = i + n
		return math.NaN()
	}
	if i > 0 && !math.IsNaN(out[i-1]) {
		return alpha*v + (1-alpha)*out[i-1]
	}
	if i < *nextSeed {
		return math.NaN()
	}
	return refSMA(src, i, n)
}

func refEMA(vals []float64, n int) []float64 {
	out := nans(len(vals))
	alpha := 2 / float64(n+1)
	var seed int
	for i := range vals {
		out[i] = refSmooth(out, func(j int) float64 { return vals[j] }, i, n, alpha, &seed)
	}
	return out
}

func refMA(vals []float64, n int) []float64 {
	dst := nans(len(vals))
	src := func(i int) float64 { return vals[i] }
	from := 0
	for ; from < len(dst) && (n < 1 || from < n-1); from++ {
	}
	if from == len(dst) {
		return dst
	}
	prefix := make([]float64, min(n, len(dst)-from))
	for from < len(dst) {
		base := from / n * n
		end := min(len(dst), base+n)
		right := 0.0
		for i := base; i < end; i++ {
			right += src(i)
			if i >= from {
				prefix[i-from] = right
			}
		}
		left := 0.0
		for i := base + n - 1; i >= from; i-- {
			if i < base+n-1 {
				left += src(i - n + 1)
			}
			if i < end {
				dst[i] = (left + prefix[i-from]) / float64(n)
			}
		}
		from = end
	}
	return dst
}

func sameBits(a, b []float64) int {
	for i := range a {
		if math.Float64bits(a[i]) != math.Float64bits(b[i]) && !(math.IsNaN(a[i]) && math.IsNaN(b[i])) {
			return i
		}
	}
	return -1
}

func TestEMASMAMatchTheChart(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	for _, n := range []int{1, 2, 3, 5, 14, 33, 200, 500} {
		for _, size := range []int{0, 1, n - 1, n, n + 1, 3*n + 7, 1500} {
			if size < 0 {
				continue
			}
			vals := make([]float64, size)
			p := 80000.0
			for i := range vals {
				p += (r.Float64() - 0.5) * 37.3
				vals[i] = p
				if size > 50 && r.IntN(40) == 0 {
					vals[i] = math.NaN()
				}
			}
			if i := sameBits(EMA(vals, n), refEMA(vals, n)); i >= 0 {
				t.Errorf("EMA(%d) of %d values differs at %d: %v, chart %v", n, size, i, EMA(vals, n)[i], refEMA(vals, n)[i])
			}
			if size > 0 {
				if i := sameBits(SMA(vals, n), refMA(vals, n)); i >= 0 {
					t.Errorf("SMA(%d) of %d values differs at %d: %v, chart %v", n, size, i, SMA(vals, n)[i], refMA(vals, n)[i])
				}
			}
		}
	}
	if got := EMA([]float64{1, 2}, 0); !math.IsNaN(got[0]) || !math.IsNaN(SMA([]float64{1, 2}, 0)[1]) {
		t.Error("a period below 1 has values")
	}
}

// A longer series has the same values as its start, which is the as-of
// property of the moving averages.
func TestEMASMAAsOf(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	vals := make([]float64, 600)
	for i := range vals {
		vals[i] = 100 + r.Float64()*10
	}
	for _, n := range []int{3, 33, 200} {
		for _, cut := range []int{n - 1, n, 2*n + 1, 599} {
			if i := sameBits(EMA(vals[:cut], n), EMA(vals, n)[:cut]); i >= 0 {
				t.Errorf("EMA(%d) cut at %d differs at %d", n, cut, i)
			}
			if i := sameBits(SMA(vals[:cut], n), SMA(vals, n)[:cut]); i >= 0 {
				t.Errorf("SMA(%d) cut at %d differs at %d", n, cut, i)
			}
		}
	}
}

func TestBarHelpers(t *testing.T) {
	bars := []market.Bar{{T: 0, C: 1}, {T: 300, C: 2}, {T: 900, C: 3}} // one bar missing
	for _, c := range []struct {
		t        int64
		at, done int
	}{{-1, -1, 0}, {0, 0, 0}, {299, 0, 0}, {300, 1, 1}, {599, 1, 1}, {600, -1, 2}, {899, -1, 2}, {900, 2, 2}, {1199, 2, 2}, {1200, -1, 3}} {
		if at, done := BarAt(bars, 300, c.t), ClosedBy(bars, 300, c.t); at != c.at || done != c.done {
			t.Errorf("t=%d: BarAt %d, ClosedBy %d, want %d, %d", c.t, at, done, c.at, c.done)
		}
	}
	if got := Closes(bars); len(got) != 3 || got[2] != 3 {
		t.Errorf("Closes = %v", got)
	}
}

func hl(t int64, h, l float64) market.Bar { return market.Bar{T: t, O: l, H: h, L: l, C: h} }

func TestSessionHL(t *testing.T) {
	const h = int64(3_600_000)
	// 6-hour bars from 06:00 on day 1 (no data before it), a missing day 3,
	// then day 4 from its open.
	bars := []market.Bar{
		hl(1*dayMs+6*h, 12, 9), hl(1*dayMs+12*h, 15, 10), hl(1*dayMs+18*h, 14, 8),
		hl(2*dayMs, 20, 11), hl(2*dayMs+6*h, 25, 13),
		hl(4*dayMs, 18, 12), hl(4*dayMs+6*h, 17, 5),
	}
	out := NewOut(len(bars), 4)
	SessionHL(bars, UTC, 6*h, out)
	nan := math.NaN()
	want := [][]float64{
		{nan, nan, nan, 20, 25, 18, 18},
		{nan, nan, nan, 11, 11, 12, 5},
		{nan, nan, nan, nan, nan, 25, 25}, // day 1 began part way: no prior for day 2; day 4's is day 2's
		{nan, nan, nan, nan, nan, 11, 11},
	}
	for p := range want {
		for i, w := range want[p] {
			if g := out[p][i]; g != w && !(math.IsNaN(g) && math.IsNaN(w)) {
				t.Errorf("plot %d bar %d is %v, want %v", p, i, g, w)
			}
		}
	}
	// Another zone cuts the day elsewhere.
	zone := Session{DayStart: "zone", Zone: mustZone(t, "Asia/Shanghai")}
	z := NewOut(len(bars), 4)
	SessionHL(bars, zone, 6*h, z)
	if z[0][3] == out[0][3] && z[1][3] == out[1][3] {
		t.Error("the zone's day is the UTC day's")
	}
	// Whole sessions from the first bar.
	whole := NewOut(2, 4)
	SessionHL([]market.Bar{hl(0, 5, 3), hl(6*h, 7, 4)}, UTC, 6*h, whole)
	if whole[0][1] != 7 || whole[1][1] != 3 || !math.IsNaN(whole[2][1]) {
		t.Errorf("whole first session: %v", whole)
	}
}

func TestSwings(t *testing.T) {
	// Highs rise to 14 at bar 3, then fall; lows fall to 4 at bar 6, then rise.
	hs := []float64{10, 11, 12, 14, 12, 11, 9, 10, 11, 12}
	ls := []float64{8, 9, 10, 11, 10, 7, 4, 6, 7, 8}
	bars := make([]market.Bar, len(hs))
	for i := range hs {
		bars[i] = market.Bar{T: int64(i) * 300, H: hs[i], L: ls[i]}
	}
	got := Swings(bars, 2, 300)
	want := []Swing{{Index: 3, T: 900, High: true, Price: 14, Confirmed: 5*300 + 300}, {Index: 6, T: 1800, Price: 4, Confirmed: 8*300 + 300}}
	if len(got) != len(want) {
		t.Fatalf("Swings = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("swing %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// The late confirmation: at 5's close the high is not known, at 6's it is.
	if n := len(ConfirmedBy(got, 5*300+299)); n != 0 {
		t.Errorf("%d swings known before the k-th bar closed", n)
	}
	if n := len(ConfirmedBy(got, 6*300)); n != 1 {
		t.Errorf("%d swings known at its confirmation, want 1", n)
	}
	// As-of: bars cut after t add nothing to the swings known by t.
	for cut := range len(bars) {
		at := int64(cut) * 300
		a, b := ConfirmedBy(Swings(bars[:cut], 2, 300), at), ConfirmedBy(got, at)
		if len(a) != len(b) {
			t.Fatalf("cut at %d: %d swings, whole has %d by then", cut, len(a), len(b))
		}
	}
	// Equal highs are no swing, and k below 1 has none.
	flat := []market.Bar{{H: 1, L: 0}, {T: 1, H: 3, L: 1}, {T: 2, H: 3, L: 1}, {T: 3, H: 1, L: 0}}
	if s := Swings(flat, 1, 1); len(s) != 0 {
		t.Errorf("a flat top is a swing: %+v", s)
	}
	if Swings(bars, 0, 300) != nil {
		t.Error("k = 0 has swings")
	}
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	z, err := time.LoadLocation(name)
	if err != nil {
		t.Skip("no tz database:", err)
	}
	return z
}
