# AIteamwork

多模型自动讨论工具——你提一个问题，配置的 3 个（可扩展至 3–6 个）不同模型 API 轮流发言、自动多轮讨论直到达成共识，消除手工复制粘贴痛点。

## 快速开始

1. **解压** `AIteamwork-v0.10.1.zip` 到任意目录
2. **双击** `aiteamwork.exe`
3. 首次运行自动生成 `config.json` 模板
4. 打开界面 → 点「◇ 模型」→ 为每个模型填写 **请求地址（BaseURL）**、**模型名**、**API Key**
5. 点「⚙ 设置」→ 选模式（接力 / 圆桌）、主题、语言等
6. 回到首页 → 输入问题 → 选模式 → 点「开始」（此时会实时校验 Key 数量与连通性）

## 绿色版说明

- 解压即用，单文件夹，双击即跑
- 不写注册表、不写系统目录
- 配置（`config.json`）、密钥（`keys.dat`）、会话（`sessions/`）全在 exe 同级目录
- `keys.dat` 使用 Windows DPAPI 加密，绑定当前用户，换用户/换机器需重新填写 Key

## 两种讨论模式

### 接力模式（快速）

1. 模型 A 先发言（看不到其他模型）
2. 模型 B 看到 A 的发言后发言
3. 模型 C 看到 A+B 后发言并汇总
4. 如有修订需求，可进入第 2 轮修订

### 圆桌模式（辩到共识）

1. Round 0：所有模型独立盲答（互不可见）
2. Round 1+：看到他人发言后互相辩论、回应异议
3. 每轮末尾表态（AGREE / DISAGREE）
4. 达标（⌊N/2⌋+1 AGREE 且无 open 议题）→ 共识；否则继续辩论

## 配置说明

### config.json

```json
{
  "version": 1,
  "settings": {
    "mode": "relay",
    "maxRounds": 5,
    "enableRevision": true,
    "language": "zh",
    "timeoutSec": 120,
    "theme": "dark",
    "uiLang": "zh",
    "zoom": "md",
    "sidebarCollapsed": false
  },
  "models": [
    {
      "id": "model-1",
      "name": "模型 1",
      "provider": "openai",
      "baseUrl": "https://api.deepseek.com/v1",
      "model": "deepseek-chat",
      "keyRef": "model-1",
      "persona": "proposer",
      "temp": 0.7,
      "supportsSystem": true,
      "supportsTemperature": true,
      "hasReasoning": false
    }
  ]
}
```

- `models` 至少 3 个、最多 6 个
- `keyRef` 对应 `keys.dat` 中的 Key 引用（明文 Key 不进 config.json）
- `provider` 为标签，任意 OpenAI 兼容端点均可（用户自行配置）

### keys.dat

- DPAPI 加密存储，绑定当前 Windows 用户
- 换用户/换机器后无法解密，界面会提示重新填写
- 首次保存 Key 后自动加密落盘

## 界面快捷入口

| 入口 | 位置 | 说明 |
|---|---|---|
| 版本号 | 顶栏右侧 | 显示当前版本 |
| 亮/暗切换 | 顶栏右侧 | 即时切换 + 落盘 |
| 中/英切换 | 顶栏右侧 | 即时切换 + 落盘 |
| ◇ 模型 | 侧栏底部 | 模型配置面板 |
| ⚙ 设置 | 侧栏底部 | 外观与讨论参数 |
| ☰ | 侧栏顶部 | 折叠/展开侧栏 |

## 导出

- **粘贴版（paste）**：问题 + 各模型最终立场 + 结论 + 少数派/缺席披露
- **完整版（full）**：board.md 全文 + 导出文件

导出文件保存在 `sessions/<会话ID>/` 目录下。

## 会话回看

侧栏「最近会话」列出历史会话，点击进入只读回看（board.md 全文）。讨论进行中禁止新建与回看。

## 常见问题

**Q: 首次打开没有模型配置？**
A: 首次运行自动生成 config.json 模板，包含 3 个示例模型条目。在「◇ 模型」面板为每个模型填写 BaseURL、模型名和 API Key 即可。

**Q: 换电脑后 Key 没了？**
A: keys.dat 使用 DPAPI 加密，绑定当前 Windows 用户。换电脑/换用户后需重新填写 Key。界面会显示提示。

**Q: 两个模型用了同一个 API 地址？**
A: 保存配置时会弹出告警 toast（非本地地址重复时）。本地网关（127.0.0.1/localhost）复用是正当用法，不告警。

**Q: 费用估算？**
A: 已移除费用估算功能，界面仅显示 token 统计。

## 技术栈

- Go + go-webview2 + 内嵌 HTML/JS
- 本地 HTTP + SSE 流式
- 单 exe（~7.6 MB），`-H windowsgui` 无控制台窗口

## 构建

```bat
build.bat    REM 构建 exe + 版本自检 + vcs 溯源
pack.bat     REM 构建 exe + 打包 zip + SHA256
```

## 许可

本项目按 [Apache License 2.0](LICENSE) 开源。
