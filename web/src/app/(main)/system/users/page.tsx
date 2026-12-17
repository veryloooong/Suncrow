"use client";

import * as React from "react";

import {
  ArrowUpRight,
  ChevronDown,
  History,
  KeyRound,
  Link2,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Trash2,
  UserCog,
  UserRoundX,
  Users,
} from "lucide-react";
import { toast } from "sonner";

import { PageHeader } from "@/components/page-header";
import { RefreshButton } from "@/components/refresh-button";
import { RequirePermission } from "@/components/require-permission";
import { StatCard } from "@/components/stat-card";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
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
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useCurrentUser } from "@/hooks/use-current-user";
import { useQueryState } from "@/hooks/use-query-state";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import { updateQuery } from "@/lib/navigation";
import type { AdminUserSummary, User, UserAuditEvent, UserIdentity, UserRole, UserSession } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

import { AccountChangesPanel } from "./_components/account-changes-panel";
import { LoginAuditPanel } from "./_components/login-audit-panel";
import { summarizeUsers } from "./_state/user-management-view";

const TABS = ["users", "changes", "audit"] as const;
type UsersTab = (typeof TABS)[number];

function roleLabel(role: string) {
  if (role === "admin") return t("Administrator");
  if (role === "viewer") return t("Viewer");
  return t("Operator");
}

function time(value?: string | null) {
  return value ? new Date(value).toLocaleString(intlLocale) : t("Never");
}

function initials(user: Pick<User, "display_name" | "username">) {
  const source = (user.display_name || user.username).trim();
  const parts = source.split(/\s+/).filter(Boolean);
  if (parts.length > 1) return (parts[0][0] + parts[1][0]).toUpperCase();
  return Array.from(source).slice(0, 2).join("").toUpperCase() || "?";
}

