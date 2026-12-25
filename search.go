package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SearchResult 一条联网检索结果（v0.11.12 联网搜索）。
type SearchResult struct {
	Title   string
	URL     string
	Snippet string
}

// searchBackend 一个网页检索后端（v0.11.14 多后端）。
type searchBackend struct {
	name   string
	search func(query string, maxResults int) ([]SearchResult, error)
}

// searchBackends 检索后端顺序（包级变量，单测可替换）。
// 360 搜索在前：国内网络可直连（实测 ~1s 返回相关结果）；用户 v0.11.13 实测
// 「My search failed」的根因就是旧版唯一后端 DuckDuckGo HTML 在国内 12s 超时
// （curl 实测 15s、0 字节）。DDG 作为海外网络回退。
var searchBackends = []searchBackend{
	{"360搜索", soSearch},
	{"DuckDuckGo", ddgSearch},
}

// searchUA 浏览器级 UA：国内搜索引擎对非浏览器 UA 直接给验证码页（实测百度/搜狗）。
const searchUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"

// webSearch 免费网页检索入口：按顺序尝试各后端，任一成功即返回；全部失败才报错
// （调用方降级为「按记忆回答」）。无需 API Key（绿色版零配置）。
// 检索范围仅限公开网页；结果仅供模型参考，引擎不做内容真实性背书。
func webSearch(query string, maxResults int) ([]SearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("检索词为空")
	}
	if maxResults <= 0 || maxResults > 10 {
		maxResults = 5
	}
	var errs []string
	for _, b := range searchBackends {
		results, err := b.search(query, maxResults)
		if err == nil && len(results) > 0 {
			return results, nil
		}
		if err == nil {
			err = fmt.Errorf("未解析到结果")
		}
		errs = append(errs, b.name+"："+err.Error())
	}
	return nil, fmt.Errorf("全部检索后端失败（%s）", strings.Join(errs, "；"))
}

// fetchSearchHTML GET 一个检索页（带浏览器 UA / Accept-Language），返回 HTML 正文。
func fetchSearchHTML(rawURL string, limitBytes int64, timeout time.Duration) (string, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", searchUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("检索请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("检索服务返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limitBytes))
	if err != nil {
		return "", fmt.Errorf("检索响应读取失败: %v", err)
	}
	return string(body), nil
}

// soSearch 360 搜索（www.so.com，国内可直连）。
func soSearch(query string, maxResults int) ([]SearchResult, error) {
	html, err := fetchSearchHTML("https://www.so.com/s?q="+url.QueryEscape(query), 2<<20, 12*time.Second)
	if err != nil {
		return nil, err
	}
	return parseSoResults(html, maxResults)
}

// ddgSearch DuckDuckGo HTML 版（海外网络回退；国内网络通常连不上）。
func ddgSearch(query string, maxResults int) ([]SearchResult, error) {
	// DDG HTML 版要求带 UA（否则 202/空页）
	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "https://html.duckduckgo.com/html/?q="+url.QueryEscape(query), nil)
	if err != nil {
		return nil, err
	}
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
	// 360 搜索（v0.11.14）：结果标题在 <h3 class="res-title"><a data-mdurl=真实URL href=跳转>标题</a></h3>，
	// 摘要在随后的 <span class="res-list-summary"> 或 <p class="res-desc"> 里（不同卡片类型不一样）。
	soTitleRe   = regexp.MustCompile(`(?s)<h3[^>]*class="[^"]*res-title[^"]*"[^>]*>\s*<a\s+([^>]*)>(.*?)</a>\s*</h3>`)
	soMDURLRe   = regexp.MustCompile(`data-mdurl="([^"]+)"`)
	soHrefRe    = regexp.MustCompile(`href="([^"]+)"`)
	soSummaryRe = regexp.MustCompile(`(?s)class="[^"]*res-list-summary[^"]*"[^>]*>(.*?)</span>`)
	soDescRe    = regexp.MustCompile(`(?s)<p[^>]*class="[^"]*res-desc[^"]*"[^>]*>(.*?)</p>`)
)

