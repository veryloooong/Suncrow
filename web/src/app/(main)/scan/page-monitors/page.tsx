"use client";

import * as React from "react";

import { EyeIcon, PencilIcon, PlayIcon, PlusIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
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
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { Company, PageMonitor } from "@/lib/types";

import { ScanResourcesTabs } from "../_components/scan-resources-tabs";

function fmtTime(v?: string) {
  if (!v) return "—";
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString();
}

function monitorState(m: PageMonitor) {
  if (m.last_error) return { label: t("Error"), variant: "destructive" as const };
  if (!m.last_hash) return { label: t("Never checked"), variant: "secondary" as const };
  if (m.previous_hash && m.previous_hash !== m.last_hash) {
    return { label: t("Changed"), variant: "default" as const };
  }
  return { label: t("OK"), variant: "outline" as const };
}

export default function PageMonitorsPage() {
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [monitors, setMonitors] = React.useState<PageMonitor[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [createOpen, setCreateOpen] = React.useState(false);
  const [companyID, setCompanyID] = React.useState("");
  const [urlInput, setURLInput] = React.useState("");
  const [intervalText, setIntervalText] = React.useState("60");
  const [enabled, setEnabled] = React.useState(true);
  const [saving, setSaving] = React.useState(false);
  const [editTarget, setEditTarget] = React.useState<PageMonitor | null>(null);
  const [editInterval, setEditInterval] = React.useState("60");
  const [editEnabled, setEditEnabled] = React.useState(true);
  const [deleteTarget, setDeleteTarget] = React.useState<PageMonitor | null>(null);
  const [detail, setDetail] = React.useState<PageMonitor | null>(null);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const [cs, ms] = await Promise.all([api.companies(), api.pageMonitors()]);
      setCompanies(cs ?? []);
      setMonitors(ms.monitors ?? []);
      if (!companyID && cs?.length) setCompanyID(String(cs[0].id));
    } catch (err) {
      toast.error(t("Failed to load page monitors: {error}", { error: (err as Error).message }));
    } finally {
      setLoading(false);
    }
  }, [companyID]);

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    const timer = setInterval(() => void load(), 15000);
    return () => clearInterval(timer);
  }, [load]);

  const create = async () => {
    if (!companyID || !urlInput.trim()) {
      toast.error(t("Company and URL are required"));
      return;
    }
    setSaving(true);
    try {
      await api.pageCreateMonitor({
        company_id: Number(companyID),
        url: urlInput.trim(),
        interval_minutes: Number(intervalText) || 60,
        enabled,
      });
      toast.success(t("Page monitor created"));
      setCreateOpen(false);
      setURLInput("");
      await load();
    } catch (err) {
      toast.error(t("Failed to create page monitor: {error}", { error: (err as Error).message }));
    } finally {
      setSaving(false);
    }
  };

  const openEdit = (m: PageMonitor) => {
    setEditTarget(m);
    setEditInterval(String(m.interval_minutes));
    setEditEnabled(m.enabled);
  };

  const saveEdit = async () => {
    if (!editTarget) return;
    setSaving(true);
    try {
      await api.pageUpdateMonitor(editTarget.id, {
        interval_minutes: Number(editInterval) || 60,
        enabled: editEnabled,
      });
      toast.success(t("Page monitor updated"));
      setEditTarget(null);
      await load();
    } catch (err) {
      toast.error(t("Failed to update page monitor: {error}", { error: (err as Error).message }));
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!deleteTarget) return;
    try {
      await api.pageDeleteMonitor(deleteTarget.id);
      toast.success(t("Page monitor deleted"));
      setDeleteTarget(null);
      await load();
    } catch (err) {
      toast.error(t("Failed to delete page monitor: {error}", { error: (err as Error).message }));
    }
  };

  const checkNow = async (m: PageMonitor) => {
    try {
      await api.pageCheckMonitor(m.id);
      toast.success(t("Check queued"));
    } catch (err) {
      toast.error(t("Failed to queue check: {error}", { error: (err as Error).message }));
    }
  };

  const openDetail = async (m: PageMonitor) => {
    try {
      const r = await api.pageMonitor(m.id);
      setDetail(r.monitor);
    } catch (err) {
      toast.error(t("Failed to load snapshot: {error}", { error: (err as Error).message }));
    }
  };

  const companyName = (id: number) => companies.find((c) => c.id === id)?.name ?? `#${id}`;

  return (
    <div className="flex h-full min-h-0 flex-col gap-4">
      <PageHeader
        title={t("Page monitors")}
        description={t(
          "Track visible page text over time. Only URLs inside the company's scope rules are fetched; the latest and previous snapshots are kept for diff review.",
        )}
        tabs={<ScanResourcesTabs active="page-monitors" />}
        actions={
          <div className="flex items-center gap-2">
            <RefreshButton onClick={() => void load()} />
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <PlusIcon className="size-4" />
              {t("New monitor")}
            </Button>
          </div>
        }
      />

      <Card className="min-h-0 flex-1 overflow-hidden">
        <CardContent className="flex h-full min-h-0 flex-col gap-3 p-4">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Badge variant="secondary" className="h-6 px-2 tabular-nums">
              {monitors.length} {t("monitors")}
            </Badge>
            <span>{t("Content is normalized text; scripts, styles and tags are stripped.")}</span>
          </div>
          <div className="min-h-0 flex-1 overflow-auto rounded-lg border">
            <Table>
              <TableHeader className="sticky top-0 z-10 bg-background">
                <TableRow>
                  <TableHead className="w-28">{t("State")}</TableHead>
                  <TableHead>{t("URL")}</TableHead>
                  <TableHead className="w-40">{t("Company")}</TableHead>
                  <TableHead className="w-28">{t("Interval")}</TableHead>
                  <TableHead className="w-44">{t("Last check")}</TableHead>
                  <TableHead className="w-32 text-right">{t("Actions")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {monitors.map((m) => {
                  const state = monitorState(m);
                  return (
                    <TableRow key={m.id}>
                      <TableCell>
                        <Badge variant={state.variant}>{state.label}</Badge>
                      </TableCell>
                      <TableCell className="max-w-[420px]">
                        <div className="truncate font-mono text-xs" title={m.url}>
                          {m.url}
                        </div>
                        {m.last_error ? (
                          <div className="truncate text-[10px] text-destructive" title={m.last_error}>
                            {m.last_error}
                          </div>
                        ) : null}
                      </TableCell>
                      <TableCell className="truncate text-xs">{companyName(m.company_id)}</TableCell>
                      <TableCell className="text-xs tabular-nums">
                        {m.interval_minutes} {t("min")}
                      </TableCell>
                      <TableCell className="text-xs">{fmtTime(m.last_checked_at)}</TableCell>
                      <TableCell className="text-right">
                        <div className="flex justify-end gap-1">
                          <Button variant="ghost" size="icon" className="size-7" onClick={() => void checkNow(m)}>
                            <PlayIcon className="size-3.5" />
                          </Button>
                          <Button variant="ghost" size="icon" className="size-7" onClick={() => void openDetail(m)}>
                            <EyeIcon className="size-3.5" />
                          </Button>
                          <Button variant="ghost" size="icon" className="size-7" onClick={() => openEdit(m)}>
                            <PencilIcon className="size-3.5" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            className="size-7 text-destructive"
                            onClick={() => setDeleteTarget(m)}
                          >
                            <Trash2Icon className="size-3.5" />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })}
                {!loading && monitors.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="h-40 text-center text-muted-foreground">
                      {t("No page monitors yet.")}
                    </TableCell>
                  </TableRow>
                ) : null}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("New page monitor")}</DialogTitle>
            <DialogDescription>
              {t("The URL host must match a domain, IP or CIDR rule in the company scope.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="grid gap-2">
              <Label>{t("Company")}</Label>
              <NativeSelect className="w-full" value={companyID} onChange={(e) => setCompanyID(e.target.value)}>
                <NativeSelectOption value="">{t("Select a company")}</NativeSelectOption>
                {companies.map((c) => (
                  <NativeSelectOption key={c.id} value={c.id}>
                    {c.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="pm-url">{t("URL")}</Label>
              <Input
                id="pm-url"
                value={urlInput}
                onChange={(e) => setURLInput(e.target.value)}
                placeholder="https://app.example.com/login"
                className="font-mono text-xs"
              />
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="pm-interval">{t("Interval (minutes)")}</Label>
                <Input
                  id="pm-interval"
                  type="number"
                  min={5}
                  max={10080}
                  value={intervalText}
                  onChange={(e) => setIntervalText(e.target.value)}
                />
              </div>
              <label htmlFor="pm-enabled" className="flex items-center gap-2 pt-6 text-sm">
                <Checkbox id="pm-enabled" checked={enabled} onCheckedChange={(v) => setEnabled(v === true)} />
                {t("Enabled")}
              </label>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)} disabled={saving}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void create()} disabled={saving}>
              {saving ? t("Saving…") : t("Create")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!editTarget} onOpenChange={(v) => !v && setEditTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("Edit page monitor")}</DialogTitle>
            <DialogDescription className="break-all font-mono text-xs">{editTarget?.url}</DialogDescription>
          </DialogHeader>
          <div className="grid gap-3">
            <div className="grid gap-2">
              <Label htmlFor="pm-edit-interval">{t("Interval (minutes)")}</Label>
              <Input
                id="pm-edit-interval"
                type="number"
                min={5}
                max={10080}
                value={editInterval}
                onChange={(e) => setEditInterval(e.target.value)}
              />
            </div>
            <label htmlFor="pm-edit-enabled" className="flex items-center gap-2 text-sm">
              <Checkbox
                id="pm-edit-enabled"
                checked={editEnabled}
                onCheckedChange={(v) => setEditEnabled(v === true)}
              />
              {t("Enabled")}
            </label>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setEditTarget(null)} disabled={saving}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void saveEdit()} disabled={saving}>
              {saving ? t("Saving…") : t("Save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!deleteTarget} onOpenChange={(v) => !v && setDeleteTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("Delete page monitor?")}</DialogTitle>
            <DialogDescription className="break-all">{deleteTarget?.url}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)}>
              {t("Cancel")}
            </Button>
            <Button variant="destructive" onClick={() => void remove()}>
              {t("Delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!detail} onOpenChange={(v) => !v && setDetail(null)}>
        <DialogContent className="flex max-h-[90dvh] flex-col overflow-hidden sm:max-w-6xl">
          <DialogHeader>
            <DialogTitle className="break-all font-mono text-sm">{detail?.url}</DialogTitle>
            <DialogDescription>
              {t("Last checked")}: {fmtTime(detail?.last_checked_at)} · {t("Last changed")}:{" "}
              {fmtTime(detail?.last_changed_at)}
            </DialogDescription>
          </DialogHeader>
          <div className="grid min-h-0 flex-1 gap-3 overflow-hidden md:grid-cols-2">
            <div className="flex min-h-0 flex-col gap-1">
              <Label className="text-xs">{t("Previous snapshot")}</Label>
              <pre className="min-h-0 flex-1 overflow-auto rounded-lg border bg-muted/30 p-3 text-[11px] whitespace-pre-wrap">
                {detail?.previous_content || t("No previous snapshot.")}
              </pre>
            </div>
            <div className="flex min-h-0 flex-col gap-1">
              <Label className="text-xs">{t("Current snapshot")}</Label>
              <pre className="min-h-0 flex-1 overflow-auto rounded-lg border bg-muted/30 p-3 text-[11px] whitespace-pre-wrap">
                {detail?.last_content || t("No snapshot yet.")}
              </pre>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDetail(null)}>
              {t("Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
