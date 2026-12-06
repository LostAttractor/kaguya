/*
 * SPDX-License-Identifier: AGPL-3.0-only
 * Copyright (c) 2022-2026, kaguyauniverse Organization <kaguya@v2raya.org>
 */

package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/common/resource"
)

func writeConfigFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMergerSyntaxErrorPreservesLocationWithoutSecrets(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	child := filepath.Join(dir, "nodes.kaguya")
	writeConfigFile(t, entry, "include { nodes.kaguya }\n")
	writeConfigFile(t, child, "node {\n 'trojan://password-secret@example.com:443' (\n}\n")
	_, _, err := NewMerger(entry).Merge()
	if err == nil || !strings.Contains(err.Error(), child) || !strings.Contains(err.Error(), "line 3:") {
		t.Fatalf("merger error lost file or line location: %v", err)
	}
	if strings.Contains(err.Error(), "password-secret") || strings.Contains(err.Error(), "trojan://") {
		t.Fatalf("merger error leaked configuration: %v", err)
	}
}

func TestMergerInvalidIncludeDoesNotEchoConfiguration(t *testing.T) {
	entry := filepath.Join(t.TempDir(), "config.kaguya")
	writeConfigFile(t, entry, "include { nested { api_key: 'password-secret' } }\n")
	_, _, err := NewMerger(entry).Merge()
	if err == nil || !strings.Contains(err.Error(), entry) || !strings.Contains(err.Error(), "expected a configuration file path or glob pattern") {
		t.Fatalf("invalid include error lost its source or guidance: %v", err)
	}
	if strings.Contains(err.Error(), "password-secret") || strings.Contains(err.Error(), "api_key") {
		t.Fatalf("invalid include error exposed configuration: %v", err)
	}
}

func TestMergerSupportsAbsoluteIncludeWithinEntryDirectory(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "config.d", "global.kaguya")
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, child, "global {}\n")
	writeConfigFile(t, entry, fmt.Sprintf("include {\n%s\n}\nrouting { fallback: direct }\n", child))
	t.Chdir(dir)

	merger := NewMerger(filepath.Join(".", "config.kaguya"))
	if !filepath.IsAbs(merger.entry) || merger.entry != filepath.Clean(merger.entry) || merger.entryDir != filepath.Clean(dir) {
		t.Fatalf("merger paths were not normalized: entry=%q entryDir=%q", merger.entry, merger.entryDir)
	}
	sections, entries, err := merger.Merge()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !filepath.IsAbs(entry) || entry != filepath.Clean(entry) {
			t.Fatalf("entry path was not normalized: %q", entry)
		}
	}
	if _, err := New(sections); err != nil {
		t.Fatal(err)
	}
}

func TestMergerRejectsAbsoluteIncludeOutsideEntryDirectory(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.kaguya")
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, outside, "global {}\n")
	writeConfigFile(t, entry, fmt.Sprintf("include {\n%s\n}\nrouting { fallback: direct }\n", outside))

	if _, _, err := NewMerger(entry).Merge(); err == nil {
		t.Fatal("include outside the entry directory was accepted")
	}
}

func TestMergerRejectsRelativeParentInclude(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "config")
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, filepath.Join(base, "outside.kaguya"), "global {}\n")
	writeConfigFile(t, entry, "include { ../outside.kaguya }\nrouting { fallback: direct }\n")

	if _, _, err := NewMerger(entry).Merge(); err == nil {
		t.Fatal("relative parent include was accepted")
	}
}

func TestMergerPreservesRelativeIncludes(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, filepath.Join(dir, "config.d", "global.kaguya"), "global {}\n")
	writeConfigFile(t, entry, "include { config.d/*.kaguya }\nrouting { fallback: direct }\n")

	sections, _, err := NewMerger(entry).Merge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(sections); err != nil {
		t.Fatal(err)
	}
}

func TestMergerAllowsDotDotPrefixedPathComponent(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, filepath.Join(dir, "..foo", "global.kaguya"), "global {}\n")
	writeConfigFile(t, entry, "include { ..foo/*.kaguya }\nrouting { fallback: direct }\n")

	sections, _, err := NewMerger(entry).Merge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(sections); err != nil {
		t.Fatal(err)
	}
}

func TestMergerRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, filepath.Join(outside, "global.kaguya"), "global {}\n")
	if err := os.Symlink(outside, filepath.Join(dir, "config.d")); err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, entry, "include { config.d/*.kaguya }\nrouting { fallback: direct }\n")

	if _, _, err := NewMerger(entry).Merge(); err == nil {
		t.Fatal("include through a symlink outside the entry directory was accepted")
	}
}

func TestMergerAllowsSymlinkWithinEntryDirectory(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, filepath.Join(dir, "config.d", "global.kaguya"), "global {}\n")
	if err := os.Symlink(filepath.Join("config.d", "global.kaguya"), filepath.Join(dir, "global.kaguya")); err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, entry, "include { global.kaguya }\nrouting { fallback: direct }\n")

	sections, _, err := NewMerger(entry).Merge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(sections); err != nil {
		t.Fatal(err)
	}
}

func TestMergerAllowsAbsoluteSymlinkWithinEntryDirectory(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	child := filepath.Join(dir, "config.d", "global.kaguya")
	writeConfigFile(t, child, "global {}\n")
	if err := os.Symlink(child, filepath.Join(dir, "global.kaguya")); err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, entry, "include { global.kaguya }\nrouting { fallback: direct }\n")

	sections, _, err := NewMerger(entry).Merge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(sections); err != nil {
		t.Fatal(err)
	}
}

func TestMergerAllowsEntrySymlinkOutsideEntryDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "generated.kaguya")
	writeConfigFile(t, filepath.Join(dir, "global.kaguya"), "global {}\n")
	writeConfigFile(t, target, "include { global.kaguya }\nrouting { fallback: direct }\n")
	entry := filepath.Join(dir, "config.kaguya")
	if err := os.Symlink(target, entry); err != nil {
		t.Fatal(err)
	}

	sections, _, err := NewMerger(entry).Merge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(sections); err != nil {
		t.Fatal(err)
	}
}

func TestMergerIncludesEachFileOnce(t *testing.T) {
	for _, test := range []struct {
		name, includes, extraSections string
		want                          []string
		files                         int
	}{
		{name: "duplicate", includes: "shared.kaguya shared.kaguya", want: []string{"root", "shared"}, files: 2},
		{name: "normalized duplicate", includes: "shared.kaguya ./shared.kaguya", want: []string{"root", "shared"}, files: 2},
		{name: "normalized duplicate glob", includes: "s*.kaguya ./s*.kaguya s*.kaguya", want: []string{"root", "shared"}, files: 2},
		{name: "overlapping glob", includes: "shared.kaguya s*.kaguya", want: []string{"root", "shared"}, files: 2},
		{name: "diamond", includes: "left.kaguya right.kaguya shared.kaguya", want: []string{"root", "left", "shared", "right"}, files: 4},
		{name: "repeated sections", includes: "left.kaguya", extraSections: "global { lan_interface: second }\ninclude { right.kaguya }\n", want: []string{"root", "second", "left", "shared", "right"}, files: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			entry := filepath.Join(dir, "config.kaguya")
			writeConfigFile(t, entry, "include { "+test.includes+" }\nglobal { lan_interface: root }\n"+test.extraSections+"routing { fallback: direct }\n")
			writeConfigFile(t, filepath.Join(dir, "shared.kaguya"), "global { lan_interface: shared }\n")
			writeConfigFile(t, filepath.Join(dir, "left.kaguya"), "include { shared.kaguya }\nglobal { lan_interface: left }\n")
			writeConfigFile(t, filepath.Join(dir, "right.kaguya"), "include { shared.kaguya }\nglobal { lan_interface: right }\n")
			merger := NewMerger(entry)
			for range 2 {
				sections, entries, err := merger.Merge()
				if err != nil {
					t.Fatal(err)
				}
				conf, err := New(sections)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(conf.Global.LanInterface, test.want) || len(entries) != test.files {
					t.Fatalf("interfaces = %v, files = %v; want %v in %d files", conf.Global.LanInterface, entries, test.want, test.files)
				}
			}
		})
	}
}

