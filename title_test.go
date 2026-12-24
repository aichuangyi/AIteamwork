package main

// v0.11.13 侧栏短标题 + 每模型独立检索：清洗/兜底/开关行为单测。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestMain 关闭短标题生成：generateShortTitle 会额外调用一次模型（第一个模型），
// 干扰按「调用次数 / 响应顺序」断言的 stub 测试；短标题本身的单测直接调纯函数。
func TestMain(m *testing.M) {
	titleGenFn = nil
	os.Exit(m.Run())
}

func TestCleanShortTitle(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"大连新开温泉推荐", "大连新开温泉推荐"},
		{"「大连新开温泉推荐」", "大连新开温泉推荐"},
		{"**标题：大连新开温泉推荐**", "大连新开温泉推荐"},
		{"短标题：大连新开温泉推荐", "大连新开温泉推荐"},
		{"大连新开温泉推荐。\n\n说明：这里还有第二行", "大连新开温泉推荐"},
		{"Title: 大连温泉推荐", "大连温泉推荐"},
		{"", ""},
	}
	for _, c := range cases {
		if got := cleanShortTitle(c.in); got != c.want {
			t.Errorf("cleanShortTitle(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// 超长一律截到 shortTitleMaxRunes 个字符（含结尾省略号）
	long := strings.Repeat("温", 40)
	got := cleanShortTitle(long)
	if n := utf8.RuneCountInString(got); n != shortTitleMaxRunes {
		t.Errorf("超长标题应截断到 %d 字符，实际 %d：%q", shortTitleMaxRunes, n, got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("超长标题截断后应以省略号结尾：%q", got)
	}
}

func TestFallbackShortTitle(t *testing.T) {
	if got := fallbackShortTitle("  大连  市内\n一年内新开业的大型温泉  "); got != "大连 市内 一年内新开业的大型…" {
		t.Errorf("fallbackShortTitle 应折叠空白并按字符截断，got %q", got)
	}
	if got := fallbackShortTitle("短问题"); got != "短问题" {
		t.Errorf("未超长的问题不应改动：%q", got)
	}
}

func TestSearchForSpeakerDisabled(t *testing.T) {
	globalHub.resetLog()
	cfg := defaultConfig()
	cfg.Settings.WebSearch = false
	s := &Session{Question: "任意问题"}
	m := ModelConfig{ID: "m1", Name: "模型一"}
	if block := searchForSpeaker(s, m, cfg, globalHub); block != "" {
		t.Fatalf("未开启联网搜索时不应注入检索块：%q", block)
	}
	globalHub.mu.Lock()
	log := append([]Event{}, globalHub.log...)
	globalHub.mu.Unlock()
	for _, e := range log {
		if e.Type == "search" {
			t.Fatalf("未开启联网搜索时不应广播 search 事件：%+v", e)
		}
	}
}

func TestGenerateShortTitleWritesMeta(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okSSE(w, "**标题：大连新开温泉推荐**")
	}))
	defer srv.Close()
	dir := t.TempDir()
	globalHub.resetLog()
	s := &Session{ID: "sid1", Dir: dir, Question: "大连市内一年内新开业的大型温泉有哪些？",
		Models: []ModelConfig{{ID: "a", Name: "A", BaseURL: srv.URL, Model: "a-x", APIKey: "k"}}}
	generateShortTitle(s, defaultConfig())
	if got := asString(readMeta(dir)["shortTitle"]); got != "大连新开温泉推荐" {
		t.Fatalf("短标题应清洗后落 meta.shortTitle，got %q", got)
	}
	found := false
	globalHub.mu.Lock()
	for _, e := range globalHub.log {
		if e.Type == "title" {
			found = true
		}
	}
	globalHub.mu.Unlock()
	if !found {
		t.Fatal("短标题生成后应广播 title 事件（侧栏实时更新）")
	}
}

func TestGenerateShortTitleFallsBack(t *testing.T) {
	dir := t.TempDir()
	s := &Session{ID: "sid2", Dir: dir, Question: "大连市内一年内新开业的大型温泉有哪些？",
		Models: []ModelConfig{{ID: "a", Name: "A"}}} // 无 APIKey → 不调模型
	generateShortTitle(s, defaultConfig())
	if got := asString(readMeta(dir)["shortTitle"]); got != "大连市内一年内新开业的大型温泉…" {
		t.Fatalf("模型不可用时应回退为问题截断，got %q", got)
	}
}
