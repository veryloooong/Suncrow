"use client";

import { useEffect, useReducer, useRef, useState } from "react";

import { useRouter } from "next/navigation";

import { AlertTriangle, ArrowRight, Eye, EyeOff, Loader2, LockKeyhole, ShieldCheck } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { APP_CONFIG } from "@/config/app-config";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { ApiError } from "@/lib/api-fetch";
import { auth } from "@/lib/auth";

import { initialLoginPageState, loginPageReducer } from "./_state/login-page.reducer";

const BRAND_BACKDROP = {
  backgroundImage:
    "radial-gradient(ellipse at 28% 16%, color-mix(in srgb, var(--primary) 32%, transparent), transparent 58%), radial-gradient(ellipse at 84% 88%, color-mix(in srgb, var(--primary) 14%, transparent), transparent 54%), linear-gradient(165deg, color-mix(in srgb, var(--primary) 11%, #07090b) 0%, color-mix(in srgb, var(--primary) 5%, #050708) 54%, #040506 100%)",
};

const FORM_BACKDROP = {
  backgroundImage:
    "radial-gradient(920px 620px at 78% -12%, color-mix(in srgb, var(--primary) 13%, transparent), transparent 62%), radial-gradient(620px 480px at 8% 108%, color-mix(in srgb, var(--primary) 6%, transparent), transparent 68%)",
};

const GRID_BACKDROP = {
  backgroundImage:
    "linear-gradient(to right, color-mix(in srgb, var(--foreground) 5%, transparent) 1px, transparent 1px), linear-gradient(to bottom, color-mix(in srgb, var(--foreground) 5%, transparent) 1px, transparent 1px)",
  backgroundSize: "44px 44px",
  maskImage: "radial-gradient(ellipse at 60% 48%, black 12%, transparent 76%)",
  WebkitMaskImage: "radial-gradient(ellipse at 60% 48%, black 12%, transparent 76%)",
};

function MicrosoftMark() {
  return (
    <span aria-hidden className="grid size-4 grid-cols-2 gap-0.5">
      <span className="rounded-[1px] bg-[#f25022]" />
      <span className="rounded-[1px] bg-[#7fba00]" />
      <span className="rounded-[1px] bg-[#00a4ef]" />
      <span className="rounded-[1px] bg-[#ffb900]" />
    </span>
  );
}

