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
const Version = "0.11.4"
