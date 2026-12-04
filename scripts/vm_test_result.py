# SPDX-License-Identifier: AGPL-3.0-only
"""Check that Go ran at least one selected test through to a leaf PASS."""

from bisect import bisect_left
import re


class GoTestResult:
    def __init__(self):
        self._passed = set()
        self._names = set()
        self._empty = False

    def record(self, line):
        if line.strip() == b"testing: warning: no tests to run":
            self._empty = True
        outcome = re.match(rb"\s*--- (PASS|SKIP): (\S+) \(", line)
        if outcome:
            status, name = outcome.groups()
            self._names.add(name)
            if status == b"PASS":
                self._passed.add(name)

    def passed(self):
        if self._empty:
            return False
        names = sorted(self._names)
        for name in self._passed:
            prefix = name + b"/"
            child = bisect_left(names, prefix)
            if child == len(names) or not names[child].startswith(prefix):
                return True
        return False
