# Dependency management

Mirage uses Go Modules. Vendoring is forbidden. Published Keel releases (v0.4.3+, currently pinned in `go.mod`) provide the required Linux DMA-BUF, input, and window extensions. Normal builds use the published module and require no local workspace, `replace` directive, or sibling checkout.

`keel-linux.patch` is retained only as migration history, not as a build step. Do not apply it to a module cache or vendor tree. Framework fixes belong in Keel and are consumed by updating `go.mod` / `go.sum` after publication.
