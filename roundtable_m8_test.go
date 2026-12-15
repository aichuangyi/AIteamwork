package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// roundtable_m8_test.go：M8（v0.10.0 讨论双轨）新增口径的断言集。
// 覆盖 §5 验收：position 校验、定额四块喂料（与轮数无关）、主席轮换写死、
// 主席失效不收敛（chair_invalid）、drift 集合运算检测。

// 定额四块喂料：Q + 机械生成的上轮结论行 + 未决台账（旁证截断/parked 点名最反对者）
// + 各模型上轮一句话立场；且**长度与轮数无关**（不再喂历史全文）。
func TestBuildRoundtableDigestBlocks(t *testing.T) {
	l := newLedger()
	l = applyVerdictToLedger(l, &Verdict{
		NewIssues: []NewIssue{{Claim: "成本未评估", Severity: "high"}},
	}, "model-2", 1)
	// 旁证超长：必须被截断到 ≤80 字（喂料上限）
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: strings.Repeat("证", 200)}},
	}, "model-3", 2)
	// 再塞一条 parked 议题，验证「点名最反对者」而不是点名 owner
	l.Issues = append(l.Issues, Issue{
		ID: "I2", Claim: "延迟未量化", RaisedBy: "model-2", Round: 1,
		Status: issueParked, Opposer: "model-3",
	})
	prev := &ConvergenceResult{Converged: true, AGREE: 1, Voting: 2, Total: 3,
		Label: "多数共识 1/2（在场 3，主席不投票）\nchair: 采纳"}
	f := roundtableFeed{
		question:  "如何评估推理能力？",
		strategy:  "digest",
		prev:      prev,
		positions: map[string]string{"model-2": "端到端优先", "model-3": "两者结合"},
	}
	got := buildRoundtableDigest(f, l, 2)

	for _, want := range []string{
		"# 讨论问题", "如何评估推理能力？",
		"## 上轮状态", "上轮：多数共识 1/2（在场 3，主席不投票）；chair: 采纳",
		"## 未决议题（台账）", "- I1（model-2 提出，第 1 轮）：成本未评估",
		"  - 旁证：",
		"## 已搁置的议题", "请 model-3 明确表态（最反对者）",
		"## 各模型上轮立场", "- model-2：端到端优先", "- model-3：两者结合",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("喂料缺块 %q\n---\n%s", want, got)
		}
	}
	// 旁证截断：200 字的旁证必须被截断（1 个「证」= 1 rune）→ 不能出现 100 个连续「证」
	if strings.Contains(got, strings.Repeat("证", 100)) {
		t.Fatal("旁证必须截断到 80 字以内（喂料上限）")
	}
	// parked 点名口径：不得点名 owner（model-2），必须点名最反对者（model-3）
	if strings.Contains(got, "请 model-2 明确表态") {
		t.Fatal("parked 必须点名最反对者，不能点名 owner")
	}
	// 定额断言：喂料与轮数无关（同一状态喂第 2 轮与第 9 轮完全一致）
	if again := buildRoundtableDigest(f, l, 9); again != got {
		t.Fatal("定额喂料必须与轮数无关（旧全历史喂料会随轮数膨胀）")
	}
	// 首轮（无上轮结论）口径
	first := buildRoundtableDigest(roundtableFeed{question: "Q", positions: map[string]string{}}, newLedger(), 1)
	if !strings.Contains(first, "上轮：第 0 轮盲答（无表态）；未决：无") {
		t.Fatalf("首轮喂料的上轮结论行口径错误：%q", first)
	}
	// full 档保留（可选回退），不删旧逻辑
	if normalizeContextStrategy("full") != contextStrategyFull || normalizeContextStrategy("") != "digest" {
		t.Fatal("喂料档位归一错误：默认 digest，显式 full 才走旧全历史")
	}
}

