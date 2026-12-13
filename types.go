package main

import "context"

// §7.4 关键接口契约（写代码必须对上）。

type Capabilities struct {
	SupportsSystem      bool `json:"supportsSystem"`
	SupportsTemperature bool `json:"supportsTemperature"`
	HasReasoning        bool `json:"hasReasoning"`
}

type ModelConfig struct {
	ID            string
	Name          string
	Provider      string
	BaseURL       string
	Model         string
	APIKey        string // 运行期由 keyRef → keys.dat 填充，绝不从 config.json 读
	Persona       string
	Temp          float64
	ContextWindow int
	PriceIn       float64
	PriceOut      float64
	Caps          Capabilities
}

type Message struct {
	Role    string
	Content string
}

type ChatRequest struct {
	System    string
	Messages  []Message
	MaxTokens int
}

type Delta struct {
	Text      string
	Reasoning string
	Done      bool
}

type Usage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	TotalTokens      int `json:"totalTokens"`
}

type Result struct {
	Text         string
	Reasoning    string
	FinishReason string
	Usage        Usage
}

// ChatAdapter 流式接口；M1 只有 openai 实现。
type ChatAdapter interface {
	Stream(ctx context.Context, req ChatRequest, cfg ModelConfig, onDelta func(Delta)) (Result, error)
}
