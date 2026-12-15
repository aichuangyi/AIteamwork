package main

import (
	"strings"
	"testing"
)

// 关闭权归属：open 项只能由 raisedBy 关闭（§4.1 防死锁）。
func TestOnlyRaisedByCanCloseIssue(t *testing.T) {
	l := newLedger()
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "成本被低估"}},
	}, "model-2", 1)
	if l.openCount() != 1 {
		t.Fatalf("应新增 1 条 open 议题，got %d", l.openCount())
	}

	// 其他模型 model-1 声称已解决：只记旁证，status 不变
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueResolved, Reason: "回应：加了退避"}},
	}, "model-1", 2)
	if l.openCount() != 1 {
		t.Fatal("其他模型无权关闭别人的议题，status 必须保持 open")
	}
	is := l.Issues[findIssue(l, "I1")]
	if len(is.Evidence) != 1 {
		t.Fatalf("应记 1 条旁证，got %v", is.Evidence)
	}

	// raisedBy model-2 自己确认解决：才允许关闭
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueResolved, Reason: "确实解决了"}},
	}, "model-2", 3)
	if l.openCount() != 0 {
		t.Fatal("raisedBy 确认后才能关闭")
	}
}

// parked 反滥用：坚持 open 不算失联，不 park；连续 2 轮完全不提及才 parked。
func TestParkedAntiAbuse(t *testing.T) {
	l := newLedger()
	// Round 1：model-2 提出 I1
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "成本被低估"}},
	}, "model-2", 1)

	// Round 2：model-2 每轮仍标 open（"我坚持"）→ 不 park
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "还没解决"}},
	}, "model-2", 2)
	l = parkStaleIssues(l, 2)
	if l.openCount() != 1 {
		t.Fatal("坚持 open 的提出方不应被消音（parked）")
	}

	// Round 3：model-2 完全不提 I1 → 连续 1 轮未提及，还不 park
	l = parkStaleIssues(l, 3)
	if l.openCount() != 1 {
		t.Fatal("只沉默 1 轮不应 park")
	}

	// Round 4：仍不提及 → 连续 2 轮未提及 → parked
	l = parkStaleIssues(l, 4)
	if l.openCount() != 0 {
		t.Fatal("连续 2 个 debateRound 未提及应转 parked")
	}
	if len(l.parkedIssues()) != 1 || l.parkedIssues()[0].ID != "I1" {
		t.Fatalf("parked 议题应可披露，got %+v", l.parkedIssues())
	}
}

// 同一 claim 文本归一化合并，避免三份编号。
func TestSameClaimMerges(t *testing.T) {
	l := newLedger()
	l = applyVerdictToLedger(l, &Verdict{
		NewIssues: []NewIssue{{Claim: "  并行调用 会导致 限流 ", Severity: "medium"}},
	}, "model-2", 1)
	l = applyVerdictToLedger(l, &Verdict{
		NewIssues: []NewIssue{{Claim: "并行调用 会导致 限流", Severity: "high"}},
	}, "model-3", 2)
	if len(l.Issues) != 1 {
		t.Fatalf("同一 claim 应合并为 1 条，got %d", len(l.Issues))
	}
}

// 收敛判定（N=3，主席不投票档）：主席 model-1 不出立场，model-2/3 全 AGREE → 2/2 收敛。
// Label 必须两行：投票成员行 + 主席裁决行（把主席算成"保留意见"是硬错误，§3.3）。
func TestConvergenceUnanimous(t *testing.T) {
	l := newLedger() // open=0
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt, Positions: []string{"本轮结论"}},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3"}, verdicts, nil, "model-1")
	if !res.Converged {
		t.Fatalf("非主席全票应收敛，got %+v", res)
	}
	if res.AGREE != 2 || res.Voting != 2 || res.Total != 3 {
		t.Fatalf("AGREE/Voting/Total 口径错误：%+v", res)
	}
	wantLabel := "非主席全票 2/2（在场 3，主席不投票）\nchair: 采纳"
	if res.Label != wantLabel {
		t.Fatalf("Label = %q，期望 %q（投票成员行 + 主席裁决行）", res.Label, wantLabel)
	}
	if len(res.Minority) != 0 {
		t.Fatalf("非主席全票不应有少数派，got %+v", res.Minority)
	}
}

