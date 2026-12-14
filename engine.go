package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// engine.go：接力调度 + SSE 事件 hub（§7.2 / §3.1）。
// M1 只做 relay；圆桌（M3）在同文件扩展 runRoundtable。

// Event 每条 SSE 事件带自增 seq（断线续传：客户端带 since=<lastSeq> 重连）。
type Event struct {
	Seq  int    `json:"seq"`
	Type string `json:"type"`
	Data any    `json:"data"`
}

type hubClient struct {
	ch chan Event
}

type hub struct {
	mu      sync.Mutex
	clients map[*hubClient]struct{}
	log     []Event // 环形保留最近 2000 条，供重连补发
	seq     int     // 独立单调计数器：裁剪 log 不动它，seq 永远唯一递增（断线续传的锚）
}

var globalHub = &hub{clients: map[*hubClient]struct{}{}}

// publish 广播事件并分配 seq（写入顺序 = seq 顺序，便于续传对齐）。
func (h *hub) publish(typ string, data any) Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	e := Event{Seq: h.seq, Type: typ, Data: data}
	h.log = append(h.log, e)
	if len(h.log) > 2000 {
		h.log = h.log[len(h.log)-2000:]
	}
	for c := range h.clients {
		select {
		case c.ch <- e:
		default: // 慢客户端丢帧，靠 since 续传补
		}
	}
	return e
}

// subscribe 注册订阅；返回事件流与退订函数。since 之前的按序补发。
func (h *hub) subscribe(since int) (<-chan Event, func()) {
	h.mu.Lock()
	c := &hubClient{ch: make(chan Event, len(h.log)+1)}
	h.clients[c] = struct{}{}
	var backlog []Event
	for _, e := range h.log {
		if e.Seq > since {
			backlog = append(backlog, e)
		}
	}
	h.mu.Unlock()
	// 缓冲区按 backlog 上限预留，补发不会阻塞（读方是本 handler 的读循环）
	for _, e := range backlog {
		c.ch <- e
	}
	return c.ch, func() {
		h.mu.Lock()
		delete(h.clients, c)
		h.mu.Unlock()
	}
}

// resetLog 清空事件积压（新会话开始时调用，B3：避免上一场事件被新会话重放）。
// seq 不清零：单调计数器跨会话保持，断线续传锚点不退化。
func (h *hub) resetLog() {
	h.mu.Lock()
	h.log = nil
	h.mu.Unlock()
}

// Session 一场讨论（同一时刻只跑一场，§14）。
type Session struct {
	ID        string
	Dir       string
	Mode      string // relay | roundtable
	BoardPath string
	Question  string
	Models    []ModelConfig

	mu     sync.Mutex
	cancel context.CancelFunc
	Status string // running | done | stopped | error

	// done 在会话 goroutine 完全收尾（removeSession + 释放 relaySlot）后关闭。
	// 测试等此通道而非轮询 Status：Status 在 finishAs 里先置位，而闸位在 goroutine
	// 的 defer 里才释放——轮询 Status 会早于资源释放返回，下一用例 startSession
	// 会撞「已有一场讨论正在进行」（测试集 flaky 根因）。
	done chan struct{}
}

var (
	sessionsMu sync.Mutex
	sessions   = map[string]*Session{}
)

func getSession(sid string) *Session {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	return sessions[sid]
}

func registerSession(s *Session) {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	sessions[s.ID] = s
}

func removeSession(sid string) {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	delete(sessions, sid)
}

// relaySlot 并发会话闸（§14：同时只跑一场）。容量 1，非阻塞抢锁，
// 拿不到即拒绝新会话，避免两场共用 globalHub 导致事件串味。
var relaySlot = make(chan struct{}, 1)

// newSessionDirFn 可替换（测试注入目录创建失败路径用，B2 回归测试）。
var newSessionDirFn = newSessionDir

// startRelay 接力模式入口（包装 startSession，测试与旧调用兼容）。
func startRelay(cfg *AppConfig, models []ModelConfig, question string) (*Session, error) {
	return startSession(cfg, models, question, "relay")
}

