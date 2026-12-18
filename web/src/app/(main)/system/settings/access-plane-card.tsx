"use client";

import * as React from "react";

import { CrosshairIcon } from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { announceAccessStatusChanged } from "@/hooks/use-access-status";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { AccessPlaneConfig } from "@/lib/types";

export function AccessPlaneCard() {
  const [cfg, setCfg] = React.useState<AccessPlaneConfig | null>(null);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  const [stopText, setStopText] = React.useState("");
  const [stopping, setStopping] = React.useState(false);

  const refresh = React.useCallback(async () => {
    try {
      setCfg(await api.accessSettings());
      setError("");
    } catch (err) {
      setError((err as Error).message);
    }
  }, []);

  React.useEffect(() => {
    void refresh();
  }, [refresh]);

  const save = async (patch: Partial<AccessPlaneConfig>) => {
    setBusy(true);
    setError("");
    try {
      const next = await api.setAccessSettings(patch);
      setCfg(next);
      announceAccessStatusChanged();
      toast.success(t("Access Plane settings saved."));
    } catch (err) {
      setError((err as Error).message);
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const toggleEnabled = (enabled: boolean) => {
    if (!enabled) {
      void save({ enabled: false, c2_enabled: false, task_egress_enabled: false });
      return;
    }
    void save({ enabled: true });
  };

  const emergencyStop = async () => {
    if (stopText !== "STOP") return;
    setStopping(true);
    setError("");
    try {
      const result = await api.accessEmergencyStop();
      setCfg(await api.accessSettings());
      announceAccessStatusChanged();
      toast.success(
        t("Emergency stop applied. Policy epoch {epoch}; {count} unstarted actions denied.", {
          epoch: result.policy_epoch,
          count: result.denied_actions,
        }),
      );
      setStopText("");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setStopping(false);
    }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <CrosshairIcon className="size-4" />
          {t("Access Plane")}
          {cfg && (
            <Badge variant="outline" className="ml-1">
              {cfg.enabled ? t("Enabled") : t("Disabled")}
            </Badge>
          )}
        </CardTitle>
        <CardDescription>
          {t(
            "C2 and WebShell are an access plane: Sliver is the C2 runtime, and PostgreSQL is the authorization and action ledger. This is not a second C2.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-4">
          <div>
            <Label htmlFor="access-enabled" className="font-medium text-sm">
              {t("Enable Access Plane")}
            </Label>
            <p className="mt-1 text-muted-foreground text-xs">
              {t("Hides the Access menu and blocks new sessions when off. SystemAdmin keeps read-only history.")}
            </p>
          </div>
          <Switch
            id="access-enabled"
            checked={Boolean(cfg?.enabled)}
            disabled={!cfg || busy}
            onCheckedChange={toggleEnabled}
          />
        </div>

        <div className="flex items-center justify-between gap-4">
          <div>
            <Label htmlFor="c2-enabled" className="font-medium text-sm">
              {t("Enable C2")}
            </Label>
            <p className="mt-1 text-muted-foreground text-xs">
              {t("Controls C2 visibility, Sync and new C2 actions. Requires at least one Sliver server.")}
            </p>
          </div>
          <Switch
            id="c2-enabled"
            checked={Boolean(cfg?.c2_enabled)}
            disabled={!cfg?.enabled || busy}
            onCheckedChange={(value) => void save({ c2_enabled: value })}
          />
        </div>

        {cfg && (
          <p className="text-muted-foreground text-xs">
            {t("Policy epoch: {epoch}. Changing policy invalidates unstarted actions.", {
              epoch: cfg.policy_epoch,
            })}
          </p>
        )}
        <div className="flex flex-col gap-2 rounded-md border border-red-500/30 bg-red-500/5 p-3">
          <div>
            <p className="font-medium text-sm">{t("Emergency stop")}</p>
            <p className="mt-1 text-muted-foreground text-xs">
              {t(
                "Turns off Access, C2 and task egress, bumps the policy epoch, denies unstarted actions and cancels in-flight WebShell requests. C2 tasks are not reported as cancelled until the provider confirms.",
              )}
            </p>
          </div>
          <AlertDialog onOpenChange={(open) => !open && setStopText("")}>
            <AlertDialogTrigger asChild>
              <Button variant="destructive" size="sm" className="w-fit" disabled={!cfg?.enabled && !cfg?.c2_enabled}>
                {t("Emergency stop…")}
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t("Stop all Access activity?")}</AlertDialogTitle>
                <AlertDialogDescription>
                  {t("Type STOP to confirm. This does not kill C2 implants or close WebShell sessions on the target.")}
                </AlertDialogDescription>
              </AlertDialogHeader>
              <Input
                value={stopText}
                onChange={(event) => setStopText(event.target.value)}
                placeholder="STOP"
                autoComplete="off"
              />
              <AlertDialogFooter>
                <AlertDialogCancel disabled={stopping}>{t("Cancel")}</AlertDialogCancel>
                <AlertDialogAction
                  variant="destructive"
                  disabled={stopText !== "STOP" || stopping}
                  onClick={(event) => {
                    if (stopText !== "STOP") {
                      event.preventDefault();
                      return;
                    }
                    void emergencyStop();
                  }}
                >
                  {stopping ? t("Stopping…") : t("Stop Access")}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </div>
        {error && <p className="text-red-500 text-xs">{error}</p>}
      </CardContent>
    </Card>
  );
}
