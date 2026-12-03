//go:build windows

package main

// ponytail: single-file Win32 GUI via syscall, no deps; ceiling: basic list+copy, upgrade path: global hotkey/tray.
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
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	pRegisterHotKey     = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	pShowWindow         = user32.NewProc("ShowWindow")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")


	pCreateWindowExW     = user32.NewProc("CreateWindowExW")
	pDefWindowProcW      = user32.NewProc("DefWindowProcW")
	pDispatchMessageW    = user32.NewProc("DispatchMessageW")
	pGetMessageW         = user32.NewProc("GetMessageW")
	pLoadCursorW         = user32.NewProc("LoadCursorW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pRegisterClassExW    = user32.NewProc("RegisterClassExW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pSendMessageW        = user32.NewProc("SendMessageW")
	pSetWindowTextW      = user32.NewProc("SetWindowTextW")
	pGetClientRect       = user32.NewProc("GetClientRect")
	pMoveWindow          = user32.NewProc("MoveWindow")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pOpenClipboard       = user32.NewProc("OpenClipboard")
	pEmptyClipboard      = user32.NewProc("EmptyClipboard")
	pSetClipboardData    = user32.NewProc("SetClipboardData")
	pCloseClipboard      = user32.NewProc("CloseClipboard")
	pGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	pMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
	pWideCharToMultiByte = kernel32.NewProc("WideCharToMultiByte")
	pGlobalAlloc         = kernel32.NewProc("GlobalAlloc")
	pGlobalLock          = kernel32.NewProc("GlobalLock")
	pGlobalUnlock        = kernel32.NewProc("GlobalUnlock")
	pGetStockObject      = gdi32.NewProc("GetStockObject")
)

const (
	WS_OVERLAPPEDWINDOW  = 0x00CF0000
	WS_VISIBLE           = 0x10000000
	WS_CHILD             = 0x40000000
	WS_VSCROLL           = 0x00200000
	WS_BORDER            = 0x00800000
	WS_TABSTOP           = 0x00010000
	ES_MULTILINE         = 0x0004
	ES_AUTOVSCROLL       = 0x0040
	ES_READONLY          = 0x0800
	LBS_NOTIFY           = 0x0001
	LBS_NOINTEGRALHEIGHT = 0x0100

	CW_USEDEFAULT = 0x80000000

	WM_DESTROY  = 0x0002
	WM_SIZE     = 0x0005
	WM_COMMAND  = 0x0111
	WM_CLOSE    = 0x0010
	WM_SETFONT  = 0x0030
	WM_HOTKEY   = 0x0312

	MOD_ALT      = 0x0001
	MOD_CONTROL  = 0x0002
	SW_RESTORE   = 9
	HK_SHOW      = 1

	LB_ADDSTRING  = 0x0180
	LB_GETCURSEL  = 0x0188
	LB_SETCURSEL  = 0x0186
	LB_GETCOUNT   = 0x018B
	LB_GETTEXT    = 0x0189
	LB_GETTEXTLEN = 0x018A

	BN_CLICKED = 0

	IDC_ARROW        = 32512
	COLOR_WINDOW     = 5
	DEFAULT_GUI_FONT = 17
	CP_ACP           = 0
	CF_UNICODETEXT   = 13
	GMEM_MOVEABLE    = 0x0002
)

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     syscall.Handle
	HIcon         syscall.Handle
	HCursor       syscall.Handle
	HbrBackground syscall.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       syscall.Handle
}

type MSG struct {
	Hwnd    syscall.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type RECT struct{ Left, Top, Right, Bottom int32 }

var (
	hwndMain                    syscall.Handle
	hwndList, hwndEdit          syscall.Handle
	hwndPrev, hwndNext, hwndCopy syscall.Handle
	entries                     []string
	dataFile, iniFile           string
)

const (
	idList = 101
	idPrev = 102
	idNext = 103
	idCopy = 104
)

func wstr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func mbToWide(b []byte, cp uint32) string {
	if len(b) == 0 {
		return ""
	}
	n, _, _ := pMultiByteToWideChar.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return string(b)
	}
	buf := make([]uint16, n)
	pMultiByteToWideChar.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&buf[0])), n)
	return syscall.UTF16ToString(buf)
}

func wideToMB(s string, cp uint32) []byte {
	u, err := syscall.UTF16FromString(s)
	if err != nil || len(u) <= 1 {
		return nil
	}
	n, _, _ := pWideCharToMultiByte.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), 0, 0, 0, 0)
	if n == 0 {
		return nil
	}
	buf := make([]byte, n)
	pWideCharToMultiByte.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&buf[0])), n, 0, 0)
	return buf
}

func isUTF8(b []byte) bool {
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			i++
			continue
		}
		var sz int
		switch {
		case c&0xE0 == 0xC0:
			sz = 2
		case c&0xF0 == 0xE0:
			sz = 3
		case c&0xF8 == 0xF0:
			sz = 4
		default:
			return false
		}
		if i+sz > len(b) {
			return false
		}
		for j := 1; j < sz; j++ {
			if b[i+j]&0xC0 != 0x80 {
				return false
			}
		}
		i += sz
	}
	return true
}

func readTextFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return string(b[3:])
	}
	if isUTF8(b) {
		return string(b)
	}
	return mbToWide(b, CP_ACP)
}

func loadEntries() {
	entries = nil
	text := readTextFile(dataFile)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t")
		if line != "" {
			entries = append(entries, line)
		}
	}
}

func lbCount() int {
	r, _, _ := pSendMessageW.Call(uintptr(hwndList), LB_GETCOUNT, 0, 0)
	return int(int32(r))
}

func lbCurSel() int {
	r, _, _ := pSendMessageW.Call(uintptr(hwndList), LB_GETCURSEL, 0, 0)
	return int(int32(r))
}

func lbText(idx int) string {
	ln, _, _ := pSendMessageW.Call(uintptr(hwndList), LB_GETTEXTLEN, uintptr(idx), 0)
	n := int(int32(ln))
	if n < 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	pSendMessageW.Call(uintptr(hwndList), LB_GETTEXT, uintptr(idx), uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

func showCurrent() {
	i := lbCurSel()
	s := ""
	if i >= 0 && i < len(entries) {
		s = entries[i]
	} else if i >= 0 {
		s = lbText(i)
	}
	pSetWindowTextW.Call(uintptr(hwndEdit), uintptr(unsafe.Pointer(wstr(s))))
}

func selectIndex(i int) {
	n := lbCount()
	if n <= 0 {
		return
	}
	if i < 0 {
		i = 0
	}
	if i >= n {
		i = n - 1
	}
	pSendMessageW.Call(uintptr(hwndList), LB_SETCURSEL, uintptr(i), 0)
	showCurrent()
}

func copyToClipboard(s string) bool {
	if s == "" {
		return false
	}
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return false
	}
	size := len(u) * 2
	hMem, _, _ := pGlobalAlloc.Call(GMEM_MOVEABLE, uintptr(size))
	if hMem == 0 {
		return false
	}
	ptr, _, _ := pGlobalLock.Call(hMem)
	if ptr == 0 {
		return false
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), size)
	src := unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), size)
	copy(dst, src)
	pGlobalUnlock.Call(hMem)

	r, _, _ := pOpenClipboard.Call(uintptr(hwndMain))
	if r == 0 {
		return false
	}
	pEmptyClipboard.Call()
	pSetClipboardData.Call(CF_UNICODETEXT, hMem)
	pCloseClipboard.Call()
	return true
}

func loadWindowPos() (x, y, w, h int, ok bool) {
	b, err := os.ReadFile(iniFile)
	if err != nil {
		return 0, 0, 420, 360, false
	}
	text := mbToWide(b, CP_ACP)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	m := map[string]int{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		k, v, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n); err == nil {
			m[strings.TrimSpace(k)] = n
		}
	}
	x, okX := m["左边"]
	y, okY := m["顶边"]
	w, okW := m["宽度"]
	h, okH := m["高度"]
	if okX && okY && okW && okH && w > 100 && h > 100 {
		return x, y, w, h, true
	}
	return 0, 0, 420, 360, false
}

func saveWindowPos() {
	if hwndMain == 0 {
		return
	}
	var rc RECT
	pGetWindowRect.Call(uintptr(hwndMain), uintptr(unsafe.Pointer(&rc)))
	x, y := int(rc.Left), int(rc.Top)
	w, h := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	content := fmt.Sprintf("[WINDOW]\r\n左边=%d\r\n顶边=%d\r\n高度=%d\r\n宽度=%d\r\n", x, y, h, w)
	_ = os.WriteFile(iniFile, wideToMB(content, CP_ACP), 0644)
}

func layout() {
	if hwndMain == 0 {
		return
	}
	var rc RECT
	pGetClientRect.Call(uintptr(hwndMain), uintptr(unsafe.Pointer(&rc)))
	cw, ch := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if cw < 220 {
		cw = 220
	}
	if ch < 160 {
		ch = 160
	}
	pad, btnH, btnW, editH := 8, 30, 84, 56
	listH := ch - pad*4 - btnH - editH
	if listH < 40 {
		listH = 40
	}
	pMoveWindow.Call(uintptr(hwndList), uintptr(pad), uintptr(pad), uintptr(cw-pad*2), uintptr(listH), 1)
	yBtn := pad*2 + listH
	pMoveWindow.Call(uintptr(hwndPrev), uintptr(pad), uintptr(yBtn), uintptr(btnW), uintptr(btnH), 1)
	pMoveWindow.Call(uintptr(hwndNext), uintptr(pad*2+btnW), uintptr(yBtn), uintptr(btnW), uintptr(btnH), 1)
	pMoveWindow.Call(uintptr(hwndCopy), uintptr(pad*3+btnW*2), uintptr(yBtn), uintptr(btnW), uintptr(btnH), 1)
	yEdit := yBtn + btnH + pad
	pMoveWindow.Call(uintptr(hwndEdit), uintptr(pad), uintptr(yEdit), uintptr(cw-pad*2), uintptr(ch-yEdit-pad), 1)
}

func wndProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_COMMAND:
		id := uint16(wParam & 0xffff)
		notify := uint16((wParam >> 16) & 0xffff)
		switch id {
		case idList:
			if notify == 1 {
				showCurrent()
			}
		case idPrev:
			if notify == BN_CLICKED {
				selectIndex(lbCurSel() - 1)
			}
		case idNext:
			if notify == BN_CLICKED {
				selectIndex(lbCurSel() + 1)
			}
		case idCopy:
			if notify == BN_CLICKED {
				i := lbCurSel()
				if i >= 0 && i < len(entries) {
					copyToClipboard(entries[i])
				}
			}
		}
		return 0
	case WM_SIZE:
		layout()
		return 0
	case WM_HOTKEY:
		if wParam == HK_SHOW {
			pShowWindow.Call(uintptr(hwnd), SW_RESTORE)
			pSetForegroundWindow.Call(uintptr(hwnd))
		}
		return 0
	case WM_CLOSE:
		saveWindowPos()
		pDestroyWindow.Call(uintptr(hwnd))
		return 0
	case WM_DESTROY:
		pUnregisterHotKey.Call(uintptr(hwnd), HK_SHOW)
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

func mkBtn(parent syscall.Handle, hInst uintptr, font syscall.Handle, title string, id uintptr) syscall.Handle {
	h, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(wstr("BUTTON"))),
		uintptr(unsafe.Pointer(wstr(title))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP,
		0, 0, 10, 10, uintptr(parent), id, hInst, 0)
	pSendMessageW.Call(h, WM_SETFONT, uintptr(font), 1)
	return syscall.Handle(h)
}

func main() {
	runtime.LockOSThread()
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	dataFile = filepath.Join(dir, "复制粘贴账号.txt")
	iniFile = filepath.Join(dir, "窗口位置.INI")
	loadEntries()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	cursor, _, _ := pLoadCursorW.Call(0, uintptr(IDC_ARROW))
	bg, _, _ := pGetStockObject.Call(COLOR_WINDOW + 1)
	font, _, _ := pGetStockObject.Call(DEFAULT_GUI_FONT)
	className := wstr("XiaoKeQuickInputGo")

	wc := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     syscall.Handle(hInst),
		HCursor:       syscall.Handle(cursor),
		HbrBackground: syscall.Handle(bg),
		LpszClassName: className,
	}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	x, y, w, h, hasPos := loadWindowPos()
	wx, wy := uintptr(CW_USEDEFAULT), uintptr(CW_USEDEFAULT)
	if hasPos {
		wx, wy = uintptr(int32(x)), uintptr(int32(y))
	}
	hwnd, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(wstr("筱可账号密码快捷输入"))),
		WS_OVERLAPPEDWINDOW|WS_VISIBLE,
		wx, wy, uintptr(w), uintptr(h),
		0, 0, hInst, 0)
	hwndMain = syscall.Handle(hwnd)

	hList, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(wstr("LISTBOX"))), 0,
		WS_CHILD|WS_VISIBLE|WS_VSCROLL|WS_TABSTOP|LBS_NOTIFY|LBS_NOINTEGRALHEIGHT|WS_BORDER,
		0, 0, 10, 10, hwnd, idList, hInst, 0)
	hwndList = syscall.Handle(hList)
	pSendMessageW.Call(hList, WM_SETFONT, uintptr(font), 1)

	hwndPrev = mkBtn(hwndMain, hInst, syscall.Handle(font), "上一组", idPrev)
	hwndNext = mkBtn(hwndMain, hInst, syscall.Handle(font), "下一组", idNext)
	hwndCopy = mkBtn(hwndMain, hInst, syscall.Handle(font), "复制", idCopy)

	hEdit, _, _ := pCreateWindowExW.Call(0x200,
		uintptr(unsafe.Pointer(wstr("EDIT"))), 0,
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|ES_MULTILINE|ES_AUTOVSCROLL|ES_READONLY,
		0, 0, 10, 10, hwnd, 105, hInst, 0)
	hwndEdit = syscall.Handle(hEdit)
	pSendMessageW.Call(hEdit, WM_SETFONT, uintptr(font), 1)

	for _, s := range entries {
		pSendMessageW.Call(uintptr(hwndList), LB_ADDSTRING, 0, uintptr(unsafe.Pointer(wstr(s))))
	}
	if len(entries) > 0 {
		selectIndex(0) // fix: default select first entry
	}
	layout()

	// ponytail: global hotkey Ctrl+Alt+P to show/focus; ceiling: fixed combo, upgrade path: configurable hotkey in INI.
	pRegisterHotKey.Call(uintptr(hwndMain), HK_SHOW, MOD_CONTROL|MOD_ALT, 0x50)

	var m MSG
	for {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
