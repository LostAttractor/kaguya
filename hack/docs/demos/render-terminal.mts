// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { withChromePage } from "./lib/chrome.mts";
import { encodeMP4, encodeWebP, expandTimedFrames, type TimedFrame } from "./lib/ffmpeg.mts";
import { numberFlag, parseArgs, stringFlag } from "./lib/paths.mts";

interface Keyframe {
  ansi: string;
  hold: number; // ticks of `tickMs` duration
}

interface Cell {
  ch: string;
  fg: string;
  bg: string;
  bold: boolean;
  dim: boolean;
  underline: boolean;
}

const ANSI16 = [
  "#161b22", "#ff7b72", "#3fb950", "#d29922", "#58a6ff", "#bc8cff", "#39c5cf", "#c9d1d9",
  "#6e7681", "#ffa198", "#56d364", "#e3b341", "#79c0ff", "#d2a8ff", "#56d4dd", "#f0f6fc",
];
const DEFAULT_FG = "#e6edf3";
const DEFAULT_BG = "";

function xterm256(n: number): string {
  if (n < 16) return ANSI16[n]!;
  if (n >= 232) {
    const v = 8 + (n - 232) * 10;
    return `rgb(${v},${v},${v})`;
  }
  const idx = n - 16;
  const map = [0, 95, 135, 175, 215, 255];
  return `rgb(${map[Math.floor(idx / 36)]},${map[Math.floor((idx % 36) / 6)]},${map[idx % 6]})`;
}

function isWide(cp: number): boolean {
  return (
    (cp >= 0x1100 && cp <= 0x115f) ||
    (cp >= 0x2e80 && cp <= 0xa4cf && cp !== 0x303f) ||
    (cp >= 0xac00 && cp <= 0xd7a3) ||
    (cp >= 0xf900 && cp <= 0xfaff) ||
    (cp >= 0xfe10 && cp <= 0xfe6f) ||
    (cp >= 0xff00 && cp <= 0xff60) ||
    (cp >= 0xffe0 && cp <= 0xffe6) ||
    (cp >= 0x1f300 && cp <= 0x1faff)
  );
}

