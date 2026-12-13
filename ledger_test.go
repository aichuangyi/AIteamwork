package main

import (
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

// 收敛判定：N=3 全体 AGREE + open=0 → 全体共识。
func TestConvergenceUnanimous(t *testing.T) {
	l := newLedger() // open=0
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3"}, verdicts, nil)
	if !res.Converged || res.Label != "全体共识（3/3）" {
		t.Fatalf("got %+v", res)
	}
}

// 收敛判定：N=3 有人 DISAGREE → 不收敛。
func TestConvergenceNotWhenDisagree(t *testing.T) {
	l := newLedger()
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "DISAGREE", Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "反例"}}},
	}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3"}, verdicts, nil)
	if res.Converged {
		t.Fatal("有 DISAGREE 时不应收敛")
	}
	if l.openCount() != 0 { // 有异议但提出方没提 id → 台账里没有 open
		t.Fatal("前提构造错误")
	}
}

// 收敛判定：open 未清零 → 不收敛（即使全员 AGREE）。
func TestConvergenceNotWhenOpenRemains(t *testing.T) {
	l := newLedger()
	l = applyVerdictToLedger(l, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "未解决"}},
	}, "model-2", 1)
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3"}, verdicts, nil)
	if res.Converged {
		t.Fatal("open 未清零时即使全员 AGREE 也不收敛")
	}
}

// 收敛判定：N=5 严格多数 ⌊5/2⌋+1=3 → 多数共识标签。
func TestConvergenceStrictMajorityN5(t *testing.T) {
	l := newLedger()
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
		"model-4": {Verdict: "DISAGREE", Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "反例"}}},
		"model-5": {Verdict: "DISAGREE", Objections: []Objection{{ID: "I2", Status: issueOpen, Reason: "反例：延迟"}}},
	}
	// 异议先进台账（引擎实际顺序：收齐表态 → 更新台账 → 收敛判定）
	l = applyVerdictToLedger(l, verdicts["model-4"], "model-4", 1)
	l = applyVerdictToLedger(l, verdicts["model-5"], "model-5", 1)
	if l.openCount() != 2 {
		t.Fatalf("前提构造错误：应有 2 条 open，got %d", l.openCount())
	}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3", "model-4", "model-5"}, verdicts, nil)
	if res.Converged {
		t.Fatal("open 未清零（N=5 两位 DISAGREE 各提异议）不应收敛")
	}

	// 同样 N=5：两位提出方各自关闭自己的异议后，3 AGREE → 多数共识
	l2 := newLedger()
	l2 = applyVerdictToLedger(l2, &Verdict{
		Objections: []Objection{{ID: "I1", Status: issueResolved, Reason: "解决：成本"}},
	}, "model-4", 1)
	l2 = applyVerdictToLedger(l2, &Verdict{
		Objections: []Objection{{ID: "I2", Status: issueResolved, Reason: "解决：延迟"}},
	}, "model-5", 1)
	if l2.openCount() != 0 {
		t.Fatalf("前提构造错误：两位提出方关闭后应 open=0，got %d", l2.openCount())
	}
	res2 := checkConvergence(l2, []string{"model-1", "model-2", "model-3", "model-4", "model-5"}, verdicts, nil)
	if !res2.Converged || res2.Label != "多数共识（3/5，2 位保留意见）" {
		t.Fatalf("N=5 严格多数应收敛并打多数共识标签，got %+v", res2)
	}
}

