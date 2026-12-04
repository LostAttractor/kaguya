#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Collect an opaque guest diagnostics ZIP and its console log from stdin."""

import base64
import hashlib
import os
from pathlib import Path
import re
import sys
import tempfile


def collect(source, console, archive):
    digest = hashlib.sha256()
    expected = None
    size = 0
    log_size = 0
    ended = False
    while line := source.readline(65537):
        if len(line) > 65536:
            raise ValueError("oversized guest console line")
        record = line.rstrip(b"\r\n")
        if record.startswith(b"KAGUYA_AUDIT_ZIP "):
            header = re.fullmatch(rb"KAGUYA_AUDIT_ZIP ([1-9][0-9]{0,8}) ([a-f0-9]{64})", record)
            if expected or not header or int(header[1]) > 64 * 1024 * 1024:
                raise ValueError("invalid guest diagnostics header")
            expected = int(header[1]), header[2].decode("ascii")
        elif record.startswith(b"KAGUYA_AUDIT_DATA "):
            data = base64.b64decode(record.removeprefix(b"KAGUYA_AUDIT_DATA "), validate=True)
            size += len(data)
            if not data or not expected or ended or size > expected[0]:
                raise ValueError("unexpected guest diagnostics data")
            digest.update(data)
            archive.write(data)
        elif record == b"KAGUYA_AUDIT_END":
            if ended or expected != (size, digest.hexdigest()):
                raise ValueError("incomplete or corrupted guest diagnostics")
            ended = True
        else:
            log_size += len(line)
            if log_size > 8 * 1024 * 1024:
                raise ValueError("guest console exceeded 8 MiB")
            console.write(line)
    if not ended:
        raise ValueError("missing guest diagnostics")


def main():
    output = Path("build/ebpf-audit")
    # Publish to fixed paths. Guest-provided archive members never reach the host filesystem.
    with tempfile.TemporaryDirectory(dir=output) as tmp:
        directory = Path(tmp)
        (output / "guest-diagnostics.zip").unlink(missing_ok=True)
        try:
            with (directory / "console").open("wb") as log, (directory / "archive").open("wb") as archive:
                collect(sys.stdin.buffer, log, archive)
            os.replace(directory / "archive", output / "guest-diagnostics.zip")
        finally:
            os.replace(directory / "console", output / "guest-console.log")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as exc:
        sys.exit(f"Audit output collection failed: {exc}. See build/ebpf-audit/guest-console.log")