func TestMergerPreservesEmptySections(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, entry, "include { child.kaguya }\nglobal {}\ngroup {}\ngroup {}\n")
	writeConfigFile(t, filepath.Join(dir, "child.kaguya"), "node {}\n")
	sections, _, err := NewMerger(entry).Merge()
	if err != nil || len(sections) != 4 {
		t.Fatalf("empty sections: count=%d error=%v", len(sections), err)
	}
	for _, section := range sections {
		if section.Name == "include" {
			continue
		}
		if len(section.Items) != 0 || (section.Items == nil) != (section.Name == "global") {
			t.Fatalf("wrong empty items for section %q: %#v", section.Name, section.Items)
		}
	}
}

func TestMergerPreservesCircularIncludeDetection(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	child := filepath.Join(dir, "config.d", "child.kaguya")
	writeConfigFile(t, child, "include { config.kaguya ./config.kaguya }\n")
	writeConfigFile(t, entry, "include { config.d/child.kaguya ./config.d/*.kaguya config.d/*.kaguya }\nglobal {}\nrouting { fallback: direct }\n")

	merger := NewMerger(entry)
	if _, _, err := merger.Merge(); !errors.Is(err, ErrCircularInclude) {
		t.Fatalf("error = %v, want ErrCircularInclude", err)
	}
	writeConfigFile(t, child, "global { lan_interface: child }\n")
	sections, entries, err := merger.Merge()
	if err != nil || len(entries) != 2 {
		t.Fatalf("retry after a cycle: files=%v error=%v", entries, err)
	}
	conf, err := New(sections)
	if err != nil {
		t.Fatal(err)
	}
	if got := conf.Global.LanInterface; !slices.Equal(got, []string{"child"}) {
		t.Fatalf("retry interfaces = %v, want [child]", got)
	}
}

func TestMergerCountsDistinctFilesAtLimit(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, entry, "include { parts/*.kaguya parts/0000.kaguya }\nrouting { fallback: direct }\n")
	for i := range maxConfigFiles - 1 {
		content := ""
		if i == 0 {
			content = "global {}\n"
		} else if i == maxConfigFiles-2 {
			content = "include { parts/0000.kaguya }\n"
		}
		writeConfigFile(t, filepath.Join(dir, "parts", fmt.Sprintf("%04d.kaguya", i)), content)
	}
	if _, entries, err := Load(entry); err != nil || len(entries) != maxConfigFiles {
		t.Fatalf("Load at file limit: %d entries, %v", len(entries), err)
	}
	writeConfigFile(t, filepath.Join(dir, "parts", "extra.kaguya"), "")
	if _, _, err := Load(entry); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("Load over file limit error = %v, want file limit", err)
	}
}

func TestMergerRejectsExcessiveIncludeDepth(t *testing.T) {
	dir := t.TempDir()
	for depth := 0; depth <= maxIncludeDepth+1; depth++ {
		path := filepath.Join(dir, fmt.Sprintf("%d.kaguya", depth))
		content := "global {}\n"
		if depth <= maxIncludeDepth {
			content = fmt.Sprintf("include { %d.kaguya }\n", depth+1)
		}
		writeConfigFile(t, path, content)
	}
	if _, _, err := NewMerger(filepath.Join(dir, "0.kaguya")).Merge(); err == nil || !strings.Contains(err.Error(), "depth exceeds") {
		t.Fatalf("Merge deep include error = %v, want depth limit", err)
	}
}

func TestMergeEntryCountsBytesAcrossReads(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	child := filepath.Join(dir, "child.kaguya")
	writeConfigFile(t, entry, "#x")
	writeConfigFile(t, child, "#y")
	merge := configMerge{Merger: NewMerger(entry), mergedBytes: maxMergedConfigSize - 2}
	defer func() {
		if merge.opener != nil {
			_ = merge.opener.Close()
		}
	}()
	if _, err := merge.readEntry(t.Context(), entry); err != nil {
		t.Fatalf("read at merged byte limit: %v", err)
	}
	if _, err := merge.readEntry(t.Context(), child); err == nil || !strings.Contains(err.Error(), "merged configuration exceeds") {
		t.Fatalf("read over merged byte limit: %v", err)
	}
}

