# iPad RDP 测试版

普通构建已经包含 RDP，日常使用不需要测试版。测试版名为 **Mirage RDP**，Bundle ID 为 `com.dyike.mirage.rdppreview`，与 Mirage 分开安装、分开保存数据，用来装带调试功能的包，比如可以从 Mac 远程抓 profile 的 pprof 版本，而不影响正式安装。

## 试连步骤

1. 按 [Windows 测试机配置](rdp-windows-testing.md)开启远程桌面，准备有密码的账号，让 Windows 与 iPad 接入同一局域网。
2. 打开 Mirage RDP，允许本地网络访问，新建连接，选择 **Remote Desktop / Experimental**。
3. Host 填 Windows 的局域网 IP，例如 `192.168.1.20`，客户端自动使用 TCP 3389；填写 `192.168.1.20:3389` 也可以。若 Windows 使用自定义端口，必须写成 `IP:实际端口`，例如 `192.168.1.20:3390`。不加 `http://` 或 `rdp://`。本地账号的 Username 填 `电脑名\rdptest`；域账号填 `域\用户名` 或 UPN。Password 填账号密码，不能用 Windows Hello PIN。先保持 Quality 为 Auto。
4. 选择 Save & Connect。首次连接会显示证书 SHA-256 指纹；与 Windows 上读取的 64 位指纹核对后，选择 Trust certificate。
5. 先检查桌面显示、触摸指针、键盘输入、滚动和断开后重连；再打开视频或快速滚动窗口。若 Auto 花屏或报解码错误，可选 **No H.264** 再试，并分别记录结果。

反馈请包含 Windows 版本、出错阶段、屏幕上的完整错误、是否看到桌面、Auto / No H.264 的差别。密码直接在 iPad 输入，不发到聊天里。

## 构建和安装

需要当前仓库使用的 Go、Keel、完整 Xcode，以及允许上述 Bundle ID 和目标设备的开发证书、描述文件。最低 iOS / iPadOS 为 18.0。脚本复制源码到临时目录，只修改临时配置中的名称和 Bundle ID；`--tags pprof` 可加入额外的构建标签：

```sh
python3 scripts/build-rdp-ios-preview.py \
  --sign 'Apple Development: 你的签名身份' \
  --provision '/绝对路径/开发描述文件.mobileprovision'
```

输出为 `dist/rdp-preview/ios/mirage.ipa`，不覆盖普通包。

带 pprof 的包可以从 Mac 远程分析 iPad 上的 CPU 和内存。启动时用环境变量打开监听，`--` 之后的参数交给 App，让它启动后直接连接（密码同样通过环境变量传入）：

```sh
xcrun devicectl device process launch --device '你的设备UDID' --terminate-existing \
  --environment-variables '{"MIRAGE_PPROF":"0.0.0.0:6060","MIRAGE_PASSWORD":"…"}' \
  com.dyike.mirage.rdppreview -- -host 192.168.1.20 -user 用户名 -proto rdp -rdp-cert 指纹 -connect
go tool pprof -http=: 'http://iPad的局域网IP:6060/debug/pprof/profile?seconds=20'
```

iPad 必须解锁并让 App 在前台，否则系统会挂起它。

在已配对、已启用开发者模式的 iPad 上，可解压后用 Xcode 自带工具安装并启动：

```sh
unzip -o dist/rdp-preview/ios/mirage.ipa -d dist/rdp-preview/ios/verification
xcrun devicectl device install app --device '你的设备UDID' \
  dist/rdp-preview/ios/verification/Payload/mirage.app
xcrun devicectl device process launch --device '你的设备UDID' \
  com.dyike.mirage.rdppreview
```

签名包仅供描述文件已登记的设备使用，不能直接分发给任意 iPad。Windows 真实会话结果和第 1 期性能指标仍需单独验收。
