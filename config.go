package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AppConfig 对应 config.json（§8 示例结构）。
// 注意：模型条目里只允许出现 keyRef，明文 key 一律进 keys.dat（M4 起 DPAPI 加密）。
type AppConfig struct {
	Version  int         `json:"version"`
	Settings Settings    `json:"settings"`
	Models   []ModelConf `json:"models"`
}

type Settings struct {
	Mode             string `json:"mode"`             // relay | roundtable
	MaxRounds        int    `json:"maxRounds"`        // 讨论模式最大轮数（默认 5）；v1.3 起快速模式固定四段，不再读这个门控
	TurnOrder        string `json:"turnOrder"`        // 暂不生效（M1 接力恒串行）
	ContextStrategy  string `json:"contextStrategy"`  // 喂料档位：digest（默认，§3.2 定额四块）| full（旧全历史，可选回退）
	HistoryTurns     int    `json:"historyTurns"`     // 暂不生效
	IncludeReasoning bool   `json:"includeReasoning"` // 暂不生效
	Language         string `json:"language"`         // 模型发言语言：zh | en（进提示词）
	TimeoutSec       int    `json:"timeoutSec"`
	WebSearch        bool   `json:"webSearch"` // 联网搜索（v0.11.12）：开启后每场快速模式讨论按问题检索一次，结果注入各段发言
	Retries          int    `json:"retries"`   // 暂不生效

	// ---- 界面偏好（§9）：只影响展示层，引擎从不读取 ----
	// 全部落在 exe 同目录 config.json（绿色版：不写注册表、不写系统目录）。
	Theme            string `json:"theme"`            // dark | light
	UILang           string `json:"uiLang"`           // zh | en，界面语言；独立于 Language（后者是模型发言语言）
	Zoom             string `json:"zoom"`             // sm | md | lg，界面缩放
	SidebarCollapsed bool   `json:"sidebarCollapsed"` // 启动即折叠左侧栏
	SidebarWidth     int    `json:"sidebarWidth"`     // 侧栏宽度 px（160–480，默认 240；0 = 用默认）
	ModelWidth       int    `json:"modelWidth"`       // 模型面板宽度 px（360–1600；0 = 自适应撑满主区）
	AutoCheckUpdate  *bool  `json:"autoCheckUpdate"`  // nil = 老配置，视为开启；false = 用户主动关闭
}

// autoCheckEnabled 自动检查更新：老配置里没有该字段（nil）时视为开启。
func (s Settings) autoCheckEnabled() bool {
	return s.AutoCheckUpdate == nil || *s.AutoCheckUpdate
}

// boolPtr 用于区分「没设置」和「显式关掉」。
func boolPtr(b bool) *bool { return &b }

// ModelConf 是 config.json 里的一项（不含明文 key）。
type ModelConf struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Provider            string  `json:"provider"` // 标签：任意 OpenAI 兼容端点（用户自配），不做 anthropic/gemini 专用适配
	BaseURL             string  `json:"baseUrl"`
	Model               string  `json:"model"`
	KeyRef              string  `json:"keyRef"`
	Persona             string  `json:"persona"` // proposer | reviewer | synthesizer
	Temp                float64 `json:"temp"`    // -1 = 不发送 temperature
	ContextWindow       int     `json:"contextWindow"`
	MaxTokens           int     `json:"maxTokens"` // 单次发言最大输出 token；0 = 用引擎默认（8192）
	SupportsSystem      bool    `json:"supportsSystem"`
	SupportsTemperature bool    `json:"supportsTemperature"`
	HasReasoning        bool    `json:"hasReasoning"`
}

// configPath 配置文件在 exe 同目录（绿色版：不写系统目录）。
func configPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(filepath.Dir(exe), "config.json")
}

// defaultConfig 首次运行生成模板（§8：config.json 缺失时从内嵌模板生成）。
func defaultConfig() *AppConfig {
	return &AppConfig{
		Version: 1,
		Settings: Settings{
			Mode: "relay", MaxRounds: 5,
			TurnOrder: "serial", ContextStrategy: "digest", HistoryTurns: 0,
			IncludeReasoning: false, Language: "zh",
			TimeoutSec: 300, Retries: 2,
			Theme: "dark", UILang: "zh", Zoom: "md",
			AutoCheckUpdate: boolPtr(true),
		},
		Models: []ModelConf{
			{ID: "model-1", Name: "模型 1", Provider: "openai",
				BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat",
				KeyRef: "model-1", Persona: "proposer", Temp: 0.7,
				SupportsSystem: true, SupportsTemperature: true, HasReasoning: false},
			{ID: "model-2", Name: "模型 2", Provider: "openai",
				BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat",
				KeyRef: "model-2", Persona: "reviewer", Temp: 0.9,
				SupportsSystem: true, SupportsTemperature: true, HasReasoning: false},
			{ID: "model-3", Name: "模型 3", Provider: "openai",
				BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat",
				KeyRef: "model-3", Persona: "synthesizer", Temp: 0.5,
				SupportsSystem: true, SupportsTemperature: true, HasReasoning: false},
		},
	}
}

