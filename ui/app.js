/* AIteamwork M1 前端：模型配置面板 + 接力三栏发言区 + SSE 流式渲染 + 费用估算。
   事件契约（§7.2）：round_start / speaker_start / delta / reasoning_delta /
   speaker_end / round_end / final / done / stopped / error，每条带 seq 支持断线续传。 */

"use strict";

const $ = (id) => document.getElementById(id);

const state = {
  config: null,        // {version, settings, models, hasKeys}
  running: false,
  checking: false,     // 点「开始」后正在做开跑门槛检查（Key 数量 + 连通性测试）
  starting: false,     // v0.11.9：startDebate 异步执行中（连点防护）
  mode: "relay",       // 当前讨论模式：relay 接力 / roundtable 圆桌
  es: null,            // EventSource
  sessionId: null,
  lastSession: null, // 最近一场会话 id（结束后仍可导出/回看）
  lastSeq: 0,
  sessions: [],        // /api/sessions 列表（侧栏「最近会话」）
  viewing: null,       // 正在回看的会话 id（只读）；与会话进行中的 sessionId 互斥
  reconnects: 0, // 重连限流计数：收到新消息才清零（B4）
  columns: {},         // speakerID -> {root, nameEl, stateEl, reasonEl, bodyEl, done}
  relayChair: false,   // 快速模式：主席（模型 1）收口段进行中——该段独立成卡（v0.11.6）
  usage: {},           // speakerID -> {prompt, completion}
  dupWarnKey: "",      // 上次已提示的同 baseUrl 重复集合（去重，避免无关保存反复弹）
};

/* ---------- 基础工具 ---------- */

