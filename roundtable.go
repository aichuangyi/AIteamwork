package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// roundtable.go：圆桌模式调度（§3.2）。
// Round 0 盲答并行（互不可见，只出 positions + new_issues，禁 verdict）；
// Round k=1..maxRounds 轮内并行发言 → 收齐 → 解析表态 → 更新台账 → 收敛判定；
// 达 maxRounds 仍未收敛 → 强制总结 + 标注"未完全达成一致"（禁止伪装收敛）。

// runRoundtable 圆桌主流程（v1.3 §3.2）：
// Round 0 盲答并行（互不可见，只出 positions + new_issues，禁 verdict）；
// Round k=1..maxRounds：非主席模型轮内并行发言 → 收齐 → 解析表态 → 更新台账 →
// 轮值主席产出第 k 轮结论（当轮不表态）→ 收敛判定；
// 达 maxRounds 仍未收敛 → 强制总结 + 标注"未完全达成一致"（禁止伪装收敛）。
func runRoundtable(ctx context.Context, s *Session, cfg *AppConfig) {
	hub := globalHub
	models := s.Models
	present := modelIDs(models)
	names := modelNames(models)
	maxRounds := maxInt(cfg.Settings.MaxRounds, 1)

	ledger := newLedger()
	// 定额喂料的跨轮输入：问题恒定、position 与上轮结论由引擎机械生成（无模型正文参与）
	feed := roundtableFeed{
		question:  s.Question,
		strategy:  normalizeContextStrategy(cfg.Settings.ContextStrategy),
		positions: map[string]string{},
	}

	// ---- Round 0：盲答并行（互不可见：上下文只有问题 + 人设） ----
	hub.publish("round_start", map[string]any{
		"round": 0, "speakers": present, "parallel": true, "blind": true,
	})
	bodies, roundAbsent0, stopped := speakAllParallel(ctx, s, models, 0, cfg, ledger, hub, feed)
	if stopped {
		abortRelay(ctx, s, hub)
		return
	}
	// 缺席台账（§3.4）：缺席者计入分母、视同 DISAGREE、必须进少数派披露，且不中断整场
	absent := map[string]string{}
	for id, msg := range roundAbsent0 {
		absent[id] = msg
	}
	absentStreak := map[string]int{}
	trackAbsent := func(id string, isAbsent bool) {
		if !isAbsent {
			absentStreak[id] = 0
			return
		}
		absentStreak[id]++
		if absentStreak[id] == absentSuggestRounds {
			// 不自动剔除：连续缺席满 2 轮只交用户决定（§3.4）
			hub.publish("absent_decision", map[string]any{
				"speaker": id, "name": displayName(id, names), "rounds": absentStreak[id],
				"message": fmt.Sprintf("%s 已连续 %d 轮缺席（%s），是否移出本场讨论？引擎不自动剔除",
					displayName(id, names), absentStreak[id], absent[id]),
			})
		}
	}
	for _, m := range models {
		trackAbsent(m.ID, absent[m.ID] != "")
	}
	for _, m := range models {
		v, err := parseSpeechVerdict(bodies[m.ID])
		if err != nil {
			// Round 0 无 verdict 可校验，解析失败只记提示、不进台账
			hub.publish("verdict", map[string]any{
				"speaker": m.ID, "verdict": "PARSE_FAIL",
				"notes": []string{"表态块解析失败：Round 0 盲答立场未记录"},
			})
			continue
		}
		// §3.2 第 ④ 块数据源：Round 0 用 positions 首条，缺失退化为正文首句
		feed.positions[m.ID] = roundZeroPosition(v, bodies[m.ID])
		// Round 0 的 verdict 字段一律忽略（盲答轮互不可见），但仍走一次校验取提示：
		// 模型擅自输出 verdict 时必须让用户看到"已忽略"（P3），否则该提示永不出现。
		if _, notes := validateVerdictShape(v, m.ID, 0, present); len(notes) > 0 {
			hub.publish("verdict", map[string]any{
				"speaker": m.ID, "verdict": "已忽略", "notes": notes,
			})
		}
	}
	saveLedger(s.Dir, ledger)
	mergeMeta(s.Dir, map[string]any{"positions": feed.positions})
	hub.publish("round_end", map[string]any{"round": 0, "open": ledger.openCount()})

	// ---- Round k = 1..maxRounds：辩论轮 ----
	converged := false
	var lastRes ConvergenceResult
	chairByRound := []map[string]any{}
	driftByRound := []map[string]any{}
	for k := 1; k <= maxRounds && !converged; k++ {
		if ctx.Err() != nil {
			finishAs(s, "stopped", hub)
			return
		}
		// 主席下标写死 models[(round-1) mod N]（Round 1 恒 model-1），缺席顺延下一位在场模型
		chair := chairForRound(models, k, absent)
		participants, voting := roundParticipants(models, chair)
		hub.publish("round_start", map[string]any{
			"round": k, "speakers": modelIDs(participants), "parallel": true,
			"chair": chair, "voting": voting,
		})
		// drift 基线（§3.2）：本轮开始前仍 open 的议题，主席结论必须引用或列入变化清单
		prevOpen := issueIDs(openIssuesList(ledger))
		roundBodies, roundAbsent, stopped := speakAllParallel(ctx, s, participants, k, cfg, ledger, hub, feed)
		if stopped {
			abortRelay(ctx, s, hub)
			return
		}
		absent = map[string]string{}
		for id, msg := range roundAbsent {
			absent[id] = msg // 缺席披露以最新一轮为准；分母仍按 len(present)
		}
		for _, m := range models {
			trackAbsent(m.ID, absent[m.ID] != "")
		}

		// 收齐 → 解析表态 → 校验（§3.2 顺序）
		verdicts := map[string]*Verdict{}
		invalid := map[string]bool{}
		for _, m := range participants {
			if msg, badAbsent := absent[m.ID]; badAbsent {
				// 缺席者不补问、不解析：直接计入 invalid（分母照算、不计 AGREE，§3.4）
				invalid[m.ID] = true
				hub.publish("verdict", map[string]any{
					"speaker": m.ID, "verdict": "缺席", "notes": []string{msg},
				})
				continue
			}
			v, notes, ok := collectVerdict(ctx, s, m, roundBodies[m.ID], k, present)
			if v != nil {
				verdicts[m.ID] = v
				feed.positions[m.ID] = positionOrFallback(v, roundBodies[m.ID])
			}
			if !ok {
				invalid[m.ID] = true // 校验失败的 AGREE 降级 DISAGREE，不计入收敛
			}
			hub.publish("verdict", map[string]any{
				"speaker": m.ID, "verdict": verdictLabel(v, ok), "notes": notes,
			})
		}

		// 轮值主席产出第 k 轮结论：当轮不参与立场表态（否则就是自我裁决）；
		// 主席失效（解析/校验失败）→ 该轮不判收敛，记 chair_invalid 继续下一轮。
		chairV, chairNotes := runChairRound(ctx, s, models, chair, k, cfg, ledger, hub, feed, roundBodies, absent)
		if chairV != nil {
			verdicts[chair] = chairV
			hub.publish("chair_ruling", map[string]any{
				"round": k, "chair": chair, "ruling": chairRulingOf(chairV),
			})
		}
		if len(chairNotes) > 0 {
			invalid[chair] = true
			hub.publish("chair_invalid", map[string]any{
				"round": k, "chair": chair, "name": displayName(chair, names), "notes": chairNotes,
			})
		}

		// 台账更新：主席的裁决块同样走 owner 规则——它只能关自己提出的议题
		// （对别人的议题只记旁证），否则主席轮换会把「提出者没机会关单」变成死锁。
		if chairV != nil {
			ledger = applyVerdictToLedger(ledger, chairV, chair, k)
		}
		for _, m := range participants {
			if v, has := verdicts[m.ID]; has {
				ledger = applyVerdictToLedger(ledger, v, m.ID, k)
			}
		}
		ledger = parkStaleIssues(ledger, k)
		drift := detectDrift(prevOpen, chairV)
		if len(drift) > 0 {
			driftByRound = append(driftByRound, map[string]any{"round": k, "issues": drift})
			hub.publish("drift", map[string]any{"round": k, "issues": drift})
		}
		lastRes = checkConvergence(ledger, present, verdicts, invalid, chair)
		applyAbsentMinority(&lastRes, absent, chair)
		chairByRound = append(chairByRound, map[string]any{
			"round": k, "chair": chair,
			"ok":     chairV != nil && !lastRes.ChairInvalid,
			"ruling": lastRes.ChairRuling,
		})
		saveLedger(s.Dir, ledger)
		mergeMeta(s.Dir, map[string]any{
			"positions": feed.positions, "chairByRound": chairByRound,
		})
		hub.publish("round_end", map[string]any{
			"round": k, "open": ledger.openCount(),
			"converged": lastRes.Converged, "label": lastRes.Label,
			"chair": chair, "chairInvalid": lastRes.ChairInvalid,
			"chairRuling": lastRes.ChairRuling, "drift": drift,
		})
		feed.prev = &lastRes // 下一轮喂料第 ② 块的数据源
		if lastRes.Converged {
			converged = true
		}
	}

	// 少数派与 parked 的披露文本（§6 多数共识必须逐个列；§4.1 parked 必须披露条数与明细）
	minorityMd := renderMinority(lastRes.Label, lastRes.Minority, names)
	// 缺席说明独立成段（搭子 P2）：未收敛时 renderMinority 不输出，
	// 若不单独披露，用户会以为所有模型都参与过讨论。
	absentMd := renderAbsent(absent, names)
	parkedMd := renderParked(ledger.parkedIssues())
	finalRound := maxRounds + 1
	summaryLabel := strings.ReplaceAll(lastRes.Label, "\n", "；")
	if converged {
		hub.publish("convergence", map[string]any{
			"converged": true, "label": lastRes.Label, "open": 0,
			"chair": lastRes.Chair, "chairRuling": lastRes.ChairRuling,
			"minority": wireMinority(lastRes.Minority, names),
		})
		if !speakSynthesis(ctx, s, models, finalRound, cfg, hub, ledger,
			fmt.Sprintf("讨论已达成共识（%s），请综合各方立场给出最终结论。", summaryLabel)) {
			abortRelay(ctx, s, hub)
			return
		}
	} else {
		hub.publish("convergence", map[string]any{
			"converged": false, "label": "", "open": ledger.openCount(),
			"issues":       openIssuesList(ledger),
			"minority":     wireMinority(lastRes.Minority, names),
			"absent":       wireAbsent(absent, names),
			"parkedCount":  len(ledger.parkedIssues()),
			"chair":        lastRes.Chair,
			"chairInvalid": lastRes.ChairInvalid,
			"drift":        driftByRound,
		})
		if !speakSynthesis(ctx, s, models, finalRound, cfg, hub, ledger,
			"讨论未完全达成一致（已达最大轮数）。请如实总结：哪些达成了一致、哪些分歧仍未解决，禁止伪装收敛。") {
			abortRelay(ctx, s, hub)
			return
		}
	}
	patch := map[string]any{
		"converged": converged,
		"label":     lastRes.Label,
	}
	if lastRes.Chair != "" {
		patch["chair"] = lastRes.Chair
		patch["chairRuling"] = lastRes.ChairRuling
		patch["chairInvalid"] = lastRes.ChairInvalid
	}
	if len(chairByRound) > 0 {
		patch["chairByRound"] = chairByRound
	}
	if len(driftByRound) > 0 {
		patch["drift"] = driftByRound
	}
	if minorityMd != "" {
		patch["minorityMd"] = minorityMd
	}
	if parkedMd != "" {
		patch["parkedMd"] = parkedMd
	}
	if absentMd != "" {
		patch["absentMd"] = absentMd
	}
	if len(absent) > 0 {
		patch["absent"] = absent
	}
	mergeMeta(s.Dir, patch)
	finishAs(s, "done", hub)
}

