#!/usr/bin/env node
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const DEMOS_DIR = dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = resolve(DEMOS_DIR, "../../..");
const ASSETS_DIR = resolve(REPO_ROOT, "build/demos");
const WEB_DIR = resolve(REPO_ROOT, "web");

const ALL_TARGETS = ["pancake", "mitm", "tui", "cli"];

function printHelp() {
  console.log(`Usage: node hack/docs/demos/generate.mjs [options]

Regenerates animated 60fps WebP demos in build/demos/ (and optional MP4 exports).

Options:
  --only <list>        Comma-separated targets: pancake,mitm,tui,cli (default: all)
  --out-dir <dir>      Output directory for WebP files (default: build/demos)
  --mp4-dir <dir>      Also export 60fps H.264 MP4 files into <dir>
  --preview-dir <dir>  Save keyframe preview PNGs into <dir>
  --web-dist <dir>     Reuse a pre-built web/dist bundle for pancake
  --theme <dark|light> Color mode for pancake recording (default: dark)
  -h, --help           Show this help message
`);
}

function parseCli(argv) {
  const opts = {
    only: ALL_TARGETS,
    outDir: ASSETS_DIR,
    mp4Dir: undefined,
    previewDir: undefined,
    webDist: undefined,
    theme: "dark",
    help: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "-h" || arg === "--help") {
      opts.help = true;
    } else if (arg === "--only" && argv[i + 1]) {
      opts.only = argv[++i].split(",").map(s => s.trim()).filter(Boolean);
    } else if (arg.startsWith("--only=")) {
      opts.only = arg.slice("--only=".length).split(",").map(s => s.trim()).filter(Boolean);
    } else if (arg === "--out-dir" && argv[i + 1]) {
      opts.outDir = resolve(argv[++i]);
    } else if (arg.startsWith("--out-dir=")) {
      opts.outDir = resolve(arg.slice("--out-dir=".length));
    } else if (arg === "--mp4-dir" && argv[i + 1]) {
      opts.mp4Dir = resolve(argv[++i]);
    } else if (arg.startsWith("--mp4-dir=")) {
      opts.mp4Dir = resolve(arg.slice("--mp4-dir=".length));
    } else if (arg === "--preview-dir" && argv[i + 1]) {
      opts.previewDir = resolve(argv[++i]);
    } else if (arg.startsWith("--preview-dir=")) {
      opts.previewDir = resolve(arg.slice("--preview-dir=".length));
    } else if (arg === "--web-dist" && argv[i + 1]) {
      opts.webDist = resolve(argv[++i]);
    } else if (arg.startsWith("--web-dist=")) {
      opts.webDist = resolve(arg.slice("--web-dist=".length));
    } else if (arg === "--theme" && argv[i + 1]) {
      opts.theme = argv[++i];
    } else if (arg.startsWith("--theme=")) {
      opts.theme = arg.slice("--theme=".length);
    } else {
      throw new Error(`Unknown argument: ${arg}`);
    }
  }
  if (opts.only.length === 0) {
    throw new Error("--only must specify at least one target");
  }
  for (const t of opts.only) {
    if (!ALL_TARGETS.includes(t)) {
      throw new Error(`Unknown target "${t}" (expected one of: ${ALL_TARGETS.join(", ")})`);
    }
  }
  return opts;
}

function runTsx(scriptName, args) {
  const scriptPath = join(DEMOS_DIR, scriptName);
  execFileSync(process.execPath, ["--import", "tsx", scriptPath, ...args], {
    cwd: WEB_DIR,
    stdio: "inherit",
  });
}

function runGoCapture(mode, jsonOut) {
  const env = { ...process.env };
  if (!env.GOCACHE) {
    env.GOCACHE = join(REPO_ROOT, "build/.cache/go-build");
  }
  execFileSync("go", ["run", "./hack/docs/demos/capture", mode, jsonOut], {
    cwd: REPO_ROOT,
    env,
    stdio: "inherit",
  });
}

const opts = parseCli(process.argv.slice(2));
if (opts.help) {
  printHelp();
  process.exit(0);
}

await mkdir(opts.outDir, { recursive: true });
const tmpDir = await mkdtemp(join(tmpdir(), "kaguya-demos-gen-"));
try {
  for (const target of opts.only) {
    console.log(`\n=== Generating demo: ${target} ===`);
    if (target === "mitm") {
      const args = ["--out", join(opts.outDir, "demo-mitm-l7.webp")];
      if (opts.mp4Dir) args.push("--mp4", join(opts.mp4Dir, "demo-mitm-l7.mp4"));
      if (opts.previewDir) args.push("--preview-dir", opts.previewDir);
      runTsx("record-mitm.mts", args);
    } else if (target === "pancake") {
      const args = ["--out", join(opts.outDir, "demo-pancake-web.webp"), "--theme", opts.theme];
      if (opts.webDist) args.push("--web-dist", opts.webDist);
      if (opts.mp4Dir) args.push("--mp4", join(opts.mp4Dir, "demo-pancake-web.mp4"));
      if (opts.previewDir) args.push("--preview-dir", opts.previewDir);
      runTsx("record-pancake.mts", args);
    } else if (target === "tui") {
      const jsonPath = join(tmpDir, "tui-frames.json");
      runGoCapture("tui", jsonPath);
      const args = [
        "--input", jsonPath,
        "--out", join(opts.outDir, "demo-moon-tui.webp"),
        "--title", "kaguya observe ui — Moon Console",
        "--cols", "126",
        "--rows", "34",
        "--mode", "screen",
        "--tick-ms", "50",
      ];
      if (opts.mp4Dir) args.push("--mp4", join(opts.mp4Dir, "demo-moon-tui.mp4"));
      if (opts.previewDir) args.push("--preview-dir", join(opts.previewDir, "tui"));
      runTsx("render-terminal.mts", args);
    } else if (target === "cli") {
      const jsonPath = join(tmpDir, "cli-frames.json");
      runGoCapture("cli", jsonPath);
      const args = [
        "--input", jsonPath,
        "--out", join(opts.outDir, "demo-cli-explain.webp"),
        "--title", "kaguya — CLI Diagnostics & HA Health",
        "--cols", "120",
        "--rows", "30",
        "--mode", "scroll",
        "--tick-ms", "33.333",
      ];
      if (opts.mp4Dir) args.push("--mp4", join(opts.mp4Dir, "demo-cli-explain.mp4"));
      if (opts.previewDir) args.push("--preview-dir", join(opts.previewDir, "cli"));
      runTsx("render-terminal.mts", args);
    }
  }
} finally {
  await rm(tmpDir, { recursive: true, force: true });
}
