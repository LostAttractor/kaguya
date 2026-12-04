#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Build a Firecracker test image and optionally run it."""

import argparse
import fcntl
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
BPF_PACKAGE = "./control/kern/tests"


def build_binary(package, binary):
    if package == BPF_PACKAGE:
        # Parallel guests share generated objects but boot with their own test binary.
        build = ROOT / "build"
        build.mkdir(exist_ok=True)
        with (build / "ebpf-test.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            subprocess.run(["make", "-o", "submodule", "ebpf-test-build", "TARGET=bpfel",
                            "SURGE_RUNTIME=nodejs"], cwd=ROOT, stdout=sys.stderr, check=True)
            shutil.copy2(build / "ebpf-test/kernel.test", binary)
    else:
        subprocess.run(["go", "test", "-mod=readonly", "-c", "-tags=no_webui,surge_nodejs",
                        "-o", binary, package], cwd=ROOT, stdout=sys.stderr, check=True)
        if not binary.is_file():
            sys.exit(f"No test binary produced for {package}")


def publish_image(base, binary, pattern, images):
    selection = binary.with_name("test.run")
    selection.write_bytes(os.fsencode(pattern))
    # cpio preserves mode and mtime even with --reproducible.
    for source, mode in ((binary, 0o755), (selection, 0o644)):
        source.chmod(mode)
        os.utime(source, (0, 0))
    archive = binary.with_name("guest.cpio")
    with archive.open("w+b") as output, base.open("rb") as header:
        os.fchmod(output.fileno(), 0o600)
        if header.read(6) not in (b"070701", b"070702"):
            sys.exit(f"Invalid Firecracker base initramfs: {base}")
        header.seek(0)
        shutil.copyfileobj(header, output)
        output.write(bytes(-output.tell() % 4))
        output.flush()
        subprocess.run(["cpio", "-o", "-H", "newc", "--reproducible", "--owner=0:0", "--quiet"],
                       cwd=binary.parent, input=b"main\ntest.run\n", stdout=output, check=True)
        output.seek(0)
        digest = hashlib.file_digest(output, "sha256").hexdigest()
    archive.replace(images / (digest + ".cpio"))
    return digest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", action="store_true", help="publish the test initramfs and print its SHA-256")
    image_only = parser.parse_args().image
    package = os.environ.get("PKG", BPF_PACKAGE)
    if (not package.startswith("./") or "..." in package or ".." in Path(package).parts
            or not (ROOT / package).is_dir() or not (ROOT / package).resolve().is_relative_to(ROOT)):
        sys.exit("PKG must select one relative Go package in this checkout.")
    package = "./" + Path(package).as_posix()
    datapath = package == BPF_PACKAGE
    pattern = os.environ.get("RUN", "^TestRouteConnectivitySnapshot$" if datapath else ".")
    if not pattern:
        sys.exit("RUN must be a nonempty Go test pattern.")
    runner = (ROOT / "build/test-microvm-runner").resolve()
    share = runner / "share/kaguya-test-microvm"
    base = share / "base.cpio"
    workspace = share / "workspace"
    if not base.is_file() or not workspace.is_file() or workspace.read_text() != str(ROOT):
        sys.exit("Prepare the Firecracker runner for this worktree with make test-vm-prepare.")
    images = ROOT / "build/vm-images"
    images.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=images, prefix=".pack-") as tmp:
        binary = Path(tmp) / "main"
        build_binary(package, binary)
        digest = publish_image(base, binary, pattern, images)
    if image_only:
        print(digest)
    else:
        launcher = runner / "bin/kaguya-test-microvm"
        os.execl(launcher, str(launcher), "run", digest)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