func TestUnsqueezeEntriesEnforcesFileLimit(t *testing.T) {
	dir := t.TempDir()
	writeConfigFile(t, filepath.Join(dir, "a.kaguya"), "global {}\n")
	writeConfigFile(t, filepath.Join(dir, "b.kaguya"), "global {}\n")
	if _, err := unsqueezeEntries([]string{filepath.Join(dir, "*.kaguya")}, 1); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("unsqueezeEntries error = %v, want file limit", err)
	}
}

func TestUnsqueezeEntriesPreservesGlobOrderingWithoutDuplicates(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.kaguya")
	b := filepath.Join(dir, "nested", "b.kaguya")
	writeConfigFile(t, a, "global {}\n")
	writeConfigFile(t, b, "global {}\n")
	writeConfigFile(t, filepath.Join(dir, "nested", "ignored.txt"), "ignored\n")

	nestedPattern := filepath.Join(dir, "*", "*.kaguya")
	got, err := unsqueezeEntries([]string{b, nestedPattern, filepath.Join(dir, "*.kaguya"), nestedPattern}, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{b, a}
	if !slices.Equal(got, want) {
		t.Fatalf("unsqueezeEntries = %v, want %v", got, want)
	}
}

func BenchmarkUnsqueezeEntriesRepeatedPatterns(b *testing.B) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.kaguya"), nil, 0600); err != nil {
		b.Fatal(err)
	}
	for _, count := range []int{1, 100} {
		b.Run(fmt.Sprintf("patterns=%d", count), func(b *testing.B) {
			patterns := make([]string, count)
			for i := range patterns {
				patterns[i] = filepath.Join(dir, "*.kaguya")
			}
			for b.Loop() {
				entries, err := unsqueezeEntries(patterns, 1)
				if err != nil || len(entries) != 1 {
					b.Fatalf("unsqueezeEntries = %v, %v; want one file", entries, err)
				}
			}
		})
	}
}

func TestUnsqueezeEntriesAllowsExactFileLimit(t *testing.T) {
	dir := t.TempDir()
	writeConfigFile(t, filepath.Join(dir, "b.kaguya"), "global {}\n")
	writeConfigFile(t, filepath.Join(dir, "a.kaguya"), "global {}\n")
	got, err := unsqueezeEntries([]string{filepath.Join(dir, "*.kaguya")}, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "a.kaguya"), filepath.Join(dir, "b.kaguya")}
	if !slices.Equal(got, want) {
		t.Fatalf("unsqueezeEntries = %v, want %v", got, want)
	}
}

func TestLoadContextFreezesFilesAndIncludeSelection(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "config.kaguya")
	child := filepath.Join(dir, "parts", "global.kaguya")
	writeConfigFile(t, entry, "include { parts/*.kaguya future/*.kaguya }\nrouting { fallback:direct }\n")
	writeConfigFile(t, child, "global { log_level: info }\n")
	ctx, inputs := resource.WithInputRecording(t.Context())
	want, files, err := LoadContext(ctx, entry)
	if err != nil || len(files) != 2 {
		t.Fatalf("capture: files=%v error=%v", files, err)
	}
	var encoded bytes.Buffer
	if err := inputs.Encode(&encoded); err != nil {
		t.Fatal(err)
	}
	saved, err := resource.DecodeInputs(&encoded)
	if err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, entry, "invalid replacement")
	writeConfigFile(t, child, "global { log_level: warn }\n")
	writeConfigFile(t, filepath.Join(dir, "parts", "new.kaguya"), "invalid new include")
	writeConfigFile(t, filepath.Join(dir, "future", "new.kaguya"), "invalid previously unmatched include")
	replay := resource.WithInputReplay(t.Context(), saved)
	for _, remove := range []bool{false, true} {
		if remove {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
		}
		got, selected, err := LoadContext(replay, entry)
		if err != nil || !reflect.DeepEqual(got, want) || !slices.Equal(slices.Sorted(slices.Values(files)), slices.Sorted(slices.Values(selected))) {
			t.Fatalf("remove=%v replay changed config or discovered files: files=%v error=%v", remove, selected, err)
		}
	}
	if _, _, err := LoadContext(resource.WithInputReplay(t.Context(), nil), entry); !errors.Is(err, resource.ErrInputReplay) {
		t.Fatalf("missing input tried live directory: %v", err)
	}
}

