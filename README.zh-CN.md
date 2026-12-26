<div align="center">
  <img src="resources/icon.png" width="84" alt="aicsiy 图标" />

  <h1>aicsiy</h1>

  <p>
    <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
    眼里只有画面本身的纯 Go 原生 GPU 暗房看图与 120Hz 轻量快编工作台
  </p>

  <p>
    <a href="https://github.com/KHWLGH/aicsiy/releases"><img src="https://img.shields.io/github/v/release/KHWLGH/aicsiy?include_prereleases&style=flat-square&logo=github&label=Release&color=0EA5E9" alt="GitHub Release" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/releases"><img src="https://img.shields.io/github/downloads/KHWLGH/aicsiy/total?style=flat-square&logo=github&label=Downloads&color=10B981" alt="GitHub Downloads" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/aicsiy/ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white&label=CI" alt="CI Status" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/blob/main/LICENSE"><img src="https://img.shields.io/github/license/KHWLGH/aicsiy?style=flat-square&label=License&color=334155" alt="License" /></a>
    <a href="https://github.com/KHWLGH/aicsiy/stargazers"><img src="https://img.shields.io/github/stars/KHWLGH/aicsiy?style=flat-square&logo=github&label=Stars&color=F59E0B" alt="GitHub Stars" /></a>
    <br />
    <a href="https://awesomemygo.dev/apps/aicsiy"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo" /></a>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/LINUX%20DO-%E7%90%86%E6%83%B3%E5%9E%8B%E7%A4%BE%E5%8C%BA-0F172A?style=flat-square&logo=linux&logoColor=white" alt="LINUX DO 社区" /></a>
  </p>

  <p>
    <a href="README.md">English</a> · <strong>简体中文</strong>
    &nbsp;|&nbsp;
    <a href="#下载与安装">下载安装</a> ·
    <a href="docs/GUIDE.zh-CN.md">使用手册</a> ·
    <a href="docs/DEVELOPMENT.zh-CN.md">开发指南</a> ·
    <a href="docs/PERFORMANCE.zh-CN.md">性能复测</a> ·
    <a href="CHANGELOG.md">更新日志</a>
  </p>
</div>

---

## 界面展示

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/zh/viewer-light.webp" />
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/zh/viewer.webp" />
    <img src="docs/screenshots/zh/viewer.webp" alt="aicsiy Fluent 2 深浅色主题看图界面" width="100%" />
  </picture>
  <br />
  <sub><strong>Fluent 2 桌面工作室</strong> — 跟随系统 / <a href="docs/screenshots/zh/viewer.webp">深色</a> / <a href="docs/screenshots/zh/viewer-light.webp">浅色</a> 三态外观（随 GitHub 明暗主题自动切换预览）、对称 40px 无缝顶底栏、居中工作区标签、零偏移底部导航、悬浮胶片条与静止自动隐藏界面。</sub>
</p>

<p align="center">
  <img src="docs/screenshots/zh/quickedit.webp" alt="120Hz 轻量快编与分屏对比" width="100%" />
  <br />
  <sub><strong>120Hz 轻量快编与分屏对比（<code>E</code>）</strong> — 16 项实时 GPU 滑块、自定义预设与 <code>.cube</code> 3D LUT、样条曲线、8 色域 HSL、瑕疵点修与拖拽分屏卷帘对比。</sub>
</p>

<p align="center">
  <img src="docs/screenshots/zh/crop.webp" alt="圆柱旋转刻度轮与构图裁剪" width="100%" />
  <br />
  <sub><strong>圆柱旋转刻度轮与三卡片裁剪（<code>C</code>）</strong> — 无边框 3D 圆柱校直刻度轮、水平校准标尺、3D 透视矫正、智能去白边与输出尺寸缩放。</sub>
</p>

