[← aicsiy](../README.zh-CN.md) · [使用手册](GUIDE.zh-CN.md) · **开发指南** · [English](DEVELOPMENT.md)

# 技术架构与开发指南

**aicsiy** 全程采用 **纯 Go（`CGO_ENABLED=0`）** 构建——无需 GCC、MinGW、MSVC、CMake 或 WebView2 运行时——在 Windows x64 下产物为单一 **`15.10 MiB`（`15,836,160 字节`）** 原生 GPU 可执行文件。

## 技术栈

| 架构分层 | 核心技术 / 依赖 | 在 `aicsiy` 中的职责 |
| :--- | :--- | :--- |
| **核心语言** | `Go 1.27+`（`CGO_ENABLED=0`） | 单文件 **15.1 MiB** 静态编译、高并发无锁调度与低停顿 GC（`GOGC=200`, `GOMEMLIMIT=1.5GiB`）。 |
| **原生 GPU UI** | [`egoist/mygo`](https://github.com/egoist/mygo)、`go-text/typesetting` | 即时模式原生 GPU 引擎、多实例窗口、HiDPI 中英文排版与系统文件对话框。 |
| **着色器与图形** | 6 套预编译 `Kage` 着色器、`D3D11` / `Metal` / `OpenGL` | `present`、`hdr_present`、`grade`、`stagePillGlass`、`dialFig2` 与 `alphaGrid`。 |
| **系统级桥接** | `ebitengine/purego`、Win32 `DWM` / `WIC` COM | 系统云母、常驻 WIC SIMD 解码、全尺寸 RAW、OLE 拖出、`StrCmpLogicalW`、打印与 JumpList。 |
| **编解码管线** | `gav1d`、`h265`、`jxl`、`picsetgo`、`x/image`、自研纯 Go | 37 种查看 + 11 种导出（含无损 VP8L WebP 与 16 位 BT.2020/PQ HDR PNG）。 |
| **色彩与元数据** | `internal/radiance`、`internal/imgmeta` | 多屏 ICC、CICP / PQ / HLG / OpenEXR / Gain-Map 转换、Oklab 色卡与零依赖 EXIF/RAW 解析。 |

## 解码与渲染管线总览

```mermaid
flowchart LR
    Input["37 种图像格式 / RAW / HDR"] --> Decode["WIC 256 行线程池 / 纯 Go 编解码"]
    Decode --> Cache["RingCache 960 MiB + 缩略图库 320"]
    Cache --> Color["radiance ICC / PQ / HLG / Gain-Map"]
    Color --> Shaders["6 套预编译 Kage 着色器 (present / hdr_present / grade / Glass / Dial / Alpha)"]
    Shaders --> GPU["Direct3D 11 交换链 (FP16 HDR 或 SDR)"]
```

## 仓库目录结构

```text
aicsiy/
├── cmd/aicsiy/                # 程序入口、窗口生命周期、CLI 秒开、命名管道 IPC 与 JumpList
├── docs/
│   ├── GUIDE.md               # 英文使用手册、支持格式、HDR 与 52 项快捷键
│   ├── GUIDE.zh-CN.md         # 简体中文使用手册
│   ├── DEVELOPMENT.md         # 英文技术架构、着色器、性能与构建指南
│   ├── DEVELOPMENT.zh-CN.md   # 简体中文技术架构与开发指南
│   └── screenshots/           # 15 张无头 Direct3D 11 GPU 1440×900 WebP 实机截图
├── internal/
│   ├── app/                   # 状态机、异步目录水合 (StrCmpLogicalW)、配置与 52 项快捷键
│   ├── cache/                 # 960 MiB RingCache、方向预取、320 槽位 ThumbStore、Oklab 与直方图引擎
│   ├── decoder/               # 37 扩展名路由、常驻 WIC COM 线程池、渐进式 RAW、SVG 瓦片与动图管线
│   ├── editor/                # present/hdr_present/grade Kage 着色器、11 工具标注、WYSIWYG 导出与 VP8L
│   ├── i18n/                  # 简体中文 / English 双语运行时词典
│   ├── imgmeta/               # 零依赖 EXIF、GPS、IPTC/XMP 与 RAW 内嵌预览解析器
│   ├── platform/              # Win32 文件框、OLE 拖出、系统打印、回收站、免管理员 HKCU 关联与更新检查
│   ├── radiance/              # CICP / PQ / HLG / OpenEXR / Gain-Map 色彩数学及多屏 Windows ICC
│   ├── ui/                    # Apple HIG 液态玻璃控件、暗房舞台、快编工作台、弧形拨盘、标注与设置中心
│   └── wincom/                # 基于 purego / syscall 的零 CGO COM 虚表封装
├── packaging/                 # Inno Setup 安装脚本 (.iss) 与多文件 Winget 清单
├── patches/                   # 精简补丁 (mygo-hdr.patch：FP16 scRGB、GPU16 纹理、DXBC 缓存与无头 GPU 标志)
├── resources/                 # icon.png、icon.ico 与 Windows PE 资源 (.syso)
├── scripts/                   # patch_mygo.go、gen_shaders.go、gen_screenshots.go、genicon.go、build.ps1、package.ps1
└── testdata/samples/          # 28 种格式 CC0 / 公共领域 / BSD-3-Clause 高分辨率兼容性样张库
```

## 六套预编译着色器与体积瘦身

开启 `-tags aicsiy_precompiled_shaders` 时，[`scripts/gen_shaders.go`](../scripts/gen_shaders.go) 为全部 6 套核心着色器内嵌 **DEFLATE 压缩 HLSL 与统一常量偏移表**：

| 着色器 | 所属包 | 核心职责 |
| :--- | :--- | :--- |
| **`present`** | `internal/editor` | 极致轻量 SDR 看图着色器（9-tap Catmull-Rom 缩图 / 16-tap Lanczos-3 放大），零首帧阻塞 |
| **`hdr_present`** | `internal/editor` | 面向线性 OpenEXR、CICP PQ/HLG 与 Gain-Map HDR 的轻量 FP16 scRGB 直显通道 |
| **`grade`** | `internal/editor` | 120Hz 调色着色器：14 项滑块、256×1 曲线 LUT、6 色域 HSL、透视矩阵、卷帘对比与溢出警示 |
| **`stagePillGlass`** | `internal/ui` | 分层 Apple HIG 液态玻璃胶囊着色器（`透明` / `磨砂`），折射 `backdropSample` 并绘出顶光高光边 |
| **`dialFig2`** | `internal/ui` | 弧形玻璃透镜折射、轻微色散与焦散着色器，驱动水平校直与透视拨盘 |
| **`alphaGrid`** | `internal/ui` | 分辨率无关的深/浅色透明背景棋盘格着色器 |

同时，[`patches/mygo-hdr.patch`](../patches/mygo-hdr.patch) 与 [`scripts/patch_mygo.go`](../scripts/patch_mygo.go) 将 `mygo` 内核 D3D11 DXBC 字节码实施 DEFLATE 压缩；结合选择性 `-gcflags="all=-l"`（对解码/调色/渲染热点包保持内联）及 `-ldflags="-s -w -H=windowsgui -buildid= -funcalign=1 -X github.com/egoist/mygo.production=1"`，[`scripts/build.ps1`](../scripts/build.ps1) 稳定产出 **`15.10 MiB`（`15,836,160 字节`）** 单一二进制文件。

## 性能设计与零 CGO Windows 集成

| 子系统 | 设计与预算 | 实测 / 目标指标 |
| :--- | :--- | :--- |
| **Go GC 调优** | `GOGC=200`、`GOMEMLIMIT=1536 MiB`（`1.5 GiB`） | 大幅降低高速翻阅高像素连拍图时的 GC 停顿 |
| **`RingCache` 与预烘焙** | `960 MiB`（`DefaultMaxCacheBytes`）、`[+1..+4, -1..-2]` 预取、`320` 槽位 `ThumbStore`、Fit Mipmap | 超预算按 LRU 严格淘汰并 `Asset.Close()` 释放显存 · 主线程 `DisplayBitmap` **0 ms** |
| **`OpenPathsFast`** | 单图立刻开解，同目录异步扫描与拼音排序 | 万图目录 **~0.05 ms** 抢占首帧解码 |
| **WIC COM 线程池** | 锁定线程常驻 COM 工人 + `sync.Pool` 256 行条带池 | 5K JPEG（`5278×3519`）仅需 **~48 ms**（`3.1×` 标准库）· 缩略图 **~1 ms** |
| **120Hz 实时直方图** | `GradeEvaluator` 将常量矩阵外提出像素循环 | **~0.5 ms** 同步刷新 128-bin 光色直方图 |
| **Win32 与 IPC** | DWM `系统云母`、哈希命名管道（支持 `>64 KiB`）、手动 WinHTTP | 全程零 CGO；支持 `portable.txt` 目录隔离 |

## 构建、测试与自动化流水线

### 环境要求与编译命令

需 **Go 1.27+**（`CGO_ENABLED=0`），Windows 10/11 x64 下提供一等完整特性支持：

```powershell
# Windows 纯 Go 完整发行编译（启用原生 FP16 HDR 与预编译着色器）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 开发模式快速运行
go run ./scripts/patch_mygo.go | Out-Null
$env:CGO_ENABLED = "0"
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./cmd/aicsiy "testdata\samples\01_polar_lights_5k.jpg"
```

标准零补丁直编与跨平台构建：

```bash
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy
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

[`scripts/gen_screenshots.go`](../scripts/gen_screenshots.go) 基于 Direct3D 11 离屏管线（`d3d11.NewFrames`）**100% 无头渲染**全套 15 张 `2560×1600` 双语截图——不创建可见窗口、不抢占焦点、不移动光标、不写入 `%APPDATA%`：

```powershell
$out = "$env:TEMP\aicsiy-shots-raw"
go run ./scripts/patch_mygo.go | Out-Null
go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./scripts/gen_screenshots.go -out $out

# 使用 Python 3 + Pillow 采样输出为 1440×900 WebP
python -c "
import os
from PIL import Image
src_root = r'$out'
for rel in ['pure-canvas'] + [f'{l}/{n}' for l in ('en','zh') for n in ('viewer','inspector','quickedit','crop','annotate','gallery','settings')]:
    sp = os.path.join(src_root, rel.replace('/', os.sep) + '.png')
    dp = os.path.join('docs', 'screenshots', rel.replace('/', os.sep) + '.webp')
    with Image.open(sp) as im:
        im.convert('RGB').resize((1440, 900), Image.Resampling.LANCZOS).save(dp, 'WEBP', quality=90, method=6)
"
```

### 发行打包（[package.ps1](../scripts/package.ps1) & [release.yml](../.github/workflows/release.yml)）

```powershell
powershell -ExecutionPolicy Bypass -File scripts/package.ps1
```

输出 `aicsiy-v*-windows-amd64-portable.zip`、可选 Inno Setup 安装包（[aicsiy.iss](../packaging/aicsiy.iss)）、`SHA256SUMS.txt` 与自动同步版本的 Winget 多文件清单（`build/winget/`）。

---

[← 使用手册](GUIDE.zh-CN.md) · [返回主页](../README.zh-CN.md)
