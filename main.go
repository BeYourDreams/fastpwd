//go:build windows

package main

// ponytail: 单文件 Win32 GUI，只用 syscall，无依赖。回写 txt 是整文件重写（UTF-8 BOM）；条目上千行时改成按行 patch。
import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	pRegisterHotKey      = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey    = user32.NewProc("UnregisterHotKey")
	pShowWindow          = user32.NewProc("ShowWindow")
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
	pSetTimer            = user32.NewProc("SetTimer")
	pKillTimer           = user32.NewProc("KillTimer")
	pSendInput           = user32.NewProc("SendInput")
	pMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
	pGlobalAlloc         = kernel32.NewProc("GlobalAlloc")
	pGlobalLock          = kernel32.NewProc("GlobalLock")
	pGlobalUnlock        = kernel32.NewProc("GlobalUnlock")
	pRtlMoveMemory       = kernel32.NewProc("RtlMoveMemory")
	pGetStockObject      = gdi32.NewProc("GetStockObject")
	pEnableWindow        = user32.NewProc("EnableWindow")
	pIsDialogMessageW    = user32.NewProc("IsDialogMessageW")
	pSetFocus            = user32.NewProc("SetFocus")
	pIsWindow            = user32.NewProc("IsWindow")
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
	LBS_NOTIFY           = 0x0001
	LBS_NOINTEGRALHEIGHT = 0x0100

	CW_USEDEFAULT = 0x80000000

	WM_DESTROY = 0x0002
	WM_SIZE    = 0x0005
	WM_COMMAND = 0x0111
	WM_CLOSE   = 0x0010
	WM_SETFONT = 0x0030
	WM_HOTKEY  = 0x0312
	WM_TIMER   = 0x0113

	MOD_ALT     = 0x0001
	MOD_CONTROL = 0x0002
	MOD_SHIFT   = 0x0004
	MOD_WIN     = 0x0008
	SW_RESTORE  = 9
	HK_SHOW     = 1
	HK_F1       = 2

	WM_GETTEXT = 0x000D
	VK_MENU    = 0x12
	VK_SHIFT   = 0x10
	VK_RETURN  = 0x0D
	VK_F1      = 0x70

	INPUT_KEYBOARD    = 1
	KEYEVENTF_KEYUP   = 0x0002
	KEYEVENTF_UNICODE = 0x0004

	TIMER_RELOAD = 1

	LB_ADDSTRING    = 0x0180
	LB_INSERTSTRING = 0x0181
	LB_GETCURSEL    = 0x0188
	LB_SETCURSEL    = 0x0186
	LB_GETCOUNT     = 0x018B
	LB_DELETESTRING = 0x0182

	BN_CLICKED = 0

	ES_READONLY = 0x0800

	WS_CAPTION       = 0x00C00000
	WS_SYSMENU       = 0x00080000
	BS_DEFPUSHBUTTON = 0x0001

	IDOK     = 1
	IDCANCEL = 2

	idDlgText = 201
	idDlgNote = 202
	idDlgF1   = 203
	idDlgF2   = 204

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
	hwndMain                     syscall.Handle
	hwndList                     syscall.Handle
	hwndStatus, hwndUpdate       syscall.Handle
	hwndPrev, hwndNext, hwndCopy syscall.Handle
	hwndAdd, hwndMod, hwndDel    syscall.Handle
	hwndShow, hwndSep            syscall.Handle
	hwndSpeed                    syscall.Handle
	hwndCfgLabel, hwndShowLabel  syscall.Handle
	hwndSpeedLabel, hwndSepLabel syscall.Handle
	hwndFLabel                   [nOut]syscall.Handle
	hwndF                        [nOut]syscall.Handle
	hwndHint                     syscall.Handle
	entries                      []entry
	dataFile, legacyFile         string
	settingsFile                 string
	dataStamp                    string
	applying                     bool // 程序自己改控件时抑制通知
	hInst                        uintptr
	uiFont                       syscall.Handle
	hwndDlg                      syscall.Handle // 当前弹窗，0=没开
	hwndDlgText, hwndDlgNote     syscall.Handle
	hwndDlgF1, hwndDlgF2         syscall.Handle
	dlgOK, confirmOK             bool
	dlgMode                      int // 0=条目编辑 1=删除确认
	dlgText, dlgNote             string
	dlgF1, dlgF2                 string
)

// 一条 = 正文 + 备注；json 落盘（复制粘贴账号.json）
type entry struct {
	Text string `json:"text"`
	Note string `json:"note"`
	F1   string `json:"f1"`
	F2   string `json:"f2"`
}

