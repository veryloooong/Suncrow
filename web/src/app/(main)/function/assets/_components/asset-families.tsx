"use client";

import * as React from "react";

import {
  ArrowRightIcon,
  BoxesIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  GlobeIcon,
  LinkIcon,
  NetworkIcon,
  RefreshCwIcon,
  ServerIcon,
  WaypointsIcon,
} from "lucide-react";

import { AssetDslSearch } from "@/components/asset-dsl-search";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import type { Asset, AssetFamilyDetail, AssetFamilySummary, AssetSourceKind, NewAssetType } from "@/lib/types";
import { cn } from "@/lib/utils";

const PAGE_SIZE = 25;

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

const SOURCE_TONE: Record<AssetSourceKind, string> = {
  manual: "border-emerald-500/25 bg-emerald-500/8 text-emerald-700 dark:text-emerald-400",
  scan: "border-sky-500/25 bg-sky-500/8 text-sky-700 dark:text-sky-400",
  agent: "border-violet-500/25 bg-violet-500/8 text-violet-700 dark:text-violet-400",
  fofa: "border-amber-500/25 bg-amber-500/8 text-amber-700 dark:text-amber-400",
  scopesentry: "border-blue-500/25 bg-blue-500/8 text-blue-700 dark:text-blue-400",
  ct: "border-cyan-500/25 bg-cyan-500/8 text-cyan-700 dark:text-cyan-400",
  passive_dns: "border-indigo-500/25 bg-indigo-500/8 text-indigo-700 dark:text-indigo-400",
  import: "border-slate-500/25 bg-slate-500/8 text-slate-700 dark:text-slate-300",
  system: "border-teal-500/25 bg-teal-500/8 text-teal-700 dark:text-teal-400",
  legacy: "border-border bg-muted/40 text-muted-foreground",
};

const TYPE_META: Record<string, { label: string; icon: typeof GlobeIcon; tone: string; bar: string }> = {
  root_domain: {
    label: t("Root domains"),
    icon: GlobeIcon,
    tone: "bg-emerald-500/12 text-emerald-600",
    bar: "bg-emerald-500",
  },
  subdomain: {
    label: t("Subdomains"),
    icon: GlobeIcon,
    tone: "bg-violet-500/12 text-violet-600",
    bar: "bg-violet-500",
  },
  service: {
    label: t("Services"),
    icon: ServerIcon,
    tone: "bg-blue-500/12 text-blue-600",
    bar: "bg-blue-500",
  },
  endpoint: {
    label: t("Endpoints"),
    icon: LinkIcon,
    tone: "bg-rose-500/12 text-rose-600",
    bar: "bg-rose-500",
  },
  ip: {
    label: t("Related IPs"),
    icon: NetworkIcon,
    tone: "bg-sky-500/12 text-sky-600",
    bar: "bg-sky-500",
  },
};

function sourceLabel(kind: string): string {
  return SOURCE_LABEL[kind as AssetSourceKind] ?? kind ?? t("Unknown source");
}

function sourceTone(kind: string): string {
  return SOURCE_TONE[kind as AssetSourceKind] ?? "border-border bg-muted/40 text-muted-foreground";
}

function familyTotal(family: AssetFamilySummary): number {
  return family.root_domain_count + family.subdomain_count + family.service_count + family.endpoint_count;
}

function CompositionBar({ family }: { family: AssetFamilySummary }) {
  const total = familyTotal(family);
  const segments = [
    { key: "root_domain", count: family.root_domain_count, bar: TYPE_META.root_domain.bar },
    { key: "subdomain", count: family.subdomain_count, bar: TYPE_META.subdomain.bar },
    { key: "service", count: family.service_count, bar: TYPE_META.service.bar },
    { key: "endpoint", count: family.endpoint_count, bar: TYPE_META.endpoint.bar },
  ];
  return (
    <span className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted">
      {total > 0 &&
        segments
          .filter((segment) => segment.count > 0)
          .map((segment) => (
            <span
              key={segment.key}
              className={segment.bar}
              style={{ width: `${(segment.count / total) * 100}%` }}
              title={`${TYPE_META[segment.key].label}: ${segment.count}`}
            />
          ))}
    </span>
  );
}

