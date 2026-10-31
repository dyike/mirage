#!/usr/bin/env python3
"""Build a separate, signed device app (Mirage RDP) for testing, optionally
with extra Go build tags such as pprof. Normal builds already include RDP."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


def main():
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sign", required=True, help="Apple Development signing identity")
    parser.add_argument("--provision", required=True, type=Path,
                        help="profile permitting com.dyike.mirage.rdppreview and the device")
    parser.add_argument("--out", type=Path, default=root / "dist/rdp-preview")
    parser.add_argument("--tags", default="", help="extra comma-separated Go build tags, e.g. pprof")
    args = parser.parse_args()
    provision = args.provision.resolve(strict=True)
    out = args.out.resolve()
    # Snapshot sources and edit only this temporary config. The regular app's
    # identity and data directory remain unchanged.
    with tempfile.TemporaryDirectory(prefix="mirage-rdp-preview-") as temp:
        stage = Path(temp)
        for name in ("cmd", "internal"):
            shutil.copytree(root / name, stage / name)
        for name in ("go.mod", "go.sum", "assets.go", "appicon.png"):
            shutil.copy2(root / name, stage / name)
        config = json.loads((root / "keel.json").read_text())
        config.update(name="Mirage RDP", appid="com.dyike.mirage.rdppreview")
        (stage / "keel.json").write_text(json.dumps(config, indent=2) + "\n")
        env = os.environ.copy()
        tags = ",".join(t for t in args.tags.split(",") if t)
        if tags:
            env["GOFLAGS"] = (env.get("GOFLAGS", "") + " -tags=" + tags).strip()
        env["GOWORK"] = "off"
        subprocess.run(["keel", "build", "-target", "ios", "-device",
                        "-sign", args.sign, "-provision", str(provision),
                        "-o", str(out)], cwd=stage, env=env, check=True)


if __name__ == "__main__":
    main()