func splitEntry(raw, sep string) entry {
	if i := strings.LastIndex(raw, sep); i >= 0 {
		return entry{Text: raw[:i], Note: raw[i+len(sep):]}
	}
	return entry{Text: raw}
}

// 列表行显示格式：正文----备注（分隔符固定，不可改）
func (e entry) raw() string {
	if e.Note == "" {
		return e.Text
	}
	return e.Text + "----" + e.Note
}

const (
	idList  = 101
	idPrev  = 102
	idNext  = 103
	idCopy  = 104
	idAdd   = 105
	idMod   = 106
	idDel   = 107
	idShow  = 110
	idF1    = 111
	idSpeed = 122
	idUpd   = 124
	nF      = 2 // F1..F2 全局热键
	nOut    = 2 // F1/F2 两个输出框
)

var nlSpace = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

// 自更新：GitHub Releases，发布时用 -ldflags "-X main.version=v1.0.0" 注入版本号。
const latestURL = "https://api.github.com/repos/BeYourDreams/fastpwd/releases/latest"

var version = "dev"

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// verParts/newer：只认 1.2.3 这种点分数字，dev 之类返回 nil（不参与比较）。
func verParts(s string) []int {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "v")
	var out []int
	for _, f := range strings.Split(s, ".") {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func newer(cur, latest string) bool {
	a, b := verParts(cur), verParts(latest)
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		at := func(v []int, i int) int {
			if i < len(v) {
				return v[i]
			}
			return 0
		}
		if x, y := at(a, i), at(b, i); x != y {
			return x < y
		}
	}
	return false
}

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

func readTextFile(b []byte) string {
	if len(b) == 0 {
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

// 数据在 复制粘贴账号.json：[{"text":"...","note":"...","f1":"...","f2":"..."}]
func loadEntries() {
	entries = nil
	b, err := os.ReadFile(dataFile)
	if err != nil {
		migrateLegacy() // 老版 txt 一次性迁成 json
		return
	}
	var list []entry
	if json.Unmarshal(b, &list) == nil {
		entries = list
	}
}

// 旧版每行「正文----备注」的 txt → json；迁移后旧 txt 原样保留
func migrateLegacy() {
	b, err := os.ReadFile(legacyFile)
	if err != nil || len(b) == 0 {
		return
	}
	text := readTextFile(b)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t")
		if line != "" {
			entries = append(entries, splitEntry(line, "----"))
		}
	}
	if len(entries) > 0 {
		saveEntries()
	}
}

func saveEntries() {
	b, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		status("序列化失败：" + err.Error())
		return
	}
	if err := os.WriteFile(dataFile, b, 0644); err != nil {
		status("写入失败：" + err.Error())
		return
	}
	dataStamp = fileStamp(dataFile) // 别让自己的写入触发定时器重载
	status("已保存 " + strconv.Itoa(len(entries)) + " 条 → " + filepath.Base(dataFile) + " " + time.Now().Format("15:04:05"))
}

func lbCount() int {
	r, _, _ := pSendMessageW.Call(uintptr(hwndList), LB_GETCOUNT, 0, 0)
	return int(int32(r))
}

func lbCurSel() int {
	r, _, _ := pSendMessageW.Call(uintptr(hwndList), LB_GETCURSEL, 0, 0)
	return int(int32(r))
}

func setText(h syscall.Handle, s string) {
	pSetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(wstr(s))))
}

func status(s string) {
	if hwndStatus != 0 {
		setText(hwndStatus, s)
	}
}

func showCurrent() {
	applying = true
	defer func() { applying = false }()
	i := lbCurSel()
	if i < 0 || i >= len(entries) {
		status("没有条目：点「新增」添加一条")
		setText(hwndF[0], "")
		setText(hwndF[1], "")
		return
	}
	setText(hwndF[0], entries[i].F1)
	setText(hwndF[1], entries[i].F2)
}

// 列表第 i 行跟着改；applying 挡住 LB_DELETESTRING 触发的 LBN_SELCHANGE，否则打字时光标会被 showCurrent 挪走
func updateRow(i int) {
	applying = true
	cur := lbCurSel()
	pSendMessageW.Call(uintptr(hwndList), LB_DELETESTRING, uintptr(i), 0)
	pSendMessageW.Call(uintptr(hwndList), LB_INSERTSTRING, uintptr(i), uintptr(unsafe.Pointer(wstr(entries[i].raw()))))
	if cur == i { // 只在改的就是当前行时才回设选区，别把用户已切到的新条目拽回来
		pSendMessageW.Call(uintptr(hwndList), LB_SETCURSEL, uintptr(i), 0)
	}
	applying = false
}