function SourceChips({ sources, max = 3 }: { sources: string[]; max?: number }) {
  const shown = sources.slice(0, max);
  const rest = sources.length - shown.length;
  if (sources.length === 0) {
    return <span className="text-muted-foreground text-xs">—</span>;
  }
  return (
    <span className="flex flex-wrap items-center gap-1">
      {shown.map((source) => (
        <Badge key={source} variant="outline" className={cn("border-transparent text-[9px]", sourceTone(source))}>
          {sourceLabel(source)}
        </Badge>
      ))}
      {rest > 0 && (
        <Badge variant="outline" className="border-border text-[9px] text-muted-foreground">
          +{rest}
        </Badge>
      )}
    </span>
  );
}

function assetTitle(asset: Asset): string {
  let value = "";
  switch (asset.type) {
    case "root_domain":
    case "subdomain":
      value = nonEmpty(asset.domain, asset.root_domain);
      break;
    case "ip":
      value = nonEmpty(asset.ip);
      break;
    case "endpoint":
      value = nonEmpty(asset.url, asset.domain);
      break;
    case "service":
      value = nonEmpty(asset.url, asset.domain, asset.ip);
      break;
    default:
      value = nonEmpty(asset.app_name, asset.domain);
      break;
  }
  return value ? value : `#${asset.id}`;
}

function assetSubtitle(asset: Asset): string {
  if (asset.type === "ip") {
    return nonEmpty(asset.c_segment);
  }
  if (asset.type === "service") {
    return [asset.domain, asset.ip, asset.port].filter(Boolean).join(" · ");
  }
  if (asset.type === "endpoint") {
    return [asset.method, asset.domain, asset.ip].filter(Boolean).join(" · ");
  }
  if (asset.type === "subdomain") {
    return [asset.record_type, asset.root_domain].filter(Boolean).join(" · ");
  }
  return nonEmpty(asset.icp);
}

function familyKeyOf(asset: Asset): string {
  return nonEmpty(asset.root_domain, asset.domain).trim();
}

function nonEmpty(...values: Array<string | undefined>): string {
  return values.find((value) => value?.trim()) ?? "";
}

