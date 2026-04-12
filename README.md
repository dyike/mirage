# Mirage VNC (SwiftUI)

Mirage 是一个使用 SwiftUI 构建的 iPad 优先 VNC 客户端示例，聚焦在“接入、查看、控制”一体化体验。项目展示了如何在 iPadOS 上用 Swift Concurrency、Network.framework 与 SwiftUI 打造现代化的远程桌面应用。

## 功能概览

- **完整的 RFB 3.x 握手**：支持 3.3 ~ 3.8 版本识别，内建 SecurityType `None` 与传统 VNC 密码认证（DES Challenge-Response）。
- **可选 TLS 传输**：在设置中启用后，会通过 `NWProtocolTLS` 建立受信任的 TLS 隧道，再进行标准 RFB 握手，适合需要简易加密而无需 VeNCrypt 的场景。
- **多种编码与桌面调整**：解析 Raw / CopyRect / Zlib / Tight（含 JPEG）/ ZRLE 的帧缓冲，响应 DesktopSize 与 ExtendedDesktopSize 伪编码，可在多显示器间切换并应用连续更新订阅。
- **SwiftUI 会话 UI**：全屏 Session 视图提供状态徽标、详细状态浮层、可折叠控制条、指针叠加与占位视图，手势输入与 UI 状态完全解耦。
- **丰富的输入方式**：单指拖拽/点击映射鼠标左键，Trackpad 模式提供相对指针控制与两指滚动，支持滚轮（水平/垂直）、长按锁定、文本输入与逐键 KeySym 发送。
- **远程光标与剪贴板**：解码 CursorWithAlpha 光标并在本地绘制，可通过设置隐藏指针覆盖；ServerCutText 自动同步到本机剪贴板，控制条提供“推送剪贴板”快速发送本地文本。
- **连接管理与 Bonjour 发现**：侧栏展示已保存连接，`Nearby` 页利用 `NetServiceBrowser` 自动发现 `_rfb._tcp` 服务，支持一键“快速连接”并同步到列表。
- **设置面板**：调节默认缩放、显示策略、Trackpad 及指针覆盖、编码偏好、端口等；设置会持久化保存，并在新会话中自动应用。

## 运行环境与依赖

- Xcode 15+，Swift 5.9+，目标平台 iPadOS 15 及以上（需 `async/await`、`NavigationStack`、`SwiftUI` 最新手势）。
- 打包前确保 Info.plist 包含以下键值，否则 Bonjour 浏览与本地网络访问会直接被系统拒绝：

  ```xml
  <key>NSLocalNetworkUsageDescription</key>
  <string>用于发现并连接局域网内的 VNC 服务</string>
  <key>NSBonjourServices</key>
  <array>
      <string>_rfb._tcp.</string>
  </array>
  ```

  如果需要额外的加密/认证方式，可能还要添加对应描述或 ATS 配置。

## 目录结构

```
mirage/
  Assets.xcassets/
  mirageApp.swift             // App 入口
  Models/                     // 设置、连接、Bonjour 实体
  Networking/                 // RFB/RFB 扩展实现、帧缓冲与 Tight 解码
  Utilities/                  // 数据读写、DES/VNC 认证、按键映射等辅助
  ViewModels/                 // AppCoordinator 与 Session 状态机
  Views/                      // SwiftUI 视图（Tab、列表、会话 UI）
mirage.xcodeproj/
README.md
```

## 快速开始

1. 使用 Xcode 打开 `mirage.xcodeproj`，目标选择 iPad 模拟器或实体设备（建议横屏）。
2. 按需在 `AppCoordinator.loadInitialData()` 中添加默认连接，或在运行后通过 UI 创建。
3. 为工程的 Info.plist 补全上文的本地网络/Bonjour 权限描述。
4. 在 `Nearby` Tab 点击“刷新”开始 Bonjour 扫描（首次运行会弹出本地网络权限）。
5. 选择已保存的连接或点击发现列表进入会话，右上角按钮可关闭会话重新返回。

## 界面与交互

### 连接与发现

- `Nearby` Tab 显示当前 Bonjour 搜索到的 VNC 服务，行内说明加锁/未加锁状态。点击后会即时创建会话，同时将配置保存到 `Links` 列表。
- `Links` Tab 维护自定义连接，可新增/删除/快速进入；同一 Profile 再次点击会直接复用已有会话。

### 会话控制

- 会话界面默认显示远程帧缓冲，若暂未接收到帧则展示占位状态，与连接阶段保持同步。
- 左上角状态徽标可展开详细信息，包括当前连接状态、分辨率、上次刷新时间、显示器描述等。
- 右下控制条可折叠/展开，提供：
  - 缩放 1x~4x 的快捷按钮
  - 拖动浏览（Pan）开关，针对缩放后大帧做边缘游标
  - Trackpad 模式开关，与按键锁定（Pointer Hold）联动
  - Trackpad 模式下的两指滚动区域（通过 `TwoFingerScrollView` 实现）
  - “推送剪贴板”按钮：读取本地 UIPasteboard 并发送给服务器，远端回传的剪贴板内容会自动写回本机

