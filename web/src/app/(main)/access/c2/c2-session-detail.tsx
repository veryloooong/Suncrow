"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import { AlertTriangleIcon, Link2OffIcon, LinkIcon, RadioTowerIcon, ShieldAlertIcon, SkullIcon } from "lucide-react";
import { toast } from "sonner";

import { AccessActionComposer } from "@/components/access/access-action-composer";
import { AccessActionResult } from "@/components/access/access-action-result";
import { AccessActionTimeline } from "@/components/access/access-action-timeline";
import { AccessAttributionBadge, AccessStatusBadge } from "@/components/access/access-badges";
import { AccessC2TaskPanel } from "@/components/access/access-c2-task-panel";
import { AccessContextBar } from "@/components/access/access-context-bar";
import { AccessEmptyState } from "@/components/access/access-empty";
import { AccessEvidencePanel } from "@/components/access/access-evidence-panel";
import { AccessFileBrowser } from "@/components/access/access-file-browser";
import { BackLink } from "@/components/back-link";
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
import { Textarea } from "@/components/ui/textarea";
import { useAccessEvents } from "@/hooks/use-access-events";
import { useAccessStatus } from "@/hooks/use-access-status";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { isAccessSessionAttributed } from "@/lib/access-attribution";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { AccessActionAccepted, Asset, PostexAction, PostexSession, Task } from "@/lib/types";
import { useAuth } from "@/providers/auth-provider";

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function SettingRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 rounded-md border bg-muted/20 px-2.5 py-2 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="max-w-[65%] truncate font-mono text-xs">{value}</span>
    </div>
  );
}

function newIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return crypto.randomUUID();
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export function C2SessionDetail() {
  const router = useRouter();
  const { can } = useAuth();
  const { status, loading: statusLoading } = useAccessStatus();
  const [idParam] = useQueryState("id", "");
  const [session, setSession] = React.useState<PostexSession | null>(null);
  const [actions, setActions] = React.useState<PostexAction[]>([]);
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [activeAction, setActiveAction] = React.useState<PostexAction | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");
  const [refreshing, setRefreshing] = React.useState(false);
  const [attachOpen, setAttachOpen] = React.useState(false);
  const [killOpen, setKillOpen] = React.useState(false);
  const eventTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);

  const id = Number(idParam);
  const validID = Number.isSafeInteger(id) && id > 0;
  const isBeacon = session?.session_kind === "beacon";
  const attributed = isAccessSessionAttributed(session?.attribution_status);
  const canOperate = can("c2_operate") || can("system_admin");
  const isAdmin = can("system_admin");

  const load = React.useCallback(
    async (quiet = false) => {
      if (!validID) {
        setLoading(false);
        setError(t("Session id is missing."));
        return;
      }
      if (!quiet) setRefreshing(true);
      try {
        const next = await api.accessSession(id);
        const history = await api.accessSessionActions(id, 100);
        const taskResp = await api.tasks(next.company_id);
        setSession(next);
        setActions(history.actions);
        setTasks(taskResp.tasks);
        setError("");
      } catch (err) {
        setError((err as Error).message);
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [id, validID],
  );

  const refreshFromEvent = React.useCallback(() => {
    if (eventTimer.current) clearTimeout(eventTimer.current);
    eventTimer.current = setTimeout(() => void load(true), 350);
  }, [load]);

  useAccessEvents(session?.company_id ?? null, Boolean(status?.enabled), (event) => {
    if (!event.postex_session_id || event.postex_session_id === id) refreshFromEvent();
  });

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    if (!session) return;
    return setVisibleInterval(() => void load(true), 15000);
  }, [session, load]);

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
          await load(true);
        }
      } catch {
        // transient
      }
    }, 2000);
  }, [activeAction, load]);

  const onSubmitted = async (accepted: AccessActionAccepted) => {
    toast.success(
      accepted.status === "awaiting_approval"
        ? t("Task submitted for approval.")
        : accepted.status === "queued"
          ? t("Task queued for the beacon.")
          : t("Task submitted."),
    );
    try {
      setActiveAction(await api.accessAction(accepted.action_id));
    } catch {
      // history refresh will pick it up
    }
    await load(true);
  };

  const detach = async () => {
    if (!session) return;
    try {
      const next = await api.detachAccessSession(session.id);
      setSession(next);
      toast.success(t("Asset detached; new actions are rejected until re-attached."));
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  if (statusLoading || loading) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <Skeleton className="h-16 w-full" />
        <Skeleton className="h-72 w-full" />
      </div>
    );
  }
  if (!status?.enabled) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("C2 session")} />
        <AccessEmptyState
          icon={<ShieldAlertIcon />}
          title={t("Access Plane is disabled")}
          description={t("A SystemAdmin can enable it under System Settings → Access Plane.")}
        />
      </div>
    );
  }
  if (error || !session) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("C2 session")} />
        <AccessEmptyState
          icon={<RadioTowerIcon />}
          title={t("Session not found")}
          description={error || t("The session may have been removed or belongs to another company.")}
          actionLabel={t("Back to C2")}
          onAction={() => router.push("/access/c2")}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-1 flex-col gap-4">
      <PageHeader
        density="compact"
        title={
          <span className="flex items-center gap-2">
            <BackLink fallback="/access/c2" label={t("C2")} />
            {session.hostname || session.target_host || `#${session.id}`}
          </span>
        }
        description={`${session.username || "—"} · ${session.c2_provider_name || t("C2 server")} · ${session.listener_name || "—"}`}
        actions={
          <>
            <RefreshButton onClick={() => void load()} busy={refreshing} />
            {canOperate && !attributed && (
              <Button variant="outline" size="sm" onClick={() => setAttachOpen(true)}>
                <LinkIcon className="size-4" />
                {t("Attach asset")}
              </Button>
            )}
            {canOperate && attributed && (
              <Button variant="outline" size="sm" onClick={() => void detach()}>
                <Link2OffIcon className="size-4" />
                {t("Detach")}
              </Button>
            )}
            {isAdmin && session.status !== "killed" && session.status !== "closed" && (
              <Button variant="outline" size="sm" className="text-destructive" onClick={() => setKillOpen(true)}>
                <SkullIcon className="size-4" />
                {t("Kill implant")}
              </Button>
            )}
          </>
        }
      />

      <div className="flex flex-wrap items-center gap-2">
        <AccessStatusBadge status={session.status} />
        <AccessAttributionBadge status={session.attribution_status} method={session.attribution_method} />
        <span className="text-muted-foreground text-xs">
          {t("C2 route")} · {session.sleep_seconds}s / {session.jitter_percent}% · {t("Last seen")}{" "}
          {formatTime(session.last_seen_at)}
        </span>
        {isBeacon ? (
          <span className="rounded border border-cyan-500/25 bg-cyan-500/10 px-1.5 py-0.5 text-[11px] text-cyan-600 dark:text-cyan-400">
            {t("Beacon")}
          </span>
        ) : (
          <span className="rounded border border-blue-500/25 bg-blue-500/10 px-1.5 py-0.5 text-[11px] text-blue-600 dark:text-blue-400">
            {t("Interactive")}
          </span>
        )}
      </div>

      <AccessContextBar session={session} networkPath="provider" />

      {!attributed && (
        <Alert className="border-amber-500/30 bg-amber-500/5">
          <AlertTriangleIcon />
          <AlertTitle>{t("Session is unattributed")}</AlertTitle>
          <AlertDescription>
            {t("Confirm the asset before any C2 action. Automatic suggestions are never treated as confirmation.")}
          </AlertDescription>
        </Alert>
      )}

      <Tabs defaultValue={isBeacon ? "tasks" : "console"}>
        <TabsList className="flex-wrap">
          {isBeacon && <TabsTrigger value="tasks">{t("Tasks")}</TabsTrigger>}
          {!isBeacon && <TabsTrigger value="console">{t("Console")}</TabsTrigger>}
          <TabsTrigger value="files">{t("Files")}</TabsTrigger>
          <TabsTrigger value="history">{t("History")}</TabsTrigger>
          <TabsTrigger value="evidence">{t("Evidence")}</TabsTrigger>
          <TabsTrigger value="settings">{t("Settings")}</TabsTrigger>
        </TabsList>

        {isBeacon && (
          <TabsContent value="tasks" className="flex flex-col gap-3 pt-2">
            {session.status === "offline" || session.status === "closed" || session.status === "killed" ? (
              <AccessEmptyState
                icon={<RadioTowerIcon />}
                title={t("Session is not executable")}
                description={t("Wait for the beacon to return or sync again.")}
              />
            ) : (
              <>
                <AccessC2TaskPanel
                  session={session}
                  tasks={tasks}
                  canKill={isAdmin}
                  canReconfigure={canOperate}
                  onSubmitted={(accepted) => void onSubmitted(accepted)}
                />
                {activeAction && <AccessActionResult action={activeAction} />}
              </>
            )}
          </TabsContent>
        )}

        {!isBeacon && (
          <TabsContent value="console" className="flex flex-col gap-3 pt-2">
            {session.status !== "active" && session.status !== "idle" ? (
              <Alert className="border-amber-500/30 bg-amber-500/5">
                <AlertTriangleIcon />
                <AlertTitle>{t("Session is not executable")}</AlertTitle>
                <AlertDescription>{t("Current status: {status}.", { status: session.status })}</AlertDescription>
              </Alert>
            ) : (
              <>
                <AccessActionComposer
                  session={session}
                  tasks={tasks}
                  onSubmitted={(accepted) => void onSubmitted(accepted)}
                />
                {activeAction && <AccessActionResult action={activeAction} />}
              </>
            )}
          </TabsContent>
        )}

        <TabsContent value="files" className="pt-2">
          {session.status === "offline" || session.status === "closed" || session.status === "killed" ? (
            <AccessEmptyState
              icon={<RadioTowerIcon />}
              title={t("Session is not executable")}
              description={t("Wait for sync to restore the session.")}
            />
          ) : (
            <AccessFileBrowser session={session} tasks={tasks} kind="c2" onChanged={refreshFromEvent} />
          )}
        </TabsContent>

        <TabsContent value="history" className="pt-2">
          <Card>
            <CardContent className="p-3">
              <AccessActionTimeline
                actions={actions}
                canCancel={canOperate}
                canResolve={can("approve_policy")}
                onChanged={refreshFromEvent}
              />
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="evidence" className="pt-2">
          <AccessEvidencePanel
            session={session}
            refreshKey={actions.length + actions.filter((a) => a.status === "success").length}
          />
        </TabsContent>

        <TabsContent value="settings" className="pt-2">
          <div className="grid gap-2 sm:grid-cols-2">
            <SettingRow label={t("Session")} value={`#${session.id}`} />
            <SettingRow label={t("Kind")} value={session.session_kind || "—"} />
            <SettingRow label={t("Company")} value={session.company_name || String(session.company_id)} />
            <SettingRow label={t("Asset")} value={session.asset_label || "—"} />
            <SettingRow label={t("C2 server")} value={session.c2_provider_name || "—"} />
            <SettingRow label={t("Listener")} value={session.listener_name || "—"} />
            <SettingRow label={t("External ID")} value={session.external_id || "—"} />
            <SettingRow label={t("Hostname")} value={session.hostname || "—"} />
            <SettingRow label={t("User")} value={session.username || "—"} />
            <SettingRow label={t("OS")} value={`${session.os || "—"} ${session.arch || ""}`.trim()} />
            <SettingRow label={t("Process")} value={session.process_name || "—"} />
            <SettingRow label={t("PID")} value={session.pid ? String(session.pid) : "—"} />
            <SettingRow label={t("Target")} value={`${session.target_host || "—"}:${session.target_port || "—"}`} />
            <SettingRow label={t("First seen")} value={formatTime(session.first_seen_at)} />
            <SettingRow label={t("Last seen")} value={formatTime(session.last_seen_at)} />
            <SettingRow label={t("Missed syncs")} value={String(session.missed_sync_count)} />
            <SettingRow label={t("Actions")} value={String(session.action_count)} />
          </div>
        </TabsContent>
      </Tabs>

      <AttachAssetDialog
        open={attachOpen}
        onOpenChange={setAttachOpen}
        session={session}
        isAdmin={isAdmin}
        onAttached={(next) => {
          setSession(next);
          toast.success(t("Asset attached."));
          void load(true);
        }}
      />

      <KillImplantDialog
        open={killOpen}
        onOpenChange={setKillOpen}
        session={session}
        tasks={tasks}
        onSubmitted={(accepted) => {
          setKillOpen(false);
          void onSubmitted(accepted);
        }}
      />
    </div>
  );
}

