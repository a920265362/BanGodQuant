package core

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSmallAccountRound(t *testing.T) {
	for _, c := range []float64{100, 150, 200} {
		s := New(c)
		s.Market = "BTC-USDT-SWAP"
		s.RequireSpec = true
		s.Spec = Instrument{s.Market, "SWAP", .01, .01, .01, .1}
		if !s.Enter(Signal{"4H", "ma", 1, 97000, Step}, 100000, Step) {
			t.Fatal(c)
		}
		p := s.Positions[0]
		if math.Abs(p.Qty/.0001-math.Round(p.Qty/.0001)) > 1e-8 || p.PlannedRisk > c*.025+1e-8 || p.Qty*100000/s.Equity(100000) > 3+1e-8 {
			t.Fatal(p)
		}
	}
}
func TestSpotNoShort(t *testing.T) {
	s := New(100)
	s.Market = "BTC-USDT"
	s.RequireSpec = true
	s.Spec = Instrument{s.Market, "SPOT", 1e-8, .00001, 1, .1}
	if s.Enter(Signal{"4H", "ma", -1, 105000, Step}, 100000, Step) {
		t.Fatal("short")
	}
	if !s.Enter(Signal{"4H", "ma", 1, 99900, Step}, 100000, Step) {
		t.Fatal("long")
	}
	if s.Positions[0].Qty*100000/s.Equity(100000) > 1+1e-8 {
		t.Fatal("spot leverage")
	}
}
func TestSpecRequiredAndMin(t *testing.T) {
	s := New(100)
	s.Market = "BTC-USDT-SWAP"
	s.RequireSpec = true
	z := Signal{"4H", "ma", 1, 95000, Step}
	if s.Enter(z, 100000, Step) {
		t.Fatal("without spec")
	}
	s.Spec = Instrument{s.Market, "SWAP", 1, 1, .01, .1}
	if s.Enter(z, 100000, Step) {
		t.Fatal("minimum")
	}
}
func TestInstrumentEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v5/public/instruments" || r.URL.Query().Get("instId") != "BTC-USDT-SWAP" {
			t.Error(r.URL)
		}
		w.Write([]byte(`{"code":"0","data":[{"instId":"BTC-USDT-SWAP","instType":"SWAP","state":"live","lotSz":"0.01","minSz":"0.01","ctVal":"0.01","ctValCcy":"BTC","ctType":"linear","tickSz":"0.1"}]}`))
	}))
	defer srv.Close()
	v, e := NewMarketClient(srv.URL, srv.Client(), "BTC-USDT-SWAP").Instrument(context.Background())
	if e != nil || !v.Valid() {
		t.Fatal(v, e)
	}
}
func TestMissedExitProtection(t *testing.T) {
	s := New(100)
	s.LastBar = Step
	s.Enter(Signal{"4H", "ma", 1, 95, Step}, 100, Step)
	s.OnBar(3*Step, nil, nil, 99, 3*Step)
	if len(s.Positions) != 0 || s.Armed {
		t.Fatal(s)
	}
}
