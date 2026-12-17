import {
  BoxesIcon,
  Building2Icon,
  CableIcon,
  CloudIcon,
  GlobeIcon,
  LaptopIcon,
  LayoutDashboardIcon,
  type LucideIcon,
  RouteIcon,
  ServerIcon,
  ShieldCheckIcon,
  UsersIcon,
} from "lucide-react";

import type { AssetPlaneCapability, AssetPlaneCapabilityState, AssetPlaneKind, AssetPlaneOverview } from "@/lib/types";

import { planeText } from "./asset-plane-i18n";

export type PlaneType = {
  key: string;
  label: string;
  icon: LucideIcon;
};

export type PlaneSummaryCard = {
  key: string;
  label: string;
  value: number;
  detail: string;
  icon: LucideIcon;
  tone: string;
  capabilityState: AssetPlaneCapabilityState;
  nextType: string;
};

export const INTRANET_TYPES: PlaneType[] = [
  { key: "overview", label: planeText("总览", "Overview"), icon: LayoutDashboardIcon },
  { key: "host", label: planeText("主机", "Hosts"), icon: ServerIcon },
  { key: "ad_domain", label: planeText("AD域", "AD domains"), icon: Building2Icon },
  { key: "identity", label: planeText("身份", "Identities"), icon: UsersIcon },
  { key: "service", label: planeText("服务", "Services"), icon: CableIcon },
  { key: "app", label: planeText("应用", "Apps"), icon: GlobeIcon },
  { key: "endpoint", label: planeText("接口", "Endpoints"), icon: RouteIcon },
];

export const CLOUD_TYPES: PlaneType[] = [
  { key: "overview", label: planeText("总览", "Overview"), icon: LayoutDashboardIcon },
  { key: "aad_tenant", label: planeText("AAD租户", "AAD tenants"), icon: CloudIcon },
  { key: "identity_principal", label: planeText("身份主体", "Identity principals"), icon: UsersIcon },
  { key: "app_sp", label: planeText("应用与服务主体", "Apps & service principals"), icon: GlobeIcon },
  { key: "device", label: planeText("设备", "Devices"), icon: LaptopIcon },
];

export const JOIN_STATE_LABELS: Record<string, string> = {
  ad_domain: planeText("已加入 AD 域", "AD domain"),
  entra_hybrid: planeText("Entra 混合加入", "Entra hybrid"),
  entra_joined: planeText("Entra 加入", "Entra joined"),
  entra_registered: planeText("Entra 注册", "Entra registered"),
  workgroup: planeText("工作组", "Workgroup"),
  standalone: planeText("独立主机", "Standalone"),
  unknown: planeText("未知", "Unknown"),
};

export const CAPABILITY_LABELS: Record<string, string> = {
  ad_directory: planeText("AD 目录", "AD directory"),
  ad_acl: planeText("ACL 与委派", "ACL & delegation"),
  ad_adcs: planeText("ADCS 证书服务", "ADCS"),
  ad_ou_gpo: planeText("OU 与 GPO", "OU & GPO"),
  internal_scan: planeText("内网扫描", "Internal scan"),
  entra_directory: planeText("Entra 目录", "Entra directory"),
  entra_pim: planeText("PIM 特权身份", "Privileged Identity Management"),
  entra_conditional_access: planeText("条件访问", "Conditional Access"),
  entra_rbac: planeText("Azure RBAC", "Azure RBAC"),
  entra_app_grants: planeText("应用权限授权", "App permission grants"),
  entra_federation: planeText("联合与混合同步", "Federation & hybrid sync"),
  entra_external_tenants: planeText("外部租户", "External tenants"),
  entra_intune: planeText("Intune 设备合规", "Intune / device compliance"),
};

