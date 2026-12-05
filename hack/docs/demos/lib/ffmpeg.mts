// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { mkdir, symlink, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import type { ChromePage } from "./chrome.mts";

export interface TimedFrame {
  pngPath: string;
  durationMs: number;
}

/**
 * Expands variable-duration keyframes into a sequential fixed-fps symlink
 * sequence. Feeding ffmpeg an image2 sequence avoids `-f concat` 25 tbn (40ms)
 * timestamp quantization and lets libwebp_anim deduplicate identical hold
 * frames with exact 60fps cadence.
 */
export async function expandTimedFrames(frames: TimedFrame[], seqDir: string, fps = 60): Promise<number> {
  await mkdir(seqDir, { recursive: true });
  const frameMs = 1000 / fps;
  let seqIdx = 0;
  for (const frame of frames) {
    const repeats = Math.max(1, Math.round(frame.durationMs / frameMs));
    for (let r = 0; r < repeats; r++) {
      await symlink(frame.pngPath, join(seqDir, `s_${String(seqIdx++).padStart(5, "0")}.png`));
    }
  }
  return seqIdx;
}

export interface WebPEncodeOptions {
  inputPattern: string;
  outputPath: string;
  fps?: number;
  lossless?: boolean;
  quality?: number;
  preset?: "default" | "picture" | "photo" | "drawing" | "icon" | "text";
  compressionLevel?: number;
  filterComplex?: string;
  extraInputs?: string[];
  roundedOverlay?: { maskPng: string; borderPng: string };
}

export function encodeWebP(opts: WebPEncodeOptions): void {
  mkdirSync(dirname(opts.outputPath), { recursive: true });
  const fps = opts.fps ?? 60;
  const args = ["-y", "-framerate", String(fps), "-i", opts.inputPattern];
  for (const extra of opts.extraInputs ?? []) {
    args.push("-i", extra);
  }
  let filterComplex = opts.filterComplex;
  if (opts.roundedOverlay && !filterComplex) {
    args.push("-i", opts.roundedOverlay.maskPng, "-i", opts.roundedOverlay.borderPng);
    filterComplex =
      "[0:v]format=rgba[v];[1:v]format=gray[m];[v][m]alphamerge=eof_action=repeat[rounded];[rounded][2:v]overlay=0:0:eof_action=repeat,format=yuva420p[out]";
  }
  if (filterComplex) {
    args.push("-filter_complex", filterComplex, "-map", "[out]");
  } else {
    args.push("-pix_fmt", opts.lossless ? "bgra" : "yuva420p");
  }
  args.push(
    "-c:v", "libwebp_anim",
    "-lossless", opts.lossless ? "1" : "0",
    "-quality", String(opts.quality ?? 90),
    "-compression_level", String(opts.compressionLevel ?? 5),
    "-loop", "0",
  );
  if (!opts.lossless && opts.preset) {
    args.push("-preset", opts.preset);
  }
  args.push(opts.outputPath);
  execFileSync("ffmpeg", args, { stdio: "inherit" });
}

export interface MP4EncodeOptions {
  inputPattern: string;
  outputPath: string;
  width: number;
  height: number;
  bgColor: string;
  fps?: number;
  crf?: number;
  /** Optional rounded-mask & border PNGs applied before compositing onto bgColor. */
  roundedOverlay?: { maskPng: string; borderPng: string };
}

export async function encodeMP4(opts: MP4EncodeOptions): Promise<void> {
  await mkdir(dirname(opts.outputPath), { recursive: true });
  const fps = opts.fps ?? 60;
  const evenW = Math.ceil(opts.width / 2) * 2;
  const evenH = Math.ceil(opts.height / 2) * 2;
  const args = ["-y", "-framerate", String(fps), "-i", opts.inputPattern];

  let filter: string;
  if (opts.roundedOverlay) {
    args.push("-i", opts.roundedOverlay.maskPng, "-i", opts.roundedOverlay.borderPng);
    filter = [
      `color=c=${opts.bgColor}:s=${evenW}x${evenH}:r=${fps}[bg]`,
      `[0:v]format=rgba[v]`,
      `[1:v]format=gray[m]`,
      `[v][m]alphamerge=eof_action=repeat[rounded]`,
      `[rounded][2:v]overlay=0:0:eof_action=repeat[framed]`,
      `[bg][framed]overlay=0:0:shortest=1,format=yuv420p[out]`,
    ].join(";");
  } else {
    filter = `color=c=${opts.bgColor}:s=${evenW}x${evenH}:r=${fps}[bg];[bg][0:v]overlay=0:0:shortest=1,format=yuv420p[out]`;
  }

  args.push(
    "-filter_complex", filter,
    "-map", "[out]",
    "-c:v", "libx264",
    "-crf", String(opts.crf ?? 14),
    "-preset", "slow",
    "-movflags", "+faststart",
    opts.outputPath,
  );
  execFileSync("ffmpeg", args, { stdio: "inherit" });
}

/**
 * Renders an anti-aliased rounded-rect alpha mask and 1px hairline border PNG
 * in Chromium for framing full-viewport recordings with transparent corners.
 */
export async function renderRoundedFrameAssets(
  page: ChromePage,
  outDir: string,
  width: number,
  height: number,
  radius = 12,
  borderColor = "rgba(139,148,158,0.28)",
): Promise<{ maskPng: string; borderPng: string }> {
  await page.call("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });

  await page.call("Emulation.setDefaultBackgroundColorOverride", { color: { r: 0, g: 0, b: 0, a: 1 } });
  await page.call("Page.setDocumentContent", {
    frameId: page.frameId,
    html: `<!doctype html><html><body style="margin:0;background:#000;width:${width}px;height:${height}px;overflow:hidden"><div style="width:${width}px;height:${height}px;background:#fff;border-radius:${radius}px"></div></body></html>`,
  });
  const maskPng = join(outDir, "mask.png");
  await writeFile(maskPng, Buffer.from((await page.call("Page.captureScreenshot", { format: "png" })).data, "base64"));

  await page.call("Emulation.setDefaultBackgroundColorOverride", { color: { r: 0, g: 0, b: 0, a: 0 } });
  await page.call("Page.setDocumentContent", {
    frameId: page.frameId,
    html: `<!doctype html><html><body style="margin:0;background:transparent;width:${width}px;height:${height}px;overflow:hidden"><div style="box-sizing:border-box;width:${width}px;height:${height}px;border:1px solid ${borderColor};border-radius:${radius}px;background:transparent"></div></body></html>`,
  });
  const borderPng = join(outDir, "border.png");
  await writeFile(borderPng, Buffer.from((await page.call("Page.captureScreenshot", { format: "png" })).data, "base64"));

  return { maskPng, borderPng };
}
