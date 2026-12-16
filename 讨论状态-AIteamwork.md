# AIteamwork 方案讨论与开发文档定稿

### 用户原始 QUERY
> D:\桌面\AIteamwork 这里有开发文档，你阅读一下，继续讨论。我现在有东西和AI讨论的时候，回的结果，我会把问题和结果给第2个AI。第二个AI根据前两个的反馈结果，我会给第三个，这样反复多轮的循环。但是每次都需要我手工来复制粘贴，我现在想开发一个软件，可以设定后面对接3个不同的模型API，这样就可以分别调用。我提出一个问题，3个模型轮流回答。希望他们内部是自动的，就是第一个模型回答完了之后呢，系统知道他回答完了，然后再调用第二个模型，把前两个内容再汇总一下，谈他的想法。他反馈完了之后呢，系统在这个软件在调用第三个模型，如此往复，直到他们最终讨论出了一个他们三个都认可的结果。——我问了alma，她反馈：@pasted-text-e7ee70d5.txt。我给软件起名叫 AIteamwork，已经在我aichuangyi这个github上创建了仓库。软件还没与开发。我的想法还是和我现在在开发的free token router一样也是绿色版，软件带窗口，可以配置多模型。你先别开始干，咱们先讨论这种方案行不行，然后你再形成一个开发文档，放到当前工作空间里边。嗯，我让几个AI咱们讨论一下，最终定了再开始做。

### 明确调整
- 无。用户明确要求本轮：只讨论方案可行性 + 产出开发文档，不开始编码。

### 需求清单
- r1（must, content_quality）：评估"三模型自动轮流讨论至共识"方案是否可行，指出问题与改进建议——已完成，见对话回复与开发文档 §0/§3。
- r2（must, delivery）：在本工作空间产出开发文档，供后续多 AI 评审后定稿——`D:\桌面\AIteamwork\开发文档.md` 已更新为 v0.3 评审版。
- r3（must）：不开始编码，等用户与多个 AI 讨论定稿后再动手。
- r4（must, delivery）：绿色版、带窗口、可配置多模型，与 FreeToken Router 同风格。
- r5（ideal）：自动判定"上一个模型答完"、自动传递上下文、自动收敛判定、可导出结果。
- r6（ideal）：对接 3 个不同厂商模型 API（DeepSeek/Kimi/Qwen/GLM/OpenRouter/Claude/Gemini 等）。

### 环境理解
- 工作空间仅含 `开发文档.md`（v0.2 讨论稿，已读）。另有 Alma 反馈文本（已读）。
- 【已确认事实】FreeToken Router 技术栈：Go 1.23 + `github.com/jchv/go-webview2` + `//go:embed all:ui` 内嵌前端 + 本地 HTTP 服务 + `-H windowsgui` 单 exe，dist 约 10 MB；打包脚本 `build.bat` / `pack.bat`，版本号单一来源 `version.go`。此栈可直接复用于 AIteamwork，绿色版体积远小于 Electron。
- GitHub 仓库 `aichuangyi/AIteamwork` 已建，名称已定，不再改名（Alma 的 trialogue 命名建议不采纳）。
- 用户既有协作模式：代码由 AI「pi」推进，本人负责需求与验收。

### 规划及进度
- [x] 阅读 v0.2 文档与 Alma 反馈
- [x] 确认 FreeToken Router 技术栈（决定 AIteamwork 栈）
- [x] 形成方案判断（概念拆分、栈决策、顺序与收敛判定修订）
- [x] 更新开发文档为 v0.3 评审版
- [x] 审核 pi 的 v0.3 整合稿（17 条：4 阻断 + 7 不一致 + 建议）
- [x] 审核 pi 的 v1.0 定稿（17 条全部落实；新提 3 条实质 + 8 条一致性）
- [x] 审核 pi 的 M1（v0.2.0，提交 6006ede）：build/vet/test 全绿，7 条验收链实测通过，检出 2 个 P1 + 6 个 P2 + 4 个 P3
- [x] 审核 pi 的修复提交 a0674db：2 个 P1 均修好、5/6 个 P2 修好、4 个 P3 全修；新检出 B1(P1) + B2/B3(P2) + B4-B6(P3)
- [x] 审核 9f7135f（B1–B6 修复）与 M2（a912bb3 + 441e9a1）：B1/B2/B3 实测闭环，B4–B6 代码到位；M2 后端三项验收实测通过
- [x] 审核 adafffe（M2 前端三修 + 语法门禁）：P0/P1/P3 均实测闭环，exe 重出口径正确，node --check 门禁在位，已签字 M2 通过
- [x] M3 开工前四条圆桌机制遗留全部落实：①表态围栏唯一标识 `aiteamwork-verdict`（0/多个都判解析失败，正文同名围栏不参与）；②Round 0 禁 verdict（盲答轮互不可见，杜绝第 0 轮假收敛）；③关闭权 + parked 反滥用（open 只能由 raisedBy 关闭，坚持 open 清零计数，只在连续 2 轮完全未提及时转 parked）；④严格多数改 ⌊N/2⌋+1（N=2→2、3→2、4→3、5→3、6→4，单调）
- [x] M3 圆桌模式完成（verdict/ledger/roundtable + server mode + UI 模式切换）：表态解析与台账纯函数单测、收敛判定、圆桌调度（Round 0 盲答并行 → 辩论轮内并行 → 表态校验 → 台账 → 收敛判定 → 结论轮）、未收敛强制总结并披露剩余议题。集成测试两例（收敛/未收敛）实测通过；会话目录唯一化（秒级时间戳+序号，防同秒碰撞污染 board/ledger）
- [x] 审核 M3（1693640，v0.4.0）：9 个独立探针，6 项机制实测通过（收敛/未收敛/反滥用 park/目录唯一/圆桌停止/跨会话重放），检出 P1 分母缺陷（弃权即通过）+ P2 少数派未披露 + P3 Round 0 提示缺失
- [x] pi 修 P1（分母改在场模型数、解析失败计 DISAGREE 不计 AGREE，label 同步在场数）：补三条断言（一家失败/三家全失败/N=4 一家失败门槛仍 3）；P2（少数派披露）、P3（Round 0 提示）按搭子口径归 M4
- [x] 复验 0d6515c 并签字 M3：独立探针（7 个纯函数用例 + 4 个端到端）均通过，分母口径、严格多数门槛、label 全部正确；P2（少数派披露）、P3（Round 0 提示）转 M4
- [x] 审核 M4 切片 1（e08856f + a5e7359）：独立探针验证 P2 少数派逐条披露（数据/渲染/导出/事件）、§4.1 parked 披露、P3 Round 0 已忽略提示均通过；52 顶层 PASS、exe 7,107,584 B 含 0.4.0

### 未解决项与下一步
- M4 切片 2 已收口（当前 HEAD 44abbed / v0.5.0）：P2 缺席披露、五项新测试、UI 三事件、0.5.0 出包均已落地并实测；剩 P1 测试不稳定（闸位释放时机）待修；会话列表/历史回看与主题/语言/图标等新 UI 的点击路径仅 pi 自测，需人工双击确认。

