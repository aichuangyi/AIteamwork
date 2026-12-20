package main

// v0.11.0 用户实测反馈：快速模式不该有「第 2 轮」。
// 回归锚点：runRelay 只发 1 个 round_start（round=1, relay=true）和 1 个 round_end（round=1, relay=true），
// 主席收口不再发 round=2 的任何 round_start/round_end；黑板锚点仍保留 round=2（机读契约另行断言）。

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRelayNoSecondRoundEvents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okSSE(w, "## 最终答案\n结论\n\n## 我改了什么看法\n无\n\n"+
			"## 少数派保留意见\n无\n\n## 前提与风险\n无\n\n## 逐条处置\n无\n")
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20
	globalHub.resetLog()
	s, err := startRelay(cfg, relayTestModels(srv.URL), "快速模式单轮验收问题")
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, s)

	globalHub.mu.Lock()
	log := append([]Event{}, globalHub.log...)
	globalHub.mu.Unlock()

	starts, ends, finals := 0, 0, 0
	for _, e := range log {
		m, _ := e.Data.(map[string]any)
		switch e.Type {
		case "round_start":
			starts++
			if r, _ := m["round"].(int); r != 1 {
				t.Fatalf("round_start 只应有 round=1，出现 round=%v", m["round"])
			}
			if m["relay"] != true {
				t.Fatalf("快速模式 round_start 应带 relay=true: %+v", m)
			}
		case "round_end":
			ends++
			if r, _ := m["round"].(int); r != 1 {
				t.Fatalf("round_end 只应有 round=1，出现 round=%v", m["round"])
			}
			if m["relay"] != true {
				t.Fatalf("快速模式 round_end 应带 relay=true: %+v", m)
			}
		case "final":
			finals++
		}
	}
	if starts != 1 || ends != 1 {
		t.Fatalf("round_start=%d round_end=%d，want 1/1（快速模式一轮结束）", starts, ends)
	}
	if finals != 1 {
		t.Fatalf("final 事件出现 %d 次，want 1（第一个模型总结收口）", finals)
	}
}
