package main

import (
	"encoding/json"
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

// P1-1：meta.json 连续两次写入后仍是单一合法 JSON（原子整写，
// 不与 board.md 共用 append 通道，杜绝双对象拼接）。
func TestWriteMetaAtomicTwice(t *testing.T) {
	dir := t.TempDir()
	writeMeta(dir, map[string]any{"sessionID": "s1", "round": 1})
	writeMeta(dir, map[string]any{"sessionID": "s1", "round": 2})

	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("meta.json 不是单一合法 JSON：%v\n原文：%s", err, data)
	}
	if m["round"] != float64(2) {
		t.Fatalf("期望 round=2，实际 %v", m["round"])
	}
	if strings.Count(string(data), "sessionID") != 1 {
		t.Fatalf("疑似两次写入拼接：%s", data)
	}
}

// P3-3：同一 speaker 第 2 轮（rev=0）应取代第 1 轮（rev=0），按 (round, rev) 取最新。
func TestBuildRelayContextPicksNewestByRoundThenRev(t *testing.T) {
	speeches := []Speech{
		{Round: 1, Speaker: "A", Body: "第1轮-A"},
		{Round: 1, Speaker: "B", Body: "第1轮-B"},
		{Round: 2, Speaker: "A", Body: "第2轮-A"},
	}
	ctx := buildRelayContext("问题X", speeches)
	if !strings.Contains(ctx, "第2轮-A") {
		t.Fatal("第 2 轮 A 未进入上下文")
	}
	if strings.Contains(ctx, "第1轮-A") {
		t.Fatal("第 1 轮 A 未被第 2 轮取代")
	}
	if !strings.Contains(ctx, "第1轮-B") {
		t.Fatal("B 的发言不应被过滤")
	}
}

// M2 导出：可粘贴格式必须剥掉机器锚点与表态围栏，但保留正文里的 json 示例。
// P3：标题用显示名（id→name 映射），缺失回退 id。
func TestBuildPasteExportStripsAnchorsAndVerdict(t *testing.T) {
	speeches := []Speech{
		{Round: 1, Speaker: "modelA", Body: "我的方案如下：\n\n```json\n{\"example\": true}\n```\n\n注意这是正文示例。"},
		{Round: 1, Speaker: "modelB", Body: "反对。理由：\n\n<!-- 这是正文里的注释，不是锚点 -->"},
	}
	got := buildPasteExport("问题X", speeches, map[string]string{"modelA": "提案者", "modelB": "审查者"}, nil)
	if strings.Contains(got, "<!-- at:") {
		t.Fatalf("可粘贴版残留机器锚点: %s", got)
	}
	if !strings.Contains(got, "```json\n{\"example\": true}\n```") {
		t.Fatalf("正文里的 json 示例被误剥（只能剥 aiteamwork-verdict 专用围栏）: %s", got)
	}
	if !strings.Contains(got, "问题X") || !strings.Contains(got, "## 提案者") || !strings.Contains(got, "## 审查者") {
		t.Fatalf("可粘贴版缺问题或立场段（标题应为显示名）: %s", got)
	}
	if strings.Contains(got, "## modelA") || strings.Contains(got, "## modelB") {
		t.Fatalf("P3：标题不应出现内部 id: %s", got)
	}
}

// P3：names 缺失时回退 id，不至于出现空标题。
func TestBuildPasteExportFallsBackToID(t *testing.T) {
	got := buildPasteExport("Q", []Speech{{Round: 1, Speaker: "solo", Body: "正文"}}, nil, nil)
	if !strings.Contains(got, "## solo") {
		t.Fatalf("names 缺失应回退 id: %s", got)
	}
}

// M2 导出：表态围栏只剥专用围栏，正文同名围栏示例不受影响（§4 规则）。
func TestStripForExportVerdictFenceOnly(t *testing.T) {
	body := "结论如下：\n\n```aiteamwork-verdict\n{\"verdict\": \"agree\"}\n```\n\n正文示例：\n\n```json\n{\"keep\": 1}\n```\n"
	got := stripForExport(body)
	if strings.Contains(got, "aiteamwork-verdict") {
		t.Fatalf("专用表态围栏未剥: %s", got)
	}
	if !strings.Contains(got, "{\"keep\": 1}") {
		t.Fatalf("正文 json 示例被误剥: %s", got)
	}
}

// M2 导出：完整记录保留全部版本（修订轨迹），仅剥锚点。
func TestBuildFullExportKeepsRevisions(t *testing.T) {
	board := "# 讨论黑板\n\n## 问题\nQ\n\n" +
		"<!-- at:round=1 speaker=A role=answer -->\n初版立场\n\n" +
		"<!-- at:round=2 speaker=A role=revise rev=1 -->\n修订版立场\n\n"
	got := buildFullExport(board)
	if strings.Contains(got, "<!-- at:") {
		t.Fatalf("完整记录残留锚点: %s", got)
	}
	if !strings.Contains(got, "初版立场") || !strings.Contains(got, "修订版立场") {
		t.Fatalf("完整记录丢了修订轨迹: %s", got)
	}
}

// §6：多数共识必须逐个列出少数派；全体共识允许省略该板块。
func TestRenderMinority(t *testing.T) {
	names := map[string]string{"model-2": "GPT-4o", "model-3": "Claude"}
	list := []MinorityOpinion{
		{Speaker: "model-2", Verdict: "DISAGREE", Reason: "成本被低估"},
		{Speaker: "model-3", Verdict: "解析失败", Reason: "未给出可解析的表态块（视同 DISAGREE）"},
	}
	got := renderMinority("多数共识（3/5，2 位保留意见）", list, names)
	if !strings.HasPrefix(got, "## 保留意见（少数派）") {
		t.Fatalf("多数共识必须输出少数派板块，got %q", got)
	}
	for _, want := range []string{"GPT-4o（DISAGREE）：成本被低估", "Claude（解析失败）"} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺少披露行 %q，got %q", want, got)
		}
	}
	// 显示名缺失回退 id
	if s := renderMinority("多数共识（2/3，1 位保留意见）", []MinorityOpinion{{Speaker: "model-9", Verdict: "DISAGREE", Reason: "x"}}, nil); !strings.Contains(s, "model-9") {
		t.Fatalf("显示名缺失应回退 id，got %q", s)
	}
	// 全体共识 / 空列表：不输出板块
	if s := renderMinority("全体共识（3/3）", list, names); s != "" {
		t.Fatalf("全体共识不应输出少数派板块，got %q", s)
	}
	if s := renderMinority("多数共识（3/5，2 位保留意见）", nil, names); s != "" {
		t.Fatalf("空列表不应输出板块，got %q", s)
	}
}

// §4.1：parked 不是"已解决"，必须披露条数与明细；无 parked 时不输出。
func TestRenderParked(t *testing.T) {
	if s := renderParked(nil); s != "" {
		t.Fatalf("无 parked 不应输出板块，got %q", s)
	}
	parked := []Issue{{ID: "I2", Claim: "成本 < 0.1 元", RaisedBy: "model-3", Round: 2}}
	got := renderParked(parked)
	if !strings.Contains(got, "已转 parked，共 1 条") || !strings.Contains(got, "I2") || !strings.Contains(got, "model-3") {
		t.Fatalf("parked 披露缺条数或明细，got %q", got)
	}
}
