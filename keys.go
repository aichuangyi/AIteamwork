package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// keys.dat：keyRef → 明文 key 的映射文件。
// M1 阶段为明文 JSON（本地单用户工具，先跑通链路）；
// M4 用 DPAPI 整体加密落盘，接口保持 LoadKeys/SaveKeys 不变。

var (
	keysMu   sync.RWMutex
	keysData = map[string]string{}
	keysPath string
)

func keysFilePath() string {
	if keysPath != "" {
		return keysPath
	}
	exe, err := os.Executable()
	if err != nil {
		keysPath = "keys.dat"
		return keysPath
	}
	keysPath = filepath.Join(filepath.Dir(exe), "keys.dat")
	return keysPath
}

// loadKeys 读 keys.dat；缺失返回空表（用户尚未填 key）。
func loadKeys() error {
	data, err := os.ReadFile(keysFilePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	keysMu.Lock()
	defer keysMu.Unlock()
	return json.Unmarshal(data, &keysData)
}

// saveKeys 写 keys.dat（原子替换，避免写坏）。
func saveKeys() error {
	keysMu.RLock()
	defer keysMu.RUnlock()
	data, err := json.MarshalIndent(keysData, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := keysFilePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, keysFilePath())
}

// fillAPIKeys 把 keyRef 解析成运行期 APIKey（§7.4 契约：
// ModelConfig.APIKey 只在运行期由 keys.dat 填充，绝不从 config.json 读）。
func fillAPIKeys(models []ModelConf) []ModelConfig {
	out := make([]ModelConfig, 0, len(models))
	for _, m := range models {
		cfg := ModelConfig{
			ID: m.ID, Name: m.Name, Provider: m.Provider,
			BaseURL: m.BaseURL, Model: m.Model,
			Persona: m.Persona, Temp: m.Temp,
			ContextWindow: m.ContextWindow,
			PriceIn:       m.PriceIn, PriceOut: m.PriceOut,
			Caps: Capabilities{
				SupportsSystem:      m.SupportsSystem,
				SupportsTemperature: m.SupportsTemperature,
				HasReasoning:        m.HasReasoning,
			},
		}
		keysMu.RLock()
		cfg.APIKey = keysData[m.KeyRef]
		keysMu.RUnlock()
		out = append(out, cfg)
	}
	return out
}

// maskKey 错误信息/日志用：只留后 4 位（§8：不回传明文）。
func maskKey(k string) string {
	if len(k) <= 4 {
		return "****"
	}
	return "****" + k[len(k)-4:]
}
