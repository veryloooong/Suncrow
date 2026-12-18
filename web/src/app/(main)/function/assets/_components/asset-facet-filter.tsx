"use client";

import * as React from "react";

import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CpuIcon,
  EyeIcon,
  EyeOffIcon,
  FileTextIcon,
  FingerprintIcon,
  Globe2Icon,
  GlobeIcon,
  HashIcon,
  LayersIcon,
  type LucideIcon,
  NetworkIcon,
  SearchIcon,
  ServerIcon,
  SlidersHorizontalIcon,
  TagIcon,
  XIcon,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { useAssetFavicon } from "@/lib/asset-icons";
import { countryLabel } from "@/lib/region";
import type { AssetFacetGroup, NewAssetType } from "@/lib/types";
import { cn } from "@/lib/utils";

export type FacetSelection = Record<string, string[]>;

type GroupMeta = { label: string; icon: LucideIcon; mono?: boolean };

// The panel is ordered like the FOFA filter rail: the visual identity (icon)
// and the geography come first, then the dimensions operators reach for most
// often, with the long-tail inventory dimensions last.
const GROUP_META: Record<string, GroupMeta> = {
  favicon: { label: t("Icon"), icon: FingerprintIcon, mono: true },
  country: { label: t("Country / region ranking"), icon: Globe2Icon },
  port: { label: t("Port ranking"), icon: NetworkIcon, mono: true },
  service_type: { label: t("Protocol ranking"), icon: LayersIcon },
  technology: { label: t("Technology ranking"), icon: CpuIcon },
  web_server: { label: t("Web server ranking"), icon: ServerIcon },
  status_code: { label: t("Status code ranking"), icon: HashIcon, mono: true },
  cdn_name: { label: t("CDN ranking"), icon: Globe2Icon },
  service_name: { label: t("Service name ranking"), icon: ServerIcon },
  source_kind: { label: t("Source ranking"), icon: TagIcon },
  tag: { label: t("Tag ranking"), icon: TagIcon },
  jarm: { label: t("JARM ranking"), icon: HashIcon, mono: true },
  category: { label: t("Category ranking"), icon: TagIcon },
  record_type: { label: t("Record type ranking"), icon: FileTextIcon },
  method: { label: t("Method ranking"), icon: SlidersHorizontalIcon },
  c_segment: { label: t("C-segment ranking"), icon: GlobeIcon, mono: true },
  icp: { label: t("ICP ranking"), icon: FileTextIcon },
  app_icp: { label: t("App ICP ranking"), icon: FileTextIcon },
};

const GROUP_ORDER = Object.keys(GROUP_META);
const NUMERIC_GROUPS = new Set(["port", "status_code"]);
const SKELETON_ROWS = ["row-1", "row-2", "row-3", "row-4", "row-5", "row-6", "row-7", "row-8"];

// Chips use the short dimension name; the ranking panel uses the longer title.
const GROUP_SHORT_LABELS: Record<string, string> = {
  port: t("Port"),
  service_type: t("Service type"),
  technology: t("Technology"),
  web_server: t("Web server"),
  cdn_name: t("CDN"),
  country: t("Country / region"),
  jarm: t("JARM"),
  favicon: t("Icon"),
  tag: t("Tag"),
  source_kind: t("Source"),
  status_code: t("Status code"),
  service_name: t("Service name"),
  record_type: t("Record type"),
  method: t("Method"),
  category: t("Category"),
  c_segment: t("C segment"),
  icp: t("ICP"),
  app_icp: t("App ICP"),
};

const SOURCE_VALUE_LABELS: Record<string, string> = {
  manual: t("Manual"),
  scan: t("Scan"),
  agent: t("Agent"),
  fofa: "FOFA",
  scopesentry: "ScopeSentry",
  import: t("Import"),
  system: t("System"),
  legacy: t("Legacy source"),
};

function facetValueLabel(key: string, value: string): string {
  if (key === "source_kind") return SOURCE_VALUE_LABELS[value] ?? value;
  if (key === "country") return countryLabel(value) ?? value;
  return value;
}

// A raw MMH3 hash reads as a wall of digits; keep only a short tail so the
// icon stays the recognisable part of a favicon row or chip.
function facetDisplayLabel(key: string, value: string): string {
  if (key === "favicon" && value.length > 6) {
    const tail = value.replace(/^-/, "").slice(-6);
    return `…${tail}`;
  }
  return facetValueLabel(key, value);
}

function usableValue(key: string, value: string): boolean {
  if (!value || value.includes('"')) return false;
  return NUMERIC_GROUPS.has(key) ? /^\d+$/.test(value) : true;
}