### 关键证据及证据分析
- `D:\桌面\Freetoken Router\go.mod:1-12` 与 `build.bat`、`ui.go:18-25`、`ui/` 目录：确认栈与打包方式。
- token 量级估算（假设问题 300、单次发言 600 token，3 模型）：接力1轮 0.45万 / 接力2轮 1.44万 / 圆桌5轮只带上一轮 4.32万 / 全历史 9.72万。初稿曾误写 6.7万/1.6万，已按公式复算修正。
- 【v1.0 审核证据】成本表按文档自述假设复算：便宜档应为 0.02/0.05/0.15/0.26 元，贵档应为 0.99/2.52/7.56/12.96 元；文档写的 0.01/0.04/0.12 与 0.5/1.7/5.1/11.4 共 7 个数对不上（仅 0.26 一致），且"贵 40 倍"实为 50 倍（100/2=400/8=50）。错值 11.4 元流到 §5/§10/§12 三处。
- 【v1.0 三处新问题】① raisedBy 关闭权 + 2 轮转 parked 构成"拖两轮即消音"漏洞；② 表态 JSON 块无唯一标识，模型正文自带 ```json 示例会令解析与导出剥错；③ ⌈N/2⌉+1 在 N=6 为 67%、N=5 为 80%，严格度不单调。
- 【M1 审核实测证据】在临时副本（不入仓库）跑 4 个探针：① 假上游 + 真引擎接力，6 段发言符合 §3.1，第三模型上下文含前两段、修订版正确替换初版；② 20 万事件级 hub 探针：2005 条后 seq 全为 2001（裁剪后重复），断线续传失效；③ writeMeta 连续两次输入后 meta.json 为两个 JSON 对象拼接（非法），/api/sessions 实测返回 null，usage 累加自第二次起基线归零；④ HTTP 层：/api/config 不回明文 key、/api/keys 只回 masked、未配 key 拒绝启动、/api/models/test 正常、SSE 24 事件类型齐全且 delta 流式生效、会话结束后 /api/stream 返回"会话不存在"（无回看）。
- 【a0674db 复验证据】临时副本探针：① meta 三次整写后合法且保留最后一次；② hub 2005 条 seq 唯一递增，log 裁到 2000 不影响，since=2001 首条 2002；③ 会话后 /api/session/{id}/board 返回 200 且内容正确，/api/sessions 返回 [] 非 null；④ MaxRounds=5 时仍为 6 段，第 5 次请求含 V4 不含 V1（修订上下文未回归）。
- 【a0674db 新缺陷】B1≫ finishAs 用只含 status/finishedAt 的新 map 整写 meta.json，实测终态后文件仅剩这两字段，/api/sessions 显示 question:'' mode:'' total:null（P1-1 修好后才暴露的覆盖问题）；B2≫ startRelay 抢到 relaySlot 后 MkdirAll/WriteFile 失败不释放，实测后续会话全被拒（闸位泄漏）；B3≫ globalHub.log 不按会话清空，实测第二场 since=0 补发 26 条中 13 条属第一场；B4≫ app.js reconnects 每次 openStream 归零，5 次上限失效；B5≫ config 注‘MaxRounds 暂不生效’不实，runRelay 用 MaxRounds>=2 把守第 2 轮（实测 0 → 3 段）；B6≫ 窗口模式下 /api/quit 无人接收，退出按钮无效。
- 【M1 工程判定】功能验收 5 条通过（骨架/配置面板/Adapter+连通测试/接力 1 轮/配置持久），工程验收不通过：2 个 P1 数据/续传缺陷。GUI 窗口与三栏渲染未做视觉实测，需用户双击 dist\aiteamwork.exe 亲眼确认一次。
- 【M2 审核实测】B1 ✓ 终态 meta.json 保留 question/mode/models/total/status；B3 ✓ 第二场 since=0 补发 30 条、0 条属第一场；停止 ✓ 终态 stopped、请求数 2 停住不增、黑板保留 1 段；导出 ✓ paste 剥锚点+剥 verdict 围栏+保留正文 json 示例+只取最新立场+含问题与三方，full 保留修订轨迹；会话目录 3 件齐全；21 单测全过、gofmt/vet/build 干净。
- 【M2 阻断缺陷】P0≫ `ui/app.js:408` 多一个 `}`，`node --check` 报 SyntaxError，整页 JS 不执行（删该行后语法即通过，确认仅此一处）；P1≫ setActive 第 464 行 `if (!c)` 但 `const c = state.columns[speaker]` 已被删，修好语法后每次发言都会抛 ReferenceError；P2≫ `dist/aiteamwork.exe` 仍是 09:54 的 0.2.0 构建（二进制中 0.3.0 出现 0 次、0.2.0 出现 2 次），M2 产物未重出；P3≫ paste 导出标题用内部 id（model-2）而非显示名（审查者）。
- 【adafffe 复验证据】node --check exit 0；setActive 已补回 const c；gofmt 空 / build / vet 干净 / 22 测试全过；exe 7,032,832 B（12:36）、含 0.3.0×2 与 0.2.0×0、PE Subsystem=2(GUI)；build.bat 门禁失败即 exit /b 1、node 缺失仅 WARN。实测 paste 导出输出 `## 提案者`/`## 审查者`，映射缺失时回退 `## model-3`；full 仍剥锚点且保留修订轨迹。
- 【运行时冒烟】真实启动 dist\aiteamwork.exe：PID 起来、监听端口下 GET /api/config 200（无明文 key）、GET / 200（3258 字节 UI）、POST /api/quit 返回 ok 且 4 秒后进程已退出——窗口模式退出路径（B6）实测可用。
- 【体积变化】dist 从 10.1 MB 降到 7.03 MB，与 `-s -w` 裁剪后的量级吻合（本地不带裁剪的构建约 10 MB），推测此前那份不是 build.bat 产物，不影响验收。
- 【自纠】上一轮探针把两条 paste 断言写错（model-2 未修订，其初版就是最新立场；model-1 正文 json 示例随初版被修订取代，本不应出现在 paste），已重写探针复测通过，不计入缺陷。
- 【M3 调试证据】集成测试初版两例失败，根因两条均不在引擎：①测试断言键拼成 `m.Model+"-x"`（Model 已含 -x）恒为 0，且结论轮只有 synthesizer 发请求（总数 7 而非 9）；②hub 事件直传 Go 原生值（`open` 是 int、`issues` 是 []Issue），测试按 JSON 反序列化的 float64/[]any 断言恒失败。另修真实缺陷：newSessionDir 仅秒级时间戳，测试密集启动时同秒会话目录碰撞，board.md/ledger.json 跨会话污染（生产顺序开会话不撞，但目录唯一化更稳）。修复后两例实测通过。
- 【M3 审核实测】收敛路径：7 段（3 盲答 + 3 辩论 + 1 综合）、converged=true、label「全体共识（3/3）」；未收敛：MaxRounds=2 → 10 段、openIssues=1、ledger 中 I1 open/lastRound=2；反滥用：raisedBy 每轮坚持 open 至 lastRound=4 未被 park；圆桌中途停止：stopped 且请求数 3→3 冻结；第二场 34 条补发 0 条属第一场；目录 8 次连续分配均唯一；gofmt/build/vet/node --check 全绿、46 测试全过、exe 7,091,712 B 含 0.4.0×2。
- 【M3 新缺陷】P1≫ `checkConvergence` 用 `n := len(verdicts)` 作分母，解析失败（含补问失败）的模型不进 verdicts → 被当弃权：实测 3 家中 1 家失败得「全体共识（2/2）」、3 家全失败得「全体共识（0/0）」，收敛可被“不输出围栏”绕过；P2≫ 文档 §6 要求 N≥4 多数共识时逐个列少数派及其异议，现仅 label 字符串；P3≫ Round 0 擅自 verdict 的提示因该路径不调 validateVerdictShape 而永不出现（行为正确，仅提示缺失）。
- 【P1 修复证据（pi，0d6515c）】`checkConvergence` 签名加 `present []string`，分母 `n := len(present)`，遍历 present 计 AGREE（invalid 与解析失败都计入分母但不计 AGREE），label 的 N/N 与 Total 同步用在场数；roundtable.go 调用处传 `present`。新增 `TestConvergenceDenominatorIncludesFailed`：①3 家 1 家失败 → Total=3/AGREE=2 不收敛（此前「全体共识（2/2）」）；②3 家全失败 → Total=3/AGREE=0 不收敛（此前「全体共识（0/0）」）；③N=4 一家失败 → 门槛仍 strictMajority(4)=3，收敛且 label「多数共识（3/4，1 位保留意见）」。全量回归：gofmt 干净、build/vet 通过、47 顶层 PASS 全过（按搭子订正口径计数，我先前误报 49）。
- 【P1 复验（搭子，0d6515c）】纯函数 7 用例：① 3 家 1 失败 → 不收敛、Total=3/AGREE=2（旧为「全体共识 2/2」）；② 3 家全失败 → 不收敛、Total=3/AGREE=0（旧为「0/0」）；③ 4 家 1 家校验失败 3 AGREE → 收敛、label「多数共识（3/4，1 位保留意见）」；④ 5 家 3 同意 → 收敛（⌊5/2⌋+1=3）；⑤ 5 家 2 同意 → 不收敛；⑥ open=1 全 AGREE → 不收敛；⑦ 3 家全 AGREE → 「全体共识（3/3）」。端到端：正常收敛仍 7 段/请求 7；1 家失败跑满 3 轮（16 次请求，含每轮 1 次补问）；3 家全失败 13 段/22 请求且不收敛；未收敛路径 openIssues=1 不变。
- 【报告精度】pi 报「46+3=49 个测试」，实测 `go test -v | grep -c '^--- PASS'` 为 47（新增用例是 1 个测试函数内 3 条断言），结论不受影响；建议以后按顶层 PASS 行计数。
- 【P1 自查加固（pi，M3 签字后追加）】按搭子"弃权即通过"这条线继续自查，补两处同性质漏洞：①`v=nil` 真实路径未覆盖——引擎里解析失败（含补问失败）返回 nil 且只进 invalid、不进 verdicts，与"v 非空但校验失败"是两条路径，补断言 present=3 两家失败 → Total=3/AGREE=1 不收敛；②空分母守卫——present=0 时旧逻辑 `need=0`、`agree=0` 会打「全体共识（0/0）」，加 `if n == 0 { return res }`（server 已强制 ≥2 就绪模型，仍加固）。另从文档层堵口径歧义：`开发文档.md` §3.3 补写"分母 N = 在场模型数，不是成功解析出表态的模型数，解析/校验失败计入分母但不计 AGREE，N=0 判不收敛"。全量回归仍全绿，47 顶层 PASS。
- 【M4 切片 1 落实：P2 少数派披露 + P3 Round 0 提示 + §4.1 parked 披露（pi）】①P2：`ConvergenceResult` 加 `Minority []MinorityOpinion{Speaker,Verdict,Reason}`，`collectMinority` 遍历在场模型——DISAGREE 取其 `objections` 首条 reason 原话、解析失败标「解析失败」、校验失败标「无效」（与分母口径同源：不投有效 AGREE 的一律进少数派）；`renderMinority` 仅在 label 前缀「多数共识」时输出 `## 保留意见（少数派）`（全体共识允许省略），显示名缺失回退 id。②§4.1：`renderParked` 输出 `## 保留分歧（未获提出方确认，已转 parked，共 N 条）` + 明细，`ledger.parkedIssues()` 此前完全没有披露出口，本次一并接上。③P3：Round 0 分支复用 `validateVerdictShape(v, m.ID, 0, present)` 取 notes，非空才 publish `verdict: "已忽略"`，避免给每个模型加无谓徽章。④落盘与导出：`mergeMeta` 写 `minorityMd`/`parkedMd`（非空才写），`/api/export` paste 分支追加这两段（full 走 board.md 全文不变）；`convergence` 事件带 `minority`（`wireMinority` 附显示名）与未收敛时的 `parkedCount`。⑤UI：`#minorityBox` 渲染少数派逐条（名 + 表态 + 异议）+ parked 条数，`已忽略` 徽章新增 `v-note`（灰）不再误报红色，新一轮开始时清空披露框。⑥新增 4 个测试函数（`TestMinorityDisclosure`/`TestMinorityEmptyOnUnanimous`/`TestRenderMinority`/`TestRenderParked`）：多数共识 5 家→3 AGREE+1 DISAGREE+1 校验失败 → 披露 2 条且 reason 为模型原话、全体共识无明细、前缀/空列表/回退 id、parked 空与非空。⑦新增 `TestExportPasteIncludesDisclosure`：往 meta 写入 `minorityMd`/`parkedMd` 后走 `/api/export`，实测返回文本与 `export-paste.md` 均含少数派异议与 parked 明细（此前只写 meta 不导出等于没披露）。全量回归：gofmt 干净、build/vet 通过、node --check 通过、**52 顶层 PASS** 全过；exe 重出 `dist\aiteamwork.exe` **7,107,584 B**（内嵌 0.4.0，里程碑内修复不升版本）。
- 【M4 切片 1 复验（搭子）】① P2 数据：N=4 三家同意 → Total=4/AGREE=3、Minority=[model-4 DISAGREE「成本估算不成立」]；N=5 三家同意 → Minority 2 条；全票一致 → Minority 空且 renderMinority 返回空。② 渲染：`## 保留意见（少数派）` + 「审查者（DISAGREE）：成本估算不成立」；`## 保留分歧（…共 1 条）` + I1 明细，open 议题不混入。③ 导出：伪造会话 meta 后走 /api/export paste，返回正文与 export-paste.md 均含少数派异议与 parked 明细且两者一致。④ P3：实测收到 `verdict:"已忽略"` + notes 事件。⑤ 守卫与回归：present=0 不收敛；N=3 一家解析失败仍不收敛（弃权即通过未回归）、两家校验失败时 AGREE 降为 1；未收敛路径 openIssues=1/lastRound=2 不变；正常收敛 7 段/请求 7。⑥ 静态：gofmt 空、build/vet/node --check 干净、52 顶层 PASS（与 pi 报数一致）、exe 7,107,584 B 含 0.4.0×2。
- 【自纠（本轮）】我首版探针误判「N=4 一家解析失败不应收敛」——严格多数 3/4 本就应收敛，且失败者以「解析失败」进少数派，属正确设计；已改写断言并补 N=3 全员防线用例，不计缺陷。
- 【M4 切片 2 复验（搭子，d05ba1e）】① 接力单模型 500：尝试 3 次（含首次）、retry 事件 2、absent 事件 1、终态 done、黑板仅成功者 1 段、meta.absent 记录 model-1。② 上游 200 空正文：同样重试 3 次、不写空段。③ 接力全员缺席 → 终态 error、absent 事件 2。④ 圆桌 N=3 一家缺席 → 不收敛（分母未缩）、absent_decision 在连续 2 轮触发、重试事件 6（每轮 2 次 × 3 轮）、黑板 7 段。⑤ 圆桌 N=4 一家缺席 + 3 AGREE → 多数共识（3/4，1 位保留意见）、minorityMd=「model-2（缺席）：本轮缺席（HTTP 500…），视同 DISAGREE」，导出同带。静态：gofmt/build/vet/node --check 干净、52 顶层 PASS。
- 【M4 切片 2 缺口（搭子）】P2≫ 未收敛路径的缺席不可见：实测 meta 键无 minorityMd 也无 absent（roundtable 未 mergeMeta absent，只有 relay 写），/api/export paste 仅 127 字符 board 内容、不提任何模型缺席——而这正是“缺席导致未能全员同意”最需说明的场景。修法：roundtable 收尾统一 mergeMeta(absent)，未收敛的 convergence 事件/导出附“缺席说明”。另有自邪：我首版探针问句文本含“缺席”二字，曾把导出断言判成假阳性，已改中性问句重测。
- 【整体审核 HEAD 44abbed / v0.5.0（搭子，2026-12-14）】P2 已闭环：未收敛路径实测 meta 同时有 `absent` 与 `absentMd`、导出 236 字符含「缺席说明」（修前 127 字符零缺席）；收敛路径 `minorityMd` 保持「model-2（缺席）…视同 DISAGREE」。重试口径仍成立（尝试 3 次、retry=2、全员缺席=error）。UI 三事件已接，措辞三类分开（v-absent / 缺席说明 / 保留意见），缺席列标灰不隐藏。静态：gofmt/build/vet/node --check 干净、57 顶层 PASS、exe 7,584,256 B @06:25 含 0.5.0×4、build.bat 保留 node --check 门禁且图标 syso 已入库。
- 【P1 测试不稳定（搭子）】17 次全量跑 2 次失败：`TestRoundtableNoConvergence` 0.00s 瞬时失败、`TestRetryEmptyResponseNotWritten` 0.93s；两例单独跑 5/5 均通过 → 非逻辑错而是跨用例状态/时序。根因：闸位在会话 goroutine 的 defer 里释放（engine.go:185），而 finishAs 先把 Status 置 done 再 publish（431-440）；测试用 Status!=running 轮询即返回，此刻 defer 未执行 → 下一例 startSession 撞「已有一场讨论正在进行」（解释了 0.00s 瞬时失败）。修法：Session 加 done chan 在 defer close，测试等 chan；每例开头 globalHub.resetLog()。

### 工具使用与问题反馈
- 无阻塞。

### 中间产物与文档
- `D:\桌面\AIteamwork\开发文档.md`（v0.3，交付物）
- 本文件仅为讨论状态记录，不交付。

### M4 切片 2（重试与缺席）证据 — pi
- [x] 引擎层：`maxSpeakAttempts=3`（共享同一超时预算、只重试零 delta 失败、黑板仅成功路径写一次）；relay 与 roundtable 均改为「缺席标注继续」，全员缺席才判 error。
- [x] 口径落地：缺席计入分母（`len(present)`）、视同 DISAGREE、经 `applyAbsentMinority` 进少数派；`absentSuggestRounds=2` 只 publish `absent_decision`，不自动剔除。
- [x] 搭子 P2 修复：roundtable 收尾 `mergeMeta({"absent":..., "absentMd":...})`，`renderAbsent` 独立成段「缺席说明」，未收敛的 convergence 载荷带 `absent`，`/api/export` paste 追加 `absentMd`（路由级测试锁定）。
- [x] UI：接 `retry`/`absent`/`absent_decision`；列标灰「本轮缺席」+原因、不隐藏列；披露框分色 `DISAGREE`（红）/`未表态`与`缺席`（灰）。
- [x] 测试：`TestRelayRetryExhaustedThenAbsent`、`TestRetryEmptyResponseNotWritten`、`TestRelayAllAbsentIsError`、`TestRoundtableAbsentKeepsDenominatorAndDiscloses`、`TestApplyAbsentMinority`；`TestExportPasteIncludesDisclosure` 增 `absentMd` 断言。**57 顶层 PASS，0 FAIL/SKIP（7.9s）**。
- [x] 文档 §3.4「重试与缺席」写死四条口径 + 重试参数 + 披露措辞区分。
- [x] 版本 0.5.0，exe 重出 `dist\aiteamwork.exe` **7,142,912 B**（内嵌 0.5.0×2、`absent_decision` 在二进制中、无 0.4.0 残留）。
- [x] 交付提交 `eae97d0`（`d05ba1e` 之后的 P2 修复 + 5 测试 + UI + 文档 + v0.5.0）已推送 `origin/main`。
- [x] dist/HEAD 对齐复核：提交后 `ui/app.js` 比旧 exe 新（exe 未内嵌最新 UI），已在 `eae97d0` 之上重编 `dist\aiteamwork.exe` **7,142,912 B**，二进制内确认 `缺席说明`×3、`is-absent`×3、`m-absent`×4、`absent_decision`×2、`0.5.0`×2、无 `0.4.0`；`dist/` 不入库。
### UI 左右结构（harness 式）证据 — pi
- [x] `ui/index.html` 重写为 `#sidebar`（品牌 / 新建对话 / 最近会话 / 设置·退出）+ `#main`（顶栏 / 讨论区 / 输入区）；`ui/style.css` `#app` 改 row、侧栏 `flex: 0 0 250px`、☰ 折叠 `#app.side-collapsed #sidebar{display:none}`、`.session-item`/`.session-group`/`.history`/`.h-*` 全套。
- [x] `ui/app.js`：`loadSessions`/`renderSessions`（今天/昨天/本周/更早分组，`viewing||sessionId||lastSession` 高亮）/`openSession`（`/api/session/{id}/board` → `stripBoardNoise` 剥机器锚点与 `aiteamwork-verdict` 围栏 → 只读回看）/`newChat`/`hideHistory`/`setSessionTitle`；讨论进行中禁止新建与回看（防丢在途流）。后端零改动。
- [x] 修复 `mergeMeta` 竞态（实测 `meta.mode` 变 nil）：新增 `metaMu` 持锁 + `readMetaStable`（非 NotExist 读失败重试 5×2ms），并行 `speaker_end` 不再整写丢基础字段。
- [x] 文档 §9 重写为「左侧栏 / 右侧主区·顶栏 / 讨论区 / 输入区」四条 + 回看只读约束段。
- [x] 静态与测试：`node --check` OK、`gofmt -l` 空、`go vet` OK、`go test -v -count=1` **57 顶层 PASS / 0 FAIL / 0 SKIP**（7.15s）。
- [x] 根因定位：仓库根目录遗留旧 `aiteamwork.exe`（10,297,856 B，16:58:57，早于 UI 重构）——双击的是它，故看到旧「顶栏 + 三栏流」结构。现 `dist\aiteamwork.exe` 与根目录 exe 均已重出为 **7,156,224 B**（同一构建）。
- [x] 运行时实测：启动 `dist\aiteamwork.exe`（PID 23920，PORT 11357）→ GET `/` 含 `id="sidebar"`/`id="btnNew"`/`id="sessionList"`/`id="main"`、`新建对话`×3、`最近会话`×2；GET `/ui/style.css` 含 `0 0 250px`；二进制串 `新建对话`×8、`最近会话`×8、`sessionList`×3、`side-collapsed`×2、`只读回看`×2、`0.5.0`×3、`0.4.0`×0；POST `/api/quit` 返回 200 且进程退出。
- [x] 提交 `2b47827`（UI 左右结构 + meta 竞态修复 + 文档 §9）已推送 `origin/main`。
### 「模型 / 设置」拆分证据 — pi
- [x] 侧栏 foot 拆两入口：`#btnModels`（◇ 模型）/ `#btnSettings`（⚙ 设置）；两抽屉 `#modelPanel` / `#settingsPanel` 同宽 `flex: 0 0 460px`、`showPanel(id)` 保证同一时刻只开一个、入口按钮高亮。
- [x] 模型面板只放基础信息：`#N 名称` + Key 徽章 + 移除、名称、Provider / 人设、请求地址（BaseURL）、模型名 + **拉取清单**、输入/输出价、Key 行（保存 Key / 测试连通）；「移除」在只剩 3 个时禁用、`#btnAddModel` 到 6 个禁用，`saveModels` 双向前置校验。
- [x] 设置面板：主题（深/亮）、界面语言（中/英）、三档缩放、启动即折叠侧栏、隐藏费用条、单次超时、最大轮数、模型发言语言、第 2 轮修订（圆桌时隐藏）、数据目录 + 一键打开配置/会话目录、版本号；外观类 change 即时生效，「保存设置」才落盘。
- [x] 后端：`Settings` 增 `theme`/`uiLang`/`zoom`/`sidebarCollapsed`/`hideCost`（默认 dark/zh/md/false/false，`loadConfig` 兜底老配置）；`POST /api/models/list`（OpenAI 兼容 `/models`，20s 超时，允许请求体带 baseUrl/key 先拉后存，未知 id 报「找不到这个模型」）；`POST /api/open-dir`（app / sessions）；`GET /api/config` 增 `dataDir`；开跑门槛 2 → 3（文案「至少需要 3 个填了 API Key 的模型（当前 N 个）」）。
- [x] 修 `ui/app.js` 结构事故：多 op 编辑串行导致 `buildModelCard` 的 `}` 落位错误 + 删掉 `listBox.innerHTML = ""`；已按行号复验（`buildModelCard` 317 行闭合、`buildKeyRow` / `attachListFetch` 为顶层），补回清空逻辑防重复拉取叠加下拉。`node --check` OK；`grep` 校验 48 个 `$("id")` 全部在 HTML 中存在，42 个 `data-i18n` / `data-i18n-ph` 键中英双语齐全。
- [x] 静态与测试：`gofmt -l` 空、`go vet` OK、`go test -v -count=1` **57 顶层 PASS / 0 FAIL / 0 SKIP**（7.9s，单跑）。
- [x] 出包：`node --check` + `go build -ldflags "-s -w -H windowsgui"` → `dist\aiteamwork.exe` 与根目录 `aiteamwork.exe` 均 **7,197,696 B**（同一构建，两份一致）。
- [x] 运行时实测（`dist\aiteamwork.exe`，随机端口）：GET `/` 200（`id="modelPanel"`、`id="settingsPanel"`、`AITEAMWORK_VERSION="0.5.0"`）；GET `/ui/style.css` 200（`data-theme="light"`、`460px`、`--zoom`）；GET `/api/config` → `theme=dark uiLang=zh zoom=md hideCost=false sidebarCollapsed=false dataDir=D:\桌面\AIteamwork\dist models=3`；POST `/api/models/list`（未知 id）→ `ok=false` + `找不到这个模型（id=nope）`；POST `/api/quit` → `ok=true`，进程退出。
- [x] 浏览器实测（Tabbit/Playwright 读计算样式，非截图）：默认 dark `body bg rgb(13,17,23)`；点 ◇ 模型 → `#modelPanel` `display:flex` 宽 460、`#settingsPanel` `display:none`、讨论区 1209→749；点 ⚙ 设置 → 互斥反转；3 个模型时三个「移除」全 `disabled`、`#btnAddModel` 可用；缩放 lg → `body zoom 1.15`、侧栏 250×1.15=287、面板 529、`document.scrollWidth-clientWidth=0`（不溢出）；界面语言 en → `lang="en"`、`◇ Models` / `Settings` / `Appearance & language` / `Save settings` / 模型卡标签 `Name`，切回 zh 全部还原（含动态重建卡片）；亮色 `body bg rgb(255,255,255)`、面板 `rgb(246,248,250)`、文字 `rgb(31,35,40)`，切回 dark 复原；勾「隐藏费用条」→ `#costBar.hidden=true`；勾「启动即折叠侧栏」→ `#app.side-collapsed`、侧栏宽 0，☰ 展开回 250。
- [x] 文档：§0 增 v1.2 变更行；§8 config 示例补 `theme`/`uiLang`/`zoom`/`sidebarCollapsed`/`hideCost` 并新增「模型数量与模型/设置分层」「拉取模型清单」两段；§9 侧栏改三入口 + 「右侧面板（两个入口）」条目替换旧「设置抽屉」描述。
- [x] 提交 `860196d`（feat(ui): split settings into Models and Settings panels）已推送 `origin/main`。

