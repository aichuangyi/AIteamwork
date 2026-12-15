package main

import (
	"fmt"
	"regexp"
	"strings"
)

// relay_format.go：快速模式（四段式）的机读格式（§3.1 + §4.3 定稿）。
//
// 纯函数层，不碰收敛判定与台账：三小节解析 → 截断（≤5 条）→ 引擎赋号
// → 主席处置解析 → 编号包含校验。
//
// 快速模式**不用** `aiteamwork-verdict` 围栏、**不补问**：全场只有 4 次调用，
// 补问一次就变 5 次（+25%），把 6→4 的收益吃掉一半。因此格式不达标只记
// `format_note`：正文照留，但不视为"已完成处置"。
//
// 处理顺序（§4.3，顺序颠倒会让测试用例自己打架）：
//   截断 → 赋号 → 主席处置 → 校验 编号 ⊆ 处置编号

const (
	// relayMaxChanges 每个模型 changes 上限；超出截断并标 truncated。
	// 不封顶的话主席要逐条回应十几条，快速模式省下的输出又被吃掉。
	relayMaxChanges = 5
)

// relaySectionRe 三小节标题。机器契约固定为中文三个字面量，**不随输出语言变化**
// ——与 `aiteamwork-verdict` 围栏名同理，否则英文模式下要先翻译再解析，
// 翻译这一步本身就是不可靠的。
var relaySectionRe = regexp.MustCompile(`^#{2,4}\s*(我保留|我修正|我新增)\s*$`)

// relayChangeLineRe 变更行：`- [keep|modify|add|drop] 目标：理由`
// 允许 - * + 三种列表符号；标签必须是四个枚举值之一。
var relayChangeLineRe = regexp.MustCompile(`^\s*[-*+]\s*\[(keep|modify|add|drop)\]\s*(.*)$`)

// relayBadTagRe 像变更行但标签非法（`- [bogus] 目标`）：必须记 note。
// 静默忽略会让模型打错标签的变更凭空消失，主席和导出都无从知晓（§11 验收）。
var relayBadTagRe = regexp.MustCompile(`^\s*[-*+]\s*\[[^\]\r\n]+\]`)

// relayReasonSepRe 理由分隔符（可选，取首次出现）。
// 接受全角冒号与中文破折号的各种变体——模型不保证每次打同一串，
// 强制单一分隔符会在变体上解析失败，而理由本来就是可省略的。
var relayReasonSepRe = regexp.MustCompile(`：|——|—|－`)

// chairDisposalRe 主席处置行：`- B1 采纳：理由`
// 动作只有 采纳 / 不采纳 / defer 三态。defer = 信息不足、无法判断，
// 转后续跟踪——只有"采纳/不采纳"二选一会逼主席硬选，而真实的
// "这条我不确定"无处安放，最后都会变成随便选一个。
var chairDisposalRe = regexp.MustCompile(`^\s*[-*+]?\s*([A-Z]\d+)\s*[：:、,\s]*\s*(不采纳|采纳|defer)\s*[：:、,\s]*(.*)$`)

// ChangeItem 一条变更（已由引擎赋号）。
type ChangeItem struct {
	ID      string `json:"id"`      // B1/B2/C1…（截断后按序赋号）
	Tag     string `json:"tag"`     // keep|modify|add|drop
	Target  string `json:"target"`  // 目标（非空）
	Reason  string `json:"reason"`  // 理由（可空）
	By      string `json:"by"`      // 提出者 model id
	Section string `json:"section"` // 我保留/我修正/我新增
}

// RelaySections 一个模型的解析结果。
type RelaySections struct {
	Changes   []ChangeItem // 已截断、**未赋号**（赋号必须发生在截断之后）
	Missing   []string     // 缺失的小节标题
	Notes     []string     // 格式瑕疵（非法标签、空目标、缺理由、截断）
	Truncated bool
}

