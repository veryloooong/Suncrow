"use client";

import * as React from "react";

import Link from "next/link";

import {
  ArrowUpRightIcon,
  BuildingIcon,
  CloudIcon,
  DatabaseIcon,
  FolderSync,
  GlobeIcon,
  LinkIcon,
  NetworkIcon,
  PlugZapIcon,
  ServerIcon,
  Settings2Icon,
  SmartphoneIcon,
  TriangleAlertIcon,
} from "lucide-react";
import { toast } from "sonner";

import { BackLink } from "@/components/back-link";
import { CompanyAvatar } from "@/components/company-avatar";
import { RefreshButton } from "@/components/refresh-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import { updateQuery } from "@/lib/navigation";
import type {
  AssetPlane,
  AssetPlaneCapabilityState,
  AssetPlaneItem,
  AssetPlaneKind,
  AssetPlaneNetworkScope,
  AssetPlaneOverview,
  Company,
  ScanJob,
  ScopeRow,
} from "@/lib/types";
import { cn } from "@/lib/utils";

import { planeText } from "../../assets/_components/asset-plane-i18n";
import {
  buildPlaneSummaryCards,
  capabilityLabel,
  capabilityRollup,
  capabilityStateMeta,
  isCapabilityConfigured,
  isCapabilitySettled,
  type PlaneSummaryCard,
  planeHealthSummary,
  planeTypes,
  statusTone,
} from "../../assets/_components/asset-plane-shared";
import { AssetPlaneSourcesManager } from "../../assets/_components/asset-plane-sources-manager";
import { AssetPlaneSwitch } from "../../assets/_components/asset-plane-switch";

const PLANE_VALUES = ["external", "intranet", "cloud"] as const;
const ASSET_TYPES = ["root_domain", "ip", "subdomain", "app", "service", "endpoint"] as const;

const ASSET_TYPE_ICONS = {
  root_domain: GlobeIcon,
  ip: NetworkIcon,
  subdomain: GlobeIcon,
  app: SmartphoneIcon,
  service: ServerIcon,
  endpoint: LinkIcon,
} as const;

const TYPE_HINTS: Record<string, string> = {
  host: planeText("服务器、工作站、工作组与独立主机", "Servers, workstations, workgroups and standalone hosts"),
  ad_domain: planeText("AD 域、林边界与认证服务线索", "AD domains, forest boundaries and auth service clues"),
  identity: planeText("AD 身份与本地用户、组、服务账号", "AD identities plus local users, groups and service accounts"),
  service: planeText("端口、协议、共享与数据库等服务", "Ports, protocols, shares and database services"),
  app: planeText("内部 Web 与业务应用入口", "Internal web and business application entry points"),
  endpoint: planeText("内部应用 API 与端点", "Internal application APIs and endpoints"),
  aad_tenant: planeText("已接入的 Entra ID 云目录租户", "Connected Microsoft Entra ID tenants"),
  identity_principal: planeText("用户、组与托管身份", "Users, groups and managed identities"),
  app_sp: planeText("企业应用、应用注册与服务主体", "Enterprise apps, app registrations and service principals"),
  device: planeText("Entra 加入、注册与混合加入设备", "Entra joined, registered and hybrid devices"),
};

const SOURCE_STATUS_LABELS: Record<string, string> = {
  configured_not_synced: planeText("已配置 · 待同步", "Configured, not synced"),
  syncing: planeText("同步中", "Syncing"),
  ready: planeText("正常", "Ready"),
  stale: planeText("已过期", "Stale"),
  error: planeText("异常", "Error"),
  disabled: planeText("已停用", "Disabled"),
};

type PlaneErrors = Record<AssetPlaneKind, string | null>;

function sourceStatusLabel(status: string): string {
  return SOURCE_STATUS_LABELS[status] ?? status;
}

function typeSourceState(
  plane: AssetPlaneKind,
  type: string,
  overview: AssetPlaneOverview | null,
): AssetPlaneCapabilityState {
  const capabilities = overview?.capabilities ?? [];
  if (plane === "cloud") return capabilityRollup(capabilities, ["entra_directory"]);
  if (type === "service" || type === "app" || type === "endpoint") {
    return capabilityRollup(capabilities, ["internal_scan"]);
  }
  return capabilityRollup(capabilities, ["internal_scan", "ad_directory"]);
}

