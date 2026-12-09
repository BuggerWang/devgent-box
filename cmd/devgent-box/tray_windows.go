//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type trayOptions struct {
	Addr        string
	UIURL       string
	DataDir     string
	Version     string
	AutoOpen    bool
	OnQuit      func()
	ServerErrCh <-chan error
}

var (
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")

	procAttachConsole            = modKernel32.NewProc("AttachConsole")
	procGetModuleHandleW         = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW         = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW          = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow            = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW           = modUser32.NewProc("DefWindowProcW")
	procGetMessageW              = modUser32.NewProc("GetMessageW")
	procTranslateMessage         = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW         = modUser32.NewProc("DispatchMessageW")
	procPostMessageW             = modUser32.NewProc("PostMessageW")
	procPostQuitMessage          = modUser32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW   = modUser32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu          = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW              = modUser32.NewProc("AppendMenuW")
	procDestroyMenu              = modUser32.NewProc("DestroyMenu")
	procTrackPopupMenuEx         = modUser32.NewProc("TrackPopupMenuEx")
	procSetForegroundWindow      = modUser32.NewProc("SetForegroundWindow")
	procGetCursorPos             = modUser32.NewProc("GetCursorPos")
	procLoadIconW                = modUser32.NewProc("LoadIconW")
	procDestroyIcon              = modUser32.NewProc("DestroyIcon")
	procCreateIconFromResourceEx = modUser32.NewProc("CreateIconFromResourceEx")
	procMessageBoxW              = modUser32.NewProc("MessageBoxW")
	procShellNotifyIconW         = modShell32.NewProc("Shell_NotifyIconW")
)

const (
	attachParentProcess = ^uintptr(0) // (DWORD)-1

	wmNull          = 0x0000
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmUser          = 0x0400
	wmTrayCallback  = wmUser + 1
	wmAppExit       = wmUser + 2
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B

	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfChecked   = 0x00000008

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100

	idiApplication = 32512
	mbOK           = 0x00000000
	mbIconError    = 0x00000010

	menuIDStatus    = 1001
	menuIDOpenApp   = 1002
	menuIDOpenWeb   = 1003
	menuIDAutoStart = 1004
	menuIDOpenData  = 1005
	menuIDQuit      = 1006

	runRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	runRegName = "DevgentBox"
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

// attachParentConsole re-attaches stdout/stderr to the caller's PowerShell/cmd
// when the binary is built with -H=windowsgui. Returns true if a console is attached.
func attachParentConsole() bool {
	r, _, _ := procAttachConsole.Call(attachParentProcess)
	if r == 0 {
		return false
	}
	if out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout = out
		os.Stderr = out
	}
	if in, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = in
	}
	return true
}

func defaultTrayMode() bool {
	return true
}

func acquireSingleInstance(addr string) (func(), bool) {
	key := strings.NewReplacer(":", "_", ".", "_", "[", "", "]", "").Replace(strings.TrimSpace(addr))
	if key == "" {
		key = "default"
	}
	name, err := windows.UTF16PtrFromString(`Local\DevgentBoxSingleInstance_` + key)
	if err != nil {
		return func() {}, true
	}
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return func() {}, false
	}
	if err != nil || h == 0 {
		return func() {}, true
	}
	return func() {
		_ = windows.CloseHandle(h)
	}, true
}

func showFatalAlert(title, message string) {
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(message)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbOK|mbIconError)
}

type winTrayState struct {
	opts              trayOptions
	hwnd              uintptr
	hIcon             uintptr
	ownIcon           bool
	msgTaskbarCreated uint32
	quitOnce          sync.Once
	openMu            sync.Mutex
	lastOpenAt        time.Time
}

func (s *winTrayState) openUISafe(appMode bool) {
	s.openMu.Lock()
	if time.Since(s.lastOpenAt) < 800*time.Millisecond {
		s.openMu.Unlock()
		return
	}
	s.lastOpenAt = time.Now()
	s.openMu.Unlock()
	go openConsoleURL(s.opts.UIURL, appMode)
}

var activeTray *winTrayState

func runTrayLoop(opts trayOptions) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	state := &winTrayState{opts: opts}
	activeTray = state
	defer func() { activeTray = nil }()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("DevgentBoxTrayWindow")
	taskbarMsgName, _ := windows.UTF16PtrFromString("TaskbarCreated")
	rMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbarMsgName)))
	state.msgTaskbarCreated = uint32(rMsg)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(trayWndProc),
		HInstance:     hInst,
		LpszClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("create tray window failed: %w", err)
	}
	state.hwnd = hwnd
	defer func() {
		state.removeIcon()
		if state.ownIcon && state.hIcon != 0 {
			_, _, _ = procDestroyIcon.Call(state.hIcon)
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
	}()

	state.hIcon, state.ownIcon = createTrayHIcon()
	state.addIcon()

	if opts.AutoOpen {
		go openConsoleURL(opts.UIURL, true)
	}

	var serverErr error
	if opts.ServerErrCh != nil {
		go func() {
			serverErr = <-opts.ServerErrCh
			_, _, _ = procPostMessageW.Call(hwnd, wmAppExit, 0, 0)
		}()
	}

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	return serverErr
}

