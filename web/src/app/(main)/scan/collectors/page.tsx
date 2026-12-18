"use client";

import * as React from "react";

import {
  BanIcon,
  CheckIcon,
  DownloadIcon,
  FileJsonIcon,
  GlobeIcon,
  HistoryIcon,
  KeyRoundIcon,
  PencilIcon,
  PlayIcon,
  PlusIcon,
  PowerIcon,
  PuzzleIcon,
  RefreshCwIcon,
  ServerIcon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  Trash2Icon,
  UploadIcon,
  XIcon,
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
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { intlLocale, locale } from "@/i18n";
import { apiFetch, errorMessage } from "@/lib/api-fetch";

import { ScanResourcesTabs } from "../_components/scan-resources-tabs";

type Company = { id: number; name: string };

type Plugin = {
  id: number;
  slug: string;
  version: string;
  name: string;
  kind: string;
  description?: string;
  license?: string;
  source_url?: string;
  manifest: Record<string, unknown>;
  manifest_sha256: string;
  key_id?: string;
  signature?: string;
  trust: "signed" | "unsigned" | string;
  enabled: boolean;
  origin?: "manual" | "registry" | string;
  source_id?: number;
  catalog_id?: number;
  revoked_at?: string;
  revoked_reason?: string;
  created_by?: string;
  created_at: string;
  updated_at: string;
};

type RegistrySource = {
  id: number;
  name: string;
  index_url: string;
  revocation_url?: string;
  require_signature: boolean;
  auto_approve: boolean;
  allow_http: boolean;
  enabled: boolean;
  sync_interval_minutes: number;
  next_sync_at?: string;
  last_synced_at?: string;
  last_attempt_at?: string;
  last_status?: "success" | "failed" | "";
  last_error?: string;
  created_by?: string;
  created_at: string;
  updated_at: string;
};

type CatalogEntry = {
  id: number;
  source_id: number;
  source_name?: string;
  slug: string;
  version: string;
  name: string;
  description?: string;
  license?: string;
  manifest_sha256: string;
  key_id?: string;
  trust: "signed" | "unsigned" | string;
  status: "pending" | "approved" | "rejected" | "installed" | string;
  review_note?: string;
  reviewed_by?: string;
  reviewed_at?: string;
  installed_plugin_id?: number;
  fetched_at: string;
  updated_at: string;
};

type Revocation = {
  id: number;
  slug: string;
  version?: string;
  manifest_sha256?: string;
  reason: string;
  severity: "low" | "medium" | "high" | "critical" | string;
  source_id?: number;
  source_kind: string;
  key_id?: string;
  active: boolean;
  created_by?: string;
  created_at: string;
};

type PluginKey = {
  key_id: string;
  label: string;
  public_key: string;
  created_by?: string;
  created_at: string;
};

type PluginCredential = {
  plugin_id: number;
  fields: string[];
  updated_by?: string;
  updated_at: string;
};

type PluginRun = {
  id: number;
  plugin_id: number;
  company_id?: number;
  status: string;
  targets: number;
  imported: number;
  skipped: number;
  error?: string;
  stats?: Record<string, unknown>;
  created_by?: string;
  started_at: string;
  finished_at?: string;
};

type RunResult = {
  plugin: Plugin;
  run_id?: number;
  dry_run: boolean;
  targets: number;
  imported: number;
  skipped: number;
  rows?: Array<Record<string, string>>;
  asset_ids?: number[];
  errors?: string[];
};

function tx(zh: string, en: string) {
  return locale === "zh-CN" ? zh : en;
}

function fmtTime(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString(intlLocale);
}

function syncIntervalLabel(minutes: number) {
  if (!minutes) return tx("仅手动", "Manual only");
  if (minutes % 10080 === 0) {
    return tx(`每 ${minutes / 10080} 周`, `Every ${minutes / 10080} week(s)`);
  }
  if (minutes % 1440 === 0) {
    return tx(`每 ${minutes / 1440} 天`, `Every ${minutes / 1440} day(s)`);
  }
  if (minutes % 60 === 0) {
    return tx(`每 ${minutes / 60} 小时`, `Every ${minutes / 60} hour(s)`);
  }
  return tx(`每 ${minutes} 分钟`, `Every ${minutes} minute(s)`);
}

function manifestHosts(plugin: Plugin) {
  const egress = plugin.manifest?.egress;
  if (!egress || typeof egress !== "object") return [];
  const hosts = (egress as { allow_hosts?: unknown }).allow_hosts;
  return Array.isArray(hosts) ? hosts.filter((item): item is string => typeof item === "string") : [];
}

function manifestURL(plugin: Plugin) {
  const action = plugin.manifest?.action;
  if (!action || typeof action !== "object") return "—";
  const value = (action as { url_template?: unknown }).url_template;
  return typeof value === "string" ? value : "—";
}

function requiredCredentialHeaders(plugin: Plugin) {
  const action = plugin.manifest?.action;
  if (!action || typeof action !== "object") return [];
  const raw = (action as { credential_headers?: unknown }).credential_headers;
  if (!Array.isArray(raw)) return [];
  return raw.flatMap((item) => {
    if (!item || typeof item !== "object") return [];
    const record = item as Record<string, unknown>;
    if (typeof record.header !== "string" || typeof record.secret !== "string") return [];
    return [
      {
        header: record.header,
        secret: record.secret,
        prefix: typeof record.prefix === "string" ? record.prefix : "",
      },
    ];
  });
}

function trustBadge(plugin: Pick<Plugin, "trust">) {
  if (plugin.trust === "signed") {
    return (
      <Badge variant="outline" className="gap-1 font-normal">
        <ShieldCheckIcon className="size-3" />
        {tx("已签名", "Signed")}
      </Badge>
    );
  }
  return (
    <Badge variant="secondary" className="gap-1 font-normal">
      <ShieldAlertIcon className="size-3" />
      {tx("未签名", "Unsigned")}
    </Badge>
  );
}

function runBadge(status: string) {
  const variant =
    status === "succeeded"
      ? "default"
      : status === "partial"
        ? "secondary"
        : status === "failed"
          ? "destructive"
          : "outline";
  return (
    <Badge variant={variant} className="font-normal capitalize">
      {status || "—"}
    </Badge>
  );
}

function catalogStatusBadge(status: string) {
  const variant =
    status === "approved" || status === "installed" ? "default" : status === "rejected" ? "destructive" : "secondary";
  const label =
    status === "pending"
      ? tx("待审核", "Pending")
      : status === "approved"
        ? tx("已批准", "Approved")
        : status === "rejected"
          ? tx("已拒绝", "Rejected")
          : status === "installed"
            ? tx("已安装", "Installed")
            : status || "—";
  return (
    <Badge variant={variant} className="font-normal">
      {label}
    </Badge>
  );
}

function severityBadge(severity: string) {
  const variant =
    severity === "critical" || severity === "high" ? "destructive" : severity === "medium" ? "secondary" : "outline";
  return (
    <Badge variant={variant} className="font-normal capitalize">
      {severity || "—"}
    </Badge>
  );
}

export default function CollectionPluginsPage() {
  const [plugins, setPlugins] = React.useState<Plugin[]>([]);
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [keys, setKeys] = React.useState<PluginKey[]>([]);
  const [sources, setSources] = React.useState<RegistrySource[]>([]);
  const [catalog, setCatalog] = React.useState<CatalogEntry[]>([]);
  const [revocations, setRevocations] = React.useState<Revocation[]>([]);
  const [tab, setTab] = React.useState("inventory");
  const [loading, setLoading] = React.useState(true);
  const [registryLoading, setRegistryLoading] = React.useState(true);
  const [catalogStatus, setCatalogStatus] = React.useState("all");
  const [query, setQuery] = React.useState("");
  const [trustFilter, setTrustFilter] = React.useState("all");
  const [importOpen, setImportOpen] = React.useState(false);
  const [manifestText, setManifestText] = React.useState("");
  const [signature, setSignature] = React.useState("");
  const [keyID, setKeyID] = React.useState("");
  const [ackUnsigned, setAckUnsigned] = React.useState(false);
  const [importing, setImporting] = React.useState(false);
  const [runTarget, setRunTarget] = React.useState<Plugin | null>(null);
  const [companyID, setCompanyID] = React.useState("");
  const [targetsText, setTargetsText] = React.useState("");
  const [dryRun, setDryRun] = React.useState(true);
  const [running, setRunning] = React.useState(false);
  const [result, setResult] = React.useState<RunResult | null>(null);
  const [historyTarget, setHistoryTarget] = React.useState<Plugin | null>(null);
  const [history, setHistory] = React.useState<PluginRun[]>([]);
  const [historyLoading, setHistoryLoading] = React.useState(false);
  const [credentialTarget, setCredentialTarget] = React.useState<Plugin | null>(null);
  const [credentialMeta, setCredentialMeta] = React.useState<PluginCredential | null>(null);
  const [credentialValues, setCredentialValues] = React.useState<Record<string, string>>({});
  const [credentialLoading, setCredentialLoading] = React.useState(false);
  const [savingCredential, setSavingCredential] = React.useState(false);
  const [keysOpen, setKeysOpen] = React.useState(false);
  const [keyIDDraft, setKeyIDDraft] = React.useState("");
  const [keyLabelDraft, setKeyLabelDraft] = React.useState("");
  const [publicKeyDraft, setPublicKeyDraft] = React.useState("");
  const [savingKey, setSavingKey] = React.useState(false);
  const [sourceOpen, setSourceOpen] = React.useState(false);
  const [editingSource, setEditingSource] = React.useState<RegistrySource | null>(null);
  const [sourceName, setSourceName] = React.useState("");
  const [sourceIndexURL, setSourceIndexURL] = React.useState("");
  const [sourceRevocationURL, setSourceRevocationURL] = React.useState("");
  const [sourceRequireSignature, setSourceRequireSignature] = React.useState(true);
  const [sourceAutoApprove, setSourceAutoApprove] = React.useState(false);
  const [sourceAllowHTTP, setSourceAllowHTTP] = React.useState(false);
  const [sourceEnabled, setSourceEnabled] = React.useState(true);
  const [sourceSyncIntervalMinutes, setSourceSyncIntervalMinutes] = React.useState("360");
  const [savingSource, setSavingSource] = React.useState(false);
  const [syncingSource, setSyncingSource] = React.useState<number | null>(null);
  const [reviewEntry, setReviewEntry] = React.useState<CatalogEntry | null>(null);
  const [reviewNote, setReviewNote] = React.useState("");
  const [reviewing, setReviewing] = React.useState(false);
  const [installEntry, setInstallEntry] = React.useState<CatalogEntry | null>(null);
  const [installEnable, setInstallEnable] = React.useState(false);
  const [installing, setInstalling] = React.useState(false);
  const [revokeOpen, setRevokeOpen] = React.useState(false);
  const [revokeSlug, setRevokeSlug] = React.useState("");
  const [revokeVersion, setRevokeVersion] = React.useState("");
  const [revokeDigest, setRevokeDigest] = React.useState("");
  const [revokeReason, setRevokeReason] = React.useState("");
  const [revokeSeverity, setRevokeSeverity] = React.useState("high");
  const [revoking, setRevoking] = React.useState(false);
  const fileInput = React.useRef<HTMLInputElement>(null);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const [pluginRes, companyRes] = await Promise.all([apiFetch("/scan/collection-plugins"), apiFetch("/companies")]);
      if (!pluginRes.ok) {
        throw new Error(await errorMessage(pluginRes, tx("加载采集插件失败", "Failed to load collector plugins")));
      }
      if (!companyRes.ok) {
        throw new Error(await errorMessage(companyRes, tx("加载企业失败", "Failed to load companies")));
      }
      const pluginPayload = (await pluginRes.json()) as { plugins?: Plugin[] };
      const companyPayload = (await companyRes.json()) as Company[];
      setPlugins(pluginPayload.plugins ?? []);
      setCompanies(Array.isArray(companyPayload) ? companyPayload : []);
      setCompanyID((current) => current || (companyPayload[0] ? String(companyPayload[0].id) : ""));
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const loadRegistry = React.useCallback(async () => {
    setRegistryLoading(true);
    try {
      const [sourceRes, catalogRes, revocationRes] = await Promise.all([
        apiFetch("/scan/collection-plugins/sources"),
        apiFetch("/scan/collection-plugins/catalog"),
        apiFetch("/scan/collection-plugins/revocations?limit=200"),
      ]);
      if (!sourceRes.ok) {
        throw new Error(await errorMessage(sourceRes, tx("加载注册源失败", "Failed to load registry sources")));
      }
      if (!catalogRes.ok) {
        throw new Error(await errorMessage(catalogRes, tx("加载插件目录失败", "Failed to load plugin catalog")));
      }
      if (!revocationRes.ok) {
        throw new Error(await errorMessage(revocationRes, tx("加载撤销记录失败", "Failed to load revocations")));
      }
      const sourcePayload = (await sourceRes.json()) as { sources?: RegistrySource[] };
      const catalogPayload = (await catalogRes.json()) as { catalog?: CatalogEntry[] };
      const revocationPayload = (await revocationRes.json()) as { revocations?: Revocation[] };
      setSources(sourcePayload.sources ?? []);
      setCatalog(catalogPayload.catalog ?? []);
      setRevocations(revocationPayload.revocations ?? []);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setRegistryLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void loadRegistry();
  }, [loadRegistry]);

  const loadKeys = React.useCallback(async () => {
    try {
      const res = await apiFetch("/scan/collection-plugins/keys");
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("加载签名密钥失败", "Failed to load signing keys")));
      }
      const payload = (await res.json()) as { keys?: PluginKey[] };
      setKeys(payload.keys ?? []);
    } catch (err) {
      toast.error((err as Error).message);
    }
  }, []);

  const filtered = React.useMemo(() => {
    const needle = query.trim().toLowerCase();
    return plugins.filter((plugin) => {
      if (trustFilter !== "all" && plugin.trust !== trustFilter) return false;
      if (!needle) return true;
      return [
        plugin.name,
        plugin.slug,
        plugin.version,
        plugin.description,
        plugin.license,
        plugin.key_id,
        ...manifestHosts(plugin),
      ]
        .filter(Boolean)
        .some((value) => String(value).toLowerCase().includes(needle));
    });
  }, [plugins, query, trustFilter]);

  const filteredCatalog = React.useMemo(
    () => catalog.filter((entry) => catalogStatus === "all" || entry.status === catalogStatus),
    [catalog, catalogStatus],
  );

  const manifestPreview = React.useMemo(() => {
    if (!manifestText.trim()) return null;
    try {
      const parsed = JSON.parse(manifestText) as Record<string, unknown>;
      const manifest =
        parsed.manifest && typeof parsed.manifest === "object" ? (parsed.manifest as Record<string, unknown>) : parsed;
      return {
        name: String(manifest.name ?? ""),
        slug: String(manifest.slug ?? ""),
        version: String(manifest.version ?? ""),
        license: String(manifest.license ?? ""),
      };
    } catch {
      return null;
    }
  }, [manifestText]);

  const openImport = () => {
    setManifestText("");
    setSignature("");
    setKeyID("");
    setAckUnsigned(false);
    if (fileInput.current) fileInput.current.value = "";
    setImportOpen(true);
    if (!keys.length) void loadKeys();
  };

  const chooseFile = async (file: File | null) => {
    if (!file) return;
    try {
      const text = await file.text();
      setManifestText(text);
      try {
        const parsed = JSON.parse(text) as Record<string, unknown>;
        if (typeof parsed.signature === "string") setSignature(parsed.signature);
        if (typeof parsed.key_id === "string") setKeyID(parsed.key_id);
      } catch {
        /* the JSON validation below reports the useful error */
      }
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const importPlugin = async () => {
    let parsed: Record<string, unknown>;
    try {
      parsed = JSON.parse(manifestText) as Record<string, unknown>;
    } catch (err) {
      toast.error(`${tx("清单不是有效 JSON", "Manifest is not valid JSON")}: ${(err as Error).message}`);
      return;
    }
    const manifest =
      parsed.manifest && typeof parsed.manifest === "object" ? (parsed.manifest as Record<string, unknown>) : parsed;
    if (!signature.trim() && !ackUnsigned) {
      toast.error(tx("未签名插件必须显式确认", "Unsigned plugins require explicit acknowledgement"));
      return;
    }
    if (signature.trim() && !keyID.trim()) {
      toast.error(tx("已签名插件必须填写 Key ID", "Signed plugins require a key ID"));
      return;
    }
    setImporting(true);
    try {
      const res = await apiFetch("/scan/collection-plugins/import", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          manifest,
          signature: signature.trim(),
          key_id: keyID.trim(),
          acknowledge_unsigned: ackUnsigned,
        }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("导入采集插件失败", "Failed to import collector plugin")));
      }
      const payload = (await res.json()) as { plugin?: Plugin };
      toast.success(tx(`插件 ${payload.plugin?.name ?? ""} 已导入`, `Plugin ${payload.plugin?.name ?? ""} imported`));
      setImportOpen(false);
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setImporting(false);
    }
  };

  const togglePlugin = async (plugin: Plugin) => {
    try {
      const res = await apiFetch(`/scan/collection-plugins/${plugin.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled: !plugin.enabled }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("更新插件状态失败", "Failed to update plugin state")));
      }
      toast.success(plugin.enabled ? tx("插件已禁用", "Plugin disabled") : tx("插件已启用", "Plugin enabled"));
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const openRun = (plugin: Plugin) => {
    setRunTarget(plugin);
    setTargetsText("");
    setDryRun(!plugin.enabled);
    setResult(null);
  };

  const executeRun = async () => {
    if (!runTarget) return;
    const targets = targetsText
      .split(/\r?\n|,/)
      .map((target) => target.trim())
      .filter(Boolean);
    if (!companyID || !targets.length) {
      toast.error(tx("请选择企业并填写至少一个目标", "Choose a company and enter at least one target"));
      return;
    }
    setRunning(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/${runTarget.id}/run`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          company_id: Number(companyID),
          targets,
          dry_run: dryRun,
        }),
      });
      const payload = (await res.json().catch(() => ({}))) as {
        result?: RunResult;
        error?: string;
      };
      if (payload.result) setResult(payload.result);
      if (!res.ok) {
        throw new Error(payload.error || (await errorMessage(res, tx("运行采集插件失败", "Collector run failed"))));
      }
      toast.success(dryRun ? tx("试运行完成", "Dry run completed") : tx("采集插件已执行", "Collector run completed"));
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setRunning(false);
    }
  };

  const openHistory = async (plugin: Plugin) => {
    setHistoryTarget(plugin);
    setHistory([]);
    setHistoryLoading(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/${plugin.id}/runs?limit=100`);
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("加载运行记录失败", "Failed to load run history")));
      }
      const payload = (await res.json()) as { runs?: PluginRun[] };
      setHistory(payload.runs ?? []);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setHistoryLoading(false);
    }
  };

  const openCredentials = async (plugin: Plugin) => {
    setCredentialTarget(plugin);
    setCredentialMeta(null);
    setCredentialValues({});
    setCredentialLoading(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/${plugin.id}/credentials`);
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("加载插件凭据失败", "Failed to load plugin credentials")));
      }
      const payload = (await res.json()) as { credential?: PluginCredential | null };
      setCredentialMeta(payload.credential ?? null);
      const fields = new Set([
        ...requiredCredentialHeaders(plugin).map((item) => item.secret),
        ...(payload.credential?.fields ?? []),
      ]);
      setCredentialValues(Object.fromEntries([...fields].map((name) => [name, ""])));
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setCredentialLoading(false);
    }
  };

  const saveCredentials = async () => {
    if (!credentialTarget) return;
    const values = Object.fromEntries(
      Object.entries(credentialValues)
        .map(([name, value]) => [name, value.trim()] as const)
        .filter(([, value]) => value),
    );
    if (!Object.keys(values).length) {
      toast.error(tx("请至少填写一个凭据值", "Enter at least one credential value"));
      return;
    }
    setSavingCredential(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/${credentialTarget.id}/credentials`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ values }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("保存插件凭据失败", "Failed to save plugin credentials")));
      }
      const payload = (await res.json()) as { credential?: PluginCredential };
      setCredentialMeta(payload.credential ?? null);
      toast.success(tx("插件凭据已保存", "Plugin credentials saved"));
      setCredentialTarget(null);
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSavingCredential(false);
    }
  };

  const deleteCredentials = async () => {
    if (!credentialTarget || !credentialMeta) return;
    if (!window.confirm(tx("删除该插件的全部凭据？", "Delete all credentials for this plugin?"))) return;
    setSavingCredential(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/${credentialTarget.id}/credentials`, {
        method: "DELETE",
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("删除插件凭据失败", "Failed to delete plugin credentials")));
      }
      toast.success(tx("插件凭据已删除", "Plugin credentials deleted"));
      setCredentialTarget(null);
      setCredentialMeta(null);
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSavingCredential(false);
    }
  };

  const openKeys = () => {
    setKeysOpen(true);
    setKeyIDDraft("");
    setKeyLabelDraft("");
    setPublicKeyDraft("");
    void loadKeys();
  };

  const registerKey = async () => {
    if (!keyIDDraft.trim() || !publicKeyDraft.trim()) {
      toast.error(tx("Key ID 和公钥为必填项", "Key ID and public key are required"));
      return;
    }
    setSavingKey(true);
    try {
      const res = await apiFetch("/scan/collection-plugins/keys", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          key_id: keyIDDraft.trim(),
          label: keyLabelDraft.trim(),
          public_key: publicKeyDraft.trim(),
        }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("登记签名公钥失败", "Failed to register signing key")));
      }
      toast.success(tx("签名公钥已登记", "Signing key registered"));
      setKeyIDDraft("");
      setKeyLabelDraft("");
      setPublicKeyDraft("");
      await loadKeys();
      await load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSavingKey(false);
    }
  };

  const openSource = (source?: RegistrySource) => {
    setEditingSource(source ?? null);
    setSourceName(source?.name ?? "");
    setSourceIndexURL(source?.index_url ?? "");
    setSourceRevocationURL(source?.revocation_url ?? "");
    setSourceRequireSignature(source?.require_signature ?? true);
    setSourceAutoApprove(source?.auto_approve ?? false);
    setSourceAllowHTTP(source?.allow_http ?? false);
    setSourceEnabled(source?.enabled ?? true);
    setSourceSyncIntervalMinutes(String(source?.sync_interval_minutes ?? 360));
    setSourceOpen(true);
  };

  const saveSource = async () => {
    if (!sourceName.trim() || !sourceIndexURL.trim()) {
      toast.error(tx("名称和索引地址为必填项", "Name and index URL are required"));
      return;
    }
    setSavingSource(true);
    try {
      const body = {
        name: sourceName.trim(),
        index_url: sourceIndexURL.trim(),
        revocation_url: sourceRevocationURL.trim(),
        require_signature: sourceRequireSignature,
        auto_approve: sourceAutoApprove,
        allow_http: sourceAllowHTTP,
        enabled: sourceEnabled,
        sync_interval_minutes: Number(sourceSyncIntervalMinutes) || 0,
      };
      const res = await apiFetch(
        editingSource ? `/scan/collection-plugins/sources/${editingSource.id}` : "/scan/collection-plugins/sources",
        {
          method: editingSource ? "PATCH" : "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        },
      );
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("保存注册源失败", "Failed to save registry source")));
      }
      toast.success(
        editingSource ? tx("注册源已更新", "Registry source updated") : tx("注册源已创建", "Registry source created"),
      );
      setSourceOpen(false);
      await loadRegistry();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSavingSource(false);
    }
  };

  const deleteSource = async (source: RegistrySource) => {
    if (
      !window.confirm(
        tx(
          `删除注册源“${source.name}”？目录和撤销记录会一并移除。`,
          `Delete registry source "${source.name}"? Its catalog and revocations will be removed.`,
        ),
      )
    ) {
      return;
    }
    try {
      const res = await apiFetch(`/scan/collection-plugins/sources/${source.id}/delete`, { method: "POST" });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("删除注册源失败", "Failed to delete registry source")));
      }
      toast.success(tx("注册源已删除", "Registry source deleted"));
      await loadRegistry();
    } catch (err) {
      toast.error((err as Error).message);
    }
  };

  const syncSource = async (source: RegistrySource, kind: "index" | "revocations") => {
    setSyncingSource(source.id);
    try {
      const path = kind === "index" ? "sync" : "sync-revocations";
      const res = await apiFetch(`/scan/collection-plugins/sources/${source.id}/${path}`, { method: "POST" });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("同步注册源失败", "Registry sync failed")));
      }
      toast.success(
        kind === "index" ? tx("插件索引已同步", "Plugin index synced") : tx("撤销列表已同步", "Revocations synced"),
      );
      await loadRegistry();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setSyncingSource(null);
    }
  };

  const openReview = (entry: CatalogEntry) => {
    setReviewEntry(entry);
    setReviewNote(entry.review_note ?? "");
  };

  const reviewCatalog = async (approve: boolean) => {
    if (!reviewEntry) return;
    setReviewing(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/catalog/${reviewEntry.id}/review`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ approve, note: reviewNote.trim() }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("审核目录条目失败", "Failed to review catalog entry")));
      }
      toast.success(
        approve ? tx("目录条目已批准", "Catalog entry approved") : tx("目录条目已拒绝", "Catalog entry rejected"),
      );
      setReviewEntry(null);
      await loadRegistry();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setReviewing(false);
    }
  };

  const openInstall = (entry: CatalogEntry) => {
    setInstallEntry(entry);
    setInstallEnable(false);
  };

  const installCatalog = async () => {
    if (!installEntry) return;
    setInstalling(true);
    try {
      const res = await apiFetch(`/scan/collection-plugins/catalog/${installEntry.id}/install`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enable: installEnable }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("安装目录插件失败", "Failed to install catalog plugin")));
      }
      toast.success(tx("插件已安装", "Plugin installed"));
      setInstallEntry(null);
      await Promise.all([loadRegistry(), load()]);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setInstalling(false);
    }
  };

  const openRevoke = (entry?: CatalogEntry) => {
    setRevokeSlug(entry?.slug ?? "");
    setRevokeVersion(entry?.version ?? "");
    setRevokeDigest(entry?.manifest_sha256 ?? "");
    setRevokeReason("");
    setRevokeSeverity("high");
    setRevokeOpen(true);
  };

  const submitRevoke = async () => {
    if (!revokeSlug.trim() || !revokeReason.trim() || (!revokeVersion.trim() && !revokeDigest.trim())) {
      toast.error(
        tx(
          "请填写 Slug、原因，并至少指定版本或清单摘要",
          "Enter a slug, reason, and at least a version or manifest digest",
        ),
      );
      return;
    }
    setRevoking(true);
    try {
      const res = await apiFetch("/scan/collection-plugins/revocations", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          slug: revokeSlug.trim(),
          version: revokeVersion.trim(),
          manifest_sha256: revokeDigest.trim(),
          reason: revokeReason.trim(),
          severity: revokeSeverity,
        }),
      });
      if (!res.ok) {
        throw new Error(await errorMessage(res, tx("撤销插件失败", "Failed to revoke plugin")));
      }
      toast.success(tx("撤销已生效", "Revocation applied"));
      setRevokeOpen(false);
      await Promise.all([loadRegistry(), load()]);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setRevoking(false);
    }
  };

  const signedCount = plugins.filter((plugin) => plugin.trust === "signed").length;
  const enabledCount = plugins.filter((plugin) => plugin.enabled).length;
  const pendingCatalogCount = catalog.filter((entry) => entry.status === "pending").length;
  const activeRevocationCount = revocations.filter((item) => item.active).length;

  return (
    <div className="flex h-full min-h-0 flex-col gap-4">
      <PageHeader
        title={tx("采集插件", "Collector plugins")}
        description={tx(
          "声明式、可签名的 HTTP JSON 采集器。插件只保留出网白名单、限速和字段映射，不执行任意代码。",
          "Declarative, signed HTTP JSON collectors with egress allowlists, rate limits and field mapping. No arbitrary code execution.",
        )}
        tabs={<ScanResourcesTabs active="collectors" />}
        actions={
          <div className="flex items-center gap-2">
            <RefreshButton onClick={() => void load()} />
            <Button size="sm" variant="outline" onClick={openKeys}>
              <KeyRoundIcon className="size-4" />
              {tx("签名密钥", "Signing keys")}
            </Button>
            <Button size="sm" onClick={openImport}>
              <UploadIcon className="size-4" />
              {tx("导入插件", "Import plugin")}
            </Button>
          </div>
        }
      />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-primary/10 p-2 text-primary">
              <PuzzleIcon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("插件总数", "Plugins")}</div>
              <div className="text-2xl font-semibold tabular-nums">{plugins.length}</div>
            </div>
          </CardContent>
        </Card>
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-emerald-500/10 p-2 text-emerald-600 dark:text-emerald-400">
              <ShieldCheckIcon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("已签名", "Signed")}</div>
              <div className="text-2xl font-semibold tabular-nums">{signedCount}</div>
            </div>
          </CardContent>
        </Card>
        <Card className="py-0">
          <CardContent className="flex items-center gap-3 p-4">
            <div className="rounded-lg bg-sky-500/10 p-2 text-sky-600 dark:text-sky-400">
              <PowerIcon className="size-4" />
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
              <ShieldAlertIcon className="size-4" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{tx("未签名", "Unsigned")}</div>
              <div className="text-2xl font-semibold tabular-nums">{plugins.length - signedCount}</div>
            </div>
          </CardContent>
        </Card>
      </div>

      <Tabs value={tab} onValueChange={setTab} className="flex min-h-0 flex-1 flex-col gap-3">
        <TabsList className="w-fit">
          <TabsTrigger value="inventory">
            {tx("插件清单", "Inventory")}
            <Badge variant="secondary" className="ml-1.5 h-5 px-1.5 text-[10px]">
              {plugins.length}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="catalog">
            {tx("插件目录", "Catalog")}
            {pendingCatalogCount ? (
              <Badge variant="destructive" className="ml-1.5 h-5 px-1.5 text-[10px]">
                {pendingCatalogCount}
              </Badge>
            ) : null}
          </TabsTrigger>
          <TabsTrigger value="sources">
            {tx("注册源", "Sources")}
            <Badge variant="secondary" className="ml-1.5 h-5 px-1.5 text-[10px]">
              {sources.length}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="revocations">
            {tx("撤销", "Revocations")}
            <Badge variant="secondary" className="ml-1.5 h-5 px-1.5 text-[10px]">
              {activeRevocationCount}
            </Badge>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="inventory" className="m-0 flex min-h-0 flex-1 flex-col">
          <Card className="min-h-0 flex-1 overflow-hidden">
            <CardHeader className="gap-1 border-b px-4 py-3">
              <CardTitle className="text-sm">{tx("插件清单", "Plugin inventory")}</CardTitle>
              <CardDescription className="text-xs">
                {tx(
                  "未签名插件导入后默认禁用，只能试运行；确认来源后手动启用。",
                  "Unsigned plugins are imported disabled and dry-run only until you explicitly enable them.",
                )}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex h-full min-h-0 flex-col gap-3 p-4">
              <div className="flex flex-wrap items-center gap-2">
                <Badge variant="secondary" className="h-6 px-2 tabular-nums">
                  {filtered.length} / {plugins.length}
                </Badge>
                <div className="ml-auto flex items-center gap-2">
                  <Input
                    value={query}
                    onChange={(event) => setQuery(event.target.value)}
                    placeholder={tx("搜索名称、来源主机或 Key ID", "Search name, host or key ID")}
                    className="h-8 w-64"
                  />
                  <NativeSelect
                    value={trustFilter}
                    onChange={(event) => setTrustFilter(event.target.value)}
                    className="h-8 w-36"
                  >
                    <NativeSelectOption value="all">{tx("全部信任级别", "All trust levels")}</NativeSelectOption>
                    <NativeSelectOption value="signed">{tx("已签名", "Signed")}</NativeSelectOption>
                    <NativeSelectOption value="unsigned">{tx("未签名", "Unsigned")}</NativeSelectOption>
                  </NativeSelect>
                </div>
              </div>

              <div className="min-h-0 flex-1 overflow-auto rounded-lg border">
                <Table>
                  <TableHeader className="sticky top-0 z-10 bg-background">
                    <TableRow>
                      <TableHead>{tx("插件", "Plugin")}</TableHead>
                      <TableHead className="w-28">{tx("版本", "Version")}</TableHead>
                      <TableHead className="w-32">{tx("信任", "Trust")}</TableHead>
                      <TableHead className="w-24">{tx("状态", "State")}</TableHead>
                      <TableHead>{tx("出网白名单", "Egress allowlist")}</TableHead>
                      <TableHead className="w-44">{tx("动作", "Action")}</TableHead>
                      <TableHead className="w-40 text-right">{tx("操作", "Actions")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {loading ? (
                      <TableRow>
                        <TableCell colSpan={7} className="h-32 text-center text-muted-foreground">
                          {tx("加载中…", "Loading…")}
                        </TableCell>
                      </TableRow>
                    ) : filtered.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={7} className="h-40 text-center">
                          <div className="flex flex-col items-center gap-2 text-muted-foreground">
                            <PuzzleIcon className="size-8 opacity-40" />
                            <span>{tx("还没有采集插件", "No collector plugins yet")}</span>
                            <Button size="sm" variant="outline" onClick={openImport}>
                              <UploadIcon className="size-4" />
                              {tx("导入第一个插件", "Import the first plugin")}
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ) : (
                      filtered.map((plugin) => (
                        <TableRow key={plugin.id}>
                          <TableCell>
                            <div className="flex max-w-[360px] flex-col gap-1">
                              <div className="flex items-center gap-2">
                                <PuzzleIcon className="size-4 shrink-0 text-primary" />
                                <span className="truncate font-medium">{plugin.name}</span>
                                <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                                  {plugin.slug}
                                </span>
                                <Badge variant="outline" className="shrink-0 text-[9px] font-normal">
                                  {plugin.origin === "registry" ? tx("注册源", "Registry") : tx("手动", "Manual")}
                                </Badge>
                              </div>
                              <span className="line-clamp-1 text-xs text-muted-foreground">
                                {plugin.description || manifestURL(plugin)}
                              </span>
                              {plugin.license ? (
                                <span className="text-[10px] text-muted-foreground">{plugin.license}</span>
                              ) : null}
                            </div>
                          </TableCell>
                          <TableCell className="font-mono text-xs">{plugin.version}</TableCell>
                          <TableCell>{trustBadge(plugin)}</TableCell>
                          <TableCell>
                            {plugin.revoked_at ? (
                              <Badge
                                variant="destructive"
                                className="font-normal"
                                title={plugin.revoked_reason || tx("该版本已被撤销", "This version is revoked")}
                              >
                                {tx("已撤销", "Revoked")}
                              </Badge>
                            ) : (
                              <Badge variant={plugin.enabled ? "default" : "secondary"} className="font-normal">
                                {plugin.enabled ? tx("已启用", "Enabled") : tx("已禁用", "Disabled")}
                              </Badge>
                            )}
                          </TableCell>
                          <TableCell>
                            <div className="flex max-w-[280px] flex-wrap gap-1">
                              {manifestHosts(plugin).map((host) => (
                                <Badge key={host} variant="outline" className="font-mono text-[10px] font-normal">
                                  {host}
                                </Badge>
                              ))}
                            </div>
                          </TableCell>
                          <TableCell className="max-w-[220px] truncate font-mono text-[10px] text-muted-foreground">
                            {manifestURL(plugin)}
                          </TableCell>
                          <TableCell>
                            <div className="flex justify-end gap-1">
                              <Button size="sm" variant="ghost" className="h-7 px-2" onClick={() => openRun(plugin)}>
                                <PlayIcon className="size-3.5" />
                                {tx("运行", "Run")}
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                className="h-7 px-2"
                                onClick={() => void openHistory(plugin)}
                              >
                                <HistoryIcon className="size-3.5" />
                                {tx("记录", "History")}
                              </Button>
                              {requiredCredentialHeaders(plugin).length ? (
                                <Button
                                  size="icon"
                                  variant="ghost"
                                  className="size-7"
                                  title={tx("插件凭据", "Plugin credentials")}
                                  onClick={() => void openCredentials(plugin)}
                                >
                                  <KeyRoundIcon className="size-3.5" />
                                </Button>
                              ) : null}
                              <Button
                                size="sm"
                                variant="ghost"
                                className="h-7 px-2"
                                onClick={() => void togglePlugin(plugin)}
                                disabled={!!plugin.revoked_at}
                              >
                                <PowerIcon className={plugin.enabled ? "size-3.5 text-destructive" : "size-3.5"} />
                                {plugin.enabled ? tx("禁用", "Disable") : tx("启用", "Enable")}
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="catalog" className="m-0 flex min-h-0 flex-1 flex-col">
          <Card className="min-h-0 flex-1 overflow-hidden">
            <CardHeader className="gap-1 border-b px-4 py-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <CardTitle className="text-sm">{tx("插件目录", "Plugin catalog")}</CardTitle>
                  <CardDescription className="text-xs">
                    {tx(
                      "注册源导入的条目默认进入隔离区，SystemAdmin 审核后才允许安装。",
                      "Registry entries land in quarantine and require SystemAdmin review before installation.",
                    )}
                  </CardDescription>
                </div>
                <div className="flex items-center gap-2">
                  <NativeSelect
                    value={catalogStatus}
                    onChange={(event) => setCatalogStatus(event.target.value)}
                    className="h-8 w-32"
                  >
                    <NativeSelectOption value="all">{tx("全部状态", "All statuses")}</NativeSelectOption>
                    <NativeSelectOption value="pending">{tx("待审核", "Pending")}</NativeSelectOption>
                    <NativeSelectOption value="approved">{tx("已批准", "Approved")}</NativeSelectOption>
                    <NativeSelectOption value="installed">{tx("已安装", "Installed")}</NativeSelectOption>
                    <NativeSelectOption value="rejected">{tx("已拒绝", "Rejected")}</NativeSelectOption>
                  </NativeSelect>
                  <Button size="sm" variant="outline" onClick={() => void loadRegistry()}>
                    <RefreshCwIcon className="size-4" />
                    {tx("刷新", "Refresh")}
                  </Button>
                </div>
              </div>
            </CardHeader>
            <CardContent className="h-full min-h-0 p-4">
              <div className="h-full min-h-[320px] overflow-auto rounded-lg border">
                <Table>
                  <TableHeader className="sticky top-0 z-10 bg-background">
                    <TableRow>
                      <TableHead>{tx("插件", "Plugin")}</TableHead>
                      <TableHead className="w-40">{tx("注册源", "Source")}</TableHead>
                      <TableHead className="w-28">{tx("信任", "Trust")}</TableHead>
                      <TableHead className="w-28">{tx("状态", "Status")}</TableHead>
                      <TableHead className="w-44">{tx("清单摘要", "Digest")}</TableHead>
                      <TableHead className="w-40">{tx("更新时间", "Updated")}</TableHead>
                      <TableHead className="w-56 text-right">{tx("操作", "Actions")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {registryLoading ? (
                      <TableRow>
                        <TableCell colSpan={7} className="h-32 text-center text-muted-foreground">
                          {tx("加载中…", "Loading…")}
                        </TableCell>
                      </TableRow>
                    ) : filteredCatalog.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={7} className="h-40 text-center text-muted-foreground">
                          {catalog.length === 0
                            ? tx(
                                "还没有同步任何目录，请先添加注册源并同步索引。",
                                "No catalog entries yet. Add a source and sync its index first.",
                              )
                            : tx("当前筛选条件下没有条目", "No entries match this filter")}
                        </TableCell>
                      </TableRow>
                    ) : (
                      filteredCatalog.map((entry) => (
                        <TableRow key={entry.id}>
                          <TableCell>
                            <div className="flex max-w-[320px] flex-col gap-1">
                              <div className="flex items-center gap-2">
                                <PuzzleIcon className="size-4 shrink-0 text-primary" />
                                <span className="truncate font-medium">{entry.name}</span>
                              </div>
                              <span className="font-mono text-[10px] text-muted-foreground">
                                {entry.slug}@{entry.version}
                              </span>
                              {entry.description ? (
                                <span className="line-clamp-1 text-xs text-muted-foreground">{entry.description}</span>
                              ) : null}
                            </div>
                          </TableCell>
                          <TableCell className="truncate text-xs">
                            {entry.source_name || `#${entry.source_id}`}
                          </TableCell>
                          <TableCell>{trustBadge(entry)}</TableCell>
                          <TableCell>{catalogStatusBadge(entry.status)}</TableCell>
                          <TableCell
                            className="max-w-[180px] truncate font-mono text-[10px] text-muted-foreground"
                            title={entry.manifest_sha256}
                          >
                            {entry.manifest_sha256.slice(0, 16)}…
                          </TableCell>
                          <TableCell className="text-xs text-muted-foreground">{fmtTime(entry.updated_at)}</TableCell>
                          <TableCell>
                            <div className="flex justify-end gap-1">
                              <Button size="sm" variant="ghost" className="h-7 px-2" onClick={() => openReview(entry)}>
                                {entry.status === "pending" ? (
                                  <ShieldCheckIcon className="size-3.5" />
                                ) : (
                                  <PencilIcon className="size-3.5" />
                                )}
                                {tx("审核", "Review")}
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                className="h-7 px-2"
                                onClick={() => openInstall(entry)}
                                disabled={entry.status !== "approved" && entry.status !== "installed"}
                              >
                                <DownloadIcon className="size-3.5" />
                                {entry.status === "installed" ? tx("重装", "Reinstall") : tx("安装", "Install")}
                              </Button>
                              <Button
                                size="icon"
                                variant="ghost"
                                className="size-7"
                                title={tx("撤销此版本", "Revoke this version")}
                                onClick={() => openRevoke(entry)}
                              >
                                <BanIcon className="size-3.5" />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="sources" className="m-0 flex min-h-0 flex-1 flex-col">
          <Card className="min-h-0 flex-1 overflow-hidden">
            <CardHeader className="gap-1 border-b px-4 py-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <CardTitle className="text-sm">{tx("注册源", "Registry sources")}</CardTitle>
                  <CardDescription className="text-xs">
                    {tx(
                      "仅支持管理员配置的 HTTPS 签名索引；不会连接匿名公共市场，也不会下载可执行代码。",
                      "Only administrator-configured signed HTTPS indexes are supported. No anonymous public market and no executable downloads.",
                    )}
                  </CardDescription>
                </div>
                <Button size="sm" onClick={() => openSource()}>
                  <PlusIcon className="size-4" />
                  {tx("新增注册源", "Add source")}
                </Button>
              </div>
            </CardHeader>
            <CardContent className="h-full min-h-0 p-4">
              <div className="h-full min-h-[320px] overflow-auto rounded-lg border">
                <Table>
                  <TableHeader className="sticky top-0 z-10 bg-background">
                    <TableRow>
                      <TableHead>{tx("名称", "Name")}</TableHead>
                      <TableHead>{tx("索引 / 撤销地址", "Index / revocation URL")}</TableHead>
                      <TableHead className="w-48">{tx("自动同步", "Schedule")}</TableHead>
                      <TableHead className="w-44">{tx("策略", "Policy")}</TableHead>
                      <TableHead className="w-44">{tx("最近同步", "Last sync")}</TableHead>
                      <TableHead className="w-56 text-right">{tx("操作", "Actions")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {registryLoading ? (
                      <TableRow>
                        <TableCell colSpan={6} className="h-32 text-center text-muted-foreground">
                          {tx("加载中…", "Loading…")}
                        </TableCell>
                      </TableRow>
                    ) : sources.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={6} className="h-40 text-center">
                          <div className="flex flex-col items-center gap-2 text-muted-foreground">
                            <GlobeIcon className="size-8 opacity-40" />
                            <span>{tx("还没有配置注册源", "No registry sources configured")}</span>
                            <Button size="sm" variant="outline" onClick={() => openSource()}>
                              <PlusIcon className="size-4" />
                              {tx("新增第一个注册源", "Add the first source")}
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ) : (
                      sources.map((source) => (
                        <TableRow key={source.id}>
                          <TableCell>
                            <div className="flex flex-col gap-1">
                              <div className="flex items-center gap-2">
                                <ServerIcon className="size-4 text-primary" />
                                <span className="font-medium">{source.name}</span>
                                <Badge
                                  variant={source.enabled ? "default" : "secondary"}
                                  className="text-[9px] font-normal"
                                >
                                  {source.enabled ? tx("启用", "Enabled") : tx("停用", "Disabled")}
                                </Badge>
                              </div>
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="max-w-[420px] space-y-1 font-mono text-[10px] text-muted-foreground">
                              <div className="truncate" title={source.index_url}>
                                {source.index_url}
                              </div>
                              <div className="truncate" title={source.revocation_url}>
                                {source.revocation_url || tx("未配置撤销地址", "No revocation URL")}
                              </div>
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="space-y-1">
                              <div className="text-xs font-medium">
                                {syncIntervalLabel(source.sync_interval_minutes)}
                              </div>
                              <div className="text-[10px] text-muted-foreground">
                                {source.enabled && source.sync_interval_minutes > 0
                                  ? tx(`下次 ${fmtTime(source.next_sync_at)}`, `Next ${fmtTime(source.next_sync_at)}`)
                                  : tx("不会自动同步", "No automatic sync")}
                              </div>
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-wrap gap-1">
                              {source.require_signature ? (
                                <Badge variant="outline" className="text-[9px] font-normal">
                                  {tx("强制签名", "Signed")}
                                </Badge>
                              ) : null}
                              {source.auto_approve ? (
                                <Badge variant="outline" className="text-[9px] font-normal">
                                  {tx("自动批准签名条目", "Auto-approve signed")}
                                </Badge>
                              ) : null}
                              {source.allow_http ? (
                                <Badge variant="destructive" className="text-[9px] font-normal">
                                  {tx("允许 HTTP", "HTTP")}
                                </Badge>
                              ) : null}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="space-y-1">
                              <div className="flex items-center gap-1.5">
                                {source.last_status === "success" ? (
                                  <Badge
                                    variant="outline"
                                    className="border-emerald-500/40 text-[9px] font-normal text-emerald-600 dark:text-emerald-400"
                                  >
                                    {tx("成功", "Success")}
                                  </Badge>
                                ) : source.last_status === "failed" ? (
                                  <Badge variant="destructive" className="text-[9px] font-normal">
                                    {tx("失败", "Failed")}
                                  </Badge>
                                ) : (
                                  <Badge variant="secondary" className="text-[9px] font-normal">
                                    {tx("未运行", "Not run")}
                                  </Badge>
                                )}
                                <span className="text-[10px] text-muted-foreground">
                                  {fmtTime(source.last_attempt_at ?? source.last_synced_at)}
                                </span>
                              </div>
                              {source.last_error ? (
                                <div
                                  className="max-w-[260px] truncate text-[10px] text-destructive"
                                  title={source.last_error}
                                >
                                  {source.last_error}
                                </div>
                              ) : source.last_synced_at ? (
                                <div className="text-[10px] text-muted-foreground">
                                  {tx(
                                    `索引成功于 ${fmtTime(source.last_synced_at)}`,
                                    `Index synced ${fmtTime(source.last_synced_at)}`,
                                  )}
                                </div>
                              ) : null}
                            </div>
                          </TableCell>
                          <TableCell>
                            <div className="flex justify-end gap-1">
                              <Button
                                size="sm"
                                variant="ghost"
                                className="h-7 px-2"
                                onClick={() => void syncSource(source, "index")}
                                disabled={syncingSource === source.id}
                              >
                                <RefreshCwIcon
                                  className={syncingSource === source.id ? "size-3.5 animate-spin" : "size-3.5"}
                                />
                                {tx("同步索引", "Sync index")}
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                className="h-7 px-2"
                                onClick={() => void syncSource(source, "revocations")}
                                disabled={syncingSource === source.id || !source.revocation_url}
                              >
                                <DownloadIcon className="size-3.5" />
                                {tx("同步撤销", "Sync revocations")}
                              </Button>
                              <Button
                                size="icon"
                                variant="ghost"
                                className="size-7"
                                title={tx("编辑", "Edit")}
                                onClick={() => openSource(source)}
                              >
                                <PencilIcon className="size-3.5" />
                              </Button>
                              <Button
                                size="icon"
                                variant="ghost"
                                className="size-7 text-destructive"
                                title={tx("删除", "Delete")}
                                onClick={() => void deleteSource(source)}
                              >
                                <Trash2Icon className="size-3.5" />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="revocations" className="m-0 flex min-h-0 flex-1 flex-col">
          <Card className="min-h-0 flex-1 overflow-hidden">
            <CardHeader className="gap-1 border-b px-4 py-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <CardTitle className="text-sm">{tx("撤销列表", "Revocations")}</CardTitle>
                  <CardDescription className="text-xs">
                    {tx(
                      "撤销按清单摘要、版本或整个 Slug 生效；匹配的已安装版本会立即禁用，并在每次运行前重新检查。",
                      "Revocations target a digest, version or whole slug. Matching installed versions are disabled immediately and rechecked before every run.",
                    )}
                  </CardDescription>
                </div>
                <Button size="sm" variant="destructive" onClick={() => openRevoke()}>
                  <BanIcon className="size-4" />
                  {tx("本地撤销", "Local revoke")}
                </Button>
              </div>
            </CardHeader>
            <CardContent className="h-full min-h-0 p-4">
              <div className="h-full min-h-[320px] overflow-auto rounded-lg border">
                <Table>
                  <TableHeader className="sticky top-0 z-10 bg-background">
                    <TableRow>
                      <TableHead>{tx("目标", "Target")}</TableHead>
                      <TableHead className="w-28">{tx("严重性", "Severity")}</TableHead>
                      <TableHead>{tx("原因", "Reason")}</TableHead>
                      <TableHead className="w-28">{tx("来源", "Source")}</TableHead>
                      <TableHead className="w-40">{tx("时间", "Created")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {registryLoading ? (
                      <TableRow>
                        <TableCell colSpan={5} className="h-32 text-center text-muted-foreground">
                          {tx("加载中…", "Loading…")}
                        </TableCell>
                      </TableRow>
                    ) : revocations.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={5} className="h-40 text-center text-muted-foreground">
                          {tx("没有撤销记录", "No revocations")}
                        </TableCell>
                      </TableRow>
                    ) : (
                      revocations.map((item) => (
                        <TableRow key={item.id}>
                          <TableCell>
                            <div className="flex flex-col gap-1">
                              <span className="font-mono text-xs">{item.slug || "—"}</span>
                              <span className="font-mono text-[10px] text-muted-foreground">
                                {item.version ? `@${item.version}` : tx("全部版本", "all versions")}
                                {item.manifest_sha256 ? ` · ${item.manifest_sha256.slice(0, 12)}…` : ""}
                              </span>
                            </div>
                          </TableCell>
                          <TableCell>{severityBadge(item.severity)}</TableCell>
                          <TableCell className="max-w-[420px] text-xs">{item.reason}</TableCell>
                          <TableCell>
                            <Badge
                              variant={item.source_kind === "registry" ? "outline" : "secondary"}
                              className="text-[9px] font-normal"
                            >
                              {item.source_kind === "registry" ? tx("注册源", "Registry") : tx("本地", "Local")}
                            </Badge>
                          </TableCell>
                          <TableCell className="text-xs text-muted-foreground">{fmtTime(item.created_at)}</TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <Dialog open={importOpen} onOpenChange={setImportOpen}>
        <DialogContent className="flex max-h-[90dvh] flex-col overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{tx("导入采集插件", "Import collector plugin")}</DialogTitle>
            <DialogDescription>
              {tx(
                "导入的是数据清单，不是可执行代码。服务端会在每次运行前重新校验签名、白名单和上限。",
                "The imported artifact is data, not code. Signature, allowlist and limits are revalidated before every run.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="grid min-h-0 flex-1 gap-4 overflow-auto py-1 md:grid-cols-[minmax(0,1fr)_280px]">
            <div className="flex min-h-[320px] flex-col gap-2">
              <div className="flex items-center justify-between">
                <Label htmlFor="collector-manifest">{tx("清单 JSON", "Manifest JSON")}</Label>
                <div className="flex items-center gap-2">
                  <input
                    ref={fileInput}
                    type="file"
                    accept=".json,application/json"
                    className="hidden"
                    onChange={(event) => void chooseFile(event.target.files?.[0] ?? null)}
                  />
                  <Button size="sm" variant="outline" className="h-7" onClick={() => fileInput.current?.click()}>
                    <FileJsonIcon className="size-3.5" />
                    {tx("选择文件", "Choose file")}
                  </Button>
                </div>
              </div>
              <Textarea
                id="collector-manifest"
                value={manifestText}
                onChange={(event) => setManifestText(event.target.value)}
                placeholder={
                  '{\n  "schema": "suncrow.collector/v1",\n  "slug": "example-feed",\n  "name": "Example Feed",\n  ...\n}'
                }
                className="min-h-[300px] flex-1 resize-none font-mono text-xs"
                spellCheck={false}
              />
            </div>
            <div className="flex flex-col gap-4">
              <div className="rounded-lg border bg-muted/30 p-3 text-xs">
                <div className="mb-2 flex items-center gap-2 font-medium">
                  <FileJsonIcon className="size-4" />
                  {tx("清单摘要", "Manifest summary")}
                </div>
                {manifestPreview ? (
                  <div className="space-y-1 text-muted-foreground">
                    <div className="text-foreground">{manifestPreview.name || "—"}</div>
                    <div className="font-mono">
                      {manifestPreview.slug || "—"}@{manifestPreview.version || "—"}
                    </div>
                    <div>{manifestPreview.license || tx("未声明许可证", "No license declared")}</div>
                  </div>
                ) : (
                  <div className="text-muted-foreground">
                    {manifestText.trim()
                      ? tx("JSON 尚未通过解析", "JSON is not valid yet")
                      : tx("粘贴或选择插件清单", "Paste or choose a manifest")}
                  </div>
                )}
              </div>
              <div className="space-y-2">
                <Label htmlFor="collector-signature">{tx("签名（可选）", "Signature (optional)")}</Label>
                <Textarea
                  id="collector-signature"
                  value={signature}
                  onChange={(event) => setSignature(event.target.value)}
                  className="min-h-20 resize-none font-mono text-[11px]"
                  placeholder="base64 Ed25519 signature"
                  spellCheck={false}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="collector-key">{tx("签名 Key ID", "Signing key ID")}</Label>
                {keys.length ? (
                  <NativeSelect value={keyID} onChange={(event) => setKeyID(event.target.value)} className="w-full">
                    <NativeSelectOption value="">{tx("选择已登记密钥", "Choose a registered key")}</NativeSelectOption>
                    {keys.map((key) => (
                      <NativeSelectOption key={key.key_id} value={key.key_id}>
                        {key.key_id}
                        {key.label ? ` · ${key.label}` : ""}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                ) : (
                  <Input
                    id="collector-key"
                    value={keyID}
                    onChange={(event) => setKeyID(event.target.value)}
                    placeholder="key-id"
                  />
                )}
              </div>
              <label className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/5 p-3 text-xs">
                <Checkbox
                  checked={ackUnsigned}
                  onCheckedChange={(checked) => setAckUnsigned(checked === true)}
                  className="mt-0.5"
                />
                <span>
                  <span className="block font-medium">{tx("允许未签名插件", "Allow unsigned plugin")}</span>
                  <span className="text-muted-foreground">
                    {tx(
                      "仅用于本地开发。导入后保持禁用，启用前请检查来源和出网白名单。",
                      "Local development only. It stays disabled; review its source and egress allowlist before enabling.",
                    )}
                  </span>
                </span>
              </label>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setImportOpen(false)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button onClick={() => void importPlugin()} disabled={importing || !manifestText.trim()}>
              <UploadIcon className="size-4" />
              {importing ? tx("导入中…", "Importing…") : tx("导入", "Import")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={!!runTarget}
        onOpenChange={(open) => {
          if (!open) {
            setRunTarget(null);
            setResult(null);
          }
        }}
      >
        <DialogContent className="flex max-h-[90dvh] flex-col overflow-hidden sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>{tx("运行采集插件", "Run collector plugin")}</DialogTitle>
            <DialogDescription>
              {runTarget?.name} · {runTarget?.slug}@{runTarget?.version}
            </DialogDescription>
          </DialogHeader>
          <div className="grid min-h-0 flex-1 gap-4 overflow-auto md:grid-cols-[300px_minmax(0,1fr)]">
            <div className="space-y-4">
              <div className="space-y-2">
                <Label>{tx("目标企业", "Company")}</Label>
                <NativeSelect
                  value={companyID}
                  onChange={(event) => setCompanyID(event.target.value)}
                  className="w-full"
                >
                  {companies.map((company) => (
                    <NativeSelectOption key={company.id} value={String(company.id)}>
                      {company.name}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </div>
              <div className="space-y-2">
                <Label htmlFor="collector-targets">{tx("目标（每行一个）", "Targets (one per line)")}</Label>
                <Textarea
                  id="collector-targets"
                  value={targetsText}
                  onChange={(event) => setTargetsText(event.target.value)}
                  placeholder={"example.com\nopen.example.com\n203.0.113.10"}
                  className="min-h-44 resize-none font-mono text-xs"
                  spellCheck={false}
                />
              </div>
              <label className="flex items-start gap-2 rounded-lg border p-3 text-xs">
                <Checkbox
                  checked={dryRun}
                  onCheckedChange={(checked) => setDryRun(checked === true)}
                  className="mt-0.5"
                />
                <span>
                  <span className="block font-medium">{tx("试运行", "Dry run")}</span>
                  <span className="text-muted-foreground">
                    {tx(
                      "只请求并展示映射结果，不写入资产。未启用插件只能试运行。",
                      "Fetch and preview mapped rows without writing assets. Disabled plugins can only dry-run.",
                    )}
                  </span>
                </span>
              </label>
              <Button onClick={() => void executeRun()} disabled={running} className="w-full">
                <PlayIcon className="size-4" />
                {running
                  ? tx("执行中…", "Running…")
                  : dryRun
                    ? tx("开始试运行", "Start dry run")
                    : tx("正式运行并导入资产", "Run and import assets")}
              </Button>
            </div>
            <div className="min-h-0 rounded-lg border">
              <div className="flex items-center justify-between border-b px-3 py-2">
                <div className="text-sm font-medium">{tx("运行结果", "Run result")}</div>
                {result ? (
                  <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    <span>
                      {tx("目标", "Targets")} {result.targets}
                    </span>
                    <span>
                      {tx("导入", "Imported")} {result.imported}
                    </span>
                    <span>
                      {tx("跳过", "Skipped")} {result.skipped}
                    </span>
                  </div>
                ) : null}
              </div>
              {!result ? (
                <div className="flex h-full min-h-[280px] items-center justify-center p-6 text-center text-sm text-muted-foreground">
                  {tx(
                    "运行后将在这里展示映射后的资产预览和错误摘要。",
                    "Mapped asset rows and errors will appear here after the run.",
                  )}
                </div>
              ) : (
                <Tabs defaultValue="rows" className="flex h-full min-h-0 flex-col">
                  <div className="border-b px-3 py-2">
                    <TabsList>
                      <TabsTrigger value="rows">
                        {tx("结果预览", "Rows")}
                        <Badge variant="secondary" className="ml-1.5 h-5 px-1.5 text-[10px]">
                          {result.rows?.length ?? 0}
                        </Badge>
                      </TabsTrigger>
                      <TabsTrigger value="errors">
                        {tx("错误", "Errors")}
                        <Badge variant="secondary" className="ml-1.5 h-5 px-1.5 text-[10px]">
                          {result.errors?.length ?? 0}
                        </Badge>
                      </TabsTrigger>
                    </TabsList>
                  </div>
                  <TabsContent value="rows" className="m-0 min-h-0 flex-1 overflow-auto">
                    {result.rows?.length ? (
                      <Table>
                        <TableHeader className="sticky top-0 bg-background">
                          <TableRow>
                            {Object.keys(result.rows[0]).map((key) => (
                              <TableHead key={key}>{key}</TableHead>
                            ))}
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {result.rows.slice(0, 200).map((row, index) => (
                            <TableRow key={index}>
                              {Object.keys(result.rows?.[0] ?? {}).map((key) => (
                                <TableCell key={key} className="max-w-[260px] truncate font-mono text-[11px]">
                                  {row[key] ?? ""}
                                </TableCell>
                              ))}
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    ) : (
                      <div className="flex h-full min-h-40 items-center justify-center text-sm text-muted-foreground">
                        {tx("没有可展示的映射结果", "No mapped rows returned")}
                      </div>
                    )}
                  </TabsContent>
                  <TabsContent value="errors" className="m-0 min-h-0 flex-1 overflow-auto p-3">
                    {result.errors?.length ? (
                      <div className="space-y-2">
                        {result.errors.map((error, index) => (
                          <div
                            key={index}
                            className="rounded-md border border-destructive/30 bg-destructive/5 p-2 font-mono text-[11px] text-destructive"
                          >
                            {error}
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div className="flex h-full min-h-40 items-center justify-center text-sm text-muted-foreground">
                        {tx("没有错误", "No errors")}
                      </div>
                    )}
                  </TabsContent>
                </Tabs>
              )}
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRunTarget(null)}>
              {tx("关闭", "Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!historyTarget} onOpenChange={(open) => !open && setHistoryTarget(null)}>
        <DialogContent className="flex max-h-[88dvh] flex-col overflow-hidden sm:max-w-5xl">
          <DialogHeader>
            <DialogTitle>{tx("运行记录", "Run history")}</DialogTitle>
            <DialogDescription>
              {historyTarget?.name} · {historyTarget?.slug}@{historyTarget?.version}
            </DialogDescription>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-auto rounded-lg border">
            <Table>
              <TableHeader className="sticky top-0 bg-background">
                <TableRow>
                  <TableHead className="w-24">{tx("状态", "Status")}</TableHead>
                  <TableHead className="w-24 text-right">{tx("目标", "Targets")}</TableHead>
                  <TableHead className="w-24 text-right">{tx("导入", "Imported")}</TableHead>
                  <TableHead className="w-24 text-right">{tx("跳过", "Skipped")}</TableHead>
                  <TableHead className="w-44">{tx("开始", "Started")}</TableHead>
                  <TableHead className="w-44">{tx("结束", "Finished")}</TableHead>
                  <TableHead>{tx("错误", "Error")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {historyLoading ? (
                  <TableRow>
                    <TableCell colSpan={7} className="h-28 text-center text-muted-foreground">
                      {tx("加载中…", "Loading…")}
                    </TableCell>
                  </TableRow>
                ) : history.length ? (
                  history.map((run) => (
                    <TableRow key={run.id}>
                      <TableCell>{runBadge(run.status)}</TableCell>
                      <TableCell className="text-right tabular-nums">{run.targets}</TableCell>
                      <TableCell className="text-right tabular-nums">{run.imported}</TableCell>
                      <TableCell className="text-right tabular-nums">{run.skipped}</TableCell>
                      <TableCell className="text-xs">{fmtTime(run.started_at)}</TableCell>
                      <TableCell className="text-xs">{fmtTime(run.finished_at)}</TableCell>
                      <TableCell className="max-w-[360px] truncate text-xs text-destructive" title={run.error}>
                        {run.error || "—"}
                      </TableCell>
                    </TableRow>
                  ))
                ) : (
                  <TableRow>
                    <TableCell colSpan={7} className="h-32 text-center text-muted-foreground">
                      {tx("还没有正式运行记录", "No formal runs yet")}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setHistoryTarget(null)}>
              {tx("关闭", "Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={!!credentialTarget}
        onOpenChange={(open) => {
          if (!open) {
            setCredentialTarget(null);
            setCredentialMeta(null);
          }
        }}
      >
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{tx("插件凭据", "Plugin credentials")}</DialogTitle>
            <DialogDescription>
              {credentialTarget?.name} ·{" "}
              {tx(
                "凭据只加密保存在服务端，接口和清单都不会返回明文。留空的字段保持原值。",
                "Credentials are encrypted server-side and never returned in plaintext. Blank fields keep their current value.",
              )}
            </DialogDescription>
          </DialogHeader>
          {credentialLoading ? (
            <div className="flex h-48 items-center justify-center text-sm text-muted-foreground">
              {tx("加载中…", "Loading…")}
            </div>
          ) : (
            <div className="space-y-4 py-1">
              <div className="rounded-lg border bg-muted/30 p-3">
                <div className="mb-2 text-xs font-medium">
                  {tx("清单请求的 Header", "Headers requested by the manifest")}
                </div>
                <div className="space-y-1.5">
                  {(credentialTarget ? requiredCredentialHeaders(credentialTarget) : []).map((credential) => (
                    <div
                      key={credential.header}
                      className="flex items-center justify-between gap-3 font-mono text-[11px]"
                    >
                      <span className="truncate">{credential.header}</span>
                      <span className="shrink-0 text-muted-foreground">
                        {credential.prefix ? `${JSON.stringify(credential.prefix)} + ` : ""}
                        {credential.secret}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <span className="text-muted-foreground">{tx("已配置字段", "Configured fields")}:</span>
                {credentialMeta?.fields.length ? (
                  credentialMeta.fields.map((field) => (
                    <Badge key={field} variant="secondary" className="font-mono text-[10px] font-normal">
                      {field}
                    </Badge>
                  ))
                ) : (
                  <Badge variant="outline" className="font-normal">
                    {tx("尚未配置", "Not configured")}
                  </Badge>
                )}
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                {Object.keys(credentialValues)
                  .sort()
                  .map((name) => (
                    <div key={name} className="space-y-2">
                      <Label htmlFor={`credential-${name}`} className="font-mono text-xs">
                        {name}
                      </Label>
                      <Input
                        id={`credential-${name}`}
                        type="password"
                        autoComplete="new-password"
                        value={credentialValues[name] ?? ""}
                        onChange={(event) =>
                          setCredentialValues((current) => ({ ...current, [name]: event.target.value }))
                        }
                        placeholder={
                          credentialMeta?.fields.includes(name)
                            ? tx("留空保持原值", "Leave blank to keep current value")
                            : tx("输入凭据值", "Enter credential value")
                        }
                      />
                    </div>
                  ))}
              </div>
              {Object.keys(credentialValues).length === 0 ? (
                <div className="rounded-lg border border-dashed p-4 text-center text-xs text-muted-foreground">
                  {tx("该插件没有声明可注入的凭据字段", "This plugin does not declare injectable credential fields")}
                </div>
              ) : null}
            </div>
          )}
          <DialogFooter className="gap-2">
            {credentialMeta ? (
              <Button
                variant="destructive"
                className="mr-auto"
                onClick={() => void deleteCredentials()}
                disabled={savingCredential}
              >
                {tx("删除全部凭据", "Delete all credentials")}
              </Button>
            ) : null}
            <Button variant="outline" onClick={() => setCredentialTarget(null)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button
              onClick={() => void saveCredentials()}
              disabled={savingCredential || credentialLoading || Object.keys(credentialValues).length === 0}
            >
              <KeyRoundIcon className="size-4" />
              {savingCredential ? tx("保存中…", "Saving…") : tx("保存凭据", "Save credentials")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={keysOpen} onOpenChange={setKeysOpen}>
        <DialogContent className="flex max-h-[88dvh] flex-col overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{tx("签名公钥", "Signing keys")}</DialogTitle>
            <DialogDescription>
              {tx(
                "登记 Ed25519 公钥后，已签名插件会在导入和每次运行时重新校验。公钥不是秘密，私钥绝不能上传。",
                "Register Ed25519 public keys for signed manifests. Public keys are safe to store here; never upload a private key.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="grid min-h-0 flex-1 gap-4 overflow-auto md:grid-cols-[320px_minmax(0,1fr)]">
            <div className="space-y-3 rounded-lg border p-3">
              <div className="text-sm font-medium">{tx("登记公钥", "Register public key")}</div>
              <div className="space-y-2">
                <Label htmlFor="key-id">{tx("Key ID", "Key ID")}</Label>
                <Input
                  id="key-id"
                  value={keyIDDraft}
                  onChange={(event) => setKeyIDDraft(event.target.value)}
                  placeholder="release-2026"
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="key-label">{tx("标签（可选）", "Label (optional)")}</Label>
                <Input
                  id="key-label"
                  value={keyLabelDraft}
                  onChange={(event) => setKeyLabelDraft(event.target.value)}
                  placeholder={tx("发布签名密钥", "Release signing key")}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="public-key">{tx("Ed25519 公钥（base64）", "Ed25519 public key (base64)")}</Label>
                <Textarea
                  id="public-key"
                  value={publicKeyDraft}
                  onChange={(event) => setPublicKeyDraft(event.target.value)}
                  className="min-h-24 resize-none font-mono text-[11px]"
                  placeholder="MCowBQYDK2VwAyEA..."
                  spellCheck={false}
                />
              </div>
              <Button onClick={() => void registerKey()} disabled={savingKey} className="w-full">
                <KeyRoundIcon className="size-4" />
                {savingKey ? tx("保存中…", "Saving…") : tx("登记公钥", "Register key")}
              </Button>
            </div>
            <div className="min-h-0 rounded-lg border">
              <div className="border-b px-3 py-2 text-sm font-medium">{tx("已登记密钥", "Registered keys")}</div>
              <div className="max-h-[420px] overflow-auto">
                {keys.length ? (
                  <div className="divide-y">
                    {keys.map((key) => (
                      <div key={key.key_id} className="space-y-1 p-3">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-mono text-xs font-medium">{key.key_id}</span>
                          <span className="text-[10px] text-muted-foreground">{fmtTime(key.created_at)}</span>
                        </div>
                        <div className="text-xs text-muted-foreground">{key.label || "—"}</div>
                        <div className="break-all font-mono text-[10px] text-muted-foreground">{key.public_key}</div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="flex h-40 items-center justify-center text-sm text-muted-foreground">
                    {tx("还没有登记签名公钥", "No signing keys registered")}
                  </div>
                )}
              </div>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setKeysOpen(false)}>
              {tx("关闭", "Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={sourceOpen} onOpenChange={setSourceOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {editingSource ? tx("编辑注册源", "Edit registry source") : tx("新增注册源", "Add registry source")}
            </DialogTitle>
            <DialogDescription>
              {tx(
                "注册源是管理员配置的签名索引。索引和撤销文档都必须由已登记的 Ed25519 公钥签名。",
                "A registry source is an administrator-configured signed index. Both index and revocation documents must be signed by a registered Ed25519 key.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-1 sm:grid-cols-2">
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="source-name">{tx("名称", "Name")}</Label>
              <Input
                id="source-name"
                value={sourceName}
                onChange={(event) => setSourceName(event.target.value)}
                placeholder={tx("内部采集器仓库", "Internal collector registry")}
              />
            </div>
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="source-index">{tx("索引地址", "Index URL")}</Label>
              <Input
                id="source-index"
                value={sourceIndexURL}
                onChange={(event) => setSourceIndexURL(event.target.value)}
                placeholder="https://registry.example.com/collectors/index.json"
                className="font-mono text-xs"
              />
            </div>
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="source-revocations">{tx("撤销地址（可选）", "Revocation URL (optional)")}</Label>
              <Input
                id="source-revocations"
                value={sourceRevocationURL}
                onChange={(event) => setSourceRevocationURL(event.target.value)}
                placeholder="https://registry.example.com/collectors/revocations.json"
                className="font-mono text-xs"
              />
            </div>
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="source-sync-interval">{tx("自动同步周期", "Automatic sync interval")}</Label>
              <NativeSelect
                id="source-sync-interval"
                value={sourceSyncIntervalMinutes}
                onChange={(event) => setSourceSyncIntervalMinutes(event.target.value)}
                className="w-full"
              >
                <NativeSelectOption value="0">{tx("仅手动同步", "Manual only")}</NativeSelectOption>
                <NativeSelectOption value="60">{tx("每 1 小时", "Every hour")}</NativeSelectOption>
                <NativeSelectOption value="360">{tx("每 6 小时", "Every 6 hours")}</NativeSelectOption>
                <NativeSelectOption value="720">{tx("每 12 小时", "Every 12 hours")}</NativeSelectOption>
                <NativeSelectOption value="1440">{tx("每天", "Daily")}</NativeSelectOption>
                <NativeSelectOption value="10080">{tx("每周", "Weekly")}</NativeSelectOption>
                {!["0", "60", "360", "720", "1440", "10080"].includes(sourceSyncIntervalMinutes) ? (
                  <NativeSelectOption value={sourceSyncIntervalMinutes}>
                    {syncIntervalLabel(Number(sourceSyncIntervalMinutes) || 0)}
                  </NativeSelectOption>
                ) : null}
              </NativeSelect>
              <p className="text-[11px] text-muted-foreground">
                {tx(
                  "自动同步会刷新插件索引和撤销列表；手动同步按钮始终保留。",
                  "Automatic sync refreshes both the plugin index and revocations. Manual sync remains available.",
                )}
              </p>
            </div>
            <label className="flex items-start gap-2 rounded-lg border p-3 text-xs">
              <Checkbox
                checked={sourceRequireSignature}
                onCheckedChange={(checked) => setSourceRequireSignature(checked === true)}
                className="mt-0.5"
              />
              <span>
                <span className="block font-medium">{tx("强制签名", "Require signature")}</span>
                <span className="text-muted-foreground">
                  {tx("索引、条目和撤销列表都必须验证签名。", "Verify the index, entries and revocation list.")}
                </span>
              </span>
            </label>
            <label className="flex items-start gap-2 rounded-lg border p-3 text-xs">
              <Checkbox
                checked={sourceAutoApprove}
                onCheckedChange={(checked) => setSourceAutoApprove(checked === true)}
                className="mt-0.5"
              />
              <span>
                <span className="block font-medium">{tx("自动批准", "Auto-approve")}</span>
                <span className="text-muted-foreground">
                  {tx("仅当索引和条目均已签名时生效。", "Only applies when both the envelope and entry are signed.")}
                </span>
              </span>
            </label>
            <label className="flex items-start gap-2 rounded-lg border p-3 text-xs">
              <Checkbox
                checked={sourceAllowHTTP}
                onCheckedChange={(checked) => setSourceAllowHTTP(checked === true)}
                className="mt-0.5"
              />
              <span>
                <span className="block font-medium">{tx("允许 HTTP", "Allow HTTP")}</span>
                <span className="text-muted-foreground">
                  {tx("仅建议用于隔离的内网测试源。", "Only for isolated internal test sources.")}
                </span>
              </span>
            </label>
            <label className="flex items-start gap-2 rounded-lg border p-3 text-xs">
              <Checkbox
                checked={sourceEnabled}
                onCheckedChange={(checked) => setSourceEnabled(checked === true)}
                className="mt-0.5"
              />
              <span>
                <span className="block font-medium">{tx("启用同步", "Enable syncing")}</span>
                <span className="text-muted-foreground">
                  {tx("停用后保留已有目录和撤销记录。", "Existing catalog and revocations remain when disabled.")}
                </span>
              </span>
            </label>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setSourceOpen(false)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button onClick={() => void saveSource()} disabled={savingSource}>
              <ServerIcon className="size-4" />
              {savingSource ? tx("保存中…", "Saving…") : tx("保存", "Save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!reviewEntry} onOpenChange={(open) => !open && setReviewEntry(null)}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{tx("审核目录条目", "Review catalog entry")}</DialogTitle>
            <DialogDescription>
              {reviewEntry ? `${reviewEntry.name} · ${reviewEntry.slug}@${reviewEntry.version}` : ""}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-1">
            <div className="grid gap-2 rounded-lg border bg-muted/30 p-3 text-xs sm:grid-cols-2">
              <div>
                <span className="text-muted-foreground">{tx("来源", "Source")}: </span>
                {reviewEntry?.source_name || "—"}
              </div>
              <div>
                <span className="text-muted-foreground">{tx("信任", "Trust")}: </span>
                {reviewEntry?.trust || "—"}
              </div>
              <div className="sm:col-span-2 break-all font-mono text-[10px]">
                <span className="text-muted-foreground">{tx("摘要", "Digest")}: </span>
                {reviewEntry?.manifest_sha256 || "—"}
              </div>
            </div>
            <div className="space-y-2">
              <Label htmlFor="review-note">{tx("审核备注", "Review note")}</Label>
              <Textarea
                id="review-note"
                value={reviewNote}
                onChange={(event) => setReviewNote(event.target.value)}
                className="min-h-24 resize-none"
                placeholder={tx("记录批准或拒绝的原因", "Record why this entry is approved or rejected")}
              />
            </div>
          </div>
          <DialogFooter className="gap-2">
            <Button variant="destructive" onClick={() => void reviewCatalog(false)} disabled={reviewing}>
              <XIcon className="size-4" />
              {tx("拒绝", "Reject")}
            </Button>
            <Button onClick={() => void reviewCatalog(true)} disabled={reviewing}>
              <CheckIcon className="size-4" />
              {reviewing ? tx("提交中…", "Submitting…") : tx("批准", "Approve")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!installEntry} onOpenChange={(open) => !open && setInstallEntry(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{tx("安装目录插件", "Install catalog plugin")}</DialogTitle>
            <DialogDescription>
              {installEntry ? `${installEntry.name} · ${installEntry.slug}@${installEntry.version}` : ""}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-1">
            <div className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
              {tx(
                "安装会再次校验清单摘要、签名和撤销列表。默认只安装不启用，方便先试运行。",
                "Installation rechecks the manifest digest, signature and revocations. It stays disabled by default so you can dry-run first.",
              )}
            </div>
            <label className="flex items-start gap-2 rounded-lg border p-3 text-xs">
              <Checkbox
                checked={installEnable}
                onCheckedChange={(checked) => setInstallEnable(checked === true)}
                className="mt-0.5"
              />
              <span>
                <span className="block font-medium">{tx("安装后立即启用", "Enable after install")}</span>
                <span className="text-muted-foreground">
                  {tx(
                    "同一 Slug 的其他已启用版本会被自动禁用。",
                    "Other enabled versions of the same slug will be disabled.",
                  )}
                </span>
              </span>
            </label>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setInstallEntry(null)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button onClick={() => void installCatalog()} disabled={installing}>
              <DownloadIcon className="size-4" />
              {installing ? tx("安装中…", "Installing…") : tx("安装", "Install")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={revokeOpen} onOpenChange={setRevokeOpen}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{tx("撤销插件版本", "Revoke plugin version")}</DialogTitle>
            <DialogDescription>
              {tx(
                "撤销立即生效：匹配的已安装插件会被禁用，后续导入、安装和运行都会被拒绝。",
                "Revocation is immediate: matching installed plugins are disabled, and future imports, installs and runs are rejected.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-1 sm:grid-cols-2">
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="revoke-slug">Slug</Label>
              <Input
                id="revoke-slug"
                value={revokeSlug}
                onChange={(event) => setRevokeSlug(event.target.value)}
                className="font-mono text-xs"
                placeholder="example-feed"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="revoke-version">{tx("版本（可选）", "Version (optional)")}</Label>
              <Input
                id="revoke-version"
                value={revokeVersion}
                onChange={(event) => setRevokeVersion(event.target.value)}
                className="font-mono text-xs"
                placeholder="1.2.3"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="revoke-severity">{tx("严重性", "Severity")}</Label>
              <NativeSelect
                id="revoke-severity"
                value={revokeSeverity}
                onChange={(event) => setRevokeSeverity(event.target.value)}
                className="w-full"
              >
                <NativeSelectOption value="critical">Critical</NativeSelectOption>
                <NativeSelectOption value="high">High</NativeSelectOption>
                <NativeSelectOption value="medium">Medium</NativeSelectOption>
                <NativeSelectOption value="low">Low</NativeSelectOption>
              </NativeSelect>
            </div>
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="revoke-digest">{tx("清单摘要（可选）", "Manifest digest (optional)")}</Label>
              <Input
                id="revoke-digest"
                value={revokeDigest}
                onChange={(event) => setRevokeDigest(event.target.value)}
                className="font-mono text-[11px]"
                placeholder="64 hex characters"
              />
            </div>
            <div className="space-y-2 sm:col-span-2">
              <Label htmlFor="revoke-reason">{tx("原因", "Reason")}</Label>
              <Textarea
                id="revoke-reason"
                value={revokeReason}
                onChange={(event) => setRevokeReason(event.target.value)}
                className="min-h-20 resize-none"
                placeholder={tx("说明为什么必须立即停止该版本", "Explain why this version must stop immediately")}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRevokeOpen(false)}>
              {tx("取消", "Cancel")}
            </Button>
            <Button variant="destructive" onClick={() => void submitRevoke()} disabled={revoking}>
              <BanIcon className="size-4" />
              {revoking ? tx("提交中…", "Submitting…") : tx("确认撤销", "Revoke")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
