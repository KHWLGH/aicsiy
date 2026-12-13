# Changelog / 更新日志

> 本文档同时提供 **简体中文** 与 **English** 双语记录。
>
> All notable changes to **aicsiy** are documented here in **Simplified Chinese** and **English**.

---

## [v1.0.0] — Daily-Driver Release / 日用可发布版本

### 简体中文

#### Windows 安装、便携隔离与压缩包浏览

- Windows x64 安装包采用 Inno Setup 7.1.1 的原生深浅色界面。修复「打开方式」与 `/ALLUSERS` 全用户注册检测，安装包与便携包（含 Windows arm64 便携包）均附带第三方许可。GitHub Actions 完整执行三端测试、预编译着色器测试及静默升级/卸载验证。
- 便携模式（`portable.txt`）真正就近隔离配置、`ShaderCache/` DXBC 着色器缓存与 `logs/` 崩溃日志，零写入 `%APPDATA%` / `%LOCALAPPDATA%`；多实例崩溃日志按存活 PID 隔离保护。
- 新增只读压缩包浏览：普通 ZIP/CBZ 及 TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`) 均内置零依赖读取；安装 7-Zip 或 NanaZip 后额外支持 7z/CB7、RAR/CBR、TAR.XZ/TAR.ZST 与加密包。后台读取支持 `Esc` 取消与 `F5` 刷新（保留已解锁会话密码），多子目录按自然章节顺序排序，Windows 下严格区分仅大小写不同的包内条目，加密固实包使用 AES-256-GCM 临时缓存并在退出时自动清理加密包临时打印文件。

#### 暗房工作室 Fluent 2 界面、真亚克力着色器与全库清理
- **Studio Darkroom + Windows 11 Fluent 2 亚克力重构**：
  - 全面转向统一跨平台暗房工作室架构：对称 40px 停靠顶/底栏、数学居中贴底指示条工作区标签（`图库 | 看图 | 快编`）、无边框 3D 圆柱旋转校直刻度轮、全窗灯箱图库与全窗六栏设置中心、三段式桌面确认对话框、极简无框空画布与跟随系统 / 自定义强调色。
  - 引入单 Pass GPU **Fluent 2 亚克力着色器（`fluentAcrylic`）**：集成硬件高斯模糊、饱和度补偿、Exclusion 柔光提亮、W3C 亮度混合、1:1 物理微颗粒（含 Mica 透明度补偿）与浮层顶光高光边；修复启动期 DXBC 异步预热竞态，避免首帧滞留降级层。
  - 彻底移除旧液态玻璃着色器与光学残留（`stagePillGlass`、`dialFig2`、`glass_optics.go`、`liquid_pill.go`），精简为 **5 套预编译 Kage 着色器** 并同步清理全库死代码与多模块 Bug（`ThumbStore` Windows 大小写路径键、全局高对比度/减弱透明度一致性、跨平台 `FontUI/FontMono` 动态同步、触控板滑块累加器去全局化、macOS 菜单栏打开路径保护、覆盖保存与 Esc 状态完整重置等）。

#### 保存安全、导出与编辑一致性
- **保存弹窗安全层级优化**：「另存为...」置顶为主高亮按钮，「保存到此图片」降为次按钮，降低误覆盖原图风险；针对只读格式、动图、多页图、HDR 与剪贴板临时图增加原地覆盖拦截提示。
- **工具栏与侧边栏**
  - 精简看图端动图/多页控制为并排微胶囊；新增**静止自动隐藏工具栏**（默认开启，`2.2s` 指针静止 / `0.6s` 移出淡隐且不改变 `SafeInsets` 与画面尺寸）。
  - 裁剪侧边栏按比例、尺寸、构图与画幅操作分组，支持撤销输出尺寸调整。
  - 重构 **六栏设置中心**（通用 / 外观 / 看图 / 导出 / 快捷键 / 关于），精简画布背景为`系统云母`、`氛围流光`与`暗房柔灰`（移除卡顿的深色亚克力），完整展示 37 种查看 + 11 种导出格式徽章、外部压缩包引擎异步检测与崩溃日志目录入口，并确保 `减弱透明度` 仅作用于半透明亚克力浮层。
- **单图快编与原子写盘保护**：快编一次专注编辑当前图片与页码（保留 `Ctrl+Shift+C/V` 跨图配方复制粘贴），切换、关闭或外部传图时安全引导保存/放弃/取消；支持保存弹窗单次 EXIF/GPS 隐私剥离；修复加载中误覆盖多页 TIFF、连续保存重复旋转、只读文件原子覆写临时文件残留、另存覆盖旧缓存、保存期间编辑/退出竞态及窄窗口确认按钮排布；多页 TIFF/ICO 导出、小尺寸 SVG 导出 1024px 清晰放大、CMYK/Lab 源图安全剥离无效 ICC 与退出等待写盘完成（5s）全面加固。
- **几何、标注与实时预览所见即所得**：修复旋转/翻转后标注与马赛克不同步、马赛克圆角与模糊半径按分辨率等比缩放、场景线性 HDR 马赛克、实时马赛克透视与全套调色/暗角预览一致、输出尺寸 Resize 纳入撤销栈与输入框快捷键防穿透。

#### 内存稳定性与日常浏览体验
- **显存与解码防护**：`RingCache` 升级为 `960 MiB`（`DefaultMaxCacheBytes`）预算（配合 `GOGC=200` / `GOMEMLIMIT=1.5GiB`）、主视图快速切图限流与完整 `Asset.Close()` 显存释放；动图 GIF/APNG 增加像素炸弹上限防护；`ThumbStore`/`MetaStore` 升级为真 LRU；OneDrive 云端占位符支持 5 秒冷却重检。
- 预编译五套着色器并压缩 HLSL 和 D3D11 字节码。Windows x64 主程序约 16.85 MiB。
- **零遮挡纯画布与阅读效率**：纯画布（`Tab`）真正零遮挡（移除画布整面拖动拦截、隐去幻灯片与快编浮层，支持悬停浮现 `<`/`>` 与窗口按钮）；新增 `Esc` 退出全屏、长图适应宽度（`2`）、小图不放大超过 100%、切图锁定缩放与位置（`L`）、浅/深透明棋盘格（`Shift+G`）、`减弱透明度` 实时生效、`始终置顶` 持久化，以及旋转/翻转超大图瓦片清晰渲染。
- **Windows 日用工作流**：支持顶栏文件名原生 OLE 拖出（附带缩略图预览）、鼠标侧键与触控板横向双指滑切图、与资源管理器完全一致的 `StrCmpLogicalW` 中文拼音排序、文件夹展开与批量打开突发合并（保留首次「每次询问」打开引导弹窗）、`F2` 重命名、`Shift+Delete` 永久删除二次确认、异步删除与目录监听防抖、多行标注文本（`Shift+Enter` 换行）、图库快捷键/定位滚动及检查器精确 HDR/16-bit 显存报告。

#### 色彩管理、日常格式与系统集成
- **全链路色彩与 HDR 精度**：修复 CMYK PSD 双重屏幕 ICC、多显示器 HDR/SDR 切换动态回落与副屏启动 ICC、`MonitorSDRWhiteLevelNits` 与 `uSrcScale` 清晰度一致性、灰度 `kTRC` 与 `A2B1`/`B2A1` ICC、JXL 内嵌 ICC/EXIF、SDR CICP Display P3/BT.2020 转换、AVIF Gain Map 色域识别，以及无 GPU 硬件加速环境下的 CPU 调色预览回退。
- **37 种扩展名与动图/矢量加固**：O(1) 内存流式动图 WebP（支持帧跳转与循环次数）、GIF/APNG 循环次数与零 GC 复用缓冲、WIC BMP/`.cur`/无头 `.dib`（避免误判 TGA）、零拷贝多页 TIFF 异步翻页、SVG 单遍读取与异步瓦片光栅化、OpenEXR `displayWindow` 正确合成、HEIC 12-bit 保护与完整 `.heic` 导出配置。
- **Windows 多实例、便携模式与发行工程**：中文/Unicode 用户名与 RDP 会话隔离命名管道、>64 KiB 大载荷多图转发与冷启动互斥突发合并、`AllowSetForegroundWindow` 焦点传递与 PID 复用校验、Windows 10 跳过卡顿亚克力、`shell\print` 与 HDR/CMYK 打印/壁纸转 8-bit sRGB、`longPathAware` 长路径清单、真便携模式（`mygo.PathUserData` 重定向）、MIT `LICENSE`、Inno Setup `HKA` 全用户支持、多文件 Winget 清单、GitHub Actions CI/Release 工作流与「设置 → 关于」手动检查更新（零后台遥测）。

---

### English

#### Windows installation, portable isolation & archive browsing

- The Windows x64 installer uses native light/dark themes in Inno Setup 7.1.1 with unified `HKCU`/`HKLM` association detection and bundled third-party notices (plus a Windows arm64 portable ZIP). GitHub Actions runs full Windows/Linux/macOS tests, precompiled shader tests, and unattended install/upgrade/uninstall checks.
- Portable Mode (`portable.txt`) keeps `settings.json`, `ShaderCache/` DXBC shader cache, and `logs/` strictly alongside `aicsiy.exe` with zero `%APPDATA%` / `%LOCALAPPDATA%` writes; multi-instance crash logging preserves active crash files of live processes.
- Added read-only archive browsing: built-in zero-dependency support for ZIP/CBZ and TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`), plus optional 7-Zip or NanaZip integration for 7z/CB7, RAR/CBR, TAR.XZ/TAR.ZST, and encrypted archives. Listings load asynchronously with `Esc` cancel and `F5` refresh (preserving unlocked passwords), natural chapter-order directory sorting, case-sensitive entry identity on Windows, AES-256-GCM encrypted solid spill cache, and automatic cleanup of encrypted archive print temp files on exit.