// loadConfig 读 config.json；缺失则生成默认模板并落盘（验收：关闭重开配置仍在）。
func loadConfig() (*AppConfig, error) {
	path := configPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg := defaultConfig()
			if err := saveConfig(cfg); err != nil {
				return nil, err
			}
			return cfg, nil
		}
		return nil, err
	}
	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	// 老配置缺界面偏好字段时按默认值兜底（向后兼容；不覆盖用户已选项）。
	if cfg.Settings.Theme == "" {
		cfg.Settings.Theme = "dark"
	}
	if cfg.Settings.UILang == "" {
		cfg.Settings.UILang = "zh"
	}
	if cfg.Settings.Zoom == "" {
		cfg.Settings.Zoom = "md"
	}
	return &cfg, nil
}

func saveConfig(cfg *AppConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(configPath(), data, 0o644)
}

// loadModelNames 读 config.json 的 id→显示名映射（导出标题用，P3）。
// 只读不落盘：导出是只读操作，文件缺失/损坏时返回空 map（标题回退内部 id）。
func loadModelNames() map[string]string {
	names := map[string]string{}
	data, err := os.ReadFile(configPath())
	if err != nil {
		return names
	}
	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return names
	}
	for _, m := range cfg.Models {
		names[m.ID] = m.Name
	}
	return names
}

// validateConfig 保存前 schema 校验（Codex 审核 P0）：malformed 请求体（如 `{}`）
// 不得把 config.json 写空。校验失败返回错误，调用方 400 不写盘。
// 宽松点：老配置缺字段按默认兜底（mode 空 = relay），只拒明显非法的值。
func validateConfig(cfg *AppConfig) error {
	if cfg.Version < 1 {
		return errors.New("version 必须 >= 1")
	}
	if cfg.Settings.Mode != "" && cfg.Settings.Mode != "relay" && cfg.Settings.Mode != "roundtable" {
		return errors.New("settings.mode 只能是 relay / roundtable")
	}
	if cfg.Settings.MaxRounds < 1 || cfg.Settings.MaxRounds > 20 {
		return errors.New("settings.maxRounds 超出范围（1–20）")
	}
	if cfg.Settings.TimeoutSec < 10 || cfg.Settings.TimeoutSec > 600 {
		return errors.New("settings.timeoutSec 超出范围（10–600）")
	}
	if cfg.Settings.SidebarWidth != 0 && (cfg.Settings.SidebarWidth < 160 || cfg.Settings.SidebarWidth > 480) {
		return errors.New("settings.sidebarWidth 超出范围（160–480，0 = 默认 240）")
	}
	if cfg.Settings.ModelWidth != 0 && (cfg.Settings.ModelWidth < 360 || cfg.Settings.ModelWidth > 1600) {
		return errors.New("settings.modelWidth 超出范围（360–1600，0 = 自适应）")
	}
	if cfg.Settings.ContextStrategy != "" &&
		cfg.Settings.ContextStrategy != "digest" && cfg.Settings.ContextStrategy != "full" {
		return errors.New("settings.contextStrategy 只能是 digest / full")
	}
	if len(cfg.Models) < 2 || len(cfg.Models) > 6 {
		return errors.New("models 必须是 2–6 个（产品层至少 3 个由 UI 把关）")
	}
	seen := map[string]bool{}
	for i, m := range cfg.Models {
		if m.ID == "" {
			return fmt.Errorf("models[%d].id 不能为空", i)
		}
		if seen[m.ID] {
			return fmt.Errorf("models[%d].id 重复：%s", i, m.ID)
		}
		seen[m.ID] = true
		if strings.TrimSpace(m.BaseURL) == "" {
			return fmt.Errorf("models[%d].baseUrl 不能为空", i)
		}
		if strings.TrimSpace(m.Model) == "" {
			return fmt.Errorf("models[%d].model 不能为空", i)
		}
		if m.MaxTokens != 0 && (m.MaxTokens < 256 || m.MaxTokens > 65536) {
			return fmt.Errorf("models[%d].maxTokens 超出范围（256–65536，0 = 用默认 8192）", i)
		}
	}
	return nil
}

// isLocalBaseURL：127.0.0.1 / localhost / ::1 豁免（本地网关复用是正当用法，§7.5）。
// 解析 host 精确比对，避免 http://localhost.evil.com 被前缀匹配误判为本地。
func isLocalBaseURL(u string) bool {
	u = strings.TrimSpace(u)
	if u == "" {
		return false
	}
	// 去 scheme
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	// 去 path
	if i := strings.Index(u, "/"); i >= 0 {
		u = u[:i]
	}
	// 去 port：仅当恰好一个冒号时截取（IPv4/hostname:port）；IPv6 含多冒号不截
	if strings.Count(u, ":") == 1 {
		u = u[:strings.LastIndex(u, ":")]
	}
	host := strings.ToLower(u)
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// detectDuplicateBaseURLs：同 baseUrl 且同上游即报警（§7.4 决策 8：v0.4 改为
// 同 baseUrl 且同上游，本地地址豁免）。返回收到告警的 baseUrl 列表（已去尾斜杠归一）。
func detectDuplicateBaseURLs(models []ModelConf) []string {
	counts := map[string]int{}
	for _, m := range models {
		u := strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
		if u == "" || isLocalBaseURL(u) {
			continue
		}
		counts[u]++
	}
	var dups []string
	for u, n := range counts {
		if n >= 2 {
			dups = append(dups, u)
		}
	}
	sort.Strings(dups)
	return dups
}
