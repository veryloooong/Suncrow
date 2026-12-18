"use client";

import * as React from "react";

import { DownloadIcon, FileSearchIcon, Link2Icon, RefreshCwIcon } from "lucide-react";
import { toast } from "sonner";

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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { PostexArtifact, PostexSession } from "@/lib/types";

function humanSize(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / 1024 / 1024).toFixed(1)} MiB`;
}

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export function AccessEvidencePanel({ session, refreshKey }: { session: PostexSession; refreshKey?: number }) {
  const [artifacts, setArtifacts] = React.useState<PostexArtifact[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [linking, setLinking] = React.useState<PostexArtifact | null>(null);
  const [findingId, setFindingId] = React.useState("");
  const [role, setRole] = React.useState("supporting");
  const [note, setNote] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const resp = await api.accessSessionArtifacts(session.id, 200);
      setArtifacts(resp.artifacts);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, [session.id]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: refreshKey explicitly triggers an evidence reload.
  React.useEffect(() => {
    void load();
  }, [load, refreshKey]);

  const download = async (artifact: PostexArtifact) => {
    try {
      const blob = await api.accessArtifactBlob(artifact.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = artifact.filename || `artifact-${artifact.id}.bin`;
      a.rel = "noopener";
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const link = async () => {
    if (!linking?.action_id) return;
    const id = Number(findingId);
    if (!Number.isSafeInteger(id) || id <= 0) {
      toast.error(t("Enter a valid finding id."));
      return;
    }
    setBusy(true);
    try {
      await api.linkAccessActionFinding(linking.action_id, {
        finding_id: id,
        role,
        note: note.trim(),
      });
      toast.success(t("Artifact action linked to the finding."));
      setLinking(null);
      setFindingId("");
      setNote("");
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between">
        <p className="text-muted-foreground text-xs">
          {t("Artifacts are hash-addressed evidence; downloads are audited by the server.")}
        </p>
        <Button size="sm" variant="ghost" onClick={() => void load()} disabled={loading}>
          <RefreshCwIcon className="size-4" />
          {t("Refresh")}
        </Button>
      </div>

      {loading ? (
        <div className="rounded-md border p-6 text-center text-muted-foreground text-sm">{t("Loading…")}</div>
      ) : artifacts.length === 0 ? (
        <Empty className="min-h-40">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <FileSearchIcon />
            </EmptyMedia>
            <EmptyTitle>{t("No evidence yet")}</EmptyTitle>
            <EmptyDescription>
              {t("Read, download, upload and truncated command output appear here with SHA-256.")}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <div className="divide-y divide-border/60 rounded-md border">
          {artifacts.map((artifact) => (
            <div key={artifact.id} className="flex flex-col gap-1.5 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium text-sm">{artifact.filename || `artifact-${artifact.id}`}</span>
                <span className="rounded border bg-muted/40 px-1.5 py-0.5 text-[10px] uppercase tracking-wide text-muted-foreground">
                  {artifact.kind}
                </span>
                <span className="text-muted-foreground text-xs">{humanSize(artifact.size_bytes)}</span>
                {artifact.action_id && (
                  <span className="flex items-center gap-1 font-mono text-muted-foreground text-[11px]">
                    action #{artifact.action_id}
                  </span>
                )}
                <span className="ml-auto text-muted-foreground text-[11px]">{formatTime(artifact.created_at)}</span>
              </div>
              <p className="truncate font-mono text-[11px] text-muted-foreground">{artifact.sha256}</p>
              <div className="flex flex-wrap gap-1.5">
                <Button size="sm" variant="outline" onClick={() => void download(artifact)}>
                  <DownloadIcon className="size-4" />
                  {t("Download")}
                </Button>
                {artifact.action_id && (
                  <Button size="sm" variant="ghost" onClick={() => setLinking(artifact)}>
                    <Link2Icon className="size-4" />
                    {t("Add to finding")}
                  </Button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      <Dialog open={Boolean(linking)} onOpenChange={(open) => !open && setLinking(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("Link evidence to a finding")}</DialogTitle>
            <DialogDescription>
              {t("Only metadata is linked; the output body is not copied into the finding.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-2">
            <div className="grid gap-1.5">
              <Label>{t("Finding id")}</Label>
              <Input value={findingId} onChange={(e) => setFindingId(e.target.value)} inputMode="numeric" />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("Role")}</Label>
              <Select value={role} onValueChange={setRole}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="primary">{t("Primary")}</SelectItem>
                  <SelectItem value="supporting">{t("Supporting")}</SelectItem>
                  <SelectItem value="counter">{t("Counter")}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label>{t("Note")}</Label>
              <Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={2} />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setLinking(null)} disabled={busy}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void link()} disabled={busy || !findingId.trim()}>
              {busy ? t("Linking…") : t("Link")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
