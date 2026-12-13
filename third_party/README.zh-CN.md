# 依赖管理

Mirage 使用 Go Modules，禁止 vendor。已发布的 Keel（v0.4.3 及以上，当前版本见 `go.mod`）已包含所需的 Linux DMA-BUF、输入法和窗口扩展。正常构建不需要本地工作区、`replace` 或相邻 Keel 源码。

`keel-linux.patch` 仅保留作迁移历史，不再作为构建步骤；禁止应用到模块缓存或 vendor。框架修复应提交到 Keel，发布后通过更新 `go.mod` / `go.sum` 使用。
