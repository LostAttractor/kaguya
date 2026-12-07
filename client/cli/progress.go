// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cli

import (
	"github.com/LostAttractor/kaguya/client/progress"
	"github.com/spf13/cobra"
)

func startProgress(cmd *cobra.Command, message string) *progress.Spinner {
	if raw, _ := cmd.Flags().GetBool("json"); raw {
		return new(progress.Spinner)
	}
	if nonInt, _ := cmd.Flags().GetBool("non-interactive"); nonInt || isNonInteractiveEnv() {
		return new(progress.Spinner)
	}
	return progress.Start(cmd.ErrOrStderr(), message)
}

// WithProgress displays terminal feedback while work waits for the API. Work
// must return before printing results or prompting for input. JSON mode is quiet.
func WithProgress[T any](cmd *cobra.Command, message string, work func() (T, error)) (T, error) {
	spinner := startProgress(cmd, message)
	defer spinner.Stop()
	return work()
}
