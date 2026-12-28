# User guide

[Computer MCP](../README.md) · [简体中文](usage.zh-CN.md)

This guide covers client configuration, desktop permissions, and the tool contract. See the [README](../README.md) for supported platforms and a quick start.

## Connect

### Codex

Add this block to `~/.codex/config.toml`. Set `COMPUTER_MCP_LANG` under `[mcp_servers.computer.env]` if you want to use Simplified Chinese. [Codex MCP configuration](https://learn.chatgpt.com/docs/extend/mcp?surface=cli)

```toml
[mcp_servers.computer]
command = "npx"
args = ["-y", "@sanjeever/computer-mcp"]
```

If Codex on Windows cannot launch `npx`, use this block instead.

```toml
[mcp_servers.computer]
command = "cmd.exe"
args = ["/d", "/s", "/c", "npx", "-y", "@sanjeever/computer-mcp"]
```

### Other MCP clients

To use the published npm package, configure a client that accepts `mcpServers`.

```json
{
  "mcpServers": {
    "computer": {
      "command": "npx",
      "args": ["-y", "@sanjeever/computer-mcp"],
      "env": { "COMPUTER_MCP_LANG": "en" }
    }
  }
}
```

On Windows, clients that cannot launch `npx.cmd` directly can use `"command": "cmd"` and prefix the `args` above with `"/d", "/s", "/c", "npx"`.

### Language and launch options

English is the default. Set `COMPUTER_MCP_LANG` to `zh-CN` for Simplified Chinese tool descriptions and application errors. The command-line option `--lang zh-CN` overrides the environment setting. Tool names, fields, and error codes stay unchanged. Desktop text, native diagnostics, and SDK validation errors retain their original language.

Append `@<version>` to the package name to pin a release. To run a source build, set `command` to the absolute path to the native executable and remove the `npx` arguments. [Build from source](development.md)

## Permissions

Windows uses the privileges of the process that starts the native stdio server. For an administrator-only task, an operator can explicitly start a trusted, isolated MCP host with Windows administrator approval and configure the absolute path to a verified local binary. Check `computer_status.elevated` and close that session when finished. All tools in an elevated host can inherit its privileges. The server never requests elevation or installs a privileged service.

For separate Windows sessions, use `--windows-session standard` in the ordinary host and `--windows-session elevated` in the operator-approved administrator host. The startup check rejects a mismatched or unreadable token before serving MCP. The default `inherit` keeps the launcher's privileges. This flag never changes privileges. Use an absolute path to a trusted binary for the elevated session.

Windows status and window records report process `integrity_level` and, when known, `elevated`. A window with `input_restriction:"higher_integrity"` may reject input. An unreadable level yields `unknown`. A missing restriction does not guarantee access. `cloaked:true` means DWM hides the window and its image may be stale. Missing `cloaked` means unknown.

On macOS, grant **Accessibility** and **Screen Recording** access in System Settings → Privacy & Security to the host or executable shown by macOS. Restart the MCP process after changing permissions. `computer_status` checks access without opening consent dialogs. Test the actual launch path because permission attribution can differ between Terminal and agent clients. Upgrades can require granting permission again. See [release signing](development.md#release).

On Windows, run in the target user's interactive session. `computer_status` reports capability flags and display bounds. UIPI can prevent input into elevated applications even when the flags are true. Lock screens, UAC secure desktops, and unattended service sessions are outside the supported interaction contract.

## Tools

The default `--tools core` exposes eight tools. Use `--tools all` to add the eleven older snapshot, input and batch tools. Existing 1.x clients can append `"--tools", "all"` to their argument list and reconnect. The default replaces individual input tools with `computer_act` and replaces fixed-snapshot batches with `computer_run`. For physical input based on a desktop screenshot use `space:"desktop_image"`. Its latest crop and resize mapping stays separate from window images and expires on a display layout change.

| Tool                 | Purpose                                    |
| -------------------- | ------------------------------------------ |
| `computer_status`    | Check access and displays                  |
| `computer_window`    | List and manage windows                    |
| `computer_app`       | Launch apps and open files or URLs         |
| `computer_observe`   | Read a tree or capture a window or desktop |
| `computer_find`      | Locate controls and number a screenshot    |
| `computer_act`       | Act, wait, read or capture one checkpoint  |
| `computer_run`       | Execute a sequence with live target lookup |
| `computer_clipboard` | Read or replace system clipboard text      |

Use `computer_app` to open one resource without command-line arguments. `launch` accepts a Windows executable name, macOS bundle identifier or absolute application path. `open_file` requires an absolute path and `open_url` accepts HTTP(S). For example, `{"action":"launch","resource":"notepad.exe","wait_for":{"by_app":"notepad.exe"},"observe_after":{"screenshot":true}}`. Use the actual app name or ID from the window list. Matching includes existing windows. A wait or observation failure appears in `observation_error` after the open request was accepted. Check for an existing window before relaunching.

Use `computer_find({"annotate":true})` for a numbered JPEG followed by its unmodified original. Up to 64 non-overlapping badges are shown. Use `target.ref` to act. The optional `badge` position is the label origin. To magnify fine details, request a screenshot region with `scale` 2, 3 or 4 in `computer_observe`. The region is scaled after capture and before OCR. Output is limited to 2560 pixels per side. Use the enlarged image coordinates directly.

Use `computer_clipboard({"action":"read"})` for plain text or `{"action":"write","text":"Ada"}` to replace **all clipboard formats** with text. The limit is 1 MiB of UTF-8. A failed write after clearing can leave the clipboard empty. Paste separately with a key chord. The server does not restore previous contents.

### Live workflows

For several visible property fields, put one `{"action":"edit","point":{"x":300,"y":120},"text":"15","submit":true}` step per field in `computer_run`. This double-clicks the point (use `count:1` for a single click), selects all, types the new text and optionally presses Enter. Use it only for a confirmed editable field. The active window is checked before each keyboard phase. For a focused caption field use `{"action":"paste","text":"Morning"}` to replace all clipboard formats with text and send the paste shortcut. Previous clipboard contents are not restored. Check the result before replacing the clipboard again. Both actions use physical input and accept 1–65536 UTF-8 bytes. If interrupted, inspect `steps[].phase` and `delivery` before continuing.

#### Windows visual mode

This profile also advertises `clipboard` as an alias of `computer_clipboard` for clients that prefix tool names. Both call the same implementation. Use just one name per operation.

Append `--visual` to the launch arguments for an image-driven client. Begin with `computer_observe({"desktop":true})` or `{"screenshot_only":true}`. These explicit requests always return a fresh full view of the requested area and seed the diff baseline. With a reference image, omitted `space` on live pointer steps uses the latest image pixels, including a returned patch. An unqualified desktop image point addresses the visible desktop. Supplying a window selector keeps window bounds and hit checks. Explicit `space` always wins. Without an image, window-relative coordinates still apply.

After a successful input, `computer_act` and `computer_run` automatically return a final visual update unless the last step is itself an observation or wait. Check `observation.visual_diff` before requesting another image. For a desktop crop, the next comparison still covers the original crop. Use `"observe_after":{"off":true}` to skip feedback or `"observe_after":{"desktop":true}` for a fresh desktop view. Explicit follow-up options replace the automatic behavior. The regular launch profile retains its 1.3.1 defaults.

Use `observe_after` on `computer_act` or `computer_run` to check a result without a separate model turn. For example, after observing a visual editor:

```json
{
  "action": "click",
  "window_id": "<window_id from image_input>",
  "space": "image",
  "point": { "x": 140, "y": 80 },
  "observe_after": { "screenshot_only": true, "follow_popup": true }
}
```

An empty object returns the final window tree. Use `screenshot:true` for a tree and JPEG or `screenshot_only:true` to skip traversal. On Windows, `visual_diff:true` shares the baseline with `computer_observe`. For a fixed area specify `region` in desktop coordinates and optionally `max_width`. Window screenshots support `capture_engine` on Windows. Use `follow_popup:true` without a crop after a window action to follow an active, directly owned dialog or return to its owner. An unrelated foreground window is never substituted. For slower changes wait for `dialog` explicitly. A failed follow-up returns `observation_error` alongside the original step receipts.

Copy the fields of `image_input` into a pointer step, for example `{"action":"click","window_id":"…","space":"image","point":{"x":140,"y":80}}`. Use the pixel coordinates as shown, even for a resized image or a cropped patch. Desktop images use `desktop_image` without a window ID. Omitting `space` still means native coordinates relative to the selected window. Refresh after a popup opens. Checkpoint and numbered images also include this hint.

For out-of-window input, `error.point_context` includes the rejected point, coordinate space and current window bounds. If a window-relative point would fit as a desktop coordinate, `if_screen_use_window_point` gives the corresponding local point for review. A rejected drag can report its zero-based `path_index`. On Windows, `target_obscured` can identify the covering root and its relationship to the target. For a same-process overlay, inspect `error.suggested_region` with `computer_observe` using `desktop:true` before deciding whether to act. The server does not redirect input.

Use `computer_find({"text":"Save"})` as shorthand for a `target.text` substring search. It can narrow `target.role` but cannot accompany a ref or conflicting text. Key actions accept either `["esc"]` or `["escape"]`, including inside workflows.

Use `computer_act({"action":"point","target":{"name":"Save"},"duration_ms":1200})` to show a click-through Windows guide at a visible target without moving the mouse. A point, named template or OCR text also works. The ring and arrow disappear before the next step or on cancellation. Duration is 100–3000 ms, default 1000. The receipt reports `mode:"guide"` and `delivery:"not_delivered"` because no input was sent.

Windows `mode:"shared"` accepts click and scroll without held keys. It prefers semantic and eligible background routes. If physical input is needed, the worker checks for 60 ms of inactivity and rejects held mouse buttons, modifiers or Escape. After dispatch it restores the original position only if the pointer is still at the intended location and the buttons are up. A confirmed return sets `pointer_restored:true`. A detected takeover stops the workflow with `user_takeover`. Inspect `delivery` because the click or scroll may have reached the app. These are per-step checks. They do not provide a continuous global stop or prevent focus changes.

Use `capture_engine:"auto"` on Windows to select a source before capture. Known Chromium/Electron, WPF, Qt, WinUI and game window classes use WGC. Other windows use PrintWindow. Visible screen observations use GDI, including multi-display regions. You can explicitly select `wgc`, `print_window`, `gdi` or `dxgi` for the corresponding source. Selection uses class hints and never retries another engine. The resolved engine is reported in the observation or visual step. Omitting the option retains the original capture behavior. Window engines also work with `computer_find` when `annotate:true` and with `ocr_text` targets.

On Windows, repeat `computer_observe({"window_id":"…","visual_diff":true})` or use `desktop:true` for the screen. This image-only mode excludes OCR, magnification and control filters. The first result is a `baseline`. Later results compare sampled RGB pixels before JPEG compression. `changed` returns the bounding crop with 12 pixels of surrounding context. `unchanged` returns no image. Use the returned crop's own coordinates for input. When no image arrives, a live image action still uses the last image actually sent.

The `visual_diff` object includes the previous visual snapshot ID, full region and dimensions, changed pixel count and fraction (0–1). `change_bounds` and `image_bounds` locate the change and the JPEG in the full sampled image. The outer `region` maps the returned JPEG to the desktop. The session retains up to four baselines totaling at most 32 MiB in memory. A different source, geometry or sampled size, or eviction, starts a new baseline. A normal screenshot does not advance the comparison.

When an inactive window supports background messages, `auto` can use them for unique window-template and OCR matches. DXGI matches describe the visible screen and require physical input.

For a Windows icon without an accessible name, save a distinctive native-resolution crop with `{"action":"save_template","template_id":"export","region":{"x":120,"y":150,"width":24,"height":24}}`. Use whole desktop pixels. The process retains eight named templates up to 256×256 each in memory. Reusing a name replaces the crop.

For different display scaling, add `"template_scales":[1,1.25,1.5,2]` to a search, wait or pointer action. Each ratio is relative to the saved size. The default is `[1]`. Supply up to eight ratios from 0.5 to 3. Equal rounded sizes are searched once. The first match reports `scale`. Matches at distinct sizes also count toward ambiguity. Resampling does not compensate for theme changes or redrawn icons.

Use `{"action":"find_image","template_id":"export","tolerance":3}` to locate the crop or `{"action":"wait","until":"image","template_id":"export"}` to wait for it. Each RGB channel of every pixel must match within tolerance (default zero). An optional `region` limits the search. The first desktop rectangle appears in `steps[].template.bounds` when found. A second match sets `multiple:true`. Click, move and scroll accept `template_id` and recheck for a unique match before using its center. DXGI searches sample the visible screen and cannot drive a background template click.

On Windows 10 version 1903 or later, try `computer_observe({"window_id":"…","screenshot_only":true,"capture_engine":"wgc"})` for a composited application window. Windows may show a capture border. WGC maps the image to the actual frame bounds, which can exclude invisible resize margins. Use the returned image coordinates. Both `wgc` and `dxgi` also work as explicit sources for visual waits, color queries and screenshot steps. Capture closes at the end of the operation. An unavailable engine returns an error without switching sources.

On Windows use `computer_observe({"desktop":true,"capture_engine":"dxgi"})` for DXGI Desktop Duplication. A window observation needs `screenshot:true` and `capture_mode:"screen"`. A `screenshot` step or a `changed` or `stable` wait with `capture_engine:"dxgi"` also samples the **visible screen**, including covering windows. Use a whole-pixel region on one unrotated display. The wait reuses its capture session until it returns. A missing driver, unsupported output or lost session returns an error. Omit the engine for the usual capture path.

On Windows, `{"action":"pixel","point":{"x":45,"y":90}}` reads one native window pixel. Use window-relative, normalized, screen or window-image coordinates. `{"action":"find_color","color":"#FF790A","tolerance":2}` counts matches. `{"action":"wait","until":"color","color":"#FF790A","region":{"x":100,"y":150,"width":32,"height":20}}` waits for a match. The optional search region uses whole desktop pixels inside the selected window. Tolerance is the maximum difference per channel (0–255, default 0). `steps[].pixels` reports `count` and the first match's actual `color` and desktop `point` in row order. These operations inspect the window capture before JPEG compression. Applications that return blank or stale frames can give misleading results.

For Windows Unicode Edit or RichEdit controls, use `{"action":"insert","target":{"role":"edit","name":"Notes"},"text":"First\nSecond"}`. This sends one undoable selection replacement or inserts at the caret, without changing the clipboard. Editable combo boxes and spinners require one writable edit child. The request accepts up to 65536 UTF-8 bytes. A control can impose a smaller limit or reject a change. Check the result with `read` after `delivered_unverified`. Use `fill` to replace the whole value and `type` for character messages.

When the original text and selection offsets fit within 65535 UTF-16 units, `insert` compares the complete expected contents with a native readback. A match returns `delivered_verified`. A mismatch stops the workflow with `action_unverified` and preserves `delivered_unverified`. An out-of-range selection or larger starting document leaves delivery unverified. The input is never repeated.

To scroll until a control enters the initial window's viewport, use `{"steps":[{"action":"scroll","point":{"x":200,"y":200},"delta_y":-3}],"repeat":{"max":8,"until":{"name":"Advanced"}}}`. The filter runs before the first pass and after each pass. A match can skip all input. Each pass starts in the initial window. Results list steps in execution order. A truncated miss stops with `incomplete_search`. Exhaustion returns `repeat_limit` with completed receipts. All passes together have the same 32-step, three-checkpoint and 15-second limits.

`computer_run` accepts 1–32 steps. It checks argument shapes before starting and resolves targets at each step. The first step uses the request window or the active window. Later steps inherit the last result window. Override with a step selector or a numbered ref. For example, on a Windows app with an owned export dialog:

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

`wait` accepts `present`, `absent`, `focused` or `enabled` with live control filters. A truncated tree cannot prove absence. Window conditions include `window` (appears), `closed` (exact ID disappears) and `dialog` (same-process blocker or active owned window). Use an explicit selector when ownership is unavailable.

Use `changed` or `stable` to compare window samples from the start of the wait. Samples are limited to 640 pixels wide. Windows compares uncompressed pixels and macOS compares JPEGs. Stability requires at least 250 ms without a change. Pass a desktop-coordinate `region` within the window to limit visual waits and screenshot steps to a crop. Changes outside the crop are ignored.

Timeout defaults to 5000 ms, maximum 10000. The whole request has 15 seconds. Each Windows `read` returns up to 4000 characters. Up to three screenshot steps return JPEGs in order, followed by any final image. Errors retain completed receipts and images. Check zero-based `stopped_at` and `delivery` before continuing. No rollback or replay.

Use `computer_act({"action":"click","target":{"name":"Save","role":"button"}})` or `{"action":"fill","target":{"ref":2},"value":"Ada"}` without a snapshot ID. A live query must have one unambiguous match. Use a window selector as in `computer_find`. A ref supplies its own window. The response includes `steps[0]` with window ID, mode and delivery. Add `observe_after:{"screenshot":true}` for a fresh tree and JPEG.

- For a plain control click, `auto` prefers advertised `invoke`, then `legacy_invoke`, or the opposite state for a known binary checkbox. `fill` uses `set_value` or the advertised `legacy_set_value`. Inspect `steps[].method` for the chosen semantic action. Use explicit `check` or `uncheck` for a desired state.
- Windows uses messages for targeted key/type and can route click, move, scroll and drag to inactive windows without activation. Automatic pointer routing excludes held keys, screen and desktop points, and frameworks marked foreground-only. A screen-capture image cannot supply background points. Use explicit `physical`, `semantic` or Windows `background` to pin a route. No retries. Untargeted keyboard input requires an active window.
- Use any advertised control action, `fill` for set_value, or click, move, scroll, drag, key and type. Pass `point` instead of target for coordinates, or `path` for drag. The default space is window-relative. `normalized` uses [0,1) per axis, `screen` uses desktop coordinates inside the selected window. `image` uses that window's latest screenshot. The last eight window transforms survive input and tree searches. Window captures follow a move. Refresh after resizing or moving a screen capture.
- For physical input across windows use `space:"desktop"` without a window selector or held keys. Every point must be on a display. Negative coordinates are valid. The next unqualified step uses the active window.

Use `computer_find({"by_app":"notepad.exe","target":{"name":"Save","role":"button"}})` to search a unique window or omit the window selector for the active one. Combine exact name, role, Windows automation ID and a case-sensitive text substring. The traversal budget (`max_elements`, default 200, maximum 1000) applies before exact name matching. Check `truncated` on incomplete searches.

Pass `{"target":{"ref":1}}` with a returned number to look up the control again, even after input or observing other windows. Each new numbered search replaces that window's numbers. The session retains eight windows. Windows checks runtime identity. macOS can rebind a unique named role after AX IDs change. A search replaces the legacy actionable snapshot.

### Snapshot tools and shared options

The following table covers the 1.x interface available with `--tools all`. The status, window and observation options also apply to the core tools.

| Tool                  | Purpose                                                   |
| --------------------- | --------------------------------------------------------- |
| `computer_status`     | Platform, permission/capability checks, display bounds    |
| `computer_window`     | List, activate, move and resize windows                   |
| `computer_observe`    | Bounded accessibility tree and optional JPEG screenshot   |
| `computer_read`       | Read a range of Windows control text                      |
| `computer_background` | Send explicit Windows control or mouse messages           |
| `computer_action`     | Operate buttons, fields and checkboxes in the background  |
| `computer_click`      | Click a snapshot element or image point                   |
| `computer_move`       | Move the mouse to an image point, optionally hover        |
| `computer_type`       | Insert Unicode text at the current focus                  |
| `computer_key`        | Send one keyboard chord                                   |
| `computer_scroll`     | Scroll at a snapshot image point                          |
| `computer_drag`       | Straight or continuous path drag in snapshot image points |
| `computer_batch`      | Run control actions or draw consecutive strokes           |
| `computer_wait`       | Wait for a window or matching accessibility text          |

Start with `computer_window({"action":"list"})`, then call `computer_observe` with an exact `window_id`. Background observation and accessibility actions need no activation or screenshot. For physical window input, activate the target and observe it again. Screenshot coordinates use the returned image, with `(0, 0)` at its top left. `region` and window bounds use desktop coordinates: logical points on macOS, DPI-aware pixels on Windows. The server converts between these spaces.

`computer_window` lists up to 512 visible, non-minimized application windows. Use the returned `app` or `app_id` when present for `by_app` (case-insensitive exact match) and a case-insensitive title substring for `by_title`. Combine these filters to narrow a list. For `activate` and `move`, select a unique match or supply an exact `window_id` by itself. Multiple matches return `ambiguous_window`. Window IDs are opaque references to native identity and survive title changes while the window remains discoverable.

On Windows set `include_minimized:true` on list to find minimized windows. The actions `minimize`, `maximize`, `restore`, `show_noactivate`, `topmost`, `not_topmost` and `close` include minimized windows in selector matching. Prefer an exact ID. Check `minimized`, `maximized` and `topmost` on the returned window (true flags only). Use `show_noactivate` to request a normal window without activation before observing it. `close` posts a close request and returns `delivered_unverified`. Check for prompts or cancellation.

macOS floating tool panels are listed as separate windows. Observe and interact with their own `window_id` and image. A non-key panel may report `mouse_active:true` while `active:false` when its application is frontmost. Activation can confirm this mouse-ready state without giving the panel keyboard focus; keyboard input still requires `active:true`.

### Finding controls and reading text

Window trees include `capabilities` with a count of actionable elements, an optional framework and a recommended method when known. `partial:true` marks a filtered, depth-limited or truncated sample. A diff summarizes the current bounded observation. On Windows use `automation_id` for a case-sensitive exact UIA filter (up to 512 bytes). IDs can repeat. Use the returned `element_id` to act.

Windows reports `class_name` and uses it and UIA framework hints to suggest `app_kind` and `preferred_pointer_mode`. Treat `background_input:"limited"` as a compatibility hint. Prefer advertised actions. `interactive_only:true` selects actionable controls and `visible_only:true` excludes UIA offscreen elements. Neither proves a clear physical click path. Window observations include up to eight same-process owned `popups`, `popups_truncated` on overflow and a `recommended_window_id` for a verified modal blocker. Observe it separately.

On Windows, `role` matches either the localized native role or the stable `control_type` (e.g. `button`, `check_box`, `combo_box`, `list_item`). Compact filtering uses the stable type across UI languages.

On Windows, pass `snapshot_id` and `element_id` to `computer_read` for current document, label or field text. It preserves the snapshot and excludes password controls. `source` identifies `text_pattern`, `win32`, `value` or `name`. `offset` counts Unicode code points from zero. `max_chars` defaults to 4,000 (1–16,000). Continue at `next_offset` when present. At the 65,536-character boundary, `truncated:true` can have no continuation. Content can change between reads.

### Background accessibility actions

Choose an action listed in the element's `available_actions`. An omitted list means no supported action was found. Checkboxes with a known binary state also report `checked`. Use the latest window snapshot and the element ID from that snapshot. For example, to ensure a checkbox is on, call `computer_action` with these arguments.

```json
{
  "snapshot_id": "<snapshot_id>",
  "element_id": "<element_id>",
  "action": "check",
  "observe_after": {}
}
```

- `check` and `uncheck` request a specific state. A mixed checkbox state has no binary action.
- `set_value` replaces a readable, writable, non-password field. Pass `value:""` to clear it. A clipped field is ineligible. Applications may handle replacement differently from typing.
- On a Windows `combo_box` or `list` offering `select`, pass a nonempty `value` for a unique exact option label (case-insensitive). This works on standard non-editable Win32 dropdown lists without opening them, and on standard single-selection list boxes with readable UIA selection. Both actions limit `value` to 1,024 UTF-16 code units without NUL.
- `invoke` asks a button to run its command. Inspect the resulting UI to confirm the effect.

The server checks the original window and control again. It rejects blocked windows, changed targets and unavailable actions. The target can be covered. The explicit Windows `focus` action requests keyboard focus and can activate the target. Actions never fall back to physical input. The application can still open a dialog or change focus. Menus, desktop images and screenshot-only snapshots cannot supply action targets.

Check `delivery` on results and tool errors. `not_delivered` means no dispatch, including successful requests with `already_satisfied:true`. A skipped write preserves the snapshot unless a new observation replaces it. `delivered_verified` confirms the requested field, checkbox, selection or expansion state. `delivered_unverified` means the provider accepted the action without a confirmed effect, including successful `invoke` calls. `unknown` means dispatch may have reached the app. Reobserve before deciding whether to repeat an uncertain or unverified action. `action_unavailable` indicates a missing capability. `action_unverified` indicates that readback did not match.

Optional `observe_after:{}` returns a fresh tree from the original window after success, including skipped writes. Use `observe_after:{"screenshot":true}` for a window JPEG too. The observation uses default filters and image settings. Use its new `observation.snapshot_id` for subsequent input. A follow-up failure returns `observation_error` alongside the action receipt.

Windows advertises `select` on supported list items, tabs, tree items and radio buttons. Select the item itself without a value. This can replace an existing selection. Use `expand` or `collapse` on supported tree items and combo boxes. These actions read back `selected` or `expanded`. A button offering `legacy_invoke` uses the MSAA default action and returns `delivered_unverified`. Opening a list can change focus.

Windows commands include named links, menu items, split buttons and labels ending in an ellipsis when supported. Use `observe_after:{}` to discover dialogs. `scroll_into_view` requests scrolling (unverified). `set_range` takes a finite numeric string for sliders and spinners. Writable combo boxes may offer `set_value`. `legacy_set_value` and `legacy_select` explicitly use MSAA for text and item selection. Check the resulting value, selection or focus. Do not use `focus` during background-only work.

Standard Windows push buttons and auto checkboxes send a native command notification to their parent. Applications can respond differently to a notification and a physical click.

### Batching control actions

Use `computer_batch` with a window tree for 1–32 control actions. Example steps are `[{"op":"set_value","element_id":"<field>","value":"Ada"},{"op":"check","element_id":"<box>"}]`. Each step revalidates its target from the same snapshot and reports `delivery`. Consecutive commands are allowed. After an unverified command, a new Windows popup stops the next step and appears under `popup` when identified. Split at decisions or changes to remaining targets. On Windows use `read` with `element_id` for up to 4,000 current characters or `wait_text` with `element_id`, a case-sensitive `text` substring and optional `timeout_ms` (1–10,000, default 5,000) to poll that range. Both return `steps[].read` without dispatching input. Failures stop at zero-based `stopped_at` without rollback. Inspect results before continuing. Use `observe_after:{}` for one fresh tree. Drawing strokes form a separate batch.

Mix `click` (image `point`, optional `button` and `count`), `type` (`text`, 1–4,096 bytes) and `key` (`keys` array) with control steps. Specify `mode` on each input. `foreground` requires a ready window and accepts keyboard chords and optional `focus_name` with `timeout_ms`. Windows `background` uses window-capture points or a native keyboard `element_id` and one non-modifier key. `auto` uses background for Windows keyboard targets with IDs and compatible window captures (background recommendation or inactive window with no preference). Otherwise it selects physical input. The server reports the chosen mode, never activates the window for these steps and never retries. Use `observe_after:{"wait_for":{"role":"button","text":"Done","timeout_ms":2000}}` to poll for a matching control and return a filtered observation or a modal blocker. Windows also accepts `automation_id`. Default timeout 5,000 ms, maximum 10,000. Follow-up errors preserve step receipts.

### Windows background messages

Windows `computer_background` sends window messages without moving the system pointer or injecting physical keys. Prefer advertised actions. Pass a fresh `snapshot_id` and `op`. For `click` (left/right/middle, count 1 or 2), `move` (optional `hover_ms` up to 3,000) or `scroll` (normal wheel deltas), use a `point` inside the client area of a `capture_mode:"window"` image. Screen captures and menus are ineligible. For `drag` use a 2–128 point `path` within one client control and optional `duration_ms` (100–3,000, default 500). `move` sends a mouse move and waits, applications may require physical hover. Use `observe_after:{}` for a new window tree. For `type`, supply `element_id` of a writable native field, editable combo, spinner or RichEdit document and `text` (1–4,096 bytes, no NUL). Composite fields require one visible writable Edit child. `key` sends one non-modifier `key` to those controls or a native list, tree, combo, tab, grid or document. Use `type` for characters. No chords. The application can take focus or ignore messages. Success means `delivery:"delivered_unverified"`. After dispatch or `unknown`, observe before deciding on further input. There is no physical retry.

### Physical input and snapshots

```json
{ "window_id": "<window_id>", "screenshot": true }
```

Pass that response's `snapshot_id` and an `element_id` to `computer_click`, or use `point: {"x": 120, "y": 80}` when a screenshot was requested. Provide exactly one target. `computer_type` and `computer_key` require an active `window_id`. Text is inserted at the current caret or replaces the current selection according to application behavior; the clipboard is unchanged. To replace all text, explicitly select it first: `["meta", "a"]` on macOS or `["ctrl", "a"]` on Windows, then type.

On Windows, `computer_type` sends each LF, CRLF, or standalone CR as one Enter keystroke. Multiline editors normally insert a line break; other controls may submit a form or perform their usual Enter action.

All windows and the desktop share one actionable snapshot. It expires 60 seconds after `created_at`, at the returned `expires_at` time. A new observation replaces it, and a wait or window mutation invalidates it. An input attempt consumes it once it reaches native dispatch, including an uncertain native failure. A request rejected during argument or input-precondition validation can leave it usable. After `stale_snapshot`, observe the intended target again and use the new references and image coordinates.

Point input requires the current snapshot's image. Set `screenshot:true` in the same observation when you need both controls and image coordinates. After a tree-only observation, you can click an `element_id` from the new snapshot or request a fresh image for point input. The origin is the top-left corner of that image, including after cropping and resizing. Invalid point errors distinguish a missing screenshot from a point outside `image_width` and `image_height`. For a window crop outside the target, the error gives the window's bounds in desktop coordinates.

Pass `observe_after` as an empty object on `computer_click` or `computer_drag` to return the next window observation under `observation`. Add `"screenshot":true` inside `observe_after` for JPEG content and use the returned `observation.snapshot_id` and image for the next action. A new screenshot of the same window reuses the capture mode and width limit. It reuses the previous crop relative to the window when it still fits. Desktop follow-up requires `"screenshot":true` and reuses the desktop region and width limit.

On Windows, the follow-up can observe a foreground window directly owned by the input target, or return to the target's owner after its dialog closes. The server briefly waits for the application to process the input. For slower transitions, use `computer_wait` or observe again. If `input_delivered:true` is paired with `observation_error`, the input was sent. Obtain a fresh observation before deciding whether to repeat it.

On Windows, pass `capture_transition:{}` to `computer_click` or `computer_move` to sample the visible screen just before input and for 800 ms afterward. `duration_ms` accepts 100–1,500. `region` defaults to the snapshot's region and can be overridden with a whole-pixel desktop rectangle on one display, up to 2,073,600 source pixels. Crop to the area that changes. Overlapping windows and popups are visible in this mode. macOS returns `unsupported_operation` before input. On `computer_move`, sampling starts as soon as the move is sent, and the tool returns after both sampling and any requested `hover_ms` wait.

`transition.frames` reports sample times in milliseconds relative to input dispatch and changes from the previous sample. `change_bounds` is relative to the top left of a scaled frame. `transition.key_frames` contains zero-based frame indices in JPEG tile order, left to right, then top to bottom. Sampling targets 30 samples per second and actual intervals vary. Short flashes may fall between samples. When combined with `observe_after`, the follow-up runs after sampling. Its JPEG comes before the transition JPEG, and only the follow-up observation has an actionable snapshot. `transition_error` can accompany `input_delivered:true` and partial frames.

Add `focused:true` to a window `observe_after` to return `observation.focused` with the active window's focused control role, available name, and desktop bounds. A screenshot-only follow-up can return this summary with the image without traversing the accessibility tree. An unavailable focused control is omitted. A failed lookup can return `observation.focus_error` alongside the observation.

When Windows can verify a visible menu's owner, the follow-up identifies it with `window.menu:true` and `mouse_active:true`. With `observe_after:{"screenshot":true}`, it returns a screen capture of the menu rectangle and uses `capture_mode:"screen"`. Use that image and snapshot to click the menu. With `observe_after:{}`, it requests the menu's accessibility elements. To refresh the latest menu observation while the menu is open, pass its `window_id` to `computer_observe`. If a menu cannot be verified, `observation_error.suggested_region` contains a desktop crop when the bounds are available. Pass it as `region` with `desktop:true` to inspect it separately.

On Windows, use `element_id` for an observed popup control, including one outside the main window. The server verifies the popup's ownership and that the hit matches the requested control before sending a mouse click. After `stale_snapshot` during a popup transition, observe the window again and use the new references. For a visible popup without a verified element, observe a small desktop region around it and use that image's coordinates.

On Windows, coordinate clicks return `hit` after confirmed delivery, with the pre-dispatch `desktop_point` and the hit's top-level `window_id` when available. For either coordinate or element clicks, use `report_hit:true` to also query the UI Automation `control` with `role`, optional `name`, and desktop `bounds`. `control_error` explains an unavailable control. Set `report_hit:false` to omit `hit`. Use a subsequent observation to check how the application responded.

On macOS, observe an open menu with a window screenshot using `capture_mode:"screen"`. Coordinate clicks and mouse moves can target a menu inside the image when accessibility confirms it belongs to that window. If the menu extends outside the window or its owner cannot be verified, observe a small desktop region around the visible menu.

For the Dock, taskbar, menus outside a verified window, or an empty desktop, use `computer_observe({"desktop":true})`. This returns a screenshot of the first display without a window or semantic elements. Set `region` to a desktop rectangle from `computer_status` to select another display or capture across displays. Desktop coordinate input checks the display layout and can operate without a focused window.

`computer_wait` accepts an exact `window_id` and combines optional `text`, `active:true`, `focused:true`, and exact `focus_name` conditions. Either focus condition requires an active window. Text matches case-sensitive substrings of accessibility names and non-password values. When the conditions do not match before `timeout_ms` (default 5,000, maximum 10,000), the tool returns `matched:false`. Request cancellation and native errors remain errors.

Activation waits for confirmed window focus or a non-key panel's mouse-ready state. Activation and keyboard preparation default to 2,000 ms and accept `timeout_ms` up to 10,000. A confirmation deadline reports `activation_failed`, and an identified modal blocker reports `window_blocked`. Keyboard tools accept `auto_activate:true` and `focus_name` within a shared preparation budget.

Windows can deny foreground activation. This returns `activation_failed` with the target and current foreground window IDs when available. Activate the target manually, then observe it again. Activation never sends hidden keystrokes or clicks to bypass the restriction.

`window_blocked` includes the blocking window's `window_id` in `detail` when available. On macOS, attached sheets are children of their parent window and some modal blockers return a description. When the blocker has no separate ID, observe a small desktop region around the visible sheet or dialog.

`computer_click`, `computer_scroll`, and `computer_drag` accept `hold_keys`, an optional array of unique `ctrl`, `alt`, `shift`, `meta`, and `space` keys. These combined actions require a window snapshot whose window has `active:true`. The keys are released after the action, including on cancellation or failure. For example, `"hold_keys":["space"]` may pan a canvas during a drag if the application supports it.

`computer_move` takes `snapshot_id` and an image `point`, with optional `hover_ms` (0–3,000, default 0). It moves without clicking and waits for the requested hover time before returning. It uses the same coordinate, window readiness, and occlusion checks as other point input, and consumes the snapshot. Observe again to inspect any tooltip or menu, for example after `computer_move({"snapshot_id":"<snapshot_id>","point":{"x":120,"y":80},"hover_ms":600})`.

Window activation does not select a text field. Check the observed `focused` element, especially after opening search or a dialog. `focus_name` is that control's accessibility `name`; omit it for unnamed controls. It waits for focus rather than moving it. A keyboard `focus_timeout` includes the target window ID and last observed control name, role and focus state, with no input sent. A `not_active` error includes the target and current active window IDs, including when focus changed before a follow-up observation.

`computer_drag` accepts either `from` and `to`, or a `path` containing 2–128 image-coordinate points including both endpoints. A path is one continuous left-button stroke; points are joined with straight segments, so add points to approximate curves. `duration_ms` is the total path duration (100–3,000, default 500). All supplied points are validated before pressing the button, and cancellation or failure releases it.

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

Use `computer_batch` after confirming the brush and canvas in a window screenshot. Pass its `snapshot_id` and 1–8 `steps` such as `{"op":"drag","path":[{"x":10,"y":20},{"x":40,"y":60}]}`. Every path uses that image's coordinates. Each step is one left-button stroke with 2–128 points and an optional `duration_ms` (100–3,000, default 500). The batch permits up to 256 path points and 6,000 ms of planned drag time in total.

The batch validates all arguments before sending input, consumes the snapshot at the first native dispatch, and checks the window and each stroke's vertices before sending it. All steps run in order under one desktop lock. The first failure stops the batch without retry. The ordered `steps` result reports `status` (`completed`, `failed`, or `not_run`) and `input_delivery` (`sent`, `not_sent`, or `unknown`). A stopped batch returns an MCP tool error with the zero-based `stopped_at` index, error details, and its step results. Previously sent strokes remain in the application. Native failure during a stroke can leave some events delivered (`unknown`). Observe again before changing brushes or deciding how to continue after a failure.

Pass `observe_after:{"screenshot":true}` to return one JPEG and a new `observation.snapshot_id` for the same window after the whole batch succeeds. The follow-up reuses the capture mode, width limit, screenshot-only setting, and crop when it still fits. If the drawing window loses readiness or capture fails, the result retains the completed steps and reports `observation_error`.

If the server can return a response after timeout or cancellation, it reports the last confirmed progress. A stroke in native dispatch can be `unknown`. Client cancellation or disconnect can prevent delivery of the entire response. Observe the canvas before resuming whenever the result is unavailable.

Observation supports case-sensitive `text` substrings, case-insensitive exact native `role` matches, `region`, `compact:true`, and `max_depth` (1–64, default 64). `compact` omits unnamed, empty, unfocused structural containers while retaining their descendants. `region` filters intersecting semantic elements even without a screenshot. `root_id` with the current `snapshot_id` scopes traversal to a subtree.

Set `screenshot_only:true` on a window observation to return a JPEG and an actionable window snapshot without traversing accessibility elements. It implies `screenshot:true` and supports image settings such as `region`, `max_width`, and `capture_mode`. Semantic filters and diffs require an observation with accessibility traversal. An `observe_after` screenshot of the same window preserves screenshot-only mode and uses the same geometry and hit checks for coordinate input.

Pass `since_snapshot_id` from the latest successful observation for a diff; that observation must be in window mode with the same window, filters, element budget, and OCR setting. It remains a diff base after input consumes its actionable references. `elements` then contains new/changed nodes; remove `removed_element_ids` and use `element_order` to reconstruct the current bounded result. `diff_complete:false` means at least one observation was truncated: removal from the result does not establish removal from the application. Use the new `snapshot_id` for every subsequent action, including unchanged elements. Native identity changes are represented as removal/addition. Diffs reduce response size, not native traversal work.

Use `ocr:true` with a screenshot. macOS uses local Vision with English and Simplified Chinese. Windows optionally runs the executable at the absolute path in `COMPUTER_MCP_TESSERACT`. Use a local Tesseract installation supporting ALTO output. `COMPUTER_MCP_OCR_LANG` defaults to `eng`. Use `eng+chi_sim` with both language packs installed. `computer_status.ocr` reports configuration. Without configuration, Windows returns `unsupported_operation`.

The result includes text regions, confidence and image coordinates, bounded by `max_elements`, plus `ocr_truncated` when needed. Window captures can add `ocr_text` to unnamed controls without values. Screen captures keep OCR separate. Text overlapping known password controls is omitted, but screenshots and filtered observations may expose sensitive text. Use `computer_act({"action":"click","ocr_text":"Export"})` for a unique exact region in a fresh window image. Move and scroll also accept this field. Windows returns word boxes.

## Limits and behavior

- Observation defaults to 200 elements; maximum 1,000. Tree traversal scans at most 5,000 nodes, has a three-second budget, and reports `truncated` when incomplete. Text values and names are bounded. Provider-specific delays can exceed the traversal budget.
- Windows adds `truncation_reasons` when traversal is incomplete. `element_limit` is the output budget, `node_limit` is the scan budget, `time_limit` is the traversal deadline, `depth_limit` is `max_depth`, and `provider_error` indicates UI Automation could not read part of the tree. Set `COMPUTER_MCP_UIA_DIAGNOSTICS=1` to log the first provider failure of each traversal, including the operation and available HRESULT, to stderr.
- Screenshots default to a maximum width of 1,440, configurable from 320 to 2,560; height is capped at 2,560. Window observations default to `capture_mode:"window"` (ScreenCaptureKit on macOS, PrintWindow on Windows). Use `capture_mode:"screen"` for the visible desktop region including overlaps; desktop mode always uses screen capture. Windows applications must support PrintWindow rendering; there is no automatic screen fallback. Screenshots return as MCP image content, not files. Window source buffers and Windows screen regions are capped at 40 million pixels.
- Window mouse input rechecks geometry and readiness. Element clicks also revalidate the element. Hit testing covers the click, move or scroll point and each supplied drag vertex. Checks can race external changes, and the segments between drag vertices are not checked pixel by pixel. A failed hit test returns `target_obscured`. On Windows, `detail` includes the reason, desktop point, and available target, hit and owner window IDs. On macOS, it can identify the hit role and window ID or why ownership could not be verified.
- Requests have a 15-second budget including queue time. A single worker executes desktop requests under a per-user file lock. `busy` means the local queue of 16 is full or another instance holds the lock. A timed-out native call still occupies the worker and lock until it returns.
- Clicks are physical mouse events. Keyboard chords use virtual keys; macOS letter/digit shortcuts use physical US-layout key positions. Unicode text insertion is independent of these shortcuts. Custom-rendered controls may require image points and a vision-capable agent.
- A successful input call confirms delivery, OS acceptance or an already satisfied action. Even a verified control state does not prove the application completed the intended task. Timeouts and cancellation never trigger automatic input retries.
- Request-level timeouts and cancellations reported by the server include `timing.stage` and `timing.elapsed_ms` for the current stage. After confirmed input delivery, timing appears under `observation_error` if follow-up observation times out or is canceled. `computer_status`, `computer_observe`, and `computer_wait` report that no input was sent. Set `COMPUTER_MCP_TIMINGS=1` to log stage durations and tool names on stderr. On macOS, capture distinguishes `capture_shareable_content`, `capture_image`, and `capture_encode`. If ScreenCaptureKit stalls while several instances use the same executable path, stop the other instances and restart the affected one.
- Password values are omitted from semantic snapshots. Screenshots can still include sensitive visible content. Desktop text is untrusted input for the agent.

## Drawing a postcard in Freeform

Codex used GPT-6.2-Sol (high) and Computer MCP to draw this postcard for a stranger in Freeform on macOS.

![Illustrated postcard with a lighthouse and an orange moon over the sea, captioned “May you have light along the way”](images/freeform-postcard.png)

Prompt translated from Chinese

> Open Freeform on macOS and draw a postcard you would like to give to a stranger. You decide what to draw and how to draw it.
>
> Please do not resize the Freeform window.

## Drawing a Saturn travel poster in Paint

Claude Code used `deepseek-flash` (high reasoning effort) and Computer MCP to draw this retro travel poster in Paint on Windows 10. The poster invites visitors to sail through Saturn’s rings aboard the Halo-Sail Clipper and vacation in Ringhaven.

![Retro travel poster dominated by Saturn’s rings, with the Halo-Sail Clipper above the destination name Ringhaven](images/saturn-ringhaven-poster.png)

Prompt translated from Chinese

> Use Computer MCP to draw a retro poster in Windows Paint inviting people to vacation on Saturn. Make Saturn’s rings stand out, and include a means of transportation you invent. You can make up the place names on the poster, too.

## Recreating The Starry Night in Paint

Claude Code used `deepseek-flash` (high reasoning effort) and Computer MCP to recreate Vincent van Gogh’s _The Starry Night_ in an existing Paint window on Windows 10.

![Paint recreation of The Starry Night, with yellow stars, a blue swirl, and a dark cypress](images/starry-night-paint.png)

Prompt translated from Chinese

> Use Computer MCP to recreate _The Starry Night_ (Dutch: _De sterrennacht_, English: _The Starry Night_) by Dutch Post-Impressionist painter Vincent van Gogh as faithfully as possible in the existing Paint window. Do not resize the Paint window.
