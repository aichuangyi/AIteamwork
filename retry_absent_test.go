package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// drainEvents collects every event from the subscribe point until `idle` silence.
func drainEvents(h *hub, idle time.Duration) []Event {
	ch, unsub := h.subscribe(0)
	defer unsub()
	var got []Event
	for {
		select {
		case e := <-ch:
			got = append(got, e)
		case <-time.After(idle):
			return got
		}
	}
}

func countEvents(evs []Event, typ string) int {
	n := 0
	for _, e := range evs {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func eventSpeakers(evs []Event, typ string) []string {
	var out []string
	for _, e := range evs {
		if e.Type != typ {
			continue
		}
		var d struct {
			Speaker string `json:"speaker"`
		}
		raw, _ := json.Marshal(e.Data)
		_ = json.Unmarshal(raw, &d)
		out = append(out, d.Speaker)
	}
	return out
}

func okSSE(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	raw, _ := json.Marshal(map[string]any{"choices": []map[string]any{{
		"index": 0, "delta": map[string]any{"content": text}, "finish_reason": nil,
	}}})
	fmt.Fprintf(w, "data: %s\n\n", raw)
	raw, _ = json.Marshal(map[string]any{"choices": []map[string]any{{
		"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
	}}})
	fmt.Fprintf(w, "data: %s\n\n", raw)
}

func relayModels(srvURL string) []ModelConfig {
	mk := func(id string) ModelConfig {
		return ModelConfig{
			ID: id, Name: id, Persona: id, Provider: "openai",
			BaseURL: srvURL, Model: id + "-x", APIKey: "k",
			Caps: Capabilities{SupportsSystem: true, SupportsTemperature: true},
		}
	}
	return []ModelConfig{mk("model-a"), mk("model-b")}
}

// 3.4-2/3: persistent 500 -> 3 attempts total, 2 retry events,
// absent but session continues, board gets only the successful speech.
func TestRelayRetryExhaustedThenAbsent(t *testing.T) {
	var attemptsB int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model == "model-b-x" {
			atomic.AddInt32(&attemptsB, 1)
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		okSSE(w, "speech-a")
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startSession(cfg, relayModels(srv.URL), "how to evaluate?", "relay")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 30*time.Second) {
		t.Fatalf("one failing model must not abort: status=%q", s.Status)
	}
	if got := atomic.LoadInt32(&attemptsB); got != 3 {
		t.Fatalf("max attempts must be 3, got %d", got)
	}

	evs := drainEvents(globalHub, 300*time.Millisecond)
	if n := countEvents(evs, "retry"); n != 2 {
		t.Fatalf("3 attempts must emit 2 retry events, got %d", n)
	}
	if got := eventSpeakers(evs, "absent"); len(got) != 1 || got[0] != "model-b" {
		t.Fatalf("expected exactly one absent for model-b, got %v", got)
	}

	board, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(board), "speech-a") {
		t.Fatalf("successful speech missing from board: %q", board)
	}
	if strings.Contains(string(board), "model-b") {
		t.Fatalf("absent model must not write board: %q", board)
	}
	meta := readMeta(s.Dir)
	absent, _ := meta["absent"].(map[string]any)
	if _, ok := absent["model-b"]; !ok {
		t.Fatalf("meta.absent must record model-b, got %v", meta["absent"])
	}
}

// 3.4-3: 200 with empty body counts as failure: retried, never written as empty segment.
func TestRetryEmptyResponseNotWritten(t *testing.T) {
	var attemptsB int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model == "model-b-x" {
			atomic.AddInt32(&attemptsB, 1)
			w.Header().Set("Content-Type", "text/event-stream")
			return // 200, empty body
		}
		okSSE(w, "speech-a")
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 20

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startSession(cfg, relayModels(srv.URL), "empty response?", "relay")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 30*time.Second) {
		t.Fatalf("status=%q", s.Status)
	}
	if got := atomic.LoadInt32(&attemptsB); got != 3 {
		t.Fatalf("empty response must retry up to 3 attempts, got %d", got)
	}
	board, err := os.ReadFile(s.BoardPath)
	if err != nil {
		t.Fatal(err)
	}
	// v1.3 四段式：A 开题（round=1）+ A 主席收口（round=2）两段；
	// B 空响应重试 3 次后缺席，不写段。
	if n := len(parseBoard(string(board))); n != 2 {
		t.Fatalf("四段式下 A 应写两段（开题 + 主席收口），实际 %d 段，board=%q", n, board)
	}
	if !strings.Contains(string(board), "at:round=2 speaker=model-a") {
		t.Fatalf("主席收口段缺失: %q", board)
	}
	if meta := readMeta(s.Dir); meta["absent"] == nil {
		t.Fatal("meta.absent must record the empty-response model")
	}
}

// 3.4-1: all models absent -> nobody to discuss -> error, never a "consensus".
func TestRelayAllAbsentIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.TimeoutSec = 10

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startSession(cfg, relayModels(srv.URL), "all down?", "relay")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "error", 60*time.Second) {
		t.Fatalf("all absent must end in error, got %q", s.Status)
	}
	if got := eventSpeakers(drainEvents(globalHub, 300*time.Millisecond), "absent"); len(got) != 2 {
		t.Fatalf("expected 2 absent events, got %v", got)
	}
}

