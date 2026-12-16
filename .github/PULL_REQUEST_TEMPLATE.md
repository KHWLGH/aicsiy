## 变更说明 / Summary

<!-- 简述本次 PR 解决的问题或新增的功能 / Briefly describe what this PR changes and why -->

## 关联 Issue / Related Issues

<!-- Closes #123 -->

## 自查清单 / Checklist

- [ ] 保持纯 Go（`CGO_ENABLED=0`），未引入非兼容许可证依赖
- [ ] 已通过 `go vet` 与 `go test -count=1 ./...`（Windows 同步验证 `-modfile build/go.hdr.mod`）
- [ ] 若涉及用户可见文案或功能，已同步更新中英文 `internal/i18n` 与相关文档
- [ ] 若涉及 UI 变更，已检查深色与浅色主题表现