// 主席裁决「未采纳」不阻塞收敛，但必须留在 Label 第二行（裁决披露）。
func TestConvergenceChairRejectStillConverges(t *testing.T) {
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingReject},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(newLedger(), []string{"model-1", "model-2", "model-3"}, verdicts, nil, "model-1")
	if !res.Converged || res.ChairRuling != chairRulingReject {
		t.Fatalf("主席未采纳也应收敛且披露裁决，got %+v", res)
	}
	if !strings.Contains(res.Label, "chair: 未采纳") {
		t.Fatalf("Label 第二行应披露未采纳，got %q", res.Label)
	}
}

// 非主席 DISAGREE → 不收敛（旧防线保留）。
func TestConvergenceNotWhenDisagree(t *testing.T) {
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "DISAGREE", Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "反例"}}},
	}
	res := checkConvergence(newLedger(), []string{"model-1", "model-2", "model-3"}, verdicts, nil, "model-1")
	if res.Converged {
		t.Fatal("非主席 DISAGREE 时不应收敛")
	}
	if res.AGREE != 1 || res.Voting != 2 {
		t.Fatalf("AGREE 应为 1/2，got %+v", res)
	}
}

// 主席失效（解析/校验失败/缺席）→ 该轮不判收敛，标 ChairInvalid（§4/§5 新防线）。
func TestConvergenceChairInvalid(t *testing.T) {
	present3 := []string{"model-1", "model-2", "model-3"}
	// 情形一：主席解析/校验失败
	res := checkConvergence(newLedger(), present3, map[string]*Verdict{},
		map[string]bool{"model-1": true}, "model-1")
	if res.Converged || !res.ChairInvalid {
		t.Fatalf("主席失效必须不收敛且标 ChairInvalid，got %+v", res)
	}
	// 情形二：主席本轮缺席（verdicts 里根本没有它）——没有裁决的「全体共识」就是橡皮图章
	res = checkConvergence(newLedger(), present3,
		map[string]*Verdict{"model-2": {Verdict: "AGREE"}, "model-3": {Verdict: "AGREE"}}, nil, "model-1")
	if res.Converged || !res.ChairInvalid {
		t.Fatalf("主席缺席必须不收敛且标 ChairInvalid，got %+v", res)
	}
	if res.AGREE != 2 {
		t.Fatalf("主席失效时仍应统计投票成员 AGREE（供披露），got %+v", res)
	}
}

// N≤2 全员档：主席也投票、不轮换，need = len(present)（不存在被禁言的一方）。
func TestConvergenceN2ChairVotes(t *testing.T) {
	present2 := []string{"model-1", "model-2"}
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
	}
	res := checkConvergence(newLedger(), present2, verdicts, nil, "model-1")
	if !res.Converged || res.AGREE != 2 || res.Voting != 2 {
		t.Fatalf("N=2 全员档应 2/2 收敛（主席也投票），got %+v", res)
	}
	if res.ChairRuling != "" {
		t.Fatalf("N≤2 不设主席裁决行，got %q", res.ChairRuling)
	}
	verdicts["model-2"] = &Verdict{Verdict: "DISAGREE",
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "反对"}}}
	res = checkConvergence(newLedger(), present2, verdicts, nil, "model-1")
	if res.Converged {
		t.Fatalf("N=2 一人 DISAGREE 不应收敛，got %+v", res)
	}
}

