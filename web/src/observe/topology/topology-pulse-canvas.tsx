import { useCommittedRef, watchTopologyPixelRatio } from "./topology-canvas-state.ts";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import type { CubicBezierSegment, LayoutEdge, LayoutNode, LayoutTrunk } from "./topology-layout.ts";
import type { ThemePalette, Transform } from "./topology-palette.ts";
import { evaluateCameraFlight, type CameraFlightState } from "./topology-placement.ts";
import { HUB_TRANSIT_MS, transferPulsePhases, type DatapathPulse } from "./topology-pulses.ts";
import {
  parseCssColorRGB01,
  type RGBTuple,
  RIBBON_SAMPLES,
  buildActiveFilamentDescriptors,
  computeDirectionalLaneOffset,
  computeTaperedRibbonPolygon,
  createHubTransitState,
  stepDampedGlowEnergy,
  stepHubTransitState,
  triggerHubTransitEntry,
  triggerHubTransitExit,
  type HubTransitState,
  type TaperedRibbonBuffers,
} from "./topology-pulse-geometry.ts";
import type { TopologyWebGLPulseRenderer } from "./topology-webgl.ts";
import { resolveAnimatedCardPosition } from "./topology-motion.ts";

export type PulseRenderState = "pending" | "ready" | "unavailable";

const CALM_EDGE_SPEED = 0.22;
interface PathLUT {
  /** Coordinates sampled along each cubic segment. */
  xs: Float32Array;
  ys: Float32Array;
  /** Cumulative normalized distance [0, 1] for each sample. */
  cumDist: Float32Array;
  totalLength: number;
  count: number;
}

const lutCache = new WeakMap<readonly CubicBezierSegment[], PathLUT>();

function evalCubic(p0: number, p1: number, p2: number, p3: number, t: number): number {
  const u = 1 - t;
  return u * u * u * p0 + 3 * u * u * t * p1 + 3 * u * t * t * p2 + t * t * t * p3;
}

function buildPathLUT(segments: readonly CubicBezierSegment[]): PathLUT {
  const stepsPerSeg = 18;
  const count = Math.max(2, segments.length * stepsPerSeg + 1);
  const xs = new Float32Array(count);
  const ys = new Float32Array(count);
  const cumDist = new Float32Array(count);

  let idx = 0;
  let total = 0;
  for (let s = 0; s < segments.length; s++) {
    const seg = segments[s]!;
    const startStep = s === 0 ? 0 : 1;
    for (let step = startStep; step <= stepsPerSeg; step++) {
      const t = step / stepsPerSeg;
      const x = evalCubic(seg.x1, seg.cx1, seg.cx2, seg.x2, t);
      const y = evalCubic(seg.y1, seg.cy1, seg.cy2, seg.y2, t);
      if (idx > 0) {
        total += Math.hypot(x - xs[idx - 1]!, y - ys[idx - 1]!);
      }
      xs[idx] = x;
      ys[idx] = y;
      cumDist[idx] = total;
      idx++;
    }
  }
  const actualCount = Math.max(1, idx);
  if (total > 0) {
    for (let i = 0; i < actualCount; i++) {
      cumDist[i] = cumDist[i]! / total;
    }
  }
  return { xs, ys, cumDist, totalLength: total, count: actualCount };
}

function getLUT(geom: LayoutEdge | LayoutTrunk): PathLUT {
  let lut = lutCache.get(geom.segments);
  if (!lut) {
    lut = buildPathLUT(geom.segments);
    lutCache.set(geom.segments, lut);
  }
  return lut;
}

function findLUTIndex(lut: PathLUT, clamped: number): number {
  let lo = 0;
  let hi = lut.count - 1;
  while (lo + 1 < hi) {
    const mid = (lo + hi) >> 1;
    if (lut.cumDist[mid]! <= clamped) lo = mid;
    else hi = mid;
  }
  return lo;
}

function writeLUTSample(
  lut: PathLUT,
  lo: number,
  clamped: number,
  outXs: Float32Array,
  outYs: Float32Array,
  idx: number,
) {
  const hi = Math.min(lut.count - 1, lo + 1);
  const d0 = lut.cumDist[lo]!;
  const d1 = lut.cumDist[hi]!;
  const span = d1 - d0;
  const frac = span > 1e-6 ? (clamped - d0) / span : 0;
  outXs[idx] = lut.xs[lo]! + (lut.xs[hi]! - lut.xs[lo]!) * frac;
  outYs[idx] = lut.ys[lo]! + (lut.ys[hi]! - lut.ys[lo]!) * frac;
}

// Geometry and rate-derived timings change with the snapshot, never with the frame clock.
function preparePulse(desc: DatapathPulse) {
  const hops = desc.hops.slice(0, MAX_HOPS_PER_PULSE);
  if (desc.reverse) hops.reverse();
  const travelLuts = hops.map(hop => getLUT(hop.geom));
  if (!travelLuts.length || travelLuts.some(lut => !(lut.totalLength > 0))) return [];
  const avgLen = Math.max(40, travelLuts.reduce((sum, lut) => sum + lut.totalLength, 0) / hops.length);
  const rateFactor = desc.rateBps > 0 ? Math.min(1, Math.log10(1 + desc.rateBps / 1024) / 3.5) : 0;
  const baseHopMs = desc.blocked ? 340 : HOP_DURATION_MAX_MS - rateFactor * (HOP_DURATION_MAX_MS - HOP_DURATION_MIN_MS);
  const hopDurs = travelLuts.map(lut => baseHopMs * Math.max(0.72, Math.min(1.32, 0.65 + 0.35 * lut.totalLength / avgLen)));
  const totalMs = hopDurs.reduce((sum, duration) => sum + duration, (hops.length - 1) * HUB_TRANSIT_MS + TAIL_ABSORB_MS);
  const headRgb = parseCssColorRGB01(desc.color);
  const tailColor = desc.tailColor ?? desc.color;
  return [{ desc, phase: undefined as number | undefined, travelLuts, hopDurs, totalMs, rateFactor, headRgb, tailRgb: parseCssColorRGB01(tailColor) }];
}