// 表态校验失败的 AGREE 降级为 DISAGREE，不计入收敛。
func TestInvalidAGREEDowngraded(t *testing.T) {
	l := newLedger()
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	invalid := map[string]bool{"model-1": true}
	res := checkConvergence(l, []string{"model-1", "model-2", "model-3"}, verdicts, invalid)
	if res.Converged {
		t.Fatal("校验失败的 AGREE 降级后 2/3 不满足全员，不应收敛")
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

// P1 修复口径：分母 = 在场模型数。解析/校验失败计入分母但不计 AGREE（弃权即通过是缺陷）。
// 三个场景：一家失败不收敛；三家全失败不收敛；四家一家失败门槛仍为 3。
func TestConvergenceDenominatorIncludesFailed(t *testing.T) {
	present3 := []string{"model-1", "model-2", "model-3"}

	// 场景一：3 家中 1 家表态解析失败（invalid）→ 2/3 不满足全员口径，不收敛
	l := newLedger()
	verdicts := map[string]*Verdict{
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	invalid := map[string]bool{"model-1": true} // model-1 没给出围栏块
	res := checkConvergence(l, present3, verdicts, invalid)
	if res.Converged {
		t.Fatal("一家解析失败时 2/3 不满足 N=3 全员口径，不应收敛")
	}
	if res.Total != 3 || res.AGREE != 2 {
		t.Fatalf("分母应为在场数 3、AGREE 2，got Total=%d AGREE=%d", res.Total, res.AGREE)
	}

	// 场景二：三家全解析失败 → 0/3，绝不收敛（此前会打出「全体共识（0/0）」）
	verdictsAll := map[string]*Verdict{}
	invalidAll := map[string]bool{
		"model-1": true, "model-2": true, "model-3": true,
	}
	res = checkConvergence(l, present3, verdictsAll, invalidAll)
	if res.Converged {
		t.Fatal("三家全失败必须不收敛（弃权即通过是缺陷）")
	}
	if res.Total != 3 || res.AGREE != 0 {
		t.Fatalf("分母应为在场数 3、AGREE 0，got Total=%d AGREE=%d", res.Total, res.AGREE)
	}

	// 场景三：N=4 一家失败，门槛仍是 strictMajority(4)=3：3 AGREE → 多数共识（3/4）
	present4 := []string{"model-1", "model-2", "model-3", "model-4"}
	verdicts4 := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	invalid4 := map[string]bool{"model-4": true}
	res = checkConvergence(l, present4, verdicts4, invalid4)
	if !res.Converged || res.Label != "多数共识（3/4，1 位保留意见）" {
		t.Fatalf("N=4 一家失败门槛仍为 3，应多数共识（3/4），got %+v", res)
	}

	// 分母口径落到引擎真实路径：解析失败返回 v=nil（只进 invalid、不进 verdicts），
	// 表现必须与"v 非空但校验失败"一致——都计入分母、都不计 AGREE。
	res = checkConvergence(newLedger(), present3,
		map[string]*Verdict{"model-2": {Verdict: "AGREE"}}, // model-1/model-3 都没解析出围栏
		map[string]bool{"model-1": true, "model-3": true})
	if res.Converged || res.Total != 3 || res.AGREE != 1 {
		t.Fatalf("解析失败（v=nil）也必须计入分母：want Total=3 AGREE=1 不收敛，got %+v", res)
	}

	// 空分母守卫：N=0 绝不判收敛（否则打出「全体共识（0/0）」）
	res = checkConvergence(newLedger(), nil, map[string]*Verdict{}, nil)
	if res.Converged {
		t.Fatal("在场模型为 0 时必须判不收敛")
	}
}

// §6 多数共识必须逐个披露少数派明细（不接受"仅标注 label"）。
func TestMinorityDisclosure(t *testing.T) {
	l := newLedger()
	present := []string{"model-1", "model-2", "model-3", "model-4", "model-5"}
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
		"model-4": {Verdict: "DISAGREE", Objections: []Objection{{ID: "I1", Status: issueOpen, Reason: "成本被低估"}}},
	}
	invalid := map[string]bool{"model-5": true} // 校验失败：计入分母、不计 AGREE
	res := checkConvergence(l, present, verdicts, invalid)
	if !res.Converged || res.AGREE != 3 || res.Total != 5 {
		t.Fatalf("应多数共识 3/5，got %+v", res)
	}
	if len(res.Minority) != 2 {
		t.Fatalf("多数共识必须披露 2 位少数派，got %+v", res.Minority)
	}
	if m := res.Minority[0]; m.Speaker != "model-4" || m.Verdict != "DISAGREE" || m.Reason != "成本被低估" {
		t.Fatalf("DISAGREE 少数派应带自己给出的首条异议，got %+v", m)
	}
	if m := res.Minority[1]; m.Speaker != "model-5" || m.Verdict != "解析失败" || m.Reason == "" {
		t.Fatalf("解析失败也必须披露且给出原因，got %+v", m)
	}
}

// 全体共识不产生少数派明细（披露板块允许省略）。
func TestMinorityEmptyOnUnanimous(t *testing.T) {
	present := []string{"model-1", "model-2", "model-3"}
	verdicts := map[string]*Verdict{
		"model-1": {Verdict: "AGREE"},
		"model-2": {Verdict: "AGREE"},
		"model-3": {Verdict: "AGREE"},
	}
	res := checkConvergence(newLedger(), present, verdicts, nil)
	if !res.Converged || res.Label != "全体共识（3/3）" {
		t.Fatalf("应全体共识，got %+v", res)
	}
	if len(res.Minority) != 0 {
		t.Fatalf("全体共识不应有少数派明细，got %+v", res.Minority)
	}
}
