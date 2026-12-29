//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var (
	crypt32                = sysDLL("crypt32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	procLocalFree          = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	Size uint32
	Data *byte
}

const cryptProtectUIForbidden = 0x1

// protectData encrypts for the current Windows user (DPAPI).
func protectData(b []byte) ([]byte, error)   { return dpapi(procCryptProtectData, b) }
func unprotectData(b []byte) ([]byte, error) { return dpapi(procCryptUnprotectData, b) }

func dpapi(proc *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("nada para proteger")
	}
	in := dataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out dataBlob
	r, _, err := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// setAutostart adds or removes StremioRPC from the programs that start with
// Windows (current user, no admin rights).
func setAutostart(on bool) error {
	if !on {
		return regDelete(runKey, appName)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return regSetString(runKey, appName, `"`+self+`"`)
}
