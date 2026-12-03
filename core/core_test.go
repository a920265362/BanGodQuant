package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParity(t *testing.T) {
	b, e := os.ReadFile("testdata/parity.json")
	if e != nil {
		t.Fatal(e)
	}
	var f struct {
		Bars     []Bar
		Expected map[string][]candidate
	}
	if e = json.Unmarshal(b, &f); e != nil {
		t.Fatal(e)
	}
	for tf, exp := range f.Expected {
		a := f.Bars
		if tf != "4H" {
			a = Aggregate(a, Period(tf))
		}
		got := Candidates(a, tf != "4H")
		if len(got) != len(exp) {
			t.Fatalf("%s count %d != %d", tf, len(got), len(exp))
		}
		for i, z := range got {
			v := exp[i]
			if z.I != v.I || z.Side != v.Side || z.Kind != v.Kind || math.Abs(z.Stop-v.Stop) > 1e-6 {
				t.Fatalf("%s at %d got %+v expected %+v", tf, i, z, v)
			}
		}
	}
}
func TestLongShortAccounting(t *testing.T) {
	for _, side := range []int{1, -1} {
		s := New(10000)
		stop := 100 - float64(side)*5
		if !s.Enter(Signal{"4H", "ma", side, stop, Step}, 100, Step) {
			t.Fatal("entry")
		}
		s.Tick(stop, Step+1)
		if len(s.Positions) != 0 || len(s.Trades) != 1 || math.Abs(s.Cash-9750) > 1e-7 || math.Abs(s.Trades[0].PNL+250) > 1e-7 {
			t.Fatalf("%+v", s)
		}
	}
}
func TestLeverage(t *testing.T) {
	s := New(10000)
	if !s.Enter(Signal{"4H", "ma", 1, 99.99, Step}, 100, Step) {
		t.Fatal("entry")
	}
	if s.Positions[0].Qty*100/s.Equity(100) > 3+1e-10 {
		t.Fatal("leverage exceeded")
	}
}
func TestDuplicatesConflict(t *testing.T) {
	s := New(10000)
	if !s.Enter(Signal{"4H", "ma", 1, 95, Step}, 100, Step) {
		t.Fatal()
	}
	if s.Enter(Signal{"4H", "ma", 1, 95, Step}, 100, Step) || s.Enter(Signal{"12H", "ma", -1, 105, Step}, 100, Step) {
		t.Fatal("conflict")
	}
}
func TestRiskCap(t *testing.T) {
	s := New(10000)
	for _, tf := range []string{"1D", "12H", "4H"} {
		s.Enter(Signal{tf, "ma", 1, 95, Step}, 100, Step)
	}
	v := 0.
	for _, p := range s.Positions {
		v += p.PlannedRisk
	}
	if v > 500.0001 || len(s.Positions) > 2 {
		t.Fatal(v, len(s.Positions))
	}
}
func TestNoHistoricOrDuplicate(t *testing.T) {
	s := New(10000)
	s.Armed = true
	z := []Signal{{"4H", "ma", 1, 95, Step}}
	s.OnBar(Step, z, nil, 100, Step)
	if len(s.Positions) != 0 {
		t.Fatal("historical order")
	}
	s.OnBar(Step*2, z, nil, 100, Step*2)
	s.OnBar(Step*2, z, nil, 100, Step*2)
	if len(s.Positions) != 1 {
		t.Fatal("duplicate")
	}
}
func TestMissedBar(t *testing.T) {
	s := New(10000)
	s.Armed = true
	s.LastBar = Step
	s.OnBar(3*Step, []Signal{{"4H", "ma", 1, 95, 3 * Step}}, nil, 100, 3*Step)
	if s.Armed || len(s.Positions) > 0 {
		t.Fatal("missed bar")
	}
}
func TestDelayedBar(t *testing.T) {
	s := New(10000)
	s.Armed = true
	s.LastBar = Step
	s.OnBar(2*Step, []Signal{{"4H", "ma", 1, 95, 2 * Step}}, nil, 100, 2*Step+120001)
	if s.Armed || len(s.Positions) > 0 {
		t.Fatal("delayed")
	}
}
func TestExitRule(t *testing.T) {
	s := New(10000)
	s.LastBar = Step
	s.Enter(Signal{"4H", "ma", 1, 95, Step}, 100, Step)
	s.OnBar(2*Step, nil, map[string]Metric{"4H": {Close: 99, MA: 100}}, 99, 2*Step)
	if len(s.Positions) != 0 {
		t.Fatal("exit")
	}
}
func TestPersistence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	s := New(10000)
	s.Armed = true
	s.Enter(Signal{"4H", "ma", 1, 95, Step}, 100, Step)
	if e := Save(p, s); e != nil {
		t.Fatal(e)
	}
	if e := Save(p, s); e != nil {
		t.Fatal(e)
	}
	r, e := Load(p)
	if e != nil || r.Armed || len(r.Positions) != 1 || r.Cash != s.Cash {
		t.Fatal(r, e)
	}
}
func TestCorruptState(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(p, []byte("broken"), 0600)
	if _, e := Load(p); e == nil {
		t.Fatal("accepted corrupt state")
	}
}
func TestValidation(t *testing.T) {
	a := make([]Bar, 1440)
	for i := range a {
		a[i] = Bar{int64(i) * Step, 100, 105, 95, 101}
	}
	if e := Validate(a); e != nil {
		t.Fatal(e)
	}
	a[9].T += Step
	if Validate(a) == nil {
		t.Fatal("gap accepted")
	}
	a[9].T -= Step
	a[10].L = 200
	if Validate(a) == nil {
		t.Fatal("invalid accepted")
	}
}
func TestTicker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Get("instId") != "BTC-USDT-SWAP" {
			t.Error("request")
		}
		fmt.Fprintf(w, `{"code":"0","data":[{"last":"100","ts":"%d"}]}`, time.Now().UnixMilli())
	}))
	defer srv.Close()
	c := NewClient()
	c.base = srv.URL
	p, _, e := c.Ticker(context.Background())
	if e != nil || p != 100 {
		t.Fatal(p, e)
	}
	if c.get(context.Background(), "/api/v5/trade/order", url.Values{}, nil) == nil {
		t.Fatal("order route allowed")
	}
}
func TestStaleTicker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":"0","data":[{"last":"100","ts":"1"}]}`)
	}))
	defer srv.Close()
	c := NewClient()
	c.base = srv.URL
	if _, _, e := c.Ticker(context.Background()); e == nil {
		t.Fatal("stale quote")
	}
}
func TestClosedBarsOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":"0","data":[["14400000","100","105","95","101","0","0","0","0"],["0","100","105","95","101","0","0","0","1"]]}`)
	}))
	defer srv.Close()
	c := NewClient()
	c.base = srv.URL
	a, e := c.page(context.Background(), 0)
	if e != nil || len(a) != 1 || a[0].T != 0 {
		t.Fatal(a, e)
	}
}
