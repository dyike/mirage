# Dependency patches

[简体中文](README.zh-CN.md)

Mirage vendors the modules selected by `go.mod`. Keel v0.4.1 is the upstream
baseline; `keel-linux.patch` contains local, unpublished changes. These changes
are not part of the published v0.4.1 release. Original dependency licenses remain
in `vendor/`. No Go module cache or sibling checkout is modified.

Rebuild dependencies with:

```sh
python3 scripts/vendor-dependencies.py
```

The script runs `go mod vendor`, checks the patch, then applies it. Updating Keel
may require rebasing the patch. Plain `go build` uses the resulting vendor tree;
`-mod=mod` bypasses required renderer APIs and is not supported for this tree.
The complete patch can be removed when an upstream release provides these APIs.

The Keel patch adds:

- A reference-counted DMA-BUF surface registry and EGL image import. NV12/P010
  remain in GPU memory; an external sampler converts YUV and linearizes sRGB
  during Gio's normal drawing, including clipping and opacity. No intermediate
  CPU image is allocated. EGL fences protect the producer's buffer-pool slot
  until the consumer finishes. Unsupported importers retain CPU output; an
  actual import error reaches media diagnostics and the existing stream fallback.
- Wayland preedit replacement in one edit, with protocol updates batched after
  caret layout. X11 IBus signals use the existing ordered event-loop queue,
  rather than silently dropping updates when a 20-entry channel fills. Signal
  delivery starts before the key reply; cursor notifications no longer wait for
  a DBus reply and repeated positions are skipped.
- X11 `_MOTIF_WM_HINTS` for frameless windows and EWMH move/resize gestures,
  preserving double-click maximize/restore and native window buttons' actions.
  Titlebar palettes can follow the application's current page.

Validation on Radeon 8060S, Mesa 26.2.5, GStreamer 1.28.8 and Go 1.27.3:

- Real EGL rendering of H.264, HEVC and 4K HEVC, reference color comparison,
  rounded clipping, on-demand screenshots after decoder close, CPU fallback and
  failed-import reporting.
- Real Wayland and X11 windows each displayed 179 distinct 4K HEVC frames while
  maximizing/restoring, with zero CPU readback frames. This is not a live Mac
  session or an end-to-end frame-rate measurement.
- Race tests for buffer ownership, composition, UTF-8 selection, stale serials,
  early IBus preedit signals and a 100-event typing burst.
- The preedit microbenchmark changed from 237.4 to 154.1 ns/key, 2 to 1 edits/key,
  and 13 to 7 allocations/key. It measures protocol bookkeeping, not perceived
  typing latency or a real candidate-window interaction.

Four existing project failures were reproduced before these changes:
`TestDecodeH264`, `TestSettingsChoiceFillsRemainStableOnFocus`,
`TestDeleteDialogHasNoFocusOutline`, and `TestMobileTabIsBlank`. They are not
relaxed or hidden by the patch. The remaining project tests pass with those
four tests explicitly excluded.

Wayland frameless windows do not create an xdg-decoration object. A client-side
mode preference can be overridden by the compositor, producing duplicate bars.
Decorated windows still negotiate server decoration explicitly.
