[English](en-US.md) | **简体中文**

# 1.3.0 - 2026-12-26

本版本围绕 **原生画质与色彩引擎**、**双图对比与轻量图库/批处理工作流**、**120Hz 快编与 12 工具标注**、**桌面日用效率** 以及 **安全加固与底层性能** 进行了全面升级（详见[使用手册](../../docs/GUIDE.zh-CN.md)与[技术架构与开发指南](../../docs/DEVELOPMENT.zh-CN.md)）。

## 新增

- **双图对比升级（4 种布局与独立快捷键）**：在原有左右并排与卷帘叠图基础上，新增 **上下并排** 与 **像素差异热力图**（`Shift+D`，由新增预编译 GPU 着色器 `compareDiff` 零额外显存实时计算 `|A - B| × 4`）；新增 `ScopeCompare` 专属快捷键 `Q`（切焦点）、`X`（交换 A/B）、`W`（切布局）、`K`（切换同步缩放）与 `Shift+D`（差异热力图）。
- **图库精简重构与多选批处理**：
  - **单行顶栏与双下拉面板**：取消原双行图库工具栏，改为 40px 单行顶栏（左侧搜索框 + 数量，右侧精简为 `筛选 ▾`（类型筛选/缩略图大小/全选）与 `排序 ▾`（6 种排序含`拍摄时间`/`随机乱序`/重新打乱及升降序））；移除遮挡文件名的卡片悬浮提示。
  - **筛选语法**：可与文件名搜索混用：`ext:cr3`、`ext:jpg,png`、`-ext:gif`、`type:raw`、`>4k`、`<1080p`、`w>2000`、`h>1000`。
  - **多选批处理**：图库多选模式支持 **批量重命名**（`{name}` / `{n}` / `{n:03}` / `{date}` 模板、起始序号与实时预览）、**批量转码导出**（格式、品质、目标目录与剥离隐私元数据）、**批量移至回收站** 以及双图直达 **双图对比**。
  - **移除重型冗余功能**：精简掉会话挑片（精选/淘汰/0–5 星级）、快捷分类归档（`M` / 1–9 目录）与 2×2 四图对比，保持软件轻量纯粹。
- **快编调色、自定义预设、`.cube` 3D LUT、点修与 12 工具标注**：
  - **调色与修图**：GPU 调色管线升级为 **8 色域 HSL**（补齐`紫`、`品红`）与 **16 项滑块**（新增`降噪`与`胶片颗粒`），支持点击滑块数值直接键入精确数字；新增 **自定义预设**（保存/重命名/删除/导入导出 `presets/*.json`，带 96×64 实时缩略图）、**`.cube` 3D LUT** 加载与强度调节、无损 **瑕疵点修画笔**（滚轮调半径）、**智能去白边（Smart Trim）** 以及面向像素画的 **邻近插值缩放**。
  - **导出相框、水印与体积预估**：保存弹窗支持实时估算导出体积、单次格式/品质覆写、3 种 **EXIF 暗房/白边/极简相框**（自动排版相机与曝光参数）以及四角可调透明度 **文字水印**。
  - **12 工具标注工作区（`A`）**：新增 **聚光灯（`G`）** 标注工具（圆角矩形 / 椭圆 + 周边暗化强度）、全部 **12 项 `ScopeAnnotate` 工具单键快捷键**、文字左/中/右对齐、序号自定义起始值、`Ctrl+D` 复制选中标注与方向键 `1px` / `Shift+方向键` `5px` 精细微调。
