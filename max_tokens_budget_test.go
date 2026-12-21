package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// v0.11.4：speakMaxTokens 取值规则——模型配置了 MaxTokens（>0）用模型值，0 用引擎默认。
func TestSpeakMaxTokensBudget(t *testing.T) {
	if got := speakMaxTokens(ModelConfig{}); got != defaultSpeakMaxTokens {
		t.Fatalf("MaxTokens=0 must use default %d, got %d", defaultSpeakMaxTokens, got)
	}
	if got := speakMaxTokens(ModelConfig{MaxTokens: 12345}); got != 12345 {
		t.Fatalf("MaxTokens=12345 must pass through, got %d", got)
	}
	if got := speakMaxTokens(ModelConfig{MaxTokens: -5}); got != defaultSpeakMaxTokens {
		t.Fatalf("MaxTokens<0 must fall back to default %d, got %d", defaultSpeakMaxTokens, got)
	}
	if defaultSpeakMaxTokens < 8192 {
		t.Fatalf("default budget must be raised from the old 4096, got %d", defaultSpeakMaxTokens)
	}
}

// v0.11.4：validateConfig 对 models[].maxTokens 做范围校验（0 = 用默认，放行）。
func TestValidateConfigMaxTokensRange(t *testing.T) {
	mk := func(mt int) *AppConfig {
		cfg := defaultConfig()
		cfg.Models[0].MaxTokens = mt
		return cfg
	}
	if err := validateConfig(mk(0)); err != nil {
		t.Fatalf("maxTokens=0 must be accepted (use engine default), got %v", err)
	}
	if err := validateConfig(mk(256)); err != nil {
		t.Fatalf("maxTokens=256 (lower bound) must be accepted, got %v", err)
	}
	if err := validateConfig(mk(65536)); err != nil {
		t.Fatalf("maxTokens=65536 (upper bound) must be accepted, got %v", err)
	}
	if err := validateConfig(mk(255)); err == nil {
		t.Fatal("maxTokens=255 (below lower bound) must be rejected")
	}
	if err := validateConfig(mk(65537)); err == nil {
		t.Fatal("maxTokens=65537 (above upper bound) must be rejected")
	}
}

// v0.11.4：思考内容占满 max_tokens 预算（只有 reasoning、没有正文）时，
// 不再同预算盲目重试：第一次尝试即 break，错误信息给出可操作提示。
func TestThinkingFilledBudgetBreaksWithoutRetry(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model == "ok-x" {
			okSSE(w, "speech-ok")
			return
		}
		atomic.AddInt32(&attempts, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		// 只发思考、不发正文：思考吃满预算的典型形态
		raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
			"index": 0, "delta": map[string]any{"reasoning_content": "think...think..."}, "finish_reason": nil,
		}}})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		raw, _ = json.Marshal(map[string]any{"choices": []map[string]any{{
			"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
		}}})
		fmt.Fprintf(w, "data: %s\n\n", raw)
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	m := ModelConfig{
		ID: "model-think", Name: "model-think", Persona: "proposer", Provider: "openai",
		BaseURL: srv.URL, Model: "think-x", APIKey: "k", MaxTokens: 4096,
		Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true},
	}
	// relay 模式要求至少 2 个模型：配一个正常模型走通会话，聚焦断言思考型模型的行为
	okModel := ModelConfig{
		ID: "model-ok", Name: "model-ok", Persona: "responder", Provider: "openai",
		BaseURL: srv.URL, Model: "ok-x", APIKey: "k",
		Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true},
	}
	s, err := startSession(cfg, []ModelConfig{m, okModel}, "thinking budget?", "relay")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 30*time.Second) {
		t.Fatalf("status=%q", s.Status)
	}

	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("thinking-filled budget must break on first attempt (no blind retry), got %d attempts", got)
	}

	evs := drainEvents(globalHub, 300*time.Millisecond)
	if n := countEvents(evs, "retry"); n != 0 {
		t.Fatalf("must not emit retry for thinking-filled budget, got %d", n)
	}
	errs := 0
	msg := ""
	for _, e := range evs {
		if e.Type != "error" {
			continue
		}
		errs++
		raw, _ := json.Marshal(e.Data)
		var d struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &d)
		msg = d.Message
	}
	if errs == 0 {
		t.Fatal("expect an error event for the failed speech")
	}
	if !strings.Contains(msg, "思考内容占满 token 预算") || !strings.Contains(msg, "4096") {
		t.Fatalf("error message must be actionable (mention budget and max_tokens), got %q", msg)
	}
	if got := eventSpeakers(evs, "absent"); len(got) != 1 || got[0] != "model-think" {
		t.Fatalf("expected exactly one absent for model-think, got %v", got)
	}
}