func TestConfigPathsAndGlobPreserveNonUTF8Bytes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "parent-\xff")
	entry := filepath.Join(dir, "config-\xfe.kaguya")
	first := filepath.Join(dir, "parts", "part-\xff.kaguya")
	second := filepath.Join(dir, "parts", "part-\xfe.kaguya")
	writeConfigFile(t, entry, "include { parts/*.kaguya absent/*.kaguya }\n")
	writeConfigFile(t, first, "global { log_level: info }\n")
	writeConfigFile(t, second, "routing { fallback: direct }\n")
	want, files, err := Load(entry)
	if err != nil || len(files) != 3 {
		t.Fatalf("live non-UTF-8 paths: %q, %v", files, err)
	}
	expected := []string{entry, first, second}
	slices.Sort(expected)
	slices.Sort(files)
	if !slices.Equal(files, expected) {
		t.Fatalf("glob changed raw paths: %q", files)
	}
	record, inputs := resource.WithInputRecording(t.Context())
	got, _, err := LoadContext(record, entry)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("record non-UTF-8 paths: %v", err)
	}
	var encoded bytes.Buffer
	if err := inputs.Encode(&encoded); err != nil {
		t.Fatal(err)
	}
	saved, err := resource.DecodeInputs(&encoded)
	if err != nil {
		t.Fatal(err)
	}
	writeConfigFile(t, entry, "invalid replacement")
	writeConfigFile(t, filepath.Join(dir, "parts", "unexpected-\xfd.kaguya"), "invalid new include")
	replay := resource.WithInputReplay(t.Context(), saved)
	for _, remove := range []bool{false, true} {
		if remove {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
		}
		got, selected, err := LoadContext(replay, entry)
		slices.Sort(selected)
		if err != nil || !reflect.DeepEqual(got, want) || !slices.Equal(selected, expected) {
			t.Fatalf("remove=%v changed frozen config/empty includes: %q, %v", remove, selected, err)
		}
	}
}

type cancelConfigReadContext struct {
	context.Context
	cancel context.CancelFunc
}

func (c *cancelConfigReadContext) Err() error {
	err := c.Context.Err()
	c.cancel() // Model cancellation immediately after the file read's first check.
	return err
}

func TestLiveConfigLoadHonorsCancellationDuringMerge(t *testing.T) {
	entry := filepath.Join(t.TempDir(), "config.kaguya")
	writeConfigFile(t, entry, "global {}\nrouting { fallback: direct }")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = &cancelConfigReadContext{Context: ctx, cancel: cancel}
	if _, _, err := LoadContext(ctx, entry); !errors.Is(err, context.Canceled) {
		t.Fatalf("live merge returned a configuration after cancellation: %v", err)
	}
}

func TestRecordingPreservesConfigPermissionAndSizeChecks(t *testing.T) {
	entry := filepath.Join(t.TempDir(), "config.kaguya")
	writeConfigFile(t, entry, "global {}\nrouting { fallback:direct }")
	if err := os.Chmod(entry, 0644); err != nil {
		t.Fatal(err)
	}
	ctx, _ := resource.WithInputRecording(t.Context())
	if _, _, err := LoadContext(ctx, entry); err == nil || !strings.Contains(err.Error(), "permissions") {
		t.Fatalf("recording accepted insecure config: %v", err)
	}
	if err := os.Chmod(entry, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(entry, maxConfigFileSize+1); err != nil {
		t.Fatal(err)
	}
	ctx, _ = resource.WithInputRecording(t.Context())
	if _, _, err := LoadContext(ctx, entry); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("recording accepted oversized config: %v", err)
	}
}

func TestMergerErrorsOnUnreadableGlobDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permission checks")
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "config.d")
	writeConfigFile(t, filepath.Join(sub, "extra.kaguya"), "global { lan_interface: eth0 }\n")
	entry := filepath.Join(dir, "config.kaguya")
	writeConfigFile(t, entry, "include { config.d/*.kaguya }\nrouting { fallback: direct }\n")
	if err := os.Chmod(sub, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0700) })
	if _, _, err := NewMerger(entry).Merge(); err == nil {
		t.Fatal("Merge silently ignored unreadable include directory")
	}
}
