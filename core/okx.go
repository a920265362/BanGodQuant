package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

const Base = "https://openapi.okx.com"

type Client struct {
	http *http.Client
	base string
	id   string
}

func NewClient() *Client { return NewEndpoint(Base) }
func NewEndpoint(base string) *Client {
	return &Client{http: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(r *http.Request, v []*http.Request) error { return http.ErrUseLastResponse }}, base: base}
}
func (c *Client) get(ctx context.Context, path string, p url.Values, out any) error {
	switch path {
	case "/api/v5/market/ticker", "/api/v5/market/candles", "/api/v5/market/history-candles", "/api/v5/public/instruments":
	default:
		return fmt.Errorf("接口禁止")
	}
	req, e := http.NewRequestWithContext(ctx, "GET", c.base+path+"?"+p.Encode(), nil)
	if e != nil {
		return e
	}
	res, e := c.http.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var r struct {
		Code, Msg string
		Data      json.RawMessage
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); e != nil {
		return e
	}
	if r.Code != "0" {
		return fmt.Errorf("OKX %s: %s", r.Code, r.Msg)
	}
	return json.Unmarshal(r.Data, out)
}
func (c *Client) Ticker(ctx context.Context) (float64, int64, error) {
	var r []struct{ Last, Ts string }
	e := c.get(ctx, "/api/v5/market/ticker", url.Values{"instId": {c.instrument()}}, &r)
	if e != nil {
		return 0, 0, e
	}
	if len(r) != 1 {
		return 0, 0, fmt.Errorf("报价为空")
	}
	p, e := strconv.ParseFloat(r[0].Last, 64)
	t, f := strconv.ParseInt(r[0].Ts, 10, 64)
	age := time.Now().UnixMilli() - t
	if e != nil || f != nil || !finite(p) || p <= 0 || age < -5000 || age > 30000 {
		return 0, 0, fmt.Errorf("报价过期或时钟异常")
	}
	return p, t, nil
}
func (c *Client) page(ctx context.Context, after int64) ([]Bar, error) {
	path := "/api/v5/market/candles"
	p := url.Values{"instId": {c.instrument()}, "bar": {"4H"}, "limit": {"300"}}
	if after > 0 {
		path = "/api/v5/market/history-candles"
		p.Set("after", strconv.FormatInt(after, 10))
		p.Set("limit", "100")
	}
	var data [][]string
	if e := c.get(ctx, path, p, &data); e != nil {
		return nil, e
	}
	a := []Bar{}
	for _, r := range data {
		if len(r) < 9 {
			return nil, fmt.Errorf("K线字段不完整")
		}
		if r[8] != "1" {
			continue
		}
		t, e := strconv.ParseInt(r[0], 10, 64)
		if e != nil {
			return nil, e
		}
		v := make([]float64, 4)
		for i := range v {
			v[i], e = strconv.ParseFloat(r[i+1], 64)
			if e != nil {
				return nil, e
			}
		}
		a = append(a, Bar{t, v[0], v[1], v[2], v[3]})
	}
	return a, nil
}
func merge(a, b []Bar) []Bar {
	m := map[int64]Bar{}
	for _, r := range a {
		m[r.T] = r
	}
	for _, r := range b {
		m[r.T] = r
	}
	o := make([]Bar, 0, len(m))
	for _, r := range m {
		o = append(o, r)
	}
	sort.Slice(o, func(i, j int) bool { return o[i].T < o[j].T })
	return o
}
func (c *Client) History(ctx context.Context) ([]Bar, error) { return c.HistoryProgress(ctx, nil) }
func (c *Client) HistoryProgress(ctx context.Context, progress func(int)) ([]Bar, error) {
	a, e := c.page(ctx, 0)
	if e != nil {
		return nil, e
	}
	a = merge(nil, a)
	if progress != nil {
		progress(len(a))
	}
	for j := 0; len(a) < 1800 && j < 30; j++ {
		if len(a) == 0 {
			return nil, fmt.Errorf("行情为空")
		}
		before := a[0].T
		b, e := c.page(ctx, before)
		if e != nil {
			return nil, e
		}
		a = merge(a, b)
		if progress != nil {
			progress(len(a))
		}
		if a[0].T >= before {
			return nil, fmt.Errorf("分页没有推进")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	if len(a) < 1800 {
		return nil, fmt.Errorf("预热不足300天")
	}
	return a, Validate(a)
}
func (c *Client) Refresh(ctx context.Context, a []Bar) ([]Bar, error) {
	b, e := c.page(ctx, 0)
	if e != nil {
		return nil, e
	}
	a = merge(a, b)
	if len(a) > 2000 {
		a = a[len(a)-2000:]
	}
	return a, Validate(a)
}
func SafeError(e error) string {
	if e == nil {
		return ""
	}
	return NetworkError(e)
}
