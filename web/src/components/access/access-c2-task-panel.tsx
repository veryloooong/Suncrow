"use client";

import * as React from "react";

import { PlayIcon, RadioTowerIcon, ShieldAlertIcon } from "lucide-react";

import { AccessRiskBadge, riskNeedsApproval } from "@/components/access/access-badges";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { type ApiError, api } from "@/lib/api";
import type { AccessActionAccepted, AccessActionPreview, PostexSession, Task } from "@/lib/types";

function newIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return crypto.randomUUID();
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

type Operation = "exec" | "ps" | "pwd" | "cd" | "terminate_process" | "kill_implant" | "reconfigure";

export function AccessC2TaskPanel({
  session,
  tasks,
  canKill = false,
  canReconfigure = true,
  onSubmitted,
}: {
  session: PostexSession;
  tasks: Task[];
  canKill?: boolean;
  canReconfigure?: boolean;
  onSubmitted: (accepted: AccessActionAccepted) => void;
}) {
  const [taskId, setTaskId] = React.useState("");
  const [operation, setOperation] = React.useState<Operation>("exec");
  const [command, setCommand] = React.useState("");
  const [path, setPath] = React.useState("");
  const [pid, setPid] = React.useState("");
  const [intervalSeconds, setIntervalSeconds] = React.useState("60");
  const [jitterPercent, setJitterPercent] = React.useState("10");
  const [reason, setReason] = React.useState("");
  const [preview, setPreview] = React.useState<AccessActionPreview | null>(null);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  const parsedTaskID = Number(taskId);
  const needsPath = operation === "cd";
  const needsPid = operation === "terminate_process";
  const needsCommand = operation === "exec";
  const needsReconfigure = operation === "reconfigure";
  const destructive = ["terminate_process", "kill_implant", "reconfigure"].includes(operation);
  const selectedTask = tasks.find((task) => String(task.id) === String(parsedTaskID));
  const interval = Number(intervalSeconds);
  const jitter = Number(jitterPercent);
  const intervalValid = Number.isSafeInteger(interval) && interval > 0 && interval <= 86400;
  const jitterValid = Number.isSafeInteger(jitter) && jitter >= 0 && jitter <= 100;

  const canSubmit =
    parsedTaskID > 0 &&
    (!needsCommand || command.trim() !== "") &&
    (!needsPath || path.trim() !== "") &&
    (!needsPid || Number(pid) > 0) &&
    (!needsReconfigure || (intervalValid && jitterValid)) &&
    (!destructive || reason.trim() !== "") &&
    !busy;

  const runPreview = async () => {
    if (parsedTaskID <= 0) return;
    if (needsReconfigure && !intervalValid) {
      setError(t("Interval must be between 1 and 86400 seconds."));
      return;
    }
    if (needsReconfigure && !jitterValid) {
      setError(t("Jitter must be between 0 and 100."));
      return;
    }
    setBusy(true);
    setError("");
    try {
      const next = await api.previewAccessAction({
        session_id: session.id,
        action: operation === "exec" ? "exec" : "task",
        task_id: parsedTaskID,
        provider_task_type: operation,
        command: needsCommand ? command.trim() : undefined,
        path: needsPath ? path.trim() : undefined,
        pid: needsPid ? Number(pid) : undefined,
        interval_seconds: needsReconfigure ? interval : undefined,
        jitter_percent: needsReconfigure ? jitter : undefined,
      });
      setPreview(next);
    } catch (err) {
      const detail = (err as ApiError).details as
        | { risk_tier?: string; risk_reason?: string; status?: string }
        | undefined;
      if (detail?.risk_tier) {
        setPreview({
          risk_tier: detail.risk_tier,
          risk_reason: detail.risk_reason ?? "",
          requires_approval: riskNeedsApproval(detail.risk_tier),
          target_status: "unknown",
          network_path: "provider",
        });
      } else {
        setError((err as Error).message);
      }
    } finally {
      setBusy(false);
    }
  };

  const submit = async () => {
    if (!canSubmit) return;
    setBusy(true);
    setError("");
    try {
      const accepted = await api.executeAccessAction(
        session.id,
        {
          action: operation === "exec" ? "exec" : "task",
          task_id: parsedTaskID,
          provider_task_type: operation,
          command: needsCommand ? command.trim() : undefined,
          path: needsPath ? path.trim() : undefined,
          pid: needsPid ? Number(pid) : undefined,
          interval_seconds: needsReconfigure ? interval : undefined,
          jitter_percent: needsReconfigure ? jitter : undefined,
          reason: reason.trim() || undefined,
        },
        newIdempotencyKey(),
      );
      onSubmitted(accepted);
      if (operation !== "kill_implant") setCommand("");
    } catch (err) {
      const detail = (err as ApiError).details as { status?: string; risk_tier?: string } | undefined;
      if (detail?.status === "target_approval_pending") {
        setError(t("Finish the target approval first, then retry."));
      } else if (detail?.risk_tier) {
        setError(t("This action requires approval before it can run."));
      } else {
        setError((err as Error).message);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="grid gap-2 sm:grid-cols-2">
        <div className="grid gap-1.5">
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
          <p className="text-muted-foreground text-[11px]">
            {selectedTask ? t("Actions are scoped to this task and its approved companies.") : "—"}
          </p>
        </div>
        <div className="grid gap-1.5">
          <Label>{t("Operation")}</Label>
          <Select
            value={operation}
            onValueChange={(value) => {
              setOperation(value as Operation);
              setPreview(null);
              setError("");
            }}
          >
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="exec">{t("Execute")}</SelectItem>
              <SelectItem value="ps">{t("Process list")}</SelectItem>
              <SelectItem value="pwd">{t("Working directory")}</SelectItem>
              <SelectItem value="cd">{t("Change directory")}</SelectItem>
              <SelectItem value="terminate_process">{t("Terminate process")}</SelectItem>
              {canKill && <SelectItem value="kill_implant">{t("Kill implant")}</SelectItem>}
              {canReconfigure && <SelectItem value="reconfigure">{t("Reconfigure beacon")}</SelectItem>}
            </SelectContent>
          </Select>
        </div>
      </div>

      {needsCommand && (
        <div className="grid gap-1.5">
          <Label>{t("Command")}</Label>
          <Textarea
            value={command}
            onChange={(e) => setCommand(e.target.value)}
            rows={3}
            className="font-mono text-xs"
            placeholder="whoami"
          />
        </div>
      )}
      {needsPath && (
        <div className="grid gap-1.5">
          <Label>{t("Path")}</Label>
          <Input value={path} onChange={(e) => setPath(e.target.value)} className="font-mono text-xs" />
        </div>
      )}
      {needsPid && (
        <div className="grid gap-1.5">
          <Label>{t("PID")}</Label>
          <Input value={pid} onChange={(e) => setPid(e.target.value)} inputMode="numeric" />
        </div>
      )}
      {needsReconfigure && (
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label>{t("Beacon interval (s)")}</Label>
            <Input value={intervalSeconds} onChange={(e) => setIntervalSeconds(e.target.value)} inputMode="numeric" />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("Jitter (%)")}</Label>
            <Input value={jitterPercent} onChange={(e) => setJitterPercent(e.target.value)} inputMode="numeric" />
          </div>
        </div>
      )}
      {destructive && (
        <div className="grid gap-1.5">
          <Label>{t("Reason")}</Label>
          <Textarea value={reason} onChange={(e) => setReason(e.target.value)} rows={2} />
        </div>
      )}

      {session.session_kind === "beacon" && (
        <Alert className="border-cyan-500/25 bg-cyan-500/5">
          <RadioTowerIcon />
          <AlertTitle>{t("Beacon task")}</AlertTitle>
          <AlertDescription>
            {t("This task is queued until the beacon checks in. Sleep and jitter determine when the result arrives.")}
          </AlertDescription>
        </Alert>
      )}

      {preview && (
        <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/30 p-2 text-xs">
          <AccessRiskBadge tier={preview.risk_tier} />
          <span className="text-muted-foreground">{preview.risk_reason || "—"}</span>
          {riskNeedsApproval(preview.risk_tier) && (
            <span className="ml-auto inline-flex items-center gap-1 font-medium text-amber-600 dark:text-amber-400">
              <ShieldAlertIcon className="size-3.5" />
              {t("Requires approval")}
            </span>
          )}
        </div>
      )}
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" onClick={() => void runPreview()} disabled={parsedTaskID <= 0 || busy}>
          {t("Preview risk")}
        </Button>
        <Button size="sm" onClick={() => void submit()} disabled={!canSubmit}>
          <PlayIcon className="size-4" />
          {destructive ? t("Submit for approval") : t("Run task")}
        </Button>
      </div>
    </div>
  );
}
