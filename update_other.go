//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// startDetached 非 Windows 平台：普通脱离启动（绿色版只发 Windows，这里仅为可编译）。
func startDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// waitProcessExit 非 Windows 平台：轮询探测目标进程是否还在。
func waitProcessExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p, err := os.FindProcess(pid)
		if err != nil {
			return true
		}
		if err := p.Signal(syscall.Signal(0)); err != nil {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}
