package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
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

func newSessionDir() string {
	name := time.Now().Format("20060102-150405")
	return filepath.Join(sessionsRoot(), name)
}
