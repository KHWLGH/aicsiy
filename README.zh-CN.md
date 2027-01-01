<div align="center">
  <img src="resources/icon.png" width="84" alt="aicsiy 图标" />

  <h1>aicsiy</h1>

  <p>
    <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
    眼里只有画面本身的纯 Go 原生 GPU 看图与轻量快编工具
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
    <img src="docs/screenshots/zh/viewer.webp" alt="aicsiy 深色与浅色主题看图界面" width="100%" />
  </picture>
  <br />
  <sub><strong>看图界面</strong> — <a href="docs/screenshots/zh/viewer.webp">深色</a>与<a href="docs/screenshots/zh/viewer-light.webp">浅色</a>示例均使用「悬浮」预设，搭配 16 px 圆角和标准阴影。按 <code>T</code> 可收起底部胶片条。</sub>
</p>

<p align="center">
  <img src="docs/screenshots/zh/quickedit.webp" alt="轻量快编与分屏对比" width="100%" />
  <br />
  <sub><strong>轻量快编（<code>E</code>）</strong> — 16 项 GPU 调色滑块、自定义预设与 <code>.cube</code> 3D LUT、曲线、8 色域 HSL、瑕疵点修与分屏对比。</sub>
</p>

<p align="center">
  <img src="docs/screenshots/zh/crop.webp" alt="裁剪、水平校直与透视矫正" width="100%" />
  <br />
  <sub><strong>裁剪与透视矫正（<code>C</code>）</strong> — 水平校直刻度盘、画线拉直、透视矫正、智能去白边与输出尺寸调整。</sub>
</p>

