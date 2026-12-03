package core

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Settings contain no API credentials. Endpoint choices are restricted to official hosts.
type NetworkSettings struct {
	Region string
	Mode   string
	Proxy  string
}

func (s NetworkSettings) Endpoint() string {
	switch s.Region {
	case "US":
		return "https://us.okx.com"
	case "EU":
		return "https://eea.okx.com"
	default:
		return "https://openapi.okx.com"
	}
}
func (s NetworkSettings) Validate() error {
	switch s.Region {
	case "Global", "US", "EU":
	default:
		return fmt.Errorf("请选择 OKX 注册区域")
	}
	switch s.Mode {
	case "system", "direct":
		return nil
	case "manual":
		_, e := parseProxy(s.Proxy)
		return e
	default:
		return fmt.Errorf("无效代理模式")
	}
}
func parseProxy(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	p, e := url.Parse(raw)
	if e != nil || p == nil || p.Hostname() == "" || p.Port() == "" || p.User != nil || p.Path != "" || p.RawQuery != "" || p.Fragment != "" || (p.Scheme != "http" && p.Scheme != "https" && p.Scheme != "socks5" && p.Scheme != "socks5h") {
		return nil, fmt.Errorf("代理格式应为 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080，不含账号密码")
	}
	return p, nil
}

// Windows static proxy can be a single server or a per-protocol mapping.
func WindowsProxy(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if !strings.Contains(raw, "=") {
		return parseProxy(raw)
	}
	var fallback string
	for _, part := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "https":
			return parseProxy(v)
		case "http":
			fallback = v
		case "socks":
			if fallback == "" {
				fallback = "socks5://" + v
			}
		}
	}
	if fallback != "" {
		return parseProxy(fallback)
	}
	return nil, fmt.Errorf("无法识别 Windows 代理，请手动配置")
}
func HTTPClient(s NetworkSettings, systemProxy string, timeout time.Duration) (*http.Client, error) {
	if e := s.Validate(); e != nil {
		return nil, e
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	if s.Mode == "manual" {
		p, e := parseProxy(s.Proxy)
		if e != nil {
			return nil, e
		}
		tr.Proxy = http.ProxyURL(p)
	} else if s.Mode == "system" {
		p, e := WindowsProxy(systemProxy)
		if e != nil {
			return nil, e
		}
		if p != nil {
			tr.Proxy = http.ProxyURL(p)
		} else {
			tr.Proxy = http.ProxyFromEnvironment
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}
func NetworkError(e error) string {
	if e == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(e, &ue) {
		e = ue.Err
	}
	var dns *net.DNSError
	var ne net.Error
	var cert x509.UnknownAuthorityError
	switch {
	case errors.As(e, &dns):
		return "DNS 解析失败：" + dns.Name + "。检查网络 / 代理 / DNS。"
	case errors.Is(e, context.DeadlineExceeded):
		return "连接超时：检查网络或代理设置。"
	case errors.As(e, &ne) && ne.Timeout():
		return "连接超时：检查网络或代理设置。"
	case errors.As(e, &cert):
		return "TLS 证书验证失败；未关闭安全校验。"
	default:
		return strings.ReplaceAll(e.Error(), "\n", " ")
	}
}
func NewConfiguredClient(base string, c *http.Client) *Client { return &Client{http: c, base: base} }
func ReadConfiguredAccount(ctx context.Context, c Credentials, s NetworkSettings, h *http.Client) (string, error) {
	if e := s.Validate(); e != nil {
		return "", e
	}
	return readAccount(ctx, c, h, s.Endpoint(), time.Now())
}
func ConfiguredBybitQuote(ctx context.Context, h *http.Client) (float64, error) {
	return bybitQuote(ctx, h, "https://api.bybit.com")
}
