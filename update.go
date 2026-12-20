package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 自动更新：检查 → 下载 → 替换 exe → 重启。
//
// 绿色版口径：所有产物都落在 exe 同级的 update\ 目录里，不写注册表、不写系统目录。
// 两条升级路径：
//   1) 用户点「立即升级」：后端下载完成后起一个 detached 助手等父进程退出再替换并拉起新 exe。
//   2) 用户点「稍后」：只落 pending.json，下次启动在 main 最前面替换并拉起新 exe。

const (
	// 更新源固定 Gitee（用户口径：不再往 GitHub 更新；Gitee 公开仓库匿名 API 可用）。
	updateOwner = "old_children"
	updateRepo  = "AIteamwork"

	updateExeEntry   = "aiteamwork.exe"
	updateSHAEntry   = "aiteamwork.exe.sha256"
	updateAssetGlob  = "aiteamwork-v" // 用于识别 zip 资产（小写比对）
	updatePendingExe = "aiteamwork.exe.new"
	updatePendingDoc = "pending.json"
	updateTempZip    = "download.zip"
)

// updateAPIURL 默认走 Gitee Releases API；测试用 httptest 注入，env 可覆盖。
var updateAPIURL = func() string {
	if v := strings.TrimSpace(os.Getenv("AITEAMWORK_UPDATE_API")); v != "" {
		return v
	}
	return "https://gitee.com/api/v5/repos/" + updateOwner + "/" + updateRepo + "/releases/latest"
}

// updateRootFn 测试可替换；生产取 exe 同级的 update 目录。
var updateRootFn = func() string {
	exe, err := exePath()
	if err != nil {
		return "update"
	}
	return filepath.Join(filepath.Dir(exe), "update")
}

// UpdateInfo 是一次「检查更新」的结果，直接交给 UI 渲染。
type UpdateInfo struct {
	Current        string `json:"current"`
	Latest         string `json:"latest"`
	Tag            string `json:"tag"`
	Notes          string `json:"notes"`
	AssetName      string `json:"assetName"`
	AssetURL       string `json:"assetUrl"`
	AssetSize      int64  `json:"assetSize"`
	AssetSHA       string `json:"assetSha"` // release body 里声明的 zip sha256（发布时写入），作为信任锚
	PageURL        string `json:"pageUrl"`
	HasNew         bool   `json:"hasNew"`
	CanAuto        bool   `json:"canAuto"`
	Pending        bool   `json:"pending"`
	PendingVersion string `json:"pendingVersion"`
}

// PendingUpdate 记录已下载待安装的新版本。
type PendingUpdate struct {
	Version      string `json:"version"`
	AssetName    string `json:"assetName"`
	SHA256       string `json:"sha256"`
	DownloadedAt string `json:"downloadedAt"`
}

// parseVer 把 "v0.8.0" / "0.8" / "0.8.0-rc1" 解析成三段数字。
func parseVer(s string) ([]int, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return nil, errors.New("版本号为空")
	}
	parts := strings.Split(s, ".")
	out := make([]int, 0, 3)
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("版本号格式不对: %q", s)
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("版本号格式不对: %q", s)
		}
		out = append(out, n)
	}
	for len(out) < 3 {
		out = append(out, 0)
	}
	return out[:3], nil
}