> 更多截图见**[使用手册](docs/GUIDE.zh-CN.md#主要功能)**：[浅色主题](docs/GUIDE.zh-CN.md#看图) · [双图对比](docs/GUIDE.zh-CN.md#双图对比) · [纯画布模式](docs/GUIDE.zh-CN.md#纯画布模式) · [照片信息](docs/GUIDE.zh-CN.md#照片信息) · [标注](docs/GUIDE.zh-CN.md#标注) · [图库、批处理与保存](docs/GUIDE.zh-CN.md#图库批处理与保存) · [设置](docs/GUIDE.zh-CN.md#设置) · [压缩包浏览](docs/GUIDE.zh-CN.md#压缩包浏览)

## 核心特性

- **滚轮与图片外观**。可将滚轮设为缩放、切图或平移。看长截图时按 `2` 适应宽度，查看超宽图片时用 `Shift+滚轮` 左右移动。圆角、阴影和描边支持实时预览。[滚轮默认动作](docs/GUIDE.zh-CN.md#滚轮默认动作) · [图片外观](docs/GUIDE.zh-CN.md#图片外观)
- **简洁无遮挡界面**：支持跟随系统 / 深色 / 浅色主题、4 种界面语言（`简体中文`、`繁體中文`、`English`、`日本語`）、自定义界面缩放（`75%–200%`）、静止自动隐藏工具栏，以及带左右边缘悬停切图及不改变画面尺寸的悬浮照片信息面板的**纯画布（`Tab`）**。
- **37 种查看与 11 种导出格式**：覆盖常用图片、动图（`0.25x–2.0x` 倍速与拆帧导出）、SVG、AVIF/HEIC/JXL、OpenEXR、PSD/PSB、BigTIFF，以及可选的高速多核相机 RAW 解码（[支持格式与 HDR](docs/GUIDE.zh-CN.md#支持格式与-hdr)）。
- **原生 HDR 与多屏色彩管理**：Windows HDR 下直出高精度 FP16 画面（支持 OpenEXR、PQ/HLG、UltraHDR JPEG、Apple HDR HEIC、Gain-Map AVIF），并在 Windows / macOS / Linux 读取当前显示器 ICC 实时校色。
- **同窗快编、裁剪与 12 工具标注**：在同一窗口完成 16 项 GPU 调色、自定义预设与 `.cube` 3D LUT、曲线、8 色域 HSL、瑕疵点修、水平校直与透视矫正、智能去白边、EXIF 相框与水印、12 种标注工具（含聚光灯），支持本地草稿恢复与防误覆盖保存。
- **双图对比与轻量图库**：`C` 进入左右、上下、卷帘或像素差异热力图对比并同步缩放；`G` 打开图库，支持筛选语法、6 种排序与多选批量重命名、批量转码、批量删除。
- **阅读、测量与压缩包直览**：支持拆分取色器与像素标尺（`Shift+I`）、双页漫画阅读（`3`）、系统原生 OCR 与二维码识别，并可直接浏览 ZIP/CBZ/TAR 及 2 层嵌套压缩包，支持续读与页面收藏（自动识别中/日/韩文件名编码，[压缩包浏览](docs/GUIDE.zh-CN.md#压缩包浏览)）。
- **桌面集成与轻巧单文件**：自动监听目录变化、支持原生拖出、多屏壁纸构图、可选 Windows 资源管理器缩略图扩展、可选**低资源模式**（最小化与空闲时自动回收内存/显存）、GitHub Releases 直连更新（强制校验 SHA-256）及 **72 项快捷键**（[快捷键与手势](docs/GUIDE.zh-CN.md#快捷键与手势)）。Windows x64 主程序 `21.31 MiB`，无 C/C++ 运行时依赖，各平台均控制在 **30 MiB** 以内。

## 下载与安装

前往 **[GitHub Releases](https://github.com/KHWLGH/aicsiy/releases/latest)** 下载最新版本（推荐 **Windows 10/11 安装包**，同时提供便携版 ZIP 及 macOS / Linux 构建；源码编译见[开发指南](docs/DEVELOPMENT.zh-CN.md#环境要求与编译命令)）。

| 安装方式 | 发布包文件名 | 说明 |
| :--- | :--- | :--- |
| **Windows x64 安装包** *（推荐）* | `aicsiy-v*-windows-amd64-setup.exe` | 大多数 Windows 电脑首选。向导跟随系统深浅色，升级时自动优雅关闭旧版进程，支持当前用户或所有用户安装、注册「打开方式」/「默认应用」与应用内更新，并可选启用 `aicsiy-thumb.dll` 资源管理器缩略图扩展。 |
| **Windows ARM64 安装包** *（ARM 推荐）* | `aicsiy-v*-windows-arm64-setup.exe` | 面向 Windows 11 on ARM（`10.0.22000+`）的原生 ARM64 安装包，随附原生 ARM64 `aicsiy.exe`、`aicsiy-raw.dll` 与 `aicsiy-thumb.dll`，可从模拟 x64 版直接原地迁移。 |
| **Windows x64 便携版 ZIP** | `aicsiy-v*-windows-amd64-portable.zip` | 免安装备选。解压即用，内置 `portable.txt` 与 `aicsiy-raw.dll`，设置、预设、日志与更新缓存均保存在程序目录，不写入 `%APPDATA%` / `%LOCALAPPDATA%`。 |
| **Windows ARM64 便携版 ZIP** | `aicsiy-v*-windows-arm64-portable.zip` | 面向 Windows on ARM 的免安装备选，包含 `portable.txt`、可选 ARM64 扩展库与许可声明。 |
| **macOS 安装包 / 归档** | `aicsiy-v*-darwin-{arm64,amd64}.dmg` / `aicsiy-darwin-{arm64,amd64}.tar.gz` | 面向 macOS 13+ 的 `.app` 应用包（临时签名、未公证，首次运行请在「隐私与安全性」放行或执行 `xattr -dr com.apple.quarantine`），支持 `⌘ Command` 快捷键、Apple Vision OCR、多屏 ICC/壁纸与 CUPS 打印。 |
| **Linux 安装包 / 归档** | `Aicsiy-v*-{x86_64,aarch64}.AppImage` / `aicsiy-linux-{amd64,arm64}.tar.gz` | 纯 Go 桌面构建，含 `.desktop` 桌面集成、多屏 ICC、可选 `tesseract` OCR、CUPS 打印与 `xrandr` 壁纸支持。 |
| **SHA-256 校验文件** | `SHA256SUMS.txt` | 各发布包的完整性校验摘要（未签名 Windows 构建如遇 SmartScreen 提示，请先核对 SHA-256）。 |

## 文档导航

| 文档 | 内容覆盖 |
| :--- | :--- |
| **[使用手册与完整参考](docs/GUIDE.zh-CN.md)** | 安装与便携模式、全部工作功能、压缩包浏览、37 种查看与 11 种导出格式、HDR 与色彩管理、72 项快捷键与手势 |
| **[技术架构与开发指南](docs/DEVELOPMENT.zh-CN.md)** | 技术栈、解码与渲染管线、6 套预编译着色器、RAW 接口、安全加固、构建测试与打包发布 |
| **[性能与画质复测](docs/PERFORMANCE.zh-CN.md)** | 实机内存、RAW 解码、缩略图、调色导出、色差准确度与各平台体积基准 |
| **[更新日志](CHANGELOG.md)** | 中英双语版本索引 — 最新 **[1.5.3](changelog/1.5.3/zh-CN.md)** · [English](changelog/1.5.3/en-US.md) · [未发布草稿](changelog/unreleased/zh-CN.md) |
| **[测试样张库](testdata/samples/README.zh-CN.md)** | 28 种高分辨率 CC0 / 公共领域 / BSD-3-Clause 格式样张与来源说明 |

## 从源码构建

基于 **Go 1.27+**（`CGO_ENABLED=0`）与 [`egoist/mygo`](https://github.com/egoist/mygo) 构建，无需 GCC / MinGW / MSVC。跨平台编译、着色器生成、截图脚本与打包步骤见**[技术架构与开发指南](docs/DEVELOPMENT.zh-CN.md)**。

```powershell
# Windows 纯 Go 发行构建（21.31 MiB）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 构建可选的 Windows x64 Rust 扩展（aicsiy-raw.dll 和 aicsiy-thumb.dll）
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1

# 静态检查与全量测试
$env:CGO_ENABLED = "0"
go vet -modfile build/go.hdr.mod ./...
go test -modfile build/go.hdr.mod -count=1 ./...
```

## 社区交流

- **LINUX DO 社区**：感谢 [**LINUX DO**](https://linux.do/)（新的理想型社区），欢迎交流使用体验与建议。
- **GitHub 社区**：欢迎前往 [GitHub Discussions](https://github.com/KHWLGH/aicsiy/discussions) 讨论想法，或在 [Issues](https://github.com/KHWLGH/aicsiy/issues) 反馈问题。
- **Awesome MyGo**：已收录于 [**Awesome MyGo**](https://awesomemygo.dev/apps/aicsiy)。

## 开源协议与致谢

- **开源协议**：基于 [MIT License](LICENSE) 发布。
- **第三方声明**：各平台发布包均附带 `THIRD-PARTY-NOTICES.txt`，涵盖所用 Go 组件及可选扩展库（`aicsiy-raw.dll` / `aicsiy-thumb.dll` / `libaicsiy_raw.{dylib,so}`）的许可声明。Windows 安装向导由 [Inno Setup](https://jrsoftware.org/isinfo.php) 生成。
- **底层引擎**：基于 [`egoist/mygo`](https://github.com/egoist/mygo) 构建。
- **命名灵感**：源自 r-906 的歌曲 *《あなたしか見えないの》(All I Can See Is You)*。
- **样张溯源**：高分辨率测试素材版权与来源详见 [testdata/samples/README.zh-CN.md](testdata/samples/README.zh-CN.md)。
