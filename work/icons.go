package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/fnv"
	"image"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"candle/lang"
	"candle/market"
)

// The coins' icons go beside their names: in the watchlist, the search, the
// top bar and the legend. Binance's website lists them (market.Binance.Icons),
// and the list and the icons are kept in the cache folder, so each is
// fetched once: ~/Library/Caches/OpenBar on macOS, %LOCALAPPDATA%\OpenBar on
// Windows. Until a coin's icon is in, or when it has none, or binance.com is
// out of reach (it takes a proxy from mainland China), its first letter on a
// disc stands in.

const (
	iconListAge  = 7 * 24 * time.Hour // the list is asked for again after a week
	iconRetry    = 10 * time.Minute   // what did not come is asked for again after this
	iconParallel = 4                  // downloads at once: a search shows 50 coins
	// iconPixels is the most an icon keeps across: they show at 26 DIPs
	// at most, 52 pixels on a Retina screen, more zoomed in. A bitmap keeps its pixels and
	// halvings for good, and some logos come at 1534×1225 (SanDisk's):
	// 10 MB kept to draw 44 pixels.
	iconPixels = 64
	// iconSourceMax is the largest source whose scaler is kept for the next
	// icon: Binance's are alike in size.
	iconSourceMax = 4 * iconPixels
	iconLimit     = 128
)

// icons is where the icons are at. Like the rest of application it belongs
// to the main thread: the list and the icons come in with spawn and post.
type icons struct {
	dir   string // the cache folder, "" to keep nothing
	list  func(context.Context) (map[string]string, error)
	fetch func(ctx context.Context, url string) ([]byte, error)

	urls     map[string]string // the icons' addresses by coin, once the list is in
	listing  bool              // the list is on its way
	asked    bool              // Binance gave the list this run
	listFail time.Time         // when it last did not come
	bitmaps  map[string]*ui.Bitmap
	used     map[string]uint64
	clock    uint64
	busy     map[string]bool      // coming
	failed   map[string]time.Time // did not come, and when
	slots    chan struct{}        // bounds the downloads
}

func newIcons(dir string, list func(context.Context) (map[string]string, error), fetch func(context.Context, string) ([]byte, error)) icons {
	return icons{
		dir: dir, list: list, fetch: fetch,
		bitmaps: map[string]*ui.Bitmap{}, used: map[string]uint64{}, busy: map[string]bool{}, failed: map[string]time.Time{},
		slots: make(chan struct{}, iconParallel),
	}
}

// iconDir is the cache folder for the icons, "" when there is none.
func iconDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return appDir(dir)
}

// loadIcons reads the list of icons from the cache folder or, a week old or
// missing, from Binance, keeping the old one if Binance does not answer.
// remote asks Binance whatever the folder holds: for a coin the list kept
// lacks, listed since.
func (a *application) loadIcons(remote bool) {
	ic := &a.icons
	if ic.listing || time.Since(ic.listFail) < iconRetry || ic.urls != nil && !remote {
		return
	}
	ic.listing = true
	dir, list := ic.dir, ic.list
	a.spawn(func() {
		var urls map[string]string
		fresh, asked := false, false
		if !remote {
			urls, fresh = readIconList(dir)
		}
		if !fresh {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			got, err := list(ctx)
			cancel()
			if err == nil {
				urls, asked = got, true
				writeIconList(dir, got)
			}
		}
		a.post(func() {
			ic.listing = false
			ic.asked = ic.asked || asked
			if urls == nil {
				ic.listFail = time.Now()
				return
			}
			ic.urls = urls
		})
	})
}

// icon is coin's icon, nil until it is in or when there is none. Asked for
// the first time, it is read from the cache folder or downloaded.
func (a *application) icon(coin string) *ui.Bitmap {
	ic := &a.icons
	if b := ic.bitmaps[coin]; b != nil {
		ic.clock++
		ic.used[coin] = ic.clock
		return b
	}
	if ic.urls == nil {
		a.loadIcons(false)
		return nil
	}
	u := ic.urls[coin]
	if u == "" && !ic.asked { // a coin listed since the list was kept
		a.loadIcons(true)
	}
	if u == "" || ic.busy[coin] || time.Since(ic.failed[coin]) < iconRetry {
		return nil
	}
	ic.busy[coin] = true
	file := iconFile(ic.dir, coin, u)
	fetch, slots := ic.fetch, ic.slots
	a.spawn(func() {
		slots <- struct{}{}
		data, err := os.ReadFile(file)
		var b *ui.Bitmap
		if err == nil {
			b, err = decodeIcon(data)
		}
		if err != nil { // not kept yet, or damaged
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			data, err = fetch(ctx, u)
			cancel()
			if err == nil {
				if b, err = decodeIcon(data); err == nil {
					writeFile(file, data)
				}
			}
		}
		<-slots
		a.post(func() {
			delete(ic.busy, coin)
			if err != nil {
				ic.failed[coin] = time.Now()
				if errors.Is(err, market.ErrNoIcon) { // none there: not asked again this run
					ic.failed[coin] = time.Now().Add(100 * 365 * 24 * time.Hour)
				}
				return
			}
			delete(ic.failed, coin)
			if len(ic.bitmaps) >= iconLimit {
				var oldest string
				for key := range ic.bitmaps {
					if oldest == "" || ic.used[key] < ic.used[oldest] {
						oldest = key
					}
				}
				delete(ic.used, oldest)
				delete(ic.bitmaps, oldest)
			}
			b.ReleasePixels()
			ic.bitmaps[coin] = b
			ic.clock++
			ic.used[coin] = ic.clock
		})
	})
	return nil
}

