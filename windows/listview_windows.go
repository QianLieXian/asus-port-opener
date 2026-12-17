package main

import (
	"syscall"
	"unsafe"
)

type lvCol struct {
	mask                                    uint32
	format, width                           int32
	text                                    *uint16
	max, sub, image, order, min, def, ideal int32
}
type lvItem struct {
	mask                   uint32
	item, sub              int32
	state, stateMask       uint32
	text                   *uint16
	max, image             int32
	param                  uintptr
	indent, group          int32
	cols                   uint32
	colIndices, colFormats uintptr
	groupIndex             int32
}
type lvChange struct {
	hwnd, id                    uintptr
	code                        uint32
	item, sub                   int32
	newState, oldState, changed uint32
	x, y                        int32
	param                       uintptr
}

func createPortList(parent uintptr) uintptr {
	d := struct{ size, flags uint32 }{8, 1}
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&d)))
	h := resultCtl(parent, "SysListView32", "", 102, 0x1000D, 0x200)
	send.Call(h, 0x1036, 0x24, 0x24) // LVS_EX_CHECKBOXES | LVS_EX_FULLROWSELECT
	c := lvCol{mask: 6, width: 840, text: utf("协议与端口     /     规则链     /     可关闭状态")}
	send.Call(h, 0x1061, 0, uintptr(unsafe.Pointer(&c))) // InsertColumnW
	return h
}
func lvAppend(h uintptr, i int, s string) {
	item := lvItem{mask: 1, item: int32(i), text: utf(s)}
	send.Call(h, 0x104D, 0, uintptr(unsafe.Pointer(&item))) // InsertItemW
}
func lvState(h uintptr, i int, state, mask uint32) {
	item := lvItem{state: state, stateMask: mask}
	send.Call(h, 0x102B, uintptr(i), uintptr(unsafe.Pointer(&item)))
}
func lvChecked(h uintptr, i int) bool {
	n, _, _ := send.Call(h, 0x102C, uintptr(i), 0xF000)
	return n == 0x2000
}
func lvFocused(h uintptr) int {
	n, _, _ := send.Call(h, 0x100C, ^uintptr(0), 2)
	return int(int32(n))
}
