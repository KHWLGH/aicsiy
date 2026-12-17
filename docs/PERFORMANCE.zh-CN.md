[← aicsiy](../README.zh-CN.md) · [使用手册](GUIDE.zh-CN.md) · [开发指南](DEVELOPMENT.zh-CN.md) · **性能复测** · [更新日志](../CHANGELOG.md) | [English](PERFORMANCE.md)

# 桌面版性能与画质复测

[v1.1.2 vs v1.1.1 复测](#v112-vs-v111-内存与流畅度复测) · [打开、浏览与导出](#打开浏览与导出) · [七个工作区](#七个工作区) · [画质、体积与平台范围](#画质体积与平台范围) · [复测](#复测)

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
| Windows（`v1.1.2`，`a8a25a3`） | 17,946,112 *（17.11 MiB）* | — |
| Windows（`v1.1.1`，`be13b24`） | 17,785,856 *（16.96 MiB）* | — |
| Windows（`v1.1.0` 跨平台参考） | 17,199,616 | 15,087,616 |
| macOS（`v1.1.0` 跨平台参考） | 22,436,928 | 20,167,826 |
| Linux（`v1.1.0` 跨平台参考） | 21,627,107 | 19,267,811 |

Windows x64 从 `v1.1.1`（`16.96 MiB`）到 `v1.1.2`（`17.11 MiB`）仅增加 **+160,256 字节（+0.90%）**。构建脚本对每个可执行文件执行 **31,457,280 字节（30 MiB）**上限检查，打包流程也检查归档和安装包。

六个构建目标均已在 Windows 主机上验证，macOS arm64 和 Linux amd64 的测试程序也已交叉编译。仓库 CI 配置了 macOS、Linux 原生测试和 Linux 开窗检查，本机的像素对比覆盖 Windows。macOS/Linux 支持核心看图、编辑及导出，文件复制走系统剪贴板。D3D11 FP16 显示、WIC 全传感器 RAW 开发及部分桌面集成（打印、壁纸、系统文件关联等）目前由 Windows 提供。

## 复测

在仓库根目录使用 PowerShell。`-p 1` 避免多个包互相争用 CPU。单独复测旋转时使用 `-bench 'BenchmarkRenderEdited5K/ungraded' -benchtime 750ms`，其余表项使用 350 ms。

```powershell
$env:CGO_ENABLED = '0'
go run ./scripts/patch_mygo.go
$tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload,aicsiy_precompiled_shaders'
go test -p 1 -modfile build/go.hdr.mod -tags $tags -run '^$' -bench . -benchmem -benchtime 350ms -count 5 ./internal/app ./internal/cache ./internal/decoder ./internal/editor ./internal/ui
go test -run '^$' -bench 'BenchmarkWICOrientDecode' -benchmem -benchtime 3x ./internal/decoder
go test -modfile build/go.hdr.mod -count 1 ./...
go test -modfile build/go.hdr.mod -tags "$tags,aicsiy_hdrtest" -count 1 ./...
go run -modfile build/go.hdr.mod -tags $tags ./scripts/gen_screenshots.go -out build/visual-check
```

重测旧版时，在 `91c0a04` 的独立检出目录中使用同一组基准文件（`playlist_test.go`、`palette_test.go`、`open_bench_test.go`、`export_test.go`、`perf_bench_test.go` 及其使用的 `ui/root_test.go` 帮助函数）。按该版本 `scripts/build.ps1` 的 `-gcflags` 列表编译测试程序，再在各包目录中交替运行两版。macOS 与 Linux 使用 `mygo_nowebview,mygo_noinspector,mygo_nodownload` 和标准 `go.mod`。重复构建及体积检查见[开发指南](DEVELOPMENT.zh-CN.md)。

---

[← 技术架构与开发指南](DEVELOPMENT.zh-CN.md) · [返回主页](../README.zh-CN.md) · [更新日志 →](../CHANGELOG.md)