### 图标证据 — pi（EA2 亮底）
- [x] 图标定稿 EA2 亮底：浅紫→浅青圆角亮底 `#F5F3FF→#ECFEFF`（60°）+ 极光环 `#0891B2→#4F46E5→#C026D3`（55°，0/0.5/1）+ 三个同色圆点；几何为「圆环 + 上/左下/右下三点精确落在环中线上」（`STROKE_PCT=0.082`、`DOT_PCT=0.200`、`OUTER_PAD_PCT=0.110`、`PLATE_RAD_PCT=0.225`、`ANGLES=(-90,150,30)`，点内做 `DOT_DARK=0.72` 暗化渐变）。
- [x] `tools/make_icon.ps1`（ASCII-only，入库）：每个尺寸原生 GDI+ 绘制（Antialias 全开，非降采样）→ `assets/icon-1024.png` 93,256 B、`assets/icon-256.png` 15,904 B；手写经典 BMP/DIB 32bpp 多尺寸 ICO（`biHeight=2h`、BGRA 底在上、1bpp AND mask 全 0）→ `assets/app.ico` **372,526 B / 7 帧**（16 1128B、24 2440B、32 4264B、48 9640B、64 16936B、128 67624B、256 270376B，均 bpp=32）。
- [x] 资源嵌入：`rsrc.exe -ico assets\app.ico -o rsrc_windows_amd64.syso`（373,122 B，资源组 ID 1；`.syso` 入库，无 rsrc 的机器也能出带图标 exe）；`build.bat` 仅当 rsrc 与 ico 都在时才重生成，否则直接用已入库 `.syso`。
- [x] 窗口图标：`desktop_windows.go` 新增 `applyAppIcon`（`LoadImageW(hInst, 1, IMAGE_ICON, SM_CXICON/SM_CYSMICON, LR_SHARED)` → `WM_SETICON` 挂 BIG/SMALL 两槽，任一系统调用失败静默），在 `w.Navigate(url)` 之后调用。
- [x] 界面左上角同几何内联 SVG（22px，5 个 `linearGradient` 与脚本常量一一对应）：`ui/index.html` 用它替换原 `◆`；`ui/style.css` 改 `.side-head .logo{display:inline-flex;width:22px;height:22px}`（父级 `align-items:baseline` 用 `align-self:center` 校正）。
- [x] 出包：`node --check` OK、`gofmt -l` 空、`go vet` OK、`go build -ldflags "-s -w -H windowsgui"` → `dist\aiteamwork.exe` 与根 `aiteamwork.exe` 均 **7,574,016 B**（较上版 +376,320 ≈ syso 大小）。
- [x] 客观验证：`ExtractAssociatedIcon(exe)` 取到 32x32、与 `assets/app.ico` 32 帧 **AVG_CHANNEL_DIFF=0.0**、`CENTER=#F1F9FF`（亮底）、`COLORED=236 / OF_OPAQUE=846`（不再是 Go 默认灰）；真机 `WM_GETICON` BIG=32x32 `CENTER=#F1F9FF`、SMALL=16x16 `CENTER=#F0F9FF`。
- [x] 运行时实测：GET `/` 200 LEN=9845（`LOGO_SVG=True`、`PANELS=True`）、GET `/ui/style.css` 200（`LOGO_RULE=True`）、GET `/api/config` 200、POST `/api/quit` → 进程退出。
- [x] 文档：§9 增「软件图标（自有…）」条目（EA2 配色 + 两处渲染 + `WM_SETICON` 链路）。
- [x] 提交 `d5995f0`（feat(icon)）已推送 `origin/main`。

### 头部快捷入口证据 — pi（版本 / 亮暗 / 中英）
- [x] 按用户贴图（参考 `D:\桌面\Freetoken Router`）在界面头部加入三入口：版本号 + 亮色/暗色 + 中文/英文，统一放 `#topbar` 右侧 `.head-quick` 组（侧栏 250px 太挤，参考项目 `.side-foot` 非头部，故选顶栏）；版本号从侧栏头部迁出避免重复。
- [x] `ui/index.html`：删侧栏 `.ver`，顶栏 `#topHint` 后插 `.head-quick` = `<span class="ver" id="ver">v0.5.0</span>` + 4 按钮（`☀/☾` `data-theme-set`、`中/EN` `data-lang-set`，均带 `data-i18n-title` 兜底）。
- [x] `ui/app.js`：`I18N` 增 `themeLight/themeDark/langZh/langEn` 键；`applyLang` 增 `[data-i18n-title]`（title + aria-label）与 `[data-lang-set]` 高亮；`applyTheme` 增 `[data-theme-set]` 高亮；新增 `quickTheme/quickLang`——先 apply → 同步 `state.config.settings.theme/uiLang` 与下拉值 → `renderModels()+renderSettings()` → `persistConfig(null, toast)` **立即落盘**；`bindUI` 绑点击。
- [x] `ui/style.css`：删 `.side-head .ver{margin-left:auto}`；新增 `.head-quick`（flex 居中 gap 4px）+ `.tq`（22px 按钮、hover/active 高亮样式）。
- [x] 门禁：`node --check ui/app.js` OK；`Stop-Process aiteamwork` 后 `go build -ldflags "-s -w -H windowsgui"` → `dist\aiteamwork.exe` 与根 `aiteamwork.exe` 均 **7,577,600 B**（较图标版 +3,584 B）。
- [x] 运行时 DOM 验证（exe 端口 9423，CDP evaluate）：初始态 `ver="v0.5.0"` 在顶栏不在侧栏、`data-theme=dark`、`lang=zh-CN`、4 按钮 active 态正确（dark/zh 高亮）、title 正确（亮色/暗色/中文/English）。
- [x] 点击行为验证：① 点 `[data-theme-set="light"]` → `data-theme=light`、light 按钮 active+`aria-pressed=true`、body 背景 `rgb(255,255,255)`；② 点 `[data-lang-set="en"]` → `documentElement.lang=en`、文案全切（「＋New chat」「Recent」「Models」「Settings」「Relay」「Roundtable」）、EN 高亮、主题不受影响；③ `GET /api/config` 确认落盘 `theme=light, uiLang=en`；④ 点回 dark+zh 复原（背景 `rgb(13,17,23)`、「＋新建对话」、`cfgTheme=dark, cfgUiLang=zh`）；⑤ `POST /api/quit` 进程正常退出。
- [x] 文档：`开发文档.md` §9 增「头部快捷入口（版本 / 亮暗 / 中英）」条目，并修正侧栏描述（版本号已迁顶栏）。

### 首页大信息框与模式选择证据 — pi（模式移出顶栏 + 首页大框 + maxRounds 统一 5）
- [x] 按用户要求：**模式选择不在顶栏**，改为**发布任务时在首页选定**；首页为**整个页面居中的大信息框**（参考用户贴图 `pasted-3ea8e8dd…image.png`：白底 mockup，本实现按深色主题变量做大居中卡片）。
- [x] `ui/index.html`：删顶栏 `#modeTabs`（接力/圆桌两个 tab）；`#stage` 下、`#board` 前新增 `#homeBox.home-box` = 品牌行（logo SVG 同侧栏 + `.home-title`）→ `.home-tagline` → `#question` textarea（rows=3，从底栏迁入）→ `#modeCards` 双模式卡（快速 `data-mode="relay"` 默认选中：接力·1 轮 / 约 ¥0.02 / 几个人依次发表意见最后一位汇总；讨论 `data-mode="roundtable"`：圆桌·辩到共识 / 约 ¥0.15 起 / 先各自盲答再互相辩论，未达成共识明确列出还差哪些意见）→ `.home-foot`（hint + `#btnSend`）；删 `#emptyState` 块；底栏 `#composer` 初始 `hidden`，保留 `.cost`/`.export-row`，删 `.input-row`，新增 `.stop-row`（含 `#btnStop`）。
- [x] `ui/app.js`：`I18N` 增 `quickTitle/quickMeta/quickCost/quickDesc/discTitle/discMeta/discCost/discDesc`（zh/en）；新增 `showHome(on)`（`#homeBox` 与 `#composer` 互斥显隐）与 `selectMode(mode)`（写 `state.mode`、卡片 `.active` + radio checked 同步、圆桌隐藏 `revRow`）；**maxRounds 默认 6→5**（`renderSettings` 与 `syncSettingsFromUI` 两处，与 §3.3 及 Go 侧 `config.go:70` 统一为 5）。
- [x] `ui/app.js` 状态切换接入：`bindUI` 删 `#modeTabs` 绑定、改为 `#modeCards .mode-card` 点击 + radio change → `selectMode`；`newChat` → `showHome(true)`；`resetBoard`/`startDebate`（经 resetBoard）/`finishRun`/`showHistory` → `showHome(false)`；删全部 `emptyState` 引用；`DOMContentLoaded` 初始化调 `showHome(true)`。
- [x] `ui/style.css`：新增 `#homeBox.home-box`（flex 列布局、内容垂直居中，`flex: 0 1 auto` + `align-self: stretch` + `max-width: 780px` + `margin: 0 auto`——宽屏左右留白居中、窄屏铺满、高度填满主区）及 `.home-brand/.home-title/.home-tagline/#homeBox textarea/.mode-cards/.mode-card(.active)/.mc-title/.mc-cost/.mc-meta/.mc-desc/.home-foot/.stop-row`；删死样式 `.tabs/.tab/.tab.active/.empty*/.input-row`。
- [x] 门禁：`node --check ui/app.js` OK；`Stop-Process aiteamwork` 后 `go build -ldflags "-s -w -H windowsgui"` → `dist\aiteamwork.exe` 与根 `aiteamwork.exe` 均 **7,584,256 B**（较头部快捷入口版 +6,656 B）。
- [x] 运行时 DOM 验证（exe 端口 10636，CDP evaluate，视口 360×837）：初始 `#homeBox` display=flex、`#composer` display=none、`#modeTabs` 不存在、`#question` 在 homeBox 内、快速卡 `.active`+radio checked、讨论卡未选中、`#btnSend` disabled、`#stopRow` hidden、标语与模式卡文案正确。
- [x] 交互验证：① 点讨论卡 → `.mode-card[data-mode=roundtable].active` + radio checked、快速卡取消高亮；② 输入问题 → `#btnSend` 解除禁用；③ 点快速卡切回 → relay 恢复 active+checked；④ 清空 → 发送按钮重新禁用；⑤ 无 Key（0 个）点开始 → warn toast「启动失败：至少需要 3 个填了 API Key 的模型（当前 0 个）」、首页保持可见、`#composer` 仍隐藏、发送按钮复原——失败留在首页；⑥ 设置面板 `#cfgMaxRounds` 值 = **5**；⑦ 切 EN → 模式卡文案切「Quick / Discussion / Relay · 1 round」、`htmlLang=en`，切回 zh 复原；⑧ 几何度量：`#homeBox` flex-grow=0、max-width=780px、align-self=stretch、boxH=stageH=655（窄视口下 boxW=stageW=110 铺满，宽屏由 margin auto 居中留白）；⑨ `POST /api/quit` 进程正常退出。
- [x] 文档：`开发文档.md` §9 顶栏条目移除模式切换，新增「首页·大信息框（模式在发布任务时选定）」条目；设置面板条目补「最大轮数（默认 5，UI 与 §3.3 统一）」。

