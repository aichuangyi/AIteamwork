package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// verdict.go：结构化表态解析（§4 三段式之①②）。
// 纯函数层：定位围栏 → 解析 JSON → 校验。轮次调度与台账更新在 engine/ledger。

const verdictFence = "aiteamwork-verdict"

// Steelman 复述对方最强论点；placeholder=true 表示对方本轮无新论点（只校验覆盖性）。
type Steelman struct {
	Target      string `json:"target"`
	Summary     string `json:"summary"`
	Placeholder bool   `json:"placeholder"`
}

// Objection 异议条目；status 由提出方推进（open|addressed|resolved）。
type Objection struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// NewIssue 新提出的分歧点（Round 0 也产出）。
type NewIssue struct {
	Claim    string `json:"claim"`
	Severity string `json:"severity"`
}

// Verdict 表态块解析结果。Round 0 只有 Positions/NewIssues（无 Verdict 字段）。
type Verdict struct {
	Verdict    string      `json:"verdict"`
	Positions  []string    `json:"positions"` // Round 0 盲答：独立立场要点
	Steelman   []Steelman  `json:"steelman"`
	Objections []Objection `json:"objections"`
	NewIssues  []NewIssue  `json:"new_issues"`
}

// extractVerdictBlock 在一条发言正文里定位表态围栏（§4 规则）：
// 只认 aiteamwork-verdict 围栏，恰好一个；0 个或多个都算解析失败，
// 不静默取第一个（模型正文里的 ```json 示例块不参与表态解析）。
func extractVerdictBlock(body string) (string, error) {
	re := regexp.MustCompile("(?s)```" + verdictFence + "[ \\t]*\\r?\\n(.*?)```")
	matches := re.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return "", fmt.Errorf("未找到 %s 表态围栏", verdictFence)
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("找到 %d 个 %s 表态围栏（只允许一个）", len(matches), verdictFence)
	}
	return matches[0][1], nil
}

// parseVerdictBlock 解析围栏内 JSON 并做键校验：必须含 verdict 或 positions
// 键（Round 0 用后者），否则解析失败走补问。
func parseVerdictBlock(block string) (*Verdict, error) {
	block = strings.TrimSpace(block)
	var v Verdict
	if err := json.Unmarshal([]byte(block), &v); err != nil {
		return nil, fmt.Errorf("表态块 JSON 解析失败: %w", err)
	}
	hasVerdict := strings.TrimSpace(v.Verdict) != ""
	hasPositions := len(v.Positions) > 0 || len(v.Objections) > 0 || len(v.NewIssues) > 0 || len(v.Steelman) > 0
	if !hasVerdict && !hasPositions {
		return nil, fmt.Errorf("表态块缺少 verdict/positions 键")
	}
	return &v, nil
}

// parseSpeechVerdict 一条发言的完整表态解析（定位+解析），失败返回错误。
func parseSpeechVerdict(body string) (*Verdict, error) {
	block, err := extractVerdictBlock(body)
	if err != nil {
		return nil, err
	}
	return parseVerdictBlock(block)
}

// validateVerdictShape 表态校验（§4 ②）：
// - Round 0 禁止 verdict 字段（模型擅自输出时忽略并记 UI 提示，不进入收敛计算）；
// - AGREE 必须带覆盖全部在场其他模型的 steelman（target 不重复、不指向自己）；
// - DISAGREE 的 objections 必须非空（空泛否定判无效）。
// present 为在场模型 id 列表（校验覆盖性用）。返回 notes 供 UI 提示。
func validateVerdictShape(v *Verdict, speaker string, round int, present []string) (ok bool, notes []string) {
	if round == 0 {
		// Round 0 特例：盲答轮互不可见，verdict 无意义（§4）。
		if strings.TrimSpace(v.Verdict) != "" {
			notes = append(notes, "Round 0 出现 verdict 字段，已忽略（不进入收敛计算）")
			v.Verdict = ""
		}
		return true, notes
	}
	switch strings.ToUpper(strings.TrimSpace(v.Verdict)) {
	case "AGREE":
		return validateSteelmanCoverage(v, speaker, present, notes)
	case "DISAGREE":
		if len(v.Objections) == 0 {
			return false, append(notes, "DISAGREE 但 objections 为空（空泛否定判无效）")
		}
		return true, notes
	default:
		return false, append(notes, "verdict 值无效: "+v.Verdict)
	}
}

// validateSteelmanCoverage AGREE 的 steelman 覆盖性校验（§4）：
// 在场每个其他模型都必须出现一次，target 不重复、不指向自己；
// placeholder 项只校验覆盖性、不校验复述质量。
func validateSteelmanCoverage(v *Verdict, self string, present []string, notes []string) (bool, []string) {
	seen := map[string]bool{}
	presentSet := map[string]bool{}
	for _, m := range present {
		presentSet[strings.TrimSpace(m)] = true
	}
	invalid := false
	for _, s := range v.Steelman {
		t := strings.TrimSpace(s.Target)
		if t == "" {
			notes = append(notes, "steelman 项缺少 target")
			invalid = true
			continue
		}
		if t == strings.TrimSpace(self) {
			notes = append(notes, fmt.Sprintf("steelman target 指向自己: %s", t))
			invalid = true
			continue
		}
		if seen[t] {
			notes = append(notes, fmt.Sprintf("steelman target 重复: %s", t))
			invalid = true
			continue
		}
		if !presentSet[t] {
			notes = append(notes, fmt.Sprintf("steelman target 不在场: %s", t))
			invalid = true
			continue
		}
		seen[t] = true
	}
	if invalid {
		return false, notes
	}
	if len(present) <= 1 {
		return true, notes
	}
	missing := 0
	for _, m := range present {
		if strings.TrimSpace(m) != strings.TrimSpace(self) && !seen[strings.TrimSpace(m)] {
			missing++
		}
	}
	if missing > 0 {
		notes = append(notes, fmt.Sprintf("AGREE 无效：%d 个在场模型未被 steelman 覆盖", missing))
		return false, notes
	}
	return true, notes
}
