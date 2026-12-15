# Changelog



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
