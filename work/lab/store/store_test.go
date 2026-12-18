package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"candle/lab/snap"
	"candle/market"
	"candle/of"
)

func sample(id string, t0 int64, note string) snap.Snapshot {
	return snap.Snapshot{ID: id, Version: snap.Version, T0: t0, Note: note,
		Market:     snap.Market{Symbol: "BTCUSDT.P", Tick: 0.1, FpStep: 5},
		Position:   snap.Position{Side: "long", Entry: 100, Stop: 99, Target: 103, PlacedOnBar: t0 - 1000},
		Indicators: []snap.Indicator{{Kind: "ema", Params: []float64{33}, Shown: true, AtT0: []snap.Num{101.5, snap.Num(math.NaN())}}},
		Drawings:   []snap.Drawing{{ID: 1, Kind: "hline", Pts: []snap.Point{{T: t0, P: 100}}}},
		OrderFlow:  snap.OrderFlow{Events: []snap.Event{{Kind: "bigTrade", Side: "buy", Price: 100, T: t0, Qty: 2}}}}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	s := New(t.TempDir())
	want := sample("snap_a", 1000, "note")
	path, err := s.Save(want)
	if err != nil || filepath.Base(path) != "snap_a.json" || filepath.Base(filepath.Dir(path)) != "snapshots" {
		t.Fatalf("Save = %q, %v", path, err)
	}
	got, err := s.Load("snap_a")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	if string(a) != string(b) || !math.IsNaN(float64(got.Indicators[0].AtT0[1])) {
		t.Errorf("loaded\n%s\nsaved\n%s", b, a)
	}
	// Whole or not at all: no temporary file is left, and saving it again changes nothing.
	if _, err := s.Save(want); err != nil {
		t.Errorf("saving it again: %v", err)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("%d files in the directory", len(files))
	}
	// Immutable: a different snapshot under its id is refused, and the file keeps its own.
	if _, err := s.Save(sample("snap_a", 1000, "changed note")); !errors.Is(err, ErrExists) {
		t.Errorf("a different snapshot under the same id: %v", err)
	}
	if got, _ := s.Load("snap_a"); got.Note != "note" {
		t.Errorf("note = %q", got.Note)
	}
	if _, err := s.Load("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load of none: %v", err)
	}
}

func TestIDsCannotLeaveTheDirectory(t *testing.T) {
	parent := t.TempDir()
	s := New(filepath.Join(parent, "data"))
	for _, id := range []string{"", ".", "..", "../evil", "a/b", `a\b`, "a.json", "a b", "snap\x00x", "C:evil", "CON", "nul", "Com1", strings.Repeat("a", 129), "é"} {
		if _, err := s.Save(sample(id, 1, "")); !errors.Is(err, ErrBadID) {
			t.Errorf("Save id %q: %v", id, err)
		}
		if _, err := s.Load(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Load id %q: %v", id, err)
		}
		if _, err := s.Path(id); !errors.Is(err, ErrBadID) {
			t.Errorf("Path id %q: %v", id, err)
		}
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Errorf("something was made: %v", entries)
	}
	for _, id := range []string{snap.ID("BTCUSDT.P", 1_797_604_340_000), "a", "A-b_9", strings.Repeat("a", 128), "console"} {
		if err := CheckID(id); err != nil {
			t.Errorf("id %q refused: %v", id, err)
		}
	}
}

func TestListAndBadFiles(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if got, err := s.List(); got != nil || err != nil {
		t.Errorf("list of an empty store: %v, %v", got, err)
	}
	for _, sn := range []snap.Snapshot{sample("old", 1000, "o"), sample("new_b", 3000, "n"), sample("new_a", 3000, "n")} {
		if _, err := s.Save(sn); err != nil {
			t.Fatal(err)
		}
	}
	snaps := filepath.Join(dir, "snapshots")
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(snaps, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".tmp-123", `{"id":"half`) // what a crash while saving leaves
	write("notes.txt", "x")
	got, err := s.List()
	if err != nil || len(got) != 3 || got[0].ID != "new_a" || got[1].ID != "new_b" || got[2] != (Entry{"old", "BTCUSDT.P", 1000, "long", "o"}) {
		t.Fatalf("List = %+v, %v", got, err)
	}
	// A file that is not the snapshot it is named for is reported, and the rest listed.
	write("broken.json", `{"id": `)
	write("liar.json", `{"id":"someone_else","version":1}`)
	write("future.json", `{"id":"future","version":99}`)
	got, err = s.List()
	if len(got) != 3 || !errors.Is(err, ErrCorrupt) || !errors.Is(err, ErrVersion) {
		t.Errorf("List with bad files = %d entries, %v", len(got), err)
	}
	if _, err := s.Load("liar"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Load liar: %v", err)
	}
}

// What Build makes survives the file, NaNs and all.
func TestBuiltSnapshotRoundTrips(t *testing.T) {
	var bars []market.Bar
	for i := range 6 {
		bars = append(bars, market.Bar{T: int64(i) * 60_000, O: 100, H: 101, L: 99, C: 100 + float64(i), V: 1})
	}
	sn, err := snap.Build(snap.Input{Symbol: "ETHUSDT.P", Interval: "1m", IntervalMs: 60_000, Tick: 0.1, FpStep: 1, T0: 4*60_000 + 5, Side: "short",
		Entry: 104, Stop: 105, Bars: bars, Session: of.UTC, Indicators: []snap.IndicatorReq{{Kind: "ema", Params: []float64{3}, Shown: true, LastN: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(t.TempDir())
	if _, err := s.Save(sn); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(sn.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(sn)
	b, _ := json.Marshal(got)
	if string(a) != string(b) {
		t.Errorf("loaded\n%s\nbuilt\n%s", b, a)
	}
}
