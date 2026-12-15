package main

import (
	"fmt"
	"strings"
	"time"
)

// ledger.go：争议台账（§4.1）。纯数据结构 + 纯函数更新，engine 负责调度。
// 关键规则：
// - open 项只能由 raisedBy 置为 addressed/resolved（防死锁）；
// - 其他模型只能提交旁证（记 evidence，不改 status）；
// - parked 反滥用：raisedBy 以任意 status 提及即"已回应"，计数清零；
//   只有连续 2 个 debateRound 完全没提及才转 parked（惩罚失联，不惩罚坚持）。

const (
	issueOpen      = "open"
	issueAddressed = "addressed"
	issueResolved  = "resolved"
	issueParked    = "parked"
	issueMerged    = "merged"
)

// Issue 一条争议台账。
type Issue struct {
	ID        string   `json:"id"`
	Claim     string   `json:"claim"`
	RaisedBy  string   `json:"raisedBy"`
	Round     int      `json:"round"`             // 提出的 debateRound
	Status    string   `json:"status"`            // open|addressed|resolved|parked|merged
	Evidence  []string `json:"evidence"`          // 旁证（其他模型认为已被回应，每条 ≤80 字）
	Opposer   string   `json:"opposer,omitempty"` // 最反对者：非 owner 里最后一位对该议题表态者（parked 前点名它，不是 owner）
	LastRound int      `json:"lastRound"`         // raisedBy 最后一次提及的 debateRound
}

// Ledger 台账整体（§4.1 结构）。
type Ledger struct {
	Version   int     `json:"version"`
	UpdatedAt string  `json:"updatedAt"`
	Issues    []Issue `json:"issues"`
}

func newLedger() *Ledger {
	return &Ledger{Version: 1, UpdatedAt: time.Now().Format(time.RFC3339)}
}