function prepareLayer(pulses: readonly DatapathPulse[], enabled: boolean, spotlight: boolean) {
  const packets = enabled ? pulses.filter(p => p.spotlight === spotlight).flatMap(preparePulse) : [];
  const ambient = new Map<string, RGBTuple & { strength: number }>();
  function illuminate(id: string | undefined, rgb: RGBTuple, strength: number) {
    if (id && strength > (ambient.get(id)?.strength ?? 0)) ambient.set(id, { ...rgb, strength });
  }
  for (const { desc, rateFactor, headRgb, tailRgb } of packets) {
    if (spotlight || desc.blocked || desc.rateBps <= 0) continue;
    const strength = 0.45 + 0.55 * rateFactor;
    illuminate(desc.arrivalNodeId, headRgb, strength);
    illuminate(desc.originNodeId, tailRgb, strength * 0.85);
  }
  return { packets, ambient };
}

interface ArrivalPresence {
  nodeId: string;
  energy: number;
  sweepProgress: number;
  r: number;
  g: number;
  b: number;
  reverse: boolean;
}

const TRANSIT_PORT_DECAY_TAU_MS = 380;
const ARRIVAL_DECAY_TAU_MS = 520;
const CARD_SWEEP_DURATION_MS = 540;
const MAX_HOPS_PER_PULSE = 8;
const HOP_DURATION_MIN_MS = 230;
const HOP_DURATION_MAX_MS = 360;
const TAIL_ABSORB_MS = 68;
const HIDDEN_CONTEXT_RECOVERY_MS = 500;
const POST_WAKE_LOSS_GRACE_MS = 4000;
const MAX_CANVAS_RECOVERY_ATTEMPTS = 3;
const MAX_EMPTY_FIRST_FRAMES = 3;

// Gentle S-curve glide: gathers energy out of a port, stretches briskly across the curve, and eases into arrival.
function easeOrganicGlide(u: number): number {
  const clamped = u <= 0 ? 0 : u >= 1 ? 1 : u;
  return clamped - 0.045 * Math.sin(Math.PI * 2 * clamped);
}

function crossedPhase(prevPhase: number, nextPhase: number, triggerPhase: number): boolean {
  if (nextPhase >= 1) {
    return prevPhase < triggerPhase || nextPhase - 1 >= triggerPhase;
  }
  return prevPhase < triggerPhase && nextPhase >= triggerPhase;
}

export interface TopologyPulseCanvasProps {
  width: number;
  height: number;
  shouldAnimate: boolean;
  /** Pre-load the WebGL2 module, context, and shaders while idle so traffic starts immediately. */
  warmUp?: boolean;
  pulses: readonly DatapathPulse[];
  nodeById: ReadonlyMap<string, LayoutNode>;
  palette: ThemePalette;
  liveTransformRef: RefObject<Transform>;
  cameraFlightRef?: RefObject<CameraFlightState | null>;
  spotlightLayer?: boolean;
  highlightActive?: boolean;
  className?: string;
  onRenderStateChange: (state: PulseRenderState) => void;
}

