package market

import "testing"

func TestParseKlines(t *testing.T) {
	body := `[[1502928000000,"4261.48000000","4485.39000000","4200.74000000","4285.08000000","795.15037700",1503014399999,"3454770.05073206",3427,"616.24854100","2678216.40060401","0"]]`
	bars, err := parseKlines([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := Bar{T: 1502928000000, O: 4261.48, H: 4485.39, L: 4200.74, C: 4285.08, V: 795.150377, Buy: 616.248541}
	if len(bars) != 1 || bars[0] != want {
		t.Fatalf("got %+v, want %+v", bars, want)
	}
	if _, err := parseKlines([]byte(`[[1,"x","1","1","1","1"]]`)); err == nil {
		t.Fatal("a non-numeric price parsed")
	}
}

// The example from Binance's docs: t/T, l/L, v/V and e/E differ only in case.
func TestParseKlineEventKeepsCasePairsApart(t *testing.T) {
	data := `{"e":"kline","E":1672515782136,"s":"BNBBTC","k":{"t":1672515780000,"T":1672515839999,"s":"BNBBTC","i":"1m","f":100,"L":200,"o":"0.0010","c":"0.0020","h":"0.0025","l":"0.0015","v":"1000","n":100,"x":false,"q":"1.0000","V":"500","Q":"0.500","B":"123456"}}`
	bar, closed, at, err := parseKlineEvent([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := Bar{T: 1672515780000, O: 0.001, H: 0.0025, L: 0.0015, C: 0.002, V: 1000, Buy: 500}
	if bar != want || closed || at != 1672515782136 {
		t.Fatalf("got %+v closed=%v at=%d, want %+v closed=false at=1672515782136", bar, closed, at, want)
	}
	if _, _, _, err := parseKlineEvent([]byte(`{"result":null,"id":1}`)); err == nil {
		t.Fatal("a non-kline message parsed")
	}
}