// 3.4-1/4 (partner P2): roundtable N=3 with one persistent failure:
// denominator stays 3 (no convergence), absentee disclosed in meta/export text,
// absent_decision published exactly once at streak==2.
func TestRoundtableAbsentKeepsDenominatorAndDiscloses(t *testing.T) {
	var attemptsB int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Model {
		case "model-b-x":
			atomic.AddInt32(&attemptsB, 1)
			http.Error(w, "boom", http.StatusInternalServerError)
		case "model-a-x":
			okSSE(w, "a: cost unclear.\n\n```aiteamwork-verdict\n"+
				`{"verdict":"DISAGREE","steelman":[{"target":"model-c-x","summary":"both"}],"objections":[{"id":"I1","status":"open","reason":"cap unclear"}],"new_issues":[]}`+"\n```\n")
		default:
			okSSE(w, "c: both.\n\n```aiteamwork-verdict\n"+
				`{"verdict":"DISAGREE","steelman":[{"target":"model-a-x","summary":"by dimension"}],"objections":[{"id":"I1","status":"open","reason":"cost open"}],"new_issues":[]}`+"\n```\n")
		}
	}))
	defer srv.Close()

	cfg := defaultConfig()
	cfg.Settings.MaxRounds = 1
	cfg.Settings.TimeoutSec = 20

	// 防跨用例事件串场：清掉上一场 retry/absent 事件（startSession 内也会再清一次）
	globalHub.resetLog()
	s, err := startSession(cfg, roundtableModels(srv.URL), "how to evaluate?", "roundtable")
	if err != nil {
		t.Fatal(err)
	}
	defer s.cancel()
	if !waitStatus(s, "done", 90*time.Second) {
		t.Fatalf("absence must not break the roundtable: status=%q", s.Status)
	}

	meta := readMeta(s.Dir)
	if conv, _ := meta["converged"].(bool); conv {
		t.Fatal("2 of 3 speaking must not converge: denominator is the 3 present models")
	}
	absentMd, _ := meta["absentMd"].(string)
	if !strings.Contains(absentMd, "缺席说明") || !strings.Contains(absentMd, "reviewer") {
		t.Fatalf("meta.absentMd must disclose the absentee by display name, got %q", absentMd)
	}
	absentMap, _ := meta["absent"].(map[string]any)
	if absentMap["model-b"] == nil {
		t.Fatalf("meta.absent must record model-b, got %v", meta["absent"])
	}

	evs := drainEvents(globalHub, 400*time.Millisecond)
	if n := countEvents(evs, "absent_decision"); n != 1 {
		t.Fatalf("absent_decision must fire exactly once at streak==2, got %d", n)
	}

	minority := renderMinority("多数共识（2/3）", []MinorityOpinion{
		{Speaker: "model-b", Verdict: "DISAGREE", Reason: "x"},
	}, map[string]string{"model-b": "model-b"})
	if !strings.Contains(minority, "保留意见") {
		t.Fatalf("renderMinority must emit the minority section: %q", minority)
	}
	out := renderAbsent(map[string]string{"model-b": "HTTP 500"}, map[string]string{"model-b": "model-b"})
	if !strings.Contains(out, "缺席说明") || !strings.Contains(out, "HTTP 500") {
		t.Fatalf("renderAbsent must carry the reason: %q", out)
	}
	if renderAbsent(map[string]string{}, nil) != "" {
		t.Fatal("renderAbsent must be empty when nobody is absent")
	}
}

// 3.4-1: absentees are rewritten (not duplicated) into the minority list; AGREE/Total untouched.
func TestApplyAbsentMinority(t *testing.T) {
	res := &ConvergenceResult{Converged: true, Label: "majority(3/4)", AGREE: 3, Total: 4,
		Minority: []MinorityOpinion{{Speaker: "model-2", Verdict: "DISAGREE", Reason: "cost underestimated"}}}
	applyAbsentMinority(res, map[string]string{"model-2": "HTTP 500", "model-4": "timeout"}, "")
	if len(res.Minority) != 2 {
		t.Fatalf("want 2 entries (rewrite + append), got %d: %+v", len(res.Minority), res.Minority)
	}
	if res.Minority[0].Verdict != "缺席" || !strings.Contains(res.Minority[0].Reason, "HTTP 500") {
		t.Fatalf("existing entry must become absent+reason, got %+v", res.Minority[0])
	}
	if res.Minority[1].Speaker != "model-4" || !strings.Contains(res.Minority[1].Reason, "视同 DISAGREE") {
		t.Fatalf("absentee must be appended, got %+v", res.Minority[1])
	}
	if res.AGREE != 3 || res.Total != 4 {
		t.Fatalf("absence must not change denominator: %d/%d", res.AGREE, res.Total)
	}
	applyAbsentMinority(nil, map[string]string{"x": "y"}, "")
	empty := &ConvergenceResult{}
	applyAbsentMinority(empty, nil, "")
	if len(empty.Minority) != 0 {
		t.Fatal("no absence -> no minority entry")
	}
}