func (s *winTrayState) buildNID() notifyIconDataW {
	nid := notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:             s.hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: wmTrayCallback,
		HIcon:            s.hIcon,
	}
	tip := fmt.Sprintf("Devgent Box v%s · %s", s.opts.Version, s.opts.Addr)
	if u16, err := windows.UTF16FromString(tip); err == nil {
		copy(nid.SzTip[:len(nid.SzTip)-1], u16)
	}
	return nid
}

func (s *winTrayState) addIcon() {
	nid := s.buildNID()
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (s *winTrayState) removeIcon() {
	nid := notifyIconDataW{
		CbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:   s.hwnd,
		UID:    1,
	}
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (s *winTrayState) triggerQuit() {
	s.quitOnce.Do(func() {
		s.removeIcon()
		if s.opts.OnQuit != nil {
			go s.opts.OnQuit()
		}
		_, _, _ = procPostQuitMessage.Call(0)
	})
}

func (s *winTrayState) showContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendMenuText(hMenu, mfString|mfGrayed|mfDisabled, menuIDStatus, fmt.Sprintf("Devgent Box v%s (%s)", s.opts.Version, s.opts.Addr))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendMenuText(hMenu, mfString, menuIDOpenApp, "打开独立窗口 (App 模式)")
	appendMenuText(hMenu, mfString, menuIDOpenWeb, "在默认浏览器中打开")
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)

	autoFlags := uintptr(mfString)
	if isAutoStartEnabled() {
		autoFlags |= mfChecked
	}
	appendMenuText(hMenu, autoFlags, menuIDAutoStart, "开机自动启动")
	appendMenuText(hMenu, mfString, menuIDOpenData, "打开数据与日志目录")
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendMenuText(hMenu, mfString, menuIDQuit, "退出 Devgent Box")

	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(s.hwnd)
	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmRightButton|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		s.hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(s.hwnd, wmNull, 0, 0)
	s.handleMenuCommand(uint32(cmd))
}

func (s *winTrayState) handleMenuCommand(id uint32) {
	switch id {
	case menuIDOpenApp:
		go openConsoleURL(s.opts.UIURL, true)
	case menuIDOpenWeb:
		go openConsoleURL(s.opts.UIURL, false)
	case menuIDAutoStart:
		_ = setAutoStartEnabled(!isAutoStartEnabled())
	case menuIDOpenData:
		go openFolderInExplorer(s.opts.DataDir)
	case menuIDQuit:
		s.triggerQuit()
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	st := activeTray
	if st != nil {
		if st.msgTaskbarCreated != 0 && msg == st.msgTaskbarCreated {
			st.addIcon()
			return 0
		}
		switch msg {
		case wmTrayCallback:
			switch uint32(lParam & 0xFFFF) {
			case wmLButtonUp, wmLButtonDblClk:
				st.openUISafe(true)
			case wmRButtonUp, wmContextMenu:
				st.showContextMenu()
			}
			return 0
		case wmCommand:
			st.handleMenuCommand(uint32(wParam & 0xFFFF))
			return 0
		case wmAppExit:
			st.triggerQuit()
			return 0
		case wmDestroy:
			st.triggerQuit()
			return 0
		}
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func appendMenuText(hMenu, flags, id uintptr, text string) {
	ptr, _ := windows.UTF16PtrFromString(text)
	_, _, _ = procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(ptr)))
}

func createTrayHIcon() (uintptr, bool) {
	pngData := buildTrayIconPNG()
	if len(pngData) > 0 {
		h, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&pngData[0])),
			uintptr(len(pngData)),
			1,          // fIcon = TRUE
			0x00030000, // dwVer
			32, 32, 0,
		)
		if h != 0 {
			return h, true
		}
	}
	h, _, _ := procLoadIconW.Call(0, idiApplication)
	return h, false
}

// openConsoleURL launches an independent frameless Edge/Chrome App window when appMode is true,
// falling back seamlessly to the user's default browser.
func openConsoleURL(url string, appMode bool) {
	if appMode {
		if browser := findChromiumAppBrowser(); browser != "" {
			cmd := exec.Command(browser, "--app="+url)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if err := cmd.Start(); err == nil {
				return
			}
		}
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
}

func findChromiumAppBrowser() string {
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")
	localApp := os.Getenv("LocalAppData")
	candidates := []string{
		filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(localApp, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(localApp, "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	for _, bin := range []string{"msedge.exe", "chrome.exe"} {
		if p, err := exec.LookPath(bin); err == nil {
			return p
		}
	}
	return ""
}

func openFolderInExplorer(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	cmd := exec.Command("explorer.exe", dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
}

func isAutoStartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(runRegName)
	return err == nil && strings.TrimSpace(val) != ""
}

func setAutoStartEnabled(enable bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enable {
		err := k.DeleteValue(runRegName)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	// Boot silently into system tray without popping up a window on Windows login
	return k.SetStringValue(runRegName, fmt.Sprintf(`"%s" serve --no-open`, exe))
}
