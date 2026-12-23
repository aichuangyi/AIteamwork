package main

// Version 版本号单一来源（M5 打包脚本从这里取），M0 占位 0.1.0，M1 接力模式完成升 0.2.0，
// M2 流式打磨 + 可停止 + 会话保存 + 导出完成升 0.3.0，M3 圆桌模式完成升 0.4.0，
// M5 绿色版打包（pack.bat 出 zip + README/CHANGELOG）完成升 0.7.0，v0.8.0 加自动更新（检查 → 下载 → 替换 → 重启），
// v0.9.0 M7 快速模式改四段式 A→B→C→A（调用 6→4，主席回归第一模型）+ 三小节机读格式 + 主席逐条处置，
// v0.10.0 M8 讨论模式双轨（定额四块喂料 + position 字段 + 主席轮换 models[(round-1) mod N] +
// 主席不投票档阈值 strictMajority(len(present)-1) + Label 拆两行 + drift 机械检测），
// v0.10.1 去掉两处静态「先填 Key」提示，改为点「开始」时实时校验 Key 数量 + 并行连通性测试，不足弹框并跳模型面板。
// v0.10.2 三个实测 bug 修复：① 流式停滞 45s 无新内容广播 stall 事件（界面不再像死机）+ 中断续流内容写黑板；
// ② 思考内容解析兜底 reasoning_text/thinking 字段（agnes-ai 等中转写法）；③ 结论轮固定由第一个模型汇总，
// 并强制结构化输出（最终结论/一致/分歧/行动建议），禁止按轮次复述。
// v0.10.3 pi 重新审核修复批次：P0 更新可信度（assets 无 size/sha256 → release body 声明值当信任锚 + body sha 不匹配拒装）；P1 keys 迁移吞错 / DPAPI 测试无桌面会话跳过 / models-list 与 export 补同源闸门 / stall watcher 重试循环内 defer 泄漏；P2 dwmapi.dll 拼写 / 端口 TOCTOU / 静态资源禁缓存 / README 修正。
// v0.10.4 pi 审核 P3 打磨项 + 面板/主区布局修复：新建对话/回看/结束先关面板（不再与主区拼接）；adapter 去固定 5min 超时（context 驱动）；
// 截断落盘标「已截断」+ error 事件 truncated 字段；删除形同虚设的 X-Local-Port 校验；token 估算 UI 标「估算」；CHANGELOG 说明 contextStrategy 升级影响。
// v0.10.5 停止按钮修复（用户实测）：stopRow 父 div 始终 hidden、只切内部 btnStop → 按钮不可见；顶栏加停止按钮。
// v0.11.0 用户实测布局与流程反馈：侧栏缩窄至 160px + 会话列表改摘要；历史会话「⋯」菜单（重命名/置顶/删除）；
// 快速模式去掉「第 2 轮」横幅（模型1→模型2→模型3→模型1总结，一轮结束）；讨论区改横向堆叠卡片（每模型一个全宽卡片依次向下）。
// v0.11.2 用户实测：侧栏 160px 太窄（全屏也窄）→ 默认 240px + overflow-x:hidden 无横向滚动条；
// 右缘加拖拽分隔条，宽度 160–480px 可调并落盘 settings.sidebarWidth。
// v0.11.3 用户实测：模型面板首列「命名」固定 11% 太窄（窄窗口压成「模型…」+ 横向滚动条）→
// 首列放宽到 17%、整表窄面板纵向堆叠（<620px）、单元格裁剪不再溢出；drawer-body overflow-x:hidden；
// 面板宽度可调（左缘拖拽条，360–1600px 落盘 settings.modelWidth，0 = 自适应撑满主区）。
// v0.11.4 用户实测修复：「第一个模型就出错，后面没法运行」根因不是撑爆缓冲区，而是思考型模型
// （如 glm-5.3）的思考内容计入 max_tokens 预算，旧硬编码 4096 被思考吃满 → 正文为空误判「空响应」
// 重试全败 → 模型缺席。修复：默认 MaxTokens 4096→8192（defaultSpeakMaxTokens）、模型设置新增
// 第 6 列「Max Tokens」可按模型配置（0 = 用默认）、思考占满预算时给出可操作错误并停止重试（不再同预算空转）。
// v0.11.5 用户实测修复：「创建任务并执行，过程中点了模型，再也回不到进行中的任务」——任务开始即在左侧栏
// 创建任务条目（绿标「进行中」），进行中点击该条目回到任务视图（关面板、不打断在途流）；运行中会话禁止删除。
// v0.11.6 用户实测反馈：快速模式第 4 段（模型 1 主席收口）引擎一直有，但 UI 按 speaker 复用卡片，主席段
// 内容被并进模型 1 第 1 张卡，用户只看到 1→2→3——现在主席段独立成卡（「模型 1 · 综合结论」绿框），完整呈现 1→2→3→1。
// v0.11.7 用户实测修复：「没配模型点开始→显示一直在进行但实际没进行、停止按钮找不到」。根因是 SSE 断线丢终态事件后
// UI 永远卡 state.running=true（盲目重连 15 次后停摆），且门槛判断依赖本地 hasKeys 缓存。修复：① reconcileRunning——SSE
// 出错/点停止遇「会话不存在或已结束」时向 /api/sessions 对账，已结束就本地收尾自愈；② /api/sessions 新增 running/status
// 字段（isSessionLive 内存表实时状态）；③ 开跑前从服务端重取 hasKeys 权威值，后端 <3 Key 拒绝改走弹框——不足 3 个可用模型绝不开跑。
// v0.11.8 用户实测修复：「模型名保存了但录入的 API Key 都没了」「拉取模型清单被挡在后面看不到」。
// 根因排查：保存配置只写 config.json（keyRef），Key 单独存 keys.dat——配置保存不会丢 Key；
// 真实缺陷是 ① 新增模型 keyRef 按序号生成（model-N），删除再新增会与既有模型撞车互相覆盖；
// ② Key 输入框无任何「已保存」状态展示，用户误以为 Key 丢了；③ 刚输入未触发 change 的 Key 在
// 点开始时与权威 hasKeys 刷新存在竞态。修复：keyRef 改用唯一 id；已保存 Key 显示占位提示；
// 开跑前 flushKeyInputs 先落盘再对账。另修宽面板下拉清单被 td overflow:hidden 裁剪看不到的问题。
// v0.11.9 用户实测反馈：「问了一个问题直接报错，还没有暂停按钮」。排查：运行实例即 v0.11.8（update check
// current=latest），截图 toast 文案「已配置 API Key」在全部 git 历史中从未存在——判定为旧版残留截图；
// 但两个痛点在当前代码仍有真实缺陷：① 门槛报错只说数量、不知道哪个模型缺 Key；② 双击竞态下第二次
// start 撞「已有一场讨论正在进行」只弹死胡同 toast（UI 不挂到 running 会话，没有停止按钮）。
// 修复：门槛弹框列出缺 Key 的模型清单；startDebate 加 starting 连点防护；「已有一场讨论正在进行」
// 拒绝时 attachRunningSession 查 /api/sessions 把 UI 挂到 running 会话（停止按钮立即可用）。
// v0.11.10 用户实测反馈：「显示进行中，然后也没动作没显示——之前的版本主窗口还有滚动内容，现在啥也没有」
// （截图：三张空卡片 + 侧栏绿标进行中）。排查：引擎正常（board/meta 完整跑完）、SSE 正常（curl 收到
// reasoning_delta）、线上 app.js = 提交版、Chrome 复现渲染管线完全正常——排除渲染代码本身。
// 根因判定：hub 对慢客户端静默丢帧（publish 的 default 分支丢帧不报错）+ 连接不报错 → onerror 不触发
// → UI 永远空着；长回答的 markdown 渲染卡住主线程时极易触发。修复：① 引擎 delta 帧合并（≥50ms 一批，
// 累积不变、仅 publish 节流，大幅减少慢客户端丢帧概率）；② UI 静默断流看门狗：openStream 后 20s 无任何
// 事件到达即视为断流，按 lastSeq 重连补发（toast「连接停滞，正在补发内容…」），closeStream 同步清看门狗。
// v0.11.11 用户实测反馈：「三个模型均测试联通，但随便问一个问题直接报错」（截图 toast「启动失败：hhmm没定义」）。
// 排查：会话 20261224-062752-1 实际完整跑完（status=done、三模型全发言、主席 ok）——引擎无故障；
// 真凶在 UI：renderSessions 侧栏条目 meta 行误写未定义变量 hhmm（v0.11.0 引入）——只要侧栏存在
// 任意一条历史会话，模板字面量求值即抛 ReferenceError；startDebate 的 catch 把它变成「启动失败」红 toast，
// 且 openStream 未执行——服务端照常开跑，UI 却没进运行态（无停止按钮、无流、卡片不出现）。
// 修复：新增 sessionClock(s)（HH:mm）替换 hhmm；侧栏历史会话正常渲染，「随便问」不再报错。
const Version = "0.11.11"
