"use client";

import * as React from "react";

import Link from "next/link";

import {
  CheckIcon,
  HistoryIcon,
  LayersIcon,
  PencilIcon,
  PlusIcon,
  ShieldAlertIcon,
  UnlinkIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Markdown } from "@/components/markdown";
import { StatusBadge } from "@/components/status-badge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import { ApiError } from "@/lib/api-fetch";
import type {
  Finding,
  FindingCase,
  FindingCaseDecision,
  FindingCaseEvent,
  FindingCaseMember,
  Severity,
} from "@/lib/types";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low"];

type MemberAction = { kind: "review" | "detach"; member: FindingCaseMember } | null;

function fmtTime(ts: string): string {
  if (!ts) return "—";
  const date = new Date(ts);
  return Number.isNaN(date.getTime()) ? ts : date.toLocaleString(intlLocale);
}

function asSeverity(value: string | undefined, fallback: Severity): Severity {
  return value === "critical" || value === "high" || value === "medium" || value === "low" ? value : fallback;
}

function eventSummary(event: FindingCaseEvent): string {
  if (!event.detail) return "";
  return Object.entries(event.detail)
    .filter(([, value]) => value !== undefined && value !== null && value !== "")
    .map(([key, value]) => {
      if (Array.isArray(value)) return `${key}: ${value.join(", ")}`;
      if (typeof value === "object") return `${key}: ${JSON.stringify(value)}`;
      return `${key}: ${String(value)}`;
    })
    .join(" · ");
}

async function loadTaskFindingCandidates(taskId: string): Promise<Finding[]> {
  const task = await api.task(taskId).catch(() => null);
  const sourceTaskIds = task?.task_mode === "triage" ? (task.source_task_ids ?? []) : taskId ? [taskId] : [];
  if (sourceTaskIds.length === 0) return [];
  const groups = await Promise.all(sourceTaskIds.map((id) => api.findings(id).catch(() => [] as Finding[])));
  const seen = new Set<string>();
  const out: Finding[] = [];
  for (const finding of groups.flat()) {
    const id = finding.finding_id;
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push(finding);
  }
  return out;
}

