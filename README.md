# Mirage VNC (SwiftUI)

使用 SwiftUI 构建的 iPad 优先 VNC 客户端示例。核心功能包括：

- 基于 `Network` 框架实现的 RFB 3.x 协议握手与帧缓冲处理
- 支持 Raw 编码的桌面画面刷新
- SwiftUI UI/UX，适配 iPad 的分栏布局
- 触控手势映射到 VNC 指针事件，提供基础鼠标点击与拖动

> ⚠️ 当前示例仅支持 **SecurityType = None**（无密码），后续可扩展 VNC 传统认证或 VeNCrypt。

## 目录结构

```
MirageVNC/
  MirageVNCApp.swift         // App 入口
  Models/                    // 连接配置等模型
  Networking/                // RFB/VNC 协议核心实现
  Utilities/                 // 数据读取、Sendable 扩展
  ViewModels/                // SwiftUI 数据层
  Views/                     // SwiftUI 界面
README.md
```

## 集成到 Xcode 项目

1. 在 Xcode 中新建 iPadOS App（SwiftUI + Swift）。
2. 将 `MirageVNC` 目录下的源文件添加到项目（保持分组结构）。
3. 确保目标平台 iPadOS 15+（需要 async/await 与 SwiftUI 最新 API）。
4. 如需使用密码认证，请在 `VNCClient.negotiateSecurity` 中补充 DES 算法并发送密码响应。

## 使用说明

- 左侧“连接”列表可新增 / 删除 VNC 连接配置。
- 选择配置后会立即建立连接，右侧展示远程桌面。
- 单指点击/拖动映射为鼠标左键点击/拖动。
- 连接真实设备时，请在 iOS 工程的 Info.plist 增加 `NSLocalNetworkUsageDescription` 描述（例如“用于访问局域网内的 VNC 服务”）。首次运行会弹窗申请本地网络权限；若拒绝或缺少此字段，系统会直接阻止连接，也不会收到远程画面。
- 顶部状态条显示连接状态、服务器分辨率与最后刷新时间。
- “断开”按钮可主动关闭当前会话；若连接失败，可点“重试”。

## 后续可扩展方向

- 支持 VNC 密码验证（DES Challenge Response）或 VeNCrypt。
- 解码更多编码格式（例如 Tight、ZRLE）。
- 添加键盘输入、鼠标右键/滚轮、手势缩放与多窗口管理。
- 引入持久化（UserDefaults/Keychain）保存连接信息。

欢迎根据实际需求调整或继续扩展。
