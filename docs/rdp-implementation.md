# RDP 实现记录

2026-10-23：RDP 在普通构建中默认可用，不再需要 `rdp_preview` 构建标签。对 Windows 11 实机连通了 NLA、图形、硬解、输入、剪贴板、音频、动态分辨率和断线重连，代码在 `feat/rdp` 分支。下面"本轮交付"记录 10-21 的初版实现，其中被后来实测推翻的几条已就地改正。

## Windows 11 实机对接（2026-10-22 至 10-23）

后续客户端适配（2026-10-27）：移除“只有 Apple ARM64 才通告 AVC”的限制，改为连接前探测本机解码器。Windows Media Foundation/D3D11、Android MediaCodec 和 Linux GStreamer 硬件解码输出通过有序适配器参与 RDP 区域合成；Apple 的原生缓冲区路径保持不变。异步输出必须在对应的更新掩码失效前完成，超时后重建解码器，避免旧帧错配到下一条图形命令。Windows 已用实际 GPU 验证 AVC420 解码、裁剪尺寸和 AVC/CPU 混合更新；这项测试不等于新的 Windows RDP 服务端互操作验收。Android、Linux GPU 及 Apple 真机会话仍需分别回归。

测试机为 Windows 11，局域网直连；客户端为 Apple M4 Mac 和 iPad Pro 11 英寸（A12X）。每个问题都在实机上复现、修复并复测。

| 现象 | 根因 | 修复 |
|---|---|---|
| CredSSP 后 TLS alert 80 | SPNEGO 包装的 NTLM 带了 MIC 却没发 mechListMIC | negoTokens 直接发裸 NTLM |
| `ERRINFO_BADCAPABILITIES` 0x10EA | Order 能力集缺 ZEROBOUNDSDELTASSUPPORT；Glyph Cache 尺寸全为 0 | 按规范填写 |
| GFX 协商后立刻断开 | Windows 清掉 AVC420 后客户端要求 flags 完全一致 | 允许服务端关闭 AVC |
| 视频也不走 H.264 | Windows 11 对只声明 8.1 的客户端不发 H.264 | 改为同时声明 8.0、8.1、10.0、10.2、10.4、10.7 |
| 打开开始菜单、滚动时断开 | Progressive 的 difference 位、跨帧复用 tile、跨 context upgrade、删除 context 后的 upgrade 均处理错误 | 按 Windows 实际行为处理，tile 状态保留到 surface 删除 |
| 剪贴板消息无响应 | 声明了 SHOW_PROTOCOL 时每个分片都必须带对应标志 | 选项与分片标志同时设置 |
| 收不到任何音频 | Client Info 一直带 INFO_NOAUDIOPLAYBACK；Windows 还要求 rdpdr 在场 | 开启音频时去掉该标志，加最小 rdpdr |
| 软键盘打出 `a`、`9` 而不是 `A`、`(` | 共用扫描码的字符依赖界面先发 Shift | 未按 Shift 时这类字符改发 Unicode |
| 触摸滚动比手指快约 20 倍 | 沿用 macOS 屏幕共享的离散滚轮换算 | 平滑滚动，1 像素 = 120/缩放百分比 个滚轮单位，加惯性 |

编码选择的结论：在 Windows 默认策略下，桌面、文字、窗口和滚动对所有客户端都用 ClearCodec 和 Progressive，只有持续变化的视频类区域用 AVC420，所以这部分画面始终是 CPU 解码。用 60 fps canvas 动画实测，声明 10.x 后动画区域收到约 32 fps 的 AVC420，Mac 上 1 个硬件解码器、0 个软件解码器；连接类型（LAN 或自动检测）和 SMALL_CACHE 都不影响这一结果。AVC444 只有服务端开启"优先使用 H.264/AVC 444"策略时才会出现，客户端目前给出明确错误而不解码。