// speakAllParallel 轮内并行发言（§3.2：投票成员同时请求，本轮内他人不可见——喂料不含本轮发言）。
// 返回 speaker→正文、缺席者→失败原因；stopped=true 表示用户停止（此时不再区分缺席）。
func speakAllParallel(ctx context.Context, s *Session, models []ModelConfig, round int, cfg *AppConfig, l *Ledger, hub *hub, f roundtableFeed) (map[string]string, map[string]string, bool) {
	var (
		mu     sync.Mutex
		bodies = map[string]string{}
		absent = map[string]string{}
		wg     sync.WaitGroup
	)
	for _, m := range models {
		select {
		case <-ctx.Done():
			wg.Wait()
			return bodies, absent, true
		default:
		}
		wg.Add(1)
		go func(m ModelConfig) {
			defer wg.Done()
			body, errMsg := speakRoundtable(ctx, s, m, round, cfg, l, hub, f)
			mu.Lock()
			if errMsg == "" {
				bodies[m.ID] = body
			} else {
				absent[m.ID] = errMsg
			}
			mu.Unlock()
		}(m)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return bodies, absent, true
	}
	return bodies, absent, false
}

// speakRoundtable 圆桌发言：喂料按档位选（默认定额四块，ContextStrategy=full 走旧全历史）
// → speakCoreErr。返回 "" 的原因表示成功；否则为缺席原因（§3.4）。
func speakRoundtable(ctx context.Context, s *Session, m ModelConfig, round int, cfg *AppConfig, l *Ledger, hub *hub, f roundtableFeed) (string, string) {
	var contextText string
	switch {
	case round == 0:
		contextText = "# 讨论问题\n\n" + s.Question + "\n\n（本轮为盲答：你看不到其他模型的发言，请独立作答。）\n"
	case f.strategy == contextStrategyFull:
		// 可选档：旧「各模型最新发言全文」，上下文随轮数膨胀，仅作回退用
		speeches := []Speech{}
		if data, err := os.ReadFile(s.BoardPath); err == nil {
			speeches = parseBoard(string(data))
		}
		contextText = buildRoundtableContext(s.Question, speeches, l, round)
	default:
		contextText = buildRoundtableDigest(f, l, round)
	}
	body, errMsg := speakCoreErr(ctx, s, m, round, 0, cfg.Settings.TimeoutSec, cfg.Settings.Language,
		buildRoundtablePrompt(m, round, cfg.Settings.Language), contextText, hub)
	return body, errMsg
}

