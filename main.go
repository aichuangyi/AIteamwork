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

// M1 接力模式：起本地 HTTP（127.0.0.1 随机端口）→ 开 WebView2 窗口加载 UI →
// UI 通过 /api 与本地服务交互（配置、提问、SSE 事件流）→ 关窗后进程干净退出。
// 回落路径：WebView2 不可用时用系统浏览器打开，/api/quit 或 Ctrl+C 可退出。

func main() {
	// 升级助手模式：等旧进程退出 → 替换 exe → 拉起新版本，然后自己退出。
	if pid, target, ok := parseApplyUpdateArgs(os.Args[1:]); ok {
		if err := runUpdaterHelper(pid, target); err != nil {
			log.Printf("[update] 助手失败：%v", err)
		}
		return
	}
	// 上次点了「稍后」：本次启动先把新版本装上，再交给它继续跑。
	cleanupStaleBinaries()
	if applyPendingOnStart() {
		return
	}

	// 一次绑定拿到监听器：探测端口再关监听重听存在 TOCTOU 窗口（pi 审核 P2-2），
	// 期间别的进程可能抢走端口——直接持有 ln 复用，端口从 ln.Addr() 取。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		showFatal("AIteamwork", fmt.Sprintf("无法绑定本地端口：%v", err))
		os.Exit(1)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	url := fmt.Sprintf("http://%s/", addr)

	mux := newMux(port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[http] %v", err)
		}
	}()
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[http] %v", err)
		}
	}()

	log.Printf("[M1] AIteamwork v%s 监听 %s", Version, url)

	// 等端口真正就绪再开窗口，否则首帧可能连不上
	if err := waitReady(addr, 5*time.Second); err != nil {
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

	// 回落路径：WebView2 不可用时用系统浏览器打开，服务继续运行；
	// 用户点页面「退出」按钮（POST /api/quit）或按 Ctrl+C 即可干净退出（P2-5）。
	log.Println("[ui] WebView2 不可用，回落到系统浏览器（服务保持运行）")
	openInBrowser(url)
	select {
	case <-quitRequested:
		log.Println("[退出] 收到退出信号，准备干净退出")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		log.Println("[退出] 已关闭 HTTP 服务，进程结束")
	}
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
