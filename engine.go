package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// isSessionLive 会话是否仍在运行（v0.11.7）：/api/sessions 用它上报实时状态，
// 前端据此发现「UI 以为在跑、服务端其实已结束」并自愈（不再卡假进行中）。
func isSessionLive(sid string) bool {
	s := getSession(sid)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Status == "running"
}

// relaySlot 并发会话闸（§14：同时只跑一场）。容量 1，非阻塞抢锁，
// 拿不到即拒绝新会话，避免两场共用 globalHub 导致事件串味。
var relaySlot = make(chan struct{}, 1)

// newSessionDirFn 可替换（测试注入目录创建失败路径用，B2 回归测试）。
var newSessionDirFn = newSessionDir

// titleGenFn 短标题生成入口（包级可变，单测在 TestMain 里置 nil 关闭）：
// 生成短标题要额外调用一次模型，会干扰按「调用次数 / 响应顺序」断言的 stub 测试。
var titleGenFn = generateShortTitle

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
		if titleGenFn != nil { // v0.11.13 短标题：第一个模型概括问题（异步，不阻塞讨论）
			go titleGenFn(s, cfg)
		}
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

// shortTitleMaxRunes 侧栏标题最多显示的字符数（用户口径：「十几个字」）。
const shortTitleMaxRunes = 16

// generateShortTitle v0.11.13：用第一个模型的能力把问题概括成十几个字的短标题，
// 侧栏会话条目单行显示（不再把整段问题挤在窄侧栏里）。
// 异步执行不阻塞讨论开跑；任何失败都回退为「问题截断」，侧栏总有可读标题。
// 结果落 meta.shortTitle（侧栏刷新后仍是短标题），并广播 title 事件让 UI 实时更新。
func generateShortTitle(s *Session, cfg *AppConfig) {
	title := ""
	if len(s.Models) > 0 {
		if m := s.Models[0]; m.APIKey != "" {
			if adapter := newAdapter(m.Provider); adapter != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				res, err := adapter.Stream(ctx, ChatRequest{
					System:    "你是标题助手。把用户的问题概括成一个简洁的短标题（中文不超过 15 个字，英文不超过 8 个词）。只输出标题本身：不要引号、不要书名号、不要解释、不要换行。",
					Messages:  []Message{{Role: "user", Content: s.Question}},
					MaxTokens: 256,
				}, m, func(Delta) {})
				cancel()
				if err == nil {
					title = cleanShortTitle(res.Text)
				}
			}
		}
	}
	if title == "" {
		title = fallbackShortTitle(s.Question)
	}
	if title == "" {
		return
	}
	mergeMeta(s.Dir, map[string]any{"shortTitle": title})
	globalHub.publish("title", map[string]any{"session": s.ID, "shortTitle": title})
}

// cleanShortTitle 清洗模型返回的标题：取首行、去包裹符号与「标题：」前缀、按字符截断。
// 顺序有讲究：先剥掉 ** / 「」 这类包裹，再剥「标题：」前缀，否则 `**标题：xxx**` 剥不干净。
func cleanShortTitle(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	trimClutter := func(v string) string {
		return strings.Trim(strings.TrimSpace(v), " \t\"'“”‘’「」『』《》〈〉【】[]()（）*#`~：:。.、，,！!？?")
	}
	s = trimClutter(s)
	for _, p := range []string{"短标题：", "短标题:", "标题：", "标题:", "Title:", "title:", "Title：", "Short title:", "Short title："} {
		if strings.HasPrefix(s, p) {
			s = trimClutter(strings.TrimPrefix(s, p))
		}
	}
	return truncateRunes(s, shortTitleMaxRunes)
}

// fallbackShortTitle 模型不可用/失败时的兜底：问题压成一行后截断。
func fallbackShortTitle(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	return truncateRunes(q, shortTitleMaxRunes)
}