// 列表和 entries 同步（数据文件被外部改动时调用）
func refreshList() {
	sel := lbCurSel()
	// ponytail: 逐个删而不发 LB_RESETCONTENT（实测会崩）；条目上千时改成整表重建。
	for i := lbCount() - 1; i >= 0; i-- {
		pSendMessageW.Call(uintptr(hwndList), LB_DELETESTRING, uintptr(i), 0)
	}
	for _, e := range entries {
		pSendMessageW.Call(uintptr(hwndList), LB_ADDSTRING, 0, uintptr(unsafe.Pointer(wstr(e.raw()))))
	}
	if sel >= len(entries) {
		sel = len(entries) - 1
	}
	if sel < 0 {
		sel = 0
	}
	if len(entries) > 0 {
		pSendMessageW.Call(uintptr(hwndList), LB_SETCURSEL, uintptr(sel), 0)
	}
	showCurrent()
}

func fileStamp(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprint(st.ModTime().UnixNano(), st.Size())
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
	// GlobalLock 返回的是裸地址，vet 禁止 uintptr→unsafe.Pointer；直接让系统搬数据。
	pRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&u[0])), uintptr(size))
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

type settings struct {
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Show  string `json:"show"`
	Speed int    `json:"speed"`
	Sel   int    `json:"sel"`
}

func defaultSettings() settings {
	return settings{W: 640, H: 450, Show: "Ctrl+Alt+P", Speed: 10}
}

func (s *settings) normalize() {
	if s.Show == "" {
		s.Show = "Ctrl+Alt+P"
	}
	if s.Speed <= 0 {
		s.Speed = 10
	}
	if s.W < 560 {
		s.W = 640
	}
	if s.H < 380 {
		s.H = 450
	}
}

func loadSettings() settings {
	s := defaultSettings()
	if b, err := os.ReadFile(settingsFile); err == nil {
		_ = json.Unmarshal(b, &s) // 坏文件/老格式就用默认值兜底，不阻塞启动
	}
	s.normalize()
	return s
}

func saveSettings() {
	s := loadSettings()
	s.X, s.Y, s.W, s.H = windowRect()
	s.Show = getText(hwndShow)
	s.Speed = selectedSpeed()
	s.Sel = lbCurSel()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(settingsFile, b, 0644)
}

func windowRect() (x, y, w, h int) {
	if hwndMain == 0 {
		return 0, 0, 640, 450
	}
	var rc RECT
	pGetWindowRect.Call(uintptr(hwndMain), uintptr(unsafe.Pointer(&rc)))
	return int(rc.Left), int(rc.Top), int(rc.Right - rc.Left), int(rc.Bottom - rc.Top)
}

func getText(h syscall.Handle) string {
	buf := make([]uint16, 4096)
	pSendMessageW.Call(uintptr(h), WM_GETTEXT, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

func selectedSpeed() int {
	if n, err := strconv.Atoi(strings.TrimSpace(getText(hwndSpeed))); err == nil && n > 0 {
		return n
	}
	return 10
}

func parseHotkey(s string) (uint32, uint32) {
	var mod uint32
	key := ""
	for _, part := range strings.Split(strings.ToUpper(strings.TrimSpace(s)), "+") {
		switch strings.TrimSpace(part) {
		case "CTRL", "CONTROL":
			mod |= MOD_CONTROL
		case "ALT":
			mod |= MOD_ALT
		case "SHIFT":
			mod |= MOD_SHIFT
		case "WIN", "WINDOWS":
			mod |= MOD_WIN
		default:
			key = strings.TrimSpace(part)
		}
	}
	return mod, keyVK(key)
}

func keyVK(k string) uint32 {
	if strings.HasPrefix(k, "F") {
		if n, err := strconv.Atoi(strings.TrimPrefix(k, "F")); err == nil && n >= 1 && n <= 24 {
			return uint32(0x6F + n)
		}
	}
	if len(k) == 1 {
		c := k[0]
		if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			return uint32(c)
		}
	}
	switch k {
	case "SPACE":
		return 0x20
	case "ENTER", "RETURN":
		return VK_RETURN
	case "ESC", "ESCAPE":
		return 0x1B
	case "TAB":
		return 0x09
	}
	return 0
}

// KEYBDINPUT，union 补到 32 字节（x64 sizeof(INPUT)==40）。
type keybdInput struct {
	wVk, wScan uint16
	dwFlags    uint32
	time       uint32
	_          uint32
	dwExtra    uintptr
	_          [8]byte
}

type input struct {
	typ uint32
	_   uint32
	kb  keybdInput
}

func sendInput(kb keybdInput) {
	in := input{typ: INPUT_KEYBOARD, kb: kb}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

// KEYEVENTF_UNICODE：不依赖键盘布局/IME，中英文都走同一条路径。
func sendRune(r rune, down bool) {
	f := uint32(KEYEVENTF_UNICODE)
	if !down {
		f |= KEYEVENTF_KEYUP
	}
	sendInput(keybdInput{wScan: uint16(r), dwFlags: f})
}

// KEYEVENTF_UNICODE 逐字打进焦点窗口。
func typeText(s string, delay time.Duration) {
	for _, r := range s {
		sendRune(r, true)
		sendRune(r, false)
		time.Sleep(delay)
	}
	status("已输出 " + strconv.Itoa(utf8.RuneCountInString(s)) + " 字")
}

func fetchLatest() (tag, url string, err error) {
	req, err := http.NewRequest("GET", latestURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "fastpwd")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var r release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return "", "", err
	}
	// browser_download_url 由 GitHub 给出（中文名已转义），别自己拼 URL
	for _, a := range r.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
			return r.TagName, a.URL, nil
		}
	}
	return r.TagName, "", fmt.Errorf("版本 %s 没有 exe 附件", r.TagName)
}