// position 字段：缺失只记 note 不判失败；超长截断到 100 字并标截断。
func TestPositionFieldChecks(t *testing.T) {
	present := []string{"model-1", "model-2"}
	// 缺失：AGREE 仍有效（position 是喂料优化，不是收敛判据）
	ok, notes := validateVerdictShape(&Verdict{
		Verdict:  "AGREE",
		Steelman: []Steelman{{Target: "model-2", Summary: "x"}},
	}, "model-1", 1, present)
	if !ok {
		t.Fatal("缺 position 不得判失败（只记 note）")
	}
	if joined := strings.Join(notes, " | "); !strings.Contains(joined, "缺少 position 字段") {
		t.Fatalf("缺 position 必须留 note，got %v", notes)
	}
	// 超长：截断到 100 字并标截断
	v := &Verdict{Verdict: "DISAGREE", Position: strings.Repeat("长", 150),
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "x"}}}
	ok, notes = validateVerdictShape(v, "model-1", 1, present)
	if !ok {
		t.Fatal("position 超长不得判失败，只截断")
	}
	if n := len([]rune(v.Position)); n != positionMaxRunes {
		t.Fatalf("position 应截断到 %d 字，got %d", positionMaxRunes, n)
	}
	if joined := strings.Join(notes, " | "); !strings.Contains(joined, "position 超长已截断") {
		t.Fatalf("超长必须留截断 note，got %v", notes)
	}
	// Round 0 不校验 position（盲答只出 positions）
	if _, notes := validateVerdictShape(&Verdict{Positions: []string{"p"}}, "model-1", 0, present); len(notes) != 0 {
		t.Fatalf("Round 0 不应有 position 相关 note，got %v", notes)
	}
}

// drift 检测：上轮 open 的议题，本轮结论既未引用也未进变化清单 → drift。
func TestDetectDrift(t *testing.T) {
	prevOpen := []string{"I1", "I2", "I3"}
	chair := &Verdict{
		References: []string{"I1"},
		Changes:    []string{"关闭 I2：补了退避"},
	}
	got := detectDrift(prevOpen, chair)
	if len(got) != 1 || got[0] != "I3" {
		t.Fatalf("drift 应为 [I3]（I1 引用、I2 进变化清单），got %v", got)
	}
	// 全引用 → 无 drift
	got = detectDrift(prevOpen, &Verdict{References: []string{"I1", "I2", "I3"}})
	if len(got) != 0 {
		t.Fatalf("全部引用时不应有 drift，got %v", got)
	}
	// 主席失效（无结论）→ 不判 drift
	if got = detectDrift(prevOpen, nil); len(got) != 0 {
		t.Fatalf("主席失效时不应判 drift，got %v", got)
	}
	// 上轮无 open → 无 drift
	if got = detectDrift(nil, &Verdict{}); len(got) != 0 {
		t.Fatalf("上轮无未决议题时不应有 drift，got %v", got)
	}
}

// 主席轮换写死 models[(round-1) mod N]；N≤2 不轮换；缺席顺延下一位在场模型。
func TestChairRotationPinned(t *testing.T) {
	models := []ModelConfig{{ID: "model-1"}, {ID: "model-2"}, {ID: "model-3"}}
	want := map[int]string{1: "model-1", 2: "model-2", 3: "model-3", 4: "model-1", 5: "model-2"}
	for round, id := range want {
		if got := chairForRound(models, round, nil); got != id {
			t.Fatalf("第 %d 轮主席应为 %s（写死 models[(round-1) mod N]），got %s", round, id, got)
		}
	}
	// 缺席顺延：第 1 轮主席 model-1 缺席 → model-2
	if got := chairForRound(models, 1, map[string]string{"model-1": "timeout"}); got != "model-2" {
		t.Fatalf("主席缺席应顺延下一位在场模型，got %s", got)
	}
	// N≤2：不轮换（全员档，主席也投票）
	two := []ModelConfig{{ID: "model-1"}, {ID: "model-2"}}
	for _, round := range []int{1, 2, 3, 4} {
		if got := chairForRound(two, round, nil); got != "model-1" {
			t.Fatalf("N=2 不轮换，主席应恒为 model-1，round=%d got %s", round, got)
		}
	}
	parts, voting := roundParticipants(two, "model-1")
	if len(parts) != 2 || len(voting) != 2 {
		t.Fatalf("N=2 全员档：参与者与投票成员都应含主席，got parts=%d voting=%d", len(parts), len(voting))
	}
	parts, voting = roundParticipants(models, "model-1")
	if len(parts) != 2 || len(voting) != 2 {
		t.Fatalf("N=3 主席不投票档：参与者应为另两位，got parts=%d voting=%d", len(parts), len(voting))
	}
	for _, id := range voting {
		if id == "model-1" {
			t.Fatal("主席不投票档里主席不得出现在投票成员中")
		}
	}
}