function toast(text, warn = false) {
  const el = $("toast");
  el.textContent = text;
  el.classList.toggle("warn", warn);
  el.hidden = false;
  el.onclick = null; // 清除可能残留的「点击重连」处理器，避免旧提示误触发
  clearTimeout(toast._t);
  toast._t = setTimeout(() => { el.hidden = true; }, 2600);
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

/* ---------- 轻量 Markdown 渲染（先转义，再转结构；无外部依赖） ---------- */

function renderMarkdown(text) {
  let s = text
    .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const blocks = [];
  s = s.replace(/```([\s\S]*?)```/g, (_, code) => {
    blocks.push(code.replace(/\n$/, ""));
    return `\u0000B${blocks.length - 1}\u0000`;
  });
  s = s
    .replace(/^######\s+(.*)$/gm, "<h6>$1</h6>")
    .replace(/^#####\s+(.*)$/gm, "<h5>$1</h5>")
    .replace(/^####\s+(.*)$/gm, "<h4>$1</h4>")
    .replace(/^###\s+(.*)$/gm, "<h3>$1</h3>")
    .replace(/^##\s+(.*)$/gm, "<h2>$1</h2>")
    .replace(/^#\s+(.*)$/gm, "<h2>$1</h2>");
  const lines = s.split("\n");
  const out = [];
  let inList = false;
  for (const line of lines) {
    const m = line.match(/^\s*[-*]\s+(.*)$/);
    if (m) {
      if (!inList) { out.push("<ul>"); inList = true; }
      out.push(`<li>${m[1]}</li>`);
      continue;
    }
    if (inList) { out.push("</ul>"); inList = false; }
    out.push(line.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>"));
  }
  if (inList) out.push("</ul>");
  s = out.join("\n");
  s = s.replace(/\u0000B(\d+)\u0000/g, (_, i) => `<pre>${blocks[i]}</pre>`);
  return s;
}

/* ---------- 界面偏好：语言 / 主题 / 缩放（落 config.json —— 绿色版跟 exe 同级） ---------- */

const MIN_MODELS = 3; // 产品层下限（UI 与 /api/debate/start 一致；引擎内部保底仍是 2）
const MAX_MODELS = 6;

const I18N = {
  zh: {
    newChat: "新建对话", recent: "最近会话", noSessions: "暂无会话",
    models: "模型", settings: "设置", quit: "退出",
    relay: "接力", roundtable: "圆桌",
    quickTitle: "快速", quickMeta: "接力 · A→B→C→A 四段",
    quickDesc: "几个人依次发表意见，最后一位汇总。",
    discTitle: "讨论", discMeta: "圆桌 · 辩到共识",
    discDesc: "先各自盲答，再互相辩论，直到没有异议；如果没有达成共识，会明确告诉你还差哪些意见。",
    emptyTitle: "提出一个问题，多个模型轮流讨论直到共识",
    keyCheckTitle: "还不能开始对话",
    keyCheckGo: "确定",
    modelsTitle: "模型",
    addModel: "＋ 添加模型",
    settingsTitle: "设置",
    secAppearance: "外观与语言", secDiscussion: "讨论", secData: "数据与关于",
    labTheme: "主题", optDark: "深色", optLight: "亮色",
    themeLight: "亮色", themeDark: "暗色", langZh: "中文", langEn: "English",
    labUILang: "界面语言", labZoom: "界面缩放",
    optZoomSm: "小", optZoomMd: "标准", optZoomLg: "大",
    labFoldSidebar: "启动即折叠侧栏",
    labTimeout: "单次发言超时（秒）", labMaxRounds: "最大讨论轮数",
    labLang: "模型发言语言",
    btnOpenAppDir: "打开配置目录", btnOpenSessionsDir: "打开会话目录",
    dataHint: "绿色版：配置、Key、会话全部在 exe 同级目录，不写注册表、不写系统目录。",
    secUpdate: "更新", labAutoUpdate: "启动时自动检查新版本", labWebSearch: "联网搜索（每场讨论前检索一次）", btnCheckUpdate: "检查更新",
    updTitle: "发现新版本", updLater: "否，下载后下次启动更新", updNow: "是，立即升级并重启",
    updChecking: "正在检查…", updLatest: "已是最新版本", updHasNew: "有版本可以更新（当前 v{c}，最新 v{l}）", updFail: "检查失败：",
    updDownloading: "正在下载新版本…", updApplying: "正在重启并安装…",
    updPending: "新版本 v{v} 已下载，下次启动自动更新",
    updManual: "此版本未附带自动更新包，请到发布页手动下载",
    saveSettings: "保存设置",
    exportPaste: "复制可粘贴版", exportFull: "复制完整记录",
    askPlaceholder: "输入问题，Enter 发送，Shift+Enter 换行…",
    keysErr: "API Key 与当前 Windows 用户不匹配（换用户/换机器后需重新填写）",
    keysErrShort: "Key 与当前用户不匹配，需重新填写",
    dupBaseURL: "警告：有模型共用同一请求地址（{url}），可能不是独立评审",
    send: "开始", stop: "停止",
  },
  en: {
    newChat: "New chat", recent: "Recent", noSessions: "No sessions yet",
    models: "Models", settings: "Settings", quit: "Quit",
    relay: "Relay", roundtable: "Roundtable",
    quickTitle: "Quick", quickMeta: "Relay · A→B→C→A, 4 turns",
    quickDesc: "Models speak in turn; the last one summarizes.",
    discTitle: "Discussion", discMeta: "Roundtable · to consensus",
    discDesc: "Blind first answers, then debate until no objections; if no consensus, you'll be told exactly which views are still open.",
    emptyTitle: "Ask a question — the models debate until they agree",
    keyCheckTitle: "Cannot start yet",
    keyCheckGo: "OK",
    modelsTitle: "Models",
    addModel: "+ Add model",
    settingsTitle: "Settings",
    secAppearance: "Appearance & language", secDiscussion: "Discussion", secData: "Data & about",
    labTheme: "Theme", optDark: "Dark", optLight: "Light",
    themeLight: "Light", themeDark: "Dark", langZh: "Chinese", langEn: "English",
    labUILang: "UI language", labZoom: "Zoom",
    optZoomSm: "Small", optZoomMd: "Default", optZoomLg: "Large",
    labFoldSidebar: "Start with the sidebar collapsed",
    labTimeout: "Timeout per turn (s)", labMaxRounds: "Max rounds",
    labLang: "Model reply language",
    btnOpenAppDir: "Open config folder", btnOpenSessionsDir: "Open sessions folder",
    dataHint: "Portable build: config, keys and sessions live next to the exe — no registry, no system folders.",
    secUpdate: "Updates", labAutoUpdate: "Check for updates at startup", labWebSearch: "Web search (once per debate)",
    btnCheckUpdate: "Check for updates",
    updTitle: "New version available", updLater: "No — download now, install on next launch", updNow: "Yes — update now and restart",
    updChecking: "Checking…", updLatest: "You're on the latest version", updHasNew: "A new version is available (current v{c}, latest v{l})", updFail: "Check failed: ",
    updDownloading: "Downloading…", updApplying: "Restarting to install…",
    updPending: "v{v} downloaded — installs on next launch",
    updManual: "This release has no auto-update package — download it from the release page",
    saveSettings: "Save settings",
    exportPaste: "Copy summary", exportFull: "Copy full log",
    askPlaceholder: "Ask anything. Enter to send, Shift+Enter for a new line…",
    send: "Start", stop: "Stop",
    keysErr: "API keys do not match the current Windows user (re-enter them after switching user/machine)",
    keysErrShort: "Keys do not match the current user — re-enter them",
    dupBaseURL: "Warning: models share the same endpoint ({url}); this may not be independent review",
  },
};

let UI_LANG = "zh";

function L(zh, en) { return UI_LANG === "en" ? en : zh; }

// 静态文案：data-i18n / data-i18n-ph；切回中文也要能还原，所以中英两份都存着
function applyLang(lang) {
  UI_LANG = lang === "en" ? "en" : "zh";
  const dict = I18N[UI_LANG];
  document.documentElement.lang = UI_LANG === "en" ? "en" : "zh-CN";
  document.querySelectorAll("[data-i18n]").forEach((el) => {
    const t = dict[el.dataset.i18n] || I18N.zh[el.dataset.i18n];
    if (t) el.textContent = t;
  });
  document.querySelectorAll("[data-i18n-ph]").forEach((el) => {
    const t = dict[el.dataset.i18nPh] || I18N.zh[el.dataset.i18nPh];
    if (t) el.placeholder = t;
  });
  document.querySelectorAll("[data-i18n-title]").forEach((el) => {
    const t = dict[el.dataset.i18nTitle] || I18N.zh[el.dataset.i18nTitle];
    if (t) { el.title = t; el.setAttribute("aria-label", t); }
  });
  // 快捷切语言按钮（侧栏底部 + 设置面板）的选中态与当前语言保持一致
  document.querySelectorAll("[data-lang-set]").forEach((b) => {
    const on = b.dataset.langSet === UI_LANG;
    b.classList.toggle("active", on);
    b.setAttribute("aria-pressed", on ? "true" : "false");
  });
}

const ZOOM_LEVELS = { sm: 0.9, md: 1, lg: 1.15 };

function applyTheme(theme) {
  document.documentElement.dataset.theme = theme === "light" ? "light" : "dark";
  // 快捷切主题按钮（侧栏底部 + 设置面板）的选中态与当前主题保持一致
  document.querySelectorAll("[data-theme-set]").forEach((b) => {
    const on = b.dataset.themeSet === document.documentElement.dataset.theme;
    b.classList.toggle("active", on);
    b.setAttribute("aria-pressed", on ? "true" : "false");
  });
}

// 用 body zoom + #app 高度补偿，避免 100vh 在缩放后溢出
function applyZoom(zoom) {
  document.documentElement.style.setProperty("--zoom", String(ZOOM_LEVELS[zoom] || 1));
}

function applySidebarCollapsed(flag) {
  $("app").classList.toggle("side-collapsed", !!flag);
}

// ---- 侧栏宽度（v0.11.2 用户实测：160px 太窄、全屏也窄、且不要横向滚动条）----
// settings.sidebarWidth（160–480，默认 240）；右缘拖拽条实时调整，松手落盘。
const SIDE_W_MIN = 160, SIDE_W_MAX = 480, SIDE_W_DEFAULT = 240;
let sideDrag = null; // 拖拽中：{ x: 起点 clientX, w: 起点宽度 }
function applySidebarWidth(px) {
  const w = Math.max(SIDE_W_MIN, Math.min(SIDE_W_MAX, px || SIDE_W_DEFAULT));
  document.documentElement.style.setProperty("--sidebar-w", w + "px");
  return w;
}
function currentSidebarWidth() {
  const v = parseInt(document.documentElement.style.getPropertyValue("--sidebar-w"), 10);
  return Number.isNaN(v) ? SIDE_W_DEFAULT : v;
}
async function setSidebarWidth(px, save) {
  const w = applySidebarWidth(px);
  if (save && state.config && state.config.settings) {
    state.config.settings.sidebarWidth = w;
    await persistConfig(null, L("侧栏宽度已调整", "Sidebar width adjusted"));
  }
}

// ---- 模型面板宽度（v0.11.3 用户实测：左边固定宽度不对、太窄、要可调）----
// settings.modelWidth（360–1600，0/未设 = 自适应撑满主区）；拖左缘分隔条实时改宽，松手落盘。
const MODEL_W_MIN = 360, MODEL_W_MAX = 1600;
let modelDrag = null; // 拖拽中：{ x: 起点 clientX, w: 起点宽度 }
function applyModelWidth(px) {
  const panel = $("modelPanel");
  const v = parseInt(px, 10);
  if (!v) {   // 0 / NaN → 自适应撑满主区（全屏就吃满全屏）
    panel.classList.remove("model-w-set");
    document.documentElement.style.removeProperty("--model-w");
    return 0;
  }
  const w = Math.max(MODEL_W_MIN, Math.min(MODEL_W_MAX, v));
  document.documentElement.style.setProperty("--model-w", w + "px");
  panel.classList.add("model-w-set");
  return w;
}
function currentModelWidth() {
  const panel = $("modelPanel");
  const v = parseInt(document.documentElement.style.getPropertyValue("--model-w"), 10);
  if (panel.classList.contains("model-w-set") && !Number.isNaN(v)) return v;
  return Math.round(panel.getBoundingClientRect().width) || 560;
}
async function setModelWidth(px, save) {
  const w = applyModelWidth(px);
  updateModelTableMode();
  if (save && state.config && state.config.settings) {
    state.config.settings.modelWidth = w;
    await persistConfig(null, L("模型面板宽度已调整", "Model panel width adjusted"));
  }
}
// 模型面板窄于 620px 时表格改纵向堆叠（按实测宽度切 .stacked，首列不会被压成「模型…」）
function updateModelTableMode() {
  const panel = $("modelPanel");
  if (!panel) return;
  const narrow = panel.getBoundingClientRect().width < 620;
  document.querySelectorAll("#modelCards .model-table").forEach((t) => {
    t.classList.toggle("stacked", narrow);
  });
}

function applyPrefs() {
  const s = (state.config && state.config.settings) || {};
  applyTheme(s.theme);
  applyZoom(s.zoom);
  applyLang(s.uiLang);
  applySidebarCollapsed(s.sidebarCollapsed);
  applySidebarWidth(s.sidebarWidth);
  applyModelWidth(s.modelWidth);
}
// 顶栏快捷入口（版本 / 亮暗 / 中英）：点击即时生效并立即落盘，无需再去设置面板保存
async function quickTheme(next) {
  applyTheme(next);
  if (!state.config || !state.config.settings) return;
  state.config.settings.theme = next;
  const sel = $("cfgTheme");
  if (sel) sel.value = next;
  await persistConfig(null, L("主题已切换", "Theme switched"));
}

async function quickLang(next) {
  applyLang(next);
  if (!state.config || !state.config.settings) return;
  state.config.settings.uiLang = next;
  const sel = $("cfgUILang");
  if (sel) sel.value = next;
  renderModels();   // 模型卡片里的动态标签按新语言重建
  renderSettings();
  await persistConfig(null, L("界面语言已切换", "UI language switched"));
}

// 「模型」「设置」是两个独立面板，同一时刻只开一个；打开时整页替换主区
// （首页大框 / 讨论区隐藏，面板撑满主区——纯净配置页，参考 FTR 整页替换）
function showPanel(id) {
  ["modelPanel", "settingsPanel"].forEach((p) => { $(p).hidden = p !== id; });
  $("btnModels").classList.toggle("active", id === "modelPanel");
  $("btnSettings").classList.toggle("active", id === "settingsPanel");
  const open = !!id;
  $("stage").classList.toggle("panel-open", open);
  if (open) {
    $("homeBox").hidden = true;
    $("board").hidden = true;
    updateModelTableMode();   // 面板宽度此时才可测：窄窗口/宽面板决定模型表是表格还是纵向堆叠
  } else {
    showHome(!state.running && !state.viewing); // showHome 内部同步 board 显隐
  }
}

/* 首页（居中大信息框）与讨论态互斥：首页只留发布任务的框；讨论 / 回看时只留底栏 */
function showHome(on) {
  const box = $("homeBox");
  const comp = $("composer");
  if (box) box.hidden = !on;
  if (comp) comp.hidden = on;
  const board = $("board");
  if (board) board.hidden = on; // 首页独占主区：空讨论区一并隐藏，不再占右侧 40px 侧条
}

/* 发布任务时的模式选择（快速=接力 / 讨论=圆桌）：卡片高亮 + 单选同步 + 修订行可见性 */
function selectMode(mode) {
  state.mode = mode === "roundtable" ? "roundtable" : "relay";
  document.querySelectorAll("#modeCards .mode-card").forEach((card) => {
    const on = card.dataset.mode === state.mode;
    card.classList.toggle("active", on);
    const input = card.querySelector("input");
    if (input) input.checked = on;
  });
}

async function openDir(target) {
  try {
    const r = await api("/api/open-dir", { method: "POST", body: JSON.stringify({ target }) });
    if (!r.ok) toast(L("打开目录失败：", "Cannot open folder: ") + (r.error || ""), true);
  } catch (err) {
    toast(L("打开目录失败：", "Cannot open folder: ") + err.message, true);
  }
}
function loadConfig() {
  return api("/api/config").then((cfg) => {
    state.config = cfg;
    applyPrefs();      // 先落外观/语言（含 data-i18n 静态文案），再画两个面板
    renderModels();
    renderSettings();
    // DPAPI 解密失败（换用户/换机器）：keysError 上报，UI 明确提示重填（§8 代价说明）
    if (cfg.keysError) {
      const hint = $("modelSavedHint");
      if (hint) hint.textContent = L(I18N.zh.keysErrShort, I18N.en.keysErrShort);
      toast(L(I18N.zh.keysErr, I18N.en.keysErr), true);
    }
  });
}

/* ---------- 「模型」面板：三列表格（名称 / 请求地址 / API Key / 操作）；人设由引擎按位置自动分配 ---------- */


// 依据请求地址 host 派生模型名（用户没手填时兜底，适配器必须 model 字段）
function deriveModelFromURL(baseUrl) {
  const m = /^https?:\/\/([^/]+)/i.exec((baseUrl || "").trim());
  const host = m ? m[1].toLowerCase().replace(/^www\./, "") : "";
  if (host.includes("deepseek")) return "deepseek-chat";
  if (host.includes("openrouter")) return "openai/gpt-4o-mini";
  if (host.includes("siliconflow")) return "Qwen/Qwen2.5-72B-Instruct";
  if (host.includes("moonshot") || host.includes("kimi")) return "moonshot-v1-8k";
  if (host.includes("groq")) return "llama-3.3-70b-versatile";
  return "deepseek-chat";
}

function renderModels() {
  const cfg = state.config;
  if (!cfg) return;
  const box = $("modelCards");
  box.innerHTML = "";
  const hasKeys = cfg.hasKeys || [];
  state.modelKeyInputs = [];

  // 表格：colgroup 固定列宽（命名 / 请求地址 / API Key / 模型名称 / 操作 / Max Tokens）
  // v0.11.3 用户实测：命名列原来只给 11% → 窄窗口被压成「模型…」，这里放宽到 15%；
  // v0.11.4：新增第 6 列 Max Tokens（思考型模型需调大预算，见默认 8192 说明）。
  // 面板本身窄于 620px 时整表改纵向堆叠（.stacked，见 updateModelTableMode），不再硬挤 6 列。
  const tbl = document.createElement("table");
  tbl.className = "model-table";
  const colgroup = document.createElement("colgroup");
  ["15%", "19%", "15%", "24%", "13%", "14%"].forEach((w) => {
    const col = document.createElement("col");
    col.style.width = w;
    colgroup.appendChild(col);
  });
  tbl.appendChild(colgroup);
  const thead = document.createElement("thead");
  const headRow = document.createElement("tr");
  ["命名", "请求地址", "API Key", "模型名称", "操作", "Max Tokens"].forEach((t) => {
    const th = document.createElement("th");
    th.textContent = t;
    headRow.appendChild(th);
  });
  thead.appendChild(headRow);
  const tbody = document.createElement("tbody");
  (cfg.models || []).forEach((m, idx) => {
    tbody.appendChild(buildModelRow(m, idx, hasKeys[idx] === true));
  });
  tbl.append(thead, tbody);

  const card = document.createElement("div");
  card.className = "model-card";
  card.appendChild(tbl);
  box.appendChild(card);

  $("btnAddModel").disabled = cfg_modelCount() >= MAX_MODELS;
  $("modelSavedHint").textContent = "";
  updateModelTableMode();   // 渲染完按模型面板实测宽度决定是否纵向堆叠
}

function buildModelRow(m, idx, hasKey) {
  const tr = document.createElement("tr");

  // 列 1：命名
  const nameInput = textInput(m.name || "", (v) => { m.name = v; });
  nameInput.placeholder = L("命名", "Name");
  const tdName = document.createElement("td");
  tdName.className = "c-name";
  tdName.appendChild(nameInput);
  tr.appendChild(tdName);

  // 列 2：请求地址
  const urlInput = textInput(m.baseUrl || "", (v) => {
    m.baseUrl = v;
    if (!m.model) m.model = deriveModelFromURL(v);
  });
  urlInput.placeholder = "https://api.example.com/v1";
  urlInput.className = "mono-url";
  const tdUrl = document.createElement("td");
  tdUrl.className = "c-url";
  tdUrl.appendChild(urlInput);
  tr.appendChild(tdUrl);

  // 列 3：API Key（打码 + 眼睛切换明文；change 即自动保存，保存后输入框保留掩码）
  const keyInput = document.createElement("input");
  keyInput.type = "password";
  keyInput.value = "";
  keyInput.placeholder = L("请输入 API Key", "Enter API key");
  keyInput.spellcheck = false;
  keyInput.className = "mono-url";
  state.modelKeyInputs[idx] = keyInput;
  keyInput.addEventListener("change", () => { saveModels(); });
  // v0.11.8：Key 已加密保存时给占位提示——一眼能看出「Key 没丢，是已保存状态」
  if (hasKey) keyInput.placeholder = L("已加密保存（留空 = 不修改）", "Encrypted & saved (blank = keep)");
  const revealBtn = document.createElement("button");
  revealBtn.className = "ghost sm key-reveal";
  revealBtn.type = "button";
  revealBtn.textContent = "👁";
  revealBtn.title = L("显示/隐藏", "Show/hide");
  let revealed = false;
  revealBtn.addEventListener("click", () => {
    revealed = !revealed;
    keyInput.type = revealed ? "text" : "password";
    revealBtn.textContent = revealed ? "🙈" : "👁";
  });
  const tdKey = document.createElement("td");
  tdKey.className = "c-key";
  const keyWrap = document.createElement("div");
  keyWrap.className = "key-wrap";
  keyWrap.append(keyInput, revealBtn);
  tdKey.appendChild(keyWrap);
  tr.appendChild(tdKey);

  // 列 4：模型名称 + 拉取按钮
  const modelInput = textInput(m.model || "", (v) => { m.model = v; });
  modelInput.placeholder = L("模型名称", "Model name");
  modelInput.className = "mono-url";
  const modelWrap = document.createElement("div");
  modelWrap.className = "model-wrap";
  modelWrap.appendChild(modelInput);
  const fetchBtn = document.createElement("button");
  fetchBtn.className = "ghost sm";
  fetchBtn.textContent = L("拉取", "Fetch");
  fetchBtn.title = L("从请求地址拉取可用模型列表", "Fetch available models from URL");
  fetchBtn.addEventListener("click", async () => {
    // 先把当前行填的 Key 存盘（拉取需要已保存的 Key 或请求体里的 Key）
    const keyVal = (keyInput.value || "").trim();
    let keySaved = false;
    if (keyVal) {
      try {
        const r = await api("/api/keys", {
          method: "POST",
          body: JSON.stringify({ keyRef: m.keyRef, key: keyVal }),
        });
        if (r && r.ok) {
          keySaved = true;
          if (Array.isArray(state.config.hasKeys)) state.config.hasKeys[idx] = true;
        }
      } catch (e) { /* 忽略：拉取时也会尝试用请求体里的 Key */ }
    }
    fetchBtn.disabled = true;
    fetchBtn.textContent = L("拉取中…", "Fetching…");
    try {
      const r = await api("/api/models/list", {
        method: "POST",
        body: JSON.stringify({
          id: m.id,
          baseUrl: urlInput.value,
          key: keyVal,
        }),
      });
      if (r.ok && r.models && r.models.length) {
        showModelDropdown(modelWrap, modelInput, r.models, m);
      } else {
        toast(L("拉取失败：", "Fetch failed: ") + (r.error || L("无模型", "no models")), true);
      }
    } catch (err) {
      toast(L("拉取失败：", "Fetch failed: ") + err.message, true);
    } finally {
      fetchBtn.disabled = false;
      fetchBtn.textContent = L("拉取", "Fetch");
    }
  });
  modelWrap.appendChild(fetchBtn);
  const tdModel = document.createElement("td");
  tdModel.className = "c-model";
  tdModel.appendChild(modelWrap);
  tr.appendChild(tdModel);

  // 列 5：测试 + 删除
  const tdAct = document.createElement("td");
  tdAct.className = "c-act";
  const testBtn = document.createElement("button");
  testBtn.className = "ghost sm";
  testBtn.textContent = L("测试", "Test");
  testBtn.addEventListener("click", async () => {
    // Key 随测试请求一起发送（同时存盘）：消除「刚输入 Key 立即点测试」的竞态——
    // 不再依赖 change 事件异步保存是否完成，服务端优先用请求体里的 Key
    const keyVal = (keyInput.value || "").trim();
    if (keyVal) {
      try {
        const r = await api("/api/keys", {
          method: "POST",
          body: JSON.stringify({ keyRef: m.keyRef, key: keyVal }),
        });
        if (r && r.ok && Array.isArray(state.config.hasKeys)) state.config.hasKeys[idx] = true;
      } catch (e) { /* 忽略：测试请求会带上 Key */ }
    }
    if (!keyVal && !(state.config.hasKeys || [])[idx]) {
      toast(L("先填写 Key 再测试", "Enter a key first"), true);
      return;
    }
    testBtn.disabled = true;
    testBtn.textContent = L("测试中…", "Testing…");
    try {
      const r = await api("/api/models/test", {
        method: "POST",
        // 随带当前行的地址/模型名/Key：消除「改了未保存就点测试」的竞态（服务端优先用请求体）
        body: JSON.stringify({ id: m.id, key: keyVal, baseUrl: urlInput.value, model: modelInput.value }),
      });
      if (r.ok) {
        toast(L(`连通正常：${r.reply}（${r.ms}ms，${r.usage.totalTokens} tokens）`,
                `OK: ${r.reply} (${r.ms}ms, ${r.usage.totalTokens} tokens)`));
      } else {
        const errText = String(r.error || "");
        const badKey = /401|unauthorized/i.test(errText);
        const prefix = badKey
          ? L("测试失败：API 拒绝 Key（401）——请检查该模型对应服务商的 Key 是否有效", "Test failed: API rejected the key (401) — check that this model's key is valid for its provider")
          : L("测试失败：", "Test failed: ");
        toast(prefix + errText, true);
      }
    } catch (err) {
      toast(L("测试失败：", "Test failed: ") + err.message, true);
    } finally {
      testBtn.disabled = false;
      testBtn.textContent = L("测试", "Test");
    }
  });
  const delBtn = document.createElement("button");
  delBtn.className = "ghost sm danger";
  delBtn.textContent = L("删除", "Delete");
  delBtn.disabled = cfg_modelCount() <= MIN_MODELS;
  delBtn.title = delBtn.disabled ? L("至少保留 3 个模型", "Keep at least 3 models") : "";
  delBtn.addEventListener("click", () => {
    if (cfg_modelCount() <= MIN_MODELS) return;
    state.config.models.splice(idx, 1);
    if (Array.isArray(state.config.hasKeys)) state.config.hasKeys.splice(idx, 1);
    renderModels();
  });
  const actWrap = document.createElement("div");
  actWrap.className = "act-wrap";
  actWrap.append(testBtn, delBtn);
  tdAct.appendChild(actWrap);
  tr.appendChild(tdAct);

  // 列 6：Max Tokens（数字输入；0/留空 = 用引擎默认 defaultSpeakMaxTokens=8192）
  // 思考型模型的思考内容计入 max_tokens 预算，预算太小会吃满思考、正文为空而失败（v0.11.4）。
  const mtInput = document.createElement("input");
  mtInput.type = "number";
  mtInput.min = "0";
  mtInput.step = "1";
  mtInput.value = String(m.maxTokens || 0);
  mtInput.placeholder = "0";
  mtInput.spellcheck = false;
  mtInput.className = "mono-url";
  mtInput.title = L("单次发言最大输出 token；0 或留空 = 用引擎默认 8192", "Max output tokens per response; 0 or empty = engine default 8192");
  mtInput.addEventListener("change", () => {
    const v = parseInt(mtInput.value || "0", 10);
    m.maxTokens = (isNaN(v) || v < 0) ? 0 : v;
    mtInput.value = String(m.maxTokens);
    saveModels();
  });
  const tdMt = document.createElement("td");
  tdMt.className = "c-mt";
  tdMt.appendChild(mtInput);
  tr.appendChild(tdMt);

  // 纵向堆叠模式（面板窄 < 620px）下每格显示字段名：CSS ::before 读 data-label
  const colLabels = [L("命名", "Name"), L("请求地址", "Endpoint"), L("API Key", "API Key"), L("模型名称", "Model"), L("操作", "Actions"), L("Max Tokens", "Max Tokens")];
  Array.from(tr.children).forEach((td, i) => { td.dataset.label = colLabels[i] || ""; });
  return tr;
}

// showModelDropdown 在 modelWrap 下方弹出可用模型列表，点击即填入 modelInput
function showModelDropdown(parent, modelInput, models, m) {
  const existing = parent.querySelector(".model-dropdown");
  if (existing) existing.remove();
  const dropdown = document.createElement("div");
  dropdown.className = "model-dropdown";
  const search = document.createElement("input");
  search.type = "text";
  search.className = "model-dropdown-search";
  search.placeholder = L("筛选模型…", "Filter models…");
  search.spellcheck = false;
  const list = document.createElement("div");
  list.className = "model-dropdown-list";
  const renderList = () => {
    list.innerHTML = "";
    const kw = search.value.trim().toLowerCase();
    const shown = kw ? models.filter((n) => n.toLowerCase().includes(kw)) : models;
    if (!shown.length) {
      const empty = document.createElement("div");
      empty.className = "model-dropdown-empty";
      empty.textContent = L("无匹配模型", "No matching models");
      list.appendChild(empty);
      return;
    }
    for (const name of shown) {
      const item = document.createElement("div");
      item.className = "model-dropdown-item";
      item.textContent = name;
      item.title = name;
      item.addEventListener("click", (e) => {
        e.stopPropagation();
        modelInput.value = name;
        m.model = name;
        dropdown.remove();
      });
      list.appendChild(item);
    }
  };
  renderList();
  search.addEventListener("input", renderList);
  dropdown.append(search, list);
  parent.appendChild(dropdown);
  // 点击外部关闭
  setTimeout(() => {
    const handler = (e) => {
      if (!dropdown.contains(e.target)) {
        dropdown.remove();
        document.removeEventListener("click", handler);
      }
    };
    document.addEventListener("click", handler);
  }, 50);
}

function cfg_modelCount() { return state.config.models.length; }

function field(label, input) {
  const f = document.createElement("label");
  f.className = "field";
  const lab = document.createElement("span");
  lab.className = "field-lab";
  lab.textContent = label;
  f.append(lab, input);
  return f;
}

function textInput(val, onInput) {
  const i = document.createElement("input");
  i.type = "text"; i.value = val || "";
  i.addEventListener("input", () => onInput(i.value));
  return i;
}

function numInput(val, onInput) {
  const i = document.createElement("input");
  i.type = "number"; i.value = val ?? 0; i.step = "0.1"; i.min = "0";
  i.addEventListener("input", () => onInput(parseFloat(i.value) || 0));
  return i;
}

function selectInput(val, options, onChange) {
  const s = document.createElement("select");
  for (const o of options) {
    const opt = document.createElement("option");
    opt.value = o; opt.textContent = o;
    if (o === val) opt.selected = true;
    s.appendChild(opt);
  }
  s.addEventListener("change", () => onChange(s.value));
  return s;
}

/* ---------- 「设置」面板：外观 / 语言 / 讨论参数 / 数据与关于 ---------- */

function renderSettings() {
  const cfg = state.config;
  if (!cfg) return;
  const s = cfg.settings || {};
  $("cfgTheme").value = s.theme === "light" ? "light" : "dark";
  $("cfgUILang").value = s.uiLang === "en" ? "en" : "zh";
  $("cfgZoom").value = s.zoom || "md";
  $("cfgSidebarCollapsed").checked = !!s.sidebarCollapsed;
  $("cfgAutoUpdate").checked = s.autoCheckUpdate !== false;
  $("cfgWebSearch").checked = !!s.webSearch;
  $("cfgTimeout").value = s.timeoutSec || 300;
  $("cfgMaxRounds").value = s.maxRounds || 5;
  $("cfgLanguage").value = s.language || "zh";
  $("dataDirPath").textContent = cfg.dataDir || "—";
  $("aboutVer").textContent = "AIteamwork v" + (window.AITEAMWORK_VERSION || "");
  $("cfgSavedHint").textContent = "";
}

// 「设置」面板 → state.config.settings（「保存设置」与开跑前都会先调一次）
function syncSettingsFromUI() {
  const cfg = state.config;
  cfg.settings = cfg.settings || {};
  const s = cfg.settings;
  s.theme = $("cfgTheme").value === "light" ? "light" : "dark";
  s.uiLang = $("cfgUILang").value === "en" ? "en" : "zh";
  s.zoom = $("cfgZoom").value || "md";
  s.sidebarCollapsed = $("cfgSidebarCollapsed").checked;
  s.autoCheckUpdate = $("cfgAutoUpdate").checked;
  s.webSearch = $("cfgWebSearch").checked;
  s.timeoutSec = parseInt($("cfgTimeout").value, 10) || 300;
  s.maxRounds = parseInt($("cfgMaxRounds").value, 10) || 5;
  s.language = $("cfgLanguage").value || "zh";
  return s;
}

async function persistConfig(hintEl, okMsg) {
  syncSettingsFromUI();
  try {
    const resp = await api("/api/config", { method: "POST", body: JSON.stringify(state.config) });
    if (hintEl) hintEl.textContent = L("已保存 ", "Saved ") + new Date().toLocaleTimeString();
    toast(okMsg);
    // 同 baseUrl 告警（§7.4 决策 8）：重复的非本地端点提示「可能不是独立评审」。
    // 去重：同一组重复地址只提示一次（切主题/缩放等无关保存不再反复弹），
    // 模型配置变了（重复集合变化）才重新提示。
    const dups = resp && resp.dupBaseURLs;
    if (Array.isArray(dups) && dups.length) {
      const key = dups.join("|");
      if (key !== state.dupWarnKey) {
        state.dupWarnKey = key;
        const tpl = UI_LANG === "en" ? I18N.en.dupBaseURL : I18N.zh.dupBaseURL;
        dups.forEach((u) => toast(tpl.replace("{url}", u), true));
      }
    } else {
      state.dupWarnKey = "";
    }
    return true;
  } catch (err) {
    toast(L("保存失败：", "Save failed: ") + err.message, true);
    return false;
  }
}

async function saveModels() {
  if (cfg_modelCount() < MIN_MODELS) {
    toast(L("至少要 3 个模型", "At least 3 models required"), true);
    return;
  }
  if (cfg_modelCount() > MAX_MODELS) {
    toast(L("最多 6 个模型", "At most 6 models"), true);
    return;
  }
  const ok = await persistConfig($("modelSavedHint"), L("模型已保存", "Models saved"));
  if (!ok) return;
  // 统一写入各行填入的 API Key（留空 = 不修改）
  const inputs = state.modelKeyInputs || [];
  let saved = 0;
  for (let i = 0; i < inputs.length; i++) {
    const v = (inputs[i] ? inputs[i].value : "").trim();
    if (!v) continue;
    const m = state.config.models[i];
    if (!m) continue;
    try {
      const r = await api("/api/keys", {
        method: "POST",
        body: JSON.stringify({ keyRef: m.keyRef, key: v }),
      });
      if (r && r.ok) {
        if (Array.isArray(state.config.hasKeys)) state.config.hasKeys[i] = true;
        saved++;
      } else {
        toast(L("Key 保存失败：", "Key save failed: ") + (r && r.error ? r.error : ""), true);
      }
    } catch (err) {
      toast(L("Key 保存失败：", "Key save failed: ") + err.message, true);
    }
  }
  if (saved) toast(L(`已保存 ${saved} 个 API Key`, `Saved ${saved} API key(s)`));
}

// flushKeyInputs：把各行当前填入的 Key 立即落盘（开跑门槛前调用）。
// 消除「刚输入 Key、change 还没触发就点开始」的竞态——服务端 hasKeys 以 keys.dat 为准，
// 不先冲刷的话刚输入的 Key 会因本地缓存未更新而被门槛误判为「没填 Key」。
async function flushKeyInputs() {
  const inputs = state.modelKeyInputs || [];
  const models = (state.config && state.config.models) || [];
  for (let i = 0; i < inputs.length; i++) {
    const v = (inputs[i] ? inputs[i].value : "").trim();
    if (!v) continue;
    const m = models[i];
    if (!m) continue;
    try {
      await api("/api/keys", { method: "POST", body: JSON.stringify({ keyRef: m.keyRef, key: v }) });
      if (Array.isArray(state.config.hasKeys)) state.config.hasKeys[i] = true;
    } catch (e) { /* 单行失败不阻断开跑（服务端门槛会兜底提示） */ }
  }
}

function saveConfig() {
  return persistConfig($("cfgSavedHint"), L("设置已保存", "Settings saved"));
}

function addModel() {
  if (!state.config) return;
  if (cfg_modelCount() >= MAX_MODELS) { toast(L("最多 6 个模型", "At most 6 models"), true); return; }
  const n = cfg_modelCount() + 1;
  const id = `model-${n}-${Date.now().toString(36)}`;
  state.config.models.push({
    id: id,
    name: L(`模型${n}`, `Model ${n}`),
    provider: "openai",
    baseUrl: "https://api.deepseek.com/v1",
    model: "deepseek-chat",
    keyRef: id,   // v0.11.8：keyRef 用唯一 id——删除再新增不再与既有模型的 keyRef 撞车
    persona: "member",
    temp: 0.7,
  });
  if (Array.isArray(state.config.hasKeys)) state.config.hasKeys.push(false);
  renderModels();
}

/* ---------- 开跑门槛：点「开始」时检查至少 3 个模型填了 Key 且都测试连通 ---------- */

// 门槛弹框：说明为什么还不能开始；「确定」跳到模型配置面板
function showKeyCheckModal(msg) {
  $("keyCheckBody").textContent = msg;
  $("keyCheckModal").hidden = false;
  const go = $("btnKeyCheckGo");
  if (go) go.focus();
}
function hideKeyCheckModal() {
  $("keyCheckModal").hidden = true;
}

// 单个模型连通性测试：返回 {m, ok, error}
async function testModelConn(m) {
  try {
    const r = await api("/api/models/test", { method: "POST", body: JSON.stringify({ id: m.id }) });
    if (r && r.ok) return { m, ok: true };
    return { m, ok: false, error: (r && r.error) || L("未知错误", "unknown error") };
  } catch (err) {
    return { m, ok: false, error: (err && err.message) || String(err) };
  }
}

// 返回 null = 可以开跑；否则返回给弹框用的多行说明
async function checkReadyToStart() {
  const cfg = state.config || {};
  const models = cfg.models || [];
  const hasKeys = cfg.hasKeys || [];
  const ready = models.filter((m, i) => hasKeys[i] === true);
  if (ready.length < MIN_MODELS) {
    // v0.11.9：不只说数量——列出缺 Key 的模型，用户知道该补哪一个
    const missing = models
      .filter((m, i) => hasKeys[i] !== true)
      .map((m) => (m.name || m.id) + (m.model ? `（${m.model}）` : ""));
    const lines = [
      L(
        `还不能开始：至少需要 ${MIN_MODELS} 个填了 API Key 的模型，当前只有 ${ready.length} 个。`,
        `Cannot start yet: API keys are required for at least ${MIN_MODELS} models (${ready.length} filled).`
      ),
    ];
    if (missing.length) {
      lines.push(L("缺少 Key 的模型：", "Models missing keys:"));
      missing.forEach((name) => lines.push(`· ${name}`));
    }
    lines.push(L("点「确定」到「模型」面板补填。", "Click OK to open the Models panel and fill in keys."));
    return lines.join("\n");
  }
  const results = await Promise.all(ready.map(testModelConn));
  const okCount = results.filter((r) => r.ok).length;
  if (okCount >= MIN_MODELS) return null;
  const lines = [
    L(
      `至少需要 ${MIN_MODELS} 个测试通过的模型（当前通过 ${okCount} 个），测试失败的：`,
      `At least ${MIN_MODELS} models must pass the connection test (${okCount} passed). Failed:`
    ),
  ];
  results
    .filter((r) => !r.ok)
    .forEach((r) => lines.push(`· ${r.m.name || r.m.id}：${r.error}`));
  return lines.join("\n");
}

/* ---------- 接力运行：SSE 三栏渲染 ---------- */

async function startDebate() {
  const question = $("question").value.trim();
  if (state.running || state.checking || state.starting) return;
  state.starting = true; // v0.11.9：连点防护——检查/启动异步期间忽略重复点击（双击竞态）
  try {
    await startDebateNow(question);
  } finally {
    state.starting = false;
  }
}

async function startDebateNow(question) {

  // 本地先保存配置，保证服务端用的是最新设置（设置面板当前值 → config.json）
  syncSettingsFromUI();
  try {
    await api("/api/config", { method: "POST", body: JSON.stringify(state.config) });
  } catch (err) {
    toast("配置保存失败：" + err.message, true);
    return;
  }

  // v0.11.8：刚输入、尚未触发 change 落盘的 Key 先冲刷（消除与下方权威 hasKeys 刷新的竞态）
  await flushKeyInputs();

  // v0.11.7：hasKeys 以服务端 keys.dat 为准刷新（本地缓存可能过期——如 Key 被外部清除），
  // 保证「可用模型不足 3 个不开跑」的判断基于真实数据。
  try {
    const fresh = await api("/api/config");
    if (fresh && Array.isArray(fresh.hasKeys)) state.config.hasKeys = fresh.hasKeys;
  } catch (err) { /* 拉取失败退回本地缓存判断 */ }

  // 开跑前门槛（取代旧的静态「先填 Key」提示）：至少 3 个模型填了 Key 且测试连通；
  // 不满足则弹框说明明细，「确定」跳模型配置面板
  const btn = $("btnSend");
  const oldLabel = btn.textContent;
  state.checking = true;
  btn.disabled = true;
  btn.textContent = L("检查中…", "Checking…");
  let gateMsg = null;
  try {
    gateMsg = await checkReadyToStart();
  } catch (err) {
    gateMsg = L("检查失败：", "Check failed: ") + ((err && err.message) || String(err));
  } finally {
    state.checking = false;
    btn.textContent = oldLabel;
    btn.disabled = $("question").value.trim().length === 0 || state.running;
  }
  if (gateMsg) {
    showKeyCheckModal(gateMsg);
    return;
  }

  $("btnSend").disabled = true;
  try {
    const r = await api("/api/debate/start", {
      method: "POST",
      body: JSON.stringify({ question, mode: state.mode }),
    });
    if (r.error) throw new Error(r.error); // 门槛不满足（<3 个 Key）时给出后端原话
    resetBoard();
    state.viewing = null;          // 新一轮讨论退出「只读回看」
    setSessionTitle(question);
    state.sessionId = r.sessionID;
    state.running = true;
    // 任务一开始即在左侧栏创建条目（v0.11.5）：进行中随时可点回任务视图
    state.sessions = [
      { id: r.sessionID, question, mode: state.mode, time: new Date().toISOString(), running: true },
      ...state.sessions.filter((s) => s.id !== r.sessionID),
    ];
    renderSessions();
    $("btnSend").hidden = true;
    $("stopRow").hidden = false;
    $("btnStopTop").hidden = false;
    openStream();
    toast(state.mode === "roundtable" ? "圆桌讨论已开始" : "接力已开始");
  } catch (err) {
    $("btnSend").disabled = false;
    const msg = (err && err.message) || String(err);
    // v0.11.7：后端门槛拒绝（<3 个填了 Key 的模型）与前端检查同款弹框——不可错过、绝不开跑
    if (/至少需要 3/.test(msg)) showKeyCheckModal(msg);
    // v0.11.9：后端报「已有一场讨论正在进行」→ 不弹死胡同错误：查服务端 running 会话并把 UI 挂上去
    // （停止按钮立即可用）——双击竞态/页面重开后的自愈出口
    else if (/已有一场讨论正在进行|同时只允许一场/.test(msg)) {
      await attachRunningSession(msg);
    } else toast("启动失败：" + msg, true);
  }
}

// v0.11.9：把 UI 挂到服务端正在跑的会话上（显示停止按钮并开流）。
// 出口：「已有一场讨论正在进行」的后端拒绝——双击竞态或页面重开时不再死胡同。
async function attachRunningSession(failedMsg) {
  let sessions;
  try {
    sessions = await api("/api/sessions");
  } catch (err) {
    toast("启动失败：" + failedMsg, true);
    return;
  }
  const live = (Array.isArray(sessions) ? sessions : []).find((s) => s && s.running);
  if (!live) {
    toast("启动失败：" + failedMsg, true);
    return;
  }
  const known = state.sessions.find((s) => s.id === live.id) || {};
  state.sessionId = live.id;
  state.running = true;
  state.viewing = null;
  state.lastSeq = 0;
  resetBoard();
  setSessionTitle(live.question || known.question || "");
  state.sessions = [
    { id: live.id, shortTitle: live.shortTitle || known.shortTitle || "", question: live.question || known.question || "", mode: live.mode || known.mode || state.mode, time: live.time || known.time || new Date().toISOString(), running: true },
    ...state.sessions.filter((s) => s.id !== live.id),
  ];
  renderSessions();
  showPanel(null); // 面板与任务视图互斥：挂到任务时先关模型/设置面板
  hideHistory();
  showHome(false);
  $("columns").hidden = false;
  $("btnSend").hidden = true;
  $("stopRow").hidden = false;
  $("btnStopTop").hidden = false;
  openStream();
  toast("已有一场讨论正在进行，已切换到该任务（顶部「停止」可随时停）");
}

async function stopDebate() {
  if (!state.sessionId) return;
  try {
    const r = await api("/api/debate/stop", {
      method: "POST",
      body: JSON.stringify({ sessionID: state.sessionId }),
    });
    // v0.11.7：服务端说会话已结束（终态事件曾丢失）→ 本地收尾，UI 不再卡假「进行中」
    if (r && r.error && /不存在|已结束/.test(r.error)) {
      toast("会话已结束");
      reconcileRunning();
      return;
    }
    toast("已请求停止");
  } catch (err) {
    toast("停止失败：" + err.message, true);
  }
}

function openStream() {
  closeStream();
  const es = new EventSource(`/api/stream?sid=${encodeURIComponent(state.sessionId)}&since=${state.lastSeq}`);
  state.es = es;
  // v0.11.10 静默断流看门狗：hub 对慢客户端丢帧但连接不报错 → onerror 不触发，
  // UI 卡「进行中」但卡片全空（用户实测）。无事件 20s 视为断流：按 lastSeq 重连补发。
  clearTimeout(state.watchdog);
  state.watchdog = setTimeout(() => {
    if (!state.running || !state.es) return;
    closeStream();
    if (state.lastSeq > 0) { // 有进度却长时间无事件 → 大概率丢帧，force 重连补发
      toast("连接停滞，正在补发内容…", true);
      reconnectStream();
    }
  }, 20000);
  es.onmessage = (ev) => {
    clearTimeout(state.watchdog); // 收到事件即重置看门狗（心跳注释行不算事件）
    let e;
    try { e = JSON.parse(ev.data); } catch { return; }
    if (e.seq <= state.lastSeq) return; // P2-2：seq 去重，重连后不重复渲染
    state.lastSeq = e.seq;
    state.reconnects = 0;
    handleEvent(e);
  };
  es.onerror = () => {
    // 自动重连与手动重连叠加易失控：关闭后按当前 lastSeq 手动重连；终态事件已由 finishRun 关闭流，不重连。
    // v0.11.7：重连前先向服务端核对会话是否还活着——已结束（终态事件丢失 / 会话不存在）就本地收尾，
    // 不再让 UI 永远卡在「进行中」且无从停止（用户实测：显示一直在进行、实际没进行）。
    closeStream();
    if (!state.running) return;
    reconcileRunning().then((ended) => {
      if (ended || !state.running) return;
      reconnectStream();
    });
  };
}

// 指数退避重连（800ms 起翻倍、上限 8s）最多 15 次；耗尽后显示可点击的重连提示，等用户手动恢复
function reconnectStream() {
  if (!state.running) return;
  if (state.reconnects >= 15) {
    toast("连接已断开：点击此处重连", true);
    clearTimeout(toast._t); // 保持提示可见，等待用户点击
    $("toast").onclick = () => {
      $("toast").onclick = null;
      state.reconnects = 0;
      openStream();
    };
    return;
  }
  state.reconnects += 1;
  const delay = Math.min(800 * Math.pow(2, state.reconnects - 1), 8000);
  setTimeout(openStream, delay);
}

// v0.11.7：与服务端核对当前会话是否仍在运行；已结束（或不存在）则按终态本地收尾。
// 返回 true = 已收尾。覆盖场景：断线丢终态事件、会话被服务端提前结束、UI 卡假「进行中」。
async function reconcileRunning() {
  if (!state.running || !state.sessionId) return false;
  try {
    const list = await api("/api/sessions");
    const s = (list || []).find((x) => x.id === state.sessionId);
    if (s && s.running) return false; // 仍在运行：交给重连机制继续
    finishRun(s && s.status ? s.status : "stopped");
    return true;
  } catch (err) {
    return false; // 服务端不可达：不改状态，避免误杀在途讨论
  }
}

function closeStream() {
  clearTimeout(state.watchdog); // 看门狗随流关闭（v0.11.10）
  if (state.es) { state.es.close(); state.es = null; }
}

function handleEvent(e) {
  const d = e.data || {};
  switch (e.type) {
    case "round_start":
      if (d.relay) {
        // 快速模式（v0.11.0）：没有轮次概念——模型依次发言，第一个模型总结后结束
        showRoundBanner(`依次发言 · ${(d.speakers || []).join(" → ")}`);
      } else if (d.blind) {
        showRoundBanner(`第 ${d.round} 轮 · 盲答（各模型互不可见）`);
      } else if (d.parallel) {
        showRoundBanner(`第 ${d.round} 轮 · 各模型并行发言`);
      } else {
        showRoundBanner(`第 ${d.round} 轮开始 · ${(d.speakers || []).join(" → ")}`);
      }
      $("exportRow").hidden = false; // 会话进行中也可导出当前进度
      break;
    case "verdict":
      showVerdict(d.speaker, d.verdict, d.notes);
      break;
    case "convergence":
      if (d.converged) {
        showRoundBanner(`共识达成：${d.label || "全员一致"}`);
        toast("共识达成：" + (d.label || "全员一致"));
      } else {
        const left = (d.open != null ? d.open : (d.issues || []).length) || 0;
        showRoundBanner(`未收敛：剩余 ${left} 条分歧，结论如实标注`);
        toast(`未收敛：剩余 ${left} 条分歧（已达最大轮数，结论禁止伪装收敛）`, true);
      }
      // §6 少数派强制披露 / §4.1 parked 披露：不能只显示 label
      showMinority(d.minority, d.parkedCount);
      showAbsent(d.absent);
      break;
    case "retry": {
      const c = state.columns[colKey(d.speaker)];
      if (c && c.stateEl) {
        c.stateEl.textContent = `重试 ${d.attempt}/${d.max}（${d.message || ""}）`;
      }
      break;
    }
    case "absent": {
      markAbsent(d.speaker, d.name, d.message);
      break;
    }
    case "absent_decision": {
      showRoundBanner(`${d.name || d.speaker} 连续 ${d.rounds} 轮缺席：是否移出本场讨论由你决定（引擎不自动剔除）`);
      toast(`${d.name || d.speaker} 连续 ${d.rounds} 轮缺席`, true);
      break;
    }
    case "speaker_start": {
      // 快速模式（v0.11.6）：主席收口段（round=2，模型 1 汇总前一轮内容）独立成卡，
      // 不再追加进模型 1 第 1 段的卡片——用户要看到 1→2→3→1 的完整流程
      const chair = state.mode === "relay" && d.round > 1;
      if (chair) state.relayChair = true;
      const col = ensureColumn(colKey(d.speaker), d.name + (chair ? " · 综合结论" : ""), chair ? 1 : d.round, d.rev);
      if (chair) col.root.classList.add("chair");
      setActive(d.speaker, true);
      break;
    }
    case "delta":
      appendBody(d.speaker, d.text);
      break;
    case "reasoning_delta":
      appendReason(d.speaker, d.reasoning);
      break;
    case "stall": {
      // 引擎停滞检测：上游长时间无新内容时显示「响应缓慢」，而不是像死机一样毫无反馈
      const c = state.columns[colKey(d.speaker)];
      if (c && c.stateEl) {
        c.stateEl.textContent = `响应缓慢：${d.idleSec}s 无新内容（超时 ${d.timeoutSec}s）`;
      }
      break;
    }
    case "speaker_end":
      setActive(d.speaker, false);
      markDone(d.speaker, d.usage, d.chars);
      break;
    case "round_end":
      if (!d.relay) showRoundBanner(`第 ${d.round} 轮结束`); // 快速模式不显示「轮结束」（v0.11.0）
      break;
    case "search": {
      // v0.11.13 联网搜索改为每个模型各自检索一遍：按 speaker 归属如实告知（失败只降级该模型本段）
      const who = d.name || d.speaker || "";
      if (d.ok) {
        toast(`${who} 已联网检索 ${d.count} 条结果`);
      } else {
        toast(`${who} 联网检索失败（${d.message || "未知原因"}），该模型基于记忆回答`, true);
      }
      break;
    }
    case "title": {
      // v0.11.13 短标题生成完成：侧栏条目立即换成短标题（不必刷新页面）
      const hit = state.sessions.find((x) => x.id === d.session);
      if (hit) {
        hit.shortTitle = d.shortTitle || "";
        renderSessions();
      }
      break;
    }
    case "final":
      showRoundBanner(`综合结论：${d.speaker}`);
      break;
    case "done":
    case "stopped":
    case "error": {
      const msg = e.type === "done" ? "讨论完成"
                : e.type === "stopped" ? "已停止" : `出错：${d.message || ""}`;
      showRoundBanner(msg);
      toast(msg, e.type === "error");
      finishRun(e.type);
      break;
    }
  }
}

function finishRun(status) {
  closeStream();
  showPanel(null); // 讨论结束回到讨论区前，先关已打开的面板
  state.running = false;
  state.lastSession = state.sessionId; // 保留：结束后仍可导出/回看
  state.sessionId = null;
  state.viewing = null;
  state.relayChair = false;
  $("btnSend").hidden = false;
  $("stopRow").hidden = true;
  $("btnStopTop").hidden = true;
  $("btnSend").disabled = false;
  showHome(false);  // 结束态：首页大框隐藏，底栏保留导出/回看入口
  Object.values(state.columns).forEach((c) => {
    if (status !== "error" && !c.done) {
      c.stateEl.textContent = "未发言";
    }
  });
  loadSessions(); // 结束后刷新侧栏「最近会话」
}

function resetBoard() {
  showPanel(null); // 与 finishRun 同口径：任何回到主区的路径都先关面板
  showHome(false);  // 回到讨论区：首页大框让位给底栏输入区
  $("columns").innerHTML = "";
  state.columns = {};
  state.relayChair = false; // 快速模式主席段标记复位（v0.11.6）
  state.usage = {};
  state.lastSeq = 0;
  $("roundBanner").hidden = true;
  const mb = $("minorityBox"); if (mb) { mb.hidden = true; mb.innerHTML = ""; }
  $("costBar").hidden = true;
  $("exportRow").hidden = true;
  hideHistory();               // 回看视图与实时讨论区互斥
  $("columns").hidden = false;  // 回看时隐藏的多栏恢复
  updateCost();
}

function showRoundBanner(text) {
  const b = $("roundBanner");
  b.textContent = text;
  b.hidden = false;
}

// 快速模式主席段（v0.11.6）：收口段与第 1 段同 speaker，但独立成卡 → 列 key 加后缀
function colKey(speaker) {
  return state.relayChair ? speaker + "#chair" : speaker;
}

function ensureColumn(speaker, name, round, rev) {
  if (state.columns[speaker]) return state.columns[speaker];
  const root = document.createElement("div");
  root.className = "column";

  const head = document.createElement("div");
  head.className = "col-head";
  const nameEl = document.createElement("span");
  nameEl.className = "col-name";
  nameEl.textContent = name || speaker;
  const stateEl = document.createElement("span");
  stateEl.className = "col-state";
  stateEl.textContent = "思考中…";
  head.append(nameEl, stateEl);
  root.appendChild(head);

  const verdictEl = document.createElement("span");
  verdictEl.className = "col-verdict";
  verdictEl.hidden = true;
  root.appendChild(verdictEl);

  const reasonEl = document.createElement("div");
  reasonEl.className = "col-reason";
  reasonEl.hidden = true;
  root.appendChild(reasonEl);

  const bodyEl = document.createElement("div");
  bodyEl.className = "col-body";
  root.appendChild(bodyEl);

  $("columns").appendChild(root);
  const col = { root, nameEl, stateEl, verdictEl, reasonEl, bodyEl, done: false,
                text: "", reason: "", renderedLen: 0 };
  state.columns[speaker] = col;
  if (rev > 0) stateEl.textContent = `第 ${round} 轮 · 修订版`;
  else if (round > 1) stateEl.textContent = `第 ${round} 轮`;
  return col;
}

// 表态徽章：AGREE 绿 / DISAGREE 黄 / 其余（无效、解析失败）红；notes 进 tooltip
function showVerdict(speaker, verdict, notes) {
  const c = state.columns[speaker];
  if (!c || !c.verdictEl) return;
  const v = String(verdict || "");
  c.verdictEl.textContent = v === "AGREE" ? "AGREE" : v === "DISAGREE" ? "DISAGREE" : v === "" ? "" : v;
  c.verdictEl.className = "col-verdict " +
    (v === "AGREE" ? "v-agree" : v === "DISAGREE" ? "v-disagree" : v === "已忽略" ? "v-note"
      : v === "缺席" ? "v-absent" : "v-invalid");
  c.verdictEl.hidden = v === "";
  const list = Array.isArray(notes) ? notes.filter(Boolean) : [];
  c.verdictEl.title = list.length ? list.join("\n") : "";
}

// 少数派 + parked 披露框（§6 多数共识必须逐个列出、§4.1 parked 必须披露条数）
function showMinority(list, parkedCount) {
  const box = $("minorityBox");
  if (!box) return;
  const items = Array.isArray(list) ? list.filter(Boolean) : [];
  box.innerHTML = "";
  if (!items.length && !parkedCount) { box.hidden = true; return; }
  if (items.length) {
    const h = document.createElement("div");
    h.className = "minority-title";
    h.textContent = "保留意见（少数派）";
    box.appendChild(h);
    items.forEach((m) => {
      const row = document.createElement("div");
      row.className = "minority-row " +
        (String(m.verdict || "") === "DISAGREE" ? "m-disagree" : "m-note");
      const who = document.createElement("b");
      who.textContent = m.name || m.speaker || "";
      row.appendChild(who);
      const tag = document.createElement("span");
      tag.className = "minority-verdict";
      tag.textContent = m.verdict || "";
      row.appendChild(tag);
      const why = document.createElement("span");
      why.className = "minority-reason";
      why.textContent = m.reason || "";
      row.appendChild(why);
      box.appendChild(row);
    });
  }
  if (parkedCount) {
    const p = document.createElement("div");
    p.className = "minority-parked";
    p.textContent = `另有 ${parkedCount} 条分歧未获提出方确认，已转为保留分歧（parked）`;
    box.appendChild(p);
  }
  box.hidden = false;
}

function setActive(speaker, active) {
  const c = state.columns[colKey(speaker)];
  if (!c) return;
  c.root.classList.toggle("active", active);
  if (!c.done) c.stateEl.textContent = active ? "思考中…" : "发言中…";
}
function appendBody(speaker, text) {
  const c = state.columns[colKey(speaker)];
  if (!c) return;
  c.text += text;
  // 增量渲染：流式期间直接追加文本节点，避免逐 delta 全量 innerHTML 重渲染抖动
  const tail = c.text.slice(c.renderedLen);
  if (tail) {
    c.bodyEl.appendChild(document.createTextNode(tail));
    c.renderedLen = c.text.length;
    followScroll(c.bodyEl); // 流式跟随：贴底才滚，用户上翻看历史时不打扰
  }
}

function followScroll(el) {
  const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  if (nearBottom) el.scrollTop = el.scrollHeight;
}

function appendReason(speaker, text) {
  const c = state.columns[colKey(speaker)];
  if (!c) return;
  if (c.reasonEl.hidden) c.reasonEl.hidden = false;
  if (text) {
    // 增量追加：长 reasoning 流式期间不全量重写，避免卡顿
    c.reasonEl.appendChild(document.createTextNode(text));
    followScroll(c.reasonEl);
  }
}

function markDone(speaker, usage, chars) {
  const c = state.columns[colKey(speaker)];
  if (!c) return;
  c.done = true;
  c.root.classList.remove("active");
  c.stateEl.textContent = chars ? `完成 · ${chars} 字` : "完成";
  // 发言结束：一次性完整 Markdown 渲染（流式期间保持纯文本追加）
  c.bodyEl.innerHTML = renderMarkdown(c.text);
  if (usage) {
    state.usage[speaker] = {
      prompt: usage.promptTokens || 0,
      completion: usage.completionTokens || 0,
      estimated: !!usage.estimated,
    };
    updateCost();
  }
}

/* ---------- 本场用量（token 统计；费用估算已按用户要求移除） ---------- */

function updateCost() {
  let prompt = 0, completion = 0, anyEst = false;
  for (const u of Object.values(state.usage)) {
    prompt += u.prompt;
    completion += u.completion;
    if (u.estimated) anyEst = true;
  }
  $("costBar").hidden = prompt + completion === 0;
  $("tokenText").textContent =
    `${prompt + completion} tokens（入 ${prompt} / 出 ${completion}${anyEst ? "，估算" : ""}）`;
}

/* ---------- 会话导出（§8 两种格式） ---------- */

async function exportSession(format) {
  const sid = state.lastSession || state.sessionId;
  if (!sid) { toast("还没有可导出的会话", true); return; }
  try {
    const r = await api("/api/export", {
      method: "POST",
      body: JSON.stringify({ sessionID: sid, format }),
    });
    await navigator.clipboard.writeText(r.text);
    toast(format === "paste"
      ? "可粘贴版已复制：问题 + 各模型最终立场（去过程噪音）"
      : "完整记录已复制（含修订轨迹）");
  } catch (err) {
    toast("导出失败：" + err.message, true);
  }
}

/* ---------- 左侧栏：新建对话 / 最近会话 / 回看（harness 结构） ---------- */

const MODE_LABEL = { relay: "接力", roundtable: "圆桌" };

// /api/sessions 摘要：id / question / mode / total / time(RFC3339)
async function loadSessions() {
  let list = [];
  try {
    list = await api("/api/sessions");
  } catch {
    list = []; // 首次启动还没有会话目录，不当成错误
  }
  state.sessions = Array.isArray(list) ? list : [];
  renderSessions();
}

// 会话时间：优先 meta.startedAt，回退目录名 20260101-101010-N
function sessionTime(s) {
  const t = Date.parse((s && s.time) || "");
  if (!Number.isNaN(t)) return t;
  const m = ((s && s.id) || "").match(/^(\d{8})-(\d{6})/);
  if (!m) return 0;
  const iso = `${m[1].slice(0, 4)}-${m[1].slice(4, 6)}-${m[1].slice(6, 8)}T` +
    `${m[2].slice(0, 2)}:${m[2].slice(2, 4)}:${m[2].slice(4, 6)}`;
  const p = Date.parse(iso);
  return Number.isNaN(p) ? 0 : p;
}

// 会话时钟：侧栏条目右侧的 HH:mm（v0.11.11：此前误写为未定义的 hhmm → ReferenceError，
// 侧栏一旦有历史会话，renderSessions 直接抛错；startDebate 的 catch 把它变成
// 「启动失败：hhmm is not defined」红 toast，且 openStream 未执行——服务端照常开跑，
// UI 却没进运行态（用户实测「随便问一个问题直接报错」，会话实际完整跑完）。
function sessionClock(s) {
  const t = sessionTime(s);
  if (!t) return "";
  const d = new Date(t);
  const p = (n) => String(n).padStart(2, "0");
  return p(d.getHours()) + ":" + p(d.getMinutes());
}

function dayBucket(t) {
  if (!t) return "更早";
  const d = new Date(t);
  const now = new Date();
  const a = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const b = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const days = Math.round((b - a) / 86400000);
  if (days <= 0) return "今天";
  if (days === 1) return "昨天";
  if (days <= 7) return "本周";
  return "更早";
}

let sessionMenuEl = null;

function closeSessionMenu() {
  if (sessionMenuEl && sessionMenuEl.parentNode) sessionMenuEl.parentNode.removeChild(sessionMenuEl);
  sessionMenuEl = null;
}

// 历史会话「⋯」菜单（v0.11.0）：重命名 / 置顶 / 删除。
// confirmDelete=true 时菜单变成删除确认（两步点击，不弹原生 confirm）。
function openSessionMenu(anchor, s, confirmDelete) {
  closeSessionMenu();
  const menu = document.createElement("div");
  menu.className = "session-menu";
  menu.dataset.sid = s.id;
  const addItem = (label, cls, fn) => {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "session-menu-item" + (cls ? " " + cls : "");
    b.textContent = label;
    b.addEventListener("click", (ev) => { ev.stopPropagation(); fn(); });
    menu.appendChild(b);
  };
  if (confirmDelete) {
    const title = document.createElement("div");
    title.className = "session-menu-title";
    title.textContent = "删除该会话？";
    menu.appendChild(title);
    addItem("确认删除（不可恢复）", "", () => { closeSessionMenu(); doDeleteSession(s); });
    addItem("取消", "", () => closeSessionMenu());
  } else {
    addItem("重命名", "", () => { closeSessionMenu(); startRenameSession(s); });
    addItem(s.pinned ? "取消置顶" : "置顶", "", () => { closeSessionMenu(); togglePinSession(s); });
    addItem("删除", "", () => openSessionMenu(anchor, s, true));
  }
  document.body.appendChild(menu);
  const r = anchor.getBoundingClientRect();
  const mw = menu.offsetWidth, mh = menu.offsetHeight;
  let left = r.left;
  if (left + mw > window.innerWidth - 8) left = Math.max(8, window.innerWidth - mw - 8);
  let top = r.bottom + 4;
  if (top + mh > window.innerHeight - 8) top = Math.max(8, r.top - mh - 4);
  menu.style.left = left + "px";
  menu.style.top = top + "px";
  sessionMenuEl = menu;
}

// 行内重命名：把会话按钮临时换成输入框，Enter/失焦保存，Esc 取消
function startRenameSession(s) {
  const row = Array.from(document.querySelectorAll(".session-row")).find((r) => r.dataset.sid === s.id);
  if (!row) return;
  const btn = row.querySelector(".session-item");
  const input = document.createElement("input");
  input.type = "text";
  input.className = "s-rename";
  input.value = s.question || "";
  input.maxLength = 200;
  row.insertBefore(input, btn);
  btn.hidden = true;
  input.focus();
  input.select();
  let done = false;
  const commit = async (save) => {
    if (done) return;
    done = true;
    const val = input.value.trim();
    if (save && val && val !== (s.question || "")) {
      try {
        const r = await api(`/api/session/${encodeURIComponent(s.id)}/rename`, {
          method: "POST",
          body: JSON.stringify({ question: val }),
        });
        if (r.error) throw new Error(r.error);
        s.question = val;
        toast("已重命名");
      } catch (err) {
        toast("重命名失败：" + err.message, true);
      }
    }
    renderSessions();
  };
  input.addEventListener("click", (e) => e.stopPropagation());
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); commit(true); }
    else if (e.key === "Escape") { e.preventDefault(); commit(false); }
  });
  input.addEventListener("blur", () => commit(true));
}

async function togglePinSession(s) {
  try {
    const r = await api(`/api/session/${encodeURIComponent(s.id)}/pin`, {
      method: "POST",
      body: JSON.stringify({ pinned: !s.pinned }),
    });
    if (r.error) throw new Error(r.error);
    s.pinned = !!r.pinned;
    toast(s.pinned ? "已置顶" : "已取消置顶");
    renderSessions();
  } catch (err) {
    toast("操作失败：" + err.message, true);
  }
}

async function doDeleteSession(s) {
  if (state.running && s.id === state.sessionId) {
    toast("讨论进行中，先点「停止」再删除会话", true);
    return;
  }
  try {
    const r = await api(`/api/session/${encodeURIComponent(s.id)}/delete`, { method: "POST" });
    if (r.error) throw new Error(r.error);
  } catch (err) {
    toast("删除失败：" + err.message, true);
    return;
  }
  toast("已删除会话");
  if (state.viewing === s.id) {
    state.viewing = null;
    hideHistory();
    $("columns").hidden = false;
    $("exportRow").hidden = true;
    setSessionTitle("");
  }
  if (state.lastSession === s.id) state.lastSession = null;
  await loadSessions();
}

function renderSessions() {
  const box = $("sessionList");
  if (!box) return;
  // 置顶优先，其余按时间倒序（服务端已排，前端再排一遍双保险）
  const items = state.sessions.slice().sort((x, y) => {
    if (!!x.pinned !== !!y.pinned) return x.pinned ? -1 : 1;
    return sessionTime(y) - sessionTime(x);
  });
  box.innerHTML = "";
  if (!items.length) {
    const empty = document.createElement("div");
    empty.className = "side-empty";
    empty.textContent = "暂无会话";
    box.appendChild(empty);
    return;
  }
  const activeSid = state.viewing || state.sessionId || state.lastSession;
  let lastGroup = null;
  items.forEach((s) => {
    if (s.pinned) {
      if (lastGroup !== "__pinned__") {
        const gh = document.createElement("div");
        gh.className = "session-group";
        gh.textContent = "置顶";
        box.appendChild(gh);
        lastGroup = "__pinned__";
      }
    } else {
      const g = dayBucket(sessionTime(s));
      if (g !== lastGroup) {
        const gh = document.createElement("div");
        gh.className = "session-group";
        gh.textContent = g;
        box.appendChild(gh);
        lastGroup = g;
      }
    }
    const row = document.createElement("div");
    row.className = "session-row" + (s.pinned ? " pinned" : "") + (s.running ? " running" : "");
    row.dataset.sid = s.id;

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "session-item" + (s.id === activeSid ? " active" : "");
    btn.dataset.sid = s.id;
    // v0.11.13 侧栏单行短标题（第一个模型概括，≤16 字）；hover 提示框显示短标题全文
    const label = s.shortTitle || s.question || "";
    btn.title = label || s.id || "";
    const q = document.createElement("span");
    q.className = "s-q";
    q.textContent = label || "（无问题文本）";
    const meta = document.createElement("span");
    meta.className = "s-meta";
    meta.textContent = s.running
      ? `${MODE_LABEL[s.mode] || s.mode || "—"} · 进行中`
      : `${MODE_LABEL[s.mode] || s.mode || "—"} · ${sessionClock(s)}`;
    btn.append(q, meta);

    const more = document.createElement("button");
    more.type = "button";
    more.className = "session-more";
    more.textContent = "⋯";
    more.title = "更多操作：重命名 / 置顶 / 删除";
    more.setAttribute("aria-label", "更多操作：重命名 / 置顶 / 删除");
    more.addEventListener("click", (e) => {
      e.stopPropagation();
      if (sessionMenuEl && sessionMenuEl.dataset.sid === s.id) { closeSessionMenu(); return; }
      openSessionMenu(more, s, false);
    });

    row.append(btn, more);
    box.appendChild(row);
  });
}

function setSessionTitle(text) {
  const el = $("sessionTitle");
  if (!el) return;
  el.textContent = text || "";
  el.hidden = !text;
}

function hideHistory() {
  const v = $("historyView");
  if (!v) return;
  v.hidden = true;
  v.innerHTML = "";
}

// 回看：board.md 去掉机器锚点与 aiteamwork-verdict 围栏后按 Markdown 渲染（只读，§8 口径）
function stripBoardNoise(md) {
  return md
    .replace(/```aiteamwork-verdict[\s\S]*?```/g, "")
    .replace(/<!--[\s\S]*?-->/g, "");
}

function showHistory(meta, board) {
  const v = $("historyView");
  if (!v) return;
  v.innerHTML = "";
  const head = document.createElement("div");
  head.className = "h-head";
  const q = document.createElement("div");
  q.className = "h-q";
  q.textContent = meta.question || "（无问题文本）";
  const m = document.createElement("div");
  m.className = "h-meta";
  const t = sessionTime(meta);
  m.textContent =
    `${MODE_LABEL[meta.mode] || meta.mode || "—"} · ` +
    `${t ? new Date(t).toLocaleString("zh-CN") : "—"} · ${meta.id || ""} · 只读回看`;
  head.append(q, m);
  const body = document.createElement("div");
  body.className = "h-body col-body";
  body.innerHTML = renderMarkdown(stripBoardNoise(board || ""));
  v.append(head, body);
  showHome(false);  // 只读回看：首页大框隐藏，底栏提供导出
  $("columns").hidden = true;
  $("roundBanner").hidden = true;
  const mb = $("minorityBox");
  if (mb) { mb.hidden = true; mb.innerHTML = ""; }
  $("exportRow").hidden = false; // 历史会话同样可导出（走 lastSession）
  v.hidden = false;
  setSessionTitle(meta.question || "");
  $("board").scrollTop = 0;
}

// 新建对话：清空讨论区回到空状态（讨论中不允许，避免丢掉在途流）
function newChat() {
  if (state.running) {
    toast("讨论进行中，先点「停止」再新建对话", true);
    return;
  }
  showPanel(null); // 先关已打开的模型/设置面板，避免与首页拼接（用户实测 bug）
  closeStream();
  state.sessionId = null;
  state.viewing = null;
  state.lastSeq = 0;
  resetBoard();
  showHome(true);
  $("exportRow").hidden = true;
  $("btnSend").hidden = false;
  $("stopRow").hidden = true;
  $("btnStopTop").hidden = true;
  const q = $("question");
  q.value = "";
  q.style.height = "auto";
  $("btnSend").disabled = true;
  setSessionTitle("");
  renderSessions();
  q.focus();
}

async function openSession(sid) {
  if (!sid) return;
  // 进行中任务：点侧栏条目回到任务视图（只关面板、恢复主区，不打断在途流）
  if (state.running && sid === state.sessionId) {
    const s = state.sessions.find((x) => x.id === sid);
    showPanel(null); // 面板与任务视图互斥：点回任务时先关模型/设置面板
    hideHistory();
    showHome(false);
    $("columns").hidden = false;
    setSessionTitle((s && s.question) || "");
    renderSessions();
    return;
  }
  if (state.running) {
    toast("讨论进行中，先点「停止」再回看历史会话", true);
    return;
  }
  showPanel(null); // 回看前先关面板：面板与回看区不能并存
  if (state.viewing === sid && !$("historyView").hidden) return; // 已在该会话上
  let r;
  try {
    r = await api(`/api/session/${encodeURIComponent(sid)}/board`);
  } catch (err) {
    toast("读取会话失败：" + err.message, true);
    return;
  }
  const meta = state.sessions.find((s) => s.id === sid) || { id: sid };
  state.lastSession = sid;
  state.viewing = sid;
  state.sessionId = null;
  state.lastSeq = 0;
  showHistory(meta, r.board || "");
  renderSessions();
}
/* ---------- 交互绑定 ---------- */

function bindUI() {
  $("btnNew").addEventListener("click", newChat);
  $("btnSidebar").addEventListener("click", () => {
    $("app").classList.toggle("side-collapsed");
  });
  // 侧栏宽度拖拽：mousedown 记录起点 → mousemove 实时改宽（zoom 补偿）→ mouseup 落盘
  $("sideResizer").addEventListener("mousedown", (e) => {
    sideDrag = { x: e.clientX, w: currentSidebarWidth() };
    $("sideResizer").classList.add("dragging");
    e.preventDefault();
  });
  document.addEventListener("mousemove", (e) => {
    if (!sideDrag) return;
    const z = parseFloat(getComputedStyle(document.body).zoom) || 1;
    setSidebarWidth(Math.round(sideDrag.w + (e.clientX - sideDrag.x) / z), false);
  });
  document.addEventListener("mouseup", () => {
    if (!sideDrag) return;
    sideDrag = null;
    $("sideResizer").classList.remove("dragging");
    setSidebarWidth(currentSidebarWidth(), true);
  });
  // 模型面板宽度拖拽（v0.11.3）：拖左缘分隔条，往左拖变宽、往右拖变窄（面板左缘贴主区左边）
  $("modelResizer").addEventListener("mousedown", (e) => {
    modelDrag = { x: e.clientX, w: currentModelWidth() };
    $("modelResizer").classList.add("dragging");
    e.preventDefault();
  });
  document.addEventListener("mousemove", (e) => {
    if (!modelDrag) return;
    const z = parseFloat(getComputedStyle(document.body).zoom) || 1;
    setModelWidth(Math.round(modelDrag.w - (e.clientX - modelDrag.x) / z), false);
  });
  document.addEventListener("mouseup", () => {
    if (!modelDrag) return;
    modelDrag = null;
    $("modelResizer").classList.remove("dragging");
    setModelWidth(currentModelWidth(), true);
  });
  // 窗口尺寸变化时重新判断模型表是否该纵向堆叠（自适应宽度会随窗口变）
  window.addEventListener("resize", updateModelTableMode);
  $("sessionList").addEventListener("click", (e) => {
    const item = e.target.closest(".session-item");
    if (item && item.dataset.sid) openSession(item.dataset.sid);
  });
  // 会话「⋯」菜单：点菜单外任意处 / 按 Esc 关闭
  document.addEventListener("click", (e) => {
    if (sessionMenuEl && !sessionMenuEl.contains(e.target)) closeSessionMenu();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") closeSessionMenu();
  });
  // 两个入口两个面板：「模型」只管模型基础信息，「设置」管外观/语言/讨论参数
  $("btnModels").addEventListener("click", () => { showPanel("modelPanel"); renderModels(); });
  $("btnModelClose").addEventListener("click", () => showPanel(null));
  $("btnSettings").addEventListener("click", () => { showPanel("settingsPanel"); renderSettings(); });
  $("btnSettingsClose").addEventListener("click", () => showPanel(null));
  $("btnSaveConfig").addEventListener("click", saveConfig);
  $("btnAddModel").addEventListener("click", addModel);
  $("btnOpenAppDir").addEventListener("click", () => openDir("app"));
  $("btnOpenSessionsDir").addEventListener("click", () => openDir("sessions"));
  // 侧栏底部快捷入口：版本号 #ver 由服务端注入；亮暗 / 中英按钮（设置面板同款）点击即时生效并立即落盘
  document.querySelectorAll("[data-theme-set]").forEach((b) => {
    b.addEventListener("click", () => quickTheme(b.dataset.themeSet));
  });
  document.querySelectorAll("[data-lang-set]").forEach((b) => {
    b.addEventListener("click", () => quickLang(b.dataset.langSet));
  });
  // 外观与语言即时生效（「保存设置」只决定是否写进 config.json）
  $("cfgTheme").addEventListener("change", () => applyTheme($("cfgTheme").value));
  $("cfgZoom").addEventListener("change", () => applyZoom($("cfgZoom").value));
  $("cfgSidebarCollapsed").addEventListener("change", () => {
    applySidebarCollapsed($("cfgSidebarCollapsed").checked);
  });
  $("cfgUILang").addEventListener("change", () => {
    const lang = $("cfgUILang").value;
    if (state.config && state.config.settings) state.config.settings.uiLang = lang;
    applyLang(lang);
    renderModels();   // 卡片里的标签是动态文案，需按新语言重建
    renderSettings();
  });
  $("btnExportPaste").addEventListener("click", () => exportSession("paste"));
  $("btnExportFull").addEventListener("click", () => exportSession("full"));

  // 模式选择在发布任务时（首页大信息框）完成：点卡片或勾选单选即切换
  document.querySelectorAll("#modeCards .mode-card").forEach((card) => {
    const onChange = () => selectMode(card.dataset.mode || "relay");
    card.addEventListener("click", onChange);
    const input = card.querySelector("input");
    if (input) input.addEventListener("change", onChange);
  });

  const q = $("question");
  q.addEventListener("input", () => {
    $("btnSend").disabled = q.value.trim().length === 0 || state.running;
    q.style.height = "auto";
    q.style.height = Math.min(q.scrollHeight, 160) + "px";
  });
  q.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      if (!$("btnSend").disabled) $("btnSend").click();
    }
  });
  $("btnSend").addEventListener("click", startDebate);
  // 门槛弹框：「确定」跳模型配置面板；点遮罩 / Esc 只关弹框
  $("btnKeyCheckGo").addEventListener("click", () => {
    hideKeyCheckModal();
    showPanel("modelPanel");
    renderModels();
  });
  $("keyCheckModal").addEventListener("click", (e) => {
    if (e.target === $("keyCheckModal")) hideKeyCheckModal();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !$("keyCheckModal").hidden) hideKeyCheckModal();
  });
  $("btnCheckUpdate").addEventListener("click", () => checkUpdate(false));
  $("btnUpdLater").addEventListener("click", doUpdateLater);
  $("btnUpdNow").addEventListener("click", doUpdateNow);
  $("btnStop").addEventListener("click", stopDebate);
  $("btnStopTop").addEventListener("click", stopDebate);
  $("btnQuit").addEventListener("click", async () => {
    try {
      await api("/api/quit", { method: "POST", body: JSON.stringify({}) });
    } catch { /* 服务可能已退出，忽略 */ }
    window.close();
  });
}

