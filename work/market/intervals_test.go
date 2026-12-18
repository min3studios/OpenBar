package market

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The bar sizes OpenBar offers, every one on every feed.
var allIntervals = []string{"1m", "3m", "5m", "15m", "30m", "1h", "2h", "4h", "12h", "1d", "1w", "1M"}

// Every exchange asks for every size by its own name for it: Binance's are
// OpenBar's, Bybit's minutes and letters, MEXC's own; MEXC's 3 minutes, 2
// hours and 12 hours, which it lacks, of its 1 minute, hours and 4 hours.
func TestExchangesAskForEverySize(t *testing.T) {
	ctx := context.Background()
	kline := `[[1795672800000,"1","2","0.5","1.5","10",1795676400000,"15"]]`
	for _, iv := range allIntervals {
		var asked []string
		c := answers(&asked, "/klines", kline, "/kline", `{"retCode":0,"retMsg":"OK","result":{"list":[]}}`)
		if _, err := (Binance{HTTP: c}).Klines(ctx, "BTCUSDT", iv, 0, 10); err != nil || !strings.Contains(asked[0], "interval="+iv+"&") {
			t.Errorf("binance %s: asked %v, %v", iv, asked, err)
		}
		asked = nil
		if _, err := (Bybit{HTTP: c, Category: "spot"}).Klines(ctx, "BYBIT:BTCUSDT", iv, 0, 10); err != nil || !strings.Contains(asked[0], "interval="+barLengths[iv].bybit+"&") {
			t.Errorf("bybit %s: asked %v, %v", iv, asked, err)
		}
		mexc := map[string]string{"1m": "1m", "3m": "1m", "5m": "5m", "15m": "15m", "30m": "30m", "1h": "60m", "2h": "60m", "4h": "4h", "12h": "4h", "1d": "1d", "1w": "1W", "1M": "1M"}[iv]
		asked = nil
		c = answers(&asked, "endTime=1795672800000&", `[]`, "/klines", kline)
		if _, err := (Mexc{HTTP: c}).Klines(ctx, "MEXC:BTCUSDT", iv, 0, 10); err != nil || !strings.Contains(asked[0], "interval="+mexc+"&") {
			t.Errorf("mexc %s: asked %v, %v", iv, asked, err)
		}
	}
}