// startSession 创建会话并异步跑指定模式流程（relay §3.1 / roundtable §3.2）。
func startSession(cfg *AppConfig, models []ModelConfig, question, mode string) (*Session, error) {
	if len(models) < 2 {
		return nil, fmt.Errorf("至少需要 2 个模型才能接力，当前 %d 个", len(models))
	}
	select {
	case relaySlot <- struct{}{}:
	default:
		return nil, fmt.Errorf("已有一场讨论正在进行（同时只允许一场，§14），请等待其结束或先停止")
	}
	// B2：抢到闸位后先挂失败释放：MkdirAll/WriteFile 失败时 return 会自动释放，
	// 避免一次失败后闸位泄漏、永久无法开新会话；成功移交给会话 goroutine 后取消。
	handedOff := false
	defer func() {
		if !handedOff {
			<-relaySlot
		}
	}()
	dir := newSessionDirFn()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	sid := filepath.Base(dir)
	boardPath := filepath.Join(dir, "board.md")
	questionPath := filepath.Join(dir, "question.md")

	// question.md：原始问题留档
	if err := os.WriteFile(questionPath, []byte("# 问题\n\n"+question+"\n"), 0o644); err != nil {
		return nil, err
	}
	// board.md 种子：问题头（只增不改，后续全部靠锚点追加）
	appendBoard(boardPath, "# 讨论黑板\n\n## 问题\n"+question+"\n\n")

	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		ID: sid, Dir: dir, Mode: mode, BoardPath: boardPath,
		Question: question, Models: models,
		cancel: cancel, Status: "running", done: make(chan struct{}),
	}
	registerSession(s)
	writeMeta(dir, map[string]any{
		"id": sid, "question": question, "mode": mode,
		"startedAt": time.Now().Format(time.RFC3339),
		"models":    modelIDs(models),
	})
	// B3：单会话设计，新会话开始时清空事件积压，避免上一场事件被新会话重放；
	// seq 不清零（单调计数器跨会话保持，断线续传锚点不退化）。
	globalHub.resetLog()
	handedOff = true // 闸位移交给会话 goroutine 释放
	go func() {
		// defer 逆序执行：removeSession → 释放闸位 → close(done)。
		// done 是「会话完全收尾（含闸位释放）」的信号，测试等它而非轮询 Status。
		defer func() { close(s.done) }()
		defer func() { <-relaySlot }() // 会话结束（含停止/出错）释放闸位
		defer removeSession(sid)
		switch s.Mode {
		case "roundtable":
			runRoundtable(ctx, s, cfg)
		default:
			runRelay(ctx, s, cfg)
		}
	}()
	return s, nil
}

func modelIDs(models []ModelConfig) []string {
	out := make([]string, 0, len(models))
	for _, m := range models {
		out = append(out, m.ID)
	}
	return out
}

// runRelay 接力主流程：首轮 A→B→C 顺序发言；可选第 2 轮修订 + 综合结论。
func runRelay(ctx context.Context, s *Session, cfg *AppConfig) {
	hub := globalHub
	models := s.Models

	// 缺席（§3.4）：单模型宕掉不中断整场，标注后继续；全员缺席才判失败
	absent := map[string]string{}
	noteAbsent := func(m ModelConfig, msg string) {
		absent[m.ID] = msg
		hub.publish("absent", map[string]any{"speaker": m.ID, "name": m.Name, "message": msg})
	}

	// Round 1：顺序发言，后手看全部前文（§3.1）
	hub.publish("round_start", map[string]any{"round": 1, "speakers": modelIDs(models)})
	for _, m := range models {
		if ctx.Err() != nil {
			finishAs(s, "stopped", hub)
			return
		}
		if msg := speak(ctx, s, m, 1, 0, cfg.Settings.TimeoutSec, cfg.Settings.Language, hub); msg != "" {
			noteAbsent(m, msg)
		}
	}
	hub.publish("round_end", map[string]any{"round": 1})

	// Round 2（可配）：前 N-1 位修订自己上一版（rev=1 追加块），
	// 最后一位综合结论（§3.1）
	if ctx.Err() != nil {
		finishAs(s, "stopped", hub)
		return
	}
	if len(absent) == len(models) {
		// 全员缺席：没有任何内容可总结，如实报错（不假装跑完）
		mergeMeta(s.Dir, map[string]any{"absent": absent})
		finishAs(s, "error", hub)
		return
	}
	if cfg.Settings.EnableRevision && cfg.Settings.MaxRounds >= 2 {
		hub.publish("round_start", map[string]any{"round": 2, "speakers": modelIDs(models)})
		for i, m := range models {
			if ctx.Err() != nil {
				finishAs(s, "stopped", hub)
				return
			}
			if _, bad := absent[m.ID]; bad {
				continue // 上轮已缺席：本轮不再烧一次超时
			}
			// 最后一位：综合结论（不带 rev）
			if i == len(models)-1 {
				if msg := speak(ctx, s, m, 2, 0, cfg.Settings.TimeoutSec, cfg.Settings.Language, hub); msg != "" {
					noteAbsent(m, msg)
					continue
				}
				hub.publish("final", map[string]any{"speaker": m.ID})
			} else {
				// 其余：修订上一版（rev=1 追加，原稿保留）
				if msg := speak(ctx, s, m, 2, 1, cfg.Settings.TimeoutSec, cfg.Settings.Language, hub); msg != "" {
					noteAbsent(m, msg)
				}
			}
		}
		hub.publish("round_end", map[string]any{"round": 2})
	} else {
		// 未开修订轮：首轮最后一位发言即结论（若其缺席则无结论，已如实标注）
		last := models[len(models)-1]
		if _, bad := absent[last.ID]; !bad {
			hub.publish("final", map[string]any{"speaker": last.ID})
		}
	}
	if len(absent) > 0 {
		mergeMeta(s.Dir, map[string]any{"absent": absent})
	}
	finishAs(s, "done", hub)
}

