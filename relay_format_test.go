package main

// M7 验收（§11）：快速模式四段式 A→B→C→A。
// 1) 3 模型跑完 API 调用计数 = 4；board.md 4 个锚点块，段4 为 round=2 speaker=model-1
// 2) 注入缺小节 → format_note + 正文不丢 + 处置校验报未处置
// 3) 注入 6 条 changes → 截断 5 条标 truncated
// 4) 注入 [bogus] 标签 → 判格式未达标（记 note，正文不丢）
// 5) 导出含「谁改了什么」+ 未处置披露

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// relayTestModels 3 个模型（主席 = model-1 = 段1 开题者）。
func relayTestModels(srvURL string) []ModelConfig {
	mk := func(id string) ModelConfig {
		return ModelConfig{
			ID: id, Name: id, Persona: id, Provider: "openai",
			BaseURL: srvURL, Model: id + "-x", APIKey: "k",
			Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true},
		}
	}
	return []ModelConfig{mk("model-1"), mk("model-2"), mk("model-3")}
}

func waitDone(t *testing.T, s *Session) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(20 * time.Second):
		t.Fatal("会话未在 20s 内收尾（done 未关闭）")
	}
}

// metaNotes 把 meta.relayFormatNotes 摊平成 note 字符串列表（断言用）。
func metaNotes(t *testing.T, dir, key string) []string {
	t.Helper()
	m := readMeta(dir)
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, v := range raw {
		mm, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if notes, ok := mm["notes"].([]any); ok {
			for _, n := range notes {
				out = append(out, fmt.Sprint(n))
			}
		}
	}
	return out
}

// TestRelayFourSegmentsAndCallCount §11 验收①③：调用计数 = 4、4 个锚点块、
// 段4 主席收口 round=2 speaker=model-1；6 条 changes 截断为 5 条（B/C 前缀赋号）。
func TestRelayFourSegmentsAndCallCount(t *testing.T) {
	var reqs int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&reqs, 1)
		switch n {
		case 1: // 段1：model-1 开题（自由正文，不产 changes）
			okSSE(w, "我的立场：方案可行。\n依据：成本可控。\n最不确定：工期。")
		case 2: // 段2：model-2 三小节 3 条变更
			okSSE(w, "## 我保留\n- [keep] 总体方向：风险可控\n\n"+
				"## 我修正\n- [modify] 预算上限：理由——现金流约束\n\n"+
				"## 我新增\n- [add] 里程碑检查点：理由：便于中期纠偏\n")
		case 3: // 段3：model-3 三小节 6 条变更（触发截断）
			okSSE(w, "## 我保留\n- [keep] 保留甲\n- [keep] 保留乙\n\n"+
				"## 我修正\n- [modify] 修正甲：理由\n- [modify] 修正乙：理由\n\n"+
				"## 我新增\n- [add] 新增甲：理由\n- [add] 新增乙：理由\n")
		default: // 段4：model-1 主席收口，逐条处置 B1..B3 + C1..C5
			okSSE(w, "## 最终答案\n方案可行，加预算约束与检查点。\n\n"+
				"## 我改了什么看法\n采纳了 model-2 的预算上限。\n\n"+
				"## 少数派保留意见\n无\n\n"+
				"## 前提与风险\n依赖供应商按期交付。\n\n"+
				"## 逐条处置\n- B1 采纳：方向成立\n- B2 采纳：预算约束属实\n"+
				"- B3 defer：检查点时机待验证\n"+
				"- C1 采纳：保留甲有效\n- C2 采纳：保留乙有效\n"+
				"- C3 采纳：修正甲成立\n- C4 采纳：修正乙成立\n- C5 采纳：新增甲成立\n")
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20
	globalHub.resetLog()
	s, err := startRelay(cfg, relayTestModels(srv.URL), "四段式验收问题")
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, s)

	// 验收①：3 模型四段，API 调用恰好 4 次（旧稿 6 次）
	if got := atomic.LoadInt32(&reqs); got != 4 {
		t.Fatalf("API 调用计数应为 4，实际 %d", got)
	}

	// 验收②：board.md 4 个锚点块，段4 为 round=2 speaker=model-1
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	board := string(data)
	if c := strings.Count(board, "<!-- at:round="); c != 4 {
		t.Fatalf("board.md 应有 4 个锚点块，实际 %d 个", c)
	}
	if !strings.Contains(board, "at:round=2 speaker=model-1") {
		t.Fatalf("段4 主席收口锚点缺失（应为 round=2 speaker=model-1）：\n%s", board)
	}
	for _, sp := range []string{"at:round=1 speaker=model-1", "at:round=1 speaker=model-2", "at:round=1 speaker=model-3"} {
		if !strings.Contains(board, sp) {
			t.Fatalf("缺少锚点 %s", sp)
		}
	}

	// 验收③：6 条 changes 截断为 5 条（B1..B3 + C1..C5），赋号按模型位置
	m := readMeta(s.Dir)
	changes, ok := m["relayChanges"].([]any)
	if !ok || len(changes) != 8 {
		t.Fatalf("relayChanges 应有 8 条（3 + 截断后的 5），实际 %v", m["relayChanges"])
	}
	ids := []string{}
	for _, v := range changes {
		mm, _ := v.(map[string]any)
		ids = append(ids, fmt.Sprint(mm["id"]))
	}
	want := []string{"B1", "B2", "B3", "C1", "C2", "C3", "C4", "C5"}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("relayChanges[%d] 编号应为 %s，实际 %v（全部：%v）", i, want[i], ids, ids)
		}
	}
	notes := metaNotes(t, s.Dir, "relayFormatNotes")
	found := false
	for _, n := range notes {
		if strings.Contains(n, "超过上限 5，已截断") {
			found = true
		}
	}
	if !found {
		t.Fatalf("截断应记 format_note，实际 notes: %v", notes)
	}

	// 未处置为空（主席全覆盖）+ chairByRound 记录主席
	if undisposed, _ := m["relayUndisposed"].([]any); len(undisposed) != 0 {
		t.Fatalf("主席应全覆盖处置，relayUndisposed 应为空，实际 %v", undisposed)
	}
	cbr, ok := m["chairByRound"].([]any)
	if !ok || len(cbr) != 1 {
		t.Fatalf("chairByRound 应记录 1 条，实际 %v", m["chairByRound"])
	}
	c0, _ := cbr[0].(map[string]any)
	if fmt.Sprint(c0["chair"]) != "model-1" || c0["ok"] != true {
		t.Fatalf("主席应为 model-1（段1 模型）且发言成功，实际 %v", c0)
	}
}

