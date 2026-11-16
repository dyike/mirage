# Mirage

Mirage 是纯 Go 原生远程桌面客户端，界面使用 Keel，支持 macOS 屏幕共享、VNC、Windows 远程桌面（RDP）和 SSH 终端。RDP 只在 Windows 11 上验证过，支持 NLA、H.264 硬解、动态分辨率、剪贴板文本、音频和断线重连；已知限制见 [RDP 实现记录](docs/rdp-implementation.md)。

## 代码组织

这是应用程序，不是供其他项目导入的 SDK。实现包全部放在 `internal` 中，由 Go 的导入规则限制模块外访问；可执行入口放在 `cmd` 下。这个边界参考 [Go 官方模块布局建议](https://go.dev/doc/modules/layout)，包名按实际职责选择，参考 [Google Go 包命名规范](https://google.github.io/styleguide/go/decisions#package-names)，不是套用一份“Google 统一目录模板”。

```text
cmd/
  mirage/main.go             原生应用入口
  probe/main.go              协议诊断入口
  replay/main.go             录制流重放入口
  fakevnc/main.go            本地测试服务器
internal/
  app/                       参数解析、依赖组装、窗口生命周期
  ui/                        原生页面、弹窗、画面渲染、键盘和触控
  connection/                连接档案、协议与画质选项、连接 ID
  session/                   建连、会话配置、异步输入发送
  store/                     连接档案、偏好和缩略图持久化
  credentials/               系统凭据存储
  discovery/                 Bonjour / mDNS 与局域网远程桌面发现
  tunnel/                    进程内 WireGuard 隧道（用户态协议栈）与配置解析
  rfb/                       RFB 握手、认证、编码和 Apple 协议扩展
  ssh/                       SSH 认证、主机密钥验证、PTY 与 shell 通道
  rdp/                       RDP 认证、会话、GFX 图形引擎、剪贴板与音频通道
  frame/                     协议与渲染器共用的 RGBA 帧缓存
  audio/                     音频播放
  video/                     硬件视频解码、帧和缓冲区生命周期
  probe/                     诊断命令的共享实现
keel.json                    打包入口为 ./cmd/mirage
```

没有 `backend` 总包，也不建立 `model`、`common`、`utils` 之类的杂物包。存储、凭据、发现和会话不再共享一个包的私有变量或依赖。测试随对应职责包放置。

## 依赖规则

- `app` 是组装点，创建存储和凭据服务，注入 `ui.New`，再启动界面生命周期；UI 构造函数不自行打开默认存储、创建系统凭据服务或启动网络扫描。
- `ui` 负责界面和原生事件转换，通过 `session.Client` 操作会话。输入接收接口 `inputSink` 定义在使用它的 UI 包；`session.Input` 提供实际发送队列。
- `session` 依赖连接档案、RFB、共享帧缓存和视频帧 API，通过 `remote`、`inputTarget` 接口管理会话与输入，不依赖 UI、持久化、凭据或设备发现。会话可以经由 `tunnel.Tunnel` 拨号，隧道由 UI 启动并在会话结束后释放。
- `store` 和 `discovery` 只依赖连接档案；`store` 另外保存不含密钥的 WireGuard 配置。`credentials` 和 `tunnel` 不依赖其他应用实现包。
- `rfb` 依赖共享帧缓存和音视频实现，不依赖会话管理、存储或 UI；`rdp` 与 `rfb` 平级，协议包互不引用。`frame` 只依赖标准库；`connection`、`audio`、`video` 不反向依赖上层。

UI 使用 `frame.Framebuffer` 读取帧缓存，并可读取 RFB 显示器信息、认证错误和按键常量，但不能调用 RFB 建连接口、创建协议客户端或构造协议配置。帧缓存只有一份类型定义，不设置协议包别名；数据适配不等于把握手、鉴权和报文编码写进 UI。

## 线程与画面

桌面系统的会话界面使用独立顶栏，显示、缩放、输入和连接信息以右侧浮层打开，覆盖画面但不改变远程画面的尺寸或缩放。浮层按窗口可用高度展示内容，超出时才滚动。左上角可折叠菜单；Special keys 按需展开 Esc、系统组合键和 F1–F12，断开连接按钮始终保留。窄窗口中的工具和按键可以横向滚动。手机和 iPad 继续使用悬浮工具条和触控键盘布局。

桌面端远程画面使用直接按键输入；Windows 聚焦远程画面后按美式英文物理键位发送按键，本地输入法不参与远程输入；中英文切换由远程 Mac 的输入法处理。`Ctrl+C` 中断远程终端程序，Windows 键对应 Mac 的 Command，因此 `Win+Q` 退出远程应用，`Win+C/V` 复制和粘贴。离开远程画面后，键盘交回本地应用。Mac 沿用远程焦点内的 Roman 输入源限制。Windows/Linux 使用 `Ctrl+,`、Mac 使用 `⌘+,` 打开应用设置，设置和隐私页右上角的 X 关闭设置且不保存修改。移动端不启用这些快捷键和关闭按钮，保留原有输入法行为。

连接期间也可通过左上角的侧栏按钮查看连接列表，搜索名称、主机、分组或协议。左侧导航沿用首页的折叠偏好，以覆盖方式展开，当前连接始终可见。支持新建连接和打开设置；选择其他主机后需点击“Switch connection”才会结束当前连接并开始认证。桌面连接仍只保留一个活动会话；SSH 支持多个独立 Tab。SSH 侧栏中的其他 SSH 主机可通过 Open in new SSH tab 打开；切换到桌面协议时会结束所有 SSH Tab。

网络回调在工作线程执行；UI 通过 `core.Update` 在帧锁内更新状态。共享帧缓存继续使用读写双方约定的锁，硬件视频继续通过原生缓冲区绘制。此次结构调整不增加图像序列化或帧拷贝。

Mac 的 `Auto` 优先协商 HEVC/H.264 视频流。识别为外网时，初始视频码率上限为 3 Mbit/s；持续丢包或排队延迟升高时，依次降到 1.8、1、0.6 Mbit/s。局域网默认不限码率，但检测到拥塞后也会进入降档流程，以应对 VPN、转发连接被误判为本地网络的情况。服务端 8 秒内未返回媒体端口，或视频接收启动后 8 秒仍没有解码首帧时，客户端回退到 RFB；降档和重新协商不会重置首帧期限。已经正常出图的视频发生卡顿时，仍先尝试降档，最低档仍无法恢复则回退。连接信息中的 `Bitrate limit` 是协商上限，`Receive` 是视频、音频和 RFB 的总接收速率，两者不必相等。

Windows amd64/arm64 使用系统 Media Foundation + D3D11 解码 HEVC/H.264，不依赖 CGO 或 FFmpeg。HEVC 需要系统已安装可用的 HEVC 解码扩展及支持该格式的显卡驱动。只有收到 D3D11 解码表面后，连接诊断才标记为硬解；不支持时保留错误原因并沿用 RFB 回退流程。颜色转换优先在 D3D11 视频处理器上完成，驱动不支持时回退到 CPU 转换。连接信息显示转换方式和帧输出耗时；Windows 当前仍将最终 BGRA 图像读回帧缓存，尚未实现零拷贝显示。

Windows 的“Remember password”使用当前用户的 Windows 凭据管理器，密码不会写入连接 JSON。旧版 Windows 未实现凭据存储，旧连接需要重新输入一次密码并启用记住密码。

Mac 音频为 AAC-ELD（48 kHz 双声道）。iOS/macOS 使用系统 AudioQueue；Windows/Linux amd64、arm64 内置原生 FDK AAC 解码库并通过 purego 调用，再交给 Oto 播放；Android 使用系统 MediaCodec 解码并交给现有输出设备。Windows/Linux 音频不需要 CGO、WASM 或用户另外安装 DLL；Android 仍沿用应用已有的 NDK/CGO 构建链。原生解码库的源码、许可证和重建方法见 [AAC-ELD 说明](internal/audio/internal/eldcodec/README.md)。连接信息区分“收到音频”和“实际播放”，系统没有报告音量时不会显示为 0%。

物理键盘（含蓝牙键盘）的方向键在共用输入层显式接收，避免 iOS/Android 将其用作本地焦点导航；保留按住重复、修饰键组合和松开事件。

RDP 的 AVC420/H.264 根据本机解码器探测结果启用：Apple Silicon Mac/iOS 使用 VideoToolbox，Windows amd64/arm64 使用 Media Foundation/D3D11，Android 使用 MediaCodec；Linux amd64/arm64 使用 GStreamer 的 VA-API、NVDEC 或 V4L2 硬件解码插件，Intel Mac 使用 GStreamer `vtdec_hw`。Linux/Intel Mac 需要安装 GStreamer 核心、app/video 库、`h264parse` 和对应硬件插件及驱动；不使用会静默选择软解的 `decodebin`。缺少可用后端时不通告 AVC，并在连接信息中显示原因。Windows/Android/Linux/Intel Mac 允许硬解后通过 CPU 帧缓存合成，Apple ARM64 保留原生缓冲区显示；ClearCodec、Progressive 等桌面编码仍由 CPU 处理。信息面板按解码器实际报告区分硬解、软解及硬件状态未知，不会因使用帧缓存而把 GPU 解码标为 CPU。

可在 Windows GPU 机器上运行实际硬解测试（包含分辨率切换、颜色和末帧检查）：

```powershell
$env:MIRAGE_TEST_WINDOWS_VIDEO = '1'
go test ./internal/video -run '^TestMF' -count=1 -v
```

## SSH

SSH 顶部的“+”打开新 Tab，可以选择已保存的主机，也可以新建 SSH 连接。不同 host 可以同时连接，同一 host 也可打开多个独立 shell。切换 Tab 保留各自的终端输出、滚动位置和连接；× 和 Disconnect 只关闭对应 Tab。断线或 shell 退出后保留输出，点击 Reconnect 创建新会话。移动端会申请后台执行时间；额度耗尽后不主动关闭 SSH，返回时尽量继续原来的 shell。系统暂停或网络中断仍可能导致连接失效。

新建连接时选择 SSH，填写主机和用户名；默认端口为 22，也可填写 `server.example.com:2222`。Authentication 可选择 Password、Private key 或 Kerberos。私钥登录填写本机文件路径，例如 `~/.ssh/id_ed25519`。加密私钥在 Password 中填写解锁口令，未加密私钥可留空。Remember password 将密码或私钥口令保存到系统凭据库；私钥内容不写入连接档案，连接时读取指定文件。

Kerberos 在应用内完成类似 `kinit` 的取票流程，适用于 iPad、手机和桌面端：

1. 选择 Kerberos，Username 填远程系统的登录用户名，Principal 填 `alice@EXAMPLE.COM`；两者可以不同。
2. 将 Mac 上 `krb5.conf` 的完整内容粘贴到配置框，至少包含 `[libdefaults]` 和 `[realms]`，并为使用的 realm 显式填写 `kdc`。若原文件使用 `include` 或 `includedir`，需先合并内容。
3. Password 填 principal 的密码。应用向 KDC 获取票据，再通过 SSH `gssapi-with-mic` 登录；服务器需要开启 GSSAPI 认证。
4. 使用 IP 或别名连接时，Service host 填服务 principal `host/server.example.com@EXAMPLE.COM` 中的 `server.example.com`。留空时使用 SSH 主机名。

```ini
[libdefaults]
 default_realm = EXAMPLE.COM
[realms]
 EXAMPLE.COM = {
  kdc = kdc.example.com:88
 }
[domain_realm]
 .example.com = EXAMPLE.COM
```

KDC 使用 TCP，沿用 SSH 连接的直连或 WireGuard 通道，取消连接也会终止 KDC 请求。配置和 principal 随连接保存；密码仅在启用 Remember password 时进入系统凭据库。每次连接重新取票，认证完成后释放内存中的票据，不读取 Mac 的系统票据缓存，也不向远程主机委派凭据。当前支持 principal + 密码；不支持 keytab、PKINIT 或企业 SSO 扩展。配置、取消和 KDC 转发已通过本地测试，真实 KDC 与 iPad 登录仍需联调。

首次连接以及服务器主机密钥变化时，需要核对并确认 SHA-256 指纹。确认后指纹保存在该连接中；修改主机地址会清除旧指纹。SSH 复用连接的直连或 WireGuard 设置。

终端默认字号为 16，在应用全局设置 Settings → SSH Terminal 中用 A− / A+ 在 12–28 之间调节，点击字号恢复默认。Dark / Light 切换深浅背景；点击 Save 后字号和主题保存在本机，并应用于所有 SSH Tab。Cancel 或关闭设置不会保存修改。低对比度的 ANSI 和真彩色文字会自动调整前景色，改善深蓝字、灰字和同色前景背景的可读性。

终端支持交互式 shell、ANSI 颜色、中文显示、方向键、Tab、Ctrl+C、F1–F12 和窗口尺寸同步。滚轮查看最多 5000 行历史，支持触控板小幅滚动；可拖选当前画面中的文字，Copy screen 复制整屏，Paste 按终端的 bracketed-paste 模式粘贴。Mac 用 ⌘C/⌘V 复制选区和粘贴，其他桌面系统使用 Ctrl+Shift+C/V；Ctrl+C 始终发送到远端。远端程序开启鼠标模式后，点击、拖动和滚轮会转发到程序；按住 Shift 可改为本地选择。中文输入法的预编辑文字留在本地，确认候选词后才发送。Keyboard 按钮可唤起软键盘。选区对应当前显示的内容；画面更新或滚动时会清除选区，避免复制到已经变化的文字。断线不会自动重放命令；重新连接将创建新的 shell。

当前私钥入口为文件路径，尚无移动端文件导入界面；未接入 SSH agent、跳板机或 SFTP。SSH 协议已通过本地测试服务器验证，移动端输入法和真实服务器仍需实际设备验收。

```sh
go run ./cmd/mirage -host server.example.com -user tester -proto ssh
go test -race ./internal/ssh ./internal/session -run 'TestAddress|TestTerminal'
```

## WireGuard

设置页可以导入多个 WireGuard 配置：粘贴 wg-quick 配置（WireGuard 应用、路由器导出的格式），或 Surge 配置里的 `[WireGuard …]` 段落；iOS 上可以用相机扫描二维码。私钥和预共享密钥存进系统凭据库，`tunnels.json` 只保存地址、对端和路由。

隧道运行在 Mirage 进程内（wireguard-go + gVisor 用户态协议栈），不占用系统 VPN，可以和 Surge 等 VPN 应用同时开启。隧道内的 UDP 端口原样保留，macOS 高性能模式往固定端口推流时也能收到；外层只是一条到对端的 UDP 流，代理改写这一层的端口不影响。

每个连接可以选择“默认”“直连”或指定某个配置。默认配置只用于它路由（AllowedIPs）覆盖、且不在本机所在网段内的主机，所以同一个连接在家和在外都能用；`.local` 名称始终直连。

## 开发与测试

### 局域网设备发现

Mirage 同时查询 `_rfb._tcp`、`_rdp._tcp` 的 Bonjour/mDNS 广播，并检测直连 IPv4 局域网中的 RDP、VNC 服务。没有发布 Bonjour 服务的 Windows、Linux 主机也可出现在 Nearby Computers 中；已保存且在线的连接会显示 Connect 按钮，首页只列出尚未保存的发现结果。

主动检测覆盖 TCP 3389、3390、5900、5901，只进行协议识别，不提交账号密码。GNOME 同时开启 Remote Login 和 Desktop Sharing 时，后者可能使用 3390；TigerVNC 等虚拟桌面常使用 5901。检测会校验 RDP 协商响应或 VNC 版本报文，避免把其他开放端口当作远程桌面。

发现结果优先使用 Bonjour 名称；未广播名称的 RDP 服务会尝试读取 TLS 证书中的主机名，其他未命名结果再尝试反向 DNS，解析失败则显示 IP。证书名称仅作为显示标签，不代表已验证设备身份，也不会保存证书信任；实际连接仍使用原有的证书确认流程。名称解析最多额外等待 800 毫秒，已保存连接的自定义名称优先显示。

每次主动检测最多 6 秒、64 个并发连接，每个连接最多 300 毫秒。只检查直连的私有或链路本地 IPv4 网段，跳过回环和点对点接口；大于 `/24` 的网段只检查本机所在的 `/24`，总目标数最多 1024 个。其他端口或跨网段的服务依赖已有的 Bonjour 广播，也可手动添加；仅 IPv6 的服务请手动添加。发现不到设备时，先确认远程桌面服务已开启、防火墙允许连接、设备 IP 未变化。

可显式运行当前局域网的发现测试：

```sh
MIRAGE_TEST_DISCOVERY=1 go test ./internal/discovery -run '^TestLocalDiscoveryIntegration$' -v -count=1
```

### 常规检查

Linux 的 Remember password 使用桌面 Secret Service 密钥环，通过 `secret-tool` 保存密码；Arch/Omarchy 需要 `libsecret` 和已启动的密钥环服务（如 GNOME Keyring），Debian/Ubuntu 的工具包名是 `libsecret-tools`。缺少工具或密钥环未解锁时，保存会显示错误，不会退回明文存储。

普通 VNC 的 Auto/Smooth 画质在本机硬解探测成功后优先协商 Open H.264（编码 50，Baseline）。服务器不支持或硬解失败时回退到 Tight（包含 Fill、调色板、梯度、四路持久 zlib 流和 JPEG），JPEG 质量提示为 7；Clear 保留无损 ZRLE。H.264 仍使用 VNC 的 TCP 连接，服务端也必须支持此扩展；WayVNC 可用 `--gpu --max-fps=60` 开启 GPU 路径并设置帧率上限（不保证实际达到 60 FPS），无需额外服务端软件。全屏原生视频表面直接显示；局部矩形或混合普通矩形更新需要像素合成，不能保证零拷贝。Apple RGB555 仅向 Mac 协议连接通告。Tight/JPEG 当前仍由 CPU 解码，不等同于 H.264/HEVC 视频硬解。重复的同尺寸桌面通知不再清空已有画面。可通过 `MIRAGE_TEST_NEATVNC=1 go test ./internal/rfb -run TestNeatVNCAnimatedFrames -count=1` 使用 NeatVNC 1.x 开发库运行独立动画服务器测试，验证连续帧和颜色，不采集真实桌面；iOS 实际帧率和闪烁仍需新包真机验证。

可运行 `MIRAGE_TEST_LINUX_VIDEO=1 go test -tags purego ./internal/rfb -run TestH264HardwareProbe -v` 验证逐帧硬解。`MIRAGE_TEST_WAYVNC_H264=1 go test -tags purego ./internal/rfb -run TestWayVNCH264Hardware -v` 启动禁用远程输入、仅监听回环地址的临时 WayVNC，捕获当前桌面到内存，验证 H.264 硬解及原生表面输出，不保存桌面图像。

VNC 连接支持填写可选用户名，所有平台共用认证实现。支持 RSA-AES-256（129）、RSA-AES（5）、VeNCrypt 0.2（19）的证书型 TLSNone/TLSVnc/TLSPlain、X509None/X509Vnc/X509Plain，以及原有 ARD 和传统 VNC 密码认证。优先选择 RSA-AES-256，第一次连接确认服务器 SHA-256 指纹并保存，指纹变化需重新确认；已保存指纹的连接不会自动降级到无服务器身份校验的认证。修改主机或协议会清除 VNC 指纹。

VeNCrypt 要求 TLS 1.2+ 和服务器证书；匿名 DH、裸明文 Plain、SASL、RA2ne/RA2r 及其他厂商扩展尚不支持。RSA 密钥支持 2048–8192 位，RSA-AES 用户名和密码各最多 255 个 UTF-8 字节；传统 VNC challenge-response 只使用密码前 8 字节。

认证测试覆盖 EAX 公开测试向量、篡改消息、加密流分块、VeNCrypt 六种子类型、指纹确认与保存。可运行 `MIRAGE_TEST_WAYVNC=1 go test ./internal/rfb -run TestWayVNCAuthentication -count=1`，启动只监听回环地址、脱离桌面的临时 WayVNC 实例，验证三种认证、错误密码、拒绝指纹及重连；不会使用用户的远程连接或账号。

Linux 桌面与 Windows 共用应用标题栏、会话工具和侧栏布局。可以用 `go build -tags purego -o bin/mirage ./cmd/mirage` 构建，避免依赖 Vulkan 等图形开发头文件；`purego` 不会禁用 GPU 渲染或视频硬解，运行时仍需要图形驱动和对应媒体插件。

连接 Mac 时选择 Mac 协议和 `Auto` 画质才会请求 HEVC/H.264 高性能视频。Linux 的视频解码使用 GStreamer，缺少硬解插件时会回退到 RFB；Vulkan 能正常显示界面不代表媒体解码依赖已经齐全。Arch/Omarchy 的 AMD 显卡可安装以下运行依赖（其他发行版包名不同）：

```sh
sudo pacman -S --needed gstreamer gst-plugins-base-libs gst-plugins-bad-libs gst-plugin-va libva-mesa-driver libva-utils
vainfo --display drm
gst-inspect-1.0 vah265dec
MIRAGE_TEST_LINUX_VIDEO=1 go test ./internal/video -run '^TestGStreamerHardwareDecode$' -count=1 -v
```

硬解测试检查 H.264、HEVC 和 4K HEVC 的真实出图、颜色及硬解状态；已在 Radeon 8060S 上通过。Linux 的现代 VA-API 后端在 GStreamer 1.24+ 和支持 DMA-BUF 导入的 EGL/GLES 渲染器上，直接把 NV12/P010 解码表面交给外部纹理采样，连续显示不再经过 BGRA 读回、CPU 帧缓存和纹理上传。GPU fence 完成后才释放解码缓冲区；截图按需单独读回。连接信息显示 `vah265dec` 和 `Hardware decode: Yes · zero-copy`。不满足导入条件的设备保留原来的 CPU 像素输出；可通过 `MIRAGE_LINUX_ZERO_COPY=0` 显式禁用零拷贝。

```sh
MIRAGE_TEST_LINUX_VIDEO=1 go test -tags purego ./internal/video -run '^(TestGStreamerZeroCopy|TestDMABufImportFailure)' -count=1 -v
go run -tags purego ./internal/video/testdata/windowcheck
```

第二条命令打开约四秒的独立测试窗口，不读取连接配置；连续显示 4K HEVC 并检查最大化、还原和关闭。Wayland 和 X11 已在本机各完成 179 帧实际绘制，未发生 CPU 读回。此结果不等同于真实 Mac 会话的端到端帧率测试。

```sh
go run ./cmd/mirage
go run ./cmd/mirage -host studio.local:5900 -user tester
go test ./internal/ui
go test -race ./...
go vet ./...
go build -o bin/mirage ./cmd/mirage
```

分析内存和 CPU：加 `pprof` 构建标签，再用 `MIRAGE_PPROF` 指定监听地址；`cmd/fakevnc` 可以提供 5K 等大尺寸的测试桌面。

```sh
go run ./cmd/fakevnc -size 5120x2880
MIRAGE_PPROF=127.0.0.1:6060 go run -tags pprof ./cmd/mirage -host 127.0.0.1:5901
go tool pprof http://127.0.0.1:6060/debug/pprof/heap
```

RDP 开发时可以让 App 启动后直接连接，不保存配置；密码从 `MIRAGE_PASSWORD` 读取，证书指纹的取法见 [Windows 测试机配置](docs/rdp-windows-testing.md)。`MIRAGE_CONNECTION_DIAGNOSTICS=1` 输出每个连接阶段和失败原因，`MIRAGE_RDP_AUDIO=0` 关闭声音重定向。

```sh
MIRAGE_PASSWORD=... MIRAGE_CONNECTION_DIAGNOSTICS=1 go run ./cmd/mirage \
  -host 192.168.1.20 -user 用户名 -proto rdp -rdp-cert 64位SHA256指纹 -connect
```

协议层的真机测试默认跳过，设置 `MIRAGE_RDP_TEST_HOST`、`MIRAGE_RDP_TEST_CERT`、`MIRAGE_RDP_TEST_USER`、`MIRAGE_RDP_TEST_PASS` 后运行：

```sh
go test ./internal/rdp -run '^TestRealServer(SecurityTransport|MCS|Activation)$' -v -count=1
```

不引入 UI 的核心包可以单独构建：

```sh
CGO_ENABLED=0 go build ./internal/connection ./internal/session ./internal/store ./internal/credentials ./internal/discovery ./internal/rfb ./internal/frame ./internal/audio ./internal/video
```

以上无 UI 构建已在 macOS 验证。现有媒体传输使用 Darwin 的 `syscall.SO_REUSEPORT`，Windows 和 Linux 交叉编译仍有兼容问题；此次整理不修改这部分协议行为。

依赖通过 Go Modules 管理，禁止引入 vendor。Keel 使用已发布的 v0.4.3，包含所需 Linux 渲染、输入和窗口扩展；正常构建不需要本地 `go.work`、`replace` 或相邻 Keel 源码。运行 `go run -tags purego ./cmd/mirage` 即可。

### Windows 安装包与签名

`scripts/build-windows-installer.ps1` 使用 Keel 和 Inno Setup 6 打包。正式发布需要受信任的代码签名证书，将包含私钥的证书安装到当前用户的个人证书存储，然后运行：

```powershell
./scripts/build-windows-installer.ps1 -CertificateThumbprint '你的证书指纹' -RequireSignature
```

也可通过 `MIRAGE_WINDOWS_SIGN_THUMBPRINT` 指定证书。脚本先签名并验证主程序，再由 Inno Setup 签名安装程序、卸载程序和安装期间的临时副本，使用 SHA-256 和 RFC 3161 时间戳。Windows SDK 提供 `signtool.exe`；不在默认位置时传 `-SignToolPath`。安装编译器可用 `-InnoSetupPath` 指定。`-RequireSignature` 会在缺少签名配置时直接失败；不配置证书的开发构建仍可生成，但会明确提示未签名。产物旁的 `.sha256` 和 `.manifest.json` 记录最终哈希与签名状态。

Defender 自动隔离与 SmartScreen 的未知发布者提示需要分别处理。已遇到主程序 `Trojan:Win32/Bearfoos.A!ml`、安装包 `Trojan:Win32/Bearfoos.B!ml` 的检测，应将实际被报毒的主程序和安装包通过 [Microsoft Security Intelligence](https://www.microsoft.com/en-us/wdsi/filesubmission/) 的 Software developer 入口提交复核。签名可以标识发布者和检测篡改，但不能保证消除恶意软件误报；更换签名或重新构建后的文件具有不同哈希，应记录对应版本。SmartScreen 信誉与签名的关系见 [微软文档](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation)。

### 发布到 Google Play

正式发布使用 `python3 scripts/build-android-release.py` 生成并验证上传签名 AAB；目标 API 36，包含 arm64 和 x86_64。密钥配置、商店资料与账号验证步骤见 [Google Play 发布说明](docs/google-play-release.md)。开发 APK 使用 `python3 scripts/build-android.py` 构建；加 `--preview` 可与 Google Play 版并行安装。两个脚本都会编译 Android 剪贴板和后台会话的 Java helper，注册图片 ContentProvider 和连接保活服务。直接调用 `keel build -target android` 缺少这些组件，无法跨应用粘贴图片或在后台保留连接。

Mac 高性能模式开启 Share clipboard 后，macOS、Windows、Linux、Android、iOS/iPadOS 客户端可双向复制 UTF-8 文本和图片。接收的图片统一转成 PNG；文本上限为 1 MiB，图片上限为 32 MiB、3200 万像素。关闭共享或回退到普通画面模式后停用此扩展通道。iOS/iPadOS 和 macOS 若提示读取其他应用的剪贴板，需要在系统中允许。

移动端切到后台后，会话最多保留 2 分钟。期间返回会先刷新画面，连接无响应时才重连；超时后关闭连接，返回时自动恢复。Android 使用前台服务，并将后台唤醒锁限制在这两分钟内；主动断开连接或关闭应用会释放保活资源。iOS/iPadOS 申请限时后台执行，系统可能提前收回执行权限，因此无法保证完整保留两分钟。

### 安装到 iOS 真机

连接并配对已开启开发者模式的 iPhone 或 iPad 后，运行下面的脚本。它只列出真机，选择设备后会自动匹配包含该设备、Bundle ID 和签名证书的有效描述文件，再构建和安装应用：

```sh
python3 scripts/install-ios-device.py
```

用 `--device 名称或UDID` 跳过交互选择；用 `--skip-build` 安装已有的 `dist/ios/mirage.ipa`；用 `--launch` 在安装后启动应用。脚本优先使用与 `go.mod` 中 Keel 版本一致的本机 CLI，版本不一致时通过 `go run` 调用对应版本。

已配对的设备也可能离线。脚本会显示连接状态，在构建前和安装前主动连接设备；连接失败时提前退出。若安装时报 `CoreDeviceError 4016`，先解锁设备，用 USB 连接 Mac 并确认信任；使用 Wi-Fi 时，确保设备和 Mac 网络互通，且 Xcode 的 Devices and Simulators 能连接设备。已生成的 IPA 会保留，可跳过构建重试：

```sh
python3 scripts/install-ios-device.py --device '你的设备UDID' --skip-build
```

若构建时指定了 `--out`，重试时也需传入相同的目录。

## 数据兼容

连接记录仍保存在 `os.UserConfigDir()/Mirage`，JSON 字段和连接 ID 格式不变；密码不写入连接 JSON。macOS 钥匙串服务标识保持为 `com.dyike.mirage`，此次整理不迁移用户数据。命令行参数、`-probe`、`-exec` 和 `MIRAGE_*` 诊断开关保持不变。

### ARD 高性能模式（复用现有 Mac 客户端）

Go 服务端增加 `-ard -ard-udp-port 5902` 后，同时接受 Apple `RFB 003.889` 和标准 `RFB 003.008`。现有 Mirage 客户端无需更新代码：新建 **Mac** 类型连接，选择 **自动画质**，填写系统账户、密码和 `5902` 端口，即复用现有 HEVC/H.264 SRTP 接收与硬件解码路径。原有 **VNC** 类型连接继续使用 VeNCrypt/TCP。

- ARD 路径使用现有客户端支持的 security type 30、Apple 加密记录层、MediaStream 协商，以及 AES-256 SRTP/SRTCP。账户可由 `-pam-service` 验证；固定账户使用 `-username` 和 `-password-file`。ARD 的用户名和密码字段各最多 63 字节。标准 VNC 的 TLS 证书校验保持原样；不要把带有 VNC 证书指纹的旧配置直接改成 Mac 配置来绕过校验。
- 首个媒体会话使用 `5902/UDP`，后续并发会话依次使用后面的端口（默认最多四个，即 `5902–5905/UDP`）。UDP 端口在媒体协商时绑定；`-ard-udp-port 0` 使用临时端口，适合测试。外网需要相应的 UDP 放行及同端口转发，仅转发 TCP 不够。
- 控制、键鼠和文本剪贴板保留可靠传输；视频独立通过 SRTP。服务端根据认证后的 RTCP 丢包与排队反馈降低码率，按关键帧请求让现有编码器原地生成关键帧（不重建采集管线）。发送队列受限，完整帧不会因正常限速等待而被截断重启；单包丢失不直接触发码率骤降。原生 DMA-BUF 采集在画面静止时复用 GPU 帧保持媒体输出，避免客户端误判断流，不映射 CPU 像素。客户端在原端口重新协商低码率时，服务端接受新 SRTP 密钥并继续视频，不再拒绝重新协商。UDP 不通时，现有客户端在首帧等待超时后回退 TCP 画面。
- 已验证现有 Mirage Mac 客户端的 H.264/HEVC 硬件解码、DMA-BUF 零拷贝、丢包恢复及 UDP 黑洞回退。此实现针对 Mirage 已有的 ARD 子集，未宣称兼容 Apple 原生 Screen Sharing.app 的全部功能。
- ARD 通道支持系统输出音频：服务端通过 PipeWire 捕获默认输出监视器（不采集麦克风），使用系统 `libfdk-aac.so.2` 编码为 48 kHz 双声道 AAC-ELD，独立 SRTP 音频通道为 128 kbit/s。缺少编码库时仅关闭 ARD 音频并记录原因；`-no-audio` 可禁用。音频端口紧随视频端口池，默认四个会话为 `5906–5909/UDP`，VPN/防火墙也需允许这些端口。视频降码率重新协商时音频同步换密钥并重启。现有 Mirage 客户端无需更新，标准 VNC 原有音频不受影响。画面使用服务端配置的输出；码率自适应及重新协商始终保持输出分辨率，不因低码率或大帧自动缩小画面。大帧按协商码率完整发送，低带宽下可能增加延迟。输入坐标仍对应原生桌面。客户端手动缩放及多屏切换尚未实现。

硬件端到端验证（需要本机 VA-API、GStreamer 和 EGL）：

```bash
MIRAGE_TEST_RFB_GPU=1 go test -race -tags purego ./internal/server -run '^TestARDHardwareInterop$' -v
# 真实 4K 输出，模拟每 200 个视频包丢 1 个；仅输出计数与时序，不记录画面
MIRAGE_TEST_ARD_SOAK=1 MIRAGE_TEST_NATIVE_OUTPUT=MIRAGE MIRAGE_TEST_DROP_EVERY=200 go test -race -tags purego ./internal/server -run '^TestARDLocalSoak$' -v
```

### HEVC 扩展

Go 服务端支持私有编码 `0x4d485643`（MHVC），只有客户端主动声明才会使用，普通 VNC 客户端仍协商已有编码。当前实现为 VA-API HEVC Main 8-bit，禁用 B 帧；不是标准 RFB HEVC 扩展。

客户端运行 `MIRAGE_VNC_HEVC=1 go run -tags purego ./cmd/mirage`，选择 VNC 和自动画质，连接服务端地址的 `5902` 端口。HEVC 目前是实验开关，默认不启用。

### Go 服务端开发入口

服务端直接在本仓库实现，共用根目录 `go.mod`，不创建独立模块或 vendor。入口为 `cmd/mirage-server`，代码位于 `internal/server/`。Linux 支持按输出名称直接使用 Wayland ext-image-copy-capture 采集，也可通过桌面 Portal 获取 PipeWire 流；使用 purego 调用 GStreamer/VA-API 编码 HEVC/H.264，不启动 WayVNC/NeatVNC 子进程。

捕获验证（弹出系统屏幕选择框，编码数据仅计数，不保存或发送）：

```sh
go run ./cmd/mirage-server -codec hevc -probe-frames 60
```

添加 `-test-source` 使用合成画面。原生库运行时需要 PipeWire、GStreamer VA、编码解析器与 appsink 插件。

加密 VNC 服务端（现有 Mirage 客户端选择 VNC 即可，不需要新协议）：

```sh
go run --tags purego ./cmd/mirage-server -listen 127.0.0.1:5910 \
  -cert server.crt -key server.key -password-file password.txt \
  -input-output MIRAGE -keyboard-layout us
```

`password.txt` 保存 1–8 字节 VNC 密码（末尾换行会去除）；VNC challenge/response 在 VeNCrypt X509Vnc 的 TLS 内传输。若指定 `-username`，则改用 TLS 内的 X509Plain 账户认证，支持最多 256 字节密码；客户端填写相同用户名即可。客户端沿用已有证书验证/确认流程。服务端使用 RFB 3.8，参考 [RFC 6143](https://www.rfc-editor.org/rfc/rfc6143.html)，不使用之前实验的 `MIRAGE/2` 协议。

编码由现有客户端协商：H.264、已启用的 Mirage HEVC 扩展、ZRLE、Tight、Raw 均可使用。清晰模式优先 ZRLE；Tight/ZRLE 使用连接内持续的 zlib 流。Raw 支持 8/16/32 位 true-color 像素格式和大小端。视频切换、尺寸变化或码率调整会重启编码器，从独立画面开始。连接从最高 2 Mbit/s 起步，默认上限 8 Mbit/s、30 FPS。视频编码使用 VBR、小 CPB；驱动在复杂画面上仍可能超过目标，因此发送端还按实际编码字节限速，允许最多 50 ms 突发，不丢弃有参考依赖的编码帧。TCP 发送队列和真实写入阻塞用于快速降码率，稳定后缓慢恢复，最大视频码率由 `-bitrate` 限制。编码前的有界队列丢弃过时原始帧；音频和协议开销不包含在视频码率限制内，48 kHz 双声道 S16 音频约占 1.536 Mbit/s。

功能与连接方式：

| 功能 | Go 服务端实现 |
| --- | --- |
| 认证 | RFB 3.8、VeNCrypt TLS、VNC 密码或账户密码；验证后才创建桌面控制设备 |
| 键鼠 | XKB 布局、组合键、物理键码、按键去重、LED、五键鼠标、四向滚轮、断线释放 |
| 输入扩展 | QEMU Extended Key Event、QEMU LED State、Extended Mouse Buttons；只在协商后启用 |
| 剪贴板 | Wayland data-control 双向文本；经典 Latin-1 和扩展 UTF-8 文本协议；长度与解压上限 |
| 音频 | PipeWire 输出音频，QEMU Audio 协商、启停、格式切换；默认 48 kHz 双声道 S16LE；不采集麦克风 |
| 光标 | 原生 Wayland cursor capture、本地 Cursor 形状与热点、随编码尺寸缩放；不支持时选择嵌入画面 |
| 多屏 | Portal 多流、VA-API 合成、ExtendedDesktopSize 布局、按 screen ID 路由输入、同一指针跨屏拖动 |
| 尺寸调整 | 可选连接内缩放/重排；可选原子 wlr-output-management 模式配置，拒绝时返回失败状态 |
| 传输 | 连续更新、Fence 回复、统一消息写锁、有限缓冲、慢连接超时、共享/独占连接语义 |

所有服务端代码位于本项目，依赖继续通过根 `go.mod` 管理。输入、剪贴板和光标由 Go 直接处理 Wayland 消息和 FD；系统 libxkbcommon、PipeWire、GStreamer/VA-API 通过现有 purego 依赖调用，不启动 C 服务端子进程。

`-output MIRAGE` 按 Wayland 输出名称直接采集整屏，无需 Portal、选择框或恢复令牌，同时将键鼠绑定到同一输出；不存在的输出直接报错。此路径要求 compositor 支持 `ext-image-copy-capture-v1`、`ext-output-image-capture-source-v1`，当前只接受单屏。H.264/HEVC 使用 GBM 分配的 DMA-BUF，经 `zwp_linux_dmabuf_v1` 交给 compositor 写入，再由 GStreamer/VA-API 导入；不经 CPU 映射或像素复制。六帧有界池在编码器释放最后一个内存引用后复用缓冲区，缩放和颜色转换在 GPU 上完成。编码路径禁止 CPU 映射，不支持 DMA 导入时明确报错，不自动降级。当前支持同一 DRM 设备的线性 XRGB/ARGB、未旋转输出；其他修饰符或旋转输出会报错。Raw/Tight/ZRLE 像素编码仍使用 `wl_shm` 的 CPU 路径。

`-output auto` 在启动时自动发现 Wayland 命名输出（最多 16 个），按名称排序，默认采集第一个。配合 `-ard`，Mirage 客户端已有的 Remote Displays 面板可以切换屏幕：每个连接独立选择，画面和鼠标映射使用相同的屏幕 ID，不修改物理屏模式。服务模板默认启用此模式；仍可通过 `-output DP-1` 或 `-output MIRAGE` 固定共享目标。

当前自动模式采用嵌入光标，编码尺寸由 `-width/-height` 决定；更新后的客户端显示实际输出名称，并标记默认屏幕；All Displays 按实际逻辑位置拼接全部屏幕，并在编码尺寸上限内保持桌面比例。多屏 H.264/HEVC 使用 DMA-BUF 采集、OpenGL 缩放合成，再在 GPU 内部 blit 到线性 GBM 缓冲交给 VA 编码；全程不进行 CPU 像素映射、回读或上传。采集池和合成目标池按下游释放引用后复用。GPU/EGL 不支持时明确报错，不静默降级为 CPU 合成；Raw 编码仍使用 CPU 路径。名称和单屏限制通过客户端主动请求的 Mirage 布局扩展传输，旧客户端仍显示屏幕编号。自动模式每 500ms 检查输出位置、逻辑尺寸和像素尺寸，连续两次一致后自动重建布局、采集与输入映射；缩放、分辨率变化或插拔屏幕会使现有客户端短暂断开并重连，无需手动重启服务。停用或没有有效逻辑尺寸的输出不进入可选列表；所有屏幕不可用时服务等待输出恢复。此功能尚不提供屏幕类型识别。自动发现会使所有发现的输出对已认证客户端可选。

不传 `-output` 时仍使用 Portal。`-input-output` 必须与 Portal 中所选屏幕对应，省略时不开放键鼠。多屏使用 `-multiple`，并按 Portal 流的顺序填写逗号分隔的输出名称，例如 `-input-output DP-1,HDMI-A-1`；Portal 后端必须支持多选。多屏坐标使用 XDG logical geometry，处理不同桌面缩放；键鼠共用一个虚拟设备，跨屏不重新按下鼠标键。

`-input-seat` 选择 seat；`-keyboard-rules/model/layout/variant/options` 配置 XKB；`-input-transform` 指定捕获图像的 Wayland 变换（0..7）。`-no-clipboard` 和 `-no-audio` 可分别关闭剪贴板和桌面音频。`-max-clients` 默认 4，每个连接独立维护认证、编码、输入和音频状态。

`-cursor-mode auto` 在提供输出名称且 compositor 支持 cursor capture 时选择本地光标，否则嵌入画面；也可显式选择 `local` 或 `embedded`。本地模式面向支持标准 Cursor 编码的客户端，现有 Mirage 已支持。

`-allow-resize` 允许客户端通过标准 SetDesktopSize 请求调整编码尺寸、选择已授权的屏幕或重排布局，不改物理显示模式。额外开启 `-resize-output-mode` 才会向 compositor 提交物理输出模式和位置修改；其他输出保持原状。物理配置是否成功由 compositor 决定，代码已验证成功/拒绝的协议路径，未在本机修改真实显示模式。

客户端保持兼容，但服务端不能增加旧客户端尚未发出的协议请求：当前 Mirage VNC 剪贴板发送的是经典 Latin-1，切屏/服务端缩放按钮仅针对 Mac 协议；Go 服务端的 UTF-8 扩展剪贴板、标准 VNC 布局修改和物理键码扩展供已实现对应协商的客户端使用。普通画面、已有键鼠、音频和光标无需改客户端。

验证覆盖现有客户端的认证、三种像素编码、持续解压、键鼠、双向文本、音频与光标；另有扩展 UTF-8、QEMU 输入、连接内缩放、并发客户端和异常清理测试。真实机器验证了 VA-API H.264/HEVC 硬解零 CPU 回读、双流合成、PipeWire 输出音频和 Hyprland 光标。多屏真实显示器热插拔、各 compositor 的 Portal 行为和长时间多客户端压力仍需部署环境验证，不能据此宣称与 WayVNC 所有平台行为完全等价。

运行测试：

```sh
go test -race -tags purego ./cmd/mirage-server ./internal/server/... ./internal/rfb ./internal/session
go vet -tags purego ./cmd/mirage-server ./internal/server/...
# 合成画面和 GPU 编解码（不捕获桌面内容）
MIRAGE_TEST_RFB_GPU=1 go test -tags purego ./internal/server/... -run 'TestRFBHardwareInterop|TestCompositeCapture' -v
# 真实 DMA-BUF 采集、禁止 CPU 映射、缓冲区释放与客户端硬解联调
MIRAGE_TEST_NATIVE_OUTPUT=MIRAGE go test -race -tags purego ./internal/server/input ./internal/server/capture -run 'TestNativeDMA|TestNativeOutputCapture|TestDMAOwnership' -v
MIRAGE_TEST_RFB_GPU=1 MIRAGE_TEST_NATIVE_OUTPUT=MIRAGE go test -tags purego ./internal/server -run TestRFBHardwareInterop -v
# 真实输出音频、光标、剪贴板连接；不发送键鼠或改写桌面剪贴板
MIRAGE_TEST_NATIVE_OUTPUT=MIRAGE go test -tags purego ./internal/server -run TestNativeServicesWithExistingClient -v
```

构建并安装 Go 服务端（默认安装到 `~/.local/bin`，不启动或重启服务）：

```sh
bash scripts/build-mirage-server.sh
# 或指定绝对安装前缀
bash scripts/build-mirage-server.sh /绝对安装前缀
```

本机 5902 的 Go 服务模板为 `scripts/mirage-server.service`，安装到 `~/.config/systemd/user/` 后使用 `systemctl --user enable --now mirage-server.service` 启动；先停止占用同一端口的旧服务。二进制安装在 `~/.local/bin/mirage-server`，部署前按本机调整输出名称、尺寸和证书路径。5900 的服务独立运行。

`-pam-service system-auth` 使用 `/etc/pam.d/system-auth` 的系统 PAM 账户认证策略，代替 `-password-file`；其他发行版需选择对应的 PAM 策略。证书和私钥分别放在 `~/.config/mirage-server/tls_cert.pem`、`~/.config/mirage-server/tls_key.pem`，私钥权限设为 0600。迁移已有服务时复制原证书和私钥，可保持客户端已保存的证书指纹；客户端仍填写系统账户和密码。模板使用 `-output auto`，首次启动和重启均直接选择指定整屏，不弹框。使用 Portal 模式时，首次选择整屏；`-restore-token-file` 以 0600 权限保存共享恢复令牌，后端支持时重启无需重新选择。令牌属于本机私密状态，不应提交到仓库；后端拒绝恢复时仍需重新选择屏幕。

### Mac 原生屏幕共享的 SRP 认证

`-ard -srp-file /path/to/srp.json` 启用 Apple Type 36 SRP-6a，严格禁止回退到旧式 Type 30。使用 RFC 5054 的 4096 位组、SHA-512、PBKDF2-HMAC-SHA512 和常量时间模运算。客户端校验服务器的 M2 证明，服务端校验客户端 M1；会话密钥继续保护已有 Apple record layer 和媒体密钥交换。这里的服务器认证基于 SRP 密码凭据，不是 CA 证书、RSA 主机指纹或 Kerberos；未实现 Type 33/35。

先在服务器本机终端登记（输入隐藏，不通过命令行参数或聊天传递密码）：

```sh
mirage-server -enroll-srp -username "$(id -un)"
```

默认保存到 `$XDG_CONFIG_HOME/mirage-server/srp.json`（未设置时为 `~/.config/mirage-server/srp.json`），文件权限 0600，原子替换，只保存盐、迭代次数和校验值。可用 `-srp-file` 指定位置。一个文件对应一个账户；这是独立的 Mirage 认证凭据，可以设置为与系统密码相同，但不自动随 PAM 密码变化，也不执行 PAM 账户有效期策略。修改或撤销时重新登记或删除文件，已有会话需重启服务才能立即撤销。

服务启动参数加入 `-srp-file %h/.config/mirage-server/srp.json` 并移除 `-pam-service`。凭据每次连接读取，登记后无需重启；缺失、损坏或权限过宽时拒绝登录，不降级。凭据必须通过本机可信终端登记，不能从旧式远程登录自动学习。Apple Type 36 的真实 macOS 互操作需在目标版本上测试；自动测试覆盖 Mirage 客户端的双向证明、加密画面、错误密码、伪造服务器证明、无效公钥、异常长度与降级拒绝。

SRP 凭据格式 v2 固定使用经过 RFC 5054 摘要校验的 4096 位组。早期 v1 的组常量缺少一个十六进制字符，Mac 原生客户端会在挑战阶段拒绝；该版本凭据不能转换，升级后必须在本机重新运行一次 `mirage-server -enroll-srp`，可以使用相同密码。
