package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseVer(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"v0.8.0", "0.8.0"},
		{"0.8", "0.8.0"},
		{"1", "1.0.0"},
		{"v0.7.0-rc1", "0.7.0"},
		{"0.10.2+build5", "0.10.2"},
	}
	for _, c := range cases {
		got, err := parseVer(c.in)
		if err != nil {
			t.Fatalf("parseVer(%q) 报错: %v", c.in, err)
		}
		if want, _ := parseVer(c.want); got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Fatalf("parseVer(%q) = %v，期望 %s", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", "v", "a.b.c", "1..2"} {
		if _, err := parseVer(bad); err == nil {
			t.Fatalf("parseVer(%q) 应当报错", bad)
		}
	}
}

func TestCompareVer(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.8.0", "0.7.0", 1},
		{"0.7.0", "0.8.0", -1},
		{"v0.8.0", "0.8.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"1.0.0", "0.99.99", 1},
	}
	for _, c := range cases {
		if got := compareVer(c.a, c.b); got != c.want {
			t.Fatalf("compareVer(%q,%q) = %d，期望 %d", c.a, c.b, got, c.want)
		}
	}
}

// stubUpdateAPI 起一个返回指定 release JSON 的本地服务，并把 updateAPIURL 指过去。
func stubUpdateAPI(t *testing.T, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	old := updateAPIURL
	updateAPIURL = func() string { return srv.URL }
	t.Cleanup(func() {
		updateAPIURL = old
		srv.Close()
	})
}

// stubUpdateRoot 把更新目录换到临时目录，避免污染真实 exe 同级目录。
func stubUpdateRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := updateRootFn
	updateRootFn = func() string { return filepath.Join(dir, "update") }
	t.Cleanup(func() { updateRootFn = old })
	return dir
}

func TestCheckUpdateHasNew(t *testing.T) {
	stubUpdateRoot(t)
	stubUpdateAPI(t, `{
		"tag_name": "v9.9.9",
		"body": "测试用更新说明",
		"html_url": "https://example.com/release",
		"draft": false,
		"prerelease": false,
		"assets": [
			{"name": "AIteamwork-v9.9.9.zip", "browser_download_url": "https://example.com/a.zip", "size": 123}
		]
	}`)

	info, err := checkUpdate(context.Background())
	if err != nil {
		t.Fatalf("checkUpdate 报错: %v", err)
	}
	if !info.HasNew || !info.CanAuto {
		t.Fatalf("应当判定有新版本且可自动安装，实际 %+v", info)
	}
	if info.Latest != "9.9.9" || info.Current != Version {
		t.Fatalf("版本字段不对: latest=%q current=%q", info.Latest, info.Current)
	}
	if info.AssetName != "AIteamwork-v9.9.9.zip" || info.AssetURL == "" {
		t.Fatalf("资产字段不对: %+v", info)
	}
	if info.Notes != "测试用更新说明" {
		t.Fatalf("说明字段不对: %q", info.Notes)
	}
}

func TestCheckUpdateNoNew(t *testing.T) {
	stubUpdateRoot(t)
	// 与当前版本相同 → 不算有新版
	stubUpdateAPI(t, `{"tag_name":"v`+Version+`","body":"","assets":[]}`)

	info, err := checkUpdate(context.Background())
	if err != nil {
		t.Fatalf("checkUpdate 报错: %v", err)
	}
	if info.HasNew {
		t.Fatalf("同版本不应报有新版: %+v", info)
	}
	if info.CanAuto {
		t.Fatalf("没有资产时不应可自动安装: %+v", info)
	}
}

// makeUpdateZip 造一个和 pack.bat 同构的绿色版 zip（扁平条目 + sha256 文件）。
func makeUpdateZip(t *testing.T, exeData []byte, shaLine string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatalf("创建 zip 条目 %s 失败: %v", name, err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatalf("写入 zip 条目 %s 失败: %v", name, err)
		}
	}
	add("aiteamwork.exe", exeData)
	add("aiteamwork.exe.sha256", []byte(shaLine))
	add("README.md", []byte("readme"))
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return buf.Bytes()
}

