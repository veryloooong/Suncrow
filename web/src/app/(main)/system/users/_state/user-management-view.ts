import { t } from "@/i18n";
import type { AdminUserSummary, UserAuditEvent } from "@/lib/types";

export type LoginAuditRange = "24h" | "7d" | "all";

export function loginAuditRangeSince(range: LoginAuditRange, now = Date.now()): string | undefined {
  if (range === "24h") return new Date(now - 24 * 3600 * 1000).toISOString();
  if (range === "7d") return new Date(now - 7 * 24 * 3600 * 1000).toISOString();
  return undefined;
}

export function summarizeUsers(users: Pick<AdminUserSummary, "role" | "disabled_at" | "active_sessions">[]) {
  return {
    total: users.length,
    administrators: users.filter((user) => user.role === "admin").length,
    disabled: users.filter((user) => user.disabled_at).length,
    activeSessions: users.reduce((sum, user) => sum + user.active_sessions, 0),
  };
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : undefined;
}

function loginReasonText(reason: string) {
  switch (reason) {
    case "invalid_credentials":
      return t("Incorrect username or password");
    case "account_disabled":
      return t("Account disabled");
    case "password_not_set":
      return t("Password not initialized");
    default:
      return reason;
  }
}

export function authMethodLabel(after?: Record<string, unknown>) {
  if (after?.method === "oidc" && after?.provider === "microsoft") return t("Microsoft Entra ID");
  if (after?.method === "password") return t("Password");
  return "";
}

export function loginAuditDetailText(event: UserAuditEvent) {
  const after = asRecord(event.after);
  if (after && typeof after.reason === "string" && after.reason) return loginReasonText(after.reason);
  const method = authMethodLabel(after);
  const userAgent = after && typeof after.user_agent === "string" ? after.user_agent.trim() : "";
  if (method && userAgent) return `${method} · ${userAgent}`;
  if (method) return method;
  if (userAgent) return userAgent;
  return t("No additional details");
}

export function accountAuditRoleName(value: unknown) {
  if (value === "admin") return t("Administrator");
  if (value === "viewer") return t("Viewer");
  if (value === "operator") return t("Operator");
  return typeof value === "string" ? value : "—";
}

export function accountAuditDetailText(event: UserAuditEvent) {
  const before = asRecord(event.before);
  const after = asRecord(event.after);

  switch (event.action) {
    case "user.create":
      return typeof after?.role === "string"
        ? t("Created with the {role} role.", { role: accountAuditRoleName(after.role) })
        : t("Account created.");
    case "user.role_change":
      return t("Role changed to {role}.", { role: accountAuditRoleName(event.after) });
    case "user.update":
    case "user.profile_update": {
      if (!before || !after) return t("Profile or role settings were updated.");
      const changed: string[] = [];
      if (before.display_name !== after.display_name) changed.push(t("Display name"));
      if (before.email !== after.email) changed.push(t("Email"));
      if (before.role !== after.role) {
        changed.push(
          t("Role: {before} to {after}", {
            before: accountAuditRoleName(before.role),
            after: accountAuditRoleName(after.role),
          }),
        );
      }
      return changed.length > 0 ? changed.join(" · ") : t("Profile or role settings were updated.");
    }
    case "user.disable":
      return t("All active sessions were revoked.");
    case "user.reset_password":
      return t("The user must set a new password at the next sign-in.");
    case "user.session_revoke":
      return t("A sign-in session was revoked.");
    case "user.sessions_revoke_all":
    case "user.sessions_revoke_others":
      if (typeof after?.revoked === "number") {
        return t("Revoked {count} sessions.", { count: after.revoked });
      }
      return t("Sessions were revoked.");
    default:
      return t("Account settings were updated.");
  }
}
