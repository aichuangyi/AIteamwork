package main

import (
	"strings"
	"testing"
)

// 搭子建议的三类输入：正常围栏、围栏缺失、正文自带 json 示例。

func TestParseSpeechVerdictNormalFence(t *testing.T) {
	body := "我认为方案可行。\n\n" +
		"```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"steelman\": [{\"target\": \"model-2\", \"summary\": \"B 认为成本随轮数增长\"}]}\n" +
		"```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("正常围栏应解析成功，got %v", err)
	}
	if v.Verdict != "AGREE" {
		t.Fatalf("verdict = %q, want AGREE", v.Verdict)
	}
	if len(v.Steelman) != 1 || v.Steelman[0].Target != "model-2" {
		t.Fatalf("steelman = %+v", v.Steelman)
	}
}

func TestParseSpeechVerdictMissingFence(t *testing.T) {
	body := "我认为方案可行，但还有一些疑虑。\n"
	if _, err := parseSpeechVerdict(body); err == nil {
		t.Fatal("没有表态围栏必须解析失败")
	}
}

// 正文自带 ```json 示例块：只认 aiteamwork-verdict 围栏，示例块不参与表态解析。
func TestParseSpeechVerdictIgnoresPlainJsonExample(t *testing.T) {
	body := "接口格式大概长这样：\n\n" +
		"```json\n" +
		"{\"verdict\": \"AGREE\"}\n" +
		"```\n\n" +
		"```aiteamwork-verdict\n" +
		"{\"verdict\": \"DISAGREE\", \"objections\": [{\"id\": \"I1\", \"status\": \"open\", \"reason\": \"反例：成本被低估\"}]}\n" +
		"```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("正文 json 示例不应干扰表态解析，got %v", err)
	}
	if v.Verdict != "DISAGREE" {
		t.Fatalf("verdict = %q, want DISAGREE（取的是专用围栏，不是正文 json 示例）", v.Verdict)
	}
}

// 只有正文 json 示例、没有专用围栏：解析失败（不能静默取正文块）。
func TestParseSpeechVerdictOnlyJsonExampleFails(t *testing.T) {
	body := "示例：\n\n```json\n{\"verdict\": \"AGREE\"}\n```\n"
	if _, err := parseSpeechVerdict(body); err == nil {
		t.Fatal("只有正文 json 示例时必须解析失败，不能静默取第一个")
	}
}

func TestParseSpeechVerdictMultipleFencesFails(t *testing.T) {
	body := "```aiteamwork-verdict\n{\"verdict\": \"AGREE\"}\n```\n\n" +
		"```aiteamwork-verdict\n{\"verdict\": \"DISAGREE\"}\n```\n"
	if _, err := parseSpeechVerdict(body); err == nil {
		t.Fatal("多个表态围栏必须解析失败，不静默取第一个")
	}
}

func TestParseVerdictBlockMissingKeys(t *testing.T) {
	if _, err := parseVerdictBlock("{}"); err == nil {
		t.Fatal("空对象缺 verdict/positions 键必须失败")
	}
	if _, err := parseVerdictBlock("not json"); err == nil {
		t.Fatal("非法 JSON 必须失败")
	}
}

// Round 0：盲答轮出现 verdict 字段 → 忽略并记 UI 提示，不进入收敛计算。
func TestRound0IgnoresVerdictField(t *testing.T) {
	body := "我的立场：成本会随轮数增长。\n\n" +
		"```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"new_issues\": [{\"claim\": \"并发可能限流\", \"severity\": \"medium\"}]}\n" +
		"```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("Round 0 表态块应解析成功（positions 键），got %v", err)
	}
	ok, notes := validateVerdictShape(v, "model-1", 0, []string{"model-1", "model-2", "model-3"})
	if !ok {
		t.Fatal("Round 0 校验应通过")
	}
	if !strings.Contains(notes[0], "Round 0 出现 verdict 字段") {
		t.Fatalf("应记 UI 提示，notes = %v", notes)
	}
	if v.Verdict != "" {
		t.Fatalf("verdict 字段应被清空，got %q", v.Verdict)
	}
	if len(v.NewIssues) != 1 || v.NewIssues[0].Claim == "" {
		t.Fatalf("new_issues 应保留，got %+v", v.NewIssues)
	}
}

