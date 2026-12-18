"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import {
  CalendarClockIcon,
  CalendarDaysIcon,
  CalendarRangeIcon,
  CheckIcon,
  ClockIcon,
  Globe2Icon,
  HistoryIcon,
  PauseIcon,
  PencilIcon,
  PlayIcon,
  PlusIcon,
  ServerIcon,
  SparklesIcon,
  SunriseIcon,
  TargetIcon,
  TerminalIcon,
  TimerIcon,
  Trash2Icon,
  WorkflowIcon,
  XIcon,
  ZapIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Command, CommandEmpty, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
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
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { ScanProfile, ScanSchedule, ScanScheduleRun } from "@/lib/types";
import { cn } from "@/lib/utils";

import {
  CompanyAssetScopeField,
  ScanFormSection,
  ScanPlacementSelect,
  ScanResourcePlaneField,
  scanPlacementDescription,
  TargetScopeField,
  WorkflowSelect,
} from "../_components/scan-form";
import { ScanAssetPlaneBadge, ScanTime, scanTargets, scopeFromLines } from "../_components/scan-shared";

type ScheduleMode = "interval" | "daily" | "weekly" | "monthly" | "custom";

const INTERVAL_HOURS = ["1", "2", "3", "4", "6", "8", "12"];
const MINUTE_STEPS = ["0", "15", "30", "45"];
const WEEKDAYS = ["0", "1", "2", "3", "4", "5", "6"];
const WEEKDAY_KEYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"] as const;
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => String(i + 1));
const HOURS = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, "0"));
const MINUTES_OF_HOUR = Array.from({ length: 60 }, (_, i) => String(i).padStart(2, "0"));
const TIME_PRESETS = ["00:00", "02:00", "03:00", "06:00", "09:00", "12:00", "18:00", "22:00"];

// timezoneOptions prefers the runtime's IANA database and keeps a small
// fallback for browsers that do not implement Intl.supportedValuesOf.
function timezoneOptions(): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: "timeZone") => string[] };
  const supported = intl.supportedValuesOf?.("timeZone") ?? [];
  const fallback = [
    "UTC",
    "Asia/Shanghai",
    "Asia/Hong_Kong",
    "Asia/Singapore",
    "Asia/Tokyo",
    "Europe/London",
    "Europe/Berlin",
    "America/New_York",
    "America/Los_Angeles",
  ];
  return Array.from(new Set([...supported, ...fallback])).sort((a, b) => a.localeCompare(b));
}

const TIMEZONES = timezoneOptions();

function timezoneOffset(zone: string): string {
  try {
    const parts = new Intl.DateTimeFormat("en-US", {
      timeZone: zone,
      timeZoneName: "shortOffset",
    }).formatToParts(new Date());
    return parts.find((part) => part.type === "timeZoneName")?.value ?? "";
  } catch {
    return "";
  }
}

function validTimezone(zone: string): boolean {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone }).format();
    return true;
  } catch {
    return false;
  }
}

function timeParts(value: string): { hour: string; minute: string } {
  const [hour = "2", minute = "0"] = value.split(":");
  return { hour: String(Number(hour) || 0), minute: String(Number(minute) || 0) };
}

function timeValue(hour: string, minute: string): string {
  return `${String(Number(hour) || 0).padStart(2, "0")}:${String(Number(minute) || 0).padStart(2, "0")}`;
}

function inferSchedule(expr: string): {
  mode: ScheduleMode;
  intervalHours?: string;
  minute?: string;
  time?: string;
  weekday?: string;
  monthDay?: string;
} {
  const parts = expr.trim().split(/\s+/);
  if (parts.length !== 5) return { mode: "custom" };
  const [minute, hour, day, month, weekday] = parts;
  const isNumber = (value: string) => /^\d+$/.test(value);
  if (isNumber(minute) && hour === "*" && day === "*" && month === "*" && weekday === "*") {
    return { mode: "interval", intervalHours: "1", minute };
  }
  const interval = hour.match(/^\*\/(\d+)$/);
  if (isNumber(minute) && interval && day === "*" && month === "*" && weekday === "*") {
    return { mode: "interval", intervalHours: interval[1], minute };
  }
  if (isNumber(minute) && isNumber(hour) && day === "*" && month === "*" && weekday === "*") {
    return { mode: "daily", time: timeValue(hour, minute) };
  }
  if (isNumber(minute) && isNumber(hour) && day === "*" && month === "*" && isNumber(weekday)) {
    return { mode: "weekly", time: timeValue(hour, minute), weekday: weekday === "7" ? "0" : weekday };
  }
  if (isNumber(minute) && isNumber(hour) && isNumber(day) && month === "*" && weekday === "*") {
    return { mode: "monthly", time: timeValue(hour, minute), monthDay: day };
  }
  return { mode: "custom" };
}

function scheduleSummary(expr: string): string {
  const inferred = inferSchedule(expr);
  if (inferred.mode === "interval") {
    if (inferred.intervalHours === "1") {
      return t("Every hour at minute {minute}", { minute: inferred.minute ?? "0" });
    }
    return t("Every {count} hours at minute {minute}", {
      count: inferred.intervalHours ?? "1",
      minute: inferred.minute ?? "0",
    });
  }
  if (inferred.mode === "daily") return t("Daily at {time}", { time: inferred.time ?? "02:00" });
  if (inferred.mode === "weekly") {
    return t("Weekly on {weekday} at {time}", {
      weekday: t(WEEKDAY_KEYS[Number(inferred.weekday)] ?? "Monday"),
      time: inferred.time ?? "02:00",
    });
  }
  if (inferred.mode === "monthly") {
    return t("Monthly on day {day} at {time}", {
      day: inferred.monthDay ?? "1",
      time: inferred.time ?? "02:00",
    });
  }
  return t("Custom Cron");
}

function missedPolicyLabel(policy: ScanSchedule["missed_policy"]): string {
  return policy === "catch_up_once" ? t("Catch up once") : t("Skip missed runs");
}

function overlapPolicyLabel(policy: ScanSchedule["overlap_policy"]): string {
  return policy === "queue_one" ? t("Queue one") : t("Skip while running");
}

