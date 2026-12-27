//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	pRegisterClassEx     = user32.NewProc("RegisterClassExW")
	pCreateWindowEx      = user32.NewProc("CreateWindowExW")
	pDefWindowProc       = user32.NewProc("DefWindowProcW")
	pGetMessage          = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessage     = user32.NewProc("DispatchMessageW")
	pPostMessage         = user32.NewProc("PostMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pRegisterWindowMsg   = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu          = user32.NewProc("AppendMenuW")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pGetForeground       = user32.NewProc("GetForegroundWindow")
	pShowWindow          = user32.NewProc("ShowWindow")
	pIsIconic            = user32.NewProc("IsIconic")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pEnumWindows         = user32.NewProc("EnumWindows")
	pGetClassName        = user32.NewProc("GetClassNameW")
	pGetWindowText       = user32.NewProc("GetWindowTextW")
	pIsWindowVisible     = user32.NewProc("IsWindowVisible")
	pLoadIcon            = user32.NewProc("LoadIconW")
	pMessageBox          = user32.NewProc("MessageBoxW")
	pAddClipListener     = user32.NewProc("AddClipboardFormatListener")
	pOpenClipboard       = user32.NewProc("OpenClipboard")
	pCloseClipboard      = user32.NewProc("CloseClipboard")
	pEmptyClipboard      = user32.NewProc("EmptyClipboard")
	pGetClipboardData    = user32.NewProc("GetClipboardData")
	pSetClipboardData    = user32.NewProc("SetClipboardData")
	pRegisterClipFormat  = user32.NewProc("RegisterClipboardFormatW")
	pIsClipFormat        = user32.NewProc("IsClipboardFormatAvailable")

	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalFree   = kernel32.NewProc("GlobalFree")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pGlobalSize   = kernel32.NewProc("GlobalSize")
	pGetModule    = kernel32.NewProc("GetModuleHandleW")

	pNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	pExtractIcon  = shell32.NewProc("ExtractIconExW")
	pShellExecute = shell32.NewProc("ShellExecuteW")
	pKnownFolder  = shell32.NewProc("SHGetKnownFolderPath")

	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoUninitialize   = ole32.NewProc("CoUninitialize")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")

	pRegSetKeyValue    = advapi32.NewProc("RegSetKeyValueW")
	pRegDeleteKeyValue = advapi32.NewProc("RegDeleteKeyValueW")
)

const (
	wmDestroy    = 0x0002
	wmClose      = 0x0010
	wmNull       = 0x0000
	wmClipUpdate = 0x031D
	wmLButtonUp  = 0x0202
	wmRButtonUp  = 0x0205
	wmTray       = 0x8000 + 1
	balloonClick = 0x0400 + 5

	menuOpen   = 1
	menuFolder = 2
	menuQuit   = 3
)

type shell struct {
	hwnd   uintptr
	icon   uintptr
	ready  chan struct{}
	once   sync.Once
	clipMu sync.Mutex
}

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type notifyIconData struct {
	size            uint32
	hwnd            uintptr
	id, flags, msg  uint32
	icon            uintptr
	tip             [128]uint16
	state, stateMsk uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            syscall.GUID
	balloonIcon     uintptr
}

type point struct{ x, y int32 }

type message struct {
	hwnd           uintptr
	msg            uint32
	wparam, lparam uintptr
	time           uint32
	pt             point
}

func w(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}

func (s *Shell) init() { s.impl.once.Do(func() { s.impl.ready = make(chan struct{}) }) }