export function TopologyPulseCanvas({
  width,
  height,
  shouldAnimate,
  warmUp = false,
  pulses,
  nodeById,
  palette,
  liveTransformRef,
  cameraFlightRef,
  spotlightLayer = false,
  highlightActive = false,
  className = "",
  onRenderStateChange,
}: TopologyPulseCanvasProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [canvasKey, setCanvasKey] = useState(0);
  const [recoveryEpoch, setRecoveryEpoch] = useState(0);
  const [renderer, setRenderer] = useState<TopologyWebGLPulseRenderer | null>(null);
  const [lost, setLost] = useState(false);
  const prepared = useMemo(() => prepareLayer(pulses, shouldAnimate, spotlightLayer), [pulses, shouldAnimate, spotlightLayer]);
  const layerCount = prepared.packets.length;
  const active = layerCount > 0;
  const pulsesRef = useRef(prepared);
  useLayoutEffect(() => {
    if (pulsesRef.current !== prepared) transferPulsePhases(pulsesRef.current.packets, prepared.packets);
    pulsesRef.current = prepared;
  }, [prepared]);
  const activeRef = useCommittedRef(active);
  const lostRef = useCommittedRef(lost);
  const rendererRef = useCommittedRef(renderer);
  const nodeByIdRef = useCommittedRef(nodeById);
  const paletteRef = useCommittedRef(palette);
  const highlightActiveRef = useCommittedRef(highlightActive);
  const canvasSizeRef = useCommittedRef({ width, height });

  const lostWhileHiddenRef = useRef(false);
  const wasHiddenRef = useRef(false);
  const wasInactiveRef = useRef(true);
  const returnedVisibleAtRef = useRef(0);
  const needsFirstFrameFenceRef = useRef(true);
  const unavailableRef = useRef(false);
  const recoveryAttemptsRef = useRef(0);
  const recoveryTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const transitsRef = useRef<Map<string, HubTransitState>>(new Map());
  const arrivalsRef = useRef<Map<string, ArrivalPresence>>(new Map());
  const lastFrameRef = useRef(0);

  const clearRecoveryTimer = useCallback(() => {
    if (recoveryTimerRef.current !== null) {
      clearTimeout(recoveryTimerRef.current);
      recoveryTimerRef.current = null;
    }
  }, []);

  const scheduleCanvasRecovery = useCallback(() => {
    if (recoveryTimerRef.current !== null) return;
    recoveryTimerRef.current = setTimeout(() => {
      recoveryTimerRef.current = null;
      if (typeof document !== "undefined" && document.hidden) return;
      if (!activeRef.current) return;
      const curRenderer = rendererRef.current;
      const stillLost = lostRef.current || Boolean(curRenderer?.context.isContextLost());
      if (!stillLost) return;
      if (recoveryAttemptsRef.current >= MAX_CANVAS_RECOVERY_ATTEMPTS) {
        if (canvasRef.current) canvasRef.current.dataset.renderer = "unavailable";
        onRenderStateChange("unavailable");
        return;
      }
      recoveryAttemptsRef.current += 1;
      lostWhileHiddenRef.current = false;
      unavailableRef.current = false;
      needsFirstFrameFenceRef.current = true;
      onRenderStateChange("pending");
      setLost(false);
      setRenderer(null);
      setCanvasKey(k => k + 1);
    }, HIDDEN_CONTEXT_RECOVERY_MS);
  }, [onRenderStateChange]);

  useEffect(() => clearRecoveryTimer, [clearRecoveryTimer]);

  // Pre-warm or allocate the WebGL2 context once visible and reuse it across idle periods.
  useLayoutEffect(() => {
    const canvas = canvasRef.current;
    if (unavailableRef.current) {
      if (active) onRenderStateChange("unavailable");
      return;
    }
    if (!canvas || (!active && !warmUp) || renderer) return;
    let canceled = false;
    needsFirstFrameFenceRef.current = true;
    if (active) onRenderStateChange("pending");
    void import("./topology-webgl.ts").then(({ TopologyWebGLPulseRenderer }) => {
      if (canceled) return;
      const next = TopologyWebGLPulseRenderer.create(canvas);
      if (next) {
        unavailableRef.current = false;
        setRenderer(next);
      } else {
        unavailableRef.current = true;
        canvas.dataset.renderer = "unavailable";
        onRenderStateChange("unavailable");
      }
    }).catch(() => {
      if (!canceled) {
        unavailableRef.current = true;
        canvas.dataset.renderer = "unavailable";
        onRenderStateChange("unavailable");
      }
    });
    return () => { canceled = true; };
  }, [active, warmUp, renderer, canvasKey, onRenderStateChange]);

  useLayoutEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas || !renderer) return;
    const onLost = (event: Event) => {
      event.preventDefault();
      renderer.handleContextLost();
      needsFirstFrameFenceRef.current = true;
      const justReturnedFromHidden =
        returnedVisibleAtRef.current > 0 && performance.now() - returnedVisibleAtRef.current < POST_WAKE_LOSS_GRACE_MS;
      const hiddenLoss =
        (typeof document !== "undefined" && document.hidden) || !activeRef.current || justReturnedFromHidden;
      lostWhileHiddenRef.current = hiddenLoss;
      if (hiddenLoss) {
        onRenderStateChange("pending");
        if (!(typeof document !== "undefined" && document.hidden) && activeRef.current) {
          scheduleCanvasRecovery();
        }
      } else {
        canvas.dataset.renderer = "unavailable";
        onRenderStateChange("unavailable");
      }
      setLost(true);
    };
    const onRestored = () => {
      clearRecoveryTimer();
      recoveryAttemptsRef.current = 0;
      lostWhileHiddenRef.current = false;
      needsFirstFrameFenceRef.current = true;
      renderer.handleContextRestored();
      onRenderStateChange("pending");
      setLost(false);
    };
    canvas.addEventListener("webglcontextlost", onLost);
    canvas.addEventListener("webglcontextrestored", onRestored);
    return () => {
      clearRecoveryTimer();
      canvas.removeEventListener("webglcontextlost", onLost);
      canvas.removeEventListener("webglcontextrestored", onRestored);
      renderer.dispose();
    };
  }, [renderer, canvasKey, clearRecoveryTimer, onRenderStateChange, scheduleCanvasRecovery]);

  // Detect browser GC / tab suspension / bfcache restoration and re-verify or recreate the WebGL context.
  useEffect(() => {
    if (!renderer) return;
    const handleResume = (event?: Event) => {
      if (typeof document !== "undefined" && document.hidden) return;
      const glLost = lostRef.current || renderer.context.isContextLost();
      if (glLost) {
        if (lostWhileHiddenRef.current || !lostRef.current) {
          lostWhileHiddenRef.current = true;
          needsFirstFrameFenceRef.current = true;
          if (activeRef.current) onRenderStateChange("pending");
          if (!lostRef.current) {
            renderer.handleContextLost();
            setLost(true);
          }
          scheduleCanvasRecovery();
        }
        return;
      }
      const persisted = event?.type === "pageshow" && (event as PageTransitionEvent).persisted;
      if (persisted || event?.type === "resume") {
        // Always re-fence on bfcache/freeze wake even if activeRef is still false before React commits tabHidden=false.
        needsFirstFrameFenceRef.current = true;
        if (activeRef.current) {
          onRenderStateChange("pending");
          setRecoveryEpoch(v => v + 1);
        }
      }
    };
    const onVisibility = () => {
      if (document.hidden) {
        wasHiddenRef.current = true;
        return;
      }
      if (wasHiddenRef.current) {
        wasHiddenRef.current = false;
        returnedVisibleAtRef.current = performance.now();
      }
      handleResume();
    };
    document.addEventListener("visibilitychange", onVisibility);
    document.addEventListener("resume", handleResume);
    window.addEventListener("pageshow", handleResume);
    window.addEventListener("focus", handleResume);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      document.removeEventListener("resume", handleResume);
      window.removeEventListener("pageshow", handleResume);
      window.removeEventListener("focus", handleResume);
    };
  }, [renderer, onRenderStateChange, scheduleCanvasRecovery]);

  // When returning to foreground with an active layer whose context was evicted while hidden, begin recovery.
  useLayoutEffect(() => {
    if (!active || !renderer || !lost || !lostWhileHiddenRef.current) return;
    if (typeof document !== "undefined" && document.hidden) return;
    onRenderStateChange("pending");
    scheduleCanvasRecovery();
  }, [active, renderer, lost, onRenderStateChange, scheduleCanvasRecovery]);

  useLayoutEffect(() => {
    if (!renderer || lost) return;
    const resize = () => renderer.resize(width, height, Math.min(2, window.devicePixelRatio || 1));
    resize();
    return watchTopologyPixelRatio(window, resize);
  }, [renderer, width, height, lost]);

  useLayoutEffect(() => {
    if (!renderer || lost) return;
    renderer.setTheme(palette.isDark);
    renderer.setFilaments(active ? buildActiveFilamentDescriptors(pulses, spotlightLayer, palette.isDark) : []);
  }, [renderer, lost, pulses, spotlightLayer, palette.isDark, active]);

  useLayoutEffect(() => {
    const canvas = canvasRef.current, glRenderer = renderer;
    if (!canvas || !glRenderer || lost) return;
    if (!active) {
      wasInactiveRef.current = true;
      glRenderer.clear();
      lastFrameRef.current = 0;
      transitsRef.current.clear();
      arrivalsRef.current.clear();
      canvas.removeAttribute("data-pulse-arrivals");
      return;
    }
    let fence: WebGLSync | null = null;
    const gl = glRenderer.context;
    const handleDetectedContextLoss = (lostWhileInactive = false) => {
      glRenderer.handleContextLost();
      needsFirstFrameFenceRef.current = true;
      canvas.dataset.pulseAnimating = "false";
      const justReturnedFromHidden =
        returnedVisibleAtRef.current > 0 && performance.now() - returnedVisibleAtRef.current < POST_WAKE_LOSS_GRACE_MS;
      const hiddenOrWakeLoss =
        lostWhileInactive ||
        (typeof document !== "undefined" && document.hidden) ||
        !activeRef.current ||
        justReturnedFromHidden ||
        lostWhileHiddenRef.current;
      lostWhileHiddenRef.current = hiddenOrWakeLoss;
      if (hiddenOrWakeLoss) {
        onRenderStateChange("pending");
        setLost(true);
        scheduleCanvasRecovery();
      } else {
        canvas.dataset.renderer = "unavailable";
        onRenderStateChange("unavailable");
        setLost(true);
      }
    };
    const returningFromInactive = wasInactiveRef.current;
    if (gl.isContextLost()) {
      handleDetectedContextLoss(returningFromInactive);
      return;
    }
    wasInactiveRef.current = false;
    let firstFrame = needsFirstFrameFenceRef.current;
    if (firstFrame) {
      onRenderStateChange("pending");
    } else {
      canvas.dataset.renderer = "webgl2";
      canvas.dataset.pulseAnimating = "true";
      onRenderStateChange("ready");
    }
    let emptyFirstFrames = 0;
    let rafId = 0;
    let lastArrivalAttr = -1;
    const transits = transitsRef.current;
    const arrivals = arrivalsRef.current;
    const orbScratch = { x: 0, y: 0, dx: 1, dy: 0, radius: 0, r: 0, g: 0, b: 0, alpha: 0, spotlight: 0 };
    const warmthScratch = { x: 0, y: 0, radius: 0, side: 1 as -1 | 1, r: 0, g: 0, b: 0, alpha: 0 };
    const flashScratch = {
      x: 0,
      y: 0,
      width: 0,
      height: 0,
      side: 0 as -1 | 0 | 1,
      sweepProgress: 0.5,
      sweepDir: 0 as -1 | 0 | 1,
      r: 0,
      g: 0,
      b: 0,
      alpha: 0,
    };
    const cardPos = { x: 0, y: 0 };
    const sampleXs = new Float32Array(RIBBON_SAMPLES);
    const sampleYs = new Float32Array(RIBBON_SAMPLES);
    const ribbonBuf: TaperedRibbonBuffers = {
      leftX: new Float32Array(RIBBON_SAMPLES),
      leftY: new Float32Array(RIBBON_SAMPLES),
      rightX: new Float32Array(RIBBON_SAMPLES),
      rightY: new Float32Array(RIBBON_SAMPLES),
      headX: 0,
      headY: 0,
    };
    const emitPulseSegment = (
      lut: PathLUT,
      tailT: number,
      headT: number,
      reverse: boolean,
      orbRadiusWorld: number,
      wakeHeadHalfWorld: number,
      wakeTailHalfWorld: number,
      headRgb: RGBTuple,
      tailRgb: RGBTuple,
      alphaScale: number,
      showHeadTip: boolean,
      boosted: boolean,
      isDark: boolean,
      ox: number,
      oy: number,
      scale: number,
      cssW: number,
      cssH: number,
    ) => {
      const span = Math.abs(headT - tailT);
      if (span < 1e-4) return;

      const steps = RIBBON_SAMPLES - 1;
      const lastIdx = lut.count - 1;
      const clampedTail = tailT <= 0 ? 0 : tailT >= 1 ? 1 : tailT;
      const clampedHead = headT <= 0 ? 0 : headT >= 1 ? 1 : headT;
      let lo = findLUTIndex(lut, clampedTail);
      writeLUTSample(lut, lo, clampedTail, sampleXs, sampleYs, 0);
      writeLUTSample(lut, findLUTIndex(lut, clampedHead), clampedHead, sampleXs, sampleYs, steps);

      // Viewport AABB cull in screen space before sampling interior ribbon points.
      const hxScreen = ox + sampleXs[steps]! * scale;
      const hyScreen = oy + sampleYs[steps]! * scale;
      const txScreen = ox + sampleXs[0]! * scale;
      const tyScreen = oy + sampleYs[0]! * scale;
      if (
        Math.max(hxScreen, txScreen) < -96 ||
        Math.max(hyScreen, tyScreen) < -96 ||
        Math.min(hxScreen, txScreen) > cssW + 96 ||
        Math.min(hyScreen, tyScreen) > cssH + 96
      ) {
        return;
      }

      const deltaT = (headT - tailT) / steps;
      const forward = deltaT >= 0;
      const cumDist = lut.cumDist;
      for (let k = 1; k < steps; k++) {
        const rawT = tailT + deltaT * k;
        const clamped = rawT <= 0 ? 0 : rawT >= 1 ? 1 : rawT;
        if (forward) {
          while (lo + 1 < lastIdx && cumDist[lo + 1]! <= clamped) lo++;
        } else {
          while (lo > 0 && cumDist[lo]! > clamped) lo--;
        }
        writeLUTSample(lut, lo, clamped, sampleXs, sampleYs, k);
      }

      const laneOffsetWorld = computeDirectionalLaneOffset(reverse, orbRadiusWorld);
      computeTaperedRibbonPolygon(
        sampleXs,
        sampleYs,
        reverse,
        laneOffsetWorld,
        wakeTailHalfWorld,
        wakeHeadHalfWorld,
        ribbonBuf,
      );
      glRenderer.pushWakeRibbon(
        ribbonBuf.leftX,
        ribbonBuf.leftY,
        ribbonBuf.rightX,
        ribbonBuf.rightY,
        tailRgb.r,
        tailRgb.g,
        tailRgb.b,
        headRgb.r,
        headRgb.g,
        headRgb.b,
        alphaScale * (isDark ? (spotlightLayer ? 1.0 : 0.92) : spotlightLayer ? 0.92 : 0.80),
      );
      if (showHeadTip) {
        orbScratch.x = ribbonBuf.headX;
        orbScratch.y = ribbonBuf.headY;
        orbScratch.dx = sampleXs[steps]! - sampleXs[steps - 1]!;
        orbScratch.dy = sampleYs[steps]! - sampleYs[steps - 1]!;
        orbScratch.radius = orbRadiusWorld;
        orbScratch.r = headRgb.r;
        orbScratch.g = headRgb.g;
        orbScratch.b = headRgb.b;
        orbScratch.alpha = alphaScale * (isDark ? (spotlightLayer ? 1.0 : 0.92) : spotlightLayer ? 0.92 : 0.80);
        orbScratch.spotlight = spotlightLayer ? 1 : boosted ? 0.55 : 0;
        glRenderer.pushOrb(orbScratch);
      }
    };

    const renderFrame = (nowMs: number): { rendered: boolean; drewVisible: boolean } => {
      const prevFrame = lastFrameRef.current;
      const dtMs = prevFrame > 0 ? Math.min(80, Math.max(0, nowMs - prevFrame)) : 16.67;
      const continuous = prevFrame > 0 && nowMs - prevFrame < 250;
      const { packets: list, ambient } = pulsesRef.current;
      const nodes = nodeByIdRef.current;
      const pal = paletteRef.current;
      const isHighlighted = highlightActiveRef.current;

      const flight = evaluateCameraFlight(cameraFlightRef?.current, nowMs);
      const tr = flight ?? liveTransformRef.current;
      const ox = tr.x;
      const oy = tr.y;
      const scale = tr.scale;
      const cssW = canvasSizeRef.current.width;
      const cssH = canvasSizeRef.current.height;
      if (cssW <= 0 || cssH <= 0 || scale <= 0) return { rendered: false, drewVisible: false };

      glRenderer.beginFrame();

      const safeScale = Math.max(0.25, scale);
      const baseScreenOrbRadius = Math.max(4.5, Math.min(5.8, 5.1 * Math.sqrt(safeScale)));
      const boostFactor = spotlightLayer ? 1.34 : isHighlighted ? 1.12 : 1;
      const screenOrbRadius = Math.min(7.8, baseScreenOrbRadius * boostFactor);
      const baseOrbWorld = screenOrbRadius / safeScale;
      const initBase = (nowMs * CALM_EDGE_SPEED * 1.55) / 1000;
      for (const [nodeId, trState] of transits) {
        if (!stepHubTransitState(trState, dtMs, TRANSIT_PORT_DECAY_TAU_MS)) {
          transits.delete(nodeId);
        }
      }
      for (const [arrKey, arrState] of arrivals) {
        arrState.energy = stepDampedGlowEnergy(arrState.energy, dtMs, 0, ARRIVAL_DECAY_TAU_MS);
        arrState.sweepProgress = Math.min(1, arrState.sweepProgress + dtMs / CARD_SWEEP_DURATION_MS);
        if (arrState.energy <= 0) arrivals.delete(arrKey);
      }

      // Advance each packet in route order, including the time spent inside a hub.
      for (let i = 0; i < list.length; i++) {
        const packet = list[i]!;
        const { desc, travelLuts, hopDurs, rateFactor, totalMs, headRgb, tailRgb } = packet;
        const hopCount = travelLuts.length;
        const orbRadiusWorld = baseOrbWorld * (0.96 + 0.16 * rateFactor);
        const wakeHeadHalfWorld = orbRadiusWorld * 1.34;
        const wakeTailHalfWorld = orbRadiusWorld * 0.22;
        let phase = packet.phase;

        const rgb = tailRgb;
        if (phase === undefined) {
          phase = (initBase + desc.phaseOffset) % 1;
        } else {
          const prevPhase = phase;
          const nextPhase = prevPhase + dtMs / totalMs;
          if (continuous) {
            // Departure port caustic gleam as a light ribbon launches out of the origin card port
            if (desc.originNodeId && crossedPhase(prevPhase, nextPhase, 0.015)) {
              let depTr = transits.get(desc.originNodeId);
              if (!depTr) {
                depTr = createHubTransitState(tailRgb);
                transits.set(desc.originNodeId, depTr);
              }
              triggerHubTransitExit(
                depTr,
                desc.reverse ? -1 : 1,
                tailRgb.r,
                tailRgb.g,
                tailRgb.b,
                TRANSIT_PORT_DECAY_TAU_MS,
              );
            }
            let cursorMs = 0;
            const waveDir: -1 | 1 = desc.reverse ? -1 : 1;
            for (let h = 0; h < hopCount; h++) {
              cursorMs += hopDurs[h]!;
              const triggerPhase = cursorMs / totalMs;
              const isIntermediateHub = h < hopCount - 1;
              if (crossedPhase(prevPhase, nextPhase, triggerPhase)) {
                if (isIntermediateHub) {
                  const ptIdx = desc.reverse ? hopCount - 2 - h : h;
                  const hubId = desc.passThroughNodeIds[ptIdx];
                  if (hubId) {
                    let trState = transits.get(hubId);
                    if (!trState) {
                      trState = createHubTransitState(rgb);
                      transits.set(hubId, trState);
                    }
                    // Independent concurrent multi-wave hub entry + entry port caustic flare!
                    triggerHubTransitEntry(
                      trState,
                      waveDir,
                      rgb.r,
                      rgb.g,
                      rgb.b,
                      TRANSIT_PORT_DECAY_TAU_MS,
                    );
                  }
                } else if (desc.arrivalNodeId) {
                  const arrKey = `${desc.arrivalNodeId}:${desc.reverse ? "dn" : "up"}`;
                  let arrState = arrivals.get(arrKey);
                  if (!arrState) {
                    arrState = {
                      nodeId: desc.arrivalNodeId,
                      energy: 0,
                      sweepProgress: 0,
                      r: rgb.r,
                      g: rgb.g,
                      b: rgb.b,
                      reverse: desc.reverse,
                    };
                    arrivals.set(arrKey, arrState);
                  }
                  const prevE = arrState.energy;
                  const nextE = stepDampedGlowEnergy(prevE, 0, 0.84, ARRIVAL_DECAY_TAU_MS);
                  const blendW = nextE > 1e-4 ? Math.min(1, 0.65 / Math.max(0.65, prevE + 0.65)) : 1;
                  arrState.r = arrState.r + (rgb.r - arrState.r) * blendW;
                  arrState.g = arrState.g + (rgb.g - arrState.g) * blendW;
                  arrState.b = arrState.b + (rgb.b - arrState.b) * blendW;
                  arrState.energy = nextE;
                  arrState.sweepProgress = 0;
                }
              }
              if (isIntermediateHub) {
                const exitTriggerPhase = (cursorMs + HUB_TRANSIT_MS) / totalMs;
                if (crossedPhase(prevPhase, nextPhase, exitTriggerPhase)) {
                  const ptIdx = desc.reverse ? hopCount - 2 - h : h;
                  const hubId = desc.passThroughNodeIds[ptIdx];
                  if (hubId) {
                    let trState = transits.get(hubId);
                    if (!trState) {
                      trState = createHubTransitState(rgb);
                      transits.set(hubId, trState);
                    }
                    // Opposite exit port caustic flare synced with the outgoing hop launch!
                    triggerHubTransitExit(
                      trState,
                      waveDir,
                      rgb.r,
                      rgb.g,
                      rgb.b,
                      TRANSIT_PORT_DECAY_TAU_MS,
                    );
                  }
                }
              }
              cursorMs += isIntermediateHub ? HUB_TRANSIT_MS : TAIL_ABSORB_MS;
            }
          }
          phase = nextPhase % 1;
        }
        packet.phase = phase;

        const elapsedMs = phase * totalMs;
        let cursorMs = 0;
        for (let h = 0; h < hopCount; h++) {
          const lut = travelLuts[h]!;
          const hopDur = hopDurs[h]!;
          const beatDur = h < hopCount - 1 ? HUB_TRANSIT_MS : TAIL_ABSORB_MS;
          const trailLenWorld = spotlightLayer
            ? Math.min(lut.totalLength * 0.72, 118 + 54 * rateFactor)
            : Math.min(lut.totalLength * 0.66, 92 + 52 * rateFactor);
          const tailSpan = trailLenWorld / Math.max(24, lut.totalLength);

          if (elapsedMs < cursorMs + hopDur) {
            const rawU = (elapsedMs - cursorMs) / hopDur;
            const u = easeOrganicGlide(rawU);
            const headT = desc.reverse ? 1 - u : u;
            const tailU = easeOrganicGlide(Math.max(0, rawU - tailSpan));
            const tailT = desc.reverse ? 1 - tailU : tailU;
            // Smooth entry & exit taper over the first/last ~8% so light glides out of and into card ports cleanly
            const emergeAlpha = rawU < 0.08 ? rawU / 0.08 : 1;
            const exitAlpha = rawU > 0.92 ? 0.35 + 0.65 * ((1 - rawU) / 0.08) : 1;
            const alphaScale = (desc.blocked ? 0.76 : 1) * emergeAlpha * exitAlpha;
            emitPulseSegment(
              lut,
              tailT,
              headT,
              desc.reverse,
              orbRadiusWorld,
              wakeHeadHalfWorld,
              wakeTailHalfWorld,

              headRgb,
              tailRgb,
              alphaScale,
              true,
              isHighlighted,
              pal.isDark,
              ox,
              oy,
              scale,
              cssW,
              cssH,
            );
            break;
          }
          cursorMs += hopDur;

          if (elapsedMs < cursorMs + beatDur) {
            const absorbDur = Math.min(beatDur, TAIL_ABSORB_MS);
            const v = Math.min(1, (elapsedMs - cursorMs) / Math.max(1, absorbDur));
            const remSpan = tailSpan * (1 - v);
            if (remSpan > 0.005) {
              const headT = desc.reverse ? 0 : 1;
              const tailT = desc.reverse ? Math.min(1, remSpan) : Math.max(0, 1 - remSpan);
              const absorbAlpha = (1 - v) * (desc.blocked ? 0.72 : 0.92);
              emitPulseSegment(
                lut,
                tailT,
                headT,
                desc.reverse,
                orbRadiusWorld,
                wakeHeadHalfWorld,
                wakeTailHalfWorld,
                headRgb,
                tailRgb,
                absorbAlpha,
                false,
                isHighlighted,
                pal.isDark,
                ox,
                oy,
                scale,
                cssW,
                cssH,
              );
            }
            break;
          }
          cursorMs += beatDur;
        }
      }

      const flashPadWorld = 32 / safeScale + 24;
      const visMinX = -ox / scale - flashPadWorld;
      const visMinY = -oy / scale - flashPadWorld;
      const visMaxX = (cssW - ox) / scale + flashPadWorld;
      const visMaxY = (cssH - oy) / scale + flashPadWorld;
      const isCardVisible = (x: number, y: number, w: number, h: number) =>
        x + w >= visMinX && x <= visMaxX && y + h >= visMinY && y <= visMaxY;

      for (const [nodeId, amb] of ambient) {
        const card = nodes.get(nodeId);
        if (!card) continue;
        resolveAnimatedCardPosition(card.node.id, card.x, card.y, nowMs, cardPos);
        if (!isCardVisible(cardPos.x, cardPos.y, card.width, card.height)) continue;
        flashScratch.x = cardPos.x;
        flashScratch.y = cardPos.y;
        flashScratch.width = card.width;
        flashScratch.height = card.height;
        flashScratch.side = 0;
        flashScratch.sweepProgress = 0.5;
        flashScratch.sweepDir = 0;
        flashScratch.r = amb.r;
        flashScratch.g = amb.g;
        flashScratch.b = amb.b;
        flashScratch.alpha = amb.strength * (pal.isDark ? 0.28 : 0.14);
        glRenderer.pushCardFlash(flashScratch);
      }
      // A transit lights the entry port, sweeps across the card, and lights the exit port.
      for (const [nodeId, trState] of transits) {
        const card = nodes.get(nodeId);
        if (!card) {
          transits.delete(nodeId);
          continue;
        }
        resolveAnimatedCardPosition(card.node.id, card.x, card.y, nowMs, cardPos);
        if (!isCardVisible(cardPos.x, cardPos.y, card.width, card.height)) continue;
        const midY = cardPos.y + card.height * 0.5;
        const portR = Math.min(card.height * 0.46, 22);
        for (let wi = 0; wi < trState.waves.length; wi++) {
          const wave = trState.waves[wi]!;
          flashScratch.x = cardPos.x;
          flashScratch.y = cardPos.y;
          flashScratch.width = card.width;
          flashScratch.height = card.height;
          flashScratch.side = 0;
          flashScratch.sweepProgress = wave.progress;
          flashScratch.sweepDir = wave.dir;
          flashScratch.r = wave.r;
          flashScratch.g = wave.g;
          flashScratch.b = wave.b;
          flashScratch.alpha = wave.intensity * (pal.isDark ? 0.68 : 0.50);
          glRenderer.pushCardFlash(flashScratch);
        }
        if (trState.leftPortEnergy > 0.01) {
          warmthScratch.x = cardPos.x + 1;
          warmthScratch.y = midY;
          warmthScratch.radius = portR;
          warmthScratch.side = 1;
          warmthScratch.r = trState.leftR;
          warmthScratch.g = trState.leftG;
          warmthScratch.b = trState.leftB;
          warmthScratch.alpha = trState.leftPortEnergy * (pal.isDark ? 0.68 : 0.48);
          glRenderer.pushPortWarmth(warmthScratch);
        }
        if (trState.rightPortEnergy > 0.01) {
          warmthScratch.x = cardPos.x + card.width - 1;
          warmthScratch.y = midY;
          warmthScratch.radius = portR;
          warmthScratch.side = -1;
          warmthScratch.r = trState.rightR;
          warmthScratch.g = trState.rightG;
          warmthScratch.b = trState.rightB;
          warmthScratch.alpha = trState.rightPortEnergy * (pal.isDark ? 0.68 : 0.48);
          glRenderer.pushPortWarmth(warmthScratch);
        }
      }
      // Absorb each arrival at the receiving port.
      for (const [arrKey, arrState] of arrivals) {
        const card = nodes.get(arrState.nodeId);
        if (!card) {
          arrivals.delete(arrKey);
          continue;
        }
        resolveAnimatedCardPosition(card.node.id, card.x, card.y, nowMs, cardPos);
        if (!isCardVisible(cardPos.x, cardPos.y, card.width, card.height)) continue;
        const midY = cardPos.y + card.height * 0.5;
        const washR = Math.min(card.height * 0.48, 24);
        flashScratch.x = cardPos.x;
        flashScratch.y = cardPos.y;
        flashScratch.width = card.width;
        flashScratch.height = card.height;
        flashScratch.side = arrState.reverse ? -1 : 1;
        flashScratch.sweepProgress = arrState.sweepProgress;
        flashScratch.sweepDir = arrState.reverse ? -1 : 1;
        flashScratch.r = arrState.r;
        flashScratch.g = arrState.g;
        flashScratch.b = arrState.b;
        flashScratch.alpha = arrState.energy * (pal.isDark ? 0.90 : 0.68);
        glRenderer.pushCardFlash(flashScratch);
        warmthScratch.x = arrState.reverse ? cardPos.x + card.width - 1 : cardPos.x + 1;
        warmthScratch.y = midY;
        warmthScratch.radius = washR;
        warmthScratch.side = arrState.reverse ? -1 : 1;
        warmthScratch.r = arrState.r;
        warmthScratch.g = arrState.g;
        warmthScratch.b = arrState.b;
        warmthScratch.alpha = arrState.energy * (pal.isDark ? 0.72 : 0.50);
        glRenderer.pushPortWarmth(warmthScratch);
      }
      const result = glRenderer.endFrame(ox, oy, scale, nowMs / 1000);
      const activeGlowCount = transits.size + arrivals.size;
      if (!spotlightLayer && activeGlowCount !== lastArrivalAttr) {
        lastArrivalAttr = activeGlowCount;
        canvas.setAttribute("data-pulse-arrivals", String(activeGlowCount));
      }

      if (result.rendered) lastFrameRef.current = nowMs;
      return result;
    };

    const tick = (nowMs: number) => {
      if (firstFrame) {
        if (gl.isContextLost()) {
          handleDetectedContextLoss();
          return;
        }
        if (!fence) {
          if (canvasSizeRef.current.width <= 0 || canvasSizeRef.current.height <= 0 || !glRenderer.isReadyToDraw()) {
            rafId = requestAnimationFrame(tick);
            return;
          }
          const frame = renderFrame(nowMs);
          if (!frame.rendered) {
            rafId = requestAnimationFrame(tick);
            return;
          }
          if (!frame.drewVisible && emptyFirstFrames < MAX_EMPTY_FIRST_FRAMES) {
            emptyFirstFrames += 1;
            rafId = requestAnimationFrame(tick);
            return;
          }
          fence = gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE, 0);
          gl.flush();
        }
        const wait = fence ? gl.clientWaitSync(fence, 0, 0) : gl.WAIT_FAILED;
        if (wait === gl.WAIT_FAILED) {
          if (gl.isContextLost()) {
            handleDetectedContextLoss();
            return;
          }
          canvas.dataset.renderer = "unavailable";
          onRenderStateChange("unavailable");
          return;
        }
        if (wait !== gl.TIMEOUT_EXPIRED) {
          gl.deleteSync(fence);
          fence = null;
          if (gl.isContextLost()) {
            handleDetectedContextLoss();
            return;
          }
          firstFrame = false;
          needsFirstFrameFenceRef.current = false;
          recoveryAttemptsRef.current = 0;
          canvas.dataset.renderer = "webgl2";
          canvas.dataset.pulseAnimating = "true";
          onRenderStateChange("ready");
        }
      } else {
        if (gl.isContextLost()) {
          handleDetectedContextLoss();
          return;
        }
        renderFrame(nowMs);
      }
      rafId = requestAnimationFrame(tick);
    };
    tick(performance.now());
    return () => {
      cancelAnimationFrame(rafId);
      if (fence) gl.deleteSync(fence);
      canvas.dataset.pulseAnimating = "false";
    };
  }, [active, renderer, lost, recoveryEpoch, spotlightLayer, liveTransformRef, cameraFlightRef, onRenderStateChange, scheduleCanvasRecovery]);

  return <canvas key={canvasKey} ref={canvasRef} aria-hidden="true" data-pulse-canvas={spotlightLayer ? "spotlight" : "base"}
    data-pulse-count={layerCount} className={`pointer-events-none absolute inset-0 size-full ${className}`} />;
}
