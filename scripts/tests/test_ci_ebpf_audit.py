#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only

import base64
import hashlib
from io import BytesIO
from pathlib import Path
import runpy
import unittest


collect = runpy.run_path(str(Path(__file__).resolve().parents[1] / "ci-ebpf-audit.py"))["collect"]


class GuestDiagnostics(unittest.TestCase):
    data = b"opaque guest archive"
    header = b"KAGUYA_AUDIT_ZIP %d %b\r\n" % (len(data), hashlib.sha256(data).hexdigest().encode())
    chunk = b"KAGUYA_AUDIT_DATA " + base64.b64encode(data) + b"\r\n"
    end = b"KAGUYA_AUDIT_END\r\n"

    def test_preserves_diagnostics_from_either_guest_exit(self):
        for status in (b"0", b"1"):
            with self.subTest(status=status):
                console, archive = BytesIO(), BytesIO()
                result = b"KAGUYA_CI_EXIT=" + status + b"\r\n"
                collect(BytesIO(self.header + b"log\n" + self.chunk + self.end + result), console, archive)
                self.assertEqual(console.getvalue(), b"log\n" + result)
                self.assertEqual(archive.getvalue(), self.data)

    def test_rejects_incomplete_duplicate_and_invalid_frames(self):
        for record in (self.chunk, self.header + self.chunk, self.header + self.header,
                       self.header + self.chunk + self.chunk + self.end,
                       self.header + self.chunk + self.end + self.end,
                       self.header + b"KAGUYA_AUDIT_DATA !!!\n" + self.end,
                       self.header + b"KAGUYA_AUDIT_DATA YWJj\n" + self.end,
                       b"KAGUYA_AUDIT_ZIP 999999999 " + b"0" * 64 + b"\n",
                       b"x" * 65537):
            with self.subTest(record=record[:12]), self.assertRaises(ValueError):
                collect(BytesIO(record), BytesIO(), BytesIO())


if __name__ == "__main__":
    unittest.main()
