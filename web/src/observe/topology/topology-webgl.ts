import {
  AddEquation,
  BufferAttribute,
  BufferGeometry,
  CustomBlending,
  DoubleSide,
  DynamicDrawUsage,
  Float32BufferAttribute,
  InstancedBufferAttribute,
  InstancedBufferGeometry,
  Mesh,
  OneFactor,
  OneMinusSrcAlphaFactor,
  OrthographicCamera,
  Scene,
  ShaderMaterial,
  WebGLRenderer,
} from "three";
import type { CubicBezierSegment } from "./topology-layout.ts";
import { RIBBON_SAMPLES, parseCssColorRGB01, sameFilaments, type ActiveFilamentDescriptor } from "./topology-pulse-geometry.ts";

function createWebGL2Renderer(canvas: HTMLCanvasElement): WebGLRenderer | null {
  try {
    const gl = canvas.getContext("webgl2", {
      alpha: true,
      // The shaders feather the light edges without a multisampled viewport.
      antialias: false,
      depth: false,
      stencil: false,
      premultipliedAlpha: true,
      preserveDrawingBuffer: false,
      powerPreference: "high-performance",
    });
    if (!gl) return null;
    const renderer = new WebGLRenderer({ canvas, context: gl, alpha: true });
    renderer.setClearColor(0x000000, 0);
    renderer.autoClear = true;
    return renderer;
  } catch {
    return null;
  }
}

function syncOrthoCamera(
  camera: OrthographicCamera,
  width: number,
  height: number,
  ox: number,
  oy: number,
  scale: number,
) {
  const safeScale = Math.max(0.05, scale);
  camera.left = -ox / safeScale;
  camera.right = (width - ox) / safeScale;
  camera.top = -oy / safeScale;
  camera.bottom = (height - oy) / safeScale;
  camera.updateProjectionMatrix();
}

// ── Polyline Tessellation Helper ───────────────────────────────────────────────────────

interface PolylineSample {
  xs: number[];
  ys: number[];
  dists: number[];
}

function tessellateSegments(segments: readonly CubicBezierSegment[]): PolylineSample {
  const xs: number[] = [];
  const ys: number[] = [];
  const dists: number[] = [];
  let accDist = 0;

  for (let s = 0; s < segments.length; s++) {
    const seg = segments[s]!;
    const chord = Math.hypot(seg.x2 - seg.x1, seg.y2 - seg.y1);
    const ctrlDev =
      Math.hypot(seg.cx1 - (seg.x1 + (seg.x2 - seg.x1) / 3), seg.cy1 - (seg.y1 + (seg.y2 - seg.y1) / 3)) +
      Math.hypot(seg.cx2 - (seg.x1 + ((seg.x2 - seg.x1) * 2) / 3), seg.cy2 - (seg.y1 + ((seg.y2 - seg.y1) * 2) / 3));
    const steps = ctrlDev < 0.75 ? 1 : Math.max(10, Math.min(24, Math.ceil(chord / 18)));
    const startIdx = s === 0 ? 0 : 1;
    for (let i = startIdx; i <= steps; i++) {
      const t = i / steps;
      const mt = 1 - t;
      const x =
        mt * mt * mt * seg.x1 +
        3 * mt * mt * t * seg.cx1 +
        3 * mt * t * t * seg.cx2 +
        t * t * t * seg.x2;
      const y =
        mt * mt * mt * seg.y1 +
        3 * mt * mt * t * seg.cy1 +
        3 * mt * t * t * seg.cy2 +
        t * t * t * seg.y2;
      if (xs.length > 0) {
        const dx = x - xs[xs.length - 1]!;
        const dy = y - ys[ys.length - 1]!;
        const d = Math.hypot(dx, dy);
        if (d < 1e-4 && i < steps) continue;
        accDist += d;
      }
      xs.push(x);
      ys.push(y);
      dists.push(accDist);
    }
  }
  return { xs, ys, dists };
}

const LIFT_LUMINANCE_GLSL = /* glsl */ `
  vec3 liftLuminance(vec3 c, float isDark) {
    float lum = dot(c, vec3(0.299, 0.587, 0.114));
    float maxC = max(c.r, max(c.g, c.b));
    vec3 vivid = maxC > 0.001 ? mix(c, c / maxC, isDark > 0.5 ? 0.24 : 0.44) : c;
    float floorLum = isDark > 0.5 ? 0.48 : 0.38;
    float lift = lum < floorLum ? (floorLum - lum) * (isDark > 0.5 ? 0.42 : 0.58) : 0.0;
    return clamp(vivid + vec3(lift), 0.0, 1.0);
  }
`;

const FILAMENT_VERT = /* glsl */ `
  attribute vec2 aNormal;
  attribute float aSide;
  attribute float aHalfWidth;
  attribute float aArcDist;
  attribute vec4 aColor;
  attribute vec3 aFlowParams; // x = speedPxPerSec, y = phase, z = dir (+1 fwd, -1 rev)

  uniform float uPixelWorld;
  uniform float uIsDark;

  varying float vSide;
  varying float vArcDist;
  varying vec4 vColor;
  varying vec3 vFlowParams;

  ${LIFT_LUMINANCE_GLSL}

  void main() {
    float hw = max(aHalfWidth, 2.0 * uPixelWorld);
    vec2 pos = position.xy + aNormal * (aSide * hw);
    vSide = aSide;
    vArcDist = aArcDist;
    vColor = vec4(liftLuminance(aColor.rgb, uIsDark), aColor.a);
    vFlowParams = aFlowParams;
    gl_Position = projectionMatrix * modelViewMatrix * vec4(pos, position.z, 1.0);
  }
`;

const FILAMENT_FRAG = /* glsl */ `
  precision highp float;
  uniform float uTime;
  uniform float uIsDark;

  varying float vSide;
  varying float vArcDist;
  varying vec4 vColor;
  varying vec3 vFlowParams;

  void main() {
    // Delicate energized optical fiber carrying a gentle directional shimmer
    float core = exp(-vSide * vSide * 9.5);
    float cladding = exp(-vSide * vSide * 2.1) * (uIsDark > 0.5 ? 0.28 : 0.16);
    float transverse = clamp(core + cladding, 0.0, 1.0);

    float dir = vFlowParams.z;
    float spd = vFlowParams.x;
    float ph = vFlowParams.y * 6.2831853;
    float primaryArg = (vArcDist * 0.048) - (dir * uTime * spd * 0.048) + ph;
    float harmonicArg = (vArcDist * 0.112) - (dir * uTime * spd * 0.092) + ph * 1.7;
    float primaryWave = pow(0.5 + 0.5 * sin(primaryArg), 2.1);
    float harmonicWave = 0.5 + 0.5 * sin(harmonicArg);
    float wave = 0.28 + 0.72 * (0.74 * primaryWave + 0.26 * harmonicWave);

    float a = vColor.a * transverse * wave;
    if (a <= 0.004) discard;
    vec3 rgb = mix(vColor.rgb, vec3(0.96, 0.99, 1.0), core * primaryWave * (uIsDark > 0.5 ? 0.42 : 0.26));
    gl_FragColor = vec4(rgb * a, clamp(a, 0.0, 1.0));
  }
`;

