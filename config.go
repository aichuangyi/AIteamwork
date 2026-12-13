package main

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	MaxRounds        int    `json:"maxRounds"`        // 修订轮门槛：EnableRevision 开启且 MaxRounds>=2 才跑第 2 轮（默认 5）
	EnableRevision   bool   `json:"enableRevision"`   // 接力第 2 轮修订（可配）
	TurnOrder        string `json:"turnOrder"`        // 暂不生效（M1 接力恒串行）
	ContextStrategy  string `json:"contextStrategy"`  // 暂不生效（M1 接力恒 full）
	HistoryTurns     int    `json:"historyTurns"`     // 暂不生效
	IncludeReasoning bool   `json:"includeReasoning"` // 暂不生效
	Language         string `json:"language"`
	TimeoutSec       int    `json:"timeoutSec"`
	Retries          int    `json:"retries"` // 暂不生效
}

// ModelConf 是 config.json 里的一项（不含明文 key）。
type ModelConf struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Provider            string  `json:"provider"` // openai | anthropic | gemini
	BaseURL             string  `json:"baseUrl"`
	Model               string  `json:"model"`
	KeyRef              string  `json:"keyRef"`
	Persona             string  `json:"persona"` // proposer | reviewer | synthesizer
	Temp                float64 `json:"temp"`    // -1 = 不发送 temperature
	ContextWindow       int     `json:"contextWindow"`
	PriceIn             float64 `json:"priceIn"` // 元/百万 token，0 = 不计费
	PriceOut            float64 `json:"priceOut"`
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
			Mode: "relay", MaxRounds: 5, EnableRevision: true,
			TurnOrder: "serial", ContextStrategy: "full", HistoryTurns: 0,
			IncludeReasoning: false, Language: "zh",
			TimeoutSec: 120, Retries: 2,
		},
		Models: []ModelConf{
			{ID: "model-1", Name: "提案者", Provider: "openai",
				BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat",
				KeyRef: "model-1", Persona: "proposer", Temp: 0.7,
				ContextWindow: 64000, PriceIn: 2, PriceOut: 8,
				SupportsSystem: true, SupportsTemperature: true, HasReasoning: false},
			{ID: "model-2", Name: "审查者", Provider: "openai",
				BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat",
				KeyRef: "model-2", Persona: "reviewer", Temp: 0.9,
				ContextWindow: 64000, PriceIn: 2, PriceOut: 8,
				SupportsSystem: true, SupportsTemperature: true, HasReasoning: false},
			{ID: "model-3", Name: "综合者", Provider: "openai",
				BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat",
				KeyRef: "model-3", Persona: "synthesizer", Temp: 0.5,
				ContextWindow: 64000, PriceIn: 2, PriceOut: 8,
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
