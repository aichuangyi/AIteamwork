package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed ui
var uiFS embed.FS

// quitRequested：/api/quit 收到后往通道里放一个信号，main 回落路径据此干净退出（P2-5）。
var quitRequested = make(chan struct{}, 1)

// newMux 路由（§7.2）：静态 UI + M1 API（配置/keys/测试/接力/SSE/停止/会话列表）。
// 启动即加载 keys.dat（DPAPI 密文）：修复 M1 起 loadKeys 从未被调用的缺口
// （重启后 hasKey 状态与运行期 key 解析此前都拿不到已存 key）。
func newMux(port int) *http.ServeMux {
	if err := loadKeys(); err != nil {
		log.Printf("[keys] %v", err) // 不中断启动：UI 据 keysError 提示重填
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// 只服务 UI：其余路径一律 404，不留探测面
		if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/ui/") {
			http.NotFound(w, r)
			return
		}
		serveStatic(w, r)
	})

	// ---- M1 API（全部过 allowLocalOnly 闸） ----

	// GET /api/config：读配置（附 hasKey 状态；明文 key 永不出现在响应里，§8 闸①）
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if !allowLocalOnly(w, r, port) {
				return
			}
		} else if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method == http.MethodPost {
			var cfg AppConfig
			if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
				writeJSON(w, map[string]any{"error": "配置解析失败: " + err.Error()})
				return
			}
			// 防御：配置里混入明文 key 一律剔除（§8：config.json 永不出现明文 key）
			for i := range cfg.Models {
				if cfg.Models[i].KeyRef == "" {
					cfg.Models[i].KeyRef = cfg.Models[i].ID
				}
			}
			// 保存前 schema 校验（Codex 审核 P0）：malformed 请求体不得写空配置
			if err := validateConfig(&cfg); err != nil {
				http.Error(w, "配置校验失败: "+err.Error(), http.StatusBadRequest)
				return
			}
			if err := saveConfig(&cfg); err != nil {
				writeJSON(w, map[string]any{"error": err.Error()})
				return
			}
			// 同 baseUrl 检测（§7.4 决策 8）：本地网关复用豁免，其余重复 baseUrl 告警给 UI
			dups := detectDuplicateBaseURLs(cfg.Models)
			resp := map[string]any{"ok": true}
			if len(dups) > 0 {
				resp["dupBaseURLs"] = dups
			}
			writeJSON(w, resp)
			return
		}
		cfg, err := loadConfig()
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		keysMu.RLock()
		keysErrStr := ""
		if keysLoadErr != nil {
			keysErrStr = keysLoadErr.Error()
		}
		out := struct {
			Version   int         `json:"version"`
			Settings  Settings    `json:"settings"`
			Models    []ModelConf `json:"models"`
			HasKeys   []bool      `json:"hasKeys"`
			DataDir   string      `json:"dataDir"`             // 绿色版根目录（exe 同级），「设置」面板展示用
			KeysError string      `json:"keysError,omitempty"` // DPAPI 解密失败（换用户/换机器）→ UI 提示重填
		}{cfg.Version, cfg.Settings, cfg.Models, []bool{}, filepath.Dir(configPath()), keysErrStr}
		for _, m := range cfg.Models {
			_, ok := keysData[m.KeyRef]
			out.HasKeys = append(out.HasKeys, ok)
		}
		keysMu.RUnlock()
		writeJSON(w, out)
	})

	// POST /api/keys：保存明文 key 到 keys.dat（仅此入口；M4 起换 DPAPI，接口不变）
	mux.HandleFunc("/api/keys", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			KeyRef string `json:"keyRef"`
			Key    string `json:"key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, map[string]any{"error": "参数解析失败"})
			return
		}
		if body.KeyRef == "" || body.Key == "" {
			writeJSON(w, map[string]any{"error": "keyRef 与 key 都不能为空"})
			return
		}
		keysMu.Lock()
		keysData[body.KeyRef] = body.Key
		keysLoadErr = nil // 重填成功后清除启动加载错误，UI 提示立即消失
		keysMu.Unlock()
		if err := saveKeys(); err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "masked": maskKey(body.Key)})
	})

	// POST /api/models/test：连通性测试（发一句最小请求，返回耗时与回复）
	mux.HandleFunc("/api/models/test", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			ID      string `json:"id"`
			BaseURL string `json:"baseUrl"` // 可选：UI 测试时随请求发送（未保存的地址也生效）
			Model   string `json:"model"`   // 可选：UI 测试时随请求发送（未保存的模型名也生效）
			Key     string `json:"key"`     // 可选：UI 测试时随请求发送（消除刚输入 Key 立即点测试的竞态）
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "需要模型 id"})
			return
		}
		cfg, err := loadConfig()
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		found := false
		for _, m := range cfg.Models {
			if m.ID == body.ID {
				found = true
				break
			}
		}
		if !found {
			writeJSON(w, map[string]any{"ok": false, "error": "模型不存在: " + body.ID})
			return
		}
		models := fillAPIKeys(cfg.Models)
		var mc2 ModelConfig
		for _, m := range models {
			if m.ID == body.ID {
				mc2 = m
				break
			}
		}
		if body.Key != "" {
			mc2.APIKey = body.Key // UI 测试：优先用请求体里的 Key（刚输入尚未落盘的 Key 也生效）
		}
		if body.BaseURL != "" {
			mc2.BaseURL = body.BaseURL // UI 测试：优先用请求体里的地址（刚修改未保存的地址也生效）
		}
		if body.Model != "" {
			mc2.Model = body.Model // UI 测试：优先用请求体里的模型名（刚修改未保存的模型名也生效）
		}
		if mc2.APIKey == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "未填写 API Key（keys.dat 里无此 keyRef）"})
			return
		}
		adapter := newAdapter(mc2.Provider)
		if adapter == nil {
			writeJSON(w, map[string]any{"ok": false, "error": fmt.Sprintf("provider %q 尚未支持（M4）", mc2.Provider)})
			return
		}
		start := time.Now()
		ctx, cancel := contextWithTimeout(30 * time.Second)
		defer cancel()
		res, err := adapter.Stream(ctx, ChatRequest{
			System:    "只回复两个字：收到",
			Messages:  []Message{{Role: "user", Content: "连通性测试"}},
			MaxTokens: 16,
		}, mc2, func(d Delta) {})
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error(), "ms": time.Since(start).Milliseconds()})
			return
		}
		writeJSON(w, map[string]any{
			"ok":    true,
			"reply": strings.TrimSpace(res.Text),
			"ms":    time.Since(start).Milliseconds(),
			"usage": res.Usage,
		})
	})
	// POST /api/models/list：拉取 OpenAI 兼容 /models 清单（「模型」面板「拉取清单」用）
	// 优先用请求体里的 baseUrl/key（允许先拉清单再保存），缺省回退到该模型已存的配置与 Key。
	mux.HandleFunc("/api/models/list", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			ID      string `json:"id"`
			BaseURL string `json:"baseUrl"`
			Key     string `json:"key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": "参数解析失败"})
			return
		}
		cfg, err := loadConfig()
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		baseURL := strings.TrimSpace(body.BaseURL)
		keyRef := ""
		found := false
		for _, m := range cfg.Models {
			if m.ID == body.ID {
				if baseURL == "" {
					baseURL = strings.TrimSpace(m.BaseURL)
				}
				keyRef = m.KeyRef
				found = true
				break
			}
		}
		key := strings.TrimSpace(body.Key)
		if key == "" && keyRef != "" {
			keysMu.RLock()
			key = keysData[keyRef]
			keysMu.RUnlock()
		}
		if body.ID != "" && !found && baseURL == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "找不到这个模型（id=" + body.ID + "）"})
			return
		}
		if baseURL == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "先填请求地址（BaseURL）"})
			return
		}
		if key == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "先保存 API Key 再拉取清单"})
			return
		}
		ctx, cancel := contextWithTimeout(20 * time.Second)
		defer cancel()
		list, err := listOpenAIModels(ctx, baseURL, key)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "models": list, "count": len(list)})
	})

	// POST /api/open-dir：用资源管理器打开配置目录 / 会话目录（绿色版：都在 exe 同级）
	mux.HandleFunc("/api/open-dir", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Target string `json:"target"` // app | sessions
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		dir := filepath.Dir(configPath())
		if body.Target == "sessions" {
			dir = sessionsRootFn()
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error(), "path": dir})
			return
		}
		cmd := exec.Command("explorer", dir)
		if err := cmd.Start(); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error(), "path": dir})
			return
		}
		go func() { _ = cmd.Wait() }()
		writeJSON(w, map[string]any{"ok": true, "path": dir})
	})

	// POST /api/debate/start：创建会话并启动引擎（relay 接力 / roundtable 圆桌）
	mux.HandleFunc("/api/debate/start", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Question string `json:"question"`
			Mode     string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Question) == "" {
			writeJSON(w, map[string]any{"error": "问题不能为空"})
			return
		}
		cfg, err := loadConfig()
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		models := fillAPIKeys(cfg.Models)
		// 至少两个已配 key 的模型才能接力
		ready := models[:0]
		for _, m := range models {
			if m.APIKey != "" {
				ready = append(ready, m)
			}
		}
		// 产品口径（§4）：至少 3 个填了 Key 的模型才开跑（引擎内部保底仍是 2，单测直接用 2 家）
		if len(ready) < 3 {
			writeJSON(w, map[string]any{"error": "至少需要 3 个填了 API Key 的模型（当前 " + strconv.Itoa(len(ready)) + " 个）"})
			return
		}
		mode := strings.TrimSpace(body.Mode)
		if mode == "" {
			mode = cfg.Settings.Mode
		}
		if mode != "relay" && mode != "roundtable" {
			writeJSON(w, map[string]any{"error": "模式无效：" + mode + "（仅支持 relay 或 roundtable）"})
			return
		}
		s, err := startSession(cfg, ready, strings.TrimSpace(body.Question), mode)
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"sessionID": s.ID, "dir": s.Dir})
	})

	// GET /api/stream?sid=&since=：SSE 事件流（可断线续传）
	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		if !allowLocalOnly(w, r, port) {
			return
		}
		sid := r.URL.Query().Get("sid")
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		if sid == "" {
			writeJSON(w, map[string]any{"error": "缺少 sid"})
			return
		}
		s := getSession(sid)
		if s == nil {
			writeJSON(w, map[string]any{"error": "会话不存在或已结束: " + sid})
			return
		}
		streamSSE(w, sid, since)
	})

	// POST /api/debate/stop：取消在途请求（context cancel）
	mux.HandleFunc("/api/debate/stop", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			SessionID string `json:"sessionID"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SessionID == "" {
			writeJSON(w, map[string]any{"error": "缺少 sessionID"})
			return
		}
		s := getSession(body.SessionID)
		if s == nil {
			writeJSON(w, map[string]any{"error": "会话不存在或已结束"})
			return
		}
		s.mu.Lock()
		cancel := s.cancel
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		writeJSON(w, map[string]any{"ok": true})
	})

	// GET /api/sessions：历史会话列表（meta.json 摘要；pinned 置顶，v0.11.0）
	mux.HandleFunc("/api/sessions", func(w http.ResponseWriter, r *http.Request) {
		if !allowLocalOnly(w, r, port) {
			return
		}
		root := sessionsRootFn()
		entries, err := os.ReadDir(root)
		if err != nil {
			writeJSON(w, []any{})
			return
		}
		type item struct {
			ID         string `json:"id"`
			Dir        string `json:"dir"`
			Q          string `json:"question"`
			Mode       string `json:"mode"`
			Total      any    `json:"total"`
			Time       string `json:"time"`
			Pinned     bool   `json:"pinned"`
			Running    bool   `json:"running"`    // v0.11.7：内存表实时状态——前端据此自愈「卡在进行中」
			Status     string `json:"status"`     // meta.json 终态（done/stopped/error；运行中为空）
			ShortTitle string `json:"shortTitle"` // v0.11.13 短标题（空 = 尚未生成，前端回退显示问题）
		}
		out := make([]item, 0) // 非 nil，空列表序列化为 [] 而不是 null（前端 .map 依赖数组）
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			metaPath := filepath.Join(root, e.Name(), "meta.json")
			data, err := os.ReadFile(metaPath)
			if err != nil {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				continue
			}
			out = append(out, item{
				ID:         e.Name(),
				Dir:        filepath.Join(root, e.Name()),
				Q:          asString(m["question"]),
				Mode:       asString(m["mode"]),
				Total:      m["total"],
				Time:       asString(m["startedAt"]),
				Pinned:     asBool(m["pinned"]),
				Running:    isSessionLive(e.Name()), // v0.11.7：内存表实时状态（meta 的 status 只在收尾时写，不能当运行依据）
				Status:     asString(m["status"]),
				ShortTitle: asString(m["shortTitle"]), // v0.11.13 侧栏短标题（第一个模型概括，≤16 字）
			})
		}
		// 置顶优先，其余按时间倒序（前端也排一遍，双保险）
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Pinned != out[j].Pinned {
				return out[i].Pinned
			}
			return sessionTimeOf(out[i].Time) > sessionTimeOf(out[j].Time)
		})
		writeJSON(w, out)
	})

	// /api/session/{id}/board（GET 回看）+ /api/session/{id}/{rename,pin,delete}（POST 管理）。
	// 注意：Go ServeMux 对同一 pattern 只保留第一个注册的 handler——
	// 必须合并成一个，按 method + action 分派，否则 POST 请求会被 GET handler 吃掉。
	mux.HandleFunc("/api/session/", func(w http.ResponseWriter, r *http.Request) {
		// 读（回看黑板）走 allowLocalOnly（与旧版一致）；写（rename/pin/delete）必须同源。
		if r.Method == http.MethodPost {
			if !requireSameOrigin(w, r, port) {
				return
			}
		} else if !allowLocalOnly(w, r, port) {
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/session/"), "/")
		if len(parts) != 2 || parts[0] == "" {
			http.NotFound(w, r)
			return
		}
		sid, action := parts[0], parts[1]
		if strings.Contains(sid, "..") || strings.ContainsAny(sid, `/\`) {
			http.NotFound(w, r)
			return
		}
		dir := filepath.Join(sessionsRootFn(), sid)
		if _, err := os.Stat(dir); err != nil {
			writeJSON(w, map[string]any{"error": "会话不存在: " + sid})
			return
		}
		if r.Method == http.MethodPost {
			switch action {
			case "rename": // 重命名会话（更新 meta.json 的 question）
				var body struct {
					Question string `json:"question"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Question) == "" {
					writeJSON(w, map[string]any{"error": "缺少 question"})
					return
				}
				mergeMeta(dir, map[string]any{"question": strings.TrimSpace(body.Question)})
				writeJSON(w, map[string]any{"ok": true})
			case "pin": // 置顶 / 取消置顶
				var body struct {
					Pinned bool `json:"pinned"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					writeJSON(w, map[string]any{"error": "请求体解析失败"})
					return
				}
				mergeMeta(dir, map[string]any{"pinned": body.Pinned})
				writeJSON(w, map[string]any{"ok": true, "pinned": body.Pinned})
			case "delete": // 删除会话文件夹（meta/board/导出留档都在里面）
				if err := os.RemoveAll(dir); err != nil {
					writeJSON(w, map[string]any{"error": "删除失败: " + err.Error()})
					return
				}
				writeJSON(w, map[string]any{"ok": true})
			default:
				http.NotFound(w, r)
			}
			return
		}
		if r.Method != http.MethodGet || action != "board" {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, "board.md"))
		if err != nil {
			writeJSON(w, map[string]any{"error": "会话不存在或无黑板: " + sid})
			return
		}
		writeJSON(w, map[string]any{"id": sid, "board": string(data)})
	})

	// POST /api/export：导出会话（format=paste 可粘贴版 / full 完整记录；§8）。
	// 会话进行中与结束后都可导出（停止后"导出当前进度"）；服务端同时落盘留档。
	mux.HandleFunc("/api/export", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			SessionID string `json:"sessionID"`
			Format    string `json:"format"` // paste | full
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SessionID == "" {
			writeJSON(w, map[string]any{"error": "缺少 sessionID"})
			return
		}
		if strings.Contains(body.SessionID, "..") || strings.ContainsAny(body.SessionID, `\`) {
			writeJSON(w, map[string]any{"error": "非法会话 id"})
			return
		}
		dir := filepath.Join(sessionsRootFn(), body.SessionID)
		boardData, err := os.ReadFile(filepath.Join(dir, "board.md"))
		if err != nil {
			writeJSON(w, map[string]any{"error": "会话不存在或无黑板: " + body.SessionID})
			return
		}
		meta := readMeta(dir)
		var text string
		if body.Format == "full" {
			text = buildFullExport(string(boardData))
			_ = os.WriteFile(filepath.Join(dir, "export-full.md"), []byte(text), 0o644)
		} else {
			rx := relayExportFromMeta(meta)
			text = buildPasteExport(asString(meta["question"]), parseBoard(string(boardData)), loadModelNames(), rx)
			// §6 少数派强制披露、§4.1 parked 必须披露：结论页已写入 meta，导出时原样追加。
			if extra := asString(meta["minorityMd"]); extra != "" {
				text = strings.TrimRight(text, "\n") + "\n\n" + extra
			}
			if extra := asString(meta["parkedMd"]); extra != "" {
				text = strings.TrimRight(text, "\n") + "\n\n" + extra
			}
			if extra := asString(meta["absentMd"]); extra != "" {
				text = strings.TrimRight(text, "\n") + "\n\n" + extra
			}
			_ = os.WriteFile(filepath.Join(dir, "export-paste.md"), []byte(text), 0o644)
		}
		writeJSON(w, map[string]any{"text": text})
	})

	// POST /api/quit：干净退出（WebView2 不可用、走系统浏览器回落时的唯一退出入口，P2-5）
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		select {
		case quitRequested <- struct{}{}:
		default:
		}
		writeJSON(w, map[string]any{"ok": true})
	})

	// GET /api/update/check：查最新版本；网络异常也返回 ok:false，不抛 500（避免 UI 噪音）
	mux.HandleFunc("/api/update/check", func(w http.ResponseWriter, r *http.Request) {
		if !allowLocalOnly(w, r, port) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		info, err := checkUpdate(ctx)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "info": info})
	})

	// POST /api/update/download：只下载并落 pending.json（对应「稍后」：下次启动自动装）
	mux.HandleFunc("/api/update/download", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		info, err := checkUpdate(ctx)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if !info.HasNew || info.AssetURL == "" {
			writeJSON(w, map[string]any{"ok": false, "error": "没有可下载的新版本"})
			return
		}
		p, err := downloadPendingUpdate(ctx, info)
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "pending": true, "version": p.Version})
	})

	// POST /api/update/apply：「立即升级」——确保包已就绪 → 起 detached 助手 → 本进程 400ms 后退出
	mux.HandleFunc("/api/update/apply", func(w http.ResponseWriter, r *http.Request) {
		if !requireSameOrigin(w, r, port) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		target, err := exePath()
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if _, ok := havePending(); !ok {
			info, err := checkUpdate(ctx)
			if err != nil {
				writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if !info.HasNew || info.AssetURL == "" {
				writeJSON(w, map[string]any{"ok": false, "error": "没有可安装的新版本"})
				return
			}
			if _, err := downloadPendingUpdate(ctx, info); err != nil {
				writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		if err := spawnApplyHelper(target); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": "启动升级助手失败: " + err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "restarting": true})
		go func() {
			time.Sleep(400 * time.Millisecond)
			select {
			case quitRequested <- struct{}{}:
			default:
			}
		}()
	})

	return mux
}

// streamSSE 把 hub 事件写给客户端：先补发 since 之后的积压，再实时转发。
func streamSSE(w http.ResponseWriter, sid string, since int) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := globalHub.subscribe(since)
	defer unsub()

	writeSSE := func(e Event) {
		data, _ := json.Marshal(e)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}

	// 终态事件后关闭流（会话结束）
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return
			}
			writeSSE(e)
			if e.Type == "done" || e.Type == "stopped" || e.Type == "error" {
				return
			}
		case <-time.After(15 * time.Second):
			// 心跳注释行，保持连接（EventSource 自动重连）
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// writeSSE 帧（备用，当前直接内联在 streamSSE）
func writeSSEFrame(w io.Writer, e Event) {
	data, _ := json.Marshal(e)
	fmt.Fprintf(w, "data: %s\n\n", data)
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// asBool 把 meta 里的布尔值安全取出（JSON 反序列化为 bool）。
func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

// sessionTimeOf 把 meta.startedAt（RFC3339）解析为可比较的 Unix 纳秒；解析失败返回 0。
func sessionTimeOf(s string) int64 {
	if s == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixNano()
	}
	return 0
}

func contextWithTimeout(d time.Duration) (context.Context, func()) {
	return context.WithTimeout(context.Background(), d)
}

// serveStatic 内嵌 UI 静态资源
func serveStatic(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		http.Error(w, "ui embed failed", http.StatusInternalServerError)
		return
	}
	// 路径清理：防目录穿越
	name := strings.TrimPrefix(r.URL.Path, "/ui/")
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		name = "index.html"
	}
	if strings.Contains(name, "..") || strings.ContainsAny(name, "\\") {
		http.NotFound(w, r)
		return
	}
	file, err := sub.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	if name == "index.html" {
		// 注入版本号，供 UI 顶栏展示（单一来源 version.go，避免 UI 兜底硬编码）
		data, err := io.ReadAll(file)
		if err != nil {
			http.Error(w, "ui read failed", http.StatusInternalServerError)
			return
		}
		script := "<script>window.AITEAMWORK_VERSION=\"" + Version + "\"</script>"
		html := string(data)
		if strings.Contains(html, "</head>") {
			html = strings.Replace(html, "</head>", script+"</head>", 1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(html))
		return
	}

	// 非 index 资源同样禁缓存（pi 审核 P2-3）：绿色版单 exe 内嵌 UI，
	// 更新替换 exe 后若浏览器沿用旧缓存，用户看到的还是旧界面。
	w.Header().Set("Cache-Control", "no-store")
	stat, _ := file.Stat()
	// 开发期热调试友好：每次读盘（M0 规模可忽略）
	http.ServeContent(w, r, name, stat.ModTime(), file.(io.ReadSeeker))
}

// allowLocalOnly §8 闸②：仅放行本机 UI 来源（Host 指向 127.0.0.1:<本端口>，
// Origin 为空或同源），拒绝非本机页面的跨站请求。
func allowLocalOnly(w http.ResponseWriter, r *http.Request, port int) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host != "127.0.0.1" && host != "localhost" {
		http.Error(w, "forbidden: non-local Host", http.StatusForbidden)
		return false
	}
	// pi 审核 P3：X-Local-Port 头已删除——内嵌 UI 从未发送该头，「缺失即放行」
	// 等于没有校验，反而给虚假安全感。本机来源判定完全由上面的 Host 白名单
	// 与下面的 Origin 同源校验负责（纵深防御由 requireSameOrigin 对写端点加强）。
	origin := r.Header.Get("Origin")
	if origin != "" {
		// Origin 必须同源（127.0.0.1:<本端口> / localhost:<本端口>）。
		// 注意：SplitHostPort 对无端口的 Origin（如 https://evil.example）会解析失败，
		// 此时不能跳过校验——按 host-only 解析，host 非本机照样拒。
		u := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
		ohost, oport, err := net.SplitHostPort(u)
		if err != nil {
			ohost = u
			oport = ""
		}
		if ohost != "127.0.0.1" && ohost != "localhost" {
			http.Error(w, "forbidden: cross-origin request", http.StatusForbidden)
			return false
		}
		// Origin 端口必须与本端口一致：只校验主机名会让 127.0.0.1:其他端口的页面蒙混过关
		if oport != "" && oport != strconv.Itoa(port) {
			http.Error(w, "forbidden: origin port mismatch", http.StatusForbidden)
			return false
		}
	}
	return true
}

// requireSameOrigin §8 闸②加强（Codex 审核 P0-2）：写操作端点必须携带同源 Origin。
// 浏览器对跨站 fetch/表单必带 Origin，但导航类攻击（<form> 提交、<img> 触发的 GET）不带；
// 嵌入 UI 与页面同源，fetch/EventSource 天然带 Origin，故强制要求不伤正常使用。
func requireSameOrigin(w http.ResponseWriter, r *http.Request, port int) bool {
	if !allowLocalOnly(w, r, port) {
		return false
	}
	if r.Header.Get("Origin") == "" {
		http.Error(w, "forbidden: missing Origin on mutating request", http.StatusForbidden)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