// runRelay 快速模式四段式（§3.1 v1.3）：段1 A → 段2 B → 段3 C → 段4 A（主席收口）。
// N 个模型时：段1..段N 顺序发言（round=1），第 N+1 段由段1 的模型收口（round=2 rev=0）。
// N=3 时固定 4 段 / 4 次调用；旧稿是 6 次（含第 2 轮修订），v1.3 取消修订轮。
func runRelay(ctx context.Context, s *Session, cfg *AppConfig) {
	hub := globalHub
	models := s.Models
	timeoutSec := cfg.Settings.TimeoutSec
	language := cfg.Settings.Language

	// 缺席（§3.4）：单模型宕掉不中断整场，标注后继续；全员缺席才判失败
	absent := map[string]string{}
	noteAbsent := func(m ModelConfig, msg string) {
		absent[m.ID] = msg
		hub.publish("absent", map[string]any{"speaker": m.ID, "name": m.Name, "message": msg})
	}

	// formatNote 快速模式的格式瑕疵一律降级（§3.1：不补问、不重试、不丢正文），
	// 但"不视为已完成处置"——主席仍须覆盖该议题，导出要披露。
	var formatNotes []map[string]any
	formatNote := func(speaker string, notes []string) {
		if len(notes) == 0 {
			return
		}
		payload := map[string]any{"speaker": speaker, "notes": notes}
		formatNotes = append(formatNotes, payload)
		hub.publish("format_note", payload)
	}

	// v0.11.13 联网搜索（用户实测反馈）：一场共享一次检索效果不好——开头没搜到内容，
	// 后面所有模型都在瞎猜。改为每个模型发言前各自检索一遍（见 searchForSpeaker），
	// 检索块只注入该模型本段的提示词，某段检索失败也只降级该段。

	// 段1..段N：顺序发言（round=1）。段1 = 开题，其余 = 三小节增删改。
	// relay=true：UI 用「依次发言」横幅而不是「第 1 轮开始」（快速模式没有轮次概念，v0.11.0）。
	hub.publish("round_start", map[string]any{"round": 1, "speakers": modelIDs(models), "relay": true})
	assigned := []ChangeItem{}
	for i, m := range models {
		if ctx.Err() != nil {
			mergeMeta(s.Dir, map[string]any{"absent": absent})
			finishAs(s, "stopped", hub)
			return
		}
		kind := relayKindCritique
		if i == 0 {
			kind = relayKindOpening
		}
		seg := relaySegment{Index: i + 1, Total: len(models), Kind: kind}
		searchBlock := searchForSpeaker(s, m, cfg, hub) // v0.11.13：每个模型各自检索一遍，只注入本段
		body, errMsg := speakRelay(ctx, s, m, 1, 0, timeoutSec, language, seg, nil, searchBlock, hub)
		if errMsg != "" {
			noteAbsent(m, errMsg)
			continue
		}
		if kind != relayKindCritique {
			continue // 段1 不产 changes，不解析
		}
		sec := parseRelaySections(body)
		notes := sec.Notes
		if len(sec.Missing) > 0 {
			notes = append([]string{"缺少小节：" + strings.Join(sec.Missing, "、") + "（格式未达标，正文保留）"}, notes...)
		}
		formatNote(m.ID, notes)
		// 截断已在 parseRelaySections 内完成，这里才赋号（顺序不能颠倒，见 §4.3）
		assigned = append(assigned, numberChanges(m.ID, relayLetter(seg.Index), sec.Changes)...)
	}
	hub.publish("round_end", map[string]any{"round": 1, "relay": true})

	if ctx.Err() != nil {
		mergeMeta(s.Dir, map[string]any{"absent": absent})
		finishAs(s, "stopped", hub)
		return
	}
	if len(absent) == len(models) {
		// 全员缺席：没有任何内容可总结，如实报错（不假装跑完）
		mergeMeta(s.Dir, map[string]any{"absent": absent})
		finishAs(s, "error", hub)
		return
	}

	// 段N+1：主席收口（round=2 rev=0）。主席 = 段1 的模型；
	// 主席缺席则顺延下一位在场模型（§3.3），chairByRound 记进 meta（§4.3）。
	chair := models[0]
	if _, bad := absent[chair.ID]; bad {
		for _, m := range models {
			if _, miss := absent[m.ID]; !miss {
				chair = m
				break
			}
		}
	}

	undisposed := []string{}
	disposals := []ChairDisposal{}
	chairOK := false
	// 快速模式（v0.11.0 用户反馈）：主席收口不再发 round=2 的 round_start/round_end——
	// 快速模式 = 模型1→模型2→模型3→模型1总结，一轮即结束，不应出现「第 2 轮」横幅。
	// 黑板锚点仍用 round=2（机读契约：段N+1 主席收口的唯一标识，导出与测试依赖它）。
	seg := relaySegment{Index: len(models) + 1, Total: len(models), Kind: relayKindChair}
	searchBlock := searchForSpeaker(s, chair, cfg, hub) // v0.11.13：主席段也独立检索一遍
	body, errMsg := speakRelay(ctx, s, chair, 2, 0, timeoutSec, language, seg, assigned, searchBlock, hub)
	if errMsg != "" {
		noteAbsent(chair, errMsg)
	} else {
		chairOK = true
		rep := parseChairDisposals(body)
		missing, unknown := validateDisposals(assigned, rep.Disposals)
		disposals = rep.Disposals
		undisposed = missing
		notes := rep.Notes
		if len(unknown) > 0 {
			notes = append(notes, "处置里出现未知编号："+strings.Join(unknown, "、"))
		}
		if len(missing) > 0 {
			notes = append([]string{"未处置：" + strings.Join(missing, "、") + "（格式未达标，正文保留）"}, notes...)
		}
		formatNote(chair.ID, notes)
		hub.publish("final", map[string]any{"speaker": chair.ID})
	}

	patch := map[string]any{
		"relayChanges":     assigned,
		"relayDisposals":   disposals,
		"relayUndisposed":  undisposed,
		"relayFormatNotes": formatNotes,
		"chairByRound":     []map[string]any{{"round": 2, "chair": chair.ID, "ok": chairOK}},
	}
	if len(absent) > 0 {
		patch["absent"] = absent
	}
	mergeMeta(s.Dir, patch)
	finishAs(s, "done", hub)
}

