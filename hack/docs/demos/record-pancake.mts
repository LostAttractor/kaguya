// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { WEBGL_CHROME_ARGS, withChromePage, type ChromePage } from "./lib/chrome.mts";
import { encodeMP4, encodeWebP, expandTimedFrames, renderRoundedFrameAssets, type TimedFrame } from "./lib/ffmpeg.mts";
import { startDemoServer } from "./lib/pancake-fixtures.mts";
import { ASSETS_DIR, WEB_DIR, parseArgs, stringFlag } from "./lib/paths.mts";

const W = 1280;
const H = 740;
const FPS = 60;
const DT_60 = 1000 / FPS;

const { flags } = parseArgs(process.argv.slice(2));
const outWebp = stringFlag(flags, "out") ?? join(ASSETS_DIR, "demo-pancake-web.webp");
const outMp4 = stringFlag(flags, "mp4");
const theme = stringFlag(flags, "theme") ?? "dark";
const providedDist = stringFlag(flags, "web-dist");
const previewDir = stringFlag(flags, "preview-dir");

const delay = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));

/**
 * Keeps performance.now, Date.now, requestAnimationFrame, and CSS Animations
 * locked to a single continuously monotonic virtual clock so SwiftShader
 * screenshot stalls never cause WebGL arc teleports or CSS stutter.
 */
const DETERMINISTIC_CLOCK_SCRIPT = `(() => {
  const realPerfNow = performance.now.bind(performance);
  const realDateNow = Date.now.bind(Date);
  const realRAF = window.requestAnimationFrame.bind(window);
  const realCAF = window.cancelAnimationFrame.bind(window);
  let manual = false;
  let vNow = realPerfNow();
  let vEpoch = realDateNow();
  let nextId = 100000;
  const queue = new Map();

  performance.now = () => manual ? vNow : realPerfNow();
  Date.now = () => manual ? vEpoch : realDateNow();
  window.requestAnimationFrame = (cb) => {
    if (!manual) return realRAF(cb);
    const id = ++nextId;
    queue.set(id, cb);
    return id;
  };
  window.cancelAnimationFrame = (id) => {
    if (queue.has(id)) { queue.delete(id); return; }
    return realCAF(id);
  };
  window.__startManualClock = () => {
    if (!manual) {
      vNow = realPerfNow();
      vEpoch = realDateNow();
      manual = true;
    }
  };
  window.__stepFrame = (dtMs) => new Promise((resolve) => {
    vNow += dtMs;
    vEpoch += dtMs;
    for (const anim of document.getAnimations({ subtree: true })) {
      try {
        if (anim.playState === 'finished' || anim.playState === 'idle') continue;
        anim.pause();
        const cur = typeof anim.currentTime === 'number' ? anim.currentTime : 0;
        const timing = anim.effect?.getComputedTiming?.();
        const end = timing && typeof timing.endTime === 'number' ? timing.endTime : Infinity;
        const next = cur + dtMs;
        if (Number.isFinite(end) && next >= end) {
          anim.currentTime = end;
          anim.finish();
        } else {
          anim.currentTime = next;
        }
      } catch {}
    }
    const batch = [...queue.entries()];
    queue.clear();
    for (const [, cb] of batch) {
      try { cb(vNow); } catch {}
    }
    realRAF(() => resolve(true));
  });
})();`;

