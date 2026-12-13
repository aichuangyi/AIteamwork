package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// P2-1：空会话列表必须序列化为 [] 而不是 null（前端 .map 依赖数组）。
func TestSessionsEmptyReturnsArrayNotNull(t *testing.T) {
	mux := newMux(8237)
	req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	req.Host = "127.0.0.1:8237"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := strings.TrimSpace(w.Body.String())
	if body == "null" {
		t.Fatal("空会话列表返回 null，应为 []")
	}
	if !strings.HasPrefix(body, "[") {
		t.Fatalf("会话列表应为 JSON 数组，实际: %q", body)
	}
}

// P2-1：回看会话黑板接口对不存在的会话返回带 error 的 JSON（而非崩溃/裸 500）。
func TestSessionBoardMissingReturnsError(t *testing.T) {
	mux := newMux(8237)
	req := httptest.NewRequest(http.MethodGet, "/api/session/nope/board", nil)
	req.Host = "127.0.0.1:8237"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200（错误在 body 里）", w.Code)
	}
	if !strings.Contains(w.Body.String(), "error") {
		t.Fatalf("期望 error 字段，实际: %q", w.Body.String())
	}
}

// P2-5：POST /api/quit 必须向 quitRequested 通道发信号。
func TestQuitSignalsRequested(t *testing.T) {
	select {
	case <-quitRequested: // 清掉历史信号，避免干扰
	default:
	}
	mux := newMux(8237)
	req := httptest.NewRequest(http.MethodPost, "/api/quit", nil)
	req.Host = "127.0.0.1:8237"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	select {
	case <-quitRequested:
		// 信号已送达
	default:
		t.Fatal("POST /api/quit 未向 quitRequested 发信号")
	}
}

// P2-6：Origin 端口与本端口不一致时必须拒绝（只校验主机名不够）。
func TestAllowLocalOnlyOriginPortMismatch(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8237/api/config", nil)
	req.Host = "127.0.0.1:8237"
	req.Header.Set("Origin", "http://127.0.0.1:9999")
	w := httptest.NewRecorder()
	if allowLocalOnly(w, req, 8237) {
		t.Fatal("allowLocalOnly 应拒绝 Origin 端口不匹配的请求")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

// P2-6：同源同端口应放行。
func TestAllowLocalOnlySameOriginPort(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8237/api/config", nil)
	req.Host = "127.0.0.1:8237"
	req.Header.Set("Origin", "http://127.0.0.1:8237")
	w := httptest.NewRecorder()
	if !allowLocalOnly(w, req, 8237) {
		t.Fatal("allowLocalOnly 应放行同源同端口请求")
	}
}
