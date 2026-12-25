//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	crypt32DLL          = syscall.NewLazyDLL("crypt32.dll")
	kernel32DLLSec      = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtect    = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotect  = crypt32DLL.NewProc("CryptUnprotectData")
	procLocalFreeSec    = kernel32DLLSec.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func platformEncryptSecret(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, nil
	}
	inBlob := dataBlob{cbData: uint32(len(plaintext)), pbData: &plaintext[0]}
	var outBlob dataBlob
	r, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI CryptProtectData failed: %v", err)
	}
	defer procLocalFreeSec.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
	out := make([]byte, outBlob.cbData)
	copy(out, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return out, nil
}

func platformDecryptSecret(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, nil
	}
	inBlob := dataBlob{cbData: uint32(len(ciphertext)), pbData: &ciphertext[0]}
	var outBlob dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI CryptUnprotectData failed: %v", err)
	}
	defer procLocalFreeSec.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
	out := make([]byte, outBlob.cbData)
	copy(out, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return out, nil
}

func platformSecretBackend() string { return "windows-dpapi" }
