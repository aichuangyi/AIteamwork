//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// STILL_ACTIVE：GetExitCodeProcess 在进程还没退出时返回的哨兵值。
const stillActive = 259

// startDetached 以「不占父进程、无控制台窗口」的方式启动 exe（升级助手/新版本都用它）。
func startDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x00000008, // DETACHED_PROCESS
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// waitProcessExit 轮询等待指定进程退出（父进程一退出就能安全替换 exe）；
// 超时也返回，靠后续重试兜底。
func waitProcessExit(pid int, timeout time.Duration) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		time.Sleep(time.Second)
		return true
	}
	defer windows.CloseHandle(h)

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var code uint32
		if err := windows.GetExitCodeProcess(h, &code); err == nil && code != stillActive {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}
