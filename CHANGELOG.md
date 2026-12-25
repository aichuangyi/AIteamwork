# Changelog

## [0.11.14] - 联网检索换 360 后端（修「My search failed」）+ 讨论提示词重构（先独立思考再对照）
### 背景（用户实测）
- 用户实测：第一个模型显示「I need to be honest: I can't verify real-time information. My search failed…」，且觉得「模型说只能在前文基础上回复，越来越窄」。要求：第一个模型自由发挥；第二个模型**先自己想/搜出自己的方案，再结合第一个模型的结论**给出结论；第三个同理（先有自己的想法，再结合第二个模型的结论）；最后第一个模型把**自己最初的思考**结合**第三个模型的结论**总结。
### Root Cause（查最新会话 `20261226-072739-1` + 实测网络）
- **「My search failed」是软件问题，不是模型问题**：board.md 里第一个模型正文写着「（本段联网检索超时失败，以下全部基于模型记忆…）」——因为 v0.11.12/0.11.13 唯一检索后端 DuckDuckGo HTML 在用户网络不可达（curl 实测 15s 超时、0 字节），引擎注入了「检索失败」的降级提示，模型只是照着说。英文那段是模型自己的思考过程（reasoning 流，UI 显示在「思考过程」区），不是正文
- 实测同机：cn.bing.com 返回无关缓存、百度/搜狗给验证码页、**360 搜索（www.so.com）HTTP 200、~1s、结果相关**
### Added / Changed
- **`search.go` 多后端**：`webSearch` 按序尝试 `searchBackends`（`360搜索 soSearch` → `DuckDuckGo ddgSearch`），任一成功即返回，全部失败才报错（错误信息列出各后端原因）；新增 `fetchSearchHTML`（浏览器 UA、Accept-Language、2MB 封顶）、`parseSoResults`（`h3.res-title` 标题、`data-mdurl` 真实 URL、`res-list-summary` / `res-desc` 摘要、按 URL 去重、截断）、`htmlUnescape`（命名实体 + 数字实体）、`cleanHTMLText`；DDG 查询参数改用 `url.QueryEscape`
- **降级提示改写**（`searchForSpeaker`）：「引擎在你发言前尝试联网检索但失败了（…）。这是引擎侧的检索，不是你的失败；本段请基于你已有的知识回答，并明确说明无法核实时效性信息。」
- **`engine.go buildRelayPrompt` 提示词重构**：段 1 明确「第一个发言、自由发挥、独立作答」；段 2..N 改为两步式——**第一步：我自己的判断**（自己的回答/方案、可检验依据、最不确定的一点），**第二步：对照前文给出我的结论**，之后仍严格输出三小节（机器契约不变：我保留/我修正/我新增）；主席段改为「把**你自己最初的独立判断**与**最后一位模型的结论**合并（并参考其他段发言）」，「我改了什么看法」栏要求说明冲突时采信哪个及理由
- **`search_test.go`**：新增 360 fixture 解析（真实 URL、em 清洗、实体解码、去重、截断、空结果报错）、`webSearch` 回退与全失败错误信息单测
### 说明
- 三小节机读契约未变（主席逐条处置、format_note 逻辑照旧）；各段仍各自检索一次，360 可用后每段都能拿到真实检索结果
- 若某网络环境 360 也不可用，仍有 DDG 回退与「引擎侧失败」如实告知

## [0.11.13] - 侧栏短标题 + 删除按钮去红框 + 每个模型各自联网检索（用户实测反馈三件）
### 背景
- 用户实测反馈：① 侧栏会话条目把整段问题挤在一行、还出现横向滚动条——希望**只显示一行**、**用第一个模型的能力把内容概括到十几个字**、多余文字不显示、**鼠标停留用提示框显示精简后的内容**；② **删除按钮不用特别显示**，和其他文字一样的字体字号，不要红色框；③ 联网搜索「一次搜索效果不好」——一场共享一次检索，开头没搜到内容后面所有模型都在瞎猜，要求**每个模型都单独搜索一遍**。
### Added
- **短标题生成 `generateShortTitle`**（`engine.go`）：会话开跑时异步用**第一个模型**把问题概括成 ≤16 字短标题（`MaxTokens 256` 防思考型模型吃掉预算；40s 独立超时，不随会话停止而取消，也不阻塞 `round_start`）；`cleanShortTitle` 取首行、去引号/书名号/`标题：` 前缀与首尾标点后按字符截断；模型不可用或失败回退 `fallbackShortTitle`（问题压成一行截断）——侧栏总有可读标题。结果落 `meta.shortTitle` 并广播 `title` 事件（`{session, shortTitle}`）让侧栏实时更新
- **`/api/sessions` 返回 `shortTitle`**（`server.go`）：`item` 结构体加字段读 `meta["shortTitle"]`
- **侧栏渲染**（`ui/app.js`）：条目显示 `shortTitle || question`，`btn.title` hover 提示框显示短标题全文；`handleEvent` 新增 `case "title"` 实时刷新侧栏；`attachRunningSession` 带入 `shortTitle`
- **`searchForSpeaker`**（`search.go`）：联网搜索改为**每个模型发言前各自检索一遍**（含主席收口段），检索块**只注入该段提示词**，各自成功/失败互不影响；每段广播 `search {ok, speaker, name, count|message}`
### Changed
- **`runRelay`**（`engine.go`）：移除 v0.11.12 的「一场共享一次检索」块，改为段循环与主席段各自调用 `searchForSpeaker`
- **`ui/app.js` `case "search"`**：toast 按模型归属如实告知——「〈模型名〉已联网检索 N 条结果」/「〈模型名〉联网检索失败（原因），该模型基于记忆回答」
- **`ui/style.css`**：`.session-list` 加 `overflow-x: hidden`（侧栏无横向滚动条）；删掉 `.session-menu-item.danger` 规则
- **`ui/app.js openSessionMenu`**：删除 / 确认删除两项去掉 `"danger"` class——与其他菜单项同字体同字号
### Tests
- 新增 `title_test.go`：`cleanShortTitle` 清洗（引号/书名号/`标题：` 前缀/首行/超长截断）、`fallbackShortTitle` 折叠空白与截断、`searchForSpeaker` 未开启联网搜索时不检索不广播
### 说明
- 每个模型仍走同一免费检索后端（DuckDuckGo HTML，零配置），同一问题检索结果会相近；本次改动保证**每段独立检索、独立注入、独立降级**（不会因某一次检索失败让全场的模型都凭记忆瞎猜）。若要让各模型用各自供应商的联网能力，需要 per-model 搜索配置，另行评估
### 范围
- 联网搜索仍只作用于**快速模式（relay）**；圆桌模式（roundtable）的联网检索未包含在本次改动中

