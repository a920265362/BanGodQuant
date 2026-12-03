package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Private requests are limited to read-only preflight. No order endpoint is reachable.
func privateRead(ctx context.Context, c Credentials, client *http.Client, base, path string, out any) error {
	switch path {
	case "/api/v5/account/config", "/api/v5/account/balance?ccy=USDT":
	default:
		return fmt.Errorf("未开放此账户接口")
	}
	for _, v := range []string{c.Key, c.Secret, c.Passphrase} {
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n\x00") || len(v) > 256 {
			return fmt.Errorf("API字段无效")
		}
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	r, e := http.NewRequestWithContext(ctx, "GET", base+path, nil)
	if e != nil {
		return fmt.Errorf("创建账户请求失败")
	}
	h := hmac.New(sha256.New, []byte(c.Secret))
	h.Write([]byte(ts + "GET" + path))
	r.Header.Set("OK-ACCESS-SIGN", base64.StdEncoding.EncodeToString(h.Sum(nil)))
	r.Header.Set("OK-ACCESS-KEY", c.Key)
	r.Header.Set("OK-ACCESS-PASSPHRASE", c.Passphrase)
	r.Header.Set("OK-ACCESS-TIMESTAMP", ts)
	r.Header.Set("Content-Type", "application/json")
	if c.Demo {
		r.Header.Set("x-simulated-trading", "1")
	} else {
		r.Header.Set("x-simulated-trading", "0")
	}
	res, e := client.Do(r)
	if e != nil {
		return fmt.Errorf("账户连接失败：检查网络、注册区域及系统时间")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("OKX HTTP %d", res.StatusCode)
	}
	var x struct {
		Code string
		Data json.RawMessage
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&x); e != nil {
		return fmt.Errorf("账户响应格式异常")
	}
	if x.Code != "0" {
		if _, e = strconv.Atoi(x.Code); e != nil {
			return fmt.Errorf("账户接口未知错误")
		}
		return fmt.Errorf("OKX 错误码 %s", x.Code)
	}
	if e = json.Unmarshal(x.Data, out); e != nil {
		return fmt.Errorf("账户数据解析失败")
	}
	return nil
}

type AccountCheck struct {
	Equity, Available  float64
	Trade, Withdraw    bool
	Mode, PositionMode string
}

func CheckAccount(ctx context.Context, c Credentials, s NetworkSettings, h *http.Client) (AccountCheck, error) {
	if e := s.Validate(); e != nil {
		return AccountCheck{}, e
	}
	return checkAccount(ctx, c, h, s.Endpoint())
}
func checkAccount(ctx context.Context, c Credentials, h *http.Client, base string) (AccountCheck, error) {
	var cfg []struct{ Perm, AcctLv, PosMode string }
	var out AccountCheck
	if e := privateRead(ctx, c, h, base, "/api/v5/account/config", &cfg); e != nil {
		return out, e
	}
	if len(cfg) != 1 {
		return out, fmt.Errorf("账户模式为空")
	}
	out.Mode = cfg[0].AcctLv
	out.PositionMode = cfg[0].PosMode
	for _, p := range strings.Split(strings.ToLower(cfg[0].Perm), ",") {
		switch strings.TrimSpace(p) {
		case "trade":
			out.Trade = true
		case "withdraw":
			out.Withdraw = true
		}
	}
	var balances []struct {
		TotalEq string
		Details []struct{ Ccy, AvailBal, AvailEq string }
	}
	if e := privateRead(ctx, c, h, base, "/api/v5/account/balance?ccy=USDT", &balances); e != nil {
		return out, e
	}
	if len(balances) != 1 {
		return out, fmt.Errorf("账户余额为空")
	}
	var e error
	out.Equity, e = strconv.ParseFloat(balances[0].TotalEq, 64)
	if e != nil || !finite(out.Equity) || out.Equity < 0 {
		return out, fmt.Errorf("账户权益异常")
	}
	for _, d := range balances[0].Details {
		if d.Ccy == "USDT" {
			v := d.AvailBal
			if v == "" {
				v = d.AvailEq
			}
			out.Available, e = strconv.ParseFloat(v, 64)
			if e != nil || !finite(out.Available) || out.Available < 0 {
				return out, fmt.Errorf("可用余额异常")
			}
			break
		}
	}
	return out, nil
}
func (v AccountCheck) Summary() string {
	perm := "无交易权限"
	if v.Trade {
		perm = "有交易权限"
	}
	if v.Withdraw {
		perm += "；检测到提现权限，请撤销"
	}
	return fmt.Sprintf("权益 %.2f USD | 可用 USDT %.2f | %s | 账户模式 %s / %s（只读）", v.Equity, v.Available, perm, v.Mode, v.PositionMode)
}
