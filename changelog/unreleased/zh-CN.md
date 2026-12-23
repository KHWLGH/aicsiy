# Unreleased

## 新增

- **云端占位图片缩略图预览与延迟加载提示**：Windows 下为 OneDrive / iCloud 等按需同步（Files On-Demand）的未下载云占位图片新增纯 Go（`CGO_ENABLED=0`）`IShellItemImageFactory` 独立 STA 缩略图回退通道，胶片条与图库网格可直接显示云端缩略图而不触发原图下载；主动切换查看触发原图下载后自动以本地高清缩略图覆盖升级并释放旧纹理，同时在单图舞台与双图对比（并排/卷帘）中为超过 200ms 的加载过渡叠加轻量非遮挡状态胶囊。