// buildRoundtablePrompt 圆桌系统提示词（§4 表态块契约）：
// 专用围栏 aiteamwork-verdict、恰好一个、Round 0 禁 verdict 字段。
func buildRoundtablePrompt(m ModelConfig, round int, language string) string {
	out := personaText(m) + "\n"
	out += fmt.Sprintf("用%s讨论，语气对等、直接。你的正文可以自由使用 Markdown。\n", languageName(language))
	if round == 0 {
		out += "这是第 0 轮盲答：你看不到其他模型的发言。\n"
		out += "请直接给出你的独立方案与立场，并在末尾输出一个且仅一个表态块（只含 positions 与 new_issues，禁止输出 verdict 字段）：\n"
		out += "```aiteamwork-verdict\n"
		out += "{\"positions\":[\"你的立场要点\"],\"new_issues\":[{\"claim\":\"你发现的分歧点\",\"severity\":\"medium\"}]}\n"
		out += "```\n"
	} else {
		out += fmt.Sprintf("这是第 %d 轮辩论：请逐条回应台账中仍在 open 的议题（认为已解决标 resolved，坚持 open 说明理由），\n", round)
		out += "position 用 1–2 句、100 字以内写你当前的立场：下一轮喂料只带这一句，正文不再全文传递。\n"
		out += "steelman 复述你认可的对方最强论点（每个在场其他模型都要覆盖到；对方本轮无新论点可标 placeholder）。\n"
		out += "末尾必须输出一个且仅一个表态块：\n"
		out += "```aiteamwork-verdict\n"
		out += "{\"position\":\"我当前立场（1–2 句，≤100 字）\",\"verdict\":\"AGREE|DISAGREE\",\"steelman\":[{\"target\":\"模型id\",\"summary\":\"复述\"}],"
		out += "\"objections\":[{\"id\":\"I1\",\"status\":\"open|resolved\",\"reason\":\"理由\"}],\"new_issues\":[{\"claim\":\"\",\"severity\":\"medium\"}]}\n"
		out += "```\n"
	}
	out += "禁止在正文里使用 aiteamwork-verdict 围栏（除末尾这一个表态块）。\n"
	return out
}

