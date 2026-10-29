#!/usr/bin/env python3
"""Build the Android APK, including its private image clipboard provider."""
import argparse
import copy
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("release", Path(__file__).with_name("build-android-release.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sdk", type=Path, default=os.environ.get("ANDROID_HOME") or os.environ.get("ANDROID_SDK_ROOT") or "/opt/homebrew/share/android-commandlinetools")
    parser.add_argument("--arch", default="arm64")
    parser.add_argument("--preview", action="store_true", help="install beside the Google Play app as Mirage Preview")
    parser.add_argument("--out", type=Path)
    parser.add_argument("--main", default=None, help="override the Go entry point for device diagnostics")
    parser.add_argument("--debug", action="store_true", help="allow adb run-as for a device diagnostic APK")
    parser.add_argument("--appid", help="override package ID for isolated device diagnostics")
    parser.add_argument("--name", help="override the diagnostic app name")
    args = parser.parse_args()
    sdk = args.sdk.expanduser().resolve()
    cfg = json.loads((ROOT / "keel.json").read_text())
    target = cfg["android"]["target_sdk"]
    tools = sorted((sdk / "build-tools").glob("*/aapt2"), key=lambda p: tuple(int(x) for x in p.parent.name.split(".")))
    if not tools:
        parser.error("Android build-tools missing; set --sdk")
    tools = tools[-1].parent
    release.prepare_clipboard(sdk, target)
    appid = args.appid or cfg["appid"] + (".preview" if args.preview else "")
    name = args.name or cfg["name"] + (" Preview" if args.preview else "")
    apk = (args.out or ROOT / "dist/android" / ("mirage-preview.apk" if args.preview else "mirage.apk")).resolve()
    apk.parent.mkdir(parents=True, exist_ok=True)
    key = ROOT / "dist/android/debug.keystore"
    key.parent.mkdir(parents=True, exist_ok=True)
    if not key.exists():
        release.run(["keytool", "-genkeypair", "-keystore", key, "-storepass", "android", "-keypass", "android",
                     "-alias", "androiddebugkey", "-dname", "CN=Android Debug,O=Android,C=US", "-keyalg", "RSA",
                     "-keysize", "2048", "-validity", "10000", "-storetype", "JKS", "-noprompt"])
    version = release.run(["go", "list", "-m", "-f", "{{.Version}}", "github.com/dyike/keel"]).strip()
    env = os.environ.copy()
    env["ANDROID_HOME"] = str(sdk)
    work = None
    with tempfile.TemporaryDirectory(prefix="mirage-apk-") as directory:
        temporary = Path(directory)
        try:
            print(f"Building {name}…", flush=True)
            output = release.run(["go", "run", f"github.com/dyike/keel/cmd/gogio@{version}",
                "-target", "android", "-arch", args.arch, "-minsdk", str(cfg["android"]["minimum_sdk"]),
                "-targetsdk", str(target), "-appid", appid, "-name", name,
                "-version", f"{cfg['version']}.{cfg['build']}", "-icon", cfg.get("icons", {}).get("android", cfg["icon"]),
                "-signkey", key, "-signpass", "android", "-ldflags", f"-X github.com/dyike/keel/gio/app.ID={appid}",
                "-work", "-o", temporary / "intermediate.apk", args.main or cfg["main"]], env=env)
            match = re.search(r"^WORKDIR=(.+)$", output, re.M)
            if not match:
                raise RuntimeError("Keel did not report its work directory")
            work = Path(match[1])
            tree = release.configure_manifest(work / "AndroidManifest.xml", cfg["version"])
            if args.debug:
                tree.getroot().find("application").set(release.ANDROID + "debuggable", "true")
                tree.write(work / "AndroidManifest.xml", encoding="utf-8", xml_declaration=True)
            resources = temporary / "resources.apk"
            release.run([tools / "aapt2", "link", "--manifest", work / "AndroidManifest.xml", "-I",
                         sdk / f"platforms/android-{target}/android.jar", "-o", resources, work / "resources.zip"])
            unsigned = temporary / "unsigned.apk"
            with zipfile.ZipFile(unsigned, "w", zipfile.ZIP_DEFLATED) as result:
                with zipfile.ZipFile(resources) as source:
                    for entry in source.infolist():
                        entry = copy.copy(entry)
                        if entry.filename == "resources.arsc":
                            entry.compress_type = zipfile.ZIP_STORED
                        result.writestr(entry, source.read(entry.filename))
                with zipfile.ZipFile(temporary / "intermediate.apk") as source:
                    for name in source.namelist():
                        if name.startswith(("lib/", "assets/")) or re.fullmatch(r"classes\d*\.dex", name):
                            data = source.read(name)
                            if name.endswith(".so"):
                                release.check_elf(data)
                            result.writestr(name, data)
            release.run([tools / "zipalign", "-P", "16", "-f", "4", unsigned, apk])
            release.run([tools / "apksigner", "sign", "--ks", key, "--ks-pass", "pass:android", "--v4-signing-enabled", "false", apk])
            release.run([tools / "apksigner", "verify", apk])
            release.run([tools / "zipalign", "-c", "-P", "16", "4", apk])
            apk.with_suffix(".apk.idsig").unlink(missing_ok=True)
            print(f"Built {apk}", flush=True)
        finally:
            if work:
                shutil.rmtree(work)


if __name__ == "__main__":
    main()
