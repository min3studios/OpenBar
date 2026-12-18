package main

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
)

// squarify cuts r into one rectangle per weight, each its weight's share of
// r's area and as near square as keeping the order lets it: the squarified
// treemap of Bruls, Huizing and van Wijk. weights are largest first, above 0.
func squarify(weights []float64, r ui.Rect) []ui.Rect {
	out := make([]ui.Rect, len(weights))
	total := 0.0
	for _, w := range weights {
		total += w
	}
	if total <= 0 || r.W <= 0 || r.H <= 0 {
		return out
	}
	scale := float64(r.W) * float64(r.H) / total
	// worst is the most elongated of a row's rectangles, laid along side.
	worst := func(row []float64, side float64) float64 {
		s, hi, lo := 0.0, row[0], row[0]
		for _, w := range row {
			s, hi, lo = s+w, max(hi, w), min(lo, w)
		}
		s, hi, lo, side = s*scale, hi*scale, lo*scale, side*side
		return max(side*hi/(s*s), s*s/(side*lo))
	}
	for i := 0; i < len(weights); {
		side := float64(min(r.W, r.H))
		j := i + 1
		for best := worst(weights[i:j], side); j < len(weights); j++ {
			w := worst(weights[i:j+1], side)
			if w > best {
				break
			}
			best = w
		}
		area := 0.0
		for _, w := range weights[i:j] {
			area += w * scale
		}
		if r.W >= r.H { // a column down the left
			cw := min(r.W, float32(area/float64(r.H)))
			y := r.Y
			for k := i; k < j; k++ {
				h := float32(weights[k] * scale / float64(cw))
				if k == j-1 {
					h = r.Y + r.H - y
				}
				out[k] = ui.Rect{X: r.X, Y: y, W: cw, H: h}
				y += h
			}
			r.X, r.W = r.X+cw, r.W-cw
		} else { // a row along the top
			rh := min(r.H, float32(area/float64(r.W)))
			x := r.X
			for k := i; k < j; k++ {
				w := float32(weights[k] * scale / float64(rh))
				if k == j-1 {
					w = r.X + r.W - x
				}
				out[k] = ui.Rect{X: x, Y: r.Y, W: w, H: rh}
				x += w
			}
			r.Y, r.H = r.Y+rh, r.H-rh
		}
		i = j
	}
	return out
}

// mktTile is a coin's place on the map, rows[i] of what was laid out.
type mktTile struct {
	r ui.Rect
	i int
}

// layoutMarketMap lays rows out in r by their weight, the largest first.
// Coins weighing nothing are left off.
func layoutMarketMap(rows []mktRow, weight func(mktRow) float64, r ui.Rect) []mktTile {
	var idx []int
	for i, s := range rows {
		if weight(s) > 0 {
			idx = append(idx, i)
		}
	}
	slices.SortStableFunc(idx, func(x, y int) int { return cmp.Compare(weight(rows[y]), weight(rows[x])) })
	ws := make([]float64, len(idx))
	for k, i := range idx {
		ws[k] = weight(rows[i])
	}
	tiles := make([]mktTile, len(idx))
	for k, tr := range squarify(ws, r) {
		tiles[k] = mktTile{r: tr, i: idx[k]}
	}
	return tiles
}