// buildRoundtableContext 圆桌上下文：问题 + 此前轮次各模型最新发言 + open 台账项 + parked 披露。
// 只带 round < 当前轮 的发言：本轮内并行互不可见（§3.2）。
func buildRoundtableContext(question string, speeches []Speech, l *Ledger, round int) string {
	var b strings.Builder
	b.WriteString("# 讨论问题\n\n" + question + "\n\n")
	latest := map[string][2]int{}
	for _, sp := range speeches {
		if sp.Round >= round {
			continue
		}
		cur := latest[sp.Speaker]
		if sp.Round > cur[0] || (sp.Round == cur[0] && sp.Rev > cur[1]) {
			latest[sp.Speaker] = [2]int{sp.Round, sp.Rev}
		}
	}
	for _, sp := range speeches {
		if sp.Round >= round {
			continue
		}
		if [2]int{sp.Round, sp.Rev} == latest[sp.Speaker] {
			b.WriteString(fmt.Sprintf("### %s（第 %d 轮）\n\n%s\n\n", sp.Speaker, sp.Round, stripForExport(sp.Body)))
		}
	}
	open := openIssuesList(l)
	if len(open) > 0 {
		b.WriteString("## 仍在争议的议题（台账）\n")
		for _, is := range open {
			b.WriteString(fmt.Sprintf("- %s（%s 提出，第 %d 轮）：%s\n", is.ID, is.RaisedBy, is.Round, is.Claim))
			for _, e := range is.Evidence {
				b.WriteString(fmt.Sprintf("  - 旁证：%s\n", e))
			}
		}
		b.WriteString("\n请逐条回应：认为已解决标 resolved，坚持 open 请说明理由。\n")
	}
	parked := l.parkedIssues()
	if len(parked) > 0 {
		b.WriteString("\n## 已搁置的议题（连续多轮无人提及）\n")
		for _, is := range parked {
			b.WriteString(fmt.Sprintf("- %s：%s\n", is.ID, is.Claim))
		}
	}
	return b.String()
}

// collectVerdict 解析并校验一条发言的表态（§4 ②）。
// 返回 (表态, 校验 notes, 是否有效)。解析失败先补问一次，仍失败判无效（不静默）。
func collectVerdict(ctx context.Context, s *Session, m ModelConfig, body string, round int, present []string) (*Verdict, []string, bool) {
	v, err := parseSpeechVerdict(body)
	if err != nil {
		if v2, err2 := askVerdictOnce(ctx, s, m, body, round); err2 == nil {
			v = v2
		} else {
			return nil, []string{"表态块解析失败（补问仍失败），按 DISAGREE 处理"}, false
		}
	}
	ok, notes := validateVerdictShape(v, m.ID, round, present)
	if !ok {
		return v, notes, false // AGREE 校验失败 → 降级 DISAGREE，不计入收敛
	}
	return v, notes, true
}

