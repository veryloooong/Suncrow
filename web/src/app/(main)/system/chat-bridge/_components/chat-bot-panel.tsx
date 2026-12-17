"use client";

import * as React from "react";

import { Link2, PlugZapIcon, RefreshCw, SaveIcon, ShieldCheck, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { AdminUserSummary, ChatBridgeStatus, ChatBridgeUserLink } from "@/lib/types";

import { chatBridgePageReducer, initialChatBridgePageState } from "../_state/chat-bridge-page.reducer";

// v1 ships one transport. The panel is written against the kind so a second chat app only needs
// its own fields here; the backend is already transport-agnostic.
const KIND = "telegram";
// How often the live status ("bot online") is refreshed while the panel is open.
const STATUS_POLL_MS = 5000;

function parseIDs(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function StatusBadge({ status }: { status: ChatBridgeStatus }) {
  switch (status.state) {
    case "online":
      return <Badge>{t("Online")}</Badge>;
    case "connecting":
      return <Badge variant="secondary">{t("Connecting")}</Badge>;
    case "error":
      return <Badge variant="destructive">{t("Error")}</Badge>;
    default:
      return <Badge variant="outline">{t("Off")}</Badge>;
  }
}

function canApproveRole(role: string) {
  return role === "admin" || role === "operator";
}

function roleLabel(role: string) {
  if (role === "admin") return t("Administrator");
  if (role === "viewer") return t("Viewer");
  return t("Operator");
}

function approverAvailabilityNote(user: AdminUserSummary) {
  if (user.disabled_at) return t("Disabled");
  if (!canApproveRole(user.role)) return t("Cannot approve");
  return "";
}

function LinkApprovalBadge({ item }: { item: ChatBridgeUserLink }) {
  if (!item.user_id) return <Badge variant="outline">{t("Not linked")}</Badge>;
  if (item.can_approve) return <Badge variant="secondary">{t("Enabled")}</Badge>;
  return <Badge variant="destructive">{t("Cannot approve")}</Badge>;
}

function ApproverSelect({
  value,
  users,
  disabled,
  onValueChange,
}: {
  value: string;
  users: AdminUserSummary[];
  disabled?: boolean;
  onValueChange: (value: string) => void;
}) {
  return (
    <Select value={value} onValueChange={onValueChange} disabled={disabled}>
      <SelectTrigger className="w-full bg-background sm:w-[230px]">
        <SelectValue placeholder={t("Select a Suncrow user")} />
      </SelectTrigger>
      <SelectContent>
        {users.map((user) => {
          const available = !user.disabled_at && canApproveRole(user.role);
          const note = approverAvailabilityNote(user);
          return (
            <SelectItem key={user.id} value={String(user.id)} disabled={!available}>
              {user.username}
              {user.display_name ? ` · ${user.display_name}` : ""} · {roleLabel(user.role)}
              {note ? ` · ${note}` : ""}
            </SelectItem>
          );
        })}
      </SelectContent>
    </Select>
  );
}

// The bot configuration without a page heading, so it can live both in its own legacy route
// and as a tab of the merged notifications page.
export function ChatBotPanel() {
  const [state, dispatch] = React.useReducer(chatBridgePageReducer, initialChatBridgePageState);
  const { bridge, form, loaded } = state;
  const saving = state.requests.save.pending;
  const testing = state.requests.test.pending;
  const [links, setLinks] = React.useState<ChatBridgeUserLink[]>([]);
  const [approvalUsers, setApprovalUsers] = React.useState<AdminUserSummary[]>([]);
  const [linksLoading, setLinksLoading] = React.useState(true);
  const [linkBusy, setLinkBusy] = React.useState<string | null>(null);
  const [newChatUserID, setNewChatUserID] = React.useState("");
  const [newLinkUserID, setNewLinkUserID] = React.useState("");

  const load = React.useCallback(async (resetForm: boolean) => {
    const list = await api.chatBridges();
    const b = list.find((x) => x.kind === KIND);
    dispatch({ type: "bridgeLoaded", bridge: b, resetForm });
  }, []);

  const loadLinks = React.useCallback(async () => {
    setLinksLoading(true);
    try {
      setLinks(await api.chatBridgeLinks(KIND));
    } catch (e) {
      toast.error(t("Failed to load approval identities: {error}", { error: (e as Error).message }));
    } finally {
      setLinksLoading(false);
    }
  }, []);

  const loadApprovalUsers = React.useCallback(async () => {
    try {
      const out = await api.adminUsers({ limit: 200 });
      setApprovalUsers(out.users);
    } catch (e) {
      toast.error(t("Failed to load Suncrow users: {error}", { error: (e as Error).message }));
    }
  }, []);

  React.useEffect(() => {
    load(true).catch((e) =>
      toast.error(t("Failed to load the chat bot settings: {error}", { error: (e as Error).message })),
    );
    void loadLinks();
    void loadApprovalUsers();
    // Only the status is refreshed; the form keeps what the operator is typing.
    const id = window.setInterval(() => {
      load(false).catch(() => {
        // A missed refresh is retried on the next tick; the status card keeps its last value.
      });
    }, STATUS_POLL_MS);
    return () => window.clearInterval(id);
  }, [load, loadLinks, loadApprovalUsers]);

  const storedToken = typeof bridge?.config.bot_token === "string" ? bridge.config.bot_token : "";

  async function save() {
    const config: Record<string, unknown> = { base_url: form.baseURL.trim() };
    // An empty token field keeps the stored token: the masked value tells the server "unchanged".
    config.bot_token = form.token.trim() || storedToken;
    dispatch({ type: "request/started", key: "save" });
    try {
      const saved = await api.chatBridgeSave(KIND, {
        enabled: form.enabled,
        config,
        allowed_chats: parseIDs(form.chats),
        allowed_users: parseIDs(form.users),
        share_text: form.shareText,
      });
      dispatch({ type: "bridgeSaved", bridge: saved });
      void loadLinks();
      toast.success(t("Saved"));
    } catch (e) {
      toast.error(t("Save failed: {error}", { error: (e as Error).message }));
    } finally {
      dispatch({ type: "request/finished", key: "save" });
    }
  }

  async function bindUser(chatUserID: string, rawUserID: string) {
    const chatID = chatUserID.trim();
    const userID = Number(rawUserID);
    if (!chatID) {
      toast.error(t("Enter a chat user ID first."));
      return;
    }
    if (!Number.isInteger(userID) || userID <= 0) {
      toast.error(t("Select a Suncrow user first."));
      return;
    }
    setLinkBusy(chatID);
    try {
      const saved = await api.chatBridgeLinkSet(KIND, chatID, userID);
      setLinks((current) => {
        const exists = current.some((item) => item.chat_user_id === saved.chat_user_id);
        return exists
          ? current.map((item) => (item.chat_user_id === saved.chat_user_id ? saved : item))
          : [...current, saved];
      });
      setNewChatUserID("");
      setNewLinkUserID("");
      toast.success(t("Chat identity linked"));
    } catch (e) {
      toast.error(t("Link failed: {error}", { error: (e as Error).message }));
    } finally {
      setLinkBusy(null);
    }
  }

  async function unlinkUser(chatUserID: string) {
    if (!window.confirm(t("Unlink this chat user from its Suncrow account?"))) return;
    setLinkBusy(chatUserID);
    try {
      await api.chatBridgeLinkDelete(KIND, chatUserID);
      setLinks((current) =>
        current.flatMap((item) => {
          if (item.chat_user_id !== chatUserID) return [item];
          return item.in_allowlist ? [{ chat_user_id: item.chat_user_id, in_allowlist: true, can_approve: false }] : [];
        }),
      );
      toast.success(t("Chat identity unlinked"));
    } catch (e) {
      toast.error(t("Unlink failed: {error}", { error: (e as Error).message }));
    } finally {
      setLinkBusy(null);
    }
  }

  async function test() {
    dispatch({ type: "request/started", key: "test" });
    try {
      const r = await api.chatBridgeTest(KIND);
      toast.success(t("Connected to @{bot} in {ms} ms", { bot: r.bot.username, ms: String(r.latency_ms) }));
    } catch (e) {
      toast.error(t("Connection test failed: {error}", { error: (e as Error).message }));
    } finally {
      dispatch({ type: "request/finished", key: "test" });
    }
  }

  const status: ChatBridgeStatus = bridge?.status ?? { state: "off" };
  const chats = parseIDs(form.chats);
  const chatCount = chats.length;
  // Telegram group and supergroup IDs are negative; private chats are the user's own positive ID.
  const groupAllowed = chats.some((id) => id.startsWith("-"));
  const userCount = parseIDs(form.users).length;

  return (
    <div className="grid gap-4">
      <Card className="gap-3">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            {t("Status")}
            <StatusBadge status={status} />
          </CardTitle>
        </CardHeader>
        <CardContent className="grid gap-1 text-sm">
          {status.bot && (
            <p>
              {t("Bot")}: <span className="font-mono">@{status.bot.username}</span>
            </p>
          )}
          {status.state === "off" && (
            <p className="text-muted-foreground">{t("The bot is off. Enter a token and switch it on.")}</p>
          )}
          {status.last_poll_at && (
            <p className="text-muted-foreground">
              {t("Last poll: {time}", { time: new Date(status.last_poll_at).toLocaleString() })}
            </p>
          )}
          {status.state === "error" && status.last_error && (
            <p className="break-words text-destructive">{status.last_error}</p>
          )}
        </CardContent>
      </Card>

      <Card className="gap-3">
        <CardHeader>
          <CardTitle className="text-base">Telegram</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-5">
          <div className="flex items-center gap-3">
            <Switch
              id="cb-enabled"
              checked={form.enabled}
              disabled={!loaded}
              onCheckedChange={(v) => dispatch({ type: "formChanged", patch: { enabled: v } })}
            />
            <Label htmlFor="cb-enabled">{t("Enabled")}</Label>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="cb-token">{t("Bot token")}</Label>
            <Input
              id="cb-token"
              type="password"
              autoComplete="off"
              placeholder={
                storedToken
                  ? t("Stored ({hint}); leave empty to keep it", {
                      hint: storedToken.replace(/^__masked__:?/, "") || "…",
                    })
                  : "123456789:AA…"
              }
              value={form.token}
              onChange={(e) => dispatch({ type: "formChanged", patch: { token: e.target.value } })}
            />
            <p className="text-muted-foreground text-xs">
              {t(
                "Create a bot with @BotFather and paste its token. Give Suncrow its own bot: a token used by another poller or a webhook cannot be shared.",
              )}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="cb-chats">{t("Allowed chat IDs")}</Label>
            <Textarea
              id="cb-chats"
              rows={4}
              className="font-mono"
              placeholder={"123456789\n-1001234567890"}
              value={form.chats}
              onChange={(e) => dispatch({ type: "formChanged", patch: { chats: e.target.value } })}
            />
            <p className="text-muted-foreground text-xs">
              {t(
                "One per line. To find a chat ID, message the bot from that chat: its refusal names the chat ID. In a group, only the allowed users below can use the bot.",
              )}
            </p>
            {form.enabled && chatCount === 0 && (
              <p className="text-amber-600 text-xs dark:text-amber-400">
                {t(
                  "No chat is allowed yet: the bot refuses every chat and replies with its chat ID. Add your chat ID here to start using it.",
                )}
              </p>
            )}
          </div>

          <div className="grid gap-2">
            <Label htmlFor="cb-users">{t("Allowed user IDs (groups)")}</Label>
            <Textarea
              id="cb-users"
              rows={3}
              className="font-mono"
              placeholder={"123456789"}
              value={form.users}
              onChange={(e) => dispatch({ type: "formChanged", patch: { users: e.target.value } })}
            />
            <p className="text-muted-foreground text-xs">
              {t(
                "One per line. Needed only for groups: these users can give the bot commands in every allowed group. Every member of an allowed group still sees what the bot sends there. A member who is refused gets their user ID in the refusal.",
              )}
            </p>
            {form.enabled && groupAllowed && userCount === 0 && (
              <p className="text-amber-600 text-xs dark:text-amber-400">
                {t("A group is allowed but no user is: the bot refuses every member of that group.")}
              </p>
            )}
          </div>

          <div className="grid gap-2">
            <div className="flex items-center gap-3">
              <Switch
                id="cb-share"
                checked={form.shareText}
                disabled={!loaded}
                onCheckedChange={(v) => dispatch({ type: "formChanged", patch: { shareText: v } })}
              />
              <Label htmlFor="cb-share">{t("Send text excerpts")}</Label>
            </div>
            <p className="text-muted-foreground text-xs">
              {t(
                "Off: answers of the main agent are announced with a link, and unnamed tasks are listed as (unnamed). On: the bot also sends filtered excerpts of what agents and operators wrote. The filter masks common credential shapes but cannot catch every one.",
              )}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="cb-base">{t("API URL (optional)")}</Label>
            <Input
              id="cb-base"
              placeholder="https://api.telegram.org"
              value={form.baseURL}
              onChange={(e) => dispatch({ type: "formChanged", patch: { baseURL: e.target.value } })}
            />
            <p className="text-muted-foreground text-xs">
              {t("Only for a self-hosted Bot API server or a relay. Changing it requires entering the token again.")}
            </p>
          </div>

          <div className="flex flex-wrap gap-2">
            <Button onClick={save} disabled={!loaded || saving}>
              <SaveIcon />
              {saving ? t("Saving…") : t("Save")}
            </Button>
            <Button variant="outline" onClick={test} disabled={!bridge?.configured || testing}>
              <PlugZapIcon />
              {testing ? t("Testing…") : t("Test connection")}
            </Button>
          </div>
          <p className="text-muted-foreground text-xs">
            {t(
              "Commands: /tasks, /task <id>, /pause, /resume, /findings. Any other message goes to the main agent of the chat's selected task, in the same conversation as the web chat, and the chat is told when it answers.",
            )}
          </p>
          <p className="text-muted-foreground text-xs">
            {t(
              "Approval requests of a chat's selected task are sent there with Allow and Block buttons. Each button works once, only in that chat, and expires after 30 minutes.",
            )}
          </p>
          <p className="text-muted-foreground text-xs">
            {t(
              "The bot uses long polling, so Suncrow opens no inbound port. Messages it sends contain summaries and links, never evidence bodies or credentials.",
            )}{" "}
            {t("Links use the Link-back URL from the notification settings.")}
          </p>
        </CardContent>
      </Card>

      <Card className="gap-3">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <ShieldCheck className="size-4" />
            {t("Approval identities")}
          </CardTitle>
        </CardHeader>
        <CardContent className="grid gap-4">
          <p className="text-muted-foreground text-xs leading-relaxed">
            {t(
              "Chat users who press Allow or Block must be linked to an enabled Suncrow user with task approval permission. Unlinked chat users can still use non-approval commands.",
            )}
          </p>

          {linksLoading && links.length === 0 && <Skeleton className="h-16 w-full" />}
          {!linksLoading && links.length === 0 && (
            <p className="rounded-lg border border-dashed bg-muted/20 px-3 py-2 text-muted-foreground text-xs">
              {t("No chat identities yet. Add an allowed user above or link a chat user ID below.")}
            </p>
          )}
          {links.length > 0 && (
            <div className="grid gap-2">
              <div className="flex justify-end">
                <Button size="sm" variant="ghost" onClick={() => void loadLinks()} disabled={linksLoading}>
                  <RefreshCw className={linksLoading ? "size-4 animate-spin" : "size-4"} />
                  {t("Refresh")}
                </Button>
              </div>
              {links.map((item) => (
                <div
                  key={item.chat_user_id}
                  className="flex flex-col gap-3 rounded-lg border p-3 sm:flex-row sm:items-center sm:justify-between"
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="font-mono text-xs">{item.chat_user_id}</code>
                      <LinkApprovalBadge item={item} />
                    </div>
                    {item.user_id && (
                      <p className="mt-1 truncate text-muted-foreground text-xs">
                        {item.username}
                        {item.display_name ? ` · ${item.display_name}` : ""} · {roleLabel(item.role ?? "viewer")}
                      </p>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <ApproverSelect
                      value={item.user_id ? String(item.user_id) : ""}
                      users={approvalUsers}
                      disabled={linkBusy === item.chat_user_id || approvalUsers.length === 0}
                      onValueChange={(value) => void bindUser(item.chat_user_id, value)}
                    />
                    {item.user_id && (
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={linkBusy === item.chat_user_id}
                        onClick={() => void unlinkUser(item.chat_user_id)}
                      >
                        <Trash2 className="size-4" />
                        {t("Unlink")}
                      </Button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}

          <form
            className="grid gap-2 rounded-lg border bg-muted/10 p-3"
            onSubmit={(e) => {
              e.preventDefault();
              void bindUser(newChatUserID, newLinkUserID);
            }}
          >
            <div className="flex items-center gap-2 text-sm">
              <Link2 className="size-4 text-muted-foreground" />
              <span className="font-medium">{t("Link user")}</span>
            </div>
            <div className="flex flex-col gap-2 sm:flex-row">
              <Input
                aria-label={t("Chat user ID")}
                placeholder={t("Chat user ID")}
                className="font-mono sm:max-w-48"
                value={newChatUserID}
                onChange={(e) => setNewChatUserID(e.target.value)}
              />
              <ApproverSelect
                value={newLinkUserID}
                users={approvalUsers}
                disabled={approvalUsers.length === 0}
                onValueChange={setNewLinkUserID}
              />
              <Button
                type="submit"
                variant="outline"
                disabled={!newChatUserID.trim() || !newLinkUserID || linkBusy !== null}
              >
                <Link2 className="size-4" />
                {t("Link user")}
              </Button>
            </div>
            <p className="text-muted-foreground text-xs">{t("Use /whoami in the chat to get the chat user ID.")}</p>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