- **看图阅读、像素分析与桌面工具**：
  - **拆分重构的取色器与像素标尺（`Shift+I`）**：顶部居中胶囊拆分为两个独立工具——**取色器**（`11×11` 放大镜、精简两行色值卡、可点击 `HEX | RGB | HSL`、方向键 1px/10px 微调、`Enter`/点击复制）与**像素标尺**（无大放大镜遮挡、`Shift` 0°/45°/90° 吸附、端点拖拽、点击徽章复制、`清除`/`Backspace`/`Delete`）。两者均支持空格/中键拖动平移、滚轮缩放与右键退出。
  - **双页漫画阅读模式（`3`）**：支持单页、双页（从左到右）与日漫双页（从右到左），跨页宽图自动单页居中显示并支持视口头部留白。
  - **原生 WinRT OCR 与纯 Go 二维码识别**：Windows 10/11 下零 CGO 调用原生 `Windows.Media.Ocr.OcrEngine` 识别图中文字，并内置纯 Go 二维码解码器（支持 Version 1–10、任意旋转/透视与反色码，支持复制文本与一键打开链接）。
  - **检查器与隐私元数据增强**：新增 **基础 EXIF 无损编辑弹窗**（原地无损编辑 JPEG / PNG / WebP / TIFF 的拍摄时间、描述、作者与版权）、**RGB 分量波（Parade）** 与直方图悬停灰阶读数、独立暗部/高光溢出提示、**GPS 拍摄海拔与在线地图跳转**（OpenStreetMap / Google Maps / 高德地图）、一键「剥离隐私元数据另存为…」、最近打开列表、动图 `0.25x–2.0x` 倍速与拆帧导出 PNG 序列，以及幻灯片随机播放与自动进入纯画布。
