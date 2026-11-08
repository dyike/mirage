#!/usr/bin/env bash
# Build isolated WayVNC/NeatVNC binaries for mixed-DPI H.264 capture.
# Does not replace system packages, credentials, monitor configuration or services.
# Requires git, meson, ninja, pkg-config and the WayVNC/NeatVNC build dependencies.
# Usage: ./scripts/build-wayvnc-omarchy.sh /absolute/install/prefix
# Runtime: LD_LIBRARY_PATH=PREFIX/lib MIRAGE_DESKTOP_SCALE=1.6 \
#   PREFIX/bin/wayvnc --desktop --gpu --config=EXISTING_CONFIG
set -euo pipefail
if [[ $# != 1 || $1 != /* ]]; then
  echo "usage: $0 /absolute/install/prefix" >&2
  exit 2
fi
if [[ $(uname -s) != Linux ]]; then
  echo 'Run this build on the Omarchy/Linux server.' >&2
  exit 2
fi
for tool in git meson ninja pkg-config; do
  command -v "$tool" >/dev/null || { echo "Missing build tool: $tool" >&2; exit 1; }
done
script_dir=$(cd -- "$(dirname -- "$0")" && pwd)
install_prefix=$1
build_root=$(mktemp -d "${TMPDIR:-/tmp}/mirage-wayvnc-build.XXXXXXXX")
echo "Build sources: $build_root"
git clone https://github.com/any1/neatvnc.git "$build_root/neatvnc"
git -C "$build_root/neatvnc" checkout --detach 783437a
git -C "$build_root/neatvnc" apply "$script_dir/patches/neatvnc-783437a-mixed-dpi-h264.patch"
git -C "$build_root/neatvnc" apply "$script_dir/patches/neatvnc-qemu-audio.patch"
meson setup "$build_root/neatvnc/build" "$build_root/neatvnc" --prefix="$install_prefix" --libdir=lib --buildtype=release -Dh264=enabled -Dgbm=enabled -Dtests=true
meson compile -C "$build_root/neatvnc/build"
meson test -C "$build_root/neatvnc/build" --print-errorlogs
meson install -C "$build_root/neatvnc/build"
git clone https://github.com/any1/wayvnc.git "$build_root/wayvnc"
git -C "$build_root/wayvnc" checkout --detach bb83745
git -C "$build_root/wayvnc" apply "$script_dir/patches/wayvnc-bb83745-remote-density.patch"
PKG_CONFIG_PATH="$install_prefix/lib/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}" meson setup "$build_root/wayvnc/build" "$build_root/wayvnc" --prefix="$install_prefix" --buildtype=release -Dman-pages=disabled
meson compile -C "$build_root/wayvnc/build"
meson test -C "$build_root/wayvnc/build" --print-errorlogs
meson install -C "$build_root/wayvnc/build"
install -m 755 "$script_dir/vnc-audio-capture.py" "$install_prefix/bin/mirage-vnc-audio-capture"
echo "Installed isolated binaries in $install_prefix"
echo 'MIRAGE_DESKTOP_SCALE=1 transmits logical resolution; 1.6 preserves native pixels on a 160% output.'
echo 'Density applies to every output. Keep each H.264 output within the encoder size limit (4096 on the tested AMD GPU).'
echo 'Local monitor settings are unchanged.'
echo 'For system audio, install parec (pulseaudio-utils) and set MIRAGE_VNC_AUDIO=1 in the WayVNC service.'
echo 'Audio captures the default output monitor over the authenticated VNC connection; no microphone is captured.'

echo "For remote-only sound, set MIRAGE_AUDIO_CAPTURE_HELPER=$install_prefix/bin/mirage-vnc-audio-capture (requires python3 and pactl)."
