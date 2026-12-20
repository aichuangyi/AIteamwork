package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// dpapiUsable：DPAPI（CryptProtectData）需要交互式桌面会话；无桌面会话
// （CI/服务上下文）下必失败（pi 审核 P1-2）。探测一次并缓存，不可用则跳过
// 依赖 DPAPI 的用例，而不是让它们变红。
var dpapiOnce struct {
	ok  bool
	ran bool
}

func dpapiUsable() bool {
	if !dpapiOnce.ran {
		probe, err1 := Protect([]byte("probe"))
		_, err2 := Unprotect(probe)
		dpapiOnce.ran = true
		dpapiOnce.ok = err1 == nil && err2 == nil
	}
	return dpapiOnce.ok
}

// requireDPAPI 跳过依赖交互式桌面的 DPAPI 用例（CI/服务上下文不可用）。
func requireDPAPI(t *testing.T) {
	t.Helper()
	if !dpapiUsable() {
		t.Skip("DPAPI 不可用（无交互式桌面会话），跳过 keys.dat 加解密用例")
	}
}

// TestDPAPIProtectUnprotectRoundtrip：DPAPI 加解密往返一致（§8 M4 验收：
// 加密后重启能解密）。非 Windows 平台为明文直通降级，同样通过。
func TestDPAPIProtectUnprotectRoundtrip(t *testing.T) {
	requireDPAPI(t)

	plain := []byte(`{"model-1":"sk-test-12345678","model-2":"sk-another-abcdefgh"}`)
	ct, err := Protect(plain)
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	if len(ct) == 0 {
		t.Fatal("Protect returned empty ciphertext")
	}
	if runtime.GOOS == "windows" && ct[0] == '{' {
		t.Fatal("DPAPI ciphertext must not be plaintext JSON")
	}
	got, err := Unprotect(ct)
	if err != nil {
		t.Fatalf("Unprotect: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("roundtrip mismatch: got %q", got)
	}
}

// TestKeysSaveLoadRoundtrip：saveKeys 加密落盘 → loadKeys 解密回内存。
func TestKeysSaveLoadRoundtrip(t *testing.T) {
	requireDPAPI(t)

	dir := t.TempDir()
	setKeysPathForTest(filepath.Join(dir, "keys.dat"))
	keysLoadErr = nil

	keysMu.Lock()
	keysData = map[string]string{"model-1": "sk-roundtrip-1111"}
	keysMu.Unlock()
	if err := saveKeys(); err != nil {
		t.Fatalf("saveKeys: %v", err)
	}
	data, err := os.ReadFile(keysFilePath())
	if err != nil {
		t.Fatalf("read keys.dat: %v", err)
	}
	if runtime.GOOS == "windows" && len(data) > 0 && data[0] == '{' {
		t.Fatal("keys.dat must be DPAPI ciphertext, not plaintext JSON")
	}
	keysMu.Lock()
	keysData = map[string]string{}
	keysMu.Unlock()

	if err := loadKeys(); err != nil {
		t.Fatalf("loadKeys: %v", err)
	}
	if keysLoadErr != nil {
		t.Fatalf("keysLoadErr should be nil: %v", keysLoadErr)
	}
	keysMu.RLock()
	got := keysData["model-1"]
	keysMu.RUnlock()
	if got != "sk-roundtrip-1111" {
		t.Fatalf("key mismatch after roundtrip: %q", got)
	}
}

// TestKeysLegacyPlaintextMigration：M1–M3 明文 keys.dat 首次加载自动迁移为 DPAPI 密文。
func TestKeysLegacyPlaintextMigration(t *testing.T) {
	requireDPAPI(t)

	dir := t.TempDir()
	setKeysPathForTest(filepath.Join(dir, "keys.dat"))
	keysLoadErr = nil

	legacy := []byte(`{"model-1":"sk-legacy-2222"}`)
	if err := os.WriteFile(keysFilePath(), legacy, 0o600); err != nil {
		t.Fatalf("write legacy keys.dat: %v", err)
	}

	if err := loadKeys(); err != nil {
		t.Fatalf("loadKeys on legacy plaintext: %v", err)
	}
	keysMu.RLock()
	got := keysData["model-1"]
	keysMu.RUnlock()
	if got != "sk-legacy-2222" {
		t.Fatalf("legacy key not loaded: %q", got)
	}
	data, err := os.ReadFile(keysFilePath())
	if err != nil {
		t.Fatalf("read migrated keys.dat: %v", err)
	}
	if runtime.GOOS == "windows" && len(data) > 0 && data[0] == '{' {
		t.Fatal("legacy keys.dat was not re-encrypted after migration")
	}
}

// TestDetectDuplicateBaseURLs：同 baseUrl 告警、尾斜杠归一、本地地址豁免、排序稳定。
func TestDetectDuplicateBaseURLs(t *testing.T) {
	models := []ModelConf{
		{ID: "m1", BaseURL: "https://api.example.com/v1"},
		{ID: "m2", BaseURL: "https://api.example.com/v1/"}, // 尾斜杠归一后与 m1 相同
		{ID: "m3", BaseURL: "https://other.example.com/v1"},
		{ID: "m4", BaseURL: "http://127.0.0.1:8317/v1"}, // 本地网关复用：豁免
		{ID: "m5", BaseURL: "http://localhost:8317/v1"}, // 豁免
	}
	dups := detectDuplicateBaseURLs(models)
	if len(dups) != 1 || dups[0] != "https://api.example.com/v1" {
		t.Fatalf("dups = %v, want [https://api.example.com/v1]", dups)
	}
}

func TestDetectDuplicateBaseURLsNone(t *testing.T) {
	models := []ModelConf{
		{ID: "m1", BaseURL: "https://a.example.com/v1"},
		{ID: "m2", BaseURL: "https://b.example.com/v1"},
		{ID: "m3", BaseURL: "http://127.0.0.1:9/v1"},
	}
	if dups := detectDuplicateBaseURLs(models); len(dups) != 0 {
		t.Fatalf("dups = %v, want empty", dups)
	}
}
func TestIsLocalBaseURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://127.0.0.1:8317/v1", true},
		{"https://localhost:443/v1", true},
		{"http://localhost.evil.com/v1", false}, // 前缀匹配会误判，精确 host 比对正确豁免
		{"http://127.0.0.1.evil.com/v1", false},
		{"https://api.example.com/v1", false},
		{"", false},
		{"::1", true},
	}
	for _, c := range cases {
		if got := isLocalBaseURL(c.url); got != c.want {
			t.Errorf("isLocalBaseURL(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}
