# Changelog / 更新日志

> 本文档同时提供 **简体中文** 与 **English** 双语记录。项目当前处于早期活跃开发阶段，所有功能演进统一归入 `v0.1.0` 基线版本。
>
> All notable changes to **aicsiy** are documented here in **Simplified Chinese** and **English**. While under active initial development, changes are consolidated under `v0.1.0`.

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