// 下载 → 清理旧 bak → 当前 exe 改名 .bak → 新文件占原名（同一目录，rename 不跨盘）
func installUpdate(url string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	tmp := exe + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	resp, err := http.Get(url)
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	_, err = io.Copy(f, resp.Body)
	resp.Body.Close()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	st, serr := os.Stat(tmp)
	if err == nil {
		err = serr
	}
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err == nil && st.Size() < 100_000 { // 404 页面之类，别把自己写坏
		err = fmt.Errorf("下载内容异常（%d 字节）", st.Size())
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if ds, derr := os.ReadDir(filepath.Dir(exe)); derr == nil {
		base := filepath.Base(exe)
		for _, d := range ds {
			if n := d.Name(); n != base && strings.HasPrefix(n, base) && strings.Contains(n, ".bak") {
				_ = os.Remove(filepath.Join(filepath.Dir(exe), n))
			}
		}
	}
	if err := os.Rename(exe, exe+".bak"); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Rename(exe+".bak", exe) // 换失败就滚回去，别留个没 exe 的目录
		return err
	}
	return nil
}

// force=false 用于开机静默检查；按钮走 force=true，只要下了新版就换。
func checkUpdate(force bool) {
	if version == "dev" && !force {
		status("开发版构建，跳过自动更新")
		return
	}
	status("检查更新…")
	tag, url, err := fetchLatest()
	if err != nil {
		status("检查更新失败：" + err.Error())
		return
	}
	if !force && !newer(version, tag) {
		status("已是最新版本 " + version)
		return
	}
	status("下载 " + tag + " …")
	if err := installUpdate(url); err != nil {
		status("更新失败：" + err.Error())
		return
	}
	saveSettings()
	// 热键要让给新进程，否则它 RegisterHotKey 会失败
	for id := HK_SHOW; id <= HK_F1+1; id++ {
		pUnregisterHotKey.Call(uintptr(hwndMain), uintptr(id))
	}
	exe, _ := os.Executable()
	status("已更新到 " + tag + "，正在重启")
	if err := exec.Command(exe).Start(); err != nil {
		status("已更新，但重启失败：" + err.Error())
	}
	os.Exit(0)
}

func copySelected() {
	i := lbCurSel()
	if i < 0 || i >= len(entries) {
		return
	}
	if copyToClipboard(entries[i].Text) {
		status("已复制 → " + entries[i].Text)
	} else {
		status("复制失败（剪贴板被占用）")
	}
}

