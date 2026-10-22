# RDP 接入方案

状态：设计稿，2026-10-21 修订。目标读者：实现 `internal/rdp` 的人。

进度：第 0 期（共享帧缓存、会话接口化、视频组包缓冲复用）已交付，记录见 `docs/rdp-implementation.md`。RDP 协议栈本身属于第 1 期，尚未实现，`session.Dial` 对 RDP 仍返回 `ErrUnsupportedProtocol`；第 1 节的所有性能指标都要等第 1 期连上 Windows 实测，目前没有任何一项已验收。第 1 期验收前 UI 的 RDP 入口保持禁用。

## 1. 目标与边界

Mirage 现在能保存 RDP 连接，但 `session.Dial` 对 `ProtocolRDP` 返回 `ErrUnsupportedProtocol`，UI 在 `app.connect` / `app.dial` 里直接拦截。本方案把 Windows 远程桌面接进来，性能目标对齐现有 Mac 高性能模式：画面走 H.264 硬解，解码输出的 IOSurface 直接给渲染器，不经过 CPU 拷贝。

性能指标（局域网，Apple Silicon Mac / M 系列 iPad，Windows 10/11 或 Server 2019+ 作服务端）：

| 指标 | 目标 |
|---|---|
| 2560×1440 @60fps 播放视频 | 客户端不丢帧，主线程 CPU < 15% |
| 3840×2160 @30fps | 持续不积压，本地待显示帧数 ≤ 2（5.3 的 UI 背压计数，不是协议里的 `queueDepth`） |
| 单帧客户端开销（收包完成 → 提交渲染） | AVC 零拷贝路径 p99 < 8 ms |
| 输入延迟（UI 事件 → 写入 socket） | p99 < 2 ms，指针移动合并 |
| 稳态内存分配（Go 自有代码） | 收包切帧、ZGFX、GFX 解析、AVC 组包、合成区域拷贝：每帧 0 次堆分配 |
| 稳态内存分配（原生调用边界） | purego 调用 + VideoToolbox 回调：每帧 ≤ 64 allocs、≤ 2 KiB，只做防回归上限，见 5.8 |
| 首帧时间（局域网，NLA） | < 1.5 s |

第一期不做：RD Gateway、Kerberos、智能卡、RemoteApp、打印机/驱动器重定向、USB 重定向、多显示器、AVC444/AVC444v2（连同 RDPGFX 10.x 能力集）、UDP 传输。这些在第 9 节排期。

## 2. 实现路线：纯 Go 自研协议栈

考虑过的三条路：

1. **通过 purego/cgo 链接 FreeRDP 3**。功能最全，但项目定位是纯 Go 原生客户端；iOS 需要静态链接 FreeRDP + OpenSSL，打包和体积都难看；FreeRDP 的 GDI 合成层默认把 H.264 解到 CPU 内存，要拿到零拷贝还得改它的 codec 回调，等于两边都要维护。
2. **用现成 Go 库（tomatome/grdp 等）**。只实现了老的位图更新（RLE/Interleaved），没有 RDPGFX、没有 H.264，NLA 实现不完整，性能达不到目标，改造成本不低于自写。
3. **在 `internal/rdp` 自研**。与 `internal/rfb` 同样的做法：协议、加密、编解码都在仓库里，H.264 复用 `internal/video` 的 VideoToolbox 解码器（`video` 包注释里已经预留了 "RDP's H.264 graphics"）。

选 3。RDP 客户端最小可用集合（X.224 + MCS/GCC + TLS + CredSSP/NTLM + 能力交换 + fast-path + DRDYNVC + RDPGFX + ZGFX）规模估计 8k–10k 行 Go，可控。

## 3. 包结构与依赖

### 3.1 新增和调整的包

```text
internal/
  frame/       新增：Framebuffer（从 rfb 移出），rfb 和 rdp 共用
  rdp/         新增：RDP 协议栈，对外只暴露 Dial/Client/Config/AuthError
    nla/       CredSSP + NTLMv2（含 sealing），只依赖标准库与 x/crypto
  session/     改：按协议分派到 rfb 或 rdp，Input 改为面向接口
  rfb/         改：Framebuffer 改用 frame.Framebuffer，行为不变
  ui/          改：放开 RDP 入口，类型引用从 rfb.Framebuffer 改为 frame.Framebuffer
```

`rdp` 依赖 `frame`、`video`、`audio`，不依赖 `rfb`、`session`、`store`、`ui`。README 的依赖规则补一条：`rdp` 与 `rfb` 平级，互不引用。

为什么移 Framebuffer：`session.Callbacks` 和 UI 都以 `*rfb.Framebuffer` 为参数，`rdp` 如果为了这个类型去 import `rfb` 就成了协议包互相依赖。`frame` 只有类型和 `Bounds`/`resize`（resize 改为导出 `Resize`），没有逻辑。这是纯类型搬家，不加别名，`rfb` 内部引用一并改掉。

### 3.2 rdp 包内文件划分