function planeCountLabel(overview: AssetPlaneOverview | null, loading: boolean): string {
  if (!overview) return loading ? "…" : "—";
  const keys = overview.plane === "intranet" ? ["internal_scan", "ad_directory"] : ["entra_directory"];
  const state = capabilityRollup(overview.capabilities, keys);
  const total = overview.counts.total ?? 0;
  if (state === "not_configured" || state === "disabled" || state === "unsupported") {
    return capabilityStateMeta(state).label;
  }
  if (!isCapabilitySettled(state) && total === 0) return capabilityStateMeta(state).label;
  return String(total);
}

export default function CompanyDetailPage() {
  const [urlId] = useQueryState("id", "");
  const id = Number(urlId);
  const [urlPlane] = useQueryState("plane", "external", PLANE_VALUES);
  const plane = urlPlane as AssetPlane;

  const [company, setCompany] = React.useState<Company | null>(null);
  const [scope, setScope] = React.useState<ScopeRow[]>([]);
  const [counts, setCounts] = React.useState<Record<string, number>>({});
  const [jobs, setJobs] = React.useState<ScanJob[]>([]);
  const [intranet, setIntranet] = React.useState<AssetPlaneOverview | null>(null);
  const [cloud, setCloud] = React.useState<AssetPlaneOverview | null>(null);
  const [tenants, setTenants] = React.useState<AssetPlaneItem[]>([]);
  const [tenantError, setTenantError] = React.useState<string | null>(null);
  const [planeErrors, setPlaneErrors] = React.useState<PlaneErrors>({ intranet: null, cloud: null });
  const [sourcesManagerOpen, setSourcesManagerOpen] = React.useState(false);
  const [loading, setLoading] = React.useState(true);
  const requestSeq = React.useRef(0);

  const load = React.useCallback(async () => {
    if (!Number.isInteger(id) || id <= 0) {
      setLoading(false);
      return;
    }
    const seq = ++requestSeq.current;
    setLoading(true);
    const ownerScope = `company:${id}`;
    const results = await Promise.allSettled([
      api.company(id),
      api.assetCounts("", id),
      api.scanJobs({ company_id: id, limit: 8 }),
      api.assetPlaneOverview("intranet", ownerScope),
      api.assetPlaneOverview("cloud", ownerScope),
      api.assetPlaneItems("cloud", {
        ownerScope,
        type: "aad_tenant",
        limit: 6,
        facets: false,
      }),
    ]);
    if (seq !== requestSeq.current) return;

    const [companyRes, countsRes, jobsRes, intranetRes, cloudRes, tenantsRes] = results;
    if (companyRes.status === "fulfilled") {
      setCompany(companyRes.value.company);
      setScope(companyRes.value.scope ?? []);
    } else {
      setCompany(null);
      toast.error(
        t("Failed to load company: {error}", {
          error: String((companyRes.reason as Error)?.message ?? companyRes.reason),
        }),
      );
    }

    const nextErrors: PlaneErrors = { intranet: null, cloud: null };
    if (countsRes.status === "fulfilled") setCounts(countsRes.value ?? {});
    if (jobsRes.status === "fulfilled") setJobs(jobsRes.value.jobs ?? []);

    if (intranetRes.status === "fulfilled") {
      setIntranet(intranetRes.value);
    } else {
      setIntranet(null);
      nextErrors.intranet = String((intranetRes.reason as Error)?.message ?? intranetRes.reason);
    }

    if (cloudRes.status === "fulfilled") {
      setCloud(cloudRes.value);
    } else {
      setCloud(null);
      nextErrors.cloud = String((cloudRes.reason as Error)?.message ?? cloudRes.reason);
    }

    if (tenantsRes.status === "fulfilled") {
      setTenants(tenantsRes.value.items ?? []);
      setTenantError(null);
    } else {
      setTenants([]);
      setTenantError(String((tenantsRes.reason as Error)?.message ?? tenantsRes.reason));
    }
    setPlaneErrors(nextErrors);
    setLoading(false);
  }, [id]);

  React.useEffect(() => {
    setCompany(null);
    setScope([]);
    setCounts({});
    setJobs([]);
    setIntranet(null);
    setCloud(null);
    setTenants([]);
    setTenantError(null);
    setPlaneErrors({ intranet: null, cloud: null });
    void load();
    return () => {
      requestSeq.current += 1;
    };
  }, [load]);

  const selectPlane = React.useCallback(
    (next: AssetPlane) => {
      if (next === plane) return;
      updateQuery({ plane: next === "external" ? null : next });
    },
    [plane],
  );

  const typeLabel = React.useCallback((type: string) => {
    switch (type) {
      case "root_domain":
        return t("Root domains");
      case "ip":
        return "IP";
      case "subdomain":
        return t("Subdomains");
      case "app":
        return t("Apps");
      case "service":
        return t("Services");
      case "endpoint":
        return t("Endpoints");
      default:
        return type;
    }
  }, []);

  if (loading && !company) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40 rounded-lg" />
        <Skeleton className="h-36 rounded-xl" />
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((index) => (
            <Skeleton key={index} className="h-28 rounded-xl" />
          ))}
        </div>
        <Skeleton className="h-64 rounded-xl" />
      </div>
    );
  }

  if (!company) {
    return (
      <div className="space-y-4">
        <BackLink fallback="/function/companies" label={t("Back to companies")} className="px-2 py-1" />
        <Card>
          <CardContent className="flex flex-col items-center justify-center gap-2 py-16 text-center text-muted-foreground text-sm">
            <BuildingIcon className="size-6 opacity-50" />
            {t("Company not found.")}
          </CardContent>
        </Card>
      </div>
    );
  }

  const assetHref = (targetPlane: AssetPlane, type?: string) => {
    const params = new URLSearchParams({
      owner_scope: `company:${company.id}`,
      company_id: String(company.id),
      plane: targetPlane,
    });
    if (targetPlane === "external" && type) params.set("tab", type);
    if (targetPlane !== "external" && type) params.set("type", type);
    return `/function/assets?${params.toString()}`;
  };

  const externalTotal = ASSET_TYPES.reduce((sum, type) => sum + (counts[type] ?? 0), 0);
  const intranetHealth = planeHealthSummary(intranet);
  const cloudHealth = planeHealthSummary(cloud);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <BackLink fallback="/function/companies" label={t("Back to companies")} className="px-2 py-1" />
        <div className="ml-auto flex flex-wrap items-center gap-2">
          {plane === "external" && (
            <Button variant="outline" size="sm" asChild>
              <Link href="/function/sync">
                <FolderSync className="size-4" />
                {t("Asset Sync")}
              </Link>
            </Button>
          )}
          {plane !== "external" && (
            <Button variant="outline" size="sm" onClick={() => setSourcesManagerOpen(true)}>
              <PlugZapIcon className="size-4" />
              {planeText("数据源与同步", "Data sources & sync")}
            </Button>
          )}
          <RefreshButton busy={loading} onClick={() => void load()} />
          <Button variant="outline" size="sm" asChild>
            <Link href={assetHref(plane)}>
              <NetworkIcon className="size-4" />
              {t("View assets")}
            </Link>
          </Button>
        </div>
      </div>

      <Card>
        <CardContent className="py-5">
          <div className="flex flex-wrap items-start gap-4">
            <CompanyAvatar
              name={company.name}
              logo={company.logo_url}
              shape="square"
              className="size-12"
              imageClassName="p-1"
              fallbackClassName="text-base"
            />
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="truncate font-semibold text-xl">{company.name}</h1>
                <Badge variant="outline" className="font-mono text-[10px]">
                  #{company.id}
                </Badge>
              </div>
              <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-sm">
                <span className="inline-flex items-center gap-1.5">
                  <GlobeIcon className="size-3.5 text-emerald-600" />
                  <span className="text-muted-foreground">{planeText("外网", "External")}</span>
                  <strong className="font-semibold tabular-nums">{externalTotal}</strong>
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <NetworkIcon className="size-3.5 text-sky-600" />
                  <span className="text-muted-foreground">{planeText("内网", "Intranet")}</span>
                  <strong className="font-semibold tabular-nums">{planeCountLabel(intranet, loading)}</strong>
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <CloudIcon className="size-3.5 text-violet-600" />
                  <span className="text-muted-foreground">{planeText("云", "Cloud")}</span>
                  <strong className="font-semibold tabular-nums">{planeCountLabel(cloud, loading)}</strong>
                </span>
              </div>
              <div className="mt-2 flex flex-wrap items-center gap-2 text-muted-foreground text-xs">
                <span>{t("{count} scope rules", { count: scope.length })}</span>
                <span aria-hidden="true">·</span>
                <span>{planeText("内网数据源", "Intranet source")}</span>
                <Badge variant="outline" className={cn("font-normal", intranetHealth.tone)}>
                  {intranetHealth.label}
                </Badge>
                <span>{planeText("云数据源", "Cloud source")}</span>
                <Badge variant="outline" className={cn("font-normal", cloudHealth.tone)}>
                  {cloudHealth.label}
                </Badge>
              </div>
            </div>
          </div>
          <div className="mt-4 border-t pt-4">
            <AssetPlaneSwitch value={plane} onChange={selectPlane} />
          </div>
        </CardContent>
      </Card>

      {plane === "external" ? (
        <ExternalPlaneContent counts={counts} scope={scope} jobs={jobs} typeLabel={typeLabel} assetHref={assetHref} />
      ) : (
        <DirectoryPlaneContent
          plane={plane}
          companyId={company.id}
          overview={plane === "intranet" ? intranet : cloud}
          loading={loading}
          error={planeErrors[plane]}
          tenants={tenants}
          tenantError={tenantError}
          assetHref={assetHref}
          onManage={() => setSourcesManagerOpen(true)}
        />
      )}
      {plane !== "external" && (
        <AssetPlaneSourcesManager
          open={sourcesManagerOpen}
          onOpenChange={setSourcesManagerOpen}
          plane={plane}
          ownerScope={`company:${company.id}`}
          ownerLabel={company.name}
          companies={[]}
          onChanged={() => void load()}
        />
      )}
    </div>
  );
}