性能：iPad 上持续动画时整个 App 约占 0.5 个核（A12X 共 8 核），Go 堆约 152 MB。位图缓存满载时每次淘汰加放入从约 170 µs 降到约 0.5 µs；Progressive 逆小波变换每个 64×64 分量从 9.9 µs 降到 6.8 µs；回放实录数据的像素哈希在每一步优化前后都保持一致。

其他已完成：动态分辨率（MS-RDPEDISP，转屏或改窗口大小后防抖 400 ms 重设桌面尺寸）、纯文本剪贴板（MS-RDPECLIP，含 CJK）、音频播放（MS-RDPEA，16 位 PCM，可在连接设置关闭）、H.264 解码器失效后重建并等待下一个 IDR、网络断开后自动重连（立即一次，之后 1、2、4…最长 30 秒，最多 10 次）。

尚未做：AVC444、麦克风、剪贴板图片和文件、持久化位图缓存、UDP 传输、非美式键盘布局映射、iPad 实体键盘 Cmd 到 Ctrl 的映射。

## 本轮交付

### 协议与会话

- 纯 Go 实现 TPKT / fast-path 切帧、X.224、TLS 1.2、CredSSP 5/6 / NTLMv2、GCC/MCS、Client Info、能力交换、Sync / Control / Font Map。TLS 使用叶证书 SHA-256 指纹，首次和变更都须显式确认。CredSSP 校验服务端绑定后才委托密码；MD4 使用 `golang.org/x/crypto/md4`，没有引入 FreeRDP 或 Go RDP 库。
- RDS 最小新许可流程：STATUS_VALID_CLIENT、New License Request、Platform Challenge / Response、New / Upgrade License；支持 proprietary RSA 和 X.509 license certificate，校验加密消息 MAC。密码学旧算法仅用于规范要求的许可协议，外层始终为已确认的 TLS。
- `Run` 串接激活期早到数据、静态通道、drdynvc、ZGFX 和 GFX；处理重激活、ERRINFO、监视器布局、键盘 LED / IME 状态、服务器提示和传统位图。读循环结束后关闭连接、ACK worker、解码 worker 和原生缓冲，并释放重组及解码 scratch。
- 输入同时支持 fast-path 和 slow-path；X keysym 转扫描码，缺少扫描码的字符用 Unicode，含 UTF-16 surrogate pair、Pause E1 序列、左右修饰键、鼠标按钮和双向滚轮。不通告 QoE、UDP、MPPC 或 GDI 主绘图指令。
- `session.AuthError` 统一凭据拒绝，保留底层错误链。RDP 用户名接受 `user`、`DOMAIN\user` 和 UPN。`Profile.RDPCert` 使用 `rdp_cert` JSON 字段。
- 证书弹窗显示主机、新旧指纹；确认后保存 pin，拒绝或取消不改 pin。连接被替换、保存的连接在弹窗期间被修改、上下文已取消时，旧弹窗不能授权。RDP 的 clear 选项文案为 `No H.264`，不再显示 Lossless。
- `MIRAGE_CONNECTION_DIAGNOSTICS=1` 输出固定阶段、耗时和错误类别，不输出主机、账号、密码、服务端认证原因、证书 DER 或许可内容。内容 Trace/Record 尚无 RDP 格式，传入非空 writer 会明确报错。

### 图形

