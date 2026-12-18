"use client";

import * as React from "react";

import {
  ArrowUpIcon,
  DownloadIcon,
  FileIcon,
  FolderIcon,
  ListIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
  UploadIcon,
} from "lucide-react";
import { toast } from "sonner";

import { AccessActionStatusBadge, AccessRiskBadge, riskNeedsApproval } from "@/components/access/access-badges";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { type ApiError, api } from "@/lib/api";
import { stripTerminalControls } from "@/lib/terminal";
import type { AccessActionAccepted, PostexAction, PostexSession, Task } from "@/lib/types";

export type FileCapability =
  | "file_list"
  | "file_read"
  | "file_write"
  | "file_delete"
  | "file_mkdir"
  | "file_rename"
  | "upload"
  | "download";

const WEBSHELL_CAPS: FileCapability[] = [
  "file_list",
  "file_read",
  "file_write",
  "file_delete",
  "file_mkdir",
  "file_rename",
  "upload",
  "download",
];

const C2_CAPS: FileCapability[] = ["file_list", "upload", "download"];

function newIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return crypto.randomUUID();
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

function humanSize(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / 1024 / 1024).toFixed(1)} MiB`;
}

type Entry = { name: string; directory: boolean; size?: number };

function parseListing(raw: string): Entry[] {
  const out: Entry[] = [];
  for (const line of raw.split(/\r?\n/)) {
    const posix = /^([bcdlps-][rwxStTs-]{9})\s+\d+\s+\S+\s+\S+\s+(\d+)\s+\S+\s+\S+\s+\S+\s+(.+)$/.exec(line);
    if (posix) {
      const name = posix[3].replace(/ -> .*$/, "").trim();
      if (name && name !== "." && name !== "..") {
        out.push({ name, directory: posix[1].startsWith("d"), size: Number(posix[2]) });
      }
      continue;
    }
    const win = /^(\d{2,4}[-/]\d{2}[-/]\d{2})\s+\d{2}:\d{2}\s+(<DIR>|\d+)\s+(.+)$/.exec(line);
    if (win) {
      out.push({
        name: win[3].trim(),
        directory: win[2].toUpperCase() === "<DIR>",
        size: win[2].toUpperCase() === "<DIR>" ? undefined : Number(win[2]),
      });
    }
  }
  return out;
}

function joinPath(base: string, name: string): string {
  if (base.endsWith("/") || base.endsWith("\\")) return `${base}${name}`;
  return `${base.includes("\\") ? "\\" : "/"}${name}`;
}

function parentPath(path: string): string {
  const clean = path.replace(/[\\/]+$/, "");
  const idx = Math.max(clean.lastIndexOf("/"), clean.lastIndexOf("\\"));
  if (idx <= 0) return ".";
  return clean.slice(0, idx);
}

export function AccessFileBrowser({
  session,
  tasks,
  kind = "webshell",
  onChanged,
}: {
  session: PostexSession;
  tasks: Task[];
  kind?: "webshell" | "c2";
  onChanged?: () => void;
}) {
  const capabilities = kind === "c2" ? C2_CAPS : WEBSHELL_CAPS;
  const [taskId, setTaskId] = React.useState("");
  const [path, setPath] = React.useState(".");
  const [newPath, setNewPath] = React.useState("");
  const [writeText, setWriteText] = React.useState("");
  const [upload, setUpload] = React.useState<File | null>(null);
  const [busy, setBusy] = React.useState<string>("");
  const [active, setActive] = React.useState<PostexAction | null>(null);
  const [listing, setListing] = React.useState<Entry[]>([]);
  const [output, setOutput] = React.useState("");
  const [error, setError] = React.useState("");
  const [deleteOpen, setDeleteOpen] = React.useState(false);
  const [deleteReason, setDeleteReason] = React.useState("");
  const fileInput = React.useRef<HTMLInputElement | null>(null);

  const parsedTaskID = Number(taskId);

  const wait = React.useCallback(
    async (id: number) => {
      for (let i = 0; i < 60; i += 1) {
        await new Promise((resolve) => setTimeout(resolve, 1500));
        try {
          const next = await api.accessAction(id);
          setActive(next);
          if (["success", "succeeded", "failed", "denied", "cancelled", "unknown", "timeout"].includes(next.status)) {
            onChanged?.();
            return next;
          }
          if (next.status === "awaiting_approval") return next;
        } catch {
          // transient; keep polling
        }
      }
      return null;
    },
    [onChanged],
  );

  const submit = async (
    label: string,
    input: { action: FileCapability; path: string; new_path?: string; artifact_id?: number; reason?: string },
  ) => {
    if (parsedTaskID <= 0) {
      setError(t("Select a task first."));
      return null;
    }
    if (!input.path.trim()) {
      setError(t("A path is required."));
      return null;
    }
    setBusy(label);
    setError("");
    setOutput("");
    setListing([]);
    try {
      const accepted = await api.executeAccessAction(
        session.id,
        { ...input, task_id: parsedTaskID },
        newIdempotencyKey(),
      );
      setActive({ id: accepted.action_id, status: accepted.status } as PostexAction);
      if (accepted.status === "awaiting_approval") {
        toast.success(t("Action submitted for approval."));
        return accepted;
      }
      const done = await wait(accepted.action_id);
      if (!done) return accepted;
      if (done.status === "success" || done.status === "succeeded") {
        const text = stripTerminalControls(done.output_preview ?? "");
        setOutput(text);
        if (input.action === "file_list") setListing(parseListing(text));
        if (input.action === "file_read") setOutput(text);
        toast.success(t("Action completed."));
      } else if (done.status === "awaiting_approval") {
        toast.success(t("Action submitted for approval."));
      } else {
        setError(done.error || t("Action did not complete."));
      }
      return accepted;
    } catch (err) {
      const detail = (err as ApiError).details as { status?: string } | undefined;
      if (detail?.status === "target_approval_pending") {
        setError(t("Finish the target approval first, then retry."));
      } else {
        setError((err as Error).message);
      }
      return null;
    } finally {
      setBusy("");
    }
  };

  const uploadFile = async () => {
    if (!upload) return;
    if (parsedTaskID <= 0) {
      setError(t("Select a task first."));
      return;
    }
    setBusy("upload");
    setError("");
    try {
      const artifact = await api.uploadAccessArtifact(session.id, upload, "upload");
      await submit("upload-action", {
        action: "upload",
        path: path.trim(),
        artifact_id: artifact.id,
      });
      setUpload(null);
      if (fileInput.current) fileInput.current.value = "";
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy("");
    }
  };

  const writeFile = async () => {
    if (!writeText) {
      setError(t("Enter the content to write."));
      return;
    }
    setBusy("write");
    setError("");
    try {
      const file = new File([writeText], path.split(/[\\/]/).pop() || "write.txt", {
        type: "text/plain",
      });
      const artifact = await api.uploadAccessArtifact(session.id, file, "upload");
      await submit("write-action", { action: "file_write", path: path.trim(), artifact_id: artifact.id });
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy("");
    }
  };

  const remove = async () => {
    if (!deleteReason.trim()) {
      toast.error(t("A reason is required for deletion."));
      return;
    }
    setDeleteOpen(false);
    await submit("delete", { action: "file_delete", path: path.trim(), reason: deleteReason.trim() });
  };

  const can = (cap: FileCapability) => capabilities.includes(cap);

  return (
    <div className="flex flex-col gap-3">
      <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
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
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="access-file-path">{t("Path")}</Label>
          <div className="flex gap-1.5">
            <Input
              id="access-file-path"
              value={path}
              onChange={(e) => setPath(e.target.value)}
              className="font-mono text-xs"
              placeholder="/var/www/html"
            />
            <Button
              variant="outline"
              size="icon"
              aria-label={t("Parent directory")}
              onClick={() => setPath(parentPath(path))}
              disabled={!can("file_list")}
            >
              <ArrowUpIcon className="size-4" />
            </Button>
            <Button
              variant="outline"
              size="icon"
              aria-label={t("List directory")}
              onClick={() => void submit("list", { action: "file_list", path: path.trim() || "." })}
              disabled={!can("file_list") || Boolean(busy)}
            >
              <ListIcon className="size-4" />
            </Button>
          </div>
        </div>
      </div>

      <div className="flex flex-wrap gap-1.5">
        {can("file_read") && (
          <Button
            size="sm"
            variant="outline"
            disabled={Boolean(busy)}
            onClick={() => void submit("read", { action: "file_read", path })}
          >
            <FileIcon className="size-4" />
            {t("Read")}
          </Button>
        )}
        {can("download") && (
          <Button
            size="sm"
            variant="outline"
            disabled={Boolean(busy)}
            onClick={() => void submit("download", { action: "download", path })}
          >
            <DownloadIcon className="size-4" />
            {t("Download")}
          </Button>
        )}
        {can("upload") && (
          <>
            <input
              ref={fileInput}
              type="file"
              className="hidden"
              onChange={(e) => setUpload(e.target.files?.[0] ?? null)}
            />
            <Button size="sm" variant="outline" disabled={Boolean(busy)} onClick={() => fileInput.current?.click()}>
              <UploadIcon className="size-4" />
              {upload ? upload.name : t("Choose upload")}
            </Button>
            <Button size="sm" variant="outline" disabled={!upload || Boolean(busy)} onClick={() => void uploadFile()}>
              {busy === "upload" ? t("Uploading…") : t("Upload to path")}
            </Button>
          </>
        )}
        {can("file_mkdir") && (
          <Button
            size="sm"
            variant="outline"
            disabled={Boolean(busy)}
            onClick={() => void submit("mkdir", { action: "file_mkdir", path })}
          >
            <PlusIcon className="size-4" />
            {t("New directory")}
          </Button>
        )}
        {can("file_delete") && (
          <Button
            size="sm"
            variant="outline"
            className="text-destructive"
            disabled={Boolean(busy)}
            onClick={() => setDeleteOpen(true)}
          >
            <Trash2Icon className="size-4" />
            {t("Delete")}
          </Button>
        )}
        <Button
          size="sm"
          variant="ghost"
          disabled={Boolean(busy)}
          onClick={() => void submit("list", { action: "file_list", path: path.trim() || "." })}
        >
          <RefreshCwIcon className="size-4" />
          {t("Refresh")}
        </Button>
      </div>

      {can("file_write") && (
        <Card>
          <CardContent className="grid gap-2 p-3">
            <div className="flex items-center justify-between">
              <Label htmlFor="access-write-text">{t("Write file content")}</Label>
              <Button
                size="sm"
                variant="outline"
                disabled={Boolean(busy) || !writeText}
                onClick={() => void writeFile()}
              >
                <PencilIcon className="size-4" />
                {busy === "write" ? t("Writing…") : t("Write to path")}
              </Button>
            </div>
            <Textarea
              id="access-write-text"
              value={writeText}
              onChange={(e) => setWriteText(e.target.value)}
              rows={4}
              className="font-mono text-xs"
              placeholder={t("The content is uploaded as an artifact, then written after approval.")}
            />
          </CardContent>
        </Card>
      )}

      {can("file_rename") && (
        <div className="flex flex-wrap items-end gap-2">
          <div className="grid min-w-[240px] flex-1 gap-1.5">
            <Label htmlFor="access-new-path">{t("New path")}</Label>
            <Input
              id="access-new-path"
              value={newPath}
              onChange={(e) => setNewPath(e.target.value)}
              className="font-mono text-xs"
            />
          </div>
          <Button
            size="sm"
            variant="outline"
            disabled={Boolean(busy) || !newPath.trim()}
            onClick={() => void submit("rename", { action: "file_rename", path, new_path: newPath })}
          >
            {t("Rename")}
          </Button>
        </div>
      )}

      {active && (
        <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/20 p-2">
          <AccessRiskBadge tier={active.risk_tier} />
          <AccessActionStatusBadge status={active.status} />
          <span className="font-mono text-muted-foreground text-xs">#{active.id}</span>
          {riskNeedsApproval(active.risk_tier) && active.status === "awaiting_approval" && (
            <span className="text-amber-600 text-xs dark:text-amber-400">
              {t("Waiting for approval; this panel updates through Access events.")}
            </span>
          )}
        </div>
      )}

      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {listing.length > 0 && (
        <div className="overflow-hidden rounded-md border">
          <div className="grid grid-cols-[minmax(0,1fr)_90px] gap-2 border-b bg-muted/30 px-3 py-1.5 font-medium text-[11px] text-muted-foreground">
            <span>{t("Name")}</span>
            <span className="text-right">{t("Size")}</span>
          </div>
          {listing.map((entry) => (
            <button
              key={entry.name}
              type="button"
              onClick={() => {
                const next = joinPath(path, entry.name);
                setPath(next);
                if (entry.directory && can("file_list")) void submit("list", { action: "file_list", path: next });
              }}
              className="grid w-full grid-cols-[minmax(0,1fr)_90px] items-center gap-2 border-b px-3 py-1.5 text-left text-xs last:border-0 hover:bg-muted/40"
            >
              <span className="flex min-w-0 items-center gap-2">
                {entry.directory ? (
                  <FolderIcon className="size-3.5 text-amber-500" />
                ) : (
                  <FileIcon className="size-3.5 text-muted-foreground" />
                )}
                <span className="truncate font-mono">{entry.name}</span>
              </span>
              <span className="text-right text-muted-foreground tabular-nums">
                {entry.directory ? "—" : humanSize(entry.size ?? 0)}
              </span>
            </button>
          ))}
        </div>
      )}

      {output && listing.length === 0 && (
        <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-black/20 p-3 font-mono text-[11px]">
          {output}
        </pre>
      )}

      <p className="text-muted-foreground text-[11px]">
        {t(
          "File listing is parsed for convenience; the raw output remains the evidence and is never rendered as HTML.",
        )}
      </p>

      <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Delete this path?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("L5 deletion requires another approver with ApprovePolicy. This cannot be undone.")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <div className="grid gap-1.5">
            <Label>{t("Reason")}</Label>
            <Textarea value={deleteReason} onChange={(e) => setDeleteReason(e.target.value)} rows={2} />
          </div>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void remove()} disabled={!deleteReason.trim()}>
              {t("Delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
