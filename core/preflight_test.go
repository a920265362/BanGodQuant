package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountPreflight(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("OK-ACCESS-SIGN") == "" || r.Header.Get("x-simulated-trading") != "0" {
			t.Error("sign")
		}
		switch r.URL.Path {
		case "/api/v5/account/config":
			w.Write([]byte(`{"code":"0","data":[{"perm":"read_only,trade","acctLv":"2","posMode":"net_mode"}]}`))
		case "/api/v5/account/balance":
			w.Write([]byte(`{"code":"0","data":[{"totalEq":"150","details":[{"ccy":"USDT","availBal":"120"}]}]}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer s.Close()
	a, e := checkAccount(context.Background(), Credentials{"key", "secret", "pass", false}, s.Client(), s.URL)
	if e != nil || !a.Trade || a.Withdraw || a.Available != 120 || a.Equity != 150 {
		t.Fatal(a, e)
	}
}
func TestPrivateReadBlocksOrders(t *testing.T) {
	e := privateRead(context.Background(), Credentials{}, http.DefaultClient, "https://example.com", "/api/v5/trade/order", nil)
	if e == nil || !strings.Contains(e.Error(), "未开放") {
		t.Fatal(e)
	}
}
