#!@python@ -I
# SPDX-License-Identifier: AGPL-3.0-only
"""Run one content-addressed Kaguya initramfs with the installed Firecracker policy."""

from contextlib import ExitStack
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import resource
import signal
import stat
import subprocess
import sys


PACKAGE = Path(__file__).resolve().parents[1]
MAX_IMAGE = 128 * 1024 * 1024
MAX_OUTPUT = 8 * 1024 * 1024
GUEST = {
    "boot-source": {
        "kernel_image_path": "/kernel",
        "initrd_path": "/guest.cpio",
        "boot_args": "@bootConsole@ reboot=k panic=1 pci=off loglevel=4 rdinit=/init",
    },
    "drives": [],
    "network-interfaces": [],
    "machine-config": {"vcpu_count": 2, "mem_size_mib": 2048, "smt": False},
}


def snapshot_image(workspace, digest, target):
    # Inspect a pinned inode before opening it for I/O. A FIFO or device must
    # never block the launcher, including during a concurrent rename.
    with ExitStack() as stack:
        parent = None
        for directory in (workspace, "build", "vm-images"):
            parent = os.open(directory, os.O_PATH | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
            stack.callback(os.close, parent)
        fd = os.open(digest + ".cpio", os.O_PATH | os.O_NOFOLLOW, dir_fd=parent)
        stack.callback(os.close, fd)
        info = os.fstat(fd)
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
                or info.st_nlink > 1 or not 0 < info.st_size <= MAX_IMAGE):
            raise ValueError("Expected a user-owned regular image without extra links, up to 128 MiB")

        hasher = hashlib.sha256()
        with open(f"/proc/self/fd/{fd}", "rb") as source:
            remaining = info.st_size
            while remaining:
                chunk = source.read(min(remaining, 1024 * 1024))
                if not chunk:
                    raise ValueError("Image was truncated")
                target.write(chunk)
                hasher.update(chunk)
                remaining -= len(chunk)
            if source.read(1) or hasher.hexdigest() != digest:
                raise ValueError("Image SHA-256 mismatch")
        target.seek(0)


def run_guest(image, config):
    # -I excludes both the caller's working directory and PYTHONPATH.
    sys.path.insert(0, str(PACKAGE / "lib/kaguya-test-microvm"))
    from vm_test_result import GoTestResult

    cmd = ["@bwrap@", "--unshare-all", "--unshare-user", "--disable-userns",
           "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv"]
    for path in Path("@closure@").read_text().splitlines():
        cmd.extend(["--ro-bind", path, path])
    cmd.extend(["--dev", "/dev", "--dev-bind", "/dev/kvm", "/dev/kvm", "--proc", "/proc",
                "--ro-bind", "@kernel@", "/kernel",
                "--ro-bind-data", str(image.fileno()), "/guest.cpio",
                "--ro-bind-data", str(config.fileno()), "/config.json",
                "--remount-ro", "/", "--chdir", "/", "--",
                "@firecracker@", "--no-api", "--level", "Error", "--config-file", "/config.json"])
    result = GoTestResult()
    exit_status = None
    size = 0
    with subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, env={}, cwd="/",
                          pass_fds=(image.fileno(), config.fileno())) as guest:
        try:
            while raw := guest.stdout.readline(65537):
                size += len(raw)
                if len(raw) > 65536 or size > MAX_OUTPUT:
                    raise ValueError("Guest output exceeded its limit")
                line = raw.rstrip(b"\r\n")
                # The serial console carries output from arbitrary guest code.
                decoded = line.decode("utf-8", errors="backslashreplace")
                print("".join(c if c.isprintable() or c == "\t" else ascii(c)[1:-1]
                              for c in decoded), flush=True)
                result.record(line)
                if match := re.fullmatch(rb"KAGUYA_TEST_EXIT=([0-9]{1,3})", line):
                    if exit_status is not None:
                        raise ValueError("Duplicate guest exit status")
                    exit_status = int(match[1])
            if guest.wait() or exit_status != 0 or not result.passed():
                raise ValueError("The guest must exit successfully and report a passing test")
        finally:
            if guest.poll() is None:
                guest.kill()


def deadline(_signum, _frame):
    raise TimeoutError("Guest exceeded the 6 minute deadline")


def main():
    if len(sys.argv) != 3 or sys.argv[1] != "run" or not re.fullmatch("[0-9a-f]{64}", sys.argv[2]):
        sys.exit("Usage: kaguya-test-microvm run <image-sha256>")
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    signal.signal(signal.SIGALRM, deadline)
    signal.alarm(360)
    workspace = (PACKAGE / "share/kaguya-test-microvm/workspace").read_text().rstrip("\n")
    with open(__file__, "rb") as lock, \
            os.fdopen(os.memfd_create("kaguya-guest"), "w+b") as image, \
            os.fdopen(os.memfd_create("kaguya-config"), "w+b") as config:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            sys.exit("This runner already has an active guest")
        snapshot_image(workspace, sys.argv[2], image)
        config.write(json.dumps(GUEST).encode())
        config.seek(0)
        run_guest(image, config)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as error:
        sys.exit(str(error))
