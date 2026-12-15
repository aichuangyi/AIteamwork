package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 黑板：board.md append-only，唯一写者 = boardWriter goroutine（§7.2）。
var anchorRe = regexp.MustCompile(`<!-- at:round=(\d+) speaker=(\S+)(?: role=(\S+))?(?: rev=(\d+))? -->`)

type Speech struct {
	Round   int
	Speaker string
	Role    string
	Rev     int
	Body    string
}

type WriteOp struct {
	text string
	path string
	// mode："" = append（board.md，append-only）；"overwrite" = 临时文件+rename 整写（meta.json 等）
	mode string
	done chan struct{} // 非空 = 等待落盘完成（接力串行读语义）
}

var (
	boardWriterOnce sync.Once
	writeCh         chan WriteOp
)

func startBoardWriter() {
	boardWriterOnce.Do(func() {
		writeCh = make(chan WriteOp, 256)
		go boardWriterLoop()
	})
}

func boardWriterLoop() {
	for op := range writeCh {
		if op.mode == "overwrite" {
			atomicWrite(op.path, op.text)
		} else {
			appendFile(op.path, op.text)
		}
		if op.done != nil {
			close(op.done)
		}
	}
}

// appendFile 追加写（board.md 专用，append-only，§2 规则 2）。
func appendFile(path, text string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	_, _ = w.WriteString(text)
	_ = w.Flush()
	_ = f.Sync()
	_ = f.Close()
}

