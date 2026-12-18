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
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { C2Provider, Company } from "@/lib/types";

type FormState = {
  companyId: string;
  name: string;
  endpoint: string;
  tlsMode: string;
  tlsFingerprint: string;
  cert: string;
  key: string;
  ca: string;
  token: string;
};

function initialForm(provider: C2Provider | null, defaultCompanyID: number | null): FormState {
  return {
    companyId: provider ? String(provider.company_id) : defaultCompanyID ? String(defaultCompanyID) : "",
    name: provider?.name || "",
    endpoint: provider?.endpoint || "",
    tlsMode: provider?.tls_mode || "verify",
    tlsFingerprint: provider?.tls_fingerprint || "",
    cert: "",
    key: "",
    ca: "",
    token: "",
  };
}

export function C2ServerDialog({
  open,
  onOpenChange,
  companies,
  defaultCompanyID,
  provider,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  companies: Company[];
  defaultCompanyID: number | null;
  provider: C2Provider | null;
  onSaved: (provider: C2Provider) => void;
}) {
  const [form, setForm] = React.useState<FormState>(() => initialForm(provider, defaultCompanyID));
  const [saving, setSaving] = React.useState(false);
  const [error, setError] = React.useState("");
  const isEdit = Boolean(provider);

  React.useEffect(() => {
    if (open) {
      setForm(initialForm(provider, defaultCompanyID));
      setError("");
    }
  }, [open, provider, defaultCompanyID]);

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((prev) => ({ ...prev, [key]: value }));
  };

  const submit = async () => {
    setError("");
    const companyID = Number(form.companyId);
    if (!Number.isSafeInteger(companyID) || companyID <= 0) {
      setError(t("Select a company."));
      return;
    }
    if (!form.name.trim() || !form.endpoint.trim()) {
      setError(t("Name and endpoint are required."));
      return;
    }
    const hasCredentialInput = Boolean(form.cert.trim() || form.key.trim() || form.ca.trim() || form.token.trim());
    if (hasCredentialInput && (!form.cert.trim() || !form.key.trim() || !form.ca.trim() || !form.token.trim())) {
      setError(t("Client certificate, private key, CA and operator token must be provided together."));
      return;
    }
    if (!provider && !hasCredentialInput) {
      setError(t("Client certificate, private key, CA and operator token are required."));
      return;
    }
    setSaving(true);
    try {
      const credential = hasCredentialInput
        ? {
            cert: form.cert.trim(),
            key: form.key.trim(),
            ca: form.ca.trim(),
            token: form.token.trim(),
          }
        : undefined;
      const saved = provider
        ? await api.updateC2Provider(provider.id, {
            name: form.name.trim(),
            endpoint: form.endpoint.trim(),
            tls_mode: form.tlsMode,
            tls_fingerprint: form.tlsFingerprint.trim(),
            credential,
          })
        : await api.createC2Provider({
            name: form.name.trim(),
            company_id: companyID,
            endpoint: form.endpoint.trim(),
            tls_mode: form.tlsMode,
            tls_fingerprint: form.tlsFingerprint.trim(),
            credential,
          });
      toast.success(isEdit ? t("C2 server updated; Test and Sync again.") : t("C2 server created."));
      onSaved(saved);
      onOpenChange(false);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{isEdit ? t("Edit C2 server") : t("New C2 server")}</DialogTitle>
          <DialogDescription>
            {t("This is the connection to a company-scoped Sliver server, not a second C2.")}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label>{t("Company")}</Label>
            <Select value={form.companyId} onValueChange={(v) => set("companyId", v)} disabled={isEdit}>
              <SelectTrigger>
                <SelectValue placeholder={t("Select a company")} />
              </SelectTrigger>
              <SelectContent>
                {companies.map((company) => (
                  <SelectItem key={company.id} value={String(company.id)}>
                    {company.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <Label>{t("Name")}</Label>
            <Input value={form.name} onChange={(e) => set("name", e.target.value)} placeholder="sliver-prod" />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("Endpoint")}</Label>
            <Input
              value={form.endpoint}
              onChange={(e) => set("endpoint", e.target.value)}
              placeholder="grpc+tls://sliver.example:31337"
            />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label>{t("TLS")}</Label>
              <Select value={form.tlsMode} onValueChange={(v) => set("tlsMode", v)}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="verify">verify</SelectItem>
                  <SelectItem value="pinned">pinned</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label>{t("TLS fingerprint")}</Label>
              <Input
                value={form.tlsFingerprint}
                onChange={(e) => set("tlsFingerprint", e.target.value)}
                disabled={form.tlsMode !== "pinned"}
              />
            </div>
          </div>
          <div className="rounded-md border p-3">
            <p className="font-medium text-sm">{t("mTLS credential")}</p>
            <p className="mt-1 text-muted-foreground text-xs">
              {provider?.credential_set
                ? t(
                    "A credential is already stored. Leave all fields empty to keep it, or replace the complete bundle.",
                  )
                : t("Paste the operator certificate, key, CA and Sliver operator token. They are write-only.")}
            </p>
            <div className="mt-3 grid gap-2">
              <Textarea
                value={form.cert}
                onChange={(e) => set("cert", e.target.value)}
                rows={3}
                className="font-mono text-xs"
                placeholder="-----BEGIN CERTIFICATE-----"
              />
              <Textarea
                value={form.key}
                onChange={(e) => set("key", e.target.value)}
                rows={3}
                className="font-mono text-xs"
                placeholder="-----BEGIN PRIVATE KEY-----"
              />
              <Textarea
                value={form.ca}
                onChange={(e) => set("ca", e.target.value)}
                rows={2}
                className="font-mono text-xs"
                placeholder="-----BEGIN CERTIFICATE----- (CA)"
              />
              <Input
                type="password"
                value={form.token}
                onChange={(e) => set("token", e.target.value)}
                className="font-mono text-xs"
                placeholder={t("Sliver operator token")}
                autoComplete="new-password"
              />
            </div>
          </div>
        </div>
        {error && (
          <p className="rounded-md border border-red-500/30 bg-red-500/10 p-2 text-red-600 text-sm dark:text-red-400">
            {error}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
            {t("Cancel")}
          </Button>
          <Button onClick={() => void submit()} disabled={saving}>
            {saving ? t("Saving…") : t("Save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
