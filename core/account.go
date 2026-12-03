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

// Account credentials are used only for this read-only request; never stored.
type Credentials struct {
	Key, Secret, Passphrase string
	Demo                    bool
}

const accountPath = "/api/v5/account/balance?ccy=USDT"

func accountSignature(timestamp, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(timestamp + "GET" + accountPath))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}
func ReadAccount(ctx context.Context, c Credentials) (string, error) {
	return readAccount(ctx, c, &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, "https://openapi.okx.com", time.Now())
}
func readAccount(ctx context.Context, c Credentials, client *http.Client, base string, now time.Time) (string, error) {
	for _, v := range []string{c.Key, c.Secret, c.Passphrase} {
		if strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n\x00") || len(v) > 256 {
			return "", fmt.Errorf("请完整填写三个 API 字段")
		}
	}
	ts := now.UTC().Format("2006-01-02T15:04:05.000Z")
	r, e := http.NewRequestWithContext(ctx, "GET", base+accountPath, nil)
	if e != nil {
		return "", fmt.Errorf("创建请求失败")
	}
	r.Header.Set("OK-ACCESS-KEY", c.Key)
	r.Header.Set("OK-ACCESS-SIGN", accountSignature(ts, c.Secret))
	r.Header.Set("OK-ACCESS-TIMESTAMP", ts)
	r.Header.Set("OK-ACCESS-PASSPHRASE", c.Passphrase)
	r.Header.Set("Content-Type", "application/json")
	if c.Demo {
		r.Header.Set("x-simulated-trading", "1")
	} else {
		r.Header.Set("x-simulated-trading", "0")
	}
	res, e := client.Do(r)
	if e != nil {
		return "", fmt.Errorf("连接失败：请检查网络设置、注册区域及系统时间")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("OKX HTTP %d", res.StatusCode)
	}
	var x struct {
		Code string
		Data []struct{ TotalEq string }
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&x); e != nil {
		return "", fmt.Errorf("账户响应格式异常")
	}
	if x.Code != "0" {
		if _, e := strconv.Atoi(x.Code); e != nil {
			return "", fmt.Errorf("账户接口返回未知错误")
		}
		return "", fmt.Errorf("OKX 错误码 %s：请核对密钥、权限、IP、账户模式及系统时间", x.Code)
	}
	if len(x.Data) != 1 {
		return "", fmt.Errorf("账户响应为空")
	}
	v, e := strconv.ParseFloat(x.Data[0].TotalEq, 64)
	if e != nil || !finite(v) {
		return "", fmt.Errorf("账户权益格式异常")
	}
	return fmt.Sprintf("连接成功 | 账户总权益 %.2f USD（仅查询）", v), nil
}
