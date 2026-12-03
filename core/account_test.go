package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReadAccountSignedDemo(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c := Credentials{"testkey", "testsecret", "testpass", true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != accountPath || r.Header.Get("x-simulated-trading") != "1" || r.Header.Get("OK-ACCESS-KEY") != c.Key || r.Header.Get("OK-ACCESS-PASSPHRASE") != c.Passphrase || r.Header.Get("OK-ACCESS-TIMESTAMP") != "2026-01-02T03:04:05.000Z" || r.Header.Get("OK-ACCESS-SIGN") != "hAeIUBw9GADyhfYOwGHppemNHJKAaq2o1QLuKoT6vUE=" {
			t.Error("invalid signed read-only request")
		}
		w.Write([]byte(`{"code":"0","data":[{"totalEq":"123.45"}]}`))
	}))
	defer srv.Close()
	v, e := readAccount(context.Background(), c, srv.Client(), srv.URL, now)
	if e != nil || !strings.Contains(v, "123.45") {
		t.Fatal(v, e)
	}
}
func TestAccountErrorNoSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-simulated-trading") != "0" {
			t.Error("mode")
		}
		w.Write([]byte(`{"code":"50113","msg":"testsecret testpass testkey"}`))
	}))
	defer srv.Close()
	_, e := readAccount(context.Background(), Credentials{"testkey", "testsecret", "testpass", false}, srv.Client(), srv.URL, time.Now())
	if e == nil || strings.Contains(e.Error(), "testsecret") || !strings.Contains(e.Error(), "50113") {
		t.Fatal(e)
	}
}
