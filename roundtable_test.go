package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// roundtableMock 模拟上游：按模型名计数分流（Round 0 盲答 → Round 1 辩论 → 结论轮）。
// 结论轮只有 synthesizer 发请求；表态块首轮即解析成功则不应触发补问（第 4 次请求）。
type roundtableMock struct {
	mu      sync.Mutex
	counts  map[string]int32
	total   int32
	sayings map[string][]string // model → 各次发言正文（按请求序）
}

func (rm *roundtableMock) handler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model string `json:"model"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rm.mu.Lock()
	rm.counts[body.Model]++
	rm.total++
	n := rm.counts[body.Model]
	key := strings.TrimSuffix(body.Model, "-x")
	rm.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	flusher, _ := w.(http.Flusher)
	say := func(s string) {
		raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
			"index": 0, "delta": map[string]any{"content": s}, "finish_reason": nil,
		}}})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	rm.mu.Lock()
	rm.sayings[body.Model] = append(rm.sayings[body.Model], "")
	rm.mu.Unlock()

	switch {
	case n == 1: // Round 0 盲答：positions + new_issues（禁 verdict）
		switch key {
		case "model-a":
			say("方案甲：分维度评测，成本可控。\n\n```aiteamwork-verdict\n" +
				"{\"positions\":[\"分维度评测优先\"],\"new_issues\":[{\"claim\":\"成本未评估\",\"severity\":\"high\"}]}\n```\n")
		case "model-b":
			say("方案乙：端到端评测更真实。\n\n```aiteamwork-verdict\n" +
				"{\"positions\":[\"端到端评测优先\"],\"new_issues\":[{\"claim\":\"时间窗口太短\",\"severity\":\"medium\"}]}\n```\n")
		default:
			say("两者结合：分维度打底，端到端校验。\n\n```aiteamwork-verdict\n" +
				"{\"positions\":[\"两者结合\"],\"new_issues\":[]}\n```\n")
		}
	case n == 2: // Round 1：主席 = models[(1-1) mod 3] = model-a（当轮不表态、只裁决）；
		// 另外两位是投票成员：AGREE + steelman 覆盖在场其他模型 + 关闭自己提出的议题。
		switch key {
		case "model-a":
			say("本轮结论：分维度打底、端到端校验，成本封顶。\n\n```aiteamwork-verdict\n" +
				"{\"chair_ruling\":\"采纳\",\"positions\":[\"分维度打底 + 端到端校验\"],\"references\":[\"I1\",\"I2\"]," +
				"\"changes\":[\"关闭 I1：成本按预算封顶\",\"采纳 I2：窗口放宽到两周\"]," +
				"\"objections\":[{\"id\":\"I1\",\"status\":\"resolved\",\"reason\":\"成本已按预算封顶\"}]}\n```\n")
		case "model-b":
			say("同意分维度打底。\n\n```aiteamwork-verdict\n" +
				"{\"verdict\":\"AGREE\",\"position\":\"端到端为主、分维度打底\",\"steelman\":[{\"target\":\"model-a\",\"summary\":\"分维度评测成本可控\"}," +
				"{\"target\":\"model-c\",\"summary\":\"两者结合更稳\"}],\"objections\":[{\"id\":\"I2\",\"status\":\"resolved\",\"reason\":\"时间窗口已放宽到两周\"}],\"new_issues\":[]}\n```\n")
		default:
			say("两个方案都成立。\n\n```aiteamwork-verdict\n" +
				"{\"verdict\":\"AGREE\",\"position\":\"两者结合\",\"steelman\":[{\"target\":\"model-a\",\"summary\":\"分维度评测成本可控\"}," +
				"{\"target\":\"model-b\",\"summary\":\"端到端评测更真实\"}],\"objections\":[],\"new_issues\":[]}\n```\n")
		}
	default: // 结论轮：综合结论（不带表态块）
		say("结论：以分维度评测为主、端到端校验为辅，成本封顶，两周窗口。\n")
	}
	// 收尾帧
	raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
		"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
	}}})
	fmt.Fprintf(w, "data: %s\n\n", raw)
	if flusher != nil {
		flusher.Flush()
	}
}

