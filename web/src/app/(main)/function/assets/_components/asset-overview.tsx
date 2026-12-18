"use client";

import {
  ActivityIcon,
  ArrowRightIcon,
  BoxesIcon,
  BuildingIcon,
  CameraIcon,
  ClockIcon,
  DatabaseIcon,
  type LucideIcon,
  RefreshCwIcon,
  ShieldAlertIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { formatBytes } from "@/lib/format";
import type { Asset, AssetHealth, AssetOverview, AssetQualityReport, AssetSourceKind } from "@/lib/types";
import { cn } from "@/lib/utils";

type OverviewTab = {
  key: Asset["type"];
  label: string;
  icon: LucideIcon;
  tone: string;
};

const SOURCE_LABEL: Record<AssetSourceKind, string> = {
  manual: t("Manual"),
  scan: t("Scan"),
  agent: t("Agent"),
  fofa: "FOFA",
  scopesentry: "ScopeSentry",
  ct: t("Certificate Transparency"),
  passive_dns: t("Passive DNS"),
  import: t("Import"),
  system: t("System"),
  legacy: t("Legacy source"),
};

const SOURCE_BAR: Record<AssetSourceKind, string> = {
  manual: "bg-emerald-500",
  scan: "bg-sky-500",
  agent: "bg-violet-500",
  fofa: "bg-amber-500",
  scopesentry: "bg-blue-500",
  ct: "bg-cyan-500",
  passive_dns: "bg-indigo-500",
  import: "bg-slate-500",
  system: "bg-teal-500",
  legacy: "bg-muted-foreground/35",
};

const QUALITY_LABEL: Record<string, string> = {
  invalid_hostname: t("Invalid hostname"),
  invalid_ip: t("Invalid IP"),
  invalid_url: t("Invalid URL"),
  invalid_method: t("Invalid method"),
  invalid_service: t("Invalid service"),
  invalid_app: t("Invalid app metadata"),
  oversized_metadata: t("Oversized metadata"),
  unspecified: t("Unspecified"),
};

export function AssetOverviewPanel({
  overview,
  health,
  quality,
  tabs,
  companyName,
  unassigned,
  loading,
  onOpenType,
  onOpenCompany,
  onOpenUnassigned,
  onReviewQuality,
  onRefresh,
  onBackfillCollection,
}: {
  overview: AssetOverview | null;
  health?: AssetHealth | null;
  quality: AssetQualityReport | null;
  tabs: OverviewTab[];
  companyName?: string;
  unassigned: boolean;
  loading: boolean;
  onOpenType: (type: Asset["type"]) => void;
  onOpenCompany: (id: number, name: string) => void;
  onOpenUnassigned: () => void;
  onReviewQuality: () => void;
  onRefresh: () => void;
  onBackfillCollection: () => void;
}) {
  if (!overview) {
    return (
      <Card className="flex min-h-64 flex-1 items-center justify-center">
        <div className="flex flex-col items-center gap-2 text-muted-foreground text-sm">
          <RefreshCwIcon className={cn("size-5", loading && "animate-spin")} />
          {loading ? t("Loading…") : t("No data.")}
        </div>
      </Card>
    );
  }

  const byType = overview.by_type ?? {};
  const bySource = overview.by_source ?? {};
  const topCompanies = overview.top_companies ?? [];
  const total = overview.total ?? 0;
  const sourceRows = Object.entries(bySource).sort((a, b) => b[1] - a[1]);
  const maxCompany = Math.max(1, ...topCompanies.map((item) => item.count));
  const assignedPct = total > 0 ? Math.round(((overview.assigned ?? 0) / total) * 100) : 0;
  const serviceTotal = overview.service_total ?? 0;
  const screenshotReady = overview.screenshot_ready ?? 0;
  const screenshotPct = serviceTotal > 0 ? Math.round((screenshotReady / serviceTotal) * 100) : 0;
  const pct = (value: number, total: number) => (total > 0 ? Math.round((value / total) * 100) : 0);

  return (
    <div className="scrollbar-soft min-h-0 flex-1 space-y-3 overflow-y-auto pb-2">
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <MetricCard
          icon={BoxesIcon}
          tone="bg-sky-500/10 text-sky-600"
          label={t("Visible assets")}
          value={overview.total}
          detail={t("+{count} discovered in 7 days", { count: overview.new_last_7_days })}
        />
        <MetricCard
          icon={BuildingIcon}
          tone="bg-emerald-500/10 text-emerald-600"
          label={t("Company coverage")}
          value={`${assignedPct}%`}
          detail={t("{assigned} assigned across {companies} companies", {
            assigned: overview.assigned,
            companies: overview.companies,
          })}
        />
        <MetricCard
          icon={ActivityIcon}
          tone="bg-amber-500/10 text-amber-600"
          label={t("Unassigned")}
          value={overview.unassigned}
          detail={t("Review ownership and scope")}
          onClick={overview.unassigned > 0 ? onOpenUnassigned : undefined}
        />
        <MetricCard
          icon={ShieldAlertIcon}
          tone="bg-rose-500/10 text-rose-600"
          label={t("Data quality")}
          value={quality?.suspicious ?? 0}
          detail={t("Hidden suspicious records")}
          onClick={quality && quality.suspicious > 0 ? onReviewQuality : undefined}
        />
      </div>

      <div className="grid gap-3 xl:grid-cols-[1.35fr_1fr]">
        <div className="flex flex-col gap-3">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b px-4 py-3">
              <div className="flex items-center justify-between gap-3">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <BoxesIcon className="size-4 text-sky-500" />
                  {t("Asset surface")}
                </CardTitle>
                <span className="text-muted-foreground text-xs tabular-nums">
                  {t("{count} assets", { count: total })}
                </span>
              </div>
            </CardHeader>
            <CardContent className="space-y-1.5 p-3">
              {tabs.map((tab) => {
                const count = byType[tab.key] ?? 0;
                const pct = total > 0 ? Math.round((count / total) * 100) : 0;
                return (
                  <button
                    key={tab.key}
                    type="button"
                    onClick={() => onOpenType(tab.key)}
                    className="group flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left transition-colors hover:bg-muted/55"
                  >
                    <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-lg", tab.tone)}>
                      <tab.icon className="size-4" />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center justify-between gap-2">
                        <span className="font-medium text-xs">{tab.label}</span>
                        <span className="text-muted-foreground text-xs tabular-nums">
                          {count} · {pct}%
                        </span>
                      </span>
                      <span className="mt-1.5 block h-1.5 overflow-hidden rounded-full bg-muted">
                        <span
                          className={cn(
                            "block h-full rounded-full transition-[width]",
                            tab.tone.replace(/text-.*$/, ""),
                          )}
                          style={{ width: `${Math.max(count > 0 ? 2 : 0, pct)}%` }}
                        />
                      </span>
                    </span>
                    <ArrowRightIcon className="size-3.5 shrink-0 text-muted-foreground/50 transition-transform group-hover:translate-x-0.5 group-hover:text-foreground" />
                  </button>
                );
              })}
            </CardContent>
          </Card>

          <Card className="gap-0 py-0">
            <CardHeader className="border-b px-4 py-3">
              <div className="flex items-center justify-between gap-2">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <BuildingIcon className="size-4 text-emerald-500" />
                  {t("Top companies")}
                </CardTitle>
                {companyName && <Badge variant="outline">{companyName}</Badge>}
              </div>
            </CardHeader>
            <CardContent className="p-2">
              {topCompanies.length === 0 ? (
                <p className="py-8 text-center text-muted-foreground text-xs">
                  {unassigned ? t("Showing unassigned assets") : t("No company-owned assets yet.")}
                </p>
              ) : (
                topCompanies.map((item) => (
                  <button
                    key={item.company_id}
                    type="button"
                    onClick={() => onOpenCompany(item.company_id, item.name)}
                    className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left transition-colors hover:bg-muted/55"
                  >
                    <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-emerald-500/10 text-emerald-600">
                      <BuildingIcon className="size-3.5" />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center justify-between gap-2">
                        <span className="truncate font-medium text-xs">{item.name}</span>
                        <span className="text-muted-foreground text-xs tabular-nums">{item.count}</span>
                      </span>
                      <span className="mt-1 block h-1 overflow-hidden rounded-full bg-muted">
                        <span
                          className="block h-full rounded-full bg-emerald-500"
                          style={{ width: `${Math.max(3, Math.round((item.count / maxCompany) * 100))}%` }}
                        />
                      </span>
                    </span>
                  </button>
                ))
              )}
            </CardContent>
          </Card>

          <Card className="grow gap-0 py-0">
            <CardHeader className="border-b px-4 py-3">
              <div className="flex items-center justify-between gap-2">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <ShieldAlertIcon className="size-4 text-rose-500" />
                  {t("Quality queue")}
                </CardTitle>
                <Button variant="ghost" size="sm" className="h-7 px-2" onClick={onRefresh}>
                  <RefreshCwIcon className={cn("size-3.5", loading && "animate-spin")} />
                  {t("Refresh")}
                </Button>
              </div>
            </CardHeader>
            <CardContent className="flex flex-1 flex-col p-3">
              <div className="flex items-end justify-between gap-3">
                <div>
                  <div className="font-semibold text-2xl tabular-nums">{quality?.suspicious ?? 0}</div>
                  <div className="text-muted-foreground text-xs">{t("Suspicious assets hidden from the list")}</div>
                </div>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!quality || quality.suspicious === 0}
                  onClick={onReviewQuality}
                >
                  {t("Review")}
                  <ArrowRightIcon className="size-3.5" />
                </Button>
              </div>
              <div className="mt-3 space-y-1.5">
                {Object.entries(quality?.reasons ?? {})
                  .sort((a, b) => b[1] - a[1])
                  .slice(0, 4)
                  .map(([reason, count]) => (
                    <div key={reason} className="flex items-center justify-between gap-2 text-xs">
                      <span className="truncate text-muted-foreground">{QUALITY_LABEL[reason] ?? reason}</span>
                      <span className="font-medium tabular-nums">{count}</span>
                    </div>
                  ))}
                {(!quality || Object.keys(quality.reasons).length === 0) && (
                  <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-center text-muted-foreground text-xs">
                    {t("No quality issues detected.")}
                  </p>
                )}
              </div>
              <div className="mt-auto flex items-center gap-1.5 border-t pt-3 text-[11px] text-muted-foreground">
                <ClockIcon className="size-3.5" />
                {t("{count} assets not seen in 30 days", { count: overview.stale_last_30_days })}
              </div>
            </CardContent>
          </Card>
        </div>

        <div className="flex flex-col gap-3">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b px-4 py-3">
              <CardTitle className="flex items-center gap-2 text-sm">
                <DatabaseIcon className="size-4 text-amber-500" />
                {t("Source provenance")}
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-2.5 p-3">
              {sourceRows.length === 0 ? (
                <p className="py-5 text-center text-muted-foreground text-xs">{t("No source data.")}</p>
              ) : (
                sourceRows.map(([source, count]) => {
                  const kind = source as AssetSourceKind;
                  const pct = total > 0 ? Math.round((count / total) * 100) : 0;
                  return (
                    <div key={source} className="space-y-1.5">
                      <div className="flex items-center justify-between gap-2 text-xs">
                        <span className="font-medium">{SOURCE_LABEL[kind] ?? source}</span>
                        <span className="text-muted-foreground tabular-nums">
                          {count} · {pct}%
                        </span>
                      </div>
                      <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                        <div
                          className={cn("h-full rounded-full", SOURCE_BAR[kind] ?? "bg-muted-foreground/35")}
                          style={{ width: `${Math.max(3, pct)}%` }}
                        />
                      </div>
                    </div>
                  );
                })
              )}
            </CardContent>
          </Card>

          <Card className="grow gap-0 py-0">
            <CardHeader className="border-b px-4 py-3">
              <div className="flex items-center justify-between gap-2">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <CameraIcon className="size-4 text-sky-500" />
                  {t("Collection health")}
                </CardTitle>
                <Badge variant="outline" className="text-[10px]">
                  {t("Automatic")}
                </Badge>
              </div>
            </CardHeader>
            <CardContent className="flex flex-1 flex-col gap-3 p-3">
              <button
                type="button"
                onClick={() => onOpenType("service")}
                className="group w-full space-y-1.5 rounded-lg px-1 py-1 text-left transition-colors hover:bg-muted/40"
              >
                <span className="flex items-center justify-between gap-2 text-xs">
                  <span className="flex items-center gap-1.5 font-medium">
                    <CameraIcon className="size-3.5 text-muted-foreground" />
                    {t("Screenshot coverage")}
                  </span>
                  <span className="flex items-center gap-1 text-muted-foreground tabular-nums">
                    {serviceTotal > 0
                      ? t("{ready} of {total} services", { ready: screenshotReady, total: serviceTotal })
                      : t("No services yet")}
                    <ArrowRightIcon className="size-3 opacity-50 transition-transform group-hover:translate-x-0.5" />
                  </span>
                </span>
                <span className="block h-1.5 overflow-hidden rounded-full bg-muted">
                  <span
                    className="block h-full rounded-full bg-sky-500 transition-[width]"
                    style={{ width: `${Math.max(screenshotReady > 0 ? 3 : 0, screenshotPct)}%` }}
                  />
                </span>
              </button>
              <div className="flex items-center justify-between gap-2 border-t pt-3 text-xs">
                <span className="flex items-center gap-1.5 text-muted-foreground">
                  <ActivityIcon className="size-3.5" />
                  {t("HTTP enrichment failures")}
                </span>
                <Badge
                  variant="outline"
                  className={cn(
                    "text-[10px] tabular-nums",
                    (overview.http_failed ?? 0) > 0
                      ? "border-rose-500/30 text-rose-700 dark:text-rose-400"
                      : "text-muted-foreground",
                  )}
                >
                  {overview.http_failed ?? 0}
                </Badge>
              </div>
              <div className="flex items-center justify-between gap-2 text-xs">
                <span className="flex items-center gap-1.5 text-muted-foreground">
                  <ClockIcon className="size-3.5" />
                  {t("DNS completion pending")}
                </span>
                <Badge variant="outline" className="text-[10px] tabular-nums text-muted-foreground">
                  {overview.dns_pending ?? 0}
                </Badge>
              </div>
              {health && (
                <>
                  <div className="grid grid-cols-3 gap-2 border-t pt-3 text-center">
                    <HealthStat label={t("Status")} value={`${pct(health.status_covered, health.http_total)}%`} />
                    <HealthStat label={t("Title")} value={`${pct(health.title_covered, health.http_total)}%`} />
                    <HealthStat label={t("Icons")} value={`${pct(health.favicon_covered, health.http_total)}%`} />
                  </div>
                  <div className="flex items-center justify-between gap-2 text-xs">
                    <span className="flex items-center gap-1.5 text-muted-foreground">
                      <RefreshCwIcon className="size-3.5" />
                      {t("HTTP refresh queue")}
                    </span>
                    <span className="flex items-center gap-1.5 tabular-nums">
                      <Badge variant="outline" className="text-[10px]">
                        {t("{count} pending", { count: health.probe_pending })}
                      </Badge>
                      {(health.probe_backoff ?? 0) > 0 && (
                        <Badge variant="outline" className="text-[10px] text-muted-foreground">
                          {t("{count} backoff", { count: health.probe_backoff })}
                        </Badge>
                      )}
                    </span>
                  </div>
                  <div className="flex items-center justify-between gap-2 text-xs">
                    <span className="flex items-center gap-1.5 text-muted-foreground">
                      <CameraIcon className="size-3.5" />
                      {t("Screenshot queue")}
                    </span>
                    <span className="flex items-center gap-1.5 tabular-nums">
                      <Badge variant="outline" className="text-[10px]">
                        {t("{count} pending", { count: health.screenshot_pending })}
                      </Badge>
                      {(health.screenshot_skipped ?? 0) > 0 && (
                        <Badge variant="outline" className="text-[10px] text-muted-foreground">
                          {t("{count} skipped", { count: health.screenshot_skipped })}
                        </Badge>
                      )}
                    </span>
                  </div>
                  <div className="flex items-center justify-between gap-2 border-t pt-3 text-xs">
                    <span className="flex items-center gap-1.5 text-muted-foreground">
                      <DatabaseIcon className="size-3.5" />
                      {t("Screenshot storage")}
                    </span>
                    <span className="text-muted-foreground tabular-nums">
                      {t("{count} files · {size}", {
                        count: health.screenshot_artifacts,
                        size: formatBytes(health.screenshot_bytes),
                      })}
                    </span>
                  </div>
                  {((health.invalid_screenshot_refs ?? 0) > 0 || (health.stale_screenshot_jobs ?? 0) > 0) && (
                    <div className="rounded-lg border border-amber-500/25 bg-amber-500/[0.06] px-2.5 py-2 text-[11px] text-amber-700 dark:text-amber-400">
                      {t("Invalid screenshot refs")}: {health.invalid_screenshot_refs ?? 0} · {t("Stale jobs")}:{" "}
                      {health.stale_screenshot_jobs ?? 0}
                    </div>
                  )}
                  <div className="space-y-2 border-t pt-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="flex items-center gap-1.5 font-medium text-xs">
                        <DatabaseIcon className="size-3.5 text-muted-foreground" />
                        {t("Structured collection coverage")}
                      </span>
                      <span className="text-[11px] text-muted-foreground tabular-nums">
                        {t("{covered} of {total} assets", {
                          covered: health.structured_covered ?? 0,
                          total: health.structured_total ?? 0,
                        })}
                      </span>
                    </div>
                    <div className="grid grid-cols-2 gap-1.5">
                      <CoverageStat
                        label={t("HTTP detail")}
                        covered={health.http_detail_covered ?? 0}
                        total={health.http_detail_total ?? 0}
                      />
                      <CoverageStat label={t("DNS")} covered={health.dns_covered ?? 0} total={health.dns_total ?? 0} />
                      <CoverageStat
                        label={t("Certificates")}
                        covered={health.certificate_covered ?? 0}
                        total={health.certificate_total ?? 0}
                      />
                      <CoverageStat
                        label={t("Services")}
                        covered={health.service_covered ?? 0}
                        total={health.service_total ?? 0}
                      />
                      <CoverageStat
                        label={t("Identity")}
                        covered={health.identity_covered ?? 0}
                        total={health.identity_total ?? 0}
                      />
                      <CoverageStat
                        label={t("Relationships")}
                        covered={health.relationship_covered ?? 0}
                        total={health.relationship_total ?? 0}
                      />
                    </div>
                  </div>
                </>
              )}
              <Button
                variant="outline"
                size="sm"
                className="mt-auto w-full justify-between border-dashed"
                onClick={onBackfillCollection}
              >
                <span className="flex items-center gap-1.5">
                  <RefreshCwIcon className="size-3.5" />
                  {t("Backfill structured collection")}
                </span>
                <ArrowRightIcon className="size-3.5 opacity-50" />
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}

function MetricCard({
  icon: Icon,
  tone,
  label,
  value,
  detail,
  onClick,
}: {
  icon: LucideIcon;
  tone: string;
  label: string;
  value: string | number;
  detail: string;
  onClick?: () => void;
}) {
  const content = (
    <>
      <span className={cn("flex size-9 shrink-0 items-center justify-center rounded-xl", tone)}>
        <Icon className="size-4" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block text-muted-foreground text-xs">{label}</span>
        <span className="mt-0.5 block font-semibold text-2xl tabular-nums leading-none">{value}</span>
        <span className="mt-1.5 block truncate text-[11px] text-muted-foreground">{detail}</span>
      </span>
      {onClick && <ArrowRightIcon className="size-3.5 self-start text-muted-foreground/50" />}
    </>
  );
  if (onClick) {
    return (
      <button
        type="button"
        onClick={onClick}
        className="flex min-h-28 items-start gap-3 rounded-xl border bg-card p-3 text-left transition-colors hover:border-foreground/20 hover:bg-muted/25"
      >
        {content}
      </button>
    );
  }
  return <div className="flex min-h-28 items-start gap-3 rounded-xl border bg-card p-3">{content}</div>;
}

function HealthStat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border bg-muted/15 px-2 py-1.5">
      <div className="font-semibold text-sm tabular-nums">{value}</div>
      <div className="text-[10px] text-muted-foreground">{label}</div>
    </div>
  );
}

function CoverageStat({ label, covered, total }: { label: string; covered: number; total: number }) {
  const percent = total > 0 ? Math.round((covered / total) * 100) : 0;
  return (
    <div className="rounded-lg border bg-muted/15 px-2 py-1.5">
      <div className="flex items-center justify-between gap-1 text-[10px] text-muted-foreground">
        <span className="truncate">{label}</span>
        <span className="tabular-nums">
          {covered}/{total}
        </span>
      </div>
      <div className="mt-1 h-1 overflow-hidden rounded-full bg-muted">
        <div
          className="h-full rounded-full bg-emerald-500 transition-[width]"
          style={{ width: `${Math.max(covered > 0 ? 3 : 0, percent)}%` }}
        />
      </div>
    </div>
  );
}
