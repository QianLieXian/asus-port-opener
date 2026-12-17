package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	u        = syscall.NewLazyDLL("user32.dll")
	g        = syscall.NewLazyDLL("gdi32.dll")
	k        = syscall.NewLazyDLL("kernel32.dll")
	create   = u.NewProc("CreateWindowExW")
	send     = u.NewProc("SendMessageW")
	post     = u.NewProc("PostMessageW")
	getText  = u.NewProc("GetWindowTextW")
	setText  = u.NewProc("SetWindowTextW")
	def      = u.NewProc("DefWindowProcW")
	msgbox   = u.NewProc("MessageBoxW")
	controls = map[int]uintptr{}
	font     uintptr
	pinRoot  string
	working  bool
	out      = make(chan completion, 1)
	prompts  = make(chan approval, 1)
)

type completion struct {
	text, failure, action string
	session               request
}
type approval struct {
	host, fp string
	answer   chan bool
}
type wndClass struct {
	style                                                      uint32
	proc                                                       uintptr
	classExtra, windowExtra                                    int32
	instance, icon, cursor, background, menu, class, iconSmall uintptr
}
type message struct {
	hwnd    uintptr
	id      uint32
	w, l    uintptr
	time    uint32
	x, y    int32
	private uint32
}

func utf(s string) *uint16 { return syscall.StringToUTF16Ptr(s) }
func ctl(parent uintptr, cls, label string, id, x, y, w, h int, style uintptr) uintptr {
	hnd, _, _ := create.Call(0, uintptr(unsafe.Pointer(utf(cls))), uintptr(unsafe.Pointer(utf(label))), 0x50000000|style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, uintptr(id), 0, 0)
	if id != 0 {
		controls[id] = hnd
	}
	send.Call(hnd, 0x30, font, 1)
	return hnd
}
func txt(id int) string {
	n, _, _ := u.NewProc("GetWindowTextLengthW").Call(controls[id])
	buf := make([]uint16, n+1)
	getText.Call(controls[id], uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}
func display(s string) {
	// EDIT is a Unicode Windows control that expects CRLF.
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	s = strings.ReplaceAll(s, "\x00", "�")
	setText.Call(controls[12], uintptr(unsafe.Pointer(utf(s))))
}

// The platform file picker opens only when the user chooses Browse.
type openFilename struct {
	size                                       uint32
	owner, instance                            uintptr
	filter, custom                             *uint16
	customMax, filterIndex                     uint32
	file                                       *uint16
	fileMax                                    uint32
	fileTitle                                  *uint16
	fileTitleMax                               uint32
	initialDir, title                          *uint16
	flags                                      uint32
	fileOffset, extension                      uint16
	defaultExt, data, hook, template, reserved *uint16
	reserved2, flagsEx                         uint32
}

func browseKey(hwnd uintptr) {
	file := make([]uint16, 32768)
	title := utf("选择 SSH 私钥文件")
	of := openFilename{owner: hwnd, file: &file[0], fileMax: uint32(len(file)), title: title, flags: 0x00081808}
	of.size = uint32(unsafe.Sizeof(of))
	ok, _, _ := syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&of)))
	if ok != 0 {
		setText.Call(controls[5], uintptr(unsafe.Pointer(&file[0])))
	}
}