export function AssetFamiliesPanel({
  companyId,
  unassigned,
  onOpenAsset,
  onOpenType,
}: {
  companyId: number | null;
  unassigned: boolean;
  onOpenAsset: (asset: Asset) => void;
  onOpenType: (type: NewAssetType, query?: string) => void;
}) {
  const [query, setQuery] = React.useState("");
  const [search, setSearch] = React.useState("");
  const [page, setPage] = React.useState(0);
  const [families, setFamilies] = React.useState<AssetFamilySummary[]>([]);
  const [total, setTotal] = React.useState(0);
  const [loading, setLoading] = React.useState(true);
  const [reloadKey, setReloadKey] = React.useState(0);
  const [selected, setSelected] = React.useState<AssetFamilySummary | null>(null);
  const [detail, setDetail] = React.useState<AssetFamilyDetail | null>(null);
  const [detailLoading, setDetailLoading] = React.useState(false);
  const [detailError, setDetailError] = React.useState("");
  const requestRef = React.useRef(0);

  React.useEffect(() => {
    const timer = window.setTimeout(() => setSearch(query.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [query]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a scope or search change resets paging.
  React.useEffect(() => setPage(0), [search, companyId, unassigned]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: reloadKey is an explicit manual-refresh trigger.
  React.useEffect(() => {
    const request = ++requestRef.current;
    setLoading(true);
    api
      .assetFamilies(search, PAGE_SIZE, page * PAGE_SIZE, companyId, unassigned)
      .then((result) => {
        if (requestRef.current !== request) return;
        setFamilies(result.families);
        setTotal(result.total);
      })
      .catch(() => {
        if (requestRef.current !== request) return;
        setFamilies([]);
        setTotal(0);
      })
      .finally(() => {
        if (requestRef.current === request) setLoading(false);
      });
    return () => {
      if (requestRef.current === request) requestRef.current++;
    };
  }, [search, page, companyId, unassigned, reloadKey]);

  React.useEffect(() => {
    if (!selected) {
      setDetail(null);
      setDetailError("");
      return;
    }
    let cancelled = false;
    setDetail(null);
    setDetailError("");
    setDetailLoading(true);
    api
      .assetFamily(selected.root_domain, companyId, 20, unassigned)
      .then((result) => {
        if (!cancelled) setDetail(result);
      })
      .catch((error) => {
        if (!cancelled) setDetailError(String((error as Error)?.message ?? error));
      })
      .finally(() => {
        if (!cancelled) setDetailLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [selected, companyId, unassigned]);

  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const allSources = React.useMemo(() => {
    const counts = new Map<string, number>();
    for (const family of families) {
      for (const source of family.sources) counts.set(source, (counts.get(source) ?? 0) + 1);
    }
    return [...counts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5);
  }, [families]);

  const openAsset = (asset: Asset) => {
    setSelected(null);
    onOpenAsset(asset);
  };

  const jumpTo = (type: NewAssetType, value?: string) => {
    setSelected(null);
    if (type === "ip") {
      onOpenType("ip", value ? `ip=="${value}"` : undefined);
      return;
    }
    const key = selected?.root_domain ?? "";
    if (type === "root_domain") onOpenType("root_domain", `domain=="${key}"`);
    else onOpenType(type, `root_domain=="${key}"`);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="w-full min-w-0 max-w-2xl">
          <AssetDslSearch
            query={query}
            onChange={setQuery}
            loading={loading}
            error=""
            placeholder={t("Search asset families…")}
            dsl={false}
            showStatus={false}
          />
        </div>
        <div className="flex items-center gap-1.5 text-muted-foreground text-xs">
          <BoxesIcon className="size-4" />
          <span className="tabular-nums">{t("{count} asset families", { count: total })}</span>
        </div>
        {allSources.length > 0 && (
          <div className="ml-auto flex flex-wrap items-center gap-1" title={t("Sources on this page")}>
            {allSources.map(([source, count]) => (
              <Badge
                key={source}
                variant="outline"
                className={cn("gap-1 border-transparent text-[10px]", sourceTone(source))}
              >
                {sourceLabel(source)}
                <span className="tabular-nums opacity-70">{count}</span>
              </Badge>
            ))}
          </div>
        )}
        <Button
          variant="outline"
          size="icon"
          className={cn("size-9", allSources.length === 0 && "ml-auto")}
          disabled={loading}
          onClick={() => setReloadKey((value) => value + 1)}
          aria-label={t("Refresh")}
        >
          <RefreshCwIcon className={cn("size-4", loading && "animate-spin")} />
        </Button>
      </div>

      <Card className="flex min-h-0 flex-1 flex-col overflow-hidden py-0">
        <div className="scrollbar-soft min-h-0 flex-1 overflow-auto [&>[data-slot=table-container]]:overflow-visible">
          <Table className="min-w-[980px] table-fixed">
            <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-20 [&_th]:bg-card">
              <TableRow className="hover:bg-transparent">
                <TableHead className="w-[30%]">{t("Family")}</TableHead>
                <TableHead className="w-[30%]">{t("Composition")}</TableHead>
                <TableHead className="w-56">{t("Sources")}</TableHead>
                <TableHead className="w-24 text-right">{t("Assets")}</TableHead>
                <TableHead
                  className="w-24 text-right"
                  title={t("IPs are shared nodes and are not included in the asset total.")}
                >
                  {t("Related IPs")}
                </TableHead>
                <TableHead className="w-32">{t("Last seen")}</TableHead>
                <TableHead className="w-10" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {families.length > 0 ? (
                families.map((family) => {
                  const totalInFamily = familyTotal(family);
                  return (
                    <TableRow
                      key={family.root_domain}
                      tabIndex={0}
                      className="group h-16 cursor-pointer"
                      onClick={() => setSelected(family)}
                      onKeyDown={(event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          setSelected(family);
                        }
                      }}
                    >
                      <TableCell className="min-w-0">
                        <div className="flex min-w-0 items-center gap-2.5">
                          <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-emerald-500/12 text-emerald-600">
                            <WaypointsIcon className="size-4" />
                          </span>
                          <div className="min-w-0">
                            <div className="truncate font-medium font-mono text-xs" title={family.root_domain}>
                              {family.root_domain}
                            </div>
                            <div className="mt-1 flex items-center gap-1.5">
                              <span className="text-[10px] text-muted-foreground">{t("Root domain")}</span>
                              {family.root_domain_count > 0 && (
                                <Badge variant="secondary" className="h-4 px-1 text-[9px]">
                                  {t("Root")}
                                </Badge>
                              )}
                            </div>
                          </div>
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="space-y-1.5">
                          <CompositionBar family={family} />
                          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[10px] text-muted-foreground tabular-nums">
                            <span className="inline-flex items-center gap-1">
                              <span className={cn("size-1.5 rounded-full", TYPE_META.subdomain.bar)} />
                              {t("Subdomains")} {family.subdomain_count}
                            </span>
                            <span className="inline-flex items-center gap-1">
                              <span className={cn("size-1.5 rounded-full", TYPE_META.service.bar)} />
                              {t("Services")} {family.service_count}
                            </span>
                            <span className="inline-flex items-center gap-1">
                              <span className={cn("size-1.5 rounded-full", TYPE_META.endpoint.bar)} />
                              {t("Endpoints")} {family.endpoint_count}
                            </span>
                          </div>
                        </div>
                      </TableCell>
                      <TableCell>
                        <SourceChips sources={family.sources} />
                      </TableCell>
                      <TableCell className="text-right font-medium text-xs tabular-nums">{totalInFamily}</TableCell>
                      <TableCell className="text-right font-medium text-sky-600 text-xs tabular-nums dark:text-sky-400">
                        {family.ip_count}
                      </TableCell>
                      <TableCell className="text-muted-foreground text-xs">
                        {family.last_seen ? formatShortDateTime(family.last_seen) : "—"}
                      </TableCell>
                      <TableCell>
                        <ArrowRightIcon className="size-4 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
                      </TableCell>
                    </TableRow>
                  );
                })
              ) : (
                <TableRow className="hover:bg-transparent">
                  <TableCell colSpan={7} className="py-20 text-center">
                    <div className="flex flex-col items-center gap-2 text-muted-foreground">
                      {loading ? (
                        <RefreshCwIcon className="size-5 animate-spin" />
                      ) : (
                        <span className="flex size-10 items-center justify-center rounded-full bg-muted">
                          <BoxesIcon className="size-4" />
                        </span>
                      )}
                      <span className="text-sm">{loading ? t("Loading…") : t("No asset families")}</span>
                      {!loading && (
                        <span className="max-w-sm text-[11px]">
                          {t("Families appear once root domains or subdomains are discovered.")}
                        </span>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </div>
        {total > 0 && (
          <div className="flex shrink-0 items-center gap-2 border-t px-3 py-1.5 text-muted-foreground text-xs">
            <span className="tabular-nums">
              {page * PAGE_SIZE + 1}–{Math.min((page + 1) * PAGE_SIZE, total)} / {total}
            </span>
            <div className="ml-auto flex items-center gap-2">
              <Button
                variant="outline"
                size="icon"
                className="size-7"
                disabled={page <= 0 || loading}
                onClick={() => setPage((value) => Math.max(0, value - 1))}
              >
                <ChevronLeftIcon />
              </Button>
              <span className="tabular-nums">
                {page + 1} / {pageCount}
              </span>
              <Button
                variant="outline"
                size="icon"
                className="size-7"
                disabled={page + 1 >= pageCount || loading}
                onClick={() => setPage((value) => Math.min(pageCount - 1, value + 1))}
              >
                <ChevronRightIcon />
              </Button>
            </div>
          </div>
        )}
      </Card>

      <Sheet open={Boolean(selected)} onOpenChange={(open) => !open && setSelected(null)}>
        <SheetContent className="w-full! max-w-none! gap-0 overflow-hidden p-0 sm:w-[920px]! sm:max-w-[920px]!">
          <SheetHeader className="shrink-0 border-b bg-gradient-to-b from-muted/30 to-background px-5 pt-5 pb-4">
            <div className="flex items-start gap-3 pr-10">
              <span className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-emerald-500/12 text-emerald-600 ring-1 ring-emerald-500/20">
                <WaypointsIcon className="size-5" />
              </span>
              <div className="min-w-0 flex-1">
                <SheetTitle className="truncate font-mono text-[17px] leading-6">
                  {selected?.root_domain ?? ""}
                </SheetTitle>
                <SheetDescription className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px]">
                  <span>{t("Asset family")}</span>
                  <span className="text-muted-foreground/40">·</span>
                  <span className="tabular-nums">
                    {t("{count} assets", { count: detail?.total ?? (selected ? familyTotal(selected) : 0) })}
                  </span>
                  <span className="text-muted-foreground/40">·</span>
                  <span className="tabular-nums">
                    {t("{count} related IPs", { count: detail?.ip_count ?? selected?.ip_count ?? 0 })}
                  </span>
                  {nonEmpty(detail?.last_seen, selected?.last_seen) && (
                    <>
                      <span className="text-muted-foreground/40">·</span>
                      <span>{formatShortDateTime(nonEmpty(detail?.last_seen, selected?.last_seen))}</span>
                    </>
                  )}
                </SheetDescription>
              </div>
            </div>
          </SheetHeader>
          <div className="scrollbar-soft flex-1 overflow-y-auto px-5 py-4">
            {detailLoading && (
              <div className="flex h-48 items-center justify-center gap-2 text-muted-foreground text-sm">
                <RefreshCwIcon className="size-4 animate-spin" />
                {t("Loading…")}
              </div>
            )}
            {!detailLoading && detailError && (
              <div className="rounded-xl border border-destructive/25 bg-destructive/[0.04] p-4 text-destructive text-sm">
                {detailError}
              </div>
            )}
            {!detailLoading && !detailError && detail && (
              <FamilyDetailBody detail={detail} onOpenAsset={openAsset} onJump={jumpTo} />
            )}
          </div>
        </SheetContent>
      </Sheet>
    </div>
  );
}

export function FamilyDetailBody({
  detail,
  onOpenAsset,
  onJump,
}: {
  detail: AssetFamilyDetail;
  onOpenAsset: (asset: Asset) => void;
  onJump: (type: NewAssetType, value?: string) => void;
}) {
  const byType = React.useMemo(() => {
    const grouped = new Map<string, Asset[]>();
    for (const asset of detail.assets) {
      const list = grouped.get(asset.type) ?? [];
      list.push(asset);
      grouped.set(asset.type, list);
    }
    return grouped;
  }, [detail.assets]);

  const rootAsset = byType.get("root_domain")?.[0];
  const counts = detail.counts;
  const stats = [
    { type: "subdomain" as const, value: counts.subdomain },
    { type: "service" as const, value: counts.service },
    { type: "endpoint" as const, value: counts.endpoint },
    { type: "ip" as const, value: detail.ip_count },
  ];

  return (
    <div className="space-y-5">
      <section className="flex items-center gap-3 rounded-xl border bg-muted/15 p-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-emerald-500/12 text-emerald-600">
          <GlobeIcon className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <p className="text-[10px] text-muted-foreground uppercase tracking-wide">{t("Root domain")}</p>
          <p className="truncate font-medium font-mono text-sm">{detail.root_domain}</p>
        </div>
        {rootAsset ? (
          <Button variant="outline" size="sm" onClick={() => onOpenAsset(rootAsset)}>
            {t("Open asset")}
          </Button>
        ) : (
          <Button variant="outline" size="sm" onClick={() => onJump("root_domain")}>
            {t("View in Root domains")}
          </Button>
        )}
      </section>

      <section>
        <div className="mb-2 flex items-center justify-between gap-2">
          <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{t("Composition")}</h3>
          <span className="text-[10px] text-muted-foreground">
            {t("Counts are exact; lists show the most recent {count} per type.", { count: 20 })}
          </span>
        </div>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {stats.map((stat) => {
            const meta = TYPE_META[stat.type];
            const Icon = meta.icon;
            return (
              <button
                key={stat.type}
                type="button"
                disabled={stat.value === 0 || stat.type === "ip"}
                onClick={() => stat.type !== "ip" && onJump(stat.type)}
                className={cn(
                  "group rounded-xl border bg-background p-3 text-left transition-colors",
                  stat.type !== "ip" && stat.value > 0
                    ? "hover:border-primary/30 hover:bg-primary/[0.035]"
                    : "cursor-default opacity-80",
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className={cn("flex size-8 items-center justify-center rounded-lg", meta.tone)}>
                    <Icon className="size-4" />
                  </span>
                  <span className="font-semibold text-xl tabular-nums">{stat.value}</span>
                </div>
                <div className="mt-2 flex items-center justify-between gap-1">
                  <span className="text-[11px] text-muted-foreground">{meta.label}</span>
                  {stat.type !== "ip" && stat.value > 0 && (
                    <ArrowRightIcon className="size-3 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
                  )}
                </div>
              </button>
            );
          })}
        </div>
      </section>

      <section>
        <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">{t("Source mix")}</h3>
        {detail.sources.length > 0 ? (
          <div className="flex flex-wrap gap-2">
            {detail.sources.map((source) => (
              <div
                key={source.source_kind}
                className={cn(
                  "flex items-center gap-2 rounded-lg border px-2.5 py-1.5",
                  sourceTone(source.source_kind),
                )}
              >
                <span className="font-medium text-[11px]">{sourceLabel(source.source_kind)}</span>
                <span className="text-[10px] tabular-nums opacity-80">
                  {t("{count} assets", { count: source.asset_count })}
                </span>
                <span className="text-[10px] tabular-nums opacity-60">
                  {t("{count} observations", { count: source.observation_count })}
                </span>
              </div>
            ))}
          </div>
        ) : (
          <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-muted-foreground text-xs">
            {t("No provenance has been recorded for this family yet.")}
          </p>
        )}
      </section>

      <section>
        <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
          {t("Related assets")}
        </h3>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {(["subdomain", "service", "endpoint", "ip"] as const).map((type) => (
            <FamilyColumn
              key={type}
              type={type}
              count={type === "ip" ? detail.ip_count : (counts[type] ?? 0)}
              assets={byType.get(type) ?? []}
              onOpenAsset={onOpenAsset}
              onViewAll={() => type !== "ip" && onJump(type)}
            />
          ))}
        </div>
      </section>
    </div>
  );
}

function FamilyColumn({
  type,
  count,
  assets,
  onOpenAsset,
  onViewAll,
}: {
  type: NewAssetType;
  count: number;
  assets: Asset[];
  onOpenAsset: (asset: Asset) => void;
  onViewAll: () => void;
}) {
  const meta = TYPE_META[type] ?? TYPE_META.subdomain;
  const Icon = meta.icon;
  return (
    <div className="flex min-h-40 flex-col rounded-xl border bg-background">
      <div className="flex items-center gap-2 border-b px-2.5 py-2">
        <span className={cn("flex size-6 items-center justify-center rounded-md", meta.tone)}>
          <Icon className="size-3.5" />
        </span>
        <span className="font-medium text-[11px]">{meta.label}</span>
        <Badge variant="secondary" className="ml-auto h-5 px-1.5 text-[9px] tabular-nums">
          {count}
        </Badge>
      </div>
      <div className="flex-1 space-y-1 p-1.5">
        {assets.length > 0 ? (
          assets.slice(0, 6).map((asset) => (
            <button
              key={asset.id}
              type="button"
              onClick={() => onOpenAsset(asset)}
              className="block w-full min-w-0 rounded-md px-1.5 py-1 text-left transition-colors hover:bg-muted/60"
            >
              <span className="block truncate font-mono text-[10px]" title={assetTitle(asset)}>
                {assetTitle(asset)}
              </span>
              {assetSubtitle(asset) && (
                <span className="mt-0.5 block truncate text-[9px] text-muted-foreground">{assetSubtitle(asset)}</span>
              )}
            </button>
          ))
        ) : (
          <p className="px-1.5 py-3 text-[10px] text-muted-foreground">{t("No data.")}</p>
        )}
      </div>
      {type !== "ip" && count > assets.length && (
        <button
          type="button"
          onClick={onViewAll}
          className="flex items-center justify-center gap-1 border-t px-2 py-1.5 text-[10px] text-muted-foreground transition-colors hover:text-foreground"
        >
          {t("View all {count}", { count })}
          <ArrowRightIcon className="size-3" />
        </button>
      )}
    </div>
  );
}

export function familyKey(asset: Asset): string {
  return familyKeyOf(asset);
}