export const CAPABILITY_STATE_META: Record<AssetPlaneCapabilityState, { label: string; dot: string; badge: string }> = {
  not_configured: {
    label: planeText("未配置", "Not configured"),
    dot: "bg-muted-foreground/45",
    badge: "border-border bg-muted/35 text-muted-foreground",
  },
  configured_not_synced: {
    label: planeText("已配置 · 待同步", "Configured, not synced"),
    dot: "bg-amber-500",
    badge: "border-amber-500/25 bg-amber-500/8 text-amber-700 dark:text-amber-400",
  },
  syncing: {
    label: planeText("同步中", "Syncing"),
    dot: "bg-sky-500 animate-pulse",
    badge: "border-sky-500/25 bg-sky-500/8 text-sky-700 dark:text-sky-400",
  },
  ready: {
    label: planeText("正常", "Ready"),
    dot: "bg-emerald-500",
    badge: "border-emerald-500/25 bg-emerald-500/8 text-emerald-700 dark:text-emerald-400",
  },
  empty: {
    label: planeText("已同步 · 无数据", "Synced, no data"),
    dot: "bg-slate-400",
    badge: "border-border bg-muted/35 text-muted-foreground",
  },
  stale: {
    label: planeText("已过期", "Stale"),
    dot: "bg-amber-500",
    badge: "border-amber-500/25 bg-amber-500/8 text-amber-700 dark:text-amber-400",
  },
  error: {
    label: planeText("异常", "Error"),
    dot: "bg-rose-500",
    badge: "border-rose-500/25 bg-rose-500/8 text-rose-700 dark:text-rose-400",
  },
  disabled: {
    label: planeText("已停用", "Disabled"),
    dot: "bg-muted-foreground/45",
    badge: "border-border bg-muted/35 text-muted-foreground",
  },
  unsupported: {
    label: planeText("不支持", "Unsupported"),
    dot: "bg-muted-foreground/45",
    badge: "border-border bg-muted/35 text-muted-foreground",
  },
};

export const SOURCE_LABELS: Record<string, string> = {
  internal_scan: planeText("内网扫描", "Internal scan"),
  ad_directory: planeText("AD 目录", "AD directory"),
  entra_directory: planeText("Entra 目录", "Entra directory"),
  ad: planeText("AD 目录", "AD directory"),
  local: planeText("本地", "Local"),
  dhcp_lease: planeText("DHCP 租约", "DHCP lease"),
  manual: planeText("手动", "Manual"),
  import: planeText("导入", "Import"),
  scan: planeText("扫描", "Scan"),
  agent: planeText("Agent", "Agent"),
  system: planeText("系统", "System"),
};

export function planeTypes(plane: AssetPlaneKind): PlaneType[] {
  return plane === "intranet" ? INTRANET_TYPES : CLOUD_TYPES;
}

export function planeTypeLabel(plane: AssetPlaneKind, kind: string): string {
  return planeTypes(plane).find((item) => item.key === kind)?.label ?? kind;
}

export function planeTypeIcon(plane: AssetPlaneKind, kind: string): LucideIcon {
  return planeTypes(plane).find((item) => item.key === kind)?.icon ?? BoxesIcon;
}

export function joinStateLabel(value?: string): string {
  if (!value) return "";
  return JOIN_STATE_LABELS[value] ?? value;
}

export function sourceLabel(value: string): string {
  return SOURCE_LABELS[value] ?? value;
}

export function capabilityLabel(key: string, fallback: string): string {
  return CAPABILITY_LABELS[key] ?? fallback;
}

export function capabilityStateMeta(state: AssetPlaneCapabilityState) {
  return CAPABILITY_STATE_META[state] ?? CAPABILITY_STATE_META.not_configured;
}

export function isCapabilityConfigured(capability?: AssetPlaneCapability): boolean {
  if (!capability) return false;
  return !["not_configured", "unsupported", "disabled"].includes(capability.state);
}

export function hasConfiguredCapability(capabilities: AssetPlaneCapability[], keys: string[]): boolean {
  return keys.some((key) => isCapabilityConfigured(capabilities.find((item) => item.key === key)));
}

export function isCapabilitySettled(state: AssetPlaneCapabilityState): boolean {
  return state === "ready" || state === "empty" || state === "stale";
}

export function capabilityRollup(capabilities: AssetPlaneCapability[], keys: string[]): AssetPlaneCapabilityState {
  const matched = capabilities.filter((item) => keys.includes(item.key));
  if (matched.length === 0) return "not_configured";
  const precedence: AssetPlaneCapabilityState[] = [
    "error",
    "syncing",
    "stale",
    "configured_not_synced",
    "ready",
    "empty",
    "disabled",
    "unsupported",
    "not_configured",
  ];
  return precedence.find((state) => matched.some((item) => item.state === state)) ?? "not_configured";
}

function capabilityStateFor(capabilities: AssetPlaneCapability[], key: string): AssetPlaneCapabilityState {
  return capabilities.find((item) => item.key === key)?.state ?? "not_configured";
}

function settledCapabilityState(capabilities: AssetPlaneCapability[], keys: string[]): AssetPlaneCapabilityState {
  const states = keys.map((key) => capabilityStateFor(capabilities, key));
  const settled = states.filter(isCapabilitySettled);
  if (settled.includes("ready")) return "ready";
  if (settled.includes("empty")) return "empty";
  if (settled.includes("stale")) return "stale";
  return capabilityRollup(capabilities, keys);
}

