package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// A board comes in pages of 100, largest first, until n are in or the board
// ends; its stocks named as the chart opens them, Hong Kong's yuan counters
// and the unlisted left out.
func TestEastmoneySnapshot(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = append(asked, q.Get("fs")+" pn="+q.Get("pn"))
		switch q.Get("fs") + q.Get("pn") {
		case boardFilters[BoardHK] + "1":
			fmt.Fprint(w, `{"data":{"total":2,"diff":[
				{"f3":-0.93,"f12":"00700","f13":116,"f14":"腾讯控股","f20":3e12,"f100":"软件服务"},
				{"f3":-0.95,"f12":"80700","f13":116,"f14":"腾讯控股-R","f20":2.6e12,"f100":"软件服务"}]}}`)
		case boardFilters[BoardCN] + "1":
			fmt.Fprint(w, `{"data":{"total":103,"diff":[
				{"f2":4.5,"f3":-1.6,"f6":5e9,"f8":0.8,"f9":5.2,"f12":"601398","f13":1,"f14":"工商银行","f20":3e12,"f23":0.5,"f25":12.5,"f100":"银行Ⅱ"},
				{"f3":0.5,"f12":"300750","f13":0,"f14":"宁德时代","f20":1.2e12,"f100":"电池"},
				{"f3":0.1,"f12":"000000","f13":0,"f14":"退市","f20":"-","f100":"-"}]}}`)
		case boardFilters[BoardCN] + "2":
			fmt.Fprint(w, `{"data":{"total":103,"diff":[{"f3":2,"f12":"600519","f13":1,"f14":"贵州茅台","f20":1e11,"f100":"-"}]}}`)
		default:
			t.Errorf("asked %s", r.URL)
		}
	}))
	defer srv.Close()
	e := Eastmoney{HTTP: srv.Client(), Push: srv.URL}
	ctx := context.Background()

	cn, err := e.Snapshot(ctx, BoardCN, 500)
	if err != nil {
		t.Fatal(err)
	}
	want := []Stock{
		{ID: "SSE:601398", Code: "601398", Name: "工商银行", Sector: "银行Ⅱ", Last: 4.5, Change: -1.6, Cap: 3e12, Amount: 5e9, Turnover: 0.8, PE: 5.2, PB: 0.5, YTD: 12.5},
		{ID: "SZSE:300750", Code: "300750", Name: "宁德时代", Sector: "电池", Change: 0.5, Cap: 1.2e12},
		{ID: "SSE:600519", Code: "600519", Name: "贵州茅台", Change: 2, Cap: 1e11},
	}
	if !slices.Equal(cn, want) {
		t.Errorf("A shares\n got %+v\nwant %+v", cn, want)
	}
	if want := []string{boardFilters[BoardCN] + " pn=1", boardFilters[BoardCN] + " pn=2"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q, want the two pages the board has", asked)
	}

	asked = nil
	if top, _ := e.Snapshot(ctx, BoardCN, 1); len(top) != 1 || top[0].ID != "SSE:601398" || len(asked) != 1 {
		t.Errorf("the largest one: %+v after %q, want 601398 from one page", top, asked)
	}
	hk, _ := e.Snapshot(ctx, BoardHK, 300)
	if len(hk) != 1 || hk[0].ID != "HKEX:00700" {
		t.Errorf("Hong Kong %+v, want 00700 alone, its yuan counter left out", hk)
	}
}
