#!/usr/bin/env python3
"""Build and validate a Google Play AAB using the Keel version in go.mod."""
from __future__ import annotations

import argparse
import hashlib
import html
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import struct
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
import zipfile

ROOT = Path(__file__).resolve().parents[1]
ANDROID = "{http://schemas.android.com/apk/res/android}"
SIGNING = Path.home() / ".config" / "mirage" / "android-signing"


def run(args, *, env=None):
    result = subprocess.run([str(a) for a in args], cwd=ROOT, env=env,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    if result.returncode:
        raise RuntimeError(f"{args[0]} failed:\n{result.stdout}")
    return result.stdout


def init_key(directory):
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    key, password = directory / "upload.jks", directory / "password"
    if key.exists() or password.exists():
        raise RuntimeError("Signing files already exist; refusing to replace them")
    with password.open("x") as stream:
        os.chmod(password, 0o600)
        stream.write(secrets.token_urlsafe(40) + "\n")
    try:
        run(["keytool", "-genkeypair", "-keystore", key, "-storetype", "JKS",
             "-storepass:file", password, "-keypass:file", password,
             "-alias", "mirage-upload", "-keyalg", "RSA", "-keysize", "3072",
             "-validity", "10000", "-dname", "CN=Mirage Upload", "-noprompt"])
        os.chmod(key, 0o600)
        run(["keytool", "-exportcert", "-rfc", "-keystore", key,
             "-storepass:file", password, "-alias", "mirage-upload",
             "-file", directory / "upload-certificate.pem"])
    except Exception:
        password.unlink()
        raise
    print(f"Upload key created in {directory}. Back up this directory securely.", flush=True)


def check_elf(data):
    """All LOAD segments must be compatible with 16 KB pages, not just aligned headers."""
    if data[:6] != b"\x7fELF\x02\x01":
        raise RuntimeError("Expected a little-endian ELF64 shared library")
    offset = struct.unpack_from("<Q", data, 32)[0]
    size, count = struct.unpack_from("<HH", data, 54)
    loads = 0
    for index in range(count):
        kind, _, file_offset, address, _, _, _, alignment = struct.unpack_from(
            "<IIQQQQQQ", data, offset + index * size)
        if kind == 1:
            loads += 1
            if alignment < 16384 or alignment & (alignment - 1) or (address - file_offset) % 16384:
                raise RuntimeError("Native library LOAD segment does not support 16 KB pages")
    if not loads:
        raise RuntimeError("Native library has no LOAD segments")


SESSION_PERMISSIONS = {
    "android.permission.FOREGROUND_SERVICE",
    "android.permission.FOREGROUND_SERVICE_CONNECTED_DEVICE",
    "android.permission.CHANGE_NETWORK_STATE",
    "android.permission.WAKE_LOCK",
    "android.permission.VIBRATE",
}


def configure_manifest(manifest, version):
    ET.register_namespace("android", ANDROID[1:-1])
    tree = ET.parse(manifest)
    tree.getroot().set(ANDROID + "versionName", version)
    application = tree.getroot().find("application")
    for permission in sorted(SESSION_PERMISSIONS):
        if not any(p.get(ANDROID + "name") == permission for p in tree.getroot().findall("uses-permission")):
            ET.SubElement(tree.getroot(), "uses-permission", {ANDROID + "name": permission})
    service_name = "com.dyike.mirage.SessionService"
    service = next((s for s in application.findall("service") if s.get(ANDROID + "name") == service_name), None)
    if service is None:
        service = ET.SubElement(application, "service")
    service.set(ANDROID + "name", service_name)
    service.set(ANDROID + "exported", "false")
    service.set(ANDROID + "stopWithTask", "true")
    service.set(ANDROID + "foregroundServiceType", "connectedDevice")
    application.set(ANDROID + "allowBackup", "false")
    application.set(ANDROID + "debuggable", "false")
    # Keel 0.4.0 delivers Back through Activity.onBackPressed. API 36 stops
    # calling it unless the app opts out of predictive back. Keep navigation
    # working until Keel supports OnBackInvokedCallback.
    # https://developer.android.com/about/versions/16/behavior-changes-16
    application.set(ANDROID + "enableOnBackInvokedCallback", "false")
    package = tree.getroot().get("package")
    if package:
        provider_name = "com.dyike.mirage.ClipboardProvider"
        provider = next((p for p in application.findall("provider") if p.get(ANDROID + "name") == provider_name), None)
        if provider is None:
            provider = ET.SubElement(application, "provider")
        provider.set(ANDROID + "name", provider_name)
        provider.set(ANDROID + "authorities", package + ".clipboard")
        provider.set(ANDROID + "exported", "false")
        provider.set(ANDROID + "grantUriPermissions", "true")
        init_name = "com.dyike.mirage.SessionService$Initializer"
        initializer = next((p for p in application.findall("provider") if p.get(ANDROID + "name") == init_name), None)
        if initializer is None:
            initializer = ET.SubElement(application, "provider")
        initializer.set(ANDROID + "name", init_name)
        initializer.set(ANDROID + "authorities", package + ".session-init")
        initializer.set(ANDROID + "exported", "false")
    # Gio updates its metrics in onConfigurationChanged. Recreating its
    # Activity on a display-density change instead leaves the new view
    # waiting for a Go window and the whole app black (including chrome).
    for activity in application.findall("activity"):
        if activity.get(ANDROID + "name") == "org.gioui.GioActivity":
            activity.set(ANDROID + "supportsPictureInPicture", "true")
            activity.set(ANDROID + "launchMode", "singleTask")
            changes = [item for item in activity.get(ANDROID + "configChanges", "").split("|") if item]
            for needed in ("density", "screenSize", "smallestScreenSize", "screenLayout", "orientation"):
                if needed not in changes:
                    changes.append(needed)
            activity.set(ANDROID + "configChanges", "|".join(changes))
    tree.write(manifest, encoding="utf-8", xml_declaration=True)
    return tree


def prepare_clipboard(sdk, target):
    """Keel discovers JARs beside imported Go packages. Build ours from source."""
    run(["python3", ROOT / "scripts/build-session-agent.py"])
    for package_rel, source_name, jar_name in (
        ("pkg/systemclipboard", "ClipboardProvider", "clipboard_android.jar"),
        ("internal/mobilebackground", "SessionService", "background_android.jar"),
        ("pkg/terminalemoji", "TerminalEmoji", "emoji_android.jar"),
    ):
        package = ROOT / package_rel
        source = package / f"java/com/dyike/mirage/{source_name}.java"
        destination = package / jar_name
        with tempfile.TemporaryDirectory(prefix="mirage-native-java-") as directory:
            classes = Path(directory) / "classes"
            classes.mkdir()
            run(["javac", "-source", "8", "-target", "8", "-bootclasspath",
                 sdk / f"platforms/android-{target}/android.jar", "-d", classes, source, *([source.with_name("NativeFields.java")] if package_rel == "pkg/systemclipboard" else [])])
            jar = Path(directory) / jar_name
            run(["jar", "cf", jar, "-C", classes, "."])
            shutil.copyfile(jar, destination)
    return ROOT / "pkg/systemclipboard/clipboard_android.jar"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sdk", type=Path, default=os.environ.get("ANDROID_HOME") or os.environ.get("ANDROID_SDK_ROOT"))
    parser.add_argument("--bundletool", type=Path, default=ROOT / "dist/tools/bundletool-all-1.18.3.jar")
    parser.add_argument("--out", type=Path, default=ROOT / "dist/google-play")
    parser.add_argument("--keystore", type=Path, default=SIGNING / "upload.jks")
    parser.add_argument("--alias", default="mirage-upload")
    parser.add_argument("--password-file", type=Path, default=SIGNING / "password")
    parser.add_argument("--unsigned", action="store_true", help="validation only; cannot upload this AAB")
    parser.add_argument("--init-upload-key", action="store_true", help="create a new private upload key, then build")
    args = parser.parse_args()
    if args.init_upload_key:
        if args.keystore != SIGNING / "upload.jks" or args.password_file != SIGNING / "password":
            parser.error("--init-upload-key uses only the default private signing directory")
        init_key(SIGNING)
    if args.sdk is None:
        parser.error("set ANDROID_HOME or pass --sdk")
    sdk = args.sdk.expanduser().resolve()
    bundletool = args.bundletool.expanduser().resolve()
    if not bundletool.is_file():
        parser.error("bundletool missing; see docs/google-play-release.md")
    if not args.unsigned and (not args.keystore.is_file() or not args.password_file.is_file()):
        parser.error("upload key/password file missing; use --init-upload-key for a NEW app, or supply existing files")
    cfg = json.loads((ROOT / "keel.json").read_text())
    target, minimum = cfg["android"]["target_sdk"], cfg["android"]["minimum_sdk"]
    if target < 36:
        parser.error("Google Play release must target API 36 or later")
    if not isinstance(cfg["build"], int) or not 1 <= cfg["build"] <= 2100000000:
        parser.error("build must be an integer from 1 to 2100000000")
    if not re.fullmatch(r"\d+\.\d+\.\d+", cfg["version"]):
        parser.error("version must use major.minor.patch")
    tools = sorted((sdk / "build-tools").glob("*/aapt2"),
                   key=lambda p: tuple(int(x) for x in p.parent.name.split(".")))
    if not tools or not (sdk / f"platforms/android-{target}/android.jar").is_file():
        parser.error(f"install Android platform {target} and build-tools")
    aapt = tools[-1]
    module = json.loads(run(["go", "list", "-m", "-json", "github.com/dyike/keel"]))
    if module.get("Replace"):
        parser.error("release builds require the published Keel dependency, without replace")
    version = module["Version"]
    env = os.environ.copy()
    env["ANDROID_HOME"] = str(sdk)
    prepare_clipboard(sdk, target)
    out = args.out.expanduser().resolve()
    out.mkdir(parents=True, exist_ok=True)
    suffix = "unsigned" if args.unsigned else "release"
    destination = out / f"{cfg['binary']}-{cfg['version']}-{cfg['build']}-{suffix}.aab"
    if destination.exists():
        parser.error(f"output already exists: {destination}; move it or use another --out")
    work = None
    with tempfile.TemporaryDirectory(prefix="mirage-play-") as directory:
        tmp = Path(directory)
        try:
            print(f"Building {cfg['name']} {cfg['version']} ({cfg['build']}), API {target}, arm64 + x86_64…", flush=True)
            # Keep the packager resources to relink a release manifest. Its APK
            # and temporary debug key are never distributed or used to sign the AAB.
            result = subprocess.run([
                "go", "run", f"github.com/dyike/keel/cmd/gogio@{version}",
                "-target", "android", "-arch", "arm64,amd64", "-minsdk", str(minimum),
                "-targetsdk", str(target), "-appid", cfg["appid"], "-name", cfg["name"],
                "-version", f"{cfg['version']}.{cfg['build']}", "-icon", cfg.get("icons", {}).get("android", cfg["icon"]),
                "-ldflags", f"-s -w -X github.com/dyike/keel/gio/app.ID={cfg['appid']}",
                "-work", "-o", str(tmp / "intermediate.apk"), cfg["main"]],
                cwd=ROOT, env=env, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
            match = re.search(r"^WORKDIR=(.+)$", result.stdout, re.M)
            if match:
                work = Path(match[1])
            if result.returncode or work is None:
                raise RuntimeError(f"Keel packaging failed:\n{result.stdout}")
            manifest = work / "AndroidManifest.xml"
            tree = configure_manifest(manifest, cfg["version"])
            linked = tmp / "resources.apk"
            run([aapt, "link", "--proto-format", "--manifest", manifest, "-I",
                 sdk / f"platforms/android-{target}/android.jar", "-o", linked, work / "resources.zip"])
            permissions = sorted(p.get(ANDROID + "name") for p in tree.getroot().findall("uses-permission"))
            allowed = SESSION_PERMISSIONS | {"android.permission.INTERNET", "android.permission.ACCESS_NETWORK_STATE", "android.permission.VIBRATE"}
            if set(permissions) - allowed:
                raise RuntimeError(f"Review unexpected permissions before release: {permissions}")
            module_zip = tmp / "base.zip"
            libraries = []
            with zipfile.ZipFile(module_zip, "w", zipfile.ZIP_DEFLATED) as base:
                with zipfile.ZipFile(linked) as resources:
                    for name in resources.namelist():
                        base.writestr("manifest/AndroidManifest.xml" if name == "AndroidManifest.xml" else name, resources.read(name))
                with zipfile.ZipFile(tmp / "intermediate.apk") as apk:
                    for name in apk.namelist():
                        if name.startswith("lib/") or name.startswith("assets/") or re.fullmatch(r"classes\d*\.dex", name):
                            data = apk.read(name)
                            if name.endswith(".so"):
                                check_elf(data)
                                libraries.append(name)
                            base.writestr("dex/" + name if name.endswith(".dex") else name, data)
            expected = {"lib/arm64-v8a/libgio.so", "lib/x86_64/libgio.so"}
            if set(libraries) != expected:
                raise RuntimeError(f"Unexpected native libraries: {libraries}")
            bundle_config = tmp / "bundle-config.json"
            bundle_config.write_text(json.dumps({"optimizations": {"uncompressNativeLibraries": {"enabled": True, "alignment": "PAGE_ALIGNMENT_16K"}}}))
            aab = tmp / "app.aab"
            run(["java", "-jar", bundletool, "build-bundle", f"--modules={module_zip}", f"--output={aab}", f"--config={bundle_config}"])
            if not args.unsigned:
                # Passwords stay out of command lines, subprocess output and reports.
                signing_env = env.copy()
                signing_env["MIRAGE_SIGN_PASSWORD"] = args.password_file.read_text().strip()
                run(["jarsigner", "-keystore", args.keystore.expanduser().resolve(),
                     "-storepass:env", "MIRAGE_SIGN_PASSWORD", "-keypass:env", "MIRAGE_SIGN_PASSWORD",
                     "-digestalg", "SHA-256", aab, args.alias], env=signing_env)
                verification = run(["jarsigner", "-J-Duser.language=en", "-J-Duser.country=US", "-verify", "-verbose", "-certs", aab])
                if "jar verified." not in verification:
                    raise RuntimeError("AAB signature could not be verified")
                certificate = run(["keytool", "-exportcert", "-rfc", "-keystore", args.keystore.expanduser().resolve(),
                                   "-storepass:env", "MIRAGE_SIGN_PASSWORD", "-alias", args.alias], env=signing_env)
                (out / "upload-certificate.pem").write_text(certificate)
            run(["java", "-jar", bundletool, "validate", f"--bundle={aab}"])
            manifest_dump = run(["java", "-jar", bundletool, "dump", "manifest", f"--bundle={aab}"])
            (out / "AndroidManifest.xml").write_text(manifest_dump)
            shutil.copyfile(aab, destination)
            report = {"app_id": cfg["appid"], "version": cfg["version"], "version_code": cfg["build"],
                      "minimum_sdk": minimum, "target_sdk": target, "keel": version,
                      "git_commit": run(["git", "rev-parse", "HEAD"]).strip(),
                      "working_tree_dirty": bool(run(["git", "status", "--porcelain"]).strip()),
                      "signed": not args.unsigned, "permissions": permissions, "libraries": libraries,
                      "elf_16kb_alignment": "passed", "bundletool_validation": "passed",
                      "bundletool_sha256": hashlib.sha256(bundletool.read_bytes()).hexdigest(),
                      "aab_sha256": hashlib.sha256(destination.read_bytes()).hexdigest()}
            destination.with_suffix(".json").write_text(json.dumps(report, indent=2) + "\n")
            policy = (ROOT / "internal/privacy/policy.txt").read_text()
            paragraphs = "\n".join(f"<p>{html.escape(p)}</p>" for p in policy.strip().split("\n\n")[1:])
            (out / "privacy-policy.html").write_text(
                '<!doctype html><html lang="en"><meta charset="utf-8">'
                '<meta name="viewport" content="width=device-width,initial-scale=1">'
                '<title>Mirage Privacy Policy</title><style>body{max-width:760px;margin:48px auto;'
                'padding:0 24px;font:17px/1.7 system-ui;color:#17243a}h1{line-height:1.2}</style>'
                '<main><h1>Mirage Privacy Policy</h1>' + paragraphs + '</main></html>\n')
            print(f"Validated {'UNSIGNED (do not upload)' if args.unsigned else 'signed upload bundle'}: {destination}")
        finally:
            if work is not None:
                shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, ValueError) as error:
        sys.exit(str(error))