// atomicWrite 临时文件 + rename 整写（照抄 saveKeys 模式）：
// meta.json 等非 append-only 文件必须整写，绝不能与 board.md 共用 append 通道。
func atomicWrite(path, text string) {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// appendBoard 追加一节到 board.md（引擎唯一写入口）。
// done 非 nil 时阻塞到落盘完成——接力模式下下一位发言的上下文读取
// 必须看到上一位的追加，串行语义靠这个保证。
func appendBoard(path, text string) {
	startBoardWriter()
	done := make(chan struct{})
	writeCh <- WriteOp{text: text, path: path, done: done}
	<-done
}

// parseBoard 按机器锚点切分（§2 规则 4：解析不依赖标题层级，
// 模型正文里的 ### 与 ``` 围栏不会打断切分）。
func parseBoard(content string) []Speech {
	var speeches []Speech
	matches := anchorRe.FindAllStringSubmatchIndex(content, -1)
	for i, m := range matches {
		s := Speech{
			Round:   atoi(content[m[2]:m[3]]),
			Speaker: content[m[4]:m[5]],
			Rev:     0,
		}
		if m[6] >= 0 {
			s.Role = content[m[6]:m[7]]
		}
		if m[8] >= 0 {
			s.Rev = atoi(content[m[8]:m[9]])
		}
		end := len(content)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		s.Body = strings.TrimRight(content[m[1]:end], "\n")
		speeches = append(speeches, s)
	}
	return speeches
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// buildRelayContext 接力上下文视图：问题 + 前序全部发言（§3.1）。
// 同一 speaker 多版本取最新：先比 round、再比 rev（§2 规则 3）。
// 必须带 round：第 2 轮综合发言 rev=0 与第 1 轮 rev=0 同键，只比 rev 会两段都当最新。
func buildRelayContext(question string, speeches []Speech) string {
	var b strings.Builder
	b.WriteString("# 讨论黑板\n\n## 问题\n" + question + "\n\n")
	latest := map[string][2]int{}
	for _, s := range speeches {
		cur := latest[s.Speaker]
		if s.Round > cur[0] || (s.Round == cur[0] && s.Rev > cur[1]) {
			latest[s.Speaker] = [2]int{s.Round, s.Rev}
		}
	}
	for _, s := range speeches {
		if [2]int{s.Round, s.Rev} == latest[s.Speaker] {
			b.WriteString(s.Body + "\n\n")
		}
	}
	return b.String()
}

// 导出（§8 会话导出两种格式）：paste = 可粘贴格式（去过程噪音），
// full = 完整记录（board.md 全文，含修订轨迹）。

// verdictRe 表态专用围栏（M3 圆桌用；导出只剥该围栏，不剥正文里的 json 示例）。
var verdictRe = regexp.MustCompile("(?s)```aiteamwork-verdict.*?```")

// anchorLineRe 机器锚点整行（导出前剥掉，注释噪音既占 token 又易误导对面模型）。
var anchorLineRe = regexp.MustCompile(`<!-- at:round=\d+ speaker=\S+(?: role=\S+)?(?: rev=\d+)? -->\n?`)

// stripForExport 剥机器锚点 + 表态围栏（只剥专用围栏，正文 json 示例保留）。
func stripForExport(s string) string {
	s = verdictRe.ReplaceAllString(s, "")
	s = anchorLineRe.ReplaceAllString(s, "")
	return s
}

// buildPasteExport 可粘贴格式：问题 + 各模型最终立场 + 结论。
// 立场取每 speaker 的最新版本（round 大者优先，同 round 取 rev 大者）。
// names：id→显示名映射（config.json），导出标题用显示名而非内部 id——
// 这个格式的主要用途是贴给外部 AI，id 对面看不懂。
func buildPasteExport(question string, speeches []Speech, names map[string]string, rx *RelayExport) string {
	var b strings.Builder
	b.WriteString("# 问题\n\n" + question + "\n\n")
	latest := map[string][2]int{}
	for _, s := range speeches {
		cur := latest[s.Speaker]
		if s.Round > cur[0] || (s.Round == cur[0] && s.Rev > cur[1]) {
			latest[s.Speaker] = [2]int{s.Round, s.Rev}
		}
	}
	for _, s := range speeches {
		if [2]int{s.Round, s.Rev} != latest[s.Speaker] {
			continue
		}
		title := fmt.Sprintf("## %s（第 %d 轮%s）\n\n", displayName(s.Speaker, names), s.Round, revNote(s.Rev))
		// 快速模式：段4 是主席收口而不是"第 2 轮修订"，标题要如实（§3.1）
		if rx != nil && rx.Chair != "" && s.Speaker == rx.Chair && s.Round >= 2 {
			title = fmt.Sprintf("## %s（主席结论）\n\n", displayName(s.Speaker, names))
		}
		b.WriteString(title + stripForExport(s.Body) + "\n\n")
	}
	b.WriteString(renderRelayChanges(rx, names))
	return b.String()
}

// RelayExport 快速模式导出的附加信息（从 meta.json 读；圆桌会话为空）。
type RelayExport struct {
	Changes     []ChangeItem
	Disposals   []ChairDisposal
	Undisposed  []string
	Chair       string
	FormatNotes []map[string]any
}

// relayExportFromMeta 从 meta 还原快速模式导出信息；圆桌会话或旧会话返回 nil。
func relayExportFromMeta(meta map[string]any) *RelayExport {
	if meta == nil {
		return nil
	}
	rx := &RelayExport{}
	changed := false
	if v, ok := meta["relayChanges"]; ok {
		if raw, err := json.Marshal(v); err == nil && json.Unmarshal(raw, &rx.Changes) == nil && len(rx.Changes) > 0 {
			changed = true
		}
	}
	if v, ok := meta["relayDisposals"]; ok {
		if raw, err := json.Marshal(v); err == nil {
			_ = json.Unmarshal(raw, &rx.Disposals)
		}
	}
	if v, ok := meta["relayUndisposed"]; ok {
		if raw, err := json.Marshal(v); err == nil && json.Unmarshal(raw, &rx.Undisposed) == nil && len(rx.Undisposed) > 0 {
			changed = true
		}
	}
	if v, ok := meta["chairByRound"]; ok {
		var chairs []struct {
			Chair string `json:"chair"`
		}
		if raw, err := json.Marshal(v); err == nil && json.Unmarshal(raw, &chairs) == nil && len(chairs) > 0 {
			rx.Chair = chairs[len(chairs)-1].Chair
		}
	}
	if v, ok := meta["relayFormatNotes"]; ok {
		if raw, err := json.Marshal(v); err == nil {
			_ = json.Unmarshal(raw, &rx.FormatNotes)
		}
	}
	if !changed {
		return nil
	}
	return rx
}

// renderRelayChanges 导出「谁改了什么」+「未处置」+「格式瑕疵」披露（§3.1 / §4.3）。
// 快速模式没有台账，这三块就是它等价于圆桌「少数派 / parked」的披露义务：
// 主席漏掉某条变更、模型没按机读格式作答，都必须被第三方看见，不能静默消失。
func renderRelayChanges(rx *RelayExport, names map[string]string) string {
	if rx == nil || (len(rx.Changes) == 0 && len(rx.Undisposed) == 0 && len(rx.FormatNotes) == 0) {
		return ""
	}
	var b strings.Builder
	if len(rx.Changes) > 0 {
		disp := map[string]ChairDisposal{}
		for _, d := range rx.Disposals {
			disp[d.ID] = d
		}
		b.WriteString("## 谁改了什么\n\n")
		for _, c := range rx.Changes {
			line := fmt.Sprintf("- %s [%s] %s（%s）", c.ID, c.Tag, c.Target, displayName(c.By, names))
			if d, ok := disp[c.ID]; ok {
				line += " → " + d.Action
				if d.Reason != "" {
					line += "：" + d.Reason
				}
			} else {
				line += " → 未处置"
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}
	if len(rx.Undisposed) > 0 {
		byID := map[string]ChangeItem{}
		for _, c := range rx.Changes {
			byID[c.ID] = c
		}
		b.WriteString(fmt.Sprintf("## 未处置（主席未覆盖，共 %d 条）\n\n", len(rx.Undisposed)))
		for _, id := range rx.Undisposed {
			if c, ok := byID[id]; ok {
				b.WriteString(fmt.Sprintf("- %s [%s] %s（%s 提出）\n", id, c.Tag, c.Target, displayName(c.By, names)))
			} else {
				b.WriteString("- " + id + "\n")
			}
		}
		b.WriteString("\n")
	}

	if len(rx.FormatNotes) > 0 {
		b.WriteString("## 格式瑕疵（未按机读格式作答，主席处置仅供参考）\n\n")
		for _, n := range rx.FormatNotes {
			speaker, _ := n["speaker"].(string)
			notes, _ := n["notes"].([]any)
			b.WriteString(fmt.Sprintf("- %s：\n", displayName(speaker, names)))
			for _, item := range notes {
				if s, ok := item.(string); ok {
					b.WriteString(fmt.Sprintf("  - %s\n", s))
				}
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// displayName 优先显示名，缺失回退内部 id（配置外的 speaker 不至于变空白标题）。
func displayName(speaker string, names map[string]string) string {
	if n, ok := names[speaker]; ok && n != "" {
		return n
	}
	return speaker
}

func revNote(rev int) string {
	if rev > 0 {
		return "，修订版"
	}
	return ""
}

// renderMinority 结论页少数派披露（§6：多数共识时强制必选，不接受"仅标注 label"）。
// 非多数共识或列表为空返回 ""（全体共识允许省略该板块）。
func renderMinority(label string, list []MinorityOpinion, names map[string]string) string {
	if len(list) == 0 || !strings.HasPrefix(label, "多数共识") {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 保留意见（少数派）\n\n")
	for _, m := range list {
		reason := strings.TrimSpace(m.Reason)
		if reason == "" {
			reason = "未给出具体异议"
		}
		b.WriteString(fmt.Sprintf("- %s（%s）：%s\n", displayName(m.Speaker, names), m.Verdict, reason))
	}
	return b.String()
}

// renderParked 保留分歧披露（§4.1：结论页必须披露"未获提出方确认、已转保留分歧"的条数与明细）。
// parked 不是"已解决"，导出时不许静默消失。
func renderParked(parked []Issue) string {
	if len(parked) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("## 保留分歧（未获提出方确认，已转 parked，共 %d 条）\n\n", len(parked)))
	for _, is := range parked {
		b.WriteString(fmt.Sprintf("- %s（提出方 %s，第 %d 轮）：%s\n", is.ID, is.RaisedBy, is.Round, normalizeClaim(is.Claim)))
	}
	return b.String()
}

// buildFullExport 完整记录：board.md 剥锚点后全文（原稿与修订版都保留）。
func buildFullExport(board string) string {
	return stripForExport(board)
}

// writeMeta 写 meta.json（原子整写：临时文件+rename，绝不与 board.md 共用 append 通道；
// 等待落盘完成，保证下一次读能拿到本次基线）。
func writeMeta(dir string, m map[string]any) {
	startBoardWriter()
	data, _ := json.MarshalIndent(m, "", "  ")
	done := make(chan struct{})
	writeCh <- WriteOp{text: string(data) + "\n", path: filepath.Join(dir, "meta.json"), mode: "overwrite", done: done}
	<-done
}

// sessions 根目录：绿色版 = exe 同目录 sessions/。
func sessionsRoot() string {
	exe, err := os.Executable()
	if err != nil {
		return "sessions"
	}
	return filepath.Join(filepath.Dir(exe), "sessions")
}

// sessionsRootFn 可替换（测试注入会话根目录用，与 newSessionDirFn 同模式）。
var sessionsRootFn = sessionsRoot

var sessionSeq uint64

func newSessionDir() string {
	// 秒级时间戳 + 单调序号：同秒启动的会话（测试密集启动/生产瞬时重开）目录名不碰撞，
	// 避免 board.md/meta.json/ledger.json 跨会话污染。
	name := fmt.Sprintf("%s-%d", time.Now().Format("20060102-150405"), atomic.AddUint64(&sessionSeq, 1))
	return filepath.Join(sessionsRootFn(), name)
}

// renderAbsent 缺席说明（§3.4）：未收敛时 renderMinority 不出文本，
// 若不单独披露缺席者，导出会让用户以为所有模型都参与过讨论。
func renderAbsent(absent map[string]string, names map[string]string) string {
	if len(absent) == 0 {
		return ""
	}
	ids := make([]string, 0, len(absent))
	for id := range absent {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	b.WriteString("## 缺席说明（未参与本轮，视同未表态，已计入分母）\n\n")
	for _, id := range ids {
		fmt.Fprintf(&b, "- **%s**：%s\n", displayName(id, names), absent[id])
	}
	return b.String()
}