func layout() {
	if hwndMain == 0 {
		return
	}
	var rc RECT
	pGetClientRect.Call(uintptr(hwndMain), uintptr(unsafe.Pointer(&rc)))
	cw, ch := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if cw < 560 {
		cw = 560
	}
	if ch < 380 {
		ch = 380
	}
	const pad = 8
	y := pad
	listH := 96
	pMoveWindow.Call(uintptr(hwndList), uintptr(pad), uintptr(y), uintptr(cw-pad*2), uintptr(listH), 1)
	y += listH + pad
	pMoveWindow.Call(uintptr(hwndPrev), uintptr(pad), uintptr(y), 84, 30, 1)
	pMoveWindow.Call(uintptr(hwndNext), uintptr(pad+92), uintptr(y), 84, 30, 1)
	pMoveWindow.Call(uintptr(hwndCopy), uintptr(pad+184), uintptr(y), 84, 30, 1)
	pMoveWindow.Call(uintptr(hwndAdd), uintptr(pad+276), uintptr(y), 84, 30, 1)
	pMoveWindow.Call(uintptr(hwndMod), uintptr(pad+368), uintptr(y), 84, 30, 1)
	pMoveWindow.Call(uintptr(hwndDel), uintptr(pad+460), uintptr(y), 84, 30, 1)
	y += 30 + pad
	pMoveWindow.Call(uintptr(hwndStatus), uintptr(pad), uintptr(y), uintptr(cw-pad*2), 18, 1)
	y += 18 + pad
	pMoveWindow.Call(uintptr(hwndCfgLabel), uintptr(pad), uintptr(y), 100, 22, 1)
	pMoveWindow.Call(uintptr(hwndUpdate), uintptr(cw-pad-96), uintptr(y-1), 96, 24, 1)
	y += 26
	for i := 0; i < nOut; i++ {
		yRow := y + i*24
		pMoveWindow.Call(uintptr(hwndFLabel[i]), uintptr(pad), uintptr(yRow), 80, 22, 1)
		pMoveWindow.Call(uintptr(hwndF[i]), uintptr(pad+84), uintptr(yRow), uintptr(cw-pad*2-84), 22, 1)
	}
	pMoveWindow.Call(uintptr(hwndHint), uintptr(pad+84), uintptr(y+nOut*24), uintptr(cw-pad*2-84), 22, 1)
	y += (nOut+1)*24 + 6
	pMoveWindow.Call(uintptr(hwndShowLabel), uintptr(pad), uintptr(y), 68, 22, 1)
	pMoveWindow.Call(uintptr(hwndShow), uintptr(pad+72), uintptr(y), 140, 22, 1)
	speedLabelX, speedX := pad+228, pad+332
	pMoveWindow.Call(uintptr(hwndSpeedLabel), uintptr(speedLabelX), uintptr(y), 100, 22, 1)
	pMoveWindow.Call(uintptr(hwndSpeed), uintptr(speedX), uintptr(y), 70, 22, 1)
}

func wndProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_COMMAND:
		id := uint16(wParam & 0xffff)
		notify := uint16((wParam >> 16) & 0xffff)
		switch id {
		case idList:
			if notify == 1 && !applying {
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
				copySelected()
			}
		case idUpd:
			if notify == BN_CLICKED {
				go checkUpdate(true)
			}
		case idAdd:
			if notify == BN_CLICKED {
				var e entry
				if runDialog("新增条目", &e) {
					entries = append(entries, e)
					saveEntries()
					refreshList()
					selectIndex(len(entries) - 1)
				}
			}
		case idMod:
			if notify == BN_CLICKED {
				if i := lbCurSel(); i >= 0 && i < len(entries) {
					e := entries[i]
					if runDialog("修改条目", &e) {
						entries[i] = e
						saveEntries()
						updateRow(i)
						showCurrent() // F1/F2 跟着邻居刷新
					}
				}
			}
		case idDel:
			if notify == BN_CLICKED {
				if i := lbCurSel(); i >= 0 && i < len(entries) && runConfirm(entries[i].Text) {
					entries = append(entries[:i], entries[i+1:]...)
					saveEntries()
					refreshList()
					selectIndex(i) // 内部会夹到合法范围
				}
			}
		}
		return 0
	case WM_TIMER:
		if wParam == TIMER_RELOAD {
			if st := fileStamp(dataFile); st != dataStamp {
				dataStamp = st
				loadEntries()
				refreshList()
			}
		}
		return 0
	case WM_SIZE:
		layout()
		return 0
	case WM_HOTKEY:
		switch wParam {
		case HK_SHOW:
			pShowWindow.Call(uintptr(hwnd), SW_RESTORE)
			pSetForegroundWindow.Call(uintptr(hwnd))
		case HK_F1, HK_F1 + 1:
			typeText(getText(hwndF[wParam-HK_F1]), time.Duration(selectedSpeed())*time.Millisecond)
		}
		return 0
	case WM_CLOSE:
		saveSettings()
		pDestroyWindow.Call(uintptr(hwnd))
		return 0
	case WM_DESTROY:
		pKillTimer.Call(uintptr(hwnd), TIMER_RELOAD)
		for id := HK_SHOW; id <= HK_F1+1; id++ {
			pUnregisterHotKey.Call(uintptr(hwnd), uintptr(id))
		}
		pPostQuitMessage.Call(0)
		return 0
	}
	return defProc(hwnd, msg, wParam, lParam)
}

func defProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

// 弹窗：保存=IDOK(1)，取消=IDCANCEL(2)；IsDialogMessageW 提供 Tab/Enter/Esc
func dlgProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_COMMAND:
		switch uint16(wParam & 0xffff) {
		case IDOK:
			if dlgMode == 1 {
				confirmOK = true
			} else {
				dlgOK = true
				dlgText = getText(hwndDlgText) // 窗口销毁前把内容取走
				dlgNote = getText(hwndDlgNote)
				dlgF1 = getText(hwndDlgF1)
				dlgF2 = getText(hwndDlgF2)
			}
			pDestroyWindow.Call(uintptr(hwnd))
		case IDCANCEL:
			pDestroyWindow.Call(uintptr(hwnd))
		}
		return 0
	case WM_CLOSE:
		pDestroyWindow.Call(uintptr(hwnd))
		return 0
	case WM_DESTROY:
		hwndDlg = 0
		return 0
	}
	return defProc(hwnd, msg, wParam, lParam)
}

// e 一定非 nil：新增传空 entry，修改传当前条目；返回 true 表示点了保存且已写回 *e

func runDialog(title string, e *entry) bool {
	if hwndDlg != 0 { // 已开着就别再开
		return false
	}
	dlgOK, dlgMode = false, 0
	var rc RECT
	pGetWindowRect.Call(uintptr(hwndMain), uintptr(unsafe.Pointer(&rc)))
	dw, dh := 440, 230
	h, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(wstr("XiaoKeQuickDlg"))), uintptr(unsafe.Pointer(wstr(title))),
		WS_CAPTION|WS_SYSMENU,
		uintptr(int(rc.Left)+((int(rc.Right)-int(rc.Left))-dw)/2), uintptr(int(rc.Top)+((int(rc.Bottom)-int(rc.Top))-dh)/2),
		uintptr(dw), uintptr(dh), uintptr(hwndMain), 0, hInst, 0)
	if h == 0 {
		return false
	}
	hwndDlg = syscall.Handle(h)
	l1 := mkLabel(hwndDlg, "正文", 210)
	hDlgText, _, _ := pCreateWindowExW.Call(0x200,
		uintptr(unsafe.Pointer(wstr("EDIT"))), 0,
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|WS_BORDER|ES_MULTILINE|ES_AUTOVSCROLL,
		0, 0, 10, 10, h, idDlgText, hInst, 0)
	hwndDlgText = syscall.Handle(hDlgText)
	pSendMessageW.Call(hDlgText, WM_SETFONT, uintptr(uiFont), 1)
	l2 := mkLabel(hwndDlg, "备注", 211)
	hwndDlgNote = mkEdit(hwndDlg, idDlgNote, false)
	l3 := mkLabel(hwndDlg, "F1", 212)
	hwndDlgF1 = mkEdit(hwndDlg, idDlgF1, false)
	l4 := mkLabel(hwndDlg, "F2", 213)
	hwndDlgF2 = mkEdit(hwndDlg, idDlgF2, false)
	bOK := mkBtn(hwndDlg, "保存", IDOK, true)
	bCancel := mkBtn(hwndDlg, "取消", IDCANCEL, false)
	pMoveWindow.Call(uintptr(l1), 10, 14, 40, 20, 1)
	pMoveWindow.Call(uintptr(hDlgText), 60, 10, 364, 60, 1)
	pMoveWindow.Call(uintptr(l2), 10, 84, 40, 20, 1)
	pMoveWindow.Call(uintptr(hwndDlgNote), 60, 82, 364, 22, 1)
	pMoveWindow.Call(uintptr(l3), 10, 116, 30, 20, 1)
	pMoveWindow.Call(uintptr(hwndDlgF1), 45, 114, 150, 22, 1)
	pMoveWindow.Call(uintptr(l4), 205, 116, 30, 20, 1)
	pMoveWindow.Call(uintptr(hwndDlgF2), 240, 114, 184, 22, 1)
	pMoveWindow.Call(uintptr(bOK), 254, 148, 80, 28, 1)
	pMoveWindow.Call(uintptr(bCancel), 344, 148, 80, 28, 1)

	setText(hwndDlgText, e.Text)
	setText(hwndDlgNote, e.Note)
	setText(hwndDlgF1, e.F1)
	setText(hwndDlgF2, e.F2)
	pEnableWindow.Call(uintptr(hwndMain), 0)
	pShowWindow.Call(h, 5) // SW_SHOW
	pSetFocus.Call(uintptr(hDlgText))
	var m MSG
	for hwndDlg != 0 {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		if r, _, _ := pIsDialogMessageW.Call(h, uintptr(unsafe.Pointer(&m))); r == 0 {
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	pEnableWindow.Call(uintptr(hwndMain), 1)
	pSetForegroundWindow.Call(uintptr(hwndMain))
	if !dlgOK {
		return false
	}
	e.Text = nlSpace.Replace(strings.TrimSpace(dlgText))
	e.Note = strings.TrimSpace(dlgNote)
	e.F1 = nlSpace.Replace(strings.TrimSpace(dlgF1))
	e.F2 = nlSpace.Replace(strings.TrimSpace(dlgF2))
	return true
}

// 删除确认：自绘小弹窗（系统 MessageBox 在部分环境弹不出来）
func runConfirm(text string) bool {
	if hwndDlg != 0 {
		return false
	}
	dlgOK, confirmOK, dlgMode = false, false, 1
	var rc RECT
	pGetWindowRect.Call(uintptr(hwndMain), uintptr(unsafe.Pointer(&rc)))
	dw, dh := 360, 150
	h, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(wstr("XiaoKeQuickDlg"))), uintptr(unsafe.Pointer(wstr("删除确认"))),
		WS_CAPTION|WS_SYSMENU,
		uintptr(int(rc.Left)+((int(rc.Right)-int(rc.Left))-dw)/2), uintptr(int(rc.Top)+((int(rc.Bottom)-int(rc.Top))-dh)/2),
		uintptr(dw), uintptr(dh), uintptr(hwndMain), 0, hInst, 0)
	if h == 0 {
		return false
	}
	hwndDlg = syscall.Handle(h)
	t := []rune(text)
	if len(t) > 40 {
		t = append(t[:40], '…')
	}
	l := mkLabel(hwndDlg, "确定删除条目："+string(t)+"？", 220)
	bOK := mkBtn(hwndDlg, "删除", IDOK, false)
	bCancel := mkBtn(hwndDlg, "取消", IDCANCEL, true) // 危险操作：默认焦点在取消
	pMoveWindow.Call(uintptr(l), 14, 14, 330, 40, 1)
	pMoveWindow.Call(uintptr(bOK), 174, 84, 80, 28, 1)
	pMoveWindow.Call(uintptr(bCancel), 264, 84, 80, 28, 1)
	pEnableWindow.Call(uintptr(hwndMain), 0)
	pShowWindow.Call(h, 5)
	pSetFocus.Call(uintptr(bCancel))
	var m MSG
	for hwndDlg != 0 {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		if r, _, _ := pIsDialogMessageW.Call(h, uintptr(unsafe.Pointer(&m))); r == 0 {
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	pEnableWindow.Call(uintptr(hwndMain), 1)
	pSetForegroundWindow.Call(uintptr(hwndMain))
	return confirmOK
}

func mkControl(parent syscall.Handle, class, title string, id uintptr, style uintptr) syscall.Handle {
	h, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(wstr(class))), uintptr(unsafe.Pointer(wstr(title))),
		WS_CHILD|WS_VISIBLE|style, 0, 0, 10, 10, uintptr(parent), id, hInst, 0)
	pSendMessageW.Call(h, WM_SETFONT, uintptr(uiFont), 1)
	return syscall.Handle(h)
}

