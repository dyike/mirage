# Mirage Google Play 发布


包名 `com.dyike.mirage`，Google Play 应用 ID 为 `4975311765549701777`，开发者账号 YuanFeng。2026-12-07 核对控制台，正式版 0.1.3（11）已全量上线，覆盖 173 个国家和地区。

## 0.1.4（12）正式版更新

2026-12-07 已提交 `0.1.4 (12) - Production`。Publishing overview 的 `Changes in review` 仅列出本次正式版，快速检查正在运行。管理式发布已关闭，审核通过后会向现有 173 个国家和地区全量发布。旧 Alpha build 7 仍在待提交区。

构建基于 Mirage `2e32884` 及当时工作区的 SSH 标签页键盘更新。Keel 的 Android Vulkan 修复已推至上游分支 `fix/android-vulkan-build`，正式包通过 Go Modules 引用 `v0.6.2-0.20261207152207-1cf44d2dfec6`。签名包、源码差异、中英文更新说明、验证结果和送审记录在 `dist/google-play/2026-12-07/build-12/`。

上传证书和权限与 build 11 一致，Play 设备覆盖未缩小。AAB 的签名、包结构和原生库 16 KB 对齐通过校验。同一 AAB 生成的 APK 通过签名与 16 KB zipalign 检查，在 API 36 arm64 模拟器上安装、冷启动成功，进程崩溃日志为空。模拟器使用 4 KB 页，本轮未验证真机和远程会话。发布脚本的 10 项测试、键盘与后台会话专项测试和 `go vet ./...` 通过。全量测试有三项 macOS 音频和标题栏测试失败，详见验证报告。Play 提示缺少混淆映射和原生调试符号。

## 0.1.3 (11) 正式版更新

2026-12-01（北京时间）已通过 Chrome 上传并提交 `0.1.3 (11) - Production`。上传前确认控制台最高 versionCode 为 10，正式版 `0.1.2 (10)` 已上线。提交后 `Changes in review` 仅列出本次正式版更新，快速检查仍在运行，页面估计最多还需 14 分钟，通过后自动进入审核。管理式发布关闭，审核通过后向现有 173 个国家/地区全量分发；本次尚未确认上线。旧 Alpha build 7 未提交。

本版统一键盘按钮尺寸，改善手机横屏和大字体设置页，在平板默认主行直接显示更多常用键；新增 Mac 远程分辨率自适应与独立本地缩放，并优化网络波动时的音频缓冲。中英文更新说明已随版本提交。Google Play 校验没有阻断错误，支持设备范围未缩小，仅提示缺少混淆映射和原生调试符号。

产物位于 `dist/google-play/2026-12-01/build-11/`。基础提交为 `e0bdfa3b0193827794d5dbfe064589cb7ad8325b`，使用发布的 Keel `v0.5.2`，未使用 vendor 或本地 replace。AAB 签名、bundletool 包结构、arm64/x86_64 ELF 16 KB 对齐以及生成 APK 的签名与 16 KB zipalign 检查通过。上传证书和权限与 build 10 一致。AAB SHA-256：`49b3f639041ec6fbe8c491e86890820ac2f24768d2fe4219dfe6368294d6ad2f`。

同一 AAB 生成的 APK 已在 API 36 arm64 模拟器覆盖安装，冷启动返回 `Status: ok`，随后进程仍在运行，该进程的崩溃日志为空。模拟器页大小为 4 KB；未完成真机、远程会话或 16 KB 页设备运行验证。

发布脚本 10 项测试和 `go vet ./...` 通过。发布验证发现，音频提交 `658d29c` 将 macOS 网络 PCM 缓冲上限改为 240 ms，对应测试仍检查旧的 200 ms 上限；本轮仅校正测试，检查从 80 ms 起、每次增加 40 ms、最高 240 ms，音频包测试通过。全量测试仅在此前两项 macOS 标题栏测试失败，其余包通过。结果见同目录 `tests.log`，发布状态见 `delivery-status.json`。

