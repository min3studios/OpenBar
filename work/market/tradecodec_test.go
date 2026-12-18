package market

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

var storeNow = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

func dayAt(back int) int64 { return storeNow.UnixMilli()/dayMs*dayMs - int64(back)*dayMs }

// synthTrades is a day of BTC-like trades: ids run on, a tick is 0.1, sizes
// are mostly small.
func synthTrades(day int64, n int, seed int64) []Trade {
	r := rand.New(rand.NewSource(seed))
	out := make([]Trade, n)
	px, at := int64(650000), day
	for i := range out {
		px += int64(r.Intn(7)) - 3
		at += int64(r.Intn(40) / 30 * r.Intn(5))
		out[i] = Trade{ID: day/dayMs*1_000_000 + int64(i), T: at, Price: float64(px) / 10,
			Qty: float64(1+int(r.ExpFloat64()*30)) / 1000, Buy: r.Intn(2) == 0}
	}
	return out
}

func sameTrades(t *testing.T, got, want []Trade) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d trades, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("trade %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func encodeDay(trades []Trade, day int64) []byte {
	var e dayEncoder
	for _, t := range trades {
		e.add(t)
	}
	return e.finish("binance-perp", "BTCUSDT", day)
}

func TestTradeCodecRoundTrip(t *testing.T) {
	day := dayAt(1)
	want := synthTrades(day, 3*blockTrades/2, 1) // two blocks
	// Values no decimal scale holds, and a scale change mid-day.
	want[5].Price, want[6].Qty = 0.1+0.2, 1e-14
	want[blockTrades+3].Price = math.Pi
	want[blockTrades+4].Qty = 123456789.123456789
	blob := encodeDay(want, day)
	h, _, err := verifyDay(blob, "binance-perp", "BTCUSDT", day)
	if err != nil || h.count != int64(len(want)) || !h.complete || h.first != want[0].ID || h.last != want[len(want)-1].ID {
		t.Fatalf("header %+v, %v", h, err)
	}
	var got []Trade
	if n, err := decodeDay(blob, func(tr Trade) { got = append(got, tr) }); err != nil || n != int64(len(want)) {
		t.Fatal(n, err)
	}
	sameTrades(t, got, want)
}

func TestTradeCodecSize(t *testing.T) {
	day := dayAt(1)
	if per := float64(len(encodeDay(synthTrades(day, 100_000, 2), day))) / 100_000; per > 8 {
		t.Fatalf("%.1f bytes per trade, want a few", per)
	}
}

func TestTradeCodecRejectsDamage(t *testing.T) {
	day := dayAt(1)
	good := encodeDay(synthTrades(day, 500, 3), day)
	flipped := append([]byte{}, good...)
	flipped[len(flipped)-9] ^= 1
	for name, bad := range map[string][]byte{"flipped": flipped, "short": good[:len(good)/2], "empty": nil, "junk": []byte("not a trade file at all")} {
		if _, _, err := verifyDay(bad, "binance-perp", "BTCUSDT", day); err == nil {
			t.Errorf("%s: accepted", name)
		}
		decodeDay(bad, func(Trade) {}) // must not panic
	}
	for _, c := range [][3]any{{"other-venue", "BTCUSDT", day}, {"binance-perp", "ETHUSDT", day}, {"binance-perp", "BTCUSDT", day + dayMs}} {
		if _, _, err := verifyDay(good, c[0].(string), c[1].(string), c[2].(int64)); err == nil {
			t.Errorf("%v: accepted for another key", c)
		}
	}
}

func TestTradeCodecHolesAndBadTrades(t *testing.T) {
	day := dayAt(1)
	ts := synthTrades(day, 100, 5)
	ts = append(ts[:40], ts[41:]...) // a missing id
	if h, _, _ := parseHeader(encodeDay(ts, day)); h.complete {
		t.Error("a day with a missing id is complete")
	}
	var e dayEncoder
	e.add(Trade{ID: 1, Price: math.NaN(), Qty: 1})
	if e.err == nil {
		t.Error("a NaN price accepted")
	}
}

func BenchmarkTradeStoreDay1M(b *testing.B) {
	day := dayAt(1)
	trades := synthTrades(day, 1_000_000, 9)
	var blob []byte
	b.Run("encode", func(b *testing.B) {
		for range b.N {
			var e dayEncoder
			for _, t := range trades {
				e.add(t)
			}
			blob = e.finish("binance-perp", "BTCUSDT", day)
		}
		b.ReportMetric(float64(len(blob))/float64(len(trades)), "bytes/trade")
		b.ReportMetric(float64(len(trades))*float64(b.N)/b.Elapsed().Seconds()/1e6, "Mtrades/s")
	})
	b.Run("decode", func(b *testing.B) {
		for range b.N {
			if _, _, err := verifyDay(blob, "binance-perp", "BTCUSDT", day); err != nil {
				b.Fatal(err)
			}
			if n, err := decodeDay(blob, func(Trade) {}); err != nil || n != int64(len(trades)) {
				b.Fatal(n, err)
			}
		}
		b.SetBytes(int64(len(blob)))
		b.ReportMetric(float64(len(trades))*float64(b.N)/b.Elapsed().Seconds()/1e6, "Mtrades/s")
	})
}
