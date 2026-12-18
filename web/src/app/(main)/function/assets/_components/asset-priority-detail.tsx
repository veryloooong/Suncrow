"use client";

import * as React from "react";

import { RefreshCwIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import type { Asset, AssetPriorityEntry } from "@/lib/types";
import { cn } from "@/lib/utils";

export function priorityBandClass(band: string): string {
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

export function priorityBandLabel(band: string): string {
  switch (band) {
    case "critical":
      return t("Priority critical");
    case "high":
      return t("Priority high");
    case "normal":
      return t("Priority normal");
    case "low":
      return t("Priority low");
    default:
      return t("Insufficient evidence");
  }
}

function priorityScoreClass(band: string): string {
  switch (band) {
    case "critical":
      return "text-red-600 dark:text-red-400";
    case "high":
      return "text-orange-600 dark:text-orange-400";
    case "normal":
      return "text-blue-600 dark:text-blue-400";
    case "low":
      return "text-emerald-600 dark:text-emerald-400";
    default:
      return "text-muted-foreground";
  }
}

function reasonText(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((row) => {
    if (!row || typeof row !== "object") return [];
    const reason = (row as Record<string, unknown>).selection_reason;
    return typeof reason === "string" && reason ? [reason] : [];
  });
}

function componentInfo(components: unknown, name: string) {
  if (!components || typeof components !== "object") {
    return { rating: null as number | null, applicable: false, weight: 0 };
  }
  const raw = (components as Record<string, unknown>)[name];
  if (!raw || typeof raw !== "object") {
    return { rating: null as number | null, applicable: false, weight: 0 };
  }
  const value = raw as Record<string, unknown>;
  let rating: number | null = null;
  if (typeof value.rating === "number") {
    rating = value.rating;
  } else if (typeof value.rating === "string" && value.rating.trim() !== "") {
    rating = Number(value.rating);
  }
  return {
    rating: rating != null && Number.isFinite(rating) ? rating : null,
    applicable: value.applicable === true,
    weight: typeof value.weight === "number" ? value.weight : 0,
  };
}

export function AssetPriorityCell({ asset }: { asset: Asset }) {
  const summary = asset.priority;
  if (!summary) {
    return (
      <span className="text-muted-foreground/70 text-xs" title={t("Not scored yet")}>
        —
      </span>
    );
  }
  const stale = summary.score_status === "stale";
  if (summary.priority_score == null) {
    return (
      <span
        className="inline-flex items-center gap-1.5 text-muted-foreground text-xs"
        title={t("Evidence coverage is insufficient for a numeric priority score.")}
      >
        <span>—</span>
        {stale && <span className="size-1.5 rounded-full bg-amber-500" title={t("Needs update")} />}
      </span>
    );
  }
  return (
    <span
      className="inline-flex min-w-0 items-center gap-1.5"
      title={t("Priority score {score} / 100", { score: Math.round(summary.priority_score) })}
    >
      <span
        className={cn(
          "inline-flex h-5 min-w-8 items-center justify-center rounded-md border px-1.5 font-semibold text-[11px] tabular-nums",
          priorityBandClass(summary.priority_band),
        )}
      >
        {Math.round(summary.priority_score)}
      </span>
      <span className="truncate text-[11px] text-muted-foreground">{priorityBandLabel(summary.priority_band)}</span>
      {stale && <span className="size-1.5 shrink-0 rounded-full bg-amber-500" title={t("Needs update")} />}
    </span>
  );
}

export function AssetPriorityDetail({ asset, onChanged }: { asset: Asset; onChanged: () => void }) {
  const [entries, setEntries] = React.useState<AssetPriorityEntry[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [error, setError] = React.useState("");
  const [selectedScoreID, setSelectedScoreID] = React.useState<number | null>(null);
  const [impactRating, setImpactRating] = React.useState("3");
  const [impactRationale, setImpactRationale] = React.useState("");
  const [impactSaving, setImpactSaving] = React.useState(false);
  const [impactError, setImpactError] = React.useState("");
  const ratingID = React.useId();
  const rationaleID = React.useId();

  const loadEntries = React.useCallback(
    async (preferredScoreID?: number | null, isCancelled?: () => boolean) => {
      const result = await api.assetPriorityEntries(asset.id);
      if (isCancelled?.()) return;
      setEntries(result.entries);
      setSelectedScoreID((current) => {
        if (preferredScoreID && result.entries.some((entry) => entry.score_id === preferredScoreID)) {
          return preferredScoreID;
        }
        if (current && result.entries.some((entry) => entry.score_id === current)) {
          return current;
        }
        return result.entries[0]?.score_id ?? null;
      });
    },
    [asset.id],
  );

  React.useEffect(() => {
    let cancelled = false;
    setEntries([]);
    setError("");
    setImpactError("");
    setSelectedScoreID(null);
    setLoading(true);
    loadEntries(null, () => cancelled)
      .catch((cause) => {
        if (!cancelled) setError(cause instanceof Error ? cause.message : t("Failed to load priority entries."));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [loadEntries]);

  const selected = entries.find((entry) => entry.score_id === selectedScoreID) ?? entries[0] ?? null;

  React.useEffect(() => {
    setImpactRating(selected?.business_impact ? String(selected.business_impact.rating) : "3");
    setImpactRationale(selected?.business_impact?.rationale ?? "");
    setImpactError("");
  }, [selected]);

  const refreshPriority = async () => {
    setRefreshing(true);
    setError("");
    try {
      await api.refreshAssetPriority(asset.id);
      await loadEntries(selectedScoreID);
      onChanged();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t("Failed to refresh priority entries."));
    } finally {
      setRefreshing(false);
    }
  };

  const saveImpact = async () => {
    if (!selected || impactSaving || !impactRationale.trim()) return;
    setImpactSaving(true);
    setImpactError("");
    try {
      await api.setAssetPriorityBusinessImpact(selected.score_id, Number(impactRating), impactRationale.trim());
      await api.refreshAssetPriority(asset.id);
      await loadEntries(selected.score_id);
      onChanged();
      toast.success(t("Priority updated"));
    } catch (cause) {
      setImpactError(cause instanceof Error ? cause.message : t("Failed to save business impact."));
    } finally {
      setImpactSaving(false);
    }
  };

  const reasons = selected ? reasonText(selected.reasons) : [];
  const components = selected
    ? [
        { key: "weakness", label: t("Weakness"), ...componentInfo(selected.components, "weakness") },
        { key: "exposure", label: t("Exposure"), ...componentInfo(selected.components, "exposure") },
        { key: "impact", label: t("Business impact"), ...componentInfo(selected.components, "impact") },
      ]
    : [];

  let scoreDisplay: React.ReactNode;
  if (loading) {
    scoreDisplay = <div className="mt-2 text-muted-foreground text-xs">{t("Loading…")}</div>;
  } else if (selected) {
    scoreDisplay = (
      <div className="mt-2 flex flex-wrap items-baseline gap-2">
        <span
          className={cn(
            "font-semibold text-2xl tabular-nums",
            selected.priority_score == null ? "text-muted-foreground" : priorityScoreClass(selected.priority_band),
          )}
        >
          {selected.priority_score == null ? "—" : Math.round(selected.priority_score)}
        </span>
        <Badge variant="outline" className={cn("font-normal", priorityBandClass(selected.priority_band))}>
          {priorityBandLabel(selected.priority_band)}
        </Badge>
        {selected.priority_score != null && (
          <span className="text-[11px] text-muted-foreground">{t("Review order score")}</span>
        )}
      </div>
    );
  } else {
    scoreDisplay = <div className="mt-2 text-muted-foreground text-xs">{t("Not scored yet")}</div>;
  }

  return (
    <section className="rounded-xl border bg-muted/15 p-3">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{t("Priority")}</h3>
            {selected?.score_status === "stale" && (
              <Badge variant="outline" className="border-amber-500/30 font-normal text-[10px] text-amber-700">
                {t("Needs update")}
              </Badge>
            )}
          </div>
          {scoreDisplay}
        </div>
        <Button
          variant="outline"
          size="sm"
          className="h-7 shrink-0 px-2 text-xs"
          disabled={loading || refreshing}
          onClick={() => void refreshPriority()}
          title={t("Recalculate asset priorities from stored evidence; no scans or network probes are started.")}
        >
          <RefreshCwIcon className={cn("size-3.5", refreshing && "animate-spin")} />
          {refreshing ? t("Updating…") : t("Update priority")}
        </Button>
      </div>

      {error && (
        <div
          role="alert"
          className="mt-2 rounded-md border border-destructive/30 bg-destructive/5 p-2 text-destructive text-xs"
        >
          {error}
        </div>
      )}

      {!loading && !selected && !error && (
        <p className="mt-2 text-muted-foreground text-xs">
          {t("Update to calculate priority from stored evidence. No scans are started.")}
        </p>
      )}

      {selected && (
        <>
          {reasons.length > 0 && (
            <ul className="mt-2 space-y-1 border-border/60 border-t pt-2 text-muted-foreground text-[11px]">
              {reasons.map((reason) => (
                <li key={`${selected.score_id}-${reason}`}>{reason}</li>
              ))}
            </ul>
          )}

          {entries.length > 1 && (
            <div className="mt-3 space-y-1">
              <div className="font-medium text-[10px] text-muted-foreground uppercase tracking-wide">
                {t("Scored entries")}
              </div>
              {entries.map((entry) => {
                const active = entry.score_id === selected.score_id;
                return (
                  <button
                    key={entry.score_id}
                    type="button"
                    onClick={() => setSelectedScoreID(entry.score_id)}
                    className={cn(
                      "flex w-full items-center justify-between gap-2 rounded-md border px-2 py-1.5 text-left text-xs transition-colors",
                      active ? "border-primary/35 bg-primary/8" : "border-border/60 bg-background/50 hover:bg-muted/50",
                    )}
                  >
                    <span className="min-w-0 truncate font-mono text-[10px] text-muted-foreground">
                      {entry.entry_kind === "asset" ? t("Asset profile") : entry.entry_key}
                    </span>
                    <span className="flex shrink-0 items-center gap-1.5">
                      <span className="font-semibold tabular-nums">
                        {entry.priority_score == null ? "—" : Math.round(entry.priority_score)}
                      </span>
                      <span
                        className={cn("rounded border px-1 py-0.5 text-[10px]", priorityBandClass(entry.priority_band))}
                      >
                        {priorityBandLabel(entry.priority_band)}
                      </span>
                    </span>
                  </button>
                );
              })}
            </div>
          )}

          <div className="mt-3 grid grid-cols-3 gap-1.5">
            {components.map((component) => (
              <div key={component.key} className="rounded-md border border-border/60 bg-background/60 px-2 py-1.5">
                <div className="truncate text-[10px] text-muted-foreground">
                  {component.label}
                  {component.weight > 0 ? ` · ${component.weight}%` : ""}
                </div>
                <div className="mt-0.5 font-medium text-xs tabular-nums">
                  {component.applicable && component.rating != null ? `${component.rating}/5` : t("Unknown")}
                </div>
              </div>
            ))}
          </div>

          <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
            <span>
              {t("Profile completeness")}:{" "}
              {selected.profile_completeness == null ? "—" : `${Math.round(selected.profile_completeness)}%`}
            </span>
            <span>
              {t("Scored")}: {formatShortDateTime(selected.scored_at)}
            </span>
            {selected.evidence_updated_at && (
              <span>
                {t("Evidence updated")}: {formatShortDateTime(selected.evidence_updated_at)}
              </span>
            )}
          </div>

          <details className="mt-3 border-border/60 border-t pt-2">
            <summary className="cursor-pointer select-none text-muted-foreground text-xs">
              {t("Business impact")}
            </summary>
            <div className="mt-2 flex flex-wrap items-end gap-2">
              <label className="grid gap-1" htmlFor={ratingID}>
                <span className="text-[10px] text-muted-foreground">{t("Impact rating (1–5)")}</span>
                <NativeSelect
                  id={ratingID}
                  value={impactRating}
                  onChange={(event) => setImpactRating(event.target.value)}
                >
                  {[1, 2, 3, 4, 5].map((rating) => (
                    <NativeSelectOption key={rating} value={String(rating)}>
                      {rating}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </label>
              <label className="grid min-w-40 flex-1 gap-1" htmlFor={rationaleID}>
                <span className="text-[10px] text-muted-foreground">{t("Reason for this rating")}</span>
                <input
                  id={rationaleID}
                  className="h-9 rounded-md border bg-background px-2 text-xs"
                  maxLength={2000}
                  value={impactRationale}
                  onChange={(event) => setImpactRationale(event.target.value)}
                />
              </label>
              <Button
                size="sm"
                variant="outline"
                disabled={impactSaving || !impactRationale.trim()}
                onClick={() => void saveImpact()}
              >
                {impactSaving ? t("Saving…") : t("Save impact")}
              </Button>
            </div>
            {selected.business_impact && (
              <div className="mt-1 text-[10px] text-muted-foreground">
                {t("Current rating")}: {selected.business_impact.rating}/5 · {selected.business_impact.actor_name} ·{" "}
                {formatShortDateTime(selected.business_impact.updated_at)}
              </div>
            )}
            {impactError && (
              <div role="alert" className="mt-1 text-destructive text-xs">
                {impactError}
              </div>
            )}
          </details>
        </>
      )}
    </section>
  );
}