#### Studio Darkroom Fluent 2 Overhaul, True Acrylic Shader & Codebase Cleanup
- **Unified Studio Darkroom & Windows 11 Fluent 2 Chrome**:
  - Overhauled the shell with symmetric 40px docked top/bottom bars, mathematically centered flush workspace tabs (`Gallery | View | Edit`), a borderless 3D cylindrical rotary straighten tick wheel, full-window Light Table Gallery & 6-Pane Settings Studio, 3-band desktop dialogs, chromeless empty canvas, and Follow-System / Custom accent colors across Windows, macOS, and Linux.
  - Added single-pass GPU **Fluent 2 Acrylic (`fluentAcrylic`)** with hardware Gaussian blur, saturation boost, Exclusion lift, W3C Luminosity blend, alpha-compensated 1:1 physical micro-grain, and directional top-lit specular rims; fixed the cold-start DXBC async warmup race so surfaces never linger on fallback rendering.
  - Removed legacy Liquid Glass shaders and leftovers (`stagePillGlass`, `dialFig2`, `glass_optics.go`, `liquid_pill.go`), consolidating onto **5 precompiled Kage shaders**, and fixed cross-module bugs (`ThumbStore` Windows case-insensitive path keys, consistent `effectiveIncreaseContrast`/`effectiveReduceTransparency`, dynamic `FontUI`/`FontMono` platform stacks, per-instance touchpad slider accumulators, macOS menu bar Open dispatch, overwrite/Esc state resets, watcher & `ParseKeySpec` edge cases).

