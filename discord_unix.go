//go:build !windows

package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type unixPipe struct{ c net.Conn }

func dialDiscord(i int) (pipeConn, error) {
	dirs := []string{os.Getenv("XDG_RUNTIME_DIR"), os.Getenv("TMPDIR"), os.Getenv("TMP"), os.Getenv("TEMP"), "/tmp"}
	var lastErr error
	for _, d := range dirs {
		if d == "" {
			continue
		}
		c, err := net.DialTimeout("unix", filepath.Join(d, fmt.Sprintf("discord-ipc-%d", i)), time.Second)
		if err == nil {
			return &unixPipe{c}, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func (p *unixPipe) Write(b []byte) (int, error) {
	_ = p.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return p.c.Write(b)
}

func (p *unixPipe) readExact(n int, deadline time.Time) ([]byte, error) {
	_ = p.c.SetReadDeadline(deadline)
	buf := make([]byte, n)
	_, err := io.ReadFull(p.c, buf)
	return buf, err
}

func (p *unixPipe) Close() error { return p.c.Close() }

func (p *unixPipe) serverProcess() string { return "" }

// alive peeks without consuming: EOF means Discord closed the socket.
func (p *unixPipe) alive() bool {
	sc, ok := p.c.(syscall.Conn)
	if !ok {
		return true
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return false
	}
	alive := true
	_ = raw.Read(func(fd uintptr) bool {
		var b [1]byte
		n, _, err := syscall.Recvfrom(int(fd), b[:], syscall.MSG_PEEK|syscall.MSG_DONTWAIT)
		if n == 0 && err == nil {
			alive = false // orderly shutdown by the peer
		} else if err != nil && err != syscall.EAGAIN && err != syscall.EWOULDBLOCK {
			alive = false
		}
		return true // never wait
	})
	return alive
}
