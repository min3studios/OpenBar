// Package snap builds the snapshot of a marked trade: what was on the chart
// and what the market showed at the moment of the entry, recomputed from the
// bars and trades up to that time and nothing after it, as plain JSON data.
// It takes plain data (Input) and imports only market and of, so the chart,
// the agent API and tests all build the same snapshot from the same data.
// The format is docs/strategy-lab.md's, "The chart snapshot".
package snap

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
)

// Version is the snapshot format's.
const Version = 1

// Num is a number that is JSON null where it has no value (NaN, infinite),
// and is written to 8 decimals at most, so that a snapshot reads cleanly
// and does not differ by noise in the last bit.
type Num float64

func (n Num) MarshalJSON() ([]byte, error) {
	f := float64(n)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return []byte("null"), nil
	}
	if f = math.Round(f*1e8) / 1e8; f == 0 {
		f = 0 // not -0
	}
	return strconv.AppendFloat(nil, f, 'f', -1, 64), nil
}

func (n *Num) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*n = Num(math.NaN())
		return nil
	}
	var f float64
	err := json.Unmarshal(b, &f)
	*n = Num(f)
	return err
}

// A Snapshot is a marked trade as of its decision time T0.
type Snapshot struct {
	ID         string      `json:"id"`
	Version    int         `json:"version"`
	Market     Market      `json:"market"`
	T0         int64       `json:"t0"`
	Position   Position    `json:"position"`
	Bars       Bars        `json:"bars"`
	Indicators []Indicator `json:"indicators"`
	Drawings   []Drawing   `json:"drawings"`
	OrderFlow  OrderFlow   `json:"orderFlow"`
	Context    Context     `json:"context"`
	Note       string      `json:"note"`
	Screenshot string      `json:"screenshot,omitempty"`
}

// Market is what was charted.
type Market struct {
	Symbol   string  `json:"symbol"`
	Venue    string  `json:"venue"`
	Interval string  `json:"interval"`
	Tick     float64 `json:"tick"`
	FpStep   float64 `json:"fpStep"`
}

// Position is the long or short marked: its prices as drawn, and the bar it
// was placed on, the one holding T0.
type Position struct {
	Side        string  `json:"side"` // "long" or "short"
	Entry       float64 `json:"entry"`
	Stop        float64 `json:"stop"`
	Target      float64 `json:"target,omitempty"` // 0 for none
	PlacedOnBar int64   `json:"placedOnBar"`
}

// Bars is the stretch of bars the snapshot was computed from: Count bars
// closed by T0, the first opening at From and the last at To (both 0 for none). The bar T0
// falls in was still open and is not among them (its trades are, as
// OrderFlow.EntryBar).
type Bars struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Count  int    `json:"count"`
	Source string `json:"source"`
}

// An Indicator is a kind the primitives package has, at its parameters:
// Shown when it was on the chart (the evidence of intent), else computed in
// the background. AtT0 is the value of each of its plots at T0, null where
// it has none, and Last the last LastN closed bars' of each, oldest first.
// Hindsight is a kind that can only be worked out knowing what came after
// T0, left without values.
type Indicator struct {
	Kind      string    `json:"kind"`
	Params    []float64 `json:"params,omitempty"`
	Shown     bool      `json:"shown"`
	AtT0      []Num     `json:"atT0,omitempty"`
	LastN     int       `json:"lastN,omitempty"`
	Last      [][]Num   `json:"last,omitempty"`
	Hindsight bool      `json:"hindsight,omitempty"`
}

// A Point is a price at a time.
type Point struct {
	T int64   `json:"t"`
	P float64 `json:"p"`
}

// A Drawing is what the trader drew. Hindsight is a drawing that used what
// came after T0: a point after it, a range that was the visible one, a swing
// that was not confirmed by then.
type Drawing struct {
	ID        int     `json:"id"`
	Kind      string  `json:"kind"`
	Pts       []Point `json:"pts"`
	Hindsight bool    `json:"hindsight"`
}

// OrderFlow is the trades at T0, from the time TradesFrom that every trade
// is in; Complete when that reaches back to the session's open. EntryBar is
// the entry bar's trades so far, nil where its trades are not all in.
type OrderFlow struct {
	TradesFrom int64     `json:"tradesFrom"`
	Complete   bool      `json:"complete"`
	EntryBar   *EntryBar `json:"entryBar,omitempty"`
	PriorBars  int       `json:"priorBars"`
	Events     []Event   `json:"events"`
}

// EntryBar is the entry bar's trades up to T0: bought less sold, the row
// with the most volume, and every row.
type EntryBar struct {
	Delta Num   `json:"delta"`
	POC   Num   `json:"poc"`
	Rows  []Row `json:"rows"`
}

// Row is the volume at a price: sold into the bid, bought at the ask.
type Row struct {
	P   float64 `json:"p"`
	Bid float64 `json:"bid"`
	Ask float64 `json:"ask"`
}

// An Event is an order flow event within PriorBars bars before the entry bar
// up to T0: an "absorption" ("bid" held buyers' side, "ask" sellers') from
// Start to End, or a "bigTrade" ("buy" or "sell") at T.
type Event struct {
	Kind  string  `json:"kind"`
	Side  string  `json:"side"`
	Price float64 `json:"price"`
	Start int64   `json:"start,omitempty"`
	End   int64   `json:"end,omitempty"`
	Vol   float64 `json:"vol,omitempty"`
	Ratio float64 `json:"ratio,omitempty"`
	T     int64   `json:"t,omitempty"`
	Qty   float64 `json:"qty,omitempty"`
}

// Context is the market around the trade: its session, the prior session's
// profile and the session's highs and lows at T0.
type Context struct {
	Session  Session  `json:"session"`
	Profiles Profiles `json:"profiles"`
	Levels   Levels   `json:"levels"`
}

// Session is how the day was cut, and the day T0 was in.
type Session struct {
	Day      string `json:"day"`      // the date of its open, in Zone
	DayStart string `json:"dayStart"` // "utc" or "zone"
	Zone     string `json:"zone"`
}

// Profiles are the volume profiles known at T0.
type Profiles struct {
	PriorSession *Profile `json:"priorSession,omitempty"` // nil where its trades are not all in
}

// Profile is a profile's point of control and value area edges.
type Profile struct {
	POC float64 `json:"poc"`
	VAH float64 `json:"vah"`
	VAL float64 `json:"val"`
}

// Levels are the session's high and low so far at T0 and the prior session's
// whole.
type Levels struct {
	SessionHigh Num `json:"sessionHigh"`
	SessionLow  Num `json:"sessionLow"`
	PriorHigh   Num `json:"priorHigh"`
	PriorLow    Num `json:"priorLow"`
}
