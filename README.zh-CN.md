<div align="center">
  <img src="resources/icon.png" width="88" alt="aicsiy 图标" />

  <h1>aicsiy</h1>

  <p>
    <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
    眼里只有画面本身的纯 Go 原生 GPU 暗房看图与 120Hz 轻量快编工作台
  </p>

  <p>
    <a href="https://github.com/KHWLGH/aicsiy/releases">
      <img src="https://img.shields.io/github/v/release/KHWLGH/aicsiy?include_prereleases&style=flat-square&logo=github&label=Release&color=0EA5E9" alt="GitHub Release" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/stargazers">
      <img src="https://img.shields.io/github/stars/KHWLGH/aicsiy?style=flat-square&logo=github&label=Stars&color=F59E0B" alt="GitHub Stars" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/commits/main">
      <img src="https://img.shields.io/github/last-commit/KHWLGH/aicsiy/main?style=flat-square&logo=git&logoColor=white&label=Last%20Commit&color=10B981" alt="GitHub Last Commit" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/issues">
      <img src="https://img.shields.io/github/issues/KHWLGH/aicsiy?style=flat-square&logo=github&label=Issues&color=6366F1" alt="GitHub Issues" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy">
      <img src="https://img.shields.io/github/repo-size/KHWLGH/aicsiy?style=flat-square&label=Repo%20Size&color=475569" alt="GitHub Repo Size" />
    </a>
    <a href="https://github.com/KHWLGH/aicsiy/blob/main/LICENSE">
      <img src="https://img.shields.io/github/license/KHWLGH/aicsiy?style=flat-square&label=License&color=334155" alt="GitHub License" />
    </a>
  </p>

  <p>
    <a href="README.md">English</a> · <strong>简体中文</strong> · <a href="CHANGELOG.md">更新日志 / Changelog</a>
  </p>

  <p>
    <a href="#界面展示">界面展示</a> ·
    <a href="#核心能力">核心能力</a> ·
    <a href="#技术栈">技术栈</a> ·
    <a href="#支持格式">支持格式</a> ·
    <a href="#性能架构">性能架构</a> ·
    <a href="#常用快捷键">快捷键</a> ·
    <a href="#构建与测试">构建与测试</a> ·
    <a href="#目录结构">目录结构</a>
  </p>
</div>

---

## 项目简介

