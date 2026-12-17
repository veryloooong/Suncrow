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
import type { C2Listener, C2ListenerInput, C2Provider } from "@/lib/types";

const PROTOCOLS = ["mtls", "http", "https", "dns", "wg"] as const;
type Protocol = (typeof PROTOCOLS)[number];

const DEFAULT_PORTS: Record<Protocol, string> = {
  mtls: "4444",
  http: "80",
  https: "443",
  dns: "53",
  wg: "53",
};

type FormState = {
  providerId: string;
  protocol: Protocol;
  label: string;
  host: string;
  port: string;
  domain: string;
  domains: string;
  acme: boolean;
  disableOtp: boolean;
  longPollTimeout: string;
  longPollJitter: string;
  wgNPort: string;
  wgKeyPort: string;
};

function initialForm(providers: C2Provider[], defaultProviderID: number | null): FormState {
  const preferred =
    providers.find((item) => item.id === defaultProviderID) || providers.find((item) => item.status === "healthy");
  return {
    providerId: preferred ? String(preferred.id) : "",
    protocol: "mtls",
    label: "",
    host: "",
    port: "",
    domain: "",
    domains: "",
    acme: false,
    disableOtp: false,
    longPollTimeout: "",
    longPollJitter: "",
    wgNPort: "8888",
    wgKeyPort: "1337",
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

export function C2ListenerDialog({
  open,
  onOpenChange,
  providers,
  defaultProviderID,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  providers: C2Provider[];
  defaultProviderID: number | null;
  onCreated: (listener: C2Listener) => void;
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

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((prev) => ({ ...prev, [key]: value }));
  };

  const changeProtocol = (protocol: Protocol) => {
    setForm((prev) => ({
      ...prev,
      protocol,
      port: "",
      acme: false,
      disableOtp: false,
      longPollTimeout: "",
      longPollJitter: "",
      wgNPort: protocol === "wg" ? prev.wgNPort || "8888" : prev.wgNPort,
      wgKeyPort: protocol === "wg" ? prev.wgKeyPort || "1337" : prev.wgKeyPort,
    }));
  };

  const submit = async () => {
    setError("");
    const providerID = Number(form.providerId);
    if (!Number.isSafeInteger(providerID) || providerID <= 0) {
      setError(t("Select a healthy C2 server."));
      return;
    }
    const port = optionalInt(form.port, 65535);
    if (form.port.trim() && !port) {
      setError(t("Port must be between 1 and 65535."));
      return;
    }
    const domains = form.domains
      .split(/[\s,]+/)
      .map((item) => item.trim())
      .filter(Boolean);
    if (form.protocol === "dns" && domains.length === 0) {
      setError(t("DNS listeners require at least one domain."));
      return;
    }
    if (form.protocol === "https" && form.acme && !form.domain.trim()) {
      setError(t("ACME requires an HTTPS domain."));
      return;
    }
    const longPollTimeout = optionalInt(form.longPollTimeout);
    const longPollJitter = optionalInt(form.longPollJitter);
    const wgNPort = form.protocol === "wg" ? portOrDefault(form.wgNPort, 8888) : undefined;
    const wgKeyPort = form.protocol === "wg" ? portOrDefault(form.wgKeyPort, 1337) : undefined;
    if (form.protocol === "wg" && (!wgNPort || !wgKeyPort || wgNPort === wgKeyPort)) {
      setError(t("WG ports must be distinct values between 1 and 65535."));
      return;
    }
    const input: C2ListenerInput = {
      protocol: form.protocol,
      host: form.host.trim() || undefined,
      label: form.label.trim() || undefined,
      port,
      domain: form.protocol === "http" || form.protocol === "https" ? form.domain.trim() || undefined : undefined,
      domains: form.protocol === "dns" ? domains : undefined,
      acme: form.protocol === "https" ? form.acme : undefined,
      disable_otp: form.protocol === "http" || form.protocol === "https" ? form.disableOtp : undefined,
      long_poll_timeout_ms: form.protocol === "http" || form.protocol === "https" ? longPollTimeout : undefined,
      long_poll_jitter_ms: form.protocol === "http" || form.protocol === "https" ? longPollJitter : undefined,
      wg_n_port: wgNPort,
      wg_key_port: wgKeyPort,
    };
    setSaving(true);
    try {
      const listener = await api.createC2Listener(providerID, input);
      toast.success(t("Listener started."));
      onCreated(listener);
      onOpenChange(false);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const isHttp = form.protocol === "http" || form.protocol === "https";
  const isWg = form.protocol === "wg";

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t("New listener")}</DialogTitle>
          <DialogDescription>
            {t("Start a Sliver listener on a healthy C2 server. HTTP and HTTPS enforce OTP by default.")}
          </DialogDescription>
        </DialogHeader>
        {healthyProviders.length === 0 ? (
          <p className="rounded-md border border-amber-500/30 bg-amber-500/10 p-2 text-amber-700 text-sm dark:text-amber-300">
            {t("No healthy C2 server is available. Run Test and Sync first.")}
          </p>
        ) : (
          <div className="grid gap-3">
            <div className="grid gap-1.5">
              <Label>{t("C2 server")}</Label>
              <Select value={form.providerId} onValueChange={(value) => set("providerId", value)}>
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
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>{t("Protocol")}</Label>
                <Select value={form.protocol} onValueChange={(value) => changeProtocol(value as Protocol)}>
                  <SelectTrigger>
                    <SelectValue placeholder={t("Select a protocol")} />
                  </SelectTrigger>
                  <SelectContent>
                    {PROTOCOLS.map((protocol) => (
                      <SelectItem key={protocol} value={protocol}>
                        {protocol.toUpperCase()}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("Label")}</Label>
                <Input value={form.label} onChange={(e) => set("label", e.target.value)} placeholder="edge-mtls" />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>{t("Host")}</Label>
                <Input
                  value={form.host}
                  onChange={(e) => set("host", e.target.value)}
                  placeholder="0.0.0.0"
                  className="font-mono text-xs"
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("Port")}</Label>
                <Input
                  value={form.port}
                  onChange={(e) => set("port", e.target.value)}
                  inputMode="numeric"
                  placeholder={DEFAULT_PORTS[form.protocol]}
                />
              </div>
            </div>
            {(form.protocol === "http" || form.protocol === "https") && (
              <div className="grid gap-1.5">
                <Label>{t("Domain")}</Label>
                <Input
                  value={form.domain}
                  onChange={(e) => set("domain", e.target.value)}
                  placeholder="c2.example.com"
                  className="font-mono text-xs"
                />
              </div>
            )}
            {form.protocol === "dns" && (
              <div className="grid gap-1.5">
                <Label>{t("Domains")}</Label>
                <Input
                  value={form.domains}
                  onChange={(e) => set("domains", e.target.value)}
                  placeholder="c2.example.com, cdn.example.com"
                  className="font-mono text-xs"
                />
              </div>
            )}
            {isHttp && (
              <div className="grid gap-3 rounded-md border p-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <Label>{t("Disable OTP")}</Label>
                    <p className="text-muted-foreground text-xs">
                      {t("Keep OTP enabled unless the implant path requires it to be disabled.")}
                    </p>
                  </div>
                  <Switch checked={form.disableOtp} onCheckedChange={(checked) => set("disableOtp", checked)} />
                </div>
                {form.protocol === "https" && (
                  <div className="flex items-center justify-between gap-3">
                    <div>
                      <Label>{t("ACME")}</Label>
                      <p className="text-muted-foreground text-xs">
                        {t("ACME automatically obtains a certificate for the HTTPS domain.")}
                      </p>
                    </div>
                    <Switch checked={form.acme} onCheckedChange={(checked) => set("acme", checked)} />
                  </div>
                )}
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="grid gap-1.5">
                    <Label>{t("Long-poll timeout (ms)")}</Label>
                    <Input
                      value={form.longPollTimeout}
                      onChange={(e) => set("longPollTimeout", e.target.value)}
                      inputMode="numeric"
                    />
                  </div>
                  <div className="grid gap-1.5">
                    <Label>{t("Long-poll jitter (ms)")}</Label>
                    <Input
                      value={form.longPollJitter}
                      onChange={(e) => set("longPollJitter", e.target.value)}
                      inputMode="numeric"
                    />
                  </div>
                </div>
              </div>
            )}
            {isWg && (
              <div className="grid gap-3 rounded-md border p-3">
                <div className="grid gap-3 sm:grid-cols-2">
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
                </div>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "Sliver fixes the WireGuard server IP at 100.64.0.1. Implant peer IPs are auto-assigned when generating payloads.",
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
            {saving ? t("Starting…") : t("Start listener")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
