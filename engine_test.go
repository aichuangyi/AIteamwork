package main

import "testing"

// subscribe 断线续传：订阅后应按 seq 补发 since 之后的积压事件。
func TestSubscribeReplaysBacklog(t *testing.T) {
	h := &hub{clients: map[*hubClient]struct{}{}}
	for _, typ := range []string{"round_start", "speaker_start", "delta"} {
		h.publish(typ, map[string]any{"x": typ})
	}

	// 模拟断线重连：since=1，应补发 seq 2、3
	ch, unsub := h.subscribe(1)
	var got []int
	for i := 0; i < 2; i++ {
		e := <-ch
		got = append(got, e.Seq)
	}
	unsub()
	if got[0] != 2 || got[1] != 3 {
		t.Fatalf("补发 seq 错误: %v，期望 [2 3]", got)
	}

	// since=0 全量补发
	ch2, unsub2 := h.subscribe(0)
	var all []int
	for i := 0; i < 3; i++ {
		e := <-ch2
		all = append(all, e.Seq)
	}
	unsub2()
	if all[0] != 1 || all[1] != 2 || all[2] != 3 {
		t.Fatalf("全量补发 seq 错误: %v，期望 [1 2 3]", all)
	}
}

// P1-2：hub 裁剪到 2000 条后，seq 仍唯一递增（裁剪不动独立计数器）。
func TestHubSeqUniqueAfterTrim(t *testing.T) {
	h := &hub{clients: map[*hubClient]struct{}{}}
	const n = 2005
	seen := make(map[int]struct{}, n)
	last := 0
	for i := 0; i < n; i++ {
		e := h.publish("delta", map[string]any{"i": i})
		if e.Seq <= last {
			t.Fatalf("seq 未递增：第 %d 条 seq=%d（上一条 %d）", i, e.Seq, last)
		}
		if _, dup := seen[e.Seq]; dup {
			t.Fatalf("seq 重复：%d", e.Seq)
		}
		seen[e.Seq] = struct{}{}
		last = e.Seq
	}
	if len(h.log) != 2000 {
		t.Fatalf("log 应裁剪到 2000，实际 %d", len(h.log))
	}
	if h.log[0].Seq != 6 || h.log[len(h.log)-1].Seq != 2005 {
		t.Fatalf("裁剪后首尾 seq 错误：%d..%d", h.log[0].Seq, h.log[len(h.log)-1].Seq)
	}
}
