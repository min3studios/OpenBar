package market

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// DayFeed is where a TradeStore gets a UTC day's trades it does not hold:
// Binance and Perp satisfy it.
type DayFeed interface {
	DayTrades(ctx context.Context, symbol string, day int64, fn func(Trade)) error
}

// TradeStore keeps whole UTC days of aggregate trades on disk, one file per
// (venue, symbol, day), so a backtest can replay weeks of them offline.
// Only a finished day is stored: today's trades are fetched, replayed and
// forgotten. A file that fails its checksum is treated as missing and
// fetched again. Safe for concurrent use; set the fields before the first
// call and do not copy it afterwards.
// See tradecodec.go for the file format.
type TradeStore struct {
	Dir     string  // root; files live at Dir/venue/symbol/YYYY-MM-DD.fts
	Venue   string  // e.g. "binance-spot": part of the key, not of the feed
	MaxDays int     // days kept per symbol by Prune; 0 means 60
	Feed    DayFeed // fetches the days not held
	Now     func() time.Time

	mu      sync.Mutex
	flights map[dayKey]*flight
	gaps    map[dayKey]bool // days the feed has no archive for
}

type dayKey struct {
	symbol string
	day    int64
}

type flight struct {
	done chan struct{}
	blob []byte
	err  error
}

// DayStatus is what the store knows of one UTC day.
type DayStatus struct {
	Day             int64 // Unix ms of the day's start
	Held            bool
	NoArchive       bool // the feed said it has no archive for the day
	Complete        bool // the ids run without a hole
	Trades          int64
	FirstID, LastID int64
}

const (
	defaultMaxDays = 60
	storeExt       = ".fts"
)

var nameOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (s *TradeStore) maxDays() int {
	if s.MaxDays > 0 {
		return s.MaxDays
	}
	return defaultMaxDays
}

func (s *TradeStore) today() int64 {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	return now.UTC().UnixMilli() / dayMs * dayMs
}

func (s *TradeStore) path(symbol string, day int64) string {
	return filepath.Join(s.Dir, s.Venue, symbol, time.UnixMilli(day).UTC().Format(time.DateOnly)+storeExt)
}

func (s *TradeStore) check(symbol string, day int64) error {
	if !nameOK.MatchString(s.Venue) || !nameOK.MatchString(symbol) || s.Dir == "" {
		return fmt.Errorf("trade store: bad dir, venue %q or symbol %q", s.Venue, symbol)
	}
	if day%dayMs != 0 {
		return fmt.Errorf("trade store: %d is not a UTC day's start", day)
	}
	return nil
}

// Day calls fn with the trades of the UTC day opening at day (Unix ms),
// oldest first, from disk or else the feed. A day the feed has no archive
// for fails with ErrNoArchive and is recorded as a gap.
func (s *TradeStore) Day(ctx context.Context, symbol string, day int64, fn func(Trade)) error {
	if err := s.check(symbol, day); err != nil {
		return err
	}
	blob, err := s.load(ctx, symbol, day)
	if err != nil {
		return err
	}
	_, err = decodeDay(blob, fn)
	return err
}

// Range runs Day over fromDay..toDay inclusive. A day with no archive does
// not stop it: it is returned in gaps for the report to name. Any other
// error does.
func (s *TradeStore) Range(ctx context.Context, symbol string, fromDay, toDay int64, fn func(Trade)) (gaps []int64, err error) {
	for d := fromDay; d <= toDay; d += dayMs {
		switch err := s.Day(ctx, symbol, d, fn); {
		case errors.Is(err, ErrNoArchive):
			gaps = append(gaps, d)
		case err != nil:
			return gaps, err
		}
	}
	return gaps, nil
}

func (s *TradeStore) load(ctx context.Context, symbol string, day int64) ([]byte, error) {
	key := dayKey{symbol, day}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		f, busy := s.flights[key]
		if !busy {
			f = &flight{done: make(chan struct{})}
			if s.flights == nil {
				s.flights = map[dayKey]*flight{}
			}
			s.flights[key] = f
		}
		s.mu.Unlock()
		if busy {
			select {
			case <-f.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			// The leader's own cancellation is not ours: go again.
			if errors.Is(f.err, context.Canceled) || errors.Is(f.err, context.DeadlineExceeded) {
				continue
			}
			return f.blob, f.err
		}
		f.blob, f.err = s.fetch(ctx, symbol, day)
		s.mu.Lock()
		delete(s.flights, key)
		s.mu.Unlock()
		close(f.done)
		return f.blob, f.err
	}
}