#### Save Safety, Export & Editing Parity
- **Safer Save Modal Hierarchy**: Promoted **Save As...** to the #1 Primary highlighted action and moved **Save to This Image** to #2 Secondary, with explicit overwrite guards for read-only formats, animations, multi-page containers, HDR images, and clipboard temp files.
- **Toolbar and sidebars**
  - Added horizontal side-by-side animation/multi-page micro-capsule and **Auto-Hide Toolbar When Idle** (`2.2s` idle / `0.6s` leave without shifting `SafeInsets`).
  - Grouped crop controls by aspect, dimensions and framing. Changes to the export size support undo.
  - Rebuilt **Settings Center** into a macOS-inspired 6-pane layout (`General`, `Appearance`, `Viewing`, `Export`, `Shortcuts`, `About`), consolidated backdrops to `System Mica`, `Ambient Glow`, and `Studio Matte` (removing laggy Dark Acrylic), and added full 37-view + 11-export badge lists & diagnostics.
- **Single-Image Quick Edit & Atomic Write Protection**: Quick Edit keeps a single active image and page (retaining `Ctrl+Shift+C/V` cross-image recipe copy/paste), prompting to save, discard, or cancel on switch/close/external open; supports per-save EXIF/GPS privacy stripping; prevents overwriting multi-page files while loading, double-rotation on successive saves, read-only `.tmp` leaks on Windows, stale Save As previews, and in-flight edit/quit races; hardens multi-page TIFF/ICO export, 1024px minimum vector SVG export, CMYK/Lab ICC strip safety, and graceful exit wait (`WaitForPendingSaves` + `FlushCompletedSaves`).
- **Geometry, Mosaic & WYSIWYG Parity**: Synchronized annotations across 90° rotations & flips, scaled mosaic blur/corner radius proportionally to resolution, added scene-linear HDR mosaic, matched live mosaic preview homography & vignette, added Resize Undo, and guarded numeric inputs against shortcut hijacking.