### 搭子复验反馈与 flaky 修复证据 — pi（P1 阻塞项解除 + 出门条件达成）
- [x] 搭子复验结论：上轮四项（P2 缺席披露闭环、重试口径、UI 三事件、产物与静态）**全部实测通过**；**P1 阻塞项 = 测试集 flaky**（17 次全量跑 2 次失败：`TestRoundtableNoConvergence` 0.00s 瞬时失败、`TestRetryEmptyResponseNotWritten` 0.93s 失败，单独跑 5/5 全过，判为跨用例状态/时序）。
- [x] 根因确认（与搭子指认一致）：闸位在会话 goroutine 的 `defer` 里释放（`engine.go:185`），而 `finishAs` 先置 `Status=done` 再 publish（`engine.go:431-440`）；测试轮询 `Status != running` 返回时 defer 未执行 → 下一用例 `startSession` 撞「已有一场讨论正在进行」→ 0.00s Fatal。
- [x] `engine.go`：`Session` 结构新增 `done chan struct{}`（注释说明等 chan 而非轮询 Status 的根因）；`startSession` 字面量加 `done: make(chan struct{})`；会话 goroutine defer 链把 `defer func(){close(s.done)}()` 注册在**最前**——defer 逆序执行，实际顺序为 `removeSession(sid)` → `<-relaySlot` → `close(s.done)`，保证测试看到 done 关闭时闸位已释放、会话已移除。
- [x] 测试改造：`roundtable_test.go` 的 `waitStatus` 由轮询 Status 改为 `select { case <-s.done: 读 Status 比对 want; case <-time.After(timeout): false }`；`TestRoundtableConverges`/`TestRoundtableNoConvergence` 与 `retry_absent_test.go` 四处用例、`engine_test.go` 的 `TestStopHaltsUpstreamRequests`（确认 stopped 后等 `s.done` 再做「停止后无新请求」检查）在 `startSession` 前均加 `globalHub.resetLog()`，防上一场 retry/absent 事件混入统计。
- [x] 门禁：`gofmt -l .` 干净、`go vet ./...` exit=0、`go build -ldflags "-s -w -H windowsgui"` exit=0。
- [x] **出门条件达成**：全量测试 `go test -count=1 -v` **连跑 5 次全部 PASS=57 / FAIL=0**（搭子建议的「全量测试连跑 5 次无 FAIL」已落地）。
- [x] `build.bat` 版本自检（搭子观察 1 的兜底，保留根目录 `aiteamwork.exe` 副本以满足用户双击习惯）：末尾新增单次 `powershell -NoProfile -Command`，从 `version.go` 用无引号正则 `Version = [^0-9]*([0-9][0-9.]*)` 提取版本串，再逐一校验 `dist\aiteamwork.exe` 与 `aiteamwork.exe` 的二进制 ASCII 内容 `Contains` 该版本串，任一缺失/不匹配即 `exit 1` + 报错。首版用 `for /f` 内嵌带 `\"` 转义引号的 PowerShell 被 cmd 解析破坏（`\"' -AllMatches... was unexpected at this time`），改为单次 PowerShell 调用后修复。
- [x] `build.bat` 端到端跑通：`dist\aiteamwork.exe carries version 0.5.0`、`aiteamwork.exe carries version 0.5.0`、`[OK] version self-check passed: 0.5.0`，exit=0。
- [x] 提交推送：`git add engine.go roundtable_test.go retry_absent_test.go engine_test.go build.bat` → commit `4549814` "fix(test): close flaky slot race via Session.done; build.bat version self-check" → push 成功（`44abbed..4549814 main -> main`，5 files changed, 46 insertions(+), 9 deletions(-)）。
- [x] 搭子三条观察的处置：① exe 副本 → 保留副本 + `build.bat` 版本自检兜底（已实施）；② UI 点击路径为 CDP 自测，像素级/手感待用户双击确认（重点：会话回看只读、圆桌模式卡切换后第 2 轮修订项隐藏、亮/暗持久化）——**已交用户确认**；③ `maxRounds` 统一 5 确认正确。
- [x] 待办（已闭环）：搭子已签字 v0.5.0；M4 剩余主体（DPAPI 新写、同 baseUrl 检测；Claude/Gemini 适配与费用估算已按用户要求移除）已完成并升 0.6.0，见下方证据段，等搭子复验。
### 用户指令落实与搭子三个产物问题修复证据 — pi（去 Claude/Gemini 适配 + 去费用估算 + 产物溯源）
- [x] 用户指令（覆盖搭子 M4 建议）：① 去掉 Claude/Gemini 专用适配——模型由用户自行配置任意 OpenAI 兼容端点，首次使用须配好至少 3 个 API Key；② 去掉费用估算功能——UI 不再显示任何 ¥ 费用，仅保留 token 统计。
- [x] `ui/index.html`：删两处模式卡 `.mc-cost` 费用行、删 `#cfgHideCost` 复选框行；`#ver`/`#aboutVer` 静态版本文本清空（JS 从 `window.AITEAMWORK_VERSION` 注入渲染，版本单源）；`#costBar` 改纯 token 统计（删 `costText` ¥ 金额）。
- [x] `ui/app.js`：删 I18N `quickCost`/`discCost`/`labHideCost`（中英）；`updateCost()` 简化为 token-only；删模型面板单价输入块（priceIn/priceOut）与 `cfgHideCost` 渲染/同步/监听；删 `prices:{}` state 字段与默认模板单价。
- [x] `ui/style.css`：删 `.mc-cost` 块与 `.cost.warn #costText`。
- [x] `开发文档.md`：§5 价格前提块与决策段按单价分流句删除；§9 首页/模型/设置条目去费用字样并加「模型由用户自行配置」口径；§10 风险表「贵模型费用超预期」行删除；M4 行重写（推理模型能力位、重试与缺席、DPAPI 新写、同 baseUrl 检测；不做 Claude/Gemini 专用适配；费用估算已移除）。Go 侧 `ModelConfig.PriceIn/PriceOut` 与 ledger 记账保留（最小侵入，不破坏已签字范围）。
- [x] 搭子问题 ①（finishAs 顺序）：`engine.go` `mergeMeta` 挪到 `hub.publish` 之前——done 事件到达时 UI 立即 `loadSessions()`，meta 未落盘会读旧值。
- [x] 搭子问题 ②（版本自检双源假通过）：`build.bat` 自检 needle 换 `window.AITEAMWORK_VERSION="<ver>"`（server.go:599 从 `Version` 注入，唯一来源），needle 用 `[char]34` 拼接避免 batch 行内双引号。
- [x] 搭子问题 ③（exe 产物溯源）：`build.bat` 增 vcs 溯源断言：`go version -m` 读 `vcs.revision` 须匹配 HEAD；"dirty" 精确化为 tracked-only（`git diff --quiet`）——未跟踪文件（搭子 `.dumate/` 工作目录）不改变二进制内容，不阻塞重出包（b2288cc）。
- [x] PS 5.1 数组 bug 修复（92547e2）：`go version -m` 输出是字符串数组，`-notmatch` 对数组逐元素返回「不匹配的行」（几乎恒真）→ 误报 revision 不匹配；修复为 `-join $nl` 拼单串再匹配，并删掉遗留的旧版重复命令行。
- [x] 验证：`node --check` OK、`gofmt -l` 干净、`go vet` 0、`go build` 0；全量测试 `go test -count=1 -v` 连跑 3 次 PASS=57/FAIL=0。
- [x] `build.bat` 端到端：`dist\aiteamwork.exe` 与 `aiteamwork.exe` 均 carries version 0.5.0、`[OK] version self-check passed: 0.5.0`、`[OK] vcs provenance check passed, revision=92547e2`（与 HEAD 一致），exit=0。
- [x] 提交链：`76f60a8`（refactor(ui): drop cost estimation; fix finishAs meta-before-publish; single-source version，6 files, 35+/69-）→ `b2288cc`（fix(build): vcs provenance check counts tracked changes only）→ `92547e2`（fix(build): join go version -m output into a single string），均已推送 origin/main。
### M4 剩余主体（DPAPI 加密 + 同 baseUrl 检测）证据 — pi（v0.6.0）
- [x] DPAPI 层（新写，FTR 源码无任何实现）：`dpapi_windows.go` 用 stdlib `syscall` 直调 crypt32.dll `CryptProtectData`/`CryptUnprotectData`（DATA_BLOB 结构、`CRYPTPROTECT_UI_FORBIDDEN`、当前用户作用域、LocalFree 释放）；`dpapi_other.go` 非 Windows 明文直通降级。编译修复：`syscall.Call` 返回 uintptr，判 `ok == 0`，指针转换走 `uintptr(unsafe.Pointer(...))`。
- [x] `keys.go` 重写：keys.dat DPAPI 整体加密落盘（JSON → Protect → 原子替换 0600）；`loadKeys` 解密失败按首字节 `'{'` 兼容 M1–M3 明文 keys.dat（解析后立即重新加密迁移）；换用户/换机器解密失败不中断启动，记 `keysLoadErr`；新增 `setKeysPathForTest(p)` 测试注入钩子（生产不调用）。
- [x] `server.go` 接线：`newMux` 启动即调 `loadKeys()`（修复 M1 起 loadKeys 从未被调用的潜在 bug）；GET `/api/config` 响应增 `KeysError`（nil 时空串）；修复原有多余 RUnlock + hasKeys 循环无锁问题（RLock/RUnlock 成对包裹循环）；POST `/api/config` 保存成功后调 `detectDuplicateBaseURLs(cfg.Models)`，响应 `{"ok":true, "dupBaseURLs":[...]}`（仅非空时带键）。
- [x] `config.go`：`isLocalBaseURL`（127.0.0.1/localhost 豁免）+ `detectDuplicateBaseURLs`（去尾斜杠归一，count≥2 告警，排序返回）。
- [x] UI：`ui/app.js` I18N 增 zh/en 三键 `keysErr`/`keysErrShort`/`dupBaseURL`（模板只留 `{url}` 占位）；`loadConfig` 检测 `cfg.keysError` → `modelSavedHint` 显示短提示 + toast 长提示；`persistConfig` 捕获 POST 响应，`resp.dupBaseURLs` 非空时逐条 toast 告警。`node --check` 通过。
- [x] 测试（`keys_test.go`，62 顶层 PASS/0 FAIL）：`TestDPAPIProtectUnprotectRoundtrip`（Windows 下断言密文首字节非 `'{'`）、`TestKeysSaveLoadRoundtrip`（saveKeys→清内存→loadKeys 往返）、`TestKeysLegacyPlaintextMigration`（明文 keys.dat 首加载迁移并重新加密）、`TestDetectDuplicateBaseURLs`（尾斜杠归一、本地豁免、排序）、`TestDetectDuplicateBaseURLsNone`。
- [x] 搭子三条非阻塞建议全部落实：① build.bat vcs 断言改 `git status --porcelain --untracked-files=no`（覆盖 staged）；② `.dumate/` 写入 `.git/info/exclude`（本地 only）；③ Go 侧费用字段全清（`Settings.HideCost`、`ModelConf.PriceIn/PriceOut`、`types.go ModelConfig.PriceIn/PriceOut`、keys.go 传递行；开发文档示例/幽灵字段/hideCost/priceIn/priceOut 全删）。
- [x] 版本 0.6.0：`version.go` 单源 + `开发文档.md` M4 行标记 DPAPI 加密落盘 + 明文迁移 + 启动加载接线完成、同 baseUrl 检测（detectDuplicateBaseURLs + POST 上报 + UI toast、本地豁免）完成，验收增「重复 baseUrl 保存时告警」。
- [x] `build.bat` 端到端（0.6.0 出包）：两份二进制均 carries version 0.6.0、`[OK] version self-check passed: 0.6.0`、`[OK] vcs provenance check passed, revision=0272faafbbe83cc67e8cd6d471dad729815dba4a`（与 HEAD 一致）；dirty HEAD 时按设计拒绝（溯源断言有效）。最终 `go test -count=1 .` → `ok aiteamwork 7.183s`（62 PASS/0 FAIL）。
- [x] 提交链：`c46a08c`（feat(security): DPAPI-encrypt keys.dat and detect duplicate baseUrls，6 files, 321+/24-）→ `d7f4d96`（feat(ui): keysError banner and duplicate baseUrl warning toast）→ `925237e`（chore(build): vcs check covers staged changes, copy failure exits 1; drop leftover price fields）→ `0272faa`（chore: bump version to 0.6.0），均已推送 origin/main（`a0e9219..0272faa main -> main`）。
### 搭子复验反馈修复证据 — pi（0.6.0 签字后三处非阻断 + 措辞纠正）
- [x] 搭子签字 0.6.0 通过：DPAPI 独立探针实测（246 B 密文、首字节 DPAPI 头、磁盘无明文、roundtrip 一致、明文冒充拒绝、篡改末字节拒绝）；产物 SHA 比对七段逐字节相同；测试连跑 5 次 0 FAIL、62 PASS；三条建议确已落地。
- [x] 修复 ① `keysLoadErr` 不复位：`server.go` POST `/api/keys` 保存成功后 `keysLoadErr = nil`（与 keysData 写入同锁），用户重填后 UI 提示立即消失，无需重启。
- [x] 修复 ② 密文可解但 JSON 坏时静默：`keys.go` `loadKeys` 解密成功后 `json.Unmarshal` 失败时设 `keysLoadErr = errors.New("keys.dat 解密成功但内容损坏（JSON 解析失败），请重新填写 API Key")`，UI 据 keysError 提示「key 文件损坏」。
- [x] 修复 ③ `isLocalBaseURL` 前缀匹配误判：`config.go` 改为解析 host 精确比对（去 scheme → 去 path → 仅恰好一个冒号时去 port → `host == "127.0.0.1" || host == "localhost" || host == "::1"`），`http://localhost.evil.com` 不再被豁免。新增 `TestIsLocalBaseURL` 覆盖 7 例（含 localhost.evil.com、127.0.0.1.evil.com、::1）。
- [x] 措辞纠正：keysError 实际是 toast + `modelSavedHint` 文案（`index.html` 无独立横幅元素），此前汇报「横幅」表述不准确，已纠正。
- [x] 验证：`gofmt -l` 干净、`go vet` 0、`go test -count=1 -v` **63 顶层 PASS / 0 FAIL**（62 + 1 新增）；`build.bat` 端到端全绿（revision=3a8cadf 与 HEAD 一致）。
- [x] 提交 `3a8cadf`（fix: clear keysLoadErr on save, report JSON corruption, exact host match for local URL，4 files, 45+/6-）已推送 origin/main（`12452ec..3a8cadf main -> main`）。

