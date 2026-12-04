#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Check the VM runner contract without booting a guest or loading modules."""

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / 'test-vm.py'


class VMTest(unittest.TestCase):
    def test_image_is_reproducible_and_published_by_digest(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            scripts = root / 'scripts'
            scripts.mkdir()
            shutil.copy(SCRIPT, scripts)
            (root / 'fixture').mkdir()
            (root / 'no-tests').mkdir()
            go = root / 'go'
            go.write_text('#!/bin/sh\nwhile [ "$1" != -o ]; do shift; done\n'
                          '[ "$3" != ./no-tests ] || exit 0\n'
                          'echo "guest binary" > "$2"\n')
            go.chmod(0o755)
            (root / 'init').touch()
            runner = root / 'build/test-microvm-runner'
            base = runner / 'share/kaguya-test-microvm/base.cpio'
            base.parent.mkdir(parents=True)
            workspace = base.with_name('workspace')
            workspace.write_text(str(root))
            base.write_bytes(subprocess.check_output(['cpio', '-o', '-H', 'newc', '--quiet'],
                                                     cwd=root, input=b'init\n'))
            pattern = '^TestThing$/name with spaces'
            env = dict(os.environ, PKG='./fixture', RUN=pattern,
                       PATH=f'{root}:{os.environ["PATH"]}')
            cmd = [sys.executable, scripts / SCRIPT.name, '--image']
            builds = [subprocess.Popen(cmd, stdout=subprocess.PIPE, env=env) for _ in range(2)]
            ids = [process.communicate()[0].decode().strip() for process in builds]
            self.assertEqual([process.returncode for process in builds], [0, 0])
            self.assertEqual(ids[0], ids[1])
            images = root / 'build/vm-images'
            archive, = images.iterdir()
            data = archive.read_bytes()
            self.assertEqual(hashlib.sha256(data).hexdigest(), ids[0])
            self.assertEqual(archive.name, ids[0] + '.cpio')
            self.assertTrue(data.startswith(base.read_bytes()))
            extracted = root / 'extracted'
            extracted.mkdir()
            subprocess.run(['cpio', '-id', '--quiet'], input=data[base.stat().st_size:], cwd=extracted, check=True)
            self.assertEqual((extracted / 'main').stat().st_mode & 0o777, 0o755)
            self.assertEqual((extracted / 'main').read_bytes(), b'guest binary\n')
            self.assertEqual((extracted / 'test.run').read_bytes(), pattern.encode())
            launcher = runner / 'bin/kaguya-test-microvm'
            launcher.parent.mkdir()
            launcher.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\nexit 7\n')
            launcher.chmod(0o755)
            launched = subprocess.run(cmd[:-1], env=env, text=True, capture_output=True)
            self.assertEqual(launched.stdout.splitlines(), ['run', ids[0]])
            self.assertEqual(launched.returncode, 7)
            changed = subprocess.check_output(cmd, env=dict(env, RUN='^TestChanged$')).decode().strip()
            self.assertNotEqual(changed, ids[0])
            for variables in ({'PKG': ''}, {'PKG': './...'}, {'PKG': './../fixture'},
                              {'PKG': './absent'}, {'PKG': './no-tests'}, {'RUN': ''}):
                with self.subTest(variables=variables):
                    result = subprocess.run(cmd, env=dict(env, **variables), capture_output=True)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertEqual(result.stdout, b'')
            workspace.write_text(str(root / 'different-worktree'))
            result = subprocess.run(cmd, env=env, text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('make test-vm-prepare', result.stderr)
            workspace.write_text(str(root))
            base.unlink()
            result = subprocess.run(cmd, env=env, text=True, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('make test-vm-prepare', result.stderr)


if __name__ == '__main__':
    unittest.main()
