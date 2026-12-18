"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import {
  ArrowUpRightIcon,
  BuildingIcon,
  CameraIcon,
  CheckIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ClockIcon,
  CopyIcon,
  DownloadIcon,
  ExternalLinkIcon,
  FileJsonIcon,
  FileSpreadsheetIcon,
  FingerprintIcon,
  FolderSync,
  GlobeIcon,
  ImageOffIcon,
  InboxIcon,
  InfoIcon,
  LayoutDashboardIcon,
  LinkIcon,
  LoaderCircleIcon,
  type LucideIcon,
  NetworkIcon,
  RefreshCwIcon,
  ServerIcon,
  ShieldAlertIcon,
  SmartphoneIcon,
  SparklesIcon,
  TablePropertiesIcon,
  Trash2Icon,
  WaypointsIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { AccessSessionList } from "@/components/access/access-session-list";
import { AssetDslSearch } from "@/components/asset-dsl-search";
import { CompanyAvatar } from "@/components/company-avatar";
import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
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
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Combobox,
  ComboboxCollection,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxGroup,
  ComboboxInput,
  ComboboxItem,
  ComboboxLabel,
  ComboboxList,
} from "@/components/ui/combobox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent } from "@/components/ui/tabs";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { useAssetFavicon } from "@/lib/asset-icons";
import { formatShortDateTime } from "@/lib/format";
import { httpHref } from "@/lib/http-href";
import {
  type OwnerScopeSelection,
  ownerScopeURLParams,
  readQuery,
  resolveOwnerScopeQuery,
  updateQuery,
} from "@/lib/navigation";
import { countryLabel } from "@/lib/region";
import { httpStatusTone } from "@/lib/status";
import type {
  Asset,
  AssetCollection,
  AssetCollectionBackfillResult,
  AssetCompletion,
  AssetCompletionLane,
  AssetFamilyDetail,
  AssetHealth,
  AssetOverview,
  AssetPlane,
  AssetProvenance,
  AssetQualityReport,
  AssetScanHistoryItem,
  AssetSourceKind,
  Company,
  NewAssetType,
  PostexSession,
} from "@/lib/types";
import { cn, copyText } from "@/lib/utils";
import { useActiveCompanyID, useCompanyStore } from "@/stores/company/company-store";

import { AppNetworkTargetsCard } from "./_components/app-network-targets-card";
import { ArtifactImage } from "./_components/artifact-image";
import {
  AssetFacetFilter,
  AssetFacetSidebar,
  buildFacetDSL,
  type FacetSelection,
} from "./_components/asset-facet-filter";
import { AssetFamiliesPanel, FamilyDetailBody, familyKey } from "./_components/asset-families";
import { AssetOverviewPanel } from "./_components/asset-overview";
import { planeText } from "./_components/asset-plane-i18n";
import { AssetPlanePanel } from "./_components/asset-plane-panel";
import { AssetPlaneSwitch } from "./_components/asset-plane-switch";
import { AssetPriorityCell, AssetPriorityDetail } from "./_components/asset-priority-detail";
import { assetsPageReducer, initialAssetsPageState } from "./_state/assets-page.reducer";

type AssetTypeTab = Asset["type"];
type AssetTab = "overview" | "families" | AssetTypeTab;
type CompanyFilterOption = {
  id: string;
  label: string;
  kind: "all" | "unassigned" | "company";
  count?: number;
  company?: Company;
};
type CompanyFilterGroup = {
  value: "scope" | "companies";
  label: string;
  items: CompanyFilterOption[];
};

const DATA_TABS: { key: AssetTypeTab; label: string; icon: LucideIcon; tone: string }[] = [
  { key: "root_domain", label: t("Root domains"), icon: GlobeIcon, tone: "bg-emerald-500/12 text-emerald-600" },
  { key: "ip", label: "IP", icon: NetworkIcon, tone: "bg-sky-500/12 text-sky-600" },
  { key: "subdomain", label: t("Subdomains"), icon: GlobeIcon, tone: "bg-violet-500/12 text-violet-600" },
  { key: "app", label: t("Apps"), icon: SmartphoneIcon, tone: "bg-amber-500/12 text-amber-600" },
  { key: "service", label: t("Services"), icon: ServerIcon, tone: "bg-blue-500/12 text-blue-600" },
  { key: "endpoint", label: t("Endpoints"), icon: LinkIcon, tone: "bg-rose-500/12 text-rose-600" },
];
const TABS: { key: AssetTab; label: string; icon: LucideIcon; tone: string }[] = [
  { key: "overview", label: t("Overview"), icon: LayoutDashboardIcon, tone: "bg-cyan-500/12 text-cyan-600" },
  { key: "families", label: t("Asset families"), icon: WaypointsIcon, tone: "bg-emerald-500/12 text-emerald-600" },
  ...DATA_TABS,
];
const TAB_KEYS = TABS.map((item) => item.key);
const PAGE_SIZES = [25, 50, 100, 200];
const ASSET_EXPORT_MAX_ROWS = 200000;
const ASSET_XLSX_MAX_ROWS = 100000;
const EXPORT_FORMATS = [
  { value: "xlsx", label: "Excel", icon: TablePropertiesIcon, tone: "text-blue-600", meta: ".xlsx · multi-sheet" },
  { value: "csv", label: "CSV", icon: FileSpreadsheetIcon, tone: "text-emerald-600", meta: ".csv · UTF-8 BOM" },
  { value: "json", label: "JSON", icon: FileJsonIcon, tone: "text-sky-600", meta: ".json · UTF-8" },
] as const;

const TAB_META = new Map(TABS.map((item) => [item.key, item]));

const QUALITY_REASON_LABEL: Record<string, string> = {
  invalid_hostname: t("Invalid hostname"),
  invalid_ip: t("Invalid IP"),
  invalid_url: t("Invalid URL"),
  invalid_method: t("Invalid method"),
  invalid_service: t("Invalid service"),
  invalid_app: t("Invalid app metadata"),
  oversized_metadata: t("Oversized metadata"),
  unspecified: t("Unspecified"),
};

const METHOD_COLOR: Record<string, string> = {
  GET: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  POST: "bg-blue-500/10 text-blue-700 dark:text-blue-400",
  PUT: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
  PATCH: "bg-orange-500/10 text-orange-700 dark:text-orange-400",
  DELETE: "bg-red-500/10 text-red-700 dark:text-red-400",
  HEAD: "bg-violet-500/10 text-violet-700 dark:text-violet-400",
  OPTIONS: "bg-muted text-muted-foreground",
};

const SOURCE_META: Record<AssetSourceKind, { label: string; dot: string; badge: string }> = {
  manual: {
    label: t("Manual"),
    dot: "bg-emerald-500",
    badge: "border-emerald-500/20 bg-emerald-500/8 text-emerald-700 dark:text-emerald-400",
  },
  scan: {
    label: t("Scan"),
    dot: "bg-sky-500",
    badge: "border-sky-500/20 bg-sky-500/8 text-sky-700 dark:text-sky-400",
  },
  agent: {
    label: t("Agent"),
    dot: "bg-violet-500",
    badge: "border-violet-500/20 bg-violet-500/8 text-violet-700 dark:text-violet-400",
  },
  fofa: {
    label: "FOFA",
    dot: "bg-amber-500",
    badge: "border-amber-500/20 bg-amber-500/8 text-amber-700 dark:text-amber-400",
  },
  scopesentry: {
    label: "ScopeSentry",
    dot: "bg-blue-500",
    badge: "border-blue-500/20 bg-blue-500/8 text-blue-700 dark:text-blue-400",
  },
  ct: {
    label: t("Certificate Transparency"),
    dot: "bg-cyan-500",
    badge: "border-cyan-500/20 bg-cyan-500/8 text-cyan-700 dark:text-cyan-400",
  },
  passive_dns: {
    label: t("Passive DNS"),
    dot: "bg-indigo-500",
    badge: "border-indigo-500/20 bg-indigo-500/8 text-indigo-700 dark:text-indigo-400",
  },
  import: {
    label: t("Import"),
    dot: "bg-slate-500",
    badge: "border-slate-500/20 bg-slate-500/8 text-slate-700 dark:text-slate-300",
  },
  system: {
    label: t("System"),
    dot: "bg-teal-500",
    badge: "border-teal-500/20 bg-teal-500/8 text-teal-700 dark:text-teal-400",
  },
  legacy: {
    label: t("Legacy source"),
    dot: "bg-muted-foreground/50",
    badge: "border-border bg-muted/40 text-muted-foreground",
  },
};

const UNKNOWN_SOURCE_META: { label: string; dot: string; badge: string } = {
  label: t("Unknown source"),
  dot: "bg-muted-foreground/50",
  badge: "border-border bg-muted/40 text-muted-foreground",
};

type AssetColumn = { label: string; className?: string };

