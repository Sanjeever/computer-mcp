# 开发与发布

[English](development.md)

本文介绍本地构建、验证、架构决定与发布流程。支持平台和桌面权限见 [README](../README.zh-CN.md)。

Go 版本见 [go.mod](../go.mod)，pnpm 版本见 [package.json](../package.json)。开发时使用 [CI](../.github/workflows/ci.yml) 所选 Node.js 主版本的最新补丁版本。`engines` 字段约束已发布的启动器。在目标 OS 和架构上构建原生程序。macOS 需要 Xcode Command Line Tools。Windows 使用 Go 工具链，无需 cgo。

```sh
pnpm install --frozen-lockfile
pnpm build
pnpm build:native
pnpm smoke
```

启动器构建产物为 `dist/cli.js`。macOS 原生程序为 `build/computer-mcp`，Windows 为 `build/computer-mcp.exe`。[pnpm 工作区配置](../pnpm-workspace.yaml) 在源码安装时排除可选平台包，使这些包发布前也能开展开发。

构建后，在本地验证实际安装包。

```sh
pnpm pack:platform
npm pack --pack-destination artifacts --ignore-scripts
pnpm pack:check
```

使用 `artifacts/` 中本次构建的启动器包及当前平台包。`pack:check` 将它们离线安装到临时目录，通过已安装的启动器运行同一套 stdio 冒烟检查。`smoke` 完成 MCP 握手，检查工具数量与只读状态，再关闭 stdin 并在时限内等待进程退出。该检查不发送桌面输入。

## 架构决定

每次观察或等待结束时关闭 WGC 会话、帧池和暂存纹理。小图捕获的主要开销来自创建硬件设备，因此捕获成功后，工作线程将 D3D11 设备和即时上下文保留十秒。到期、失败或退出时由同一线程释放资源，空闲时不抓帧。

遍历会替换原生引用，实时动作在锁定的工作线程上重新查询控件。编号搜索按窗口保留有界的 Go 元数据。工作流复用批处理进度发布机制，原生调用阻塞时仍能返回此前的派发记录。进度包含已完成的截图检查点。

Windows 通过 UIA SelectionItem 和 ExpandCollapse 选择或展开控件。旧式按钮可显式提供 MSAA 默认动作。控件批次在同一个任务中保留初始引用，每步重新核对窗口和控件，尽可能回读状态，在下一步前发布回执。命令可以连续执行。即使后续读取成功，命令本身的回执仍标为未验证。后台消息直接发往已核实的窗口或原生子控件，无需经过物理输入路径。

Windows 精确 ID 和角色查询采用精简的 UIA 属性缓存，仍在原有节点、深度和时间预算内遍历控件视图。命中后读取完整属性并复核筛选条件。宽泛的角色筛选可能让大量节点额外刷新一次，需在同一夹具上对比无筛选观察耗时。

在筛选后解析运行时 ID。独立桌面上的 WinForms 和 WPF 系统菜单项可能返回空 ID。该项属于结果时报告提供程序错误，无关菜单项不应导致唯一编辑框查询被判为有歧义。

Windows 测试中，UIA Toggle 和 BM_CLICK 都曾激活被遮挡的窗口。标准 Win32 按钮和自动复选框直接向父窗口发送有超时限制的 BN_CLICKED 通知。自动复选框先设置目标状态。超时可能留下部分效果，服务不会重放操作。

