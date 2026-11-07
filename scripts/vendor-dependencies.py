#!/usr/bin/env python3
"""Regenerate vendored dependencies and reapply Mirage's Keel patch."""

import argparse
from pathlib import Path
import subprocess


def main():
    root = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=root / "vendor")
    args = parser.parse_args()
    output = args.output.resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    patch = root / "third_party" / "keel-linux.patch"
    subprocess.run(["go", "mod", "vendor", "-o", str(output)], cwd=root, check=True)
    command = ["git", "apply", "-p2", "--directory=" + output.name]
    subprocess.run(command + ["--check", str(patch)], cwd=output.parent, check=True)
    subprocess.run(command + [str(patch)], cwd=output.parent, check=True)
    print("Vendored dependencies and Keel patches are ready:", output)


if __name__ == "__main__":
    main()
