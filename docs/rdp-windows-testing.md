# Windows RDP 测试机配置

先完成远程桌面、账号和网络配置，就能测试 TLS/NLA 与基础连接；再准备视频负载，验证 GFX 8.1 / AVC420。Windows 上无需安装 Go、FreeRDP 或 Mirage。自动化测试客户端运行在当前 Apple Silicon Mac，普通构建的 UI 入口保持禁用；手动连接可使用[独立 iPad 测试版](rdp-ipad-testing.md)。

## 1. 开启远程桌面

- 使用 Windows 11 专业版、企业版、教育版，或 Windows Server 2022；Home 版不能作为系统 RDP 服务端。
- 在“设置 → 系统 → 远程桌面”中开启远程桌面，保持“要求网络级别身份验证（NLA）”开启。
- Windows 与测试 Mac 先接入同一局域网，允许 Windows 防火墙的远程桌面规则，测试期间保持机器唤醒。使用系统默认 TCP 3389 端口即可。

这些版本与开启步骤见 [Microsoft 远程桌面说明](https://learn.microsoft.com/en-us/windows-server/remote/remote-desktop-services/remotepc/remote-desktop-allow-access)。本轮先测试局域网直连，不需要公网端口转发或关闭防火墙。

## 2. 准备测试账号

建议准备一个专用本地普通用户，例如 `rdptest`，设置非空密码，并在远程桌面设置的“远程桌面用户”中添加该用户。测试时输入账号密码；Windows Hello PIN 不作为本轮 NTLM 密码使用。

记下以下非密码信息：

- Windows 版本：运行 `winver`，记录版本与 OS build。
- 电脑名：PowerShell 运行 `$env:COMPUTERNAME`。
- 局域网 IPv4：运行 `ipconfig`，选择当前以太网或 Wi-Fi 地址。
- 测试用户名，例如 `rdptest`。

测试代码直接读取独立的 USER / DOMAIN 字段：本地账号的 USER 填 `rdptest`，DOMAIN 填上面的电脑名；不要把 `电脑名\rdptest` 整体填进 USER。session/UI 的用户名解析与这个环境变量入口不同。

## 3. 读取当前 RDP 证书的 SHA-256 指纹

开启远程桌面后，在 Windows 的**管理员 PowerShell** 中粘贴以下命令。命令只读取配置与公开证书，不修改证书，也不导出私钥。

```powershell
$rdpListener = Get-CimInstance -Namespace 'root/cimv2/TerminalServices' `
    -ClassName Win32_TSGeneralSetting -Filter "TerminalName='RDP-tcp'"
$rdpThumbprint = ($rdpListener.SSLCertificateSHA1Hash -replace '\s', '')
if ([string]::IsNullOrWhiteSpace($rdpThumbprint)) {
    throw 'RDP listener has no certificate thumbprint. Check that Remote Desktop is enabled.'
}
$rdpCertificate = Get-ChildItem 'Cert:\LocalMachine\Remote Desktop', 'Cert:\LocalMachine\My' `
    -ErrorAction SilentlyContinue |
    Where-Object { $_.Thumbprint -eq $rdpThumbprint } |
    Select-Object -First 1
if ($null -eq $rdpCertificate) {
    throw 'The RDP listener certificate was not found. Share this error; do not choose another certificate.'
}
$rdpHasher = [System.Security.Cryptography.SHA256]::Create()
try {
    ([BitConverter]::ToString($rdpHasher.ComputeHash($rdpCertificate.RawData))).Replace('-', '').ToLowerInvariant()
} finally {
    $rdpHasher.Dispose()
}
```

输出应为 **64 个十六进制字符**。`SSLCertificateSHA1Hash` 仅用于定位监听器使用的证书；不要把那个 40 位 SHA-1 值填入 Mirage。Mirage 校验的是整个叶证书 DER 的 SHA-256。[监听器证书绑定说明](https://learn.microsoft.com/en-us/troubleshoot/windows-server/remote/remote-desktop-listener-certificate-configurations)

如果命令报错，提供报错即可，不必重建证书或关闭证书校验。证书在测试期间发生变化时，应重新在 Windows 上读取指纹。

## 4. H.264 性能测试前的可选配置

先完成基础连接，再运行 `gpedit.msc`，进入：

计算机配置 → 管理模板 → Windows 组件 → 远程桌面服务 → 远程桌面会话主机 → 远程会话环境。

| 策略 | 本轮配置 |
|---|---|
| 为远程桌面连接配置 H.264/AVC 硬件编码（Configure H.264/AVC hardware encoding for Remote Desktop Connections） | 启用，用于尝试服务端硬件编码；硬件不可用时可能回退软件编码 |
| 为远程桌面连接优先使用 H.264/AVC 444 图形模式（Prioritize H.264/AVC 444 graphics mode for Remote Desktop Connections） | 保持未配置即可；当前客户端只协商 8.1/8.0 与 AVC420，不协商 10.x / AVC444 |

策略含义见 [Microsoft TerminalServer 策略说明](https://learn.microsoft.com/en-us/windows/client-management/mdm/policy-csp-admx-terminalserver#ts_server_avc_hw_encode_preferred)。应用后运行 `gpupdate /force`，再建立新 RDP 连接。公司管理的机器如不允许修改策略，可以先保持现状做基础测试。

服务端硬件编码和 Mac 的 VT 硬解是两个独立条件。启用策略不代表已证明实际选中了 AVC420；测试会检查收到的能力确认、codec 和客户端解码器状态。

## 5. 在 Mac 上运行现有测试

在仓库根目录的 zsh 终端执行。替换地址、电脑名、用户名和指纹。密码在运行时隐藏输入，不放进聊天、命令参数或文件；括号内的环境变量在子 shell 退出后消失。

```zsh
(
  export MIRAGE_RDP_TEST_HOST='192.168.1.20:3389'
  export MIRAGE_RDP_TEST_CERT='替换为64位SHA256指纹'
  export MIRAGE_RDP_TEST_USER='rdptest'
  export MIRAGE_RDP_TEST_DOMAIN='替换为Windows电脑名'
  read -rs 'MIRAGE_RDP_TEST_PASS?RDP 密码：'
  printf '\n'
  export MIRAGE_RDP_TEST_PASS

  go test ./internal/rdp -run '^TestRealServerSecurityTransport$' -v -count=1
)
```

基础连接通过后，仍用上面的环境与隐藏输入方式，把最后一条测试命令换成：

```zsh
MIRAGE_RDP_TEST_GFX=1 go test ./internal/rdp -run '^TestRealServerGraphics$' -v -count=1
```

图形测试需要持续变化的桌面。先用现有 RDP 客户端，以同一测试账号进入 Windows 会话，打开一段本地视频并循环播放，然后选择**断开连接，保留会话**，再运行上述测试。Windows 11 的远程登录可能接管该账号的本地桌面，先保存正在编辑的内容。

图形测试目前请求 1920×1080，在 30 秒内检查 GFX 8.1、AVC420、实际 VT 硬解以及画面回调；静止桌面可能无法触发足够视频编码。它不启动 Mirage 的 GPU 绘制，也不证明 1440p60、4K30 或端到端延迟已经达标。若失败，保留完整测试输出供继续排查，不必为了通过测试关闭 NLA 或证书校验。

## 配好后提供的信息

```text
Windows 版本 / OS build：
RDP 地址（IP:端口）：
电脑名 / 域：
测试用户名：
RDP 叶证书 SHA-256（64 位）：
显卡型号（性能测试用，可稍后提供）：
```

密码只在本机终端隐藏输入。先提供这些非密码信息或基础测试结果，即可继续定位实际连接问题。
