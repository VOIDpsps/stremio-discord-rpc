//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32   = sysDLL("user32.dll")
	advapi32 = sysDLL("advapi32.dll")

	procCreateMutexW    = kernel32.NewProc("CreateMutexW")
	procCreateEventW    = kernel32.NewProc("CreateEventW")
	procOpenEventW      = kernel32.NewProc("OpenEventW")
	procSetEvent        = kernel32.NewProc("SetEvent")
	procAttachConsole   = kernel32.NewProc("AttachConsole")
	procAllocConsole    = kernel32.NewProc("AllocConsole")
	procMessageBoxW     = user32.NewProc("MessageBoxW")
	procRegCreateKeyExW = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procShellExecuteW   = sysDLL("shell32.dll").NewProc("ShellExecuteW")
)

const (
	errorAlreadyExists = 183
	eventModifyState   = 0x0002
	hkeyCurrentUser    = 0x80000001
	keySetValue        = 0x0002
	regSZ              = 1
	createNoWindow     = 0x08000000
	detachedProcess    = 0x00000008

	mutexName = `Local\StremioRPC_SingleInstance`
	stopName  = `Local\StremioRPC_Stop`

	webview2ArgsKey = `Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments`
	runKey          = `Software\Microsoft\Windows\CurrentVersion\Run`
)

// Executables of Stremio 5 shells that use WebView2.
var stremioExes = []string{"stremio-shell-ng.exe"}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func singleInstance() (func(), bool) {
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16(mutexName))))
	if h == 0 {
		logf("não foi possível criar o controle de instância única (%v) — continuando", err)
		return func() {}, true
	}
	if errno, ok := err.(syscall.Errno); ok && errno == errorAlreadyExists {
		syscall.CloseHandle(syscall.Handle(h))
		return nil, false
	}
	return func() { syscall.CloseHandle(syscall.Handle(h)) }, true
}

// stopSignal returns a channel closed when another process runs --stop.
func stopSignal() <-chan struct{} {
	ch := make(chan struct{})
	h, _, err := procCreateEventW.Call(0, 1, 0, uintptr(unsafe.Pointer(u16(stopName))))
	if h == 0 {
		logf("--stop não vai funcionar nesta execução (%v); use \"Sair\" na bandeja", err)
		return ch
	}
	go func() {
		syscall.WaitForSingleObject(syscall.Handle(h), syscall.INFINITE)
		close(ch)
	}()
	return ch
}

func signalStop() bool {
	h, _, _ := procOpenEventW.Call(eventModifyState, 0, uintptr(unsafe.Pointer(u16(stopName))))
	if h == 0 {
		return false
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	r, _, _ := procSetEvent.Call(h)
	return r != 0
}

func regSetString(path, name, value string) error {
	var key syscall.Handle
	r, _, _ := procRegCreateKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(u16(path))), 0, 0, 0,
		keySetValue, 0, uintptr(unsafe.Pointer(&key)), 0)
	if r != 0 {
		return syscall.Errno(r)
	}
	defer syscall.RegCloseKey(key)
	data, _ := syscall.UTF16FromString(value)
	r, _, _ = procRegSetValueExW.Call(uintptr(key), uintptr(unsafe.Pointer(u16(name))), 0, regSZ,
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func regDelete(path, name string) error {
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(hkeyCurrentUser, u16(path), 0, keySetValue, &key); err != nil {
		if err == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
		return err
	}
	defer syscall.RegCloseKey(key)
	r, _, _ := procRegDeleteValueW.Call(uintptr(key), uintptr(unsafe.Pointer(u16(name))))
	if r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(r)
	}
	return nil
}

func isAccessDenied(err error) bool { return errors.Is(err, syscall.ERROR_ACCESS_DENIED) } // also inside errors.Join

var procShellExecuteExW = sysDLL("shell32.dll").NewProc("ShellExecuteExW")

type shellExecuteInfo struct {
	CbSize         uint32
	FMask          uint32
	Hwnd           uintptr
	LpVerb         *uint16
	LpFile         *uint16
	LpParameters   *uint16
	LpDirectory    *uint16
	NShow          int32
	HInstApp       uintptr
	LpIDList       uintptr
	LpClass        *uint16
	HkeyClass      uintptr
	DwHotKey       uint32
	HIconOrMonitor uintptr
	HProcess       syscall.Handle
}

// runElevated reruns this exe with a UAC prompt for one step only
// (HKCU\\Software\\Policies is admin-only) and waits for it. The elevated
// copy writes the registry and exits: it never starts the app, so
// StremioRPC itself always runs with normal user rights.
func runElevated(args string) (exitCode uint32, err error) {
	self, err := os.Executable()
	if err != nil {
		return 1, err
	}
	const seeMaskNoCloseProcess, seeMaskNoAsync = 0x40, 0x100
	sei := shellExecuteInfo{
		FMask:        seeMaskNoCloseProcess | seeMaskNoAsync,
		LpVerb:       u16("runas"),
		LpFile:       u16(self),
		LpParameters: u16(args),
		LpDirectory:  u16(filepath.Dir(self)),
	}
	sei.CbSize = uint32(unsafe.Sizeof(sei))
	if r, _, e := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei))); r == 0 {
		return 1, fmt.Errorf("permissão de administrador negada ou cancelada (%v)", e)
	}
	if sei.HProcess == 0 {
		return 1, errors.New("processo elevado não iniciou")
	}
	defer syscall.CloseHandle(sei.HProcess)
	syscall.WaitForSingleObject(sei.HProcess, syscall.INFINITE)
	err = syscall.GetExitCodeProcess(sei.HProcess, &exitCode)
	return exitCode, err
}

