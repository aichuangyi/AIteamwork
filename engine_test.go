package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// subscribe 断线续传：订阅后应按 seq 补发 since 之后的积压事件。
func TestSubscribeReplaysBacklog(t *testing.T) {
	h := &hub{clients: map[*hubClient]struct{}{}}
	for _, typ := range []string{"round_start", "speaker_start", "delta"} {
		h.publish(typ, map[string]any{"x": typ})
	}

	// 模拟断线重连：since=1，应补发 seq 2、3
	ch, unsub := h.subscribe(1)
	var got []int
	for i := 0; i < 2; i++ {
		e := <-ch
		got = append(got, e.Seq)
	}
	unsub()
	if got[0] != 2 || got[1] != 3 {
		t.Fatalf("补发 seq 错误: %v，期望 [2 3]", got)
	}

	// since=0 全量补发
	ch2, unsub2 := h.subscribe(0)
	var all []int
	for i := 0; i < 3; i++ {
		e := <-ch2
		all = append(all, e.Seq)
	}
	unsub2()
	if all[0] != 1 || all[1] != 2 || all[2] != 3 {
		t.Fatalf("全量补发 seq 错误: %v，期望 [1 2 3]", all)
	}
}

// P1-2：hub 裁剪到 2000 条后，seq 仍唯一递增（裁剪不动独立计数器）。
func TestHubSeqUniqueAfterTrim(t *testing.T) {
	h := &hub{clients: map[*hubClient]struct{}{}}
	const n = 2005
	seen := make(map[int]struct{}, n)
	last := 0
	for i := 0; i < n; i++ {
		e := h.publish("delta", map[string]any{"i": i})
		if e.Seq <= last {
			t.Fatalf("seq 未递增：第 %d 条 seq=%d（上一条 %d）", i, e.Seq, last)
		}
		if _, dup := seen[e.Seq]; dup {
			t.Fatalf("seq 重复：%d", e.Seq)
		}
		seen[e.Seq] = struct{}{}
		last = e.Seq
	}
	if len(h.log) != 2000 {
		t.Fatalf("log 应裁剪到 2000，实际 %d", len(h.log))
	}
	if h.log[0].Seq != 6 || h.log[len(h.log)-1].Seq != 2005 {
		t.Fatalf("裁剪后首尾 seq 错误：%d..%d", h.log[0].Seq, h.log[len(h.log)-1].Seq)
	}
}

// B1：mergeMeta 只覆盖 patch 的字段，question/mode/models/total/startedAt 不被抹掉。
func TestMergeMetaPreservesExistingFields(t *testing.T) {
	dir := t.TempDir()
	writeMeta(dir, map[string]any{
		"id": "s1", "question": "如何评估推理能力", "mode": "relay",
		"models":    []string{"a", "b"},
		"total":     map[string]any{"totalTokens": 10},
		"startedAt": "2026-01-01T00:00:00+08:00",
	})
	mergeMeta(dir, map[string]any{"status": "done", "finishedAt": "2026-01-01T01:00:00+08:00"})

	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("meta.json 不是单一合法 JSON：%v", err)
	}
	if m["question"] != "如何评估推理能力" || m["mode"] != "relay" || m["id"] != "s1" {
		t.Fatalf("B1：mergeMeta 抹掉了已有字段: %v", m)
	}
	if m["startedAt"] != "2026-01-01T00:00:00+08:00" {
		t.Fatalf("startedAt 被抹掉: %v", m["startedAt"])
	}
	if m["status"] != "done" || m["finishedAt"] != "2026-01-01T01:00:00+08:00" {
		t.Fatalf("patch 未生效: %v", m)
	}
	total, _ := m["total"].(map[string]any)
	if total == nil || total["totalTokens"] != float64(10) {
		t.Fatalf("total 被抹掉: %v", m["total"])
	}
}

// B1：accumulateUsage 走 mergeMeta，累加 usage 的同时保留其它字段。
func TestAccumulateUsagePreservesMetaFields(t *testing.T) {
	dir := t.TempDir()
	writeMeta(dir, map[string]any{"id": "s1", "question": "问题X", "mode": "relay", "startedAt": "t0"})

	accumulateUsage(dir, "a", Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15})
	accumulateUsage(dir, "a", Usage{PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3})

	m := readMeta(dir)
	if m["question"] != "问题X" || m["mode"] != "relay" || m["id"] != "s1" || m["startedAt"] != "t0" {
		t.Fatalf("B1：accumulateUsage 抹掉了已有字段: %v", m)
	}
	models, _ := m["models"].(map[string]any)
	ma, _ := models["a"].(map[string]any)
	if ma == nil || ma["totalTokens"] != float64(18) {
		t.Fatalf("模型 a 的 usage 未累加: %v", m["models"])
	}
	total, _ := m["total"].(map[string]any)
	if total == nil || total["totalTokens"] != float64(18) {
		t.Fatalf("total 未累加: %v", m["total"])
	}
}