- 通告 RDPGFX 8.0、8.1、10.0、10.2、10.4、10.7，均带 SMALL_CACHE；启用 AVC 时 8.1 加 AVC420_ENABLED，10.x 不设 AVC_DISABLED，10.7 加 SCALEDMAP_DISABLE（10-23 更正：最初只通告 8.1 / 8.0，Windows 11 因此从不发 H.264）。不通告 THINCLIENT 或 QoE。服务端可以关闭 AVC，不能改动其他 flags；AVC444 报明确错误。
- ZGFX 支持 SINGLE/MULTIPART、静态前缀码、raw run、字面值、重叠回溯和跨消息历史。GFX 分派前先校验本块全部 PDU 边界；解析或命令错误使引擎停止，不能跳过损坏命令继续执行。
- GFX 支持 surface 创建/删除/映射、Start/EndFrame、ResetGraphics、SolidFill、SurfaceToSurface、SurfaceToCache、CacheToSurface、EvictCacheEntry 和 encoding context 删除。CPU 合成仅复制变化区域，由 BGRA 转共享 RGBA，输出 opaque；OnPixels 在锁内，OnUpdate 在锁外。
- CPU codec：Uncompressed、Planar、Alpha、ClearCodec（残差、glyph、V-Bar、Short V-Bar、raw/NSCodec/RLEX）、RemoteFX（RLGR1/3、量化、LL 差分、5/3 IDWT、YCbCr）、Progressive（Simple/First、difference、Upgrade 的 SRL/raw、reduce/extrapolate IDWT）。RemoteFX / Progressive 以 tile 并行，预检重复坐标后再分派，复用 worker、系数和队列。
- RemoteFX 三组 4096 个系数逐项匹配规范样例；64×64 像素每通道差值 ≤1，来自定点舍入。NSCodec 的 15×10 规范图像逐字节一致。ClearCodec 有规范完整消息样例。Progressive 完整消息测试目前以全零系数为主，非零 SRL、DWT、difference 和 upgrade 仅有分部向量；仍需 Windows 非零整帧互通证据。
- AVC420 每个 surface 单独持有 H.264 解码器，仅复制 metadata 覆盖的矩形，保留其余 CPU 文字。发生非 AVC 写入时恢复最新原生底图；连续 30 个 AVC-only 逻辑帧且矩形精确并集覆盖全 surface 后，才返回原生画面。coverage 按像素记位，不能用包围盒代替。
- 已提交的原生画面独立 retain，避免提交下一帧前删除 surface 时恢复到错误底图。`video.Frame.SurfaceSize` 表达编码 padding，UI 按实际 IOSurface 尺寸采样、按逻辑可见尺寸裁剪，截图同样裁剪。
- AVC 拆包复用描述符，每访问单元最多 4096 个 NAL；SPS 在调用 VT 前检查 8-bit 4:2:0 和编码尺寸。`video.CopyBGRA` 将保留的原生缓冲裁剪复制到已有内存，不分配 Go 图像。测试验证真实 VT 硬解、CPU/原生切换、Close 后的 retain 生命周期，以及原生解码器上限 16。
- 传统输出支持 raw 8/15/16/24/32 bpp、Interleaved RLE、32 bpp Planar、fast-path 跨 PDU 重组，以及普通/缓存/alpha 光标。光标 cache 的图像一经交给 UI 即保持不可变，槽覆盖另建图像，避免异步绘制数据竞争。

### 呈现水位、背压与内存

