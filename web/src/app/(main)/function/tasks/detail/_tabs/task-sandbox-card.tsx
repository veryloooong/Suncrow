"use client";

import * as React from "react";

import { ContainerIcon, RefreshCwIcon, RotateCcwIcon, ShieldAlertIcon, Trash2Icon } from "lucide-react";

import { SandboxActionDialog, type SandboxTaskAction } from "@/components/sandbox/sandbox-action-dialog";
import {
  SandboxComponentBadge,
  SandboxCpuCell,
  SandboxMemoryCell,
  SandboxPidsCell,
  SandboxStateBadge,
  shortContainerId,
} from "@/components/sandbox/sandbox-metrics";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import { setVisibleInterval } from "@/lib/polling";
import type { SandboxContainerInfo, SandboxTaskStatusResponse } from "@/lib/types";
import { cn } from "@/lib/utils";
import { useAuth } from "@/providers/auth-provider";

export function TaskSandboxCard({ taskId }: { taskId: string }) {
  const { can } = useAuth();
  const canOperate = can("operate");
  const [status, setStatus] = React.useState<SandboxTaskStatusResponse | null>(null);
  const [refreshing, setRefreshing] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [action, setAction] = React.useState<SandboxTaskAction | null>(null);
  const taskRef = React.useRef(taskId);
  taskRef.current = taskId;

  const load = React.useCallback(
    async (withStats: boolean, showSpinner = false) => {
      if (showSpinner) setRefreshing(true);
      try {
        const next = await api.sandboxTask(taskId, withStats);
        if (taskRef.current === taskId) {
          setStatus(next);
          setLoadError(null);
        }
      } catch (err) {
        if (taskRef.current === taskId) {
          setLoadError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (showSpinner && taskRef.current === taskId) setRefreshing(false);
      }
    },
    [taskId],
  );

  React.useEffect(() => {
    setStatus(null);
    setLoadError(null);
    setAction(null);
    void load(false);
    void load(true);
    return setVisibleInterval(() => load(true), 8000);
  }, [load]);

  // A sandbox-off deployment has no per-task containers; keep the tab clean.
  if (status && status.mode === "off") return null;

  const containers = status?.containers ?? [];
  let body: React.ReactNode = null;
  if (!status && !loadError) {
    body = <p className="text-muted-foreground text-sm">{t("Loading…")}</p>;
  } else if (status && !status.available) {
    body = (
      <p className="text-muted-foreground text-sm">
        {status.error
          ? `${t("Sandbox management is unavailable")}: ${status.error}`
          : t("Sandbox management is unavailable for this deployment.")}
      </p>
    );
  } else if (status) {
    body =
      containers.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          {t("No sandbox containers for this task. The worker is created on the first sandboxed command.")}
        </p>
      ) : (
        <div className="grid gap-2">
          {containers.map((container) => (
            <TaskContainerRow
              key={container.container_id || `${container.component}-${container.name ?? ""}`}
              container={container}
              taskId={taskId}
              canOperate={canOperate}
              onAction={setAction}
            />
          ))}
        </div>
      );
  }

  return (
    <Card>
      <CardHeader className="flex flex-row items-start justify-between gap-3 space-y-0">
        <div>
          <CardTitle className="flex flex-wrap items-center gap-2 text-base">
            <ContainerIcon className="size-4 text-primary" /> {t("Task sandbox")}
            {status?.task_status ? (
              <Badge variant="outline" className="font-normal">
                {status.task_status}
              </Badge>
            ) : null}
          </CardTitle>
          <CardDescription>
            {t(
              "Per-task worker and egress containers created on demand by sandbox commands. Rebuilding replaces the worker; removing deletes all sandbox resources for this task.",
            )}
          </CardDescription>
        </div>
        <Button variant="outline" size="sm" onClick={() => void load(true, true)} disabled={refreshing}>
          <RefreshCwIcon className={cn("size-4", refreshing && "animate-spin")} /> {t("Refresh")}
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        {loadError ? (
          <Alert variant="destructive">
            <ShieldAlertIcon />
            <AlertDescription className="break-all font-mono text-xs">{loadError}</AlertDescription>
          </Alert>
        ) : null}
        {body}
      </CardContent>
      <SandboxActionDialog
        action={action}
        onOpenChange={(open) => {
          if (!open) setAction(null);
        }}
        onDone={() => void load(true)}
      />
    </Card>
  );
}

function TaskContainerRow({
  container,
  taskId,
  canOperate,
  onAction,
}: {
  container: SandboxContainerInfo;
  taskId: string;
  canOperate: boolean;
  onAction: (action: SandboxTaskAction) => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border p-3">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <SandboxComponentBadge component={container.component} />
        <SandboxStateBadge state={container.state} />
        {!container.tracked ? (
          <Badge variant="outline" className="text-[10px] text-amber-600 dark:text-amber-400">
            {t("Untracked")}
          </Badge>
        ) : null}
        {container.runner_key ? (
          <span className="text-muted-foreground text-xs">
            {t("Runner")}: <span className="font-mono">{container.runner_key}</span>
          </span>
        ) : null}
      </div>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-muted-foreground text-xs">
        <div className="flex items-center gap-1.5">
          {t("CPU")} <SandboxCpuCell value={container.cpu_percent} />
        </div>
        <div className="flex items-center gap-1.5">
          {t("Memory")} <SandboxMemoryCell bytes={container.memory_bytes} limitBytes={container.memory_limit_bytes} />
        </div>
        <div className="flex items-center gap-1.5">
          {t("PIDs")} <SandboxPidsCell value={container.pids} />
        </div>
        {container.created_at ? (
          <span>
            {t("Created")} {formatShortDateTime(container.created_at)}
          </span>
        ) : null}
        {container.container_id ? (
          <span className="font-mono" title={container.container_id}>
            {shortContainerId(container.container_id)}
          </span>
        ) : null}
      </div>

      {canOperate ? (
        <div className="ml-auto flex gap-1">
          {container.component === "worker" ? (
            <Button size="sm" variant="outline" className="h-7" onClick={() => onAction({ kind: "rebuild", taskId })}>
              <RotateCcwIcon className="size-3.5" /> {t("Rebuild")}
            </Button>
          ) : null}
          <Button
            size="sm"
            variant="ghost"
            className="h-7 text-destructive"
            onClick={() => onAction({ kind: "remove", taskId })}
          >
            <Trash2Icon className="size-3.5" /> {t("Remove")}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