// Sub-layer B: Silky, tapered luminous optical-fiber light stream hugging the exact curve
const WAKE_VERT = /* glsl */ `
  attribute float aAlong; // 0 = tail tip, 1 = leading wavefront tip
  attribute float aSide;  // -1..+1 across optical aura ribbon width
  attribute vec4 aColor;

  uniform float uIsDark;

  varying float vAlong;
  varying float vSide;
  varying vec4 vColor;

  ${LIFT_LUMINANCE_GLSL}

  void main() {
    vAlong = aAlong;
    vSide = aSide;
    vColor = vec4(liftLuminance(aColor.rgb, uIsDark), aColor.a);
    gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
  }
`;

const WAKE_FRAG = /* glsl */ `
  precision highp float;
  uniform float uIsDark;
  uniform float uTime;

  varying float vAlong;
  varying float vSide;
  varying vec4 vColor;

  void main() {
    float t = clamp(vAlong, 0.0, 1.0);
    // Graceful comet-silk taper: whisper-thin tail gathering energy into an incandescent wavefront
    float tailFade = smoothstep(0.0, 0.14, t) * pow(t, 1.85);
    float headJoin = 1.0 - smoothstep(0.92, 1.0, t) * 0.14;
    float axial = tailFade * headJoin;

    // 3-scale optical cross-section: razor incandescent filament -> saturated chromatic beam -> airy bloom
    float s2 = vSide * vSide;
    float edgeFade = smoothstep(1.0, 0.78, abs(vSide));
    float hotSpine = exp(-s2 * 28.0) * pow(t, 1.25);
    float chromaBeam = exp(-s2 * 6.2);
    float halo = exp(-s2 * 1.65) * (uIsDark > 0.5 ? 0.42 : 0.30);

    // Subtle organic energy ripple gliding backward along the luminous tail
    float ripple = 0.89 + 0.11 * sin(t * 15.0 - uTime * 10.5);
    float spark = 0.90 + 0.10 * sin(t * 24.0 - uTime * 14.5);
    vec3 vivid = vColor.rgb;
    vec3 incandescent = mix(vivid, vec3(0.97, 0.995, 1.0), uIsDark > 0.5 ? 0.84 : 0.90);

    if (uIsDark > 0.5) {
      float bodyIntensity = (chromaBeam * 0.84 + halo) * axial * ripple * edgeFade;
      float spineIntensity = hotSpine * axial * spark * edgeFade;
      vec3 rgb = vivid * bodyIntensity + incandescent * spineIntensity * 0.88;
      float a = clamp((bodyIntensity * 0.86 + spineIntensity * 0.65) * vColor.a, 0.0, 0.96);
      if (a <= 0.004) discard;
      gl_FragColor = vec4(rgb * vColor.a, a);
    } else {
      float bodyIntensity = (chromaBeam * 0.92 + halo) * axial * ripple * edgeFade;
      float spineIntensity = hotSpine * axial * spark * edgeFade;
      float a = clamp((bodyIntensity + spineIntensity * 0.52) * vColor.a, 0.0, 0.95);
      if (a <= 0.004) discard;
      float coreMix = clamp(spineIntensity / max(0.08, bodyIntensity * 0.85 + spineIntensity * 0.75), 0.0, 0.84);
      vec3 rgb = mix(vivid, vec3(1.0), coreMix);
      gl_FragColor = vec4(rgb * a, a);
    }
  }
`;

// Sub-layer C: Radiant living photon wavefront aligned to the fiber tangent
const ORB_VERT = /* glsl */ `
  attribute vec3 aPos;
  attribute float aRadius;
  attribute vec4 aColor;
  attribute float aSpotlight;
  attribute vec2 aDir; // unit tangent (tx, ty) along the fiber at the leading wavefront

  uniform float uIsDark;
  uniform float uTime;

  varying vec2 vUv;
  varying vec4 vColor;
  varying float vBreathe;
  varying float vFlareScale;

  ${LIFT_LUMINANCE_GLSL}

  void main() {
    float len = length(aDir);
    vec2 tangent = len > 1e-4 ? aDir / len : vec2(1.0, 0.0);
    vec2 normal = vec2(-tangent.y, tangent.x);
    // Generous optical halo envelope so soft bloom feathers completely to zero inside the quad
    float halfParallel = aRadius * 2.85;
    float halfPerp = aRadius * 2.04;
    vec2 offset = tangent * (position.x * halfParallel) + normal * (position.y * halfPerp);
    float seed = fract(dot(aColor.rgb, vec3(12.9898, 78.233, 37.719))) * 6.2831853;
    float breathe = 0.92 + 0.08 * sin(uTime * 5.2 + seed);
    vUv = position.xy;
    vColor = vec4(liftLuminance(aColor.rgb, uIsDark), aColor.a);
    vBreathe = breathe;
    vFlareScale = breathe * (1.0 + 0.16 * aSpotlight);
    gl_Position = projectionMatrix * modelViewMatrix * vec4(aPos.xy + offset, aPos.z, 1.0);
  }
`;

const ORB_FRAG = /* glsl */ `
  precision highp float;
  uniform float uIsDark;

  varying vec2 vUv;
  varying vec4 vColor;
  varying float vBreathe;
  varying float vFlareScale;

  void main() {
    float d2 = dot(vUv, vUv);
    if (d2 > 1.0) discard;
    float d = sqrt(d2);
    float edgeFade = smoothstep(1.0, 0.72, d);

    // Asymmetric optical photon: pinpoint incandescent core + delicate tangent/cross star glint + soft bloom
    float px = vUv.x > 0.0 ? vUv.x * 2.25 : vUv.x * 1.48;
    float py = vUv.y * 2.45;
    float core = exp(-(px * px + py * py) * 4.2) * vBreathe;

    float longGlint = exp(-(vUv.x * vUv.x * 3.8 + vUv.y * vUv.y * 36.0)) * 0.72;
    float crossGlint = exp(-(vUv.x * vUv.x * 34.0 + vUv.y * vUv.y * 7.2)) * 0.28;
    float flare = (longGlint + crossGlint) * vFlareScale;

    vec2 coronaP = vec2(vUv.x * 1.25, vUv.y * 1.48);
    float corona = exp(-dot(coronaP, coronaP) * 4.4) * 0.82;
    float bloom = exp(-d2 * 3.8) * (uIsDark > 0.5 ? 0.50 : 0.34);

    vec3 vivid = vColor.rgb;
    vec3 hotWhite = mix(vivid, vec3(0.98, 0.995, 1.0), uIsDark > 0.5 ? 0.88 : 0.94);

    if (uIsDark > 0.5) {
      vec3 rgb = (vivid * (corona * 0.90 + bloom * 0.85) + hotWhite * (core * 0.95 + flare * 0.58)) * edgeFade;
      float a = clamp((bloom * 0.65 + corona * 0.85 + core * 0.95 + flare * 0.52) * edgeFade * vColor.a, 0.0, 0.96);
      if (a <= 0.004) discard;
      gl_FragColor = vec4(rgb * vColor.a, a);
    } else {
      float glow = (corona * 0.96 + bloom * 0.95) * edgeFade;
      float spark = (core * 1.08 + flare * 0.44) * edgeFade;
      float a = clamp((glow + spark * 0.76) * vColor.a, 0.0, 0.96);
      if (a <= 0.004) discard;
      float coreMix = clamp(spark / max(0.10, glow * 0.92 + spark), 0.0, 0.88);
      vec3 rgb = mix(vivid, vec3(1.0), coreMix);
      gl_FragColor = vec4(rgb * a, a);
    }
  }
`;

