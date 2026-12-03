package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const Warmup = 1800

// Cache is strictly isolated by exchange and instrument; no mixed candles.
type cacheFile struct {
	Source string
	Bars   []Bar
}

func ReadCache(path string) ([]Bar, error) { return ReadMarketCache(path, "BTC-USDT-SWAP") }
func ReadMarketCache(path, id string) ([]Bar, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	var c cacheFile
	if e = json.Unmarshal(b, &c); e != nil {
		return nil, e
	}
	if c.Source != "OKX:"+id+":4H" || len(c.Bars) < Warmup || len(c.Bars) > 2200 {
		return nil, fmt.Errorf("缓存来源或长度不符")
	}
	if e = Validate(c.Bars); e != nil {
		return nil, e
	}
	return c.Bars, nil
}
func WriteCache(path string, a []Bar) error { return WriteMarketCache(path, "BTC-USDT-SWAP", a) }
func WriteMarketCache(path, id string, a []Bar) error {
	if len(a) < Warmup {
		return fmt.Errorf("缓存预热不足")
	}
	if e := Validate(a); e != nil {
		return e
	}
	b, e := json.Marshal(cacheFile{"OKX:" + id + ":4H", a})
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), "bars-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

// Auxiliary quote is never passed to the trading engine. Server response time
// identifies the snapshot, not necessarily the last execution time.
func BybitQuote(ctx context.Context) (float64, error) {
	return bybitQuote(ctx, &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, "https://api.bybit.com")
}
func bybitQuote(ctx context.Context, c *http.Client, base string) (float64, error) {
	q := url.Values{"category": {"linear"}, "symbol": {"BTCUSDT"}}
	req, e := http.NewRequestWithContext(ctx, "GET", base+"/v5/market/tickers?"+q.Encode(), nil)
	if e != nil {
		return 0, e
	}
	r, e := c.Do(req)
	if e != nil {
		return 0, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return 0, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	var x struct {
		RetCode int
		Time    int64
		Result  struct {
			List []struct{ Symbol, LastPrice string }
		}
	}
	if e = json.NewDecoder(r.Body).Decode(&x); e != nil {
		return 0, e
	}
	if x.RetCode != 0 || len(x.Result.List) != 1 || x.Result.List[0].Symbol != "BTCUSDT" || time.Now().UnixMilli()-x.Time > 30000 || x.Time-time.Now().UnixMilli() > 5000 {
		return 0, fmt.Errorf("Bybit 报价不可用")
	}
	v, e := strconv.ParseFloat(x.Result.List[0].LastPrice, 64)
	if e != nil || !finite(v) || v <= 0 {
		return 0, fmt.Errorf("Bybit 报价无效")
	}
	return v, nil
}
