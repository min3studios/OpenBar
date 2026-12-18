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
	AtSession   = "session end"  // a whole session's value, known when it closes
	AtConfirm   = "k bars after" // a swing, known once k bars have closed beside it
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
		{Name: "ema", Kind: KindLevel, Knowable: AtBarClose,
			Params: []Param{{"period", 12}},
			Notes:  "Exponential moving average of the close, seeded with the SMA of the first period closes as the chart's EMA is."},
		{Name: "sma", Kind: KindLevel, Knowable: AtBarClose,
			Params: []Param{{"period", 5}},
			Notes:  "Mean of the last period closes, summed as the chart's MA is."},
		{Name: "session_high_low", Kind: KindLevel, Knowable: AtBarClose,
			Notes: "The session's high and low so far, and the high and low of the session before it, from the bars; none for a session the bars join part way through. Session.Open says where a session opens."},
		{Name: "swing", Kind: KindLevel, Knowable: AtConfirm,
			Params: []Param{{"k", 3}},
			Notes:  "A bar whose high (low) is strictly above (below) the k bars on each side; its time is that of the k-th bar after it closing, never the bar's own."},
		{Name: "profile", Kind: KindLevel, Knowable: AtSession,
			Params: []Param{{"value_area", ValueAreaShare}},
			Notes:  "POC, VAH and VAL of a session's trades in rows of the footprint's step; the value area grows from the POC by the busier neighbouring row until it holds value_area of the volume. Developing, it is known at each trade; the prior session's is whole at its end."},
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
