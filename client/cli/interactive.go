// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/LostAttractor/kaguya/pkg/clitable"
	"github.com/LostAttractor/kaguya/pkg/terminaltext"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const (
	minWatchInterval     = 250 * time.Millisecond
	defaultWatchInterval = 2 * time.Second
)

var errSelectionCanceled = errors.New("selection canceled")

func envTruthy(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isNonInteractiveEnv() bool {
	if envTruthy("KAGUYA_NON_INTERACTIVE") || envTruthy("CI") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb")
}

func isReaderTTY(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func isWriterTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// isInteractiveSession reports whether the command may prompt on stdin/stdout.
// Automation environments (CI, KAGUYA_NON_INTERACTIVE, TERM=dumb, --non-interactive,
// or non-TTY pipes) always return false so scripts never hang waiting for input.
func isInteractiveSession(cmd *cobra.Command, nonInteractive bool) bool {
	if nonInteractive || isNonInteractiveEnv() {
		return false
	}
	if raw, _ := cmd.Flags().GetBool("json"); raw {
		return false
	}
	return isReaderTTY(cmd.InOrStdin()) && isWriterTTY(cmd.OutOrStdout())
}

// runWatchLoop renders frames immediately and then on each interval until ctx
// is canceled (Ctrl+C). When clearScreen is true (TTY non-JSON mode), each
// frame is buffered first and written with ANSI cursor-home + clear-to-end so
// live dashboards update without flicker.
func runWatchLoop(ctx context.Context, w io.Writer, interval time.Duration, clearScreen bool, render func(context.Context, io.Writer) error) error {
	if interval < minWatchInterval {
		return fmt.Errorf("--interval must be at least %s", minWatchInterval)
	}
	ctx, stop := withInterruptContext(ctx)
	defer stop()

	draw := func() error {
		if !clearScreen {
			return render(ctx, w)
		}
		var buf bytes.Buffer
		buf.WriteString("\x1b[H\x1b[2J")
		if err := render(ctx, &buf); err != nil {
			return err
		}
		_, err := w.Write(buf.Bytes())
		return err
	}

	if err := draw(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := draw(); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
	}
}

type pickerOption struct {
	Value  string
	Label  string
	Detail string
	Active bool
}

// readPromptLine reads one line without buffering past '\n', so sequential
// prompts on the same io.Reader never consume subsequent lines.
func readPromptLine(r io.Reader) (string, error) {
	var buf []byte
	var b [1]byte
	for {
		n, err := r.Read(b[:])
		if n > 0 {
			if b[0] == '\n' {
				return string(buf), nil
			}
			if b[0] != '\r' {
				buf = append(buf, b[0])
			}
		}
		if err != nil {
			return string(buf), err
		}
	}
}

// promptSelect displays an interactive numbered and filterable picker on out
// and reads choices from in. Users can enter a 1-based number, press Enter for
// defaultIdx, type a substring to narrow the list, or enter 'q' to cancel.
func promptSelect(in io.Reader, out io.Writer, title string, options []pickerOption, defaultIdx int, theme clitable.Theme) (pickerOption, error) {
	if len(options) == 0 {
		return pickerOption{}, errors.New("no options available")
	}
	candidates := options
	curDefault := defaultIdx

	for {
		fmt.Fprintln(out, theme.Section(terminaltext.Compact(title)))
		for i, opt := range candidates {
			marker := "  "
			if opt.Active {
				marker = theme.OK("● ")
			} else if i == curDefault {
				marker = theme.Accent("› ")
			}
			line := fmt.Sprintf("  %s%2d) %s", marker, i+1, terminaltext.Compact(opt.Label))
			if opt.Detail != "" {
				line += "  " + theme.Dim(terminaltext.Compact(opt.Detail))
			}
			fmt.Fprintln(out, line)
		}
		hint := fmt.Sprintf("Select [1-%d], type filter text, or 'q' to cancel", len(candidates))
		if curDefault >= 0 && curDefault < len(candidates) {
			hint = fmt.Sprintf("Select [1-%d] (Enter=%d), type filter text, or 'q' to cancel", len(candidates), curDefault+1)
		}
		fmt.Fprintf(out, "%s: ", theme.Dim(hint))

		raw, err := readPromptLine(in)
		if err != nil && (!errors.Is(err, io.EOF) || strings.TrimSpace(raw) == "") {
			return pickerOption{}, errSelectionCanceled
		}
		input := strings.TrimSpace(raw)
		if input == "" {
			if curDefault >= 0 && curDefault < len(candidates) {
				return candidates[curDefault], nil
			}
			if len(candidates) == 1 {
				return candidates[0], nil
			}
			continue
		}
		if strings.EqualFold(input, "q") || strings.EqualFold(input, "quit") || strings.EqualFold(input, "cancel") {
			return pickerOption{}, errSelectionCanceled
		}
		if n, numErr := strconv.Atoi(input); numErr == nil {
			if n >= 1 && n <= len(candidates) {
				return candidates[n-1], nil
			}
			fmt.Fprintf(out, "%s\n", theme.Warn(fmt.Sprintf("Invalid selection %d (expected 1-%d).", n, len(candidates))))
			continue
		}
		// Exact match on value or label first.
		for _, opt := range candidates {
			if strings.EqualFold(opt.Value, input) || strings.EqualFold(opt.Label, input) {
				return opt, nil
			}
		}
		// Substring filter.
		needle := strings.ToLower(input)
		var filtered []pickerOption
		for _, opt := range options {
			if strings.Contains(strings.ToLower(opt.Label), needle) ||
				strings.Contains(strings.ToLower(opt.Value), needle) ||
				strings.Contains(strings.ToLower(opt.Detail), needle) {
				filtered = append(filtered, opt)
			}
		}
		switch len(filtered) {
		case 0:
			fmt.Fprintf(out, "%s\n", theme.Warn(fmt.Sprintf("No matches for %q; showing all %d options.", input, len(options))))
			candidates = options
			curDefault = defaultIdx
		case 1:
			return filtered[0], nil
		default:
			candidates = filtered
			curDefault = 0
		}
	}
}