function adDirectoryNote(state: AssetPlaneCapabilityState): string {
  switch (state) {
    case "not_configured":
      return planeText("AD 目录未配置", "AD directory not configured");
    case "configured_not_synced":
      return planeText("AD 目录待同步", "AD directory pending sync");
    case "syncing":
      return planeText("AD 目录同步中", "AD directory syncing");
    case "error":
      return planeText("AD 目录异常", "AD directory error");
    case "stale":
      return planeText("AD 目录已过期", "AD directory stale");
    case "disabled":
      return planeText("AD 目录已停用", "AD directory disabled");
    case "unsupported":
      return planeText("AD 目录不支持", "AD directory unsupported");
    default:
      return planeText("AD 目录已同步", "AD directory synced");
  }
}

export function statusTone(status: string): string {
  switch (status) {
    case "ready":
    case "active":
    case "ok":
      return "border-emerald-500/25 bg-emerald-500/8 text-emerald-700 dark:text-emerald-400";
    case "syncing":
    case "configured_not_synced":
      return "border-sky-500/25 bg-sky-500/8 text-sky-700 dark:text-sky-400";
    case "stale":
    case "needs_confirmation":
      return "border-amber-500/25 bg-amber-500/8 text-amber-700 dark:text-amber-400";
    case "error":
      return "border-rose-500/25 bg-rose-500/8 text-rose-700 dark:text-rose-400";
    default:
      return "border-border bg-muted/35 text-muted-foreground";
  }
}

export function buildPlaneSummaryCards(plane: AssetPlaneKind, overview: AssetPlaneOverview | null): PlaneSummaryCard[] {
  const counts = overview?.counts ?? {};
  const capabilities = overview?.capabilities ?? [];
  const joinStates = overview?.join_states ?? {};

  if (plane === "intranet") {
    const domainHosts = joinStates.ad_domain ?? 0;
    const workgroupHosts = (joinStates.workgroup ?? 0) + (joinStates.standalone ?? 0);
    const hostState = settledCapabilityState(capabilities, ["internal_scan", "ad_directory"]);
    const adState = hostState;
    const identityState = hostState;
    const adDirectoryState = capabilityStateFor(capabilities, "ad_directory");
    const scanState = capabilityStateFor(capabilities, "internal_scan");
    const adSettled = isCapabilitySettled(adDirectoryState);
    const scanSettled = isCapabilitySettled(scanState);
    const directoryNote = adDirectoryNote(adDirectoryState);
    const hostDetail =
      domainHosts + workgroupHosts > 0 || adSettled
        ? planeText(
            `AD 域主机 ${domainHosts} · 工作组/独立 ${workgroupHosts}`,
            `AD hosts ${domainHosts} · workgroup/standalone ${workgroupHosts}`,
          )
        : scanSettled
          ? planeText(`内网扫描已完成 · ${directoryNote}`, `Internal scan completed · ${directoryNote}`)
          : planeText("AD 域主机 / 工作组与独立主机拆分", "AD hosts / workgroup and standalone split");
    return [
      {
        key: "host",
        label: planeText("内网主机", "Intranet hosts"),
        value: counts.host ?? 0,
        detail: hostDetail,
        icon: ServerIcon,
        tone: "bg-sky-500/10 text-sky-600",
        capabilityState: hostState,
        nextType: "host",
      },
      {
        key: "ad_domain",
        label: planeText("AD域", "AD domains"),
        value: counts.ad_domain ?? 0,
        detail: adSettled
          ? planeText("林 / 域边界与认证服务线索", "Forest/domain boundaries and auth services")
          : scanSettled
            ? planeText(`扫描发现的 AD 线索 · ${directoryNote}`, `AD clues from scan · ${directoryNote}`)
            : planeText("林 / 域边界与认证服务线索", "Forest/domain boundaries and auth services"),
        icon: Building2Icon,
        tone: "bg-violet-500/10 text-violet-600",
        capabilityState: adState,
        nextType: "ad_domain",
      },
      {
        key: "domain_controller",
        label: planeText("域控", "Domain controllers"),
        value: counts.domain_controller ?? 0,
        detail: adSettled
          ? planeText("主机关键角色子集", "Subset of hosts with DC role")
          : scanSettled
            ? planeText(`扫描主机角色子集 · ${directoryNote}`, `Scanned host role subset · ${directoryNote}`)
            : planeText("主机关键角色子集", "Subset of hosts with DC role"),
        icon: ShieldCheckIcon,
        tone: "bg-amber-500/10 text-amber-600",
        capabilityState: adState,
        nextType: "host",
      },
      {
        key: "identity",
        label: planeText("身份", "Identities"),
        value: counts.identity ?? 0,
        detail: adSettled
          ? planeText(
              `AD ${counts.ad_identity ?? 0} · 本地 ${counts.local_identity ?? 0}`,
              `AD ${counts.ad_identity ?? 0} · local ${counts.local_identity ?? 0}`,
            )
          : planeText(
              `${directoryNote} · 本地 ${counts.local_identity ?? 0}`,
              `${directoryNote} · local ${counts.local_identity ?? 0}`,
            ),
        icon: UsersIcon,
        tone: "bg-emerald-500/10 text-emerald-600",
        capabilityState: identityState,
        nextType: "identity",
      },
    ];
  }

  const entraState = capabilityRollup(capabilities, ["entra_directory"]);
  return [
    {
      key: "aad_tenant",
      label: planeText("AAD租户", "AAD tenants"),
      value: counts.aad_tenant ?? 0,
      detail: planeText("当前归属范围内已接入租户", "Connected tenants in scope"),
      icon: CloudIcon,
      tone: "bg-sky-500/10 text-sky-600",
      capabilityState: entraState,
      nextType: "aad_tenant",
    },
    {
      key: "identity_principal",
      label: planeText("身份主体", "Identity principals"),
      value: counts.identity_principal ?? 0,
      detail: planeText("用户 / 组 / 托管身份", "Users / groups / managed identities"),
      icon: UsersIcon,
      tone: "bg-emerald-500/10 text-emerald-600",
      capabilityState: entraState,
      nextType: "identity_principal",
    },
    {
      key: "app_sp",
      label: planeText("应用与服务主体", "Apps & service principals"),
      value: counts.app_sp ?? 0,
      detail: planeText("按租户归一的应用实例", "Application instances normalized per tenant"),
      icon: GlobeIcon,
      tone: "bg-amber-500/10 text-amber-600",
      capabilityState: entraState,
      nextType: "app_sp",
    },
    {
      key: "device",
      label: planeText("设备", "Devices"),
      value: counts.device ?? 0,
      detail: planeText("Entra 加入 / 注册 / 混合加入", "Entra joined / registered / hybrid"),
      icon: LaptopIcon,
      tone: "bg-violet-500/10 text-violet-600",
      capabilityState: entraState,
      nextType: "device",
    },
  ];
}