export default function UsersPage() {
  const currentUser = useCurrentUser();
  const [tab, setTab] = useQueryState("tab", "users", TABS);
  const [auditQuery] = useQueryState("query", "");
  const activeTab = tab as UsersTab;

  const [users, setUsers] = React.useState<AdminUserSummary[]>([]);
  const [query, setQuery] = React.useState("");
  const [role, setRole] = React.useState("all");
  const [status, setStatus] = React.useState("all");
  const [loading, setLoading] = React.useState(true);
  const [loadingMore, setLoadingMore] = React.useState(false);
  const [nextCursor, setNextCursor] = React.useState(0);
  const [breakGlassUser, setBreakGlassUser] = React.useState<AdminUserSummary | null>(null);

  const [createOpen, setCreateOpen] = React.useState(false);
  const [newUsername, setNewUsername] = React.useState("");
  const [newDisplayName, setNewDisplayName] = React.useState("");
  const [newEmail, setNewEmail] = React.useState("");
  const [newRole, setNewRole] = React.useState<UserRole>("operator");
  const [creating, setCreating] = React.useState(false);
  const [tempPassword, setTempPassword] = React.useState("");

  const [selected, setSelected] = React.useState<User | null>(null);
  const [detailOpen, setDetailOpen] = React.useState(false);
  const [detailName, setDetailName] = React.useState("");
  const [detailEmail, setDetailEmail] = React.useState("");
  const [detailRole, setDetailRole] = React.useState<UserRole>("operator");
  const [sessions, setSessions] = React.useState<UserSession[]>([]);
  const [revokingAllSessions, setRevokingAllSessions] = React.useState(false);
  const [identities, setIdentities] = React.useState<UserIdentity[]>([]);
  const [microsoftProviderID, setMicrosoftProviderID] = React.useState("");
  const [identitySubject, setIdentitySubject] = React.useState("");
  const [linkingIdentity, setLinkingIdentity] = React.useState(false);
  const [audit, setAudit] = React.useState<UserAuditEvent[]>([]);

  const hasFilters = query.trim() !== "" || role !== "all" || status !== "all";
  const summary = summarizeUsers(users);
  const breakGlass = users.find((u) => u.is_break_glass) ?? breakGlassUser;
  const editingSelf = Boolean(selected && String(selected.id) === currentUser.id);

  function clearFilters() {
    setQuery("");
    setRole("all");
    setStatus("all");
  }

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const out = await api.adminUsers({
        query: query.trim(),
        role: role === "all" ? "" : role,
        status: status === "all" ? "" : status,
        limit: 50,
      });
      setUsers(out.users);
      setNextCursor(out.nextCursor);
      const nextBreakGlass = out.users.find((u) => u.is_break_glass);
      if (nextBreakGlass) setBreakGlassUser(nextBreakGlass);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, [query, role, status]);

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const out = await api.adminUsers({
        query: query.trim(),
        role: role === "all" ? "" : role,
        status: status === "all" ? "" : status,
        cursor: nextCursor,
        limit: 50,
      });
      setUsers((current) => {
        const seen = new Set(current.map((user) => user.id));
        return [...current, ...out.users.filter((user) => !seen.has(user.id))];
      });
      setNextCursor(out.nextCursor);
      const nextBreakGlass = out.users.find((u) => u.is_break_glass);
      if (nextBreakGlass) setBreakGlassUser(nextBreakGlass);
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLoadingMore(false);
    }
  }

  React.useEffect(() => {
    if (activeTab !== "users") return;
    const timer = window.setTimeout(() => void load(), 200);
    return () => window.clearTimeout(timer);
  }, [activeTab, load]);

  async function openUser(id: number) {
    try {
      const [detail, list] = await Promise.all([api.adminUser(id), api.adminUserSessions(id)]);
      setSelected(detail.user);
      setDetailName(detail.user.display_name);
      setDetailEmail(detail.user.email ?? "");
      setDetailRole(detail.user.role);
      setSessions(list);
      setIdentities(detail.identities);
      setMicrosoftProviderID(detail.microsoft_provider_id ?? "");
      setIdentitySubject("");
      setDetailOpen(true);
      const auditPage = await api.adminAudit({ target: detail.user.username, limit: 20 });
      setAudit(auditPage.events);
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  async function createUser(e: React.FormEvent) {
    e.preventDefault();
    setCreating(true);
    try {
      const out = await api.adminCreateUser({
        username: newUsername.trim(),
        display_name: newDisplayName.trim(),
        email: newEmail.trim() || undefined,
        role: newRole,
      });
      setCreateOpen(false);
      setNewUsername("");
      setNewDisplayName("");
      setNewEmail("");
      setNewRole("operator");
      setTempPassword(out.temporary_password);
      void load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setCreating(false);
    }
  }

  async function saveDetail() {
    if (!selected) return;
    try {
      const out = await api.adminUpdateUser(selected.id, {
        display_name: detailName.trim(),
        email: detailEmail.trim(),
        role: detailRole,
      });
      setSelected(out.user);
      toast.success(t("User updated"));
      void load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  async function resetPassword() {
    if (!selected) return;
    try {
      const out = await api.adminResetUserPassword(selected.id);
      setTempPassword(out.temporary_password);
      setSessions([]);
      void load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  async function toggleDisabled() {
    if (!selected) return;
    const disable = !selected.disabled_at;
    if (!window.confirm(disable ? t("Disable this user and sign out all sessions?") : t("Enable this user?"))) return;
    try {
      if (disable) await api.adminDisableUser(selected.id);
      else await api.adminEnableUser(selected.id);
      const detail = await api.adminUser(selected.id);
      setSelected(detail.user);
      setSessions(disable ? [] : await api.adminUserSessions(selected.id));
      toast.success(disable ? t("User disabled") : t("User enabled"));
      void load();
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  async function revokeSession(sid: string) {
    if (!selected) return;
    try {
      await api.adminRevokeUserSession(selected.id, sid);
      setSessions((prev) => prev.filter((s) => s.id !== sid));
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  async function revokeAllSessions() {
    if (!selected || sessions.length === 0) return;
    if (!window.confirm(t("Revoke all active sessions for this user?"))) return;
    setRevokingAllSessions(true);
    try {
      await api.adminRevokeUserSessions(selected.id);
      setSessions([]);
      toast.success(t("All sessions revoked"));
      void load();
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setRevokingAllSessions(false);
    }
  }

  async function linkIdentity(e: React.FormEvent) {
    e.preventDefault();
    if (!selected || !microsoftProviderID || !identitySubject.trim()) return;
    setLinkingIdentity(true);
    try {
      const next = await api.adminLinkUserIdentity(selected.id, {
        provider_id: microsoftProviderID,
        subject: identitySubject.trim(),
      });
      setIdentities(next);
      setIdentitySubject("");
      toast.success(t("Microsoft identity linked"));
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      setLinkingIdentity(false);
    }
  }

  async function unlinkIdentity(identity: UserIdentity) {
    if (!selected) return;
    if (!window.confirm(t("Remove this Microsoft identity from the account?"))) return;
    try {
      await api.adminUnlinkUserIdentity(selected.id, identity.id);
      setIdentities((current) => current.filter((item) => item.id !== identity.id));
      toast.success(t("Microsoft identity removed"));
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  return (
    <RequirePermission permission="user_admin">
      <div className="flex w-full flex-col gap-4 md:gap-5">
        <PageHeader
          title={t("User management")}
          description={t("Accounts, roles, sessions and authentication audit.")}
          tabs={
            <Tabs value={activeTab} onValueChange={(v) => setTab(v)}>
              <TabsList>
                <TabsTrigger value="users">
                  <Users className="size-4" />
                  {t("Users")}
                </TabsTrigger>
                <TabsTrigger value="changes">
                  <UserCog className="size-4" />
                  {t("Account changes")}
                </TabsTrigger>
                <TabsTrigger value="audit">
                  <History className="size-4" />
                  {t("Login audit")}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          }
          actions={
            activeTab === "users" ? (
              <>
                <RefreshButton busy={loading} onClick={() => void load()} />
                <Button size="sm" onClick={() => setCreateOpen(true)}>
                  <Plus className="size-4" /> {t("New user")}
                </Button>
              </>
            ) : undefined
          }
        />

        {activeTab === "changes" && <AccountChangesPanel />}
        {activeTab === "audit" && <LoginAuditPanel defaultQuery={auditQuery} />}
        {activeTab === "users" && (
          <div className="grid items-start gap-4 2xl:grid-cols-[minmax(0,1fr)_340px] 2xl:gap-5">
            <div className="flex min-w-0 flex-col gap-4 md:gap-5">
              <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
                <StatCard
                  label={t("Users")}
                  value={summary.total}
                  hint={t("In this view")}
                  icon={<Users className="size-4" />}
                  tone="primary"
                />
                <StatCard
                  label={t("Administrators")}
                  value={summary.administrators}
                  hint={t("Full access")}
                  icon={<ShieldCheck className="size-4" />}
                  tone="amber"
                />
                <StatCard
                  label={t("Disabled users")}
                  value={summary.disabled}
                  hint={t("In this view")}
                  icon={<UserRoundX className="size-4" />}
                  tone={summary.disabled > 0 ? "red" : "muted"}
                />
                <StatCard
                  label={t("Active sessions")}
                  value={summary.activeSessions}
                  hint={t("Signed in now")}
                  icon={<KeyRound className="size-4" />}
                  tone="emerald"
                />
              </div>

              <Card className="overflow-hidden">
                <CardHeader className="gap-0 border-b bg-muted/20 px-4 py-3">
                  <div className="flex flex-col gap-3 lg:flex-row lg:items-center">
                    <div className="relative min-w-0 flex-1 lg:max-w-sm">
                      <Search className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                      <Input
                        value={query}
                        onChange={(e) => setQuery(e.target.value)}
                        placeholder={t("Search username, display name or email")}
                        className="bg-background pl-8"
                      />
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <Select value={role} onValueChange={setRole}>
                        <SelectTrigger className="w-36 bg-background">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="all">{t("All roles")}</SelectItem>
                          <SelectItem value="viewer">{t("Viewer")}</SelectItem>
                          <SelectItem value="operator">{t("Operator")}</SelectItem>
                          <SelectItem value="admin">{t("Administrator")}</SelectItem>
                        </SelectContent>
                      </Select>
                      <Select value={status} onValueChange={setStatus}>
                        <SelectTrigger className="w-36 bg-background">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="all">{t("All statuses")}</SelectItem>
                          <SelectItem value="active">{t("Enabled")}</SelectItem>
                          <SelectItem value="disabled">{t("Disabled")}</SelectItem>
                        </SelectContent>
                      </Select>
                      <span className="ml-auto inline-flex items-center gap-1.5 text-muted-foreground text-xs tabular-nums">
                        <Users className="size-3.5" />
                        {t("{count} users", { count: users.length })}
                      </span>
                    </div>
                  </div>
                </CardHeader>
                <CardContent className="p-0">
                  <Table>
                    <TableHeader>
                      <TableRow className="hover:bg-transparent">
                        <TableHead className="pl-4 md:pl-6">{t("User")}</TableHead>
                        <TableHead>{t("User role")}</TableHead>
                        <TableHead>{t("Status")}</TableHead>
                        <TableHead>{t("Active sessions")}</TableHead>
                        <TableHead className="pr-4 md:pr-6">{t("Last login")}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {loading &&
                        users.length === 0 &&
                        [0, 1, 2, 3].map((i) => (
                          <TableRow key={i} className="hover:bg-transparent">
                            <TableCell className="pl-4 md:pl-6">
                              <div className="flex items-center gap-3">
                                <Skeleton className="size-9 rounded-full" />
                                <div className="space-y-1.5">
                                  <Skeleton className="h-4 w-28" />
                                  <Skeleton className="h-3 w-40" />
                                </div>
                              </div>
                            </TableCell>
                            <TableCell>
                              <Skeleton className="h-5 w-16 rounded-full" />
                            </TableCell>
                            <TableCell>
                              <Skeleton className="h-5 w-20 rounded-full" />
                            </TableCell>
                            <TableCell>
                              <Skeleton className="h-4 w-6" />
                            </TableCell>
                            <TableCell className="pr-4 md:pr-6">
                              <Skeleton className="h-4 w-32" />
                            </TableCell>
                          </TableRow>
                        ))}
                      {users.map((u) => (
                        <TableRow key={u.id} className="cursor-pointer" onClick={() => void openUser(u.id)}>
                          <TableCell className="pl-4 md:pl-6">
                            <div className="flex items-center gap-3">
                              <Avatar className="size-9">
                                <AvatarFallback className="bg-primary/10 font-semibold text-primary text-xs">
                                  {initials(u)}
                                </AvatarFallback>
                              </Avatar>
                              <div className="min-w-0">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span className="truncate font-medium">{u.display_name || u.username}</span>
                                  {u.is_break_glass && (
                                    <Badge
                                      variant="outline"
                                      className="border-amber-500/40 bg-amber-500/5 text-amber-700 dark:text-amber-400"
                                    >
                                      <ShieldCheck className="size-3" /> {t("Break-glass")}
                                    </Badge>
                                  )}
                                </div>
                                <div className="mt-0.5 truncate text-muted-foreground text-xs">
                                  {u.username}
                                  {u.email ? ` · ${u.email}` : ""}
                                </div>
                              </div>
                            </div>
                          </TableCell>
                          <TableCell>
                            <Badge variant={u.role === "admin" ? "default" : "secondary"}>{roleLabel(u.role)}</Badge>
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant="outline"
                              className={cn(
                                "gap-1.5",
                                u.disabled_at
                                  ? "border-destructive/30 bg-destructive/5 text-destructive"
                                  : "border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-400",
                              )}
                            >
                              <span
                                className={cn(
                                  "size-1.5 rounded-full",
                                  u.disabled_at ? "bg-destructive" : "bg-emerald-500",
                                )}
                              />
                              {u.disabled_at ? t("Disabled") : t("Enabled")}
                            </Badge>
                          </TableCell>
                          <TableCell>
                            <span className={cn("tabular-nums", u.active_sessions === 0 && "text-muted-foreground")}>
                              {u.active_sessions}
                            </span>
                          </TableCell>
                          <TableCell className="whitespace-nowrap pr-4 text-muted-foreground text-sm md:pr-6">
                            {time(u.last_login_at)}
                          </TableCell>
                        </TableRow>
                      ))}
                      {!loading && users.length === 0 && (
                        <TableRow className="hover:bg-transparent">
                          <TableCell colSpan={5} className="p-0">
                            <div className="flex flex-col items-center gap-2 px-6 py-14 text-center">
                              <span className="grid size-12 place-items-center rounded-full bg-muted text-muted-foreground">
                                <Users className="size-5" />
                              </span>
                              <p className="font-medium text-sm">{t("No users match the filters")}</p>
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
                  {nextCursor > 0 && (
                    <div className="border-t p-3">
                      <Button
                        variant="outline"
                        className="w-full"
                        disabled={loadingMore}
                        onClick={() => void loadMore()}
                      >
                        {loadingMore ? (
                          <RefreshCw className="size-4 animate-spin" />
                        ) : (
                          <ChevronDown className="size-4" />
                        )}
                        {loadingMore ? t("Loading…") : t("Load more")}
                      </Button>
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>

            <aside className="grid gap-4 md:grid-cols-2 2xl:grid-cols-1">
              <Card className="overflow-hidden bg-amber-500/[0.04] ring-amber-500/30">
                <CardHeader className="gap-2 pb-3">
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex items-center gap-2.5">
                      <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-amber-500/10 text-amber-600 ring-1 ring-amber-500/20 ring-inset dark:text-amber-400">
                        <ShieldCheck className="size-4" />
                      </span>
                      <div>
                        <h2 className="font-medium text-sm">{t("Emergency account")}</h2>
                        <p className="mt-0.5 text-muted-foreground text-xs">{t("Local recovery access")}</p>
                      </div>
                    </div>
                    <Badge
                      variant="outline"
                      className="border-amber-500/40 bg-amber-500/5 text-amber-700 dark:text-amber-400"
                    >
                      {t("Built-in")}
                    </Badge>
                  </div>
                </CardHeader>
                <CardContent className="grid gap-3">
                  {breakGlass ? (
                    <>
                      <button
                        type="button"
                        onClick={() => void openUser(breakGlass.id)}
                        className="flex w-full items-center gap-3 rounded-lg border bg-background/70 p-3 text-left transition-colors hover:border-amber-500/40 hover:bg-background"
                      >
                        <Avatar className="size-9">
                          <AvatarFallback className="bg-amber-500/10 font-semibold text-amber-700 text-xs dark:text-amber-400">
                            {initials(breakGlass)}
                          </AvatarFallback>
                        </Avatar>
                        <div className="min-w-0">
                          <p className="truncate font-medium text-sm">
                            {breakGlass.display_name || breakGlass.username}
                          </p>
                          <p className="truncate text-muted-foreground text-xs">{breakGlass.username}</p>
                        </div>
                        <Badge
                          variant="outline"
                          className={cn(
                            "ml-auto shrink-0 gap-1.5",
                            breakGlass.disabled_at
                              ? "border-destructive/30 bg-destructive/5 text-destructive"
                              : "border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-400",
                          )}
                        >
                          <span
                            className={cn(
                              "size-1.5 rounded-full",
                              breakGlass.disabled_at ? "bg-destructive" : "bg-emerald-500",
                            )}
                          />
                          {breakGlass.disabled_at ? t("Disabled") : t("Enabled")}
                        </Badge>
                      </button>
                      <div className="grid grid-cols-2 gap-2">
                        <div className="rounded-lg border bg-background/50 p-2.5">
                          <p className="text-[10px] text-muted-foreground uppercase tracking-wide">
                            {t("Active sessions")}
                          </p>
                          <p className="mt-1 font-semibold text-lg tabular-nums leading-none">
                            {breakGlass.active_sessions}
                          </p>
                        </div>
                        <div className="min-w-0 rounded-lg border bg-background/50 p-2.5">
                          <p className="text-[10px] text-muted-foreground uppercase tracking-wide">{t("Last login")}</p>
                          <p className="mt-1.5 truncate text-xs" title={time(breakGlass.last_login_at)}>
                            {time(breakGlass.last_login_at)}
                          </p>
                        </div>
                      </div>
                      <p className="text-muted-foreground text-xs leading-relaxed">
                        {t(
                          "Protected local recovery account. It cannot be deleted or demoted, and the last enabled one cannot be disabled.",
                        )}
                      </p>
                    </>
                  ) : (
                    <p className="text-muted-foreground text-xs leading-relaxed">
                      {loading ? t("Loading…") : t("No break-glass account is available.")}
                    </p>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <h2 className="flex items-center gap-2 font-medium text-sm">
                    <ShieldCheck className="size-4 text-muted-foreground" />
                    {t("Role model")}
                  </h2>
                </CardHeader>
                <CardContent className="grid gap-2.5">
                  <div className="rounded-lg border bg-muted/20 p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-sm">{t("Administrator")}</span>
                      <Badge>{t("Full access")}</Badge>
                    </div>
                    <p className="mt-1.5 text-muted-foreground text-xs leading-relaxed">
                      {t("System settings, user management and global approval policy.")}
                    </p>
                  </div>
                  <div className="rounded-lg border bg-muted/20 p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-sm">{t("Operator")}</span>
                      <Badge variant="secondary">{t("Task focused")}</Badge>
                    </div>
                    <p className="mt-1.5 text-muted-foreground text-xs leading-relaxed">
                      {t("Runs tasks, manages task scope and approves task-level requests.")}
                    </p>
                  </div>
                  <div className="rounded-lg border bg-muted/20 p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-sm">{t("Viewer")}</span>
                      <Badge variant="outline">{t("Read-only")}</Badge>
                    </div>
                    <p className="mt-1.5 text-muted-foreground text-xs leading-relaxed">
                      {t("Reviews tasks, findings and reports without running or changing anything.")}
                    </p>
                  </div>
                </CardContent>
              </Card>

              <Card className="md:col-span-2 2xl:col-span-1">
                <CardHeader className="pb-2">
                  <h2 className="flex items-center gap-2 font-medium text-sm">
                    <KeyRound className="size-4 text-muted-foreground" />
                    {t("Account security")}
                  </h2>
                </CardHeader>
                <CardContent>
                  <ul className="grid gap-2.5 text-muted-foreground text-xs leading-relaxed">
                    <li className="flex gap-2">
                      <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-amber-500" />
                      <span>{t("Disabling a user immediately revokes all active sessions.")}</span>
                    </li>
                    <li className="flex gap-2">
                      <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-amber-500" />
                      <span>
                        {t("A password reset also signs the user out and requires a new password at next sign-in.")}
                      </span>
                    </li>
                  </ul>
                </CardContent>
              </Card>
            </aside>
          </div>
        )}
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <form onSubmit={createUser}>
            <DialogHeader>
              <DialogTitle>{t("New user")}</DialogTitle>
              <DialogDescription>
                {t("A one-time temporary password is generated. The user must change it at first sign-in.")}
              </DialogDescription>
            </DialogHeader>
            <div className="grid gap-3 py-4">
              <div className="space-y-1.5">
                <Label htmlFor="new-username">{t("Username")}</Label>
                <Input
                  id="new-username"
                  value={newUsername}
                  onChange={(e) => setNewUsername(e.target.value)}
                  required
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="new-display">{t("Display name")}</Label>
                <Input id="new-display" value={newDisplayName} onChange={(e) => setNewDisplayName(e.target.value)} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="new-email">{t("Email")}</Label>
                <Input id="new-email" type="email" value={newEmail} onChange={(e) => setNewEmail(e.target.value)} />
              </div>
              <div className="space-y-1.5">
                <Label>{t("User role")}</Label>
                <Select value={newRole} onValueChange={(v) => setNewRole(v as UserRole)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="operator">{t("Operator")}</SelectItem>
                    <SelectItem value="viewer">{t("Viewer")}</SelectItem>
                    <SelectItem value="admin">{t("Administrator")}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
            <DialogFooter>
              <Button type="submit" disabled={creating || !newUsername.trim()}>
                {creating ? t("Creating…") : t("Create user")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Sheet open={detailOpen} onOpenChange={setDetailOpen}>
        <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
          <SheetHeader className="border-b">
            <div className="flex items-start gap-3">
              <Avatar className="size-11">
                <AvatarFallback className="bg-primary/10 font-semibold text-primary text-sm">
                  {selected ? initials(selected) : "?"}
                </AvatarFallback>
              </Avatar>
              <div className="min-w-0 flex-1">
                <SheetTitle className="truncate">{selected?.display_name || selected?.username}</SheetTitle>
                <SheetDescription className="mt-0.5 truncate">{selected?.username}</SheetDescription>
                {selected && (
                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    <Badge variant={selected.role === "admin" ? "default" : "secondary"}>
                      {roleLabel(selected.role)}
                    </Badge>
                    <Badge
                      variant="outline"
                      className={cn(
                        "gap-1.5",
                        selected.disabled_at
                          ? "border-destructive/30 bg-destructive/5 text-destructive"
                          : "border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-400",
                      )}
                    >
                      <span
                        className={cn(
                          "size-1.5 rounded-full",
                          selected.disabled_at ? "bg-destructive" : "bg-emerald-500",
                        )}
                      />
                      {selected.disabled_at ? t("Disabled") : t("Enabled")}
                    </Badge>
                    {selected.is_break_glass && (
                      <Badge
                        variant="outline"
                        className="border-amber-500/40 bg-amber-500/5 text-amber-700 dark:text-amber-400"
                      >
                        <ShieldCheck className="size-3" /> {t("Break-glass")}
                      </Badge>
                    )}
                  </div>
                )}
              </div>
            </div>
          </SheetHeader>
          {selected && (
            <div className="flex flex-col gap-6 px-4 pb-6">
              <div className="grid gap-3 rounded-xl border bg-muted/10 p-4">
                <div className="space-y-1.5">
                  <Label>{t("Display name")}</Label>
                  <Input value={detailName} onChange={(e) => setDetailName(e.target.value)} />
                </div>
                <div className="space-y-1.5">
                  <Label>{t("Email")}</Label>
                  <Input value={detailEmail} onChange={(e) => setDetailEmail(e.target.value)} />
                </div>
                <div className="space-y-1.5">
                  <Label>{t("User role")}</Label>
                  <Select value={detailRole} onValueChange={(v) => setDetailRole(v as UserRole)} disabled={editingSelf}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="operator">{t("Operator")}</SelectItem>
                      <SelectItem value="viewer">{t("Viewer")}</SelectItem>
                      <SelectItem value="admin">{t("Administrator")}</SelectItem>
                    </SelectContent>
                  </Select>
                  {editingSelf && (
                    <p className="text-muted-foreground text-xs">{t("You cannot change your own role.")}</p>
                  )}
                </div>
                <Button onClick={saveDetail}>{t("Save changes")}</Button>
              </div>

              <div className="rounded-xl border p-4">
                <h3 className="font-medium text-sm">{t("Account actions")}</h3>
                <p className="mt-1 text-muted-foreground text-xs">
                  {t("Created {created}. Last login {login}.", {
                    created: time(selected.created_at),
                    login: time(selected.last_login_at),
                  })}
                </p>
                <div className="mt-3 flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={resetPassword}>
                    <KeyRound className="size-4" /> {t("Reset password")}
                  </Button>
                  <Button
                    size="sm"
                    variant={selected.disabled_at ? "secondary" : "destructive"}
                    onClick={toggleDisabled}
                  >
                    <UserRoundX className="size-4" /> {selected.disabled_at ? t("Enable") : t("Disable")}
                  </Button>
                </div>
              </div>

              <div className="rounded-xl border p-4">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <h3 className="flex items-center gap-2 font-medium text-sm">
                      <Link2 className="size-4" />
                      {t("Microsoft Entra ID")}
                    </h3>
                    <p className="mt-1 text-muted-foreground text-xs leading-relaxed">
                      {t(
                        "Link this account to its stable Microsoft object ID (oid). Email and UPN are never used for automatic linking.",
                      )}
                    </p>
                  </div>
                  <Badge variant={identities.length > 0 ? "secondary" : "outline"}>
                    {identities.length > 0 ? t("Linked") : t("Not linked")}
                  </Badge>
                </div>

                {identities.length > 0 && (
                  <div className="mt-3 grid gap-2">
                    {identities.map((identity) => (
                      <div
                        key={identity.id}
                        className="flex items-center justify-between gap-3 rounded-lg border bg-muted/20 px-3 py-2"
                      >
                        <div className="min-w-0">
                          <p className="truncate font-medium text-xs">{identity.provider_id}</p>
                          <code className="mt-0.5 block truncate font-mono text-[11px] text-muted-foreground">
                            {identity.subject}
                          </code>
                        </div>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="shrink-0 text-muted-foreground hover:text-destructive"
                          onClick={() => void unlinkIdentity(identity)}
                        >
                          <Trash2 className="size-4" />
                          {t("Remove")}
                        </Button>
                      </div>
                    ))}
                  </div>
                )}

                {microsoftProviderID ? (
                  <form onSubmit={linkIdentity} className="mt-3 space-y-2">
                    <Label htmlFor="microsoft-object-id">{t("Microsoft object ID (oid)")}</Label>
                    <div className="flex gap-2">
                      <Input
                        id="microsoft-object-id"
                        value={identitySubject}
                        onChange={(e) => setIdentitySubject(e.target.value)}
                        placeholder={t("Paste the object ID from Entra ID")}
                        className="font-mono"
                      />
                      <Button
                        type="submit"
                        variant="outline"
                        className="shrink-0"
                        disabled={linkingIdentity || !identitySubject.trim()}
                      >
                        {linkingIdentity ? <RefreshCw className="size-4 animate-spin" /> : <Link2 className="size-4" />}
                        {t("Link identity")}
                      </Button>
                    </div>
                    <p className="break-all text-[10px] text-muted-foreground">
                      {t("Provider")}: <code>{microsoftProviderID}</code>
                    </p>
                  </form>
                ) : (
                  <p className="mt-3 rounded-lg border border-dashed bg-muted/20 px-3 py-2 text-muted-foreground text-xs">
                    {t("Configure Microsoft SSO environment variables to enable identity linking.")}
                  </p>
                )}
              </div>

              <div className="rounded-xl border p-4">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <h3 className="flex items-center gap-2 font-medium text-sm">
                    <ShieldCheck className="size-4" /> {t("Active sessions")}
                  </h3>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={sessions.length === 0 || revokingAllSessions}
                    onClick={() => void revokeAllSessions()}
                  >
                    <Trash2 className="size-4" />
                    {revokingAllSessions ? t("Revoking…") : t("Revoke all")}
                  </Button>
                </div>
                {sessions.length === 0 && <p className="text-muted-foreground text-sm">{t("No active sessions")}</p>}
                {sessions.map((session) => (
                  <div key={session.id} className="flex items-center justify-between gap-2 border-b py-2 last:border-0">
                    <div className="min-w-0 text-sm">
                      <div className="truncate">{session.user_agent || t("Unknown device")}</div>
                      <div className="text-muted-foreground text-xs">
                        {session.client_ip || t("Unknown IP")} · {time(session.last_seen_at)}
                      </div>
                    </div>
                    <Button size="sm" variant="ghost" onClick={() => revokeSession(session.id)}>
                      {t("Revoke")}
                    </Button>
                  </div>
                ))}
              </div>

              <div className="rounded-xl border p-4">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <h3 className="font-medium text-sm">{t("Recent activity")}</h3>
                  <button
                    type="button"
                    onClick={() => {
                      updateQuery({ tab: "audit", query: selected.username });
                      setDetailOpen(false);
                    }}
                    className="inline-flex items-center gap-1 text-primary text-xs hover:underline"
                  >
                    {t("View all sign-in records")}
                    <ArrowUpRight className="size-3.5" />
                  </button>
                </div>
                {audit.length === 0 && <p className="text-muted-foreground text-sm">{t("No activity recorded")}</p>}
                {audit.map((event) => (
                  <div
                    key={event.id}
                    className="flex items-center justify-between gap-2 border-b py-1.5 text-sm last:border-0"
                  >
                    <span>{event.action}</span>
                    <span className="text-muted-foreground text-xs">{time(event.occurred_at)}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </SheetContent>
      </Sheet>

      <Dialog open={Boolean(tempPassword)} onOpenChange={(open) => !open && setTempPassword("")}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Temporary password")}</DialogTitle>
            <DialogDescription>
              {t("This password is shown once. Share it securely; the user must change it at next sign-in.")}
            </DialogDescription>
          </DialogHeader>
          <div className="flex items-center gap-2 py-4">
            <Input readOnly value={tempPassword} className="font-mono" />
            <Button
              variant="outline"
              onClick={async () => {
                if (await copyText(tempPassword)) toast.success(t("Copied"));
                else toast.error(t("Copy failed; select the content manually to copy"));
              }}
            >
              {t("Copy")}
            </Button>
          </div>
          <DialogFooter>
            <Button onClick={() => setTempPassword("")}>{t("Done")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </RequirePermission>
  );
}
