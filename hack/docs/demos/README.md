# Documentation Demo Generators

Generate the documentation demos as 60fps animated WebP files in `build/demos/`. Chromium captures two pixels per CSS pixel on each axis. The full-size WebP files use lossless RGB encoding to preserve small text and colored lines. Optional MP4 exports use the original viewport dimensions.

To publish an updated demo, upload the WebP to the `kaguya-assets` R2 bucket under a new key such as `demos/v3/demo-mitm-l7.webp`, with content type `image/webp`. Use its public URL on `https://kaguya-assets.lostattractor.net` in both READMEs and the English and Chinese configuration guides. Keep previously published keys so older revisions can still display their demos.

## Prerequisites

- Go 1.27+ (for `tui` and `cli` captures against the real `client/tui`, `client/cli`, and `client/status` packages)
- Node.js 26.13+ with frontend dependencies installed (`pnpm install --frozen-lockfile`)
- `chromium` (override via `CHROMIUM=/path/to/chromium`)
- `ffmpeg` built with `libwebp_anim` (and `libx264` when using `--mp4-dir`)
- `openssl` (for `pancake` self-signed local TLS server)

## Usage

```bash
# Regenerate all 4 animated WebP demos into build/demos/
node --run generate-demos

# Create the smaller inline Pancake animation after rendering the full-size WebP
ffmpeg -i build/demos/demo-pancake-web.webp -vf 'fps=30,scale=1440:-1:flags=lanczos,format=yuva420p' \
  -c:v libwebp_anim -quality 76 -compression_level 5 -loop 0 build/demos/demo-pancake-web-preview.webp

# Regenerate a subset into a scratch directory with MP4 copies + preview PNGs
node hack/docs/demos/generate.mjs --only mitm,tui --out-dir /tmp/kaguya-webp --mp4-dir /tmp/kaguya-mp4 --preview-dir /tmp/kaguya-previews

# Iterate on Pancake Web choreography without rebuilding Vite each run
(cd web && node --import tsx build.ts /tmp/kaguya-web-dist)
node hack/docs/demos/generate.mjs --only pancake --web-dist /tmp/kaguya-web-dist
```

## Layout

| File | Output | Notes |
| --- | --- | --- |
| `record-pancake.mts` + `lib/pancake-fixtures.mts` | `build/demos/demo-pancake-web.webp` | Builds `web/`, serves mock APIs reusing `web/tests/observe-fixtures.ts`, steps a deterministic virtual clock (`rAF` + CSS Animations), and applies anti-aliased rounded corners. Embed the preview and link it to the full-size WebP. |
| `record-mitm.mts` | `build/demos/demo-mitm-l7.webp` | Self-contained 60fps HTML/SVG round-trip animation illustrating Surge `.sgmodule` (H2) and Native Go Plugin (H3) middleware hooks. |
| `capture/{main,tui,cli}.go` + `render-terminal.mts` | `build/demos/demo-moon-tui.webp`, `build/demos/demo-cli-explain.webp` | Captures real ANSI frames from Go packages and renders them at 60fps lossless WebP inside a rounded terminal window. |
| `lib/{chrome,ffmpeg,paths}.mts` | Shared helpers | Headless Chromium CDP session lifecycle, 60fps symlink expansion (avoiding `ffmpeg -f concat` 25 tbn quantization), and WebP/MP4 encoding. |
