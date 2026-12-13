[English](en-US.md) | **简体中文**

# 1.0.0 - 2026-12-13

aicsiy 首个正式发布版本——基于纯 Go（`CGO_ENABLED=0`）打造的零遮挡原生 GPU 暗房看图与 120Hz 轻量快编工作台，零 C/C++ 运行时依赖，Windows x64 单文件主程序约 16.85 MiB（[使用手册](../../docs/GUIDE.zh-CN.md)）。

## 新增

### 暗房工作室界面与看图体验

- **统一暗房工作室与 Fluent 2 亚克力视觉**：采用对称 40px 停靠顶/底栏、数学居中工作区标签（`图库 | 看图 | 快编`）、极简无框空画布、全窗灯箱图库、三段式桌面确认弹窗以及全窗六栏设置中心（通用 / 外观 / 看图 / 导出 / 快捷键 / 关于），支持跟随系统与自定义强调色、简体中文与英文实时切换，以及 `减弱透明度` 与 `增强对比度` 无障碍选项。
- **三种暗房背景与单 Pass GPU 亚克力**：提供 `系统云母`（Windows 11 DWM Mica / macOS Vibrancy）、随照片主色流动的 Oklab `氛围流光` 与无色偏 `暗房柔灰`；浮层、胶片条与弹出菜单采用单 Pass GPU `fluentAcrylic` 着色器渲染，并支持静止自动隐藏工具栏（指针静止 `2.2s` / 移出 `0.6s` 自动淡隐，不改变画布尺寸）。
- **零遮挡纯画布与阅读控制**：支持全幅无边纯画布模式（`Tab`，悬停浮现 `<` / `>` 与窗口按钮）、`F11` 全屏与 `Esc` 退出、长图适应宽度（`2`）、小图保持 100% 不放大、切图锁定缩放与位置（`L`）、浅/深透明背景棋盘格（`Shift+G`）、窗口始终置顶、幻灯片放映、鼠标侧键与触控板横向双指滑切图，以及 52 项可自定义快捷键（[快捷键与手势](../../docs/GUIDE.zh-CN.md#快捷键与手势)）。

### 37 种图像格式、原生 FP16 HDR 与色彩管理

- **37 种扩展名零 C/C++ 依赖解码**：覆盖常规光栅（PNG / APNG / JPEG / WebP / GIF / BMP / DIB / TIFF / ICO / CUR）、异步瓦片矢量 SVG、次世代格式（AVIF / HEIC / HEIF / JPEG XL）、专业格式（Photoshop PSD / OpenEXR / DDS / TGA / QOI / Krita KRA / JPEG XR）与 9 大品牌相机 RAW（DNG / CR2 / CR3 / NEF / ARW / RAF / ORF / RW2 / PEF）；支持 O(1) 内存流式动图 WebP、像素炸弹上限防护与零拷贝多页 TIFF 异步翻页（[支持格式与 HDR](../../docs/GUIDE.zh-CN.md#支持格式与-hdr)）。
- **相机 RAW 渐进式显影**：Windows 下打开相机 RAW 瞬时展示内嵌高清预览，后台通过原生 WIC / Microsoft Raw Image Decoder 就地升级为全尺寸传感器显影原图；macOS 与 Linux 自动回退内嵌高精度预览。
- **原生 FP16 HDR 直显与多屏 ICC 色彩管理**：Windows 下通过精简补丁驱动 Direct3D 11 FP16 scRGB 交换链，GPU 直解线性 OpenEXR、CICP PQ/HLG（PNG / HEIC / AVIF / JXL）与 ISO 21496-1 Gain-Map AVIF，支持多显示器 HDR/SDR 动态切换、按屏实时加载 Windows ICC 配置文件、SDR CICP Display P3 / BT.2020 转换，以及无硬件加速环境下的 CPU 调色预览回退。

### 只读压缩包浏览

- **内置与扩展归档支持**：无需外部依赖即可直接翻阅 ZIP / CBZ 与 TAR / TAR.GZ (`.tgz`) / TAR.BZ2 (`.tbz2`)；安装 7-Zip 或 NanaZip 后自动扩展支持 7z / CB7、RAR / CBR、TAR.XZ / TAR.ZST 与加密压缩包（[压缩包浏览](../../docs/GUIDE.zh-CN.md#压缩包浏览)）。
- **章节排序、取消与加密隔离**：目录加载全程异步，支持 `Esc` 取消与 `F5` 刷新（保留当前会话已解锁密码）；多子目录条目按自然章节顺序排列，Windows 下严格区分仅大小写不同的包内条目；加密固实包使用 AES-256-GCM 临时缓存并在退出时自动清理加密包临时打印文件，压缩包内编辑结果安全另存至包外。

### 120Hz 快编、构图裁剪、11 工具标注与专业检查器

- **同窗 120Hz 轻量快编（`E`）**：聚焦单图当前帧/页编辑，提供 14 项实时 GPU 光影/色彩/细节滑块、RGB / 亮度单调三次样条曲线、6 色域 HSL 混色器、7 款可调强度胶片预设、跨图配方复制粘贴（`Ctrl+Shift+C/V`）、过曝/欠曝警示（`J`）、分屏卷帘与按住 `\` 瞬时对比原图。
- **构图裁剪与几何矫正（`C`）**：无边框 3D 圆柱旋转校直刻度轮、水平校准标尺、3D 透视矫正、90° 无损/栅格旋转与翻转、常用画幅预设及纳入撤销栈的输出尺寸调整。
- **独立 11 工具标注工作区（`A`）**：涵盖选择/漫游、箭头、直线、矩形、椭圆、画笔、荧光笔、序号、多行内联文本（支持中英文可搜索系统字体选择器）、3 形状 × 3 样式马赛克（含场景线性 HDR 马赛克）、120Hz 双模式橡皮擦、HSV/Hex 取色器与可拖拽排序图层面板。
- **专业图像检查器（`I`）**：128-bin 实时光色直方图（RGB / Luma / R / G / B 通道与暗/中/亮部统计）、Oklab K-Means++ 5 色主调色卡与可一键复制的规格及 EXIF / GPS / IPTC / XMP 元数据卡片。
- **安全保存与 11 种导出格式**：保存弹窗将「另存为...」置为主操作，对只读格式、动图、多页图、HDR、剪贴板临时图与压缩包条目启用原地覆盖保护；支持单次 EXIF/GPS 隐私剥离、原子临时文件写盘与退出前等待保存落盘，导出覆盖 PNG、JPEG、无损 `VP8L` WebP、16 位 BT.2020/PQ HDR PNG、AVIF、HEIC、TIFF、BMP、ICO、TGA、QOI 与小尺寸 SVG 清晰放大输出。

### 性能架构与桌面集成

- **预编译着色器与有界显存缓存**：内嵌 5 套预编译 Kage 着色器（`present`、`hdr_present`、`grade`、`fluentAcrylic`、`alphaGrid`）与压缩 HLSL / D3D11 字节码；搭配 `960 MiB` `RingCache`（`GOGC=200`、`GOMEMLIMIT=1.5GiB`）、方向非对称预取 `[+1..+4, -1..-2]`、320 槽位真 LRU 缩略图库、常驻 WIC COM 256 行解码池、`OpenPathsFast` 万图目录秒开与 OneDrive 云端占位符防误触发保护（[技术架构与开发指南](../../docs/DEVELOPMENT.zh-CN.md)）。
- **日常桌面工作流**：提供与 Windows 资源管理器一致的 `StrCmpLogicalW` 中文拼音排序、顶栏文件名原生 OLE 拖出（附缩略图预览）、`F2` 重命名、回收站与 `Shift+Delete` 永久删除确认及目录监听防抖、多实例窗口（`Ctrl+N`）与按会话隔离的命名管道 IPC（支持大载荷批量打开合并）、系统打印/设壁纸（HDR/CMYK 自动转 8-bit sRGB）、Windows JumpList、多实例存活 PID 隔离崩溃日志，以及「设置 → 关于」手动检查更新（零后台遥测）。

### 便携模式、分发与工程验证

- **真便携隔离模式**：在 `aicsiy.exe` 同目录放置 `portable.txt` 后，`settings.json`、`ShaderCache/` DXBC 着色器缓存与 `logs/` 崩溃日志全部就近隔离保存，零写入 `%APPDATA%` / `%LOCALAPPDATA%`。
- **多平台分发与许可证**：采用 MIT 许可证（[LICENSE](../../LICENSE)），随包附带 `THIRD-PARTY-NOTICES.txt` 与 `SHA256SUMS.txt`；提供 Windows x64 Inno Setup 7.1.1 安装包（原生深浅色向导、支持 `/CURRENTUSER` 与 `/ALLUSERS` 及 37 项 `HKCU`/`HKLM` 文件关联）、Windows x64 / arm64 便携 ZIP、实验性 Linux / macOS `tar.gz` 归档及多文件 Winget 清单。
- **跨平台自动化验证**：GitHub Actions 覆盖 Windows（默认/预编译着色器与 HDR 测试、静默安装/升级/文件关联/卸载回归）、Linux（`xvfb` 测试与实窗打开样本图验证）及 macOS 构建测试。
