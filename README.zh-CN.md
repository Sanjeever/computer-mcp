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

用 `computer_find` 按名称或角色定位控件。用 `computer_act` 执行单步操作，或用 `computer_run` 跨窗口组合控件操作、键盘、指针输入、条件等待和截图检查点。

表单可用 `computer_batch` 一次执行最多32 个控件动作。Windows 支持通过 `computer_read` 读取控件文本，用 `computer_background` 显式发送窗口消息。启动器包附带可选的 [Computer MCP Skill](https://github.com/Sanjeever/computer-mcp/tree/main/skills/computer-mcp)，将该文件夹安装到客户端技能目录即可启用。

调用 `computer_status` 检查权限与能力。通过 `computer_window` 列出窗口，将准确的 `window_id` 传给 `computer_observe`。使用 `computer_action` 执行控件在 `available_actions` 中列出的动作，无需激活窗口。需要物理输入时，先激活目标再重新观察。[工具说明](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md#工具)

[使用指南](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.zh-CN.md) · [开发与发布](https://github.com/Sanjeever/computer-mcp/blob/main/docs/development.zh-CN.md) · [版本发布](https://github.com/Sanjeever/computer-mcp/releases) · [MIT 许可证](https://github.com/Sanjeever/computer-mcp/blob/main/LICENSE)
