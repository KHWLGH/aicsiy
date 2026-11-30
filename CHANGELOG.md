# 更新日志 / Changelog

> 本文档同时提供 **简体中文** 与 **English** 双语版本，记录 `aicsiy` 各重要版本的功能演进与体验修复。
>
> All notable changes to **aicsiy** are documented here in both **Simplified Chinese** and **English**.

---

## [v0.9.0] — 2026-11-30

### 简体中文

#### 新增功能
- **Apple 系统级液态玻璃调节（外观与暗房）**：参照 Apple iOS 26.1 / macOS 26 Tahoe 系统偏好，将液态玻璃选项重构为 **`透明 (Clear)` / `色调 (Tinted)`** 风格切换，新增 `0%–100%` 连续 **着色浓度 (Tint Level)** 滑块，并配套 **`减弱透明度 (Reduce Transparency)`** 与 **`增强对比度 (Increase Contrast)`** 开关，实时生效于 GPU 悬浮胶囊、右键菜单、弹窗与水平校直拨盘，且兼容迁移旧版配置。
- **独立「关于软件」设置页**：新增「设置 → 关于软件」分类，集中展示版本号（`v0.9.0`）、渲染引擎、运行环境、解码能力、视觉体系与配置文件路径，并提供「复制版本信息」和「定位配置文件」快捷操作；同步移除设置左侧栏顶部的独立版本号角标。
- **多实例并发看图（`Ctrl+N`）**：解除单实例进程锁限制，支持同时打开多个 `aicsiy` 窗口并排对比多张图片；新增 `Ctrl+N` 快捷键、右键菜单「新建窗口」、命令面板「新建看图窗口」、欢迎页右上角新建窗口按钮以及 Windows 任务栏 JumpList「新建窗口」入口。
- **VS Code 风格看图欢迎页与液态玻璃统一设置中心**：参考 VS Code 启动页重构为开放式暗色亚克力欢迎页，提供 `启动`（打开图片、打开文件夹、粘贴、新建窗口）与持久化的 `最近` 看图记录（支持一键清空与直点重开）；设置中心全面回归 `aicsiy` 液态玻璃 + 悬浮内嵌侧栏 + 冰青点缀设计语言，兼顾清晰可读与克制质感。
- **打开图片方式选择（新窗口 / 替换当前）**：已有图片打开时再次打开、拖入或粘贴图片，支持选择「在新窗口中打开」或「替换当前图片」（支持记住选择、右键菜单与 `Ctrl+Shift+O`，并在「设置 → 看图」提供 `每次询问 / 替换当前 / 新建窗口` 切换）。
- **120Hz 跟手自动隐藏橡皮擦、自定义笔刷/橡皮尺寸与可搜索系统字体**：
  - 橡皮擦改用 `PointerPosition()` 实时追踪，离开图片或悬停工具栏即自动隐藏圆形光标；引入各向同性圆形裁切、局部 AABB 细分与两阶段马赛克缓存（拖擦镂空 `< 0.15ms`），并支持局部模式直击矢量对象的智能回退。
  - 笔刷粗细（`2–64 px`）与橡皮大小（`6–80 px`）升级为独立无级滑块并支持 `[` / `]` 快捷键微调。
  - 文字标注内置 **可搜索系统字体选择器**（异步加载系统字体并支持中英文双向别名检索，如输入 `楷体` 匹配 `KaiTi`）。
- **iOS 相机风格极简缩放拨尺**：精简顶/底栏为单一 `%` 胶囊（移除多余 `- / +` 与重复 `适应 / 1:1` 按钮），点击展开纯液态玻璃极简悬浮拨尺（仅保留无边框 `适应 · 0.5× · 1× · 2× · 4×` 倍率与直刻竖向刻度线，去除「镜头变焦」文字与多余微调框）。
- **双语项目文档**：新增简体中文说明文档 [README.zh-CN.md](README.zh-CN.md)、更新英文文档 [README.md](README.md) 至 `v0.9.0`，并建立双语更新日志 [CHANGELOG.md](CHANGELOG.md)。

### English