// B2：startRelay 在目录创建失败时必须释放 relaySlot，否则一次失败永久锁死。
func TestStartRelayReleasesSlotOnSetupFailure(t *testing.T) {
	// 注入失败路径：返回的 dir 父级是一个已存在的文件，MkdirAll 必失败
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := newSessionDirFn
	newSessionDirFn = func() string { return filepath.Join(blocker, "session") }
	defer func() { newSessionDirFn = orig }()

	cfg := defaultConfig()
	s, err := startRelay(cfg, []ModelConfig{{ID: "a"}, {ID: "b"}}, "测试问题")
	if err == nil {
		t.Fatal("期望启动失败，实际成功")
	}
	if s != nil {
		t.Fatal("失败时应返回 nil session")
	}
	// 闸位必须已释放：通道应为空。用非阻塞发送验证——
	// 空通道（已释放）发送成功，随即取回清理；泄漏（通道仍满）发送失败。
	select {
	case relaySlot <- struct{}{}:
		<-relaySlot // 清理：归还验证用令牌
	default:
		t.Fatal("B2：启动失败后 relaySlot 未释放，后续会话将被永久锁死")
	}
}

// B3：resetLog 清空事件积压但不清零 seq（断线续传锚点不退化）。
func TestHubResetLogKeepsSeq(t *testing.T) {
	h := &hub{clients: map[*hubClient]struct{}{}}
	h.publish("delta", map[string]any{"i": 1})
	h.publish("delta", map[string]any{"i": 2})

	h.resetLog()
	if len(h.log) != 0 {
		t.Fatalf("resetLog 后 log 应为空，实际 %d 条", len(h.log))
	}

	e := h.publish("delta", map[string]any{"i": 3})
	if e.Seq != 3 {
		t.Fatalf("resetLog 不应清零 seq，期望 3，实际 %d", e.Seq)
	}
	ch, unsub := h.subscribe(0)
	got := <-ch
	unsub()
	if got.Seq != 3 {
		t.Fatalf("补发应只有新会话事件，实际补发 seq=%d", got.Seq)
	}
}

// M2 验收②：停止后无新请求、会话终态 stopped、已完成的发言保留在黑板。
func TestStopHaltsUpstreamRequests(t *testing.T) {
	var reqs int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&reqs, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		writeChunk := func(delta map[string]any, finish any) {
			chunk := map[string]any{"choices": []map[string]any{{
				"index": 0, "delta": delta, "finish_reason": finish,
			}}}
			raw, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: %s\n\n", raw)
			if flusher != nil {
				flusher.Flush()
			}
		}
		if n == 1 {
			// 第一位模型完整发言（供黑板留档）
			for _, c := range []string{"第一版：", "我认为方案可行。", "论证如下。"} {
				writeChunk(map[string]any{"content": c}, nil)
				time.Sleep(10 * time.Millisecond)
			}
			writeChunk(map[string]any{}, "stop")
			return
		}
		// 后续模型：发一个 delta 后挂住，等客户端断开（模拟长流被打断）
		writeChunk(map[string]any{"content": "后续发言开头……"}, nil)
		<-r.Context().Done()
	}))
	defer srv.Close()

	cfg := defaultConfig()
	// 快速模式 v1.3 起固定四段（段1..段3 + 主席收口），没有"修订轮"门控可关；
	// 本用例在第 2 段发起请求后停止，断言停止语义本身。
	models := []ModelConfig{
		{ID: "a", Name: "提案者", Provider: "openai", BaseURL: srv.URL, Model: "m",
			APIKey: "k", Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true}},
		{ID: "b", Name: "审查者", Provider: "openai", BaseURL: srv.URL, Model: "m",
			APIKey: "k", Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true}},
		{ID: "c", Name: "综合者", Provider: "openai", BaseURL: srv.URL, Model: "m",
			APIKey: "k", Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true}},
	}

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startRelay(cfg, models, "停止验证问题")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()

	// 等第二位模型开始请求（第一位已完成，黑板已留档）
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && atomic.LoadInt32(&reqs) < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&reqs); got < 2 {
		t.Fatalf("第二位模型应已开始请求，实际 %d", got)
	}

	// 停止会话
	s.cancel()

	// 等终态 stopped
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		st := s.Status
		s.mu.Unlock()
		if st == "stopped" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	st := s.Status
	s.mu.Unlock()
	if st != "stopped" {
		t.Fatalf("停止后会话状态应为 stopped，实际 %q", st)
	}

	// 等会话 goroutine 完全收尾（释放闸位 + close done），避免下一用例撞闸位
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatalf("会话 goroutine 未在 10s 内收尾（done 未关闭）")
	}
	// 停止后无新请求：计数短窗内不增长
	before := atomic.LoadInt32(&reqs)
	time.Sleep(300 * time.Millisecond)
	if after := atomic.LoadInt32(&reqs); after != before {
		t.Fatalf("停止后仍有新请求：%d → %d", before, after)
	}

	// 已有发言保留在黑板
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	speeches := parseBoard(string(data))
	if len(speeches) < 1 {
		t.Fatalf("停止后黑板应保留已有发言，实际 %d 条", len(speeches))
	}
	if !strings.Contains(string(data), "我认为方案可行。") {
		t.Fatalf("第一位的完整发言未保留在黑板")
	}
}