## [0.11.12] - 联网搜索：讨论不再只靠模型记忆（用户需求）
### 背景
- 用户实测痛点：三个模型回答强时效问题（「大连市内一年内新开业的大型温泉」）时集体说「知识截止 2025 年 5 月、无法联网核实」——纯靠模型记忆答不了时效性问题。需求：软件自带联网检索，基于检索结果讨论。
### 设计（用户确认口径）
- **免费网页抓取**（DuckDuckGo HTML 版结果页，零配置、无需 Key，绿色版不引外部依赖）；**每场讨论按问题检索一次**，结果块注入所有段落的发言提示词（含主席收口段）；**先只做快速模式**（relay）；检索失败不中断讨论——降级为「按记忆回答」并广播 `search` 事件让 UI 如实告知。
### Added
- **首页「联网搜索」开关**（模式卡下方，勾选后每场讨论开始前生效；设置面板回显、落盘 `settings.webSearch`）
- **`search.go`**：`webSearch` 抓取 DDG HTML 结果页（自报家门 UA、12s 超时、1MB 封顶）；`parseDDGResults` 解析标题/链接/摘要、解码 uddg 百分号编码跳转、清洗高亮标签、按 URL 去重、maxResults 截断（默认 5 上限 10）；解析不到结果返回错误（调用方降级）
- **`formatSearchBlock`**：检索块注入各段提示词——明确要求模型「优先依据检索结果回答并标注来源；检索与记忆冲突以检索为准；检索不足时如实说明，不得编造来源或事实」
- **`engine.go runRelay`**：round_start 前按问题检索一次；成功 → 注入 + 广播 `search {ok, count}`；失败 → 降级文本 + 广播 `search {ok:false, message}`——讨论照常进行
- **`ui/app.js`**：`handleEvent` 新增 `case "search"`——成功 toast「已联网检索 N 条结果，将注入各模型发言」，失败 toast 如实告知降级
- **`search_test.go`**：DDG HTML fixture 离线测试（uddg 解码 / 标签清洗 / 去重 / 截断 / 空结果报错 / 检索块格式）

