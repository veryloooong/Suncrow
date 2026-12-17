"use client";

import * as React from "react";

import { toast } from "sonner";

import { Button } from "@/components/ui/button";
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
import { Switch } from "@/components/ui/switch";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { C2Listener, C2Payload, C2PayloadInput, C2Provider } from "@/lib/types";

const OPERATING_SYSTEMS = ["windows", "linux", "darwin", "freebsd", "openbsd"] as const;
const ARCHITECTURES = ["amd64", "arm64", "386", "arm"] as const;
const FORMATS = ["executable", "shared_lib", "shellcode", "service"] as const;
const PAYLOAD_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;

type FormState = {
  providerId: string;
  listenerId: string;
  name: string;
  os: string;
  arch: string;
  format: string;
  isBeacon: boolean;
  beaconInterval: string;
  beaconJitter: string;
  c2Url: string;
  wgNPort: string;
  wgKeyPort: string;
  wgPeerTunIP: string;
};

function initialForm(providers: C2Provider[], defaultProviderID: number | null): FormState {
  const preferred =
    providers.find((item) => item.id === defaultProviderID) || providers.find((item) => item.status === "healthy");
  return {
    providerId: preferred ? String(preferred.id) : "",
    listenerId: "none",
    name: "",
    os: "windows",
    arch: "amd64",
    format: "executable",
    isBeacon: true,
    beaconInterval: "60",
    beaconJitter: "10",
    c2Url: "",
    wgNPort: "8888",
    wgKeyPort: "1337",
    wgPeerTunIP: "",
  };
}

function optionalInt(raw: string, max = Number.MAX_SAFE_INTEGER): number | undefined {
  const value = raw.trim();
  if (!value) return undefined;
  const parsed = Number(value);
  return Number.isSafeInteger(parsed) && parsed > 0 && parsed <= max ? parsed : undefined;
}

function portOrDefault(raw: string, fallback: number): number | undefined {
  const value = raw.trim();
  if (!value) return fallback;
  return optionalInt(value, 65535);
}