// maxSpeakAttempts 单次发言最多尝试次数（含首次）。重试共享同一个超时预算：
// timeoutSec 是整次发言的上限，绝不因重试而重置（否则最坏退化成 timeoutSec×3）。
const maxSpeakAttempts = 3

// speakCore 流式发言核心：拼 prompt（systemPrompt/contextText 由调用方按模式准备）
// → 流式调用（同一预算内可重试）→ 追加锚点块 → usage 累加。ok=false 表示出错或取消。
func speakCore(ctx context.Context, s *Session, m ModelConfig, round, rev int, timeoutSec int, language, systemPrompt, contextText string, hub *hub) (string, bool) {
	body, errMsg := speakCoreErr(ctx, s, m, round, rev, timeoutSec, language, systemPrompt, contextText, hub)
	return body, errMsg == ""
}

// speakCoreErr 同 speakCore，但透出失败原因（缺席披露要让用户看到 error 原文，§3.4）。
// 重试规则：只重试"一个字都没流出去"的失败——已产生 delta 的失败不重试，
// 否则 UI 会重复渲染，且与黑板 append-only 的"一段发言一个锚点块"语义冲突。
func speakCoreErr(ctx context.Context, s *Session, m ModelConfig, round, rev int, timeoutSec int, language, systemPrompt, contextText string, hub *hub) (string, string) {
	hub.publish("speaker_start", map[string]any{
		"speaker": m.ID, "name": m.Name, "round": round, "rev": rev,
	})

	// 整次发言的超时预算（settings.timeoutSec）：所有尝试共用，不重置
	speakCtx, cancel := context.WithTimeout(ctx, time.Duration(maxInt(timeoutSec, 30))*time.Second)
	defer cancel()

	adapter := newAdapter(m.Provider)
	if adapter == nil {
		msg := fmt.Sprintf("provider %q 尚未支持（M4）", m.Provider)
		hub.publish("error", map[string]any{"speaker": m.ID, "message": msg})
		return "", msg
	}

	lastErr := ""
	for attempt := 1; attempt <= maxSpeakAttempts; attempt++ {
		if attempt > 1 {
			hub.publish("retry", map[string]any{
				"speaker": m.ID, "attempt": attempt, "max": maxSpeakAttempts, "message": lastErr,
			})
			// 退避（不越过整体预算）
			select {
			case <-speakCtx.Done():
			case <-time.After(time.Duration(300*(attempt-1)) * time.Millisecond):
			}
		}

		var (
			accText   []string
			accReason []string
		)
		res, err := adapter.Stream(speakCtx, ChatRequest{
			System:    systemPrompt,
			Messages:  []Message{{Role: "user", Content: contextText}},
			MaxTokens: 4096,
		}, m, func(d Delta) {
			if d.Text != "" {
				accText = append(accText, d.Text)
				hub.publish("delta", map[string]any{"speaker": m.ID, "text": d.Text})
			}
			if d.Reasoning != "" {
				accReason = append(accReason, d.Reasoning)
				hub.publish("reasoning_delta", map[string]any{"speaker": m.ID, "reasoning": d.Reasoning})
			}
		})
		if err != nil {
			// 用户停止：发 stopped 语义事件（终态 stopped 而非 error，§5 用户中断）
			if speakCtx.Err() == context.Canceled && ctx.Err() != nil {
				hub.publish("stopped", map[string]any{"speaker": m.ID, "message": "已停止"})
				return "", "已停止"
			}
			lastErr = err.Error()
			if speakCtx.Err() == context.DeadlineExceeded {
				lastErr = "发言超时（" + fmt.Sprint(timeoutSec) + "s）"
				break // 预算已耗尽，重试只会再烧一次
			}
			if len(accText) > 0 || len(accReason) > 0 {
				break // 已经流出去的内容无法回收，重试会造成重复渲染
			}
			continue
		}

		body := res.Text
		if body == "" {
			body = joinStrings(accText)
		}
		// 上游空响应（200 但正文为空：错误体/拒答）：写空段会假报成功，按失败处理（P2-4，可重试）
		if res.Text == "" && len(accText) == 0 {
			lastErr = "上游返回空响应（错误体或拒答），本次发言失败"
			continue
		}
		usage := res.Usage
		if usage.TotalTokens == 0 {
			usage = Usage{
				PromptTokens:     estimateTokens(systemPrompt + contextText),
				CompletionTokens: estimateTokens(body),
			}
			usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
		}

		// 追加锚点块（只增不改；rev>0 = 修订版，原稿永久保留，§2 规则 3）
		// 只在成功路径写一次：重试绝不重复写黑板（append-only 一旦重复就是两段发言）
		anchor := fmt.Sprintf("<!-- at:round=%d speaker=%s role=%s", round, m.ID, personaRole(m.Persona))
		if rev > 0 {
			anchor += fmt.Sprintf(" rev=%d", rev)
		}
		anchor += " -->\n"
		appendBoard(s.BoardPath, anchor+body+"\n\n")

		hub.publish("speaker_end", map[string]any{
			"speaker": m.ID, "usage": usage, "chars": len(body),
		})

		// usage 累加进 meta（串行更新，§7.2）
		accumulateUsage(s.Dir, m.ID, usage)
		return body, ""
	}

	if ctx.Err() != nil {
		hub.publish("stopped", map[string]any{"speaker": m.ID, "message": "已停止"})
		return "", "已停止"
	}
	hub.publish("error", map[string]any{
		"speaker": m.ID, "message": lastErr, "attempts": maxSpeakAttempts,
	})
	return "", lastErr
}

