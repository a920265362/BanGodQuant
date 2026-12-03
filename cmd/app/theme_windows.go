package main

import (
	"unsafe"
)

type drawItem struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	Hwnd, HDC                                     uintptr
	R                                             rect
	Data                                          uintptr
}

func color(r, g, b uintptr) uintptr { return r | (g << 8) | (b << 16) }
func buttonDraw(l uintptr) uintptr {
	d := (*drawItem)(unsafe.Pointer(l))
	if d.CtlType != 4 {
		return 0
	}
	bg := color(38, 53, 71)
	fg := color(224, 233, 244)
	if d.CtlID == 101 {
		bg = color(17, 132, 110)
		fg = color(255, 255, 255)
	}
	if d.CtlID == 103 {
		bg = color(105, 47, 56)
	}
	if d.ItemState&4 != 0 {
		bg = color(37, 43, 54)
		fg = color(110, 124, 142)
	} else if d.ItemState&1 != 0 {
		bg = color(24, 90, 107)
	}
	b := call(g, "CreateSolidBrush", bg)
	call(u, "FillRect", d.HDC, uintptr(unsafe.Pointer(&d.R)), b)
	call(g, "DeleteObject", b)
	call(g, "SetBkMode", d.HDC, 1)
	call(g, "SetTextColor", d.HDC, fg)
	old := call(g, "SelectObject", d.HDC, font)
	text := get(int(d.CtlID))
	call(u, "DrawTextW", d.HDC, p(text), ^uintptr(0), uintptr(unsafe.Pointer(&d.R)), 0x25)
	if old != 0 {
		call(g, "SelectObject", d.HDC, old)
	}
	if d.ItemState&0x10 != 0 {
		r := d.R
		r.L += 3
		r.T += 3
		r.R -= 3
		r.B -= 3
		call(u, "DrawFocusRect", d.HDC, uintptr(unsafe.Pointer(&r)))
	}
	return 1
}
