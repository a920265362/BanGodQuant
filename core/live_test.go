package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testLiveSpec() Instrument {
	return Instrument{ID: "BTC-USDT-SWAP", Type: "SWAP", Lot: .01, Min: .01, Contract: .01, Tick: .1}
}
func TestLiveSmallCapital(t *testing.T) {
	for _, c := range []float64{100, 150, 200} {
		for _, s := range []int{1, -1} {
			z := Signal{TF: "4H", Kind: "ma", Side: s, Stop: 55000 - float64(s)*1500}
			p, e := PlanLive(z, testLiveSpec(), 55000, c, c, 3, "BG123")
			if e != nil || p.Risk > c*Risk+1e-8 || p.Margin > c || p.BTC*55000 > c*3 || math.Abs(p.Size/.01-math.Round(p.Size/.01)) > 1e-8 {
				t.Fatal(p, e)
			}
		}
	}
}
func TestLiveRejectInsufficient(t *testing.T) {
	z := Signal{TF: "1D", Kind: "div", Side: 1, Stop: 50000}
	for _, a := range []float64{0, .001, math.NaN()} {
		if _, e := PlanLive(z, testLiveSpec(), 55000, 100, a, 3, "BG123"); e == nil {
			t.Fatal(a)
		}
	}
	if _, e := PlanLive(z, testLiveSpec(), 55000, 100, 100, 10, "BG123"); e == nil {
		t.Fatal("leverage")
	}
	z.Stop = 56000
	if _, e := PlanLive(z, testLiveSpec(), 55000, 100, 100, 3, "BG123"); e == nil {
		t.Fatal("wrong stop")
	}
}
func TestLiveDemoKeyRejected(t *testing.T) {
	if _, e := NewLiveClient(Credentials{"k", "s", "p", true}, NetworkSettings{Region: "Global", Mode: "direct"}, http.DefaultClient); e == nil {
		t.Fatal("demo")
	}
}
func TestLiveOrderSignatureAndStop(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		b, _ := io.ReadAll(r.Body)
		h := hmac.New(sha256.New, []byte("secret"))
		h.Write([]byte(r.Header.Get("OK-ACCESS-TIMESTAMP") + r.Method + r.URL.RequestURI() + string(b)))
		if r.Header.Get("OK-ACCESS-SIGN") != base64.StdEncoding.EncodeToString(h.Sum(nil)) || r.Header.Get("x-simulated-trading") != "0" {
			t.Error("signature")
		}
		var v map[string]any
		json.Unmarshal(b, &v)
		if r.URL.Path != "/api/v5/trade/order" || v["side"] != "sell" || v["posSide"] != "short" || v["tdMode"] != "isolated" || v["sz"] != "0.3" {
			t.Error(v)
		}
		a := v["attachAlgoOrds"].([]any)[0].(map[string]any)
		if a["slOrdPx"] != "-1" || a["attachAlgoClOrdId"] != "BG123S" || a["slTriggerPxType"] != "last" {
			t.Error(a)
		}
		io.WriteString(w, `{"code":"0","data":[{"sCode":"0","ordId":"123","clOrdId":"BG123"}]}`)
	}))
	defer srv.Close()
	cl := &LiveClient{Credentials{"key", "secret", "pass", false}, srv.Client(), srv.URL}
	e := cl.Open(context.Background(), LivePlan{Signal: Signal{Side: -1}, Size: .1 + .2, Stop: 56000, OrderID: "BG123", StopID: "BG123S"})
	if e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
}
func TestLiveNoRetryAndRejectSubcode(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		io.WriteString(w, `{"code":"0","data":[{"sCode":"51008","ordId":"","clOrdId":"BG123"}]}`)
	}))
	defer srv.Close()
	cl := &LiveClient{Credentials{"key", "secret", "pass", false}, srv.Client(), srv.URL}
	if e := cl.Open(context.Background(), LivePlan{Signal: Signal{Side: 1}, Size: .1, Stop: 50000, OrderID: "BG123", StopID: "BG123S"}); e == nil || calls != 1 {
		t.Fatal(e, calls)
	}
}
func TestLiveCloseDoesNotReverse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]string
		json.NewDecoder(r.Body).Decode(&v)
		if v["side"] != "buy" || v["posSide"] != "short" || v["sz"] != "0.12" || v["tdMode"] != "isolated" {
			t.Error(v)
		}
		io.WriteString(w, `{"code":"0","data":[{"sCode":"0","ordId":"1","clOrdId":"BG1"}]}`)
	}))
	defer srv.Close()
	cl := &LiveClient{Credentials{"key", "secret", "pass", false}, srv.Client(), srv.URL}
	if e := cl.Close(context.Background(), ExchangePosition{InstId: liveID, PosSide: "short", MgnMode: "isolated", Pos: "0.12"}, "BG1"); e != nil {
		t.Fatal(e)
	}
	if e := cl.Close(context.Background(), ExchangePosition{InstId: liveID, PosSide: "short", MgnMode: "cross", Pos: "0.12"}, "BG1"); e == nil {
		t.Fatal("wrong margin mode")
	}
}
func TestLiveStopAndFillReconciliation(t *testing.T) {
	p := LivePlan{Signal: Signal{Side: 1}, Size: .1, Stop: 50000, OrderID: "BG123", StopID: "BG123S"}
	a := Algo{AlgoId: "1", AlgoClOrdId: p.StopID, InstId: liveID, PosSide: "long", Side: "sell", State: "live", Sz: "0.1", SlTriggerPx: "50000", SlOrdPx: "-1", SlTriggerPxType: "last"}
	if _, e := ConfirmStop(p, []Algo{a}); e != nil {
		t.Fatal(e)
	}
	if _, e := ConfirmStop(p, nil); e == nil {
		t.Fatal("missing stop")
	}
	a.Sz = "0.05"
	if _, e := ConfirmStop(p, []Algo{a}); e == nil {
		t.Fatal("partial stop")
	}
	f := LiveFill{ClOrdId: p.OrderID, State: "filled", AccFillSz: "0.1", AvgPx: "55000", Side: "buy", PosSide: "long"}
	if !CheckFill(p, f) {
		t.Fatal(f)
	}
	f.State = "partially_filled"
	if CheckFill(p, f) {
		t.Fatal("partial fill")
	}
	if !MatchPosition(p, []ExchangePosition{{InstId: liveID, PosSide: "long", MgnMode: "isolated", Pos: "0.1"}}) {
		t.Fatal("position")
	}
	if MatchPosition(p, nil) {
		t.Fatal("missing position")
	}
}
