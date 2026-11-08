#!/usr/bin/env python3
"""Capture system output while leasing local mute to active VNC audio clients."""
import fcntl
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import time


def pactl(*args):
    return subprocess.check_output(["pactl", *args], text=True, timeout=3, env={**os.environ, "LC_ALL": "C"}).strip()


def process_token(pid):
    try:
        # The process name may itself contain spaces or parentheses.
        return Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[19]
    except (OSError, IndexError):
        return None


class MuteLease:
    def __init__(self, root=None, command=pactl):
        self.root = Path(root or os.environ["XDG_RUNTIME_DIR"]) / "mirage-vnc-audio"
        self.root.mkdir(mode=0o700, parents=True, exist_ok=True)
        self.command = command
        self.owner = str(os.getpid())
        self.token = process_token(os.getpid())

    def _save(self, state):
        tmp = self.root / f"state-{self.owner}.tmp"
        with open(tmp, "w", opener=lambda path, flags: os.open(path, flags, 0o600)) as f:
            json.dump(state, f)
        os.replace(tmp, self.root / "state.json")

    def change(self, sink, acquire):
        with open(self.root / "lock", "a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            path = self.root / "state.json"
            state = json.loads(path.read_text()) if path.exists() else {}
            # Recover leases left by a crashed helper before reading a new baseline.
            for name, entry in list(state.items()):
                entry["owners"] = {pid: token for pid, token in entry["owners"].items()
                                   if process_token(int(pid)) == token}
                if not entry["owners"]:
                    self._restore(name, entry)
                    del state[name]
            self._save(state)
            if acquire:
                if sink not in state:
                    state[sink] = {"muted": self.command("get-sink-mute", sink).endswith("yes"), "owners": {}}
                state[sink]["owners"][self.owner] = self.token
                # Persist the old mute state before changing anything externally.
                self._save(state)
                self.command("set-sink-mute", sink, "1")
            elif sink in state:
                entry = state[sink]
                entry["owners"].pop(self.owner, None)
                if not entry["owners"]:
                    self._restore(sink, entry)
                    del state[sink]
                self._save(state)

    def _restore(self, sink, entry):
        # Preserve an explicit local unmute performed during the remote session.
        if self.command("get-sink-mute", sink).endswith("yes"):
            self.command("set-sink-mute", sink, "1" if entry["muted"] else "0")


def main():
    stopping = False

    def stop(*_):
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    parent = os.getppid()
    sink = pactl("get-default-sink")
    lease = MuteLease()
    capture = None
    try:
        lease.change(sink, True)
        if stopping:
            return
        capture = subprocess.Popen([
            "/usr/bin/parec", "--device=" + sink + ".monitor", "--raw",
            "--format=s16le", "--rate=48000", "--channels=2", "--latency-msec=20",
            "--client-name=Mirage-VNC-audio",
        ], stdin=subprocess.DEVNULL)
        # Parent disappearance also restores local audio after a VNC server crash.
        while not stopping and os.getppid() == parent and capture.poll() is None:
            time.sleep(0.05)
    finally:
        if capture is not None and capture.poll() is None:
            capture.terminate()
            try:
                capture.wait(timeout=1)
            except subprocess.TimeoutExpired:
                capture.kill()
                capture.wait()
        lease.change(sink, False)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(f"Mirage audio capture: {error}", file=sys.stderr)
        sys.exit(1)