#### Added
- **Apple-Style Liquid Glass Controls**: Replaced the legacy 3-stop clarity presets with iOS 26.1 / macOS 26 Tahoe-inspired **`Clear` vs `Tinted`** selection, a continuous **`Tint Level` (`0%–100%`)** slider, and accessibility toggles **`Reduce Transparency`** (switches to solid dark surfaces and dims tint controls) and **`Increase Contrast`** (boosts specular rims & borders) across all GPU pills, floating menus, and the straighten dial, with automatic legacy JSON migration.
- **Dedicated Settings "About" Page**: Moved the application version badge (`v0.9.0`) out of the Settings navigation rail into a dedicated **About** tab displaying version, rendering engine, runtime/arch, codec support, design system, config path, and one-click **Copy Version Info** / **Reveal Config** actions.
- **Multi-Instance Window Support (`Ctrl+N`)**: Removed the single-instance lock so multiple independent `aicsiy` windows can run concurrently for side-by-side photo comparison. Added `Ctrl+N`, right-click **New Window**, Command Palette **New Viewer Window**, Welcome top-right button, and Windows Taskbar JumpList task.
- **VS Code-Style Viewer Welcome & Unified Liquid Glass Settings**: Rebuilt the Welcome page into an open Dark Acrylic layout inspired by VS Code (**Start** icon-links + persistent **Recent** images with Clear & empty-state prompt), and restored `aicsiy`'s Liquid Glass sheet with an inset floating frosted sidebar and ice-cyan accents in Settings.
- **Open-Image Target Selection (New Window vs Replace Current)**: Opening, dropping, or pasting images when an image is already loaded now lets users choose **Open in New Window** or **Replace Current Image** (with "Remember my choice", `Ctrl+Shift+O`, and an `Ask / Replace / New Window` preference in **Settings → Viewing**).
- **120Hz Auto-Hiding Eraser, Continuous Size Sliders & Searchable Font Picker**:
  - Switched eraser ring visibility to live `PointerPosition()` auto-hiding whenever leaving the photo, added isotropic aspect-matched stroke splitting with local-AABB-only subdivision, split Mosaic rendering into cached base + `< 0.15ms` local-AABB cutout erasure, and added smart direct-object fallback in Partial mode.
  - Replaced 3-stop stroke sizing with independent continuous **Brush (`2–64 px`)** and **Eraser (`6–80 px`)** sliders plus `[` / `]` hotkeys.
  - Added an anchored Liquid Glass **Searchable System Font Picker** powered by `ui.FontFamilies()` with bidirectional CJK/English alias search (e.g. `楷体` ↔ `KaiTi`).
- **Minimalist iOS Camera-Style Zoom Scrubber**: Collapsed bar zoom controls into a single `%` pill (removing `-` / `+` and duplicate Quick Edit/Annotate `Fit | 1:1` buttons) that unfurls a single Liquid Glass pill with borderless stops (`Fit · 0.5× · 1× · 2× · 4×`) and directly etched vertical ticks (zero "Optical Zoom" header or extra buttons).
- **Bilingual Documentation**: Added [README.zh-CN.md](README.zh-CN.md), updated [README.md](README.md) to `v0.9.0`, and introduced this bilingual [CHANGELOG.md](CHANGELOG.md).

---

## [v0.8.5] — 2026-11-30

### 简体中文

#### 新增功能
- **128-bin 柱状直方图与高信息密度检查器**：右侧详情栏升级为 128 级柱状光色直方图（支持 RGB / Luma / R / G / B 通道切换与平均亮度、暗部/亮部占比），扩展为 3×2 Bento 规格卡片与完整 EXIF 参数（像素总量、显存估算、透明通道、DPI、修改时间、等效焦距、曝光补偿、白平衡、测光模式、GPS 等，均支持点击复制）。
- **无级对数缩放与精细调节浮层**：全界面（看图 / 快编 / 标注）升级为无级缩放，点击百分比数字弹出液态玻璃 **缩放微调浮层**（对数滑块 + 预设档位 + 精确比例输入）。
- **交互式 HUD 通知**：右上角通知支持单击复制提示内容（便于复制保存路径或错误详情）以及独立关闭按钮。
- **快编顶栏缩放与撤销/重做**：快编模式顶栏集成缩放控件与撤销/重做按钮，移除标注侧边栏重复缩放区，并精简冗余说明文案。
- **未保存编辑守卫**：在快编或标注存在未保存修改时，重新打开文件、粘贴、拖入或切换图片均自动弹出「保存到此图片 / 另存为 / 不保存」确认。
- **后台暗色亚克力浓淡调节**：后台失焦时持续保持 Windows 11 暗色亚克力质感，并新增 `0%–85%` 亚克力浓淡滑块。

#### 修复与优化
- 强制 **裁剪框** 与 **前后分屏对比卷帘** 互斥，修复两者在快编画面同时叠加显示的问题。
- 消除窗口拖拽缩放与最小化恢复时的亚克力闪烁与跳变；优化统一磨砂设置面板的底层不透明度以提升阅读清晰度。
- 修复右键菜单与底部缩略图在透明亚克力边缘出现错误黑边的问题。

### English

#### Added
- **128-Bin Column Histogram & Rich Bento Inspector**: Upgraded the Inspector to a 128-bin vertical column histogram with interactive RGB / Luma / R / G / B channel selector and luma/shadow/highlight stats, paired with expanded 3×2 Bento spec cards and extended click-to-copy EXIF fields (megapixels, VRAM estimate, alpha, DPI, modified time, 35mm equiv, exposure bias, WB, metering, GPS).
- **Stepless Logarithmic Zoom & Fine-Zoom Popover**: Enabled stepless zoom and click-percentage Fine-Zoom Popover across Inspect, Quick Edit, and Annotate workspaces.
- **Copyable & Dismissible HUD Toasts**: Top-right notifications now support one-click clipboard copy (helpful for error diagnostics) and dedicated dismiss buttons.
- **Quick Edit Top-Bar Zoom & Undo/Redo**: Unified zoom and Undo/Redo in the Quick Edit top bar, removed duplicate sidebar zoom controls, and trimmed redundant UI copy.
- **Reopen / Switch Save Guard**: Opening, pasting, dropping, or switching images while unsaved edits exist prompts to save, save as, or discard.
- **Persistent Background Dark Acrylic + Tint Slider**: Kept Dark Acrylic translucent in unfocused windows with an adjustable `0%–85%` Acrylic Tint slider.

