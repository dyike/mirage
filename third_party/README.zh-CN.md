# 依赖补丁

[English](README.md)

Mirage 使用 `vendor/` 固定 `go.mod` 选择的依赖。Keel 基线为 v0.4.1，
`keel-linux.patch` 保存本项目尚未发布到 Keel 的修改，不能将这些能力归于
已发布的 v0.4.1。原有许可证保留在 vendor 中，不修改模块缓存或相邻工作目录。

重建依赖：

```sh
python3 scripts/vendor-dependencies.py
```

脚本依次执行 `go mod vendor`、检查补丁和应用补丁。升级 Keel 后可能需要调整
补丁。普通 `go build` 自动使用 vendor；`-mod=mod` 会绕过必需的渲染器扩展，
不适用于当前源码。上游发布对应能力后可以删除这份补丁。

Keel 补丁包括：

- DMA-BUF 引用计数和 EGL 导入。NV12/P010 留在 GPU 中，由外部纹理采样器完成
  YUV 转换和 sRGB 线性化，沿用 Gio 的裁剪、透明度与合成，不创建中间 CPU 图像。
  EGL fence 完成后才归还生产端缓冲区；不支持导入的设备保留 CPU 输出，实际
  导入失败会上报媒体错误并进入已有的流回退流程。
- Wayland 将组合文本直接替换为一次编辑，在布局获得最终光标位置后批量回传
  输入法状态。X11 IBus 复用有序事件队列，避免原 20 项通道满时丢字；首个拼音
  事件不再等待按键回复后才能接收。光标位置通知不等待 DBus 回复，相同位置不重发。
- X11 通过 `_MOTIF_WM_HINTS` 遵守无边框设置，补充 EWMH 拖动、边缘缩放和双击
  最大化/还原，保留系统窗口操作；标题栏配色可以跟随当前页面。

在 Radeon 8060S、Mesa 26.2.5、GStreamer 1.28.8、Go 1.27.3 上的验证：

- H.264、HEVC、4K HEVC 的真实 EGL 绘制、参考颜色、圆角裁剪、解码器关闭后的
  按需截图、CPU 回退和导入失败上报。
- Wayland 和 X11 原生窗口各绘制 179 个不同的 4K HEVC 帧，同时完成最大化与
  还原，连续显示 CPU 读回帧数为零。这不是实际 Mac 会话的端到端帧率测试。
- 缓冲区生命周期、组合文本、UTF-8 光标、过期 serial、早到的 IBus 事件及
  100 个输入事件突发的竞态检查。
- 组合文本微基准由 237.4 降至 154.1 ns/键，每键编辑事件由 2 次降至 1 次，
  分配由 13 次降至 7 次。该基准只测协议状态处理，不代表真实输入法候选窗的体验延迟。

完整项目存在四项已在修改前复现的失败：`TestDecodeH264`、
`TestSettingsChoiceFillsRemainStableOnFocus`、`TestDeleteDialogHasNoFocusOutline`、
`TestMobileTabIsBlank`。补丁没有放宽这些断言；显式排除这四项后，其余项目测试通过。