灵感源自 r-906 的歌曲 *《あなたしか見えないの》(All I Can See Is You)*，**aicsiy** 专注于零遮挡的纯粹看图体验与同窗 120Hz 轻量修图。基于 [`egoist/mygo`](https://github.com/egoist/mygo) 与自定义 Kage GPU 着色器构建，全程 `CGO_ENABLED=0` 零 C/C++ 依赖，编译为单一约 **20 MB** 可执行文件，开箱即享 **Windows 11 原生系统云母**、**液态玻璃折射**、**全尺寸相机 RAW** 与 **原生 FP16 HDR** 直显。

> **核心亮点**
> - **单一 ~20 MB 可执行文件**：纯 Go（`CGO_ENABLED=0`）编译，零 Electron/WebView 开销，支持开箱即用的**真便携模式（`portable.txt`）**。
> - **37 种图片扩展名原生覆盖**：常规光栅、动图（GIF / APNG / 流式动图 WebP）、异步瓦片 SVG、Photoshop PSD、AVIF / HEIC / JXL、OpenEXR HDR、`.cur`/`.dib` 与 9 大品牌相机 RAW。
> - **120Hz 原生 GPU 管线**：实时调色、样条曲线、6 色域 HSL、分屏卷帘对比、11 工具标注工作区与安全原子导出。
> - **日用级体验打磨**：零遮挡纯画布、长图适宽阅读、Explorer 同款中文拼音排序、原生 OLE 拖出、OneDrive 云文件保护、Windows 默认应用与系统打印集成。

---

## 界面展示

<p align="center">
  <img src="docs/screenshots/zh/viewer.webp" alt="aicsiy 普通暗房看图与液态玻璃界面" width="100%" />
  <br />
  <sub><strong>暗房看图与液态玻璃</strong> — 根据照片主色生成的氛围流光背景、分层 GPU 液态玻璃胶囊顶栏、底部胶片条与快捷操作栏。</sub>
</p>

<p align="center">
  <img src="docs/screenshots/pure-canvas.webp" alt="aicsiy 纯看图 / 纯画布模式" width="100%" />
  <br />
  <sub><strong>纯看图模式（<code>Tab</code>）</strong> — 一键隐去全部顶栏、底栏、胶片条与窗口按钮，画面纵向贴边铺满，真正做到「眼里只有画面本身」的零遮挡沉浸观片体验（鼠标移至底部时自动浮现退出胶囊）。</sub>
</p>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/zh/inspector.webp" alt="专业图像信息检查器与 RAW 显影" width="100%" />
      <br />
      <strong>专业检查器与全尺寸 RAW（<code>I</code>）</strong><br />
      <sub>128-bin 实时光色直方图、Oklab 5 色主色卡、3×2 Bento 规格卡片及完整 Canon CR2 RAW 相机 EXIF。</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/zh/quickedit.webp" alt="120Hz 轻量快编与分屏对比" width="100%" />
      <br />
      <strong>120Hz 轻量快编与分屏对比（<code>E</code>）</strong><br />
      <sub>实时 GPU 光影滑块、可调强度胶片预设、样条曲线、6 色域 HSL 与实时拖拽分屏卷帘对比。</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/zh/crop.webp" alt="弧形液态玻璃校直拨盘与裁剪" width="100%" />
      <br />
      <strong>弧形校直拨盘与构图裁剪（<code>C</code>）</strong><br />
      <sub>画面中线对齐的液态玻璃弧形校直拨盘、水平校准标尺、3D 透视矫正、多比例裁剪与多种构图网格。</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/zh/annotate.webp" alt="11 工具标注工作区" width="100%" />
      <br />
      <strong>11 工具独立标注工作区（<code>A</code>）</strong><br />
      <sub>支持箭头、几何图形、序号、中英文可搜索系统字体文字、3×3 马赛克、双模式橡皮擦与可排序图层栈。</sub>
    </td>
  </tr>
</table>

<details>
  <summary><strong>展开更多截图：设置中心与液态玻璃外观定制（<code>Ctrl+,</code>）</strong></summary>
  <br />
  <p align="center">
    <img src="docs/screenshots/zh/settings.webp" alt="设置中心与外观配置" width="90%" />
    <br />
    <sub>中英双语实时切换、透明/磨砂液态玻璃材质、连续着色浓度滑块、无障碍视觉开关与三种暗房画布背景。</sub>
  </p>
</details>

---

## 核心能力

| 模块 | 能力特性 |
| :--- | :--- |
| **暗房与液态玻璃** | 三种暗房底色（Windows 11 22H2+ `系统云母`、`氛围流光` Oklab 照片环境光晕 + 沉静工作室欢迎页、`暗房柔灰`），GPU 液态玻璃（`透明` / `磨砂`、连续着色浓度、实时生效的`减弱透明度`与`增强对比度`），真正零遮挡纯画布（`Tab`）、长图适宽阅读（`2`）、切图锁定缩放/位置（`L`）、浅/深透明棋盘格（`Shift+G`）、原生 OLE 拖出与真多实例并发窗口（`Ctrl+N`）。 |
| **37 扩展名 · RAW · HDR** | 纯 Go（`CGO_ENABLED=0`）原生覆盖 Photoshop PSD、AVIF / HEIC / JXL、OpenEXR（支持 `displayWindow`）、O(1) 内存流式动图 WebP、异步瓦片 SVG、`.cur`/`.dib` 等 37 种图片扩展名与 9 种相机 RAW；完整 ICC + Display P3/BT.2020 SDR 色彩管理；RAW `<10ms` 秒开预览并原地无缝升级为全尺寸原图；Windows 原生 FP16 scRGB HDR 直显与 16 位 BT.2020/PQ PNG 导出。 |
| **120Hz 轻量快编（`E`）** | 画面中线对齐的液态玻璃弧形校直拨盘、水平校准标尺、3D 透视矫正、多比例裁剪、翻转与支持撤销的输出缩放（Resize）；14 项实时 GPU 光影色彩滑块、RGB/亮度样条曲线、6 色域 HSL、7 款可调强度胶片预设、配方复制粘贴、过曝/欠曝警示（`J`）、分屏卷帘与按住 `\` 瞬时对比原图；另存为主操作的安全保存弹窗（支持单次导出格式/画质/垫底色与隐私 EXIF 剥离）。 |
| **11 工具标注（`A`）** | 独立可缩放标注工作区：选择/漫游、箭头、直线、矩形、椭圆、画笔、荧光笔、序号、中英文双向别名可搜索系统字体文字、3 形状 × 3 样式马赛克、120Hz 跟手自动隐藏双模式橡皮擦、连续笔刷/橡皮尺寸滑块及拖拽排序图层。 |
| **专业检查器（`I`）** | 128-bin 实时柱状光色直方图（调色时 120Hz 联动）、Oklab K-Means++ 5 色主色卡，以及单击即可复制的 3×2 Bento 规格卡片与完整相机 EXIF（镜头、曝光、等效焦距、白平衡、测光、GPS、显存估算）。 |

---

## 技术栈

<p>
  <strong>编程语言与运行时</strong><br />
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27+" />
  <img src="https://img.shields.io/badge/Pure%20Go-CGO__ENABLED%3D0-0284C7?style=flat-square&logo=go&logoColor=white" alt="Pure Go" />
  <img src="https://img.shields.io/badge/FFI-ebitengine%2Fpurego-0F766E?style=flat-square&logo=github&logoColor=white" alt="purego" />
</p>

<p>
  <strong>UI 框架与 GPU 渲染管线</strong><br />
  <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/UI%20Framework-egoist%2Fmygo%20v0.10-0EA5E9?style=flat-square&logo=github&logoColor=white" alt="egoist/mygo" /></a>
  <img src="https://img.shields.io/badge/Shaders-Kage%20GPU-7C3AED?style=flat-square" alt="Kage GPU Shaders" />
  <img src="https://img.shields.io/badge/Windows%20GPU-Direct3D%2011%20%C2%B7%20FP16%20HDR-1E293B?style=flat-square" alt="Direct3D 11" />
  <img src="https://img.shields.io/badge/macOS%20GPU-Metal-1E293B?style=flat-square&logo=apple&logoColor=white" alt="Metal" />
  <img src="https://img.shields.io/badge/Linux%20GPU-OpenGL-1E293B?style=flat-square&logo=opengl&logoColor=white" alt="OpenGL" />
  <img src="https://img.shields.io/badge/Typography-go--text%2Ftypesetting-475569?style=flat-square" alt="go-text/typesetting" />
</p>

<p>
  <strong>系统原生能力与纯 Go 编解码栈</strong><br />
  <img src="https://img.shields.io/badge/Windows%20Native-DWM%20System%20Mica%20%C2%B7%20WIC%20COM-0369A1?style=flat-square" alt="Windows DWM and WIC" />
  <img src="https://img.shields.io/badge/AVIF-gav1d-0D9488?style=flat-square" alt="gav1d" />
  <img src="https://img.shields.io/badge/HEIC%2FHEIF-h265-0D9488?style=flat-square" alt="h265" />
  <img src="https://img.shields.io/badge/JPEG%20XL-jxl-0D9488?style=flat-square" alt="jxl" />
  <img src="https://img.shields.io/badge/DDS%2FJXR%2FKRA%2FQOI%2FTGA-picsetgo-0D9488?style=flat-square" alt="picsetgo" />
  <img src="https://img.shields.io/badge/Raster-golang.org%2Fx%2Fimage-00ADD8?style=flat-square&logo=go&logoColor=white" alt="x/image" />
</p>

| 架构分层 | 核心技术 / 依赖 | 在 `aicsiy` 中的职责 |
| :--- | :--- | :--- |
| **核心语言** | `Go 1.27+`（`CGO_ENABLED=0`） | 零 CGO 单文件静态编译、高并发解码调度与针对大图浏览调优的低停顿 GC（`GOGC=200`, `GOMEMLIMIT=1.5GiB`）。 |
| **原生 GPU UI** | [`egoist/mygo`](https://github.com/egoist/mygo)、`go-text/typesetting` | 即时模式原生 GPU 界面引擎、多实例窗口管理、HiDPI 中英文精准排版、系统文件框与剪贴板交互。 |
| **着色器与图形** | `Kage`（`grade.kage`、液态玻璃）、`Direct3D 11` / `Metal` / `OpenGL` | 120Hz 实时液态玻璃折射、调色滑块、样条曲线、6 色域 HSL、溢出警示以及 FP16 scRGB 原生 HDR 交换链。 |
| **系统级桥接** | `ebitengine/purego`、Win32 `DWM` / `WIC` COM vtable | 无 CGO 调用 Windows 11 22H2+ 系统云母、常驻 WIC SIMD 解码、全尺寸 RAW 显影、OLE 拖出、资源管理器 `StrCmpLogicalW` 拼音排序、JumpList、系统打印与默认应用注册。 |
| **编解码管线** | `gav1d`、`h265`、`jxl`、`picsetgo`、`golang.org/x/image`、自研纯 Go | 原生覆盖 37 种扩展名：Photoshop PSD、AVIF、HEIC、JPEG XL、OpenEXR、异步瓦片 SVG、流式动图 WebP、APNG、DDS、TGA、QOI、KRA、CUR/DIB 与 9 种相机 RAW。 |
| **色彩与元数据** | 自研 `internal/radiance` & `internal/imgmeta` | CICP / PQ / HLG / 线性 EXR / ISO 21496-1 Gain-Map 色彩科学、Oklab K-Means++ 主色提取与零依赖 EXIF/RAW 解析。 |

---

## 支持格式

全部 **37 种图片扩展名** 均配有自动化解码回归测试，测试素材来源与 CC0 / 开源合规清单见 [`testdata/samples/README.md`](testdata/samples/README.md)。

| 分类 | 格式列表 | 说明 |
| :--- | :--- | :--- |
| **常规光栅** | `JPEG`（`.jpg/.jpeg/.jpe/.jfif`）, `PNG`, `WebP`, `BMP`（`.bmp/.dib`）, `TIFF`（`.tif/.tiff`）, `ICO`, `CUR` | Windows 下对 8-bit SDR 光栅走原生 WIC SIMD 分带加速并自动回退纯 Go；支持多页 TIFF / ICO 翻页与单页导出。 |
| **动图与矢量** | `GIF`, `APNG`, `动图 WebP`, `SVG` | O(1) 内存流式动图 WebP 与像素炸弹防护 GIF/APNG 播放（支持循环次数与单帧步进）；SVG 支持异步缩放瓦片光栅化，任意放大皆锐利。 |
| **次世代与专业** | `Photoshop PSD`, `AVIF`, `HEIC`, `HEIF`, `JPEG XL (JXL)`, `OpenEXR`, `JPEG XR (JXR/.wdp/.hdp)`, `DDS`, `TGA`, `QOI`, `Krita (KRA)` | 完整 ICC / CMYK / 灰度 / SDR CICP 色彩管理与 OpenEXR `displayWindow` 合成；8-bit SDR `HEIC / JXR` 支持 WIC 加速，10/12-bit 与 HDR 自动走纯 Go `gav1d` / `h265` / `jxl`。 |
| **原生 HDR** | 线性 `EXR`、CICP `PQ / HLG`（`PNG / HEIC / AVIF / JXL`）、ISO 21496-1 `Gain-Map AVIF` | Windows 开启 HDR 后由 GPU 着色器在 FP16 scRGB 交换链直出；SDR 屏幕自动平滑色调映射。 |
| **相机 RAW（9）** | `CR2`, `CR3`, `NEF`, `ARW`, `DNG`, `RAF`, `ORF`, `RW2`, `PEF` | `<10ms` 瞬时呈现机内预览，后台通过 Windows 原生 `Microsoft Raw Image Decoder` / WIC 就地升级为全尺寸原图。 |

---

## 性能架构

为了在纯 Go 架构下做到冷启动与切图“无感”，关键路径逐级进行了针对性优化：

| 环节 | 工程机制 | 实测 / 目标指标 |
| :--- | :--- | :--- |
| **冷启动首帧** | 启动即并行预编译首帧着色器（液态玻璃胶囊 + `grade.kage`）并命中 `.dxbc` 磁盘缓存；常规 SDR 图在预热前直走 0ms 硬件纹理通道。 | 零首帧卡顿 |
| **大目录秒开** | `OpenPathsFast` 立即解码目标图片，同目录扫描与自然排序在后台异步水合。 | 万图目录 **~0.05ms** 即刻开解 |
| **高分辨率解码** | 常驻锁定线程 WIC COM 池复用 `IWICImagingFactory` + L3 友好 `sync.Pool` 256 行条带缓冲与零边界检查并行解包。 | 5K JPEG（`5278×3519`）**~48ms**（`3.1×` 标准库）；缩略图 **~1ms** |
| **切图与预取** | 方向动量非对称预取 `[0, +1, +2, -1, +3, +4, -2]`、后台预建 Fit 级 Mipmap（`≤1280px`）、0ms 缩略图承接与 `<90ms` 静默抑制。 | 主线程 `DisplayBitmap` **0ms**、零白屏 |
| **120Hz 调色与导出** | `GradeEvaluator` 外提配方常量与色温矩阵至像素循环外；EXR 与所见即所得 CPU 导出全核并行。 | 实时 128-bin 调色直方图 **~0.5ms / 帧** |

---

## 常用快捷键

所有快捷键均可在 **「设置 → 快捷键」（`Ctrl+,`）** 中查看与自定义。

| 分类 | 快捷键 | 功能说明 |
| :--- | :--- | :--- |
| **导航与缩放** | `←` / `→`、`PgUp` / `PgDn`、鼠标侧键、触控板横向双指滑 | 上一张 / 下一张 / 首张 / 末张（保留每张图的编辑会话） |
| | 滚轮 / 双指捏合 / 双击画布 | 光标锚点无级缩放 / 切换「适应窗口 ↔ 1:1」（适宽模式下滚轮上下滚动长图） |
| | `0` / `1` / `2` / `L` / `+` / `-` / `Z` | 适应窗口 / 1:1 / 适应宽度（长图） / 锁定缩放与位置 / 放大缩小 / 像素锐利放大 |
| **视图与窗口** | `Tab` / `F11`（`Esc` 退出） / `P` / `Shift+G` | 纯画布模式 / 全屏模式 / 窗口始终置顶 / 浅深透明棋盘格 |
| | `I` / `T` / `G` / `B` | 切换右侧检查器 / 底部胶片条 / 图库网格 / 循环切换暗房底色 |
| | `Ctrl+N` / `Ctrl+W` / `Ctrl+K` / `Ctrl+,` | 新建独立窗口 / 关闭窗口 / 命令面板 / 设置中心（含手动检查更新） |
| **快编与标注** | `E` / `C` / `A` / `Esc` | 进入或退出快编 / 裁剪页 / 独立标注工作区 / 逐级返回 |
| | `R` / `Shift+R` / `X` / `O` | 顺时针 / 逆时针旋转 90° / 交换裁剪比例 / 切换构图网格 |
| | 按住 `\` / `J` / `[` `]` | 瞬时对比原图 / 高光阴影溢出警示 / 调节笔刷与橡皮大小 |
| | `Ctrl+Shift+C` / `Ctrl+Shift+V` | 复制 / 粘贴调色配方到其他图片 |
| **文件与剪贴板** | `Ctrl+O` / `Ctrl+Shift+O` / `Ctrl+V` / `F2` | 打开图片 / 在新窗口打开 / 粘贴剪贴板图片或文件 / 重命名图片 |
| | `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | 复制合成图 / 保存弹窗（默认高亮另存为） / 原子覆盖原图 |
| | `Ctrl+Z` / `Ctrl+Y` / `Delete` / `Shift+Delete` | 撤销 / 重做 / 移至回收站 / 永久删除（二次危险确认） |

---

## 构建与测试

### 环境要求与平台支持说明
- **Go 1.27+**（全程 `CGO_ENABLED=0`，无需 GCC / MinGW / MSVC / CMake）
- **Windows 10/11（主力一等支持平台）**：完整提供 D3D11 + 原生 FP16 HDR、Windows 11 22H2+ DWM 系统云母、WIC RAW/HEIC/JXR 加速、OLE 拖出、系统打印、默认应用集成与 Inno Setup / Winget / 便携版 ZIP 打包。
- **macOS / Linux（实验性纯 Go 构建）**：可零 CGO 编译运行基础看图、快编与标注功能，Windows 专属系统菜单项（设为壁纸、系统打印、打开方式、默认应用）会自动隐藏。

### 1. Windows 纯 Go 完整版构建与发行打包（开启原生 FP16 HDR）

```powershell
# 自动将 patches/mygo-hdr.patch 应用至系统模块缓存并构建 build/aicsiy.exe
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 打包便携版 ZIP（自带 portable.txt）、可选 Inno Setup 安装包、SHA256SUMS.txt 与 Winget 清单
powershell -ExecutionPolicy Bypass -File scripts/package.ps1 -SkipBuild
```

> **真便携模式（Portable Mode）**：只需在 `aicsiy.exe` 同目录放置空文件 `portable.txt`（便携版 ZIP 已内置），即可将 `settings.json`、着色器缓存与崩溃日志全部保存在程序所在目录，不在 `%APPDATA%` 留下残留。

### 2. 标准零补丁直编与跨平台编译

```bash
# 标准零补丁直编（无需执行 build.ps1，开箱即用）
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# 跨平台编译（macOS / Linux，纯 Go）
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy

# 可选：重新生成多尺寸 icon.ico 与 Windows PE .syso 资源
go run scripts/genicon.go
```

### 3. 运行全量测试套件

```powershell
# 覆盖所有核心包、无头 UI 测试、28 格式兼容性与导出一致性
$env:CGO_ENABLED = "0"
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags aicsiy_hdrtest ./internal/editor
```

---

## 目录结构

```text
aicsiy/
├── cmd/aicsiy/          # 程序入口、窗口生命周期、CLI 极速启动与 Windows JumpList
├── docs/screenshots/    # 双语（en/ & zh/）高分辨率实机界面展示截图
├── internal/
│   ├── app/             # 应用状态、异步目录水合播放列表、配置与快捷键系统
│   ├── cache/           # 方向动量 RingCache、异步缩略图库、Oklab 色卡与直方图
│   ├── decoder/         # 28 格式解码管线、常驻 WIC 线程池、RAW 与 Mipmap 金字塔
│   ├── editor/          # 120Hz Kage GPU 调色着色器、WYSIWYG CPU 导出与标注引擎
│   ├── imgmeta/         # 零依赖 EXIF、RAW 预览与内嵌缩略图解析器
│   ├── radiance/        # CICP / PQ / HLG / OpenEXR / Gain-Map 线性色彩科学
│   ├── ui/              # 液态玻璃控件、暗房舞台、快编工作台、标注与设置中心
│   ├── i18n/            # 简体中文 / English 实时双语本地化
│   ├── platform/        # 原生文件框、剪贴板、回收站与免管理员 HKCU 文件关联
│   └── wincom/          # 极简纯 Go Windows COM vtable 调用封装
├── patches/             # 本地精简补丁（mygo-hdr.patch，提供 FP16 HDR 与 GPU16 纹理）
├── resources/           # 内嵌应用图标与 Windows PE 资源
├── scripts/             # 纯 Go 补丁脚本、Windows 构建脚本与图标生成工具
└── testdata/samples/    # 28 种格式 CC0 / 开源合规高分辨率测试样张库
```

---

## 更新日志与致谢

- **版本记录**：详见 [CHANGELOG.md](CHANGELOG.md)（中英双语）。
- **样张溯源**：详见 [testdata/samples/README.md](testdata/samples/README.md)（CC0 / Public Domain / BSD-3-Clause 授权明细）。
- **底层原生 GPU UI 驱动**：[`egoist/mygo`](https://github.com/egoist/mygo)
- **命名灵感**：r-906 — *《あなたしか見えないの》(All I Can See Is You)*
