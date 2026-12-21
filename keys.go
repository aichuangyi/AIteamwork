package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// keys.dat：keyRef → 明文 key 的映射文件。
// M4 起 DPAPI 整体加密落盘（绑定当前 Windows 用户，§8）；接口保持
// loadKeys/saveKeys 不变。兼容迁移：M1–M3 的明文 keys.dat 首字节为 '{'，
// 解密失败时按明文解析一次并立即重新加密。
// 安全口径：不写日志、不进导出文件、错误信息对 key 掩码（只留后 4 位）。

var (
	keysMu   sync.RWMutex
	keysData = map[string]string{}
	keysPath string
	// keysLoadErr：启动加载失败（换用户/换机器解密失败）时保留，
	// GET /api/config 上报 keysError，UI 提示「需重新填写 API Key」。
	keysLoadErr error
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

// setKeysPathForTest：测试注入 keys.dat 路径（生产不调用）。
func setKeysPathForTest(p string) { keysPath = p }

// loadKeys 读 keys.dat（DPAPI 密文）；缺失返回空表（用户尚未填 key）。
// 解密失败（非本用户/本机产物）不中断启动：清空 key 表并记录 keysLoadErr，
// UI 提示重填（§8 代价说明）。
func loadKeys() error {
	data, err := os.ReadFile(keysFilePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	plain, dpapiErr := Unprotect(data)
	if dpapiErr != nil {
		// 兼容 M1–M3 明文 keys.dat：首字节 '{' 视为老格式，解析后重新加密。
		if len(data) > 0 && data[0] == '{' {
			var m map[string]string
			if json.Unmarshal(data, &m) == nil {
				keysMu.Lock()
				keysData = m
				keysMu.Unlock()
				// 迁移：立即重新加密落盘；失败不再吞掉（pi 审核 P1-1）——
				// 保留 keysLoadErr 让 UI 提示，避免明文 keys.dat 一直留在磁盘上。
				if err := saveKeys(); err != nil {
					keysLoadErr = fmt.Errorf("keys.dat 迁移重新加密失败: %w", err)
				}
				return nil
			}
		}
		keysLoadErr = errors.New("keys.dat 与当前 Windows 用户不匹配（换用户/换机器后需重新填写 API Key）")
		return keysLoadErr
	}
	keysMu.Lock()
	defer keysMu.Unlock()
	if err := json.Unmarshal(plain, &keysData); err != nil {
		// 密文可解但 JSON 损坏：记 keysLoadErr 让 UI 提示「key 文件损坏，需重新填写」
		keysLoadErr = errors.New("keys.dat 解密成功但内容损坏（JSON 解析失败），请重新填写 API Key")
		return err
	}
	return nil
}

// saveKeys 写 keys.dat（JSON → DPAPI 加密 → 原子替换，0600）。
func saveKeys() error {
	keysMu.RLock()
	data, err := json.MarshalIndent(keysData, "", "  ")
	keysMu.RUnlock()
	if err != nil {
		return err
	}
	ct, err := Protect(data)
	if err != nil {
		return err
	}
	tmp := keysFilePath() + ".tmp"
	if err := os.WriteFile(tmp, ct, 0o600); err != nil {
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
			ContextWindow: m.ContextWindow, MaxTokens: m.MaxTokens,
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
