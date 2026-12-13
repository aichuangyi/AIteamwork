package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// §11 M1 锚点硬验收：正文含 ### 标题与 ``` 围栏时，解析不串段。
func TestParseBoardAnchorsWithMarkdown(t *testing.T) {
	content := "# 讨论问题：如何评估一个大模型的推理能力\n\n" +
		"<!-- at:round=1 speaker=modelA role=answer -->\n" +
		"### 我的评估框架\n\n" +
		"以下是推理能力评估维度：\n\n" +
		"```go\n" +
		"func score(capability string) float64 {\n" +
		"    // 示例代码，不应被当作锚点\n" +
		"    return 0.9\n" +
		"}\n" +
		"```\n\n" +
		"### 小结\n\n" +
		"第一段发言结束。\n\n" +
		"<!-- at:round=1 speaker=modelB role=answer -->\n" +
		"同意 A 的框架，补充一点：**边界用例**更重要。\n\n" +
		"<!-- at:round=2 speaker=modelA role=revise rev=1 -->\n" +
		"### 修订版框架\n\n" +
		"修正为三维度评估。\n\n"

	speeches := parseBoard(content)
	if len(speeches) != 3 {
		t.Fatalf("期望 3 段发言，实际 %d", len(speeches))
	}

	a1 := speeches[0]
	if a1.Round != 1 || a1.Speaker != "modelA" || a1.Role != "answer" || a1.Rev != 0 {
		t.Fatalf("第 1 段锚点解析错误: %+v", a1)
	}
	if !strings.Contains(a1.Body, "### 我的评估框架") || !strings.Contains(a1.Body, "func score") {
		t.Fatalf("正文中的 ### 与代码围栏被截断: %q", a1.Body)
	}
	if strings.Contains(a1.Body, "modelB") {
		t.Fatalf("第 1 段串到了第 2 段: %q", a1.Body)
	}

	a2 := speeches[2]
	if a2.Rev != 1 || !strings.Contains(a2.Body, "### 修订版框架") {
		t.Fatalf("rev 锚点解析错误: %+v", a2)
	}
}

// buildRelayContext：同一 speaker 多版本取 rev 最大，且顺序不变。
func TestBuildRelayContextTakesMaxRev(t *testing.T) {
	speeches := []Speech{
		{Round: 1, Speaker: "A", Body: "初版-A"},
		{Round: 1, Speaker: "B", Body: "初版-B"},
		{Round: 2, Speaker: "A", Rev: 1, Body: "修订-A"},
	}
	ctx := buildRelayContext("问题X", speeches)
	if !strings.Contains(ctx, "修订-A") {
		t.Fatal("上下文缺少修订版")
	}
	if strings.Contains(ctx, "初版-A") {
		t.Fatal("上下文仍包含被修订取代的初版-A")
	}
	if !strings.Contains(ctx, "初版-B") {
		t.Fatal("B 的发言不应被过滤")
	}
	// 顺序：A(修订) 应在 B 之后（按出现顺序拼接）
	ia, ib := strings.Index(ctx, "初版-B"), strings.Index(ctx, "修订-A")
	if !(ia >= 0 && ib > ia) {
		t.Fatalf("发言顺序错误: B@%d A@%d", ia, ib)
	}
}

// appendBoard 落盘 + 串行读语义：写完后立刻能读到上一节。
func TestAppendBoardRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "board.md")

	appendBoard(path, "<!-- at:round=1 speaker=A -->\n第一段\n\n")
	appendBoard(path, "<!-- at:round=1 speaker=B -->\n第二段\n\n")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "第一段") || !strings.Contains(s, "第二段") {
		t.Fatalf("落盘内容缺失: %q", s)
	}
	// 重读后 parseBoard 应还原两段
	speeches := parseBoard(s)
	if len(speeches) != 2 || speeches[0].Speaker != "A" || speeches[1].Speaker != "B" {
		t.Fatalf("重读解析错误: %+v", speeches)
	}
}