// Run shows the icon and handles Windows messages until Stop.
func (s *Shell) Run() {
	s.init()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inst, _, _ := pGetModule.Call(0)
	var small uintptr
	if exe, err := os.Executable(); err == nil {
		pExtractIcon.Call(uintptr(unsafe.Pointer(w(exe))), 0, 0, uintptr(unsafe.Pointer(&small)), 1)
	}
	if small == 0 {
		small, _, _ = pLoadIcon.Call(0, 32512)
	}
	s.impl.icon = small
	restarted, _, _ := pRegisterWindowMsg.Call(uintptr(unsafe.Pointer(w("TaskbarCreated"))))

	proc := syscall.NewCallback(func(h uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case wmTray:
			switch uint32(lp) & 0xffff {
			case wmLButtonUp, balloonClick:
				go s.ShowWindow()
			case wmRButtonUp:
				s.menu(h)
			}
			return 0
		case wmClipUpdate:
			if t, ok := s.readClipboard(); ok && s.OnCopy != nil {
				go s.OnCopy(t)
			}
			return 0
		case wmClose:
			s.notifyIcon(2, 0, "", "")
			pPostQuitMessage.Call(0)
			return 0
		case wmDestroy:
			return 0
		case uint32(restarted): // Explorer was restarted
			s.addIcon()
			return 0
		}
		r, _, _ := pDefWindowProc.Call(h, uintptr(msg), wp, lp)
		return r
	})
	cls := w("TandemTray")
	wc := wndClass{proc: proc, instance: inst, className: cls}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	h, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(w("Tandem tray"))), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if h == 0 {
		log.Print("tray window: ", err)
	}
	s.impl.hwnd = h
	close(s.impl.ready)
	s.addIcon()
	pAddClipListener.Call(h)
	var m message
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Stop removes the icon and ends Run.
func (s *Shell) Stop() {
	s.init()
	select {
	case <-s.impl.ready:
		pPostMessage.Call(s.impl.hwnd, wmClose, 0, 0)
	case <-time.After(2 * time.Second):
	}
}

func (s *Shell) addIcon() {
	for i := 0; i < 5; i++ { // the taskbar may not be ready right after sign-in
		if s.notifyIcon(0, 0x1|0x2|0x4, "", "") {
			return
		}
		time.Sleep(time.Second)
	}
	log.Print("couldn't add the icon next to the clock")
}

func (s *Shell) notifyIcon(op, flags uint32, title, text string) bool {
	d := notifyIconData{hwnd: s.impl.hwnd, id: 1, flags: flags, msg: wmTray, icon: s.impl.icon}
	d.size = uint32(unsafe.Sizeof(d))
	put(d.tip[:], "Tandem")
	put(d.infoTitle[:], title)
	put(d.info[:], text)
	r, _, _ := pNotifyIcon.Call(uintptr(op), uintptr(unsafe.Pointer(&d)))
	return r != 0
}

// put copies s into a fixed buffer without cutting a character in half.
func put(dst []uint16, s string) {
	u := syscall.StringToUTF16(strings.ReplaceAll(s, "\x00", ""))
	if len(u) > len(dst) {
		u = u[:len(dst)-1]
		if n := len(u); n > 0 && u[n-1] >= 0xD800 && u[n-1] < 0xDC00 {
			u = u[:n-1]
		}
	}
	copy(dst, u)
	dst[len(dst)-1] = 0
}

func (s *Shell) Toast(title, text string) {
	s.init()
	select {
	case <-s.impl.ready:
		if !s.notifyIcon(1, 0x10, title, text) {
			log.Print("Windows didn't take a pop-up")
		}
	default:
	}
}

func (s *Shell) menu(h uintptr) {
	m, _, _ := pCreatePopupMenu.Call()
	add := func(id uintptr, t string) { pAppendMenu.Call(m, 0, id, uintptr(unsafe.Pointer(w(t)))) }
	add(menuOpen, "Open Tandem")
	pAppendMenu.Call(m, 0x800, 0, 0)
	add(menuQuit, "Quit Tandem")
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pSetForegroundWindow.Call(h) // or the menu won't close when clicking elsewhere
	const returnCmd, rightButton = 0x100, 0x2
	r, _, _ := pTrackPopupMenu.Call(m, returnCmd|rightButton, uintptr(p.x), uintptr(p.y), 0, h, 0)
	pPostMessage.Call(h, wmNull, 0, 0)
	pDestroyMenu.Call(m)
	switch r {
	case menuOpen:
		go s.ShowWindow()
	case menuQuit:
		go s.Quit()
	}
}

// ---- clipboard ----