func (s *TradeStore) fetch(ctx context.Context, symbol string, day int64) ([]byte, error) {
	file := s.path(symbol, day)
	switch blob, err := os.ReadFile(file); {
	case err == nil:
		if _, _, herr := verifyDay(blob, s.Venue, symbol, day); herr == nil {
			return blob, nil
		}
		os.Remove(file) // corrupt: as if missing
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("trade store: %w", err)
	}
	if s.Feed == nil {
		return nil, errors.New("trade store: no feed for a day not held")
	}
	var enc dayEncoder
	err := s.Feed.DayTrades(ctx, symbol, day, enc.add)
	if err == nil {
		err = errors.Join(enc.err, ctx.Err())
	}
	if err == nil && enc.n == 0 {
		err = fmt.Errorf("%s %d: empty archive: %w", symbol, day, ErrNoArchive)
	}
	gapKey := dayKey{symbol, day}
	s.mu.Lock()
	if s.gaps == nil {
		s.gaps = map[dayKey]bool{}
	}
	if errors.Is(err, ErrNoArchive) {
		s.gaps[gapKey] = true
	} else if err == nil {
		delete(s.gaps, gapKey)
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	blob := enc.finish(s.Venue, symbol, day)
	if day < s.today() {
		if err := s.store(file, blob); err != nil {
			return nil, err
		}
		s.prune(symbol)
	}
	return blob, nil
}

func (s *TradeStore) store(file string, blob []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("trade store: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".tmp-*")
	if err != nil {
		return fmt.Errorf("trade store: %w", err)
	}
	_, err = f.Write(blob)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("trade store: %w", err)
	}
	return nil
}

// Prune deletes all but the newest MaxDays days of every symbol of the
// venue, and any half-written temp files.
func (s *TradeStore) Prune() {
	dirs, _ := os.ReadDir(filepath.Join(s.Dir, s.Venue))
	for _, d := range dirs {
		if d.IsDir() {
			s.prune(d.Name())
		}
	}
}

func (s *TradeStore) prune(symbol string) {
	dir := filepath.Join(s.Dir, s.Venue, symbol)
	ents, _ := os.ReadDir(dir)
	var days []string
	for _, e := range ents {
		switch {
		case strings.HasPrefix(e.Name(), ".tmp-"):
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Hour {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		case strings.HasSuffix(e.Name(), storeExt):
			days = append(days, e.Name())
		}
	}
	sort.Strings(days) // ISO dates sort by time
	for len(days) > s.maxDays() {
		os.Remove(filepath.Join(dir, days[0]))
		days = days[1:]
	}
}

// Status lists the days from the oldest to the newest the store holds for
// the symbol, so the days missing between them show, and any day the feed
// had no archive for. It reads headers only, not whole days.
func (s *TradeStore) Status(symbol string) ([]DayStatus, error) {
	if err := s.check(symbol, 0); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.Dir, s.Venue, symbol)
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("trade store: %w", err)
	}
	held := map[int64]DayStatus{}
	lo, hi := int64(math.MaxInt64), int64(math.MinInt64)
	for _, e := range ents {
		t, perr := time.Parse(time.DateOnly, strings.TrimSuffix(e.Name(), storeExt))
		if perr != nil || !strings.HasSuffix(e.Name(), storeExt) {
			continue
		}
		f, oerr := os.Open(filepath.Join(dir, e.Name()))
		if oerr != nil {
			continue
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		f.Close()
		h, _, herr := parseHeader(head[:n])
		day := t.UnixMilli()
		if herr != nil || h.venue != s.Venue || h.symbol != symbol || h.day != day {
			continue
		}
		held[day] = DayStatus{Day: day, Held: true, Complete: h.complete, Trades: h.count, FirstID: h.first, LastID: h.last}
		lo, hi = min(lo, day), max(hi, day)
	}
	s.mu.Lock()
	for k := range s.gaps {
		if _, ok := held[k.day]; !ok && k.symbol == symbol {
			held[k.day] = DayStatus{Day: k.day, NoArchive: true}
			lo, hi = min(lo, k.day), max(hi, k.day)
		}
	}
	s.mu.Unlock()
	var out []DayStatus
	for d := lo; d <= hi; d += dayMs {
		st, ok := held[d]
		if !ok {
			st = DayStatus{Day: d}
		}
		out = append(out, st)
	}
	return out, nil
}
