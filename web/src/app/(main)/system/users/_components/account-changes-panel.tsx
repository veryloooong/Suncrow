"use client";

import * as React from "react";

import {
  Ban,
  ChevronDown,
  Download,
  KeyRound,
  LogOut,
  Pencil,
  Power,
  RefreshCw,
  Search,
  ShieldCheck,
  UserCog,
  UserPlus,
} from "lucide-react";
import { toast } from "sonner";

import { RefreshButton } from "@/components/refresh-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import type { UserAuditEvent } from "@/lib/types";
import { cn } from "@/lib/utils";

import { accountAuditDetailText } from "../_state/user-management-view";

const ACTION_FILTERS = [
  { value: "all", label: "All account changes" },
  { value: "user.create", label: "Account created" },
  { value: "user.update", label: "Profile updated" },
  { value: "user.profile_update", label: "Own profile updated" },
  { value: "user.role_change", label: "Role changed" },
  { value: "user.disable", label: "Account disabled" },
  { value: "user.enable", label: "Account enabled" },
  { value: "user.reset_password", label: "Password reset" },
  { value: "user.session_revoke", label: "Session revoked" },
  { value: "user.sessions_revoke_all", label: "All sessions revoked" },
  { value: "user.sessions_revoke_others", label: "Other sessions revoked" },
] as const;

