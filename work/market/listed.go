package market

import (
	"strings"
	"time"
)

// The exchanges' clocks.
var (
	shanghai = zone("Asia/Shanghai", 8)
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

// IsRetired is whether id names a market OpenBar once had and no longer
// does: the CME's futures, US, Korean, Japanese, Indian and Brazilian
// stocks, the VIX and the other indices, and the currency pairs, which came
// from Yahoo; and Shanghai's, Shenzhen's and Hong Kong's shares and indices,
// which came from Eastmoney. A saved symbol of theirs is dropped on loading.
func IsRetired(id string) bool {
	for _, p := range []string{"CME:", "US:", "FX:", "KRX:", "TSE:", "NSE:", "BSE:", "CBOE:", "TVC:", "BMFBOVESPA:", "SSE:", "SZSE:", "HKEX:"} {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// IsListed is whether a market is one of an exchange's, a future, rather
// than Binance's.
func IsListed(id string) bool { return IsCnFuture(id) }

// session is when a market trades on a day, from its open: the morning's and
// the afternoon's, as times of day on its exchange's clock.
type session struct{ open, close time.Duration }

// sessions are the parts of in's trading day: a China future's, a CFD's
// single stretch, a currency pair's whole day.
func (in Instrument) sessions() []session {
	switch {
	case IsCnFuture(in.ID):
		return in.cnSessions()
	case in.Spot > 0:
		return []session{{in.Opens, in.Opens + in.Spot}}
	case in.FX:
		return []session{{0, 24 * time.Hour}}
	}
	return nil
}

// Minutes is how long in's trading day is: a currency pair's 1440, a CFD's
// 1380; 0 where OpenBar does not know it.
func (in Instrument) Minutes() int {
	var d time.Duration
	for _, s := range in.sessions() {
		d += s.close - s.open
	}
	return int(d / time.Minute)
}