- **HDR / 专业编解码与多平台扩展**：
  - **UltraHDR JPEG 与 Apple HDR HEIC**：完整解析 ISO/IEC 21496-1 APP2、Google UltraHDR v1 XMP（`hdrgm:*`）与 Apple HDR Gain-Map（`urn:com:apple:photo:2020:aux:hdrgainmap`），结合显示器真实 HDR 余量（`DisplayHeadroom`）在 FP16 交换链中动态融合。
  - **OpenEXR / PSD / BigTIFF**：OpenEXR 新增纯 Go **PIZ**、**B44 / B44A** 与 **DWAA / DWAB** 解压；PSD/PSB 支持 32 位浮点 HDR、白底预乘反去底、无「最大兼容性」合层时通过 `Lr16` 与可见图层合成回退；TIFF 新增 64 位 **BigTIFF（`0x002B`）** 多页与 EXIF/ICC 解析。
  - **RAW ABI v4 与跨平台 `purego` 加速**：`aicsiy-raw.dll` 升级至 **ABI v4**（可复用句柄、原子取消令牌、L2 分块 AVX2 **RCD** 去马赛克、富士 **X-Trans Markesteijn** 1-pass/3-pass 与 6×6 半尺寸超像素、DNG `OpcodeList2` GainMap 暗角矫正、`ProfileHueSatMapData1/2` 双光源查找表、`ProfileToneCurve`、Adobe RGB 输出色域及可选禁用自动提亮/5×5 YCbCr 色度降噪）；macOS / Linux 新增零 CGO `purego` 动态加载 `libaicsiy_raw.{dylib,so}`。
  - **纯 Go 有损 WebP 与全能 HDR 导出**：内置纯 Go 有损 **VP8** 编码器（品质 `<100` 走 VP8，品质 `100` 或无损模式走 **VP8L**）；新增 10-bit BT.2020/PQ HDR **HEIC** / **AVIF**、无损 BT.2100/PQ **JXL** 与 `cLLI`/`mDCV` 亮度元数据保留，以及 16→8 位导出 4×4 Bayer 有序抖动。
  - **真无损 JPEG 8×8 DCT 旋转与翻转**：对 MCU 对齐的 Baseline JPEG 直接执行无损 8×8 DCT 系数转置与符号翻转（归零 EXIF Orientation 为 `1` 并支持同步剥离 EXIF），非对齐/渐进式 JPEG 自动安全回退至 EXIF 方向标签改写。
  - **嵌套压缩包与多编码识别**：支持透明展开压缩包内嵌的子压缩包（最深 2 层，带严格防炸弹配额与加密包 AES-256-GCM 密文溢出缓存）；新增 CJK 联合投票文件名编码自动识别与设置项手动覆盖（`自动` / `UTF-8` / `GB18030` / `Shift-JIS` / `Big5` / `EUC-KR` / `CP437`），并支持在设置中自定义 7-Zip / NanaZip CLI 路径。
  - **多平台实时 ICC 与 ICC v4.3/v4.4 完整管线**：新增 macOS（零 CGO `purego` CoreGraphics）与 Linux（`purego` X11 `_ICC_PROFILE` + `colord` 回退）显示器 ICC 读取，Windows 升级至 **WCS** 按用户/系统级配置查询与 `WM_DISPLAYCHANGE` 实时监听；`internal/radiance` 补全 ICC v4 `mAB`/`mBA` 与浮点 `mpet`（`multiProcessElementsType`）管线，并新增受守卫的 **GPU 显示器 ICC 3D LUT** 着色器直出通道。
  - **Windows on ARM64 原生安装包与运行时**：补齐 `windows/arm64` 一等打包（`aicsiy-v*-windows-arm64-setup.exe` 与便携 ZIP），随附原生 ARM64 `aicsiy.exe`、`aicsiy-raw.dll` 与 `aicsiy-thumb.dll`（CI 采用自包含 `aarch64-pc-windows-gnullvm` 交叉构建）；修复 Inno Setup 7.1.1 为 `SetupArchitecture=x64` + `ArchitecturesAllowed=arm64` / `ArchitecturesInstallIn64BitMode=arm64`（`MinVersion=10.0.22000`），支持从模拟 x64 版无缝原地迁移，Winget `arm64` 声明 `MinimumOSVersion: 10.0.22000.0`，补齐 `KEY_WOW64_64KEY`、`WINHTTP_OPTION_REDIRECT_POLICY_DISALLOW_HTTPS_TO_HTTP` 与 `test-installer.ps1 -StaticOnly`。
  - **macOS / Linux 零 CGO 原生桌面适配**：新增 Apple Vision（`purego/objc`）/ `tesseract` OCR、多屏壁纸（`CoreGraphics` + `osascript` / `xrandr` + GNOME/Cinnamon/MATE/KDE/XFCE/Hyprland/Sway/`feh`/`nitrogen`）、CUPS `lp` 打印、AppleScript 打开方式选择器 / `gio`·`xdg-open`、`kqueue` 与 `inotify+epoll` 目录推送监听、`0600` 权限 Unix 套接字单实例 IPC、`.icloud` 占位检测、Linux `.desktop`（适配 `$APPIMAGE`）/ macOS `.app` 集成、系统深色模式探测（`AppleInterfaceStyle` / XDG Portal·`gsettings`·`GTK_THEME`）、macOS `⌘ Command` 快捷键别名与符号（含 `Alt+` → `⌥`）、按平台适配界面文案与设置项（含 GNOME 左侧窗控去重与 Unix `7zz`/`7z` 提示）、`$APPIMAGE` 自重启路径、`SIGTERM` 优雅清理、macOS 程序坞图标与 `OnActivate` 唤醒恢复、`OnOpenFile` 突发多文件合并打开、统一打包脚本 `scripts/package-macos.sh` 与 `packaging/macos/Info.plist.tmpl`（完整声明 37 种图像 + 11 种压缩包 `CFBundleDocumentTypes` 与 `UTImportedTypeDeclarations`、DMG `/Applications` 软链、`LSMinimumSystemVersion` `13.0`），并在发行流水线打包 `libaicsiy_raw.{dylib,so}`（附第三方许可声明）及经 SHA-256 校验的 `appimagetool` 1.9.1 `.AppImage`（`amd64` 与 `arm64`）。

## 变更