func roundtableModels(srvURL string) []ModelConfig {
	mk := func(id, persona string) ModelConfig {
		return ModelConfig{
			ID: id, Name: persona, Persona: persona, Provider: "openai",
			BaseURL: srvURL, Model: id + "-x", APIKey: "k",
			Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true},
		}
	}
	return []ModelConfig{mk("model-a", "proposer"), mk("model-b", "reviewer"), mk("model-c", "synthesizer")}
}

// waitStatus 等会话终态。等 s.done 关闭而非轮询 Status：Status 在 finishAs 里先置位，
// 而 relaySlot 在会话 goroutine 的 defer 里才释放——轮询 Status 会在资源释放前返回，
// 下一用例 startSession 会撞「已有一场讨论正在进行」（测试集 flaky 根因）。
func waitStatus(s *Session, want string, timeout time.Duration) bool {
	select {
	case <-s.done:
		s.mu.Lock()
		st := s.Status
		s.mu.Unlock()
		return st == want
	case <-time.After(timeout):
		return false
	}
}

// collectEvents 订阅 globalHub 并收集事件直到出现目标类型或超时。
func collectEvents(h *hub, typ string, timeout time.Duration) []Event {
	ch, unsub := h.subscribe(0)
	defer unsub()
	var got []Event
	deadline := time.After(timeout)
	for {
		select {
		case e := <-ch:
			got = append(got, e)
			if e.Type == typ {
				return got
			}
		case <-deadline:
			return got
		}
	}
}

