# 架构与设计说明

Mirage 是一个应用程序，而非供外部项目导入的 SDK。实现代码全部放在 `internal/` 下，通过 Go 模块规则限制外部导入；可执行入口放在 `cmd/` 下。包结构参考 [Go 官方模块布局建议](https://go.dev/doc/modules/layout)，包命名遵循按职责划分的原则，不设 `backend`、`model`、`common`、`utils` 等杂物包。

## 目录结构

```text
cmd/
  mirage/main.go             原生应用入口
  mirage-session/main.go     SSH 会话保活代理（Linux/macOS）
  probe/main.go              协议诊断入口
  replay/main.go             录制流重放入口
  fakevnc/main.go            本地测试服务器
internal/
  app/                       参数解析、依赖组装、窗口生命周期与内置字体
  ui/                        原生页面、弹窗、画面渲染、键盘和触控
  connection/                连接档案、协议与画质选项、连接 ID
  session/                   建连、会话配置、异步输入发送
  sessionagent/              远端 SSH 会话代理实现
  sessionwire/               会话代理通信协议
  store/                     连接档案、偏好和缩略图持久化
  credentials/               系统凭据存储（macOS Keychain / Windows Credential Manager / Linux Secret Service / Android Keystore）
  discovery/                 Bonjour / mDNS 与局域网主动发现
  tunnel/                    进程内 WireGuard 隧道（wireguard-go + gVisor 用户态协议栈）与配置解析
  rfb/                       RFB 握手、认证、编码和 Apple 协议扩展
  ssh/                       SSH 认证（密码/私钥/Kerberos）、主机密钥验证、PTY 与 shell 通道
  rdp/                       RDP 认证、会话、GFX 图形引擎、剪贴板与音频通道
  frame/                     协议与渲染器共用的 RGBA 帧缓存
  audio/                     跨平台音频播放与 AAC-ELD 解码
  video/                     硬件视频解码、帧与原生缓冲区生命周期
  clip/                      剪贴板内容模型与编解码
  systemclipboard/           各平台系统剪贴板适配（含 Android Java helper）
  mobilebackground/          移动端后台会话保活（iOS / Android）
  nativefield/               移动端原生输入框桥接
  terminalemoji/             终端 Emoji 渲染适配
  displaymeta/               显示器元信息
  netstats/                  网络 RTT 与连接统计
  vncfeedback/               VNC 画面与延迟反馈
  inputtrace/                输入与光标诊断追踪
  privacy/                   内置离线隐私政策文本
  probe/                     诊断命令共享实现
keel.json                    Keel 打包配置（入口 ./cmd/mirage）
assets/icons/                各平台应用图标素材
```

## 依赖规则

- `app` 是组装点，负责创建存储和凭据服务并注入 `ui.New`，再启动界面生命周期；UI 构造函数不自行打开默认存储、创建系统凭据服务或启动网络扫描。
- `ui` 负责界面与原生事件转换，通过 `session.Client` 操作会话。输入接收接口 `inputSink` 定义在 UI 包中，`session.Input` 提供实际发送队列。
- `session` 依赖连接档案、协议包、共享帧缓存与视频帧 API，通过 `remote`、`inputTarget` 接口管理会话与输入，不依赖 UI、持久化、凭据或设备发现。会话可通过 `tunnel.Tunnel` 拨号，隧道由 UI 启动并在会话结束后释放。
- `store` 与 `discovery` 只依赖 `connection`；`store` 另外保存不含私钥的 WireGuard 隧道元数据。`credentials` 与 `tunnel` 不依赖其他应用实现包。
- `rfb`、`rdp`、`ssh` 协议包彼此平级、互不引用。`frame` 只依赖标准库；`connection`、`audio`、`video` 不反向依赖上层。
- UI 通过 `frame.Framebuffer` 读取帧缓存，并读取显示器信息、认证错误和按键常量，但不直接调用协议建连接口或构造协议报文。

## 线程、渲染与输入

- 网络回调在工作线程执行，UI 通过 `core.Update` 在帧锁内更新状态。共享帧缓存使用读写锁同步，硬件视频在支持原生缓冲区的平台上直接渲染。
- 桌面端会话界面采用统一标题栏与右侧浮层控制面板（显示、缩放、输入、连接信息），覆盖画面但不改变远程分辨率或缩放。移动端使用悬浮工具条与触控键盘停靠栏。
- 桌面端远程画面使用直接物理按键输入（Windows 下聚焦远程画面后按美式英文物理键位发送，不经过本地输入法；`Win` 键映射到 Mac 的 `Command`）。物理键盘（含蓝牙键盘）的方向键在共用输入层显式处理，保留按住重复与修饰键组合。
- 桌面端可通过左上角侧栏随时查看、搜索和切换连接。远程桌面同一时刻保留一个活动会话；SSH 支持多个独立标签页，普通 shell 正常退出时自动关闭标签页，意外断线则保留输出并支持重连。

## 视频硬解与自适应码率

- **macOS 屏幕共享（Auto 模式）**：优先协商 HEVC/H.264 视频流。外网环境初始码率上限 3 Mbit/s，丢包或排队延迟升高时依次降档至 1.8、1、0.6 Mbit/s；局域网默认不限码率，检测到拥塞后也会触发降档。若 8 秒内未返回媒体端口或未解码出首帧，或最低档仍无法恢复卡顿，则自动回退到 RFB。
- **VNC（Auto / Smooth 模式）**：本机硬解探测通过后优先协商 Open H.264（编码 50，Baseline），不支持或失败时回退到 Tight（含 Fill、调色板、梯度、四路持久 zlib 流与 JPEG）；`Clear` 模式保留无损 ZRLE。
- **RDP（AVC420 / H.264）**：按本机硬件解码探测结果动态启用；ClearCodec、Progressive 等桌面编码由 CPU 处理。详见 [RDP 实现记录](rdp-implementation.md)。
- **各平台硬解后端**：
  - Apple Silicon macOS / iOS：VideoToolbox（原生缓冲区零拷贝渲染）
  - Windows amd64 / arm64：Media Foundation + D3D11（无需 CGO 或 FFmpeg；HEVC 需系统安装 HEVC 扩展）
  - Android：MediaCodec
  - Linux amd64 / arm64：GStreamer VA-API / NVDEC / V4L2 硬件插件（GStreamer 1.24+ 配合支持 DMA-BUF 的 EGL/GLES 渲染器支持零拷贝显示，可用 `MIRAGE_LINUX_ZERO_COPY=0` 禁用）
  - Intel macOS：GStreamer `vtdec_hw`

## 音频与麦克风回传

- **远程音频（Mac AAC-ELD 48 kHz 双声道）**：Apple 平台使用 AudioQueue；Windows/Linux amd64 & arm64 内置原生 FDK AAC 2.0.3 解码库通过 `purego` 调用并由 Oto 播放（无需 CGO、WASM 或额外安装 DLL）；Android 使用 MediaCodec。详见 [AAC-ELD 说明](../internal/audio/internal/eldcodec/README.md)。
- **麦克风回传（16 kHz 单声道 PCM）**：
  - **Linux 远端**：配合启用 `-microphone` 参数的 `mirage-server`，在远端 PipeWire-Pulse 中动态创建 `Mirage_Microphone` 录音源，停止共享后自动释放。
  - **Mac 远端**：通过系统 SSH 通道配合远端 SoX 和 [BlackHole 2ch](https://github.com/ExistentialAudio/BlackHole) 回传音频（直连会话）；或在连接配置中设置 **Microphone button → Voice shortcut** 直接触发远端语音输入法快捷键。
  - **客户端采集**：Linux 使用 `parec`，macOS 使用 SoX（`brew install sox`），iPad 使用系统录音权限。

## 认证、安全与凭据存储

- **VNC**：支持 RSA-AES-256（129）、RSA-AES（5）、VeNCrypt 0.2（19，含 TLS/X509 的 None/Vnc/Plain 六种子类型）、ARD 与传统 VNC 密码。首次连接确认并保存服务器 SHA-256 指纹，指纹变化时要求重新确认，且不自动降级到无身份校验的认证方式。
- **SSH**：支持密码、私钥文件路径与内置 Kerberos（应用内 TCP `kinit` 取票并通过 `gssapi-with-mic` 登录，沿用直连或 WireGuard 通道）。首次连接及主机密钥变化时核对 SHA-256 指纹。
- **RDP**：支持 NLA（CredSSP）与服务器 TLS 证书 SHA-256 指纹确认。
- **WireGuard**：进程内用户态隧道（`wireguard-go` + gVisor），不占用系统 VPN，可与 Surge 等代理/VPN 并存。支持导入 wg-quick、Surge `[WireGuard ...]` 片段及 iOS 扫码导入；默认配置按 `AllowedIPs` 智能分流（`.local` 始终直连）。
- **本地存储与凭据**：
  - 连接记录、偏好与缩略图保存在 `os.UserConfigDir()/Mirage`。
  - 密码、私钥口令与 WireGuard 密钥均不写入 JSON，分别存入系统凭据库（macOS/iOS Keychain 服务标识 `com.dyike.mirage`、Windows 凭据管理器、Linux Secret Service `secret-tool`、Android Keystore no-backup 存储）。

## 局域网设备发现

Mirage 同时监听 `_rfb._tcp` 与 `_rdp._tcp` 的 Bonjour/mDNS 广播，并对直连的私有/链路本地 IPv4 网段（单次最多 6 秒、64 并发、单连接 300 ms、最多 1024 目标）主动探测 TCP 3389、3390、5900、5901，校验 RDP 协商响应或 VNC 版本报文（不提交任何凭据）。名称优先使用 Bonjour 名称，其次尝试读取 RDP TLS 证书主机名（仅作展示标签，不作为信任依据）或反向 DNS。

## 跨平台剪贴板与移动端后台保活

- **剪贴板**：Mac 高性能模式开启 Share clipboard 后，各平台可双向同步 UTF-8 文本（上限 1 MiB）和图片（上限 32 MiB、3200 万像素，统一转 PNG）。
- **移动端后台保活**：切到后台后会话最多保留 2 分钟（Android 使用前台服务与限时唤醒锁，iOS/iPadOS 申请系统限时后台执行）；期间返回先刷新画面，超时后断开并在返回时自动重连。
