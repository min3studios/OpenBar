package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"
)

// Eastmoney's search answers with its markets, those OpenBar shows (A shares,
// Hong Kong's) among them by their Chinese names.
func TestEastmoneySuggest(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = q.Get("input") + " " + q.Get("type") + " " + q.Get("token") + " " + q.Get("count")
		w.Write([]byte(`{"QuotationCodeTable":{"Data":[
			{"Code":"000660","Name":"SK海力士","PinYin":"SKHLS","MktNum":"177","SecurityTypeName":"韩股"},
			{"Code":"SKHY","Name":"SK海力士","PinYin":"SKHLS","MktNum":"105","SecurityTypeName":"美股"},
			{"Code":"600519","Name":"贵州茅台","PinYin":"GZMT","MktNum":"1","SecurityTypeName":"沪A"},
			{"Code":"00700","Name":"腾讯控股","PinYin":"TXKG","MktNum":"116","SecurityTypeName":"港股"},
			{"Code":"BKNVDA","Name":"英伟达概念","PinYin":"YWDGN","MktNum":"90","SecurityTypeName":"板块"},
			{"Code":"BAD$","Name":"坏代码","MktNum":"105"},
			{"Code":"X","Name":"没有市场","MktNum":""}
		],"Status":0,"Message":"成功","TotalCount":7}}`))
	}))
	defer srv.Close()
	e := Eastmoney{HTTP: srv.Client(), Base: srv.URL}
	got, err := e.Suggest(context.Background(), "海力士", 30)
	if err != nil {
		t.Fatal(err)
	}
	if asked != "海力士 14 "+eastmoneyToken+" 30" {
		t.Fatalf("asked %q", asked)
	}
	if len(got) != 6 || got[0] != (Suggestion{Code: "000660", Name: "SK海力士", Initials: "SKHLS", Market: 177, Kind: "韩股"}) {
		t.Fatalf("suggestions: %+v", got)
	}
	var ids, names []string
	for _, in := range Found(got) {
		ids = append(ids, in.ID)
		names = append(names, in.Alias)
	}
	if want := []string{"SSE:600519", "HKEX:00700"}; !slices.Equal(ids, want) {
		t.Fatalf("found: %v, want %v", ids, want)
	}
	if want := []string{"贵州茅台", "腾讯控股"}; !slices.Equal(names, want) {
		t.Fatalf("names: %q", names)
	}
}

func TestEastmoneyFails(t *testing.T) {
	for _, body := range []string{`{"QuotationCodeTable":{"Data":null,"Status":-1,"Message":"token"}}`, `<html>`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		e := Eastmoney{HTTP: srv.Client(), Base: srv.URL}
		if got, err := e.Suggest(context.Background(), "闪迪", 30); err == nil {
			t.Errorf("%s: %v, no error", body, got)
		}
		srv.Close()
	}
}

func TestHasHan(t *testing.T) {
	for s, want := range map[string]bool{"闪迪": true, "SK海力士": true, "sndk": false, "": false, "ＡＢ": false, "，": false} {
		if HasHan(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}

// Eastmoney itself, with CANDLE_LIVE=1: 茅台 is SSE:600519.
func TestEastmoneyLive(t *testing.T) {
	if os.Getenv("CANDLE_LIVE") == "" {
		t.Skip("CANDLE_LIVE=1 asks Eastmoney")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e := Eastmoney{}
	for q, want := range map[string]string{"茅台": "SSE:600519", "腾讯": "HKEX:00700"} {
		got, err := e.Suggest(ctx, q, 30)
		if err != nil {
			t.Fatal(err)
		}
		found := Found(got)
		i := slices.IndexFunc(found, func(in Instrument) bool { return in.ID == want })
		if i < 0 {
			t.Errorf("%s: %+v, no %s", q, found, want)
			continue
		}
		t.Logf("%s: %s %s (%d of %d)", q, found[i].ID, found[i].Alias, i+1, len(found))
	}
}