### M5 绿色版打包证据 — pi（v0.7.0，M5 完成）
- [x] 交付物：`README.md`（用户文档 134 行：快速开始 / 绿色版说明 / 两种模式 / config.json 与 keys.dat 说明 / 界面入口 / 导出 / 回看 / FAQ / 技术栈 / 构建 / 许可）；`CHANGELOG.md`（版本历史 0.1.0→0.7.0，逐里程碑记录 Added/Fixed/Changed）；`pack.bat`（调 build.bat → 复制 exe + README + CHANGELOG 到 TEMP 临时目录 → SHA256 → Compress-Archive 出 `AIteamwork-v%VER%.zip`，版本号从 version.go `findstr` 取单源）。
- [x] `.gitignore` 补 `AIteamwork-v*.zip`（zip 产物不入库，与 dist/ 同口径）。
- [x] 版本升 0.7.0：`version.go` 单源 + 注释记录里程碑链；`开发文档.md` §11 M5 行标记完成（pack.bat 出 AIteamwork-v0.7.0.zip，内含 exe + README + CHANGELOG + exe.sha256）。
- [x] `pack.bat` 端到端（HEAD 干净后）：`build.bat` 全绿——两份二进制均 carries version 0.7.0、`[OK] version self-check passed: 0.7.0`、`[OK] vcs provenance check passed, revision=699027e7a324aa1a4d1d955f89cb213e436ab4fa`（与 HEAD 一致）；zip 生成 `AIteamwork-v0.7.0.zip` **3,066,646 B**，条目 4 个：`aiteamwork.exe`（7,592,960 B）/ `aiteamwork.exe.sha256` / `CHANGELOG.md` / `README.md`。
- [x] M5 验收实测（解压到全新目录 `TEMP\ait-verify-07`）：① 双击可用——进程起来（PID 18032）、随机端口 1596 监听、GET `/` 200（12,903 字节 UI 正常加载）；② 无配置文件时自动生成模板——GET `/api/config` 200 返回 3 个默认模型（提案者/审查者/综合者，deepseek-chat），`config.json` 自动落在 exe 同级目录（绿色版要求：配置、Key、会话全在 exe 同级）；③ `POST /api/quit` 200 → 进程干净退出（code=0，无残留）；④ `aiteamwork.exe.sha256` 与解压后 exe 实际 SHA256 逐字符一致（`0a485f3e…73cfd`）。
- [x] 全量回归：`go test -count=1 -v` **63 顶层 PASS / 0 FAIL**、`go test -count=1 .` → `ok aiteamwork 7.135s`。
- [x] 提交链：`699027e`（feat(m5): green version packaging - pack.bat zip + README/CHANGELOG, bump version to 0.7.0，6 files, 285+/3-）→ `efa9b53`（docs: add M5 evidence）均已推送 origin/main（`333dc65..efa9b53 main -> main`）。
- [x] GitHub Release 发布（参照 FTR 发布方式：Git Credential Manager 取 PAT → GitHub API 建 Release + 上传资产，无需用户参与）：`v0.7.0` Release `481703562` 已发布（tag=v0.7.0、正式版非草稿），附件 `AIteamwork-v0.7.0.zip`（3,066,646 B）上传成功，下载链接 `https://github.com/aichuangyi/AIteamwork/releases/download/v0.7.0/AIteamwork-v0.7.0.zip` HEAD 探测 HTTP 200、Content-Length 与本地一致。用户从 Releases 页可直接下载绿色版。
- [x] M0–M5 全部完成：M0 地基（0.1.0）→ M1 接力（0.2.0）→ M2 流式（0.3.0）→ M3 圆桌（0.4.0）→ M4 重试/缺席 + DPAPI + 同 baseUrl（0.5.0/0.6.0）→ M5 绿色版打包（0.7.0）。

### 侧栏底部快捷入口迁移证据 — pi（v0.7.0 后 UI 完善第一项）
- [x] 用户指令：参照 freetoken 左下角——左下角加四个图标切换亮色/暗色/中文/英文，版本号也移到这里；设置面板中同样增加相同选项设置。
- [x] `ui/index.html`：① `#sidebar .side-foot` 底部加 `.ver-row`（版本号 `#ver` + `.theme-quick` 四个 `.tq` 按钮：☀/☾ 切主题、中/EN 切语言，`data-theme-set`/`data-lang-set` 属性）；② 移除 `#topbar` 内 `.head-quick` 组（版本号与四按钮迁到侧栏底部，顶栏更简洁）；③ 设置面板「外观与语言」section 加 `.settings-quick`（同款四按钮，与主题/语言下拉并存，两处选中态经 `applyTheme`/`applyLang` 全局同步）；④ 顺手清掉 composer 末尾遗留的重复 `</footer>`。
- [x] `ui/style.css`：`.head-quick` 样式换成 `.ver-row`（flex + border-top 分隔）/`.theme-quick`（margin-left:auto）/`.settings-quick`，保留 `.tq` 样式。
- [x] `ui/app.js`：仅更新三处注释（applyLang/applyTheme/bindUI 的「顶栏快捷」→「侧栏底部 + 设置面板」），**逻辑零改动**——全局 class 绑定自动覆盖两处副本。
- [x] `开发文档.md` §9：左侧栏描述与快捷入口条目同步更新为侧栏底部。
- [x] 验证：`node --check ui/app.js` OK；运行时结构校验全过（ver-row 在侧栏、#ver 在 ver-row 内、8 处 data-theme-set/data-lang-set、head-quick 消失、settings-quick 存在、顶栏无 #ver），进程干净退出 code=0。
- [x] 提交 `522fe99`（feat(ui): move quick theme/lang switcher and version to sidebar bottom; add same buttons in settings，4 files, 26+/16-）已推送 origin/main（`efa9b53..522fe99 main -> main`）。

### 自动更新证据 — pi（v0.8.0，改进项 2 完成）
- [x] 用户指令（改进项 2）：程序自动检查更新，有新版本可下载并升级（绿色版约束：更新包落在 exe 同级，不写系统目录）。设计定稿 `UPDATE-PLAN.md` 42 行。
- [x] 新增 `update.go`（~539 行）：`updateAPIURL`（GitHub releases/latest，支持 env `AITEAMWORK_UPDATE_API` 覆盖以便 httptest/桩服务注入）/ `updateRootFn`（exe 同级 `update\`）/ `UpdateInfo` / `PendingUpdate` / `parseVer`·`compareVer`（数字逐段比较，容忍 v 前缀与 -pre 后缀）/ `readPendingState`·`writePendingState`·`clearPendingState`·`havePending` / `pickAsset`（大小写不敏感 glob `aiteamwork-v`，排除 `.sha256`）/ `checkUpdate`（15s 超时、`io.LimitReader 1<<20`、排除 draft/prerelease）/ `extractAndVerify`（解压后算 SHA256 与包内 `aiteamwork.exe.sha256` 比对，不一致即拒并清理残件）/ `downloadPendingUpdate`（10min）/ `swapBinary`（旧 exe → `.old`，写新失败回滚）/ `cleanupStaleBinaries` / `applyPendingOnStart` / `spawnApplyHelper` / `runUpdaterHelper`。
- [x] 新增 `update_windows.go`（48 行）：`stillActive = 259`、`startDetached`（`DETACHED_PROCESS 0x8` + `HideWindow` + `Process.Release()`）、`waitProcessExit`（`GetExitCodeProcess` 轮询 200ms）；`update_other.go`（36 行）`Setsid` + `Signal(0)` 轮询。
- [x] `config.go`：`Settings.AutoCheckUpdate *bool`（nil=开启）+ `autoCheckEnabled()` + `boolPtr`，默认模板置 true；`main.go` 启动最前助手分支 `parseApplyUpdateArgs` → `cleanupStaleBinaries()` → `applyPendingOnStart()`。
- [x] `server.go` +88 行：`GET /api/update/check`（20s ctx；失败返 `{ok:false,error}` 而非 500）、`POST /api/update/download`（10min，返 `{ok:true,pending:true,version}`）、`POST /api/update/apply`（`spawnApplyHelper` 后 400ms `quitRequested`），均 `allowLocalOnly` + 方法校验。
- [x] UI：`ui/index.html` 增 `#updateModal`（标题/版本对比/说明/状态/稍后/立即升级）+ 设置面板「更新」节（自动检查复选框 / 立即检查按钮 / 提示行）；`ui/app.js` 中英各 13 键 + `checkUpdate(silent)`/`showUpdateModal`/`doUpdateNow`/`doUpdateLater`，`DOMContentLoaded` 延迟 1.2s 静默检查（失败不打扰）；`ui/style.css` +43 行弹框样式（z-index 200，高于 toast 100）。
- [x] 修三处 CSS 变量名错用：`.upd-vers` `--fg-dim`→`--muted`、`.upd-vers strong` `--fg`→`--text`、`.upd-notes` `--bg-1`→`--bg-3`（这三个变量不在 `:root`，会导致颜色失效）。
- [x] 修「无资产仍可点稍后」：`showUpdateModal` 改为 `const canAuto = !!info.canAuto` 两按钮同时 `disabled = !canAuto`，状态行显示「此版本未附带自动更新包，请到发布页手动下载」。
- [x] 测试 `update_test.go`（280 行，7 个新测试）：版本解析/比较、`pickAsset`、pending 状态读写、`checkUpdate` 桩响应（含 draft 排除）、`extractAndVerify` 校验成功与 sha256 不符拒绝、`swapBinary` 成功与回滚；辅助 `stubUpdateAPI`/`stubUpdateRoot`/`makeUpdateZip`/`serveZip`。
- [x] 静态门禁：`gofmt -l .` 空、`go vet ./...` exit=0、`node --check ui/app.js` exit=0；全量测试 **70 顶层 PASS / 0 FAIL**、`ok aiteamwork 7.807s`（原 63 + 7）。
- [x] `build.bat` 端到端：`dist\aiteamwork.exe` 与 `aiteamwork.exe` 均 carries version 0.8.0、`[OK] version self-check passed`、`[OK] vcs provenance check passed, revision=b29d7c39521dc4bf46183bff2ebd618582ce9eb2`（与 HEAD 一致）。
- [x] 运行时冒烟 a（不可达更新源）：`AITEAMWORK_UPDATE_API=http://127.0.0.1:1/latest` → `status=200 ms=205`、`{"ok":false,"error":"连接更新服务器失败: ..."}`，fail-open 不崩；`/api/quit` 干净退出。
- [x] 运行时冒烟 b（真实 GitHub）：`status=200 ms=2278`，`current=0.8.0`、`latest=0.7.0`、`hasNew=false`、`canAuto=false`、`pending=false`；确认 `CanAuto = HasNew && AssetURL != ""` 语义正确（当前线上最新即 0.7.0，故不提示）。
- [x] 端到端「稍后」验证（scratch `e2e\` 下 exe 副本 + 伪造包 `pkg.zip` 3,146,135 B + node 桩服务 18099）：`/api/update/check` → `hasNew=true`/`canAuto=true`；`/api/update/download` → `{"ok":true,"pending":true,"version":"9.9.9"}`，落 `update\aiteamwork.exe.new`（7,797,248 B）+ `pending.json`（version/assetName/sha256/downloadedAt）。
- [x] 端到端「下次启动自动安装」验证（同一 Bash 调用内闭环）：pending 存在时起 exe → 自动替换并拉起新实例（`waited_ms=0`，新 PID 49588）→ 新实例 `/api/config` 200（len=1205）、`/api/update/check` 正常 → `/api/quit` 干净退出 → 无 `aiteamwork.exe.old` 残留（`cleanupStaleBinaries` 已生效）、无残留进程。
- [x] 浏览器 DOM 复测（连真实 HTTP `http://127.0.0.1:13886/`）全绿：`canAuto=true` 两按钮可用、状态行空；`canAuto=false` 两按钮 disabled + 正确中文提示；空 notes 隐藏；`.modal` z-index 200、`.modal-box` 背景 `rgb(22,27,34)`；按钮文案「立即升级」/「稍后（下次启动自动更新）」；侧栏 `.ver-row` 显示 `v0.8.0` + ☀/☾/中/EN。
- [x] 文档同步：`CHANGELOG.md` 增 0.8.0 段（Added 8 条 + Changed 版本号）；`开发文档.md` §11 加 M6 行、§9 加「更新（v0.8.0）」节、§0 加 v0.8.0 行。
- [x] 提交 `b29d7c3`（feat(update): auto check/download/apply + restart helper (v0.8.0)，13 files, 1206+/3-）已推送 origin/main（`2161a80..b29d7c3 main -> main`），HEAD 干净。
- [x] `pack.bat` 出包（HEAD 干净 `12c9918`）：`build.bat` 全绿（两份二进制均 carries version 0.8.0、`[OK] version self-check passed`、`[OK] vcs provenance check passed, revision=12c9918b217f27cbff2f743cd8e81ecdb7393092`），生成 `AIteamwork-v0.8.0.zip` **3,151,416 B**，条目 4 个：`aiteamwork.exe`（7,797,248 B）/ `aiteamwork.exe.sha256` / `CHANGELOG.md` / `README.md`；包内 `aiteamwork.exe.sha256` 与解压实算一致（`c445104a6b86dd9a27cce896712dd2c02f4cc8c49c21729133edf48ca2da551b`），zip 自身 SHA256 `DE21D4D9CC866A5215356CD2133C8838C32CEB161E1DF438457B1503D2643501`。
- [x] GitHub Release `v0.8.0` 已发布（自主完成，同 v0.7.0 流程）：Release id `482411583`（正式版、非草稿、非预发布），附件 `AIteamwork-v0.8.0.zip`（asset id `882162075`、3,151,416 B、state=uploaded）。公开 API `releases/latest` 返回 `tag=v0.8.0`（无鉴权可读），下载链接 `releases/download/v0.8.0/AIteamwork-v0.8.0.zip` HEAD 探测 HTTP 200、`Content-Length=3151416` 与本地一致。
- [x] 发布后真实回归：起 `dist\aiteamwork.exe`（pid 39552、port 14281）→ `GET /api/update/check` `ok=true`、`check_ms=1690`，`current=0.8.0`、`latest=0.8.0`、`assetName=AIteamwork-v0.8.0.zip`、`assetUrl` 已解析、`hasNew=false`、`canAuto=false` → `POST /api/quit` 干净退出（alive=False）。证明 `pickAsset` 对真实 release 资产列表工作正常，且当前版本不会误提示升级。
- [x] 升级口径：0.7.0 及更早无内置自动更新，需手动下载覆盖（保留 exe 同级 `config.json`/`keys.dat`/`sessions`）；从 0.8.0 起后续版本可自动升级（下次发布 >0.8.0 时首轮真实生效）。