// ---- 自动更新（v0.8.0）：检查 → 弹框 →「立即升级」/「稍后（下次启动自动装）」----
function isAutoCheckOn() {
  const s = (state.config && state.config.settings) || {};
  return s.autoCheckUpdate !== false;
}

function t(key) {
  return I18N[UI_LANG][key] || I18N.zh[key] || "";
}

// checkUpdate：启动静默检查只更新状态文字，不打扰；手动检查发现新版弹升级框
async function checkUpdate(silent) {
  const status = $("updStatusText");
  const hint = $("updHint");
  if (!silent && status) status.textContent = t("updChecking");
  let res;
  try {
    res = await api("/api/update/check");
  } catch (err) {
    if (!silent) {
      if (status) status.textContent = t("updFail");
      if (hint) hint.textContent = err.message;
    }
    return;
  }
  if (!res || !res.ok) {
    if (!silent) {
      if (status) status.textContent = t("updFail");
      if (hint) hint.textContent = (res && res.error) || "—";
    }
    return;
  }
  const info = res.info || {};
  if (info.pending && !info.hasNew) {
    if (status) status.textContent = t("updPending").replace("{v}", info.pendingVersion || "");
  } else if (info.hasNew) {
    if (status) status.textContent = t("updHasNew").replace("{c}", info.current || "").replace("{l}", info.latest || "");
    if (!silent) showUpdateModal(info); // 手动检查：弹升级提示框（是=立即升级重启 / 否=下载后下次启动）
  } else {
    if (status) status.textContent = t("updLatest");
  }
}

