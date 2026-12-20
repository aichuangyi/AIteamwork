package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	req.Header.Set("Origin", "http://127.0.0.1:8237")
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

// Codex 审核 P0：无端口的恶意 Origin（https://evil.example）SplitHostPort 解析失败，
// 旧实现跳过整个校验块放行；修复后按 host-only 解析照样拒。
func TestAllowLocalOnlyOriginNoPort(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8237/api/config", nil)
	req.Host = "127.0.0.1:8237"
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	if allowLocalOnly(w, req, 8237) {
		t.Fatal("allowLocalOnly 应拒绝无端口的外部 Origin")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

// M2：POST /api/export 路由级验证——paste 剥锚点、full 保全文（也剥锚点）、
// 双文件落盘、路径穿越与不存在会话均被拒。
func TestExportRoute(t *testing.T) {
	dir := t.TempDir()
	orig := sessionsRootFn
	sessionsRootFn = func() string { return dir }
	defer func() { sessionsRootFn = orig }()

	sid := "test-export-1"
	sessionDir := filepath.Join(dir, sid)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	board := "# 讨论黑板\n\n## 问题\n如何评估推理能力？\n\n" +
		"<!-- at:round=1 speaker=a role=proposer -->\n方案甲：分维度评测。\n\n" +
		"<!-- at:round=1 speaker=b role=reviewer -->\n反驳：维度权重没定。\n\n"
	if err := os.WriteFile(filepath.Join(sessionDir, "board.md"), []byte(board), 0o644); err != nil {
		t.Fatal(err)
	}
	writeMeta(sessionDir, map[string]any{"id": sid, "question": "如何评估推理能力？", "mode": "relay"})

	mux := newMux(8237)
	post := func(format string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/export",
			strings.NewReader(`{"sessionID":"`+sid+`","format":"`+format+`"}`))
		req.Host = "127.0.0.1:8237"
		req.Header.Set("Origin", "http://127.0.0.1:8237")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()

	}
	// paste：剥锚点、保留问题 + 各方立场
	code, body := post("paste")
	if code != http.StatusOK {
		t.Fatalf("paste export status = %d, body = %s", code, body)
	}
	var resp struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(resp.Text, "<!-- at:") {
		t.Fatalf("paste 导出应剥掉锚点: %q", resp.Text)
	}
	if !strings.Contains(resp.Text, "如何评估推理能力？") || !strings.Contains(resp.Text, "方案甲") || !strings.Contains(resp.Text, "反驳") {
		t.Fatalf("paste 导出缺问题或立场: %q", resp.Text)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, "export-paste.md")); err != nil {
		t.Fatalf("export-paste.md 未落盘: %v", err)
	}

	// full：完整记录（正文保留、锚点剥掉）
	code, body = post("full")
	if code != http.StatusOK {
		t.Fatalf("full export status = %d, body = %s", code, body)
	}
	var resp2 struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(body), &resp2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp2.Text, "反驳：维度权重没定。") {
		t.Fatalf("full 导出缺发言正文: %q", resp2.Text)
	}
	if strings.Contains(resp2.Text, "<!-- at:") {
		t.Fatalf("full 导出应剥掉锚点: %q", resp2.Text)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, "export-full.md")); err != nil {
		t.Fatalf("export-full.md 未落盘: %v", err)
	}

	// 路径穿越被拒
	req := httptest.NewRequest(http.MethodPost, "/api/export",
		strings.NewReader(`{"sessionID":"../escape","format":"paste"}`))
	req.Host = "127.0.0.1:8237"
	req.Header.Set("Origin", "http://127.0.0.1:8237")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "非法会话 id") {
		t.Fatalf("路径穿越未被拒绝: status=%d body=%s", w.Code, w.Body.String())
	}

	// 不存在的会话
	req = httptest.NewRequest(http.MethodPost, "/api/export",
		strings.NewReader(`{"sessionID":"nope","format":"paste"}`))
	req.Host = "127.0.0.1:8237"
	w = httptest.NewRecorder()
	req.Header.Set("Origin", "http://127.0.0.1:8237")
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "error") {
		t.Fatalf("不存在会话应返回 error: status=%d body=%s", w.Code, w.Body.String())
	}
}

// §6 / §4.1：结论页写入 meta 的少数派与 parked 披露必须出现在 paste 导出里（不能只存盘不导出）。
func TestExportPasteIncludesDisclosure(t *testing.T) {
	dir := t.TempDir()
	orig := sessionsRootFn
	sessionsRootFn = func() string { return dir }
	defer func() { sessionsRootFn = orig }()

	sid := "test-export-2"
	sessionDir := filepath.Join(dir, sid)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "board.md"), []byte("## 问题\n如何评估？\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeMeta(sessionDir, map[string]any{
		"id": sid, "question": "如何评估？", "mode": "roundtable",
		"minorityMd": "## 保留意见（少数派）\n\n- model-2（DISAGREE）：成本被低估\n",
		"parkedMd":   "## 保留分歧（未获提出方确认，已转 parked，共 1 条）\n\n- I2（提出方 model-3，第 2 轮）：成本 < 0.1 元\n",
		"absentMd":   "## 缺席说明（未参与本轮，视同未表态，已计入分母）\n\n- model-2：HTTP 500\n",
	})

	mux := newMux(8238)
	req := httptest.NewRequest(http.MethodPost, "/api/export",
		strings.NewReader(`{"sessionID":"`+sid+`","format":"paste"}`))
	req.Host = "127.0.0.1:8238"
	w := httptest.NewRecorder()
	req.Header.Set("Origin", "http://127.0.0.1:8238")
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("paste export status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"保留意见（少数派）", "成本被低估", "已转 parked，共 1 条", "I2", "缺席说明", "HTTP 500"} {
		if !strings.Contains(resp.Text, want) {
			t.Fatalf("paste 导出缺少披露内容 %q: %q", want, resp.Text)
		}
	}
	// 落盘文件与返回一致
	if onDisk, err := os.ReadFile(filepath.Join(sessionDir, "export-paste.md")); err != nil || !strings.Contains(string(onDisk), "成本被低估") {
		t.Fatalf("export-paste.md 未写披露内容: %v", err)
	}
}

