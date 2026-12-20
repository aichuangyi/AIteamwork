package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// adapter_openai.go：OpenAI 兼容流式 Adapter（§7.4 契约）。
// DeepSeek、Kimi、Qwen、GLM、OpenRouter、自建网关全部走这条：
// 只差 baseUrl + model 两个配置项，无需代码分支（§7.5）。
// Claude / Gemini 特例在 M4 各自成文件，不塞进本文件。

// newAdapter 按 provider 分派；M1 只有 openai，其余返回 nil（调用方报错提示 M4）。
func newAdapter(provider string) ChatAdapter {
	switch provider {
	case "openai", "":
		return &openaiAdapter{}
	default:
		return nil // anthropic / gemini：M4
	}
}

type openaiAdapter struct{}

// openaiChunk 兼容 OpenAI / DeepSeek 流式帧结构（字段宽松解析）。
type openaiChunk struct {
	Choices []struct {
		Delta struct {
			Index        int    `json:"index"`
			Content      string `json:"content"`
			Reasoning    string `json:"reasoning_content"` // DeepSeek-R1 / o 系列思考内容
			Reasoning_   string `json:"reasoning"`         // 兼容部分中转写法
			ReasoningTxt string `json:"reasoning_text"`    // agnes-ai 等中转写法
			Thinking     string `json:"thinking"`          // 部分网关把思考内容放这里
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func (a *openaiAdapter) Stream(ctx context.Context, req ChatRequest, cfg ModelConfig, onDelta func(Delta)) (Result, error) {
	// 拼 messages：system 走独立 system 消息（能力位不支持则并入首条 user）。
	msgs := make([]map[string]any, 0, len(req.Messages)+1)
	if req.System != "" && cfg.Caps.SupportsSystem {
		msgs = append(msgs, map[string]any{"role": "system", "content": req.System})
	}
	for _, m := range req.Messages {
		msgs = append(msgs, map[string]any{"role": m.Role, "content": m.Content})
	}
	if req.System != "" && !cfg.Caps.SupportsSystem && len(msgs) > 0 {
		first := msgs[0]
		first["content"] = req.System + "\n\n" + first["content"].(string)
	}

	body := map[string]any{
		"model":  cfg.Model,
		"stream": true,
		// 末帧带 usage（OpenAI 较新端点；老端点忽略该字段，无损失）。
		"stream_options": map[string]any{"include_usage": true},
	}
	if cfg.Temp >= 0 && cfg.Caps.SupportsTemperature {
		body["temperature"] = cfg.Temp
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Result{}, err
	}
	// messages 单独序列化注入，避免 map 排序差异
	payload := raw
	{
		var full map[string]any
		if err := json.Unmarshal(payload, &full); err == nil {
			full["messages"] = msgs
			payload, err = json.Marshal(full)
			if err != nil {
				return Result{}, err
			}
		}
	}

	url := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	// key 只在 header，绝不进 URL / 日志（§8 掩码规则由调用方负责）
	if cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}

	client := &http.Client{
		// pi 审核 P3：不设固定 Timeout——请求已绑 speakCtx（http.NewRequestWithContext），
		// 整体超时由调用方 context 驱动。固定 5min 可能在 speakCtx 截止前提前触发，
		// 把「客户端超时」当普通错误重试，掩盖真实预算耗尽。
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// 错误体不回显 key（key 在 header 里，body 是服务端文本；再掩码一次双保险）
		buf, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Result{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, maskKey(string(buf)))
	}

	var (
		text      strings.Builder
		reasoning strings.Builder
		finish    string
		usage     Usage
		gotUsage  bool
	)
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024) // 长 reasoning 帧不截断
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return Result{Text: text.String(), Reasoning: reasoning.String(), FinishReason: "cancelled"}, ctx.Err()
		default:
		}
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk openaiChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue // 单帧坏不中断整流
		}
		if chunk.Usage != nil {
			gotUsage = true
			usage = Usage{
				PromptTokens:     chunk.Usage.PromptTokens,
				CompletionTokens: chunk.Usage.CompletionTokens,
				TotalTokens:      chunk.Usage.TotalTokens,
			}
		}
		for _, ch := range chunk.Choices {
			r := firstNonEmpty(ch.Delta.Reasoning, ch.Delta.Reasoning_, ch.Delta.ReasoningTxt, ch.Delta.Thinking)
			if r != "" {
				reasoning.WriteString(r)
				onDelta(Delta{Reasoning: r})
			}
			if ch.Delta.Content != "" {
				text.WriteString(ch.Delta.Content)
				onDelta(Delta{Text: ch.Delta.Content})
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finish = *ch.FinishReason
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return Result{Text: text.String(), Reasoning: reasoning.String(), Truncated: true}, err
	}
	if !gotUsage || usage.TotalTokens == 0 {
		// 老端点不给 usage：按字符粗估（CJK 约 1 字/token、西文约 4 字符/token），仅供费用条显示
		usage = Usage{
			PromptTokens:     estimateTokens(req.System + messageText(req.Messages)),
			CompletionTokens: estimateTokens(text.String() + reasoning.String()),
			Estimated:        true,
		}
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return Result{Text: text.String(), Reasoning: reasoning.String(), FinishReason: finish, Usage: usage}, nil
}

// estimateTokens 粗估 token 数（厂商 usage 不可得时的兜底，仅供费用条显示）。
// 中英加权：CJK 按约 1 字 ≈ 1 token，西文按约 4 字符 ≈ 1 token。
func estimateTokens(s string) int {
	cjk, other := 0, 0
	for _, r := range s {
		if isCJKRune(r) {
			cjk++
		} else {
			other++
		}
	}
	return cjk + other/4
}

// isCJKRune 判断是否 CJK 文字或全角字符（token 估算按 1 字/token 计）。
func isCJKRune(r rune) bool {
	switch {
	case r >= 0x4E00 && r <= 0x9FFF: // CJK 统一表意文字
		return true
	case r >= 0x3400 && r <= 0x4DBF: // CJK 扩展 A
		return true
	case r >= 0x3000 && r <= 0x303F: // CJK 标点
		return true
	case r >= 0xFF00 && r <= 0xFFEF: // 全角字符
		return true
	}
	return false
}

func messageText(msgs []Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Content)
	}
	return b.String()
}

// listOpenAIModels 拉取 OpenAI 兼容 /models 清单（「模型」面板的「拉取清单」用）。
// 同一 baseUrl 只差后缀（§7.5）；非 200 时把响应体前若干字符带出来便于排错。
func listOpenAIModels(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	url := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("拉取失败（HTTP %d）：%s", resp.StatusCode, truncateForErr(body, 200))
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("清单解析失败：%v", err)
	}
	seen := make(map[string]bool, len(out.Data))
	list := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		list = append(list, id)
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("清单为空：该端点未返回 /models 数据")
	}
	sort.Strings(list)
	return list, nil
}

// firstNonEmpty 依次取第一个非空字符串（思考字段兼容多种中转写法）。
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// truncateForErr 截断响应体用于错误提示（按 rune 截，避免切开中文）。
func truncateForErr(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