```text
rdp/
  client.go        Dial、Run、Close、读循环、写锁、统计
  config.go        Config（见 4.1）
  tpkt.go x224.go  TPKT / X.224 连接请求与确认（协商 PROTOCOL_HYBRID / SSL）
  mcs.go per.go ber.go gcc.go   MCS Connect-Initial/Response、Erect Domain、Attach User、Channel Join
  tls.go           TLS 升级与证书指纹（TOFU，见 6.2）
  connect.go       连接序列：Client Info、License、Demand/Confirm Active、Sync/Control/FontList
  caps.go          能力集编码
  fastpath.go      fast-path 输入编码、fast-path 输出解析
  slowpath.go      share data PDU（错误信息、保存会话信息、监视器布局等）
  autodetect.go    MS-RDPBCGR 网络自动检测（RTT/带宽探测应答）
  drdynvc.go       动态虚拟通道
  gfx.go           MS-RDPEGFX 命令解析与 surface 管理
  zgfx.go          RDP8 bulk 解压（RDPGFX 段压缩）
  planar.go clear.go  非 AVC 的 GFX 编码
  avc.go           AVC420 metablock 解析，桥接 video.Decoder
  compose.go       surface → 输出画面：零拷贝/合成两种模式
  pointer.go       指针更新（color/new/large/cached/system）
  scancode.go      keysym → 扫描码
  input.go         KeyEvent / PointerEvent / Scroll / CutText
  disp.go          MS-RDPEDISP 动态分辨率（第二期）
  cliprdr.go rdpsnd.go  剪贴板与音频（第二期）
```

## 4. 与现有会话层的对接

### 4.1 session 改造

`session.Client` 现在直接持有 `*rfb.Client`，`Input` 也绑定 `*rfb.Client`。改成两个小接口，定义在 `session` 内部：

```go
type remote interface {
	Run() error
	Close() error
	Refresh() error
	ReceivedBytes() int64
	SetServerScale(float64) error
	SelectDisplay(uint32) error
}

type inputTarget interface {
	KeyEvent(keysym uint32, down bool) error
	PointerEvent(buttons uint8, x, y int) error
	Scroll(x, y int, dx, dy float64) error
	CutText(text string) error
	SmoothScroll() bool
}
```

`rfb.Client` 已经满足这两个接口。`rdp.Client` 实现同样的方法签名，所以 UI 的 `inputSink`、按键映射、键盘切换（`input_switch.go`）都不用改：UI 继续发 X keysym，`rdp` 内部转扫描码。

`Dial` 按 `profile.Proto` 分派：

```go
switch profile.Proto {
case connection.ProtocolMac, connection.ProtocolVNC:
	// 现有 rfb 路径
case connection.ProtocolRDP:
	config := rdpConfig(profile, password, callbacks)
	client, err := rdp.Dial(ctx, profile.Host, config)
	...
	return &Client{Name: client.Name, Input: newInput(client), client: client}, nil
}
```

`rdpConfig` 从 Profile 取：`User`（解析 `DOMAIN\user`、`user@domain`；Microsoft 账号原样传）、密码、`Clip`、`VideoPreset`、`Quality`，以及 `MIRAGE_TRACE`/`MIRAGE_RECORD`/`MIRAGE_CONNECTION_DIAGNOSTICS` 这几个现有诊断开关。主机字符串没有端口时补 `:3389`。

`rdp.Config` 字段：

```go
type Config struct {
	Username, Domain, Password string
	DesktopSize      image.Point // 初始远端分辨率，0 表示用服务端默认
	DesktopScale     uint32      // 100/125/150/200，按本机 backing scale 取
	KeyboardLayout   uint32      // 默认 0x409
	AVC              bool        // 8.1 能力集带 AVC420_ENABLED；Quality=Clear 或无硬解时关闭
	CertFingerprint  string      // 已信任的证书 SHA-256，空表示首次连接
	OnCertificate    func(fp string) bool // 指纹不符或首次时询问，返回是否继续

	FramebufferLock sync.Locker
	OnPixels        func(*frame.Framebuffer, image.Rectangle)
	OnUpdate        func(*frame.Framebuffer, []image.Rectangle)
	OnVideoFrame    func(video.Frame)
	OnResize        func(int, int)
	OnCursor        func(*image.RGBA, image.Point)
	OnCutText       func(string)
	OnAudio         func(...)    // 第二期

	// 已提交但 UI 未呈现的逻辑帧上限，超过后推迟 FRAME_ACKNOWLEDGE，见 5.3。
	MaxPendingFrames int // 默认 2

	Trace, Record io.Writer
	ConnectionDiagnostics bool
}
```

回调语义和 `rfb.Config` 完全一致：`OnPixels` 在持有 `FramebufferLock` 时调用，`OnUpdate` 在一批更新结束时调用，`OnVideoFrame` 的 `Buffer` 由 UI 自行 Retain/Release。这样 `ui/screen.go` 的分块纹理、视频 surface 切换逻辑原样复用。

### 4.2 错误与鉴权

`rdp.AuthError` 覆盖 NLA 失败（`STATUS_LOGON_FAILURE`、账号锁定、密码过期等，带可读原因）。UI 的 `app.fail` 只认 `rfb.AuthError`，这里在 `session` 统一成 `session.AuthError`（包一层原始错误），UI 改为 `errors.As(err, &session.AuthError{})`，避免 UI 认识每个协议的错误类型。`rfb.AuthError` 仍保留，由 session 包装。

服务端主动断开时读 `Set Error Info PDU`，把 `ERRINFO_*` 码翻成句子（"另一个用户登录了这台电脑"、"会话空闲超时" 等），作为 `Run()` 的错误返回，UI 现有的 "Disconnected from …" 提示直接可用。

### 4.3 UI 改动

- `app.connect` / `app.dial` 删除 RDP 拦截。
- `editor.go`：协议选择副标题 "Not yet supported" 改为 "Windows"；删掉 "RDP isn't supported yet" 提示；RDP 也显示 Display 组。Quality 选项含义映射见 5.5，RDP 不显示 Mac 专属的 video preset 选择器（RDP 无法限制服务端码率，见 5.5）。
- `session.go` 里按 `ProtocolMac` 门控的功能（服务端缩放、显示器选择）保持门控，RDP 不出现。
- 证书确认：新增一个和密码 prompt 同级的模态框，显示指纹，"信任并连接 / 取消"。信任后指纹写入 Profile。
- `connection.Profile` 新增 `CertFingerprint string \`json:"rdp_cert,omitempty"\``，旧 JSON 兼容。

