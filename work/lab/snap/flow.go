package snap

import (
	"math"
	"slices"

	"candle/market"
	"candle/of"
)

// orderFlow is the trades as of T0: where they begin, whether they reach the
// session's open, the entry bar's so far, and the events of the bars before.
func (b *builder) orderFlow() OrderFlow {
	in := b.in
	o := OrderFlow{TradesFrom: in.TradesFrom, Complete: in.TradesFrom > 0 && in.TradesFrom <= in.Session.Open(in.T0),
		PriorBars: cmpOr(in.PriorBars, DefaultPriorBars), Events: b.events()}
	if fl := b.flows[b.entry]; fl != nil {
		rows := of.Rows(b.entryTrades(), in.FpStep)
		o.EntryBar = &EntryBar{Delta: Num(fl.Buy - fl.Sell), POC: Num(math.NaN()), Rows: []Row{}}
		if area, ok := of.Area(rows, in.FpStep, of.ValueAreaShare); ok {
			o.EntryBar.POC = Num(area.POC)
		}
		for _, r := range rows {
			o.EntryBar.Rows = append(o.EntryBar.Rows, Row{Num(r.Price), Num(r.Bid), Num(r.Ask)})
		}
	}
	return o
}

// events are the absorptions that ended and the big trades made from
// PriorBars bars before the entry bar to T0, oldest first. Absorption is
// replayed over the session's trades, so it is the same whatever days more
// the trades reach back; one found by T0 is one whose window ended by it.
func (b *builder) events() []Event {
	in := b.in
	out := []Event{}
	from := in.Bars[b.entry].T - int64(cmpOr(in.PriorBars, DefaultPriorBars))*in.IntervalMs
	open := in.Session.Open(in.T0)
	d := of.Absorber{Opt: of.DefaultAbsorption}
	var found []of.Event
	for _, t := range b.trades {
		if t.T >= open {
			found = append(found, d.OnTrade(t, in.Tick)...)
		}
	}
	if n := len(b.trades); n > 0 && b.trades[n-1].T >= open {
		// a trade of nothing at T0 closes the window the last real one is in, if it has ended
		found = append(found, d.OnTrade(market.Trade{T: in.T0, Price: b.trades[n-1].Price}, in.Tick)...)
	}
	for _, e := range found {
		if e.Time >= from {
			side := "ask"
			if e.Bid {
				side = "bid"
			}
			out = append(out, Event{Kind: "absorption", Side: side, Price: Num(e.Price), Start: e.Start, End: e.Time, Vol: Num(e.Volume), Ratio: Num(e.Ratio)})
		}
	}
	bars := in.Bars[:b.entry+1]
	big := of.NewOut(len(bars), 4)
	of.BigTrades(bars, b.flows, in.Session, in.IntervalMs, of.BigTradeRatio, big)
	for i, fl := range b.flows {
		if fl == nil || bars[i].T < from {
			continue
		}
		for side, t := range [2]market.Trade{fl.BigBuy, fl.BigSell} {
			if !math.IsNaN(big[side][i]) {
				out = append(out, Event{Kind: "bigTrade", Side: [2]string{"buy", "sell"}[side], Price: Num(t.Price), T: t.T, Qty: Num(t.Qty)})
			}
		}
	}
	at := func(e Event) int64 { return max(e.End, e.T) }
	slices.SortStableFunc(out, func(x, y Event) int { return int(at(x) - at(y)) })
	return out
}

// profiles are those known at T0: the prior session's, from its trades, where
// they are all in.
func (b *builder) profiles() (p Profiles) {
	in := b.in
	prior := in.Session.Open(in.Session.Open(in.T0) - 1)
	if in.TradesFrom > 0 && in.TradesFrom <= prior {
		if l, ok := of.Profile(b.trades, in.Session, prior, in.FpStep); ok {
			p.PriorSession = &Profile{POC: Num(l.POC), VAH: Num(l.VAH), VAL: Num(l.VAL)}
		}
	}
	return p
}