### 输入映射

- **触控**：单指点击/拖动映射鼠标左键按下/移动/抬起。拖拽结束后若手势落在显示区外，会回溯到最后一次有效点。
- **Trackpad 模式**：在显示区内滑动将以相对偏移移动远程指针，并支持长按锁定（持续发送按下态）。
- **滚轮**：Trackpad 模式下两指垂直/水平滑动分别映射滚轮上下与左右，内部做阈值累计以兼容慢速移动。
- **键盘输入**：`KeyboardCaptureView` 捕获硬件键盘事件，通过 `sendKeyEvent` 逐个发送 KeySym；`TextInputCaptureView` 则提供软键盘/IME 文本，逐字转换为按下/抬起。
- **剪贴板**：ServerCutText 自动同步到 iPad 剪贴板；控制条的“推送剪贴板”按钮会把当前 UIPasteboard 文本发送为 ClientCutText。

### 显示器管理

- 当服务器广播 ExtendedDesktopSize 时，`VNCSessionViewModel` 会保存所有显示器并提供 `selectedDisplayID`。UI 中可扩展 picker（尚未实现）或通过 `setDisplaySubscription` 自动跟随主屏。
- 切换显示时会重新请求完整帧缓冲并清空指针状态，必要时重新启用连续更新。

### 设置说明

Settings Tab 的每一个开关都直接对应 `AppCoordinator.settings`：

| 选项 | 作用 |
| ---- | ---- |
| 默认开启触控板模式 | 创建会话时是否即刻进入 Trackpad 模式 |
| 显示指针覆盖 | 控制是否渲染远程指针（CursorWithAlpha）。关闭后不再显示任何本地覆盖 |
| 默认缩放 / 主屏策略 | 影响初次进入会话时的缩放与默认显示器选择；`记住上次` 会恢复最近一次缩放和显示器 |
| 编码方式 | `EncodingPreference.encodingIds` 会在新会话创建时注入 `VNCConnectionProfile.preferredEncodings` |
| 默认端口 | 用于新建连接表单的默认值 |
| 启用 TLS | 决定是否对即将建立的 VNC 会话启用 TLS 传输（基于系统信任链） |
| 导出日志 | 占位按钮，稍后实现日志收集/分享 |

## 网络特性

- 使用 `NWConnection` 进行 TCP 连接，所有读写通过 Swift Concurrency 的 `withCheckedThrowingContinuation` 封装，具备串行处理与错误恢复。可选的 TLS 会通过 `NWProtocolTLS` 封装（默认要求 TLS 1.2+），无需额外的 RFB 扩展即可在受信任的隧道中完成握手。
- 握手阶段会根据服务器版本差异选择“Legacy 单一 security type”或“3.7+ 多类型列表”流程，并在需要时触发 DES 密码加密。认证失败会抛出 `VNCClientError` 对应提示。
- 帧缓冲使用自维护的 `VNCFramebuffer`，`VNCTightDecoder` 负责解压 Zlib/JPEG 内容；`VNCClient.FrameUpdateRegion` 则管理订阅区域与连续更新，同时实现 CursorWithAlpha、DesktopSize、ContinuousUpdates、Server/ClientCutText 等伪编码。
- Bonjour 发现 (`VNCDiscoveryService`) 自动解析 TXT 记录判断是否需要密码，并通过 SHA256 截断生成稳定 UUID，方便在 UI 中做 diff。

## 限制与路线图

当前示例仍有多项待办，以下是建议逐条实现的路线：

1. **VeNCrypt / 高级安全类型**：在现有 TLS 隧道之外，支持 SecurityType 19（VeNCrypt）、RSA-AES 等更强的协商方式。
2. **编码补全**：为 Settings 中的 Zlib/ZRLE 选项提供实际解码器，实现 `VNCClient.handleFramebufferUpdate` 中对应分支。
3. **远程光标与剪贴板**：解析 `CursorWithAlpha`、`ServerCutText`，实现 `ClientCutText` 发送，配合 iPad 剪贴板。
4. **日志导出与更安全存储**：当前连接列表/设置已保存到 `UserDefaults`；后续可将敏感凭据迁移到 `Keychain`，并真正实现“导出日志”与分享。
5. **高级显示策略**：继续扩展会话级显示策略，例如区分“首次进入默认值”与“切屏后的重置行为”，以及更细粒度的每连接偏好。

欢迎基于此路线继续扩展，如需提交 PR 可在 README 中同步勾掉对应项。