// decodeIcon decodes an icon, made iconPixels across at most.
func decodeIcon(data []byte) (*ui.Bitmap, error) {
	// A small PNG can restore its original pixels after a GPU upload.
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && format == "png" && cfg.Width <= iconPixels && cfg.Height <= iconPixels && len(data) < 4*cfg.Width*cfg.Height {
		return ui.DecodeBitmap(data)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if sz := img.Bounds().Size(); sz.X <= iconPixels && sz.Y <= iconPixels {
		return ui.NewBitmap(img), nil
	}
	return ui.NewBitmap(shrink(img, iconPixels)), nil
}

// CatmullRom.NewScaler reuses the filter weights and row scratch for icons
// from the same feed, which usually have the same source dimensions.
type iconScaler struct {
	size   [4]int
	scaler xdraw.Scaler
}

var iconKernel atomic.Pointer[iconScaler]

// shrink is img made n across at most, its shape kept.
func shrink(img image.Image, n int) *image.RGBA {
	sz := img.Bounds().Size()
	w, h := sz.X, sz.Y
	switch {
	case w <= n && h <= n:
	case w > h:
		w, h = n, max(1, h*n/w)
	default:
		w, h = max(1, w*n/h), n
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	var scaler xdraw.Scaler = xdraw.CatmullRom
	if sz.X <= iconSourceMax && sz.Y <= iconSourceMax {
		size := [4]int{w, h, sz.X, sz.Y}
		k := iconKernel.Load()
		if k == nil || k.size != size {
			k = &iconScaler{size, xdraw.CatmullRom.NewScaler(w, h, sz.X, sz.Y)}
			iconKernel.Store(k)
		}
		scaler = k.scaler
	}
	scaler.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	return small
}

// symIcon is sym's icon, size across: a coin's picture, a badge for a metal
// or an oil, a letter for a future, and until a picture is in, the first
// letter of its code.
func (a *application) symIcon(sym string, size float32) ui.Element {
	base, _ := a.names(sym)
	if b, ok := a.badgeOf(sym); ok {
		return badgeDisc(lang.T(b.text), mygostyle.Hex(b.color), size)
	}
	if market.IsListed(sym) {
		return letterDisc(base, size)
	}
	coin := iconCoin(base)
	return a.marketIcon(coin, coin, size)
}

// badgeOf is sym's badge: the metal or oil a perpetual trades.
func (a *application) badgeOf(sym string) (badge, bool) {
	if !market.IsPerp(sym) || a.infos[sym].Desc != "商品永续" {
		return badge{}, false
	}
	base, _ := a.names(sym)
	b, ok := perpBadges[base]
	return b, ok
}

type badge struct{ text, color string }

// perpBadges are the exchanges' commodity perpetuals' by what they trade: the
// metals and the oils. COPPER has its letter.
var perpBadges = map[string]badge{
	"XAU": {"Au", "#c99a06"}, "XAG": {"Ag", "#64748b"},
	"XPT": {"Pt", "#475569"}, "XPD": {"Pd", "#78716c"},
	"CL": {"OIL", "#374151"}, "BZ": {"OIL", "#374151"}, "NATGAS": {"GAS", "#0e7490"},
}

// badgeDisc is text on a disc of bg, smaller the longer it is.
func badgeDisc(text string, bg mygostyle.Color, size float32) ui.Element {
	fs := size * 0.5
	switch n := len([]rune(text)); {
	case n >= 3:
		fs = size * 0.34
	case n == 2:
		fs = size * 0.4
	}
	return ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(bg)).Children(func() {
		ui.Text(text).Style(mygostyle.FontSize(float32(math.Round(float64(fs)*2)/2)), mygostyle.FontWeight(700), mygostyle.TextColor(onColor(bg)), mygostyle.SingleLine(true)).PassThrough(true)
	})
}

// iconCoin is the coin whose icon a market's goes by: a perpetual counted in
// thousands, 1000PEPE, has PEPE's.
func iconCoin(base string) string {
	for _, p := range []string{"1000000", "10000", "1000", "1M"} {
		if c, ok := strings.CutPrefix(base, p); ok && c != "" && c[0] >= 'A' && c[0] <= 'Z' {
			return c
		}
	}
	return base
}

// marketIcon is key's icon, size across, as a disc: the picture, or its first
// letter until there is one.
func (a *application) marketIcon(key, fallback string, size float32) ui.Element {
	box := ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true))
	shown := a.icon(key)
	// A mounted row owns its displayed icon even after the cache evicts it.
	bitmap := modelValue(a, func() *ui.Bitmap {
		if b := a.icons.bitmaps[key]; b != nil {
			shown = b
		}
		return shown
	})
	urls := modelValue(a, func() bool { return a.icons.urls[key] != "" })
	ui.Watch(urls.Get, func(available, _ bool) {
		if available && a.icons.bitmaps[key] == nil {
			a.icon(key)
		}
	})
	return box.Children(func() {
		ui.DynamicOn(bitmap.Get, func(b *ui.Bitmap) {
			if b == nil {
				letterDisc(fallback, size)
				return
			}
			ui.Image(b).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2))
		})
	})
}

