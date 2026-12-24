package main

import (
	"strings"
	"testing"
)

// ddgFixture HTML 版 DuckDuckGo 结果页片段（真实结构：result__a 标题链接 + result__snippet 摘要）。
// 覆盖：uddg 百分号编码跳转、<b> 高亮标签清洗、同 URL 去重、缺摘要块。
const ddgFixture = `
<div class="web-result">
  <a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fold-spa&amp;rut=abc">大连< b>温泉</b> A（老牌）</a>
  <a class="result__snippet" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fold-spa&amp;rut=abc">设施陈旧，2010 年开业</a>
</div>
<div class="web-result">
  <a class="result__a" href="https://example.com/new-spa">大连温泉 B（新开业）</a>
  <a class="result__snippet" href="https://example.com/new-spa">2025 年新开业，含住宿</a>
</div>
<div class="web-result">
  <a class="result__a" href="https://example.com/new-spa">重复链接应被去重</a>
  <a class="result__snippet" href="https://example.com/new-spa">重复</a>
</div>
`

func TestParseDDGResults(t *testing.T) {
	results, err := parseDDGResults(ddgFixture, 5)
	if err != nil {
		t.Fatalf("解析不应失败: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("去重后应得 2 条，实际 %d: %+v", len(results), results)
	}
	// uddg 跳转解码：百分号编码 → 真实 URL
	if results[0].URL != "https://example.com/old-spa" {
		t.Errorf("uddg 解码错误: %q", results[0].URL)
	}
	// 标签清洗：<b> 高亮被去掉，空白折叠
	if results[0].Title != "大连温泉 A（老牌）" {
		t.Errorf("标题清洗错误: %q", results[0].Title)
	}
	if results[1].URL != "https://example.com/new-spa" {
		t.Errorf("直链错误: %q", results[1].URL)
	}
	if results[1].Snippet != "2025 年新开业，含住宿" {
		t.Errorf("摘要错误: %q", results[1].Snippet)
	}
}

func TestParseDDGResultsCap(t *testing.T) {
	results, err := parseDDGResults(ddgFixture, 1)
	if err != nil {
		t.Fatalf("解析不应失败: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("maxResults=1 应截断到 1 条，实际 %d", len(results))
	}
}

func TestParseDDGResultsEmpty(t *testing.T) {
	if _, err := parseDDGResults("<html><body>没有结果</body></html>", 5); err == nil {
		t.Fatal("无结果页应返回错误（调用方降级为按记忆回答）")
	}
}

func TestFormatSearchBlock(t *testing.T) {
	results := []SearchResult{
		{Title: "大连温泉 B", URL: "https://example.com/new-spa", Snippet: "2025 年新开业"},
	}
	block := formatSearchBlock(results, "大连新开业温泉", "2026-01-01 12:00")
	for _, want := range []string{
		"联网搜索结果",
		"检索时间 2026-01-01 12:00",
		"「大连新开业温泉」",
		"https://example.com/new-spa",
		"以检索结果为准",
		"不得编造来源或事实",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("检索块缺少 %q:\n%s", want, block)
		}
	}
	if !strings.HasPrefix(block, "\n\n---\n") {
		t.Errorf("检索块应以分隔线开头（直接拼进提示词）: %q", block[:16])
	}
}
