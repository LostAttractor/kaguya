// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

// Command capture renders real Kaguya Moon TUI and CLI diagnostic keyframes
// into ANSI JSON files consumed by hack/docs/demos/render-terminal.mts.
package main

import (
	"encoding/json/v2"
	"fmt"
	"os"
)

type Frame struct {
	ANSI string `json:"ansi"`
	Hold int    `json:"hold"` // duration in tick units (configured via render-terminal.mts --tick-ms)
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "usage: %s <tui|cli> <output.json>\n", os.Args[0])
		os.Exit(2)
	}
	mode, outPath := os.Args[1], os.Args[2]

	var (
		frames []Frame
		err    error
	)
	switch mode {
	case "tui":
		frames, err = captureTUI()
	case "cli":
		frames, err = captureCLI()
	default:
		fmt.Fprintf(os.Stderr, "unknown capture mode %q (want tui or cli)\n", mode)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "capture %s: %v\n", mode, err)
		os.Exit(1)
	}

	data, err := json.Marshal(frames)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal %s frames: %v\n", mode, err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("Wrote %d %s keyframes to %s\n", len(frames), mode, outPath)
}