// open 未清零 → 不收敛（即使投票成员全 AGREE）。
func TestConvergenceNotWhenOpenRemains(t *testing.T) {
	l := newLedger()
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "未解决"}},
	}, "model-2", 1)
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3"}, verdicts, nil, "model-1")
	if res.Converged {
		t.Fatal("open 未清零时即使投票成员全 AGREE 也不收敛")
	}
}

// 主席不投票档的阈值写死（§3.3）：N=5 → 3/4、N=6 → 3/5。
// N≥5 非单调（N=6 的 60% 比 N=5 的 75% 更宽松）是**已知并接受**的，断言把它钉住，
// 防后人"顺手修正"改坏。
func TestConvergenceStrictMajorityN5N6(t *testing.T) {
	n5 := []string{"model-1", "model-2", "model-3", "model-4", "model-5"}
	mk := func(agree ...string) map[string]*Verdict {
		v := map[string]*Verdict{"model-1": {ChairRuling: chairRulingAdopt}}
		for _, id := range agree {
			v[id] = &Verdict{Verdict: "AGREE"}
		}
		return v
	}
	// N=5：2/4 AGREE → 不收敛（need = strictMajority(4) = 3）
	res := checkConvergence(newLedger(), n5, mk("model-2", "model-3"), nil, "model-1")
	if res.Converged {
		t.Fatalf("N=5 只有 2 票 AGREE 不应收敛，got %+v", res)
	}
	// N=5：3/4 AGREE → 收敛（3/4）
	res = checkConvergence(newLedger(), n5, mk("model-2", "model-3", "model-4"), nil, "model-1")
	if !res.Converged || res.AGREE != 3 || res.Voting != 4 || res.Total != 5 {
		t.Fatalf("N=5 三票应收敛 3/4，got %+v", res)
	}
	if !strings.HasPrefix(res.Label, "多数共识 3/4") {
		t.Fatalf("N=5 Label 应为多数共识 3/4，got %q", res.Label)
	}

	// N=6：投票成员 5，3 票即收敛（3/5 = 60%，比 N=5 的 75% 更宽松——已知非单调）
	n6 := append(append([]string{}, n5...), "model-6")
	res = checkConvergence(newLedger(), n6, mk("model-2", "model-3", "model-4"), nil, "model-1")
	if !res.Converged || res.AGREE != 3 || res.Voting != 5 {
		t.Fatalf("N=6 三票应收敛 3/5，got %+v", res)
	}
	// N=6：2/5 AGREE → 不收敛
	res = checkConvergence(newLedger(), n6, mk("model-2", "model-3"), nil, "model-1")
	if res.Converged {
		t.Fatalf("N=6 只有 2 票 AGREE 不应收敛，got %+v", res)
	}
	// Total 恒 len(present)：不因主席轮换/缺席而减一
	if res.Total != 6 || res.Voting != 5 {
		t.Fatalf("Total 应恒为 6、投票成员 5，got %+v", res)
	}
}

// 表态校验失败的 AGREE 降级为 DISAGREE：计入分母但不计 AGREE（弃权即通过是缺陷）。
func TestInvalidAGREEDowngraded(t *testing.T) {
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	invalid := map[string]bool{"model-3": true}
	res := checkConvergence(newLedger(), []string{"model-1", "model-2", "model-3"}, verdicts, invalid, "model-1")
	if res.Converged {
		t.Fatalf("校验失败的 AGREE 降级后 1/2 不满足 need=2，不应收敛，got %+v", res)
	}
	if res.Total != 3 || res.AGREE != 1 {
		t.Fatalf("分母应为在场数 3、AGREE 1，got %+v", res)
	}
}

// 严格多数阈值单调性（§3.3 修正）：N=2→2、3→2、4→3、5→3、6→4。
func TestStrictMajorityMonotonic(t *testing.T) {
	want := map[int]int{2: 2, 3: 2, 4: 3, 5: 3, 6: 4}
	for n, w := range want {
		if got := strictMajority(n); got != w {
			t.Fatalf("strictMajority(%d) = %d, want %d", n, got, w)
		}
	}
}

