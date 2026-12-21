# Linux 桌面端 Skydive

在 Mac 屏幕共享或 VNC 会话中，点击标题栏「…」左侧的声波按钮。蓝色按钮和底部的 Listening 表示正在共享远端画面和麦克风。可以问「会议是几点？」。播报中可直接插话或说「停止」。再次点击声波按钮或字幕旁的停止按钮会断开实时连接，结束收音和画面共享。

要用文字，点击声波左边的键盘按钮。文字模式需要本机新版 Perch，不打开麦克风，不播报语音。点击底部 Ask Skydive 输入框，输入最多 512 个字符，按回车或点击上箭头发送。文字模式同样锁定视图，持续传输画面并逐步操作。切换语音和文字会新建会话，清空本次历史。

底部字幕卡会显示语音转写和本轮回答。收音、空转写、播报结束或插话都不会清空上一条回答。新回答有了文字才更新。用左右箭头翻看本次会话最近 8 条回答，长回答可以滚动阅读。插话取消生成时，只能回看已收到的部分。记录只保存在内存中，结束 Skydive 后清空。

普通语音问答默认只回答一句，字幕和播报最多 32 个字符。说「详细讲讲」或「展开说」可让当前回答更长。单独说「嗯」「好的」「谢谢」时不会继续接话。说「停」或「别说了」可以打断播报。

## 让模型操作远端桌面

使用本机回环地址连接新版 Perch。直接描述目标，例如「麻烦把 sky dy 放到中间那个框里搜一下」「把单据填进去，先别提交」或「这个页面是做什么的」。模型使用文字请求或最终语音转写、最新 VNC 截图和已经完成的步骤决定下一步。问答可以直接结束，每次操作后，Mirage 在视频流中标记新采样的画面，Perch 用这张画面确认效果。输入和回车是两个独立动作。输入后再次查看截图，确认内容和目标，再根据请求决定是否按回车。

- Mirage 只允许本机端点在已开启的 Skydive 会话中执行受支持的动作。远程端点以及未协商 Computer Use 的旧端点只提供问答。
- 运行 `mirage -skydive-commands` 可以查看可用动作。两端须协商 `actionSchema=2`。模型可返回 `click`（左、中、右键，单击或双击）、`move`、`drag`、`scroll`、`type`、`key`、`wait` 和 `done`。组合键按顺序按下，反序松开。每轮最多执行 10 步。点击时蓝圈显示模型选定的落点。
- 模型按任务生成输入内容，包括网址。Mirage 保留空格和标点，单次最多 512 个字符。Mac 扩展剪贴板模式会覆盖远端剪贴板，收到确认后发送 ⌘V。其他连接使用 VNC 键码，中文支持取决于服务端。
- Mac 会话使用本机 Tesseract 检查菜单栏和浏览器焦点。无法确认浏览器在前台时拦截 ⌘L 和网址粘贴，无法确认地址时拦截紧随其后的回车。隐藏菜单栏、非标准工具栏或识别失败都可能触发拦截。
- 模型可能误读画面，语音转写也可能出错。请避免在终端、支付页或密码框中开启自动操作。插话、新的手动输入、切换会话或停止共享可中止后续步骤，已经发出的操作不会撤回。

## 画面、坐标和日志

新版 Mirage 和本机 Perch 协商 `hevc-v1`。开启后，无论是否说话，Mirage 都按每秒 5 次采样锁定的远端区域。画面有变化时发送 H.265，静止时复用上一帧。麦克风、视频、播报和操作回执可以同时传输。Perch 在后台提前计算视觉特征。推理慢于画面变化时，优先处理操作标记的帧，其余只保留最新待处理帧。模型继续在收到最终转写或文字请求后决定操作，插话可取消正在等待的动作。

Mirage 发送锁定区域的原始宽高和偏移。Perch 将视觉编码器实际使用的宽高传给模型，例如 896 × 576。模型使用截图绝对像素，原点在左上角，向右和向下为正。Mirage 将坐标映射到锁定的 VNC 区域并加上偏移，点击或拖拽前核对起点附近的像素。

```sh
tail -F "${XDG_CACHE_HOME:-$HOME/.cache}/mirage/skydive/controls.log"
```

Mirage 日志中的 `video.start codec=hevc` 表示连续串流已开启。旧 Perch 未协商串流时会记录 `codec=jpeg mode=legacy_step`，只在步骤后发送 JPEG。设置 `PERCH_REALTIME_DEBUG=1` 时，Perch 的 `video.frame` 记录首个及每 25 个视频包，`features_wait_ms` 是决策前等待视觉特征和推理槽位的时间。

`computer_use=true` 表示启用了本机视觉控制，`asr.final route=vision` 表示转写进入模型。用 `computer.step` 和 `computer.result` 的 id 对照前后步骤。`frame` 是原始 VNC 坐标，`desktop` 是协议映射后的坐标。`write_ok=true` 表示指针事件写入协议，`computer.result ok=true` 表示步骤完成且已采集后续截图。`rejected=true` 表示焦点未通过检查，动作未发送。是否达到目标仍需看远端画面。Mirage 操作日志不记录输入原文和截图。

