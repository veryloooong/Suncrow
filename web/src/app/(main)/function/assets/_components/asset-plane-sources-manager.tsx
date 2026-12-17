"use client";

import * as React from "react";

import {
  Building2Icon,
  CheckCircle2Icon,
  CircleAlertIcon,
  Clock3Icon,
  DatabaseIcon,
  HistoryIcon,
  KeyRoundIcon,
  Loader2Icon,
  NetworkIcon,
  PencilIcon,
  PlayIcon,
  PlusIcon,
  RefreshCwIcon,
  ShieldCheckIcon,
  ZapIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import type {
  AssetPlaneKind,
  AssetPlaneNetworkScope,
  AssetPlaneSourceDetail,
  AssetPlaneSourceInput,
  AssetPlaneSourceRun,
  Company,
} from "@/lib/types";
import { cn } from "@/lib/utils";

import { planeText } from "./asset-plane-i18n";
import { capabilityLabel, capabilityStateMeta, sourceLabel, statusTone } from "./asset-plane-shared";

type SourceKind = "ad_directory" | "entra_directory" | "internal_scan";

type SourceFormState = {
  sourceKind: SourceKind;
  name: string;
  sourceKey: string;
  url: string;
  baseDn: string;
  bindDn: string;
  password: string;
  caCertPem: string;
  serverName: string;
  resolveDns: boolean;
  collectAcl: boolean;
  collectAdcs: boolean;
  collectOuGpo: boolean;
  adTimeout: string;
  maxEntries: string;
  tenantId: string;
  clientId: string;
  cloudEnvironment: "global" | "usgovernment" | "china";
  clientSecret: string;
  clientCertPem: string;
  clientKeyPem: string;
  collectPim: boolean;
  collectCA: boolean;
  collectRBAC: boolean;
  collectIntune: boolean;
  collectAppGrants: boolean;
  collectFederation: boolean;
  collectExternalTenants: boolean;
  entraTimeout: string;
  syncInterval: string;
  enabled: boolean;
  clearCredentials: boolean;
};

const EMPTY_FORM: SourceFormState = {
  sourceKind: "ad_directory",
  name: "",
  sourceKey: "",
  url: "ldaps://",
  baseDn: "",
  bindDn: "",
  password: "",
  caCertPem: "",
  serverName: "",
  resolveDns: false,
  collectAcl: true,
  collectAdcs: true,
  collectOuGpo: true,
  adTimeout: "20",
  maxEntries: "100000",
  tenantId: "",
  clientId: "",
  cloudEnvironment: "global",
  clientSecret: "",
  clientCertPem: "",
  clientKeyPem: "",
  collectPim: true,
  collectCA: true,
  collectRBAC: true,
  collectIntune: true,
  collectAppGrants: true,
  collectFederation: true,
  collectExternalTenants: true,
  entraTimeout: "45",
  syncInterval: "0",
  enabled: true,
  clearCredentials: false,
};

function statusLabel(status: string): string {
  switch (status) {
    case "ready":
      return planeText("正常", "Ready");
    case "empty":
      return planeText("已同步 · 无数据", "Synced, no data");
    case "stale":
      return planeText("已过期", "Stale");
    case "syncing":
      return planeText("同步中", "Syncing");
    case "configured_not_synced":
      return planeText("已配置 · 待同步", "Configured, not synced");
    case "error":
      return planeText("异常", "Error");
    case "disabled":
      return planeText("已停用", "Disabled");
    case "unsupported":
      return planeText("不支持", "Unsupported");
    case "needs_confirmation":
      return planeText("待确认", "Needs confirmation");
    case "active":
      return planeText("活跃", "Active");
    case "archived":
      return planeText("已归档", "Archived");
    case "succeeded":
      return planeText("成功", "Succeeded");
    case "failed":
      return planeText("失败", "Failed");
    case "running":
      return planeText("运行中", "Running");
    default:
      return status;
  }
}

function configString(source: AssetPlaneSourceDetail, key: string, fallback = ""): string {
  const value = source.config?.[key];
  if (value === undefined || value === null) return fallback;
  return String(value);
}

function configBool(source: AssetPlaneSourceDetail, key: string, fallback: boolean): boolean {
  const value = source.config?.[key];
  if (value === undefined || value === null) return fallback;
  if (typeof value === "boolean") return value;
  return String(value).toLowerCase() !== "false";
}

function formFromSource(plane: AssetPlaneKind, source: AssetPlaneSourceDetail): SourceFormState {
  const kind: SourceKind =
    source.source_kind === "entra_directory"
      ? "entra_directory"
      : source.source_kind === "internal_scan"
        ? "internal_scan"
        : "ad_directory";
  const env = configString(source, "cloud_environment", "global").toLowerCase();
  return {
    ...EMPTY_FORM,
    sourceKind: kind,
    name: source.name,
    sourceKey: source.source_key,
    url: configString(source, "url") || configString(source, "server"),
    baseDn: configString(source, "base_dn"),
    bindDn: configString(source, "bind_dn"),
    caCertPem: configString(source, "ca_cert_pem"),
    serverName: configString(source, "server_name"),
    resolveDns: configBool(source, "resolve_dns", false),
    collectAcl: configBool(source, "collect_acl", true),
    collectAdcs: configBool(source, "collect_adcs", true),
    collectOuGpo: configBool(source, "collect_ou_gpo", true),
    adTimeout: configString(source, "timeout_seconds", "20"),
    maxEntries: configString(source, "max_entries", "100000"),
    tenantId: configString(source, "tenant_id"),
    clientId: configString(source, "client_id"),
    cloudEnvironment:
      env === "china" || env === "mooncake"
        ? "china"
        : env === "usgov" || env === "usgovernment"
          ? "usgovernment"
          : "global",
    collectPim: configBool(source, "collect_pim", true),
    collectCA: configBool(source, "collect_conditional_access", true),
    collectRBAC: configBool(source, "collect_azure_rbac", true),
    collectIntune: configBool(source, "collect_intune", true),
    collectAppGrants: configBool(source, "collect_app_grants", true),
    collectFederation: configBool(source, "collect_federation", true),
    collectExternalTenants: configBool(source, "collect_external_tenants", true),
    entraTimeout: configString(source, "timeout_seconds", "45"),
    syncInterval: String(source.sync_interval_minutes ?? 0),
    enabled: source.enabled,
    clearCredentials: false,
  };
}

function buildSourceInput(form: SourceFormState, editing: AssetPlaneSourceDetail | null): AssetPlaneSourceInput {
  const config: Record<string, unknown> = {};
  const credentials: Record<string, string> = {};
  if (form.sourceKind === "ad_directory") {
    config.url = form.url.trim();
    if (form.baseDn.trim()) config.base_dn = form.baseDn.trim();
    if (form.bindDn.trim()) config.bind_dn = form.bindDn.trim();
    if (form.caCertPem.trim()) config.ca_cert_pem = form.caCertPem.trim();
    if (form.serverName.trim()) config.server_name = form.serverName.trim();
    config.timeout_seconds = Number(form.adTimeout) || 20;
    config.max_entries = Number(form.maxEntries) || 100000;
    config.resolve_dns = form.resolveDns;
    config.collect_acl = form.collectAcl;
    config.collect_adcs = form.collectAdcs;
    config.collect_ou_gpo = form.collectOuGpo;
    if (form.password.trim()) credentials.password = form.password;
  } else if (form.sourceKind === "entra_directory") {
    config.tenant_id = form.tenantId.trim();
    config.client_id = form.clientId.trim();
    config.cloud_environment = form.cloudEnvironment;
    config.collect_pim = form.collectPim;
    config.collect_conditional_access = form.collectCA;
    config.collect_azure_rbac = form.collectRBAC;
    config.collect_intune = form.collectIntune;
    config.collect_app_grants = form.collectAppGrants;
    config.collect_federation = form.collectFederation;
    config.collect_external_tenants = form.collectExternalTenants;
    config.timeout_seconds = Number(form.entraTimeout) || 45;
    if (form.clientSecret.trim()) credentials.client_secret = form.clientSecret;
    if (form.clientCertPem.trim()) credentials.client_certificate_pem = form.clientCertPem;
    if (form.clientKeyPem.trim()) credentials.client_private_key_pem = form.clientKeyPem;
  }
  const interval = Math.max(0, Math.min(43200, Math.floor(Number(form.syncInterval) || 0)));
  const input: AssetPlaneSourceInput = {
    source_kind: form.sourceKind,
    name: form.name.trim(),
    config,
    credentials,
    enabled: form.enabled,
    sync_interval_minutes: interval,
  };
  if (form.sourceKey.trim()) input.source_key = form.sourceKey.trim();
  if (editing && form.clearCredentials) input.clear_credentials = true;
  return input;
}

export function AssetPlaneSourcesManager({
  open,
  onOpenChange,
  plane,
  ownerScope,
  ownerLabel,
  companies = [],
  onChanged,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  plane: AssetPlaneKind;
  ownerScope: string;
  ownerLabel?: string;
  companies?: Company[];
  onChanged?: () => void;
}) {
  const canManage =
    plane === "intranet"
      ? ownerScope.startsWith("company:")
      : ownerScope === "unassigned" || ownerScope.startsWith("company:");
  const [tab, setTab] = React.useState("sources");
  const [sources, setSources] = React.useState<AssetPlaneSourceDetail[]>([]);
  const [loading, setLoading] = React.useState(false);
  const [busyId, setBusyId] = React.useState<number | null>(null);
  const [runsFor, setRunsFor] = React.useState<AssetPlaneSourceDetail | null>(null);
  const [runs, setRuns] = React.useState<AssetPlaneSourceRun[]>([]);
  const [runsLoading, setRunsLoading] = React.useState(false);
  const [formOpen, setFormOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<AssetPlaneSourceDetail | null>(null);
  const [form, setForm] = React.useState<SourceFormState>(EMPTY_FORM);
  const [saving, setSaving] = React.useState(false);
  const [scopes, setScopes] = React.useState<AssetPlaneNetworkScope[]>([]);
  const [scopesLoading, setScopesLoading] = React.useState(false);
  const [scopeDialogOpen, setScopeDialogOpen] = React.useState(false);
  const [editingScope, setEditingScope] = React.useState<AssetPlaneNetworkScope | null>(null);
  const [scopeName, setScopeName] = React.useState("");
  const [scopeKind, setScopeKind] = React.useState("manual");
  const [scopeCidrs, setScopeCidrs] = React.useState("");
  const [scopeStatus, setScopeStatus] = React.useState("active");
  const [scopeSaving, setScopeSaving] = React.useState(false);
  const [reassignScope, setReassignScope] = React.useState<AssetPlaneNetworkScope | null>(null);
  const [scopeOwnerTarget, setScopeOwnerTarget] = React.useState("");
  const [scopeOwnerSaving, setScopeOwnerSaving] = React.useState(false);
  const [availableCompanies, setAvailableCompanies] = React.useState<Company[]>(companies);

  React.useEffect(() => {
    if (companies.length > 0) {
      setAvailableCompanies(companies);
      return;
    }
    if (!open || plane !== "intranet") return;
    let active = true;
    api
      .companies()
      .then((items) => {
        if (active) setAvailableCompanies(items);
      })
      .catch(() => {
        /* Keep the empty state and surface the failure on submit if needed. */
      });
    return () => {
      active = false;
    };
  }, [companies, open, plane]);

  const loadSources = React.useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.assetPlaneSources(plane, ownerScope);
      setSources(res.items);
    } catch (error) {
      toast.error(
        planeText("加载数据源失败：", "Failed to load sources: ") + String((error as Error)?.message ?? error),
      );
    } finally {
      setLoading(false);
    }
  }, [plane, ownerScope]);

  const loadScopes = React.useCallback(async () => {
    if (plane !== "intranet") return;
    setScopesLoading(true);
    try {
      const res = await api.assetPlaneNetworkScopes(plane, ownerScope);
      setScopes(res.items);
    } catch (error) {
      toast.error(
        planeText("加载网络作用域失败：", "Failed to load network scopes: ") +
          String((error as Error)?.message ?? error),
      );
    } finally {
      setScopesLoading(false);
    }
  }, [plane, ownerScope]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: plane/ownerScope changes reset the drawer data.
  React.useEffect(() => {
    if (!open) return;
    setTab("sources");
    setRunsFor(null);
    setRuns([]);
    void loadSources();
    if (plane === "intranet") void loadScopes();
  }, [open, plane, ownerScope, loadSources, loadScopes]);

  const openCreate = () => {
    const defaultKind: SourceKind = plane === "cloud" ? "entra_directory" : "ad_directory";
    setEditing(null);
    setForm({ ...EMPTY_FORM, sourceKind: defaultKind });
    setFormOpen(true);
  };

  const openEdit = (source: AssetPlaneSourceDetail) => {
    setEditing(source);
    setForm(formFromSource(plane, source));
    setFormOpen(true);
  };

  const saveSource = async () => {
    if (!canManage) return;
    if (form.sourceKind === "ad_directory" && !form.url.trim()) {
      toast.error(planeText("请填写 LDAPS 地址", "LDAPS URL is required"));
      return;
    }
    if (form.sourceKind === "entra_directory" && (!form.tenantId.trim() || !form.clientId.trim())) {
      toast.error(planeText("请填写租户 ID 和客户端 ID", "Tenant ID and client ID are required"));
      return;
    }
    setSaving(true);
    try {
      const input = buildSourceInput(form, editing);
      if (editing) {
        await api.assetPlaneSourceUpdate(plane, ownerScope, editing.id, input);
        toast.success(planeText("数据源已更新", "Source updated"));
      } else {
        await api.assetPlaneSourceCreate(plane, ownerScope, input);
        toast.success(planeText("数据源已创建", "Source created"));
      }
      setFormOpen(false);
      await loadSources();
      onChanged?.();
    } catch (error) {
      toast.error(
        planeText("保存数据源失败：", "Failed to save source: ") + String((error as Error)?.message ?? error),
      );
    } finally {
      setSaving(false);
    }
  };

  const testSource = async (source: AssetPlaneSourceDetail) => {
    setBusyId(source.id);
    try {
      const res = await api.assetPlaneSourceTest(plane, ownerScope, source.id);
      toast.success(
        res.ok
          ? planeText("连接测试成功", "Connection test succeeded")
          : planeText("连接测试未通过", "Connection test failed"),
      );
    } catch (error) {
      toast.error(planeText("连接测试失败：", "Connection test failed: ") + String((error as Error)?.message ?? error));
    } finally {
      setBusyId(null);
    }
  };

  const syncSource = async (source: AssetPlaneSourceDetail, mode: "incremental" | "full") => {
    setBusyId(source.id);
    try {
      const res = await api.assetPlaneSourceSync(plane, ownerScope, source.id, mode);
      const counts = Object.entries(res.result ?? {})
        .filter(([, value]) => typeof value === "number")
        .map(([key, value]) => `${key} ${value}`)
        .join(" · ");
      toast.success(
        (mode === "full" ? planeText("全量同步完成", "Full sync completed") : planeText("同步完成", "Sync completed")) +
          (counts ? ` · ${counts}` : ""),
      );
      await loadSources();
      if (runsFor?.id === source.id) await loadRuns(source);
      onChanged?.();
    } catch (error) {
      toast.error(planeText("同步失败：", "Sync failed: ") + String((error as Error)?.message ?? error));
      await loadSources();
    } finally {
      setBusyId(null);
    }
  };

  const toggleSource = async (source: AssetPlaneSourceDetail) => {
    setBusyId(source.id);
    try {
      await api.assetPlaneSourceSetEnabled(plane, ownerScope, source.id, !source.enabled);
      toast.success(
        source.enabled ? planeText("数据源已停用", "Source disabled") : planeText("数据源已启用", "Source enabled"),
      );
      await loadSources();
      onChanged?.();
    } catch (error) {
      toast.error(
        planeText("切换状态失败：", "Failed to toggle source: ") + String((error as Error)?.message ?? error),
      );
    } finally {
      setBusyId(null);
    }
  };

  const loadRuns = async (source: AssetPlaneSourceDetail) => {
    setRunsFor(source);
    setRunsLoading(true);
    try {
      const res = await api.assetPlaneSourceRuns(plane, ownerScope, source.id, 30);
      setRuns(res.items);
    } catch (error) {
      toast.error(
        planeText("加载同步历史失败：", "Failed to load sync history: ") + String((error as Error)?.message ?? error),
      );
    } finally {
      setRunsLoading(false);
    }
  };

  const openScopeCreate = () => {
    setEditingScope(null);
    setScopeName("");
    setScopeKind("manual");
    setScopeCidrs("");
    setScopeStatus("active");
    setScopeDialogOpen(true);
  };

  const openScopeEdit = (scope: AssetPlaneNetworkScope) => {
    setEditingScope(scope);
    setScopeName(scope.name);
    setScopeKind(scope.scope_kind || "manual");
    setScopeCidrs(scope.cidrs.join("\n"));
    setScopeStatus(scope.status || "active");
    setScopeDialogOpen(true);
  };

  const saveScope = async () => {
    if (!canManage) return;
    const cidrs = scopeCidrs
      .split(/[\n,]+/)
      .map((value) => value.trim())
      .filter(Boolean);
    if (!scopeName.trim()) {
      toast.error(planeText("请填写网络作用域名称", "Scope name is required"));
      return;
    }
    if (cidrs.length === 0) {
      toast.error(planeText("请至少填写一个 CIDR", "At least one CIDR is required"));
      return;
    }
    setScopeSaving(true);
    try {
      if (editingScope) {
        await api.assetPlaneNetworkScopeUpdate(plane, ownerScope, editingScope.id, {
          name: scopeName.trim(),
          scope_kind: scopeKind,
          cidrs,
          status: scopeStatus,
        });
        toast.success(planeText("网络作用域已更新", "Network scope updated"));
      } else {
        await api.assetPlaneNetworkScopeCreate(plane, ownerScope, {
          name: scopeName.trim(),
          scope_kind: scopeKind,
          cidrs,
          status: scopeStatus,
        });
        toast.success(planeText("网络作用域已创建", "Network scope created"));
      }
      setScopeDialogOpen(false);
      await loadScopes();
      onChanged?.();
    } catch (error) {
      toast.error(
        planeText("保存网络作用域失败：", "Failed to save network scope: ") +
          String((error as Error)?.message ?? error),
      );
    } finally {
      setScopeSaving(false);
    }
  };

  const confirmScope = async (scope: AssetPlaneNetworkScope) => {
    setScopeSaving(true);
    try {
      await api.assetPlaneNetworkScopeConfirm(plane, ownerScope, scope.id, {
        name: scope.name,
        scope_kind: scope.scope_kind,
        cidrs: scope.cidrs,
      });
      toast.success(planeText("网络作用域已确认", "Network scope confirmed"));
      await loadScopes();
      onChanged?.();
    } catch (error) {
      toast.error(planeText("确认失败：", "Confirmation failed: ") + String((error as Error)?.message ?? error));
    } finally {
      setScopeSaving(false);
    }
  };

  const currentScopeOwnerLabel = React.useMemo(() => {
    if (ownerScope === "unassigned") return planeText("未归属", "Unassigned");
    if (ownerScope.startsWith("company:")) {
      const companyId = Number(ownerScope.slice("company:".length));
      return availableCompanies.find((company) => company.id === companyId)?.name ?? ownerLabel ?? ownerScope;
    }
    return ownerLabel ?? ownerScope;
  }, [availableCompanies, ownerLabel, ownerScope]);

  const openScopeReassign = (scope: AssetPlaneNetworkScope) => {
    const firstCompany = availableCompanies[0];
    const defaultTarget = !ownerScope.startsWith("company:") && firstCompany ? `company:${firstCompany.id}` : "";
    setScopeOwnerTarget(defaultTarget);
    setReassignScope(scope);
  };

  const confirmScopeReassign = async () => {
    if (!reassignScope || !scopeOwnerTarget || scopeOwnerSaving) return;
    if (scopeOwnerTarget === ownerScope) {
      setReassignScope(null);
      return;
    }
    setScopeOwnerSaving(true);
    try {
      await api.assetPlaneNetworkScopeReassignOwner(plane, ownerScope, reassignScope.id, scopeOwnerTarget);
      toast.success(planeText("网段归属已更新", "Network scope owner updated"));
      setReassignScope(null);
      await loadScopes();
      onChanged?.();
    } catch (error) {
      toast.error(
        planeText("调整网段归属失败：", "Failed to update network scope owner: ") +
          String((error as Error)?.message ?? error),
      );
    } finally {
      setScopeOwnerSaving(false);
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex w-full flex-col gap-0 p-0 sm:max-w-2xl">
        <SheetHeader className="border-b px-5 py-4">
          <div className="flex items-start gap-3">
            <span className="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
              <DatabaseIcon className="size-4" />
            </span>
            <div className="min-w-0 flex-1">
              <SheetTitle className="flex flex-wrap items-center gap-2 text-base">
                {planeText("资源域数据源管理", "Resource plane source management")}
                <Badge variant="outline" className="font-normal text-[10px]">
                  {plane === "intranet" ? planeText("内网", "Intranet") : planeText("云", "Cloud")}
                </Badge>
                {ownerLabel && (
                  <Badge variant="secondary" className="max-w-[220px] truncate font-normal text-[10px]">
                    {ownerLabel}
                  </Badge>
                )}
              </SheetTitle>
              <SheetDescription className="mt-1 text-xs">
                {planeText(
                  "配置 AD / Entra 只读连接器、管理同步与凭据引用；凭据只写不回显。",
                  "Configure read-only AD / Entra connectors, sync schedules and credential references. Credentials are write-only.",
                )}
              </SheetDescription>
            </div>
          </div>
        </SheetHeader>

        {!canManage && (
          <div className="mx-5 mt-4 flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/8 px-3 py-2.5 text-amber-800 text-xs dark:text-amber-300">
            <CircleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
            <span>
              {planeText(
                plane === "intranet"
                  ? "内网资产必须归属具体企业。当前视图只读，请先选择企业再配置数据源和网络作用域。"
                  : "当前为“全部企业”视图，配置修改需要先选择具体企业或“未归属”。下方仅展示只读汇总。",
                plane === "intranet"
                  ? "Intranet assets must belong to a specific company. This view is read-only; select a company to configure sources and network scopes."
                  : "This is the all-companies view. Select a specific company or Unassigned to modify sources; the list below is read-only.",
              )}
            </span>
          </div>
        )}

        <Tabs value={tab} onValueChange={setTab} className="flex min-h-0 flex-1 flex-col gap-0">
          <div className="border-b px-5 py-3">
            <TabsList>
              <TabsTrigger value="sources">
                <DatabaseIcon className="size-3.5" />
                {planeText("数据源", "Sources")}
              </TabsTrigger>
              {plane === "intranet" && (
                <TabsTrigger value="scopes">
                  <NetworkIcon className="size-3.5" />
                  {planeText("网络作用域", "Network scopes")}
                </TabsTrigger>
              )}
            </TabsList>
          </div>

          <TabsContent value="sources" className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
            <div className="mb-3 flex items-center justify-between gap-2">
              <span className="text-muted-foreground text-xs">
                {planeText(`共 ${sources.length} 个数据源`, `${sources.length} source(s)`)}
              </span>
              <div className="flex items-center gap-2">
                <Button variant="outline" size="sm" onClick={() => void loadSources()} disabled={loading}>
                  <RefreshCwIcon className={cn("size-3.5", loading && "animate-spin")} />
                  {planeText("刷新", "Refresh")}
                </Button>
                <Button size="sm" onClick={openCreate} disabled={!canManage}>
                  <PlusIcon className="size-3.5" />
                  {planeText("新增数据源", "Add source")}
                </Button>
              </div>
            </div>

            {loading && sources.length === 0 ? (
              <div className="space-y-3">
                <Skeleton className="h-28 w-full rounded-xl" />
                <Skeleton className="h-28 w-full rounded-xl" />
              </div>
            ) : sources.length === 0 ? (
              <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed px-6 py-12 text-center">
                <span className="flex size-11 items-center justify-center rounded-2xl bg-muted/50 text-muted-foreground">
                  <DatabaseIcon className="size-5" />
                </span>
                <div>
                  <p className="font-medium text-sm">
                    {plane === "intranet"
                      ? planeText("尚未配置内网数据源", "No intranet source configured")
                      : planeText("尚未配置 Entra 数据源", "No Entra source configured")}
                  </p>
                  <p className="mt-1 text-muted-foreground text-xs">
                    {plane === "intranet"
                      ? planeText(
                          "可添加 AD 只读目录连接器；内网扫描数据源会在首次扫描后自动创建。",
                          "Add a read-only AD directory connector; the internal scan source is created automatically after the first scan.",
                        )
                      : planeText(
                          "添加 Microsoft Graph 只读连接器以同步租户、身份、应用和设备。",
                          "Add a read-only Microsoft Graph connector to sync tenants, identities, apps and devices.",
                        )}
                  </p>
                </div>
                <Button size="sm" onClick={openCreate} disabled={!canManage}>
                  <PlusIcon className="size-3.5" />
                  {planeText("配置数据源", "Configure source")}
                </Button>
              </div>
            ) : (
              <div className="space-y-3">
                {sources.map((source) => {
                  const busy = busyId === source.id;
                  const isInternal = source.source_kind === "internal_scan";
                  return (
                    <div
                      key={source.id}
                      className="rounded-xl border border-border/70 bg-card p-3.5 shadow-xs transition-colors hover:border-foreground/15"
                    >
                      <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="truncate font-medium text-sm">{source.name}</span>
                            <Badge variant="outline" className="font-normal text-[10px]">
                              {sourceLabel(source.source_kind)}
                            </Badge>
                            <Badge
                              variant="outline"
                              className={cn("font-normal text-[10px]", statusTone(source.status))}
                            >
                              {statusLabel(source.status)}
                            </Badge>
                            {!source.enabled && (
                              <Badge variant="outline" className="font-normal text-[10px] text-muted-foreground">
                                {planeText("已停用", "Disabled")}
                              </Badge>
                            )}
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground text-[11px]">
                            <span className="font-mono">{source.source_key}</span>
                            {!isInternal && (
                              <span className="inline-flex items-center gap-1">
                                <KeyRoundIcon className="size-3" />
                                {source.credential_configured
                                  ? planeText("凭据已保存", "Credentials saved")
                                  : planeText("未保存凭据", "No credentials")}
                              </span>
                            )}
                            {source.sync_interval_minutes > 0 && (
                              <span className="inline-flex items-center gap-1">
                                <Clock3Icon className="size-3" />
                                {planeText(
                                  `每 ${source.sync_interval_minutes} 分钟`,
                                  `every ${source.sync_interval_minutes} min`,
                                )}
                              </span>
                            )}
                            <span>
                              {planeText("最近成功 ", "Last success ")}
                              {formatShortDateTime(source.last_success_at, {
                                seconds: false,
                                empty: planeText("尚未同步", "Never"),
                              })}
                            </span>
                            {source.next_sync_at && (
                              <span>
                                {planeText("下次 ", "Next ")}
                                {formatShortDateTime(source.next_sync_at, { seconds: false })}
                              </span>
                            )}
                          </div>
                          {source.last_error && (
                            <p className="mt-1.5 break-words rounded-md bg-rose-500/8 px-2 py-1 text-rose-600 text-xs dark:text-rose-400">
                              {source.last_error}
                            </p>
                          )}
                          {source.capabilities.length > 0 && (
                            <div className="mt-2 flex flex-wrap items-center gap-1.5">
                              <span className="mr-0.5 text-[10px] font-medium text-muted-foreground">
                                {planeText("能力", "Capabilities")}
                              </span>
                              {source.capabilities.map((capability) => {
                                const meta = capabilityStateMeta(capability.state);
                                const label = capabilityLabel(capability.key, capability.key);
                                return (
                                  <span
                                    key={capability.key}
                                    title={capability.last_error || `${label} · ${meta.label}`}
                                    className={cn(
                                      "inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[10px]",
                                      meta.badge,
                                    )}
                                  >
                                    <span className={cn("size-1.5 shrink-0 rounded-full", meta.dot)} />
                                    <span>{label}</span>
                                    <span className="opacity-60">·</span>
                                    <span className="opacity-80">{meta.label}</span>
                                  </span>
                                );
                              })}
                            </div>
                          )}
                        </div>
                        <div className="flex flex-wrap items-center justify-end gap-1.5">
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 px-2 text-xs"
                            onClick={() => void loadRuns(source)}
                          >
                            <HistoryIcon className="size-3.5" />
                            {planeText("历史", "History")}
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 px-2 text-xs"
                            onClick={() => openEdit(source)}
                            disabled={!canManage || busy}
                          >
                            <PencilIcon className="size-3.5" />
                            {planeText("编辑", "Edit")}
                          </Button>
                        </div>
                      </div>

                      <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t pt-3">
                        {!isInternal && (
                          <>
                            <Button
                              variant="outline"
                              size="sm"
                              className="h-8 text-xs"
                              disabled={!canManage || busy || !source.credential_configured}
                              onClick={() => void testSource(source)}
                            >
                              {busy ? (
                                <Loader2Icon className="size-3.5 animate-spin" />
                              ) : (
                                <ShieldCheckIcon className="size-3.5" />
                              )}
                              {planeText("测试连接", "Test")}
                            </Button>
                            <Button
                              size="sm"
                              className="h-8 text-xs"
                              disabled={
                                !canManage ||
                                busy ||
                                !source.credential_configured ||
                                !source.enabled ||
                                source.status === "syncing"
                              }
                              onClick={() => void syncSource(source, "incremental")}
                            >
                              {busy ? (
                                <Loader2Icon className="size-3.5 animate-spin" />
                              ) : (
                                <PlayIcon className="size-3.5" />
                              )}
                              {planeText("同步", "Sync")}
                            </Button>
                            <Button
                              variant="outline"
                              size="sm"
                              className="h-8 text-xs"
                              disabled={
                                !canManage ||
                                busy ||
                                !source.credential_configured ||
                                !source.enabled ||
                                source.status === "syncing"
                              }
                              onClick={() => void syncSource(source, "full")}
                            >
                              <ZapIcon className="size-3.5" />
                              {planeText("全量同步", "Full sync")}
                            </Button>
                          </>
                        )}
                        {isInternal && (
                          <span className="text-muted-foreground text-[11px]">
                            {planeText(
                              "由内网扫描任务自动写入，无需手动同步。",
                              "Populated automatically by intranet scan jobs; no manual sync required.",
                            )}
                          </span>
                        )}
                        <Button
                          variant="ghost"
                          size="sm"
                          className="ml-auto h-8 text-xs"
                          disabled={!canManage || busy || source.status === "syncing"}
                          onClick={() => void toggleSource(source)}
                        >
                          {source.enabled ? planeText("停用", "Disable") : planeText("启用", "Enable")}
                        </Button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}

            {runsFor && (
              <div className="mt-5 rounded-xl border border-border/70 bg-muted/15 p-3">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <HistoryIcon className="size-3.5 text-muted-foreground" />
                    <span className="truncate font-medium text-xs">
                      {planeText("同步历史 · ", "Sync history · ")}
                      {runsFor.name}
                    </span>
                  </div>
                  <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => void loadRuns(runsFor)}>
                    <RefreshCwIcon className={cn("size-3", runsLoading && "animate-spin")} />
                  </Button>
                </div>
                {runsLoading && runs.length === 0 ? (
                  <div className="space-y-2">
                    <Skeleton className="h-10 w-full rounded-lg" />
                    <Skeleton className="h-10 w-full rounded-lg" />
                  </div>
                ) : runs.length === 0 ? (
                  <p className="py-4 text-center text-muted-foreground text-xs">
                    {planeText("暂无同步记录", "No sync runs yet")}
                  </p>
                ) : (
                  <div className="space-y-1.5">
                    {runs.map((run) => (
                      <div
                        key={run.id}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border/60 bg-background/70 px-2.5 py-2 text-xs"
                      >
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge variant="outline" className="font-normal text-[10px]">
                            {run.mode}
                          </Badge>
                          <Badge variant="outline" className={cn("font-normal text-[10px]", statusTone(run.status))}>
                            {statusLabel(run.status)}
                          </Badge>
                          <span className="text-muted-foreground">
                            {formatShortDateTime(run.started_at, { seconds: true })}
                          </span>
                          {run.duration_ms > 0 && (
                            <span className="text-muted-foreground tabular-nums">
                              {(run.duration_ms / 1000).toFixed(1)}s
                            </span>
                          )}
                        </div>
                        {run.error && (
                          <span className="w-full break-words text-rose-600 text-[11px] dark:text-rose-400">
                            {run.error}
                          </span>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </TabsContent>

          {plane === "intranet" && (
            <TabsContent value="scopes" className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
              <div className="mb-3 flex items-center justify-between gap-2">
                <span className="text-muted-foreground text-xs">
                  {planeText(
                    "网络作用域是私有 IP 归属与历史关联的边界；扫描自动生成的临时作用域需人工确认。",
                    "Network scopes bound private-IP attribution and history. Provisional scopes created by scans need confirmation.",
                  )}
                </span>
                <Button size="sm" onClick={openScopeCreate} disabled={!canManage}>
                  <PlusIcon className="size-3.5" />
                  {planeText("新建作用域", "New scope")}
                </Button>
              </div>
              {scopesLoading && scopes.length === 0 ? (
                <div className="space-y-2">
                  <Skeleton className="h-20 w-full rounded-xl" />
                  <Skeleton className="h-20 w-full rounded-xl" />
                </div>
              ) : scopes.length === 0 ? (
                <div className="rounded-xl border border-dashed px-5 py-10 text-center text-muted-foreground text-xs">
                  {planeText("尚未建立网络作用域", "No network scope yet")}
                </div>
              ) : (
                <div className="space-y-3">
                  {scopes.map((scope) => (
                    <div key={scope.id} className="rounded-xl border border-border/70 bg-card p-3.5">
                      <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="truncate font-medium text-sm">{scope.name}</span>
                            <Badge variant="outline" className="font-normal text-[10px]">
                              {scope.scope_kind}
                            </Badge>
                            <Badge
                              variant="outline"
                              className={cn("font-normal text-[10px]", statusTone(scope.status))}
                            >
                              {statusLabel(scope.status)}
                            </Badge>
                            {scope.provisional && (
                              <Badge
                                variant="outline"
                                className="border-amber-500/25 bg-amber-500/8 font-normal text-[10px] text-amber-700 dark:text-amber-400"
                              >
                                {planeText("临时", "Provisional")}
                              </Badge>
                            )}
                          </div>
                          <div className="mt-2 flex flex-wrap gap-1">
                            {scope.cidrs.map((cidr) => (
                              <Badge key={cidr} variant="outline" className="font-mono font-normal text-[10px]">
                                {cidr}
                              </Badge>
                            ))}
                          </div>
                          {scope.source_kind && (
                            <p className="mt-1.5 text-muted-foreground text-[11px]">
                              {planeText("来源：", "Source: ")}
                              {sourceLabel(scope.source_kind)}
                            </p>
                          )}
                        </div>
                        <div className="flex flex-wrap items-center justify-end gap-1.5">
                          {scope.provisional || scope.status === "needs_confirmation" ? (
                            <Button
                              size="sm"
                              className="h-8 text-xs"
                              disabled={!canManage || scopeSaving}
                              onClick={() => void confirmScope(scope)}
                            >
                              <CheckCircle2Icon className="size-3.5" />
                              {planeText("确认", "Confirm")}
                            </Button>
                          ) : null}
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 px-2 text-xs"
                            disabled={!canManage}
                            onClick={() => openScopeEdit(scope)}
                          >
                            <PencilIcon className="size-3.5" />
                            {planeText("编辑", "Edit")}
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 px-2 text-xs"
                            disabled={!canManage || scopeOwnerSaving}
                            onClick={() => openScopeReassign(scope)}
                          >
                            <Building2Icon className="size-3.5" />
                            {planeText("调整归属", "Change owner")}
                          </Button>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </TabsContent>
          )}
        </Tabs>
      </SheetContent>

      <Dialog open={formOpen} onOpenChange={setFormOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>
              {editing ? planeText("编辑数据源", "Edit source") : planeText("新增数据源", "Add source")}
            </DialogTitle>
            <DialogDescription>
              {planeText(
                "凭据只写不回显，保存后由服务端加密存储；测试与同步均需先保存凭据。",
                "Credentials are write-only and encrypted server-side. Save them before testing or syncing.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <label htmlFor="asset-plane-source-kind" className="space-y-1.5 text-xs">
                <span className="font-medium">{planeText("来源类型", "Source kind")}</span>
                <NativeSelect
                  id="asset-plane-source-kind"
                  value={form.sourceKind}
                  disabled={Boolean(editing)}
                  onChange={(event) => setForm((prev) => ({ ...prev, sourceKind: event.target.value as SourceKind }))}
                >
                  {plane === "intranet" && <NativeSelectOption value="ad_directory">AD Directory</NativeSelectOption>}
                  {plane === "cloud" && (
                    <NativeSelectOption value="entra_directory">Entra Directory</NativeSelectOption>
                  )}
                  {plane === "intranet" && <NativeSelectOption value="internal_scan">Internal Scan</NativeSelectOption>}
                </NativeSelect>
              </label>
              <label htmlFor="asset-plane-source-name" className="space-y-1.5 text-xs">
                <span className="font-medium">{planeText("显示名称", "Display name")}</span>
                <Input
                  id="asset-plane-source-name"
                  value={form.name}
                  onChange={(event) => setForm((prev) => ({ ...prev, name: event.target.value }))}
                  placeholder={planeText("可选，默认按类型生成", "Optional; generated by kind")}
                />
              </label>
            </div>

            {form.sourceKind === "ad_directory" && (
              <div className="space-y-3 rounded-xl border border-border/70 bg-muted/10 p-3">
                <div className="text-muted-foreground text-xs font-medium">
                  {planeText("AD 连接配置", "AD connection")}
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <label htmlFor="asset-plane-ad-url" className="space-y-1.5 text-xs">
                    <span className="font-medium">LDAPS URL</span>
                    <Input
                      id="asset-plane-ad-url"
                      value={form.url}
                      onChange={(event) => setForm((prev) => ({ ...prev, url: event.target.value }))}
                      placeholder="ldaps://dc01.example.local:636"
                    />
                  </label>
                  <label htmlFor="asset-plane-ad-base-dn" className="space-y-1.5 text-xs">
                    <span className="font-medium">Base DN</span>
                    <Input
                      id="asset-plane-ad-base-dn"
                      value={form.baseDn}
                      onChange={(event) => setForm((prev) => ({ ...prev, baseDn: event.target.value }))}
                      placeholder="DC=example,DC=local"
                    />
                  </label>
                  <label htmlFor="asset-plane-ad-bind-dn" className="space-y-1.5 text-xs">
                    <span className="font-medium">Bind DN</span>
                    <Input
                      id="asset-plane-ad-bind-dn"
                      value={form.bindDn}
                      onChange={(event) => setForm((prev) => ({ ...prev, bindDn: event.target.value }))}
                      placeholder="CN=readonly,OU=Service,DC=example,DC=local"
                    />
                  </label>
                  <label htmlFor="asset-plane-ad-password" className="space-y-1.5 text-xs">
                    <span className="font-medium">
                      {planeText("Bind 密码", "Bind password")}
                      {editing?.credential_configured && (
                        <span className="ml-1 font-normal text-muted-foreground">
                          {planeText("（留空则保持）", "(blank keeps saved)")}
                        </span>
                      )}
                    </span>
                    <Input
                      id="asset-plane-ad-password"
                      type="password"
                      autoComplete="new-password"
                      value={form.password}
                      onChange={(event) => setForm((prev) => ({ ...prev, password: event.target.value }))}
                    />
                  </label>
                  <label htmlFor="asset-plane-ad-server-name" className="space-y-1.5 text-xs">
                    <span className="font-medium">TLS Server Name</span>
                    <Input
                      id="asset-plane-ad-server-name"
                      value={form.serverName}
                      onChange={(event) => setForm((prev) => ({ ...prev, serverName: event.target.value }))}
                      placeholder={planeText("可选，证书 SAN 校验", "Optional; TLS cert SAN")}
                    />
                  </label>
                  <label htmlFor="asset-plane-ad-timeout" className="space-y-1.5 text-xs">
                    <span className="font-medium">{planeText("超时（秒）", "Timeout (s)")}</span>
                    <Input
                      id="asset-plane-ad-timeout"
                      type="number"
                      min={3}
                      max={120}
                      value={form.adTimeout}
                      onChange={(event) => setForm((prev) => ({ ...prev, adTimeout: event.target.value }))}
                    />
                  </label>
                  <label htmlFor="asset-plane-ad-max-entries" className="space-y-1.5 text-xs">
                    <span className="font-medium">{planeText("最大条目数", "Max entries")}</span>
                    <Input
                      id="asset-plane-ad-max-entries"
                      type="number"
                      min={1}
                      max={500000}
                      value={form.maxEntries}
                      onChange={(event) => setForm((prev) => ({ ...prev, maxEntries: event.target.value }))}
                    />
                  </label>
                  <div className="flex items-center gap-2 pt-5 text-xs">
                    <Checkbox
                      id="asset-plane-ad-resolve-dns"
                      checked={form.resolveDns}
                      onCheckedChange={(checked) => setForm((prev) => ({ ...prev, resolveDns: checked === true }))}
                    />
                    <label htmlFor="asset-plane-ad-resolve-dns">
                      {planeText("解析域控 DNS 地址", "Resolve DC DNS names")}
                    </label>
                  </div>
                  <div className="grid gap-2 pt-1 sm:col-span-2 sm:grid-cols-3">
                    {(
                      [
                        ["collectAcl", planeText("ACL 与委派", "ACL & delegation")],
                        ["collectAdcs", planeText("ADCS 证书服务", "ADCS")],
                        ["collectOuGpo", planeText("OU 与 GPO", "OU & GPO")],
                      ] as const
                    ).map(([key, label]) => (
                      <label key={key} htmlFor={`asset-plane-ad-${key}`} className="flex items-center gap-2 text-xs">
                        <Checkbox
                          id={`asset-plane-ad-${key}`}
                          checked={form[key]}
                          onCheckedChange={(checked) => setForm((prev) => ({ ...prev, [key]: checked === true }))}
                        />
                        <span>{label}</span>
                      </label>
                    ))}
                  </div>
                </div>
                <label htmlFor="asset-plane-ad-ca-cert" className="block space-y-1.5 text-xs">
                  <span className="font-medium">
                    {planeText("自定义 CA 证书（PEM，可选）", "Custom CA certificate (PEM, optional)")}
                  </span>
                  <Textarea
                    id="asset-plane-ad-ca-cert"
                    rows={3}
                    value={form.caCertPem}
                    onChange={(event) => setForm((prev) => ({ ...prev, caCertPem: event.target.value }))}
                    placeholder="-----BEGIN CERTIFICATE-----"
                    className="font-mono text-[11px]"
                  />
                </label>
              </div>
            )}

            {form.sourceKind === "entra_directory" && (
              <div className="space-y-3 rounded-xl border border-border/70 bg-muted/10 p-3">
                <div className="text-muted-foreground text-xs font-medium">
                  {planeText("Microsoft Graph 连接配置", "Microsoft Graph connection")}
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <label htmlFor="asset-plane-entra-tenant-id" className="space-y-1.5 text-xs">
                    <span className="font-medium">Tenant ID</span>
                    <Input
                      id="asset-plane-entra-tenant-id"
                      value={form.tenantId}
                      onChange={(event) => setForm((prev) => ({ ...prev, tenantId: event.target.value }))}
                      placeholder="00000000-0000-0000-0000-000000000000"
                    />
                  </label>
                  <label htmlFor="asset-plane-entra-client-id" className="space-y-1.5 text-xs">
                    <span className="font-medium">Client ID</span>
                    <Input
                      id="asset-plane-entra-client-id"
                      value={form.clientId}
                      onChange={(event) => setForm((prev) => ({ ...prev, clientId: event.target.value }))}
                      placeholder="Application (client) ID"
                    />
                  </label>
                  <label htmlFor="asset-plane-entra-environment" className="space-y-1.5 text-xs">
                    <span className="font-medium">{planeText("云环境", "Cloud environment")}</span>
                    <NativeSelect
                      id="asset-plane-entra-environment"
                      value={form.cloudEnvironment}
                      onChange={(event) =>
                        setForm((prev) => ({
                          ...prev,
                          cloudEnvironment: event.target.value as SourceFormState["cloudEnvironment"],
                        }))
                      }
                    >
                      <NativeSelectOption value="global">Global</NativeSelectOption>
                      <NativeSelectOption value="usgovernment">US Government</NativeSelectOption>
                      <NativeSelectOption value="china">China (21Vianet)</NativeSelectOption>
                    </NativeSelect>
                  </label>
                  <label htmlFor="asset-plane-entra-timeout" className="space-y-1.5 text-xs">
                    <span className="font-medium">{planeText("超时（秒）", "Timeout (s)")}</span>
                    <Input
                      id="asset-plane-entra-timeout"
                      type="number"
                      min={5}
                      max={180}
                      value={form.entraTimeout}
                      onChange={(event) => setForm((prev) => ({ ...prev, entraTimeout: event.target.value }))}
                    />
                  </label>
                  <label htmlFor="asset-plane-entra-client-secret" className="space-y-1.5 text-xs sm:col-span-2">
                    <span className="font-medium">
                      Client Secret
                      {editing?.credential_configured && (
                        <span className="ml-1 font-normal text-muted-foreground">
                          {planeText("（留空则保持）", "(blank keeps saved)")}
                        </span>
                      )}
                    </span>
                    <Input
                      id="asset-plane-entra-client-secret"
                      type="password"
                      autoComplete="new-password"
                      value={form.clientSecret}
                      onChange={(event) => setForm((prev) => ({ ...prev, clientSecret: event.target.value }))}
                    />
                  </label>
                </div>
                <details className="rounded-lg border border-border/70 bg-background/60 p-2.5 text-xs">
                  <summary className="cursor-pointer font-medium">
                    {planeText("或使用客户端证书认证", "Or authenticate with a client certificate")}
                  </summary>
                  <div className="mt-3 space-y-3">
                    <label htmlFor="asset-plane-entra-client-cert" className="block space-y-1.5">
                      <span>客户端证书（PEM）</span>
                      <Textarea
                        id="asset-plane-entra-client-cert"
                        rows={3}
                        value={form.clientCertPem}
                        onChange={(event) => setForm((prev) => ({ ...prev, clientCertPem: event.target.value }))}
                        className="font-mono text-[11px]"
                      />
                    </label>
                    <label htmlFor="asset-plane-entra-client-key" className="block space-y-1.5">
                      <span>客户端私钥（PEM，RSA）</span>
                      <Textarea
                        id="asset-plane-entra-client-key"
                        rows={3}
                        value={form.clientKeyPem}
                        onChange={(event) => setForm((prev) => ({ ...prev, clientKeyPem: event.target.value }))}
                        className="font-mono text-[11px]"
                      />
                    </label>
                  </div>
                </details>
                <div className="grid gap-2 sm:grid-cols-2">
                  {(
                    [
                      ["collectPim", planeText("PIM 特权身份", "PIM privileged identities")],
                      ["collectCA", planeText("条件访问策略", "Conditional Access")],
                      ["collectRBAC", planeText("Azure RBAC", "Azure RBAC")],
                      ["collectIntune", planeText("Intune 设备合规", "Intune compliance")],
                      ["collectAppGrants", planeText("应用权限授权", "App permission grants")],
                      ["collectFederation", planeText("联合与混合同步", "Federation & hybrid sync")],
                      ["collectExternalTenants", planeText("外部租户", "External tenants")],
                    ] as const
                  ).map(([key, label]) => (
                    <label key={key} htmlFor={`asset-plane-entra-${key}`} className="flex items-center gap-2 text-xs">
                      <Checkbox
                        id={`asset-plane-entra-${key}`}
                        checked={form[key]}
                        onCheckedChange={(checked) => setForm((prev) => ({ ...prev, [key]: checked === true }))}
                      />
                      <span>{label}</span>
                    </label>
                  ))}
                </div>
              </div>
            )}

            {form.sourceKind === "internal_scan" && (
              <p className="rounded-lg border border-dashed bg-muted/10 px-3 py-2.5 text-muted-foreground text-xs">
                {planeText(
                  "内网扫描数据源由内网扫描任务自动创建与更新，无需凭据。",
                  "The internal scan source is created and updated by intranet scan jobs; no credentials required.",
                )}
              </p>
            )}

            <div className="grid gap-3 sm:grid-cols-2">
              <label htmlFor="asset-plane-source-sync-interval" className="space-y-1.5 text-xs">
                <span className="font-medium">
                  {planeText("自动同步周期（分钟，0=关闭）", "Sync interval (min, 0=off)")}
                </span>
                <Input
                  id="asset-plane-source-sync-interval"
                  type="number"
                  min={0}
                  max={43200}
                  value={form.syncInterval}
                  onChange={(event) => setForm((prev) => ({ ...prev, syncInterval: event.target.value }))}
                />
              </label>
              <label htmlFor="asset-plane-source-key" className="space-y-1.5 text-xs">
                <span className="font-medium">{planeText("Source Key", "Source key")}</span>
                <Input
                  id="asset-plane-source-key"
                  value={form.sourceKey}
                  onChange={(event) => setForm((prev) => ({ ...prev, sourceKey: event.target.value }))}
                  placeholder={planeText("可选，默认自动生成", "Optional; auto-generated")}
                />
              </label>
            </div>
            <div className="flex flex-wrap items-center gap-4">
              <label htmlFor="asset-plane-source-enabled" className="flex items-center gap-2 text-xs">
                <Checkbox
                  id="asset-plane-source-enabled"
                  checked={form.enabled}
                  onCheckedChange={(checked) => setForm((prev) => ({ ...prev, enabled: checked === true }))}
                />
                <span>{planeText("启用数据源", "Enable source")}</span>
              </label>
              {editing && form.sourceKind !== "internal_scan" && editing.credential_configured && (
                <label
                  htmlFor="asset-plane-source-clear-credentials"
                  className="flex items-center gap-2 text-xs text-rose-600 dark:text-rose-400"
                >
                  <Checkbox
                    id="asset-plane-source-clear-credentials"
                    checked={form.clearCredentials}
                    onCheckedChange={(checked) => setForm((prev) => ({ ...prev, clearCredentials: checked === true }))}
                  />
                  <span>{planeText("清除已保存凭据", "Clear saved credentials")}</span>
                </label>
              )}
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setFormOpen(false)} disabled={saving}>
              {planeText("取消", "Cancel")}
            </Button>
            <Button onClick={() => void saveSource()} disabled={saving || !canManage}>
              {saving && <Loader2Icon className="size-3.5 animate-spin" />}
              {editing ? planeText("保存修改", "Save changes") : planeText("创建数据源", "Create source")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={scopeDialogOpen} onOpenChange={setScopeDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {editingScope
                ? planeText("编辑网络作用域", "Edit network scope")
                : planeText("新建网络作用域", "New network scope")}
            </DialogTitle>
            <DialogDescription>
              {planeText(
                "同一 CIDR 在不同企业或作用域下独立保存，不会仅凭私有 IP 自动合并。",
                "CIDRs are retained independently per company/scope; private IPs are never merged across scopes automatically.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label htmlFor="asset-plane-scope-name" className="block space-y-1.5 text-xs">
              <span className="font-medium">{planeText("名称", "Name")}</span>
              <Input
                id="asset-plane-scope-name"
                value={scopeName}
                onChange={(event) => setScopeName(event.target.value)}
                placeholder="HQ / Shanghai Office"
              />
            </label>
            <div className="grid gap-3 sm:grid-cols-2">
              <label htmlFor="asset-plane-scope-kind" className="space-y-1.5 text-xs">
                <span className="font-medium">{planeText("作用域类型", "Scope kind")}</span>
                <NativeSelect
                  id="asset-plane-scope-kind"
                  value={scopeKind}
                  onChange={(event) => setScopeKind(event.target.value)}
                >
                  <NativeSelectOption value="manual">Manual</NativeSelectOption>
                  <NativeSelectOption value="site">Site</NativeSelectOption>
                  <NativeSelectOption value="vlan">VLAN</NativeSelectOption>
                  <NativeSelectOption value="vrf">VRF</NativeSelectOption>
                  <NativeSelectOption value="scan_source">Scan source</NativeSelectOption>
                  <NativeSelectOption value="unknown">Unknown</NativeSelectOption>
                </NativeSelect>
              </label>
              <label htmlFor="asset-plane-scope-status" className="space-y-1.5 text-xs">
                <span className="font-medium">{planeText("状态", "Status")}</span>
                <NativeSelect
                  id="asset-plane-scope-status"
                  value={scopeStatus}
                  onChange={(event) => setScopeStatus(event.target.value)}
                >
                  <NativeSelectOption value="active">Active</NativeSelectOption>
                  <NativeSelectOption value="needs_confirmation">Needs confirmation</NativeSelectOption>
                  <NativeSelectOption value="archived">Archived</NativeSelectOption>
                </NativeSelect>
              </label>
            </div>
            <label htmlFor="asset-plane-scope-cidrs" className="block space-y-1.5 text-xs">
              <span className="font-medium">{planeText("CIDR（每行一个）", "CIDRs (one per line)")}</span>
              <Textarea
                id="asset-plane-scope-cidrs"
                rows={4}
                value={scopeCidrs}
                onChange={(event) => setScopeCidrs(event.target.value)}
                placeholder={"10.0.0.0/24\n10.10.0.0/16"}
                className="font-mono text-[11px]"
              />
            </label>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setScopeDialogOpen(false)} disabled={scopeSaving}>
              {planeText("取消", "Cancel")}
            </Button>
            <Button onClick={() => void saveScope()} disabled={scopeSaving || !canManage}>
              {scopeSaving && <Loader2Icon className="size-3.5 animate-spin" />}
              {editingScope ? planeText("保存修改", "Save changes") : planeText("创建作用域", "Create scope")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={Boolean(reassignScope)}
        onOpenChange={(nextOpen) => {
          if (!scopeOwnerSaving && !nextOpen) setReassignScope(null);
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{planeText("调整网段归属", "Change network scope owner")}</DialogTitle>
            <DialogDescription>
              {planeText(
                "该网段下的内网主机、地址与关联对象会一起迁移，并写入审计记录。目标归属若已有同名主机会整体拒绝，不会覆盖数据。",
                "Intranet hosts, addresses and related objects under this scope move together and are audited. If the target already contains the same host, the whole change is refused instead of overwriting data.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            {reassignScope && (
              <div className="rounded-lg border bg-muted/20 px-3 py-2.5">
                <div className="font-medium text-sm">{reassignScope.name}</div>
                <div className="mt-1 flex flex-wrap gap-1">
                  {reassignScope.cidrs.map((cidr) => (
                    <Badge key={cidr} variant="outline" className="font-mono font-normal text-[10px]">
                      {cidr}
                    </Badge>
                  ))}
                </div>
              </div>
            )}
            <div className="rounded-lg border bg-muted/20 px-3 py-2 text-sm">
              <span className="text-muted-foreground">{planeText("当前归属：", "Current owner: ")}</span>
              <span className="font-medium">{currentScopeOwnerLabel}</span>
            </div>
            <div className="space-y-1.5">
              <span className="text-muted-foreground text-xs">{planeText("目标归属", "Target owner")}</span>
              <NativeSelect
                className="w-full"
                value={scopeOwnerTarget}
                onChange={(event) => setScopeOwnerTarget(event.target.value)}
              >
                {availableCompanies
                  .filter((company) => `company:${company.id}` !== ownerScope)
                  .map((company) => (
                    <NativeSelectOption key={company.id} value={`company:${company.id}`}>
                      {company.name}
                    </NativeSelectOption>
                  ))}
              </NativeSelect>
            </div>
            {ownerScope === "unassigned" && availableCompanies.length === 0 && (
              <p className="text-amber-600 text-xs dark:text-amber-400">
                {planeText("还没有可归属的企业，请先创建企业。", "No companies exist yet. Create a company first.")}
              </p>
            )}
            <p className="rounded-lg border border-amber-500/25 bg-amber-500/8 px-3 py-2 text-amber-800 text-xs leading-relaxed dark:text-amber-300">
              {planeText(
                "如该网段仍被扫描计划或运行中的扫描作业引用，需要先解除绑定后再调整归属。",
                "If this scope is still used by scan schedules or active jobs, detach those bindings before changing ownership.",
              )}
            </p>
          </div>
          <DialogFooter>
            <Button variant="outline" disabled={scopeOwnerSaving} onClick={() => setReassignScope(null)}>
              {planeText("取消", "Cancel")}
            </Button>
            <Button
              disabled={scopeOwnerSaving || !scopeOwnerTarget || scopeOwnerTarget === ownerScope}
              onClick={() => void confirmScopeReassign()}
            >
              {scopeOwnerSaving && <Loader2Icon className="size-3.5 animate-spin" />}
              {scopeOwnerSaving ? planeText("处理中…", "Updating…") : planeText("确认调整", "Update owner")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Sheet>
  );
}