const RUN_STATE_META = {
  fired: { label: "Fired", variant: "default" },
  manual: { label: "Manual run", variant: "outline" },
  skipped_overlap: { label: "Skipped · overlap", variant: "secondary" },
  skipped_missed: { label: "Skipped · missed", variant: "secondary" },
  blocked_scope: { label: "Blocked · scope", variant: "destructive" },
  failed: { label: "Failed", variant: "destructive" },
} as const satisfies Record<string, { label: string; variant: "default" | "secondary" | "outline" | "destructive" }>;

export default function ScanSchedulesPage() {
  const router = useRouter();
  const [schedules, setSchedules] = React.useState<ScanSchedule[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [dialog, setDialog] = React.useState<{ open: boolean; edit?: ScanSchedule }>({ open: false });
  const [history, setHistory] = React.useState<ScanSchedule | null>(null);
  const [runningId, setRunningId] = React.useState<number | null>(null);
  const [selected, setSelected] = React.useState<Set<number>>(() => new Set());
  const [bulkBusy, setBulkBusy] = React.useState(false);
  const [deleteTargets, setDeleteTargets] = React.useState<ScanSchedule[]>([]);
  const [deleteBusy, setDeleteBusy] = React.useState(false);

  const load = React.useCallback(async () => {
    try {
      const r = await api.scanSchedules();
      setSchedules(r.schedules ?? []);
    } catch (err) {
      toast.error(t("Failed to load scan schedules: {error}", { error: (err as Error).message }));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    setLoading(true);
    void load();
  }, [load]);
  React.useEffect(() => setVisibleInterval(load, 15000), [load]);

  React.useEffect(() => {
    setSelected((current) => {
      if (current.size === 0) return current;
      const visible = new Set(schedules.map((schedule) => schedule.id));
      const next = new Set([...current].filter((id) => visible.has(id)));
      return next.size === current.size ? current : next;
    });
  }, [schedules]);

  const selectedSchedules = React.useMemo(
    () => schedules.filter((schedule) => selected.has(schedule.id)),
    [schedules, selected],
  );
  const enabledSelected = selectedSchedules.filter((schedule) => schedule.enabled);
  const pausedSelected = selectedSchedules.filter((schedule) => !schedule.enabled);
  const allSelected = schedules.length > 0 && schedules.every((schedule) => selected.has(schedule.id));
  const someSelected = schedules.some((schedule) => selected.has(schedule.id));

  const act = async (fn: () => Promise<unknown>, ok: string) => {
    try {
      await fn();
      toast.success(ok);
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const remove = async (sc: ScanSchedule) => {
    try {
      await api.scanDeleteSchedule(sc.id);
      toast.success(t("Schedule deleted"));
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const runNow = async (sc: ScanSchedule) => {
    if (runningId) return;
    setRunningId(sc.id);
    try {
      const r = await api.scanRunScheduleNow(sc.id);
      toast.success(t("Scan job #{id} started", { id: r.job.id }));
      router.push(`/scan/jobs/detail?id=${r.job.id}`);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setRunningId(null);
    }
  };

  const bulkApply = async (items: ScanSchedule[], action: (id: number) => Promise<unknown>, successMessage: string) => {
    if (items.length === 0 || bulkBusy) return;
    setBulkBusy(true);
    let done = 0;
    let firstError = "";
    for (const schedule of items) {
      try {
        await action(schedule.id);
        done += 1;
      } catch (err) {
        if (!firstError) firstError = (err as Error).message;
      }
    }
    if (done > 0) {
      toast.success(successMessage);
      setSelected(new Set());
    }
    if (firstError) toast.error(firstError);
    await load();
    setBulkBusy(false);
  };

  const confirmBulkDelete = async () => {
    if (deleteTargets.length === 0) return;
    setDeleteBusy(true);
    let done = 0;
    let firstError = "";
    for (const schedule of deleteTargets) {
      try {
        await api.scanDeleteSchedule(schedule.id);
        done += 1;
      } catch (err) {
        if (!firstError) firstError = (err as Error).message;
      }
    }
    if (done > 0) {
      toast.success(t("Schedule deleted"));
      setSelected(new Set());
    }
    if (firstError) toast.error(firstError);
    setDeleteTargets([]);
    await load();
    setDeleteBusy(false);
  };

  return (
    <div>
      <PageHeader
        className="mb-5"
        title={t("Scan schedules")}
        description={t(
          "Schedules create one-shot jobs from the same workflow at the cadence you choose. Missed and overlap policies are enforced per time slot; run-now does not move the next scheduled time.",
        )}
        actions={
          <>
            <RefreshButton busy={loading} onClick={() => void load()} />
            <Button size="sm" onClick={() => setDialog({ open: true })}>
              <PlusIcon className="size-4" /> {t("New schedule")}
            </Button>
          </>
        }
      />

      {selected.size > 0 && (
        <div
          role="status"
          aria-live="polite"
          className="mb-4 flex flex-wrap items-center gap-2 rounded-xl border border-primary/20 bg-primary/[0.045] px-3 py-1.5"
        >
          <Badge variant="secondary" className="h-6 px-2 font-medium tabular-nums">
            {t("{count} selected", { count: selected.size })}
          </Badge>
          <Button
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs text-muted-foreground"
            onClick={() => setSelected(new Set())}
          >
            <XIcon className="size-3.5" />
            {t("Clear selection")}
          </Button>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {enabledSelected.length > 0 && (
              <Button
                variant="outline"
                size="sm"
                disabled={bulkBusy}
                onClick={() => void bulkApply(enabledSelected, api.scanPauseSchedule, t("Schedule paused"))}
              >
                <PauseIcon className="size-3.5" />
                {t("Pause")}
                <span className="text-muted-foreground tabular-nums">{enabledSelected.length}</span>
              </Button>
            )}
            {pausedSelected.length > 0 && (
              <Button
                variant="outline"
                size="sm"
                disabled={bulkBusy}
                onClick={() => void bulkApply(pausedSelected, api.scanResumeSchedule, t("Schedule resumed"))}
              >
                <PlayIcon className="size-3.5" />
                {t("Resume")}
                <span className="text-muted-foreground tabular-nums">{pausedSelected.length}</span>
              </Button>
            )}
            <Button
              variant="outline"
              size="sm"
              className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
              disabled={bulkBusy}
              onClick={() => setDeleteTargets(selectedSchedules)}
            >
              <Trash2Icon className="size-3.5" />
              {t("Delete selected ({count})", { count: selectedSchedules.length })}
            </Button>
          </div>
        </div>
      )}

      {loading ? (
        <Card className="overflow-hidden py-0">
          <div className="flex items-center gap-2 border-b px-4 py-3 text-muted-foreground text-xs">
            <Skeleton className="h-3 w-24" />
            <Skeleton className="ml-auto h-3 w-16" />
          </div>
          <div className="divide-y">
            {[0, 1, 2, 3, 4].map((i) => (
              <div key={i} className="flex items-center gap-6 px-4 py-3.5">
                <Skeleton className="h-9 w-52" />
                <Skeleton className="h-5 w-20" />
                <Skeleton className="h-8 w-44" />
                <Skeleton className="h-8 w-36" />
                <Skeleton className="h-5 w-28" />
                <Skeleton className="ml-auto h-7 w-32" />
              </div>
            ))}
          </div>
        </Card>
      ) : schedules.length === 0 ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-3 py-14 text-center">
            <CalendarClockIcon className="size-10 text-muted-foreground/50" />
            <div>
              <p className="font-medium">{t("No scan schedules yet")}</p>
              <p className="mt-1 text-muted-foreground text-sm">
                {t("Create a schedule for recurring recon. The scheduler runs independently of agent triggers.")}
              </p>
            </div>
            <Button onClick={() => setDialog({ open: true })}>
              <PlusIcon className="size-4" /> {t("New schedule")}
            </Button>
          </CardContent>
        </Card>
      ) : (
        <Card className="overflow-hidden py-0">
          <Table className="min-w-[1220px]">
            <TableHeader className="bg-muted/35">
              <TableRow className="hover:bg-transparent">
                <TableHead className="w-9 pl-4">
                  <Checkbox
                    checked={allSelected ? true : someSelected ? "indeterminate" : false}
                    onCheckedChange={(checked) =>
                      setSelected(checked ? new Set(schedules.map((schedule) => schedule.id)) : new Set())
                    }
                    aria-label={t("Select all")}
                  />
                </TableHead>
                <TableHead className="w-[230px]">{t("Schedules")}</TableHead>
                <TableHead className="w-[100px]">{t("Status")}</TableHead>
                <TableHead className="w-[240px]">{t("Run frequency")}</TableHead>
                <TableHead className="w-[190px]">{t("Targets")}</TableHead>
                <TableHead className="w-[115px]">{t("Next run")}</TableHead>
                <TableHead className="w-[115px]">{t("Last run")}</TableHead>
                <TableHead className="w-[155px]">{t("Policy")}</TableHead>
                <TableHead className="w-[180px] pr-4 text-right">{t("Actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {schedules.map((sc) => (
                <ScheduleRow
                  key={sc.id}
                  schedule={sc}
                  selected={selected.has(sc.id)}
                  onSelect={() =>
                    setSelected((current) => {
                      const next = new Set(current);
                      if (next.has(sc.id)) next.delete(sc.id);
                      else next.add(sc.id);
                      return next;
                    })
                  }
                  running={runningId === sc.id}
                  onEdit={() => setDialog({ open: true, edit: sc })}
                  onHistory={() => setHistory(sc)}
                  onRun={() => void runNow(sc)}
                  onToggle={() =>
                    act(
                      () => (sc.enabled ? api.scanPauseSchedule(sc.id) : api.scanResumeSchedule(sc.id)),
                      sc.enabled ? t("Schedule paused") : t("Schedule resumed"),
                    )
                  }
                  onDelete={() => void remove(sc)}
                />
              ))}
            </TableBody>
          </Table>
        </Card>
      )}

      <Dialog open={deleteTargets.length > 0} onOpenChange={(open) => !open && !deleteBusy && setDeleteTargets([])}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("Permanently delete {count}", { count: deleteTargets.length })}</DialogTitle>
            <DialogDescription>{t("This action cannot be undone.")}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTargets([])} disabled={deleteBusy}>
              {t("Cancel")}
            </Button>
            <Button variant="destructive" onClick={() => void confirmBulkDelete()} disabled={deleteBusy}>
              {deleteBusy ? t("Deleting…") : t("Delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ScheduleDialog
        open={dialog.open}
        edit={dialog.edit}
        onOpenChange={(open) => setDialog((d) => ({ ...d, open }))}
        onSaved={load}
      />
      <HistoryDialog schedule={history} onOpenChange={(open) => !open && setHistory(null)} />
    </div>
  );
}

function ScheduleRow({
  schedule,
  selected,
  onSelect,
  running,
  onEdit,
  onHistory,
  onRun,
  onToggle,
  onDelete,
}: {
  schedule: ScanSchedule;
  selected: boolean;
  onSelect: () => void;
  running: boolean;
  onEdit: () => void;
  onHistory: () => void;
  onRun: () => void;
  onToggle: () => void;
  onDelete: () => void;
}) {
  const targets = scanTargets(schedule.scope as Record<string, unknown> | undefined);
  return (
    <TableRow className={selected ? "bg-muted/45" : undefined}>
      <TableCell className="pl-4">
        <Checkbox checked={selected} onCheckedChange={onSelect} aria-label={schedule.name} />
      </TableCell>
      <TableCell className="min-w-0">
        <div className="flex min-w-0 items-center gap-2">
          <span className="max-w-[190px] truncate font-medium">{schedule.name}</span>
          <span className="shrink-0 font-mono text-[11px] text-muted-foreground">#{schedule.id}</span>
        </div>
        <div className="mt-1 flex items-center gap-1.5">
          <Badge variant="outline" className="text-[10px] text-muted-foreground">
            {schedule.node_placement}
          </Badge>
          <ScanAssetPlaneBadge plane={schedule.asset_plane} networkScopeId={schedule.network_scope_id} />
        </div>
      </TableCell>
      <TableCell>
        <Badge variant={schedule.enabled ? "default" : "secondary"} className="text-[10px]">
          {schedule.enabled ? t("Enabled") : t("Paused")}
        </Badge>
      </TableCell>
      <TableCell className="max-w-[240px]">
        <div className="truncate text-xs font-medium" title={scheduleSummary(schedule.cron_expr)}>
          {scheduleSummary(schedule.cron_expr)}
        </div>
        <div className="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">
          {schedule.cron_expr} · {schedule.timezone}
        </div>
      </TableCell>
      <TableCell className="max-w-[190px]">
        {targets.length > 0 ? (
          <>
            <div className="text-xs tabular-nums">
              <span className="font-medium text-foreground">{targets.length}</span>{" "}
              <span className="text-muted-foreground">{t("targets")}</span>
            </div>
            <div className="mt-1 truncate font-mono text-[10px] text-muted-foreground" title={targets.join("\n")}>
              {targets[0]}
              {targets.length > 1 ? ` +${targets.length - 1}` : ""}
            </div>
          </>
        ) : (
          <span className="text-[11px] text-muted-foreground">{t("No targets snapshotted")}</span>
        )}
      </TableCell>
      <TableCell>
        <ScanTime value={schedule.next_run_at} className="text-xs text-foreground" />
      </TableCell>
      <TableCell>
        <ScanTime value={schedule.last_run_at} className="text-xs" />
      </TableCell>
      <TableCell className="text-[10px] text-muted-foreground">
        <div className="truncate" title={`${t("Missed")}: ${missedPolicyLabel(schedule.missed_policy)}`}>
          {t("Missed")} · {missedPolicyLabel(schedule.missed_policy)}
        </div>
        <div className="mt-0.5 truncate" title={`${t("Overlap")}: ${overlapPolicyLabel(schedule.overlap_policy)}`}>
          {t("Overlap")} · {overlapPolicyLabel(schedule.overlap_policy)}
        </div>
        <div className="mt-0.5">
          {t("Grace")} {schedule.grace_seconds}s
        </div>
      </TableCell>
      <TableCell className="pr-4 text-right">
        <div className="flex items-center justify-end gap-0.5">
          <Button
            variant="ghost"
            size="icon"
            className="size-7"
            title={t("Run now")}
            aria-label={t("Run now")}
            disabled={running}
            onClick={onRun}
          >
            <ZapIcon className={running ? "size-3.5 animate-pulse" : "size-3.5"} />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-7"
            title={t("History")}
            aria-label={t("History")}
            onClick={onHistory}
          >
            <HistoryIcon className="size-3.5" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-7"
            title={t("Edit")}
            aria-label={t("Edit")}
            onClick={onEdit}
          >
            <PencilIcon className="size-3.5" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-7"
            title={schedule.enabled ? t("Pause") : t("Resume")}
            aria-label={schedule.enabled ? t("Pause") : t("Resume")}
            onClick={onToggle}
          >
            {schedule.enabled ? <PauseIcon className="size-3.5" /> : <PlayIcon className="size-3.5" />}
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-7 text-destructive hover:text-destructive"
            title={t("Delete")}
            aria-label={t("Delete")}
            onClick={onDelete}
          >
            <Trash2Icon className="size-3.5" />
          </Button>
        </div>
      </TableCell>
    </TableRow>
  );
}

function ScheduleDialog({
  open,
  edit,
  onOpenChange,
  onSaved,
}: {
  open: boolean;
  edit?: ScanSchedule;
  onOpenChange: (open: boolean) => void;
  onSaved: () => void | Promise<void>;
}) {
  const [templates, setTemplates] = React.useState<ScanProfile[]>([]);
  const [name, setName] = React.useState("");
  const [targets, setTargets] = React.useState("");
  const [profileId, setProfileId] = React.useState("");
  const [mode, setMode] = React.useState<ScheduleMode>("daily");
  const [intervalHours, setIntervalHours] = React.useState("6");
  const [minute, setMinute] = React.useState("0");
  const [time, setTime] = React.useState("02:00");
  const [weekday, setWeekday] = React.useState("1");
  const [monthDay, setMonthDay] = React.useState("1");
  const [customCron, setCustomCron] = React.useState("0 2 * * *");
  const [timezone, setTimezone] = React.useState("Asia/Shanghai");
  const [placement, setPlacement] = React.useState("local_only");
  const [overflow, setOverflow] = React.useState(false);
  const [grace, setGrace] = React.useState("3600");
  const [missed, setMissed] = React.useState("skip");
  const [overlap, setOverlap] = React.useState("skip");
  const [maxRuntime, setMaxRuntime] = React.useState("0");
  const [enabled, setEnabled] = React.useState(true);
  const [companyId, setCompanyId] = React.useState("0");
  const [useCompanyAssets, setUseCompanyAssets] = React.useState(false);
  const [icps, setICPs] = React.useState("");
  const [assetPlane, setAssetPlane] = React.useState<"external" | "intranet">("external");
  const [networkScopeId, setNetworkScopeId] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const defaultTimezone = React.useMemo(() => {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone || "Asia/Shanghai";
    } catch {
      return "Asia/Shanghai";
    }
  }, []);
  const timezoneValid = React.useMemo(() => validTimezone(timezone), [timezone]);
  const timezoneChoices = React.useMemo(
    () => Array.from(new Set([timezone, ...TIMEZONES].filter(Boolean))),
    [timezone],
  );
  const timeHour = timeParts(time).hour.padStart(2, "0");
  const timeMinute = timeParts(time).minute.padStart(2, "0");

  React.useEffect(() => {
    if (!open) return;
    api
      .scanTemplates()
      .then((r) => {
        setTemplates(r.templates ?? []);
        if (!profileId) {
          const baseline = (r.templates ?? []).find((p) => p.name === "web-baseline") ?? r.templates?.[0];
          if (baseline) setProfileId(String(baseline.id));
        }
      })
      .catch((err) => toast.error((err as Error).message));
  }, [open, profileId]);

  React.useEffect(() => {
    if (!open) return;
    if (edit) {
      setName(edit.name);
      setTargets(scanTargets(edit.scope as Record<string, unknown>).join("\n"));
      setCompanyId(edit.company_id ? String(edit.company_id) : "0");
      setAssetPlane(edit.asset_plane === "intranet" ? "intranet" : "external");
      setNetworkScopeId(edit.network_scope_id ? String(edit.network_scope_id) : "");
      setUseCompanyAssets(edit.scope?.company_assets === true);
      setICPs(Array.isArray(edit.scope?.icps) ? (edit.scope.icps as string[]).join("\n") : "");
      setProfileId(String(edit.profile_id));
      const inferred = inferSchedule(edit.cron_expr);
      setMode(inferred.mode);
      setCustomCron(edit.cron_expr);
      if (inferred.intervalHours) setIntervalHours(inferred.intervalHours);
      if (inferred.minute) setMinute(inferred.minute);
      if (inferred.time) setTime(inferred.time);
      if (inferred.weekday) setWeekday(inferred.weekday);
      if (inferred.monthDay) setMonthDay(inferred.monthDay);
      setTimezone(edit.timezone);
      setPlacement(edit.node_placement);
      setOverflow(edit.allow_remote_overflow);
      setGrace(String(edit.grace_seconds));
      setMissed(edit.missed_policy);
      setOverlap(edit.overlap_policy);
      setMaxRuntime(String(edit.max_runtime_seconds));
      setEnabled(edit.enabled);
    } else {
      setName("");
      setTargets("");
      setCompanyId("0");
      setAssetPlane("external");
      setNetworkScopeId("");
      setUseCompanyAssets(false);
      setICPs("");
      setMode("daily");
      setIntervalHours("6");
      setMinute("0");
      setTime("02:00");
      setWeekday("1");
      setMonthDay("1");
      setCustomCron("0 2 * * *");
      setTimezone(defaultTimezone);
      setPlacement("local_only");
      setOverflow(false);
      setGrace("3600");
      setMissed("skip");
      setOverlap("skip");
      setMaxRuntime("0");
      setEnabled(true);
    }
  }, [open, edit, defaultTimezone]);

  const cron = React.useMemo(() => {
    if (mode === "custom") return customCron.trim() || "0 2 * * *";
    const { hour, minute: minuteOfHour } = timeParts(time);
    if (mode === "interval") return `${minute} */${intervalHours} * * *`;
    if (mode === "daily") return `${minuteOfHour} ${hour} * * *`;
    if (mode === "weekly") return `${minuteOfHour} ${hour} * * ${weekday}`;
    return `${minuteOfHour} ${hour} ${monthDay} * *`;
  }, [mode, customCron, time, minute, intervalHours, weekday, monthDay]);

  const summary = React.useMemo(() => {
    if (mode === "custom") return t("Custom Cron");
    if (mode === "interval") {
      if (intervalHours === "1") {
        return t("Every hour at minute {minute}", { minute });
      }
      return t("Every {count} hours at minute {minute}", { count: intervalHours, minute });
    }
    if (mode === "daily") return t("Daily at {time}", { time });
    if (mode === "weekly") {
      return t("Weekly on {weekday} at {time}", {
        weekday: t(WEEKDAY_KEYS[Number(weekday)] ?? "Monday"),
        time,
      });
    }
    return t("Monthly on day {day} at {time}", { day: monthDay, time });
  }, [mode, intervalHours, minute, time, weekday, monthDay]);

  const selectMode = (next: ScheduleMode) => {
    if (next === "custom" && mode !== "custom") setCustomCron(cron);
    setMode(next);
  };

  const applyPreset = (next: {
    mode: ScheduleMode;
    intervalHours?: string;
    minute?: string;
    time?: string;
    weekday?: string;
    monthDay?: string;
  }) => {
    setMode(next.mode);
    if (next.intervalHours) setIntervalHours(next.intervalHours);
    if (next.minute) setMinute(next.minute);
    if (next.time) setTime(next.time);
    if (next.weekday) setWeekday(next.weekday);
    if (next.monthDay) setMonthDay(next.monthDay);
  };

  const submit = async () => {
    const scope = scopeFromLines(targets);
    const icpValues = icps
      .split(/[\n,]+/)
      .map((value) => value.trim())
      .filter(Boolean);
    const useCompanyScope = companyId !== "" && companyId !== "0" && (useCompanyAssets || icpValues.length > 0);
    if (
      !scope.root_domains.length &&
      !scope.cidrs.length &&
      !scope.ips.length &&
      !scope.urls.length &&
      !useCompanyScope
    ) {
      toast.error(t("Enter at least one target"));
      return;
    }
    if (!name.trim()) {
      toast.error(t("Name is required"));
      return;
    }
    if (!timezoneValid) {
      toast.error(t("Unknown timezone; pick one from the list."));
      return;
    }
    const body = {
      name: name.trim(),
      profile_id: Number(profileId) || 0,
      company_id: companyId !== "" && companyId !== "0" ? Number(companyId) : undefined,
      asset_plane: assetPlane,
      network_scope_id: assetPlane === "intranet" && networkScopeId ? Number(networkScopeId) : undefined,
      scope: useCompanyScope ? { ...scope, company_assets: useCompanyAssets, icps: icpValues } : scope,
      cron_expr: cron.trim(),
      timezone: timezone.trim(),
      node_placement: placement,
      allow_remote_overflow: placement === "local_first" && overflow,
      grace_seconds: Number(grace) || 0,
      missed_policy: missed,
      overlap_policy: overlap,
      max_runtime_seconds: Number(maxRuntime) || 0,
      enabled,
    };
    setBusy(true);
    try {
      if (edit) await api.scanUpdateSchedule(edit.id, body);
      else await api.scanCreateSchedule(body);
      toast.success(edit ? t("Schedule updated") : t("Schedule created"));
      onOpenChange(false);
      await onSaved();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const modes: { value: ScheduleMode; label: string; icon: typeof TimerIcon }[] = [
    { value: "interval", label: t("Interval"), icon: TimerIcon },
    { value: "daily", label: t("Daily"), icon: SunriseIcon },
    { value: "weekly", label: t("Weekly"), icon: CalendarDaysIcon },
    { value: "monthly", label: t("Monthly"), icon: CalendarRangeIcon },
    { value: "custom", label: t("Custom"), icon: TerminalIcon },
  ];
  const presets: { label: string; cron: string; value: Parameters<typeof applyPreset>[0] }[] = [
    { label: t("Every hour"), cron: "0 */1 * * *", value: { mode: "interval", intervalHours: "1", minute: "0" } },
    { label: t("Every 6 hours"), cron: "0 */6 * * *", value: { mode: "interval", intervalHours: "6", minute: "0" } },
    { label: t("Daily at 02:00"), cron: "0 2 * * *", value: { mode: "daily", time: "02:00" } },
    {
      label: t("Weekly on Monday at 09:00"),
      cron: "0 9 * * 1",
      value: { mode: "weekly", weekday: "1", time: "09:00" },
    },
    {
      label: t("Monthly on day 1 at 03:00"),
      cron: "0 3 1 * *",
      value: { mode: "monthly", monthDay: "1", time: "03:00" },
    },
  ];
  const intervalOptions = INTERVAL_HOURS.includes(intervalHours) ? INTERVAL_HOURS : [intervalHours, ...INTERVAL_HOURS];
  const minuteOptions = MINUTE_STEPS.includes(minute) ? MINUTE_STEPS : [minute, ...MINUTE_STEPS];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[90dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-5xl">
        <DialogHeader className="flex-row items-start gap-3 border-b bg-muted/20 px-5 py-4">
          <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
            <CalendarClockIcon className="size-4" />
          </span>
          <div className="grid min-w-0 flex-1 gap-1 pr-7">
            <DialogTitle className="text-base">{edit ? t("Edit scan schedule") : t("New scan schedule")}</DialogTitle>
            <DialogDescription className="text-xs leading-relaxed">
              {t(
                "Choose a recurring time or use advanced Cron in an IANA timezone. The schedule creates jobs; execution still uses the same lease queue and node placement.",
              )}
            </DialogDescription>
          </div>
        </DialogHeader>
        <div className="min-h-0 flex-1 overflow-x-hidden overflow-y-auto px-5 py-4">
          <div className="grid gap-3 lg:grid-cols-2">
            <div className="contents lg:flex lg:flex-col lg:gap-3">
              <ScanFormSection className="order-1" icon={WorkflowIcon} title={t("Basics")}>
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="grid gap-2">
                    <Label htmlFor="scan-schedule-name">{t("Name")}</Label>
                    <Input
                      id="scan-schedule-name"
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      className="h-9 rounded-lg bg-background/70"
                    />
                  </div>
                  <div className="grid gap-2">
                    <Label>{t("Workflow")}</Label>
                    <WorkflowSelect
                      value={profileId}
                      onValueChange={setProfileId}
                      templates={templates}
                      placeholder={t("Built-in web baseline")}
                    />
                  </div>
                </div>
              </ScanFormSection>

              <ScanFormSection
                className="order-3 flex flex-1 flex-col [&>div:last-child]:flex [&>div:last-child]:flex-1 [&>div:last-child]:flex-col"
                icon={CalendarClockIcon}
                title={t("Run frequency")}
              >
                <fieldset className="m-0 grid min-w-0 grid-cols-5 gap-1 rounded-xl border border-border/60 bg-background/40 p-1">
                  <legend className="sr-only">{t("Run frequency")}</legend>
                  {modes.map((item) => {
                    const ModeIcon = item.icon;
                    const active = mode === item.value;
                    return (
                      <button
                        key={item.value}
                        type="button"
                        aria-pressed={active}
                        onClick={() => selectMode(item.value)}
                        className={cn(
                          "flex h-11 flex-col items-center justify-center gap-1 rounded-lg text-[11px] font-medium transition-all",
                          active
                            ? "bg-primary/10 text-primary shadow-sm ring-1 ring-primary/25"
                            : "text-muted-foreground hover:bg-background/70 hover:text-foreground",
                        )}
                      >
                        <ModeIcon className="size-3.5" />
                        <span className="leading-none">{item.label}</span>
                      </button>
                    );
                  })}
                </fieldset>

                <div className="flex flex-wrap items-center gap-1.5">
                  <span
                    className="mr-0.5 flex size-5 shrink-0 items-center justify-center rounded-md bg-muted/60 text-muted-foreground"
                    title={t("Quick presets")}
                    role="img"
                    aria-label={t("Quick presets")}
                  >
                    <SparklesIcon className="size-3" />
                  </span>
                  {presets.map((preset) => {
                    const active = cron === preset.cron;
                    return (
                      <button
                        key={preset.label}
                        type="button"
                        aria-pressed={active}
                        onClick={() => applyPreset(preset.value)}
                        className={cn(
                          "h-6 rounded-full border px-2.5 text-[10px] font-normal transition-colors",
                          active
                            ? "border-primary/35 bg-primary/10 text-primary"
                            : "border-border/70 bg-background/50 text-muted-foreground hover:border-border hover:text-foreground",
                        )}
                      >
                        {preset.label}
                      </button>
                    );
                  })}
                </div>

                <div className="grid gap-3 rounded-xl border border-border/60 bg-background/45 p-3">
                  {mode === "interval" && (
                    <div className="grid grid-cols-2 gap-3">
                      <div className="grid gap-1.5">
                        <Label className="text-[11px] text-muted-foreground">{t("Every N hours")}</Label>
                        <Select value={intervalHours} onValueChange={setIntervalHours}>
                          <SelectTrigger
                            size="lg"
                            className="w-full rounded-lg bg-background/70 font-medium tabular-nums"
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent className="min-w-(--radix-select-trigger-width)">
                            {intervalOptions.map((value) => (
                              <SelectItem key={value} value={value}>
                                {value}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="grid gap-1.5">
                        <Label className="text-[11px] text-muted-foreground">{t("At minute")}</Label>
                        <Select value={minute} onValueChange={setMinute}>
                          <SelectTrigger
                            size="lg"
                            className="w-full rounded-lg bg-background/70 font-medium tabular-nums"
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent className="min-w-(--radix-select-trigger-width)">
                            {minuteOptions.map((value) => (
                              <SelectItem key={value} value={value}>
                                {value}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                    </div>
                  )}
                  {(mode === "daily" || mode === "weekly" || mode === "monthly") && (
                    <>
                      <div className={cn("grid gap-3", mode === "daily" ? "grid-cols-1" : "grid-cols-2")}>
                        {mode === "weekly" && (
                          <div className="grid gap-1.5">
                            <Label className="text-[11px] text-muted-foreground">{t("Weekday")}</Label>
                            <Select value={weekday} onValueChange={setWeekday}>
                              <SelectTrigger size="lg" className="w-full rounded-lg bg-background/70">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent className="min-w-(--radix-select-trigger-width)">
                                {WEEKDAYS.map((value) => (
                                  <SelectItem key={value} value={value}>
                                    {t(WEEKDAY_KEYS[Number(value)] ?? "Monday")}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </div>
                        )}
                        {mode === "monthly" && (
                          <div className="grid gap-1.5">
                            <Label className="text-[11px] text-muted-foreground">{t("Day of month")}</Label>
                            <Select value={monthDay} onValueChange={setMonthDay}>
                              <SelectTrigger size="lg" className="w-full rounded-lg bg-background/70 tabular-nums">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent className="min-w-(--radix-select-trigger-width)">
                                {MONTH_DAYS.map((value) => (
                                  <SelectItem key={value} value={value}>
                                    {value}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </div>
                        )}
                        <div className="grid gap-1.5">
                          <Label className="text-[11px] text-muted-foreground">{t("Time of day")}</Label>
                          <div className="flex items-center gap-2">
                            <Select value={timeHour} onValueChange={(hour) => setTime(timeValue(hour, timeMinute))}>
                              <SelectTrigger
                                size="lg"
                                className="flex-1 rounded-lg bg-background/70 font-medium tabular-nums"
                              >
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent className="max-h-64 min-w-(--radix-select-trigger-width)">
                                {HOURS.map((hour) => (
                                  <SelectItem key={hour} value={hour} className="tabular-nums">
                                    {hour}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <span className="text-muted-foreground">:</span>
                            <Select value={timeMinute} onValueChange={(minute) => setTime(timeValue(timeHour, minute))}>
                              <SelectTrigger
                                size="lg"
                                className="flex-1 rounded-lg bg-background/70 font-medium tabular-nums"
                              >
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent className="max-h-64 min-w-(--radix-select-trigger-width)">
                                {MINUTES_OF_HOUR.map((minute) => (
                                  <SelectItem key={minute} value={minute} className="tabular-nums">
                                    {minute}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </div>
                        </div>
                      </div>
                      <div className="flex flex-wrap gap-1">
                        {TIME_PRESETS.map((preset) => (
                          <button
                            key={preset}
                            type="button"
                            aria-pressed={time === preset}
                            onClick={() => setTime(preset)}
                            className={cn(
                              "h-6 rounded-full border px-2 text-[10px] tabular-nums transition-colors",
                              time === preset
                                ? "border-primary/35 bg-primary/10 text-primary"
                                : "border-border/70 bg-background/50 text-muted-foreground hover:border-border hover:text-foreground",
                            )}
                          >
                            {preset}
                          </button>
                        ))}
                      </div>
                    </>
                  )}
                  {mode === "custom" && (
                    <div className="grid gap-2">
                      <Label className="text-[11px] text-muted-foreground">{t("Cron expression")}</Label>
                      <Input
                        value={customCron}
                        onChange={(e) => setCustomCron(e.target.value)}
                        className="h-9 rounded-lg bg-background/70 font-mono"
                        placeholder="0 2 * * *"
                      />
                      <p className="text-[10px] text-muted-foreground">
                        {t("Use five fields: minute hour day month weekday.")}
                      </p>
                    </div>
                  )}
                </div>

                <div className="grid gap-1.5">
                  <Label className="text-[11px] text-muted-foreground">{t("Timezone")}</Label>
                  <Popover>
                    <PopoverTrigger asChild>
                      <Button
                        type="button"
                        variant="outline"
                        className="h-9 w-full justify-between rounded-lg bg-background/70 text-xs font-normal"
                      >
                        <span className="flex min-w-0 items-center gap-2">
                          <Globe2Icon className="size-3.5 shrink-0 text-muted-foreground" />
                          <span className="truncate font-mono">{timezone || t("Select a timezone")}</span>
                        </span>
                        <span className="ml-2 shrink-0 text-[10px] text-muted-foreground">
                          {timezoneOffset(timezone)}
                        </span>
                      </Button>
                    </PopoverTrigger>
                    <PopoverContent align="start" className="w-(--radix-popover-trigger-width) p-0">
                      <Command>
                        <CommandInput placeholder={t("Search IANA timezone…")} />
                        <CommandList className="max-h-64">
                          <CommandEmpty>{t("No timezone found.")}</CommandEmpty>
                          {timezoneChoices.map((zone) => (
                            <CommandItem key={zone} value={zone} onSelect={() => setTimezone(zone)}>
                              <CheckIcon className={cn("size-3.5", zone === timezone ? "opacity-100" : "opacity-0")} />
                              <span className="flex-1 truncate font-mono text-xs">{zone}</span>
                              <span className="text-[10px] text-muted-foreground">{timezoneOffset(zone)}</span>
                            </CommandItem>
                          ))}
                        </CommandList>
                      </Command>
                    </PopoverContent>
                  </Popover>
                  {!timezoneValid && (
                    <p className="text-[10px] text-destructive">{t("Unknown timezone; pick one from the list.")}</p>
                  )}
                </div>

                <div className="mt-auto overflow-hidden rounded-xl border border-primary/20 bg-primary/[0.055] px-3 py-2.5">
                  <div className="flex items-center justify-between gap-3">
                    <div className="flex min-w-0 items-center gap-2.5">
                      <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
                        <ClockIcon className="size-4" />
                      </span>
                      <div className="min-w-0">
                        <p className="text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                          {t("Schedule preview")}
                        </p>
                        <p className="truncate text-sm font-medium leading-snug">{summary}</p>
                        <p className="truncate text-[10px] text-muted-foreground">
                          {timezone} · {timezoneOffset(timezone)}
                        </p>
                      </div>
                    </div>
                    <code className="shrink-0 rounded-md border border-border/60 bg-background/70 px-2 py-1 font-mono text-[10px] text-muted-foreground">
                      {cron}
                    </code>
                  </div>
                </div>
              </ScanFormSection>
            </div>

            <div className="contents lg:flex lg:flex-col lg:gap-3">
              <ScanFormSection className="order-2" icon={TargetIcon} title={t("Targets")}>
                <TargetScopeField id="scan-schedule-targets" value={targets} onValueChange={setTargets} />
                <CompanyAssetScopeField
                  idPrefix="scan-schedule"
                  companyId={companyId}
                  onCompanyChange={(value) => {
                    setCompanyId(value);
                    setNetworkScopeId("");
                  }}
                  useAssets={useCompanyAssets}
                  onUseAssetsChange={setUseCompanyAssets}
                  icps={icps}
                  onICPsChange={setICPs}
                />
                <ScanResourcePlaneField
                  idPrefix="scan-schedule"
                  assetPlane={assetPlane}
                  onAssetPlaneChange={(value) => {
                    setAssetPlane(value);
                    if (value === "external") setNetworkScopeId("");
                  }}
                  companyId={companyId}
                  networkScopeId={networkScopeId}
                  onNetworkScopeChange={setNetworkScopeId}
                />
              </ScanFormSection>

              <ScanFormSection
                className="order-4 flex flex-1 flex-col [&>div:last-child]:flex [&>div:last-child]:flex-1 [&>div:last-child]:flex-col"
                icon={ServerIcon}
                title={t("Execution")}
              >
                <div className="grid gap-2">
                  <div className="flex min-h-4 flex-wrap items-baseline gap-x-2 gap-y-0.5">
                    <Label>{t("Node placement")}</Label>
                    <span className="text-[11px] text-muted-foreground">{t(scanPlacementDescription(placement))}</span>
                  </div>
                  <ScanPlacementSelect value={placement} onValueChange={setPlacement} showDescription={false} />
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="grid gap-2">
                    <Label>{t("Missed policy")}</Label>
                    <Select value={missed} onValueChange={setMissed}>
                      <SelectTrigger size="lg" className="w-full rounded-lg bg-background/70">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent className="min-w-(--radix-select-trigger-width)">
                        <SelectItem value="skip">{t("Skip missed runs")}</SelectItem>
                        <SelectItem value="catch_up_once">{t("Catch up once")}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="grid gap-2">
                    <Label>{t("Overlap policy")}</Label>
                    <Select value={overlap} onValueChange={setOverlap}>
                      <SelectTrigger size="lg" className="w-full rounded-lg bg-background/70">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent className="min-w-(--radix-select-trigger-width)">
                        <SelectItem value="skip">{t("Skip while running")}</SelectItem>
                        <SelectItem value="queue_one">{t("Queue one")}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="grid gap-2">
                    <Label>{t("Grace seconds")}</Label>
                    <Input
                      type="number"
                      value={grace}
                      onChange={(e) => setGrace(e.target.value)}
                      className="h-9 rounded-lg bg-background/70"
                    />
                  </div>
                  <div className="grid gap-2">
                    <Label>{t("Max runtime seconds")}</Label>
                    <Input
                      type="number"
                      value={maxRuntime}
                      onChange={(e) => setMaxRuntime(e.target.value)}
                      className="h-9 rounded-lg bg-background/70"
                    />
                  </div>
                </div>
                {placement === "local_first" && (
                  <label
                    htmlFor="scan-schedule-overflow"
                    className="flex items-start gap-3 rounded-lg border border-border/70 bg-background/50 p-3"
                  >
                    <Checkbox
                      id="scan-schedule-overflow"
                      checked={overflow}
                      onCheckedChange={(v) => setOverflow(v === true)}
                      className="mt-0.5"
                    />
                    <span className="text-xs leading-relaxed">
                      {t("Allow remote overflow when the local node is busy or offline")}
                    </span>
                  </label>
                )}
                <div className="mt-auto flex items-center justify-between gap-3 rounded-lg border border-border/70 bg-background/50 px-3 py-2.5">
                  <Label htmlFor="scan-schedule-enabled" className="text-sm font-medium">
                    {t("Enabled")}
                  </Label>
                  <Switch id="scan-schedule-enabled" checked={enabled} onCheckedChange={setEnabled} />
                </div>
              </ScanFormSection>
            </div>
          </div>
        </div>
        <DialogFooter className="mx-0 mb-0 rounded-none border-t bg-muted/30 px-5 py-3">
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={busy || !timezoneValid}>
            {busy ? t("Saving…") : t("Save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function HistoryDialog({
  schedule,
  onOpenChange,
}: {
  schedule: ScanSchedule | null;
  onOpenChange: (open: boolean) => void;
}) {
  const [runs, setRuns] = React.useState<ScanScheduleRun[]>([]);
  const [loading, setLoading] = React.useState(false);
  React.useEffect(() => {
    if (!schedule) return;
    setLoading(true);
    api
      .scanScheduleRuns(schedule.id)
      .then((r) => setRuns(r.runs ?? []))
      .catch((err) => toast.error((err as Error).message))
      .finally(() => setLoading(false));
  }, [schedule]);
  return (
    <Dialog open={!!schedule} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t("Run history: {name}", { name: schedule?.name ?? "" })}</DialogTitle>
          <DialogDescription>
            {t("Each occurrence is audited once, including skipped and blocked slots.")}
          </DialogDescription>
        </DialogHeader>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("Scheduled for")}</TableHead>
              <TableHead>{t("State")}</TableHead>
              <TableHead>{t("Job")}</TableHead>
              <TableHead>{t("Reason")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {runs.map((run) => (
              <TableRow key={run.id}>
                <TableCell>
                  <ScanTime value={run.scheduled_for} className="text-xs text-foreground" />
                </TableCell>
                <TableCell>
                  <Badge variant={RUN_STATE_META[run.state]?.variant ?? "outline"} className="text-[10px]">
                    {t(RUN_STATE_META[run.state]?.label ?? run.state)}
                  </Badge>
                </TableCell>
                <TableCell>
                  {run.job_id ? (
                    <Link
                      href={`/scan/jobs/detail?id=${run.job_id}`}
                      className="font-mono text-primary text-xs hover:underline"
                    >
                      #{run.job_id}
                    </Link>
                  ) : (
                    "—"
                  )}
                </TableCell>
                <TableCell className="max-w-[260px] truncate text-xs text-muted-foreground" title={run.reason}>
                  {run.reason || "—"}
                </TableCell>
              </TableRow>
            ))}
            {!loading && runs.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} className="py-8 text-center text-muted-foreground text-sm">
                  {t("No runs yet.")}
                </TableCell>
              </TableRow>
            )}
            {loading && (
              <TableRow>
                <TableCell colSpan={4} className="py-8 text-center text-muted-foreground text-sm">
                  {t("Loading…")}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </DialogContent>
    </Dialog>
  );
}
