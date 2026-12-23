[English](en-US.md) | **简体中文**

# 1.2.0 - 2026-12-23

本版本带来可选纯 Rust 伴随动态库（**多核真 RAW 引擎 `aicsiy-raw.dll` ABI v3** 与 **Windows 资源管理器缩略图扩展 `aicsiy-thumb.dll`**）、**云端占位图片缩略图预览**、全面的 **ICC / RAW / 线性光显色准确性升级**、**37/37 全扩展名兼容测试套件**，以及看图、缩略图、调色、导出与体积的深度优化（详见[使用手册](../../docs/GUIDE.zh-CN.md)与[性能与画质复测](../../docs/PERFORMANCE.zh-CN.md)）。

## 新增

- **高速多核真 RAW 解码引擎（`aicsiy-raw.dll`，ABI v3）**：可选零 CGo 纯 Rust 伴随 DLL，由 `syscall` 动态加载（主程序 `aicsiy.exe` 始终保持严格 `CGO_ENABLED=0`）。采用同源两级真 RAW 管线（半尺寸像素合并瞬开 + 150ms 防抖 Malvar-He-Cutler 5×5 全分辨率升级，共享同一白平衡与色彩矩阵），彻底消除内嵌 JPEG 色彩跳变；支持 OS mmap 直写 Go 像素缓冲、运行时 `AVX2+FMA` 分发、Rayon 并行 Fujifilm SuperCCD 45° 旋转、完整 DNG 校准标签（`CalibrationIlluminant1/2`、`ColorMatrix1/2`、`CameraCalibration1/2`、`ForwardMatrix1/2`、`AnalogBalance`、`BaselineExposure`）与 McCamy CCT 双光源 `1/T` 迭代插值及 Bradford `D50→D65`、直出 **Display P3 (RAW)** 广色域以及真 **16 位 `*image.NRGBA64`** 导出源解码。
- **Windows 资源管理器缩略图扩展（`aicsiy-thumb.dll`）**：运行于 `dllhost.exe` 隔离进程的纯 Rust `IThumbnailProvider` COM 组件，仅接管 Windows 原生缺失缩略图的格式（`.psd`、`.exr`、`.dds`、`.tga`、`.qoi`、`.kra`、`.svg`，以及无系统/第三方解码器时的 `.jxl`），支持在设置中心与安装包按扩展名安全写入 HKCU 且绝不覆盖已有处理器；同时为 `.apng` / `.dib` 零代码启用系统原生 `PhotoThumbnailProvider` 并补齐 `PerceivedType="image"`。
- **云端占位图片缩略图预览与延迟加载提示**：Windows 下为 OneDrive / iCloud 按需同步（Files On-Demand）未下载占位文件新增纯 Go `IShellItemImageFactory` STA 缩略图回退通道（不触发原图下载），主动查看触发下载后自动升级为本地高清缩略图并释放旧纹理；单图舞台与双图对比在超过 200ms 的加载过渡时叠加轻量非遮挡状态胶囊。
- **全格式兼容测试集与 CI 护栏**：补齐 37/37 全扩展名轻量兼容样本（`testdata/compat/`）、`BenchmarkRAWDevelop` 与 `BenchmarkDecodeThumbnail` 基准测试、原生 `Fuzz*` 模糊测试及 Linux `-race` CI 任务。

## 变更

- **ICC 准确度、ISO 18619 黑点补偿与元数据回退**：收紧 `checkIsSRGBProfile` 与恒等判定容差以保留细微显示器校色与抬升黑位；升级 16 位矩阵 `InFine`/`InCoarse` TRC、33³ `uint16` 3D LUT + Sakamoto 四面体插值、`float64` 4D CMYK CLUT、1024 项 `parseCurveSequence`、ISO 18619 黑点补偿（`bkpt` 与暗中性 `A2B0` 探针），并新增 PNG `gAMA`/`cHRM` 与 JPEG EXIF `ColorSpace=0xFFFF + InteropIndex="R03"` Adobe RGB 回退。
- **线性光 Mipmap 与 GPU 下采样**：CPU `halveSharpRGBAWithMode` 升级为精确可分离 14 位线性光 6-tap Lanczos-3（不透明与透明预乘通道能量守恒）；`present.kage` 与 `grade.kage`（仅 `HDRInput < 0.5`）改为感知空间 Catmull-Rom 9-tap 上采样 + 线性光 Lanczos-16 下采样（感知 sRGB 软膝抗振铃）。
- **应用内缩略图加速**：新增 PSD 1036 / EXR `preview` / KRA `preview.png` / DDS mip / 压缩包内嵌缩略图及静态 AVIF WIC 快速路径、图库 HiDPI 128/256/384px 自适应尺寸、LIFO 优先队列与视口外任务取消，以及失败占位警示图标。

## 修复

- **12 位 RAW 明显偏暗问题**：修复上游 `rawler 0.8.0` 将 14 位 `WhiteLevel` 误用于 12 位佳能 EOS 1000D `.cr2` 与索尼 DSLR-A200 `.arw` 的错配缺陷，并引入受限曝光余量归一化（`p99 → 0.90`，上限 `2.60×`）与 C1 连续双曲高光肩部（`0.72` 膝点），实现 `0.0%` 高光硬裁切。
- **正确性与并发竞态修复**：修复 `NRGBA64` 预览溢出与 `+Inf` 防护、`ApplyCMYKICC` / `ConvertImageToSRGB` 非零 `Bounds().Min` 子图偏移、`halveLinearFloat` 半透明包络初始化、`StreamingWebPDecoder.FrameImageAt` 环形缓冲覆写竞态、TIFF tag 274 `LONG`/`SHORT` 解析、`ThumbStore` HiDPI 取消与 UI 线程 `DrainDisposed` 位图释放、`MetaStore` 取消重开锁死、`RingCache` `upgradeFitProxy` 竞态与 `RenameReady` 键同步、双图对比直方图焦点槽追踪、广色域 PNG 打印色彩保留，以及安全卸载缩略图扩展时保留同级注册表值。

## 性能与维护

- **RAW 与缩略图提速**：全传感器 RAW 显影较 Windows WIC **提速 3.0×–10.1×**（`47–172 ms`，含 14 位线性光 Mipmap；富士 S5200 `.raf` 较首版 Rust 提速 **3.8×**）；EXR / DDS 缩略图提速 **9.8× / 6.6×**（分配骤降 **-99%**），JPG `3.0×`、AVIF `2.3×`、KRA `2.1×`。
- **调色、导出、UI 与 DLL 瘦身**：5K 完整调色导出提速 **4.0×**（`59.2 → 14.5 ms`），剪贴板 PNG 编码提速 **7.1×**（`55.4 → 7.5 ms`），不透明底色处理提速 **8.4×**，检查器色卡分配降 **-99.9%**，设置页帧耗时降 **20×**（分配 **-95.5%**），其余工作区分配降 **-32% ~ -80%**；伴随 DLL 启用冷依赖 `opt-level="z"` 与 `--gc-sections --icf=all`（`aicsiy-thumb.dll` 减重 **-17.4%** 至 `3.69 MiB`，`aicsiy-raw.dll` 升级 ABI v3 后仍仅 `5.73 MiB`）。
