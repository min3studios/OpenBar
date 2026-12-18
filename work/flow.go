// Ported from https://github.com/zadescoxp/order-flow-screener (Apache-2.0, commit d65197f): lib/engine/analytics.ts, lib/engine/alerts.ts, lib/managers/marketDataManager.ts, rewritten in Go and changed.

package main

import (
	"math"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
	"candle/of"
)

// The order flow kinds, worked out from the chart's every trade, which the
// footprint brings in (footprint.go): summed into its bars as they come,
// so a bar's flow is its trades' however they came, streamed, paged back,
// from a day's archive or from the cache. The values are worked out in
// package of.

// flowReach is how far back before the newest bar the trades are brought for
// the order flow kinds, at most: a day's trades are a download of their own,
// today's paged back a thousand at a time.
const flowReach = 2 * dayMs

// The order flow kinds' sessions are the UTC day, however the chart cuts its
// day lines (Chart.BreakZone): Binance's daily bars and the trades' archive
// are the UTC day's, and flowNeed brings the trades back to its start.
var flowSession = of.UTC

// tradeRevs numbers the changes to any chart's trades, so that a revision
// is never one another footprint had.
var tradeRevs atomic.Int64

// tradeFlowKind is an order flow kind: calc works its values out from the
// bars' trades, fl[i] bar i's, nil where they are not all in.
type tradeFlowKind struct {
	session bool // its values run from the start of each UTC day: the trades reach back to it
	calc    func(a *application, bars []market.Bar, fl []*of.BarFlow, p []float64, out [][]float64)
}

func (k tradeFlowKind) wants() liveWant {
	return liveWant{trades: true, history: true, session: k.session}
}

func (k tradeFlowKind) rev(a *application) int64 {
	if a.fp == nil {
		return 0
	}
	return a.fp.rev
}

func (k tradeFlowKind) fill(a *application, bars []market.Bar, p []float64, out [][]float64) {
	fp := a.fp
	if fp == nil {
		return
	}
	iv := a.intervalMs()
	fl := make([]*of.BarFlow, len(bars))
	for i, b := range bars {
		if fp.complete(b.T, iv) {
			if fb := fp.bars[b.T]; fb != nil {
				fl[i] = &fb.BarFlow
			} else {
				fl[i] = &of.BarFlow{} // no trade in it
			}
		}
	}
	k.calc(a, bars, fl, p, out)
}

// status is what the legend says of the kind: why the market cannot have
// it (ok false), or that its trades are coming.
func (k tradeFlowKind) status(a *application) (hint string, ok bool) {
	if _, ok := a.tradesOf(a.symbol); !ok {
		return lang.T("需要逐笔成交：只支持币安现货和永续"), false
	}
	if fp := a.fp; fp == nil || !fp.complete(fp.need.Load(), a.intervalMs()) {
		return lang.T("载入成交中…"), true
	}
	return "", true
}

// A liveStatus is a liveKind that tells what keeps it from drawing: the
// legend shows hint, and the list of indicators greys it out where ok is
// false.
type liveStatus interface {
	status(a *application) (hint string, ok bool)
}

// liveHint is what keeps kind from drawing, "" for nothing, and whether the
// market can have it at all.
func (a *application) liveHint(kind *indKind) (string, bool) {
	if ls, ok := kind.live.(liveStatus); ok {
		return ls.status(a)
	}
	return "", true
}

// liveWant is what a live kind needs streaming for its chart's market.
type liveWant struct {
	trades  bool // its trades, from now on
	history bool // and back to the leftmost bar in sight
	session bool // and the start of that bar's UTC day
	book    bool // its whole order book
	depth   bool // and its columns, for the heatmap
	paired  bool // the trades of the market it is paired with, spot or perpetual
}

// A wanter is a live kind that says what it needs streaming.
type wanter interface{ wants() liveWant }

