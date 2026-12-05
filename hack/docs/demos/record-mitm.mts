// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { withChromePage } from "./lib/chrome.mts";
import { encodeMP4, encodeWebP } from "./lib/ffmpeg.mts";
import { ASSETS_DIR, parseArgs, stringFlag } from "./lib/paths.mts";

const W = 1080;
const H = 548;
const FPS = 60;
const PHASE_SEC = 5.0;
const TOTAL_SEC = PHASE_SEC * 2; // 10.00s seamless 60fps loop
const TOTAL_FRAMES = Math.round(TOTAL_SEC * FPS);

const { flags } = parseArgs(process.argv.slice(2));
const outWebp = stringFlag(flags, "out") ?? join(ASSETS_DIR, "demo-mitm-l7.webp");
const outMp4 = stringFlag(flags, "mp4");
const previewDir = stringFlag(flags, "preview-dir");

const html = `<!doctype html>
<html><head><meta charset="utf-8"><style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    background: transparent;
    width: ${W}px; height: ${H}px; overflow: hidden;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, sans-serif;
    color: #e6edf3;
    -webkit-font-smoothing: antialiased;
  }
  .shell {
    width: ${W}px; height: ${H}px;
    background: #0b0f16;
    border: 1px solid rgba(148, 163, 184, 0.24);
    border-radius: 12px;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    position: relative;
  }
  .topbar {
    height: 44px;
    background: #111621;
    border-bottom: 1px solid #1e2636;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 18px;
    flex-shrink: 0;
  }
  .topbar-left { display: flex; align-items: center; gap: 10px; }
  .brand-icon {
    width: 24px; height: 24px; border-radius: 6px;
    background: rgba(139, 92, 246, 0.16);
    border: 1px solid rgba(139, 92, 246, 0.36);
    display: flex; align-items: center; justify-content: center;
  }
  .brand { font-size: 13.5px; font-weight: 600; color: #f8fafc; letter-spacing: -0.01em; }
  .sep { width: 1px; height: 14px; background: #263043; }
  .sub { font-size: 12px; color: #94a3b8; }
  .pills { display: flex; gap: 8px; align-items: center; }
  .pill {
    font-size: 11px; font-weight: 600; padding: 3px 9px; border-radius: 999px;
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    border: 1px solid transparent;
    letter-spacing: 0.01em;
  }
  .pill.purple { background: rgba(167,139,250,0.12); color: #c4b5fd; border-color: rgba(167,139,250,0.28); }
  .pill.cyan { background: rgba(56,189,248,0.12); color: #7dd3fc; border-color: rgba(56,189,248,0.28); }
  .pill.green { background: rgba(52,211,153,0.11); color: #6ee7b7; border-color: rgba(52,211,153,0.26); }

  .pipeline {
    height: 100px;
    padding: 10px 18px;
    border-bottom: 1px solid #1e2636;
    background: radial-gradient(860px 140px at 50% 0%, rgba(56,189,248,0.05), transparent 72%), #0d121b;
    flex-shrink: 0;
  }
  .pipeline svg { width: 100%; height: 100%; display: block; overflow: visible; }

  .workspace {
    flex: 1;
    display: grid;
    grid-template-columns: 1.02fr 0.98fr;
    gap: 14px;
    padding: 12px 18px;
    min-height: 0;
  }
  .card {
    background: #10151f;
    border: 1px solid #1e2636;
    border-radius: 10px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    position: relative;
  }
  .card-head {
    height: 38px;
    background: #141a26;
    border-bottom: 1px solid #1e2636;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 12px;
    flex-shrink: 0;
  }
  .tabs {
    position: relative;
    display: flex; gap: 4px; padding: 2px;
    background: #0b0f16; border: 1px solid #1e2636; border-radius: 7px;
  }
  .tab-pill {
    position: absolute;
    top: 2px; bottom: 2px; left: 2px;
    border-radius: 5px;
    border: 1px solid rgba(96,165,250,0.36);
    background: rgba(59,130,246,0.17);
    pointer-events: none;
  }
  .tab {
    position: relative; z-index: 1;
    font-size: 11.5px; font-weight: 600; padding: 3px 10px; border-radius: 5px;
    color: #94a3b8;
  }
  .tab.active-surge { color: #93c5fd; }
  .tab.active-go { color: #d8b4fe; }
  .badge-mini {
    font-size: 10.5px; font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    color: #94a3b8;
  }
  .card-body {
    flex: 1;
    padding: 11px 13px;
    position: relative;
    overflow: hidden;
  }
  .layer {
    position: absolute;
    inset: 11px 13px;
    display: flex;
    flex-direction: column;
    gap: 9px;
  }

  .code-wrap {
    flex: 1;
    background: #0a0e14;
    border: 1px solid #1c2433;
    border-radius: 8px;
    padding: 10px 10px 10px 12px;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 0px;
    overflow: hidden;
  }
  .code-line {
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    font-size: 11.5px;
    line-height: 1.62;
    color: #cbd5e1;
    white-space: pre;
    font-variant-ligatures: none;
    font-feature-settings: "liga" 0, "calt" 0;
    padding: 0 8px 0 24px;
    margin: 0 -8px;
    border-left: 2px solid transparent;
    border-radius: 2px;
    position: relative;
  }
  .step-dot {
    position: absolute;
    left: 5px; top: 50%;
    transform: translateY(-50%);
    width: 14px; height: 14px;
    border-radius: 999px;
    font-size: 9.5px; font-weight: 700;
    display: flex; align-items: center; justify-content: center;
    opacity: 0;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, sans-serif;
  }
  .step-dot.s1 { background: rgba(56,189,248,0.22); color: #7dd3fc; border: 1px solid rgba(56,189,248,0.55); }
  .step-dot.s2 { background: rgba(167,139,250,0.24); color: #d8b4fe; border: 1px solid rgba(192,132,252,0.6); }

  .kw { color: #fb7185; }
  .fn { color: #c4b5fd; }
  .str { color: #7dd3fc; }
  .cm { color: #64748b; }
  .sec { color: #60a5fa; font-weight: 700; }
  .ty { color: #fbbf24; }
  .num { color: #38bdf8; }

  .req-bar {
    display: flex; align-items: center; gap: 8px;
    padding: 6px 10px; border-radius: 7px;
    background: #141a26; border: 1px solid #1e2636;
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    font-size: 11.2px;
    flex-shrink: 0;
  }
  .m-post { color: #60a5fa; font-weight: 700; }
  .pr-tag { color: #c4b5fd; font-weight: 700; background: rgba(167,139,250,0.15); padding: 1px 6px; border-radius: 4px; }
  .url { color: #f1f5f9; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

  .pane {
    background: #0a0e14;
    border: 1px solid #1c2433;
    border-radius: 8px;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }
  .pane.grow { flex: 1; }
  .pane-head {
    height: 26px;
    padding: 0 10px;
    background: #111722;
    border-bottom: 1px solid #1a2232;
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    font-size: 10.2px;
    color: #94a3b8;
    flex-shrink: 0;
  }
  .pane-title { display: flex; align-items: center; gap: 6px; font-weight: 600; letter-spacing: 0.03em; }
  .dir-tag { font-size: 9.5px; font-weight: 700; padding: 1px 5px; border-radius: 3px; }
  .dir-tag.req { background: rgba(56,189,248,0.14); color: #7dd3fc; }
  .dir-tag.res { background: rgba(167,139,250,0.15); color: #d8b4fe; }
  .status-chip { font-size: 10px; font-weight: 700; padding: 1px 6px; border-radius: 4px; }
  .status-chip.wait { background: rgba(148,163,184,0.12); color: #94a3b8; }
  .status-chip.ok { background: rgba(52,211,153,0.16); color: #6ee7b7; }
  .status-chip.hook1 { background: rgba(56,189,248,0.16); color: #7dd3fc; }
  .status-chip.hook2 { background: rgba(167,139,250,0.18); color: #d8b4fe; }

  .pane-body {
    padding: 7px 10px;
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    font-size: 11.2px;
    line-height: 1.54;
    font-variant-ligatures: none;
    font-feature-settings: "liga" 0, "calt" 0;
    position: relative;
    flex: 1;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 6px;
    white-space: pre;
    color: #cbd5e1;
    border-radius: 3px;
    padding: 0 5px;
    margin: 0 -5px;
  }
  .line.dim { color: #94a3b8; }
  .line.redacted { color: #fbbf24; }
  .line.exp { overflow: hidden; height: 0px; opacity: 0; }
  .line.added-1 { background: rgba(56,189,248,0.12); color: #7dd3fc; border-left: 2px solid #38bdf8; }
  .line.added-2 { background: rgba(52,211,153,0.13); color: #6ee7b7; border-left: 2px solid #34d399; }
  .line.morph-del { border-left: 2px solid transparent; }
  .mini-badge {
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, sans-serif;
    font-size: 9px; font-weight: 700;
    width: 13px; height: 13px; border-radius: 999px;
    display: inline-flex; align-items: center; justify-content: center;
    flex-shrink: 0;
  }
  .mini-badge.b1 { background: rgba(56,189,248,0.22); color: #7dd3fc; border: 1px solid rgba(56,189,248,0.55); }
  .mini-badge.b2 { background: rgba(167,139,250,0.24); color: #d8b4fe; border: 1px solid rgba(192,132,252,0.6); }

  .wait-msg {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    color: #64748b;
    font-size: 11px;
  }
  .wait-dot { width: 6px; height: 6px; border-radius: 999px; background: #475569; }

  .foot-note {
    font-size: 10.8px; color: #94a3b8;
    display: flex; justify-content: space-between; align-items: center;
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    flex-shrink: 0;
  }

  .bypass-bar {
    height: 34px;
    padding: 0 18px;
    background: #0d131a;
    border-top: 1px solid #1a2433;
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11px;
    color: #94a3b8;
    flex-shrink: 0;
  }
  .bypass-left { display: flex; align-items: center; gap: 8px; }
  .bypass-dot {
    width: 7px; height: 7px; border-radius: 999px;
    background: #34d399; box-shadow: 0 0 6px rgba(52,211,153,0.45);
  }
  .bypass-tag {
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    font-size: 10.5px; font-weight: 600; color: #6ee7b7;
  }
  .bypass-right {
    font-family: "JetBrains Mono", "DejaVu Sans Mono", ui-monospace, monospace;
    font-size: 10.5px; color: #64748b;
  }
</style></head>
<body>
<div class="shell">
  <div class="topbar">
    <div class="topbar-left">
      <div class="brand-icon">
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="#c4b5fd" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 3l7 3v6c0 5-3.5 8-7 9-3.5-1-7-4-7-9V6l7-3z"/>
          <path d="M9.5 12l2 2 3.5-4"/>
        </svg>
      </div>
      <span class="brand">Programmable L7 MITM</span>
      <span class="sep"></span>
      <span class="sub">HTTP/1.1 · HTTP/2 · HTTP/3 (QUIC)</span>
    </div>
    <div class="pills">
      <span class="pill purple">Opt-In Scope</span>
      <span class="pill cyan" id="pill-proto">ALPN: h2</span>
      <span class="pill green">Budget: 124 KiB / 256 MiB</span>
    </div>
  </div>

  <div class="pipeline">
    <svg viewBox="0 0 1044 80">
      <defs>
        <marker id="arr-muted" viewBox="0 0 8 8" refX="6" refY="4" markerWidth="5" markerHeight="5" orient="auto">
          <path d="M1 1.5 L6.5 4 L1 6.5" fill="none" stroke="#334155" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/>
        </marker>
        <marker id="arr-req" viewBox="0 0 8 8" refX="6" refY="4" markerWidth="5" markerHeight="5" orient="auto">
          <path d="M1 1.5 L6.5 4 L1 6.5" fill="none" stroke="#38bdf8" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
        </marker>
        <marker id="arr-res" viewBox="0 0 8 8" refX="6" refY="4" markerWidth="5" markerHeight="5" orient="auto">
          <path d="M1 1.5 L6.5 4 L1 6.5" fill="none" stroke="#c084fc" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
        </marker>
      </defs>

      <!-- Base rails: Top = REQ (left -> right), Bottom = RES (right -> left) -->
      <line x1="196" y1="30" x2="266" y2="30" stroke="#222c3e" stroke-width="1.5" marker-end="url(#arr-muted)"/>
      <line x1="268" y1="50" x2="198" y2="50" stroke="#222c3e" stroke-width="1.5" marker-end="url(#arr-muted)"/>
      <line x1="472" y1="30" x2="542" y2="30" stroke="#222c3e" stroke-width="1.5" marker-end="url(#arr-muted)"/>
      <line x1="544" y1="50" x2="474" y2="50" stroke="#222c3e" stroke-width="1.5" marker-end="url(#arr-muted)"/>
      <line x1="778" y1="30" x2="848" y2="30" stroke="#222c3e" stroke-width="1.5" marker-end="url(#arr-muted)"/>
      <line x1="850" y1="50" x2="780" y2="50" stroke="#222c3e" stroke-width="1.5" marker-end="url(#arr-muted)"/>

      <text x="232" y="21" text-anchor="middle" fill="#475569" font-size="8.8" font-family="ui-monospace,monospace">REQ</text>
      <text x="508" y="21" text-anchor="middle" fill="#475569" font-size="8.8" font-family="ui-monospace,monospace">REQ</text>
      <text x="814" y="21" text-anchor="middle" fill="#475569" font-size="8.8" font-family="ui-monospace,monospace">REQ</text>
      <text x="232" y="66" text-anchor="middle" fill="#475569" font-size="8.8" font-family="ui-monospace,monospace">RES</text>
      <text x="508" y="66" text-anchor="middle" fill="#475569" font-size="8.8" font-family="ui-monospace,monospace">RES</text>
      <text x="814" y="66" text-anchor="middle" fill="#475569" font-size="8.8" font-family="ui-monospace,monospace">RES</text>

      <line id="req-1" x1="196" y1="30" x2="196" y2="30" stroke="#38bdf8" stroke-width="2" stroke-opacity="0" stroke-linecap="round"/>
      <line id="req-2" x1="472" y1="30" x2="472" y2="30" stroke="#38bdf8" stroke-width="2" stroke-opacity="0" stroke-linecap="round"/>
      <line id="req-3" x1="778" y1="30" x2="778" y2="30" stroke="#38bdf8" stroke-width="2" stroke-opacity="0" stroke-linecap="round"/>
      <line id="res-3" x1="850" y1="50" x2="850" y2="50" stroke="#c084fc" stroke-width="2" stroke-opacity="0" stroke-linecap="round"/>
      <line id="res-2" x1="544" y1="50" x2="544" y2="50" stroke="#c084fc" stroke-width="2" stroke-opacity="0" stroke-linecap="round"/>
      <line id="res-1" x1="268" y1="50" x2="268" y2="50" stroke="#c084fc" stroke-width="2" stroke-opacity="0" stroke-linecap="round"/>

      <circle id="sig-halo" cx="-20" cy="30" r="8" fill="#38bdf8" fill-opacity="0"/>
      <circle id="sig-dot"  cx="-20" cy="30" r="3.2" fill="#e0f2fe" fill-opacity="0"/>

      <g>
        <rect id="box-dev" x="0" y="10" width="196" height="60" rx="9" fill="#121824" stroke="#243044" stroke-width="1.3"/>
        <text x="14" y="32" fill="#f8fafc" font-size="12.2" font-weight="600" id="dev-name">macbook-pro</text>
        <text x="14" y="51" fill="#94a3b8" font-size="10.2" font-family="ui-monospace,monospace" id="dev-sub">192.168.1.10 · opted in</text>
        <g id="dev-ok" opacity="0">
          <rect x="138" y="18" width="46" height="17" rx="8.5" fill="rgba(52,211,153,0.16)" stroke="rgba(52,211,153,0.45)" stroke-width="1"/>
          <text x="161" y="30" text-anchor="middle" fill="#6ee7b7" font-size="9.5" font-weight="700" font-family="ui-monospace,monospace">200 ✓</text>
        </g>
      </g>

      <g>
        <rect id="box-ca" x="268" y="10" width="204" height="60" rx="9" fill="#121824" stroke="#243044" stroke-width="1.3"/>
        <text x="282" y="32" fill="#7dd3fc" font-size="12.2" font-weight="600">Single-Host Leaf CA</text>
        <text x="282" y="51" fill="#94a3b8" font-size="10.2" font-family="ui-monospace,monospace" id="ca-sub">ECDSA ≤24h · TLS 1.3 · H2</text>
      </g>

      <g>
        <rect id="box-plug" x="544" y="10" width="234" height="60" rx="9" fill="#141626" stroke="#2e2b4d" stroke-width="1.3"/>
        <text x="558" y="32" fill="#e2e8f0" font-size="12.2" font-weight="600" id="plug-title">Surge .sgmodule Runtime</text>
        <text x="558" y="51" fill="#94a3b8" font-size="10.2" font-family="ui-monospace,monospace" id="plug-sub">QuickJS · standby</text>
        <g id="plug-tag" opacity="0">
          <rect id="plug-tag-bg" x="742" y="18" width="24" height="18" rx="9" fill="rgba(56,189,248,0.22)" stroke="rgba(56,189,248,0.6)" stroke-width="1"/>
          <text id="plug-tag-txt" x="754" y="30.5" text-anchor="middle" fill="#7dd3fc" font-size="10.5" font-weight="700">1</text>
        </g>
      </g>

      <g>
        <rect id="box-up" x="850" y="10" width="194" height="60" rx="9" fill="#121824" stroke="#213236" stroke-width="1.3"/>
        <text x="864" y="32" fill="#6ee7b7" font-size="12.2" font-weight="600" id="up-title">api.github.com</text>
        <text x="864" y="51" fill="#94a3b8" font-size="10.2" font-family="ui-monospace,monospace" id="up-sub">proxy_jp · TLS verified</text>
      </g>
    </svg>
  </div>

  <div class="workspace">
    <div class="card">
      <div class="card-head">
        <div class="tabs" id="tabs-bar">
          <div class="tab-pill" id="tab-pill"></div>
          <span class="tab active-surge" id="tab-surge">Surge .sgmodule</span>
          <span class="tab" id="tab-go">Native Go Plugin</span>
        </div>
        <span class="badge-mini" id="left-badge">plugins/surge · QuickJS</span>
      </div>
      <div class="card-body">
        <div class="layer" id="left-surge">
          <div class="code-wrap">
            <div class="code-line"><span class="cm"># Drop-in Surge module (Header Rewrite + JS Hook)</span></div>
            <div class="code-line"><span class="sec">[Header Rewrite]</span></div>
            <div class="code-line" id="hl-s1"><span class="step-dot s1" id="dot-s1">1</span><span class="kw">http-request</span> <span class="str">^https://api\\.github\\.com/</span></div>
            <div class="code-line" id="hl-s2">  header-add <span class="ty">X-Kaguya-Rewrite</span> <span class="str">surge/1</span></div>
            <div class="code-line">&nbsp;</div>
            <div class="code-line"><span class="sec">[Script]</span></div>
            <div class="code-line" id="hl-s3"><span class="step-dot s2" id="dot-s2">2</span><span class="fn">gh-release-tag</span> = <span class="ty">type</span>=http-response,</div>
            <div class="code-line" id="hl-s4">  <span class="ty">pattern</span>=<span class="str">^https://api\\.github\\.com/repos/.*/releases</span>,</div>
            <div class="code-line" id="hl-s5">  <span class="ty">requires-body</span>=<span class="num">1</span>, <span class="ty">script-path</span>=<span class="str">annotate.js</span></div>
            <div class="code-line">&nbsp;</div>
            <div class="code-line"><span class="sec">[MITM]</span></div>
            <div class="code-line"><span class="ty">hostname</span> = %APPEND% <span class="str">api.github.com</span></div>
          </div>
          <div class="foot-note">
            <span>$persistentStore isolated per LAN device MAC</span>
            <span style="color:#7dd3fc">QuickJS / cgroup Node.js</span>
          </div>
        </div>

        <div class="layer" id="left-go" style="opacity:0;visibility:hidden">
          <div class="code-wrap">
            <div class="code-line"><span class="cm">// component/plugin — typed streaming middleware</span></div>
            <div class="code-line"><span class="kw">func</span> (p *<span class="ty">YouTubePlugin</span>) <span class="fn">Wrap</span>(</div>
            <div class="code-line">    flow <span class="ty">plugin.Flow</span>, next <span class="ty">plugin.Handler</span>,</div>
            <div class="code-line">) <span class="ty">plugin.Handler</span> {</div>
            <div class="code-line">    <span class="kw">return func</span>(ex *<span class="ty">plugin.Exchange</span>) (</div>
            <div class="code-line">        *<span class="ty">plugin.Response</span>, <span class="ty">error</span>,</div>
            <div class="code-line">    ) {</div>
            <div class="code-line" id="hl-g1"><span class="step-dot s1" id="dot-g1">1</span>        resp, err := <span class="fn">next</span>(ex) <span class="cm">// upstream H3</span></div>
            <div class="code-line">        <span class="kw">if</span> err != <span class="kw">nil</span> { <span class="kw">return nil</span>, err }</div>
            <div class="code-line" id="hl-g2"><span class="step-dot s2" id="dot-g2">2</span>        <span class="kw">return</span> <span class="fn">stripAdPlacements</span>(resp, p.budget)</div>
            <div class="code-line">    }</div>
            <div class="code-line">}</div>
          </div>
          <div class="foot-note">
            <span>Typed Protobuf / gRPC / UMP streaming</span>
            <span style="color:#d8b4fe">membuffer.Budget guarded</span>
          </div>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="card-head">
        <span style="font-size:12.5px;font-weight:600;color:#f8fafc">Live L7 Exchange &amp; Mutation</span>
        <span class="badge-mini" id="right-badge">Flow #101 · TCPv4 (H2)</span>
      </div>
      <div class="card-body">
        <div class="layer" id="right-surge">
          <div class="req-bar">
            <span class="m-post">POST</span>
            <span class="pr-tag">H2</span>
            <span class="url">/repos/LostAttractor/kaguya/releases</span>
          </div>

          <div class="pane">
            <div class="pane-head">
              <span class="pane-title"><span class="dir-tag req">REQ</span> Request Headers</span>
              <span class="status-chip wait" id="s-req-chip">incoming</span>
            </div>
            <div class="pane-body">
              <div class="line dim">Host: api.github.com</div>
              <div class="line redacted">Authorization: [REDACTED] (47 B)</div>
              <div class="line exp added-1" id="s-ins-req"><span class="mini-badge b1">1</span>+ X-Kaguya-Rewrite: surge/1</div>
            </div>
          </div>

          <div class="pane grow">
            <div class="pane-head">
              <span class="pane-title"><span class="dir-tag res">RES</span> Response · application/json</span>
              <span class="status-chip wait" id="s-res-chip">waiting for upstream…</span>
            </div>
            <div class="pane-body">
              <div class="wait-msg" id="s-wait"><span class="wait-dot"></span><span>Waiting for proxy_jp → api.github.com…</span></div>
              <div id="s-res-body" style="opacity:0">
                <div class="line dim">{ "repository": "LostAttractor/kaguya",</div>
                <div class="line">  "tag_name": "v0.9.4",</div>
                <div class="line exp added-2" id="s-ins-res"><span class="mini-badge b2">2</span>+ "gateway_tag": "kaguya-surge-quickjs"</div>
                <div class="line dim">}</div>
              </div>
            </div>
          </div>

          <div class="foot-note">
            <span>Sensitive headers auto-redacted</span>
            <span style="color:#6ee7b7">Export: HAR · CSV · JSONL</span>
          </div>
        </div>

        <div class="layer" id="right-go" style="opacity:0;visibility:hidden">
          <div class="req-bar">
            <span class="m-post">POST</span>
            <span class="pr-tag">H3</span>
            <span class="url">youtubei.googleapis.com/youtubei/v1/player</span>
          </div>

          <div class="pane">
            <div class="pane-head">
              <span class="pane-title"><span class="dir-tag req">REQ</span> Upstream Request</span>
              <span class="status-chip wait" id="g-req-chip">incoming</span>
            </div>
            <div class="pane-body">
              <div class="line dim">Host: youtubei.googleapis.com</div>
              <div class="line redacted">Authorization: [REDACTED] (64 B)</div>
            </div>
          </div>

          <div class="pane grow">
            <div class="pane-head">
              <span class="pane-title"><span class="dir-tag res">RES</span> Streaming Response</span>
              <span class="status-chip wait" id="g-res-chip">waiting for upstream…</span>
            </div>
            <div class="pane-body">
              <div class="wait-msg" id="g-wait"><span class="wait-dot"></span><span>Waiting for proxy_jp → youtubei (QUIC)…</span></div>
              <div id="g-res-body" style="opacity:0">
                <div class="line exp added-2" id="g-ins-hdr"><span class="mini-badge b2">2</span>+ X-Kaguya-Plugin: youtube-adblock/stripped-2</div>
                <div class="line dim">{ "playabilityStatus": { "status": "OK" },</div>
                <div class="line morph-del" id="g-del-ad"><span id="g-del-prefix" style="display:inline-flex;width:13px;justify-content:center;font-weight:700;flex-shrink:0"></span><span id="g-del-text">"adPlacements": [ { "adBreakParams": "..." } ],</span></div>
                <div class="line exp added-2" id="g-ins-ad"><span class="mini-badge b2">2</span>+ "adPlacements": [],</div>
                <div class="line dim">  "streamingData": { "expiresInSeconds": "21540" } }</div>
              </div>
            </div>
          </div>

          <div class="foot-note">
            <span>HTTP/3 QUIC streaming body rewrite</span>
            <span style="color:#d8b4fe">Zero Fake-IP · SNI verified</span>
          </div>
        </div>
      </div>
    </div>
  </div>

  <div class="bypass-bar">
    <div class="bypass-left">
      <span class="bypass-dot"></span>
      <span class="bypass-tag">Default Bypass</span>
      <span>Other LAN hosts &amp; non-MITM domains (e.g. bank.example) stay in eBPF / TLS passthrough — zero MITM overhead</span>
    </div>
    <span class="bypass-right">End-to-end TLS untouched</span>
  </div>
</div>

<script>
const clamp = (u) => Math.max(0, Math.min(1, u));
const ease = (u) => { const c = clamp(u); return c * c * (3 - 2 * c); };
const easeOut = (u) => { const c = clamp(u); return 1 - Math.pow(1 - c, 3); };
const lerp = (a, b, u) => a + (b - a) * u;

const tabsEl = document.getElementById("tabs-bar");
const tabSurgeEl = document.getElementById("tab-surge");
const tabGoEl = document.getElementById("tab-go");
const tabPillEl = document.getElementById("tab-pill");
const measureTab = (el) => {
  const tr = tabsEl.getBoundingClientRect();
  const r = el.getBoundingClientRect();
  return { left: r.left - tr.left - 1, width: r.width };
};
const TAB_GEO = { surge: measureTab(tabSurgeEl), go: measureTab(tabGoEl) };

const setLine = (id, x0, x1, p, opacity, marker) => {
  const el = document.getElementById(id);
  const c = clamp(p);
  const vis = c > 0.005 && opacity > 0.005;
  el.setAttribute("x2", lerp(x0, x1, c).toFixed(2));
  el.setAttribute("stroke-opacity", vis ? opacity.toFixed(3) : "0");
  el.setAttribute("marker-end", c > 0.92 && vis ? marker : "");
};

const setNodeStyle = (id, activeColor, strength, baseStroke = "#243044", baseFill = "#121824", activeFill = "#151d2d") => {
  const el = document.getElementById(id);
  const s = clamp(strength);
  if (s < 0.05) {
    el.setAttribute("stroke", baseStroke);
    el.setAttribute("stroke-width", "1.3");
    el.setAttribute("stroke-opacity", "1");
    el.setAttribute("fill", baseFill);
  } else {
    el.setAttribute("stroke", activeColor);
    el.setAttribute("stroke-width", lerp(1.3, 2.0, s).toFixed(2));
    el.setAttribute("stroke-opacity", lerp(0.45, 1.0, s).toFixed(3));
    el.setAttribute("fill", s > 0.65 ? activeFill : baseFill);
  }
};

const setExpandLine = (id, u, fullHeight = 20) => {
  const el = document.getElementById(id);
  const e = easeOut(u);
  el.style.height = (fullHeight * e).toFixed(2) + "px";
  el.style.opacity = clamp(e * 1.15).toFixed(3);
  el.style.transform = \`translateX(\${((1 - e) * 6).toFixed(2)}px)\`;
};

const setCodeHighlight = (ids, dotId, strength, rgbBg, rgbBorder) => {
  const s = clamp(strength);
  const bg = s > 0.01 ? \`rgba(\${rgbBg},\${(s * 0.14).toFixed(3)})\` : "transparent";
  const bd = s > 0.01 ? \`rgba(\${rgbBorder},\${(s * 0.9).toFixed(3)})\` : "transparent";
  for (const id of ids) {
    const el = document.getElementById(id);
    el.style.background = bg;
    el.style.borderLeftColor = bd;
  }
  const dot = document.getElementById(dotId);
  dot.style.opacity = s > 0.01 ? Math.min(1, s * 1.4).toFixed(3) : "0";
};

window.__renderAt = function(frameIdx) {
  const t = frameIdx / ${FPS};
  const phaseSec = ${PHASE_SEC};
  const isPhase2 = t >= phaseSec;
  const pt = isPhase2 ? t - phaseSec : t;

  // Automatic sliding tab pill + non-overlapping crossfade during pt ∈ [4.64..5.00]
  const slideU = pt < 4.64 ? 0 : ease((pt - 4.64) / 0.34);
  const pillGo = isPhase2 ? 1 - slideU : slideU;
  tabPillEl.style.left = lerp(TAB_GEO.surge.left, TAB_GEO.go.left, pillGo).toFixed(2) + "px";
  tabPillEl.style.width = lerp(TAB_GEO.surge.width, TAB_GEO.go.width, pillGo).toFixed(2) + "px";
  tabPillEl.style.background = \`rgba(\${Math.round(lerp(59, 168, pillGo))},\${Math.round(lerp(130, 85, pillGo))},\${Math.round(lerp(246, 247, pillGo))},0.17)\`;
  tabPillEl.style.borderColor = \`rgba(\${Math.round(lerp(96, 192, pillGo))},\${Math.round(lerp(165, 132, pillGo))},\${Math.round(lerp(250, 252, pillGo))},0.38)\`;

  let showGo = isPhase2;
  let contentOp = 1;
  let contentDy = 0;
  if (pt >= 4.64 && pt < 4.82) {
    const u = ease((pt - 4.64) / 0.18);
    contentOp = 1 - u;
    contentDy = u * 4;
    showGo = isPhase2;
  } else if (pt >= 4.82) {
    const u = ease((pt - 4.82) / 0.18);
    contentOp = u;
    contentDy = (1 - u) * 4;
    showGo = !isPhase2;
  }

  const setLayer = (id, op) => {
    const el = document.getElementById(id);
    el.style.opacity = op.toFixed(3);
    el.style.visibility = op > 0.002 ? "visible" : "hidden";
    el.style.transform = op > 0.002 ? \`translateY(\${contentDy.toFixed(2)}px)\` : "none";
  };
  setLayer("left-surge", showGo ? 0 : contentOp);
  setLayer("right-surge", showGo ? 0 : contentOp);
  setLayer("left-go", showGo ? contentOp : 0);
  setLayer("right-go", showGo ? contentOp : 0);

  const pFade = pt < 4.64 ? 1 : pt < 4.82 ? 1 - ease((pt - 4.64) / 0.18) : 0;

  tabSurgeEl.className = showGo ? "tab" : "tab active-surge";
  tabGoEl.className = showGo ? "tab active-go" : "tab";
  document.getElementById("pill-proto").textContent = showGo ? "ALPN: h3 (QUIC)" : "ALPN: h2";
  document.getElementById("left-badge").textContent = showGo ? "component/plugin · Native Go" : "plugins/surge · QuickJS";
  document.getElementById("right-badge").textContent = showGo ? "Flow #109 · UDPv4 (H3)" : "Flow #101 · TCPv4 (H2)";
  document.getElementById("dev-name").textContent = showGo ? "apple-tv" : "macbook-pro";
  document.getElementById("dev-sub").textContent = showGo ? "192.168.1.32 · opted in" : "192.168.1.10 · opted in";
  document.getElementById("ca-sub").textContent = showGo ? "ECDSA ≤24h · TLS 1.3 · H3" : "ECDSA ≤24h · TLS 1.3 · H2";
  document.getElementById("plug-title").textContent = showGo ? "Native Go: youtube-adblock" : "Surge .sgmodule Runtime";
  document.getElementById("up-title").textContent = showGo ? "youtubei.googleapis.com" : "api.github.com";

  const sigHalo = document.getElementById("sig-halo");
  const sigDot = document.getElementById("sig-dot");
  let sigX = -20, sigY = 30, sigOp = 0, sigColor = "#38bdf8", sigCore = "#e0f2fe";
  const placeSig = (x0, x1, y, u, isRes = false) => {
    if (u > 0.01 && u < 0.99) {
      sigX = lerp(x0, x1, u);
      sigY = y;
      sigOp = Math.sin(u * Math.PI) * pFade;
      sigColor = isRes ? "#c084fc" : "#38bdf8";
      sigCore = isRes ? "#f3e8ff" : "#e0f2fe";
    }
  };

  const renderPipeline = (cfg) => {
    const r1 = ease((pt - 0.10) / 0.34);
    const r2 = ease((pt - 0.56) / 0.34);
    const r3 = ease((pt - cfg.r3Start) / 0.36);
    const s3 = ease((pt - cfg.s3Start) / 0.35);
    const s2 = ease((pt - cfg.s2Start) / 0.22);
    const s1 = ease((pt - cfg.s1Start) / 0.22);

    setLine("req-1", 196, 266, r1, 0.92 * pFade, "url(#arr-req)");
    setLine("req-2", 472, 542, r2, 0.92 * pFade, "url(#arr-req)");
    setLine("req-3", 778, 848, r3, 0.92 * pFade, "url(#arr-req)");
    setLine("res-3", 850, 780, s3, 0.95 * pFade, "url(#arr-res)");
    setLine("res-2", 544, 474, s2, 0.95 * pFade, "url(#arr-res)");
    setLine("res-1", 268, 198, s1, 0.95 * pFade, "url(#arr-res)");

    placeSig(196, 266, 30, r1, false);
    placeSig(472, 542, 30, r2, false);
    placeSig(778, 848, 30, r3, false);
    placeSig(850, 780, 50, s3, true);
    placeSig(544, 474, 50, s2, true);
    placeSig(268, 198, 50, s1, true);

    const devAct = pt < 0.45 ? 0.95 : s1 > 0.9 ? 1.0 : 0.22;
    const caAct = r1 > 0.85 && r2 < 0.85 ? 1.0 : r1 > 0.85 ? 0.25 : 0;
    const plugIs1 = pt >= 0.90 && pt < cfg.plug1End;
    const plugIs2 = pt >= cfg.plug2Start && pt < cfg.plugDoneStart;
    const plugDone = pt >= cfg.plugDoneStart;
    const plugAct = (plugIs1 || plugIs2) ? 1.0 : plugDone ? 0.35 : 0;
    const upAct = r3 > 0.88 && s3 < 0.5 ? 1.0 : r3 > 0.88 ? 0.32 : 0;
    const step2Active = plugIs2 || plugDone;
    const step1Shown = cfg.stickyStep1 ? pt >= 0.90 : plugIs1;

    setNodeStyle("box-dev", s1 > 0.9 ? "#34d399" : "#38bdf8", devAct * pFade, "#243044", "#121824", s1 > 0.9 ? "#11221e" : "#131e2f");
    setNodeStyle("box-ca", "#38bdf8", caAct * pFade, "#243044", "#121824", "#131f30");
    setNodeStyle("box-plug", step2Active ? "#c084fc" : "#38bdf8", plugAct * pFade, "#2e2b4d", "#141626", step2Active ? "#1d1732" : "#131e31");
    setNodeStyle("box-up", "#34d399", upAct * pFade, "#213236", "#121824", "#11221e");

    document.getElementById("dev-ok").setAttribute("opacity", (ease(clamp((pt - cfg.devOkStart) / 0.16)) * pFade).toFixed(3));
    const plugSub = document.getElementById("plug-sub");
    plugSub.textContent = step2Active ? cfg.plug2Text : step1Shown ? cfg.plug1Text : cfg.plugIdleText;
    plugSub.setAttribute("fill", step2Active ? "#d8b4fe" : step1Shown ? "#7dd3fc" : "#94a3b8");

    document.getElementById("plug-tag").setAttribute("opacity", ((step1Shown || step2Active) ? pFade : 0).toFixed(3));
    document.getElementById("plug-tag-bg").setAttribute("fill", step2Active ? "rgba(167,139,250,0.24)" : "rgba(56,189,248,0.22)");
    document.getElementById("plug-tag-bg").setAttribute("stroke", step2Active ? "rgba(192,132,252,0.65)" : "rgba(56,189,248,0.6)");
    document.getElementById("plug-tag-txt").textContent = step2Active ? "2" : "1";
    document.getElementById("plug-tag-txt").setAttribute("fill", step2Active ? "#d8b4fe" : "#7dd3fc");

    const upSub = document.getElementById("up-sub");
    upSub.textContent = r3 > 0.88 ? cfg.upDoneText : cfg.upIdleText;
    upSub.setAttribute("fill", r3 > 0.88 ? "#6ee7b7" : "#94a3b8");
  };

  if (!isPhase2) {
    renderPipeline({
      r3Start: 1.82, s3Start: 2.55, s2Start: 3.65, s1Start: 3.85,
      plug1End: 2.15, plug2Start: 2.90, plugDoneStart: 3.85, devOkStart: 4.00,
      stickyStep1: false,
      plug1Text: "① header-rewrite · 0.14ms",
      plug2Text: "② script: annotate.js · 0.42ms",
      plugIdleText: "QuickJS · ready",
      upDoneText: "200 OK · 14ms · TLS verified",
      upIdleText: "proxy_jp · TLS verified",
    });

    const h1 = clamp((pt - 0.92) / 0.32);
    const h2 = clamp((pt - 2.92) / 0.32);
    const s1Str = pt < 0.92 ? 0 : pt < 2.90 ? ease((pt - 0.92) / 0.22) : 0.32 * pFade;
    const s2Str = pt < 2.92 ? 0 : ease((pt - 2.92) / 0.22) * pFade;
    setCodeHighlight(["hl-s1", "hl-s2"], "dot-s1", s1Str, "56,189,248", "56,189,248");
    setCodeHighlight(["hl-s3", "hl-s4", "hl-s5"], "dot-s2", s2Str, "168,85,247", "192,132,252");

    setExpandLine("s-ins-req", h1, 20);
    const sReqChip = document.getElementById("s-req-chip");
    if (pt >= 0.96) {
      sReqChip.className = "status-chip hook1";
      sReqChip.textContent = "① +1 header · 0.14ms";
    } else {
      sReqChip.className = "status-chip wait";
      sReqChip.textContent = "incoming";
    }

    const resArr = ease((pt - 2.16) / 0.24);
    document.getElementById("s-wait").style.opacity = (1 - resArr).toFixed(3);
    document.getElementById("s-res-body").style.opacity = resArr.toFixed(3);
    setExpandLine("s-ins-res", h2, 20);
    const sResChip = document.getElementById("s-res-chip");
    if (pt >= 2.96) {
      sResChip.className = "status-chip hook2";
      sResChip.textContent = "200 OK · ② body annotated";
    } else if (pt >= 2.16) {
      sResChip.className = "status-chip ok";
      sResChip.textContent = "200 OK · 14ms";
    } else {
      sResChip.className = "status-chip wait";
      sResChip.textContent = "waiting for upstream…";
    }
  } else {
    renderPipeline({
      r3Start: 1.10, s3Start: 2.05, s2Start: 3.45, s1Start: 3.65,
      plug1End: 1.46, plug2Start: 2.40, plugDoneStart: 3.65, devOkStart: 3.80,
      stickyStep1: true,
      plug1Text: "① next(ex) · H3 upstream",
      plug2Text: "② stripAdPlacements · 0.82ms",
      plugIdleText: "component/plugin · ready",
      upDoneText: "200 OK · 19ms · H3 verified",
      upIdleText: "proxy_jp · QUIC verified",
    });

    const g1Str = pt < 0.92 ? 0 : pt < 2.40 ? ease((pt - 0.92) / 0.22) : 0.32 * pFade;
    const g2Str = pt < 2.42 ? 0 : ease((pt - 2.42) / 0.22) * pFade;
    setCodeHighlight(["hl-g1"], "dot-g1", g1Str, "56,189,248", "56,189,248");
    setCodeHighlight(["hl-g2"], "dot-g2", g2Str, "168,85,247", "192,132,252");

    const gReqChip = document.getElementById("g-req-chip");
    if (pt >= 0.95) {
      gReqChip.className = "status-chip hook1";
      gReqChip.textContent = "① forwarded via H3";
    } else {
      gReqChip.className = "status-chip wait";
      gReqChip.textContent = "incoming";
    }

    const resArr = ease((pt - 1.44) / 0.24);
    document.getElementById("g-wait").style.opacity = (1 - resArr).toFixed(3);
    document.getElementById("g-res-body").style.opacity = resArr.toFixed(3);

    const delEl = document.getElementById("g-del-ad");
    const delPrefix = document.getElementById("g-del-prefix");
    const delText = document.getElementById("g-del-text");
    const delU = ease(clamp((pt - 2.42) / 0.26));
    delEl.style.background = delU > 0.01 ? \`rgba(244,63,94,\${(delU * 0.13).toFixed(3)})\` : "transparent";
    delEl.style.borderLeftColor = delU > 0.01 ? \`rgba(244,63,94,\${(delU * 0.72).toFixed(3)})\` : "transparent";
    delEl.style.color = delU > 0.45 ? "#fda4af" : "#cbd5e1";
    delPrefix.textContent = delU > 0.45 ? "-" : " ";
    delText.style.opacity = lerp(1.0, 0.78, delU).toFixed(3);

    setExpandLine("g-ins-hdr", clamp((pt - 2.46) / 0.30), 20);
    setExpandLine("g-ins-ad", clamp((pt - 2.58) / 0.30), 20);

    const gResChip = document.getElementById("g-res-chip");
    if (pt >= 2.48) {
      gResChip.className = "status-chip hook2";
      gResChip.textContent = "200 OK · ② ads stripped (0.82ms)";
    } else if (pt >= 1.44) {
      gResChip.className = "status-chip ok";
      gResChip.textContent = "200 OK · 19ms (raw)";
    } else {
      gResChip.className = "status-chip wait";
      gResChip.textContent = "waiting for upstream…";
    }
  }

  sigHalo.setAttribute("cx", sigX.toFixed(2));
  sigHalo.setAttribute("cy", sigY.toFixed(2));
  sigHalo.setAttribute("fill", sigColor);
  sigHalo.setAttribute("fill-opacity", (sigOp * 0.32).toFixed(3));
  sigDot.setAttribute("cx", sigX.toFixed(2));
  sigDot.setAttribute("cy", sigY.toFixed(2));
  sigDot.setAttribute("fill", sigCore);
  sigDot.setAttribute("fill-opacity", sigOp.toFixed(3));
};
</script>
</body></html>`;