export default function LoginPage() {
  const router = useRouter();
  const [state, dispatch] = useReducer(loginPageReducer, initialLoginPageState);
  const [showPassword, setShowPassword] = useState(false);
  const [ssoEnabled, setSsoEnabled] = useState(false);
  const [ssoError, setSsoError] = useState("");
  const { username, password, remember, agreed } = state.form;
  const { open: termsOpen, readToEnd } = state.terms;
  const { checking, submitting: loading, error } = state.status;
  const termsBodyRef = useRef<HTMLDivElement>(null);

  // Scroll to the bottom of the terms (including when everything fits without scrolling) to unlock "Agree".
  function handleTermsScroll() {
    const el = termsBodyRef.current;
    if (!el) return;
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 8)
      dispatch({ type: "termsChanged", patch: { readToEnd: true } });
  }

  useEffect(() => {
    const saved = window.localStorage.getItem("suncrow.last_username");
    dispatch({ type: "formChanged", patch: { username: saved || "Suncrow" } });
    const reason = new URLSearchParams(window.location.search).get("sso_error");
    if (reason) {
      const messages: Record<string, string> = {
        identity_not_linked: t("Your Microsoft account is not linked to a Suncrow user."),
        account_disabled: t("This account has been disabled by an administrator"),
        not_configured: t("Microsoft SSO is not configured"),
      };
      setSsoError(messages[reason] ?? t("Microsoft sign-in failed. Please try again."));
    }
  }, []);

  useEffect(() => {
    if (!termsOpen) return;
    // Reset on open, and cover the case where the content is shorter than one screen and never fires a scroll.
    dispatch({ type: "termsChanged", patch: { readToEnd: false } });
    const el = termsBodyRef.current;
    if (el && el.scrollHeight <= el.clientHeight + 8) dispatch({ type: "termsChanged", patch: { readToEnd: true } });
  }, [termsOpen]);

  useEffect(() => {
    // Already signed in — go straight to the main UI (static export has no middleware to do this redirect).
    const token = auth.getToken();
    if (token) {
      // localStorage may still hold credentials while the cookie is gone. Sync first, then start a fresh request,
      // so a server-side guard or route cache cannot bounce the redirect back to the login page still in its checking state.
      auth.setToken(token);
      window.location.replace("/function/tasks");
      return;
    }
    api
      .authStatus()
      .then(({ initialized, sso }) => {
        setSsoEnabled(Boolean(sso?.microsoft));
        if (!initialized) router.replace("/setup");
      })
      .catch(() => dispatch({ type: "statusCheckFailed", error: t("Unable to connect to the backend service") }))
      .finally(() => dispatch({ type: "statusChecked" }));
  }, [router]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setSsoError("");
    if (!agreed) {
      dispatch({ type: "validationFailed", error: t("Please read and agree to the Terms of Use first") });
      return;
    }
    dispatch({ type: "submitStarted" });
    try {
      const out = await api.login(username.trim(), password, remember);
      const expires = out.expires_at ? new Date(out.expires_at).getTime() : 0;
      const now = Date.now();
      const fallbackTTL = remember ? 7 * 24 * 3600 : 24 * 3600;
      const ttl = expires > now ? Math.floor((expires - now) / 1000) : fallbackTTL;
      auth.setToken(out.token, ttl);
      window.localStorage.setItem("suncrow.last_username", username.trim());
      window.location.replace(out.must_change_password ? "/profile?required=1" : "/function/tasks");
    } catch (err) {
      const disabled = err instanceof ApiError && err.status === 403;
      dispatch({
        type: "submitFailed",
        error: disabled ? t("This account has been disabled by an administrator") : t("Incorrect username or password"),
      });
    } finally {
      dispatch({ type: "submitFinished" });
    }
  }

  if (checking) {
    return (
      // Prerendered in the build-time locale; the reader's locale may differ for this brief state.
      <div
        role="status"
        className="flex min-h-dvh flex-col items-center justify-center gap-5 bg-background"
        suppressHydrationWarning
      >
        <div className="relative flex items-center justify-center">
          <div className="absolute size-20 rounded-full bg-primary/20 blur-2xl" />
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <picture className="contents">
            <source srcSet="/logo.svg" type="image/svg+xml" />
            <source srcSet="/logo.webp" type="image/webp" />
            <img
              src="/logo.png"
              alt={APP_CONFIG.name}
              width={64}
              height={64}
              className="relative size-16 object-contain"
            />
          </picture>
        </div>
        <p className="flex items-center gap-2 text-muted-foreground text-sm">
          <Loader2 className="size-4 animate-spin" />
          {t("Checking login state…")}
        </p>
      </div>
    );
  }

  // Keep the agreement sentence whole: the link text is placed through a placeholder so the word order can follow the locale.
  const [agreeBefore, agreeAfter = ""] = t("I have read and agree to {terms}").split("{terms}");

  return (
    <div className="grid min-h-dvh bg-background lg:grid-cols-[minmax(0,0.92fr)_minmax(0,1.08fr)]">
      {/* Brand stage */}
      <aside
        data-slot="login-brand"
        className="relative hidden min-h-dvh overflow-hidden lg:flex"
        style={BRAND_BACKDROP}
      >
        <div
          data-slot="login-brand-glow"
          className="pointer-events-none absolute top-[18%] -left-20 size-72 rounded-full bg-primary/15 blur-[90px]"
        />
        <div
          data-slot="login-brand-glow"
          className="pointer-events-none absolute -right-16 -bottom-24 size-80 rounded-full bg-primary/10 blur-[100px]"
        />

        <div className="relative flex min-h-dvh w-full flex-col justify-between p-10 xl:p-14">
          <div className="flex items-center gap-3">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <picture className="contents">
              <source srcSet="/logo.svg" type="image/svg+xml" />
              <source srcSet="/logo.webp" type="image/webp" />
              <img
                src="/logo.png"
                alt={APP_CONFIG.name}
                width={38}
                height={38}
                className="size-[38px] object-contain"
              />
            </picture>
            <div>
              <p className="font-semibold text-sm text-white tracking-[-0.02em]">{APP_CONFIG.name}</p>
              <p className="mt-0.5 font-medium text-[9px] text-white/40 uppercase tracking-[0.2em]">
                {APP_CONFIG.tagline}
              </p>
            </div>
          </div>

          <div className="flex flex-1 items-center justify-center py-10">
            <div className="relative flex size-[360px] items-center justify-center">
              <div className="absolute inset-0 rounded-full border border-white/8" />
              <div className="absolute size-[280px] rounded-full border border-white/10" />
              <div className="absolute size-[200px] rounded-full border border-white/12" />
              <div className="absolute size-[360px] rotate-[24deg] rounded-full border border-transparent border-t-primary/50" />
              <div className="absolute size-56 rounded-full bg-primary/20 blur-3xl" />
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <picture className="contents">
                <source srcSet="/logo.svg" type="image/svg+xml" />
                <source srcSet="/logo.webp" type="image/webp" />
                <img
                  src="/logo.png"
                  alt={APP_CONFIG.name}
                  width={176}
                  height={176}
                  className="relative size-[164px] object-contain xl:size-[176px]"
                />
              </picture>
            </div>
          </div>

          <div className="max-w-[300px] space-y-4">
            <p className="text-sm text-white/50 leading-6">
              {t("Console for the LLM-driven autonomous penetration testing system")}
            </p>
            <div className="flex items-center gap-3 font-medium text-[9px] text-white/35 uppercase tracking-[0.18em]">
              <span className="inline-flex items-center gap-1.5">
                <span className="size-1.5 rounded-full bg-primary shadow-[0_0_10px_var(--primary)]" />
                {t("Self-hosted")}
              </span>
              <span className="h-3 w-px bg-white/15" />
              <span>AGPL-3.0</span>
            </div>
          </div>
        </div>
      </aside>

      {/* Sign-in panel */}
      <main
        className="relative flex min-h-dvh items-center justify-center overflow-x-clip px-5 py-8 sm:px-8"
        style={FORM_BACKDROP}
      >
        <div aria-hidden className="pointer-events-none absolute inset-0" style={GRID_BACKDROP} />

        <div className="relative w-full max-w-[430px]">
          <div className="mb-8 flex items-center gap-3 lg:hidden">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <picture className="contents">
              <source srcSet="/logo.svg" type="image/svg+xml" />
              <source srcSet="/logo.webp" type="image/webp" />
              <img src="/logo.png" alt={APP_CONFIG.name} width={40} height={40} className="size-10 object-contain" />
            </picture>
            <div>
              <p className="font-semibold text-sm tracking-[-0.02em]">{APP_CONFIG.name}</p>
              <p className="mt-0.5 font-medium text-[9px] text-muted-foreground uppercase tracking-[0.2em]">
                {APP_CONFIG.tagline}
              </p>
            </div>
          </div>

          <div
            data-slot="login-card"
            className="rounded-[var(--login-card-radius)] border border-border/80 bg-card/85 p-6 shadow-[var(--login-card-shadow)] backdrop-blur-xl sm:p-8"
          >
            <div className="mb-7 flex items-center justify-between">
              <div className="flex size-11 items-center justify-center rounded-[calc(var(--radius)*1.5)] border border-primary/15 bg-primary/10 text-primary">
                <ShieldCheck className="size-5" />
              </div>
              <span className="flex items-center gap-1.5 font-medium text-[9px] text-muted-foreground uppercase tracking-[0.18em]">
                <span className="size-1.5 rounded-full bg-primary" />
                {APP_CONFIG.name}
              </span>
            </div>

            <div className="space-y-2">
              <h1 className="font-semibold text-[28px] tracking-[-0.035em]">{t("Sign in")}</h1>
              <p className="text-muted-foreground text-sm leading-6">
                {t("Welcome back — enter your username and password to continue using Suncrow")}
              </p>
            </div>

            <form onSubmit={handleSubmit} className="mt-7 flex flex-col gap-4">
              <div className="space-y-1.5">
                <Label htmlFor="username">{t("Username")}</Label>
                <Input
                  id="username"
                  value={username}
                  onChange={(e) => dispatch({ type: "formChanged", patch: { username: e.target.value } })}
                  placeholder={t("Enter your username")}
                  autoFocus
                  autoComplete="username"
                  className="h-11 rounded-[var(--radius)] bg-background/70"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="password">{t("Password")}</Label>
                <div className="relative">
                  <Input
                    id="password"
                    type={showPassword ? "text" : "password"}
                    value={password}
                    onChange={(e) => dispatch({ type: "formChanged", patch: { password: e.target.value } })}
                    placeholder={t("Enter your password")}
                    autoComplete="current-password"
                    enterKeyHint="go"
                    className="h-11 rounded-[var(--radius)] bg-background/70 pr-11"
                  />
                  <button
                    type="button"
                    aria-label={showPassword ? t("Hide password") : t("Show password")}
                    title={showPassword ? t("Hide password") : t("Show password")}
                    onClick={() => setShowPassword((visible) => !visible)}
                    className="absolute top-1/2 right-1 flex size-9 -translate-y-1/2 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    {showPassword ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
                  </button>
                </div>
              </div>

              <Label
                htmlFor="remember-session"
                className="flex items-center gap-2 font-normal text-muted-foreground text-sm"
              >
                <Checkbox
                  id="remember-session"
                  checked={remember}
                  onCheckedChange={(v) => dispatch({ type: "formChanged", patch: { remember: v === true } })}
                />
                {t("Keep me signed in for 7 days")}
              </Label>

              <div className="rounded-[var(--radius)] border border-border/70 bg-muted/25 px-3 py-2.5">
                <div className="flex items-start gap-2.5">
                  <Checkbox
                    id="agree-terms"
                    checked={agreed}
                    onCheckedChange={(v) => dispatch({ type: "formChanged", patch: { agreed: v === true } })}
                    className="mt-0.5"
                  />
                  <Label htmlFor="agree-terms" className="font-normal text-muted-foreground text-sm leading-relaxed">
                    {agreeBefore}
                    <button
                      type="button"
                      onClick={(e) => {
                        e.preventDefault();
                        e.stopPropagation();
                        dispatch({ type: "termsChanged", patch: { open: true } });
                      }}
                      className="mx-0.5 font-medium text-primary underline-offset-4 hover:underline"
                    >
                      {t("Terms of Use")}
                    </button>
                    {agreeAfter}
                  </Label>
                </div>
              </div>

              {(error || ssoError) && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-[var(--radius)] border border-destructive/20 bg-destructive/5 px-3 py-2.5 text-destructive text-sm"
                >
                  <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                  <span>{ssoError || error}</span>
                </div>
              )}

              <Button
                type="submit"
                className="h-11 w-full gap-2 rounded-[var(--radius)]"
                disabled={loading || !username.trim() || !password || !agreed}
              >
                {loading && <Loader2 className="size-4 animate-spin" />}
                {loading ? t("Signing in...") : t("Sign in")}
                {!loading && <ArrowRight className="size-4" />}
              </Button>

              {ssoEnabled && (
                <>
                  <div className="flex items-center gap-3">
                    <span className="h-px flex-1 bg-border" />
                    <span className="text-[10px] text-muted-foreground uppercase tracking-[0.16em]">{t("or")}</span>
                    <span className="h-px flex-1 bg-border" />
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    className="h-11 w-full gap-2.5 rounded-[var(--radius)] bg-background/70"
                    disabled={!agreed}
                    onClick={() => window.location.assign("/api/auth/oidc/microsoft/start")}
                  >
                    <MicrosoftMark />
                    {t("Continue with Microsoft")}
                  </Button>
                  {!agreed && (
                    <p className="-mt-1 text-center text-muted-foreground text-xs">
                      {t("Agree to the Terms of Use to enable Microsoft sign-in.")}
                    </p>
                  )}
                </>
              )}
            </form>
          </div>

          <p className="mt-6 flex items-center justify-center gap-1.5 font-medium text-[10px] text-muted-foreground/70 uppercase tracking-[0.16em]">
            <LockKeyhole className="size-3" />
            {APP_CONFIG.name} · {APP_CONFIG.tagline}
          </p>
        </div>
      </main>

      <Dialog open={termsOpen} onOpenChange={(open) => dispatch({ type: "termsChanged", patch: { open } })}>
        <DialogContent className="gap-0 p-0 sm:max-w-2xl">
          <DialogHeader className="flex-row items-center gap-3 border-b px-6 py-4">
            <div className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <ShieldCheck className="size-5" />
            </div>
            <div className="space-y-0.5">
              <DialogTitle className="text-base">{t("Suncrow Terms of Use and Disclaimer")}</DialogTitle>
              <p className="text-muted-foreground text-xs">
                {t(
                  "Version v0.1 · Effective 2026-12-05 · Please read all the following terms in full before signing in",
                )}
              </p>
            </div>
          </DialogHeader>

          <div
            ref={termsBodyRef}
            onScroll={handleTermsScroll}
            className="max-h-[60vh] space-y-5 overflow-y-auto px-6 py-5 text-muted-foreground text-sm leading-relaxed"
          >
            <p className="rounded-lg border bg-muted/40 p-3 text-foreground/80">
              {t(
                "This Terms of Use and Disclaimer is the agreement between you and the Suncrow project authors and contributors. Read it carefully, especially the disclaimer, limitation-of-liability, and prohibition clauses.",
              )}
              <span className="font-medium text-foreground">
                {" "}
                {t(
                  "Once you download, install, access, or use this software in any way, you are deemed to have read, understood, and agreed to be bound by all of this Statement.",
                )}
              </span>
            </p>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  1
                </span>
                {t("Article 1 · Definitions and Open-Source License")}
              </h4>
              <p className="pl-7">
                {t(
                  "Suncrow is open-source software licensed under the GNU Affero General Public License v3.0 (AGPL-3.0). Any derivative work, including a network service, must also be open-sourced under AGPL-3.0 with its complete corresponding source. See the LICENSE and NOTICE files.",
                )}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  2
                </span>
                {t("Article 2 · Permitted Scope of Use")}
              </h4>
              <p className="pl-7">
                {t(
                  "This software is a security-testing platform. You may use it for: personal study, code research, and technical verification in environments you set up yourself; security testing of systems you own; security testing of third-party systems when you hold the owner's explicit authorization; and testing within the written scope of a bug bounty or vulnerability disclosure program, in compliance with that program's rules of engagement. You are responsible for obtaining and keeping proof of authorization, for staying inside the authorized scope, and for the safety and proportionality of every action the software takes on your behalf.",
                )}
              </p>
            </section>

            <section className="space-y-2">
              <h4 className="flex items-center gap-2 font-medium text-destructive">
                <span className="flex size-5 items-center justify-center rounded-md bg-destructive/10 font-semibold text-destructive text-xs">
                  3
                </span>
                <AlertTriangle className="size-4" />
                {t("Article 3 · Prohibited Conduct")}
              </h4>
              <ul className="ml-7 list-decimal space-y-1.5 rounded-lg border border-destructive/20 bg-destructive/5 p-3 pl-8 text-foreground/80 marker:text-destructive/70">
                <li>
                  {t(
                    "Strictly forbidden: scanning, probing, exploiting, or attacking any system whose owner has not explicitly authorized you to test it, or exceeding the authorized scope or a program's rules of engagement once granted;",
                  )}
                </li>
                <li>
                  {t(
                    "Strictly forbidden: using this software for illegal intrusion, data theft, extortion, denial of service (DoS/DDoS), or any destructive or criminal activity;",
                  )}
                </li>
                <li>
                  {t(
                    "Strictly forbidden: removing, tampering with, or circumventing any copyright, license, or security notice in this software or its output;",
                  )}
                </li>
                <li>
                  {t(
                    "Strictly forbidden: engaging in any conduct that violates the laws, regulations, or regulatory rules of your country or region.",
                  )}
                </li>
              </ul>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  4
                </span>
                {t("Article 4 · Intellectual Property")}
              </h4>
              <p className="pl-7">
                {t(
                  "The copyright and related intellectual property of this software belong to the project authors and contributors, who grant you the corresponding rights within the scope of the AGPL-3.0 license. Beyond the rights expressly granted by that license, this Statement grants you no other rights, expressly or by implication.",
                )}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  5
                </span>
                {t("Article 5 · Data and Privacy")}
              </h4>
              <p className="pl-7">
                {t(
                  "This software is a self-deployable open-source program; the authors run no centralized service and neither collect nor upload your usage data. All data you generate, process, or touch while using it stays under your control, and you are responsible for its legality and security; any consequence of improper data handling is yours to bear.",
                )}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  6
                </span>
                {t("Article 6 · Compliance and Legal Liability")}
              </h4>
              <p className="pl-7">
                {t(
                  "You must comply on your own with all laws and regulations of your country or region on cybersecurity, data security and personal-information protection, computer crime, and the like (for example, laws on unauthorized access to computer systems, on personal-data protection, and on the responsibilities of security researchers and penetration testers in your jurisdiction).",
                )}
                <span className="font-medium text-foreground">
                  {" "}
                  {t(
                    "All legal liability and consequences arising from your violation of the above laws and regulations or of this Statement are borne by you alone and have nothing to do with this software's authors and contributors.",
                  )}
                </span>
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  7
                </span>
                {t("Article 7 · Disclaimer and Limitation of Liability")}
              </h4>
              <p className="pl-7">
                {t(
                  'This software is provided on an "AS IS" and "AS AVAILABLE" basis, without any express or implied warranty, including but not limited to warranties of merchantability, fitness for a particular purpose, accuracy, and non-infringement. To the maximum extent permitted by applicable law, this software\'s authors and contributors are not liable for any direct, indirect, incidental, special, or consequential loss arising from using or being unable to use this software (regardless of whether it is used properly), including but not limited to data loss, system damage, business interruption, loss of profit, or legal disputes.',
                )}
              </p>
            </section>

            <section className="space-y-1.5">
              <h4 className="flex items-center gap-2 font-medium text-foreground">
                <span className="flex size-5 items-center justify-center rounded-md bg-muted font-semibold text-muted-foreground text-xs">
                  8
                </span>
                {t("Article 8 · Changes to the Terms and Final Interpretation")}
              </h4>
              <p className="pl-7">
                {t(
                  "The authors may update this Statement from time to time as laws, regulations, or project development require; the updated version ships with the project and takes effect on its publication date, and your continued use of this software means you accept the revised terms. To the extent permitted by law, the authors hold the final right of interpretation of this Statement. If any provision of this Statement is held invalid, the remaining provisions stay in effect.",
                )}
              </p>
            </section>
          </div>

          <DialogFooter className="mx-0 mb-0 flex-col items-stretch gap-2 rounded-b-xl px-6 sm:flex-row sm:items-center sm:justify-between">
            <p className="text-muted-foreground text-xs">
              {readToEnd ? t("You have read all the terms") : t("Scroll the terms to the bottom to confirm")}
            </p>
            <DialogClose asChild>
              <Button type="button" disabled={!readToEnd} onClick={() => dispatch({ type: "termsAgreed" })}>
                {t("I have read and agree to all the terms")}
              </Button>
            </DialogClose>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
