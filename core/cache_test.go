package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCacheRoundtrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cache.json")
	a := make([]Bar, Warmup)
	for i := range a {
		a[i] = Bar{int64(i) * Step, 100, 105, 95, 101}
	}
	if e := WriteCache(p, a); e != nil {
		t.Fatal(e)
	}
	if e := WriteCache(p, a); e != nil {
		t.Fatal(e)
	}
	b, e := ReadCache(p)
	if e != nil || len(b) != Warmup {
		t.Fatal(e, len(b))
	}
	x, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(x), "OKX:BTC-USDT-SWAP:4H", "BYBIT:BTCUSDT:4H", 1)), 0600)
	if _, e = ReadCache(p); e == nil {
		t.Fatal("wrong source accepted")
	}
	a[3].T += Step
	if e = WriteCache(p, a); e == nil {
		t.Fatal("gap accepted")
	}
}
func TestAuxQuote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("symbol") != "BTCUSDT" {
			t.Error("symbol")
		}
		fmt.Fprintf(w, `{"retCode":0,"time":%d,"result":{"list":[{"symbol":"BTCUSDT","lastPrice":"100.5"}]}}`, time.Now().UnixMilli())
	}))
	defer srv.Close()
	v, e := bybitQuote(context.Background(), srv.Client(), srv.URL)
	if e != nil || v != 100.5 {
		t.Fatal(v, e)
	}
}