// 回归（模型面板「保存」流程）：GET /api/config 曾泄漏 keysMu 读锁
// （RLock 未配对 RUnlock），导致随后的 POST /api/keys 写锁永久阻塞，
// 浏览器里点「保存」后 Key 永远写不进去。GET 之后再 POST 必须都能完成。
func TestConfigGetThenKeysPostNoDeadlock(t *testing.T) {
	setKeysPathForTest(t.TempDir())
	mux := newMux(8237)

	getReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8237/api/config", nil)
	getW := httptest.NewRecorder()
	mux.ServeHTTP(getW, getReq)
	if getW.Code == 0 {
		t.Fatal("GET /api/config 未命中处理器")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		postReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/keys",
			strings.NewReader(`{"keyRef":"model-1","key":"sk-regression"}`))
		postReq.Header.Set("Origin", "http://127.0.0.1:8237")
		postW := httptest.NewRecorder()
		mux.ServeHTTP(postW, postReq)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("POST /api/keys 在 GET /api/config 之后永久阻塞（keysMu 读锁泄漏）")
	}
}

// 反向测试（Codex 审核 P0-2）：写端点无 Origin 或跨源 Origin 一律 403；
// 纯读端点（GET /api/config）不受 Origin 闸门影响。
func TestRequireSameOriginMissingOrCrossOrigin(t *testing.T) {
	setKeysPathForTest(t.TempDir())
	mux := newMux(8237)

	// 无 Origin 的 POST：导航类攻击（<form> 提交）不带 Origin，必须拒绝
	post := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/keys",
		strings.NewReader(`{"keyRef":"model-1","key":"x"}`))
	postW := httptest.NewRecorder()
	mux.ServeHTTP(postW, post)
	if postW.Code != http.StatusForbidden {
		t.Fatalf("无 Origin 的 POST status = %d, want 403", postW.Code)
	}

	// 跨源 Origin：来自其他页面的请求必须拒绝
	cross := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/keys",
		strings.NewReader(`{"keyRef":"model-1","key":"x"}`))
	cross.Header.Set("Origin", "http://evil.example")
	crossW := httptest.NewRecorder()
	mux.ServeHTTP(crossW, cross)
	if crossW.Code != http.StatusForbidden {
		t.Fatalf("跨源 Origin 的 POST status = %d, want 403", crossW.Code)
	}

	// 同源 Origin 的 POST 仍然放行（正常 UI 路径不受影响）
	ok := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/keys",
		strings.NewReader(`{"keyRef":"model-1","key":"sk-ok"}`))
	ok.Header.Set("Origin", "http://127.0.0.1:8237")
	okW := httptest.NewRecorder()
	mux.ServeHTTP(okW, ok)
	if okW.Code != http.StatusOK {
		t.Fatalf("同源 Origin 的 POST status = %d, want 200", okW.Code)
	}

	// 纯读端点（GET /api/config）不带 Origin 也应正常放行
	get := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8237/api/config", nil)
	getW := httptest.NewRecorder()
	mux.ServeHTTP(getW, get)
	if getW.Code != http.StatusOK {
		t.Fatalf("GET /api/config status = %d, want 200（读端点不受 Origin 闸门影响）", getW.Code)
	}
}

// pi 审核 P1-3：/api/models/list 与 /api/export 同样必须过同源闸门
// （此前只有 allowLocalOnly，跨源页面可借用户浏览器拉取清单/导出会话）。
func TestModelsListAndExportRequireSameOrigin(t *testing.T) {
	setKeysPathForTest(t.TempDir())
	mux := newMux(8237)

	// /api/models/list：无 Origin → 403
	noOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/models/list",
		strings.NewReader(`{"id":"model-1"}`))
	w1 := httptest.NewRecorder()
	mux.ServeHTTP(w1, noOrigin)
	if w1.Code != http.StatusForbidden {
		t.Fatalf("/api/models/list 无 Origin status = %d, want 403", w1.Code)
	}

	// /api/export：无 Origin → 403
	exportNoOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/export",
		strings.NewReader(`{"sessionID":"x","format":"paste"}`))
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, exportNoOrigin)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("/api/export 无 Origin status = %d, want 403", w2.Code)
	}

	// 同源放行（models/list 走完整链路：清单拉取依赖外部服务，这里只验证闸门通过，
	// 非 403 即视为闸门放行；失败原因是外部网络时另行断言）
	okList := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8237/api/models/list",
		strings.NewReader(`{"id":"model-1"}`))
	okList.Header.Set("Origin", "http://127.0.0.1:8237")
	w3 := httptest.NewRecorder()
	mux.ServeHTTP(w3, okList)
	if w3.Code == http.StatusForbidden {
		t.Fatal("/api/models/list 同源 Origin 被误拒")
	}
}
