package main

import (
	"bangod/core"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var u = syscall.NewLazyDLL("user32.dll")
var k = syscall.NewLazyDLL("kernel32.dll")
var g = syscall.NewLazyDLL("gdi32.dll")

func p(s string) uintptr { return uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(s))) }
func call(d *syscall.LazyDLL, n string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(n).Call(a...)
	return r
}
func set(id int, s string) {
	h := controls[id]
	if h != 0 && lastText[id] != s {
		call(u, "SetWindowTextW", h, p(s))
		lastText[id] = s
	}
}

var lastText = map[int]string{}

func msg(h uintptr, s string, style uintptr) uintptr {
	return call(u, "MessageBoxW", h, p(s), p("BanGod Quant"), style)
}

type rect struct{ L, T, R, B int32 }
type message struct {
	H       uintptr
	M       uint32
	W, L    uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}
type wc struct {
	Size, Style                                            uint32
	Proc                                                   uintptr
	ClsExtra, WndExtra                                     int32
	Instance, Icon, Cursor, Background, Menu, Class, Small uintptr
}

var hwnd, font, largeFont, titleFont, bgBrush, panelBrush uintptr
var histStatus, quoteStatus, auxStatus = "等待预热", "等待报价", "等待校验"
var progress int
var specAt time.Time
var specStatus = "等待规格"
var latestBoundary int64
var quoteOK, historyOK, specOK bool
var endpointName = "www.okx.com"
var controls = map[int]uintptr{}
var mu sync.Mutex
var st *core.State
var path, status = "", "正在连接 OKX…"
var ready bool
var cancel context.CancelFunc

const WSCHILD = 0x40000000
const WSVISIBLE = 0x10000000

