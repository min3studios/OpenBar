package snap

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"candle/market"
	"candle/of"
)

// What Build refuses an Input for; the error wraps one of these.
var (
	ErrSide   = errors.New("side is not long or short")
	ErrStop   = errors.New("stop is not on the losing side of the entry")
	ErrTarget = errors.New("target is not on the winning side of the entry")
	ErrNoBars = errors.New("no bars")
	ErrBars   = errors.New("bars are not in time order, one interval apart at least")
	ErrT0     = errors.New("t0 is not inside any bar")
	ErrInput  = errors.New("invalid input")
)

// An IndicatorReq asks for an indicator at its parameters: Shown if it was on
// the chart, LastN to have its last values too. Kinds are the chart's: "ema"
// and "ma" (of the close, one period), "volz" (window, threshold), and
// "vpvr", the visible range's profile, which only has values knowing what
// came after T0 and is kept as hindsight. Parameters left out are the
// primitives' defaults, except a period.
type IndicatorReq struct {
	Kind   string
	Params []float64
	Shown  bool
	LastN  int
}

// A DrawingIn is a drawing as the chart has it, and what it is anchored to:
// Swing the k of a swing high or low its points were put on (0 for none),
// Visible a range taken from what was on screen, neither of which can be
// known not to look ahead by the points alone.
type DrawingIn struct {
	ID      int
	Kind    string
	Pts     []Point
	Swing   int
	Visible bool
}

// Input is everything Build is given, as plain data.
type Input struct {
	ID       string // "" for ID(Symbol, T0)
	Symbol   string
	Venue    string
	Interval string // "5m", for the record
	// IntervalMs is the bars' length; Tick the price step and FpStep the
	// footprint's row height.
	IntervalMs int64
	Tick       float64
	FpStep     float64
	Source     string // where the bars came from, "klines" for ""

	// T0 is the decision time, Unix ms, inside one of Bars.
	T0                  int64
	Side                string // "long" or "short"
	Entry, Stop, Target float64

	// Bars are in time order and may run past T0: what follows is not used.
	// So with Trades, which are the market's aggressor trades in time order.
	// TradesFrom is the time from which every one of them is in (0 for none).
	Bars       []market.Bar
	Trades     []market.Trade
	TradesFrom int64

	Session    of.Session
	Indicators []IndicatorReq
	Drawings   []DrawingIn
	Note       string
	Screenshot string
	PriorBars  int // the bars before the entry bar whose events are listed; 6 for 0
}

// DefaultPriorBars is how far back events are listed.
const DefaultPriorBars = 6

// background is what is computed at every capture, whatever was shown, at
// default parameters: the evidence the explainer matches against.
var background = []IndicatorReq{{Kind: "ema", Params: []float64{33}}, {Kind: "ema", Params: []float64{200}},
	{Kind: "svwap"}, {Kind: "cvd"}, {Kind: "bigtrades"}}

// ID is the id of a snapshot of symbol at t0: its UTC time to the second (the
// millisecond if it has one) and the symbol's letters and digits, so the same
// trade always has the same id and it is safe as a file name.
func ID(symbol string, t0 int64) string {
	var sym strings.Builder
	for _, r := range strings.ToLower(symbol) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			sym.WriteRune(r)
		}
	}
	at := time.UnixMilli(t0).UTC()
	s := "snap_" + at.Format("20060102_150405")
	if ms := t0 % 1000; ms != 0 {
		s += fmt.Sprintf("_%03d", (ms+1000)%1000)
	}
	return s + "_" + sym.String()
}

func cmpOr[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

// Validate is nil for an input Build accepts as far as its bars, position and
// market go, else an error wrapping one of the Err values above.
func (in Input) Validate() error {
	switch {
	case in.Side != "long" && in.Side != "short":
		return fmt.Errorf("%w: %q", ErrSide, in.Side)
	case len(in.Bars) == 0:
		return ErrNoBars
	case in.IntervalMs <= 0 || in.Tick <= 0 || in.FpStep <= 0:
		return fmt.Errorf("%w: interval, tick and footprint step must be above 0", ErrInput)
	case !(in.Entry > 0) || !(in.Stop > 0) || math.IsInf(in.Entry+in.Stop+in.Target, 0) || in.Target < 0 || math.IsNaN(in.Target):
		return fmt.Errorf("%w: entry and stop must be prices above 0", ErrInput)
	}
	long := in.Side == "long"
	if long && in.Stop >= in.Entry || !long && in.Stop <= in.Entry {
		return fmt.Errorf("%w: %s at %v, stop %v", ErrStop, in.Side, in.Entry, in.Stop)
	}
	if in.Target != 0 && (long && in.Target <= in.Entry || !long && in.Target >= in.Entry) {
		return fmt.Errorf("%w: %s at %v, target %v", ErrTarget, in.Side, in.Entry, in.Target)
	}
	for i := 1; i < len(in.Trades); i++ {
		if in.Trades[i].T < in.Trades[i-1].T {
			return fmt.Errorf("%w: trades are not in time order, at %d", ErrInput, i)
		}
	}
	for i := 1; i < len(in.Bars); i++ {
		if in.Bars[i].T < in.Bars[i-1].T+in.IntervalMs {
			return fmt.Errorf("%w: bar %d", ErrBars, i)
		}
	}
	if of.BarAt(in.Bars, in.IntervalMs, in.T0) < 0 {
		return fmt.Errorf("%w: %d", ErrT0, in.T0)
	}
	return nil
}
