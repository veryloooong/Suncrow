"use client";

import * as React from "react";

import {
  AlertTriangleIcon,
  CheckCircle2Icon,
  DatabaseIcon,
  DownloadIcon,
  Globe2Icon,
  RefreshCwIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { GeoIPStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

function formatBytes(bytes: number): string {
  if (!bytes) return "—";
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatDate(value?: string): string {
  if (!value) return t("Never");
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString();
}

// GeoIPCard installs the optional MMDB used by the country/region ranking.
// DB-IP Lite is the default because it needs no account; MaxMind is available
// for operators who already have a license.
export function GeoIPCard() {
  const [status, setStatus] = React.useState<GeoIPStatus | null>(null);
  const [source, setSource] = React.useState<"dbip" | "maxmind">("dbip");
  const [licenseKey, setLicenseKey] = React.useState("");
  const [busy, setBusy] = React.useState("");
  const [error, setError] = React.useState("");

  const refresh = React.useCallback(async () => {
    try {
      const next = await api.geoipStatus();
      setStatus(next);
      setSource(next.source === "maxmind" ? "maxmind" : "dbip");
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  React.useEffect(() => {
    void refresh();
  }, [refresh]);

  const saveSettings = async (patch: { auto_update?: boolean; source?: string; license_key?: string }) => {
    setBusy("settings");
    try {
      const next = await api.setGeoipSettings(patch);
      setStatus(next);
      if (patch.license_key !== undefined) setLicenseKey("");
      toast.success(t("GeoIP settings saved"));
    } catch (err) {
      toast.error(t("Failed to save GeoIP settings: {error}", { error: (err as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const updateNow = async () => {
    setBusy("update");
    try {
      const result = await api.updateGeoip({ source, license_key: licenseKey.trim() || undefined });
      setStatus(result.status);
      setLicenseKey("");
      toast.success(
        result.result.updated
          ? t("GeoIP database updated ({size})", { size: formatBytes(result.result.size_bytes) })
          : t("GeoIP database is already current"),
      );
    } catch (err) {
      toast.error(t("GeoIP update failed: {error}", { error: (err as Error).message }));
      await refresh();
    } finally {
      setBusy("");
    }
  };

  const reload = async () => {
    setBusy("reload");
    try {
      const result = await api.reloadGeoip();
      setStatus(result.status);
      toast.success(t("GeoIP reloaded; refreshed {count} assets", { count: result.refreshed }));
    } catch (err) {
      toast.error(t("GeoIP reload failed: {error}", { error: (err as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const coverage =
    status && status.assets_total > 0 ? Math.round((status.assets_with_country / status.assets_total) * 100) : 0;

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Globe2Icon className="size-4" />
          {t("GeoIP country data")}
          {status?.configured ? (
            <Badge variant="secondary" className="gap-1 font-normal">
              <CheckCircle2Icon className="size-3" /> {t("Active")}
            </Badge>
          ) : (
            <Badge variant="outline" className="font-normal text-muted-foreground">
              {t("Not installed")}
            </Badge>
          )}
        </CardTitle>
        <CardDescription>
          {t(
            "Resolves asset IPs to ISO country codes for the country/region ranking. DB-IP Lite is keyless and uses CC BY 4.0; MaxMind GeoLite2 requires a license key.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {error && (
          <p className="flex items-center gap-2 rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            <AlertTriangleIcon className="size-4" /> {error}
          </p>
        )}
        {status?.env_override && (
          <p className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-600">
            {t("SUNCROW_GEOIP_DB is set, so the managed updater is read-only. Replace that file, then use Reload.")}
          </p>
        )}
        {status?.last_error && (
          <p className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-600">
            {t("Last update failed: {error}", { error: status.last_error })}
          </p>
        )}

        <div className="grid grid-cols-2 gap-2 text-xs">
          <div className="rounded-md border bg-muted/20 px-2.5 py-2">
            <div className="text-muted-foreground">{t("Database")}</div>
            <div className="mt-0.5 truncate font-medium">{status?.edition || t("None")}</div>
          </div>
          <div className="rounded-md border bg-muted/20 px-2.5 py-2">
            <div className="text-muted-foreground">{t("Size")}</div>
            <div className="mt-0.5 font-medium tabular-nums">{formatBytes(status?.size_bytes ?? 0)}</div>
          </div>
          <div className="rounded-md border bg-muted/20 px-2.5 py-2">
            <div className="text-muted-foreground">{t("Updated")}</div>
            <div className="mt-0.5 truncate font-medium">{formatDate(status?.updated_at)}</div>
          </div>
          <div className="rounded-md border bg-muted/20 px-2.5 py-2">
            <div className="text-muted-foreground">{t("Country coverage")}</div>
            <div className="mt-0.5 font-medium tabular-nums">
              {coverage}%{" "}
              <span className="font-normal text-muted-foreground">
                ({status?.assets_with_country ?? 0}/{status?.assets_total ?? 0})
              </span>
            </div>
          </div>
        </div>

        <div className="grid gap-2 sm:grid-cols-[1fr_auto] sm:items-end">
          <div className="grid gap-1.5">
            <Label htmlFor="geoip-source" className="text-xs font-normal text-muted-foreground">
              {t("Source")}
            </Label>
            <Select
              value={source}
              onValueChange={(value) => {
                const next = value === "maxmind" ? "maxmind" : "dbip";
                setSource(next);
                void saveSettings({ source: next });
              }}
              disabled={!!busy}
            >
              <SelectTrigger id="geoip-source" className="h-9 bg-background">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="dbip">{t("DB-IP Lite · keyless (recommended)")}</SelectItem>
                <SelectItem value="maxmind">{t("MaxMind GeoLite2")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center gap-2 self-center pt-4 sm:pt-0">
            <Switch
              id="geoip-auto-update"
              checked={status?.auto_update ?? true}
              disabled={!status || !!busy}
              onCheckedChange={(checked) => void saveSettings({ auto_update: checked })}
            />
            <Label htmlFor="geoip-auto-update" className="text-xs font-normal text-muted-foreground">
              {t("Weekly auto-update")}
            </Label>
          </div>
        </div>

        {source === "maxmind" && !status?.env_override && (
          <div className="grid gap-1.5">
            <Label htmlFor="geoip-license" className="text-xs font-normal text-muted-foreground">
              {t("MaxMind license key")}{" "}
              {status?.license_key_set && <span className="text-emerald-600">· {t("stored")}</span>}
            </Label>
            <Input
              id="geoip-license"
              type="password"
              value={licenseKey}
              onChange={(event) => setLicenseKey(event.target.value)}
              placeholder={status?.license_key_set ? t("Leave empty to keep the stored key") : t("Paste license key")}
              className="h-9"
              disabled={!!busy}
            />
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" onClick={() => void updateNow()} disabled={!!busy || status?.env_override}>
            {busy === "update" ? (
              <DownloadIcon className="size-4 animate-pulse" />
            ) : (
              <DownloadIcon className="size-4" />
            )}
            {busy === "update" ? t("Downloading…") : t("Download update")}
          </Button>
          <Button variant="outline" size="sm" onClick={() => void reload()} disabled={!!busy || !status?.configured}>
            <RefreshCwIcon className={cn("size-4", busy === "reload" && "animate-spin")} />
            {t("Reload")}
          </Button>
          <span className="ml-auto flex items-center gap-1 text-[11px] text-muted-foreground">
            <DatabaseIcon className="size-3" />
            {t("Checked {date}", { date: formatDate(status?.last_checked_at) })}
          </span>
        </div>
      </CardContent>
    </Card>
  );
}