// wanted is what the shown live kinds of the chart's market need, all of
// them.
func (c *cell) wanted() (w liveWant) {
	for _, ind := range c.indicators {
		k, _ := kindOf(ind.Kind)
		if kw, ok := k.live.(wanter); ok && ind.showsOn(c.interval) {
			x := kw.wants()
			w = liveWant{trades: w.trades || x.trades, history: w.history || x.history, session: w.session || x.session,
				book: w.book || x.book, depth: w.depth || x.depth, paired: w.paired || x.paired}
		}
	}
	return w
}

// flowNeed is how far back the kinds shown need trades: from the newest
// bar, or to the leftmost bar in sight for those with history, to the
// start of its UTC day for those of a session, no further than flowReach
// before the newest bar. math.MaxInt64 while none is shown.
func (a *application) flowNeed() int64 {
	w := a.wanted()
	bars := a.live()
	n := len(bars)
	if !w.trades || n == 0 {
		return math.MaxInt64
	}
	from := n - 1
	if w.history && a.plotW > 0 && !a.replay.active {
		v := a.view
		a.clampView(&v, a.plotW, n)
		from, _ = v.span(a.plotW, n)
	}
	need := max(bars[min(max(from, 0), n-1)].T, bars[n-1].T-flowReach)
	if w.session {
		need -= need % dayMs
	}
	return need
}

// tradesNeed is how far back the chart's trades are brought: for the
// footprint chart, the order flow kinds, or both.
func (a *application) tradesNeed() int64 {
	need := a.flowNeed()
	if a.set.Chart.Type == "footprint" {
		need = min(need, a.fpNeed())
	}
	return need
}

// calcCVD is the cumulative delta over fl, with its divergences over p[0]
// bars (of.CVD).
func calcCVD(a *application, bars []market.Bar, fl []*of.BarFlow, p []float64, out [][]float64) {
	of.CVD(bars, fl, int(p[0]), a.tick(a.symbol), out)
}

// calcSessionVWAP is the VWAP of each UTC day's trades so far and its bands
// (of.SessionVWAP).
func calcSessionVWAP(a *application, bars []market.Bar, fl []*of.BarFlow, _ []float64, out [][]float64) {
	of.SessionVWAP(bars, fl, flowSession, a.intervalMs(), out)
}

// calcBigTrades is each bar's largest trades bought and sold where p[0]
// times the UTC day's average one (of.BigTrades).
func calcBigTrades(a *application, bars []market.Bar, fl []*of.BarFlow, p []float64, out [][]float64) {
	of.BigTrades(bars, fl, flowSession, a.intervalMs(), p[0], out)
}

// paintBigTrades draws the big trades in sight as bubbles at their prices,
// the largest in sight 12 DIPs across in radius, the others by the square
// root of what they were worth.
func paintBigTrades(a *application, cv canvas, ind *indicator, k *indKind, s *series) {
	from, to := max(cv.from, 0), min(cv.to, len(s.out[0])-1)
	most := 0.0
	for i := from; i <= to; i++ {
		most = max(most, nanZero(s.out[2][i]), nanZero(s.out[3][i]))
	}
	if most <= 0 {
		return
	}
	for side := range 2 {
		if ind.plotHidden(k, side) {
			continue
		}
		c := ind.color(k, side)
		for i := from; i <= to; i++ {
			price, worth := s.out[side][i], s.out[side+2][i]
			if math.IsNaN(price) {
				continue
			}
			r := 3 + 9*float32(math.Sqrt(worth/most))
			x, y := cv.x(i), cv.y(price)
			cv.p.Fill(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, c.Alpha(0.35), r)
			cv.p.Border(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, c, cv.px, r)
		}
	}
}

// band is a line the price scale leaves out of its range.
func band(name, color string) plotDef {
	return plotDef{name: name, color: color, style: plotLine, free: true}
}

func nanZero(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return v
}