const workDir = await mkdtemp(join(tmpdir(), "kaguya-mitm-demo-"));
try {
  await withChromePage({}, async ({ call, js, frameId }) => {
    await call("Emulation.setDefaultBackgroundColorOverride", { color: { r: 0, g: 0, b: 0, a: 0 } });
    await call("Emulation.setDeviceMetricsOverride", { width: W, height: H, deviceScaleFactor: 1, mobile: false });
    await call("Page.setDocumentContent", { frameId, html });

    for (let i = 0; i < TOTAL_FRAMES; i++) {
      await js(`window.__renderAt(${i}); true`);
      const img = await call("Page.captureScreenshot", { format: "png" });
      await writeFile(join(workDir, `f_${String(i).padStart(4, "0")}.png`), Buffer.from(img.data, "base64"));
    }
  });

  if (previewDir) {
    await mkdir(previewDir, { recursive: true });
    for (const [name, idx] of [["mitm-s1.png", 85], ["mitm-s2.png", 215], ["mitm-g1.png", 415], ["mitm-g2.png", 510]] as const) {
      await writeFile(join(previewDir, name), await readFile(join(workDir, `f_${String(idx).padStart(4, "0")}.png`)));
    }
  }

  const inputPattern = join(workDir, "f_%04d.png");
  encodeWebP({
    inputPattern,
    outputPath: outWebp,
    fps: FPS,
    preset: "text",
    quality: 90,
    compressionLevel: 5,
  });
  console.log("Encoded:", outWebp);

  if (outMp4) {
    await encodeMP4({
      inputPattern,
      outputPath: outMp4,
      width: W,
      height: H,
      bgColor: "#0b0f16",
      fps: FPS,
      crf: 14,
    });
    console.log("Encoded:", outMp4);
  }
} finally {
  await rm(workDir, { recursive: true, force: true });
}
