//go:build !windows

package main

func protectData([]byte) ([]byte, error)   { return nil, errUnsupported }
func unprotectData([]byte) ([]byte, error) { return nil, errUnsupported }
func setAutostart(bool) error              { return errUnsupported }
