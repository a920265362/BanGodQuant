package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProxyModes(t *testing.T) {
	for _, v := range []struct{ raw, want string }{{"127.0.0.1:7890", "http://127.0.0.1:7890"}, {"http=127.0.0.1:1;https=127.0.0.1:2", "http://127.0.0.1:2"}, {"socks=127.0.0.1:1080", "socks5://127.0.0.1:1080"}} {
		p, e := WindowsProxy(v.raw)
		if e != nil || p.String() != v.want {
			t.Fatal(v, p, e)
		}
	}
	for _, v := range []string{"http://user:pass@127.0.0.1:7890", "http://localhost", "ftp://localhost:1234", "http://localhost:1234/path"} {
		if _, e := parseProxy(v); e == nil {
			t.Fatal(v)
		}
	}
}
func TestEndpointAllowlist(t *testing.T) {
	for _, s := range []NetworkSettings{{"Global", "direct", ""}, {"US", "system", ""}, {"EU", "manual", "http://localhost:7890"}} {
		if e := s.Validate(); e != nil {
			t.Fatal(e)
		}
		if _, e := HTTPClient(s, "", time.Second); e != nil {
			t.Fatal(e)
		}
	}
	if (NetworkSettings{"evil", "direct", ""}).Validate() == nil {
		t.Fatal("invalid region")
	}
}
func TestProxyActuallyUsed(t *testing.T) {
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "example.com" {
			t.Error(r.URL)
		}
		w.Write([]byte("ok"))
	}))
	defer p.Close()
	c, e := HTTPClient(NetworkSettings{"Global", "manual", p.URL}, "", time.Second)
	if e != nil {
		t.Fatal(e)
	}
	r, e := c.Get("http://example.com/test")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
}
func TestNetworkErrorReadable(t *testing.T) {
	e := &url.Error{Op: "Get", URL: "https://secret.invalid", Err: &net.DNSError{Name: "openapi.okx.com", Err: "not found"}}
	s := NetworkError(e)
	if !strings.Contains(s, "DNS") || strings.Contains(s, "secret.invalid") {
		t.Fatal(s)
	}
	if !strings.Contains(NetworkError(context.DeadlineExceeded), "超时") {
		t.Fatal("timeout")
	}
}
