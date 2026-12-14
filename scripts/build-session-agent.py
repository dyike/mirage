#!/usr/bin/env python3
"""Bundle user-space persistent terminal helpers for Linux and macOS."""
import gzip
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
DEST = ROOT / "pkg/protocol/ssh/agentassets"


def build():
    sources = [ROOT / "go.mod", ROOT / "go.sum"]
    for folder in ("cmd/mirage-session", "internal/sessionagent", "pkg/protocol/sessionwire"):
        sources += sorted((ROOT / folder).glob("*.go"))
    digest = hashlib.sha256()
    digest.update(subprocess.check_output(["go", "version"]))
    for path in sources:
        digest.update(path.read_bytes())
    stamp = digest.hexdigest()
    DEST.mkdir(parents=True, exist_ok=True)
    for target in ("linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"):
        output, marker = DEST / (target + ".gz"), DEST / (target + ".stamp")
        if output.exists() and marker.exists() and marker.read_text() == stamp:
            continue
        system, arch = target.split("-")
        env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0")
        with tempfile.TemporaryDirectory(prefix="mirage-session-build-") as tmp:
            binary = Path(tmp) / "mirage-session"
            subprocess.run(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", str(binary), "./cmd/mirage-session"], cwd=ROOT, env=env, check=True)
            output.write_bytes(gzip.compress(binary.read_bytes(), mtime=0))
        marker.write_text(stamp)
        print(f"Bundled {target}: {output.stat().st_size} bytes", flush=True)


if __name__ == "__main__":
    build()