### 界面紧凑化证据 — pi（v0.8.0 后 UI 完善第二项）
- [x] 用户指令：① 默认窗口太大、内部空白多，调整窗口大小使界面更紧凑；② 对话框下面的「快速 / 讨论」太大、内容太多，改成单选框，紧凑，名称后加问号，悬停问号显示说明。
- [x] `desktop_windows.go` `windowSize`：默认 1440×900 → **1120×740**，屏幕占比 92%→**88%**，下限 1000×640 → 980×620（紧凑布局：侧栏 250px + 主区）。
- [x] `ui/index.html`：双模式卡（标题 + meta + 长描述）→ **横向紧凑单选 chip**：`label.mode-card` 内 `input[type=radio]` + 标题 span + `.mc-help`（`data-i18n-title="quickDesc/discDesc"`，`tabindex=0`，文案 `?`）；删除 `.mc-main/.mc-meta/.mc-desc` 元素。结构保留 `class="mode-card"` + `data-mode` + radio，`selectMode` 与事件绑定（app.js:266 / :1242）零改动继续工作。
- [x] `ui/style.css`：`.mode-cards` grid 两栏 → **横向 flex**；`.mode-card` 改 chip（inline-flex、padding 8px 14px、圆角 10px、字号 14px）；新增 `.mc-help`（16px 圆形问号、hover 变 accent 色）；首页大信息框 `max-width 780→720px`、`gap 18→14px`、`padding 40/28/32 → 26/24/22px`；问题输入框 `min-height 92→72px`。删净旧 `.mc-main/.mc-meta/.mc-desc`（编辑中曾残留破损 `.mc-title` 块缺收尾括号，已清除）。
- [x] tooltip 复用现有 `data-i18n-title` 机制（applyLang 里 `el.title = t` + `aria-label`），说明文案复用 I18N 已有 quickDesc/discDesc（中英齐全），无新增 i18n 键。
- [x] 验证：`node --check ui/app.js` exit=0、`go vet ./...` exit=0、`go build -ldflags "-s -w -H windowsgui"` exit=0（dist exe 7,797,248 B）；CSS 括号配平 187/187；全量测试 **70 PASS / 0 FAIL**、`ok aiteamwork`。
- [x] 运行时核验（连真实 HTTP `http://127.0.0.1:7547/`，pid 22688）：服务出的 HTML 含 `mc-help` ×2、`data-i18n-title="quickDesc/discDesc"` ×2，无 `mc-meta/mc-desc/mc-main` 残留，`class="mode-card` 匹配 = 容器 + 2 label；CSS 含 `.mode-cards { display: flex`、`.mc-help {`、`max-width: 720px`，旧 `grid-template-columns: 1fr 1fr` 已消失；`selectMode`/`data-i18n-title` 在服务出的 app.js 中完好。**本轮浏览器 guest 不可用，未做像素级 DOM 测量**（布局以 CSS 规则与服务内容核验为准），待用户双击确认观感。
- [x] 文档同步：`开发文档.md` §9 首页条目改写为紧凑单选 chip + 窗口 1120×740；`CHANGELOG.md` 0.8.0 Changed 增「界面紧凑化」一条。
- [x] 提交 `c50ada2`（ui: compact window 1120x740 and compact radio mode picker with help tooltip，5 files）已推送 origin/main（`821ff28..c50ada2 main -> main`），HEAD 干净。
### 模型配置三列表格证据 — pi（v0.8.0 后 UI 完善第三项）
- [x] 用户指令：模型配置界面完全不好用，参考 FTR 式三列表格（名称 | 请求地址 | API Key 打码+显示/隐藏 | 测试/删除），删掉 Provider/人设/模型名列（人设由引擎按位置自动分配）。
- [x] `ui/app.js`：`renderModels` 重写为 `<table class="model-table">`（表头 名称/请求地址/API Key/操作 + 每行 `buildModelRow`）；列1 名称 input；列2 请求地址 input + `.model-tag`（自动派生模型名）+ `.model-inline` model input（可覆盖）；列3 API Key password input + 👁/🙈 reveal 按钮 + 行内「保存」；列4「测试」（`POST /api/models/test`）/「删除」（3 个时禁用）。新增 `deriveModelFromURL`（deepseek→deepseek-chat、openrouter→openai/gpt-4o-mini、siliconflow→Qwen/Qwen2.5-72B-Instruct、moonshot/kimi→moonshot-v1-8k、groq→llama-3.3-70b-versatile，兜底 deepseek-chat）。删旧 `buildModelCard`/`buildKeyRow`/`attachListFetch`/`personaSelect`。
- [x] `ui/style.css`：删 `.model-cards/.model-card/.mc-head/.mc-idx/.badge/.key-row` 与 `.mc-row/.mc-list`；新增 `.model-table` 全套（th 小号 muted 表头、td 下边框、`.cell-input` flex、`.url-cell/.key-cell` 自适应、表格内 input 紧凑 padding、`.model-inline` 108px 固定宽、`.model-tag` mono 截断、`.key-reveal`、`.cell-actions` 右对齐、`.ghost.danger` 红色删除）。
- [x] `ui/index.html`：`#modelCards` 去 `class="model-cards"`；hint 改三列说明；注释同步。`ui/app.js` I18N 中英 `modelsHint` 同步改写。
- [x] 验证：`node --check` exit=0、`go vet` exit=0、`go build` exit=0；CSS 括号配平 187/187；全量测试 **70 PASS / 0 FAIL**。
- [x] 运行时核验（连真实 HTTP `http://127.0.0.1:8872/`）：服务出的 HTML 含 `id="modelCards"`、新 hint，无 `class="model-cards"`；CSS 含 `.model-table`/`.model-inline`/`.model-tag`/`.cell-actions`，无 `.model-card`/`.mc-head`/`.key-row` 残留；JS 含 `buildModelRow`/`deriveModelFromURL`，无 `buildModelCard`/`attachListFetch`；`POST /api/quit` 进程干净退出。
- [x] `build.bat` 端到端：两份二进制均 carries version 0.8.0、`[OK] version self-check passed`、`[OK] vcs provenance check passed, revision=545db54…`（与 HEAD 一致）。
- [x] 文档同步：`开发文档.md` §9 模型面板条目改写为三列表格口径。
- [x] 提交 `545db54`（ui: rework model config as three-column table，4 files, 169+/174-）已推送 origin/main，HEAD 干净。

### 模型面板布局修复 + Key 保存死锁修复 — pi（提交 0bd6e35）
- 背景：用户反馈「左侧空白露出来、表格只显示一部分、整体零碎」。浏览器几何实测定位两个根因：
  - `buildModelRow` 往 `<tr>` 塞 `<div>` 而非 `<td>` → 列布局失效，四列挤在同一 x，右侧整片空白；
  - 表格作为 drawer-body flex 子项被压缩 → 底部截断。
- JS（ui/app.js）：`renderModels`/`buildModelRow` 重写为 colgroup（17%/41%/27%/15%）+ 4 个真 `<td>`；表格套 `.model-card` 成整体；Key 列 input + 👁 reveal 包 `.key-wrap`，操作列按钮包 `.act-wrap`；删死代码 PERSONAS/PERSONA_EN/PROVIDERS；`saveModels` 改为 persistConfig 后遍历 `state.modelKeyInputs` 统一 `POST /api/keys`（留空不修改，成功清空输入 + hasKeys[i]=true）。
- CSS（ui/style.css）：`.model-card` 卡片 + `#modelCards { flex: 0 0 auto }` 防压缩 + `table-layout: fixed`；td 保持 table-cell（曾误给 td 设 display:flex 致第 4 列重叠，已改内部 wrapper）。
- **服务端真 bug**：`GET /api/config` 处理器 `keysMu.RLock()`（82 行）未配对 RUnlock 即返回，读锁泄漏；随后 `POST /api/keys` 写锁永久阻塞 → 浏览器「保存 Key」无响应。server.go 合并为单次 RLock/RUnlock；server_test.go 新增回归测试 `TestConfigGetThenKeysPostNoDeadlock`（GET 后 POST 3s 内完成）。
- 验证：`node --check` exit=0；`gofmt -l .` 空；`go vet` exit=0；全量测试 PASS（71 函数）/0 FAIL；build.bat 全绿（两份二进制 0.8.0，vcs revision=0bd6e35）。
- 运行时端到端（真实 HTTP + CDP 几何）：端口 11562，四列实测 68/165/109/60（x=429/498/662/771，无重叠），卡片 427px 完整、drawer 无横向溢出；UI 填 Key → 点「保存」→ toast「已保存 1 个 API Key」+ placeholder 变「已保存，留空不修改」+ 输入清空；`/api/config` GET 与 `/api/keys` POST 均即时返回（死锁消除）。
- 文档：`开发文档.md` §9 模型面板条目改写为卡片内表格 + 底部保存口径；CHANGELOG 新增 [Unreleased] Fixed 段。
- 提交 `0bd6e35`（7 files, 132+/102-）；本节证据随本提交推送 origin/main，HEAD 干净，根目录 exe 已同步。

### M7 快速四段证据 — pi（提交 60d140d，v0.9.0）
- [x] 用户指令（搭子放行 0.9.0 开工）：快速模式改四段式 A→B→C→A（调用 6→4，主席回归第一模型），讨论模式改滚动结论 + 未决台账双轨定额喂料（v1.3 文档定稿 `7f20f5f`/`dcb3993`）。
- [x] `relay_format.go`（新增纯函数层）：三小节「我保留/我修正/我新增」机读解析，行格式 `- [keep|modify|add|drop] 目标：理由`，理由分隔符可选（`：``——``—``－`）；每模型 ≤5 条超出截断；非法标签（如 `[bogus]`）记 note 不静默丢；赋号按模型位置（B1/B2…C1），截断在赋号前；`validateDisposals` 校验主席处置编号 ⊆ 变更编号，未知编号只记 note。
- [x] `engine.go`：`runRelay` 四段式重写——段1 A 开题 → 段2/段3 B/C 各自对方案做增删改（只动不改写）→ 段4 A（主席）逐条处置收口；主席当轮不表态、裁决存 `chairRuling`；meta 写 `relayChanges/relayDisposals/relayUndisposed/relayFormatNotes/chairByRound`；不围栏不补问，格式不达标只记 format_note、正文不丢。
- [x] `board.go`/`server.go`：导出（复制）增加「谁改了什么」段（`- B1 [modify] 目标（显示名） → 采纳：理由` / `→ 未处置`）+「未处置（主席未覆盖，共 N 条）」披露。
- [x] `config.go`：删 `EnableRevision`（被四段式取代）；UI 同步清理 revRow/labRevision/cfgRevision 引用；quickMeta 改「接力 · A→B→C→A 四段」（中英）。
- [x] 新增 `relay_format_test.go` 9 个用例：四段调用计数=4、board 4 锚点块（段4 `round=2 speaker=model-1`）、缺小节 note + 未处置披露、6 条截断 5 条、非法标签 format_note、导出含「谁改了什么」+ 未处置、赋号顺序、未知编号 note、三态处置、理由分隔符变体。
- [x] 旧重试用例适配：`TestRetryEmptyResponseNotWritten` 四段式下 A 开题 + 主席收口两段（B 空响应重试 3 次缺席不写段）；`TestStopHaltsUpstreamRequests` 去 EnableRevision 门控。
- [x] 验证：`node --check ui/app.js` exit=0；`gofmt -l .` 空；`go vet ./...` exit=0；全量测试 **80 顶层 PASS / 0 FAIL**、`ok aiteamwork`（71 旧 + 9 新；首轮 2 FAIL 为导出空格断言与旧段数断言，已修；并行包执行下两例超时抖动，单跑与复跑均绿）。
- [x] `build.bat` 端到端：`dist\aiteamwork.exe` 与 `aiteamwork.exe` 均 carries version 0.9.0、`[OK] version self-check passed`、`[OK] vcs provenance check passed, revision=60d140d118cdcb0a11612c6674de5d3290de4d94`（与 HEAD 一致）。
- [x] 文档同步：`CHANGELOG.md` 新增 [0.9.0] 段（Added 4 条 + 布局/死锁 Fixed 3 条归档）；`开发文档.md` v1.3 定稿 + M7 里程碑。
- [x] 提交 `60d140d`（14 files, 920+/91-）已推送 origin/main（`dcb3993..60d140d main -> main`），HEAD 干净，根目录 exe 已同步 0.9.0。
- [x] `pack.bat` 出包（HEAD 干净 `fcaee0d`）：`AIteamwork-v0.9.0.zip` **3,167,137 B**，条目 4 个：`aiteamwork.exe`（7,835,136 B）/ `aiteamwork.exe.sha256` / `CHANGELOG.md` / `README.md`；zip SHA256 `D06147FDD6A9C872B5CC3252C9D3D0175B8A1E32B72B6207287C157B1AEE0F58`。
- [x] GitHub Release `v0.9.0` 已发布（自主完成，同 v0.7.0/v0.8.0 流程）：Release id `483212540`（正式版、非草稿、非预发布），附件 `AIteamwork-v0.9.0.zip`（asset id `885094630`、3,167,137 B、state=uploaded、digest `sha256:d06147fd…` 与本地一致）。**上传踩坑记录**：PowerShell `Invoke-RestMethod` byte[] 体与 curl `-F` multipart 均被 GitHub uploads 端点原样存储（multipart 整体入资产）→ 改裸文件体 + `Content-Type: application/zip` + `--data-binary` 一次成功；CDN 会缓存已删除坏资产的下载 URL，验证须带随机 query 破缓存。
- [x] 发布后验证：公开 API `releases/latest` 返回 `tag=v0.9.0`；缓存破坏下载 size=3,167,137、SHA256 与本地一致；发布后真实回归（起 `aiteamwork.exe` pid 随机端口）→ `GET /api/update/check` 200，`current=0.9.0`、`latest=0.9.0`、`assetName=AIteamwork-v0.9.0.zip`、`assetSize=3167137`、`assetUrl` 已解析、`hasNew=false` → `POST /api/quit` 干净退出（code=0）。
- [x] M8（v0.10.0 讨论双轨）**已实现并自测通过**（搭子 v1.3.3 放行动码，交付证据见文末「M8 实现 — pi」节）。

### M8 设计 diff — pi（v0.10.0 讨论双轨，待搭子复核 §3.2/§3.3/§4 口径后再动码）

#### 1. `position` 落盘（§4，v1.3 新增）
- **现状**：`Verdict` 结构（verdict.go:36）无 position 字段；`buildRoundtablePrompt`（roundtable.go:271）Round k≥1 围栏示例只有 verdict/steelman/objections/new_issues。
- **改法**：
  - `Verdict` 增 `Position string \`json:"position"\``（1–2 句 ≤100 字「我当前立场」摘要）；
  - `parseVerdictBlock` **不动放行判定**（position 不参与——缺失只记 note 不判失败，它是喂料优化不是收敛判据）；
  - `validateVerdictShape` 增两条 note：Round k≥1 缺 position → 「缺少 position 字段（喂料将退化为正文首句）」；>100 字 → 截断到 100 字 + 「position 超长已截断」；
  - 落盘：随 verdict 进 ledger 每轮（applyVerdictToLedger 旁挂 `positions: {speaker: position}` map 进 meta），§3.2 喂料唯一数据来源。
- **提示词**（roundtable.go:271 围栏示例）加 `"position":"我当前立场（1–2 句）"`。

#### 2. 台账定额喂料（§3.2 双轨，与轮数无关）
- **现状**：`buildRoundtableContext`（roundtable.go:281）喂「各模型此前轮次最新发言全文 + open 台账 + parked 披露」——轮数越多越臃肿，且正文首句常是标题噪音。
- **改法**（Round k≥1 单次喂料定额四块）：
  1. Q（问题全文）；
  2. 上轮结论一行（引擎按上一轮 ledger 状态**机械生成**，无模型正文参与）：`上轮：投票成员 2/2，在场 3（主席不投票）；未决 I2、I5`——分母口径写全（投票成员 X/Y + 在场 N + 主席不投票），回看不猜；首轮或上轮未收敛写 `上轮未收敛（X/N），未决：…`；
  3. 未决台账每条 1 行（`- I2（model-b 提出，第 2 轮）：claim`）+ 旁证每条 ≤80 字（`  - 旁证：…`，超长截断）+ parked 条目一行「点名最反对者表态」（§3.2/§4.1 原文口径：owner 往往是提出者，最反对者才是想把议题压下去的人，点名提出者等于让他自己给自己判死刑）；
  4. 各模型上轮一句话立场 ≤100 字（`- model-a：position`，缺 position 退化为正文首句并标「（退化为首句）」）。
- 「全历史 + 压缩」降为可选档（ContextStrategy=full 时走现有 buildRoundtableContext 逻辑，不删）。

#### 3. 分母口径（§3.3 主席不投票）
- **现状**：`checkConvergence`（ledger.go:238）`need := n; if n >= 4 { need = strictMajority(n) }`；`collectMinority`（ledger.go:257）不排除主席；Label 单行 `多数共识（3/4，1 位保留意见）`——**把主席算成保留意见（硬错误）**。
- **改法**：
  - 阈值（N≥3 主席不投票档）：`need = strictMajority(len(present)-1)`（N=4→2/3 写死、N=5→3/4、N=6→3/5；**N≥5 非单调已知并写死**，不作为 bug 修）；N≤2 全员档 `need = len(present)`（见下行档位）；
  - `Total` 恒 `len(present)`（不变）；档位：`len(present) <= 2` 全员档（主席也投票，`need = len(present)`，不轮换）；`len(present) >= 3` 主席不投票档（`need = strictMajority(len(present)-1)`，N≥5 非单调已知并写死）；
  - `collectMinority` 增 `chair string` 参数，**排除主席**（主席裁决走 Label 第二行，不进少数派清单）；
  - Label 拆两行：投票成员行（`非主席全票 2/2` / `多数共识 2/3`）+ 主席裁决行（`chair: 采纳 / 未采纳`，chairRuling 进 ledger）。