// serveZip 起一个返回指定 zip 字节的服务。
func serveZip(t *testing.T, zipBytes []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDownloadUpdateVerifiesSHA(t *testing.T) {
	stubUpdateRoot(t)

	exeData := []byte("new-binary-bytes")
	sum := sha256.Sum256(exeData)
	good := hex.EncodeToString(sum[:])

	// 1) 校验值不匹配 → 拒绝，且不留下待安装文件
	badSrv := serveZip(t, makeUpdateZip(t, exeData, strings.Repeat("0", 64)))
	if _, err := downloadPendingUpdate(context.Background(), &UpdateInfo{
		Latest: "9.9.9", AssetName: "AIteamwork-v9.9.9.zip", AssetURL: badSrv.URL,
	}); err == nil {
		t.Fatal("校验值不匹配时应当报错")
	}
	if _, err := os.Stat(pendingExePath()); err == nil {
		t.Fatal("校验失败不应留下待安装程序")
	}
	if _, err := os.Stat(pendingStatePath()); err == nil {
		t.Fatal("校验失败不应留下 pending.json")
	}

	// 2) 校验值正确 → 落盘新 exe + pending.json
	okSrv := serveZip(t, makeUpdateZip(t, exeData, good))
	p, err := downloadPendingUpdate(context.Background(), &UpdateInfo{
		Latest: "9.9.9", AssetName: "AIteamwork-v9.9.9.zip", AssetURL: okSrv.URL,
	})
	if err != nil {
		t.Fatalf("下载应当成功: %v", err)
	}
	if p.Version != "9.9.9" || p.SHA256 != good {
		t.Fatalf("pending 记录不对: %+v", p)
	}
	got, err := os.ReadFile(pendingExePath())
	if err != nil {
		t.Fatalf("读取待安装程序失败: %v", err)
	}
	if !bytes.Equal(got, exeData) {
		t.Fatalf("待安装程序内容不对: %q", got)
	}
	st, err := readPendingState()
	if err != nil || st == nil {
		t.Fatalf("pending.json 应当可读回: %v", err)
	}
	if st.Version != "9.9.9" {
		t.Fatalf("pending.json 版本不对: %+v", st)
	}
	if _, ok := havePending(); !ok {
		t.Fatal("havePending 应当为真")
	}
	if p2, newer := havePending(); !newer || !pendingIsNewer(p2) {
		t.Fatal("9.9.9 相对当前版本应当更新")
	}

	// 清理后应回到「没有待安装更新」
	if err := clearPendingState(); err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	if _, ok := havePending(); ok {
		t.Fatal("清理后不应还有待安装更新")
	}
}

func TestParseReleaseMeta(t *testing.T) {
	body := "### v0.10.3\n\n更新说明\n\nsha256: ABCDEF0123456789\nsize: 3200263\n"
	sha, size := parseReleaseMeta(body)
	if sha != "abcdef0123456789" {
		t.Fatalf("sha 解析不对: %q", sha)
	}
	if size != 3200263 {
		t.Fatalf("size 解析不对: %d", size)
	}
	// 大小写不敏感 + 无声明行
	sha, size = parseReleaseMeta("只有普通文字\nSHA256: deadbeef\n")
	if sha != "deadbeef" || size != 0 {
		t.Fatalf("大小写不敏感解析不对: %q %d", sha, size)
	}
}

// TestDownloadUpdateEnforcesBodySHA：release body 声明的 sha256 是信任锚——
// 即使 zip 内 sha256 文件正确，body 声明值不匹配也必须拒绝（pi 审核 P0-2）。
func TestDownloadUpdateEnforcesBodySHA(t *testing.T) {
	stubUpdateRoot(t)
	exeData := []byte("body-anchored-binary")
	sum := sha256.Sum256(exeData)
	good := hex.EncodeToString(sum[:])
	zipBytes := makeUpdateZip(t, exeData, good) // 包内 sha 是对的
	srv := serveZip(t, zipBytes)

	if _, err := downloadPendingUpdate(context.Background(), &UpdateInfo{
		Latest: "9.9.9", AssetName: "AIteamwork-v9.9.9.zip", AssetURL: srv.URL,
		AssetSHA: strings.Repeat("f", 64), // body 声明值错误
	}); err == nil {
		t.Fatal("release body sha256 不匹配时应当报错")
	}
	if _, err := os.Stat(pendingExePath()); err == nil {
		t.Fatal("校验失败不应留下待安装程序")
	}
	// 声明值正确 → 通过
	if _, err := downloadPendingUpdate(context.Background(), &UpdateInfo{
		Latest: "9.9.9", AssetName: "AIteamwork-v9.9.9.zip", AssetURL: srv.URL,
		AssetSHA: good,
	}); err != nil {
		t.Fatalf("body sha 匹配时下载应当成功: %v", err)
	}
}

func TestSwapBinary(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "aiteamwork.exe")
	newExe := filepath.Join(dir, "aiteamwork.exe.new")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newExe, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := swapBinary(newExe, target); err != nil {
		t.Fatalf("替换应当成功: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("目标文件内容应为 new，实际 %q", got)
	}
	old, err := os.ReadFile(target + ".old")
	if err != nil {
		t.Fatalf("旧程序应被改名保留: %v", err)
	}
	if string(old) != "old" {
		t.Fatalf("旧程序内容应为 old，实际 %q", old)
	}

	// 目标不存在 → 报错（调用方据此 fail-open 继续跑老版本）
	missing := filepath.Join(dir, "not-exist.exe")
	if err := swapBinary(newExe, missing); err == nil {
		t.Fatal("目标不存在时应当报错")
	}
}

func TestParseApplyUpdateArgs(t *testing.T) {
	if _, _, ok := parseApplyUpdateArgs(nil); ok {
		t.Fatal("空参数不应进入助手模式")
	}
	if _, _, ok := parseApplyUpdateArgs([]string{"--apply-update"}); ok {
		t.Fatal("缺 PID 不应进入助手模式")
	}
	if _, _, ok := parseApplyUpdateArgs([]string{"--apply-update", "abc"}); ok {
		t.Fatal("PID 非数字不应进入助手模式")
	}
	pid, target, ok := parseApplyUpdateArgs([]string{"--apply-update", "1234", `C:\x\aiteamwork.exe`})
	if !ok || pid != 1234 || target != `C:\x\aiteamwork.exe` {
		t.Fatalf("解析结果不对: pid=%d target=%q ok=%v", pid, target, ok)
	}
}
