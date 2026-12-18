"use client";

import * as React from "react";

import { Globe2Icon, NetworkIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { t } from "@/i18n";
import { formatShortDateTime } from "@/lib/format";
import type { ScanJobStatus, ScanNodeStatus, ScanTargetSource } from "@/lib/types";
import { cn } from "@/lib/utils";

export const SCAN_JOB_STATUS_META = {
  draft: { label: "Draft", className: "bg-muted text-muted-foreground", dot: "bg-muted-foreground", progress: 0 },
  queued: {
    label: "Queued",
    className: "bg-sky-500/10 text-sky-600 dark:text-sky-400",
    dot: "bg-sky-500",
    progress: 8,
  },
  running: {
    label: "Running",
    className: "bg-blue-500/10 text-blue-600 dark:text-blue-400",
    dot: "bg-blue-500",
    progress: 50,
  },
  paused: {
    label: "Paused",
    className: "bg-amber-500/10 text-amber-600 dark:text-amber-400",
    dot: "bg-amber-500",
    progress: 40,
  },
  cancelling: {
    label: "Cancelling",
    className: "bg-orange-500/10 text-orange-600 dark:text-orange-400",
    dot: "bg-orange-500",
    progress: 90,
  },
  cancelled: {
    label: "Cancelled",
    className: "bg-muted text-muted-foreground",
    dot: "bg-muted-foreground",
    progress: 100,
  },
  completed: {
    label: "Completed",
    className: "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
    dot: "bg-emerald-500",
    progress: 100,
  },
  partial: {
    label: "Partial",
    className: "bg-amber-500/10 text-amber-600 dark:text-amber-400",
    dot: "bg-amber-500",
    progress: 100,
  },
  failed: { label: "Failed", className: "bg-destructive/10 text-destructive", dot: "bg-destructive", progress: 100 },
} as const satisfies Record<ScanJobStatus, { label: string; className: string; dot: string; progress: number }>;

export function ScanStatusBadge({ status, className }: { status: ScanJobStatus; className?: string }) {
  const meta = SCAN_JOB_STATUS_META[status] ?? SCAN_JOB_STATUS_META.draft;
  return (
    <Badge variant="outline" className={cn("gap-1.5 border-transparent", meta.className, className)}>
      <span className={cn("size-1.5 rounded-full", meta.dot)} />
      {t(meta.label)}
    </Badge>
  );
}

const NODE_STATUS_META = {
  unknown: { label: "Unknown", className: "bg-muted text-muted-foreground", dot: "bg-muted-foreground" },
  online: {
    label: "Online",
    className: "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
    dot: "bg-emerald-500",
  },
  degraded: { label: "Degraded", className: "bg-amber-500/10 text-amber-600 dark:text-amber-400", dot: "bg-amber-500" },
  offline: { label: "Offline", className: "bg-destructive/10 text-destructive", dot: "bg-destructive" },
} as const satisfies Record<ScanNodeStatus, { label: string; className: string; dot: string }>;

export function ScanNodeStatusBadge({ status }: { status: ScanNodeStatus }) {
  const meta = NODE_STATUS_META[status] ?? NODE_STATUS_META.unknown;
  return (
    <Badge variant="outline" className={cn("gap-1.5 border-transparent", meta.className)}>
      <span className={cn("size-1.5 rounded-full", meta.dot)} />
      {t(meta.label)}
    </Badge>
  );
}

const SOURCE_LABELS = {
  manual: "Manual",
  asset_library: "Asset library",
  fofa: "FOFA",
  scopesentry: "ScopeSentry",
  ai: "AI",
} as const satisfies Record<ScanTargetSource, string>;

export function ScanSourceBadge({ source }: { source: ScanTargetSource }) {
  return (
    <Badge variant="secondary" className="text-[10px]">
      {SOURCE_LABELS[source] ? t(SOURCE_LABELS[source]) : source}
    </Badge>
  );
}

export function ScanAssetPlaneBadge({
  plane,
  networkScopeId,
  networkScopeName,
}: {
  plane?: string | null;
  networkScopeId?: number | null;
  networkScopeName?: string | null;
}) {
  const intranet = plane === "intranet";
  const Icon = intranet ? NetworkIcon : Globe2Icon;
  return (
    <Badge
      variant="outline"
      className={cn(
        "gap-1 font-normal text-[10px]",
        intranet
          ? "border-violet-500/25 bg-violet-500/8 text-violet-700 dark:text-violet-300"
          : "border-sky-500/25 bg-sky-500/8 text-sky-700 dark:text-sky-300",
      )}
    >
      <Icon className="size-3" />
      {intranet ? t("Intranet") : t("External")}
      {intranet && (networkScopeName || networkScopeId) ? (
        <span className="max-w-[130px] truncate">· {networkScopeName ? networkScopeName : `#${networkScopeId}`}</span>
      ) : null}
    </Badge>
  );
}

export function ScanTime({ value, className }: { value?: string | null; className?: string }) {
  return (
    <span className={cn("text-[11px] text-muted-foreground tabular-nums", className)}>
      {formatShortDateTime(value, { seconds: false, empty: "—" })}
    </span>
  );
}

export function scanTargets(scope: Record<string, unknown> | undefined): string[] {
  if (!scope) return [];
  const out: string[] = [];
  for (const key of ["root_domains", "subdomains", "ips", "cidrs", "urls"]) {
    const value = scope[key];
    if (Array.isArray(value)) {
      for (const item of value) {
        if (typeof item === "string" && item.trim()) out.push(item.trim());
      }
    }
  }
  return out;
}

export function scopeFromLines(text: string): Record<string, string[]> {
  const rootDomains: string[] = [];
  const cidrs: string[] = [];
  const urls: string[] = [];
  const ips: string[] = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    if (/^https?:\/\//i.test(line)) urls.push(line);
    else if (/^\d{1,3}(?:\.\d{1,3}){3}\/\d{1,2}$/.test(line)) cidrs.push(line);
    else if (/^\d{1,3}(?:\.\d{1,3}){3}(?::\d{1,5})?$/.test(line) || /^[0-9a-f:]*:[0-9a-f:]+$/i.test(line))
      ips.push(line);
    else rootDomains.push(line);
  }
  return { root_domains: rootDomains, cidrs, ips, urls };
}

export function JsonBlock({ value, className }: { value: unknown; className?: string }) {
  const text = React.useMemo(() => {
    try {
      return JSON.stringify(value ?? {}, null, 2);
    } catch {
      return "{}";
    }
  }, [value]);
  return (
    <pre
      className={cn("max-h-80 overflow-auto rounded-md border bg-muted/30 p-2 text-[10px] leading-relaxed", className)}
    >
      {text}
    </pre>
  );
}