// maxSpeakAttempts 单次发言最多尝试次数（含首次）。重试共享同一个超时预算：
// timeoutSec 是整次发言的上限，绝不因重试而重置（否则最坏退化成 timeoutSec×3）。
const maxSpeakAttempts = 3

// defaultSpeakMaxTokens 单次发言默认最大输出 token。
// v0.11.4：思考型模型的思考内容计入 max_tokens 预算，旧默认 4096 会被思考
// 吃满导致正文为空、误判「空响应」后重试失败（用户场景：glm-5.3 等）。
const defaultSpeakMaxTokens = 8192

// speakMaxTokens 模型配置了 MaxTokens（>0）用模型值，否则用引擎默认。
func speakMaxTokens(m ModelConfig) int {
	if m.MaxTokens > 0 {
		return m.MaxTokens
	}
	return defaultSpeakMaxTokens
}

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
	// 本次发言的 token 预算：模型级 MaxTokens 优先，0 用引擎默认（v0.11.4）。
	maxTokens := speakMaxTokens(m)
	// accText/accReason 提升到函数级：循环外（中断续流 persistPartial）也要读。
	// 内容已流出即 break，不会跨尝试累积；无内容失败时它们保持为空。
	// partialTruncated：本尝试流读取中断（scanner.Err）→ 部分内容落盘时要标「已截断」。
	var (
		accText          []string
		accReason        []string
		partialTruncated bool
	)
	// v0.11.10 帧合并：上游快时每秒数十个 delta，逐帧 publish 会灌满慢客户端订阅缓冲，
	// hub 对慢客户端静默丢帧且连接不报错 → UI 卡「进行中」但卡片全空（用户实测）。
	// 累积（accText/accReason，黑板/partial 语义）不受影响，仅 publish 节流合并（≥50ms 一批）。
	muC := sync.Mutex{}
	pendingText, pendingReason := "", ""
	lastPubAt := time.Now()
	flushPub := func() {
		muC.Lock()
		defer muC.Unlock()
		if pendingText != "" {
			hub.publish("delta", map[string]any{"speaker": m.ID, "text": pendingText})
			pendingText = ""
		}
		if pendingReason != "" {
			hub.publish("reasoning_delta", map[string]any{"speaker": m.ID, "reasoning": pendingReason})
			pendingReason = ""
		}
	}
	defer flushPub() // 任何返回路径前把尾批发出去（正文完整性优先于事件顺序）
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

		// 停滞检测（stall）：上游长时间无新内容时广播 stall 事件，
		// UI 显示「响应缓慢」而不是像死机一样毫无反馈（实测 agnes-ai 流式停滞 ~2min）。
		muStall := sync.Mutex{}
		lastProgress := time.Now()
		stopStall := watchStall(speakCtx, m, hub, timeoutSec, &muStall, &lastProgress)
		res, err := adapter.Stream(speakCtx, ChatRequest{
			System:    systemPrompt,
			Messages:  []Message{{Role: "user", Content: contextText}},
			MaxTokens: maxTokens,
		}, m, func(d Delta) {
			if d.Text != "" {
				accText = append(accText, d.Text)
				muC.Lock()
				pendingText += d.Text
				muC.Unlock()
			}
			if d.Reasoning != "" {
				accReason = append(accReason, d.Reasoning)
				muC.Lock()
				pendingReason += d.Reasoning
				muC.Unlock()
			}
			// 节流合并发布：距上次发布 ≥50ms 且有积压就整批发出（见上方 muC 注释）
			muC.Lock()
			if time.Since(lastPubAt) >= 50*time.Millisecond && (pendingText != "" || pendingReason != "") {
				bt, br := pendingText, pendingReason
				pendingText, pendingReason = "", ""
				lastPubAt = time.Now()
				muC.Unlock()
				if bt != "" {
					hub.publish("delta", map[string]any{"speaker": m.ID, "text": bt})
				}
				if br != "" {
					hub.publish("reasoning_delta", map[string]any{"speaker": m.ID, "reasoning": br})
				}
			} else {
				muC.Unlock()
			}
			muStall.Lock()
			lastProgress = time.Now()
			muStall.Unlock()
		})

		// 本尝试的流已结束：立刻停掉自己的停滞 watcher（pi 审核 P1-4）。
		// 不 defer：defer 会留到函数返回，前几次尝试的 watcher 会在后续
		// 重试期间继续 tick，并用各自的 lastProgress 误报「响应缓慢」。
		stopStall()
		partialTruncated = res.Truncated // 流读取中断：部分内容落盘时标「已截断」
		if err != nil {
			// 用户停止：发 stopped 语义事件（终态 stopped 而非 error，§5 用户中断）
			if speakCtx.Err() == context.Canceled && ctx.Err() != nil {
				persistPartial(s, m, round, rev, joinStrings(accText), joinStrings(accReason), "已停止", partialTruncated)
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
			if len(accReason) > 0 {
				// 思考型模型：思考内容吃满了 max_tokens 预算，正文没额度了。
				// 同预算重试必然再失败，直接给出可操作错误并停止重试（用户可调大该模型 Max Tokens）。
				lastErr = fmt.Sprintf("思考内容占满 token 预算（max_tokens=%d），未产出正文；请在模型设置中调大该模型的 Max Tokens", maxTokens)
				break
			}
			lastErr = "上游返回空响应（错误体或拒答），本次发言失败"
			continue
		}
		usage := res.Usage
		if usage.TotalTokens == 0 {
			usage = Usage{
				PromptTokens:     estimateTokens(systemPrompt + contextText),
				CompletionTokens: estimateTokens(body),
				Estimated:        true,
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
	// 中断续流：已流出的正文不再静默丢弃——写入黑板并标注中断（导出/回看仍可见）。
	if len(accText) > 0 || len(accReason) > 0 {
		persistPartial(s, m, round, rev, joinStrings(accText), joinStrings(accReason), firstNonEmpty(lastErr, "上游连接中断"), partialTruncated)
	}
	hub.publish("error", map[string]any{
		"speaker": m.ID, "message": lastErr, "attempts": maxSpeakAttempts,
		"truncated": partialTruncated, // 部分内容已落盘且被截断（pi 审核 P3）
	})
	return "", lastErr
}

// persistPartial 中断续流：把已收到的部分内容写入黑板（带中断标注）。
// 黑板 append-only：中断的发言也是一段完整记录，导出与回看都可见。
func persistPartial(s *Session, m ModelConfig, round, rev int, text, reason, why string, truncated bool) {
	body := text
	if body == "" {
		body = reason // 只有思考没有正文时，至少保留思考痕迹
	}
	if body == "" {
		return
	}
	anchor := fmt.Sprintf("<!-- at:round=%d speaker=%s role=%s", round, m.ID, personaRole(m.Persona))
	if rev > 0 {
		anchor += fmt.Sprintf(" rev=%d", rev)
	}
	anchor += " -->\n"
	note := "\n\n> ⚠ 发言中断（" + why + "），以上为已收到的部分内容。"
	if truncated {
		note = "…（已截断）\n\n> ⚠ 输出流被截断（" + why + "），以上为已收到的部分内容。"
	}
	appendBoard(s.BoardPath, anchor+body+note+"\n\n")
}

// watchStall 停滞检测：发言过程中超过 stallIdle 无任何新内容时，
// 广播 stall 事件（UI 显示「响应缓慢」而不是像死机一样毫无反馈）。
// 返回停止函数（调用方 defer，发言结束即停）。
func watchStall(ctx context.Context, m ModelConfig, hub *hub, timeoutSec int,
	mu *sync.Mutex, last *time.Time) func() {
	const stallIdle = 45 * time.Second
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				mu.Lock()
				idle := time.Since(*last)
				mu.Unlock()
				if idle >= stallIdle {
					hub.publish("stall", map[string]any{
						"speaker": m.ID, "idleSec": int(idle.Seconds()), "timeoutSec": maxInt(timeoutSec, 30),
					})
				}
			}
		}
	}()
	return func() { close(stop); <-done }
}

