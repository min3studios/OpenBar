package of

// The kinds of primitive.
const (
	KindLevel     = "level"     // a price: VWAP and its bands
	KindEvent     = "event"     // something that happened at a time and price
	KindOrderFlow = "orderflow" // built from the aggressor trades
	KindContext   = "context"   // a reading of the market that filters rules
)

// When a primitive's value is knowable: the earliest time a rule may use it.
const (
	AtBarClose  = "bar close"
	AtEachTrade = "each trade"
	AtTrade     = "the trade"
	AtWindowEnd = "window end"
)

// Param is a primitive's parameter and its default.
type Param struct {
	Name    string
	Default float64
}

// Primitive says what a primitive is, for what lists them: the vocabulary a
// rule is built from.
type Primitive struct {
	Name     string
	Kind     string
	Params   []Param
	Knowable string // when its value can be used without looking ahead
	Notes    string
}

// Primitives are the vocabulary, the table of docs/strategy-lab.md as far as
// it is built. Each call returns a list of its own.
func Primitives() []Primitive {
	return []Primitive{
		{Name: "session_vwap", Kind: KindLevel, Knowable: AtEachTrade,
			Notes: "VWAP of the session's trades so far and its ±1σ, ±2σ bands; only for a session whose trades are in from its open. Session.Open says where a session opens."},
		{Name: "big_trade", Kind: KindOrderFlow, Knowable: AtTrade,
			Params: []Param{{"ratio", BigTradeRatio}},
			Notes:  "A trade at least ratio times the session's average trade, once the session has had 50 trades (BigTradeWarmup). Per bar, its largest buy and sell."},
		{Name: "cvd", Kind: KindOrderFlow, Knowable: AtBarClose,
			Params: []Param{{"window", 60}},
			Notes:  "Cumulative delta, restarting where trades are missing; a divergence is price and CVD moving opposite ways over window bars by at least 2 ticks and 10% of the volume (DivTicks, DivShare)."},
		{Name: "absorption", Kind: KindOrderFlow, Knowable: AtWindowEnd,
			Params: []Param{{"window_ms", float64(DefaultAbsorption.WindowMs)}, {"min_ratio", DefaultAbsorption.MinRatio},
				{"min_share", DefaultAbsorption.MinShare}, {"slack", float64(DefaultAbsorption.Slack)}, {"warmup", float64(DefaultAbsorption.Warmup)}},
			Notes: "Volume at one price at least min_ratio of the average window and min_share of its side, the price held within slack rows. Trade-only, so it can be replayed from history; experimental."},
		{Name: "volume_zscore", Kind: KindContext, Knowable: AtBarClose,
			Params: []Param{{"window", 20}, {"threshold", 3}},
			Notes:  "A bar's volume against the window bars before it, by their sample standard deviation."},
	}
}
