// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package cmd

import "github.com/LostAttractor/kaguya/client/cli"

func init() {
	rootCmd.AddCommand(cli.NewStatusCommand(), cli.NewUICommand(), cli.NewObserveCommand(), cli.NewSelectorCommand(), cli.NewExplainCommand(), cli.NewClientCommand(), cli.NewCertificateCommand(), cli.NewPprofCommand(), cli.NewOperationCommand())
}
