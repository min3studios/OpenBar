package market

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeDays struct {
	days  map[int64][]Trade
	calls atomic.Int32
	gate  chan struct{}
}

func (f *fakeDays) DayTrades(ctx context.Context, _ string, day int64, fn func(Trade)) error {
	f.calls.Add(1)
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	ts, ok := f.days[day]
	if !ok {
		return fmt.Errorf("day %d: %w", day, ErrNoArchive)
	}
	for _, t := range ts {
		fn(t)
	}
	return nil
}

func newStore(t *testing.T, feed DayFeed) *TradeStore {
	return &TradeStore{Dir: t.TempDir(), Venue: "binance-perp", Feed: feed, Now: func() time.Time { return storeNow }}
}

func collect(t *testing.T, s *TradeStore, day int64) []Trade {
	t.Helper()
	var got []Trade
	if err := s.Day(context.Background(), "BTCUSDT", day, func(tr Trade) { got = append(got, tr) }); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTradeStoreFetchesOnceThenReadsDisk(t *testing.T) {
	day := dayAt(1)
	want := synthTrades(day, 3000, 1)
	feed := &fakeDays{days: map[int64][]Trade{day: want}}
	s := newStore(t, feed)
	sameTrades(t, collect(t, s, day), want) // fetched
	sameTrades(t, collect(t, s, day), want) // from disk
	if feed.calls.Load() != 1 {
		t.Fatalf("feed called %d times, want 1", feed.calls.Load())
	}
	st, err := s.Status("BTCUSDT")
	if err != nil || len(st) != 1 || !st[0].Held || !st[0].Complete || st[0].Trades != int64(len(want)) {
		t.Fatalf("status %+v, %v", st, err)
	}
}

func TestTradeStoreCorruptFileIsRefetched(t *testing.T) {
	day := dayAt(2)
	want := synthTrades(day, 500, 3)
	feed := &fakeDays{days: map[int64][]Trade{day: want}}
	s := newStore(t, feed)
	collect(t, s, day)
	file := s.path("BTCUSDT", day)
	good, _ := os.ReadFile(file)
	for name, bad := range map[string][]byte{
		"flipped": append(append([]byte{}, good[:len(good)-1]...), good[len(good)-1]^1),
		"short":   good[:len(good)/2],
		"empty":   nil,
		"junk":    []byte("not a trade file at all"),
	} {
		os.WriteFile(file, bad, 0o644)
		before := feed.calls.Load()
		sameTrades(t, collect(t, s, day), want)
		if feed.calls.Load() != before+1 {
			t.Fatalf("%s: feed called %d times, want 1", name, feed.calls.Load()-before)
		}
		if again, _ := os.ReadFile(file); string(again) != string(good) {
			t.Fatalf("%s: file not rewritten", name)
		}
	}
}

func TestTradeStoreOnlyPastDaysAreKept(t *testing.T) {
	today := dayAt(0)
	feed := &fakeDays{days: map[int64][]Trade{today: synthTrades(today, 50, 4)}}
	s := newStore(t, feed)
	collect(t, s, today)
	collect(t, s, today)
	if feed.calls.Load() != 2 {
		t.Fatalf("today was cached: %d feed calls", feed.calls.Load())
	}
	if st, _ := s.Status("BTCUSDT"); len(st) != 0 {
		t.Fatalf("status %+v for a store with no past days", st)
	}
}

func TestTradeStoreGapsAndHoles(t *testing.T) {
	d3, d1 := dayAt(3), dayAt(1)
	holed := synthTrades(d1, 100, 5)
	holed = append(holed[:40], holed[41:]...) // a missing id
	feed := &fakeDays{days: map[int64][]Trade{d3: synthTrades(d3, 100, 6), d1: holed}}
	s := newStore(t, feed)
	var n int
	gaps, err := s.Range(context.Background(), "BTCUSDT", d3, d1, func(Trade) { n++ })
	if err != nil || len(gaps) != 1 || gaps[0] != dayAt(2) || n != 199 {
		t.Fatalf("gaps %v, trades %d, err %v", gaps, n, err)
	}
	st, _ := s.Status("BTCUSDT")
	if len(st) != 3 || !st[0].Complete || !st[1].NoArchive || st[1].Held || !st[2].Held || st[2].Complete {
		t.Fatalf("status %+v", st)
	}
	if _, err := s.Range(context.Background(), "BTCUSDT", d3, d1, func(Trade) {}); err != nil || feed.calls.Load() != 4 {
		t.Fatalf("held days refetched: %d calls, %v", feed.calls.Load(), err)
	}
}

func TestTradeStorePrune(t *testing.T) {
	feed := &fakeDays{days: map[int64][]Trade{}}
	for b := 1; b <= 5; b++ {
		feed.days[dayAt(b)] = synthTrades(dayAt(b), 10, int64(b))
	}
	s := newStore(t, feed)
	s.MaxDays = 3
	if _, err := s.Range(context.Background(), "BTCUSDT", dayAt(5), dayAt(1), func(Trade) {}); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Status("BTCUSDT")
	if len(st) != 3 || st[0].Day != dayAt(3) || st[2].Day != dayAt(1) {
		t.Fatalf("kept %+v", st)
	}
	s.MaxDays = 1
	s.Prune()
	if st, _ = s.Status("BTCUSDT"); len(st) != 1 || st[0].Day != dayAt(1) {
		t.Fatalf("kept %+v", st)
	}
}

func TestTradeStoreCancel(t *testing.T) {
	day := dayAt(1)
	feed := &fakeDays{days: map[int64][]Trade{day: synthTrades(day, 10, 7)}, gate: make(chan struct{})}
	s := newStore(t, feed)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Day(ctx, "BTCUSDT", day, func(Trade) {}) }()
	for feed.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(s.path("BTCUSDT", day)); err == nil {
		t.Fatal("a cancelled fetch left a file")
	}
	close(feed.gate)
	if n := len(collect(t, s, day)); n != 10 {
		t.Fatalf("%d trades after retry", n)
	}
}

func TestTradeStoreConcurrentReadersShareOneFetch(t *testing.T) {
	day := dayAt(1)
	want := synthTrades(day, 1000, 8)
	feed := &fakeDays{days: map[int64][]Trade{day: want}, gate: make(chan struct{})}
	s := newStore(t, feed)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got []Trade
			if err := s.Day(context.Background(), "BTCUSDT", day, func(tr Trade) { got = append(got, tr) }); err != nil {
				t.Error(err)
			}
			sameTrades(t, got, want)
		}()
	}
	for feed.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(feed.gate)
	wg.Wait()
	if feed.calls.Load() != 1 {
		t.Fatalf("%d downloads of one day", feed.calls.Load())
	}
	ents, _ := os.ReadDir(filepath.Dir(s.path("BTCUSDT", day)))
	if len(ents) != 1 {
		t.Fatalf("%d files, want one and no temp files", len(ents))
	}
}

func TestTradeStoreRejects(t *testing.T) {
	s := newStore(t, &fakeDays{})
	for _, sym := range []string{"", "..", "a/b", `..\x`} {
		if err := s.Day(context.Background(), sym, dayAt(1), func(Trade) {}); err == nil {
			t.Errorf("symbol %q accepted", sym)
		}
	}
	if err := s.Day(context.Background(), "BTCUSDT", dayAt(1)+1, func(Trade) {}); err == nil {
		t.Error("a day that is not a day's start accepted")
	}
}
