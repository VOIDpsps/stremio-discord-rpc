//go:build windows

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	shell32                    = sysDLL("shell32.dll")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procLoadImageW             = user32.NewProc("LoadImageW")
	procLoadIconW              = user32.NewProc("LoadIconW")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procDestroyIcon            = user32.NewProc("DestroyIcon")
)

const (
	wmClose       = 0x0010
	wmDestroy     = 0x0002
	wmNull        = 0x0000
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmApp         = 0x8000
	wmTray        = wmApp + 1
	wmTrayRefresh = wmApp + 2
	wmTrayRetry   = wmApp + 3

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
	nifMsg    = 0x1
	nifIcon   = 0x2
	nifTip    = 0x4

	mfString    = 0x0
	mfGrayed    = 0x1
	mfChecked   = 0x8
	mfSeparator = 0x800

	tpmRightButton = 0x2
	tpmNoNotify    = 0x80
	tpmReturnCmd   = 0x100

	imageIcon  = 1
	smCxSmIcon = 49
	smCySmIcon = 50
	idiApp     = 32512
	appIconID  = 1 // RT_GROUP_ICON id embedded by rsrc_windows_amd64.syso
)

const (
	menuPause = iota + 1
	menuPrivacy
	menuShowMenu
	menuOpenConfig
	menuReload
	menuOpenLog
	menuDiagnose
	menuQuit
	menuDevices
	menuSkip
	menuBackground
	menuLang = 1000 // menuLang+0 = automatic, menuLang+1+i = supportedLangs[i]
)

const mfPopup = 0x10

type notifyIconData struct {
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
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type wndClassEx struct {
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

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	_       uint32
}

type Tray struct {
	app            *App
	hwnd           uintptr
	icon           uintptr
	taskbarCreated uintptr
	done           chan struct{}
	added          bool // icon currently shown in the notification area
	iconOwned      bool // icon came from LoadImageW and must be destroyed
}

var theTray *Tray // the window procedure needs a global

// StartTray shows the notification-area icon on its own OS thread.
func StartTray(app *App) *Tray {
	t := &Tray{app: app, done: make(chan struct{})}
	ready := make(chan bool)
	go func() {
		runtime.LockOSThread()
		defer close(t.done)
		ok := t.create()
		ready <- ok
		if ok {
			t.loop()
		}
	}()
	if !<-ready {
		logf("não foi possível criar a janela do ícone da bandeja")
		return nil
	}
	if !t.added {
		// Right after logon Explorer may not be ready yet: keep retrying
		// for a couple of minutes (TaskbarCreated also triggers a retry).
		logf("ícone da bandeja ainda não pôde ser exibido — tentando de novo")
		go func() {
			for i := 0; i < 40; i++ {
				time.Sleep(3 * time.Second)
				select {
				case <-t.done:
					return
				default:
				}
				procPostMessageW.Call(t.hwnd, wmTrayRetry, 0, 0)
			}
		}()
	}
	app.onStatus = func(Status) { procPostMessageW.Call(t.hwnd, wmTrayRefresh, 0, 0) }
	return t
}

// The window class and its callback are created once per process: the
// tray comes and goes with every Stremio session, and Go callbacks are a
// limited resource.
var (
	trayClassOnce sync.Once
	trayClass     *uint16
)

func (t *Tray) create() bool {
	theTray = t
	hInst, _, _ := procGetModuleHandleW.Call(0)
	trayClassOnce.Do(func() {
		trayClass = u16("StremioRPCTray")
		wc := wndClassEx{LpfnWndProc: syscall.NewCallback(trayWndProc), HInstance: hInst, LpszClassName: trayClass}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	cls := trayClass
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16(appName))),
		0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		return false
	}
	t.hwnd = hwnd
	t.taskbarCreated, _, _ = procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))

	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	t.icon, _, _ = procLoadImageW.Call(hInst, appIconID, imageIcon, cx, cy, 0)
	t.iconOwned = t.icon != 0
	if t.icon == 0 {
		t.icon, _, _ = procLoadIconW.Call(0, idiApp) // shared: never destroyed
	}
	t.added = t.notify(nimAdd)
	return true // the window exists; the icon itself may be added later
}

func (t *Tray) notify(op uintptr) bool {
	nid := notifyIconData{HWnd: t.hwnd, UID: 1, UFlags: nifMsg | nifIcon | nifTip, UCallbackMessage: wmTray, HIcon: t.icon}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	tip, _ := syscall.UTF16FromString(t.app.Status().Tooltip())
	copy(nid.SzTip[:len(nid.SzTip)-1], tip)
	r, _, _ := procShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(&nid)))
	return r != 0
}