// M3 集成①：圆桌收敛全流程——Round 0 盲答 → Round 1 全员 AGREE 关闭议题 → 结论轮。
func TestRoundtableConverges(t *testing.T) {
	rm := &roundtableMock{counts: map[string]int32{}, sayings: map[string][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(rm.handler))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.MaxRounds = 1 // Round 0 + Round 1 收敛即结束
	cfg.Settings.TimeoutSec = 30
	models := roundtableModels(srv.URL)

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startSession(cfg, models, "如何评估推理能力？", "roundtable")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 30*time.Second) {
		t.Fatalf("圆桌会话未在 30s 内到达 done，实际 %q", s.Status)
	}

	// 请求数：盲答 3 + 辩论 3 + 结论轮仅 synthesizer 1 = 7；表态首轮解析成功，无补问。
	// synthesizer（model-c）多 1 次结论轮请求，其余各 2 次。
	rm.mu.Lock()
	wantCounts := map[string]int32{"model-a-x": 2, "model-b-x": 2, "model-c-x": 3}
	for _, m := range models {
		if got := rm.counts[m.Model]; got != wantCounts[m.Model] {
			t.Errorf("模型 %s 请求 %d 次，期望 %d（无补问）", m.Model, got, wantCounts[m.Model])
		}
	}
	total := rm.total
	rm.mu.Unlock()
	if total != 7 {
		t.Errorf("总请求 %d，期望 7（3 盲答 + 3 辩论 + 1 结论）", total)
	}

	// 黑板：7 条锚点发言（3 盲答 + 3 辩论 + 1 结论）
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	speeches := parseBoard(string(data))
	if len(speeches) != 7 {
		t.Fatalf("黑板发言 %d 条，期望 7", len(speeches))
	}
	if !strings.Contains(string(data), "结论：以分维度评测为主") {
		t.Fatalf("黑板缺结论轮发言")
	}

	// meta：mode=roundtable、converged=true
	m := readMeta(s.Dir)
	if m["mode"] != "roundtable" {
		t.Fatalf("meta.mode = %v，期望 roundtable", m["mode"])
	}
	if conv, _ := m["converged"].(bool); !conv {
		t.Fatalf("meta.converged 应为 true: %v", m["converged"])
	}
	// §3.2 主席轮换写死：Round 1 主席恒 model-a（models[(1-1) mod 3]），裁决与立场进 meta
	cbr, _ := m["chairByRound"].([]any)
	if len(cbr) != 1 {
		t.Fatalf("meta.chairByRound 应记录 1 轮，got %v", m["chairByRound"])
	}
	first, _ := cbr[0].(map[string]any)
	if first["chair"] != "model-a" || first["ruling"] != chairRulingAdopt || first["ok"] != true {
		t.Fatalf("Round 1 主席应为 model-a 且裁决=采纳，got %v", cbr[0])
	}
	if ruling, _ := m["chairRuling"].(string); ruling != chairRulingAdopt {
		t.Fatalf("meta.chairRuling 应为采纳，got %v", m["chairRuling"])
	}
	if posMap, _ := m["positions"].(map[string]any); len(posMap) == 0 {
		t.Fatalf("meta.positions 必须落盘（§3.2 第 ④ 块唯一数据源），got %v", m["positions"])
	}
	// Label 两行：投票成员行（非主席 2/2）+ 主席裁决行
	if label, _ := m["label"].(string); !strings.HasPrefix(label, "非主席全票 2/2") || !strings.Contains(label, "chair: 采纳") {
		t.Fatalf("meta.label 应为两行（投票成员行 + 主席裁决行），got %q", label)
	}

	// ledger.json：存在、open=0、I1 addressed / I2 resolved
	lb, err := os.ReadFile(filepath.Join(s.Dir, "ledger.json"))
	if err != nil {
		t.Fatalf("ledger.json 未落盘: %v", err)
	}
	var ledger Ledger
	if err := json.Unmarshal(lb, &ledger); err != nil {
		t.Fatalf("ledger.json 解析失败: %v", err)
	}
	if n := ledger.openCount(); n != 0 {
		t.Fatalf("收敛后 open 应为 0，实际 %d", n)
	}
	statusOf := func(id string) string {
		for _, is := range ledger.Issues {
			if is.ID == id {
				return is.Status
			}
		}
		return ""
	}
	if statusOf("I1") != issueResolved || statusOf("I2") != issueResolved {
		t.Fatalf("议题关闭错误: I1=%s I2=%s（台账 %+v）", statusOf("I1"), statusOf("I2"), ledger.Issues)
	}

	// 事件：blind round_start、2 条 AGREE verdict（主席不投票）、convergence converged=true
	evs := collectEvents(globalHub, "convergence", 10*time.Second)
	var (
		blind, parallel, converge bool
		agreeCount                int
	)
	for _, e := range evs {
		d, _ := e.Data.(map[string]any)
		switch e.Type {
		case "round_start":
			if b, _ := d["blind"].(bool); b {
				blind = true
			}
			if p, _ := d["parallel"].(bool); p {
				parallel = true
			}
		case "verdict":
			if v, _ := d["verdict"].(string); v == "AGREE" {
				agreeCount++
			}
		case "convergence":
			if cv, _ := d["converged"].(bool); cv {
				converge = true
			}
		}
	}
	if !blind {
		t.Fatal("未收到 blind=true 的 round_start 事件（Round 0 盲答标识丢失）")
	}
	if !parallel {
		t.Fatal("未收到 parallel=true 的 round_start 事件")
	}
	if agreeCount != 2 {
		t.Errorf("AGREE verdict 事件 %d 条，期望 2（主席当轮不表态）", agreeCount)
	}
	if !converge {
		t.Fatal("未收到 converged=true 的 convergence 事件")
	}
}

