/* AIteamwork M0 前端：地基验证 —— 窗口内 fetch 本机 HTTP 并显示返回字符串。
   M1 起在此骨架上接 SSE 流式与讨论引擎；M2 接停止/导出。 */

"use strict";

const $ = (id) => document.getElementById(id);

const state = {
  mode: "relay",      // relay | roundtable（M1 接力 / M3 圆桌）
  running: false,
};

/* ---------- 基础工具 ---------- */

function toast(text, warn = false) {
  const el = $("toast");
  el.textContent = text;
  el.classList.toggle("warn", warn);
  el.hidden = false;
  clearTimeout(toast._t);
  toast._t = setTimeout(() => { el.hidden = true; }, 2600);
}

function addMsg({ who, badge = "", body = "", cls = "" }) {
  const empty = $("emptyState");
  if (empty) empty.remove();

  const card = document.createElement("div");
  card.className = `msg ${cls}`.trim();

  const head = document.createElement("div");
  head.className = "msg-head";
  const whoEl = document.createElement("span");
  whoEl.className = "who";
  whoEl.textContent = who;
  head.appendChild(whoEl);
  if (badge) {
    const b = document.createElement("span");
    b.className = "badge";
    b.textContent = badge;
    head.appendChild(b);
  }
  card.appendChild(head);

  const bodyEl = document.createElement("div");
  bodyEl.className = "msg-body";
  bodyEl.textContent = body;
  card.appendChild(bodyEl);

  $("feed").appendChild(card);
  card.scrollIntoView({ block: "end" });
  return bodyEl;
}

async function api(path, opts = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...opts,
  });
  if (!res.ok) {
    const text = await res.text().catch(() => "");
    throw new Error(`HTTP ${res.status}: ${text || res.statusText}`);
  }
  return res.json();
}

/* ---------- M0 地基验证 ---------- */

async function runProbe() {
  const btn = $("btnProbe");
  btn.disabled = true;
  btn.textContent = "验证中…";
  try {
    const data = await api("/api/hello");
    addMsg({
      who: "地基验证",
      badge: `端口 ${data.port} · v${data.version}`,
      body: data.message,
      cls: "ok",
    });
    toast("地基验证通过");
  } catch (err) {
    addMsg({ who: "地基验证", body: `失败：${err.message}`, cls: "err" });
    toast("地基验证失败，详见消息卡片", true);
  } finally {
    btn.disabled = false;
    btn.textContent = "运行地基验证";
  }
}

/* ---------- 交互绑定 ---------- */

function bindUI() {
  $("btnProbe").addEventListener("click", runProbe);

  // 模式切换（M1/M3 才真正生效，M0 只记录选择）
  document.querySelectorAll("#modeTabs .tab").forEach((tab) => {
    tab.addEventListener("click", () => {
      document.querySelectorAll("#modeTabs .tab").forEach((t) => t.classList.remove("active"));
      tab.classList.add("active");
      state.mode = tab.dataset.mode;
      toast(`模式：${state.mode === "relay" ? "接力" : "圆桌"}（M1/M3 生效）`);
    });
  });

  // 输入框：有内容才可开始（M1 接真实讨论）
  const q = $("question");
  q.addEventListener("input", () => {
    $("btnSend").disabled = q.value.trim().length === 0;
    q.style.height = "auto";
    q.style.height = Math.min(q.scrollHeight, 160) + "px";
  });
  q.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      if (!$("btnSend").disabled) $("btnSend").click();
    }
  });

  // M0：发送按钮 = 地基验证（讨论引擎 M1 接入）
  $("btnSend").addEventListener("click", () => {
    if (state.running) return;
    if (q.value.trim()) runProbe();
  });

  // 占位：M1 配置面板
  $("btnSettings").addEventListener("click", () => toast("模型配置面板在 M1 交付"));
}

document.addEventListener("DOMContentLoaded", () => {
  $("ver").textContent = "v" + (window.AITEAMWORK_VERSION || "0.1.0");
  bindUI();
});
