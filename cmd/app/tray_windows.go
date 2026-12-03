package main

import (
	"syscall"
	"unsafe"
)

var shell = syscall.NewLazyDLL("shell32.dll")
var trayAdded bool
var appIcon uintptr
var taskbarCreated uint32

const trayEvent = 0x8001

type notifyIcon struct {
	Size                uint32
	Hwnd                uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Timeout             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	Guid                [16]byte
	Balloon             uintptr
}

func trayData() notifyIcon {
	n := notifyIcon{Hwnd: hwnd, ID: 1, Flags: 7, Callback: trayEvent, Icon: appIcon}
	n.Size = uint32(unsafe.Sizeof(n))
	copy(n.Tip[:], syscall.StringToUTF16("BanGod Quant · V9.0-A"))
	return n
}
func addTray() bool {
	n := trayData()
	trayAdded = call(shell, "Shell_NotifyIconW", 0, uintptr(unsafe.Pointer(&n))) != 0
	return trayAdded
}
func removeTray() {
	n := trayData()
	call(shell, "Shell_NotifyIconW", 2, uintptr(unsafe.Pointer(&n)))
	trayAdded = false
}
func restoreWindow() { call(u, "ShowWindow", hwnd, 9); call(u, "SetForegroundWindow", hwnd) }
func trayMenu() {
	m := call(u, "CreatePopupMenu")
	if m == 0 {
		return
	}
	defer call(u, "DestroyMenu", m)
	for _, v := range []struct {
		id   uintptr
		name string
	}{{300, "显示主界面"}, {102, "暂停新开仓"}, {107, "API 账户设置"}, {301, "彻底退出"}} {
		call(u, "AppendMenuW", m, 0, v.id, p(v.name))
	}
	var pt struct{ X, Y int32 }
	call(u, "GetCursorPos", uintptr(unsafe.Pointer(&pt)))
	call(u, "SetForegroundWindow", hwnd)
	cmd := call(u, "TrackPopupMenu", m, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	if cmd != 0 {
		call(u, "PostMessageW", hwnd, 0x111, cmd, 0)
	}
	call(u, "PostMessageW", hwnd, 0, 0, 0)
}
func closeToTray(h uintptr) {
	mu.Lock()
	persist()
	mu.Unlock()
	if !trayAdded && !addTray() {
		call(u, "ShowWindow", h, 6)
		msg(h, "托盘不可用，已最小化到任务栏。", 0x30)
		return
	}
	call(u, "ShowWindow", h, 0)
}
func exitApp(h uintptr) {
	if liveBusy() {
		livePause()
		msg(h, "实盘监控尚在运行，已暂停新开仓。请在OKX核对持仓和止损，等待监控结束。", 0x30)
		return
	}
	if liveHasJournal() && msg(h, "仍有实盘未核销日志，退出不会取消交易所订单。确认已核对止损？", 0x34) != 6 {
		return
	}
	if msg(h, "彻底退出将停止本地行情与模拟止损监控。确认退出？", 0x24) != 6 {
		return
	}
	cancel()
	mu.Lock()
	st.Armed = false
	persist()
	mu.Unlock()
	removeTray()
	call(u, "DestroyWindow", h)
}