// m8TableMock 按 (模型, 第几次请求) 返回固定文本的假上游；同时记录每次请求的原始 body
// （用于断言喂料不含历史正文）。
type m8TableMock struct {
	mu     sync.Mutex
	count  map[string]int
	table  map[string][]string
	bodies []string
}

func (m *m8TableMock) handler(w http.ResponseWriter, r *http.Request) {
	raw := make([]byte, 0, 4096)
	buf := make([]byte, 4096)
	for {
		n, err := r.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if err != nil {
			break
		}
	}
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(raw, &body)
	m.mu.Lock()
	m.count[body.Model]++
	n := m.count[body.Model]
	m.bodies = append(m.bodies, string(raw))
	replies := m.table[body.Model]
	text := ""
	if len(replies) > 0 {
		idx := n - 1
		if idx >= len(replies) {
			idx = len(replies) - 1
		}
		text = replies[idx]
	}
	m.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	flusher, _ := w.(http.Flusher)
	if text != "" {
		rawDelta, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
			"index": 0, "delta": map[string]any{"content": text}, "finish_reason": nil,
		}}})
		fmt.Fprintf(w, "data: %s\n\n", rawDelta)
		if flusher != nil {
			flusher.Flush()
		}
	}
	rawEnd, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
		"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
	}}})
	fmt.Fprintf(w, "data: %s\n\n", rawEnd)
	if flusher != nil {
		flusher.Flush()
	}
}