// letterDisc is name's first letter on a disc of its color.
func letterDisc(coin string, size float32) ui.Element {
	bg := discColor(coin)
	return ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(bg)).Children(func() {
		// The letter lets the pointer through to the disc: in the legend the
		// disc lets it through to the chart.
		ui.Text(initial(coin)).Style(mygostyle.FontSize(float32(int(size*0.5))), mygostyle.FontWeight(600), mygostyle.TextColor(onColor(bg)), mygostyle.SingleLine(true)).PassThrough(true)
	})
}

// discColors are the stand-ins' colors, one for each coin by its name.
var discColors = []mygostyle.Color{
	mygostyle.Hex("#f7931a"), mygostyle.Hex("#627eea"), mygostyle.Hex("#26a17b"), mygostyle.Hex("#e84142"), mygostyle.Hex("#8247e5"),
	mygostyle.Hex("#2775ca"), mygostyle.Hex("#f0b90b"), mygostyle.Hex("#14b8a6"), mygostyle.Hex("#ec4899"), mygostyle.Hex("#64748b"),
}

func discColor(coin string) mygostyle.Color {
	h := fnv.New32a()
	h.Write([]byte(coin))
	return discColors[h.Sum32()%uint32(len(discColors))]
}

// initial is the first letter of coin, as 1000SATS's S; its first character
// when it has no letter.
func initial(coin string) string {
	for _, r := range coin {
		if unicode.IsLetter(r) {
			return string(unicode.ToUpper(r))
		}
	}
	for _, r := range coin {
		return string(r)
	}
	return "?"
}

// iconFile is where coin's icon from u is kept: its name carries the
// address, so an icon Binance changes is fetched again.
func iconFile(dir, coin, u string) string {
	if dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(u))
	name := coin
	for _, r := range coin {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			name = "x" + hex.EncodeToString([]byte(coin)) // nothing a file name could choke on
			break
		}
	}
	return filepath.Join(dir, "icons", name+"-"+hex.EncodeToString(sum[:4]))
}

func iconListFile(dir string) string { return filepath.Join(dir, "icons.json") }

// readIconList is the list kept in dir, if any, and whether it is under a
// week old.
func readIconList(dir string) (map[string]string, bool) {
	if dir == "" {
		return nil, false
	}
	f := iconListFile(dir)
	data, err := os.ReadFile(f)
	if err != nil {
		return nil, false
	}
	var urls map[string]string
	if json.Unmarshal(data, &urls) != nil || len(urls) == 0 {
		return nil, false
	}
	fi, err := os.Stat(f)
	return urls, err == nil && time.Since(fi.ModTime()) < iconListAge
}

func writeIconList(dir string, urls map[string]string) {
	if dir == "" {
		return
	}
	if data, err := json.Marshal(urls); err == nil {
		writeFile(iconListFile(dir), data)
	}
}

// writeFile writes beside name and renames over it, so a reader never sees
// half of it. An empty name keeps nothing.
func writeFile(name string, data []byte) {
	if name == "" || os.MkdirAll(filepath.Dir(name), 0o755) != nil {
		return
	}
	tmp := name + ".tmp"
	if os.WriteFile(tmp, data, 0o644) != nil {
		os.Remove(tmp)
		return
	}
	if os.Rename(tmp, name) != nil {
		os.Remove(tmp)
	}
}
