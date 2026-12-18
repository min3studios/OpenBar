package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Each rectangle takes its weight's share of the area, inside the whole and
// clear of the others, and none is a sliver when the weights are alike.
func TestSquarify(t *testing.T) {
	r := ui.Rect{X: 10, Y: 20, W: 600, H: 400}
	weights := []float64{60, 60, 40, 30, 20, 10, 6, 4, 2, 1}
	total := 233.0
	rs := squarify(weights, r)
	for i, q := range rs {
		want := weights[i] / total * float64(r.W*r.H)
		if got := float64(q.W * q.H); math.Abs(got-want) > want*0.01+1 {
			t.Errorf("%d: area %.0f, want %.0f", i, got, want)
		}
		if q.X < r.X-0.01 || q.Y < r.Y-0.01 || q.X+q.W > r.X+r.W+0.01 || q.Y+q.H > r.Y+r.H+0.01 {
			t.Errorf("%d: %+v outside %+v", i, q, r)
		}
		for j := range i {
			o := rs[j]
			if q.X+0.01 < o.X+o.W && o.X+0.01 < q.X+q.W && q.Y+0.01 < o.Y+o.H && o.Y+0.01 < q.Y+q.H {
				t.Errorf("%d %+v overlaps %d %+v", i, q, j, o)
			}
		}
	}
	for i, q := range squarify([]float64{1, 1, 1, 1}, ui.Rect{W: 200, H: 200}) {
		if q.W != 100 || q.H != 100 {
			t.Errorf("four alike: %d is %+v, want a 100 square", i, q)
		}
	}
}

// Coins are laid out by their weight, the largest first, each inside the
// whole and clear of the others; the weightless are left off.
func TestLayoutMarketMap(t *testing.T) {
	rows := []mktRow{
		{ID: "a", Amount: 100},
		{ID: "b", Amount: 300},
		{ID: "c", Amount: 100},
		{ID: "d", Amount: 0},
	}
	whole := ui.Rect{W: 500, H: 300}
	tiles := layoutMarketMap(rows, func(s mktRow) float64 { return s.Amount }, whole)
	if len(tiles) != 3 || rows[tiles[0].i].ID != "b" {
		t.Fatalf("tiles %+v, want b, a and c, the largest first", tiles)
	}
	area := 0.0
	for _, tl := range tiles {
		if tl.r.X < 0 || tl.r.Y < 0 || tl.r.X+tl.r.W > whole.W+0.01 || tl.r.Y+tl.r.H > whole.H+0.01 {
			t.Errorf("%s %+v outside the map", rows[tl.i].ID, tl.r)
		}
		area += float64(tl.r.W * tl.r.H)
	}
	if want := float64(whole.W * whole.H); math.Abs(area-want) > want*0.001 {
		t.Errorf("tiles cover %.0f of %.0f", area, want)
	}
}
