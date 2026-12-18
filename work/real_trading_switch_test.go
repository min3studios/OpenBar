package main

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"candle/pine"
	"candle/trading"
	"github.com/egoist/mygo/ui"
)

// enableRealTrading turns the inherited exchange-trading feature on for one
// test, so the code stays exercised while the product ships with it off.
func enableRealTrading(t *testing.T) {
	t.Helper()
	old := realTradingEnabled
	realTradingEnabled = true
	t.Cleanup(func() { realTradingEnabled = old })
}

// countingTransport fails every request and counts it, so a test proves
// that no trading request even reached the HTTP layer.
type countingTransport struct{ calls int }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, errors.New("no network in tests")
}

func TestRealTradingIsOffByDefault(t *testing.T) {
	if realTradingEnabled {
		t.Fatal("realTradingEnabled must ship false until our own exchange integration is reviewed")
	}
}

// The Tools menu, the favorites bar and the settings show nothing that trades.
func TestRealTradingEntryPointsAreHidden(t *testing.T) {
	a := testApp()
	tt := newTester(a, true)
	for _, label := range []string{"fav-real-trade", "交易", "真实交易工具栏"} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("%q is on the chart while trading is disabled", label)
		}
	}
	click(t, tt, "工具")
	for _, label := range []string{"真实交易", "交易所 API"} {
		if tt.HasText(label) {
			t.Errorf("Tools menu offers %q while trading is disabled: %v", label, tt.Texts())
		}
	}
	if !tt.HasText("模拟交易") {
		t.Errorf("paper trading left the Tools menu: %v", tt.Texts())
	}
	w, _ := a.favSize()
	if want := 10 + favGrip + float32(len(a.set.FavTools))*(toolBtn+2) + 2; w != want {
		t.Errorf("favorites bar still reserves room for the trade button: %v, want %v", w, want)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	openSettings(t, tt, "交易")
	if tt.HasText("启用下单确认") {
		t.Errorf("settings still offer order confirmations: %v", tt.Texts())
	}
	if !tt.HasText("启用策略信号 Webhook") {
		t.Errorf("signal notifications left the settings: %v", tt.Texts())
	}
}

// Every way in is a no-op: no toolbar, no account window, no armed run, no
// poll or guardian goroutines, and the saved accounts are never read.
func TestRealTradingEntriesAreNoOps(t *testing.T) {
	dir := t.TempDir()
	a := testApp()
	a.file = filepath.Join(dir, "settings.json")
	if err := trading.SaveConfigs(filepath.Join(dir, "trading", "accounts.json"), []trading.Config{{
		ID: "acct", Name: "acct", Default: true, Exchange: trading.Binance, Market: trading.Spot,
		APIKey: "key", Secret: "secret",
	}}); err != nil {
		t.Fatal(err)
	}
	spawned := 0
	a.spawn = func(func()) { spawned++ }
	a.toggleRealTrading()
	a.showRealTradingToolbar()
	a.openTrading()
	a.resumeRealTradingProtection()
	a.startRealPoll()
	a.startRealGuardian()
	if a.realTrade.On || a.trading.Open || spawned != 0 || a.realTrade.pollStop != nil {
		t.Fatalf("a disabled entry did something: on=%v open=%v spawned=%d", a.realTrade.On, a.trading.Open, spawned)
	}
	if a.tradingPath() != "" || a.realJournalPath() != "" {
		t.Fatalf("saved account paths are reachable: %q %q", a.tradingPath(), a.realJournalPath())
	}
	if _, ok := a.defaultTradingProfile(); ok || a.trading.Profiles != nil {
		t.Fatal("the saved accounts were read while trading is disabled")
	}
	a.armAutoTrade()
	if a.autoState().On || a.autoState().Error == "" {
		t.Fatalf("a strategy run armed with trading disabled: %+v", a.autoState())
	}
	if run := (&autoTradeRuntime{}); a.armRun(run) || run.On {
		t.Fatal("armRun armed with trading disabled")
	}
}