function parseAnsiToGrid(ansi: string, cols: number, rows: number, mode: string): Cell[][] {
  const mkBlank = (): Cell => ({ ch: " ", fg: DEFAULT_FG, bg: DEFAULT_BG, bold: false, dim: false, underline: false });
  const grid: Cell[][] = Array.from({ length: rows }, () => Array.from({ length: cols }, mkBlank));
  let r = 0, c = 0;
  let fg = DEFAULT_FG, bg = DEFAULT_BG, bold = false, dim = false, underline = false, reverse = false;

  for (let i = 0; i < ansi.length;) {
    const ch = ansi[i]!;
    if (ch === "\x1b") {
      if (ansi[i + 1] === "[") {
        let j = i + 2;
        while (j < ansi.length && !(ansi.charCodeAt(j) >= 0x40 && ansi.charCodeAt(j) <= 0x7e)) j++;
        const cmd = ansi[j] || "";
        const paramStr = ansi.slice(i + 2, j).replace(/^\?/, "");
        const params = paramStr === "" ? [] : paramStr.split(";").map(s => (s === "" ? 0 : Number(s)));
        if (cmd === "H" || cmd === "f") {
          r = Math.max(0, Math.min(rows - 1, (params[0] || 1) - 1));
          c = Math.max(0, Math.min(cols - 1, (params[1] || 1) - 1));
        } else if (cmd === "J" && (params[0] || 0) === 2) {
          for (let y = 0; y < rows; y++) for (let x = 0; x < cols; x++) grid[y]![x] = mkBlank();
        } else if (cmd === "K") {
          for (let x = c; x < cols; x++) grid[r]![x] = mkBlank();
        } else if (cmd === "m") {
          if (params.length === 0) params.push(0);
          for (let p = 0; p < params.length; p++) {
            const v = params[p]!;
            if (v === 0) { fg = DEFAULT_FG; bg = DEFAULT_BG; bold = false; dim = false; underline = false; reverse = false; }
            else if (v === 1) bold = true;
            else if (v === 2) dim = true;
            else if (v === 4) underline = true;
            else if (v === 7) reverse = true;
            else if (v === 22) { bold = false; dim = false; }
            else if (v === 24) underline = false;
            else if (v === 27) reverse = false;
            else if (v >= 30 && v <= 37) fg = ANSI16[v - 30]!;
            else if (v === 39) fg = DEFAULT_FG;
            else if (v >= 40 && v <= 47) bg = ANSI16[v - 40]!;
            else if (v === 49) bg = DEFAULT_BG;
            else if (v >= 90 && v <= 97) fg = ANSI16[8 + (v - 90)]!;
            else if (v >= 100 && v <= 107) bg = ANSI16[8 + (v - 100)]!;
            else if (v === 38 && params[p + 1] === 5 && params[p + 2] !== undefined) { fg = xterm256(params[p + 2]!); p += 2; }
            else if (v === 48 && params[p + 1] === 5 && params[p + 2] !== undefined) { bg = xterm256(params[p + 2]!); p += 2; }
            else if (v === 38 && params[p + 1] === 2 && params[p + 4] !== undefined) { fg = `rgb(${params[p + 2]},${params[p + 3]},${params[p + 4]})`; p += 4; }
            else if (v === 48 && params[p + 1] === 2 && params[p + 4] !== undefined) { bg = `rgb(${params[p + 2]},${params[p + 3]},${params[p + 4]})`; p += 4; }
          }
        }
        i = j + 1;
        continue;
      }
      i++;
      continue;
    }
    if (ch === "\r") { c = 0; i++; continue; }
    if (ch === "\n") {
      if (r < rows - 1) r++;
      else if (mode === "scroll") {
        grid.shift();
        grid.push(Array.from({ length: cols }, mkBlank));
      }
      c = 0;
      i++;
      continue;
    }

    const cp = ansi.codePointAt(i)!;
    const glyph = String.fromCodePoint(cp);
    const step = cp > 0xffff ? 2 : 1;
    const wide = isWide(cp);
    const effFg = reverse ? (bg || "#0d1117") : fg;
    const effBg = reverse ? fg : bg;

    if (r >= 0 && r < rows && c >= 0 && c < cols) {
      grid[r]![c] = { ch: glyph, fg: effFg, bg: effBg, bold, dim, underline };
      if (wide && c + 1 < cols) {
        grid[r]![c + 1] = { ch: "", fg: effFg, bg: effBg, bold, dim, underline };
      }
    }
    c += wide ? 2 : 1;
    if (mode === "scroll" && c >= cols) {
      c = 0;
      if (r < rows - 1) r++;
      else {
        grid.shift();
        grid.push(Array.from({ length: cols }, mkBlank));
      }
    }
    i += step;
  }
  return grid;
}

function escHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function gridToHtml(grid: Cell[][]): string {
  return grid.map(row => {
    let out = "";
    let runText = "";
    let runStyle = "";
    const flush = () => {
      if (!runText) return;
      out += runStyle ? `<span style="${runStyle}">${escHtml(runText)}</span>` : escHtml(runText);
      runText = "";
    };
    for (const cell of row) {
      if (cell.ch === "") continue;
      const parts: string[] = [];
      if (cell.fg !== DEFAULT_FG) parts.push(`color:${cell.fg}`);
      if (cell.bg) parts.push(`background:${cell.bg}`);
      if (cell.bold) parts.push("font-weight:700");
      if (cell.dim) parts.push("opacity:0.65");
      if (cell.underline) parts.push("text-decoration:underline");
      const st = parts.join(";");
      if (st !== runStyle) {
        flush();
        runStyle = st;
      }
      runText += cell.ch;
    }
    flush();
    return out;
  }).join("\n");
}

const { flags } = parseArgs(process.argv.slice(2));
const inputJson = stringFlag(flags, "input");
const outWebp = stringFlag(flags, "out");
if (!inputJson || !outWebp) {
  throw new Error("Usage: render-terminal.mts --input <frames.json> --out <out.webp> [--title ...] [--cols N] [--rows N] [--mode screen|scroll] [--tick-ms MS] [--mp4 <out.mp4>] [--preview-dir <dir>]");
}
const title = stringFlag(flags, "title") ?? "kaguya observe ui — Moon Console";
const cols = numberFlag(flags, "cols", 126);
const rows = numberFlag(flags, "rows", 34);
const mode = stringFlag(flags, "mode") ?? "screen";
const tickMs = numberFlag(flags, "tick-ms", 50);
const outMp4 = stringFlag(flags, "mp4");
const previewDir = stringFlag(flags, "preview-dir");