// Sub-layer D: Crisp port-socket caustic flare + inward optical spill at card wire junctions
const PORT_WARMTH_VERT = /* glsl */ `
  attribute vec3 aPos;     // xy = port center, z = z-depth
  attribute float aRadius;
  attribute float aSide;   // +1 right-facing inward fan (left port), -1 left-facing inward fan (right port)
  attribute vec4 aColor;

  uniform float uIsDark;

  varying vec2 vUv;
  varying float vSide;
  varying vec4 vColor;

  ${LIFT_LUMINANCE_GLSL}

  void main() {
    vUv = position.xy;
    vSide = aSide;
    vColor = vec4(liftLuminance(aColor.rgb, uIsDark), aColor.a);
    gl_Position = projectionMatrix * modelViewMatrix * vec4(aPos.xy + position.xy * aRadius, aPos.z, 1.0);
  }
`;

const PORT_WARMTH_FRAG = /* glsl */ `
  precision highp float;
  uniform float uIsDark;

  varying vec2 vUv;
  varying float vSide;
  varying vec4 vColor;

  void main() {
    float d2 = dot(vUv, vUv);
    if (d2 > 1.0) discard;
    float d = sqrt(d2);
    float edgeFade = smoothstep(1.0, 0.75, d);

    // Localized radiant caustic diamond gleam right at the wire-to-card socket junction
    float socketSpark = exp(-(vUv.x * vUv.x * 32.0 + vUv.y * vUv.y * 12.0)) * (uIsDark > 0.5 ? 0.95 : 0.74);
    float crossSpark = exp(-(vUv.x * vUv.x * 14.0 + vUv.y * vUv.y * 42.0)) * (uIsDark > 0.5 ? 0.36 : 0.22);
    float inwardMask = smoothstep(-0.08, 0.06, vUv.x * vSide);
    float inwardFan = pow(max(0.0, 1.0 - d), 1.85) * inwardMask * (uIsDark > 0.5 ? 0.62 : 0.38);

    float spark = socketSpark + crossSpark;
    float intensity = clamp((spark + inwardFan) * edgeFade, 0.0, 1.0);
    float a = vColor.a * intensity;
    if (a <= 0.004) discard;
    vec3 rgb = mix(vColor.rgb, vec3(0.98, 0.995, 1.0), clamp(spark * (uIsDark > 0.5 ? 0.72 : 0.58), 0.0, 0.90));
    gl_FragColor = vec4(rgb * a, clamp(a, 0.0, 1.0));
  }
`;

// Sub-layer E: Unmistakable "流光溢彩" directional optical-glass card tint sweep + ambient breathing edge aura
const CARD_FLASH_VERT = /* glsl */ `
  attribute vec4 aRect;   // x, y, width, height (world coords)
  attribute vec4 aColor;  // r, g, b, energy
  attribute float aSide;  // +1 left impact bias, -1 right impact bias, 0 symmetric / ambient breathing aura
  attribute vec2 aSweep;  // x = sweepProgress (0..1 across card), y = sweepDir (+1 L->R, -1 R->L, 0 ambient breathing)

  uniform float uIsDark;
  uniform float uTime;

  varying vec2 vLocal;
  varying vec3 vBox;          // xy = halfSize, z = corner radius
  varying vec4 vColor;
  varying vec4 vSweepParams;  // x = hasSweep, y = isHubTransit, z = sweepFront, w = invBandWidth
  varying vec4 vMotionParams; // x = sweepEnvelope, y = breathe, z = sweepDir, w = iridOffset
  varying float vAmbientOffset;

  ${LIFT_LUMINANCE_GLSL}

  void main() {
    float pad = 12.0;
    vec2 size = aRect.zw;
    vec2 halfSize = size * 0.5;
    vec2 center = aRect.xy + halfSize;
    vec2 local = position.xy * (halfSize + vec2(pad));
    float seed = aRect.x * 0.017 + aRect.y * 0.023;
    float hasSweep = step(0.5, abs(aSweep.y));
    float isHubTransit = (1.0 - step(0.5, abs(aSide))) * hasSweep;
    float sweepSpan = mix(1.45, 1.28, isHubTransit);
    float sweepFront = aSweep.y > 0.0 ? mix(-sweepSpan, sweepSpan, aSweep.x) : mix(sweepSpan, -sweepSpan, aSweep.x);
    float invBandWidth = 1.0 / mix(0.54, 0.40, isHubTransit);
    float sweepEnvelope = smoothstep(0.0, 0.12, aSweep.x) * (1.0 - smoothstep(0.80, 1.0, aSweep.x));
    float breathe = 0.62 + 0.38 * sin(uTime * 1.9 + seed);
    float iridOffset = hasSweep > 0.5 ? aSweep.x * 6.2831853 * aSweep.y : uTime * 1.2 + seed;

    vLocal = local;
    vBox = vec3(halfSize, min(8.0, min(size.x, size.y) * 0.45));
    vColor = vec4(liftLuminance(aColor.rgb, uIsDark), aColor.a);
    vSweepParams = vec4(hasSweep, isHubTransit, sweepFront, invBandWidth);
    vMotionParams = vec4(sweepEnvelope, breathe, aSweep.y, iridOffset);
    vAmbientOffset = uTime * 1.4 - seed;
    gl_Position = projectionMatrix * modelViewMatrix * vec4(center + local, 0.45, 1.0);
  }
`;