// compareVer 返回 -1 / 0 / 1；无法解析时按字符串比较兜底（不 panic，也不误报有新版）。
func compareVer(a, b string) int {
	pa, errA := parseVer(a)
	pb, errB := parseVer(b)
	if errA != nil || errB != nil {
		return strings.Compare(a, b)
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// readPendingState 读待安装标记；不存在返回 (nil, nil)。
func readPendingState() (*PendingUpdate, error) {
	b, err := os.ReadFile(pendingStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var p PendingUpdate
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("待安装标记损坏: %w", err)
	}
	if strings.TrimSpace(p.Version) == "" {
		return nil, errors.New("待安装标记缺少版本号")
	}
	return &p, nil
}

func writePendingState(p *PendingUpdate) error {
	if err := os.MkdirAll(updateRootFn(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := pendingStatePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, pendingStatePath())
}

// clearPendingState 清掉待安装标记与已下载的新 exe。
func clearPendingState() error {
	var first error
	for _, p := range []string{pendingStatePath(), pendingExePath()} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	return first
}

// havePending 判断磁盘上是否真有可安装的新版本（标记 + 新 exe 都在）。
func havePending() (*PendingUpdate, bool) {
	p, err := readPendingState()
	if err != nil || p == nil {
		return nil, false
	}
	if _, err := os.Stat(pendingExePath()); err != nil {
		return nil, false
	}
	return p, true
}

// pickAsset 在 release 资产里挑出绿色版 zip（严格匹配 aiteamwork-v*.zip）。
// 不再回退到任意 .zip：Gitee 会自动附带 v<tag>.zip 源码包，里面没有 exe，
// 挑中它会把「更新失败」变成静默装了个空包（pi 审核 P0-1）。
func pickAsset(assets []releaseAsset) (releaseAsset, bool) {
	for _, a := range assets {
		name := strings.ToLower(a.Name)
		if strings.HasSuffix(name, ".zip") && strings.HasPrefix(name, updateAssetGlob) {
			return a, true
		}
	}
	return releaseAsset{}, false
}

// parseReleaseMeta 从 release body 里解析发布时写入的 zip sha256 与字节数
// （pi 审核 P0-1：Gitee API 的 assets 不带 size/sha256，信任锚只能放 body）。
// 约定行：sha256: <hex> 与 size: <bytes>（大小写不敏感）。
func parseReleaseMeta(body string) (sha string, size int64) {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "sha256:":
			sha = strings.ToLower(fields[1])
		case "size:":
			if n, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				size = n
			}
		}
	}
	return sha, size
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type releaseInfo struct {
	TagName    string         `json:"tag_name"`
	Body       string         `json:"body"`
	HTMLURL    string         `json:"html_url"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

// checkUpdate 请求 Gitee Releases 最新版本并和当前版本比对。
func checkUpdate(ctx context.Context) (*UpdateInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, updateAPIURL(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AIteamwork/"+Version)

	cl := &http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接更新服务器失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新服务器返回 %s", resp.Status)
	}

	var rel releaseInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("解析版本信息失败: %w", err)
	}

	info := &UpdateInfo{
		Current: Version,
		Tag:     rel.TagName,
		Latest:  strings.TrimPrefix(rel.TagName, "v"),
		Notes:   strings.TrimSpace(rel.Body),
		PageURL: rel.HTMLURL,
	}
	if info.PageURL == "" {
		// Gitee Releases API 不返回 html_url，按 tag 拼出页面地址（「查看发行版」按钮用）。
		info.PageURL = "https://gitee.com/" + updateOwner + "/" + updateRepo + "/releases/tag/" + rel.TagName
	}
	if asset, ok := pickAsset(rel.Assets); ok {
		info.AssetName = asset.Name
		info.AssetURL = asset.BrowserDownloadURL
		// Gitee API 的 assets 不带 size/sha256（pi 审核 P0-1）：信任锚取 release body
		// 里发布时写入的声明值；assets.size 恒 0 不可信。
		bodySHA, bodySize := parseReleaseMeta(rel.Body)
		info.AssetSize = bodySize
		info.AssetSHA = bodySHA
	}
	cmp := compareVer(info.Latest, Version)
	info.HasNew = cmp > 0 && !rel.Draft && !rel.Prerelease
	info.CanAuto = info.HasNew && info.AssetURL != ""
	if p, ok := havePending(); ok {
		info.Pending = true
		info.PendingVersion = p.Version
	}
	return info, nil
}

// extractAndVerify 从 zip 解出 aiteamwork.exe 到 dest，并用 sha256 校验。
// expectedSha 为 release body 声明的 zip sha256 信任锚（pi 审核 P0-2）：
// 提供时必须与包内解出的 exe 一致，校验失败直接报错，不再静默跳过。
func extractAndVerify(zipPath, dest, expectedSha string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("打开安装包失败: %w", err)
	}
	defer zr.Close()

	var exeEntry, shaEntry *zip.File
	for _, f := range zr.File {
		switch strings.ToLower(filepath.Base(f.Name)) {
		case updateExeEntry:
			exeEntry = f
		case updateSHAEntry:
			shaEntry = f
		}
	}
	if exeEntry == nil {
		return "", fmt.Errorf("安装包里没有 %s", updateExeEntry)
	}

	want := strings.ToLower(strings.TrimSpace(expectedSha))
	if want == "" && shaEntry != nil {
		rc, err := shaEntry.Open()
		if err != nil {
			return "", fmt.Errorf("读取校验值失败: %w", err)
		}
		raw, err := io.ReadAll(io.LimitReader(rc, 4096))
		rc.Close()
		if err != nil {
			return "", fmt.Errorf("读取校验值失败: %w", err)
		}
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			want = strings.ToLower(fields[0])
		}
	}

	rc, err := exeEntry.Open()
	if err != nil {
		return "", fmt.Errorf("读取新程序失败: %w", err)
	}
	defer rc.Close()

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	tmp := dest + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), rc); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("释放新程序失败: %w", err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if want != "" && want != got {
		os.Remove(tmp)
		return "", fmt.Errorf("安装包校验失败（期望 %s，实际 %s）", want, got)
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return got, nil
}

// downloadPendingUpdate 下载绿色版 zip 并解出待安装的新 exe，写 pending.json。
func downloadPendingUpdate(ctx context.Context, info *UpdateInfo) (*PendingUpdate, error) {
	if info == nil || info.AssetURL == "" {
		return nil, errors.New("没有可下载的安装包")
	}
	dir := updateRootFn()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建更新目录失败: %w", err)
	}
	zipPath := filepath.Join(dir, updateTempZip)
	defer os.Remove(zipPath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.AssetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AIteamwork/"+Version)
	cl := &http.Client{Timeout: 10 * time.Minute}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载安装包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载安装包失败: %s", resp.Status)
	}

	f, err := os.Create(zipPath)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return nil, fmt.Errorf("下载安装包中断: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, err
	}

	sum, err := extractAndVerify(zipPath, pendingExePath(), info.AssetSHA)
	if err != nil {
		return nil, err
	}
	p := &PendingUpdate{
		Version:      info.Latest,
		AssetName:    info.AssetName,
		SHA256:       sum,
		DownloadedAt: time.Now().Format(time.RFC3339),
	}
	if err := writePendingState(p); err != nil {
		return nil, fmt.Errorf("写入更新标记失败: %w", err)
	}
	return p, nil
}

// copyFile 覆盖写入 dst（保留可执行位）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// swapBinary 用 newExe 替换 targetExe。
// Windows 允许重命名正在运行的 exe、但不允许删除，所以先把旧文件改名 .old 再写入新文件；
// 写入失败则回滚改名，保证用户手上还有一个能跑的程序。
func swapBinary(newExe, targetExe string) error {
	old := targetExe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(targetExe, old); err != nil {
		return fmt.Errorf("暂存旧程序失败: %w", err)
	}
	if err := copyFile(newExe, targetExe); err != nil {
		if rbErr := os.Rename(old, targetExe); rbErr != nil {
			return fmt.Errorf("写入新程序失败: %v（回滚也失败: %v）", err, rbErr)
		}
		return fmt.Errorf("写入新程序失败: %w", err)
	}
	return nil
}

// cleanupStaleBinaries 删除上次替换留下的 .old（运行中删不掉，下次启动才清）。
func cleanupStaleBinaries() {
	exe, err := exePath()
	if err != nil {
		return
	}
	_ = os.Remove(exe + ".old")
}

// exePath 返回当前可执行文件路径（绿色版判定的基准）。
func exePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func pendingExePath() string   { return filepath.Join(updateRootFn(), updatePendingExe) }
func pendingStatePath() string { return filepath.Join(updateRootFn(), updatePendingDoc) }

// pendingIsNewer 判断待安装版本是否真的更新（装完后若仍见残留标记，只清理不重启）。
func pendingIsNewer(p *PendingUpdate) bool {
	return p != nil && compareVer(p.Version, Version) > 0
}

// parseApplyUpdateArgs 识别 `--apply-update <父进程PID> [目标exe]` 助手模式。
func parseApplyUpdateArgs(args []string) (int, string, bool) {
	if len(args) < 2 || args[0] != "--apply-update" {
		return 0, "", false
	}
	pid, err := strconv.Atoi(args[1])
	if err != nil || pid <= 0 {
		return 0, "", false
	}
	target := ""
	if len(args) > 2 {
		target = args[2]
	}
	return pid, target, true
}

// applyPendingOnStart 在 main 最前面调用：有待安装更新就替换 exe 并拉起新版本。
// 返回 true 表示已交接给新进程，调用方应立即退出。
// 此时本进程还没起窗口/监听端口，不存在竞争者，可以安全地原地替换。
func applyPendingOnStart() bool {
	p, ok := havePending()
	if !ok {
		return false
	}
	target, err := exePath()
	if err != nil {
		return false
	}
	if !pendingIsNewer(p) {
		_ = clearPendingState()
		return false
	}
	if err := swapBinary(pendingExePath(), target); err != nil {
		log.Printf("自动更新：启动时安装失败（继续用当前版本）: %v", err)
		return false
	}
	_ = clearPendingState()
	if err := startDetached(target); err != nil {
		log.Printf("自动更新：新版本已就位但拉起失败，请手动重开: %v", err)
		return false
	}
	return true
}

// spawnApplyHelper 起一个 detached 助手：等本进程退出后替换 exe 并拉起新版本。
func spawnApplyHelper(targetExe string) error {
	self, err := exePath()
	if err != nil {
		return err
	}
	return startDetached(self, "--apply-update", strconv.Itoa(os.Getpid()), targetExe)
}

// runUpdaterHelper 助手进程主体：等父进程退出 → 替换 exe → 拉起新版本。
// 安全（Codex 审核 P0-1）：忽略 CLI 传入的 targetExe，强制用自身 exe——
// 任意本地进程都不得借助手把任意路径的 newExe 复制到任意目标（防 exe 替换攻击）。
// newExe 源始终固定为 pendingExePath()（update\aiteamwork.exe.new），由主进程下载并校验过 sha256。
func runUpdaterHelper(parentPID int, _ string) error {
	exe, err := exePath()
	if err != nil {
		return err
	}
	waitProcessExit(parentPID, 90*time.Second)
	var lastErr error
	for i := 0; i < 40; i++ {
		if err := swapBinary(pendingExePath(), exe); err == nil {
			_ = clearPendingState()
			return startDetached(exe)
		} else {
			lastErr = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("替换程序失败: %w", lastErr)
}
