package main

import (
	"bangod/core"
	"context"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var apiH uintptr
var apiControls = map[int]uintptr{}
var apiMu sync.Mutex
var apiResult string
var apiBusy bool
var apiGeneration uint64
var apiCancel context.CancelFunc

func apiControl(id int, cl, label string, x, y, w, h int, style uintptr) {
	v := call(u, "CreateWindowExW", 0, p(cl), p(label), WSCHILD|WSVISIBLE|style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), apiH, uintptr(id), 0, 0)
	apiControls[id] = v
	call(u, "SendMessageW", v, 0x30, font, 1)
}
func apiGet(id int) string {
	buf := make([]uint16, 257)
	call(u, "GetWindowTextW", apiControls[id], uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}
func apiSet(id int, s string) { call(u, "SetWindowTextW", apiControls[id], p(s)) }
func apiWnd(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case 0x138, 0x133:
		call(g, "SetTextColor", w, 0x00e6e1d9)
		call(g, "SetBkColor", w, 0x002e2117)
		return panelBrush
	case 0x111:
		switch int(w & 0xffff) {
		case 208:
			apiMu.Lock()
			if apiBusy {
				apiMu.Unlock()
				return 0
			}
			creds := readAPICred()
			apiBusy = true
			apiResult = "正在连接 OKX（仅查询账户）…"
			gen := apiGeneration
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			apiCancel = cancel
			apiMu.Unlock()
			call(u, "EnableWindow", apiControls[208], 0)
			go func() {
				defer cancel()
				a, e := core.CheckAccount(ctx, creds, netConfig, netClient)
				v := a.Summary()
				apiMu.Lock()
				defer apiMu.Unlock()
				if gen != apiGeneration {
					return
				}
				if e != nil {
					v = core.NetworkError(e)
				}
				apiResult = v
				accountStatus = v
				apiBusy = false
			}()
		case 213:
			if e := storeCred(readAPICred()); e != nil {
				msg(h, e.Error(), 0x30)
			} else {
				msg(h, "已使用当前 Windows 用户的 DPAPI 加密保存。重启后可恢复。", 0x40)
			}
		case 214:
			if msg(h, "删除本地已保存的 API 密钥？", 0x24) == 6 {
				if e := os.Remove(credPath()); e != nil && !os.IsNotExist(e) {
					msg(h, "删除失败", 0x30)
					return 0
				}
				for _, id := range []int{202, 204, 206} {
					apiSet(id, "")
				}
			}
		case 209:
			apiSet(202, "")
			apiSet(204, "")
			apiSet(206, "")
		case 210:
			call(u, "SendMessageW", h, 0x10, 0, 0)
		}
		return 0
	case 0x113:
		apiMu.Lock()
		r, b := apiResult, apiBusy
		apiMu.Unlock()
		apiSet(211, r)
		call(u, "EnableWindow", apiControls[208], map[bool]uintptr{true: 0, false: 1}[b])
		return 0
	case 0x10:
		apiMu.Lock()
		apiGeneration++
		if apiCancel != nil {
			apiCancel()
		}
		apiBusy = false
		apiResult = ""
		apiMu.Unlock()
		for _, id := range []int{202, 204, 206} {
			apiSet(id, "")
		}
		call(u, "DestroyWindow", h)
		apiH = 0
		apiControls = map[int]uintptr{}
		return 0
	}
	return call(u, "DefWindowProcW", h, uintptr(m), w, l)
}
func showAPI() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if apiH != 0 {
		call(u, "SetForegroundWindow", apiH)
		return
	}
	inst := call(k, "GetModuleHandleW", 0)
	class := "BanGodAPISettings"
	w := wc{Size: uint32(unsafe.Sizeof(wc{})), Proc: syscall.NewCallback(apiWnd), Instance: inst, Cursor: call(u, "LoadCursorW", 0, 32512), Background: bgBrush, Class: p(class)}
	call(u, "RegisterClassExW", uintptr(unsafe.Pointer(&w)))
	apiH = call(u, "CreateWindowExW", 0, p(class), p("OKX API 账户管理 | 实盘鉴权只读"), 0x00CA0000, 0x80000000, 0x80000000, 650, 510, hwnd, 0, inst, 0)
	if apiH == 0 {
		msg(hwnd, "无法创建 API 配置窗口", 0x30)
		return
	}
	apiMu.Lock()
	apiResult = "等待连接测试"
	apiGeneration++
	apiMu.Unlock()
	apiControl(200, "STATIC", "OKX API  /  账户连接测试", 20, 14, 590, 30, 0)
	call(u, "SendMessageW", apiControls[200], 0x30, titleFont, 1)
	apiControl(201, "STATIC", "API Key", 20, 62, 140, 28, 0)
	apiControl(202, "EDIT", "", 168, 60, 440, 30, 0x00800000|0x80|0x20)
	apiControl(203, "STATIC", "Secret Key", 20, 104, 140, 28, 0)
	apiControl(204, "EDIT", "", 168, 102, 440, 30, 0x00800000|0x80|0x20)
	apiControl(205, "STATIC", "Passphrase", 20, 146, 140, 28, 0)
	apiControl(206, "EDIT", "", 168, 144, 440, 30, 0x00800000|0x80|0x20)
	for _, id := range []int{202, 204, 206} {
		call(u, "SendMessageW", apiControls[id], 0xc5, 256, 0)
	}
	apiControl(207, "BUTTON", "OKX 模拟账户（取消勾选 = 真实账户）", 20, 190, 580, 30, 3)
	call(u, "SendMessageW", apiControls[207], 0xf1, 1, 0)
	apiControl(208, "BUTTON", "测试连接", 20, 236, 175, 36, 0)
	apiControl(209, "BUTTON", "清除密钥", 205, 236, 175, 36, 0)
	apiControl(210, "BUTTON", "关闭", 390, 236, 218, 36, 0)
	apiControl(211, "EDIT", "等待连接测试", 20, 288, 588, 65, 0x00800000|0x0004|0x0800|0x00200000|0x0040)
	apiControl(212, "STATIC", "密钥仅在当前 Windows 用户下加密保存。实盘须通过单仓预检。", 20, 420, 588, 45, 0)
	apiControl(213, "BUTTON", "加密保存", 20, 365, 280, 36, 0)
	apiControl(214, "BUTTON", "删除已保存密钥", 312, 365, 296, 36, 0)
	if c, e := loadCred(); e == nil {
		apiSet(202, c.Key)
		apiSet(204, c.Secret)
		apiSet(206, c.Passphrase)
		v := uintptr(0)
		if c.Demo {
			v = 1
		}
		call(u, "SendMessageW", apiControls[207], 0xf1, v, 0)
		apiMu.Lock()
		apiResult = "已恢复加密保存的账户，请测试连接"
		apiMu.Unlock()
	} else if !os.IsNotExist(e) {
		apiMu.Lock()
		apiResult = "密钥无法解密，请重新配置"
		apiMu.Unlock()
	}
	call(u, "ShowWindow", apiH, 5)
	call(u, "SetTimer", apiH, 1, 500, 0)
}

var accountStatus = "未连接账户"

func autoAccount(ctx context.Context) {
	c, e := loadCred()
	if e != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	a, e := core.CheckAccount(ctx, c, netConfig, netClient)
	apiMu.Lock()
	defer apiMu.Unlock()
	if e != nil {
		accountStatus = "已保存密钥，连接失败: " + core.NetworkError(e)
	} else {
		accountStatus = a.Summary()
	}
}