const CARD_FLASH_FRAG = /* glsl */ `
  precision highp float;
  uniform float uIsDark;
  uniform float uPixelWorld;

  varying vec2 vLocal;
  varying vec3 vBox;
  varying vec4 vColor;
  varying vec4 vSweepParams;
  varying vec4 vMotionParams;
  varying float vAmbientOffset;

  float sdRoundedBox(vec2 p, vec2 b, float r) {
    vec2 q = abs(p) - b + vec2(r);
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
  }

  void main() {
    float d = sdRoundedBox(vLocal, vBox.xy, vBox.z);

    float xNorm = clamp(vLocal.x / max(1.0, vBox.x), -1.0, 1.0);
    float yNorm = clamp(vLocal.y / max(1.0, vBox.y), -1.0, 1.0);
    float hasSweep = vSweepParams.x;
    float isHubTransit = vSweepParams.y;
    float sweepFront = vSweepParams.z;
    float invBandWidth = vSweepParams.w;
    float sweepEnvelope = vMotionParams.x;
    float breathe = vMotionParams.y;

    // Intermediate hubs (vSide == 0) use a pure, sleek horizontal port-to-port wave (zero diagonal tilt)
    // so concurrent opposing L->R and R->L waves glide cleanly past each other; terminal arrival cards
    // (vSide = +/-1) keep the subtle beveled diagonal glass wash.
    float diagCoord = mix(xNorm + yNorm * 0.24 * vMotionParams.z, xNorm, isHubTransit);
    float portChannel = mix(1.0, 0.62 + 0.38 * exp(-yNorm * yNorm * 2.1), isHubTransit);
    float ds = (diagCoord - sweepFront) * invBandWidth;
    float sweepBand = exp(-(ds * ds)) * portChannel;

    // Ambient breathing aura (100% GPU uTime, zero CPU cost) when vSweep.y == 0
    float ambientRimWave = 0.72 + 0.28 * sin(xNorm * 2.2 - vAmbientOffset);

    // 1. Crisp bright chromatic outer rim chase wrapping cleanly around the card's rounded corners
    float ringHalf = max(1.85, 1.55 * uPixelWorld);
    float dr = d / ringHalf;
    float baseRing = exp(-(dr * dr) * 1.38);
    float sweepRingWeight = (0.34 + 0.92 * sweepBand) * (0.35 + 0.65 * sweepEnvelope);
    float ring = baseRing * mix(ambientRimWave * breathe, sweepRingWeight, hasSweep);

    // 2. Velvety luminous outer glass halo wrapping around the rounded perimeter
    float outerFalloff = d > 0.0 ? exp(-d * 0.26) : 0.0;
    float outerHalo = outerFalloff * (uIsDark > 0.5 ? 0.48 : 0.18) * mix(0.62 * breathe, 0.28 + 0.72 * sweepBand * sweepEnvelope, hasSweep);

    // 3. Directional translucent iridescent glass sheen across the card interior (text remains 100% crisp!)
    float innerWash = 0.0;
    if (d <= 0.0) {
      float edgeProximity = exp(d * 0.16);
      float ambientInterior = (uIsDark > 0.5 ? 0.035 + 0.09 * edgeProximity : 0.02 + 0.055 * edgeProximity) * breathe;
      float sweepingGlass =
        (0.05 + 0.20 * sweepBand + 0.14 * edgeProximity * (0.30 + 0.70 * sweepBand)) *
        (0.35 + 0.65 * sweepEnvelope);
      innerWash = mix(ambientInterior, sweepingGlass, hasSweep);
    }

    float energy = vColor.a;
    float peakCap = uIsDark > 0.5 ? 0.92 : 0.66;
    float a = clamp((ring * (uIsDark > 0.5 ? 0.90 : 0.68) + outerHalo + innerWash) * energy, 0.0, peakCap);
    if (a <= 0.004) discard;

    // Subtle iridescent prismatic color shift gliding across the beveled glass rim & wave
    vec3 baseColor = vColor.rgb;
    float iridPhase = xNorm * 2.6 + yNorm * 1.5 - vMotionParams.w;
    float irid = 0.5 + 0.5 * sin(iridPhase);
    vec3 prismColor = mix(baseColor, baseColor * 0.70 + baseColor.brg * 0.30, irid * (0.22 + 0.16 * hasSweep));
    float specHighlight = (ring * 0.38 + sweepBand * hasSweep * 0.18) * clamp(energy, 0.0, 1.0);
    vec3 rgb = mix(prismColor, vec3(0.98, 0.995, 1.0), specHighlight * (uIsDark > 0.5 ? 1.0 : 0.72));
    gl_FragColor = vec4(rgb * a, a);
  }
`;

export interface OrbInstanceInput {
  x: number;
  y: number;
  dx?: number;
  dy?: number;
  radius: number;
  r: number;
  g: number;
  b: number;
  alpha: number;
  spotlight: number;
}

export interface PortWarmthInput {
  x: number;
  y: number;
  radius: number;
  side: 1 | -1;
  r: number;
  g: number;
  b: number;
  alpha: number;
}

export interface CardFlashInput {
  x: number;
  y: number;
  width: number;
  height: number;
  side: -1 | 0 | 1;
  sweepProgress?: number;
  sweepDir?: -1 | 0 | 1;
  r: number;
  g: number;
  b: number;
  alpha: number;
}

const MAX_ORB_INSTANCES = 512;
const MAX_WARMTH_INSTANCES = 256;
const MAX_FLASH_INSTANCES = 384;
const RIBBON_VERTICES = RIBBON_SAMPLES * 2;
const RIBBON_INDICES = (RIBBON_SAMPLES - 1) * 6;
const MAX_WAKE_VERTS = MAX_ORB_INSTANCES * RIBBON_VERTICES;
const headBlendAt = Array.from({ length: RIBBON_SAMPLES }, (_, i) => {
  const mix = Math.max(0, Math.min(1, (i / (RIBBON_SAMPLES - 1) - 0.18) / 0.74));
  return mix * mix * (3 - 2 * mix);
});

function uploadBufferRange(attr: BufferAttribute, count: number) {
  attr.clearUpdateRanges();
  attr.addUpdateRange(0, count);
  attr.needsUpdate = true;
}

export class TopologyWebGLPulseRenderer {
  private readonly renderer: WebGLRenderer;
  private readonly scene: Scene;
  private readonly camera: OrthographicCamera;
  private readonly filamentMaterial: ShaderMaterial;
  private readonly wakeMaterial: ShaderMaterial;
  private readonly orbMaterial: ShaderMaterial;
  private readonly warmthMaterial: ShaderMaterial;
  private readonly flashMaterial: ShaderMaterial;

  private filamentMesh: Mesh | null = null;
  private filaments: readonly ActiveFilamentDescriptor[] | null = null;
  private pixelW = 0;
  private pixelH = 0;

  private readonly wakeGeo: BufferGeometry;
  private readonly wakeMesh: Mesh;
  private readonly wakePosAttr: BufferAttribute;
  private readonly wakeColAttr: BufferAttribute;
  private readonly wakePositions: Float32Array;
  private readonly wakeColors: Float32Array;
  private wakeVertCount = 0;
  private wakeIndexCount = 0;

  private readonly orbGeo: InstancedBufferGeometry;
  private readonly orbMesh: Mesh;
  private readonly orbPosAttr: InstancedBufferAttribute;
  private readonly orbRadiusAttr: InstancedBufferAttribute;
  private readonly orbColorAttr: InstancedBufferAttribute;
  private readonly orbSpotAttr: InstancedBufferAttribute;
  private readonly orbDirAttr: InstancedBufferAttribute;
  private readonly orbPosArr: Float32Array;
  private readonly orbRadiusArr: Float32Array;
  private readonly orbColorArr: Float32Array;
  private readonly orbSpotArr: Float32Array;
  private readonly orbDirArr: Float32Array;
  private orbCount = 0;

  private readonly warmthGeo: InstancedBufferGeometry;
  private readonly warmthMesh: Mesh;
  private readonly warmthPosAttr: InstancedBufferAttribute;
  private readonly warmthRadiusAttr: InstancedBufferAttribute;
  private readonly warmthSideAttr: InstancedBufferAttribute;
  private readonly warmthColorAttr: InstancedBufferAttribute;
  private readonly warmthPosArr: Float32Array;
  private readonly warmthRadiusArr: Float32Array;
  private readonly warmthSideArr: Float32Array;
  private readonly warmthColorArr: Float32Array;
  private warmthCount = 0;