- **安装包调整为首选推荐**：在双语 README、使用手册、开发指南、GitHub Release 正文（`scripts/release-notes.ps1`）、Release 附件顺序与 `SHA256SUMS.txt` 中将 **Windows x64 安装包**（`aicsiy-v*-windows-amd64-setup.exe`）与 **Windows ARM64 安装包**（`aicsiy-v*-windows-arm64-setup.exe`）置于首位并标为推荐，便携版 ZIP 调整为免安装备选。
- **收口为官方 GitHub Releases HTTPS 直连更新**：移除第三方镜像下载渠道与相关设置界面，统一仅从官方 GitHub Releases HTTPS 直连检查与下载，强制执行 fail-closed SHA-256 完整性校验（支持 `api.github.com` 官方摘要与 `SHA256SUMS.txt`）。
- **Windows 安全加固与敏感临时文件清理**：所有 Windows 系统 DLL 加载统一经 `wincom.DLL()` 锁定 `System32` 绝对路径，并在启动阶段调用 `SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32)` 防范 CWE-427 DLL 搜索路径劫持；新增敏感临时文件注册与退出前覆零擦除清理机制（覆盖加密压缩包临时打印/剪贴板 PNG 与冷启动残留清理）。
- **`aicsiy-thumb.dll` 流式重构与 Win10 / LTSC 补位**：改为按需 `Read + Seek` 流式读取（`ComStreamReader` + `AgileReference<IStream>`），消除 64 MiB 全文件预缓冲，支持超大 PSD/EXR/DDS/KRA/RAW；新增纯 Rust DDS **BC1–BC7 / BC6H** 块解码、9 种相机 **RAW** 嵌入式预览提取，以及 Win10 / LTSC 缺失系统解码器时的 `.webp` / `.heic` / `.avif` / `.jxl` 条件自动补位。
- **快捷键体系精简至 72 项与副键治理**：移除挑片与快捷归档快捷键后，注册主快捷键共 **72 项**（覆盖 `ScopeGlobal`、`ScopeInspect`、`ScopeCompare`、`ScopeEditing`、`ScopeCrop` 与 `ScopeAnnotate` 六大作用域——其中 **60 项** 在「设置 → 快捷键」中可自定义，另有 **12 项** `ScopeAnnotate` 标注工具键，并附 **13 项** 内置常用副键）；设置中心新增可折叠「常用副键（第二绑定）」开关及冲突让位提示。
- **底部居中单槽位克制 HUD 提示**：改为单槽位微胶囊（普通操作提示 `1.6s` 自动消失且点击穿透、错误提示 `5s` 可点击复制与关闭，零堆叠），并大幅精简开关切换、边界翻页、撤销/重做等噪音通知。
- **交互与界面打磨**：缩放弹出层新增「适应高度」档位与自定义 `%` 输入；图库在中等桌面宽度下将排序控制条收拢进工具栏；导出修改后的图片自动清除 EXIF 内嵌未编辑缩略图（`IFD1`）以防隐私残留。

## 修复