func (t *Tray) loop() {
	var m winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Close removes the icon (called when the app exits).
func (t *Tray) Close() {
	if t != nil && t.hwnd != 0 {
		t.app.onStatus = nil
		procPostMessageW.Call(t.hwnd, wmClose, 0, 0)
		<-t.done // icon removed and window thread finished
	}
}

func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	t := theTray
	switch {
	case msg == wmTray && (lParam == wmRButtonUp || lParam == wmLButtonUp):
		t.showMenu()
		return 0
	case msg == wmTrayRefresh:
		if t.added {
			t.notify(nimModify)
		} else {
			t.added = t.notify(nimAdd)
		}
		return 0
	case msg == wmTrayRetry:
		if !t.added {
			if t.added = t.notify(nimAdd); t.added {
				logf("ícone da bandeja exibido")
			}
		}
		return 0
	case t != nil && msg == t.taskbarCreated && msg != 0:
		t.added = t.notify(nimAdd) // Explorer (re)started
		return 0
	case msg == wmClose:
		if t.added {
			t.notify(nimDelete)
		}
		if t.iconOwned {
			procDestroyIcon.Call(t.icon) // one per Stremio session in auto mode
		}
		procDestroyWindow.Call(hwnd)
		return 0
	case msg == wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (t *Tray) showMenu() {
	st := t.app.Status()
	m, _, _ := procCreatePopupMenu.Call()
	defer procDestroyMenu.Call(m)
	add := func(flags uintptr, id uintptr, text string) {
		procAppendMenuW.Call(m, flags, id, uintptr(unsafe.Pointer(u16(text))))
	}
	check := func(b bool) uintptr {
		if b {
			return mfChecked
		}
		return 0
	}
	add(mfString|mfGrayed, 0, "StremioRPC "+version)
	add(mfString|mfGrayed, 0, truncateRunes(st.Summary, 60))
	add(mfSeparator, 0, "")
	if st.PausedByYou {
		add(mfString, menuPause, T(mTrayResume))
	} else {
		add(mfString, menuPause, T(mTrayPause1h))
	}
	add(mfString|check(st.Privacy), menuPrivacy, T(mTrayPrivacy))
	add(mfString|check(st.ShowInMenu), menuShowMenu, T(mTrayShowInMenu))
	cfg := t.app.Config()
	add(mfString|check(cfg.OtherDevices), menuDevices, T(mTrayDevices))
	bg := check(cfg.background())
	if !cfg.OtherDevices {
		bg = mfGrayed
	}
	add(mfString|bg, menuBackground, "    "+T(mTrayBackground))
	add(mfString|check(cfg.SkipButton), menuSkip, T(mTraySkip))

	// Language submenu: automatic + each language in its own name.
	sub, _, _ := procCreatePopupMenu.Call() // owned by m once appended
	cur := t.app.Config().Language
	auto := strings.EqualFold(cur, "auto") || cur == ""
	procAppendMenuW.Call(sub, mfString|check(auto), menuLang, uintptr(unsafe.Pointer(u16(T(mTrayLangAuto)))))
	procAppendMenuW.Call(sub, mfSeparator, 0, uintptr(unsafe.Pointer(u16(""))))
	for i, l := range supportedLangs {
		procAppendMenuW.Call(sub, mfString|check(!auto && strings.EqualFold(cur, l)),
			uintptr(menuLang+1+i), uintptr(unsafe.Pointer(u16(langNames[l]))))
	}
	add(mfPopup, sub, T(mTrayLanguage)+" ("+langNames[currentLang()]+")")

	add(mfSeparator, 0, "")
	add(mfString, menuOpenConfig, T(mTrayOpenConfig))
	add(mfString, menuReload, T(mTrayReload))
	add(mfString, menuOpenLog, T(mTrayOpenLog))
	add(mfString, menuDiagnose, T(mTrayDiagnose))
	add(mfSeparator, 0, "")
	add(mfString, menuQuit, T(mTrayQuit))

	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(m, tpmRightButton|tpmNoNotify|tpmReturnCmd,
		uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)

	switch cmd {
	case menuPause:
		t.app.Send(cmdTogglePause)
	case menuPrivacy:
		t.app.Send(cmdTogglePrivacy)
	case menuShowMenu:
		t.app.Send(cmdToggleMenu)
	case menuDevices:
		t.app.Send(cmdToggleDevices)
	case menuBackground:
		t.app.Send(cmdToggleBackground)
	case menuSkip:
		t.app.Send(cmdToggleSkip)
	case menuOpenConfig:
		openPath(t.app.cfgPath)
	case menuReload:
		t.app.Send(cmdReloadConfig)
	case menuOpenLog:
		openPath(firstNonEmpty(logPath, filepath.Join(t.app.dir, "stremio-rpc.log")))
	case menuDiagnose:
		t.app.Send(cmdDiagnose)
	case menuQuit:
		t.app.Send(cmdQuit)
	default:
		if i := int(cmd) - menuLang; i >= 0 && i <= len(supportedLangs) {
			t.app.Send(cmdSetLang + command(i))
		}
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