  private readonly flashGeo: InstancedBufferGeometry;
  private readonly flashMesh: Mesh;
  private readonly flashRectAttr: InstancedBufferAttribute;
  private readonly flashColorAttr: InstancedBufferAttribute;
  private readonly flashSideAttr: InstancedBufferAttribute;
  private readonly flashSweepAttr: InstancedBufferAttribute;
  private readonly flashRectArr: Float32Array;
  private readonly flashColorArr: Float32Array;
  private readonly flashSideArr: Float32Array;
  private readonly flashSweepArr: Float32Array;
  private flashCount = 0;

  private width = 0;
  private height = 0;
  private dpr = 1;
  private isDark = true;
  private contextLost = false;

  private constructor(renderer: WebGLRenderer) {
    this.renderer = renderer;
    this.scene = new Scene();
    this.camera = new OrthographicCamera(0, 1, 0, 1, -100, 100);
    this.camera.position.set(0, 0, 10);

    this.filamentMaterial = new ShaderMaterial({
      vertexShader: FILAMENT_VERT,
      fragmentShader: FILAMENT_FRAG,
      transparent: true,
      depthTest: false,
      depthWrite: false,
      side: DoubleSide,
      premultipliedAlpha: true,
      blending: CustomBlending,
      blendEquation: AddEquation,
      blendSrc: OneFactor,
      blendDst: OneFactor,
      blendEquationAlpha: AddEquation,
      blendSrcAlpha: OneFactor,
      blendDstAlpha: OneMinusSrcAlphaFactor,
      uniforms: {
        uTime: { value: 0 },
        uPixelWorld: { value: 1 },
        uIsDark: { value: 1 },
      },
    });

    this.wakeMaterial = new ShaderMaterial({
      vertexShader: WAKE_VERT,
      fragmentShader: WAKE_FRAG,
      transparent: true,
      depthTest: false,
      depthWrite: false,
      side: DoubleSide,
      premultipliedAlpha: true,
      blending: CustomBlending,
      blendEquation: AddEquation,
      blendSrc: OneFactor,
      blendDst: OneFactor,
      blendEquationAlpha: AddEquation,
      blendSrcAlpha: OneFactor,
      blendDstAlpha: OneMinusSrcAlphaFactor,
      uniforms: {
        uIsDark: { value: 1 },
        uTime: { value: 0 },
      },
    });

    this.orbMaterial = new ShaderMaterial({
      vertexShader: ORB_VERT,
      fragmentShader: ORB_FRAG,
      transparent: true,
      depthTest: false,
      depthWrite: false,
      side: DoubleSide,
      premultipliedAlpha: true,
      blending: CustomBlending,
      blendEquation: AddEquation,
      blendSrc: OneFactor,
      blendDst: OneFactor,
      blendEquationAlpha: AddEquation,
      blendSrcAlpha: OneFactor,
      blendDstAlpha: OneMinusSrcAlphaFactor,
      uniforms: {
        uIsDark: { value: 1 },
        uTime: { value: 0 },
      },
    });

    this.warmthMaterial = new ShaderMaterial({
      vertexShader: PORT_WARMTH_VERT,
      fragmentShader: PORT_WARMTH_FRAG,
      transparent: true,
      depthTest: false,
      depthWrite: false,
      side: DoubleSide,
      premultipliedAlpha: true,
      blending: CustomBlending,
      blendEquation: AddEquation,
      blendSrc: OneFactor,
      blendDst: OneFactor,
      blendEquationAlpha: AddEquation,
      blendSrcAlpha: OneFactor,
      blendDstAlpha: OneMinusSrcAlphaFactor,
      uniforms: {
        uIsDark: { value: 1 },
      },
    });

    this.flashMaterial = new ShaderMaterial({
      vertexShader: CARD_FLASH_VERT,
      fragmentShader: CARD_FLASH_FRAG,
      transparent: true,
      depthTest: false,
      depthWrite: false,
      side: DoubleSide,
      premultipliedAlpha: true,
      blending: CustomBlending,
      blendEquation: AddEquation,
      blendSrc: OneFactor,
      blendDst: OneMinusSrcAlphaFactor,
      uniforms: {
        uIsDark: { value: 1 },
        uPixelWorld: { value: 1 },
        uTime: { value: 0 },
      },
    });

    // Dynamic Wake mesh (pre-allocated zero-GC scratch buffers)
    this.wakePositions = new Float32Array(MAX_WAKE_VERTS * 3);
    const wakeAlongs = new Float32Array(MAX_WAKE_VERTS);
    const wakeSides = new Float32Array(MAX_WAKE_VERTS);
    this.wakeColors = new Float32Array(MAX_WAKE_VERTS * 4);
    const wakeIndices = new Uint16Array(MAX_ORB_INSTANCES * RIBBON_INDICES);
    let index = 0;
    for (let v = 0; v < MAX_WAKE_VERTS; v += 2) {
      const sample = (v / 2) % RIBBON_SAMPLES;
      wakeAlongs[v] = wakeAlongs[v + 1] = sample / (RIBBON_SAMPLES - 1);
      wakeSides[v] = -1;
      wakeSides[v + 1] = 1;
      this.wakePositions[v * 3 + 2] = this.wakePositions[(v + 1) * 3 + 2] = 0.25;
      if (sample === RIBBON_SAMPLES - 1) continue;
      wakeIndices[index++] = v;
      wakeIndices[index++] = v + 1;
      wakeIndices[index++] = v + 2;
      wakeIndices[index++] = v + 1;
      wakeIndices[index++] = v + 3;
      wakeIndices[index++] = v + 2;
    }
    this.wakeGeo = new BufferGeometry();
    this.wakePosAttr = new BufferAttribute(this.wakePositions, 3).setUsage(DynamicDrawUsage);
    this.wakeColAttr = new BufferAttribute(this.wakeColors, 4).setUsage(DynamicDrawUsage);
    this.wakeGeo.setAttribute("position", this.wakePosAttr);
    this.wakeGeo.setAttribute("aAlong", new BufferAttribute(wakeAlongs, 1));
    this.wakeGeo.setAttribute("aSide", new BufferAttribute(wakeSides, 1));
    this.wakeGeo.setAttribute("aColor", this.wakeColAttr);
    this.wakeGeo.setIndex(new BufferAttribute(wakeIndices, 1));
    this.wakeGeo.setDrawRange(0, 0);
    this.wakeMesh = new Mesh(this.wakeGeo, this.wakeMaterial);
    this.wakeMesh.frustumCulled = false;
    this.wakeMesh.visible = false;
    this.wakeMesh.renderOrder = 2;
    this.scene.add(this.wakeMesh);

    // Instanced Fiber-Aligned Wavefront Crests mesh
    this.orbPosArr = new Float32Array(MAX_ORB_INSTANCES * 3);
    this.orbRadiusArr = new Float32Array(MAX_ORB_INSTANCES);
    this.orbColorArr = new Float32Array(MAX_ORB_INSTANCES * 4);
    this.orbSpotArr = new Float32Array(MAX_ORB_INSTANCES);
    this.orbDirArr = new Float32Array(MAX_ORB_INSTANCES * 2);
    this.orbGeo = new InstancedBufferGeometry();
    this.orbGeo.setAttribute(
      "position",
      new Float32BufferAttribute([-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, 1, 0], 3),
    );
    this.orbGeo.setIndex([0, 1, 2, 0, 2, 3]);
    this.orbPosAttr = new InstancedBufferAttribute(this.orbPosArr, 3).setUsage(DynamicDrawUsage);
    this.orbRadiusAttr = new InstancedBufferAttribute(this.orbRadiusArr, 1).setUsage(DynamicDrawUsage);
    this.orbColorAttr = new InstancedBufferAttribute(this.orbColorArr, 4).setUsage(DynamicDrawUsage);
    this.orbSpotAttr = new InstancedBufferAttribute(this.orbSpotArr, 1).setUsage(DynamicDrawUsage);
    this.orbDirAttr = new InstancedBufferAttribute(this.orbDirArr, 2).setUsage(DynamicDrawUsage);
    this.orbGeo.setAttribute("aPos", this.orbPosAttr);
    this.orbGeo.setAttribute("aRadius", this.orbRadiusAttr);
    this.orbGeo.setAttribute("aColor", this.orbColorAttr);
    this.orbGeo.setAttribute("aSpotlight", this.orbSpotAttr);
    this.orbGeo.setAttribute("aDir", this.orbDirAttr);
    this.orbGeo.instanceCount = 0;
    this.orbMesh = new Mesh(this.orbGeo, this.orbMaterial);
    this.orbMesh.frustumCulled = false;
    this.orbMesh.visible = false;
    this.orbMesh.renderOrder = 5;
    this.scene.add(this.orbMesh);

    // Instanced Hub Port Warmth mesh
    this.warmthPosArr = new Float32Array(MAX_WARMTH_INSTANCES * 3);
    this.warmthRadiusArr = new Float32Array(MAX_WARMTH_INSTANCES);
    this.warmthSideArr = new Float32Array(MAX_WARMTH_INSTANCES);
    this.warmthColorArr = new Float32Array(MAX_WARMTH_INSTANCES * 4);
    this.warmthGeo = new InstancedBufferGeometry();
    this.warmthGeo.setAttribute(
      "position",
      new Float32BufferAttribute([-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, 1, 0], 3),
    );
    this.warmthGeo.setIndex([0, 1, 2, 0, 2, 3]);
    this.warmthPosAttr = new InstancedBufferAttribute(this.warmthPosArr, 3).setUsage(DynamicDrawUsage);
    this.warmthRadiusAttr = new InstancedBufferAttribute(this.warmthRadiusArr, 1).setUsage(DynamicDrawUsage);
    this.warmthSideAttr = new InstancedBufferAttribute(this.warmthSideArr, 1).setUsage(DynamicDrawUsage);
    this.warmthColorAttr = new InstancedBufferAttribute(this.warmthColorArr, 4).setUsage(DynamicDrawUsage);
    this.warmthGeo.setAttribute("aPos", this.warmthPosAttr);
    this.warmthGeo.setAttribute("aRadius", this.warmthRadiusAttr);
    this.warmthGeo.setAttribute("aSide", this.warmthSideAttr);
    this.warmthGeo.setAttribute("aColor", this.warmthColorAttr);
    this.warmthGeo.instanceCount = 0;
    this.warmthMesh = new Mesh(this.warmthGeo, this.warmthMaterial);
    this.warmthMesh.frustumCulled = false;
    this.warmthMesh.visible = false;
    this.warmthMesh.renderOrder = 3;
    this.scene.add(this.warmthMesh);

    // Instanced Receiving Card Optical Tint Sweep mesh (rounded-rect SDF luminous rim + sweeping glass tint)
    this.flashRectArr = new Float32Array(MAX_FLASH_INSTANCES * 4);
    this.flashColorArr = new Float32Array(MAX_FLASH_INSTANCES * 4);
    this.flashSideArr = new Float32Array(MAX_FLASH_INSTANCES);
    this.flashSweepArr = new Float32Array(MAX_FLASH_INSTANCES * 2);
    this.flashGeo = new InstancedBufferGeometry();
    this.flashGeo.setAttribute(
      "position",
      new Float32BufferAttribute([-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, 1, 0], 3),
    );
    this.flashGeo.setIndex([0, 1, 2, 0, 2, 3]);
    this.flashRectAttr = new InstancedBufferAttribute(this.flashRectArr, 4).setUsage(DynamicDrawUsage);
    this.flashColorAttr = new InstancedBufferAttribute(this.flashColorArr, 4).setUsage(DynamicDrawUsage);
    this.flashSideAttr = new InstancedBufferAttribute(this.flashSideArr, 1).setUsage(DynamicDrawUsage);
    this.flashSweepAttr = new InstancedBufferAttribute(this.flashSweepArr, 2).setUsage(DynamicDrawUsage);
    this.flashGeo.setAttribute("aRect", this.flashRectAttr);
    this.flashGeo.setAttribute("aColor", this.flashColorAttr);
    this.flashGeo.setAttribute("aSide", this.flashSideAttr);
    this.flashGeo.setAttribute("aSweep", this.flashSweepAttr);
    this.flashGeo.instanceCount = 0;
    this.flashMesh = new Mesh(this.flashGeo, this.flashMaterial);
    this.flashMesh.frustumCulled = false;
    this.flashMesh.visible = false;
    this.flashMesh.renderOrder = 4;
    this.scene.add(this.flashMesh);
    this.precompileShaders();
  }

