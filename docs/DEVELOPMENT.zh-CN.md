[← aicsiy](../README.zh-CN.md) · [使用手册](GUIDE.zh-CN.md) · **开发指南** · [性能复测](PERFORMANCE.zh-CN.md) · [更新日志](../CHANGELOG.md) | [English](DEVELOPMENT.md)

# 技术架构与开发指南

[技术栈](#技术栈) · [管线总览](#解码与渲染管线总览) · [目录结构](#仓库目录结构) · [预编译着色器](#五套预编译着色器与体积瘦身) · [性能设计](#性能设计与零-cgo-windows-集成) · [构建与测试](#构建测试与自动化流水线) · [版本与日志](#版本与更新日志流程)

**aicsiy** 采用 **纯 Go（`CGO_ENABLED=0`）** 构建。Windows x64 主程序约 **18.07 MiB**，可独立运行；可选纯 Rust 伴随动态库（`aicsiy-raw.dll` `5.73 MiB`、`aicsiy-thumb.dll` `3.69 MiB`）通过 `syscall` / COM 动态加载。

## 技术栈

| 架构分层 | 核心技术 / 依赖 | 在 `aicsiy` 中的职责 |
| :--- | :--- | :--- |
| **核心语言** | `Go 1.27+`（`CGO_ENABLED=0`） | 单文件构建，GC 配置为 `GOGC=75` 和 `GOMEMLIMIT=384 MiB`。 |
| **原生 GPU UI** | [`egoist/mygo`](https://github.com/egoist/mygo)、`go-text/typesetting` | 即时模式原生 GPU 引擎、多实例窗口、HiDPI 中英文排版与系统文件对话框。 |
| **着色器与图形** | 5 套预编译 `Kage` 着色器、`D3D11` / `Metal` / `OpenGL` | `present`、`hdr_present`、`grade`、`fluentAcrylic` 与 `alphaGrid`。 |
| **系统级桥接** | `ebitengine/purego`、Win32 `DWM` / `WIC` COM | DWM 深浅色圆角窗框、单遍定向 WIC SIMD 流式解码、全尺寸 RAW、OLE 拖出、`StrCmpLogicalW`、打印与 JumpList。 |
| **编解码管线** | `gav1d`、`h265`、`jxl`、`picsetgo`、`x/image`、自研纯 Go、可选 `aicsiy-raw.dll` / `aicsiy-thumb.dll` | 37 种查看 + 11 种导出（含无损 VP8L WebP、16 位 BT.2020/PQ HDR PNG、ABI v3 多核真 RAW 与资源管理器 `IThumbnailProvider`）。 |
| **色彩与元数据** | `internal/radiance`、`internal/imgmeta` | 多屏 ICC、ISO 18619 黑点补偿、33³ 四面体 3D LUT、PNG `gAMA`/`cHRM` 与 EXIF `R03` Adobe RGB 回退、CICP / PQ / HLG / OpenEXR / Gain-Map、Oklab 色卡与零依赖 EXIF/RAW 解析。 |

## 解码与渲染管线总览

```mermaid
flowchart LR
    Input["37 种图像格式 / RAW / HDR"] --> Decode["WIC 单遍定向分条流式解码 / 纯 Go 编解码"]
    Decode --> Cache["RingCache 192 MiB (FitProxy) + 缩略图库 112/320"]
    Cache --> Color["radiance ICC / PQ / HLG / Gain-Map"]
    Color --> Shaders["5 套预编译 Kage 着色器 (present / hdr_present / grade / Fluent Acrylic / Alpha)"]
    Shaders --> GPU["Direct3D 11 交换链 (FP16 HDR 或 SDR)"]
```

## 仓库目录结构

```text
aicsiy/
├── changelog/                 # 分版本与未发布双语更新日志正文 (<version>/{zh-CN,en-US}.md)
├── cmd/aicsiy/                # 程序入口、窗口生命周期、CLI 秒开、命名管道 IPC、JumpList 与 PE 资源 (.syso)
├── docs/
│   ├── GUIDE.md               # 英文使用手册、支持格式、HDR 与 53 项快捷键
│   ├── GUIDE.zh-CN.md         # 简体中文使用手册
│   ├── DEVELOPMENT.md         # 英文技术架构、着色器、性能与构建指南
│   ├── DEVELOPMENT.zh-CN.md   # 简体中文技术架构与开发指南
│   ├── PERFORMANCE.md         # 英文桌面版性能与画质复测报告
│   ├── PERFORMANCE.zh-CN.md   # 简体中文桌面版性能与画质复测报告
│   └── screenshots/           # 21 张无头 Direct3D 11 GPU 1440×900 WebP 实机截图
├── internal/
│   ├── app/                   # 状态机、异步目录水合 (StrCmpLogicalW)、双图对比状态、配置（含 UI 缩放）与 53 项快捷键
│   ├── archive/               # 只读压缩包引擎 (内置 ZIP/TAR + 外部 7z/NanaZip + AES-256-GCM 固实缓存)
│   ├── cache/                 # 192 MiB RingCache（FitProxy 邻居、对比槽位锁定 + 单活跃 L0）、动态 112/320/48 槽位 ThumbStore、Oklab 与直方图引擎
│   ├── decoder/               # 37 扩展名路由、单遍定向 WIC COM 线程池、渐进式 RAW、SVG 瓦片与动图管线
│   ├── editor/                # present/hdr_present/grade Kage 着色器、11 工具标注、WYSIWYG 导出、壁纸构图合成与 VP8L
│   ├── i18n/                  # 简体中文 / English 双语运行时词典
│   ├── imgmeta/               # 零依赖 EXIF、GPS、IPTC/XMP 与 RAW 内嵌预览解析器
│   ├── platform/              # 命名管道 IPC、系统打印、IDesktopWallpaper COM 多屏壁纸、打开方式、HKCU/HKLM 关联、多屏 ICC、崩溃日志与直连 HTTPS 更新器（文件框/OLE 拖出/回收站由 mygo 提供）
│   ├── radiance/              # CICP / PQ / HLG / OpenEXR / Gain-Map 色彩数学及多屏 Windows ICC
│   ├── ui/                    # 暗房工作室 Fluent 2 亚克力界面、舞台、快编工作台、圆柱刻度轮、标注、壁纸裁剪弹窗与全窗设置/图库
│   └── wincom/                # 基于 purego / syscall 的零 CGO COM 虚表封装
├── packaging/                 # Inno Setup 安装脚本 (.iss) 与多文件 Winget 清单
├── patches/                   # 精简补丁 (mygo-hdr.patch：FP16 scRGB 与 20s 回退、GPU16 纹理、Dispose/DropOnUpload/GPUGeneration、IDXGIDevice3::Trim() 与瞬态 RT 回收、内嵌 DXBC、WM_QUERYENDSESSION/WM_ENDSESSION 优雅退出、原生高刷节拍与无头 GPU 标志)
├── resources/                 # icon.png、icon.ico 与内嵌图标资源
├── scripts/                   # patch_mygo.go、gen_shaders.go、gen_screenshots.go、genicon.go、build.ps1、build-native.ps1、package.ps1、write-notices.ps1、release-notes.ps1、test-installer.ps1
├── testdata/
│   ├── compat/                # 轻量化 37/37 全扩展名、动图、HDR、压缩包与畸形负向兼容测试集
│   └── samples/               # 28 种格式 CC0 / 公共领域 / BSD-3-Clause 高分辨率兼容性样张库
└── tools/
    ├── winraw/                # 可选纯 Rust 多核真 RAW 伴随库（aicsiy-raw.dll，ABI v3，rawler + rayon）
    └── winthumb/              # 可选隔离进程资源管理器 IThumbnailProvider COM DLL（aicsiy-thumb.dll，支持 IInitializeWithStream + IInitializeWithFile，接入 --register-shell-thumb）
```

## 五套预编译着色器与体积瘦身

开启 `-tags aicsiy_precompiled_shaders` 时，[`scripts/gen_shaders.go`](../scripts/gen_shaders.go) 为全部 5 套核心着色器内嵌 **DEFLATE 压缩的预编译 D3D11 DXBC 字节码（总计 43.7 KiB）、HLSL 与统一常量偏移表**（`patches/mygo-hdr.patch` 同步内嵌 HDR 合成着色器 DXBC）：

| 着色器 | 所属包 | 核心职责 |
| :--- | :--- | :--- |
| **`present`** | `internal/editor` | 极致轻量 SDR 看图着色器（9-tap 感知空间 Catmull-Rom 放大 / 16-tap 线性光 Lanczos 下采样 + 感知 sRGB 软膝抗振铃），零首帧阻塞 |
| **`hdr_present`** | `internal/editor` | 面向线性 OpenEXR、CICP PQ/HLG 与 Gain-Map HDR 的轻量 FP16 scRGB 直显通道 |
| **`grade`** | `internal/editor` | 120Hz 调色着色器：14 项滑块、256×1 曲线 LUT、6 色域 HSL、透视矩阵、卷帘对比与溢出警示 |
| **`fluentAcrylic`** | `internal/ui` | 真 Windows 11 Fluent 2 亚克力着色器（硬件高斯模糊、饱和度补偿、Exclusion 柔光提亮、W3C 亮度混合、1:1 物理微颗粒与顶光高光边） |
| **`alphaGrid`** | `internal/ui` | 分辨率无关的深/浅色透明背景棋盘格着色器 |

Windows 发行构建直接从内嵌 DEFLATE 压缩 DXBC 加载全部 D3D11 着色器，运行时 **`0` 次加载 `d3dcompiler_47.dll`**（冷启动首次着色器就绪由 `1,664.5 ms` 降至 **`1.0 ms`**），并在构造阶段缓存 DXBC 校验结果实现每帧零分配校验。各平台均启用 Go 的标准内联优化；发布脚本在替换目标文件前检查其大小，上限为 31,457,280 字节。[完整基准与像素对比](PERFORMANCE.zh-CN.md)

## 性能设计与零 CGO Windows 集成

| 子系统 | 设计与预算 | 实测 / 目标指标 |
| :--- | :--- | :--- |
| **Go GC 调优** | `GOGC=75`、`GOMEMLIMIT=384 MiB` + 空闲 `FreeOSMemory()` | 8×24MP 峰值 Go 堆降 **-66%**、最小化内存降 **-68–73%**，且零解码降速 |
| **`RingCache` 与 GPU 显存** | `192 MiB`（`DefaultMaxCacheBytes`）、`FitProxy` `[+1..+2, -1]` 邻居预读 + 单活跃全分辨率 `L0`（`DemoteToFitProxy`）、动态 `112/320/48` `ThumbStore`、内嵌 DXBC（`0` 加载 `d3dcompiler_47.dll`）、后台预构建 `≤256px` Mipmap | 即时 D3D11 `Dispose()` + `DropOnUpload()` + `IDXGIDevice3::Trim()` 与瞬态渲染目标回收（关闭后 **0** 纹理泄漏，`GPUGeneration()` 驱动重置自动恢复）· **0 ms** Fit 翻图与主线程缩图 |
| **`OpenPathsFast`** | 单图立刻开解，同目录异步扫描与拼音排序 | 万图目录 **~0.05 ms** 抢占首帧解码 |
| **WIC COM 线程池** | 锁定线程常驻 COM 工人 + 单遍 `≤6 MiB` 定向流式分条（融合 EXIF `2..8` 与 32×32 L1 分块转置） | 24MP 竖拍 JPEG 仅需 **~96–98 ms**（分配 **-39%**）· 缩略图 **~1 ms** |
| **界面、直方图与压缩包 I/O** | 零鼠标移动整树重建、图库虚拟化（可视行+上下 1 行预载）、手势双线性降级 + 70ms 精渲染落定、异步合批 `FillPath` 直方图、256 KiB 头部直读 ZIP EXIF 与缓冲 `imgmeta` | 鼠标移动 CPU **-99.2%** · 图库首帧加载 **-70%** · 直方图绘制 **-97.8%** · 压缩包 EXIF **提速 34.5×** |
| **Win32、IPC 与更新** | DWM 深浅色窗框、哈希命名管道（支持 `>64 KiB`）、`IDesktopWallpaper` COM 多屏壁纸、手动 WinHTTP（官方 GitHub Releases HTTPS 直连、`releases.atom` 回退与 HTTP Range 断点续传）、`WM_QUERYENDSESSION`/`WM_ENDSESSION` + Inno Setup `CloseApplications=force` | 全程零 CGO；支持 `portable.txt` 隔离、强制 fail-closed SHA-256 校验更新、Restart Manager `~138 ms` 优雅退出与 `updates/` 残留安装包自动清理（含 SemVer 比较与锁重试） |

## 构建、测试与自动化流水线

### 环境要求与编译命令

需 **Go 1.27+**（`CGO_ENABLED=0`），Windows 10/11 x64 下提供一等完整特性支持。*（提示：`testdata/samples/` 包含约 140 MiB 高分辨率 RAW/HDR 实拍测试样张，快速拉取源码建议使用 `git clone --depth=1`。）*

```powershell
# Windows 纯 Go 完整发行编译（启用原生 FP16 HDR 与预编译着色器）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 可选：构建纯 Rust 伴随 DLL（aicsiy-raw.dll 与 aicsiy-thumb.dll，仅依赖 OS/UCRT）
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1

# 开发模式快速运行
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./cmd/aicsiy "testdata\samples\01_polar_lights_5k.jpg"
```

在 PowerShell 7 中用同一个脚本交叉编译。Linux 使用桌面的 GTK 3 和 OpenGL，macOS 使用 Metal。Windows 使用 D3D11、WIC 和系统 RAW 编解码器。macOS 和 Linux 使用相机嵌入的 RAW 预览。

```powershell
pwsh -File scripts/build.ps1 -TargetOS darwin -TargetArch arm64
pwsh -File scripts/build.ps1 -TargetOS linux -TargetArch amd64
```

### 静态检查与自动化测试（同步 [CI](../.github/workflows/ci.yml)）

```powershell
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go vet -modfile build/go.hdr.mod ./...
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags aicsiy_hdrtest ./internal/editor
```

### 着色器、图标与无头 GPU 截图生成

```powershell
# 更新预编译着色器表或 Windows PE .syso 图标资源
go run -modfile build/go.hdr.mod ./scripts/gen_shaders.go
go run ./scripts/genicon.go
```

[`scripts/gen_screenshots.go`](../scripts/gen_screenshots.go) 使用 Direct3D 11 离屏渲染 21 张 `2560×1600` 双语截图（含深浅色主题及双图对比）。压缩包场景会用四张样图创建临时 CBZ，并在截图结束后清理。

```powershell
$out = "$env:TEMP\aicsiy-shots-raw"
go run ./scripts/patch_mygo.go | Out-Null
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./scripts/gen_screenshots.go -out $out

# 使用 Python 3 + Pillow 采样输出为 1440×900 WebP
python -c "
import os
from PIL import Image
src_root = r'$out'
for rel in ['pure-canvas'] + [f'{l}/{n}' for l in ('en','zh') for n in ('viewer','viewer-light','compare','archive','inspector','quickedit','crop','annotate','gallery','settings')]:
    sp = os.path.join(src_root, rel.replace('/', os.sep) + '.png')
    dp = os.path.join('docs', 'screenshots', rel.replace('/', os.sep) + '.webp')
    with Image.open(sp) as im:
        im.convert('RGB').resize((1440, 900), Image.Resampling.LANCZOS).save(dp, 'WEBP', quality=90, method=6)
"
```

### 发行打包（[package.ps1](../scripts/package.ps1) & [release.yml](../.github/workflows/release.yml)）

```powershell
$env:ISCC_PATH = 'C:\Program Files\Inno Setup 7\ISCC.exe'
./scripts/package.ps1 -RequireInstaller
./scripts/test-installer.ps1
```

在 Windows x64 的 PowerShell 中将 `ISCC_PATH` 指向实际的 Inno Setup 7 编译器，或给两个脚本传入 `-IsccPath`。打包脚本会在 `build/` 生成便携 ZIP、安装包、第三方许可和 SHA-256 校验文件，并将版本和安装包哈希写入 `build/winget/`。省略 `-RequireInstaller` 后，缺少编译器时仍可生成便携包。

在尚未安装或注册 aicsiy 的 Windows 用户账户下运行安装测试。脚本用当前程序和 `0.0.0` 版本号模拟旧安装，静默升级后检查程序、许可文件、37 种文件关联和卸载清理。

在 GitHub 的 **Actions → Release → Run workflow** 手动运行时，工作流会下载并校验 Inno Setup 7.1.1 x64，完成 Windows x64 测试和打包，上传 `aicsiy-windows-amd64` 构建产物。推送与程序版本一致的 `v*` 标签还会构建其他平台，通过 [`scripts/release-notes.ps1`](../scripts/release-notes.ps1) 生成双语发布正文并创建 GitHub Release。

### 版本与更新日志流程

仓库遵循「单索引 + 分版本正文」的更新日志组织方式（根目录 [`CHANGELOG.md`](../CHANGELOG.md) 仅保留版本索引，正文位于 `changelog/<version>/{zh-CN,en-US}.md`）：

- **日常开发**：同步更新 [`changelog/unreleased/zh-CN.md`](../changelog/unreleased/zh-CN.md) 与 [`changelog/unreleased/en-US.md`](../changelog/unreleased/en-US.md)（按 `新增` / `Added`、`变更` / `Changed`、`修复` / `Fixed`、`性能与维护` / `Performance & Maintenance` 分类）；正文中的仓库内链接以文件所在目录为基准（例如 `../../docs/GUIDE.zh-CN.md`）。
- **准备正式版本**：
  1. 整理校对 `changelog/unreleased/{zh-CN,en-US}.md`，归档至 `changelog/<version>/{zh-CN,en-US}.md`（一级标题使用 `# <version> - YYYY-MM-DD`）。
  2. 在根目录 [`CHANGELOG.md`](../CHANGELOG.md) 的 `<!-- releases:start -->` 下方插入新版本入口，保留 `[Unreleased]` 并将两份草稿重置为 `# Unreleased`。
  3. 同步更新 [`internal/app/state.go`](../internal/app/state.go)、[`mygo.json`](../mygo.json)、[`packaging/winget/*.yaml`](../packaging/winget/aicsiy.aicsiy.yaml) 与双语 README 中的版本链接，执行 `go run ./scripts/genicon.go` 与 `./scripts/release-notes.ps1 -Version <version>` 预览校验后再打 `v<version>` 标签。

---

[← 使用手册](GUIDE.zh-CN.md) · [返回主页](../README.zh-CN.md) · [性能复测 →](PERFORMANCE.zh-CN.md)