## 0.1.2 (10) 正式版更新

2026-11-25（北京时间）已提交 `0.1.2 (10) - Production`。控制台显示 `1 change sent for review`，`Changes in review` 仅列出本次正式版更新。提交时快速检查仍在运行，预计最多还需 14 分钟，通过后自动进入审核。管理式发布关闭，审核通过后向现有 173 个国家/地区全量分发；提交时线上仍为 `0.1.1 (9)`。旧 Alpha build 7 未提交。

本版重新设计移动端键盘停靠栏，键盘和麦克风悬浮按钮可拖动并收起到屏幕边缘；新增主动进入画中画的操作，改善 Android 画中画切换，并显示服务端断开原因。中英文更新说明已提交。

构建基于 `1b5d17215f1af40f9c199774456cf025aaaf9f38`，仅递增版本至 0.1.2、build 至 10，使用发布的 Keel `v0.5.2`，无本地 replace 或 vendor。上传证书与 build 9 一致。AAB 签名、bundletool 校验、arm64/x86_64 ELF 16 KB 对齐，以及同一 AAB 生成 APK 的签名和 16 KB zipalign 检查均通过。最低 API 24、目标 API 36，权限未增加，Play 支持设备范围未缩小。控制台仅提示缺少混淆映射和原生调试符号。

发布脚本 10 项测试和 `go vet ./...` 通过。全量测试仍在两项既有 macOS 标题栏测试失败：`TestMacSessionTitlebarKeepsNameCenteredAndExpandsLeft`、`TestMacSidebarChromeReachesTopAndMatchesPage`；排除这两项后 UI 测试通过，其余包通过。同一 AAB 生成的 APK 在 API 36 arm64 模拟器安装、冷启动成功，随后进程仍在运行，崩溃日志为空。未完成真机、远程会话及 16 KB 页设备运行验证。

