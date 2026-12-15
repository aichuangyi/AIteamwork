package main

// Version 版本号单一来源（M5 打包脚本从这里取），M0 占位 0.1.0，M1 接力模式完成升 0.2.0，
// M2 流式打磨 + 可停止 + 会话保存 + 导出完成升 0.3.0，M3 圆桌模式完成升 0.4.0，
// M5 绿色版打包（pack.bat 出 zip + README/CHANGELOG）完成升 0.7.0，v0.8.0 加自动更新（检查 → 下载 → 替换 → 重启），
// v0.9.0 M7 快速模式改四段式 A→B→C→A（调用 6→4，主席回归第一模型）+ 三小节机读格式 + 主席逐条处置，
// v0.10.0 M8 讨论模式双轨（定额四块喂料 + position 字段 + 主席轮换 models[(round-1) mod N] +
// 主席不投票档阈值 strictMajority(len(present)-1) + Label 拆两行 + drift 机械检测）。
const Version = "0.10.0"
