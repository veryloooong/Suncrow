"use client";

import * as React from "react";

import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { ApiError } from "@/lib/api-fetch";

export type SandboxTaskAction = { kind: "rebuild" | "remove"; taskId: string };

export function SandboxActionDialog({
  action,
  onOpenChange,
  onDone,
}: {
  action: SandboxTaskAction | null;
  onOpenChange: (open: boolean) => void;
  onDone: () => void;
}) {
  const [clearWorkspace, setClearWorkspace] = React.useState(false);
  const [needsPause, setNeedsPause] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);

  React.useEffect(() => {
    if (action) {
      setClearWorkspace(false);
      setNeedsPause(false);
      setBusy(false);
      setError(null);
    }
  }, [action]);

  const open = action !== null;
  const isRebuild = action?.kind === "rebuild";
  let submitLabel = t("Remove");
  if (isRebuild) submitLabel = t("Rebuild");
  if (busy) submitLabel = t("Working…");

  async function run(pauseTask: boolean) {
    if (!action) return;
    setBusy(true);
    setError(null);
    try {
      if (action.kind === "rebuild") {
        await api.recreateSandbox(action.taskId, { pause_task: pauseTask, clear_workspace: clearWorkspace });
        toast.success(t("Sandbox rebuilt"));
      } else {
        await api.deleteSandbox(action.taskId, pauseTask);
        toast.success(t("Sandbox resources removed"));
      }
      onOpenChange(false);
      onDone();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && !pauseTask) {
        setNeedsPause(true);
        return;
      }
      const message = err instanceof Error ? err.message : String(err);
      setError(message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (!busy) onOpenChange(next);
      }}
    >
      <AlertDialogContent>
        {needsPause ? (
          <>
            <AlertDialogHeader>
              <AlertDialogTitle>{t("Task is still running")}</AlertDialogTitle>
              <AlertDialogDescription>
                {t(
                  "Pause this task first, then continue with the sandbox action? The task stays paused and must be resumed manually.",
                )}
              </AlertDialogDescription>
            </AlertDialogHeader>
            {error ? <p className="text-destructive text-sm">{error}</p> : null}
            <AlertDialogFooter>
              <AlertDialogCancel disabled={busy}>{t("Cancel")}</AlertDialogCancel>
              <Button disabled={busy} onClick={() => void run(true)}>
                {busy ? t("Working…") : t("Pause task and continue")}
              </Button>
            </AlertDialogFooter>
          </>
        ) : (
          <>
            <AlertDialogHeader>
              <AlertDialogTitle>{isRebuild ? t("Rebuild task sandbox?") : t("Remove task sandbox?")}</AlertDialogTitle>
              <AlertDialogDescription>
                {isRebuild
                  ? t(
                      "Removes the task's worker container so the next command starts a clean one. The egress proxy, task network and workspace are kept unless you clear the workspace.",
                    )
                  : t(
                      "Removes the task's worker container, egress proxy and task network. Task files in the workspace are kept.",
                    )}
              </AlertDialogDescription>
            </AlertDialogHeader>
            {isRebuild ? (
              <div className="flex items-start gap-2 rounded-md border p-3">
                <Checkbox
                  id={`sandbox-clear-${action.taskId}`}
                  checked={clearWorkspace}
                  onCheckedChange={(checked) => setClearWorkspace(checked === true)}
                  disabled={busy}
                />
                <div className="grid gap-1">
                  <Label htmlFor={`sandbox-clear-${action.taskId}`}>{t("Also clear the task workspace")}</Label>
                  <p className="text-muted-foreground text-xs">
                    {t("Deletes every file in the task workspace. This cannot be undone.")}
                  </p>
                </div>
              </div>
            ) : null}
            {error ? <p className="text-destructive text-sm">{error}</p> : null}
            <AlertDialogFooter>
              <AlertDialogCancel disabled={busy}>{t("Cancel")}</AlertDialogCancel>
              <Button variant={isRebuild ? "default" : "destructive"} disabled={busy} onClick={() => void run(false)}>
                {submitLabel}
              </Button>
            </AlertDialogFooter>
          </>
        )}
      </AlertDialogContent>
    </AlertDialog>
  );
}
