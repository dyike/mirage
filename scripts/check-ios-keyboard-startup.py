#!/usr/bin/env python3
"""Exercise cold-launch keyboard input in a booted iPad simulator.

Build with GOFLAGS=-tags=keyboardstartupcheck (not keyboardcheck), then pass
the resulting .app and simulator UDID. The fixture injects a touch into the
real window router after connecting to this script's loopback VNC server.
--delay-window forces scene activation before view attachment; v0.4.6 misses
initial focus in that ordering. --expect-blocked verifies the old failure.
No credentials, external desktop, or user input are read.
"""

import argparse
import json
import os
from pathlib import Path
import socket
import struct
import subprocess
import threading
import time


def serve_client(client):
    def read(count):
        data = b""
        while len(data) < count:
            chunk = client.recv(count - len(data))
            if not chunk:
                raise EOFError()
            data += chunk
        return data

    try:
        client.sendall(b"RFB 003.008\n")
        read(12)
        client.sendall(b"\x01\x01")  # None security, loopback fixture only.
        read(1)
        client.sendall(b"\0" * 4)
        read(1)
        client.sendall(struct.pack(
            ">HHBBBBHHHBBBxxxI", 800, 600, 32, 24, 0, 1,
            255, 255, 255, 16, 8, 0, 13) + b"Keyboard test")
        while True:
            kind = read(1)[0]
            if kind == 0:
                read(19)
            elif kind == 2:
                read(4 * struct.unpack(">xH", read(3))[0])
            elif kind == 3:
                read(9)
                time.sleep(.04)
                client.sendall(struct.pack(">BBHHHHHi", 0, 0, 1, 0, 0, 800, 600, 0)
                               + bytes([60, 70, 85, 0]) * (800 * 600))
            elif kind == 4:
                read(7)
            elif kind == 5:
                read(5)
            elif kind == 6:
                read(struct.unpack(">xxxI", read(7))[0])
            else:
                raise ValueError(f"unsupported client message: {kind}")
    except (EOFError, OSError):
        pass
    finally:
        client.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--app", type=Path, required=True)
    parser.add_argument("--device", required=True)
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--delay-window", action="store_true")
    parser.add_argument("--expect-blocked", action="store_true")
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()
    if args.runs < 1 or not args.app.is_dir():
        parser.error("--runs must be positive and --app must exist")
    args.out.mkdir(parents=True, exist_ok=True)

    def sim(*command, check=True, **kwargs):
        return subprocess.run(["xcrun", "simctl", *command], text=True,
                              capture_output=True, check=check, **kwargs)

    server = socket.socket()
    server.bind(("127.0.0.1", 0))
    server.listen()
    port = server.getsockname()[1]

    def accept():
        while True:
            try:
                client, _ = server.accept()
            except OSError:
                return
            threading.Thread(target=serve_client, args=(client,), daemon=True).start()

    threading.Thread(target=accept, daemon=True).start()
    bundle = "com.dyike.mirage"
    sim("terminate", args.device, bundle, check=False)
    sim("install", args.device, str(args.app.resolve()))
    container = Path(sim("get_app_container", args.device, bundle, "data").stdout.strip())
    log = container / "Documents/mirage-keyboard.log"
    env = os.environ.copy()
    env.update(SIMCTL_CHILD_MIRAGE_KEYBOARD_TRACE="1",
               SIMCTL_CHILD_MIRAGE_STARTUP_WINDOW_DELAY=str(int(args.delay_window)))
    results = []
    try:
        for index in range(args.runs):
            sim("terminate", args.device, bundle, check=False)
            offset = log.stat().st_size if log.exists() else 0
            launch = sim("launch", args.device, bundle, "-host", f"127.0.0.1:{port}",
                         "-proto", "vnc", "-connect", env=env)
            deadline = time.monotonic() + 20
            data = ""
            while time.monotonic() < deadline:
                time.sleep(.25)
                data = log.read_bytes()[offset:].decode() if log.exists() else ""
                if "tick=20 " in data:
                    break
            shown = "native did-show" in data
            clicked = "UI request show=true" in data
            alive = "tick=20 " in data
            passed = shown != args.expect_blocked and clicked and alive
            (args.out / f"run-{index + 1}.log").write_text(data)
            result = dict(run=index + 1, shown=shown, clicked=clicked, main_alive=alive,
                          passed=passed, launch=launch.stdout.strip())
            results.append(result)
            print(json.dumps(result), flush=True)
            if not passed:
                break
        (args.out / "results.json").write_text(json.dumps(results, indent=2))
        return 0 if all(result["passed"] for result in results) else 1
    finally:
        server.close()


if __name__ == "__main__":
    raise SystemExit(main())