func (s *Shell) openClipboard() bool {
	for i := 0; i < 20; i++ { // another program may be using it
		if r, _, _ := pOpenClipboard.Call(s.impl.hwnd); r != 0 {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

const cfUnicode = 13

func (s *Shell) readClipboard() (string, bool) {
	s.impl.clipMu.Lock()
	defer s.impl.clipMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Password managers mark what they copy with these. Never pass it on.
	if f := clipFormat("ExcludeClipboardContentFromMonitorProcessing"); available(f) {
		return "", false
	}
	if !available(cfUnicode) || !s.openClipboard() {
		return "", false
	}
	defer pCloseClipboard.Call()
	if f := clipFormat("CanIncludeInClipboardHistory"); available(f) {
		if h, _, _ := pGetClipboardData.Call(f); h != 0 {
			if p, _, _ := pGlobalLock.Call(h); p != 0 {
				allowed := *(*uint32)(ptr(p))
				pGlobalUnlock.Call(h)
				if allowed == 0 {
					return "", false
				}
			}
		}
	}
	h, _, _ := pGetClipboardData.Call(cfUnicode)
	if h == 0 {
		return "", false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return "", false
	}
	defer pGlobalUnlock.Call(h)
	n, _, _ := pGlobalSize.Call(h)
	u := unsafe.Slice((*uint16)(ptr(p)), n/2)
	return strings.ReplaceAll(syscall.UTF16ToString(u), "\r\n", "\n"), true
}

func (s *Shell) SetClipboard(t string) error {
	s.init()
	<-s.impl.ready
	s.impl.clipMu.Lock()
	defer s.impl.clipMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u, err := syscall.UTF16FromString(strings.ReplaceAll(t, "\x00", ""))
	if err != nil {
		return err
	}
	if !s.openClipboard() {
		return errors.New("another program is using the clipboard")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	h, _, _ := pGlobalAlloc.Call(0x2, uintptr(len(u)*2))
	if h == 0 {
		return errors.New("not enough memory")
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return errors.New("not enough memory")
	}
	copy(unsafe.Slice((*uint16)(ptr(p)), len(u)), u)
	pGlobalUnlock.Call(h)
	if r, _, _ := pSetClipboardData.Call(cfUnicode, h); r == 0 {
		pGlobalFree.Call(h)
		return errors.New("couldn't copy")
	}
	return nil
}

// Clipboard is only used by tests.
func (s *Shell) Clipboard() string { t, _ := s.readClipboard(); return t }

func clipFormat(name string) uintptr {
	r, _, _ := pRegisterClipFormat.Call(uintptr(unsafe.Pointer(w(name))))
	return r
}

func available(f uintptr) bool { r, _, _ := pIsClipFormat.Call(f); return r != 0 }

// ptr turns an address from Windows into a pointer.
func ptr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

// ---- window ----

func findAppBrowser() string {
	var roots []string
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if d := os.Getenv(v); d != "" {
			roots = append(roots, d)
		}
	}
	for _, rel := range []string{
		`Microsoft\Edge\Application\msedge.exe`,
		`Google\Chrome\Application\chrome.exe`,
		`BraveSoftware\Brave-Browser\Application\brave.exe`,
	} {
		for _, r := range roots {
			if p := filepath.Join(r, rel); exists(p) {
				return p
			}
		}
	}
	return ""
}

var (
	enumOnce sync.Once
	enumProc uintptr
	enumMu   sync.Mutex
	enumHit  uintptr
)

func findWindow() uintptr {
	enumOnce.Do(func() {
		enumProc = syscall.NewCallback(func(h, _ uintptr) uintptr {
			if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
				return 1
			}
			if className(h) == "Chrome_WidgetWin_1" && windowText(h) == "Tandem" {
				enumHit = h
				return 0
			}
			return 1
		})
	})
	enumMu.Lock()
	defer enumMu.Unlock()
	enumHit = 0
	pEnumWindows.Call(enumProc, 0)
	return enumHit
}

func className(h uintptr) string {
	var b [128]uint16
	pGetClassName.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}

func windowText(h uintptr) string {
	var b [256]uint16
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}

func raiseWindow() bool {
	h := findWindow()
	if h == 0 {
		return false
	}
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 9)
	}
	pSetForegroundWindow.Call(h)
	return true
}

// CloseWindow closes a window that an older Tandem left open.
func CloseWindow() {
	for i := 0; i < 3; i++ {
		h := findWindow()
		if h == 0 {
			return
		}
		pPostMessage.Call(h, 0x10, 0, 0)
		time.Sleep(400 * time.Millisecond)
	}
}

// ---- files and settings ----

func (s *Shell) Open(target string) error { return shellRun(target, "") }
func (s *Shell) Reveal(p string) error    { return shellRun("explorer.exe", `/select,"`+p+`"`) }