  private precompileShaders() {
    if (this.contextLost || this.context.isContextLost()) return;
    const prev = [this.wakeMesh.visible, this.orbMesh.visible, this.warmthMesh.visible, this.flashMesh.visible] as const;
    this.wakeMesh.visible = true;
    this.orbMesh.visible = true;
    this.warmthMesh.visible = true;
    this.flashMesh.visible = true;
    try {
      this.renderer.compile(this.scene, this.camera);
    } finally {
      this.wakeMesh.visible = prev[0];
      this.orbMesh.visible = prev[1];
      this.warmthMesh.visible = prev[2];
      this.flashMesh.visible = prev[3];
    }
  }

  isReadyToDraw(): boolean {
    return !this.contextLost && this.width > 0 && this.height > 0 && !this.context.isContextLost();
  }

  static create(canvas: HTMLCanvasElement): TopologyWebGLPulseRenderer | null {
    const renderer = createWebGL2Renderer(canvas);
    if (!renderer) return null;
    return new TopologyWebGLPulseRenderer(renderer);
  }

  handleContextLost() {
    this.contextLost = true;
    this.filaments = null;
  }

  handleContextRestored() {
    this.contextLost = false;
    this.renderer.resetState();
    this.renderer.setClearColor(0x000000, 0);
    if (this.width > 0 && this.height > 0) {
      this.renderer.setPixelRatio(this.dpr);
      this.renderer.setSize(this.width, this.height, false);
    }
    this.filamentMaterial.needsUpdate = true;
    this.wakeMaterial.needsUpdate = true;
    this.orbMaterial.needsUpdate = true;
    this.warmthMaterial.needsUpdate = true;
    this.flashMaterial.needsUpdate = true;
    // Mark all static quad vertices/indices and dynamic attributes for full re-upload on the new GL context.
    const markGeoDirty = (geo: BufferGeometry) => {
      for (const attr of Object.values(geo.attributes)) {
        if ("clearUpdateRanges" in attr && typeof attr.clearUpdateRanges === "function") {
          attr.clearUpdateRanges();
        }
        attr.needsUpdate = true;
      }
      const idx = geo.getIndex();
      if (idx) {
        idx.clearUpdateRanges();
        idx.needsUpdate = true;
      }
    };
    markGeoDirty(this.wakeGeo);
    markGeoDirty(this.orbGeo);
    markGeoDirty(this.warmthGeo);
    markGeoDirty(this.flashGeo);
    const savedTheme = this.isDark;
    this.isDark = !savedTheme;
    this.setTheme(savedTheme);
    this.precompileShaders();
  }

