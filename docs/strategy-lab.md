# Visual strategy lab for Flow

Status: plan, adjusted 18 Dec 2026 against `main` after the data-source cleanup. Not implemented yet.

Dec 18, 2026 · @Swimming

## What changed from the original and why

The original handoff was a generic product brief that could sit on top of any charting app. Flow already ships most of the plumbing, and the parts that matter most for how you trade (order flow) were missing. The rewrite keeps the original’s good rules and replaces the rest.

| Original | This version | Why |
| --- | --- | --- |
| Suggests TradingView Lightweight Charts, vectorbt, NautilusTrader, Polars | Builds on Flow’s own Go modules: `pine/` backtester, `footprint.go`, `flow.go`, `micro.go`, `mcp.go`, `strategy_live.go` | Flow already has the chart, the trade feed, a no-lookahead backtester and an MCP server. A second stack would duplicate all of it. |
| No order flow at all; OHLCV data only | Order flow is a first-class evidence type: delta, CVD and divergence, big trades, absorption, session VWAP bands, footprint rows | This is how you actually take trades. It also forces the data question: order-flow backtests need trades, not candles. |
| Agent reads the chart, then asks the trader what each drawing means | A deterministic level explainer matches every drawn price, entry, stop and target to candidate levels first. The model only ranks, names and asks about what is left. | Most of “why did I put it here” is checkable arithmetic. Questions should be the last resort. |
| One trade becomes a strategy after a Q&A | One trade becomes two to four candidate readings. Each is scanned over history, and you label 10 to 20 matches to pick and tighten the right one. | One example cannot pin down a rule. Labelling real matches is faster and more accurate than answering questions. |
| A JSON spec, with “agentic script writing” undefined | The typed spec is the source of truth. Agents write new primitives (detectors) and Pine exports, each with a compile and test loop. They never hand-edit a strategy. | It keeps results reproducible while still letting agents extend the vocabulary. |
| Stop and target as “explicit\_rule” placeholders | Stops and targets are rules: beyond the sweep extreme, beyond the absorption price, at the opposite value-area edge, at the 200 EMA | A fixed historical price cannot repeat. The rule behind it can. |
| Lookahead covered in general terms | Specific traps in Flow: VPVR uses the visible range, absorption and iceberg run live only, the order book has no history, swings confirm late | These are the exact places a backtest of your setups would lie. |
| Six phases ending in “strategy discovery” | Five milestones scoped to two of your setups on Binance perpetuals | A smaller first target you can verify by hand. |

Kept from the original: structured capture over screenshots, provenance on every rule (explicit, derived, inferred, unresolved), immutable versioned snapshots, no performance numbers from the model, visible execution assumptions, trade-level audit and overfitting guards.

## The product

You mark a long or short on an Flow chart and press Confirm. Flow freezes what was on the chart at the moment of the entry, works out which levels and order-flow events explain the entry, stop and target, and an agent turns that into a typed setup spec. The spec is scanned over history, you confirm or reject the matches it finds, and the approved version is backtested on trade data by deterministic code.

Goals, in order:

1. **Fidelity:** the approved spec fires where you would have traded and not where you wouldn’t. Measured by your labels on its matches, not by P&L.
2. **Honest backtests:** order-flow conditions are tested on trades, as-of each decision time, with visible fill rules.
3. **Composable parts:** each module does one job behind a small interface, so a new indicator, detector or exchange is a new block, not a rewrite.

Not goals for now: discovering strategies you never traded, optimising parameters, and live auto-trading. Flow’s live bridge (`strategy_live.go`) stays paper-only for anything this lab produces until you arm it yourself.

The first draft was written against upstream OpenBar at commit `b68946d`. This version is checked against Flow’s `main` after these changes, which affect the plan:

- The product is now **Flow** (formerly OpenBar).
- Yahoo, TradingView, Eastmoney, Tencent and the FMP logo CDN are removed. Remaining market data is crypto exchanges, China futures through the user’s own Shinnytech account, Oanda with the user’s token, and biquote. New hosts need an entry in `DATA_SOURCES.md` or CI fails.
- Exchange trading inherited from upstream is disabled and hidden. Flow’s own integration comes later. Everything in the lab is paper-only.

## What Flow already gives us

Flow is a native Go + MyGo desktop app with its Go module in `work/`. Roughly two thirds of the lab exists already; the missing third is capture, the level explainer, the spec and an evaluator that can read order flow.

