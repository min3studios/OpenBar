package snap

import (
	"fmt"
	"math"
	"time"

	"candle/market"
	"candle/of"
)

// Build is the snapshot of the trade in: everything in it worked out from
// the bars closed by T0 and the trades up to it, whatever comes after in
// Bars and Trades. The bar T0 falls in is still open: its own open, high, low
// and close are not used, only its trades up to T0, and the indicators of
// bar close are those of the bar before it. So the same trade built from data
// cut at T0 and from all of it gives the same snapshot to the byte.
func Build(in Input) (Snapshot, error) {
	if err := in.Validate(); err != nil {
		return Snapshot{}, err
	}
	iv := in.IntervalMs
	e := of.BarAt(in.Bars, iv, in.T0) // the entry bar
	closed := in.Bars[:e]
	b := builder{in: in, closed: closed}
	s := Snapshot{
		ID: in.ID, Version: Version, T0: in.T0, Note: in.Note, Screenshot: in.Screenshot,
		Market:   Market{Symbol: in.Symbol, Venue: in.Venue, Interval: in.Interval, Tick: in.Tick, FpStep: in.FpStep},
		Position: Position{Side: in.Side, Entry: in.Entry, Stop: in.Stop, Target: in.Target, PlacedOnBar: in.Bars[e].T},
		Bars:     Bars{Count: e, Source: cmpOr(in.Source, "klines")},
	}
	if s.ID == "" {
		s.ID = ID(in.Symbol, in.T0)
	}
	if e > 0 {
		s.Bars.From, s.Bars.To = in.Bars[0].T, closed[e-1].T
	}
	s.Indicators = []Indicator{}
	for _, r := range in.Indicators {
		ind, err := b.indicator(r)
		if err != nil {
			return Snapshot{}, err
		}
		s.Indicators = append(s.Indicators, ind)
	}
	for _, r := range background {
		if !hasIndicator(in.Indicators, r) {
			ind, _ := b.indicator(r)
			s.Indicators = append(s.Indicators, ind)
		}
	}
	s.Drawings = []Drawing{}
	for _, d := range in.Drawings {
		s.Drawings = append(s.Drawings, b.drawing(d))
	}
	open := in.Session.Open(in.T0)
	s.OrderFlow = OrderFlow{TradesFrom: in.TradesFrom, Complete: in.TradesFrom > 0 && in.TradesFrom <= open,
		PriorBars: cmpOr(in.PriorBars, DefaultPriorBars), Events: []Event{}}
	s.Context = Context{Session: sessionOf(in.Session, in.T0), Levels: b.levels()}
	return s, nil
}

// A builder is what the pieces of a snapshot are worked out from: the bars
// closed by T0.
type builder struct {
	in     Input
	closed []market.Bar
}

// kinds are the indicators Build knows, and their parameters' defaults, nil
// for a period that must be given.
var kinds = map[string][]float64{"ema": nil, "ma": nil, "volz": {20, 3}, "vpvr": {}}

func (b *builder) indicator(r IndicatorReq) (Indicator, error) {
	def, ok := kinds[r.Kind]
	if !ok {
		return Indicator{}, fmt.Errorf("%w: unknown indicator %q", ErrInput, r.Kind)
	}
	p := r.Params
	if len(p) == 0 && def != nil {
		p = def
	}
	ind := Indicator{Kind: r.Kind, Params: p, Shown: r.Shown}
	if r.Kind == "vpvr" {
		ind.Hindsight = true
		return ind, nil
	}
	n := len(b.closed)
	var out [][]float64
	switch r.Kind {
	case "ema", "ma":
		if len(p) != 1 || p[0] < 1 {
			return Indicator{}, fmt.Errorf("%w: %s needs one period of at least 1", ErrInput, r.Kind)
		}
		f := of.EMA
		if r.Kind == "ma" {
			f = of.SMA
		}
		out = [][]float64{f(of.Closes(b.closed), int(math.Round(p[0])))}
	case "volz":
		if len(p) != 2 || p[0] < 2 {
			return Indicator{}, fmt.Errorf("%w: volz needs a window of at least 2 and a threshold", ErrInput)
		}
		out = of.NewOut(n, 2)
		of.VolZ(b.closed, int(p[0]), p[1], 0, out)
	}
	for _, plot := range out {
		v := math.NaN()
		if n > 0 {
			v = plot[n-1]
		}
		ind.AtT0 = append(ind.AtT0, Num(v))
		if r.LastN > 0 {
			last := make([]Num, 0, r.LastN)
			for _, x := range plot[max(0, n-r.LastN):] {
				last = append(last, Num(x))
			}
			ind.Last = append(ind.Last, last)
		}
	}
	if r.LastN > 0 {
		ind.LastN = r.LastN
	}
	return ind, nil
}

func hasIndicator(have []IndicatorReq, r IndicatorReq) bool {
	for _, h := range have {
		if h.Kind == r.Kind && len(h.Params) == len(r.Params) {
			same := true
			for i := range h.Params {
				same = same && h.Params[i] == r.Params[i]
			}
			if same {
				return true
			}
		}
	}
	return false
}

// drawing is d with Hindsight set where a point is after T0, where it is a
// visible range, or where it sits on a swing that the k bars after it had not
// confirmed by T0 (from the bar's open: a swing is known at the close of its
// k-th bar after).
func (b *builder) drawing(d DrawingIn) Drawing {
	out := Drawing{ID: d.ID, Kind: d.Kind, Pts: append([]Point{}, d.Pts...), Hindsight: d.Visible}
	for _, p := range d.Pts {
		open := p.T
		if i := of.BarAt(b.in.Bars, b.in.IntervalMs, p.T); i >= 0 {
			open = b.in.Bars[i].T
		}
		if p.T > b.in.T0 || d.Swing > 0 && open+int64(d.Swing+1)*b.in.IntervalMs > b.in.T0 {
			out.Hindsight = true
		}
	}
	return out
}

// sessionOf is the session s cuts t0 into, named by the date of its open.
func sessionOf(s of.Session, t0 int64) Session {
	zone, start := time.UTC, "utc"
	if s.DayStart == "zone" && s.Zone != nil {
		zone, start = s.Zone, "zone"
	}
	return Session{Day: time.UnixMilli(s.Open(t0)).In(zone).Format("2006-01-02"), DayStart: start, Zone: zone.String()}
}

// levels are the session's high and low so far and the prior session's, from
// the closed bars and an entry bar that has no price yet.
func (b *builder) levels() Levels {
	bars := append(append([]market.Bar{}, b.closed...), market.Bar{T: b.in.Bars[len(b.closed)].T, H: math.Inf(-1), L: math.Inf(1)})
	out := of.NewOut(len(bars), 4)
	of.SessionHL(bars, b.in.Session, b.in.IntervalMs, out)
	i := len(bars) - 1
	return Levels{SessionHigh: Num(out[0][i]), SessionLow: Num(out[1][i]), PriorHigh: Num(out[2][i]), PriorLow: Num(out[3][i])}
}