  setTheme(isDark: boolean) {
    if (this.isDark === isDark) return;
    this.isDark = isDark;
    this.filamentMaterial.uniforms.uIsDark!.value = isDark ? 1 : 0;
    this.wakeMaterial.uniforms.uIsDark!.value = isDark ? 1 : 0;
    this.orbMaterial.uniforms.uIsDark!.value = isDark ? 1 : 0;
    this.warmthMaterial.uniforms.uIsDark!.value = isDark ? 1 : 0;
    this.flashMaterial.uniforms.uIsDark!.value = isDark ? 1 : 0;

    // Optical light layers (filaments, wakes, photons, port caustics) add RGB luminously in Dark mode
    // while keeping bounded alpha compositing; Light mode uses premultiplied alpha so bright cores
    // and lifted chromatic halos stay razor-legible over white surfaces.
    const applyBlend = (mat: ShaderMaterial, allowAdditiveInDark: boolean) => {
      mat.blending = CustomBlending;
      mat.blendEquation = AddEquation;
      mat.blendSrc = OneFactor;
      mat.blendDst = isDark && allowAdditiveInDark ? OneFactor : OneMinusSrcAlphaFactor;
      mat.blendEquationAlpha = AddEquation;
      mat.blendSrcAlpha = OneFactor;
      mat.blendDstAlpha = OneMinusSrcAlphaFactor;
      mat.needsUpdate = true;
    };
    applyBlend(this.filamentMaterial, true);
    applyBlend(this.wakeMaterial, true);
    applyBlend(this.orbMaterial, true);
    applyBlend(this.warmthMaterial, true);
    applyBlend(this.flashMaterial, false);
  }

  resize(width: number, height: number, dpr: number) {
    if (width <= 0 || height <= 0) return;
    const safeW = Math.max(1, Math.round(width));
    const safeH = Math.max(1, Math.round(height));
    const pw = Math.max(1, Math.floor(safeW * dpr));
    const ph = Math.max(1, Math.floor(safeH * dpr));
    if (this.pixelW === pw && this.pixelH === ph && this.dpr === dpr && this.width === safeW && this.height === safeH) {
      return;
    }
    this.width = safeW;
    this.height = safeH;
    this.pixelW = pw;
    this.pixelH = ph;
    this.dpr = dpr;
    if (this.contextLost) return;
    this.renderer.setPixelRatio(dpr);
    this.renderer.setSize(safeW, safeH, false);
  }

  setFilaments(items: readonly ActiveFilamentDescriptor[]) {
    if (this.contextLost || (this.filaments && sameFilaments(this.filaments, items))) return;
    this.filaments = items;
    if (this.filamentMesh) {
      this.scene.remove(this.filamentMesh);
      this.filamentMesh.geometry.dispose();
      this.filamentMesh = null;
    }
    if (items.length === 0) return;

    const positions: number[] = [];
    const normals: number[] = [];
    const sides: number[] = [];
    const halfWidths: number[] = [];
    const arcDists: number[] = [];
    const colors: number[] = [];
    const flowParams: number[] = [];
    const indices: number[] = [];

    for (let k = 0; k < items.length; k++) {
      const item = items[k]!;
      const poly = tessellateSegments(item.segments);
      const n = poly.xs.length;
      if (n < 2) continue;
      const rgb = parseCssColorRGB01(item.color);
      const dir = item.reverse ? -1 : 1;
      const baseVert = positions.length / 3;

      for (let i = 0; i < n; i++) {
        const x = poly.xs[i]!;
        const y = poly.ys[i]!;
        const prevIdx = i > 0 ? i - 1 : 0;
        const nextIdx = i < n - 1 ? i + 1 : n - 1;
        let tx = poly.xs[nextIdx]! - poly.xs[prevIdx]!;
        let ty = poly.ys[nextIdx]! - poly.ys[prevIdx]!;
        const len = Math.hypot(tx, ty);
        if (len > 1e-5) {
          tx /= len;
          ty /= len;
        } else {
          tx = 1;
          ty = 0;
        }
        const nx = -ty;
        const ny = tx;
        const dist = poly.dists[i]!;
        for (const side of [-1, 1]) {
          positions.push(x, y, 0.1);
          normals.push(nx, ny);
          sides.push(side);
          halfWidths.push(item.halfWidth);
          arcDists.push(dist);
          colors.push(rgb.r, rgb.g, rgb.b, item.alpha);
          flowParams.push(item.speedPxPerSec, item.phase, dir);
        }
      }
      for (let i = 0; i < n - 1; i++) {
        const v0 = baseVert + i * 2;
        indices.push(v0, v0 + 1, v0 + 2, v0 + 1, v0 + 3, v0 + 2);
      }
    }

    if (indices.length > 0) {
      const geo = new BufferGeometry();
      geo.setAttribute("position", new Float32BufferAttribute(positions, 3));
      geo.setAttribute("aNormal", new Float32BufferAttribute(normals, 2));
      geo.setAttribute("aSide", new Float32BufferAttribute(sides, 1));
      geo.setAttribute("aHalfWidth", new Float32BufferAttribute(halfWidths, 1));
      geo.setAttribute("aArcDist", new Float32BufferAttribute(arcDists, 1));
      geo.setAttribute("aColor", new Float32BufferAttribute(colors, 4));
      geo.setAttribute("aFlowParams", new Float32BufferAttribute(flowParams, 3));
      geo.setIndex(indices);
      this.filamentMesh = new Mesh(geo, this.filamentMaterial);
      this.filamentMesh.frustumCulled = false;
      this.filamentMesh.renderOrder = 1;
      this.scene.add(this.filamentMesh);
    }
  }

  beginFrame() {
    this.wakeVertCount = 0;
    this.wakeIndexCount = 0;
    this.orbCount = 0;
    this.warmthCount = 0;
    this.flashCount = 0;
  }

  pushWakeRibbon(
    leftX: Float32Array,
    leftY: Float32Array,
    rightX: Float32Array,
    rightY: Float32Array,
    tailR: number,
    tailG: number,
    tailB: number,
    headR: number,
    headG: number,
    headB: number,
    alpha: number,
  ) {
    if (this.wakeVertCount + RIBBON_VERTICES > MAX_WAKE_VERTS) return;
    const baseVert = this.wakeVertCount;
    for (let i = 0; i < RIBBON_SAMPLES; i++) {
      const headBlend = headBlendAt[i]!;
      const r = tailR + (headR - tailR) * headBlend;
      const g = tailG + (headG - tailG) * headBlend;
      const b = tailB + (headB - tailB) * headBlend;
      const vL = baseVert + i * 2;
      const vR = vL + 1;

      this.wakePositions[vL * 3] = leftX[i]!;
      this.wakePositions[vL * 3 + 1] = leftY[i]!;
      this.wakeColors[vL * 4] = r;
      this.wakeColors[vL * 4 + 1] = g;
      this.wakeColors[vL * 4 + 2] = b;
      this.wakeColors[vL * 4 + 3] = alpha;

      this.wakePositions[vR * 3] = rightX[i]!;
      this.wakePositions[vR * 3 + 1] = rightY[i]!;
      this.wakeColors[vR * 4] = r;
      this.wakeColors[vR * 4 + 1] = g;
      this.wakeColors[vR * 4 + 2] = b;
      this.wakeColors[vR * 4 + 3] = alpha;
    }
    this.wakeVertCount += RIBBON_VERTICES;
    this.wakeIndexCount += RIBBON_INDICES;
  }

