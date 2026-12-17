"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import {
  AlertTriangleIcon,
  DownloadIcon,
  PencilIcon,
  PlusIcon,
  RadioTowerIcon,
  RefreshCwIcon,
  ServerIcon,
  ShieldAlertIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { AccessAttributionBadge, AccessStatusBadge } from "@/components/access/access-badges";
import { AccessEmptyState } from "@/components/access/access-empty";
import { C2ListenerDialog } from "@/components/access/c2-listener-dialog";
import { C2PayloadDialog } from "@/components/access/c2-payload-dialog";
import { C2ServerDialog } from "@/components/access/c2-server-dialog";
import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAccessStatus } from "@/hooks/use-access-status";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { type ApiError, api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { C2Listener, C2Payload, C2Provider, Company, PostexSession } from "@/lib/types";
import { cn } from "@/lib/utils";
import { useAuth } from "@/providers/auth-provider";
import { useCompanyStore } from "@/stores/company/company-store";

const TABS = ["sessions", "listeners", "payloads", "servers"] as const;

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "—";
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KiB`;
  return `${(value / (1024 * 1024)).toFixed(1)} MiB`;
}

function ProviderHealthBadge({ status }: { status: string }) {
  let meta = {
    label: t("Unknown"),
    className: "border-amber-500/25 bg-amber-500/10 text-amber-600 dark:text-amber-400",
  };
  if (status === "healthy") {
    meta = {
      label: t("Healthy"),
      className: "border-emerald-500/25 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
    };
  } else if (status === "degraded") {
    meta = {
      label: t("Degraded"),
      className: "border-red-500/25 bg-red-500/10 text-red-600 dark:text-red-400",
    };
  } else if (status === "disabled") {
    meta = { label: t("Disabled"), className: "border-border bg-muted/40 text-muted-foreground" };
  }
  return (
    <span
      className={cn("inline-flex h-5 items-center rounded-md border px-1.5 font-medium text-[11px]", meta.className)}
    >
      {meta.label}
    </span>
  );
}

function ListenerStatusBadge({ status }: { status: string }) {
  let meta = {
    label: t("Stale"),
    className: "border-amber-500/25 bg-amber-500/10 text-amber-600 dark:text-amber-400",
  };
  if (status === "online") {
    meta = {
      label: t("Current"),
      className: "border-emerald-500/25 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
    };
  } else if (status === "stopped") {
    meta = { label: t("Stopped"), className: "border-border bg-muted/40 text-muted-foreground" };
  }
  return (
    <span
      className={cn("inline-flex h-5 items-center rounded-md border px-1.5 font-medium text-[11px]", meta.className)}
    >
      {meta.label}
    </span>
  );
}

function formatListenerHost(listener: C2Listener): string {
  if (listener.host && listener.port) return `${listener.host}:${listener.port}`;
  if (listener.host) return listener.host;
  if (listener.port) return String(listener.port);
  return "—";
}

export function C2Workspace({
  defaultTab = "sessions",
}: {
  defaultTab?: "sessions" | "listeners" | "payloads" | "servers";
}) {
  const router = useRouter();
  const { can } = useAuth();
  const { status, loading: statusLoading } = useAccessStatus();
  const companyId = useCompanyStore((s) => s.companyId);
  const isAdmin = can("system_admin");
  const canC2Operate = can("c2_operate") || isAdmin;
  const [tab, setTab] = useQueryState("tab", defaultTab, TABS);

  const [sessions, setSessions] = React.useState<PostexSession[]>([]);
  const [providers, setProviders] = React.useState<C2Provider[]>([]);
  const [listeners, setListeners] = React.useState<C2Listener[]>([]);
  const [payloads, setPayloads] = React.useState<C2Payload[]>([]);
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<C2Provider | null>(null);
  const [disableTarget, setDisableTarget] = React.useState<C2Provider | null>(null);
  const [listenerDialogOpen, setListenerDialogOpen] = React.useState(false);
  const [payloadDialogOpen, setPayloadDialogOpen] = React.useState(false);
  const [stopTarget, setStopTarget] = React.useState<C2Listener | null>(null);
  const [deletePayloadTarget, setDeletePayloadTarget] = React.useState<C2Payload | null>(null);
  const [busyProvider, setBusyProvider] = React.useState<number | null>(null);
  const [busyListener, setBusyListener] = React.useState<number | null>(null);
  const [busyPayload, setBusyPayload] = React.useState<number | null>(null);
  const seq = React.useRef(0);
  const defaultProviderID = React.useMemo(
    () => providers.find((provider) => provider.company_id === companyId)?.id ?? providers[0]?.id ?? null,
    [providers, companyId],
  );

  // When C2 is off, SystemAdmin still needs the server tab; ordinary users
  // never reach this page.
  React.useEffect(() => {
    if (!isAdmin || status?.c2_enabled) return;
    if (tab !== "servers") setTab("servers");
  }, [isAdmin, status?.c2_enabled, tab, setTab]);

  const load = React.useCallback(
    async (quiet = false) => {
      if (!status?.enabled) return;
      const id = ++seq.current;
      if (!quiet) setRefreshing(true);
      try {
        const [sessionResp, companyResp, listenerResp, payloadResp] = await Promise.all([
          status.c2_enabled || isAdmin
            ? api.accessSessions({ company: companyId, kind: "c2", limit: 100 })
            : Promise.resolve({ sessions: [], count: 0 }),
          isAdmin ? api.companies() : Promise.resolve([]),
          isAdmin || canC2Operate
            ? api.c2Listeners(companyId).catch(() => ({ listeners: [], count: 0 }))
            : Promise.resolve({ listeners: [], count: 0 }),
          isAdmin || canC2Operate
            ? api.c2Payloads(companyId).catch(() => ({ payloads: [], count: 0 }))
            : Promise.resolve({ payloads: [], count: 0 }),
        ]);
        const providerResp = isAdmin
          ? await api.c2Providers(companyId).catch(() => ({ providers: [], count: 0 }))
          : { providers: [], count: 0 };
        if (id !== seq.current) return;
        setSessions(sessionResp.sessions);
        setProviders(providerResp.providers);
        setListeners(listenerResp.listeners);
        setPayloads(payloadResp.payloads);
        setCompanies(companyResp);
      } catch (err) {
        if (id === seq.current) toast.error((err as Error).message);
      } finally {
        if (id === seq.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [status?.enabled, status?.c2_enabled, isAdmin, canC2Operate, companyId],
  );

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    if (!status?.enabled) return;
    return setVisibleInterval(() => void load(true), 20000);
  }, [status?.enabled, load]);

  const callProvider = async (provider: C2Provider, kind: "test" | "sync") => {
    setBusyProvider(provider.id);
    try {
      if (kind === "test") {
        await api.testC2Provider(provider.id);
        toast.success(t("C2 server test succeeded."));
      } else {
        const result = await api.syncC2Provider(provider.id);
        if (result.summary?.listener_error) {
          toast.error(t("C2 sync completed, but listener mirror failed."));
        } else {
          toast.success(t("C2 sync completed."));
        }
      }
      await load(true);
    } catch (err) {
      const detail = (err as ApiError).details as { code?: string } | undefined;
      if (detail?.code === "sliver_adapter_not_configured") {
        toast.error(t("Sliver adapter is not configured yet."));
      } else {
        toast.error((err as Error).message);
      }
    } finally {
      setBusyProvider(null);
    }
  };

  const toggleProvider = async (provider: C2Provider) => {
    setBusyProvider(provider.id);
    try {
      if (provider.status === "disabled") {
        await api.enableC2Provider(provider.id);
        toast.success(t("C2 server enabled; run Test and Sync."));
      } else {
        await api.disableC2Provider(provider.id);
        toast.success(t("C2 server disabled. Sessions are read-only until re-enabled."));
      }
      setDisableTarget(null);
      await load(true);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusyProvider(null);
    }
  };

  const syncAll = async () => {
    if (providers.length === 0) return;
    setRefreshing(true);
    let failed = 0;
    let listenerFailed = 0;
    for (const provider of providers) {
      if (provider.status === "disabled") continue;
      try {
        const result = await api.syncC2Provider(provider.id);
        if (result.summary?.listener_error) listenerFailed += 1;
      } catch {
        failed += 1;
      }
    }
    setRefreshing(false);
    if (failed > 0) toast.error(t("{count} C2 servers could not sync.", { count: failed }));
    else if (listenerFailed > 0) toast.error(t("C2 sync completed, but listener mirror failed."));
    else toast.success(t("C2 sync completed."));
    await load(true);
  };

  const stopListener = async (listener: C2Listener) => {
    setBusyListener(listener.id);
    try {
      await api.stopC2Listener(listener.id);
      toast.success(t("Listener stopped."));
      setStopTarget(null);
      await load(true);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusyListener(null);
    }
  };

  const deletePayload = async (payload: C2Payload) => {
    setBusyPayload(payload.id);
    try {
      await api.deleteC2Payload(payload.id);
      toast.success(t("Payload deleted."));
      setDeletePayloadTarget(null);
      await load(true);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusyPayload(null);
    }
  };

  const downloadPayload = async (payload: C2Payload) => {
    setBusyPayload(payload.id);
    try {
      const blob = await api.c2PayloadBlob(payload.id);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = payload.filename || `payload-${payload.id}.bin`;
      link.rel = "noopener";
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusyPayload(null);
    }
  };

  if (statusLoading) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <Skeleton className="h-16 w-full" />
        <Skeleton className="h-96 w-full" />
      </div>
    );
  }
  if (!status?.enabled) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("C2 Server")} description={t("Sliver sessions and company-scoped C2 servers.")} />
        <AccessEmptyState
          icon={<ShieldAlertIcon />}
          title={t("Access Plane is disabled")}
          description={t("A SystemAdmin can enable it under System Settings → Access Plane.")}
        />
      </div>
    );
  }
  if (!status.c2_enabled && !isAdmin) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("C2 Server")} description={t("Sliver sessions and company-scoped C2 servers.")} />
        <AccessEmptyState
          icon={<RadioTowerIcon />}
          title={t("C2 is not enabled")}
          description={t("A SystemAdmin must enable C2 and configure a Sliver server first.")}
          actionLabel={t("Back to Access")}
          onAction={() => router.push("/access")}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-1 flex-col gap-4">
      <PageHeader
        title={t("C2 Server")}
        description={t("Sliver beacon-first sessions. The C2 route is not the target network path.")}
        actions={
          <>
            <RefreshButton onClick={() => void load()} busy={refreshing} />
            {canC2Operate && status.c2_enabled && tab === "listeners" && (
              <Button size="sm" onClick={() => setListenerDialogOpen(true)}>
                <PlusIcon className="size-4" />
                {t("New listener")}
              </Button>
            )}
            {canC2Operate && status.c2_enabled && tab === "payloads" && (
              <Button size="sm" onClick={() => setPayloadDialogOpen(true)}>
                <PlusIcon className="size-4" />
                {t("Generate payload")}
              </Button>
            )}
            {isAdmin && tab === "servers" && (
              <Button
                size="sm"
                onClick={() => {
                  setEditing(null);
                  setDialogOpen(true);
                }}
              >
                <PlusIcon className="size-4" />
                {t("New C2 server")}
              </Button>
            )}
            {isAdmin && tab === "servers" && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => void syncAll()}
                disabled={refreshing || !status.c2_enabled}
              >
                <RefreshCwIcon className={cn("size-4", refreshing && "animate-spin")} />
                {t("Sync all")}
              </Button>
            )}
          </>
        }
      />

      {!status.c2_enabled && (
        <div className="flex items-center gap-2 rounded-md border border-amber-500/30 bg-amber-500/5 p-2.5 text-amber-700 text-sm dark:text-amber-300">
          <AlertTriangleIcon className="size-4" />
          {t("C2 is disabled. Sessions are read-only and Sync is blocked; server configuration stays available.")}
        </div>
      )}

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="sessions" disabled={!status.c2_enabled && !isAdmin}>
            {t("Sessions")}
          </TabsTrigger>
          {canC2Operate && <TabsTrigger value="listeners">{t("Listeners")}</TabsTrigger>}
          {canC2Operate && <TabsTrigger value="payloads">{t("Payloads")}</TabsTrigger>}
          {isAdmin && <TabsTrigger value="servers">{t("C2 servers")}</TabsTrigger>}
        </TabsList>

        <TabsContent value="sessions" className="pt-2">
          <Card>
            <CardContent className="p-3">
              {loading ? (
                <div className="space-y-2">
                  {[0, 1, 2, 3].map((i) => (
                    <Skeleton key={i} className="h-11 w-full" />
                  ))}
                </div>
              ) : sessions.length === 0 ? (
                <AccessEmptyState
                  icon={<RadioTowerIcon />}
                  title={status.c2_enabled ? t("No C2 sessions yet") : t("C2 is not enabled")}
                  description={
                    status.c2_enabled
                      ? t("Configure a Sliver server, run Test, then Sync to import beacons.")
                      : t("C2 sessions are hidden while C2 is disabled.")
                  }
                />
              ) : (
                <div className="overflow-x-auto rounded-md border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t("Host")}</TableHead>
                        <TableHead>{t("User")}</TableHead>
                        <TableHead>{t("C2 server")}</TableHead>
                        <TableHead>{t("Listener")}</TableHead>
                        <TableHead>{t("Status")}</TableHead>
                        <TableHead>{t("Sleep")}</TableHead>
                        <TableHead>{t("Asset")}</TableHead>
                        <TableHead>{t("Last seen")}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {sessions.map((session) => (
                        <TableRow
                          key={session.id}
                          className="cursor-pointer"
                          onClick={() => router.push(`/access/c2/detail?id=${session.id}`)}
                        >
                          <TableCell>
                            <div className="flex flex-col">
                              <span className="font-medium">
                                {session.hostname || session.target_host || `#${session.id}`}
                              </span>
                              <span className="font-mono text-[11px] text-muted-foreground">
                                {session.external_ip || session.internal_ip || "—"}
                              </span>
                            </div>
                          </TableCell>
                          <TableCell>{session.username || "—"}</TableCell>
                          <TableCell>{session.c2_provider_name || "—"}</TableCell>
                          <TableCell>{session.listener_name || "—"}</TableCell>
                          <TableCell>
                            <AccessStatusBadge status={session.status} />
                          </TableCell>
                          <TableCell className="text-muted-foreground text-xs">
                            {session.sleep_seconds}s / {session.jitter_percent}%
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-col gap-1">
                              <span className="text-sm">{session.asset_label || "—"}</span>
                              <AccessAttributionBadge
                                status={session.attribution_status}
                                method={session.attribution_method}
                              />
                            </div>
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                            {formatTime(session.last_seen_at)}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {canC2Operate && (
          <TabsContent value="listeners" className="pt-2">
            <Card>
              <CardContent className="p-3">
                {loading ? (
                  <div className="space-y-2">
                    {[0, 1, 2].map((i) => (
                      <Skeleton key={i} className="h-11 w-full" />
                    ))}
                  </div>
                ) : listeners.length === 0 ? (
                  <AccessEmptyState
                    icon={<RadioTowerIcon />}
                    title={t("No listeners yet")}
                    description={t("Start a Sliver listener to accept implants.")}
                    actionLabel={status.c2_enabled ? t("New listener") : undefined}
                    onAction={status.c2_enabled ? () => setListenerDialogOpen(true) : undefined}
                  />
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t("C2 server")}</TableHead>
                          <TableHead>{t("Listener")}</TableHead>
                          <TableHead>{t("Protocol")}</TableHead>
                          <TableHead>{t("Host")}</TableHead>
                          <TableHead>{t("Domains")}</TableHead>
                          <TableHead>{t("Status")}</TableHead>
                          <TableHead>{t("Started by")}</TableHead>
                          <TableHead>{t("Last seen")}</TableHead>
                          {can("system_admin") && <TableHead>{t("Actions")}</TableHead>}
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {listeners.map((listener) => {
                          const domains = listener.domains?.join(", ") || "—";
                          const host = formatListenerHost(listener);
                          return (
                            <TableRow key={listener.id}>
                              <TableCell className="font-medium">{listener.provider_name || "—"}</TableCell>
                              <TableCell>
                                <div className="flex flex-col">
                                  <span>{listener.label || listener.name || `#${listener.id}`}</span>
                                  {listener.description && (
                                    <span
                                      className="max-w-[220px] truncate text-[11px] text-muted-foreground"
                                      title={listener.description}
                                    >
                                      {listener.description}
                                    </span>
                                  )}
                                  <span className="font-mono text-[10px] text-muted-foreground">
                                    #{listener.external_job_id}
                                  </span>
                                </div>
                              </TableCell>
                              <TableCell className="font-mono text-xs uppercase">{listener.protocol || "—"}</TableCell>
                              <TableCell className="font-mono text-xs">{host}</TableCell>
                              <TableCell className="max-w-[220px] truncate text-xs" title={domains}>
                                {domains}
                              </TableCell>
                              <TableCell>
                                <ListenerStatusBadge status={listener.status} />
                              </TableCell>
                              <TableCell className="max-w-[160px] truncate text-xs">
                                {listener.started_by || "—"}
                              </TableCell>
                              <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                                {formatTime(listener.last_seen_at)}
                              </TableCell>
                              {can("system_admin") && (
                                <TableCell>
                                  {listener.status !== "stopped" ? (
                                    <Button
                                      size="sm"
                                      variant="ghost"
                                      className="text-destructive"
                                      disabled={!status.c2_enabled || busyListener === listener.id}
                                      onClick={() => setStopTarget(listener)}
                                    >
                                      {t("Stop")}
                                    </Button>
                                  ) : (
                                    <span className="text-muted-foreground text-xs">—</span>
                                  )}
                                </TableCell>
                              )}
                            </TableRow>
                          );
                        })}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        )}

        {canC2Operate && (
          <TabsContent value="payloads" className="pt-2">
            <Card>
              <CardContent className="p-3">
                {loading ? (
                  <div className="space-y-2">
                    {[0, 1, 2].map((i) => (
                      <Skeleton key={i} className="h-11 w-full" />
                    ))}
                  </div>
                ) : payloads.length === 0 ? (
                  <AccessEmptyState
                    icon={<DownloadIcon />}
                    title={t("No payloads yet")}
                    description={t("Generate a payload for a listener, then download it or stage it for upload.")}
                    actionLabel={status.c2_enabled ? t("Generate payload") : undefined}
                    onAction={status.c2_enabled ? () => setPayloadDialogOpen(true) : undefined}
                  />
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t("Name")}</TableHead>
                          <TableHead>{t("C2 server")}</TableHead>
                          <TableHead>{t("Listener")}</TableHead>
                          <TableHead>{t("OS")}</TableHead>
                          <TableHead>{t("Arch")}</TableHead>
                          <TableHead>{t("Mode")}</TableHead>
                          <TableHead>{t("Format")}</TableHead>
                          <TableHead>{t("C2 URL")}</TableHead>
                          <TableHead>{t("Size")}</TableHead>
                          <TableHead>{t("SHA-256")}</TableHead>
                          <TableHead>{t("Created")}</TableHead>
                          <TableHead>{t("Actions")}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {payloads.map((payload) => (
                          <TableRow key={payload.id}>
                            <TableCell>
                              <div className="flex flex-col">
                                <span className="font-medium">{payload.name}</span>
                                <span className="max-w-[180px] truncate font-mono text-[10px] text-muted-foreground">
                                  {payload.filename}
                                </span>
                              </div>
                            </TableCell>
                            <TableCell>{payload.provider_name || "—"}</TableCell>
                            <TableCell className="max-w-[160px] truncate text-xs">
                              {payload.listener_label || (payload.listener_id ? `#${payload.listener_id}` : "—")}
                            </TableCell>
                            <TableCell className="text-xs">{payload.os}</TableCell>
                            <TableCell className="text-xs">{payload.arch}</TableCell>
                            <TableCell className="text-xs">
                              <div className="flex flex-col">
                                <span>{payload.is_beacon ? t("Beacon") : t("Interactive")}</span>
                                {payload.is_beacon && (
                                  <span className="text-[10px] text-muted-foreground">
                                    {payload.beacon_interval_seconds}s / {payload.beacon_jitter_percent}%
                                  </span>
                                )}
                              </div>
                            </TableCell>
                            <TableCell className="text-xs">{payload.format}</TableCell>
                            <TableCell className="max-w-[220px] truncate font-mono text-xs" title={payload.c2_url}>
                              {payload.c2_url}
                            </TableCell>
                            <TableCell className="whitespace-nowrap text-xs">
                              {formatBytes(payload.size_bytes)}
                            </TableCell>
                            <TableCell className="font-mono text-xs" title={payload.sha256}>
                              {payload.sha256.slice(0, 12)}…
                            </TableCell>
                            <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                              {formatTime(payload.created_at)}
                            </TableCell>
                            <TableCell>
                              <div className="flex items-center gap-1">
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  disabled={!status.c2_enabled || busyPayload === payload.id}
                                  onClick={() => void downloadPayload(payload)}
                                >
                                  <DownloadIcon className="size-3.5" />
                                  {t("Download")}
                                </Button>
                                {can("system_admin") && (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    className="text-destructive"
                                    disabled={!status.c2_enabled || busyPayload === payload.id}
                                    onClick={() => setDeletePayloadTarget(payload)}
                                  >
                                    <Trash2Icon className="size-3.5" />
                                  </Button>
                                )}
                              </div>
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        )}

        {isAdmin && (
          <TabsContent value="servers" className="pt-2">
            <Card>
              <CardContent className="p-3">
                {loading ? (
                  <div className="space-y-2">
                    {[0, 1, 2].map((i) => (
                      <Skeleton key={i} className="h-12 w-full" />
                    ))}
                  </div>
                ) : providers.length === 0 ? (
                  <AccessEmptyState
                    icon={<ServerIcon />}
                    title={t("No C2 servers configured")}
                    description={t("Add the company-scoped Sliver server, then Test and Sync.")}
                    actionLabel={t("New C2 server")}
                    onAction={() => {
                      setEditing(null);
                      setDialogOpen(true);
                    }}
                  />
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t("Name")}</TableHead>
                          <TableHead>{t("Company")}</TableHead>
                          <TableHead>{t("Endpoint")}</TableHead>
                          <TableHead>{t("TLS")}</TableHead>
                          <TableHead>{t("Version")}</TableHead>
                          <TableHead>{t("Health")}</TableHead>
                          <TableHead>{t("Sessions")}</TableHead>
                          <TableHead>{t("Last sync")}</TableHead>
                          <TableHead>{t("Actions")}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {providers.map((provider) => (
                          <TableRow key={provider.id}>
                            <TableCell className="font-medium">{provider.name}</TableCell>
                            <TableCell>{provider.company_name || provider.company_id}</TableCell>
                            <TableCell className="max-w-[240px] truncate font-mono text-xs">
                              {provider.endpoint}
                            </TableCell>
                            <TableCell className="text-xs">{provider.tls_mode}</TableCell>
                            <TableCell className="text-xs">{provider.version || "—"}</TableCell>
                            <TableCell>
                              <div className="flex flex-col gap-1">
                                <ProviderHealthBadge status={provider.status} />
                                {provider.last_error && (
                                  <span
                                    className="max-w-[200px] truncate text-[10px] text-red-500"
                                    title={provider.last_error}
                                  >
                                    {provider.last_error}
                                  </span>
                                )}
                              </div>
                            </TableCell>
                            <TableCell className="tabular-nums">{provider.session_count}</TableCell>
                            <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                              {formatTime(provider.last_synced_at)}
                            </TableCell>
                            <TableCell>
                              <div className="flex flex-wrap items-center gap-1">
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  disabled={busyProvider === provider.id || provider.status === "disabled"}
                                  onClick={() => void callProvider(provider, "test")}
                                >
                                  {t("Test")}
                                </Button>
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  disabled={
                                    busyProvider === provider.id || provider.status === "disabled" || !status.c2_enabled
                                  }
                                  onClick={() => void callProvider(provider, "sync")}
                                >
                                  {t("Sync")}
                                </Button>
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  onClick={() => {
                                    setEditing(provider);
                                    setDialogOpen(true);
                                  }}
                                >
                                  <PencilIcon className="size-3.5" />
                                </Button>
                                {provider.status === "disabled" ? (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    disabled={busyProvider === provider.id}
                                    onClick={() => void toggleProvider(provider)}
                                  >
                                    {t("Enable")}
                                  </Button>
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    className="text-destructive"
                                    disabled={busyProvider === provider.id}
                                    onClick={() => setDisableTarget(provider)}
                                  >
                                    <Trash2Icon className="size-3.5" />
                                  </Button>
                                )}
                              </div>
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        )}
      </Tabs>

      <C2ServerDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        companies={companies}
        defaultCompanyID={companyId}
        provider={editing}
        onSaved={(saved) => {
          setProviders((prev) => {
            const exists = prev.some((p) => p.id === saved.id);
            return exists ? prev.map((p) => (p.id === saved.id ? saved : p)) : [saved, ...prev];
          });
          void load(true);
        }}
      />

      <AlertDialog open={Boolean(disableTarget)} onOpenChange={(open) => !open && setDisableTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Disable this C2 server?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("This stops sync and new actions. Sessions become read-only; no Kill is sent to Sliver.")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => disableTarget && void toggleProvider(disableTarget)}>
              {t("Disable")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <C2ListenerDialog
        open={listenerDialogOpen}
        onOpenChange={setListenerDialogOpen}
        providers={providers}
        defaultProviderID={defaultProviderID}
        onCreated={(listener) => {
          setListeners((prev) => [listener, ...prev.filter((item) => item.id !== listener.id)]);
          void load(true);
        }}
      />

      <C2PayloadDialog
        open={payloadDialogOpen}
        onOpenChange={setPayloadDialogOpen}
        providers={providers}
        listeners={listeners}
        defaultProviderID={defaultProviderID}
        onGenerated={(payload) => {
          setPayloads((prev) => [payload, ...prev.filter((item) => item.id !== payload.id)]);
          void load(true);
        }}
      />

      <AlertDialog open={Boolean(stopTarget)} onOpenChange={(open) => !open && setStopTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Stop this listener?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "Stopping the listener prevents new implant connections. Existing implants and sessions are not killed.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              disabled={busyListener !== null}
              onClick={() => stopTarget && void stopListener(stopTarget)}
            >
              {t("Stop listener")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={Boolean(deletePayloadTarget)} onOpenChange={(open) => !open && setDeletePayloadTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Delete this payload?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "The payload metadata and stored binary are removed. Payloads already staged into a session remain in the action ledger.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              disabled={busyPayload !== null}
              onClick={() => deletePayloadTarget && void deletePayload(deletePayloadTarget)}
            >
              {t("Delete payload")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