## [0.11.11] - 「随便问一个问题直接报错」修复（用户实测）
### Root Cause
- **「三个模型均测试联通，但随便问一个问题直接报错」（截图 toast「启动失败：hhmm没定义」）排查**：会话 `20261224-062752-1`（接力模式）实际**完整跑完**——`meta.json` status=done、三模型全发言、主席段 ok=true、board.md 齐全，引擎无故障。真凶在 UI：`renderSessions`（侧栏会话列表）条目 meta 行误写**未定义变量 `hhmm`**（v0.11.0 会话列表功能引入）——只要侧栏存在任意一条历史（非进行中）会话，模板字面量求值即抛 `ReferenceError: hhmm is not defined`；该异常从 `startDebate` 第 1007 行的 `renderSessions()` 抛出、被 catch 捕获后变成红色「启动失败：hhmm is not defined」toast，且 `openStream()`（其后一行）从未执行——服务端照常开跑并跑完会话，UI 却没进入运行态（无停止按钮、无 SSE 流、卡片不出现）。「随便」二字也吻合：没有历史会话时 forEach 体不执行、不报错，有历史就必现。
### Fixed
- **新增 `sessionClock(s)` 替换未定义的 `hhmm`**：侧栏条目右侧时间改为「HH:mm」（由 `sessionTime` 解析 meta.startedAt / 会话 id，回退空串不渲染时间），历史会话正常渲染，`startDebate` 不再抛错，开跑后正常进入运行态（停止按钮、流、卡片齐全）
## [0.11.10] - 「显示进行中但主窗口空卡片」修复（用户实测）
### Root Cause
- **「显示进行中，然后也没动作没显示，之前的版本主窗口还有滚动内容，现在啥也没有」排查**：截图三张空卡片 + 侧栏绿标「进行中」。逐项排除：引擎正常（会话 board/meta 完整跑完、三模型全发言 + 主席段 done）；SSE 正常（curl 直连收到 reasoning_delta，字节干净）；线上 app.js = 提交版；Chrome 复现（stub SSE + 真实 UI）渲染管线完全正常——排除渲染代码本身。
- **真凶**：hub 的 `publish` 对慢客户端走 `default:` 分支**静默丢帧**（不报错、连接保持「活着」）→ `onerror` 永不触发 → UI 永远空着。触发条件：长回答的 markdown 渲染卡住主线程时，订阅缓冲被上游每秒数十个 delta 帧灌满，慢客户端开始持续丢帧。
### Fixed
- **引擎 delta 帧合并（治本）**：`speakCoreErr` 的 Delta 回调累积（accText/accReason）不变，仅 publish 按 ≥50ms 节流整批发出（`flushPub` 保证任何返回路径前尾批发完）——上游快时每秒数十帧降到每秒 ≤20 帧，慢客户端丢帧概率大幅下降
- **UI 静默断流看门狗（兜底自愈）**：`openStream` 后 20s 无任何事件到达即视为断流（hub 丢帧不报错、onerror 不触发的场景）：关闭流 → toast「连接停滞，正在补发内容…」→ 按 `lastSeq` 重连，服务端 `streamSSE` 的 `since` 积压补发把丢掉的帧补齐；`closeStream` 同步清看门狗防误触发
## [0.11.9] - 开跑报错可操作化 + 双击竞态自愈（用户实测）
### Root Cause
- **「问了一个问题直接报错，还没有暂停按钮」排查**：运行实例即 v0.11.8（`/api/update/check` current=latest=0.11.8，update check 也对得上），且当天会话完整跑通——截图 toast 文案「至少需要 3 个已配置 API Key 的模型」在全部 git 历史中从未存在（所有版本后端文案均为「填了 API Key」），判定为旧版残留截图。但用户两个痛点在当前代码里仍是真实缺陷：① 门槛报错只说「当前只有 X 个」，不说是哪个模型缺 Key，用户无从下手；② 双击/连点时两次 startDebate 并发，第二次撞后端「已有一场讨论正在进行」只弹一个死胡同 toast——UI 既不挂到正在跑的会话上（没有停止按钮），也不告诉用户去哪找那场讨论
### Fixed
- **门槛报错列出缺 Key 的模型**：`checkReadyToStart` 不足 3 个 Key 时，弹框逐行列出「缺少 Key 的模型：· 模型 3（longcat）」并指引「点确定到模型面板补填」——报错即可操作
- **连点防护（双击竞态）**：`startDebate` 入口置 `state.starting`，整个检查/启动异步期间忽略重复点击，第二次点击不再发出第二个 start 请求
- **「已有一场讨论正在进行」自愈挂载（`attachRunningSession`）**：后端拒绝时查 `/api/sessions` 找 running 会话，把 UI 挂上去（显示停止按钮、开 SSE 流、侧栏绿标），toast 明示「已切换到该任务（顶部停止可随时停）」——任何情况下都不会停在「报错且没有暂停按钮」的死胡同

## [0.11.8] - API Key 保存状态可见 + 拉取清单被裁剪修复（用户实测）
### Root Cause
- **「模型名保存了但 API Key 都没了」排查结论**：保存配置（POST /api/config）只写 config.json（模型名/地址/keyRef），Key 单独加密存 keys.dat——配置保存本身不会丢 Key。真实缺陷有三处：① 新增模型的 keyRef 按序号生成（`model-N`），删除一个模型再新增时 keyRef 与既有模型撞车，两行共用一个 keyRef，保存时互相覆盖，表现为「Key 没了」；② Key 输入框没有任何「已保存」状态展示，Key 明明在 keys.dat 里，用户看到的却是空输入框，误以为没保存成功；③ 刚输入、尚未触发 change 落盘的 Key 在点「开始」时与权威 hasKeys 刷新存在竞态，可能被门槛误判为「没填 Key」
- **「拉取模型清单被挡在后面看不到」根因**：`.model-table td` 的 `overflow:hidden`（为防表格撑宽而加）把模型列里绝对定位的 `.model-dropdown` 清单整个裁掉——v0.11.3 模型面板改宽（>620px 非堆叠模式）后暴露，窄面板堆叠模式因 td 放行 overflow:visible 才看得到
### Fixed
- **keyRef 唯一化**：新增模型 keyRef 改用唯一 id（`model-N-<ts>`），删除再新增不再与既有模型撞车覆盖 Key（旧条目 keyRef 保持不动，历史 Key 不受影响）
- **Key 已保存状态可见**：模型面板 Key 输入框在已加密保存时显示占位「已加密保存（留空 = 不修改）」——一眼看出 Key 没丢、是已保存状态
- **开跑前 Key 冲刷**：`startDebate` 保存配置后、调权威 hasKeys 之前先 `flushKeyInputs()` 把各行当前填入的 Key 立即落盘，消除「刚输入 Key 就点开始」的竞态
- **拉取清单不再被裁剪**：`.model-table td.c-model` 放行 `overflow:visible`（表格本身 table-layout:fixed、输入框自带省略号，放行模型列不会撑宽表格），宽面板下「拉取」后模型清单正常弹出