#### Memory Stability & Daily Viewing Ergonomics
- **Bounded Cache & OOM Guards**: Tuned `RingCache` to `960 MiB` (`DefaultMaxCacheBytes`) beneath `GOMEMLIMIT=1.5GiB` / `GOGC=200` with primary scrubbing throttling and complete `Asset.Close()` GPU release, animated GIF/APNG pixel-bomb caps, true LRU `ThumbStore`/`MetaStore`, and 5s OneDrive hydration re-check.
- Precompiled five shaders and compressed HLSL and D3D11 bytecode. The Windows x64 executable is about 16.85 MiB.
- **True Zero-Occlusion Pure Canvas & Reading Modes**: Removed canvas drag interception & floating HUDs in Pure Canvas (`Tab`) with hover-reveal `<`/`>` navigation; added `Esc` exits `F11` Fullscreen, Fit-Width long-image mode (`2`), no-upscale small-image Fit, Lock Zoom & Pan (`L`), Light/Dark transparency grid (`Shift+G`), live `ReduceTransparency`, persistent `AlwaysOnTop`, and rotated/flipped tiled raster rendering.
- **Windows Explorer Workflow**: Native OLE drag-out with thumbnail preview, mouse side-button & two-finger horizontal touchpad navigation, Explorer-exact `StrCmpLogicalW` Pinyin sorting, burst multi-file coalescing (retaining the first-run Ask-Every-Time onboarding modal), `F2` Rename, `Shift+Delete` permanent delete confirmation, async delete with watcher debounce, multiline text annotations (`Shift+Enter`), gallery keyboard ops, and accurate HDR/16-bit VRAM inspector metrics.

#### Color Management, Daily Formats & Release Engineering
- **End-to-End Color & HDR Accuracy**: Fixed CMYK PSD double ICC, dynamic FP16 HDR un-latching & secondary-monitor startup ICC, `MonitorSDRWhiteLevelNits` & `uSrcScale` shader parity, Grayscale `kTRC` + `A2B1`/`B2A1` fallback, JXL ICC/EXIF parsing, SDR CICP Display P3/BT.2020 transforms, AVIF Gain Map primaries, and CPU-graded preview fallback.
- **37 Extensions, Streaming Animation & Async SVG**: O(1)-RAM `StreamingWebPDecoder`, zero-GC reusable animation buffers with GIF/APNG loop counts, Windows WIC BMP/`.cur`/headerless `.dib` (guarded against TGA magic collision), zero-clone async multi-page TIFF stepping, single-pass async tiled SVG, `displayWindow`-accurate OpenEXR compositing, and HEIC HDR 12-bit guard.
- **Windows IPC, True Portable Mode & Packaging**: UTF-8 hashed per-session named pipes supporting >64 KiB payloads & cold-start mutex coalescing, `AllowSetForegroundWindow` & PID-reuse checks, Win11 22H2+ acrylic gating, `shell\print` with HDR/CMYK SDR conversion, `longPathAware` PE manifests, true Portable Mode (`mygo.PathUserData`), MIT `LICENSE`, Inno Setup `HKA` all-users installer, multi-file Winget manifests, GitHub Actions CI & Release workflows, and manual-only Update Check in Settings → About.

---

## [v0.1.0] — Development Baseline / 开发基线

### 简体中文

#### 界面与暗房体验
- **三种暗房背景模式（`B` 切换）**：
  - **暗色亚克力 (Dark Acrylic)**：原生 Windows 11 DWM 暗色亚克力透光，窗口失焦与拖拽缩放时保持稳定通透不闪烁，支持 `0%–85%` 亚克力浓淡调节。
  - **氛围流光 (Ambient Glow)**：看图时根据当前照片主色生成柔和无级环境光晕（切图过程平滑承接，不闪回欢迎页）；欢迎页呈现静态丝绸极光流光底图（零空闲 GPU/CPU 占用）。
  - **暗房柔灰 (Studio Matte)**：无色偏暗房工作室中灰渐变底色，适合严谨校色审片。
- **液态玻璃分层视觉体系**：悬浮顶/底栏、胶片条、校直拨盘与弹窗采用严格分层的 GPU 液态玻璃材质，支持 **`透明 (Clear)` / `磨砂 (Frosted)`** 风格、`0%–100%` 连续着色浓度，以及 **`减弱透明度`** 与 **`增强对比度`** 无障碍开关。
- **零遮挡交互与多窗口**：常驻窗口控制胶囊（支持 Windows 11 原生贴靠布局）、居中极简欢迎栏（打开图片 / 打开文件夹 / 粘贴）、纯画布模式（`Tab`）、iOS 相机风格极简缩放拨尺、多实例独立窗口（`Ctrl+N`）与可配置的打开方式（新窗口 / 替换当前 / 每次询问）、可自定义快捷键与中英双语即时切换。