function ExternalPlaneContent({
  counts,
  scope,
  jobs,
  typeLabel,
  assetHref,
}: {
  counts: Record<string, number>;
  scope: ScopeRow[];
  jobs: ScanJob[];
  typeLabel: (type: string) => string;
  assetHref: (plane: AssetPlane, type?: string) => string;
}) {
  return (
    <>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {ASSET_TYPES.map((type) => {
          const Icon = ASSET_TYPE_ICONS[type];
          return (
            <Card key={type}>
              <CardHeader className="pb-1">
                <CardTitle className="flex items-center gap-2 text-muted-foreground text-xs uppercase tracking-wide">
                  <Icon className="size-3.5" />
                  {typeLabel(type)}
                </CardTitle>
              </CardHeader>
              <CardContent>
                <div className="flex items-end justify-between gap-2">
                  <span className="font-semibold text-2xl tabular-nums">{counts[type] ?? 0}</span>
                  <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" asChild>
                    <Link href={assetHref("external", type)}>
                      {t("Open")} <ArrowUpRightIcon className="size-3.5" />
                    </Link>
                  </Button>
                </div>
              </CardContent>
            </Card>
          );
        })}
      </div>

      <div className="grid gap-3 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Scope rules")}</CardTitle>
          </CardHeader>
          <CardContent>
            {scope.length === 0 ? (
              <p className="text-muted-foreground text-sm">{t("No scope set")}</p>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {scope.map((rule) => (
                  <Badge key={rule.id} variant="outline" className="max-w-full gap-1 font-mono text-[10px]">
                    <span className="text-muted-foreground">{rule.kind}</span>
                    <span className="truncate">{rule.raw}</span>
                  </Badge>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Recent scan jobs")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {jobs.length === 0 ? (
              <p className="text-muted-foreground text-sm">{t("No scan jobs yet")}</p>
            ) : (
              jobs.map((job) => (
                <Link
                  key={job.id}
                  href={`/scan/jobs/detail?id=${job.id}`}
                  className="flex items-center justify-between gap-3 rounded-lg border p-2.5 text-sm transition-colors hover:bg-muted/40"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <Badge variant="outline" className="text-[10px]">
                      {job.status}
                    </Badge>
                    <span className="truncate">
                      #{job.id} {job.name}
                    </span>
                  </span>
                  <span className="shrink-0 text-muted-foreground text-xs">
                    {formatShortDateTime(job.created_at, { seconds: false, empty: "—" })}
                  </span>
                </Link>
              ))
            )}
          </CardContent>
        </Card>
      </div>
    </>
  );
}

function DirectoryPlaneContent({
  plane,
  companyId,
  overview,
  loading,
  error,
  tenants,
  tenantError,
  assetHref,
  onManage,
}: {
  plane: AssetPlaneKind;
  companyId: number;
  overview: AssetPlaneOverview | null;
  loading: boolean;
  error: string | null;
  tenants: AssetPlaneItem[];
  tenantError: string | null;
  assetHref: (plane: AssetPlane, type?: string) => string;
  onManage: () => void;
}) {
  const cards = React.useMemo(() => buildPlaneSummaryCards(plane, overview), [plane, overview]);
  const capabilities = overview?.capabilities ?? [];
  const sources = overview?.sources ?? [];
  const networkScopes = overview?.network_scopes ?? [];
  const typeEntries = planeTypes(plane).filter((item) => item.key !== "all");
  const overviewUnavailable = Boolean(error) && !overview;

  return (
    <div className="space-y-4">
      {error && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/25 bg-rose-500/[0.06] px-3 py-2 text-rose-700 text-xs dark:text-rose-400">
          <TriangleAlertIcon className="size-4 shrink-0" />
          {planeText("加载当前资源域失败：", "Failed to load this resource plane: ")}
          {error}
        </div>
      )}

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {cards.map((card) => (
          <SummaryLinkCard
            key={card.key}
            card={card}
            href={assetHref(plane, card.nextType)}
            loading={loading && !overview}
            unavailableLabel={overviewUnavailable ? "—" : undefined}
          />
        ))}
      </div>

      <div className="grid gap-3 lg:grid-cols-2">
        <CapabilitiesCard
          plane={plane}
          capabilities={capabilities}
          loading={loading && !overview}
          error={error}
          onManage={onManage}
        />
        {plane === "intranet" ? (
          <NetworkScopesCard scopes={networkScopes} loading={loading && !overview} onManage={onManage} />
        ) : (
          <CloudTenantsCard
            companyId={companyId}
            tenants={tenants}
            loading={loading && !overview}
            error={tenantError}
            configured={capabilities.some((item) => item.key === "entra_directory" && isCapabilityConfigured(item))}
          />
        )}
      </div>

      <div>
        <div className="mb-2 flex items-center justify-between gap-2">
          <h2 className="font-medium text-sm">
            {plane === "intranet"
              ? planeText("内网资产入口", "Intranet asset entries")
              : planeText("云资产入口", "Cloud asset entries")}
          </h2>
          <span className="text-muted-foreground text-xs">
            {planeText("点击后携带当前企业与类型进入资产页", "Opens the asset page with this company and type")}
          </span>
        </div>
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {typeEntries.map((item) => {
            const state = typeSourceState(plane, item.key, overview);
            const value = overview?.counts[item.key] ?? 0;
            const pending = !isCapabilitySettled(state) && value === 0;
            const Icon = item.icon;
            const displayValue = overviewUnavailable ? "—" : pending ? capabilityStateMeta(state).label : String(value);
            return (
              <Link
                key={item.key}
                href={assetHref(plane, item.key)}
                className="group flex items-start gap-3 rounded-xl border border-border/70 bg-card p-3 transition-colors hover:border-foreground/20 hover:bg-muted/20"
              >
                <span className="flex size-9 shrink-0 items-center justify-center rounded-xl bg-muted/50 text-muted-foreground transition-colors group-hover:bg-primary/10 group-hover:text-primary">
                  <Icon className="size-4" />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="flex items-center justify-between gap-2">
                    <span className="font-medium text-sm">{item.label}</span>
                    <ArrowUpRightIcon className="size-3.5 text-muted-foreground/40 transition-transform group-hover:translate-x-0.5 group-hover:text-foreground" />
                  </span>
                  <span
                    className={cn(
                      "mt-1 block font-semibold tabular-nums",
                      pending || overviewUnavailable ? "text-muted-foreground text-sm" : "text-2xl leading-none",
                    )}
                  >
                    {displayValue}
                  </span>
                  <span className="mt-2 block truncate text-[11px] text-muted-foreground">
                    {TYPE_HINTS[item.key] ?? item.label}
                  </span>
                </span>
              </Link>
            );
          })}
        </div>
      </div>

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-base">
            <DatabaseIcon className="size-4 text-muted-foreground" />
            {planeText("最近同步与扫描来源", "Recent sync and scan sources")}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {loading && !overview ? (
            <div className="space-y-2">
              <Skeleton className="h-12 w-full rounded-lg" />
              <Skeleton className="h-12 w-full rounded-lg" />
            </div>
          ) : sources.length === 0 ? (
            <p className="rounded-lg border border-dashed bg-muted/10 px-3 py-3 text-muted-foreground text-xs">
              {plane === "intranet"
                ? planeText(
                    "尚无内网扫描或 AD 目录同步记录。接入来源后，这里会显示最近尝试、成功时间和错误摘要。",
                    "No intranet scan or AD directory sync yet. Recent attempts, success times and errors appear here once a source is connected.",
                  )
                : planeText(
                    "尚无 Entra 目录同步记录。接入 Microsoft Graph 后，这里会显示最近尝试、成功时间和错误摘要。",
                    "No Entra directory sync yet. Recent attempts, success times and errors appear here after Microsoft Graph is connected.",
                  )}
            </p>
          ) : (
            sources.map((source) => (
              <div
                key={source.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border/70 bg-muted/10 px-3 py-2.5"
              >
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate font-medium text-sm">{source.name}</span>
                    <Badge variant="outline" className={cn("font-normal", statusTone(source.status))}>
                      {sourceStatusLabel(source.status)}
                    </Badge>
                    {!source.enabled && (
                      <Badge variant="outline" className="font-normal text-muted-foreground">
                        {planeText("已停用", "Disabled")}
                      </Badge>
                    )}
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground text-[11px]">
                    <span>{source.source_kind}</span>
                    <span>
                      {planeText("最近尝试", "Last attempt")}{" "}
                      {formatShortDateTime(source.last_attempt_at, { seconds: false, empty: "—" })}
                    </span>
                    <span>
                      {planeText("最近成功", "Last success")}{" "}
                      {formatShortDateTime(source.last_success_at, { seconds: false, empty: "—" })}
                    </span>
                  </div>
                  {source.last_error && (
                    <p className="mt-1 break-words text-rose-600 text-xs dark:text-rose-400">{source.last_error}</p>
                  )}
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function SummaryLinkCard({
  card,
  href,
  loading,
  unavailableLabel,
}: {
  card: PlaneSummaryCard;
  href: string;
  loading: boolean;
  unavailableLabel?: string;
}) {
  if (loading) return <Skeleton className="h-[104px] rounded-xl" />;
  const Icon = card.icon;
  const pending = !isCapabilitySettled(card.capabilityState) && card.value === 0;
  const pendingLabel = unavailableLabel ?? capabilityStateMeta(card.capabilityState).label;
  return (
    <Link
      href={href}
      className="group flex min-h-[104px] items-start gap-3 rounded-xl border border-border/70 bg-card p-3 transition-colors hover:border-foreground/20 hover:bg-muted/20"
    >
      <span className={cn("flex size-9 shrink-0 items-center justify-center rounded-xl", card.tone)}>
        <Icon className="size-4" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center justify-between gap-2">
          <span className="text-muted-foreground text-xs">{card.label}</span>
          <ArrowUpRightIcon className="size-3.5 text-muted-foreground/40 transition-transform group-hover:translate-x-0.5 group-hover:text-foreground" />
        </span>
        {pending ? (
          <span className="mt-1 block font-semibold text-base text-muted-foreground">{pendingLabel}</span>
        ) : (
          <span className="mt-1 block font-semibold text-2xl tabular-nums leading-none">{card.value}</span>
        )}
        <span className="mt-2 block truncate text-[11px] text-muted-foreground">
          {pending ? planeText("连接或同步数据源后采集", "Connect or sync a source to collect") : card.detail}
        </span>
      </span>
    </Link>
  );
}

function CapabilitiesCard({
  plane,
  capabilities,
  loading,
  error,
  onManage,
}: {
  plane: AssetPlaneKind;
  capabilities: AssetPlaneOverview["capabilities"];
  loading: boolean;
  error: string | null;
  onManage: () => void;
}) {
  return (
    <Card>
      <CardHeader className="pb-2">
        <div className="flex items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            <PlugZapIcon className="size-4 text-primary" />
            {planeText("数据源与能力", "Sources and capabilities")}
          </CardTitle>
          <Button variant="outline" size="sm" className="h-7 px-2 text-xs" onClick={onManage}>
            <Settings2Icon className="size-3.5" />
            {planeText("管理", "Manage")}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
        {loading ? (
          <>
            <Skeleton className="h-14 w-full rounded-lg" />
            <Skeleton className="h-14 w-full rounded-lg" />
          </>
        ) : error && capabilities.length === 0 ? (
          <p className="text-muted-foreground text-xs">
            {planeText("能力状态暂不可用。", "Capability status is temporarily unavailable.")}
          </p>
        ) : capabilities.length === 0 ? (
          <p className="text-muted-foreground text-sm">{planeText("尚未配置数据源。", "No source configured yet.")}</p>
        ) : (
          capabilities.map((capability) => {
            const meta = capabilityStateMeta(capability.state);
            return (
              <div key={capability.key} className="rounded-lg border border-border/70 bg-muted/10 px-3 py-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="flex items-center gap-2 font-medium text-sm">
                    <span className={cn("size-1.5 rounded-full", meta.dot)} />
                    {capabilityLabel(capability.key, capability.label)}
                  </span>
                  <Badge variant="outline" className={cn("font-normal", meta.badge)}>
                    {meta.label}
                  </Badge>
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground text-[11px]">
                  {capability.source_name && <span>{capability.source_name}</span>}
                  <span>
                    {planeText("最近成功", "Last success")}{" "}
                    {formatShortDateTime(capability.last_success_at, {
                      seconds: false,
                      empty: planeText("尚未同步", "Never synced"),
                    })}
                  </span>
                </div>
                {capability.last_error && (
                  <p className="mt-1 break-words text-rose-600 text-xs dark:text-rose-400">{capability.last_error}</p>
                )}
              </div>
            );
          })
        )}
        <p className="rounded-lg border border-dashed bg-muted/10 px-3 py-2.5 text-muted-foreground text-[11px] leading-relaxed">
          {plane === "intranet"
            ? planeText(
                "内网扫描与 AD 目录连接器按能力分别采集；未配置 AD 时仍可展示扫描发现的主机、工作组、服务与 AD 线索。",
                "Internal scanning and the AD connector collect capabilities independently; hosts, workgroups, services and AD clues from scans remain visible without AD.",
              )
            : planeText(
                "Entra 目录通过后台 Microsoft Graph 连接器采集，可按租户分别记录目录、PIM、条件访问、RBAC 与 Intune 能力状态。",
                "The Entra connector collects through Microsoft Graph in the backend, tracking directory, PIM, Conditional Access, RBAC and Intune capabilities per tenant.",
              )}
        </p>
      </CardContent>
    </Card>
  );
}

function NetworkScopesCard({
  scopes,
  loading,
  onManage,
}: {
  scopes: AssetPlaneNetworkScope[];
  loading: boolean;
  onManage: () => void;
}) {
  return (
    <Card>
      <CardHeader className="pb-2">
        <div className="flex items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            <NetworkIcon className="size-4 text-muted-foreground" />
            {planeText("网络作用域", "Network scopes")}
          </CardTitle>
          <Button variant="outline" size="sm" className="h-7 px-2 text-xs" onClick={onManage}>
            <Settings2Icon className="size-3.5" />
            {planeText("管理", "Manage")}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
        {loading ? (
          <Skeleton className="h-16 w-full rounded-lg" />
        ) : scopes.length === 0 ? (
          <p className="rounded-lg border border-dashed bg-muted/10 px-3 py-3 text-muted-foreground text-xs">
            {planeText(
              "尚未建立网络作用域。首次内网扫描、站点导入或人工创建边界后会显示在这里。",
              "No network scope yet. Scopes appear here after internal scans, site imports or manual boundary creation.",
            )}
          </p>
        ) : (
          scopes.map((scope) => (
            <div key={scope.id} className="rounded-lg border border-border/70 bg-muted/10 px-3 py-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="truncate font-medium text-sm">{scope.name}</span>
                <div className="flex flex-wrap items-center gap-1.5">
                  {scope.provisional && (
                    <Badge
                      variant="outline"
                      className="border-amber-500/25 bg-amber-500/8 font-normal text-amber-700 dark:text-amber-400"
                    >
                      {planeText("待确认", "Provisional")}
                    </Badge>
                  )}
                  <Badge variant="outline" className={cn("font-normal", statusTone(scope.status))}>
                    {scope.status === "needs_confirmation"
                      ? planeText("待确认", "Needs confirmation")
                      : scope.status === "active"
                        ? planeText("活跃", "Active")
                        : planeText("已归档", "Archived")}
                  </Badge>
                </div>
              </div>
              <div className="mt-1.5 flex flex-wrap gap-1">
                {scope.cidrs.length > 0 ? (
                  scope.cidrs.map((cidr) => (
                    <Badge key={cidr} variant="outline" className="font-mono text-[10px] font-normal">
                      {cidr}
                    </Badge>
                  ))
                ) : (
                  <span className="text-muted-foreground text-xs">
                    {planeText("未设置 CIDR 边界", "No CIDR boundary")}
                  </span>
                )}
              </div>
              <div className="mt-1.5 text-muted-foreground text-[11px]">
                {scope.scope_kind}
                {scope.source_kind ? ` · ${scope.source_kind}` : ""}
              </div>
            </div>
          ))
        )}
      </CardContent>
    </Card>
  );
}

function CloudTenantsCard({
  companyId,
  tenants,
  loading,
  error,
  configured,
}: {
  companyId: number;
  tenants: AssetPlaneItem[];
  loading: boolean;
  error: string | null;
  configured: boolean;
}) {
  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-base">
          <CloudIcon className="size-4 text-muted-foreground" />
          {planeText("已接入租户", "Connected tenants")}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {loading ? (
          <Skeleton className="h-16 w-full rounded-lg" />
        ) : error ? (
          <p className="flex items-start gap-2 rounded-lg border border-rose-500/25 bg-rose-500/[0.06] px-3 py-2 text-rose-700 text-xs dark:text-rose-400">
            <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
            {planeText("租户快照加载失败：", "Failed to load tenant snapshots: ")}
            {error}
          </p>
        ) : tenants.length === 0 ? (
          <p className="rounded-lg border border-dashed bg-muted/10 px-3 py-3 text-muted-foreground text-xs leading-relaxed">
            {configured
              ? planeText(
                  "尚无租户快照，等待首次目录同步。",
                  "No tenant snapshot yet; waiting for the first directory sync.",
                )
              : planeText(
                  "尚未连接 Entra 目录。连接并授权 Microsoft Graph 后，这里会显示当前企业的租户摘要。",
                  "No Entra directory connected yet. Tenant summaries appear here after Microsoft Graph authorization.",
                )}
          </p>
        ) : (
          tenants.map((tenant) => (
            <Link
              key={tenant.ref_id}
              href={`/function/assets?owner_scope=${encodeURIComponent(`company:${companyId}`)}&company_id=${companyId}&plane=cloud&type=aad_tenant`}
              className="block rounded-lg border border-border/70 bg-muted/10 px-3 py-2.5 transition-colors hover:border-foreground/20 hover:bg-muted/20"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="truncate font-medium text-sm">{tenant.name}</span>
                <Badge variant="outline" className={cn("font-normal", statusTone(tenant.status))}>
                  {sourceStatusLabel(tenant.status)}
                </Badge>
              </div>
              <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground text-[11px]">
                {tenant.scope && <span>{tenant.scope}</span>}
                {tenant.secondary && <span className="font-mono">{tenant.secondary}</span>}
                <span>
                  {planeText("最近同步", "Last sync")}{" "}
                  {formatShortDateTime(tenant.last_seen, { seconds: false, empty: "—" })}
                </span>
              </div>
            </Link>
          ))
        )}
      </CardContent>
    </Card>
  );
}
