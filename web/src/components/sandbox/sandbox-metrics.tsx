"use client";

import { Badge } from "@/components/ui/badge";
import { t } from "@/i18n";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";

export function sandboxComponentLabel(component: string): string {
  if (component === "worker") return t("Task worker");
  if (component === "egress-proxy") return t("Egress proxy");
  return component || "—";
}

export function SandboxComponentBadge({ component }: { component: string }) {
  return (
    <Badge variant="outline" className="font-normal">
      {sandboxComponentLabel(component)}
    </Badge>
  );
}

function stateTone(state: string): string {
  const normalized = state.toLowerCase();
  if (normalized === "running") return "border-emerald-500/40 text-emerald-600 dark:text-emerald-400";
  if (normalized === "paused" || normalized === "restarting") {
    return "border-amber-500/40 text-amber-600 dark:text-amber-400";
  }
  if (normalized === "exited" || normalized === "dead") return "border-destructive/40 text-destructive";
  return "text-muted-foreground";
}

export function SandboxStateBadge({ state }: { state: string }) {
  return (
    <Badge variant="outline" className={cn("font-mono font-normal lowercase", stateTone(state))}>
      {state || "—"}
    </Badge>
  );
}

export function SandboxCpuCell({ value }: { value?: number | null }) {
  return <span className="font-mono text-xs tabular-nums">{value == null ? "—" : `${value.toFixed(1)}%`}</span>;
}

function memoryBarTone(percent: number): string {
  if (percent >= 90) return "bg-red-500";
  if (percent >= 75) return "bg-amber-500";
  return "bg-emerald-500";
}

export function SandboxMemoryCell({ bytes, limitBytes }: { bytes?: number | null; limitBytes?: number | null }) {
  if (bytes == null) return <span className="font-mono text-muted-foreground text-xs">—</span>;
  const pct = limitBytes && limitBytes > 0 ? Math.min(100, (bytes / limitBytes) * 100) : 0;
  return (
    <div className="grid min-w-28 gap-1">
      <span className="font-mono text-xs tabular-nums">
        {formatBytes(bytes)}
        {limitBytes ? <span className="text-muted-foreground"> / {formatBytes(limitBytes)}</span> : null}
      </span>
      {limitBytes ? (
        <div className="h-1 w-24 overflow-hidden rounded-full bg-muted">
          <div className={cn("h-full rounded-full", memoryBarTone(pct))} style={{ width: `${pct}%` }} />
        </div>
      ) : null}
    </div>
  );
}

export function SandboxPidsCell({ value }: { value?: number | null }) {
  return <span className="font-mono text-xs tabular-nums">{value ?? "—"}</span>;
}

export function shortContainerId(id: string): string {
  return id.length > 12 ? id.slice(0, 12) : id;
}

export function sandboxPoolPercent(used: number, capacity: number): number {
  if (!capacity || capacity <= 0) return 0;
  return Math.min(100, Math.max(0, (used / capacity) * 100));
}
