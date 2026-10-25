# Mirage Google Play 发布

应用按一次性付费 US$1.99 准备，包名 `com.dyike.mirage`，首版 `0.1.0`，versionCode `1`。Google Play Console 中的应用与价格尚未创建：2026-10-25，YuanFeng 个人账号已提交身份材料，Google 正在审核，页面提示可能需要几天；Android 真机验证已不再出现在待办中。联系电话验证仍需等待身份审核通过。刷新后重试 Create app，仍提示必须先完成账号验证。

## 构建 AAB

`keel build -target android` 生成开发签名 APK，不能代替本流程。发布脚本使用 `go.mod` 固定的 Keel `cmd/gogio` 编译 arm64 和 x86_64，重新链接发布 Manifest，再通过 Google bundletool 构建 AAB，最后用上传密钥签名。不会修改 Keel 依赖源码。

需要 Python 3、Go、JDK 17+、Android SDK/NDK 和 Google bundletool。本机 SDK 位于 `/opt/homebrew/share/android-commandlinetools`，已安装 API 36 和 build-tools 36.0.0。bundletool 不提交到仓库：

```sh
mkdir -p dist/tools
curl -fL -o dist/tools/bundletool-all-1.18.3.jar \
  https://github.com/google/bundletool/releases/download/1.18.3/bundletool-all-1.18.3.jar
export ANDROID_HOME=/opt/homebrew/share/android-commandlinetools
python3 scripts/build-android-release.py
```

当前 bundletool 文件 SHA-256 为 `a099cfa1543f55593bc2ed16a70a7c67fe54b1747bb7301f37fdfd6d91028e29`。

默认上传密钥位于 `~/.config/mirage/android-signing/upload.jks`，别名 `mirage-upload`，密码存放于同目录的 `password` 文件，权限为 0600。公钥证书为 `upload-certificate.pem`。请把整个签名目录备份到私有密码库或加密存储；不要提交、上传或公开私钥与密码文件。

`--init-upload-key` 仅用于尚无上传密钥的新应用，拒绝覆盖现有密钥。本次已创建密钥，后续构建不再加此参数。使用其他已有密钥时：

```sh
python3 scripts/build-android-release.py \
  --keystore /private/path/upload.jks --alias existing-alias \
  --password-file /private/path/password
```

当前脚本要求 store password 与 key password 相同。密码通过环境传递给签名工具，不出现在命令参数和报告中。只做编译检查可加 `--unsigned`，此产物明确标为 unsigned，不可上传。脚本拒绝覆盖已有同名 AAB；更新前在 `keel.json` 增大 `build`，或指定新的 `--out` 目录。

产物位于 `dist/google-play/`：

- `mirage-0.1.0-1-release.aab`：上传包。
- 同名 `.json`：包哈希、源码提交、工作区状态、SDK、权限、原生库和验证结果。
- `AndroidManifest.xml`：最终 AAB Manifest。
- `upload-certificate.pem`：可公开的上传证书。
- `privacy-policy.html`：从应用内同一文本导出的政策网页，补齐联系方式后发布到公开 HTTPS 地址。

脚本验证 bundletool 包结构、JAR 签名及两种架构所有 ELF LOAD 段的 16 KB 对齐，设置 `allowBackup=false`、`debuggable=false`，修正显示版本为 `0.1.0`。最终权限应仅为 `android.permission.INTERNET`；出现新权限时停止构建，要求先审查。ELF 对齐与结构检查不能代替设备上的连接、输入、音频和解码测试。

首次上传时使用 Play App Signing，由 Google 管理应用签名密钥，本机密钥只作为 upload key。不要把 `dist/android/debug.keystore` 用于正式上传。

## 商店资料

中英文名称、简介、完整描述与更新说明位于 [google-play](google-play/)。拟定默认语言 `en-US`，分类 `Productivity`，付费 USD 1.99；这些选项尚未保存到控制台。

商店 [图标](google-play/graphics/icon.png) 为 512×512，沿用现有 Android 图标；[宣传图](google-play/graphics/feature-graphic.png) 为 1024×500，已检查文字与尺寸，使用内置 ImageGen 基于现有图标生成。[生成提示词](google-play/graphics/feature-graphic.prompt.json) 一并保存。两张图均无透明通道。

正式填写前还缺：

- 公开支持邮箱；隐私政策中的开发者身份及直接联系方式也要补齐。
- 不需登录、可公开访问的 HTTPS 隐私政策 URL。仓库是私有仓库，GitHub 文件链接不能充当公开政策地址。
- 当前版本的真实手机截图至少两张。旧的 `dist/android-review/` 截图仅供检查，未经筛选不能直接提交。
- 面向审核人员的可用测试桌面、凭据和连接步骤；只写“用户自己准备电脑”不足以让审核人员验证完整功能。使用独立测试环境，不提供个人桌面或生产密码。
- 目标受众、IARC 内容分级问卷、发布国家/地区和税务/商家付款资料。支持付费应用需要完成 Google payments 商家设置；由账号本人填写银行与身份信息并接受相关协议。