func control(id int, cl, label string, x, y, w, h int, style uintptr) {
	if cl == "BUTTON" {
		style |= 0x0b | 0x10000
	}
	v := call(u, "CreateWindowExW", 0, p(cl), p(label), WSCHILD|WSVISIBLE|style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), hwnd, uintptr(id), 0, 0)
	controls[id] = v
	call(u, "SendMessageW", v, 0x30, font, 1)
}
func get(id int) string {
	buf := make([]uint16, 256)
	call(u, "GetWindowTextW", controls[id], uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}
func persist() {
	if e := core.Save(path, st); e != nil {
		st.Armed = false
		st.Halt = "保存失败，禁止开仓"
		status = st.Halt + ": " + e.Error()
		ready = false
	}
}
func failLocked(reason string) {
	ready = false
	if st.Armed {
		st.Armed = false
		st.Halt = reason
		st.Log(reason)
		persist()
	}
}
func pauseForError(reason string) { mu.Lock(); defer mu.Unlock(); failLocked(reason) }
func checkReadyLocked() {
	now := time.Now().UnixMilli()
	ready = specOK && quoteOK && historyOK && latestBoundary == now/core.Step*core.Step && now-st.LastTick <= 30000 && now-st.LastTick >= -5000
	if !ready && st.Armed && (!quoteOK || !historyOK || now-st.LastTick > 30000) {
		failLocked("行情异常，已暂停新开仓")
	}
}
func tickLoop(ctx context.Context) {
	clients := []*core.Client{core.NewMarketClient(netConfig.Endpoint(), netClient, market.ID)}
	host, _ := url.Parse(netConfig.Endpoint())
	names := []string{host.Host}
	idx := 0
	for ctx.Err() == nil {
		begin := time.Now()
		mu.Lock()
		needSpec := !specOK || time.Since(specAt) > 15*time.Minute
		mu.Unlock()
		if needSpec {
			spec, err := clients[idx].Instrument(ctx)
			mu.Lock()
			if err == nil {
				st.Spec = spec
				specOK = true
				specAt = time.Now()
				specStatus = fmt.Sprintf("最小 %.8g BTC | 步长 %.8g BTC", spec.Min*spec.Contract, spec.Lot*spec.Contract)
			} else {
				specOK = false
				specStatus = "产品规格: " + core.SafeError(err)
				failLocked("产品规格不可用，暂停开仓")
			}
			mu.Unlock()
		}
		price, t, e := clients[idx].Ticker(ctx)
		if ctx.Err() != nil {
			return
		}
		mu.Lock()
		if e != nil {
			quoteOK = false
			quoteStatus = names[idx] + " | " + core.SafeError(e)
			failLocked("报价异常，暂停新开仓")
			idx = (idx + 1) % len(clients)
		} else {
			quoteOK = true
			endpointName = names[idx]
			quoteStatus = fmt.Sprintf("已连接  ·  %d ms  ·  %s UTC", time.Since(begin).Milliseconds(), time.UnixMilli(t).UTC().Format("15:04:05"))
			st.Tick(price, t)
			persist()
			checkReadyLocked()
		}
		mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
func historyLoop(ctx context.Context) {
	cache := filepath.Join(filepath.Dir(path), "okx_"+market.ID+"_4h_cache.json")
	bars, e := core.ReadMarketCache(cache, market.ID)
	mu.Lock()
	if e == nil {
		progress = len(bars)
		histStatus = "已读取缓存，正在校验最新K线"
	} else {
		histStatus = "正在下载历史K线"
	}
	mu.Unlock()
	clients := []*core.Client{core.NewMarketClient(netConfig.Endpoint(), netClient, market.ID)}
	idx := 0
	for ctx.Err() == nil {
		c := clients[idx]
		var b []core.Bar
		if len(bars) > 0 {
			b, e = c.Refresh(ctx, bars)
			if e != nil {
				bars = nil
			}
		}
		if len(bars) == 0 {
			b, e = c.HistoryProgress(ctx, func(n int) {
				mu.Lock()
				progress = n
				histStatus = fmt.Sprintf("历史预热 %d / %d 根", n, core.Warmup)
				mu.Unlock()
			})
		}
		if ctx.Err() != nil {
			return
		}
		if e == nil {
			boundary, sg, m, er := core.Analyze(b)
			e = er
			if e == nil {
				now := time.Now().UnixMilli()
				expected := now / core.Step * core.Step
				if boundary > expected || boundary < expected-core.Step || (boundary < expected && now-expected > 120000) {
					e = fmt.Errorf("闭合K线过期：%s UTC", time.UnixMilli(boundary).UTC().Format("01-02 15:04"))
					bars = nil
				} else {
					bars = b
					cacheErr := core.WriteMarketCache(cache, market.ID, bars)
					mu.Lock()
					progress = len(bars)
					historyOK = true
					latestBoundary = boundary
					histStatus = fmt.Sprintf("%d 根  ·  %s UTC", len(bars), time.UnixMilli(boundary).UTC().Format("01-02 15:04"))
					if cacheErr != nil {
						histStatus += " | 缓存写入失败"
					}
					checkReadyLocked()
					if quoteOK && st.Price > 0 && now-st.LastTick <= 30000 && boundary == expected {
						if !ready {
							st.Armed = false
						}
						st.OnBar(boundary, sg, m, st.Price, now)
						publishLive(liveBar{boundary, sg, m, st.Price, now})
						persist()
					}
					mu.Unlock()
				}
			}
		}
		if e != nil {
			mu.Lock()
			historyOK = false
			histStatus = core.SafeError(e)
			failLocked("K线异常，暂停新开仓")
			mu.Unlock()
			idx = (idx + 1) % len(clients)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}
func auxiliaryLoop(ctx context.Context) {
	for ctx.Err() == nil {
		v, e := core.ConfiguredBybitQuote(ctx, netClient)
		if ctx.Err() != nil {
			return
		}
		mu.Lock()
		if e != nil {
			auxStatus = "不可用（不影响主源）: " + core.SafeError(e)
		} else {
			auxStatus = fmt.Sprintf("%.2f USDT | 仅校验，不参与成交", v)
			if st.Price > 0 && quoteOK {
				auxStatus += fmt.Sprintf(" | 价差 %+.2f%%", (v/st.Price-1)*100)
			}
		}
		mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}
func render() {
	mu.Lock()
	defer mu.Unlock()
	if st == nil {
		return
	}
	mode := "暂停新开仓"
	if st.Armed {
		mode = "运行中（本地模拟）"
	}
	if st.Halt != "" {
		mode += " | " + st.Halt
	}
	checkReadyLocked()
	set(10, "OKX 报价  ·  "+quoteStatus)
	set(17, "历史 K 线  ·  "+histStatus)
	set(18, "Bybit 校验  ·  "+auxStatus)
	set(19, fmt.Sprintf("预热 %d / %d | 产品规格 %s | %s", progress, core.Warmup, map[bool]string{true: "就绪", false: "未就绪"}[specOK], map[bool]string{true: "行情就绪", false: "禁止开仓"}[ready]))
	call(u, "EnableWindow", controls[101], map[bool]uintptr{true: 1, false: 0}[ready && !st.Armed])
	apiMu.Lock()
	acct := accountStatus
	apiMu.Unlock()
	set(11, mode+" | "+acct)
	liveMu.Lock()
	ls, lr := liveStatus, liveRunning
	liveMu.Unlock()
	set(38, ls)
	call(u, "EnableWindow", controls[111], map[bool]uintptr{true: 1, false: 0}[ready && !lr && !st.Armed])
	call(u, "EnableWindow", controls[101], map[bool]uintptr{true: 1, false: 0}[ready && !lr && !st.Armed])
	price := "--"
	eq := st.Cash
	if st.Price > 0 {
		price = fmt.Sprintf("%.2f USDT", st.Price)
		eq = st.Equity(st.Price)
	}
	set(12, price)
	set(13, fmt.Sprintf("%.2f USDT", eq))
	set(20, fmt.Sprintf("%+.2f%%", (eq/st.Capital-1)*100))
	set(21, fmt.Sprintf("%.2f%%", st.DD*100))
	set(14, fmt.Sprintf("持仓 %d 笔   已平仓 %d 笔   初始本金 %.2f USDT", len(st.Positions), len(st.Trades), st.Capital))
	var lines []string
	for _, v := range st.Positions {
		side := "多"
		if v.Side < 0 {
			side = "空"
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %s  %.6f BTC  入场 %.2f  止损 %.2f", v.TF, side, v.Kind, v.Qty, v.Entry, v.Stop))
	}
	if len(lines) == 0 {
		lines = append(lines, "暂无模拟持仓")
	}
	set(15, strings.Join(lines, "\r\n"))
	lines = nil
	for i := len(st.Events) - 1; i >= 0 && i >= len(st.Events)-30; i-- {
		lines = append(lines, st.Events[i])
	}
	set(16, strings.Join(lines, "\r\n"))
}
func wnd(h uintptr, m uint32, w, l uintptr) uintptr {
	if m == taskbarCreated && taskbarCreated != 0 {
		addTray()
		return 0
	}
	switch m {
	case 0x2b:
		return buttonDraw(l)
	case 0x138, 0x133:
		// Color native read-only edit and static controls.
		call(g, "SetTextColor", w, 0x00e6e1d9)
		call(g, "SetBkColor", w, 0x00251912)
		return panelBrush
	case 0x111:
		id := int(w & 0xffff)
		switch id {
		case 111:
			if apiH != 0 {
				msg(h, "请先关闭API配置窗口。", 0x30)
				return 0
			}
			startLive(h)
		case 112:
			clearLiveJournal(h)
		case 101:
			if liveBusy() {
				msg(h, "请先结束实盘监控。", 0x30)
				return 0
			}
			mu.Lock()
			if !ready || time.Now().UnixMilli()-st.LastTick > 30000 {
				mu.Unlock()
				msg(h, "行情尚未就绪。请查看行情数据中心的连接原因及预热进度。", 0x30)
				return 0
			}
			st.Armed = true
			st.Halt = ""
			st.Log("手动启动模拟策略")
			persist()
			mu.Unlock()
		case 102:
			livePause()
			mu.Lock()
			st.Armed = false
			st.Log("暂停新开仓，已有模拟持仓仍监控")
			persist()
			mu.Unlock()
		case 103:
			if msg(h, "确认按最新报价平掉所有模拟持仓？", 0x24) == 6 {
				mu.Lock()
				if st.Price > 0 && time.Now().UnixMilli()-st.LastTick <= 30000 {
					st.Armed = false
					for len(st.Positions) > 0 {
						st.Close(0, st.Price, time.Now().UnixMilli(), "手动平仓")
					}
					st.Mark()
					persist()
				} else {
					mu.Unlock()
					msg(h, "报价已过期，不能模拟成交。", 0x30)
					return 0
				}
				mu.Unlock()
			}
		case 104:
			if msg(h, "重置本地模拟账户？原记录会清空。", 0x24) == 6 {
				v, e := strconv.ParseFloat(get(105), 64)
				if e != nil || !(v >= 10 && v <= 1e9) {
					msg(h, "请输入10至10亿之间的模拟本金。", 0x30)
					return 0
				}
				mu.Lock()
				if len(st.Positions) > 0 {
					mu.Unlock()
					msg(h, "请先平掉模拟持仓。", 0x30)
					return 0
				}
				old := st
				st = core.New(v)
				st.Market = market.ID
				st.Leverage = market.Leverage
				st.RequireSpec = true
				st.Spec = old.Spec
				st.LastBar = old.LastBar
				st.LastTick = old.LastTick
				st.Price = old.Price
				st.Log("重置模拟账户")
				persist()
				mu.Unlock()
			}
		case 110:
			if liveBusy() || liveHasJournal() {
				msg(h, "实盘监控或日志未核对，禁止切换市场。", 0x30)
				return 0
			}
			chooseMarket(h)
		case 300:
			restoreWindow()
		case 301:
			exitApp(h)
			return 0
		case 107:
			if liveBusy() {
				msg(h, "请先结束实盘监控。", 0x30)
				return 0
			}
			showAPI()
		case 108:
			if liveBusy() {
				msg(h, "请先结束实盘监控。", 0x30)
				return 0
			}
			showNetwork()
		case 109:
			mu.Lock()
			detail := "产品规格: " + specStatus + "\r\n\r\n报价: " + quoteStatus + "\r\n\r\n历史: " + histStatus + "\r\n\r\n辅助: " + auxStatus + "\r\n\r\n网络: " + netNote
			mu.Unlock()
			msg(h, detail, 0x40)
		case 106:
			call(syscall.NewLazyDLL("shell32.dll"), "ShellExecuteW", 0, p("open"), p(filepath.Dir(path)), 0, 0, 1)
		}
		render()
		return 0
	case 0x113:
		render()
		return 0
	case 0x10:
		closeToTray(h)
		return 0
	case trayEvent:
		if l == 0x203 || l == 0x202 {
			restoreWindow()
		} else if l == 0x205 {
			trayMenu()
		}
		return 0
	case 2:
		call(u, "PostQuitMessage", 0)
		return 0
	}
	return call(u, "DefWindowProcW", h, uintptr(m), w, l)
}
func main() {
	runtime.LockOSThread()
	call(u, "SetProcessDPIAware")
	mutex, _, err := k.NewProc("CreateMutexW").Call(0, 0, p("Local\\BanGodQuantNativeV11"))
	if mutex == 0 || err == syscall.Errno(183) {
		msg(0, "程序已启动，请勿重复运行。", 0x30)
		return
	}
	defer call(k, "CloseHandle", mutex)
	base, e := os.UserConfigDir()
	if e != nil {
		msg(0, e.Error(), 0x10)
		return
	}
	path = filepath.Join(base, "BanGodQuant", "native_state.json")
	if e = loadMarket(); e != nil {
		msg(0, e.Error(), 0x10)
		return
	}
	if market.ID == "BTC-USDT" {
		path = filepath.Join(base, "BanGodQuant", "spot_state.json")
	}
	st, e = core.Load(path)
	if e != nil {
		msg(0, "读取数据失败，未覆盖原文件："+e.Error(), 0x10)
		return
	}
	st.Market = market.ID
	st.Leverage = market.Leverage
	st.RequireSpec = true
	if e = initNetwork(); e != nil {
		msg(0, e.Error()+"\r\n请检查网络配置文件，或删除 network_settings.json 后重试。", 0x10)
		return
	}
	ctx, c := context.WithCancel(context.Background())
	cancel = c
	defer c()
	inst := call(k, "GetModuleHandleW", 0)
	class := "BanGodQuantNative"
	bgBrush = call(g, "CreateSolidBrush", 0x00251912)
	panelBrush = call(g, "CreateSolidBrush", 0x00251912)
	appIcon = call(u, "LoadIconW", inst, 101)
	if appIcon == 0 {
		appIcon = call(u, "LoadIconW", 0, 32512)
	}
	taskbarCreated = uint32(call(u, "RegisterWindowMessageW", p("TaskbarCreated")))
	w := wc{Size: uint32(unsafe.Sizeof(wc{})), Proc: syscall.NewCallback(wnd), Instance: inst, Cursor: call(u, "LoadCursorW", 0, 32512), Background: bgBrush, Class: p(class), Icon: appIcon, Small: appIcon}
	if call(u, "RegisterClassExW", uintptr(unsafe.Pointer(&w))) == 0 {
		msg(0, "窗口注册失败", 0x10)
		return
	}
	hwnd = call(u, "CreateWindowExW", 0, p(class), p("BanGod Quant 2.1 | 单仓实盘接入验证版"), 0x00CA0000, 0x80000000, 0x80000000, 1050, 790, 0, 0, inst, 0)
	if hwnd == 0 {
		msg(0, "创建窗口失败", 0x10)
		return
	}
	font = call(g, "CreateFontW", uintptr(0xfffffff0), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0, p("Microsoft YaHei UI"))
	if font == 0 {
		font = call(g, "GetStockObject", 17)
	}
	titleFont = call(g, "CreateFontW", uintptr(0xffffffe9), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 0, 0, p("Microsoft YaHei UI"))
	largeFont = call(g, "CreateFontW", uintptr(0xffffffec), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 0, 0, p("Microsoft YaHei UI"))
	control(1, "STATIC", "BanGod Quant  /  V9.0-A", 24, 16, 540, 34, 0)
	control(108, "BUTTON", "网络设置", 650, 16, 164, 34, 0)
	control(107, "BUTTON", "API 账户连接", 830, 16, 174, 34, 0)
	control(11, "STATIC", "暂停新开仓", 24, 55, 980, 24, 0)
	control(31, "STATIC", market.ID, 24, 91, 230, 22, 0)
	control(32, "STATIC", "模拟账户权益", 274, 91, 230, 22, 0)
	control(33, "STATIC", "累计收益率", 524, 91, 230, 22, 0)
	control(34, "STATIC", "最大回撤", 774, 91, 230, 22, 0)
	control(12, "STATIC", "--", 24, 115, 230, 34, 0)
	control(13, "STATIC", "--", 274, 115, 230, 34, 0)
	control(20, "STATIC", "--", 524, 115, 230, 34, 0)
	control(21, "STATIC", "--", 774, 115, 230, 34, 0)
	control(35, "STATIC", "行情连接", 24, 166, 380, 30, 0)
	control(109, "BUTTON", "连接详情", 480, 166, 134, 30, 0)
	control(36, "STATIC", "策略控制", 650, 166, 354, 30, 0)
	control(10, "STATIC", "连接中", 24, 205, 590, 25, 0)
	control(17, "STATIC", "等待预热", 24, 233, 590, 25, 0)
	control(18, "STATIC", "等待辅助报价", 24, 261, 590, 25, 0)
	control(19, "STATIC", "等待数据", 24, 289, 590, 25, 0)
	control(2, "STATIC", "1D / 12H：三段背离 + 均线突破", 650, 205, 354, 25, 0)
	control(3, "STATIC", fmt.Sprintf("4H：均线突破 · 风险 2.5%% / 5%% · %.0fx", market.Leverage), 650, 233, 354, 25, 0)
	control(101, "BUTTON", "启动模拟", 650, 268, 174, 36, 0)
	control(102, "BUTTON", "暂停开仓", 834, 268, 170, 36, 0)
	control(103, "BUTTON", "模拟全平", 650, 314, 174, 34, 0)
	control(106, "BUTTON", "数据目录", 834, 314, 170, 34, 0)
	control(37, "STATIC", "本金输入(U)", 24, 327, 130, 26, 0)
	control(105, "EDIT", "100", 160, 322, 176, 32, 0x00800000|0x80)
	control(104, "BUTTON", "重置本金", 350, 322, 130, 32, 0)
	control(110, "BUTTON", "市场设置", 490, 322, 124, 32, 0)
	control(111, "BUTTON", "启动实盘（单仓）", 650, 365, 174, 36, 0)
	control(112, "BUTTON", "核对实盘日志", 834, 365, 170, 36, 0)
	control(38, "STATIC", "实盘未启动", 24, 410, 980, 26, 0)
	control(14, "STATIC", "持仓 0 笔（模拟）", 24, 444, 980, 26, 0)
	control(15, "EDIT", "暂无模拟持仓", 24, 475, 980, 76, 0x00800000|0x0004|0x0800|0x00200000|0x0040)
	control(5, "STATIC", "运行日志  /  最新在上", 24, 562, 980, 24, 0)
	control(16, "EDIT", "等待行情", 24, 593, 980, 127, 0x00800000|0x0004|0x0800|0x00200000|0x0040)
	for _, id := range []int{1, 35, 36} {
		call(u, "SendMessageW", controls[id], 0x30, titleFont, 1)
	}
	for _, id := range []int{12, 13, 20, 21} {
		call(u, "SendMessageW", controls[id], 0x30, largeFont, 1)
	}

	render()
	call(u, "ShowWindow", hwnd, 5)
	call(u, "UpdateWindow", hwnd)
	addTray()
	call(u, "SetTimer", hwnd, 1, 1000, 0)
	go autoAccount(ctx)
	go tickLoop(ctx)
	go historyLoop(ctx)
	if market.ID == "BTC-USDT-SWAP" {
		go auxiliaryLoop(ctx)
	} else {
		auxStatus = "现货模式不比较合约报价"
	}
	var m message
	for {
		r := call(u, "GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		call(u, "TranslateMessage", uintptr(unsafe.Pointer(&m)))
		call(u, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}
