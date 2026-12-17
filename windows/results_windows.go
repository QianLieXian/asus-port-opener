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
	session                                                  request
	owner, filter, all, none, remove                         uintptr
	rendering                                                bool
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
func showResults(owner uintptr, result, failure string, session request) {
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
	rw := &resultWindow{h: hwnd, owner: owner, session: session}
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
	rw.filter = resultCtl(hwnd, "COMBOBOX", "", 106, 0x210003, 0)
	for _, name := range []string{"全部协议", "TCP", "UDP"} {
		send.Call(rw.filter, 0x143, 0, uintptr(unsafe.Pointer(utf(name))))
	}
	send.Call(rw.filter, 0x14E, 0, 0)
	rw.list = createPortList(hwnd)
	rw.all = resultCtl(hwnd, "BUTTON", "全选可关闭项", 107, 0x10000, 0)
	rw.none = resultCtl(hwnd, "BUTTON", "取消勾选", 108, 0x10000, 0)
	rw.remove = resultCtl(hwnd, "BUTTON", "关闭所选规则", 109, 0x10000, 0)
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
	move(r.input, pad, 88, w-2*pad-132, 30)
	move(r.filter, w-pad-120, 88, 120, 135)
	move(r.summary, pad, 128, w-2*pad, 24)
	move(r.list, pad, 156, w-2*pad, h-300)
	send.Call(r.list, 0x101E, 0, uintptr(max(1, w-2*pad-24)))
	move(r.detail, pad, h-132, w-2*pad, 74)
	move(r.all, pad, h-46, 109, 30)
	move(r.none, pad+112, h-46, 85, 30)
	move(r.copy, pad+201, h-46, 114, 30)
	move(r.remove, w-pad-215, h-46, 115, 30)
	move(r.close, w-pad-96, h-46, 96, 30)
}
func (r *resultWindow) render() {
	if r.diagnostic != "" {
		set(r.summary, "查询未完成 · 详细原因见下方")
		u.NewProc("EnableWindow").Call(r.input, 0)
		u.NewProc("EnableWindow").Call(r.copy, 0)
		set(r.detail, r.diagnostic)
		r.buttons()
		return
	}
	query := read(r.input)
	mode, _, _ := send.Call(r.filter, 0x147, 0, 0)
	r.rendering = true
	send.Call(r.list, 0xB, 0, 0)
	send.Call(r.list, 0x1009, 0, 0)
	r.visible = r.visible[:0]
	for i, row := range r.report.rows {
		if !row.matches(query) || (mode == 1 && row.protocol != "TCP") || (mode == 2 && row.protocol != "UDP") {
			continue
		}
		label := row.caption() + "     · 不可关闭"
		manageable := false
		if _, ok := row.manageable(r.session.sshPort); ok {
			label = row.caption() + "     · 可关闭"
			manageable = true
		}
		idx := len(r.visible)
		r.visible = append(r.visible, i)
		lvAppend(r.list, idx, label)
		if !manageable {
			lvState(r.list, idx, 0, 0xF000)
		}

	}
	r.rendering = false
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
		lvState(r.list, 0, 3, 3)
		r.selection()
	}
	r.buttons()
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func (r *resultWindow) selection() {
	i := lvFocused(r.list)
	if i >= 0 && i < len(r.visible) {
		row := r.report.rows[r.visible[i]]
		prefix := "不可关闭：固件、系统、第三方或非本工具管理规则。"
		if _, ok := row.manageable(r.session.sshPort); ok {
			prefix = "可关闭：本工具添加的规则。"
		}
		if row.protocol == "TCP" && (row.ports == fmt.Sprint(r.session.sshPort) || row.ports == "22") {
			prefix = "不可关闭：当前 SSH 管理端口。"
		}
		set(r.detail, prefix+"\n"+row.raw)
	}
}
func (r *resultWindow) selected() ([]portKey, int) {
	var keys []portKey
	total := 0
	seen := map[portKey]bool{}
	for i, index := range r.visible {
		if k, ok := r.report.rows[index].manageable(r.session.sshPort); ok && lvChecked(r.list, i) {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
				total++
			}
		}
	}
	return keys, total
}
func (r *resultWindow) buttons() {
	if r.rendering {
		return
	}
	can := false
	for _, i := range r.visible {
		if _, ok := r.report.rows[i].manageable(r.session.sshPort); ok {
			can = true
			break
		}
	}
	_, n := r.selected()
	u.NewProc("EnableWindow").Call(r.remove, uintptr(boolInt(!working && r.diagnostic == "" && n > 0 && n <= 128)))
	u.NewProc("EnableWindow").Call(r.all, uintptr(boolInt(!working && can && r.diagnostic == "")))
	u.NewProc("EnableWindow").Call(r.none, uintptr(boolInt(!working && n > 0)))
	if n > 0 {
		set(r.summary, fmt.Sprintf("显示 %d / %d 条    ·    已勾选 %d 个端口（每次最多 128 个）    ·    INPUT：%s", len(r.visible), len(r.report.rows), n, r.report.policy))
	}
}
func (r *resultWindow) selectAll(check bool) {
	if working {
		return
	}
	r.rendering = true
	chosen := map[portKey]bool{}
	for i, j := range r.visible {
		if k, ok := r.report.rows[j].manageable(r.session.sshPort); ok {
			value := uint32(0x1000)
			if check && (chosen[k] || len(chosen) < 128) {
				chosen[k] = true
				value = 0x2000
			}
			lvState(r.list, i, value, 0xF000)
		}
	}
	r.rendering = false
	if !check {
		set(r.summary, fmt.Sprintf("显示 %d / %d 条规则    ·    INPUT 默认策略：%s", len(r.visible), len(r.report.rows), r.report.policy))
	}
	r.buttons()
}
func (r *resultWindow) requestClose() {
	if working {
		return
	}
	keys, n := r.selected()
	if n < 1 || n > 128 {
		return
	}
	show := make([]string, 0, min(n, 8))
	for _, k := range keys[:min(n, 8)] {
		show = append(show, k.String())
	}
	if n > 8 {
		show = append(show, "…")
	}
	body := fmt.Sprintf("移除路由器 %s 上选中的 %d 个应用规则？\n%s\n\n只移除本工具规则及其持久化设置，不新增拦截规则。", r.session.host, n, strings.Join(show, "、"))
	if r.report.policy == "ACCEPT" {
		body += "\n当前 INPUT 默认放行；移除规则不等于封锁端口。"
	}
	answer, _, _ := msgbox.Call(r.h, uintptr(unsafe.Pointer(utf(body))), uintptr(unsafe.Pointer(utf("确认关闭所选规则"))), 0x124)
	if answer != 6 {
		return
	}
	req := r.session
	req.action = "close"
	req.selection = keys
	set(r.detail, "正在关闭选中的应用规则…")
	startRequest(r.owner, req)
}
func (r *resultWindow) applyClose(c completion) {
	status, statusErr := closeFeedback(c.text, c.session.selection)
	if c.failure != "" {
		status += "\n" + c.failure
	}
	if statusErr != nil {
		status += "\n" + statusErr.Error()
	}
	report, err := parsePortReport(c.text)
	if err == nil {
		r.report = report
		r.render()
	} else {
		r.diagnostic = "当前规则无法确认，请重新查询。"
		r.visible = nil
		send.Call(r.list, 0x1009, 0, 0)
		r.render()
		status += "\n" + r.diagnostic
	}
	if r.report.policy == "ACCEPT" {
		status += "\nINPUT 默认放行：移除规则不等于封锁端口。"
	}
	if c.failure != "" || statusErr != nil || err != nil {
		set(r.summary, "部分结果无法确认 · 请查看下方详情")
	} else {
		set(r.summary, "批量操作结果 · 请查看下方详情")
	}
	set(r.detail, strings.TrimSpace(status))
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
			m[6], m[7] = 600, 490
			return 0
		case 5:
			r.layout()
			return 0
		case 0x10:
			if working {
				return 0
			}
		case 2:
			r.session = request{}
			results = nil
		case 0x4E: // WM_NOTIFY
			n := (*lvChange)(unsafe.Pointer(l))
			if n.hwnd == r.list && n.item >= 0 && int(n.item) < len(r.visible) {
				row := r.report.rows[r.visible[n.item]]
				_, ok := row.manageable(r.session.sshPort)
				changingChecks := (n.newState^n.oldState)&0xF000 != 0
				if int32(n.code) == -100 && changingChecks && !r.rendering && (!ok || working) {
					if !ok {
						r.selection()
					}
					return 1
				}
				if int32(n.code) == -101 && !r.rendering {
					r.selection()
					if changingChecks && n.newState&0xF000 != 0x2000 {
						if _, count := r.selected(); count == 0 {
							set(r.summary, fmt.Sprintf("显示 %d / %d 条规则    ·    INPUT 默认策略：%s", len(r.visible), len(r.report.rows), r.report.policy))
						}
					}
					r.buttons()
				}
			}
			return 0
		case 0x138:
			return paintLabel(w, l, r.detail)
		case 0x111:
			c, n := w&0xffff, (w>>16)&0xffff
			switch {
			case c == 101 && n == 0x300:
				r.render()
			case c == 106 && n == 1:
				r.render()
			case c == 107 && n == 0:
				r.selectAll(true)
			case c == 108 && n == 0:
				r.selectAll(false)
			case c == 109 && n == 0:
				r.requestClose()
			case c == 104 && n == 0:
				r.copyResults()
			case (c == 105 || c == 2) && n == 0 && !working:
				u.NewProc("DestroyWindow").Call(hwnd)
			}
			return 0
		}
	}
	v, _, _ := def.Call(hwnd, uintptr(id), w, l)
	return v
}