function CandidatePicker({
  candidates,
  selected,
  loading,
  onToggle,
}: {
  candidates: Finding[];
  selected: string[];
  loading: boolean;
  onToggle: (findingId: string, checked: boolean) => void;
}) {
  if (loading) {
    return (
      <div className="flex items-center gap-2 rounded-md border p-3 text-muted-foreground text-sm">
        <Spinner className="size-4" />
        {t("Loading…")}
      </div>
    );
  }
  if (candidates.length === 0) {
    return (
      <p className="rounded-md border border-dashed p-3 text-muted-foreground text-sm">
        {t("No other ungrouped findings are available.")}
      </p>
    );
  }
  return (
    <div className="flex max-h-64 flex-col gap-2 overflow-y-auto rounded-md border p-2">
      {candidates.map((candidate) => {
        const id = candidate.finding_id ?? "";
        const checked = selected.includes(id);
        const checkboxId = `finding-case-candidate-${id}`;
        return (
          <div key={id} className="flex items-start gap-3 rounded-md p-2 hover:bg-muted/40">
            <Checkbox id={checkboxId} checked={checked} onCheckedChange={(value) => onToggle(id, value === true)} />
            <div className="min-w-0 flex-1">
              <label htmlFor={checkboxId} className="flex cursor-pointer flex-wrap items-center gap-1.5">
                <span className="truncate font-medium text-sm">
                  {candidate.name || candidate.vulnclass || t("Uncategorized")}
                </span>
                <span className="text-muted-foreground text-xs">#{id}</span>
                <StatusBadge domain="severity" value={candidate.severity} dot />
              </label>
              {candidate.summary && (
                <p className="mt-0.5 line-clamp-2 text-muted-foreground text-xs">{candidate.summary}</p>
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function FindingCasePanel({
  finding,
  taskId,
  canOperate,
  readOnly,
  onChanged,
}: {
  finding: Finding;
  taskId?: string;
  canOperate: boolean;
  readOnly?: boolean;
  onChanged: () => void;
}) {
  const caseId = finding.finding_case_id ?? "";
  const findingId = finding.finding_id ?? finding.id;
  const canMutate = canOperate && !readOnly;

  const [caseData, setCaseData] = React.useState<FindingCase | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const [editing, setEditing] = React.useState(false);
  const [title, setTitle] = React.useState("");
  const [summary, setSummary] = React.useState("");
  const [severity, setSeverity] = React.useState<Severity>(finding.severity);
  const [report, setReport] = React.useState("");

  const [creating, setCreating] = React.useState(false);
  const [adding, setAdding] = React.useState(false);
  const [candidates, setCandidates] = React.useState<Finding[]>([]);
  const [candidatesLoading, setCandidatesLoading] = React.useState(false);
  const [selectedIds, setSelectedIds] = React.useState<string[]>([]);
  const [newTitle, setNewTitle] = React.useState("");
  const [newSummary, setNewSummary] = React.useState("");
  const [newSeverity, setNewSeverity] = React.useState<Severity>(finding.severity);

  const [memberAction, setMemberAction] = React.useState<MemberAction>(null);
  const [reviewDecision, setReviewDecision] = React.useState<FindingCaseDecision>("merged");
  const [reviewReason, setReviewReason] = React.useState("");
  const [reviewEvidence, setReviewEvidence] = React.useState("");
  const [detachReason, setDetachReason] = React.useState("");

  const fillEditor = React.useCallback(
    (next: FindingCase) => {
      setTitle(next.title);
      setSummary(next.summary);
      setSeverity(asSeverity(next.severity, finding.severity));
      setReport(next.report);
    },
    [finding.severity],
  );

  const loadCase = React.useCallback(async () => {
    if (!caseId) {
      setCaseData(null);
      setError("");
      setLoading(false);
      return;
    }
    setLoading(true);
    setError("");
    try {
      const next = await api.getFindingCase(caseId);
      setCaseData(next);
      fillEditor(next);
    } catch (err) {
      setCaseData(null);
      setError((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, [caseId, fillEditor]);

  React.useEffect(() => {
    setEditing(false);
    setCreating(false);
    setAdding(false);
    setMemberAction(null);
    void loadCase();
  }, [loadCase]);

  React.useEffect(() => {
    setNewSeverity(finding.severity);
    setCandidates([]);
    setSelectedIds([]);
  }, [finding.severity]);

  const loadCandidates = React.useCallback(async (targetTaskId: string) => {
    if (!targetTaskId) {
      setCandidates([]);
      return;
    }
    setCandidatesLoading(true);
    try {
      setCandidates(await loadTaskFindingCandidates(targetTaskId));
    } catch (err) {
      toast.error(t("Failed to load findings: {error}", { error: (err as Error).message }));
      setCandidates([]);
    } finally {
      setCandidatesLoading(false);
    }
  }, []);

  const toggleCandidate = (id: string, checked: boolean) => {
    setSelectedIds((current) =>
      checked ? [...new Set([...current, id])] : current.filter((candidateId) => candidateId !== id),
    );
  };

  const memberIds = React.useMemo(
    () => new Set((caseData?.members ?? []).map((member) => String(member.finding_id))),
    [caseData?.members],
  );
  const availableCandidates = React.useMemo(
    () =>
      candidates.filter((candidate) => {
        const id = candidate.finding_id;
        if (!id || id === findingId || memberIds.has(id) || candidate.finding_case_id) return false;
        return true;
      }),
    [candidates, findingId, memberIds],
  );

  const openCreate = async () => {
    setCreating(true);
    setSelectedIds([]);
    setNewTitle("");
    setNewSummary("");
    setNewSeverity(finding.severity);
    await loadCandidates(taskId ?? "");
  };

  const createCase = async () => {
    if (!taskId || !findingId) return;
    if (selectedIds.length === 0) {
      toast.error(t("Select at least one other finding to group."));
      return;
    }
    const ids = [...new Set([findingId, ...selectedIds])].map(Number).filter((id) => Number.isFinite(id) && id > 0);
    if (ids.length < 2) {
      toast.error(t("Select at least one other finding to group."));
      return;
    }
    setBusy(true);
    try {
      const next = await api.createFindingCase(taskId, {
        finding_ids: ids,
        title: newTitle.trim() || undefined,
        summary: newSummary.trim() || undefined,
        severity: newSeverity,
      });
      setCaseData(next);
      fillEditor(next);
      setCreating(false);
      toast.success(t("Finding case created"));
      onChanged();
    } catch (err) {
      toast.error(t("Failed to create finding case: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  const openAdd = async () => {
    if (!caseData) return;
    setAdding(true);
    setSelectedIds([]);
    await loadCandidates(String(caseData.task_id));
  };

  const mergeFindings = async () => {
    if (!caseData || selectedIds.length === 0) return;
    setBusy(true);
    try {
      const next = await api.mergeFindingCase(
        String(caseData.id),
        selectedIds.map(Number).filter((id) => Number.isFinite(id) && id > 0),
      );
      setCaseData(next);
      setAdding(false);
      setSelectedIds([]);
      toast.success(t("Findings added to case"));
    } catch (err) {
      toast.error(t("Failed to add findings: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  const saveReport = async () => {
    if (!caseData) return;
    setBusy(true);
    try {
      const next = await api.updateFindingCaseReport(String(caseData.id), {
        expected_version: caseData.report_version,
        title,
        summary,
        severity,
        report,
      });
      setCaseData(next);
      fillEditor(next);
      setEditing(false);
      toast.success(t("Unified report saved"));
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t("The case changed elsewhere. Reloaded the latest version."));
        setEditing(false);
        await loadCase();
      } else {
        toast.error(t("Failed to save unified report: {error}", { error: (err as Error).message }));
      }
    } finally {
      setBusy(false);
    }
  };

  const openMemberAction = (kind: "review" | "detach", member: FindingCaseMember) => {
    setMemberAction({ kind, member });
    setReviewDecision("merged");
    setReviewReason("");
    setReviewEvidence("");
    setDetachReason("");
  };

  const submitReview = async () => {
    if (!caseData || memberAction?.kind !== "review") return;
    if (reviewDecision === "merged" && (!reviewReason.trim() || !reviewEvidence.trim())) {
      toast.error(t("A reason and root-cause evidence are required to record a merged decision."));
      return;
    }
    setBusy(true);
    try {
      const review = await api.reviewFindingCase(String(caseData.id), {
        finding_id: memberAction.member.finding_id,
        decision: reviewDecision,
        reason: reviewReason.trim() || undefined,
        root_cause_evidence: reviewEvidence.trim() || undefined,
      });
      if (reviewDecision === "merged" && review.decision === "independent") {
        toast.warning(
          t("Merged decision was downgraded to independent because a reason and root-cause evidence are required."),
        );
      } else {
        toast.success(t("Review recorded"));
      }
      setMemberAction(null);
      await loadCase();
    } catch (err) {
      toast.error(t("Failed to record review: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  const submitDetach = async () => {
    if (!caseData || memberAction?.kind !== "detach") return;
    if (!detachReason.trim()) {
      toast.error(t("Enter a reason before detaching this finding."));
      return;
    }
    setBusy(true);
    try {
      const next = await api.detachFindingCaseMember(
        String(caseData.id),
        memberAction.member.finding_id,
        detachReason.trim(),
      );
      setCaseData(next);
      setMemberAction(null);
      toast.success(t("Finding detached from case"));
      await loadCase();
      onChanged();
    } catch (err) {
      toast.error(t("Failed to detach finding: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  if (loading) {
    return (
      <Card id="finding-case">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <LayersIcon className="size-4 text-primary" /> {t("Finding case")}
          </CardTitle>
        </CardHeader>
        <CardContent className="flex items-center gap-2 text-muted-foreground text-sm">
          <Spinner className="size-4" /> {t("Loading…")}
        </CardContent>
      </Card>
    );
  }

  if (error) {
    return (
      <Card id="finding-case">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <LayersIcon className="size-4 text-primary" /> {t("Finding case")}
          </CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col items-start gap-3">
          <Alert variant="destructive">
            <ShieldAlertIcon className="size-4" />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
          <Button type="button" variant="outline" size="sm" onClick={() => void loadCase()}>
            {t("Retry")}
          </Button>
        </CardContent>
      </Card>
    );
  }

  if (!caseData && !caseId) {
    return (
      <Card id="finding-case">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <LayersIcon className="size-4 text-primary" /> {t("Finding case")}
          </CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <p className="text-muted-foreground text-sm">
            {t(
              "Group findings that share the same verified root cause. Grouping never modifies the original findings.",
            )}
          </p>
          {canMutate && taskId && findingId && !creating && (
            <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => void openCreate()}>
              <PlusIcon className="size-3.5" /> {t("Create finding case")}
            </Button>
          )}
          {canMutate && creating && (
            <div className="flex flex-col gap-3 rounded-lg border p-3">
              <div>
                <p className="font-medium text-sm">{t("Select findings to group")}</p>
                <p className="text-muted-foreground text-xs">{t("Select at least one other finding to group.")}</p>
              </div>
              <CandidatePicker
                candidates={availableCandidates}
                selected={selectedIds}
                loading={candidatesLoading}
                onToggle={toggleCandidate}
              />
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <label htmlFor="finding-case-new-title" className="text-xs font-medium text-muted-foreground">
                    {t("Title")}
                  </label>
                  <Input
                    id="finding-case-new-title"
                    value={newTitle}
                    onChange={(event) => setNewTitle(event.target.value)}
                    placeholder={t("Optional; derived from the first finding")}
                  />
                </div>
                <div className="grid gap-1.5">
                  <label htmlFor="finding-case-new-severity" className="text-xs font-medium text-muted-foreground">
                    {t("Severity")}
                  </label>
                  <NativeSelect
                    id="finding-case-new-severity"
                    value={newSeverity}
                    onChange={(event) => setNewSeverity(event.target.value as Severity)}
                  >
                    {SEVERITIES.map((item) => (
                      <NativeSelectOption key={item} value={item}>
                        {t(item[0].toUpperCase() + item.slice(1))}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </div>
              </div>
              <div className="grid gap-1.5">
                <label htmlFor="finding-case-new-summary" className="text-xs font-medium text-muted-foreground">
                  {t("Summary")}
                </label>
                <Input
                  id="finding-case-new-summary"
                  value={newSummary}
                  onChange={(event) => setNewSummary(event.target.value)}
                  placeholder={t("Optional shared root-cause summary")}
                />
              </div>
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  disabled={busy || selectedIds.length === 0}
                  onClick={() => void createCase()}
                >
                  {busy ? <Spinner data-icon="inline-start" /> : <CheckIcon className="size-3.5" />}
                  {t("Create finding case")}
                </Button>
                <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setCreating(false)}>
                  {t("Cancel")}
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    );
  }

  if (!caseData) return null;

  const canEditCase = canMutate && caseData.state === "active";
  const members = caseData.members ?? [];
  const reviews = caseData.reviews ?? [];
  const events = caseData.events ?? [];

  return (
    <Card id="finding-case">
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2 text-sm">
          <LayersIcon className="size-4 text-primary" /> {t("Finding case")}
          <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">#{caseData.id}</code>
          <Badge variant={caseData.state === "active" ? "secondary" : "outline"}>
            {caseData.state === "active" ? t("Active") : t("Dissolved")}
          </Badge>
          <Badge variant="outline">{t("Report version {version}", { version: caseData.report_version })}</Badge>
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        <div className="flex flex-col gap-3 rounded-lg border p-4">
          {editing ? (
            <div className="flex flex-col gap-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <label htmlFor="finding-case-title" className="text-xs font-medium text-muted-foreground">
                    {t("Title")}
                  </label>
                  <Input id="finding-case-title" value={title} onChange={(event) => setTitle(event.target.value)} />
                </div>
                <div className="grid gap-1.5">
                  <label htmlFor="finding-case-severity" className="text-xs font-medium text-muted-foreground">
                    {t("Severity")}
                  </label>
                  <NativeSelect
                    id="finding-case-severity"
                    value={severity}
                    onChange={(event) => setSeverity(event.target.value as Severity)}
                  >
                    {SEVERITIES.map((item) => (
                      <NativeSelectOption key={item} value={item}>
                        {t(item[0].toUpperCase() + item.slice(1))}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </div>
              </div>
              <div className="grid gap-1.5">
                <label htmlFor="finding-case-summary" className="text-xs font-medium text-muted-foreground">
                  {t("Summary")}
                </label>
                <Input id="finding-case-summary" value={summary} onChange={(event) => setSummary(event.target.value)} />
              </div>
              <div className="grid gap-1.5">
                <label htmlFor="finding-case-report" className="text-xs font-medium text-muted-foreground">
                  {t("Unified report")}
                </label>
                <Textarea
                  id="finding-case-report"
                  className="min-h-48 font-mono text-xs"
                  value={report}
                  onChange={(event) => setReport(event.target.value)}
                  placeholder={t("Write a unified Markdown report for this finding case")}
                />
              </div>
              <div className="flex items-center gap-2">
                <Button type="button" size="sm" disabled={busy} onClick={() => void saveReport()}>
                  {busy ? <Spinner data-icon="inline-start" /> : <CheckIcon className="size-3.5" />}
                  {t("Save unified report")}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    fillEditor(caseData);
                    setEditing(false);
                  }}
                >
                  {t("Cancel")}
                </Button>
              </div>
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="font-semibold text-base">{caseData.title || t("Untitled finding case")}</h3>
                    <StatusBadge domain="severity" value={asSeverity(caseData.severity, finding.severity)} dot />
                  </div>
                  <p className="mt-1 text-muted-foreground text-sm whitespace-pre-wrap">
                    {caseData.summary || t("(no digest)")}
                  </p>
                  <p className="mt-2 text-muted-foreground text-xs">
                    {t("Created by {actor}", { actor: caseData.created_by || "—" })}
                  </p>
                </div>
                {canEditCase && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      fillEditor(caseData);
                      setEditing(true);
                    }}
                  >
                    <PencilIcon className="size-3.5" /> {t("Edit unified report")}
                  </Button>
                )}
              </div>
              <div className="border-t pt-3">
                <div className="mb-2 text-muted-foreground text-xs font-medium">{t("Unified report")}</div>
                {caseData.report ? (
                  <Markdown text={caseData.report} />
                ) : (
                  <p className="text-muted-foreground text-sm">{t("No unified report yet.")}</p>
                )}
              </div>
            </>
          )}
        </div>

        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h4 className="font-medium text-sm">
              {t("Members")} <span className="text-muted-foreground">({members.length})</span>
            </h4>
            {canEditCase && !adding && (
              <Button type="button" variant="outline" size="sm" onClick={() => void openAdd()}>
                <PlusIcon className="size-3.5" /> {t("Add findings")}
              </Button>
            )}
          </div>
          {adding && (
            <div className="flex flex-col gap-3 rounded-lg border p-3">
              <CandidatePicker
                candidates={availableCandidates}
                selected={selectedIds}
                loading={candidatesLoading}
                onToggle={toggleCandidate}
              />
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  disabled={busy || selectedIds.length === 0}
                  onClick={() => void mergeFindings()}
                >
                  {busy ? <Spinner data-icon="inline-start" /> : <PlusIcon className="size-3.5" />}
                  {t("Add to case")}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    setAdding(false);
                    setSelectedIds([]);
                  }}
                >
                  {t("Cancel")}
                </Button>
              </div>
            </div>
          )}
          <div className="flex flex-col gap-2">
            {members.map((member) => {
              const activeAction = memberAction?.member.finding_id === member.finding_id ? memberAction : null;
              return (
                <div key={member.finding_id} className="rounded-lg border">
                  <div className="flex flex-wrap items-start gap-3 p-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <Link
                          href={`/function/findings/detail?id=${member.finding_id}`}
                          className="font-medium text-sm hover:underline"
                        >
                          {member.name || member.vulnclass || t("Uncategorized")}
                        </Link>
                        <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
                          #{member.finding_id}
                        </code>
                        <StatusBadge domain="severity" value={member.severity} dot />
                        <StatusBadge domain="finding" value={member.status} dot />
                      </div>
                      {member.summary && (
                        <p className="mt-1 text-muted-foreground text-xs whitespace-pre-wrap">{member.summary}</p>
                      )}
                      <p className="mt-1 text-muted-foreground text-xs">
                        {t("Added by {actor}", { actor: member.added_by || "—" })}
                      </p>
                    </div>
                    {canEditCase && (
                      <div className="flex shrink-0 items-center gap-1">
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          onClick={() => openMemberAction("review", member)}
                        >
                          <CheckIcon className="size-3.5" /> {t("Review")}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          onClick={() => openMemberAction("detach", member)}
                        >
                          <UnlinkIcon className="size-3.5" /> {t("Detach")}
                        </Button>
                      </div>
                    )}
                  </div>
                  {activeAction?.kind === "review" && (
                    <div className="flex flex-col gap-3 border-t bg-muted/30 p-3">
                      <div className="grid gap-3 sm:grid-cols-[12rem_minmax(0,1fr)]">
                        <div className="grid gap-1.5">
                          <label
                            htmlFor={`case-review-decision-${member.finding_id}`}
                            className="text-xs font-medium text-muted-foreground"
                          >
                            {t("Decision")}
                          </label>
                          <NativeSelect
                            id={`case-review-decision-${member.finding_id}`}
                            value={reviewDecision}
                            onChange={(event) => setReviewDecision(event.target.value as FindingCaseDecision)}
                          >
                            <NativeSelectOption value="merged">{t("Same root cause")}</NativeSelectOption>
                            <NativeSelectOption value="independent">{t("Independent")}</NativeSelectOption>
                          </NativeSelect>
                        </div>
                        <div className="grid gap-1.5">
                          <label
                            htmlFor={`case-review-reason-${member.finding_id}`}
                            className="text-xs font-medium text-muted-foreground"
                          >
                            {t("Reason")}
                          </label>
                          <Input
                            id={`case-review-reason-${member.finding_id}`}
                            value={reviewReason}
                            onChange={(event) => setReviewReason(event.target.value)}
                          />
                        </div>
                      </div>
                      <div className="grid gap-1.5">
                        <label
                          htmlFor={`case-review-evidence-${member.finding_id}`}
                          className="text-xs font-medium text-muted-foreground"
                        >
                          {t("Root cause evidence")}
                        </label>
                        <Textarea
                          id={`case-review-evidence-${member.finding_id}`}
                          className="min-h-20"
                          value={reviewEvidence}
                          onChange={(event) => setReviewEvidence(event.target.value)}
                          placeholder={t("Cite the observed shared root cause; needed when choosing Same root cause")}
                        />
                      </div>
                      <div className="flex items-center gap-2">
                        <Button type="button" size="sm" disabled={busy} onClick={() => void submitReview()}>
                          {busy ? <Spinner data-icon="inline-start" /> : <CheckIcon className="size-3.5" />}
                          {t("Record review")}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={busy}
                          onClick={() => setMemberAction(null)}
                        >
                          <XIcon className="size-3.5" /> {t("Cancel")}
                        </Button>
                      </div>
                    </div>
                  )}
                  {activeAction?.kind === "detach" && (
                    <div className="flex flex-col gap-2 border-t bg-muted/30 p-3">
                      <label
                        htmlFor={`case-detach-reason-${member.finding_id}`}
                        className="text-xs font-medium text-muted-foreground"
                      >
                        {t("Detach reason")}
                      </label>
                      <Input
                        id={`case-detach-reason-${member.finding_id}`}
                        value={detachReason}
                        onChange={(event) => setDetachReason(event.target.value)}
                        placeholder={t("Explain why this finding is not part of the same root cause")}
                      />
                      <div className="flex items-center gap-2">
                        <Button
                          type="button"
                          size="sm"
                          variant="destructive"
                          disabled={busy}
                          onClick={() => void submitDetach()}
                        >
                          {busy ? <Spinner data-icon="inline-start" /> : <UnlinkIcon className="size-3.5" />}
                          {t("Detach from case")}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={busy}
                          onClick={() => setMemberAction(null)}
                        >
                          {t("Cancel")}
                        </Button>
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>

        <div className="grid gap-4 border-t pt-4 lg:grid-cols-2">
          <div className="flex min-w-0 flex-col gap-2">
            <h4 className="font-medium text-sm">{t("Reviews")}</h4>
            {reviews.length === 0 ? (
              <p className="text-muted-foreground text-sm">{t("No reviews yet.")}</p>
            ) : (
              <div className="flex max-h-72 flex-col gap-2 overflow-y-auto pr-1">
                {reviews.map((review) => (
                  <div key={review.id} className="rounded-md border p-2.5 text-xs">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant={review.decision === "merged" ? "secondary" : "outline"}>
                        {review.decision === "merged" ? t("Same root cause") : t("Independent")}
                      </Badge>
                      <span className="font-medium">#{review.finding_id}</span>
                      <span className="text-muted-foreground">{review.reviewer || "—"}</span>
                      <span className="ml-auto text-muted-foreground">{fmtTime(review.created_at)}</span>
                    </div>
                    {review.reason && <p className="mt-1.5 whitespace-pre-wrap">{review.reason}</p>}
                    {review.root_cause_evidence && (
                      <p className="mt-1 whitespace-pre-wrap text-muted-foreground">
                        {t("Root cause evidence")}: {review.root_cause_evidence}
                      </p>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
          <div className="flex min-w-0 flex-col gap-2">
            <h4 className="flex items-center gap-1.5 font-medium text-sm">
              <HistoryIcon className="size-3.5 text-muted-foreground" /> {t("Events")}
            </h4>
            {events.length === 0 ? (
              <p className="text-muted-foreground text-sm">{t("No events yet.")}</p>
            ) : (
              <div className="flex max-h-72 flex-col gap-2 overflow-y-auto pr-1">
                {events.map((event) => {
                  const detail = eventSummary(event);
                  return (
                    <div key={event.id} className="rounded-md border p-2.5 text-xs">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <code className="rounded bg-muted px-1.5 py-0.5 font-mono">{event.event_type}</code>
                        <span className="text-muted-foreground">{event.actor || "—"}</span>
                        <span className="ml-auto text-muted-foreground">{fmtTime(event.created_at)}</span>
                      </div>
                      {detail && (
                        <p className="mt-1 break-words text-muted-foreground" title={detail}>
                          {detail}
                        </p>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
