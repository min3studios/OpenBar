// Package of is Flow's order flow and level primitives as plain functions of
// bars and trades: no chart, no settings, no UI. The chart draws them and
// anything that must agree with the chart (an explainer, a scanner, a
// backtest) calls them, so there is one definition of each.
//
// Each is a function of the data up to a time: the value at bar i is the
// same whether or not later bars and trades are given. Trades are the
// aggressor trades of one market, in time order.
package of

import "time"

const dayMs int64 = 86_400_000

// A Session is how the trading day is cut, for what runs from the start of a
// day: the session VWAP, the session's average trade.
type Session struct {
	// DayStart is "utc" (or "") for days beginning at midnight UTC, as
	// Binance's daily bars do, or "zone" for midnight in Zone.
	DayStart string
	Zone     *time.Location // nil is UTC
}

// UTC is the session the chart's order flow kinds use.
var UTC = Session{DayStart: "utc"}

// Open is the open time (Unix ms) of the session holding t.
func (s Session) Open(t int64) int64 {
	if s.DayStart != "zone" || s.Zone == nil || s.Zone == time.UTC {
		return t - ((t%dayMs)+dayMs)%dayMs
	}
	d := time.UnixMilli(t).In(s.Zone)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, s.Zone).UnixMilli()
}

// OpenOfBar is the open time of the session of the bar opening at t, ivMs
// long: for a bar a day long or longer, the bar's own.
func (s Session) OpenOfBar(t, ivMs int64) int64 {
	if ivMs >= dayMs {
		return t
	}
	return s.Open(t)
}
