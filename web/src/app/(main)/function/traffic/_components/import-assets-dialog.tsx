"use client";

import * as React from "react";

import { Loader2Icon, PackagePlusIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { Company } from "@/lib/types";

const IMPORT_HOST_CAP = 500;

export function ImportTrafficAssetsDialog({
  open,
  onOpenChange,
  hosts,
  defaultCompanyID,
  onImported,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  hosts?: string[];
  defaultCompanyID: number;
  onImported?: () => void;
}) {
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [companyID, setCompanyID] = React.useState(defaultCompanyID ? String(defaultCompanyID) : "");
  const [includeServices, setIncludeServices] = React.useState(true);
  const [includeEndpoints, setIncludeEndpoints] = React.useState(true);
  const [busy, setBusy] = React.useState(false);

  React.useEffect(() => {
    if (!open) return;
    setCompanyID(defaultCompanyID ? String(defaultCompanyID) : "");
  }, [open, defaultCompanyID]);

  React.useEffect(() => {
    if (!open || companies.length > 0) return;
    api
      .companies()
      .then(setCompanies)
      .catch((err) => toast.error(t("Failed to load companies: {error}", { error: (err as Error).message })));
  }, [open, companies.length]);

  const submit = async () => {
    const id = Number(companyID);
    if (!id) {
      toast.error(t("Select a company first."));
      return;
    }
    setBusy(true);
    try {
      const response = await api.trafficImportAssets({
        company_id: id,
        hosts,
        include_services: includeServices,
        include_endpoints: includeEndpoints,
        max_hosts: IMPORT_HOST_CAP,
      });
      const result = response.result;
      toast.success(
        t(
          "Imported {hosts} hosts, {services} services and {endpoints} endpoints ({parameters} parameters, {skipped} skipped)",
          {
            hosts: result.hosts,
            services: result.services,
            endpoints: result.endpoints,
            parameters: result.parameters,
            skipped: result.skipped,
          },
        ),
      );
      if (response.truncated) {
        toast.warning(t("Only the first {count} hosts were imported.", { count: IMPORT_HOST_CAP }));
      }
      onImported?.();
      onOpenChange(false);
    } catch (err) {
      toast.error(t("Failed to import traffic assets: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <PackagePlusIcon className="size-4" />
            {t("Import traffic assets")}
          </DialogTitle>
          <DialogDescription>{t("Create or merge assets from captured hosts and HTTP responses.")}</DialogDescription>
        </DialogHeader>

        <div className="space-y-4 py-2">
          <div className="space-y-2">
            <Label>{t("Target company")}</Label>
            <Select value={companyID || undefined} onValueChange={setCompanyID}>
              <SelectTrigger className="w-full">
                <SelectValue placeholder={t("Select a company")} />
              </SelectTrigger>
              <SelectContent>
                {companies.map((company) => (
                  <SelectItem key={company.id} value={String(company.id)}>
                    <span className="flex w-full items-center justify-between gap-3">
                      <span className="truncate">{company.name}</span>
                      <span className="text-muted-foreground text-xs tabular-nums">
                        {t("{count} assets", { count: company.asset_count })}
                      </span>
                    </span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="rounded-lg border bg-muted/20 px-3 py-2 text-sm">
            {hosts && hosts.length > 0
              ? t("{count} selected hosts will be imported.", { count: hosts.length })
              : t("All captured hosts will be imported (up to {count}).", { count: IMPORT_HOST_CAP })}
          </div>

          <div className="flex items-start gap-2">
            <Checkbox
              id="traffic-import-services"
              checked={includeServices}
              onCheckedChange={(checked) => setIncludeServices(checked === true)}
            />
            <div className="space-y-0.5">
              <Label htmlFor="traffic-import-services">{t("Also import HTTP services")}</Label>
              <p className="text-muted-foreground text-xs">
                {t("Each captured URL becomes a service asset with its status code.")}
              </p>
            </div>
          </div>

          <div className="flex items-start gap-2">
            <Checkbox
              id="traffic-import-endpoints"
              checked={includeEndpoints}
              onCheckedChange={(checked) => setIncludeEndpoints(checked === true)}
            />
            <div className="space-y-0.5">
              <Label htmlFor="traffic-import-endpoints">{t("Import endpoints and parameters")}</Label>
              <p className="text-muted-foreground text-xs">
                {t(
                  "Groups captured URLs into method + templated path endpoints and records query, form and JSON parameter names. Credential-like values are masked.",
                )}
              </p>
            </div>
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={busy || !companyID}>
            {busy ? <Loader2Icon className="size-4 animate-spin" /> : <PackagePlusIcon className="size-4" />}
            {t("Import")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