## 5. 画面管线（性能核心）

### 5.1 通道与能力

能力交换时：

- 通告 `TS_UD_CS_CORE` 的 `RNS_UD_CS_SUPPORT_DYNVC_GFX_PROTOCOL`，`highColorDepth=32`，`earlyCapabilityFlags` 带 `SUPPORT_ERRINFO_PDU | SUPPORT_NETCHAR_AUTODETECT | SUPPORT_DYNVC_GFX_PROTOCOL | SUPPORT_MONITOR_LAYOUT_PDU | WANT_32BPP_SESSION`。
- 打开 `drdynvc` 静态通道，服务端会创建 `Microsoft::Windows::RDS::Graphics` 动态通道。
- GFX 能力只通告实际能完整处理的集合。第一期只发两个能力集：`RDPGFX_CAPVERSION_81`（`AVC=true` 时带 `AVC420_ENABLED`，不带 `THINCLIENT`）和 `RDPGFX_CAPVERSION_8`，不发任何 10.x。原因：10.1 隐含 AVC444v2；其余 10.x 只有 `AVC_DISABLED` 一个开关，没有"只要 AVC420"的组合，未禁用 AVC 就等于允许服务端发 AVC444/AVC444v2，而这两种必须完整实现（见 5.4）。代价是 10.x 的 QoE 帧确认、缓存改进等特性要等第三期。
- 服务端确认的能力集以 `CAPS_CONFIRM` 为准；只认 8.1/8.0，其他值视为协议错误断开。收到协商之外的 codecId（例如 AVC444 系列）同样断开并给出可读错误，不静默跳过——跳过任何一条 WireToSurface 都会让 surface 内容与服务端失去一致。
- 8.0/8.1 没有关闭 RemoteFX 或 Progressive 的标志，服务端随时可能使用它们，所以这两种编码属于第一期的必选项（见 5.5），不能指望服务端回退。
- 位图更新的老路径（`TS_BITMAP_CAPABILITYSET` 下的 Interleaved RLE / Planar）只作为 GFX 通道建立前的兜底，实现 Planar 和 RLE 即可，不做性能优化。

### 5.2 读循环与线程

```text
reader goroutine:
  TLS 读 → fast-path / X.224 帧切分（复用缓冲，不按 PDU 分配）
       → MCS 通道分派 → drdynvc 重组 → ZGFX 解压（输出到复用的 64KB×N 环）
       → GFX 命令处理
          ├─ AVC420: video.Decoder.Decode（VideoToolbox 同步回调）→ compose
          ├─ SolidFill / SurfaceToSurface / CacheToSurface / Planar / ClearCodec → 写 surface 内存
          └─ EndFrame → 提交画面 → 发送或推迟 FRAME_ACKNOWLEDGE（5.3）
writer：一个互斥锁保护的 bufio.Writer，fast-path 输入和帧确认共用，写完立即 Flush
```

只有一个读 goroutine 做协议解析和解码提交。`video.Decoder.Decode` 是同步调用（`VTDecompressionSessionDecodeFrame` flags=0，回调在返回前完成），所以 EndFrame 时所有图都已解出，可以确认（是否立即发出由 5.3 的 UI 背压决定）。不另开解码 goroutine：H.264 解码在硬件上，读线程等待时间就是解码时间，额外的队列只会增加延迟。

socket 设置 `TCP_NODELAY`，读缓冲 256KB（`SetReadBuffer`），4K 关键帧可一次读完。

### 5.3 帧确认与流控

两件事分开处理：协议里的 `queueDepth`，和客户端自己的 UI 背压。

**`queueDepth`（MS-RDPEGFX 2.2.2.13）**：单位是客户端已缓冲、尚未处理的图形消息**字节数**。`0` = `QUEUE_DEPTH_UNAVAILABLE`（没有可用信息），`0xFFFFFFFF` = `SUSPEND_FRAME_ACKNOWLEDGEMENT`。不能填帧数。

- 计数位置：GFX 分派层。一个 drdynvc 数据块经 ZGFX 解压后可能含多条 RDPGFX PDU（常见是 EndFrame 后紧跟下一帧的 StartFrame 和 WireToSurface）。计数器 = 本数据块中已解压、已切分但还没执行的 RDPGFX PDU 字节数之和（按 PDU 头的 `pduLength`）。发送 ack 时读取这个值。
- 不计入：socket 内核缓冲、TLS 和 bufio 里尚未解析的字节、drdynvc 尚未拼完的分片。这些字节量无法按图形消息归类，硬算只会给出错误数值。
- 计数为 0 或无法确定时填 `0`（未知）；大于 0 时填实际值，上限钳制到 `0xFFFFFFFE`，避免撞上暂停哨兵。读循环同步处理，大多数 ack 会发 0，这是预期结果。
- 不发 `SUSPEND_FRAME_ACKNOWLEDGEMENT`。关闭确认后服务端不再按客户端节奏发帧，弱网时会堆积。
- `totalFramesDecoded` 为连接以来处理完的 EndFrame 数，`frameId` 原样回填。

**UI 背压（客户端内部，与协议字段无关）**：

UI 会合并更新：`screen.commit` 多次提交只排一次 `drain`，`videoFrame` 用 `vidPosted` 合并，只保留最新画面。所以不能"每次回调 +1、每次呈现 -1"，三次回调可能只被消费一次，计数永远归不了零。`showVideo` 和 `drain` 也只是准备状态，真正绘制在 `Layout`/`draw`，而 `Layout` 还会被调用来做测量。因此改用**序号 + 水位**：

