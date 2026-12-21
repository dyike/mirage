# Mirage

English | [简体中文](README.zh-CN.md)

**Mirage** is a native, cross-platform remote desktop and SSH client written in Go and powered by [Keel](https://github.com/dyike/keel). It connects to macOS Screen Sharing, VNC, Windows Remote Desktop (RDP), and SSH terminals from macOS, iOS, iPadOS, Windows, Linux, and Android.

<a href="https://play.google.com/store/apps/details?id=com.dyike.mirage"><img src="docs/badges/google-play-en.png" alt="Get Mirage on Google Play" width="180"></a>

![Mirage Connections Library](docs/screenshots/library.png)

<details>
<summary>More screenshots (Welcome Tour & Multi-Tab SSH Terminal)</summary>

![Welcome Tour](docs/screenshots/welcome.png)

![Multi-Tab SSH Terminal](docs/screenshots/ssh-terminal.png)

</details>

## Features

- **Multi-Protocol Support**
  - **macOS Screen Sharing (ARD / High Performance)**: HEVC/H.264 hardware-decoded streaming with adaptive bitrate, automatic fallback to RFB, 48 kHz stereo AAC-ELD audio, and bidirectional text/image clipboard sync.
  - **VNC (RFB)**: RSA-AES-256, RSA-AES, VeNCrypt 0.2 (TLS/X509), ARD, and classic VNC authentication with server SHA-256 fingerprint pinning; Open H.264, Tight, and lossless ZRLE encodings.
  - **Windows RDP**: NLA (CredSSP), AVC420/H.264 hardware decoding, dynamic display resize, clipboard text, audio redirection, and automatic reconnection (verified on Windows 11; see [RDP Implementation Notes](docs/rdp-implementation.md)).
  - **SSH Terminal**: Multi-tab interactive shell with ANSI/TrueColor readability tuning, 5,000-line scrollback, bracketed paste, mouse mode, password / private key / built-in Kerberos (`gssapi-with-mic`) authentication, and SHA-256 host key verification.
- **Built-in User-Space WireGuard**
  - Runs inside the Mirage process (`wireguard-go` + gVisor) without taking over the system VPN, so it can coexist with other VPN or proxy apps.
  - Imports `wg-quick` configs, Surge `[WireGuard ...]` sections, and QR codes on iOS. Smart routing automatically applies the default tunnel only for matching `AllowedIPs` outside the local subnet (`.local` always connects directly).
- **Hardware-Accelerated Video & Native Audio**
  - VideoToolbox (Apple Silicon macOS / iOS), Media Foundation + D3D11 (Windows amd64/arm64), MediaCodec (Android), and GStreamer VA-API / NVDEC / V4L2 with DMA-BUF zero-copy on Linux.
  - Bundled native FDK AAC-ELD decoder via `purego` on Windows and Linux (no CGO, FFmpeg, or external DLLs required), AudioQueue on Apple platforms, and MediaCodec on Android.
- **LAN Discovery & Microphone Forwarding**
  - Automatic discovery of remote desktops via Bonjour/mDNS (`_rfb._tcp`, `_rdp._tcp`) and active IPv4 subnet probing.
  - Optional microphone sharing to Linux (`mirage-server` via PipeWire-Pulse) and macOS (via SSH + BlackHole or remote voice-input shortcut).
- **Local-First & Secure by Default**
  - No cloud account, telemetry, or analytics SDKs.
  - Passwords, key passphrases, and WireGuard keys are never written to JSON files; they are stored in the OS credential store (Keychain, Windows Credential Manager, Linux Secret Service, Android Keystore).

## Platform Matrix

| Platform | Hardware Video Decode | Audio Playback | Credential Store |
| :--- | :--- | :--- | :--- |
| **macOS** | VideoToolbox (Apple Silicon) / GStreamer `vtdec_hw` (Intel) | AudioQueue | Keychain |
| **iOS / iPadOS** | VideoToolbox | AudioQueue | Keychain |
| **Windows** (amd64 / arm64) | Media Foundation + D3D11 | Bundled FDK AAC (`purego`) + Oto | Credential Manager |
| **Linux** (amd64 / arm64) | GStreamer VA-API / NVDEC / V4L2 (DMA-BUF zero-copy) | Bundled FDK AAC (`purego`) + Oto | Secret Service (`secret-tool`) |
| **Android** (API 24–36) | MediaCodec | MediaCodec | Android Keystore |

## Quick Start

### Prerequisites

- Go (see [go.mod](go.mod) for the required toolchain version)
- Dependencies are managed strictly via Go Modules (no `vendor/` directory)
- **Linux**: `libsecret` / `secret-tool` for saving passwords; GStreamer + VA-API/NVDEC plugins for hardware video decoding (see [Development Guide](docs/development.md))

### Run from Source

```sh
# Launch the GUI app
go run ./cmd/mirage

# Connect directly from the command line
go run ./cmd/mirage -host studio.local:5900 -user tester
go run ./cmd/mirage -host server.example.com -user tester -proto ssh

# Build a desktop binary
go build -o bin/mirage ./cmd/mirage

# On Linux, you can build without graphics development headers using purego
go build -tags purego -o bin/mirage ./cmd/mirage
```

### Tests & Checks

```sh
go vet ./...
go test -race ./...
```

### Packaging

- **Linux**: `go run github.com/dyike/keel/cmd/keel@v0.6.8 build -target linux`
- **Windows**: `./scripts/build-windows-installer.ps1` (Keel + Inno Setup 6)
- **Android**: `python3 scripts/build-android.py` (dev APK) or `python3 scripts/build-android-release.py` (signed Play AAB)
- **iOS / iPadOS**: `python3 scripts/install-ios-device.py`

See the [Development & Packaging Guide](docs/development.md) for detailed build, signing, and hardware-test instructions.

## Documentation

- [Architecture & Design](docs/architecture.md) — Package layout, dependency boundaries, threading, video/audio pipelines, and security model
- [Development & Packaging Guide](docs/development.md) — Running, testing, platform dependencies, installers, and Kerberos setup
- [RDP Implementation Notes](docs/rdp-implementation.md) — Protocol coverage, real-world Windows 11 measurements, and known limitations
- [RDP Design](docs/rdp-design.md) & Testing ([Windows](docs/rdp-windows-testing.md) / [iPad](docs/rdp-ipad-testing.md))
- [Android / Google Play Build Guide](docs/google-play-release.md) — Building and verifying release AABs
- [Bundled AAC-ELD Decoder](pkg/media/audio/internal/eldcodec/README.md) — Upstream source, notices, and rebuild steps

## Related Projects

- **[Keel](https://github.com/dyike/keel)**: The Go native UI framework powering Mirage.
- **[mirage-server](https://github.com/dyike/mirage-server)**: Companion server repository for Linux remote desktop and microphone forwarding.

## License

Mirage is released under the [MIT License](LICENSE).

Third-party bundled assets (such as FDK AAC 2.0.3 in `pkg/media/audio/internal/eldcodec/` and fonts in `internal/app/fonts/`) remain under their respective licenses; see their accompanying `NOTICE` and `OFL.txt` files.