// parseRelaySections 解析三小节。只做"解析 + 截断"，赋号交给 numberChanges。
// 不因任何格式问题返回错误：快速模式的失配一律降级为 note。
func parseRelaySections(body string) RelaySections {
	var out RelaySections
	seen := map[string]bool{}
	cur := ""
	noReason := 0

	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)

		if m := relaySectionRe.FindStringSubmatch(trimmed); m != nil {
			cur = m[1]
			seen[cur] = true
			continue
		}
		if cur == "" || trimmed == "" {
			continue
		}
		m := relayChangeLineRe.FindStringSubmatch(line)
		if m == nil {
			if relayBadTagRe.MatchString(line) {
				out.Notes = append(out.Notes, fmt.Sprintf("变更行标签非法，已忽略：%s", trimmed))
			}
			continue // 「无」「（本节无内容）」等自由文本：视为内容，不算变更
		}
		target, reason := splitTargetReason(m[2])
		if target == "" {
			out.Notes = append(out.Notes, fmt.Sprintf("变更行目标为空，已忽略：%s", trimmed))
			continue
		}
		if reason == "" {
			noReason++
		}
		out.Changes = append(out.Changes, ChangeItem{
			Tag: m[1], Target: target, Reason: reason, Section: cur,
		})
	}

	for _, name := range []string{"我保留", "我修正", "我新增"} {
		if !seen[name] {
			out.Missing = append(out.Missing, name)
		}
	}
	if noReason > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d 条变更未写理由（不判失败）", noReason))
	}
	// 截断必须发生在赋号之前：否则被截掉的第 6 条仍带编号，
	// 包含校验会报"第 6 条未处置"的假警报，让 format_note 恒亮、失去信号价值。
	if len(out.Changes) > relayMaxChanges {
		out.Truncated = true
		out.Notes = append(out.Notes, fmt.Sprintf("变更 %d 条超过上限 %d，已截断", len(out.Changes), relayMaxChanges))
		out.Changes = out.Changes[:relayMaxChanges]
	}
	return out
}

// splitTargetReason 拆「目标：理由」；分隔符缺席时整段都是目标（理由可省略）。
func splitTargetReason(s string) (target, reason string) {
	s = strings.TrimSpace(s)
	if loc := relayReasonSepRe.FindStringIndex(s); loc != nil {
		return strings.TrimSpace(s[:loc[0]]), strings.TrimSpace(s[loc[1]:])
	}
	return s, ""
}

// numberChanges 按模型位置赋号（B1/B2…C1…）。prefix 由段序决定，见 relayLetter。
func numberChanges(by, prefix string, items []ChangeItem) []ChangeItem {
	out := make([]ChangeItem, 0, len(items))
	for i, it := range items {
		it.ID = fmt.Sprintf("%s%d", prefix, i+1)
		it.By = by
		out = append(out, it)
	}
	return out
}

// relayLetter 段序 → 编号前缀：段2=B、段3=C…（段1 与段4 是同一模型 A，不产 changes）。
func relayLetter(segIndex int) string {
	if segIndex < 1 {
		segIndex = 1
	}
	if segIndex > 26 {
		segIndex = 26
	}
	return string(rune('A' + segIndex - 1))
}

// ChairDisposal 主席对某条变更的处置。
type ChairDisposal struct {
	ID     string `json:"id"`
	Action string `json:"action"` // 采纳|不采纳|defer
	Reason string `json:"reason"`
}

// ChairReport 主席发言的解析结果。
type ChairReport struct {
	Disposals []ChairDisposal
	Notes     []string
}

// parseChairDisposals 解析「逐条处置」栏。只认编号 + 三态动作 + 可选理由。
func parseChairDisposals(body string) ChairReport {
	var out ChairReport
	for _, raw := range strings.Split(body, "\n") {
		m := chairDisposalRe.FindStringSubmatch(strings.TrimRight(raw, "\r"))
		if m == nil {
			continue
		}
		action := m[2]
		if action == "defer" {
			action = "defer" // 统一小写，UI/导出按字面比较
		}
		out.Disposals = append(out.Disposals, ChairDisposal{
			ID: strings.ToUpper(m[1]), Action: action, Reason: strings.TrimSpace(m[3]),
		})
	}
	return out
}

// validateDisposals 校验编号覆盖：assigned ⊆ disposed。
// 返回缺失编号（漏处置）与未知编号（主席多写的、不在清单里的）。
// 未知编号不算失败——主席可能把某个议题拆成两条说，只记 note。
func validateDisposals(assigned []ChangeItem, got []ChairDisposal) (missing, unknown []string) {
	want := make(map[string]bool, len(assigned))
	for _, c := range assigned {
		want[c.ID] = true
	}
	seen := make(map[string]bool, len(got))
	for _, d := range got {
		if want[d.ID] {
			seen[d.ID] = true
		} else {
			unknown = append(unknown, d.ID)
		}
	}
	for _, c := range assigned {
		if !seen[c.ID] {
			missing = append(missing, c.ID)
		}
	}
	return missing, unknown
}

// renderPendingChanges 主席提示词里的「待处置清单」（逐条编号，必须全覆盖）。
func renderPendingChanges(items []ChangeItem) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	for _, c := range items {
		b.WriteString(fmt.Sprintf("- %s [%s] %s\n", c.ID, c.Tag, c.Target))
	}
	return b.String()
}