- 每个 Client 共用递增的 uint64 提交序号。可见 EndFrame 的画面回调返回后才加一；不可见帧仅 ACK。ResetGraphics、CPU/原生切换、GFX 通道关闭重开都不重置序号。重复、倒退、未来和 Close 后的消费上报被忽略。
- session 通过可选接口提供 PresentationSeq / FramesPresented，RFB 不参与。screen 仅在 Enabled 的绘制 pass、成功 drain、无新 CPU/video 通知且确实添加 draw 操作后上报；包括合并帧、TryLock 重试、测量 pass、旧连接和模式切换测试。这是绘制提交水位，不是 GPU fence。
- ACK 按到达顺序 FIFO，支持 frameId 回绕。pending 小于默认阈值 2 时清队列；否则队首满 100 ms 只补发一条，写完再计时。队列上限 64，正常情况下溢出立即发送最旧项，不丢 ACK；不承诺 10 fps 或 pending≤2。
- queueDepth 在发送时读取当前解压块内未执行的 GFX PDU 字节数，不含 socket、TLS、部分 DVC 或正在执行的 PDU；0 表示不可用，超大值钳制到 0xfffffffe，不发 SUSPEND 哨兵。
- 收到 DRDYNVC 静态通道 SUSPEND 时不发 ACK，控制响应另进固定 64 条队列，读循环仍能接收 RESUME。恢复时先补控制响应，再唤醒 ACK；暂停期间达到任一队列预算则断开，不能违反通道暂停要求硬发旧 ACK。
- 位图缓存遵循协议一基槽号：SMALL_CACHE 为 16 MiB / 4096 槽，其他 8.x 为 100 MiB / 25600 槽。每个槽单独分配，释放的缓冲按大小留作复用，使用中与空闲字节合计不超过预算，不做 LRU（10-23 更正：最初的单块 arena 在缓存满载时几乎每次放入都要整理全部 16 MiB）。覆盖扣除旧字节；空槽引用/淘汰、越界、超预算均终止连接。ResetGraphics 保留缓存和离屏 surface，通道关闭释放。
- surface BGRA 独立限制 256 MiB；Progressive 按需分配，系数、sign/bit-position、context 及引用做保守计费，上限 128 MiB。context 删除只解除引用，sign 状态和 DWT 基底都保留到 surface 删除（10-23 更正：Windows 会在新 context 里 upgrade 已删除 context 的 tile）。输出 RGBA 另限 256 MiB，完整解压 GFX 消息限 64 MiB。codec scratch、覆盖位图和组包缓冲按输入预算扩容后复用，不能把三项协议预算相加当作总进程内存上限。
- GraphicsStats 使用无分配的标量原子快照，显示 surface、cache、Progressive、output、codec、硬解状态及显式 retain 的原生缓冲。原生数量/字节数不包含 UI 的 retain 和 VT 私有引用帧/内存池；真实峰值仍需系统工具测量。

## 验证结果

环境：Apple M4、macOS arm64、Go 1.27.1。

排查本轮 iPad 连接失败时，从 Mac 对测试版保存的 Windows 地址做了无凭据探测：TCP 3389 可达，X.224 选择 HYBRID（2），TLS 1.3 握手成功，叶证书 SHA-256 与 iPad 已确认的 pin 一致。没有发送认证数据，不能据此判断 iPad 网络权限、CredSSP、桌面或图形已通过；待用户提供应用完整报错。

2026-10-22 已进一步在 iPad8,3 / iPadOS 26.7.1 上复现：界面运行时，TLS 1.3 握手成功后，服务端在客户端等待 CredSSP challenge 时返回 `tls: internal error`；同一界面环境的 TLS 1.2 检查成功，收到 CredSSP 6 / NTLM challenge。无界面的检查中两种 TLS 版本均曾通过。正式 RDP 连接现固定使用 TLS 1.2，不自动重试认证，证书 pin 和 NLA 校验保持启用。重新启用 TLS 1.3 前须复测该设备与 Windows 组合。

本轮补充了超时阶段保留、CredSSP 收发子步骤、MCS 等待步骤，以及固定的网络操作 / errno / TLS alert 编号。日志不输出账号、密码、token 或任意服务端文本。`-rdp-check` 和 `-rdp-check-ui` 可自动检查 TLS 1.2 / 1.3 与公开 NTLM challenge，均不构造或发送 NTLM authenticate token；有单元测试在服务端断言没有后续凭据数据。UI 的 timeout 提示保留底层阶段。以上探测仍不代表账号登录、Windows 桌面或性能验收通过。

```sh
go test -race ./...
go vet ./...
CGO_ENABLED=0 go test ./pkg/protocol/rdp/... ./internal/session ./internal/connection ./internal/store
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./pkg/protocol/rdp/... ./internal/session
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./pkg/protocol/rdp/... ./internal/session
git diff --check
```

