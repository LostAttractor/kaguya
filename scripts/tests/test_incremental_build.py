#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
"""Check Make's invalidation rules with local compiler and frontend fixtures."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
TOOL = r'''
import json, os, pathlib, shutil, sys
root = pathlib.Path(os.environ['FIXTURE_ROOT'])
name, args = pathlib.Path(sys.argv[0]).name, sys.argv[1:]
def write(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(data)
def record():
    with (root / 'calls.jsonl').open('a') as f:
        f.write(json.dumps([name, *args]) + '\n')
if name == 'node' and args != ['--version']:
    os.execv(os.environ['FIXTURE_NODE'], ['node', *args])
elif name == 'clang' and args == ['-print-prog-name=clang']:
    print(sys.argv[0])
elif name in ('clang', 'llvm-strip', 'node'):
    print((root / 'tool-version').read_text())
elif name == 'go':
    if args[0] == 'env':
        print({'GOARCH': 'amd64', 'GOOS': 'linux', 'GOVERSION': 'go1.27.3'}[args[1]])
    elif args[0] == 'list':
        deps = json.loads(os.environ.get('LIST_DEPS', '{}'))
        print(deps.get(' '.join(args[1:]), 'net'))
    elif args[0] == 'generate':
        record()
        if os.environ.get('FAIL_GENERATE'):
            sys.exit(1)
        if 'control/kern/tests/' in args[1]:
            prefixes = ['control/kern/tests/bpftest_' + target for target in os.environ['BPF_TARGET'].split(',')]
        elif 'control/' in args[1]:
            prefixes = ['control/bpf_bpfel', 'control/bpf_bpfeb', 'internal/bridgeorigin/bpf_bpfel']
            write(root / 'internal/routingabi/abi_generated.go', os.environ['BPF_CFLAGS'])
        else:
            prefixes = ['trace/bpf_x86_bpfel']
        for prefix in prefixes:
            for suffix in ('.go', '.o', '.o.gz'):
                write(root / (prefix + suffix), os.environ['BPF_CFLAGS'])
    elif args[:2] == ['test', '-c']:
        record()
        write(root / args[args.index('-o') + 1], 'fixture')
    elif args[0] == 'test':
        record()
        keys = ('GOCACHE', 'GOWORK', 'GOTOOLCHAIN', 'GOPROXY', 'GONOPROXY', 'CGO_ENABLED')
        print(json.dumps({k: os.environ.get(k) for k in keys}))
        summary = 'ok  \tfixture\t(cached)'
        if '-run=Missing' in args or './onlyUnrelated' in args:
            summary += ' [no tests to run]'
        print(json.dumps({'Action': 'output', 'Output': summary + '\n'}, separators=(',', ':'))
              if '-json' in args else summary)
        sys.exit('./empty/...' in args)
    else:
        raise RuntimeError(args)
elif name == 'pnpm':
    if args[0] == 'install':
        path = root / 'node_modules/.modules.yaml'
        if not path.exists():
            write(path, 'fixture')
    elif args[:2] == ['run', 'build']:
        record()
        if os.environ.get('FAIL_WEB'):
            sys.exit(1)
        output = pathlib.Path(args[2])
        shutil.rmtree(output, ignore_errors=True)
        write(output / 'index.html', 'fixture')
        write(output / 'kaguya-web.json', '{"api_origin":""}')
        write(output / 'assets/app.js', 'fixture')
    else:
        raise RuntimeError(args)
'''


class IncrementalBuildTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix='kaguya-build-')
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        for path in ('Makefile', 'web/Makefile', 'web/tooling/build-state.ts'):
            self.write(path, (ROOT / path).read_text())
        for path in ('go.mod', 'go.sum', '.gitmodules', 'control/control.go',
                     'trace/trace.go', 'control/kern/main.c', 'trace/kern/main.c',
                     'control/kern/tests/bpf_test.go', 'control/kern/tests/bpf_test.c',
                     'kern/headers/nested/header.h', 'cmd/kaguya-bpf-pack/main.go',
                     'web/src/app.ts', 'web/tooling/tool.ts', 'web/tests/test.ts',
                     'web/vite.config.ts', 'web/build.ts',
                     'web/tsconfig.json', 'web/tsconfig.build.json',
                     'pnpm-lock.yaml', 'pnpm-workspace.yaml'):
            self.write(path, '')
        for path in ('package.json', 'web/package.json'):
            self.write(path, '{"type":"module"}')
        self.write('tool-version', 'fixture-1')
        for name in ('go', 'clang', 'llvm-strip', 'node', 'pnpm'):
            self.write('bin/' + name, '#!' + sys.executable + '\n' + TOOL)
            (self.root / 'bin' / name).chmod(0o755)
        self.environment = dict(os.environ, FIXTURE_ROOT=str(self.root), FIXTURE_NODE=shutil.which('node'),
                                PATH=f'{self.root / "bin"}:{os.environ["PATH"]}')
        for name in ('MAKEFLAGS', 'MFLAGS', 'MAKELEVEL', 'CLANG', 'STRIP'):
            self.environment.pop(name, None)

    def write(self, name, text):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

    def make(self, *targets, success=True, **environment):
        result = subprocess.run(['make', '-j4', '--no-print-directory', *targets], cwd=self.root,
                                env=dict(self.environment, **environment), text=True, capture_output=True)
        self.assertEqual(result.returncode == 0, success, result.stdout + result.stderr)
        return result

    def calls(self, tool):
        return [c for line in (self.root / 'calls.jsonl').read_text().splitlines()
                if (c := json.loads(line))[0] == tool]

    def test_package_boundaries_follow_the_go_module(self):
        module = (ROOT / 'go.mod').read_text().splitlines()[0].split()[1]
        for target, query, allowed, forbidden in (
            ('check-boundaries', '-deps ./control', 'client/plugincli', 'internal/daemon'),
            ('client-test', '-deps ./api/... ./client/...', 'api', 'component/network'),
        ):
            with self.subTest(target=target):
                self.make(target, LIST_DEPS=json.dumps({query: f'{module}/{allowed}'}))
                result = self.make(target, success=False, LIST_DEPS=json.dumps({query: f'{module}/{forbidden}'}))
                self.assertIn(f'{module}/{forbidden}', result.stdout)

    def test_local_runs_selected_packages_offline(self):
        result = self.make('test-local', 'PKGS=./one ./two/...', 'TEST_ARGS=-run ^TestSelected$ -v')
        self.assertEqual(self.calls('go'), [
            ['go', 'test', '-mod=readonly', '-short', pattern, '-run', '^TestSelected$', '-v']
            for pattern in ('./one', './two/...')])
        self.assertEqual(json.loads(result.stdout.splitlines()[0]), {
            'GOCACHE': str(self.root / 'build/.cache/go-build'), 'GOWORK': 'off',
            'GOTOOLCHAIN': 'local', 'GOPROXY': 'off', 'GONOPROXY': 'none', 'CGO_ENABLED': '0'})
        self.make('test-local', 'PKGS=./one ./empty/...', success=False)
        self.make('test-local', 'PKGS=', success=False)
        for output in ('', '-json'):
            self.make('test-local', 'PKGS=./one', f'TEST_ARGS=-run=Missing {output}', success=False)
            self.make('test-local', 'PKGS=./onlyUnrelated ./one', f'TEST_ARGS=-run=TestSelected {output}')

    def test_ebpf_sources_options_tools_outputs_and_retry(self):
        self.make('ebpf')
        count = len(self.calls('go'))
        self.make('ebpf')
        self.assertEqual(len(self.calls('go')), count)
        for name in ('kern/headers/nested/header.h', 'control/kern/added.h', 'tool-version'):
            self.write(name, 'changed')
            self.make('ebpf')
            count += 2
            self.assertEqual(len(self.calls('go')), count)
        (self.root / 'control/kern/added.h').unlink()
        self.make('ebpf')
        self.assertEqual(len(self.calls('go')), count + 2)
        self.make('ebpf', 'MAX_DOMAIN_ROUTING_NUM=1234')
        self.assertIn('-DMAX_DOMAIN_ROUTING_NUM=1234', (self.root / 'control/bpf_bpfel.o').read_text())
        (self.root / 'control/bpf_bpfel.o.gz').unlink()
        self.make('ebpf', 'MAX_DOMAIN_ROUTING_NUM=1234')
        self.assertTrue((self.root / 'control/bpf_bpfel.o.gz').exists())
        observer = self.root / 'internal/bridgeorigin/bpf_bpfel.o'
        observer.unlink()
        self.make('ebpf', 'MAX_DOMAIN_ROUTING_NUM=1234')
        self.assertTrue(observer.exists())
        self.make('ebpf', 'GOARCH=386')
        self.assertEqual((self.root / '.build_tags').read_text(), '\n')
        self.assertFalse((self.root / 'trace/bpf_x86_bpfel.go').exists())
        self.make('ebpf', success=False, FAIL_GENERATE='1')
        self.make('ebpf')
        self.assertEqual((self.root / '.build_tags').read_text(), 'trace\n')

    def test_capacity_flags_and_kernel_test_generation(self):
        for capacity in (32, 2048, 65536, 1024):
            with self.subTest(capacity=capacity):
                option = f'MAX_MATCH_SET_LEN={capacity}'
                flags = self.make('print-bpf-capacity-flags', option).stdout.strip()
                self.assertEqual(len(flags.split()), 5)
                self.assertIn(f'-DMAX_MATCH_SET_LEN={capacity}', flags.split())
                self.make('ebpf-test-build', option)
                for name in ('internal/routingabi/abi_generated.go', 'control/bpf_bpfel.o',
                             'control/kern/tests/bpftest_bpfel.o'):
                    self.assertIn(f'-DMAX_MATCH_SET_LEN={capacity}', (self.root / name).read_text())
                command = self.calls('go')[-1]
                self.assertEqual(command[1:3], ['test', '-c'])
                self.assertNotIn('-ldflags', command)
        for capacity in ('0', '31', '33', '65568', '032', 'abc'):
            with self.subTest(invalid_capacity=capacity):
                self.make('print-bpf-capacity-flags', f'MAX_MATCH_SET_LEN={capacity}', success=False)

    def test_kernel_test_inputs_outputs_and_retry(self):
        def generations(*options, **environment):
            before = len(self.calls('go'))
            self.make('ebpf-test-build', *options, **environment)
            calls = self.calls('go')[before:]
            self.assertEqual(calls[-1][1:3], ['test', '-c'])
            return [c[2] for c in calls if c[1] == 'generate']

        self.make('ebpf-test-build')
        test_source = './control/kern/tests/bpf_test.go'
        self.assertEqual(generations(), [])
        self.write('control/kern/tests/route_test.go', 'changed Go fixture')
        self.assertEqual(generations(), [])
        for path in ('control/kern/tests/bpf_test.c', 'control/kern/tests/nested/added.h',
                     'control/kern/tests/bpf_test.go'):
            self.write(path, 'changed C fixture or go:generate directive')
            self.assertEqual(generations(), [test_source])
        (self.root / 'control/kern/tests/nested/added.h').unlink()
        self.assertEqual(generations(), [test_source])
        for extension in ('go', 'o'):
            (self.root / f'control/kern/tests/bpftest_bpfeb.{extension}').unlink()
            self.assertEqual(generations(), [test_source])
        self.write('control/kern/main.c', 'changed production input')
        all_sources = ['./control/control.go', './trace/trace.go', test_source]
        self.assertEqual(generations(), all_sources)
        self.assertEqual(generations('TARGET=bpfel'), all_sources)
        self.assertFalse((self.root / 'control/kern/tests/bpftest_bpfeb.go').exists())
        self.write('control/kern/tests/bpf_test.c', 'failed build')
        self.make('ebpf-test-build', 'TARGET=bpfel', success=False, FAIL_GENERATE='1')
        self.assertEqual(generations('TARGET=bpfel'), [test_source])
        self.assertEqual(generations('TARGET=bpfel'), [])

    def test_web_sources_destination_outputs_copy_and_retry(self):
        self.make('web-assets')
        index = self.root / 'internal/webui/assets/index.html'
        modified = index.stat().st_mtime_ns
        for name in ('web/tests/test.ts', 'web/tsconfig.node.json', 'web/tooling/generate-api-types.ts',
                     'web/.env.local', 'web/local draft.md'):
            self.write(name, 'test changes only')
        self.make('web-assets', KAGUYA_API_URL='not-an-origin', NODE_ENV='development')
        self.assertEqual(len(self.calls('pnpm')), 1)
        self.assertEqual(index.stat().st_mtime_ns, modified)
        for name in ('web/src/app.ts', 'web/src/added file.ts', 'web/tooling/tool.ts', 'web/tsconfig.build.json'):
            self.write(name, 'changed')
            self.make('web-assets')
        (self.root / 'web/src/added file.ts').unlink()
        self.make('web-assets')
        self.assertEqual(len(self.calls('pnpm')), 6)
        index.unlink()
        self.make('web-assets')
        self.assertTrue(index.exists())
        self.assertEqual(len(self.calls('pnpm')), 6)
        (self.root / 'build/web/assets/app.js').unlink()
        self.make('web-assets')
        self.assertEqual(len(self.calls('pnpm')), 7)
        self.make('web-assets', 'WEB_OUTPUT=build/other')
        self.assertTrue((self.root / 'build/other/index.html').exists())
        self.make('web-assets', success=False, FAIL_WEB='1')
        self.make('web-assets')
        shutil.rmtree(self.root / 'node_modules')
        self.make('web-assets')
        self.assertTrue((self.root / 'node_modules/.modules.yaml').exists())

    def test_web_build_repairs_modified_and_extra_outputs_before_embedding(self):
        self.make('web-assets')
        for change in ('config', 'extra file', 'symlink'):
            with self.subTest(change=change):
                path = self.root / 'build/web/.local-marker'
                if change == 'config':
                    self.write('build/web/kaguya-web.json', '{"api_origin":"https://local.example"}')
                elif change == 'symlink':
                    path.symlink_to(self.root / 'tool-version')
                else:
                    path.write_text('local marker')
                self.make('web-assets')
                for base in ('build/web', 'internal/webui/assets'):
                    self.assertEqual((self.root / base / 'kaguya-web.json').read_text(), '{"api_origin":""}')
                    self.assertFalse(os.path.lexists(self.root / base / '.local-marker'))


if __name__ == '__main__':
    unittest.main()
