package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"time"
)

// M0 地基验证：起本地 HTTP（127.0.0.1 随机端口）→ 开 WebView2 窗口加载 UI →
// UI 内 fetch /api/hello 拿到字符串并显示 → 关窗后进程干净退出。
// M0 不写任何业务代码（无配置、无黑板、无引擎）。

func main() {
	port := freePort()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	url := fmt.Sprintf("http://%s/", addr)

	mux := newMux(port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		showFatal("AIteamwork", fmt.Sprintf("端口 %s 无法监听：%v", addr, err))
		os.Exit(1)
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[http] %v", err)
		}
	}()

	log.Printf("[M0] AIteamwork v%s 监听 %s", Version, url)

	// 等端口真正就绪再开窗口，否则首帧可能连不上
	if err := waitReady(addr, 5 * time.Second); err != nil {
		log.Printf("[ui] 服务尚未就绪：%v（仍然尝试打开界面）", err)
	}

	log.Printf("[ui] 正在打开桌面窗口 %s", url)
	if runDesktop(url) {
		// 窗口路径：关窗 = 退出信号。优雅关闭 HTTP 后进程结束，
		// 任务管理器不应残留。
		log.Println("[ui] 窗口已关闭，准备干净退出")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		log.Println("[退出] 已关闭 HTTP 服务，进程结束")
		return
	}

	// 回落路径（M0 仅记录行为，不判失败，见 §11）：WebView2 不可用时
	// 用系统浏览器打开，服务继续运行直到用户结束进程；M1 起再补托盘/退出入口。
	log.Println("[ui] WebView2 不可用，回落到系统浏览器（服务保持运行）")
	openInBrowser(url)
	select {} // 阻塞：保持 HTTP 服务供浏览器访问
}

// freePort 随机挑一个可用端口（绿色版多台机器共存，避免固定端口冲突）。
func freePort() int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		showFatal("AIteamwork", fmt.Sprintf("无法绑定临时端口：%v", err))
		os.Exit(1)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// waitReady 等待本地服务端口可连接
func waitReady(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("服务未在 %s 就绪", addr)
}

func openInBrowser(url string) {
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start(); err != nil {
		log.Printf("[ui] 打开浏览器失败：%v，请手动访问 %s", err, url)
	}
}
