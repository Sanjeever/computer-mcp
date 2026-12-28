# 使用指南

[Computer MCP](../README.zh-CN.md) · [English](usage.md)

本文介绍客户端配置、桌面权限和工具契约。支持平台和快速接入见 [README](../README.zh-CN.md)。

## 接入

### Codex

在 `~/.codex/config.toml` 中添加以下配置。`[mcp_servers.computer.env]` 中的语言设置用于启用简体中文。[Codex MCP 配置文档](https://learn.chatgpt.com/docs/extend/mcp?surface=cli)

```toml
[mcp_servers.computer]
command = "npx"
args = ["-y", "@sanjeever/computer-mcp"]

[mcp_servers.computer.env]
COMPUTER_MCP_LANG = "zh-CN"
```

如果 Windows 上的 Codex 无法启动 `npx`，可改用以下配置。

```toml
[mcp_servers.computer]
command = "cmd.exe"
args = ["/d", "/s", "/c", "npx", "-y", "@sanjeever/computer-mcp"]

[mcp_servers.computer.env]
COMPUTER_MCP_LANG = "zh-CN"
```

### 其他 MCP 客户端

使用已发布的 npm 包时，在支持 `mcpServers` 的客户端中添加以下配置。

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

Windows 客户端若无法直接启动 `npx.cmd`，可设置 `"command": "cmd"`，并在上述 `args` 开头依次加上 `"/d"`、`"/s"`、`"/c"`、`"npx"`。

### 语言和启动选项

语言默认使用英文。设置 `COMPUTER_MCP_LANG=zh-CN` 可将工具描述和应用错误切换为简体中文，命令行参数 `--lang zh-CN` 优先于环境变量。工具名、字段和错误码保持不变。桌面文字、原生诊断和 SDK 参数校验信息保留原语言。

在包名后加 `@<版本号>` 可固定版本。使用源码构建产物时，将 `command` 设为原生可执行文件的绝对路径，并移除 `npx` 参数。[源码构建](development.zh-CN.md)

## 权限

Windows 原生 stdio 服务沿用启动进程权限。确需管理员权限时，可由用户在隔离环境中手动授权可信的 MCP 宿主以管理员身份运行，将启动命令指向已验证的本地原生文件绝对路径。检查 `computer_status.elevated`，任务完成后关闭该会话。宿主内所有工具都可能继承管理员权限。服务不会申请提权或安装高权限服务。

Windows 日常宿主可传 `--windows-session standard`，用户授权的独立管理员宿主传 `--windows-session elevated`。启动检查发现权限不匹配或无法读取令牌时，在提供 MCP 服务前退出。默认 `inherit` 沿用启动权限。参数不会改变权限。管理员会话使用可信原生程序的绝对路径。

Windows 状态和窗口记录返回进程完整性等级 `integrity_level`，可查询时附带提权状态 `elevated`。窗口返回 `input_restriction:"higher_integrity"` 时可能拒绝输入，等级无法读取时返回 `unknown`。未标注限制也无法保证输入成功。`cloaked:true` 表示 DWM 隐藏了窗口，画面可能过时。缺少 `cloaked` 表示状态未知。

macOS 在“系统设置 → 隐私与安全性”中为系统显示的宿主或可执行程序授予**辅助功能**和**屏幕录制**权限。修改权限后重启 MCP。`computer_status` 检查权限，不弹出授权窗口。终端与 Agent 客户端的权限归属可能不同，应验证实际启动路径。升级后可能需要重新授权。[发布签名说明](development.zh-CN.md#发布)

Windows 应运行在目标用户的交互式会话中。`computer_status` 报告能力标志和显示器边界。即使能力标志为 `true`，UIPI 仍可能阻止向以管理员权限运行的应用发送输入。不支持锁屏、UAC 安全桌面或无人值守服务会话中的交互。

## 工具

默认 `--tools core` 提供八个工具。`--tools all` 额外启用十一个旧版快照、输入和批处理工具。已有 1.x 客户端可在启动参数末尾加上 `"--tools", "all"` 后重连。默认使用 `computer_act` 代替单项输入工具，使用 `computer_run` 代替固定快照批处理。按桌面截图操作时用 `space:"desktop_image"`。最近一次桌面截图的裁剪和缩放映射独立于窗口图片，显示器布局变化后失效。

| 工具                 | 用途                       |
| -------------------- | -------------------------- |
| `computer_status`    | 检查权限与显示器           |
| `computer_window`    | 列出和管理窗口             |
| `computer_app`       | 启动应用、打开文件或网址   |
| `computer_observe`   | 读取控件树、捕获窗口或桌面 |
| `computer_find`      | 查找控件并为截图编号       |
| `computer_act`       | 单步操作、等待、读取或截图 |
| `computer_run`       | 逐步实时定位并执行工作流   |
| `computer_clipboard` | 读取或替换系统剪贴板文本   |

用 `computer_app` 打开一个资源，不传命令行参数。`launch` 支持 Windows 可执行文件名、macOS 应用包标识或应用绝对路径。`open_file` 要求绝对路径，`open_url` 支持 HTTP(S)。例如 `{"action":"launch","resource":"notepad.exe","wait_for":{"by_app":"notepad.exe"},"observe_after":{"screenshot":true}}`。请使用窗口列表中实际的应用名或 ID。匹配包括已有窗口。打开请求被接受后，等待或观察失败会记录在 `observation_error`。重新启动前先检查已有窗口。

用 `computer_find({"annotate":true})` 获取编号 JPEG 和随后的未标记原图。最多显示 64 个互不重叠的编号。请用 `target.ref` 操作控件，`badge` 为标签起点。查看细节时，在 `computer_observe` 指定截图区域，将 `scale` 设为 2、3 或 4。放大在截图后、OCR 前完成，每边最多 2560 像素。可直接使用放大后的图片坐标。

用 `computer_clipboard({"action":"read"})` 读取纯文本，或用 `{"action":"write","text":"Ada"}` 将**剪贴板全部格式**替换为文本。UTF-8 上限为 1 MiB。清空后写入失败可能导致剪贴板为空。请另行发送粘贴快捷键，服务不会恢复之前的内容。

### 实时工作流

批量修改可见属性时，在 `computer_run` 中为每个字段写一步 `{"action":"edit","point":{"x":300,"y":120},"text":"15","submit":true}`。它双击目标点（传 `count:1` 可单击）、全选、输入文本，并按需回车。只用于已确认的可编辑字段。每个键盘阶段前都会核对活动窗口。已聚焦的字幕框可用 `{"action":"paste","text":"清晨"}`，把剪贴板全部格式替换为文本并发送粘贴快捷键。不会恢复原剪贴板，下一次替换前请先核对结果。两种动作均使用物理输入，接受 1 到 65536 个 UTF-8 字节，中断时先检查 `steps[].phase` 和 `delivery`。

#### Windows 视觉模式

此模式为自动添加工具前缀的客户端额外提供 `clipboard`，作为 `computer_clipboard` 的别名。两者共用同一实现，每次操作选用其中一个即可。

给主要按图操作的客户端追加启动参数 `--visual`。先调用 `computer_observe({"desktop":true})` 或 `{"screenshot_only":true}`。这两种显式请求始终返回所选范围的完整画面并建立差异基准。有参考图片时，实时指针步骤省略 `space` 会直接使用最近图片的像素，包括返回的局部变化图。桌面图未指定窗口时操作可见桌面。指定窗口后仍核对窗口边界和命中目标。显式 `space` 优先。没有图片时仍使用窗口相对坐标。

输入成功后，`computer_act` 和 `computer_run` 自动返回一次最终画面变化，末步为观察或等待时除外。先检查 `observation.visual_diff`，再决定是否另行截图。桌面裁剪图的下一次比较仍覆盖原始裁剪范围。用 `"observe_after":{"off":true}` 跳过反馈，或用 `"observe_after":{"desktop":true}` 获取新桌面图。显式后续观察选项会替换自动行为。常规启动保留 1.3.1 的默认设置。

在 `computer_act` 或 `computer_run` 中用 `observe_after` 同步核验结果，可少一次模型往返。观察视频编辑器后，可按下例点击并查看弹窗。

```json
{
  "action": "click",
  "window_id": "<image_input 中的 window_id>",
  "space": "image",
  "point": { "x": 140, "y": 80 },
  "observe_after": { "screenshot_only": true, "follow_popup": true }
}
```

空对象返回最后一个窗口的控件树。`screenshot:true` 同时返回控件树和 JPEG，`screenshot_only:true` 跳过控件遍历。Windows 的 `visual_diff:true` 与 `computer_observe` 共用基准帧。核对固定区域时可用桌面坐标指定 `region`，并按需指定 `max_width`。Windows 窗口截图支持 `capture_engine`。窗口操作后可用 `follow_popup:true` 跟随直属活动弹窗或返回所属窗口，不同时传裁剪区域，也不会切换到无关前台应用。打开较慢的对话框时请显式等待 `dialog`。后续观察失败会保留步骤回执并返回 `observation_error`。

将截图返回的 `image_input` 内各字段放到指针步骤顶层，例如 `{"action":"click","window_id":"…","space":"image","point":{"x":140,"y":80}}`。缩放图和局部变化图都直接使用图上像素。桌面图片使用 `desktop_image`，不传窗口 ID。省略 `space` 时仍使用相对于所选窗口的原始坐标。弹窗出现后重新观察。工作流截图和编号图片也提供此提示。

坐标越界时，`error.point_context` 返回被拒绝的点、坐标空间和当前窗口边界。若窗口相对坐标按桌面坐标解释会落在窗口内，`if_screen_use_window_point` 提供换算后的局部坐标供核对。拖动失败时可从 `path_index` 检查被拒绝的路径点，索引从零开始。Windows 的 `target_obscured` 可报告遮挡窗口 ID 和归属关系。遇到同进程弹层时，先把 `error.suggested_region` 作为 `region` 传给 `computer_observe` 并设置 `desktop:true`，确认后再决定如何操作。服务不会自动转发输入。

`computer_find({"text":"保存"})` 是按 `target.text` 子串搜索的简写，可搭配 `target.role`，不能与编号或不同的搜索文本同用。单步和工作流的按键都支持 `["esc"]` 和 `["escape"]`。

用 `computer_act({"action":"point","target":{"name":"Save"},"duration_ms":1200})` 在 Windows 可见目标上显示可穿透点击的指引，鼠标位置保持不变。也可指定坐标、命名模板或 OCR 文字。圆环和箭头在下一步前或取消时消失。时长 100 到 3000 毫秒，默认 1000 毫秒。回执为 `mode:"guide"` 和 `delivery:"not_delivered"`，表示没有派发输入。

Windows 的 `mode:"shared"` 适用于不带组合键的点击和滚动。优先使用语义或可用的后台路径。需要物理输入时，先检查 60 毫秒内是否有输入活动，按住鼠标按钮、修饰键或 Escape 时停止。派发后，指针仍在目标位置且按钮已松开才恢复原位置。核实恢复成功时返回 `pointer_restored:true`。检测到接管后以 `user_takeover` 停止工作流。点击或滚动可能已经送达，请核对 `delivery`。这些检查按步骤执行，无法持续全局急停，也不能阻止应用改变焦点。

Windows 可用 `capture_engine:"auto"` 在捕获前选源。已识别的 Chromium/Electron、WPF、Qt、WinUI 和游戏窗口类使用 WGC，其他窗口使用 PrintWindow。可见屏幕观察使用 GDI，支持跨屏区域。也可按来源显式指定 `wgc`、`print_window`、`gdi` 或 `dxgi`。自动选择依据窗口类提示，失败不会换源重试。观察结果或视觉步骤会报告实际使用的引擎。省略该选项时沿用原有捕获行为。`computer_find` 设置 `annotate:true` 时及 `ocr_text` 定位时也可指定窗口引擎。

Windows 可重复调用 `computer_observe({"window_id":"…","visual_diff":true})`，或用 `desktop:true` 比较桌面。该模式只比较图片，不与 OCR、放大或控件筛选组合。首次返回 `baseline` 全图。之后比较 JPEG 编码前的采样 RGB 像素。`changed` 返回变化范围及周围 12 像素，`unchanged` 不附图。输入时直接使用返回裁剪图的坐标。无新图时，实时图片操作仍沿用最近实际返回的图片。

`visual_diff` 对象包含上一次视觉快照 ID、完整区域和尺寸、变化像素数和比例（0 到 1）。`change_bounds` 和 `image_bounds` 表示变化和 JPEG 在完整采样图中的位置，外层 `region` 将返回图片映射到桌面。会话在内存中保留最多四份基准，总计不超过 32 MiB。来源、几何位置、采样尺寸改变或基准被淘汰时重新返回全图。普通截图不会推进比较基准。

非活动窗口支持后台消息时，`auto` 可用它操作唯一匹配的窗口图像模板和 OCR 文字。DXGI 匹配描述的是可见屏幕，要求使用物理输入。

对于没有无障碍名称的 Windows 图标，可用 `{"action":"save_template","template_id":"export","region":{"x":120,"y":150,"width":24,"height":24}}` 保存有辨识度的原始分辨率图像。区域使用整数桌面像素。进程在内存中保留最近八个命名模板，每个最大 256×256。同名保存会替换旧模板。

显示缩放比例不同时，查找、等待或指针动作可加上 `"template_scales":[1,1.25,1.5,2]`。每项相对于保存时的尺寸，默认 `[1]`。最多八个比例，范围 0.5 到 3。取整后相同的尺寸只搜索一次。首个匹配报告 `scale`，不同尺寸的匹配也计入歧义判断。缩放无法补偿主题改变或图标重新绘制带来的差异。

用 `{"action":"find_image","template_id":"export","tolerance":3}` 定位图标，或用 `{"action":"wait","until":"image","template_id":"export"}` 等待它出现。每个像素的 RGB 各通道都须在容差内，默认容差为零。可用 `region` 缩小范围。找到后，`steps[].template.bounds` 返回首个匹配的桌面矩形，发现第二个匹配时标记 `multiple:true`。click、move、scroll 支持 `template_id`，执行前重新查找并使用唯一匹配的中心点。DXGI 搜索的是可见屏幕，不能用于后台模板点击。

在 Windows 10 1903 及以上系统中，可用 `computer_observe({"window_id":"…","screenshot_only":true,"capture_engine":"wgc"})` 捕获合成渲染的应用窗口。系统可能显示捕获边框。WGC 按实际画面边界映射图片，可能不含不可见的窗口缩放边缘。请使用返回图片的坐标。`wgc` 和 `dxgi` 均可显式用于视觉等待、颜色查询和截图步骤，操作结束后关闭捕获。引擎不可用时返回错误，不切换来源。

Windows 可用 `computer_observe({"desktop":true,"capture_engine":"dxgi"})` 启用 DXGI 桌面复制。窗口观察需同时设置 `screenshot:true` 和 `capture_mode:"screen"`。`screenshot` 步骤和 `changed`、`stable` 等待指定 `capture_engine:"dxgi"` 时同样采样**屏幕可见内容**，包括遮挡窗口。区域须位于单个未旋转的显示器内并使用整数像素。等待结束前复用同一捕获会话。驱动缺失、输出不支持或会话失效时返回错误。省略引擎时沿用默认捕获路径。

Windows 可用 `{"action":"pixel","point":{"x":45,"y":90}}` 读取窗口原始像素，支持窗口相对、归一化、屏幕和窗口图片坐标。`{"action":"find_color","color":"#FF790A","tolerance":2}` 统计匹配数。`{"action":"wait","until":"color","color":"#FF790A","region":{"x":100,"y":150,"width":32,"height":20}}` 等待颜色出现。可选搜索区域使用窗口内的整数桌面像素。容差为各通道允许的最大差值，范围 0 到 255，默认 0。`steps[].pixels` 返回 `count` 及按行扫描时首个匹配点的实际颜色 `color` 和桌面坐标 `point`。这些操作读取 JPEG 压缩前的窗口捕获像素，应用返回空白帧或旧帧时结果可能有误。

Windows Unicode Edit 和 RichEdit 控件可用 `{"action":"insert","target":{"role":"edit","name":"Notes"},"text":"First\nSecond"}`。它用一条可撤销的后台消息替换选区或在插入点写入，不改剪贴板。可编辑组合框和数值框要求唯一可写编辑子控件。请求最多支持 65536 个 UTF-8 字节，控件自身可能限制长度或拒绝修改。返回 `delivered_unverified` 时可用 `read` 核实。替换整个值用 `fill`，逐字符发送用 `type`。

当原文和选区位置均在 65535 个 UTF-16 单元内时，`insert` 回读原生控件并与完整预期内容比较。匹配时返回 `delivered_verified`，不匹配则以 `action_unverified` 停止工作流并保留 `delivered_unverified`。选区位置超出范围或初始文档过长时保留未核实状态。不会重复输入。

滚动到初始窗口可视区域出现指定控件，可用 `{"steps":[{"action":"scroll","point":{"x":200,"y":200},"delta_y":-3}],"repeat":{"max":8,"until":{"name":"Advanced"}}}`。首次执行前及每轮结束后检查条件，首次命中则无需输入。每轮从初始窗口开始，按执行顺序返回步骤。截断且未命中时返回 `incomplete_search`，达到上限时返回 `repeat_limit` 和已完成的回执。所有轮次共用 32 步、三个截图检查点和 15 秒预算。

`computer_run` 支持 1 到 32 步，开始前检查参数结构，每步执行时重新定位。首步默认使用请求指定的窗口或活动窗口，后续步骤沿用上一步结果窗口，可通过步骤内的窗口条件或编号切换。以下示例适用于带有所属导出对话框的 Windows 应用。

```json
{
  "by_title": "Report",
  "steps": [
    { "action": "click", "target": { "name": "Export" } },
    { "action": "wait", "until": "dialog" },
    { "action": "wait", "until": "enabled", "target": { "name": "File name" } },
    { "action": "fill", "target": { "name": "File name" }, "value": "report.csv" },
    { "action": "screenshot" }
  ]
}
```

`wait` 配合实时控件条件支持 `present`、`absent`、`focused`、`enabled`。截断的控件树无法证明控件消失。窗口条件包括 `window`（出现）、`closed`（准确 ID 消失）、`dialog`（同进程阻塞窗口或当前活动的所属窗口）。无法获取所属关系时请显式指定窗口。

`changed` 和 `stable` 从等待开始比较窗口采样，限宽 640 像素。Windows 比较未压缩像素，macOS 比较 JPEG。至少 250 毫秒未变化视为稳定。视觉等待和截图步骤可用桌面坐标指定窗口内的 `region`，裁剪范围以外的变化会被忽略。

默认超时 5000 毫秒，最长 10000 毫秒，整个请求共 15 秒。Windows 的 `read` 每步最多返回 4000 字符。最多三个截图步骤，JPEG 按顺序返回，最终图片排在其后。失败保留已完成步骤的回执和截图，继续前检查从零开始的 `stopped_at` 和 `delivery`。没有回滚或重放。

使用 `computer_act({"action":"click","target":{"name":"Save","role":"button"}})` 或 `{"action":"fill","target":{"ref":2},"value":"Ada"}`，无需快照 ID。实时查询须唯一匹配。窗口选择条件与 `computer_find` 相同，ref 自带窗口。结果的 `steps[0]` 包含窗口 ID、执行方式和派发状态。加上 `observe_after:{"screenshot":true}` 返回新控件树和 JPEG。

- 普通控件点击时，`auto` 优先使用控件提供的 `invoke`、`legacy_invoke`，对已知二态复选框可切换状态。`fill` 使用 `set_value` 或控件提供的 `legacy_set_value`。可从 `steps[].method` 查看实际语义动作。要设置确定状态，请显式使用 `check` 或 `uncheck`。
- Windows 指定控件的 key/type 使用后台消息。对非活动窗口，点击、移动、滚动和拖动可自动使用后台消息。组合按键、screen 和桌面坐标、建议前台操作的框架不走自动后台指针路径。屏幕捕获图片不能用于后台坐标。可显式指定 `physical`、`semantic` 或 Windows `background`，不会重试。未指定控件的键盘输入要求活动窗口。
- 支持控件列出的动作、代表 set_value 的 `fill`，以及 click、move、scroll、drag、key、type。坐标操作用 `point` 代替 target，拖动使用 `path`。space 默认相对窗口，`normalized` 每轴取 [0,1)，`screen` 使用所选窗口内的桌面坐标。`image` 使用该窗口最近的截图。保留最近八个窗口的坐标变换，输入和控件搜索后仍可用。窗口捕获随移动重新定位。窗口缩放或屏幕捕获目标移动后请刷新。
- 跨窗口物理输入用 `space:"desktop"`，不要指定窗口或组合按键。每个点须落在显示器内，支持负坐标。下一步未指定窗口时使用活动窗口。

用 `computer_find({"by_app":"notepad.exe","target":{"name":"Save","role":"button"}})` 查找唯一窗口中的控件，省略窗口条件时使用活动窗口。可组合精确名称、角色、Windows 自动化 ID 和区分大小写的文本子串。遍历预算 `max_elements` 在名称精确匹配前生效，默认 200，最大 1000。通过 `truncated` 判断搜索是否完整。

将返回的编号传给 `{"target":{"ref":1}}` 可重新定位控件，输入或观察其他窗口后仍可用。新编号搜索替换该窗口的编号，会话保留最近八个窗口。Windows 核对运行时标识，macOS 在 AX 标识变化后可按唯一名称和角色重新定位。搜索会替换旧接口的可操作快照。

### 快照工具和通用选项

下表列出 `--tools all` 中保留的 1.x 接口。状态、窗口和观察选项同样适用于默认工具集。

| 工具                  | 用途                               |
| --------------------- | ---------------------------------- |
| `computer_status`     | 平台、权限或能力检查、显示器坐标   |
| `computer_window`     | 列出、激活、移动和调整窗口         |
| `computer_observe`    | 有界无障碍树及可选 JPEG 截图       |
| `computer_read`       | 分段读取 Windows 控件文本          |
| `computer_background` | 显式发送 Windows 窗口消息          |
| `computer_action`     | 后台操作按钮、文本框和复选框       |
| `computer_click`      | 点击快照元素或图片坐标             |
| `computer_move`       | 移动鼠标到图片坐标，可选悬停       |
| `computer_type`       | 在当前焦点插入 Unicode 文本        |
| `computer_key`        | 发送一组组合键                     |
| `computer_scroll`     | 在快照图片坐标处滚动               |
| `computer_drag`       | 在快照图片坐标中直线或连续路径拖动 |
| `computer_batch`      | 批量操作控件或连续绘制多笔         |
| `computer_wait`       | 等待窗口或无障碍文本匹配           |

先调用 `computer_window({"action":"list"})`，再将准确的 `window_id` 传给 `computer_observe`。后台观察与无障碍动作无需激活窗口或截图。需要向窗口发送物理输入时，先激活目标再重新观察。截图坐标相对于返回图片，左上角为 `(0, 0)`。`region` 和窗口边界使用桌面坐标，macOS 为逻辑点，Windows 为 DPI 感知像素，由服务完成转换。

`computer_window` 最多列出 512 个可见、非最小化的应用窗口。`by_app` 忽略大小写精确匹配返回的 `app` 或已有的 `app_id`，`by_title` 忽略大小写匹配标题子串。可组合筛选条件以缩小列表范围。`activate` 和 `move` 要求唯一匹配，或单独提供精确 `window_id`。多个匹配返回 `ambiguous_window`。窗口 ID 是原生窗口身份的不透明引用，窗口在改名后仍可枚举时，ID 保持稳定。

Windows 列表传 `include_minimized:true` 可查找最小化窗口。`minimize`、`maximize`、`restore`、`show_noactivate`、`topmost`、`not_topmost`、`close` 的筛选范围包括最小化窗口，建议使用精确 ID。返回的窗口在对应状态为真时包含 `minimized`、`maximized`、`topmost`。可用 `show_noactivate` 请求恢复窗口且不主动激活，再重新观察。`close` 投递关闭请求后返回 `delivered_unverified`，请检查后续提示或取消情况。

macOS 浮动工具面板作为独立窗口列出。应按面板自身的 `window_id` 和截图观察和操作。应用处于前台时，非键盘焦点面板可返回 `mouse_active:true`、`active:false`。激活操作可确认这一可接收鼠标的状态，无须让面板取得键盘焦点；键盘输入仍要求 `active:true`。

### 控件筛选与文本读取

窗口控件树中的 `capabilities` 提供可操作元素数、可获取的框架名和建议方式。`partial:true` 表示筛选、深度限制或截断后的样本。差异观察的摘要基于当前完整的有界结果。Windows 可用 `automation_id` 区分大小写精确筛选 UIA 控件（最多 512 字节）。该值可能重复，操作仍使用返回的 `element_id`。

Windows 返回 `class_name`，结合 UIA 框架推断 `app_kind` 和 `preferred_pointer_mode`。`background_input:"limited"` 是兼容性提示。优先使用控件列出的动作。`interactive_only:true` 筛选可操作控件，`visible_only:true` 排除 UIA 标记为屏幕外的元素，两者均无法确认物理点击路径无遮挡。窗口观察返回最多八个同进程直属弹窗 `popups`，超出时标记 `popups_truncated`。核实模态阻塞窗口后，使用 `recommended_window_id` 单独观察该窗口。

Windows 的 `role` 筛选同时支持本地化原生角色和稳定的 `control_type`（如 `button`、`check_box`、`combo_box`、`list_item`）。精简模式按稳定类型过滤，适用于不同界面语言。

Windows 上向 `computer_read` 传 `snapshot_id` 和 `element_id` 可读取文档、标签或字段的当前文本。读取保留快照，排除密码控件。`source` 标明 `text_pattern`、`win32`、`value` 或 `name`。`offset` 从零开始按 Unicode 码点计数。`max_chars` 默认 4000，范围 1～16000。返回 `next_offset` 时可继续读取。达到 65536 字符上限时即使 `truncated:true` 也不再提供下一页。两次读取间内容可能变化。

### 后台无障碍动作

从控件的 `available_actions` 中选择动作。未返回该字段表示没有发现受支持的动作。复选框状态明确时还会返回 `checked`。使用最新窗口快照及其中的元素 ID。例如，要确保复选框已勾选，可用以下参数调用 `computer_action`。

```json
{
  "snapshot_id": "<snapshot_id>",
  "element_id": "<element_id>",
  "action": "check",
  "observe_after": {}
}
```

- `check` 要求勾选，`uncheck` 要求取消勾选。混合状态的复选框不提供这两项动作。
- `set_value` 替换可读、可写的非密码文本框的全部内容，传 `value:""` 可清空。当前值已被截断的字段不提供该动作。应用对直接赋值和逐键输入的处理可能不同。
- Windows 的 `combo_box` 或 `list` 提供 `select` 时，传入非空 `value`，按完整选项文字忽略大小写唯一匹配。支持标准 Win32 不可编辑下拉列表，无需展开，也支持可通过 UIA 读取选择的标准单选列表框。两种动作的 `value` 最多 1,024 个 UTF-16 码元，不能包含 NUL。
- `invoke` 触发按钮命令。请观察后续界面确认效果。

服务会重新检查原窗口和控件，拒绝受模态窗口阻挡、目标已变化或动作不可用的请求。目标可以被其他窗口遮挡。Windows 显式 `focus` 请求键盘焦点，可能激活目标窗口。动作不会回退到物理输入。应用自身仍可能弹出对话框或改变焦点。菜单快照、桌面截图和纯截图快照无法提供动作目标。

成功和工具报错时都应检查 `delivery`。`not_delivered` 表示未派发，包括返回 `already_satisfied:true` 的成功请求。跳过写入时原快照仍可用，直到新观察替换它。`delivered_verified` 表示已回读并确认字段值、勾选、选择或展开状态。`delivered_unverified` 表示系统已接受动作，效果尚未确认，成功的 `invoke` 也返回此状态。`unknown` 表示动作可能已送达应用。投递不确定或效果未验证时，先重新观察，再决定是否重复操作。`action_unavailable` 表示控件未提供该动作，`action_unverified` 表示回读结果与预期不符。

可选的 `observe_after:{}` 会在成功后重新读取原窗口的无障碍树，包括跳过写入的情况。传 `observe_after:{"screenshot":true}` 还会附带窗口 JPEG。后续观察使用默认筛选条件和图片设置。下一次输入使用新的 `observation.snapshot_id`。后续观察失败时，动作回执会附带 `observation_error`。

Windows 在支持的列表项、选项卡、树项和单选按钮上提供 `select`。直接选择项目，无需传值，可能替换已有选择。支持的树项和组合框提供 `expand` 和 `collapse`。这些操作回读 `selected` 或 `expanded`。提供 `legacy_invoke` 的按钮使用 MSAA 默认动作，返回 `delivered_unverified`。展开列表可能改变焦点。

Windows 支持按控件能力触发具名链接、菜单项、分裂按钮和以省略号结尾的命令。用 `observe_after:{}` 查看弹窗。`scroll_into_view` 请求滚动到控件，效果未验证。`set_range` 为滑块和数值框设置有限数值字符串。可编辑组合框可能提供 `set_value`。`legacy_set_value` 和 `legacy_select` 显式通过 MSAA 写入文本和选择项目。请检查值、选中状态或焦点。`focus` 可能激活目标窗口，要求后台操作时请避免使用。

Windows 标准按钮和自动复选框向父窗口发送原生命令通知。应用对通知与物理点击的响应可能不同。

### 批量控件操作

使用窗口控件树调用 `computer_batch` 可执行 1～32 个控件动作。例如 `steps` 可传 `[{"op":"set_value","element_id":"<field>","value":"Ada"},{"op":"check","element_id":"<box>"}]`。同一批使用一份快照，每步复核目标并报告 `delivery`。可连续执行命令。未验证的命令执行后若有新 Windows 弹窗，下一步会停止，已识别的弹窗见 `popup`。需要判断或后续目标变化时拆分批次。Windows 可用 `read` 和 `element_id` 读取当前前 4,000 个字符，或用 `wait_text` 和 `element_id` 等待该范围出现区分大小写的 `text` 子串，`timeout_ms` 可设为 1～10,000，默认 5,000。两者在 `steps[].read` 返回结果，无输入操作。遇错在从零开始的 `stopped_at` 处停止，已完成动作不会回滚。检查结果再继续。用 `observe_after:{}` 获取一次新控件树。绘图笔画须单独成批。

可混用控件步骤和 `click`（图片 `point`，可选 `button`、`count`）、`type`（`text`，1～4,096 字节）、`key`（`keys` 数组）。每个输入步骤指定 `mode`。`foreground` 要求窗口已就绪，键盘支持组合键，可传 `focus_name` 和 `timeout_ms`。Windows `background` 使用窗口截图坐标或原生键盘目标 `element_id`，按键限一个非修饰键。`auto` 对指定 ID 的 Windows 键盘目标和兼容窗口截图（推荐后台，或无建议且未激活）选择后台，其他情况选择物理输入。服务报告所选模式，输入步骤不会主动激活窗口或重试。用 `observe_after:{"wait_for":{"role":"button","text":"完成","timeout_ms":2000}}` 等待匹配控件，返回筛选后的观察或模态阻塞窗口。Windows 还支持 `automation_id`。超时默认 5,000 毫秒，最大 10,000 毫秒。后续观察失败保留步骤回执。

### Windows 后台消息

Windows 的 `computer_background` 直接发送窗口消息，不移动系统鼠标或注入物理按键。优先选择控件已列出的动作。传当前 `snapshot_id` 和 `op`。`click`（左、中、右键，次数为 1 或 2）、`move`（可传 `hover_ms`，最多 3,000 毫秒）或 `scroll`（沿用滚轮增量）使用 `capture_mode:"window"` 图片客户区内的 `point`，排除屏幕截图和菜单。`drag` 使用同一控件客户区内 2～128 点的 `path`，可选 `duration_ms`（100～3,000，默认 500）。`move` 发送移动消息后等待，部分应用要求物理悬停。`observe_after:{}` 返回新的窗口控件树。`type` 需要可写原生字段、可编辑组合框、数值框或 RichEdit 文档 的 `element_id` 和 `text`（1～4096 字节，无 NUL）。复合字段需要唯一可见且可写的 Edit 子控件。`key` 向这些控件或原生列表、树、组合框、选项卡、网格、文档发送一个非修饰键 `key`，不支持组合键。输入字符用 `type`。应用可能改变焦点或忽略消息。成功返回 `delivery:"delivered_unverified"`。派发后或收到 `unknown` 时先重新观察，再决定后续操作。服务不会改用物理输入重试。

### 物理输入与快照

```json
{ "window_id": "<window_id>", "screenshot": true }
```

调用 `computer_click` 时提供响应中的 `snapshot_id` 和 `element_id`；若已请求截图，也可改用 `point: {"x": 120, "y": 80}`。两种目标必须且只能提供一种。`computer_type` 与 `computer_key` 要求目标 `window_id` 已激活。文本按应用行为插入当前光标位置或替换当前选区，剪贴板保持不变。替换全文前请显式全选，macOS 为 `["meta", "a"]`，Windows 为 `["ctrl", "a"]`，然后输入文本。

Windows 上，`computer_type` 将每个 LF、CRLF 或单独 CR 作为一次 Enter 按键发送。多行编辑器通常插入换行，其他控件可能提交表单或执行自身的 Enter 操作。

所有窗口与桌面共享一份可操作快照。从 `created_at` 起 60 秒后过期，具体时间见 `expires_at`。新观察替换它，等待或窗口修改会使它失效。输入进入原生发送阶段后会消耗快照，包括结果不确定的原生失败。参数或输入前置条件校验拒绝请求时，快照可能仍可用。遇到 `stale_snapshot` 时，重新观察预期目标，使用新引用和图片坐标。

坐标输入需要当前快照的图片。既要读取控件又要使用图片坐标时，在同一次观察里传 `screenshot:true`。纯语义观察之后，可用新快照中的 `element_id` 点击，或重新获取图片再传坐标。裁剪或缩放后，坐标原点仍是返回图片的左上角。坐标错误会区分缺少截图及超出 `image_width`、`image_height` 两种情况。窗口裁剪越界时，错误会给出桌面坐标中的窗口边界。

调用 `computer_click` 或 `computer_drag` 时将 `observe_after` 设为空对象，即可从 `observation` 取得输入后的窗口观察。在 `observe_after` 中加入 `"screenshot":true` 可附带 JPEG，下一步使用返回的 `observation.snapshot_id` 和本次图像。同一窗口的新截图沿用捕获模式和宽度上限。原裁剪区域相对窗口仍有效时，也会继续沿用。桌面后续观察要求 `"screenshot":true`，沿用桌面区域和宽度上限。

在窗口 `observe_after` 中加入 `focused:true`，可在 `observation.focused` 中获取活动窗口焦点控件的角色、可取得的名称和桌面边界。纯截图观察可以直接附带摘要，无须遍历无障碍树。没有可取得的焦点控件时省略该字段。查询失败时可随观察返回 `observation.focus_error`。

在 Windows 上，后续观察可以跟随输入目标直属的前台窗口，也可以在对话框关闭后返回所属窗口。服务会短暂等待应用处理输入。界面切换较慢时，使用 `computer_wait` 或重新观察。若同时返回 `input_delivered:true` 和 `observation_error`，输入已发送。请先取得新观察，再决定是否重复输入。

在 Windows 上，给 `computer_click` 或 `computer_move` 传入 `capture_transition:{}`，可以在输入前采集可见屏幕的基准帧，输入后继续采样 800 毫秒。`duration_ms` 可设为 100～1,500。`region` 默认为快照区域，可指定单个显示器内、使用整数桌面像素坐标且面积不超过 2,073,600 像素的矩形。建议裁剪到发生变化的区域。该模式可看到覆盖窗口和弹层。macOS 会在输入前返回 `unsupported_operation`。`computer_move` 在发送移动输入后立即开始采样，采样和指定的 `hover_ms` 等待均结束后返回。

`transition.frames` 提供相对输入发送时刻的采样时间，单位为毫秒，并记录相对上一帧的像素变化。`change_bounds` 以缩放后图像的左上角为原点。`transition.key_frames` 给出 JPEG 内各关键帧的下标，从零开始，按从左到右、从上到下排列。采样以每秒 30 次为目标，间隔以实际时间为准。短暂闪烁可能落在两次采样之间。与 `observe_after` 一起使用时，采样结束后执行后续观察，其 JPEG 排在过渡拼图之前，可操作快照来自后续观察。`transition_error` 可与 `input_delivered:true` 及部分已采集的帧一起返回。

Windows 能确认可见菜单归属时，后续观察以 `window.menu:true` 和 `mouse_active:true` 标识菜单。使用 `observe_after:{"screenshot":true}` 会返回菜单矩形范围内的屏幕截图，并标明 `capture_mode:"screen"`。用这张图和快照点击菜单。使用 `observe_after:{}` 会读取菜单的无障碍元素。菜单仍打开时，可将最近一次菜单观察的 `window_id` 传给 `computer_observe` 刷新。菜单归属无法验证但能取得边界时，`observation_error.suggested_region` 提供桌面裁剪范围。可将它作为 `region` 与 `desktop:true` 一起传入，单独观察该区域。

在 Windows 上，使用 `element_id` 点击观察到的弹层控件，控件也可位于主窗口之外。服务在发送鼠标点击前验证弹层归属，并确认实际命中请求的控件。若弹层切换时返回 `stale_snapshot`，请重新观察窗口并使用新引用。对于缺少可验证元素的可见弹层，可观察其周围的小范围桌面区域，并使用该图片的坐标。

在 Windows 上，坐标点击在确认送达后返回 `hit`，包含投递前的 `desktop_point` 和可取得的命中顶层窗口 `window_id`。坐标点击和元素点击都可以传入 `report_hit:true`，额外查询 UI Automation 的 `control`，包括 `role`、可选的 `name` 和桌面坐标 `bounds`。`control_error` 说明为何无法提供控件。传入 `report_hit:false` 可省略 `hit`。通过后续观察确认应用响应。

在 macOS 上，使用 `capture_mode:"screen"` 取得包含已打开菜单的窗口截图。无障碍接口能确认菜单归属时，可在图内用坐标点击菜单或移动鼠标。菜单超出窗口或归属无法确认时，观察可见菜单周围的小范围桌面区域。

操作 Dock、任务栏、无法验证窗口归属的菜单或无窗口桌面时，使用 `computer_observe({"desktop":true})`。该模式返回首个显示器截图，不包含窗口或语义元素。可根据 `computer_status` 的桌面坐标设置 `region`，选择其他显示器或跨显示器截图。桌面坐标输入检查显示器布局，可在没有活动窗口时操作。

`computer_wait` 接受精确 `window_id`，可组合 `text`、`active:true`、`focused:true` 和精确 `focus_name` 条件。两个焦点条件均要求窗口已激活。文本按区分大小写的子串匹配无障碍名称和非密码值。超过 `timeout_ms`（默认 5,000，最多 10,000）仍未匹配时返回 `matched:false`。请求取消和原生错误仍返回错误。

激活会等待窗口焦点或非键盘焦点面板的鼠标就绪状态。激活和键盘准备默认 2,000 毫秒，可通过 `timeout_ms` 设置，最多 10,000。确认超时返回 `activation_failed`，已识别的模态阻塞返回 `window_blocked`。键盘工具的 `auto_activate:true` 与 `focus_name` 共用准备预算。

Windows 可能拒绝前台激活。此时返回 `activation_failed`，并在能识别时附带目标与当前前台窗口 ID。请手动激活目标后重新观察。激活不会通过隐式按键或点击绕过限制。

`window_blocked` 在可取得阻塞窗口 ID 时，将其 `window_id` 放在 `detail` 中。macOS 附属表单是父窗口的子元素，部分模态阻塞会返回说明文字。若阻塞控件没有独立 ID，可观察可见表单或对话框周围的小块桌面区域。

`computer_click`、`computer_scroll` 和 `computer_drag` 支持可选 `hold_keys` 数组，接受不重复的 `ctrl`、`alt`、`shift`、`meta` 和 `space`。组合操作要求窗口快照对应窗口具有 `active:true`。操作结束、取消或失败时释放这些按键。例如，对支持的画布，可在拖动请求中添加 `"hold_keys":["space"]` 执行平移。

`computer_move` 接受 `snapshot_id`、图片坐标 `point` 和可选 `hover_ms`（0～3,000，默认 0）。它移动鼠标，不点击，在指定位置等待悬停时间后返回。坐标、窗口就绪和遮挡校验与其他坐标输入一致，操作消耗快照。之后重新观察以检查提示或菜单，例如 `computer_move({"snapshot_id":"<snapshot_id>","point":{"x":120,"y":80},"hover_ms":600})`。

激活窗口不会选择文本框。打开查找栏或对话框后，应检查观察结果中 `focused` 的元素。`focus_name` 是该控件的无障碍 `name`，控件无名称时省略。该参数等待焦点，不会转移焦点。键盘工具返回 `focus_timeout` 时，会附带目标窗口 ID 和最近观测的控件名称、角色及焦点状态，且未发送输入。`not_active` 错误附带目标窗口和当前激活窗口 ID，包括输入后焦点切换导致的后续观察失败。

`computer_drag` 接受 `from` 和 `to`，或包含起终点的 `path`，共 2～128 个图片坐标点。整条路径为一次持续按下鼠标左键的笔画，各点之间以直线连接，可增加路径点近似曲线。`duration_ms` 为路径总时长，范围 100～3,000，默认 500。按下鼠标前检查全部路径点，取消或失败时释放鼠标。

```json
{
  "snapshot_id": "<snapshot_id>",
  "path": [
    { "x": 100, "y": 100 },
    { "x": 120, "y": 90 },
    { "x": 145, "y": 95 },
    { "x": 165, "y": 115 }
  ],
  "duration_ms": 800,
  "observe_after": { "screenshot": true }
}
```

通过窗口截图确认笔刷和画布后，调用 `computer_batch`。传入该截图的 `snapshot_id` 和 1～8 个 `steps`，例如 `{"op":"drag","path":[{"x":10,"y":20},{"x":40,"y":60}]}`。所有路径都使用同一张图的坐标。每步是一次左键按下到抬起的笔画，含 2～128 个点，可选 `duration_ms`（100～3,000，默认 500）。每批合计最多 256 个路径点，计划拖拽时长最多 6,000 毫秒。

批次发送前校验全部参数，首次进入原生输入时消耗快照，每笔发送前校验窗口和该笔路径的顶点。全部步骤在同一个桌面锁内顺序执行，遇到首个失败即停止，零重试。返回的 `steps` 按输入顺序报告 `status`（`completed`、`failed` 或 `not_run`）和 `input_delivery`（`sent`、`not_sent` 或 `unknown`）。批次中途停止时返回 MCP 工具错误，包含从零开始的 `stopped_at`、错误详情和逐笔结果。此前发送的笔画会保留在应用中。笔画执行期间发生原生失败时，可能已有部分事件送达（`unknown`）。换笔刷或从失败中恢复前，请重新观察。

传入 `observe_after:{"screenshot":true}`，整批成功后返回同一窗口的一张 JPEG 和新 `observation.snapshot_id`。后续观察沿用捕获模式、宽度上限、纯截图设置以及仍可容纳的裁剪区域。若绘图窗口失去输入就绪状态或截图失败，结果保留已完成的步骤，并报告 `observation_error`。

超时或取消后，若服务仍能返回响应，会报告最后确认的执行进度。仍处于原生发送中的笔画可能为 `unknown`。客户端取消或断开连接可能收不到整个响应。无法取得结果时，请先观察画布再继续。

观察支持区分大小写的 `text` 子串、忽略大小写精确匹配的原生 `role`、`region`、`compact:true` 和 `max_depth`（1～64，默认 64）。`compact` 省略无名称、无值且未聚焦的结构容器，继续遍历其后代。不截图时也可用 `region` 筛选相交的语义元素。通过 `root_id` 和当前 `snapshot_id` 可限定子树。

窗口观察可设 `screenshot_only:true`，直接返回 JPEG 和可操作的窗口快照，省去无障碍遍历。该选项隐含 `screenshot:true`，支持 `region`、`max_width` 和 `capture_mode` 等图片设置。语义筛选和差异观察需要遍历无障碍树。同一窗口的 `observe_after` 截图会沿用纯截图模式，坐标输入仍需通过几何和命中校验。

传入最新一次成功观察的 `since_snapshot_id` 可获取差异，要求该观察为窗口模式，且窗口、筛选条件、元素预算及 OCR 设置相同。输入消耗可操作引用后，该观察仍可作为差异基准。此时 `elements` 包含新增和变化节点，移除 `removed_element_ids` 后按 `element_order` 重建当前有界结果。`diff_complete:false` 表示至少一次观察发生截断，节点从结果消失不代表从应用消失。后续操作均须使用新 `snapshot_id`，未变化的元素也一样。原生身份变化表示为删除和新增。差异减少响应大小，不减少原生遍历工作。

截图时可设置 `ocr:true`。macOS 使用本地 Vision 识别英文和简体中文。Windows 可通过 `COMPUTER_MCP_TESSERACT` 指定支持 ALTO 输出的本机 Tesseract 可执行文件绝对路径。`COMPUTER_MCP_OCR_LANG` 默认 `eng`，装有两个语言包时可用 `eng+chi_sim`。`computer_status.ocr` 表示配置状态。Windows 未配置时返回 `unsupported_operation`。

结果包含受 `max_elements` 限制的文本区域、置信度和图片坐标，超出预算时标记 `ocr_truncated`。窗口截图中无名称且无值的控件可获得 `ocr_text`，屏幕截图的识别结果单独返回。与已知密码控件重叠的文字会被省略，截图和筛选观察仍可能包含敏感内容。用 `computer_act({"action":"click","ocr_text":"Export"})` 精确匹配新窗口截图中的唯一文字区域。move 和 scroll 同样接受该字段。Windows 按词返回。

## 限制与行为

- 默认观察 200 个元素，最多 1,000 个。树遍历最多扫描 5,000 个节点，预算为三秒，未完成时返回 `truncated`。名称和值均有长度上限，原生 provider 阻塞可能超出遍历预算。
- Windows 遍历未完成时会返回 `truncation_reasons`。`element_limit`、`node_limit`、`time_limit` 和 `depth_limit` 分别对应元素数、扫描节点数、遍历时限和深度上限。`provider_error` 表示 UI Automation 读取部分树失败。设置 `COMPUTER_MCP_UIA_DIAGNOSTICS=1` 后，每次遍历的首个提供程序错误会写入 stderr，包含失败操作和可取得的 HRESULT。
- 截图默认最大宽度 1,440，可设为 320～2,560，高度不超过 2,560。窗口观察默认 `capture_mode:"window"`，macOS 使用 ScreenCaptureKit，Windows 使用 PrintWindow。`capture_mode:"screen"` 采集可见桌面区域及覆盖窗口，桌面模式固定使用 screen。Windows 应用需支持 PrintWindow 渲染，不会自动降级为屏幕截图。截图以 MCP 图片内容返回，不写入磁盘。窗口源缓冲区及 Windows 屏幕区域最多 4,000 万像素。
- 窗口鼠标输入复核窗口几何位置与就绪状态，元素点击还会复核元素。命中检查覆盖点击、移动、滚动位置及所有拖动路径点。外部变化仍可能与检查发生竞争，路径点之间也不会逐像素检查。命中检查失败返回 `target_obscured`。Windows 的 `detail` 包含原因、桌面点及可用的目标窗口、命中窗口和所属窗口 ID。macOS 可给出命中角色和窗口 ID，或说明无法验证归属的原因。
- 请求预算为 15 秒，包含排队时间。单个工作线程持有用户级文件锁时执行桌面请求。`busy` 表示本进程 16 项队列已满，或其他实例持有锁。原生调用超时后，仍占用工作线程和锁直到返回。
- 点击使用真实鼠标事件。组合键使用虚拟键；macOS 字母与数字快捷键对应 US 键盘物理位置。Unicode 文本插入不依赖这些快捷键。自绘控件可能需要图片坐标和具备视觉能力的 Agent。
- 输入工具成功表示输入已发送、系统调用已接受或目标状态已满足。即使控件状态已验证，也无法保证应用完成预期任务。超时和取消不会触发输入自动重试。
- 服务端报告请求级超时或取消时，会通过 `timing.stage` 与 `timing.elapsed_ms` 返回当前阶段和耗时。确认输入已发送后，若后续观察超时或取消，这两项位于 `observation_error` 中。`computer_status`、`computer_observe` 和 `computer_wait` 会说明本次未发送输入。设置 `COMPUTER_MCP_TIMINGS=1` 可在 stderr 记录阶段耗时与工具名。macOS 截图分为 `capture_shareable_content`、`capture_image` 和 `capture_encode`。如果多个实例使用同一可执行路径且 ScreenCaptureKit 持续阻塞，请停止其他实例，再重启受影响的实例。
- 语义快照省略密码值，截图仍可能包含屏幕上的敏感内容。Agent 应将桌面文本视为不可信输入。

## 用无边记画一张明信片

Codex 使用 GPT-6.2-Sol（high），通过 Computer MCP 操作 macOS「无边记」，为一位未曾谋面的收件人画了这张明信片。

![明信片「愿你一路有光」，画着海边的灯塔和橙色月亮](images/freeform-postcard.png)

原始提示词

> 打开 macOS 的「无边记」，画一张你愿意送给陌生人的明信片。题材和画法都由你决定。
>
> 请不要调整「无边记」的窗口大小。

## 用画图绘制土星旅行海报

Claude Code 使用 `deepseek-flash`（思考强度为 high），通过 Computer MCP 操作 Windows 10 自带的画图，绘制了这张复古旅行海报。海报邀请旅客乘「环帆号」穿过土星环，前往「环港」度假。

![复古土星旅行海报，醒目的土星环下方画着环帆号和目的地「环港」](images/saturn-ringhaven-poster.png)

原始提示词

> 用 Computer MCP 在 Windows 画图里画一张邀请人们去土星度假的复古海报。把土星环画得很醒目，再安排一种你发明的交通工具。海报上的地名也可以自己编。

## 用画图临摹《星夜》

Claude Code 使用 `deepseek-flash`（思考强度为 high），通过 Computer MCP 操作 Windows 10 中已打开的画图窗口，临摹了文森特·梵高的《星夜》。

![画图临摹的《星夜》，画着黄色星点、蓝色旋涡和深色柏树](images/starry-night-paint.png)

原始提示词

> 使用 Computer MCP 在已有的画图窗口里绘制荷兰后印象派画家文森特·梵高的《星夜》（荷兰语：De sterrennacht，英语：The Starry Night），尽最大可能进行还原。注意不要调整画图窗口的大小。
