package main

import (
	"bangod/core"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var netConfig = core.NetworkSettings{Region: "Global", Mode: "system"}
var netClient *http.Client
var netNote string

func configFile() string { return filepath.Join(filepath.Dir(path), "network_settings.json") }
func loadNetwork() error {
	b, e := os.ReadFile(configFile())
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var v core.NetworkSettings
	if e = json.Unmarshal(b, &v); e != nil {
		return e
	}
	if e = v.Validate(); e != nil {
		return e
	}
	netConfig = v
	return nil
}

type ieProxy struct {
	AutoDetect                        int32
	AutoConfigURL, Proxy, ProxyBypass uintptr
}

func wideString(a uintptr) string {
	if a == 0 {
		return ""
	}
	var b []uint16
	for i := 0; i < 32768; i++ {
		v := *(*uint16)(unsafe.Pointer(a + uintptr(i*2)))
		if v == 0 {
			break
		}
		b = append(b, v)
	}
	return syscall.UTF16ToString(b)
}
func staticProxy() (string, string) {
	var v ieProxy
	d := syscall.NewLazyDLL("winhttp.dll")
	r, _, _ := d.NewProc("WinHttpGetIEProxyConfigForCurrentUser").Call(uintptr(unsafe.Pointer(&v)))
	if r == 0 {
		return "", "系统静态代理不可读，将检查环境变量"
	}
	defer func() {
		for _, p := range []uintptr{v.AutoConfigURL, v.Proxy, v.ProxyBypass} {
			if p != 0 {
				call(k, "GlobalFree", p)
			}
		}
	}()
	s := wideString(v.Proxy)
	if s != "" {
		return s, "Windows 静态代理"
	}
	if v.AutoConfigURL != 0 || v.AutoDetect != 0 {
		return "", "未解析 PAC / 自动代理；如失败请设置手动代理"
	}
	return "", "系统无静态代理，使用环境变量或直连"
}
func initNetwork() error {
	if e := loadNetwork(); e != nil {
		return fmt.Errorf("网络配置读取失败: %w", e)
	}
	raw, note := staticProxy()
	netNote = note
	if netConfig.Mode != "system" {
		netNote = netConfig.Mode
	}
	c, e := core.HTTPClient(netConfig, raw, 12*time.Second)
	if e != nil {
		return e
	}
	netClient = c
	endpointName = netConfig.Endpoint()
	return nil
}

var netH uintptr
var netFields = map[int]uintptr{}

func nc(id int, cl, txt string, x, y, w, h int, style uintptr) {
	v := call(u, "CreateWindowExW", 0, p(cl), p(txt), WSCHILD|WSVISIBLE|style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), netH, uintptr(id), 0, 0)
	netFields[id] = v
	call(u, "SendMessageW", v, 0x30, font, 1)
}
func ng(id int) string {
	b := make([]uint16, 1024)
	call(u, "GetWindowTextW", netFields[id], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b)
}
func networkWnd(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case 0x111:
		switch int(w & 0xffff) {
		case 306:
			regions := []string{"Global", "US", "EU"}
			modes := []string{"system", "direct", "manual"}
			a := int(call(u, "SendMessageW", netFields[302], 0x147, 0, 0))
			b := int(call(u, "SendMessageW", netFields[304], 0x147, 0, 0))
			if a < 0 || a >= len(regions) || b < 0 || b >= len(modes) {
				return 0
			}
			v := core.NetworkSettings{Region: regions[a], Mode: modes[b], Proxy: ng(305)}
			if e := v.Validate(); e != nil {
				msg(h, e.Error(), 0x30)
				return 0
			}
			if e := os.MkdirAll(filepath.Dir(configFile()), 0700); e != nil {
				msg(h, e.Error(), 0x10)
				return 0
			}
			data, _ := json.MarshalIndent(v, "", "  ")
			if e := os.WriteFile(configFile(), data, 0600); e != nil {
				msg(h, e.Error(), 0x10)
				return 0
			}
			mu.Lock()
			st.Armed = false
			st.Log("网络配置已更新，重启后生效")
			persist()
			mu.Unlock()
			msg(h, "网络设置已保存。请关闭并重新打开软件，新的连接设置才会生效。", 0x40)
			call(u, "DestroyWindow", h)
			netH = 0
			return 0
		case 307:
			call(u, "DestroyWindow", h)
			netH = 0
			return 0
		}
	case 0x10:
		call(u, "DestroyWindow", h)
		netH = 0
		return 0
	}
	return call(u, "DefWindowProcW", h, uintptr(m), w, l)
}
func showNetwork() {
	if netH != 0 {
		call(u, "SetForegroundWindow", netH)
		return
	}
	inst := call(k, "GetModuleHandleW", 0)
	cl := "BanGodNetwork13"
	w := wc{Size: uint32(unsafe.Sizeof(wc{})), Proc: syscall.NewCallback(networkWnd), Instance: inst, Cursor: call(u, "LoadCursorW", 0, 32512), Background: 6, Class: p(cl)}
	call(u, "RegisterClassExW", uintptr(unsafe.Pointer(&w)))
	netH = call(u, "CreateWindowExW", 0, p(cl), p("行情连接设置"), 0x00CA0000, 0x80000000, 0x80000000, 670, 390, hwnd, 0, inst, 0)
	if netH == 0 {
		return
	}
	nc(301, "STATIC", "OKX 注册区域", 24, 24, 160, 26, 0)
	nc(302, "COMBOBOX", "", 200, 20, 420, 140, 3|0x200000)
	nc(303, "STATIC", "网络连接方式", 24, 70, 160, 26, 0)
	nc(304, "COMBOBOX", "", 200, 66, 420, 140, 3|0x200000)
	nc(308, "STATIC", "手动代理地址", 24, 116, 160, 26, 0)
	nc(305, "EDIT", netConfig.Proxy, 200, 112, 420, 30, 0x00800000|0x80)
	for i, s := range []string{"全球站 Global", "美国 US", "欧洲 EU"} {
		call(u, "SendMessageW", netFields[302], 0x143, 0, p(s))
		if []string{"Global", "US", "EU"}[i] == netConfig.Region {
			call(u, "SendMessageW", netFields[302], 0x14e, uintptr(i), 0)
		}
	}
	for i, s := range []string{"系统代理（静态）", "直接连接", "手动代理"} {
		call(u, "SendMessageW", netFields[304], 0x143, 0, p(s))
		if []string{"system", "direct", "manual"}[i] == netConfig.Mode {
			call(u, "SendMessageW", netFields[304], 0x14e, uintptr(i), 0)
		}
	}
	nc(309, "STATIC", "例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080", 24, 160, 600, 42, 0)
	nc(310, "STATIC", "系统模式不解析 PAC 脚本。代理端口请以你的代理客户端为准。", 24, 210, 600, 45, 0)
	nc(306, "BUTTON", "保存设置", 350, 274, 130, 36, 0)
	nc(307, "BUTTON", "取消", 490, 274, 130, 36, 0)
	call(u, "ShowWindow", netH, 5)
}