// normalizeClaim claim 归一化（合并用：去首尾空白、压连续空白）。
func normalizeClaim(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// findIssue 按 id 查找（返回下标，未找到 -1）。
func findIssue(l *Ledger, id string) int {
	for i, is := range l.Issues {
		if is.ID == id {
			return i
		}
	}
	return -1
}

// findIssueByClaim 按 claim 归一化文本查找（同一 claim 合并，避免三份编号）。
func findIssueByClaim(l *Ledger, claim string) int {
	nc := normalizeClaim(claim)
	for i, is := range l.Issues {
		if normalizeClaim(is.Claim) == nc {
			return i
		}
	}
	return -1
}

// nextIssueID 生成下一个议题 id（I1、I2…），从现有最大编号续号。
func nextIssueID(l *Ledger) string {
	max := 0
	for _, is := range l.Issues {
		if n := atoi(is.ID[1:]); n > max {
			max = n
		}
	}
	return fmt.Sprintf("I%d", max+1)
}

// addIssue 新增议题（同一 claim 合并：已存在则不新增）。
func addIssue(l *Ledger, claim, raisedBy string, round int) *Issue {
	if i := findIssueByClaim(l, claim); i >= 0 {
		return &l.Issues[i]
	}
	is := Issue{
		ID: nextIssueID(l), Claim: claim, RaisedBy: raisedBy,
		Round: round, Status: issueOpen, LastRound: round,
	}
	l.Issues = append(l.Issues, is)
	return &l.Issues[len(l.Issues)-1]
}

// applyVerdictToLedger 把一个模型的表态应用到台账（纯函数：返回新台账）。
// raisedBy 关议题；其他模型只记旁证；new_issues 新增。
func applyVerdictToLedger(l *Ledger, v *Verdict, speaker string, round int) *Ledger {
	out := *l
	out.Issues = append([]Issue(nil), l.Issues...)

	// new_issues → 新增 open 议题
	for _, ni := range v.NewIssues {
		if strings.TrimSpace(ni.Claim) == "" {
			continue
		}
		addIssue(&out, ni.Claim, speaker, round)
	}

	// objections → 状态推进 + 提及计数
	for _, ob := range v.Objections {
		id := strings.TrimSpace(ob.ID)
		if id == "" {
			continue
		}
		i := findIssue(&out, id)
		var is *Issue
		if i < 0 {
			// 未知 id：当作新议题（claim 用 reason），不静默丢弃
			is = addIssue(&out, strings.TrimSpace(ob.Reason), speaker, round)
		} else {
			is = &out.Issues[i]
		}
		// 提及即"已回应"：LastRound 更新（parked 计数据此清零）
		if round > is.LastRound {
			is.LastRound = round
		}
		if speaker == is.RaisedBy {
			// 关闭权归属：只有 raisedBy 能置 addressed/resolved
			switch strings.TrimSpace(ob.Status) {
			case issueAddressed, issueResolved:
				is.Status = strings.TrimSpace(ob.Status)
			case issueOpen:
				// 坚持 open：状态保持 open（惩罚的是"失联"，不是"坚持"）
			}
		} else {
			// 其他模型：只记旁证，不改 status；同时记「最反对者」（parked 前点名它，
			// 而不是点名 owner——owner 往往就是提出者，等于让他自己给自己判死刑）。
			is.Opposer = speaker
			ev := truncateRunes(strings.TrimSpace(ob.Reason), evidenceMaxRunes)
			if ev != "" {
				found := false
				for _, e := range is.Evidence {
					if e == ev {
						found = true
						break
					}
				}
				if !found {
					is.Evidence = append(is.Evidence, ev)
				}
			}
		}
	}
	return &out
}

// parkStaleIssues 连续 2 个 debateRound 未被提出方提及 → parked（防"拖两轮即消音"误伤坚持）。
// debateRound 为当前有效辩论轮（接力下修订轮不计，§2）。
func parkStaleIssues(l *Ledger, debateRound int) *Ledger {
	out := *l
	out.Issues = append([]Issue(nil), l.Issues...)
	for i := range out.Issues {
		is := &out.Issues[i]
		if is.Status != issueOpen {
			continue
		}
		if debateRound-is.LastRound >= 2 {
			is.Status = issueParked
		}
	}
	return &out
}

// openIssues 仍在 open 的议题数（收敛判定用）。
func (l *Ledger) openCount() int {
	n := 0
	for _, is := range l.Issues {
		if is.Status == issueOpen {
			n++
		}
	}
	return n
}

// parkedIssues 已 parked 的议题（结论页"保留分歧"章节必须披露来源，§4.1）。
func (l *Ledger) parkedIssues() []Issue {
	var out []Issue
	for _, is := range l.Issues {
		if is.Status == issueParked {
			out = append(out, is)
		}
	}
	return out
}

// strictMajority N≥4 的严格多数阈值：⌊N/2⌋+1（§3.3，N=2→2、3→2、4→3、5→3、6→4）。
func strictMajority(n int) int {
	return n/2 + 1
}

// MinorityOpinion 未投 AGREE 的模型及其核心异议（§6：多数共识时结论页强制逐个披露）。
type MinorityOpinion struct {
	Speaker string `json:"speaker"`
	Verdict string `json:"verdict"` // DISAGREE | 无效 | 解析失败
	Reason  string `json:"reason"`  // 该模型自己给出的核心异议（取 objections 首条）
}

// ConvergenceResult 收敛判定结果（§3.3）。
type ConvergenceResult struct {
	Converged    bool              // open=0 且投票成员达阈值且主席给出有效裁决
	Label        string            // 两行：投票成员行 + 主席裁决行
	AGREE        int               // 有效 AGREE 数（只数投票成员）
	Voting       int               // 投票成员数（N≥3 = 在场-1；N≤2 = 在场）
	Total        int               // 在场模型数（恒 len(present)，不因主席轮换/缺席而减一）
	Chair        string            // 本轮轮值主席
	ChairRuling  string            // 主席裁决：采纳 | 未采纳（N≤2 全员档为空，主席本身是投票成员）
	ChairInvalid bool              // 主席失效（解析/校验失败）→ 该轮不判收敛
	Minority     []MinorityOpinion // 少数派明细（显式排除主席）
}

// checkConvergence 收敛判定（§3.3 v1.3 主席口径）：open=0 且——
//   - len(present) <= 2：全员档，**主席也投票、不轮换**，need = len(present)；
//   - len(present) >= 3：主席不投票档，need = strictMajority(len(present)-1)
//     （N=4→2/3、N=5→3/4、N=6→3/5；**N≥5 非单调已知并写死**，不作为 bug 修）；
//   - N≥3 时主席失效（解析/校验失败）= 该轮没有裁决 → 不判收敛（chair_invalid）。
//
// present：在场模型（分母口径：解析失败/校验失败/DISAGREE 都计入分母，只是不计 AGREE，
// 杜绝"弃权即通过"）；chair：本轮主席（N≥3 时必填非空）；verdicts：speaker→表态；
// invalid：表态解析/校验失败的 speaker。
func checkConvergence(l *Ledger, present []string, verdicts map[string]*Verdict, invalid map[string]bool, chair string) ConvergenceResult {
	n := len(present)
	res := ConvergenceResult{Total: n, Voting: n, Chair: chair}
	if n == 0 {
		return res // 无在场模型：分母为 0 绝不判收敛（否则会打出「全体共识（0/0）」）
	}
	validAgree := func(speaker string) bool {
		if invalid[speaker] {
			return false
		}
		v, ok := verdicts[speaker]
		return ok && strings.EqualFold(strings.TrimSpace(v.Verdict), "AGREE")
	}
	if n <= 2 {
		// 全员档：主席也投票（不轮换），2 人配置里不存在被禁言的一方。
		for _, s := range present {
			if validAgree(s) {
				res.AGREE++
			}
		}
		if l.openCount() > 0 || res.AGREE < n {
			return res
		}
		res.Converged = true
		res.Label = fmt.Sprintf("全员投票 %d/%d（N≤2，主席也投票）", res.AGREE, n)
		return res
	}
	// 主席不投票档：主席当轮不参与立场表态（否则就是自我裁决）。
	res.Voting = n - 1
	for _, s := range present {
		if s != chair && validAgree(s) {
			res.AGREE++
		}
	}
	if chair == "" || invalid[chair] || verdicts[chair] == nil {
		// 主席失效：该轮不判收敛（主席是收敛的必要条件），
		// 没有裁决的「全体共识」就是橡皮图章；引擎记 chair_invalid 后继续下一轮。
		res.ChairInvalid = true
		return res
	}
	if l.openCount() > 0 {
		return res
	}
	if res.AGREE < strictMajority(res.Voting) {
		return res
	}
	res.Converged = true
	res.ChairRuling = chairRulingOf(verdicts[chair])
	strength := "非主席全票"
	if res.AGREE < res.Voting {
		strength = "多数共识"
		res.Minority = collectMinority(present, verdicts, invalid, chair)
	}
	// Label 必须拆两行：投票成员行 + 主席裁决行（把主席算成"保留意见"是硬错误）。
	res.Label = fmt.Sprintf("%s %d/%d（在场 %d，主席不投票）\nchair: %s",
		strength, res.AGREE, res.Voting, n, res.ChairRuling)
	return res
}

// chairRulingOf 从主席表态块取裁决：优先 chair_ruling，兼容写在 verdict 字段
// （AGREE=采纳 / DISAGREE=未采纳）。
func chairRulingOf(v *Verdict) string {
	if v == nil {
		return ""
	}
	if r := strings.TrimSpace(v.ChairRuling); r != "" {
		return r
	}
	switch strings.ToUpper(strings.TrimSpace(v.Verdict)) {
	case "AGREE":
		return chairRulingAdopt
	case "DISAGREE":
		return chairRulingReject
	}
	return ""
}

// collectMinority 汇总未投 AGREE 的模型：DISAGREE 取其核心异议，
// 解析/校验失败标注原因（视同 DISAGREE，与分母口径一致）。
// chair 非空时显式排除主席（§3.3 必修 bug：主席按设计不表态，
// 不排除就会**每轮**冒出一条"主席解析失败"的假少数派）。
func collectMinority(present []string, verdicts map[string]*Verdict, invalid map[string]bool, chair string) []MinorityOpinion {
	out := make([]MinorityOpinion, 0, len(present))
	for _, speaker := range present {
		if chair != "" && speaker == chair {
			continue // 主席裁决走 Label 第二行，不进少数派清单
		}
		v, has := verdicts[speaker]
		if has && !invalid[speaker] && strings.EqualFold(strings.TrimSpace(v.Verdict), "AGREE") {
			continue // 有效 AGREE 不进少数派
		}
		mo := MinorityOpinion{Speaker: speaker, Reason: firstObjectionReason(v)}
		switch {
		case !has:
			mo.Verdict = "解析失败"
			if mo.Reason == "" {
				mo.Reason = "未给出可解析的表态块（视同 DISAGREE）"
			}
		case invalid[speaker]:
			mo.Verdict = "无效"
			if mo.Reason == "" {
				mo.Reason = "表态校验未通过（视同 DISAGREE）"
			}
		default:
			mo.Verdict = strings.ToUpper(strings.TrimSpace(v.Verdict))
			if mo.Reason == "" {
				mo.Reason = "未给出具体异议"
			}
		}
		out = append(out, mo)
	}
	return out
}

// firstObjectionReason 取 objections 里第一条非空 reason（模型自己的原话，不做改写）。
func firstObjectionReason(v *Verdict) string {
	if v == nil {
		return ""
	}
	for _, ob := range v.Objections {
		if r := strings.TrimSpace(ob.Reason); r != "" {
			return r
		}
	}
	return ""
}