商店应从创建时就选择 Paid。美国价格设置为 US$1.99，其他地区由 Play 按汇率和当地规则生成后检查；最终到账受税费与平台费用影响。当前没有应用内购买或订阅，不需要为一次性购买新增应用内 Billing SDK。

## 隐私与 Data safety

应用内通过 Settings → Privacy Policy 查看完整离线政策。单一文本来源为 [policy.txt](../internal/privacy/policy.txt)，公开网页必须与此保持一致。当前支持联系写的是商店开发者联系方式，在提供公开邮箱后，应替换为明确的邮箱或支持 URL，再发布网页并重新构建。

代码与权限审查结果：没有广告、分析或自动崩溃上报 SDK，没有 Mirage 云账号；连接档案与缩略图存本地；密码及 WireGuard 密钥使用 Android Keystore 加密并存入 no-backup 目录；Android 不申请相机、麦克风、通讯录、定位或共享存储权限。WireGuard 是进程内隧道，不使用 Android VpnService。

Data safety 不能仅凭“没有统计 SDK”就填写“不收集”。下表是填写前的实际数据流清单：

| 数据 | 实际用途与去向 | 填写时需检查 |
| --- | --- | --- |
| 主机、用户名和认证数据 | 用户指定的远程电脑；连接档案可保存在本地 | 普通 VNC 与其他认证方式的传输保护、User IDs/其他个人信息分类 |
| 键盘和指针操作 | 用户指定的远程电脑 | 是否属于需申报的用户生成内容；按 App functionality 描述 |
| 剪贴板文字 | 启用后与远端双向交换，新连接默认启用 | 属于可关闭功能；本地剪贴板可能包含个人资料 |
| 桌面画面、远程声音 | 从远端接收，在设备显示/播放；桌面预览可落盘 | 不录制本机麦克风；预览仅本地保存 |
| WireGuard 配置和 DNS 查询 | 密钥在本地；握手到配置的 peer，查询到配置的 DNS | 不接管系统 VPN；远端与 DNS 服务可能另有数据处理 |

Google 将“发出设备”与“开发者是否收到”分开定义；用户主动发起的传输可能适用 sharing 例外，但不自动免除 collection 申报。端到端加密也有单独例外。Mirage 支持未加密 VNC，不能勾选“全部用户数据均在传输中加密”。在控制台结合实际问项逐类填写，当前尚未提交 Data safety 声明。

## 控制台顺序

1. 账号本人完成身份、真机、电话验证；付费分发还需完成商家/付款资料。
2. 创建 Mirage 应用，选择 App、默认英语、Paid，完成必须由本人确认的协议。
3. 配置 Play App Signing，上传正式签名 AAB，优先内部测试。
4. 填写商店资料、支持联系方式、隐私政策、广告声明、App access、内容分级、目标受众及 Data safety；设置 USD 1.99 和发布地区。
5. 使用 Play 生成的安装包测试手机/平板、Android 16、16 KB 页设备、连接与重连、软硬键盘、密码存取、剪贴板开关、WireGuard 与音视频。检查 pre-launch report。
6. 若账号适用新个人开发者规则，进行至少 12 名测试者连续加入至少 14 天的封闭测试，再申请正式发布权限。内部测试不能替代该要求。
7. 完成审核所需访问条件后提交；审核通过与实际上线状态以控制台为准。

## 本次本地验证

2026-10-25 已生成正式上传签名 AAB，结构验证、签名验证与两种架构的 ELF 对齐检查通过。从该 AAB 使用 bundletool 生成 universal APK，`zipalign -c -P 16 -v 4` 检查通过。该测试 APK 使用 bundletool 的开发签名，不能替代正式 AAB。

已创建独立 `mirage-play-16kb` 模拟器，镜像为 Android 16 / API 36 `google_apis_ps16k` arm64，`getconf PAGE_SIZE` 返回 `16384`；从 AAB 生成的 APK 安装成功，Activity 冷启动返回 `Status: ok`，进程继续运行。此轮仅验证安装与启动，尚未完成远程桌面会话、音视频和真机兼容测试，也没有生成当前版本的商店截图。

`go test ./...`、`go vet ./...`、更新后的 UI 测试及 12 个 Python 脚本测试通过。新增 UI 测试检查手机尺寸下政策长文滚动、返回按钮可达性及未保存设置的保留。报告与日志保存在 `dist/`，没有上传到 Google。

## 已核对的 Google 官方资料

核对日期：2026-10-25。

- [目标 API 要求](https://support.google.com/googleplay/android-developer/answer/11926878)：2026-08-31 起新应用与更新要求 API 36。
- [16 KB 页支持与测试](https://developer.android.com/guide/practices/page-sizes)。
- [命令行构建 App Bundle](https://developer.android.com/build/building-cmdline#bundletool-build)。
- [Data safety 定义与例外](https://support.google.com/googleplay/android-developer/answer/10787469)。
- [审核准备与隐私政策](https://support.google.com/googleplay/android-developer/answer/9859455)。
- [个人账号封闭测试要求](https://support.google.com/googleplay/android-developer/answer/14151465)。