#### Fixed
- Enforced mutual exclusion between Crop overlay and Split-Curtain Compare in Quick Edit.
- Eliminated Acrylic flashing/jumping during window resize and minimize/restore, and grounded Settings sheet opacity for crisp legibility.
- Fixed black border artifacts on right-click menus and filmstrip thumbnails over transparent Acrylic regions.

---

## [v0.8.0] — 2026-11-30

### 简体中文

#### 新增功能
- **独立可缩放标注工作区与图层管理**：将标注模式重构为独立缩放/漫游工作区，支持图层拖拽排序、右键菜单（置顶/置底/上移/下移/复制/编辑文字/删除），并修复删除选中标注时的崩溃问题。
- **文字纯字样式与自定义取色器**：新增无背景无边框的 **纯字 (Plain)** 文字样式、修复内联文字编辑偏移，并加入按需显示的自定义 HSV/Hex 取色器。
- **多形状多样式马赛克**：支持矩形、椭圆、画笔涂抹三种形状以及像素格、高斯磨砂、蜂巢晶格三种马赛克效果。
- **液态玻璃弧形校直拨盘与保存确认流程**：重绘居中对齐图像中线的半透明液态玻璃校直拨盘，并在「完成 / 保存」时提供「保存到此图片 / 另存为 / 不保存」三态确认。
- **结构化 Bento 检查器与状态保持**：快编退出时忠实恢复进入前的侧边栏展开状态，消除单行文本省略号与字重跳变，并将 HUD 通知移至顶栏下方避免与标题重叠。

### English

#### Added
- **Dedicated Zoomable Annotate Workspace & Layer Manager**: Converted Annotate into a dedicated zoom/pan workspace with drag-to-reorder layers, layer context menu, and crash-safe selection deletion.
- **Plain Text Style & Contextual Custom Color Picker**: Added borderless Plain text style, fixed 0px inline text alignment, and added an on-demand HSV/Hex custom color picker.
- **Multi-Shape, Multi-Mode Mosaic**: Added Rectangle, Ellipse, and Brush shapes paired with Pixelate, Gaussian Blur, and Crystal mosaic modes.
- **Centerline Liquid Glass Arc Dial & Save Confirmation**: Crafted the translucent Liquid Glass arc straighten dial aligned on the exact image centerline, with atomic Save to Original / Save As / Don't Save confirmation.
- **Structured Bento Inspector & State Preservation**: Restored prior sidebar state on Quick Edit exit, eliminated SingleLine truncation/weight jitter, and repositioned HUD toasts below the top-right bar.

---

## [v0.7.0] — 2026-11-30

### 简体中文

- **严格 Apple Liquid Glass HIG 分层架构**：顶栏、底栏、校直拨盘与悬浮窗采用真光学液态玻璃折射，侧边栏与设置页采用克制雾面分层，杜绝「玻璃叠玻璃」眩光。
- **常驻液态玻璃窗口控制胶囊**（`[ — | □ | × ]`）及 Windows 11 原生 `MaximizeButton` 贴靠布局支持。
- **默认平台原生暗色亚克力画布**、10 工具快速标注引擎（共享 WYSIWYG CPU 导出光栅化）与 Windows PE 多分辨率 `.syso` 图标及免管理员权限「打开方式」注册。

### English

- **Strict Apple Liquid Glass HIG Layering**: Optical Liquid Glass for floating navigation chrome paired with calm matte content panels (zero Glass-on-Glass clutter).
- **Always-Visible Liquid Glass Window Controls** (`[ — | □ | × ]`) with native Windows 11 Snap Layouts.
- **Default Native Dark Acrylic Backdrop**, 10-tool Quick Annotation engine with WYSIWYG export parity, embedded multi-DPI Windows `.syso` icon/manifest, and zero-UAC HKCU `"Open With"` registration.

---

## [v0.5.0] — [v0.6.0] — 2026-11-30

### 简体中文

- 首次构建纯 Go（`CGO_ENABLED=0`）原生 GPU 看图与快编架构：支持 28 种图像与相机 RAW 格式解码、环形内存缓存、120Hz 实时 GPU 调色/裁剪/翻转/预设、底部胶片缩略图条、漫游小地图、持久化 JSON 设置中心与中英双语即时切换。

### English

- Initial pure-Go (`CGO_ENABLED=0`) native GPU image viewer & quick-edit architecture: 28 image & camera RAW codecs, ring cache, 120Hz GPU grading/crop/flip/presets, folder filmstrip, zoom minimap, persistent JSON Settings Center, and live ZH/EN localization.
