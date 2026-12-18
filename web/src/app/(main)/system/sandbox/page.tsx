"use client";

import * as React from "react";

import Link from "next/link";

import {
  BoxesIcon,
  ContainerIcon,
  NetworkIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  SearchIcon,
  ShieldAlertIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { SandboxActionDialog, type SandboxTaskAction } from "@/components/sandbox/sandbox-action-dialog";
import {
  SandboxComponentBadge,
  SandboxCpuCell,
  SandboxMemoryCell,
  SandboxPidsCell,
  SandboxStateBadge,
  sandboxPoolPercent,
  shortContainerId,
} from "@/components/sandbox/sandbox-metrics";
import { StatCard } from "@/components/stat-card";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import { setVisibleInterval } from "@/lib/polling";
import type {
  SandboxContainerInfo,
  SandboxPruneResult,
  SandboxRunnerStatus,
  SandboxStatusResponse,
  TaskNetworkPoolStatus,
} from "@/lib/types";
import { cn } from "@/lib/utils";

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function containerMatches(container: SandboxContainerInfo, needle: string): boolean {
  return (
    container.task_id.toLowerCase().includes(needle) ||
    container.container_id.toLowerCase().includes(needle) ||
    (container.name ?? "").toLowerCase().includes(needle) ||
    container.component.toLowerCase().includes(needle) ||
    container.state.toLowerCase().includes(needle)
  );
}

function poolBarTone(percent: number): string {
  if (percent >= 90) return "bg-red-500";
  if (percent >= 75) return "bg-amber-500";
  return "bg-sky-500";
}

export default function SandboxPage() {
  const [status, setStatus] = React.useState<SandboxStatusResponse | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [query, setQuery] = React.useState("");
  const [action, setAction] = React.useState<SandboxTaskAction | null>(null);
  const [pruneOpen, setPruneOpen] = React.useState(false);
  const [pruning, setPruning] = React.useState(false);
  const [pruneResult, setPruneResult] = React.useState<SandboxPruneResult | null>(null);

  const load = React.useCallback(async (withStats: boolean, showSpinner = false) => {
    if (showSpinner) setRefreshing(true);
    try {
      const next = await api.sandboxStatus(withStats);
      setStatus(next);
      setLoadError(null);
    } catch (err) {
      setLoadError(errorText(err));
    } finally {
      setLoading(false);
      if (showSpinner) setRefreshing(false);
    }
  }, []);

  React.useEffect(() => {
    void (async () => {
      await load(false);
      await load(true);
    })();
    return setVisibleInterval(() => load(true), 8000);
  }, [load]);

  const runners = status?.runners ?? [];
  const readyRunners = runners.filter((runner) => runner.ok);
  const totalRunning = runners.reduce((sum, runner) => sum + (runner.running ?? 0), 0);
  const totalStopped = runners.reduce((sum, runner) => sum + (runner.stopped ?? 0), 0);
  const pools = runners
    .map((runner) => runner.task_network_pool)
    .filter((pool): pool is TaskNetworkPoolStatus => Boolean(pool));
  const poolUsed = pools.reduce((sum, pool) => sum + pool.used, 0);
  const poolCapacity = pools.reduce((sum, pool) => sum + pool.capacity, 0);

  const filteredRunners = React.useMemo(() => {
    const list = status?.runners ?? [];
    const needle = query.trim().toLowerCase();
    if (!needle) return list;
    const out: SandboxRunnerStatus[] = [];
    for (const runner of list) {
      const runnerMatch =
        runner.key.toLowerCase().includes(needle) || (runner.runner_id ?? "").toLowerCase().includes(needle);
      const containers = runnerMatch
        ? runner.containers
        : runner.containers.filter((container) => containerMatches(container, needle));
      if (!runner.ok || containers.length > 0) out.push({ ...runner, containers });
    }
    return out;
  }, [status, query]);

  async function prune() {
    setPruning(true);
    setPruneResult(null);
    try {
      const result = await api.pruneSandboxes();
      setPruneResult(result);
      setPruneOpen(false);
      const message = t("Pruned {containers} containers and {networks} networks", {
        containers: result.containers,
        networks: result.networks,
      });
      if (result.errors && result.errors.length > 0) toast.warning(message);
      else toast.success(message);
      await load(true);
    } catch (err) {
      toast.error(t("Prune failed: {error}", { error: errorText(err) }));
    } finally {
      setPruning(false);
    }
  }

  const description = t("Monitor and manage task sandbox containers across the local runner and online workers.");

  if (status && status.mode !== "required") {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("Sandbox")} description={description} />
        <Alert>
          <ShieldAlertIcon />
          <AlertTitle>{t("Sandbox is disabled")}</AlertTitle>
          <AlertDescription>
            {t(
              "This panel is running with SUNCROW_SANDBOX=off. Per-task worker containers, egress proxies and task networks are not used.",
            )}
          </AlertDescription>
        </Alert>
      </div>
    );
  }

  if (loading && !status) {
    return (
      <div className="flex flex-1 flex-col gap-4">
        <PageHeader title={t("Sandbox")} description={description} />
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((key) => (
            <Skeleton key={key} className="h-20" />
          ))}
        </div>
        <Skeleton className="h-64" />
      </div>
    );
  }

  let content: React.ReactNode;
  if (runners.length === 0) {
    content = (
      <Card>
        <CardContent className="flex flex-col items-center gap-2 py-10 text-center">
          <ContainerIcon className="size-8 text-muted-foreground" />
          <p className="font-medium text-sm">{t("No sandbox runners are connected")}</p>
          <p className="max-w-lg text-muted-foreground text-xs">
            {t("Check SUNCROW_RUNNER_URL and SUNCROW_RUNNER_TOKEN on the panel, or bring a worker runner online.")}
          </p>
        </CardContent>
      </Card>
    );
  } else if (filteredRunners.length === 0) {
    content = (
      <Card>
        <CardContent className="py-8 text-center text-muted-foreground text-sm">
          {t("No containers match the filter.")}
        </CardContent>
      </Card>
    );
  } else {
    content = filteredRunners.map((runner) => <RunnerCard key={runner.key} runner={runner} onAction={setAction} />);
  }

  return (
    <div className="flex flex-1 flex-col gap-4">
      <PageHeader
        title={t("Sandbox")}
        description={description}
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => void load(true, true)} disabled={refreshing}>
              <RefreshCwIcon className={cn("size-4", refreshing && "animate-spin")} /> {t("Refresh")}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setPruneOpen(true)}
              disabled={pruning || !status || status.mode !== "required"}
            >
              <Trash2Icon className="size-4" /> {t("Prune")}
            </Button>
          </>
        }
      />

      {loadError ? (
        <Alert variant="destructive">
          <ShieldAlertIcon />
          <AlertTitle>{t("Failed to load sandbox status")}</AlertTitle>
          <AlertDescription>{loadError}</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          compact
          label={t("Runners")}
          value={`${readyRunners.length}/${runners.length}`}
          icon={<BoxesIcon className="size-4" />}
          tone="primary"
        />
        <StatCard
          compact
          label={t("Running")}
          value={totalRunning}
          icon={<ContainerIcon className="size-4" />}
          tone="emerald"
        />
        <StatCard
          compact
          label={t("Stopped")}
          value={totalStopped}
          icon={<ShieldAlertIcon className="size-4" />}
          tone={totalStopped > 0 ? "amber" : "muted"}
        />
        <StatCard
          compact
          label={t("Task network pool")}
          value={poolCapacity > 0 ? `${poolUsed}/${poolCapacity}` : "—"}
          icon={<NetworkIcon className="size-4" />}
          tone={poolCapacity > 0 && poolUsed / poolCapacity >= 0.9 ? "red" : "sky"}
        />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full max-w-sm">
          <SearchIcon className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t("Filter by task, container, component or runner…")}
            className="h-8 pl-8"
          />
        </div>
        <span className="text-muted-foreground text-xs">
          {t("Updated {time}", { time: formatShortDateTime(status?.collected_at) || "—" })}
        </span>
      </div>

      {pruneResult && (pruneResult.errors?.length ?? 0) > 0 ? (
        <Alert variant="destructive">
          <ShieldAlertIcon />
          <AlertTitle>{t("Prune finished with errors")}</AlertTitle>
          <AlertDescription>
            <ul className="list-disc space-y-0.5 pl-4">
              {pruneResult.errors?.map((message) => (
                <li key={message} className="break-all font-mono text-xs">
                  {message}
                </li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      ) : null}

      {content}

      <SandboxActionDialog
        action={action}
        onOpenChange={(open) => {
          if (!open) setAction(null);
        }}
        onDone={() => void load(true)}
      />

      <AlertDialog
        open={pruneOpen}
        onOpenChange={(open) => {
          if (!pruning) setPruneOpen(open);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Prune sandbox resources?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "Removes sandbox resources for tasks that are missing, finished or no longer active, plus untracked/stopped containers and containerless orphan networks. Running and paused tasks are not touched.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={pruning}>{t("Cancel")}</AlertDialogCancel>
            <Button variant="destructive" disabled={pruning} onClick={() => void prune()}>
              {pruning ? t("Working…") : t("Prune")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function RunnerCard({
  runner,
  onAction,
}: {
  runner: SandboxRunnerStatus;
  onAction: (action: SandboxTaskAction) => void;
}) {
  const pool = runner.task_network_pool;
  const poolPercent = pool ? sandboxPoolPercent(pool.used, pool.capacity) : 0;

  return (
    <Card>
      <CardHeader className="gap-2">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <CardTitle className="flex flex-wrap items-center gap-2 text-base">
              <ContainerIcon className="size-4 text-primary" />
              {runner.key === "local" ? t("Local runner") : t("Worker runner")}
              <span className="font-mono font-normal text-muted-foreground text-xs">{runner.key}</span>
              {runner.ok ? (
                <Badge variant="outline" className="border-emerald-500/40 text-emerald-600 dark:text-emerald-400">
                  {t("Connected")}
                </Badge>
              ) : (
                <Badge variant="outline" className="border-destructive/40 text-destructive">
                  {t("Unavailable")}
                </Badge>
              )}
            </CardTitle>
            <CardDescription className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs">
              {runner.runner_id ? (
                <span>
                  {t("Runner ID")}: <span className="font-mono">{runner.runner_id}</span>
                </span>
              ) : null}
              {runner.version ? (
                <span>
                  {t("Version")}: <span className="font-mono">{runner.version}</span>
                </span>
              ) : null}
              {runner.ok ? (
                <>
                  <span>
                    {t("Workers")}: <span className="font-mono">{runner.workers}</span>
                  </span>
                  <span>
                    {t("Running")}: <span className="font-mono">{runner.running}</span>
                  </span>
                  <span>
                    {t("Stopped")}: <span className="font-mono">{runner.stopped}</span>
                  </span>
                </>
              ) : null}
            </CardDescription>
          </div>
          {pool ? (
            <div className="w-full max-w-64">
              <div className="flex items-baseline justify-between gap-2 text-xs">
                <span className="text-muted-foreground">{t("Task network pool")}</span>
                <span className="font-mono tabular-nums">
                  {pool.used}/{pool.capacity}
                </span>
              </div>
              <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-muted">
                <div
                  className={cn("h-full rounded-full", poolBarTone(poolPercent))}
                  style={{ width: `${poolPercent}%` }}
                />
              </div>
              <p className="mt-1 font-mono text-[10px] text-muted-foreground">
                {pool.cidr} · /{pool.subnet_bits}
              </p>
            </div>
          ) : null}
        </div>
        {!runner.ok ? (
          <Alert variant="destructive" className="mt-1">
            <ShieldAlertIcon />
            <AlertDescription className="break-all font-mono text-xs">
              {runner.error ?? t("No response from this runner.")}
            </AlertDescription>
          </Alert>
        ) : null}
      </CardHeader>
      {runner.ok ? (
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead>{t("Task")}</TableHead>
                <TableHead>{t("Component")}</TableHead>
                <TableHead>{t("State")}</TableHead>
                <TableHead>{t("CPU")}</TableHead>
                <TableHead>{t("Memory")}</TableHead>
                <TableHead>{t("PIDs")}</TableHead>
                <TableHead>{t("Container")}</TableHead>
                <TableHead>{t("Created")}</TableHead>
                <TableHead className="text-right">{t("Actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {runner.containers.length === 0 ? (
                <TableRow className="hover:bg-transparent">
                  <TableCell colSpan={9} className="py-8 text-center text-muted-foreground">
                    {t("No sandbox containers")}
                  </TableCell>
                </TableRow>
              ) : (
                runner.containers.map((container) => (
                  <TableRow key={container.container_id || `${container.task_id}-${container.component}`}>
                    <TableCell>
                      {container.task_id ? (
                        <Link
                          href={`/function/tasks/detail?id=${encodeURIComponent(container.task_id)}`}
                          className="font-mono text-primary text-xs hover:underline"
                        >
                          #{container.task_id}
                        </Link>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                      {!container.tracked ? (
                        <Badge variant="outline" className="ml-1.5 text-[10px] text-amber-600 dark:text-amber-400">
                          {t("Untracked")}
                        </Badge>
                      ) : null}
                    </TableCell>
                    <TableCell>
                      <SandboxComponentBadge component={container.component} />
                    </TableCell>
                    <TableCell>
                      <SandboxStateBadge state={container.state} />
                    </TableCell>
                    <TableCell>
                      <SandboxCpuCell value={container.cpu_percent} />
                    </TableCell>
                    <TableCell>
                      <SandboxMemoryCell bytes={container.memory_bytes} limitBytes={container.memory_limit_bytes} />
                    </TableCell>
                    <TableCell>
                      <SandboxPidsCell value={container.pids} />
                    </TableCell>
                    <TableCell>
                      <span className="font-mono text-muted-foreground text-xs" title={container.container_id}>
                        {shortContainerId(container.container_id) || "—"}
                      </span>
                    </TableCell>
                    <TableCell className="text-muted-foreground text-xs">
                      {formatShortDateTime(container.created_at) || "—"}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex justify-end gap-1">
                        {container.component === "worker" ? (
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7"
                            disabled={!container.task_id}
                            onClick={() => onAction({ kind: "rebuild", taskId: container.task_id })}
                          >
                            <RotateCcwIcon className="size-3.5" /> {t("Rebuild")}
                          </Button>
                        ) : null}
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-7 text-destructive"
                          disabled={!container.task_id}
                          onClick={() => onAction({ kind: "remove", taskId: container.task_id })}
                        >
                          <Trash2Icon className="size-3.5" /> {t("Remove")}
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      ) : null}
    </Card>
  );
}
