package of

import (
	"math"
	"sort"

	"candle/market"
)

// The order flow kinds' settings.
const (
	BigTradeRatio  = 5   // a trade this many times the session's average one is big
	BigTradeWarmup = 50  // and only once the session has had this many trades
	DivTicks       = 2   // a divergence's price moves at least this many ticks
	DivShare       = 0.1 // and its CVD at least this share of the window's volume
)

// BarFlow is a bar's trades summed: bought and sold, how many trades, Σ
// price×qty and Σ price²×qty (for the VWAP), and the largest trade bought
// and sold, the zero Trade for none.
type BarFlow struct {
	Buy, Sell       float64
	N               int
	PQ, P2Q         float64
	BigBuy, BigSell market.Trade
}

// Add sums trade t into the bar.
func (f *BarFlow) Add(t market.Trade) {
	if t.Buy {
		f.Buy += t.Qty
		if t.Qty > f.BigBuy.Qty {
			f.BigBuy = t
		}
	} else {
		f.Sell += t.Qty
		if t.Qty > f.BigSell.Qty {
			f.BigSell = t
		}
	}
	f.N++
	f.PQ += t.Price * t.Qty
	f.P2Q += t.Price * t.Price * t.Qty
}

// Flows sums trades into the bars they fall in, ivMs long. covered is the
// time from which every trade is in trades: a bar opening before it has no
// flow (nil), one after it has, empty if nothing traded. Trades outside the
// bars are left out.
func Flows(bars []market.Bar, ivMs int64, trades []market.Trade, covered int64) []*BarFlow {
	fl := make([]*BarFlow, len(bars))
	for i, b := range bars {
		if b.T >= covered {
			fl[i] = &BarFlow{}
		}
	}
	for _, t := range trades {
		i := sort.Search(len(bars), func(i int) bool { return bars[i].T > t.T }) - 1
		if i >= 0 && t.T < bars[i].T+ivMs && fl[i] != nil {
			fl[i].Add(t)
		}
	}
	return fl
}

// NewOut is n NaN values for each of plots plots, for the functions below to
// write into: they leave NaN where there is no value.
func NewOut(n, plots int) [][]float64 {
	out := make([][]float64, plots)
	for i := range out {
		out[i] = make([]float64, n)
		for j := range out[i] {
			out[i][j] = math.NaN()
		}
	}
	return out
}

// CVD is the cumulative delta, bought less sold, from the first bar whose
// flow is in (fl[i] not nil), starting over after one whose is not; and
// where price and CVD set off opposite ways over window bars, both by
// enough, its value marked bullish (out[1]: price down, CVD up) or bearish
// (out[2]), on the bar the divergence begins. out[0] is the CVD. tick is
// the market's price step.
func CVD(bars []market.Bar, fl []*BarFlow, window int, tick float64, out [][]float64) {
	cum, run := 0.0, 0 // run: bars in a row with their trades in
	last := 0
	for i, b := range fl {
		if b == nil {
			run, last = 0, 0
			continue
		}
		if run == 0 {
			cum = 0
		}
		run++
		cum += b.Buy - b.Sell
		out[0][i] = cum
		if window <= 0 || run <= window {
			continue
		}
		j := i - window
		vol := 0.0
		for _, x := range fl[j+1 : i+1] {
			vol += x.Buy + x.Sell
		}
		d := Divergence(bars[i].C-bars[j].C, out[0][i]-out[0][j], vol, tick)
		if d != 0 && d != last {
			mark := 1
			if d < 0 {
				mark = 2
			}
			out[mark][i] = cum
		}
		last = d
	}
}

// Divergence is 1 where price fell by at least DivTicks while the CVD rose
// by at least DivShare of the volume traded meanwhile, -1 for the other way
// round, else 0.
func Divergence(priceMove, cvdMove, volume, tick float64) int {
	if math.Abs(priceMove) < tick*DivTicks || volume <= 0 || math.Abs(cvdMove) < volume*DivShare {
		return 0
	}
	switch {
	case priceMove < 0 && cvdMove > 0:
		return 1
	case priceMove > 0 && cvdMove < 0:
		return -1
	}
	return 0
}

// SessionVWAP is the VWAP of each session's trades so far, Σpq/Σq, and it
// ±1σ and ±2σ, σ = √(Σp²q/Σq − VWAP²), in out[0] to out[4] as VWAP, +1σ, −1σ,
// +2σ, −2σ: only for a session whose trades are in from its start. ivMs is
// the bars' length.
func SessionVWAP(bars []market.Bar, fl []*BarFlow, s Session, ivMs int64, out [][]float64) {
	var q, pq, p2q float64
	day, ok := int64(math.MinInt64), false
	for i, b := range fl {
		if d := s.OpenOfBar(bars[i].T, ivMs); d != day {
			day, ok = d, bars[i].T == d
			q, pq, p2q = 0, 0, 0
		}
		if ok = ok && b != nil; !ok {
			continue
		}
		q, pq, p2q = q+b.Buy+b.Sell, pq+b.PQ, p2q+b.P2Q
		if q <= 0 {
			continue
		}
		vwap := pq / q
		sd := math.Sqrt(max(0, p2q/q-vwap*vwap))
		out[0][i], out[1][i], out[2][i], out[3][i], out[4][i] = vwap, vwap+sd, vwap-sd, vwap+2*sd, vwap-2*sd
	}
}

// BigTrades is each bar's largest trade bought (out[0], its price; out[2],
// what it was worth) and sold (out[1], out[3]) where it is at least ratio
// times the session's average trade so far, once the session has had
// BigTradeWarmup trades. The session is counted from the first bar of it
// whose flow is in.
func BigTrades(bars []market.Bar, fl []*BarFlow, s Session, ivMs int64, ratio float64, out [][]float64) {
	var q float64
	var n int
	day := int64(math.MinInt64)
	for i, b := range fl {
		if d := s.OpenOfBar(bars[i].T, ivMs); d != day || b == nil {
			day, q, n = d, 0, 0
		}
		if b == nil {
			continue
		}
		q, n = q+b.Buy+b.Sell, n+b.N
		if n < BigTradeWarmup {
			continue
		}
		avg := q / float64(n)
		for side, t := range [2]market.Trade{b.BigBuy, b.BigSell} {
			if t.Qty > 0 && t.Qty >= ratio*avg {
				out[side][i], out[side+2][i] = t.Price, t.Price*t.Qty
			}
		}
	}
}

// VolZ is each bar's volume from bar from on as a z-score against the
// window bars before it, their sample standard deviation, once there are
// min(window, 10) of them; out[1] has it too where it reaches threshold.
// out[0] and out[1] are set from bar from on, NaN where there is none.
func VolZ(bars []market.Bar, window int, threshold float64, from int, out [][]float64) {
	least := max(2, min(window, 10))
	for i := from; i < len(bars); i++ {
		out[0][i], out[1][i] = math.NaN(), math.NaN()
		n := min(i, window)
		if n < least {
			continue
		}
		sum, sq := 0.0, 0.0
		for _, x := range bars[i-n : i] {
			sum, sq = sum+x.V, sq+x.V*x.V
		}
		mean := sum / float64(n)
		sd := math.Sqrt(max(0, (sq-float64(n)*mean*mean)/float64(n-1)))
		z := 0.0
		if sd > 0 {
			z = (bars[i].V - mean) / sd
		}
		out[0][i] = z
		if z >= threshold {
			out[1][i] = z
		}
	}
}
