//go:build windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	// kernel32 is on Go's list of DLLs always loaded from System32.
	kernel32                        = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemDirectoryW         = kernel32.NewProc("GetSystemDirectoryW")
	procPeekNamedPipe               = kernel32.NewProc("PeekNamedPipe")
	procGetNamedPipeServerProcessId = kernel32.NewProc("GetNamedPipeServerProcessId")
	procOpenProcess                 = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW  = kernel32.NewProc("QueryFullProcessImageNameW")
)

// sysDLL loads a DLL by absolute System32 path, so a planted DLL next to
// the exe (e.g. in Downloads, when run elevated by --install) is never used.
func sysDLL(name string) *syscall.LazyDLL {
	var buf [260]uint16
	n, _, _ := procGetSystemDirectoryW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return syscall.NewLazyDLL(name) // known DLLs still resolve from System32
	}
	return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(buf[:n]), name))
}

const (
	// SECURITY_IDENTIFICATION: the pipe server may learn who we are but can
	// not impersonate our token (blocks pipe-squatting privilege tricks).
	securitySqosPresent    = 0x00100000
	securityIdentification = 0x00010000
	processQueryLimited    = 0x1000
)

// winPipe wraps a synchronous named-pipe handle. Reads only happen after
// PeekNamedPipe reports enough bytes, so a read can never block forever
// (and never blocks a concurrent write on the same synchronous handle).
type winPipe struct{ h syscall.Handle }

func dialDiscord(i int) (pipeConn, error) {
	name, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i))
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_EXISTING, securitySqosPresent|securityIdentification, 0)
	if err != nil {
		return nil, err
	}
	return &winPipe{h: h}, nil
}

// Write gives up after 5 s: on a synchronous handle a frozen Discord could
// otherwise block the whole app (tray, stop, Stremio closing) forever.
func (p *winPipe) Write(b []byte) (int, error) {
	type result struct {
		n   uint32
		err error
	}
	ch := make(chan result, 1)
	go func() {
		var n uint32
		err := syscall.WriteFile(p.h, b, &n, nil)
		ch <- result{n, err}
	}()
	select {
	case r := <-ch:
		return int(r.n), r.err
	case <-time.After(5 * time.Second):
		return 0, errors.New("o Discord não aceitou dados em 5 s (travado?)")
	}
}

// alive: PeekNamedPipe fails (ERROR_BROKEN_PIPE) once Discord closed its end.
func (p *winPipe) alive() bool {
	_, err := p.available()
	return err == nil
}

func (p *winPipe) available() (uint32, error) {
	var avail uint32
	r, _, e := procPeekNamedPipe.Call(uintptr(p.h), 0, 0, 0, uintptr(unsafe.Pointer(&avail)), 0)
	if r == 0 {
		return 0, e
	}
	return avail, nil
}

func (p *winPipe) readExact(n int, deadline time.Time) ([]byte, error) {
	buf := make([]byte, n)
	got := 0
	for got < n {
		avail, err := p.available()
		if err != nil {
			return nil, err
		}
		if avail == 0 {
			if time.Now().After(deadline) {
				return nil, errors.New("timeout lendo do Discord")
			}
			time.Sleep(15 * time.Millisecond)
			continue
		}
		want := n - got
		if int(avail) < want {
			want = int(avail)
		}
		var r uint32
		if err := syscall.ReadFile(p.h, buf[got:got+want], &r, nil); err != nil {
			return nil, err
		}
		got += int(r)
	}
	return buf, nil
}

func (p *winPipe) Close() error { return syscall.CloseHandle(p.h) }

// serverProcess returns the executable name of the process that owns the
// pipe (normally Discord.exe), so impostors can be spotted.
func (p *winPipe) serverProcess() string {
	var pid uint32
	if r, _, _ := procGetNamedPipeServerProcessId.Call(uintptr(p.h), uintptr(unsafe.Pointer(&pid))); r == 0 {
		return ""
	}
	h, _, _ := procOpenProcess.Call(processQueryLimited, 0, uintptr(pid))
	if h == 0 {
		return fmt.Sprintf("pid %d", pid)
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	var buf [1024]uint16
	n := uint32(len(buf))
	if r, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return fmt.Sprintf("pid %d", pid)
	}
	return strings.ToLower(filepath.Base(syscall.UTF16ToString(buf[:n])))
}