// askVerdictOnce 补问：temperature=0，只输出表态 JSON（§4：解析失败走一次补问）。
func askVerdictOnce(ctx context.Context, s *Session, m ModelConfig, body string, round int) (*Verdict, error) {
	adapter := newAdapter(m.Provider)
	if adapter == nil {
		return nil, fmt.Errorf("provider %q 尚未支持", m.Provider)
	}
	mc := m
	mc.Temp = 0
	system := "你是表态格式整理器。只输出一个 aiteamwork-verdict 围栏块（JSON），不要任何其他文字。"
	if round == 0 {
		system = "你是表态格式整理器。Round 0：只输出 positions 与 new_issues，禁止 verdict 字段。"
	}
	res, err := adapter.Stream(ctx, ChatRequest{
		System:    system,
		Messages:  []Message{{Role: "user", Content: body}},
		MaxTokens: speakMaxTokens(m),
	}, mc, func(d Delta) {})
	if err != nil {
		return nil, err
	}
	return parseSpeechVerdict(res.Text)
}

// speakSynthesis 结论轮：默认由**第一个模型**汇总（用户口径：第一个模型汇总，
// 最后形成一个清晰的结论；persona=synthesizer 不再顶替——人设只影响该模型
// 自己圆桌发言的语气，不改变「谁来做总结」）。note 为结论指令（收敛/未收敛两种口径）。
func speakSynthesis(ctx context.Context, s *Session, models []ModelConfig, round int, cfg *AppConfig, hub *hub, l *Ledger, note string) bool {
	m := models[0]
	speeches := []Speech{}
	if data, err := os.ReadFile(s.BoardPath); err == nil {
		speeches = parseBoard(string(data))
	}
	// round+1：全部历史发言都算"此前轮次"，完整进上下文
	contextText := buildRoundtableContext(s.Question, speeches, l, round+1)
	system := personaText(m) + "\n" + fmt.Sprintf("用%s讨论。", languageName(cfg.Settings.Language)) + "\n" + note + "\n"
	system += synthesisStructureInstruction(cfg.Settings.Language)
	_, ok := speakCore(ctx, s, m, round, 0, cfg.Settings.TimeoutSec, cfg.Settings.Language,
		system, contextText, hub)
	if !ok {
		return false
	}
	hub.publish("final", map[string]any{"speaker": m.ID})
	return true
}

// synthesisStructureInstruction 结论轮的结构要求：最终结论必须清晰、可直接用，
// 禁止把讨论过程原样复述成流水账（用户口径：结论要「清晰」）。
func synthesisStructureInstruction(language string) string {
	if language == "en" {
		return "Output structure (follow the headings exactly): \"## Final Answer\" — one clear, self-contained conclusion the user can act on directly; \"## Where We Agree\"; \"## Open Disagreements\" (state honestly, do not paper over); \"## Recommended Next Steps\". Do not recap the discussion turn by turn; integrate, don't transcribe.\n"
	}
	return "输出结构（严格照抄标题）：「## 最终结论」——一段可直接使用的清晰结论；「## 达成一致的部分」；「## 仍有分歧的部分」（如实列出，禁止伪装收敛）；「## 给你的行动建议」。禁止按轮次复述讨论过程，要整合成结论，不要转述原文。\n"
}

// verdictLabel 表态摘要（UI 徽章）：有效表态显示 verdict 值，无效标"无效"。
func verdictLabel(v *Verdict, ok bool) string {
	if v == nil {
		return "DISAGREE"
	}
	if !ok {
		return "无效"
	}
	if strings.EqualFold(strings.TrimSpace(v.Verdict), "AGREE") {
		return "AGREE"
	}
	if strings.EqualFold(strings.TrimSpace(v.Verdict), "DISAGREE") {
		return "DISAGREE"
	}
	return strings.TrimSpace(v.Verdict)
}

// modelNames id→显示名映射（导出与披露文案用；缺失回退 id 由 displayName 负责）。
func modelNames(models []ModelConfig) map[string]string {
	m := make(map[string]string, len(models))
	for _, mm := range models {
		m[mm.ID] = mm.Name
	}
	return m
}

// wireMinority 少数派明细的 UI 载荷（带显示名，前端不必再查配置）。
func wireMinority(list []MinorityOpinion, names map[string]string) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, mo := range list {
		out = append(out, map[string]any{
			"speaker": mo.Speaker, "name": displayName(mo.Speaker, names),
			"verdict": mo.Verdict, "reason": mo.Reason,
		})
	}
	return out
}

// openIssuesList 仍在 open 的议题（上下文与未收敛披露用）。
func openIssuesList(l *Ledger) []Issue {
	var out []Issue
	for _, is := range l.Issues {
		if is.Status == issueOpen {
			out = append(out, is)
		}
	}
	return out
}

// saveLedger 台账落盘：ledger.json 原子整写 + meta 摘要（open/parked 计数）。
func saveLedger(dir string, l *Ledger) {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return
	}
	atomicWrite(filepath.Join(dir, "ledger.json"), string(data)+"\n")
	mergeMeta(dir, map[string]any{
		"openIssues":   l.openCount(),
		"parkedIssues": len(l.parkedIssues()),
	})
}

