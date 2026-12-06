#!/usr/bin/env python3
"""Fail when this example's time-sensitive security pins become stale.

The Go renderer and tests are deterministic. This small offline lint is the
intentional wall-clock gate for CI or release preparation; --now exists so the
script's own behavior can be tested deterministically.
"""

from __future__ import annotations

import argparse
import re
import sys
from datetime import datetime, timedelta, timezone
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
EXAMPLE_DIR = REPO_ROOT / "examples" / "blackbox-firecracker-mysql"
RENDER_GO = EXAMPLE_DIR / "render.go"
MINIMUM_SNAPSHOT = datetime(2026, 12, 5, tzinfo=timezone.utc)
# GHSA-48ww-rqpp-2mgm / CVE-2026-122192 is fixed in 1.16.2 and 1.17.0.
# CAN-23 targets 1.18.0 and permits 1.17.0 only as a documented fallback.
MINIMUM_FIRECRACKER = (1, 17, 0)
# These exact versions are deterministic for the pinned immutable snapshot.
# Refresh them together with ubuntuSnapshot after measuring the new archive.
EXPECTED_MYSQL_SERVER_VERSION = "8.0.46-0ubuntu0.24.04.5"
EXPECTED_LINUX_IMAGE_VIRTUAL_VERSION = "6.8.0-155.155"


def constant(source: str, name: str) -> str:
    match = re.search(rf"(?m)^\s*{re.escape(name)}\s*=\s*\"([^\"]+)\"", source)
    if match is None:
        raise ValueError(f"missing string constant {name}")
    return match.group(1)


def parse_now(raw: str) -> datetime:
    if raw.endswith("Z"):
        raw = raw[:-1] + "+00:00"
    parsed = datetime.fromisoformat(raw)
    if parsed.tzinfo is None:
        raise ValueError("--now must include a timezone or trailing Z")
    return parsed.astimezone(timezone.utc)


def parse_snapshot(raw: str) -> datetime:
    if not re.fullmatch(r"\d{8}T000000Z", raw):
        raise ValueError(f"Ubuntu snapshot {raw!r} is not a midnight UTC YYYYMMDDT000000Z timestamp")
    return datetime.strptime(raw, "%Y%m%dT000000Z").replace(tzinfo=timezone.utc)


def parse_version(raw: str) -> tuple[int, int, int]:
    match = re.fullmatch(r"(\d+)\.(\d+)\.(\d+)", raw)
    if match is None:
        raise ValueError(f"Firecracker version {raw!r} is not semantic major.minor.patch")
    major, minor, patch = match.groups()
    return int(major), int(minor), int(patch)


def sha256_ok(value: str) -> bool:
    return re.fullmatch(r"[0-9a-f]{64}", value) is not None


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--now", help="current UTC time for deterministic tests, for example 2026-12-06T20:00:00Z")
    parser.add_argument("--max-age-days", type=int, default=45, help="maximum permitted Ubuntu snapshot age (default: 45)")
    args = parser.parse_args(argv)

    try:
        now = parse_now(args.now) if args.now else datetime.now(timezone.utc)
        source = RENDER_GO.read_text(encoding="utf-8")
        firecracker_version = constant(source, "firecrackerVersion")
        firecracker_url = constant(source, "firecrackerURL")
        firecracker_sha256 = constant(source, "firecrackerSHA256")
        ubuntu_snapshot = constant(source, "ubuntuSnapshot")
        mysql_server_version = constant(source, "mysqlServerVersion")
        linux_image_virtual_version = constant(source, "linuxImageVirtualVersion")
        rootfs_url = constant(source, "rootfsURL")
        rootfs_sha256 = constant(source, "rootfsSHA256")
    except (OSError, ValueError) as error:
        print(f"ERROR: {error}", file=sys.stderr)
        return 2

    errors: list[str] = []

    try:
        snapshot_time = parse_snapshot(ubuntu_snapshot)
    except ValueError as error:
        errors.append(str(error))
    else:
        if snapshot_time < MINIMUM_SNAPSHOT:
            errors.append(f"Ubuntu snapshot {ubuntu_snapshot} is older than the CAN-23 floor 20261205T000000Z")
        if snapshot_time - now > timedelta(hours=1):
            errors.append(f"Ubuntu snapshot {ubuntu_snapshot} is in the future relative to {now.isoformat()}")
        snapshot_age = now - snapshot_time
        if snapshot_age > timedelta(days=args.max_age_days):
            errors.append(
                f"Ubuntu snapshot {ubuntu_snapshot} is {snapshot_age.days} days old; refresh it within {args.max_age_days} days"
            )

    try:
        version = parse_version(firecracker_version)
        if version < MINIMUM_FIRECRACKER:
            errors.append(
                f"Firecracker {firecracker_version} is below the fixed-runtime floor {'.'.join(map(str, MINIMUM_FIRECRACKER))}"
            )
    except ValueError as error:
        errors.append(str(error))

    if mysql_server_version != EXPECTED_MYSQL_SERVER_VERSION:
        errors.append(
            f"mysql-server-8.0 pin {mysql_server_version} does not match the measured snapshot version {EXPECTED_MYSQL_SERVER_VERSION}"
        )
    if linux_image_virtual_version != EXPECTED_LINUX_IMAGE_VIRTUAL_VERSION:
        errors.append(
            "linux-image-virtual pin "
            f"{linux_image_virtual_version} does not match the measured snapshot version {EXPECTED_LINUX_IMAGE_VIRTUAL_VERSION}"
        )

    expected_firecracker_url = (
        "https://github.com/firecracker-microvm/firecracker/releases/download/"
        f"v{firecracker_version}/firecracker-v{firecracker_version}-x86_64.tgz"
    )
    if firecracker_url != expected_firecracker_url:
        errors.append(f"Firecracker URL does not exactly match its pinned version: {firecracker_url}")
    if not sha256_ok(firecracker_sha256):
        errors.append("Firecracker artifact pin is not a lowercase SHA-256 hex digest")
    if not sha256_ok(rootfs_sha256):
        errors.append("Ubuntu rootfs artifact pin is not a lowercase SHA-256 hex digest")
    if not re.fullmatch(
        r"https://cloud-images\.ubuntu\.com/minimal/releases/noble/release-\d{8}/ubuntu-24\.04-minimal-cloudimg-amd64-root\.tar\.xz",
        rootfs_url,
    ):
        errors.append(f"Ubuntu rootfs URL is not an immutable dated Noble minimal release: {rootfs_url}")

    if errors:
        for error in errors:
            print(f"ERROR: {error}", file=sys.stderr)
        return 1

    print(
        "security pins OK: "
        f"firecracker={firecracker_version}, ubuntuSnapshot={ubuntu_snapshot}, "
        f"checkedAt={now.strftime('%Y%m%dT%H%M%SZ')}"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