## [0.11.7] - 「没配模型也显示进行中、停止按钮找不到」修复（用户实测）
### Root Cause
- **假「进行中」卡死路径**：SSE 断线且终态事件丢失（或会话在服务端提前结束/不存在）时，旧逻辑只会盲目重连 15 次后停在「连接已断开」提示——`state.running` 永远为 true、侧栏一直绿标「进行中」、讨论区空白像「实际没进行」；此时点停止还会得到「会话不存在或已结束」错误且界面毫无反应。
- **门槛判断依赖本地缓存**：开跑前检查用前端内存里的 `hasKeys`，若与 keys.dat 实际状态不一致（如 Key 被外部清除）可能误判「已配置」。
### Fixed
- **UI 与服务端状态自愈对账（`reconcileRunning`）**：SSE 每次出错先查 `/api/sessions`——会话已结束或不存在就按终态本地收尾（关流、复位按钮、刷新侧栏），不再卡假「进行中」；服务端不可达时不误杀在途讨论，仍走指数退避重连
- **停止按钮兜底**：点「停止」若服务端答复「会话不存在或已结束」，直接本地收尾恢复界面（发送按钮回来、停止按钮收起），任何情况下都不会停在无法操作的中间态
### Added
- **`/api/sessions` 新增 `running` / `status` 字段**：`running` 来自内存会话表实时状态（`isSessionLive`），侧栏「进行中」徽标从此以服务端为准、可自愈；`status` 为 meta.json 终态（done/stopped/error）
- **开跑门槛双保险加固**：点「开始」保存配置后立即从服务端重取 `hasKeys`（keys.dat 权威值）再做数量与连通性检查；后端 `/api/debate/start` 的「至少需要 3 个填了 API Key 的模型」拒绝改为同款弹框展示——不足 3 个可用模型绝不开跑，提示不可错过
## [0.11.6] - 快速模式 1→2→3→1 流程可见化（用户实测）
### Fixed
- **主席收口段独立成卡，不再并进模型 1 的第 1 张卡片**：引擎第 4 段（模型 1 汇总前一轮各模型内容生成最终内容）一直存在，但 UI `ensureColumn` 按 speaker 复用卡片，主席段内容被追加进模型 1 第 1 段卡片，用户只看到 1→2→3 三张卡。v0.11.6 起：`speaker_start` 带 `round>1`（主席段 round=2）时用 `colKey`（speaker + "#chair"）独立建卡，卡名「模型 1 · 综合结论」、绿框高亮；delta / reasoning_delta / speaker_end / stall / retry / 缺席等事件全部按新 key 路由；`resetBoard` / `finishRun` 复位标记
- **侧栏会话创建时机确认（v0.11.5 已在位）**：点「开始」拿到 `sessionID` 后立即以「进行中」写入 `state.sessions` 并渲染左侧栏，无需等讨论结束、服务端列表刷新后才可见
### Added
- **`.column.chair` 绿框样式**：主席收口卡与进行中侧栏条目同色（--accent-2），一眼可辨最终汇总卡
## [0.11.5] - 进行中任务在左侧栏可见、随时点回（用户实测）

### Fixed
- **任务开始即在左侧栏创建任务条目**：`startDebate` 在拿到 `sessionID` 后立即把新会话以「进行中」状态写入 `state.sessions` 并 `renderSessions()`，左侧栏立刻出现任务名，不再需要等讨论结束、服务端列表刷新后才可见
- **进行中点击任务条目回到任务视图**：`openSession` 新增分支——若点击的是当前进行中的会话（`sid === state.sessionId`），只关闭已打开的模型/设置面板、恢复讨论区主区、刷新标题，**不动 `sessionId`、不打断在途流**；点击其他历史条目仍走只读回看，运行中直接回看仍会提示先停止
- **运行中会话禁止删除**：`doDeleteSession` 增加保护，讨论进行中删除当前会话会提示「先点『停止』再删除会话」，避免误删在途任务

### Added
- **「进行中」标识**：侧栏进行中条目加绿色高亮边 + 绿色「进行中」字样（替换时间），一眼可辨；会话结束后由服务端列表刷新为普通条目

## [0.11.4] - 思考型模型「第一个模型就出错」修复（用户实测）

### Root Cause
- **不是缓冲区撑爆**：SSE 读取有 4MB scanner 上限，思考内容再多也不会爆内存。真正原因：**思考（reasoning）内容计入 `max_tokens` 预算**，旧代码 `engine.go` 硬编码 `MaxTokens: 4096`，思考型模型（如 glm-5.3）把 4096 全部消耗在思考上，正文 `res.Text == ""` → 命中「上游返回空响应」判定 → `continue` 重试；3 次重试同样失败 → 模型标记缺席，后续发言无法推进。

### Fixed
- **默认 MaxTokens 4096 → 8192**：`engine.go` 新增 `defaultSpeakMaxTokens = 8192`，`speakCoreErr` 用 `speakMaxTokens(m)` 取值（模型配置了 MaxTokens 用模型值，0 用默认）
- **思考占满预算不再空转重试**：正文为空但已有思考内容时，给出可操作错误「思考内容占满 token 预算（max_tokens=N），未产出正文；请在模型设置中调大该模型的 Max Tokens」并 `break`（同预算重试必然再失败）；完全无内容（无正文也无思考）仍按「上游返回空响应（错误体或拒答）」`continue` 重试（`retry_absent_test.go` 断言不受影响）
- **补问表态预算同步**：`roundtable.go` `askVerdictOnce` 原硬编码 `MaxTokens: 1024` 对思考型模型同样会被思考吃满，改用同一预算辅助函数

### Added
- **模型设置表新增第 6 列「Max Tokens」**：数字输入，范围 256–65536（0/留空 = 用引擎默认 8192），`change` 即保存；`config.go` `ModelConf.MaxTokens`（json `maxTokens`）+ `validateConfig` 范围校验；`keys.go` `fillAPIKeys` 透传；colgroup 重排为 6 列（15%/19%/15%/24%/13%/14%），堆叠模式标签同步，`input[type="number"]` 套用输入框样式

## [0.11.3] - 模型面板布局修复 + 宽度可调（用户实测）

