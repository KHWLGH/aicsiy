[← aicsiy](../README.zh-CN.md) · [使用手册](GUIDE.zh-CN.md) · [开发指南](DEVELOPMENT.zh-CN.md) · **性能复测** · [English](PERFORMANCE.md)

# 桌面版性能与画质复测

基线为 `91c0a04` 的 Windows 发布配置。两版在同一台 Core Ultra 9 285H 上使用 Go 1.27.4、`CGO_ENABLED=0`、16 个 Go 逻辑处理器、相同的测试输入与着色器。逐包串行运行，两版交替先后顺序，各测五次。下表为中位数，分配量来自 Go 的 `-benchmem`。耗时接近的项目应结合机器负载看待。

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
| Windows | 17,199,616 | 15,087,616 |
| macOS | 22,436,928 | 20,167,826 |
| Linux | 21,627,107 | 19,267,811 |

Windows x64 基线为 15,836,160 字节。恢复标准内联后，可执行文件增加 1.30 MiB。构建脚本对每个可执行文件执行 **31,457,280 字节**上限检查，打包流程也检查归档和安装包。

六个构建目标均已在 Windows 主机上验证，macOS arm64 和 Linux amd64 的测试程序也已交叉编译。仓库 CI 配置了 macOS、Linux 原生测试和 Linux 开窗检查，本机的像素对比覆盖 Windows。macOS/Linux 支持核心看图、编辑及导出，文件复制走系统剪贴板。D3D11 FP16 显示、WIC 全传感器 RAW 开发及部分桌面集成（打印、壁纸、系统文件关联等）目前由 Windows 提供。

## 复测

在仓库根目录使用 PowerShell。`-p 1` 避免多个包互相争用 CPU。单独复测旋转时使用 `-bench 'BenchmarkRenderEdited5K/ungraded' -benchtime 750ms`，其余表项使用 350 ms。

```powershell
$env:CGO_ENABLED = '0'
go run ./scripts/patch_mygo.go
$tags = 'mygo_nowebview,mygo_noinspector,mygo_nodownload,aicsiy_precompiled_shaders'
go test -p 1 -modfile build/go.hdr.mod -tags $tags -run '^$' -bench . -benchmem -benchtime 350ms -count 5 ./internal/app ./internal/cache ./internal/decoder ./internal/editor ./internal/ui
go test -modfile build/go.hdr.mod -count 1 ./...
go test -modfile build/go.hdr.mod -tags "$tags,aicsiy_hdrtest" -count 1 ./...
go run -modfile build/go.hdr.mod -tags $tags ./scripts/gen_screenshots.go -out build/visual-check
```

重测旧版时，在 `91c0a04` 的独立检出目录中使用同一组基准文件（`playlist_test.go`、`palette_test.go`、`open_bench_test.go`、`export_test.go`、`perf_bench_test.go` 及其使用的 `ui/root_test.go` 帮助函数）。按该版本 `scripts/build.ps1` 的 `-gcflags` 列表编译测试程序，再在各包目录中交替运行两版。macOS 与 Linux 使用 `mygo_nowebview,mygo_noinspector,mygo_nodownload` 和标准 `go.mod`。重复构建及体积检查见[开发指南](DEVELOPMENT.zh-CN.md)。
