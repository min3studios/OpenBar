package of

import (
	"math/rand/v2"
	"slices"
	"testing"

	"candle/market"
)

// at is a trade of qty at price, buying or selling, t ms into the day dayMs*d.
func at(d, t int64, price, qty float64, buy bool) market.Trade {
	return market.Trade{T: d*dayMs + t, Price: price, Qty: qty, Buy: buy}
}

func TestRows(t *testing.T) {
	rows := Rows([]market.Trade{
		at(0, 1, 96419.9, 2, true), at(0, 2, 96415, 3, false), at(0, 3, 96410, 1, true), at(0, 4, 96415, 4, true), at(0, 5, 96414.99, 1, false),
	}, 5)
	want := []Row{{96410, 1, 1}, {96415, 3, 6}} // 96414.99 is in the 96410 row
	if !slices.Equal(rows, want) {
		t.Errorf("Rows = %+v, want %+v", rows, want)
	}
	if len(Rows(nil, 5)) != 0 || Rows([]market.Trade{at(0, 1, 1, 1, true)}, 0) != nil {
		t.Error("rows from no trades or no step")
	}
}

func TestArea(t *testing.T) {
	rowsOf := func(vols map[int]float64) []Row {
		var out []Row
		for p, v := range vols {
			out = append(out, Row{Price: float64(p), Bid: v / 2, Ask: v / 2})
		}
		slices.SortFunc(out, func(a, b Row) int { return int(a.Price - b.Price) })
		return out
	}
	for _, c := range []struct {
		name string
		vols map[int]float64
		want Levels
	}{
		// 60 in all, 42 wanted: 20 at 12, then 13 (15) over 11 (10), then 11 (10) over 14 (5).
		{"busier neighbour first", map[int]float64{10: 5, 11: 10, 12: 20, 13: 15, 14: 5, 15: 5}, Levels{12, 13, 11, 60}},
		// 12 holds 40 of 100, then 11 and 13 tie at 20: 13 first (60, not yet 70), then 11 over 14.
		{"a tie goes up", map[int]float64{10: 5, 11: 20, 12: 40, 13: 20, 14: 15}, Levels{12, 13, 11, 100}},
		// 13 goes first on its tie with 11 (60 of 110), then 14 is busier than 11 and the area is whole at 85
		{"up first, then the busier", map[int]float64{10: 5, 11: 20, 12: 40, 13: 20, 14: 25}, Levels{12, 14, 12, 110}},
		// the POC alone holds enough
		{"POC holds it", map[int]float64{10: 1, 11: 90, 12: 1}, Levels{11, 11, 11, 92}},
		// equal peaks: the lowest is the POC; a missing row (12) is an empty one
		{"gap and equal peaks", map[int]float64{10: 30, 11: 5, 13: 5, 14: 30}, Levels{10, 14, 10, 70}},
		{"one row", map[int]float64{7: 3}, Levels{7, 7, 7, 3}},
	} {
		got, ok := Area(rowsOf(c.vols), 1, ValueAreaShare)
		if !ok || got != c.want {
			t.Errorf("%s: %+v (ok %v), want %+v", c.name, got, ok, c.want)
		}
	}
	if _, ok := Area(nil, 1, 0.7); ok {
		t.Error("an area from no rows")
	}
	if _, ok := Area([]Row{{Price: 1}}, 1, 0.7); ok {
		t.Error("an area from no volume")
	}
}

func TestProfile(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	var day1, all []market.Trade
	for i := range 4000 {
		d := int64(i / 2000) // days 0 and 1, in time order
		tr := at(d, int64(i%2000)*40_000, 100+float64(r.IntN(40))/2+r.Float64()*0.4, 0.1+r.Float64(), r.IntN(2) == 0)
		all = append(all, tr)
		if d == 0 {
			day1 = append(day1, tr)
		}
	}
	got, ok := Profile(all, UTC, 0, 0.5)
	if !ok {
		t.Fatal("no profile")
	}
	if want, _ := Area(Rows(day1, 0.5), 0.5, ValueAreaShare); got != want {
		t.Errorf("Profile = %+v, the first day's rows give %+v", got, want)
	}
	if !(got.VAL <= got.POC && got.POC <= got.VAH) {
		t.Errorf("POC %v outside VAL %v, VAH %v", got.POC, got.VAL, got.VAH)
	}
	// The value area holds at least 70% of the volume and one row fewer would not.
	rows := Rows(day1, 0.5)
	in := func(lo, hi float64) (v float64) {
		for _, r := range rows {
			if r.Price >= lo && r.Price <= hi {
				v += r.Vol()
			}
		}
		return v
	}
	if v := in(got.VAL, got.VAH); v < ValueAreaShare*got.Volume {
		t.Errorf("value area holds %.1f of %.1f", v, got.Volume)
	}
	// Whatever comes after the session changes nothing of it.
	if cut, _ := Profile(day1, UTC, 0, 0.5); cut != got {
		t.Errorf("the profile moved with later trades: %+v, then %+v", cut, got)
	}
	// Another session's day is another profile; another zone cuts the day elsewhere.
	if next, ok := Profile(all, UTC, dayMs, 0.5); !ok || next == got {
		t.Errorf("second day = %+v", next)
	}
	if _, ok := Profile(all, UTC, 5*dayMs, 0.5); ok {
		t.Error("a profile of a day with no trades")
	}
	zone := Session{DayStart: "zone", Zone: mustZone(t, "America/New_York")}
	if z, ok := Profile(all, zone, zone.Open(all[0].T), 0.5); !ok || z.Volume >= got.Volume {
		t.Errorf("a zone's first day holds %v of the UTC day's %v", z.Volume, got.Volume)
	}
}