// TestRelayMissingSectionAndUndisposed §11 验收②：注入缺「我修正」小节 →
// format_note 记「格式未达标」、正文不丢、处置校验报未处置（B2 无人处置）。
func TestRelayMissingSectionAndUndisposed(t *testing.T) {
	var reqs int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&reqs, 1)
		switch n {
		case 1:
			okSSE(w, "开题正文。")
		case 2: // 缺「## 我修正」小节：只保留 + 新增两条
			okSSE(w, "## 我保留\n- [keep] 目标甲：理由\n\n"+
				"## 我新增\n- [add] 目标乙：理由\n")
		case 3:
			okSSE(w, "## 我保留\n- [keep] 保留丙\n\n## 我修正\n- [modify] 修正丙：理由\n\n## 我新增\n- [add] 新增丙：理由\n")
		default: // 主席只处置 B1，漏 B2 → 报未处置
			okSSE(w, "## 最终答案\n结论。\n\n## 我改了什么看法\n无。\n\n"+
				"## 少数派保留意见\n无\n\n## 前提与风险\n无。\n\n"+
				"## 逐条处置\n- B1 采纳：成立\n- C1 采纳：成立\n- C2 采纳：成立\n- C3 采纳：成立\n")
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20
	globalHub.resetLog()
	s, err := startRelay(cfg, relayTestModels(srv.URL), "缺小节验收问题")
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, s)

	notes := metaNotes(t, s.Dir, "relayFormatNotes")
	hasMissing, hasUndisposed := false, false
	for _, n := range notes {
		if strings.Contains(n, "缺少小节：我修正") {
			hasMissing = true
		}
		if strings.Contains(n, "未处置：B2") {
			hasUndisposed = true
		}
	}
	if !hasMissing {
		t.Fatalf("缺小节应记 format_note「缺少小节：我修正」，实际 notes: %v", notes)
	}
	if !hasUndisposed {
		t.Fatalf("主席漏处置 B2 应记「未处置：B2」，实际 notes: %v", notes)
	}

	// 正文不丢：model-2 的目标甲/目标乙仍在黑板
	data, _ := os.ReadFile(s.BoardPath)
	if !strings.Contains(string(data), "目标甲") || !strings.Contains(string(data), "目标乙") {
		t.Fatalf("格式未达标时正文应保留在黑板，实际 board:\n%s", data)
	}

	// meta.relayUndisposed 落盘 B2（导出披露的数据源）
	m := readMeta(s.Dir)
	und, _ := m["relayUndisposed"].([]any)
	if len(und) != 1 || fmt.Sprint(und[0]) != "B2" {
		t.Fatalf("relayUndisposed 应为 [B2]，实际 %v", und)
	}

	// 导出披露格式瑕疵（搭子 P3）：第三方拿到导出件也能看到「未按机读格式作答」
	if rx := relayExportFromMeta(readMeta(s.Dir)); rx != nil {
		export := buildPasteExport("缺小节验收问题", nil, map[string]string{"model-2": "乙"}, rx)
		if !strings.Contains(export, "## 格式瑕疵") || !strings.Contains(export, "缺少小节：我修正") {
			t.Fatalf("导出应披露格式瑕疵段，实际：\n%s", export)
		}
	}
}

