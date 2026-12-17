"use client";

import * as React from "react";

import { RefreshCwIcon, SparklesIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import type { AssetPriorityBusinessImpact, AssetPriorityBusinessImpactHistoryEntry, AssetPriorityDecision, AssetPriorityEntry, Task } from "@/lib/types";
import { cn } from "@/lib/utils";

function reasonText(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((row) => {
    if (!row || typeof row !== "object") return [];
    const reason = (row as Record<string, unknown>).selection_reason;
    return typeof reason === "string" && reason ? [reason] : [];
  });
}

function recommendedActions(value: unknown): Record<string, unknown>[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((row) => {
    if (!row || typeof row !== "object") return [];
    const actions = (row as Record<string, unknown>).recommended_actions;
    return Array.isArray(actions)
      ? actions.filter((action): action is Record<string, unknown> => Boolean(action && typeof action === "object"))
      : [];
  });
}

function actionPurpose(action: Record<string, unknown>): string {
  switch (action.action_id) {
    case "review_finding_evidence":
      return t("Review the linked finding and its proof before repeating discovery work.");
    case "refresh_http_observation":
      return t("Refresh the endpoint's HTTP, TLS, and technology profile using the task's existing probe controls.");
    case "refresh_service_fingerprint":
      return t("Refresh the service banner and version through the task's approved low-impact scan workflow.");
    default:
      return t("Review missing technical profile fields and gather already available passive evidence.");
  }
}

function bandClass(band: string): string {
  switch (band) {
    case "critical":
      return "border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-400";
    case "high":
      return "border-orange-500/30 bg-orange-500/10 text-orange-700 dark:text-orange-400";
    case "normal":
      return "border-blue-500/30 bg-blue-500/10 text-blue-700 dark:text-blue-400";
    case "low":
      return "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400";
    default:
      return "border-border bg-muted/50 text-muted-foreground";
  }
}

function PriorityEntryCard({ entry, taskId, onImpactSaved }: { entry: AssetPriorityEntry; taskId: string; onImpactSaved: () => void }) {
  const reasons = reasonText(entry.reasons);
  const actions = recommendedActions(entry.reasons);
  const label = entry.label?.trim() ?? "";
  const [history, setHistory] = React.useState<unknown[] | null>(null);
  const [historyLoading, setHistoryLoading] = React.useState(false);
  const [historyError, setHistoryError] = React.useState("");
  const [impact, setImpact] = React.useState<AssetPriorityBusinessImpact | null>(entry.business_impact ?? null);
  const [impactRating, setImpactRating] = React.useState(String(entry.business_impact?.rating ?? 3));
  const [impactRationale, setImpactRationale] = React.useState(entry.business_impact?.rationale ?? "");
  const [impactSaving, setImpactSaving] = React.useState(false);
  const [impactError, setImpactError] = React.useState("");
  const [impactHistory, setImpactHistory] = React.useState<AssetPriorityBusinessImpactHistoryEntry[] | null>(null);
  const [impactHistoryLoading, setImpactHistoryLoading] = React.useState(false);

  const loadImpactHistory = async () => {
    setImpactHistoryLoading(true);
    setImpactError("");
    try {
      const result = await api.taskPriorityBusinessImpactHistory(taskId, entry.score_id);
      setImpactHistory(result.entries);
    } catch (cause) {
      setImpactError(cause instanceof Error ? cause.message : t("Failed to load business impact history."));
    } finally {
      setImpactHistoryLoading(false);
    }
  };

  React.useEffect(() => {
    setImpact(entry.business_impact ?? null);
    setImpactRating(String(entry.business_impact?.rating ?? 3));
    setImpactRationale(entry.business_impact?.rationale ?? "");
  }, [entry.business_impact]);

  const saveImpact = async () => {
    setImpactSaving(true);
    setImpactError("");
    try {
      const result = await api.setTaskPriorityBusinessImpact(taskId, entry.score_id, Number(impactRating), impactRationale);
      setImpact(result.business_impact);
      setImpactHistory(null);
      onImpactSaved();
    } catch (cause) {
      setImpactError(cause instanceof Error ? cause.message : t("Failed to save business impact."));
    } finally {
      setImpactSaving(false);
    }
  };

  const loadHistory = async () => {
    setHistoryLoading(true);
    setHistoryError("");
    try {
      const result = await api.taskPriorityHistory(taskId, entry.score_id);
      setHistory(result.entries);
    } catch (cause) {
      setHistoryError(cause instanceof Error ? cause.message : t("Failed to load score history."));
    } finally {
      setHistoryLoading(false);
    }
  };
  return (
    <Card className="p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate font-medium text-sm">{label ? label : entry.entry_key}</div>
          <div className="mt-1 truncate font-mono text-[11px] text-muted-foreground">
            {entry.entry_kind} · {entry.entry_key} · #{entry.asset_id}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          <Badge variant="outline" className={cn("capitalize", bandClass(entry.priority_band))}>
            {entry.priority_band.replaceAll("_", " ")}
          </Badge>
          <span className="min-w-12 text-right font-semibold text-sm tabular-nums">
            {entry.priority_score == null ? "—" : Math.round(entry.priority_score)}
          </span>
        </div>
      </div>
      <div className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-muted-foreground">
        <span>
          {t("Profile completeness")}:{" "}
          {entry.profile_completeness == null ? "—" : `${Math.round(entry.profile_completeness)}%`}
        </span>
        <span>
          {t("Profile status")}: {entry.profile_status}
        </span>
        <span>
          {t("Confidence")}: {entry.confidence == null ? t("Unknown") : `${Math.round(entry.confidence)}%`}
        </span>
        <span>
          {t("Scored")}: {formatShortDateTime(entry.scored_at)}
        </span>
        <span>
          {t("Status")}: {entry.score_status}
        </span>
      </div>
      {reasons.length > 0 && (
        <ul className="mt-2 space-y-1 border-border/60 border-t pt-2 text-muted-foreground text-xs">
          {reasons.map((reason) => (
            <li key={`${entry.score_id}-${reason}`}>{reason}</li>
          ))}
        </ul>
      )}
      {actions.length > 0 && (
        <div className="mt-2 rounded-md bg-muted/40 p-2 text-xs">
          <div className="mb-1 font-medium">{t("Suggested next step")}</div>
          {actions.map((action, index) => (
            <div key={`${entry.score_id}-action-${String(action.action_id ?? index)}`}>
              <div>{actionPurpose(action)}</div>
              <div className="mt-1 flex flex-wrap gap-2 text-[10px] text-muted-foreground">
                <span>{t("Cost")}: {String(action.estimated_cost ?? "—")}</span>
                <span>{t("Risk")}: {String(action.risk_level ?? "—")}</span>
              </div>
              <details className="mt-1 text-[10px] text-muted-foreground">
                <summary className="cursor-pointer select-none">{t("Prerequisites and stop conditions")}</summary>
                <pre className="mt-1 whitespace-pre-wrap break-words">
                  {JSON.stringify({ prerequisites: action.prerequisites, stop_conditions: action.stop_conditions }, null, 2)}
                </pre>
              </details>
            </div>
          ))}
        </div>
      )}
      {entry.priority_score == null && (
        <div className="mt-2 text-muted-foreground text-xs">
          {t("Evidence coverage is insufficient for a numeric priority score.")}
        </div>
      )}
      <details className="mt-2 border-border/60 border-t pt-2 text-xs">
        <summary className="cursor-pointer select-none text-muted-foreground">{t("Business impact")}</summary>
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <label className="grid gap-1">
            <span className="text-muted-foreground">{t("Impact rating (1–5)")}</span>
            <NativeSelect value={impactRating} onChange={(event) => setImpactRating(event.target.value)}>
              {[1, 2, 3, 4, 5].map((rating) => <NativeSelectOption key={rating} value={String(rating)}>{rating}</NativeSelectOption>)}
            </NativeSelect>
          </label>
          <label className="min-w-48 flex-1 grid gap-1">
            <span className="text-muted-foreground">{t("Reason for this rating")}</span>
            <input className="h-9 rounded-md border bg-background px-3" maxLength={2000} value={impactRationale} onChange={(event) => setImpactRationale(event.target.value)} />
          </label>
          <Button size="sm" variant="outline" disabled={impactSaving || !impactRationale.trim()} onClick={() => void saveImpact()}>
            {impactSaving ? t("Saving…") : t("Save impact")}
          </Button>
        </div>
        {impact && <div className="mt-1 text-[10px] text-muted-foreground">{t("Current rating")}: {impact.rating}/5 · {impact.actor_name} · {formatShortDateTime(impact.updated_at)}</div>}
        {impactError && <div role="alert" className="mt-1 text-destructive">{impactError}</div>}
        <div className="mt-2">
          <Button size="sm" variant="ghost" disabled={impactHistoryLoading} onClick={() => void loadImpactHistory()}>
            {impactHistoryLoading ? t("Loading…") : t("View impact audit history")}
          </Button>
          {impactHistory !== null && <pre className="mt-1 max-h-32 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted/50 p-2 font-mono text-[10px] text-muted-foreground">{JSON.stringify(impactHistory, null, 2)}</pre>}
        </div>
      </details>
      <details className="mt-2 border-border/60 border-t pt-2 text-xs">
        <summary className="cursor-pointer select-none text-muted-foreground">{t("Scoring details")}</summary>
        <div className="mt-2 grid gap-2 sm:grid-cols-3">
          {[
            [t("Components"), entry.components],
            [t("Evidence"), entry.reasons],
            [t("Missing data"), entry.missing_data],
          ].map(([label, value]) => (
            <div key={String(label)} className="min-w-0">
              <div className="mb-1 font-medium">{String(label)}</div>
              <pre className="max-h-36 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted/50 p-2 font-mono text-[10px] text-muted-foreground">
                {JSON.stringify(value ?? null, null, 2)}
              </pre>
            </div>
          ))}
        </div>
        <div className="mt-2 text-[10px] text-muted-foreground">
          {entry.model_version} · {entry.profile_model_version}
        </div>
      </details>
      <details className="mt-2 border-border/60 border-t pt-2 text-xs">
        <summary
          className="cursor-pointer select-none text-muted-foreground"
          onClick={(event) => {
            if (history === null && !historyLoading) {
              event.preventDefault();
              void loadHistory();
            }
          }}
        >
          {t("Score history")}
        </summary>
        {historyLoading && <div className="mt-2 text-muted-foreground">{t("Loading…")}</div>}
        {historyError && <div className="mt-2 text-destructive">{historyError}</div>}
        {history !== null && (
          <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted/50 p-2 font-mono text-[10px] text-muted-foreground">
            {JSON.stringify(history, null, 2)}
          </pre>
        )}
      </details>
    </Card>
  );
}

export function AssetPriorityPanel({ companyId }: { companyId: number | null }) {
  const [open, setOpen] = React.useState(false);
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [taskId, setTaskId] = React.useState("");
  const [entries, setEntries] = React.useState<AssetPriorityEntry[]>([]);
  const [decisions, setDecisions] = React.useState<AssetPriorityDecision[] | null>(null);
  const [decisionsLoading, setDecisionsLoading] = React.useState(false);
  const [total, setTotal] = React.useState(0);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    if (!open) return;
    let alive = true;
    void api
      .tasks(companyId)
      .then(({ tasks: rows }) => {
        if (!alive) return;
        setTasks(rows);
        setTaskId((current) => current || rows.find((task) => task.active)?.id || rows[0]?.id || "");
      })
      .catch((cause: unknown) => {
        if (alive) setError(cause instanceof Error ? cause.message : t("Failed to load tasks."));
      });
    return () => {
      alive = false;
    };
  }, [companyId, open]);

  const loadEntries = React.useCallback(
    async (offset = 0) => {
      if (!taskId) {
        setEntries([]);
        setTotal(0);
        return;
      }
      setLoading(true);
      setError("");
      try {
        const result = await api.taskPriorityEntries(taskId, 50, offset);
        setEntries((current) => (offset === 0 ? result.entries : [...current, ...result.entries]));
        setTotal(result.total);
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : t("Failed to load priority entries."));
      } finally {
        setLoading(false);
      }
    },
    [taskId],
  );

  const refreshEntries = React.useCallback(async () => {
    if (!taskId) return;
    setLoading(true);
    setError("");
    try {
      await api.refreshTaskPriorityEntries(taskId);
      const result = await api.taskPriorityEntries(taskId, 50, 0);
      setEntries(result.entries);
      setTotal(result.total);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t("Failed to refresh priority entries."));
    } finally {
      setLoading(false);
    }
  }, [taskId]);

  const loadDecisions = React.useCallback(async () => {
    if (!taskId) return;
    setDecisionsLoading(true);
    setError("");
    try {
      const result = await api.taskPriorityDecisions(taskId);
      setDecisions(result.entries);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t("Failed to load Planner decision history."));
    } finally {
      setDecisionsLoading(false);
    }
  }, [taskId]);

  React.useEffect(() => {
    if (open && taskId) void loadEntries();
  }, [loadEntries, open, taskId]);

  React.useEffect(() => {
    setDecisions(null);
  }, [taskId]);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <SparklesIcon className="size-4" />
          {t("Priority queue")}
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] max-w-3xl overflow-hidden">
        <DialogHeader>
          <DialogTitle>{t("Priority queue")}</DialogTitle>
          <DialogDescription>
            {t("Recalculate task scoped priorities from stored evidence; no scans or network probes are started.")}
          </DialogDescription>
        </DialogHeader>
        <div className="flex min-h-0 flex-col gap-3">
          <div className="flex gap-2">
            <NativeSelect value={taskId} onChange={(event) => setTaskId(event.target.value)} className="min-w-0 flex-1">
              <NativeSelectOption value="">{t("Select a task")}</NativeSelectOption>
              {tasks.map((task) => (
                <NativeSelectOption key={task.id} value={task.id}>
                  {task.name || task.description || `#${task.id}`}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <Button
              variant="outline"
              size="icon"
              disabled={!taskId || loading}
              onClick={() => void refreshEntries()}
              aria-label={t("Recalculate scores")}
              title={t("Recalculate scores from stored evidence")}
            >
              <RefreshCwIcon className={cn("size-4", loading && "animate-spin")} />
            </Button>
          </div>
          <details className="rounded-lg border border-border/60 px-3 py-2 text-xs">
            <summary
              className="cursor-pointer select-none text-muted-foreground"
              onClick={(event) => {
                if (decisions === null && !decisionsLoading) {
                  event.preventDefault();
                  void loadDecisions();
                }
              }}
            >
              {t("Planner decision history")}
            </summary>
            {decisionsLoading && <div className="mt-2 text-muted-foreground">{t("Loading…")}</div>}
            {decisions !== null && decisions.length === 0 && (
              <div className="mt-2 text-muted-foreground">{t("No Planner decisions have been recorded for this task.")}</div>
            )}
            {decisions?.map((decision) => (
              <div key={decision.decision_id} className="mt-2 rounded-md bg-muted/40 p-2">
                <div className="flex flex-wrap gap-x-3 gap-y-1 font-medium">
                  <span>{decision.decision}</span>
                  <span>#{decision.score_id}</span>
                  <span className="font-normal text-muted-foreground">{formatShortDateTime(decision.created_at)}</span>
                </div>
                <div className="mt-1 whitespace-pre-wrap text-muted-foreground">{decision.reason}</div>
                {decision.action_id && <div className="mt-1 text-muted-foreground">{t("Action")}: {decision.action_id}</div>}
                <details className="mt-1 text-[10px] text-muted-foreground">
                  <summary className="cursor-pointer select-none">{t("Score snapshot at decision time")}</summary>
                  <pre className="mt-1 max-h-32 overflow-auto whitespace-pre-wrap break-all">{JSON.stringify(decision.snapshot, null, 2)}</pre>
                </details>
              </div>
            ))}
          </details>
          <div className="max-h-[58vh] min-h-32 space-y-2 overflow-y-auto pr-1">
            {error && (
              <div
                role="alert"
                className="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-destructive text-sm"
              >
                {error}
              </div>
            )}
            {!error && !loading && taskId && entries.length === 0 && (
              <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground text-sm">
                {t(
                  "No priority snapshots are available for this task yet. Ask the Planner to generate the priority queue.",
                )}
              </div>
            )}
            {entries.map((entry) => (
              <PriorityEntryCard key={entry.score_id} entry={entry} taskId={taskId} onImpactSaved={() => void refreshEntries()} />
            ))}
            {!error && !loading && entries.length > 0 && total > entries.length && (
              <div className="flex flex-col items-center gap-2 py-2">
                <div className="text-center text-muted-foreground text-xs">
                  {t("Showing {shown} of {total}", { shown: entries.length, total })}
                </div>
                <Button variant="outline" size="sm" disabled={loading} onClick={() => void loadEntries(entries.length)}>
                  {t("Load more")}
                </Button>
              </div>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