// speak 接力发言：读黑板 → 接力上下文视图 → speakCoreErr。
// 返回 "" 表示成功；否则为失败原因（调用方据此标记缺席并继续，§3.4）。
func speak(ctx context.Context, s *Session, m ModelConfig, round, rev int, timeoutSec int, language string, hub *hub) string {
	// 读黑板（引擎代读，§2 规则 1）→ 过滤出接力上下文视图
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		msg := "读取黑板失败: " + err.Error()
		hub.publish("error", map[string]any{"speaker": m.ID, "message": msg})
		return msg
	}
	speeches := parseBoard(string(data))
	contextText := buildRelayContext(s.Question, speeches)
	_, errMsg := speakCoreErr(ctx, s, m, round, rev, timeoutSec, language,
		buildSystemPrompt(m, round, rev, language), contextText, hub)
	return errMsg
}

// abortRelay 发言失败收尾：用户停止 → stopped，其余 → error（M2 停止正确性）。
func abortRelay(ctx context.Context, s *Session, hub *hub) {
	if ctx.Err() != nil {
		finishAs(s, "stopped", hub)
		return
	}
	finishAs(s, "error", hub)
}

// finishAs 会话收尾：更新状态 + meta，写终态事件。
func finishAs(s *Session, status string, hub *hub) {
	s.mu.Lock()
	s.Status = status
	s.mu.Unlock()
	// 写 meta 必须在 publish 之前：done 事件到达时 UI 会立刻 loadSessions()，
	// 若 meta 尚未落盘，total 等字段会读到旧值（搭子复验观察 3）。
	mergeMeta(s.Dir, map[string]any{"status": status, "finishedAt": time.Now().Format(time.RFC3339)})
	hub.publish(status, map[string]any{
		"session": s.ID,
		"status":  status,
		"dir":     s.Dir,
	})
}