func shellRun(file, args string) error {
	var a uintptr
	var ap *uint16
	if args != "" {
		ap = w(args)
		a = uintptr(unsafe.Pointer(ap))
	}
	r, _, _ := pShellExecute.Call(0, uintptr(unsafe.Pointer(w("open"))), uintptr(unsafe.Pointer(w(file))), a, 0, 1)
	runtime.KeepAlive(ap)
	if r <= 32 {
		return errors.New("Windows has no program that opens this")
	}
	return nil
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func (s *Shell) SetStartup(on bool) error {
	const currentUser = 0x80000001
	key, name := uintptr(unsafe.Pointer(w(runKey))), uintptr(unsafe.Pointer(w("Tandem")))
	if !on {
		pRegDeleteKeyValue.Call(currentUser, key, name)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	u := syscall.StringToUTF16(`"` + exe + `" -background`)
	if r, _, _ := pRegSetKeyValue.Call(currentUser, key, name, 1, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2)); r != 0 {
		return fmt.Errorf("Windows didn't allow this (%d)", r)
	}
	return nil
}

func ShowError(msg string) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(w(msg))), uintptr(unsafe.Pointer(w("Tandem"))), 0x10)
}

func ComputerName() string { h, _ := os.Hostname(); return h }

func DownloadsDir() string {
	id := syscall.GUID{Data1: 0x374DE290, Data2: 0x123F, Data3: 0x4565, Data4: [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}}
	var p *uint16
	r, _, _ := pKnownFolder.Call(uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&p)))
	if r != 0 || p == nil {
		return ""
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return wide(p)
}

func wide(p *uint16) string {
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

// ---- Windows' own folder picker (IFileOpenDialog) ----

var (
	clsidFileOpenDialog = syscall.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = syscall.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	pickMu              sync.Mutex
)

type comObj struct{ vtbl *[32]uintptr }

func (o *comObj) call(method int, args ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return uint32(r)
}

func (s *Shell) PickFolder(title string) (string, error) {
	if !pickMu.TryLock() {
		return "", errors.New("the folder picker is already open")
	}
	defer pickMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := pCoInitializeEx.Call(0, 0x2|0x4); int32(hr) >= 0 {
		defer pCoUninitialize.Call()
	}
	var dlg *comObj
	hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, 1, uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if int32(hr) < 0 || dlg == nil {
		return "", fmt.Errorf("couldn't open the folder picker (%08x)", uint32(hr))
	}
	defer dlg.call(2)
	const pickFolders, fileSystem, mustExist = 0x20, 0x40, 0x800
	dlg.call(9, pickFolders|fileSystem|mustExist)
	dlg.call(17, uintptr(unsafe.Pointer(w(title))))
	owner, _, _ := pGetForeground.Call()
	if owner != 0 && className(owner) != "Chrome_WidgetWin_1" {
		owner = 0
	}
	switch r := dlg.call(3, owner); {
	case r == 0x800704C7: // cancelled
		return "", nil
	case int32(r) < 0:
		return "", fmt.Errorf("the folder picker failed (%08x)", r)
	}
	var it *comObj
	if r := dlg.call(20, uintptr(unsafe.Pointer(&it))); int32(r) < 0 || it == nil {
		return "", fmt.Errorf("the folder picker failed (%08x)", r)
	}
	defer it.call(2)
	var name *uint16
	if r := it.call(5, 0x80058000, uintptr(unsafe.Pointer(&name))); int32(r) < 0 || name == nil {
		return "", errors.New("that isn't a normal folder")
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(name)))
	return wide(name), nil
}

// ---- keeping messages private ----

var (
	crypt32    = syscall.NewLazyDLL("crypt32.dll")
	pProtect   = crypt32.NewProc("CryptProtectData")
	pUnprotect = crypt32.NewProc("CryptUnprotectData")
	pLocalFree = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	size uint32
	data *byte
}

// Seal encrypts so that only the person signed in to Windows can read it.
func (s *Shell) Seal(b []byte) ([]byte, error)   { return protect(pProtect, b) }
func (s *Shell) Unseal(b []byte) ([]byte, error) { return protect(pUnprotect, b) }

func protect(p *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("nothing to protect")
	}
	in, out := dataBlob{uint32(len(b)), &b[0]}, dataBlob{}
	r, _, err := p.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.data)))
	return append([]byte{}, unsafe.Slice(out.data, out.size)...), nil
}