后端固定在一个 OS 线程上执行，以保证 UIA COM 对象的生命周期。原生 provider 调用可能超出请求时限，工作线程会持有用户级锁直至调用返回，避免操作重叠。[请求限制](usage.zh-CN.md#限制与行为)

`computer_action` 使用保留的 AX 或 UIA 元素。被遮挡的窗口无法通过屏幕命中检查，因此后端直接验证控件所属的原生窗口。macOS 使用 AXPress 或可写的 AXValue。Windows 关闭 UIA AutoSetFocus，使用 Invoke、Value 和 Toggle 模式。Windows 允许触发以省略号结尾的具名命令，包括打开对话框的命令。macOS 仍排除此类名称。Windows 显式聚焦动作可能改变前台窗口。

工作线程在原生写入前将投递标为不确定，系统接受动作后先记录回执，再回读状态。为等待异步更新，文本和复选框验证可在 250 毫秒内重复读取。写入最多执行一次。按钮没有通用的结果判定条件，因此成功的 invoke 仍标为未验证。[动作契约](usage.zh-CN.md#后台无障碍动作)介绍了回执和恢复方式。

`computer_batch` 使用一个任务和一个桌面锁。它在第一笔前计算图片坐标转换，在首次发送时消耗可操作快照，并在任务内保留转换结果。每笔独立校验目标和路径，独立按下、释放鼠标。校验可识别窗口几何与遮挡变化。窗口内部的笔刷和画布属于应用状态，应由调用方在批次之间确认。

进入可能阻塞的原生 provider 前，批次会发布已完成的笔画和当前发送状态。超时响应可以携带这些回执，此时工作线程仍持有桌面锁。最后一次检查取消前，先把即将发送的笔画标为不确定，避免调用方收到 `not_sent` 后该笔仍可能发出。

窗口与元素 ID 跟随原生身份，避免标题或遍历顺序变化后指向错误的输入目标。macOS 在枚举暂时缺失时保留窗口映射，屏幕窗口匹配有歧义时保留 AX 身份。

窗口捕获和屏幕捕获明确区分，因为无遮挡的窗口图像可能与实际输入落点不同。屏幕 OCR 文本可能来自覆盖窗口，因此与原生控件分开返回。Windows 可选用本机 Tesseract 进程，通过标准输入传入 JPEG，从标准输出读取 ALTO XML，无需包标识或将截图写入磁盘。macOS 使用 Vision。[工具契约](usage.zh-CN.md#工具)

Windows 元素点击使用 UIA 报告的桌面物理像素坐标。Windows 10 可能在 HWND 销毁后仍报告 UIA 缓存刷新成功，因此解析元素时也会检查已有的缓存原生句柄。命中其他根窗口时，后端验证它是否通过同进程 owner 链归属目标窗口，并检查该窗口是否包含观察到的元素矩形。UIA 在控件视图内匹配请求的元素，命中图标或文字子节点时可向上找到对应控件。弹层夹具覆盖主窗口之外的控件、无归属的遮挡窗口、弹层内的遮挡控件，以及弹层销毁后的旧控件引用。

Windows 后续观察通过前台 GUI 线程的菜单状态识别原生菜单，通过 owner 链验证无标题的前台弹层。屏幕截图限制在已验证的菜单边界内。服务在观察后和使用菜单快照输入前，再次验证菜单身份和几何。

过渡采集在现有桌面工作线程上采样固定的屏幕区域。Windows 采样复用屏幕截图路径，在每次读取截图结束后、缩放和编码之前记录时间。该时间描述采样时刻，可能与合成器呈现画面的时间不同。帧比较使用缩放后的 RGB 数据，先于 JPEG 编码。任一颜色通道的变化达到 16 时，该像素计为变化。拼图保留首尾帧，并从最多四组中间帧中各选像素变化最多的一帧。

## 验证

WGC 夹具在两种裁剪范围下轮询静止画面，再将蓝色区域改为绿色并复原，检查后续帧是否更新。静止时 WGC 可能不再送帧。等待期间核对窗口状态后可复用该次等待最近成功回读的画面，首帧必须来自捕获源。

设置 `COMPUTER_MCP_PRIVATE_TEST=1` 后执行 `go test ./internal/desktop -run '^TestPrivateDesktopControls$' -count=1 -v`，在独立 Windows 桌面上运行 PowerShell 夹具。访问控件前核对桌面归属和进程身份，测试不切换输入桌面。下表区分原生夹具和路由测试。

测试 Electron 时，将 `COMPUTER_MCP_ELECTRON` 设为独立 Electron 可执行文件的绝对路径，夹具使用本地 HTML 表单和临时配置目录。测试 Qt 时，确保 uv 可用并设置 `COMPUTER_MCP_QT_TEST=1`。首次运行可能为隔离脚本下载 PySide6 Essentials。两个夹具都验证 UIA 动作、回读和筛选查询。操作目标须属于测试专用 Windows 作业对象。

| 对象                 | 覆盖范围                                     | 限制                                 |
| -------------------- | -------------------------------------------- | ------------------------------------ |
| Win32 Edit、RichEdit | 隐藏控件、选区替换、Unicode、撤销和回读      | 未验证被遮挡窗口的焦点行为           |
| WinForms             | 独立桌面、UIA 字段和按钮、原生插入及筛选查询 | 未发送物理输入                       |
| WPF                  | 独立桌面、UIA 字段和按钮、筛选查询           | 虚拟控件可能没有原生编辑框句柄       |
| Qt 和 Electron       | 独立桌面、UIA 字段、按钮、应用结果及筛选查询 | 验证专用表单，第三方应用仍需单独验证 |
| Office               | 暂无独立夹具                                 | 按控件核对可用动作                   |

前台焦点和鼠标保持情况需另行运行交互测试。

Windows 设置 `COMPUTER_MCP_OFFSCREEN_WGC=1` 并运行 `go test ./internal/desktop -run '^TestOffscreenWGC$' -count=1`，可验证真实 WGC 帧，无需捕获显示器。测试在虚拟屏幕外放置不激活的分层窗口，核对原始尺寸和裁剪缩放后的两种颜色。缺少桌面合成的独立桌面可能无法获得 WGC 帧。默认 WARP 测试覆盖 D3D11 纹理回读和 WinRT 帧池创建。DXGI 显示器取帧由需显式启用的交互测试 `TestNativeWindowsGPUCapture` 覆盖。

Windows 下运行 `go test ./internal/desktop ./internal/server -run '^$' -bench 'BenchmarkWindowPixels|BenchmarkVisualCompare' -benchmem -cpu=1` 测量合成 1080p 图像转换和帧比较，不含 PrintWindow 和 MCP 传输时间。默认测试通过隐藏的 Edit 和 RichEdit 控件验证原生选区替换。交互捕获测试仍需显式启用。

启动器冒烟测试核对默认的八个工具。基于快照的原生测试显式使用 `--tools all`。修改工具注册或迁移动作时验证两套接口。

Windows 表单基准对比四次单步操作与一次批处理。测试真实 Agent 时，在空闲桌面的独立测试进程中设置 `COMPUTER_MCP_NATIVE_TEST=1` 和 `COMPUTER_MCP_AGENT_FORM=1`，运行 `go test -count=1 -v ./internal/desktop -run ^TestNativeWindowsAgentForm$`。从不改变前台焦点的独立会话将输出的窗口 ID 交给 Agent，任务为“用 Computer MCP 在该后台窗口输入 fixture、选择 China、勾选复选框并提交一次”。测试窗口在提交时核对字段和选项变更通知，丢失焦点或超出三分钟即失败。每次对比重新启动测试。

`TestNativeWindowsFormWorkflow` 通过 stdio 操作被遮挡的表单，记录启动后的 MCP 调用次数、响应字节数、图片数和耗时。前台测试窗口记录每一次失活，包括短暂切换。对比 Agent 时固定模型、推理强度、客户端、分辨率和任务，单独记录模型轮次、输入输出 Token 和完成情况。

手动启用的 `TestNativeWindowsListWorkflow` 通过 stdio 验证列表选择、连续两次执行命令和状态读取。`TestNativeWindowsFrameworks` 分别启动 WinForms、WPF 专用窗口，用前台夹具遮挡目标，写入字段并调用省略号命令。测试检查应用结果、指针位置和前台失活次数，记录原生流程及角色查询耗时，有自动化 ID 时还记录精确查询耗时。请保持桌面空闲，测试准备阶段可能抢占焦点。上述指标不含模型成本。

macOS 的 `TestNativeBackgroundActions` 和 Windows 的 `TestNativeWindowsBackgroundActions` 在另一个测试窗口位于前台时执行四种动作。请保持鼠标静止。测试检查目标状态、前台焦点、鼠标位置，并验证后端拒绝归属其他窗口的引用。macOS 服务端测试还通过 stdio 验证后台文本替换和后续快照。

[CI](../.github/workflows/ci.yml) 在 Linux 上打包一次启动器，保留入口文件的可执行权限。两个原生任务安装并验证这一份 tarball，再各自上传平台包。macOS 直接运行 Go 测试或 vet 时，沿用 CI 中的部署环境变量。[`build:native`](../scripts/native.ts) 会为原生构建设置部署目标。

[服务端测试](../internal/server/) 中涉及桌面的契约验证使用假后端。[翻译测试](../internal/i18n/i18n_test.go) 检查语言键一致性，[启动器测试](../src/launcher.test.ts) 检查平台包选择和缺包错误。原生交互覆盖范围见 [macOS 桌面](../internal/desktop/integration_darwin_test.go)、[macOS 服务端](../internal/server/coordinates_darwin_test.go)、[Windows 桌面](../internal/desktop/integration_windows_test.go)和 [Windows 截图](../internal/desktop/capture_windows_test.go)夹具测试。

原生 UI 验收应在交互式会话中使用专用测试窗口，覆盖 Unicode 输入、点击、键盘选择、滚动、拖动、截图、焦点拒绝及失效引用。多种缩放比例与副显示器须分别验证后，才能宣称相应配置已验证。不要在自动化测试中向个人应用发送输入。

macOS 沿用 CI 的部署环境变量，串行运行夹具测试包。

```sh
COMPUTER_MCP_NATIVE_TEST=1 go test -p 1 -v ./internal/desktop ./internal/server
```

Windows 在交互式桌面会话中运行桌面夹具测试包。

```powershell
$env:COMPUTER_MCP_NATIVE_TEST = "1"
go test -p 1 -v ./internal/desktop
Remove-Item Env:COMPUTER_MCP_NATIVE_TEST
```

测试期间保持桌面空闲，让夹具窗口保持焦点。Windows 夹具可在准备阶段点击已确认属于自身的编辑控件以获取前台焦点。macOS 缺少辅助功能或屏幕录制权限时，夹具会报告跳过原因。托管 CI 不启用交互夹具，也不验证权限归属或签名升级。

Windows 截图夹具验证编辑控件的像素更新，并对照专用 WPF 窗口的窗口截图和屏幕截图。WPF 夹具使用 Windows PowerShell，会随测试结果记录渲染层级和 DPI。

macOS 的 `stdio drawing batch` 用例以两种方式发送同样的 8 笔、256 个路径点。一种是逐笔调用带 `observe_after` 的 `computer_drag`，另一种是调用一次 `computer_batch`。用例读取夹具事件验证笔画顺序和独立性，并记录首次观察之后的调用数、JPEG 数和耗时。`TestNativeWindowsDrawingBatch` 通过 Windows stdio 服务使用裁剪和缩放后的窗口及屏幕截图，检查每笔独立的按下、拖拽和释放序列、最终桌面坐标以及后续 JPEG。

Windows 测试机没有 Go 工具链时，可复制 `go test -c ./internal/desktop` 生成的桌面测试程序，以及同一份源码构建的原生服务。运行夹具前，将 `COMPUTER_MCP_TEST_BINARY` 设为服务的绝对路径。后续观察夹具通过 stdio 服务验证所属对话框、Win32 右键菜单和无标题所属弹层。

`TestNativeWindowsClickTransition` 和 `TestNativeWindowsMoveTransition` 通过 stdio 向专用 Win32 画布发送鼠标输入，检查是否采集到基准帧和输入发送后的可见像素变化，并记录实际样本数和采样跨度。

## 发布

根 [package.json](../package.json) 的版本是唯一来源，原生构建嵌入该版本。同步更新它和两个 `optionalDependencies` 版本，再运行 `pnpm install --lockfile-only`。添加 `docs/releases/X.Y.Z.md` 和 `docs/releases/X.Y.Z.zh-CN.md`，记录用户可见变化、升级说明和实际验证。版本、日志和锁文件变更一同提交。GitHub Release 使用英文日志作为正文。

在仓库根目录运行 `node --import=tsx scripts/release.ts check vX.Y.Z` 核对发布输入。可以在发布提交上运行 [CI](../.github/workflows/ci.yml) 获取构建产物。提交进入 `main` 并准备公开后，推送 `vX.Y.Z` 标签。[Release 工作流](../.github/workflows/release.yml) 先校验标签、版本、平台依赖、日志和 `main` 历史，再调用 CI。

### 首次发布

1. 创建 GitHub 的 `npm` environment，允许 `v*` 标签部署。可设置审批人，让发布任务等待标签产物验收。如果维护者审批自己发起的部署，保留自审权限。参见 [GitHub 部署保护规则](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments)。
2. 为启动器和两个平台包建立所有权。包名尚未出现在 npm 时，以 scope 所有者身份登录，对各个已验证的引导 tarball 执行 `npm stage publish <tarball> --access public --tag bootstrap`。引导版本须与正式版不同，暂存会占用该版本号。npm 会公开 `0.0.0-stage` 占位版本，引导 tarball 留在待审队列。参见 [npm 暂存发布](https://docs.npmjs.com/staged-publishing/)。
3. 在**三个包各自的设置**中添加 GitHub Actions Trusted Publisher，填写所有者 `Sanjeever`、仓库 `computer-mcp`、工作流 `release.yml`、environment `npm`，并开启 **Allow npm publish**。在首次 OIDC 成功发布前两天内完成配置。参见 [npm Trusted Publishers](https://docs.npmjs.com/trusted-publishers/)。
4. 在 macOS 和 Windows 的交互式桌面验收最终安装包，检查实际客户端的启动路径，以及由系统处理的权限授予。如果启用了审批，在发布任务等待时下载同一标签运行的 `release-assets`。使用 tarball 前，从标签对应的检出目录执行 `node --import=tsx scripts/release.ts verify vX.Y.Z <目录>` 核对清单。

若占位包无法配置 OIDC，可用标签运行中 `release-assets` 的同一批 tarball 执行一次认证发布。先暂存并批准两个原生包，再暂存并批准启动器，正式版使用 `latest` 标签。发布任务核对 npm 摘要后公开 GitHub Release。手工发布的版本没有工作流自动生成的 npm provenance。正式版上线后，拒绝仍待审的引导版本。下一次 OIDC 发布前配置或刷新 Trusted Publisher。

### 发布与恢复

发布任务下载 `release-assets` 并核对其中的清单，用三个 tarball 创建或恢复 GitHub Release 草稿。通过 npm OIDC 和 provenance 先发布两个原生包，再发布启动器，随后公开 Release。在两个受支持平台上分别运行 `npx -y @sanjeever/computer-mcp@X.Y.Z --version` 验证从 registry 安装，再通过客户端接入并调用 `computer_status`。

发布失败时，在原运行中使用 **Re-run failed jobs**，复用原始 `release-assets`。脚本跳过在 npm 上与原 tarball 摘要相同的版本，并补传草稿中缺失的附件。查询错误、附件未完成或摘要不符，以及 npm 版本摘要冲突都会停止发布。删除未完成的草稿附件前先核实状态。如果原产物过期或 npm 已有同版本的不同字节，先核对已发布内容，必要时准备新版本。npm 版本不可覆盖。

[平台打包脚本](../scripts/platform.ts)会随预编译二进制附上第三方许可。发布工作流目前省略 Apple Developer ID 签名与公证、Windows Authenticode 签名。应实测签名升级时能否保留授权，再将其写为受支持行为。