#### 解码、RAW 与原生 HDR 管线（纯 Go `CGO_ENABLED=0`）
- **28 种原生格式零 C/C++ 依赖**：完整覆盖常规光栅、动图（GIF / APNG / 动图 WebP）、矢量（SVG 瓦片清晰缩放）、次世代（AVIF / HEIC / HEIF / JPEG XL）、专业格式（OpenEXR / DDS / TGA / QOI / KRA / JPEG XR）与 **9 种相机 RAW（CR2 / CR3 / NEF / ARW / DNG / RAF / ORF / RW2 / PEF）**。
- **RAW 渐进式原图显影**：打开相机 RAW 时 `<10ms` 瞬时呈现内嵌高清预览，后台无缝调用 Windows 原生 `Microsoft Raw Image Decoder` / WIC 将同一画布就地升级为全尺寸传感器显影原图（无系统解码器时自动回退内嵌预览并标注提示）。
- **Windows 原生 HDR 直显与导出**：通过本地精简补丁 `patches/mygo-hdr.patch` 驱动 FP16 scRGB 交换链，GPU 着色器直解线性 OpenEXR、CICP PQ/HLG（PNG / HEIC / AVIF / JXL）与 ISO 21496-1 Gain-Map AVIF；缩放、裁剪、曝光、调色与分屏对比全程 120Hz 实时响应；HDR PNG 导出保留 16 位 BT.2020/PQ 与 `cICP` 标记，SDR 显示器与常规导出自动色调映射。

#### 极速性能架构
- **无感冷启动与首帧显示**：启动即并行预编译首帧 Shader（液态玻璃胶囊 + `grade.kage`）并命中 `.dxbc` 磁盘缓存；万图目录单图秒开（`0.05ms` 即刻启动解码，同目录列表异步水合）；设置落盘与系统最近文档防抖合并。
- **极速解码与零白屏切图**：常驻 WIC COM 线程池 + L3 缓存友好 256 行分带流式解包，覆盖 JPEG / PNG / TIFF / HEIC / WebP / JPEG XR / RAW；后台预建 Fit 级 Mipmap 至 `≤1280px`（主线程缩放耗时 `0s`）；按浏览方向非对称预取 `[+1..+4, -1..-2]`；切图瞬间 0ms 缩略图承接与 `<90ms` 静默加载抑制。