function eventMeta(action: string) {
  switch (action) {
    case "user.create":
      return {
        label: t("Account created"),
        icon: UserPlus,
        className: "border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-400",
      };
    case "user.update":
      return {
        label: t("Profile updated"),
        icon: Pencil,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
    case "user.profile_update":
      return {
        label: t("Own profile updated"),
        icon: Pencil,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
    case "user.role_change":
      return {
        label: t("Role changed"),
        icon: ShieldCheck,
        className: "border-amber-500/30 bg-amber-500/5 text-amber-700 dark:text-amber-400",
      };
    case "user.disable":
      return {
        label: t("Account disabled"),
        icon: Ban,
        className: "border-destructive/30 bg-destructive/5 text-destructive",
      };
    case "user.enable":
      return {
        label: t("Account enabled"),
        icon: Power,
        className: "border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-400",
      };
    case "user.reset_password":
      return {
        label: t("Password reset"),
        icon: KeyRound,
        className: "border-amber-500/30 bg-amber-500/5 text-amber-700 dark:text-amber-400",
      };
    case "user.session_revoke":
      return {
        label: t("Session revoked"),
        icon: LogOut,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
    case "user.sessions_revoke_all":
      return {
        label: t("All sessions revoked"),
        icon: LogOut,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
    case "user.sessions_revoke_others":
      return {
        label: t("Other sessions revoked"),
        icon: LogOut,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
    default:
      return {
        label: action.replace(/^user\./, "").replaceAll("_", " "),
        icon: UserCog,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
  }
}

export function AccountChangesPanel() {
  const [events, setEvents] = React.useState<UserAuditEvent[]>([]);
  const [next, setNext] = React.useState<{ cursor: number; before: string } | null>(null);
  const [query, setQuery] = React.useState("");
  const [action, setAction] = React.useState("all");
  const [loading, setLoading] = React.useState(true);
  const [loadingMore, setLoadingMore] = React.useState(false);
  const [exporting, setExporting] = React.useState(false);

  const hasFilters = query.trim() !== "" || action !== "all";

  const fetchPage = React.useCallback(
    async (cursor?: { cursor: number; before: string }) => {
      const out = await api.adminAudit({
        scope: "user",
        query: query.trim(),
        action: action === "all" ? "" : action,
        before: cursor?.before,
        cursor: cursor?.cursor,
        limit: 50,
      });
      setEvents((current) => (cursor ? [...current, ...out.events] : out.events));
      const last = out.events[out.events.length - 1];
      setNext(out.nextCursor && last ? { cursor: out.nextCursor, before: last.occurred_at } : null);
    },
    [action, query],
  );

  React.useEffect(() => {
    let alive = true;
    const timer = window.setTimeout(() => {
      setLoading(true);
      void fetchPage()
        .catch((err) => {
          if (alive) toast.error((err as Error).message);
        })
        .finally(() => {
          if (alive) setLoading(false);
        });
    }, 200);
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [fetchPage]);

  async function refresh() {
    setLoading(true);
    try {
      await fetchPage();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoading(false);
    }
  }

  async function exportCSV() {
    setExporting(true);
    try {
      const out = await api.adminAuditExport({
        scope: "user",
        query: query.trim(),
        action: action === "all" ? "" : action,
      });
      if (out.truncated) {
        toast.warning(t("Export truncated to {count} events", { count: out.exported }));
      } else {
        toast.success(t("Exported {count} events", { count: out.exported }));
      }
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setExporting(false);
    }
  }

  async function loadMore() {
    if (!next || loadingMore) return;
    setLoadingMore(true);
    try {
      await fetchPage(next);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoadingMore(false);
    }
  }

  return (
    <div className="flex w-full flex-col gap-4 md:gap-5">
      <div className="flex items-start gap-2.5 rounded-lg border bg-muted/20 px-3 py-2.5 text-muted-foreground text-xs leading-relaxed">
        <ShieldCheck className="mt-0.5 size-4 shrink-0 text-primary" />
        <span>
          {t(
            "Shows account creation, role, status, password and session changes. Sign-ins are listed under Login audit.",
          )}
        </span>
      </div>

      <Card className="overflow-hidden">
        <CardHeader className="gap-0 border-b bg-muted/20 px-4 py-3">
          <div className="flex flex-col gap-3 xl:flex-row xl:items-center">
            <div className="relative min-w-0 flex-1 xl:max-w-md">
              <Search className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t("Search operator or account")}
                className="bg-background pl-8"
              />
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select value={action} onValueChange={setAction}>
                <SelectTrigger className="w-48 bg-background">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ACTION_FILTERS.map((filter) => (
                    <SelectItem key={filter.value} value={filter.value}>
                      {t(filter.label)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <span className="ml-auto inline-flex items-center gap-1.5 text-muted-foreground text-xs tabular-nums">
                <UserCog className="size-3.5" />
                {t("{count} changes", { count: events.length })}
              </span>
              <Button size="sm" variant="outline" onClick={() => void exportCSV()} disabled={exporting}>
                {exporting ? <RefreshCw className="size-4 animate-spin" /> : <Download className="size-4" />}
                {exporting ? t("Exporting…") : t("Export CSV")}
              </Button>
              <RefreshButton busy={loading} onClick={() => void refresh()} />
            </div>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead className="pl-4 md:pl-6">{t("Time")}</TableHead>
                <TableHead>{t("Changed by")}</TableHead>
                <TableHead>{t("Change")}</TableHead>
                <TableHead>{t("Account")}</TableHead>
                <TableHead className="pr-4 md:pr-6">{t("Details")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading &&
                events.length === 0 &&
                [0, 1, 2, 3, 4].map((i) => (
                  <TableRow key={i} className="hover:bg-transparent">
                    <TableCell className="pl-4 md:pl-6">
                      <div className="space-y-1.5">
                        <Skeleton className="h-4 w-16" />
                        <Skeleton className="h-3 w-20" />
                      </div>
                    </TableCell>
                    <TableCell>
                      <Skeleton className="h-4 w-24" />
                    </TableCell>
                    <TableCell>
                      <Skeleton className="h-5 w-28 rounded-full" />
                    </TableCell>
                    <TableCell>
                      <Skeleton className="h-4 w-24" />
                    </TableCell>
                    <TableCell className="pr-4 md:pr-6">
                      <Skeleton className="h-4 w-56" />
                    </TableCell>
                  </TableRow>
                ))}
              {events.map((event) => {
                const meta = eventMeta(event.action);
                const Icon = meta.icon;
                const occurred = new Date(event.occurred_at);
                return (
                  <TableRow key={event.id}>
                    <TableCell className="whitespace-nowrap pl-4 align-top md:pl-6">
                      <div className="font-medium tabular-nums">{occurred.toLocaleTimeString(intlLocale)}</div>
                      <div className="text-muted-foreground text-xs">{occurred.toLocaleDateString(intlLocale)}</div>
                    </TableCell>
                    <TableCell className="align-top">
                      <div className="font-medium">{event.actor_id || t("System")}</div>
                      <div className="mt-0.5 font-mono text-muted-foreground text-xs">{event.remote_addr || "—"}</div>
                    </TableCell>
                    <TableCell className="align-top">
                      <Badge variant="outline" className={cn("gap-1.5", meta.className)}>
                        <Icon className="size-3" />
                        {meta.label}
                      </Badge>
                    </TableCell>
                    <TableCell className="align-top font-medium">{event.target || "—"}</TableCell>
                    <TableCell className="pr-4 align-top md:pr-6">
                      <p className="line-clamp-2 text-muted-foreground text-xs" title={accountAuditDetailText(event)}>
                        {accountAuditDetailText(event)}
                      </p>
                    </TableCell>
                  </TableRow>
                );
              })}
              {!loading && events.length === 0 && (
                <TableRow className="hover:bg-transparent">
                  <TableCell colSpan={5} className="p-0">
                    <div className="flex flex-col items-center gap-2 px-6 py-14 text-center">
                      <span className="grid size-12 place-items-center rounded-full bg-muted text-muted-foreground">
                        <UserCog className="size-5" />
                      </span>
                      <p className="font-medium text-sm">{t("No account changes match the filters")}</p>
                      {hasFilters && (
                        <Button
                          variant="outline"
                          size="sm"
                          className="mt-1"
                          onClick={() => {
                            setQuery("");
                            setAction("all");
                          }}
                        >
                          {t("Clear filters")}
                        </Button>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
          {next && (
            <div className="border-t p-3">
              <Button variant="outline" className="w-full" onClick={() => void loadMore()} disabled={loadingMore}>
                {loadingMore ? <RefreshCw className="size-4 animate-spin" /> : <ChevronDown className="size-4" />}
                {loadingMore ? t("Loading…") : t("Load more")}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
