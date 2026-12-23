[English](en-US.md) | **简体中文**

# 1.2.1 - 2026-12-23

本维护版本修复 Windows 资源管理器与第三方文件管理器的缩略图注册边缘问题（卸载残留死 CLSID、Win11 24H2/25H2 空壳 `.jxl` WIC 存根、`PerceivedType`、`IInitializeWithFile` 与 AppContainer ACL），放开色调曲线首尾端点的左右水平拖拽，修复竖图/贴底画幅时裁剪下边无法命中、鼠标不变的问题，并包含 Linux `-race` 测试竞态修复（详见[使用手册](../../docs/GUIDE.zh-CN.md)）。

## 新增

- **`aicsiy-thumb.dll` 支持 `IInitializeWithFile` 与 AppContainer ACL**：在保留 `IInitializeWithStream` 的同时补齐只读 `IInitializeWithFile`（沿用 64 MiB 上限），兼容直接调用路径初始化的老牌第三方 `IThumbnailProvider` 宿主；注册时为 DLL 授予 `ALL APPLICATION PACKAGES`（`S-1-15-2-1`）`(RX)` 权限，兼容 Files App 等 MSIX/AppContainer 文件管理器。
- **安装/卸载静默缩略图注册参数**：`aicsiy.exe` 新增 `--register-shell-thumb` 与 `--unregister-shell-thumb`，并接入 `packaging/aicsiy.iss` 的 `[Run]` / `[UninstallRun]`，安装时自动执行真实 COM/WIC 探测与 ACL 授权。

## 修复

- **卸载残留死 CLSID 拦截 `.dds` / `.tga` / `.psd` / `.dib` 缩略图**：Go 注册逻辑与 Inno Setup 安装脚本均新增 COM CLSID 活性校验（检查 `InprocServer32` 指向的 DLL 是否存在或位于 `PackagedCom\ClassIndex`），在继续礼让有效第三方处理器的同时，自动通过 `HKCU` 覆盖 MysticThumbs 等卸载残留（如 `{68C300AC-...}`）。
- **Win11 24H2/25H2 空壳 `.jxl` WIC 存根误判**：在独立 COM 套间线程内通过 `CoCreateInstance` 实测 WIC 解码器是否可实例化，并避免 `HKLM\.jxl` 上的 `PhotoThumbnailProvider` 提前短路；未安装微软商店 JXL 扩展时自动由 `aicsiy-thumb.dll` 接管，已安装时仍保持礼让。
- **缺省补齐 `PerceivedType="image"`**：在 `HKCU`/`HKLM` 均未设置 `PerceivedType` 时自动补写 `"image"`（含 `.apng` / `.dib`），并保留 `.psd` 的 `document` 等已有值。
- **色调曲线支持首尾端点左右水平调节**：移除黑场/白场端点在 `X=0` / `X=1` 的硬锁定，允许端点同时水平与垂直拖拽（与相邻锚点保持至少 `0.02` 间距，双击/删除端点仍重置回 `(0,0)` / `(1,1)`）；放宽端点拾取半径（`0.065 → 0.075`），并将精确锚点 `X` 并入样条采样以保持裁切拐角锐利。
- **裁剪下边缘无法命中与光标不变问题**：新增 `cropOverlayStageYBounds()` 替代写死的 `StageH - 90` 边界，严格对齐宽屏 `52px` 与窄屏 `84px` 底部裁剪操控栏，恢复竖图/满高画面下边缘拖拽与 `CursorResizeNS` 光标反馈。
- **竞态测试修复**：`TestRingCacheNoOversizedNeighborThrashAndImmediateCancelClose` 改为调用无竞态的 `Asset.IsClosed()`（已于 `v1.2.0` 后推送至 `main`）。
