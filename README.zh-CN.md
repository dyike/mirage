# Mirage

[English](README.md) | 简体中文

**Mirage** 是一个纯 Go 编写的跨平台原生远程桌面与 SSH 客户端，基于 [Keel](https://github.com/dyike/keel) 构建，支持在 macOS、iOS、iPadOS、Windows、Linux 和 Android 上连接 macOS 屏幕共享、VNC、Windows 远程桌面（RDP）与 SSH 终端。

<a href="https://play.google.com/store/apps/details?id=com.dyike.mirage"><img src="docs/badges/google-play-zh-CN.png" alt="在 Google Play 下载 Mirage" width="157"></a>

![Mirage 连接库界面](docs/screenshots/library.png)

<details>
<summary>更多截图（欢迎引导与多标签 SSH 终端）</summary>

![欢迎引导界面](docs/screenshots/welcome.png)

![多标签 SSH 终端](docs/screenshots/ssh-terminal.png)

</details>

## 核心特性

- **多协议支持**
  - **macOS 屏幕共享（ARD / 高性能模式）**：支持 HEVC/H.264 视频硬解与自适应码率降档、异常自动回退 RFB、48 kHz 双声道 AAC-ELD 音频，以及双向文本/图片剪贴板同步。
  - **VNC（RFB）**：支持 RSA-AES-256、RSA-AES、VeNCrypt 0.2（TLS/X509）、ARD 及传统 VNC 认证与服务器 SHA-256 指纹固定；支持 Open H.264、Tight 和无损 ZRLE 编码。
  - **Windows 远程桌面（RDP）**：支持 NLA（CredSSP）、AVC420/H.264 硬解、动态分辨率调整、剪贴板文本、音频重定向与断线重连（已在 Windows 11 上验证，已知限制见 [RDP 实现记录](docs/rdp-implementation.md)）。
  - **SSH 终端**：多标签页交互式 Shell，支持 ANSI/真彩色可读性自适应、5000 行历史回滚、bracketed paste、鼠标模式转发、密码 / 私钥 / 内置 Kerberos（`gssapi-with-mic`）认证以及 SHA-256 主机密钥核验。
- **内置用户态 WireGuard 隧道**
  - 运行在 Mirage 进程内（`wireguard-go` + gVisor），不占用系统 VPN，可与 Surge 等代理或 VPN 应用同时开启。
  - 支持导入 `wg-quick` 配置、Surge `[WireGuard ...]` 片段及 iOS 扫码导入；默认配置按 `AllowedIPs` 智能分流，`.local` 始终直连。
- **全平台硬件视频解码与原生音频**
  - 支持 VideoToolbox（Apple Silicon macOS / iOS）、Media Foundation + D3D11（Windows amd64/arm64）、MediaCodec（Android）及 GStreamer VA-API / NVDEC / V4L2（Linux 支持 DMA-BUF 零拷贝显示）。
  - Windows / Linux 内置原生 FDK AAC-ELD 解码库并通过 `purego` 调用（无需 CGO、FFmpeg 或额外安装 DLL），Apple 平台使用 AudioQueue，Android 使用 MediaCodec。
- **局域网发现与麦克风回传**
  - 通过 Bonjour/mDNS（`_rfb._tcp`、`_rdp._tcp`）与局域网 IPv4 主动探测自动发现附近电脑。
  - 支持向 Linux（`mirage-server` + PipeWire-Pulse）和 macOS（SSH + BlackHole 或远端语音快捷键）回传麦克风。
- **本地优先与安全存储**
  - 无云账号、无统计或广告 SDK。
  - 密码、私钥口令与 WireGuard 密钥均不写入 JSON 配置，统一存入系统凭据库（Keychain、Windows 凭据管理器、Linux Secret Service、Android Keystore）。

## 平台支持矩阵

| 平台 | 视频硬解后端 | 音频播放 | 凭据存储 |
| :--- | :--- | :--- | :--- |
| **macOS** | VideoToolbox（Apple Silicon）/ GStreamer `vtdec_hw`（Intel） | AudioQueue | Keychain |
| **iOS / iPadOS** | VideoToolbox | AudioQueue | Keychain |
| **Windows** (amd64 / arm64) | Media Foundation + D3D11 | 内置 FDK AAC (`purego`) + Oto | Windows 凭据管理器 |
| **Linux** (amd64 / arm64) | GStreamer VA-API / NVDEC / V4L2（支持 DMA-BUF 零拷贝） | 内置 FDK AAC (`purego`) + Oto | Secret Service (`secret-tool`) |
| **Android** (API 24–36) | MediaCodec | MediaCodec | Android Keystore |

## 快速开始

### 环境要求

- Go（具体版本见 [go.mod](go.mod)）
- 依赖完全由 Go Modules 管理，不使用 `vendor/` 目录
- **Linux**：保存密码需要 `libsecret` / `secret-tool`；硬件视频解码需要 GStreamer 与对应硬件驱动插件（详见[开发与打包指南](docs/development.md)）

### 从源码运行

```sh
# 启动图形界面
go run ./cmd/mirage

# 通过命令行直接连接主机
go run ./cmd/mirage -host studio.local:5900 -user tester
go run ./cmd/mirage -host server.example.com -user tester -proto ssh

# 构建桌面端可执行文件
go build -o bin/mirage ./cmd/mirage

# Linux 上可使用 purego 标签，避免依赖图形开发头文件
go build -tags purego -o bin/mirage ./cmd/mirage
```

### 测试与静态检查

```sh
go vet ./...
go test -race ./...
```

### 各平台打包

- **Linux**：`go run github.com/dyike/keel/cmd/keel@v0.6.8 build -target linux`
- **Windows**：`./scripts/build-windows-installer.ps1`（Keel + Inno Setup 6）
- **Android**：`python3 scripts/build-android.py`（开发 APK）或 `python3 scripts/build-android-release.py`（正式签名 AAB）
- **iOS / iPadOS**：`python3 scripts/install-ios-device.py`

更多平台依赖、代码签名、真机安装与硬件专项测试说明，请查看[开发、测试与打包指南](docs/development.md)。

## 文档索引

- [架构与设计说明](docs/architecture.md) — 目录组织、依赖边界、渲染线程、音视频管线与安全模型
- [开发、测试与打包指南](docs/development.md) — 构建测试、平台依赖、安装包签名与 Kerberos 配置
- [RDP 实现记录](docs/rdp-implementation.md) — 协议覆盖范围、Windows 11 实测结论与已知限制
- [RDP 设计方案](docs/rdp-design.md) 与测试指南（[Windows](docs/rdp-windows-testing.md) / [iPad](docs/rdp-ipad-testing.md)）
- [Android / Google Play 构建指南](docs/google-play-release.md) — 正式 AAB 构建、签名与 16 KB 对齐校验
- [内置 AAC-ELD 解码库说明](pkg/media/audio/internal/eldcodec/README.md) — 上游源码、许可证与重建方法

## 相关项目

- **[Keel](https://github.com/dyike/keel)**：Mirage 使用的 Go 原生跨平台 UI 框架。
- **[mirage-server](https://github.com/dyike/mirage-server)**：配套服务端仓库，用于 Linux 远程桌面与麦克风回传。

## 开源协议

Mirage 基于 [MIT License](LICENSE) 开源。

仓库内嵌的第三方组件（如 `pkg/media/audio/internal/eldcodec/` 中的 FDK AAC 2.0.3 与 `internal/app/fonts/` 中的字体文件）遵循各自原有的许可证，请保留对应的 `NOTICE` 与 `OFL.txt` 文件。
