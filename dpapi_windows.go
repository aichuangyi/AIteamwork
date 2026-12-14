//go:build windows

package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// dpapi_windows.go：DPAPI 封装（§8：CryptProtectData / CryptUnprotectData，
// CRYPTPROTECT_UI_FORBIDDEN，当前用户作用域）。搭子审核澄清：FreeToken Router
// 源码无任何 DPAPI 实现（key 明文存 config），此层为 AIteamwork 新写。
//
// 安全口径：绿包被转发即泄露明文 key；加密后绑定当前 Windows 用户，
// 换用户/换机器解不开 → UI 提示重填（§8 代价说明）。

var (
	crypt32DLL    = syscall.NewLazyDLL("crypt32.dll")
	procProtect   = crypt32DLL.NewProc("CryptProtectData")
	procUnprotect = crypt32DLL.NewProc("CryptUnprotectData")
	kernel32DLL   = syscall.NewLazyDLL("kernel32.dll")
	procLocalFree = kernel32DLL.NewProc("LocalFree")
)

// dpapiBlob 对应 C 的 DATA_BLOB。
type dpapiBlob struct {
	Size uint32
	Data *byte
}

// cryptProtectUIForbidden：无人值守环境禁止 DPAPI 弹窗（§8）。
const cryptProtectUIForbidden = 0x1

// Protect 用 DPAPI 加密明文（当前用户作用域，无 entropy）。
func Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("dpapi: nothing to protect")
	}
	in := dpapiBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out dpapiBlob
	ok, _, _ := procProtect.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // szDataDescr
		0, // pOptionalEntropy
		0, // pvReserved
		0, // pPromptStruct
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if ok == 0 {
		return nil, errors.New("dpapi: CryptProtectData failed")
	}
	if out.Data == nil {
		return nil, errors.New("dpapi: CryptProtectData returned empty blob")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res, nil
}

// Unprotect 解密 DPAPI 密文。换用户/换机器时 CryptUnprotectData 失败，
// 调用方据此提示用户重新填写 Key（§8）。
func Unprotect(ct []byte) ([]byte, error) {
	if len(ct) == 0 {
		return nil, errors.New("dpapi: nothing to unprotect")
	}
	in := dpapiBlob{Size: uint32(len(ct)), Data: &ct[0]}
	var out dpapiBlob
	ok, _, _ := procUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // ppszDataDescr
		0, // pOptionalEntropy
		0, // pvReserved
		0, // pPromptStruct
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if ok == 0 {
		return nil, errors.New("dpapi: CryptUnprotectData failed")
	}
	if out.Data == nil {
		return nil, errors.New("dpapi: CryptUnprotectData returned empty blob")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	res := make([]byte, out.Size)
	copy(res, unsafe.Slice(out.Data, out.Size))
	return res, nil
}