// isElevated reports whether this process runs with an elevated (admin)
// token. The main loop refuses to run elevated: it writes files in a
// user-writable folder and talks to pipes other programs could create.
func isElevated() bool {
	var tok syscall.Token
	p, _ := syscall.GetCurrentProcess()
	if syscall.OpenProcessToken(p, syscall.TOKEN_QUERY, &tok) != nil {
		return false
	}
	defer tok.Close()
	var elevated, n uint32
	const tokenElevation = 20
	if syscall.GetTokenInformation(tok, tokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &n) != nil {
		return false
	}
	return elevated != 0
}

// doInstall prepares the chosen run mode:
//   - auto/always: WebView2 policy (admin) + start at login (tiny idle
//     watcher in "auto");
//   - launch: no start at login and no WebView2 policy (the shortcut passes
//     the port through an environment variable); a policy left by an
//     earlier auto/always install is removed (UAC only in that case).
func doInstall(port int, mode string) error {
	if mode == "launch" {
		if err := regDelete(runKey, appName); err != nil {
			return err
		}
		// A policy left by an earlier auto/always install would keep the
		// DevTools port open on every Stremio start, even outside the
		// shortcut. Remove it — only if present, since deleting under
		// Policies needs admin (UAC) and most launch installs have none.
		if v, err := policyValue(); err == nil && v != "" {
			return removePolicy()
		}
		return nil
	}
	arg := "--remote-debugging-port=" + itoa(port)
	for _, exe := range stremioExes {
		if err := regSetString(webview2ArgsKey, exe, arg); err != nil {
			return err
		}
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return regSetString(runKey, appName, `"`+self+`"`)
}

func doUninstall() error {
	return errors.Join(regDelete(runKey, appName), removePolicy())
}

func removePolicy() error {
	var errs []error
	for _, exe := range stremioExes {
		errs = append(errs, regDelete(webview2ArgsKey, exe))
	}
	return errors.Join(errs...)
}

func startDetached(args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | detachedProcess}
	return cmd.Start()
}

func notify(msg string) {
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(msg))), uintptr(unsafe.Pointer(u16(appName))), 0x40)
}

// attachConsole gives the GUI-subsystem exe a console for --console.
func attachConsole() {
	const attachParentProcess = ^uintptr(0) // (DWORD)-1
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r == 0 {
		procAllocConsole.Call()
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

var procOpenMutexW = kernel32.NewProc("OpenMutexW")

// instanceRunning reports whether the main StremioRPC instance is running.
func instanceRunning() bool {
	const synchronize = 0x00100000
	h, _, _ := procOpenMutexW.Call(synchronize, 0, uintptr(unsafe.Pointer(u16(mutexName))))
	if h == 0 {
		return false
	}
	syscall.CloseHandle(syscall.Handle(h))
	return true
}

// policyValue reads the WebView2 argument policy written by --install.
func policyValue() (string, error) {
	const keyQueryValue = 0x0001
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(hkeyCurrentUser, u16(webview2ArgsKey), 0, keyQueryValue, &key); err != nil {
		return "", err
	}
	defer syscall.RegCloseKey(key)
	var typ, n uint32
	name := u16(stremioExes[0])
	if err := syscall.RegQueryValueEx(key, name, nil, &typ, nil, &n); err != nil {
		return "", err
	}
	buf := make([]uint16, n/2+1)
	if err := syscall.RegQueryValueEx(key, name, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return "", err
	}
	return syscall.UTF16ToString(buf), nil
}

// openPath opens a file with its default program (config.json, the log).
func openPath(path string) {
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(path))), 0, 0, 1)
	if r > 32 {
		return
	}
	// No program associated with .json/.log: fall back to Notepad.
	var buf [260]uint16
	n, _, _ := procGetSystemDirectoryW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	notepad := filepath.Join(filepath.Dir(syscall.UTF16ToString(buf[:n])), "notepad.exe")
	if err := exec.Command(notepad, path).Start(); err != nil {
		notify("Não foi possível abrir " + path + ": " + err.Error())
	}
}

// stremioExePath finds the Stremio 5 executable in its default location.
func stremioExePath() (string, error) {
	cands := []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Stremio", "stremio-shell-ng.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Stremio", "stremio-shell-ng.exe"),
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("stremio-shell-ng.exe não encontrado em %s", strings.Join(cands, " ou "))
}

// launchStremio starts Stremio with the DevTools port enabled through the
// WebView2 environment variable — no registry, no admin rights — and makes
// sure StremioRPC itself is running.
func launchStremio(port int) error {
	exe, err := stremioExePath()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(), "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port="+itoa(port))
	if err := cmd.Start(); err != nil {
		return err
	}
	// Always start an RPC: if the previous one is still shutting down (Stremio
	// was closed and reopened quickly), the new one waits for it to exit.
	return startDetached("--from-launch")
}
