#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only

import hashlib
import io
import os
from pathlib import Path
import runpy
import tempfile
import unittest


snapshot_image = runpy.run_path(str(Path(__file__).resolve().parents[1] / "test-microvm-run.py"))["snapshot_image"]
GoTestResult = runpy.run_path(str(Path(__file__).resolve().parents[1] / "vm_test_result.py"))["GoTestResult"]


class GuestResultTest(unittest.TestCase):
    def test_requires_a_passing_leaf(self):
        parent = b"--- PASS: TestGroup (0.00s)"
        skipped = b"    --- SKIP: TestGroup/net/disabled (0.00s)"
        passed = b"    --- PASS: TestGroup/enabled (0.00s)"
        for lines, want in (
            ([], False),
            ([parent], True),
            ([skipped], False),
            ([parent, skipped], False),
            ([parent, skipped, passed], True),
            ([parent, b"testing: warning: no tests to run"], False),
        ):
            with self.subTest(lines=lines):
                result = GoTestResult()
                for line in lines:
                    result.record(line)
                self.assertEqual(result.passed(), want)


class ImageInputTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.images = self.root / "build/vm-images"
        self.images.mkdir(parents=True)
        self.content = b"test image"
        self.digest = hashlib.sha256(self.content).hexdigest()
        self.file = self.images / (self.digest + ".cpio")
        self.output = io.BytesIO()

    def snapshot(self):
        snapshot_image(self.root, self.digest, self.output)

    def test_content_address(self):
        self.file.write_bytes(self.content)
        self.snapshot()
        self.assertEqual(self.output.read(), self.content)
        self.file.write_bytes(b"modified")
        with self.assertRaisesRegex(ValueError, "SHA-256"):
            self.snapshot()

    def test_refuses_aliases_and_special_files(self):
        other = self.root / "elsewhere"
        other.write_bytes(self.content)
        for create in (lambda: self.file.symlink_to(other),
                       lambda: os.link(other, self.file), lambda: os.mkfifo(self.file)):
            with self.subTest(create=create):
                create()
                with self.assertRaises(ValueError):
                    self.snapshot()
                self.file.unlink()
        self.images.rename(self.root / "moved")
        self.images.symlink_to(self.root / "moved")
        with self.assertRaises(NotADirectoryError):
            self.snapshot()

    def test_refuses_oversize_before_copy(self):
        with self.file.open("wb") as f:
            f.truncate(128 * 1024 * 1024 + 1)
        with self.assertRaises(ValueError):
            self.snapshot()
        self.assertEqual(self.output.getvalue(), b"")


if __name__ == "__main__":
    unittest.main()