// The lowest-level entries refuse before any client exists: zero HTTP calls,
// zero client constructions, and a strategy order hears about the refusal.
func TestRealTradingOrderPathMakesNoRequests(t *testing.T) {
	transport := &countingTransport{}
	a := testApp()
	a.bin.HTTP = &http.Client{Transport: transport}
	made := 0
	a.trading.makeClient = func(trading.Config, *http.Client) (tradingAPI, error) { made++; return nil, nil }
	spawned := 0
	a.spawn = func(func()) { spawned++ }
	s := &a.realTrade
	s.On = true // even a forced-on state cannot reach an exchange
	cfg := trading.Config{ID: "acct", Exchange: trading.Binance, Market: trading.Perpetual, APIKey: "key", Secret: "secret"}
	id := realIdentity{Config: cfg, Symbol: "BTCUSDT"}
	order := trading.OrderRequest{Symbol: "BTCUSDT", Side: "buy", Type: "market", Amount: "0.001"}

	if _, err := a.tradingClient(cfg); err == nil {
		t.Fatal("tradingClient built an authenticated client while disabled")
	}
	a.submitRealAction(realAction{Kind: "entry", Identity: id, Request: order})
	if s.Writing || s.Message == "" {
		t.Fatalf("manual order not refused: writing=%v message=%q", s.Writing, s.Message)
	}
	var autoErr error
	a.submitRealAction(realAction{Kind: "close", Auto: true, Identity: id,
		Position: trading.Position{Symbol: "BTCUSDT", Side: "long", Amount: "0.001"},
		AutoDone: func(err error, _ string) { autoErr = err }})
	if autoErr == nil {
		t.Fatal("a strategy order was not told that it was refused")
	}
	s.Pending = &realAction{Kind: "entry", Identity: id, Request: order}
	a.confirmRealTrade()
	s.AutoPending = &realAction{Kind: "entry", Auto: true, Identity: id, Request: order}
	a.confirmAutoTrade()
	a.refreshRealTrading(true)
	if s.Pending != nil || s.AutoPending != nil || s.Writing || s.Querying {
		t.Fatalf("confirmations left work behind: %+v", s)
	}
	if transport.calls != 0 || made != 0 || spawned != 0 {
		t.Fatalf("trading touched the network: http=%d clients=%d workers=%d", transport.calls, made, spawned)
	}
}

// With a run armed and a fresh signal on the newest closed bar, the bridge
// queues nothing and advances nothing while the switch is off.
func TestAutoBridgeQueuesNothingWhenDisabled(t *testing.T) {
	enableRealTrading(t)
	a, res, f := liveAuto(t)
	at := a.autoState()
	last := closeLastBar(a)
	bars, _ := a.displayBars()
	at.LastBarT = bars[len(bars)-2].T
	res.Signals = []pine.StrategySignal{{Bar: len(bars) - 1, Time: last.T, Kind: "entry", ID: "L", Side: 1,
		Price: last.O, SL: math.NaN(), TP: math.NaN()}}
	injectAutoResult(t, a, res)
	realTradingEnabled = false
	a.pollAutoTrade()
	a.autoEntry(at, res.Signals[0])
	if a.realTrade.AutoPending != nil || a.realTrade.Writing || len(f.sent) != 0 || len(at.Seen) != 0 || at.LastBarT != bars[len(bars)-2].T {
		t.Fatalf("the bridge acted while disabled: pending=%v writing=%v sent=%v seen=%v", a.realTrade.AutoPending, a.realTrade.Writing, f.sent, at.Seen)
	}
	if len(a.autoOrders) != 0 && a.realTrade.Writing {
		t.Fatalf("an order was journaled and sent: %+v", a.autoOrders)
	}
}

// The agent API and the MCP server expose no trading: no tool or route names
// one and neither file reaches the trading state or its clients.
func TestAgentSurfacesExposeNoTrading(t *testing.T) {
	for _, tool := range mcpTools {
		name := strings.ToLower(tool.Name)
		for _, word := range []string{"trade", "order", "buy", "sell", "position", "account", "balance", "exchange"} {
			if strings.Contains(name, word) {
				t.Errorf("MCP tool %q reads as trading", tool.Name)
			}
		}
	}
	for _, file := range []string{"agent_api.go", "mcp.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{"realTrade", "tradingClient", "submitRealAction", "realAction", "candle/trading\""} {
			if strings.Contains(string(src), word) {
				t.Errorf("%s reaches %s", file, word)
			}
		}
	}
}
