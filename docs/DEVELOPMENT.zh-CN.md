[← aicsiy](../README.zh-CN.md) · [使用手册](GUIDE.zh-CN.md) · **开发指南** · [性能复测](PERFORMANCE.zh-CN.md) · [更新日志](../CHANGELOG.md) | [English](DEVELOPMENT.md)

# 技术架构与开发指南

[技术栈](#技术栈) · [管线总览](#解码与渲染管线总览) · [目录结构](#仓库目录结构) · [6 套预编译着色器](#六套预编译着色器与体积瘦身) · [性能与安全加固](#性能设计安全加固与零-cgo-多平台集成) · [构建与测试](#构建测试与自动化流水线) · [版本与日志](#版本与更新日志流程)

**aicsiy** 采用 **纯 Go（`CGO_ENABLED=0`）** 构建。Windows x64 主程序约 **`20.77 MiB`**，可独立运行；可选纯 Rust 扩展库（`aicsiy-raw.dll` **`6.17 MiB`**、`aicsiy-thumb.dll` **`4.65 MiB`**）通过 `syscall` / `purego` / COM 动态加载。

## 技术栈

| 架构分层 | 核心技术 / 依赖 | 在 `aicsiy` 中的职责 |
| :--- | :--- | :--- |
| **核心语言** | `Go 1.27+`（`CGO_ENABLED=0`） | 单文件构建，GC 配置为 `GOGC=75` 和 `GOMEMLIMIT=384 MiB`。 |
| **原生 GPU UI** | [`egoist/mygo`](https://github.com/egoist/mygo)、`go-text/typesetting` | 即时模式原生 GPU 引擎、多实例窗口、HiDPI 中英文排版与系统文件对话框。 |
| **着色器与图形** | **6 套预编译 `Kage` 着色器**、`D3D11` / `Metal` / `OpenGL` | `present`、`hdr_present`、`grade`、`fluentAcrylic`、`alphaGrid` 与 `compareDiff`。 |
| **系统级桥接** | `ebitengine/purego`、Win32 `DWM` / `WIC` / `WCS` / `WinRT` COM | DWM 深浅色圆角窗框、单遍定向 WIC SIMD 流式解码、`SHChangeNotifyRegister` 零锁监听、`LCMapStringEx` 排序键、WinRT 原生 OCR、CoreGraphics / X11·colord 多平台 ICC、跨平台 RAW 加载与 `System32` DLL 安全加固。 |
| **编解码管线** | `gav1d`、`h265`、`jxl`、`picsetgo`、`x/image`、自研纯 Go、可选 `aicsiy-raw.dll` / `aicsiy-thumb.dll` | 37 种查看 + 11 种导出（含纯 Go 有损 VP8 / 无损 VP8L WebP、16 位 HDR PNG & 10 位 HDR HEIC/AVIF/JXL、OpenEXR PIZ/B44/DWA、BigTIFF、PSD 图层回退、真无损 JPEG 8×8 DCT、ABI v4 多核真 RAW 与流式 Seek 资源管理器 `IThumbnailProvider`）。 |
| **色彩与元数据** | `internal/radiance`、`internal/imgmeta` | Windows WCS / macOS / Linux 实时多屏 ICC、ICC v4 `mAB`/`mBA`/`mpet`、ISO 18619 黑点补偿、33³ 四面体 3D LUT、GPU 显示器 ICC 3D LUT、UltraHDR JPEG / Apple HDR HEIC / Gain-Map AVIF、Oklab 色卡与零依赖 EXIF 无损读写。 |

## 解码与渲染管线总览

```mermaid
flowchart LR
    Input["37 种图像格式 / RAW (ABI v4) / HDR"] --> Decode["WIC 定向分条 / 纯 Go 编解码 / 按需 FitProxy + 异步瓦片"]
    Decode --> Cache["RingCache 192 MiB (PrimaryFitOnDemand) + 惰性 LRU 缩略图库"]
    Cache --> Color["radiance ICC v4 / WCS·CoreGraphics·X11 / UltraHDR·Apple·AVIF Gain-Map"]
    Color --> Shaders["6 套预编译 Kage 着色器 (present / hdr_present / grade / Fluent Acrylic / Alpha / compareDiff)"]
    Shaders --> GPU["Direct3D 11 FP16 HDR / Metal / OpenGL 交换链"]
```

## 仓库目录结构

```text
aicsiy/
├── changelog/                 # 分版本与未发布双语更新日志正文 (<version>/{zh-CN,en-US}.md)
├── cmd/aicsiy/                # 程序入口、DLL 搜索路径加固、敏感临时文件清理、窗口生命周期、CLI 秒开、命名管道 IPC、JumpList 与 PE 资源 (.syso)
├── docs/
│   ├── GUIDE.md               # 英文使用手册、支持格式、HDR 与 72 项快捷键
│   ├── GUIDE.zh-CN.md         # 简体中文使用手册
│   ├── DEVELOPMENT.md         # 英文技术架构、6 套着色器、安全加固、性能与构建指南
│   ├── DEVELOPMENT.zh-CN.md   # 简体中文技术架构与开发指南
│   ├── PERFORMANCE.md         # 英文桌面版性能与画质复测报告
│   ├── PERFORMANCE.zh-CN.md   # 简体中文桌面版性能与画质复测报告
│   └── screenshots/           # 21 张无头 Direct3D 11 GPU 1440×900 WebP 实机截图
├── internal/
│   ├── app/                   # 状态机、异步加载目录列表 (LCMapStringEx)、组合筛选语法、双图对比、目录监听 (watcher.go)、配置与 72 项快捷键
│   ├── archive/               # 只读压缩包引擎 (内置 ZIP/TAR + 2 层嵌套展开 nested.go + CJK 多编码识别 encoding.go + 外部 7z/NanaZip + AES-256-GCM 固实缓存)
│   ├── cache/                 # 192 MiB RingCache (PrimaryFitOnDemand、对比槽位锁定 + 单活跃 L0)、原子时间戳惰性 LRU ThumbStore (ICC 同步)、Oklab 与 RGB/Parade 直方图引擎
│   ├── decoder/               # 37 扩展名路由、WIC 线程池、RAW ABI v4 (Windows syscall + Unix purego)、UltraHDR/Apple GainMap (gainmap.go)、OpenEXR PIZ/B44/DWA、PSD 图层回退、BigTIFF、异步栅格/SVG 瓦片与 HDR 线性 Mipmap
│   ├── editor/                # present/hdr_present/grade Kage 着色器 (8 色域 HSL、.cube LUT、点修、GPU 显示器 ICC 3D LUT)、12 工具标注 (含聚光灯)、自定义预设、EXIF 相框/水印、纯 Go VP8/VP8L WebP、真无损 JPEG DCT 与原地 EXIF 编辑
│   ├── i18n/                  # 简体中文 / English 双语运行时词典
│   ├── imgmeta/               # 零依赖 EXIF、GPS/海拔、IPTC/XMP 与 RAW 内嵌预览解析器
│   ├── platform/              # DLL 加固、SHChangeNotifyRegister (Windows) / kqueue (macOS) / inotify+epoll (Linux) 目录监听、LCMapStringEx 排序键、WCS/CoreGraphics/X11·colord ICC、WinRT/Vision/tesseract OCR、CUPS/多桌面壁纸、Unix 套接字单实例、纯 Go 二维码、最近打开、敏感临时文件覆零清理与官方直连更新器
│   ├── radiance/              # CICP / PQ / HLG / OpenEXR / Gain-Map、ICC v4 mAB/mBA/mpet (icc_mpe.go) 与 33³ 四面体 3D LUT
│   ├── ui/                    # Fluent 2 亚克力界面、单行图库（筛选/排序下拉）、compareDiff 着色器、双图对比、双页阅读、拆分取色器/标尺、底部单槽轻提示、批处理/EXIF 编辑/OCR·QR 弹窗、12 工具标注与六分类设置界面
│   └── wincom/                # 零 CGO COM 虚表封装与 System32 绝对路径 DLL 加载器 (wincom.DLL)
├── packaging/                 # Inno Setup 安装脚本 (.iss)、macOS Info.plist.tmpl 与多文件 Winget 清单
├── patches/                   # mygo-hdr.patch (Windows D3D11 FP16 scRGB 与 20s 回退、macOS Metal & Linux OpenGL 16-bit/FP16 与硬件线性采样、SVG.ImageRegion、DropOnUploadEvictable、IDXGIDevice3::Trim()、内嵌 DXBC、WM_QUERYENDSESSION 优雅退出与原生高刷节拍)
├── resources/                 # icon.png、icon.ico 与内嵌图标资源
├── scripts/                   # patch_mygo.go、gen_shaders.go、gen_screenshots.go、genicon.go、gen_compat_fixtures.go、build.ps1、build-native.ps1、package.ps1、package-macos.sh、write-notices.ps1、release-notes.ps1、test-installer.ps1
├── testdata/
│   ├── compat/                # 轻量化 37/37 全扩展名、动图、HDR、压缩包与畸形负向兼容测试集
│   └── samples/               # 28 种格式 CC0 / 公共领域 / BSD-3-Clause 高分辨率兼容性样张库
└── tools/
    ├── winraw/                # 可选纯 Rust 多核 RAW 解码库 (aicsiy-raw.dll / libaicsiy_raw.{dylib,so}，ABI v4，RCD + X-Trans Markesteijn + DNG GainMap/HueSatMap/ToneCurve)
    └── winthumb/              # 可选隔离进程资源管理器 IThumbnailProvider COM DLL (aicsiy-thumb.dll，流式 Read+Seek、DDS BC1–BC7/BC6H、RAW 预览与 Win10/LTSC WebP/HEIC/AVIF/JXL 条件注册)
```

## 六套预编译着色器与体积瘦身

开启 `-tags aicsiy_precompiled_shaders` 时，[`scripts/gen_shaders.go`](../scripts/gen_shaders.go) 为全部 **6 套**核心着色器内嵌 **DEFLATE 压缩的预编译 D3D11 DXBC 字节码（总计 `55.5 KiB` / `56,806 B`）、HLSL 与统一常量偏移表**（`patches/mygo-hdr.patch` 同步内嵌 HDR 合成着色器 DXBC）：

| 着色器 | 所属包 | 核心职责 |
| :--- | :--- | :--- |
| **`present`** | `internal/editor` | 极致轻量 SDR 看图着色器（9-tap 感知空间 Catmull-Rom 放大 / 16-tap 线性光 Lanczos 下采样 + 感知 sRGB 软膝抗振铃 + 可选 GPU 显示器 ICC 3D LUT），零首帧阻塞 |
| **`hdr_present`** | `internal/editor` | 面向线性 OpenEXR、CICP PQ/HLG、UltraHDR JPEG / Apple HDR HEIC / Gain-Map AVIF 的轻量 FP16 scRGB 直显通道（支持实时 `DisplayHeadroom` 与可选显示 ICC LUT） |
| **`grade`** | `internal/editor` | 120Hz 调色着色器：16 项滑块（含降噪与胶片颗粒）、256×1 曲线 LUT、8 色域 HSL、`.cube` 3D LUT、无损瑕疵点修、透视矩阵、卷帘对比、独立暗部/高光溢出警示与显示器 ICC 3D LUT |
| **`fluentAcrylic`** | `internal/ui` | 真 Windows 11 Fluent 2 亚克力着色器（硬件高斯模糊、饱和度补偿、Exclusion 柔光提亮、W3C 亮度混合、1:1 物理微颗粒与顶光高光边） |
| **`alphaGrid`** | `internal/ui` | 分辨率无关的深/浅色透明背景棋盘格着色器 |
| **`compareDiff`** | `internal/ui` | 零额外显存 GPU 像素差异热力图着色器（直接采样双图槽位纹理，独立映射各自旋转/翻转/裁剪变换，实时渲染 `\|A - B\| × Gain` 热力图或原始 RGB 差值） |

Windows 发行构建直接从内嵌 DEFLATE 压缩 DXBC 加载全部 6 套 D3D11 着色器，运行时 **`0` 次加载 `d3dcompiler_47.dll`**，并在构造阶段缓存 DXBC 校验结果实现每帧零分配校验。当前产物体积：Windows x64 `aicsiy.exe` 为 **`20.77 MiB`**，`aicsiy-raw.dll` 为 **`6.17 MiB`**，`aicsiy-thumb.dll` 为 **`4.65 MiB`**。发布脚本在替换目标文件前检查体积上限（`31,457,280` 字节 / `30 MiB`）。[历史基准与像素对比](PERFORMANCE.zh-CN.md)

## 性能设计、安全加固与零 CGO 多平台集成

| 子系统 | 设计与实现 | 关键机制 / 收益 |
| :--- | :--- | :--- |
| **Go GC 与按需 Fit 代理** | `GOGC=75`、`GOMEMLIMIT=384 MiB` + `RingCache`（`192 MiB`，`PrimaryFitOnDemand`） | 大尺寸静态 SDR（`>4.5MP`，覆及 PSD/TIFF/BigTIFF/HEIC/AVIF/JXL/WIC）在 Fit 看图时优先解码屏幕尺寸 `FitProxy`，仅在放大、快编或像素取色时按需升级全分辨率 `L0`；配合后台单工人异步栅格切块、零重复解析 SVG 区域瓦片（`SVG.ImageRegion`）、HDR 线性光 Mipmap 与可驱逐显存（`DropOnUploadEvictable`） |
| **RAW ABI v4 与跨平台 `purego`** | `tools/winraw`（`aicsiy-raw.dll` / `libaicsiy_raw.{dylib,so}`） | ABI v4 支持句柄复用（半尺寸与全分辨率共享解包）、原子取消令牌（`-100`）、L2 分块 AVX2 **RCD** 与富士 **X-Trans Markesteijn**（1/3-pass）去马赛克、DNG `OpcodeList2` 暗角矫正、`ProfileHueSatMapData1/2`、`ProfileToneCurve`、Display P3 / Adobe RGB 直出与可选 5×5 YCbCr 色度降噪；macOS / Linux 通过 `purego` 零 CGO 加载 |
| **`winthumb` 流式与条件注册** | `tools/winthumb`（`aicsiy-thumb.dll`，`4.65 MiB`） | `ComStreamReader`（`AgileReference<IStream>` + STA 回退）直接按需 `Read + Seek`，消除 64 MiB 整文件内存缓冲；内置纯 Rust DDS **BC1–BC7 / BC6H** 解码、9 种相机 **RAW** 内嵌预览，以及 Win10 / LTSC 缺失系统解码器时对 `.webp` / `.heic` / `.avif` / `.jxl` 的条件注册（含真实 COM/WIC 空壳探测、死 CLSID 覆盖、`IInitializeWithFile` 与 `AppContainer (RX)` ACL 配置） |
| **多平台实时 ICC 与 GPU LUT** | `winicc_{windows,darwin,linux}.go` + `internal/radiance` | Windows **WCS** 按用户/系统级查询 + `WM_DISPLAYCHANGE` 实时监听、macOS `purego` CoreGraphics、Linux `purego` X11 `_ICC_PROFILE` + `colord` 回退；`radiance` 补全 ICC v4 `mAB`/`mBA`/`mpet` 浮点管线；按需启用的 GPU 显示器 ICC 3D LUT（`SetDisplayICCLUT`）并与 `ThumbStore` ICC 代际联动 |
| **零锁目录监听与排序** | `SHChangeNotifyRegister` + `LCMapStringEx` + 惰性 LRU `ThumbStore` | 本地固定盘/内存盘走零句柄占用 Shell 推送通知（跳过 UNC/SMB 网盘）；`LCMapStringEx` 预计算排序键把 `O(N log N)` 次 Win32 调用变为纯 Go `bytes.Compare`；`ThumbStore` 原子时间戳惰性 LRU；云占位缩略图使用独立 `IShellItemImageFactory` STA 池加目录超时熔断器（3 次超时冷却 30s） |
| **macOS / Linux 本地补丁** | `patches/mygo-hdr.patch` | 除 Windows D3D11 FP16 HDR（离 HDR 20s 回退 8 位 SDR + TDR/休眠/RDP 自动恢复）、`IDXGIDevice3::Trim()`、内嵌 DXBC 与 `WM_QUERYENDSESSION` 外，新增 macOS Metal 与 Linux OpenGL 的 16-bit UNORM/FP16 纹理、GLSL/MSL 硬件线性采样、可驱逐纹理回收、`SVG.ImageRegion` 及 Linux `areaRenderer.Idle()` / `Trim()` |
| **安全加固与官方直连更新** | `wincom.DLL` + `SetDefaultDllDirectories` + `sensitive_temp.go` + `update*.go` | 所有系统 DLL 通过 `wincom.DLL()` 锁定 `System32` 绝对路径，启动即调用 `SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32)` 防范 CWE-427；更新器仅走官方 GitHub Releases HTTPS 直连并强制校验 SHA-256（失败即中止）；导出替换经同目录临时文件完成并清理已编辑图的旧 EXIF `IFD1` 缩略图；加密包临时文件与冷启动残留退出前覆零擦除 |

## 构建、测试与自动化流水线

### 环境要求与编译命令

需 **Go 1.27+**（`CGO_ENABLED=0`），Windows 10/11 x64 下提供完整原生支持。*（提示：`testdata/samples/` 包含约 140 MiB 高分辨率 RAW/HDR 实拍测试样张，快速拉取源码建议使用 `git clone --depth=1`。）*

```powershell
# Windows 纯 Go 完整发行编译（约 20.77 MiB，启用原生 FP16 HDR 与 6 套预编译着色器）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 可选：构建纯 Rust 扩展 DLL（aicsiy-raw.dll 6.17 MiB 与 aicsiy-thumb.dll 4.65 MiB，仅依赖 OS/UCRT）
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1 -TargetOS windows -TargetArch amd64

# Windows ARM64 主程序与可选 ARM64 扩展 DLL（自包含 gnullvm 或 MSVC）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1 -TargetArch arm64
powershell -ExecutionPolicy Bypass -File scripts/build-native.ps1 -TargetOS windows -TargetArch arm64 -RustTarget aarch64-pc-windows-gnullvm -SkipTests

# 可选：构建 Unix 纯 Rust RAW 动态库（libaicsiy_raw.dylib / libaicsiy_raw.so）
pwsh -File scripts/build-native.ps1 -TargetOS darwin -TargetArch arm64 -SkipTests
pwsh -File scripts/build-native.ps1 -TargetOS linux -TargetArch amd64 -SkipTests

# 开发模式快速运行
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./cmd/aicsiy "testdata\samples\01_polar_lights_5k.jpg"
```

在 PowerShell 7 中用同一个脚本交叉编译。Linux 使用桌面的 GTK 3 和 OpenGL，macOS 使用 Metal，Windows 使用 D3D11、WIC 和系统 RAW 编解码器。三个平台在同目录放置对应纯 Rust RAW 动态库（`aicsiy-raw.dll` / `libaicsiy_raw.dylib` / `libaicsiy_raw.so`）时均可启用 ABI v4 真 RAW 显影；缺失时 macOS 和 Linux 自动回退至相机嵌入的 RAW 预览。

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
# 更新 6 套预编译着色器表或 Windows PE .syso 图标资源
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
./scripts/package.ps1 -RequireInstaller -RequireArm64
./scripts/test-installer.ps1
# 无需 ISCC.exe 的静态校验（检查 .iss 指令、Winget 一致性、.syso COFF 与 PE 头）
./scripts/test-installer.ps1 -StaticOnly
```

在 Windows x64 的 PowerShell 中将 `ISCC_PATH` 指向实际的 Inno Setup 7 编译器，或给两个脚本传入 `-IsccPath`。打包脚本会在 `build/` 生成 amd64 与 arm64 安装包、便携 ZIP、第三方许可与 `build/SHA256SUMS.txt`（**安装包排在最前**），校验 PE 架构头（`0x8664` / `0xAA64`）、`ProductVersion` 与 30 MiB 体积上限，并将版本和哈希同步写入 `build/winget/`（拦截任何未替换占位符）。Inno Setup 7.1.1 使用 `SetupArchitecture=x64`（在 Windows 11 ARM64 上自动加载原生 ARM64EC `islzma-Arm64EC.dll`），其中 ARM64 安装包配置 `ArchitecturesAllowed=arm64` / `ArchitecturesInstallIn64BitMode=arm64`（`MinVersion=10.0.22000`），x64 安装包配置 `x64compatible`（`MinVersion=10.0.17763`）。本地仅打便携包或仅打 x64 包时可省略 `-RequireInstaller` / `-RequireArm64`。

在尚未安装或注册 aicsiy 的 Windows 用户账户下运行 `./scripts/test-installer.ps1`。脚本用当前程序和 `0.0.0` 版本号模拟旧安装，静默升级后检查主程序、扩展 DLL、许可文件、37 种文件关联和卸载清理。

在 GitHub 的 **Actions → Release → Run workflow** 手动运行时，工作流会下载并校验 Inno Setup 7.1.1 x64，交叉编译 Windows amd64 与 ARM64 扩展 DLL（`aarch64-pc-windows-gnullvm`），完成测试并打包双架构安装包与便携 ZIP，上传 `aicsiy-windows` 构建产物。推送与程序版本一致的 `v*` 标签还会构建 macOS（`arm64`/`amd64`，通过 [`scripts/package-macos.sh`](../scripts/package-macos.sh) 与 [`packaging/macos/Info.plist.tmpl`](../packaging/macos/Info.plist.tmpl) 生成带全部 37 种图像 + 11 种压缩包 `CFBundleDocumentTypes`、`UTImportedTypeDeclarations`、`/Applications` 软链与 `libaicsiy_raw.dylib` 的 `.dmg` 和 `.tar.gz`）与 Linux（`ubuntu-latest` `amd64` 与 `ubuntu-24.04-arm` `arm64`，经 SHA-256 校验的 `appimagetool` 1.9.1 `.AppImage` 与 `.tar.gz`，内含 `libaicsiy_raw.so`），将全部桌面归档哈希追加至 `SHA256SUMS.txt`，通过 [`scripts/release-notes.ps1`](../scripts/release-notes.ps1) 生成双语发布正文并发布 GitHub Release（安装包排在最前）。

### 版本与更新日志流程

仓库遵循「单索引 + 分版本正文」的更新日志组织方式（根目录 [`CHANGELOG.md`](../CHANGELOG.md) 仅保留版本索引，正文位于 `changelog/<version>/{zh-CN,en-US}.md`）：

- **日常开发**：同步更新 [`changelog/unreleased/zh-CN.md`](../changelog/unreleased/zh-CN.md) 与 [`changelog/unreleased/en-US.md`](../changelog/unreleased/en-US.md)（按 `新增` / `Added`、`变更` / `Changed`、`修复` / `Fixed`、`性能与维护` / `Performance & Maintenance` 分类）；正文中的仓库内链接以文件所在目录为基准（例如 `../../docs/GUIDE.zh-CN.md`）。
- **准备正式版本**：
  1. 整理校对 `changelog/unreleased/{zh-CN,en-US}.md`，归档至 `changelog/<version>/{zh-CN,en-US}.md`（一级标题使用 `# <version> - YYYY-MM-DD`）。
  2. 在根目录 [`CHANGELOG.md`](../CHANGELOG.md) 的 `<!-- releases:start -->` 下方插入新版本入口，保留 `[Unreleased]` 并将两份草稿重置为 `# Unreleased`。
  3. 同步更新 [`internal/app/state.go`](../internal/app/state.go)、[`mygo.json`](../mygo.json)、[`packaging/winget/*.yaml`](../packaging/winget/aicsiy.aicsiy.yaml) 与双语 README 中的版本链接，执行 `go run ./scripts/genicon.go` 与 `./scripts/release-notes.ps1 -Version <version>` 预览校验后再打 `v<version>` 标签。

---

[← 使用手册](GUIDE.zh-CN.md) · [返回主页](../README.zh-CN.md) · [性能复测 →](PERFORMANCE.zh-CN.md)
