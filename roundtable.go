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

// runRoundtable 圆桌主流程。
func runRoundtable(ctx context.Context, s *Session, cfg *AppConfig) {
	hub := globalHub
	models := s.Models
	present := modelIDs(models)
	maxRounds := maxInt(cfg.Settings.MaxRounds, 1)

	ledger := newLedger()

	// ---- Round 0：盲答并行（互不可见：上下文只有问题 + 人设） ----
	hub.publish("round_start", map[string]any{
		"round": 0, "speakers": present, "parallel": true, "blind": true,
	})
	bodies, roundAbsent0, stopped := speakAllParallel(ctx, s, models, 0, cfg, ledger, hub)
	if stopped {
		abortRelay(ctx, s, hub)
		return
	}
	// 缺席台账（§3.4）：缺席者计入分母、视同 DISAGREE、必须进少数派披露，且不中断整场
	absent := map[string]string{}
	names := modelNames(models)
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
		// Round 0 的 verdict 字段一律忽略（盲答轮互不可见），但仍走一次校验取提示：
		// 模型擅自输出 verdict 时必须让用户看到"已忽略"（P3），否则该提示永不出现。
		if _, notes := validateVerdictShape(v, m.ID, 0, present); len(notes) > 0 {
			hub.publish("verdict", map[string]any{
				"speaker": m.ID, "verdict": "已忽略", "notes": notes,
			})
		}
	}
	saveLedger(s.Dir, ledger)
	hub.publish("round_end", map[string]any{"round": 0, "open": ledger.openCount()})

	// ---- Round k = 1..maxRounds：辩论轮 ----
	converged := false
	var lastRes ConvergenceResult
	for k := 1; k <= maxRounds && !converged; k++ {
		if ctx.Err() != nil {
			finishAs(s, "stopped", hub)
			return
		}
		hub.publish("round_start", map[string]any{
			"round": k, "speakers": present, "parallel": true,
		})
		roundBodies, roundAbsent, stopped := speakAllParallel(ctx, s, models, k, cfg, ledger, hub)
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

		// 收齐 → 解析表态 → 校验 → 更新台账 → 收敛判定（§3.2 顺序）
		verdicts := map[string]*Verdict{}
		invalid := map[string]bool{}
		for _, m := range models {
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
			}
			if !ok {
				invalid[m.ID] = true // 校验失败的 AGREE 降级 DISAGREE，不计入收敛
			}
			hub.publish("verdict", map[string]any{
				"speaker": m.ID, "verdict": verdictLabel(v, ok), "notes": notes,
			})
		}
		for _, m := range models {
			if v, has := verdicts[m.ID]; has {
				ledger = applyVerdictToLedger(ledger, v, m.ID, k)
			}
		}
		ledger = parkStaleIssues(ledger, k)
		lastRes = checkConvergence(ledger, present, verdicts, invalid)
		applyAbsentMinority(&lastRes, absent)
		saveLedger(s.Dir, ledger)
		hub.publish("round_end", map[string]any{
			"round": k, "open": ledger.openCount(),
			"converged": lastRes.Converged, "label": lastRes.Label,
		})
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
	if converged {
		hub.publish("convergence", map[string]any{
			"converged": true, "label": lastRes.Label, "open": 0,
			"minority": wireMinority(lastRes.Minority, names),
		})
		if !speakSynthesis(ctx, s, models, finalRound, cfg, hub, ledger,
			fmt.Sprintf("讨论已达成共识（%s），请综合各方立场给出最终结论。", lastRes.Label)) {
			abortRelay(ctx, s, hub)
			return
		}
	} else {
		hub.publish("convergence", map[string]any{
			"converged": false, "label": "", "open": ledger.openCount(),
			"issues":      openIssuesList(ledger),
			"minority":    wireMinority(lastRes.Minority, names),
			"absent":      wireAbsent(absent, names),
			"parkedCount": len(ledger.parkedIssues()),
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
	mergeMeta(s.Dir, patch)
	finishAs(s, "done", hub)
}

// speakAllParallel 轮内并行发言（§3.2：三个模型同时请求，本轮内他人不可见——
// 上下文只带 round < 当前轮 的发言）。返回 speaker→正文、缺席者→失败原因；
// stopped=true 表示用户停止（此时不再区分缺席）。
func speakAllParallel(ctx context.Context, s *Session, models []ModelConfig, round int, cfg *AppConfig, l *Ledger, hub *hub) (map[string]string, map[string]string, bool) {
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
			body, errMsg := speakRoundtable(ctx, s, m, round, cfg, l, hub)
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

// speakRoundtable 圆桌发言：上下文按轮过滤（本轮内互不可见）→ speakCoreErr。
// 返回 "" 的原因表示成功；否则为缺席原因（§3.4）。
func speakRoundtable(ctx context.Context, s *Session, m ModelConfig, round int, cfg *AppConfig, l *Ledger, hub *hub) (string, string) {
	speeches := []Speech{}
	if data, err := os.ReadFile(s.BoardPath); err == nil {
		speeches = parseBoard(string(data))
	}
	var contextText string
	if round == 0 {
		contextText = "# 讨论问题\n\n" + s.Question + "\n\n（本轮为盲答：你看不到其他模型的发言，请独立作答。）\n"
	} else {
		contextText = buildRoundtableContext(s.Question, speeches, l, round)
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
		out += "steelman 复述你认可的对方最强论点（每个在场其他模型都要覆盖到；对方本轮无新论点可标 placeholder）。\n"
		out += "末尾必须输出一个且仅一个表态块：\n"
		out += "```aiteamwork-verdict\n"
		out += "{\"verdict\":\"AGREE|DISAGREE\",\"steelman\":[{\"target\":\"模型id\",\"summary\":\"复述\"}],"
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
		MaxTokens: 1024,
	}, mc, func(d Delta) {})
	if err != nil {
		return nil, err
	}
	return parseSpeechVerdict(res.Text)
}

// speakSynthesis 结论轮：综合者（或末位模型）总结，不带表态块。
// note 为结论指令（收敛/未收敛两种口径）。
func speakSynthesis(ctx context.Context, s *Session, models []ModelConfig, round int, cfg *AppConfig, hub *hub, l *Ledger, note string) bool {
	m := models[len(models)-1]
	for _, mm := range models {
		if mm.Persona == "synthesizer" {
			m = mm
			break
		}
	}
	speeches := []Speech{}
	if data, err := os.ReadFile(s.BoardPath); err == nil {
		speeches = parseBoard(string(data))
	}
	// round+1：全部历史发言都算"此前轮次"，完整进上下文
	contextText := buildRoundtableContext(s.Question, speeches, l, round+1)
	system := personaText(m) + "\n" + fmt.Sprintf("用%s讨论。", languageName(cfg.Settings.Language)) + "\n" + note + "\n"
	_, ok := speakCore(ctx, s, m, round, 0, cfg.Settings.TimeoutSec, cfg.Settings.Language,
		system, contextText, hub)
	if !ok {
		return false
	}
	hub.publish("final", map[string]any{"speaker": m.ID})
	return true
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
func applyAbsentMinority(res *ConvergenceResult, absent map[string]string) {
	if res == nil || len(absent) == 0 {
		return
	}
	seen := map[string]int{}
	for i, o := range res.Minority {
		seen[o.Speaker] = i
	}
	for id, msg := range absent {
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
