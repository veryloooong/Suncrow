// Real backend client. /api/* is proxied to the Go backend (next.config rewrites).
// Returns the domain types in lib/types.ts. Shapes match the backend handlers;
// a few fields the backend serializes differently (e.g. created_at as a unix int)
// are passed through and formatted at the call site.

import { t } from "@/i18n";
import { ApiError, apiFetch, errorMessage, getToken } from "@/lib/api-fetch";
import type { AssetSourceRuntimeResponse } from "@/lib/asset-source-runtime";
import { clearSession } from "@/lib/auth";
import type { ChatMention } from "@/lib/chat-mentions";
import { MOCK } from "@/lib/mock/enabled";
import { mockHandle } from "@/lib/mock/handler";
import { SSEStream } from "@/lib/sse";
import type {
  AccessActionAccepted,
  AccessActionPreview,
  AccessCounts,
  AccessPlaneConfig,
  AccessProbeOutcome,
  AccessStatus,
  ActiveFindingRetest,
  Activity,
  AdminUserSummary,
  Agent,
  AgentDetail,
  AgentTrigger,
  AppStoreConnector,
  AppStoreRow,
  ArchiveBatchItem,
  Asset,
  AssetCollection,
  AssetCollectionBackfillResult,
  AssetCompletion,
  AssetFacets,
  AssetFamilyDetail,
  AssetFamilySummary,
  AssetHealth,
  AssetInterceptRule,
  AssetInterceptRuleInput,
  AssetOverview,
  AssetPlaneApplyResult,
  AssetPlaneDetail,
  AssetPlaneDHCPLeaseSnapshot,
  AssetPlaneKind,
  AssetPlaneList,
  AssetPlaneNetworkScope,
  AssetPlaneOverview,
  AssetPlaneSourceDetail,
  AssetPlaneSourceInput,
  AssetPlaneSourceRun,
  AssetPriorityBusinessImpact,
  AssetPriorityBusinessImpactHistoryEntry,
  AssetPriorityDecision,
  AssetPriorityEntry,
  AssetPriorityHistoryEntry,
  AssetProvenance,
  AssetQualityReport,
  AssetScanHistoryItem,
  AssetSourceAccount,
  AssetSourceConfig,
  AssetSourceImportResult,
  AssetSourceQuery,
  AssetSourceRefreshPlan,
  AssetSourceRun,
  AssetSourceRunDiff,
  AssetSourceRunItem,
  Audit,
  AuthAuditSummary,
  AuthMe,
  BatchCategoryItem,
  BatchControlItem,
  BuiltinScanContent,
  C2Listener,
  C2ListenerInput,
  C2Payload,
  C2PayloadInput,
  C2Provider,
  C2ProviderInput,
  C2SyncSummary,
  ChatAttachment,
  ChatBridge,
  ChatBridgeIdentity,
  ChatBridgeUserLink,
  CommandRecord,
  Company,
  CompanyAuthorization,
  CompanyAuthorizationCreate,
  CompanyScopeMutation,
  CompanyScopeRule,
  Conversation,
  ConvTokenSummary,
  CoverageAssetRefs,
  CoverageGraphData,
  DailyTokenBucket,
  DeleteTaskOptions,
  DeleteTaskResult,
  Edge,
  EvidenceBodyPreview,
  ExplorationNodePage,
  ExplorationNodeQuery,
  Finding,
  FindingAssetTree,
  FindingCase,
  FindingCaseDecision,
  FindingCaseReview,
  FindingDeepenResponse,
  FindingGroupsPage,
  FindingQuery,
  FindingReportState,
  FindingRetest,
  FindingStats,
  FindingStatus,
  FindingsPage,
  FindingTraffic,
  FindingTrafficDetail,
  FofaAccountInfo,
  ICPLookupRow,
  IntentAsset,
  InterceptApprovalFilter,
  InterceptApprovalRow,
  InterceptDetail,
  InterceptPending,
  InterceptRule,
  JudgeConfig,
  JudgeUsage,
  LLMCheckMode,
  LLMPoolStatus,
  LLMProfile,
  LLMProviderCheck,
  LLMRecordDetail,
  LLMRecordItem,
  LLMRetryOverride,
  LLMRetryPolicy,
  LLMTask,
  MCPServer,
  MCPTool,
  MissingSkill,
  ModelTokenStat,
  NotificationChannel,
  NotificationDelivery,
  NotificationFilter,
  NotificationMeta,
  PageMonitor,
  PostexAction,
  PostexActionFinding,
  PostexArtifact,
  PostexSession,
  PromptVar,
  PromptVersion,
  ProxyAccessAuditItem,
  ProxyAuditEvent,
  ProxyCoverageResponse,
  ProxyEnrollmentCommand,
  ProxyNode,
  ProxyNodeSummary,
  ProxyProbeResult,
  RiskCalendarResponse,
  SandboxPruneResult,
  SandboxStatusResponse,
  SandboxTaskRecreateResponse,
  SandboxTaskStatusResponse,
  ScanArtifact,
  ScanCandidate,
  ScanContent,
  ScanContentKind,
  ScanContentPackageResult,
  ScanContentSource,
  ScanContentSourceEntry,
  ScanContentSourceSyncSummary,
  ScanDiscoveryProvider,
  ScanEnginePack,
  ScanInstallContext,
  ScanJob,
  ScanJobAssetDiff,
  ScanNode,
  ScanNodeAutoUpgrade,
  ScanNodeCommand,
  ScanNodeEvent,
  ScanObservation,
  ScanProfile,
  ScanRegistrationToken,
  ScanSchedule,
  ScanScheduleRun,
  ScanStep,
  ScanWorkItem,
  ScopeRow,
  SessionTokenUsage,
  Settings,
  Severity,
  SharedBrowserAction,
  SharedBrowserInput,
  SharedBrowserStatus,
  SkillCall,
  SkillItem,
  SSProject,
  SSTask,
  Stats,
  TamperDryRunRequest,
  TamperDryRunResult,
  TamperHook,
  TamperHookInput,
  TamperHooksListResp,
  TamperHookVersion,
  TargetPin,
  Task,
  TaskArchive,
  TaskArchivePage,
  TaskAssetMutation,
  TaskAssetScopeMutation,
  TaskBudgetStatus,
  TaskCategory,
  TaskCategoryMode,
  TaskConstraint,
  TaskCoverageGapKind,
  TaskCredential,
  TaskCredentialInput,
  TaskExecutionBinding,
  TaskGoal,
  TaskLLMResolutions,
  TaskMode,
  TaskNode,
  TaskPreflightResult,
  TaskScopeRow,
  TaskTemplate,
  TaskVerifyResult,
  TokenTotal,
  TokenUsage,
  Tool,
  ToolEnvironment,
  ToolStat,
  TrafficAssetImportResult,
  TrafficDetail,
  TrafficEvidenceRef,
  TrafficEvidenceRole,
  TrafficHARExportMeta,
  TrafficHARImportResult,
  TrafficHost,
  TrafficReplayRequest,
  TrafficReplayResult,
  TrafficResp,
  TrafficStreamDirection,
  TrafficStreamPage,
  UsageStats,
  User,
  UserAuditEvent,
  UserIdentity,
  UserRole,
  UserSession,
  WebFingerprintExpressionPackage,
  WebFingerprintExpressionRule,
  WebFingerprintRule,
  WebShellConnection,
  WebShellConnectionInput,
  WorkspaceFile,
  WorkspaceListing,
} from "@/lib/types";

// Combined file data per attachment upload; matches maxChatUpload in server/chatupload.go.
const MAX_CHAT_UPLOAD_BYTES = 512 * 1024 * 1024;

export { ApiError, ForbiddenError } from "@/lib/api-fetch";

export const TARGET_GATE_POSTURE_REFRESH_EVENT = "suncrow:target-gate-posture-refresh";

function changesTargetGatePosture(method: string | undefined, path: string): boolean {
  if (method === "POST" && path === "/tasks") return true;
  if (method === "PATCH" && /^\/tasks\/[^/]+$/.test(path)) return true;
  if (method === "DELETE" && /^\/tasks\/[^/]+$/.test(path)) return true;
  if (method === "PATCH" && /^\/tasks\/[^/]+\/goals\/[^/]+$/.test(path)) return true;
  if (method === "POST") {
    return (
      /^\/tasks\/[^/]+\/(?:control|goals)$/.test(path) ||
      /^\/tasks\/[^/]+\/intents\/(?:[^/]+\/rerun|rerun-blocked)$/.test(path) ||
      /^\/exploration\/findings\/[^/]+\/deepen$/.test(path)
    );
  }
  return false;
}

export async function http<T>(path: string, init?: RequestInit): Promise<T> {
  if (MOCK) {
    const result = await mockHandle<T>(init?.method ?? "GET", path, init?.body ?? null);
    if (typeof window !== "undefined" && changesTargetGatePosture(init?.method, path)) {
      window.dispatchEvent(new Event(TARGET_GATE_POSTURE_REFRESH_EVENT));
    }
    return result;
  }
  const r = await apiFetch(path, {
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...(init?.headers as Record<string, string> | undefined),
    },
  });
  if (!r.ok) {
    throw new ApiError(await errorMessage(r, `${init?.method ?? "GET"} ${path}: ${r.status}`), r.status);
  }
  // The global posture banner reads the committed state immediately after task
  // changes, including the target-gate switch supplied by the task UI.
  if (typeof window !== "undefined" && changesTargetGatePosture(init?.method, path)) {
    window.dispatchEvent(new Event(TARGET_GATE_POSTURE_REFRESH_EVENT));
  }
  if (r.status === 204) return undefined as T;
  return r.json();
}

async function httpMultipart<T>(path: string, body: FormData): Promise<T> {
  const r = await apiFetch(path, { method: "POST", body });
  if (!r.ok) {
    throw new ApiError(await errorMessage(r, `POST ${path}: ${r.status}`), r.status);
  }
  if (r.status === 204) return undefined as T;
  return r.json();
}

type AdminAuditFilter = {
  scope?: string;
  query?: string;
  action?: string;
  actor?: string;
  target?: string;
  before?: string;
  cursor?: number;
  limit?: number;
};

type AdminAuthAuditFilter = {
  query?: string;
  ip?: string;
  result?: string;
  since?: string;
  before?: string;
  cursor?: number;
  limit?: number;
};

function auditFilterQuery(filter: AdminAuditFilter | AdminAuthAuditFilter): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(filter)) {
    if (v !== undefined && v !== "" && v !== 0) p.set(k, String(v));
  }
  const suffix = p.toString();
  return suffix ? `?${suffix}` : "";
}

async function downloadAuditExport(
  path: string,
  filter: AdminAuditFilter | AdminAuthAuditFilter,
  fallbackName: string,
): Promise<{ exported: number; truncated: boolean }> {
  if (MOCK) throw new Error(t("Audit export is not available in mock mode"));
  const r = await apiFetch(`${path}${auditFilterQuery(filter)}`);
  if (!r.ok) {
    let msg = String(r.status);
    try {
      const payload = (await r.json()) as { error?: unknown };
      if (typeof payload.error === "string" && payload.error.trim()) msg = payload.error.trim();
    } catch {
      // Keep the status fallback when the server did not return JSON.
    }
    throw new ApiError(t("Export failed: {error}", { error: msg }), r.status);
  }
  const blob = await r.blob();
  const disposition = r.headers.get("Content-Disposition") ?? "";
  const match = disposition.match(/filename="?([^"]+)"?/);
  const filename = match?.[1] ?? fallbackName;
  const objectUrl = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = objectUrl;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(objectUrl);
  return {
    exported: Number(r.headers.get("X-SUNCROW-Audit-Exported") ?? "0") || 0,
    truncated: r.headers.get("X-SUNCROW-Audit-Truncated") === "true",
  };
}

function fileAsDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ""));
    reader.onerror = () => reject(reader.error ?? new Error("cannot read file"));
    reader.readAsDataURL(file);
  });
}

// sseUrl builds a URL for Server-Sent Events streams.
//
// Production (static export / Docker): the Go backend serves the web UI *and* the
// SSE streams on the same port, so we default to a same-origin (relative) URL.
// This is what makes reverse-proxy deploys work: a page loaded from
// https://<domain>/ connects to https://<domain>/api/..., which the proxy forwards
// to the backend — no need to expose :8787 publicly. Hardcoding :8787 here used to
// break exactly that (https://<domain>:8787/... is unreachable when only 443 is open).
//
// Dev (next dev): SSE must NOT go through the Next.js `/api` rewrite — that proxy
// buffers the streamed response, so event frames never reach the browser (the
// EventSource opens but receives 0 messages). So in dev only we connect straight
// to the Go backend on :8787, whose CORS is open.
//
// Override either default with NEXT_PUBLIC_SSE_BASE (set it to "" to force same-origin).
// openSSE sends Authorization on both same-origin and direct development streams;
// a reusable session token never becomes part of the URL.
// mockReport returns a canned Markdown report for the demo.
function mockReport(_task?: string): string {
  return `# Suncrow Penetration Test Report — Acme Corp

## Overview
- Scope: acme.com (incl. www / admin / api / shop / vpn subdomains)
- Confirmed findings: 6 (High 3 · Medium 3 · Low 2)
- Engine mode: exploring

## Key findings
1. **[High] Default admin credentials** admin.acme.com admin/admin123 → full backend takeover.
2. **[High] SQL injection** www.acme.com/search?q= → can read the acme_prod database.
3. **[High] IDOR** api.acme.com/v1/orders?id= → can read other users' orders without authorization (incl. phone numbers/addresses).
4. **[Medium] Reflected XSS**, **exposed .git source**, **login without rate limiting**.

## Recommendations
- Enforce admin password changes + enable MFA and ban default credentials.
- Parameterize search endpoint queries and encode output.
- Add object-level authorization checks to the API (IDOR) and rotate to a strong JWT secret.

> (demo) This report is generated from mock data for UI demonstration only.`;
}

export function sseUrl(path: string): string {
  const base =
    process.env.NEXT_PUBLIC_SSE_BASE ??
    (process.env.NODE_ENV !== "production" && typeof window !== "undefined"
      ? `${window.location.protocol}//${window.location.hostname}:8787`
      : "");
  if (!base) {
    return path;
  }
  return `${base}${path}`;
}

export function openSSE(path: string): SSEStream {
  return new SSEStream(sseUrl(path), getToken, clearSession);
}

const get = <T>(p: string) => http<T>(p);
const post = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "POST", body: body ? JSON.stringify(body) : undefined });
const put = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "PUT", body: body ? JSON.stringify(body) : undefined });
const patch = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "PATCH", body: body ? JSON.stringify(body) : undefined });
const del = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "DELETE", body: body ? JSON.stringify(body) : undefined });

// Access mutating calls return structured errors (target_approval_pending,
// risk_requires_approval) that the UI must render, not just a message. Keep
// the parsed payload on ApiError.details.
async function postDetailed<T>(path: string, body: unknown, extraHeaders?: Record<string, string>): Promise<T> {
  const r = await apiFetch(path, {
    method: "POST",
    body: JSON.stringify(body),
    headers: { "Content-Type": "application/json", ...extraHeaders },
  });
  if (!r.ok) {
    const payload = (await r.json().catch(() => null)) as { error?: unknown; code?: unknown } | null;
    const message =
      payload && typeof payload.error === "string" && payload.error.trim()
        ? payload.error
        : `POST ${path}: ${r.status}`;
    const code = payload && typeof payload.code === "string" ? payload.code : undefined;
    throw new ApiError(message, r.status, code, payload);
  }
  if (r.status === 204) return undefined as T;
  return r.json();
}

// Go serializes nil slices as JSON null — coerce to [].
const arr = <T>(x: T[] | null | undefined): T[] => x ?? [];
const tq = (task?: string, sep: "?" | "&" = "?") => (task ? `${sep}task=${encodeURIComponent(task)}` : "");

function accessCompanyQuery(company?: number | null): string {
  return company && company > 0 ? `?company=${company}` : "";
}

function accessSessionQuery(params: {
  company?: number | null;
  kind?: string;
  status?: string;
  task?: number | null;
  asset?: number | null;
  provider?: number | null;
  q?: string;
  limit?: number;
  offset?: number;
}): string {
  const p = new URLSearchParams();
  if (params.company && params.company > 0) p.set("company", String(params.company));
  if (params.kind) p.set("kind", params.kind);
  if (params.status) p.set("status", params.status);
  if (params.task && params.task > 0) p.set("task", String(params.task));
  if (params.asset && params.asset > 0) p.set("asset", String(params.asset));
  if (params.provider && params.provider > 0) p.set("provider", String(params.provider));
  if (params.q?.trim()) p.set("q", params.q.trim());
  if (params.limit !== undefined) p.set("limit", String(params.limit));
  if (params.offset !== undefined) p.set("offset", String(params.offset));
  const s = p.toString();
  return s ? `?${s}` : "";
}

// findingFilterParams serializes the findings page filters into a query string. List /
// groups / asset tree / export all share this one copy; add new filters only here (the backend parses only this one too).
function findingFilterParams(q: Omit<FindingQuery, "page" | "pageSize">): URLSearchParams {
  const p = new URLSearchParams();
  if (q.severity && q.severity !== "all") p.set("severity", q.severity);
  if (q.status && q.status !== "all") p.set("status", q.status);
  if (q.reportState && q.reportState !== "all") p.set("report_state", q.reportState);
  if (q.verificationStatus && q.verificationStatus !== "all") p.set("verification_status", q.verificationStatus);
  if (q.vulnclass && q.vulnclass !== "all") p.set("vulnclass", q.vulnclass);
  if (q.task && q.task !== "all") p.set("task_id", q.task);
  if (q.query?.trim()) p.set("q", q.query.trim());
  if (q.sort) p.set("sort", q.sort);
  if (q.assetScope) p.set("asset_scope", q.assetScope);
  if (q.company) p.set("company", q.company);
  if (q.showDuplicates) p.set("include_duplicates", "1");
  return p;
}

function interceptPageQuery(page: number, size: number, filter: InterceptApprovalFilter) {
  const query = new URLSearchParams({ page: String(page), size: String(size) });
  if (filter.status) query.set("status", filter.status);
  if (filter.decision_source) query.set("decision_source", filter.decision_source);
  if (filter.decided_by) query.set("decided_by", filter.decided_by);
  return query.toString();
}

