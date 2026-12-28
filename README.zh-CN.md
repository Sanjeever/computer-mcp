# Computer MCP

[English](https://github.com/Sanjeever/computer-mcp/blob/main/README.md)

Computer MCP 通过 stdio MCP 为 AI Agent 提供原生桌面操作。Agent 可读取无障碍树，操作后台窗口中受支持的控件，也可借助截图和鼠标键盘完成绘图等视觉任务。

## 用 Computer MCP 绘图

|                                                                                                                                    Windows 10 · 画图                                                                                                                                    |                                                                                                                                 Windows 10 · 画图                                                                                                                                 |                                                                                                                                  macOS · 无边记                                                                                                                                   |
| :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: | :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: | :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: |
| [<img src="https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/starry-night-paint.png" alt="画图临摹的《星夜》，画着黄色星点、蓝色旋涡和深色柏树" width="160">](https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/starry-night-paint.png) | [<img src="https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/saturn-ringhaven-poster.png" alt="环港复古旅行海报，画着土星环和环帆号" width="160">](https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/saturn-ringhaven-poster.png) | [<img src="https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/freeform-postcard.png" alt="明信片「愿你一路有光」，画着海边的灯塔和橙色月亮" width="330">](https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/freeform-postcard.png) |
|                                                                                     [Claude Code ·《星夜》](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#用画图临摹星夜)                                                                                     |                                                                             [Claude Code · 环港海报](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#用画图绘制土星旅行海报)                                                                              |                                                                                [Codex · 灯塔明信片](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#用无边记画一张明信片)                                                                                 |

## 接入

需要 **Node.js 22+**，支持 **macOS 14+（Apple Silicon）** 和 **Windows 10/11（x64）**。桌面交互需要用户已登录图形会话。

### Codex

在 `~/.codex/config.toml` 中添加以下配置。

```toml
[mcp_servers.computer]
command = "npx"
args = ["-y", "@sanjeever/computer-mcp"]

[mcp_servers.computer.env]
COMPUTER_MCP_LANG = "zh-CN"
```

使用指南提供 Windows 的 `cmd.exe` 启动方式、语言设置及直接启动原生程序的配置。[客户端配置](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#接入)

### 其他 MCP 客户端

在支持 `mcpServers` 的客户端添加以下配置。

```json
{
  "mcpServers": {
    "computer": {
      "command": "npx",
      "args": ["-y", "@sanjeever/computer-mcp"],
      "env": { "COMPUTER_MCP_LANG": "zh-CN" }
    }
  }
}
```

## 权限

macOS 在系统设置中为显示的宿主或可执行程序授予**辅助功能**和**屏幕录制**权限，再重启 MCP。Windows 应使用目标用户的交互式会话。系统可能阻止向以管理员权限运行的应用发送输入。可用 `--windows-session standard` 或 `--windows-session elevated` 核对独立启动的宿主权限。[权限说明](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#权限)

## 工具

Windows 视觉编辑可在启动参数中添加 `--visual`，直接使用截图像素，输入后自动获取画面变化。启动器附带[剪映专业版技能](https://github.com/Sanjeever/computer-mcp/tree/main/skills/jianying)，涵盖剪辑、免费效果检查和导出核验。

用 `computer_find` 按名称或角色定位控件。用 `computer_act` 执行单步操作，或用 `computer_run` 跨窗口组合控件操作、键盘、指针输入、条件等待和截图检查点。

默认提供八个工具。**从 1.2 或更早版本升级时**，若脚本调用 `computer_click`、`computer_batch` 等快照工具，请在启动参数末尾添加 `"--tools", "all"`。启动器包附带可选的 [Computer MCP Skill](https://github.com/Sanjeever/computer-mcp/tree/main/skills/computer-mcp)。

用 `computer_status` 检查权限与能力，`computer_app` 打开资源，`computer_window` 管理窗口，`computer_observe` 观察界面，`computer_clipboard` 显式传递文本。Windows OCR 可配置本机 Tesseract 可执行文件。[工具说明](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#工具)

[使用指南](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md) · [开发与发布](https://github.com/Sanjeever/computer-mcp/blob/main/docs/development.zh-CN.md) · [版本发布](https://github.com/Sanjeever/computer-mcp/releases) · [MIT 许可证](https://github.com/Sanjeever/computer-mcp/blob/main/LICENSE)