const DEMO_CURSOR_SCRIPT = `(() => {
  const root = document.createElement('div');
  root.id = '__demo_cursor_layer';
  root.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:999999;overflow:hidden;';
  root.innerHTML = \`
    <div id="__demo_ripple" style="position:fixed;left:0;top:0;width:36px;height:36px;margin:-18px 0 0 -18px;border-radius:999px;border:2.5px solid #60a5fa;background:rgba(96,165,250,0.22);opacity:0;transform:scale(0.3);"></div>
    <svg id="__demo_ptr" width="24" height="24" viewBox="0 0 24 24" style="position:fixed;left:640px;top:380px;filter:drop-shadow(0 2px 5px rgba(0,0,0,0.65));transform-origin:2px 2px;">
      <path d="M3 2 L3 19 L8.2 14.5 L11.5 21 L14 19.7 L10.7 13.3 L17.5 13.3 Z" fill="#ffffff" stroke="#0f172a" stroke-width="1.6" stroke-linejoin="round"/>
    </svg>
  \`;
  document.body.appendChild(root);
  window.__cursorPos = { x: 640, y: 380 };
  window.__setCursor = (x, y, scale = 1, rippleT = -1) => {
    window.__cursorPos = { x, y };
    const ptr = document.getElementById('__demo_ptr');
    if (ptr) {
      ptr.style.left = (x - 2) + 'px';
      ptr.style.top = (y - 2) + 'px';
      ptr.style.transform = 'scale(' + scale.toFixed(3) + ')';
    }
    const rip = document.getElementById('__demo_ripple');
    if (rip) {
      if (rippleT >= 0 && rippleT <= 1) {
        rip.style.left = x + 'px';
        rip.style.top = y + 'px';
        rip.style.opacity = ((1 - rippleT) * 0.95).toFixed(3);
        rip.style.transform = 'scale(' + (0.35 + rippleT * 1.15).toFixed(3) + ')';
      } else {
        rip.style.opacity = '0';
      }
    }
  };
  return true;
})()`;