*序号*
- 每个连接（每个 `rdp.Client`）维护单调递增的 `uint64` 逻辑帧序号 `submitted`，从 0 开始，和 `frameId` 无关。一个 EndFrame 如果向 UI 提交了画面（调用过 `OnUpdate` 或 `OnVideoFrame`），在这些回调**返回之后**把 `submitted` 原子加 1。没有可见变化的 EndFrame 不加。
- 零拷贝和合成两种模式共用同一个序号，模式切换不重置。ResetGraphics、surface 重建也不重置。

*呈现水位*
- `rdp.Client` 公开两个方法：`SubmittedFrames() uint64`（原子读）和 `FramesPresented(seq uint64)`。后者把 `presented` 原子更新为 `max(presented, seq)`：`seq ≤ presented` 是重复或过期上报，忽略；`seq > submitted` 是调用方错误，忽略并在诊断里计数；`Close` 之后调用为空操作。
- `pending = submitted - presented`。被合并或替换掉的旧帧随水位前进自然退役：画出序号 3 就意味着 1、2 不会再单独显示，不需要逐帧退役。
- `session.Client` 暴露 `PresentationSeq() (uint64, bool)` 和 `FramesPresented(uint64)`，内部对 `remote` 做接口断言，rfb 返回 `false` 或为空操作。`screen.attach` 保存的是这个具体 `session.Client`，而每次 `dial` 都会新建 `screen`，所以旧连接的上报到不了新连接。

*UI 何时上报*（在 `screen.Layout` 中）
1. 只在 `gtx.Source.Enabled()` 的绘制 pass 里处理；测量调用不上报。
2. 进入 `draw` 前先读 `n := PresentationSeq()`。
3. 在 `s.mu` 下确认 UI 已消费到最新提交：`!s.posted && !s.vidPosted`，并且最近一次 `drain` 没有因为 `stale` 或 `TryLock` 失败而提前返回（`drain` 新增 `ready` 标志：成功时置位，提前返回时清除）；同时 `draw` 本次确实画了内容（`s.scale != 0`，有 surface 或 tiles）。
4. 满足条件就在 `draw` 之后调用 `FramesPresented(n)`。正确性依据：序号 ≤ n 的帧，其回调都已在读取 n 之前返回，画面已存进 `screen`（合成模式下共享的 framebuffer 只会更新）；第 3 步排除了"新画面已存入、但 UI 还在画旧模式或旧 tiles"的情况。这里的"呈现"指已把绘制指令写进本帧的 ops，不等 GPU present 完成。

*ACK 调度*
- 每个 EndFrame 处理完都生成一条 ack 记录：`frameId`，以及当时的 `totalFramesDecoded`。`queueDepth` 按上文规则在**实际发送时**计算。
- 推迟队列为空且 `pending < MaxPendingFrames` 时立即发送；否则追加到队尾。只要队列非空，后续 ack 一律排队，保证按**到达顺序** FIFO 发出。不按 frameId 排序，因为 frameId 是 32 位，会回绕。
- 出队条件：`FramesPresented` 使 `pending < MaxPendingFrames` 时，一次性按 FIFO 发完整个队列。`FramesPresented` 只做原子更新，再向容量 1 的通道发非阻塞信号；真正的发送在 ack 协程里做，写操作走共用的写锁。
- 超时：队首 ack 入队满 100 ms 仍未发出时，ack 协程只发**队首一条**，然后为下一条重新计时。这样即使 UI 完全不画（最小化或被遮挡），服务端每 100 ms 至少收到一条确认，不会永久停顿。这只保证会话能继续推进，**不保证**约 10 fps，也不保证 `pending ≤ 2`；实际帧率取决于服务端的未确认帧上限，需要实测。
- 队列上限 64 条。超出时立即按 FIFO 发出最旧的，等于退化成不做背压。ack 永远不丢：丢了服务端会一直等。
- 最小化时内存有界：UI 只持有最新一帧（视频最多保留 3 个 CVPixelBuffer），推迟队列 ≤ 64 条，读循环不阻塞，surface 内存受 5.5 的预算约束。
- `Close` 或断线时停止 ack 协程、清空队列，不再发送。
- 诊断面板显示 `submitted`、`presented`、`pending`、当前队列长度、超时补发次数、溢出次数。

*验收用例*（单元测试，用假的 UI 驱动）
- 三个逻辑帧回调被合并成一次 drain、一次绘制后，`pending` 归零。
- 只有测量调用（`Enabled()==false`）时 `presented` 不变。
- `drain` 因 stale 或 TryLock 失败提前返回时不上报。
- 重复上报、倒退的序号、大于 `submitted` 的序号、`Close` 之后的上报都无效；旧连接的 `screen` 上报不影响新连接。
- UI 一直不画：队列不超过 64，超时每 100 ms 补发一条，读循环不阻塞，`Close` 能及时退出（不死锁）。
- frameId 从 `0xFFFFFFFE` 回绕到 0、1：仍按到达顺序发出。
- 零拷贝和合成模式交替时序号连续、水位正确。

- QoE 帧确认（`RDPGFX_QOE_FRAME_ACKNOWLEDGE_PDU`）只在 10.x 能力集下有效，第一期不发。

### 5.4 AVC 解码和零拷贝

AVC420 的 `RFX_AVC420_BITMAP_STREAM` 包含 metablock（区域矩形 + 量化/质量）和一段 Annex-B H.264。解析后：

1. `video.SplitAnnexB` 切 NAL，交给 per-surface 的 `video.Decoder`（surface 尺寸按 16 对齐，SPS 变化时 `Decoder` 自动重建会话）。
2. 解码回调拿到 `video.Frame`（BGRA、IOSurface）。

