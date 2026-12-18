// Command absorbcheck replays one UTC day of Binance trades through the
// absorption detector, at its default thresholds and a small sweep, and
// reports how many events each finds. It answers one question before the
// strategy lab builds on the detector: does it find anything at all?
//
//	go run ./cmd/absorbcheck -symbol BTCUSDT -perp -day 2026-12-15 -tick 0.1
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"candle/market"
	"candle/of"
)

func main() {
	sym := flag.String("symbol", "BTCUSDT", "Binance symbol")
	perp := flag.Bool("perp", true, "USDT-M perpetual (else spot)")
	dayS := flag.String("day", "", "UTC day, YYYY-MM-DD (default: 3 days ago)")
	tick := flag.Float64("tick", 0.1, "price row size")
	show := flag.Int("show", 8, "events to print for the default settings")
	flag.Parse()

	day := time.Now().UTC().AddDate(0, 0, -3).Truncate(24 * time.Hour)
	if *dayS != "" {
		d, err := time.Parse("2006-01-02", *dayS)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bad -day:", err)
			os.Exit(2)
		}
		day = d
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := &http.Client{Timeout: 5 * time.Minute}
	var trades []market.Trade
	collect := func(t market.Trade) { trades = append(trades, t) }
	var err error
	if *perp {
		err = market.Perp{HTTP: c}.DayTrades(ctx, *sym, day.UnixMilli(), collect)
	} else {
		err = market.Binance{HTTP: c}.DayTrades(ctx, *sym, day.UnixMilli(), collect)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "download:", err)
		os.Exit(1)
	}
	fmt.Printf("%s %s %s: %d trades\n\n", *sym, map[bool]string{true: "perp", false: "spot"}[*perp], day.Format("2006-01-02"), len(trades))

	def := of.DefaultAbsorption
	evs := of.Absorptions(trades, *tick, def)
	fmt.Printf("default %+v: %d events\n", def, len(evs))
	for i, e := range evs {
		if i >= *show {
			break
		}
		side := "ask"
		if e.Bid {
			side = "bid"
		}
		fmt.Printf("  %s %s @ %.1f vol %.2f ratio %.1f (%s-%s)\n", time.UnixMilli(e.Time).UTC().Format("15:04:05"), side, e.Price, e.Volume, e.Ratio,
			time.UnixMilli(e.Start).UTC().Format("15:04:05"), time.UnixMilli(e.Time).UTC().Format("15:04:05"))
	}
	fmt.Printf("\nsweep (events found):\n  window  minRatio minShare slack\n")
	for _, w := range []int64{5_000, 10_000, 30_000} {
		for _, r := range []float64{1, 2, 3} {
			for _, s := range []float64{0.5, 0.7} {
				o := def
				o.WindowMs, o.MinRatio, o.MinShare = w, r, s
				fmt.Printf("  %5ds  %7.1f %8.1f %5d  -> %d\n", w/1000, r, s, o.Slack, len(of.Absorptions(trades, *tick, o)))
			}
		}
	}
}