// speakRelay 快速模式单段发言：读黑板 → 段提示词 → speakCoreErr。
// 与旧 speak 的区别：**返回正文**（调用方要解析三小节 / 主席处置），
// 并按段类型切换提示词。返回 (body, "") 表示成功。
func speakRelay(ctx context.Context, s *Session, m ModelConfig, round, rev, timeoutSec int,
	language string, seg relaySegment, pending []ChangeItem, searchBlock string, hub *hub) (string, string) {
	// 读黑板（引擎代读，§2 规则 1）→ 过滤出接力上下文视图
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		msg := "读取黑板失败: " + err.Error()
		hub.publish("error", map[string]any{"speaker": m.ID, "message": msg})
		return "", msg
	}
	contextText := buildRelayContext(s.Question, parseBoard(string(data)))
	return speakCoreErr(ctx, s, m, round, rev, timeoutSec, language,
		buildRelayPrompt(m, seg, language, pending, searchBlock), contextText, hub)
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

// relaySegmentKind 快速模式的段类型（§3.1 四段式）：
// 段1 开题 → 段2..段N 增删改 → 段N+1 主席收口。
type relaySegmentKind int

const (
	relayKindOpening relaySegmentKind = iota
	relayKindCritique
	relayKindChair
)

// relaySegment 段的元信息。Index 从 1 起；Total 是发言模型数（不含主席段）。
type relaySegment struct {
	Index int
	Total int
	Kind  relaySegmentKind
}