func appCall(hwnd uintptr, action string) {
	if working {
		return
	}
	ss, e := portNumber(strings.TrimSpace(txt(2)))
	if e != nil {
		display("SSH：" + e.Error())
		return
	}
	p := 0
	if action == "open" {
		p, e = portNumber(strings.TrimSpace(txt(7)))
		if e != nil {
			display("目标：" + e.Error())
			return
		}
	}
	r := request{host: strings.TrimSpace(txt(1)), login: strings.TrimSpace(txt(3)), password: txt(4), key: strings.TrimSpace(txt(5)), passphrase: txt(6), action: action, mode: "temporary", sshPort: ss, port: p, protocol: "tcp"}
	if i, _, _ := send.Call(controls[14], 0x147, 0, 0); i == 1 {
		r.protocol = "udp"
	}
	if check, _, _ := send.Call(controls[8], 0xF0, 0, 0); check == 1 {
		r.mode = "persistent"
	}
	startRequest(hwnd, r)
}
func startRequest(hwnd uintptr, r request) {
	if working {
		return
	}
	action := r.action
	working = true
	if results != nil {
		results.buttons()
	}
	for _, i := range []int{9, 10, 11} {
		u.NewProc("EnableWindow").Call(controls[i], 0)
	}
	display("正在连接路由器…")
	go func() {
		result, err := run(r, pinRoot, func(h, fp string) bool {
			a := approval{h, fp, make(chan bool, 1)}
			prompts <- a
			posted, _, _ := post.Call(hwnd, 0x8001, 0, 0)
			if posted == 0 {
				return false
			}
			return <-a.answer
		})
		if action == "query" || action == "close" {
			c := completion{text: result, action: action, session: r}
			if err != nil {
				c.failure = err.Error()
			}
			out <- c
			post.Call(hwnd, 0x8002, 0, 0)
			return
		}
		if err != nil {
			if result != "" {
				result += "\n\n"
			}
			result += err.Error()
		} else if result == "" {
			result = "命令已完成，但路由器未返回详情。"
		}
		out <- completion{text: result, action: action}
		post.Call(hwnd, 0x8002, 0, 0)
	}()
}
func wndProc(hwnd uintptr, id uint32, w, l uintptr) uintptr {
	switch id {
	case 0x10: // WM_CLOSE
		if working {
			msgbox.Call(hwnd, uintptr(unsafe.Pointer(utf("路由器操作正在进行，请等待结果后关闭。"))), uintptr(unsafe.Pointer(utf("ASUS 路由器端口工具"))), 0x40)
			return 0
		}
	case 2:
		u.NewProc("PostQuitMessage").Call(0)
		return 0
	case 0x138:
		return paintLabel(w, l, controls[12])
	case 0x111:
		if w>>16&0xffff != 0 {
			return 0
		}
		switch w & 0xffff {
		case 9:
			appCall(hwnd, "probe")
		case 10:
			appCall(hwnd, "query")
		case 11:
			appCall(hwnd, "open")
		case 13:
			browseKey(hwnd)
		}
		return 0
	case 0x8001:
		a := <-prompts
		q := fmt.Sprintf("首次连接：%s\r\n\r\nSSH 主机指纹：\r\n%s\r\n\r\n请用可信来源核对指纹。只有确认是你的路由器才选“是”。密码或私钥不会保存。", a.host, a.fp)
		ans, _, _ := msgbox.Call(hwnd, uintptr(unsafe.Pointer(utf(q))), uintptr(unsafe.Pointer(utf("确认路由器身份"))), 0x124)
		a.answer <- ans == 6
		return 0
	case 0x8002:
		completed := <-out
		if completed.action == "query" {
			if completed.failure == "" {
				display("查询完成。完整规则可在独立窗口查看。")
			} else {
				display("查询失败。请在独立窗口查看错误详情。")
			}
			showResults(hwnd, completed.text, completed.failure, completed.session)
		} else if completed.action == "close" {
			if results != nil {
				results.applyClose(completed)
			}
			display("关闭操作已返回。请在独立规则窗口查看结果。")
		} else {
			display(completed.text)
		}
		working = false
		if results != nil {
			results.buttons()
		}
		for _, i := range []int{9, 10, 11} {
			u.NewProc("EnableWindow").Call(controls[i], 1)
		}
		return 0
	}
	p, _, _ := def.Call(hwnd, uintptr(id), w, l)
	return p
}
func main() {
	runtime.LockOSThread()
	userConfig, err := os.UserConfigDir()
	if err != nil {
		msgbox.Call(0, uintptr(unsafe.Pointer(utf("无法确定指纹保存目录。"))), uintptr(unsafe.Pointer(utf("错误"))), 0x10)
		return
	}
	pinRoot = filepath.Join(userConfig, "ASUS-Port-Opener", "host-keys")
	inst, _, _ := k.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := u.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := u.NewProc("LoadIconW").Call(0, 32512)
	class := syscall.StringToUTF16Ptr("ASUSPortOpenerWindow")
	loadWindowPalette()
	wc := wndClass{proc: syscall.NewCallback(wndProc), instance: inst, icon: icon, cursor: cursor, background: resultPageBrush, class: uintptr(unsafe.Pointer(class))}
	a, _, _ := u.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	if a == 0 {
		return
	}
	window, _, _ := create.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(utf("ASUS 路由器 · 端口工具"))), 0x00CA0000, 0x80000000, 0x80000000, 646, 564, 0, 0, inst, 0)
	if window == 0 {
		return
	}
	face := syscall.StringToUTF16Ptr("Microsoft YaHei UI")
	font, _, _ = g.NewProc("CreateFontW").Call(^uintptr(15), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	if font == 0 {
		font, _, _ = g.NewProc("GetStockObject").Call(17)
	}
	label := func(s string, x, y, w int) { ctl(window, "STATIC", s, 0, x, y, w, 22, 0) }
	field := func(s string, id, x, y, w int, extra uintptr) {
		ctl(window, "EDIT", s, id, x, y, w, 26, 0x00810080|extra)
	}
	send.Call(ctl(window, "STATIC", "路由器端口管理", 0, 24, 12, 550, 34, 0), 0x30, newFont(25, 700), 1)
	label("路由器地址", 24, 54, 110)
	field("192.168.50.1", 1, 143, 50, 220, 0)
	label("SSH 端口", 378, 54, 85)
	field("1025", 2, 467, 50, 133, 0)
	label("SSH 用户名", 24, 89, 110)
	field("", 3, 143, 85, 457, 0)
	label("SSH 密码", 24, 124, 110)
	field("", 4, 143, 120, 457, 32)
	label("私钥文件路径", 24, 159, 110)
	field("", 5, 143, 155, 366, 0)
	ctl(window, "BUTTON", "浏览…", 13, 519, 155, 81, 26, 0x00010000)
	label("私钥口令", 24, 194, 110)
	field("", 6, 143, 190, 457, 32)
	label("密码与私钥任选；填写私钥时可同时提供口令。", 143, 223, 457)
	label("目标端口", 24, 263, 110)
	field("28000", 7, 143, 258, 112, 0)
	combo := ctl(window, "COMBOBOX", "", 14, 265, 257, 88, 120, 0x210003)
	send.Call(combo, 0x143, 0, uintptr(unsafe.Pointer(utf("TCP"))))
	send.Call(combo, 0x143, 0, uintptr(unsafe.Pointer(utf("UDP"))))
	send.Call(combo, 0x14E, 0, 0)
	ctl(window, "BUTTON", "持久保存（重启后保留）", 8, 368, 258, 230, 28, 0x00010003)
	label("默认临时开放；只调整路由器自身入站防火墙，不转发到内网。", 24, 293, 576)
	ctl(window, "BUTTON", "测试连接", 9, 24, 327, 99, 37, 0x00010000)
	ctl(window, "BUTTON", "查询全部端口", 10, 133, 327, 130, 37, 0x00010000)
	ctl(window, "BUTTON", "一键开放", 11, 471, 327, 129, 37, 0x00010001)
	ctl(window, "EDIT", "查询全部端口无需填写目标端口，不会修改防火墙。", 12, 24, 380, 576, 126, 0x00A11844)
	u.NewProc("ShowWindow").Call(window, 5)
	u.NewProc("UpdateWindow").Call(window)
	var m message
	for {
		v, _, _ := u.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(v) <= 0 {
			break
		}
		target := window
		if results != nil {
			child, _, _ := u.NewProc("IsChild").Call(results.h, m.hwnd)
			if child != 0 || m.hwnd == results.h {
				target = results.h
				if m.id == 0x100 && m.w == 0x46 {
					ctrl, _, _ := u.NewProc("GetKeyState").Call(0x11)
					if int16(ctrl) < 0 && results.diagnostic == "" {
						u.NewProc("SetFocus").Call(results.input)
						send.Call(results.input, 0xB1, 0, ^uintptr(0))
						continue
					}
				}
				if m.id == 0x100 && m.w == 0x1B {
					if !working {
						u.NewProc("DestroyWindow").Call(target)
					}
					continue
				}
			}
		}
		handled, _, _ := u.NewProc("IsDialogMessageW").Call(target, uintptr(unsafe.Pointer(&m)))
		if handled == 0 {
			u.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			u.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}