function AttachAssetDialog({
  open,
  onOpenChange,
  session,
  isAdmin,
  onAttached,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  session: PostexSession;
  isAdmin: boolean;
  onAttached: (session: PostexSession) => void;
}) {
  const [assets, setAssets] = React.useState<Asset[]>([]);
  const [query, setQuery] = React.useState("");
  const [assetId, setAssetId] = React.useState("");
  const [note, setNote] = React.useState("");
  const [manual, setManual] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    if (!open) return;
    setQuery(session.target_host ?? session.hostname ?? "");
    setAssetId("");
    setNote("");
    setManual(false);
    setError("");
    void api
      .assets("", 200, 0, session.company_id)
      .then((resp) => {
        const needle = (session.target_host ?? session.hostname ?? "").toLowerCase();
        const sorted = [...resp.assets].sort((a, b) => {
          const ah = `${a.domain ?? ""} ${a.ip ?? ""}`.toLowerCase();
          const bh = `${b.domain ?? ""} ${b.ip ?? ""}`.toLowerCase();
          return Number(bh.includes(needle)) - Number(ah.includes(needle));
        });
        setAssets(sorted);
      })
      .catch((err) => setError((err as Error).message));
  }, [open, session.company_id, session.hostname, session.target_host]);

  const filtered = assets.filter((asset) => {
    if (!query.trim()) return true;
    const needle = query.toLowerCase();
    return [asset.domain, asset.ip, asset.root_domain, String(asset.id)].some((value) =>
      (value ?? "").toLowerCase().includes(needle),
    );
  });

  const submit = async () => {
    const id = Number(assetId);
    if (!Number.isSafeInteger(id) || id <= 0) {
      setError(t("Select an asset."));
      return;
    }
    if (manual && !note.trim()) {
      setError(t("Manual attribution requires a note."));
      return;
    }
    setBusy(true);
    try {
      const next = await api.attachAccessSession(session.id, id, note.trim(), manual);
      onAttached(next);
      onOpenChange(false);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("Attach asset to this C2 session")}</DialogTitle>
          <DialogDescription>
            {t("The suggestion is not confirmation. Verify the host before linking the session.")}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label>{t("Search assets")}</Label>
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="host / IP / asset id" />
          </div>
          <div className="max-h-52 overflow-y-auto rounded-md border">
            {filtered.length === 0 ? (
              <p className="p-4 text-center text-muted-foreground text-xs">{t("No matching assets.")}</p>
            ) : (
              filtered.slice(0, 50).map((asset) => (
                <button
                  key={asset.id}
                  type="button"
                  onClick={() => setAssetId(String(asset.id))}
                  className={`flex w-full items-center gap-2 border-b px-3 py-2 text-left text-xs last:border-0 hover:bg-muted/40 ${
                    assetId === String(asset.id) ? "bg-muted/60" : ""
                  }`}
                >
                  <span className="font-mono">#{asset.id}</span>
                  <span className="truncate">{asset.domain || asset.ip || asset.app_name || "—"}</span>
                  <span className="ml-auto text-muted-foreground">{asset.type}</span>
                </button>
              ))
            )}
          </div>
          {isAdmin && (
            <label className="flex items-start gap-2 text-xs">
              <input
                type="checkbox"
                checked={manual}
                onChange={(e) => setManual(e.target.checked)}
                className="mt-0.5"
              />
              <span>
                <span className="font-medium">{t("Manual confirmation (operator attested)")}</span>
                <span className="block text-muted-foreground">
                  {t("Use only when automatic identity matching fails. Requires a note and is permanently marked.")}
                </span>
              </span>
            </label>
          )}
          <div className="grid gap-1.5">
            <Label>{t("Note")}</Label>
            <Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={2} />
          </div>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={busy || !assetId || (manual && !note.trim())}>
            {busy ? t("Attaching…") : t("Attach")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function KillImplantDialog({
  open,
  onOpenChange,
  session,
  tasks,
  onSubmitted,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  session: PostexSession;
  tasks: Task[];
  onSubmitted: (accepted: AccessActionAccepted) => void;
}) {
  const [taskId, setTaskId] = React.useState("");
  const [reason, setReason] = React.useState("");
  const [confirm, setConfirm] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    if (open) {
      setTaskId("");
      setReason("");
      setConfirm("");
      setError("");
    }
  }, [open]);

  const submit = async () => {
    const id = Number(taskId);
    if (id <= 0) {
      setError(t("Select a task."));
      return;
    }
    if (!reason.trim() || confirm.trim().toUpperCase() !== "KILL") {
      setError(t("Type KILL and provide a reason."));
      return;
    }
    setBusy(true);
    try {
      const accepted = await api.executeAccessAction(
        session.id,
        {
          action: "task",
          task_id: id,
          provider_task_type: "kill_implant",
          reason: reason.trim(),
        },
        newIdempotencyKey(),
      );
      toast.success(t("Kill task submitted; the session changes only after Sliver confirms."));
      onSubmitted(accepted);
    } catch (err) {
      const detail = (err as { details?: { risk_tier?: string } }).details;
      setError(
        detail?.risk_tier ? t("Kill requires approval by another user with ApprovePolicy.") : (err as Error).message,
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("Kill this implant?")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t(
              "This is a target action, not a local close. It must be approved by another user with ApprovePolicy. Already-queued tasks may still run first.",
            )}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="grid gap-2">
          <div className="grid gap-1.5">
            <Label>{t("Task")}</Label>
            <Select value={taskId} onValueChange={setTaskId}>
              <SelectTrigger>
                <SelectValue placeholder={t("Select a task")} />
              </SelectTrigger>
              <SelectContent>
                {tasks.map((task) => (
                  <SelectItem key={task.id} value={task.id}>
                    {task.name || task.description || `#${task.id}`}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <Label>{t("Reason")}</Label>
            <Textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={2} />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("Type KILL to confirm")}</Label>
            <Input value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </div>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{t("Cancel")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={(event) => {
              event.preventDefault();
              void submit();
            }}
            disabled={busy || confirm.trim().toUpperCase() !== "KILL" || !reason.trim() || !taskId}
          >
            {busy ? t("Submitting…") : t("Submit kill task")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
