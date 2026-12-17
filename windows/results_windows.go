package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

type resultWindow struct {
	h, title, sub, input, summary, list, detail, copy, close uintptr
	report                                                   portReport
	diagnostic                                               string
	visible                                                  []int
}

var results *resultWindow
var resultClass = syscall.StringToUTF16Ptr("ASUSPortOpenerResults")
var resultHeaderFont, resultPageBrush, resultWhiteBrush uintptr
var initResultClass bool
var themeInk uintptr = 0x523B24

func loadWindowPalette() {
	if resultPageBrush != 0 {
		return
	}
	high := struct {
		size, flags uint32
		scheme      uintptr
	}{}
	high.size = uint32(unsafe.Sizeof(high))
	r, _, _ := u.NewProc("SystemParametersInfoW").Call(0x42, uintptr(high.size), uintptr(unsafe.Pointer(&high)), 0)
	if r != 0 && high.flags&1 != 0 {
		resultPageBrush, _, _ = u.NewProc("GetSysColorBrush").Call(15)
		resultWhiteBrush, _, _ = u.NewProc("GetSysColorBrush").Call(5)
		themeInk, _, _ = u.NewProc("GetSysColor").Call(18)
	} else {
		resultPageBrush, _, _ = g.NewProc("CreateSolidBrush").Call(0xFAF5EF)
		resultWhiteBrush, _, _ = g.NewProc("CreateSolidBrush").Call(0xFFFFFF)
	}
}
func paintLabel(dc, control, detail uintptr) uintptr {
	g.NewProc("SetBkMode").Call(dc, 1)
	if control == detail {
		return resultWhiteBrush
	}
	g.NewProc("SetTextColor").Call(dc, themeInk)
	return resultPageBrush
}

