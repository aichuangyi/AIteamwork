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
		f, err := os.OpenFile(op.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			if op.done != nil {
				close(op.done)
			}
			continue
		}
		w := bufio.NewWriter(f)
		_, _ = w.WriteString(op.text)
		_ = w.Flush()
		_ = f.Sync()
		_ = f.Close()
		if op.done != nil {
			close(op.done)
		}
	}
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
// 同一 speaker 多版本时取 rev 最大（§2 规则 3）。
func buildRelayContext(question string, speeches []Speech) string {
	var b strings.Builder
	b.WriteString("# 讨论黑板\n\n## 问题\n" + question + "\n\n")
	latest := map[string]int{}
	for _, s := range speeches {
		if s.Rev > latest[s.Speaker] {
			latest[s.Speaker] = s.Rev
		}
	}
	for _, s := range speeches {
		if s.Rev == latest[s.Speaker] {
			b.WriteString(s.Body + "\n\n")
		}
	}
	return b.String()
}

// writeMeta 写 meta.json（走同一写者通道，串行落盘）。
func writeMeta(dir string, m map[string]any) {
	startBoardWriter()
	data, _ := json.MarshalIndent(m, "", "  ")
	writeCh <- WriteOp{text: string(data) + "\n", path: filepath.Join(dir, "meta.json")}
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