function showUpdateModal(info) {
  $("updCurrent").textContent = "v" + (info.current || "");
  $("updLatest").textContent = "v" + (info.latest || "");
  $("updNotes").textContent = info.notes || "";
  const canAuto = !!info.canAuto;
  $("btnUpdNow").disabled = !canAuto;
  $("btnUpdLater").disabled = !canAuto;
  $("updStatus").textContent = canAuto ? "" : t("updManual");
  $("updateModal").hidden = false;
}

function hideUpdateModal() {
  $("updateModal").hidden = true;
}

// 「稍后」：只下载到本地，下次启动 main 里直接换成新版本
async function doUpdateLater() {
  $("btnUpdLater").disabled = true;
  $("btnUpdNow").disabled = true;
  updStatusSet(t("updDownloading"));
  try {
    const res = await api("/api/update/download", { method: "POST", body: JSON.stringify({}) });
    if (!res || !res.ok) throw new Error((res && res.error) || "下载失败");
    hideUpdateModal();
    updStatusSet(t("updPending").replace("{v}", res.version || ""));
    toast(L("已下载 v" + (res.version || "") + "，下次启动自动更新", "v" + (res.version || "") + " downloaded — updates on next launch"));
  } catch (err) {
    updStatusSet(err.message);
    $("btnUpdLater").disabled = false;
    $("btnUpdNow").disabled = false;
  }
}