| Capability | Where | Use in the lab | Gap |
| --- | --- | --- | --- |
| Drawings, including `long`/`short` position tools, `fib`, `avwap`, `vprange`, `hline` | `drawing.go` (`drawing` struct, `drawTools`), `position.go` | The position tool is the capture trigger. Its points are entry, take-profit and stop; its left edge time is the decision time. | No Confirm action. Drawings are only exposed as a count through the API. |
| Indicator instances with parameters | `indicator.go` (`indicator`, `indKind`) | EMA, MA, BOLL, VPVR and so on, with exact parameters and computed series | `/api/state` returns indicator names only, without parameters or values. |
| Trade feed and history | `market/trades.go` (`Trade{ID,T,Price,Qty,Buy}`), `market/archive.go` (`DayTrades`), `footprint_cache.go` | Every aggressor trade for Binance spot and USDⓈ-M perpetuals, paged back or from the daily archive | Binance only. Bybit, Hyperliquid and BloFin have no trade history feed here. The footprint cache keeps only 7 UTC days (`fpCacheDays`), but the MVP wants 60 days of trades, so a new per-day trade store is required (M1). Any new venue’s hosts must be added to `DATA_SOURCES.md` in the same PR. |
| Footprint | `footprint.go` (`fpBar`, `fpRow{Bid,Ask}`, imbalance ratio 3) | Per-bar bid/ask volume by price, delta, POC | Rows are keyed by the chart’s step; the backtest must use the same step. |
| Order-flow indicators | `flow.go`: `cvd` (with divergence), `svwap` (session VWAP ±1σ/2σ), `bigtrades` (5× session average), `volz`, `spcvd` | Evidence types for capture and conditions | `calc` functions take `*application`, so they can’t run headless yet. |
| Absorption and iceberg | `micro.go` (`absorption`, `icebergs`, marked experimental) | Absorption at a level is core to your setups | Runs live only, from when streaming began. The code notes its thresholds found no events in two recordings. M1 starts with a check of the detector (`go run ./cmd/absorbcheck`). **Result, 15 Dec 2026, BTCUSDT.P, 3.3M trades:** the default thresholds (10 s windows, ratio 1, share 0.5) find **1 event in the whole day**. Windows of 5 s find 20 at ratio 1 and 5 at ratio 2; 30 s windows find none. So the defaults cannot support a setup, and the first reference setup must not depend on absorption until thresholds are recalibrated against the user’s own marked entries (the explainer’s check in M2). Big trades, delta and levels carry the first setups. |
| Book-based views | `heatmap.go`, `obi` in `flow.go`, `orderbook.go` | Context while trading | No book history, so anything built on them cannot be backtested without your own recorder. |
| Pine v5/v6 interpreter and `strategy()` backtester | `pine/` (`strategy.go`: `StrategyResult`, `StrategyTrade`, `StrategySignal`) | Next-bar-open fills, stop checked before limit on the same bar, commission, slippage, pyramiding | Pine sources are OHLCV only (`pine.Sources`); no order-flow series. |
| Script hot-reload with diagnostics | `custom.go` writes `_status.json` in the user `indicators/` folder; `cmd/pinecheck`, `cmd/stratcheck` | The compile loop for agent-written scripts | None for Pine. Go primitives need `go test` instead. |
| Strategy Tester, export, live bridge | `strategy_view.go`, `strategy_export.go` (xlsx), `strategy_live.go`, `strategy_runs.go`, `strategy_journal.go` | Report, audit and paper runs for lab strategies, if the evaluator emits the same result types | None, if the contract is reused. |
| Local agent API and MCP server | `agent_api.go` (loopback `127.0.0.1:19836`), `mcp.go` (`chart_state`, `chart_bars`, `footprint`, `derivatives`, `liquidations`, `liquidation_levels`, `gex_report`) | The agent talks to Flow through new MCP tools added the same way (`mcpTools` append in an `init`) | Needs capture, explain, scan and backtest tools. |
| A Claude coach for signals | `signalbot/` (`coach.go`, `scan.go`, `review.go`) | Prior art: a scanner proposes pullbacks, Claude explains them against your own record, you decide over Telegram, outcomes come back each morning | Not wired to the chart; its own notes say six months of ETHUSDC.P 5m found no rule that pays, only filters for bad ones. |
| Exchange trading | `trading/` (inherited clients) | Not used. Disabled in the app until Flow’s own integration exists. The lab only ever produces paper runs. | Flow’s own integration, later. No BloFin client. |

## The core loop

The loop runs from one marked trade to an approved, backtested setup. Steps 1 to 3 and 5 to 7 are deterministic code; only step 4 uses a model.