关键问题：Windows 的 AVC420 是**混合模式**。同一 surface 上，服务端常用 H.264 编码运动区域，用 ClearCodec/Planar 编文字和 UI。H.264 参考帧里那些区域的像素是旧的或不准确的。所以 compose 层维护每个 surface 的状态：

| 模式 | 条件 | 画面来源 |
|---|---|---|
| 零拷贝（video） | surface 映射到输出原点且尺寸覆盖输出；自上一次"全 surface AVC 帧"以来没有非 AVC 命令写入该 surface | 直接把 VT 的 IOSurface 交给 `OnVideoFrame`，UI 走现有 `showVideo` 路径 |
| 合成（composite） | 其余情况 | surface 在 CPU 内存（`frame.Framebuffer`），AVC 帧只拷贝 metablock 的区域矩形，从 `Frame.Pix` 拷入；其他编码直接写；按矩形调 `OnPixels`，帧末 `OnUpdate` |

切换规则：

- 零拷贝 → 合成：帧内出现任何非 AVC 写命令。切换前把当前 VT 帧整幅拷进 framebuffer 作为底图（只发生在切换时，一次 4K 拷贝约 3 ms）。
- 合成 → 零拷贝：连续 N=30 帧只有 AVC 命令，且这期间 AVC 区域矩形的并集覆盖了全 surface（说明 H.264 参考画面已与屏幕一致）。
- 合成模式下 Decoder 打开 `SetCPUFrames(true)`，零拷贝模式关闭，省掉锁内存的开销。

预期全屏视频、游戏、拖动窗口时以 AVC 为主，静态办公画面会落到合成模式（需在第一期用 Windows 11 默认策略实测确认并记录切换频率）；合成模式的更新量本来就小，CPU 拷贝不是瓶颈。服务端组策略 "Configure H.264/AVC hardware encoding" 可以让 Windows 用硬件编码 AVC420，是否提高 8.1 下的 AVC 比例需实测后再写进用户文档；"Prioritize H.264/AVC 444 graphics mode" 针对 AVC444，第一期不适用。

第一期不处理 AVC444/AVC444v2：5.1 只通告 8.1/8.0，服务端不应发这两种编码；万一收到，按协议错误断开。不能只解其中一个子帧，原因有三：两个子帧由同一编码器产生，必须由**同一个**解码器作为一条流按序解码；`LC=2` 时 `avc420EncodedBitstream1` 装的是 Chroma420 而不是 YUV420，单独显示是错误画面；跳过任一子帧会破坏后续帧的参考关系。

第三期完整实现 AVC444/444v2 时的要求（同时开始通告 10.x）：
- 每个 surface 一个 `video.Decoder`，`LC=0` 时依次送入 stream1、stream2；`LC=1` 只送 YUV420；`LC=2` 只送 Chroma420。
- 解码输出改为 YUV 平面（NV12 / 420v），不再要 BGRA。按 3.3.8.3.3 的规则把最近的 YUV420 视图与 Chroma420 视图合成 4:4:4 后转 BGRA，用 Metal 计算着色器完成；`LC=2` 的结果与之前的 YUV420 视图合成后才能显示。
- 先有 Metal 合成路径和 Windows 实测，再在能力集里打开 10.x。

`video.Decoder.Decode` 原来每帧 `make` 一个长度前缀缓冲，第 0 期已改为 Decoder 复用缓冲，组包部分达到 0 allocs/op（Mac 媒体路径同样受益）。完整硬解的分配不在零分配范围内，见 5.8。

### 5.5 非 AVC 编码

服务端在协商出的能力集下可以使用下列任一编码，第一期全部实现：

| 命令/编码 | 第一期 | 说明 |
|---|---|---|
| SolidFill、SurfaceToSurface、SurfaceToCache、CacheToSurface、EvictCacheEntry | 是 | 规则见下文「位图缓存」；第一期不发 CacheImportOffer（没有磁盘持久缓存），所以也不会收到 CacheImportReply |
| Uncompressed | 是 | |
| Planar | 是 | 含 RLE 平面、alpha 平面 |
| ClearCodec | 是 | 文字主力编码；残差、带、子码流（NSCodec 风格 RLEX），实现约 800 行，必须 benchmark |
| RemoteFX（`CAVIDEO`，MS-RDPRFX） | 是 | 8.0/8.1 无法关闭；RLGR 熵解码 + 量化 + DWT 反变换 + YCbCr→BGRA，64×64 tile |
| RemoteFX Progressive（`CAPROGRESSIVE`） | 是 | 同样无法关闭；在 RemoteFX 的组件上加 tile 的渐进细化（RFX_PROGRESSIVE 的 upgrade 层），需要为每个 surface 保存每个 tile 的系数状态 |
| Alpha | 是 | 光标/阴影少量出现 |

**位图缓存**（MS-RDPEGFX「Bitmap Cache」ADM 元素）

缓存的内容由服务端管理，客户端**不得**自行淘汰：服务端随时可能用 CacheToSurface 引用它认为仍然有效的槽，本地私自释放会让画面出错。