// updStatusSet：状态文字同时写入设置页状态行与更新弹框（弹框不再自动弹出，但保留兼容）
function updStatusSet(text) {
  const a = $("updStatusText"); if (a) a.textContent = text;
  const b = $("updStatus"); if (b) b.textContent = text;
}

// 「立即升级」：后端下载好 → 起升级助手 → 本进程退出 → 新版本自动打开
async function doUpdateNow() {
  $("btnUpdLater").disabled = true;
  $("btnUpdNow").disabled = true;
  updStatusSet(t("updDownloading"));
  try {
    const res = await api("/api/update/apply", { method: "POST", body: JSON.stringify({}) });
    if (!res || !res.ok) throw new Error((res && res.error) || "升级失败");
    updStatusSet(t("updApplying"));
  } catch (err) {
    updStatusSet(err.message);
    $("btnUpdLater").disabled = false;
    $("btnUpdNow").disabled = false;
  }
}

document.addEventListener("DOMContentLoaded", () => {
  $("ver").textContent = "v" + (window.AITEAMWORK_VERSION || "0.1.0");
  showHome(true);  // 初始即首页大信息框（模式在发布任务时选定）
  bindUI();
  loadConfig()
    .then(() => {
      // 静默自动检查（设置里可关）；有新版才弹框，失败不打扰
      if (isAutoCheckOn()) setTimeout(() => checkUpdate(true), 1200);
    })
    .catch((err) => toast("配置加载失败：" + err.message, true));
  loadSessions(); // 侧栏「最近会话」
});