产物、验证报告和送审状态位于 `dist/google-play/2026-11-25/build-10/`。AAB SHA-256：`15007119a00b7a80f60e566d78d0684a171c5db075af65302954d54d1f7973c1`。后续状态以 [Publishing overview](https://play.google.com/console/u/0/developers/5426740125234560033/app/4975311765549701777/publishing) 为准。

## 0.1.1 (9) 正式版更新

2026-11-22（北京时间）已提交 `0.1.1 (9) - Production`。控制台显示 `1 change sent for review`，`Changes in review` 列出本次正式版更新。提交时快速检查正在运行，页面估计最多还需 14 分钟，通过后自动进入审核。管理式发布关闭，审核通过后向现有 173 个国家/地区全量分发；提交时线上版本仍为 `0.1.0 (8)`。旧的 Alpha build 7 草稿未提交。

本版改进连接编辑界面和深色主题，SSH 终端内置 Nerd Font，改进移动端键盘启动、触摸输入区域、Mac 屏幕共享认证及音视频和显示器选择，并提供远程分辨率跟随窗口的可选设置。中英文更新说明已随版本提交。

构建基于提交 `388ceb09020068f0c60637a13ccfb90e4686ed34`，使用 Go Modules 中的 Keel `v0.5.1`，未使用 `replace` 或 `vendor/`。将 `keel.json` 的 build 从 8 增至 9，版本为 0.1.1。签名证书与上次发布一致。AAB 签名、bundletool 结构、arm64/x86_64 ELF 16 KB 对齐及生成 APK 的签名和 16 KB zipalign 检查通过；最低 API 24、目标 API 36。权限与 build 7 相同：网络、网络状态修改、前台连接服务、保持唤醒与振动，没有新增相机或麦克风权限。

发布脚本 10 项测试和 `go vet ./...` 通过。`go test ./...` 有两项既有 macOS 标题栏测试失败：`TestMacSessionTitlebarKeepsNameCenteredAndExpandsLeft` 和 `TestMacSidebarChromeReachesTopAndMatchesPage` 仍假定标题栏始终可见，与提交 `bee96cf` 新增的自动隐藏行为不符；其余包通过，排除这两项后的 UI 测试也通过。本轮未修改这些测试或运行时代码。

从同一 AAB 生成 APK，在独立 Android 16 / API 36 arm64 模拟器安装成功，冷启动返回 `Status: ok`，随后确认进程仍在运行且崩溃日志为空。该模拟器为 4 KB 页，16 KB 兼容性仅完成静态检查；没有连接的真机，未测试远程桌面会话、音视频及输入。Google Play 校验没有阻断错误，设备覆盖未缩小，仍提示缺少混淆映射和原生调试符号。

产物、源码版本补丁、验证报告和送审状态保存在 `dist/google-play/2026-11-22/build-9/`。AAB SHA-256：`f399701a02e8e0a315b80505ff3bfe60649073703e571d42ca4b7cd78faf79bf`。后续状态以 [Publishing overview](https://play.google.com/console/u/0/developers/5426740125234560033/app/4975311765549701777/publishing) 为准。

本机签名文件已迁移至 `~/.config/android_sign/`，Android SDK 已迁移至 `~/Library/Android/sdk`。脚本仍保留原默认签名路径，当前构建应显式指定：

```sh
python3 scripts/build-android-release.py \
  --sdk "$HOME/Library/Android/sdk" \
  --keystore "$HOME/.config/android_sign/upload.jks" \
  --password-file "$HOME/.config/android_sign/password" \
  --out dist/google-play/2026-11-22/build-9
```

该命令仅记录本次构建参数，已有 AAB 时脚本会拒绝覆盖；下次发布先递增 build，并使用新的输出目录。

## 0.1.0 (4) 封闭测试更新

2026-10-28 12:25（北京时间）已将 `0.1.0 (4) - Closed Alpha` 提交到现有 Alpha 轨道。Google 提示提交新版会取消并重新启动 build 3 的审核；已按用户要求确认。提交后 Publishing overview 的 `Changes in review` 仅列出 build 4，快速检查仍在运行，页面估计最多还需 14 分钟。检查通过后自动送审，审核通过后自动向现有 Alpha 测试者全量分发；当前仍由 build 2 提供已发布版本，不能把 build 4 视为已可安装。

build 4 包含当前工作区的全部最新改动：输入法切换新增预设和自定义快捷键，连接信息改进校准后的延迟估计及实际音视频解码器显示，修复剪贴板错误中断后续键盘或指针输入的问题，并调整连接配置标签和视图切换。沿用包名、上传密钥、测试者名单和 173 个国家/地区，新增中英文更新说明。

全量 `go test ./...` 通过。`go vet ./...` 发现既有导航测试使用未命名字段的 `f32.Point` 字面量，改为具名字段后通过；该修改后的 UI 测试也通过。签名、bundletool 包结构、arm64/x86_64 ELF 16 KB 对齐及 `git diff --check` 均通过。权限仍只有 INTERNET，最低 API 24、目标 API 36。Play 校验没有阻断错误，支持设备范围未缩小；仍提示缺少混淆映射和原生调试符号。本轮没有连接的 adb 设备，未重做 Android 安装、启动及远程会话验证。

本轮构建包含用户授权的未提交代码，基础提交为 `63c99475ca67d2384dcbfbb7c4c19e6070ab63df`，已将 `keel.json` 的 build 从 3 增至 4。产物、工作区补丁、验证报告、更新说明及提交截图位于 `dist/google-play/2026-10-28/build-4/`。AAB SHA-256：`d6cb7627dfb48c4150808008c29b725413825fb36b6b926fd06e54cc8011c207`。

## 0.1.0 (3) 封闭测试更新

2026-10-28 上传前核对 Play Console：build 2 已在 Alpha 封闭测试轨道向测试者提供，当时最高 versionCode 为 2。本轮将 build 增至 3，沿用 Alpha 轨道和现有测试者范围。

更新包括移动端控件尺寸、返回手势、选中状态和网格/列表间距；连接信息增加协议、传输方式、实际编码、接收码率及输入/输出帧率；Android 视频色彩转换使用 ARM64 向量运算。画面总延迟仍标为“未测量”，网络 RTT 仅作为诊断数据，不能作为画面总延迟。

build 3 已于 2026-10-28（北京时间）上传并提交至 Alpha 封闭测试，发布名称为 `0.1.0 (3) - Closed Alpha`，包含中英文更新说明。控制台的 Publishing overview 显示 `Changes in review`；提交时快速检查仍在运行，页面估计最多还需 13 分钟，检查通过后自动送审。管理式发布已关闭，审核通过后自动向现有 Alpha 测试者全量分发；该次审核后来因用户提交 build 4 被取消并重新启动，build 3 未确认发布。

构建源提交为 `89d486737a6bcb2b48243c25f98c0833cff99ca7`，构建时工作区干净。AAB 签名、bundletool 包结构及 arm64/x86_64 两种架构的 ELF 16 KB 对齐检查均通过；最低 API 24、目标 API 36，权限只有 INTERNET。Play 校验无阻断错误，支持设备范围与 build 2 相同；仍提示缺少混淆映射和原生调试符号。

本轮产物目录为 `dist/google-play/2026-10-28/build-3/`，包含签名 AAB、构建报告、Manifest、上传证书及提交截图 `closed-alpha-build-3-submitted.jpg`。AAB 的 SHA-256 为 `76e3f26e293ed79b6ebc915a68c7dfa684fb0f2a204983a0445432f0034210fe`。后续审核状态以 [Publishing overview](https://play.google.com/console/u/0/developers/5426740125234560033/app/4975311765549701777/publishing) 为准。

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

Google Play 的自动保护拒绝了 minSdk 23 的首个上传包：该保护要求 minSdk 至少为 24。当前 `keel.json` 将最低系统调整为 Android 7.0（API 24），build 增至 2，并保留付费保护。build 2 已重新构建，签名、包结构与 ELF 对齐验证通过。

默认上传密钥位于 `~/.config/mirage/android-signing/upload.jks`，别名 `mirage-upload`，密码存放于同目录的 `password` 文件，权限为 0600。公钥证书为 `upload-certificate.pem`。请把整个签名目录备份到私有密码库或加密存储；不要提交、上传或公开私钥与密码文件。

`--init-upload-key` 仅用于尚无上传密钥的新应用，拒绝覆盖现有密钥。本次已创建密钥，后续构建不再加此参数。使用其他已有密钥时：

```sh
python3 scripts/build-android-release.py \
  --keystore /private/path/upload.jks --alias existing-alias \
  --password-file /private/path/password
```

当前脚本要求 store password 与 key password 相同。密码通过环境传递给签名工具，不出现在命令参数和报告中。只做编译检查可加 `--unsigned`，此产物明确标为 unsigned，不可上传。脚本拒绝覆盖已有同名 AAB；更新前在 `keel.json` 增大 `build`，或指定新的 `--out` 目录。

2026-10-26 已将 build 2 上传到 Google Play，控制台确认 API 24+、target SDK 36，并发布到内部测试轨道。该版本尚未经过正式审核，也未公开上架。发布校验没有阻断错误，警告包括未配置测试者、缺少混淆映射和原生调试符号；Go 构建未使用 R8/ProGuard，原生符号仍可在后续补充。

随后已创建包含账号本人邮箱的 `Mirage Internal Testers` 名单并绑定到该轨道，状态为 Active。[内部测试邀请](https://play.google.com/apps/internaltest/4700297087475619295)已验证可以打开。测试者需要使用获准的 Google 账号接受邀请后安装；应用首次审核前显示临时名称 `com.dyike.mirage (unreviewed)`。此轨道不计入正式发布所需的封闭测试。

### 封闭测试进度（2026-10-26）

Alpha 轨道 ID 为 `4698643164513407954`，已有 173 个国家/地区和包含 27 个账号的 `Mirage Internal Testers` 名单。已从包库加入 `0.1.0` / versionCode `2`，保存发布 `0.1.0 (2) - Closed Alpha`，反馈邮箱为 `i@ityike.com`。发布校验仅提示缺少混淆映射和原生调试符号，没有安装包阻断错误。

`0.1.0 (2) - Closed Alpha` 已于 2026-10-26 23:40（北京时间）连同商店详情、分级、目标受众、隐私政策、Data safety 等共 14 项变更提交。Google Play 的 [Publishing overview](https://play.google.com/console/u/0/developers/5426740125234560033/app/4975311765549701777/publishing) 显示 `Changes in review`。当时快速检查仍在运行，页面估计最多还需 14 分钟，通过后自动进入审核；尚未审核通过或开始累计封闭测试天数。

随后用户准备了公网 Windows Server 2025。Mirage 的 NLA 认证与 1280×720 桌面激活已通过；8 秒只读接收得到 33 次画面更新、737,652 字节，无会话错误或帧超时。本轮没有发送键鼠操作，也没有测试音频、剪贴板或 Android UI。随后以用户创建的审核专用普通账号重新验证：8 秒内收到 10 次画面更新、226,883 字节，会话无错误；账号和英文连接步骤已保存至 Google Play 的 Sign in details，并关闭额外向 Google 及合作伙伴设备提供凭据的测试选项。密码不写入仓库。无密码的验证报告保存在 `dist/google-play/2026-10-26/review-rdp-validation.json`。

此前 Google 预检接口超时导致提交按钮不可用。用户重启浏览器后恢复，重新填写的 Data safety 问卷已收到 `Change saved` 确认，并随本次变更提交。未修改路由器配置。提交截图保存在 `dist/google-play/2026-10-26/closed-alpha-submitted.png`。

名单中的 27 个账号不代表已有 27 人加入。审核通过且轨道开放后，测试者才能通过控制台给出的封闭测试链接加入；目前邀请链接仍不可用。至少 12 人需连续加入 14 天，并实际测试、反馈。付费应用的封闭测试默认需要购买；已参加内部测试的人需先退出内部测试，再加入封闭测试。[测试者说明和检查表](google-play/closed-testing.md)记录了参加步骤与功能检查项。

本次产物位于 `dist/google-play/2026-10-26/`：

- `mirage-0.1.0-2-release.aab`：上传包。
- 同名 `.json`：包哈希、源码提交、工作区状态、SDK、权限、原生库和验证结果。
- `AndroidManifest.xml`：最终 AAB Manifest。
- `upload-certificate.pem`：可公开的上传证书。
- `privacy-policy.html`：从应用内同一文本导出的政策网页，补齐联系方式后发布到公开 HTTPS 地址。

脚本验证 bundletool 包结构、JAR 签名及两种架构所有 ELF LOAD 段的 16 KB 对齐，设置 `allowBackup=false`、`debuggable=false`，修正显示版本为 `0.1.0`。最终权限应仅为 `android.permission.INTERNET`；出现新权限时停止构建，要求先审查。ELF 对齐与结构检查不能代替设备上的连接、输入、音频和解码测试。

首次上传时使用 Play App Signing，由 Google 管理应用签名密钥，本机密钥只作为 upload key。不要把 `dist/android/debug.keystore` 用于正式上传。

## 商店资料

中英文名称、简介、完整描述与更新说明位于 [google-play](google-play/)。控制台已创建默认语言 `en-US`、分类 `Productivity` 的付费应用，US$1.99 价格尚未保存。

商店 [图标](google-play/graphics/icon.png) 为 512×512，沿用现有 Android 图标；[宣传图](google-play/graphics/feature-graphic.png) 为 1024×500，已检查文字与尺寸，使用内置 ImageGen 基于现有图标生成。[生成提示词](google-play/graphics/feature-graphic.prompt.json) 一并保存。两张图均无透明通道。

英文简介、完整描述、图标和宣传图已上传并保存为商店详情草稿，手机截图尚未补齐。无健康功能声明已保存；连同隐私政策、无广告、非政府应用、无金融功能、分类与联系方式，基础设置已完成 6/13 项。

正式填写前还缺：

- 当前版本的真实手机截图至少两张。旧的 `dist/android-review/` 截图仅供检查，未经筛选不能直接提交。
- 面向审核人员的可用测试桌面、凭据和连接步骤；只写“用户自己准备电脑”不足以让审核人员验证完整功能。使用独立测试环境，不提供个人桌面或生产密码。
- 目标受众、IARC 内容分级问卷、发布国家/地区和税务/商家付款资料。支持付费应用需要完成 Google payments 商家设置；由账号本人填写银行与身份信息并接受相关协议。

商店应从创建时就选择 Paid。美国价格设置为 US$1.99，其他地区由 Play 按汇率和当地规则生成后检查；最终到账受税费与平台费用影响。当前没有应用内购买或订阅，不需要为一次性购买新增应用内 Billing SDK。

## 隐私与 Data safety

应用内通过 Settings → Privacy Policy 查看完整离线政策。单一文本来源为 [policy.txt](../internal/privacy/policy.txt)，公开网页必须与此保持一致。当前政策包含开发者 YuanFeng 和支持邮箱 `i@ityike.com`，有效日期为 2026-10-26。政策已发布到 [飞书文档](https://my.feishu.cn/wiki/TJmowtEN3iXTPUk0TTYcqQnXnqh)，分享范围为“互联网获得链接的人可阅读”，不允许公众编辑。用户选择飞书托管；之前创建的 Sites 项目没有部署。

代码与权限审查结果：没有广告、分析或自动崩溃上报 SDK，没有 Mirage 云账号；连接档案与缩略图存本地；密码及 WireGuard 密钥使用 Android Keystore 加密并存入 no-backup 目录；Android 不申请相机、麦克风、通讯录、定位或共享存储权限。WireGuard 是进程内隧道，不使用 Android VpnService。

Data safety 不能仅凭“没有统计 SDK”就填写“不收集”。下表是填写前的实际数据流清单：

| 数据 | 实际用途与去向 | 填写时需检查 |
| --- | --- | --- |
| 主机、用户名和认证数据 | 用户指定的远程电脑；连接档案可保存在本地 | 普通 VNC 与其他认证方式的传输保护、User IDs/其他个人信息分类 |
| 键盘和指针操作 | 用户指定的远程电脑 | 是否属于需申报的用户生成内容；按 App functionality 描述 |
| 剪贴板文字 | 启用后与远端双向交换，新连接默认启用 | 属于可关闭功能；本地剪贴板可能包含个人资料 |
| 桌面画面、远程声音 | 从远端接收，在设备显示/播放；桌面预览可落盘 | 不录制本机麦克风；预览仅本地保存 |
| WireGuard 配置和 DNS 查询 | 密钥在本地；握手到配置的 peer，查询到配置的 DNS | 不接管系统 VPN；远端与 DNS 服务可能另有数据处理 |

Google 将“发出设备”与“开发者是否收到”分开定义；用户主动发起的传输可能适用 sharing 例外，但不自动免除 collection 申报。端到端加密也有单独例外。Mirage 支持未加密 VNC，不能勾选“全部用户数据均在传输中加密”。本次已按实际数据流修正控制台原先的“不收集”回答：申报 User IDs、App interactions 和 Other user-generated content，仅用于 App functionality；用户主动连接和同步适用 sharing 例外，未申报向第三方共享。账号标识和文本内容可选，会话交互为必需；不承诺远端只作内存处理、不承诺全部传输加密。Mirage 不创建云账号，外部账号由用户在远程电脑上创建；开发者未提供远端数据删除请求机制。问卷已确认保存成功，并随 Alpha 版本一同提交；当前处于 Google 快速检查阶段。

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
