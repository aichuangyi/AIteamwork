package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPersistPartialTruncatedMarker pi 审核 P3：流读取中断（truncated=true）时
// 黑板必须带「…（已截断）」标注；非截断（如用户停止）只带中断标注，不得出现截断字样。
func TestPersistPartialTruncatedMarker(t *testing.T) {
	dir := t.TempDir()
	s := &Session{Dir: dir, BoardPath: filepath.Join(dir, "board.md")}
	m := ModelConfig{ID: "model-1", Persona: "proposer"}

	persistPartial(s, m, 1, 0, "部分正文", "", "上游连接中断", true)
	data, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "…（已截断）") {
		t.Fatalf("截断落盘应带「…（已截断）」标注，实际：%s", string(data))
	}
	if !strings.Contains(string(data), "部分正文") {
		t.Fatalf("部分正文未写入黑板：%s", string(data))
	}

	s2 := &Session{Dir: dir, BoardPath: filepath.Join(dir, "board2.md")}
	persistPartial(s2, m, 1, 0, "已说一半", "", "已停止", false)
	data2, err := os.ReadFile(s2.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data2), "已截断") {
		t.Fatalf("未截断的停止不应带截断标注：%s", string(data2))
	}
	if !strings.Contains(string(data2), "发言中断（已停止）") {
		t.Fatalf("应带中断标注：%s", string(data2))
	}
}
