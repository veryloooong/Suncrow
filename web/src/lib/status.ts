// Centralised status → color/label semantics, reused across the whole app.
// Spec §8.3: intent / coverage / task / severity each have a consistent color set.

import { t } from "@/i18n";

export type Tone = "neutral" | "blue" | "green" | "amber" | "red" | "rose" | "violet" | "slate";

export const toneClasses: Record<Tone, string> = {
  neutral: "bg-muted text-muted-foreground border-transparent",
  blue: "bg-info/15 text-info border-info/25",
  green: "bg-success/15 text-success border-success/25",
  amber: "bg-warning/15 text-warning border-warning/25",
  red: "bg-destructive/15 text-destructive border-destructive/25",
  // rose is used for "Critical" — a solid high-emphasis fill clearly above the soft red outline of "High".
  rose: "bg-destructive text-destructive-foreground border-destructive",
  violet: "bg-primary/15 text-primary border-primary/25",
  slate: "bg-muted text-muted-foreground border-border",
};

export const toneDot: Record<Tone, string> = {
  neutral: "bg-muted-foreground",
  blue: "bg-info",
  green: "bg-success",
  amber: "bg-warning",
  red: "bg-destructive",
  rose: "bg-destructive",
  violet: "bg-primary",
  slate: "bg-muted-foreground",
};

interface StatusMeta {
  label: string;
  tone: Tone;
}

const intent: Record<string, StatusMeta> = {
  open: { label: t("Open"), tone: "slate" },
  running: { label: t("Running"), tone: "blue" },
  paused: { label: t("Paused"), tone: "amber" },
  done: { label: t("Completed"), tone: "green" },
  // blocked = model/API/network failures exhausted the retries; this intent barely explored anything (not an interception).
  blocked: { label: t("Error"), tone: "red" },
  // exhausted = the step/time budget cut the run short midway, only partial results written back (not "direction exhausted").
  exhausted: { label: t("Budget exhausted"), tone: "violet" },
  // stopped = legacy soft-deleted state (kept for historical data).
  stopped: { label: t("Stopped"), tone: "slate" },
  // deleted = the user soft-deleted this intent (nodes and lineage kept; see delete_reason for the reason).
  deleted: { label: t("Deleted"), tone: "slate" },
};

const task: Record<string, StatusMeta> = {
  created: { label: t("Created"), tone: "slate" },
  queued: { label: t("Queued"), tone: "amber" },
  running: { label: t("Running"), tone: "blue" },
  paused: { label: t("Paused"), tone: "amber" },
  done: { label: t("Completed"), tone: "green" },
  failed: { label: t("Failed"), tone: "red" },
  timeout: { label: t("Timed out"), tone: "amber" },
};

const severity: Record<string, StatusMeta> = {
  critical: { label: t("Critical"), tone: "rose" },
  high: { label: t("High"), tone: "red" },
  medium: { label: t("Medium"), tone: "amber" },
  low: { label: t("Low"), tone: "slate" },
};

const finding: Record<string, StatusMeta> = {
  pending: { label: t("Pending"), tone: "amber" },
  in_progress: { label: t("In progress"), tone: "blue" },
  confirmed: { label: t("Confirmed"), tone: "red" },
  resolved: { label: t("Resolved"), tone: "green" },
  fixed: { label: t("Fixed"), tone: "green" },
  false_positive: { label: t("False positive"), tone: "slate" },
  ignored: { label: t("Ignored"), tone: "neutral" },
  duplicate: { label: t("Duplicate"), tone: "neutral" },
  risk_accepted: { label: t("Risk accepted"), tone: "violet" },
};

const engine: Record<string, StatusMeta> = {
  exploring: { label: t("Exploring"), tone: "blue" },
  paused: { label: t("Paused"), tone: "amber" },
  stalled: { label: t("Stalled"), tone: "red" },
  idle: { label: t("Idle"), tone: "neutral" },
};

const goal: Record<string, StatusMeta> = {
  open: { label: t("In progress"), tone: "blue" },
  met: { label: t("Met"), tone: "green" },
  abandoned: { label: t("Abandoned"), tone: "slate" },
};

const audit: Record<string, StatusMeta> = {
  allow: { label: t("Allow"), tone: "green" },
  block: { label: t("Block"), tone: "red" },
};

const node: Record<string, StatusMeta> = {
  observed: { label: t("Observed"), tone: "slate" },
  confirmed: { label: t("Confirmed"), tone: "green" },
  tombstoned: { label: t("Tombstoned"), tone: "neutral" },
};

// Notification delivery states. sending uses blue rather than amber: it is not "a problem"
// but "claimed and sending now", which must stay distinguishable from pending's waiting.
const delivery: Record<string, StatusMeta> = {
  pending: { label: t("Pending"), tone: "amber" },
  sending: { label: t("Sending"), tone: "blue" },
  sent: { label: t("Sent"), tone: "green" },
  failed: { label: t("Failed"), tone: "red" },
  skipped: { label: t("Skipped"), tone: "neutral" },
};

// Planner recovery states shown on the task detail page (planner_progress).
const planning: Record<string, StatusMeta> = {
  stalled: { label: t("Planning stalled"), tone: "amber" },
  retrying: { label: t("Planning retrying"), tone: "amber" },
  needs_attention: { label: t("Planning needs attention"), tone: "red" },
};

const maps = {
  intent,
  task,
  severity,
  finding,
  engine,
  goal,
  audit,
  node,
  delivery,
  planning,
} as const;

export type StatusDomain = keyof typeof maps;

export function statusMeta(domain: StatusDomain, key: string): StatusMeta {
  return maps[domain][key] ?? { label: t(key), tone: "neutral" };
}

// HTTP response status code → text colour (5xx red, 4xx amber, 3xx blue, 2xx green).
export function httpStatusTone(code: number): string {
  if (code >= 500) return "text-destructive";
  if (code >= 400) return "text-warning";
  if (code >= 300) return "text-info";
  if (code >= 200) return "text-success";
  return "text-muted-foreground";
}
