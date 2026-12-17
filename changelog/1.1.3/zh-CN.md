[English](en-US.md) | **简体中文**

# 1.1.3 - 2026-12-17

本版本在**零画质损失（主画布与工作区 0/255 像素等价）**与**零速度损失**的前提下，进一步大幅压低运行与最小化内存占用，并修复 Windows 安装版更新流程中的退出阻塞与安装包残留问题（[性能与画质复测](../../docs/PERFORMANCE.zh-CN.md#v113-vs-v112-零损内存优化与基准复测)）。

## 零损内存与显存深度优化

- **预编译嵌入全部 DXBC 着色器并彻底移除运行时 `d3dcompiler_47.dll`**：`scripts/gen_shaders.go` 预编译并 DEFLATE 压缩嵌入全部 5 组应用 GPU 着色器 DXBC（总计仅 `42.9 KiB`）及 D3D11 HDR 合成着色器，运行时不再加载 `d3dcompiler_47.dll`（`0` 加载），冷启动首帧着色器就绪时间由 `1,664.5 ms` 降至 **`1.0 ms`**；HDR 与调色着色器改为按需懒初始化（`<0.1 ms`），并缓存 DXBC 校验结果实现每帧零分配校验。
- **Direct3D 11 空闲显存裁剪（`IDXGIDevice3::Trim()`）与瞬态渲染目标回收**：窗口静止 `2s` 或最小化/关闭图片时自动释放 `grab` / `backdrop` / `blurTmp` / `blurred` 离屏目标，执行 `ClearState` + `Flush` 并调用 `IDXGIDevice3::Trim()` 归还驱动内部暂存池；与翻图期的轻量纹理排空解耦，避免浏览期卡顿。
- **两级 `FitProxy` 邻居预读与单活跃全分辨率 `L0`**：
  - 后台相邻大图（`>4.5MP` 静态 SDR）改用 Windows WIC `IWICBitmapScaler`（Fant 区域抗锯齿）直接按视口物理分辨率解码 `FitProxy`（`~13 MiB`，保留完整 EXIF 方向、ICC 色彩管理与原始尺寸元数据），预读提速 **35.7%**（`47.3 → 30.4 ms`）且分配减少 **-88.8%**；切换至该图时实现 **0 ms** Fit 首帧显示，静止 `90ms` 后自动后台无感升级为全分辨率 6-tap Lanczos-3 `L0`（缩放至超 Fit、1:1、快编/裁剪/标注则立即取消防抖 0ms 升级）。
  - 离开当前主图退入 `-1` 槽位时通过 `DemoteToFitProxy` 即刻释放未上传的 `L0`，直接复用已算好且常驻显存的 Lanczos-3 Fit Mip，实现 **0 ms** 回翻并立省 `~90–115 MiB`/张；后台 RAW 邻居保留内嵌 JPEG 预览而不提前触发 100+ MiB 全传感器解拜耳。
  - 开启「默认 100% 原始尺寸」或「锁定缩放 > Fit」时自动保持全分辨率邻居预读。
- **动态 `ThumbStore` 容量、最小化深度裁剪与空闲 OS 内存归还**：默认缩略图上限由 `320` 动态调为 `112`（打开图库自动扩至 `320`，最小化/隐藏缩至 `48`）；最小化且处于 Fit 看图模式时同步降级当前主图 `L0`、执行 `TrimGPU()` 并离线归还空闲 Go 堆页；调整默认 `RingCache=192 MiB`、`GOGC=75`、`GOMEMLIMIT=384 MiB`（4 槽邻居全部常驻且预算减半）。

## 更新程序与安装体验修复

- **修复更新程序无法关闭运行中的 `aicsiy.exe`**：为 `mygo` Windows 后端补齐主窗口及应用级 `WM_QUERYENDSESSION` / `WM_ENDSESSION` 优雅退出处理（响应 Windows Restart Manager `RmShutdown` 约 `138 ms` 以退出码 `0` 关闭），在 `packaging/aicsiy.iss` 中启用 `CloseApplications=force` 与 `CloseApplicationsFilter=*.exe`，并在从「设置 → 关于」启动本地安装包时先检查未保存修改再主动优雅退出。
- **修复更新安装包不会自动清理**：下载与启动更新包时在 `updates/.aicsiy-update-state.json` 记录状态，便携版原地替换后自动清理已消费安装包，启动或确认已为最新版本时按 SemVer 自动清理 `<= 当前版本` 与过期更新包（含针对安装器延迟释放文件锁的退避重试与空 `updates/` 目录清理）。

## 实测对比摘要（v1.1.3 vs v1.1.2）

在 Windows 11（`Core Ultra 9 285H`、`Intel Arc 140T`、`Go 1.27.4`、`CGO_ENABLED=0`）同环境复测（完整数据见[性能与画质复测](../../docs/PERFORMANCE.zh-CN.md#v113-vs-v112-零损内存优化与基准复测)）：

- **真实进程内存（`aicsiy.exe`）**：空窗及看图均实现 **`d3dcompiler_47.dll` 0 加载**；单张 5K JPEG 稳态工作集下降 **-17.9%**（`268.5 → 220.5 MiB`）；28 样张目录稳态下降 **-34.2%**（`481.8 → 316.8 MiB`）、最小化下降 **-66.8%**（`463.6 → 153.8 MiB`）；8× 24MP 目录稳态下降 **-49.2%**（`583.7 → 296.8 MiB`）、最小化下降 **-72.8%**（`560.3 → 152.5 MiB`）；8× 24MP 实时键盘连翻峰值 / 稳态 / 最小化分别下降 **-38.2% / -43.9% / -68.0%**。
- **8× 24MP 翻图基准**：CPU `RingCache` 活跃缓存由 `368.2 MiB（3 槽）` 降至 **`183.7 MiB（4 槽，-50.1%）`**，峰值 Go 堆降 **-66.4%**（`673.8 → 226.2 MiB`）；真实 D3D11 Fit 渲染峰值 / 空闲 `WorkingSet64` 分别下降 **-43.8% / -39.0%**（`937.3 / 551.1 → 526.5 / 336.3 MiB`）。
- **零速度与零画质损失**：24MP 邻居预读提速 **-35.7%**（`47.3 → 30.4 ms`）、分配减少 **-88.8%**；首次冷启动着色器就绪提速 **1,664×**（`1,664.5 → 1.0 ms`）；`BenchmarkFirstDrawable`、`BenchmarkRenderEdited5K` 与 7 大工作区 `BenchmarkWorkspaceFrame` 与 `v1.1.2` 全面持平；主画布与工作区像素误差保持 **0/255**；Windows x64 单文件体积 `17.21 MiB`（仅 `+102 KiB`，远低于 `30 MiB` 上限）。
