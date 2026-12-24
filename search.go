package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// SearchResult 一条联网检索结果（v0.11.12 联网搜索）。
type SearchResult struct {
	Title   string
	URL     string
	Snippet string
}

// webSearch 免费网页检索（默认后端）：抓取 DuckDuckGo HTML 版结果页，解析标题/链接/摘要。
// 无需 API Key（绿色版零配置）；被反爬挡住或网络失败时返回错误，调用方降级为「按记忆回答」。
// 检索范围仅限公开网页；结果仅供模型参考，引擎不做内容真实性背书。
func webSearch(query string, maxResults int) ([]SearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("检索词为空")
	}
	if maxResults <= 0 || maxResults > 10 {
		maxResults = 5
	}
	url := "https://html.duckduckgo.com/html/?q=" + strings.ReplaceAll(query, " ", "+")
	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// DDG HTML 版要求带 UA（否则 202/空页）；桌面应用自报家门即可
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AIteamwork/0.11")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("检索请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("检索服务返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1MB 封顶，防异常大页
	if err != nil {
		return nil, fmt.Errorf("检索响应读取失败: %v", err)
	}
	return parseDDGResults(string(body), maxResults)
}

// ddgResultRe 匹配 DDG HTML 版的结果块：<a class="result__a" href="...">标题</a> … <a class="result__snippet">摘要</a>
// href 可能是 DDG 跳转包装（uddg= 编码的真实 URL），需解开。
var (
	ddgResultRe  = regexp.MustCompile(`(?s)<a[^>]*class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>.*?<a[^>]*class="result__snippet"[^>]*>(.*?)</a>`)
	ddgURLEscape = regexp.MustCompile(`[?&]uddg=([^&]+)`)
	tagRe        = regexp.MustCompile(`<[^>]+>`)
)

// parseDDGResults 从 DDG HTML 抽取结果列表（解码 uddg 跳转、清洗标签、去重）。
func parseDDGResults(html string, maxResults int) ([]SearchResult, error) {
	matches := ddgResultRe.FindAllStringSubmatch(html, -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("检索页未解析到结果（可能被反爬拦截）")
	}
	seen := map[string]bool{}
	results := make([]SearchResult, 0, maxResults)
	for _, m := range matches {
		if len(results) >= maxResults {
			break
		}
		rawURL := m[1]
		if u := ddgURLEscape.FindStringSubmatch(rawURL); u != nil {
			if dec, derr := url.QueryUnescape(u[1]); derr == nil {
				rawURL = dec
			}
		}
		if seen[rawURL] {
			continue
		}
		seen[rawURL] = true
		results = append(results, SearchResult{
			Title:   cleanText(m[2]),
			URL:     strings.TrimSpace(rawURL),
			Snippet: cleanText(m[3]),
		})
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("检索结果去重后为空")
	}
	return results, nil
}

// cleanText 去标签 + 折叠空白。
func cleanText(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

// formatSearchBlock 把检索结果渲染成注入各段发言的 markdown 块。
// 明确告知模型：优先依据检索结果回答并标注来源；检索与记忆冲突以检索为准；
// 检索不足时如实说明——不许编造来源。
func formatSearchBlock(results []SearchResult, query, at string) string {
	var b strings.Builder
	b.WriteString("\n\n---\n## 联网搜索结果（检索时间 " + at + "，针对问题「" + query + "」）\n")
	b.WriteString("以下内容来自公开网页检索，**仅供你参考**。要求：\n")
	b.WriteString("1. 回答优先依据检索结果，并对关键事实标注来源（来源标题 + URL）；\n")
	b.WriteString("2. 检索结果与你的记忆冲突时，以检索结果为准；\n")
	b.WriteString("3. 检索结果不足以支撑结论时，如实说明「检索结果不足」，不得编造来源或事实。\n\n")
	for i, r := range results {
		b.WriteString(fmt.Sprintf("%d. **%s**\n   来源: %s\n   %s\n", i+1, r.Title, r.URL, r.Snippet))
	}
	return b.String()
}

// searchForSpeaker v0.11.13：联网搜索改为「每个模型各自检索一遍」。
// 用户实测反馈：一场共享一次检索效果不好——开头没搜到（或搜偏了）内容，后面所有模型都在瞎猜。
// 现在每个模型发言前（含主席收口段）都独立检索、结果只注入该模型本段的提示词，互不影响：
// 某一段检索失败只降级该段（按记忆回答），不影响其他段；每段都广播 search 事件（带 speaker）
// 让 UI 能按模型如实告知。未开启联网搜索时返回空串（不检索、不广播）。
func searchForSpeaker(s *Session, m ModelConfig, cfg *AppConfig, hub *hub) string {
	if cfg == nil || !cfg.Settings.WebSearch {
		return ""
	}
	results, serr := webSearch(s.Question, 5)
	at := time.Now().Format("2006-01-02 15:04")
	if serr != nil {
		hub.publish("search", map[string]any{
			"ok": false, "speaker": m.ID, "name": m.Name, "message": serr.Error(),
		})
		return "\n\n---\n## 联网搜索\n本段发言前的联网检索失败（" + serr.Error() + "），本段基于模型记忆回答，无法核实强时效信息。\n"
	}
	hub.publish("search", map[string]any{
		"ok": true, "speaker": m.ID, "name": m.Name, "count": len(results),
	})
	return formatSearchBlock(results, s.Question, at)
}