// 分母口径 + 主席不投票档的三个场景（§8 对照表 v1.3.2/v1.3.3）：
// 核心防线不变——解析/校验失败、缺席一律计入分母（len(present)）但不计 AGREE。
func TestConvergenceDenominatorIncludesFailed(t *testing.T) {
	present3 := []string{"model-1", "model-2", "model-3"}

	// 场景一：N=3，主席 model-1 有效，非主席 model-2 解析失败 → 有效 AGREE 仅 model-3 = 1/2，
	// 不收敛，且**不会**出现「全体共识」字样（旧口径这里会打出 2/3 的假象）。
	l := newLedger()
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt},
		"model-3": {Verdict: "AGREE"},
	}
	invalid := map[string]bool{"model-2": true} // model-2 没给出围栏块
	res := checkConvergence(l, present3, verdicts, invalid, "model-1")
	if res.Converged {
		t.Fatalf("一家解析失败时 1/2 不满足 need=2，不应收敛，got %+v", res)
	}
	if res.Total != 3 || res.Voting != 2 || res.AGREE != 1 {
		t.Fatalf("分母应为在场数 3、投票成员 2、AGREE 1，got %+v", res)
	}
	if strings.Contains(res.Label, "全体共识") {
		t.Fatalf("解析失败时绝不能出现「全体共识」字样，got %q", res.Label)
	}
	// 场景一之主席失效变体：失败者恰为主席 → 该轮不判收敛（chair_invalid），
	// 即便两位投票成员全 AGREE 也不行（没有裁决的共识是橡皮图章）。
	res = checkConvergence(l, present3,
		map[string]*Verdict{"model-2": {Verdict: "AGREE"}, "model-3": {Verdict: "AGREE"}},
		map[string]bool{"model-1": true}, "model-1")
	if res.Converged || !res.ChairInvalid {
		t.Fatalf("主席解析失败必须不收敛且标 ChairInvalid，got %+v", res)
	}

	// 场景二：三家全失败 → 有效 AGREE 0，need=strictMajority(2)=2，0<2 不收敛
	res = checkConvergence(l, present3, map[string]*Verdict{},
		map[string]bool{"model-1": true, "model-2": true, "model-3": true}, "model-1")
	if res.Converged {
		t.Fatal("三家全失败必须不收敛（弃权即通过是缺陷）")
	}
	if res.Total != 3 || res.AGREE != 0 {
		t.Fatalf("分母应为在场数 3、AGREE 0，got %+v", res)
	}

	// 场景三：N=4，失败者 model-4 非主席 → 投票成员 3、agree 2、need=strictMajority(3)=2 → 2/3 收敛
	present4 := []string{"model-1", "model-2", "model-3", "model-4"}
	res = checkConvergence(l, present4,
		map[string]*Verdict{
			"model-1": {ChairRuling: chairRulingAdopt},
			"model-2": {Verdict: "AGREE"},
			"model-3": {Verdict: "AGREE"},
		},
		map[string]bool{"model-4": true}, "model-1")
	if !res.Converged || res.AGREE != 2 || res.Voting != 3 {
		t.Fatalf("N=4 一家失败应为 2/3 收敛，got %+v", res)
	}
	if !strings.HasPrefix(res.Label, "多数共识 2/3") {
		t.Fatalf("N=4 一家失败 Label 应为多数共识 2/3，got %q", res.Label)
	}
	// 失败成员照常披露（排除主席后仍披露 model-4）
	if len(res.Minority) != 1 || res.Minority[0].Speaker != "model-4" {
		t.Fatalf("失败成员必须照常披露，got %+v", res.Minority)
	}

	// 解析失败返回 v=nil（只进 invalid、不进 verdicts）与「v 非空但校验失败」表现一致
	res = checkConvergence(newLedger(), present3,
		map[string]*Verdict{"model-2": {Verdict: "AGREE"}},
		map[string]bool{"model-1": true, "model-3": true}, "model-1")
	if res.Converged || res.Total != 3 || res.AGREE != 1 {
		t.Fatalf("解析失败（v=nil）也必须计入分母：want Total=3 AGREE=1 不收敛，got %+v", res)
	}

	// 空分母守卫：N=0 绝不判收敛（否则打出「全体共识（0/0）」）
	res = checkConvergence(newLedger(), nil, map[string]*Verdict{}, nil, "model-1")
	if res.Converged || res.Total != 0 {
		t.Fatalf("在场模型为 0 时必须判不收敛，got %+v", res)
	}
}