## 安装和启动

仅升级串流功能时，在 Mirage 目录运行 `./scripts/setup-skydive --video-only`，然后重启两端。这一步需要 C 编译器、pkg-config 和支持 libx265 的 FFmpeg 开发库（libavcodec、libavutil、libswscale）。脚本将两端共用的编解码程序安装至当前用户缓存目录的 `mirage/skydive/skydive-hevc`。完整安装已包含这一步。

Mirage 需要 PulseAudio 或 PipeWire-Pulse、`parecord` 和 `pacat`。Perch 主机需要 Tesseract 和英文语言包。首次在同一台机器安装时，从 Mirage 根目录运行以下命令。安装脚本通过 uv、curl、unzip 和 sha256sum 准备 Python 3.11 环境、中文 Paraformer 和 Vosk 模型、Silero VAD、备用 WebRTC VAD、Piper 华燕语音及简体中文 OCR 数据，存放在用户缓存目录的 `mirage/skydive` 下。在 PipeWire-Pulse 上，安装好 `pw-cli`、`pactl` 和 PipeWire 的 WebRTC 回声消除插件后，Mirage 会在每次会话期间创建一个临时的 Mirage Skydive 麦克风。它用本机扬声器输出作为回声参考，只有处理后的麦克风信号会作为音频发往 Perch。退出会话时移除临时设备，不修改系统默认设备。缺少组件时会使用原麦克风，此时建议戴耳机。

```sh
./scripts/setup-skydive
go build -o bin/mirage-skydive ./cmd/mirage
../perch/scripts/perch serve qwen4-35b-a3b
```

使用同级 Perch 的视觉版本和 Qwen4 权重。将匹配的 `mmproj-BF16.gguf` 放在模型分片目录的上级，或在 Perch 端设置 `PERCH_REALTIME_MMPROJ`。已有旧版 Perch 时先退出旧进程，避免同时载入两份模型。等待服务就绪，再从另一终端启动 `./bin/mirage-skydive`。Linux 版 Mirage 是单实例应用，更新后需重新启动。

## 配置和数据范围

按 `Ctrl+,` 打开 Settings，进入 Connections 下的 Skydive。保存后，下次开启会话时生效。

- 默认端点是 `ws://127.0.0.1:8080/v1/realtime`，默认模型是 `qwen4-35b-a3b`。支持 ws 或 wss 地址，填服务根地址或以 `/v1` 结尾的地址会自动补齐路径。
- 端点须支持 `perch.realtime.v1` WebSocket 子协议。旧版 Chat Completions 和通用的 OpenAI Realtime 服务不能直接使用此协议。Perch 默认只在本机监听，跨机器部署请使用可信的 wss 端点及鉴权代理。设置 `MIRAGE_SKYDIVE_API_KEY` 后，Mirage 会将 Bearer 令牌发送给所选端点，切换前请核对或清除。
- 共享期间锁定显示器、缩放、平移和自适应分辨率，窗口变化只影响本地适配比例。退出时恢复先前的显示模式。切换会话、断线或远端尺寸和裁剪区域改变会停止共享。
- Mac 到 Mirage 保留原有的 H.265 优先协商和码率设定。Linux 上的 AMD 1002:1586 使用 GStreamer Vulkan Video 硬解 H.265，需安装 `vulkanh265dec` 和 `vulkandownload`。此路径回读 BGRA，避开本机出现崩溃的 VA-API 解码器。环境变量 `MIRAGE_LINUX_HEVC=vulkan` 可用于指定这一路径。
- Mirage 到 Perch 使用同一条 WebSocket 全双工收发。每 20 毫秒发送一块 16 kHz 单声道 PCM。本机视觉控制持续传输 H.265，普通问答模式每 500 毫秒发送 JPEG。画面只含选中的远端区域。服务端下发字幕和 22.05 kHz 单声道 PCM。
- 播报时持续收音，识别到新的非空转写时取消上一次生成、合成和播放。Silero VAD 分段，Vosk 返回中间转写，默认使用 Paraformer 在本机 CPU 上复核整句话，也可通过 Perch 的 `PERCH_REALTIME_ASR=qwen3` 选择本机 Gufo 的 Qwen3-ASR 1.7B 服务（默认回环端口 8734），Piper 合成语音。当前每个 Perch 实例支持一个实时会话。

## 在终端核对转写和回答

先结束正在使用的 Skydive 会话并停止已运行的 Perch，然后从 Mirage 目录启动带调试信息的服务。

```sh
PERCH_REALTIME_DEBUG=1 ../perch/scripts/perch serve qwen4-35b-a3b -addr 127.0.0.1:8080
```

默认不开启。调试输出含对话原文，可能含屏幕上的敏感信息。按同一轮的 `turn` 对照 `asr.final`（最终转写）、`answer`（模型生成完毕）、`interrupted`（插话时已发送的文字和音频时长）和 `audio.done`（服务端音频发送结束）。服务端无法确认扬声器是否实际播放。按 Ctrl+C 停止服务。
