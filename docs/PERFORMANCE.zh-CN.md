[← aicsiy](../README.zh-CN.md) · [使用手册](GUIDE.zh-CN.md) · [开发指南](DEVELOPMENT.zh-CN.md) · **性能复测** · [更新日志](../CHANGELOG.md) | [English](PERFORMANCE.md)

# 桌面版性能与画质复测

[Unreleased vs v1.2.0 综合复测](#unreleased-vs-v120-综合性能内存与体积复测) · [v1.2.0 vs v1.1.6 RAW 与准确度复测](#v120-vs-v116-raw缩略图调色显色准确度与体积复测) · [v1.1.3 vs v1.1.2 零损内存复测](#v113-vs-v112-零损内存优化与基准复测) · [v1.1.2 vs v1.1.1 复测](#v112-vs-v111-内存与流畅度复测) · [打开、浏览与导出](#打开浏览与导出) · [七个工作区](#七个工作区) · [画质、体积与平台范围](#画质体积与平台范围) · [复测](#复测)

## Unreleased vs v1.2.0 综合性能、内存与体积复测

以下为同一台 Intel Core Ultra 9 285H（16 逻辑处理器、31.4 GiB 内存、Intel Arc 140T 笔记本 GPU、Windows 11 `10.0.26300`、Go `1.27.4`、`CGO_ENABLED=0`、交流电源插电状态 `PowerLineStatus=Online`）上，针对 **Unreleased（`fac58e3`）** 与 **`v1.2.0`**（官方同机便携发布包 `aicsiy-v1.2.0-windows-amd64-portable.zip`）的实机对比复测。本周期落地空窗延迟着色器预编译、`RingCache.PrimaryFitOnDemand` 按需按窗口尺寸解码以降低堆内存（默认 Fit 视图停留在视口级 `FitProxy`、缩放/编辑/取色时按需升级全图 `L0`）、`ThumbStore` 去 `e.rgba` 原子时间戳惰性 LRU 与 GPU 驱逐回收、零 STW `runtime/metrics` 堆提交量空闲归还（`3.5s`）、非 RAW 场景零 `aicsiy-raw.dll` 误加载、RAW ABI v4（可复用句柄、AVX2 **RCD** 去马赛克、富士 **X-Trans Markesteijn** 与 SuperCCD **Catmull-Rom 16-tap** 抗振铃、DNG `OpcodeList2`/`HueSatMap`/`ToneCurve`）、CMYK ICC 17⁴ 缓存查表与纯 Go 有损 **VP8** 编码器。

### 1. 真实 Windows 进程内存对比（`v1.2.0` vs Unreleased `fac58e3`，隔离便携运行，3 轮中位数）

每个场景均在独立隔离便携目录（`$env:TEMP\aicsiy-mem-bench`，同目录放置 `aicsiy.exe`、`aicsiy-raw.dll` 与 `portable.txt`）中逐次清零状态并启动全新 OS 进程，使用相同的测试图像集实测 `WorkingSet64` 与 `PrivateMemorySize64`，全程核查 `d3dcompiler_47.dll` 加载数量为 **`0`**。

| 场景（独立新进程，3 轮中位数） | `v1.2.0` `WorkingSet64 / Private` | Unreleased `fac58e3` `WorkingSet64 / Private` | 变化 Δ |
|---|---:|---:|---:|
| **空窗空闲（5s）** | 97.51 / 129.14 MiB *（`d3dcompiler=0`, `raw=0`）* | **97.72 / 129.52 MiB** *（`d3dcompiler=0`, `raw=0`）* | 持平（空窗延迟着色器；`0` `d3dcompiler_47.dll`） |
| **单张 5K JPEG（6s 空闲）** | 237.30 / 282.43 MiB *（`raw=1`）* | **170.74 / 216.55 MiB** *（`raw=0`）* | **-28.0% / -23.3%**（省 **66.6 MiB** · 零 `aicsiy-raw.dll` 加载） |
| **单张 5K JPEG 最小化（3s）** | 156.67 / 201.06 MiB | **149.71 / 194.47 MiB** | **-4.4% / -3.3%**（省 7.0 MiB） |
| **28 样张目录（6s 空闲）** | 304.91 / 348.16 MiB | **219.59 / 263.59 MiB** | **-28.0% / -24.3%**（省 **85.3 MiB**） |
| **28 样张目录最小化（3s）** | 173.18 / 215.70 MiB | **166.71 / 209.64 MiB** | **-3.7% / -2.8%**（省 6.5 MiB） |
| **8× 24MP 合成纹理 JPEG 目录（6s 空闲）** | 328.46 / 374.43 MiB *（`raw=1`）* | **202.62 / 248.39 MiB** *（`raw=0`）* | **-38.3% / -33.7%**（省 **125.8 MiB** · `PrimaryFitOnDemand`） |
| **8× 24MP 合成纹理 JPEG 目录最小化（3s）** | 166.73 / 212.36 MiB | **151.44 / 196.47 MiB** | **-9.2% / -7.5%**（省 15.3 MiB） |

*注：单张 5K JPEG 为独立单文件目录（`01_polar_lights_5k.jpg`，`5278×3519`）；8× 24MP 目录由 Python Pillow 生成 8 张确定性 `6000×4000` 高熵纹理噪声 JPEG（每张 `15.35–21.66 MiB`）。`fac58e3` 同步修复了纯 JPEG 场景误触发 `HasFastRAWBackend()` 预加载 `aicsiy-raw.dll` 的问题（单张 5K 与 8× 24MP 均确认 `aicsiy-raw.dll = 0`）。*

### 2. 9 大厂商 RAW 显影（`v1.2.0` ABI v3 → Unreleased ABI v4 RCD / SuperCCD Catmull-Rom）

| 相机 RAW 样本 | `v1.2.0` ABI v3 `BenchmarkRAWDevelop` *(ms / 分配)* | Unreleased ABI v4 `BenchmarkRAWDevelop` *(句柄复用，ms / 分配)* | `v1.2.0` 纯 Rust 半尺寸 *(ms)* | Unreleased 纯 Rust 冷开半尺寸 / 全图 *(ms，5 轮中位数)* | 关键变化 |
|---|---:|---:|---:|---:|---|
| `20_canon_eos_1000d.cr2` | 95.9 *(55.5 MB)* | **32.57 *(55.0 MB)*** | 129.0 *(全图 111.3)* | **111.5 / 98.0** | 复用快 **2.94×** · 冷开半/全均快 **12–14%**（升级 RCD） |
| `21_canon_eos_r6.cr3` | 150.5 *(108.1 MB)* | **53.02 *(108.3 MB)*** | 105.9 | **129.9 / 152.1** | 复用快 **2.84×** · 全图升级 AVX2 RCD 持平 |
| `22_nikon_d3.nef` | 96.3 *(66.2 MB)* | **31.02 *(65.9 MB)*** | 66.3 | **66.1 / 98.0** | 复用快 **3.10×** · 冷开半尺寸持平 |
| `23_sony_alpha_a200.arw` | 132.9 *(55.6 MB)* | **31.08 *(54.9 MB)*** | 112.5 | **110.1 / 134.7** | 复用快 **4.28×** · 冷开半尺寸 -2.1% |
| `24_apple_iphone_se.dng` | 47.3 *(66.8 MB)* | **33.53 *(66.3 MB)*** | 24.2 | **22.5 / 53.5** | 复用快 **1.41×** · 冷开半尺寸 -7.0%（新增 DNG GainMap/HueSatMap） |
| `25_fujifilm_finepix_s5200.raf` | 50.9 *(28.5 MB)* | **45.02 *(28.4 MB)*** | 39.4 | **56.3 / 63.8** | 复用快 **1.13×** · SuperCCD 45° 提升画质至 Catmull-Rom 16-tap 抗振铃 |
| `26_olympus_e510.orf` | 171.8 *(55.4 MB)* | **26.04 *(54.7 MB)*** | 151.5 | **144.1 / 168.8** | 复用快 **6.60×** · 冷开半尺寸 -4.9% |
| `27_panasonic_lumix_lx7.rw2` | 37.7 *(54.8 MB)* | **25.31 *(54.6 MB)*** | 18.2 | **18.2 / 42.3** | 复用快 **1.49×** · 冷开半尺寸持平 |
| `28_pentax_k200d.pef` | 82.6 *(55.1 MB)* | **26.13 *(55.0 MB)*** | 60.5 | **57.5 / 81.5** | 复用快 **3.16×** · 冷开半尺寸 -5.0% |

*注：ABI v4 新增单槽 5s 空闲过期的 `PreparedRaw` 句柄缓存（`FitProxy` 半尺寸首帧 → 全图 `L0` 升级 / 16 位导出免二次比特流解压），因此连续 `BenchmarkRAWDevelop` 实测反映的是「句柄复用后的 AVX2 RCD 去马赛克 + Go `Asset` + 14 位线性光 Mipmap」耗时（较 `v1.2.0` 提速 **1.13×–6.60×**）；冷开无句柄复用的纯 Rust 端到端耗时取自 `cargo test --release test_all_9_raw_samples_parity_and_speed` 串行 5 轮中位数（所有 9 张 RAW 半/全图 `shift = 0.06–0.79`、`mae8x8 = 0.10–1.43` 全部通过）。富士 `S5200`（`.raf`）冷开半尺寸由 `39.4 ms` 升至 `56.3 ms` 系 SuperCCD 45° 重采样升级为 Catmull-Rom 16-tap 抗振铃算法的合理画质代价。*

### 3. 应用内缩略图、调色导出、新增 ICC/VP8 特性与界面帧渲染微基准

以下 Go 微基准在同一台插电主机上串行（`-p 1 -count 5 -modfile build/go.hdr.mod`）运行取 5 轮中位数（编码/调色/ICC/Rust 热路径与 `fac58e3` 完全一致，并在 `fac58e3` 复核 `B/op` 与 `allocs/op` 零退化）：

| 基准项 | `v1.2.0` 基线 | Unreleased 实测（5 轮中位数） | 说明 / 变化 |
|---|---:|---:|---|
| **`BenchmarkApplyCMYKICC`（512×512 CMYK）** | — *(逐像素参考 `4.99 ms`)* | **`LUT17_Cached` `0.645 ms`** *（`1.02 MiB / 21 allocs`）* | **17⁴ 缓存 4D LUT 提速 7.7×**（vs `PerPixel_Ref` `4.99 ms`） |
| **`BenchmarkDecodeThumbnail/01_polar_lights_5k.jpg`** | 0.83 ms | **0.853 ms** *（`310 KiB / 60 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/02_mountain_wilderness.png`** | 19.2–19.6 ms | **19.88 ms** *（`5.32 MB / 62 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/03_clouds_ocean_drone.webp`** | 55.2–58.9 ms | **56.26 ms** *（`1.64 MB / 51 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/09_sea_of_clouds_peaks.avif`** | 25.4–27.3 ms | **27.65 ms** *（`1.34 MB / 102 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/10_ocean_shore_waves.heic`** | 94.6–95.4 ms | **98.82 ms** *（`3.67 MB / 82 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/12_forest_clearing_aerial.jxl`** | 24.3 ms *(74.5 MB)* | **45.66 ms *(67.1 MB / 318 allocs)*** | **分配 -10%**；`decodeJXLThumbLowMem` 对 `>4.5MP` 主动限 `lowThreads=1` 控图库并发 VarDCT 峰值内存 |
| **`BenchmarkDecodeThumbnail/13_hdr_carrots_aswf.exr`** | 2.76 ms *(1.1k allocs)* | **3.03 ms** *（`5.85 MB / 1,129 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/14_beach_mountain.dds`** | 2.82 ms *(16 allocs)* | **2.70 ms** *（`5.86 MB / 16 allocs`）* | 持平（-4%） |
| **`BenchmarkDecodeThumbnail/18_mailboxes_krita_doc.kra`** | 0.86 ms | **0.882 ms** *（`318 KiB / 87 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/01_layered_rgba.psd`** | 0.26 ms | **0.283 ms** *（`134 KiB / 47 allocs`）* | 持平 |
| **`BenchmarkDecodeThumbnail/24_apple_iphone_se.dng` / `21_canon_eos_r6.cr3`** | 1.26 / 3.29 ms | **1.30 / 3.36 ms** | 持平（`22_nikon_d3.nef` `7.17 ms`） |
| **`BenchmarkFirstDrawable`**（`.dng` / `.cr3` / `.exr` / `.jpg`） | 3.42 / 8.11 / 5.28 / 55.91 ms *(`v1.1.3`)* | **3.86 / 8.18 / 5.68 / 53.94 ms** | `.jpg` **-3.5%**，其余基本持平 |
| **`BenchmarkWICOrientDecode`（`-benchtime 3x`）** 24MP JPEG `o1/o3/o6/o8` | 95.8–97.8 ms / 138–142 MiB *(`v1.1.2`)* | **53.27 / 52.96 / 53.03 / 53.09 ms** *（`96.0–97.4 MiB`）* | **-45% 耗时 / -31% 分配**（12MP Gray `76.5 ms`、PNG `51.3 ms`、TIFF `56.5 ms`） |
| **`BenchmarkRenderEdited5K/ungraded`**（`-benchtime 750ms`） | 2.11 ms *(`v1.1.3`)* | **2.27 ms** *（`17.42 MB / 46 allocs`）* | 持平 |
| **`BenchmarkRenderEdited5K/graded`** | 14.48–14.85 ms | **14.89 ms** *（`23.22 MB / 82 allocs`）* | 持平（管线扩展至 8 色域 HSL + 16 滑块） |
| **`BenchmarkEncodeClipboardPNG`** | 7.47–8.08 ms | **7.62 ms** *（`620 KiB / 60 allocs`）* | 持平 |
| **`BenchmarkOpaqueExportMatte`** | 0.22–0.23 ms | **0.248 ms** *（`1.04 KiB / 37 allocs`）* | 持平 |
| **`BenchmarkLosslessWebPExport`（640×480 `EncodeBytes(".webp")`）** | 1.89–2.04 ms *(VP8L, 1.51 MB)* | **5.24 ms** *（`1.00 MiB / 47 allocs`）* | 现默认 Q=94 走纯 Go 有损 **VP8（`EncodeWebPLossy`）** 而非 VP8L，分配降 **-34%** |
| **`BenchmarkInspectorPalette`** | 364–371 µs *(9 allocs)* | **359.0 µs** *（`479 B / 9 allocs`）* | 持平（-2%） |
| **`BenchmarkHalveSharpRGBA`**（14 位线性光 Lanczos-3） | 8.93 *(opaque)* / 39.51 ms *(alpha)* | **9.05 *(opaque)* / 38.15 ms *(alpha)*** | 持平（alpha -3.4%） |
| **`BenchmarkGalleryFilter`**（10,000 文件：`""` / `im78旅`） | 142 / 447 µs *(`v1.1.0`)* | **179.0 / 489.6 µs** *（`1 / 4 allocs`）* | 支持组合筛选语法，保持 `< 0.5 ms` |
| **`BenchmarkWorkspaceFrame/viewer`** | 35.4–35.9 µs *(51 allocs)* | **42.8 µs** *（`4.77 KiB / 63 allocs`）* | +19%，`fac58e3` 时含挑片/像素取色状态检查（挑片已于 `v1.3.0` 前精简移除） |
| **`BenchmarkWorkspaceFrame/inspector`** | 129.3–130.5 µs *(85 allocs)* | **148.1 µs** *（`11.97 KiB / 116 allocs`）* | +14%，新增 Parade/GPS/EXIF 编辑入口 |
| **`BenchmarkWorkspaceFrame/adjust`** | 142.4–142.8 µs *(216 allocs)* | **170.3 µs** *（`17.97 KiB / 281 allocs`）* | +19%，新增 8 色域 HSL/16 滑块/预设/LUT/点修 |
| **`BenchmarkWorkspaceFrame/crop`** | 145.9–148.4 µs *(196 allocs)* | **155.2 µs** *（`13.10 KiB / 207 allocs`）* | +5% |
| **`BenchmarkWorkspaceFrame/annotate`** | 84.2–84.8 µs *(116 allocs)* | **91.5 µs** *（`9.81 KiB / 145 allocs`）* | +8%，新增聚光灯等 12 工具与对齐控制 |
| **`BenchmarkWorkspaceFrame/gallery`** | 34.0–35.3 µs *(40 allocs)* | **54.4 µs** *（`2.80 KiB / 76 allocs`）* | +55%，`fac58e3` 时含筛选胶囊/排序条/挑片徽标/多选栏（挑片与多行图库控件已于 `v1.3.0` 前精简移除），仍远低于 120Hz `8.33 ms` 帧预算 |
| **`BenchmarkWorkspaceFrame/settings`** | 102.5–105 µs *(78 allocs)* | **137.6 µs** *（`2.91 KiB / 97 allocs`）* | +32%，`fac58e3` 时为 82 项快捷键与副键开关（`v1.3.0` 前精简至 72 项主快捷键），仍 `< 0.14 ms` |

### 4. 最新全平台可执行文件与可选扩展 DLL 体积（Unreleased `fac58e3`）

所有 6 个跨平台目标均经 `scripts/build.ps1` 实测编译通过并远低于 **30 MiB（`31,457,280` 字节）** 体积上限：

| 产物 | 目标平台 / 说明 | 精确字节数 | 体积 *(MiB)* | 距上限余量 / 对比 `v1.2.0` |
|---|---|---:|---:|---|
| `aicsiy.exe` | Windows `amd64` | **21,708,800** | **20.70 MiB** | 距 30 MiB 余 **9.30 MiB**（较 `v1.2.0` +2.64 MiB / +14.6%） |
| `aicsiy-windows-arm64.exe` | Windows `arm64` | **19,146,240** | **18.26 MiB** | 距 30 MiB 余 **11.74 MiB** |
| `aicsiy-darwin-amd64` | macOS `amd64` | **26,235,968** | **25.02 MiB** | 距 30 MiB 余 **4.98 MiB** |
| `aicsiy-darwin-arm64` | macOS `arm64` | **23,616,882** | **22.52 MiB** | 距 30 MiB 余 **7.48 MiB** |
| `aicsiy-linux-amd64` | Linux `amd64` | **25,399,523** | **24.22 MiB** | 距 30 MiB 余 **5.78 MiB** |
| `aicsiy-linux-arm64` | Linux `arm64` | **22,675,683** | **21.63 MiB** | 距 30 MiB 余 **8.37 MiB** |
| `aicsiy-raw.dll` | 可选纯 Rust RAW 加速库（ABI v4） | **6,471,168** | **6.17 MiB** | 距 8 MiB 余 **1.83 MiB**（较 `v1.2.0` +0.44 MiB / +7.8%） |
| `aicsiy-thumb.dll` | 可选纯 Rust 资源管理器缩略图库 | **4,873,216** | **4.65 MiB** | 距 8 MiB 余 **3.35 MiB**（流式 + BC1–BC7/BC6H + RAW + Win10/LTSC 条件接管） |

## v1.2.0 vs v1.1.6 RAW、缩略图、调色、显色准确度与体积复测

以下为同一台 Intel Core Ultra 9 285H（16 逻辑处理器、31.4 GiB 内存、Intel Arc 140T 笔记本 GPU、Windows 11 `10.0.26300`、Go `1.27.4`、`CGO_ENABLED=0`）上实测的对比数据。`v1.2.0` 新增可选纯 Rust 扩展库（`aicsiy-raw.dll` ABI v3：OS mmap、`AVX2+FMA`、并行 SuperCCD 45°、DNG 双光源校准、Display P3 直出与 16 位导出源；`aicsiy-thumb.dll` 隔离进程资源管理器缩略图）、应用内缩略图内嵌/mip 快路径、ISO 18619 黑点补偿 + 33³ 四面体 3D LUT、14 位线性光 Lanczos-3 Mipmap 与 GPU Lanczos-16 下采样，以及调色 / PNG / UI 热路径深度优化。

### 1. 9 大厂商全传感器 RAW 显影（`v1.1.6` WIC → Rust 首版 → `v1.2.0` ABI v3）

| 相机 RAW 样本 | `v1.1.6` WIC *(ms)* | Rust v1 `05570a8` *(ms / 分配)* | `v1.2.0` ABI v3 `BenchmarkRAWDevelop` *(ms / 分配)* | 半尺寸首帧 *(ms)* | 较 WIC 提速 |
|---|---:|---:|---:|---:|---:|
| `20_canon_eos_1000d.cr2` | ~460 | 121.4 *(70.7 MB)* | **95.9 *(55.5 MB)*** | 129.0 *(全图 111.3)* | **4.8×** |
| `21_canon_eos_r6.cr3` | ~660 | 183.3 *(126.4 MB)* | **150.5 *(108.1 MB)*** | 105.9 | **4.4×** |
| `22_nikon_d3.nef` | ~490 | 106.6 *(81.7 MB)* | **96.3 *(66.2 MB)*** | 66.3 | **5.1×** |
| `23_sony_alpha_a200.arw` | ~410 | 141.6 *(70.9 MB)* | **132.9 *(55.6 MB)*** | 112.5 | **3.1×** |
| `24_apple_iphone_se.dng` | ~480 | 62.6 *(82.4 MB)* | **47.3 *(66.8 MB)*** | 24.2 | **10.1×** |
| `25_fujifilm_finepix_s5200.raf` | ~260 | 194.8 *(42.4 MB)* | **50.9 *(28.5 MB)*** | 39.4 | **5.1×** *（较 v1 提速 3.8×）* |
| `26_olympus_e510.orf` | ~520 | 181.8 *(69.9 MB)* | **171.8 *(55.4 MB)*** | 151.5 | **3.0×** |
| `27_panasonic_lumix_lx7.rw2` | ~340 | 48.7 *(71.3 MB)* | **37.7 *(54.8 MB)*** | 18.2 | **9.0×** |
| `28_pentax_k200d.pef` | ~370 | 95.4 *(70.3 MB)* | **82.6 *(55.1 MB)*** | 60.5 | **4.5×** |

*注：`v1.1.6` WIC 耗时来自同机 `TestRepositoryHighResFormatSamplesCompatibility`；`v1.2.0` `BenchmarkRAWDevelop` 已包含 Go `Asset` 构建、完整 14 位线性光 `PrepareDisplayLevels()` Mipmap 及 DNG 双光源校准计算；半尺寸首帧纯 Rust 耗时来自 `test_all_9_raw_samples_parity_and_speed`。*

### 2. 应用内缩略图解码（`BenchmarkDecodeThumbnail`：`05570a8` → `v1.2.0`）

| 样本 | 基线 `05570a8` | `v1.2.0` 优化后 | 变化 |
|---|---:|---:|---:|
| `01_polar_lights_5k.jpg` | 2.50 ms | **0.83 ms** | **提速 3.0×** |
| `02_mountain_wilderness.png` | 30.39 ms | **19.2–19.6 ms** | **提速 1.55×** |
| `03_clouds_ocean_drone.webp` | 86.07 ms | **55.2–58.9 ms** | **提速 1.5×** *（分配 -66% ~ -91%）* |
| `09_sea_of_clouds_peaks.avif` | 61.69 ms | **25.4–27.3 ms** | **提速 2.3×** *（分配 -93%）* |
| `10_ocean_shore_waves.heic` | 107.53 ms | **94.6–95.4 ms** | **提速 1.13×** *（分配 -58% ~ -65%）* |
| `12_forest_clearing_aerial.jxl` | 24.52 ms *(102.6 MB)* | **24.3 ms *(74.5 MB)*** | **分配 -27%** |
| `13_hdr_carrots_aswf.exr` | 27.09 ms *(175k 次分配)* | **2.76 ms *(1.1k 次分配)*** | **提速 9.8× / 分配 -99%** |
| `14_beach_mountain.dds` | 18.63 ms *(147k 次分配)* | **2.82 ms *(16 次分配)*** | **提速 6.6× / 分配 -99.99%** |
| `18_mailboxes_krita_doc.kra` | 1.82 ms | **0.86 ms** | **提速 2.1×** |
| `01_layered_rgba.psd` | 0.37 ms | **0.26 ms** | **提速 1.4×** |
| `24_apple_iphone_se.dng` / `21_canon_eos_r6.cr3` | 1.59 / 3.35 ms | **1.26 / 3.29 ms** | 内嵌预览直提更快 |

### 3. 调色、导出、色卡与 120Hz 工作区（优化前基线 → `v1.2.0`）

| 基准项 | 优化前基线 | `v1.2.0` | 变化 |
|---|---:|---:|---:|
| `BenchmarkRenderEdited5K/graded` | 59.2 ms | **14.48–14.85 ms** | **提速 4.0×（-75%）** |
| `BenchmarkEncodeClipboardPNG` | 55.4 ms *(1.18 MB)* | **7.47–8.08 ms *(0.28–0.38 MB / 52–54 allocs)*** | **提速 7.1× / 分配 -70%** |
| `BenchmarkOpaqueExportMatte` | 1.89 ms | **0.22–0.23 ms** | **提速 8.4×** |
| `BenchmarkLosslessWebPExport` | 2.43 ms | **1.89–2.04 ms** | **-19%** |
| `BenchmarkInspectorPalette` | 571 µs *(295.8 KB)* | **364–371 µs *(368–408 B / 9 allocs)*** | **-35% / 内存 -99.9%** |
| `BenchmarkHalveSharpRGBA` *（升级 14 位线性光 Lanczos-3）* | — | **8.93 ms *(opaque)* / 39.51 ms *(alpha)*** *(18.7 MB/op)* | 能量守恒线性光滤波 |
| `BenchmarkWorkspaceFrame/settings` | 2,070 µs *(58.6 KB / 1,740 allocs)* | **102.5–105 µs *(2.6 KB / 78 allocs)*** | **提速 20× / 分配 -95.5%** |
| `BenchmarkWorkspaceFrame/viewer` | 43.0 µs *(252 allocs)* | **35.4–35.9 µs *(51 allocs)*** | **分配 -80%** |
| `BenchmarkWorkspaceFrame/inspector` | 142.7 µs *(379 allocs)* | **129.3–130.5 µs *(85 allocs)*** | **分配 -78%** |
| `BenchmarkWorkspaceFrame/adjust` | 161.1 µs *(586 allocs)* | **142.4–142.8 µs *(216 allocs)*** | **分配 -63%** |
| `BenchmarkWorkspaceFrame/crop` | 159.5 µs *(466 allocs)* | **145.9–148.4 µs *(196 allocs)*** | **分配 -58%** |
| `BenchmarkWorkspaceFrame/annotate` | 94.4 µs *(321 allocs)* | **84.2–84.8 µs *(116 allocs)*** | **分配 -64%** |
| `BenchmarkWorkspaceFrame/gallery` | 35.9 µs *(59 allocs)* | **34.0–35.3 µs *(40 allocs)*** | **分配 -32%** |

### 4. RAW 显色准确度审计（`v1.2.0`，16×16 CIE Lab / CIEDE2000，9 张 RAW）

| 对比维度 | 升级前基线 | `v1.2.0` ABI v3 | 说明 |
|---|---:|---:|---|
| **vs Windows WIC（平均 `ΔE00` / 色度 `ΔE00(ab)`）** | 2.79 / 1.27 | **2.75 / 1.24** | 纯色度低于人眼阈值 JND ≈ 2.0；平均 `\|ΔH\| = 2.2°`；高光裁切 **`0.0%`**（WIC `1.3%`） |
| **典型机身色度改善** | 1000D `1.97 / 1.74` · R6 `2.50 / 1.08` · E-510 `2.63 / 0.93` · LX7 `2.87 / 0.75` | **1000D `1.80 / 1.42` · R6 `2.40 / 0.98` · E-510 `2.59 / 0.85` · LX7 `2.68 / 0.74`** | McCamy CCT 双光源迭代 + Bradford `D50→D65` + 去马赛克前预白平衡 |
| **vs 机内内嵌 JPEG（`ΔE00` / `ΔE00(ab)`）** | 5.25 / 2.08 *（8 张）* | **5.34 / 2.17** *（9 张）* | 差异主要源自各厂照片风格曲线（`R6` 从 `6.10` 降至 `5.86`） |
| **Half vs Full 首帧/全图一致性（`ΔE00`）** | 0.28 | **0.324** *（0.122–0.944）* | 切换无明显闪色（1000D 由 `0.370` 降至 `0.212`） |

## v1.1.3 vs v1.1.2 零损内存优化与基准复测

以下为 **v1.1.2（`310955a`）** 与 **v1.1.3** 在同一台 Intel Core Ultra 9 285H（16 逻辑处理器、31.4 GiB 内存、Intel Arc 140T 笔记本 GPU、Windows 11 `10.0.26300`、Go `1.27.4`、`CGO_ENABLED=0`）上的同环境对比实测。`v1.1.3` 采用预编译嵌入全部 DXBC 着色器（`0` 加载 `d3dcompiler_47.dll`）、Direct3D 11 `IDXGIDevice3::Trim()` + 瞬态渲染目标回收、两级 `FitProxy` 邻居预读 + 单活跃全分辨率 `L0`（`DemoteToFitProxy`）、RAW 邻居内嵌预览保持、动态 `ThumbStore`（`112 / 320 / 48`）以及 `GOGC=75` / `GOMEMLIMIT=384 MiB` / `RingCache=192 MiB`。

### 真实 Windows 进程内存占用（`aicsiy.exe` 便携隔离运行）

| 场景（独立新进程） | v1.1.2（`310955a`） | v1.1.3 | 变化 Δ |
|---|---:|---:|---:|
| **空窗空闲（5s）** `WorkingSet64` / `Private` | 148.0 / 128.9 MiB（`d3dcompiler=1`） | **144.9 / 127.0 MiB（`d3dcompiler=0`）** | **-2.1% / -1.5% · 移除 `d3dcompiler_47.dll`** |
| **单张 5K JPEG（6s 空闲）** `WorkingSet64` / `Private` | 268.5 / 294.3 MiB | **220.5 / 246.2 MiB** | **-17.9% / -16.3%**（省 48 MiB） |
| **28 样张目录（6s 空闲）** `WorkingSet64` / `Private` | 481.8 / 512.2 MiB | **316.8 / 348.7 MiB** | **-34.2% / -31.9%**（省 165 MiB） |
| **28 样张目录最小化（3s）** `WorkingSet64` / `Private` | 463.6 / 493.9 MiB | **153.8 / 185.3 MiB** | **-66.8% / -62.5%**（省 310 MiB） |
| **8× 24MP JPEG 目录打开（6s）** `WorkingSet64` / `Private` | 583.7 / 614.6 MiB | **296.8 / 329.6 MiB** | **-49.2% / -46.4%**（省 287 MiB） |
| **8× 24MP JPEG 目录最小化（3s）** `WorkingSet64` / `Private` | 560.3 / 591.1 MiB | **152.5 / 184.6 MiB** | **-72.8% / -68.8%**（省 408 MiB） |
| **8× 24MP 实时键盘连翻（`0→7`）** 峰值 `WorkingSet64` / `Private` | 625.2 / 616.3 MiB | **386.3 / 378.6 MiB** | **-38.2% / -38.6%** |
| **8× 24MP 实时键盘连翻（`0→7`）** 空闲 `WorkingSet64` / `Private` | 601.9 / 592.9 MiB | **337.5 / 328.9 MiB** | **-43.9% / -44.5%** |
| **8× 24MP 实时键盘连翻（`0→7`）** 最小化 `WorkingSet64` / `Private` | 602.1 / 593.1 MiB | **192.9 / 183.9 MiB** | **-68.0% / -69.0%** |

### 8× 24MP SDR JPEG 翻图（CPU `RingCache` & 真实 D3D11 Fit 渲染）

| 场景与指标 | v1.1.2（`310955a`） | v1.1.3 | 变化 Δ |
|---|---:|---:|---:|
| **CPU `RingCache`** 活跃缓存（槽位数） | 368.24 MiB（3 槽） | **183.70 MiB（4 槽）** | **-50.1%（多缓存 1 张）** |
| **CPU `RingCache`** 峰值 `HeapAlloc` / `HeapSys` | 673.77 / 785.50 MiB | **226.23 / 393.81 MiB** | **-66.4% / -49.9%** |
| **CPU `RingCache`** 峰值 `WorkingSet64` / `Private` | 821.29 / 813.20 MiB | **436.80 / 428.46 MiB** | **-46.8% / -47.3%** |
| **CPU `RingCache`** GC 后稳态 `WorkingSet64` / `HeapAlloc` | 437.89 / 371.49 MiB | **251.96 / 186.99 MiB** | **-42.5% / -49.7%** |
| **真实 D3D11（`1920×1080` Fit）** 峰值 `HeapAlloc` / `WorkingSet64` / `Private` | 698.30 / 937.27 / 925.37 MiB | **265.18 / 526.46 / 525.38 MiB** | **-62.0% / -43.8% / -43.2%** |
| **真实 D3D11（`1920×1080` Fit）** 空闲 `HeapAlloc` / `WorkingSet64` / `Private` | 369.56 / 551.07 / 538.54 MiB | **181.54 / 336.25 / 335.04 MiB** | **-50.9% / -39.0% / -37.8%** |
| **真实 D3D11（`1920×1080` Fit）** 关闭+Trim `WorkingSet64` / `Private` | 193.84 / 180.48 MiB | **166.89 / 165.19 MiB** | **-13.9% / -8.5%** |

### 零速度损失与零画质损失复核

| 指标 | v1.1.2（`310955a`） | v1.1.3 | 变化 Δ |
|---|---:|---:|---:|
| **冷启动首次 DXBC 着色器就绪（空缓存目录）** | 1,664.52 ms（4 个磁盘缓存） | **1.00 ms（0 磁盘写入，内置 DXBC）** | **提速 1,664×** |
| **24MP 邻居预读（`Decode` vs `DecodeFitProxy` Fant）** | 47.26 ms / 140.20 MiB 分配 / 122.75 MiB 常驻 | **30.41 ms / 15.72 MiB 分配 / 13.16 MiB 常驻** | **-35.7% 耗时 / -88.8% 分配 / -89.3% 常驻** |
| **`BenchmarkFirstDrawable`**（`.dng` / `.cr3` / `.exr` / `.jpg`） | 3.38 / 8.06 / 5.19 / 54.88 ms | **3.42 / 8.11 / 5.28 / 55.91 ms** | 持平（零退化） |
| **`BenchmarkRenderEdited5K`**（旋转 / 完整调色） | 2.09 / 58.58 ms | **2.11 / 57.11 ms** | 持平（零退化） |
| **`BenchmarkWorkspaceFrame`**（看图 / 检查器 / 裁剪 / 图库） | 39.5 / 140.9 / 158.8 / 35.6 µs（239 / 366 / 466 / 59 allocs） | **40.1 / 138.8 / 153.8 / 34.8 µs（239 / 366 / 466 / 59 allocs）** | 持平（零额外分配） |
| **D3D11 主画布与工作区画质等价性**（19 张 `2560×1600`） | 基线 | **主画布 RGB 误差 0/255**（全部 14 张主图/编辑/设置/图库 0 像素差异） | **零画质损失** |

## v1.1.2 vs v1.1.1 内存与流畅度复测

以下为 **v1.1.1（`be13b24`，Go 源码与 `v1.1.1` 标签完全一致）** 与 **v1.1.2（`a8a25a3`）** 在同一台 Intel Core Ultra 9 285H（16 逻辑处理器、31.4 GiB 内存、Intel Arc 140T / RTX 5060 笔记本 GPU、Windows 11 `10.0.26300`、Go `1.27.4`、`CGO_ENABLED=0`）上的同环境对比实测。每项内存场景均在独立新进程中运行，采用对应版本的默认 GC 与缓存配置（`v1.1.1`：`GOGC=200`、`GOMEMLIMIT=1536 MiB`、`RingCache=960 MiB`、7 槽预读；`v1.1.2`：`GOGC=100`、`GOMEMLIMIT=768 MiB`、`RingCache=384 MiB`、4 槽预读）。Direct3D 11 场景基于真实隐藏 Win32 D3D11 合成渲染器（`-modfile build/go.hdr.mod`），微基准取 3–5 次串行运行中位数。

### 内存与 GPU 显存占用

| 场景与指标 | v1.1.1（`be13b24`） | v1.1.2（`a8a25a3`） | 变化 Δ |
|---|---:|---:|---:|
| **8× 24MP SDR JPEG（CPU `RingCache`）** 活跃缓存（槽位） | 846.09 MiB（7） | 368.24 MiB（3） | **-56.5%** |
| **8× 24MP SDR JPEG（CPU `RingCache`）** 峰值 `HeapAlloc` / `HeapSys` | 1,447.26 / 1,576.12 MiB | 697.66 / 837.12 MiB | **-51.8% / -46.9%** |
| **8× 24MP SDR JPEG（CPU `RingCache`）** 峰值 `WorkingSet64` / `Private` | 1,583.38 / 1,582.91 MiB | 814.86 / 813.27 MiB | **-48.5% / -48.6%** |
| **8× 24MP SDR JPEG（CPU `RingCache`）** GC 后稳态 `WorkingSet64` | 910.90 MiB | 431.24 MiB | **-52.7%** |
| **8× 24MP SDR JPEG（真实 D3D11）** 峰值 / 空闲 Go `HeapAlloc` | 1,448.15 / 850.18 MiB | 458.25 / 189.13 MiB | **-68.4% / -77.8%** |
| **8× 24MP SDR JPEG（真实 D3D11）** 峰值 / 空闲 `WorkingSet64` | 3,038.37 / 2,463.36 MiB | 2,190.74 / 1,799.50 MiB | **-27.9% / -26.9%** |
| **8× 24MP SDR JPEG（真实 D3D11）** 空闲存活 `r.images` 纹理（VRAM） | 8 张（732.42 MiB） | 2 张（183.11 MiB） | **-75.0%** |
| **8× 24MP SDR JPEG（真实 D3D11）** 关闭+空闲 `r.images` / Go 堆 | 8 张（732.42 MiB）/ 95.38 MiB | **0 张（0.00 MiB）** / 3.79 MiB | **-100% / -96.0%** |
| **24MP 16 位 SDR PNG（去除 `wideSource`）** 单图常驻堆 | 304.08 MiB | 122.87 MiB | **-59.6%**（省 181.2 MiB/张） |
| **5× 24MP 16 位 SDR PNG** 峰值 `HeapAlloc` / `HeapSys` / `WorkingSet64` | 1,231.60 / 2,113.47 / 1,606.66 MiB | 704.15 / 946.06 / 813.43 MiB | **-42.8% / -55.2% / -49.4%** |
| **12MP OpenEXR（`RGBA16F`）** 首帧上传前后 Go 堆 | 327.39 → 327.46 MiB（释放 0） | 322.03 → 184.76 MiB（**释放 137.3 MiB**） | 上传后 **-43.6%** |
| **12MP 16 位 HDR PQ PNG（`RGBA16U`）** 首帧上传前后 Go 堆 | 272.96 → 273.03 MiB（释放 0） | 260.45 → 168.96 MiB（**释放 91.5 MiB**） | 上传后 **-38.1%** |
| **3× 12MP OpenEXR 浏览（真实 D3D11）** 峰值 / 稳态 Go `HeapAlloc` | 1,172.65 / 658.16 MiB | 667.07 / 234.21 MiB | **-43.1% / -64.4%** |
| **3× 12MP OpenEXR 浏览（真实 D3D11）** 存活 `r.images` / 关闭+空闲 | 3 张（274.66 MiB）/ 泄漏 3 张 | 1 张（91.55 MiB）/ **0 张（0.00 MiB）** | **-66.7% / -100%** |
| **60 帧 720p GIF 动图** `EstimatedBytes()` vs 实际堆 | 11.31 vs 60.62 MiB（准确度 18.7%） | 64.05 vs 60.63 MiB（**准确度 105.6%**） | 预算核算准确 |
| **30 帧 720p WebP 动图** `AnimDecoder.Next()` 逐帧分配 | 7.04 MiB/op（22 allocs） | 3.52 MiB/op（18 allocs） | **-50.0% B/op / -18.2% allocs** |

*注：D3D11 进程 `WorkingSet64` 包含 Windows WDDM / 显卡用户态驱动保留池（直至系统内存承压或设备释放才归还）；应用内活跃的 D3D11 纹理对象 `r.images` 通过 `Dispose()` 与 `Idle()` 排空立即归 **0**。*

### 解码速度与界面流畅度

| 操作 | v1.1.1（`be13b24`） | v1.1.2（`a8a25a3`） | 变化 Δ |
|---|---:|---:|---:|
| **24MP 竖拍 JPEG（EXIF 方向 6，WIC）** | 112.55 ms / 228.17 MiB | **97.75 ms / 139.58 MiB** | **-13.1% 耗时 / -38.8% 分配** |
| **24MP 竖拍 JPEG（EXIF 方向 8，WIC）** | 116.73 ms / 228.17 MiB | **95.81 ms / 138.48 MiB** | **-17.9% 耗时 / -39.3% 分配** |
| **24MP 倒置 JPEG（EXIF 方向 3，WIC）** | 106.97 ms / 229.99 MiB | **97.16 ms / 141.77 MiB** | **-9.2% 耗时 / -38.4% 分配** |
| **12MP 灰度 JPEG（EXIF 方向 6，WIC）** | 93.40 ms / 111.48 MiB | **84.93 ms / 70.62 MiB** | **-9.1% 耗时 / -36.6% 分配** |
| **12MP TIFF（EXIF 方向 6，WIC）** | 97.71 ms / 155.87 MiB | **87.83 ms / 115.31 MiB** | **-10.1% 耗时 / -26.0% 分配** |
| **`radiance.ConvertChromaticities`（12MP）** | 134.50 ms | **5.01 ms** | **-96.3%（提速 26.8×）** |
| **`BenchmarkFirstDrawable/.exr`** | 6.37 ms | **3.97 ms** | **-37.6%** |
| **`DisplayBitmap(8)+(16)` 缩至 `<800px`（24MP，UI 线程）** | 1,632.5 µs（1.63 ms）/ 3,202 KiB | **<0.5 µs（0.00 ms）/ 0 KiB** | **-100% 主线程卡顿** |
| **可见界面 200 次鼠标移动**（`windowHost` 语义） | 200 次重建 / 10.57 ms / 1.51 MiB（57.2k 次分配） | **0 次重建** *（每 2.2s 仅 1 次空闲检查）* / **0.084 ms** / **1 B（0 allocs）** | **-99.2% CPU（快 125×）** |
| **图库打开（120 项，`1200×780`）** 首帧加载数 / 构建耗时 | 120 张 / 4.146 ms | **36 张 / 2.648 ms** | **-70.0% 加载 / -36.1% 耗时** |
| **图库稳态帧（120 项）** | 291.5 µs / 61.1 KB / 1,089 allocs | **151.0 µs / 19.5 KB / 363 allocs** | **-48.2% 耗时 / -68.0% 分配** |
| **直方图 ALL 模式（128-bin 实拍图）** 绘制调用 / D3D11 GPU | 635 次（629 次填充）/ 205.52 µs | **14 次（3 次填充+路径）/ 134.11 µs** | **-97.8% 调用 / -34.7% GPU** |
| **ZIP 压缩包 EXIF（`cache.ReadEXIF`，10× 9.2 MiB JPEG）** | 6.705 ms / 20.50 MiB / 91 allocs | **0.194 ms / 258.5 KiB / 46 allocs** | **-97.1%（快 34.5×）/ -98.8% 分配** |
| **`imgmeta.Read`（`*os.File`）— 24MP JPEG / CR3 RAW / HEIC** | 7 / 44 / 22 次系统调用（7.08 / 32.48 / 15.16 µs） | **2 / 4 / 2 次系统调用**（**3.08 / 7.01 / 2.60 µs**） | **-71% ~ -91% I/O / 提速 2.3× ~ 5.8×** |

## 历史基线（`91c0a04` → `v1.1.0`）

以下各节保留自 `91c0a04` 的原始 Windows 发布配置基线复测。两版在同一台 Core Ultra 9 285H 上使用 Go 1.27.4、`CGO_ENABLED=0`、16 个 Go 逻辑处理器、相同的测试输入与着色器。逐包串行运行，两版交替先后顺序，各测五次。下表为中位数，分配量来自 Go 的 `-benchmem`。耗时接近的项目应结合机器负载看待。

## 打开、浏览与导出

| 操作 | 原耗时 ms | 新耗时 ms | 原分配 B/op | 新分配 B/op |
|---|---:|---:|---:|---:|
| 24 MP YCbCr 图像生成 512 px 预览 | 15.483 | 2.884 | 720,976 | 721,680 |
| 5278×3519 NRGBA 图像生成预览 | 0.815 | 0.804 | 721,714 | 721,679 |
| 5278×3519 RGBA 缩小一半 | 4.795 | 4.019 | 18,583,678 | 18,583,363 |
| iPhone SE DNG 首张可绘制图像 | 3.946 | 3.755 | 4,833,141 | 4,818,686 |
| EOS R6 CR3 首张可绘制图像 | 8.457 | 7.986 | 12,492,729 | 12,483,381 |
| OpenEXR 首张可绘制图像 | 7.701 | 6.884 | 11,240,182 | 11,126,469 |
| 5K JPEG 首张可绘制图像 | 61.418 | 59.374 | 111,145,298 | 111,035,288 |
| 1920×1080 NRGBA 动画快照 | 2.797 | 0.749 | 8,299,803 | 1,061 |
| 图库打开 10,000 条搜索结果 | 0.567 | 0.142 | 1,834,788 | 401,416 |
| 图库搜索 `im78旅`，10,000 个文件名 | 1.580 | 0.447 | 280,704 | 40,704 |
| 检查器从 128×96 缩略图提取五色 | 0.917 | 0.561 | 549,962 | 295,826 |
| 2560×1700 旋转 90° 导出 | 3.644 | 2.679 | 17,415,413 | 17,415,150 |
| 同尺寸旋转、曝光、暖色、清晰度、锐化与暗角 | 70.574 | 62.149 | 17,415,400 | 17,415,246 |
| 同尺寸剪贴板 PNG 编码 | 80.690 | 49.953 | 1,186,587 | 1,185,534 |
| 同尺寸不透明 JPEG/BMP 导出的底色处理 | 2.540 | 1.513 | 17,409,337 | 64 |
| 640×480 无损 WebP 导出 | 2.115 | 2.086 | 1,567,371 | 1,510,054 |

首图基准包含读文件、解码和 `DisplayBitmap(3)`，RAW 使用内嵌预览。底色处理单项只测编码前的像素准备。RGBA 预览复用列索引，省去 `输出宽度 × 每轴采样数 × sizeof(int)` 字节。YCbCr 预览把相同采样分配到多个行区间，每次多用约 704 字节。动画复用目标帧，旋转按每组 32 行读取源图，不透明图像与编码器共享只读像素，无损 WebP 直接传递编码结果。色板按实际采样数预分配，图库搜索每次查询只转换一次匹配模式。

在没有传感器解码器的平台，打开 RAW 优先用可定位的文件流提取内嵌 JPEG。若文件索引可用，这条路径省去整份输入的分配，例如仓库中的 EOS R6 CR3 为 11,205,206 字节。缺失索引时仍可扫描文件。

## 七个工作区

`BenchmarkWorkspaceFrame` 使用 1280×800 的 MyGo 无头界面、同一张 640×480 PNG 和预热后的布局。这一指标测量应用界面更新，显示器刷新、GPU 呈现以及输入到显示的延迟需要在相应设备上另测。

| 工作区 | 原耗时 µs | 新耗时 µs | 原分配次数/op | 新分配次数/op |
|---|---:|---:|---:|---:|
| 看图 | 41.2 | 28.8 | 357 | 213 |
| 检查器 | 169.7 | 129.7 | 932 | 313 |
| 调色 | 194.7 | 142.7 | 1,255 | 493 |
| 裁剪 | 232.6 | 172.1 | 1,332 | 525 |
| 标注 | 116.6 | 80.6 | 811 | 299 |
| 图库 | 69.7 | 49.9 | 383 | 112 |
| 设置 | 116.3 | 85.2 | 647 | 139 |

## 画质、体积与平台范围

在 Intel Arc 140T 上使用 Direct3D 11 和两版各自的发布编译选项，分别渲染纯画布及中英文七个工作区。两组各 15 张 2560×1600 截图，共比较 61,440,000 个像素。RGB 不同的像素数为 **0**，单通道最大绝对误差为 **0/255**。Windows 的运行时着色器与发布版预编译着色器测试、HDR 管线测试和 28 份样张的打开及缩略图测试均通过。

| 可执行文件 | amd64 字节 | arm64 字节 |
|---|---:|---:|
| Windows（Unreleased `fac58e3`） | 21,708,800 *（20.70 MiB）* | 19,146,240 *（18.26 MiB）* |
| macOS（Unreleased `fac58e3`） | 26,235,968 *（25.02 MiB）* | 23,616,882 *（22.52 MiB）* |
| Linux（Unreleased `fac58e3`） | 25,399,523 *（24.22 MiB）* | 22,675,683 *（21.63 MiB）* |
| Windows（`v1.2.0`） | 18,944,512 *（18.07 MiB）* | — |
| Windows（`v1.1.6`） | 18,524,672 *（17.67 MiB）* | — |
| Windows（`v1.1.5`） | 18,514,432 *（17.66 MiB）* | — |
| Windows（`v1.1.4`） | 18,333,184 *（17.48 MiB）* | — |
| Windows（`v1.1.3`） | 18,048,512 *（17.21 MiB）* | — |
| Windows（`v1.1.2`，`a8a25a3`） | 17,946,112 *（17.11 MiB）* | — |
| Windows（`v1.1.1`，`be13b24`） | 17,785,856 *（16.96 MiB）* | — |
| Windows（`v1.1.0` 跨平台参考） | 17,199,616 | 15,087,616 |
| macOS（`v1.1.0` 跨平台参考） | 22,436,928 | 20,167,826 |
| Linux（`v1.1.0` 跨平台参考） | 21,627,107 | 19,267,811 |

Windows x64 从 `v1.1.6`（`17.67 MiB`）到 `v1.2.0`（`18.07 MiB`，新增 ABI v3 广色域/16 位 RAW 接入、云端占位缩略图、资源管理器缩略图管理、ISO 18619 黑点补偿 / 33³ 四面体 ICC 以及线性光 Mipmap / GPU 下采样）增加 **+419,840 字节（+2.27%）**。两枚可选纯 Rust 扩展库均远低于 8 MiB 上限：**`aicsiy-raw.dll` 为 6,004,736 字节（5.73 MiB，ABI v3，低于峰值 6.24 MiB）**，**`aicsiy-thumb.dll` 为 3,869,184 字节（3.69 MiB，较峰值 4.47 MiB 减小体积 -17.4%）**，PE 导入表均仅依赖系统 / UCRT 运行库。构建脚本对每个可执行文件执行 **31,457,280 字节（30 MiB）**上限检查，打包流程也检查归档和安装包。

六个构建目标均已在 Windows 主机上验证，macOS arm64 和 Linux amd64 的测试程序也已交叉编译。仓库 CI 配置了 macOS、Linux 原生测试和 Linux 开窗检查，本机的像素对比覆盖 Windows。macOS/Linux 现已补齐零 CGO 桌面集成（多屏显示 ICC、壁纸枚举与设置、CUPS `lp` 打印、Apple Vision / `tesseract` OCR、`kqueue` / `inotify` 目录监听、Unix 套接字单实例、`.desktop` / `.app` 集成与可选 `libaicsiy_raw.{dylib,so}`）；D3D11 FP16 HDR 输出、WIC 解码与 `aicsiy-thumb.dll` 资源管理器缩略图扩展仍由 Windows 专属提供。

## 复测

在仓库根目录使用 PowerShell。`-p 1` 避免多个包互相争用 CPU。单独复测旋转时使用 `-bench 'BenchmarkRenderEdited5K/ungraded' -benchtime 750ms`，其余表项使用 350 ms。

```powershell
$env:CGO_ENABLED = '0'
go run ./scripts/patch_mygo.go
$tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload,aicsiy_precompiled_shaders'
go test -p 1 -modfile build/go.hdr.mod -tags $tags -run '^$' -bench . -benchmem -benchtime 350ms -count 5 ./internal/app ./internal/cache ./internal/decoder ./internal/editor ./internal/radiance ./internal/ui
go test -run '^$' -bench 'BenchmarkWICOrientDecode' -benchmem -benchtime 3x ./internal/decoder
go test -modfile build/go.hdr.mod -count 1 ./...
go test -modfile build/go.hdr.mod -tags "$tags,aicsiy_hdrtest" -count 1 ./...
go run -modfile build/go.hdr.mod -tags $tags ./scripts/gen_screenshots.go -out build/visual-check
```

重测旧版时，在 `91c0a04` 的独立检出目录中使用同一组基准文件（`playlist_test.go`、`palette_test.go`、`open_bench_test.go`、`export_test.go`、`perf_bench_test.go` 及其使用的 `ui/root_test.go` 帮助函数）。按该版本 `scripts/build.ps1` 的 `-gcflags` 列表编译测试程序，再在各包目录中交替运行两版。macOS 与 Linux 使用 `mygo_nowebview,mygo_noinspector,mygo_nodownload` 和标准 `go.mod`。重复构建及体积检查见[开发指南](DEVELOPMENT.zh-CN.md)。

---

[← 技术架构与开发指南](DEVELOPMENT.zh-CN.md) · [返回主页](../README.zh-CN.md) · [更新日志 →](../CHANGELOG.md)