- **回归口径（v1.3.2 更新）**：`chair` 必填非空（v1.3.1 已删空串双轨）；旧用例按 §8 对照表迁移为显式传 chair 的新断言，三条核心防线等价保留；M3/M4 已签字的圆桌语义（Round 0 盲答、缺席披露、弃权不通过）在新口径下逐条有等价断言。

#### 4. 主席轮换（§3.2）
- **现状**：无主席概念，synthesizer 人设 = 末位模型。
- **改法**：`chair = models[(round-1) mod N]` 轮换（**写死公式**：Round 1 主席恒为 `models[0]`=model-1，测试可预期、不随轮次飘）；当轮不表态、不进 agree；缺席顺延下一位在场模型；`chairByRound` 进 meta（`{round, chair}` 数组）；主席裁决存 `chairRuling`（采纳/未采纳 + 理由）进 ledger，不进 agree；**主席解析失败/校验失败 → 该轮不判收敛**（记 `chair_invalid`，继续下一轮——主席是收敛的必要条件，没有裁决的「全体共识」就是橡皮图章）；

#### 5. 验收断言（§11 追加）
- N=4 一家非主席不同意 → 阈值仍 2/3（分母 4、agree=2 收敛）；
- N=5 → 3/4、N=6 → 3/5（非单调钉死行为）；
- collectMinority 排除主席（主席 DISAGREE 不出现在少数派清单）；
- Label 两行（投票行 + `chair:` 行）；
- position 缺失只记 note 不判失败、超长截断；
- 双轨喂料：Round 2 喂料不含 Round 0/1 全文（定额断言：喂料长度与轮数无关）；
- 主席轮换写死：`chair = models[(round-1) mod N]`，Round 1 主席恒 model-1（§4）；N≤2 主席投票（不轮换）；
- 主席失效：主席解析失败/校验失败 → 该轮不判收敛、记 `chair_invalid`（继续下一轮）；

#### 6. 明确不动
- `checkConvergence`/`applyVerdictToLedger` 的**现有签名与旧行为**（chair 参数可选、空串退化），M3/M4 签字基础不回归；
- Round 0 盲答语义、围栏唯一标识、open 只能由 **owner** 关闭（默认 raisedBy，含缺席转移）、parked 反滥用（M3 已验）；
- 导出 paste/full 双格式结构（只增chairRuling/position 披露，不重排）。

#### 7. v1.3.1 修订（回应搭子四条 P1，2026-12-15）
- **P1-1「上轮结论」无源**：v1 喂料第 2 块写的「上轮 synthesis 结论段机械截取」**不存在**——`speakSynthesis`（roundtable.go:364）只在最终收敛轮写一次综合结论，中间各轮没有任何结论文本，0.10.0 实现时无处可截。修订：第 2 块改为**引擎按上一轮 ledger 状态机械生成的一行**（`上轮：多数共识 2/3（第 3 轮）；未决 I2、I5`），数据源 = 上一轮收敛结果 + open 台账，全确定、无模型正文参与；首轮或上轮未收敛写 `上轮未收敛（X/N），未决：…`。speakSynthesis 的综合结论仍只在最终轮出现，不进喂料。
- **P1-2 `chair==""` 双轨**：v1 的「空串退化旧逻辑」是哨兵双轨，两条代码路径迟早分叉。修订：`chair` 改为**必填非空**（圆桌路径恒传 `models[k mod N]`），删除空串退化分支；旧测试改为显式传 chair，凡主席 DISAGREE 的少数派断言同步更新为「排除主席」——这是 M8 要改的行为本身，不是 M3/M4 回归。**此条触动了 v1 写的「旧测试零改动」红线，口径请搭子确认**。
- **P1-3 N=2 边界**：v1「N=2–3 全员档（need=len(present)）」在主席当轮不表态下**不可达**（N=2 投票成员只剩 1 人，要 2/2 永远凑不齐，死锁）。修订：阈值统一 `need = strictMajority(len(present)-1)`，N≥2 全适用（N=2→1/1、N=3→2/2、N=4→2/3、N=5→3/4、N=6→3/5）；「全员档」重定义为**投票成员全员一致**（分母 = 投票成员数 len(present)-1），`Total` 仍恒 `len(present)` 仅作披露口径；N=2 不再死锁。
- **P1-4 第 6 节与 owner 制冲突**：v1 §6「checkConvergence/applyVerdictToLedger 现有签名与旧行为不动」与 §3/§4 改签名直接自相矛盾；且 §2 喂料全文没提 owner，而 owner 制要求 parked 前点名 owner 表态。修订：§6 改为**语义红线**——Round 0 盲答、围栏唯一标识、open 只能 raisedBy 关闭、parked 反滥用、owner 制规则本身（谁关单/缺席转移/reopen 三条终止）不动；签名与喂料文本按 §3/§4/§7 演进；§2 喂料第 3 块补一行「owner 表态要求」（parked 条目点名 owner 上轮表态）。

#### 8. v1.3.2 修订（搭子二轮复核，2026-12-15）
- **P1-1 措辞定稿**：分母口径写全，落实在 §2 第 2 块——`上轮：投票成员 2/2，在场 3（主席不投票）；未决 I2、I5`（投票成员 X/Y + 在场 N + 主席不投票三要素齐全，回看不猜）；首轮或上轮未收敛写 `上轮未收敛（X/N），未决：…`。
- **P1-2 旧用例 → 新断言对照表**（「旧测试零改动」红线放弃，三条核心防线等价迁移）：

| 旧用例 | 旧断言 | 新口径等价断言 |
|---|---|---|
| `TestConvergenceDenominatorIncludesFailed` 场景一（ledger_test.go:201） | N=3 一家解析失败 → 2/3 不满足全员档，不收敛 | 第 1 轮主席 = model-1（轮换公式 `models[(round-1) mod N]` 写死，见 §4）：失败者恰为主席 → 主席不投票，投票成员 model-2/model-3 全 AGREE → **2/2 收敛**，Label 为「投票成员 2/2，在场 3（主席不投票）」——不再出现「全体共识」字样，失败成员照常披露 |
| 同上 场景二（:216） | 三家全失败 0/3 绝不收敛 | N=3 投票成员固定 2 人、**有效 AGREE 0**，`need=strictMajority(2)=2`，0<2 **不收敛**（弃权即通过防线保留） |
| 同上 场景三（:229） | N=4 一家失败 → 多数共识（3/4，1 位保留意见） | 失败者 model-4 为非主席成员 → 投票成员 3 人、agree 2、`need=strictMajority(3)=2` → **2/3 收敛**（与旧断言 3/4 不同，属新口径合法变化）；失败者若为主席 → 2/2 收敛且 Label 第二行空裁决不出现（主席失效条款） |
| `TestConvergenceUnanimous`（:86）/ `TestConvergenceNotWhenDisagree`（:100） | N=3 全员 AGREE → 全体共识（3/3）；一人 DISAGREE → 不收敛 | N=3 主席 model-1 不表态、model-2/3 AGREE → 投票成员 2/2 收敛；**主席** DISAGREE → 仍收敛 + Label 第二行 `chair: 未采纳`（裁决披露）；**非主席** DISAGREE → 不收敛（保留） |
| **新增（搭子 P2）** 主席失效用例 | 无此概念（旧口径主席无角色） | 主席解析失败/校验失败 → **该轮不判收敛**，记 `chair_invalid`，继续下一轮；导出披露「共识无主席裁决」仅在主席有效但未采纳时出现 |
| `TestMinorityDisclosure`（:259） | 多数共识披露少数派（DISAGREE + 解析失败各一） | collectMinority 排除主席：主席 DISAGREE **不再**进少数派清单（改走 `chair:` 行）；非主席 DISAGREE 与解析失败仍披露 |
| `TestRoundtableAbsentKeepsDenominatorAndDiscloses` / `TestApplyAbsentMinority`（retry_absent_test.go） | 缺席计入分母、缺席进少数派披露 | 等价保留：缺席计入在场分母、缺席照常披露；主席缺席顺延下一位在场模型 |

三条核心防线在新口径下均有等价断言：①解析失败/缺席不判「全体共识」（场景二不收敛 + Label 不再出现「全体共识」字样 + 失败/缺席披露）；②N=3 全员 AGREE 才收敛（主席 DISAGREE 不阻塞收敛但裁决披露，非主席 DISAGREE 阻塞）；③未收敛时少数派/缺席披露（排除主席后其余照披露）。**没有删掉任何一条防线**——只是「主席算少数派」这条旧断言按新口径迁移为「主席裁决走 Label 第二行」。另加一条新防线：**主席失效（解析/校验失败）→ 该轮不判收敛**（主席是收敛的必要条件，没有裁决的「全体共识」就是橡皮图章）。
- **P1-3 采纳方案 (a)**：`len(present) <= 2` 时**主席也投票、不轮换**，`need = len(present)`（N=2 → 2/2 全员档，与 M3 语义一致，不存在一人被禁言）；N≥3 才轮换主席（当轮不表态）、`need = strictMajority(len(present)-1)`。§3 第 309 行「N=2–3 全员档」改写为「N≤2 全员档（主席投票）/ N≥3 主席不投票档」；v1.3.1 的「N=2→1/1」作废。
- **P1-4 三缺口补齐**：①§6 已改为「open 只能由 **owner** 关闭（默认 raisedBy）」（见 §6）；②喂料第 3 块点名口径改为**最反对者**（§2 已改；owner 制关单权不变，两者不混）；③**drift 检测归属 = M8（v0.10.0）**：v1.3 §3.2 已把它写进 M8 范围（变化清单 + 论断来源标注 + 集合运算检测，§787 验收含 drift 断言），纯集合运算可单测，不推到 0.11.0；实现随 M8 动码，验收断言随 §11 追加。
- **v1.3.3 修订（搭子三轮复核，2026-12-15）**：①对照表补**场景三**（N=4 一家失败 → 投票成员 3、agree 2、need=2 → **2/3 收敛**，与旧断言 3/4 属合法变化）；②场景二数值改为「有效 AGREE 0、need=strictMajority(2)=2，0<2 不收敛」（原「投票成员 0」不可能，N=3 投票成员固定 2）；③主席下标写死：`chair = models[(round-1) mod N]`（Round 1 恒 model-1，见 §4），场景一按「失败者恰为主席」表述，用例不再随轮次飘；④**新增主席失效条款**：主席解析失败/校验失败 → **该轮不判收敛**，记 `chair_invalid` 继续下一轮（主席是收敛的必要条件，没有裁决的「全体共识」就是橡皮图章）；§5 验收同步加两条（轮换写死 + 主席失效不收敛）。

### 搭子反馈处理（2026-12-15，M7/v0.9.0 复核后）

- [x] **M7/v0.9.0 签字通过**：搭子四项验收实测复核（API 调用计数 4、board.md 锚点 4、缺小节/6 条截断/`[bogus]` 标签三条注记、导出含「谁改了什么」+「未处置」）全部复现通过。
- [x] **P3 格式瑕疵导出段**（`7aa9158`）：`renderRelayChanges` 增「格式瑕疵（未按机读格式作答，主席处置仅供参考）」段（模型 → note 列表，有 note 即渲染），`TestRelayMissingSectionAndUndisposed` 补导出断言；`go test ./...` 通过。
- [x] **稳定性门禁入出包条件**（`6146aad` + `7aa9158`）：`build.bat` 全量测试连跑 5 次全绿门（`for /l` 循环 + GREEN 计数）+ `pack.bat` 注释写明出包前置四条件（语法门/稳定性门禁/版本自检/vcs 溯源）；门禁实测 5/5 绿后出包。
- [x] **M8 设计 diff**（`3dd5acc`）：见上节六部分，已呈搭子复核 §3.2/§3.3/§4 口径（position 落盘、台账定额喂料、collectMinority 排除主席、Label 拆行、分母口径），**复核通过前不动码**。
- [x] **M8 设计 diff v1.3.3 修订**（`810a5c2`，本文件 §8 末条：对照表补场景三 2/3、场景二数值修正、主席下标写死 `models[(round-1) mod N]`、主席失效不判收敛）：搭子已复核并放行（「差不多就往下推进吧」），据此动码，实现见下节 M8 实现。

### M8 实现 — pi（v0.10.0 讨论双轨，按 v1.3.3 定稿口径动码）

- [x] **position 落盘**（verdict.go）：`Verdict` 增 `Position`（1–2 句 ≤100 字）+ 主席块三字段 `chair_ruling/references/changes`；`parseVerdictBlock` 放行判定不动；`checkPosition` 两条 note（缺失「喂料将退化为正文首句」/ 超长截断「上限 100 字」）只记不判失败；`positionOrFallback`/`roundZeroPosition` 缺字段时退化正文首句并标「（退化为首句）」。
- [x] **定额四块喂料**（roundtable.go `buildRoundtableDigest`）：① Q 全文；② `roundSummaryLine` 引擎机械生成（`上轮：非主席全票 2/2（在场 3，主席不投票）；chair: 采纳；未决：I2、I5` / 未收敛 `上轮未收敛（X/Y）…` / 首轮 `上轮：第 0 轮盲答（无表态）…`）；③ `renderDigestIssues`（每条 1 行 + 旁证 ≤80 字 + parked 点名**最反对者** `Issue.Opposer`）；④ `renderDigestPositions`（speaker→position ≤100 字）。`normalizeContextStrategy`：默认 `digest`，显式 `full` 走旧 `buildRoundtableContext`（旧逻辑保留不删）；config 默认值改 `digest`。
- [x] **收敛口径**（ledger.go `checkConvergence` 增 `chair` 参数）：`len(present)<=2` 全员档（主席也投票、不轮换、`need=len(present)`，Label `全员投票 N/N（N≤2，主席也投票）`）；`len(present)>=3` 主席不投票档（`need=strictMajority(len(present)-1)`）；`Total` 恒 `len(present)`；新字段 `Voting/Chair/ChairRuling/ChairInvalid`；`collectMinority` 增 `chair` 参数并**显式排除主席**；Label 两行（`非主席全票 2/2（在场 3，主席不投票）` / `多数共识 2/3（…）` + `chair: 采纳|未采纳`）。
- [x] **主席轮换**（roundtable.go `chairForRound`）：写死 `models[(round-1) mod N]`（Round 1 恒 model-1），N≤2 不轮换；缺席顺延下一位在场模型；每轮由 `runChairRound` 单独产出结论 + 裁决（当轮不参与立场表态），`chair_ruling` 非法/解析失败/缺席 → `chair_invalid`（`invalid[chair]=true` → `ChairInvalid` → 该轮不判收敛），继续下一轮；`meta.chairByRound = [{round, chair, ok, ruling}]`；主席裁决块同走 owner 规则（可关自己提出的议题，避免轮换死锁）。
- [x] **drift 机械检测**（verdict.go `detectDrift`）：本轮开始前 `prevOpen` → 主席块 `references`/`changes` 未提及 → 标 drift；`hub` 发 `drift` 事件 + `meta.drift=[{round, issues}]`。
- [x] **测试迁移（按 §8 对照表）**：`ledger_test.go` 全量改写（场景一 非主席失败 1/2 不收敛 + 主席失效变体、场景二 0/2 不收敛、场景三 N=4 → 2/3 收敛、N=5 3/4 与 2/4、N=6 3/5 与 2/5、N≤2 主席投票 2/2、主席未采纳仍收敛、少数派排除主席）；`roundtable_test.go` 假上游改「主席裁决 + 两位投票成员 AGREE + 主席关自己的议题」（请求数仍 7：3 盲答 + 2 投票 + 1 主席 + 1 结论）；新增 `roundtable_m8_test.go`（定额四块 + position + drift + 轮换/顺延 + 主席失效跨轮恢复集成：10 次请求 10 条黑板锚点）。三条核心防线等价保留：①解析失败/缺席不判「全体共识」②非主席全 AGREE 才收敛③未收敛少数派/缺席照披露。
- [x] **验证**：`gofmt -l` 干净、`go vet ./...` exit 0、`node --check ui/app.js` exit 0、全量 `go test ./...` 连跑 5 次全绿（顶层 Test 80 → **88 个**）。
- [x] **剩余未做（诚实披露，供搭子定档）**：v1.3 §4.1 的 `evidence` 强制非空/「无旁证（纯判断）」显式值、owner 缺席转移链、reopen 三条终止（≤2 次 / 须附新证据 / 链深 ≤2 超限标 `contested`）——这三项属 §787 M8 清单但不在已复核的六部分设计 diff 内，本次未实现，避免未评审口径直接落码。
- [x] **提交与端到端验证**：代码提交 `23738cf`（12 files, 1267+/209-）已推送 origin/main（`810a5c2..23738cf`）；`build.bat` 全绿——稳定性门禁 5/5、`dist\aiteamwork.exe` 与根目录 exe 版本自检 **0.10.0**、vcs 溯源 `23738cf2d9e18833939c7557a68b391d07bd6117`；运行时冒烟：起 exe → port=11154、`/api/config` 200（len=1124）、`/api/update/check` 200（`current=0.10.0`）、`/api/quit` 200 → 进程退出 code=0。
- [ ] **待搭子整体验收**（四条重点 + 整体复核），通过后出 v0.10.0 包并发布；同时清 0.7.0 / 0.8.0 补签欠账。

