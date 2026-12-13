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