// §6 多数共识必须逐个披露少数派明细（不接受"仅标注 label"）；
// 主席显式排除——主席裁决走 Label 第二行，不进少数派清单（§3.3 必修 bug）。
func TestMinorityDisclosure(t *testing.T) {
	l := newLedger()
	present := []string{"model-1", "model-2", "model-3", "model-4", "model-5"}
	verdicts := map[string]*Verdict{
		// 主席故意给 DISAGREE（裁决=未采纳）：它**不应**出现在少数派清单里
		"model-1": {ChairRuling: chairRulingReject},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
		"model-4": {Verdict: "AGREE"},
	}
	invalid := map[string]bool{"model-5": true} // 校验失败：计入分母、不计 AGREE
	res := checkConvergence(l, present, verdicts, invalid, "model-1")
	if !res.Converged || res.AGREE != 3 || res.Voting != 4 || res.Total != 5 {
		t.Fatalf("应多数共识 3/4（在场 5），got %+v", res)
	}
	if len(res.Minority) != 1 {
		t.Fatalf("多数共识必须披露 1 位非主席少数派，got %+v", res.Minority)
	}
	if m := res.Minority[0]; m.Speaker != "model-5" || m.Verdict != "解析失败" || m.Reason == "" {
		t.Fatalf("解析失败也必须披露且给出原因，got %+v", m)
	}
	for _, m := range res.Minority {
		if m.Speaker == "model-1" {
			t.Fatalf("主席不得出现在少数派清单（裁决走 Label 第二行），got %+v", res.Minority)
		}
	}
	if !strings.Contains(res.Label, "chair: 未采纳") {
		t.Fatalf("主席未采纳必须在 Label 第二行披露，got %q", res.Label)
	}
	// 非主席 DISAGREE 仍进少数派（旧防线保留），且带自己给出的首条异议
	res = checkConvergence(newLedger(), present, map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
		"model-4": {Verdict: "DISAGREE", Objections: []Objection{{ID: "I9", Status: issueOpen, Reason: "成本被低估"}}},
		"model-5": {Verdict: "AGREE"},
	}, nil, "model-1")
	if !res.Converged || len(res.Minority) != 1 {
		t.Fatalf("应 3/4 收敛并披露 1 位保留意见，got %+v", res)
	}
	if m := res.Minority[0]; m.Speaker != "model-4" || m.Verdict != "DISAGREE" || m.Reason != "成本被低估" {
		t.Fatalf("DISAGREE 少数派应带自己给出的首条异议，got %+v", m)
	}
}

// 非主席全票不产生少数派明细（披露板块允许省略）。
func TestMinorityEmptyOnUnanimous(t *testing.T) {
	present := []string{"model-1", "model-2", "model-3"}
	verdicts := map[string]*Verdict{
		"model-1": {ChairRuling: chairRulingAdopt},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(newLedger(), present, verdicts, nil, "model-1")
	if !res.Converged || !strings.HasPrefix(res.Label, "非主席全票 2/2") {
		t.Fatalf("应非主席全票 2/2 收敛，got %+v", res)
	}
	if len(res.Minority) != 0 {
		t.Fatalf("非主席全票不应有少数派明细，got %+v", res.Minority)
	}
}
