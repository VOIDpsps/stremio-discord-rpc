//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	procCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = kernel32.NewProc("Process32FirstW")
	procProcess32NextW           = kernel32.NewProc("Process32NextW")
)

type processEntry32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// findStremioProcess returns the PID of a running Stremio 5 shell, or 0.
func findStremioProcess() uint32 {
	const th32csSnapProcess = 0x2
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == uintptr(syscall.InvalidHandle) {
		return 0
	}
	defer syscall.CloseHandle(syscall.Handle(snap))
	var e processEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&e))); r != 0; r, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&e))) {
		name := strings.ToLower(syscall.UTF16ToString(e.ExeFile[:]))
		for _, exe := range stremioExes {
			if name == exe {
				return e.ProcessID
			}
		}
	}
	return 0
}

func stremioNotRunning() bool { return findStremioProcess() == 0 }

// processExitChan is closed when the process exits. It waits on the
// process handle (no polling, no CPU) when possible.
func processExitChan(pid uint32) <-chan struct{} {
	ch := make(chan struct{})
	const synchronize = 0x00100000
	h, _, _ := procOpenProcess.Call(synchronize, 0, uintptr(pid))
	go func() {
		defer close(ch)
		if h != 0 {
			syscall.WaitForSingleObject(syscall.Handle(h), syscall.INFINITE)
			syscall.CloseHandle(syscall.Handle(h))
			return
		}
		for findStremioProcess() == pid { // no access: fall back to polling
			time.Sleep(3 * time.Second)
		}
	}()
	return ch
}

// stremioProcessStart returns when the running Stremio process started
// (Unix ms), or 0. It comes from Windows, not from the page, and does not
// change when the page reloads.
func stremioProcessStart() int64 {
	pid := findStremioProcess()
	if pid == 0 {
		return 0
	}
	const processQueryLimitedInformation = 0x1000
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return 0
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(syscall.Handle(h), &created, &exited, &kernel, &user); err != nil {
		return 0
	}
	return created.Nanoseconds() / int64(time.Millisecond)
}

const shortcutName = "Stremio (Discord).lnk"

// createShortcuts makes "Stremio (Discord)" on the Desktop and in the Start
// menu: it runs StremioRPC.exe --launch (Stremio + RPC, both close
// together). Paths reach PowerShell via environment variables, never
// inside the script text, so no quoting/injection issues.
func createShortcuts() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	icon := self + ",0"
	if st, err := stremioExePath(); err == nil {
		icon = st + ",0"
	}
	return runPowerShell(`$w = New-Object -ComObject WScript.Shell
foreach ($d in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Programs'))) {
  $s = $w.CreateShortcut((Join-Path $d $env:SRPC_NAME))
  $s.TargetPath = $env:SRPC_EXE
  $s.Arguments = '--launch'
  $s.WorkingDirectory = $env:SRPC_DIR
  $s.IconLocation = $env:SRPC_ICON
  $s.Description = 'Stremio com Discord Rich Presence'
  $s.Save()
}`, "SRPC_NAME="+shortcutName, "SRPC_EXE="+self, "SRPC_DIR="+filepath.Dir(self), "SRPC_ICON="+icon)
}

func removeShortcuts() {
	_ = runPowerShell(`foreach ($d in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Programs'))) {
  Remove-Item -LiteralPath (Join-Path $d $env:SRPC_NAME) -ErrorAction SilentlyContinue
}`, "SRPC_NAME="+shortcutName)
}

func runPowerShell(script string, env ...string) error {
	var buf [260]uint16
	n, _, _ := procGetSystemDirectoryW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	ps := filepath.Join(syscall.UTF16ToString(buf[:n]), `WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd.Run()
}

// shortcutScan lists .lnk files as JSON ({path,target,args}). With
// SRPC_PATHS empty it scans the usual places: Desktop (user and public),
// taskbar pins, and the Start menu (user and all users, with subfolders).
const shortcutScan = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
$w = New-Object -ComObject WScript.Shell
$files = @()
if ($env:SRPC_PATHS) {
  $files = $env:SRPC_PATHS -split "` + "`n" + `" | Where-Object { $_ -and (Test-Path -LiteralPath $_ -PathType Leaf) }
} else {
  $flat = @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('CommonDesktopDirectory'),
            (Join-Path $env:APPDATA 'Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar'))
  $deep = @([Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('CommonPrograms'))
  foreach ($d in $flat) { if ($d -and (Test-Path -LiteralPath $d)) { $files += Get-ChildItem -LiteralPath $d -Filter *.lnk -File -ErrorAction SilentlyContinue | ForEach-Object FullName } }
  foreach ($d in $deep) { if ($d -and (Test-Path -LiteralPath $d)) { $files += Get-ChildItem -LiteralPath $d -Filter *.lnk -File -Recurse -ErrorAction SilentlyContinue | ForEach-Object FullName } }
}
$out = @()
foreach ($f in $files) {
  try { $s = $w.CreateShortcut($f); $out += [pscustomobject]@{ path = $f; target = $s.TargetPath; args = $s.Arguments } } catch {}
}
ConvertTo-Json -InputObject @($out) -Compress`

// shortcutRetarget points each .lnk in SRPC_PATHS at SRPC_EXE with
// SRPC_ARGS, keeping its name and icon (the Stremio icon), and prints the
// saved ones.
const shortcutRetarget = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
$w = New-Object -ComObject WScript.Shell
$ok = @()
foreach ($f in ($env:SRPC_PATHS -split "` + "`n" + `")) {
  if (-not $f) { continue }
  try {
    $s = $w.CreateShortcut($f)
    $icon = $s.IconLocation
    if (-not $icon -or $icon -like ',*') { $icon = $s.TargetPath + ',0' }
    $s.TargetPath = $env:SRPC_EXE
    $s.Arguments = [string]$env:SRPC_ARGS
    $s.WorkingDirectory = $env:SRPC_DIR
    $s.IconLocation = $icon
    $s.Save()
    $ok += $f
  } catch {}
}
ConvertTo-Json -InputObject @($ok) -Compress`

func listShortcuts(paths []string) ([]lnkInfo, error) {
	out, err := runPowerShellOutput(shortcutScan, "SRPC_PATHS="+strings.Join(paths, "\n"))
	if err != nil {
		return nil, err
	}
	var l []lnkInfo
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, fmt.Errorf("lista de atalhos: %w", err)
	}
	return l, nil
}

func retargetShortcuts(paths []string, target, args string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out, err := runPowerShellOutput(shortcutRetarget, "SRPC_PATHS="+strings.Join(paths, "\n"),
		"SRPC_EXE="+target, "SRPC_ARGS="+args, "SRPC_DIR="+filepath.Dir(target))
	if err != nil {
		return nil, err
	}
	var ok []string
	if err := json.Unmarshal(out, &ok); err != nil {
		return nil, fmt.Errorf("atalhos alterados: %w", err)
	}
	return ok, nil
}

func runPowerShellOutput(script string, env ...string) ([]byte, error) {
	var buf [260]uint16
	n, _, _ := procGetSystemDirectoryW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	ps := filepath.Join(syscall.UTF16ToString(buf[:n]), `WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	return bytes.TrimPrefix(bytes.TrimSpace(out), []byte("\xef\xbb\xbf")), err
}
