# 开发、测试与打包指南

## 环境与依赖管理

- Go 版本见 [go.mod](../go.mod)。
- 依赖完全通过 Go Modules 管理，**禁止引入或提交 `vendor/` 目录**。
- UI 框架使用已发布的 [Keel](https://github.com/dyike/keel)（当前版本见 `go.mod`，例如 `v0.6.5`），正常构建无需本地 `go.work`、`replace` 或相邻源码目录。

## 常用开发命令

```sh
# 直接运行桌面端
go run ./cmd/mirage

# 命令行直接指定主机连接
go run ./cmd/mirage -host studio.local:5900 -user tester
go run ./cmd/mirage -host server.example.com -user tester -proto ssh

# Linux 避免依赖图形开发头文件时，可使用 purego 标签（仍保留 GPU 渲染与视频硬解）
go build -tags purego -o bin/mirage ./cmd/mirage

# 常规构建、静态检查与测试
go build -o bin/mirage ./cmd/mirage
go vet ./...
go test ./internal/ui
go test -race ./...
```

无 UI 核心包可单独验证纯 Go 编译：

```sh
CGO_ENABLED=0 go build \
  ./internal/connection ./internal/session ./internal/store \
  ./pkg/credentials ./pkg/discovery ./pkg/protocol/rfb \
  ./pkg/protocol/rdp ./pkg/protocol/ssh ./pkg/protocol/tunnel \
  ./pkg/media/frame ./pkg/media/audio ./pkg/media/video
```

### 性能分析（pprof）与本地测试服务器

构建时加上 `pprof` 标签并通过 `MIRAGE_PPROF` 指定监听地址；`cmd/fakevnc` 可模拟 5K 等大分辨率 VNC 桌面：

```sh
go run ./cmd/fakevnc -size 5120x2880
MIRAGE_PPROF=127.0.0.1:6060 go run -tags pprof ./cmd/mirage -host 127.0.0.1:5901
go tool pprof http://127.0.0.1:6060/debug/pprof/heap
```

### RDP 调试直连

开发时可通过命令行参数直连 RDP（不写入本地配置）；密码通过环境变量 `MIRAGE_PASSWORD` 传入，`MIRAGE_CONNECTION_DIAGNOSTICS=1` 输出各阶段诊断日志，`MIRAGE_RDP_AUDIO=0` 可关闭音频重定向：

```sh
MIRAGE_PASSWORD=... MIRAGE_CONNECTION_DIAGNOSTICS=1 go run ./cmd/mirage \
  -host 192.168.1.20 -user 用户名 -proto rdp -rdp-cert 64位SHA256指纹 -connect
```

Windows 测试机与证书指纹获取步骤见 [RDP Windows 测试指南](rdp-windows-testing.md)，iPad 测试步骤见 [RDP iPad 测试指南](rdp-ipad-testing.md)。

---

## 平台依赖与专项测试

### Linux 运行依赖与视频硬解测试

- **凭据存储**：需要桌面 Secret Service 密钥环与 `secret-tool`（Arch：`libsecret` + GNOME Keyring 等；Debian/Ubuntu：`libsecret-tools`）。
- **视频硬解**：使用 GStreamer 硬件插件。以 Arch Linux + AMD GPU 为例（其他发行版包名不同）：

```sh
sudo pacman -S --needed gstreamer gst-plugins-base-libs gst-plugins-bad-libs gst-plugin-va libva-mesa-driver libva-utils
vainfo --display drm
gst-inspect-1.0 vah265dec
```

Linux 硬解与 DMA-BUF 零拷贝验证：

```sh
MIRAGE_TEST_LINUX_VIDEO=1 go test ./pkg/media/video -run '^TestGStreamerHardwareDecode$' -count=1 -v
MIRAGE_TEST_LINUX_VIDEO=1 go test -tags purego ./pkg/media/video -run '^(TestGStreamerZeroCopy|TestDMABufImportFailure)' -count=1 -v
go run -tags purego ./pkg/media/video/testdata/windowcheck
```

WayVNC / NeatVNC 专项测试：

```sh
MIRAGE_TEST_LINUX_VIDEO=1 go test -tags purego ./pkg/protocol/rfb -run TestH264HardwareProbe -v
MIRAGE_TEST_WAYVNC_H264=1 go test -tags purego ./pkg/protocol/rfb -run TestWayVNCH264Hardware -v
MIRAGE_TEST_WAYVNC=1 go test ./pkg/protocol/rfb -run TestWayVNCAuthentication -count=1
MIRAGE_TEST_NEATVNC=1 go test ./pkg/protocol/rfb -run TestNeatVNCAnimatedFrames -count=1
```

### Windows 视频硬解测试

在带 GPU 的 Windows 机器上运行 Media Foundation + D3D11 实际硬解测试：

```powershell
$env:MIRAGE_TEST_WINDOWS_VIDEO = '1'
go test ./pkg/media/video -run '^TestMF' -count=1 -v
```

### 局域网发现、SSH 与 RDP 真机测试

```sh
# 局域网设备发现集成测试
MIRAGE_TEST_DISCOVERY=1 go test ./pkg/discovery -run '^TestLocalDiscoveryIntegration$' -v -count=1

# SSH 终端测试
go test -race ./pkg/protocol/ssh ./internal/session -run 'TestAddress|TestTerminal'

# RDP 真机协议测试（需设置 MIRAGE_RDP_TEST_HOST / CERT / USER / PASS）
go test ./pkg/protocol/rdp -run '^TestRealServer(SecurityTransport|MCS|Activation)$' -v -count=1
```

---

## 应用图标与多平台打包

### 图标素材

图标集中在 `assets/icons/`，平台映射由 [keel.json](../keel.json) 管理：

- `app.png`：应用内 Logo 及 macOS / iOS 打包图标。
- `android.png`：为 Android 圆形裁切保留安全留白。
- `desktop.png`：Windows / Linux 共用的透明圆角成品图标。

使用与 `go.mod` 一致的 Keel CLI 预览图标产物：

```sh
go run github.com/dyike/keel/cmd/keel@v0.6.5 icon -o dist/icons
```

### Linux 打包

使用 Keel CLI 构建 Linux 安装包并运行产物中的 `install.sh` 安装 `.desktop` 文件与 hicolor 图标：

```sh
go run github.com/dyike/keel/cmd/keel@v0.6.5 build -target linux
```

仅替换二进制不会刷新桌面图标；已运行或固定在 Dock 中的应用可能需要重启或重新固定。

### Windows 安装包与代码签名

`scripts/build-windows-installer.ps1` 使用 Keel 和 Inno Setup 6 打包，并支持 SHA-256 + RFC 3161 时间戳代码签名：

```powershell
./scripts/build-windows-installer.ps1 -CertificateThumbprint '你的证书指纹' -RequireSignature
```

- 也可通过环境变量 `MIRAGE_WINDOWS_SIGN_THUMBPRINT` 指定证书指纹。
- `signtool.exe` 或 Inno Setup 不在默认路径时，可分别传入 `-SignToolPath` 与 `-InnoSetupPath`。
- 开发构建可省略签名参数（产物会明确标记未签名）；正式发布建议加 `-RequireSignature`。产物旁会生成 `.sha256` 与 `.manifest.json` 记录哈希与签名状态。
- 若遇到 Windows Defender 误报，可将实际主程序与安装包通过 [Microsoft Security Intelligence](https://www.microsoft.com/en-us/wdsi/filesubmission/) 的 Software developer 入口提交复核；SmartScreen 信誉机制参考 [Microsoft 文档](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation)。

### Android 构建与发布

- **开发 APK**：`python3 scripts/build-android.py`（加 `--preview` 可与正式版并行安装）。
- **正式发布 AAB**：`python3 scripts/build-android-release.py`（目标 API 36，包含 `arm64` 与 `x86_64`）。

两个脚本都会编译 Android 剪贴板和后台保活的 Java helper，注册图片 `ContentProvider` 与连接保活前台服务；直接运行 `keel build -target android` 会缺少这些组件。详细的签名密钥配置与 AAB 校验流程见 [Android / Google Play 构建指南](google-play-release.md)。

### iOS / iPadOS 真机安装

连接并配对已开启开发者模式的 iPhone / iPad 后运行：

```sh
python3 scripts/install-ios-device.py
```

脚本会自动列出真机、匹配包含该设备与签名证书的描述文件并构建安装。常用参数：

- `--device <名称或UDID>`：跳过交互选择。
- `--skip-build`：直接安装已生成的 `dist/ios/mirage.ipa`（若此前构建指定了 `--out`，重试时也需传入相同目录）。
- `--launch`：安装完成后自动启动。

若遇到 `CoreDeviceError 4016`，先解锁设备并用 USB 连接 Mac 确认信任；使用 Wi-Fi 安装时请确保 Xcode Devices and Simulators 能正常连上设备。

---

## SSH Kerberos 配置示例

在新建 SSH 连接选择 **Kerberos** 认证时：

1. **Username** 填远程系统登录用户名，**Principal** 填 `alice@EXAMPLE.COM`（两者可以不同）。
2. 将完整的 `krb5.conf` 粘贴到配置框（若包含 `include` / `includedir` 需先展开合并），至少包含 `[libdefaults]` 和 `[realms]` 并显式配置 `kdc`：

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

3. **Password** 填 principal 密码；使用 IP 或别名连接时，在 **Service host** 填服务 principal（`host/server.example.com@EXAMPLE.COM`）对应的主机名 `server.example.com`。
4. 每次连接通过 TCP 向 KDC 取票并在认证完成后释放内存票据，不读取本机系统票据缓存，也不向远端委派凭据。目前仅支持 principal + 密码，暂不支持 keytab、PKINIT 或企业 SSO 扩展。
