package market

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Eastmoney's search is what the box of its site suggests as one types: the
// stocks of every market it quotes, by code, by Chinese name, or by the
// initials of a name's pinyin (ywd). OpenBar shows its A shares and Hong
// Kong's. The token is the site's own, the same for everyone. It answers from China
// without a proxy, in a tenth of a second.
type Eastmoney struct {
	HTTP  *http.Client
	Base  string        // the search's; "" Eastmoney's
	His   string        // the bars'; "" Eastmoney's
	Push  string        // the prices'; "" Eastmoney's
	Every time.Duration // how often Stream and Watch ask again; 0, every 5 seconds
	// Tencent's bars and prices, both at one URL (a test's server), asked
	// when Eastmoney does not answer; "" Tencent's own while His and Push are
	// Eastmoney's, and none when they are not.
	Tencent string
	// Raw asks for days, weeks and months as traded (不复权), not adjusted
	// for dividends and splits from the newest back (前复权).
	Raw bool
}

const (
	eastmoneyBase  = "https://searchapi.eastmoney.com"
	eastmoneyToken = "D43BF722C8E33BDC906FB84D85E326E8"
)

// A Suggestion is a market Eastmoney's search found.
type Suggestion struct {
	Code     string // as Eastmoney writes it: "600519", "00700"
	Name     string // "贵州茅台"
	Initials string // of the name's pinyin: "GZMT"
	Market   int    // Eastmoney's: 1 Shanghai, 0 Shenzhen, 116 Hong Kong
	Kind     string // "沪A", "港股"…
}

// Suggest asks Eastmoney's search for q, the best first.
func (e *Eastmoney) Suggest(ctx context.Context, q string, count int) ([]Suggestion, error) {
	base := e.Base
	if base == "" {
		base = eastmoneyBase
	}
	v := url.Values{"input": {q}, "type": {"14"}, "token": {eastmoneyToken}, "count": {strconv.Itoa(count)}}
	body, err := get(ctx, e.HTTP, base+"/api/suggest/get?"+v.Encode())
	if err != nil {
		return nil, fmt.Errorf("eastmoney search: %w", err)
	}
	var r struct {
		QuotationCodeTable struct {
			Data []struct {
				Code, Name, PinYin, MktNum, SecurityTypeName string
			}
			Status  int
			Message string
		}
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("eastmoney search: %w", err)
	}
	if t := r.QuotationCodeTable; t.Status != 0 {
		return nil, fmt.Errorf("eastmoney search: %d %s", t.Status, t.Message)
	}
	var out []Suggestion
	for _, d := range r.QuotationCodeTable.Data {
		m, err := strconv.Atoi(d.MktNum)
		if err != nil || d.Code == "" {
			continue
		}
		out = append(out, Suggestion{Code: d.Code, Name: strings.TrimSpace(d.Name), Initials: d.PinYin, Market: m, Kind: d.SecurityTypeName})
	}
	return out, nil
}

// Found are the markets among s OpenBar has, as it names them, in s's
// order, with the Chinese names Eastmoney gives them as Alias: Shanghai's
// and Shenzhen's A shares and indices, Hong Kong's, and the indices of
// Indices (恒生指数).
func Found(s []Suggestion) []Instrument {
	var out []Instrument
	for _, x := range s {
		var in Instrument
		ok := false
		switch x.Market {
		case 1:
			in, ok = listedOf("SSE:" + x.Code)
		case 0:
			in, ok = listedOf("SZSE:" + x.Code)
		case 116:
			in, ok = listedOf("HKEX:" + x.Code)
		default:
			secid := strconv.Itoa(x.Market) + "." + x.Code
			if i := slices.IndexFunc(Indices, func(in Instrument) bool { return in.Ticker == secid }); i >= 0 {
				in, ok = Indices[i], true
			}
		}
		if !ok {
			continue
		}
		if HasHan(x.Name) {
			in.Alias = x.Name
		}
		out = append(out, in)
	}
	return out
}

// HasHan is whether s holds a Chinese character, as a name or a query does
// that is not a code.
func HasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}