// AGREE 覆盖性：覆盖全部在场其他模型才有效。
func TestAGREEValidWithFullCoverage(t *testing.T) {
	body := "```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"steelman\": [" +
		"{\"target\": \"model-2\", \"summary\": \"...\"}," +
		"{\"target\": \"model-3\", \"summary\": \"...\"}" +
		"]}\n```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok, notes := validateVerdictShape(v, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if !ok {
		t.Fatalf("全覆盖 AGREE 应有效，notes = %v", notes)
	}
}

// placeholder 项只校验覆盖性：对方无新论点时用占位，不判无效。
func TestAGREEValidWithPlaceholder(t *testing.T) {
	body := "```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"steelman\": [" +
		"{\"target\": \"model-2\", \"summary\": \"B 认为成本随轮数增长\", \"placeholder\": false}," +
		"{\"target\": \"model-3\", \"summary\": \"本轮未提出新论点，无实质立场需复述\", \"placeholder\": true}" +
		"]}\n```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok, notes := validateVerdictShape(v, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if !ok {
		t.Fatalf("占位项覆盖的 AGREE 应有效，notes = %v", notes)
	}
}

func TestAGREEInvalidWhenCoverageMissing(t *testing.T) {
	body := "```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"steelman\": [{\"target\": \"model-2\", \"summary\": \"...\"}]}\n```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok, notes := validateVerdictShape(v, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if ok {
		t.Fatal("缺 model-3 覆盖的 AGREE 必须判无效")
	}
	// 注记顺序变了：position 缺失的 note 排在最前，所以断言按"整串包含"判
	if joined := strings.Join(notes, " | "); !strings.Contains(joined, "未被 steelman 覆盖") ||
		!strings.Contains(joined, "缺少 position 字段") {
		t.Fatalf("notes = %v", notes)
	}
}

func TestAGREEInvalidWhenTargetSelfOrDuplicate(t *testing.T) {
	selfTarget := "```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"steelman\": [" +
		"{\"target\": \"model-1\", \"summary\": \"...\"}," +
		"{\"target\": \"model-2\", \"summary\": \"...\"}," +
		"{\"target\": \"model-3\", \"summary\": \"...\"}" +
		"]}\n```\n"
	v, err := parseSpeechVerdict(selfTarget)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok, _ := validateVerdictShape(v, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if ok {
		t.Fatal("steelman 指向自己的 AGREE 必须判无效")
	}

	dupTarget := "```aiteamwork-verdict\n" +
		"{\"verdict\": \"AGREE\", \"steelman\": [" +
		"{\"target\": \"model-2\", \"summary\": \"...\"}," +
		"{\"target\": \"model-2\", \"summary\": \"...\"}," +
		"{\"target\": \"model-3\", \"summary\": \"...\"}" +
		"]}\n```\n"
	v2, err := parseSpeechVerdict(dupTarget)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok2, _ := validateVerdictShape(v2, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if ok2 {
		t.Fatal("steelman target 重复的 AGREE 必须判无效")
	}
}

func TestDISAGREEInvalidWhenObjectionsEmpty(t *testing.T) {
	body := "```aiteamwork-verdict\n{\"verdict\": \"DISAGREE\"}\n```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok, notes := validateVerdictShape(v, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if ok {
		t.Fatal("空 objections 的 DISAGREE 必须判无效（空泛否定）")
	}
	if joined := strings.Join(notes, " | "); !strings.Contains(joined, "objections 为空") ||
		!strings.Contains(joined, "缺少 position 字段") {
		t.Fatalf("notes = %v", notes)
	}
}

func TestDISAGREEValidWithObjections(t *testing.T) {
	body := "```aiteamwork-verdict\n" +
		"{\"verdict\": \"DISAGREE\", \"objections\": [{\"id\": \"I1\", \"status\": \"open\", \"reason\": \"反例：成本被低估一档\"}]}\n```\n"
	v, err := parseSpeechVerdict(body)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	ok, _ := validateVerdictShape(v, "model-1", 1, []string{"model-1", "model-2", "model-3"})
	if !ok {
		t.Fatal("带具体理由的 DISAGREE 应有效")
	}
	if len(v.Objections) != 1 || v.Objections[0].ID != "I1" || v.Objections[0].Status != "open" {
		t.Fatalf("objections = %+v", v.Objections)
	}
}
