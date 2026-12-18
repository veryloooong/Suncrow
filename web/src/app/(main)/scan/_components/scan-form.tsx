"use client";

import * as React from "react";

import { CpuIcon, Globe2Icon, NetworkIcon, ServerIcon, WorkflowIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { AssetPlaneNetworkScope, Company, ScanProfile } from "@/lib/types";
import { cn } from "@/lib/utils";

import { scopeFromLines } from "./scan-shared";

type Placement = "local_only" | "local_first" | "auto";

const PLACEMENTS = [
  {
    value: "local_only",
    label: "Local node only",
    description: "Runs only on this machine's built-in node.",
    icon: ServerIcon,
  },
  {
    value: "local_first",
    label: "Local first",
    description: "Prefers this machine; other online nodes can take over when it is busy.",
    icon: CpuIcon,
  },
  {
    value: "auto",
    label: "Any online node",
    description: "Lets the scheduler pick any online node.",
    icon: NetworkIcon,
  },
] as const satisfies readonly {
  value: Placement;
  label: string;
  description: string;
  icon: typeof ServerIcon;
}[];

export function ScanFormSection({
  icon: Icon,
  title,
  hint,
  children,
  className,
}: {
  icon: typeof ServerIcon;
  title: string;
  hint?: string;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section className={cn("rounded-xl border border-border/70 bg-muted/20 p-3.5", className)}>
      <div className="mb-3 flex items-start gap-2.5">
        <span className="mt-0.5 grid size-6 shrink-0 place-items-center rounded-md bg-primary/10 text-primary">
          <Icon className="size-3.5" />
        </span>
        <div className="min-w-0">
          <h3 className="text-[13px] font-medium leading-none">{title}</h3>
          {hint ? <p className="mt-1 text-[11px] leading-relaxed text-muted-foreground">{hint}</p> : null}
        </div>
      </div>
      <div className="grid gap-3">{children}</div>
    </section>
  );
}

export function TargetScopeField({
  id,
  value,
  onValueChange,
  className,
}: {
  id: string;
  value: string;
  onValueChange: (value: string) => void;
  className?: string;
}) {
  const count = React.useMemo(
    () => Object.values(scopeFromLines(value)).reduce((total, entries) => total + entries.length, 0),
    [value],
  );

  return (
    <div className={cn("grid gap-2", className)}>
      <div className="flex min-h-4 items-center justify-between gap-2">
        <Label htmlFor={id}>{t("Targets (one per line)")}</Label>
        {count > 0 ? (
          <span className="rounded-full border border-border/70 bg-background/60 px-2 py-0.5 text-[10px] font-medium tabular-nums text-muted-foreground">
            {t("{count} targets", { count })}
          </span>
        ) : null}
      </div>
      <Textarea
        id={id}
        value={value}
        onChange={(event) => onValueChange(event.target.value)}
        spellCheck={false}
        placeholder={"example.com\n*.example.com\n198.51.100.10\nhttps://app.example.com/"}
        className="h-32 max-h-32 min-h-32 resize-none rounded-lg border-input bg-background/70 font-mono text-xs leading-5 shadow-none [field-sizing:fixed]"
      />
      <p className="text-[11px] leading-relaxed text-muted-foreground">
        {t("Domains, IPs or URLs. Lines starting with # are ignored.")}
      </p>
    </div>
  );
}

// CompanyAssetScopeField lets a job/schedule reuse the company's current asset
// inventory instead of retyping every domain. ICP narrowing is resolved on the
// server inside the same authorization check as manual targets.
export function CompanyAssetScopeField({
  idPrefix,
  companyId,
  onCompanyChange,
  useAssets,
  onUseAssetsChange,
  icps,
  onICPsChange,
}: {
  idPrefix: string;
  companyId: string;
  onCompanyChange: (value: string) => void;
  useAssets: boolean;
  onUseAssetsChange: (value: boolean) => void;
  icps: string;
  onICPsChange: (value: string) => void;
}) {
  const [companies, setCompanies] = React.useState<Company[]>([]);
  React.useEffect(() => {
    api
      .companies()
      .then(setCompanies)
      .catch(() => setCompanies([]));
  }, []);
  const enabled = companyId !== "" && companyId !== "0";
  return (
    <div className="grid gap-3 rounded-lg border border-border/70 bg-muted/20 p-3 sm:grid-cols-2">
      <div className="grid gap-2">
        <Label htmlFor={`${idPrefix}-company`}>{t("Company")}</Label>
        <Select value={companyId} onValueChange={onCompanyChange}>
          <SelectTrigger id={`${idPrefix}-company`} className="h-9 w-full rounded-lg bg-background/70">
            <SelectValue placeholder={t("None")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="0">{t("None")}</SelectItem>
            {companies.map((company) => (
              <SelectItem key={company.id} value={String(company.id)}>
                {company.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="grid gap-2">
        <Label htmlFor={`${idPrefix}-icps`}>{t("ICP")}</Label>
        <Textarea
          id={`${idPrefix}-icps`}
          value={icps}
          onChange={(event) => onICPsChange(event.target.value)}
          disabled={!enabled}
          placeholder="京ICP备12345678号"
          className="h-[72px] min-h-[72px] resize-none rounded-lg bg-background/70 font-mono text-xs"
        />
      </div>
      <label htmlFor={`${idPrefix}-use-assets`} className="flex items-center gap-2 text-sm sm:col-span-2">
        <Checkbox
          id={`${idPrefix}-use-assets`}
          checked={useAssets}
          disabled={!enabled}
          onCheckedChange={(value) => onUseAssetsChange(value === true)}
        />
        {t("All assets")}
      </label>
    </div>
  );
}

export function ScanResourcePlaneField({
  idPrefix,
  assetPlane,
  onAssetPlaneChange,
  companyId,
  networkScopeId,
  onNetworkScopeChange,
}: {
  idPrefix: string;
  assetPlane: "external" | "intranet";
  onAssetPlaneChange: (value: "external" | "intranet") => void;
  companyId: string;
  networkScopeId: string;
  onNetworkScopeChange: (value: string) => void;
}) {
  const [scopes, setScopes] = React.useState<AssetPlaneNetworkScope[]>([]);
  const [loading, setLoading] = React.useState(false);
  const ownerScope = companyId !== "" && companyId !== "0" ? `company:${companyId}` : "unassigned";
  const intranet = assetPlane === "intranet";

  React.useEffect(() => {
    if (!intranet) return;
    let cancelled = false;
    setLoading(true);
    api
      .assetPlaneNetworkScopes("intranet", ownerScope)
      .then((res) => {
        if (!cancelled) setScopes((res.items ?? []).filter((scope) => scope.status !== "archived"));
      })
      .catch(() => {
        if (!cancelled) setScopes([]);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [intranet, ownerScope]);

  const selectedScope = scopes.find((scope) => String(scope.id) === networkScopeId);
  const value = networkScopeId || "auto";

  return (
    <div className="grid gap-3 rounded-lg border border-border/70 bg-muted/20 p-3">
      <div className="grid gap-2">
        <span className="font-medium text-sm leading-none">{t("Resource plane")}</span>
        <fieldset className="m-0 grid grid-cols-2 gap-2 p-0">
          <legend className="sr-only">{t("Resource plane")}</legend>
          <button
            type="button"
            aria-pressed={!intranet}
            onClick={() => onAssetPlaneChange("external")}
            className={cn(
              "flex h-10 items-center gap-2 rounded-lg border px-3 text-left text-xs transition-colors",
              !intranet
                ? "border-sky-500/40 bg-sky-500/10 text-sky-700 shadow-xs dark:text-sky-300"
                : "border-border/70 bg-background/60 text-muted-foreground hover:text-foreground",
            )}
          >
            <Globe2Icon className="size-3.5 shrink-0" />
            <span className="min-w-0">
              <span className="block truncate font-medium">{t("External")}</span>
              <span className="block truncate text-[10px] opacity-75">{t("Public exposure")}</span>
            </span>
          </button>
          <button
            type="button"
            aria-pressed={intranet}
            onClick={() => onAssetPlaneChange("intranet")}
            className={cn(
              "flex h-10 items-center gap-2 rounded-lg border px-3 text-left text-xs transition-colors",
              intranet
                ? "border-violet-500/40 bg-violet-500/10 text-violet-700 shadow-xs dark:text-violet-300"
                : "border-border/70 bg-background/60 text-muted-foreground hover:text-foreground",
            )}
          >
            <NetworkIcon className="size-3.5 shrink-0" />
            <span className="min-w-0">
              <span className="block truncate font-medium">{t("Intranet")}</span>
              <span className="block truncate text-[10px] opacity-75">{t("Private network")}</span>
            </span>
          </button>
        </fieldset>
      </div>

      {intranet && (
        <div className="grid gap-1.5">
          <Label htmlFor={`${idPrefix}-network-scope`}>{t("Network scope")}</Label>
          <Select value={value} onValueChange={(next) => onNetworkScopeChange(next === "auto" ? "" : next)}>
            <SelectTrigger id={`${idPrefix}-network-scope`} className="h-9 w-full rounded-lg bg-background/70">
              <SelectValue placeholder={t("Automatic provisional scope")} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="auto">{t("Automatic provisional scope")}</SelectItem>
              {scopes.map((scope) => (
                <SelectItem key={scope.id} value={String(scope.id)}>
                  {scope.name} · {scope.cidrs.join(", ")}
                </SelectItem>
              ))}
              {networkScopeId && !loading && !selectedScope ? (
                <SelectItem value={networkScopeId}>#{networkScopeId}</SelectItem>
              ) : null}
            </SelectContent>
          </Select>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            {selectedScope
              ? selectedScope.provisional
                ? t("This provisional scope should be confirmed in the intranet asset plane.")
                : t("Intranet results are attributed to this network scope.")
              : t("When left automatic, the server creates or reuses a provisional scope for this target set.")}
          </p>
        </div>
      )}
    </div>
  );
}

export function WorkflowSelect({
  value,
  onValueChange,
  templates,
  placeholder,
}: {
  value: string;
  onValueChange: (value: string) => void;
  templates: ScanProfile[];
  placeholder?: string;
}) {
  const selected = templates.find((profile) => String(profile.id) === value);

  return (
    <div className="grid min-w-0 gap-1.5">
      <Select value={value} onValueChange={onValueChange}>
        <SelectTrigger
          size="lg"
          className="relative w-full min-w-0 justify-between gap-2 rounded-lg border-input bg-background/70 px-3 text-left shadow-none"
        >
          {selected ? (
            <span className="flex min-w-0 flex-1 items-center gap-1.5">
              <WorkflowIcon className="size-3.5 shrink-0 text-primary" />
              <span className="truncate text-[13px] font-medium">{selected.name}</span>
              <Badge variant="secondary" className="shrink-0 px-1.5 py-0 text-[10px] font-normal">
                v{selected.version}
              </Badge>
            </span>
          ) : (
            <span className="truncate text-sm text-muted-foreground">{placeholder ?? t("Built-in web baseline")}</span>
          )}
          <span className="sr-only" aria-hidden="true">
            <SelectValue />
          </span>
        </SelectTrigger>
        <SelectContent>
          {templates.length === 0 ? (
            <div className="px-2 py-1.5 text-xs text-muted-foreground">{t("No workflows yet")}</div>
          ) : (
            templates.map((profile) => (
              <SelectItem
                key={profile.id}
                value={String(profile.id)}
                textValue={`${profile.name} v${profile.version}`}
                className="items-start py-2 pr-8"
              >
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-[13px] font-medium">{profile.name}</span>
                    <Badge variant="secondary" className="shrink-0 px-1.5 py-0 text-[10px] font-normal">
                      v{profile.version}
                    </Badge>
                  </span>
                  {profile.description ? (
                    <span className="line-clamp-2 text-[11px] font-normal leading-relaxed text-muted-foreground">
                      {profile.description}
                    </span>
                  ) : null}
                </span>
              </SelectItem>
            ))
          )}
        </SelectContent>
      </Select>
      <p className="line-clamp-1 min-h-4 text-[11px] text-muted-foreground">
        {selected?.description || t("Versioned Stage/Step scan definition.")}
      </p>
    </div>
  );
}

export function ScanPlacementSelect({
  value,
  onValueChange,
  showDescription = true,
}: {
  value: string;
  onValueChange: (value: string) => void;
  showDescription?: boolean;
}) {
  const selected = PLACEMENTS.find((placement) => placement.value === value) ?? PLACEMENTS[0];
  const SelectedIcon = selected.icon;

  return (
    <div className="grid min-w-0 gap-1.5">
      <Select value={value} onValueChange={onValueChange}>
        <SelectTrigger
          size="lg"
          className="relative w-full min-w-0 justify-between gap-2 rounded-lg border-input bg-background/70 px-3 text-left shadow-none"
        >
          <span className="flex min-w-0 items-center gap-2">
            <SelectedIcon className="size-3.5 shrink-0 text-primary" />
            <span className="truncate text-[13px] font-medium">{t(selected.label)}</span>
          </span>
          <span className="sr-only" aria-hidden="true">
            <SelectValue />
          </span>
        </SelectTrigger>
        <SelectContent>
          {PLACEMENTS.map((placement) => {
            const Icon = placement.icon;
            return (
              <SelectItem
                key={placement.value}
                value={placement.value}
                textValue={t(placement.label)}
                className="items-start gap-2.5 py-2 pr-8"
              >
                <span className="mt-0.5 grid size-6 shrink-0 place-items-center rounded-md bg-primary/10 text-primary">
                  <Icon className="size-3.5" />
                </span>
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className="text-[13px] font-medium">{t(placement.label)}</span>
                  <span className="line-clamp-2 text-[11px] font-normal leading-relaxed text-muted-foreground">
                    {t(placement.description)}
                  </span>
                </span>
              </SelectItem>
            );
          })}
        </SelectContent>
      </Select>
      {showDescription ? (
        <p className="line-clamp-1 min-h-4 text-[11px] text-muted-foreground">{t(selected.description)}</p>
      ) : null}
    </div>
  );
}

export function scanPlacementDescription(value: string) {
  return (PLACEMENTS.find((placement) => placement.value === value) ?? PLACEMENTS[0]).description;
}