// calcVolZ is each bar's volume as a z-score against the p[0] bars before it,
// and flagged where it reaches p[1] (of.VolZ).
func calcVolZ(b []market.Bar, _ func(int) float64, p []float64, out [][]float64, from int) {
	of.VolZ(b, int(p[0]), p[1], from, out)
}

func init() {
	indKinds = append(indKinds,
		indKind{key: "cvd", short: "CVD", name: "累计成交量差", alias: "订单流 Cumulative Volume Delta 买卖差 背离 divergence",
			pane: true, decimals: -2, category: "订单流",
			params: []paramDef{pnum("背离窗口", 60, 0, 1000, 1)},
			plots: []plotDef{line("CVD", "#2962ff"), {name: "看涨背离", color: barUp, style: plotMark},
				{name: "看跌背离", color: barDown, style: plotMark}},
			live: tradeFlowKind{calc: calcCVD}},
		indKind{key: "volz", short: "VolZ", name: "成交量异常", alias: "订单流 Volume z-score Z 分数 放量",
			pane: true, decimals: 2, category: "订单流",
			params: []paramDef{pnum("周期", 20, 2, 500, 1), plevel("阈值", 3, 0, 20, 0.5)},
			plots: []plotDef{{name: "Z 分数", color: "#787b86", down: "#787b86", style: plotHist},
				{name: "异常", color: "#ff9800", down: "#ff9800", style: plotHist}},
			calc: calcVolZ},
		indKind{key: "svwap", short: "SVWAP", name: "会话成交量加权均价", alias: "订单流 Session VWAP 标准差 σ",
			decimals: -1, category: "订单流",
			plots: []plotDef{{name: "VWAP", color: "#ff9800", style: plotLine},
				band("+1σ", "#2962ff"), band("-1σ", "#2962ff"), band("+2σ", "#7e57c2"), band("-2σ", "#7e57c2")},
			fill: []int{1, 2}, live: tradeFlowKind{session: true, calc: calcSessionVWAP}},
		indKind{key: "bigtrades", short: "BigTrades", name: "大单成交", alias: "订单流 Big trades 大单 气泡 巨鲸 whale",
			decimals: -1, category: "订单流",
			params: []paramDef{pnum("倍数", of.BigTradeRatio, 1, 100, 0.5)},
			plots: []plotDef{line("买入", "#2962ff"), line("卖出", barDown),
				{name: "买入金额", hidden: true}, {name: "卖出金额", hidden: true}},
			live: tradeFlowKind{session: true, calc: calcBigTrades}, paint: paintBigTrades},
		indKind{key: "obi", short: "OBI", name: "盘口不平衡", alias: "订单流 Order book imbalance 买卖盘 挂单",
			pane: true, decimals: 3, category: "订单流", levels: []float64{0},
			plots: []plotDef{{name: "OBI", color: barUp, down: barDown, style: plotHist}},
			live:  bookKind{calc: calcOBI}},
		indKind{key: "micro", short: "Absorb", name: "吸收与冰山（实验）", alias: "订单流 Absorption iceberg 冰山单 吸收 微观结构 实验",
			category: "订单流", params: []paramDef{{name: "警报", def: 0, kind: paramBool}},
			live: microKind{}, paint: paintMicro},
		indKind{key: "spcvd", short: "SpotPerp", name: "现货 vs 永续 CVD", alias: "订单流 Spot perp CVD 现货 永续 合约 领先",
			pane: true, decimals: -2, category: "订单流",
			plots: []plotDef{line("现货", "#f0b90b"), line("永续", "#2962ff")}, live: spotPerpKind{}},
		indKind{key: "heatmap", short: "Heatmap", name: "挂单热力图", alias: "订单流 Liquidity heatmap Bookmap 挂单 深度",
			category: "订单流", live: bookKind{depth: true, calc: func(*application, []market.Bar, *bookFeed, []float64, [][]float64) {}},
			paint: paintHeatmap, under: true},
	)
}