const frames: Keyframe[] = JSON.parse(await readFile(inputJson, "utf8"));
const fontSize = 13.5;
const charW = 8.15;
const lineH = 18.2;
const winW = Math.ceil(cols * charW + 32);
const winH = Math.ceil(rows * lineH + 56);

const shellHtml = `<!doctype html><html><head><meta charset="utf-8"><style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body { background: transparent; width: ${winW}px; height: ${winH}px; overflow: hidden; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; }
  .win { width: ${winW}px; height: ${winH}px; background: #0d1117; border: 1px solid rgba(139, 148, 158, 0.28); border-radius: 12px; overflow: hidden; display: flex; flex-direction: column; }
  .bar { height: 34px; background: #161b22; border-bottom: 1px solid #21262d; display: flex; align-items: center; padding: 0 14px; position: relative; flex-shrink: 0; }
  .dots { display: flex; gap: 7px; }
  .dot { width: 11px; height: 11px; border-radius: 50%; }
  .dot.r { background: #ff5f56; } .dot.y { background: #ffbd2e; } .dot.g { background: #27c93f; }
  .title { position: absolute; left: 50%; transform: translateX(-50%); color: #8b949e; font-size: 12px; font-weight: 500; letter-spacing: 0.01em; }
  pre { flex: 1; padding: 10px 14px; color: #e6edf3; font-family: "JetBrains Mono", "Fira Code", "DejaVu Sans Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: ${fontSize}px; line-height: ${lineH}px; font-variant-ligatures: none; white-space: pre; overflow: hidden; }
</style></head><body>
  <div class="win">
    <div class="bar">
      <div class="dots"><div class="dot r"></div><div class="dot y"></div><div class="dot g"></div></div>
      <div class="title">${escHtml(title)}</div>
    </div>
    <pre id="term"></pre>
  </div>
</body></html>`;

const workDir = await mkdtemp(join(tmpdir(), "kaguya-term-render-"));
try {
  const timedFrames: TimedFrame[] = [];
  await withChromePage({}, async ({ call, js, frameId }) => {
    await call("Emulation.setDefaultBackgroundColorOverride", { color: { r: 0, g: 0, b: 0, a: 0 } });
    await call("Emulation.setDeviceMetricsOverride", { width: winW, height: winH, deviceScaleFactor: 1, mobile: false });
    await call("Page.setDocumentContent", { frameId, html: shellHtml });

    for (let idx = 0; idx < frames.length; idx++) {
      const f = frames[idx]!;
      const grid = parseAnsiToGrid(f.ansi, cols, rows, mode);
      await js(`document.getElementById("term").innerHTML = ${JSON.stringify(gridToHtml(grid))}; true`);
      const img = await call("Page.captureScreenshot", { format: "png" });
      const pngPath = join(workDir, `k_${String(idx).padStart(4, "0")}.png`);
      await writeFile(pngPath, Buffer.from(img.data, "base64"));
      timedFrames.push({ pngPath, durationMs: f.hold * tickMs });
    }
  });

  if (previewDir) {
    await mkdir(previewDir, { recursive: true });
    for (let idx = 0; idx < frames.length; idx++) {
      if (frames[idx]!.hold >= 10) {
        await writeFile(join(previewDir, `term_${idx}.png`), await readFile(timedFrames[idx]!.pngPath));
      }
    }
  }

  const seqDir = join(workDir, "seq");
  await expandTimedFrames(timedFrames, seqDir, 60);
  const inputPattern = join(seqDir, "s_%05d.png");

  encodeWebP({
    inputPattern,
    outputPath: outWebp,
    fps: 60,
    lossless: true,
    quality: 90,
    compressionLevel: 5,
  });
  console.log("Encoded:", outWebp);

  if (outMp4) {
    await encodeMP4({
      inputPattern,
      outputPath: outMp4,
      width: winW,
      height: winH,
      bgColor: "#0d1117",
      fps: 60,
      crf: 14,
    });
    console.log("Encoded:", outMp4);
  }
} finally {
  await rm(workDir, { recursive: true, force: true });
}
