import { useMemo, type ReactNode } from "react";
import { Badge, type BadgeVariant } from "@cloudflare/kumo/components/badge";
import { InlineNotice } from "../notice.tsx";
import { dnsPluginActionVariant, formatMs } from "./inspect-helpers.ts";
import type { DNSPluginStep, PluginTraceEvent } from "./types.ts";

export function TraceAttributesList({ attributes }: { attributes?: Record<string, string> }) {
  const entries = useMemo(
    () => (attributes ? Object.entries(attributes).sort(([a], [b]) => a.localeCompare(b)) : []),
    [attributes],
  );
  if (!entries.length) return null;
  return (
    <div className="flex flex-wrap gap-1">
      {entries.map(([key, value]) => (
        <span
          key={key}
          className="inline-flex items-center gap-1 rounded bg-kumo-recessed px-1.5 py-0.5 font-mono text-[10.5px] text-kumo-default ring ring-kumo-hairline"
        >
          <span className="text-kumo-subtle">{key}=</span>
          <span className="break-all">{value}</span>
        </span>
      ))}
    </div>
  );
}

export function TraceEventsList({ events }: { events?: PluginTraceEvent[] }) {
  if (!events?.length) return null;
  return (
    <div className="grid gap-1 border-t border-kumo-hairline pt-2">
      <span className="text-[11px] font-medium text-kumo-subtle">Trace events</span>
      <ul className="grid gap-1">
        {events.map((ev, evIdx) => (
          <li key={`${ev.name}:${evIdx}`} className="flex flex-wrap items-center gap-1.5 text-xs">
            <span className="font-mono text-[10.5px] text-kumo-subtle tabular-nums">+{formatMs(ev.offset_ms ?? 0)}</span>
            <Badge variant="outline" className="font-mono text-[10.5px]">{ev.name}</Badge>
            <TraceAttributesList attributes={ev.attributes} />
          </li>
        ))}
      </ul>
    </div>
  );
}

export interface PluginTraceStepCommon {
  instance_id: string;
  type: string;
  action: string;
  duration_ms: number;
  outcome?: string;
  rule?: string;
  reason?: string;
  attributes?: Record<string, string>;
  events?: PluginTraceEvent[];
  error?: string;
}

export function PluginStepCard({
  index,
  step,
  actionBadge,
  stage,
  metaLabel,
  metaValue,
  compact = false,
  extraBadges,
  children,
}: {
  index: number;
  step: PluginTraceStepCommon;
  actionBadge: { variant: BadgeVariant; warningText: boolean };
  stage?: string;
  metaLabel?: string;
  metaValue?: string;
  compact?: boolean;
  extraBadges?: ReactNode;
  children?: ReactNode;
}) {
  const textCls = compact ? "text-[11px]" : "text-xs";
  return (
    <li className={`grid rounded-lg bg-kumo-base ${compact ? "gap-1.5 p-2 ring-kumo-hairline" : "relative gap-2 p-3 ring-kumo-line"} ring`}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className={`inline-flex items-center justify-center rounded-full bg-kumo-fill font-mono font-semibold text-kumo-default tabular-nums ${compact ? "size-4.5 text-[10.5px]" : "size-5 text-[11px]"}`}>
            {index + 1}
          </span>
          <span className="font-mono text-xs font-semibold text-kumo-default">{step.instance_id}</span>
          <Badge variant="outline" className={compact ? "font-mono text-[10.5px]" : undefined}>{step.type}</Badge>
          {stage && <Badge variant="secondary" className="font-mono text-[10.5px]">{stage}</Badge>}
          <Badge variant={actionBadge.variant} className={actionBadge.warningText ? "text-kumo-default" : undefined}>
            {step.action.replaceAll("_", " ")}
          </Badge>
          {step.outcome && <Badge variant="outline" className="font-mono text-[10.5px]">{step.outcome}</Badge>}
          {extraBadges}
        </div>
        <span className={`font-mono ${textCls} text-kumo-subtle tabular-nums`}>{formatMs(step.duration_ms)}</span>
      </div>

      {(step.rule || metaValue) && (
        <div className={`flex flex-wrap items-center gap-x-3 gap-y-1 ${textCls} text-kumo-subtle`}>
          {step.rule && <span>Rule: <span className="font-mono text-kumo-default">{step.rule}</span></span>}
          {metaValue && metaLabel && <span>{metaLabel}: <span className="font-mono text-kumo-default">{metaValue}</span></span>}
        </div>
      )}

      {step.reason && (
        <p className={`${textCls} text-kumo-subtle`}>
          Reason: <span className={compact ? undefined : "text-kumo-default"}>{step.reason}</span>
        </p>
      )}

      <TraceAttributesList attributes={step.attributes} />
      {children}
      <TraceEventsList events={step.events} />

      {step.error && <InlineNotice tone="error" className="text-xs">{step.error}</InlineNotice>}
    </li>
  );
}

export function DNSPluginStepsTimeline({ steps, compact = false }: { steps: DNSPluginStep[]; compact?: boolean }) {
  if (!steps.length) return null;
  return (
    <ol className={`observe-dns-plugin-steps grid ${compact ? "gap-1.5" : "gap-2"}`} aria-label="DNS plugin steps timeline">
      {steps.map((step, index) => (
        <PluginStepCard
          key={`${step.instance_id}:${step.stage}:${index}`}
          index={index}
          step={step}
          compact={compact}
          stage={step.stage}
          actionBadge={dnsPluginActionVariant(step.action)}
          metaLabel="Upstream"
          metaValue={step.upstream}
        />
      ))}
    </ol>
  );
}
