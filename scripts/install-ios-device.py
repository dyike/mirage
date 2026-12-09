#!/usr/bin/env python3
"""Build, sign and install Mirage on a selected physical iOS device."""

from __future__ import annotations

import argparse
import datetime as dt
import fnmatch
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import sys
import tempfile
from typing import Any


IDENTITY_RE = re.compile(r'^\s*\d+\)\s+([0-9A-Fa-f]+)\s+"([^"]+)"')


class InstallError(RuntimeError):
    pass


def run(
    command: list[str],
    *,
    cwd: Path | None = None,
    capture: bool = False,
    env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    try:
        return subprocess.run(
            command,
            cwd=cwd,
            env=env,
            text=True,
            capture_output=capture,
            check=True,
        )
    except FileNotFoundError as error:
        raise InstallError(f"command not found: {command[0]}") from error
    except subprocess.CalledProcessError as error:
        detail = (error.stderr or error.stdout or "").strip()
        message = f"command failed ({error.returncode}): {' '.join(command)}"
        if detail:
            message += f"\n{detail}"
        raise InstallError(message) from error


def load_config(root: Path) -> dict[str, Any]:
    try:
        return json.loads((root / "keel.json").read_text())
    except (OSError, json.JSONDecodeError) as error:
        raise InstallError(f"cannot read keel.json: {error}") from error


def physical_devices() -> list[dict[str, str]]:
    result = run(
        [
            "xcrun",
            "devicectl",
            "list",
            "devices",
            "--json-output",
            "-",
            "--timeout",
            "15",
        ],
        capture=True,
    )
    try:
        records = json.loads(result.stdout)["result"]["devices"]
    except (json.JSONDecodeError, KeyError, TypeError) as error:
        raise InstallError("devicectl returned an unrecognized device list") from error

    devices: list[dict[str, str]] = []
    for record in records:
        properties = record.get("properties", {})
        hardware = properties.get("hardware", record.get("hardwareProperties", {}))
        connection = properties.get("connection", record.get("connectionProperties", {}))
        state = properties.get("state", record.get("deviceProperties", {}))
        software = properties.get("software", {})
        reality = hardware.get("reality")
        # Xcode 27 omits reality on physical devices while retaining it on
        # simulators. Keep accepting the older explicit physical marker.
        physical = reality == "physical" or (
            reality is None
            and hardware.get("platform") == "iOS"
            and hardware.get("deviceType") in ("iPhone", "iPad")
            and record.get("visibilityClass") != "simulators"
        )
        if not physical:
            continue
        if connection.get("pairingState") != "paired":
            continue
        udid = hardware.get("udid")
        if not udid:
            continue
        version = software.get("osVersionNumber", {})
        if isinstance(version, dict):
            version = version.get("stringValue", "")
        devices.append(
            {
                "name": state.get("name") or record.get("deviceProperties", {}).get("name") or udid,
                "udid": udid,
                "model": hardware.get("marketingName") or hardware.get("productType", "unknown model"),
                "os": str(version or record.get("deviceProperties", {}).get("osVersionNumber", "")),
                "transport": connection.get("transportType", "unknown"),
                "state": connection.get("state", connection.get("tunnelState", "unknown")),
            }
        )
    return sorted(devices, key=lambda item: (item["name"].casefold(), item["udid"]))


def print_devices(devices: list[dict[str, str]]) -> None:
    if not devices:
        print("No paired physical iOS devices found.")
        return
    print("Paired physical iOS devices:")
    for index, device in enumerate(devices, 1):
        version = f", iOS {device['os']}" if device["os"] else ""
        print(f"  {index}. {device['name']} — {device['model']}{version}")
        print(f"     {device['udid']} ({device['transport']}, {device['state']})")


def connection_help(device: dict[str, str]) -> str:
    return (
        f"Unlock {device['name']}, connect it to this Mac by USB and accept any Trust prompt. "
        "For Wi-Fi installation, keep the device and Mac on the same reachable network. "
        "Check that Xcode > Window > Devices and Simulators can connect to it."
    )


def check_device_connection(device: dict[str, str]) -> None:
    # A paired device can be offline. Unlike list devices, info details attempts
    # a connection, so an idle network tunnel gets a chance to reconnect.
    print(f"Connecting to {device['name']}...", flush=True)
    try:
        result = run(
            [
                "xcrun", "devicectl", "device", "info", "details",
                "--device", device["udid"], "--json-output", "-", "--timeout", "15",
            ],
            capture=True,
        )
    except InstallError as error:
        raise InstallError(f"{error}\n{connection_help(device)}") from error
    try:
        record = json.loads(result.stdout)["result"]
        connection = record.get("properties", {}).get(
            "connection", record.get("connectionProperties", {})
        )
        state = connection.get("state", connection.get("tunnelState", "unknown"))
    except (json.JSONDecodeError, KeyError, TypeError, AttributeError) as error:
        raise InstallError("devicectl returned unrecognized device connection details") from error
    if state != "connected":
        raise InstallError(
            f"{device['name']} is paired but its CoreDevice connection is {state}.\n"
            f"{connection_help(device)}"
        )


def choose_from_prompt(title: str, choices: list[str]) -> int:
    if not sys.stdin.isatty():
        raise InstallError(f"multiple {title} choices found; specify one on the command line")
    while True:
        answer = input(f"Select {title} [1-{len(choices)}]: ").strip()
        if answer.isdigit() and 1 <= int(answer) <= len(choices):
            return int(answer) - 1
        print("Enter one of the listed numbers.", file=sys.stderr)


def choose_device(devices: list[dict[str, str]], requested: str | None) -> dict[str, str]:
    if not devices:
        raise InstallError("no paired physical iPhone or iPad found")
    if requested:
        needle = requested.casefold()
        exact = [
            device
            for device in devices
            if device["udid"].casefold() == needle or device["name"].casefold() == needle
        ]
        matches = exact or [
            device
            for device in devices
            if needle in device["udid"].casefold() or needle in device["name"].casefold()
        ]
        if len(matches) == 1:
            return matches[0]
        if not matches:
            raise InstallError(f"no physical iOS device matches {requested!r}")
        raise InstallError(f"device selector {requested!r} matches more than one device")
    print_devices(devices)
    return devices[choose_from_prompt("device", [device["name"] for device in devices])]


def signing_identities() -> list[dict[str, str]]:
    result = run(
        ["security", "find-identity", "-v", "-p", "codesigning"],
        capture=True,
    )
    identities = []
    for line in result.stdout.splitlines():
        match = IDENTITY_RE.match(line)
        if match and match.group(2).startswith("Apple Development:"):
            identities.append({"sha1": match.group(1).upper(), "name": match.group(2)})
    return identities


def choose_identity(requested: str | None) -> dict[str, str]:
    identities = signing_identities()
    if requested:
        needle = requested.casefold()
        matches = [
            identity
            for identity in identities
            if identity["sha1"].casefold() == needle or identity["name"].casefold() == needle
        ]
        if len(matches) == 1:
            return matches[0]
        raise InstallError(f"Apple Development identity not found: {requested}")
    if not identities:
        raise InstallError("no Apple Development signing identity with a private key was found")
    if len(identities) == 1:
        return identities[0]
    print("Apple Development identities:")
    for index, identity in enumerate(identities, 1):
        print(f"  {index}. {identity['name']} ({identity['sha1']})")
    return identities[choose_from_prompt("signing identity", [item["name"] for item in identities])]


def profile_paths() -> list[Path]:
    home = Path.home()
    directories = [
        home / "Library/Developer/Xcode/UserData/Provisioning Profiles",
        home / "Library/MobileDevice/Provisioning Profiles",
    ]
    paths: set[Path] = set()
    for directory in directories:
        if not directory.is_dir():
            continue
        paths.update(directory.glob("*.mobileprovision"))
        paths.update(directory.glob("*.provisionprofile"))
    return sorted(paths)


def decode_profile(path: Path) -> dict[str, Any]:
    result = run(["security", "cms", "-D", "-i", str(path)], capture=True)
    try:
        return plistlib.loads(result.stdout.encode())
    except plistlib.InvalidFileException as error:
        raise InstallError(f"cannot decode provisioning profile {path}") from error


def profile_bundle_pattern(profile: dict[str, Any]) -> str:
    allowed = profile.get("Entitlements", {}).get("application-identifier", "")
    prefixes = profile.get("ApplicationIdentifierPrefix", [])
    if prefixes and allowed.startswith(prefixes[0] + "."):
        return allowed[len(prefixes[0]) + 1 :]
    return allowed.split(".", 1)[1] if "." in allowed else allowed


def profile_is_valid(
    profile: dict[str, Any], bundle_id: str, device_udid: str, identity_sha1: str
) -> bool:
    expiration = profile.get("ExpirationDate")
    if not isinstance(expiration, dt.datetime):
        return False
    if expiration.tzinfo is None:
        expiration = expiration.replace(tzinfo=dt.timezone.utc)
    now = dt.datetime.now(dt.timezone.utc)
    if expiration <= now:
        return False
    if device_udid not in profile.get("ProvisionedDevices", []):
        return False
    if not fnmatch.fnmatchcase(bundle_id, profile_bundle_pattern(profile)):
        return False
    certificates = profile.get("DeveloperCertificates", [])
    certificate_hashes = {hashlib.sha1(certificate).hexdigest().upper() for certificate in certificates}
    return identity_sha1 in certificate_hashes


def choose_profile(
    requested: Path | None, bundle_id: str, device_udid: str, identity_sha1: str
) -> tuple[Path, dict[str, Any]]:
    candidates = [requested.expanduser().resolve()] if requested else profile_paths()
    matches: list[tuple[Path, dict[str, Any]]] = []
    errors: list[str] = []
    for path in candidates:
        if not path.is_file():
            errors.append(f"profile does not exist: {path}")
            continue
        try:
            profile = decode_profile(path)
        except InstallError as error:
            errors.append(str(error))
            continue
        if profile_is_valid(profile, bundle_id, device_udid, identity_sha1):
            matches.append((path, profile))
    if not matches:
        detail = f" ({'; '.join(errors)})" if errors else ""
        raise InstallError(
            f"no valid provisioning profile matches {bundle_id}, device {device_udid}, "
            f"and the selected signing identity{detail}"
        )
    matches.sort(
        key=lambda item: (
            profile_bundle_pattern(item[1]) == bundle_id,
            item[1]["ExpirationDate"],
        ),
        reverse=True,
    )
    return matches[0]


def keel_command(root: Path) -> list[str]:
    version = run(
        ["go", "list", "-m", "-f", "{{.Version}}", "github.com/dyike/keel"],
        cwd=root,
        capture=True,
    ).stdout.strip()
    installed = shutil.which("keel")
    if installed:
        if not version:
            return [installed]
        probe = subprocess.run([installed, "version"], text=True, capture_output=True)
        if probe.returncode == 0 and version in probe.stdout.split():
            return [installed]
    if not version.startswith("v"):
        raise InstallError(
            f"project uses Keel {version!r}; install a matching keel CLI or pass a released module version"
        )
    print(f"Installed keel CLI does not match {version}; using go run with the project version.")
    return ["go", "run", f"github.com/dyike/keel/cmd/keel@{version}"]


def check_signing_access(identity: dict[str, str]) -> None:
    """Test private-key access in this terminal before the expensive build."""
    print("Checking codesign private-key access...", flush=True)
    with tempfile.TemporaryDirectory(prefix="mirage-signing-check-") as temporary:
        probe = Path(temporary) / "signing-check"
        shutil.copyfile("/usr/bin/true", probe)
        try:
            run(["/usr/bin/codesign", "--force", "--sign", identity["sha1"],
                 "--timestamp=none", str(probe)], capture=True)
        except InstallError as error:
            raise InstallError(
                f"Signing preflight failed for {identity['name']}. No device installation was attempted.\n"
                f"{error}\n"
                "If the error is errSecInternalComponent or User interaction is not allowed, "
                "unlock the login keychain in this same terminal:\n"
                '  security unlock-keychain "$HOME/Library/Keychains/login.keychain-db"\n'
                "Enter the keychain password locally, then rerun this script. "
                "If macOS asks whether codesign may access the signing key, authorize it locally. "
                "For SSH/tmux sessions, try a terminal opened directly in the Mac desktop session. "
                "If unlocking does not help, check the certificate chain and private-key access in Keychain Access."
            ) from error


def build(root: Path, output: Path, identity: dict[str, str], profile: Path) -> None:
    check_signing_access(identity)
    # Persistent SSH needs the remote helpers embedded before compiling the client.
    run([sys.executable, str(root / "scripts/build-session-agent.py")], cwd=root)
    command = keel_command(root) + [
        "build",
        "-target",
        "ios",
        "-device",
        "-sign",
        identity["name"],
        "-provision",
        str(profile),
        "-o",
        str(output),
    ]
    environment = os.environ.copy()
    environment["GOWORK"] = "off"
    print(f"Building with {identity['name']}...")
    run(command, cwd=root, env=environment)


def install(ipa: Path, device: dict[str, str], bundle_id: str, launch: bool) -> None:
    if not ipa.is_file():
        raise InstallError(f"IPA not found: {ipa}")
    # Building may take long enough for a wireless device to disconnect.
    check_device_connection(device)
    with tempfile.TemporaryDirectory(prefix="mirage-ios-install-") as temporary:
        extracted = Path(temporary)
        run(["ditto", "-x", "-k", str(ipa), str(extracted)])
        apps = list((extracted / "Payload").glob("*.app"))
        if len(apps) != 1:
            raise InstallError(f"expected one app in {ipa}, found {len(apps)}")
        app = apps[0]
        run(["codesign", "--verify", "--deep", "--strict", "--verbose=2", str(app)])
        print(f"Installing {bundle_id} on {device['name']}...")
        try:
            result = run(
                [
                    "xcrun",
                    "devicectl",
                    "device",
                    "install",
                    "app",
                    "--device",
                    device["udid"],
                    str(app),
                ],
                capture=True,
            )
        except InstallError as error:
            if "CoreDeviceError error 4016" in str(error):
                raise InstallError(
                    f"{error}\nCoreDevice could not establish the services required for installation.\n"
                    f"{connection_help(device)}\n"
                    f"The built IPA is still at {ipa}. Rerun with --skip-build "
                    "(and the same --out, if used) after reconnecting."
                ) from error
            raise
        print(result.stdout, end="")
        print(result.stderr, end="", file=sys.stderr)
    if launch:
        print(f"Launching {bundle_id} on {device['name']}...")
        run(
            [
                "xcrun",
                "devicectl",
                "device",
                "process",
                "launch",
                "--device",
                device["udid"],
                "--terminate-existing",
                bundle_id,
            ]
        )


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--device", help="device name, partial name, or UDID; prompts when omitted")
    parser.add_argument("--sign", help="exact Apple Development identity name or SHA-1")
    parser.add_argument("--provision", type=Path, help="provisioning profile to use")
    parser.add_argument("--out", type=Path, help="Keel output root (default: PROJECT/dist)")
    parser.add_argument("--skip-build", action="store_true", help="install the existing IPA")
    parser.add_argument("--launch", action="store_true", help="launch the app after installation")
    parser.add_argument("--list", action="store_true", help="list paired physical devices and exit")
    return parser.parse_args()


def main() -> int:
    args = parse_args()
    root = Path(__file__).resolve().parents[1]
    devices = physical_devices()
    if args.list:
        print_devices(devices)
        return 0
    device = choose_device(devices, args.device)
    config = load_config(root)
    bundle_id = config["appid"]
    binary = config["binary"]
    if args.out:
        requested_output = args.out.expanduser()
        output = requested_output.resolve() if requested_output.is_absolute() else (root / requested_output).resolve()
    else:
        output = root / "dist"

    print(f"Device: {device['name']} ({device['udid']})")
    if not args.skip_build:
        check_device_connection(device)
        identity = choose_identity(args.sign)
        profile_path, profile = choose_profile(
            args.provision, bundle_id, device["udid"], identity["sha1"]
        )
        expires = profile["ExpirationDate"].date().isoformat()
        print(f"Provisioning profile: {profile.get('Name', profile_path.name)} (expires {expires})")
        build(root, output, identity, profile_path)
    ipa = output / "ios" / f"{binary}.ipa"
    install(ipa, device, bundle_id, args.launch)
    print(f"Installed {bundle_id} on {device['name']}.")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (InstallError, KeyError) as error:
        print(f"error: {error}", file=sys.stderr)
        raise SystemExit(1)
