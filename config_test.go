package main

import "testing"

// v0.11.2：侧栏宽度 settings.sidebarWidth 校验（160–480，0 = 默认 240）。
func TestValidateConfigSidebarWidth(t *testing.T) {
	base := func() *AppConfig {
		return &AppConfig{
			Version:  1,
			Settings: Settings{Mode: "relay", MaxRounds: 5, TimeoutSec: 300, SidebarWidth: 240},
			Models: []ModelConf{
				{ID: "model-1", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
				{ID: "model-2", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
			},
		}
	}
	cases := []struct {
		name string
		w    int
		ok   bool
	}{
		{"default 240", 240, true},
		{"zero means default", 0, true},
		{"min 160", 160, true},
		{"max 480", 480, true},
		{"below min 159", 159, false},
		{"above max 481", 481, false},
		{"negative", -1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := base()
			cfg.Settings.SidebarWidth = c.w
			err := validateConfig(cfg)
			if (err == nil) != c.ok {
				t.Fatalf("sidebarWidth=%d err=%v want ok=%v", c.w, err, c.ok)
			}
		})
	}
}

// v0.11.3：模型面板宽度 settings.modelWidth 校验（360–1600，0 = 自适应撑满主区）。
func TestValidateConfigModelWidth(t *testing.T) {
	base := func() *AppConfig {
		return &AppConfig{
			Version:  1,
			Settings: Settings{Mode: "relay", MaxRounds: 5, TimeoutSec: 300},
			Models: []ModelConf{
				{ID: "model-1", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
				{ID: "model-2", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
			},
		}
	}
	cases := []struct {
		name string
		w    int
		ok   bool
	}{
		{"zero means auto fill", 0, true},
		{"min 360", 360, true},
		{"max 1600", 1600, true},
		{"mid 720", 720, true},
		{"below min 359", 359, false},
		{"above max 1601", 1601, false},
		{"negative", -1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := base()
			cfg.Settings.ModelWidth = c.w
			err := validateConfig(cfg)
			if (err == nil) != c.ok {
				t.Fatalf("modelWidth=%d err=%v want ok=%v", c.w, err, c.ok)
			}
		})
	}
}
