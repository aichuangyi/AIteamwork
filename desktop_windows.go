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
	procMessageBoxW        = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	procGetSystemMetrics   = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")
	procLoadImageW         = windows.NewLazySystemDLL("user32.dll").NewProc("LoadImageW")
	procSendMessageW       = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageW")
	procGetModuleHandleW   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	procSetProcessDPIAware = windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDPIAware")
	procGetClassNameW      = windows.NewLazySystemDLL("user32.dll").NewProc("GetClassNameW")
	procCreateSolidBrush   = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
	procSetClassLongPtrW   = windows.NewLazySystemDLL("user32.dll").NewProc("SetClassLongPtrW")
	procDwmSetWindowAttribute = windows.NewLazySystemDLL("dwmap.dll").NewProc("DwmSetWindowAttribute")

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

// applyWindowBackground 把窗口类背景刷设为当前主题底色（dark #0d1117 / light #ffffff）。
// go-webview2 注册窗口类时 HBrBackground 留空，客户区完全交给 WebView2 控制器覆盖；
// 一旦控制器与客户区出现 1px 级间隙（高 DPI 缩放的边缘），露出的就是系统 accent
// windowTheme 读取界面主题（dark | light），读不到时按默认 dark 处理。
func windowTheme() string {
	if cfg, err := loadConfig(); err == nil && cfg.Settings.Theme == "light" {
		return "light"
	}
	return "dark"
}

// applyWindowBackground 把窗口类背景刷设为当前主题底色（dark #0d1117 / light #ffffff）。
// go-webview2 注册窗口类时 HBrBackground 留空，客户区完全交给 WebView2 控制器覆盖；
// 一旦控制器与客户区出现 1px 级间隙（高 DPI 缩放的边缘），露出的就是系统 accent
// 蓝色。刷成主题底色后，残余间隙与界面融为一体不再刺眼。
// 色值与 ui/style.css 的 --bg 保持一致；主题在运行时切换不重刷（间隙修复后基本不出现）。
func applyWindowBackground(w webview2.WebView) {
	hwnd := uintptr(w.Window())
	if hwnd == 0 {
		return
	}
	// COLORREF 是 0x00BBGGRR：dark #0d1117 → 0x0011170D，light #ffffff → 0x00FFFFFF
	var color uintptr
	if windowTheme() == "light" {
		color = 0x00FFFFFF
	} else {
		color = 0x0011170D
	}
	brush, _, _ := procCreateSolidBrush.Call(color)
	if brush == 0 {
		return
	}
	// GCLP_HBRBACKGROUND = -10（uintptr 按位取反写法）
	procSetClassLongPtrW.Call(hwnd, ^uintptr(9), brush)
}

// applyWindowBorderColor 去掉 Windows 11 的 accent 蓝描边：客户区内沿有一圈
// 系统画的 1px 蓝色边框（浅色模式下灰框+蓝线非常刺眼），用 DWMWA_BORDER_COLOR /
// DWMWA_VISIBLE_FRAME_BORDER_COLOR 改成与页面底色一致的颜色，视觉上"融进"窗口。
// Windows 10 或旧版本不支持这些属性，调用失败时静默保持系统默认。
func applyWindowBorderColor(w webview2.WebView) {
	hwnd := uintptr(w.Window())
	if hwnd == 0 {
		return
	}
	var color uintptr
	if windowTheme() == "light" {
		color = 0x00FFFFFF
	} else {
		color = 0x0011170D
	}
	for _, attr := range []uintptr{34, 37} { // DWMWA_BORDER_COLOR / DWMWA_VISIBLE_FRAME_BORDER_COLOR
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, attr, uintptr(unsafe.Pointer(&color)), 4)
	}
}

// runDesktop 打开 WebView2 原生窗口并阻塞到窗口关闭。
// 返回 false 表示 WebView2 运行时不可用，调用方应回落到系统浏览器。
func runDesktop(url string) bool {
	// DPI 感知必须在创建任何窗口之前设置：进程默认 DPI-unaware，GetClientRect 返回
	// 虚拟坐标，而 WebView2 控制器按物理坐标解释 → 控制器比客户区小一圈，间隙露出
	// 系统 accent 蓝色（上/左/右蓝边）。SetProcessDPIAware 让两边坐标系一致。
	_, _, _ = procSetProcessDPIAware.Call()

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
	applyWindowBackground(w)
	applyWindowBorderColor(w)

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
