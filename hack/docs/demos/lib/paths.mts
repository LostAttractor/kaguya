// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const LIB_DIR = dirname(fileURLToPath(import.meta.url));
export const DEMOS_DIR = resolve(LIB_DIR, "..");
export const REPO_ROOT = resolve(DEMOS_DIR, "../../..");
export const ASSETS_DIR = resolve(REPO_ROOT, "build/demos");
export const WEB_DIR = resolve(REPO_ROOT, "web");

/**
 * Parses simple `--key value` and `--flag` CLI arguments.
 */
export function parseArgs(argv: string[]): { flags: Record<string, string | boolean>; positional: string[] } {
  const flags: Record<string, string | boolean> = {};
  const positional: string[] = [];
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]!;
    if (!arg.startsWith("--")) {
      positional.push(arg);
      continue;
    }
    const eq = arg.indexOf("=");
    if (eq !== -1) {
      flags[arg.slice(2, eq)] = arg.slice(eq + 1);
      continue;
    }
    const key = arg.slice(2);
    const next = argv[i + 1];
    if (next !== undefined && !next.startsWith("--")) {
      flags[key] = next;
      i++;
    } else {
      flags[key] = true;
    }
  }
  return { flags, positional };
}

export function stringFlag(flags: Record<string, string | boolean>, key: string): string | undefined {
  const val = flags[key];
  return typeof val === "string" && val.length > 0 ? val : undefined;
}

export function numberFlag(flags: Record<string, string | boolean>, key: string, fallback: number): number {
  const val = stringFlag(flags, key);
  if (val === undefined) return fallback;
  const n = Number(val);
  if (!Number.isFinite(n)) throw new Error(`Invalid numeric flag --${key}=${val}`);
  return n;
}
