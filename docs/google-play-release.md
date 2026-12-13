# Android 与 Google Play 构建指南

Mirage 的 Android 发布包目标 API 为 36，最低支持 Android 7.0（API 24），包含 `arm64-v8a` 与 `x86_64` 两种架构。

## 构建 AAB

`keel build -target android` 仅生成开发签名 APK，且不包含剪贴板图片 `ContentProvider` 与后台连接保活 Java helper，不能用于正式发布。

正式发布脚本 `scripts/build-android-release.py` 会使用 `go.mod` 中固定的 Keel `cmd/gogio` 编译 `arm64` 和 `x86_64`，编译辅助 Java 组件并重新链接发布 Manifest，最后通过 Google `bundletool` 生成 AAB 并用上传密钥签名。

### 依赖工具

需要安装 Python 3、Go、JDK 17+、Android SDK / NDK（API 36、build-tools 36.0.0）以及 Google `bundletool`（不提交到仓库）：

```sh
mkdir -p dist/tools
curl -fL -o dist/tools/bundletool-all-1.18.3.jar \
  https://github.com/google/bundletool/releases/download/1.18.3/bundletool-all-1.18.3.jar
export ANDROID_HOME=/path/to/android-sdk
python3 scripts/build-android-release.py
```

开发调试 APK 可使用：

```sh
python3 scripts/build-android.py
# 加 --preview 可与正式版并行安装
python3 scripts/build-android.py --preview
```

### 签名密钥配置

- 默认上传密钥路径为 `~/.config/mirage/android-signing/upload.jks`（别名 `mirage-upload`，密码存放在同目录权限为 `0600` 的 `password` 文件中）。请将签名目录妥善备份至私有加密存储，切勿提交到仓库。
- 首次初始化新应用的上传密钥可加 `--init-upload-key`（脚本会拒绝覆盖已有密钥）。
- 使用自定义密钥路径时，显式传入参数：

```sh
python3 scripts/build-android-release.py \
  --sdk /path/to/android-sdk \
  --keystore /path/to/upload.jks \
  --alias your-alias \
  --password-file /path/to/password \
  --out dist/google-play/release
```

- 脚本要求 store password 与 key password 相同；密码通过环境变量传递给签名工具，不会出现在命令行参数或构建报告中。
- 仅做编译与结构检查可加 `--unsigned`（产物会明确标记为 unsigned，不可上传）。
- 脚本拒绝覆盖已有同名 AAB；发新版本前请先在 [keel.json](../keel.json) 递增 `build`，或指定新的 `--out` 目录。

### 自动校验项

发布脚本会在产物目录生成 AAB、构建报告 `.json`、最终 `AndroidManifest.xml` 与公钥证书 `upload-certificate.pem`，并自动验证：

- `bundletool` 包结构与 JAR 签名；
- `arm64` / `x86_64` 所有 ELF LOAD 段的 16 KB 页对齐；
- `allowBackup=false`、`debuggable=false` 与显示版本号；
- 权限审查（出现未预期的新权限时中止构建）。

首次上传 Google Play 时建议启用 Play App Signing，由 Google 管理应用签名密钥，本机密钥仅作为 upload key。切勿将 `dist/android/debug.keystore` 用于正式发布。

## 隐私与 Data safety 核对要点

应用内通过 **Settings → Privacy Policy** 查看离线隐私政策，单一文本来源为 [internal/privacy/policy.txt](../internal/privacy/policy.txt)。

Mirage 不包含广告、分析或自动崩溃上报 SDK，也没有云端账号；连接档案与缩略图仅保存在本地，密码与 WireGuard 密钥通过 Android Keystore 加密并存入 no-backup 目录；WireGuard 为进程内用户态隧道，不使用 Android `VpnService`。

填写 Google Play Data safety 时需按实际数据流核对：

| 数据类型 | 实际用途与去向 | 核对要点 |
| :--- | :--- | :--- |
| 主机、用户名与认证数据 | 发送至用户指定的远程电脑；连接档案保存在本地 | 支持未加密 VNC 时不可勾选“全部数据均在传输中加密” |
| 键盘与指针操作 | 发送至用户指定的远程电脑 | 属于核心应用功能（App functionality） |
| 剪贴板文本 / 图片 | 开启共享后与远端双向交换 | 可在连接配置中关闭 |
| 桌面画面与远程音频 | 从远端接收并在本地显示/播放；缩略图仅本地保存 | 本地仅在用户主动启用麦克风共享时采集 |
| WireGuard 配置与 DNS | 密钥仅存本地；握手至用户配置的 Peer 与 DNS | 不接管系统 VPN |

## 功能测试检查表

发布前建议在真机及 16 KB 页设备上核对 [Android 功能测试检查表](google-play/closed-testing.md)。

## 参考资料

- [Google Play 目标 API 要求](https://support.google.com/googleplay/android-developer/answer/11926878)
- [Android 16 KB 页大小支持与测试](https://developer.android.com/guide/practices/page-sizes)
- [命令行构建 Android App Bundle](https://developer.android.com/build/building-cmdline#bundletool-build)
- [Google Play Data safety 指南](https://support.google.com/googleplay/android-developer/answer/10787469)