export function C2PayloadDialog({
  open,
  onOpenChange,
  providers,
  listeners,
  defaultProviderID,
  onGenerated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  providers: C2Provider[];
  listeners: C2Listener[];
  defaultProviderID: number | null;
  onGenerated: (payload: C2Payload) => void;
}) {
  const healthyProviders = React.useMemo(
    () => providers.filter((provider) => provider.status === "healthy"),
    [providers],
  );
  const [form, setForm] = React.useState<FormState>(() => initialForm(healthyProviders, defaultProviderID));
  const [saving, setSaving] = React.useState(false);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    if (open) {
      setForm(initialForm(healthyProviders, defaultProviderID));
      setError("");
    }
  }, [open, healthyProviders, defaultProviderID]);

  const availableListeners = React.useMemo(
    () =>
      listeners.filter((listener) => String(listener.provider_id) === form.providerId && listener.status === "online"),
    [listeners, form.providerId],
  );
  const selectedListener = availableListeners.find((listener) => String(listener.id) === form.listenerId);
  const wgSelected =
    selectedListener?.protocol.toLowerCase() === "wg" || form.c2Url.trim().toLowerCase().startsWith("wg://");

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((prev) => ({ ...prev, [key]: value }));
  };

  const changeProvider = (providerId: string) => {
    setForm((prev) => ({ ...prev, providerId, listenerId: "none" }));
  };

  const submit = async () => {
    setError("");
    const providerID = Number(form.providerId);
    if (!Number.isSafeInteger(providerID) || providerID <= 0) {
      setError(t("Select a healthy C2 server."));
      return;
    }
    const name = form.name.trim();
    if (!PAYLOAD_NAME_RE.test(name)) {
      setError(t("Payload name must use letters, digits, underscore or hyphen and start with a letter or digit."));
      return;
    }
    const listenerID = form.listenerId !== "none" ? Number(form.listenerId) : 0;
    if (!listenerID && !form.c2Url.trim()) {
      setError(t("Select a listener or enter a C2 URL."));
      return;
    }
    let interval: number | undefined;
    let jitter: number | undefined;
    if (form.isBeacon) {
      interval = optionalInt(form.beaconInterval);
      if (!interval || interval > 86400) {
        setError(t("Beacon interval must be between 1 and 86400 seconds."));
        return;
      }
      const parsedJitter = Number(form.beaconJitter);
      if (!Number.isSafeInteger(parsedJitter) || parsedJitter < 0 || parsedJitter > 100) {
        setError(t("Beacon jitter must be between 0 and 100 percent."));
        return;
      }
      jitter = parsedJitter;
    }
    const wgNPort = wgSelected ? portOrDefault(form.wgNPort, 8888) : undefined;
    const wgKeyPort = wgSelected ? portOrDefault(form.wgKeyPort, 1337) : undefined;
    if (wgSelected && (!wgNPort || !wgKeyPort || wgNPort === wgKeyPort)) {
      setError(t("WG ports must be distinct values between 1 and 65535."));
      return;
    }
    const input: C2PayloadInput = {
      listener_id: listenerID || undefined,
      name,
      os: form.os,
      arch: form.arch,
      format: form.format,
      is_beacon: form.isBeacon,
      beacon_interval_seconds: interval,
      beacon_jitter_percent: jitter,
      c2_url: form.c2Url.trim() || undefined,
      wg_n_port: wgNPort,
      wg_key_port: wgKeyPort,
      wg_peer_tun_ip: wgSelected ? form.wgPeerTunIP.trim() || undefined : undefined,
    };
    setSaving(true);
    try {
      const payload = await api.generateC2Payload(providerID, input);
      toast.success(t("Payload generated."));
      onGenerated(payload);
      onOpenChange(false);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t("Generate payload")}</DialogTitle>
          <DialogDescription>
            {t(
              "Generate a Sliver implant build. Compilation can take several minutes; the binary is stored on the Suncrow server.",
            )}
          </DialogDescription>
        </DialogHeader>
        {healthyProviders.length === 0 ? (
          <p className="rounded-md border border-amber-500/30 bg-amber-500/10 p-2 text-amber-700 text-sm dark:text-amber-300">
            {t("No healthy C2 server is available. Run Test and Sync first.")}
          </p>
        ) : (
          <div className="grid gap-3">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>{t("C2 server")}</Label>
                <Select value={form.providerId} onValueChange={changeProvider}>
                  <SelectTrigger>
                    <SelectValue placeholder={t("Select a C2 server")} />
                  </SelectTrigger>
                  <SelectContent>
                    {healthyProviders.map((provider) => (
                      <SelectItem key={provider.id} value={String(provider.id)}>
                        {provider.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("Listener")}</Label>
                <Select value={form.listenerId} onValueChange={(value) => set("listenerId", value)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="none">{t("No listener (use explicit C2 URL)")}</SelectItem>
                    {availableListeners.map((listener) => (
                      <SelectItem key={listener.id} value={String(listener.id)}>
                        {listener.label || listener.name || `#${listener.id}`} · {listener.protocol.toUpperCase()}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>{t("Name")}</Label>
                <Input
                  value={form.name}
                  onChange={(e) => set("name", e.target.value)}
                  placeholder="edge-beacon-01"
                  className="font-mono text-xs"
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("C2 URL")}</Label>
                <Input
                  value={form.c2Url}
                  onChange={(e) => set("c2Url", e.target.value)}
                  placeholder={selectedListener ? t("Derived from listener when empty") : "https://c2.example.com"}
                  className="font-mono text-xs"
                />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="grid gap-1.5">
                <Label>{t("OS")}</Label>
                <Select value={form.os} onValueChange={(value) => set("os", value)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {OPERATING_SYSTEMS.map((os) => (
                      <SelectItem key={os} value={os}>
                        {os}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("Arch")}</Label>
                <Select value={form.arch} onValueChange={(value) => set("arch", value)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {ARCHITECTURES.map((arch) => (
                      <SelectItem key={arch} value={arch}>
                        {arch}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("Format")}</Label>
                <Select value={form.format} onValueChange={(value) => set("format", value)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {FORMATS.map((format) => (
                      <SelectItem key={format} value={format}>
                        {format}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <div className="flex items-center justify-between gap-3 rounded-md border p-3">
              <div>
                <Label>{t("Beacon mode")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t("Beacon implants check in on a schedule; interactive sessions keep a live connection.")}
                </p>
              </div>
              <Switch checked={form.isBeacon} onCheckedChange={(checked) => set("isBeacon", checked)} />
            </div>
            {form.isBeacon && (
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label>{t("Beacon interval (s)")}</Label>
                  <Input
                    value={form.beaconInterval}
                    onChange={(e) => set("beaconInterval", e.target.value)}
                    inputMode="numeric"
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("Jitter (%)")}</Label>
                  <Input
                    value={form.beaconJitter}
                    onChange={(e) => set("beaconJitter", e.target.value)}
                    inputMode="numeric"
                  />
                </div>
              </div>
            )}
            {wgSelected && (
              <div className="grid gap-3 rounded-md border p-3 sm:grid-cols-3">
                <div className="grid gap-1.5">
                  <Label>{t("WG TCP port")}</Label>
                  <Input value={form.wgNPort} onChange={(e) => set("wgNPort", e.target.value)} inputMode="numeric" />
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("WG key exchange port")}</Label>
                  <Input
                    value={form.wgKeyPort}
                    onChange={(e) => set("wgKeyPort", e.target.value)}
                    inputMode="numeric"
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label>{t("WG peer tunnel IP")}</Label>
                  <Input
                    value={form.wgPeerTunIP}
                    onChange={(e) => set("wgPeerTunIP", e.target.value)}
                    placeholder={t("Auto-assigned")}
                    className="font-mono text-xs"
                  />
                </div>
                <p className="text-muted-foreground text-xs sm:col-span-3">
                  {t(
                    "Leave the peer tunnel IP empty so Sliver assigns a unique address; 100.64.0.1 is reserved for the server.",
                  )}
                </p>
              </div>
            )}
          </div>
        )}
        {error && (
          <p className="rounded-md border border-red-500/30 bg-red-500/10 p-2 text-red-600 text-sm dark:text-red-400">
            {error}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={saving || healthyProviders.length === 0}>
            {saving ? t("Generating…") : t("Generate payload")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