func mkBtn(parent syscall.Handle, title string, id uintptr, def bool) syscall.Handle {
	st := uintptr(WS_TABSTOP)
	if def {
		st |= BS_DEFPUSHBUTTON
	}
	return mkControl(parent, "BUTTON", title, id, st)
}

func mkLabel(parent syscall.Handle, title string, id uintptr) syscall.Handle {
	return mkControl(parent, "STATIC", title, id, 0)
}

func mkEdit(parent syscall.Handle, id uintptr, ro bool) syscall.Handle {
	st := uintptr(WS_BORDER | WS_TABSTOP | 0x0080)
	if ro {
		st |= ES_READONLY
	}
	return mkControl(parent, "EDIT", "", id, st)
}

func main() {
	runtime.LockOSThread()
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	dataFile = filepath.Join(dir, "复制粘贴账号.json")
	legacyFile = filepath.Join(dir, "复制粘贴账号.txt")
	settingsFile = filepath.Join(dir, "settings.json")
	cfg := loadSettings()
	dataStamp = fileStamp(dataFile)

	hInst, _, _ = pGetModuleHandleW.Call(0)
	cursor, _, _ := pLoadCursorW.Call(0, uintptr(IDC_ARROW))
	bg, _, _ := pGetStockObject.Call(COLOR_WINDOW + 1)
	font, _, _ := pGetStockObject.Call(DEFAULT_GUI_FONT)
	uiFont = syscall.Handle(font)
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

	dlgClassName := wstr("XiaoKeQuickDlg")
	wcd := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   syscall.NewCallback(dlgProc),
		HInstance:     syscall.Handle(hInst),
		HIcon:         wc.HIcon,
		HCursor:       syscall.Handle(cursor),
		HbrBackground: syscall.Handle(bg),
		LpszClassName: dlgClassName,
	}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wcd)))

	x, y, w, h := cfg.X, cfg.Y, cfg.W, cfg.H
	wx, wy := uintptr(CW_USEDEFAULT), uintptr(CW_USEDEFAULT)
	if x != 0 || y != 0 {
		wx, wy = uintptr(int32(x)), uintptr(int32(y))
	}
	hwnd, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(wstr("快速密码输入"))),
		WS_OVERLAPPEDWINDOW|WS_VISIBLE,
		wx, wy, uintptr(w), uintptr(h), 0, 0, hInst, 0)
	hwndMain = syscall.Handle(hwnd)

	hList, _, _ := pCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(wstr("LISTBOX"))), 0,
		WS_CHILD|WS_VISIBLE|WS_VSCROLL|WS_TABSTOP|LBS_NOTIFY|LBS_NOINTEGRALHEIGHT|WS_BORDER,
		0, 0, 10, 10, hwnd, idList, hInst, 0)
	hwndList = syscall.Handle(hList)
	pSendMessageW.Call(hList, WM_SETFONT, uintptr(font), 1)

	hwndPrev = mkBtn(hwndMain, "上一组", idPrev, false)
	hwndNext = mkBtn(hwndMain, "下一组", idNext, false)
	hwndCopy = mkBtn(hwndMain, "复制", idCopy, false)
	hwndAdd = mkBtn(hwndMain, "新增", idAdd, false)
	hwndMod = mkBtn(hwndMain, "修改", idMod, false)
	hwndDel = mkBtn(hwndMain, "删除", idDel, false)

	hwndStatus = mkLabel(hwndMain, "", 132)
	hwndUpdate = mkBtn(hwndMain, "检查更新", idUpd, false)

	hwndCfgLabel = mkLabel(hwndMain, "快捷键配置：", 130)
	for i, label := range [nOut]string{"F1输出", "F2输出"} {
		hwndFLabel[i] = mkLabel(hwndMain, label, uintptr(140+i))
		hwndF[i] = mkEdit(hwndMain, uintptr(idF1+i), true) // 只读：显示当前条目的 F1/F2
	}
	hwndHint = mkLabel(hwndMain, "F1/F2 输出当前条目对应的 F1/F2 内容（只读）", 133)

	hwndShowLabel = mkLabel(hwndMain, "显示窗口", 150)
	hwndShow = mkEdit(hwndMain, idShow, false)
	setText(hwndShow, cfg.Show)

	hwndSpeedLabel = mkLabel(hwndMain, "模拟输出速度", 151)
	hwndSpeed = mkEdit(hwndMain, idSpeed, false)
	setText(hwndSpeed, strconv.Itoa(cfg.Speed))

	loadEntries()
	refreshList()
	if len(entries) > 0 {
		selectIndex(cfg.Sel)
	}
	layout()
	pSetTimer.Call(uintptr(hwndMain), TIMER_RELOAD, 400, 0)

	go checkUpdate(false)

	mod, vk := parseHotkey(cfg.Show)
	if mod != 0 && vk != 0 {
		pRegisterHotKey.Call(uintptr(hwndMain), HK_SHOW, uintptr(mod), uintptr(vk))
	}
	for i := 0; i < nF; i++ {
		pRegisterHotKey.Call(uintptr(hwndMain), uintptr(HK_F1+i), 0, uintptr(VK_F1+i))
	}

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
