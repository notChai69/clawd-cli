//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func out(d *windows.DataBlob) []byte {
	r := make([]byte, d.Size)
	copy(r, unsafe.Slice(d.Data, d.Size))
	windows.LocalFree(windows.Handle(unsafe.Pointer(d.Data)))
	return r
}

// protect / unprotect — DPAPI CurrentUser без доп. энтропии, как ProtectedData в ClawdApp.
func protect(b []byte) ([]byte, error) {
	var o windows.DataBlob
	if err := windows.CryptProtectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &o); err != nil {
		return nil, err
	}
	return out(&o), nil
}

func unprotect(b []byte) ([]byte, error) {
	var o windows.DataBlob
	if err := windows.CryptUnprotectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &o); err != nil {
		return nil, err
	}
	return out(&o), nil
}
