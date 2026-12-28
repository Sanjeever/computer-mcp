# Computer MCP

[简体中文](https://github.com/Sanjeever/computer-mcp/blob/main/README.zh-CN.md)

Computer MCP gives AI agents native desktop access over stdio MCP. Agents can read accessibility trees and operate supported controls in background windows. Screenshots and mouse and keyboard input support visual tasks such as drawing.

## Drawing with Computer MCP

|                                                                                                                                                      Windows 10 · Paint                                                                                                                                                      |                                                                                                                                                      Windows 10 · Paint                                                                                                                                                       |                                                                                                                                                           macOS · Freeform                                                                                                                                                            |
| :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: | :-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------: |
| [<img src="https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/starry-night-paint.png" alt="Paint recreation of The Starry Night, with yellow stars, a blue swirl, and a dark cypress" width="160">](https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/starry-night-paint.png) | [<img src="https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/saturn-ringhaven-poster.png" alt="Retro Ringhaven travel poster featuring Saturn’s rings and the Halo-Sail Clipper" width="160">](https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/saturn-ringhaven-poster.png) | [<img src="https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/freeform-postcard.png" alt="A lighthouse and orange moon over the sea on a postcard captioned ‘May you have light along the way’" width="330">](https://raw.githubusercontent.com/Sanjeever/computer-mcp/main/docs/images/freeform-postcard.png) |
|                                                                                           [Claude Code · The Starry Night](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md#recreating-the-starry-night-in-paint)                                                                                           |                                                                                          [Claude Code · Ringhaven poster](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md#drawing-a-saturn-travel-poster-in-paint)                                                                                          |                                                                                                    [Codex · Lighthouse postcard](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md#drawing-a-postcard-in-freeform)                                                                                                    |

## Connect

Requires **Node.js 22+** and a logged-in graphical session on **macOS 14+ (Apple Silicon)** or **Windows 10/11 (x64)**.

### Codex

Add this block to `~/.codex/config.toml`.

```toml
[mcp_servers.computer]
command = "npx"
args = ["-y", "@sanjeever/computer-mcp"]
```

The connection guide covers Windows launch with `cmd.exe`, language settings, and direct native launch. [Client configuration](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md#connect)

### Other MCP clients

Add this configuration to a client that accepts `mcpServers`.

```json
{
  "mcpServers": {
    "computer": {
      "command": "npx",
      "args": ["-y", "@sanjeever/computer-mcp"]
    }
  }
}
```

## Permissions

On macOS, grant the host or executable shown by System Settings **Accessibility** and **Screen Recording** access, then restart the MCP process. On Windows, use the target user's interactive session. Windows may block input to elevated apps. Use `--windows-session standard` or `--windows-session elevated` to check an independently launched host. [Permission details](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md#permissions)

## Tools

For Windows visual editing, add `--visual` to use screenshot pixels and receive automatic image updates after input. The launcher includes the [Jianying Pro skill](https://github.com/Sanjeever/computer-mcp/tree/main/skills/jianying) with a Chinese workflow for editing, checking free effects and exporting.

Start with `computer_find` to locate controls by name or role. Use `computer_act` for one live action or `computer_run` to combine control actions, keyboard, pointer input, waits and screenshot checkpoints across windows.

The default tool set has eight tools. **Upgrading from 1.2 or earlier?** Append `"--tools", "all"` to the launch arguments for scripts that call `computer_click`, `computer_batch` or other snapshot tools. The optional [Computer MCP skill](https://github.com/Sanjeever/computer-mcp/tree/main/skills/computer-mcp) ships in the launcher package.

Check access with `computer_status`, open resources with `computer_app`, manage windows with `computer_window` and inspect them with `computer_observe`. Use `computer_clipboard` for explicit text transfers. Windows OCR accepts an optional local Tesseract executable. [Tool reference](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md#tools)

[User guide](https://github.com/Sanjeever/computer-mcp/blob/main/docs/usage.md) · [Development and release](https://github.com/Sanjeever/computer-mcp/blob/main/docs/development.md) · [Releases](https://github.com/Sanjeever/computer-mcp/releases) · [MIT license](https://github.com/Sanjeever/computer-mcp/blob/main/LICENSE)
