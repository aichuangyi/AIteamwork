package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v0.11.0 会话管理：历史会话「⋯」菜单对应的三个端点（重命名 / 置顶 / 删除）
// + 置顶排序 + 写端点同源闸门 + 读黑板仍可用。
func TestSessionManageRenamePinDelete(t *testing.T) {
	dir := t.TempDir()
	orig := sessionsRootFn
	sessionsRootFn = func() string { return dir }
	defer func() { sessionsRootFn = orig }()

	mk := func(sid, question, started string) {
		sd := filepath.Join(dir, sid)
		if err := os.MkdirAll(sd, 0o755); err != nil {
			t.Fatal(err)
		}
		board := "# 讨论黑板\n\n## 问题\n" + question + "\n"
		if err := os.WriteFile(filepath.Join(sd, "board.md"), []byte(board), 0o644); err != nil {
			t.Fatal(err)
		}
		writeMeta(sd, map[string]any{"id": sid, "question": question, "mode": "relay", "startedAt": started})
	}
	mk("s-old", "旧问题", "2026-01-01T10:00:00Z")
	mk("s-new", "新问题", "2026-01-02T10:00:00Z")

	mux := newMux(8237)
	do := func(method, path, body, origin string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:8237"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	type item struct {
		ID     string `json:"id"`
		Q      string `json:"question"`
		Pinned bool   `json:"pinned"`
	}
	list := func() []item {
		code, body := do(http.MethodGet, "/api/sessions", "", "")
		if code != http.StatusOK {
			t.Fatalf("list status = %d, body = %s", code, body)
		}
		var out []item
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("list decode: %v, body = %s", err, body)
		}
		return out
	}
	origin := "http://127.0.0.1:8237"

	// 1) 初始：时间倒序（新的在前），都没置顶
	got := list()
	if len(got) != 2 || got[0].ID != "s-new" || got[1].ID != "s-old" {
		t.Fatalf("初始排序应为 [s-new s-old]，实际 %+v", got)
	}
	if got[1].Pinned {
		t.Fatalf("初始不应置顶: %+v", got[1])
	}

	// 2) 重命名：meta.question 更新；空标题被拒；基础字段不丢
	if code, body := do(http.MethodPost, "/api/session/s-old/rename", `{"question":"改过的标题"}`, origin); code != http.StatusOK {
		t.Fatalf("rename status = %d, body = %s", code, body)
	}
	if q := asString(readMeta(filepath.Join(dir, "s-old"))["question"]); q != "改过的标题" {
		t.Fatalf("meta.question = %q, want 改过的标题", q)
	}
	// 本仓库约定：业务错误用 200 + body.error（前端读 r.error），不靠状态码
	if _, body := do(http.MethodPost, "/api/session/s-old/rename", `{"question":"   "}`, origin); !strings.Contains(body, "error") {
		t.Fatalf("空标题应返回 error: %s", body)
	}
	if q := asString(readMeta(filepath.Join(dir, "s-old"))["question"]); q != "改过的标题" {
		t.Fatalf("空标题不应改动 meta.question，实际 %q", q)
	}
	if m := readMeta(filepath.Join(dir, "s-old")); asString(m["mode"]) != "relay" || asString(m["startedAt"]) == "" {
		t.Fatalf("rename 抹掉了基础字段: %+v", m)
	}

	// 3) 置顶：旧会话排到最前；取消置顶恢复时间序
	if code, body := do(http.MethodPost, "/api/session/s-old/pin", `{"pinned":true}`, origin); code != http.StatusOK {
		t.Fatalf("pin status = %d, body = %s", code, body)
	}
	got = list()
	if got[0].ID != "s-old" || !got[0].Pinned {
		t.Fatalf("置顶后 s-old 应排最前且 pinned=true: %+v", got)
	}
	if code, body := do(http.MethodPost, "/api/session/s-old/pin", `{"pinned":false}`, origin); code != http.StatusOK {
		t.Fatalf("unpin status = %d, body = %s", code, body)
	}
	if got = list(); got[0].ID != "s-new" {
		t.Fatalf("取消置顶后应恢复时间序: %+v", got)
	}

	// 4) 同源闸门：跨源 / 缺 Origin 的写请求一律 403；读黑板不受影响
	if code, _ := do(http.MethodPost, "/api/session/s-old/pin", `{"pinned":true}`, "http://evil.example"); code != http.StatusForbidden {
		t.Fatalf("跨源 pin 应 403，实际 %d", code)
	}
	if code, _ := do(http.MethodPost, "/api/session/s-old/rename", `{"question":"x"}`, ""); code != http.StatusForbidden {
		t.Fatalf("缺 Origin 的 rename 应 403，实际 %d", code)
	}
	if code, body := do(http.MethodGet, "/api/session/s-old/board", "", ""); code != http.StatusOK || !strings.Contains(body, "旧问题") {
		t.Fatalf("回看黑板应 200 且带问题文本，实际 %d %s", code, body)
	}

	// 5) 删除：目录被移除，列表只剩一个；再删同 id 返回 error
	if code, body := do(http.MethodPost, "/api/session/s-old/delete", "", origin); code != http.StatusOK {
		t.Fatalf("delete status = %d, body = %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(dir, "s-old")); !os.IsNotExist(err) {
		t.Fatalf("会话目录应被删除: %v", err)
	}
	if got = list(); len(got) != 1 || got[0].ID != "s-new" {
		t.Fatalf("删除后列表应只剩 s-new: %+v", got)
	}
	if _, body := do(http.MethodPost, "/api/session/s-old/delete", "", origin); !strings.Contains(body, "error") {
		t.Fatalf("删不存在的会话应返回 error: %s", body)
	}

	// 6) 路径穿越与未知动作被拒
	if code, _ := do(http.MethodPost, "/api/session/..%2Fetc/pin", `{"pinned":true}`, origin); code == http.StatusOK {
		t.Fatal("路径穿越应被拒")
	}
	if code, _ := do(http.MethodPost, "/api/session/s-new/bogus", "", origin); code != http.StatusNotFound {
		t.Fatalf("未知动作应 404，实际 %d", code)
	}
}
