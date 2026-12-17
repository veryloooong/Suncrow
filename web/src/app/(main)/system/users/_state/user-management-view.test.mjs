import {
  accountAuditDetailText,
  accountAuditRoleName,
  authMethodLabel,
  loginAuditDetailText,
  loginAuditRangeSince,
  summarizeUsers,
} from "./user-management-view.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("summarizeUsers counts administrators, disabled accounts and active sessions", () => {
  const summary = summarizeUsers([
    { role: "admin", disabled_at: null, active_sessions: 2 },
    { role: "operator", disabled_at: "2026-12-01T00:00:00Z", active_sessions: 0 },
    { role: "viewer", disabled_at: null, active_sessions: 1 },
  ]);
  assert.deepEqual(summary, { total: 3, administrators: 1, disabled: 1, activeSessions: 3 });
});

test("loginAuditRangeSince uses a fixed clock and returns an open range for all time", () => {
  const now = Date.parse("2026-12-16T12:00:00.000Z");
  assert.equal(loginAuditRangeSince("24h", now), "2026-12-15T12:00:00.000Z");
  assert.equal(loginAuditRangeSince("7d", now), "2026-12-09T12:00:00.000Z");
  assert.equal(loginAuditRangeSince("all", now), undefined);
});

test("authMethodLabel distinguishes Microsoft OIDC from password login", () => {
  assert.equal(authMethodLabel({ method: "oidc", provider: "microsoft" }), "Microsoft Entra ID");
  assert.equal(authMethodLabel({ method: "password" }), "Password");
  assert.equal(authMethodLabel({ method: "oidc", provider: "other" }), "");
  assert.equal(authMethodLabel(undefined), "");
});

test("loginAuditDetailText prefers failure reason, then method and user agent", () => {
  assert.equal(
    loginAuditDetailText({ action: "auth.login_failed", after: { reason: "invalid_credentials" } }),
    "Incorrect username or password",
  );
  assert.equal(
    loginAuditDetailText({
      action: "auth.login",
      after: { method: "oidc", provider: "microsoft", user_agent: " Edge/1 " },
    }),
    "Microsoft Entra ID · Edge/1",
  );
  assert.equal(loginAuditDetailText({ action: "auth.logout", after: { user_agent: "Firefox/1" } }), "Firefox/1");
  assert.equal(loginAuditDetailText({ action: "auth.logout" }), "No additional details");
});

test("accountAuditDetailText renders lifecycle changes with role names and counts", () => {
  assert.equal(accountAuditRoleName("viewer"), "Viewer");
  assert.equal(accountAuditRoleName("unknown"), "unknown");
  assert.equal(accountAuditRoleName(null), "—");

  assert.equal(
    accountAuditDetailText({ action: "user.create", after: { role: "operator" } }),
    "Created with the Operator role.",
  );
  assert.equal(
    accountAuditDetailText({ action: "user.role_change", before: "operator", after: "viewer" }),
    "Role changed to Viewer.",
  );
  assert.equal(
    accountAuditDetailText({
      action: "user.update",
      before: { display_name: "Alice", email: "a@example.com", role: "operator" },
      after: { display_name: "Alice B", email: "a@example.com", role: "admin" },
    }),
    "Display name · Role: Operator to Administrator",
  );
  assert.equal(
    accountAuditDetailText({ action: "user.sessions_revoke_others", after: { revoked: 2 } }),
    "Revoked 2 sessions.",
  );
  assert.equal(accountAuditDetailText({ action: "user.unknown" }), "Account settings were updated.");
});