- 容量档位：能力集带 `SMALL_CACHE`（当前实现的 8.1/8.0 都已带）时为 16 MB、最多 4096 槽；不带时 8.x 为 100 MB、最多 25600 槽。连接期间以 `CAPS_CONFIRM` 中确认的 flags 为准选择档位，第一期固定为 16 MB / 4096 槽。
- 槽号从 1 开始，范围 `1..maxSlots`；越界视为协议错误断开。
- `SurfaceToCache` 写入一个已占用的槽：覆盖，先从总量中减去旧位图的字节数，再加新的。槽内 `[]byte` 容量足够就复用，否则重新分配。
- `EvictCacheEntry`：释放该槽并扣减字节数。槽为空时按协议错误断开：说明本地缓存状态已与服务端不一致，继续运行只会画错。
- `CacheToSurface` 引用空槽：协议错误断开，不画任何内容。
- 字节数按缓存位图的 BGRA 数据计（宽 × 高 × 4）。任何一次写入后总量超过档位上限（16 MB）都视为服务端违反规范（规范要求所有在用槽的总大小 MUST NOT 超过缓存容量），断开并给出可读错误。不做 LRU，也不静默丢弃。
- 生命周期：GFX 动态通道关闭、断线或 `Close` 时释放全部缓存。`ResetGraphics` 是否清空缓存按规范对该消息的处理条款执行：规范没有要求清空就保留；实现时在代码注释里引用条款号。
- 缓存只存像素，不引用 surface 内存。

**内存预算**（三类分开统计，互不挪用）：

| 类别 | 上限 | 超限处理 |
|---|---|---|
| 位图缓存 | 由协议档位决定：16 MB（`SMALL_CACHE`），不带时 100 MB | 服务端违规，断开 |
| surface（CreateSurface 的 BGRA 内存，含离屏 surface） | 初始 256 MB，实测后调整 | 断开并提示"远端图形内存超出客户端上限"，不静默丢弃 surface |
| Progressive tile 状态（每个 tile 的系数、量化与 upgrade 进度） | 初始 128 MB；按 tile 懒分配，DeleteSurface 时连同 surface 释放 | 同上 |

AVC 解码器内部和 VT 输出的 CVPixelBuffer 是原生内存，不计入上面三项，在诊断里单独显示数量。

Quality 映射：

- `auto` / `smooth`：8.1 带 `AVC420_ENABLED`，走 5.4。
- `clear`：8.1 不带 `AVC420_ENABLED`。服务端改用 RemoteFX/Progressive/ClearCodec/Planar，画质由服务端决定，Progressive 会逐步细化，但不保证无损。编辑器里 RDP 的这一档文案改为"不使用 H.264"，不沿用 VNC/Mac 的 "Lossless"。

RemoteFX/Progressive 的性能要求：
- tile 级并行，worker 数 = `GOMAXPROCS`，一帧内的 tile 互不依赖；系数缓冲、RLGR 状态按 worker 复用，满足 5.8 的 0 allocs/op。
- 基准：1920×1080 整帧 RemoteFX 解码、4K 整帧 Progressive 首层 + 一次 upgrade 层。目标 Apple M4 上 1080p 整帧 < 16 ms（目标值，待实测）；第一期不写汇编/SIMD，不达标时再评估。
- 正确性：用 MS-RDPRFX 附录的样例和 FreeRDP 测试数据比对输出（只比对数据，不引入代码）。

**非 Apple 平台**：`video` 返回 `ErrUnsupported` 时 `AVC` 自动关闭，只靠上面的 CPU 编码工作，协议功能完整，但不做任何性能承诺。第一期的验收只覆盖 macOS/iPadOS；其他平台只要求 `CGO_ENABLED=0 go build ./internal/rdp` 和单元测试通过。

RDP 没有客户端控制码率的接口，所以不复用 Mac 的 `VideoPreset`；带宽由网络自动检测（5.6）驱动服务端自己调节。

### 5.6 网络自动检测

实现 MS-RDPBCGR 2.2.14 的 auto-detect 应答：RTT Measure Request → Response、Bandwidth Measure Start/Payload/Stop → Results、Network Characteristics Result。服务端根据结果选择编码质量与帧率，这是不写一行码率控制就能在 Wi-Fi/WAN 上表现正常的前提。客户端统计（RTT、带宽）写入连接信息面板（`session_rates.go` 已有接收速率展示）。

### 5.7 光标

fast-path 指针更新（Color/New/Large/Cached/Position/Hidden/Default）解码成 `*image.RGBA` + 热点，调 `OnCursor`，缓存按 `pointerCacheSize`（通告 25）保存。`Hidden` 发一个 1×1 透明图。远端光标模式与 Mac 一致，由 UI 本地绘制，避免光标跟随延迟。

### 5.8 零分配的测量边界

第 0 期在 Apple M4 上测得：组包 `BenchmarkAccessUnit` 为 0 B/op、0 allocs/op；完整硬解 `BenchmarkDecodeSteadyState`（320×240，关闭 CPU 像素）为 1817 B/op、61 allocs/op。剩下的分配来自 purego v0.11.1：`RegisterFunc` 生成的函数每次调用都走反射（`reflect.unsafe_New`、`bundleStackArgs`），`NewCallback` 的回调入口 `callbackWrap` 也会分配。这些分配与帧尺寸无关。

验收边界据此划分：