#### 120Hz 快编、标注与图像检查器
- **同窗 120Hz 轻量快编（`E`）**：居中液态玻璃弧形校直拨盘、水平校准标尺、3D 透视矫正、多比例裁剪与镜像翻转；14 项实时 GPU 光影/色彩/细节滑块、RGB/亮度样条曲线、6 色域 HSL 混色器、7 款可调强度胶片预设、配方复制/粘贴（`Ctrl+Shift+C/V`）、过曝/欠曝警示（`J`）、分屏卷帘与按住 `\` 瞬时对比原图；未保存安全守卫与原子覆写/另存为。
- **独立 11 工具标注工作区（`A`）**：选择/漫游、箭头、直线、矩形、椭圆、画笔、荧光笔、序号、多样式内联排版文字（含无边框纯字样式与中英文双向别名可搜索系统字体选择器）、3 形状 × 3 样式马赛克（矩形/椭圆/涂抹 × 像素/磨砂/晶格）、120Hz 跟手自动隐藏双模式橡皮擦、独立连续笔刷/橡皮滑块（`[` / `]`）、自定义 HSV/Hex 取色器与可拖拽排序图层面板。
- **专业图像信息检查器（`I`）**：128-bin 实时柱状光色直方图（RGB / Luma / R / G / B 通道切换与暗/中/亮部统计）、Oklab K-Means++ 5 色主调色卡与可单击复制的 3×2 Bento 规格及完整相机 EXIF 卡片。

---

### English

#### Darkroom Aesthetics & Interface
- **Three Darkroom Backdrops (`B` to cycle)**:
  - **Dark Acrylic**: Native Windows 11 DWM Dark Acrylic translucency that remains stable when unfocused or resizing, with a continuous `0%–85%` Acrylic Tint slider.
  - **Ambient Glow**: Soft color aura extracted from the active photo (carried seamlessly across image switches without flashing back to Welcome), paired with a static silk-aurora Welcome backdrop (0% idle GPU/CPU usage).
  - **Studio Matte**: Color-neutral studio dark gray gradient for critical color inspection.
- **Apple-Inspired Liquid Glass Layering**: Optical Liquid Glass for floating capsules, filmstrip, straighten dial, and popovers paired with calm matte drawers—featuring **`Clear` / `Frosted`** styles, continuous `0%–100%` Tint Level, **`Reduce Transparency`**, and **`Increase Contrast`** accessibility toggles.
- **Zero-Occlusion Workflow & Multi-Window**: Always-visible window controls with Windows 11 Snap Layouts, minimalist centered nested-capsule Welcome bar, Pure Canvas mode (`Tab`), minimalist iOS camera-style zoom scrubber, multi-instance windows (`Ctrl+N`) with configurable open-target behavior, customizable keyboard shortcuts, and instant EN/ZH localization.

#### Pure-Go (`CGO_ENABLED=0`) Decoder, RAW & Native HDR Pipeline
- **28 Native Formats with Zero C/C++ Dependencies**: Covers raster, animated (GIF / APNG / animated WebP), tiled sharp SVG, next-gen (AVIF / HEIC / HEIF / JPEG XL), pro formats (OpenEXR / DDS / TGA / QOI / KRA / JPEG XR), and **9 camera RAW formats (CR2 / CR3 / NEF / ARW / DNG / RAF / ORF / RW2 / PEF)**.
- **Progressive Full-Sensor Camera RAW**: Displays embedded previews in `<10ms`, then seamlessly upgrades the same canvas in-place to full-resolution sensor development via Windows' native `Microsoft Raw Image Decoder` / WIC codecs (gracefully falling back to embedded JPEG when no OS codec is present).
- **Native Windows HDR Display & Export**: Powered by a lean local patch (`patches/mygo-hdr.patch`) driving an FP16 scRGB swap chain; GPU shaders directly decode linear OpenEXR, CICP PQ/HLG (PNG / HEIC / AVIF / JXL), and ISO 21496-1 Gain-Map AVIF at 120Hz with live exposure, color, crop, and split-compare. HDR PNG exports preserve 16-bit BT.2020/PQ with a `cICP` chunk; SDR displays and standard exports apply tone mapping automatically.

#### Extreme Pure-Go Performance Architecture
- **Instant Cold Start & Zero Frame-1 Stalls**: Concurrent startup shader precompilation (`stagePill` + `grade.kage` with `.dxbc` disk cache), `0.05ms` single-file prime with async sibling directory hydration for massive folders (`OpenPathsFast`), and coalesced `350ms` settings / recent-document debouncing.
- **High-Throughput Decoding & Seamless Switching**: Persistent WIC COM worker pool with L3-cache-friendly 256-row pooled strip decoding (`JPEG / PNG / TIFF / HEIC / WebP / JXR / RAW`), background Fit mipmaps down to `≤1280px` (`0s` main-thread `DisplayBitmap`), directional momentum prefetch (`[+1..+4, -1..-2]`), 0ms cached-thumbnail switch bridging, and `<90ms` quiet loading suppression.

#### 120Hz Quick Edit, Annotate & Inspector
- **120Hz Quick Edit Studio (`E`)**: Centerline Liquid Glass arc straighten dial, Straighten Ruler, 3D perspective keystone correction, crop & flip; 14 live GPU sliders, monotone cubic Tone Curves, 6-Band HSL Color Mixer, 7 adjustable-intensity film presets, recipe copy/paste (`Ctrl+Shift+C/V`), clipping warnings (`J`), split-curtain compare, hold `\` for Original, and atomic Save / Save As / Unsaved Guard.
- **Dedicated 11-Tool Annotate Workspace (`A`)**: Select/Pan, Arrow, Line, Rectangle, Ellipse, Pen, Highlighter, Step Counter, multi-style inline Text (Plain style + searchable CJK/EN System Font Picker), 3×3 multi-shape/multi-mode Mosaic, 120Hz isotropic auto-hiding dual-mode Eraser, continuous Brush/Eraser size sliders (`[` / `]`), HSV/Hex color picker, and drag-reorderable layer stack.
- **Image Inspector (`I`)**: Live 128-bin RGB/Luma column histogram with tonal telemetry, Oklab K-Means++ 5-swatch palette, and click-to-copy 3×2 Bento spec & full camera EXIF cards.
