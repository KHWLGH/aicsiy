<p align="center">
  <img src="resources/icon.png" width="84" alt="aicsiy 图标" />
</p>

<h1 align="center">aicsiy</h1>

<p align="center">
  <strong>All I Can See Is You</strong> · <code>/ˈaɪ.siː/</code><br />
  眼里只有画面本身的纯 Go 原生 GPU 暗房看图与 120Hz 轻量快编工作台
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-纯%20Go%20(CGO__ENABLED%3D0)-00ADD8?style=flat-square&logo=go&logoColor=white" alt="纯 Go" />
  <img src="https://img.shields.io/badge/GPU-Direct3D%2011%20%7C%20Metal%20%7C%20OpenGL-1E293B?style=flat-square" alt="原生 GPU" />
  <img src="https://img.shields.io/badge/格式支持-28%20种原生%20%C2%B7%209%20种%20RAW%20%C2%B7%20HDR-0EA5E9?style=flat-square" alt="格式支持" />
  <img src="https://img.shields.io/badge/版本-v0.1.0--dev-334155?style=flat-square" alt="版本" />
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong> · <a href="CHANGELOG.md">更新日志 / Changelog</a>
</p>

---

灵感源自 r-906 的歌曲 *《あなたしか見えないの》(All I Can See Is You)*，**aicsiy** 专注于零遮挡的纯粹看图体验与同窗 120Hz 轻量修图。基于 [`egoist/mygo`](https://github.com/egoist/mygo) 与自定义 Kage GPU 着色器构建，全程 `CGO_ENABLED=0` 零 C/C++ 依赖，编译为单一约 **17.5 MB** 可执行文件，开箱即享 **Windows 11 原生暗色亚克力**、**液态玻璃折射**、**全尺寸相机 RAW** 与 **原生 FP16 HDR** 直显。

---

## 核心能力一览

| 模块 | 能力特性 |
| :--- | :--- |
| **暗房与液态玻璃** | 三种暗房底色（`暗色亚克力`、`氛围流光` 照片环境光晕 + 静态丝绸欢迎页、`暗房柔灰`），GPU 液态玻璃（`透明` / `磨砂`、连续着色浓度、`减弱透明度`、`增强对比度`），纯画布模式（`Tab`），iOS 相机风格极简缩放拨尺，以及真多实例并发窗口（`Ctrl+N`）。 |
| **28 格式 · RAW · HDR** | 纯 Go（`CGO_ENABLED=0`）原生覆盖 AVIF / HEIC / JXL / OpenEXR / SVG 等 28 种格式与 9 种相机 RAW；RAW `<10ms` 秒开预览并原地无缝升级为全尺寸传感器显影原图；Windows 原生 FP16 scRGB HDR 直显与 16 位 BT.2020/PQ PNG 导出。 |
| **120Hz 轻量快编（`E`）** | 画面中线对齐的液态玻璃弧形校直拨盘、水平校准标尺、3D 透视矫正、多比例裁剪与翻转；14 项实时 GPU 光影色彩滑块、RGB/亮度样条曲线、6 色域 HSL、7 款可调强度胶片预设、配方复制粘贴、过曝/欠曝警示（`J`）、分屏卷帘与按住 `\` 瞬时对比原图。 |
| **11 工具标注（`A`）** | 独立可缩放标注工作区：选择/漫游、箭头、直线、矩形、椭圆、画笔、荧光笔、序号、中英文双向别名可搜索系统字体文字、3 形状 × 3 样式马赛克、120Hz 跟手自动隐藏双模式橡皮擦、连续笔刷/橡皮尺寸滑块及拖拽排序图层。 |
| **专业检查器（`I`）** | 128-bin 实时柱状光色直方图（调色时 120Hz 联动）、Oklab K-Means++ 5 色主色卡，以及单击即可复制的 3×2 Bento 规格卡片与完整相机 EXIF（镜头、曝光、等效焦距、白平衡、测光、GPS、显存估算）。 |

---

## 支持格式（28 种原生 · 零 CGO）

| 分类 | 格式列表 | 说明 |
| :--- | :--- | :--- |
| **常规光栅** | `JPEG`, `PNG`, `WebP`, `BMP`, `TIFF`, `ICO` | Windows 下对 8-bit SDR 的 `JPEG / PNG / TIFF / WebP` 走原生 WIC SIMD 分带加速，自动无缝回退纯 Go。 |
| **动图与矢量** | `GIF`, `APNG`, `动图 WebP`, `SVG` | 硬件加速流畅播放；SVG 支持按缩放倍率动态瓦片光栅化，任意放大皆锐利。 |
| **次世代与专业** | `AVIF`, `HEIC`, `HEIF`, `JPEG XL (JXL)`, `OpenEXR`, `JPEG XR (JXR)`, `DDS`, `TGA`, `QOI`, `Krita (KRA)` | 8-bit SDR `HEIC / JXR` 支持 WIC 硬件/SIMD 加速；10/12-bit、序列与 HDR 自动走纯 Go `gav1d` / `h265` / `jxl`。 |
| **原生 HDR** | 线性 `EXR`、CICP `PQ / HLG`（`PNG / HEIC / AVIF / JXL`）、ISO 21496-1 `Gain-Map AVIF` | Windows 开启 HDR 后由 GPU 着色器在 FP16 scRGB 交换链直出；SDR 屏幕自动平滑色调映射。 |
| **相机 RAW（9）** | `CR2`, `CR3`, `NEF`, `ARW`, `DNG`, `RAF`, `ORF`, `RW2`, `PEF` | `<10ms` 瞬时呈现机内预览，后台通过 Windows 原生 `Microsoft Raw Image Decoder` / WIC 就地升级为全尺寸原图。 |

---

## 纯 Go 极速性能架构

为了在纯 Go 架构下尽可能做到冷启动与切图“无感”：

- **零首帧卡顿冷启动**：启动瞬间并发预编译首帧着色器（液态玻璃胶囊 + `grade.kage`）并命中 `.dxbc` 磁盘缓存；常规 SDR 照片在 Shader 预热前直走 0ms 硬件纹理通道，绝不阻塞首帧呈现。
- **万图文件夹 0.05ms 秒开**：双击大目录内的照片时立即开解目标图片，同目录扫描与自然排序在后台异步水合（`OpenPathsFast`）。
- **常驻 WIC 线程池 + L3 分带流式解码**：复用锁定 OS 线程的 `IWICImagingFactory` 与 `sync.Pool` 256 行条带缓冲，配合消除边界检查的 `uint32` 并行解包——5K JPEG（`5278×3519`）完整解码约 **48ms**（较 Go 标准库快 **3.1×**），缩略图仅 **~1ms**。
- **方向动量预取与零白屏切图**：按浏览方向动态非对称预取 `[0, +1, +2, -1, +3, +4, -2]`；后台预建 Fit 级 Mipmap 至 `≤1280px` 使主线程 `DisplayBitmap` 耗时 `0ms`；切图瞬间优先用缓存缩略图 0ms 过渡，`<90ms` 冷解码静默不闪 Loading 转圈。
- **120Hz 实时调色与导出加速**：`GradeEvaluator` 将配方常量与 `Exp2`/色温矩阵外提到像素循环外，拖拽滑块时 128-bin 实时直方图仅需 **~0.5ms**。

---

## 常用快捷键

所有快捷键均可在 **「设置 → 快捷键」（`Ctrl+,`）** 中查看与自定义。

| 分类 | 快捷键 | 功能说明 |
| :--- | :--- | :--- |
| **导航与缩放** | `←` / `→`、`PgUp` / `PgDn`、`Home` / `End` | 上一张 / 下一张 / 首张 / 末张（保留每张图的编辑会话） |
| | 滚轮 / 双指捏合 / 双击画布 | 光标锚点无级缩放 / 切换「适应窗口 ↔ 1:1」 |
| | `0` / `1` / `+` / `-` / `Z` | 适应窗口 / 1:1 原尺寸 / 放大与缩小 / 像素锐利放大 |
| **视图与窗口** | `Tab` / `F11` / `P` | 纯画布模式 / 全屏模式 / 窗口始终置顶 |
| | `I` / `T` / `B` | 切换右侧检查器 / 底部胶片条 / 循环切换暗房底色 |
| | `Ctrl+N` / `Ctrl+W` / `Ctrl+K` / `Ctrl+,` | 新建独立窗口 / 关闭窗口 / 命令面板 / 设置中心 |
| **快编与标注** | `E` / `C` / `A` / `Esc` | 进入或退出快编 / 裁剪页 / 独立标注工作区 / 逐级返回 |
| | `R` / `Shift+R` / `X` / `O` | 顺时针 / 逆时针旋转 90° / 交换裁剪比例 / 切换构图网格 |
| | 按住 `\` / `J` / `[` `]` | 瞬时对比原图 / 高光阴影溢出警示 / 调节笔刷与橡皮大小 |
| | `Ctrl+Shift+C` / `Ctrl+Shift+V` | 复制 / 粘贴调色配方到其他图片 |
| **文件与剪贴板** | `Ctrl+O` / `Ctrl+Shift+O` / `Ctrl+V` | 打开图片 / 在新窗口打开 / 粘贴剪贴板图片或文件 |
| | `Ctrl+C` / `Ctrl+S` / `Ctrl+Shift+S` | 复制合成图 / 保存（或另存为）/ 原子覆盖原图 |
| | `Ctrl+Z` / `Ctrl+Y` / `Delete` | 撤销 / 重做 / 删除选中标注（看图模式下移至回收站） |

---

## 构建与测试

### 环境要求
- **Go 1.24+**（全程 `CGO_ENABLED=0`，无需 GCC / MinGW / MSVC / CMake）
- 推荐 **Windows 10/11** 以获得完整 D3D11 暗色亚克力、WIC RAW/HEIC/JXR 加速与原生 FP16 HDR 体验

```powershell
# 1. Windows 纯 Go 完整版构建（自动将 patches/mygo-hdr.patch 应用至系统缓存，开启原生 HDR）
powershell -ExecutionPolicy Bypass -File scripts/build.ps1

# 2. 运行全量测试套件（覆盖所有核心包、无头 UI 测试、28 格式兼容性与导出一致性）
$env:CGO_ENABLED = "0"
go test -modfile build/go.hdr.mod -count=1 ./...
go test -modfile build/go.hdr.mod -tags aicsiy_hdrtest ./internal/editor
```

```bash
# 标准零补丁直编（无需执行 build.ps1，开箱即用）
CGO_ENABLED=0 go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o build/aicsiy.exe ./cmd/aicsiy

# 跨平台编译（macOS / Linux，纯 Go）
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-darwin-arm64 ./cmd/aicsiy
GOOS=linux  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags "mygo_noinspector,mygo_nodownload" -ldflags="-s -w" -o build/aicsiy-linux-amd64  ./cmd/aicsiy

# 可选：重新生成多尺寸 icon.ico 与 Windows PE .syso 资源
go run scripts/genicon.go
```

---

## 目录结构

```text
aicsiy/
├── cmd/aicsiy/          # 程序入口、窗口生命周期、CLI 极速启动与 Windows JumpList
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
└── scripts/             # 纯 Go 补丁脚本、Windows 构建脚本与图标生成工具
```

---

## 致谢

- 底层原生 GPU UI 驱动：[`egoist/mygo`](https://github.com/egoist/mygo)
- 命名灵感：r-906 — *《あなたしか見えないの》(All I Can See Is You)*
