// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import "testing"

func TestScriptUsesPersistentStore(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   bool
	}{
		{name: "direct read", source: `const v = $persistentStore.read("k");`, want: true},
		{name: "optional chaining write", source: `$persistentStore?.write?.("k", "v");`, want: true},
		{name: "bracket read", source: `$persistentStore["read"]("k");`, want: true},
		{name: "bracket single quote write", source: `$persistentStore['write']("k", "v");`, want: true},
		{name: "regex with single quote before call", source: `const s = body.replace(/'/g, ""); $persistentStore.read("k");`, want: true},
		{name: "regex with double quote and slash in class", source: `const re = /["'/]/g; $persistentStore.write("k", s);`, want: true},
		{name: "template literal interpolation", source: "const h = `token=${$persistentStore.read(\"k\")}`;", want: true},
		{name: "nested braces inside template interpolation", source: "const h = `${(() => { return $persistentStore.read('k'); })()}`;", want: true},
		{name: "division followed by string", source: `const x = a / b; const y = "$persistentStore.read('k')";`, want: false},
		{name: "line comment", source: `// $persistentStore.read("k")`, want: false},
		{name: "block comment", source: `/* $persistentStore.write("k", "v") */`, want: false},
		{name: "string literal", source: `const s = "$persistentStore.read('k')";`, want: false},
		{name: "plain template literal", source: "const s = `$persistentStore.read('k')`;", want: false},
		{name: "member property access", source: `other.$persistentStore.read("k");`, want: false},
		{name: "member property with whitespace", source: `other . $persistentStore.read("k");`, want: false},
		{name: "suffixed identifier", source: `foo$persistentStore.read("k");`, want: false},
		{name: "mismatched bracket quotes", source: `$persistentStore['read"]("k");`, want: false},
		{name: "hyphenated bracket key", source: `$persistentStore["read-only"]("k");`, want: false},
		{name: "feature detection without call", source: `if (typeof $persistentStore.read === "function") {}`, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := scriptUsesPersistentStore(tc.source); got != tc.want {
				t.Fatalf("scriptUsesPersistentStore(%q) = %v, want %v", tc.source, got, tc.want)
			}
		})
	}
}