### Fixed
- **模型设置表首列「命名」不再固定 11%**：窄窗口下 11% 只有 ~48px，把「模型 1」压成「模型…」；放宽到 17%，其余列按 21%/16%/28%/18% 重排（仍 `table-layout: fixed`，表格恒等于容器宽）
- **不再出现横向滚动条**：`.drawer-body { overflow-x: hidden }` + `.model-table td { overflow: hidden }`（超宽内容直接裁剪）+ `.act-wrap { flex-wrap: wrap }`（操作按钮换行而不是顶宽）
- **长内容只显示核心文字**：表格内 URL / API Key / 模型名输入框单行裁剪并 `text-overflow: ellipsis`，不再整段铺开
- **窄面板不再硬挤 5 列**：模型面板宽度 < 620px 时表格自动改纵向堆叠（`.model-table.stacked`，每个模型一行变一张小表单，字段名在上、输入框在下，`data-label` 由 JS 写入），窗口尺度变化/打开面板时实时重判（`updateModelTableMode`）

### Added
- **模型面板宽度可调**：面板左缘新增拖拽分隔条 `#modelResizer`（5px，悬停/拖动高亮），往左拖变宽、往右拖变窄（含 zoom 缩放补偿），范围 360–1600px，松手落盘 `settings.modelWidth`；未设置（0）时保持自适应撑满主区（全屏就用满全屏）
- `config.go`：`Settings.ModelWidth` + `validateConfig` 范围校验（360–1600，0 = 自适应）；`config_test.go` 新增 `TestValidateConfigModelWidth`（7 子例）

## [0.11.2] - 侧栏加宽 + 宽度可调（用户实测）

### Changed
- **侧栏默认 160px → 240px**：实测 160px 太窄（全屏也窄），加宽到 240px
- **不再出现横向滚动条**：`#sidebar` 加 `overflow-x: hidden`，摘要保持单行截断（`.s-q` ellipsis），内容绝不撑宽侧栏

### Added
- **侧栏宽度可调**：侧栏右缘新增拖拽分隔条（5px，悬停/拖动高亮），拖动范围 160–480px（含 zoom 缩放补偿），松手即落盘 `settings.sidebarWidth`；折叠侧栏时隐藏；config 校验范围 160–480（0 = 默认 240）

## [0.11.1] - 发言超时放宽到 300 秒（用户实测）

### Changed
- **默认发言超时 120s → 300s**：部分模型思考时间长，120s 整次发言预算会把长思考直接截断成「发言超时」；默认值放宽到 300s（设置输入框范围 10–600 不变，300 仍在校验范围内），设置页显示兜底值同步改为 300

## [0.11.0] - 布局与快速模式流程（用户实测反馈四项）

### Changed
- **侧栏缩窄到 160px**：左侧会话列表只显示问题摘要（单行省略）+ 模式/时间，不再塞满讨论内容
- **讨论区改横向堆叠卡片**：`.columns` 从 grid 三列并排改为 flex 纵向堆叠（每模型一个全宽卡片依次向下，发言顺序一目了然）
- **快速模式一轮结束**：模型1 开题 → 模型2、3 增删改 → 模型1 主席总结，不再出现「第 2 轮」横幅（`runRelay` 不再发 round=2 的 `round_start`/`round_end`；round 事件带 `relay:true`，UI 横幅改为「依次发言 · 模型1 → 模型2 → 模型3」，也不显示「第 1 轮结束」）

### Added
- **历史会话「⋯」菜单**：每个会话行右侧新增 `⋯` 按钮，支持行内重命名（Enter 保存 / Esc 取消，写 `meta.json` 的 `question`）、置顶/取消置顶（`meta.json` 的 `pinned`，置顶会话单独分组排最上）、删除（两步确认，删整个会话文件夹）
- 新增端点：`POST /api/session/{id}/rename`、`POST /api/session/{id}/pin`、`POST /api/session/{id}/delete`（与 `GET /api/session/{id}/board` 合并到同一个 handler 按 method + action 分派）；`GET /api/sessions` 增加 `pinned` 字段并按「置顶优先 + 时间倒序」排序

### Fixed
- **侧栏收不回 160px（实测 DOM 发现）**：`#sidebar` 是 flex 子项，默认 `min-width:auto`，长问题摘要（`.s-q` nowrap）把 min-content 撑到 400px+，`flex: 0 0 160px` 直接被顶开（窄视口还溢出）。补 `min-width: 0` 后实测侧栏正好 160px、会话行不溢出


## [0.10.5] - 停止按钮修复（用户实测）

### Fixed
- **停止按钮不可见（用户实测）**：`stopRow` 父 div 始终 `hidden`，代码只切换内部 `btnStop` 的 hidden → 按钮存在但永远看不见。讨论中无法中断卡死的模型。修复：讨论开始时显示 `stopRow`（底栏）+ 顶栏新增 `btnStopTop` 停止按钮（更醒目），结束时统一隐藏

## [0.10.4] - pi 审核 P3 打磨项 + 面板/主区布局修复

### Fixed
- **「模型」页点「新建对话」/回看/讨论结束时界面拼接（用户实测）**：`newChat()`、`openSession()`、`finishRun()`、`resetBoard()` 未关闭已打开的模型/设置面板，导致面板与首页/回看区并排显示。四条路径统一先 `showPanel(null)`，右侧主区每次只显示一个完整功能页
- **adapter 固定 5 分钟超时**：`http.Client{Timeout: 5 * time.Minute}` 可能早于 `speakCtx` 截止触发，被当普通错误重试；改为不设固定超时（请求已绑 `speakCtx`，整体预算由 context 驱动）
- **截断无提示**：流读取中断（`scanner.Err`）时 `persistPartial` 落盘的部分内容黑板追加「…（已截断）＋⚠ 输出流被截断」标注，`error` 事件带 `truncated` 字段（`Result.Truncated`）
- **`allowLocalOnly` 的 `X-Local-Port` 校验形同虚设**（缺失即放行，内嵌 UI 也从未发送该头）：删除该头校验，本机来源仅由 Host 白名单 + Origin 同源校验负责（写端点仍走 `requireSameOrigin`）