// TestRelayBogusTagFormatNote §11 验收④：注入 [bogus] 标签 →
// 判格式未达标（记 note），变更不静默消失，正文保留。
func TestRelayBogusTagFormatNote(t *testing.T) {
	var reqs int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&reqs, 1)
		switch n {
		case 1:
			okSSE(w, "开题正文。")
		case 2: // 三小节都在，但变更行全打 [bogus] 标签
			okSSE(w, "## 我保留\n- [bogus] 目标甲：理由\n\n"+
				"## 我修正\n- [bogus] 目标乙：理由\n\n"+
				"## 我新增\n- [bogus] 目标丙：理由\n")
		case 3:
			okSSE(w, "## 我保留\n- [keep] 保留丁\n\n## 我修正\n- [modify] 修正丁：理由\n\n## 我新增\n- [add] 新增丁：理由\n")
		default:
			okSSE(w, "## 最终答案\n结论。\n\n## 我改了什么看法\n无。\n\n"+
				"## 少数派保留意见\n无\n\n## 前提与风险\n无。\n\n"+
				"## 逐条处置\n- C1 采纳：成立\n- C2 采纳：成立\n- C3 采纳：成立\n")
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20
	globalHub.resetLog()
	s, err := startRelay(cfg, relayTestModels(srv.URL), "非法标签验收问题")
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, s)

	notes := metaNotes(t, s.Dir, "relayFormatNotes")
	hasBad := false
	for _, n := range notes {
		if strings.Contains(n, "标签非法") {
			hasBad = true
		}
	}
	if !hasBad {
		t.Fatalf("[bogus] 标签应记 format_note（判格式未达标），实际 notes: %v", notes)
	}

	// model-2 的变更一条都没进清单（静默丢 vs 记 note 的区别）
	m := readMeta(s.Dir)
	changes, _ := m["relayChanges"].([]any)
	for _, v := range changes {
		mm, _ := v.(map[string]any)
		if fmt.Sprint(mm["by"]) == "model-2" {
			t.Fatalf("非法标签的变更不应进入清单，实际 %v", mm)
		}
	}

	// 正文不丢
	data, _ := os.ReadFile(s.BoardPath)
	if !strings.Contains(string(data), "目标甲") {
		t.Fatalf("非法标签时正文应保留在黑板")
	}
}

// TestRelayPasteExportChanges §11 验收⑤：导出含「谁改了什么」+ 未处置披露。
func TestRelayPasteExportChanges(t *testing.T) {
	dir := t.TempDir()
	writeMeta(dir, map[string]any{
		"id":       "s-export",
		"question": "导出验收问题",
		"mode":     "relay",
		"relayChanges": []map[string]any{
			{"id": "B1", "tag": "modify", "target": "预算上限", "reason": "现金流约束",
				"by": "model-2", "section": "我修正"},
			{"id": "C1", "tag": "add", "target": "里程碑检查点", "reason": "中期纠偏",
				"by": "model-3", "section": "我新增"},
		},
		"relayDisposals": []map[string]any{
			{"id": "B1", "action": "采纳", "reason": "预算约束属实"},
		},
		"relayUndisposed": []string{"C1"},
	})

	rx := relayExportFromMeta(readMeta(dir))
	if rx == nil {
		t.Fatal("relayExportFromMeta 应为快速会话返回非空导出数据")
	}
	names := map[string]string{"model-1": "甲", "model-2": "乙", "model-3": "丙"}
	export := buildPasteExport("导出验收问题", nil, names, rx)

	for _, want := range []string{
		"谁改了什么",
		"- B1 [modify] 预算上限（乙） → 采纳：预算约束属实",
		"未处置（主席未覆盖，共 1 条）",
		"- C1 [add] 里程碑检查点（丙） → 未处置",
	} {
		if !strings.Contains(export, want) {
			t.Fatalf("导出应包含 %q，实际：\n%s", want, export)
		}
	}
}

