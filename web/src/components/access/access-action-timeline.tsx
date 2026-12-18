"use client";

import * as React from "react";

import { BanIcon, ScrollTextIcon, ShieldCheckIcon } from "lucide-react";
import { toast } from "sonner";

import { AccessActionStatusBadge, AccessRiskBadge } from "@/components/access/access-badges";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { stripTerminalControls } from "@/lib/terminal";
import type { PostexAction } from "@/lib/types";

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export function AccessActionTimeline({
  actions,
  canCancel = false,
  canResolve = false,
  onChanged,
}: {
  actions: PostexAction[];
  canCancel?: boolean;
  canResolve?: boolean;
  onChanged?: () => void;
}) {
  const [resolving, setResolving] = React.useState<PostexAction | null>(null);
  const [resolution, setResolution] = React.useState<"success" | "failed">("failed");
  const [note, setNote] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const cancel = async (action: PostexAction) => {
    setBusy(true);
    try {
      const next = await api.cancelAccessAction(action.id);
      toast.success(
        next.status === "cancelling"
          ? t("Cancellation requested; waiting for the target to confirm.")
          : t("Action cancelled."),
      );
      onChanged?.();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const resolve = async () => {
    if (!resolving) return;
    if (!note.trim()) {
      toast.error(t("A resolution note is required."));
      return;
    }
    setBusy(true);
    try {
      await api.resolveAccessActionUnknown(resolving.id, resolution, note.trim());
      toast.success(t("Unknown action resolved."));
      setResolving(null);
      setNote("");
      onChanged?.();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  if (actions.length === 0) {
    return (
      <Empty className="min-h-40">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <ScrollTextIcon />
          </EmptyMedia>
          <EmptyTitle>{t("No actions yet")}</EmptyTitle>
          <EmptyDescription>{t("Command history appears here after the first action.")}</EmptyDescription>
        </EmptyHeader>
      </Empty>
    );
  }
  return (
    <div className="divide-y divide-border/60 rounded-lg border">
      {actions.map((action) => (
        <div key={action.id} className="flex flex-col gap-2 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <AccessRiskBadge tier={action.risk_tier} />
            <AccessActionStatusBadge status={action.status} />
            <span className="font-mono text-muted-foreground text-xs">#{action.id}</span>
            <span className="text-muted-foreground text-xs">
              {action.provider_task_type ? action.provider_task_type : action.action}
            </span>
            <span className="ml-auto text-muted-foreground text-xs">{formatTime(action.created_at)}</span>
          </div>
          {action.command && (
            <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-md bg-muted/40 p-2 font-mono text-xs">
              {action.command}
            </pre>
          )}
          {!action.command && (action.request?.path as string | undefined) && (
            <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-md bg-muted/40 p-2 font-mono text-xs">
              {String(action.request?.path)}
              {action.request?.new_path ? ` → ${String(action.request.new_path)}` : ""}
            </pre>
          )}
          <div className="flex flex-wrap items-center gap-3 text-muted-foreground text-xs">
            <span>
              {t("Risk")}: {action.risk_tier} · {action.risk_reason ? action.risk_reason : "—"}
            </span>
            {action.exit_code !== undefined && <span>exit {action.exit_code}</span>}
            {action.duration_ms !== undefined && <span>{action.duration_ms} ms</span>}
            {action.output_bytes > 0 && <span>{action.output_bytes} bytes</span>}
          </div>
          {action.output_preview && (
            <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-black/20 p-2 font-mono text-[11px]">
              {stripTerminalControls(action.output_preview)}
            </pre>
          )}
          {action.error && <p className="text-red-500 text-xs">{action.error}</p>}
          {action.resolution_note && (
            <p className="text-muted-foreground text-xs">
              {t("Resolved by {user}: {note}", {
                user: action.resolved_by ? action.resolved_by : "—",
                note: action.resolution_note,
              })}
            </p>
          )}
          {(canCancel ? true : canResolve) && (
            <div className="flex flex-wrap items-center gap-2">
              {canCancel &&
                ["awaiting_approval", "queued", "dispatching", "running", "cancelling"].includes(action.status) && (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={busy ? true : action.status === "cancelling"}
                    onClick={() => void cancel(action)}
                  >
                    <BanIcon className="size-3.5" />
                    {action.status === "cancelling" ? t("Cancelling…") : t("Cancel")}
                  </Button>
                )}
              {canResolve && action.status === "unknown" && (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setResolving(action);
                    setResolution("failed");
                    setNote("");
                  }}
                >
                  <ShieldCheckIcon className="size-3.5" />
                  {t("Resolve unknown")}
                </Button>
              )}
            </div>
          )}
        </div>
      ))}

      <Dialog open={Boolean(resolving)} onOpenChange={(open) => !open && setResolving(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("Resolve unknown action")}</DialogTitle>
            <DialogDescription>
              {t("Record what actually happened. This does not re-run the action and cannot be undone.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="grid gap-1.5">
              <Label>{t("Outcome")}</Label>
              <Select value={resolution} onValueChange={(value) => setResolution(value as "success" | "failed")}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="success">{t("Executed successfully")}</SelectItem>
                  <SelectItem value="failed">{t("Did not execute / failed")}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label>{t("Evidence note")}</Label>
              <Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setResolving(null)} disabled={busy}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void resolve()} disabled={busy ? true : !note.trim()}>
              {busy ? t("Saving…") : t("Resolve")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
