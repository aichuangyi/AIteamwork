package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strings"
)

//go:embed ui
var uiFS embed.FS

// newMux M0 路由：静态 UI + 一个地基验证端点。
// §8 的两道安全闸（key 掩码、Host/Origin 校验）M0 先落 Host/Origin 校验骨架，
// M1 起在 /api/* 上全面启用。
func newMux(port int) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// 只服务 UI：其余路径一律 404，不留探测面
		if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/ui/") {
			http.NotFound(w, r)
			return
		}
		serveStatic(w, r)
	})

	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		if !allowLocalOnly(w, r, port) {
			return
		}
		// M0 地基验证：窗口内 fetch 拿到的字符串，UI 原样显示。
		writeJSON(w, map[string]any{
			"message": fmt.Sprintf("地基验证通过：WebView2 窗口内 HTTP 请求打通（端口 %d，v%s）", port, Version),
			"port":    port,
			"version": Version,
		})
	})

	return mux
}

// serveStatic 内嵌 UI 静态资源
func serveStatic(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		http.Error(w, "ui embed failed", http.StatusInternalServerError)
		return
	}
	// 路径清理：防目录穿越
	name := strings.TrimPrefix(r.URL.Path, "/ui/")
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		name = "index.html"
	}
	if strings.Contains(name, "..") || strings.ContainsAny(name, "\\") {
		http.NotFound(w, r)
		return
	}
	file, err := sub.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	stat, _ := file.Stat()
	// 开发期热调试友好：每次读盘（M0 规模可忽略）
	http.ServeContent(w, r, name, stat.ModTime(), file.(io.ReadSeeker))
}

// allowLocalOnly §8 闸②：仅放行本机 UI 来源（Host 指向 127.0.0.1:<本端口>，
// Origin 为空或同源），拒绝非本机页面的跨站请求。
func allowLocalOnly(w http.ResponseWriter, r *http.Request, port int) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host != "127.0.0.1" && host != "localhost" {
		http.Error(w, "forbidden: non-local Host", http.StatusForbidden)
		return false
	}
	if portStr := r.Header.Get("X-Local-Port"); portStr != "" && portStr != fmt.Sprint(port) {
		http.Error(w, "forbidden: port mismatch", http.StatusForbidden)
		return false
	}
	origin := r.Header.Get("Origin")
	if origin != "" {
		u := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
		if ohost, _, err := net.SplitHostPort(u); err == nil {
			if ohost != "127.0.0.1" && ohost != "localhost" {
				http.Error(w, "forbidden: cross-origin request", http.StatusForbidden)
				return false
			}
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