- **RAW 加载活锁与资源回收**：修复快速翻阅 RAW 时的 `RingCache` 活锁与取消竞态、D3D11 HDR/补丁技术债与跨平台纹理释放边缘问题。
- **对比与界面交互修复**：修复双图对比路由、焦点槽位同步、滚轮缩放弹出层焦点与触控板惯性边界、文件重命名/删除同步以及幻灯片末张提示。
- **图库与缩略图一致性**：修复切换显示器 ICC 配置时 `ThumbStore` 缩略图未同步刷新的问题，并隔离云端占位缩略图与本地缓存 STA 线程池（新增同目录连续超时熔断器，避免断网云盘/SMB 饿死本地缩略图）。
- **核心与界面稳定性审计修复**：修复 ICC/LUT/JXL 钳位 `NaN` 传播 panic（`clamp01F`、`parseICCTRCWithMode`、`clamp01F32`）与视口/对比 `NaN`/`Inf` 防护；修复 tar 总量、HEIC/AVIF `iloc`、`IFD1` 与 TIFF EXIF 整数溢出越界风险；修复 SVG `vectorBitmap`/`DrawVectorRegionWith` 与 `pixelInsp.active` 数据竞态；修复重命名/删除残留 `pageDims`/`animatedPaths`/`filterCache` 及损坏 `settings.json` 部分字段泄漏；修复顶底栏自动隐藏与图库快捷键缺失弹窗守卫、框选取消泄漏、对比/壁纸空指针防护、加密压缩包剪贴板敏感标记与保存体积预估缓存键缺失问题。
- **位图释放竞态、像素检查器与发版前加固**：在 `patches/mygo-hdr.patch` 中为 `Image.Pixels()` 添加互斥锁与 `disposed` 原子守卫，并配合 `internal/raster` 像素快照避免释放竞态；`pixel_inspector.go` 改为调用 `disposeBitmapIfSupported` 恢复未打补丁构建兼容性，并对 `sampleValid`/`srcImg` 读写补齐互斥锁保护；统一 `raw_accel_windows.go` 使用 `wincom.DLL()`，修复 `PixelRulerHint` 及无用 i18n 键位，为 `scripts/patch_mygo.go` 的 `replace` 路径加上引号，修复裁剪面板「智能去白边」按钮重叠分隔线问题，切换设置分类时重置滚动位置，精简双图对比检查器「格式」行色彩空间名称，并将 macOS `OpenDefaultAppsSettings` 改为刷新 Launch Services 并在访达中定位 `.app` 包。

## 性能与维护

- **按需 Fit 代理降堆与异步瓦片管线**：`RingCache` 启用 `PrimaryFitOnDemand`，大尺寸静态 SDR 图像（`>4.5MP`）在 Fit 浏览下优先按屏幕尺寸解码 `FitProxy`（覆及 PSD / TIFF / BigTIFF / HEIC / AVIF / JXL / WIC，并在 macOS/Linux 上提供纯 Go JPEG/BMP 回退），仅在放大、编辑或像素取色时按需升级全分辨率 `L0`；新增超大栅格后台单工人异步切块、零重复解析的 SVG 区域瓦片缓存（`SVG.ImageRegion`）、HDR 线性光 Mipmap 与受守卫的 GPU 可驱逐显存回收（`DropOnUploadEvictable`）。
- **零锁目录监听与排序提速**：Windows 目录监听升级为基于 `SHChangeNotifyRegister` 的零句柄占用推送模式（自动跳过 UNC/SMB 网络盘）；目录排序改用 `LCMapStringEx` 预计算二进制排序键，将 `O(N log N)` 次 Win32 系统调用降为纯 Go `bytes.Compare`；`ThumbStore` 升级为原子时间戳惰性 LRU，降低高频读取锁竞争。
- **6 套预编译着色器与跨平台补丁**：`scripts/gen_shaders.go` 同步生成全部 **6 套** 预编译着色器（新增 `compareDiff`，压缩 DXBC 总计 `55.5 KiB`）及跨平台 parity 测试；`patches/mygo-hdr.patch` 同步补齐 macOS Metal 与 Linux OpenGL 的 16-bit/FP16 纹理、GLSL/MSL 硬件线性采样、可驱逐纹理回收与 `Trim()`/`Idle()` 支持。
- **产物体积与自动化验证**：Windows x64 发行构建 `aicsiy.exe` 为 **`20.77 MiB`**（仍远低于 30 MiB 体积红线），纯 Rust 伴随库 `aicsiy-raw.dll`（ABI v4）为 **`6.17 MiB`**、`aicsiy-thumb.dll`（流式 + BC1–BC7/BC6H + RAW + Win10/LTSC 补位）为 **`4.65 MiB`**；新增覆盖 Wave 1–3 全链路的单元测试、集成测试与 21 张最新 D3D11 无头截图刷新。