### Changed
- **token 用量「估算」标注**：厂商未返回 usage 时按字符粗估的用量带 `estimated` 标记，界面费用条显示「入 X / 出 Y，估算」
- **`contextStrategy` 升级说明**：代码/新装默认 `digest`（v1.3.3 §3.2 定额四块喂料）；旧绿色版 `config.json` 若显式写着 `"contextStrategy":"full"` 会继续按旧全历史喂料运行，想用新默认请改成 `digest` 或删除该字段





## [0.10.3] - pi 重新审核修复批次（P0 更新可信度 / P1 安全加固 / P2 杂项）

### Fixed
- **P0 更新可信度**：Gitee Releases API 的 assets 不带 `size`/`sha256`（恒 0），更新器此前回退到任意 `.zip`（可能挑中源码包，静默装空包）且 sha 校验在 want 为空时静默跳过。改为：① `pickAsset` 严格匹配 `aiteamwork-v*.zip`；② release body 里发布时声明的 `sha256:` / `size:` 行作为信任锚（`parseReleaseMeta`），下载后 body 声明值与解出的 exe 不一致直接拒装（回归测试 `TestDownloadUpdateEnforcesBodySHA`）
- **P1 keys.dat 迁移不再吞错**：明文老 keys.dat 迁移重新加密失败时记 `keysLoadErr` 让 UI 提示，不再 `_ = saveKeys()` 静默继续（明文留在磁盘上）
- **P1 DPAPI 测试环境自适应**：无交互式桌面会话（CI/服务上下文）下 `CryptProtectData` 必失败，`dpapiUsable()` 探测一次后相关用例 `t.Skip` 跳过，不再变红
- **P1 同源闸门补齐**：`POST /api/models/list` 与 `POST /api/export` 此前只有 `allowLocalOnly`，跨源页面可借用户浏览器拉取清单/导出会话；改为 `requireSameOrigin`（回归测试 `TestModelsListAndExportRequireSameOrigin`）
- **P1 停滞 watcher 泄漏**：`defer stopStall()` 在重试循环内，前几次尝试的 watcher 留到函数返回、并在后续重试期间用各自的 `lastProgress` 误报「响应缓慢」；改为每次尝试的流结束后立刻 `stopStall()`
- **P2 `dwmap.dll` 拼写**：DWM 边框色修复此前加载的是不存在的 `dwmap.dll`（死代码，蓝边修复从未生效）；改为 `dwmapi.dll`
- **P2 端口 TOCTOU**：`freePort()` 探测端口后关闭监听、43 行后再重新 Listen，期间别的进程可能抢走端口；改为一次绑定直接持有 `net.Listener` 复用
- **P2 端口监听去重**：TOCTOU 修复时误留了两个 goroutine 对同一 `net.Listener` 调 `Serve`（并发 Accept 同一监听器）；删除重复的那一份，只保留一个 Serve
- **P2 静态资源禁缓存**：非 index 资源（JS/CSS）此前无 `Cache-Control`，浏览器启发式缓存可能让更新后仍是旧界面；统一 `no-store`
- **P2 README**：快速开始版本号 v0.10.1 → v0.10.3；config 示例删除不存在的 `enableRevision` 字段
## [0.10.2] - 三处实测修复（停滞反馈 / 思考解析 / 结论清晰）+ 更新源切到 Gitee

### Changed
- 更新源从 GitHub Releases 切到 **Gitee**（用户口径：不再往 GitHub 更新）；Gitee 公开仓库匿名 API 可用，无需内置令牌；「查看发行版」按钮地址按 tag 自动拼出（Gitee API 不返回 html_url）

### Added
- 停滞检测：发言中 45s 无任何新内容即广播 `stall` 事件，界面状态行显示「响应缓慢：Xs 无新内容（超时 Ys）」——上游流式停滞时不再像死机一样毫无反馈（实测 agnes-ai 停滞 ~2min，用户误关窗口）
- `persistPartial`：中断/停止/出错时已流出的正文不再静默丢弃，写入黑板并带「⚠ 发言中断」标注，导出与回看可见

### Fixed
- 思考内容解析兜底：delta 帧新增 `reasoning_text` / `thinking` 字段兼容（agnes-ai 等中转写法），经 `firstNonEmpty` 依次取 `reasoning_content` → `reasoning` → `reasoning_text` → `thinking`；此前部分服务商的思考内容整段丢失
- 结论轮固定由**第一个模型**汇总（不再按 synthesizer 人设顶替），并强制结构化输出：## 最终结论 / ## 达成一致的部分 / ## 仍有分歧的部分（如实）/ ## 给你的行动建议，禁止按轮次复述讨论过程——多轮结束后必有一个清晰可用的结论
- `openaiChunk` 结构体修复：`Delta` 字段名缺失导致编译失败（v0.10.2 发布前修复）

## [0.10.1] - 开跑门槛

### Changed
- 去掉两处静态引导提示（首页右上角「先在「模型」面板填好至少 3 个模型的 API Key」、输入框下方同款提示）；改为点「开始」时实时校验：先看填了 Key 的模型是否够 3 个，再并行调 `/api/models/test` 逐个测连通，至少 3 个测试通过才开跑
- 校验不通过时弹出提示框（说明缺 Key 数量，或列出测试失败的模型与后端原话），点「确定」直接跳到模型配置面板；点遮罩 / 按 Esc 只关弹框。检查期间「开始」按钮置灰显示「检查中…」