// minuteRows are MEXC's spot rows of 1-minute bars from t0, the ith
// opening at i with volume 1.
func minuteRows(t0 int64, n int) string {
	var rows []string
	for i := range n {
		rows = append(rows, fmt.Sprintf(`[%d,"%d","%d.5","%d","%d","1",0,"0"]`, t0+int64(i)*60_000, i, i, i, i))
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// MEXC's 3 minutes are its minutes three to one from midnight UTC, the
// group the oldest minute is in the middle of left out; its perpetuals' 2
// hours are their hours two to one.
func TestMexcGroupsWhatItLacks(t *testing.T) {
	ctx := context.Background()
	t0 := int64(1795672800000) // on a 3 minutes' and a 2 hours' boundary
	var asked []string
	c := answers(&asked, fmt.Sprintf("endTime=%d&", t0-60_000), `[]`, "/klines", minuteRows(t0-60_000, 5))
	bars, err := Mexc{HTTP: c}.Klines(ctx, "MEXC:BTCUSDT", "3m", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []Bar{{T: t0, O: 1, H: 3.5, L: 1, C: 3, V: 3}, {T: t0 + 180_000, O: 4, H: 4.5, L: 4, C: 4, V: 1}}
	if !slices.Equal(bars, want) || !strings.Contains(asked[0], "limit=33&") {
		t.Fatalf("3m of 1m: %+v, asked %v", bars, asked)
	}

	asked = nil
	s := t0 / 1000
	c = answers(&asked,
		"/detail?symbol=", `{"success":true,"code":0,"data":{"symbol":"BTC_USDT","baseCoin":"BTC","quoteCoin":"USDT","contractSize":0.0001,"priceUnit":0.1,"state":0}}`,
		"/kline/", fmt.Sprintf(`{"success":true,"code":0,"data":{"time":[%d,%d,%d,%d],"open":[1,2,3,4],"close":[1.5,2.5,3.5,4.5],"high":[2,3,4,5],"low":[0.5,1.5,2.5,3.5],"vol":[10000,10000,10000,10000]}}`, s-3600, s, s+3600, s+7200))
	mexcSizes.Delete("BTC_USDT")
	bars, err = MexcPerp{HTTP: c}.Klines(ctx, "MEXC:BTCUSDT.P", "2h", t0+7200_000, 1000)
	if err != nil {
		t.Fatal(err)
	}
	want = []Bar{{T: t0, O: 2, H: 4, L: 1.5, C: 3.5, V: 2}, {T: t0 + 7_200_000, O: 4, H: 5, L: 3.5, C: 4.5, V: 1}}
	if !slices.Equal(bars, want) {
		t.Fatalf("2h of hours: %+v", bars)
	}
	k := asked[len(asked)-1]
	if !strings.Contains(k, "interval=Min60") || !strings.Contains(k, fmt.Sprintf("start=%d", (t0+7_200_000-2000*3_600_000)/1000+1)) {
		t.Fatalf("asked %s: at most 2000 hours", k)
	}
}

// A bar size of the user's own is made of the longest the exchange has that
// divides it: Binance's 6 minutes of its 3, its 7 of its 1 from midnight
// UTC, the day's last 7 minutes shorter (1440 is 205 of them and 5).
func TestBarsOfYourOwn(t *testing.T) {
	ctx := context.Background()
	day := int64(1795651200000) // midnight UTC
	if day%86_400_000 != 0 {
		t.Fatal("not midnight")
	}
	var rows []string
	for i := range 20 { // 23:50 to 00:09
		at := day - 10*60_000 + int64(i)*60_000
		rows = append(rows, fmt.Sprintf(`[%d,"1","2","0.5","1.5","1",%d,"1"]`, at, at+59_999))
	}
	var asked []string
	c := answers(&asked, "/klines", "["+strings.Join(rows, ",")+"]")
	bars, err := Binance{HTTP: c}.Klines(ctx, "BTCUSDT", "7m", 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var opens []int64
	for _, b := range bars {
		opens = append(opens, (b.T-day)/60_000)
	}
	// 23:55 opens the day's last, 5 minutes long; 23:48's, its first two
	// minutes missing, is left out.
	if !strings.Contains(asked[0], "interval=1m&") || !slices.Equal(opens, []int64{-5, 0, 7}) {
		t.Fatalf("7m of 1m: opens %v minutes from midnight, asked %v", opens, asked)
	}
	if bars[0].V != 5 || bars[1].V != 7 || bars[2].V != 3 {
		t.Fatalf("7m of 1m: %+v", bars)
	}
	asked = nil
	if _, err := (Binance{HTTP: c}).Klines(ctx, "BTCUSDT", "6m", 0, 10); err != nil || !strings.Contains(asked[0], "interval=3m&") {
		t.Fatalf("6m: asked %v, %v", asked, err)
	}
	if _, err := (Binance{HTTP: c}).Klines(ctx, "BTCUSDT", "60m", 0, 10); err == nil {
		t.Fatal("60m taken: it is 1h")
	}
}

// fakeMinutes is a Feed of 1-minute bars: those of a page asked for, then
// on its stream updates of them.
type fakeMinutes struct {
	Feed
	page, updates []Bar
	asked         []string
}

func (f *fakeMinutes) Klines(_ context.Context, _, iv string, _ int64, limit int) ([]Bar, error) {
	f.asked = append(f.asked, fmt.Sprintf("klines %s %d", iv, limit))
	return f.page, nil
}

func (f *fakeMinutes) Stream(_ context.Context, _, iv string, fn func(Bar, bool, int64)) error {
	f.asked = append(f.asked, "stream "+iv)
	for _, b := range f.updates {
		fn(b, false, b.T)
	}
	return errors.New("closed")
}

// A grouped stream starts from the group's minutes so far, and each update
// of a minute is the group holding it, a new group starting afresh.
func TestStreamGrouped(t *testing.T) {
	t0 := int64(1795672800000)
	f := &fakeMinutes{
		page:    []Bar{{T: t0 - 60_000, O: 9, H: 9, L: 9, C: 9, V: 5}, {T: t0, O: 1, H: 2, L: 1, C: 2, V: 1}},
		updates: []Bar{{T: t0 + 60_000, O: 2, H: 3, L: 2, C: 3, V: 1}, {T: t0 + 60_000, O: 2, H: 4, L: 0.5, C: 3.5, V: 2}, {T: t0 + 180_000, O: 3.5, H: 3.6, L: 3.4, C: 3.5, V: 1}},
	}
	var got []Bar
	g := grouping{iv: Interval{3, 'm'}, base: "1m", n: 3, loc: time.UTC}
	g.stream(context.Background(), f, "MEXC:BTCUSDT", func(b Bar, _ bool, _ int64) { got = append(got, b) })
	want := []Bar{
		{T: t0, O: 1, H: 3, L: 1, C: 3, V: 2},
		{T: t0, O: 1, H: 4, L: 0.5, C: 3.5, V: 3}, // the minute updated, not added twice
		{T: t0 + 180_000, O: 3.5, H: 3.6, L: 3.4, C: 3.5, V: 1},
	}
	if !slices.Equal(got, want) || !slices.Equal(f.asked, []string{"klines 1m 3", "stream 1m"}) {
		t.Fatalf("streamed %+v, asked %v", got, f.asked)
	}
}

// Days, weeks and months more than one are made of each feed's own: the
// exchanges' from 1 January 1970 in UTC, two days to one from an even day.
func TestLongBarsOfYourOwn(t *testing.T) {
	ctx := context.Background()
	kline := `[[1795672800000,"1","2","0.5","1.5","10",1795676400000,"15"]]`
	for iv, base := range map[string][3]string{"2d": {"1d", "D", "1d"}, "15d": {"1d", "D", "1d"}, "2w": {"1w", "W", "1W"}, "3M": {"1M", "M", "1M"}} {
		var asked []string
		c := answers(&asked, "/klines", kline, "/kline", `{"retCode":0,"retMsg":"OK","result":{"list":[]}}`)
		for i, f := range []Feed{Binance{HTTP: c}, Bybit{HTTP: c, Category: "spot"}, Mexc{HTTP: c}} {
			asked = nil
			sym := []string{"BTCUSDT", "BYBIT:BTCUSDT", "MEXC:BTCUSDT"}[i]
			if _, err := f.Klines(ctx, sym, iv, 0, 10); err != nil || !strings.Contains(asked[0], "interval="+base[i]+"&") {
				t.Errorf("%s %s: asked %v, %v", sym, iv, asked, err)
			}
		}
	}

	d0 := int64(20782) * 86_400_000
	var rows []string
	for i := range int64(4) {
		rows = append(rows, fmt.Sprintf(`[%d,"%d","9","0.5","%d","1",%d,"1"]`, d0+i*86_400_000, i+1, i+1, d0+(i+1)*86_400_000-1))
	}
	var asked []string
	bars, err := Binance{HTTP: answers(&asked, "/klines", "["+strings.Join(rows, ",")+"]")}.Klines(ctx, "BTCUSDT", "2d", 0, 10)
	if want := []Bar{{T: d0, O: 1, H: 9, L: 0.5, C: 2, V: 2}, {T: d0 + 2*86_400_000, O: 3, H: 9, L: 0.5, C: 4, V: 2}}; err != nil || !slices.Equal(bars, want) {
		t.Fatalf("2d of 1d: %+v, %v", bars, err)
	}
}
