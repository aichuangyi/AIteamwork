package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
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
		Index int `json:"index"`
		Delta struct {
			Content     string `json:"content"`
			Reasoning  string `json:"reasoning_content"` // DeepSeek-R1 / o 系列思考内容
			Reasoning_ string `json:"reasoning"`         // 兼容部分中转写法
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
		// 单次发言超时（settings.timeoutSec 由调用方包一层整体超时更稳，这里兜底）
		Timeout: 5 * time.Minute,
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
		text       strings.Builder
		reasoning  strings.Builder
		finish     string
		usage      Usage
		gotUsage   bool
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
				TotalTokens:     chunk.Usage.TotalTokens,
			}
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Reasoning != "" || ch.Delta.Reasoning_ != "" {
				r := ch.Delta.Reasoning
				if r == "" {
					r = ch.Delta.Reasoning_
				}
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
		return Result{Text: text.String(), Reasoning: reasoning.String()}, err
	}
	if !gotUsage || usage.TotalTokens == 0 {
		// 老端点不给 usage：按字符粗估（中文约 1.5 字/token），仅供费用条显示
		usage = Usage{
			PromptTokens:     estimateTokens(len(req.System) + messageLen(req.Messages)),
			CompletionTokens: estimateTokens(text.Len() + reasoning.Len()),
		}
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return Result{Text: text.String(), Reasoning: reasoning.String(), FinishReason: finish, Usage: usage}, nil
}

// estimateTokens 粗估 token 数（厂商 usage 不可得时的兜底）。
func estimateTokens(chars int) int {
	if chars <= 0 {
		return 0
	}
	return chars / 2
}

func messageLen(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content)
	}
	return n
}