## [0.10.0] - 讨论模式双轨

### Added
- 定额四块喂料（与轮数无关）：问题全文 + 引擎机械生成的「上轮结论」一行（投票成员 X/Y、在场 N、主席不投票、未决 id 全部写全）+ 未决台账每条 1 行（旁证 ≤80 字，parked 条目点名**最反对者**表态）+ 各模型上轮一句话立场（≤100 字）；`ContextStrategy=full` 保留为旧「全历史」可选回退档
- `position` 字段（Round k≥1 围栏必带，1–2 句 ≤100 字）：缺失只记 note 不判失败、超长截断并标截断，行为喂料第 ④ 块唯一数据源，随每轮落进 `meta.positions`
- 主席轮换（写死 `chair = models[(round-1) mod N]`，Round 1 恒 model-1，缺席顺延下一位在场模型）：主席当轮不参与立场表态，只产出本轮结论 + 裁决（`chair_ruling` 采纳/未采纳 + `references` + `changes`），`meta.chairByRound` 逐轮可查
- `drift` 机械检测（纯集合运算）：上轮仍 open 的议题，本轮主席结论既未在 `references` 引用也没进 `changes` 变化清单 → 标 drift，事件 + meta 双披露
- 收敛口径重建：`len(present)<=2` 全员档（主席也投票、不轮换，`need=len(present)`）/ `len(present)>=3` 主席不投票档（`need=strictMajority(len(present)-1)`，N=4→2/3、N=5→3/4、N=6→3/5，**N≥5 非单调已知并写死**）；`Total` 恒 `len(present)`
- Label 拆两行：投票成员行（`非主席全票 2/2（在场 3，主席不投票）` / `多数共识 2/3（…）`）+ 主席裁决行（`chair: 采纳 / 未采纳`）；`collectMinority` 显式排除主席（旧实现每轮必产一条「主席解析失败」的假少数派）
- 测试：新增 `roundtable_m8_test.go`（定额喂料四块 + position 校验 + drift + 主席轮换/顺延 + 主席失效跨轮恢复集成用例）；`ledger_test.go` 按 §8 对照表迁移旧用例并补 N=5/N=6、N≤2、主席失效断言

### Fixed
- 主席失效（解析失败/校验失败/缺席）→ 该轮**不判收敛**并记 `chair_invalid`（主席是收敛的必要条件，没有裁决的「全体共识」就是橡皮图章），失效后继续下一轮而非整场失败
- 主席轮换带来的「提出者没机会关单」死锁：主席的裁决块同样走 owner 规则，可关闭自己提出的议题
- 安全（Origin 校验绕过）：`allowLocalOnly` 遇到无端口 Origin（如 `https://evil.example`）时 `SplitHostPort` 解析失败会跳过整个校验块并放行；改为解析失败按 host-only 解析，host 非 127.0.0.1/localhost 一律 403，端口比对只在端口存在时进行（回归测试 `TestAllowLocalOnlyOriginNoPort`）
- 安全（配置写空）：`POST /api/config` 此前不校验 schema，malformed 请求体（如 `{}`）会把 config.json 整个写空；新增 `validateConfig`（version ≥1、mode relay/roundtable、maxRounds 1–20、timeoutSec 10–600、contextStrategy digest/full、models 2–6 且 id 非空唯一、baseUrl/model 非空），失败返回 400 不落盘
- 模型配置：URL 派生模型名改为仅在该行模型名为空时建议，不再静默覆盖用户手改的值

### Changed
- 模型配置面板精修：删掉表格上方说明文字，面板只剩标题 → 表格 → 添加 → 保存的纯配置区（对齐 Freetoken Router 的形态）
- 面板整页替换：打开模型/设置面板时隐藏首页大框与讨论区，抽屉撑满主区；关闭时按会话状态恢复首页
- 同 baseUrl 告警去重：同一组重复地址只提示一次，切换主题等无关保存不再反复弹窗；模型地址变化后才会重新提示

## [0.9.0] - 快速模式四段式

### Added
- 快速模式改四段式 A→B→C→A：A 开题 → B/C 各自对方案做增删改（只动不改写）→ A（主席）逐条处置收口；API 调用 6→4，主席回归第一模型
- 三小节机读格式：每人「我保留/我修正/我新增」，行格式 `- [keep|modify|add|drop] 目标：理由`，理由分隔符可选；每模型 ≤5 条超出截断
- 主席处置三态（采纳/不采纳/defer）+ 编号集合校验；未处置披露进 meta 与导出
- 导出（复制）增加「谁改了什么」+「未处置」+「格式瑕疵」（模型 → note 列表）三段披露；格式不达标只记 format_note，正文不丢
- 发布踩坑留档：GitHub uploads 资产端点必须**裸文件体 + Content-Type**（PowerShell byte[] 体与 curl `-F` multipart 都会被原样存进资产）；CDN 会缓存已删资产的下载 URL，验证下载须带随机 query 破缓存
- 出门门禁：`build.bat` 增「全量测试连跑 5 次全绿」稳定性门（基于时间的断言在并发下偶发抖动，门禁说了算）

### Fixed
- 模型配置面板布局修复：表格行内改用真 `<td>`（此前误用 `<div>` 致列布局失效、四列挤成一列、右侧大片空白）；表格套卡片成整体，`table-layout: fixed` + colgroup 固定列宽（17%/41%/27%/15%），抽屉内不压缩、溢出交给滚动
- 「保存 Key」无响应修复：`GET /api/config` 处理器泄漏 `keysMu` 读锁（RLock 未配对 RUnlock），致随后 `POST /api/keys` 写锁永久阻塞；Key 保存改为底部「保存」按钮统一收集各行输入后批量写入（留空不修改）
- 回归测试：GET /api/config 之后再 POST /api/keys 必须都在 3s 内完成