// buildRelayPrompt 快速模式段提示词（§3.1 + §4.3）。
// 三小节标题与处置格式是**机器契约**：固定字面量、不随输出语言变化，
// 与 `aiteamwork-verdict` 围栏名同理——否则英文模式要先翻译再解析。
func buildRelayPrompt(m ModelConfig, seg relaySegment, language string, pending []ChangeItem, searchBlock string) string {
	var b strings.Builder
	b.WriteString(personaText(m))
	b.WriteString(fmt.Sprintf("\n用%s回答，语气对等、直接。\n", languageName(language)))
	b.WriteString("你的正文可以自由使用 Markdown（### 标题、代码围栏、列表都行），引擎按机器锚点切分记录，你的排版不会破坏讨论结构。\n\n")

	switch seg.Kind {
	case relayKindOpening:
		b.WriteString(fmt.Sprintf("这是本场讨论的第 1 段（共 %d 段，最后由你收口）。\n", seg.Total+1))
		b.WriteString("你是第一个发言的人，没有前文可参考——请**自由发挥、独立作答**。请只输出三件事，不要客套：\n")
		b.WriteString("1. 你的立场或方案（明确回答原始问题）；\n2. 关键依据（要可检验，不要空泛；有检索结果就引用来源）；\n3. 你自己最不确定的一点。\n")
	case relayKindCritique:
		b.WriteString(fmt.Sprintf("这是本场讨论的第 %d 段（共 %d 段）。前面已有发言（见上下文）。\n", seg.Index, seg.Total+1))
		b.WriteString("按下面两步作答，**先独立思考，再对照前文**——不要一上来就点评前文，也不要只在前文的框架里做小修补：\n\n")
		b.WriteString("**第一步：我自己的判断（不看前文也要能独立成立）**\n")
		b.WriteString("1. 你自己对原始问题的回答或方案；\n2. 你自己的关键依据（可检验；有检索结果就引用来源）；\n3. 你自己最不确定的一点。\n\n")
		b.WriteString("**第二步：对照前文，给出我的结论**\n")
		b.WriteString("读前面已有的结论后逐点对照：哪些你认同、哪些要修正、哪些前文没提到而你有补充；然后给出你自己的结论。\n")
		b.WriteString("结论之后必须严格输出下面三个 Markdown 小节，**标题逐字照抄**（缺一节即格式未达标；某节确实没有内容就写「无」）：\n\n")
		b.WriteString("## 我保留\n- [keep] 目标\n")
		b.WriteString("## 我修正\n- [modify] 目标：理由\n")
		b.WriteString("## 我新增\n- [add] 目标：理由\n\n")
		b.WriteString("规则：每条一行；标签只能是 keep / modify / add / drop；目标必填；理由可省略；每个模型最多 5 条。\n")
	case relayKindChair:
		b.WriteString(fmt.Sprintf("你是本场的主席，负责第 %d 段收口（共 %d 段）。前面各段发言都在下面。\n", seg.Index, seg.Total+1))
		b.WriteString("你在第 1 段已经给出过自己的开题判断，最后一位模型（上一段）也给出了它的结论。请把**你自己最初的独立判断**与**最后一位模型的结论**合并（并参考其他段发言），产出最终答案——禁止复述讨论过程。\n")
		b.WriteString("必须严格输出下面五栏，标题逐字照抄：\n\n")
		b.WriteString("## 最终答案\n（一段可直接使用的清晰结论：明确回答原始问题，整合各方观点，禁止复述讨论过程；不要写\"以上是讨论结果\"这类套话）\n")
		b.WriteString("## 我改了什么看法\n（采纳了谁、被什么说服——特别是最后一位模型的结论与你最初判断冲突时采信了哪个及理由；什么都没改就明说）\n")
		b.WriteString("## 少数派保留意见\n（未被采纳的明确异议，逐条列；没有就写「无」）\n")
		b.WriteString("## 前提与风险\n（结论成立依赖的条件）\n")
		b.WriteString("## 逐条处置\n（必须覆盖下面清单里的每一个编号，一行一条，格式：`- B1 采纳：理由`；动作只能是 采纳 / 不采纳 / defer）\n")
		if p := renderPendingChanges(pending); p != "" {
			b.WriteString("\n待处置清单：\n" + p)
		} else {
			b.WriteString("\n待处置清单为空（前面没有产出任何变更），本栏写「无」。\n")
		}
	}
	if searchBlock != "" {
		b.WriteString(searchBlock)
	}
	return b.String()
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