func set(h uintptr, s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n"), "\x00", "�")
	setText.Call(h, uintptr(unsafe.Pointer(utf(s))))
}
func read(h uintptr) string {
	n, _, _ := u.NewProc("GetWindowTextLengthW").Call(h)
	b := make([]uint16, n+1)
	getText.Call(h, uintptr(unsafe.Pointer(&b[0])), n+1)
	return syscall.UTF16ToString(b)
}
func resultCtl(parent uintptr, cls, label string, id int, style, ex uintptr) uintptr {
	h, _, _ := create.Call(ex, uintptr(unsafe.Pointer(utf(cls))), uintptr(unsafe.Pointer(utf(label))), 0x50000000|style, 0, 0, 0, 0, parent, uintptr(id), 0, 0)
	send.Call(h, 0x30, font, 1)
	return h
}
func newFont(pixels, weight int) uintptr {
	h, _, _ := g.NewProc("CreateFontW").Call(uintptr(-pixels), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(utf("Microsoft YaHei UI"))))
	if h == 0 {
		return font
	}
	return h
}
func showResults(owner uintptr, result, failure string) {
	if results != nil {
		u.NewProc("DestroyWindow").Call(results.h)
	}
	inst, _, _ := k.NewProc("GetModuleHandleW").Call(0)
	if !initResultClass {
		cursor, _, _ := u.NewProc("LoadCursorW").Call(0, 32512)
		loadWindowPalette()
		wc := wndClass{proc: syscall.NewCallback(resultProc), instance: inst, cursor: cursor, background: resultPageBrush, class: uintptr(unsafe.Pointer(resultClass))}
		a, _, _ := u.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
		if a == 0 {
			return
		}
		initResultClass = true
		resultHeaderFont = newFont(25, 700)
	}
	ws := struct{ left, top, right, bottom int32 }{}
	u.NewProc("SystemParametersInfoW").Call(48, 0, uintptr(unsafe.Pointer(&ws)), 0)
	w, h := 960, 690
	if a := int(ws.right-ws.left) - 24; a > 0 && a < w {
		w = a
	}
	if a := int(ws.bottom-ws.top) - 24; a > 0 && a < h {
		h = a
	}
	x, y := int(ws.left)+(int(ws.right-ws.left)-w)/2, int(ws.top)+(int(ws.bottom-ws.top)-h)/2
	hwnd, _, _ := create.Call(0x10000, uintptr(unsafe.Pointer(resultClass)), uintptr(unsafe.Pointer(utf("ASUS 路由器 · IPv4 端口规则"))), 0x00CF0000, uintptr(x), uintptr(y), uintptr(w), uintptr(h), owner, 0, inst, 0)
	if hwnd == 0 {
		return
	}
	rw := &resultWindow{h: hwnd}
	results = rw
	if failure != "" {
		rw.diagnostic = failure + "\n\n" + result
	} else {
		var err error
		rw.report, err = parsePortReport(result)
		if err != nil {
			rw.diagnostic = err.Error() + "\n\n" + result
		}
	}
	rw.title = resultCtl(hwnd, "STATIC", "IPv4 端口规则", 0, 0, 0)
	send.Call(rw.title, 0x30, resultHeaderFont, 1)
	rw.sub = resultCtl(hwnd, "STATIC", "仅显示 INPUT 可达链中明确指定目标端口的放行规则；不代表公网可达。", 0, 0, 0)
	rw.input = resultCtl(hwnd, "EDIT", "", 101, 0x10080, 0x200)
	send.Call(rw.input, 0x1501, 1, uintptr(unsafe.Pointer(utf("筛选端口、协议或规则链，例如 443、UDP"))))
	rw.summary = resultCtl(hwnd, "STATIC", "", 0, 0, 0)
	rw.list = resultCtl(hwnd, "LISTBOX", "", 102, 0x210101, 0x200)
	rw.detail = resultCtl(hwnd, "EDIT", "", 103, 0x201844|0x10000, 0x200)
	rw.copy = resultCtl(hwnd, "BUTTON", "复制筛选结果", 104, 0x10000, 0)
	rw.close = resultCtl(hwnd, "BUTTON", "关闭", 105, 0x10000, 0)
	rw.render()
	rw.layout()
	u.NewProc("ShowWindow").Call(hwnd, 5)
	if rw.diagnostic == "" {
		u.NewProc("SetFocus").Call(rw.input)
	} else {
		u.NewProc("SetFocus").Call(rw.close)
	}
}
func (r *resultWindow) layout() {
	b := struct{ l, t, w, h int32 }{}
	u.NewProc("GetClientRect").Call(r.h, uintptr(unsafe.Pointer(&b)))
	w, h := int(b.w), int(b.h)
	if w == 0 || h == 0 {
		return
	}
	move := func(c uintptr, x, y, w, h int) {
		u.NewProc("MoveWindow").Call(c, uintptr(x), uintptr(y), uintptr(max(1, w)), uintptr(max(1, h)), 1)
	}
	pad := 20
	move(r.title, pad, 16, w-2*pad, 34)
	move(r.sub, pad, 56, w-2*pad, 22)
	move(r.input, pad, 88, w-2*pad, 30)
	move(r.summary, pad, 128, w-2*pad, 24)
	move(r.list, pad, 156, w-2*pad, h-300)
	move(r.detail, pad, h-132, w-2*pad, 74)
	move(r.copy, pad, h-46, 152, 30)
	move(r.close, w-pad-96, h-46, 96, 30)
}
func (r *resultWindow) render() {
	if r.diagnostic != "" {
		set(r.summary, "查询未完成 · 详细原因见下方")
		u.NewProc("EnableWindow").Call(r.input, 0)
		u.NewProc("EnableWindow").Call(r.copy, 0)
		set(r.detail, r.diagnostic)
		return
	}
	query := read(r.input)
	send.Call(r.list, 0xB, 0, 0)
	send.Call(r.list, 0x184, 0, 0)
	r.visible = r.visible[:0]
	for i, row := range r.report.rows {
		if !row.matches(query) {
			continue
		}
		send.Call(r.list, 0x180, 0, uintptr(unsafe.Pointer(utf(row.caption()))))
		r.visible = append(r.visible, i)
	}
	send.Call(r.list, 0xB, 1, 0)
	u.NewProc("InvalidateRect").Call(r.list, 0, 1)
	u.NewProc("EnableWindow").Call(r.copy, uintptr(boolInt(len(r.visible) > 0)))
	summary := fmt.Sprintf("显示 %d / %d 条规则    ·    INPUT 默认策略：%s", len(r.visible), len(r.report.rows), r.report.policy)
	set(r.summary, summary)
	if len(r.visible) == 0 {
		if len(r.report.rows) == 0 {
			set(r.detail, "未发现明确指定目标端口的 TCP/UDP 放行规则。")
		} else {
			set(r.detail, "没有符合筛选条件的规则。试试其他端口或清空筛选框。")
		}
	} else {
		send.Call(r.list, 0x186, 0, 0)
		r.selection()
	}
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func (r *resultWindow) selection() {
	i, _, _ := send.Call(r.list, 0x188, 0, 0)
	if int(i) >= 0 && int(i) < len(r.visible) {
		set(r.detail, r.report.rows[r.visible[i]].raw)
	}
}
func (r *resultWindow) copyResults() {
	var b strings.Builder
	fmt.Fprintf(&b, "INPUT 默认策略: %s\r\n", r.report.policy)
	for _, i := range r.visible {
		row := r.report.rows[i]
		fmt.Fprintf(&b, "%s\r\n%s\r\n", row.caption(), row.raw)
	}
	if copyUnicode(r.h, b.String()) {
		set(r.summary, fmt.Sprintf("已复制 %d 条筛选结果", len(r.visible)))
	} else {
		set(r.summary, "剪贴板暂不可用，请重试")
	}
}
func copyUnicode(h uintptr, s string) bool {
	chars := syscall.StringToUTF16(strings.ReplaceAll(s, "\x00", "�"))
	mem, _, _ := k.NewProc("GlobalAlloc").Call(2, uintptr(len(chars)*2))
	if mem == 0 {
		return false
	}
	ok := false
	defer func() {
		if !ok {
			k.NewProc("GlobalFree").Call(mem)
		}
	}()
	p, _, _ := k.NewProc("GlobalLock").Call(mem)
	if p == 0 {
		return false
	}
	k.NewProc("lstrcpyW").Call(p, uintptr(unsafe.Pointer(&chars[0])))
	k.NewProc("GlobalUnlock").Call(mem)
	opened, _, _ := u.NewProc("OpenClipboard").Call(h)
	if opened == 0 {
		return false
	}
	defer u.NewProc("CloseClipboard").Call()
	u.NewProc("EmptyClipboard").Call()
	t, _, _ := u.NewProc("SetClipboardData").Call(13, mem)
	ok = t != 0
	return ok
}
func resultProc(hwnd uintptr, id uint32, w, l uintptr) uintptr {
	r := results
	if r != nil && r.h == hwnd {
		switch id {
		case 0x24:
			m := (*[10]int32)(unsafe.Pointer(l))
			m[6], m[7] = 560, 490
			return 0
		case 5:
			r.layout()
			return 0
		case 2:
			results = nil
		case 0x138:
			return paintLabel(w, l, r.detail)
		case 0x111:
			c, n := w&0xffff, (w>>16)&0xffff
			switch {
			case c == 101 && n == 0x300:
				r.render()
			case c == 102 && n == 1:
				r.selection()
			case c == 104 && n == 0:
				r.copyResults()
			case (c == 105 || c == 2) && n == 0:
				u.NewProc("DestroyWindow").Call(hwnd)
			}
			return 0
		}
	}
	v, _, _ := def.Call(hwnd, uintptr(id), w, l)
	return v
}