1. **Go 自有代码，要求 0 allocs/op**：fast-path/X.224 切帧、drdynvc 重组、ZGFX、GFX 命令解析、SolidFill/Cache/Planar/ClearCodec/RemoteFX/Progressive 写入、AVC 组包（`BenchmarkAccessUnit`）、合成模式的区域拷贝。每项一个基准，`-benchmem` 不为 0 即不通过。组包的 0 分配只代表组包，不能当作整条解码管线的结论。
2. **原生调用边界，只设上限**：`BenchmarkDecodeSteadyState` 每帧 ≤ 64 allocs、≤ 2 KiB（当前 61 / 1817 B），超出即视为回归。不要求为 0，理由：60 fps 时约 3.7k 次、110 KiB/s 的短命小对象，与每帧几 MB 的像素数据相比，对 GC 的影响可以忽略；第 1 节的帧耗时和 CPU 指标才是验收依据。
3. **何时再压缩原生调用的分配**：只有当第 1 期真实会话（1440p60 / 4K30）的 pprof 显示 GC 占 CPU > 2%，或 GC 停顿进入 p99 帧耗时，才做下面的优化，不预先投入：
   - 热路径上每帧都会调用的 VT/CM 函数（`CMBlockBufferCreateWithMemoryBlock`、`CMBlockBufferReplaceDataBytes`、`CMSampleBufferCreateReady`、`VTDecompressionSessionDecodeFrame`、`CFRelease`）从 `RegisterLibFunc` 绑定改成 `purego.SyscallN(fn, uintptr...)` 直接调用，绕开反射，参数全部转成 uintptr（指针参数注意保活，用 `runtime.KeepAlive`）。预计可去掉大部分调用侧分配，基准目标 ≤ 16 allocs/op。
   - 回调侧 `callbackWrap` 的分配在 purego 内部，不改上游消除不了。绕开它需要自写汇编或 cgo 回调入口，或者改成 output handler 的异步解码，后者还会改变同步解码与帧确认的时序（5.2/5.3）。代价大于收益，不做；只要求回调内的 Go 代码保持 0 分配。
   - 每次优化必须同时给出前后 `BenchmarkDecodeSteadyState` 数字和真实会话的 GC 占比。

## 6. 连接、安全与认证

### 6.1 连接序列

```text
TCP → X.224 Connection Request（requestedProtocols = HYBRID | SSL）
    → X.224 Confirm → TLS 握手 → CredSSP(NTLMv2) → [HYBRID_EX: Early User Authorization Result]
    → MCS Connect-Initial（GCC: Core/Security/Network/Cluster/MonitorEx）
    → Erect Domain / Attach User / Channel Join（I/O、用户、drdynvc、cliprdr、rdpsnd）
    → Client Info PDU（自动登录、性能标志）
    → Licensing（处理 STATUS_VALID_CLIENT；需要许可证时走 New License Request 的最小实现）
    → Demand Active / Confirm Active → Synchronize / Control / Font List
    → 收到 Font Map 后进入 Run 循环
```

`MIRAGE_CONNECTION_DIAGNOSTICS=1` 时按阶段打日志，格式与 rfb 的 connection_diagnostics 一致，方便对比定位卡在哪一步。

性能标志（Client Info `performanceFlags`）：默认开启 `FONT_SMOOTHING | DESKTOP_COMPOSITION`，关闭壁纸和菜单动画；`low_data` 情况由自动检测交给服务端，不在客户端固定。

### 6.2 TLS 与证书

Windows RDP 证书绝大多数自签。采用 TOFU：首次连接计算叶证书 SHA-256，回调 `OnCertificate` 让用户确认；之后不一致时再次询问并明确提示"证书已变化"。不提供"总是忽略"。TLS 最低 1.2。CredSSP 要求把服务端公钥（SubjectPublicKey）绑定进 `pubKeyAuth`，防中间人，必须实现，6.0 版本以上用 `ClientServerHashMagic` 哈希方式。

### 6.3 NLA

`rdp/nla` 实现 CredSSP（TSRequest ASN.1 DER，版本 6）+ NTLMv2：NEGOTIATE/CHALLENGE/AUTHENTICATE、MIC、`SEAL`/`SIGN`（RC4 + HMAC-MD5）用于 `pubKeyAuth` 与 `authInfo`。只依赖 `crypto/*` 和 `golang.org/x/crypto/md4`（新依赖，`x/crypto` 与现有 `x/net` 同源）。RC4 用标准库 `crypto/rc4`。

服务端关闭 NLA 时（只给 SSL）也允许连接，账号密码通过 Client Info 自动登录；不支持标准 RDP 安全层（RC4 明文加密）——直接报错，提示开启 NLA。

## 7. 输入

### 7.1 键盘

UI 发 X keysym。`rdp/scancode.go` 维护 keysym → (scancode, extended) 表，覆盖 US 布局全部物理键、功能键、方向键、小键盘、修饰键（左右区分，`XKSuperL` → 0x5B extended）。

- 有扫描码的键：fast-path `TS_FP_KEYBOARD_EVENT`。远端使用自己的键盘布局和输入法，Ctrl+Space / Win+Space 等切换输入法的组合键（`InputSwitchKey`）能直接生效。
- 没有扫描码的字符（例如 UI 软键盘输入的中文、é）：`TS_FP_UNICODE_KEYBOARD_EVENT`，按 UTF-16 码元发送，down/up 成对。
- `KeyboardLayout` 默认 0x409；Windows 以客户端布局为初值，用户在远端切换输入法后由远端处理，不用跟踪。
- 断开或失焦时释放所有按下的键（与 rfb 的 `releaseKeys` 一致），并在获得焦点时发 `TS_FP_SYNC_EVENT` 同步 CapsLock/NumLock 状态。

### 7.2 鼠标与滚动

- `PointerEvent(buttons, x, y)`：和上次按键掩码比较，生成 move / down / up 事件。左、中、右走 `TS_FP_POINTER_EVENT`；4/5 键走 `TS_FP_POINTER_X_EVENT`。
- 坐标是远端桌面像素，UI 已经按画面换算，`rdp` 只裁剪到桌面范围。
- `SmoothScroll()` 返回 true。`Scroll(dx, dy)` 把像素增量累加，满 `WHEEL_DELTA/k` 像素发一次 `PTRFLAGS_WHEEL`（或 `HWHEEL`），带符号的 `rotation` 可以小于 120 —— Windows 10+ 支持高精度滚轮，k 取 1 像素 = 4 单位，触控板滚动不会一格一格跳。
- 指针移动由 `session.Input` 合并，不在 `rdp` 内再做节流。

