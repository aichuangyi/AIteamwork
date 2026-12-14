//go:build !windows

package main

// dpapi_other.go：非 Windows 降级。生产只出 Windows 绿包；此文件让测试
// 可在其他平台跑通链路。降级 = 明文直通（§7.3：非 Windows 明文 + UI 警告）。

// Protect 明文直通（非 Windows 降级）。
func Protect(plain []byte) ([]byte, error) { return plain, nil }

// Unprotect 明文直通（非 Windows 降级）。
func Unprotect(ct []byte) ([]byte, error) { return ct, nil }
