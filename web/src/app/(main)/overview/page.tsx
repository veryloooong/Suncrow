"use client";

import * as React from "react";

import Link from "next/link";

import {
  ActivityIcon,
  ArrowUpRightIcon,
  BugIcon,
  ClockIcon,
  DatabaseIcon,
  GaugeIcon,
  NetworkIcon,
  RadarIcon,
  ScanLineIcon,
  ServerIcon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  TargetIcon,
  ZapIcon,
} from "lucide-react";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";

import { PageHeader } from "@/components/page-header";
import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { type ChartConfig, ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import { Progress } from "@/components/ui/progress";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import { formatBytes, formatTokens } from "@/lib/format";
import { setVisibleInterval } from "@/lib/polling";
import type { Activity, RiskCalendarDay, RiskCalendarResponse } from "@/lib/types";
import { cn } from "@/lib/utils";
import { useActiveCompany, useActiveCompanyID } from "@/stores/company/company-store";

import { ScanStatusBadge } from "../scan/_components/scan-shared";
import { dashboardPageReducer, initialDashboardPageState } from "./_state/dashboard-page.reducer";

// ── chart constants ───────────────────────────────────────────────────────────

const dailyTrendConfig = {
  input: { label: t("Input"), color: "var(--chart-2)" },
  output: { label: t("Output"), color: "var(--chart-3)" },
  cacheRead: { label: t("Cache read"), color: "var(--chart-5)" },
} satisfies ChartConfig;

const riskWeekdayFmt = new Intl.DateTimeFormat(intlLocale, { weekday: "short" });

// ── helpers ──────────────────────────────────────────────────────────────────

function fmtRel(ts?: string | number): string {
  if (!ts) return "—";
  const ms = Date.now() - (typeof ts === "number" ? ts * 1000 : Date.parse(ts as string));
  const s = Math.floor(ms / 1000);
  if (s < 60) return t("{n}s ago", { n: s });
  const m = Math.floor(s / 60);
  if (m < 60) return t("{n}m ago", { n: m });
  const h = Math.floor(m / 60);
  if (h < 24) return t("{n}h ago", { n: h });
  return t("{n}d ago", { n: Math.floor(h / 24) });
}

function currencySymbol(code?: string): string {
  if (code === "CNY") return "¥";
  if (code === "USD") return "$";
  return "€";
}

const ASSET_TYPE_LABELS: Record<string, string> = {
  root_domain: t("Root domain"),
  ip: "IP",
  subdomain: t("Subdomain"),
  app: t("App"),
  service: t("Service"),
  endpoint: t("Endpoint"),
};

const ASSET_COLORS: Record<string, string> = {
  root_domain: "bg-blue-500",
  ip: "bg-indigo-400",
  subdomain: "bg-violet-500",
  app: "bg-orange-400",
  service: "bg-cyan-500",
  endpoint: "bg-emerald-500",
};

type NodeHardware = {
  hostname?: string;
  cpu_cores?: number;
  load_1?: number;
  mem_total_bytes?: number;
  mem_available_bytes?: number;
  disk_total_bytes?: number;
  disk_free_bytes?: number;
};

type NodeCapabilities = {
  arch?: string;
  runtime?: string;
  hardware?: NodeHardware;
};

function clampPct(value: number): number {
  return Math.max(0, Math.min(100, Math.round(value)));
}

function scopeTargetCount(scope: Record<string, unknown> | undefined): number {
  if (!scope) return 0;
  return ["root_domains", "subdomains", "ips", "cidrs", "urls"].reduce((sum, key) => {
    const value = scope[key];
    return sum + (Array.isArray(value) ? value.length : 0);
  }, 0);
}

function statusColor(code: number): string {
  if (code < 300) return "text-emerald-500";
  if (code < 400) return "text-blue-400";
  if (code < 500) return "text-amber-400";
  return "text-red-400";
}

function statusBg(code: number): string {
  if (code < 300) return "bg-emerald-500";
  if (code < 400) return "bg-blue-400";
  if (code < 500) return "bg-amber-400";
  return "bg-red-400";
}

// ── sub-components ────────────────────────────────────────────────────────────

function LiveDot({ className }: { className?: string }) {
  return <span className={cn("inline-block size-1.5 shrink-0 animate-pulse rounded-full bg-blue-400", className)} />;
}

function SectionTitle({
  icon: Icon,
  children,
  sub,
}: {
  icon: React.ElementType;
  children: React.ReactNode;
  sub?: React.ReactNode;
}) {
  return (
    <div className="mb-3 flex items-center justify-between">
      <div className="flex items-center gap-1.5 text-[13px] font-semibold">
        <Icon className="size-3.5 text-muted-foreground" />
        {children}
      </div>
      {sub && <span className="text-[11px] text-muted-foreground">{sub}</span>}
    </div>
  );
}

function RiskMiniStat({ dot, label, value }: { dot: string; label: string; value: number }) {
  return (
    <div className="flex items-center justify-between gap-1.5 px-1 py-1 text-[11px]">
      <span className="flex min-w-0 items-center gap-1.5 text-muted-foreground">
        <span className={cn("size-1.5 shrink-0 rounded-full", dot)} />
        <span className="truncate">{label}</span>
      </span>
      <span className="shrink-0 font-semibold text-sm tabular-nums">{value}</span>
    </div>
  );
}

function MetricTile({
  label,
  value,
  sub,
  tone,
}: {
  label: string;
  value: React.ReactNode;
  sub?: React.ReactNode;
  tone?: string;
}) {
  return (
    <div className="rounded-md border bg-muted/20 px-2.5 py-2">
      <div className={cn("text-xl font-semibold leading-7 tabular-nums", tone)}>{value}</div>
      <div className="text-[10px] font-medium text-muted-foreground">{label}</div>
      {sub && <div className="mt-0.5 truncate text-[10px] text-muted-foreground/80">{sub}</div>}
    </div>
  );
}

function ResourceBar({ label, value, detail }: { label: string; value: number | null; detail: string }) {
  return (
    <div>
      <div className="flex items-center justify-between text-[11px]">
        <span className="text-muted-foreground">{label}</span>
        <span className="font-mono tabular-nums">{value == null ? "—" : `${value}%`}</span>
      </div>
      <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-muted">
        <div
          className={cn(
            "h-full rounded-full",
            value == null
              ? "bg-muted-foreground/20"
              : value >= 85
                ? "bg-rose-500"
                : value >= 70
                  ? "bg-amber-500"
                  : "bg-emerald-500",
          )}
          style={{ width: `${value ?? 0}%` }}
        />
      </div>
      <div className="mt-0.5 truncate text-[10px] text-muted-foreground">{detail}</div>
    </div>
  );
}

// ── page ─────────────────────────────────────────────────────────────────────

export default function DashboardPage() {
  // The sidebar's company switcher narrows the finding-derived panels to that
  // company (server-side `company` filter). Undefined means all companies.
  const company = useActiveCompany();
  const companyId = useActiveCompanyID();
  const [state, dispatch] = React.useReducer(dashboardPageReducer, initialDashboardPageState);
  const { tasks, live, system, ops, tokenView } = state;
  const { findings, findingStats, stats, settings, pending, activity } = live;
  const { traffic, assetCounts, tools, llmProfiles, usageStats } = system;
  const { tab: tokenTab, days: tokenDays } = tokenView;
  const [riskCal, setRiskCal] = React.useState<RiskCalendarResponse | null>(null);

  // Risk calendar summary: keep the last seven days visible even when a day
  // has no events, so the strip always reads as a week.
  React.useEffect(() => {
    let alive = true;
    const load = async () => {
      const now = new Date();
      const day = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(
        2,
        "0",
      )}`;
      const month = day.slice(0, 7);
      const previous = new Date(now.getFullYear(), now.getMonth() - 1, 1);
      const previousMonth = `${previous.getFullYear()}-${String(previous.getMonth() + 1).padStart(2, "0")}`;
      try {
        // Pull the previous month too so the seven-day strip stays complete
        // across a month boundary.
        const [current, prior] = await Promise.all([
          api.riskCalendar({ month, day, companyId }),
          api.riskCalendar({ month: previousMonth, day, companyId }),
        ]);
        if (alive) setRiskCal({ ...current, days: [...prior.days, ...current.days] });
      } catch {
        /* the calendar page surfaces sync errors; the summary stays quiet */
      }
    };
    void load();
    const stopPolling = setVisibleInterval(load, 60_000);
    return () => {
      alive = false;
      stopPolling();
    };
  }, [companyId]);

  // The task list is the most expensive dashboard source. Poll it independently
  // so a large history cannot hold back every other dashboard panel.
  React.useEffect(() => {
    let alive = true;
    let loading = false;
    let signature = "";
    const load = async () => {
      if (loading) return;
      loading = true;
      try {
        const tr = await api.tasks();
        if (!alive) return;
        const nextSignature = JSON.stringify(tr.tasks);
        if (nextSignature !== signature) {
          signature = nextSignature;
          dispatch({ type: "tasksLoaded", tasks: tr.tasks });
        }
      } catch {
        /* transient errors — next poll retries */
      } finally {
        loading = false;
      }
    };
    void load();
    const stopPolling = setVisibleInterval(load, 5000);
    return () => {
      alive = false;
      stopPolling();
    };
  }, []);

  // The remaining fast sources stay batched so one poll causes a single render.
  React.useEffect(() => {
    let alive = true;
    let loading = false;
    const load = async () => {
      if (loading) return;
      loading = true;
      try {
        const [findings, findingStats, stats, settings, pending, activity, tokens] = await Promise.all([
          api.findings(undefined, company),
          api.findingStats(company),
          api.stats(),
          api.settings(),
          api.interceptPending(),
          api.activity(undefined, { limit: 30 }),
          api.tokenStats(),
        ]);
        if (!alive) return;
        dispatch({
          type: "liveLoaded",
          live: {
            findings,
            findingStats,
            stats,
            settings,
            pending,
            activity: activity.items,
            tokens: tokens.total ?? null,
          },
        });
      } catch {
        // Preserve stale data and retry on the next interval.
      } finally {
        loading = false;
      }
    };
    void load();
    const stopPolling = setVisibleInterval(load, 5000);
    return () => {
      alive = false;
      stopPolling();
    };
  }, [company]);

  // slow poll: traffic, assets, system-static (every 15s)
  React.useEffect(() => {
    let alive = true;
    const load = async () => {
      try {
        const [traf, counts, agentList, mcpList, skillList, toolList, profileList, usage] = await Promise.all([
          api.traffic(0, 50),
          api.assetCounts(),
          api.agents(),
          api.mcpServers(),
          api.skills(),
          api.tools(),
          api.llmProfiles(),
          api.usageStats(365),
        ]);
        if (!alive) return;
        dispatch({
          type: "systemLoaded",
          system: {
            traffic: traf.exchanges ?? [],
            assetCounts: counts ?? {},
            agents: agentList,
            mcpServers: mcpList,
            skills: skillList,
            tools: toolList,
            llmProfiles: profileList,
            usageStats: usage,
          },
        });
      } catch {
        /* transient errors */
      }
    };
    void load();
    const stopPolling = setVisibleInterval(load, 15000);
    return () => {
      alive = false;
      stopPolling();
    };
  }, []);

  // Scan plane, coverage and asset rollups. These are independent optional
  // sources, so one unavailable endpoint must not blank the whole card row.
  React.useEffect(() => {
    let alive = true;
    let loading = false;
    const load = async () => {
      if (loading) return;
      loading = true;
      try {
        const [assetOverview, nodes, jobs, coverage] = await Promise.allSettled([
          api.assetOverview(companyId),
          api.scanNodes(),
          api.scanJobs({ limit: 200, company_id: companyId ?? undefined }),
          api.proxyCoverage(companyId ?? undefined),
        ]);
        if (!alive) return;
        dispatch({
          type: "opsLoaded",
          ops: {
            assetOverview: assetOverview.status === "fulfilled" ? assetOverview.value : null,
            scanNodes: nodes.status === "fulfilled" ? (nodes.value.nodes ?? []) : [],
            scanNodeStats: nodes.status === "fulfilled" ? (nodes.value.stats ?? null) : null,
            scanJobs: jobs.status === "fulfilled" ? (jobs.value.jobs ?? []) : [],
            scanJobTotal: jobs.status === "fulfilled" ? (jobs.value.total ?? 0) : 0,
            proxyCoverage: coverage.status === "fulfilled" ? coverage.value : null,
          },
        });
      } finally {
        loading = false;
      }
    };
    void load();
    const stopPolling = setVisibleInterval(load, 15000);
    return () => {
      alive = false;
      stopPolling();
    };
  }, [companyId]);

  // ── derived ───────────────────────────────────────────────────────────────

  const tasksByStatus = React.useMemo(() => {
    const m: Record<string, number> = {};
    for (const t of tasks) m[t.status] = (m[t.status] ?? 0) + 1;
    return m;
  }, [tasks]);

  const findingsBySev = React.useMemo(() => {
    const m = { critical: 0, high: 0, medium: 0, low: 0 };
    for (const f of findings) {
      if (f.severity in m) m[f.severity as keyof typeof m]++;
    }
    return m;
  }, [findings]);

  const sortedTasks = React.useMemo(
    () =>
      [...tasks]
        .sort((a, b) => (b.last_activity_unix ?? b.created_unix ?? 0) - (a.last_activity_unix ?? a.created_unix ?? 0))
        .slice(0, 5),
    [tasks],
  );

  const recentFindings = React.useMemo(
    () => [...findings].sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts)).slice(0, 8),
    [findings],
  );

  const recentActivity = React.useMemo(
    () =>
      [...activity]
        .filter((a) => a.kind !== "usage")
        .sort((a, b) => b.seq - a.seq)
        .slice(0, 6),
    [activity],
  );

  const totalAssets = React.useMemo(() => Object.values(assetCounts).reduce((a, b) => a + b, 0), [assetCounts]);

  // asset type breakdown
  const assetByType = React.useMemo(() => {
    return Object.entries(assetCounts)
      .filter(([, n]) => n > 0)
      .sort(([, a], [, b]) => b - a)
      .slice(0, 8);
  }, [assetCounts]);

  const assetMax = assetByType[0]?.[1] ?? 1;

  const scanNodeStats = ops.scanNodeStats ?? { nodes: 0, online: 0, active_leases: 0, running_runs: 0 };

  const riskWeek = React.useMemo(() => {
    const byDate = new Map<string, RiskCalendarDay>((riskCal?.days ?? []).map((d) => [d.date, d]));
    const now = new Date();
    return Array.from({ length: 7 }, (_, index) => {
      const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - (6 - index));
      const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(
        2,
        "0",
      )}`;
      return { key, row: byDate.get(key) };
    });
  }, [riskCal]);
  const riskMaxIntel = React.useMemo(() => Math.max(1, ...riskWeek.map(({ row }) => row?.intel ?? 0)), [riskWeek]);
  const scanJobCounts = React.useMemo(() => {
    const counts: Record<string, number> = {};
    for (const job of ops.scanJobs) counts[job.status] = (counts[job.status] ?? 0) + 1;
    return counts;
  }, [ops.scanJobs]);
  const recentScanJobs = React.useMemo(
    () => [...ops.scanJobs].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at)).slice(0, 5),
    [ops.scanJobs],
  );

  const risk = React.useMemo(() => {
    const severity = {
      critical: findingStats?.critical ?? findingsBySev.critical,
      high: findingStats?.high ?? findingsBySev.high,
      medium: findingStats?.medium ?? findingsBySev.medium,
      low: findingStats?.low ?? findingsBySev.low,
    };
    const segments = [
      { key: "critical", label: t("Critical"), count: severity.critical, color: "var(--destructive)" },
      {
        key: "high",
        label: t("High"),
        count: severity.high,
        color: "color-mix(in oklab, var(--destructive) 68%, var(--warning))",
      },
      { key: "medium", label: t("Medium"), count: severity.medium, color: "var(--warning)" },
      { key: "low", label: t("Low"), count: severity.low, color: "var(--muted-foreground)" },
    ];
    const severityTotal = segments.reduce((sum, segment) => sum + segment.count, 0);
    const total = findingStats?.total ?? severityTotal;
    const withShare = segments.map((segment) => ({
      ...segment,
      share: severityTotal > 0 ? Math.round((segment.count / severityTotal) * 100) : 0,
    }));
    if (severityTotal === 0) {
      return {
        segments: withShare,
        total,
        background: "conic-gradient(var(--muted) 0deg 360deg)",
      };
    }
    let offset = 0;
    const stops = withShare
      .filter((segment) => segment.count > 0)
      .map((segment) => {
        const start = (offset / severityTotal) * 360;
        offset += segment.count;
        const end = (offset / severityTotal) * 360;
        return `${segment.color} ${start}deg ${end}deg`;
      });
    return { segments: withShare, total, background: `conic-gradient(${stops.join(", ")})` };
  }, [findingsBySev, findingStats]);

  const triage = React.useMemo(() => {
    if (!findingStats) return null;
    const share = (count: number) => (findingStats.total > 0 ? (count / findingStats.total) * 100 : 0);
    return [
      {
        key: "pending",
        label: t("Pending"),
        count: findingStats.pending,
        width: share(findingStats.pending),
        bar: "bg-warning",
      },
      {
        key: "submitted",
        label: t("Submitted"),
        count: findingStats.submitted,
        width: share(findingStats.submitted),
        bar: "bg-info",
      },
      {
        key: "accepted",
        label: t("Accepted"),
        count: findingStats.accepted,
        width: share(findingStats.accepted),
        bar: "bg-success",
      },
    ];
  }, [findingStats]);
  const findings24h = React.useMemo(
    () => findings.filter((finding) => Date.now() - Date.parse(finding.ts) < 86_400_000).length,
    [findings],
  );

  const resourceNode = React.useMemo(
    () =>
      ops.scanNodes.find((node) => node.kind === "local" && node.status === "online") ??
      ops.scanNodes.find((node) => node.status === "online") ??
      ops.scanNodes.find((node) => node.kind === "local") ??
      ops.scanNodes[0],
    [ops.scanNodes],
  );
  const hardware = ((resourceNode?.capabilities ?? {}) as NodeCapabilities).hardware ?? {};
  const cpuPct =
    hardware.cpu_cores && hardware.load_1 != null ? clampPct((hardware.load_1 / hardware.cpu_cores) * 100) : null;
  const memPct = hardware.mem_total_bytes
    ? clampPct(((hardware.mem_total_bytes - (hardware.mem_available_bytes ?? 0)) / hardware.mem_total_bytes) * 100)
    : null;
  const diskPct = hardware.disk_total_bytes
    ? clampPct(((hardware.disk_total_bytes - (hardware.disk_free_bytes ?? 0)) / hardware.disk_total_bytes) * 100)
    : null;
  const cpuDetail = hardware.cpu_cores
    ? `${hardware.cpu_cores} ${t("cores")} · ${t("load")} ${hardware.load_1?.toFixed(2) ?? "—"}`
    : "—";
  const memDetail = hardware.mem_total_bytes
    ? `${formatBytes(hardware.mem_total_bytes - (hardware.mem_available_bytes ?? 0))} / ${formatBytes(hardware.mem_total_bytes)}`
    : "—";
  const diskDetail = hardware.disk_total_bytes
    ? `${formatBytes(hardware.disk_free_bytes)} ${t("free")} / ${formatBytes(hardware.disk_total_bytes)}`
    : "—";

  const coverageSummary = ops.proxyCoverage?.summary;
  const coverageTotal = coverageSummary
    ? coverageSummary.covered + coverageSummary.gaps + coverageSummary.unverified + coverageSummary.overreach
    : 0;

  const overviewAssetByType = React.useMemo(() => {
    const source = ops.assetOverview?.by_type ?? assetCounts;
    return Object.entries(source)
      .filter(([, count]) => count > 0)
      .sort(([, a], [, b]) => b - a)
      .slice(0, 4);
  }, [ops.assetOverview, assetCounts]);

  // traffic status code breakdown
  const trafficByCodes = React.useMemo(() => {
    const m: Record<number, number> = {};
    for (const e of traffic) {
      const bucket = Math.floor(e.status / 100) * 100;
      m[bucket] = (m[bucket] ?? 0) + 1;
    }
    return Object.entries(m)
      .sort(([a], [b]) => Number(a) - Number(b))
      .map(([code, n]) => ({ code: Number(code), n }));
  }, [traffic]);

  const trafficMax = Math.max(...trafficByCodes.map((x) => x.n), 1);
  const recentTraffic = [...traffic].sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts)).slice(0, 5);

  // system
  const activeProfile = llmProfiles.find((p) => p.is_default);
  const enabledTools = tools.filter((t) => t.enabled);
  const pendingCount = pending.length;

  // ── token stats from the llm_usage ledger ────────────────────────────────
  // llm_usage is the always-on metering ledger: exact per call, including
  // aborted runs. The legacy activity-based estimate is intentionally gone.
  const defaultProfileId = activeProfile ? Number(activeProfile.id) : null;

  const profileIdByName = React.useMemo(() => {
    const m = new Map<string, number>();
    for (const p of llmProfiles) m.set(p.name, Number(p.id));
    return m;
  }, [llmProfiles]);

  type ProfileTokenRow = {
    key: number | null;
    name: string;
    calls: number;
    tasks: number;
    input: number;
    output: number;
    cacheRead: number;
    cost: number | null;
  };

  // One row per profile in the ledger. A renamed or deleted profile still
  // contributes to the totals; it falls back to the default bucket.
  const profileTokenRows = React.useMemo<ProfileTokenRow[]>(() => {
    return (usageStats?.by_profile ?? [])
      .map((p) => {
        const key = profileIdByName.get(p.profile_name) ?? defaultProfileId;
        const profile = llmProfiles.find((x) => Number(x.id) === key);
        return {
          key,
          name: profile?.name || p.profile_name || t("Other"),
          calls: p.calls,
          tasks: p.tasks,
          input: p.input_tokens,
          output: p.output_tokens,
          cacheRead: p.cache_read_tokens,
          cost: p.cost ?? null,
        };
      })
      .sort((a, b) => b.input + b.output - (a.input + a.output));
  }, [usageStats, profileIdByName, llmProfiles, defaultProfileId]);

  const visibleProfileRows = React.useMemo(
    () => (tokenTab === "all" ? profileTokenRows : profileTokenRows.filter((r) => r.key === tokenTab)),
    [tokenTab, profileTokenRows],
  );

  const displayedTokens = React.useMemo(
    () =>
      visibleProfileRows.reduce(
        (acc, r) => {
          acc.input += r.input;
          acc.output += r.output;
          acc.cacheRead += r.cacheRead;
          acc.calls += r.calls;
          acc.tasks += r.tasks;
          return acc;
        },
        { input: 0, output: 0, cacheRead: 0, calls: 0, tasks: 0 },
      ),
    [visibleProfileRows],
  );

  const maxProfileTokens = Math.max(...profileTokenRows.map((r) => r.input + r.output), 1);
  const tokenTotal = displayedTokens.input + displayedTokens.output;
  const cacheHitPct =
    displayedTokens.input > 0 ? Math.round((displayedTokens.cacheRead / displayedTokens.input) * 100) : 0;

  // Fill every day in the window so quiet days stay visible instead of
  // compressing the timeline. Buckets are UTC, matching UsageDaily.
  const dailyTokenData = React.useMemo(() => {
    const dayMs = 86_400_000;
    const now = new Date();
    const end = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
    const buckets = new Map<string, { input: number; output: number; cacheRead: number }>();
    for (let ts = end - (tokenDays - 1) * dayMs; ts <= end; ts += dayMs) {
      buckets.set(new Date(ts).toISOString().slice(0, 10), { input: 0, output: 0, cacheRead: 0 });
    }
    for (const d of usageStats?.daily ?? []) {
      const bucket = buckets.get(d.date);
      if (!bucket) continue;
      if (tokenTab !== "all" && (profileIdByName.get(d.profile_name) ?? defaultProfileId) !== tokenTab) continue;
      bucket.input += d.input_tokens;
      bucket.output += d.output_tokens;
      bucket.cacheRead += d.cache_read_tokens;
    }
    return [...buckets.entries()].map(([date, v]) => ({ date: date.slice(5), ...v }));
  }, [usageStats, tokenDays, tokenTab, profileIdByName, defaultProfileId]);

  const dailyHasData = dailyTokenData.some((d) => d.input + d.output + d.cacheRead > 0);

  const tokenTiles = [
    {
      label: t("Total (input+output)"),
      value: formatTokens(tokenTotal) || "—",
      sub: `${t("{count} calls", { count: displayedTokens.calls })} · ${t("{count} tasks", { count: displayedTokens.tasks })}`,
    },
    {
      label: t("Input (uncached)"),
      value: formatTokens(displayedTokens.input - displayedTokens.cacheRead) || "—",
      sub: `${formatTokens(displayedTokens.cacheRead)} ${t("Cache read")}`,
    },
    {
      label: t("Output"),
      value: formatTokens(displayedTokens.output) || "—",
      sub: tokenTotal > 0 ? `${Math.round((displayedTokens.output / tokenTotal) * 100)}%` : "—",
    },
    {
      label: t("Cache read"),
      value: formatTokens(displayedTokens.cacheRead) || "—",
      sub: `${cacheHitPct}% ${t("Cache hit rate")}`,
    },
    {
      label: t("Calls"),
      value: displayedTokens.calls.toLocaleString(),
      sub: t("{count} tasks", { count: displayedTokens.tasks }),
    },
  ];

  // activity kind label
  function kindLabel(a: Activity): string {
    if (a.kind === "tool_use") return a.tool ?? t("tool_use");
    if (a.kind === "tool_result") return t("tool_result");
    return t(a.kind);
  }

  function workerColor(w: string): string {
    if (w === "planner") return "text-violet-400";
    if (w === "mainagent") return "text-cyan-400";
    return "text-blue-400";
  }

  function workerBg(w: string): string {
    if (w === "planner") return "bg-violet-500/10 text-violet-400 border-violet-500/20";
    if (w === "mainagent") return "bg-cyan-500/10 text-cyan-400 border-cyan-500/20";
    return "bg-blue-500/10 text-blue-400 border-blue-500/20";
  }

  // ── render ────────────────────────────────────────────────────────────────

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      <PageHeader title={t("Overview")} description={t("System-wide status · live refresh")} />

      {/* ── Command center: risk / scan plane / resources / assets ── */}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
        <Card className="flex h-full flex-col p-4">
          <SectionTitle icon={ShieldAlertIcon} sub={company ? t("Selected company") : t("All companies")}>
            {t("Risk overview")}
          </SectionTitle>
          <div className="flex items-center gap-4">
            <div
              className="relative grid size-24 shrink-0 place-items-center rounded-full"
              style={{ background: risk.background }}
            >
              <div className="grid size-16 place-items-center rounded-full bg-card text-center">
                <div>
                  <div className="text-2xl font-semibold tabular-nums">{risk.total}</div>
                  <div className="text-[9px] text-muted-foreground">{t("Findings")}</div>
                </div>
              </div>
            </div>
            <div className="min-w-0 flex-1 space-y-1.5">
              {risk.segments.map((segment) => (
                <div key={segment.key} className="flex items-center gap-2 text-[11px]">
                  <span className="size-1.5 shrink-0 rounded-full" style={{ backgroundColor: segment.color }} />
                  <span className="min-w-0 flex-1 truncate text-muted-foreground">{segment.label}</span>
                  <span className="font-semibold tabular-nums">{segment.count}</span>
                  <span className="w-7 text-right text-[10px] tabular-nums text-muted-foreground">
                    {segment.share}%
                  </span>
                </div>
              ))}
            </div>
          </div>

          {triage && (
            <div className="mb-3 mt-3 border-t pt-2.5">
              <div className="text-[10px]">
                <span className="font-medium text-muted-foreground">{t("Triage status")}</span>
              </div>
              <div className="mt-1.5 space-y-1.5">
                {triage.map((segment) => (
                  <div key={segment.key} className="flex items-center gap-2 text-[10px]">
                    <span className="w-9 shrink-0 text-muted-foreground">{segment.label}</span>
                    <span className="h-1 flex-1 overflow-hidden rounded-full bg-muted">
                      <span
                        className={cn("block h-full rounded-full", segment.bar)}
                        style={{ width: `${segment.width}%` }}
                      />
                    </span>
                    <span className="w-5 shrink-0 text-right font-medium tabular-nums">{segment.count}</span>
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="mt-auto flex items-center justify-between border-t pt-2 text-[11px]">
            <span className="text-muted-foreground">
              {t("New in 24h")}{" "}
              <strong className={cn("tabular-nums", findings24h > 0 ? "text-rose-500" : "text-muted-foreground")}>
                +{findings24h}
              </strong>
            </span>
            <Link
              href="/function/findings"
              className="flex items-center gap-0.5 text-muted-foreground hover:text-foreground"
            >
              {t("View findings")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>
        </Card>

        <Card className="flex h-full flex-col p-4">
          <SectionTitle icon={ServerIcon} sub={t("{count} nodes", { count: scanNodeStats.nodes })}>
            {t("Scan plane")}
          </SectionTitle>
          <div className="grid grid-cols-2 gap-2">
            <MetricTile
              label={t("Nodes online")}
              value={`${scanNodeStats.online}/${scanNodeStats.nodes}`}
              tone="text-emerald-400"
              sub={t("Active leases {count}", { count: scanNodeStats.active_leases })}
            />
            <MetricTile
              label={t("Running jobs")}
              value={scanJobCounts.running ?? 0}
              tone="text-blue-400"
              sub={t("Queued {count}", { count: scanJobCounts.queued ?? 0 })}
            />
            <MetricTile
              label={t("Running runs")}
              value={scanNodeStats.running_runs}
              sub={t("{count} active leases", { count: scanNodeStats.active_leases })}
            />
            <MetricTile
              label={t("Completed")}
              value={scanJobCounts.completed ?? 0}
              tone="text-emerald-400"
              sub={t("{count} total", { count: ops.scanJobTotal })}
            />
          </div>
          <div className="mt-auto flex items-center justify-between border-t pt-2 text-[11px]">
            <span className="flex items-center gap-1.5 text-muted-foreground">
              <span className="size-1.5 rounded-full bg-emerald-500" />
              {t("Online")} {scanNodeStats.online}
            </span>
            <Link href="/scan/nodes" className="flex items-center gap-0.5 text-muted-foreground hover:text-foreground">
              {t("Open scan nodes")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>
        </Card>

        <Card className="flex h-full flex-col p-4">
          <SectionTitle icon={GaugeIcon} sub={resourceNode?.name ?? t("No node")}>
            {t("System resources")}
          </SectionTitle>
          <div className="space-y-2.5">
            <ResourceBar label={t("CPU")} value={cpuPct} detail={cpuDetail} />
            <ResourceBar label={t("Memory")} value={memPct} detail={memDetail} />
            <ResourceBar label={t("Disk")} value={diskPct} detail={diskDetail} />
          </div>
          <div className="mt-auto flex items-center justify-between border-t pt-2 text-[11px] text-muted-foreground">
            <span>
              {resourceNode
                ? `${resourceNode.kind === "local" ? t("Local") : t("Remote")} · ${resourceNode.status}`
                : t("No hardware data")}
            </span>
            <Link href="/scan/nodes" className="flex items-center gap-0.5 hover:text-foreground">
              {t("Details")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>
        </Card>

        <Card className="flex h-full flex-col p-4">
          <SectionTitle icon={DatabaseIcon} sub={company ? t("Selected company") : t("All companies")}>
            {t("Asset overview")}
          </SectionTitle>
          <div className="flex items-baseline gap-2">
            <span className="text-2xl font-semibold tabular-nums">{ops.assetOverview?.total ?? totalAssets}</span>
            <span className="text-[11px] text-emerald-400">
              {ops.assetOverview ? `+${ops.assetOverview.new_last_7_days ?? 0} ${t("in 7d")}` : "—"}
            </span>
          </div>
          <div className="mt-2.5 grid grid-cols-2 gap-2 text-[11px] text-muted-foreground">
            <span>
              {t("Assigned")} <strong className="text-foreground">{ops.assetOverview?.assigned ?? "—"}</strong>
            </span>
            <span>
              {t("Unassigned")} <strong className="text-foreground">{ops.assetOverview?.unassigned ?? "—"}</strong>
            </span>
            <span>
              {t("Companies")} <strong className="text-foreground">{ops.assetOverview?.companies ?? "—"}</strong>
            </span>
            <span>
              {t("Stale 30d")}{" "}
              <strong className="text-foreground">{ops.assetOverview?.stale_last_30_days ?? "—"}</strong>
            </span>
          </div>
          <div className="mt-3 space-y-1">
            {overviewAssetByType.slice(0, 3).map(([type, count]) => (
              <div key={type} className="flex items-center gap-2 text-[11px]">
                <span className="w-12 shrink-0 truncate text-muted-foreground">{ASSET_TYPE_LABELS[type] ?? type}</span>
                <div className="h-1 flex-1 overflow-hidden rounded-full bg-muted">
                  <div
                    className={cn("h-full rounded-full", ASSET_COLORS[type] ?? "bg-slate-400")}
                    style={{ width: `${(count / (overviewAssetByType[0]?.[1] ?? 1)) * 100}%` }}
                  />
                </div>
                <span className="w-8 text-right tabular-nums">{count}</span>
              </div>
            ))}
          </div>
          <div className="mt-auto flex items-center justify-between border-t pt-2 text-[11px]">
            <span className="text-muted-foreground">
              {t("{count} companies", { count: ops.assetOverview?.companies ?? 0 })}
            </span>
            <Link
              href="/function/assets"
              className="flex items-center gap-0.5 text-muted-foreground hover:text-foreground"
            >
              {t("Open assets")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>
        </Card>
      </div>

      {/* ── Risk calendar: external intel + internal findings by day ── */}
      <Card className="flex flex-col p-4">
        <SectionTitle
          icon={RadarIcon}
          sub={
            <span className="flex items-center gap-1">
              {t("Last 7 days")}
              <span className="ml-0.5 size-1 rounded-full bg-rose-500/80" />
              <span className="text-[10px]">KEV</span>
            </span>
          }
        >
          {t("Risk calendar")}
        </SectionTitle>
        <div className="flex flex-col gap-3 xl:flex-row xl:items-stretch">
          <div className="grid flex-1 grid-cols-7 gap-1.5">
            {riskWeek.map(({ key, row }) => {
              const intel = row?.intel ?? 0;
              const kev = row?.kev ?? 0;
              const ratio = intel / riskMaxIntel;
              const isToday = key === riskWeek[6]?.key;
              const date = new Date(`${key}T00:00:00`);
              return (
                <div
                  key={key}
                  title={`${key} · ${intel} · KEV ${kev} · ${t("Affected assets")} ${row?.affected ?? 0} · ${t(
                    "New findings",
                  )} ${row?.findings ?? 0}`}
                  className={cn(
                    "flex min-h-20 min-w-0 flex-col gap-1 rounded-lg border px-1.5 py-1.5",
                    isToday
                      ? "border-primary/50 bg-primary/[0.07] ring-1 ring-primary/15"
                      : "border-border/55 bg-muted/[0.12]",
                  )}
                >
                  <div className="flex items-center justify-center gap-1 text-[9px]">
                    <span
                      className={cn(
                        "hidden truncate font-medium sm:inline",
                        isToday ? "text-primary" : "text-muted-foreground",
                      )}
                    >
                      {isToday ? t("Today") : riskWeekdayFmt.format(date)}
                    </span>
                    <span
                      className={cn("shrink-0 tabular-nums", isToday ? "text-primary/70" : "text-muted-foreground/70")}
                    >
                      {date.getDate()}
                    </span>
                    {kev > 0 && <span className="size-1 shrink-0 rounded-full bg-rose-500" />}
                  </div>
                  <div className="flex items-baseline justify-center gap-1">
                    <span className="font-semibold text-[16px] leading-none tabular-nums">{intel}</span>
                    <span className="hidden text-[8px] font-medium text-muted-foreground/80 sm:inline">CVE</span>
                  </div>
                  <span className="mt-auto h-1 overflow-hidden rounded-full bg-muted">
                    <span
                      className={cn("block h-full rounded-full", isToday ? "bg-primary" : "bg-primary/55")}
                      style={{ width: `${Math.max(intel > 0 ? 8 : 0, Math.round(ratio * 100))}%` }}
                    />
                  </span>
                </div>
              );
            })}
          </div>

          <div className="grid grid-cols-3 gap-1 rounded-lg border border-border/55 bg-muted/[0.12] px-2 py-1 xl:w-60 xl:grid-cols-1 xl:divide-y xl:divide-border/50 xl:gap-0">
            <RiskMiniStat dot="bg-sky-500" label={t("Today's intel")} value={riskCal?.totals.intel ?? 0} />
            <RiskMiniStat dot="bg-amber-500" label={t("Affected assets")} value={riskCal?.totals.affected ?? 0} />
            <RiskMiniStat dot="bg-emerald-500" label={t("New findings")} value={riskCal?.totals.findings ?? 0} />
          </div>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t pt-2 text-[11px]">
          <span className="flex items-center gap-1.5 text-muted-foreground">
            <ClockIcon className="size-3.5 text-rose-500/80" />
            {riskCal?.upcoming[0]
              ? t("{count} KEV deadlines by {date}", {
                  count: riskCal.upcoming[0].kev,
                  date: riskCal.upcoming[0].date.slice(5),
                })
              : t("No KEV deadlines in the next 14 days")}
          </span>
          <Link
            href="/scan/risk-calendar"
            className="flex items-center gap-0.5 text-muted-foreground hover:text-foreground"
          >
            {t("View calendar")} <ArrowUpRightIcon className="size-3" />
          </Link>
        </div>
      </Card>

      {/* ── Recent scan jobs + coverage ── */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        <Card className="p-4 lg:col-span-2">
          <SectionTitle icon={ScanLineIcon} sub={t("{count} total", { count: ops.scanJobTotal })}>
            {t("Recent scan jobs")}
          </SectionTitle>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
            <MetricTile label={t("Running")} value={scanJobCounts.running ?? 0} tone="text-blue-400" />
            <MetricTile label={t("Queued")} value={scanJobCounts.queued ?? 0} tone="text-amber-400" />
            <MetricTile label={t("Failed")} value={scanJobCounts.failed ?? 0} tone="text-rose-400" />
            <MetricTile label={t("Cancelled")} value={scanJobCounts.cancelled ?? 0} />
            <MetricTile label={t("Completed")} value={scanJobCounts.completed ?? 0} tone="text-emerald-400" />
          </div>
          <div className="mt-3 divide-y">
            {recentScanJobs.length === 0 ? (
              <div className="py-5 text-center text-[10px] text-muted-foreground">{t("No scan jobs yet")}</div>
            ) : (
              recentScanJobs.map((job) => (
                <Link
                  key={job.id}
                  href={`/scan/jobs/detail?id=${job.id}`}
                  className="flex items-center gap-2 py-2 hover:bg-muted/20"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="truncate text-[11px] font-medium">{job.name}</span>
                      <ScanStatusBadge status={job.status} className="px-1.5 py-0 text-[9px]" />
                    </div>
                    <div className="mt-0.5 truncate text-[9px] text-muted-foreground">
                      {job.profile_name || t("Workflow")} · {scopeTargetCount(job.scope_snapshot)} {t("targets")} ·{" "}
                      {fmtRel(job.created_at)}
                    </div>
                  </div>
                  <ArrowUpRightIcon className="size-3 shrink-0 text-muted-foreground" />
                </Link>
              ))
            )}
          </div>
        </Card>

        <Card className="p-4">
          <SectionTitle
            icon={ShieldCheckIcon}
            sub={
              ops.proxyCoverage?.authorizations != null
                ? t("{count} authorizations", { count: ops.proxyCoverage.authorizations })
                : undefined
            }
          >
            {t("Coverage")}
          </SectionTitle>
          {coverageSummary ? (
            <>
              <div className="grid grid-cols-2 gap-2">
                <MetricTile label={t("Covered")} value={coverageSummary.covered} tone="text-emerald-400" />
                <MetricTile label={t("Gaps")} value={coverageSummary.gaps} tone="text-amber-400" />
                <MetricTile label={t("Unverified")} value={coverageSummary.unverified} tone="text-slate-400" />
                <MetricTile label={t("Overreach")} value={coverageSummary.overreach} tone="text-rose-400" />
              </div>
              <div className="mt-3 flex h-1.5 overflow-hidden rounded-full bg-muted">
                {[
                  { value: coverageSummary.covered, className: "bg-emerald-500" },
                  { value: coverageSummary.gaps, className: "bg-amber-500" },
                  { value: coverageSummary.unverified, className: "bg-slate-500" },
                  { value: coverageSummary.overreach, className: "bg-rose-500" },
                ].map((segment, index) => (
                  <div
                    key={index}
                    className={segment.className}
                    style={{ width: `${coverageTotal > 0 ? (segment.value / coverageTotal) * 100 : 0}%` }}
                  />
                ))}
              </div>
              <p className="mt-2 text-[9px] text-muted-foreground">
                {t("Coverage is based on the latest reachability probes.")}
              </p>
            </>
          ) : (
            <div className="py-6 text-center text-[10px] text-muted-foreground">{t("No coverage data")}</div>
          )}
          <div className="mt-3 flex justify-end border-t pt-2 text-[10px]">
            <Link
              href="/proxy/coverage"
              className="flex items-center gap-0.5 text-muted-foreground hover:text-foreground"
            >
              {t("Open coverage")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>
        </Card>
      </div>

      {/* ── Row 1: 5 stat cards ── */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        {/* Active tasks */}
        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <TargetIcon className="size-3" /> {t("Active tasks")}
            </div>
            <div className="flex items-baseline gap-1.5">
              <span className="text-2xl font-semibold tabular-nums">{tasksByStatus.running ?? 0}</span>
              <span className="text-xs text-muted-foreground">/ {tasks.length}</span>
            </div>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-x-2.5 gap-y-0.5 text-[10px]">
            {(tasksByStatus.running ?? 0) > 0 && (
              <span className="text-blue-400">{t("Exploring {count}", { count: tasksByStatus.running })}</span>
            )}
            {(tasksByStatus.paused ?? 0) > 0 && (
              <span className="text-amber-400">{t("Paused {count}", { count: tasksByStatus.paused })}</span>
            )}
            {(tasksByStatus.done ?? 0) > 0 && (
              <span className="text-emerald-400">{t("Completed {count}", { count: tasksByStatus.done })}</span>
            )}
            {tasks.length === 0 && <span className="text-muted-foreground">{t("No tasks")}</span>}
          </CardContent>
        </Card>

        {/* Confirmed findings */}
        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <BugIcon className="size-3" /> {t("Confirmed findings")}
            </div>
            <div className="text-2xl font-semibold tabular-nums">{findings.length}</div>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2.5 text-[10px]">
            <span className="text-rose-500">{t("Critical {count}", { count: findingsBySev.critical })}</span>
            <span className="text-red-400">{t("High {count}", { count: findingsBySev.high })}</span>
            <span className="text-amber-400">{t("Medium {count}", { count: findingsBySev.medium })}</span>
            <span className="text-slate-400">{t("Low {count}", { count: findingsBySev.low })}</span>
          </CardContent>
        </Card>

        {/* Asset nodes */}
        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <NetworkIcon className="size-3" /> {t("Asset nodes")}
            </div>
            <div className="text-2xl font-semibold tabular-nums">{totalAssets}</div>
          </CardHeader>
          <CardContent className="text-[10px] text-muted-foreground">{t("Shared across tasks")}</CardContent>
        </Card>

        {/* Traffic exchanges */}
        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <ActivityIcon className="size-3" /> {t("Traffic exchanges")}
            </div>
            <div className="text-2xl font-semibold tabular-nums">{traffic.length}</div>
          </CardHeader>
          <CardContent className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
            {settings?.traffic_capture ? (
              <>
                <LiveDot />
                <span>{t("Recording")}</span>
              </>
            ) : (
              <Link href="/system/settings" className="text-amber-500 hover:underline">
                {t("Capture is off · required for provable findings")}
              </Link>
            )}
          </CardContent>
        </Card>

        {/* LLM usage */}
        <Card className="col-span-2 gap-1 sm:col-span-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <ZapIcon className="size-3" /> {t("Token usage")}
            </div>
            <div className="text-2xl font-semibold tabular-nums">
              {formatTokens(displayedTokens.input + displayedTokens.output) || "—"}
            </div>
          </CardHeader>
          <CardContent className="text-[10px] text-muted-foreground">
            {t("In {input} (incl. cache {cache}) · Out {output}", {
              input: formatTokens(displayedTokens.input),
              cache: formatTokens(displayedTokens.cacheRead),
              output: formatTokens(displayedTokens.output),
            })}
          </CardContent>
        </Card>
      </div>

      {/* ── Row 2: LLM token usage ── */}
      <Card className="gap-0 p-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <ZapIcon className="size-3.5 text-muted-foreground" />
              {t("LLM token usage")}
            </div>
            <p className="mt-1 text-[10px] text-muted-foreground">
              <code className="rounded bg-muted/50 px-1 py-0.5 font-mono text-[9px]">llm_usage</code>
              <span className="mx-1">·</span>
              {t("All time")}
            </p>
          </div>
          {/* Profile tabs */}
          <div className="flex flex-wrap items-center gap-1">
            <button
              type="button"
              onClick={() => dispatch({ type: "tokenViewChanged", patch: { tab: "all" } })}
              className={cn(
                "rounded-md px-2.5 py-1 text-[10px] font-medium transition-colors",
                tokenTab === "all"
                  ? "bg-foreground text-background"
                  : "bg-muted/30 text-muted-foreground hover:text-foreground",
              )}
            >
              {t("All")}
            </button>
            {llmProfiles.map((p) => {
              const key = Number(p.id);
              const hasData = profileTokenRows.some((r) => r.key === key);
              return (
                <button
                  type="button"
                  key={p.id}
                  onClick={() => dispatch({ type: "tokenViewChanged", patch: { tab: key } })}
                  className={cn(
                    "flex items-center gap-1 rounded-md px-2.5 py-1 text-[10px] font-medium transition-colors",
                    tokenTab === key
                      ? "bg-foreground text-background"
                      : "bg-muted/30 text-muted-foreground hover:text-foreground",
                    !hasData && "opacity-40",
                  )}
                >
                  {p.name}
                  {p.is_default && (
                    <span
                      className={cn(
                        "rounded px-1 py-0 text-[8px]",
                        tokenTab === key ? "bg-background/20 text-background" : "bg-emerald-500/20 text-emerald-400",
                      )}
                    >
                      {t("Default")}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        </div>

        {/* KPI strip */}
        <div className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5">
          {tokenTiles.map((tile, index) => (
            <div
              key={tile.label}
              className={cn(
                "rounded-lg border bg-muted/20 px-3 py-2.5",
                index === tokenTiles.length - 1 && "col-span-2 sm:col-span-1",
              )}
            >
              <div className="text-lg font-semibold leading-6 tabular-nums tracking-tight">{tile.value}</div>
              <div className="text-[9px] font-medium text-muted-foreground">{tile.label}</div>
              <div className="mt-0.5 truncate text-[9px] text-muted-foreground/80">{tile.sub}</div>
            </div>
          ))}
        </div>

        <div className="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_300px]">
          {/* Daily trend */}
          <div className="flex min-w-0 flex-col rounded-lg border bg-muted/10 p-3">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <div className="text-[10px] font-medium text-muted-foreground">{t("Daily trend")}</div>
              <div className="flex gap-0.5 rounded-md border bg-background/60 p-0.5">
                {(
                  [
                    { days: 7, label: t("7d") },
                    { days: 30, label: t("30d") },
                    { days: 90, label: t("3mo") },
                    { days: 180, label: t("6mo") },
                    { days: 365, label: t("1y") },
                  ] as const
                ).map(({ days, label }) => (
                  <button
                    type="button"
                    key={days}
                    onClick={() => dispatch({ type: "tokenViewChanged", patch: { days } })}
                    className={cn(
                      "rounded px-2 py-0.5 text-[9px] font-medium transition-colors",
                      tokenDays === days
                        ? "bg-background text-foreground shadow-sm"
                        : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>
            <div className="mb-2 flex gap-3 text-[9px] text-muted-foreground">
              {(["input", "output", "cacheRead"] as const).map((k) => (
                <span key={k} className="flex items-center gap-1">
                  <span className="inline-block size-2 rounded-sm" style={{ background: dailyTrendConfig[k].color }} />
                  {dailyTrendConfig[k].label}
                </span>
              ))}
            </div>
            {dailyHasData ? (
              <ChartContainer config={dailyTrendConfig} className="h-[210px] w-full">
                <BarChart data={dailyTokenData} margin={{ top: 4, right: 4, bottom: 0, left: 0 }} maxBarSize={28}>
                  <CartesianGrid vertical={false} />
                  <XAxis
                    dataKey="date"
                    tickLine={false}
                    axisLine={false}
                    tick={{ fontSize: 10 }}
                    tickMargin={6}
                    interval="preserveStartEnd"
                    minTickGap={18}
                  />
                  <YAxis
                    tickFormatter={(v) => formatTokens(Number(v))}
                    tickLine={false}
                    axisLine={false}
                    tick={{ fontSize: 10 }}
                    width={44}
                  />
                  <ChartTooltip
                    cursor={false}
                    content={
                      <ChartTooltipContent
                        indicator="line"
                        formatter={(value, name) => (
                          <div className="flex w-full items-center justify-between gap-4">
                            <span>
                              {(dailyTrendConfig as Record<string, { label: string }>)[String(name)]?.label ??
                                String(name)}
                            </span>
                            <span className="font-mono font-semibold tabular-nums">{formatTokens(Number(value))}</span>
                          </div>
                        )}
                      />
                    }
                  />
                  <Bar dataKey="input" stackId="1" fill="var(--color-input)" radius={[0, 0, 0, 0]} />
                  <Bar dataKey="output" stackId="1" fill="var(--color-output)" radius={[0, 0, 0, 0]} />
                  <Bar dataKey="cacheRead" stackId="1" fill="var(--color-cacheRead)" radius={[4, 4, 0, 0]} />
                </BarChart>
              </ChartContainer>
            ) : (
              <div
                className="flex flex-1 items-center justify-center rounded-lg border bg-muted/10 text-xs text-muted-foreground"
                style={{ minHeight: 180 }}
              >
                {t("No data")}
              </div>
            )}
          </div>

          {/* Profile ranking */}
          <div className="flex min-w-0 flex-col self-start rounded-lg border bg-muted/10 p-3">
            <div className="mb-2 flex items-center justify-between">
              <div className="text-[10px] font-medium text-muted-foreground">{t("By profile")}</div>
            </div>
            {profileTokenRows.length === 0 ? (
              <div className="flex flex-1 items-center justify-center text-[10px] text-muted-foreground">
                {t("No data")}
              </div>
            ) : (
              <div className="-mr-1 flex max-h-[258px] flex-col gap-1 overflow-y-auto pr-1">
                {profileTokenRows.map((row) => {
                  const total = row.input + row.output;
                  const active = tokenTab === row.key;
                  const initials = row.name.trim().slice(0, 2).toUpperCase() || "?";
                  return (
                    <button
                      type="button"
                      key={`${row.key ?? "default"}-${row.name}`}
                      onClick={() => dispatch({ type: "tokenViewChanged", patch: { tab: row.key } })}
                      className={cn(
                        "rounded-md border px-2.5 py-2 text-left transition-colors",
                        active
                          ? "border-primary/40 bg-primary/10"
                          : "border-transparent bg-background/40 hover:bg-muted/40",
                      )}
                    >
                      <div className="flex items-center gap-2">
                        <span
                          className={cn(
                            "grid size-6 shrink-0 place-items-center rounded-md text-[9px] font-semibold",
                            active ? "bg-primary/15 text-primary" : "bg-muted text-muted-foreground",
                          )}
                        >
                          {initials}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1">
                            <span className="truncate text-[11px] font-medium">{row.name}</span>
                            {row.key === defaultProfileId && (
                              <span className="rounded bg-emerald-500/15 px-1 text-[8px] text-emerald-500">
                                {t("Default")}
                              </span>
                            )}
                          </div>
                          <div className="text-[9px] text-muted-foreground">
                            {t("{count} calls", { count: row.calls })} · {t("{count} tasks", { count: row.tasks })}
                          </div>
                        </div>
                        <div className="shrink-0 text-right">
                          <div className="font-mono text-[11px] font-semibold tabular-nums">{formatTokens(total)}</div>
                          {row.cost != null && (
                            <div className="text-[9px] tabular-nums text-muted-foreground">
                              {currencySymbol(usageStats?.price_currency)}
                              {row.cost.toFixed(2)}
                            </div>
                          )}
                        </div>
                      </div>
                      <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-muted">
                        <div
                          className="h-full rounded-full bg-primary/70 transition-all"
                          style={{ width: `${Math.max(2, (total / maxProfileTokens) * 100)}%` }}
                        />
                      </div>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      </Card>

      {/* ── Row 3: Activity feed | Findings ── */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        {/* Activity feed */}
        <Card className="p-4">
          <div className="mb-3 flex items-center justify-between">
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <ActivityIcon className="size-3.5 text-muted-foreground" />
              {t("Activity feed")}
            </div>
            <div className="flex items-center gap-2">
              <span className="text-[10px] text-muted-foreground">
                {t("{count} events", { count: activity.filter((a) => a.kind !== "usage").length })}
              </span>
              <Link
                href="/function/tasks"
                className="flex items-center gap-0.5 text-[10px] text-muted-foreground hover:text-foreground"
              >
                {t("View tasks")} <ArrowUpRightIcon className="size-3" />
              </Link>
            </div>
          </div>

          <div className="mb-2.5 flex flex-wrap gap-1.5">
            {(["tool_use", "tool_result", "text", "thinking", "result"] as const).map((kind) => {
              const count = activity.filter((a) => a.kind === kind).length;
              if (count === 0) return null;
              return (
                <span key={kind} className="rounded border bg-muted/20 px-1.5 py-0.5 text-[9px] text-muted-foreground">
                  {t(kind)} <strong className="text-foreground/70">{count}</strong>
                </span>
              );
            })}
          </div>

          <div className="divide-y">
            {recentActivity.length === 0 ? (
              <div className="py-4 text-center text-xs text-muted-foreground">{t("No activity records")}</div>
            ) : (
              recentActivity.map((a) => (
                <div key={a.seq} className="flex gap-2.5 py-2">
                  <span
                    className={cn(
                      "shrink-0 self-start rounded border px-1.5 py-0.5 font-mono text-[9px]",
                      workerBg(a.worker),
                    )}
                  >
                    {a.worker}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="text-[11px] font-medium">{kindLabel(a)}</div>
                    <div className="mt-0.5 truncate text-[10px] text-muted-foreground">{a.summary}</div>
                  </div>
                  <div className="shrink-0 text-right">
                    <Badge variant="outline" className="px-1.5 py-0 text-[9px] text-muted-foreground">
                      {t(a.kind)}
                    </Badge>
                    <div className="mt-0.5 text-[9px] tabular-nums text-muted-foreground">{fmtRel(a.ts)}</div>
                  </div>
                </div>
              ))
            )}
          </div>
        </Card>

        {/* Findings */}
        <Card className="p-4">
          <div className="mb-3 flex items-center justify-between">
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <BugIcon className="size-3.5 text-muted-foreground" />
              {t("Findings")}
            </div>
            <Link
              href="/function/findings"
              className="flex items-center gap-0.5 text-[10px] text-muted-foreground hover:text-foreground"
            >
              {t("All")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>

          <div className="divide-y">
            {recentFindings.length === 0 ? (
              <div className="py-4 text-center text-xs text-muted-foreground">{t("No findings")}</div>
            ) : (
              recentFindings.map((f) => (
                <div key={f.id} className="flex items-start gap-2 py-2">
                  <StatusBadge
                    domain="severity"
                    value={f.severity}
                    className="mt-0.5 shrink-0 px-1.5 py-0 text-[10px]"
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-[11px] font-semibold">{f.vulnclass}</span>
                      {f.task_description && (
                        <span className="truncate text-[10px] text-muted-foreground">{f.task_description}</span>
                      )}
                    </div>
                    <div className="mt-0.5 line-clamp-2 text-[10px] leading-snug text-muted-foreground">
                      {f.summary}
                    </div>
                  </div>
                  <span className="shrink-0 text-[9px] tabular-nums text-muted-foreground">{fmtRel(f.ts)}</span>
                </div>
              ))
            )}
          </div>
        </Card>
      </div>

      {/* ── Row 4: Task table ── */}
      <Card className="overflow-hidden p-0">
        <div className="flex items-center justify-between border-b px-4 py-3">
          <div className="flex items-center gap-1.5 text-xs font-semibold">
            <ClockIcon className="size-3.5 text-muted-foreground" />
            {t("Tasks")}
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[10px] text-muted-foreground">{t("{count} tasks", { count: tasks.length })}</span>
            <Link
              href="/function/tasks"
              className="flex items-center gap-0.5 text-[10px] text-muted-foreground hover:text-foreground"
            >
              {t("All")} <ArrowUpRightIcon className="size-3" />
            </Link>
          </div>
        </div>
        <table className="w-full border-collapse text-xs">
          <thead>
            <tr className="border-b">
              {(["Task", "Status", "Engine", "Goal progress", "In flight", "Last activity"] as const).map((h) => (
                <th
                  key={h}
                  className="px-4 py-2 text-left text-[9px] font-semibold uppercase tracking-widest text-muted-foreground first:pl-4"
                >
                  {t(h)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {sortedTasks.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-4 py-6 text-center text-xs text-muted-foreground">
                  {t("No tasks")}
                </td>
              </tr>
            ) : (
              sortedTasks.map((t) => {
                const goalsPct = t.goals_total ? Math.round(((t.goals_met ?? 0) / t.goals_total) * 100) : null;
                return (
                  <tr key={t.id} className="border-b last:border-0 transition-colors hover:bg-muted/30">
                    <td className="max-w-xs px-4 py-3">
                      <Link
                        href={`/function/tasks/detail?id=${t.id}&return_to=${encodeURIComponent("/overview")}`}
                        className="group flex flex-col"
                      >
                        <span className="truncate font-medium group-hover:underline">{t.description}</span>
                        <span className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">{t.id}</span>
                      </Link>
                    </td>
                    <td className="px-4 py-3">
                      <StatusBadge domain="task" value={t.status} dot className="px-1.5 py-0 text-[10px]" />
                    </td>
                    <td className="px-4 py-3">
                      <StatusBadge
                        domain="engine"
                        value={t.engine_mode ?? "idle"}
                        className="px-1.5 py-0 text-[10px]"
                      />
                    </td>
                    <td className="px-4 py-3">
                      {goalsPct !== null ? (
                        <div className="flex items-center gap-2">
                          <Progress value={goalsPct} className="h-1 w-14" />
                          <span className="tabular-nums text-muted-foreground">
                            {t.goals_met ?? 0}/{t.goals_total}
                          </span>
                        </div>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </td>
                    <td className="px-4 py-3 tabular-nums">
                      {(t.in_flight ?? 0) > 0 ? (
                        <span className="font-semibold">{t.in_flight}</span>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </td>
                    <td className="px-4 py-3 tabular-nums text-muted-foreground">
                      {fmtRel(t.last_activity_unix ?? t.created_unix)}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </Card>

      {/* ── Row 5: Asset distribution | Traffic status codes | Interception & pending approvals ── */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        {/* Asset distribution */}
        <Card className="p-4">
          <SectionTitle icon={NetworkIcon} sub={t("By type")}>
            {t("Asset distribution")}
          </SectionTitle>

          {assetByType.length === 0 ? (
            <div className="py-6 text-center text-xs text-muted-foreground">{t("No asset data")}</div>
          ) : (
            <div className="flex flex-col gap-2">
              {assetByType.map(([type, count]) => (
                <div key={type} className="flex items-center gap-2 text-xs">
                  <span className="w-8 shrink-0 text-right text-[10px] text-muted-foreground">
                    {ASSET_TYPE_LABELS[type] ?? type}
                  </span>
                  <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                    <div
                      className={cn("h-full rounded-full", ASSET_COLORS[type] ?? "bg-slate-400")}
                      style={{ width: `${(count / assetMax) * 100}%` }}
                    />
                  </div>
                  <span className="w-4 text-right tabular-nums">{count}</span>
                </div>
              ))}
            </div>
          )}

          <div className="mt-3 border-t pt-3 text-[10px] text-muted-foreground">
            {t("{count} nodes in total", { count: totalAssets })}
          </div>
        </Card>

        {/* Traffic status codes */}
        <Card className="p-4">
          <SectionTitle icon={ActivityIcon} sub={t("{count} requests", { count: traffic.length })}>
            {t("Traffic status codes")}
          </SectionTitle>

          {/* bar chart */}
          {trafficByCodes.length === 0 ? (
            <div className="py-6 text-center text-xs text-muted-foreground">{t("No traffic data")}</div>
          ) : (
            <>
              <div className="mb-3 flex items-end gap-2" style={{ height: 52 }}>
                {trafficByCodes.map(({ code, n }) => (
                  <div key={code} className="flex flex-1 flex-col items-center gap-1">
                    <span className="text-[9px] tabular-nums text-muted-foreground">{n}</span>
                    <div
                      className={cn("w-full min-h-1 rounded-sm", statusBg(code), "opacity-80")}
                      style={{ height: Math.max(4, (n / trafficMax) * 36) }}
                    />
                    <span className={cn("text-[9px] font-mono", statusColor(code))}>{code}</span>
                  </div>
                ))}
              </div>

              <div className="border-t pt-2.5">
                <div className="mb-1.5 text-[10px] text-muted-foreground">{t("Recent requests")}</div>
                <div className="flex flex-col gap-1.5">
                  {recentTraffic.map((e) => (
                    <div key={e.id} className="flex items-center gap-1.5 text-[10px]">
                      <span
                        className={cn(
                          "shrink-0 rounded border px-1 py-0 font-mono text-[9px]",
                          e.method === "GET"
                            ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
                            : "border-blue-500/30 bg-blue-500/10 text-blue-400",
                        )}
                      >
                        {e.method}
                      </span>
                      <span className="min-w-0 flex-1 truncate text-muted-foreground">
                        {e.host}
                        {e.url.replace(/^https?:\/\/[^/]+/, "").substring(0, 30)}
                      </span>
                      <span className={cn("shrink-0 font-mono text-[9px]", statusColor(e.status))}>{e.status}</span>
                    </div>
                  ))}
                </div>
              </div>
            </>
          )}
        </Card>

        {/* System status & pending approvals */}
        <Card className="p-4">
          <SectionTitle icon={ShieldCheckIcon}>{t("System status")}</SectionTitle>

          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between rounded-lg border bg-muted/20 px-3 py-2">
              <div className="text-[10px] text-muted-foreground">{t("LLM config")}</div>
              <Badge
                variant="outline"
                className={cn(
                  "text-[10px]",
                  stats?.llm_configured
                    ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
                    : "border-red-500/30 bg-red-500/10 text-red-400",
                )}
              >
                {stats?.llm_configured ? t("Configured") : t("Not configured")}
              </Badge>
            </div>

            <div className="rounded-lg border bg-muted/20 px-3 py-2">
              <div className="flex items-center justify-between">
                <div className="text-[10px] text-muted-foreground">{t("Traffic capture")}</div>
                <Badge
                  variant="outline"
                  className={cn(
                    "text-[10px]",
                    settings?.traffic_capture
                      ? "border-violet-500/30 bg-violet-500/10 text-violet-400"
                      : "border-amber-500/30 bg-amber-500/10 text-amber-500",
                  )}
                >
                  {settings?.traffic_capture ? t("On") : t("Off")}
                </Badge>
              </div>
              {settings && !settings.traffic_capture && (
                <p className="mt-1.5 text-[10px] leading-relaxed text-amber-500">
                  {t(
                    "Traffic capture is off: findings stay recorded, but captured HTTP traffic is required for provable findings.",
                  )}{" "}
                  <Link href="/system/settings" className="underline">
                    {t("Enable in settings")}
                  </Link>
                </p>
              )}
            </div>

            {activeProfile && (
              <div className="flex items-center justify-between rounded-lg border bg-muted/20 px-3 py-2">
                <div className="text-[10px] text-muted-foreground">{t("Active model")}</div>
                <span className="font-mono text-[10px]">{activeProfile.model}</span>
              </div>
            )}
          </div>

          {/* pending approvals */}
          {pendingCount > 0 && (
            <div className="mt-3">
              <div className="mb-1.5 text-[10px] font-medium text-amber-400">
                {t("Pending approvals ({count})", { count: pendingCount })}
              </div>
              <div className="flex flex-col gap-1.5">
                {pending.slice(0, 3).map((p) => (
                  <Link
                    key={p.id}
                    href="/system/intercept/approvals"
                    className="flex items-center justify-between rounded-lg border border-amber-500/20 bg-amber-500/5 px-2.5 py-2 hover:bg-amber-500/10"
                  >
                    <div className="min-w-0">
                      <div className="text-[10px] font-medium">{p.tool_name}</div>
                      <div className="text-[9px] text-muted-foreground">{p.agent_name}</div>
                    </div>
                    <ArrowUpRightIcon className="size-3 shrink-0 text-amber-400" />
                  </Link>
                ))}
                {pendingCount > 3 && (
                  <Link
                    href="/system/intercept/approvals"
                    className="text-center text-[10px] text-muted-foreground hover:text-foreground"
                  >
                    {t("{count} more…", { count: pendingCount - 3 })}
                  </Link>
                )}
              </div>
            </div>
          )}

          {pendingCount === 0 && (
            <div className="mt-3 rounded-lg border bg-muted/10 px-3 py-3 text-center text-[10px] text-muted-foreground">
              <ShieldCheckIcon className="mx-auto mb-1 size-4 text-emerald-500/50" />
              {t("No pending interception approvals")}
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}