## [0.8.0] - 自动更新

### Added
- 自动检查更新：启动后台静默查 GitHub Releases（15s 超时，草稿/预发布跳过），有新版弹提示框
- 「确定」= 立即升级：下载 → 校验 → 分离助手进程等主进程退出 → 原地替换 exe → 重启
- 「取消」= 稍后安装：只下载到 `<exe 目录>\update\`，下次启动最前自动安装到最新版
- 完整性校验：包内 `aiteamwork.exe.sha256` 与解压实算 SHA256 比对，不一致拒绝且不留残件
- 替换回滚：旧 exe 改名 `.old`，写新失败回滚；`.old` 下次启动清理
- 设置 → 更新：自动检查开关（`autoCheckUpdate`，老配置视为开启）+ 手动「检查更新」
- `GET /api/update/check`、`POST /api/update/download`、`POST /api/update/apply` 三端点（仅本机）
- 检查接口可注入：`AITEAMWORK_UPDATE_API` 覆盖地址，测试走 httptest

### Changed
- 版本号升至 0.8.0
- 界面紧凑化：默认窗口 1440×900 → 1120×740（取屏幕 88%）；首页大信息框收窄（max-width 780→720px、内距与间距收紧）；「快速 / 讨论」模式选择由大卡片改为横向紧凑单选 chip，名称后加 `?`，悬停显示模式说明
## [0.7.0] - M5 绿色版打包

### Added
- README.md 用户文档
- CHANGELOG.md 版本历史
- pack.bat 绿色版打包脚本（zip + SHA256）
- 版本号升至 0.7.0

## [0.6.0] - M4 剩余主体（DPAPI + 同 baseUrl 检测）

### Added
- DPAPI 加密落盘 keys.dat（crypt32.dll CryptProtectData，绑定当前 Windows 用户）
- 明文 keys.dat 自动迁移为 DPAPI 密文
- `loadKeys` 启动接线（修复 M1 起从未被调用的潜在 bug）
- `GET /api/config` 上报 `keysError`（换用户/换机器/JSON 损坏提示重填）
- 同 baseUrl 检测（`detectDuplicateBaseURLs`，本地网关豁免，保存时 toast 告警）
- `isLocalBaseURL` 改为解析 host 精确比对（修 `localhost.evil.com` 误判）

### Fixed
- `keysLoadErr` 保存成功后不复位 → POST `/api/keys` 成功后 `keysLoadErr = nil`
- 密文可解但 JSON 损坏时静默 → `json.Unmarshal` 失败设 `keysLoadErr`
- `isLocalBaseURL` 前缀匹配误判 → 解析 host 精确比对

### Changed
- Go 侧费用字段全清（`PriceIn/PriceOut/HideCost`）
- 去掉 Claude/Gemini 专用适配（模型由用户自行配置任意 OpenAI 兼容端点）
- 去掉费用估算功能（UI 仅保留 token 统计）

## [0.5.0] - M4 切片 2（重试与缺席）

### Added
- 重试机制：最多 3 次尝试、共享超时预算、只重试零 delta 失败
- 缺席处理：缺席计分母、视同 DISAGREE、进少数派；连续 2 轮缺席交用户决定
- 缺席披露：`renderAbsent` 独立成段「缺席说明」，未收敛时导出附缺席说明
- UI：retry/absent/absent_decision 三事件，列标灰「本轮缺席」+原因

### Fixed
- P1 测试不稳定（闸位释放时机）→ `Session.done chan`，测试等 chan
- `build.bat` 版本自检 + vcs 溯源断言上线

## [0.4.0] - M3 圆桌模式

### Added
- 圆桌模式：Round 0 盲答 → 辩论轮内并行 → 表态校验 → 台账 → 收敛判定 → 结论轮
- 表态围栏唯一标识 `aiteamwork-verdict`
- Round 0 禁 verdict（盲答轮互不可见，杜绝第 0 轮假收敛）
- 关闭权 + parked 反滥用（open 只能由 raisedBy 关闭，连续 2 轮不提才 parked）
- 严格多数改 ⌊N/2⌋+1（N=2→2、3→2、4→3、5→3、6→4）
- 收敛分母 N=len(present)，解析/校验失败计分母不计 AGREE

## [0.3.0] - M2 流式打磨

### Added
- SSE 流式：≤300ms 进流式、首个 delta 立即渲染
- 停止按钮：context cancel，停止后无新请求
- 会话保存：board.md + meta.json + question.md
- 导出：paste（问题+最终立场+结论）/ full（board.md 全文）
- 会话回看：GET /api/session/{id}/board

### Fixed
- P0 `ui/app.js` 多一个 `}`（整页 JS 不执行）
- P1 setActive 引用已删变量

## [0.2.0] - M1 接力模式

### Added
- 接力模式：模型 A → B → C 串行发言，C 汇总
- 配置面板：名称、Provider、BaseURL、模型名、API Key
- 连通性测试：POST /api/models/test
- keys.dat 明文存储（M4 起改 DPAPI）
- 黑板机制：board.md append-only，引擎唯一写者

## [0.1.0] - M0 地基验证

### Added
- Go + go-webview2 + 内嵌 HTML/JS 骨架
- 本地 HTTP 服务 + SSE
- 单 exe（`-H windowsgui`）
- 安全闸：allowLocalOnly（Host/Origin 校验）
