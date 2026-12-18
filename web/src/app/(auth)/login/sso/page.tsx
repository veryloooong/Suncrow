"use client";

import { useEffect, useState } from "react";

import Link from "next/link";

import { AlertTriangle, ArrowLeft, Loader2, ShieldCheck } from "lucide-react";

import { Button } from "@/components/ui/button";
import { APP_CONFIG } from "@/config/app-config";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

function MicrosoftMark() {
  return (
    <span aria-hidden className="grid size-5 grid-cols-2 gap-0.5">
      <span className="rounded-[1px] bg-[#f25022]" />
      <span className="rounded-[1px] bg-[#7fba00]" />
      <span className="rounded-[1px] bg-[#00a4ef]" />
      <span className="rounded-[1px] bg-[#ffb900]" />
    </span>
  );
}

export default function MicrosoftSSOPage() {
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    const code = new URLSearchParams(window.location.search).get("code") ?? "";
    if (!code) {
      setError(t("The Microsoft sign-in response is missing or expired."));
      return;
    }
    api
      .exchangeSSO(code)
      .then((out) => {
        if (cancelled) return;
        const expires = out.expires_at ? new Date(out.expires_at).getTime() : 0;
        const ttl = expires > Date.now() ? Math.floor((expires - Date.now()) / 1000) : 24 * 3600;
        auth.setToken(out.token, ttl);
        window.location.replace("/function/tasks");
      })
      .catch(() => {
        if (!cancelled) setError(t("The Microsoft sign-in response is missing or expired."));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <div className="relative flex min-h-dvh items-center justify-center overflow-hidden bg-background px-5 py-10">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 opacity-70"
        style={{
          backgroundImage:
            "radial-gradient(circle at 50% 20%, color-mix(in srgb, var(--primary) 16%, transparent), transparent 46%)",
        }}
      />
      <div className="relative w-full max-w-md rounded-[var(--login-card-radius)] border border-border/80 bg-card/90 p-7 shadow-[var(--login-card-shadow)] backdrop-blur-xl sm:p-9">
        <div className="flex items-center gap-3">
          <span className="grid size-10 place-items-center rounded-xl border border-primary/15 bg-primary/10 text-primary">
            <ShieldCheck className="size-5" />
          </span>
          <div>
            <p className="font-semibold text-sm tracking-tight">{APP_CONFIG.name}</p>
            <p className="text-[10px] text-muted-foreground uppercase tracking-[0.18em]">{t("Microsoft sign-in")}</p>
          </div>
        </div>

        <div className="mt-8 flex flex-col items-center text-center">
          <span className="grid size-14 place-items-center rounded-2xl border bg-background shadow-sm">
            {error ? <AlertTriangle className="size-6 text-destructive" /> : <MicrosoftMark />}
          </span>
          <h1 className="mt-5 font-semibold text-xl tracking-tight">
            {error ? t("Sign-in could not be completed") : t("Completing sign-in…")}
          </h1>
          <p className="mt-2 max-w-sm text-muted-foreground text-sm leading-6">
            {error || t("Verifying your Microsoft account and creating a secure Suncrow session.")}
          </p>
        </div>

        {!error ? (
          <div className="mt-7 flex items-center justify-center gap-2 rounded-xl border bg-muted/25 px-4 py-3 text-muted-foreground text-sm">
            <Loader2 className="size-4 animate-spin" />
            {t("Please wait")}
          </div>
        ) : (
          <Button asChild className="mt-7 w-full">
            <Link href="/login">
              <ArrowLeft className="size-4" />
              {t("Back to sign in")}
            </Link>
          </Button>
        )}

        <p className="mt-6 flex items-center justify-center gap-1.5 text-[10px] text-muted-foreground uppercase tracking-[0.14em]">
          <ShieldCheck className="size-3" />
          {t("Local break-glass access remains available")}
        </p>
      </div>
    </div>
  );
}
