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
  <sub><strong>120Hz 轻量快编与分屏对比（<code>E</code>）</strong> — 实时 GPU 滑块、胶片预设、样条曲线、6 色域 HSL 与拖拽分屏卷帘对比。</sub>
</p>

<p align="center">
  <img src="docs/screenshots/zh/crop.webp" alt="圆柱旋转刻度轮与构图裁剪" width="100%" />
  <br />
  <sub><strong>圆柱旋转刻度轮与三卡片裁剪（<code>C</code>）</strong> — 无边框 3D 圆柱校直刻度轮、水平校准标尺、3D 透视矫正与输出尺寸缩放。</sub>
</p>

> 更多界面截图详见 **[使用手册](docs/GUIDE.zh-CN.md#工作区与快编)**：[浅色主题](docs/GUIDE.zh-CN.md#暗房看图) · [双图对比](docs/GUIDE.zh-CN.md#双图对比) · [纯画布模式](docs/GUIDE.zh-CN.md#纯画布模式) · [专业检查器与 RAW](docs/GUIDE.zh-CN.md#专业检查器) · [11 工具标注](docs/GUIDE.zh-CN.md#11-工具标注工作区) · [图库网格](docs/GUIDE.zh-CN.md#图库网格与安全保存) · [六栏设置中心](docs/GUIDE.zh-CN.md#六栏设置中心) · [压缩包浏览](docs/GUIDE.zh-CN.md#压缩包浏览)

## 核心特性

- **零遮挡 Fluent 2 桌面工作室**：支持**跟随系统 / 深色 / 浅色**原生主题与 Windows 11 DWM 圆角窗框、无眩光 GPU **Fluent 2 亚克力**弹出层、实底 WinUI 3 对话框、跟随系统/自定义强调色、极简无框空画布、零偏移底栏、静止自动隐藏工具栏（`2.2s`）与全幅无边**纯画布（`Tab`）**。
- **37 种查看与 11 种导出格式**：涵盖高速多核相机 RAW（`aicsiy-raw.dll`，ABI v3 DNG 双光源 / Display P3 / 16 位）、AVIF/HEIC/JXL、EXR、PSD、瓦片 SVG 与 WebP/GIF/APNG 动图，支持无损 `VP8L` WebP 与 16 位 HDR PNG（[支持格式与 HDR](docs/GUIDE.zh-CN.md#支持格式与-hdr)）。
- **原生 FP16 HDR 与精准色彩**：Windows HDR 下直走 Direct3D 11 FP16 scRGB 交换链，支持 OpenEXR、PQ/HLG 与 Gain-Map AVIF，搭配多屏实时 ICC、ISO 18619 黑点补偿与 33³ 四面体 3D LUT、PNG `gAMA`/`cHRM` 与 JPEG EXIF Adobe RGB 回退，以及线性光 Lanczos Mipmap 与 GPU 下采样。
- **120Hz 快编、裁剪与标注**：同窗实时 GPU 调色、样条曲线、6 色域 HSL、3D 圆柱旋转校直刻度轮、3D 透视矫正、11 工具标注与原子保存防误覆盖。
- **压缩包直览**：内置支持直接翻阅普通 ZIP/CBZ 与 TAR / TAR.GZ / TAR.BZ2；安装 7-Zip 或 NanaZip 后扩展支持 7z、RAR、TAR.XZ/ZST 与加密包，编辑结果可另存到包外（[压缩包浏览](docs/GUIDE.zh-CN.md#压缩包浏览)）。
- **只读双图对比（`C`）**：支持左右并排与卷帘叠图（`Ctrl+点击` 胶片条缩略图、看图右键一级菜单或按 `C` 直达）、归一化 Fit 同步缩放与平移、按住 `\` 瞬切叠影、检查器 A/B 规格对照与只读防误删保护。
- **桌面日用打磨**：Explorer 同款中文拼音排序、原生 OLE 拖出、OneDrive/iCloud 云端占位缩略图与延迟加载胶囊、可选 Windows 资源管理器缩略图扩展（`aicsiy-thumb.dll`，覆盖 PSD/EXR/DDS/TGA/QOI/KRA/SVG/JXL）、独立于系统 DPI 的**应用内自定义 UI 缩放（`75%–200%`）**、交互式多屏**桌面壁纸裁剪与构图**（`IDesktopWallpaper` COM + 任务栏参考线）、全窗六栏设置中心与灯箱图库、内置 SHA-256 校验安全更新（**设置 → 关于**，支持自定义 HTTPS GitHub 加速镜像与连接测试，自动检查默认关闭且后台失败静默）以及 **53 项可自定义快捷键**（[快捷键与手势](docs/GUIDE.zh-CN.md#快捷键与手势)）。
- **纯 Go 单文件与性能保障**：主程序 `aicsiy.exe` 全程 `CGO_ENABLED=0` 零 C/C++ 运行时依赖（Windows x64 约 **18.07 MiB**，内嵌预编译 DXBC 着色器，运行时 0 加载 `d3dcompiler_47.dll`）；可选纯 Rust 伴随动态库（`aicsiy-raw.dll` `5.73 MiB`、`aicsiy-thumb.dll` `3.69 MiB`）仅依赖系统/UCRT 运行库。Windows / macOS / Linux 的 amd64 与 arm64 发布产物均执行 **30 MiB** 体积上限（[性能与画质复测](docs/PERFORMANCE.zh-CN.md)）。

## 下载与安装

前往 **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** 下载最新版本（主推 Windows 10/11 x64，同时提供 Windows arm64 与实验性 Linux / macOS 构建；自行编译说明见[开发指南](docs/DEVELOPMENT.zh-CN.md#环境要求与编译命令)）。

| 安装方式 | 发布包文件名 | 说明 |
| :--- | :--- | :--- |
| **Windows x64 便携版 ZIP** *（推荐）* | `aicsiy-v*-windows-amd64-portable.zip` | 解压即用，同目录内置 `portable.txt` 与 `aicsiy-raw.dll`，`settings.json`、临时更新目录 `updates/`（升级后自动清理）与 `logs/` 均就近存放（DXBC 着色器已内嵌主程序），零写入 `%APPDATA%` / `%LOCALAPPDATA%`。 |
| **Windows x64 安装包** | `aicsiy-v*-windows-amd64-setup.exe` | Inno Setup 7 安装向导跟随系统深浅色，升级时通过 Restart Manager 优雅关闭运行中的旧版进程。可为当前用户或所有用户安装、注册「打开方式」/「默认应用」，并可选启用 `aicsiy-thumb.dll` 资源管理器缩略图扩展（PSD/EXR/DDS/TGA/QOI/KRA/SVG 及缺失解码器时的 JXL）。 |
| **Windows arm64 便携版 ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | 面向 Windows on ARM 设备，同样包含 `portable.txt` 与完整许可声明。 |
| **Linux / macOS 归档** *(实验性)* | `aicsiy-{linux,darwin}-{amd64,arm64}.tar.gz` | 纯 Go 单文件构建（含许可声明；macOS 为未公证二进制，首次运行需手动放行）。 |
| **SHA-256 校验文件** | `SHA256SUMS.txt` | 各发行产物的完整性校验摘要（未签名 Windows 构建如遇 SmartScreen 提示，请先核对 SHA-256）。 |

## 文档导航

| 文档 | 内容覆盖 |
| :--- | :--- |
| **[使用手册与完整参考](docs/GUIDE.zh-CN.md)** | 快速上手与便携模式、全部工作区与快编功能、压缩包浏览、37+11 格式与 HDR/ICC、53 项快捷键与手势 |
| **[技术架构与开发指南](docs/DEVELOPMENT.zh-CN.md)** | 完整技术栈、渲染管线架构图、5 套预编译着色器、构建测试、无头 GPU 截图与发版打包 |
| **[性能与画质复测](docs/PERFORMANCE.zh-CN.md)** | `v1.2.0` vs `v1.1.6` RAW / 缩略图 / 调色 / CIEDE2000 显色准确度复测、历史内存与显存基线、像素等价复核与体积 |
| **[更新日志](CHANGELOG.md)** | 中英双语版本索引 — 最新 **[1.2.0](changelog/1.2.0/zh-CN.md)** · [English](changelog/1.2.0/en-US.md) |
| **[测试样张库](testdata/samples/README.zh-CN.md)** | 28 种高分辨率 CC0 / 公共领域 / BSD-3-Clause 格式样张明细与来源溯源 |

## 从源码构建

基于 **Go 1.27+**（`CGO_ENABLED=0`）、[`egoist/mygo`](https://github.com/egoist/mygo)、**Kage GPU 着色器**、**Direct3D 11 FP16 HDR** 与 **Windows DWM Fluent 2 / WIC** 构建，无需 GCC / MinGW / MSVC。完整编解码依赖、跨平台编译、着色器重建、无头 D3D11 截图与打包流程详见 **[技术架构与开发指南](docs/DEVELOPMENT.zh-CN.md)**。

```powershell
# Windows 纯 Go 发行构建（约 18.07 MiB，开启原生 FP16 HDR 与内嵌 DXBC 着色器）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 可选：构建纯 Rust 伴随 DLL（aicsiy-raw.dll 与 aicsiy-thumb.dll）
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
- **第三方声明**：安装版和便携包随附 `THIRD-PARTY-NOTICES.txt`，列出所用 Go 组件的许可。Windows 安装向导由 [Inno Setup](https://jrsoftware.org/isinfo.php) 生成。
- **底层引擎**：基于 [`egoist/mygo`](https://github.com/egoist/mygo) 构建。
- **命名灵感**：源自 r-906 的歌曲 *《あなたしか見えないの》(All I Can See Is You)*。
- **样张溯源**：高分辨率测试素材版权与来源详见 [testdata/samples/README.zh-CN.md](testdata/samples/README.zh-CN.md)。
