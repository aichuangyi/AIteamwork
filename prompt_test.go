package main

// v0.11.14 提示词重构回归锚点（用户实测反馈：旧版「只对前文做增删改」让讨论越聊越窄）：
// 段 2..N 必须先独立思考再对照前文；主席段合并「自己第 1 段的独立判断」与「最后一位模型的结论」。
// 三小节机器契约（我保留/我修正/我新增）必须保留（parser 依赖）。

import (
	"strings"
	"testing"
)

func TestBuildRelayPromptTwoPhase(t *testing.T) {
	m := ModelConfig{ID: "m1", Name: "模型一"}
	language := "zh"

	opening := buildRelayPrompt(m, relaySegment{Index: 1, Total: 3, Kind: relayKindOpening}, language, nil, "")
	for _, want := range []string{"你是第一个发言的人", "自由发挥", "独立作答", "你的立场或方案", "最不确定的一点"} {
		if !strings.Contains(opening, want) {
			t.Errorf("段 1 开题提示词缺少 %q", want)
		}
	}

	critique := buildRelayPrompt(m, relaySegment{Index: 2, Total: 3, Kind: relayKindCritique}, language, nil, "")
	for _, want := range []string{
		"第一步：我自己的判断",
		"第二步：对照前文，给出我的结论",
		"## 我保留",
		"## 我修正",
		"## 我新增",
	} {
		if !strings.Contains(critique, want) {
			t.Errorf("段 2..N 提示词缺少 %q", want)
		}
	}
	if strings.Contains(critique, "只对前文做增删改") {
		t.Error("旧约束「只对前文做增删改」必须移除（会让讨论越聊越窄）")
	}

	chair := buildRelayPrompt(m, relaySegment{Index: 4, Total: 3, Kind: relayKindChair}, language,
		[]ChangeItem{{ID: "B1", Tag: "keep", Target: "目标", By: "m2"}}, "")
	for _, want := range []string{
		"你自己最初的独立判断",
		"最后一位模型的结论",
		"## 最终答案",
		"## 逐条处置",
		"B1",
	} {
		if !strings.Contains(chair, want) {
			t.Errorf("主席段提示词缺少 %q", want)
		}
	}
}