async function recordScenes(page: ChromePage, framesDir: string): Promise<TimedFrame[]> {
  const { call, js } = page;
  const frames: TimedFrame[] = [];
  let globalStep = 0;

  const captureFrame = async (durationMs: number) => {
    const img = await call("Page.captureScreenshot", { format: "png" });
    const pngPath = join(framesDir, `f_${String(frames.length).padStart(4, "0")}.png`);
    await writeFile(pngPath, Buffer.from(img.data, "base64"));
    frames.push({ pngPath, durationMs });
  };

  const step60 = async () => {
    await js(`window.__stepFrame(${DT_60})`);
    await captureFrame((globalStep++ % 3) !== 2 ? 17 : 16);
  };

  const record60fps = async (count: number) => {
    for (let i = 0; i < count; i++) await step60();
  };

  const glideClickAndTransition = async (
    findElExpr: string,
    transitionFrames = 32,
    glideFrames = 22,
    opts?: { postClickWaitMs?: number; waitForExpr?: string; realMouseClick?: boolean },
  ) => {
    const rect = await js<{ x: number; y: number } | null>(`(() => {
      const el = (${findElExpr});
      if (!el) return null;
      const r = el.getBoundingClientRect();
      return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
    })()`);
    if (!rect) throw new Error(`Demo element not found for expression: ${findElExpr}`);
    const start = await js<{ x: number; y: number }>(`window.__cursorPos`);
    const tx = rect.x;
    const ty = rect.y;

    for (let i = 1; i <= glideFrames; i++) {
      const u = i / glideFrames;
      const e = u < 0.5 ? 2 * u * u : 1 - Math.pow(-2 * u + 2, 2) / 2;
      const cx = start.x + (tx - start.x) * e;
      const cy = start.y + (ty - start.y) * e;
      await js(`window.__setCursor(${cx.toFixed(1)}, ${cy.toFixed(1)}, 1, -1); true`);
      await step60();
    }
    await call("Input.dispatchMouseEvent", { type: "mouseMoved", x: tx, y: ty });
    for (let i = 0; i < 8; i++) await step60();

    await js(`window.__setCursor(${tx.toFixed(1)}, ${ty.toFixed(1)}, 0.86, 0.05); true`);
    if (opts?.realMouseClick) {
      await call("Input.dispatchMouseEvent", { type: "mousePressed", x: tx, y: ty, button: "left", clickCount: 1 });
      await call("Input.dispatchMouseEvent", { type: "mouseReleased", x: tx, y: ty, button: "left", clickCount: 1 });
    } else {
      await js(`(${findElExpr})?.click(); true`);
    }
    if (opts?.postClickWaitMs) await delay(opts.postClickWaitMs);
    if (opts?.waitForExpr) {
      let matched = false;
      for (let w = 0; w < 60; w++) {
        if (await js<boolean>(`Boolean(${opts.waitForExpr})`)) {
          matched = true;
          break;
        }
        await delay(50);
      }
      if (!matched) throw new Error(`Timed out waiting for demo condition: ${opts.waitForExpr}`);
    }
    for (let i = 0; i < transitionFrames; i++) {
      const ripT = i < 14 ? (i + 1) / 14 : -1;
      const ptrScale = i < 4 ? 0.86 + (i / 4) * 0.14 : 1;
      await js(`window.__setCursor(${tx.toFixed(1)}, ${ty.toFixed(1)}, ${ptrScale.toFixed(3)}, ${ripT.toFixed(3)}); true`);
      await step60();
    }
    await js(`window.__setCursor(${tx.toFixed(1)}, ${ty.toFixed(1)}, 1, -1); true`);
  };

  // Scene 1: Observe · Live Topology & Flows (2.0s opening)
  await record60fps(120);
  console.log("Scene 1 (Topology):", frames.length);

  // Scene 2: Traffic & Map · 3D WebGL Globe
  await glideClickAndTransition(
    `[...document.querySelectorAll('a, button')].find(el => /Traffic & Map/i.test(el.textContent || ''))`,
    36,
    24,
    { postClickWaitMs: 120, waitForExpr: `document.querySelector('[data-map-mode="globe"] canvas')` },
  );
  await record60fps(102);
  console.log("Scene 2 (Traffic & 3D Globe):", frames.length);

  // Scene 3: 2D Map toggle in persistent split layout
  await glideClickAndTransition(
    `[...document.querySelectorAll('button')].find(b => /2D Map/i.test(b.textContent || ''))`,
    28,
    22,
    { postClickWaitMs: 40, waitForExpr: `document.querySelector('[data-map-mode="2d"] canvas')` },
  );
  await record60fps(84);
  console.log("Scene 3 (2D Map):", frames.length);

  // Scene 4: Live -> spotlight MITM flow -> Inspect -> Request & Mutations
  await glideClickAndTransition(
    `[...document.querySelectorAll('a, button')].find(el => el.textContent?.trim() === 'Live')`,
    24,
    20,
    { postClickWaitMs: 80, waitForExpr: `document.querySelector('tbody tr')` },
  );
  await glideClickAndTransition(`document.querySelector('tbody tr')`, 22, 20);
  await record60fps(48);
  await glideClickAndTransition(
    `document.querySelector('button[data-flow-inspect]')`,
    26,
    18,
    { postClickWaitMs: 120, waitForExpr: `[...document.querySelectorAll('button, [role="tab"]')].find(b => /^Request$/i.test(b.textContent?.trim() || ''))` },
  );
  await glideClickAndTransition(
    `[...document.querySelectorAll('button, [role="tab"]')].find(b => /^Request$/i.test(b.textContent?.trim() || ''))`,
    18,
    16,
  );
  await captureFrame(1550);
  await glideClickAndTransition(
    `[...document.querySelectorAll('button, [role="tab"]')].find(b => /Mutations/i.test(b.textContent || ''))`,
    18,
    16,
  );
  await captureFrame(1550);
  console.log("Scene 4 (MITM Topology + L7 Inspect):", frames.length);

  // Scene 5: Explain -> type URL -> Run check
  await glideClickAndTransition(
    `[...document.querySelectorAll('a')].find(a => /Explain/i.test(a.textContent || ''))`,
    26,
    20,
    { postClickWaitMs: 80, waitForExpr: `document.querySelector('input[placeholder*="example.com"]')` },
  );
  await glideClickAndTransition(`document.querySelector('input[placeholder*="example.com"]')`, 10, 16, { realMouseClick: true });
  const explainUrl = "https://youtubei.googleapis.com/youtubei/v1/player";
  for (let i = 0; i < explainUrl.length; i += 2) {
    await call("Input.insertText", { text: explainUrl.slice(i, i + 2) });
    await step60();
  }
  await record60fps(8);
  await glideClickAndTransition(
    `[...document.querySelectorAll('button')].find(b => /run check/i.test(b.textContent || ''))`,
    30,
    18,
    { postClickWaitMs: 80 },
  );
  await captureFrame(2100);
  console.log("Scene 5 (Explain):", frames.length);

  return frames;
}