以上已通过。另将 CGO_ENABLED=0 的 Linux arm64 测试二进制放入临时 Ubuntu 26.04 容器实际运行，rdp、nla、session 三个包全部 PASS；原生 VT 测试按平台跳过。Windows 仅构建并编译测试二进制，未在 Windows 主机运行。临时容器已移除。

本地 TLS 测试端验证了 NLA、完整新许可消息流、基础激活、DVC/GFX 读循环、Unicode 输入、实时 RTT 应答、ACK、通道 ID 复用、SUSPEND/RESUME、ERRINFO 和 Close 解阻。这些是脚本夹具，不能当作 Windows 互通。此前真实 xrdp 0.10.1 仅完成 TLS 1.3、GCC/MCS 和 1280×720/32 bpp 基础激活，没有远程用户桌面、GFX、NLA 或性能验收。

新增 5 秒模糊测试通过：SPS 252399 次、AVC metadata 235378 次、Interleaved RLE 212466 次、fast-path 输出 204567 次、许可消息 200929 次、许可证书 238868 次。此前 Planar、Alpha、ClearCodec、NSCodec、ZGFX、DVC、GFX、RLGR、RemoteFX、Progressive 及 NLA 模糊测试均通过；各自样本覆盖不能替代 Windows 互通。

### 分配与耗时

独立运行的局部基准，不是整条 RDP 管线的帧耗时：

| 路径 | M4 本地测量 | 分配 |
|---|---:|---:|
| AVC metadata 解析 | 6.3 ns | 0 B / 0 allocs |
| AVC 1920×1080 metadata 区域拷贝 | 0.207–0.213 ms | 0 B / 0 allocs |
| GFX 1920×1080 CPU 合成 | 2.97 ms | 0 B / 0 allocs |
| RemoteFX 1920×1080，重复规范的非零 tile | 9.09–9.42 ms | 0 B / 0 allocs |
| Progressive 1920×1080，全零合成 tile | 8.26–9.59 ms | 0 allocs；部分轮次 19–46 B/op 的 runtime worker 调度摊销 |
| fast-path + slow-path 输入组包 | 19.3 ns | 0 B / 0 allocs |
| H.264 / HEVC 256 KiB 组包 | 约 3.3 µs | 0 B / 0 allocs |
| H.264 / HEVC 完整 VT 稳态，320×240 空回调、无 CPU 映射 | 约 0.36 ms | 1817 B / 61 allocs |

Go 自有稳态路径另有 AllocsPerRun 断言；RemoteFX / Progressive worker 的 runtime 初始化/调度可能使短基准出现少量摊销 B/op，不能把该数字解释为 codec 每帧分配。完整 VT 基准仍低于方案 ≤64 allocs / ≤2 KiB 的边界上限，且不是带 retain、混合合成、UI 的整条 RDP 管线。组包零分配不能推出整条管线零分配。

## 已知边界

- 当前新许可流程不持久保存/复用 CAL；HWID 基于本机 hostname。旧服务端若省略许可证书、要求从标准 RDP Security Data 取 RSA key，会明确失败。只在 Windows 11 专业版上验证过，不能声称所有 RDS 部署兼容。
- RGBA 光标 API 无法表示 AND/XOR 的目标像素反色；当前保留透明区域，反色点近似为不透明 XOR 色。
- 1440p60 / 4K30、端到端输入延迟、GC CPU 占比和原生内存峰值仍没有系统测量。`TestRealServerGraphics` 要求收到 AVC420，静止桌面上会超时；它只验证协议和硬解，不代表 UI 性能。

协议参考：[MS-RDPEGFX](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-rdpegfx/)、[MS-RDPELE](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-rdpele/3d3f160a-3ab3-4dfb-ba4e-47c27cd79409)、[ITU-T H.264](https://www.itu.int/rec/T-REC-H.264)。像素/系数样例的具体出处见 `pkg/protocol/rdp/testdata/README.md`。