// buildSystemPrompt 人设 + 语言 + 输出说明（§8 提示词外置，M1 内嵌默认）。
func buildSystemPrompt(m ModelConfig, round, rev int, language string) string {
	persona := map[string]string{
		"proposer":    "你是「提案者」：直接给出你的方案或立场，论证具体、可检验。",
		"reviewer":    "你是「审查者」：你的职责是找茬——指出前述方案的风险、漏洞与反例，必须认真反驳，不要客气。",
		"synthesizer": "你是「综合者」：综合各方观点，给出最终结论与行动建议。",
	}[m.Persona]
	if persona == "" {
		persona = "你是这场多人讨论的一名成员，请给出你的独立观点。"
	}
	out := fmt.Sprintf(
		"%s\n"+
			"用%s讨论，语气对等、直接。\n"+
			"你的正文可以自由使用 Markdown（### 标题、代码围栏、列表都行），\n"+
			"引擎按机器锚点切分记录，你的排版不会破坏讨论结构。\n",
		persona, languageName(language))
	if rev > 0 {
		out += "这是第二轮：请你认真修订你自己上一版的立场（指出哪里想错了、哪里要坚持），给出修订后的版本。\n"
	}
	return out
}

func languageName(lang string) string {
	if lang == "en" {
		return "English"
	}
	return "中文"
}

func personaRole(p string) string {
	if p == "" {
		return "member"
	}
	return p
}

func joinStrings(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 && !endsWith(p, "\n") && !endsWith(p, " ") {
			out += " "
		}
		out += p
	}
	return out
}

func endsWith(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// accumulateUsage meta.json 的 usage 累加（读改写走同一写者通道）。
func accumulateUsage(dir, modelID string, u Usage) {
	m := readMeta(dir)
	models, _ := m["models"].(map[string]any)
	if models == nil {
		models = map[string]any{}
	}
	cur, _ := models[modelID].(map[string]any)
	if cur == nil {
		cur = map[string]any{}
	}
	acc := Usage{
		PromptTokens:     getInt(cur, "promptTokens") + u.PromptTokens,
		CompletionTokens: getInt(cur, "completionTokens") + u.CompletionTokens,
	}
	acc.TotalTokens = acc.PromptTokens + acc.CompletionTokens
	models[modelID] = map[string]any{
		"promptTokens":     acc.PromptTokens,
		"completionTokens": acc.CompletionTokens,
		"totalTokens":      acc.TotalTokens,
	}
	total, _ := m["total"].(map[string]any)
	if total == nil {
		total = map[string]any{}
	}
	tp := getInt(total, "promptTokens") + u.PromptTokens
	tc := getInt(total, "completionTokens") + u.CompletionTokens
	mergeMeta(dir, map[string]any{"models": models, "total": map[string]any{
		"promptTokens":     tp,
		"completionTokens": tc,
		"totalTokens":      tp + tc,
	}})
}

// readMeta 读 meta.json；缺失或损坏返回空 map（meta 是可重建的摘要，读失败不报错）。
func readMeta(dir string) map[string]any {
	m := map[string]any{}
	if data, err := os.ReadFile(filepath.Join(dir, "meta.json")); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

// metaMu 串行化 meta 的「读-改-写」：圆桌并行发言时多个 speaker_end 会同时 mergeMeta，
// 不加锁就可能读到半途版本再整写，把 question/mode 等基础字段抹掉（实测 meta.mode 变 nil）。
var metaMu sync.Mutex

// mergeMeta 读现有 meta、合并 patch（顶层 key 覆盖）、再原子整写（B1）。
// writeMeta 是整写：finishAs/accumulateUsage 直接传 patch 会把
// question/mode/models/total/startedAt 等已有字段抹掉，必须走 merge。
func mergeMeta(dir string, patch map[string]any) {
	metaMu.Lock()
	defer metaMu.Unlock()
	m := readMetaStable(dir)
	for k, v := range patch {
		m[k] = v
	}
	writeMeta(dir, m)
}

// readMetaStable：writeMeta 用临时文件 + rename 落盘，rename 覆盖的瞬间在 Windows 上
// 读到 sharing violation 属正常现象；读失败但文件仍在时短暂重试，绝不当成「没有 meta」，
// 否则整写只剩 patch，question/mode/startedAt 这些基础字段会一起丢。
func readMetaStable(dir string) map[string]any {
	path := filepath.Join(dir, "meta.json")
	for i := 0; i < 5; i++ {
		data, err := os.ReadFile(path)
		if err == nil {
			m := map[string]any{}
			if json.Unmarshal(data, &m) == nil {
				return m
			}
		} else if os.IsNotExist(err) {
			return map[string]any{}
		}
		time.Sleep(2 * time.Millisecond)
	}
	return readMeta(dir)
}

func getInt(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}
