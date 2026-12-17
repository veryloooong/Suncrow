"use client";

import * as React from "react";

import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  Download,
  Globe2,
  KeyRound,
  LogIn,
  LogOut,
  RefreshCw,
  Search,
  ShieldAlert,
  XCircle,
} from "lucide-react";
import { toast } from "sonner";

import { RefreshButton } from "@/components/refresh-button";
import { StatCard } from "@/components/stat-card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import type { AuthAuditSummary, UserAuditEvent } from "@/lib/types";
import { cn } from "@/lib/utils";

import { type LoginAuditRange, loginAuditDetailText, loginAuditRangeSince } from "../_state/user-management-view";

type ResultFilter = "all" | "success" | "failure" | "logout" | "password";

const EMPTY_SUMMARY: AuthAuditSummary = { sign_ins: 0, failures: 0, unique_ips: 0 };

function eventMeta(action: string) {
  switch (action) {
    case "auth.login":
      return {
        label: t("Signed in"),
        icon: LogIn,
        className: "border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-400",
      };
    case "auth.login_failed":
      return {
        label: t("Sign-in failed"),
        icon: XCircle,
        className: "border-destructive/30 bg-destructive/5 text-destructive",
      };
    case "auth.logout":
      return {
        label: t("Signed out"),
        icon: LogOut,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
    case "auth.password_change":
      return {
        label: t("Password changed"),
        icon: KeyRound,
        className: "border-amber-500/30 bg-amber-500/5 text-amber-700 dark:text-amber-400",
      };
    default:
      return {
        label: action,
        icon: ShieldAlert,
        className: "border-border bg-muted/40 text-muted-foreground",
      };
  }
}

export function LoginAuditPanel({ defaultQuery = "" }: { defaultQuery?: string }) {
  const [events, setEvents] = React.useState<UserAuditEvent[]>([]);
  const [summary, setSummary] = React.useState<AuthAuditSummary>(EMPTY_SUMMARY);
  const [next, setNext] = React.useState<{ cursor: number; before: string } | null>(null);
  const [query, setQuery] = React.useState(defaultQuery);
  const [ip, setIp] = React.useState("");
  const [result, setResult] = React.useState<ResultFilter>("all");
  const [range, setRange] = React.useState<LoginAuditRange>("7d");
  const [loading, setLoading] = React.useState(true);
  const [loadingMore, setLoadingMore] = React.useState(false);
  const [exporting, setExporting] = React.useState(false);

  const hasFilters = query.trim() !== "" || ip.trim() !== "" || result !== "all" || range !== "all";

  const fetchPage = React.useCallback(
    async (cursor?: { cursor: number; before: string }) => {
      const out = await api.adminAuthAudit({
        query: query.trim(),
        ip: ip.trim(),
        result: result === "all" ? "" : result,
        since: loginAuditRangeSince(range),
        before: cursor?.before,
        cursor: cursor?.cursor,
        limit: 50,
      });
      setSummary(out.summary);
      setEvents((prev) => (cursor ? [...prev, ...out.events] : out.events));
      const last = out.events[out.events.length - 1];
      setNext(out.nextCursor && last ? { cursor: out.nextCursor, before: last.occurred_at } : null);
    },
    [query, ip, result, range],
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
      const out = await api.adminAuthAuditExport({
        query: query.trim(),
        ip: ip.trim(),
        result: result === "all" ? "" : result,
        since: loginAuditRangeSince(range),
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

  function clearFilters() {
    setQuery("");
    setIp("");
    setResult("all");
    setRange("7d");
  }

  return (
    <div className="flex w-full flex-col gap-4 md:gap-5">
      <div className="grid gap-3 sm:grid-cols-3">
        <StatCard
          label={t("Successful sign-ins")}
          value={summary.sign_ins}
          hint={t("In the selected range")}
          icon={<CheckCircle2 className="size-4" />}
          tone="emerald"
        />
        <StatCard
          label={t("Failed sign-ins")}
          value={summary.failures}
          hint={t("In the selected range")}
          icon={<AlertTriangle className="size-4" />}
          tone={summary.failures > 0 ? "red" : "muted"}
        />
        <StatCard
          label={t("Unique source IPs")}
          value={summary.unique_ips}
          hint={t("Successful and failed sign-ins")}
          icon={<Globe2 className="size-4" />}
          tone="primary"
        />
      </div>

      <Card className="overflow-hidden">
        <CardHeader className="gap-0 border-b bg-muted/20 px-4 py-3">
          <div className="flex flex-col gap-3 xl:flex-row xl:items-center">
            <div className="grid min-w-0 flex-1 gap-2 sm:grid-cols-2 xl:max-w-xl">
              <div className="relative min-w-0">
                <Search className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t("Search account")}
                  className="bg-background pl-8"
                />
              </div>
              <div className="relative min-w-0">
                <Globe2 className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={ip}
                  onChange={(e) => setIp(e.target.value)}
                  placeholder={t("Filter by source IP")}
                  className="bg-background pl-8 font-mono text-xs"
                />
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select value={result} onValueChange={(v) => setResult(v as ResultFilter)}>
                <SelectTrigger className="w-40 bg-background">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("All events")}</SelectItem>
                  <SelectItem value="success">{t("Signed in")}</SelectItem>
                  <SelectItem value="failure">{t("Sign-in failed")}</SelectItem>
                  <SelectItem value="logout">{t("Signed out")}</SelectItem>
                  <SelectItem value="password">{t("Password changed")}</SelectItem>
                </SelectContent>
              </Select>
              <Select value={range} onValueChange={(v) => setRange(v as LoginAuditRange)}>
                <SelectTrigger className="w-36 bg-background">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="24h">{t("Last 24 hours")}</SelectItem>
                  <SelectItem value="7d">{t("Last 7 days")}</SelectItem>
                  <SelectItem value="all">{t("All time")}</SelectItem>
                </SelectContent>
              </Select>
              <span className="ml-auto inline-flex items-center gap-1.5 text-muted-foreground text-xs tabular-nums">
                <ShieldAlert className="size-3.5" />
                {t("{count} events", { count: events.length })}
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
                <TableHead>{t("Account")}</TableHead>
                <TableHead>{t("Event")}</TableHead>
                <TableHead>{t("Source IP")}</TableHead>
                <TableHead className="pr-4 md:pr-6">{t("Device / details")}</TableHead>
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
                      <Skeleton className="h-5 w-24 rounded-full" />
                    </TableCell>
                    <TableCell>
                      <Skeleton className="h-4 w-28" />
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
                const anonymous = event.actor_id === "anonymous";
                const account = event.target || event.actor_id || "—";
                return (
                  <TableRow key={event.id}>
                    <TableCell className="whitespace-nowrap pl-4 align-top md:pl-6">
                      <div className="font-medium tabular-nums">{occurred.toLocaleTimeString(intlLocale)}</div>
                      <div className="text-muted-foreground text-xs">{occurred.toLocaleDateString(intlLocale)}</div>
                    </TableCell>
                    <TableCell className="align-top">
                      <div className="font-medium">{account}</div>
                      {anonymous && <div className="mt-0.5 text-muted-foreground text-xs">{t("Anonymous")}</div>}
                    </TableCell>
                    <TableCell className="align-top">
                      <Badge variant="outline" className={cn("gap-1.5", meta.className)}>
                        <Icon className="size-3" />
                        {meta.label}
                      </Badge>
                    </TableCell>
                    <TableCell className="align-top">
                      <span className="font-mono text-xs">{event.remote_addr || "—"}</span>
                    </TableCell>
                    <TableCell className="pr-4 align-top md:pr-6">
                      <p className="line-clamp-2 text-muted-foreground text-xs" title={loginAuditDetailText(event)}>
                        {loginAuditDetailText(event)}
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
                        <ShieldAlert className="size-5" />
                      </span>
                      <p className="font-medium text-sm">{t("No sign-in events match the filters")}</p>
                      {hasFilters && (
                        <Button variant="outline" size="sm" className="mt-1" onClick={clearFilters}>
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
                {t("Load more")}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