export default function AssetsPage() {
  const router = useRouter();
  const storeCompanyId = useActiveCompanyID();
  const setCompany = useCompanyStore((store) => store.setCompany);
  const [urlOwnerScope] = useQueryState("owner_scope", "");
  const [urlCompany] = useQueryState("company_id", "");
  const [urlUnassigned] = useQueryState("unassigned", "");
  const resolvedOwnerScope = React.useMemo(
    () =>
      resolveOwnerScopeQuery({
        ownerScope: urlOwnerScope,
        companyId: urlCompany,
        unassigned: urlUnassigned,
        storeCompanyId,
      }),
    [storeCompanyId, urlCompany, urlOwnerScope, urlUnassigned],
  );
  const companyId = resolvedOwnerScope.companyId;
  const unassignedOnly = resolvedOwnerScope.unassigned;
  const ownerScope = resolvedOwnerScope.value;
  const [urlPlane] = useQueryState("plane", "external", ["external", "intranet", "cloud"]);
  const plane = urlPlane as AssetPlane;
  const [urlPlaneType] = useQueryState("type", "");
  const [urlTab, setUrlTab] = useQueryState("tab", "overview", TAB_KEYS);
  React.useEffect(() => {
    if (readQuery(window.location.search, "tab", "") === "company") router.replace("/function/companies");
  }, [router]);

  // owner_scope is the canonical query parameter. Legacy company_id/unassigned
  // links are still read and mirrored so back/forward and the sidebar agree.
  const companyPendingRef = React.useRef<string | null>(null);
  const lastURLScopeRef = React.useRef<string | null>(null);
  const companyInitRef = React.useRef(false);
  const companyFilterAnchorRef = React.useRef<HTMLDivElement | null>(null);
  const storeKey = storeCompanyId ? `company:${storeCompanyId}` : "";
  const syncStoreFromURL = React.useCallback(
    (selection: OwnerScopeSelection) => {
      const targetStoreKey = selection.kind === "company" ? `company:${selection.companyId}` : "";
      if (!selection.companyId) {
        if (storeKey !== "") {
          companyPendingRef.current = targetStoreKey;
          setCompany(null);
        }
        return;
      }
      if (storeKey !== targetStoreKey) {
        companyPendingRef.current = targetStoreKey;
        setCompany(selection.companyId);
      }
    },
    [setCompany, storeKey],
  );
  const selectOwnerScope = React.useCallback(
    (selection: OwnerScopeSelection, companyName?: string) => {
      const targetStoreKey = selection.kind === "company" ? `company:${selection.companyId}` : "";
      lastURLScopeRef.current = selection.value;
      if (storeKey !== targetStoreKey) {
        companyPendingRef.current = targetStoreKey;
        if (selection.companyId) setCompany(selection.companyId, companyName ?? "");
        else setCompany(null);
      }
      updateQuery(ownerScopeURLParams(selection), "replace");
    },
    [setCompany, storeKey],
  );
  React.useEffect(() => {
    if (plane === "intranet" && resolvedOwnerScope.kind === "unassigned") {
      selectOwnerScope({ kind: "all", companyId: null, value: "all" });
    }
  }, [plane, resolvedOwnerScope.kind, selectOwnerScope]);
  React.useEffect(() => {
    if (!companyInitRef.current) {
      companyInitRef.current = true;
      lastURLScopeRef.current = ownerScope;
      if (resolvedOwnerScope.source === "legacy") {
        updateQuery(ownerScopeURLParams(resolvedOwnerScope), "replace");
        syncStoreFromURL(resolvedOwnerScope);
      } else if (resolvedOwnerScope.source === "store") {
        updateQuery(ownerScopeURLParams(resolvedOwnerScope), "replace");
      } else if (resolvedOwnerScope.source === "owner_scope") {
        syncStoreFromURL(resolvedOwnerScope);
      }
      return;
    }
    if (ownerScope === lastURLScopeRef.current) return;
    lastURLScopeRef.current = ownerScope;
    if (resolvedOwnerScope.source === "owner_scope" || resolvedOwnerScope.source === "legacy") {
      if (resolvedOwnerScope.source === "legacy") {
        updateQuery(ownerScopeURLParams(resolvedOwnerScope), "replace");
      }
      syncStoreFromURL(resolvedOwnerScope);
    }
  }, [ownerScope, resolvedOwnerScope, syncStoreFromURL]);

  React.useEffect(() => {
    if (!companyInitRef.current) return;
    if (companyPendingRef.current !== null) {
      if (storeKey === companyPendingRef.current) companyPendingRef.current = null;
      return;
    }
    if (storeCompanyId) {
      const next: OwnerScopeSelection = {
        kind: "company",
        companyId: storeCompanyId,
        value: `company:${storeCompanyId}`,
      };
      if (next.value === ownerScope) return;
      lastURLScopeRef.current = next.value;
      updateQuery(ownerScopeURLParams(next), "replace");
      return;
    }
    if (ownerScope.startsWith("company:")) {
      const next: OwnerScopeSelection = { kind: "all", companyId: null, value: "all" };
      lastURLScopeRef.current = next.value;
      updateQuery(ownerScopeURLParams(next), "replace");
    }
  }, [storeCompanyId, storeKey, ownerScope]);
  const [state, dispatch] = React.useReducer(assetsPageReducer, urlTab, (initialTab) => ({
    ...initialAssetsPageState,
    filters: { ...initialAssetsPageState.filters, tab: initialTab },
  }));
  React.useEffect(() => {
    dispatch({ type: "tabChanged", tab: urlTab });
  }, [urlTab]);

  const tab = (TAB_KEYS.includes(urlTab as AssetTab) ? urlTab : "overview") as AssetTab;
  const { query } = state.filters;
  const [facets, setFacets] = React.useState<FacetSelection>({});
  const manualQuery = query.trim();
  const facetDSL = buildFacetDSL(facets);
  const effectiveQuery = manualQuery ? (facetDSL ? `(${manualQuery}) AND ${facetDSL}` : manualQuery) : facetDSL;
  const { page, size } = state.pagination;
  const { items: rows, total, loading, loaded } = state.list;
  const { rowsTab, dslError, refreshKey } = state.listInfo;
  const { companies, counts } = state.meta;
  const assetsRequestRef = React.useRef(0);
  const selected = state.selection;
  const { ids: deleteIds, open: deleteOpen, deleting } = state.assetDelete;

  const [detail, setDetail] = React.useState<Asset | null>(null);
  const [qualityReport, setQualityReport] = React.useState<AssetQualityReport | null>(null);
  const [qualityOpen, setQualityOpen] = React.useState(false);
  const [qualityRows, setQualityRows] = React.useState<Asset[]>([]);
  const [qualityTotal, setQualityTotal] = React.useState(0);
  const [qualityLoading, setQualityLoading] = React.useState(false);
  const [qualitySelected, setQualitySelected] = React.useState<Set<number>>(() => new Set());
  const [qualityReviewing, setQualityReviewing] = React.useState(false);
  const [overview, setOverview] = React.useState<AssetOverview | null>(null);
  const [health, setHealth] = React.useState<AssetHealth | null>(null);
  const [overviewLoading, setOverviewLoading] = React.useState(false);
  const [priorityRefreshing, setPriorityRefreshing] = React.useState(false);

  const selectPlane = React.useCallback(
    (next: AssetPlane) => {
      if (next === plane) return;
      updateQuery({
        plane: next === "external" ? null : next,
        type: null,
        tab: null,
      });
    },
    [plane],
  );
  const selectPlaneType = React.useCallback((next: string) => {
    updateQuery({ type: next && next !== "all" && next !== "overview" ? next : null });
  }, []);

  const setQuery = React.useCallback((value: string) => dispatch({ type: "queryChanged", query: value }), []);
  const setPage = React.useCallback(
    (value: React.SetStateAction<number>) => dispatch({ type: "pageChanged", page: value }),
    [],
  );
  const setSize = React.useCallback(
    (value: React.SetStateAction<number>) => dispatch({ type: "pageSizeChanged", size: value }),
    [],
  );

  const loadMeta = React.useCallback(() => {
    api
      .companies()
      .then((items) => dispatch({ type: "companiesLoaded", companies: items }))
      .catch(() => {
        /* Keep the last successful company snapshot. */
      });
    api
      .assetCounts("", companyId, unassignedOnly)
      .then((value) => dispatch({ type: "countsLoaded", counts: value }))
      .catch(() => {
        /* Keep the last successful counters. */
      });
  }, [companyId, unassignedOnly]);

  const loadQuality = React.useCallback(() => {
    api
      .assetQuality(companyId)
      .then(setQualityReport)
      .catch(() => {
        /* The quality banner is optional; a transient failure must not block the list. */
      });
  }, [companyId]);

  const loadOverview = React.useCallback(() => {
    setOverviewLoading(true);
    api
      .assetOverview(companyId, unassignedOnly)
      .then(setOverview)
      .catch(() => {
        /* The overview is informational; keep the last successful snapshot. */
      })
      .finally(() => setOverviewLoading(false));
  }, [companyId, unassignedOnly]);

  const loadHealth = React.useCallback(() => {
    api
      .assetHealth(companyId, unassignedOnly)
      .then(setHealth)
      .catch(() => {
        /* Health is advisory; keep the last snapshot on transient errors. */
      });
  }, [companyId, unassignedOnly]);

  const loadQualityRows = React.useCallback(async () => {
    setQualityLoading(true);
    try {
      const result = await api.suspiciousAssets("", 100, 0, companyId);
      setQualityRows(result.assets);
      setQualityTotal(result.total);
    } catch (e) {
      toast.error(t("Failed to load asset quality: {error}", { error: String((e as Error)?.message ?? e) }));
    } finally {
      setQualityLoading(false);
    }
  }, [companyId]);

  const refresh = React.useCallback(() => {
    loadMeta();
    if (plane === "external") {
      loadQuality();
      loadOverview();
      loadHealth();
    }
    dispatch({ type: "refreshRequested" });
    if (qualityOpen) void loadQualityRows();
  }, [loadMeta, loadQuality, loadOverview, loadHealth, loadQualityRows, qualityOpen, plane]);

  const refreshPriorities = React.useCallback(async () => {
    if (priorityRefreshing) return;
    setPriorityRefreshing(true);
    try {
      const refreshed = await api.refreshAssetPriorities(companyId, unassignedOnly);
      toast.success(
        t("Updated priorities for {count} assets", {
          count: refreshed.result?.asset_count ?? 0,
        }),
      );
      refresh();
    } catch (error) {
      toast.error(
        t("Failed to update asset priorities: {error}", { error: String((error as Error)?.message ?? error) }),
      );
    } finally {
      setPriorityRefreshing(false);
    }
  }, [companyId, unassignedOnly, priorityRefreshing, refresh]);

  React.useEffect(() => {
    loadMeta();
  }, [loadMeta]);

  React.useEffect(() => {
    if (plane !== "external") return;
    loadQuality();
    loadOverview();
    loadHealth();
  }, [plane, loadQuality, loadOverview, loadHealth]);

  React.useEffect(() => {
    if (plane === "external") return;
    setDetail(null);
  }, [plane]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a company or quick-filter change intentionally resets server pagination.
  React.useEffect(() => dispatch({ type: "pagination/pageChanged", page: 0 }), [companyId, unassignedOnly, facets]);

  // Quick-filter values belong to the active tab; carrying them across tabs
  // would silently turn most values into zero-result filters.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the tab value is the reset trigger.
  React.useEffect(() => setFacets({}), [tab]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: refreshKey is an explicit manual-reload trigger.
  React.useEffect(() => {
    if (plane !== "external") return;
    if (tab === "overview" || tab === "families") return;
    const request = ++assetsRequestRef.current;
    const dsl = effectiveQuery;
    dispatch({ type: "list/loadStarted" });
    const offset = page * size;
    const run = async () => {
      try {
        const result = dsl
          ? await api.searchAssets(dsl, tab, size, offset, companyId, unassignedOnly)
          : await api.assets(tab, size, offset, companyId, unassignedOnly);
        if (assetsRequestRef.current !== request) return;
        dispatch({ type: "listLoaded", tab, rows: result.assets, total: result.total });
      } catch (e) {
        if (assetsRequestRef.current !== request) return;
        dispatch({ type: "listLoadFailed", tab, error: String((e as Error)?.message ?? e) });
      } finally {
        if (assetsRequestRef.current === request) dispatch({ type: "list/loadFinished" });
      }
    };
    const timer = setTimeout(run, manualQuery ? 400 : 0);
    return () => {
      clearTimeout(timer);
      if (assetsRequestRef.current === request) assetsRequestRef.current++;
    };
  }, [plane, tab, page, size, effectiveQuery, manualQuery, refreshKey, companyId, unassignedOnly]);

  React.useEffect(() => {
    const lastPage = Math.max(0, Math.ceil(total / size) - 1);
    if (page > lastPage) setPage(lastPage);
  }, [page, size, total, setPage]);

  const companyById = React.useMemo(() => new Map(companies.map((company) => [company.id, company.name])), [companies]);
  const companyFilterOptions = React.useMemo<CompanyFilterOption[]>(
    () => [
      { id: "all", label: t("All companies"), kind: "all" },
      ...(plane === "intranet" ? [] : [{ id: "unassigned", label: t("Unassigned"), kind: "unassigned" as const }]),
      ...companies.map((company) => ({
        id: String(company.id),
        label: company.name,
        kind: "company" as const,
        count: plane === "external" ? company.asset_count : undefined,
        company,
      })),
    ],
    [companies, plane],
  );
  const companyFilterGroups = React.useMemo<CompanyFilterGroup[]>(() => {
    const companiesGroup = companyFilterOptions.filter((option) => option.kind === "company");
    const groups: CompanyFilterGroup[] = [
      {
        value: "scope",
        label: t("Scope"),
        items: companyFilterOptions.filter((option) => option.kind !== "company"),
      },
    ];
    if (companiesGroup.length > 0) {
      groups.push({ value: "companies", label: t("Companies"), items: companiesGroup });
    }
    return groups;
  }, [companyFilterOptions]);
  const selectedCompanyFilter =
    companyFilterOptions.find(
      (option) => option.id === (unassignedOnly ? "unassigned" : companyId ? String(companyId) : "all"),
    ) ?? companyFilterOptions[0];
  const companyName = (id?: number) => (id ? (companyById.get(id) ?? "") : "");
  const totalAssets = Object.values(counts).reduce((sum, count) => sum + count, 0);

  const selectTab = (value: string) => {
    setUrlTab(value);
    dispatch({ type: "tabChanged", tab: value });
  };

  const openDelete = (ids: number[]) => {
    dispatch({ type: "assetDeleteChanged", patch: { ids, open: true } });
  };

  const confirmDelete = async () => {
    dispatch({ type: "assetDeleteStarted" });
    try {
      const result = await api.deleteAssets(deleteIds);
      toast.success(t("Deleted {count} assets", { count: result.deleted }));
      dispatch({ type: "selection/cleared" });
      setQualitySelected(new Set());
      refresh();
    } catch (e) {
      toast.error(t("Delete failed: {error}", { error: String((e as Error)?.message ?? e) }));
    } finally {
      dispatch({ type: "assetDeleteFinished" });
    }
  };

  const markQualityValid = async () => {
    const ids = Array.from(qualitySelected);
    if (ids.length === 0 || qualityReviewing) return;
    setQualityReviewing(true);
    try {
      const result = await api.reviewAssetQuality(ids, "ok");
      toast.success(t("Marked {count} assets as valid", { count: result.updated }));
      setQualitySelected(new Set());
      refresh();
    } catch (e) {
      toast.error(t("Failed to review assets: {error}", { error: String((e as Error)?.message ?? e) }));
    } finally {
      setQualityReviewing(false);
    }
  };

  const [bulkEnriching, setBulkEnriching] = React.useState(false);
  const enrichSelected = async () => {
    const ids = Array.from(selected);
    if (ids.length === 0 || bulkEnriching) return;
    setBulkEnriching(true);
    try {
      const result = await api.enrichAssets(ids);
      const queued = result.queued ?? [];
      const dropped = result.dropped ?? [];
      const skipped = result.skipped ?? [];
      if (queued.length === 0) {
        if (dropped.length > 0) {
          toast.error(t("Some enrichment jobs were not queued"), {
            description: t("The enrichment queue is busy or these assets were enriched recently. Try again shortly."),
          });
        } else if (skipped.some((item) => item.startsWith("http:"))) {
          toast.message(t("Nothing to enrich"), {
            description: t(
              "HTTP enrichment skipped: link the asset to a task so the probe can run under its target scope.",
            ),
          });
        } else {
          toast.message(t("Nothing to enrich"), {
            description: t("These assets have no domain or HTTP URL."),
          });
        }
        return;
      }
      const queuedAssets = new Set(queued.map((item) => item.slice(item.indexOf(":") + 1))).size;
      dispatch({ type: "selection/cleared" });
      toast.success(t("Enrichment queued"), {
        description: t("{count} assets", { count: queuedAssets }),
      });
      if (dropped.length > 0) {
        toast.message(t("Some enrichment jobs were not queued"), {
          description: t("The enrichment queue is busy or these assets were enriched recently. Try again shortly."),
        });
      }
    } catch (e) {
      toast.error(t("Failed to queue enrichment: {error}", { error: String((e as Error)?.message ?? e) }));
    } finally {
      setBulkEnriching(false);
    }
  };

  const openQuality = () => {
    setQualityOpen(true);
    setQualitySelected(new Set());
    void loadQualityRows();
  };

  const toggleQuality = (id: number) => {
    setQualitySelected((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const [exportOpen, setExportOpen] = React.useState(false);
  const [exportFormat, setExportFormat] = React.useState<"csv" | "json" | "xlsx">("xlsx");
  const [exportScope, setExportScope] = React.useState<"current" | "company">("current");
  const [exporting, setExporting] = React.useState(false);
  const companyScopeAvailable = Boolean(companyId) && !unassignedOnly;
  const exportTabForcesCompany = tab === "overview" || tab === "families";
  const effectiveExportScope =
    (exportTabForcesCompany || exportScope === "company") && companyScopeAvailable ? "company" : "current";
  const exportCount = effectiveExportScope === "company" ? totalAssets : total;
  const exportMaxRows = exportFormat === "xlsx" ? ASSET_XLSX_MAX_ROWS : ASSET_EXPORT_MAX_ROWS;
  const exportTruncated = exportCount > exportMaxRows;
  const exportBlocked = exportTabForcesCompany && !companyScopeAvailable;
  const exportAssets = async () => {
    if (exporting || exportBlocked) return;
    setExporting(true);
    try {
      const result =
        effectiveExportScope === "company"
          ? await api.exportAssets({ format: exportFormat, companyId })
          : await api.exportAssets({
              format: exportFormat,
              type: tab,
              dsl: effectiveQuery || undefined,
              companyId,
              unassigned: unassignedOnly,
            });
      const { blob, filename, truncated } = result;
      const href = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = href;
      link.download = filename;
      document.body.appendChild(link);
      link.click();
      link.remove();
      URL.revokeObjectURL(href);
      setExportOpen(false);
      if (truncated) {
        toast.warning(t("Assets exported"), {
          description: t(
            "This result set exceeds the export limit; only the first {count} matching assets will be downloaded.",
            { count: exportMaxRows },
          ),
        });
      } else {
        toast.success(t("Assets exported"), {
          description: t("{count} assets", { count: exportCount }),
        });
      }
    } catch (error) {
      toast.error(t("Failed to export assets: {error}", { error: (error as Error).message }));
    } finally {
      setExporting(false);
    }
  };

  const [backfillOpen, setBackfillOpen] = React.useState(false);
  const [backfillPreview, setBackfillPreview] = React.useState<AssetCollectionBackfillResult | null>(null);
  const [backfillLoading, setBackfillLoading] = React.useState(false);
  const [backfillRunning, setBackfillRunning] = React.useState(false);
  const openBackfill = async () => {
    setBackfillOpen(true);
    setBackfillPreview(null);
    setBackfillLoading(true);
    try {
      const result = await api.assetCollectionBackfill({ companyId, limit: 200, dryRun: true });
      setBackfillPreview(result);
    } catch (error) {
      setBackfillOpen(false);
      toast.error(t("Failed to backfill collection: {error}", { error: (error as Error).message }));
    } finally {
      setBackfillLoading(false);
    }
  };
  const runBackfill = async () => {
    if (backfillRunning) return;
    setBackfillRunning(true);
    try {
      const result = await api.assetCollectionBackfill({ companyId, limit: 200, dryRun: false });
      setBackfillOpen(false);
      const queued = result.queued.length;
      if (queued === 0) {
        toast.info(t("Nothing to backfill right now."));
      } else {
        toast.success(
          t("Backfill queued: {queued} tasks, {skipped} skipped, {dropped} dropped.", {
            queued,
            skipped: result.skipped.length,
            dropped: result.dropped.length,
          }),
        );
        refresh();
      }
    } catch (error) {
      toast.error(t("Failed to backfill collection: {error}", { error: (error as Error).message }));
    } finally {
      setBackfillRunning(false);
    }
  };

  const searchBox = (
    <div className="w-full min-w-0 max-w-2xl">
      <AssetDslSearch
        query={query}
        onChange={setQuery}
        loading={loading}
        error={dslError}
        count={query.trim() ? total : undefined}
      />
    </div>
  );

  const companyFilter = (
    <div className="flex min-w-0 items-center gap-2">
      <span className="hidden items-center gap-1.5 text-muted-foreground text-xs sm:inline-flex">
        <BuildingIcon className="size-3.5" />
        {t("Filter by company")}
      </span>
      <Combobox
        items={companyFilterGroups}
        value={selectedCompanyFilter}
        onValueChange={(option) => {
          if (!option || option.kind === "all") {
            selectOwnerScope({ kind: "all", companyId: null, value: "all" });
            return;
          }
          if (option.kind === "unassigned") {
            selectOwnerScope({ kind: "unassigned", companyId: null, value: "unassigned" });
            return;
          }
          if (option.company) {
            selectOwnerScope(
              { kind: "company", companyId: option.company.id, value: `company:${option.company.id}` },
              option.company.name,
            );
          }
        }}
        itemToStringLabel={(option) => option.label}
        itemToStringValue={(option) => option.id}
      >
        <div ref={companyFilterAnchorRef} className="min-w-0">
          <ComboboxInput
            className="h-9 w-52 border-border/70 bg-background text-[13px] shadow-xs sm:w-60"
            placeholder={t("Search companies…")}
            showClear
            clearLabel={t("Clear")}
            triggerLabel={t("Filter by company")}
            aria-label={t("Filter by company")}
            leading={
              selectedCompanyFilter.kind === "company" && selectedCompanyFilter.company ? (
                <CompanyAvatar
                  name={selectedCompanyFilter.company.name}
                  logo={selectedCompanyFilter.company.logo_url}
                  shape="square"
                  className="size-5"
                  imageClassName="p-0"
                  fallbackClassName="text-[9px]"
                />
              ) : selectedCompanyFilter.kind === "unassigned" ? (
                <span className="flex size-5 items-center justify-center rounded-md bg-muted/60 text-muted-foreground ring-1 ring-border/60 ring-inset">
                  <InboxIcon className="size-3" />
                </span>
              ) : (
                <span className="flex size-5 items-center justify-center rounded-md bg-muted/60 text-muted-foreground ring-1 ring-border/60 ring-inset">
                  <BuildingIcon className="size-3" />
                </span>
              )
            }
          />
        </div>
        <ComboboxContent
          anchor={companyFilterAnchorRef}
          align="end"
          className="w-[19.5rem] overflow-hidden rounded-xl border border-border/70 bg-popover/95 shadow-xl ring-border/60 backdrop-blur sm:w-[22rem]"
        >
          <ComboboxEmpty>{t("No matching companies")}</ComboboxEmpty>
          <ComboboxList className="max-h-[min(20rem,var(--available-height))] p-1.5">
            {(group: CompanyFilterGroup) => (
              <ComboboxGroup key={group.value} items={group.items} className="pb-1.5 last:pb-0">
                <ComboboxLabel
                  className={cn(
                    "flex items-center justify-between px-2 pt-1.5 pb-1 font-medium text-[11px] text-muted-foreground/80 tracking-wide",
                    group.value === "companies" && "mt-0.5 border-border/50 border-t pt-2",
                  )}
                >
                  <span>{group.label}</span>
                  {group.value === "companies" && (
                    <span className="font-normal tabular-nums text-muted-foreground/60">{group.items.length}</span>
                  )}
                </ComboboxLabel>
                <ComboboxCollection>
                  {(option: CompanyFilterOption) => (
                    <ComboboxItem
                      key={option.id}
                      value={option}
                      className="gap-2.5 rounded-lg py-1.5 pr-8 pl-1.5 text-[13px] data-highlighted:bg-primary/10 data-highlighted:text-foreground data-selected:bg-primary/[0.07] data-selected:font-medium"
                    >
                      {option.kind === "company" && option.company ? (
                        <CompanyAvatar
                          name={option.company.name}
                          logo={option.company.logo_url}
                          shape="square"
                          className="size-6"
                          imageClassName="p-0.5"
                          fallbackClassName="text-[10px]"
                        />
                      ) : (
                        <span
                          className={cn(
                            "flex size-6 shrink-0 items-center justify-center rounded-lg ring-1 ring-inset",
                            option.kind === "all"
                              ? "bg-primary/10 text-primary ring-primary/15"
                              : "bg-muted/60 text-muted-foreground ring-border/60",
                          )}
                        >
                          {option.kind === "unassigned" ? (
                            <InboxIcon className="size-3.5" />
                          ) : (
                            <BuildingIcon className="size-3.5" />
                          )}
                        </span>
                      )}
                      <span className="min-w-0 flex-1 truncate" title={option.label}>
                        {option.label}
                      </span>
                      {option.kind === "company" && option.count != null && (
                        <span
                          className={cn(
                            "ml-auto shrink-0 rounded-md px-1.5 py-0.5 font-medium text-[11px] tabular-nums ring-1 ring-border/50 ring-inset",
                            (option.count ?? 0) > 0
                              ? "bg-muted/60 text-foreground/80"
                              : "bg-muted/30 text-muted-foreground/60",
                          )}
                        >
                          {option.count ?? 0}
                        </span>
                      )}
                    </ComboboxItem>
                  )}
                </ComboboxCollection>
              </ComboboxGroup>
            )}
          </ComboboxList>
          <div className="flex items-center gap-1.5 border-border/60 border-t bg-muted/20 px-3 py-2 text-[11px] text-muted-foreground">
            <InfoIcon className="size-3.5 shrink-0" />
            <span>{t("Applies to all asset tabs")}</span>
          </div>
        </ComboboxContent>
      </Combobox>
    </div>
  );

  return (
    <div className="flex h-[calc(100vh-6rem)] min-h-0 flex-col gap-3">
      <PageHeader
        title={t("Assets")}
        description={
          plane === "external"
            ? t("Unified inventory from recon, scans, and agent-reported assets.")
            : plane === "intranet"
              ? planeText(
                  "主机、AD 域与身份，以及内网可横向访问的服务、应用和接口。",
                  "Hosts, AD domains and identities, plus reachable internal services, apps and endpoints.",
                )
              : planeText(
                  "以 Entra ID 云目录为核心：租户、身份主体、应用与服务主体、设备及其权限关系。",
                  "Entra ID directory surface: tenants, identities, apps and service principals, devices and permissions.",
                )
        }
        tabs={
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <AssetPlaneSwitch value={plane} onChange={selectPlane} />
            <div className="ml-auto min-w-0">{companyFilter}</div>
          </div>
        }
        actions={
          <>
            {plane === "external" && (
              <Badge variant="secondary" className="h-7 px-2.5 font-normal text-xs tabular-nums">
                {t("{count} assets in total", { count: totalAssets })}
              </Badge>
            )}
            <Button variant="outline" size="sm" asChild>
              <Link href="/function/companies">
                <BuildingIcon className="size-4" />
                {t("Companies")}
              </Link>
            </Button>
            {plane === "external" && (
              <>
                <Button variant="outline" size="sm" asChild>
                  <Link href="/function/sync">
                    <FolderSync className="size-4" />
                    {t("Asset Sync")}
                  </Link>
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={exporting || (exportTabForcesCompany && !companyScopeAvailable)}
                  title={exportTabForcesCompany && !companyScopeAvailable ? t("Select a company first.") : undefined}
                  onClick={() => {
                    if (exportTabForcesCompany) setExportScope("company");
                    setExportOpen(true);
                  }}
                >
                  <DownloadIcon className="size-4" />
                  {exporting ? t("Exporting…") : t("Export")}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={priorityRefreshing}
                  title={t(
                    "Recalculate asset priorities from stored evidence; no scans or network probes are started.",
                  )}
                  onClick={() => void refreshPriorities()}
                >
                  <SparklesIcon className={cn("size-4", priorityRefreshing && "animate-pulse")} />
                  {priorityRefreshing ? t("Updating…") : t("Update asset priorities")}
                </Button>
                <RefreshButton busy={loading} onClick={refresh} />
              </>
            )}
          </>
        }
      />

      {plane === "external" && qualityReport && qualityReport.suspicious > 0 && (
        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-amber-500/25 bg-amber-500/[0.06] px-3 py-2">
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-amber-500/12 text-amber-600">
            <ShieldAlertIcon className="size-4" />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="font-medium text-sm">{t("Data quality")}</span>
              <span className="text-muted-foreground text-xs">
                {t("Hidden suspicious assets: {count}", { count: qualityReport.suspicious })}
              </span>
            </div>
            <div className="mt-1 flex flex-wrap gap-1">
              {Object.entries(qualityReport.reasons)
                .slice(0, 5)
                .map(([reason, count]) => (
                  <Badge key={reason} variant="outline" className="border-amber-500/25 bg-background/50 text-[10px]">
                    {QUALITY_REASON_LABEL[reason] ?? reason}
                    <span className="ml-1 tabular-nums text-muted-foreground">{count}</span>
                  </Badge>
                ))}
            </div>
          </div>
          <Button variant="outline" size="sm" className="border-amber-500/30 bg-background/60" onClick={openQuality}>
            {t("Review")}
          </Button>
        </div>
      )}

      {plane === "external" ? (
        <Tabs value={tab} onValueChange={selectTab} className="flex min-h-0 min-w-0 flex-1 flex-col gap-3">
          <div role="tablist" className="flex flex-wrap items-center gap-1">
            {TABS.map((item) => {
              const active = tab === item.key;
              return (
                <button
                  key={item.key}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => selectTab(item.key)}
                  className={cn(
                    "inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors",
                    active
                      ? "border-primary/35 bg-primary/8 text-foreground"
                      : "border-transparent text-muted-foreground hover:bg-muted/50 hover:text-foreground",
                  )}
                >
                  <item.icon className={cn("size-3.5", active && "text-primary")} />
                  <span>{item.label}</span>
                  {item.key !== "families" && (
                    <span
                      className={cn(
                        "rounded px-1.5 py-0.5 text-[10px] tabular-nums",
                        active ? "bg-primary/10 text-primary" : "bg-muted text-muted-foreground",
                      )}
                    >
                      {item.key === "overview" ? totalAssets : (counts[item.key] ?? 0)}
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          <div className="flex flex-wrap items-start gap-2">
            {tab !== "overview" && tab !== "families" && searchBox}
            {tab !== "overview" && tab !== "families" && (
              <div className="mt-[5px] flex min-w-0 flex-wrap items-center gap-2">
                <AssetFacetFilter
                  type={tab}
                  companyId={companyId}
                  unassigned={unassignedOnly}
                  selection={facets}
                  onChange={setFacets}
                />
              </div>
            )}
            {tab !== "overview" && tab !== "families" && (
              <div className="ml-auto mt-[5px] shrink-0 rounded-full border border-border/60 bg-muted/25 px-2.5 py-1 font-medium text-[11px] text-muted-foreground tabular-nums">
                {t("{count} assets", { count: total })}
              </div>
            )}
          </div>

          {tab === "overview" ? (
            <AssetOverviewPanel
              overview={overview}
              health={health}
              quality={qualityReport}
              tabs={DATA_TABS}
              companyName={companyId ? companyName(companyId) : undefined}
              unassigned={unassignedOnly}
              loading={overviewLoading}
              onOpenType={(type) => selectTab(type)}
              onOpenCompany={(id, name) => {
                selectOwnerScope({ kind: "company", companyId: id, value: `company:${id}` }, name);
                selectTab("root_domain");
              }}
              onOpenUnassigned={() => {
                selectOwnerScope({ kind: "unassigned", companyId: null, value: "unassigned" });
                selectTab("root_domain");
              }}
              onReviewQuality={openQuality}
              onRefresh={refresh}
              onBackfillCollection={() => void openBackfill()}
            />
          ) : tab === "families" ? (
            <AssetFamiliesPanel
              companyId={companyId}
              unassigned={unassignedOnly}
              onOpenAsset={setDetail}
              onOpenType={(type, nextQuery) => {
                selectTab(type);
                if (nextQuery) setQuery(nextQuery);
              }}
            />
          ) : (
            <div className="flex min-h-0 min-w-0 flex-1 gap-3">
              <AssetFacetSidebar
                type={tab}
                companyId={companyId}
                unassigned={unassignedOnly}
                selection={facets}
                onChange={setFacets}
              />
              <TabsContent value={tab} className="mt-0 flex min-h-0 min-w-0 flex-1 flex-col">
                {selected.size > 0 && (
                  <div
                    role="status"
                    aria-live="polite"
                    className="mb-2 flex flex-wrap items-center gap-2 rounded-xl border border-primary/20 bg-primary/[0.045] px-3 py-1.5"
                  >
                    <Badge variant="secondary" className="h-6 px-2 font-medium tabular-nums">
                      {t("{count} selected", { count: selected.size })}
                    </Badge>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="h-7 px-2 text-xs text-muted-foreground"
                      onClick={() => dispatch({ type: "selection/cleared" })}
                    >
                      <XIcon className="size-3.5" />
                      {t("Clear selection")}
                    </Button>
                    <div className="ml-auto flex items-center gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={bulkEnriching}
                        onClick={() => void enrichSelected()}
                      >
                        <SparklesIcon className="size-3.5" />
                        {bulkEnriching ? t("Enriching…") : t("Enrich")}
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
                        onClick={() => openDelete(Array.from(selected))}
                      >
                        <Trash2Icon className="size-3.5" />
                        {t("Delete selected ({count})", { count: selected.size })}
                      </Button>
                    </div>
                  </div>
                )}
                {renderAssetTable(tab)}
              </TabsContent>
            </div>
          )}
        </Tabs>
      ) : (
        <AssetPlanePanel
          plane={plane}
          ownerScope={ownerScope}
          type={urlPlaneType}
          onTypeChange={selectPlaneType}
          companies={companies}
        />
      )}

      <AlertDialog open={deleteOpen} onOpenChange={(open) => dispatch({ type: "assetDeleteChanged", patch: { open } })}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Confirm delete")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("This will permanently delete {count} asset records. This action cannot be undone.", {
                count: deleteIds.length,
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(event) => {
                event.preventDefault();
                void confirmDelete();
              }}
              disabled={deleting}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              {deleting ? t("Deleting…") : t("Confirm delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={backfillOpen} onOpenChange={(open) => !backfillRunning && setBackfillOpen(open)}>
        <AlertDialogContent className="sm:max-w-xl">
          <AlertDialogHeader>
            <AlertDialogTitle className="flex items-center gap-2">
              <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
                <RefreshCwIcon className="size-4" />
              </span>
              {t("Backfill collection data")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "Re-collect structured DNS, HTTP, certificate and ASN data for historical assets. Up to {count} assets are queued per run; completed lanes are cooled down for 7 days.",
                { count: 200 },
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <div className="rounded-xl border border-border/70 bg-muted/20 p-4">
            {backfillLoading ? (
              <p className="flex items-center gap-2 text-muted-foreground text-sm">
                <LoaderCircleIcon className="size-4 animate-spin" />
                {t("Checking backfill candidates…")}
              </p>
            ) : backfillPreview && backfillPreview.counts.assets > 0 ? (
              <div className="space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <span className="text-muted-foreground text-xs">{t("Assets to backfill")}</span>
                  <Badge variant="secondary" className="font-medium tabular-nums">
                    {backfillPreview.counts.assets}
                  </Badge>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  <Badge variant="outline" className="gap-1.5 bg-background/50 font-normal">
                    DNS · {backfillPreview.counts.dns}
                  </Badge>
                  <Badge variant="outline" className="gap-1.5 bg-background/50 font-normal">
                    HTTP · {backfillPreview.counts.http}
                  </Badge>
                  <Badge variant="outline" className="gap-1.5 bg-background/50 font-normal">
                    ASN · {backfillPreview.counts.identity}
                  </Badge>
                  <Badge variant="outline" className="gap-1.5 bg-background/50 font-normal">
                    {t("External discovery")} · {backfillPreview.counts.discovery}
                  </Badge>
                </div>
              </div>
            ) : (
              <p className="text-muted-foreground text-sm">{t("Nothing to backfill right now.")}</p>
            )}
          </div>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={backfillRunning}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              disabled={backfillLoading || backfillRunning || !backfillPreview || backfillPreview.counts.assets === 0}
              onClick={(event) => {
                event.preventDefault();
                void runBackfill();
              }}
            >
              {backfillRunning ? (
                <LoaderCircleIcon className="size-4 animate-spin" />
              ) : (
                <RefreshCwIcon className="size-4" />
              )}
              {t("Start backfill")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog
        open={exportOpen}
        onOpenChange={(open) => {
          if (!exporting) setExportOpen(open);
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
                <DownloadIcon className="size-4" />
              </span>
              {t("Export assets")}
            </DialogTitle>
            <DialogDescription>
              {effectiveExportScope === "company"
                ? t("Export every asset in this company, ignoring the current tab, search, and quick filters.")
                : t("Export every asset matching the current tab, search, and quick filters.")}
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-5 py-1">
            <div className="grid gap-2">
              <span className="text-muted-foreground text-xs">{t("Export format")}</span>
              <RadioGroup
                value={exportFormat}
                onValueChange={(value) => setExportFormat(value as "csv" | "json" | "xlsx")}
                className="grid grid-cols-3 gap-2"
              >
                {EXPORT_FORMATS.map((item) => (
                  <label
                    key={item.value}
                    htmlFor={`asset-export-format-${item.value}`}
                    className={cn(
                      "flex cursor-pointer flex-col gap-2 rounded-xl border p-3 transition-colors",
                      exportFormat === item.value
                        ? "border-primary/45 bg-primary/[0.06] shadow-sm"
                        : "border-border/70 bg-background/40 hover:border-border hover:bg-muted/30",
                    )}
                  >
                    <span className="flex items-center justify-between gap-2">
                      <span className="flex min-w-0 items-center gap-1.5 font-medium text-sm">
                        <item.icon className={cn("size-4 shrink-0", item.tone)} />
                        <span className="truncate">{item.label}</span>
                      </span>
                      <RadioGroupItem id={`asset-export-format-${item.value}`} value={item.value} />
                    </span>
                    <span className="truncate font-mono text-[10px] text-muted-foreground">{item.meta}</span>
                  </label>
                ))}
              </RadioGroup>
            </div>

            <div className="grid gap-2">
              <span className="text-muted-foreground text-xs">{t("Export scope")}</span>
              <div className="grid grid-cols-2 gap-2">
                <button
                  type="button"
                  disabled={exportTabForcesCompany}
                  onClick={() => setExportScope("current")}
                  className={cn(
                    "rounded-xl border p-3 text-left transition-colors",
                    exportTabForcesCompany && "cursor-not-allowed opacity-55",
                    effectiveExportScope === "current"
                      ? "border-primary/45 bg-primary/[0.06] shadow-sm"
                      : "border-border/70 bg-background/40 hover:border-border hover:bg-muted/30",
                  )}
                >
                  <span className="flex items-center justify-between gap-2">
                    <span className="flex min-w-0 items-center gap-1.5 font-medium text-sm">
                      <LayoutDashboardIcon className="size-4 shrink-0 text-cyan-600" />
                      <span className="truncate">{t("Current view")}</span>
                    </span>
                    <span className="shrink-0 text-muted-foreground text-xs tabular-nums">{total}</span>
                  </span>
                  <span className="mt-1.5 block text-[11px] text-muted-foreground leading-relaxed">
                    {exportTabForcesCompany
                      ? t("Not available on this page.")
                      : t("Current tab with the active search and quick filters.")}
                  </span>
                </button>
                <button
                  type="button"
                  disabled={!companyScopeAvailable}
                  onClick={() => setExportScope("company")}
                  className={cn(
                    "rounded-xl border p-3 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-55",
                    effectiveExportScope === "company"
                      ? "border-primary/45 bg-primary/[0.06] shadow-sm"
                      : "border-border/70 bg-background/40 hover:border-border hover:bg-muted/30",
                  )}
                >
                  <span className="flex items-center justify-between gap-2">
                    <span className="flex min-w-0 items-center gap-1.5 font-medium text-sm">
                      <BuildingIcon className="size-4 shrink-0 text-emerald-600" />
                      <span className="truncate">{t("Entire company")}</span>
                    </span>
                    <span className="shrink-0 text-muted-foreground text-xs tabular-nums">{totalAssets}</span>
                  </span>
                  <span className="mt-1.5 block text-[11px] text-muted-foreground leading-relaxed">
                    {companyScopeAvailable ? t("All asset types") : t("Select a company first.")}
                  </span>
                </button>
              </div>
            </div>

            <p className="text-muted-foreground text-xs">
              {t("Pagination does not limit the export; every matching row is included, not just the current page.")}
            </p>

            {exportTruncated ? (
              <div className="flex items-start gap-2.5 rounded-lg border border-amber-500/25 bg-amber-500/[0.06] px-3 py-2.5 text-amber-800 text-xs dark:text-amber-300">
                <ShieldAlertIcon className="mt-0.5 size-4 shrink-0" />
                <p className="leading-relaxed">
                  {t(
                    "This result set exceeds the export limit; only the first {count} matching assets will be downloaded.",
                    { count: exportMaxRows },
                  )}
                </p>
              </div>
            ) : (
              <p className="text-muted-foreground text-[11px]">
                {exportFormat === "xlsx"
                  ? t("Up to {count} assets per Excel export.", { count: exportMaxRows })
                  : t("Up to {count} assets per export.", { count: exportMaxRows })}
              </p>
            )}
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => setExportOpen(false)} disabled={exporting}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void exportAssets()} disabled={exporting || exportCount === 0 || exportBlocked}>
              {exporting ? <LoaderCircleIcon className="size-4 animate-spin" /> : <DownloadIcon className="size-4" />}
              {exporting ? t("Exporting…") : t("Export")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AssetDetailSheet
        asset={detail}
        companyId={companyId}
        unassigned={unassignedOnly}
        companyName={companyName}
        onClose={() => setDetail(null)}
        onAssetUpdated={(next) => setDetail((current) => (current?.id === next.id ? next : current))}
        onRefresh={refresh}
        onOpenAsset={(next) => setDetail(next)}
        onOpenType={(type, nextQuery) => {
          setDetail(null);
          selectTab(type);
          if (nextQuery) setQuery(nextQuery);
        }}
      />

      <Sheet open={qualityOpen} onOpenChange={setQualityOpen}>
        <SheetContent className="w-full! max-w-none! gap-0 p-0 sm:w-[720px]! sm:max-w-[720px]!">
          <SheetHeader className="border-b p-5">
            <SheetTitle className="flex items-center gap-2">
              <ShieldAlertIcon className="size-4 text-amber-600" />
              {t("Data quality")}
            </SheetTitle>
            <SheetDescription>{t("Hidden suspicious assets: {count}", { count: qualityTotal })}</SheetDescription>
          </SheetHeader>
          <div className="flex-1 overflow-auto">
            <Table className="min-w-[620px]">
              <TableHeader className="sticky top-0 z-10 bg-background">
                <TableRow>
                  <TableHead className="w-9">
                    <Checkbox
                      checked={qualityRows.length > 0 && qualitySelected.size === qualityRows.length}
                      onCheckedChange={(checked) =>
                        setQualitySelected(new Set(checked ? qualityRows.map((asset) => asset.id) : []))
                      }
                    />
                  </TableHead>
                  <TableHead>{t("Asset")}</TableHead>
                  <TableHead className="w-28">{t("Type")}</TableHead>
                  <TableHead className="w-40">{t("Reason")}</TableHead>
                  <TableHead className="w-36">{t("Company")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {qualityLoading ? (
                  <TableRow>
                    <TableCell colSpan={5} className="py-12 text-center text-muted-foreground text-sm">
                      {t("Loading…")}
                    </TableCell>
                  </TableRow>
                ) : qualityRows.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className="py-12 text-center text-muted-foreground text-sm">
                      {t("No suspicious assets")}
                    </TableCell>
                  </TableRow>
                ) : (
                  qualityRows.map((asset) => (
                    <TableRow key={asset.id}>
                      <TableCell>
                        <Checkbox
                          checked={qualitySelected.has(asset.id)}
                          onCheckedChange={() => toggleQuality(asset.id)}
                        />
                      </TableCell>
                      <TableCell>
                        <AssetIdentity
                          asset={asset}
                          title={assetPrimary(asset)}
                          subtitle={assetSubtitle(asset)}
                          tone={TAB_META.get(asset.type)?.tone}
                        />
                      </TableCell>
                      <TableCell>
                        <TypeBadge type={asset.type} />
                      </TableCell>
                      <TableCell>
                        <span className="text-xs">
                          {QUALITY_REASON_LABEL[asset.quality_reason ?? ""] ?? t("Unspecified")}
                        </span>
                      </TableCell>
                      <TableCell>
                        <CompanyCell name={companyName(asset.company_id)} />
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
          <div className="flex items-center justify-between gap-2 border-t p-3">
            <span className="text-muted-foreground text-xs tabular-nums">
              {qualitySelected.size > 0
                ? t("{count} selected", { count: qualitySelected.size })
                : t("{count} assets", { count: qualityTotal })}
            </span>
            <div className="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={qualitySelected.size === 0 || qualityReviewing}
                onClick={() => void markQualityValid()}
              >
                <CheckIcon className="size-3.5" />
                {qualityReviewing ? t("Saving…") : t("Mark valid ({count})", { count: qualitySelected.size })}
              </Button>
              <Button
                variant="destructive"
                size="sm"
                disabled={qualitySelected.size === 0}
                onClick={() => openDelete(Array.from(qualitySelected))}
              >
                <Trash2Icon className="size-3.5" />
                {t("Delete selected ({count})", { count: qualitySelected.size })}
              </Button>
            </div>
          </div>
        </SheetContent>
      </Sheet>
    </div>
  );

  function renderAssetTable(type: AssetTypeTab) {
    const data = rowsTab === type ? rows : [];
    const common = {
      loaded,
      loading,
      total,
      page,
      size,
      onSize: setSize,
      onPage: setPage,
      rows: data,
      selected,
      onToggleAll: (ids: number[]) => dispatch({ type: "pageRowsToggled", ids }),
      onOpen: setDetail,
      onDelete: openDelete,
      onToggle: (id: number) => dispatch({ type: "selection/toggled", id }),
      companyName,
    };
    switch (type) {
      case "root_domain":
        return (
          <AssetTable
            {...common}
            columns={[
              { label: t("Domain"), className: "w-[30%]" },
              { label: t("Priority"), className: "w-32" },
              { label: t("ICP filing"), className: "w-44" },
              { label: t("Company"), className: "w-44" },
              { label: t("Last seen"), className: "w-32" },
            ]}
          >
            {data.map((asset) => (
              <AssetRow key={asset.id} asset={asset} {...common}>
                <TableCell className="min-w-0">
                  <AssetIdentity
                    asset={asset}
                    title={textOrDash(asset.domain)}
                    subtitle={firstNonEmpty(asset.icp)}
                    tone={TAB_META.get(asset.type)?.tone}
                  />
                </TableCell>
                <TableCell>
                  <AssetPriorityCell asset={asset} />
                </TableCell>
                <TableCell>
                  <span className="block truncate text-xs">{textOrDash(asset.icp)}</span>
                </TableCell>
                <TableCell>
                  <CompanyCell name={companyName(asset.company_id)} />
                </TableCell>
                <LastSeenCell value={asset.last_seen} />
              </AssetRow>
            ))}
          </AssetTable>
        );
      case "ip":
        return (
          <AssetTable
            {...common}
            columns={[
              { label: "IP", className: "w-40" },
              { label: t("Priority"), className: "w-32" },
              { label: t("C-segment"), className: "w-40" },
              { label: t("Open ports"), className: "w-56" },
              { label: t("Bound domains"), className: "w-60" },
              { label: t("Company"), className: "w-40" },
              { label: t("Last seen"), className: "w-32" },
            ]}
          >
            {data.map((asset) => (
              <AssetRow key={asset.id} asset={asset} {...common}>
                <TableCell className="min-w-0">
                  <AssetIdentity
                    asset={asset}
                    title={textOrDash(asset.ip)}
                    subtitle={asset.bound_domains?.length ? asset.bound_domains[0] : undefined}
                    tone={TAB_META.get(asset.type)?.tone}
                  />
                </TableCell>
                <TableCell>
                  <AssetPriorityCell asset={asset} />
                </TableCell>
                <TableCell>
                  <span className="font-mono text-xs">{textOrDash(asset.c_segment)}</span>
                </TableCell>
                <TableCell>
                  <CappedBadges
                    items={(asset.open_ports ?? []).map(
                      (port) =>
                        `${port.port}${port.protocol === "udp" ? "/udp" : ""}${port.service ? `/${port.service}` : ""}`,
                    )}
                    max={3}
                    mono
                  />
                </TableCell>
                <TableCell>
                  <CappedBadges items={asset.bound_domains ?? []} max={2} mono />
                </TableCell>
                <TableCell>
                  <CompanyCell name={companyName(asset.company_id)} />
                </TableCell>
                <LastSeenCell value={asset.last_seen} />
              </AssetRow>
            ))}
          </AssetTable>
        );
      case "subdomain":
        return (
          <AssetTable
            {...common}
            columns={[
              { label: t("Domain"), className: "w-[30%]" },
              { label: t("Priority"), className: "w-32" },
              { label: t("Root domain"), className: "w-48" },
              { label: t("Record type"), className: "w-28" },
              { label: t("Record value"), className: "w-64" },
              { label: t("Company"), className: "w-40" },
              { label: t("Last seen"), className: "w-32" },
            ]}
          >
            {data.map((asset) => (
              <AssetRow key={asset.id} asset={asset} {...common}>
                <TableCell className="min-w-0">
                  <AssetIdentity
                    asset={asset}
                    title={textOrDash(asset.domain)}
                    subtitle={firstNonEmpty(asset.root_domain)}
                    tone={TAB_META.get(asset.type)?.tone}
                  />
                </TableCell>
                <TableCell>
                  <AssetPriorityCell asset={asset} />
                </TableCell>
                <TableCell>
                  <span className="font-mono text-xs">{textOrDash(asset.root_domain)}</span>
                </TableCell>
                <TableCell>
                  <RecordTypeBadge value={asset.record_type} />
                </TableCell>
                <TableCell>
                  <span className="block truncate font-mono text-xs" title={recordValueText(asset)}>
                    {recordValueText(asset)}
                  </span>
                </TableCell>
                <TableCell>
                  <CompanyCell name={companyName(asset.company_id)} />
                </TableCell>
                <LastSeenCell value={asset.last_seen} />
              </AssetRow>
            ))}
          </AssetTable>
        );
      case "app":
        return (
          <AssetTable
            {...common}
            columns={[
              { label: t("App"), className: "w-[32%]" },
              { label: t("Priority"), className: "w-32" },
              { label: t("Category"), className: "w-36" },
              { label: t("ICP filing"), className: "w-40" },
              { label: t("Company"), className: "w-40" },
              { label: t("Last seen"), className: "w-32" },
            ]}
          >
            {data.map((asset) => (
              <AssetRow key={asset.id} asset={asset} {...common}>
                <TableCell className="min-w-0">
                  <AssetIdentity
                    asset={asset}
                    title={firstNonEmpty(asset.app_name, asset.bundle_id) ?? "—"}
                    subtitle={firstNonEmpty(asset.bundle_id)}
                    tone={TAB_META.get(asset.type)?.tone}
                  />
                </TableCell>
                <TableCell>
                  <AssetPriorityCell asset={asset} />
                </TableCell>
                <TableCell>
                  <span className="text-xs">{textOrDash(asset.category)}</span>
                </TableCell>
                <TableCell>
                  <span className="block truncate text-xs">{textOrDash(asset.app_icp)}</span>
                </TableCell>
                <TableCell>
                  <CompanyCell name={companyName(asset.company_id)} />
                </TableCell>
                <LastSeenCell value={asset.last_seen} />
              </AssetRow>
            ))}
          </AssetTable>
        );
      case "service":
        return (
          <AssetTable
            {...common}
            columns={[
              { label: t("Preview"), className: "w-24" },
              { label: t("Service"), className: "w-[30%]" },
              { label: t("Priority"), className: "w-32" },
              { label: t("Status"), className: "w-32" },
              { label: t("Fingerprint"), className: "w-56" },
              { label: t("Company"), className: "w-36" },
              { label: t("Last seen"), className: "w-28" },
            ]}
          >
            {data.map((asset) => {
              const href = httpHref(asset.url);
              const serviceParts = serviceRowParts(asset);
              return (
                <AssetRow key={asset.id} asset={asset} {...common}>
                  <TableCell>
                    <span className="block h-9 w-16 overflow-hidden rounded-md border bg-muted/30">
                      {asset.screenshot_artifact_id ? (
                        <ArtifactImage
                          artifactId={asset.screenshot_artifact_id}
                          alt={t("Screenshot of {name}", { name: firstNonEmpty(asset.domain, asset.ip) ?? "service" })}
                          className="h-full w-full object-cover"
                          deferLoad
                          thumbnail
                        />
                      ) : (
                        <span className="flex h-full items-center justify-center text-muted-foreground/60">
                          <ImageOffIcon className="size-3.5" />
                        </span>
                      )}
                    </span>
                  </TableCell>
                  <TableCell className="min-w-0">
                    <AssetIdentity
                      asset={asset}
                      title={serviceParts.title}
                      subtitle={serviceParts.subtitle}
                      href={href}
                      tone={TAB_META.get(asset.type)?.tone}
                    />
                  </TableCell>
                  <TableCell>
                    <AssetPriorityCell asset={asset} />
                  </TableCell>
                  <TableCell>
                    <StatusCell status={asset.status_code} title={asset.page_title} />
                  </TableCell>
                  <TableCell>
                    <span className="block space-y-1">
                      <CappedBadges
                        items={[asset.web_server ?? "", ...(asset.technologies ?? [])].filter(Boolean)}
                        max={2}
                      />
                      <span className="flex min-w-0 gap-1.5 text-[10px] text-muted-foreground">
                        {asset.cdn_name && <span className="truncate">{asset.cdn_name}</span>}
                        {asset.jarm && (
                          <span className="truncate font-mono" title={asset.jarm}>
                            JARM {asset.jarm.slice(0, 8)}
                          </span>
                        )}
                      </span>
                    </span>
                  </TableCell>
                  <TableCell>
                    <CompanyCell name={companyName(asset.company_id)} />
                  </TableCell>
                  <LastSeenCell value={asset.last_seen} />
                </AssetRow>
              );
            })}
          </AssetTable>
        );
      case "endpoint":
        return (
          <AssetTable
            {...common}
            columns={[
              { label: t("Method"), className: "w-20" },
              { label: t("URL"), className: "w-[38%]" },
              { label: t("Priority"), className: "w-32" },
              { label: t("Params"), className: "w-64" },
              { label: t("Company"), className: "w-40" },
              { label: t("Last seen"), className: "w-32" },
            ]}
          >
            {data.map((asset) => (
              <AssetRow key={asset.id} asset={asset} {...common}>
                <TableCell>
                  <MethodBadge method={asset.method ?? ""} />
                </TableCell>
                <TableCell className="min-w-0">
                  <AssetIdentity
                    asset={asset}
                    title={textOrDash(asset.url)}
                    subtitle={firstNonEmpty(asset.domain)}
                    href={httpHref(asset.url)}
                    tone={TAB_META.get(asset.type)?.tone}
                  />
                </TableCell>
                <TableCell>
                  <AssetPriorityCell asset={asset} />
                </TableCell>
                <TableCell>
                  <CappedBadges items={paramsLabel(asset)} max={2} mono />
                </TableCell>
                <TableCell>
                  <CompanyCell name={companyName(asset.company_id)} />
                </TableCell>
                <LastSeenCell value={asset.last_seen} />
              </AssetRow>
            ))}
          </AssetTable>
        );
    }
  }
}

function AssetTable({
  columns,
  loaded,
  loading,
  total,
  page,
  size,
  onSize,
  onPage,
  rows,
  selected,
  onToggleAll,
  children,
}: {
  columns: AssetColumn[];
  loaded: boolean;
  loading: boolean;
  total: number;
  page: number;
  size: number;
  onSize: React.Dispatch<React.SetStateAction<number>>;
  onPage: React.Dispatch<React.SetStateAction<number>>;
  rows: Asset[];
  selected: Set<number>;
  onToggleAll: (ids: number[]) => void;
  children: React.ReactNode;
}) {
  const childRows = React.Children.toArray(children);
  const pageCount = Math.max(1, Math.ceil(total / size));
  const start = total === 0 ? 0 : page * size + 1;
  const end = page * size + childRows.length;
  const pageIds = rows.map((row) => row.id);
  const allSelected = pageIds.length > 0 && pageIds.every((id) => selected.has(id));
  const someSelected = pageIds.some((id) => selected.has(id));

  return (
    <Card className="flex min-h-0 flex-1 flex-col overflow-hidden py-0">
      <div className="scrollbar-soft min-h-0 flex-1 overflow-auto [&>[data-slot=table-container]]:overflow-visible">
        <Table className="min-w-[1200px] table-fixed">
          <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-20 [&_th]:bg-card">
            <TableRow className="hover:bg-transparent">
              <TableHead className="w-9">
                <Checkbox
                  checked={allSelected ? true : someSelected ? "indeterminate" : false}
                  onCheckedChange={() => onToggleAll(pageIds)}
                />
              </TableHead>
              {columns.map((column) => (
                <TableHead
                  key={column.label}
                  className={cn(
                    "font-medium text-[11px] text-muted-foreground uppercase tracking-wide",
                    column.className,
                  )}
                >
                  {column.label}
                </TableHead>
              ))}
              <TableHead className="w-10" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {childRows.length > 0 ? (
              childRows
            ) : (
              <TableRow className="hover:bg-transparent">
                <TableCell colSpan={columns.length + 2} className="py-16 text-center">
                  <div className="flex flex-col items-center gap-2 text-muted-foreground">
                    {loading ? (
                      <RefreshCwIcon className="size-5 animate-spin" />
                    ) : (
                      <span className="flex size-9 items-center justify-center rounded-full bg-muted">
                        <ServerIcon className="size-4" />
                      </span>
                    )}
                    <span className="text-sm">{loaded ? t("No data.") : t("Loading…")}</span>
                  </div>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      {total > 0 && (
        <div className="flex shrink-0 items-center gap-2 border-t px-3 py-1.5 text-muted-foreground text-xs">
          <span className="tabular-nums">
            {start}–{end} / {total}
          </span>
          <div className="ml-auto flex items-center gap-2">
            <NativeSelect
              size="sm"
              className="w-fit"
              selectClassName="text-xs"
              value={size}
              onChange={(event) => onSize(Number(event.target.value))}
            >
              {PAGE_SIZES.map((value) => (
                <NativeSelectOption key={value} value={value}>
                  {t("{count} / page", { count: value })}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            {pageCount > 1 && (
              <>
                <Button
                  variant="outline"
                  size="icon"
                  className="size-7"
                  disabled={page <= 0}
                  onClick={() => onPage((current) => Math.max(0, current - 1))}
                >
                  <ChevronLeftIcon />
                </Button>
                <span className="tabular-nums">
                  {page + 1} / {pageCount}
                </span>
                <Button
                  variant="outline"
                  size="icon"
                  className="size-7"
                  disabled={page + 1 >= pageCount}
                  onClick={() => onPage((current) => Math.min(pageCount - 1, current + 1))}
                >
                  <ChevronRightIcon />
                </Button>
              </>
            )}
          </div>
        </div>
      )}
    </Card>
  );
}

function AssetRow({
  asset,
  selected,
  onToggle,
  onOpen,
  onDelete,
  children,
}: {
  asset: Asset;
  selected: Set<number>;
  onToggle: (id: number) => void;
  onOpen: (asset: Asset) => void;
  onDelete: (ids: number[]) => void;
  children: React.ReactNode;
}) {
  return (
    <TableRow
      tabIndex={0}
      className={cn("group h-14 cursor-pointer", selected.has(asset.id) && "bg-muted/45")}
      onClick={() => onOpen(asset)}
      onKeyDown={(event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          onOpen(asset);
        }
      }}
    >
      <TableCell>
        <Checkbox
          checked={selected.has(asset.id)}
          onClick={(event) => event.stopPropagation()}
          onCheckedChange={() => onToggle(asset.id)}
        />
      </TableCell>
      {children}
      <TableCell>
        <Button
          variant="ghost"
          size="icon"
          className="size-7 text-muted-foreground opacity-0 hover:text-destructive focus-visible:opacity-100 group-hover:opacity-100"
          onClick={(event) => {
            event.stopPropagation();
            onDelete([asset.id]);
          }}
          aria-label={t("Delete asset {name}", { name: assetPrimary(asset) })}
        >
          <Trash2Icon className="size-3.5" />
        </Button>
      </TableCell>
    </TableRow>
  );
}

function AssetIdentity({
  asset,
  title,
  subtitle,
  href,
  tone,
}: {
  asset: Asset;
  title: string;
  subtitle?: string;
  href?: string;
  tone?: string;
}) {
  const Icon = TAB_META.get(asset.type)?.icon ?? ServerIcon;
  const content = (
    <>
      <span
        className={cn(
          "flex size-8 shrink-0 items-center justify-center rounded-lg border border-transparent",
          tone ?? "bg-muted text-muted-foreground",
        )}
      >
        <Icon className="size-4" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate font-mono font-medium text-xs" title={title}>
          {title}
        </span>
        <span className="mt-0.5 flex min-w-0 items-center gap-1.5">
          {subtitle && (
            <span className="truncate text-[11px] text-muted-foreground" title={subtitle}>
              {subtitle}
            </span>
          )}
          <SourceBadge kind={asset.source_kind} count={asset.source_count} />
        </span>
      </span>
    </>
  );
  if (href) {
    return (
      <span className="flex min-w-0 items-center gap-2.5">
        {content}
        <a
          href={href}
          target="_blank"
          rel="noreferrer"
          className="shrink-0 text-muted-foreground opacity-0 transition-opacity hover:text-foreground group-hover:opacity-100"
          onClick={(event) => event.stopPropagation()}
          aria-label={t("Open URL")}
        >
          <ArrowUpRightIcon className="size-3.5" />
        </a>
      </span>
    );
  }
  return <span className="flex min-w-0 items-center gap-2.5">{content}</span>;
}

// serviceRowParts turns a service URL into a list label that actually
// distinguishes rows: the shared host alone is identical for every path under
// the same site, so the path becomes part of the title and IP/port/protocol
// stay in the muted subtitle.
function serviceRowParts(asset: Asset): { title: string; subtitle: string } {
  const raw = (asset.url ?? "").trim();
  let host = firstNonEmpty(asset.domain, asset.ip) ?? "";
  let path = "";
  let scheme = "";
  if (raw) {
    try {
      const parsed = new URL(raw);
      host = parsed.hostname || host;
      path = `${parsed.pathname}${parsed.search}`;
      if (path === "/") path = "";
      scheme = parsed.protocol.replace(":", "").toUpperCase();
    } catch {
      /* keep the field fallbacks */
    }
  }
  const title = [host, path].filter(Boolean).join("") || firstNonEmpty(asset.url, asset.service_name) || "—";
  const ipPort = asset.ip ? (asset.port ? `${asset.ip}:${asset.port}` : asset.ip) : "";
  const serviceLabel =
    [firstNonEmpty(asset.service_name, asset.service_type), asset.service_product, asset.service_version]
      .filter(Boolean)
      .join(" ") || scheme;
  const parts = [ipPort, serviceLabel].filter(Boolean);
  const subtitle = parts
    .filter((value, index) => parts.findIndex((other) => other.toLowerCase() === value.toLowerCase()) === index)
    .join(" · ");
  return { title, subtitle };
}

function CappedBadges({ items, max, mono }: { items: string[]; max: number; mono?: boolean }) {
  const clean = items.filter(Boolean);
  if (clean.length === 0) return <span className="text-muted-foreground text-xs">—</span>;
  return (
    <span className="flex min-w-0 flex-wrap gap-1">
      {clean.slice(0, max).map((item, index) => (
        <Badge
          key={`${item}-${index}`}
          variant="outline"
          className={cn("max-w-36 truncate text-[10px]", mono && "font-mono")}
          title={item}
        >
          {item}
        </Badge>
      ))}
      {clean.length > max && (
        <Badge variant="secondary" className="text-[10px] tabular-nums">
          +{clean.length - max}
        </Badge>
      )}
    </span>
  );
}

function CompanyCell({ name }: { name: string }) {
  if (!name) return <span className="text-muted-foreground text-xs">{t("Unassigned")}</span>;
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-xs">
      <BuildingIcon className="size-3.5 shrink-0 text-muted-foreground" />
      <span className="truncate" title={name}>
        {name}
      </span>
    </span>
  );
}

function LastSeenCell({ value }: { value: string }) {
  return (
    <TableCell>
      <span className="flex items-center gap-1.5 text-muted-foreground text-xs tabular-nums">
        <ClockIcon className="size-3.5 shrink-0" />
        {formatShortDateTime(value, { seconds: false, empty: "—" })}
      </span>
    </TableCell>
  );
}

function StatusCell({ status, title }: { status?: number; title?: string }) {
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      {status != null ? (
        <span className={cn("font-mono font-semibold text-xs tabular-nums", httpStatusTone(status))}>{status}</span>
      ) : (
        <span className="text-muted-foreground text-xs">—</span>
      )}
      {title && (
        <span className="truncate text-[11px] text-muted-foreground" title={title}>
          {title}
        </span>
      )}
    </span>
  );
}

function MethodBadge({ method }: { method: string }) {
  const value = method.toUpperCase();
  return (
    <Badge
      variant="outline"
      className={cn("justify-center border-transparent font-mono text-[10px]", METHOD_COLOR[value] ?? "bg-muted")}
    >
      {value ? value : "—"}
    </Badge>
  );
}

function RecordTypeBadge({ value }: { value?: string }) {
  return value ? (
    <Badge variant="outline" className="font-mono text-[10px]">
      {value}
    </Badge>
  ) : (
    <span className="text-muted-foreground text-xs">—</span>
  );
}

function TypeBadge({ type }: { type: Asset["type"] }) {
  const meta = TAB_META.get(type);
  return (
    <Badge variant="outline" className={cn("border-transparent text-[10px]", meta?.tone ?? "bg-muted")}>
      {meta?.label ?? type}
    </Badge>
  );
}

function SourceBadge({ kind, count }: { kind: AssetSourceKind; count?: number }) {
  const meta = SOURCE_META[kind] ?? UNKNOWN_SOURCE_META;
  const total = Math.max(1, count ?? 1);
  return (
    <Badge
      variant="outline"
      className={cn("shrink-0 gap-1 border-transparent px-1.5 font-normal text-[9px]", meta.badge)}
      title={total > 1 ? t("{count} sources", { count: total }) : t("1 source")}
    >
      <span className={cn("size-1.5 rounded-full", meta.dot)} />
      {meta.label}
      {total > 1 && <span className="tabular-nums opacity-65">+{total - 1}</span>}
    </Badge>
  );
}

function completionIsActive(completion: AssetCompletion | null): boolean {
  if (!completion) return false;
  return [completion.dns, completion.http, completion.identity, completion.discovery, completion.screenshot].some(
    (lane) => lane?.state === "queued" || lane?.state === "running",
  );
}

function completionLanes(completion: AssetCompletion): { key: string; label: string; lane: AssetCompletionLane }[] {
  const entries: { key: string; label: string; lane?: AssetCompletionLane }[] = [
    { key: "dns", label: "DNS", lane: completion.dns },
    { key: "http", label: "HTTP", lane: completion.http },
    { key: "identity", label: t("Identity"), lane: completion.identity },
    { key: "discovery", label: t("Discovery"), lane: completion.discovery },
    { key: "screenshot", label: t("Screenshot"), lane: completion.screenshot },
  ];
  return entries.filter((entry): entry is { key: string; label: string; lane: AssetCompletionLane } =>
    Boolean(entry.lane),
  );
}

function completionStateLabel(state: AssetCompletionLane["state"]): string {
  switch (state) {
    case "queued":
      return t("Queued");
    case "running":
      return t("Running");
    case "done":
      return t("Done");
    case "skipped":
      return t("Skipped");
    case "failed":
      return t("Failed");
    default:
      return t("Pending");
  }
}

function completionReasonLabel(reason?: string): string {
  switch (reason) {
    case "no_domain":
      return t("No domain");
    case "no_url":
      return t("No URL");
    case "no_task":
      return t("No linked task");
    case "no_records":
      return t("No DNS records");
    case "queue_full":
      return t("Enrichment queue is busy");
    case "disabled":
      return t("Automatic completion is disabled");
    case "root_domain_only":
      return t("Root domain only");
    case "no_subject":
      return t("Not an identity-capable asset");
    case "details_missing":
      return t("HTTP status known; structured details are missing and will be retried");
    case "awaiting_capture":
      return t("Awaiting automatic capture");
    case "screenshot_unavailable":
      return t("The saved screenshot is unavailable and will be captured again");
    case "no_content":
      return t("No renderable content");
    case "error_page":
      return t("Generic error page; screenshot not retained");
    case "awaiting_probe":
      return t("Waiting for the automatic HTTP refresh");
    case "probe_backoff":
      return t("HTTP refresh is backing off after repeated failures");
    case "no_renderable_page":
      return t("No renderable page");
    default:
      return reason ?? "";
  }
}

function completionLaneHint(lane: AssetCompletionLane | null | undefined, fallback: string): string {
  if (!lane) return fallback;
  if (lane.state === "queued" || lane.state === "running") return t("Waiting for the automatic pass");
  if (lane.state === "pending") return completionReasonLabel(lane.reason) || t("Waiting for the automatic pass");
  if (lane.state === "skipped" || lane.state === "failed") {
    return completionReasonLabel(lane.reason) || completionStateLabel(lane.state);
  }
  return fallback;
}

type HTTPCollectionNotice = {
  tone: "muted" | "error";
  title: string;
  detail?: string;
};

function httpCollectionNotice(
  asset: Asset,
  completion: AssetCompletion | null,
  loading: boolean,
  error: string,
): HTTPCollectionNotice {
  if (error) {
    return {
      tone: "error",
      title: t("Failed to load collection details: {error}", { error }),
    };
  }
  if (loading) {
    return { tone: "muted", title: t("Loading…") };
  }
  if (!asset.url) {
    return { tone: "muted", title: t("Not applicable"), detail: t("No URL") };
  }
  const lane = completion?.http;
  if (!lane) {
    return { tone: "muted", title: t("No HTTP detail collected yet.") };
  }
  if (lane.state === "done") {
    return { tone: "muted", title: t("No HTTP detail collected yet.") };
  }
  if (lane.state === "queued" || lane.state === "running") {
    return {
      tone: "muted",
      title: t("Waiting for the automatic HTTP probe."),
      detail: completionStateLabel(lane.state),
    };
  }
  if (lane.state === "failed") {
    const reason = completionReasonLabel(lane.reason) || completionStateLabel(lane.state);
    const attemptedAt = lane.last_attempt_at
      ? formatShortDateTime(lane.last_attempt_at, { seconds: false, empty: "" })
      : "";
    return {
      tone: "error",
      title: t("HTTP probe failed"),
      detail: [reason, attemptedAt ? t("Last attempt: {time}", { time: attemptedAt }) : ""].filter(Boolean).join(" · "),
    };
  }
  if (lane.state === "skipped" && lane.reason === "no_task") {
    return { tone: "muted", title: t("No active task linked; HTTP probing is skipped.") };
  }
  if (lane.state === "skipped" || lane.state === "pending") {
    return {
      tone: "muted",
      title: completionReasonLabel(lane.reason) || t("Waiting for the automatic HTTP probe."),
    };
  }
  return { tone: "muted", title: t("No HTTP detail collected yet.") };
}

function completionTone(state: AssetCompletionLane["state"]): string {
  if (state === "done") return "border-emerald-500/30 text-emerald-700 dark:text-emerald-400";
  if (state === "failed") return "border-destructive/30 text-destructive";
  if (state === "queued" || state === "running") return "border-sky-500/30 text-sky-700 dark:text-sky-400";
  return "text-muted-foreground";
}

function completionDot(state: AssetCompletionLane["state"]): string {
  if (state === "done") return "bg-emerald-500";
  if (state === "failed") return "bg-destructive";
  if (state === "queued" || state === "running") return "animate-pulse bg-sky-500";
  return "bg-muted-foreground/40";
}

function statusPillClass(code: number): string {
  if (code >= 500) return "border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400";
  if (code >= 400) return "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400";
  if (code >= 300) return "border-blue-500/30 bg-blue-500/10 text-blue-600 dark:text-blue-400";
  if (code >= 200) return "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400";
  return "border-border bg-muted/40 text-muted-foreground";
}

function CompletionLaneBadge({
  label,
  lane,
  className,
}: {
  label: string;
  lane: AssetCompletionLane;
  className?: string;
}) {
  const detail = completionReasonLabel(lane.reason);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant="outline" className={cn("gap-1 text-[10px] font-normal", completionTone(lane.state), className)}>
          <span className={cn("size-1.5 rounded-full", completionDot(lane.state))} />
          {label} · {completionStateLabel(lane.state)}
        </Badge>
      </TooltipTrigger>
      <TooltipContent>
        {detail || (lane.state === "pending" ? t("Waiting for the automatic pass") : completionStateLabel(lane.state))}
      </TooltipContent>
    </Tooltip>
  );
}

function AssetDetailSheet({
  asset,
  companyId,
  unassigned,
  companyName,
  onClose,
  onAssetUpdated,
  onRefresh,
  onOpenAsset,
  onOpenType,
}: {
  asset: Asset | null;
  companyId: number | null;
  unassigned: boolean;
  companyName: (id?: number) => string;
  onClose: () => void;
  onAssetUpdated: (asset: Asset) => void;
  onRefresh: () => void;
  onOpenAsset: (asset: Asset) => void;
  onOpenType: (type: NewAssetType, query?: string) => void;
}) {
  const router = useRouter();
  const assetID = asset?.id ?? 0;
  const [provenance, setProvenance] = React.useState<AssetProvenance[]>([]);
  const [provenanceLoading, setProvenanceLoading] = React.useState(false);
  const [scanHistory, setScanHistory] = React.useState<AssetScanHistoryItem[]>([]);
  const [scanHistoryLoading, setScanHistoryLoading] = React.useState(false);
  const [editingTags, setEditingTags] = React.useState(false);
  const [tagDraft, setTagDraft] = React.useState("");
  const [savedTags, setSavedTags] = React.useState<string[] | null>(null);
  const [detailTab, setDetailTab] = React.useState<
    "overview" | "details" | "collection" | "access" | "history" | "family"
  >("overview");
  const [collection, setCollection] = React.useState<AssetCollection | null>(null);
  const [collectionLoading, setCollectionLoading] = React.useState(false);
  const [collectionError, setCollectionError] = React.useState("");
  const collectionRequestRef = React.useRef(0);
  const [accessSessions, setAccessSessions] = React.useState<PostexSession[]>([]);
  const [accessLoading, setAccessLoading] = React.useState(false);
  const [accessError, setAccessError] = React.useState("");
  const [familyDetail, setFamilyDetail] = React.useState<AssetFamilyDetail | null>(null);
  const [familyLoading, setFamilyLoading] = React.useState(false);
  const [familyError, setFamilyError] = React.useState("");
  const [screenshotBusy, setScreenshotBusy] = React.useState(false);
  const [enrichBusy, setEnrichBusy] = React.useState(false);
  const [completion, setCompletion] = React.useState<AssetCompletion | null>(null);
  const onAssetUpdatedRef = React.useRef(onAssetUpdated);
  React.useEffect(() => {
    onAssetUpdatedRef.current = onAssetUpdated;
  }, [onAssetUpdated]);
  const iconURL = asset ? assetIconURL(asset) : undefined;
  const assetFamilyKey = asset ? familyKey(asset) : "";
  const hasFamily = Boolean(assetFamilyKey) && asset?.type !== "ip";
  const refreshCompletion = React.useCallback(async () => {
    if (!assetID) {
      setCompletion(null);
      return null;
    }
    try {
      const next = await api.assetCompletion(assetID);
      setCompletion(next);
      return next;
    } catch {
      return null;
    }
  }, [assetID]);
  React.useEffect(() => {
    void refreshCompletion();
  }, [refreshCompletion]);
  // The automatic screenshot collector runs in the background. While the
  // detail sheet is open, poll briefly so a completed capture appears without
  // the operator closing and reopening the asset. The cap prevents a permanent
  // poll for redirects or dead hosts that can never produce an image.
  React.useEffect(() => {
    if (!assetID || !asset?.url || asset.screenshot_artifact_id) return;
    let cancelled = false;
    let attempts = 0;
    const timer = window.setInterval(async () => {
      attempts += 1;
      const next = await api.asset(assetID).catch(() => null);
      if (cancelled || !next) return;
      onAssetUpdatedRef.current(next);
      if (next.screenshot_artifact_id || attempts >= 24) {
        window.clearInterval(timer);
      }
    }, 5000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [assetID, asset?.url, asset?.screenshot_artifact_id]);
  React.useEffect(() => {
    if (!completionIsActive(completion)) return;
    const timer = window.setInterval(() => void refreshCompletion(), 3000);
    return () => window.clearInterval(timer);
  }, [completion, refreshCompletion]);
  React.useEffect(() => {
    if (!assetID) {
      setProvenance([]);
      setProvenanceLoading(false);
      return;
    }
    let cancelled = false;
    setProvenanceLoading(true);
    api
      .assetProvenance(assetID)
      .then((items) => {
        if (!cancelled) setProvenance(items);
      })
      .catch(() => {
        if (!cancelled) setProvenance([]);
      })
      .finally(() => {
        if (!cancelled) setProvenanceLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [assetID]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: assetID is the reset trigger.
  React.useEffect(() => {
    setEditingTags(false);
    setTagDraft("");
    setSavedTags(null);
    setDetailTab("overview");
    setAccessSessions([]);
    setAccessError("");
    setFamilyDetail(null);
    setFamilyError("");
  }, [assetID]);
  React.useEffect(() => {
    if (!hasFamily || detailTab !== "family") return;
    let cancelled = false;
    setFamilyLoading(true);
    setFamilyError("");
    api
      .assetFamily(assetFamilyKey, companyId, 20, unassigned)
      .then((result) => {
        if (!cancelled) setFamilyDetail(result);
      })
      .catch((error) => {
        if (!cancelled) setFamilyError(String((error as Error)?.message ?? error));
      })
      .finally(() => {
        if (!cancelled) setFamilyLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [assetFamilyKey, hasFamily, detailTab, companyId, unassigned]);
  React.useEffect(() => {
    if (!assetID) {
      setScanHistory([]);
      setScanHistoryLoading(false);
      setCollection(null);
      setCollectionError("");
      setCollectionLoading(false);
      return;
    }
    let cancelled = false;
    setScanHistoryLoading(true);
    api
      .assetScanHistory(assetID)
      .then((result) => {
        if (!cancelled) setScanHistory(result.observations ?? []);
      })
      .catch(() => {
        if (!cancelled) setScanHistory([]);
      })
      .finally(() => {
        if (!cancelled) setScanHistoryLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [assetID]);
  const loadCollection = React.useCallback(async () => {
    const requestID = ++collectionRequestRef.current;
    if (!assetID) {
      setCollection(null);
      setCollectionError("");
      setCollectionLoading(false);
      return;
    }
    setCollectionLoading(true);
    setCollectionError("");
    try {
      const result = await api.assetCollection(assetID);
      if (collectionRequestRef.current !== requestID) return;
      setCollection(result.collection);
    } catch (error) {
      if (collectionRequestRef.current !== requestID) return;
      setCollection(null);
      setCollectionError(String((error as Error)?.message ?? error));
    } finally {
      if (collectionRequestRef.current === requestID) setCollectionLoading(false);
    }
  }, [assetID]);
  React.useEffect(() => {
    void loadCollection();
  }, [loadCollection]);
  const completionSignature = completion
    ? completionLanes(completion)
        .map(({ lane }) => `${lane.state}:${lane.reason ?? ""}:${lane.attempts}`)
        .join("|")
    : "";
  const completionActive = completionIsActive(completion);
  const previousCompletionSignature = React.useRef("");
  React.useEffect(() => {
    const previous = previousCompletionSignature.current;
    previousCompletionSignature.current = completionSignature;
    if (!previous || !completionSignature || previous === completionSignature) return;
    if (!completionActive) void loadCollection();
  }, [completionSignature, completionActive, loadCollection]);
  React.useEffect(() => {
    if (!assetID || detailTab !== "access") return;
    let cancelled = false;
    setAccessLoading(true);
    setAccessError("");
    api
      .accessSessions({ asset: assetID, limit: 100 })
      .then((result) => {
        if (!cancelled) setAccessSessions(result.sessions);
      })
      .catch((error) => {
        if (!cancelled) {
          setAccessSessions([]);
          setAccessError(String((error as Error)?.message ?? error));
        }
      })
      .finally(() => {
        if (!cancelled) setAccessLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [assetID, detailTab]);
  const captureScreenshot = async () => {
    if (!asset?.url || screenshotBusy) return;
    const target = httpHref(asset.url);
    if (!target) {
      toast.error(t("Asset URL must be http or https"));
      return;
    }
    setScreenshotBusy(true);
    try {
      const { templates } = await api.scanTemplates();
      const profile = templates.find((item) => item.name === "http-screenshot" && item.enabled);
      if (!profile) {
        toast.error(t("Screenshot workflow is unavailable. Restart the server to seed it."));
        return;
      }
      const host = new URL(target).host;
      const { job } = await api.scanCreateJob({
        name: t("Screenshot: {target}", { target: host }),
        profile_id: profile.id,
        company_id: asset.company_id || undefined,
        target_source: "asset_library",
        target_source_ref: { asset_id: asset.id },
        scope: { urls: [target] },
        start: true,
      });
      toast.success(t("Screenshot job started"));
      onClose();
      router.push(`/scan/jobs/detail?id=${job.id}`);
    } catch (err) {
      toast.error(t("Failed to start screenshot job: {error}", { error: (err as Error).message }));
    } finally {
      setScreenshotBusy(false);
    }
  };
  const enrichAsset = async () => {
    if (!asset || enrichBusy) return;
    setEnrichBusy(true);
    try {
      const result = await api.enrichAssets([asset.id]);
      const queued = result.queued ?? [];
      const skipped = result.skipped ?? [];
      const dropped = result.dropped ?? [];
      const skippedHTTP = skipped.some((item) => item.startsWith("http:"));
      if (queued.length === 0) {
        if (dropped.length > 0) {
          toast.error(t("Some enrichment jobs were not queued"), {
            description: t("The enrichment queue is busy or this asset was enriched recently. Try again shortly."),
          });
        } else if (skippedHTTP) {
          toast.message(t("Nothing to enrich"), {
            description: t(
              "HTTP enrichment skipped: link the asset to a task so the probe can run under its target scope.",
            ),
          });
        } else {
          toast.message(t("Nothing to enrich"), {
            description: t("This asset has no domain or HTTP URL."),
          });
        }
        await refreshCompletion();
        return;
      }
      toast.success(
        t("Enrichment queued"),
        skippedHTTP
          ? {
              description: t(
                "HTTP enrichment skipped: link the asset to a task so the probe can run under its target scope.",
              ),
            }
          : undefined,
      );
      if (dropped.length > 0) {
        toast.message(t("Some enrichment jobs were not queued"), {
          description: t("The enrichment queue is busy or this asset was enriched recently. Try again shortly."),
        });
      }
      let latest = await refreshCompletion();
      for (let attempt = 0; attempt < 10 && completionIsActive(latest); attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 1500));
        latest = await refreshCompletion();
      }
      const nextAsset = await api.asset(asset.id).catch(() => null);
      if (nextAsset) onAssetUpdated(nextAsset);
      if (
        latest &&
        [latest.dns, latest.http, latest.identity, latest.discovery].some((lane) => lane?.state === "done")
      ) {
        toast.success(t("Enrichment finished"));
      }
      onRefresh();
    } catch (err) {
      toast.error(t("Failed to queue enrichment: {error}", { error: (err as Error).message }));
    } finally {
      setEnrichBusy(false);
    }
  };
  const handlePriorityChanged = async () => {
    if (!assetID) return;
    const next = await api.asset(assetID).catch(() => null);
    if (next) onAssetUpdated(next);
    onRefresh();
  };
  if (!asset) {
    return <Sheet open={false} onOpenChange={(open) => !open && onClose()} />;
  }
  const href = httpHref(asset.url);
  const hasDomainOrURL = Boolean(asset.domain || asset.root_domain || asset.url);
  const missingTaskForURL =
    Boolean(asset.url) &&
    ((asset.task_ids?.length ?? 0) === 0 ||
      (completion?.http.state === "skipped" && completion.http.reason === "no_task"));
  const autoRunning = completionIsActive(completion);
  const enrichDisabled = enrichBusy || autoRunning || !hasDomainOrURL;
  const enrichAttempted = Boolean(
    completion &&
      [completion.dns, completion.http, completion.identity, completion.discovery].some(
        (lane) => (lane?.attempts ?? 0) > 0,
      ),
  );
  const completionItems = completion ? completionLanes(completion) : [];
  const extraEntries = assetExtraEntries(asset);
  const tlsRecord =
    collection?.http?.tls && Object.keys(collection.http.tls).length > 0 ? collection.http.tls : asset.tls;
  const certificates: TLSCertificateView[] = collection
    ? collectionCertificateViews(collection)
    : tlsCertificateViews(tlsRecord);
  const tlsMetadata = tlsMetadataEntries(tlsRecord);
  const screenshotReasonHint =
    !asset.screenshot_artifact_id && completion?.screenshot.reason
      ? completionReasonLabel(completion.screenshot.reason)
      : asset.status_code != null && asset.status_code >= 400 && !asset.screenshot_artifact_id
        ? t("Error responses usually cannot be rendered; automatic capture will keep retrying in the background.")
        : "";
  const enrichLabel =
    enrichBusy || autoRunning ? t("Enriching…") : enrichAttempted ? t("Re-enrich") : t("Immediate enrich");
  let enrichHint = t("Enrichment runs automatically; use this button to retry now.");
  if (!hasDomainOrURL) enrichHint = t("This asset has no domain or HTTP URL.");
  else if (missingTaskForURL) {
    enrichHint = t("Link this asset to a task so Enrich can probe HTTP under its target scope.");
  }
  const metrics = assetMetrics(asset, companyName(asset.company_id));
  const metricLabels = new Set(metrics.map((metric) => metric.label));
  const detailGroups = detailSections(asset, companyName(asset.company_id))
    .map((section) => ({
      ...section,
      fields: section.fields.filter((field) => !metricLabels.has(field.label)),
    }))
    .filter((section) => section.fields.length > 0);
  const detailTabs: { key: typeof detailTab; label: string }[] = [
    { key: "overview", label: t("Overview") },
    { key: "details", label: t("HTTP & TLS") },
    { key: "collection", label: t("Collection") },
    { key: "access", label: t("Access") },
    { key: "history", label: t("History") },
  ];
  if (hasFamily) detailTabs.push({ key: "family", label: t("Family") });
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full! max-w-none! gap-0 overflow-hidden p-0 sm:w-[600px]! sm:max-w-[600px]!">
        <SheetHeader className="shrink-0 border-b bg-gradient-to-b from-muted/35 to-background px-5 pt-5 pb-4">
          <div className="flex items-start gap-3 pr-10">
            <span
              className={cn(
                "flex size-11 shrink-0 items-center justify-center rounded-xl ring-1 ring-border/50",
                TAB_META.get(asset.type)?.tone ?? "bg-muted text-muted-foreground",
              )}
            >
              {React.createElement(TAB_META.get(asset.type)?.icon ?? ServerIcon, { className: "size-5" })}
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex min-w-0 items-center gap-2">
                <SheetTitle className="truncate font-mono text-[17px] leading-6">{assetPrimary(asset)}</SheetTitle>
                {asset.status_code != null && (
                  <span
                    className={cn(
                      "shrink-0 rounded-md border px-1.5 py-0.5 font-mono font-semibold text-[11px] tabular-nums",
                      statusPillClass(asset.status_code),
                    )}
                  >
                    {asset.status_code}
                  </span>
                )}
              </div>
              <SheetDescription className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px]">
                <TypeBadge type={asset.type} />
                <span className="inline-flex min-w-0 items-center gap-1">
                  <BuildingIcon className="size-3 shrink-0" />
                  <span className="truncate">{firstNonEmpty(companyName(asset.company_id)) ?? t("Unassigned")}</span>
                </span>
                <span className="text-muted-foreground/40">·</span>
                <span className="font-mono">#{asset.id}</span>
              </SheetDescription>
            </div>
          </div>
          {(href || asset.url || asset.domain) && (
            <div className="mt-3 flex items-center gap-1">
              {href && (
                <Button size="sm" asChild>
                  <a href={href} target="_blank" rel="noreferrer">
                    <ExternalLinkIcon className="size-3.5" />
                    {t("Open URL")}
                  </a>
                </Button>
              )}
              {asset.url && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t("Copy")}
                      onClick={async () => {
                        if (await copyText(asset.url ?? "")) toast.success(t("Copied"));
                        else toast.error(t("Copy failed; select the content manually to copy"));
                      }}
                    >
                      <CopyIcon className="size-3.5" />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>{t("Copy")}</TooltipContent>
                </Tooltip>
              )}
              {href && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={screenshotBusy ? t("Capturing…") : t("Refresh screenshot")}
                      disabled={screenshotBusy}
                      onClick={() => void captureScreenshot()}
                    >
                      {screenshotBusy ? (
                        <RefreshCwIcon className="size-3.5 animate-spin" />
                      ) : (
                        <CameraIcon className="size-3.5" />
                      )}
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>{screenshotBusy ? t("Capturing…") : t("Refresh screenshot")}</TooltipContent>
                </Tooltip>
              )}
              <Tooltip>
                <TooltipTrigger asChild>
                  <span className="inline-flex">
                    <Button
                      variant="ghost"
                      size="sm"
                      className="gap-1.5"
                      disabled={enrichDisabled}
                      onClick={() => void enrichAsset()}
                    >
                      <SparklesIcon className={cn("size-3.5", enrichBusy && "animate-pulse")} />
                      {enrichLabel}
                    </Button>
                  </span>
                </TooltipTrigger>
                <TooltipContent>{enrichHint}</TooltipContent>
              </Tooltip>
            </div>
          )}
        </SheetHeader>
        <div className="flex shrink-0 gap-1 border-b bg-muted/10 px-5 py-2">
          <div className="flex flex-1 gap-1">
            {detailTabs.map(({ key, label }) => (
              <button
                key={key}
                type="button"
                onClick={() => setDetailTab(key)}
                className={cn(
                  "flex-1 rounded-md px-3 py-1.5 font-medium text-xs transition-colors",
                  detailTab === key
                    ? "bg-background text-foreground shadow-sm ring-1 ring-border"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
        <div className="flex-1 overflow-y-auto px-5 py-4">
          {detailTab === "overview" && (
            <div className="space-y-5">
              {completion && completionItems.length > 0 && (
                <section className="rounded-xl border bg-muted/15 p-2.5">
                  <div className="mb-1.5 flex items-center justify-between gap-2">
                    <h3 className="font-medium text-[10px] text-muted-foreground uppercase tracking-wide">
                      {t("Auto completion")}
                    </h3>
                    <span className="font-mono text-[10px] text-muted-foreground tabular-nums">
                      {completionItems.filter(({ lane }) => lane.state === "done").length}/{completionItems.length}
                    </span>
                  </div>
                  <div className="grid grid-cols-2 gap-1.5">
                    {completionItems.map(({ key, label, lane }) => (
                      <CompletionLaneBadge
                        key={key}
                        className="h-6 w-full justify-start overflow-hidden whitespace-nowrap"
                        label={label}
                        lane={lane}
                      />
                    ))}
                  </div>
                </section>
              )}
              <AssetPriorityDetail asset={asset} onChanged={() => void handlePriorityChanged()} />
              {isReservedAssetIP(asset.ip) && (
                <section className="rounded-xl border border-amber-500/25 bg-amber-500/[0.06] p-2.5">
                  <div className="flex items-center gap-1.5 font-medium text-[11px] text-amber-700 dark:text-amber-400">
                    <ShieldAlertIcon className="size-3.5 shrink-0" />
                    {t("Private or reserved IP")}
                  </div>
                  <p className="mt-1 text-[11px] text-muted-foreground leading-relaxed">
                    {t(
                      "This IP is private or reserved. Ignore this for internal assets; if a public domain resolves here, a proxy fake-IP or DNS interception is the usual cause, so GeoIP, CDN and some fingerprints cannot be completed. Use real DNS and direct egress on the scan node.",
                    )}
                  </p>
                </section>
              )}
              <section>
                <div className="grid grid-cols-2 gap-2">
                  {metrics.map((metric) => (
                    <MetricTile
                      key={metric.label}
                      label={metric.label}
                      value={metric.value}
                      hint={metric.hint}
                      mono={metric.mono}
                      valueClass={metric.valueClass}
                    />
                  ))}
                </div>
              </section>
              {collection && <AssetCollectionSummary collection={collection} onOpen={(tab) => setDetailTab(tab)} />}
              {asset.screenshot_artifact_id && (
                <section>
                  <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
                    {t("Screenshot")}
                  </h3>
                  <div className="overflow-hidden rounded-lg border bg-muted/20">
                    <ArtifactImage
                      artifactId={asset.screenshot_artifact_id}
                      alt={t("Screenshot")}
                      expandable
                      className="max-h-48 w-full object-contain"
                    />
                  </div>
                </section>
              )}
              {(asset.favicon_url || asset.favicon_mmh3) && (
                <section>
                  <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
                    {t("Icon")}
                  </h3>
                  <div className="flex items-center gap-3 rounded-lg border bg-muted/20 p-3">
                    <AssetFavicon
                      asset={asset}
                      className="size-10 rounded-lg border bg-background object-contain p-1"
                    />
                    <div className="min-w-0 flex-1">
                      <p className="truncate font-mono text-[11px]">{asset.favicon_mmh3 || "—"}</p>
                      {iconURL && (
                        <a
                          href={iconURL}
                          target="_blank"
                          rel="noreferrer"
                          className="mt-0.5 block truncate text-[10px] text-muted-foreground underline-offset-2 hover:underline"
                        >
                          {iconURL}
                        </a>
                      )}
                    </div>
                  </div>
                </section>
              )}
              {detailGroups.map((section) => (
                <section key={section.title}>
                  <h3 className="mb-2 font-medium text-muted-foreground text-xs tracking-wide">{section.title}</h3>
                  <div className="grid gap-2 sm:grid-cols-2">
                    {section.fields.map((field) => (
                      <DetailField
                        key={field.label}
                        label={field.label}
                        value={field.value}
                        mono={field.mono}
                        wide={field.wide || section.fields.length === 1}
                        empty={field.empty}
                      />
                    ))}
                  </div>
                </section>
              ))}
              {extraEntries.length > 0 && (
                <section>
                  <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
                    {t("Source metadata")}
                  </h3>
                  <div className="grid gap-2 sm:grid-cols-2">
                    {extraEntries.map((entry) => (
                      <DetailField
                        key={entry.key}
                        label={entry.label}
                        value={entry.value}
                        mono={entry.mono}
                        wide={extraEntries.length === 1}
                      />
                    ))}
                  </div>
                </section>
              )}
              {asset.type === "app" && <AppNetworkTargetsCard appId={asset.id} />}

              {asset.bound_domains && asset.bound_domains.length > 0 && (
                <DetailList title={t("Bound domains")} items={asset.bound_domains} mono />
              )}
              {asset.open_ports && asset.open_ports.length > 0 && (
                <DetailList
                  title={t("Open ports")}
                  items={asset.open_ports.map(
                    (port) =>
                      `${port.port}${port.protocol === "udp" ? "/udp" : ""}${port.service ? `/${port.service}` : ""}`,
                  )}
                  mono
                />
              )}
              {asset.technologies && asset.technologies.length > 0 && (
                <DetailList title={t("Technologies")} items={asset.technologies} />
              )}
              <section>
                <div className="mb-2 flex items-center justify-between gap-2">
                  <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">{t("Tags")}</h3>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="h-6 px-2 text-xs"
                    onClick={() => {
                      setTagDraft((savedTags ?? asset.tags ?? []).join(", "));
                      setEditingTags((v) => !v);
                    }}
                  >
                    {editingTags ? t("Cancel") : t("Edit tags")}
                  </Button>
                </div>
                {editingTags ? (
                  <div className="space-y-2">
                    <Input
                      value={tagDraft}
                      onChange={(event) => setTagDraft(event.target.value)}
                      placeholder="exposed, admin, staging"
                      className="text-xs"
                    />
                    <div className="flex items-center justify-between gap-2">
                      <p className="text-[10px] text-muted-foreground">{t("Comma-separated tags.")}</p>
                      <Button
                        size="sm"
                        className="h-7 px-2 text-xs"
                        onClick={() => {
                          const tags = [
                            ...new Set(
                              tagDraft
                                .split(",")
                                .map((tag) => tag.trim())
                                .filter(Boolean),
                            ),
                          ];
                          api
                            .updateAssetTags(asset.id, tags)
                            .then((updated) => {
                              setSavedTags(updated.tags ?? tags);
                              setEditingTags(false);
                              toast.success(t("Tags updated"));
                            })
                            .catch((err) =>
                              toast.error(t("Failed to update tags: {error}", { error: (err as Error).message })),
                            );
                        }}
                      >
                        {t("Save tags")}
                      </Button>
                    </div>
                  </div>
                ) : (savedTags ?? asset.tags) && (savedTags ?? asset.tags)!.length > 0 ? (
                  <div className="flex flex-wrap gap-1.5">
                    {(savedTags ?? asset.tags)!.map((tag) => (
                      <Badge key={tag} variant="outline" className="max-w-full text-[10px]">
                        <span className="truncate" title={tag}>
                          {tag}
                        </span>
                      </Badge>
                    ))}
                  </div>
                ) : (
                  <p className="rounded-lg border border-dashed bg-muted/15 p-2 text-muted-foreground text-xs">
                    {t("No tags yet.")}
                  </p>
                )}
              </section>
            </div>
          )}
          {detailTab === "family" && (
            <div>
              {familyLoading ? (
                <div className="flex h-48 items-center justify-center gap-2 text-muted-foreground text-sm">
                  <RefreshCwIcon className="size-4 animate-spin" />
                  {t("Loading…")}
                </div>
              ) : familyError ? (
                <div className="rounded-xl border border-destructive/25 bg-destructive/[0.04] p-4 text-destructive text-sm">
                  {familyError}
                </div>
              ) : familyDetail ? (
                <FamilyDetailBody
                  detail={familyDetail}
                  onOpenAsset={onOpenAsset}
                  onJump={(type) => {
                    const root = familyDetail.root_domain;
                    onClose();
                    if (type === "root_domain") onOpenType("root_domain", `domain=="${root}"`);
                    else onOpenType(type, `root_domain=="${root}"`);
                  }}
                />
              ) : null}
            </div>
          )}
          {detailTab === "details" && (
            <div className="space-y-6">
              <section>
                <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
                  {t("HTTP detail")}
                </h3>
                {collection?.http ? (
                  <AssetHTTPDetailCard detail={collection.http} />
                ) : (
                  <HTTPCollectionNoticeCard
                    asset={asset}
                    completion={completion}
                    loading={collectionLoading}
                    error={collectionError}
                    onRetry={() => void loadCollection()}
                  />
                )}
              </section>
              <section>
                <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">{t("TLS")}</h3>
                {certificates.length > 0 ? (
                  <AssetCertificateCards certificates={certificates} />
                ) : (
                  <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-muted-foreground text-xs">
                    {completionLaneHint(completion?.http, t("No certificate collected yet."))}
                  </p>
                )}
                {tlsMetadata.length > 0 && (
                  <details className="mt-2 rounded-lg border bg-muted/15 p-3" open={certificates.length === 0}>
                    <summary className="cursor-pointer font-medium text-muted-foreground text-xs uppercase tracking-wide">
                      {t("TLS metadata")}
                      <span className="ml-1.5 font-mono text-[10px] tabular-nums">({tlsMetadata.length})</span>
                    </summary>
                    <div className="mt-2 grid gap-1.5 sm:grid-cols-2">
                      {tlsMetadata.map((entry) => (
                        <CollectionKV key={entry.key} label={entry.label} value={entry.value} mono />
                      ))}
                    </div>
                  </details>
                )}
              </section>
              <section>
                <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                  <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
                    {t("Screenshot")}
                  </h3>
                  <span className="text-[11px] text-muted-foreground">
                    {screenshotReasonHint || t("Missing screenshots are captured automatically.")}
                  </span>
                </div>
                {asset.screenshot_artifact_id ? (
                  <div className="overflow-hidden rounded-lg border bg-muted/20">
                    <ArtifactImage
                      artifactId={asset.screenshot_artifact_id}
                      alt={t("Screenshot")}
                      expandable
                      className="max-h-80 w-full object-contain"
                    />
                  </div>
                ) : (
                  <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed bg-muted/15 px-4 py-8 text-center">
                    <ImageOffIcon className="size-6 text-muted-foreground/60" />
                    <p className="text-muted-foreground text-xs">
                      {screenshotReasonHint ||
                        (href
                          ? t("The system will capture this screenshot automatically. You can also retry now.")
                          : t("This asset has no HTTP URL to capture."))}
                    </p>
                    {href && (
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7 px-2 text-xs"
                        disabled={screenshotBusy}
                        onClick={() => void captureScreenshot()}
                      >
                        {screenshotBusy ? (
                          <RefreshCwIcon className="size-3 animate-spin" />
                        ) : (
                          <CameraIcon className="size-3" />
                        )}
                        {screenshotBusy ? t("Capturing…") : t("Capture now")}
                      </Button>
                    )}
                  </div>
                )}
              </section>
              {asset.auth && asset.auth.length > 0 && (
                <DetailList
                  title={t("Auth")}
                  items={asset.auth.map((item) => {
                    const record = item as Record<string, unknown>;
                    return firstValue(record.type, record.username, record.name) ?? t("Auth");
                  })}
                />
              )}
              {asset.params && asset.params.length > 0 && (
                <DetailList
                  title={t("Params")}
                  items={asset.params.map((item) => {
                    const record = item as Record<string, unknown>;
                    const name = firstValue(record.name) ?? "?";
                    const location = firstValue(record.location, record.in) ?? "?";
                    return `${name} (${location})`;
                  })}
                  mono
                />
              )}
              {asset.app_description && (
                <section>
                  <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
                    {t("Description")}
                  </h3>
                  <p className="whitespace-pre-wrap rounded-lg border bg-muted/20 p-3 text-sm">
                    {asset.app_description}
                  </p>
                </section>
              )}
              {asset.task_ids.length > 0 && (
                <DetailList title={t("Tasks")} items={asset.task_ids.map((id) => `#${id}`)} mono />
              )}
              {asset.task_source_summary && (
                <section>
                  <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
                    {t("Source")}
                  </h3>
                  <p className="rounded-lg border bg-muted/20 p-3 text-xs">{asset.task_source_summary}</p>
                </section>
              )}
              {asset.quality === "suspicious" && (
                <section className="rounded-lg border border-amber-500/25 bg-amber-500/[0.06] p-3">
                  <div className="flex items-center gap-2 font-medium text-sm">
                    <ShieldAlertIcon className="size-4 text-amber-600" />
                    {t("Quality")}: {t("Suspicious")}
                  </div>
                  <p className="mt-1 text-muted-foreground text-xs">
                    {QUALITY_REASON_LABEL[asset.quality_reason ?? ""] ?? t("Unspecified")}
                  </p>
                </section>
              )}
            </div>
          )}
          {detailTab === "history" && (
            <div className="space-y-6">
              <AssetProvenanceTimeline items={provenance} loading={provenanceLoading} />
              <AssetServiceTimeline items={scanHistory} loading={scanHistoryLoading} />
              <AssetScanHistoryTimeline items={scanHistory} loading={scanHistoryLoading} />
            </div>
          )}
          {detailTab === "access" && (
            <div className="space-y-3">
              <div>
                <h3 className="font-medium text-sm">{t("Access sessions")}</h3>
                <p className="text-muted-foreground text-xs">
                  {t("C2 and WebShell sessions attributed to this asset.")}
                </p>
              </div>
              {accessError ? (
                <div className="rounded-lg border border-destructive/25 bg-destructive/[0.04] p-3 text-destructive text-xs">
                  {accessError}
                </div>
              ) : (
                <AccessSessionList
                  sessions={accessSessions}
                  loading={accessLoading}
                  emptyTitle={t("No Access sessions for this asset")}
                  emptyDescription={t("Probe a WebShell connection or sync a C2 session to attribute it here.")}
                />
              )}
            </div>
          )}
          {detailTab === "collection" && (
            <AssetCollectionView
              asset={asset}
              collection={collection}
              loading={collectionLoading}
              error={collectionError}
              completion={completion}
              onRetry={() => void loadCollection()}
            />
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

type TLSCertificateView = {
  key: string;
  subject?: string;
  issuer?: string;
  serial?: string;
  sans: string[];
  notBefore?: string;
  notAfter?: string;
  fingerprint?: string;
  source?: string;
};

const TLS_CERTIFICATE_KEYS = new Set([
  "certificates",
  "subject",
  "subject_cn",
  "subject_dn",
  "issuer",
  "issuer_cn",
  "issuer_dn",
  "issuer_org",
  "serial",
  "serial_number",
  "sans",
  "subject_an",
  "dns_names",
  "not_before",
  "not_after",
  "notBefore",
  "notAfter",
  "fingerprint_sha256",
  "fingerprint_hash",
  "fingerprint",
]);

function formatCollectionTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() < 1970) return "—";
  return date.toLocaleString();
}

function sortedHeaderEntries(record: Record<string, string> | undefined): [string, string][] {
  return Object.entries(record ?? {}).sort(([a], [b]) => a.localeCompare(b));
}

function tlsCertificateViews(tls?: Record<string, unknown>): TLSCertificateView[] {
  if (!tls) return [];
  const raw = Array.isArray(tls.certificates) ? tls.certificates : [];
  const looksLikeCertificate = ["subject", "subject_dn", "subject_cn", "issuer_dn", "fingerprint_sha256"].some(
    (key) => key in tls,
  );
  const nodes = raw.length > 0 ? raw : looksLikeCertificate ? [tls] : [];
  const views: TLSCertificateView[] = [];
  for (const item of nodes) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue;
    const node = item as Record<string, unknown>;
    const fingerprintHash = node.fingerprint_hash;
    const fingerprint =
      firstValue(node.fingerprint_sha256) ??
      (fingerprintHash && typeof fingerprintHash === "object"
        ? firstValue((fingerprintHash as Record<string, unknown>).sha256)
        : undefined) ??
      firstValue(node.fingerprint);
    const subject = firstValue(node.subject, node.subject_dn, node.subject_cn);
    const issuer = firstValue(node.issuer, node.issuer_dn, node.issuer_cn);
    if (!subject && !issuer && !fingerprint) continue;
    const sans = [
      ...new Set(
        [node.sans, node.subject_an, node.dns_names].flatMap((value) =>
          Array.isArray(value)
            ? value.filter((entry): entry is string => typeof entry === "string" && entry.trim() !== "")
            : [],
        ),
      ),
    ];
    views.push({
      key: fingerprint || `${subject ?? "certificate"}-${views.length}`,
      subject,
      issuer,
      serial: firstValue(node.serial, node.serial_number),
      sans,
      notBefore: firstValue(node.not_before, node.notBefore),
      notAfter: firstValue(node.not_after, node.notAfter),
      fingerprint,
    });
  }
  return views;
}

function tlsMetadataEntries(tls?: Record<string, unknown>): { key: string; label: string; value: string }[] {
  if (!tls) return [];
  return Object.entries(tls)
    .filter(([key, value]) => !TLS_CERTIFICATE_KEYS.has(key) && value !== null && value !== undefined && value !== "")
    .map(([key, value]) => ({
      key,
      label: key,
      value: collectionValue(value),
    }))
    .filter((entry) => entry.value && entry.value !== "—" && entry.value !== "{}" && entry.value !== "[]");
}

function collectionCertificateViews(collection: AssetCollection): TLSCertificateView[] {
  if (collection.certificates.length > 0) {
    return collection.certificates.map((cert) => ({
      key: cert.fingerprint_sha256 || `${cert.subject}-${cert.serial}`,
      subject: cert.subject,
      issuer: cert.issuer,
      serial: cert.serial,
      sans: cert.sans,
      notBefore: cert.not_before,
      notAfter: cert.not_after,
      fingerprint: cert.fingerprint_sha256,
      source: cert.source,
    }));
  }
  return tlsCertificateViews(collection.http?.tls);
}

function assetExtraEntries(asset: Asset): { key: string; label: string; value: string; mono?: boolean }[] {
  const extra = asset.extra;
  if (!extra) return [];
  const labelMap: Record<string, string> = {
    fofa_country: t("Country / region"),
    fofa_province: t("Province"),
    fofa_city: t("City"),
    fofa_os: t("Operating system"),
    fofa_jarm: t("JARM"),
    fofa_icon_hash: t("Icon hash"),
    fofa_product_category: t("Product category"),
    fofa_link: t("FOFA link"),
  };
  return Object.entries(extra)
    .filter(
      ([key, value]) => key !== "edge" && key !== "takeover" && value !== null && value !== undefined && value !== "",
    )
    .map(([key, value]) => {
      const raw = collectionValue(value);
      return {
        key,
        label: labelMap[key] ?? key.replace(/^fofa_/, "FOFA "),
        value: key === "fofa_country" && raw ? (countryLabel(raw) ?? raw) : raw,
        mono: key === "fofa_jarm" || key === "fofa_icon_hash",
      };
    })
    .filter((entry) => entry.value && entry.value !== "—" && entry.value !== "{}" && entry.value !== "[]");
}

function AssetCollectionSummary({
  collection,
  onOpen,
}: {
  collection: AssetCollection;
  onOpen: (tab: "details" | "collection") => void;
}) {
  const certificateCount =
    collection.certificates.length +
    (collection.certificates.length === 0 ? tlsCertificateViews(collection.http?.tls).length : 0);
  const items: { key: string; label: string; count: number; tab: "details" | "collection" }[] = [
    { key: "dns", label: t("DNS records"), count: collection.dns.length, tab: "collection" },
    { key: "certificates", label: t("Certificates"), count: certificateCount, tab: "collection" },
    { key: "http", label: t("HTTP detail"), count: collection.http ? 1 : 0, tab: "details" },
    { key: "services", label: t("Services"), count: collection.services.length, tab: "collection" },
    { key: "identities", label: t("Attribution"), count: collection.identities.length, tab: "collection" },
    { key: "relationships", label: t("Relationships"), count: collection.relationships.length, tab: "collection" },
  ];
  if (items.every((item) => item.count === 0)) return null;
  return (
    <section>
      <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
        {t("Collection overview")}
      </h3>
      <div className="grid grid-cols-2 gap-1.5 sm:grid-cols-3">
        {items.map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => onOpen(item.tab)}
            className="flex min-w-0 items-center justify-between gap-2 rounded-lg border bg-muted/15 px-2.5 py-2 text-left transition-colors hover:bg-muted/30"
          >
            <span className="truncate text-[11px] text-muted-foreground">{item.label}</span>
            <span
              className={cn(
                "font-mono text-xs tabular-nums",
                item.count > 0 ? "text-foreground" : "text-muted-foreground/50",
              )}
            >
              {item.count}
            </span>
          </button>
        ))}
      </div>
    </section>
  );
}

function HTTPCollectionNoticeCard({
  asset,
  completion,
  loading,
  error,
  onRetry,
}: {
  asset: Asset;
  completion: AssetCompletion | null;
  loading: boolean;
  error: string;
  onRetry: () => void;
}) {
  const notice = httpCollectionNotice(asset, completion, loading, error);
  return (
    <div
      className={cn(
        "flex items-start gap-2 rounded-lg border border-dashed p-3 text-xs",
        notice.tone === "error"
          ? "border-destructive/25 bg-destructive/[0.04] text-destructive"
          : "bg-muted/15 text-muted-foreground",
      )}
    >
      <InfoIcon className="mt-0.5 size-3.5 shrink-0" />
      <div className="min-w-0 flex-1">
        <p className="break-words font-medium">{notice.title}</p>
        {notice.detail && <p className="mt-0.5 break-words opacity-80">{notice.detail}</p>}
      </div>
      {error && (
        <Button variant="outline" size="sm" className="h-7 shrink-0 px-2 text-xs" onClick={onRetry}>
          {t("Retry")}
        </Button>
      )}
    </div>
  );
}

function AssetHTTPDetailCard({ detail }: { detail: NonNullable<AssetCollection["http"]> }) {
  const target = httpHref(detail.final_url || detail.url);
  const displayURL = detail.final_url || detail.url;
  const securityHeaders = sortedHeaderEntries(detail.security_headers);
  const headers = sortedHeaderEntries(detail.headers);
  const redirects = detail.redirect_chain ?? [];
  return (
    <div className="space-y-2.5 rounded-lg border bg-muted/15 p-3 text-[11px]">
      <div className="flex flex-wrap items-center gap-2">
        {detail.status_code != null && (
          <span
            className={cn(
              "shrink-0 rounded-md border px-1.5 py-0.5 font-mono font-semibold text-[10px] tabular-nums",
              statusPillClass(detail.status_code),
            )}
          >
            {detail.status_code}
          </span>
        )}
        {target ? (
          <a
            href={target}
            target="_blank"
            rel="noreferrer"
            className="min-w-0 flex-1 break-all font-mono text-xs underline-offset-2 hover:underline"
          >
            {displayURL}
          </a>
        ) : (
          <span className="min-w-0 flex-1 break-all font-mono text-xs">{displayURL}</span>
        )}
        {detail.source && (
          <Badge variant="outline" className="h-5 shrink-0 px-1.5 font-normal text-[9px]">
            {detail.source}
          </Badge>
        )}
      </div>
      <div className="grid gap-1.5 sm:grid-cols-2">
        <CollectionKV label={t("Server")} value={detail.server} mono />
        <CollectionKV label={t("Content type")} value={detail.content_type} mono />
        <CollectionKV label={t("Body SHA-256")} value={detail.body_sha256} mono />
        <CollectionKV label={t("Observed")} value={formatCollectionTime(detail.observed_at)} />
      </div>
      {redirects.length > 0 && (
        <div>
          <p className="mb-1 text-[10px] text-muted-foreground uppercase tracking-wide">{t("Redirects")}</p>
          <div className="space-y-1">
            {redirects.map((hop) => (
              <p key={`${hop.from}-${hop.to}-${hop.status_code}`} className="break-all font-mono text-[10px]">
                {hop.status_code} {hop.from} → {hop.to}
              </p>
            ))}
          </div>
        </div>
      )}
      {securityHeaders.length > 0 && (
        <div>
          <p className="mb-1 text-[10px] text-muted-foreground uppercase tracking-wide">{t("Security headers")}</p>
          <div className="space-y-1">
            {securityHeaders.map(([key, value]) => (
              <p key={key} className="break-all font-mono text-[10px]">
                <span className="text-muted-foreground">{key}:</span> {value}
              </p>
            ))}
          </div>
        </div>
      )}
      {headers.length > 0 && (
        <details>
          <summary className="cursor-pointer text-[10px] text-muted-foreground uppercase tracking-wide">
            {t("Response headers")} · {headers.length}
          </summary>
          <div className="mt-1 max-h-48 space-y-1 overflow-auto rounded-md border bg-background/60 p-2">
            {headers.map(([key, value]) => (
              <p key={key} className="break-all font-mono text-[10px]">
                <span className="text-muted-foreground">{key}:</span> {value}
              </p>
            ))}
          </div>
        </details>
      )}
    </div>
  );
}

function AssetCertificateCards({ certificates }: { certificates: TLSCertificateView[] }) {
  return (
    <div className="space-y-2">
      {certificates.map((cert) => (
        <div key={cert.key} className="rounded-lg border bg-muted/15 p-3 text-[11px]">
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <p className="text-[10px] text-muted-foreground uppercase tracking-wide">{t("Subject")}</p>
              <p className="break-all font-medium text-xs">{cert.subject || t("Certificate")}</p>
            </div>
            {cert.source && (
              <Badge variant="outline" className="h-5 shrink-0 px-1.5 font-normal text-[9px]">
                {cert.source}
              </Badge>
            )}
          </div>
          <div className="mt-2 grid gap-1.5 sm:grid-cols-2">
            <CollectionKV label={t("Issuer")} value={cert.issuer} />
            <CollectionKV label={t("Serial")} value={cert.serial} mono />
            <CollectionKV label={t("Valid from")} value={formatCollectionTime(cert.notBefore)} />
            <CollectionKV label={t("Expires")} value={formatCollectionTime(cert.notAfter)} />
          </div>
          {cert.sans.length > 0 && (
            <div className="mt-2">
              <p className="mb-1 text-[10px] text-muted-foreground uppercase tracking-wide">{t("SANs")}</p>
              <div className="flex flex-wrap gap-1">
                {cert.sans.map((san) => (
                  <Badge key={san} variant="outline" className="h-5 max-w-full px-1.5 font-mono font-normal text-[9px]">
                    <span className="truncate" title={san}>
                      {san}
                    </span>
                  </Badge>
                ))}
              </div>
            </div>
          )}
          {cert.fingerprint && (
            <div className="mt-2 flex items-center gap-1.5">
              <span className="shrink-0 text-[10px] text-muted-foreground">{t("Fingerprint")}</span>
              <span className="min-w-0 truncate font-mono text-[10px] text-muted-foreground" title={cert.fingerprint}>
                {cert.fingerprint}
              </span>
            </div>
          )}
        </div>
      ))}
    </div>
  );
}

function CollectionSectionTitle({ title, count }: { title: string; count?: number }) {
  return (
    <h3 className="mb-2 flex items-center gap-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
      {title}
      {count != null && count > 0 && (
        <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
          {count}
        </Badge>
      )}
    </h3>
  );
}

function AssetCollectionView({
  asset,
  collection,
  loading,
  error,
  completion,
  onRetry,
}: {
  asset: Asset;
  collection: AssetCollection | null;
  loading: boolean;
  error: string;
  completion: AssetCompletion | null;
  onRetry: () => void;
}) {
  if (loading && !collection) {
    return (
      <div className="space-y-3">
        <div className="h-8 w-1/3 animate-pulse rounded bg-muted" />
        <div className="h-24 animate-pulse rounded-lg bg-muted" />
        <div className="h-24 animate-pulse rounded-lg bg-muted" />
      </div>
    );
  }
  if (error && !collection) {
    return (
      <div className="flex items-start gap-2 rounded-lg border border-destructive/25 bg-destructive/[0.04] p-3 text-destructive text-xs">
        <InfoIcon className="mt-0.5 size-3.5 shrink-0" />
        <div className="min-w-0 flex-1">
          <p className="break-words font-medium">{t("Failed to load collection details: {error}", { error })}</p>
          <Button variant="outline" size="sm" className="mt-2 h-7 px-2 text-xs" onClick={onRetry}>
            {t("Retry")}
          </Button>
        </div>
      </div>
    );
  }
  if (!collection) {
    return <CollectionEmpty message={t("No structured collection data yet.")} />;
  }
  const certificates = collectionCertificateViews(collection);
  const httpEmpty = httpCollectionNotice(asset, completion, false, "").title;
  return (
    <div className="space-y-6">
      <section>
        <CollectionSectionTitle title={t("DNS records")} count={collection.dns.length} />
        {collection.dns.length > 0 ? (
          <div className="space-y-1.5">
            {collection.dns.map((record) => (
              <div
                key={`${record.record_type}-${record.name}-${record.value}`}
                className="flex items-start gap-2 rounded-lg border bg-muted/15 px-2.5 py-2"
              >
                <Badge variant="outline" className="mt-0.5 shrink-0 font-mono text-[10px]">
                  {record.record_type}
                </Badge>
                <div className="min-w-0 flex-1">
                  <p className="truncate font-mono text-[11px]">{record.name}</p>
                  <p className="break-all font-mono text-[11px] text-muted-foreground">{record.value}</p>
                </div>
                <div className="flex shrink-0 flex-col items-end gap-0.5">
                  {record.ttl != null && <span className="text-[10px] text-muted-foreground">TTL {record.ttl}</span>}
                  {record.source && <span className="text-[9px] text-muted-foreground/70">{record.source}</span>}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <CollectionEmpty message={completionLaneHint(completion?.dns, t("No DNS records collected yet."))} />
        )}
      </section>

      <section>
        <CollectionSectionTitle title={t("Certificates")} count={certificates.length} />
        {certificates.length > 0 ? (
          <AssetCertificateCards certificates={certificates} />
        ) : (
          <CollectionEmpty message={completionLaneHint(completion?.http, t("No certificate collected yet."))} />
        )}
      </section>

      <section>
        <CollectionSectionTitle title={t("HTTP detail")} count={collection.http ? 1 : 0} />
        {collection.http ? <AssetHTTPDetailCard detail={collection.http} /> : <CollectionEmpty message={httpEmpty} />}
      </section>

      <section>
        <CollectionSectionTitle title={t("Services")} count={collection.services.length} />
        {collection.services.length > 0 ? (
          <div className="space-y-1.5">
            {collection.services.map((svc) => (
              <div key={`${svc.ip}-${svc.port}-${svc.protocol}`} className="rounded-lg border bg-muted/15 p-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant="outline" className="font-mono text-[10px]">
                    {svc.port}/{svc.protocol}
                  </Badge>
                  <span className="text-xs">{svc.service_name || t("Unknown service")}</span>
                  {svc.product && (
                    <span className="text-[11px] text-muted-foreground">
                      {svc.product}
                      {svc.version ? ` ${svc.version}` : ""}
                    </span>
                  )}
                  {svc.state && (
                    <Badge variant="secondary" className="h-5 px-1.5 text-[9px]">
                      {svc.state}
                    </Badge>
                  )}
                </div>
                {svc.ip && <p className="mt-1 font-mono text-[10px] text-muted-foreground">{svc.ip}</p>}
                {(svc.os || svc.cpe.length > 0) && (
                  <p className="mt-1 break-all text-[10px] text-muted-foreground">
                    {svc.os ? `${t("OS")}: ${svc.os}` : ""}
                    {svc.os && svc.cpe.length > 0 ? " · " : ""}
                    {svc.cpe.length > 0 ? `CPE: ${svc.cpe.join(", ")}` : ""}
                  </p>
                )}
                {svc.extra && Object.keys(svc.extra).length > 0 && (
                  <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
                    {Object.entries(svc.extra).map(([key, value]) => (
                      <span key={key} className="break-all">
                        <span className="font-mono">{key.replace(/^fofa_/, "")}:</span> {collectionValue(value)}
                      </span>
                    ))}
                  </div>
                )}
                {svc.banner && (
                  <details className="mt-1.5">
                    <summary className="cursor-pointer text-[10px] text-muted-foreground">{t("Banner")}</summary>
                    <pre className="mt-1 max-h-32 overflow-auto whitespace-pre-wrap break-all rounded bg-background/60 p-1.5 font-mono text-[10px]">
                      {svc.banner}
                    </pre>
                  </details>
                )}
              </div>
            ))}
          </div>
        ) : (
          <CollectionEmpty message={t("No service details collected yet.")} />
        )}
      </section>

      <section>
        <CollectionSectionTitle title={t("Attribution")} count={collection.identities.length} />
        {collection.identities.length > 0 ? (
          <div className="space-y-1.5">
            {collection.identities.map((identity) => (
              <div key={`${identity.kind}-${identity.key}`} className="rounded-lg border bg-muted/15 p-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant="outline" className="text-[10px] uppercase">
                    {identity.kind}
                  </Badge>
                  <span className="min-w-0 flex-1 break-all font-mono text-[11px]">{identity.value}</span>
                  {identity.source && (
                    <span className="shrink-0 text-[10px] text-muted-foreground">{identity.source}</span>
                  )}
                </div>
                {Object.keys(identity.data).length > 0 && (
                  <div className="mt-1 grid gap-1 sm:grid-cols-2">
                    {Object.entries(identity.data).map(([key, value]) => (
                      <p key={key} className="break-all text-[10px] text-muted-foreground">
                        <span className="font-mono">{key}</span>: {collectionValue(value)}
                      </p>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>
        ) : (
          <CollectionEmpty message={completionLaneHint(completion?.identity, t("No identity data collected yet."))} />
        )}
      </section>

      <section>
        <CollectionSectionTitle title={t("Relationships")} count={collection.relationships.length} />
        {collection.relationships.length > 0 ? (
          <div className="space-y-1.5">
            {collection.relationships.map((rel) => (
              <div
                key={`${rel.id}-${rel.relation}`}
                className="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/15 px-2.5 py-2 text-[11px]"
              >
                <Badge variant="outline" className="font-mono text-[10px]">
                  {rel.relation}
                </Badge>
                <span className="min-w-0 break-all font-mono">{rel.to_key || `#${rel.to_asset_id}`}</span>
                <span className="ml-auto flex items-center gap-1.5 text-[10px] text-muted-foreground">
                  {rel.source && <span>{rel.source}</span>}
                  <span>{rel.confidence}</span>
                </span>
              </div>
            ))}
          </div>
        ) : (
          <CollectionEmpty message={t("No relationship data collected yet.")} />
        )}
      </section>
    </div>
  );
}

function CollectionEmpty({ message }: { message?: string }) {
  return (
    <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-muted-foreground text-xs">
      {message ?? t("Not collected yet.")}
    </p>
  );
}

function CollectionKV({ label, value, mono }: { label: string; value?: string; mono?: boolean }) {
  return (
    <div className="min-w-0">
      <p className="text-[10px] text-muted-foreground">{label}</p>
      <p className={cn("break-all", mono && "font-mono text-[10px]")}>{value ? value : "—"}</p>
    </div>
  );
}

function collectionValue(value: unknown): string {
  if (value == null) return "—";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  try {
    return JSON.stringify(value);
  } catch {
    return String(value);
  }
}

function AssetProvenanceTimeline({ items, loading }: { items: AssetProvenance[]; loading: boolean }) {
  let body: React.ReactNode;
  if (loading) {
    body = (
      <div className="space-y-2">
        <div className="h-20 animate-pulse rounded-lg bg-muted" />
        <div className="h-20 animate-pulse rounded-lg bg-muted" />
      </div>
    );
  } else if (items.length === 0) {
    body = (
      <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-muted-foreground text-xs">
        {t("No source records.")}
      </p>
    );
  } else {
    body = (
      <div className="relative space-y-2 before:absolute before:top-3 before:bottom-3 before:left-[5px] before:w-px before:bg-border">
        {items.map((item) => (
          <div key={item.id} className="relative rounded-lg border bg-muted/15 p-3 pl-6">
            <span
              className={cn(
                "absolute top-4 left-[2px] size-2 rounded-full ring-2 ring-background",
                (SOURCE_META[item.source_kind] ?? UNKNOWN_SOURCE_META).dot,
              )}
            />
            <div className="flex flex-wrap items-center justify-between gap-2">
              <SourceBadge kind={item.source_kind} />
              <span className="text-[10px] text-muted-foreground tabular-nums">
                {formatShortDateTime(item.source_observed_at || item.retrieved_at, {
                  seconds: false,
                  empty: "—",
                })}
              </span>
            </div>
            {item.source_ref && (
              <div className="mt-2 min-w-0">
                <p className="text-[9px] text-muted-foreground uppercase tracking-wide">{t("Source reference")}</p>
                <p className="truncate font-mono text-[11px]" title={item.source_ref}>
                  {item.source_ref}
                </p>
              </div>
            )}
            <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
              {item.engine && (
                <span>
                  {t("Engine")}: <span className="font-mono text-foreground">{item.engine}</span>
                </span>
              )}
              <span>
                {t("Confidence")}: <span className="text-foreground">{item.confidence}</span>
              </span>
            </div>
          </div>
        ))}
      </div>
    );
  }
  return (
    <section>
      <h3 className="mb-2 flex items-center gap-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
        {t("Source timeline")}
        {items.length > 0 && (
          <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
            {items.length}
          </Badge>
        )}
      </h3>
      {body}
    </section>
  );
}

function AssetServiceTimeline({ items, loading }: { items: AssetScanHistoryItem[]; loading: boolean }) {
  const points = items.filter((item) => item.kind === "service" || item.kind === "port");
  let body: React.ReactNode;
  if (loading) {
    body = <div className="h-24 animate-pulse rounded-lg bg-muted" />;
  } else if (points.length === 0) {
    body = (
      <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-muted-foreground text-xs">
        {t("No service observations recorded for this asset.")}
      </p>
    );
  } else {
    body = (
      <div className="overflow-hidden rounded-lg border">
        <div className="grid grid-cols-[minmax(0,1fr)_64px_90px] gap-2 border-b bg-muted/30 px-3 py-1.5 font-medium text-[10px] text-muted-foreground uppercase tracking-wide">
          <span>{t("Response")}</span>
          <span>{t("Status")}</span>
          <span className="text-right">{t("Observed")}</span>
        </div>
        {points.map((item) => {
          const payload = (item.data ?? {}) as Record<string, unknown>;
          const asset = (payload.asset ?? {}) as Record<string, unknown>;
          const status = Number(asset.status_code ?? 0);
          const title = firstValue(asset.page_title, asset.title);
          const server = firstValue(payload.web_server, asset.web_server);
          const cdn = firstValue(payload.cdn_name, asset.cdn_name);
          const tech = Array.isArray(asset.technologies) ? asset.technologies.join(", ") : "";
          const url = firstValue(asset.url) ?? item.asset_key;
          return (
            <div
              key={item.id}
              className="grid grid-cols-[minmax(0,1fr)_64px_90px] items-center gap-2 border-b px-3 py-2 last:border-b-0"
            >
              <div className="min-w-0">
                <p className="truncate font-mono text-[11px]" title={url}>
                  {url}
                </p>
                <p className="mt-0.5 truncate text-[10px] text-muted-foreground">
                  {[title, server, cdn, tech].filter(Boolean).join(" · ") || t("No HTTP metadata")}
                </p>
                <Link
                  href={`/scan/jobs/detail?id=${item.job_id}`}
                  className="mt-0.5 inline-flex items-center gap-1 text-[10px] text-muted-foreground hover:underline"
                >
                  #{item.job_id} · {item.engine || item.kind}
                  <ArrowUpRightIcon className="size-2.5" />
                </Link>
              </div>
              <Badge variant="outline" className="h-5 justify-center px-1 text-[10px] tabular-nums">
                {status > 0 ? status : "—"}
              </Badge>
              <span className="text-right text-[10px] text-muted-foreground tabular-nums">
                {formatShortDateTime(item.observed_at, { seconds: false, empty: "—" })}
              </span>
            </div>
          );
        })}
      </div>
    );
  }
  return (
    <section>
      <h3 className="mb-2 flex items-center gap-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
        {t("Service history")}
        {points.length > 0 && (
          <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
            {points.length}
          </Badge>
        )}
      </h3>
      {body}
    </section>
  );
}

function AssetScanHistoryTimeline({ items, loading }: { items: AssetScanHistoryItem[]; loading: boolean }) {
  const rows = items.filter((item) => item.kind !== "service" && item.kind !== "port");
  let body: React.ReactNode;
  if (loading) {
    body = <div className="h-24 animate-pulse rounded-lg bg-muted" />;
  } else if (rows.length === 0) {
    body = (
      <p className="rounded-lg border border-dashed bg-muted/15 p-3 text-muted-foreground text-xs">
        {t("No other scan observations recorded for this asset.")}
      </p>
    );
  } else {
    body = (
      <div className="space-y-2">
        {rows.map((item) => (
          <div key={item.id} className="rounded-lg border bg-muted/15 p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Link
                href={`/scan/jobs/detail?id=${item.job_id}`}
                className="flex min-w-0 items-center gap-1.5 font-medium text-xs hover:underline"
              >
                <span className="truncate">
                  #{item.job_id} {item.job_name}
                </span>
                <ArrowUpRightIcon className="size-3 shrink-0" />
              </Link>
              <span className="text-[10px] text-muted-foreground tabular-nums">
                {formatShortDateTime(item.observed_at, { seconds: false, empty: "—" })}
              </span>
            </div>
            <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
              <span>
                {t("Run")}: <span className="font-mono text-foreground">#{item.run_id}</span>
              </span>
              <span>
                {t("Engine")}: <span className="font-mono text-foreground">{item.engine || "—"}</span>
              </span>
              <Badge variant="outline" className="h-5 px-1.5 text-[9px]">
                {item.kind}
              </Badge>
              <Badge variant="secondary" className="h-5 px-1.5 text-[9px]">
                {item.run_status || "—"}
              </Badge>
            </div>
            <details className="mt-2">
              <summary className="cursor-pointer text-[10px] text-muted-foreground">{t("Data")}</summary>
              <pre className="mt-1 max-h-56 overflow-auto rounded-md border bg-background/60 p-2 text-[10px]">
                {JSON.stringify(item.data ?? {}, null, 2)}
              </pre>
            </details>
          </div>
        ))}
      </div>
    );
  }
  return (
    <section>
      <h3 className="mb-2 flex items-center gap-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
        {t("Scan history")}
        {rows.length > 0 && (
          <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
            {rows.length}
          </Badge>
        )}
      </h3>
      {body}
    </section>
  );
}

function MetricTile({
  label,
  value,
  hint,
  mono,
  valueClass,
}: {
  label: string;
  value?: string;
  hint?: string;
  mono?: boolean;
  valueClass?: string;
}) {
  return (
    <div className="min-w-0 rounded-xl border bg-muted/15 px-3 py-2.5">
      <p className="text-[10px] font-medium text-muted-foreground uppercase tracking-wide">{label}</p>
      <p
        className={cn(
          "mt-1 truncate font-semibold text-sm tabular-nums",
          mono && "font-mono",
          valueClass,
          !value && "font-normal text-muted-foreground",
        )}
        title={value}
      >
        {textOrDash(value)}
      </p>
      {hint ? <p className="mt-0.5 truncate text-[10px] text-muted-foreground">{hint}</p> : null}
    </div>
  );
}

function DetailField({
  label,
  value,
  mono,
  wide,
  empty,
}: {
  label: string;
  value?: string;
  mono?: boolean;
  wide?: boolean;
  empty?: DetailEmptyState;
}) {
  let body: React.ReactNode;
  if (value) {
    body = textOrDash(value);
  } else if (empty) {
    body = (
      <Tooltip>
        <TooltipTrigger asChild>
          <span className="cursor-help border-muted-foreground/40 border-b border-dotted">{empty.label}</span>
        </TooltipTrigger>
        <TooltipContent>{empty.hint ?? empty.label}</TooltipContent>
      </Tooltip>
    );
  } else {
    body = textOrDash(value);
  }
  return (
    <div className={cn("rounded-lg border bg-muted/15 p-2.5", wide && "sm:col-span-2")}>
      <p className="mb-1 text-[10px] text-muted-foreground uppercase tracking-wide">{label}</p>
      <p className={cn("break-all text-xs", mono && "font-mono", !value && "text-muted-foreground")}>{body}</p>
    </div>
  );
}

function DetailList({ title, items, mono }: { title: string; items: string[]; mono?: boolean }) {
  if (items.length === 0) return null;
  return (
    <section>
      <h3 className="mb-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">{title}</h3>
      <div className="flex flex-wrap gap-1.5">
        {items.map((item, index) => (
          <Badge
            key={`${item}-${index}`}
            variant="outline"
            className={cn("max-w-full text-[10px]", mono && "font-mono")}
          >
            <span className="truncate" title={item}>
              {item}
            </span>
          </Badge>
        ))}
      </div>
    </section>
  );
}

type AssetMetric = {
  label: string;
  value?: string;
  hint?: string;
  mono?: boolean;
  valueClass?: string;
};

type DetailEmptyState = { label: string; hint?: string };
type DetailFieldDef = {
  label: string;
  value?: string;
  mono?: boolean;
  wide?: boolean;
  empty?: DetailEmptyState;
};
type DetailSection = { title: string; fields: DetailFieldDef[] };

function assetMetrics(asset: Asset, company: string): AssetMetric[] {
  const companyValue = firstNonEmpty(company) ?? t("Unassigned");
  const status = asset.status_code != null ? String(asset.status_code) : undefined;
  const statusMetric: AssetMetric = {
    label: t("Status"),
    value: status,
    mono: true,
    valueClass: asset.status_code != null && status ? httpStatusTone(asset.status_code) : undefined,
  };
  const lastSeen = formatShortDateTime(asset.last_seen, { seconds: false, empty: "—" });
  const lastSeenMetric: AssetMetric = {
    label: t("Last seen"),
    value: lastSeen,
  };
  switch (asset.type) {
    case "root_domain":
      return [
        { label: t("Domain"), value: asset.domain, mono: true },
        { label: t("ICP filing"), value: asset.icp },
        { label: t("Company"), value: companyValue },
        lastSeenMetric,
      ];
    case "ip":
      return [
        { label: "IP", value: asset.ip, mono: true },
        { label: t("C-segment"), value: asset.c_segment, mono: true },
        { label: t("Country / region"), value: countryLabel(asset.country_code) },
        lastSeenMetric,
      ];
    case "subdomain":
      return [
        { label: t("Record type"), value: asset.record_type, mono: true },
        { label: t("Country / region"), value: countryLabel(asset.country_code) },
        { label: t("ICP filing"), value: asset.icp },
        lastSeenMetric,
      ];
    case "app":
      return [
        { label: t("Category"), value: asset.category },
        { label: t("ICP filing"), value: asset.app_icp },
        { label: t("Company"), value: companyValue },
        lastSeenMetric,
      ];
    case "service":
      return [
        statusMetric,
        {
          label: t("Service"),
          value: firstNonEmpty(asset.service_name, asset.service_type),
          hint:
            [
              asset.port != null ? `${t("Port")} ${asset.port}` : "",
              [asset.service_product, asset.service_version].filter(Boolean).join(" "),
            ]
              .filter(Boolean)
              .join(" · ") || undefined,
        },
        { label: "IP", value: asset.ip, mono: true },
        lastSeenMetric,
      ];
    case "endpoint":
      return [
        statusMetric,
        { label: t("Method"), value: asset.method, mono: true },
        { label: "IP", value: asset.ip, mono: true },
        lastSeenMetric,
      ];
  }
}

// isReservedAssetIP marks addresses that can never be mapped by GeoIP. The
// 198.18.0.0/15 range is the common proxy "fake-IP" pool, which otherwise hides
// the real reason a country flag is missing.
function isReservedAssetIP(ip?: string): boolean {
  const value = (ip ?? "").trim();
  if (!value) return false;
  if (value.includes(":")) {
    const lower = value.toLowerCase();
    return lower === "::1" || lower.startsWith("fc") || lower.startsWith("fd") || lower.startsWith("fe80");
  }
  const parts = value.split(".").map((part) => Number(part));
  if (parts.length !== 4 || parts.some((part) => !Number.isInteger(part) || part < 0 || part > 255)) {
    return false;
  }
  const [a, b, c] = parts;
  return (
    a === 0 ||
    a === 10 ||
    a === 127 ||
    (a === 169 && b === 254) ||
    (a === 172 && b >= 16 && b <= 31) ||
    (a === 192 && b === 168) ||
    (a === 100 && b >= 64 && b <= 127) ||
    (a === 198 && (b === 18 || b === 19)) ||
    (a === 192 && b === 0) ||
    (a === 198 && b === 51 && c === 100) ||
    (a === 203 && b === 0 && c === 113) ||
    a >= 224
  );
}

function httpFieldEmpty(asset: Asset): DetailEmptyState {
  if (!asset.url) return { label: t("Not applicable"), hint: t("No URL") };
  if (asset.status_code == null) {
    return {
      label: t("Not collected"),
      hint: t("The HTTP probe has not finished; the automatic pass will retry it."),
    };
  }
  if (asset.status_code >= 400) {
    return {
      label: `HTTP ${asset.status_code}`,
      hint: t("The probe failed or returned an error, so this field was not captured."),
    };
  }
  return {
    label: t("Not returned"),
    hint: t("The probe succeeded, but the target did not return this field."),
  };
}

function serviceDetectionEmpty(): DetailEmptyState {
  return {
    label: t("Requires service detection"),
    hint: t("Filled by nmap service/version detection; an HTTP probe does not provide it."),
  };
}

function geoFieldEmpty(asset: Asset): DetailEmptyState {
  if (!asset.ip) {
    return { label: t("No data"), hint: t("No IP has been resolved for this asset yet.") };
  }
  if (isReservedAssetIP(asset.ip)) {
    return {
      label: t("IP not locatable"),
      hint: t("Private or reserved IP (such as a proxy fake-IP); GeoIP cannot map it."),
    };
  }
  return {
    label: t("Unknown"),
    hint: t("GeoIP is not configured, or the database has no country for this IP."),
  };
}

function detailSections(asset: Asset, company: string): DetailSection[] {
  const firstSeen = formatShortDateTime(asset.first_seen, { seconds: false, empty: "—" });
  const lastSeen = formatShortDateTime(asset.last_seen, { seconds: false, empty: "—" });
  const companyValue = firstNonEmpty(company) ?? t("Unassigned");
  const probeEmpty = httpFieldEmpty(asset);
  const geoEmpty = geoFieldEmpty(asset);
  const serviceEmpty = serviceDetectionEmpty();
  const edge = edgeEvidence(asset);
  const edgeFields: DetailFieldDef[] = [];
  if (edge?.wafProvider) {
    edgeFields.push({ label: t("WAF provider"), value: edge.wafProvider });
  }
  if (edge?.challenge) {
    edgeFields.push({ label: t("Challenge"), value: firstNonEmpty(edge.challengeKind) ?? t("Yes") });
  }
  if (edge?.anycastLikely) {
    edgeFields.push({ label: t("Anycast likely"), value: t("Yes") });
  }
  if (edge?.signals.length) {
    edgeFields.push({ label: t("Edge signals"), value: edge.signals.join(", "), mono: true, wide: true });
  }
  const takeover = takeoverEvidence(asset);
  const takeoverFields: DetailFieldDef[] = [];
  if (takeover?.provider) {
    takeoverFields.push({ label: t("CNAME provider"), value: takeover.provider });
  }
  if (takeover?.cnameChain.length) {
    takeoverFields.push({
      label: t("CNAME chain"),
      value: takeover.cnameChain.join(" → "),
      mono: true,
      wide: true,
    });
  }
  if (takeover?.dangling) {
    takeoverFields.push({ label: t("Takeover candidate"), value: t("Yes") });
    takeoverFields.push({
      label: t("DNS status"),
      value: takeover.dnsStatus === "nxdomain" ? "NXDOMAIN" : t("No address records"),
    });
  }
  switch (asset.type) {
    case "root_domain":
      return [
        {
          title: t("Details"),
          fields: [
            { label: t("Domain"), value: asset.domain, mono: true },
            { label: t("ICP filing"), value: asset.icp },
            { label: t("Company"), value: companyValue },
            { label: t("First seen"), value: firstSeen },
            { label: t("Last seen"), value: lastSeen },
            ...takeoverFields,
          ],
        },
      ];
    case "ip":
      return [
        {
          title: t("Details"),
          fields: [
            { label: "IP", value: asset.ip, mono: true },
            { label: t("C-segment"), value: asset.c_segment, mono: true },
            { label: t("Country / region"), value: countryLabel(asset.country_code), empty: geoEmpty },
            { label: t("Company"), value: companyValue },
            { label: t("First seen"), value: firstSeen },
            { label: t("Last seen"), value: lastSeen },
          ],
        },
      ];
    case "subdomain":
      return [
        {
          title: t("Details"),
          fields: [
            { label: t("Domain"), value: asset.domain, mono: true },
            { label: t("Root domain"), value: asset.root_domain, mono: true },
            { label: t("Record type"), value: asset.record_type },
            { label: t("Record value"), value: recordValueText(asset), mono: true, wide: true },
            { label: t("Country / region"), value: countryLabel(asset.country_code), empty: geoEmpty },
            { label: t("ICP filing"), value: asset.icp },
            { label: t("Company"), value: companyValue },
            { label: t("First seen"), value: firstSeen },
            { label: t("Last seen"), value: lastSeen },
            ...takeoverFields,
          ],
        },
      ];
    case "app":
      return [
        {
          title: t("Details"),
          fields: [
            { label: t("App name"), value: asset.app_name },
            { label: t("Bundle ID"), value: asset.bundle_id, mono: true },
            { label: t("Category"), value: asset.category },
            { label: t("ICP filing"), value: asset.app_icp },
            { label: t("Company"), value: companyValue },
            { label: t("First seen"), value: firstSeen },
            { label: t("Last seen"), value: lastSeen },
          ],
        },
      ];
    case "service":
      return [
        {
          title: t("Request"),
          fields: [
            { label: t("Page title"), value: asset.page_title, wide: true, empty: probeEmpty },
            { label: t("URL"), value: asset.url, mono: true, wide: true },
            { label: "IP", value: asset.ip, mono: true, empty: geoEmpty },
            {
              label: t("Port"),
              value: asset.port != null ? String(asset.port) : undefined,
              mono: true,
              empty: probeEmpty,
            },
          ],
        },
        {
          title: t("Fingerprint"),
          fields: [
            { label: t("Fingerprint"), value: asset.favicon_mmh3, mono: true, empty: probeEmpty },
            { label: t("Response hash"), value: asset.response_body_hash, mono: true, empty: probeEmpty },
            { label: t("Web server"), value: asset.web_server, empty: probeEmpty },
            { label: t("CDN"), value: asset.cdn_name, empty: probeEmpty },
            { label: t("JARM"), value: asset.jarm, mono: true, empty: probeEmpty },
            ...edgeFields,
            ...takeoverFields,
          ],
        },
        {
          title: t("Details"),
          fields: [
            {
              label: t("Service"),
              value: firstNonEmpty(asset.service_name, asset.service_type),
              empty: probeEmpty,
            },
            { label: t("Product"), value: asset.service_product, empty: serviceEmpty },
            { label: t("Version"), value: asset.service_version, mono: true, empty: serviceEmpty },
            { label: "CPE", value: asset.service_cpe?.join(", "), mono: true, wide: true, empty: serviceEmpty },
            {
              label: t("Status"),
              value: asset.status_code != null ? String(asset.status_code) : undefined,
              mono: true,
              empty: probeEmpty,
            },
            { label: t("Country / region"), value: countryLabel(asset.country_code), empty: geoEmpty },
            { label: t("Company"), value: companyValue },
            { label: t("First seen"), value: firstSeen },
            { label: t("Last seen"), value: lastSeen },
          ],
        },
      ];
    case "endpoint":
      return [
        {
          title: t("Request"),
          fields: [
            { label: t("Method"), value: asset.method, mono: true },
            { label: t("URL"), value: asset.url, mono: true, wide: true },
          ],
        },
        {
          title: t("Details"),
          fields: [
            {
              label: t("Status"),
              value: asset.status_code != null ? String(asset.status_code) : undefined,
              mono: true,
              empty: probeEmpty,
            },
            { label: "IP", value: asset.ip, mono: true, empty: geoEmpty },
            { label: t("Country / region"), value: countryLabel(asset.country_code), empty: geoEmpty },
            { label: t("Company"), value: companyValue },
            { label: t("First seen"), value: firstSeen },
            { label: t("Last seen"), value: lastSeen },
          ],
        },
      ];
  }
}

// assetIconURL resolves the image the icon filter shows: the URL httpx stored,
// otherwise the conventional /favicon.ico of the asset's own origin.
function assetIconURL(asset: Asset): string | undefined {
  const stored = asset.favicon_url?.trim();
  if (stored && /^https?:\/\//i.test(stored)) return stored;
  if (!asset.url) return undefined;
  try {
    const parsed = new URL(asset.url);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return undefined;
    return `${parsed.origin}/favicon.ico`;
  } catch {
    return undefined;
  }
}

function AssetFavicon({ asset, className }: { asset: Asset; className?: string }) {
  const { src, failed } = useAssetFavicon(assetIconURL(asset));
  const [brokenSrc, setBrokenSrc] = React.useState<string | undefined>(undefined);
  const broken = Boolean(src) && brokenSrc === src;
  if (!src || failed || broken) {
    return (
      <span
        className={cn(
          "flex items-center justify-center rounded-md border bg-muted/40 text-muted-foreground",
          className,
        )}
      >
        <FingerprintIcon className="size-4" />
      </span>
    );
  }
  return (
    <img
      src={src}
      alt=""
      loading="lazy"
      onError={() => setBrokenSrc(src)}
      className={cn("object-contain", className)}
    />
  );
}

function assetPrimary(asset: Asset): string {
  switch (asset.type) {
    case "root_domain":
    case "subdomain":
      return firstNonEmpty(asset.domain) ?? `#${asset.id}`;
    case "ip":
      return firstNonEmpty(asset.ip) ?? `#${asset.id}`;
    case "app":
      return firstNonEmpty(asset.app_name, asset.bundle_id) ?? `#${asset.id}`;
    case "service":
      return firstNonEmpty(asset.domain, asset.url, asset.ip, asset.service_name) ?? `#${asset.id}`;
    case "endpoint":
      return firstNonEmpty(asset.url) ?? `#${asset.id}`;
  }
}

function assetSubtitle(asset: Asset): string | undefined {
  switch (asset.type) {
    case "root_domain":
      return firstNonEmpty(asset.icp);
    case "subdomain":
      return firstNonEmpty(asset.root_domain);
    case "ip":
      return firstNonEmpty(asset.c_segment);
    case "app":
      return firstNonEmpty(asset.bundle_id, asset.category);
    case "service":
      return [
        asset.ip,
        asset.port ? `:${asset.port}` : "",
        [asset.service_name, asset.service_product, asset.service_version].filter(Boolean).join(" "),
      ]
        .filter(Boolean)
        .join(" · ");
    case "endpoint":
      return firstNonEmpty(asset.method);
  }
}

function recordValueText(asset: Asset): string {
  if (Array.isArray(asset.record_value)) return textOrDash(asset.record_value.join(", "));
  return textOrDash(asset.record_value);
}

type AssetEdgeEvidence = {
  wafProvider?: string;
  challenge: boolean;
  challengeKind?: string;
  anycastLikely: boolean;
  signals: string[];
};

function edgeEvidence(asset: Asset): AssetEdgeEvidence | undefined {
  const raw = asset.extra?.edge;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return undefined;
  const record = raw as Record<string, unknown>;
  const evidence: AssetEdgeEvidence = {
    wafProvider: firstValue(record.waf_provider),
    challenge: record.challenge === true,
    challengeKind: firstValue(record.challenge_kind),
    anycastLikely: record.anycast_likely === true,
    signals: Array.isArray(record.signals)
      ? record.signals.filter((signal): signal is string => typeof signal === "string" && !!signal.trim())
      : [],
  };
  if (!evidence.wafProvider && !evidence.challenge && !evidence.anycastLikely && !evidence.signals.length) {
    return undefined;
  }
  return evidence;
}

type AssetTakeoverEvidence = {
  provider?: string;
  cnameChain: string[];
  dangling: boolean;
  dnsStatus?: string;
};

function takeoverEvidence(asset: Asset): AssetTakeoverEvidence | undefined {
  const raw = asset.extra?.takeover;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return undefined;
  const record = raw as Record<string, unknown>;
  const evidence: AssetTakeoverEvidence = {
    provider: firstValue(record.provider),
    cnameChain: Array.isArray(record.cname_chain)
      ? record.cname_chain.filter((host): host is string => typeof host === "string" && !!host.trim())
      : [],
    dangling: record.dangling === true,
    dnsStatus: firstValue(record.dns_status),
  };
  if (!evidence.provider && !evidence.cnameChain.length && !evidence.dangling) return undefined;
  return evidence;
}

function paramsLabel(asset: Asset): string[] {
  return (asset.params ?? []).map((item) => {
    const record = item as Record<string, unknown>;
    const name = firstValue(record.name) ?? "?";
    const location = firstValue(record.location, record.in) ?? "";
    return location ? `${name}(${location})` : name;
  });
}

function firstNonEmpty(...values: Array<string | null | undefined>): string | undefined {
  for (const value of values) {
    if (value?.trim()) return value;
  }
  return undefined;
}

function textOrDash(value?: string | null): string {
  return firstNonEmpty(value) ?? "—";
}

function firstValue(...values: unknown[]): string | undefined {
  for (const value of values) {
    if (value === null || value === undefined) continue;
    const text = String(value).trim();
    if (text) return text;
  }
  return undefined;
}