// personaText 人设文本（buildSystemPrompt 与圆桌提示词共用）。
func personaText(m ModelConfig) string {
	switch m.Persona {
	case "proposer":
		return "你是「提案者」：直接给出你的方案或立场，论证具体、可检验。"
	case "reviewer":
		return "你是「审查者」：你的职责是找茬——指出前述方案的风险、漏洞与反例，必须认真反驳，不要客气。"
	case "synthesizer":
		return "你是「综合者」：综合各方观点，给出最终结论与行动建议。"
	default:
		return "你是这场多人讨论的一名成员，请给出你的独立观点。"
	}
}

// absentSuggestRounds 连续缺席多少轮后建议用户决定是否移出（§3.4：不自动剔除）。
const absentSuggestRounds = 2

// applyAbsentMinority 把缺席者并入少数派披露：口径上缺席=未表态，
// 但绝不能因此让它从分母消失，所以在少数派里显式列出「缺席」与原因。
// chair 非空且处在「主席不投票档」时跳过主席：主席没有立场表态，
// 它的缺席属于 chair_invalid（该轮不判收敛），不是"保留意见"。
func applyAbsentMinority(res *ConvergenceResult, absent map[string]string, chair string) {
	if res == nil || len(absent) == 0 {
		return
	}
	chairVotes := res.Voting >= res.Total
	seen := map[string]int{}
	for i, o := range res.Minority {
		seen[o.Speaker] = i
	}
	for id, msg := range absent {
		if !chairVotes && id == chair {
			continue
		}
		reason := "本轮缺席（" + msg + "），视同 DISAGREE"
		if i, ok := seen[id]; ok {
			res.Minority[i].Verdict = "缺席"
			res.Minority[i].Reason = reason
			continue
		}
		res.Minority = append(res.Minority, MinorityOpinion{Speaker: id, Verdict: "缺席", Reason: reason})
	}
	sort.Slice(res.Minority, func(i, j int) bool { return res.Minority[i].Speaker < res.Minority[j].Speaker })
}

// wireAbsent 缺席者的 UI 载荷（带显示名与原因，顺序稳定）。
func wireAbsent(absent map[string]string, names map[string]string) []map[string]any {
	out := make([]map[string]any, 0, len(absent))
	for id, msg := range absent {
		out = append(out, map[string]any{"speaker": id, "name": displayName(id, names), "message": msg})
	}
	sort.Slice(out, func(i, j int) bool { return asString(out[i]["speaker"]) < asString(out[j]["speaker"]) })
	return out
}

// contextStrategyFull 旧「全历史」喂料档位（轮数越多上下文越大）；
// 默认档是 §3.2 的定额四块（digest），与轮数无关。
const contextStrategyFull = "full"

// roundtableFeed 定额喂料的跨轮输入：问题恒定，上轮结论与各模型立场由引擎机械生成，
// 没有任何「上一轮模型正文」参与（这是它和旧全历史喂料的本质区别）。
type roundtableFeed struct {
	question  string
	strategy  string             // digest（默认）| full（可选回退档）
	prev      *ConvergenceResult // 上一轮收敛结果 → 喂料第 ② 块的数据源
	positions map[string]string  // speaker → 上轮一句话立场 → 喂料第 ④ 块的数据源
}

// normalizeContextStrategy 喂料档位归一：只有显式 full 才走旧全历史，其余一律定额四块。
func normalizeContextStrategy(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), contextStrategyFull) {
		return contextStrategyFull
	}
	return "digest"
}

// buildRoundtableDigest 定额四块喂料（§3.2，与轮数无关）：
// ① 问题全文；② 上轮结论一行（引擎机械生成）；③ 未决台账每条 1 行 + 旁证 ≤80 字
// （parked 条目点名最反对者表态）；④ 各模型上轮一句话立场 ≤100 字。
func buildRoundtableDigest(f roundtableFeed, l *Ledger, round int) string {
	var b strings.Builder
	b.WriteString("# 讨论问题\n\n" + f.question + "\n\n")
	b.WriteString("## 上轮状态\n\n" + roundSummaryLine(f.prev, issueIDs(openIssuesList(l))) + "\n\n")
	b.WriteString(renderDigestIssues(l))
	b.WriteString(renderDigestPositions(f.positions))
	_ = round
	return b.String()
}

// roundSummaryLine 上轮结论一行（§3.2 第 ② 块）：**完全由引擎按上一轮 ledger 状态生成**，
// 分母口径写全（投票成员 X/Y + 在场 N + 主席不投票），让模型回看时不必猜。
func roundSummaryLine(prev *ConvergenceResult, openIDs []string) string {
	openTxt := "无"
	if len(openIDs) > 0 {
		openTxt = strings.Join(openIDs, "、")
	}
	if prev == nil {
		return fmt.Sprintf("上轮：第 0 轮盲答（无表态）；未决：%s", openTxt)
	}
	switch {
	case prev.ChairInvalid:
		return fmt.Sprintf("上轮未收敛（%d/%d，主席失效无裁决），未决：%s", prev.AGREE, prev.Voting, openTxt)
	case prev.Converged:
		label := strings.ReplaceAll(prev.Label, "\n", "；")
		return fmt.Sprintf("上轮：%s；未决：%s", label, openTxt)
	default:
		return fmt.Sprintf("上轮未收敛（%d/%d），未决：%s", prev.AGREE, prev.Voting, openTxt)
	}
}

