"use client";

import * as React from "react";

import {
  CircleCheckIcon,
  Clock3Icon,
  HistoryIcon,
  PencilIcon,
  PlusIcon,
  SendIcon,
  Trash2Icon,
  WebhookIcon,
  XCircleIcon,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { intlLocale, locale } from "@/i18n";
import { apiFetch, errorMessage } from "@/lib/api-fetch";

import { ScanResourcesTabs } from "../_components/scan-resources-tabs";

type Company = { id: number; name: string };

type Hook = {
  id: number;
  name: string;
  enabled: boolean;
  url: string;
  has_secret: boolean;
  has_headers: boolean;
  asset_types: string[];
  company_ids: number[];
  timeout_ms: number;
  max_attempts: number;
  created_by?: string;
  created_at: string;
  updated_at: string;
  last_success_at?: string;
  last_error?: string;
  last_error_at?: string;
  pending: number;
  delivered: number;
  failed: number;
};

type Delivery = {
  id: number;
  event_id: number;
  hook_id: number;
  state: "pending" | "sending" | "delivered" | "failed";
  attempts: number;
  next_attempt_at: string;
  last_error?: string;
  response_status?: number;
  delivered_at?: string;
  created_at: string;
  asset_type: string;
  asset_key: string;
};

const ASSET_TYPES = ["root_domain", "subdomain", "ip", "app", "service", "endpoint"] as const;

const ASSET_LABELS: Record<string, [string, string]> = {
  root_domain: ["根域名", "Root domains"],
  subdomain: ["子域名", "Subdomains"],
  ip: ["IP", "IPs"],
  app: ["应用", "Apps"],
  service: ["服务", "Services"],
  endpoint: ["端点", "Endpoints"],
};

function tx(zh: string, en: string) {
  return locale === "zh-CN" ? zh : en;
}

function fmtTime(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString(intlLocale);
}

function assetTypeLabel(value: string) {
  const pair = ASSET_LABELS[value];
  return pair ? tx(pair[0], pair[1]) : value;
}

function stateMeta(state: Delivery["state"]) {
  switch (state) {
    case "delivered":
      return {
        label: tx("已送达", "Delivered"),
        className: "border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
      };
    case "failed":
      return {
        label: tx("失败", "Failed"),
        className: "border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-400",
      };
    case "sending":
      return {
        label: tx("发送中", "Sending"),
        className: "border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-400",
      };
    default:
      return {
        label: tx("等待中", "Pending"),
        className: "border-amber-500/25 bg-amber-500/10 text-amber-700 dark:text-amber-400",
      };
  }
}

type FormState = {
  name: string;
  url: string;
  secret: string;
  secretTouched: boolean;
  headers: string;
  headersTouched: boolean;
  enabled: boolean;
  assetTypes: string[];
  companyIDs: number[];
  timeoutMS: string;
  maxAttempts: string;
};

const emptyForm: FormState = {
  name: "",
  url: "",
  secret: "",
  secretTouched: false,
  headers: "",
  headersTouched: false,
  enabled: true,
  assetTypes: [],
  companyIDs: [],
  timeoutMS: "10000",
  maxAttempts: "5",
};

export default function AssetIngestHooksPage() {
  const [hooks, setHooks] = React.useState<Hook[]>([]);
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [saving, setSaving] = React.useState(false);
  const [testing, setTesting] = React.useState<number | null>(null);
  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<Hook | null>(null);
  const [form, setForm] = React.useState<FormState>(emptyForm);
  const [deleteTarget, setDeleteTarget] = React.useState<Hook | null>(null);
  const [logTarget, setLogTarget] = React.useState<Hook | null>(null);
  const [deliveries, setDeliveries] = React.useState<Delivery[]>([]);
  const [deliveriesLoading, setDeliveriesLoading] = React.useState(false);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const [hookRes, companyRes] = await Promise.all([apiFetch("/scan/ingest-hooks"), apiFetch("/companies")]);
      if (!hookRes.ok) {
        throw new Error(await errorMessage(hookRes, tx("加载资产钩子失败", "Failed to load asset ingest hooks")));
      }
      if (!companyRes.ok) {
        throw new Error(await errorMessage(companyRes, tx("加载企业失败", "Failed to load companies")));
      }
      const hookPayload = (await hookRes.json()) as { hooks?: Hook[] };
      const companyPayload = (await companyRes.json()) as Company[];
      setHooks(hookPayload.hooks ?? []);
      setCompanies(Array.isArray(companyPayload) ? companyPayload : []);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setForm(emptyForm);
    setDialogOpen(true);
  };

  const openEdit = (hook: Hook) => {
    setEditing(hook);
    setForm({
      name: hook.name,
      url: hook.url,
      secret: "",
      secretTouched: false,
      headers: "",
      headersTouched: false,
      enabled: hook.enabled,
      assetTypes: [...hook.asset_types],
      companyIDs: [...hook.company_ids],
      timeoutMS: String(hook.timeout_ms),
      maxAttempts: String(hook.max_attempts),
    });
    setDialogOpen(true);
  };

  const toggleAssetType = (value: string, checked: boolean) => {
    setForm((current) => ({
      ...current,
      assetTypes: checked
        ? Array.from(new Set([...current.assetTypes, value]))
        : current.assetTypes.filter((item) => item !== value),
    }));
  };

  const toggleCompany = (id: number, checked: boolean) => {
    setForm((current) => ({
      ...current,
      companyIDs: checked
        ? Array.from(new Set([...current.companyIDs, id]))
        : current.companyIDs.filter((item) => item !== id),
    }));
  };

  const save = async () => {
    let headers: Record<string, string> | undefined;
    if (form.headersTouched) {
      const raw = form.headers.trim();
      if (raw) {
        try {
          const parsed = JSON.parse(raw) as unknown;
          if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
            throw new Error("not an object");
          }
          headers = {};
          for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
            if (typeof value !== "string") {
              throw new Error("header values must be strings");
            }
            headers[key] = value;
          }
        } catch {
          toast.error(
            tx("请求头必须是一个 JSON 对象，且值都是字符串", "Headers must be a JSON object with string values"),
          );
          return;
        }
      } else {
        headers = {};
      }
    }
    setSaving(true);
    try {
      const payload: Record<string, unknown> = {
        name: form.name.trim(),
        url: form.url.trim(),
        enabled: form.enabled,
        asset_types: form.assetTypes,
        company_ids: form.companyIDs,
        timeout_ms: Number(form.timeoutMS) || 10000,
        max_attempts: Number(form.maxAttempts) || 5,
      };
      if (!editing || form.secretTouched) {
        payload.secret = form.secret;
      }
      if (headers !== undefined) {
        payload.headers = headers;
      }
      const res = await apiFetch(editing ? `/scan/ingest-hooks/${editing.id}` : "/scan/ingest-hooks", {
        method: editing ? "PATCH" : "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("保存资产钩子失败", "Failed to save asset ingest hook")));
      }
      toast.success(
        editing ? tx("资产钩子已更新", "Asset ingest hook updated") : tx("资产钩子已创建", "Asset ingest hook created"),
      );
      setDialogOpen(false);
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const toggleEnabled = async (hook: Hook, enabled: boolean) => {
    try {
      const res = await apiFetch(`/scan/ingest-hooks/${hook.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("更新状态失败", "Failed to update hook")));
      }
      setHooks((current) => current.map((item) => (item.id === hook.id ? { ...item, enabled } : item)));
    } catch (err) {
      toast.error((err as Error).message);
      await load();
    }
  };

  const testHook = async (hook: Hook) => {
    setTesting(hook.id);
    try {
      const res = await apiFetch(`/scan/ingest-hooks/${hook.id}/test`, { method: "POST" });
      const payload = (await res.json().catch(() => ({}))) as { status?: number; error?: string; ok?: boolean };
      if (!res.ok || payload.ok === false) {
        throw new Error(payload.error || tx("测试失败", "Test failed"));
      }
      toast.success(
        tx(`测试请求已送达（HTTP ${payload.status ?? 0}）`, `Test delivered (HTTP ${payload.status ?? 0})`),
      );
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setTesting(null);
    }
  };

  const removeHook = async () => {
    if (!deleteTarget) return;
    try {
      const res = await apiFetch(`/scan/ingest-hooks/${deleteTarget.id}`, { method: "DELETE" });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("删除失败", "Delete failed")));
      }
      toast.success(tx("资产钩子已删除", "Asset ingest hook deleted"));
      setDeleteTarget(null);
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const openDeliveries = async (hook: Hook) => {
    setLogTarget(hook);
    setDeliveries([]);
    setDeliveriesLoading(true);
    try {
      const res = await apiFetch(`/scan/ingest-hooks/${hook.id}/deliveries?limit=50`);
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("加载投递记录失败", "Failed to load deliveries")));
      }
      const payload = (await res.json()) as { deliveries?: Delivery[] };
      setDeliveries(payload.deliveries ?? []);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setDeliveriesLoading(false);
    }
  };

  const enabledCount = hooks.filter((hook) => hook.enabled).length;
  const pendingCount = hooks.reduce((sum, hook) => sum + hook.pending, 0);
  const failedCount = hooks.reduce((sum, hook) => sum + hook.failed, 0);
  const companyName = (id: number) => companies.find((company) => company.id === id)?.name ?? `#${id}`;

  return (
    <div className="flex h-full min-h-0 flex-col gap-4">
      <PageHeader
        title={tx("资产钩子", "Asset ingest hooks")}
        description={tx(
          "新资产入库后，异步推送到被动扫描器或采集服务；支持资产类型/企业过滤、HMAC 签名和失败重试。",
          "Push newly ingested assets to a passive scanner or collector asynchronously, with asset/company filters, HMAC signing and retries.",
        )}
        tabs={<ScanResourcesTabs active="ingest-hooks" />}
        actions={
          <div className="flex items-center gap-2">
            <RefreshButton onClick={() => void load()} />
            <Button size="sm" onClick={openCreate}>
              <PlusIcon className="size-4" />
              {tx("新建钩子", "New hook")}
            </Button>
          </div>
        }
      />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-primary/10 p-2 text-primary">
              <WebhookIcon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("钩子总数", "Hooks")}</div>
              <div className="text-2xl font-semibold tabular-nums">{hooks.length}</div>
            </div>
          </CardContent>
        </Card>
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-emerald-500/10 p-2 text-emerald-600 dark:text-emerald-400">
              <CircleCheckIcon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("已启用", "Enabled")}</div>
              <div className="text-2xl font-semibold tabular-nums">{enabledCount}</div>
            </div>
          </CardContent>
        </Card>
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-amber-500/10 p-2 text-amber-600 dark:text-amber-400">
              <Clock3Icon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("等待投递", "Pending")}</div>
              <div className="text-2xl font-semibold tabular-nums">{pendingCount}</div>
            </div>
          </CardContent>
        </Card>
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-rose-500/10 p-2 text-rose-600 dark:text-rose-400">
              <XCircleIcon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("失败", "Failed")}</div>
              <div className="text-2xl font-semibold tabular-nums">{failedCount}</div>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card className="min-h-0 flex-1 overflow-auto">
        <CardHeader className="gap-1 border-b px-4 py-3">
          <CardTitle className="text-sm">{tx("钩子清单", "Hook inventory")}</CardTitle>
          <CardDescription className="text-xs">
            {tx(
              "未选择资产类型或企业表示全部。投递失败会指数退避重试，最多 20 次。",
              "No asset type or company selected means all. Failed deliveries retry with exponential backoff, up to 20 attempts.",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="p-4">
          {loading ? (
            <div className="py-16 text-center text-sm text-muted-foreground">{tx("加载中…", "Loading…")}</div>
          ) : hooks.length === 0 ? (
            <div className="flex flex-col items-center gap-3 py-16 text-center">
              <div className="rounded-full bg-muted p-3 text-muted-foreground">
                <WebhookIcon className="size-5" />
              </div>
              <div className="text-sm font-medium">{tx("还没有资产钩子", "No asset ingest hooks yet")}</div>
              <div className="max-w-md text-xs text-muted-foreground">
                {tx(
                  "创建一个 webhook，把新发现的子域名、服务、端点等实时交给你的被动扫描器。",
                  "Create a webhook to hand newly discovered subdomains, services and endpoints to your passive scanner in real time.",
                )}
              </div>
              <Button size="sm" onClick={openCreate}>
                <PlusIcon className="size-4" />
                {tx("新建钩子", "New hook")}
              </Button>
            </div>
          ) : (
            <div className="grid gap-3 xl:grid-cols-2">
              {hooks.map((hook) => (
                <div key={hook.id} className="rounded-xl border bg-card p-4 shadow-sm">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-sm font-semibold">{hook.name}</span>
                        <Badge
                          variant="outline"
                          className={
                            hook.enabled
                              ? "border-emerald-500/25 text-emerald-700 dark:text-emerald-400"
                              : "text-muted-foreground"
                          }
                        >
                          {hook.enabled ? tx("启用", "Enabled") : tx("停用", "Disabled")}
                        </Badge>
                        {hook.has_secret ? (
                          <Badge variant="secondary" className="text-[10px]">
                            {tx("已签名", "Signed")}
                          </Badge>
                        ) : null}
                      </div>
                      <div className="mt-1 truncate font-mono text-xs text-muted-foreground" title={hook.url}>
                        {hook.url}
                      </div>
                    </div>
                    <Switch
                      checked={hook.enabled}
                      onCheckedChange={(value) => void toggleEnabled(hook, value)}
                      aria-label={tx("启用钩子", "Enable hook")}
                    />
                  </div>

                  <div className="mt-3 flex flex-wrap gap-1.5">
                    {(hook.asset_types.length ? hook.asset_types : ["all"]).map((type) => (
                      <Badge key={type} variant="secondary" className="text-[10px]">
                        {type === "all" ? tx("全部资产类型", "All asset types") : assetTypeLabel(type)}
                      </Badge>
                    ))}
                    {(hook.company_ids.length ? hook.company_ids : [0]).map((id) => (
                      <Badge key={id} variant="outline" className="text-[10px]">
                        {id === 0 ? tx("全部企业", "All companies") : companyName(id)}
                      </Badge>
                    ))}
                  </div>

                  <div className="mt-3 grid grid-cols-2 gap-2 text-xs text-muted-foreground sm:grid-cols-4">
                    <div>
                      <div className="text-[10px] uppercase tracking-wide">{tx("超时", "Timeout")}</div>
                      <div className="tabular-nums text-foreground">{hook.timeout_ms} ms</div>
                    </div>
                    <div>
                      <div className="text-[10px] uppercase tracking-wide">{tx("重试", "Attempts")}</div>
                      <div className="tabular-nums text-foreground">{hook.max_attempts}</div>
                    </div>
                    <div>
                      <div className="text-[10px] uppercase tracking-wide">{tx("投递", "Delivered")}</div>
                      <div className="tabular-nums text-foreground">{hook.delivered}</div>
                    </div>
                    <div>
                      <div className="text-[10px] uppercase tracking-wide">{tx("等待", "Pending")}</div>
                      <div className="tabular-nums text-foreground">{hook.pending}</div>
                    </div>
                  </div>

                  <div className="mt-2 min-h-5 text-[11px]">
                    {hook.last_error ? (
                      <span className="text-rose-600 dark:text-rose-400" title={hook.last_error}>
                        {tx("最近错误", "Last error")}: {hook.last_error.slice(0, 120)}
                      </span>
                    ) : hook.last_success_at ? (
                      <span className="text-emerald-600 dark:text-emerald-400">
                        {tx("最近成功", "Last success")}: {fmtTime(hook.last_success_at)}
                      </span>
                    ) : (
                      <span className="text-muted-foreground">{tx("尚未投递", "No deliveries yet")}</span>
                    )}
                  </div>

                  <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t pt-3">
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-7 px-2 text-xs"
                      disabled={testing === hook.id}
                      onClick={() => void testHook(hook)}
                    >
                      <SendIcon className="size-3.5" />
                      {testing === hook.id ? tx("测试中…", "Testing…") : tx("测试", "Test")}
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      className="h-7 px-2 text-xs"
                      onClick={() => void openDeliveries(hook)}
                    >
                      <HistoryIcon className="size-3.5" />
                      {tx("记录", "Deliveries")}
                    </Button>
                    <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={() => openEdit(hook)}>
                      <PencilIcon className="size-3.5" />
                      {tx("编辑", "Edit")}
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      className="ml-auto h-7 px-2 text-xs text-rose-600 hover:text-rose-600 dark:text-rose-400"
                      onClick={() => setDeleteTarget(hook)}
                    >
                      <Trash2Icon className="size-3.5" />
                      {tx("删除", "Delete")}
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {editing ? tx("编辑资产钩子", "Edit asset ingest hook") : tx("新建资产钩子", "New asset ingest hook")}
            </DialogTitle>
            <DialogDescription>
              {tx(
                "Suncrow 会在新资产入库后异步 POST 到这里。接收端返回 2xx 视为成功。",
                "Suncrow asynchronously POSTs newly ingested assets here. Any 2xx response is treated as success.",
              )}
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label htmlFor="hook-name">{tx("名称", "Name")}</Label>
                <Input
                  id="hook-name"
                  value={form.name}
                  onChange={(event) => setForm((current) => ({ ...current, name: event.target.value }))}
                  placeholder={tx("被动扫描器", "Passive scanner")}
                />
              </div>
              <div className="flex items-end gap-2 pb-1">
                <Switch
                  checked={form.enabled}
                  onCheckedChange={(value) => setForm((current) => ({ ...current, enabled: value }))}
                  aria-label={tx("启用", "Enabled")}
                />
                <span className="text-sm">{tx("启用此钩子", "Enable this hook")}</span>
              </div>
            </div>

            <div className="grid gap-1.5">
              <Label htmlFor="hook-url">Webhook URL</Label>
              <Input
                id="hook-url"
                value={form.url}
                onChange={(event) => setForm((current) => ({ ...current, url: event.target.value }))}
                placeholder="https://collector.example.com/suncrow/assets"
                className="font-mono text-xs"
              />
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label htmlFor="hook-secret">{tx("HMAC 密钥", "HMAC secret")}</Label>
                <Input
                  id="hook-secret"
                  type="password"
                  value={form.secret}
                  onChange={(event) =>
                    setForm((current) => ({ ...current, secret: event.target.value, secretTouched: true }))
                  }
                  placeholder={
                    editing
                      ? tx("留空保持现有密钥", "Leave blank to keep the current secret")
                      : tx("可选，用于校验签名", "Optional, used to verify signatures")
                  }
                  className="font-mono text-xs"
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="hook-timeout">{tx("超时（毫秒）", "Timeout (ms)")}</Label>
                <Input
                  id="hook-timeout"
                  inputMode="numeric"
                  value={form.timeoutMS}
                  onChange={(event) => setForm((current) => ({ ...current, timeoutMS: event.target.value }))}
                />
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label htmlFor="hook-attempts">{tx("最大尝试次数", "Max attempts")}</Label>
                <Input
                  id="hook-attempts"
                  inputMode="numeric"
                  value={form.maxAttempts}
                  onChange={(event) => setForm((current) => ({ ...current, maxAttempts: event.target.value }))}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="hook-headers">{tx("额外请求头（JSON）", "Extra headers (JSON)")}</Label>
                <Textarea
                  id="hook-headers"
                  value={form.headers}
                  onChange={(event) =>
                    setForm((current) => ({ ...current, headers: event.target.value, headersTouched: true }))
                  }
                  placeholder={
                    editing
                      ? tx("留空保持现有请求头；输入 {} 可清空", "Leave blank to keep headers; enter {} to clear")
                      : '{"Authorization":"Bearer ..."}'
                  }
                  className="min-h-16 font-mono text-xs"
                />
              </div>
            </div>

            <div className="grid gap-2">
              <Label>{tx("资产类型", "Asset types")}</Label>
              <div className="text-xs text-muted-foreground">
                {tx("不选表示全部资产类型", "Select none for all asset types")}
              </div>
              <div className="grid gap-2 sm:grid-cols-3">
                {ASSET_TYPES.map((value) => (
                  <label key={value} className="flex items-center gap-2 rounded-md border px-2 py-1.5 text-xs">
                    <Checkbox
                      checked={form.assetTypes.includes(value)}
                      onCheckedChange={(checked) => toggleAssetType(value, checked === true)}
                    />
                    {assetTypeLabel(value)}
                  </label>
                ))}
              </div>
            </div>

            <div className="grid gap-2">
              <Label>{tx("企业过滤", "Company filter")}</Label>
              <div className="text-xs text-muted-foreground">
                {tx("不选表示全部企业", "Select none for all companies")}
              </div>
              <div className="grid max-h-36 gap-2 overflow-y-auto rounded-md border p-2 sm:grid-cols-2">
                {companies.length === 0 ? (
                  <div className="text-xs text-muted-foreground">{tx("暂无企业", "No companies")}</div>
                ) : (
                  companies.map((company) => (
                    <label key={company.id} className="flex items-center gap-2 text-xs">
                      <Checkbox
                        checked={form.companyIDs.includes(company.id)}
                        onCheckedChange={(checked) => toggleCompany(company.id, checked === true)}
                      />
                      <span className="truncate">{company.name}</span>
                    </label>
                  ))
                )}
              </div>
            </div>
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => setDialogOpen(false)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button onClick={() => void save()} disabled={saving || !form.name.trim() || !form.url.trim()}>
              {saving ? tx("保存中…", "Saving…") : tx("保存", "Save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={deleteTarget !== null} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{tx("删除资产钩子", "Delete asset ingest hook")}</DialogTitle>
            <DialogDescription>
              {tx(
                "删除后，未投递的事件也会一并清理。此操作不可撤销。",
                "Pending deliveries for this hook are removed too. This cannot be undone.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="rounded-md border bg-muted/40 px-3 py-2 text-sm">{deleteTarget?.name}</div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button variant="destructive" onClick={() => void removeHook()}>
              {tx("删除", "Delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={logTarget !== null} onOpenChange={(open) => !open && setLogTarget(null)}>
        <DialogContent className="max-h-[88vh] overflow-hidden sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>{tx("投递记录", "Delivery history")}</DialogTitle>
            <DialogDescription>{logTarget?.name}</DialogDescription>
          </DialogHeader>
          <div className="max-h-[65vh] overflow-auto rounded-md border">
            <Table>
              <TableHeader className="sticky top-0 z-10 bg-background">
                <TableRow>
                  <TableHead className="w-24">{tx("状态", "State")}</TableHead>
                  <TableHead>{tx("资产", "Asset")}</TableHead>
                  <TableHead className="w-20">{tx("尝试", "Attempts")}</TableHead>
                  <TableHead className="w-24">{tx("HTTP", "HTTP")}</TableHead>
                  <TableHead className="w-44">{tx("时间", "Time")}</TableHead>
                  <TableHead>{tx("错误", "Error")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {deliveriesLoading ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-10 text-center text-sm text-muted-foreground">
                      {tx("加载中…", "Loading…")}
                    </TableCell>
                  </TableRow>
                ) : deliveries.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-10 text-center text-sm text-muted-foreground">
                      {tx("暂无投递记录", "No deliveries yet")}
                    </TableCell>
                  </TableRow>
                ) : (
                  deliveries.map((delivery) => {
                    const meta = stateMeta(delivery.state);
                    return (
                      <TableRow key={delivery.id}>
                        <TableCell>
                          <Badge variant="outline" className={meta.className}>
                            {meta.label}
                          </Badge>
                        </TableCell>
                        <TableCell>
                          <div className="text-xs font-medium">{assetTypeLabel(delivery.asset_type)}</div>
                          <div className="max-w-64 truncate font-mono text-[11px] text-muted-foreground">
                            {delivery.asset_key || "—"}
                          </div>
                        </TableCell>
                        <TableCell className="tabular-nums text-xs">{delivery.attempts}</TableCell>
                        <TableCell className="tabular-nums text-xs">{delivery.response_status ?? "—"}</TableCell>
                        <TableCell className="text-xs text-muted-foreground">
                          {fmtTime(delivery.delivered_at || delivery.created_at)}
                        </TableCell>
                        <TableCell className="max-w-56 text-xs text-rose-600 dark:text-rose-400">
                          <span className="line-clamp-2" title={delivery.last_error}>
                            {delivery.last_error || "—"}
                          </span>
                        </TableCell>
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setLogTarget(null)}>
              {tx("关闭", "Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
