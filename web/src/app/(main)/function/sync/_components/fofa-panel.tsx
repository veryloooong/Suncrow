"use client";

import * as React from "react";

import {
  Building2Icon,
  CheckCircle2Icon,
  ChevronLeftIcon,
  ChevronRightIcon,
  Clock3Icon,
  CopyIcon,
  DatabaseIcon,
  DownloadIcon,
  FilterIcon,
  GitCompareIcon,
  HistoryIcon,
  KeyRoundIcon,
  Loader2Icon,
  PencilIcon,
  PlayIcon,
  PlugZapIcon,
  PlusIcon,
  RefreshCwIcon,
  SaveIcon,
  SearchIcon,
  ShieldAlertIcon,
  Trash2Icon,
  UserRoundIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { scopeFromLines } from "@/app/(main)/scan/_components/scan-shared";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type {
  AssetSourceAccount,
  AssetSourceConfig,
  AssetSourceDiffItem,
  AssetSourceImportResult,
  AssetSourceQuery,
  AssetSourceRefreshPlan,
  AssetSourceRun,
  AssetSourceRunDiff,
  AssetSourceRunItem,
  Company,
  FofaAccountInfo,
} from "@/lib/types";
import { copyText } from "@/lib/utils";
import { useActiveCompanyID } from "@/stores/company/company-store";

const DEFAULT_FIELDS =
  "host,ip,port,protocol,domain,title,server,icp,link,icon_hash,jarm,cname,country,province,city,os";
const RUN_ITEMS_PAGE = 100;
const SYNC_MAX_ROWS = 5000;
const FIELD_OPTIONS = [
  "host",
  "ip",
  "port",
  "protocol",
  "domain",
  "title",
  "server",
  "icp",
  "link",
  "jarm",
  "cname",
  "country",
  "province",
  "city",
  "os",
  "lastupdatetime",
  "icon_hash",
  "product",
  "product_category",
  "banner",
  "header",
  "cert",
  "fid",
];

export function FofaPanel() {
  const activeCompanyID = useActiveCompanyID();
  const [status, setStatus] = React.useState<AssetSourceConfig | null>(null);
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [queries, setQueries] = React.useState<AssetSourceQuery[]>([]);
  const [runs, setRuns] = React.useState<AssetSourceRun[]>([]);
  const [companyId, setCompanyId] = React.useState(() => (activeCompanyID ? String(activeCompanyID) : ""));
  const [baseURL, setBaseURL] = React.useState("https://fofa.info");
  const [cacheEnabled, setCacheEnabled] = React.useState(true);
  const [cacheTTLSeconds, setCacheTTLSeconds] = React.useState(900);
  const [enabled, setEnabled] = React.useState(false);
  const [queryText, setQueryText] = React.useState("");
  const [fields, setFields] = React.useState(DEFAULT_FIELDS);
  const [page, setPage] = React.useState(1);
  const [pageSize, setPageSize] = React.useState(100);
  const [pages, setPages] = React.useState(3);
  const [full, setFull] = React.useState(false);
  const [queryName, setQueryName] = React.useState("");
  const [busy, setBusy] = React.useState("");
  const [run, setRun] = React.useState<AssetSourceRun | null>(null);
  const [items, setItems] = React.useState<AssetSourceRunItem[]>([]);
  const [itemsTotal, setItemsTotal] = React.useState(0);
  const [itemOffset, setItemOffset] = React.useState(0);
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const [authAction, setAuthAction] = React.useState<null | "sync" | "import-selected" | "import-all">(null);
  const [authChecked, setAuthChecked] = React.useState(false);
  const [importResult, setImportResult] = React.useState<AssetSourceImportResult | null>(null);
  const [scanBusy, setScanBusy] = React.useState(false);
  const [accountInfo, setAccountInfo] = React.useState<FofaAccountInfo | null>(null);
  const [effectiveFields, setEffectiveFields] = React.useState<string[]>([]);
  const [droppedFields, setDroppedFields] = React.useState<string[]>([]);
  const [syncSummary, setSyncSummary] = React.useState<{
    pages: number;
    rows: number;
    total: number;
    truncated: boolean;
    imported?: number;
    skipped?: number;
  } | null>(null);
  const [onlyUnimported, setOnlyUnimported] = React.useState(false);
  const [deleteRunTarget, setDeleteRunTarget] = React.useState<AssetSourceRun | null>(null);
  const [clearHistoryOpen, setClearHistoryOpen] = React.useState(false);
  const [historyBusy, setHistoryBusy] = React.useState(false);

  const refresh = React.useCallback(async () => {
    try {
      const [s, c, q, r] = await Promise.all([
        api.fofaStatus(),
        api.companies(),
        api.fofaQueries(companyId ? Number(companyId) : undefined),
        api.fofaRuns(companyId ? Number(companyId) : undefined),
      ]);
      setStatus(s);
      setBaseURL(s.base_url || "https://fofa.info");
      setAccountInfo(s.last_info ?? null);
      setEnabled(s.enabled);
      setCacheEnabled(s.cache_enabled ?? true);
      setCacheTTLSeconds(s.cache_ttl_seconds ?? 900);
      setCompanies(c);
      setQueries(q.queries ?? []);
      setRuns(r.runs ?? []);
    } catch (e) {
      toast.error(t("Failed to read FOFA status: {error}", { error: (e as Error).message }));
    }
  }, [companyId]);

  React.useEffect(() => {
    void refresh();
  }, [refresh]);

  // Follow the sidebar switcher; the local select still allows a one-off override.
  const lastActiveCompany = React.useRef(activeCompanyID);
  React.useEffect(() => {
    if (lastActiveCompany.current === activeCompanyID) return;
    lastActiveCompany.current = activeCompanyID;
    setCompanyId(activeCompanyID ? String(activeCompanyID) : "");
  }, [activeCompanyID]);

  const configured = !!status?.configured;
  const company = companies.find((c) => String(c.id) === companyId);
  const selectableItems = React.useMemo(() => items.filter((item) => !item.imported), [items]);
  const visibleItems = React.useMemo(
    () => (onlyUnimported ? items.filter((item) => !item.imported) : items),
    [items, onlyUnimported],
  );
  const fieldTokens = React.useMemo(
    () =>
      fields
        .split(",")
        .map((v) => v.trim())
        .filter(Boolean),
    [fields],
  );
  const toggleField = (name: string) => {
    setFields((prev) => {
      const tokens = prev
        .split(",")
        .map((v) => v.trim())
        .filter(Boolean);
      const next = tokens.includes(name) ? tokens.filter((v) => v !== name) : [...tokens, name];
      return next.join(",");
    });
  };

  const loadRun = React.useCallback(async (runID: number, offset = 0) => {
    const [runResult, itemResult] = await Promise.all([
      api.fofaRun(runID),
      api.fofaRunItems(runID, RUN_ITEMS_PAGE, offset),
    ]);
    setRun(runResult.run);
    setItems(itemResult.items ?? []);
    setItemsTotal(itemResult.total ?? 0);
    setItemOffset(offset);
    setSelected(new Set());
    setAuthAction(null);
    setAuthChecked(false);
    setImportResult(null);
  }, []);

  const loadItems = async (runID: number, offset: number) => {
    setBusy("preview");
    try {
      const itemResult = await api.fofaRunItems(runID, RUN_ITEMS_PAGE, offset);
      setItems(itemResult.items ?? []);
      setItemsTotal(itemResult.total ?? 0);
      setItemOffset(offset);
    } catch (e) {
      toast.error(t("Failed to load FOFA run: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const resetPreview = React.useCallback(() => {
    setRun(null);
    setItems([]);
    setItemsTotal(0);
    setItemOffset(0);
    setSelected(new Set());
    setImportResult(null);
    setSyncSummary(null);
    setAuthAction(null);
    setAuthChecked(false);
    setEffectiveFields([]);
    setDroppedFields([]);
    setOnlyUnimported(false);
  }, []);

  const closePreview = React.useCallback(() => {
    resetPreview();
  }, [resetPreview]);

  const saveConfig = async () => {
    setBusy("config");
    try {
      const cfg = await api.fofaConfig({
        enabled,
        base_url: baseURL.trim(),
        cache_enabled: cacheEnabled,
        cache_ttl_seconds: cacheTTLSeconds,
      });
      setStatus(cfg);
      toast.success(t("FOFA settings saved"));
      await refresh();
    } catch (e) {
      toast.error(t("Failed to save FOFA settings: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const testConnection = async () => {
    setBusy("test");
    try {
      const cfg = await api.fofaConfig({
        enabled,
        base_url: baseURL.trim(),
        cache_enabled: cacheEnabled,
        cache_ttl_seconds: cacheTTLSeconds,
      });
      setStatus(cfg);
      const r = await api.fofaTest();
      setAccountInfo(r.info ?? null);
      toast.success(
        t("FOFA connection OK (account {user}, FOFA points {points})", {
          user: r.info?.username ?? "-",
          points: r.info?.fofa_point ?? 0,
        }),
      );
      await refresh();
    } catch (e) {
      toast.error(t("FOFA connection failed: {error}", { error: (e as Error).message }));
      await refresh();
    } finally {
      setBusy("");
    }
  };

  const search = async (queryID?: number, queryOverride?: string, fieldsOverride?: string) => {
    if (!companyId) {
      toast.error(t("Select the target company before searching"));
      return;
    }
    setBusy("search");
    setImportResult(null);
    setSyncSummary(null);
    setAuthAction(null);
    setAuthChecked(false);
    setSelected(new Set());
    try {
      const r = await api.fofaSearch({
        query_id: queryID,
        company_id: Number(companyId),
        query: queryOverride ?? queryText,
        fields: (fieldsOverride ?? fields)
          .split(",")
          .map((v) => v.trim())
          .filter(Boolean),
        page,
        size: pageSize,
        full,
      });
      setRun(r.run);
      setItems(r.items ?? []);
      setItemsTotal(r.stored ?? r.items?.length ?? 0);
      setItemOffset(0);
      setEffectiveFields(r.fields ?? []);
      setDroppedFields(r.dropped_fields ?? []);
      toast.success(t("FOFA returned {count} rows (total {total})", { count: r.items?.length ?? 0, total: r.total }));
      if ((r.dropped_fields ?? []).length > 0) {
        toast.info(
          t("Skipped fields without plan permission: {fields}", {
            fields: (r.dropped_fields ?? []).join(", "),
          }),
        );
      }
      setRuns((prev) => [r.run, ...prev.filter((x) => x.id !== r.run.id)].slice(0, 50));
    } catch (e) {
      toast.error(t("FOFA search failed: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const syncAll = async () => {
    if (!companyId) {
      toast.error(t("Select the target company before searching"));
      return;
    }
    setBusy("sync");
    setImportResult(null);
    setSyncSummary(null);
    setSelected(new Set());
    try {
      const r = await api.fofaSync({
        company_id: Number(companyId),
        query: queryText,
        fields: fieldTokens,
        page,
        pages,
        size: pageSize,
        full,
        auto_import: true,
        confirm_authorized: true,
      });
      setRun(r.run);
      setItems(r.items ?? []);
      setItemsTotal(r.stored ?? r.items?.length ?? 0);
      setItemOffset(0);
      setEffectiveFields(r.fields ?? []);
      setDroppedFields(r.dropped_fields ?? []);
      setSyncSummary({
        pages: r.pages_fetched,
        rows: r.run.returned_count,
        total: r.total,
        truncated: r.truncated,
        imported: r.import?.imported,
        skipped: r.import?.skipped,
      });
      if (r.import) {
        setImportResult(r.import);
        toast.success(
          t("FOFA sync imported {imported} rows into {company}", {
            imported: r.import.imported,
            company: company?.name ?? "",
          }),
        );
      } else {
        toast.success(t("FOFA sync fetched {count} rows", { count: r.run.returned_count }));
      }
      if (r.truncated) {
        toast.info(t("FOFA sync stopped at the safety limit; narrow the query or fetch fewer pages."));
      }
      if ((r.dropped_fields ?? []).length > 0) {
        toast.info(
          t("Skipped fields without plan permission: {fields}", {
            fields: (r.dropped_fields ?? []).join(", "),
          }),
        );
      }
      await refresh();
    } catch (e) {
      toast.error(t("FOFA sync failed: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const saveQuery = async () => {
    if (!queryText.trim()) return toast.error(t("Query is required"));
    setBusy("save-query");
    try {
      await api.fofaCreateQuery({
        company_id: companyId ? Number(companyId) : undefined,
        name: queryName.trim() || queryText.trim().slice(0, 60),
        query: queryText.trim(),
        fields: fields
          .split(",")
          .map((v) => v.trim())
          .filter(Boolean),
        full,
        page_size: pageSize,
      });
      setQueryName("");
      toast.success(t("FOFA query saved"));
      await refresh();
    } catch (e) {
      toast.error(t("Failed to save query: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const deleteQuery = async (id: number) => {
    try {
      await api.fofaDeleteQuery(id);
      setQueries((prev) => prev.filter((q) => q.id !== id));
    } catch (e) {
      toast.error(t("Failed to delete query: {error}", { error: (e as Error).message }));
    }
  };

  const deleteRun = async () => {
    if (!deleteRunTarget) return;
    const target = deleteRunTarget;
    setHistoryBusy(true);
    try {
      await api.fofaDeleteRun(target.id);
      setRuns((prev) => prev.filter((item) => item.id !== target.id));
      if (run?.id === target.id) closePreview();
      setDeleteRunTarget(null);
      toast.success(t("Deleted run #{id}", { id: target.id }));
    } catch (e) {
      toast.error(t("Failed to delete run: {error}", { error: (e as Error).message }));
    } finally {
      setHistoryBusy(false);
    }
  };

  const clearHistory = async () => {
    setHistoryBusy(true);
    try {
      const res = await api.fofaClearRuns(companyId ? Number(companyId) : undefined);
      setRuns([]);
      setClearHistoryOpen(false);
      closePreview();
      toast.success(t("Cleared {count} runs", { count: res.deleted }));
    } catch (e) {
      toast.error(t("Failed to clear run history: {error}", { error: (e as Error).message }));
    } finally {
      setHistoryBusy(false);
    }
  };

  const copyVisibleHosts = async () => {
    const hosts = visibleItems
      .filter((item) => !item.imported)
      .map((item) => item.host || item.domain || item.ip)
      .filter(Boolean);
    if (hosts.length === 0) return toast.error(t("Nothing to copy"));
    const unique = Array.from(new Set(hosts));
    if (await copyText(unique.join("\n"))) toast.success(t("Copied {count} hosts", { count: unique.length }));
    else toast.error(t("Copy failed; select the content manually to copy"));
  };

  const toggleSelected = (externalID: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(externalID)) next.delete(externalID);
      else next.add(externalID);
      return next;
    });
  };

  const selectAll = () => {
    const ids = selectableItems.map((item) => item.external_id).filter(Boolean);
    setSelected((prev) => {
      const next = new Set(prev);
      const allSelected = ids.length > 0 && ids.every((id) => next.has(id));
      for (const id of ids) {
        if (allSelected) next.delete(id);
        else next.add(id);
      }
      return next;
    });
  };

  const previewRun = async (runID: number) => {
    setBusy("preview");
    try {
      await loadRun(runID);
    } catch (e) {
      toast.error(t("Failed to load FOFA run: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const importSelected = async () => {
    if (!run || !companyId) return;
    const externalIDs =
      selected.size > 0 ? Array.from(selected) : selectableItems.map((item) => item.external_id).filter(Boolean);
    if (externalIDs.length === 0) return toast.error(t("Select at least one row"));
    setBusy("import");
    try {
      const result = await api.fofaImport({
        run_id: run.id,
        company_id: Number(companyId),
        external_ids: externalIDs,
        confirm_authorized: true,
      });
      await loadRun(run.id);
      setImportResult(result);
      toast.success(
        t("Imported {imported} FOFA rows into {company}", { imported: result.imported, company: company?.name ?? "" }),
      );
      await refresh();
    } catch (e) {
      toast.error(t("FOFA import failed: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const importAllRemaining = async () => {
    if (!run || !companyId) return;
    setBusy("import");
    try {
      const result = await api.fofaImport({
        run_id: run.id,
        company_id: Number(companyId),
        external_ids: [],
        confirm_authorized: true,
      });
      await loadRun(run.id);
      setImportResult(result);
      toast.success(
        t("Imported {imported} FOFA rows into {company}", { imported: result.imported, company: company?.name ?? "" }),
      );
      await refresh();
    } catch (e) {
      toast.error(t("FOFA import failed: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  // Importing third-party index rows needs an explicit authorization check. The
  // panel only appears after the operator picks an action, so the checkbox is
  // never a dead gate that the preview dialog cannot reach.
  const requestAuth = (action: "sync" | "import-selected" | "import-all") => {
    setAuthChecked(false);
    setAuthAction(action);
  };

  const cancelAuth = () => {
    setAuthAction(null);
    setAuthChecked(false);
  };

  const runAuthorized = async () => {
    const action = authAction;
    if (!action || !authChecked) return;
    setAuthAction(null);
    setAuthChecked(false);
    if (action === "sync") await syncAll();
    else if (action === "import-selected") await importSelected();
    else await importAllRemaining();
  };

  const createScan = async () => {
    if (!importResult || !companyId) return;
    setScanBusy(true);
    try {
      const targets = scanTargets(importResult.targets);
      const r = await api.scanCreateJob({
        name: `FOFA ${run?.query ?? ""}`.trim().slice(0, 120),
        company_id: Number(companyId),
        target_source: "fofa",
        target_source_ref: {
          run_id: importResult.run.id,
          query: importResult.run.query,
          run_items: importResult.run.returned_count,
        },
        scope: scopeFromLines(targets.join("\n")),
        start: false,
      });
      toast.success(t("Scan job {id} created from FOFA targets", { id: r.job.id }));
    } catch (e) {
      toast.error(t("Failed to create scan job: {error}", { error: (e as Error).message }));
    } finally {
      setScanBusy(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border bg-muted/20 px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary">
            <Building2Icon className="size-4" />
          </span>
          <span className="whitespace-nowrap text-muted-foreground text-xs">{t("Target company")}</span>
          <Select
            value={companyId || undefined}
            onValueChange={(value) => {
              setCompanyId(value);
              resetPreview();
            }}
          >
            <SelectTrigger size="sm" className="w-56 max-w-full">
              <SelectValue placeholder={t("Select a company")} />
            </SelectTrigger>
            <SelectContent className="min-w-64">
              {companies.map((c) => (
                <SelectItem key={c.id} value={String(c.id)}>
                  <span className="flex w-full items-center justify-between gap-3">
                    <span className="truncate">{c.name}</span>
                    <span className="text-muted-foreground text-xs tabular-nums">
                      {t("{count} assets", { count: c.asset_count })}
                    </span>
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {!companyId && (
            <span className="text-amber-600 text-xs">{t("Select a company to search, import and scan.")}</span>
          )}
        </div>
        <div className="ml-auto flex items-center gap-2">
          <Badge variant={fofaBadgeVariant(status, configured)}>{fofaStatusText(status, configured)}</Badge>
          <Button variant="ghost" size="sm" className="h-7" onClick={() => void refresh()}>
            <RefreshCwIcon className="size-3.5" /> {t("Refresh")}
          </Button>
        </div>
      </div>

      <div className="grid items-stretch gap-4 xl:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-4">
          <Card>
            <CardHeader className="flex flex-row items-center justify-between">
              <CardTitle className="flex items-center gap-2 text-base">
                <PlugZapIcon className="size-4" /> {t("FOFA connection")}
              </CardTitle>
              <span className="text-muted-foreground text-xs">
                {configured ? t("API key stored") : t("Not configured yet")}
              </span>
            </CardHeader>
            <CardContent className="space-y-3">
              <p className="text-muted-foreground text-xs">
                {t(
                  "FOFA is an external asset index. Queries run on the control plane; the API key never reaches the browser or scan containers.",
                )}
              </p>
              {status?.last_error && (
                <p className="rounded-md border border-amber-500/30 bg-amber-500/5 px-2 py-1 text-amber-600 text-xs">
                  {status.last_error}
                </p>
              )}
              <div className="grid gap-3 md:grid-cols-2">
                <div className="space-y-1.5">
                  <Label>{t("API base URL")}</Label>
                  <Input value={baseURL} onChange={(e) => setBaseURL(e.target.value)} placeholder="https://fofa.info" />
                </div>
                <div className="space-y-1.5">
                  <Label>{t("Query cache")}</Label>
                  <div className="flex items-center gap-2">
                    <label htmlFor="fofa-cache-enabled" className="flex flex-1 items-center gap-2 text-sm">
                      <Checkbox
                        id="fofa-cache-enabled"
                        checked={cacheEnabled}
                        onCheckedChange={(v) => setCacheEnabled(v === true)}
                      />
                      {t("Reuse identical queries")}
                    </label>
                    <Select
                      value={String(cacheTTLSeconds)}
                      onValueChange={(v) => setCacheTTLSeconds(Number(v))}
                      disabled={!cacheEnabled}
                    >
                      <SelectTrigger className="w-28">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {[300, 900, 1800, 3600, 21600].map((seconds) => (
                          <SelectItem key={seconds} value={String(seconds)}>
                            {cacheTTLLabel(seconds)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <p className="text-muted-foreground text-[11px]">
                    {t("Cached pages do not consume FOFA API queries until the TTL expires.")}
                  </p>
                </div>
                <label htmlFor="fofa-enabled" className="flex items-center gap-2 self-end pb-2 text-sm">
                  <Checkbox id="fofa-enabled" checked={enabled} onCheckedChange={(v) => setEnabled(v === true)} />
                  {t("Enable this asset source")}
                </label>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" onClick={() => void saveConfig()} disabled={busy === "config"}>
                  <SaveIcon className="size-4" /> {t("Save settings")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void testConnection()}
                  disabled={busy === "test" || !configured}
                >
                  <CheckCircle2Icon className="size-4" /> {t("Test connection")}
                </Button>
              </div>
            </CardContent>
          </Card>

          <FofaAccountsCard configured={configured} onChanged={() => void refresh()} />

          <Card className="flex flex-1 flex-col">
            <CardHeader className="flex flex-row items-center justify-between gap-2">
              <CardTitle className="flex items-center gap-2 text-base">
                <UserRoundIcon className="size-4" />
                {t("Account info")}
              </CardTitle>
              {accountInfo && (
                <Badge variant="outline">{accountInfo.isvip ? `VIP ${accountInfo.vip_level ?? "-"}` : t("Free")}</Badge>
              )}
            </CardHeader>
            <CardContent className="flex flex-1 flex-col justify-between gap-4">
              {accountInfo ? (
                <>
                  <div className="grid gap-2 sm:grid-cols-3">
                    <AccountMetric label={t("FOFA points")} value={formatNumber(accountInfo.fofa_point)} accent />
                    <AccountMetric
                      label={t("Remaining API queries")}
                      value={formatNumber(accountInfo.remain_api_query)}
                    />
                    <AccountMetric
                      label={t("Remaining API data rows")}
                      value={formatNumber(accountInfo.remain_api_data)}
                    />
                  </div>
                  <div className="grid gap-x-4 gap-y-3 sm:grid-cols-2">
                    <InfoStat label={t("Account")} value={accountInfo.username || accountInfo.email || "-"} />
                    <InfoStat label={t("Expires")} value={accountInfo.expiration || "-"} />
                    <InfoStat label={t("Remaining free points")} value={formatNumber(accountInfo.remain_free_point)} />
                    <InfoStat label={t("Last verified")} value={formatTime(status?.last_test_at)} />
                  </div>
                  <div className="rounded-lg border border-dashed bg-muted/20 px-3 py-2 text-[11px] text-muted-foreground">
                    {t(
                      "API key stays on the control plane; each sync is capped at 20 pages / 5,000 rows and deduplicated.",
                    )}
                  </div>
                </>
              ) : (
                <div className="flex flex-1 flex-col items-center justify-center gap-2 py-8 text-center">
                  <UserRoundIcon className="size-8 text-muted-foreground/40" />
                  <p className="max-w-56 text-muted-foreground text-xs">
                    {t("Test the connection to load account quota and expiry.")}
                  </p>
                </div>
              )}
            </CardContent>
          </Card>
        </div>

        <Card id="fofa-search-card" className="scroll-mt-4">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <SearchIcon className="size-4" /> {t("Search and preview")}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            {(!configured || !enabled) && (
              <p className="rounded-md border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-amber-700 text-xs dark:text-amber-400">
                {t("Save and enable the FOFA asset source before searching.")}
              </p>
            )}
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label>{t("Start page")}</Label>
                <Input
                  type="number"
                  min={1}
                  max={100}
                  value={page}
                  onChange={(e) => setPage(Math.min(100, Math.max(1, Number(e.target.value) || 1)))}
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t("Rows per page")}</Label>
                <Select value={String(pageSize)} onValueChange={(v) => setPageSize(Number(v))}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {[50, 100, 200].map((size) => (
                      <SelectItem key={size} value={String(size)}>
                        {size}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label>{t("Pages to sync")}</Label>
                <Input
                  type="number"
                  min={1}
                  max={20}
                  value={pages}
                  onChange={(e) => setPages(Math.min(20, Math.max(1, Number(e.target.value) || 1)))}
                />
              </div>
              <label htmlFor="fofa-full" className="flex items-center gap-2 self-end pb-2 text-sm">
                <Checkbox id="fofa-full" checked={full} onCheckedChange={(v) => setFull(v === true)} />
                {t("Full search (uses more quota)")}
              </label>
            </div>
            <div className="space-y-1.5">
              <Label>{t("FOFA query")}</Label>
              <Textarea
                rows={4}
                value={queryText}
                onChange={(e) => setQueryText(e.target.value)}
                className="h-28 max-h-28 resize-none font-mono text-xs"
                placeholder={'domain="your-company.com" && country="CN"'}
                spellCheck={false}
                autoCapitalize="off"
              />
              <p className="text-muted-foreground text-[11px]">
                {t('Examples: domain="acme.com" · ip="1.2.3.4" · cert="acme" · title="login"')}
              </p>
            </div>
            <div className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Label>{t("Fields")}</Label>
                <span className="text-muted-foreground text-[11px]">
                  {t("Fields your plan cannot query are skipped automatically.")}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {FIELD_OPTIONS.map((name) => {
                  const active = fieldTokens.includes(name);
                  return (
                    <button
                      key={name}
                      type="button"
                      onClick={() => toggleField(name)}
                      className={
                        active
                          ? "rounded-full border border-primary bg-primary px-2 py-0.5 font-mono text-[11px] text-primary-foreground"
                          : "rounded-full border bg-background px-2 py-0.5 font-mono text-[11px] text-muted-foreground hover:bg-muted"
                      }
                    >
                      {name}
                    </button>
                  );
                })}
              </div>
              <Input
                value={fields}
                onChange={(e) => setFields(e.target.value)}
                className="font-mono text-xs"
                placeholder={DEFAULT_FIELDS}
              />
            </div>
            <div className="flex flex-wrap items-end gap-2">
              <div className="min-w-52 flex-1 space-y-1.5">
                <Label>{t("Save as (optional)")}</Label>
                <Input value={queryName} onChange={(e) => setQueryName(e.target.value)} placeholder={t("Query name")} />
              </div>
              <Button variant="outline" size="sm" onClick={() => void saveQuery()} disabled={busy === "save-query"}>
                <SaveIcon className="size-4" /> {t("Save query")}
              </Button>
              <Button
                size="sm"
                onClick={() => void search()}
                disabled={busy === "search" || !configured || !enabled || !companyId}
              >
                {busy === "search" ? (
                  <Loader2Icon className="size-4 animate-spin" />
                ) : (
                  <SearchIcon className="size-4" />
                )}
                {t("Preview page")}
              </Button>
              <Button
                size="sm"
                onClick={() => requestAuth("sync")}
                disabled={busy === "sync" || !configured || !enabled || !companyId}
              >
                {busy === "sync" ? (
                  <Loader2Icon className="size-4 animate-spin" />
                ) : (
                  <DownloadIcon className="size-4" />
                )}
                {t("Sync and import {pages} pages · up to {rows} rows", {
                  pages,
                  rows: Math.min(pages * pageSize, SYNC_MAX_ROWS),
                })}
              </Button>
            </div>
            <p className="text-muted-foreground text-[11px]">
              {pages * pageSize > SYNC_MAX_ROWS
                ? t("The request is truncated at {max} rows; narrow the query or fetch fewer pages.", {
                    max: SYNC_MAX_ROWS,
                  })
                : t("Reads {rows} rows at most across {pages} page(s).", {
                    rows: pages * pageSize,
                    pages,
                  })}
            </p>
            {authAction === "sync" && (
              <AuthorizePanel
                id="fofa-authorize-sync"
                companyName={company?.name ?? t("the selected company")}
                checked={authChecked}
                onCheckedChange={setAuthChecked}
                busy={busy === "sync"}
                onConfirm={() => void runAuthorized()}
                onCancel={cancelAuth}
              />
            )}
            {queries.length > 0 && (
              <div className="space-y-2">
                <p className="flex items-center gap-1 font-medium text-xs">
                  <HistoryIcon className="size-3.5" /> {t("Saved queries")}
                </p>
                <div className="flex flex-wrap gap-2">
                  {queries.map((q) => (
                    <span key={q.id} className="inline-flex items-center overflow-hidden rounded-md border">
                      <button
                        type="button"
                        className="px-2 py-1 text-xs hover:bg-muted"
                        onClick={() => {
                          setQueryText(q.query);
                          setFields(q.fields || DEFAULT_FIELDS);
                          setFull(q.full);
                          setPageSize(q.page_size);
                          setPage(1);
                          void search(q.id, q.query, q.fields);
                        }}
                      >
                        {q.name || q.query}
                      </button>
                      <button
                        type="button"
                        className="border-l px-1.5 py-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        onClick={() => void deleteQuery(q.id)}
                        aria-label={t("Delete query")}
                      >
                        <Trash2Icon className="size-3.5" />
                      </button>
                    </span>
                  ))}
                </div>
              </div>
            )}
          </CardContent>
        </Card>
        <FofaRefreshPlansCard
          companyId={companyId}
          queryText={queryText}
          fields={fields}
          full={full}
          page={page}
          pages={pages}
          pageSize={pageSize}
          onChanged={() => void refresh()}
        />
      </div>

      <Dialog
        open={!!run}
        onOpenChange={(open) => {
          if (!open) closePreview();
        }}
      >
        <DialogContent className="flex max-h-[90dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[1180px]">
          <DialogHeader className="border-b px-5 py-4">
            <DialogTitle className="flex flex-wrap items-center gap-2 pr-8 text-base">
              <DatabaseIcon className="size-4 text-primary" />
              {run ? t("Preview run #{id}", { id: run.id }) : t("FOFA preview")}
              {run && <Badge variant={run.status === "failed" ? "destructive" : "outline"}>{run.status}</Badge>}
              {run && (
                <Badge variant="secondary">
                  {t("Imported {imported} / {total}", { imported: run.imported_count, total: itemsTotal })}
                </Badge>
              )}
            </DialogTitle>
            <DialogDescription className="truncate font-mono text-xs" title={run?.query}>
              {run?.query}
            </DialogDescription>
            {run && (
              <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                <span className="rounded-full border px-2 py-0.5 tabular-nums">
                  {t("Returned {returned} / total {total}", { returned: run.returned_count, total: run.total })}
                </span>
                <span className="rounded-full border px-2 py-0.5 tabular-nums">
                  {t("Quota used: {points}", { points: run.consumed_fpoint })}
                </span>
                <span className="rounded-full border px-2 py-0.5">{t("Page {page}", { page: run.page })}</span>
                <span className="rounded-full border px-2 py-0.5">{formatTime(run.started_at)}</span>
              </div>
            )}
          </DialogHeader>
          {run && (
            <>
              <div className="min-h-0 flex-1 space-y-3 overflow-y-auto px-5 py-4">
                {syncSummary && (
                  <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/30 px-3 py-2 text-xs">
                    <DownloadIcon className="size-4 text-emerald-600" />
                    <span>
                      {t("Synced {pages} page(s), fetched {rows} rows / total {total}", {
                        pages: syncSummary.pages,
                        rows: syncSummary.rows,
                        total: syncSummary.total,
                      })}
                    </span>
                    {typeof syncSummary.imported === "number" && (
                      <Badge variant="secondary">
                        {t("Imported {imported}, skipped {skipped}", {
                          imported: syncSummary.imported,
                          skipped: syncSummary.skipped ?? 0,
                        })}
                      </Badge>
                    )}
                    {syncSummary.truncated && <Badge variant="destructive">{t("Truncated at safety limit")}</Badge>}
                  </div>
                )}
                {(effectiveFields.length > 0 || droppedFields.length > 0) && (
                  <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                    {effectiveFields.length > 0 && (
                      <span className="text-muted-foreground">
                        {t("Effective fields: {fields}", { fields: effectiveFields.join(", ") })}
                      </span>
                    )}
                    {droppedFields.length > 0 && (
                      <Badge variant="outline" className="border-amber-500/40 text-amber-600">
                        {t("Skipped: {fields}", { fields: droppedFields.join(", ") })}
                      </Badge>
                    )}
                  </div>
                )}
                <div className="flex flex-wrap items-center gap-3 rounded-md border border-amber-500/30 bg-amber-500/5 px-3 py-2">
                  <ShieldAlertIcon className="size-4 text-amber-600" />
                  <p className="min-w-64 flex-1 text-xs">
                    {t(
                      "FOFA is a third-party index. Import does not add these assets to the company scope; confirm the operator authorization before importing or scanning.",
                    )}
                  </p>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      variant={onlyUnimported ? "secondary" : "outline"}
                      size="sm"
                      className="h-7"
                      onClick={() => setOnlyUnimported((value) => !value)}
                    >
                      <FilterIcon className="size-3.5" /> {t("Only unimported")}
                    </Button>
                    <Button variant="outline" size="sm" className="h-7" onClick={() => void copyVisibleHosts()}>
                      <CopyIcon className="size-3.5" /> {t("Copy hosts")}
                    </Button>
                    <span className="text-muted-foreground">
                      {itemsTotal > 0
                        ? t("Showing {from}-{to} of {total}", {
                            from: visibleItems.length === 0 ? 0 : itemOffset + 1,
                            to: itemOffset + visibleItems.length,
                            total: itemsTotal,
                          })
                        : t("No rows")}
                    </span>
                  </div>
                  <div className="flex items-center gap-1">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={itemOffset === 0 || busy === "preview"}
                      onClick={() => void loadItems(run.id, Math.max(0, itemOffset - RUN_ITEMS_PAGE))}
                    >
                      <ChevronLeftIcon className="size-4" /> {t("Previous")}
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={itemOffset + RUN_ITEMS_PAGE >= itemsTotal || busy === "preview"}
                      onClick={() => void loadItems(run.id, itemOffset + RUN_ITEMS_PAGE)}
                    >
                      {t("Next")} <ChevronRightIcon className="size-4" />
                    </Button>
                  </div>
                </div>
                <div className="max-h-[46vh] overflow-auto rounded-md border [&_th]:bg-background [&_thead]:sticky [&_thead]:top-0 [&_thead]:z-10">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-8">
                          <Checkbox
                            checked={selectableItems.length > 0 && selected.size === selectableItems.length}
                            onCheckedChange={selectAll}
                            disabled={selectableItems.length === 0}
                            aria-label={t("Select all")}
                          />
                        </TableHead>
                        <TableHead>{t("Host")}</TableHead>
                        <TableHead>{t("IP")}</TableHead>
                        <TableHead>{t("Port")}</TableHead>
                        <TableHead>{t("Protocol")}</TableHead>
                        <TableHead>{t("Title")}</TableHead>
                        <TableHead>{t("Server")}</TableHead>
                        <TableHead>{t("Indexed at")}</TableHead>
                        <TableHead>{t("Imported")}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {visibleItems.map((item) => (
                        <TableRow key={item.id}>
                          <TableCell>
                            <Checkbox
                              checked={item.imported || selected.has(item.external_id)}
                              onCheckedChange={() => {
                                if (!item.imported) toggleSelected(item.external_id);
                              }}
                              disabled={item.imported}
                              title={item.imported ? t("Already imported") : undefined}
                              aria-label={t("Select row")}
                            />
                          </TableCell>
                          <TableCell className="max-w-72 truncate font-mono text-xs">
                            {item.host || item.domain || item.ip}
                          </TableCell>
                          <TableCell className="font-mono text-xs">{item.ip}</TableCell>
                          <TableCell className="tabular-nums text-xs">{item.port ?? ""}</TableCell>
                          <TableCell className="text-xs">{item.protocol}</TableCell>
                          <TableCell className="max-w-64 truncate text-xs">{item.title}</TableCell>
                          <TableCell className="text-xs">{item.server}</TableCell>
                          <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                            {formatTime(item.observed_at)}
                          </TableCell>
                          <TableCell>
                            {item.imported ? <Badge variant="secondary">{t("Imported")}</Badge> : null}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
                {importResult && (
                  <div className="flex flex-wrap items-center gap-3 rounded-md border bg-muted/30 px-3 py-2">
                    <CheckCircle2Icon className="size-4 text-emerald-600" />
                    <p className="flex-1 text-xs">
                      {t("Imported {imported} rows into {company}; skipped {skipped}.", {
                        imported: importResult.imported,
                        company: company?.name ?? "",
                        skipped: importResult.skipped,
                      })}
                    </p>
                    <Button variant="outline" size="sm" onClick={() => void createScan()} disabled={scanBusy}>
                      {scanBusy ? <Loader2Icon className="size-4 animate-spin" /> : <PlayIcon className="size-4" />}
                      {t("Create FOFA scan job")}
                    </Button>
                  </div>
                )}
                {run.raw_uri && (
                  <p className="text-muted-foreground text-[11px]">
                    {t("Raw response: {path}", { path: run.raw_uri })}
                  </p>
                )}
                {(authAction === "import-selected" || authAction === "import-all") && (
                  <AuthorizePanel
                    id="fofa-authorize-import"
                    companyName={company?.name ?? t("the selected company")}
                    checked={authChecked}
                    onCheckedChange={setAuthChecked}
                    busy={busy === "import"}
                    onConfirm={() => void runAuthorized()}
                    onCancel={cancelAuth}
                  />
                )}
              </div>
              <DialogFooter className="mx-0 mb-0 rounded-none px-5 py-3">
                <Button
                  size="sm"
                  onClick={() => requestAuth("import-selected")}
                  disabled={busy === "import" || selectableItems.length === 0}
                >
                  {busy === "import" ? (
                    <Loader2Icon className="size-4 animate-spin" />
                  ) : (
                    <DatabaseIcon className="size-4" />
                  )}
                  {t("Import {count} rows", { count: selected.size > 0 ? selected.size : selectableItems.length })}
                </Button>
                {itemsTotal - run.imported_count > 0 && (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => requestAuth("import-all")}
                    disabled={busy === "import"}
                  >
                    <DownloadIcon className="size-4" />
                    {t("Import all remaining ({count})", { count: itemsTotal - run.imported_count })}
                  </Button>
                )}
                <Button variant="ghost" size="sm" className="ml-auto" onClick={closePreview}>
                  <XIcon className="size-4" />
                  {t("Close preview")}
                </Button>
              </DialogFooter>
            </>
          )}
        </DialogContent>
      </Dialog>

      {runs.length > 0 && (
        <Card>
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
            <CardTitle className="flex items-center gap-2 text-base">
              <HistoryIcon className="size-4" /> {t("Query history")}
              <Badge variant="secondary" className="tabular-nums">
                {runs.length}
              </Badge>
            </CardTitle>
            <div className="flex items-center gap-2">
              <span className="text-muted-foreground text-xs">
                {t("Deleting a run never removes imported assets.")}
              </span>
              <Button
                variant="ghost"
                size="sm"
                className="h-7 text-muted-foreground hover:text-destructive"
                onClick={() => setClearHistoryOpen(true)}
                disabled={historyBusy}
              >
                <Trash2Icon className="size-3.5" /> {t("Clear history")}
              </Button>
            </div>
          </CardHeader>
          <CardContent>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("Run")}</TableHead>
                  <TableHead>{t("Query")}</TableHead>
                  <TableHead>{t("Status")}</TableHead>
                  <TableHead>{t("Returned")}</TableHead>
                  <TableHead>{t("Imported")}</TableHead>
                  <TableHead>{t("Quota")}</TableHead>
                  <TableHead>{t("Started")}</TableHead>
                  <TableHead>{t("Actions")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {runs.map((r) => (
                  <TableRow key={r.id}>
                    <TableCell className="font-mono text-xs">#{r.id}</TableCell>
                    <TableCell className="max-w-96 truncate font-mono text-xs">{r.query}</TableCell>
                    <TableCell>
                      <Badge variant={r.status === "failed" ? "destructive" : "outline"}>{r.status}</Badge>
                    </TableCell>
                    <TableCell className="tabular-nums text-xs">{r.returned_count}</TableCell>
                    <TableCell className="tabular-nums text-xs">{r.imported_count}</TableCell>
                    <TableCell className="text-xs">
                      <div className="tabular-nums">{r.consumed_fpoint}</div>
                      {(r.api_query_count > 0 || r.cached_page_count > 0) && (
                        <div className="text-[10px] text-muted-foreground">
                          {t("API {api} · cache {cached}", {
                            api: r.api_query_count,
                            cached: r.cached_page_count,
                          })}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                      {formatTime(r.started_at)}
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => void previewRun(r.id)}
                          disabled={busy === "preview"}
                        >
                          <HistoryIcon className="size-3.5" /> {t("Preview")}
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-destructive"
                          onClick={() => setDeleteRunTarget(r)}
                          disabled={historyBusy}
                          aria-label={t("Delete run #{id}", { id: r.id })}
                        >
                          <Trash2Icon className="size-3.5" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}

      <AlertDialog
        open={!!deleteRunTarget}
        onOpenChange={(open) => {
          if (!open) setDeleteRunTarget(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Delete run #{id}", { id: deleteRunTarget?.id ?? "" })}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("The preview rows of this run are removed. Assets already imported into the company are kept.")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={historyBusy}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={(event) => {
                event.preventDefault();
                void deleteRun();
              }}
              disabled={historyBusy}
            >
              {historyBusy ? t("Deleting…") : t("Confirm delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={clearHistoryOpen} onOpenChange={setClearHistoryOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Clear FOFA query history?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "All preview runs of the selected company are deleted. Assets already imported into the company are kept.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={historyBusy}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={(event) => {
                event.preventDefault();
                void clearHistory();
              }}
              disabled={historyBusy}
            >
              {historyBusy ? t("Clearing…") : t("Clear history")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function cacheTTLLabel(seconds: number) {
  if (seconds < 3600) return t("{minutes} min", { minutes: Math.round(seconds / 60) });
  return t("{hours} h", { hours: Math.round(seconds / 3600) });
}

function FofaAccountsCard({ configured, onChanged }: { configured: boolean; onChanged: () => void }) {
  const [accounts, setAccounts] = React.useState<AssetSourceAccount[]>([]);
  const [loading, setLoading] = React.useState(false);
  const [busy, setBusy] = React.useState("");
  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<AssetSourceAccount | null>(null);
  const [deleteTarget, setDeleteTarget] = React.useState<AssetSourceAccount | null>(null);
  const [form, setForm] = React.useState({
    label: "",
    email: "",
    api_key: "",
    enabled: true,
    priority: 0,
    monthly_query_budget: 0,
    monthly_fpoint_budget: 0,
  });

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const result = await api.fofaAccounts();
      setAccounts(result.accounts ?? []);
    } catch (e) {
      toast.error(t("Failed to load FOFA accounts: {error}", { error: (e as Error).message }));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setForm({
      label: "",
      email: "",
      api_key: "",
      enabled: true,
      priority: 0,
      monthly_query_budget: 0,
      monthly_fpoint_budget: 0,
    });
    setDialogOpen(true);
  };

  const openEdit = (account: AssetSourceAccount) => {
    setEditing(account);
    setForm({
      label: account.label,
      email: account.email ?? "",
      api_key: "",
      enabled: account.enabled,
      priority: account.priority,
      monthly_query_budget: account.monthly_query_budget,
      monthly_fpoint_budget: account.monthly_fpoint_budget,
    });
    setDialogOpen(true);
  };

  const save = async () => {
    if (!form.api_key.trim() && !editing?.configured) {
      toast.error(t("API key is required for a new account"));
      return;
    }
    setBusy("save");
    try {
      if (editing) {
        await api.fofaUpdateAccount(editing.id, {
          label: form.label.trim(),
          email: form.email.trim(),
          api_key: form.api_key.trim() || undefined,
          enabled: form.enabled,
          priority: form.priority,
          monthly_query_budget: form.monthly_query_budget,
          monthly_fpoint_budget: form.monthly_fpoint_budget,
        });
      } else {
        await api.fofaCreateAccount({
          label: form.label.trim(),
          email: form.email.trim(),
          api_key: form.api_key.trim(),
          enabled: form.enabled,
          priority: form.priority,
          monthly_query_budget: form.monthly_query_budget,
          monthly_fpoint_budget: form.monthly_fpoint_budget,
        });
      }
      setDialogOpen(false);
      toast.success(t("FOFA account saved"));
      await load();
      onChanged();
    } catch (e) {
      toast.error(t("Failed to save FOFA account: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const test = async (account: AssetSourceAccount) => {
    setBusy(`test-${account.id}`);
    try {
      await api.fofaTestAccount(account.id);
      toast.success(t("FOFA account verified: {label}", { label: account.label }));
      await load();
      onChanged();
    } catch (e) {
      toast.error(t("FOFA account test failed: {error}", { error: (e as Error).message }));
      await load();
    } finally {
      setBusy("");
    }
  };

  const remove = async () => {
    if (!deleteTarget) return;
    setBusy("delete");
    try {
      await api.fofaDeleteAccount(deleteTarget.id);
      setDeleteTarget(null);
      toast.success(t("FOFA account deleted"));
      await load();
      onChanged();
    } catch (e) {
      toast.error(t("Failed to delete FOFA account: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle className="flex items-center gap-2 text-base">
          <KeyRoundIcon className="size-4" /> {t("Account pool")}
          <Badge variant="secondary" className="tabular-nums">
            {accounts.length}
          </Badge>
        </CardTitle>
        <Button size="sm" className="h-7" onClick={openCreate}>
          <PlusIcon className="size-3.5" /> {t("Add account")}
        </Button>
      </CardHeader>
      <CardContent className="space-y-2">
        {!configured && accounts.length === 0 && (
          <p className="rounded-md border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-amber-700 text-xs dark:text-amber-400">
            {t("Add at least one FOFA account before searching or scheduling refreshes.")}
          </p>
        )}
        {loading && accounts.length === 0 ? (
          <div className="flex items-center justify-center py-6 text-muted-foreground text-xs">
            <Loader2Icon className="mr-2 size-4 animate-spin" /> {t("Loading accounts…")}
          </div>
        ) : accounts.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-6 text-center">
            <KeyRoundIcon className="size-7 text-muted-foreground/40" />
            <p className="text-muted-foreground text-xs">{t("No FOFA accounts configured.")}</p>
          </div>
        ) : (
          <div className="space-y-2">
            {accounts.map((account) => (
              <div key={account.id} className="rounded-lg border bg-muted/15 px-3 py-2.5">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <p className="truncate font-medium text-sm">
                        {account.label || account.email || `#${account.id}`}
                      </p>
                      {account.enabled ? (
                        <Badge variant="secondary">{t("Enabled")}</Badge>
                      ) : (
                        <Badge variant="outline">{t("Disabled")}</Badge>
                      )}
                      {account.last_test_ok && (
                        <Badge variant="outline" className="border-emerald-500/40 text-emerald-600">
                          {t("Verified")}
                        </Badge>
                      )}
                    </div>
                    <p className="truncate text-muted-foreground text-xs">{account.email || t("Key-only account")}</p>
                  </div>
                  <div className="flex items-center gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      className="h-7"
                      onClick={() => void test(account)}
                      disabled={busy === `test-${account.id}`}
                    >
                      {busy === `test-${account.id}` ? (
                        <Loader2Icon className="size-3.5 animate-spin" />
                      ) : (
                        <CheckCircle2Icon className="size-3.5" />
                      )}
                      {t("Test")}
                    </Button>
                    <Button variant="ghost" size="icon-sm" onClick={() => openEdit(account)} aria-label={t("Edit")}>
                      <PencilIcon className="size-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-muted-foreground hover:text-destructive"
                      onClick={() => setDeleteTarget(account)}
                      aria-label={t("Delete")}
                    >
                      <Trash2Icon className="size-3.5" />
                    </Button>
                  </div>
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground">
                  <span>{t("Priority {priority}", { priority: account.priority })}</span>
                  <span>
                    {t("This month: {used} queries", { used: account.month_queries })}
                    {account.monthly_query_budget > 0 ? ` / ${account.monthly_query_budget}` : ` / ${t("unlimited")}`}
                  </span>
                  <span>
                    {t("FOFA points: {used}", { used: formatNumber(account.month_fpoints) })}
                    {account.monthly_fpoint_budget > 0 ? ` / ${formatNumber(account.monthly_fpoint_budget)}` : ""}
                  </span>
                  {account.last_used_at && (
                    <span>{t("Last used {time}", { time: formatTime(account.last_used_at) })}</span>
                  )}
                </div>
                {account.last_error && <p className="mt-1 text-amber-600 text-[11px]">{account.last_error}</p>}
              </div>
            ))}
          </div>
        )}
      </CardContent>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{editing ? t("Edit FOFA account") : t("Add FOFA account")}</DialogTitle>
            <DialogDescription>
              {t("Accounts are tried by priority, then by least recent use. Monthly budgets are enforced per account.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>{t("Label")}</Label>
              <Input
                value={form.label}
                onChange={(e) => setForm({ ...form, label: e.target.value })}
                placeholder={t("Primary account")}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("Email (optional)")}</Label>
              <Input
                value={form.email}
                onChange={(e) => setForm({ ...form, email: e.target.value })}
                placeholder="ops@example.com"
              />
            </div>
            <div className="space-y-1.5 sm:col-span-2">
              <Label>
                {t("API key")}
                {editing ? ` (${t("leave empty to keep current")})` : ""}
              </Label>
              <Input
                type="password"
                value={form.api_key}
                onChange={(e) => setForm({ ...form, api_key: e.target.value })}
                placeholder="••••••••"
                autoComplete="new-password"
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("Monthly query budget")}</Label>
              <Input
                type="number"
                min={0}
                value={form.monthly_query_budget}
                onChange={(e) => setForm({ ...form, monthly_query_budget: Math.max(0, Number(e.target.value) || 0) })}
              />
              <p className="text-muted-foreground text-[11px]">{t("0 means unlimited.")}</p>
            </div>
            <div className="space-y-1.5">
              <Label>{t("Monthly FOFA point budget")}</Label>
              <Input
                type="number"
                min={0}
                value={form.monthly_fpoint_budget}
                onChange={(e) => setForm({ ...form, monthly_fpoint_budget: Math.max(0, Number(e.target.value) || 0) })}
              />
              <p className="text-muted-foreground text-[11px]">{t("0 means unlimited.")}</p>
            </div>
            <div className="space-y-1.5">
              <Label>{t("Priority")}</Label>
              <Input
                type="number"
                value={form.priority}
                onChange={(e) => setForm({ ...form, priority: Number(e.target.value) || 0 })}
              />
            </div>
            <label className="flex items-center gap-2 self-end pb-2 text-sm">
              <Checkbox checked={form.enabled} onCheckedChange={(v) => setForm({ ...form, enabled: v === true })} />
              {t("Enabled")}
            </label>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDialogOpen(false)} disabled={busy === "save"}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void save()} disabled={busy === "save"}>
              {busy === "save" ? <Loader2Icon className="size-4 animate-spin" /> : <SaveIcon className="size-4" />}
              {t("Save account")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog open={!!deleteTarget} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Delete this FOFA account?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "The account and its local monthly usage record are removed. Existing runs and imported assets are kept.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy === "delete"}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={(event) => {
                event.preventDefault();
                void remove();
              }}
              disabled={busy === "delete"}
            >
              {busy === "delete" ? t("Deleting…") : t("Delete account")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

const REFRESH_INTERVALS = [
  { value: 15, label: "15 min" },
  { value: 60, label: "1 hour" },
  { value: 360, label: "6 hours" },
  { value: 720, label: "12 hours" },
  { value: 1440, label: "24 hours" },
  { value: 10080, label: "7 days" },
] as const;

function FofaRefreshPlansCard({
  companyId,
  queryText,
  fields,
  full,
  page,
  pages,
  pageSize,
  onChanged,
}: {
  companyId: string;
  queryText: string;
  fields: string;
  full: boolean;
  page: number;
  pages: number;
  pageSize: number;
  onChanged: () => void;
}) {
  const [plans, setPlans] = React.useState<AssetSourceRefreshPlan[]>([]);
  const [loading, setLoading] = React.useState(false);
  const [busy, setBusy] = React.useState("");
  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<AssetSourceRefreshPlan | null>(null);
  const [deleteTarget, setDeleteTarget] = React.useState<AssetSourceRefreshPlan | null>(null);
  const [diffOpen, setDiffOpen] = React.useState(false);
  const [diffPlan, setDiffPlan] = React.useState<AssetSourceRefreshPlan | null>(null);
  const [diff, setDiff] = React.useState<AssetSourceRunDiff | null>(null);
  const [diffLoading, setDiffLoading] = React.useState(false);
  const [form, setForm] = React.useState({
    name: "",
    query: "",
    fields: "",
    full: false,
    page: 1,
    pages: 1,
    size: 100,
    interval_minutes: 360,
    auto_import: true,
    authorized: false,
    enabled: true,
  });

  const load = React.useCallback(async () => {
    if (!companyId) {
      setPlans([]);
      return;
    }
    setLoading(true);
    try {
      const result = await api.fofaRefreshPlans(Number(companyId));
      setPlans(result.plans ?? []);
    } catch (e) {
      toast.error(t("Failed to load refresh plans: {error}", { error: (e as Error).message }));
    } finally {
      setLoading(false);
    }
  }, [companyId]);

  React.useEffect(() => {
    void load();
  }, [load]);

  const openCreate = () => {
    if (!companyId) {
      toast.error(t("Select the target company before creating a refresh plan"));
      return;
    }
    setEditing(null);
    setForm({
      name: queryText.trim().slice(0, 60),
      query: queryText,
      fields,
      full,
      page,
      pages,
      size: pageSize,
      interval_minutes: 360,
      auto_import: true,
      authorized: false,
      enabled: true,
    });
    setDialogOpen(true);
  };

  const openEdit = (plan: AssetSourceRefreshPlan) => {
    setEditing(plan);
    setForm({
      name: plan.name,
      query: plan.query,
      fields: plan.fields,
      full: plan.full,
      page: plan.page,
      pages: plan.pages,
      size: plan.size,
      interval_minutes: plan.interval_minutes,
      auto_import: plan.auto_import,
      authorized: plan.authorized,
      enabled: plan.enabled,
    });
    setDialogOpen(true);
  };

  const save = async () => {
    if (!companyId) return;
    if (!form.query.trim()) {
      toast.error(t("Query is required"));
      return;
    }
    if (form.auto_import && !form.authorized) {
      toast.error(t("Confirm authorization before enabling scheduled import"));
      return;
    }
    setBusy("save");
    try {
      const body = {
        company_id: Number(companyId),
        name: form.name.trim(),
        query: form.query.trim(),
        fields: form.fields
          .split(",")
          .map((value) => value.trim())
          .filter(Boolean),
        full: form.full,
        page: form.page,
        pages: form.pages,
        size: form.size,
        interval_minutes: form.interval_minutes,
        auto_import: form.auto_import,
        authorized: form.authorized,
        enabled: form.enabled,
      };
      if (editing) await api.fofaUpdateRefreshPlan(editing.id, body);
      else await api.fofaCreateRefreshPlan(body);
      setDialogOpen(false);
      toast.success(t("Refresh plan saved"));
      await load();
      onChanged();
    } catch (e) {
      toast.error(t("Failed to save refresh plan: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const runNow = async (plan: AssetSourceRefreshPlan) => {
    setBusy(`run-${plan.id}`);
    try {
      const result = await api.fofaRunRefreshPlan(plan.id);
      const diff = result.diff;
      const diffSummary = diff
        ? diff.baseline
          ? t("Baseline recorded. Changes appear from the next run.")
          : t("+{added} new, -{removed} removed, ~{changed} changed", {
              added: diff.added_count,
              removed: diff.removed_count,
              changed: diff.changed_count,
            })
        : undefined;
      toast.success(
        t("Refresh plan ran: {rows} rows, {imported} imported", {
          rows: result.run.returned_count,
          imported: result.import?.imported ?? 0,
        }),
        { description: diffSummary },
      );
      await load();
      onChanged();
    } catch (e) {
      toast.error(t("Refresh plan failed: {error}", { error: (e as Error).message }));
      await load();
    } finally {
      setBusy("");
    }
  };

  const openDiff = async (plan: AssetSourceRefreshPlan) => {
    if (!plan.last_diff_id) return;
    setDiffPlan(plan);
    setDiff(null);
    setDiffOpen(true);
    setDiffLoading(true);
    try {
      const result = await api.fofaRunDiff(plan.last_diff_id);
      setDiff(result.diff);
    } catch (e) {
      toast.error(t("Failed to load refresh changes: {error}", { error: (e as Error).message }));
      setDiffOpen(false);
    } finally {
      setDiffLoading(false);
    }
  };

  const toggle = async (plan: AssetSourceRefreshPlan) => {
    setBusy(`toggle-${plan.id}`);
    try {
      if (plan.enabled) await api.fofaPauseRefreshPlan(plan.id);
      else await api.fofaResumeRefreshPlan(plan.id);
      await load();
    } catch (e) {
      toast.error(t("Failed to change refresh plan: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const remove = async () => {
    if (!deleteTarget) return;
    setBusy("delete");
    try {
      await api.fofaDeleteRefreshPlan(deleteTarget.id);
      setDeleteTarget(null);
      toast.success(t("Refresh plan deleted"));
      await load();
    } catch (e) {
      toast.error(t("Failed to delete refresh plan: {error}", { error: (e as Error).message }));
    } finally {
      setBusy("");
    }
  };

  return (
    <Card className="xl:col-span-2">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <div>
          <CardTitle className="flex items-center gap-2 text-base">
            <Clock3Icon className="size-4" /> {t("Scheduled refresh")}
            <Badge variant="secondary" className="tabular-nums">
              {plans.length}
            </Badge>
          </CardTitle>
          <p className="mt-1 text-muted-foreground text-xs">
            {t("Reuse the current query and cache. Auto-import requires a saved authorization confirmation.")}
          </p>
        </div>
        <Button size="sm" className="h-7" onClick={openCreate} disabled={!companyId}>
          <PlusIcon className="size-3.5" /> {t("New refresh plan")}
        </Button>
      </CardHeader>
      <CardContent className="space-y-2">
        {!companyId ? (
          <p className="rounded-md border border-dashed px-3 py-3 text-muted-foreground text-xs">
            {t("Select a company to view or create refresh plans.")}
          </p>
        ) : loading && plans.length === 0 ? (
          <div className="flex items-center justify-center py-8 text-muted-foreground text-xs">
            <Loader2Icon className="mr-2 size-4 animate-spin" /> {t("Loading refresh plans…")}
          </div>
        ) : plans.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-8 text-center">
            <Clock3Icon className="size-8 text-muted-foreground/40" />
            <p className="text-muted-foreground text-xs">{t("No refresh plans yet.")}</p>
          </div>
        ) : (
          <div className="grid gap-2 lg:grid-cols-2">
            {plans.map((plan) => (
              <div key={plan.id} className="rounded-lg border bg-muted/15 px-3 py-2.5">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <p className="truncate font-medium text-sm">{plan.name || `#${plan.id}`}</p>
                      {plan.enabled ? (
                        <Badge variant="secondary">{t("Active")}</Badge>
                      ) : (
                        <Badge variant="outline">{t("Paused")}</Badge>
                      )}
                      {plan.auto_import && <Badge variant="outline">{t("Auto import")}</Badge>}
                    </div>
                    <p className="mt-0.5 truncate font-mono text-muted-foreground text-[11px]" title={plan.query}>
                      {plan.query}
                    </p>
                  </div>
                  <div className="flex items-center gap-1">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      onClick={() => void runNow(plan)}
                      disabled={busy === `run-${plan.id}`}
                      aria-label={t("Run now")}
                    >
                      {busy === `run-${plan.id}` ? (
                        <Loader2Icon className="size-3.5 animate-spin" />
                      ) : (
                        <PlayIcon className="size-3.5" />
                      )}
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      onClick={() => void toggle(plan)}
                      disabled={busy === `toggle-${plan.id}`}
                      aria-label={plan.enabled ? t("Pause") : t("Resume")}
                    >
                      <RefreshCwIcon className="size-3.5" />
                    </Button>
                    <Button variant="ghost" size="icon-sm" onClick={() => openEdit(plan)} aria-label={t("Edit")}>
                      <PencilIcon className="size-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-muted-foreground hover:text-destructive"
                      onClick={() => setDeleteTarget(plan)}
                      aria-label={t("Delete")}
                    >
                      <Trash2Icon className="size-3.5" />
                    </Button>
                  </div>
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground">
                  <span>{t("Every {interval}", { interval: refreshIntervalLabel(plan.interval_minutes) })}</span>
                  <span>{t("Next {time}", { time: formatTime(plan.next_run_at) })}</span>
                  <span>{t("{pages} page(s), {size} rows/page", { pages: plan.pages, size: plan.size })}</span>
                  {plan.last_status && (
                    <span className={plan.last_status === "failed" ? "text-amber-600" : ""}>
                      {t("Last: {status}", { status: plan.last_status })}
                    </span>
                  )}
                  {plan.last_diff_id && (
                    <button
                      type="button"
                      onClick={() => void openDiff(plan)}
                      className="inline-flex items-center gap-1 rounded-full border bg-background px-2 py-0.5 text-[11px] text-muted-foreground transition-colors hover:border-primary/40 hover:text-foreground"
                    >
                      <GitCompareIcon className="size-3" />
                      {plan.last_diff_baseline
                        ? t("Baseline")
                        : t("+{added} / -{removed} / ~{changed}", {
                            added: plan.last_added_count,
                            removed: plan.last_removed_count,
                            changed: plan.last_changed_count,
                          })}
                    </button>
                  )}
                </div>
                {plan.last_error && <p className="mt-1 text-amber-600 text-[11px]">{plan.last_error}</p>}
              </div>
            ))}
          </div>
        )}
      </CardContent>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{editing ? t("Edit refresh plan") : t("New refresh plan")}</DialogTitle>
            <DialogDescription>
              {t(
                "Scheduled refresh uses the account pool and short-lived cache. Query pages are charged only when the cache misses.",
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label>{t("Name")}</Label>
                <Input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
              </div>
              <div className="space-y-1.5">
                <Label>{t("Interval")}</Label>
                <Select
                  value={String(form.interval_minutes)}
                  onValueChange={(value) => setForm({ ...form, interval_minutes: Number(value) })}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {REFRESH_INTERVALS.map((interval) => (
                      <SelectItem key={interval.value} value={String(interval.value)}>
                        {t(interval.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <div className="space-y-1.5">
              <Label>{t("FOFA query")}</Label>
              <Textarea
                rows={3}
                value={form.query}
                onChange={(e) => setForm({ ...form, query: e.target.value })}
                className="max-h-24 resize-none font-mono text-xs"
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t("Fields")}</Label>
              <Input
                value={form.fields}
                onChange={(e) => setForm({ ...form, fields: e.target.value })}
                className="font-mono text-xs"
              />
            </div>
            <div className="grid gap-3 sm:grid-cols-4">
              <div className="space-y-1.5">
                <Label>{t("Start page")}</Label>
                <Input
                  type="number"
                  min={1}
                  max={100}
                  value={form.page}
                  onChange={(e) => setForm({ ...form, page: Math.max(1, Number(e.target.value) || 1) })}
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t("Pages")}</Label>
                <Input
                  type="number"
                  min={1}
                  max={20}
                  value={form.pages}
                  onChange={(e) => setForm({ ...form, pages: Math.max(1, Number(e.target.value) || 1) })}
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t("Rows per page")}</Label>
                <Select value={String(form.size)} onValueChange={(value) => setForm({ ...form, size: Number(value) })}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {[50, 100, 200].map((size) => (
                      <SelectItem key={size} value={String(size)}>
                        {size}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <label className="flex items-center gap-2 self-end pb-2 text-sm">
                <Checkbox checked={form.full} onCheckedChange={(v) => setForm({ ...form, full: v === true })} />
                {t("Full search")}
              </label>
            </div>
            <div className="grid gap-2 rounded-md border bg-muted/20 px-3 py-2 text-sm sm:grid-cols-3">
              <label className="flex items-center gap-2">
                <Checkbox
                  checked={form.auto_import}
                  onCheckedChange={(v) => setForm({ ...form, auto_import: v === true })}
                />
                {t("Auto import")}
              </label>
              <label className="flex items-center gap-2">
                <Checkbox
                  checked={form.authorized}
                  onCheckedChange={(v) => setForm({ ...form, authorized: v === true })}
                />
                {t("Import authorized")}
              </label>
              <label className="flex items-center gap-2">
                <Checkbox checked={form.enabled} onCheckedChange={(v) => setForm({ ...form, enabled: v === true })} />
                {t("Enabled")}
              </label>
            </div>
            {form.auto_import && !form.authorized && (
              <p className="text-amber-600 text-xs">
                {t("Confirm that the operator is authorized to import these FOFA rows before saving.")}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDialogOpen(false)} disabled={busy === "save"}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void save()} disabled={busy === "save" || (form.auto_import && !form.authorized)}>
              {busy === "save" ? <Loader2Icon className="size-4 animate-spin" /> : <SaveIcon className="size-4" />}
              {t("Save plan")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={diffOpen} onOpenChange={setDiffOpen}>
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <GitCompareIcon className="size-4" />
              {t("Refresh plan changes")}
            </DialogTitle>
            <DialogDescription>
              {diffPlan?.name || (diffPlan ? `#${diffPlan.id}` : "")}
              {diffPlan ? ` · ${diffPlan.query}` : ""}
            </DialogDescription>
          </DialogHeader>
          {diffLoading ? (
            <div className="flex items-center justify-center py-12 text-muted-foreground text-sm">
              <Loader2Icon className="mr-2 size-4 animate-spin" /> {t("Loading changes…")}
            </div>
          ) : diff ? (
            <div className="space-y-4">
              {diff.baseline ? (
                <div className="rounded-md border border-dashed px-3 py-3 text-muted-foreground text-xs">
                  {t(
                    "This is the baseline run. Added, removed and changed rows are compared from the next successful run onward.",
                  )}
                </div>
              ) : (
                <div className="grid grid-cols-3 gap-2">
                  <div className="rounded-md border bg-emerald-500/5 px-3 py-2">
                    <p className="text-muted-foreground text-[11px]">{t("Added")}</p>
                    <p className="font-semibold text-emerald-600 text-lg tabular-nums">
                      +{formatNumber(diff.added_count)}
                    </p>
                  </div>
                  <div className="rounded-md border bg-rose-500/5 px-3 py-2">
                    <p className="text-muted-foreground text-[11px]">{t("Removed")}</p>
                    <p className="font-semibold text-lg text-rose-600 tabular-nums">
                      -{formatNumber(diff.removed_count)}
                    </p>
                  </div>
                  <div className="rounded-md border bg-amber-500/5 px-3 py-2">
                    <p className="text-muted-foreground text-[11px]">{t("Changed")}</p>
                    <p className="font-semibold text-amber-600 text-lg tabular-nums">
                      ~{formatNumber(diff.changed_count)}
                    </p>
                  </div>
                </div>
              )}
              {!diff.baseline && (
                <>
                  <p className="text-muted-foreground text-[11px]">
                    {t("Samples show at most 100 rows per section; the counts above are exact.")}
                  </p>
                  <div className="max-h-[55vh] space-y-3 overflow-y-auto pr-1">
                    <FofaDiffSection title={t("Added")} items={diff.added} empty={t("No new rows.")} tone="emerald" />
                    <FofaDiffSection
                      title={t("Removed")}
                      items={diff.removed}
                      empty={t("No removed rows.")}
                      tone="rose"
                    />
                    <FofaDiffSection
                      title={t("Changed")}
                      items={diff.changed}
                      empty={t("No changed rows.")}
                      tone="amber"
                      showChanges
                    />
                  </div>
                </>
              )}
            </div>
          ) : (
            <p className="py-8 text-center text-muted-foreground text-sm">{t("No changes available.")}</p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={() => setDiffOpen(false)}>
              {t("Close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog open={!!deleteTarget} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Delete this refresh plan?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("Only the schedule is removed. Preview runs and imported assets are kept.")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy === "delete"}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={(event) => {
                event.preventDefault();
                void remove();
              }}
              disabled={busy === "delete"}
            >
              {busy === "delete" ? t("Deleting…") : t("Delete plan")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

function FofaDiffSection({
  title,
  items,
  empty,
  tone,
  showChanges = false,
}: {
  title: string;
  items: AssetSourceDiffItem[];
  empty: string;
  tone: "emerald" | "rose" | "amber";
  showChanges?: boolean;
}) {
  const toneClass = tone === "emerald" ? "text-emerald-600" : tone === "rose" ? "text-rose-600" : "text-amber-600";
  return (
    <section className="overflow-hidden rounded-md border">
      <div className="flex items-center justify-between gap-2 border-b bg-muted/30 px-3 py-1.5">
        <p className={`font-medium text-xs ${toneClass}`}>{title}</p>
        <Badge variant="secondary" className="tabular-nums">
          {items.length}
        </Badge>
      </div>
      {items.length === 0 ? (
        <p className="px-3 py-3 text-muted-foreground text-xs">{empty}</p>
      ) : (
        <div className="divide-y">
          {items.map((item, index) => {
            const target = item.host || item.ip || item.external_id || item.key;
            const meta = [item.ip, item.port, item.protocol, item.title, item.server]
              .filter((value) => value !== undefined && value !== null && value !== "")
              .join(" · ");
            return (
              <div key={`${item.key}-${index}`} className="px-3 py-2">
                <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
                  <p className="truncate font-mono text-xs">{target}</p>
                  {meta && (
                    <p className="truncate text-[11px] text-muted-foreground" title={meta}>
                      {meta}
                    </p>
                  )}
                </div>
                {showChanges && item.changes && item.changes.length > 0 && (
                  <div className="mt-1 space-y-0.5">
                    {item.changes.map((change) => (
                      <p key={change.field} className="text-[11px] text-muted-foreground">
                        <span className="rounded bg-muted px-1 py-0.5 font-mono">{change.field}</span>{" "}
                        <span className="line-through">{change.before || "—"}</span>
                        <span className="mx-1">→</span>
                        <span className="text-foreground">{change.after || "—"}</span>
                      </p>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

function refreshIntervalLabel(minutes: number) {
  if (minutes < 60) return t("{minutes} min", { minutes });
  if (minutes < 1440) return t("{hours} h", { hours: Math.round(minutes / 60) });
  return t("{days} d", { days: Math.round(minutes / 1440) });
}

function formatTime(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function formatNumber(value?: number) {
  if (value === undefined || value === null) return "-";
  return new Intl.NumberFormat().format(value);
}

function AuthorizePanel({
  id,
  companyName,
  checked,
  onCheckedChange,
  busy,
  onConfirm,
  onCancel,
}: {
  id: string;
  companyName: string;
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  busy: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <div className="space-y-2.5 rounded-md border border-amber-500/30 bg-amber-500/5 px-3 py-2.5">
      <div className="flex items-start gap-2">
        <ShieldAlertIcon className="mt-0.5 size-4 shrink-0 text-amber-600" />
        <div className="min-w-0 space-y-1">
          <p className="font-medium text-xs">{t("Confirm authorization before importing")}</p>
          <p className="text-muted-foreground text-xs">
            {t(
              "FOFA results are third-party data. Confirm the operator holds written authorization for {company} before these rows enter the asset library.",
              { company: companyName },
            )}
          </p>
        </div>
      </div>
      <label htmlFor={id} className="flex cursor-pointer items-start gap-2 text-xs">
        <Checkbox
          id={id}
          checked={checked}
          onCheckedChange={(value) => onCheckedChange(value === true)}
          className="mt-0.5"
        />
        <span>{t("I confirm the written authorization for {company}.", { company: companyName })}</span>
      </label>
      <div className="flex items-center gap-2">
        <Button size="sm" className="h-7" onClick={onConfirm} disabled={!checked || busy}>
          {busy ? <Loader2Icon className="size-3.5 animate-spin" /> : <CheckCircle2Icon className="size-3.5" />}
          {t("Confirm and continue")}
        </Button>
        <Button variant="ghost" size="sm" className="h-7" onClick={onCancel} disabled={busy}>
          {t("Cancel")}
        </Button>
      </div>
    </div>
  );
}

function InfoStat({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="min-w-0 space-y-0.5">
      <p className="text-muted-foreground text-[11px]">{label}</p>
      <p className="truncate font-medium text-xs tabular-nums">{value}</p>
    </div>
  );
}

function AccountMetric({ label, value, accent }: { label: string; value: string; accent?: boolean }) {
  return (
    <div
      className={`rounded-lg border px-3 py-2.5 ${accent ? "border-amber-500/25 bg-amber-500/[0.06]" : "bg-muted/20"}`}
    >
      <p className="text-[10px] text-muted-foreground">{label}</p>
      <p className={`mt-1 font-semibold text-base tabular-nums ${accent ? "text-amber-600" : ""}`}>{value}</p>
    </div>
  );
}

function fofaStatusText(status: AssetSourceConfig | null, configured: boolean) {
  if (status?.last_test_ok) return t("Verified");
  if (configured) return t("Configured");
  return t("Not configured");
}

function fofaBadgeVariant(status: AssetSourceConfig | null, configured: boolean) {
  if (status?.last_test_ok) return "default" as const;
  if (configured) return "secondary" as const;
  return "outline" as const;
}

function scanTargets(targets: string[]): string[] {
  const out = new Set<string>();
  for (const raw of targets) {
    const value = raw.trim();
    if (!value) continue;
    if (/^https?:\/\//i.test(value)) {
      out.add(value);
      continue;
    }
    if (value.startsWith("[")) {
      const end = value.indexOf("]");
      out.add(end > 1 ? value.slice(1, end) : value);
      continue;
    }
    if (/^[^:]+:\d+$/.test(value)) {
      out.add(value.slice(0, value.lastIndexOf(":")));
      continue;
    }
    out.add(value);
  }
  return Array.from(out);
}
