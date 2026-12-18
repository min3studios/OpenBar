package market

import "time"

// An Instrument is a market OpenBar names itself: "SSE:600795" for an A
// share, "HKEX:00700" for a Hong Kong share, "SHFE:rb" for a China future,
// or a market OANDA or biquote quotes.
type Instrument struct {
	ID     string // "SSE:600795"
	Code   string // what it reads as: "600795"
	Name   string // a company's or a contract's name
	Ticker string // the source's: Eastmoney's secid "1.600795", Shinnytech's symbol
	Alias  string // other names it is found by
	Pinyin string // the pinyin of its Chinese names, a syllable a word: "guo dian dian li"
	Venue  string // where it trades, for the legend: "上交所"
	// Loc and Opens are its exchange's clock and when its day opens there,
	// for the day lines and the 4-hour bars; nil, New York's at 9:30.
	Loc   *time.Location
	Opens time.Duration
	// Night is when a future in China closes at night, from 21:00 the
	// evening before its day, past midnight counted on (25:00 for 1:00); 0,
	// a day session only.
	Night  time.Duration
	Tick   float64 // the smallest price step; 0 unknown
	Rank   int     // its place among the most looked up (Popular), 1 first, 0 none
	Future bool
	// Spot is a market OANDA or biquote quotes as a CFD or a pair: how long
	// its trading day lasts, from Opens on its clock — 23 hours from 18:00 in
	// New York for the CME's metals, index CFDs and energy, 21 from 01:00 in
	// London for Brent, 18 for the LME's metals; 0, not one.
	Spot  time.Duration
	Index bool // an index (上证指数), found by its names as a future is
	FX    bool // a currency pair
}

// InstrumentOf is the market OpenBar names id: a China future, an A share or
// a Hong Kong share, or one of their indices.
func InstrumentOf(id string) (Instrument, bool) {
	if in, ok := cnFutureOf(id); ok {
		return in, true
	}
	return listedOf(id)
}

// newYork tells the sessions apart: a stock's begins at 9:30 there, a CME
// contract's at 18:00 the day before.
var newYork = func() *time.Location {
	l, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return l
}()

// clock is where in's days are told: New York for the US stocks and the
// CME's futures, which leave Loc out.
func (in Instrument) clock() *time.Location {
	if in.Loc != nil {
		return in.Loc
	}
	return newYork
}

// SessionStart is when the session holding t (Unix ms) began: a China
// future's, t its trading day, at its night or its open (cnSessionStart), a
// CFD's when its day opens on its own clock, and another market's when it
// opens on its own clock that day (Shanghai's at 9:30, a currency pair's at
// midnight in London).
func (in Instrument) SessionStart(t int64) int64 {
	if IsCnFuture(in.ID) {
		return in.cnSessionStart(t)
	}
	if in.Spot > 0 {
		loc, opens := in.clock(), in.Opens
		n := time.UnixMilli(t).In(loc)
		s := time.Date(n.Year(), n.Month(), n.Day(), int(opens/time.Hour), int(opens%time.Hour/time.Minute), 0, 0, loc)
		if n.Before(s) {
			s = time.Date(n.Year(), n.Month(), n.Day()-1, int(opens/time.Hour), int(opens%time.Hour/time.Minute), 0, 0, loc)
		}
		return s.UnixMilli()
	}
	if !in.Future {
		loc, opens := newYork, hm(9, 30)
		if in.Loc != nil {
			loc, opens = in.Loc, in.Opens
		}
		n := time.UnixMilli(t).In(loc)
		return time.Date(n.Year(), n.Month(), n.Day(), int(opens/time.Hour), int(opens%time.Hour/time.Minute), 0, 0, loc).UnixMilli()
	}
	n := time.UnixMilli(t).In(newYork)
	s := time.Date(n.Year(), n.Month(), n.Day(), 18, 0, 0, 0, newYork)
	if n.Before(s) {
		s = time.Date(n.Year(), n.Month(), n.Day()-1, 18, 0, 0, 0, newYork)
	}
	return s.UnixMilli()
}