// buildFacetDSL turns selected values into the same DSL the search box uses.
// Values in one group are ORed (nginx OR apache); groups are ANDed, matching
// the expectation that "nginx + 443" means both conditions hold.
export function buildFacetDSL(selection: FacetSelection): string {
  const clauses: string[] = [];
  for (const key of GROUP_ORDER) {
    const values = (selection[key] ?? []).filter((value) => usableValue(key, value));
    if (!values.length) continue;
    const parts = values.map((value) => (NUMERIC_GROUPS.has(key) ? `${key}==${value}` : `${key}=="${value}"`));
    clauses.push(parts.length === 1 ? parts[0] : `(${parts.join(" OR ")})`);
  }
  return clauses.join(" AND ");
}

function selectionCount(selection: FacetSelection): number {
  return Object.values(selection).reduce((sum, values) => sum + values.length, 0);
}

function useAssetFacets(type: NewAssetType, companyId: number | null, unassigned = false) {
  const [groups, setGroups] = React.useState<AssetFacetGroup[]>([]);
  const [geoipConfigured, setGeoipConfigured] = React.useState(false);
  const [loading, setLoading] = React.useState(true);

  React.useEffect(() => {
    let cancelled = false;
    setLoading(true);
    api
      .assetFacets(type, companyId, 12, unassigned)
      .then((result) => {
        if (!cancelled) {
          setGroups(result?.groups ?? []);
          setGeoipConfigured(Boolean(result?.geoip_configured));
        }
      })
      .catch(() => {
        if (!cancelled) {
          setGroups([]);
          setGeoipConfigured(false);
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [type, companyId, unassigned]);

  return { groups, loading, geoipConfigured };
}

type RankedValue = { value: string; count: number; icon?: string };

function FacetFavicon({ url, selected }: { url?: string; selected: boolean }) {
  const { src, failed, loading } = useAssetFavicon(url);
  const [broken, setBroken] = React.useState(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: reset the broken state when the favicon URL changes.
  React.useEffect(() => setBroken(false), [src]);

  if (src && !broken) {
    return (
      <img
        src={src}
        alt=""
        loading="lazy"
        onError={() => setBroken(true)}
        className={cn(
          "size-6 shrink-0 rounded-[5px] border bg-background object-contain",
          selected && "border-primary/40",
        )}
      />
    );
  }
  return (
    <span
      className={cn(
        "flex size-6 shrink-0 items-center justify-center rounded-[5px] border bg-muted/40",
        loading && "animate-pulse",
        failed && "opacity-70",
      )}
    >
      <FingerprintIcon className="size-3 text-muted-foreground" />
    </span>
  );
}

// A value can stay selected after it falls out of the top-N payload (or after
// the tab changes). Keep it visible with a zero count so it can be removed.
function rankValues(group: AssetFacetGroup | undefined, selected: string[]): RankedValue[] {
  const values: RankedValue[] = [...(group?.values ?? [])];
  const known = new Set(values.map((item) => item.value));
  const missing = selected.filter((value) => !known.has(value));
  if (missing.length) values.unshift(...missing.map((value) => ({ value, count: 0 })));
  return values;
}

type FacetPanelProps = {
  type: NewAssetType;
  companyId: number | null;
  unassigned?: boolean;
  selection: FacetSelection;
  onChange: (next: FacetSelection) => void;
  onCollapse?: () => void;
  onClose?: () => void;
};

function FacetPanel({ type, companyId, unassigned, selection, onChange, onCollapse, onClose }: FacetPanelProps) {
  const { groups, loading, geoipConfigured } = useAssetFacets(type, companyId, unassigned);
  const [searchOpen, setSearchOpen] = React.useState(false);
  const [term, setTerm] = React.useState("");
  const activeCount = selectionCount(selection);
  const normalizedTerm = term.trim().toLowerCase();
  const hasCountryRanking = groups.some((group) => group.key === "country" && group.values.length > 0);

  const ordered = React.useMemo(() => {
    const byKey = new Map(groups.map((group) => [group.key, group]));
    return GROUP_ORDER.flatMap((key) => {
      const selected = selection[key] ?? [];
      const group = byKey.get(key);
      if (!group && selected.length === 0) return [];
      return [{ key, values: rankValues(group, selected) }];
    });
  }, [groups, selection]);

  const visible = React.useMemo(() => {
    if (!normalizedTerm) return ordered;
    return ordered
      .map((group) => ({
        ...group,
        values: group.values.filter((item) => {
          const label = facetValueLabel(group.key, item.value);
          return item.value.toLowerCase().includes(normalizedTerm) || label.toLowerCase().includes(normalizedTerm);
        }),
      }))
      .filter((group) => group.values.length > 0);
  }, [ordered, normalizedTerm]);

  const toggle = (key: string, value: string) => {
    const current = selection[key] ?? [];
    const next = current.includes(value) ? current.filter((item) => item !== value) : [...current, value];
    const updated = { ...selection };
    if (next.length) updated[key] = next;
    else delete updated[key];
    onChange(updated);
  };

  let body: React.ReactNode;
  if (loading) {
    body = (
      <div className="space-y-2 py-1">
        {SKELETON_ROWS.map((key) => (
          <div key={key} className="h-5 animate-pulse rounded-md bg-muted" />
        ))}
      </div>
    );
  } else if (visible.length === 0) {
    body = (
      <div className="py-8 text-center text-muted-foreground text-xs">
        {normalizedTerm ? t("No matching values.") : t("No filterable values in this view.")}
      </div>
    );
  } else {
    body = visible.map((group) => {
      const meta = GROUP_META[group.key];
      const Icon = meta?.icon ?? TagIcon;
      return (
        <section key={group.key}>
          <h3 className="flex items-center gap-1.5 px-1 pb-1 font-medium text-[10px] text-muted-foreground uppercase tracking-wide">
            <Icon className="size-3" />
            {meta?.label ?? group.key}
          </h3>
          {group.key === "favicon" ? (
            <div className="grid grid-cols-4 gap-1">
              {group.values.map((item) => {
                const selected = (selection[group.key] ?? []).includes(item.value);
                return (
                  <button
                    key={item.value}
                    type="button"
                    aria-pressed={selected}
                    title={item.value}
                    onClick={() => toggle(group.key, item.value)}
                    className={cn(
                      "relative flex h-[52px] flex-col items-center justify-center gap-1 rounded-lg border px-1 transition-colors",
                      selected
                        ? "border-primary/50 bg-primary/10 ring-1 ring-primary/20"
                        : "border-border/70 bg-background/40 hover:border-primary/30 hover:bg-muted/60",
                    )}
                  >
                    {selected && <span className="absolute top-1 right-1 size-1.5 rounded-full bg-primary" />}
                    <FacetFavicon url={item.icon} selected={selected} />
                    <span
                      className={cn(
                        "font-medium text-[9px] leading-none tabular-nums",
                        selected ? "text-primary/80" : "text-muted-foreground",
                      )}
                    >
                      {item.count.toLocaleString()}
                    </span>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="space-y-px">
              {group.values.map((item) => {
                const selected = (selection[group.key] ?? []).includes(item.value);
                const label = facetDisplayLabel(group.key, item.value);
                return (
                  <button
                    key={item.value}
                    type="button"
                    aria-pressed={selected}
                    title={item.value}
                    onClick={() => toggle(group.key, item.value)}
                    className={cn(
                      "flex w-full items-center gap-1.5 rounded-md px-1.5 py-1 text-left text-xs transition-colors",
                      selected ? "bg-primary/10 text-primary" : "hover:bg-muted/70",
                    )}
                  >
                    <ChevronRightIcon
                      className={cn("size-3 shrink-0", selected ? "text-primary" : "text-muted-foreground/50")}
                    />
                    <span className={cn("min-w-0 flex-1 truncate", meta?.mono && "font-mono")}>{label}</span>
                    <span
                      className={cn("shrink-0 tabular-nums", selected ? "text-primary/70" : "text-muted-foreground")}
                    >
                      {item.count.toLocaleString()}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </section>
      );
    });
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex shrink-0 items-center gap-1 border-b px-2 py-1.5">
        <Button
          variant="ghost"
          size="icon"
          className="size-7 text-muted-foreground"
          aria-label={t("Search filters")}
          aria-pressed={searchOpen}
          onClick={() => {
            setSearchOpen((value) => {
              if (value) setTerm("");
              return !value;
            });
          }}
        >
          <SearchIcon className="size-3.5" />
        </Button>
        <span className="min-w-0 flex-1 truncate font-medium text-xs">{t("Rankings")}</span>
        {activeCount > 0 && (
          <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
            {activeCount}
          </Badge>
        )}
        {onCollapse && (
          <Button
            variant="ghost"
            size="icon"
            className="size-7 text-muted-foreground"
            aria-label={t("Collapse panel")}
            onClick={onCollapse}
          >
            <EyeIcon className="size-3.5" />
          </Button>
        )}
        {onClose && (
          <Button
            variant="ghost"
            size="icon"
            className="size-7 text-muted-foreground"
            aria-label={t("Close")}
            onClick={onClose}
          >
            <XIcon className="size-3.5" />
          </Button>
        )}
      </div>

      {searchOpen && (
        <div className="shrink-0 border-b px-2 py-1.5">
          <input
            // biome-ignore lint/a11y/noAutofocus: the field is only rendered after the user asks to search.
            autoFocus
            value={term}
            onChange={(event) => setTerm(event.target.value)}
            placeholder={t("Search values…")}
            aria-label={t("Search values…")}
            className="h-7 w-full rounded-md border bg-background px-2 text-xs outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
          />
        </div>
      )}

      <div className="scrollbar-soft min-h-0 flex-1 space-y-3 overflow-y-auto px-2 py-2">
        {body}

        {!normalizedTerm && !hasCountryRanking && (
          <div className="rounded-lg border border-dashed px-2 py-1.5">
            <div className="flex items-center gap-1.5 font-medium text-[11px] text-muted-foreground">
              <Globe2Icon className="size-3" />
              {t("Country / region ranking")}
            </div>
            <p className="mt-1 text-[10px] text-muted-foreground/80 leading-relaxed">
              {t(
                geoipConfigured
                  ? "GeoIP is configured, but no public asset IP could be mapped to a country yet."
                  : "GeoIP enrichment is not configured, so country ranking is unavailable.",
              )}
            </p>
          </div>
        )}
      </div>

      {activeCount > 0 && (
        <div className="shrink-0 border-t px-2 py-1.5">
          <Button variant="ghost" size="sm" className="h-7 w-full text-xs" onClick={() => onChange({})}>
            {t("Clear filters")}
          </Button>
        </div>
      )}
    </div>
  );
}

type AssetFacetProps = {
  type: NewAssetType;
  companyId: number | null;
  unassigned?: boolean;
  selection: FacetSelection;
  onChange: (next: FacetSelection) => void;
};

export function AssetFacetSidebar(props: AssetFacetProps) {
  const [collapsed, setCollapsed] = React.useState(false);
  const activeCount = selectionCount(props.selection);

  if (collapsed) {
    return (
      <aside className="hidden w-10 shrink-0 flex-col items-center gap-2 rounded-xl border bg-card py-2 xl:flex">
        <Button
          variant="ghost"
          size="icon"
          className="size-7 text-muted-foreground"
          aria-label={t("Expand panel")}
          onClick={() => setCollapsed(false)}
        >
          <EyeOffIcon className="size-3.5" />
        </Button>
        <span className="font-medium text-[10px] text-muted-foreground uppercase tracking-widest [writing-mode:vertical-rl]">
          {t("Rankings")}
        </span>
        {activeCount > 0 && (
          <Badge variant="secondary" className="h-5 px-1 text-[10px] tabular-nums">
            {activeCount}
          </Badge>
        )}
      </aside>
    );
  }

  return (
    <aside className="hidden w-[264px] shrink-0 flex-col overflow-hidden rounded-xl border bg-card xl:flex">
      <FacetPanel {...props} onCollapse={() => setCollapsed(true)} />
    </aside>
  );
}

type ActiveFacetGroup = {
  key: string;
  label: string;
  icon: LucideIcon;
  values: { value: string; label: string }[];
};

function ActiveFacetChip({
  group,
  onToggle,
  onClear,
}: {
  group: ActiveFacetGroup;
  onToggle: (key: string, value: string) => void;
  onClear: (key: string) => void;
}) {
  const Icon = group.icon;
  const first = group.values[0];
  const remaining = group.values.length - 1;
  const title = group.values.map((item) => item.label).join(" · ");

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          title={title}
          className="group flex h-7 max-w-[18rem] items-center gap-1.5 rounded-full border border-primary/20 bg-primary/[0.06] px-2 text-[11px] text-foreground transition-colors hover:border-primary/35 hover:bg-primary/10 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <Icon className="size-3 shrink-0 text-primary" />
          <span className="shrink-0 font-medium text-muted-foreground">{group.label}</span>
          <span className="truncate">{first?.label}</span>
          {remaining > 0 && (
            <span className="shrink-0 rounded-full bg-primary/10 px-1.5 font-semibold text-[9px] text-primary tabular-nums">
              +{remaining}
            </span>
          )}
          <ChevronDownIcon className="size-3 shrink-0 text-muted-foreground/70 transition-transform group-data-[state=open]:rotate-180" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" sideOffset={6} className="w-72 gap-0 overflow-hidden p-0">
        <div className="flex items-center gap-2 border-b bg-muted/30 px-3 py-2">
          <Icon className="size-3.5 shrink-0 text-primary" />
          <span className="min-w-0 flex-1 truncate font-medium text-xs">{group.label}</span>
          <span className="rounded-full bg-background px-1.5 py-0.5 text-[10px] text-muted-foreground tabular-nums">
            {group.values.length}
          </span>
        </div>
        <div className="max-h-64 space-y-0.5 overflow-y-auto p-1.5">
          {group.values.map((item) => (
            <button
              key={item.value}
              type="button"
              title={item.label}
              onClick={() => onToggle(group.key, item.value)}
              className="group/item flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:bg-muted"
            >
              <span className="flex size-4 shrink-0 items-center justify-center rounded-full bg-primary/10 text-primary">
                <CheckIcon className="size-2.5" />
              </span>
              <span className="min-w-0 flex-1 truncate">{item.label}</span>
              <XIcon className="size-3 shrink-0 text-muted-foreground/0 transition-colors group-hover/item:text-muted-foreground" />
            </button>
          ))}
        </div>
        <div className="border-t p-1.5">
          <Button
            variant="ghost"
            size="sm"
            className="h-7 w-full justify-start px-2 text-muted-foreground text-xs"
            onClick={() => onClear(group.key)}
          >
            <XIcon className="size-3" />
            {t("Clear this filter")}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

export function AssetFacetFilter({ type, companyId, unassigned, selection, onChange }: AssetFacetProps) {
  const [open, setOpen] = React.useState(false);
  const activeGroups = React.useMemo(
    () =>
      GROUP_ORDER.flatMap((key) => {
        const values = selection[key] ?? [];
        if (!values.length) return [];
        return [
          {
            key,
            label: GROUP_SHORT_LABELS[key] ?? key,
            icon: GROUP_META[key]?.icon ?? TagIcon,
            values: values.map((value) => ({ value, label: facetDisplayLabel(key, value) })),
          },
        ];
      }),
    [selection],
  );
  const activeCount = selectionCount(selection);

  const toggle = (key: string, value: string) => {
    const current = selection[key] ?? [];
    const next = current.includes(value) ? current.filter((item) => item !== value) : [...current, value];
    const updated = { ...selection };
    if (next.length) updated[key] = next;
    else delete updated[key];
    onChange(updated);
  };

  const clearGroup = (key: string) => {
    const updated = { ...selection };
    delete updated[key];
    onChange(updated);
  };

  return (
    <>
      <Button
        variant={activeCount ? "secondary" : "outline"}
        size="sm"
        className="h-8 shrink-0 xl:hidden"
        onClick={() => setOpen(true)}
      >
        <SlidersHorizontalIcon className="size-4" />
        {t("Rankings")}
        {activeCount > 0 && (
          <span className="rounded bg-primary/10 px-1.5 text-[10px] text-primary tabular-nums">{activeCount}</span>
        )}
      </Button>

      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent side="right" showCloseButton={false} className="w-[86vw]! max-w-[340px]! gap-0 p-0 sm:w-[340px]!">
          <SheetHeader className="sr-only">
            <SheetTitle>{t("Asset rankings")}</SheetTitle>
            <SheetDescription>{t("Values are scoped to the current tab and company.")}</SheetDescription>
          </SheetHeader>
          <FacetPanel
            type={type}
            companyId={companyId}
            unassigned={unassigned}
            selection={selection}
            onChange={onChange}
            onClose={() => setOpen(false)}
          />
        </SheetContent>
      </Sheet>

      {activeGroups.length > 0 && (
        <>
          <span className="hidden h-5 w-px shrink-0 bg-border/70 sm:block" />
          <span className="hidden shrink-0 items-center gap-1.5 pl-1 font-medium text-[11px] text-muted-foreground sm:flex">
            <SlidersHorizontalIcon className="size-3" />
            {t("Quick filters")}
          </span>
          {activeGroups.map((group) => (
            <ActiveFacetChip key={group.key} group={group} onToggle={toggle} onClear={clearGroup} />
          ))}
          <Button
            variant="ghost"
            size="sm"
            className="h-7 shrink-0 px-2 text-[11px] text-muted-foreground hover:text-foreground"
            onClick={() => onChange({})}
          >
            <XIcon className="size-3" />
            {t("Clear filters")}
          </Button>
        </>
      )}
    </>
  );
}
