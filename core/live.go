package core

// Restricted live pilot: one isolated BTC-USDT-SWAP position at a time.
// Never retries POST requests; the caller must durably journal the intent first.
import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type LiveClient struct {
	creds Credentials
	http  *http.Client
	base  string
}

func NewLiveClient(c Credentials, s NetworkSettings, h *http.Client) (*LiveClient, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if h == nil {
		return nil, fmt.Errorf("网络客户端未初始化")
	}
	if c.Demo {
		return nil, fmt.Errorf("实盘模式需要真实账户密钥")
	}
	if !validLiveCred(c) {
		return nil, fmt.Errorf("API字段无效")
	}
	return &LiveClient{c, h, s.Endpoint()}, nil
}
func validLiveCred(c Credentials) bool {
	for _, s := range []string{c.Key, c.Secret, c.Passphrase} {
		if strings.TrimSpace(s) == "" || len(s) > 256 || strings.ContainsAny(s, "\r\n\x00") {
			return false
		}
	}
	return true
}
func (c *LiveClient) request(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	switch method + " " + path {
	case "GET /api/v5/account/positions", "GET /api/v5/account/leverage-info", "GET /api/v5/trade/orders-pending", "GET /api/v5/trade/orders-algo-pending", "GET /api/v5/trade/order":
	case "POST /api/v5/trade/order", "POST /api/v5/trade/cancel-algos":
	default:
		return fmt.Errorf("禁止接口")
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var b []byte
	var e error
	if body != nil {
		b, e = json.Marshal(body)
		if e != nil {
			return e
		}
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	mac := hmac.New(sha256.New, []byte(c.creds.Secret))
	mac.Write([]byte(ts + method + path + string(b)))
	r, e := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(b))
	if e != nil {
		return fmt.Errorf("构造请求失败")
	}
	r.Header.Set("OK-ACCESS-KEY", c.creds.Key)
	r.Header.Set("OK-ACCESS-SIGN", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	r.Header.Set("OK-ACCESS-TIMESTAMP", ts)
	r.Header.Set("OK-ACCESS-PASSPHRASE", c.creds.Passphrase)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("x-simulated-trading", "0")
	res, e := c.http.Do(r)
	if e != nil {
		return fmt.Errorf("OKX 请求未确认；禁止自动重试")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("OKX HTTP %d", res.StatusCode)
	}
	var env struct {
		Code string
		Data json.RawMessage
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&env); e != nil {
		return fmt.Errorf("OKX 响应未确认")
	}
	if env.Code != "0" {
		if _, e = strconv.Atoi(env.Code); e != nil {
			return fmt.Errorf("OKX 未知错误")
		}
		return fmt.Errorf("OKX 错误 %s", env.Code)
	}
	return json.Unmarshal(env.Data, out)
}

const liveID = "BTC-USDT-SWAP"

type ExchangePosition struct{ InstId, PosSide, MgnMode, Pos, AvgPx, Lever string }
type Algo struct{ AlgoId, AlgoClOrdId, InstId, PosSide, Side, State, Sz, SlTriggerPx, SlOrdPx, SlTriggerPxType string }
type LiveFill struct{ OrdId, ClOrdId, State, AccFillSz, AvgPx, Side, PosSide string }
type ack struct{ OrdId, ClOrdId, AlgoId, SCode string }

func (c *LiveClient) Account(ctx context.Context) (AccountCheck, error) {
	return checkAccount(ctx, c.creds, c.http, c.base)
}
func (c *LiveClient) Positions(ctx context.Context) ([]ExchangePosition, error) {
	var out []ExchangePosition
	e := c.request(ctx, "GET", "/api/v5/account/positions", url.Values{"instType": {"SWAP"}}, nil, &out)
	if e != nil {
		return nil, e
	}
	v := []ExchangePosition{}
	for _, p := range out {
		q, e := strconv.ParseFloat(p.Pos, 64)
		if e != nil || !finite(q) {
			return nil, fmt.Errorf("持仓数据异常")
		}
		if q != 0 {
			v = append(v, p)
		}
	}
	return v, nil
}
func (c *LiveClient) Pending(ctx context.Context) (int, error) {
	var out []json.RawMessage
	e := c.request(ctx, "GET", "/api/v5/trade/orders-pending", url.Values{"instType": {"SWAP"}}, nil, &out)
	return len(out), e
}
func (c *LiveClient) Stops(ctx context.Context) ([]Algo, error) {
	var all []Algo
	for _, typ := range []string{"conditional", "oco", "trigger", "move_order_stop"} {
		var a []Algo
		if e := c.request(ctx, "GET", "/api/v5/trade/orders-algo-pending", url.Values{"ordType": {typ}, "instType": {"SWAP"}}, nil, &a); e != nil {
			return nil, e
		}
		all = append(all, a...)
	}
	return all, nil
}
func (c *LiveClient) Leverage(ctx context.Context, side int) (float64, error) {
	var a []struct{ Lever, MgnMode, PosSide string }
	if e := c.request(ctx, "GET", "/api/v5/account/leverage-info", url.Values{"instId": {liveID}, "mgnMode": {"isolated"}}, nil, &a); e != nil {
		return 0, e
	}
	for _, v := range a {
		if v.MgnMode == "isolated" && v.PosSide == positionSide(side) {
			n, e := strconv.ParseFloat(v.Lever, 64)
			if e == nil && finite(n) && n >= 1 && n <= 3 {
				return n, nil
			}
		}
	}
	return 0, fmt.Errorf("请在OKX手动将逐仓多空杠杆设为1至3倍")
}
func positionSide(side int) string {
	if side == 1 {
		return "long"
	}
	return "short"
}
func tradeSide(side int) string {
	if side == 1 {
		return "buy"
	}
	return "sell"
}
func decimal(v float64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 10, 64), "0"), ".")
}
func validID(id string) bool {
	if len(id) < 1 || len(id) > 32 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

type LivePlan struct {
	Signal                                Signal
	Size, BTC, Stop, Equity, Risk, Margin float64
	OrderID, StopID                       string
}

func PlanLive(z Signal, spec Instrument, price, equity, available, leverage float64, id string) (LivePlan, error) {
	if spec.ID != liveID || !spec.Valid() || !validID(id) || len(id) > 30 || Period(z.TF) == 0 || (z.Side != 1 && z.Side != -1) || !finite(price) || price <= 0 || !finite(equity) || equity <= 0 || !finite(available) || available <= 0 || !finite(leverage) || leverage < 1 || leverage > 3 || !finite(z.Stop) || z.Stop <= 0 {
		return LivePlan{}, fmt.Errorf("资金、规格或信号无效")
	}
	// Round stop toward entry, never increase planned risk.
	stop := math.Ceil(z.Stop/spec.Tick-1e-10) * spec.Tick
	if z.Side < 0 {
		stop = math.Floor(z.Stop/spec.Tick+1e-10) * spec.Tick
	}
	d := float64(z.Side)
	e := price * (1 + d*Slip)
	es := stop * (1 - d*Slip)
	u := d*(e-es) + Fee*(e+es)
	if d*(price-stop) <= 0 || u <= 0 {
		return LivePlan{}, fmt.Errorf("价格已越过止损")
	}
	// Reserve margin and estimated round-trip costs; cap by actual free USDT.
	q := math.Min(equity*Risk/u, math.Min(equity*leverage/(price+leverage*(math.Abs(e-price)+Fee*(e+price))), available*.98/(e/leverage+Fee*(e+price))))
	q, ok := spec.Round(q)
	if !ok {
		return LivePlan{}, fmt.Errorf("低于交易所最小下单量")
	}
	size := math.Round(q/spec.Contract/spec.Lot) * spec.Lot
	return LivePlan{z, size, q, stop, equity, q * u, q * e / leverage, id, id + "S"}, nil
}
func (c *LiveClient) Open(ctx context.Context, p LivePlan) error {
	if !validID(p.OrderID) || !validID(p.StopID) || !finite(p.Size) || p.Size <= 0 || !finite(p.Stop) || p.Stop <= 0 || (p.Signal.Side != 1 && p.Signal.Side != -1) {
		return fmt.Errorf("无效订单")
	}
	body := map[string]any{"instId": liveID, "tdMode": "isolated", "side": tradeSide(p.Signal.Side), "posSide": positionSide(p.Signal.Side), "ordType": "market", "sz": decimal(p.Size), "clOrdId": p.OrderID, "attachAlgoOrds": []map[string]string{{"attachAlgoClOrdId": p.StopID, "slTriggerPx": decimal(p.Stop), "slOrdPx": "-1", "slTriggerPxType": "last"}}}
	return c.sendOrder(ctx, body, p.OrderID)
}
func (c *LiveClient) sendOrder(ctx context.Context, body any, id string) error {
	var a []ack
	if e := c.request(ctx, "POST", "/api/v5/trade/order", nil, body, &a); e != nil {
		return e
	}
	if len(a) != 1 || a[0].SCode != "0" || a[0].OrdId == "" || a[0].ClOrdId != id {
		return fmt.Errorf("订单接受状态未确认")
	}
	return nil
}
func (c *LiveClient) Fill(ctx context.Context, id string) (LiveFill, error) {
	var a []LiveFill
	if !validID(id) {
		return LiveFill{}, fmt.Errorf("订单编号无效")
	}
	if e := c.request(ctx, "GET", "/api/v5/trade/order", url.Values{"instId": {liveID}, "clOrdId": {id}}, nil, &a); e != nil {
		return LiveFill{}, e
	}
	if len(a) != 1 || a[0].ClOrdId != id {
		return LiveFill{}, fmt.Errorf("无法确认订单")
	}
	return a[0], nil
}
func (c *LiveClient) Close(ctx context.Context, p ExchangePosition, id string) error {
	q, e := strconv.ParseFloat(p.Pos, 64)
	if e != nil || !finite(q) || q <= 0 || p.InstId != liveID || p.MgnMode != "isolated" || !validID(id) || (p.PosSide != "long" && p.PosSide != "short") {
		return fmt.Errorf("持仓不匹配，拒绝平仓")
	}
	side := "sell"
	if p.PosSide == "short" {
		side = "buy"
	}
	return c.sendOrder(ctx, map[string]string{"instId": liveID, "tdMode": "isolated", "side": side, "posSide": p.PosSide, "ordType": "market", "sz": p.Pos, "clOrdId": id}, id)
}
func (c *LiveClient) CancelStop(ctx context.Context, algo string) error {
	if !validID(algo) {
		return fmt.Errorf("止损编号无效")
	}
	var a []ack
	if e := c.request(ctx, "POST", "/api/v5/trade/cancel-algos", nil, []map[string]string{{"instId": liveID, "algoId": algo}}, &a); e != nil {
		return e
	}
	if len(a) != 1 || a[0].SCode != "0" || a[0].AlgoId != algo {
		return fmt.Errorf("止损撤销未确认")
	}
	return nil
}
func ConfirmStop(p LivePlan, a []Algo) (string, error) {
	if len(a) != 1 {
		return "", fmt.Errorf("止损未确认或发现其他条件单")
	}
	v := a[0]
	q, qe := strconv.ParseFloat(v.Sz, 64)
	stop, se := strconv.ParseFloat(v.SlTriggerPx, 64)
	if qe != nil || se != nil || !finite(q) || !finite(stop) || v.AlgoClOrdId != p.StopID || v.InstId != liveID || v.PosSide != positionSide(p.Signal.Side) || v.Side != tradeSide(-p.Signal.Side) || v.State != "live" || math.Abs(q-p.Size) > 1e-9 || math.Abs(stop-p.Stop) > 1e-7 || v.SlOrdPx != "-1" || v.SlTriggerPxType != "last" || !validID(v.AlgoId) {
		return "", fmt.Errorf("交易所止损未通过校验")
	}
	return v.AlgoId, nil
}
func MatchPosition(p LivePlan, ps []ExchangePosition) bool {
	if len(ps) != 1 {
		return false
	}
	v := ps[0]
	q, e := strconv.ParseFloat(v.Pos, 64)
	return e == nil && finite(q) && v.InstId == liveID && v.PosSide == positionSide(p.Signal.Side) && v.MgnMode == "isolated" && math.Abs(q-p.Size) < 1e-9
}
func CheckFill(p LivePlan, v LiveFill) bool {
	q, e := strconv.ParseFloat(v.AccFillSz, 64)
	price, f := strconv.ParseFloat(v.AvgPx, 64)
	return e == nil && f == nil && finite(q) && finite(price) && price > 0 && v.State == "filled" && v.ClOrdId == p.OrderID && v.Side == tradeSide(p.Signal.Side) && v.PosSide == positionSide(p.Signal.Side) && math.Abs(q-p.Size) < 1e-9
}