// M3 集成②：未收敛路径——DISAGREE 坚持 open → open 未清零 → 强制总结 + 禁止伪装收敛。
func TestRoundtableNoConvergence(t *testing.T) {
	rm := &roundtableMock{counts: map[string]int32{}, sayings: map[string][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		rm.mu.Lock()
		rm.counts[body.Model]++
		n := rm.counts[body.Model]
		rm.mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		say := func(s string) {
			raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
				"index": 0, "delta": map[string]any{"content": s}, "finish_reason": nil,
			}}})
			fmt.Fprintf(w, "data: %s\n\n", raw)
			if flusher != nil {
				flusher.Flush()
			}
		}
		switch {
		case n == 1: // Round 0 盲答：a 提出 I1
			if body.Model == "model-a-x" {
				say("方案甲。\n\n```aiteamwork-verdict\n" +
					"{\"positions\":[\"方案甲\"],\"new_issues\":[{\"claim\":\"成本未评估\",\"severity\":\"high\"}]}\n```\n")
			} else {
				say("方案乙。\n\n```aiteamwork-verdict\n" +
					"{\"positions\":[\"方案乙\"],\"new_issues\":[]}\n```\n")
			}
		case n == 2: // Round 1：主席 = model-a（只裁决，坚持 I1 open 不关单）；b/c DISAGREE
			switch body.Model {
			case "model-a-x":
				say("成本问题未解。\n\n```aiteamwork-verdict\n" +
					"{\"chair_ruling\":\"未采纳\",\"positions\":[\"分歧未解，暂不采纳\"],\"references\":[\"I1\"]," +
					"\"changes\":[\"I1 仍未决：预算封顶不合理\"],\"objections\":[{\"id\":\"I1\",\"status\":\"open\",\"reason\":\"预算封顶不合理\"}]}\n```\n")
			case "model-b-x":
				say("方案乙更省。\n\n```aiteamwork-verdict\n" +
					"{\"verdict\":\"DISAGREE\",\"position\":\"方案乙更省\",\"steelman\":[{\"target\":\"model-a-x\",\"summary\":\"方案甲\"}," +
					"{\"target\":\"model-c-x\",\"summary\":\"无法判断\"}],\"objections\":[{\"id\":\"I1\",\"status\":\"open\",\"reason\":\"旁证：方案乙成本更低\"}],\"new_issues\":[]}\n```\n")
			default:
				say("无法判断。\n\n```aiteamwork-verdict\n" +
					"{\"verdict\":\"DISAGREE\",\"position\":\"无法判断成本\",\"steelman\":[{\"target\":\"model-a-x\",\"summary\":\"方案甲\"}," +
					"{\"target\":\"model-b-x\",\"summary\":\"方案乙\"}],\"objections\":[{\"id\":\"I1\",\"status\":\"open\",\"reason\":\"成本数据不足\"}],\"new_issues\":[]}\n```\n")
			}
		default: // 结论轮：如实总结未收敛
			say("结论：未能完全达成一致。方案甲与方案乙在成本上仍有分歧（I1 未解决）。\n")
		}
		raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
			"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
		}}})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.MaxRounds = 1
	cfg.Settings.TimeoutSec = 30
	models := roundtableModels(srv.URL)

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startSession(cfg, models, "如何评估推理能力？", "roundtable")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 30*time.Second) {
		t.Fatalf("未收敛会话未在 30s 内到达 done，实际 %q", s.Status)
	}

	m := readMeta(s.Dir)
	if conv, _ := m["converged"].(bool); conv {
		t.Fatal("DISAGREE 坚持 open 时不应收敛")
	}

	evs := collectEvents(globalHub, "convergence", 10*time.Second)
	var (
		converged bool
		openN     int
		issues    []string
	)
	for _, e := range evs {
		if e.Type != "convergence" {
			continue
		}
		d, _ := e.Data.(map[string]any)
		converged, _ = d["converged"].(bool)
		// hub 事件直传 Go 原生值（int / []Issue），不是 JSON 反序列化后的 float64 / []any
		switch v := d["open"].(type) {
		case int:
			openN = v
		case float64:
			openN = int(v)
		}
		switch arr := d["issues"].(type) {
		case []Issue:
			for _, it := range arr {
				issues = append(issues, it.ID)
			}
		case []any:
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					issues = append(issues, fmt.Sprintf("%v", m["id"]))
				}
			}
		}
	}
	if converged {
		t.Fatal("convergence 事件 converged 应为 false")
	}
	if openN != 1 {
		t.Fatalf("convergence 事件 open = %v，期望 1", openN)
	}
	if len(issues) == 0 {
		t.Fatal("未收敛的 convergence 事件应披露剩余议题（issues 非空）")
	}

	// 结论轮如实总结：黑板含披露文本
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "未能完全达成一致") {
		t.Fatalf("结论轮未如实标注未收敛: %q", string(data))
	}
	if len(parseBoard(string(data))) != 7 {
		t.Fatalf("黑板发言数错误: %d", len(parseBoard(string(data))))
	}
}
