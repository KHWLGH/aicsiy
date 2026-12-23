# Unreleased

## Added

- **Cloud-placeholder thumbnails & delayed loading pill**: Added a pure-Go (`CGO_ENABLED=0`) Windows `IShellItemImageFactory` STA thumbnail fallback for unhydrated cloud-only placeholders (e.g. OneDrive / iCloud Files On-Demand) so the filmstrip and Gallery display cloud previews without hydrating original files. Once an image is opened and downloaded, `ThumbStore.Seed` seamlessly upgrades the cached bitmap to the local HD thumbnail and disposes the old texture, while Stage and Dual-Image Compare (Side-by-Side and Split Curtain) show a lightweight non-occluding loading status pill after ~200ms during slow/cloud loads.
