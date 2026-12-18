"use client";

import * as React from "react";

import {
  BanIcon,
  LayersIcon,
  Loader2Icon,
  PencilIcon,
  PlusIcon,
  SearchIcon,
  ShieldCheckIcon,
  ShieldXIcon,
  Trash2Icon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { AssetInterceptKind, AssetInterceptRule } from "@/lib/types";

import { ConfirmDeleteDialog } from "../../_components/confirm-delete-dialog";
import { RuleStat } from "../../_components/rule-stat";
import {
  type AssetKindFilter,
  type AssetSourceFilter,
  type AssetStatusFilter,
  assetRuleStats,
  filterAssetRules,
} from "../../_state/asset-rule-view";
import {
  assetInterceptPageReducer,
  initialAssetInterceptPageState,
  type RuleForm,
} from "../_state/asset-intercept-page.reducer";

// ---- kind metadata ----

const KIND_OPTIONS: { value: AssetInterceptKind; label: string; group: string; placeholder: string }[] = [
  { value: "exact_domain", label: t("Domain (exact)"), group: "Exact match", placeholder: "example.gov.cn" },
  { value: "exact_ip", label: t("IP (exact)"), group: "Exact match", placeholder: "203.0.113.10" },
  { value: "exact_url", label: t("URL (exact)"), group: "Exact match", placeholder: "https://example.gov.cn/login" },
  { value: "domain_suffix", label: t("Domain (suffix)"), group: "Exact match", placeholder: "example.gov.cn" },
  { value: "fuzzy_domain", label: t("Domain (fuzzy)"), group: "Fuzzy match", placeholder: ".gov.cn" },
  { value: "fuzzy_ip", label: t("IP (fuzzy)"), group: "Fuzzy match", placeholder: "203.0.113." },
  { value: "fuzzy_url", label: t("URL (fuzzy)"), group: "Fuzzy match", placeholder: "/admin" },
  { value: "cidr", label: t("CIDR network"), group: "CIDR", placeholder: "192.168.0.0/16" },
];

const KIND_LABEL: Record<AssetInterceptKind, string> = Object.fromEntries(
  KIND_OPTIONS.map((o) => [o.value, o.label]),
) as Record<AssetInterceptKind, string>;

const KIND_GROUPS = ["Exact match", "Fuzzy match", "CIDR"] as const;

function KindBadge({ kind }: { kind: AssetInterceptKind }) {
  const fuzzy = kind.startsWith("fuzzy_");
  const cidr = kind === "cidr";
  return (
    <Badge
      variant="outline"
      className={
        cidr
          ? "border-sky-400 text-sky-600"
          : fuzzy
            ? "border-amber-400 text-amber-600"
            : "border-emerald-400 text-emerald-600"
      }
    >
      {KIND_LABEL[kind]}
    </Badge>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="space-y-1.5">
      <Label className="text-xs font-medium text-muted-foreground uppercase tracking-wide">{label}</Label>
      {children}
      {hint && <p className="text-[11px] text-muted-foreground">{hint}</p>}
    </div>
  );
}

// Light frontend validation (matching the backend: only exact_ip / cidr get format checks, the rest is left to the backend).
function frontValidate(form: RuleForm): string | null {
  const p = form.pattern.trim();
  if (!p) return t("Match content cannot be empty");
  if (form.kind === "cidr" && !/^[0-9a-fA-F:.]+\/\d{1,3}$/.test(p)) {
    return t("Invalid CIDR format, e.g. 192.168.0.0/16");
  }
  return null;
}

// ---- page ----

export function AssetInterceptPanel({ onCountChange }: { onCountChange?: (count: number) => void }) {
  const [state, dispatch] = React.useReducer(assetInterceptPageReducer, initialAssetInterceptPageState);
  const { items: rules } = state.list;
  const loading = !state.list.loaded;
  const { open, editing, form } = state.editor;
  const saving = state.requests.save.pending;
  const [query, setQuery] = React.useState("");
  const [kindFilter, setKindFilter] = React.useState<AssetKindFilter>("all");
  const [statusFilter, setStatusFilter] = React.useState<AssetStatusFilter>("all");
  const [sourceFilter, setSourceFilter] = React.useState<AssetSourceFilter>("all");
  const [pendingToggleIds, setPendingToggleIds] = React.useState<ReadonlySet<number>>(() => new Set());
  const [deleteTarget, setDeleteTarget] = React.useState<AssetInterceptRule | null>(null);
  const [deletePending, setDeletePending] = React.useState(false);

  const stats = React.useMemo(() => assetRuleStats(rules), [rules]);
  const rows = React.useMemo(
    () => filterAssetRules(rules, { query, kind: kindFilter, status: statusFilter, source: sourceFilter }),
    [rules, query, kindFilter, statusFilter, sourceFilter],
  );
  const queryActive = query.trim() !== "";
  const filtersActive = queryActive || kindFilter !== "all" || statusFilter !== "all" || sourceFilter !== "all";

  function clearFilters() {
    setQuery("");
    setKindFilter("all");
    setStatusFilter("all");
    setSourceFilter("all");
  }

  function filterByStatus(status: AssetStatusFilter) {
    setStatusFilter((current) => (current === status ? "all" : status));
    setSourceFilter("all");
  }

  function filterBySource(source: AssetSourceFilter) {
    setSourceFilter((current) => (current === source ? "all" : source));
    setStatusFilter("all");
  }

  const load = React.useCallback(async () => {
    try {
      dispatch({ type: "list/loaded", items: await api.assetInterceptRules() });
    } catch {
      toast.error(t("Failed to load asset interception rules"));
    } finally {
      dispatch({ type: "list/loadFinished" });
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    if (state.list.loaded) onCountChange?.(rules.length);
  }, [onCountChange, rules.length, state.list.loaded]);

  function set(patch: Partial<RuleForm>) {
    dispatch({ type: "formFieldChanged", patch });
  }

  function openNew() {
    dispatch({ type: "newRuleOpened" });
  }

  function openEdit(rule: AssetInterceptRule) {
    dispatch({ type: "editRuleOpened", rule });
  }

  async function handleSave() {
    const err = frontValidate(form);
    if (err) {
      toast.error(err);
      return;
    }
    const payload = { ...form, pattern: form.pattern.trim() };
    dispatch({ type: "request/started", key: "save" });
    try {
      if (editing) {
        await api.updateAssetInterceptRule(editing.id, payload);
        toast.success(t("Rule updated"));
      } else {
        await api.createAssetInterceptRule(payload);
        toast.success(t("Rule created"));
      }
      dispatch({ type: "editorOpenChanged", open: false });
      void load();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      dispatch({ type: "request/finished", key: "save" });
    }
  }

  async function confirmDelete() {
    if (!deleteTarget) return;
    setDeletePending(true);
    try {
      await api.deleteAssetInterceptRule(deleteTarget.id);
      toast.success(t("Rule deleted"));
      setDeleteTarget(null);
      void load();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setDeletePending(false);
    }
  }

  async function handleToggle(rule: AssetInterceptRule) {
    if (pendingToggleIds.has(rule.id)) return;
    setPendingToggleIds((prev) => new Set(prev).add(rule.id));
    try {
      await api.toggleAssetInterceptRule(rule.id, !rule.enabled);
      await load();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setPendingToggleIds((prev) => {
        const next = new Set(prev);
        next.delete(rule.id);
        return next;
      });
    }
  }

  const placeholder = KIND_OPTIONS.find((o) => o.value === form.kind)?.placeholder ?? "";

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="max-w-3xl space-y-1">
          <p className="text-xs text-muted-foreground">
            {t(
              "Global asset blocklist: matching domains / IPs / URLs / networks are intercepted; no operations run against them",
            )}
          </p>
          <p className="text-[11px] text-muted-foreground">
            {t(
              "Supports exact and fuzzy matching for domains / IPs / URLs, plus CIDR networks; ships with built-in fuzzy blocks for government (.gov / .gov.cn) and education (.edu / .edu.cn) sites",
            )}
          </p>
        </div>
        <Button onClick={openNew} size="sm" className="shrink-0">
          <PlusIcon className="h-4 w-4" />
          {t("Create rule")}
        </Button>
      </div>

      {!loading && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <RuleStat
            label={t("Total rules")}
            value={stats.total}
            hint={t("Matched globally before any operation")}
            icon={<LayersIcon className="h-4 w-4" />}
            tone="neutral"
            active={!filtersActive}
            onClick={clearFilters}
          />
          <RuleStat
            label={t("Enabled")}
            value={stats.enabled}
            hint={t("{count} disabled", { count: stats.disabled })}
            icon={<ShieldCheckIcon className="h-4 w-4" />}
            tone="emerald"
            active={statusFilter === "enabled" && sourceFilter === "all"}
            onClick={() => filterByStatus("enabled")}
          />
          <RuleStat
            label={t("Disabled")}
            value={stats.disabled}
            hint={t("{count} enabled", { count: stats.enabled })}
            icon={<ShieldXIcon className="h-4 w-4" />}
            tone="slate"
            active={statusFilter === "disabled" && sourceFilter === "all"}
            onClick={() => filterByStatus("disabled")}
          />
          <RuleStat
            label={t("Built-in")}
            value={stats.builtin}
            hint={t("{count} custom", { count: stats.custom })}
            icon={<BanIcon className="h-4 w-4" />}
            tone="amber"
            active={sourceFilter === "builtin"}
            onClick={() => filterBySource("builtin")}
          />
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("Search pattern or note")}
            aria-label={t("Search rules")}
            className="h-8 pr-8 pl-8 text-xs"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery("")}
              aria-label={t("Clear search")}
              className="absolute top-1/2 right-2 -translate-y-1/2 text-muted-foreground transition-colors hover:text-foreground"
            >
              <XIcon className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
        <Select value={kindFilter} onValueChange={(v) => setKindFilter(v as AssetKindFilter)}>
          <SelectTrigger size="sm" className="w-[128px] text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t("All types")}</SelectItem>
            <SelectItem value="exact">{t("Exact match")}</SelectItem>
            <SelectItem value="fuzzy">{t("Fuzzy match")}</SelectItem>
            <SelectItem value="cidr">{t("CIDR")}</SelectItem>
          </SelectContent>
        </Select>
        <Select value={statusFilter} onValueChange={(v) => setStatusFilter(v as AssetStatusFilter)}>
          <SelectTrigger size="sm" className="w-[128px] text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t("All statuses")}</SelectItem>
            <SelectItem value="enabled">{t("Enabled")}</SelectItem>
            <SelectItem value="disabled">{t("Disabled")}</SelectItem>
          </SelectContent>
        </Select>
        <span className="text-xs text-muted-foreground tabular-nums">
          {t("{shown} of {total} rules", { shown: rows.length, total: rules.length })}
        </span>
        {filtersActive && (
          <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={clearFilters}>
            <XIcon className="h-3.5 w-3.5" />
            {t("Clear filters")}
          </Button>
        )}
      </div>

      <Card>
        <CardContent className="p-0">
          {loading ? (
            <p className="p-6 text-sm text-muted-foreground">{t("Loading…")}</p>
          ) : rules.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 py-16 text-center">
              <BanIcon className="h-8 w-8 text-muted-foreground/40" />
              <p className="text-sm text-muted-foreground">{t("No asset interception rules yet")}</p>
              <Button size="sm" variant="outline" onClick={openNew}>
                <PlusIcon className="h-4 w-4" />
                {t("Create the first rule")}
              </Button>
            </div>
          ) : rows.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 py-16 text-center">
              <SearchIcon className="h-8 w-8 text-muted-foreground/40" />
              <p className="text-sm text-muted-foreground">{t("No rules match the current filters")}</p>
              <Button size="sm" variant="outline" onClick={clearFilters}>
                {t("Clear filters")}
              </Button>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow className="hover:bg-transparent">
                  <TableHead className="w-[44px] text-right">#</TableHead>
                  <TableHead className="w-[130px]">{t("Type")}</TableHead>
                  <TableHead>{t("Match content")}</TableHead>
                  <TableHead>{t("Note")}</TableHead>
                  <TableHead className="w-[64px] text-center">{t("Enabled")}</TableHead>
                  <TableHead className="w-[80px]" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map(({ rule, index }) => (
                  <TableRow key={rule.id} className={!rule.enabled ? "opacity-40" : ""}>
                    <TableCell className="text-right">
                      <span className="font-mono text-xs text-muted-foreground tabular-nums">{index + 1}</span>
                    </TableCell>
                    <TableCell>
                      <KindBadge kind={rule.kind} />
                    </TableCell>
                    <TableCell className="max-w-[280px]">
                      <button
                        type="button"
                        onClick={() => openEdit(rule)}
                        className="block max-w-full truncate rounded bg-muted px-1.5 py-0.5 text-left text-xs font-mono hover:bg-muted/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                        title={t("Edit rule")}
                      >
                        {rule.pattern}
                      </button>
                    </TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      <div className="flex items-center gap-1.5">
                        {rule.builtin && (
                          <Badge variant="secondary" className="shrink-0 px-1 py-0 text-[10px]">
                            {t("Built-in")}
                          </Badge>
                        )}
                        <span className="truncate">{rule.note}</span>
                      </div>
                    </TableCell>
                    <TableCell className="text-center">
                      <div className="flex items-center justify-center gap-1.5">
                        <Switch
                          checked={rule.enabled}
                          disabled={pendingToggleIds.has(rule.id)}
                          onCheckedChange={() => handleToggle(rule)}
                        />
                        {pendingToggleIds.has(rule.id) && (
                          <Loader2Icon className="h-3.5 w-3.5 animate-spin text-muted-foreground" />
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center justify-end gap-0.5">
                        <Button
                          size="icon"
                          variant="ghost"
                          className="h-7 w-7"
                          onClick={() => openEdit(rule)}
                          title={t("Edit rule")}
                          aria-label={t("Edit rule")}
                        >
                          <PencilIcon className="h-3.5 w-3.5" />
                        </Button>
                        <Button
                          size="icon"
                          variant="ghost"
                          className="h-7 w-7 text-destructive hover:text-destructive"
                          onClick={() => setDeleteTarget(rule)}
                          title={t("Delete")}
                          aria-label={t("Delete")}
                        >
                          <Trash2Icon className="h-3.5 w-3.5" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      {/* editor sheet */}
      <Sheet open={open} onOpenChange={(next) => dispatch({ type: "editorOpenChanged", open: next })}>
        <SheetContent side="right" className="flex flex-col gap-0 p-0 sm:max-w-md">
          <SheetHeader className="border-b px-6 py-4">
            <SheetTitle>{editing ? t("Edit asset interception rule") : t("Create asset interception rule")}</SheetTitle>
            <SheetDescription className="text-xs">
              {t("Target assets matching this rule are intercepted globally")}
            </SheetDescription>
          </SheetHeader>

          <div className="flex-1 min-h-0 overflow-y-auto px-6 py-5 space-y-5">
            <Field label={t("Match type")}>
              <Select value={form.kind} onValueChange={(v) => set({ kind: v as AssetInterceptKind })}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {KIND_GROUPS.map((g) => (
                    <React.Fragment key={g}>
                      <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                        {t(g)}
                      </div>
                      {KIND_OPTIONS.filter((o) => o.group === g).map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label}
                        </SelectItem>
                      ))}
                    </React.Fragment>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <Field
              label={t("Match content")}
              hint={
                form.kind === "cidr"
                  ? t("CIDR network, e.g. 192.168.0.0/16")
                  : form.kind.startsWith("fuzzy_")
                    ? t("Fuzzy match: hits when the target contains this content")
                    : t("Exact match: the target must equal this content exactly")
              }
            >
              <Input
                placeholder={placeholder}
                value={form.pattern}
                onChange={(e) => set({ pattern: e.target.value })}
              />
            </Field>

            <Field label={t("Note (optional)")}>
              <Textarea
                placeholder={t("Describe what this rule is for")}
                value={form.note}
                onChange={(e) => set({ note: e.target.value })}
                rows={2}
                className="resize-none"
              />
            </Field>

            <Separator />

            <div className="flex items-center gap-3">
              <Switch id="asset-rule-enabled" checked={form.enabled} onCheckedChange={(v) => set({ enabled: v })} />
              <Label htmlFor="asset-rule-enabled" className="cursor-pointer">
                {t("Enable this rule")}
              </Label>
            </div>
          </div>

          <SheetFooter className="border-t px-6 py-4 flex-row justify-end gap-2">
            <Button variant="outline" onClick={() => dispatch({ type: "editorOpenChanged", open: false })}>
              {t("Cancel")}
            </Button>
            <Button onClick={handleSave} disabled={saving}>
              {saving ? t("Saving…") : t("Save")}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      <ConfirmDeleteDialog
        open={deleteTarget !== null}
        onOpenChange={(next) => {
          if (!next && !deletePending) setDeleteTarget(null);
        }}
        description={
          deleteTarget
            ? t('Are you sure you want to delete asset interception rule "{pattern}"?', {
                pattern: deleteTarget.pattern,
              })
            : ""
        }
        pending={deletePending}
        onConfirm={confirmDelete}
      />
    </div>
  );
}
