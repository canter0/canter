#!/usr/bin/env python3
"""Compress a clean, offline sandbox builder export without changing guest bytes."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile


def checked_size(image: Path) -> int:
    info = json.loads(subprocess.check_output(
        ["qemu-img", "info", "-f", "qcow2", "--output=json", str(image)]
    ))
    if (info.get("backing-filename") or info.get("snapshots") or info.get("encrypted")
            or info["format-specific"]["data"].get("data-file")):
        raise ValueError("Expected a standalone, unencrypted builder image without snapshots")
    subprocess.run(["qemu-img", "check", "-q", "-f", "qcow2", str(image)], check=True)
    return info["virtual-size"]


def compact(source: Path, target: Path) -> None:
    source = source.resolve(strict=True)
    target = target.absolute()
    if target.exists() or target.is_symlink():
        raise FileExistsError(target)
    size = checked_size(source)
    with tempfile.TemporaryDirectory(dir=target.parent) as directory:
        output = Path(directory) / "compressed.qcow2"
        subprocess.run([
            "qemu-img", "convert", "-f", "qcow2", "-O", "qcow2",
            "-c", "-o", "compression_type=zlib", str(source), str(output),
        ], check=True)
        if checked_size(output) != size:
            raise ValueError("Guest disk size changed")
        subprocess.run([
            "qemu-img", "compare", "-f", "qcow2", "-F", "qcow2",
            str(source), str(output),
        ], check=True)
        output.chmod(0o600)
        # Publish only after comparison. Never replace a concurrent writer.
        os.link(output, target)
        print(f"Verified {size} guest bytes, {source.stat().st_size} -> {target.stat().st_size} image bytes")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("target", type=Path)
    args = parser.parse_args()
    compact(args.source, args.target)