// 主席失效（chair_ruling 取值非法）→ 该轮不判收敛（即便 open=0 且投票成员全 AGREE），
// 引擎记 chair_invalid 后继续下一轮；第 2 轮主席按轮换换成 model-2 并收敛。
func TestRoundtableChairInvalidContinues(t *testing.T) {
	const marker = "【Round0长正文标记】"
	chairInvalid := "本轮结论草案。\n\n```aiteamwork-verdict\n" +
		"{\"chair_ruling\":\"也许\",\"positions\":[\"草案\"]," +
		"\"objections\":[{\"id\":\"I1\",\"status\":\"resolved\",\"reason\":\"成本可按预算封顶\"}]}\n```\n"
	chairOK := "最终结论。\n\n```aiteamwork-verdict\n" +
		"{\"chair_ruling\":\"采纳\",\"positions\":[\"分维度打底 + 端到端校验\"],\"references\":[\"I1\"]," +
		"\"changes\":[\"I1 已关闭：成本封顶\"]}\n```\n"
	agreeAB := "同意。\n\n```aiteamwork-verdict\n" +
		"{\"verdict\":\"AGREE\",\"position\":\"同意当前方向\",\"steelman\":[{\"target\":\"model-b\",\"summary\":\"甲\"}," +
		"{\"target\":\"model-c\",\"summary\":\"乙\"}],\"objections\":[],\"new_issues\":[]}\n```\n"
	agreeAC := "同意。\n\n```aiteamwork-verdict\n" +
		"{\"verdict\":\"AGREE\",\"position\":\"同意当前方向\",\"steelman\":[{\"target\":\"model-a\",\"summary\":\"甲\"}," +
		"{\"target\":\"model-c\",\"summary\":\"乙\"}],\"objections\":[],\"new_issues\":[]}\n```\n"
	agreeBC := "同意。\n\n```aiteamwork-verdict\n" +
		"{\"verdict\":\"AGREE\",\"position\":\"同意当前方向\",\"steelman\":[{\"target\":\"model-a\",\"summary\":\"甲\"}," +
		"{\"target\":\"model-b\",\"summary\":\"乙\"}],\"objections\":[],\"new_issues\":[]}\n```\n"

	mock := &m8TableMock{
		count: map[string]int{},
		table: map[string][]string{
			"model-a-x": {
				marker + "\n方案甲：分维度评测。\n\n```aiteamwork-verdict\n" +
					"{\"positions\":[\"分维度评测\"],\"new_issues\":[{\"claim\":\"成本未评估\",\"severity\":\"high\"}]}\n```\n",
				chairInvalid, // Round 1 主席（model-a）
				agreeAB,      // Round 2 投票成员
			},
			"model-b-x": {
				marker + "\n方案乙：端到端评测。\n\n```aiteamwork-verdict\n" +
					"{\"positions\":[\"端到端评测\"],\"new_issues\":[]}\n```\n",
				agreeAC, // Round 1 投票成员（b → a、c）
				chairOK, // Round 2 主席（model-b）
			},
			"model-c-x": {
				marker + "\n两者结合。\n\n```aiteamwork-verdict\n" +
					"{\"positions\":[\"两者结合\"],\"new_issues\":[]}\n```\n",
				agreeBC, // Round 1 投票成员（c → a、b）
				agreeBC, // Round 2 投票成员（c → a、b）
				"结论：分维度打底、端到端校验，成本封顶。\n", // 结论轮
			},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(mock.handler))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.MaxRounds = 2
	cfg.Settings.TimeoutSec = 30
	models := roundtableModels(srv.URL)

	globalHub.resetLog()
	s, err := startSession(cfg, models, "如何评估推理能力？", "roundtable")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 40*time.Second) {
		t.Fatalf("圆桌会话未在 40s 内到达 done，实际 %q", s.Status)
	}

	meta := readMeta(s.Dir)
	if conv, _ := meta["converged"].(bool); !conv {
		t.Fatalf("第 2 轮主席有效时应收敛，meta=%v", meta)
	}
	// chairByRound：第 1 轮主席 model-a 失效（ok=false, ruling 空），第 2 轮 model-b 采纳
	cbr, _ := meta["chairByRound"].([]any)
	if len(cbr) != 2 {
		t.Fatalf("chairByRound 应记录 2 轮，got %v", meta["chairByRound"])
	}
	r1, _ := cbr[0].(map[string]any)
	if r1["chair"] != "model-a" || r1["ok"] != false {
		t.Fatalf("第 1 轮主席应为 model-a 且 ok=false（chair_invalid），got %v", cbr[0])
	}
	r2, _ := cbr[1].(map[string]any)
	if r2["chair"] != "model-b" || r2["ok"] != true || r2["ruling"] != chairRulingAdopt {
		t.Fatalf("第 2 轮主席应为 model-b 且裁决=采纳（轮换公式 models[(round-1) mod N]），got %v", cbr[1])
	}
	if label, _ := meta["label"].(string); !strings.Contains(label, "chair: 采纳") {
		t.Fatalf("收敛 Label 应带主席裁决行，got %q", label)
	}

	// chair_invalid 事件必须发出（UI 需要让用户看见"这一轮没有裁决"）
	evs := collectEvents(globalHub, "convergence", 10*time.Second)
	nInvalid := 0
	for _, e := range evs {
		if e.Type == "chair_invalid" {
			nInvalid++
		}
	}
	if nInvalid != 1 {
		t.Fatalf("chair_invalid 事件应恰好 1 次，got %d", nInvalid)
	}

	// 双轨定额喂料（定额断言）：任何一次请求都不得回喂历史正文——
	// 旧全历史档会把上一轮正文整段塞进上下文，Round 0 的正文标记就会反复出现。
	// 同时，除 3 次盲答外的请求都必须带「上轮状态」块（双轨喂料的第 ② 块）。
	mock.mu.Lock()
	withMarker, withPrevBlock := 0, 0
	for _, b := range mock.bodies {
		if strings.Contains(b, marker) {
			withMarker++
		}
		if strings.Contains(b, "## 上轮状态") {
			withPrevBlock++
		}
	}
	totalReq := len(mock.bodies)
	mock.mu.Unlock()
	if withMarker != 0 {
		t.Fatalf("定额喂料不得回喂历史正文（Round 0 正文标记出现在 %d/%d 次请求里）", withMarker, totalReq)
	}
	// 两种请求不带该块：3 次盲答（Round 0 互不可见）与最后 1 次结论轮
	// （speakSynthesis 要综合全部历史，仍走全历史上下文，这是交付物不是喂料）。
	if withPrevBlock != totalReq-4 {
		t.Fatalf("除 3 次盲答 + 1 次结论轮外都应带「上轮状态」块，got %d/%d", withPrevBlock, totalReq)
	}

	// 黑板：3 盲答 + (2 投票 + 1 主席) + (2 投票 + 1 主席) + 1 结论 = 10 条
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(parseBoard(string(data))); n != 10 {
		t.Fatalf("黑板发言 %d 条，期望 10（3+3+3+1）", n)
	}
}
