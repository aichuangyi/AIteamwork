package main

import (
	"fmt"
	"os"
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

// soFixture 360 搜索结果页片段（真实结构：res-title 标题链 + data-mdurl 真实 URL +
// res-list-summary / res-desc 两种摘要卡片）。覆盖：跳转链接还原、<em> 清洗、
// HTML 实体解码（&amp;）、同 URL 去重。
const soFixture = `
<li class="res-list" data-result-type="richsum" data-result-pos="2"><h3 class="res-title"><a href="https://www.so.com/link?m=abc%2Fdef" data-mdurl="https://hotels.ctrip.com/hotels/42562076.html" rel="noopener" target="_blank"><em>瓦房店</em>伊甸<em>温泉</em>酒店预订价格,联系电话位置地址【携程酒店】</a></h3><div class='res-rich so-rich-image clearfix'><div class="res-comm-con"><p></p><span class="res-list-summary" data-result-summary>携程酒店<em>瓦房店</em>酒店瓦房店伊甸<em>温泉</em>酒店.位置在<em>瓦房店</em>三台村&#0183;可过夜</span><p class="g-linkinfo"><cite><a href="https://www.so.com/link?m=zzz" target="_blank" class="g-linkinfo-a">hotels.ctrip.com</a></cite></p></div></div></li>
<li class="res-list"><h3 class="res-title"><a href="https://www.so.com/link?m=def" data-mdurl="https://example.com/news?a=1&amp;b=2" rel="noopener" target="_blank"><em>瓦房店</em>龙门<em>温泉</em>山庄</a></h3><div class="res-rich"><p class="res-desc">老牌温泉，2015 年开业 &amp; 可过夜</p></div></li>
<li class="res-list"><h3 class="res-title"><a href="https://www.so.com/link?m=dup" data-mdurl="https://hotels.ctrip.com/hotels/42562076.html" target="_blank">重复链接应被去重</a></h3></li>
`

func TestParseSoResults(t *testing.T) {
	results, err := parseSoResults(soFixture, 5)
	if err != nil {
		t.Fatalf("解析不应失败: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("去重后应得 2 条，实际 %d: %+v", len(results), results)
	}
	if results[0].URL != "https://hotels.ctrip.com/hotels/42562076.html" {
		t.Errorf("应取 data-mdurl 真实 URL，实际 %q", results[0].URL)
	}
	if results[0].Title != "瓦房店伊甸温泉酒店预订价格,联系电话位置地址【携程酒店】" {
		t.Errorf("标题清洗错误: %q", results[0].Title)
	}
	if results[0].Snippet != "携程酒店瓦房店酒店瓦房店伊甸温泉酒店.位置在瓦房店三台村·可过夜" {
		t.Errorf("res-list-summary 摘要错误: %q", results[0].Snippet)
	}
	if results[1].URL != "https://example.com/news?a=1&b=2" {
		t.Errorf("URL 实体解码错误: %q", results[1].URL)
	}
	if results[1].Snippet != "老牌温泉，2015 年开业 & 可过夜" {
		t.Errorf("res-desc 摘要错误: %q", results[1].Snippet)
	}
}

func TestParseSoResultsCapAndEmpty(t *testing.T) {
	results, err := parseSoResults(soFixture, 1)
	if err != nil || len(results) != 1 {
		t.Fatalf("maxResults=1 应截断到 1 条，实际 %d（err=%v）", len(results), err)
	}
	if _, err := parseSoResults("<html><body>验证码</body></html>", 5); err == nil {
		t.Fatal("无结果页应返回错误（触发下一后端回退）")
	}
}

func TestWebSearchFallsBackToNextBackend(t *testing.T) {
	orig := searchBackends
	defer func() { searchBackends = orig }()
	searchBackends = []searchBackend{
		{"超时后端", func(string, int) ([]SearchResult, error) { return nil, fmt.Errorf("检索请求失败: timeout") }},
		{"可用后端", func(string, int) ([]SearchResult, error) {
			return []SearchResult{{Title: "瓦房店温泉", URL: "https://example.com/a", Snippet: "2025 新开"}}, nil
		}},
	}
	results, err := webSearch("瓦房店 温泉", 5)
	if err != nil {
		t.Fatalf("前一后端失败应回退到下一后端: %v", err)
	}
	if len(results) != 1 || results[0].URL != "https://example.com/a" {
		t.Fatalf("回退结果不对: %+v", results)
	}
}

func TestWebSearchAllBackendsFail(t *testing.T) {
	orig := searchBackends
	defer func() { searchBackends = orig }()
	searchBackends = []searchBackend{
		{"甲", func(string, int) ([]SearchResult, error) { return nil, fmt.Errorf("超时") }},
		{"乙", func(string, int) ([]SearchResult, error) { return nil, fmt.Errorf("HTTP 403") }},
	}
	_, err := webSearch("瓦房店 温泉", 5)
	if err == nil {
		t.Fatal("全部后端失败应返回错误（调用方降级为按记忆回答）")
	}
	for _, want := range []string{"全部检索后端失败", "甲：超时", "乙：HTTP 403"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误信息应包含 %q，实际 %q", want, err.Error())
		}
	}
}

// TestSoSearchLive 真实网络下的 360 检索冒烟（默认跳过：需要外网，CI 不应依赖）。
// 手动运行：$env:AITEAMWORK_LIVE_SEARCH="1"; go test -run TestSoSearchLive -v ./...
func TestSoSearchLive(t *testing.T) {
	if os.Getenv("AITEAMWORK_LIVE_SEARCH") != "1" {
		t.Skip("设置 AITEAMWORK_LIVE_SEARCH=1 才跑真实联网检索")
	}
	results, err := soSearch("瓦房店 温泉 新开", 5)
	if err != nil {
		t.Fatalf("360 检索失败: %v", err)
	}
	if len(results) == 0 || len(results) > 5 {
		t.Fatalf("结果条数异常: %d", len(results))
	}
	for i, r := range results {
		if r.Title == "" || r.URL == "" {
			t.Errorf("第 %d 条缺标题或链接: %+v", i+1, r)
		}
		if strings.Contains(r.Title, "<em>") || strings.Contains(r.Snippet, "<em>") {
			t.Errorf("第 %d 条未清洗高亮标签: %+v", i+1, r)
		}
	}
	t.Logf("live 360 首条: %+v", results[0])
}