1. **Mark.** You place a `long` or `short` tool and press Confirm. Decision time t0 is the entry point’s time; the entry bar is the bar containing t0.
2. **Capture.** Flow writes an immutable snapshot of everything shown on the chart, recomputed as-of t0 (section below). Anything that depends on data after t0 is flagged as hindsight, not silently used.
3. **Explain.** The level explainer computes every candidate level and event at t0 from a fixed vocabulary and matches them to your entry, stop, target and each drawn price, within a tolerance in ticks. Output: “your stop is 3 ticks under the sweep low”, “your hline equals the prior session VAL”, “absorption on the bid at 96,410 closed 20s before entry”.
4. **Propose.** The agent reads the snapshot plus the explainer’s matches and writes two to four candidate readings as typed specs. Each rule carries provenance. It asks at most three questions, and only where the readings disagree.
5. **Scan.** Each reading is run over the history window. You see its matches on the chart, flick through them and mark each one yes, no or skip. You can also mark places where you would *not* have traded.
6. **Refine.** Labels pick the reading and tighten thresholds. The agent may propose a new reading that separates your yes from your no matches; the scan repeats until you stop finding wrong matches.
7. **Approve and test.** You approve a spec version. The evaluator backtests it on trades with the stated fill rules and writes results in Flow’s own `StrategyResult` shape, so the Strategy Tester, xlsx export and paper bridge work unchanged.

A setup accumulates examples: confirming another trade under the same setup name adds it to the labelled set, and the next scan has to keep matching it.

## The chart snapshot

The snapshot is plain data, built from Flow’s own structs rather than from pixels, and every value in it is computed from data up to t0. It is exposed as an MCP tool `capture_setup` (and `GET /api/capture` for scripts) and stored as `snapshots/<id>.json` beside `settings.json`.

```json
{
  "id": "snap_20261218_1432_btcp",
  "version": 1,
  "market": {"symbol": "BTCUSDT.P", "venue": "binance-usdm", "interval": "5m", "tick": 0.1, "fpStep": 5},
  "t0": 1766068320000,
  "position": {"side": "long", "entry": 96422.0, "stop": 96371.5, "target": 96655.0, "placedOnBar": 1766068200000},
  "bars": {"from": 1765981800000, "to": 1766067900000, "count": 288, "source": "klines"},
  "indicators": [
    {"kind": "ema", "params": [33], "shown": true, "atT0": [96388.4], "lastN": 20},
    {"kind": "ema", "params": [200], "shown": true, "atT0": [96590.2]},
    {"kind": "svwap", "shown": true, "atT0": [96461.0, 96612.3, 96309.7, 96763.6, 96158.4]},
    {"kind": "cvd", "params": [60], "shown": true, "atT0": [-1834.2, 1, 0]}
  ],
  "drawings": [
    {"id": 41, "kind": "hline", "pts": [{"t": 1766030000000, "p": 96410.0}], "hindsight": false},
    {"id": 42, "kind": "fib", "pts": [{"t": 1766050000000, "p": 96900.0}, {"t": 1766071000000, "p": 96350.0}], "hindsight": true}
  ],
  "orderFlow": {
    "tradesFrom": 1766016000000, "complete": true,
    "entryBar": {"delta": 412.6, "poc": 96415.0, "rows": "…"},
    "priorBars": 6,
    "events": [
      {"kind": "absorption", "side": "bid", "price": 96410.0, "start": 1766068190000, "end": 1766068300000, "vol": 184.2, "ratio": 2.4},
      {"kind": "bigTrade", "side": "buy", "price": 96418.0, "t": 1766068305000, "qty": 41.0}
    ]
  },
  "context": {"session": {"day": "2026-12-18", "dayStart": "utc", "zone": "Africa/Johannesburg"}, "profiles": {"priorSession": {"poc": 96640, "vah": 96910, "val": 96405}},
    "levels": {"sessionHigh": 96480.5, "sessionLow": 96378.0, "priorHigh": 96990.0, "priorLow": 96310.5}},
  "note": "swept the lows, absorbed, back over the 33",
  "screenshot": "snapshots/snap_20261218_1432_btcp.png"
}
```

Rules for building it:

- **As-of t0, always.** Indicators and order-flow kinds are recomputed on bars and trades cut at t0, not read from the live series, because you usually mark trades on past bars with the future visible.
- **The open entry bar.** The bar holding t0 is still open at t0. Its own open, high, low and close are not used: indicators of bar close are read on the last bar closed by t0 (`bars.to`, `bars.count` bars from `bars.from`), and what is known at each trade (session VWAP, big trades, the session's high and low) also takes in the entry bar's trades up to and including t0. The same input cut at t0 or whole gives the same snapshot byte for byte.
- **Shown versus background.** What is on the chart is captured with `shown: true` and is the primary evidence of intent. The explainer also computes a fixed background set (section below) with `shown: false`, used for matching and counterexamples, never promoted to a rule without asking.
- **Hindsight flags.** A drawing with any point after t0 (the fib above), a VPVR over the visible range, or a swing that only confirmed after t0 (a swing is known at the close of the k-th bar after it) gets `hindsight: true`; the chart's side says which drawings sit on a swing or a visible range. It can still explain intent, but the spec must replace it with a rule that is knowable at t0.
- **Order-flow completeness.** `complete` is false when Flow doesn’t hold every trade back to the session start. The capture then fetches the gap from `DayTrades` before the explainer runs.
- **Your note.** The Confirm dialog has one optional text line. A sentence like “swept the lows, absorbed, back over the 33” removes most of the ambiguity before the model sees anything.
- **Screenshot.** `GET /api/snapshot.png` is stored for the audit trail and for the model as a secondary view, never as the source of a number.

## The vocabulary: levels, events and order flow

Every rule in a spec is built from a fixed vocabulary of primitives. Each primitive is a pure function of bars and trades up to a time, lives in one place, and is used by the chart, the explainer, the scanner and the backtest alike, so what you saw is what gets tested.

The first refactor is to move the `calc` functions in `flow.go` and the detectors in `micro.go` into a headless package (for example `work/of`) that takes `[]market.Bar`, `[]market.Trade` and params, with no `*application`. The chart then calls the package, and so does everything else.

| Primitive | Kind | Knowable at | Notes |
| --- | --- | --- | --- |
| EMA(n), SMA(n) | level | bar close | From `indicator.go`; seeded as Flow seeds it. |
| Session VWAP and ±1σ/±2σ | level | each trade | From trades (`svwap`), UTC-day session as `sessionOf` defines it. |
| Anchored VWAP | level | each trade after its anchor | The anchor must be a rule (session open, swing low, sweep bar), not a fixed time. |
| Profile POC, VAH, VAL | level | depends on variant | Prior session (complete at session end), developing session (updates each trade) or fixed range (complete at its end). Built from footprint rows, not from bars spread over their range as `vpvr.go` does. |
| Session high and low, prior session high and low | level | each trade | Basis of liquidity sweeps. |
| Swing high and low (k bars each side) | level | k bars after the swing | The late confirmation is the classic lookahead bug. |
| Fib level of a swing pair | level | when both swings confirm | Only as a reference unless you say it’s part of the setup. |
| Close across, touch within n ticks, reject | event | bar close or trade | Relative to any level above. |
| Liquidity sweep | event | the close that comes back | Trades beyond a level by at least n ticks, then a close back inside within m bars. |
| Absorption | order flow | window end (10 s default) | From `micro.go` thresholds: volume at one price at least `minRatio` of the average window and `minShare` of its side, price held within `slack` rows. Trade-only, so it can be rebuilt from history. |
| Big trade | order flow | the trade | At least 5× the session’s average trade after 50 trades (`bigTradeRatio`, `bigTradeWarmup`). |
| Bar delta, CVD, delta divergence | order flow | bar close | CVD restarts where trades are missing; divergence over a window (`divTicks`, `divShare`). |
| Stacked imbalance | order flow | bar close | n consecutive footprint rows with ask ≥ 3× diagonal bid (`fpImbalance`). New primitive. |
| Volume z-score | context | bar close | `volz`. |
| Session window, trend state (EMA order and slope) | context | bar close | For filters such as “only above the 200 in the NY session”. |

Two things stay out of backtests until there is data for them: anything built on the order book (heatmap, OBI, icebergs) and liquidation feeds (Binance samples at most one per second). Both can still be captured as context and shown to you, marked untestable.

The background set computed at every capture is the whole table at default parameters, plus whatever you have shown at your parameters. A new primitive is added as one file in the package with a table-driven test and a fixture of recorded trades; nothing else changes.

## From one trade to a rule

One marked trade fits many rules, so the system never treats it as a strategy. It treats it as evidence that narrows the space, then uses your labels on real matches to finish the job.

### Step 1: the level explainer (no model)

For each of entry, stop, target and every drawn price, the explainer lists primitives within a tolerance at t0, nearest first. Tolerance defaults to max(3 ticks, 0.1 × ATR(14)). It also lists events that ended within a lookback before t0 (default 3 bars). The output is a table the agent receives as-is:

| Point | Price | Best matches at t0 |
| --- | --- | --- |
| Entry | 96,422.0 | close above EMA(33) on the entry bar; prior session VAL 96,405 + 17; absorption bid 96,410 ended 20 s before |
| Stop | 96,371.5 | sweep low 96,380 − 8.5; session low 96,378 − 6.5 |
| Target | 96,655.0 | prior session POC 96,640 + 15; EMA(200) 96,590; 4.6R |
| hline #41 | 96,410.0 | prior session VAL 96,405; absorption price 96,410 |

This is where most of the “why” comes from, and it’s testable: on a set of trades you have explained yourself, the explainer’s top match should agree with you.

### Step 2: readings (the model)

The agent turns the snapshot, the explainer table and your note into two to four readings. Each reading is a complete spec. For the example above:

- **A, sweep and reclaim:** prior session low swept by ≥ 2 ticks, close back above it and above EMA(33) within 3 bars; stop below the sweep extreme; target prior session POC.
- **B, absorption at value:** absorption on the bid within 3 ticks of prior session VAL, then bar delta > 0; stop below the absorption price; target POC.
- **C, A and B together.**

Each rule carries provenance: *explicit* (you set it: EMA period, the position tool), *derived* (computed from explicit values: the R multiple), *inferred* (the agent’s claim, with the explainer row that supports it), *unresolved* (needs you). A reading with an unresolved entry rule can’t be scanned, and one with an unresolved exit (like the target in the spec below) can’t be backtested.

The agent asks a question only when the readings disagree in a way a scan won’t settle, for example whether the target is the POC or a fixed 2R. It never asks what the snapshot already answers.

### Step 3: scan and label

Each reading is run over the history window and its matches are listed with a small chart for each. Most disambiguation happens here: if A fires on every bounce off a session low including the ones with no absorption, and you mark those no, the evidence says B or C. Labels are stored per setup with the snapshot id, so they also become the regression test for every later spec version.

Aim for 10 to 20 labels per round. Positive examples alone teach nothing about what to avoid, so the matches you reject matter as much as the ones you accept.

### Guarding against fooling yourself

- Labelling is done on matches before you see outcomes. The match list hides P&L until the round is closed.
- Thresholds the agent tightens from labels are checked on matches you haven’t labelled yet, not only the ones it learned from.
- The setup keeps its labelled set across versions. A new version that stops firing on an old “yes” is flagged.

## Spec, scripts and the compile loop

The typed spec is the single source of truth for a setup. Agents write code in two well-fenced places, and every piece of code has to compile and pass tests before anything uses it.

### The spec

A spec references primitives by name and parameter only. It holds no code, so it can be validated, diffed between versions and evaluated the same way everywhere.

```json
{
  "setup": "absorption-at-value", "version": 3, "fromSnapshots": ["snap_20261218_1432_btcp"],
  "market": {"symbols": ["BTCUSDT.P", "ETHUSDT.P"], "interval": "5m", "fpStep": "auto"},
  "side": "long",
  "context": [
    {"rule": "session_window", "utc": ["13:30", "20:00"], "prov": "inferred"}
  ],
  "setupWhen": [
    {"rule": "near", "a": "absorption(side=bid)", "b": "profile(prior_session).val", "ticks": 60, "within": "3 bars", "prov": "inferred"}
  ],
  "triggerWhen": [
    {"rule": "gt", "a": "bar.delta", "b": 0, "prov": "inferred"},
    {"rule": "close_above", "a": "ema(33)", "prov": "explicit"}
  ],
  "entry": {"type": "next_open"},
  "stop": {"type": "below", "ref": "setup.absorption.price", "ticks": 20, "prov": "inferred"},
  "target": {"type": "at", "ref": "profile(prior_session).poc", "fallbackR": 2, "prov": "unresolved"},
  "limits": {"maxPerSession": 2, "minR": 1.5},
  "costs": {"takerBps": 5, "makerBps": 2, "slipTicks": 2, "funding": true}
}
```

Validation rejects a spec that names an unknown primitive, references something not knowable at its evaluation time, leaves a rule unresolved, or has a stop on the wrong side of the entry. It returns the reason; it never fills in a default quietly.

### Where agents write code

1. **New primitives.** When your reason isn’t in the vocabulary (stacked imbalances, a sweep of an equal-highs cluster), the agent writes it as a Go function in the primitives package with a table-driven test and a recorded-trades fixture. The loop is `go test ./of` until green, then you review the diff. It becomes usable in specs only after it’s merged.
2. **Pine export.** An approved spec whose rules are all OHLCV-based can be compiled to a Pine `strategy()` script for sharing. The agent drops it into the user `indicators/` folder, reads `_status.json` for parse and runtime errors, and checks it with `go run ./cmd/pinecheck`. The generated script is an output, never edited by hand; changes go to the spec and the script is regenerated.

Agents don’t hand-edit an evaluated strategy. Every result you see comes from a spec version and an engine version that can be re-run.

### Why not Pine as the engine

Flow’s Pine interpreter only sees `close, open, high, low, hl2, hlc3, ohlc4, hlcc4, volume`, and its fills are bar-based. Adding order-flow builtins (`of.delta`, `of.absorption(...)`) is possible but drags footprint state into the interpreter and still leaves fills at bar resolution. A small Go evaluator that reads the primitives package directly is simpler, and it can emit `pine.StrategyResult`, `StrategyTrade` and `StrategySignal` so the Strategy Tester, `strategy_export.go` and the paper bridge in `strategy_live.go` work without changes. If you’d rather keep one engine, the Pine route is the fallback; the spec format stays the same either way.

## Backtesting on trades

An order-flow setup can only be tested on the trades it was defined on. Candles are enough for EMA and VWAP context, not for absorption, delta or which of stop and target was hit first.

### Data

- **Source:** Binance USDⓈ-M perpetual and spot aggregate trades. Today from `DayTrades` (the daily archive) and `TradesBefore` paging, cached by `footprint_cache.go`. A month of BTCUSDT.P trades is large, so the cache should store per-day files in a compact columnar form keyed by symbol and day, with a checksum against the archive.
- **Other venues:** Bybit, Hyperliquid and BloFin need trade history adapters behind the same `tradeFeed` interface. Your Rust order-flow tool is the natural recorder for those and for order-book snapshots; it writes the same day files and Flow reads them. Until then, specs are tested on Binance only, and the result says so.
- **Recorded with every run:** venue, symbols, days, trade count, footprint step, and whether any day had gaps. A run on a gapped day is marked, not hidden.

### As-of evaluation

The evaluator replays trades in order and only lets a rule see primitives at the time they become knowable (the “Knowable at” column above). In practice:

- Prior-session profile levels are fixed at the session close; a developing profile updates trade by trade. VPVR over the visible range is never used.
- An absorption event exists from the end of its window, not its start.
- A swing low exists k bars after the low.
- Anchored VWAP starts at an anchor that a rule picked at the time, never at a hand-picked bar.
- Big-trade thresholds use the session’s average up to that trade.

A golden test proves this: running the evaluator on data cut at t and on the full data must give identical decisions up to t.

### Fills

| Order | Fill rule |
| --- | --- |
| Market at bar close (`next_open`) | First trade after the bar close, plus `slipTicks`, taker fee |
| Limit at a level | Filled only once trades print through the limit by at least one tick (touch is not a fill), maker fee |
| Stop loss | First trade at or through the stop, plus slippage, taker fee |
| Target | As a limit order at the target price |
| Stop and target in the same bar | Resolved by trade order. No guessing, because the trades are there. |
| Funding | Applied at each 8-hour settlement the position is open over, from Binance funding history |

This is stricter than Pine’s bar-based fills, which check the stop before the limit within a bar. For OHLCV-only exports, the Pine result is shown next to the trade-resolved one so the difference is visible.

### What a report shows

Flow’s Strategy Tester already shows equity, drawdown and a trade list. The lab adds, per trade: the snapshot-style capture at its entry (the same JSON shape as a manual capture), which rules fired with their values, and the exit reason. A trade from the backtest and a trade you marked by hand look the same, so you can compare them directly.

Headline numbers are trade count, expectancy in R, win rate, profit factor, max drawdown in R and costs paid. With under about 100 trades, the report says the sample is small instead of leading with a win rate.

## Architecture

The lab is six new blocks on top of Flow, each behind one interface, and they all compute from the same primitives package so the chart, the explainer and the backtest can’t disagree.

*Diagram: A capture becomes a spec; one primitives package feeds every step (lab architecture · 8 modules on one primitives package)*

The agent sits outside the core and only touches it through MCP tools. That keeps the model swappable, keeps Flow deterministic, and reuses the loopback server and tool pattern already in `mcp.go`.

| Module | Package | Interface (sketch) |
| --- | --- | --- |
| Primitives | `work/of` (new, extracted from `flow.go`, `micro.go`, indicator calcs) | `Level(name, params).At(t)`, `Events(name, params, from, to)`; pure, no UI types |
| Trade store | `work/market` + cache | `tradeFeed` as today, plus `DayFile(venue, symbol, day)` for recorded venues |
| Capture | `work/lab/capture` | `Capture(cell, positionDrawingID) (Snapshot, error)` |
| Explainer | `work/lab/explain` | `Explain(Snapshot) []Match` |
| Spec | `work/lab/spec` | `Parse`, `Validate(Spec) []Problem`, JSON Schema for the agent |
| Evaluator | `work/lab/eval` | `Scan(Spec, Data) []Match`, `Backtest(Spec, Data, Costs) pine.StrategyResult` |
| Labels and store | `work/lab/store` | snapshots, specs, labels and runs as files beside `settings.json` |

New MCP tools, added in an `init` the way `mcp.go` already documents:

- `capture_setup`: the snapshot for a position drawing, or the newest one.
- `explain_setup`: the explainer’s matches for a snapshot.
- `list_primitives`: the vocabulary with parameters and when each is knowable, so the agent writes only valid specs.
- `validate_spec`, `scan_spec`: problems, or matches with small chart captures.
- `get_labels`, `backtest_spec`: your labels, and a run’s result.

Only `backtest_spec` is slow; it runs as a job and returns a run id. Nothing the agent can call places an order.

## The agent panel

The agent is the user’s own coding CLI (Claude Code, Codex, Grok or similar), started by Flow in a pseudo-terminal inside a side panel. Flow holds no model keys and calls no model API; each user’s existing CLI login does the work.

- **Working directory and MCP.** The CLI starts in the `indicators/` folder (hot-reloaded Pine, `_status.json` diagnostics) and is pointed at Flow’s loopback MCP server, where the lab tools live.
- **Chart-aware context.** The panel attaches the symbol, interval, visible range, selected drawings and a snapshot to the prompt, and “explain this trade” starts from a marked position.
- **Iteration timeline.** Every agent edit or spec version becomes a card with its diff and its backtest numbers, with revert.
- **Guardrails.** A bundled `AGENTS.md` lists what the Pine runtime does not support, `cmd/pinecheck` validates scripts, and nothing the agent can call places an order.
- **Not in M2:** multi-model bake-off, variant lab, overfit badges and strategy cards. They sit on top once M5 results exist.

Windows and macOS are the targets; the pty layer is written per platform (ConPTY on Windows) and is not exercised on Linux development machines.

### Claude Code and sign-in

Claude Code is the first agent the chat panel drives. The design follows Anthropic’s legal and compliance pages for Claude Code:

- **Own binary.** Flow starts the user’s own, unmodified `claude` in print mode (`claude -p --output-format stream-json`). It never bundles, patches or re-distributes it.
- **Anthropic’s own sign-in.** The user signs in with `claude auth login`, which Flow opens in the user’s own terminal window. Flow has no login form of its own and never offers `claude setup-token`. Whether the user is signed in comes from `claude auth status`.
- **No credential handling.** Flow never reads, copies, logs, stores or displays a token, key or credential file, and it neither sets nor strips `ANTHROPIC_*` or `CLAUDE_CODE_*` variables: `claude` inherits the environment unchanged. Flow routes no requests through anyone’s subscription.
- **Contained runs.** Each run passes `--strict-mcp-config` with only Flow’s loopback MCP server, uses `--permission-mode default` (read-only) or `acceptEdits`, never `bypassPermissions`, and removes `Bash` for read-only runs.
- **Names.** No Anthropic or Claude marks in the product name or logo; the UI says “Claude Code” only to name the tool the user already has. The provider picker shows the Claude, OpenAI and OpenCode marks, small and only there, to identify the tool the user already has installed; they are their owners’ property, never part of Flow’s logo, title or name, and they imply no endorsement.
- **Before shipping.** We will ask Anthropic to confirm this design.

**Open question for the owner.** Anthropic’s pages say a product that runs Claude Code on behalf of its users may need Anthropic’s Commercial Terms rather than the consumer terms. We have not resolved whether Flow, which only launches the user’s own installed binary, falls under that. This needs a decision, and ideally Anthropic’s written answer, before Claude Code is enabled in a release.

#### Findings from Anthropic’s pages (checked 2026-12-19)

- Allowed: nothing stops “an end user from signing in to the unmodified Claude Code binary with their own Claude subscription” (code.claude.com legal-and-compliance).
- Not allowed: “third-party developers [may not] offer Claude.ai login into their own applications, or … route requests through Free, Pro, Max, or Ultra plan credentials on behalf of their users”, and developers “may not collect, store, or intermediate Claude.ai credentials or session tokens”.
- Agent SDK: “Unless previously approved, Anthropic does not allow third party developers to offer claude.ai login or rate limits for their products, including agents built on the Claude Agent SDK.” Developers should use API-key authentication.
- Usage Policy: no “services that route requests through consumer subscriptions”.
- Today’s practice: a support article says “Claude Agent SDK, `claude -p`, and third-party app usage still draw from your subscription limits” and that a change was paused. That is tolerated, not permitted, and may change.
- No page covers our exact case: a desktop app that launches the user’s own `claude -p` after the user signed in themselves.
- Naming: “runs Claude Code” in plain text is fine; Anthropic names or logos in our product name or logo are not.

OpenChart and the cancelled charthacker-agent-charts fork use the same route (own `claude auth login`, credentials stay with the CLI) but through the Agent SDK and a pinned `claude` they download from npm. That is closer to the restricted category than Flow’s design, and their doing it is not evidence that it is allowed.

**Decision gate before any public release.**

1. Ask Anthropic (sales, as their legal page says) to confirm the design in writing.
2. Without that, ship the API-key route as the documented default (`ANTHROPIC_API_KEY` in the user’s environment, which `claude` reads itself; `claude auth status` reports it as signed in) and make the signed-out card instruction-only: show `claude auth login` to run in the user’s own terminal, with no in-app sign-in button and no marketing of subscription use.
3. Check Codex and Grok sign-in terms before building their adapters.

## MVP scope and milestones

The MVP proves the loop on two of your own setups, on Binance perpetuals, before anything else is added.

**Scope:** BTCUSDT.P and ETHUSDT.P; 1m, 5m and 15m bars; the last 60 days of trades. Shown objects understood: EMA (any period), session VWAP bands, `avwap`, `vprange`, `hline`, `fib` (reference only), `long`/`short`, CVD, big trades, absorption. Two reference setups:

- **Absorption at value, back to POC:** big trades or absorption at the prior session’s VAL or VAH, delta turns your way, target the POC.
- **Sweep, reclaim, ride:** a sweep of the session or prior-session low or high, a close back across the 33 EMA, target the 200 EMA, stop beyond the sweep extreme.

| Milestone | Delivers | Done when |
| --- | --- | --- |
| M1 Headless primitives | `flow.go` and `micro.go` calcs moved into the primitives package; absorption rebuilt from archived trades; golden as-of test | Chart values are unchanged byte for byte, and cut-data and full-data runs agree up to t |
| M2 Capture, explain and the agent panel | Confirm on the position tool, `capture_setup`, `explain_setup`, snapshot store; the in-app agent panel (see below) so the agent can call them | On 20 trades you’ve annotated yourself, the explainer’s top match agrees with your reason for at least 16 entries, stops and targets each |
| M3 Spec, scan, label | Spec types and validator, evaluator in scan mode, match list on the chart, labels stored per setup | For each reference setup, a spec exists that you accept on at least 80% of 40 scanned matches |
| M4 Agent loop | MCP tools for propose, validate and scan; at most three questions per capture | From a fresh capture with a one-line note, the loop reaches an M3-quality spec in two label rounds or fewer |
| M5 Backtest and paper | Trade-resolved fills, costs and funding; results in `StrategyResult` shape; paper runs through the existing bridge | Same spec, data and engine version give identical results; the Strategy Tester and xlsx export show lab runs |

Out of MVP: other venues, order-book features, parameter sweeps, walk-forward, live arming.

## Risks and open questions

The biggest risk is not engineering: a faithful spec of a setup can still have no edge, and the lab must make that easy to see rather than easy to tune away.

**Risks**

- **The detectors may not be good enough yet.** `micro.go` marks absorption and icebergs experimental and notes they found nothing in two recordings with the current thresholds. M1 should include a check on your own past trades before anything is built on them.
- **A rule can fit your labels and still not pay.** `signalbot/scan.go` records that six months of a pullback setup found filters for bad trades but no rule that made money. Keep the reports in R, show small samples as small, and treat a high win rate on a few dozen trades as noise.
- **Data volume.** Months of perpetual trades for two symbols is large for a desktop app. The cache format and a cap on the history window need deciding in M1.
- **Model drift.** Different model versions can read the same capture differently. Store the model name and prompt version with each reading, and keep the labelled set as the arbiter.

**Decisions**

- **Sessions follow the chart’s own settings.** Flow already has a chart time zone (`Chart.Zone`, any IANA zone, default this machine’s) and a “when a day begins” setting (`Chart.BreakZone`: midnight in the chart’s zone, or midnight UTC as Binance’s daily bars). Today `sessionOf` in `flow.go` hard-codes the UTC day. The primitives package takes a `Session` value (day start rule plus zone) from the chart’s settings and records it in every snapshot (`session` field above) and spec, so a setup is tested with the same day boundaries it was drawn on. Named windows such as “New York open” are `context` rules written in an IANA zone, so daylight saving is handled by the zone, not by a fixed UTC offset.
- **Targets are whatever the user sets.** The position tool’s take-profit price is captured as drawn. The spec’s `target.type` supports `level` (a primitive such as the prior-session POC), `fixedR` (a multiple of the stop distance) and `firstOf` (the nearer of a level and a fixed R). The explainer proposes which one matches the drawn target; the user confirms or sets it. No default is imposed, and a spec with an unresolved target cannot be backtested.
- **Recording other venues and the Telegram coach are deferred.** Binance only for the MVP. Whether Flow records its own trades or reads files from an external recorder, and whether captures feed `signalbot/`, are decided after M3, when there is a working setup to judge against.

**Still open**

- [ ] Which two reference setups ship first, and whether absorption passes the M1 check.
- [ ] How many days of trades to keep by default (the cache size cap).
