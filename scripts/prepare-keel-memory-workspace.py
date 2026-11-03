#!/usr/bin/env python3
"""Reproduce the local v0.4.0 font-memory patch until it is released in Keel."""

import json
import os
from pathlib import Path
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[1]
TARGET = ROOT.parent / "keel-mirage-memory"
PATCH = ROOT / "scripts/patches/keel-v0.4.0-font-memory.patch"


def main():
    if TARGET.exists():
        # Never overwrite a developer's local changes.
        subprocess.run(["git", "apply", "--reverse", "--check", str(PATCH)],
                       cwd=TARGET, check=True)
    else:
        env = dict(os.environ, GOWORK="off")
        info = json.loads(subprocess.check_output(
            ["go", "mod", "download", "-json", "github.com/dyike/keel@v0.4.0"],
            cwd=ROOT, env=env))
        shutil.copytree(info["Dir"], TARGET)
        for path in [TARGET, *TARGET.rglob("*")]:
            path.chmod(path.stat().st_mode | (0o700 if path.is_dir() else 0o200))
        subprocess.run(["git", "apply", str(PATCH)], cwd=TARGET, check=True)
    env = dict(os.environ, GOWORK=str(ROOT / "go.work"))
    if not (ROOT / "go.work").exists():
        subprocess.run(["go", "work", "init"], cwd=ROOT, env=env, check=True)
    subprocess.run(["go", "work", "use", ".", os.path.relpath(TARGET, ROOT)], cwd=ROOT, env=env, check=True)
    print(f"Local patched Keel: {TARGET}; go.mod still requires published v0.4.0")


if __name__ == "__main__":
    main()