export const api = {
  // Backend application version (injected via ldflags at release, default "dev").
  // build.commit fills in the source revision for local builds, so the top bar
  // can show `dev (abc1234)` instead of a version that identifies nothing.
  // isolation: result of the startup agent isolation self-test; "degraded" shows a banner on every page.
  health: () =>
    get<{
      ok: boolean;
      service: string;
      version: string;
      build?: {
        version: string;
        commit?: string;
        go_version?: string;
        build_time?: string;
        modified?: boolean;
      };
      latest_version?: string;
      isolation?: { mode: "isolated" | "degraded"; reason?: string };
    }>("/health"),
  targetGatePosture: (signal?: AbortSignal) =>
    http<{
      ungated_unfinished_tasks: number;
      explicit_opt_out_tasks: number;
      observed_at: string;
    }>("/target-gate/posture", { signal }),

  // ---- auth ----
  authStatus: () => get<{ initialized: boolean; sso?: { microsoft?: boolean } }>("/auth/status"),
  login: (username: string, password: string, remember = false) =>
    post<{ token: string; expires_at: string; user: User; must_change_password: boolean }>("/auth/login", {
      username,
      password,
      remember,
    }),
  initPassword: (password: string, setupToken: string) =>
    post<{ token: string }>("/auth/init", { password, setup_token: setupToken }),
  exchangeSSO: (code: string) => post<{ token: string; expires_at: string }>("/auth/sso/exchange", { code }),
  changePassword: (oldPassword: string, newPassword: string) =>
    post<{ ok: boolean }>("/auth/change-password", { old_password: oldPassword, new_password: newPassword }),
  me: () => get<AuthMe>("/auth/me"),
  updateMe: (input: { display_name?: string; email?: string }) =>
    patch<{ user: User; permissions: string[] }>("/auth/me", input),
  logout: () => post<void>("/auth/logout"),
  sessions: () => get<{ sessions: UserSession[] }>("/auth/sessions").then((r) => arr(r.sessions)),
  revokeSession: (id: string) => del<void>(`/auth/sessions/${encodeURIComponent(id)}`),
  revokeOtherSessions: () => post<{ revoked: number }>("/auth/sessions/revoke-others"),
  revokeAllSessions: () => post<{ revoked: number }>("/auth/sessions/revoke-all"),

  // ---- user administration ----
  adminUsers: (filter: { query?: string; role?: string; status?: string; limit?: number; cursor?: number } = {}) => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(filter)) {
      if (v !== undefined && v !== "" && v !== 0) p.set(k, String(v));
    }
    const suffix = p.toString() ? `?${p.toString()}` : "";
    return get<{ users: AdminUserSummary[]; next_cursor: number }>(`/admin/users${suffix}`).then((r) => ({
      users: arr(r.users),
      nextCursor: r.next_cursor ?? 0,
    }));
  },
  adminUser: (id: number) =>
    get<{
      user: User;
      active_sessions: number;
      identities: UserIdentity[];
      microsoft_provider_id?: string;
    }>(`/admin/users/${id}`).then((r) => ({
      ...r,
      identities: arr(r.identities),
    })),
  adminCreateUser: (input: { username: string; display_name: string; email?: string; role: UserRole }) =>
    post<{ user: User; temporary_password: string; must_change_password: boolean }>("/admin/users", input),
  adminUpdateUser: (id: number, input: { display_name?: string; email?: string | null; role?: UserRole }) =>
    patch<{ user: User }>(`/admin/users/${id}`, input),
  adminDisableUser: (id: number) => post<void>(`/admin/users/${id}/disable`),
  adminEnableUser: (id: number) => post<void>(`/admin/users/${id}/enable`),
  adminResetUserPassword: (id: number) =>
    post<{ temporary_password: string; must_change_password: boolean }>(`/admin/users/${id}/reset-password`),
  adminUserSessions: (id: number) =>
    get<{ sessions: UserSession[] }>(`/admin/users/${id}/sessions`).then((r) => arr(r.sessions)),
  adminRevokeUserSession: (id: number, sid: string) =>
    del<void>(`/admin/users/${id}/sessions/${encodeURIComponent(sid)}`),
  adminRevokeUserSessions: (id: number) => post<{ revoked: number }>(`/admin/users/${id}/sessions/revoke-all`),
  adminLinkUserIdentity: (id: number, input: { provider_id: string; subject: string }) =>
    post<{ identities: UserIdentity[] }>(`/admin/users/${id}/identities`, input).then((r) => arr(r.identities)),
  adminUnlinkUserIdentity: (id: number, identityId: number) => del<void>(`/admin/users/${id}/identities/${identityId}`),
  adminAudit: (filter: AdminAuditFilter = {}) =>
    get<{ events: UserAuditEvent[]; next_cursor: number }>(`/admin/audit${auditFilterQuery(filter)}`).then((r) => ({
      events: arr(r.events),
      nextCursor: r.next_cursor ?? 0,
    })),
  adminAuditExport: (filter: AdminAuditFilter = {}) =>
    downloadAuditExport("/admin/audit/export", filter, "suncrow-account-audit.csv"),
  adminAuthAudit: (filter: AdminAuthAuditFilter = {}) =>
    get<{ events: UserAuditEvent[]; summary: AuthAuditSummary; next_cursor: number }>(
      `/admin/auth-audit${auditFilterQuery(filter)}`,
    ).then((r) => ({
      events: arr(r.events),
      summary: r.summary ?? { sign_ins: 0, failures: 0, unique_ips: 0 },
      nextCursor: r.next_cursor ?? 0,
    })),
  adminAuthAuditExport: (filter: AdminAuthAuditFilter = {}) =>
    downloadAuditExport("/admin/auth-audit/export", filter, "suncrow-login-audit.csv"),

  // ---- tasks ----
  tasks: (companyId: number | null = null) =>
    get<{ tasks: Task[]; active: string }>(`/tasks${companyId ? `?company=${companyId}` : ""}`).then((r) => ({
      tasks: arr(r.tasks),
      active: r.active ?? "",
    })),
  task: (id: string) => get<Task>(`/tasks/${encodeURIComponent(id)}`),
  createTask: (input: {
    name?: string;
    categoryId?: number;
    categoryMode?: TaskCategoryMode;
    taskMode?: TaskMode;
    description: string;
    goal: string;
    llmProfileIds?: number[];
    llmRotate?: boolean;
    sourceTaskIds?: string[];
    companyIds?: number[];
    timeoutSeconds?: number;
    seedFirstIntent?: boolean;
    planHeartbeatSeconds?: number;
    coverageEnabled?: boolean;
    interceptRules?: AssetInterceptRuleInput[];
    credentials?: TaskCredentialInput[];
    targetGate?: boolean; // omitted = backend default (on for scoped tasks); false = explicit opt-out
  }) =>
    post<Task>("/tasks", {
      name: input.name ?? "",
      category_id: (input.categoryMode ?? "auto") === "manual" ? (input.categoryId ?? null) : null,
      category_mode: input.categoryMode ?? "auto",
      task_mode: input.taskMode ?? "goal",
      description: input.description,
      goal: input.goal,
      llm_profile_ids: input.llmProfileIds ?? [],
      llm_rotate: input.llmRotate ?? false,
      source_task_ids: input.sourceTaskIds ?? [],
      company_ids: input.companyIds ?? [],
      timeout_seconds: input.timeoutSeconds ?? 0,
      seed_first_intent: input.seedFirstIntent ?? false,
      plan_heartbeat_seconds: input.planHeartbeatSeconds ?? 0, // 0 = the backend normalizes to the default 600 (10min)
      coverage_enabled: input.coverageEnabled ?? true, // on by default; false disables the asset coverage feature
      intercept_rules: input.interceptRules ?? [], // task-level asset interception rules
      credentials: input.credentials ?? [], // test accounts declared at creation; an empty password = the agent generates and records it (#3)
      target_gate: input.targetGate, // undefined is dropped by JSON.stringify: the backend then defaults it on for scoped tasks
    }),
  taskCategories: () => get<{ categories: TaskCategory[] }>("/task-categories").then((r) => arr(r.categories)),
  updateTask: (id: string, input: { name?: string; pinned?: boolean }) => patch<Task>(`/tasks/${id}`, input),
  setTaskTargetGate: (id: string, targetGate: boolean) => patch<Task>(`/tasks/${id}`, { target_gate: targetGate }),
  taskBudget: (id: string) => get<TaskBudgetStatus>(`/tasks/${id}/budget`),
  setTaskBudget: (id: string, patchBody: { budget_tokens?: number; budget_turns?: number }) =>
    patch<Task>(`/tasks/${id}`, patchBody),
  renameTask: (id: string, name: string) => patch<Task>(`/tasks/${id}`, { name }),
  pinTask: (id: string, pinned: boolean) => patch<Task>(`/tasks/${id}`, { pinned }),
  createTaskCategory: (name: string) => post<TaskCategory>("/task-categories", { name }),
  taskCredentials: (id: string) => get<TaskCredential[]>(`/tasks/${id}/credentials`).then((r) => arr(r)),
  addTaskCredential: (id: string, input: TaskCredentialInput) =>
    post<TaskCredential>(`/tasks/${id}/credentials`, input),
  deleteTaskCredential: (id: string, cid: number) => del(`/tasks/${id}/credentials/${cid}`),
  renameTaskCategory: (id: number, name: string) => patch<TaskCategory>(`/task-categories/${id}`, { name }),
  deleteTaskCategory: (id: number) => del<{ deleted: number }>(`/task-categories/${id}`),
  updateTaskCategory: (taskId: string, categoryId?: number) =>
    patch<Task>(`/tasks/${taskId}/category`, { category_id: categoryId ?? null }),
  // omitting categoryId / undefined = move out of the category (the backend receives null)
  updateTasksCategory: (taskIds: string[], categoryId?: number) =>
    post<{ items: BatchCategoryItem[]; category: TaskCategory | null }>("/tasks/category/batch", {
      task_ids: taskIds,
      category_id: categoryId ?? null,
    }),
  taskTemplates: () => get<{ templates: TaskTemplate[] }>("/task-templates").then((r) => arr(r.templates)),
  createTaskTemplate: (
    input: Pick<TaskTemplate, "name" | "description" | "goal" | "category_id" | "intercept_rules">,
  ) => post<TaskTemplate>("/task-templates", input),
  updateTaskTemplate: (
    id: number,
    input: Partial<Pick<TaskTemplate, "name" | "description" | "goal" | "category_id" | "intercept_rules">>,
  ) => patch<TaskTemplate>(`/task-templates/${id}`, input),
  deleteTaskTemplate: (id: number) => del<{ deleted: number }>(`/task-templates/${id}`),
  updateTaskLLMProfiles: (id: string, llmProfileIds: number[], activeLLMProfileId?: number, llmRotate?: boolean) =>
    put<{
      id: string;
      llm_profile_ids: number[];
      llm_rotate: boolean;
      active_llm_profile_id?: number;
      llm_failover_state: string;
      reopened_intents: number;
      switch_event?: Activity;
    }>(`/tasks/${id}/llm`, {
      llm_profile_ids: llmProfileIds,
      active_llm_profile_id: activeLLMProfileId ?? null,
      llm_rotate: llmRotate,
    }),
  deleteTask: (id: string, options: DeleteTaskOptions) => del<DeleteTaskResult>(`/tasks/${id}`, options),
  controlTask: (id: string, action: "pause" | "resume" | "resume_planning") =>
    post<{ id: string; paused: boolean; queued: boolean; status: string }>(`/tasks/${id}/control`, { action }),
  extendTask: (id: string, seconds: number) =>
    post<{
      id: string;
      added_seconds: number;
      timeout_seconds: number;
      deadline_at: number;
      remaining_seconds: number;
    }>(`/tasks/${id}/extend`, { seconds }),
  // ---- shared browser (Function → Browser) ----
  browserStatus: () => get<SharedBrowserStatus>("/browser/status").then((s) => ({ ...s, tabs: arr(s.tabs) })),
  browserStart: () => post<SharedBrowserStatus>("/browser/start"),
  browserControl: (action: SharedBrowserAction, target?: string) =>
    post<SharedBrowserStatus>("/browser/control", { action, target: target ?? "" }),
  browserInput: (events: SharedBrowserInput[]) => post<void>("/browser/input", { events }),
  controlTasksBatch: (taskIds: string[], action: "pause" | "resume") =>
    post<{ items: BatchControlItem[] }>("/tasks/control/batch", { task_ids: taskIds, action }),
  taskArchives: (input?: { page?: number; size?: number; q?: string; state?: string }) => {
    const query = new URLSearchParams();
    query.set("page", String(input?.page ?? 1));
    query.set("size", String(input?.size ?? 20));
    if (input?.q) query.set("q", input.q);
    if (input?.state) query.set("state", input.state);
    return get<TaskArchivePage>(`/task-archives?${query.toString()}`).then((response) => ({
      ...response,
      items: arr(response.items),
    }));
  },
  taskArchive: (id: number) => get<TaskArchive>(`/task-archives/${id}`),
  archiveTask: (id: string) => post<TaskArchive>(`/tasks/${id}/archive`),
  archiveTasks: (taskIds: string[]) =>
    post<{ items: ArchiveBatchItem[] }>("/tasks/archive/batch", { task_ids: taskIds }),
  restoreTaskArchive: (id: number) => post<TaskArchive>(`/task-archives/${id}/restore`),
  restoreTaskArchives: (archiveIds: number[]) =>
    post<{ items: ArchiveBatchItem[] }>("/task-archives/restore/batch", { archive_ids: archiveIds }),
  deleteTaskArchive: (id: number) => del<TaskArchive>(`/task-archives/${id}`),
  deleteTaskArchives: (archiveIds: number[]) =>
    post<{ items: ArchiveBatchItem[] }>("/task-archives/delete/batch", { archive_ids: archiveIds }),
  controlIntent: (
    taskId: string,
    intentId: string,
    action: "pause" | "resume" | "cancel",
    reason?: string,
    // cancel only: soft (default, soft delete, intent set to deleted + deletion reason recorded) | hard (real delete, cascades to exclusive descendants).
    mode?: "soft" | "hard",
  ) =>
    post<{
      id: number;
      state: "paused" | "open" | "deleted" | "";
      deleted?: { intents: number; facts: number; findings: number; activities: number };
    }>(`/tasks/${taskId}/intents/${intentId}/control`, { action, reason: reason ?? "", mode: mode ?? "soft" }),
  sendWorkerMessage: (taskId: string, intentId: string, message: string, requestId: string) =>
    post<{
      id: number;
      state: "running";
      accepted: true;
      request_id: string;
    }>(`/tasks/${taskId}/intents/${intentId}/messages`, { message, request_id: requestId }),
  taskLLMResolution: (id: string) => get<TaskLLMResolutions>(`/tasks/${id}/llm/resolution`),
  // Rerun an intent that did not succeed (blocked/exhausted/stopped): set back to open, and a worker re-claims and reruns it from scratch.
  rerunIntent: (taskId: string, intentId: string) =>
    post<{ id: string; reopened: number }>(`/tasks/${taskId}/intents/${intentId}/rerun`),
  // Batch-rerun every blocked intent of this task (one-click retry all when a single network/LLM outage blocked several).
  rerunBlocked: (taskId: string) => post<{ id: string; reopened: number }>(`/tasks/${taskId}/intents/rerun-blocked`),
  setActive: (id: string) => post<{ active: string }>("/active", { id }),
  // ---- stats ----
  stats: (task?: string) => get<Stats>(`/stats${tq(task)}`),
  // Asset test coverage (rough estimate, for reference): share of in-scope assets touched by facts + total/tested per type.
  taskCoverage: (id: string) =>
    get<{
      enabled: boolean; // whether the asset coverage feature is on; when false the other fields are zero values
      scope_rows: number;
      denominator: number;
      tested: number;
      pct: number | null;
      by_type: { type: string; total: number; tested: number }[];
      // coverage ledger (absent when the feature is off): gaps = open items; an unexamined class is never clean
      gaps?: { kind: TaskCoverageGapKind; surface?: string; risk_area: string }[];
      completeness?: { complete: boolean; state: string; caveat: string };
    }>(`/tasks/${id}/coverage`),
  // Asset coverage graph: every in-scope asset + root-domain/company nodes used for connection, with tested/in_scope.
  taskCoverageGraph: (id: string) => get<CoverageGraphData>(`/tasks/${id}/coverage-graph`),
  // Global llm_usage aggregate (the dashboard's new token view): totals per profile + daily buckets.
  usageStats: (days = 365) => get<UsageStats>(`/tokens/usage?days=${days}`),
  // ---- Goal management (overview) ----
  // All goals of this task (text/vulnclass/state).
  taskGoals: (id: string) =>
    get<{ goals: TaskGoal[] | null }>(`/tasks/${id}/goals`).then((response) => ({ goals: arr(response.goals) })),
  // Manually add a goal: write it into the graph, notify the planner, revive the task.
  addGoal: (id: string, text: string, vulnclass?: string) =>
    post<TaskGoal>(`/tasks/${id}/goals`, { text, vulnclass: vulnclass ?? "" }),
  // Manually edit goal text (and vulnclass): notify the planner it changed "from old to new", revive the task.
  updateGoal: (id: string, goalId: string, text: string, vulnclass?: string) =>
    patch<TaskGoal>(`/tasks/${id}/goals/${goalId}`, { text, vulnclass: vulnclass ?? "" }),
  // Manually delete a goal (hard delete): notify the planner; deleting does not revive the task.
  deleteGoal: (id: string, goalId: string) => del<{ ok: boolean }>(`/tasks/${id}/goals/${goalId}`),

  // ---- Operation constraints management (overview) ----
  // All operation constraints of this task (allow/deny).
  taskConstraints: (id: string) =>
    get<{ constraints: TaskConstraint[] | null }>(`/tasks/${id}/constraints`).then((response) => ({
      constraints: arr(response.constraints),
    })),
  // Add a constraint (no planner notification; the next planning round reads it naturally).
  addConstraint: (id: string, text: string, kind: TaskConstraint["kind"]) =>
    post<TaskConstraint>(`/tasks/${id}/constraints`, { text, kind }),
  // Edit a constraint (text + allow/deny).
  updateConstraint: (id: string, constraintId: string, text: string, kind: TaskConstraint["kind"]) =>
    patch<TaskConstraint>(`/tasks/${id}/constraints/${constraintId}`, { text, kind }),
  // Delete a constraint.
  deleteConstraint: (id: string, constraintId: string) =>
    del<{ ok: boolean }>(`/tasks/${id}/constraints/${constraintId}`),

  // ---- Task-level asset interception/allow rules (overview) ----
  taskInterceptRules: (id: string) =>
    get<{ rules: AssetInterceptRule[] | null }>(`/tasks/${id}/intercept-rules`).then((r) => arr(r.rules)),
  createTaskInterceptRule: (id: string, rule: AssetInterceptRuleInput) =>
    post<AssetInterceptRule>(`/tasks/${id}/intercept-rules`, rule),
  updateTaskInterceptRule: (id: string, ruleId: number, rule: AssetInterceptRuleInput) =>
    put<AssetInterceptRule>(`/tasks/${id}/intercept-rules/${ruleId}`, rule),
  deleteTaskInterceptRule: (id: string, ruleId: number) =>
    del<{ deleted: boolean }>(`/tasks/${id}/intercept-rules/${ruleId}`),
  toggleTaskInterceptRule: (id: string, ruleId: number, enabled: boolean) =>
    post<{ ok: boolean; enabled: boolean }>(`/tasks/${id}/intercept-rules/${ruleId}/toggle`, { enabled }),

  // Test scope list of this task (including scopes inherited from source tasks).
  taskScope: (id: string) => get<{ scope: TaskScopeRow[] }>(`/tasks/${id}/scope`),
  // Manually add one test scope row (kind=company/root_domain/subdomain/ip/cidr).
  addTaskScope: (id: string, kind: string, value: string, reason?: string) =>
    post<TaskScopeRow>(`/tasks/${id}/scope`, { kind, value, reason }),
  addTaskScopeBatch: (id: string, kind: string, values: string[], reason?: string) =>
    post<{
      rows: TaskScopeRow[];
      added: number;
      failed: number;
      errors: { value: string; error: string }[];
    }>(`/tasks/${id}/scope/batch`, { kind, values, reason }),
  // Delete one test scope row of this task.
  deleteTaskScope: (id: string, scopeId: number) => del<{ ok: boolean }>(`/tasks/${id}/scope/${scopeId}`),
  // Hosts a human approved for this task. Revoking one makes the next call ask again.
  taskTargetPins: (id: string) => get<{ pins: TargetPin[] }>(`/tasks/${id}/target-pins`),
  revokeTaskTargetPin: (id: string, pinId: number) => post<TargetPin>(`/tasks/${id}/target-pins/${pinId}/revoke`, {}),
  // Intents / facts / findings of an asset within this task (for the coverage graph node drawer).
  taskAssetRefs: (id: string, assetId: number) => get<CoverageAssetRefs>(`/tasks/${id}/asset-refs?asset_id=${assetId}`),
  taskPriorityEntries: (id: string, limit = 50, offset = 0) =>
    get<{ entries: AssetPriorityEntry[]; count: number; total: number }>(
      `/tasks/${encodeURIComponent(id)}/priority-entries?limit=${limit}&offset=${offset}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0, total: r.total ?? 0 })),
  taskPriorityDecisions: (id: string, limit = 100) =>
    get<{ entries: AssetPriorityDecision[]; count: number }>(
      `/tasks/${encodeURIComponent(id)}/priority-decisions?limit=${limit}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0 })),
  refreshTaskPriorityEntries: (id: string) =>
    post<{ result: unknown; refreshed_at: string }>(`/tasks/${encodeURIComponent(id)}/priority-entries/refresh`, {}),
  taskPriorityHistory: (id: string, scoreId: number, limit = 20) =>
    get<{ entries: AssetPriorityHistoryEntry[]; count: number }>(
      `/tasks/${encodeURIComponent(id)}/priority-entries/${scoreId}/history?limit=${limit}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0 })),
  taskPriorityBusinessImpact: (id: string, scoreId: number) =>
    get<{ business_impact: AssetPriorityBusinessImpact | null }>(
      `/tasks/${encodeURIComponent(id)}/priority-entries/${scoreId}/business-impact`,
    ),
  setTaskPriorityBusinessImpact: (id: string, scoreId: number, rating: number, rationale: string) =>
    put<{ business_impact: AssetPriorityBusinessImpact }>(
      `/tasks/${encodeURIComponent(id)}/priority-entries/${scoreId}/business-impact`,
      { rating, rationale },
    ),
  taskPriorityBusinessImpactHistory: (id: string, scoreId: number, limit = 20) =>
    get<{ entries: AssetPriorityBusinessImpactHistoryEntry[]; count: number }>(
      `/tasks/${encodeURIComponent(id)}/priority-entries/${scoreId}/business-impact/history?limit=${limit}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0 })),

  // ---- task-independent asset entry priority field ----
  assetPriorities: (companyId: number | null = null, unassigned = false, limit = 50, offset = 0) => {
    const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
    if (unassigned) params.set("unassigned", "true");
    else if (companyId) params.set("company_id", String(companyId));
    return get<{ entries: AssetPriorityEntry[]; count: number; total: number }>(
      `/asset-priorities?${params.toString()}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0, total: r.total ?? 0 }));
  },
  refreshAssetPriorities: (companyId: number | null = null, unassigned = false) => {
    const params = new URLSearchParams();
    if (unassigned) params.set("unassigned", "true");
    else if (companyId) params.set("company_id", String(companyId));
    const suffix = params.size > 0 ? `?${params.toString()}` : "";
    return post<{
      result: { model_version: string; asset_count: number; entry_count: number; updated_at: string };
      refreshed_at: string;
    }>(`/asset-priorities/refresh${suffix}`, {});
  },
  assetPriorityEntries: (assetId: number) =>
    get<{ entries: AssetPriorityEntry[]; count: number }>(`/asset-priorities?asset_id=${assetId}`).then((r) => ({
      entries: arr(r.entries),
      count: r.count ?? 0,
    })),
  refreshAssetPriority: (assetId: number) =>
    post<{
      result: { model_version: string; asset_count: number; entry_count: number; updated_at: string };
      refreshed_at: string;
    }>(`/asset-priorities/refresh?asset_id=${assetId}`, {}),
  assetPriorityHistory: (scoreId: number, limit = 20) =>
    get<{ entries: AssetPriorityHistoryEntry[]; count: number }>(
      `/asset-priorities/${scoreId}/history?limit=${limit}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0 })),
  assetPriorityBusinessImpact: (scoreId: number) =>
    get<{ business_impact: AssetPriorityBusinessImpact | null }>(`/asset-priorities/${scoreId}/business-impact`),
  setAssetPriorityBusinessImpact: (scoreId: number, rating: number, rationale: string) =>
    put<{ business_impact: AssetPriorityBusinessImpact }>(`/asset-priorities/${scoreId}/business-impact`, {
      rating,
      rationale,
    }),
  assetPriorityBusinessImpactHistory: (scoreId: number, limit = 20) =>
    get<{ entries: AssetPriorityBusinessImpactHistoryEntry[]; count: number }>(
      `/asset-priorities/${scoreId}/business-impact/history?limit=${limit}`,
    ).then((r) => ({ entries: arr(r.entries), count: r.count ?? 0 })),

  // ---- workspace file manager (workDir) ----
  workspaceList: (path = "") => get<WorkspaceListing>(`/workspace/list?path=${encodeURIComponent(path)}`),
  workspaceRead: (path: string) => get<WorkspaceFile>(`/workspace/read?path=${encodeURIComponent(path)}`),
  workspaceWrite: (path: string, content: string) =>
    post<{ ok: boolean; path: string }>(`/workspace/write`, { path, content }),
  workspaceMkdir: (path: string) => post<{ ok: boolean; path: string }>(`/workspace/mkdir`, { path }),
  workspaceDelete: (path: string) => del<{ ok: boolean }>(`/workspace/delete?path=${encodeURIComponent(path)}`),
  workspaceUpload: async (dir: string, files: File[]) => {
    if (MOCK) return { uploaded: files.length };
    const fd = new FormData();
    for (const f of files) fd.append("file", f);
    const r = await apiFetch(`/workspace/upload?path=${encodeURIComponent(dir)}`, {
      method: "POST",
      body: fd,
    });
    if (!r.ok) throw new Error(t("Upload failed: {error}", { error: r.status }));
    return r.json() as Promise<{ uploaded: number }>;
  },
  workspaceDownload: async (path: string) => {
    let blob: Blob;
    if (MOCK) {
      blob = new Blob([`(demo) Sample download content of ${path}.`], { type: "text/plain" });
    } else {
      const r = await apiFetch(`/workspace/download?path=${encodeURIComponent(path)}`);
      if (!r.ok) throw new Error(t("Download failed: {error}", { error: r.status }));
      blob = await r.blob();
    }
    const objUrl = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = objUrl;
    a.download = path.split("/").pop() || "download";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(objUrl);
  },

  // ---- assets ----
  // Server-side paginated: pass limit/offset, get back the page + full match total.
  assets: (type = "", limit = 50, offset = 0, companyId: number | null = null, unassigned = false) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?type=${type}&limit=${limit}&offset=${offset}${companyId ? `&company_id=${companyId}` : ""}${unassigned ? "&unassigned=1" : ""}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  asset: (id: number) => get<{ asset: Asset }>(`/assets/${id}`).then((r) => r.asset),
  assetCompletion: (id: number) =>
    get<{ completion: AssetCompletion }>(`/assets/${id}/completion`).then((r) => r.completion),
  updateAssetTags: (id: number, tags: string[]) =>
    patch<{ asset: Asset }>(`/assets/${id}/tags`, { tags }).then((r) => r.asset),
  searchAssets: (dsl: string, type = "", limit = 50, offset = 0, companyId: number | null = null, unassigned = false) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?dsl=${encodeURIComponent(dsl)}${type ? `&type=${encodeURIComponent(type)}` : ""}&limit=${limit}&offset=${offset}${companyId ? `&company_id=${companyId}` : ""}${unassigned ? "&unassigned=1" : ""}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  assetCounts: (taskId = "", companyId: number | null = null, unassigned = false) => {
    const p = new URLSearchParams();
    if (taskId) p.set("task_id", taskId);
    if (companyId) p.set("company_id", String(companyId));
    if (unassigned) p.set("unassigned", "1");
    const qs = p.toString();
    return get<Record<string, number>>(`/assets/counts${qs ? `?${qs}` : ""}`);
  },
  assetOverview: (companyId: number | null = null, unassigned = false) => {
    const p = new URLSearchParams();
    if (companyId) p.set("company_id", String(companyId));
    if (unassigned) p.set("unassigned", "1");
    const qs = p.toString();
    return get<AssetOverview>(`/assets/overview${qs ? `?${qs}` : ""}`);
  },
  assetHealth: (companyId: number | null = null, unassigned = false) => {
    const p = new URLSearchParams();
    if (companyId) p.set("company_id", String(companyId));
    if (unassigned) p.set("unassigned", "1");
    const qs = p.toString();
    return get<AssetHealth>(`/assets/health${qs ? `?${qs}` : ""}`);
  },
  assetPlaneOverview: (plane: AssetPlaneKind, ownerScope: string) => {
    const q = new URLSearchParams();
    if (ownerScope) q.set("owner_scope", ownerScope);
    const qs = q.toString();
    return get<AssetPlaneOverview>(`/asset-planes/${plane}/overview${qs ? `?${qs}` : ""}`);
  },
  assetPlaneItems: (
    plane: AssetPlaneKind,
    params: {
      ownerScope: string;
      type?: string;
      query?: string;
      joinState?: string;
      domain?: string;
      facetA?: string;
      facetB?: string;
      source?: string;
      missing?: boolean;
      limit?: number;
      offset?: number;
      facets?: boolean;
    },
  ) => {
    const p = new URLSearchParams();
    if (params.ownerScope) p.set("owner_scope", params.ownerScope);
    if (params.type && params.type !== "all") p.set("type", params.type);
    if (params.query?.trim()) p.set("q", params.query.trim());
    if (params.joinState) p.set("join_state", params.joinState);
    if (params.domain) p.set("domain", params.domain);
    if (params.facetA) p.set("facet_a", params.facetA);
    if (params.facetB) p.set("facet_b", params.facetB);
    if (params.source) p.set("source", params.source);
    if (params.missing !== undefined) p.set("missing", params.missing ? "1" : "0");
    if (params.limit) p.set("limit", String(params.limit));
    if (params.offset) p.set("offset", String(params.offset));
    if (params.facets === false) p.set("facets", "0");
    return get<AssetPlaneList>(`/asset-planes/${plane}/items?${p.toString()}`).then((r) => ({
      ...r,
      items: arr(r?.items),
      facets: arr(r?.facets),
    }));
  },
  assetPlaneItem: (plane: AssetPlaneKind, refId: number, ownerScope: string) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return get<AssetPlaneDetail>(`/asset-planes/${plane}/items/${refId}?${p.toString()}`);
  },
  assetPlaneImportDHCPLeases: (
    plane: AssetPlaneKind,
    refId: number,
    ownerScope: string,
    snapshot: AssetPlaneDHCPLeaseSnapshot,
  ) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<{ ok: boolean; result: AssetPlaneApplyResult }>(
      `/asset-planes/${plane}/items/${refId}/dhcp-leases?${p.toString()}`,
      snapshot,
    );
  },
  reassignAssetPlaneOwner: (plane: AssetPlaneKind, refId: number, ownerScope: string, currentOwnerScope: string) => {
    const p = new URLSearchParams();
    if (currentOwnerScope) p.set("owner_scope", currentOwnerScope);
    return patch<AssetPlaneDetail>(`/asset-planes/${plane}/items/${refId}/owner?${p.toString()}`, {
      owner_scope: ownerScope,
    });
  },
  assetPlaneSources: (plane: AssetPlaneKind, ownerScope: string) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    const qs = p.toString();
    return get<{ items: AssetPlaneSourceDetail[] }>(`/asset-planes/${plane}/sources${qs ? `?${qs}` : ""}`).then(
      (r) => ({ items: arr(r?.items) }),
    );
  },
  assetPlaneSourceCreate: (plane: AssetPlaneKind, ownerScope: string, input: AssetPlaneSourceInput) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<AssetPlaneSourceDetail>(`/asset-planes/${plane}/sources?${p.toString()}`, input);
  },
  assetPlaneSourceUpdate: (plane: AssetPlaneKind, ownerScope: string, id: number, input: AssetPlaneSourceInput) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return put<AssetPlaneSourceDetail>(`/asset-planes/${plane}/sources/${id}?${p.toString()}`, input);
  },
  assetPlaneSourceSetEnabled: (plane: AssetPlaneKind, ownerScope: string, id: number, enabled: boolean) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<AssetPlaneSourceDetail>(`/asset-planes/${plane}/sources/${id}/enabled?${p.toString()}`, { enabled });
  },
  assetPlaneSourceTest: (plane: AssetPlaneKind, ownerScope: string, id: number) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<{ ok: boolean; source_id: number; source_kind: string; details?: Record<string, unknown> }>(
      `/asset-planes/${plane}/sources/${id}/test?${p.toString()}`,
      {},
    );
  },
  assetPlaneSourceSync: (plane: AssetPlaneKind, ownerScope: string, id: number, mode = "manual") => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<{ source: AssetPlaneSourceDetail; result: Record<string, unknown>; runs: AssetPlaneSourceRun[] }>(
      `/asset-planes/${plane}/sources/${id}/sync?${p.toString()}`,
      { mode },
    );
  },
  assetPlaneSourceRuns: (plane: AssetPlaneKind, ownerScope: string, id: number, limit = 30) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    p.set("limit", String(limit));
    return get<{ items: AssetPlaneSourceRun[] }>(`/asset-planes/${plane}/sources/${id}/runs?${p.toString()}`).then(
      (r) => ({ items: arr(r?.items) }),
    );
  },
  assetPlaneNetworkScopes: (plane: AssetPlaneKind, ownerScope: string, includeArchived = false) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    if (includeArchived) p.set("include_archived", "1");
    return get<{ items: AssetPlaneNetworkScope[] }>(`/asset-planes/${plane}/network-scopes?${p.toString()}`).then(
      (r) => ({ items: arr(r?.items) }),
    );
  },
  assetPlaneNetworkScopeCreate: (
    plane: AssetPlaneKind,
    ownerScope: string,
    input: { name: string; scope_kind?: string; cidrs: string[]; labels?: Record<string, unknown>; status?: string },
  ) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<AssetPlaneNetworkScope>(`/asset-planes/${plane}/network-scopes?${p.toString()}`, input);
  },
  assetPlaneNetworkScopeUpdate: (
    plane: AssetPlaneKind,
    ownerScope: string,
    id: number,
    input: { name?: string; scope_kind?: string; cidrs?: string[]; labels?: Record<string, unknown>; status?: string },
  ) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return patch<AssetPlaneNetworkScope>(`/asset-planes/${plane}/network-scopes/${id}?${p.toString()}`, input);
  },
  assetPlaneNetworkScopeConfirm: (
    plane: AssetPlaneKind,
    ownerScope: string,
    id: number,
    input: { name?: string; scope_kind?: string; cidrs?: string[]; labels?: Record<string, unknown> } = {},
  ) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return post<AssetPlaneNetworkScope>(`/asset-planes/${plane}/network-scopes/${id}/confirm?${p.toString()}`, input);
  },
  assetPlaneNetworkScopeReassignOwner: (
    plane: AssetPlaneKind,
    ownerScope: string,
    id: number,
    targetOwnerScope: string,
  ) => {
    const p = new URLSearchParams();
    if (ownerScope) p.set("owner_scope", ownerScope);
    return patch<AssetPlaneNetworkScope>(`/asset-planes/${plane}/network-scopes/${id}/owner?${p.toString()}`, {
      owner_scope: targetOwnerScope,
    });
  },
  exportAssets: async (params: {
    format: "csv" | "json" | "xlsx";
    type?: string;
    types?: string[];
    dsl?: string;
    quality?: string;
    companyId?: number | null;
    unassigned?: boolean;
  }) => {
    const q = new URLSearchParams({ format: params.format });
    if (params.type) q.set("type", params.type);
    if (params.types?.length) q.set("types", params.types.join(","));
    if (params.dsl) q.set("dsl", params.dsl);
    if (params.quality) q.set("quality", params.quality);
    if (params.companyId) q.set("company_id", String(params.companyId));
    if (params.unassigned) q.set("unassigned", "1");
    const r = await apiFetch(`/assets/export?${q.toString()}`);
    if (!r.ok) throw new Error(await errorMessage(r, t("Failed to export assets")));
    const disposition = r.headers.get("Content-Disposition") ?? "";
    const match = /filename="([^"]+)"/.exec(disposition);
    return {
      blob: await r.blob(),
      filename: match?.[1] ?? `suncrow-assets.${params.format}`,
      truncated: r.headers.get("X-Suncrow-Truncated") === "1",
    };
  },
  assetQuality: (companyId: number | null = null) =>
    get<AssetQualityReport>(`/assets/quality${companyId ? `?company_id=${companyId}` : ""}`),
  reviewAssetQuality: (ids: number[], quality: "ok" | "suspicious") =>
    post<{ updated: number }>("/assets/quality/review", { ids, quality }),
  assetProvenance: (id: number) =>
    get<{ asset_id: number; provenance: AssetProvenance[] }>(`/assets/${id}/provenance`).then(
      (r) => r?.provenance ?? [],
    ),
  assetScanHistory: (id: number, limit = 100, offset = 0) =>
    get<{ asset_id: number; observations: AssetScanHistoryItem[]; count: number; total: number }>(
      `/assets/${id}/scan-history?limit=${limit}&offset=${offset}`,
    ),
  assetCollection: (id: number) => get<{ asset: Asset; collection: AssetCollection }>(`/assets/${id}/collection`),
  assetCollectionBackfill: (params: { companyId?: number | null; limit?: number; dryRun?: boolean }) =>
    post<AssetCollectionBackfillResult>("/assets/collection-backfill", {
      company_id: params.companyId ?? 0,
      limit: params.limit ?? 200,
      dry_run: params.dryRun ?? false,
    }),
  assetFacets: (type = "", companyId: number | null = null, limit = 12, unassigned = false) => {
    const p = new URLSearchParams();
    if (type) p.set("type", type);
    if (companyId) p.set("company_id", String(companyId));
    p.set("limit", String(limit));
    if (unassigned) p.set("unassigned", "1");
    return get<AssetFacets>(`/assets/facets?${p.toString()}`);
  },
  assetFamilies: (q = "", limit = 25, offset = 0, companyId: number | null = null, unassigned = false) => {
    const p = new URLSearchParams();
    if (q) p.set("q", q);
    if (companyId) p.set("company_id", String(companyId));
    if (unassigned) p.set("unassigned", "1");
    p.set("limit", String(limit));
    p.set("offset", String(offset));
    return get<{ count: number; total: number; families: AssetFamilySummary[] }>(
      `/assets/families?${p.toString()}`,
    ).then((r) => ({
      families: (r?.families ?? []).map((family) => ({ ...family, sources: family.sources ?? [] })),
      total: r?.total ?? r?.count ?? 0,
    }));
  },
  assetFamily: (rootDomain: string, companyId: number | null = null, perType = 20, unassigned = false) => {
    const p = new URLSearchParams({ root_domain: rootDomain, per_type: String(perType) });
    if (companyId) p.set("company_id", String(companyId));
    if (unassigned) p.set("unassigned", "1");
    return get<{ family: AssetFamilyDetail }>(`/assets/family?${p.toString()}`).then((r) => {
      const family = r?.family;
      return {
        root_domain: family?.root_domain ?? rootDomain,
        counts: family?.counts ?? {},
        ip_count: family?.ip_count ?? 0,
        total: family?.total ?? 0,
        last_seen: family?.last_seen ?? "",
        assets: family?.assets ?? [],
        sources: family?.sources ?? [],
      };
    });
  },
  suspiciousAssets: (type = "", limit = 50, offset = 0, companyId: number | null = null) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?quality=suspicious&type=${encodeURIComponent(type)}&limit=${limit}&offset=${offset}${companyId ? `&company_id=${companyId}` : ""}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  deleteAssets: (ids: number[]) =>
    http<{ deleted: number }>("/assets", { method: "DELETE", body: JSON.stringify({ ids }) }),
  enrichAssets: (ids: number[]) =>
    post<{ queued: string[]; skipped: string[]; dropped: string[] }>("/assets/enrich", { ids }),
  // task-scoped view of the same endpoint — server-side paginated like `assets`
  taskAssets: (taskId: string, type = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?task_id=${encodeURIComponent(taskId)}&type=${encodeURIComponent(type)}&limit=${limit}&offset=${offset}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  // DSL search scoped to a task — the backend forces the task_id filter, so it
  // always stays within that task's assets (same DSL grammar as `searchAssets`).
  searchTaskAssets: (taskId: string, dsl: string, type = "", limit = 50, offset = 0) =>
    get<{ count: number; total: number; assets: Asset[] }>(
      `/assets?task_id=${encodeURIComponent(taskId)}&dsl=${encodeURIComponent(dsl)}&type=${encodeURIComponent(type)}&limit=${limit}&offset=${offset}`,
    ).then((r) => ({ assets: r?.assets ?? [], total: r?.total ?? r?.count ?? 0 })),
  attachTaskAssets: (taskId: string, assetIds: number[], sourceSummary: string) =>
    post<TaskAssetMutation>(`/tasks/${taskId}/assets`, {
      asset_ids: assetIds,
      source_summary: sourceSummary,
    }),
  registerTaskAssetScopes: (taskId: string, scope: CompanyScopeRule[]) =>
    post<TaskAssetScopeMutation>(`/tasks/${taskId}/assets`, { scope }),
  detachTaskAsset: (taskId: string, assetId: number) => del<{ detached: number }>(`/tasks/${taskId}/assets/${assetId}`),
  taskIntentAssets: (taskId: string) =>
    get<{ assets: IntentAsset[] }>(`/tasks/${taskId}/intent-assets`).then((r) => arr(r.assets)),

  // ---- companies (company + asset scope; the single source of ownership) ----
  companies: () => get<Company[]>("/companies").then(arr),
  company: (id: number) => get<{ company: Company; scope: ScopeRow[] }>(`/companies/${id}`),
  createCompany: (name: string, scope: CompanyScopeRule[]) =>
    post<{ id: number; created: boolean; scope_added?: number; scope_invalid?: number; scope_errors?: string[] }>(
      "/companies",
      {
        name,
        scope,
      },
    ),
  setCompanyLogo: (id: number, url: string) => put<{ logo_source: string }>(`/companies/${id}/logo`, { url }),
  resetCompanyLogo: (id: number) => put<{ logo_source: string }>(`/companies/${id}/logo`, { reset: true }),
  uploadCompanyLogo: (id: number, file: File) => {
    if (MOCK) {
      return fileAsDataURL(file).then((url) => put<{ logo_source: string }>(`/companies/${id}/logo`, { url }));
    }
    const form = new FormData();
    form.append("file", file);
    return httpMultipart<{ logo_source: string }>(`/companies/${id}/logo`, form);
  },
  addCompanyScope: (id: number, scope: CompanyScopeRule[], reason = "") =>
    post<CompanyScopeMutation>(`/companies/${id}/scope`, {
      scope,
      reason,
    }),
  updateCompanyScope: (id: number, scope: CompanyScopeRule[], reason = "") =>
    post<CompanyScopeMutation>(`/companies/${id}/scope`, {
      scope,
      reason,
      reset: true,
    }),
  deleteCompany: (id: number, deleteAssets = false) =>
    http<{ deleted: number; assets_deleted: number }>(`/companies/${id}`, {
      method: "DELETE",
      body: JSON.stringify({ delete_assets: deleteAssets }),
    }),
  companyAuthorizations: (companyId: number) =>
    get<{ items: CompanyAuthorization[] }>(`/companies/${companyId}/authorizations`),
  companyCreateAuthorization: (companyId: number, input: CompanyAuthorizationCreate) =>
    post<CompanyAuthorization>(`/companies/${companyId}/authorizations`, input),
  companyRevokeAuthorization: (companyId: number, authorizationId: number, reason: string) =>
    post<CompanyAuthorization>(`/companies/${companyId}/authorizations/${authorizationId}/revoke`, { reason }),

  // ---- internal proxy nodes (remote runner link) ----
  proxyNodes: (params?: {
    company_id?: number;
    q?: string;
    status?: string;
    mode?: string;
    channel?: string;
    abnormal?: boolean;
    limit?: number;
    cursor?: number;
  }) => {
    const sp = new URLSearchParams();
    if (params?.company_id) sp.set("company_id", String(params.company_id));
    if (params?.q) sp.set("q", params.q);
    if (params?.status) sp.set("status", params.status);
    if (params?.mode) sp.set("mode", params.mode);
    if (params?.channel) sp.set("channel", params.channel);
    if (params?.abnormal) sp.set("abnormal", "true");
    if (params?.limit) sp.set("limit", String(params.limit));
    if (params?.cursor) sp.set("cursor", String(params.cursor));
    return get<{ items: ProxyNode[]; next_cursor: number }>(`/proxy/nodes?${sp}`);
  },
  proxyNode: (id: string) => get<{ node: ProxyNode; audit_tail: ProxyAuditEvent[] }>(`/proxy/nodes/${id}`),
  proxyCreateNode: (input: {
    name: string;
    company_id: number;
    execution_mode: "worker" | "tunnel";
    build_channel?: "modern" | "legacy";
    labels?: Record<string, string>;
    capacity?: number;
  }) => post<ProxyNode>("/proxy/nodes", input),
  proxyPatchNode: (id: string, input: { name?: string; labels?: Record<string, string>; capacity?: number }) =>
    patch<ProxyNode>(`/proxy/nodes/${id}`, input),
  proxyApproveNode: (id: string) => post<ProxyNode>(`/proxy/nodes/${id}/approve`),
  proxyEnrollmentToken: (id: string, input?: { proxy_url?: string }) =>
    post<ProxyEnrollmentCommand>(`/proxy/nodes/${id}/enrollment-token`, input ?? {}),
  proxyRejectNode: (id: string, reason: string) => post<ProxyNode>(`/proxy/nodes/${id}/reject`, { reason }),
  proxyDrainNode: (id: string, reason: string) => post<ProxyNode>(`/proxy/nodes/${id}/drain`, { reason }),
  proxyRevokeNode: (id: string, reason: string) => post<ProxyNode>(`/proxy/nodes/${id}/revoke`, { reason }),
  proxyDeleteNode: (id: string) => del<{ ok: boolean }>(`/proxy/nodes/${id}`),
  proxyNodeAudit: (id: string, limit = 100) =>
    get<{ items: ProxyAuditEvent[]; next_cursor: number }>(`/proxy/nodes/${id}/audit?limit=${limit}`),
  proxyAudit: (params?: {
    company_id?: number;
    node_id?: string;
    task_id?: number;
    kind?: "connect" | "dns" | "handshake";
    decision?: "allow" | "deny";
    q?: string;
    from?: string;
    to?: string;
    limit?: number;
  }) => {
    const sp = new URLSearchParams();
    if (params?.company_id) sp.set("company_id", String(params.company_id));
    if (params?.node_id) sp.set("node_id", params.node_id);
    if (params?.task_id) sp.set("task_id", String(params.task_id));
    if (params?.kind) sp.set("kind", params.kind);
    if (params?.decision) sp.set("decision", params.decision);
    if (params?.q) sp.set("q", params.q);
    if (params?.from) sp.set("from", params.from);
    if (params?.to) sp.set("to", params.to);
    if (params?.limit) sp.set("limit", String(params.limit));
    return get<{
      items: ProxyAccessAuditItem[];
      next_cursor: number;
      from: string;
      to: string;
    }>(`/proxy/audit?${sp}`);
  },
  proxySummary: (companyId?: number) =>
    get<ProxyNodeSummary>(`/proxy/summary${companyId ? `?company_id=${companyId}` : ""}`),
  proxyCoverage: (companyId?: number) =>
    get<ProxyCoverageResponse>(`/proxy/coverage${companyId ? `?company_id=${companyId}` : ""}`),
  proxyReachabilityProbe: (body: {
    company_id: number;
    node_id?: string;
    target: string;
    port: number;
    scheme: "http-connect" | "socks5";
  }) => post<ProxyProbeResult>("/proxy/reachability/probe", body),

  taskExecution: (taskId: string | number) => get<TaskExecutionBinding>(`/tasks/${taskId}/execution`),
  taskPreflight: (
    taskId: string | number,
    input?: {
      worker_runner_id?: string;
      egress_runner_id?: string;
      local_worker?: boolean;
      required_capabilities?: string[];
      ttl_seconds?: number;
      max_streams?: number;
    },
  ) => post<TaskPreflightResult>(`/tasks/${taskId}/execution/preflight`, input ?? {}),
  taskVerifyExecution: (taskId: string | number, input?: { probe_url?: string; timeout_seconds?: number }) =>
    post<TaskVerifyResult>(`/tasks/${taskId}/execution/verify`, input ?? {}),
  taskReleaseExecution: (taskId: string | number, reason: string) =>
    post<{ released: boolean }>(`/tasks/${taskId}/execution/release`, { reason }),

  // ---- exploration (per task) ----
  frontier: (task?: string) => get<TaskNode[]>(`/exploration/frontier${tq(task)}`).then(arr),
  findings: (task?: string, company?: string) => {
    const p = new URLSearchParams();
    if (task) p.set("task", task);
    if (company) p.set("company", company);
    const qs = p.toString();
    return get<Finding[]>(`/exploration/findings${qs ? `?${qs}` : ""}`).then(arr);
  },
  findingsPage: (q: FindingQuery) => {
    const p = findingFilterParams(q);
    p.set("page", String(q.page));
    p.set("limit", String(q.pageSize));
    return get<FindingsPage>(`/exploration/findings?${p.toString()}`);
  },
  findingGroups: (q: FindingQuery) => {
    const p = findingFilterParams(q);
    p.set("page", String(q.page));
    p.set("limit", String(q.pageSize));
    return get<FindingGroupsPage>(`/exploration/findings/groups?${p.toString()}`);
  },
  // findingAssetTree fetches the left-side tree of the "by asset" view: only assets with
  // findings and their ancestors, nodes carrying subtree aggregate counts. Not paginated — the tree is a navigation structure, fetched in one go.
  findingAssetTree: (q: Omit<FindingQuery, "page" | "pageSize">) =>
    get<FindingAssetTree>(`/exploration/findings/asset-tree?${findingFilterParams(q).toString()}`),
  findingStats: (company?: string) =>
    get<FindingStats>(`/exploration/findings/stats${company ? `?company=${encodeURIComponent(company)}` : ""}`),
  // exportFindings triggers the findings page export and downloads the file. scope=selected
  // sends ids (a finding_id list); scope=filtered sends the current filters (the FindingQuery filter fields); scope=all ignores filters.
  exportFindings: async (opts: {
    format: "md-single" | "md-zip" | "csv" | "json";
    scope: "filtered" | "all" | "selected";
    filters?: Omit<FindingQuery, "page" | "pageSize">;
    ids?: string[];
  }) => {
    const p = new URLSearchParams({ format: opts.format, scope: opts.scope });
    if (opts.scope === "selected") {
      p.set("ids", (opts.ids ?? []).join(","));
    } else if (opts.scope === "filtered" && opts.filters) {
      for (const [k, v] of findingFilterParams(opts.filters)) p.set(k, v);
    }
    const r = await apiFetch(`/exploration/findings/export?${p.toString()}`);
    if (!r.ok) throw new Error(t("Export failed: {error}", { error: r.status }));
    const blob = await r.blob();
    // Prefer the backend's Content-Disposition for the filename; fall back to a default name.
    const disp = r.headers.get("Content-Disposition") ?? "";
    const m = disp.match(/filename="?([^"]+)"?/);
    const filename = m?.[1] ?? `findings-export`;
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  },
  getFinding: (id: string, contextTaskId?: string) =>
    get<Finding>(
      `/exploration/findings/${id}${contextTaskId ? `?context_task=${encodeURIComponent(contextTaskId)}` : ""}`,
    ),
  listFindingCases: (taskId: string, limit = 50) =>
    get<{ task_id: string; items: FindingCase[] }>(
      `/tasks/${encodeURIComponent(taskId)}/finding-cases?limit=${Math.max(1, Math.min(200, limit))}`,
    ).then((r) => ({ taskId: r.task_id, items: arr(r.items) })),
  createFindingCase: (
    taskId: string,
    input: { finding_ids: number[]; title?: string; summary?: string; severity?: Severity },
  ) => post<FindingCase>(`/tasks/${encodeURIComponent(taskId)}/finding-cases`, input),
  getFindingCase: (caseId: string) => get<FindingCase>(`/exploration/finding-cases/${encodeURIComponent(caseId)}`),
  mergeFindingCase: (caseId: string, findingIds: number[]) =>
    post<FindingCase>(`/exploration/finding-cases/${encodeURIComponent(caseId)}/merge`, {
      finding_ids: findingIds,
    }),
  detachFindingCaseMember: (caseId: string, findingId: number, reason: string) =>
    post<FindingCase>(`/exploration/finding-cases/${encodeURIComponent(caseId)}/detach`, {
      finding_id: findingId,
      reason,
    }),
  reviewFindingCase: (
    caseId: string,
    input: {
      finding_id: number;
      decision: FindingCaseDecision;
      reason?: string;
      root_cause_evidence?: string;
    },
  ) => post<FindingCaseReview>(`/exploration/finding-cases/${encodeURIComponent(caseId)}/review`, input),
  updateFindingCaseReport: (
    caseId: string,
    input: {
      expected_version: number;
      title?: string;
      summary?: string;
      severity?: Severity;
      report?: string;
    },
  ) => patch<FindingCase>(`/exploration/finding-cases/${encodeURIComponent(caseId)}/report`, input),
  ensureFindingReportZH: (id: string) => post<{ report_zh: string }>(`/exploration/findings/${id}/report/zh`, {}),
  findingTraffic: (id: string, contextTask?: string) =>
    get<FindingTraffic>(
      `/exploration/findings/${id}/traffic${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
    ),
  bindFindingTraffic: (id: string, traffic_refs: TrafficEvidenceRef[], contextTask?: string) =>
    post<FindingTraffic>(
      `/exploration/findings/${id}/traffic${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { traffic_refs },
    ),
  editFindingTraffic: (
    id: string,
    bindingId: string,
    version: number,
    fields: { role: TrafficEvidenceRole; note: string },
    contextTask?: string,
  ) =>
    patch<FindingTraffic>(
      `/exploration/findings/${id}/traffic/${bindingId}${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { version, ...fields },
    ),
  removeFindingTraffic: (id: string, bindingId: string, version: number, contextTask?: string) =>
    del<FindingTraffic>(
      `/exploration/findings/${id}/traffic/${bindingId}${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { version },
    ),
  orderFindingTraffic: (id: string, binding_ids: string[], version: number, contextTask?: string) =>
    http<FindingTraffic>(
      `/exploration/findings/${id}/traffic/order${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
      { method: "PUT", body: JSON.stringify({ binding_ids, version }) },
    ),
  findingTrafficDetail: (id: string, bindingId: string, contextTask?: string) =>
    get<FindingTrafficDetail>(
      `/exploration/findings/${id}/traffic/${bindingId}${contextTask ? `?context_task=${encodeURIComponent(contextTask)}` : ""}`,
    ),
  findingTrafficBody: (
    id: string,
    bindingId: string,
    side: "request" | "response",
    offset: number,
    contextTask?: string,
  ) =>
    get<EvidenceBodyPreview>(
      `/exploration/findings/${id}/traffic/${bindingId}/body?side=${side}&offset=${offset}${contextTask ? `&context_task=${encodeURIComponent(contextTask)}` : ""}`,
    ),
  downloadFindingTrafficBody: async (
    id: string,
    bindingId: string,
    side: "request" | "response",
    contextTask?: string,
  ) => {
    const response = await apiFetch(
      `/exploration/findings/${id}/traffic/${bindingId}/body?side=${side}&download=1${contextTask ? `&context_task=${encodeURIComponent(contextTask)}` : ""}`,
    );
    if (!response.ok) {
      const error = await response.json().catch(() => ({ error: t("Download failed") }));
      throw new Error(error.error ?? t("Download failed"));
    }
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `evidence-${bindingId}-${side}.bin`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  },
  // Vulnerability lineage: the subgraph (nodes + edges) from the vulnerability node back to the task's initial node.
  findingLineage: (id: string) => get<{ nodes: TaskNode[]; edges: Edge[] }>(`/exploration/findings/${id}/lineage`),
  setFindingStatus: (id: string, status: FindingStatus) => patch<Finding>(`/exploration/findings/${id}`, { status }),
  setFindingReportState: (id: string, report_state: FindingReportState) =>
    patch<Finding>(`/exploration/findings/${id}`, { report_state }),
  // Bulk triage: one transaction server-side, with a per-id result. Unknown ids
  // come back as found=false instead of failing the whole batch.
  bulkSetFindingStatus: (ids: string[], status: FindingStatus) =>
    post<{ updated: number; missing: number; results: { id: number; found: boolean; changed: boolean }[] }>(
      "/exploration/findings/bulk-status",
      { ids: ids.map(Number), status },
    ),
  bulkSetFindingReportState: (ids: string[], report_state: FindingReportState) =>
    post<{ updated: number; missing: number; results: { id: number; found: boolean; changed: boolean }[] }>(
      "/exploration/findings/bulk-report-state",
      { ids: ids.map(Number), report_state },
    ),
  setFindingSeverity: (id: string, severity: Severity) => patch<Finding>(`/exploration/findings/${id}`, { severity }),
  // Save a vulnerability's name/class/severity in one call (inline edit in the findings list); only present fields are sent.
  updateFinding: (
    id: string,
    fields: {
      name?: string;
      vulnclass?: string;
      severity?: Severity;
      status?: FindingStatus;
      report_state?: FindingReportState;
    },
  ) => patch<Finding>(`/exploration/findings/${id}`, fields),
  // Delete a vulnerability: removes the findings record + the source exploration node (gone from the findings list, the task findings tab, and the exploration graph together).
  deleteFinding: (id: string) => del<{ deleted: boolean; id: number }>(`/exploration/findings/${id}`),
  findingRetests: (id: string) =>
    get<{ retests: FindingRetest[] }>(`/exploration/findings/${encodeURIComponent(id)}/retests`).then((r) =>
      arr(r.retests),
    ),
  activeFindingRetests: () =>
    get<{ retests: ActiveFindingRetest[] }>("/exploration/findings/retests/active").then((r) => arr(r.retests)),
  startFindingRetest: (id: string, notes: string) =>
    post<{ retest: FindingRetest; created: boolean }>(`/exploration/findings/${encodeURIComponent(id)}/retests`, {
      notes,
    }),
  deepenFinding: (id: string, description: string) =>
    post<FindingDeepenResponse>(`/exploration/findings/${id}/deepen`, { description }),
  intents: (task?: string) => get<TaskNode[]>(`/exploration/intents${tq(task)}`).then(arr),
  tokenStats: (task?: string) =>
    get<{ workers: TokenUsage[]; sessions: SessionTokenUsage[]; total: TokenTotal }>(
      `/exploration/tokens${tq(task)}`,
    ).then((r) => ({
      workers: arr(r.workers),
      sessions: arr(r.sessions),
      total: r.total,
    })),
  tokenDaily: (days = 30) => get<DailyTokenBucket[]>(`/tokens/daily?days=${days}`).then(arr),
  conversationTokens: () =>
    get<ConvTokenSummary[]>("/tokens/conversations")
      .then(arr)
      .catch(() => [] as ConvTokenSummary[]),
  explorationGraph: (task?: string) => get<{ nodes: TaskNode[]; edges: Edge[] }>(`/exploration/graph${tq(task)}`),
  // Broadcast board: exploration nodes paginated by creation order on the server (newest first by default).
  explorationNodes: (task: string, query: ExplorationNodeQuery = {}) => {
    const q = new URLSearchParams();
    if (task) q.set("task", task);
    q.set("page", String(query.page ?? 1));
    q.set("size", String(query.size ?? 20));
    if (query.kinds?.length) q.set("kind", query.kinds.join(","));
    if (query.states?.length) q.set("state", query.states.join(","));
    if (query.q?.trim()) q.set("q", query.q.trim());
    if (query.order === "asc") q.set("order", "asc");
    return get<ExplorationNodePage>(`/exploration/nodes?${q.toString()}`).then((r) => ({
      items: arr(r.items),
      total: r.total ?? 0,
      page: r.page ?? 1,
      size: r.size ?? query.size ?? 20,
      edges: arr(r.edges),
      refs: r.refs ?? {},
      assets: r.assets ?? {},
      asset_refs: r.asset_refs ?? {},
    }));
  },
  activity: (task?: string, opts?: { intent?: string; since?: number; limit?: number }) => {
    const q = new URLSearchParams();
    if (task) q.set("task", task);
    if (opts?.intent) q.set("intent", opts.intent);
    if (opts?.since) q.set("since", String(opts.since));
    if (opts?.limit) q.set("limit", String(opts.limit));
    return get<{ items: Activity[]; cursor: number }>(`/exploration/activity?${q.toString()}`).then((r) => ({
      items: arr(r.items),
      cursor: r.cursor ?? 0,
    }));
  },
  activityDetail: (id: number, task?: string) => get<{ detail: string }>(`/exploration/activity/${id}${tq(task)}`),
  // Reverse-paginated session history. session = "main" | "plan" | "intent:<id>".
  // before=0 → latest page; before=<id> → the older page ending before that id.
  // snapshotCursor is the TASK-level max id at query time — open the task SSE at
  // since=snapshotCursor so history (id≤cursor) and the live tail (id>cursor) meet
  // gap-free. hasMore = still-older steps exist (drives scroll-up loading).
  activityHistory: (task: string, session: string, before = 0, limit = 200) => {
    const q = new URLSearchParams({ session, limit: String(limit) });
    if (task) q.set("task", task);
    if (before > 0) q.set("before", String(before));
    return get<{ items: Activity[]; snapshot_cursor: number; earliest_cursor: number; has_more: boolean }>(
      `/exploration/activity/history?${q.toString()}`,
    ).then((r) => ({
      items: arr(r.items),
      snapshotCursor: r.snapshot_cursor ?? 0,
      earliestCursor: r.earliest_cursor ?? 0,
      hasMore: !!r.has_more,
    }));
  },
  // Paged worker (intent) session list — reaches past the legacy fixed 300 cap.
  // before=0 → newest page; before=<id> → older page. has_more = older intents exist.
  intentsPage: (task: string, before = 0, limit = 300) => {
    const q = new URLSearchParams({ limit: String(limit) });
    if (task) q.set("task", task);
    q.set("before", String(before > 0 ? before : 0));
    q.set("page", "1"); // marker so the backend returns the paged {items,has_more} shape
    return get<{ items: TaskNode[]; has_more: boolean }>(`/exploration/intents?${q.toString()}`).then((r) => ({
      items: arr(r.items),
      hasMore: !!r.has_more,
    }));
  },

  // Main-agent conversation segments of a task. Each segment is a resettable session
  // (clean transcript/context) over the same task; `current` is the writable one.
  mainSessions: (task: string) =>
    get<{ sessions: { seq: number; created_at: string }[]; current: number }>(
      `/exploration/main-sessions${tq(task)}`,
    ).then((r) => ({ sessions: arr(r.sessions), current: r.current ?? 0 })),
  // Start a fresh main-agent session segment (does not touch the task's graph/assets/goal).
  newMainSession: (task: string) =>
    post<{ seq: number; created_at: string; current: number }>(`/exploration/main-session/new${tq(task)}`),

  // ---- traffic / audit / report / chat ----
  audit: (task?: string) => get<Audit>(`/audit${tq(task)}`),
  traffic: (
    page = 0,
    size = 100,
    host = "",
    method = "",
    q = "",
    opts: {
      body?: string;
      path?: string;
      status?: string;
      rewritten?: string;
      respMin?: string;
      respMax?: string;
      sort?: string;
      order?: string;
      company?: number | null;
    } = {},
  ) =>
    get<TrafficResp>(
      `/traffic?page=${page}&size=${size}` +
        (host ? `&host=${encodeURIComponent(host)}` : "") +
        (method && method !== "all" ? `&method=${encodeURIComponent(method)}` : "") +
        (q ? `&q=${encodeURIComponent(q)}` : "") +
        (opts.body ? `&body=${encodeURIComponent(opts.body)}` : "") +
        (opts.path ? `&path=${encodeURIComponent(opts.path)}` : "") +
        (opts.status && opts.status !== "all" ? `&status=${encodeURIComponent(opts.status)}` : "") +
        (opts.rewritten && opts.rewritten !== "all" ? `&rewritten=${encodeURIComponent(opts.rewritten)}` : "") +
        (opts.respMin ? `&resp_min=${encodeURIComponent(opts.respMin)}` : "") +
        (opts.respMax ? `&resp_max=${encodeURIComponent(opts.respMax)}` : "") +
        (opts.sort ? `&sort=${encodeURIComponent(opts.sort)}` : "") +
        (opts.order ? `&order=${encodeURIComponent(opts.order)}` : "") +
        (opts.company ? `&company=${opts.company}` : ""),
    ),
  trafficExchange: (id: string) => get<TrafficDetail>(`/traffic/exchange?id=${encodeURIComponent(id)}`),
  // One page of a WebSocket/SSE exchange's messages, in order.
  trafficStream: (id: string, offset = 0, limit = 50, direction: TrafficStreamDirection = "") =>
    get<TrafficStreamPage>(
      `/traffic/stream?exchange=${encodeURIComponent(id)}&offset=${offset}&limit=${limit}${direction ? `&direction=${direction}` : ""}`,
    ),
  // Raw bytes of one stored blob (a full message payload or an oversized body).
  // The JSON-only `get` cannot carry binary, hence the direct fetch.
  trafficBlob: async (hash: string) => {
    if (MOCK) throw new Error(t("Blob download is not available in mock mode"));
    const r = await apiFetch(`/traffic/blob?hash=${encodeURIComponent(hash)}`);
    if (!r.ok) throw new Error(t("Blob download failed: {error}", { error: r.status }));
    return new Uint8Array(await r.arrayBuffer());
  },
  // Re-sends an edited request through the proxy (bypasses capture rewrite rules
  // unless req.apply_rules is true). Errors carry the HTTP status (ApiError):
  // 413 body too large, 502 proxy/upstream, 503 capture off, 504 timeout.
  trafficReplay: async (req: TrafficReplayRequest) => {
    if (MOCK) throw new Error(t("Replay is not available in mock mode"));
    return post<TrafficReplayResult>(`/traffic/replay`, {
      ...req,
      apply_rules: Boolean(req.apply_rules),
    });
  },
  // Imports a raw HAR 1.2 JSON document into the traffic store.
  trafficImportHAR: async (rawJSON: string): Promise<TrafficHARImportResult> => {
    if (MOCK) throw new Error(t("HAR import is not available in mock mode"));
    return http<TrafficHARImportResult>(`/traffic/import/har`, {
      method: "POST",
      body: rawJSON,
    });
  },
  // Exports filtered traffic as a HAR 1.2 file download and returns truncation metadata.
  trafficExportHAR: async (
    opts: {
      host?: string;
      method?: string;
      q?: string;
      body?: string;
      path?: string;
      status?: string;
      rewritten?: string;
      respMin?: string;
      respMax?: string;
    } = {},
  ): Promise<TrafficHARExportMeta> => {
    if (MOCK) throw new Error(t("HAR export is not available in mock mode"));
    const qs = new URLSearchParams();
    if (opts.host) qs.set("host", opts.host);
    if (opts.method && opts.method !== "all") qs.set("method", opts.method);
    if (opts.q) qs.set("q", opts.q);
    if (opts.body) qs.set("body", opts.body);
    if (opts.path) qs.set("path", opts.path);
    if (opts.status && opts.status !== "all") qs.set("status", opts.status);
    if (opts.rewritten && opts.rewritten !== "all") qs.set("rewritten", opts.rewritten);
    if (opts.respMin) qs.set("resp_min", opts.respMin);
    if (opts.respMax) qs.set("resp_max", opts.respMax);
    const suffix = qs.toString();
    const r = await apiFetch(`/traffic/export/har${suffix ? `?${suffix}` : ""}`);
    if (!r.ok) {
      let msg = String(r.status);
      try {
        const payload = (await r.json()) as { error?: unknown };
        if (typeof payload.error === "string" && payload.error.trim()) msg = payload.error.trim();
      } catch {
        // Keep status fallback.
      }
      throw new ApiError(t("HAR export failed: {error}", { error: msg }), r.status);
    }
    const blob = await r.blob();
    const exported = Number(r.headers.get("X-SUNCROW-HAR-Exported") ?? "0") || 0;
    const matched = Number(r.headers.get("X-SUNCROW-HAR-Matched") ?? "0") || 0;
    const truncated = r.headers.get("X-SUNCROW-HAR-Truncated") === "true";
    const truncatedReason = r.headers.get("X-SUNCROW-HAR-Truncated-Reason") ?? undefined;
    const objectUrl = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = objectUrl;
    a.download = "suncrow-traffic.har";
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(objectUrl);
    return { exported, matched, truncated, truncatedReason };
  },
  trafficHosts: () => get<{ hosts: TrafficHost[] }>(`/traffic/hosts`),
  trafficImportAssets: (body: {
    company_id: number;
    hosts?: string[];
    include_services?: boolean;
    include_endpoints?: boolean;
    max_hosts?: number;
  }) => post<{ result: TrafficAssetImportResult; truncated?: boolean }>("/traffic/assets/import", body),
  trafficDeleteHost: (host: string) => del<{ deleted: number }>(`/traffic?host=${encodeURIComponent(host)}`),
  trafficDeleteHosts: (hosts: string[]) => del<{ deleted: number }>(`/traffic/hosts`, { hosts }),
  // Purges every exchange and compacts the index; `reclaimed` is the bytes of
  // index handed back to the filesystem. Evidence bound to findings is kept.
  trafficDeleteAll: () => del<{ deleted: number; reclaimed: number }>(`/traffic/all`),

  // ---- capture-proxy constrained Go tampering hooks (P4.2, admin-only) ----
  trafficHooks: () => get<TamperHooksListResp>(`/traffic/hooks`),
  createTrafficHook: (body: TamperHookInput) => post<TamperHook>(`/traffic/hooks`, { ...body, enabled: false }),
  updateTrafficHook: (id: number, body: TamperHookInput) => put<TamperHook>(`/traffic/hooks/${id}`, body),
  deleteTrafficHook: (id: number) => del<{ deleted: boolean }>(`/traffic/hooks/${id}`),
  toggleTrafficHook: (id: number, enabled: boolean) => post<TamperHook>(`/traffic/hooks/${id}/toggle`, { enabled }),
  trafficHookVersions: (id: number) => get<{ versions: TamperHookVersion[] }>(`/traffic/hooks/${id}/versions`),
  rollbackTrafficHook: (id: number, version: number) => post<TamperHook>(`/traffic/hooks/${id}/rollback`, { version }),
  dryRunTrafficHook: (body: TamperDryRunRequest) => post<TamperDryRunResult>(`/traffic/hooks/dry-run`, body),

  // ---- app settings (runtime toggles) ----
  settings: () => get<Settings>(`/settings`),
  setSettings: (patch: Partial<Settings>) => put<Settings>(`/settings`, patch),
  noiseStatus: () => get<import("@/lib/types").NoiseStatus>(`/settings/noise`),
  geoipStatus: () => get<import("@/lib/types").GeoIPStatus>(`/system/geoip`),
  setGeoipSettings: (patch: { auto_update?: boolean; source?: string; license_key?: string }) =>
    put<import("@/lib/types").GeoIPStatus>(`/system/geoip`, patch),
  updateGeoip: (patch: { source?: string; license_key?: string }) =>
    post<{ result: import("@/lib/types").GeoIPUpdateResult; status: import("@/lib/types").GeoIPStatus }>(
      `/system/geoip/update`,
      patch,
    ),
  reloadGeoip: () => post<{ refreshed: number; status: import("@/lib/types").GeoIPStatus }>(`/system/geoip/reload`, {}),
  // Run a real "test" search with the given (or saved) config to verify it works.
  testWebSearch: (patch: {
    web_search_backend?: string;
    web_search_proxy?: string;
    brave_search_api_key?: string;
    tavily_search_api_key?: string;
    keenable_search_api_key?: string;
  }) => post<{ ok: boolean; error?: string; count?: number; backend?: string }>(`/settings/web-search/test`, patch),

  // ---- Vulnerability IM push ----
  // Channels are multi-instance resources (several bots of the same kind, each with its own
  // filter rules), so they form their own group instead of the flat settings key/value store.
  notifyMeta: () => get<NotificationMeta>(`/notify/meta`),
  notifyChannels: () => get<{ channels: NotificationChannel[] }>(`/notify/channels`).then((r) => arr(r.channels)),
  notifyCreateChannel: (payload: {
    name: string;
    kind: string;
    enabled?: boolean;
    mode?: string;
    config: Record<string, unknown>;
    filter?: NotificationFilter;
    rate_per_min?: number;
  }) => post<{ id: number }>(`/notify/channels`, payload),
  // PATCH semantics: submit only the fields to change. Passing a masked config value back as-is means "keep the current value".
  notifyUpdateChannel: (
    id: number,
    payload: {
      name?: string;
      kind?: string;
      enabled?: boolean;
      mode?: string;
      config?: Record<string, unknown>;
      filter?: NotificationFilter;
      rate_per_min?: number;
    },
  ) => patch<{ id: number }>(`/notify/channels/${id}`, payload),
  notifyDeleteChannel: (id: number) => del<{ ok: boolean }>(`/notify/channels/${id}`),
  // Send a test message synchronously; on failure the backend returns the channel's raw error for configuration troubleshooting.
  notifyTestChannel: (id: number) => post<{ ok: boolean; latency_ms: number }>(`/notify/channels/${id}/test`),
  notifyDeliveries: (q: { channelId?: number; state?: string; page?: number; pageSize?: number } = {}) => {
    const p = new URLSearchParams();
    if (q.channelId) p.set("channel_id", String(q.channelId));
    if (q.state) p.set("state", q.state);
    p.set("page", String(q.page ?? 1));
    p.set("page_size", String(q.pageSize ?? 50));
    return get<{ deliveries: NotificationDelivery[]; total: number; page: number; page_size: number }>(
      `/notify/deliveries?${p.toString()}`,
    ).then((r) => ({ ...r, deliveries: arr(r.deliveries) }));
  },
  notifyRetryDelivery: (id: number) => post<{ ok: boolean }>(`/notify/deliveries/${id}/retry`),

  // ---- Inbound chat bridge ----
  // One bridge per chat app kind. PUT semantics: omitted fields keep their stored value, and a masked
  // config value sent back as-is keeps the stored secret.
  chatBridges: () => get<ChatBridge[]>(`/chat-bridges`).then(arr),
  chatBridgeSave: (
    kind: string,
    payload: {
      enabled?: boolean;
      config?: Record<string, unknown>;
      allowed_chats?: string[];
      allowed_users?: string[];
      share_text?: boolean;
    },
  ) => put<ChatBridge>(`/chat-bridges/${encodeURIComponent(kind)}`, payload),
  // Asks the chat app which bot the stored token belongs to; sends no message.
  chatBridgeTest: (kind: string) =>
    post<{ ok: boolean; bot: ChatBridgeIdentity; latency_ms: number }>(
      `/chat-bridges/${encodeURIComponent(kind)}/test`,
    ),
  chatBridgeLinks: (kind: string) =>
    get<ChatBridgeUserLink[]>(`/chat-bridges/${encodeURIComponent(kind)}/links`).then(arr),
  chatBridgeLinkSet: (kind: string, chatUserId: string, userId: number) =>
    put<ChatBridgeUserLink>(`/chat-bridges/${encodeURIComponent(kind)}/links/${encodeURIComponent(chatUserId)}`, {
      user_id: userId,
    }),
  chatBridgeLinkDelete: (kind: string, chatUserId: string) =>
    del<void>(`/chat-bridges/${encodeURIComponent(kind)}/links/${encodeURIComponent(chatUserId)}`),
  report: async (task?: string) => {
    if (MOCK) return mockReport(task);
    const r = await apiFetch(`/report${tq(task)}`);
    if (!r.ok) throw new Error(t("Report failed: {error}", { error: r.status }));
    return r.text();
  },
  chatMentions: (kind: string, query: string, signal?: AbortSignal, cursor = "") =>
    http<{ items: ChatMention[]; next_cursor?: string }>(
      `/chat/mentions?${new URLSearchParams({ kind, q: query, cursor })}`,
      { signal },
    ),
  chat: (message: string, task?: string, attachments?: ChatAttachment[], seg?: number) =>
    post<{ reply: string; mode: string }>(`/chat${tq(task)}`, { message, attachments, seg }),
  chatStatus: (taskId: string) => get<{ running: boolean }>(`/tasks/${taskId}/chat/status`),
  // Option 1, file upload: lands in the session/task working directory uploads/, returning a relative path the agent can Read.
  chatUpload: async (scope: "task" | "session" | "staging", id: string, files: File[]) => {
    const totalSize = files.reduce((total, file) => total + file.size, 0);
    if (totalSize > MAX_CHAT_UPLOAD_BYTES) {
      throw new Error(t("Files exceed the 512 MiB upload limit (combined size)."));
    }
    if (MOCK)
      return {
        attachments: files.map((f) => ({
          name: f.name,
          path: `uploads/${f.name}`,
          size: f.size,
          abs: `/mock/${f.name}`,
        })),
      };
    const fd = new FormData();
    for (const f of files) fd.append("file", f);
    const r = await apiFetch(`/chat/upload?scope=${scope}&id=${encodeURIComponent(id)}`, {
      method: "POST",
      body: fd,
    });
    if (!r.ok) throw new Error(t("Upload failed: {error}", { error: `${r.status} ${await r.text()}` }));
    return r.json() as Promise<{ attachments: ChatAttachment[] }>;
  },
  stopChat: (taskId: string) => post<{ status: string }>(`/tasks/${taskId}/chat/stop`, {}),
  gc: (ttl = 86400) => post<{ removed: number }>(`/gc?ttl=${ttl}`, {}),

  // ---- LLM ----
  getLLM: () =>
    get<{
      configured: boolean;
      provider: string;
      model: string;
      base_url: string;
      proxy?: string;
      key_set: boolean;
      rate_per_second?: number;
      rate_per_minute?: number;
      context_window_k?: number;
      thinking_type?: string;
      reasoning_effort?: string;
    }>("/llm"),
  setLLM: (
    provider: string,
    model: string,
    base_url: string,
    api_key: string,
    rate_per_second = 0,
    rate_per_minute = 0,
    proxy = "",
    context_window_k = 0,
  ) => post("/llm", { provider, model, base_url, proxy, api_key, rate_per_second, rate_per_minute, context_window_k }),
  testLLM: (
    provider: string,
    model: string,
    base_url: string,
    api_key: string,
    proxy = "",
    thinking_type = "",
    reasoning_effort = "",
    profile_id?: number,
    streaming = true, // test with the profile's real streaming mode so "streaming works, non-streaming does not" never leaks into conversations
    session_header_key = "", // non-empty = the test request also carries this custom session header (value is a one-off session id)
    user_agent = "", // non-empty = the test overrides the User-Agent header with this value
    custom_headers = "",
    max_tokens_field?: string, // ""=max_tokens | "max_completion_tokens"; omitted = the stored profile's choice
    mode: "chat" | "agent" = "chat", // agent = prove tool call -> tool result -> model continuation
  ) =>
    // reply = the model's actual reply (truncated); the backend marks a profile that replies with nothing as failed
    post<{ ok: boolean; error?: string; latency_ms?: number; model?: string; reply?: string; tool_calls?: number }>(
      "/llm/test",
      {
        provider,
        model,
        base_url,
        proxy,
        api_key,
        thinking_type,
        reasoning_effort,
        profile_id,
        streaming,
        session_header_key,
        user_agent,
        custom_headers,
        max_tokens_field,
        mode,
      },
    ),
  llmProfiles: () => get<{ profiles: LLMProfile[] }>("/llm/profiles").then((r) => arr(r.profiles)),
  saveLLMProfile: (p: {
    id?: number; // omit/0 = create; set = update that profile
    name: string;
    key_group?: string; // logical provider/model group shared by interchangeable keys
    format: string;
    model: string;
    base_url?: string;
    proxy?: string;
    api_key?: string; // blank on update keeps the existing key
    rate_per_second?: number;
    rate_per_minute?: number;
    context_window_k?: number;
    // Cost ledger, EUR per 1M tokens; 0 = unset. Sent on every save, which rewrites all four.
    price_input_per_m?: number;
    price_output_per_m?: number;
    price_cache_read_per_m?: number;
    price_cache_write_per_m?: number;
    thinking_type?: string; // ""(not sent)|"disabled"|"enabled"
    reasoning_effort?: string; // ""(not sent)|"low"|"medium"|"high"|"xhigh"|"max"
    priority?: number; // pool order position; higher is used first
    pool_exclude?: boolean; // true = not a failover target
    streaming?: boolean; // true (default) = streaming | false = non-streaming
    max_tokens?: number; // output cap per reply; 0 = not sent, the server default decides
    max_tokens_field?: string; // ""=max_tokens (default) | "max_completion_tokens" (openai format only)
    session_header_key?: string; // non-empty = send this HTTP header on every request, value = the current session id; "" = not sent
    user_agent?: string; // non-empty = override the User-Agent header on every request; "" = keep the default UA
    custom_headers?: string; // static Bedrock gateway headers; values are write-only
    clear_custom_headers?: boolean;
    retry?: LLMRetryOverride; // this profile's retry override; all zeros = follow the global retry policy
  }) => post<{ id: number }>("/llm/profiles", p),
  addLLMProfileKey: (
    profileId: string,
    body: { name: string; api_key: string; priority?: number; pool_exclude?: boolean },
  ) => post<{ id: number }>(`/llm/profiles/${profileId}/keys`, body),
  deleteLLMProfile: (id: string) => del<{ deleted: number }>(`/llm/profiles/${id}`),
  activateLLMProfile: (id: string) => post<{ ok: boolean }>("/llm/profiles/active", { id: Number(id) }),
  // The pool chain's actual order + each profile's breaker state.
  llmPool: () => get<LLMPoolStatus>("/llm/pool"),
  // Clear the breaker so the next call retries this profile immediately; no id = clear all.
  resetLLMPool: (id?: string) => post<LLMPoolStatus>("/llm/pool/reset", { id: id ? Number(id) : 0 }),
  // Last persisted connection and quota observations. A profile with no row is
  // still returned by the UI as unchecked.
  llmChecks: () => get<{ checks: LLMProviderCheck[] }>("/llm/checks").then((r) => arr(r.checks)),
  // Omit ids to check every profile. The backend caps one request at 100
  // profiles and fans out internally with bounded concurrency.
  runLLMChecks: (ids?: string[], mode: LLMCheckMode = "both") =>
    post<{ checks: LLMProviderCheck[] }>("/llm/checks", {
      ids: ids ? ids.map(Number).filter((id) => Number.isSafeInteger(id) && id > 0) : [],
      mode,
    }).then((r) => arr(r.checks)),
  // Global retry policy (count + interval for each of the five layers). All zeros = built-in defaults everywhere.
  llmRetryPolicy: () => get<LLMRetryPolicy>("/llm/retry-policy"),
  saveLLMRetryPolicy: (p: LLMRetryPolicy) => post<LLMRetryPolicy>("/llm/retry-policy", p),
  fetchLLMModels: (
    provider: string,
    base_url: string,
    api_key: string,
    proxy = "",
    profile_id?: number,
    session_header_key = "",
    user_agent = "",
  ) =>
    post<{ ok: boolean; error?: string; models?: string[] }>("/llm/models", {
      provider,
      base_url,
      api_key,
      proxy,
      profile_id,
      session_header_key,
      user_agent,
    }),

  // ---- agents ----
  agents: () => get<{ agents: Agent[] }>("/agents").then((r) => arr(r.agents)),
  getAgent: (key: string) => get<AgentDetail>(`/agents/${key}`),
  createAgent: (key: string, name: string, description = "") => post<Agent>("/agents", { key, name, description }),
  updateAgent: (key: string, name: string, description = "") =>
    patch<{ ok: boolean }>(`/agents/${key}`, { name, description }),
  deleteAgent: (key: string) => del<{ deleted: string }>(`/agents/${key}`),

  // ---- conversations (chat page) ----
  conversations: () => get<{ conversations: Conversation[] }>("/conversations").then((r) => arr(r.conversations)),
  createConversation: (agent_key: string, title = "", llm_profile_id?: number | null) =>
    post<Conversation>("/conversations", { agent_key, title, llm_profile_id: llm_profile_id ?? null }),
  updateConversation: (id: number, input: { title?: string; pinned?: boolean }) =>
    patch<Conversation>(`/conversations/${id}`, input),
  renameConversation: (id: number, title: string) => patch<Conversation>(`/conversations/${id}`, { title }),
  pinConversation: (id: number, pinned: boolean) => patch<Conversation>(`/conversations/${id}`, { pinned }),
  updateConversationProfile: (id: number, llm_profile_id: number | null) =>
    patch<{ ok: boolean }>(`/conversations/${id}/profile`, { llm_profile_id }),
  deleteConversation: (id: number) => del<{ deleted: number }>(`/conversations/${id}`),
  deleteConversations: (ids: number[]) =>
    post<{ items: { id: number; ok: boolean; error?: string }[] }>("/conversations/delete/batch", { ids }),
  // Incremental tail: steps after `since` (id ASC) — live poll + post-send fetch.
  conversationMessages: (id: number, since = 0) =>
    get<{ items: Activity[]; cursor: number; running: boolean }>(`/conversations/${id}/messages?since=${since}`).then(
      (r) => ({ items: arr(r.items), cursor: r.cursor ?? 0, running: !!r.running }),
    ),
  // Reverse pagination: the latest `limit` steps (before=0) or the page of older
  // steps ending before id `before`. hasMore = still-older steps exist.
  conversationHistory: (id: number, before = 0, limit = 200) => {
    const q = new URLSearchParams({ limit: String(limit) });
    if (before > 0) q.set("before", String(before));
    return get<{ items: Activity[]; cursor: number; running: boolean; hasMore: boolean }>(
      `/conversations/${id}/messages?${q.toString()}`,
    ).then((r) => ({ items: arr(r.items), cursor: r.cursor ?? 0, running: !!r.running, hasMore: !!r.hasMore }));
  },
  conversationMsgDetail: (id: number, seq: number) =>
    get<{ detail: string }>(`/conversations/${id}/messages/${seq}`).then((r) => r.detail ?? ""),
  sendConversationMessage: (id: number, message: string, attachments?: ChatAttachment[]) =>
    post<{ status: string }>(`/conversations/${id}/messages`, { message, attachments }),
  stopConversation: (id: number) => post<{ status: string }>(`/conversations/${id}/stop`, {}),
  saveAgentPrompt: (key: string, template: string, note = "") =>
    put<{ version: number }>(`/agents/${key}/prompt`, { template, note }),
  resetAgentPrompt: (key: string) => post<{ version: number }>(`/agents/${key}/prompt/reset`, {}),
  // Wrap-up prompt (the settlement prompt for timeout/step exhaustion); an empty prompt
  // clears the override and uses the built-in default; omitting max_turns leaves it untouched, passing 0 uses the built-in default turn count
  saveAgentWrapup: (key: string, prompt: string, maxTurns?: number) =>
    put<{ ok: boolean }>(`/agents/${key}/wrapup`, { prompt, max_turns: maxTurns }),
  resetAgentWrapup: (key: string) =>
    post<{ ok: boolean; wrapup_default: string; wrapup_max_turns_default: number }>(`/agents/${key}/wrapup/reset`, {}),
  // Task-level timeout wrap-up prompt (worker/planner only); an empty prompt clears the override and uses the built-in default
  saveAgentTaskTimeoutWrapup: (key: string, prompt: string, maxTurns?: number) =>
    put<{ ok: boolean }>(`/agents/${key}/wrapup/task-timeout`, { prompt, max_turns: maxTurns }),
  resetAgentTaskTimeoutWrapup: (key: string) =>
    post<{ ok: boolean; task_timeout_wrapup_default: string; task_timeout_wrapup_max_turns_default: number }>(
      `/agents/${key}/wrapup/task-timeout/reset`,
      {},
    ),
  // P3 triggers (custom agents only)
  agentTriggers: (key: string) =>
    get<{ triggers: AgentTrigger[] }>(`/agents/${key}/triggers`).then((r) => arr(r.triggers)),
  createTrigger: (key: string, t: Omit<AgentTrigger, "id" | "agent_key" | "last_fire">) =>
    post<AgentTrigger>(`/agents/${key}/triggers`, t),
  updateTrigger: (id: number, t: Omit<AgentTrigger, "id" | "agent_key" | "last_fire">) =>
    patch<{ ok: boolean }>(`/triggers/${id}`, t),
  deleteTrigger: (id: number) => del<{ deleted: number }>(`/triggers/${id}`),
  saveAgentConfig: (
    key: string,
    patch: {
      llm_profile_id?: number | null; // number = bound; null = unbound (follow task/global); omitted = untouched
      max_turns?: number;
      run_seconds?: number;
      web_search?: boolean;
      interactive_shell?: boolean;
      trigger_run_mode?: "serial" | "parallel";
      trigger_merge_mode?: "by_task" | "all" | "none";
      trigger_max_parallel?: number;
    },
  ) => put<{ ok: boolean }>(`/agents/${key}/config`, patch),
  agentPromptVersions: (key: string) =>
    get<{ versions: PromptVersion[] }>(`/agents/${key}/prompts`).then((r) => arr(r.versions)),
  agentVariables: (key: string) =>
    get<{ variables: PromptVar[] }>(`/agents/${key}/variables`).then((r) => arr(r.variables)),
  previewAgentPrompt: (key: string, template: string, sample?: Record<string, string>) =>
    post<{ rendered: string; error?: string }>(`/agents/${key}/prompt/preview`, { template, sample }),
  getAgentVisibility: (key: string) => get<{ mcp: number[]; skill: string[] }>(`/agents/${key}/visibility`),
  setAgentVisibility: (key: string, mcp: number[], skill: string[]) =>
    put<{ ok: boolean }>(`/agents/${key}/visibility`, { mcp, skill }),

  // ---- tools (built-in tool catalog) ----
  tools: () => get<{ tools: Tool[] }>("/tools").then((r) => arr(r.tools)),
  toolEnvironment: () => get<ToolEnvironment>("/tools/environment"),
  saveTool: (key: string, patch: Pick<Tool, "description" | "schema" | "agents" | "enabled">) =>
    put<{ ok: boolean }>(`/tools/${key}`, patch),
  resetTool: (key: string) => post<{ ok: boolean }>(`/tools/${key}/reset`, {}),
  // custom tools
  createCustomTool: (
    t: Pick<Tool, "key" | "description" | "schema" | "agents" | "enabled" | "kind" | "exec" | "deferred">,
  ) => post<{ key: string }>("/tools/custom", t),
  updateCustomTool: (
    key: string,
    t: Pick<Tool, "description" | "schema" | "agents" | "enabled" | "kind" | "exec" | "deferred">,
  ) => put<{ ok: boolean }>(`/tools/custom/${key}`, t),
  deleteCustomTool: (key: string) => del<{ deleted: string }>(`/tools/custom/${key}`),
  testCustomTool: (body: {
    key?: string;
    kind: string;
    exec: Record<string, unknown>;
    params: Record<string, unknown>;
  }) => post<{ output: string; is_error: boolean }>("/tools/custom/test", body),
  detectPython: () => post<{ python_interpreter: string }>("/settings/python/detect", {}),

  // ---- mcp ----
  mcpServers: () => get<{ servers: MCPServer[] }>("/mcp").then((r) => arr(r.servers)),
  saveMcpServer: (m: Partial<MCPServer>) => post<{ id: number }>("/mcp", m),
  deleteMcpServer: (id: number) => del<{ deleted: number }>(`/mcp/${id}`),
  mcpTools: (id: number) => get<{ tools: MCPTool[] }>(`/mcp/${id}/tools`).then((r) => arr(r.tools)),
  refreshMcpServer: (id: number) => post<{ tools: MCPTool[] }>(`/mcp/${id}/refresh`, {}).then((r) => arr(r.tools)),

  // ---- asset sync (ScopeSentry data source) ----
  ssStatus: () =>
    get<{ exists: boolean; configured: boolean; enabled: boolean; reachable: boolean; url?: string; tools: string[] }>(
      "/sync/scopesentry/status",
    ),
  ssDatasource: (body: { url?: string; api_key?: string }) =>
    post<{ id: number; enabled: boolean }>("/sync/scopesentry/datasource", body),
  ssProjects: (page = 1, size = 50, search = "") =>
    get<{ projects: SSProject[]; tag: Record<string, number> }>(
      `/sync/scopesentry/projects?page=${page}&size=${size}${search ? `&search=${encodeURIComponent(search)}` : ""}`,
    ).then((r) => ({ projects: arr(r.projects), tag: r.tag ?? {} })),
  ssTasks: (page = 1, size = 50, search = "") =>
    get<{ tasks: SSTask[] }>(
      `/sync/scopesentry/tasks?page=${page}&size=${size}${search ? `&search=${encodeURIComponent(search)}` : ""}`,
    ).then((r) => arr(r.tasks)),
  ssSync: (body: {
    dimension: "project" | "task";
    targets: string[];
    asset_types: string[];
    create_company?: boolean;
    page_size?: number;
  }) =>
    post<{
      synced: Record<string, number>;
      companies: string[] | null;
      warnings: string[] | null;
      errors: string[] | null;
    }>("/sync/scopesentry/sync", body),

  // ---- skills (file system) ----
  skills: () => get<{ skills: SkillItem[] }>("/skills").then((r) => arr(r.skills)),
  createSkill: (s: {
    name: string;
    description: string;
    license?: string;
    compatibility?: string;
    mcps?: string[];
    instructions?: string;
  }) => post<{ name: string }>("/skills", s),
  // uploadSkill installs a skill from a .zip (multipart). Surfaces the backend
  // error text (e.g. already exists / missing SKILL.md) so the UI can show a precise message.
  uploadSkill: async (file: File, overwrite = false): Promise<{ name: string; files: number }> => {
    if (MOCK) return { name: file.name.replace(/\.zip$/i, ""), files: 1 };
    const fd = new FormData();
    fd.append("file", file);
    const r = await apiFetch(`/skills/upload${overwrite ? "?overwrite=true" : ""}`, {
      method: "POST",
      body: fd,
    });
    const body = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(body?.error || t("Upload failed ({status})", { status: r.status }));
    return body;
  },
  deleteSkill: (name: string) => del<{ deleted: string }>(`/skills/${name}`),
  updateSkillMeta: (
    name: string,
    meta: { mcps?: string[]; description?: string; license?: string; compatibility?: string },
  ) => put<{ ok: boolean }>(`/skills/${name}/meta`, meta),
  createSkillDir: (skill: string, path: string) => post<{ dir: string }>(`/skills/${skill}/dirs`, { path }),
  skillFiles: (name: string) => get<{ files: string[] }>(`/skills/${name}/files`).then((r) => r.files),
  readSkillFile: (name: string, file: string) =>
    get<{ content: string; file: string }>(`/skills/${name}/files/${file}`).then((r) => r.content),
  writeSkillFile: (name: string, file: string, content: string) =>
    put<{ ok: boolean }>(`/skills/${name}/files/${file}`, { content }),
  deleteSkillPath: (skill: string, path: string) => del<{ deleted: string }>(`/skills/${skill}/files/${path}`),
  skillUsage: (name: string, limit = 50) =>
    get<{ calls: SkillCall[] }>(`/skills/${name}/usage?limit=${limit}`).then((r) => arr(r.calls)),
  missingSkills: (limit = 20) =>
    get<{ missing: MissingSkill[] }>(`/skills/missing?limit=${limit}`).then((r) => arr(r.missing)),

  // ---- visibility (MCP resource side) ---- (agent ids are strings per spec)
  resourceVisibility: (kind: string, id: number) =>
    get<{ agents: string[] }>(`/visibility/${kind}/${id}`).then((r) => arr(r.agents)),
  toggleVisibility: (agentId: string, kind: string, resourceId: number, visible: boolean) =>
    post<{ ok: boolean }>("/visibility/toggle", { agent_id: agentId, kind, resource_id: resourceId, visible }),

  // ---- visibility (Skill, by name) ----
  skillVisibility: (name: string) => get<{ agents: string[] }>(`/visibility/skill/${name}`).then((r) => arr(r.agents)),
  toggleSkillVisibility: (agentId: string, skillName: string, visible: boolean) =>
    post<{ ok: boolean }>("/visibility/skill/toggle", { agent_id: agentId, skill_name: skillName, visible }),

  // ---- intercept rules ----
  interceptRules: () => get<{ rules: InterceptRule[] }>("/intercept/rules").then((r) => arr(r.rules)),
  createInterceptRule: (rule: Omit<InterceptRule, "id" | "created_at" | "updated_at">) =>
    post<InterceptRule>("/intercept/rules", rule),
  updateInterceptRule: (id: number, rule: Omit<InterceptRule, "id" | "created_at" | "updated_at">) =>
    put<InterceptRule>(`/intercept/rules/${id}`, rule),
  deleteInterceptRule: (id: number) => del<{ deleted: number }>(`/intercept/rules/${id}`),
  toggleInterceptRule: (id: number, enabled: boolean) =>
    post<{ ok: boolean; enabled: boolean }>(`/intercept/rules/${id}/toggle`, { enabled }),

  // ---- asset intercept rules (asset interception: global blocklist) ----
  assetInterceptRules: () => get<{ rules: AssetInterceptRule[] }>("/asset-intercept/rules").then((r) => arr(r.rules)),
  createAssetInterceptRule: (rule: Pick<AssetInterceptRule, "enabled" | "kind" | "pattern" | "note">) =>
    post<AssetInterceptRule>("/asset-intercept/rules", rule),
  updateAssetInterceptRule: (id: number, rule: Pick<AssetInterceptRule, "enabled" | "kind" | "pattern" | "note">) =>
    put<AssetInterceptRule>(`/asset-intercept/rules/${id}`, rule),
  deleteAssetInterceptRule: (id: number) => del<{ deleted: number }>(`/asset-intercept/rules/${id}`),
  toggleAssetInterceptRule: (id: number, enabled: boolean) =>
    post<{ ok: boolean; enabled: boolean }>(`/asset-intercept/rules/${id}/toggle`, { enabled }),

  // ---- intercept pending (ask) ----
  interceptPending: () => get<{ pending: InterceptPending[] }>("/intercept/pending").then((r) => arr(r.pending)),
  interceptGetOne: (id: number) => get<InterceptPending>(`/intercept/pending/${id}`),
  interceptDecide: (id: number, decision: "allowed" | "denied") =>
    post<{ ok: boolean }>(`/intercept/pending/${id}/decide`, { decision }),
  // 200 even on partial failure: each id carries its own ok/error.
  interceptBatchDecide: (ids: number[], decision: "allowed" | "denied") =>
    post<import("@/lib/types").InterceptBatchDecideResult>("/intercept/pending/batch-decide", { ids, decision }),
  // No body: the server derives the rule from the stored request, which stays pending.
  interceptAlwaysAllow: (id: number) =>
    post<{ rule: InterceptRule; created: boolean }>(`/intercept/pending/${id}/always-allow`),
  interceptExecution: (id: number, conversationId?: number) =>
    get<import("@/lib/types").InterceptExecution>(
      `/intercept/history/${id}/execution${conversationId ? `?conversation=${conversationId}` : ""}`,
    ),
  interceptDetail: (id: number) => get<InterceptDetail>(`/intercept/history/${id}`),
  interceptHistory: () => get<{ items: InterceptApprovalRow[] }>("/intercept/history").then((r) => arr(r.items)),
  interceptHistoryPage: (page = 1, size = 20, filter: InterceptApprovalFilter = {}) =>
    get<{ items: InterceptApprovalRow[]; total?: number }>(
      `/intercept/history?${interceptPageQuery(page, size, filter)}`,
    ).then((r) => ({
      items: arr(r.items),
      total: r.total ?? r.items?.length ?? 0,
    })),
  interceptTaskPendingSummary: (taskId: string, signal?: AbortSignal) =>
    MOCK
      ? Promise.resolve<import("@/lib/types").InterceptPendingSummary>({ total: 0, agents: [] })
      : http<import("@/lib/types").InterceptPendingSummary>(
          `/intercept/task/${encodeURIComponent(taskId)}/pending-summary`,
          { signal },
        ),
  interceptTask: (taskId: string) =>
    get<{ items: InterceptApprovalRow[] }>(`/intercept/task/${taskId}`).then((r) => arr(r.items)),
  interceptTaskPage: (taskId: string, page = 1, size = 20, filter: InterceptApprovalFilter = {}) =>
    get<{ items: InterceptApprovalRow[]; total?: number }>(
      `/intercept/task/${encodeURIComponent(taskId)}?${interceptPageQuery(page, size, filter)}`,
    ).then((r) => ({
      items: arr(r.items),
      total: r.total ?? r.items?.length ?? 0,
    })),

  // ---- intercept tool-config (global tool interception scope) ----
  interceptGetToolConfig: async (): Promise<{ enabled_tools: string[] }> => {
    if (MOCK) return { enabled_tools: ["bash"] };
    const r = await apiFetch("/intercept/tool-config");
    if (!r.ok) throw new Error(await r.text());
    return r.json();
  },
  interceptSetToolConfig: async (enabledTools: string[]): Promise<void> => {
    if (MOCK) return;
    const r = await apiFetch("/intercept/tool-config", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ enabled_tools: enabledTools }),
    });
    if (!r.ok) throw new Error(await r.text());
  },

  // ---- intercept LLM judge (model fallback approval, global config) ----
  interceptGetJudgeConfig: () => get<JudgeConfig>("/intercept/judge"),
  interceptSetJudgeConfig: (cfg: JudgeConfig) => put<{ ok: boolean }>("/intercept/judge", cfg),
  interceptJudgeUsage: (days = 30) => get<JudgeUsage>(`/intercept/judge/usage?days=${days}`),

  // ---- native scan plane (jobs / schedules / nodes) ----
  scanJobs: (params?: {
    status?: string;
    origin?: string;
    target_source?: string;
    node_placement?: string;
    asset_plane?: string;
    network_scope_id?: number;
    schedule_id?: number;
    task_id?: number;
    company_id?: number;
    limit?: number;
    offset?: number;
  }) => {
    const sp = new URLSearchParams();
    if (params) {
      for (const [key, value] of Object.entries(params)) {
        if (value !== undefined && value !== "") sp.set(key, String(value));
      }
    }
    const q = sp.toString();
    return get<{
      jobs: ScanJob[];
      count: number;
      total: number;
      progress: Record<
        string,
        {
          work_items: number;
          work_done: number;
          work_succeeded: number;
          work_failed: number;
          observations: number;
          candidates: number;
          engines: string[];
        }
      >;
    }>(`/scan/jobs${q ? `?${q}` : ""}`);
  },
  scanJob: (id: number) => get<{ job: ScanJob; steps: ScanStep[]; work_items: ScanWorkItem[] }>(`/scan/jobs/${id}`),
  scanCreateJob: (body: {
    name?: string;
    profile_id?: number;
    task_id?: number;
    company_id?: number;
    asset_plane?: string;
    network_scope_id?: number;
    target_source?: string;
    target_source_ref?: Record<string, unknown>;
    scope: Record<string, unknown>;
    node_placement?: string;
    pinned_node_id?: number;
    allow_remote_overflow?: boolean;
    options?: Record<string, unknown>;
    start?: boolean;
  }) => post<{ job: ScanJob }>("/scan/jobs", body),
  scanStartJob: (id: number) => post<{ job: ScanJob }>(`/scan/jobs/${id}/start`),
  scanPauseJob: (id: number) => post<{ job: ScanJob }>(`/scan/jobs/${id}/pause`),
  scanResumeJob: (id: number) => post<{ job: ScanJob }>(`/scan/jobs/${id}/resume`),
  scanCancelJob: (id: number) => post<{ job: ScanJob }>(`/scan/jobs/${id}/cancel`),
  scanDeleteJob: (id: number) => del<{ deleted: boolean }>(`/scan/jobs/${id}`),
  scanJobSteps: (id: number) => get<{ steps: ScanStep[] }>(`/scan/jobs/${id}/steps`),
  scanJobWorkItems: (id: number) => get<{ work_items: ScanWorkItem[] }>(`/scan/jobs/${id}/work-items`),
  scanJobObservations: (id: number, params?: { limit?: number; offset?: number }) => {
    const sp = new URLSearchParams();
    if (params?.limit !== undefined) sp.set("limit", String(params.limit));
    if (params?.offset !== undefined) sp.set("offset", String(params.offset));
    const q = sp.toString();
    return get<{ observations: ScanObservation[]; count: number; total: number }>(
      `/scan/jobs/${id}/observations${q ? `?${q}` : ""}`,
    );
  },
  scanJobCandidates: (id: number, limit = 100, includeDuplicates = false) =>
    get<{ candidates: ScanCandidate[]; count: number }>(
      `/scan/jobs/${id}/candidates?limit=${limit}${includeDuplicates ? "&include_duplicates=1" : ""}`,
    ),
  scanJobArtifacts: (id: number) => get<{ artifacts: ScanArtifact[]; count: number }>(`/scan/jobs/${id}/artifacts`),
  fofaStatus: () => get<AssetSourceConfig>("/asset-sources/fofa/status"),
  assetSourceRuntime: () => get<AssetSourceRuntimeResponse>("/asset-sources/runtime"),
  fofaConfig: (body: {
    enabled: boolean;
    base_url?: string;
    email?: string;
    api_key?: string;
    cache_enabled?: boolean;
    cache_ttl_seconds?: number;
  }) => put<AssetSourceConfig>("/asset-sources/fofa/config", body),
  fofaTest: () => post<{ ok: boolean; info?: FofaAccountInfo; error?: string }>("/asset-sources/fofa/test"),
  fofaAccounts: () => get<{ accounts: AssetSourceAccount[]; count: number }>("/asset-sources/fofa/accounts"),
  fofaCreateAccount: (body: {
    label?: string;
    email?: string;
    api_key: string;
    enabled?: boolean;
    priority?: number;
    monthly_query_budget?: number;
    monthly_fpoint_budget?: number;
  }) => post<{ account: AssetSourceAccount }>("/asset-sources/fofa/accounts", body),
  fofaUpdateAccount: (
    id: number,
    body: {
      label?: string;
      email?: string;
      api_key?: string;
      enabled?: boolean;
      priority?: number;
      monthly_query_budget?: number;
      monthly_fpoint_budget?: number;
    },
  ) => put<{ account: AssetSourceAccount }>(`/asset-sources/fofa/accounts/${id}`, body),
  fofaDeleteAccount: (id: number) => del<{ deleted: boolean }>(`/asset-sources/fofa/accounts/${id}`),
  fofaTestAccount: (id: number) =>
    post<{ ok: boolean; info?: FofaAccountInfo; error?: string }>(`/asset-sources/fofa/accounts/${id}/test`),
  fofaRefreshPlans: (companyId?: number) =>
    get<{ plans: AssetSourceRefreshPlan[]; count: number }>(
      `/asset-sources/fofa/refresh-plans${companyId ? `?company_id=${companyId}` : ""}`,
    ),
  fofaCreateRefreshPlan: (body: {
    company_id: number;
    query_id?: number;
    name?: string;
    query: string;
    fields?: string[];
    full?: boolean;
    page?: number;
    pages?: number;
    size?: number;
    interval_minutes?: number;
    auto_import?: boolean;
    authorized?: boolean;
    enabled?: boolean;
    next_run_at?: string;
  }) => post<{ plan: AssetSourceRefreshPlan }>("/asset-sources/fofa/refresh-plans", body),
  fofaUpdateRefreshPlan: (
    id: number,
    body: {
      company_id: number;
      query_id?: number;
      name?: string;
      query: string;
      fields?: string[];
      full?: boolean;
      page?: number;
      pages?: number;
      size?: number;
      interval_minutes?: number;
      auto_import?: boolean;
      authorized?: boolean;
      enabled?: boolean;
      next_run_at?: string;
    },
  ) => put<{ plan: AssetSourceRefreshPlan }>(`/asset-sources/fofa/refresh-plans/${id}`, body),
  fofaDeleteRefreshPlan: (id: number) => del<{ deleted: boolean }>(`/asset-sources/fofa/refresh-plans/${id}`),
  fofaRunRefreshPlan: (id: number) =>
    post<{
      run: AssetSourceRun;
      items: AssetSourceRunItem[];
      count: number;
      stored: number;
      total: number;
      pages_fetched: number;
      cached_pages: number;
      api_queries: number;
      fields?: string[];
      dropped_fields?: string[];
      truncated: boolean;
      import?: AssetSourceImportResult | null;
      diff?: AssetSourceRunDiff | null;
    }>(`/asset-sources/fofa/refresh-plans/${id}/run-now`),
  fofaPauseRefreshPlan: (id: number) =>
    post<{ plan: AssetSourceRefreshPlan }>(`/asset-sources/fofa/refresh-plans/${id}/pause`),
  fofaResumeRefreshPlan: (id: number) =>
    post<{ plan: AssetSourceRefreshPlan }>(`/asset-sources/fofa/refresh-plans/${id}/resume`),
  fofaClearExpiredCache: () => del<{ deleted: number }>("/asset-sources/fofa/cache/expired"),
  fofaQueries: (companyId?: number) =>
    get<{ queries: AssetSourceQuery[]; count: number }>(
      `/asset-sources/fofa/queries${companyId ? `?company_id=${companyId}` : ""}`,
    ),
  fofaCreateQuery: (body: {
    company_id?: number;
    name?: string;
    query: string;
    fields?: string[];
    full?: boolean;
    page_size?: number;
  }) => post<{ query: AssetSourceQuery }>("/asset-sources/fofa/queries", body),
  fofaUpdateQuery: (
    id: number,
    body: { company_id?: number; name?: string; query: string; fields?: string[]; full?: boolean; page_size?: number },
  ) => put<{ query: AssetSourceQuery }>(`/asset-sources/fofa/queries/${id}`, body),
  fofaDeleteQuery: (id: number) => del<{ deleted: boolean }>(`/asset-sources/fofa/queries/${id}`),
  fofaSearch: (body: {
    query_id?: number;
    company_id?: number;
    query?: string;
    fields?: string[];
    page?: number;
    size?: number;
    full?: boolean;
  }) =>
    post<{
      run: AssetSourceRun;
      items: AssetSourceRunItem[];
      count: number;
      stored: number;
      total: number;
      page: number;
      size: number;
      pages_fetched?: number;
      cached_pages?: number;
      api_queries?: number;
      fields?: string[];
      dropped_fields?: string[];
    }>("/asset-sources/fofa/search", body),
  fofaSync: (body: {
    query_id?: number;
    company_id: number;
    query?: string;
    fields?: string[];
    page?: number;
    pages?: number;
    size?: number;
    full?: boolean;
    auto_import?: boolean;
    confirm_authorized?: boolean;
  }) =>
    post<{
      run: AssetSourceRun;
      items: AssetSourceRunItem[];
      count: number;
      stored: number;
      total: number;
      pages_fetched: number;
      cached_pages?: number;
      api_queries?: number;
      truncated: boolean;
      fields?: string[];
      dropped_fields?: string[];
      import?: AssetSourceImportResult | null;
    }>("/asset-sources/fofa/sync", body),
  fofaImport: (body: { run_id: number; company_id: number; external_ids?: string[]; confirm_authorized: boolean }) =>
    post<AssetSourceImportResult>("/asset-sources/fofa/import", body),
  fofaRuns: (companyId?: number) =>
    get<{ runs: AssetSourceRun[]; count: number }>(
      `/asset-sources/fofa/runs${companyId ? `?company_id=${companyId}` : ""}`,
    ),
  fofaRun: (id: number) => get<{ run: AssetSourceRun }>(`/asset-sources/fofa/runs/${id}`),
  fofaDeleteRun: (id: number) => del<{ deleted: boolean }>(`/asset-sources/fofa/runs/${id}`),
  fofaClearRuns: (companyId?: number) =>
    del<{ deleted: number }>(`/asset-sources/fofa/runs${companyId ? `?company_id=${companyId}` : ""}`),
  fofaRunItems: (id: number, limit = 200, offset = 0) =>
    get<{ items: AssetSourceRunItem[]; count: number; total: number }>(
      `/asset-sources/fofa/runs/${id}/items?limit=${limit}&offset=${offset}`,
    ),
  fofaRunDiff: (id: number) => get<{ diff: AssetSourceRunDiff }>(`/asset-sources/fofa/diffs/${id}`),
  hunterStatus: () => get<AssetSourceConfig>("/asset-sources/hunter/status"),
  hunterConfig: (body: { enabled: boolean; base_url?: string; api_key?: string }) =>
    put<AssetSourceConfig>("/asset-sources/hunter/config", body),
  hunterTest: () => post<{ ok: boolean; total?: number; error?: string }>("/asset-sources/hunter/test"),
  hunterSearch: (body: {
    company_id: number;
    query: string;
    page?: number;
    size?: number;
    import?: boolean;
    confirm_authorized?: boolean;
  }) =>
    post<{
      run: AssetSourceRun;
      items: AssetSourceRunItem[];
      stored: number;
      total: number;
      import?: AssetSourceImportResult | null;
    }>("/asset-sources/hunter/search", body),
  appStoreStatus: () => get<AssetSourceConfig>("/asset-sources/appstore/status"),
  appStoreConfig: (body: { enabled: boolean; base_url?: string; api_key?: string }) =>
    put<AssetSourceConfig>("/asset-sources/appstore/config", body),
  appStoreTest: () => post<{ ok: boolean; total?: number; error?: string }>("/asset-sources/appstore/test"),
  appStoreConnectors: (platform?: string) =>
    get<{ items: AppStoreConnector[] }>(
      `/asset-sources/appstore/connectors${platform ? `?platform=${encodeURIComponent(platform)}` : ""}`,
    ),
  appStoreConnectorCreate: (body: {
    platform: string;
    name?: string;
    base_url: string;
    api_key?: string;
    enabled?: boolean;
    priority?: number;
  }) => post<AppStoreConnector>("/asset-sources/appstore/connectors", body),
  appStoreConnectorUpdate: (
    id: number,
    body: {
      platform: string;
      name?: string;
      base_url: string;
      api_key?: string;
      enabled?: boolean;
      priority?: number;
    },
  ) => put<AppStoreConnector>(`/asset-sources/appstore/connectors/${id}`, body),
  appStoreConnectorDelete: (id: number) => del<{ deleted: boolean }>(`/asset-sources/appstore/connectors/${id}`),
  appStoreConnectorTest: (id: number) =>
    post<{ ok: boolean; total?: number; error?: string }>(`/asset-sources/appstore/connectors/${id}/test`),
  appStoreSearch: (body: {
    company_id: number;
    connector_id?: number;
    term: string;
    country?: string;
    limit?: number;
    import?: boolean;
    confirm_authorized?: boolean;
  }) =>
    post<{
      items: AppStoreRow[];
      total: number;
      imported: number;
      skipped: number;
      company_id: number;
    }>("/asset-sources/appstore/search", body),
  appStoreImport: (body: { company_id: number; rows: AppStoreRow[]; confirm_authorized: boolean }) =>
    post<{ imported: number; skipped: number }>("/asset-sources/appstore/import", body),
  icpStatus: () => get<AssetSourceConfig>("/asset-sources/icp/status"),
  icpConfig: (body: { enabled: boolean; base_url?: string; api_key?: string }) =>
    put<AssetSourceConfig>("/asset-sources/icp/config", body),
  icpTest: () => post<{ ok: boolean; domain?: string; icp?: string; error?: string }>("/asset-sources/icp/test"),
  icpLookup: (body: { company_id: number; domains?: string[]; import?: boolean; overwrite?: boolean }) =>
    post<{ items: ICPLookupRow[]; updated: number }>("/asset-sources/icp/lookup", body),
  icpImport: (body: {
    company_id: number;
    records: { domain: string; icp: string; company?: string }[];
    overwrite?: boolean;
  }) => post<{ updated: number; skipped: number }>("/asset-sources/icp/import", body),
  assetSourceImportRun: (body: {
    run_id: number;
    company_id: number;
    external_ids?: string[];
    confirm_authorized: boolean;
  }) => post<AssetSourceImportResult>("/asset-sources/runs/import", body),
  scanJobDiff: (id: number, baseID: number, options: { limit?: number; change?: string; field?: string } = {}) => {
    const query = new URLSearchParams({
      base: String(baseID),
      limit: String(options.limit ?? 500),
    });
    if (options.change && options.change !== "all") query.set("change", options.change);
    if (options.field) query.set("field", options.field);
    return get<{ diff: ScanJobAssetDiff }>(`/scan/jobs/${id}/diff?${query.toString()}`);
  },
  scanArtifactBlob: async (id: number, inline = false, thumb = false) => {
    const query = new URLSearchParams();
    if (inline) query.set("inline", "1");
    if (thumb) query.set("thumb", "1");
    const suffix = query.size > 0 ? `?${query.toString()}` : "";
    const r = await apiFetch(`/scan/artifacts/${id}/download${suffix}`);
    if (!r.ok) throw new Error(await errorMessage(r, t("Failed to load screenshot")));
    return r.blob();
  },
  scanArtifactUrl: (id: number) => `/api/scan/artifacts/${id}/download`,
  scanTemplates: () => get<{ templates: ScanProfile[]; count: number }>("/scan/templates"),
  riskCalendar: (params: { month?: string; day?: string; companyId?: number | null } = {}) => {
    const q = new URLSearchParams();
    if (params.month) q.set("month", params.month);
    if (params.day) q.set("day", params.day);
    if (params.companyId) q.set("company_id", String(params.companyId));
    const suffix = q.size > 0 ? `?${q.toString()}` : "";
    return get<RiskCalendarResponse>(`/scan/risk-calendar${suffix}`).then((r) => ({
      ...r,
      days: arr(r.days),
      events: arr(r.events),
      findings: arr(r.findings),
      upcoming: arr(r.upcoming),
      distribution: r.distribution ?? {},
      totals: r.totals ?? { intel: 0, kev: 0, affected: 0, findings: 0 },
      sync: r.sync ?? { last_sync_at: "", last_error: "" },
    }));
  },
  syncRiskCalendar: () =>
    post<{ started: boolean; last_sync_at: string; last_error: string }>("/scan/risk-calendar/sync"),
  scanContent: (kind?: ScanContentKind) =>
    get<{ content: ScanContent[]; count: number }>(`/scan/content${kind ? `?kind=${kind}` : ""}`),
  scanContentCatalog: () => get<{ items: BuiltinScanContent[]; count: number }>("/scan/content/catalog"),
  scanContentSources: () => get<{ sources: ScanContentSource[]; count: number }>("/scan/content/sources"),
  scanCreateContentSource: (body: {
    name: string;
    index_url: string;
    public_key: string;
    allow_http: boolean;
    enabled: boolean;
  }) => post<{ source: ScanContentSource }>("/scan/content/sources", body),
  scanUpdateContentSource: (
    id: number,
    body: {
      name: string;
      index_url: string;
      public_key: string;
      allow_http: boolean;
      enabled: boolean;
    },
  ) => patch<{ source: ScanContentSource }>(`/scan/content/sources/${id}`, body),
  scanDeleteContentSource: (id: number) => post<{ deleted: number }>(`/scan/content/sources/${id}/delete`),
  scanSyncContentSource: (id: number) =>
    post<{ summary: ScanContentSourceSyncSummary; errors?: string[] }>(`/scan/content/sources/${id}/sync`),
  scanContentSourceEntries: (id: number) =>
    get<{ entries: ScanContentSourceEntry[]; count: number }>(`/scan/content/sources/${id}/entries`),
  scanUploadContent: (kind: ScanContentKind, name: string, file: File, packageVersion?: string) => {
    const body = new FormData();
    body.set("kind", kind);
    body.set("name", name);
    body.set("file", file);
    if (file.name.toLowerCase().endsWith(".zip")) {
      body.set("package_name", name);
      if (packageVersion?.trim()) body.set("package_version", packageVersion.trim());
    }
    return httpMultipart<{ content?: ScanContent; package?: ScanContentPackageResult }>("/scan/content", body);
  },
  scanDeleteContent: (id: number) => del<{ deleted: number }>(`/scan/content/${id}`),
  scanFingerprints: () =>
    get<{ rules: WebFingerprintRule[]; packages?: WebFingerprintExpressionPackage[] }>("/scan/fingerprints"),
  scanFingerprintExpressions: (q: string, page: number, pageSize: number) => {
    const params = new URLSearchParams({ q, page: String(page), page_size: String(pageSize) });
    return get<{ rules: WebFingerprintExpressionRule[]; total: number; page: number; page_size: number }>(
      `/scan/fingerprints/expressions?${params.toString()}`,
    );
  },
  scanCreateFingerprint: (body: Omit<WebFingerprintRule, "id" | "created_at" | "updated_at">) =>
    post<{ rule: WebFingerprintRule }>("/scan/fingerprints", body),
  scanUpdateFingerprint: (id: number, body: Omit<WebFingerprintRule, "id" | "created_at" | "updated_at">) =>
    put<{ rule: WebFingerprintRule }>(`/scan/fingerprints/${id}`, body),
  scanDeleteFingerprint: (id: number) => del<{ deleted: boolean }>(`/scan/fingerprints/${id}`),
  pageMonitors: (companyId?: number) =>
    get<{ monitors: PageMonitor[]; count: number }>(`/page-monitors${companyId ? `?company_id=${companyId}` : ""}`),
  pageMonitor: (id: number) => get<{ monitor: PageMonitor }>(`/page-monitors/${id}`),
  pageCreateMonitor: (body: { company_id: number; url: string; interval_minutes: number; enabled?: boolean }) =>
    post<{ monitor: PageMonitor }>("/page-monitors", body),
  pageUpdateMonitor: (id: number, body: { interval_minutes: number; enabled: boolean }) =>
    put<{ monitor: PageMonitor }>(`/page-monitors/${id}`, body),
  pageDeleteMonitor: (id: number) => del<{ deleted: boolean }>(`/page-monitors/${id}`),
  pageCheckMonitor: (id: number) => post<{ queued: boolean }>(`/page-monitors/${id}/check`),
  scanCreateTemplate: (body: {
    name: string;
    description?: string;
    definition: Record<string, unknown>;
    enabled?: boolean;
  }) => post<{ template: ScanProfile }>("/scan/templates", body),
  scanEnginePacks: () => get<{ engine_packs: ScanEnginePack[]; count: number }>("/scan/engine-packs"),
  scanDiscoveryProviders: () => get<ScanDiscoveryProvider>("/scan/discovery-providers"),
  saveScanDiscoveryProviders: (body: { enabled?: boolean; yaml?: string; clear?: boolean }) =>
    put<ScanDiscoveryProvider>("/scan/discovery-providers", body),
  scanSchedules: (companyId?: number) =>
    get<{ schedules: ScanSchedule[]; count: number }>(`/scan/schedules${companyId ? `?company_id=${companyId}` : ""}`),
  scanSchedule: (id: number) => get<{ schedule: ScanSchedule }>(`/scan/schedules/${id}`),
  scanCreateSchedule: (body: Record<string, unknown>) => post<{ schedule: ScanSchedule }>("/scan/schedules", body),
  scanUpdateSchedule: (id: number, body: Record<string, unknown>) =>
    patch<{ schedule: ScanSchedule }>(`/scan/schedules/${id}`, body),
  scanDeleteSchedule: (id: number) => del<{ deleted: boolean }>(`/scan/schedules/${id}`),
  scanRunScheduleNow: (id: number) => post<{ job: ScanJob }>(`/scan/schedules/${id}/run-now`),
  scanPauseSchedule: (id: number) => post<{ schedule: ScanSchedule }>(`/scan/schedules/${id}/pause`),
  scanResumeSchedule: (id: number) => post<{ schedule: ScanSchedule }>(`/scan/schedules/${id}/resume`),
  scanScheduleRuns: (id: number) => get<{ runs: ScanScheduleRun[]; count: number }>(`/scan/schedules/${id}/runs`),
  scanNodes: () =>
    get<{
      nodes: ScanNode[];
      count: number;
      stats: { nodes: number; online: number; active_leases: number; running_runs: number };
      auto_upgrade: ScanNodeAutoUpgrade;
    }>("/scan/nodes"),
  scanInstallContext: () => get<ScanInstallContext>("/scan/nodes/install-context"),
  scanNode: (id: number) => get<{ node: ScanNode; events: ScanNodeEvent[] }>(`/scan/nodes/${id}`),
  scanNodeEvents: (id: number) => get<{ events: ScanNodeEvent[]; count: number }>(`/scan/nodes/${id}/events`),
  scanNodeAction: (id: number, action: "disable" | "enable" | "drain" | "maintenance" | "resume") =>
    post<{ node: ScanNode }>(`/scan/nodes/${id}/${action}`),
  scanRotateNodeToken: (id: number) => post<{ node_token: string; node: ScanNode }>(`/scan/nodes/${id}/rotate-token`),
  scanUpdateNodeLabels: (id: number, labels: Record<string, string>) =>
    put<{ node: ScanNode }>(`/scan/nodes/${id}/labels`, { labels }),
  scanDecommissionNode: (id: number) => post<{ deleted: boolean }>(`/scan/nodes/${id}/decommission`),
  scanUpgradeNode: (id: number, body: { target_version?: string; image?: string; image_digest?: string }) =>
    post<{ node: ScanNode; command: ScanNodeCommand; created: boolean }>(`/scan/nodes/${id}/upgrade`, body),
  scanNodeCommands: (id: number) => get<{ commands: ScanNodeCommand[]; count: number }>(`/scan/nodes/${id}/commands`),
  scanRegistrationTokens: () =>
    get<{ tokens: ScanRegistrationToken[]; count: number }>("/scan/node-registration-tokens"),
  scanCreateRegistrationToken: (body: {
    name_hint?: string;
    labels?: Record<string, string>;
    ttl_seconds?: number;
    max_uses?: number;
  }) => post<{ token: string; registration_token: ScanRegistrationToken }>("/scan/node-registration-tokens", body),
  scanRevokeRegistrationToken: (id: number) =>
    post<{ revoked: boolean }>(`/scan/node-registration-tokens/${id}/revoke`),
  scanDeleteRegistrationToken: (id: number) => del<{ deleted: boolean }>(`/scan/node-registration-tokens/${id}`),
  scanPurgeRegistrationTokens: () => post<{ deleted: number }>("/scan/node-registration-tokens/purge"),

  // ---- commands (tool execution history, any tool) ----
  commands: (params?: { task?: string; q?: string; page?: number; size?: number }) => {
    const sp = new URLSearchParams();
    if (params?.task) sp.set("task", params.task);
    if (params?.q) sp.set("q", params.q);
    sp.set("page", String(params?.page ?? 0));
    sp.set("size", String(params?.size ?? 50));
    return get<{ commands: CommandRecord[]; total: number }>(`/commands?${sp}`);
  },
  // Per-tool call counts; reuses the list's task/q filters and stats the whole result set, not the current page.
  commandStats: (params?: { task?: string; q?: string }) => {
    const sp = new URLSearchParams();
    if (params?.task) sp.set("task", params.task);
    if (params?.q) sp.set("q", params.q);
    return get<{ stats: ToolStat[] }>(`/commands/stats?${sp}`);
  },

  // ---- LLM records ----
  llmRecords: (params?: { model?: string; session?: string; task?: string; page?: number; size?: number }) => {
    const sp = new URLSearchParams();
    if (params?.model) sp.set("model", params.model);
    if (params?.session) sp.set("session", params.session);
    if (params?.task) sp.set("task", params.task);
    if (params?.page !== undefined) sp.set("page", String(params.page));
    sp.set("size", String(params?.size ?? 50));
    return get<{ records: LLMRecordItem[]; total: number }>(`/llm/records?${sp}`);
  },
  llmRecordDetail: (id: number) => get<LLMRecordDetail>(`/llm/records/${id}`),
  llmTasks: () => get<{ tasks: LLMTask[] }>(`/llm/records/tasks`),
  llmRecordsDeleteTask: (task: string) => del<{ deleted: number }>(`/llm/records?task=${encodeURIComponent(task)}`),
  // Token usage of this task aggregated per model (from the always-on llm_usage metering
  // ledger, exact per call, covering per-agent bindings / pooling / interrupted spend).
  tokensByModel: (task: string) =>
    get<{ models: ModelTokenStat[] }>(`/llm/records/by-model?task=${encodeURIComponent(task)}`),

  // ---- Access Plane: C2 / WebShell ----
  accessStatus: () => get<AccessStatus>("/access/status"),
  accessSettings: () => get<AccessPlaneConfig>("/access/settings"),
  setAccessSettings: (patch: Partial<AccessStatus>) => put<AccessPlaneConfig>("/access/settings", patch),
  accessEmergencyStop: () =>
    post<{ status: string; policy_epoch: number; denied_actions: number; c2_sessions_offline: number }>(
      "/access/emergency-stop",
      {},
    ),
  accessArtifactGC: () => post<{ removed: number }>("/access/maintenance/gc", {}),
  accessOverview: (company?: number | null) => get<AccessCounts>(`/access/overview${accessCompanyQuery(company)}`),
  accessSessions: (params: {
    company?: number | null;
    kind?: string;
    status?: string;
    task?: number | null;
    asset?: number | null;
    provider?: number | null;
    q?: string;
    limit?: number;
    offset?: number;
  }) =>
    get<{ sessions: PostexSession[]; count: number }>(`/access/sessions${accessSessionQuery(params)}`).then((r) => ({
      sessions: arr(r.sessions),
      count: r.count ?? 0,
    })),
  accessSession: (id: number) => get<PostexSession>(`/access/sessions/${id}`),
  accessSessionActions: (id: number, limit = 50, offset = 0) =>
    get<{ actions: PostexAction[]; count: number }>(
      `/access/sessions/${id}/actions?limit=${limit}&offset=${offset}`,
    ).then((r) => ({ actions: arr(r.actions), count: r.count ?? 0 })),
  accessAction: (id: number) => get<PostexAction>(`/access/actions/${id}`),
  previewAccessAction: (input: {
    session_id: number;
    action: string;
    task_id: number;
    provider_task_type?: string;
    command?: string;
    path?: string;
    new_path?: string;
    pid?: number;
    interval_seconds?: number;
    jitter_percent?: number;
  }) => postDetailed<AccessActionPreview>("/access/actions/preview", input),
  executeAccessAction: (
    sessionId: number,
    input: {
      action: string;
      task_id: number;
      command?: string;
      path?: string;
      new_path?: string;
      artifact_id?: number;
      provider_task_type?: string;
      pid?: number;
      interval_seconds?: number;
      jitter_percent?: number;
      reason?: string;
    },
    idempotencyKey: string,
  ) =>
    postDetailed<AccessActionAccepted>(`/access/sessions/${sessionId}/actions`, input, {
      "Idempotency-Key": idempotencyKey,
    }),
  cancelAccessAction: (id: number) => postDetailed<PostexAction>(`/access/actions/${id}/cancel`, {}),
  resolveAccessActionUnknown: (id: number, resolution: "success" | "failed", note: string) =>
    postDetailed<PostexAction>(`/access/actions/${id}/resolve-unknown`, { resolution, note }),
  closeAccessSession: (id: number, force = false) =>
    postDetailed<PostexSession>(`/access/sessions/${id}/close`, { force }),
  attachAccessSession: (id: number, assetId: number, note = "", manual = false) =>
    postDetailed<PostexSession>(`/access/sessions/${id}/attach`, {
      asset_id: assetId,
      note,
      manual,
    }),
  detachAccessSession: (id: number) => postDetailed<PostexSession>(`/access/sessions/${id}/detach`, {}),
  accessSessionArtifacts: (id: number, limit = 100) =>
    get<{ artifacts: PostexArtifact[]; count: number }>(`/access/sessions/${id}/artifacts?limit=${limit}`).then(
      (r) => ({ artifacts: arr(r.artifacts), count: r.count ?? 0 }),
    ),
  accessArtifact: (id: number) => get<PostexArtifact>(`/access/artifacts/${id}`),
  accessArtifactBlob: async (id: number) => {
    const r = await apiFetch(`/access/artifacts/${id}/download`);
    if (!r.ok) throw new Error(await errorMessage(r, t("Failed to download artifact")));
    return r.blob();
  },
  accessArtifactUrl: (id: number) => `/api/access/artifacts/${id}/download`,
  uploadAccessArtifact: async (sessionId: number, file: File, kind = "upload") => {
    const q = new URLSearchParams({ session: String(sessionId), filename: file.name, kind });
    const r = await apiFetch(`/access/artifacts?${q.toString()}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": file.type || "application/octet-stream" },
    });
    if (!r.ok) throw new Error(await errorMessage(r, t("Failed to upload artifact")));
    return (await r.json()) as PostexArtifact;
  },
  accessActionFindings: (id: number) =>
    get<{ findings: PostexActionFinding[]; count: number }>(`/access/actions/${id}/findings`).then((r) => ({
      findings: arr(r.findings),
      count: r.count ?? 0,
    })),
  linkAccessActionFinding: (
    id: number,
    input: { finding_id: number; role?: string; note?: string; position?: number },
  ) => postDetailed<{ ok: boolean }>(`/access/actions/${id}/findings`, input),
  unlinkAccessActionFinding: (id: number, findingId: number) =>
    del<{ ok: boolean }>(`/access/actions/${id}/findings/${findingId}`),
  webshellConnections: (company?: number | null, status?: string) => {
    const p = new URLSearchParams();
    if (company && company > 0) p.set("company", String(company));
    if (status) p.set("status", status);
    const q = p.toString();
    return get<{ connections: WebShellConnection[]; count: number }>(`/webshell/connections${q ? `?${q}` : ""}`).then(
      (r) => ({ connections: arr(r.connections), count: r.count ?? 0 }),
    );
  },
  webshellConnection: (id: number) => get<WebShellConnection>(`/webshell/connections/${id}`),
  createWebShellConnection: (input: WebShellConnectionInput) =>
    post<WebShellConnection>("/webshell/connections", input),
  updateWebShellConnection: (id: number, input: Partial<WebShellConnectionInput>) =>
    patch<WebShellConnection>(`/webshell/connections/${id}`, input),
  revokeWebShellConnection: (id: number) => del<WebShellConnection>(`/webshell/connections/${id}`),
  probeWebShellConnection: (id: number, taskId: number) =>
    postDetailed<AccessProbeOutcome>(`/webshell/connections/${id}/probe`, { task_id: taskId }),
  c2Providers: (company?: number | null, status?: string) => {
    const p = new URLSearchParams();
    if (company && company > 0) p.set("company", String(company));
    if (status) p.set("status", status);
    const q = p.toString();
    return get<{ providers: C2Provider[]; count: number }>(`/c2/providers${q ? `?${q}` : ""}`).then((r) => ({
      providers: arr(r.providers),
      count: r.count ?? 0,
    }));
  },
  c2Provider: (id: number) => get<C2Provider>(`/c2/providers/${id}`),
  createC2Provider: (input: C2ProviderInput) => post<C2Provider>("/c2/providers", input),
  updateC2Provider: (id: number, input: Partial<Omit<C2ProviderInput, "company_id">>) =>
    patch<C2Provider>(`/c2/providers/${id}`, input),
  disableC2Provider: (id: number) => del<C2Provider>(`/c2/providers/${id}`),
  enableC2Provider: (id: number) => post<C2Provider>(`/c2/providers/${id}/enable`),
  testC2Provider: (id: number) => postDetailed<{ ok: boolean }>(`/c2/providers/${id}/test`, {}),
  syncC2Provider: (id: number) =>
    postDetailed<{ status: string; summary: C2SyncSummary }>(`/c2/providers/${id}/sync`, {}),
  c2Listeners: (company?: number | null, provider?: number | null, status?: string) => {
    const p = new URLSearchParams();
    if (company && company > 0) p.set("company", String(company));
    if (provider && provider > 0) p.set("provider", String(provider));
    if (status) p.set("status", status);
    const q = p.toString();
    return get<{ listeners: C2Listener[]; count: number }>(`/c2/listeners${q ? `?${q}` : ""}`).then((r) => ({
      listeners: arr(r.listeners),
      count: r.count ?? 0,
    }));
  },
  createC2Listener: (providerId: number, input: C2ListenerInput) =>
    post<C2Listener>(`/c2/providers/${providerId}/listeners`, input),
  stopC2Listener: (id: number) => post<C2Listener>(`/c2/listeners/${id}/stop`, {}),
  c2Payloads: (company?: number | null, provider?: number | null, listener?: number | null) => {
    const p = new URLSearchParams();
    if (company && company > 0) p.set("company", String(company));
    if (provider && provider > 0) p.set("provider", String(provider));
    if (listener && listener > 0) p.set("listener", String(listener));
    const q = p.toString();
    return get<{ payloads: C2Payload[]; count: number }>(`/c2/payloads${q ? `?${q}` : ""}`).then((r) => ({
      payloads: arr(r.payloads),
      count: r.count ?? 0,
    }));
  },
  c2Payload: (id: number) => get<C2Payload>(`/c2/payloads/${id}`),
  generateC2Payload: (providerId: number, input: C2PayloadInput) =>
    post<C2Payload>(`/c2/providers/${providerId}/payloads`, input),
  deleteC2Payload: (id: number) => del<C2Payload>(`/c2/payloads/${id}`),
  c2PayloadBlob: async (id: number) => {
    const r = await apiFetch(`/c2/payloads/${id}/download`);
    if (!r.ok) throw new Error(await errorMessage(r, t("Failed to download payload")));
    return r.blob();
  },

  // ---- sandbox management ----
  sandboxStatus: (withStats = false) => get<SandboxStatusResponse>(`/sandbox/status${withStats ? "?stats=1" : ""}`),
  sandboxTask: (taskId: string, withStats = true) =>
    get<SandboxTaskStatusResponse>(`/sandbox/tasks/${encodeURIComponent(taskId)}${withStats ? "" : "?stats=0"}`),
  recreateSandbox: (taskId: string, input: { pause_task?: boolean; clear_workspace?: boolean } = {}) =>
    post<SandboxTaskRecreateResponse>(`/sandbox/tasks/${encodeURIComponent(taskId)}/recreate`, input),
  deleteSandbox: (taskId: string, pauseTask = false) =>
    del<{ ok: boolean; task_id: string }>(
      `/sandbox/tasks/${encodeURIComponent(taskId)}`,
      pauseTask ? { pause_task: true } : undefined,
    ),
  pruneSandboxes: () => post<SandboxPruneResult>("/sandbox/prune", {}),
};