> 更多界面截图详见 **[使用手册](docs/GUIDE.zh-CN.md#工作区与快编)**：[浅色主题](docs/GUIDE.zh-CN.md#暗房看图) · [双图对比](docs/GUIDE.zh-CN.md#双图对比) · [纯画布模式](docs/GUIDE.zh-CN.md#纯画布模式) · [专业检查器与 RAW](docs/GUIDE.zh-CN.md#专业检查器) · [12 工具标注](docs/GUIDE.zh-CN.md#12-工具标注工作区) · [图库与批处理](docs/GUIDE.zh-CN.md#图库批处理与安全保存) · [六栏设置中心](docs/GUIDE.zh-CN.md#六栏设置中心) · [压缩包浏览](docs/GUIDE.zh-CN.md#压缩包浏览)

## 核心特性

- **零遮挡 Fluent 2 桌面工作室**：支持**跟随系统 / 深色 / 浅色**原生主题与 Windows 11 DWM 圆角窗框、无眩光 GPU **Fluent 2 亚克力**弹出层、实底 WinUI 3 对话框、跟随系统/自定义强调色、极简无框空画布、零偏移底栏、静止自动隐藏工具栏（`2.2s`）与全幅无边**纯画布（`Tab`）**。
- **37 种查看与 11 种导出格式**：涵盖高速多核相机 RAW（`aicsiy-raw.dll`，ABI v4 RCD / X-Trans Markesteijn / DNG 双光源与 HueSatMap / Display P3 & Adobe RGB / 16 位，macOS/Linux 支持 `purego` 动态加载）、AVIF/HEIC/JXL、OpenEXR（含 PIZ/B44/DWA）、分层 PSD/PSB、BigTIFF、异步瓦片 SVG 与 WebP/GIF/APNG 动图（含 `0.25x–2.0x` 倍速与拆帧导出），支持纯 Go 有损 `VP8` / 无损 `VP8L` WebP、16 位 HDR PNG / 10 位 HDR HEIC·AVIF·JXL、真无损 JPEG 8×8 DCT 旋转与原地无损 EXIF 编辑（[支持格式与 HDR](docs/GUIDE.zh-CN.md#支持格式与-hdr)）。
- **原生 FP16 HDR 与精准色彩**：Windows HDR 下直走 Direct3D 11 FP16 scRGB 交换链，原生支持 OpenEXR、PQ/HLG、**UltraHDR JPEG**、**Apple HDR HEIC** 与 ISO 21496-1 Gain-Map AVIF；搭配 Windows WCS / macOS CoreGraphics / Linux X11·colord 实时多屏 ICC、ICC v4 `mAB`/`mBA`/`mpet`、ISO 18619 黑点补偿、GPU 显示器 ICC 3D LUT 与线性光 Lanczos Mipmap。
- **120Hz 快编、裁剪与 12 工具标注**：同窗 16 项 GPU 滑块（含降噪与胶片颗粒）、**自定义预设**、**`.cube` 3D LUT**、样条曲线、**8 色域 HSL**、无损瑕疵点修、3D 圆柱校直刻度轮、智能去白边、EXIF 相框与角落水印、**12 工具标注**（新增聚光灯及全工具单键切换）与原子保存防误覆盖。
- **双图对比（`C`）**：支持左右并排、上下并排、卷帘叠图与 **像素差异热力图（`Shift+D`，`compareDiff` GPU 着色器）**，配备归一化 Fit 同步缩放与平移、按住 `\` 瞬切叠影、检查器 A/B 规格对照与只读保护。
- **轻量图库与批处理（`G`）**：单行 40px 顶栏（左侧搜索框 + 数量，右侧精简为 `筛选 ▾` 与 `排序 ▾` 两个下拉面板，涵盖类型筛选、缩略图大小、全选、6 种排序与升降序/重排），支持筛选语法（`ext:` / `type:` / `>4k` / `<1080p`）以及多选批量模板重命名/转码导出/删除/双图对比。
- **阅读分析与克制通知**：拆分重做的**取色器（`11×11` 放大镜、可点切 `HEX`/`RGB`/`HSL`、方向键微调）**与**测距标尺（无放大镜遮挡、`Shift` 0°/45°/90° 吸附、端点拖拽、点击徽章复制、右键退出）**（`Shift+I`），**双页漫画阅读（`3`，支持从左到右与日漫从右到左）**、原生**系统 OCR**（Windows WinRT、macOS Apple Vision、Linux `tesseract`）文字识别与纯 Go **二维码识别**、检查器 RGB 分量波与 GPS 地图跳转、最近打开记录、**底部居中单槽位克制 HUD 提示**（普通操作 `1.6s` 点击穿透、错误提示 `5s` 可点击复制与关闭，零堆叠），支持 2 层**嵌套压缩包与 CJK 多编码识别**（[压缩包浏览](docs/GUIDE.zh-CN.md#压缩包浏览)）。
- **桌面日用打磨与安全保障**：`LCMapStringEx` 高速拼音排序（Unix 纯 Go 回退）、零锁目录监听（`SHChangeNotifyRegister` / `kqueue` / `inotify`）、原生 OLE 拖出、OneDrive/iCloud 云端占位检测、可选 Windows 资源管理器缩略图扩展（`aicsiy-thumb.dll`，流式 Seek 覆盖 PSD/EXR/DDS BC1–BC7·BC6H/TGA/QOI/KRA/SVG/RAW 及 Win10·LTSC 条件补位 WebP/HEIC/AVIF/JXL）、Linux `.desktop` 桌面集成、应用内自定义 UI 缩放（`75%–200%`）、多屏壁纸构图（Windows COM / macOS CoreGraphics + `osascript` / Linux `xrandr` + 桌面环境自动识别）、macOS/Linux CUPS 打印、官方 GitHub Releases HTTPS 直连 fail-closed SHA-256 安全更新（**设置 → 关于**）、`System32` DLL 搜索路径加固与 **72 项快捷键**（[快捷键与手势](docs/GUIDE.zh-CN.md#快捷键与手势)）。
- **纯 Go 单文件与体积控制**：主程序 `aicsiy.exe` 全程 `CGO_ENABLED=0` 零 C/C++ 运行时依赖（Windows x64 **`20.77 MiB`**，内嵌 **6 套** 预编译 DXBC 着色器，运行时 0 加载 `d3dcompiler_47.dll`）；可选纯 Rust 伴随动态库（`aicsiy-raw.dll` **`6.17 MiB`**、`aicsiy-thumb.dll` **`4.65 MiB`**）仅依赖系统/UCRT 运行库。各平台发行产物均执行 **30 MiB** 体积上限（[性能与画质复测](docs/PERFORMANCE.zh-CN.md)）。

## 下载与安装

前往 **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** 下载最新版本（首选 **Windows 10/11 安装包**，覆盖 x64 与原生 ARM64，同时提供便携版 ZIP 及 macOS / Linux 构建；自行编译说明见[开发指南](docs/DEVELOPMENT.zh-CN.md#环境要求与编译命令)）。

| 安装方式 | 发布包文件名 | 说明 |
| :--- | :--- | :--- |
| **Windows x64 安装包** *（推荐）* | `aicsiy-v*-windows-amd64-setup.exe` | 大多数 Windows 电脑首选。Inno Setup 7 向导跟随系统深浅色，升级时通过 Restart Manager 优雅关闭运行中的旧版进程，支持当前用户或所有用户安装、注册「打开方式」/「默认应用」、应用内直连升级，并可选启用 `aicsiy-thumb.dll` 资源管理器缩略图扩展（PSD/EXR/DDS/TGA/QOI/KRA/SVG/RAW 及 Win10/LTSC 缺失系统解码器时的 WebP/HEIC/AVIF/JXL）。 |
| **Windows ARM64 安装包** *（ARM 推荐）* | `aicsiy-v*-windows-arm64-setup.exe` | 面向 Windows 11 on ARM（`10.0.22000+`）的原生 ARM64 Inno Setup 7 安装包——原生安装至 64 位 `Program Files` 与原生注册表视图，随附原生 ARM64 `aicsiy.exe`、`aicsiy-raw.dll` 与 `aicsiy-thumb.dll`，支持从模拟 x64 版无缝原地迁移、Restart Manager 升级、「打开方式」/「默认应用」及资源管理器缩略图。 |
| **Windows x64 便携版 ZIP** | `aicsiy-v*-windows-amd64-portable.zip` | 免安装便携备选。解压即用，同目录内置 `portable.txt` 与 `aicsiy-raw.dll`，`settings.json`、`presets/`、临时更新目录 `updates/`（升级后自动清理）与 `logs/` 均就近存放（6 套 DXBC 着色器已内嵌主程序），零写入 `%APPDATA%` / `%LOCALAPPDATA%`。 |
| **Windows ARM64 便携版 ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | 面向 Windows on ARM 设备的免安装便携备选，包含 `portable.txt`、可选 ARM64 伴随动态库与完整许可声明。 |
| **macOS 安装包 / 归档** | `aicsiy-v*-darwin-{arm64,amd64}.dmg` / `aicsiy-darwin-{arm64,amd64}.tar.gz` | 面向 macOS 13+ 的纯 Go `.app` 应用包（临时签名/未公证，首次运行请在「隐私与安全性」放行或执行 `xattr -dr com.apple.quarantine`），支持 `⌘ Command` 快捷键、Apple Vision OCR、CoreGraphics 多屏 ICC 与壁纸、`kqueue` 监听、Unix 套接字单实例、`.icloud` 检测与 CUPS 打印。 |
| **Linux 安装包 / 归档** | `aicsiy-v*-linux-{amd64,arm64}.AppImage` / `aicsiy-linux-{amd64,arm64}.tar.gz` | 纯 Go 桌面构建，含 `.desktop` 桌面集成、`inotify`+`epoll` 目录监听、Unix 套接字单实例、X11/`colord` ICC、可选 `tesseract` OCR / CUPS `lp` / `xrandr` 壁纸与 GTK 3 / OpenGL 渲染。 |
| **SHA-256 校验文件** | `SHA256SUMS.txt` | 各发行产物的完整性校验摘要（未签名 Windows 构建如遇 SmartScreen 提示，请先核对 SHA-256）。 |

## 文档导航

| 文档 | 内容覆盖 |
| :--- | :--- |
| **[使用手册与完整参考](docs/GUIDE.zh-CN.md)** | 安装版与便携模式上手、全部工作区与快编/图库/批处理/OCR/双页功能、嵌套压缩包、37+11 格式与 HDR/ICC、72 项快捷键与手势 |
| **[技术架构与开发指南](docs/DEVELOPMENT.zh-CN.md)** | 完整技术栈、渲染管线架构图、6 套预编译着色器、RAW ABI v4、多平台 ICC/补丁、安全加固、构建测试与发版打包 |
| **[性能与画质复测](docs/PERFORMANCE.zh-CN.md)** | `v1.2.0` vs `v1.1.6` RAW / 缩略图 / 调色 / CIEDE2000 显色准确度复测、历史内存与显存基线、像素等价复核与体积 |
| **[更新日志](CHANGELOG.md)** | 中英双语版本索引 — 最新 **[1.3.0](changelog/1.3.0/zh-CN.md)** · [English](changelog/1.3.0/en-US.md) · [未发布草稿](changelog/unreleased/zh-CN.md) |
| **[测试样张库](testdata/samples/README.zh-CN.md)** | 28 种高分辨率 CC0 / 公共领域 / BSD-3-Clause 格式样张明细与来源溯源 |

## 从源码构建

基于 **Go 1.27+**（`CGO_ENABLED=0`）、[`egoist/mygo`](https://github.com/egoist/mygo)、**6 套预编译 Kage GPU 着色器**、**Direct3D 11 FP16 HDR** 与 **Windows DWM Fluent 2 / WIC** 构建，无需 GCC / MinGW / MSVC。完整编解码依赖、跨平台编译、着色器重建、无头 D3D11 截图与打包流程详见 **[技术架构与开发指南](docs/DEVELOPMENT.zh-CN.md)**。

```powershell
# Windows 纯 Go 发行构建（约 20.77 MiB，开启原生 FP16 HDR 与 6 套内嵌 DXBC 着色器）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 可选：构建纯 Rust 伴随 DLL（aicsiy-raw.dll 6.17 MiB 与 aicsiy-thumb.dll 4.65 MiB）
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1

# 静态检查与全量测试
$env:CGO_ENABLED = "0"
go vet -modfile build/go.hdr.mod ./...
go test -modfile build/go.hdr.mod -count=1 ./...
```

## 社区交流

- **LINUX DO 社区**：感谢 [**LINUX DO**](https://linux.do/)（新的理想型社区），欢迎各位佬友在社区交流使用体验与建议。
- **GitHub 社区**：欢迎前往 [GitHub Discussions](https://github.com/KHWLGH/aicsiy/discussions) 讨论想法，或在 [Issues](https://github.com/KHWLGH/aicsiy/issues) 反馈问题。
- **Awesome MyGo**：已收录于 [**Awesome MyGo**](https://awesomemygo.dev/apps/aicsiy)。

## 开源协议与致谢

- **开源协议**：基于 [MIT License](LICENSE) 发布。
- **第三方声明**：Windows 安装版与便携包随附 `THIRD-PARTY-NOTICES.txt`，涵盖所用 Go 组件及可选伴随动态库（`aicsiy-raw.dll` / `aicsiy-thumb.dll`）的许可声明；macOS 与 Linux 发布包则在各自归档内附带含 `libaicsiy_raw.{dylib,so}` 许可的 `THIRD-PARTY-NOTICES.txt`。Windows 安装向导由 [Inno Setup](https://jrsoftware.org/isinfo.php) 生成。
- **底层引擎**：基于 [`egoist/mygo`](https://github.com/egoist/mygo) 构建。
- **命名灵感**：源自 r-906 的歌曲 *《あなたしか見えないの》(All I Can See Is You)*。
- **样张溯源**：高分辨率测试素材版权与来源详见 [testdata/samples/README.zh-CN.md](testdata/samples/README.zh-CN.md)。