const workDir = await mkdtemp(join(tmpdir(), "kaguya-pancake-demo-"));
let server: Awaited<ReturnType<typeof startDemoServer>> | undefined;
try {
  const framesDir = join(workDir, "frames");
  await mkdir(framesDir, { recursive: true });

  const bundleDir = providedDist ?? join(workDir, "web-dist");
  if (!providedDist) {
    console.log("Building web bundle into", bundleDir);
    execFileSync(process.execPath, ["--import", "tsx", "build.ts", bundleDir], {
      cwd: WEB_DIR,
      stdio: "inherit",
    });
  }

  server = await startDemoServer(bundleDir);
  let frames: TimedFrame[] = [];
  let frameAssets!: { maskPng: string; borderPng: string };

  await withChromePage({ extraArgs: WEBGL_CHROME_ARGS, startupTimeoutMs: 45_000 }, async (page) => {
    const { call, js } = page;
    await call("Runtime.enable");
    await call("Animation.enable");
    await call("Page.addScriptToEvaluateOnNewDocument", {
      source: `localStorage.setItem("kaguya.colorMode", ${JSON.stringify(theme)});\n${DETERMINISTIC_CLOCK_SCRIPT}`,
    });
    await call("Emulation.setDeviceMetricsOverride", { width: W, height: H, deviceScaleFactor: 1, mobile: false });
    await call("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: theme }] });

    await call("Page.navigate", { url: `${server!.origin}/#observe/topology` });
    let ready = false;
    for (let w = 0; w < 100; w++) {
      if (await js<boolean>(`Boolean(document.querySelector('canvas') && document.body.innerText.includes('Topology'))`)) {
        ready = true;
        break;
      }
      await delay(50);
    }
    if (!ready) throw new Error("Timed out waiting for Pancake Topology view to mount");
    await delay(300);
    await js(DEMO_CURSOR_SCRIPT);

    await call("Animation.setPlaybackRate", { playbackRate: 0 });
    await js(`window.__startManualClock(); true`);
    frames = await recordScenes(page, framesDir);

    frameAssets = await renderRoundedFrameAssets(page, workDir, W, H, 12);
  });

  if (previewDir) {
    await mkdir(previewDir, { recursive: true });
    const picks = [0, Math.floor(frames.length * 0.35), Math.floor(frames.length * 0.72), frames.length - 1];
    for (const idx of picks) {
      const f = frames[idx];
      if (f) await writeFile(join(previewDir, `pancake_${idx}.png`), await readFile(f.pngPath));
    }
  }

  const seqDir = join(workDir, "seq");
  const totalSeqFrames = await expandTimedFrames(frames, seqDir, FPS);
  const inputPattern = join(seqDir, "s_%05d.png");

  encodeWebP({
    inputPattern,
    outputPath: outWebp,
    fps: FPS,
    preset: "text",
    quality: 80,
    compressionLevel: 6,
    roundedOverlay: frameAssets,
  });
  console.log(`Encoded ${totalSeqFrames} 60fps frames into ${outWebp}`);

  if (outMp4) {
    await encodeMP4({
      inputPattern,
      outputPath: outMp4,
      width: W,
      height: H,
      bgColor: theme === "light" ? "#ffffff" : "#0b0f16",
      fps: FPS,
      crf: 15,
      roundedOverlay: frameAssets,
    });
    console.log("Encoded:", outMp4);
  }
} finally {
  await server?.close();
  await rm(workDir, { recursive: true, force: true });
}
