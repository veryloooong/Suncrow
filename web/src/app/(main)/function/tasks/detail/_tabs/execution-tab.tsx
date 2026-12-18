"use client";

import * as React from "react";

import {
  ArrowRightIcon,
  ContainerIcon,
  CopyIcon,
  KeyRoundIcon,
  NetworkIcon,
  PlayIcon,
  RefreshCwIcon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  WaypointsIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { ProxyNode, TaskExecutionBinding, TaskPreflightResult, TaskVerifyResult } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

import { TaskSandboxCard } from "./task-sandbox-card";

const STATE_LABEL: Record<string, string> = {
  unbound: "Unbound",
  queued: "Queued",
  assigned: "Assigned",
  dispatched: "Dispatched",
  running: "Running",
  paused_runner_offline: "Paused — runner offline",
  paused_scope_update: "Paused — scope update failed",
  needs_attention: "Needs attention",
  done: "Done",
};

function scopeSummary(binding: TaskExecutionBinding | null): string {
  if (!binding) return "—";
  const domains = binding.scope?.domains ?? [];
  const cidrs = binding.scope?.cidrs ?? [];
  if (domains.length === 0 && cidrs.length === 0) return t("No frozen scope");
  return [...domains, ...cidrs].slice(0, 8).join(", ") + (domains.length + cidrs.length > 8 ? " …" : "");
}

export function ExecutionTab({ taskId }: { taskId: string }) {
  const [binding, setBinding] = React.useState<TaskExecutionBinding | null>(null);
  const [nodes, setNodes] = React.useState<ProxyNode[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [preflightOpen, setPreflightOpen] = React.useState(false);
  const [result, setResult] = React.useState<TaskPreflightResult | null>(null);
  const [released, setReleased] = React.useState(false);
  const [verifyProbe, setVerifyProbe] = React.useState("");
  const [verifying, setVerifying] = React.useState(false);
  const [verifyResult, setVerifyResult] = React.useState<TaskVerifyResult | null>(null);

  const load = React.useCallback(async () => {
    setRefreshing(true);
    try {
      const [current, nodeResp] = await Promise.all([api.taskExecution(taskId), api.proxyNodes({ limit: 200 })]);
      setBinding(current);
      setNodes(nodeResp.items ?? []);
    } catch (err) {
      toast.error(t("Failed to load execution binding: {error}", { error: (err as Error).message }));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [taskId]);

  React.useEffect(() => {
    setBinding(null);
    setResult(null);
    setReleased(false);
    setVerifyResult(null);
    void load();
  }, [load]);

  const worker = nodes.find((node) => node.id === binding?.worker_runner_id);
  const tunnel = nodes.find((node) => node.id === binding?.egress_runner_id);
  const bound = Boolean(binding?.worker_runner_id || binding?.egress_runner_id);
  const localWorker = !binding?.worker_runner_id && Boolean(binding?.egress_runner_id);
  const state = binding?.execution_state ?? "unbound";

  async function release() {
    if (!window.confirm(t("Release this task's egress binding? Active proxy streams will be closed."))) return;
    try {
      await api.taskReleaseExecution(taskId, "released by operator");
      toast.success(t("Execution binding released"));
      setReleased(true);
      await load();
    } catch (err) {
      toast.error(t("Release failed: {error}", { error: (err as Error).message }));
    }
  }

  async function verify() {
    setVerifying(true);
    try {
      const outcome = await api.taskVerifyExecution(taskId, {
        probe_url: verifyProbe.trim() || undefined,
      });
      setVerifyResult(outcome);
      if (outcome.ok) toast.success(t("Link self-test passed"));
      else toast.error(t("Link self-test failed; check the failing plane below"));
    } catch (err) {
      toast.error(t("Self-test could not run: {error}", { error: (err as Error).message }));
    } finally {
      setVerifying(false);
    }
  }

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-3">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              <NetworkIcon className="size-4 text-primary" /> {t("Task execution path")}
            </CardTitle>
            <CardDescription>
              {t(
                "Execution location runs task commands and TaskFS. Egress path forwards target TCP streams. Preflight binds both and freezes the approved scope.",
              )}
            </CardDescription>
            <p className="mt-2 text-muted-foreground text-xs">
              {t(
                "Remote workers send egress traffic back through the panel connector before it reaches the egress node. The egress node never executes task commands.",
              )}
            </p>
          </div>
          <div className="flex gap-2">
            <Button size="sm" onClick={() => setPreflightOpen(true)}>
              <KeyRoundIcon className="size-4" /> {t("Run preflight")}
            </Button>
            <Button variant="outline" size="sm" onClick={() => void load()} disabled={refreshing}>
              <RefreshCwIcon className={cn("size-4", refreshing && "animate-spin")} /> {t("Refresh")}
            </Button>
          </div>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div>
            <p className="text-muted-foreground text-xs">{t("State")}</p>
            <Badge variant="outline" className="mt-1">
              {t(STATE_LABEL[state] ?? state)}
            </Badge>
          </div>
          <div>
            <p className="text-muted-foreground text-xs">{t("Execution location")}</p>
            <p className="mt-1 text-sm">
              {worker?.name ?? (localWorker ? t("Panel local worker") : (binding?.worker_runner_id ?? "—"))}
            </p>
            <p className="text-[10px] text-muted-foreground">
              {worker?.company_name ? `${worker.company_name} · ` : ""}
              {t("Runs commands and TaskFS")}
            </p>
          </div>
          <div>
            <p className="text-muted-foreground text-xs">{t("Egress path")}</p>
            <p className="mt-1 text-sm">{tunnel?.name ?? binding?.egress_runner_id ?? "—"}</p>
            <p className="text-[10px] text-muted-foreground">
              {tunnel?.company_name ? `${tunnel.company_name} · ` : ""}
              {t("Forwards streams only")}
            </p>
          </div>
          <div>
            <p className="text-muted-foreground text-xs">{t("Scope revision")}</p>
            <p className="mt-1 font-mono text-sm">{binding?.scope_revision ?? 0}</p>
          </div>
          <div className="sm:col-span-2 lg:col-span-4">
            <p className="text-muted-foreground text-xs">{t("Frozen scope")}</p>
            <p className="mt-1 break-all font-mono text-xs">{loading ? t("Loading…") : scopeSummary(binding)}</p>
          </div>
          {bound && (
            <div className="sm:col-span-2 lg:col-span-4">
              <TaskRoutePreview
                worker={worker?.name ?? (localWorker ? t("Panel local worker") : (binding?.worker_runner_id ?? "—"))}
                tunnel={tunnel?.name ?? binding?.egress_runner_id ?? "—"}
                localWorker={localWorker}
              />
            </div>
          )}
          {binding?.reservation && (
            <div className="sm:col-span-2 lg:col-span-4">
              <p className="text-muted-foreground text-xs">{t("Reservation")}</p>
              <p className="mt-1 flex flex-wrap items-center gap-2 text-xs">
                <Badge variant="outline">{binding.reservation.status}</Badge>
                <span className="font-mono">{binding.reservation.reservation_id}</span>
                <span className="text-muted-foreground">
                  {t("expires {time}", { time: new Date(binding.reservation.expires_at).toLocaleString() })}
                </span>
                <span className="text-muted-foreground">
                  {binding.reservation.active_streams}/{binding.reservation.max_streams} {t("streams")}
                </span>
              </p>
            </div>
          )}
          {state === "paused_runner_offline" && (
            <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 p-3 text-amber-800 text-sm sm:col-span-2 lg:col-span-4 dark:text-amber-300">
              <ShieldAlertIcon className="mt-0.5 size-4 shrink-0" />
              {t(
                "The bound worker or tunnel went offline, or the egress reservation expired. The task is paused and its reservation was revoked; run preflight again after the node reconnects.",
              )}
            </div>
          )}
          {state === "paused_scope_update" && (
            <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 p-3 text-amber-800 text-sm sm:col-span-2 lg:col-span-4 dark:text-amber-300">
              <ShieldAlertIcon className="mt-0.5 size-4 shrink-0" />
              {t(
                "The scope edit could not be applied to both bound agents, so the task was paused and its reservation was revoked. Run preflight again with the new scope.",
              )}
            </div>
          )}
          {bound && (
            <div className="sm:col-span-2 lg:col-span-4">
              <Button variant="outline" size="sm" onClick={() => void release()}>
                {t("Release binding")}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      {binding?.reservation && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <PlayIcon className="size-4 text-primary" /> {t("Link self-test")}
            </CardTitle>
            <CardDescription>
              {t(
                "Runs id/pwd at the execution location, round-trips a TaskFS marker into the task container, and optionally fetches a URL through the egress path. Use it after preflight and before starting a task.",
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="flex flex-col gap-2 sm:flex-row">
              <Input
                value={verifyProbe}
                onChange={(event) => setVerifyProbe(event.target.value)}
                placeholder={t("Optional probe URL, e.g. http://10.0.0.5:8080/")}
                className="font-mono text-xs"
              />
              <Button size="sm" onClick={() => void verify()} disabled={verifying}>
                <PlayIcon className={cn("size-4", verifying && "animate-pulse")} />
                {t("Run self-test")}
              </Button>
            </div>
            {verifyResult && (
              <div className="space-y-2">
                <p className="text-muted-foreground text-xs">
                  {t("Execution plane: {plane}", {
                    plane: verifyResult.execution_plane === "runner" ? t("Remote worker") : t("Panel local worker"),
                  })}
                </p>
                <ul className="space-y-1">
                  {verifyResult.checks.map((check) => (
                    <li key={check.name} className="flex items-start gap-2 rounded-md border p-2 text-xs">
                      <Badge
                        variant="outline"
                        className={cn(
                          "shrink-0 uppercase",
                          check.skipped
                            ? "text-muted-foreground"
                            : check.ok
                              ? "border-emerald-500/40 text-emerald-600"
                              : "border-destructive/40 text-destructive",
                        )}
                      >
                        {check.skipped ? t("skipped") : check.ok ? t("ok") : t("failed")}
                      </Badge>
                      <div className="min-w-0 flex-1">
                        <p className="font-medium">
                          {check.name}
                          <span className="ml-2 font-normal text-muted-foreground">{check.duration_ms} ms</span>
                        </p>
                        <p className="mt-0.5 break-all font-mono text-[11px] text-muted-foreground">{check.detail}</p>
                      </div>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {result?.egress_token && (
        <Card className="border-emerald-500/30">
          <CardHeader>
            <CardTitle className="text-base">{t("Reservation token")}</CardTitle>
            <CardDescription>
              {t(
                "This token is shown once. It is already installed in the worker agent's memory; do not write it to task logs or evidence.",
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex gap-2">
              <Input readOnly value={result.egress_token} className="font-mono text-xs" />
              <Button
                type="button"
                variant="outline"
                size="icon"
                onClick={async () => {
                  if (await copyText(result.egress_token)) toast.success(t("Token copied"));
                  else toast.error(t("Copy failed; select the text manually to copy"));
                }}
              >
                <CopyIcon className="size-4" />
              </Button>
            </div>
            <p className="text-muted-foreground text-xs">
              {t("Execution location {worker} → panel connector → egress path {tunnel}, revision {revision}.", {
                worker: result.worker.name,
                tunnel: result.tunnel.name,
                revision: result.binding.scope_revision,
              })}
            </p>
          </CardContent>
        </Card>
      )}
      {released && !result && (
        <p className="text-muted-foreground text-sm">{t("The previous token is no longer valid.")}</p>
      )}

      <TaskSandboxCard taskId={taskId} />

      <PreflightDialog
        open={preflightOpen}
        onOpenChange={setPreflightOpen}
        taskId={taskId}
        nodes={nodes}
        onDone={(preflight) => {
          setResult(preflight);
          setReleased(false);
          void load();
        }}
      />
    </div>
  );
}

function PreflightDialog({
  open,
  onOpenChange,
  taskId,
  nodes,
  onDone,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  taskId: string;
  nodes: ProxyNode[];
  onDone: (result: TaskPreflightResult) => void;
}) {
  const [workerId, setWorkerId] = React.useState("auto");
  const [tunnelId, setTunnelId] = React.useState("auto");
  const [ttl, setTTL] = React.useState("60");
  const [maxStreams, setMaxStreams] = React.useState("16");
  const [capabilities, setCapabilities] = React.useState("exec,egress");
  const [busy, setBusy] = React.useState(false);

  const workers = nodes.filter(
    (node) => node.execution_mode === "worker" && node.status === "online" && node.desired_state === "active",
  );
  const tunnels = nodes.filter(
    (node) => node.execution_mode === "tunnel" && node.status === "online" && node.desired_state === "active",
  );
  let selectedWorker = workers.find((node) => node.id === workerId)?.name ?? "—";
  if (workerId === "local") selectedWorker = t("Panel local worker");
  else if (workerId === "auto") selectedWorker = t("Auto (same company as egress)");
  const selectedTunnel =
    tunnelId === "auto"
      ? t("Auto (authorized companies, full scope)")
      : (tunnels.find((node) => node.id === tunnelId)?.name ?? "—");

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setBusy(true);
    try {
      const result = await api.taskPreflight(taskId, {
        worker_runner_id: workerId === "auto" || workerId === "local" ? undefined : workerId,
        local_worker: workerId === "local",
        egress_runner_id: tunnelId === "auto" ? undefined : tunnelId,
        required_capabilities: capabilities
          .split(",")
          .map((value) => value.trim())
          .filter(Boolean),
        ttl_seconds: Number(ttl) * 60,
        max_streams: Number(maxStreams),
      });
      toast.success(t("Preflight complete; scope revision {revision}", { revision: result.binding.scope_revision }));
      onOpenChange(false);
      onDone(result);
    } catch (err) {
      toast.error(t("Preflight failed: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{t("Run execution preflight")}</DialogTitle>
            <DialogDescription>
              {t(
                "Choose where task commands run and where target TCP streams leave. Preflight binds both nodes, freezes the approved scope and installs a reservation.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <Label>{t("Execution location")}</Label>
            <Select value={workerId} onValueChange={setWorkerId}>
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{t("Auto (same company as egress)")}</SelectItem>
                <SelectItem value="local">{t("Panel local worker")}</SelectItem>
                {workers.map((node) => (
                  <SelectItem key={node.id} value={node.id}>
                    {node.name} · {node.company_name} · {node.running_tasks}/{node.capacity}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-[11px] text-muted-foreground">
              {t("Where task commands, tools and TaskFS run. This is not the network exit.")}
            </p>
          </div>
          <div className="space-y-2">
            <Label>{t("Egress path")}</Label>
            <Select value={tunnelId} onValueChange={setTunnelId}>
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{t("Auto (authorized companies, full scope)")}</SelectItem>
                {tunnels.map((node) => (
                  <SelectItem key={node.id} value={node.id}>
                    {node.name} · {node.company_name} · {node.active_proxy_streams}/{node.capacity}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-[11px] text-muted-foreground">
              {t("Where target TCP streams leave. It forwards streams only and never runs task commands.")}
            </p>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-2">
              <Label htmlFor="preflight-ttl">{t("Reservation TTL (minutes)")}</Label>
              <Input
                id="preflight-ttl"
                type="number"
                min={5}
                max={1440}
                value={ttl}
                onChange={(event) => setTTL(event.target.value)}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="preflight-streams">{t("Max streams")}</Label>
              <Input
                id="preflight-streams"
                type="number"
                min={1}
                max={64}
                value={maxStreams}
                onChange={(event) => setMaxStreams(event.target.value)}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="preflight-caps">{t("Required capabilities")}</Label>
              <Input
                id="preflight-caps"
                value={capabilities}
                onChange={(event) => setCapabilities(event.target.value)}
                placeholder="exec,egress"
              />
            </div>
          </div>
          <TaskRoutePreview
            worker={selectedWorker}
            tunnel={selectedTunnel}
            localWorker={workerId === "local"}
            pending
          />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={busy}>
              {busy ? t("Binding…") : t("Bind and install")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function TaskRoutePreview({
  worker,
  tunnel,
  localWorker,
  pending = false,
}: {
  worker: string;
  tunnel: string;
  localWorker: boolean;
  pending?: boolean;
}) {
  return (
    <div className="rounded-lg border bg-muted/30 p-3">
      <div className="flex items-center justify-between gap-2">
        <p className="font-medium text-xs">{t("Route preview")}</p>
        {pending && <span className="text-[10px] text-muted-foreground">{t("Not bound yet")}</span>}
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs">
        <Badge variant="outline" className="gap-1 font-normal">
          <ContainerIcon className="size-3" />
          {worker}
        </Badge>
        <ArrowRightIcon className="size-3 text-muted-foreground" />
        {!localWorker && (
          <>
            <Badge variant="outline" className="font-normal">
              {t("Panel connector")}
            </Badge>
            <ArrowRightIcon className="size-3 text-muted-foreground" />
          </>
        )}
        <Badge variant="outline" className="gap-1 font-normal">
          <WaypointsIcon className="size-3" />
          {tunnel}
        </Badge>
        <ArrowRightIcon className="size-3 text-muted-foreground" />
        <Badge variant="outline" className="gap-1 font-normal">
          <ShieldCheckIcon className="size-3" />
          {t("Frozen company scope")}
        </Badge>
      </div>
      <p className="mt-2 text-[11px] text-muted-foreground">
        {localWorker
          ? t("Task commands run in the panel environment. Only target traffic goes through the egress node.")
          : t(
              "Task commands run on the remote execution node; its target traffic returns to the panel connector, then leaves through the egress node.",
            )}
      </p>
    </div>
  );
}
