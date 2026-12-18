package market

import (
	"slices"
	"strings"
	"time"
)

// The markets beyond the coins: Shanghai's and Shenzhen's A shares and
// indices, and Hong Kong's, from Eastmoney, which has them as they trade.
//
// OpenBar names them by exchange, as TradingView does: SSE:600795 (国电电力),
// SSE:000001 (上证指数), SZSE:000001 (平安银行), HKEX:00700, HKEX:HSI.

// The exchanges' clocks.
var (
	shanghai = zone("Asia/Shanghai", 8)
	hongKong = zone("Asia/Hong_Kong", 8)
	london   = zone("Europe/London", 0)
)

func zone(name string, hours float64) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone(name, int(hours*3600))
	}
	return l
}

func hm(h, m int) time.Duration { return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute }

// Indices are the indices OpenBar offers by name: found by their Chinese
// names and pinyin, as the futures are. Ticker is Eastmoney's secid for them.
var Indices = []Instrument{
	cnIndex("SSE", "000001", "上证指数", "shang zheng zhi shu"),
	cnIndex("SZSE", "399001", "深证成指", "shen zheng cheng zhi"),
	cnIndex("SZSE", "399006", "创业板指", "chuang ye ban zhi"),
	cnIndex("SSE", "000300", "沪深300", "hu shen"),
	cnIndex("SSE", "000688", "科创50", "ke chuang"),
	hkIndex("HSI", "100.HSI", "恒生指数", "heng sheng zhi shu"),
	hkIndex("HSTECH", "124.HSTECH", "恒生科技指数", "heng sheng ke ji zhi shu"),
	hkIndex("HSCEI", "100.HSCEI", "国企指数", "guo qi zhi shu"),
}

func cnIndex(ex, code, name, pinyin string) Instrument {
	in := cnStock(ex, code)
	in.Name, in.Pinyin, in.Index = name, pinyin, true
	return in
}

func hkIndex(code, secid, name, pinyin string) Instrument {
	in := hkStock(code)
	in.Ticker, in.Name, in.Pinyin, in.Index, in.Tick = secid, name, pinyin, true, 0.01
	return in
}

// cnStock is an A share, or an index, of Shanghai (SSE) or Shenzhen (SZSE):
// Eastmoney's 1.600795 or 0.000001.
func cnStock(ex, code string) Instrument {
	in := Instrument{ID: ex + ":" + code, Code: code, Ticker: "1." + code, Tick: 0.01, Loc: shanghai, Opens: hm(9, 30), Venue: "上交所"}
	if ex == "SZSE" {
		in.Ticker, in.Venue = "0."+code, "深交所"
	}
	return in
}

// hkStock is a Hong Kong share, Eastmoney's 116.00700.
func hkStock(code string) Instrument {
	return Instrument{ID: "HKEX:" + code, Code: code, Ticker: "116." + code, Tick: 0.001, Loc: hongKong, Opens: hm(9, 30), Venue: "港交所"}
}

// listedOf is the market id names among these.
func listedOf(id string) (Instrument, bool) {
	if i := slices.IndexFunc(Indices, func(in Instrument) bool { return in.ID == id }); i >= 0 {
		return Indices[i], true
	}
	ex, code, _ := strings.Cut(id, ":")
	switch {
	case ex == "SSE" && digits(code, 6), ex == "SZSE" && digits(code, 6) && strings.ContainsAny(code[:1], "0123"):
		return cnStock(ex, code), true
	case ex == "HKEX" && digits(code, 5):
		return hkStock(code), true
	}
	return Instrument{}, false
}

func digits(s string, n int) bool {
	return len(s) == n && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

// IsEastmoney is whether OpenBar's name for a market is one Eastmoney has
// the bars of: an A share's, a Hong Kong share's, or one of their indices.
func IsEastmoney(id string) bool {
	return strings.HasPrefix(id, "SSE:") || strings.HasPrefix(id, "SZSE:") || strings.HasPrefix(id, "HKEX:")
}

// IsRetired is whether id names a market OpenBar once had and no longer
// does: the CME's futures, US, Korean, Japanese, Indian and Brazilian
// stocks, the VIX and the other indices, and the currency pairs, which came
// from Yahoo. A saved symbol of theirs is dropped on loading.
func IsRetired(id string) bool {
	for _, p := range []string{"CME:", "US:", "FX:", "KRX:", "TSE:", "NSE:", "BSE:", "CBOE:", "TVC:", "BMFBOVESPA:"} {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// IsListed is whether a market is one of an exchange's, a future, a stock
// or an index, rather than Binance's.
func IsListed(id string) bool { return IsEastmoney(id) || IsCnFuture(id) }

// session is when a market trades on a day, from its open: the morning's and
// the afternoon's, as times of day on its exchange's clock.
type session struct{ open, close time.Duration }

// sessions are the parts of in's trading day: A shares break for lunch from
// 11:30 to 13:00, Hong Kong's from 12:00; a currency pair trades the whole day.
func (in Instrument) sessions() []session {
	switch {
	case IsCnFuture(in.ID):
		return in.cnSessions()
	case in.Spot > 0:
		return []session{{in.Opens, in.Opens + in.Spot}}
	case in.FX:
		return []session{{0, 24 * time.Hour}}
	case in.Loc == shanghai:
		return []session{{hm(9, 30), hm(11, 30)}, {hm(13, 0), hm(15, 0)}}
	case in.Loc == hongKong:
		return []session{{hm(9, 30), hm(12, 0)}, {hm(13, 0), hm(16, 0)}}
	}
	return nil
}

// Minutes is how long in's trading day is: A shares' 240 minutes, Hong
// Kong's 330, a currency pair's 1440; 0 where
// OpenBar does not know it.
func (in Instrument) Minutes() int {
	if in.Loc == nil && !in.Future && !in.Index && in.Spot == 0 {
		return 390
	}
	var d time.Duration
	for _, s := range in.sessions() {
		d += s.close - s.open
	}
	return int(d / time.Minute)
}

// starts are the times of day in's bars of step begin: step from each part's
// open, the last of a part shorter (Hong Kong's hour from 11:30, which ends
// at noon); every nth of them begins a bar of n (4 hours of four hours).
func (in Instrument) starts(step time.Duration, n int) []time.Duration {
	var out []time.Duration
	for _, s := range in.sessions() {
		for t := s.open; t < s.close; t += step {
			out = append(out, t)
		}
	}
	var every []time.Duration
	for i := 0; i < len(out); i += n {
		every = append(every, out[i])
	}
	return every
}