// 缺席（§3.4）：该列标灰显示「本轮缺席」+ 原因；绝不隐藏该列（隐藏等于悄悄改分母）。
function markAbsent(speaker, name, message) {
  ensureColumn(colKey(speaker), name, null, null);
  const c = state.columns[colKey(speaker)];
  if (!c) return;
  if (c.stateEl) c.stateEl.textContent = "本轮缺席";
  if (c.verdictEl) {
    c.verdictEl.textContent = "缺席";
    c.verdictEl.className = "col-verdict v-absent";
    c.verdictEl.hidden = false;
    c.verdictEl.title = message || "";
  }
  if (c.root) c.root.classList.add("is-absent");
}

// 缺席说明（与「保留意见」区分：缺席=没说话，DISAGREE=反对）。
function showAbsent(list) {
  const box = $("minorityBox");
  if (!box) return;
  const items = Array.isArray(list) ? list.filter(Boolean) : [];
  if (!items.length) return;
  const h = document.createElement("div");
  h.className = "minority-title";
  h.textContent = "缺席说明（未表态，已计入分母）";
  box.appendChild(h);
  items.forEach((m) => {
    const row = document.createElement("div");
    row.className = "minority-row m-absent";
    const who = document.createElement("b");
    who.textContent = m.name || m.speaker || "";
    const tag = document.createElement("span");
    tag.className = "minority-verdict";
    tag.textContent = "缺席";
    const why = document.createElement("span");
    why.className = "minority-reason";
    why.textContent = m.message || "";
    row.append(who, tag, why);
    box.appendChild(row);
  });
  box.hidden = false;
}