export function planeHasConfiguredSource(plane: AssetPlaneKind, overview: AssetPlaneOverview | null): boolean {
  const capabilities = overview?.capabilities ?? [];
  return plane === "intranet"
    ? hasConfiguredCapability(capabilities, ["internal_scan", "ad_directory"])
    : hasConfiguredCapability(capabilities, ["entra_directory"]);
}

/**
 * A zero count is only trustworthy when every capability that can contribute
 * to that asset type has completed at least one collection. Otherwise the
 * chip hides the number instead of presenting an uncollected source as empty.
 */
export function planeTypeCountReady(plane: AssetPlaneKind, type: string, overview: AssetPlaneOverview | null): boolean {
  const capabilities = overview?.capabilities ?? [];
  const keys =
    plane === "cloud"
      ? ["entra_directory"]
      : type === "service" || type === "app" || type === "endpoint"
        ? ["internal_scan"]
        : ["internal_scan", "ad_directory"];
  return keys.some((key) => isCapabilitySettled(capabilityStateFor(capabilities, key)));
}

export function planeHealthSummary(overview: AssetPlaneOverview | null): {
  label: string;
  tone: string;
} {
  const capabilities = overview?.capabilities ?? [];
  if (!capabilities.some(isCapabilityConfigured)) {
    return { label: planeText("未配置", "Not configured"), tone: statusTone("not_configured") };
  }
  if (capabilities.some((item) => item.state === "error")) {
    return { label: planeText("异常", "Error"), tone: statusTone("error") };
  }
  if (capabilities.some((item) => item.state === "stale")) {
    return { label: planeText("已过期", "Stale"), tone: statusTone("stale") };
  }
  if (capabilities.some((item) => item.state === "syncing" || item.state === "configured_not_synced")) {
    return { label: planeText("待同步", "Pending sync"), tone: statusTone("syncing") };
  }
  return { label: planeText("正常", "Ready"), tone: statusTone("ready") };
}
