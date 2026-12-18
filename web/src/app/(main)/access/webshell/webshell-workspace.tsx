"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import {
  AlertTriangleIcon,
  DoorClosedIcon,
  PencilIcon,
  PlusIcon,
  ShieldAlertIcon,
  SquareTerminalIcon,
  Trash2Icon,
  WifiIcon,
} from "lucide-react";
import { toast } from "sonner";

import { AccessActionComposer } from "@/components/access/access-action-composer";
import { AccessActionResult } from "@/components/access/access-action-result";
import { AccessActionTimeline } from "@/components/access/access-action-timeline";
import { AccessNetworkPathBadge, AccessStatusBadge } from "@/components/access/access-badges";
import { AccessContextBar } from "@/components/access/access-context-bar";
import { AccessEmptyState } from "@/components/access/access-empty";
import { AccessEvidencePanel } from "@/components/access/access-evidence-panel";
import { AccessFileBrowser } from "@/components/access/access-file-browser";
import { WebShellConnectionDialog } from "@/components/access/webshell-connection-dialog";
import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAccessEvents } from "@/hooks/use-access-events";
import { useAccessStatus } from "@/hooks/use-access-status";
import { useDebouncedQueryParam } from "@/hooks/use-debounced-query-param";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { ApiError, api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { AccessActionAccepted, Company, PostexAction, PostexSession, Task, WebShellConnection } from "@/lib/types";
import { cn } from "@/lib/utils";
import { useAuth } from "@/providers/auth-provider";
import { useCompanyStore } from "@/stores/company/company-store";

const CONNECTION_STATUSES = ["all", "unknown", "online", "offline", "revoked"] as const;

function hostOf(raw: string): string {
  try {
    return new URL(raw).host;
  } catch {
    return raw;
  }
}

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function sortSessions(sessions: PostexSession[]): PostexSession[] {
  return [...sessions].sort((a, b) => {
    const at = new Date(a.last_seen_at).getTime();
    const bt = new Date(b.last_seen_at).getTime();
    return (Number.isNaN(bt) ? 0 : bt) - (Number.isNaN(at) ? 0 : at);
  });
}

export function WebShellWorkspace() {
  const router = useRouter();
  const { can } = useAuth();
  const { status, loading: statusLoading } = useAccessStatus();
  const companyId = useCompanyStore((s) => s.companyId);

  const [connectionId, setConnectionId] = useQueryState("id", "");
  const [sessionParam, setSessionParam] = useQueryState("session", "");
  const [createParam, setCreateParam] = useQueryState("create", "");
  const [queryInput, setQueryInput, query] = useDebouncedQueryParam("q");
  const [statusFilter, setStatusFilter] = useQueryState("status", "all", CONNECTION_STATUSES);

  const [connections, setConnections] = React.useState<WebShellConnection[]>([]);
  const [sessions, setSessions] = React.useState<PostexSession[]>([]);
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [permissionDenied, setPermissionDenied] = React.useState(false);
  const [selectedSession, setSelectedSession] = React.useState<PostexSession | null>(null);
  const [actions, setActions] = React.useState<PostexAction[]>([]);
  const [actionsLoading, setActionsLoading] = React.useState(false);
  const [activeAction, setActiveAction] = React.useState<PostexAction | null>(null);

  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<WebShellConnection | null>(null);
  const [probeOpen, setProbeOpen] = React.useState(false);
  const [revokeTarget, setRevokeTarget] = React.useState<WebShellConnection | null>(null);
  const [closeOpen, setCloseOpen] = React.useState(false);
  const [closeForce, setCloseForce] = React.useState(false);
  const [closeConfirm, setCloseConfirm] = React.useState("");
  const [closing, setClosing] = React.useState(false);
  const loadSeq = React.useRef(0);
  const eventTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);

  const selectedConnection = connections.find((c) => String(c.id) === connectionId) ?? null;

  const load = React.useCallback(
    async (quiet = false) => {
      if (!status?.enabled) return;
      const id = ++loadSeq.current;
      if (!quiet) setRefreshing(true);
      try {
        const [connectionResp, sessionResp, taskResp, companyResp] = await Promise.all([
          api.webshellConnections(companyId),
          api.accessSessions({ company: companyId, kind: "webshell", limit: 200 }),
          api.tasks(companyId),
          api.companies(),
        ]);
        if (id !== loadSeq.current) return;
        setPermissionDenied(false);
        setConnections(connectionResp.connections);
        setSessions(sortSessions(sessionResp.sessions));
        setTasks(taskResp.tasks);
        setCompanies(companyResp);
      } catch (err) {
        if (id !== loadSeq.current) return;
        if (err instanceof ApiError && err.status === 403) {
          setPermissionDenied(true);
        } else {
          toast.error((err as Error).message);
        }
      } finally {
        if (id === loadSeq.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [status?.enabled, companyId],
  );

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    if (!status?.enabled) return;
    return setVisibleInterval(() => void load(true), 20000);
  }, [status?.enabled, load]);

  // Resolve a deep-linked session (?session=) to its connection when ?id= is absent.
  React.useEffect(() => {
    if (connectionId || !sessionParam) return;
    const sid = Number(sessionParam);
    if (!Number.isSafeInteger(sid) || sid <= 0) return;
    const session = sessions.find((s) => s.id === sid);
    if (session?.webshell_connection_id) setConnectionId(String(session.webshell_connection_id));
  }, [connectionId, sessionParam, sessions, setConnectionId]);

  React.useEffect(() => {
    if (!selectedConnection) {
      setSelectedSession(null);
      return;
    }
    const wanted = Number(sessionParam);
    let next: PostexSession | undefined;
    if (Number.isSafeInteger(wanted) && wanted > 0) {
      next = sessions.find((s) => s.id === wanted && s.webshell_connection_id === selectedConnection.id);
    }
    next ??= sessions.find((s) => s.webshell_connection_id === selectedConnection.id);
    setSelectedSession(next ?? null);
    setActiveAction(null);
  }, [selectedConnection, sessions, sessionParam]);

  const loadActions = React.useCallback(async () => {
    if (!selectedSession) {
      setActions([]);
      return;
    }
    setActionsLoading(true);
    try {
      const resp = await api.accessSessionActions(selectedSession.id, 100);
      setActions(resp.actions);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setActionsLoading(false);
    }
  }, [selectedSession]);

  React.useEffect(() => {
    void loadActions();
  }, [loadActions]);

  React.useEffect(() => {
    if (!selectedSession) return;
    const live = actions.some((a) =>
      ["queued", "dispatching", "running", "awaiting_approval", "cancelling"].includes(a.status),
    );
    if (!live) return;
    return setVisibleInterval(() => void loadActions(), 3000);
  }, [actions, selectedSession, loadActions]);

  const refreshFromEvent = React.useCallback(() => {
    if (eventTimer.current) clearTimeout(eventTimer.current);
    eventTimer.current = setTimeout(() => {
      void load(true);
      void loadActions();
    }, 350);
  }, [load, loadActions]);

  useAccessEvents(companyId, Boolean(status?.enabled), (event) => {
    if (!event.postex_session_id || !selectedSession || event.postex_session_id === selectedSession.id) {
      refreshFromEvent();
    }
  });

  // Poll the action submitted from the Console until it reaches a terminal state.
  React.useEffect(() => {
    if (!activeAction) return;
    const terminal = ["success", "succeeded", "failed", "denied", "cancelled", "unknown", "timeout"].includes(
      activeAction.status,
    );
    if (terminal) return;
    return setVisibleInterval(async () => {
      try {
        const next = await api.accessAction(activeAction.id);
        setActiveAction(next);
        if (["success", "succeeded", "failed", "denied", "cancelled", "unknown", "timeout"].includes(next.status)) {
          await loadActions();
          await load(true);
        }
      } catch {
        /* transient */
      }
    }, 2000);
  }, [activeAction, loadActions, load]);

  React.useEffect(() => {
    if (createParam === "1" && can("operate") && status?.enabled) {
      setEditing(null);
      setDialogOpen(true);
      setCreateParam("");
    }
  }, [createParam, can, status?.enabled, setCreateParam]);

  const onSubmitted = async (accepted: AccessActionAccepted) => {
    toast.success(accepted.status === "awaiting_approval" ? t("Action submitted for approval.") : t("Action queued."));
    try {
      const action = await api.accessAction(accepted.action_id);
      setActiveAction(action);
    } catch {
      /* the poll will pick it up through history */
    }
    await loadActions();
  };

  const filteredConnections = connections.filter((conn) => {
    if (statusFilter !== "all" && conn.status !== statusFilter) return false;
    const needle = query.trim().toLowerCase();
    if (!needle) return true;
    return [conn.name, conn.url, conn.asset_label, conn.company_name].some((value) =>
      (value ?? "").toLowerCase().includes(needle),
    );
  });

  const onSaved = (saved: WebShellConnection) => {
    setConnections((prev) => {
      const exists = prev.some((c) => c.id === saved.id);
      return exists ? prev.map((c) => (c.id === saved.id ? saved : c)) : [saved, ...prev];
    });
    setConnectionId(String(saved.id));
    void load(true);
  };

  const revoke = async () => {
    if (!revokeTarget) return;
    try {
      await api.revokeWebShellConnection(revokeTarget.id);
      toast.success(t("Connection revoked; history is retained."));
      setRevokeTarget(null);
      void load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const closeSession = async () => {
    if (!selectedSession) return;
    if (closeForce && closeConfirm.trim().toUpperCase() !== "CLOSE") return;
    setClosing(true);
    try {
      const out = await api.closeAccessSession(selectedSession.id, closeForce);
      setSelectedSession(out);
      setSessions((prev) => prev.map((s) => (s.id === out.id ? out : s)));
      setCloseOpen(false);
      setCloseForce(false);
      setCloseConfirm("");
      toast.success(closeForce ? t("Session force-closed.") : t("Session closed."));
      await loadActions();
      await load(true);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setClosing(false);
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
        <PageHeader title={t("WebShell")} description={t("Panel-direct WebShell connections and sessions.")} />
        <AccessEmptyState
          icon={<ShieldAlertIcon />}
          title={t("Access Plane is disabled")}
          description={t("A SystemAdmin can enable it under System Settings → Access Plane.")}
        />
      </div>
    );
  }
  if (!can("operate") || permissionDenied) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("WebShell")} description={t("Panel-direct WebShell connections and sessions.")} />
        <AccessEmptyState
          icon={<SquareTerminalIcon />}
          title={t("Operate permission required")}
          description={t("Viewing sessions is available in Access Overview; managing connections needs Operate.")}
          actionLabel={t("Back to Access")}
          onAction={() => router.push("/access")}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-1 flex-col gap-4">
      <PageHeader
        title={t("WebShell")}
        description={t("Panel-direct connections only. Probe is task-scoped and writes an audit event.")}
        actions={
          <>
            <RefreshButton onClick={() => void load()} busy={refreshing} />
            <Button
              size="sm"
              onClick={() => {
                setEditing(null);
                setDialogOpen(true);
              }}
            >
              <PlusIcon className="size-4" />
              {t("New connection")}
            </Button>
          </>
        }
      />

      <div className="grid min-h-[560px] gap-4 lg:grid-cols-[320px_minmax(0,1fr)]">
        <Card className="h-fit">
          <CardContent className="flex flex-col gap-2 p-2">
            <div className="flex items-center gap-2 p-1">
              <Input
                value={queryInput}
                onChange={(e) => setQueryInput(e.target.value)}
                placeholder={t("Search connections…")}
                className="h-8"
              />
              <Select value={statusFilter} onValueChange={setStatusFilter}>
                <SelectTrigger size="sm" className="w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {CONNECTION_STATUSES.map((value) => (
                    <SelectItem key={value} value={value}>
                      {value === "all" ? t("All") : value.charAt(0).toUpperCase() + value.slice(1)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {loading ? (
              <div className="space-y-2 p-1">
                {[0, 1, 2, 3].map((i) => (
                  <Skeleton key={i} className="h-14 w-full" />
                ))}
              </div>
            ) : filteredConnections.length === 0 ? (
              <p className="p-6 text-center text-muted-foreground text-sm">{t("No WebShell connections yet.")}</p>
            ) : (
              <div className="flex max-h-[65vh] flex-col gap-1 overflow-y-auto p-1">
                {filteredConnections.map((conn) => (
                  <button
                    key={conn.id}
                    type="button"
                    onClick={() => {
                      setConnectionId(String(conn.id));
                      setSessionParam("");
                    }}
                    className={cn(
                      "flex w-full flex-col gap-1 rounded-md border border-transparent px-2 py-2 text-left transition-colors hover:bg-muted/50",
                      selectedConnection?.id === conn.id && "border-border bg-muted/60",
                    )}
                  >
                    <span className="flex items-center gap-2">
                      <span
                        className={cn(
                          "size-1.5 shrink-0 rounded-full",
                          conn.status === "online" && "bg-emerald-500",
                          conn.status === "offline" && "bg-muted-foreground",
                          conn.status === "revoked" && "bg-red-500",
                          conn.status === "unknown" && "bg-amber-500",
                        )}
                      />
                      <span className="truncate font-medium text-sm">{conn.name}</span>
                      <span className="ml-auto shrink-0 text-[10px] text-muted-foreground">{conn.transport}</span>
                    </span>
                    <span className="truncate font-mono text-[11px] text-muted-foreground">{hostOf(conn.url)}</span>
                    <span className="flex items-center justify-between text-[10px] text-muted-foreground">
                      <span className="truncate">{conn.asset_label || t("No asset")}</span>
                      <span>{conn.last_used_at ? formatTime(conn.last_used_at) : t("Never")}</span>
                    </span>
                  </button>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        <Card className="min-w-0">
          <CardContent className="flex min-w-0 flex-col gap-3 p-3">
            {!selectedConnection ? (
              <AccessEmptyState
                icon={<SquareTerminalIcon />}
                title={t("Select a connection")}
                description={t("Choose a WebShell connection on the left, or create a new one.")}
                actionLabel={t("New connection")}
                onAction={() => {
                  setEditing(null);
                  setDialogOpen(true);
                }}
              />
            ) : (
              <>
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="truncate font-semibold text-base">{selectedConnection.name}</h2>
                      <AccessStatusBadge status={selectedConnection.status} />
                      <AccessNetworkPathBadge path={selectedConnection.transport} />
                    </div>
                    <p className="mt-1 truncate font-mono text-muted-foreground text-xs">{selectedConnection.url}</p>
                    <p className="mt-1 text-muted-foreground text-xs">
                      {selectedConnection.company_name || selectedConnection.company_id} ·{" "}
                      {selectedConnection.asset_label || t("No asset")} · {selectedConnection.shell_type} ·{" "}
                      {selectedConnection.target_os}
                    </p>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={selectedConnection.status === "revoked" || !selectedConnection.asset_id}
                      onClick={() => setProbeOpen(true)}
                    >
                      <WifiIcon className="size-4" />
                      {t("Probe")}
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setEditing(selectedConnection);
                        setDialogOpen(true);
                      }}
                    >
                      <PencilIcon className="size-4" />
                      {t("Edit")}
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      className="text-destructive"
                      disabled={selectedConnection.status === "revoked"}
                      onClick={() => setRevokeTarget(selectedConnection)}
                    >
                      <Trash2Icon className="size-4" />
                      {t("Revoke")}
                    </Button>
                    {selectedSession && selectedSession.status !== "closed" && selectedSession.status !== "killed" && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setCloseForce(false);
                          setCloseConfirm("");
                          setCloseOpen(true);
                        }}
                      >
                        <DoorClosedIcon className="size-4" />
                        {t("Close session")}
                      </Button>
                    )}
                    {selectedSession &&
                      can("system_admin") &&
                      selectedSession.status !== "closed" &&
                      selectedSession.status !== "killed" && (
                        <Button
                          size="sm"
                          variant="outline"
                          className="text-destructive"
                          onClick={() => {
                            setCloseForce(true);
                            setCloseConfirm("");
                            setCloseOpen(true);
                          }}
                        >
                          {t("Force close")}
                        </Button>
                      )}
                  </div>
                </div>

                {selectedConnection.last_error && (
                  <Alert variant="destructive">
                    <AlertTriangleIcon />
                    <AlertTitle>{t("Last error")}</AlertTitle>
                    <AlertDescription>{selectedConnection.last_error}</AlertDescription>
                  </Alert>
                )}

                <Tabs defaultValue="console" className="min-w-0">
                  <TabsList>
                    <TabsTrigger value="console">{t("Console")}</TabsTrigger>
                    <TabsTrigger value="files">{t("Files")}</TabsTrigger>
                    <TabsTrigger value="history">{t("History")}</TabsTrigger>
                    <TabsTrigger value="evidence">{t("Evidence")}</TabsTrigger>
                    <TabsTrigger value="settings">{t("Settings")}</TabsTrigger>
                  </TabsList>

                  <TabsContent value="console" className="flex flex-col gap-3 pt-2">
                    {!selectedSession ? (
                      <AccessEmptyState
                        icon={<WifiIcon />}
                        title={t("Probe this connection first")}
                        description={t("The Console needs a task-scoped probe to establish the target identity.")}
                        actionLabel={t("Probe")}
                        onAction={() => setProbeOpen(true)}
                      />
                    ) : selectedSession.status !== "active" && selectedSession.status !== "idle" ? (
                      <Alert className="border-amber-500/30 bg-amber-500/5">
                        <AlertTriangleIcon />
                        <AlertTitle>{t("Session is not executable")}</AlertTitle>
                        <AlertDescription>
                          {t("Current status: {status}. Probe again after the connection is restored.", {
                            status: selectedSession.status,
                          })}
                        </AlertDescription>
                      </Alert>
                    ) : (
                      <>
                        <AccessContextBar session={selectedSession} networkPath={selectedConnection.transport} />
                        <AccessActionComposer
                          session={selectedSession}
                          tasks={tasks}
                          onSubmitted={(accepted) => void onSubmitted(accepted)}
                        />
                        {activeAction && <AccessActionResult action={activeAction} />}
                      </>
                    )}
                  </TabsContent>

                  <TabsContent value="files" className="pt-2">
                    {selectedSession && ["active", "idle"].includes(selectedSession.status) ? (
                      <AccessFileBrowser
                        session={selectedSession}
                        tasks={tasks}
                        kind="webshell"
                        onChanged={refreshFromEvent}
                      />
                    ) : (
                      <AccessEmptyState
                        icon={<SquareTerminalIcon />}
                        title={t("Session is not executable")}
                        description={t("Probe the connection again before browsing or changing files.")}
                        actionLabel={t("Probe")}
                        onAction={() => setProbeOpen(true)}
                      />
                    )}
                  </TabsContent>

                  <TabsContent value="history" className="flex flex-col gap-2 pt-2">
                    <div className="flex items-center justify-between">
                      <p className="text-muted-foreground text-xs">
                        {selectedSession ? `Session #${selectedSession.id}` : t("No session")}
                      </p>
                      <RefreshButton onClick={() => void loadActions()} busy={actionsLoading} />
                    </div>
                    {selectedSession ? (
                      <AccessActionTimeline
                        actions={actions}
                        canCancel={can("operate")}
                        canResolve={can("approve_policy")}
                        onChanged={refreshFromEvent}
                      />
                    ) : (
                      <AccessEmptyState
                        icon={<SquareTerminalIcon />}
                        title={t("No session history")}
                        description={t("Probe the connection to create the first session.")}
                      />
                    )}
                  </TabsContent>

                  <TabsContent value="evidence" className="pt-2">
                    {selectedSession ? (
                      <AccessEvidencePanel
                        session={selectedSession}
                        refreshKey={actions.length + actions.filter((a) => a.status === "success").length}
                      />
                    ) : (
                      <AccessEmptyState
                        icon={<SquareTerminalIcon />}
                        title={t("No evidence yet")}
                        description={t("Probe the connection and run an action first.")}
                      />
                    )}
                  </TabsContent>

                  <TabsContent value="settings" className="pt-2">
                    <div className="grid gap-2 sm:grid-cols-2">
                      <SettingRow label={t("Connection ID")} value={`#${selectedConnection.id}`} />
                      <SettingRow
                        label={t("Company")}
                        value={selectedConnection.company_name || String(selectedConnection.company_id)}
                      />
                      <SettingRow label={t("Asset")} value={selectedConnection.asset_label || t("No asset")} />
                      <SettingRow label={t("Shell type")} value={selectedConnection.shell_type} />
                      <SettingRow label={t("Transport")} value={selectedConnection.transport} />
                      <SettingRow label={t("Encoding")} value={selectedConnection.encoding} />
                      <SettingRow label={t("Target OS")} value={selectedConnection.target_os} />
                      <SettingRow label={t("TLS")} value={selectedConnection.tls_mode} />
                      <SettingRow label={t("Fingerprint")} value={selectedConnection.tls_fingerprint || "—"} />
                      <SettingRow label={t("Working directory")} value={selectedConnection.cwd || "—"} />
                      <SettingRow
                        label={t("Secret")}
                        value={selectedConnection.secret_set ? t("Configured") : t("Not configured")}
                      />
                      <SettingRow
                        label={t("Allow unlisted port")}
                        value={selectedConnection.allow_unlisted_port ? t("Yes") : t("No")}
                      />
                      <SettingRow label={t("Created")} value={formatTime(selectedConnection.created_at)} />
                      <SettingRow label={t("Last probe")} value={formatTime(selectedConnection.last_probe_at)} />
                    </div>
                    <div className="mt-3">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setEditing(selectedConnection);
                          setDialogOpen(true);
                        }}
                      >
                        <PencilIcon className="size-4" />
                        {t("Edit connection")}
                      </Button>
                    </div>
                  </TabsContent>
                </Tabs>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <WebShellConnectionDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        companies={companies}
        defaultCompanyID={companyId}
        connection={editing}
        onSaved={onSaved}
      />

      <ProbeDialog
        open={probeOpen}
        onOpenChange={setProbeOpen}
        connection={selectedConnection}
        tasks={tasks}
        onProbed={(outcome) => {
          toast.success(t("Probe succeeded."));
          setSelectedSession(outcome.session);
          setSessionParam(String(outcome.session.id));
          setSessions((prev) => sortSessions([outcome.session, ...prev.filter((s) => s.id !== outcome.session.id)]));
          void load(true);
        }}
      />

      <AlertDialog open={Boolean(revokeTarget)} onOpenChange={(open) => !open && setRevokeTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Revoke this WebShell connection?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("The secret is deleted and new actions are rejected. Existing sessions and history are retained.")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void revoke()}>{t("Revoke")}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={closeOpen} onOpenChange={setCloseOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {closeForce ? t("Force-close this session?") : t("Close this session?")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {closeForce
                ? t(
                    "Unstarted actions are denied and running requests are cancelled. Results that cannot be confirmed become unknown.",
                  )
                : t(
                    "New actions are rejected. Waiting actions are denied; a running request is allowed to finish before the session closes.",
                  )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {closeForce && (
            <div className="grid gap-1.5">
              <Label>{t("Type CLOSE to confirm")}</Label>
              <Input value={closeConfirm} onChange={(e) => setCloseConfirm(e.target.value)} />
            </div>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel disabled={closing}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(event) => {
                event.preventDefault();
                void closeSession();
              }}
              disabled={closing || (closeForce && closeConfirm.trim().toUpperCase() !== "CLOSE")}
            >
              {closing ? t("Closing…") : closeForce ? t("Force close") : t("Close")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function SettingRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 rounded-md border bg-muted/20 px-2.5 py-2 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="max-w-[65%] truncate font-mono text-xs">{value}</span>
    </div>
  );
}

function ProbeDialog({
  open,
  onOpenChange,
  connection,
  tasks,
  onProbed,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  connection: WebShellConnection | null;
  tasks: Task[];
  onProbed: (outcome: { session: PostexSession }) => void;
}) {
  const [taskId, setTaskId] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  const [approvalID, setApprovalID] = React.useState<number | null>(null);

  React.useEffect(() => {
    if (open) {
      setTaskId("");
      setError("");
      setApprovalID(null);
    }
  }, [open]);

  const submit = async () => {
    if (!connection) return;
    const id = Number(taskId);
    if (!Number.isSafeInteger(id) || id <= 0) {
      setError(t("Select a task."));
      return;
    }
    setBusy(true);
    setError("");
    setApprovalID(null);
    try {
      const outcome = await api.probeWebShellConnection(connection.id, id);
      onProbed(outcome);
      onOpenChange(false);
    } catch (err) {
      const details = (err as ApiError).details as { status?: string; target_approval_id?: number } | undefined;
      if (details?.status === "target_approval_pending") {
        setApprovalID(details.target_approval_id ?? null);
      } else {
        setError((err as Error).message);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("Probe WebShell connection")}</DialogTitle>
          <DialogDescription>
            {t("Probe validates the target identity under a task. It does not create an action.")}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-2">
          <Label>{t("Task")}</Label>
          <Select value={taskId} onValueChange={setTaskId}>
            <SelectTrigger>
              <SelectValue placeholder={tasks.length ? t("Select a task") : t("No tasks")} />
            </SelectTrigger>
            <SelectContent>
              {tasks.map((task) => (
                <SelectItem key={task.id} value={task.id}>
                  {task.name || task.description || `#${task.id}`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <p className="text-muted-foreground text-xs">
            {t("The connection asset must already be linked to this task.")}
          </p>
        </div>
        {approvalID !== null && (
          <Alert className="border-amber-500/30 bg-amber-500/5">
            <AlertTriangleIcon />
            <AlertTitle>{t("Target approval required")}</AlertTitle>
            <AlertDescription>
              {t("Finish target approval #{id} first, then probe again.", { id: approvalID })}
            </AlertDescription>
          </Alert>
        )}
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={busy || !connection}>
            {busy ? t("Probing…") : t("Probe")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