## 8. 测试与诊断

- **单元测试**：PER/BER/GCC 编解码用规范附录里的字节样例；NTLMv2 用 MS-NLMP 4.2 的测试向量；ZGFX、Planar、ClearCodec、RemoteFX、Progressive 用规范示例与手工构造的 round-trip；帧确认测试覆盖 `queueDepth` 的 0/实际值/钳制，以及 5.3 列出的背压验收用例；缓存测试覆盖槽覆盖、EvictCacheEntry、引用空槽、越界槽号、超过 16 MB 断开、通道关闭后清空，以及缓存接近上限时服务端仍能引用所有未淘汰的槽。
- **抓包回放**：`MIRAGE_RECORD` 记录 TLS 解密后的服务端字节流；`cmd/replay` 加 `-proto rdp`，从 Font Map 之后的流重放 GFX 解码，不连服务器就能复现画面问题和做 benchmark。
- **Benchmark**（`bench_test.go`，与 rfb 现有基准同风格）：fast-path 切帧、ZGFX 解压 1MB、ClearCodec 4K 文字画面、Planar 4K、RemoteFX 1080p 整帧、Progressive 4K 首层 + upgrade、AVC 合成模式区域拷贝。Go 自有代码的基准要求 `-benchmem` 0 alloc/op；完整硬解基准按 5.8 的上限检查。
- **集成**：没有 fake RDP 服务器。本地用 Windows 11 VM（UTM/Parallels）和 xrdp ≥ 0.10（支持 GFX H.264，Linux 容器里可跑）两类服务端各测一遍；`cmd/probe` 增加 RDP 模式，打印协商出的协议、GFX 版本、编码统计、RTT。
- **性能验收**：用 `MIRAGE_PPROF` 采 CPU/heap，在 1440p 全屏视频场景下对照第 1 节指标；连接信息面板显示 GFX 模式（零拷贝/合成）、帧率、发出的 `queueDepth`、UI `pending`、推迟的 ack 数、缓存/surface/Progressive 三类内存用量、RTT，方便肉眼判断。

## 9. 分期

| 期 | 内容 | 完成标准 |
|---|---|---|
| 0（已交付） | `internal/frame` 抽 Framebuffer；session 接口化；`video.Decoder` 复用组包缓冲 | 现有测试全过，`go test -race ./...` 干净，行为无变化；组包 0 allocs/op，完整硬解 ≤ 64 allocs/op（实测 61） |
| 1（进行中，未完成：已有切帧、X.224、TLS/NLA、MCS、激活、drdynvc、ZGFX、GFX 能力与帧确认编码；图形解码、合成、背压调度、输入及 Windows 验收未做） | 连接序列、TLS/TOFU、NLA、fast-path 输入输出、drdynvc、GFX 8.1/8.0（AVC420 + SolidFill/Cache/Planar/ClearCodec/Uncompressed/Alpha/RemoteFX/Progressive）、零拷贝/合成、帧确认与 UI 背压、自动检测、光标、错误信息；验收通过后 UI 放开 RDP | 连 Windows 11 / Server 2022 可用，实测确认服务端选中 8.1 并发出 AVC420；第 1 节指标在真实会话中实测达标，并附 pprof 的 GC 占比 |
| 2 | MS-RDPEDISP 动态分辨率（窗口缩放后重设远端桌面）、cliprdr 文本剪贴板、rdpsnd（PCM，AAC 视服务端）、自动重连（Auto-Reconnect Cookie） | 窗口调整 1 s 内远端跟随；剪贴板双向 |
| 3 | RDPGFX 10.x 能力集 + AVC444/AVC444v2（同一解码器按序双子帧、LC 分支、Metal 合成 4:4:4）、QoE 帧确认、MS-RDPEUDP 可靠/有损 UDP 传输、多显示器、Kerberos、RD Gateway | 按需求排 |

## 10. 风险

- **ClearCodec 正确性**：规范细节多，错误表现为文字花屏。缓解：严格按 MS-RDPEGFX 3.3.8 实现，用 FreeRDP 的测试样例比对输出（只比对数据，不引入代码）。
- **混合模式频繁切换**：如果服务端在 AVC 与 ClearCodec 之间高频交替，零拷贝↔合成反复切换会产生整幅拷贝。缓解：降级后至少保持 30 帧（即 5.4 的 N），并在诊断面板统计切换次数。
- **VT 会话重建**：服务端在分辨率变化时 ResetGraphics，必须销毁并重建所有 surface 和 Decoder，UI 的视频 surface 也要随 `OnResize` 重置，否则会显示旧尺寸的 IOSurface。
- **非 Apple 平台**：`video` 在其他平台返回 `ErrUnsupported`，此时 `AVC` 自动关闭，走 5.5 的纯 CPU 编码，性能目标只对 Apple 平台承诺。
- **只通告 8.1 的影响**：Windows 11 / Server 2022 选 8.1 时是否仍积极使用 AVC420、混合比例如何，规范不保证，第一期必须实测。如果服务端在 8.1 下几乎不发 AVC，高性能目标就要依赖第三期的 10.x + AVC444。
- **RemoteFX/Progressive 的 CPU 开销**：纯 Go 无 SIMD，4K 整帧可能超出帧预算。缓解：tile 并行；不达标时评估汇编实现 DWT/颜色转换。
- **Darwin 专属 socket 选项**：README 提到 rfb 媒体传输用 `SO_REUSEPORT` 影响交叉编译；`rdp` 不使用平台专属 socket 选项，保持可在其他平台构建。