  pushOrb(orb: OrbInstanceInput) {
    const i = this.orbCount;
    if (i >= MAX_ORB_INSTANCES) return;
    this.orbPosArr[i * 3] = orb.x;
    this.orbPosArr[i * 3 + 1] = orb.y;
    this.orbPosArr[i * 3 + 2] = 0.5 + orb.spotlight * 0.1;
    this.orbRadiusArr[i] = orb.radius;
    this.orbColorArr[i * 4] = orb.r;
    this.orbColorArr[i * 4 + 1] = orb.g;
    this.orbColorArr[i * 4 + 2] = orb.b;
    this.orbColorArr[i * 4 + 3] = orb.alpha;
    this.orbSpotArr[i] = orb.spotlight;
    this.orbDirArr[i * 2] = orb.dx ?? 1;
    this.orbDirArr[i * 2 + 1] = orb.dy ?? 0;
    this.orbCount = i + 1;
  }

  pushPortWarmth(w: PortWarmthInput) {
    const i = this.warmthCount;
    if (i >= MAX_WARMTH_INSTANCES) return;
    this.warmthPosArr[i * 3] = w.x;
    this.warmthPosArr[i * 3 + 1] = w.y;
    this.warmthPosArr[i * 3 + 2] = 0.4;
    this.warmthRadiusArr[i] = w.radius;
    this.warmthSideArr[i] = w.side;
    this.warmthColorArr[i * 4] = w.r;
    this.warmthColorArr[i * 4 + 1] = w.g;
    this.warmthColorArr[i * 4 + 2] = w.b;
    this.warmthColorArr[i * 4 + 3] = w.alpha;
    this.warmthCount = i + 1;
  }

  pushCardFlash(f: CardFlashInput) {
    const i = this.flashCount;
    if (i >= MAX_FLASH_INSTANCES) return;
    this.flashRectArr[i * 4] = f.x;
    this.flashRectArr[i * 4 + 1] = f.y;
    this.flashRectArr[i * 4 + 2] = f.width;
    this.flashRectArr[i * 4 + 3] = f.height;
    this.flashColorArr[i * 4] = f.r;
    this.flashColorArr[i * 4 + 1] = f.g;
    this.flashColorArr[i * 4 + 2] = f.b;
    this.flashColorArr[i * 4 + 3] = f.alpha;
    this.flashSideArr[i] = f.side;
    this.flashSweepArr[i * 2] = f.sweepProgress ?? 0.5;
    this.flashSweepArr[i * 2 + 1] = f.sweepDir ?? 0;
    this.flashCount = i + 1;
  }

  endFrame(ox: number, oy: number, scale: number, timeSec: number): { rendered: boolean; drewVisible: boolean } {
    if (this.contextLost || this.width <= 0 || this.height <= 0 || scale <= 0) {
      return { rendered: false, drewVisible: false };
    }
    syncOrthoCamera(this.camera, this.width, this.height, ox, oy, scale);
    const pixelWorld = 1 / Math.max(0.2, scale);
    this.filamentMaterial.uniforms.uTime!.value = timeSec;
    this.filamentMaterial.uniforms.uPixelWorld!.value = pixelWorld;
    this.wakeMaterial.uniforms.uTime!.value = timeSec;
    this.orbMaterial.uniforms.uTime!.value = timeSec;
    this.flashMaterial.uniforms.uPixelWorld!.value = pixelWorld;
    this.flashMaterial.uniforms.uTime!.value = timeSec;

    // Only the active slice of each instance buffer changed.
    const hasWake = this.wakeIndexCount > 0 && this.wakeVertCount > 0;
    if (hasWake) {
      uploadBufferRange(this.wakePosAttr, this.wakeVertCount * 3);
      uploadBufferRange(this.wakeColAttr, this.wakeVertCount * 4);
    }
    this.wakeGeo.setDrawRange(0, this.wakeIndexCount);
    this.wakeMesh.visible = hasWake;

    if (this.orbCount > 0) {
      uploadBufferRange(this.orbPosAttr, this.orbCount * 3);
      uploadBufferRange(this.orbRadiusAttr, this.orbCount);
      uploadBufferRange(this.orbColorAttr, this.orbCount * 4);
      uploadBufferRange(this.orbSpotAttr, this.orbCount);
      uploadBufferRange(this.orbDirAttr, this.orbCount * 2);
    }
    this.orbGeo.instanceCount = this.orbCount;
    this.orbMesh.visible = this.orbCount > 0;

    if (this.warmthCount > 0) {
      uploadBufferRange(this.warmthPosAttr, this.warmthCount * 3);
      uploadBufferRange(this.warmthRadiusAttr, this.warmthCount);
      uploadBufferRange(this.warmthSideAttr, this.warmthCount);
      uploadBufferRange(this.warmthColorAttr, this.warmthCount * 4);
    }
    this.warmthGeo.instanceCount = this.warmthCount;
    this.warmthMesh.visible = this.warmthCount > 0;

    if (this.flashCount > 0) {
      uploadBufferRange(this.flashRectAttr, this.flashCount * 4);
      uploadBufferRange(this.flashColorAttr, this.flashCount * 4);
      uploadBufferRange(this.flashSideAttr, this.flashCount);
      uploadBufferRange(this.flashSweepAttr, this.flashCount * 2);
    }
    this.flashGeo.instanceCount = this.flashCount;
    this.flashMesh.visible = this.flashCount > 0;

    const drewVisible =
      hasWake ||
      this.orbCount > 0 ||
      this.warmthCount > 0 ||
      this.flashCount > 0 ||
      Boolean(this.filamentMesh?.visible);
    this.renderer.render(this.scene, this.camera);
    return { rendered: true, drewVisible };
  }

  get context() {
    return this.renderer.getContext() as WebGL2RenderingContext;
  }

  clear() {
    if (this.contextLost) return;
    this.renderer.clear();
  }

  dispose() {
    if (this.filamentMesh) {
      this.scene.remove(this.filamentMesh);
      this.filamentMesh.geometry.dispose();
      this.filamentMesh = null;
    }
    this.wakeGeo.dispose();
    this.orbGeo.dispose();
    this.warmthGeo.dispose();
    this.flashGeo.dispose();
    this.filamentMaterial.dispose();
    this.wakeMaterial.dispose();
    this.orbMaterial.dispose();
    this.warmthMaterial.dispose();
    this.flashMaterial.dispose();
    const gl = this.renderer.getContext();
    this.renderer.dispose();
    if (!this.contextLost && !gl.isContextLost()) {
      this.renderer.forceContextLoss();
    }
  }
}