// parseSoResults 从 360 搜索页抽取结果列表（解真实 URL、清洗标签与实体、按 URL 去重）。
func parseSoResults(html string, maxResults int) ([]SearchResult, error) {
	locs := soTitleRe.FindAllStringSubmatchIndex(html, -1)
	if len(locs) == 0 {
		return nil, fmt.Errorf("检索页未解析到结果（可能被反爬拦截）")
	}
	seen := map[string]bool{}
	results := make([]SearchResult, 0, maxResults)
	for i, loc := range locs {
		if len(results) >= maxResults {
			break
		}
		attrs := html[loc[2]:loc[3]]
		title := cleanHTMLText(html[loc[4]:loc[5]])
		link := ""
		if m := soMDURLRe.FindStringSubmatch(attrs); m != nil {
			link = htmlUnescape(m[1])
		} else if m := soHrefRe.FindStringSubmatch(attrs); m != nil {
			link = htmlUnescape(m[1])
		}
		if title == "" || link == "" || seen[link] {
			continue
		}
		seen[link] = true
		// 摘要只在本条标题到下一个标题之间找，避免抄到下一条的内容
		end := len(html)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		rest := html[loc[1]:end]
		snippet := ""
		if m := soSummaryRe.FindStringSubmatch(rest); m != nil {
			snippet = cleanHTMLText(m[1])
		} else if m := soDescRe.FindStringSubmatch(rest); m != nil {
			snippet = cleanHTMLText(m[1])
		}
		results = append(results, SearchResult{
			Title:   title,
			URL:     strings.TrimSpace(link),
			Snippet: truncateRunes(snippet, 320),
		})
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("检索结果去重后为空")
	}
	return results, nil
}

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
		rawURL := htmlUnescape(m[1])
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
			Title:   cleanHTMLText(m[2]),
			URL:     strings.TrimSpace(rawURL),
			Snippet: cleanHTMLText(m[3]),
		})
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("检索结果去重后为空")
	}
	return results, nil
}

// cleanHTMLText 去标签 + 解 HTML 实体 + 折叠空白。
func cleanHTMLText(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	s = htmlUnescape(s)
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

// 常用命名实体 + 数字实体（360 结果页里有 &amp; &#0183; 等）。
var (
	htmlEntityReplacer = strings.NewReplacer(
		"&nbsp;", " ", "&ensp;", " ", "&emsp;", " ", "&thinsp;", " ",
		"&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&#39;", "'",
		"&hellip;", "…", "&mdash;", "—", "&ndash;", "–", "&middot;", "·",
	)
	htmlNumEntityRe = regexp.MustCompile(`&#(x?[0-9a-fA-F]+);`)
)

// htmlUnescape 解 HTML 实体（命名实体 + &#123; / &#x1F; 数字实体）。
func htmlUnescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	s = htmlEntityReplacer.Replace(s)
	return htmlNumEntityRe.ReplaceAllStringFunc(s, func(m string) string {
		body := strings.TrimSuffix(strings.TrimPrefix(m, "&#"), ";")
		base := 10
		if strings.HasPrefix(body, "x") || strings.HasPrefix(body, "X") {
			base = 16
			body = body[1:]
		}
		n, err := strconv.ParseInt(body, base, 32)
		if err != nil || n <= 0 {
			return m
		}
		return string(rune(n))
	})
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

// v0.11.14 说明：模型不得把引擎的检索降级提示当成自己的「我搜索失败」——
// 提示词里明确这是引擎侧检索，模型只需按检索块作答或如实说明结果不足。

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
		return "\n\n---\n## 联网搜索\n引擎在你发言前尝试联网检索但失败了（" + serr.Error() + "）。这是引擎侧的检索，不是你的失败；本段请基于你已有的知识回答，并明确说明无法核实时效性信息。\n"
	}
	hub.publish("search", map[string]any{
		"ok": true, "speaker": m.ID, "name": m.Name, "count": len(results),
	})
	return formatSearchBlock(results, s.Question, at)
}
