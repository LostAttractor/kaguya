// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { cdp } from "../../../../web/tests/cdp.ts";

export interface ChromeSessionOptions {
  width: number;
  height: number;
  /** Extra Chromium flags (e.g. SwiftShader WebGL or --ignore-certificate-errors). */
  extraArgs?: string[];
  /** Startup timeout in milliseconds (default 30_000). */
  startupTimeoutMs?: number;
}

export interface ChromePage {
  call: ReturnType<typeof cdp>["call"];
  js: ReturnType<typeof cdp>["js"];
  frameId: string;
}

/**
 * Launches an isolated headless Chromium instance, opens a clean CDP page
 * session, runs `fn`, and guarantees process and profile cleanup.
 */
export async function withChromePage<T>(
  opts: ChromeSessionOptions,
  fn: (page: ChromePage) => Promise<T>,
): Promise<T> {
  const profile = await mkdtemp(join(tmpdir(), "kaguya-demo-chrome-"));
  const args = [
    "--headless=new",
    "--no-first-run",
    "--remote-debugging-port=0",
    `--user-data-dir=${profile}`,
    ...(opts.extraArgs ?? ["--disable-gpu"]),
    "about:blank",
  ];
  const chromium = spawn(process.env.CHROMIUM || "chromium", args, {
    stdio: ["ignore", "ignore", "pipe"],
  });
  const chromeClosed = once(chromium, "close").catch(() => {});
  const onSignal = (sig: NodeJS.Signals) => {
    try { chromium.kill("SIGKILL"); } catch {}
    void rm(profile, { recursive: true, force: true }).finally(() => process.exit(sig === "SIGINT" ? 130 : 143));
  };
  process.once("SIGINT", onSignal);
  process.once("SIGTERM", onSignal);

  let socket: WebSocket | undefined;
  let stderrTail = "";
  try {
    const browserURL = await new Promise<string>((resolve, reject) => {
      const timeoutMs = opts.startupTimeoutMs ?? 30_000;
      const cleanup = () => {
        clearTimeout(timer);
        chromium.stderr.off("data", onData);
        chromium.off("error", onError);
        chromium.off("exit", onExit);
      };
      const timer = setTimeout(() => {
        cleanup();
        reject(new Error(`Chromium did not start within ${timeoutMs}ms:\n${stderrTail.slice(-1200)}`));
      }, timeoutMs);
      const onData = (chunk: Buffer) => {
        stderrTail = (stderrTail + chunk.toString()).slice(-4000);
        const match = stderrTail.match(/DevTools listening on (ws:\/\/\S+)\r?\n/);
        if (match) {
          cleanup();
          resolve(match[1]!);
        }
      };
      const onError = (err: Error) => {
        cleanup();
        reject(err);
      };
      const onExit = (code: number | null) => {
        cleanup();
        reject(new Error(`Chromium exited prematurely (${code}):\n${stderrTail.slice(-1200)}`));
      };
      chromium.stderr.on("data", onData);
      chromium.once("error", onError);
      chromium.once("exit", onExit);
    });

    const ep = new URL(browserURL);
    const target = await (await fetch(`http://${ep.host}/json/new?about:blank`, { method: "PUT" })).json() as {
      webSocketDebuggerUrl: string;
    };
    socket = new WebSocket(target.webSocketDebuggerUrl);
    await once(socket, "open");

    const { call, js } = cdp(socket);
    await call("Page.enable");
    await call("Emulation.setDeviceMetricsOverride", {
      width: opts.width, height: opts.height, deviceScaleFactor: 2, mobile: false,
    });
    const frameId = (await call("Page.getFrameTree")).frameTree.frame.id;
    return await fn({ call, js, frameId });
  } finally {
    process.off("SIGINT", onSignal);
    process.off("SIGTERM", onSignal);
    socket?.close();
    chromium.kill("SIGTERM");
    const killTimer = setTimeout(() => {
      try { chromium.kill("SIGKILL"); } catch {}
    }, 5_000);
    await chromeClosed;
    clearTimeout(killTimer);
    await rm(profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
}

export const WEBGL_CHROME_ARGS = [
  "--ignore-certificate-errors",
  "--use-gl=angle",
  "--use-angle=swiftshader",
  "--enable-unsafe-swiftshader",
  "--enable-webgl",
  "--ignore-gpu-blocklist",
  "--window-size=1280,760",
];
