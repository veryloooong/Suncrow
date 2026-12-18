"use client";

import * as React from "react";

import { PlusIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { t } from "@/i18n";
import { apiFetch } from "@/lib/api-fetch";

type AppNetworkTarget = {
  id: number;
  app_asset_id: number;
  target_type: "root_domain" | "subdomain" | "ip" | "cidr" | "url";
  value: string;
  source?: string;
  source_ref?: string;
};

const TARGET_TYPES: AppNetworkTarget["target_type"][] = ["root_domain", "subdomain", "ip", "cidr", "url"];

const TYPE_LABEL = {
  root_domain: "Root domain",
  subdomain: "Subdomain",
  ip: "IP",
  cidr: "CIDR",
  url: "URL",
} as const satisfies Record<AppNetworkTarget["target_type"], string>;

export function AppNetworkTargetsCard({ appId }: { appId: number }) {
  const [targets, setTargets] = React.useState<AppNetworkTarget[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [busy, setBusy] = React.useState(false);
  const [targetType, setTargetType] = React.useState<AppNetworkTarget["target_type"]>("root_domain");
  const [value, setValue] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      const res = await apiFetch(`/assets/${appId}/app-targets`);
      if (!res.ok) throw new Error(`${res.status} ${res.statusText}`);
      const payload = (await res.json()) as { targets?: AppNetworkTarget[] };
      setTargets(payload.targets ?? []);
    } catch (err) {
      toast.error(t("Failed to load: {error}", { error: (err as Error).message }));
    } finally {
      setLoading(false);
    }
  }, [appId]);

  React.useEffect(() => {
    setLoading(true);
    setTargets([]);
    void load();
  }, [load]);

  const add = async () => {
    const trimmed = value.trim();
    if (!trimmed) return;
    setBusy(true);
    try {
      const res = await apiFetch(`/assets/${appId}/app-targets`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          targets: [{ target_type: targetType, value: trimmed, source: "manual" }],
        }),
      });
      if (!res.ok) {
        const payload = (await res.json().catch(() => ({}))) as { error?: string };
        throw new Error(payload.error || `${res.status} ${res.statusText}`);
      }
      setValue("");
      await load();
    } catch (err) {
      toast.error(t("Failed to add: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  const remove = async (target: AppNetworkTarget) => {
    setBusy(true);
    try {
      const res = await apiFetch(`/assets/${appId}/app-targets/${target.id}`, { method: "DELETE" });
      if (!res.ok) throw new Error(`${res.status} ${res.statusText}`);
      setTargets((current) => current.filter((item) => item.id !== target.id));
    } catch (err) {
      toast.error(t("Failed to remove: {error}", { error: (err as Error).message }));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section>
      <div className="mb-2 flex items-center gap-2">
        <h3 className="font-medium text-muted-foreground text-xs uppercase tracking-wide">
          {t("Network")} {t("Targets")}
        </h3>
        <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
          {targets.length}
        </Badge>
      </div>
      <div className="mb-2 flex items-center gap-1.5">
        <NativeSelect
          value={targetType}
          onChange={(event) => setTargetType(event.target.value as AppNetworkTarget["target_type"])}
          className="w-32 shrink-0"
          disabled={busy}
        >
          {TARGET_TYPES.map((type) => (
            <NativeSelectOption key={type} value={type}>
              {t(TYPE_LABEL[type])}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <Input
          value={value}
          onChange={(event) => setValue(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter") void add();
          }}
          placeholder="example.com / 203.0.113.10"
          className="h-8 min-w-0 flex-1 font-mono text-xs"
          disabled={busy}
        />
        <Button size="sm" className="h-8 shrink-0" onClick={() => void add()} disabled={busy || !value.trim()}>
          <PlusIcon className="size-3.5" />
          {t("Add")}
        </Button>
      </div>
      {loading ? (
        <p className="text-[11px] text-muted-foreground">{t("Loading…")}</p>
      ) : targets.length === 0 ? (
        <div className="rounded-lg border border-dashed px-3 py-4 text-center text-[11px] text-muted-foreground">
          {t("No data")}
        </div>
      ) : (
        <div className="space-y-1.5">
          {targets.map((target) => (
            <div key={target.id} className="flex items-center gap-2 rounded-lg border bg-muted/15 px-2.5 py-1.5">
              <Badge variant="outline" className="shrink-0 font-normal text-[10px]">
                {t(TYPE_LABEL[target.target_type])}
              </Badge>
              <span className="min-w-0 flex-1 truncate font-mono text-[11px]" title={target.value}>
                {target.value}
              </span>
              {target.source ? (
                <span className="shrink-0 text-[10px] text-muted-foreground">{target.source}</span>
              ) : null}
              <Button
                variant="ghost"
                size="icon"
                className="size-6 shrink-0 text-muted-foreground hover:text-destructive"
                aria-label={t("Remove")}
                disabled={busy}
                onClick={() => void remove(target)}
              >
                <Trash2Icon className="size-3.5" />
              </Button>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
