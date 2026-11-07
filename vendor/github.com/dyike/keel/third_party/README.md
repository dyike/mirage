# Mirage's local Keel patches

[简体中文](README.zh-CN.md)

This vendor snapshot starts at Keel v0.4.1. Its Linux DMA-BUF/EGL import,
external-texture sRGB sampling, GPU-fenced buffer lifetime, batched Wayland
preedit, ordered IBus input, X11 frameless gestures and titlebar palette
extensions are unpublished Mirage patches. No new cgo is introduced.

Patch source, regeneration instructions, tests and evidence limits:
`../../../../../third_party/README.md` in the Mirage checkout.

Wayland frameless windows do not create an xdg-decoration object. A client-side
mode preference can be overridden by the compositor, producing duplicate bars.
Decorated windows still negotiate server decoration explicitly.