// renderDigestIssues 未决台账块（§3.2 第 ③ 块）：每条 1 行 + 旁证 ≤80 字。
// parked 条目额外点名**最反对者**表态——owner 往往就是提出者，
// 点名提出者等于让他自己给自己判死刑（§4.1）。
func renderDigestIssues(l *Ledger) string {
	open := openIssuesList(l)
	parked := l.parkedIssues()
	if len(open) == 0 && len(parked) == 0 {
		return ""
	}
	var b strings.Builder
	if len(open) > 0 {
		b.WriteString("## 未决议题（台账）\n")
		for _, is := range open {
			b.WriteString(fmt.Sprintf("- %s（%s 提出，第 %d 轮）：%s\n",
				is.ID, is.RaisedBy, is.Round, normalizeClaim(is.Claim)))
			for _, e := range is.Evidence {
				b.WriteString("  - 旁证：" + truncateRunes(e, evidenceMaxRunes) + "\n")
			}
		}
		b.WriteString("\n逐条回应：认为已解决标 resolved（只有 owner 的 resolved 能关单），坚持 open 请说明理由。\n\n")
	}
	if len(parked) > 0 {
		b.WriteString("## 已搁置的议题（连续 2 轮无人提及）\n")
		for _, is := range parked {
			ask := strings.TrimSpace(is.Opposer)
			if ask == "" {
				ask = "在场各位"
			}
			b.WriteString(fmt.Sprintf("- %s：%s —— 请 %s 明确表态（最反对者）\n",
				is.ID, normalizeClaim(is.Claim), ask))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// renderDigestPositions 各模型上轮一句话立场（§3.2 第 ④ 块）。
func renderDigestPositions(positions map[string]string) string {
	if len(positions) == 0 {
		return ""
	}
	ids := make([]string, 0, len(positions))
	for id := range positions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	b.WriteString("## 各模型上轮立场\n")
	for _, id := range ids {
		b.WriteString("- " + id + "：" + truncateRunes(positions[id], positionMaxRunes) + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

// chairForRound 主席下标**写死** models[(round-1) mod N]（Round 1 恒为 models[0]，
// 测试可预期、不随轮次飘）；N≤2 不轮换（全员档，主席本身也投票）；
// 主席缺席则顺延下一位在场模型（§3.2）。
func chairForRound(models []ModelConfig, round int, absent map[string]string) string {
	n := len(models)
	if n == 0 {
		return ""
	}
	start := 0
	if n > 2 {
		start = ((round-1)%n + n) % n
	}
	for i := 0; i < n; i++ {
		id := models[(start+i)%n].ID
		if absent[id] == "" {
			return id
		}
	}
	return models[start].ID
}

// roundParticipants 本轮参与者与投票成员（§3.3）：
// N≤2 全员档——主席也投票、不轮换，参与者=投票成员=全员；
// N≥3 主席不投票档——主席当轮不参与立场表态（否则就是自我裁决）。
func roundParticipants(models []ModelConfig, chair string) ([]ModelConfig, []string) {
	if len(models) <= 2 {
		return models, modelIDs(models)
	}
	out := make([]ModelConfig, 0, len(models))
	ids := make([]string, 0, len(models))
	for _, m := range models {
		if m.ID == chair {
			continue
		}
		out = append(out, m)
		ids = append(ids, m.ID)
	}
	return out, ids
}

// runChairRound 轮值主席产出本轮结论 + 裁决（§3.2）：
// 返回 (裁决块, nil) 表示主席有效；(nil, notes) 表示主席失效（chair_invalid，
// 该轮不判收敛）。主席失效不中断整场，继续下一轮。
func runChairRound(ctx context.Context, s *Session, models []ModelConfig, chair string, round int, cfg *AppConfig,
	l *Ledger, hub *hub, f roundtableFeed, bodies map[string]string, absent map[string]string) (*Verdict, []string) {
	if len(models) <= 2 {
		return nil, nil // 全员档：主席是普通投票成员，不另设裁决轮
	}
	m, found := modelByID(models, chair)
	if !found {
		return nil, []string{"chair_invalid：主席不在配置里（" + chair + "）"}
	}
	if msg, bad := absent[chair]; bad {
		return nil, []string{"chair_invalid：主席本轮缺席（" + msg + "），该轮不判收敛"}
	}
	contextText := buildChairContext(f, l, round, bodies)
	body, errMsg := speakCoreErr(ctx, s, m, round, 0, cfg.Settings.TimeoutSec, cfg.Settings.Language,
		buildChairPrompt(m, round, cfg.Settings.Language), contextText, hub)
	if errMsg != "" {
		return nil, []string{"chair_invalid：主席发言失败（" + errMsg + "），该轮不判收敛"}
	}
	v, err := parseSpeechVerdict(body)
	if err != nil {
		v2, err2 := askVerdictOnce(ctx, s, m, body, round)
		if err2 != nil {
			return nil, []string{"chair_invalid：主席裁决块解析失败（补问仍失败）"}
		}
		v = v2
	}
	if ok, notes := validateChairRuling(v); !ok {
		return nil, notes
	}
	return v, nil
}

// buildChairPrompt 主席提示词（§3.2 防漂移两抓手 + 主席块契约）：
// 当轮不表态、只裁决；结论必须带变化清单与论断来源标注。
func buildChairPrompt(m ModelConfig, round int, language string) string {
	out := personaText(m) + "\n"
	out += fmt.Sprintf("用%s讨论，语气对等、直接。你的正文可以自由使用 Markdown。\n", languageName(language))
	out += fmt.Sprintf("你是第 %d 轮的轮值主席：本轮你不参与立场表态（自我裁决无效），只负责产出本轮结论。\n", round)
	out += "结论必须带两样东西（防滚动总结漂移）：\n"
	out += "1. 相对上一轮的变化清单——新增 / 删除 / 改写了哪几条；\n"
	out += "2. 论断来源标注——每个论断标 issue 编号或模型 id，能回指台账。\n"
	out += "末尾必须输出一个且仅一个表态块：\n"
	out += "```aiteamwork-verdict\n"
	out += "{\"chair_ruling\":\"采纳|未采纳\",\"positions\":[\"本轮结论要点\"],\"references\":[\"I2\"],\"changes\":[\"采纳 I2：补了退避\"]}\n"
	out += "```\n"
	out += "chair_ruling 取「采纳」表示你接受当前多数方向；取「未采纳」表示你不接受——未采纳同样必须给出理由，它不阻塞收敛，但会被如实披露。\n"
	out += "禁止在正文里使用 aiteamwork-verdict 围栏（除末尾这一个表态块）。\n"
	return out
}

// buildChairContext 主席上下文 = 定额四块 + 本轮各成员发言全文（主席必须看到本轮发言才能裁决）。
func buildChairContext(f roundtableFeed, l *Ledger, round int, bodies map[string]string) string {
	var b strings.Builder
	b.WriteString(buildRoundtableDigest(f, l, round))
	if len(bodies) == 0 {
		return b.String()
	}
	b.WriteString(fmt.Sprintf("## 本轮各成员发言（第 %d 轮）\n\n", round))
	ids := make([]string, 0, len(bodies))
	for id := range bodies {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		b.WriteString(fmt.Sprintf("### %s\n\n%s\n\n", id, stripForExport(bodies[id])))
	}
	return b.String()
}

// positionOrFallback 一句话立场（§3.2 第 ④ 块唯一数据源）：缺 position 时退化为正文首句，
// 并显式标「（退化为首句）」——让下一轮读者知道这不是模型自己给的摘要。
func positionOrFallback(v *Verdict, body string) string {
	if v != nil {
		if p := strings.TrimSpace(v.Position); p != "" {
			return truncateRunes(p, positionMaxRunes)
		}
	}
	if s := firstSentence(body); s != "" {
		return truncateRunes(s, positionMaxRunes) + "（退化为首句）"
	}
	return ""
}

// roundZeroPosition Round 0 的一句话立场：取 positions 首条，缺失退化为正文首句。
func roundZeroPosition(v *Verdict, body string) string {
	if v != nil {
		for _, p := range v.Positions {
			if t := strings.TrimSpace(p); t != "" {
				return truncateRunes(t, positionMaxRunes)
			}
		}
	}
	if s := firstSentence(body); s != "" {
		return truncateRunes(s, positionMaxRunes) + "（退化为首句）"
	}
	return ""
}

// firstSentence 正文首句：跳过围栏块、标题前缀与空行，取第一段有内容的文字的首句。
func firstSentence(body string) string {
	inFence := false
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inFence = !inFence
			continue
		}
		if inFence || t == "" {
			continue
		}
		t = strings.TrimSpace(strings.TrimLeft(t, "#>-* "))
		if t == "" {
			continue
		}
		rs := []rune(t)
		for i, r := range rs {
			if r == '。' || r == '！' || r == '？' || r == '.' || r == '!' || r == '?' {
				return string(rs[:i+1])
			}
		}
		return t
	}
	return ""
}

// truncateRunes 按字符（不是字节）截断，超长时末尾补省略号。
func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return strings.TrimSpace(string(rs[:max-1])) + "…"
}

// issueIDs 台账 id 列表（喂料与 drift 基线用）。
func issueIDs(list []Issue) []string {
	out := make([]string, 0, len(list))
	for _, is := range list {
		out = append(out, is.ID)
	}
	return out
}

// modelByID 按 id 查配置（主席轮需要它把 id 还原成模型配置）。
func modelByID(models []ModelConfig, id string) (ModelConfig, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return ModelConfig{}, false
}