// TestParseRelaySectionsTruncationOrder §4.3 处理顺序：截断在赋号之前。
// 6 条变更 → 保留 5 条 + Truncated；赋号后 ID 恰为 B1..B5（无幽灵编号）。
func TestParseRelaySectionsTruncationOrder(t *testing.T) {
	body := "## 我保留\n" +
		strings.Repeat("- [keep] 目标%d\n", 6)
	sec := parseRelaySections(body)
	if !sec.Truncated {
		t.Fatal("6 条变更应标 Truncated")
	}
	if len(sec.Changes) != relayMaxChanges {
		t.Fatalf("应截断到 %d 条，实际 %d", relayMaxChanges, len(sec.Changes))
	}
	items := numberChanges("model-2", "B", sec.Changes)
	for i, it := range items {
		if it.ID != fmt.Sprintf("B%d", i+1) {
			t.Fatalf("赋号错误：期望 B%d，实际 %s", i+1, it.ID)
		}
		if it.By != "model-2" {
			t.Fatalf("赋号应带提出者，实际 by=%s", it.By)
		}
	}
	// 截断后再校验：无缺失（被截掉的第 6 条不产生编号）
	missing, _ := validateDisposals(items, []ChairDisposal{{ID: "B1"}, {ID: "B2"}, {ID: "B3"}, {ID: "B4"}, {ID: "B5"}})
	if len(missing) != 0 {
		t.Fatalf("截断后全覆盖应无缺失，实际 %v", missing)
	}
}

// TestValidateDisposalsUnknownID 主席多写编号只记 note，不算失败。
func TestValidateDisposalsUnknownID(t *testing.T) {
	assigned := numberChanges("model-2", "B", []ChangeItem{{Tag: "keep", Target: "甲"}})
	missing, unknown := validateDisposals(assigned, []ChairDisposal{
		{ID: "B1", Action: "采纳"},
		{ID: "Z9", Action: "采纳"}, // 主席多写的
	})
	if len(missing) != 0 || len(unknown) != 1 || unknown[0] != "Z9" {
		t.Fatalf("期望 missing=[] unknown=[Z9]，实际 missing=%v unknown=%v", missing, unknown)
	}
}

// TestRelayLetterPrefix 段序 → 前缀：段2=B、段3=C（段1/段4 不产 changes）。
func TestRelayLetterPrefix(t *testing.T) {
	if relayLetter(1) != "A" || relayLetter(2) != "B" || relayLetter(3) != "C" {
		t.Fatalf("relayLetter 段序映射错误：%s %s %s", relayLetter(1), relayLetter(2), relayLetter(3))
	}
}

// TestParseChairDisposalsThreeActions 处置动作三态：采纳 / 不采纳 / defer。
func TestParseChairDisposalsThreeActions(t *testing.T) {
	body := "## 逐条处置\n" +
		"- B1 采纳：理由甲\n" +
		"- B2 不采纳：理由乙\n" +
		"- B3 defer\n" +
		"自由文本行（应被忽略）\n"
	rep := parseChairDisposals(body)
	if len(rep.Disposals) != 3 {
		t.Fatalf("应解析出 3 条处置，实际 %d", len(rep.Disposals))
	}
	actions := map[string]string{}
	for _, d := range rep.Disposals {
		actions[d.ID] = d.Action
	}
	if actions["B1"] != "采纳" || actions["B2"] != "不采纳" || actions["B3"] != "defer" {
		t.Fatalf("三态动作解析错误：%v", actions)
	}
}

// TestParseRelaySectionsReasonOptional 理由可省略（分隔符变体都接受）。
func TestParseRelaySectionsReasonOptional(t *testing.T) {
	sec := parseRelaySections("## 我修正\n" +
		"- [modify] 只有目标\n" +
		"- [modify] 目标甲：理由\n" +
		"- [modify] 目标乙——理由\n" +
		"- [modify] 目标丙—理由\n" +
		"- [modify] 目标丁－理由\n")
	if len(sec.Changes) != 5 {
		t.Fatalf("5 条变更都应解析（含无理由的），实际 %d", len(sec.Changes))
	}
	if sec.Changes[0].Reason != "" || sec.Changes[0].Target != "只有目标" {
		t.Fatalf("无理由行解析错误：%+v", sec.Changes[0])
	}
	if sec.Changes[1].Reason != "理由" {
		t.Fatalf("全角冒号分隔解析错误：%+v", sec.Changes[1])
	}
	if sec.Changes[4].Reason != "理由" {
		t.Fatalf("全角连字符分隔解析错误：%+v", sec.Changes[4])
	}
}
