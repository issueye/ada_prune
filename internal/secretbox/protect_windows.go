//go:build windows

package secretbox

import (
	"fmt"
	"syscall"
	"unsafe"
)

// DPAPI via crypt32 directly: no new dependency, no CGO. The blob is bound to
// the current Windows user, so copying the key file to another account or
// machine does not carry the master key with it.
var (
	crypt32           = syscall.NewLazyDLL("crypt32.dll")
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procProtectData   = crypt32.NewProc("CryptProtectData")
	procUnprotectData = crypt32.NewProc("CryptUnprotectData")
	procLocalFree     = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func protectKeyPayload(payload []byte) ([]byte, error) {
	return dpapiCall(procProtectData, payload)
}

func unprotectKeyPayload(payload []byte) ([]byte, error) {
	return dpapiCall(procUnprotectData, payload)
}

func dpapiCall(proc *syscall.LazyProc, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("secretbox: dpapi: empty payload")
	}
	inBlob := dataBlob{cbData: uint32(len(in)), pbData: &in[0]}
	var outBlob dataBlob
	// CRYPTPROTECT_UI_FORBIDDEN (0x1): never prompt from a background process.
	r, _, errno := proc.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0, 0x1,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return nil, fmt.Errorf("secretbox: dpapi: %w", errno)
	}
	defer func() { _, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData))) }()
	out := make([]byte, outBlob.cbData)
	copy(out, unsafe.Slice(outBlob.pbData, outBlob.cbData))
	return out, nil
}
