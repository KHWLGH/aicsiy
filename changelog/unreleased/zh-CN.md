# Unreleased

## 新增

- **云端占位图片缩略图预览与延迟加载提示**：Windows 下为 OneDrive / iCloud 等按需同步（Files On-Demand）的未下载云占位图片新增纯 Go（`CGO_ENABLED=0`）`IShellItemImageFactory` 独立 STA 缩略图回退通道，胶片条与图库网格可直接显示云端缩略图而不触发原图下载；主动切换查看触发原图下载后自动以本地高清缩略图覆盖升级并释放旧纹理，同时在单图舞台与双图对比（并排/卷帘）中为超过 200ms 的加载过渡叠加轻量非遮挡状态胶囊。
- **高速多核真 RAW 解码引擎（`aicsiy-raw.dll`）**：新增可选零 CGo 纯 Rust 伴随 DLL（基于 `rawler` + `rayon`），采用同源两级真 RAW 管线（半尺寸像素合并瞬开 + 150ms 防抖 Malvar-He-Cutler 5×5 全分辨率升级，共享完全一致的白平衡与色彩矩阵），避免内嵌 JPEG 色彩跳变，同时为 Windows WIC 回退路径融合 EXIF 方向旋转以减少全尺寸二次缓冲。
- **Windows 资源管理器缩略图扩展（`aicsiy-thumb.dll`）**：新增运行于 `dllhost.exe` 隔离进程的纯 Rust `IThumbnailProvider` COM 组件，仅接管 Windows 原生缺失缩略图的格式（`.psd`、`.exr`、`.dds`、`.tga`、`.qoi`、`.kra`、`.svg`，以及无系统/第三方解码器时的 `.jxl`），按扩展名安全写入 HKCU 且可在设置中随时启停，绝不覆盖已有第三方或系统处理器。
- **应用内缩略图加速与全格式兼容测试**：新增 PSD 1036 / EXR `preview` / KRA `preview.png` / DDS mip / 压缩包内嵌缩略图及静态 AVIF WIC 快速路径、图库 HiDPI 128/256/384px 自适应尺寸、LIFO 优先队列与视口外任务取消、失败占位警示图标，并补齐 37/37 全扩展名兼容测试样本、基准测试、模糊测试与 Linux `-race` CI。
