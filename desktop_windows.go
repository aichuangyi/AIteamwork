//go:build windows

package main

import (
	"os"
	"path/filepath"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	procMessageBoxW      = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	procGetSystemMetrics = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")
	procLoadImageW       = windows.NewLazySystemDLL("user32.dll").NewProc("LoadImageW")
	procSendMessageW     = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageW")
	procGetModuleHandleW = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

// windowSize 窗口取屏幕的 88%（紧凑布局：侧栏 250px + 主区，避免大屏大量留白）
func windowSize() (uint, uint) {
	w, h := 1120, 740
	if sw, _, _ := procGetSystemMetrics.Call(0); sw > 0 {
		if int(sw)*88/100 < w {
			w = int(sw) * 88 / 100
		}
	}
	if sh, _, _ := procGetSystemMetrics.Call(1); sh > 0 {
		if int(sh)*88/100 < h {
			h = int(sh) * 88 / 100
		}
	}
	if w < 980 {
		w = 980
	}
	if h < 620 {
		h = 620
	}
	return uint(w), uint(h)
}

// 图标资源由 tools\make_icon.ps1 画好（assets\app.ico）→ rsrc.exe 写成
// rsrc_windows_amd64.syso 嵌进 exe，资源组 ID 固定 1（见 build.bat）。
const (
	wmSetIcon    = 0x0080
	iconSmall    = 0
	iconBig      = 1
	imageIcon    = 1
	lrShared     = 0x00008000
	appIconResID = 1
)

// applyAppIcon 把嵌入的图标挂到窗口上：标题栏与任务栏都不再是 Go 的默认灰图标。
// 资源缺失或系统调用失败时静默返回（图标只是门面，不影响功能）。
func applyAppIcon(w webview2.WebView) {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd := uintptr(w.Window())
	if hInst == 0 || hwnd == 0 {
		return
	}
	// ICON_BIG 走 SM_CXICON/SM_CYICON，ICON_SMALL 走 SM_CXSMICON/SM_CYSMICON，
	// 显式取尺寸让高 DPI 下也能挑到最合适的那一帧。
	for _, slot := range []struct{ id, cxMetric, cyMetric uintptr }{
		{iconBig, 11, 12},
		{iconSmall, 49, 50},
	} {
		cx, _, _ := procGetSystemMetrics.Call(slot.cxMetric)
		cy, _, _ := procGetSystemMetrics.Call(slot.cyMetric)
		h, _, _ := procLoadImageW.Call(hInst, appIconResID, imageIcon, cx, cy, lrShared)
		if h == 0 {
			h, _, _ = procLoadImageW.Call(hInst, appIconResID, imageIcon, 0, 0, lrShared)
		}
		if h == 0 {
			continue
		}
		procSendMessageW.Call(hwnd, wmSetIcon, slot.id, h)
	}
}

// runDesktop 打开 WebView2 原生窗口并阻塞到窗口关闭。
// 返回 false 表示 WebView2 运行时不可用，调用方应回落到系统浏览器。
func runDesktop(url string) bool {
	dataPath := ""
	if cache, err := os.UserCacheDir(); err == nil {
		dataPath = filepath.Join(cache, "AIteamwork", "WebView2")
		_ = os.MkdirAll(dataPath, 0o755)
	}

	width, height := windowSize()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  "AIteamwork",
			Width:  width,
			Height: height,
			Center: true,
		},
	})
	if w == nil {
		return false
	}
	defer w.Destroy()

	w.Navigate(url)
	applyAppIcon(w)

	// B6：窗口模式下页面「退出」按钮（POST /api/quit → quitRequested）此前无人监听，
	// 按钮无效。这里挂监听：收到信号后切回窗口线程终止消息循环（Terminate 内部是
	// PostQuitMessage，只在调用线程生效，必须经 Dispatch 回到窗口线程），
	// Run() 返回后主流程照常干净退出，与用户点 X 关窗等价。
	quitWatch := make(chan struct{})
	go func() {
		select {
		case <-quitRequested:
			w.Dispatch(func() { w.Terminate() })
		case <-quitWatch:
		}
	}()

	w.Run()
	close(quitWatch) // 正常关窗路径：消息循环已退出，通知监听 goroutine 收工
	return true
}

// showFatal 弹原生错误框（GUI 子系统没有控制台）
func showFatal(title, msg string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(msg)
	const mbIconError = 0x00000010
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconError)
}