### UI 精修 + Codex 审核修复 — pi（v0.10.0 收尾）

- [x] **模型面板去说明文字**（`8ebf0e5`）：删除 `ui/index.html` 表格上方 hint 段（`data-i18n="modelsHint"`）、`ui/app.js` 中英文案、`.drawer-note` CSS，面板只剩 标题 → 表格 → 添加 → 保存。
- [x] **同 baseUrl 告警去重**（`f1f3c4c`）：用户反馈「切主题报错」实为 3 模型共用同一 baseUrl 的 dupBaseURLs 警告；`persistConfig` 增 `state.dupWarnKey`，同一组重复地址只提示一次，模型地址变化才重新提示、无重复时复位。
- [x] **面板整页替换**（`3d6afcc`）：`showPanel` 打开面板时隐藏 `homeBox` + `board`、`stage` 加 `panel-open`；CSS `.panel-open .drawer { flex: 1 1 auto; }` 撑满主区；关闭时按会话状态恢复首页。
- [x] **Origin 校验绕过修复**（`ca55966`，P0）：`allowLocalOnly` 遇无端口 Origin（`https://evil.example`）时 `SplitHostPort` 解析失败会跳过整个校验块放行；改为解析失败按 host-only 解析、host 非 127.0.0.1/localhost 一律 403，端口比对仅在端口存在时进行；新增回归测试 `TestAllowLocalOnlyOriginNoPort`。
- [x] **config schema 校验**（`ca55966`，P0）：`POST /api/config` 此前 malformed 体（如 `{}`）会把 config.json 写空；新增 `validateConfig`（version ≥1 / mode / maxRounds 1–20 / timeoutSec 10–600 / contextStrategy / models 2–6 且 id 非空唯一 / baseUrl·model 非空），失败 400 不落盘。
- [x] **模型名显式输入**（`ca55966`，P1）：模型行拆「显示名称 / API 模型名」双输入，URL 派生仅在该行模型名为空时建议，不静默覆盖用户手改值。
- [x] **Codex 报告 triage**：报告基于 v0.9.0 快照，问题 1（`EnableRevision` 残留）/4（版本不一致）/13（Key 明文）三条不成立；README 版本字样确实过时（已改 v0.10.0），其余两个 P0 + 一个 P1 为真 bug，已修。
- [x] **验证**：`node --check ui/app.js` exit 0、`go vet ./...` exit 0、全量 `go test ./...` **89 个顶层测试**全绿、`build.bat` 全绿（门禁 5/5、版本自检 0.10.0、vcs 溯源 `ca55966`）；运行时冒烟 port=11692 → `/api/config` GET 200（len=1125）→ 合法 POST 200 → 非法 POST（mode=bogus + 1 模型）**400** → 无端口恶意 Origin **403** → `/api/quit` 干净退出 code=0。
- [x] **CHANGELOG 补齐**：0.10.0 节补「安全（Origin 绕过）/安全（配置写空）/模型名不覆盖」三条 Fixed + `### Changed`（面板精修 / 整页替换 / 告警去重）三条。
- [ ] **待搭子整体验收 v0.10.0**：四条 M8 验收重点 + 本轮 UI/安全修复。用户本轮指示「之前的没完成的任务继续处理」，故先出包发布（Release `484824272`），验收意见仍可照常提，按反馈出 0.10.1 或补提交。

### v0.10.0 出包与发布 — pi（Release 484824272）

- [x] **pack.bat CRLF 缺陷修复**（`3b42f9d`）：`pack.bat` 被编辑工具改成 LF-only（67 行全为 lone LF），cmd 解析 `for /f` 失败 → 版本号提取为空，出包名成了 `AIteamwork-v.zip`。字节级转回 CRLF（67 CRLF / 0 lone LF / 无 BOM）后版本自检通过；新增 `.gitattributes`（`*.bat text eol=crlf`）防止再次退化。
- [x] **第一次出包失败并定位**：CRLF 修好后 pack.bat 的 `call build.bat` 被 vcs 溯源门拦下——`tracked worktree changes (staged or unstaged)`（pack.bat 未提交）。提交后再跑即全绿，说明这道门按设计工作。
- [x] **出包**：`AIteamwork-v0.10.0.zip` **3,190,024 B**，sha256 `D4105DB3750473CD81B24583133DAF90D678A698889B56FB88DAB68D0CDE35E9`；4 条目（`aiteamwork.exe` 7,886,336 B / `aiteamwork.exe.sha256` / `CHANGELOG.md` 9,874 B / `README.md` 4,254 B）；解压实测 exe 的 SHA256 与包内声明一致、与仓库根目录 exe 一致，二进制内嵌 `0.10.0`（`0.9.0` 出现 0 次）。
- [x] **发布 GitHub Release v0.10.0**：release id `484824272`（`v0.10.0`，正式版，非草稿/非预发布）；资产 `AIteamwork-v0.10.0.zip` id `890548130`，size 3,190,024、digest `sha256:d4105db3…e35e9` 与本地逐字节一致。
- [x] **发布说明修正（自纠）**：首个发布说明用 PowerShell 双引号 here-string 拼装，正文里的 `` `aiteamwork.exe `` 被当成转义序列，`a` 变成 BEL（`\u0007`）。改用独立 md 文件 + `PATCH /releases/484824272` 重写说明，复核 bodyLen=888、控制字符 0、`aiteamwork.exe` 文本正常。
- [x] **公开校验**：未认证 `releases/latest` → `tag=v0.10.0`；带随机 query 破 CDN 缓存下载实测 3,190,024 B，sha256 `d4105db3…` 与本地完全一致。
- [x] **发布后真实回归**（起 exe → 随机端口 → `/api/quit` 同一调用内闭环）：port=9168，`GET /api/update/check` 200，`ok=true`、`info.current=0.10.0`、`info.latest=0.10.0`、`tag=v0.10.0`、`assetName=AIteamwork-v0.10.0.zip`、`assetSize=3190024`、`assetUrl` 已解析、`hasNew=false`、`canAuto=false` → 退出 code=0。（响应外层是 `{info:{...},ok:true}`，按平铺字段读会是空值，属探针写法问题不是接口缺陷。）
- [x] **根目录运行数据清理**：先前冒烟 `POST /api/config` 在仓库根目录留下只含 A/B 假模型的 `config.json`（该目录无 `keys.dat`，非用户实跑目录；真实配置在 `dist\config.json` 3 模型 + `dist\keys.dat`）。已删除该冒烟产物，`pack.bat` 只从临时目录打包，不触碰 `dist\`。
- [x] **已知欠账**：0.7.0 / 0.8.0 的搭子补签仍未做（本文件早前条目已记）。

### 开跑门槛：去静态提示 + 点「开始」实时校验 — pi（v0.10.1 已发布，Release 485508871）

- [x] **去提示**（`b360730`）：删 `ui/index.html` 顶栏 `#topHint` 与输入框下 `emptyHint` 两处静态提示；同步删 `ui/app.js` 中英文案 `topHint`/`emptyHint` 与 `renderSettings` 里控制 `#topHint` 显隐的 4 行；删已无用的 CSS `.top-hint` / `.home-foot .hint`。
- [x] **新门槛**（`b360730`）：点「开始」→ 先存配置 → 校验：填了 Key 的模型不足 3 个直接弹框说明；够 3 个则并行调 `/api/models/test`，通过数 <3 → 弹框列出每个失败模型（显示名称 + 后端原话）；通过数 ≥3 → 照常开跑。检查期间按钮置灰显示「检查中…」，结束后恢复原文案与可用态；`state.checking` 防重复点击。
- [x] **弹框交互**（`b360730`）：新增 `#keyCheckModal`（复用 `.modal`/`.modal-box`/`.modal-foot`）+ `.key-check-body`（多行 pre-wrap）；「确定」→ 关弹框 + `showPanel("modelPanel")` + `renderModels()`；点遮罩 / Esc 仅关闭不跳转。
- [x] **静态验证**：`node --check ui/app.js` exit 0；`go vet ./...` exit 0；`go test ./...` ok（顶层 89 个测试未变）。
- [x] **重建 exe**：首次 `build.bat` 报 `could not copy to aiteamwork.exe`——仓库根目录有在跑的 `aiteamwork.exe`（pid 25188）占用文件；`Stop-Process -Name aiteamwork` 后重跑全绿：门禁 5/5、版本自检 0.10.0、vcs 溯源 `b3607304359aa8fcfb89fd6641aed819283fc647`，同时更新 `dist\aiteamwork.exe`。
- [x] **浏览器端到端（tabbit，仓库根 exe，port=11636）**：`#topHint` 与 `[data-i18n="emptyHint"]` 均不存在；顶栏只剩 `☰`、home-foot 只剩「开始」。
- [x] **分支一（0 个 Key）**：输入问题后 `#btnSend` 由 disabled→enabled；点击 → 弹框标题「还不能开始对话」、正文 38 字含 `API Key`；按钮文案恢复「开始」且可点；此时 `#modelPanel` 仍隐藏；点「确定」→ 弹框关闭、`#modelPanel` 显示、`#homeBox`/`#board` 隐藏、`#stage.panel-open` 生效。
- [x] **分支二（3 个 Key 都在但都连不上）**：配 3 个 baseUrl=`http://127.0.0.1:1/v1` + 假 Key（`/api/keys` 三次均 200，`hasKeys=[true,true,true]`），点开始约 4s 后弹框：首行「至少需要 3 个测试通过的模型（当前通过 0 个），测试失败的：」+ 3 行明细（`· 提案者：Post "...": dial tcp 127.0.0.1:1: connectex: ... refused` 等）；按钮恢复「开始」，未启动讨论。
- [x] **清理**：`/api/quit` 返回 ok、进程数 0；删除根目录冒烟产物 `config.json` / `keys.dat`（用户实跑 `dist\` 未受影响）。
- [x] **v0.10.1 升版**：`version.go` → `0.10.1`（注释补一行改动摘要）；`CHANGELOG.md` `[Unreleased]` → `[0.10.1] - 开跑门槛`；`README.md` 压缩包名改 `AIteamwork-v0.10.1.zip`、第 6 步按钮名「发送」→「开始」（并注明此时会实时校验）；提交 `ac2c662` 已推送 origin/main（`d1fd33b..ac2c662`）。
- [x] **v0.10.1 出包**：`pack.bat` 全绿（稳定性门禁 5/5、版本自检 0.10.1、vcs 溯源 `ac2c6628f1ab0f1931c34f0358699bd2247623f4`）→ `AIteamwork-v0.10.1.zip` **3,191,133 B**，sha256 `7845174BA7A47F8D7067A9AAB7BFBC34A517CF835E3767C9FFB0B3D62B9F114C`；4 条目（`aiteamwork.exe` 7,889,408 B / `aiteamwork.exe.sha256` 66 B / `CHANGELOG.md` 10,489 B / `README.md` 4,304 B）；解压实测 exe SHA256 `B5E646EF8D09CDEBC1CE4393782CEBBB511FEB5616580455141710ECE42CA90C` 与包内 `.sha256` 声明一致，且与仓库根 exe、`dist\aiteamwork.exe` 三者一致。
- [x] **发布 GitHub Release v0.10.1**：release id `485508871`（tag `v0.10.1`，title「AIteamwork v0.10.1 - 开跑门槛」，非草稿/非预发布）；资产 `AIteamwork-v0.10.1.zip` id `892628217`，size 3,191,133、digest `sha256:7845174b…f114c` 与本地逐字节一致。发布说明（807 字）写明改动：去两处静态提示 / 点「开始」实时校验 Key 数量 + 并行 `/api/models/test` 通过 ≥3 才开跑 / 失败弹框明细（缺 Key 数 或 逐条失败原因）/ 「确定」跳模型面板（遮罩与 Esc 只关弹框）/ 检查中按钮态「检查中…」不缓存结果 / 升级说明与下载校验。
- [x] **公开校验**：未认证 `releases/latest`（带随机 query 破缓存）→ `tag=v0.10.1`、`name=AIteamwork v0.10.1 - 开跑门槛`、`draft=false`、`prerelease=false`、body 首行「### 开跑门槛：去掉静态提示，点「开始」实时校验」；带随机 query 下载实测 3,191,133 B，sha256 与本地一致。
- [x] **发布后真实回归**（zip 解压到 `%TEMP%\ait-smoke-101` 运行，不污染仓库与 `dist\`）：port=14067，`GET /api/config` 200（len=1152），`GET /api/update/check` 200、`ok=true`、`info.current=0.10.1`、`info.latest=0.10.1`、`tag=v0.10.1`、`assetName=AIteamwork-v0.10.1.zip`、`assetSize=3191133`、`hasNew=false`、`canAuto=false` → `POST /api/quit` 200，进程退出 code=0。
- [ ] **待搭子整体验收 v0.10.1**：验收重点 = 两处静态提示是否彻底消失、门槛两条分支（缺 Key / 测试失败）文案与跳转、检查中按钮态；0.7.0 / 0.8.0 补签欠账仍挂账。