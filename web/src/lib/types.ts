// Suncrow domain model — types used across the UI.
// Derived from the functional spec (section 7: key data shapes).

export type TaskStatus = "created" | "queued" | "running" | "paused" | "done" | "failed" | "timeout";
export type EngineMode = "exploring" | "paused" | "stalled" | "idle";
export type TaskCategoryMode = "auto" | "manual" | "none";
export type TaskCategorySource = "auto" | "manual" | "agent" | "uncategorized";
export type TaskMode = "goal" | "coverage" | "triage";

export interface Task {
  id: string;
  name?: string; // optional task name; empty/absent = untitled, display falls back to the description
  category_id?: number;
  category_name?: string;
  category_source?: TaskCategorySource;
  category_confidence?: number;
  category_reason?: string;
  category_classifier_version?: string;
  category_classified_at?: string;
  pinned?: boolean;
  pinned_at?: string | null;
  description: string;
  goal: string;
  status: TaskStatus;
  task_mode?: TaskMode; // goal (default), coverage completion gate, or restricted finding triage
  created_at: string;
  created_unix?: number; // created_at as unix seconds (run-duration calc)
  completed_at?: string; // RFC3339 finish time (done/failed); "" if unfinished
  completed_unix?: number; // completed_at as unix seconds (0/undef if unfinished)
  last_activity_unix?: number; // unix seconds of the last activity (0/undef if none)
  paused?: boolean;
  queued?: boolean;
  active?: boolean;
  in_flight?: number;
  findings?: { critical: number; high: number; medium: number; low: number }; // registered vulnerability counts (bucketed by severity)
  last_activity?: string;
  stalled?: boolean;
  goals_total?: number;
  goals_met?: number;
  engine_mode?: EngineMode;
  tokens?: TokenTotal; // whole-task token consumption
  llm_profile_id?: number; // LLM profile used; absent = default profile
  llm_profile_ids?: number[]; // ordered task-level failover chain
  llm_rotate?: boolean;
  active_llm_profile_id?: number; // profile used by the next LLM call
  llm_failover_state?: "default" | "ready" | "chain_exhausted" | string;
  llm_failover_reason?: string;
  source_task_ids?: string[]; // directly related tasks inherited as read-only context
  archive_blocked_by_task_id?: string; // live direct dependent that must be archived first
  company_ids?: number[]; // associated company scopes; current company assets join the task at creation
  coverage_enabled?: boolean; // asset coverage feature switch (fixed at creation, on by default); false = do not compute/show coverage
  budget_tokens?: number; // per-task override: 0=inherit, -1=unlimited, >0=cap
  budget_turns?: number;
  planning?: TaskPlanning; // planner recovery state; task detail only, absent without a planner_progress row
  target_gate?: boolean; // target approval gate (opt-in; defaults on for scoped tasks); off = no network-target approval and no target rule enforcement
  asset_refs?: TaskAssetRefItem[]; // cross-plane asset references, task detail only
}

export interface AssetRefSummary {
  ref_id: string;
  plane: "external" | "intranet" | "cloud";
  kind: string;
  name: string;
  ref_key?: string;
  owner_scope?: string;
  owner_scope_id?: string;
}

export interface TaskAssetRefItem extends AssetRefSummary {
  role?: string;
  source_kind?: string;
}

// TaskPlanning is the planner_progress row of GET /tasks/{id}.
export interface TaskPlanning {
  state: "active" | "waiting" | "stalled" | "retrying" | "needs_attention" | string;
  reason: string;
  failures: number;
  next_check_at: string | null; // RFC3339; null while waiting for new input or a Resume
}

export interface TaskCategory {
  id: number;
  name: string;
  system_key?: string;
  is_system?: boolean;
  sort_order?: number;
  task_count: number;
  created_at: string;
  updated_at: string;
}

export interface TaskTemplate {
  id: number;
  name: string;
  description: string;
  goal: string;
  category_id?: number | null; // preset category; null/absent = none
  intercept_rules?: AssetInterceptRuleInput[]; // preset task-level interception/allow rules
  created_at: string;
  updated_at: string;
}

export interface DeleteTaskOptions {
  delete_assets: boolean;
  delete_traffic: boolean;
  delete_files: boolean;
  delete_findings: boolean;
  delete_llm_records: boolean;
}

export interface DeleteTaskResult {
  deleted: string;
  assets_deleted: number;
  assets_detached: number;
  traffic_deleted: number;
  files_deleted: boolean;
  findings_deleted: number;
  llm_records_deleted: number;
  cleanup_warning?: string;
}

export type TaskArchiveState =
  | "archive_queued"
  | "archiving"
  | "archive_failed"
  | "ready"
  | "restore_queued"
  | "restoring"
  | "restore_failed"
  | "delete_queued"
  | "deleting"
  | "delete_failed";

export interface TaskArchiveTokenStats {
  calls?: number;
  input_tokens?: number;
  output_tokens?: number;
  cache_read_tokens?: number;
  cache_write_tokens?: number;
}

export interface TaskArchive {
  storage?: "local" | "s3";
  id: number;
  task_id: number;
  state: TaskArchiveState;
  phase: string;
  progress: number;
  error?: string;
  warnings?: string[];
  format_version: number;
  sha256?: string;
  original_size: number;
  compressed_size: number;
  task_name: string;
  task_description: string;
  task_goal: string;
  original_status: TaskStatus;
  category_id?: number;
  category_name?: string;
  source_task_ids: number[];
  remaining_timeout_seconds: number;
  data_counts: Record<string, number>;
  aggregate_stats: {
    tokens?: TaskArchiveTokenStats;
    skills?: Record<string, number>;
    tools?: Record<string, number>;
    findings?: Record<string, number>;
  };
  archived_at?: string;
  requested_at: string;
  created_at: string;
  updated_at: string;
}

export interface TaskArchivePage {
  items: TaskArchive[];
  total: number;
  page: number;
  size: number;
}

export interface ArchiveBatchItem {
  id: string;
  archive_id?: number;
  ok: boolean;
  queued: boolean;
  error?: string;
}

// ---- Asset graph (global, shared across tasks) ----
export type AssetType =
  | "company"
  | "domain"
  | "ip"
  | "port"
  | "service"
  | "site"
  | "endpoint"
  | "parameter"
  | "tech"
  | "credential"
  | "data";

export type NodeState = "observed" | "confirmed" | "tombstoned";

export interface AssetNode {
  id: string;
  type: AssetType;
  name: string;
  key: string; // nkey
  value?: string;
  company_id?: string; // owning company asset id; empty = unassigned
  state: NodeState;
  confidence: number; // 0..1
  attrs?: Record<string, unknown>;
  first_seen: string;
  last_seen: string;
}

export type AssetRel =
  | "owns"
  | "resolves"
  | "exposes"
  | "runs"
  | "serves"
  | "has_endpoint"
  | "has_param"
  | "fingerprinted"
  | "authenticates_as"
  | "reachable"
  | "has_subdomain";

export interface Edge {
  src: string;
  dst: string;
  rel: AssetRel | ExploreRel;
}

// Task asset view — server-side enriched, paginated.
export interface TaskAssetRef {
  id: string;
  name?: string;
  key: string;
  attrs?: Record<string, unknown>;
}

export interface TaskAssetItem extends AssetNode {
  techs?: TaskAssetRef[];
  auth?: TaskAssetRef[];
  params?: TaskAssetRef[];
}

export interface TaskAssetView {
  counts: Record<string, number>;
  total: number;
  items: TaskAssetItem[];
}

// ---- New unified asset model (new backend) ----
export type NewAssetType = "root_domain" | "ip" | "subdomain" | "app" | "service" | "endpoint";
export type AssetSourceKind =
  | "manual"
  | "scan"
  | "agent"
  | "fofa"
  | "scopesentry"
  | "ct"
  | "passive_dns"
  | "import"
  | "system"
  | "legacy";

export interface Asset {
  id: number;
  type: NewAssetType;
  company_id?: number;
  task_ids: number[];
  domain?: string;
  root_domain?: string;
  ip?: string;
  c_segment?: string;
  port?: number;
  icp?: string;
  bound_domains?: string[];
  open_ports?: { port: number; protocol?: string; service?: string }[];
  record_type?: string;
  record_value?: string[] | string;
  bundle_id?: string;
  app_name?: string;
  category?: string;
  app_description?: string;
  app_icp?: string;
  url?: string;
  service_type?: string;
  service_name?: string;
  service_product?: string;
  service_version?: string;
  service_cpe?: string[];
  favicon_mmh3?: string;
  favicon_url?: string;
  status_code?: number;
  content_length?: number;
  page_title?: string;
  technologies?: string[];
  auth?: Record<string, unknown>[];
  method?: string;
  params?: Record<string, unknown>[];
  extra?: Record<string, unknown>;
  last_seen: string;
  first_seen?: string;
  web_server?: string;
  cdn_name?: string;
  jarm?: string;
  tls?: Record<string, unknown>;
  tags?: string[];
  response_body_hash?: string;
  screenshot_artifact_id?: number | null;
  country_code?: string;
  source_kind: AssetSourceKind;
  source_ref?: string;
  source_count: number;
  task_source?: string;
  task_source_summary?: string;
  task_source_node_id?: number;
  quality?: "ok" | "suspicious";
  quality_reason?: string;
  /** Task-independent entry priority summary attached by the asset list API. */
  priority?: AssetPrioritySummary | null;
}

export interface AssetPrioritySummary {
  score_id: number;
  entry_kind?: string;
  entry_key?: string;
  priority_score: number | null;
  priority_band: "critical" | "high" | "normal" | "low" | "insufficient_data" | string;
  score_status: string;
  profile_completeness?: number | null;
  entry_count: number;
  scored_at?: string | null;
  evidence_updated_at?: string | null;
}

export interface AssetPriorityEntry {
  score_id: number;
  asset_id: number;
  label?: string;
  asset_type?: string;
  entry_kind: string;
  entry_key: string;
  priority_score: number | null;
  priority_band: "critical" | "high" | "normal" | "low" | "insufficient_data" | string;
  confidence: number | null;
  profile_completeness: number | null;
  profile_status: string;
  score_status: string;
  components: unknown;
  reasons: unknown;
  business_impact?: AssetPriorityBusinessImpact | null;
  missing_data: unknown;
  model_version: string;
  profile_model_version: string;
  evidence_updated_at?: string | null;
  scored_at: string;
}

export interface AssetPriorityHistoryEntry {
  history_id: number;
  score_id: number;
  trigger_reason: string;
  snapshot: unknown;
  created_at: string;
}

export interface AssetPriorityBusinessImpact {
  score_id: number;
  rating: number;
  rationale: string;
  actor_name: string;
  updated_at: string;
}

export interface AssetPriorityBusinessImpactHistoryEntry {
  history_id: number;
  score_id: number;
  rating: number;
  rationale: string;
  actor_name: string;
  created_at: string;
}

export interface AssetPriorityDecision {
  decision_id: number;
  score_id: number;
  decision: "selected" | "skipped" | "outside_queue";
  reason: string;
  action_id?: string;
  snapshot: unknown;
  created_at: string;
}

export type AssetCompletionState = "pending" | "queued" | "running" | "done" | "skipped" | "failed";

export interface AssetCompletionLane {
  state: AssetCompletionState;
  reason?: string;
  attempts: number;
  last_attempt_at?: string | null;
}

export interface AssetCompletion {
  dns: AssetCompletionLane;
  http: AssetCompletionLane;
  identity?: AssetCompletionLane;
  discovery?: AssetCompletionLane;
  screenshot: AssetCompletionLane;
}

export interface AssetDNSRecord {
  id?: number;
  asset_id: number;
  name: string;
  record_type: string;
  value: string;
  ttl?: number | null;
  source: string;
  first_seen: string;
  last_seen: string;
}

export interface AssetCertificate {
  id?: number;
  asset_id: number;
  fingerprint_sha256: string;
  subject: string;
  issuer: string;
  serial: string;
  sans: string[];
  not_before: string;
  not_after: string;
  chain: Record<string, unknown>[];
  source: string;
  first_seen: string;
  last_seen: string;
}

export interface AssetHTTPDetail {
  asset_id: number;
  url: string;
  final_url: string;
  status_code?: number | null;
  content_type?: string;
  server?: string;
  headers: Record<string, string>;
  redirect_chain: { from: string; to: string; status_code: number; location?: string }[];
  security_headers: Record<string, string>;
  tls: Record<string, unknown>;
  body_sha256?: string;
  observed_at: string;
  source: string;
}

export interface AssetServiceDetail {
  id?: number;
  asset_id: number;
  ip?: string;
  port: number;
  protocol: string;
  state: string;
  service_name?: string;
  product?: string;
  version?: string;
  cpe: string[];
  banner?: string;
  os?: string;
  extra?: Record<string, unknown>;
  source?: string;
  first_seen: string;
  last_seen: string;
}

export interface AssetIdentity {
  id?: number;
  asset_id: number;
  kind: "asn" | "rdap" | "whois" | "cloud" | "organization";
  key: string;
  value: string;
  data: Record<string, unknown>;
  source: string;
  first_seen: string;
  last_seen: string;
}

export interface AssetRelationship {
  id?: number;
  from_asset_id: number;
  to_asset_id?: number | null;
  to_key?: string;
  relation: string;
  source: string;
  confidence: "observed" | "inferred" | "candidate";
  first_seen: string;
  last_seen: string;
}

export interface AssetCollection {
  asset_id: number;
  dns: AssetDNSRecord[];
  certificates: AssetCertificate[];
  http?: AssetHTTPDetail;
  services: AssetServiceDetail[];
  identities: AssetIdentity[];
  relationships: AssetRelationship[];
}

export interface AssetCollectionBackfillCounts {
  dns: number;
  http: number;
  identity: number;
  discovery: number;
  assets: number;
}

export interface AssetCollectionBackfillResult {
  dry_run: boolean;
  counts: AssetCollectionBackfillCounts;
  queued: string[];
  skipped: string[];
  dropped: string[];
}

export interface AssetProvenance {
  id: number;
  asset_id: number;
  source_kind: AssetSourceKind;
  source_ref?: string;
  engine?: string;
  external_id?: string;
  source_observed_at?: string;
  retrieved_at: string;
  confidence: string;
  metadata?: Record<string, unknown>;
}

export interface AssetScanHistoryItem {
  id: number;
  job_id: number;
  job_name: string;
  run_id: number;
  run_status: string;
  engine: string;
  kind: string;
  asset_key: string;
  observed_at: string;
  data?: Record<string, unknown>;
  record_hash: string;
}

export interface AssetQualityReport {
  suspicious: number;
  reasons: Record<string, number>;
}

export interface AssetCompanyCount {
  company_id: number;
  name: string;
  count: number;
}

export interface AssetOverview {
  total: number;
  assigned: number;
  unassigned: number;
  companies: number;
  new_last_7_days: number;
  stale_last_30_days: number;
  service_total: number;
  screenshot_ready: number;
  screenshot_missing: number;
  http_failed: number;
  dns_pending: number;
  by_type: Record<string, number>;
  by_source: Record<string, number>;
  top_companies: AssetCompanyCount[];
}

// ---- Resource planes (external | intranet | cloud) ----
export type AssetPlane = "external" | "intranet" | "cloud";
export type AssetPlaneKind = "intranet" | "cloud";

export interface AssetOwnerScope {
  id?: number;
  kind: "company" | "unassigned" | "all";
  company_id?: number;
  value: string;
  company_name?: string;
}

export type AssetPlaneCapabilityState =
  | "not_configured"
  | "configured_not_synced"
  | "syncing"
  | "ready"
  | "empty"
  | "stale"
  | "error"
  | "disabled"
  | "unsupported";

export interface AssetPlaneCapability {
  key: string;
  label: string;
  state: AssetPlaneCapabilityState;
  source_id?: number;
  source_name?: string;
  last_success_at?: string;
  stale_after?: string;
  last_error?: string;
  detail?: Record<string, unknown>;
}

export interface AssetPlaneSource {
  id: number;
  name: string;
  source_kind: string;
  source_key: string;
  enabled: boolean;
  status: string;
  last_attempt_at?: string;
  last_success_at?: string;
  stale_after?: string;
  last_error?: string;
}

export interface AssetPlaneSourceCapabilityDetail {
  key: string;
  state: AssetPlaneCapabilityState;
  last_success_at?: string;
  last_error?: string;
  detail?: Record<string, unknown>;
}

export interface AssetPlaneSourceDetail {
  id: number;
  owner_scope_id: number;
  plane: AssetPlaneKind;
  source_kind: string;
  source_key: string;
  name: string;
  config: Record<string, unknown>;
  enabled: boolean;
  status: string;
  credential_configured: boolean;
  sync_cursor_set: boolean;
  last_attempt_at?: string;
  last_success_at?: string;
  last_full_sync_at?: string;
  stale_after?: string;
  next_sync_at?: string;
  last_error: string;
  sync_interval_minutes: number;
  capabilities: AssetPlaneSourceCapabilityDetail[];
}

export interface AssetPlaneSourceInput {
  source_key?: string;
  source_kind: string;
  name?: string;
  config: Record<string, unknown>;
  credentials?: Record<string, string>;
  clear_credentials?: boolean;
  enabled?: boolean;
  sync_interval_minutes?: number;
}

export interface AssetPlaneSourceRun {
  id: number;
  source_id: number;
  mode: "manual" | "scheduled" | "full" | "incremental";
  status: "running" | "succeeded" | "failed";
  started_at: string;
  finished_at?: string;
  duration_ms: number;
  counts?: Record<string, number>;
  error: string;
}

export interface AssetPlaneNetworkScope {
  id: number;
  name: string;
  scope_kind: string;
  cidrs: string[];
  status: string;
  provisional: boolean;
  source_kind?: string;
  labels?: Record<string, unknown>;
}

export interface AssetPlaneOverview {
  plane: AssetPlaneKind;
  owner_scope: AssetOwnerScope;
  counts: Record<string, number>;
  join_states?: Record<string, number>;
  missing_count: number;
  network_scopes?: AssetPlaneNetworkScope[];
  capabilities: AssetPlaneCapability[];
  sources: AssetPlaneSource[];
  generated_at: string;
}

export interface AssetPlaneItem {
  ref_id: number;
  kind: string;
  subtype?: string;
  name: string;
  secondary?: string;
  scope?: string;
  domain?: string;
  join_state?: string;
  summary?: string;
  status: string;
  last_seen?: string;
  facet_a?: string;
  facet_b?: string;
  has_missing: boolean;
  critical_roles?: string[];
  services?: string[];
  sources?: string[];
  missing_fields?: string[];
  attrs?: Record<string, unknown>;
}

export interface AssetPlaneFacetValue {
  value: string;
  label: string;
  count: number;
}

export interface AssetPlaneFacetGroup {
  key: string;
  label: string;
  values: AssetPlaneFacetValue[];
}

export interface AssetPlaneList {
  plane: AssetPlaneKind;
  owner_scope: AssetOwnerScope;
  items: AssetPlaneItem[];
  total: number;
  count: number;
  facets?: AssetPlaneFacetGroup[];
}

export interface AssetPlaneObservation {
  source_kind: string;
  source_id?: string;
  method: string;
  confidence: number;
  first_seen: string;
  last_seen: string;
  evidence?: Record<string, unknown>;
}

export interface AssetPlaneRelation {
  relation_kind: string;
  direction: string;
  state: string;
  source_kind?: string;
  source_id?: string;
  confidence: number;
  endpoint_role: string;
  other_ref_id: number;
  other_plane: string;
  other_kind: string;
  other_name: string;
  last_seen: string;
  confirmed_at?: string;
}

export interface AssetPlaneStructured {
  acl_entries?: Record<string, unknown>[];
  adcs_authorities?: Record<string, unknown>[];
  adcs_templates?: Record<string, unknown>[];
  ous?: Record<string, unknown>[];
  gpos?: Record<string, unknown>[];
  trusts?: Record<string, unknown>[];
  addresses?: Record<string, unknown>[];
  directory_bindings?: Record<string, unknown>[];
  local_identities?: Record<string, unknown>[];
  services?: Record<string, unknown>[];
  apps?: Record<string, unknown>[];
  nat_views?: Record<string, unknown>[];
  pim_assignments?: Record<string, unknown>[];
  conditional_access_policies?: Record<string, unknown>[];
  rbac_assignments?: Record<string, unknown>[];
  app_permission_grants?: Record<string, unknown>[];
  federation_configs?: Record<string, unknown>[];
  external_tenants?: Record<string, unknown>[];
  intune_records?: Record<string, unknown>[];
}

export interface AssetPlaneDetail {
  plane: AssetPlaneKind;
  owner_scope: AssetOwnerScope;
  item: AssetPlaneItem;
  fields: Record<string, unknown>;
  structured?: AssetPlaneStructured;
  observations: AssetPlaneObservation[];
  relations: AssetPlaneRelation[];
}

export interface AssetPlaneDHCPLease {
  lease_id?: string;
  ip_address: string;
  mac_address?: string;
  hostname?: string;
  network_scope_id?: number;
  valid_from?: string;
  valid_to?: string;
  extra?: Record<string, unknown>;
}

export interface AssetPlaneDHCPLeaseSnapshot {
  full?: boolean;
  started_at?: string;
  leases: AssetPlaneDHCPLease[];
}

export interface AssetPlaneApplyResult {
  created: number;
  updated: number;
  stale: number;
  deleted: number;
  observations: number;
  relations: number;
  counts: Record<string, number>;
}

export interface AssetHealth {
  http_total: number;
  status_covered: number;
  title_covered: number;
  favicon_covered: number;
  screenshot_covered: number;
  screenshot_pending: number;
  screenshot_skipped: number;
  probe_pending: number;
  probe_backoff: number;
  invalid_screenshot_refs: number;
  stale_screenshot_jobs: number;
  screenshot_artifacts: number;
  screenshot_zero_bytes: number;
  screenshot_bytes: number;
  structured_total: number;
  structured_covered: number;
  http_detail_total: number;
  http_detail_covered: number;
  dns_total: number;
  dns_covered: number;
  certificate_total: number;
  certificate_covered: number;
  service_total: number;
  service_covered: number;
  identity_total: number;
  identity_covered: number;
  relationship_total: number;
  relationship_covered: number;
}

export interface AssetFacetValue {
  value: string;
  count: number;
  /** Representative image for dimensions that render one (favicon). */
  icon?: string;
}

export interface AssetFacetGroup {
  key: string;
  values: AssetFacetValue[];
}

export interface AssetFacets {
  groups: AssetFacetGroup[];
  geoip_configured?: boolean;
}

export interface AssetFamilySummary {
  root_domain: string;
  root_domain_count: number;
  subdomain_count: number;
  service_count: number;
  endpoint_count: number;
  ip_count: number;
  total: number;
  sources: AssetSourceKind[];
  last_seen: string;
}

export interface AssetFamilySource {
  source_kind: AssetSourceKind;
  asset_count: number;
  observation_count: number;
}

export interface AssetFamilyDetail {
  root_domain: string;
  counts: Record<string, number>;
  ip_count: number;
  total: number;
  last_seen: string;
  sources: AssetFamilySource[];
  assets: Asset[];
}

export interface IntentAsset {
  intent_id: number | string;
  asset_id: number;
  type: NewAssetType;
  label: string;
  source: string;
  source_summary: string;
  source_node_id?: number;
  source_task_id: number;
  inherited: boolean;
}

export interface TaskAssetMutation {
  requested: number;
  attached: number;
  existing: number;
}

export interface TaskAssetScopeMutation {
  requested: number;
  assets_linked: number;
  assets_existing: number;
  scopes_added: number;
  scopes_existing: number;
}

// ---- Asset coverage graph (per task) ----
// Gap kinds mirror the backend db.Gap* constants for the coverage ledger.
export type TaskCoverageGapKind = "needs_follow_up" | "unrecorded_risk_class" | "missing_evidence" | "missing_reason";

// One node of the force-directed "asset coverage graph". key is unique: asset="a:<id>",
// company="c:<id>", root domain without an asset row="r:<domain>". in_scope=false nodes are grey context nodes used only for connecting.
export interface CoverageGraphNode {
  key: string;
  kind: "company" | "root_domain" | "subdomain" | "ip" | "service" | "app" | "endpoint";
  label: string;
  tested: boolean;
  in_scope: boolean;
  asset_id?: number;
  company_id?: number;
  domain?: string;
  root_domain?: string;
  ip?: string;
  url?: string;
  port?: number;
  service_type?: string;
  app_name?: string;
  page_title?: string;
  status_code?: number;
}

export interface CoverageGraphEdge {
  src: string;
  dst: string;
}

export interface CoverageGraphData {
  nodes: CoverageGraphNode[];
  edges: CoverageGraphEdge[];
}

// Intents/facts/findings of an asset in this task's exploration graph (for the coverage graph node drawer).
export interface CoverageAssetRef {
  id: number;
  kind: string;
  state: string;
  summary: string;
  source_task_id?: string;
  inherited?: boolean;
}
export interface CoverageAssetRefs {
  intents: CoverageAssetRef[];
  facts: CoverageAssetRef[];
  findings: CoverageAssetRef[];
}

// ---- Workspace file manager (workDir) ----
export interface WorkspaceEntry {
  name: string;
  path: string; // workspace-relative, forward slashes
  dir: boolean;
  size: number;
  mtime: number; // unix millis
}
export interface WorkspaceListing {
  path: string;
  entries: WorkspaceEntry[];
}
export interface WorkspaceFile {
  path: string;
  size: number;
  binary: boolean;
  too_large?: boolean;
  content?: string;
}

// One row of a task's test scope. approved_by_operator rows also grant target
// gate / sandbox egress; agent/auto rows stay coverage-only until approved.
export interface TaskScopeRow {
  id: number;
  task_id: number;
  kind: "company" | "root_domain" | "subdomain" | "ip" | "cidr" | "icp" | "keyword";
  company_id?: number;
  company_name?: string; // resolved by a backend JOIN on companies; present only for kind=company
  domain?: string;
  net?: string;
  value?: string;
  source: "auto" | "agent" | "manual";
  reason?: string;
  expanded?: boolean;
  approved_by_operator: boolean;
  approved_by?: string;
  approved_at?: string;
}

// A host and port a human approved for one task, with the addresses shown at
// approval time. Revoking it makes the next call ask again.
export interface TargetPin {
  id: number;
  task_id: number | null;
  conversation_id: number | null;
  host: string;
  port: number;
  version: number;
  pinned_ips: string[];
  resolver: string;
  resolved_at: string;
  status: "active" | "superseded" | "revoked";
  intercept_id: number | null;
  decided_by: string;
  decided_from: string;
  name_only_effective: boolean;
  revoked_at?: string;
  revoked_reason?: string;
  created_at: string;
}

export type CompanyScopeKind = "domain" | "ip" | "cidr" | "icp" | "keyword";

// Structured asset scope rules submitted when creating a company.
export interface CompanyScopeRule {
  kind: CompanyScopeKind;
  value: string;
}

// Result of writing asset scopes. errors are invalid rows from this submission; warnings
// are pre-existing data problems unrelated to this submission that would make ownership results miss expectations (e.g. an asset whose ip field stores a hostname).
export interface CompanyScopeMutation {
  added: number;
  skipped: number;
  invalid: number;
  errors?: string[];
  warnings?: string[];
}

// One row of a company's asset scope rules (the single source of truth for ownership).
export interface ScopeRow {
  id: number;
  company_id: number;
  kind: CompanyScopeKind;
  domain?: string; // present when kind=domain
  net?: string; // present when kind=ip|cidr
  value?: string; // may be returned directly by the backend when kind=icp|keyword
  raw: string; // raw user input, for display and backfill
  reason?: string;
}

// Company: the type=company asset node + logo + asset counts + asset scope rules.
export interface Company {
  id: number;
  name: string;
  logo?: string; // custom remote logo URL
  logo_url?: string; // same-origin display URL for custom or auto-detected logos
  logo_source?: "auto" | "custom" | "default";
  asset_count: number;
  scope?: ScopeRow[];
}

// ---- Internal proxy / remote runner nodes ----
export type ProxyNodeStatus = "pending" | "approved" | "online" | "draining" | "offline" | "revoked";
export type ProxyNodeMode = "worker" | "tunnel";
export type ProxyNodeChannel = "modern" | "legacy";
export type ProxyNodeDesiredState = "active" | "draining" | "revoked";

export interface ProxyNode {
  id: string;
  name: string;
  company_id: number;
  company_name: string;
  labels: Record<string, string>;
  status: ProxyNodeStatus;
  desired_state: ProxyNodeDesiredState;
  version: string;
  platform: string;
  build_channel: ProxyNodeChannel;
  os_build: string;
  execution_mode: ProxyNodeMode;
  backend: string;
  capabilities: string[];
  capacity: number;
  cert_fingerprint?: string;
  cert_serial?: string;
  cert_not_after?: string;
  last_error?: string;
  last_error_at?: string;
  last_seen_at?: string;
  enrolled_at?: string;
  approved_at?: string;
  revoked_at?: string;
  drain_reason?: string;
  revoked_reason?: string;
  active_proxy_streams: number;
  proxy_rejected_total: number;
  running_tasks: number;
  max_streams_per_task?: number;
  created_at: string;
  updated_at: string;
}

export interface ProxyNodeSummary {
  nodes: { online: number; total: number; pending: number; offline: number; draining: number };
  cert_expiring: number;
  active_proxy_streams: number;
  coverage: { covered: number; gaps: number; overreach: number; unverified: number };
  alerts?: string[];
}

export interface ProxyEnrollmentCommand {
  token: string;
  expires_at: string;
  ca_fingerprint: string;
  panel_url: string;
  execution_mode: ProxyNodeMode;
  build_channel: ProxyNodeChannel;
  command_linux: string;
  command_windows: string;
  one_click_linux: string;
  one_click_windows: string;
  install_command_linux?: string;
  install_command_windows?: string;
  download_command_linux: string;
  setup_command_linux: string;
  download_command_windows: string;
  setup_command_windows: string;
  binary_path_linux: string;
  binary_path_windows: string;
  direct_download_command_linux?: string;
  direct_run_command_linux?: string;
  direct_download_command_windows?: string;
  direct_run_command_windows?: string;
  direct_binary_linux?: string;
  direct_binary_windows?: string;
  auto_download_linux?: boolean;
  auto_download_windows?: boolean;
}

export interface ProxyAuditEvent {
  id: number;
  occurred_at: string;
  actor_type: string;
  actor_id: string;
  company_id?: number;
  runner_id?: string;
  task_id?: number;
  action: string;
  target?: string;
  before?: unknown;
  after?: unknown;
  request_id?: string;
  remote_addr?: string;
}

export interface ProxyAccessAuditItem {
  id: number;
  occurred_at: string;
  company_id: number;
  company_name: string;
  task_id?: number;
  runner_id?: string;
  node_name?: string;
  action: string;
  target?: string;
  decision: "allow" | "deny";
  reason?: string;
  scope_revision?: number;
  request_id?: string;
  resolved_ip?: string;
  requested_by?: string;
}

export interface ProxyCoverageResponse {
  summary: { covered: number; gaps: number; overreach: number; unverified: number };
  authorizations?: number;
  items: Array<{
    company_id: number;
    company_name: string;
    scope: string;
    port?: number;
    nodes: string[];
    status: "covered" | "gap" | "overreach" | "unverified";
    last_verified_at?: string;
  }>;
  note?: string;
}

export interface ProxyProbeResult {
  request_id: string;
  company_id: number;
  node_id: string;
  node_name: string;
  target: string;
  port: number;
  scheme: "http-connect" | "socks5";
  reachable: boolean;
  latency_ms: number;
  resolved_ip?: string;
  error?: string;
}

export type CompanyAuthorizationStatus = "active" | "scheduled" | "expired" | "revoked";

export interface CompanyAuthorizationScope {
  domains: string[];
  cidrs: string[];
}

export interface CompanyAuthorization {
  id: number;
  company_id: number;
  authorized_by: string;
  authorization_ref: string;
  starts_at: string;
  ends_at: string;
  status: CompanyAuthorizationStatus;
  document_url?: string;
  scope: CompanyAuthorizationScope;
  revoked_by?: string;
  revoked_at?: string;
  created_at: string;
  active: boolean;
  scope_entries: number;
}

export interface CompanyAuthorizationCreate {
  authorized_by: string;
  authorization_ref: string;
  starts_at: string;
  ends_at: string;
  document_url?: string;
  scope: CompanyAuthorizationScope;
}

export interface TaskExecutionBinding {
  task_id: number;
  company_id: number;
  egress_company_id: number;
  worker_runner_id?: string;
  egress_runner_id?: string;
  scope_revision: number;
  scope_frozen_at?: string;
  execution_state: string;
  required_capabilities: string[];
  scope: CompanyAuthorizationScope;
  reservation?: {
    reservation_id: string;
    task_id: number;
    company_id: number;
    worker_runner_id?: string;
    tunnel_runner_id: string;
    scope_revision: number;
    scope: CompanyAuthorizationScope;
    status: string;
    max_streams: number;
    active_streams: number;
    expires_at: string;
    last_used_at?: string;
    created_at: string;
  };
}

export interface TaskPreflightResult {
  binding: TaskExecutionBinding;
  worker: ExecutionRunner;
  tunnel: ExecutionRunner;
  egress_token: string;
}

export interface TaskVerifyCheck {
  name: "exec" | "taskfs" | "egress" | string;
  ok: boolean;
  skipped?: boolean;
  detail: string;
  duration_ms: number;
}

export interface TaskVerifyResult {
  task_id: number;
  worker_runner_id?: string;
  egress_runner_id?: string;
  execution_plane: "panel" | "runner";
  ok: boolean;
  checks: TaskVerifyCheck[];
}

export interface ExecutionRunner {
  id: string;
  name: string;
  execution_mode: "worker" | "tunnel";
  platform: string;
  capabilities: string[];
  capacity: number;
  active: number;
}

// ---- Exploration graph (per task) ----
export type ExploreKind = "task" | "begin" | "goal" | "intent" | "fact" | "finding" | "hint" | "digest";
export type GoalState = "open" | "met" | "abandoned";
export type IntentState = "open" | "running" | "paused" | "done" | "blocked" | "exhausted" | "stopped";
export type FindingState = "confirmed" | "dismissed";
export type HintState = "active" | "consumed";
export type ExploreRel = "spawns" | "derived_from" | "yields" | "proves" | "covers";

export interface TaskNode {
  id: string;
  type: ExploreKind;
  payload?: string;
  priority: number; // 0..10
  state: string; // GoalState | IntentState | FindingState | HintState
  origin: string;
  ts: string;
  source_task_id?: string;
  inherited?: boolean;
  delete_reason?: string; // deletion reason when the intent is soft-deleted (state='deleted')
}

// One broadcast board page: nodes paginated by creation order + the edges involved on this
// page + the nodes at the other ends (refs, indexed by id), so each broadcast can say "where it came from, what it produced" without pulling the whole graph.
export interface ExplorationNodePage {
  items: TaskNode[];
  total: number;
  page: number;
  size: number;
  edges: Edge[];
  refs: Record<string, TaskNode>;
  // node id → assets anchored to that node (shown alongside broadcast expansion, incl. this page's nodes and their neighbors).
  assets: Record<string, FindingAsset[]>;
  asset_refs?: Record<string, AssetRefSummary[]>;
}

export interface ExplorationNodeQuery {
  page?: number;
  size?: number;
  kinds?: ExploreKind[];
  states?: string[];
  q?: string;
  order?: "asc" | "desc";
}

// Goals for the goal management card (the backend already splits payload into text/vulnclass).
export interface TaskGoal {
  id: string;
  text: string;
  vulnclass?: string;
  state: string; // GoalState
  origin?: string;
  ts: string;
}

// Operation constraints for the constraint management card (allow=permit / deny=forbid).
export type ConstraintKind = "allow" | "deny";
export interface TaskConstraint {
  id: string;
  kind: ConstraintKind;
  text: string;
  origin?: string;
  ts?: string;
}

// ---- Findings ----
export type Severity = "critical" | "high" | "medium" | "low";

// Vulnerability handling status: Pending / In progress / Confirmed / Resolved / Fixed / False positive / Ignored / Duplicate / Risk accepted.
export type FindingStatus =
  | "pending"
  | "in_progress"
  | "confirmed"
  | "resolved"
  | "fixed"
  | "false_positive"
  | "ignored"
  | "duplicate"
  | "risk_accepted";

// Verification status (S1): the automated proof-of-exploitation outcome, distinct from the
// human triage status above. "blocked" is produced by no path yet but is displayed when present.
export type VerificationStatus = "verified" | "unverified" | "blocked" | "not_assessed" | "false_positive";

// Report stage after triage: a finding can be confirmed and submitted at the same time.
export type FindingReportState = "none" | "submitted" | "accepted" | "rejected" | "duplicate";

// FindingAsset is an asset bound to a vulnerability (label pre-rendered by the backend).
export interface FindingAsset {
  id: string;
  type: string;
  label: string;
}

export interface Finding {
  traffic_count?: number;
  evidence_version?: number;
  report_evidence_version?: number;
  report_stale?: boolean;
  poe_level?: number; // proof-of-exploitation level (3 or 4 when verified); 0 = none declared
  verification_status?: VerificationStatus; // automated verification outcome (S1)
  verification_note?: string; // why the status was reached; empty when verified
  counterevidence?: string; // what was tested and did not work; optional, omitted when empty
  confidence_rationale?: string; // why the conclusion holds; optional, omitted when empty
  id: string;
  finding_id?: string; // row id in the standalone findings table, the handle for status updates (may be missing for old in-task nodes)
  vulnclass: string;
  name?: string; // vulnerability name; display falls back to vulnclass when empty
  severity: Severity;
  status: FindingStatus;
  report_state?: FindingReportState; // workflow stage after triage; default none
  summary: string;
  evidence: string;
  report?: string; // detailed report (Markdown); returned only by the detail endpoint, empty in lists
  report_zh?: string; // cached Chinese translation of report; detail endpoint only
  duplicate_of?: string; // canonical finding id when this row repeats an existing issue
  finding_case_id?: string; // semantic finding case this finding currently belongs to
  intent_id?: string;
  param_id?: string;
  task_id?: string;
  task_description?: string;
  source_task_id?: string;
  inherited?: boolean;
  assets?: FindingAsset[];
  asset_refs?: AssetRefSummary[]; // cross-plane references (intranet/cloud), external assets remain in assets
  ts: string;
}

export type FindingCaseState = "active" | "dissolved";
export type FindingCaseDecision = "merged" | "independent";

export interface FindingCaseMember {
  finding_id: number;
  vulnclass: string;
  name: string;
  severity: Severity;
  summary: string;
  status: FindingStatus;
  verification_status?: VerificationStatus;
  added_by: string;
  added_at: string;
}

export interface FindingCaseEvent {
  id: number;
  case_id: number;
  event_type: string;
  actor: string;
  detail?: Record<string, unknown>;
  created_at: string;
}

export interface FindingCaseReview {
  id: number;
  case_id: number;
  finding_id: number;
  decision: FindingCaseDecision;
  reason: string;
  root_cause_evidence: string;
  reviewer: string;
  created_at: string;
}

export interface FindingCase {
  id: number;
  task_id: number;
  title: string;
  summary: string;
  severity: Severity | "";
  report: string;
  report_version: number;
  state: FindingCaseState;
  created_by: string;
  created_at: string;
  updated_at: string;
  members?: FindingCaseMember[];
  events?: FindingCaseEvent[];
  reviews?: FindingCaseReview[];
}

// FindingsPage is the server-side paginated response of the findings list.
export interface FindingsPage {
  items: Finding[];
  total: number;
  page: number;
  page_size: number;
}

export interface FindingGroup {
  task_id: string | number | null;
  task_name?: string; // optional task name; empty/absent = untitled
  task_description: string;
  task_status: string;
  count: number;
  critical: number;
  high: number;
  medium: number;
  low: number;
  last_found_at: string;
}

export interface FindingGroupsPage {
  items: FindingGroup[];
  total: number;
  finding_total: number;
  page: number;
  page_size: number;
}

export interface FindingDeepenResponse {
  task_id: string;
  intent_id: string;
  state: IntentState;
  queued: boolean;
}

// FindingStats is the whole-table findings aggregate (stat cards + vulnerability type dropdown), computed server-side, unaffected by pagination.
export interface FindingStats {
  total: number;
  pending: number;
  submitted: number;
  accepted: number;
  critical: number;
  high: number;
  medium: number;
  low: number;
  vulnclasses: string[];
  tasks: FindingTaskOption[];
}

// FindingTaskOption is one entry of the findings page's "by task" filter dropdown: tasks
// with vulnerabilities (an empty description means the task was deleted; the frontend falls back to showing the id) and their vulnerability counts.
export interface FindingTaskOption {
  id: string | number;
  name?: string; // optional task name; empty/absent = untitled
  description: string;
  count: number;
}

// FindingQuery is the findings list pagination/filter/sort parameters.
export interface FindingQuery {
  page: number;
  pageSize: number;
  severity?: "all" | Severity;
  status?: "all" | FindingStatus;
  reportState?: "all" | FindingReportState;
  verificationStatus?: "all" | VerificationStatus;
  vulnclass?: string;
  task?: string; // task id; "all"/empty = no task filter
  query?: string;
  sort?: "severity" | "time";
  // asset tree node key; selecting a node selects its whole subtree. Empty = no asset filter.
  assetScope?: string;
  // company id from the sidebar switcher; also narrows the asset tree. Empty = all companies.
  company?: string;
  // Show later observations that point at a canonical finding. Defaults to off.
  showDuplicates?: boolean;
}

// ---- Findings by asset (asset view) ----
export type FindingAssetKind = "company" | "root_domain" | "subdomain" | "ip" | "service" | "app" | "endpoint" | "none";

// FindingAssetNode is one node of the asset tree. keys look like a:<id> (asset), c:<id>
// (company), r:<domain> (root domain with no asset row), __none__ (no linked asset).
export interface FindingAssetNode {
  key: string;
  parent?: string;
  kind: FindingAssetKind;
  label: string;
  asset_id?: number;
  company_id?: number;
  self: number; // findings attached directly to this asset
  total: number; // including descendants, deduplicated by finding
  critical: number;
  high: number;
  medium: number;
  low: number;
  last_found_at: string;
}

export interface FindingAssetTree {
  nodes: FindingAssetNode[];
  finding_total: number;
  truncated: boolean;
  dropped_kinds?: string[];
}

// FINDING_UNASSIGNED_ASSET corresponds to the backend's db.FindingUnassignedAsset.
export const FINDING_UNASSIGNED_ASSET = "__none__";

// ---- Activity / sessions ----
export type ActivityKind =
  | "tool_use"
  | "tool_result"
  | "text"
  | "thinking"
  | "result"
  | "user"
  | "intent" // LLM-generated exploration objective leading a worker session (UI-synthesized)
  | "round" // planner round boundary marker (engine-emitted)
  | "usage" // live cumulative token usage (per model turn); not rendered
  | "llm_switch" // automatic/manual task-level LLM switch
  | "llm_failover" // task-level provider switch / chain exhaustion audit event
  | "intercept_request"; // user-approval request from the intercept layer

// ChatAttachment is an uploaded file: path is relative to the session/task working directory (the agent's CWD).
export interface ChatAttachment {
  name: string;
  path: string;
  size: number;
  abs?: string; // absolute path (returned for scope=staging uploads; write it into the description before creating the task)
}

export interface Activity {
  seq: number;
  intent_id?: string;
  worker: string; // session owner: planner | mainagent | work#1 ...
  ts: string;
  kind: ActivityKind;
  tool?: string;
  tool_use_id?: string;
  is_error?: boolean;
  summary: string;
  detail?: string;
  metadata?: {
    llm_transition?: LLMTransition;
  };
  source_task_id?: string;
  inherited?: boolean;
  main_seg?: number; // main-agent conversation segment (present only on worker="mainagent" rows)
  // token usage (present only on kind='result')
  input_tokens?: number;
  output_tokens?: number;
  cache_read_tokens?: number;
  cache_write_tokens?: number;
}

export interface LLMAuditProfile {
  id: number;
  name: string;
  format: string;
  model: string;
}

export interface LLMTransition {
  mode: "automatic" | "manual" | "exhausted";
  reason: string;
  previous?: LLMAuditProfile;
  next?: LLMAuditProfile;
}

export interface TaskLLMResolution {
  profile_id?: number;
  name: string;
  format: string;
  model: string;
  source: "task_chain" | "agent_binding" | "global_profile" | "environment" | "global";
  available: boolean;
  reason?: string;
}

export interface TaskLLMResolutions {
  mainagent: TaskLLMResolution;
  planner: TaskLLMResolution;
  worker: TaskLLMResolution;
}

// ---- Agent triggers (P3 scheduling, custom agents only) ----
export interface AgentTrigger {
  id: number;
  agent_key: string;
  enabled: boolean;
  interval_sec: number; // scheduled: every N seconds (0 = not scheduled)
  on_finding: boolean; // fires when any task finds a finding
  on_goal_met: boolean; // fires when any task meets a goal
  on_task_timeout: boolean; // fires when any task times out
  on_tool_call: boolean; // fires when a selected tool is called (execution finished)
  on_task_create: boolean; // fires when any task is created
  interval_message: string; // standalone user message for each trigger condition
  finding_message: string;
  goal_message: string;
  task_timeout_message: string;
  tool_call_message: string;
  task_create_message: string;
  tool_names: string[]; // selected tool keys for on_tool_call (at least one)
  last_fire?: string;
}

// ---- Conversations (chat page) ----
export interface ActiveFindingRetest {
  id: number;
  finding_id: string;
  conversation_id: number;
  status: "pending" | "running";
}

export interface FindingRetest {
  id: number;
  finding_id: number;
  conversation_id: number | null;
  status: "pending" | "running" | "completed" | "failed" | "stopped";
  verdict: "" | "reproduced" | "fixed" | "inconclusive";
  notes: string;
  summary: string;
  evidence: string;
  error: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
}

export interface Conversation {
  id: number;
  running?: boolean; // live server state, returned with the conversation list
  agent_key: string;
  title: string;
  llm_profile_id?: number;
  pinned?: boolean;
  pinned_at?: string | null;
  created_at: string;
  updated_at: string;
}

// ---- Backend logs (/logs page) ----
export interface LogLine {
  seq: number;
  db_id?: number; // server_logs.id; present for DB-persisted lines
  ts: string;
  level: "info" | "warn" | "error";
  tag: string;
  text: string;
}

export type SessionRole = "mainagent" | "planner" | "worker" | "system";
export type SessionStatus = "running" | "paused" | "done" | "blocked" | "exhausted" | "pending" | "stopped" | "deleted";

// Daily token aggregate bucket (GET /api/tokens/daily).
export interface DailyTokenBucket {
  date: string; // "YYYY-MM-DD"
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
}

// Per-worker token usage (GET /api/exploration/tokens).
export interface TokenUsage {
  worker: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
}

export interface SessionTokenUsage {
  session: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
}

export interface BatchControlItem {
  id: string;
  ok: boolean;
  status?: string;
  queued?: boolean;
  error?: string;
}

// Per-task results of batch category changes. The only failure is the task already being deleted; the category write itself is atomic.
export interface BatchCategoryItem {
  id: string;
  ok: boolean;
  error?: string;
}

// Whole-task (all agents) token aggregate.
export interface TokenTotal {
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
}

// Global per-profile token spend from the llm_usage ledger (GET /api/tokens/usage).
export interface ProfileUsage {
  profile_name: string;
  calls: number;
  tasks: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  // Cost from the profile's stored prices, in the configured accounting currency;
  // absent when the profile has no price set.
  cost?: number | null;
}

// One (profile, UTC day) token bucket for the dashboard's daily chart (new source).
export interface ProfileDayUsage {
  profile_name: string;
  date: string; // YYYY-MM-DD
  calls: number;
  tasks: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost?: number | null;
}

// Response of GET /api/tokens/usage — the dashboard's "new" (llm_usage) token view.
export interface UsageStats {
  days?: number;
  price_currency?: "CNY" | "USD" | "EUR" | string;
  by_profile: ProfileUsage[];
  daily: ProfileDayUsage[];
}

// GET /api/tasks/{id}/budget — live task-level LLM run budget.
export interface TaskBudgetSpend {
  tokens: number;
  turns: number;
}

export interface TaskBudgetStatus {
  configured: boolean;
  state: "unlimited" | "healthy" | "at_margin" | "exhausted";
  task: {
    configured: boolean;
    tokens: number | null;
    turns: number | null;
    remaining?: { tokens: number | null; turns: number | null } | null;
  };
  spent: TaskBudgetSpend;
  worker_estimate: TaskBudgetSpend;
  planner_estimate: TaskBudgetSpend;
  wrapup: boolean;
  override_tokens: number;
  override_turns: number;
  default_tokens: number;
  default_turns: number;
}

// Per-model token usage for one task (GET /api/llm/records/by-model), from the
// always-on llm_usage metering ledger. calls = number of LLM calls on this model.
export interface ModelTokenStat {
  model: string;
  calls: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
}

export interface Session {
  id: string;
  role: SessionRole;
  title: string;
  status: SessionStatus;
  live: boolean;
  last_activity: string;
  intent_id?: string;
  source_task_id?: string;
  inherited?: boolean;
  seg?: number; // main-agent session: which conversation segment (0 = original)
}

// ---- Security ----
export interface AuditEntry {
  ts: string;
  tool: string;
  action: "allow" | "block";
  reason?: string;
  command?: string;
}

export interface Audit {
  entries?: AuditEntry[];
  attributions?: Record<string, number>;
}

// ---- Traffic ----
export interface TrafficExchange {
  id: string;
  ts: string;
  host: string;
  method: string;
  url: string;
  status: number;
  content_type: string;
  resp_len: number;
  rewritten?: boolean;
}

export interface TrafficRewriteStats {
  large_responses: number;
  capacity_refusals: number;
  tombstone_drops: number;
  conversions: number;
  sweeps: number;
}

export interface TrafficHARImportError {
  index: number;
  url?: string;
  reason: string;
}

export interface TrafficHARImportResult {
  imported: number;
  skipped: number;
  failed: number;
  truncated?: boolean;
  errors?: TrafficHARImportError[];
}

export interface TrafficHARExportMeta {
  exported: number;
  matched: number;
  truncated: boolean;
  truncatedReason?: string;
}

export interface TrafficResp {
  enabled: boolean;
  proxy?: string;
  count?: number; // global total (unfiltered)
  total?: number; // rows matching the current filter (for pagination)
  page?: number;
  size?: number;
  exchanges?: TrafficExchange[];
  rewrite?: TrafficRewriteStats;
}

// Full raw request/response of one exchange (lazy-loaded on row select).
export interface TrafficDetail {
  // Which exchange these bodies belong to, and when it was captured (Unix
  // seconds). The benchmark's R2 check uses them to prove a finding references a
  // capture from the run window.
  id?: string;
  ts?: number;
  req: string;
  resp: string;
  // WebSocket/SSE exchanges carry their messages separately (trafficStream);
  // stream_kind is "" for an ordinary exchange.
  stream_count?: number;
  stream_kind?: "websocket" | "sse" | "";
}

// One recorded WebSocket message or SSE event. ts is in Unix seconds; seq
// orders. payload is a preview of at most 4 KiB (base64 when encoding is
// "base64"); blob names the full payload when it was stored separately.
export interface TrafficStreamMessage {
  seq: number;
  ts: number;
  direction: "c2s" | "s2c" | "meta" | (string & {});
  kind: number;
  type: "text" | "binary" | "event" | "meta" | (string & {});
  event?: string;
  event_id?: string;
  retry?: number;
  size: number;
  payload: string;
  encoding?: string;
  blob?: string;
  truncated?: boolean;
}

export type TrafficStreamDirection = "" | "c2s" | "s2c";

export interface TrafficStreamPage {
  items: TrafficStreamMessage[];
  // Pagination includes recording-limit rows; the message count does not.
  total: number;
  message_total: number;
}

export interface TrafficReplayHeader {
  name: string;
  value: string;
}

// POST /api/traffic/replay. Host is not sent: the server takes it from url.
// apply_rules defaults to false (bypasses capture rewrite rules).
export interface TrafficReplayRequest {
  method: string;
  url: string;
  headers: TrafficReplayHeader[];
  body: string;
  body_base64: boolean;
  apply_rules?: boolean;
}

export interface TrafficReplayResult {
  status: number;
  headers: TrafficReplayHeader[];
  raw: string;
  duration_ms: number;
  truncated: boolean;
  // false when the host is in passthrough: the response was not recorded.
  recorded: boolean;
}

// One distinct recorded host with its exchange count (target picker).
export interface TrafficHost {
  host: string;
  count: number;
}

// ---- App settings (runtime toggles) ----
export interface Settings {
  traffic_capture: boolean;
  agent_traffic_binding: boolean; // agents auto-bind traffic evidence, off by default; does not affect manual binding
  llm_record: boolean; // LLM recording switch (off by default); when off no LLM calls are recorded
  // Web search. brave_key_set / tavily_key_set / keenable_key_set reflect whether a key is stored
  // (the values are never returned). On PUT, send the corresponding field to set/clear.
  web_search_enabled: boolean;
  web_search_backend: string; // "ddgs" | "brave-free" | "tavily" | "keenable" | "deepseek"
  brave_key_set: boolean;
  tavily_key_set: boolean;
  keenable_key_set: boolean;
  // write-only: only sent on PUT to store/clear the key.
  brave_search_api_key?: string;
  tavily_search_api_key?: string;
  keenable_search_api_key?: string;
  // Dedicated egress proxy (http/https/socks5) for reaching search endpoints; unrelated to the MITM proxy that records traffic. Empty = direct.
  web_search_proxy?: string;
  // Global egress proxy (http/https/socks5, may carry user:pass) that all target traffic goes
  // through. Acts as the MITM upstream when traffic capture is on; injected directly into the agent's bash/WebFetch when capture is off. Empty = direct.
  global_proxy?: string;
  python_interpreter?: string; // python interpreter path for custom script tools (empty = detect at runtime)
  workers?: number; // concurrent worker agent count (default 3); applies to tasks started afterwards
  // Task concurrency cap: max simultaneously "running" tasks. Off = unlimited; on, new tasks beyond the limit queue and start automatically when a slot frees up.
  task_concurrency_enabled?: boolean; // false by default
  task_concurrency_limit?: number; // defaults to 5 when enabled
  // LLM pooling (failover). Off by default; when on, an agent with "no model specified"
  // automatically switches to the next profile when the current one is unavailable (out of balance / dead key / rate limited / service error).
  llm_pool_enabled?: boolean; // false by default
  // Whether agents/tasks bound to a specific profile also fall back to the pool chain on failure. Default false = binding is exclusive.
  llm_pool_bind_fallback?: boolean;
  // Accounting currency for the four per-profile price fields; no FX conversion is performed.
  llm_price_currency?: "CNY" | "USD" | "EUR";
  // Global default per-task run budget; task override 0 inherits these, -1 means unlimited.
  task_budget_tokens?: number;
  task_budget_turns?: number;
  // Background quota/balance check. Channels still need their own on_quota_alert filter enabled.
  llm_quota_alerts_enabled?: boolean;
  // Operation constraint injection scope (both on by default): splice the task's allow/deny constraints into the matching agent's system prompt.
  constraints_inject_planner?: boolean;
  constraints_inject_worker?: boolean;
  // Experimental: noa model-driven context compression (off by default). When on, the
  // platform's four agent kinds (planner/worker/main agent/chat) have context compression
  // taken over by noa, replacing built-in compaction; read once per run, applying to runs started afterwards.
  noa_compaction?: boolean;
  // ---- Vulnerability IM push (channels are a standalone resource, see /api/notify/*; only three global settings live here) ----
  notify_enabled?: boolean; // master push switch, on by default; one-click kill switch for maintenance windows
  notify_public_base_url?: string; // external base URL for vulnerability detail links; empty = messages carry no link
  notify_digest_interval_min?: number; // digest mode period (minutes), default 30
  // Render limits of IM messages; 0 = no truncation. The backend answers 400 outside the bounds.
  notify_summary_max_runes?: number; // summary characters per finding, 0-4000, default 120
  notify_assets_max_shown?: number; // asset names listed per finding, 0-50, default 3
  // Target noise profile; the stored setting wins over SUNCROW_NOISE_PROFILE. Applies to the next request.
  noise_profile?: NoiseProfileName;
}

export type NoiseProfileName = "off" | "quiet" | "balanced" | "aggressive";

// GET /api/settings/noise: the current profile and its per-host counters (current minute, no reset).
export interface NoiseStatus {
  profile: NoiseProfileName;
  hosts: {
    host: string;
    rpm: number;
    peak_rpm: number;
    peak_inflight: number;
    inflight: number;
    duplicates_avoided: number;
  }[];
}

// GET /api/system/geoip: installed country database, update state and coverage.
export interface GeoIPStatus {
  configured: boolean;
  path?: string;
  source: "dbip" | "maxmind";
  edition?: string;
  updated_at?: string;
  size_bytes: number;
  license?: string;
  manifest_ok: boolean;
  env_override: boolean;
  auto_update: boolean;
  license_key_set: boolean;
  last_checked_at?: string;
  last_error?: string;
  update_running: boolean;
  assets_total: number;
  assets_with_ip: number;
  assets_with_country: number;
}

export interface GeoIPUpdateResult {
  source: string;
  edition: string;
  path: string;
  sha256: string;
  size_bytes: number;
  updated: boolean;
  fetched_at: string;
  checked_at: string;
}

// ---- Vulnerability IM push ----

// NotificationFilter is a channel's filter conditions; all fields are optional, absent means no filtering.
// The backend validates none of them: a malformed config counts as "matched" (better to over-push than to miss).
export interface NotificationFilter {
  min_severity?: string; // "" | low | medium | high | critical
  task_ids?: number[]; // empty = no limit; non-empty requires overlap with the vulnerability's task
  asset_ids?: number[]; // empty = no limit; non-empty requires overlap with the vulnerability's anchored assets
  vulnclass_include?: string[]; // empty = accept all; non-empty requires the vulnerability type to match any keyword (case-insensitive substring)
  vulnclass_exclude?: string[]; // matching any keyword excludes (exclusion wins over inclusion)
  on_status_change?: boolean; // whether to also receive vulnerability status change events
  on_quota_alert?: boolean; // whether to also receive LLM quota / balance alerts (realtime channels only)
  on_scan_node_offline?: boolean; // whether to also receive scan node liveness alerts
  on_scan_job_finished?: boolean; // whether to also receive scan job completion alerts
  on_page_change?: boolean; // whether to also receive page content change alerts
  on_asset_source_diff?: boolean; // whether to also receive external asset-source refresh diff alerts
  on_asset_source_refresh_failed?: boolean; // whether to also receive external asset-source refresh failure alerts
}

// NotificationChannel is one channel instance. config fields vary by kind, and
// credential fields are replaced on read with mask values starting with "__masked__" — passing them back as-is means "do not change".
export interface NotificationChannel {
  id: number;
  name: string;
  kind: string;
  enabled: boolean;
  mode: "realtime" | "digest";
  config: Record<string, unknown>;
  filter: NotificationFilter;
  rate_per_min: number;
  created_at: string;
  updated_at: string;
  // secret_keys come from the backend per channel kind; the frontend renders password fields
  // and "leave empty to keep" hints from them, hardcoding no channel knowledge.
  secret_keys: string[];
}

// NotificationKind is the channel kind metadata returned by /api/notify/meta.
export interface NotificationKind {
  kind: string;
  default_rate_per_min: number;
  secret_keys: string[];
}

export interface NotificationMeta {
  kinds: NotificationKind[];
  enabled: boolean;
  public_base_url: string;
  digest_interval_min: string;
  defaults: { digest_interval_min: number };
  stats: {
    channels: number;
    channels_on: number;
    pending: number;
    failed: number;
    sent_today: number;
    backlog_age_ms: number;
  };
}

// NotificationDelivery is one delivery record, for delivery history and retrying failures.
export interface NotificationDelivery {
  id: number;
  finding_id: string;
  event_kind: string; // finding_created | finding_status_changed
  channel_id: number;
  channel_name: string;
  channel_kind: string;
  state: "pending" | "sending" | "sent" | "failed" | "skipped";
  attempts: number;
  last_error: string;
  batch_id?: number;
  created_at: string;
  sent_at?: string;
  next_attempt_at: string;
  title: string;
  severity: string;
  asset_refs?: AssetRefSummary[];
}

// ---- LLM config ----
export interface LLMProfile {
  id: string;
  name: string;
  // Profiles sharing this value are one provider/model with several API keys.
  key_group?: string;
  format: "openai" | "anthropic" | "openai-responses" | "ollama" | "bedrock-gateway";
  base_url?: string;
  proxy?: string;
  model: string;
  api_key_hint?: string;
  rate_per_second: number;
  rate_per_minute: number;
  context_window_k?: number;
  // Thinking switch (thinking.type): ""=not sent (default) | "disabled"=off | "enabled"=on
  thinking_type?: string;
  // Thinking effort: ""=not sent (default) | "low"/"medium"/"high"/"xhigh"/"max"
  reasoning_effort?: string;
  is_default: boolean;
  // Pool order: the larger, the earlier chosen. The active profile is always chain head, regardless of this value.
  priority?: number;
  // true = not a failover target (still usable via explicit agent/task binding).
  pool_exclude?: boolean;
  // true (default) = streaming (SSE) | false = genuinely non-streaming (stream:false, one-shot response).
  streaming?: boolean;
  // Cost ledger: EUR per 1M tokens (0/absent = unset).
  price_input_per_m?: number;
  price_output_per_m?: number;
  price_cache_read_per_m?: number;
  price_cache_write_per_m?: number;
  // Output cap per reply (tokens). 0 = do not send the field; the server default decides.
  // Note the distinction from context_window_k: that is the model's total capacity, used locally only for the compression threshold.
  max_tokens?: number;
  // Which request field name carries the cap; only meaningful for format="openai":
  // ""=max_tokens (default) | "max_completion_tokens" (OpenAI reasoning models only accept it)
  max_tokens_field?: string;
  // Custom session header name: when non-empty every request carries this HTTP header, value = the current session/intent session id.
  // "" = not sent. For gateways that do prompt caching/sticky routing on a session-id header.
  session_header_key?: string;
  // Custom User-Agent: when non-empty, every outbound LLM request overrides its User-Agent header with this value. "" = do not override (keep the default UA).
  user_agent?: string;
  custom_headers_set?: boolean;
  // This profile's retry overrides (connect / empty response / same-provider safety window). Empty / all zeros = follow the global policy.
  retry?: LLMRetryOverride;
}

// ---- LLM retry policy ----
// Two knobs per retry layer. Both use "0 = not configured":
//   attempts    0 = default count | -1 = disable this layer's retries | >0 = retry count
//   interval_ms 0 = default exponential backoff | >0 = use this fixed millisecond interval
export interface LLMRetryRule {
  attempts: number;
  interval_ms: number;
}

// The three layers a single LLM profile can override (all "endpoint-bound" retries).
export interface LLMRetryOverride {
  connect: LLMRetryRule; // connect retries: connection reset/timeout/429/5xx, before the stream starts
  empty: LLMRetryRule; // empty-response retries: completed but with no content (openai format only)
  stream: LLMRetryRule; // same-provider safety-window retries: replay of a dropped stream before output is delivered
}

// Global policy = defaults for the three layers above + two global-only layers:
//   breaker pool breaker (attempts = consecutive transient failures before tripping, interval_ms = fixed cooldown)
//   intent  intent rerun (the whole intent reruns after a worker ends with model_error)
export interface LLMRetryPolicy extends LLMRetryOverride {
  breaker: LLMRetryRule;
  intent: LLMRetryRule;
}

// ---- LLM pooling (failover) ----
// A profile's position and health in the pool chain. state:
//   ok       healthy
//   degraded consecutive failures but below the breaker threshold
//   tripped  breaker open, skipped during the cooldown (cooldown_secs = seconds left)
export interface LLMPoolMember {
  profile_id: string;
  name: string;
  model: string;
  format: string;
  priority: number;
  active: boolean; // whether this is the currently active profile (always chain head)
  excluded: boolean; // pool_exclude: not part of the pool
  state: "ok" | "degraded" | "tripped";
  fails: number;
  trips: number;
  cooldown_secs: number;
  quota_blocked: boolean;
  quota_reason?: string;
  quota_reset_at?: string;
  quota_reset_secs?: number;
  last_error?: string;
  last_at?: string;
}

export interface LLMPoolStatus {
  enabled: boolean;
  bind_fallback: boolean;
  chain: LLMPoolMember[];
}

// ---- LLM provider health / quota ----
// These observations are persisted server-side and refreshed on demand or by
// the page's visible-tab timer. "unsupported" means the provider has no public
// balance API; it is not a connection failure.
export type LLMCheckMode = "both" | "connection" | "agent" | "quota";
export type LLMConnectionStatus = "ok" | "error" | "unchecked";
export type LLMAgentStatus = "ok" | "error" | "unchecked";
export type LLMQuotaStatus = "ok" | "error" | "unsupported" | "unchecked";

export interface LLMConnectionCheck {
  status: LLMConnectionStatus;
  checked_at?: string;
  latency_ms?: number;
  error?: string;
}

export interface LLMAgentCheck {
  status: LLMAgentStatus;
  checked_at?: string;
  latency_ms?: number;
  tool_calls?: number;
  error?: string;
}

export interface LLMBalanceCheck {
  amount: number;
  currency?: string;
  display: string;
}

export interface LLMQuotaWindow {
  name: string;
  used: number;
  resets_at?: string;
  span?: string;
  display?: string;
  amount?: number;
  limit?: number;
  unit?: string;
  unlimited?: boolean;
  text?: boolean;
  aside?: boolean;
}

export interface LLMQuotaCheck {
  status: LLMQuotaStatus;
  checked_at?: string;
  plan?: string;
  balance?: LLMBalanceCheck;
  windows?: LLMQuotaWindow[];
  note?: string;
  see_at?: string;
  error?: string;
}

export interface LLMProviderCheck {
  profile_id: string;
  connection: LLMConnectionCheck;
  agent: LLMAgentCheck;
  quota: LLMQuotaCheck;
}

// ---- Agents ----
export interface Agent {
  id: string;
  key: string; // built-ins are goals/planner/mainagent/worker; custom agents use user-defined keys
  name: string;
  description?: string;
  role: string;
  builtin: boolean;
  enabled: boolean;
  llm_profile_id?: number | null; // bound LLM profile; null/absent = follow task/session/global
  max_turns?: number; // 0 = unlimited
  run_seconds?: number; // worker per-run wall-clock cap (seconds); 0 = unlimited
  web_search?: boolean; // whether web search is enabled (gated by the global system switch)
  interactive_shell?: boolean; // whether the interactive shell is enabled (persistent PTY session tool family)
  // P3 post-trigger handling policy (only meaningful for custom agents)
  trigger_run_mode?: "serial" | "parallel"; // queue serially / each trigger gets its own concurrent session
  trigger_merge_mode?: "by_task" | "all" | "none"; // serial only: merge per task / merge all / no merge
  trigger_max_parallel?: number; // parallel only: per-agent concurrency cap; 0 = unlimited
  // Binding counts (returned only by the list endpoint): visible MCP / visible Skill / bound tools
  mcp_count?: number;
  skill_count?: number;
  tool_count?: number;
}

export interface PromptVar {
  name: string;
  description: string;
  example: string;
  source: "exploration" | "runtime" | "distilled";
}

export interface PromptVersion {
  version: number;
  ts: string;
  note: string;
  template_text: string;
}

export interface AgentDetail {
  agent: Agent;
  prompt: string;
  variables: PromptVar[];
  versions: PromptVersion[];
  visibility: { mcp: number[]; skill: string[] };
  // Bindable LLM profile candidates (for the "default model" dropdown); the current binding is agent.llm_profile_id
  llm_profiles?: { id: number; name: string; model: string; is_default: boolean }[];
  wrapup_prompt?: string; // saved wrap-up prompt (empty = built-in default)
  wrapup_default?: string; // built-in default wrap-up prompt (placeholder / restore default)
  wrapup_max_turns?: number; // saved wrap-up turn count (0 = built-in default)
  wrapup_max_turns_default?: number; // built-in default wrap-up turn count (for the "0 = default N" hint)
  // Task-level timeout wrap-up prompt (worker/planner only; this section shows only when task_timeout_wrapup_supported=true)
  task_timeout_wrapup_supported?: boolean;
  task_timeout_wrapup_prompt?: string;
  task_timeout_wrapup_default?: string;
  task_timeout_wrapup_max_turns?: number;
  task_timeout_wrapup_max_turns_default?: number;
}

// ---- MCP ----
export interface MCPServer {
  id: number;
  name: string;
  transport: "stdio" | "http" | "sse";
  command?: string;
  args: string[];
  env: Record<string, string>;
  url?: string;
  enabled: boolean;
  insecure?: boolean; // http: skip TLS cert verification (self-signed servers)
  timeout_seconds?: number; // http/sse: per-request timeout in seconds (default 120)
  last_connect_at?: string | null; // last connect attempt (ISO time)
  last_connect_ok?: boolean | null; // outcome of the last connect attempt
  last_connect_err?: string | null; // failure reason when last_connect_ok is false
  tools?: string[]; // mcp_tools_cache (names only, for the count)
}

export interface MCPTool {
  name: string;
  description: string;
}

// ---- Skills ----
// Fields align with the agentskills.io open specification.
// description covers both "what the skill does" and "when to use it".
export interface SkillItem {
  name: string; // unique key = directory name
  description?: string; // required per spec; covers what + when to use
  license?: string; // optional: SPDX identifier or free text
  compatibility?: string; // optional: environment requirements
  mcps?: string[]; // MCP server names this skill unlocks on load
  files: string[]; // files in the skill directory
  // Call stats (the skill_usage ledger). A skill never called: calls=0, last_used absent.
  calls: number;
  tasks: number; // number of tasks that loaded it (chat sessions excluded)
  usage_agents: string[]; // agent keys that loaded it
  last_used?: string;
}

// SkillCall is one Skill() invocation (recent-call list for a single skill).
export interface SkillCall {
  ts: string;
  agent_key: string;
  task_id: number; // 0 = non-task context (chat session)
  session_id: string;
  args_len: number;
}

// MissingSkill is a skill that was named but does not exist — the "wanted but missing" gap.
export interface MissingSkill {
  skill: string;
  calls: number;
  agents: string[];
  last_used?: string;
}

// ---- Tools (built-in tool catalog) ----
// key + handler live in Go; only these fields are page-editable. system tools lock
// the key and the parameter *structure* (name/type/required) — the per-param
// description/default and the agent binding are what move.
export interface Tool {
  key: string;
  system: boolean;
  description: string;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  schema: Record<string, any>; // full JSON-Schema (object with properties)
  agents: string[]; // bound agent keys
  enabled: boolean;
  kind?: "builtin" | "shell" | "command" | "script" | "http"; // custom tool kind
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  exec?: Record<string, any>; // custom tool execution spec (kind!=builtin)
  deferred?: boolean; // schema deferred (SearchExtraTools/ExecuteExtraTool)
  calls?: number; // persistent runtime invocation count (older APIs may omit it)
}

// Runtime environment behind the tool catalog: what the panel image ships and
// what a task's Bash (the worker image) can actually call.
export interface ToolEnvironmentBinary {
  name: string;
  layer: string; // recon | web | network | dns | cracking | browser | reverse | runtime
  available: boolean;
  path?: string; // panel only: resolved path
}

export interface ToolEnvironment {
  sandbox_mode: "required" | "off";
  panel: ToolEnvironmentBinary[];
  worker: ToolEnvironmentBinary[];
  worker_image_source: string;
}

// ---- Sandbox management ----
export interface SandboxContainerInfo {
  task_id: string;
  component: string;
  container_id: string;
  name?: string;
  state: string;
  status?: string;
  image?: string;
  created_at?: string;
  runner_id?: string;
  runner_key?: string;
  cpu_percent?: number;
  memory_bytes?: number;
  memory_limit_bytes?: number;
  pids?: number;
  tracked: boolean;
}

export interface TaskNetworkPoolStatus {
  cidr: string;
  subnet_bits: number;
  capacity: number;
  used: number;
}

export interface SandboxRunnerStatus {
  key: string;
  ok: boolean;
  error?: string;
  version?: string;
  runner_id?: string;
  workers: number;
  running: number;
  stopped: number;
  containers: SandboxContainerInfo[];
  task_network_pool?: TaskNetworkPoolStatus;
}

export interface SandboxStatusResponse {
  mode: "required" | "off" | string;
  collected_at: string;
  runners: SandboxRunnerStatus[];
}

export interface SandboxTaskStatusResponse {
  task_id: string;
  task_status?: string;
  mode?: "required" | "off" | string;
  available: boolean;
  containers: SandboxContainerInfo[];
  error?: string;
}

export interface SandboxTaskRecreateResponse {
  ok: boolean;
  task_id: string;
  clear_workspace: boolean;
}

export interface SandboxPruneResult {
  containers: number;
  networks: number;
  errors?: string[];
}

// ---- Stats ----
export interface Stats {
  assets: number;
  engine_mode: EngineMode;
  llm_configured: boolean;
  roe_enabled: boolean;
  findings_confirmed: number;
  active_task?: Partial<Task>;
}

// ---- Intercept Rules ----
export type InterceptAction = "allow" | "deny" | "ask";
export type InterceptMatchTarget = "tool_name" | "tool_input" | "api_docs";
// argv: pattern is a JSON array of tokens, the prefix of a Bash command (program and subcommands; flags are not constrained).
export type InterceptMatchType = "string" | "regex" | "argv";

export interface InterceptRule {
  id: number;
  name: string;
  enabled: boolean;
  priority: number;
  match_target: InterceptMatchTarget;
  match_type: InterceptMatchType;
  pattern: string;
  action: InterceptAction;
  message: string;
  timeout_enabled: boolean;
  timeout_seconds: number;
  timeout_action: "deny" | "allow";
  created_at: string;
  updated_at: string;
}

// ---- Asset Intercept Rules (asset interception: global blocklist) ----
export type AssetInterceptKind =
  | "exact_domain"
  | "exact_ip"
  | "exact_url"
  | "domain_suffix"
  | "fuzzy_domain"
  | "fuzzy_ip"
  | "fuzzy_url"
  | "cidr";

// action is only for task-level rules: block = intercept (forbid testing), allow = permit (allowlist).
export type AssetInterceptAction = "block" | "allow";

// Input row for task-level asset interception/allow rules (used when creating a task and editing task details).
export interface AssetInterceptRuleInput {
  action: AssetInterceptAction;
  kind: AssetInterceptKind;
  pattern: string;
  note: string;
  enabled: boolean;
}

// Task credentials (#3): per-task test accounts. An empty password on a user-declared
// entry means "agent generates": the agent registers that account and records it back.
export type TaskCredentialInput = {
  domain: string;
  username: string;
  password: string;
  note?: string;
};

export type TaskCredential = TaskCredentialInput & {
  id: number;
  task_id: number;
  source: "user" | "agent";
  note: string;
  created_at: string;
  updated_at: string;
};

export interface AssetInterceptRule {
  id: number;
  enabled: boolean;
  action?: AssetInterceptAction; // global rules omit this field (always intercept); task-level rules distinguish block/allow
  kind: AssetInterceptKind;
  pattern: string;
  note: string;
  builtin: boolean;
  created_at: string;
  updated_at: string;
}

export interface InterceptPending {
  decision_source?: "rule" | "model" | "unknown" | "target" | "grant" | "pin" | "exempt" | "";
  // Actor that settled the request, exactly as stored: "" while pending and on
  // rows decided before the column existed (shown as "Legacy").
  decided_by?: "human" | "rule" | "model" | "system" | "";
  id: number;
  rule_id?: number;
  conversation_id?: number;
  task_id?: string;
  agent_name: string;
  tool_name: string;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  tool_input: Record<string, any>;
  status: "pending" | "allowed" | "denied" | "timeout";
  reason: string; // the rule's message or the model's verdict reason (model verdicts carry a [model] prefix)
  decided_at?: string;
  created_at: string;
  // Deterministic risk score, computed by the server when a pending row is read.
  risk?: InterceptRisk;
}

export interface InterceptRisk {
  score: number; // 0..100
  level: "low" | "medium" | "high";
  reasons: string[];
}

export interface InterceptBatchDecideResult {
  decided: number;
  failed: number;
  results: { id: number; ok: boolean; error?: string }[];
}

// JudgeConfig: global config for model fallback approval (the model decides only when no interception rule matches).
export interface JudgeConfig {
  enabled: boolean;
  mode?: "closed" | "freeform"; // closed (default): fixed questions, code decides; freeform: the prompt decides
  profile_id: number; // 0 = follow the active/default profile
  prompt: string; // verdict prompt; on GET the backend backfills the full built-in template when unset
  timeout_seconds: number; // model call timeout
  fail_action: "allow" | "ask" | "deny"; // fallback when the model errors/times out/is unparseable
  ask_timeout_seconds: number; // approval wait timeout after the model says ask and it goes to a human
  ask_timeout_action: "allow" | "deny"; // default action after the approval timeout
}

// JudgeUsage: cumulative token usage of model fallback approval (the judge channel) + daily series for the last N days.
export interface JudgeDayUsage {
  date: string; // YYYY-MM-DD (UTC)
  calls: number;
  input_tokens: number;
  output_tokens: number;
}
export interface JudgeUsage {
  calls: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  daily: JudgeDayUsage[];
}

export interface InterceptApprovalFilter {
  status?: InterceptPending["status"];
  decision_source?: "rule" | "model" | "unknown" | "target" | "grant" | "pin" | "exempt";
  decided_by?: "human" | "rule" | "model" | "system";
}

// InterceptApprovalRow enriches InterceptPending with conversation/task and rule context.
export interface InterceptApprovalRow extends InterceptPending {
  conv_title: string; // "" if no linked conversation
  conv_agent_key: string; // "" if no linked conversation
  rule_name: string; // "" if rule was deleted
}

// ── Asset sync (ScopeSentry data source) ──────────────────────────────────────────────
export interface SSProject {
  id: string; // MongoDB ObjectID — used as filter.project
  name: string;
  logo?: string;
  AssetCount?: number;
  tag?: string;
}

export interface SSTask {
  id: string;
  name: string; // used as filter.task
  status?: number;
  progress?: number;
  creatTime?: string;
  endTime?: string;
}

// ConvTokenSummary — one conversation's token total (+ profile/date) for merging
// chat usage into the dashboard token stats. GET /api/tokens/conversations.
export interface ConvTokenSummary {
  llm_profile_id: number | null;
  created_at: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
}

// ---- Command recording (Bash execution history) ----
export interface CommandRecord {
  id: number;
  exploration_id: number;
  worker: string;
  tool: string;
  command: string; // raw tool input (JSON)
  output: string;
  is_error: boolean;
  created_at: string;
}

// Call stats for one tool (/commands/stats); errors is the failed subset.
export interface ToolStat {
  tool: string;
  total: number;
  errors: number;
}

// ---- LLM recording ----
export interface LLMRecordItem {
  id: number;
  ts: string;
  model: string;
  profile_name: string;
  session_id: string;
  task_id: string;
  worker: string;
  latency_ms: number;
  input_tokens: number;
  output_tokens: number;
  cache_read: number;
  cache_write: number;
  status: string;
  error?: string;
}

export interface LLMRecordDetail extends LLMRecordItem {
  request_body: string;
  response_body: string;
  // Raw HTTP actually exchanged with the provider: the request is the full body sent by
  // buildBody() (incl. tool schemas), the response is raw SSE frames. The
  // request_body/response_body above are the normalized view, dropping tool schemas and tool_use blocks. Empty for old records.
  raw_request?: string;
  raw_response?: string;
}

// One distinct task with its LLM-record count (task picker on the records page).
export interface LLMTask {
  task_id: string;
  count: number;
}

// The exact JSON sent to the review model, retained for all model verdicts.
export interface InterceptReviewInput {
  version: number;
  background?: {
    // worker_summary is retained only for immutable v2/v3 snapshots.
    source: "user_message" | "worker_summary";
    text: string;
    truncated?: boolean;
  };
  // Version 1 snapshots are immutable and remain readable in historical audits.
  task?: {
    task_id: number;
    description: string;
    goal: string;
    constraints: { id: number; kind: string; text: string; origin: string; created_at: number }[];
    truncated?: boolean;
  };
  working_directory?: string;
  worker_intent?: string;
  turn_input?: string;
  background_truncated?: boolean;
  // Legacy v1/v2 snapshots only; v3 never sends execution history.
  history?: {
    tool_use_id: string;
    tool: string;
    arguments_preview: string;
    result: string;
    status: "succeeded" | "failed";
    truncated?: boolean;
  }[];
  history_truncated?: boolean;
  correlation?: "exact" | "ambiguous" | "unavailable";
  tool_name: string;
  arguments: Record<string, unknown>;
}

// Immutable review snapshot plus separately recorded execution outcome.
export interface InterceptAudit {
  model_input?: InterceptReviewInput;
  model_input_digest?: string;
  run_id?: string;
  tool_use_id?: string;
  correlation: "exact" | "ambiguous" | "unavailable";
  input_digest: string;
  user_message: string;
  user_truncated?: boolean;
  context:
    | { kind: string; tool?: string; tool_use_id?: string; text: string; is_error?: boolean; truncated?: boolean }[]
    | null;
  context_truncated?: boolean;
  captured_at: string;
  model_fallback?: boolean;
  initial_action: "allow" | "ask" | "deny";
  initial_reason: string;
  effective_action?: "allow" | "deny";
  decision_reason?: string;
  rule_name?: string;
  config_digest?: string;
  profile_id?: number;
  judge_answers?: { id: string; answer: "yes" | "no" | "unknown"; evidence: string }[];
  execution_status: "not_started" | "not_executed" | "awaiting_result" | "succeeded" | "failed" | "unknown";
  output?: string;
  output_truncated?: boolean;
  execution_ended_at?: string;
  targets?: InterceptTarget[];
}

// One asset target of a target-gate decision: what was asked for, the addresses
// shown to the human, and the pin it relates to.
export interface InterceptTarget {
  host: string;
  port: number;
  kind?: string;
  resolved_ips: string[];
  resolver?: string;
  resolved_at: string;
  pin_id?: number;
  pin_version?: number;
  pinned_ips?: string[];
  reason?: string;
  outcome: string;
  name_only_effective?: boolean;
  exempt_void?: boolean;
  redirect_from?: string;
}
export interface InterceptDetail extends InterceptApprovalRow {
  audit: InterceptAudit | null;
  always_allow_prefix?: string; // pending Bash request: the argv prefix "always allow" would allow
}

export type TrafficEvidenceRole = "baseline" | "proof" | "verification" | "supporting";
export interface TrafficEvidenceRef {
  traffic_id: string;
  role?: TrafficEvidenceRole;
  note?: string;
}
export interface TrafficEvidenceSnapshot {
  id: string;
  source_traffic_id: string;
  captured_at: number;
  url: string;
  method: string;
  status: number;
  content_type: string;
  req_head?: string;
  resp_head?: string;
  req_hash: string;
  resp_hash: string;
  req_len: number;
  resp_len: number;
  rewritten?: boolean;
  rewrite_rule_ids?: number[];
}
export interface FindingTrafficBinding {
  id: string;
  finding_id: string;
  snapshot_id: string;
  role: TrafficEvidenceRole;
  note: string;
  position: number;
  created_at: string;
  snapshot: TrafficEvidenceSnapshot;
}
export interface FindingTraffic {
  finding_id: string;
  version: number;
  report_version: number;
  bindings: FindingTrafficBinding[];
}
export interface EvidenceBodyPreview {
  content: string;
  offset: number;
  total: number;
  next_offset: number;
  truncated: boolean;
  binary: boolean;
}
export interface FindingTrafficDetail {
  binding: FindingTrafficBinding;
  request: EvidenceBodyPreview;
  response: EvidenceBodyPreview;
}

// Original execution selected from an approval, never submitted to the reviewer.
export interface InterceptExecution {
  conversation_id: number | null;
  task_id: string | null;
  session: string;
  seq: number;
  items: Activity[];
}

// ---- capture-proxy constrained Go tampering hooks (P4.2) ----
export type TamperHookPhase = "request" | "response";

export interface TamperHookHeaderMatcher {
  name: string;
  value_regex?: string;
}

export interface TamperHookMatchers {
  methods?: string[];
  host?: string;
  url_regex?: string;
  headers?: TamperHookHeaderMatcher[];
  body_regex?: string;
  status?: string[];
  resp_headers?: TamperHookHeaderMatcher[];
  resp_body_regex?: string;
}

export interface TamperHookLastError {
  class: string;
  at: string;
  count: number;
}

export interface TamperHook {
  id: number;
  name: string;
  enabled: boolean;
  phase: TamperHookPhase;
  priority: number;
  matchers: TamperHookMatchers;
  source: string;
  source_sha256: string;
  version: number;
  note: string;
  created_at: string;
  updated_at: string;
  load_error?: string;
  last_error?: TamperHookLastError | null;
}

export interface TamperHooksListResp {
  hooks: TamperHook[];
  enabled_by_env: boolean;
}

export interface TamperHookVersion {
  id: number;
  hook_id: number;
  version: number;
  name: string;
  phase: TamperHookPhase;
  priority: number;
  matchers: TamperHookMatchers;
  source: string;
  source_sha256: string;
  note: string;
  created_at: string;
}

export interface TamperHookInput {
  name: string;
  enabled?: boolean;
  phase: TamperHookPhase;
  priority: number;
  matchers: TamperHookMatchers;
  source: string;
  note?: string;
}

export interface TamperDryRunIO {
  request: {
    method: string;
    url: string;
    headers: Record<string, string[]>;
    body: string;
  };
  response: {
    status: number;
    headers: Record<string, string[]>;
    body: string;
  };
}

export interface TamperDryRunRequest extends TamperDryRunIO {
  hook_id?: number;
  name?: string;
  phase?: TamperHookPhase;
  matchers?: TamperHookMatchers;
  source?: string;
}

export interface TamperTraceLine {
  Phase: string;
  SourceKind: string;
  RuleID: number;
  HookID: number;
  HookVersion: number;
  RuleSnapshot: string;
  Action: string;
  Field: string;
  Outcome: string;
  Reason: string;
  BeforeHash: string;
  AfterHash: string;
  After: string | null;
}

export interface TamperDryRunResult extends TamperDryRunIO {
  changed: boolean;
  lines: TamperTraceLine[] | null;
}

// ---- Inbound chat bridge (drive Suncrow from a chat app) ----
export interface ChatBridgeIdentity {
  id: string;
  username: string;
  name: string;
}

export interface ChatBridgeStatus {
  // off: disabled or not configured; connecting: checking the token; online: polling; error: see last_error.
  state: "off" | "connecting" | "online" | "error";
  bot?: ChatBridgeIdentity;
  last_error?: string;
  last_error_at?: string;
  last_poll_at?: string;
  last_update_at?: string;
}

export interface ChatBridge {
  kind: string;
  configured: boolean;
  enabled: boolean;
  // Masked: credential fields come back as "__masked__…"; sending them back unchanged keeps the stored value.
  config: Record<string, unknown>;
  allowed_chats: string[];
  allowed_users: string[];
  share_text: boolean;
  secret_keys: string[];
  status: ChatBridgeStatus;
  updated_at?: string;
}

export interface ChatBridgeUserLink {
  chat_user_id: string;
  in_allowlist: boolean;
  user_id?: number;
  username?: string;
  display_name?: string;
  role?: UserRole;
  user_disabled?: boolean;
  can_approve: boolean;
  linked_by?: number;
  created_at?: string;
}

// ---- shared browser (Function → Browser; server/sharedbrowser.go) ----
export interface SharedBrowserTab {
  id: string;
  url: string;
  title: string;
}

export interface SharedBrowserStatus {
  enabled: boolean;
  running: boolean;
  error?: string;
  tabs: SharedBrowserTab[];
  viewed: string;
  // The operator holds control; the agent's browser tools wait.
  operator: boolean;
  // Label of the agent run driving the browser, empty when idle.
  agent: string;
  profile_scope?: string;
  captcha?: { kind: string; url: string; since: string };
  width: number;
  height: number;
}

export type SharedBrowserAction =
  | "take"
  | "release"
  | "select_tab"
  | "goto"
  | "back"
  | "forward"
  | "reload"
  | "new_tab"
  | "close_tab";

export interface SharedBrowserInput {
  kind: "mouse" | "wheel" | "key" | "text";
  type?: string;
  x?: number;
  y?: number;
  button?: "left" | "middle" | "right" | "none";
  clickCount?: number;
  deltaX?: number;
  deltaY?: number;
  modifiers?: number;
  key?: string;
  code?: string;
  text?: string;
  keyCode?: number;
}

// Compact task/session badge data; full approval details are loaded on demand.
export interface InterceptPendingSummary {
  total: number;
  agents: { agent_name: string; count: number }[];
}

// ---- Native scan plane (server/scan*.go, db/scan_*.go) ----
export type ScanJobStatus =
  | "draft"
  | "queued"
  | "running"
  | "paused"
  | "cancelling"
  | "cancelled"
  | "completed"
  | "partial"
  | "failed";

export type ScanWorkItemStatus = "pending" | "leased" | "running" | "succeeded" | "failed" | "expired" | "cancelled";

export type ScanNodePlacement = "local_only" | "local_first" | "auto" | "pinned";
export type ScanTargetSource = "manual" | "asset_library" | "fofa" | "scopesentry" | "ai";
export type ScanNodeKind = "local" | "remote";
export type ScanNodeDesiredState = "active" | "draining" | "maintenance" | "disabled";
export type ScanNodeStatus = "unknown" | "online" | "degraded" | "offline";

export interface ScanJob {
  id: number;
  task_id?: number;
  company_id?: number;
  asset_plane?: "external" | "intranet";
  network_scope_id?: number;
  name: string;
  profile_id?: number;
  profile_name?: string;
  status: ScanJobStatus;
  origin: "manual" | "schedule";
  target_source: ScanTargetSource;
  target_source_ref?: Record<string, unknown>;
  schedule_id?: number;
  scheduled_for?: string;
  scope_snapshot?: Record<string, unknown>;
  node_placement: ScanNodePlacement;
  pinned_node_id?: number;
  allow_remote_overflow: boolean;
  options?: Record<string, unknown>;
  created_by: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  error: string;
}

export interface ScanStep {
  id: number;
  job_id: number;
  stage: string;
  ordinal: number;
  state: "pending" | "ready" | "running" | "done" | "failed" | "skipped";
  depends_on: number[];
  config?: Record<string, unknown>;
  created_at: string;
}

export interface ScanWorkItem {
  id: number;
  job_id: number;
  step_id: number;
  engine: string;
  input_key: string;
  inputs?: Record<string, unknown>;
  params?: Record<string, unknown>;
  state: ScanWorkItemStatus;
  priority: number;
  attempt: number;
  max_attempts: number;
  not_before?: string;
  lease_node_id?: number;
  lease_instance_id: string;
  lease_epoch: number;
  lease_expires_at?: string;
  heartbeat_at?: string;
  result_summary?: Record<string, unknown>;
  error: string;
  created_at: string;
  updated_at: string;
}

export interface ScanObservation {
  id: number;
  run_id: number;
  kind: string;
  asset_key: string;
  observed_at: string;
  data?: Record<string, unknown>;
  record_hash: string;
}

export interface ScanAssetDiffSnapshot {
  kind: string;
  observed_at: string;
  data?: Record<string, unknown>;
}

export interface ScanAssetDiffFieldChange {
  field: string;
  before: string;
  after: string;
}

export interface ScanAssetDiffItem {
  asset_key: string;
  change: "added" | "changed" | "removed";
  changes?: ScanAssetDiffFieldChange[];
  changes_total?: number;
  changes_truncated?: boolean;
  current?: ScanAssetDiffSnapshot;
  base?: ScanAssetDiffSnapshot;
}

export interface ScanJobAssetDiff {
  job_id: number;
  base_job_id: number;
  change?: string;
  field?: string;
  added: number;
  changed: number;
  removed: number;
  total: number;
  matched: number;
  fields: string[];
  limit: number;
  truncated: boolean;
  items: ScanAssetDiffItem[];
}

export interface ScanCandidate {
  id: number;
  job_id: number;
  run_id: number;
  observation_id?: number;
  finding_id?: number;
  engine: string;
  severity: string;
  title: string;
  asset_key: string;
  category?: string;
  state: string;
  data?: Record<string, unknown>;
  fingerprint?: string;
  duplicate_of?: number;
  canonical_job_id?: number;
  created_at: string;
  updated_at: string;
}

export interface TrafficAssetImportResult {
  hosts: number;
  services: number;
  endpoints: number;
  parameters: number;
  skipped: number;
  asset_ids: number[];
}

export interface ScanArtifact {
  id: number;
  job_id: number;
  run_id?: number;
  work_item_id?: number;
  node_id?: number;
  kind: string;
  filename: string;
  content_type: string;
  size_bytes: number;
  sha256: string;
  storage_path?: string;
  created_at: string;
}

export interface AssetSourceConfig {
  source: string;
  exists: boolean;
  enabled: boolean;
  base_url: string;
  configured: boolean;
  cache_enabled: boolean;
  cache_ttl_seconds: number;
  account_count: number;
  email?: string;
  last_info?: FofaAccountInfo;
  last_test_at?: string;
  last_test_ok: boolean;
  last_error: string;
  updated_by?: string;
  updated_at: string;
}

export interface AppStoreRow {
  external_id: string;
  platform: "ios" | "android" | "miniprogram" | "harmony" | string;
  name: string;
  bundle_id: string;
  developer: string;
  category: string;
  description: string;
  icon_url: string;
  store_url: string;
  version: string;
  icp?: string;
}

export interface AppStoreConnector {
  id: number;
  platform: "ios" | "android" | "miniprogram" | "harmony" | string;
  name: string;
  base_url: string;
  enabled: boolean;
  priority: number;
  configured: boolean;
  credential_configured: boolean;
  last_test_at?: string;
  last_test_ok: boolean;
  last_error: string;
  last_info?: Record<string, unknown>;
  created_by?: string;
  created_at: string;
  updated_at: string;
}

export interface ICPLookupRow {
  domain: string;
  icp?: string;
  company?: string;
  status: "found" | "missing" | "error";
  error?: string;
}

export interface FofaAccountInfo {
  email?: string;
  username?: string;
  category?: string;
  fcoin?: number;
  fofa_point?: number;
  remain_free_point?: number;
  remain_api_query?: number;
  remain_api_data?: number;
  vip_level?: number;
  isvip?: boolean;
  is_verified?: boolean;
  expiration?: string;
  message?: string;
}

export interface AssetSourceAccount {
  id: number;
  source: string;
  label: string;
  email?: string;
  enabled: boolean;
  priority: number;
  monthly_query_budget: number;
  monthly_fpoint_budget: number;
  configured: boolean;
  last_used_at?: string;
  last_test_at?: string;
  last_test_ok: boolean;
  last_error: string;
  last_info?: FofaAccountInfo;
  month_queries: number;
  month_fpoints: number;
  created_at: string;
  updated_at: string;
}

export interface AssetSourceQuery {
  id: number;
  source: string;
  company_id?: number;
  name: string;
  query: string;
  fields: string;
  full: boolean;
  page_size: number;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface AssetSourceRun {
  id: number;
  source: string;
  query_id?: number;
  company_id?: number;
  account_id?: number;
  refresh_plan_id?: number;
  query: string;
  qbase64: string;
  fields: string;
  full: boolean;
  page: number;
  size: number;
  status: "running" | "succeeded" | "failed" | "imported" | "partial";
  total: number;
  returned_count: number;
  imported_count: number;
  skipped_count: number;
  consumed_fpoint: number;
  api_query_count: number;
  cached_page_count: number;
  cache_hit: boolean;
  origin: string;
  error: string;
  raw_uri?: string;
  created_by: string;
  started_at: string;
  finished_at?: string;
}

export interface AssetSourceRunItem {
  id: number;
  run_id: number;
  ordinal: number;
  external_id: string;
  host: string;
  domain: string;
  ip: string;
  port?: number;
  protocol: string;
  title: string;
  server: string;
  observed_at?: string;
  raw: Record<string, string>;
  asset_id?: number;
  imported: boolean;
  created_at: string;
}

export interface AssetSourceImportResult {
  run: AssetSourceRun;
  imported: number;
  skipped: number;
  asset_ids: number[];
  targets: string[];
}

export interface AssetSourceRefreshPlan {
  id: number;
  source: string;
  company_id: number;
  query_id?: number;
  name: string;
  query: string;
  fields: string;
  full: boolean;
  page: number;
  pages: number;
  size: number;
  interval_minutes: number;
  auto_import: boolean;
  authorized: boolean;
  authorized_by: string;
  enabled: boolean;
  next_run_at: string;
  last_run_at?: string;
  last_run_id?: number;
  last_status: string;
  last_error: string;
  last_diff_id?: number;
  last_diff_baseline: boolean;
  last_added_count: number;
  last_removed_count: number;
  last_changed_count: number;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface AssetSourceDiffChange {
  field: string;
  before: string;
  after: string;
}

export interface AssetSourceDiffItem {
  key: string;
  external_id?: string;
  host: string;
  domain?: string;
  ip?: string;
  port?: number;
  protocol?: string;
  title?: string;
  server?: string;
  changes?: AssetSourceDiffChange[];
}

export interface AssetSourceRunDiff {
  id: number;
  source: string;
  refresh_plan_id: number;
  company_id: number;
  run_id: number;
  previous_run_id?: number;
  baseline: boolean;
  added_count: number;
  removed_count: number;
  changed_count: number;
  added: AssetSourceDiffItem[];
  removed: AssetSourceDiffItem[];
  changed: AssetSourceDiffItem[];
  created_at: string;
}

export interface ScanProfile {
  id: number;
  name: string;
  version: number;
  description: string;
  definition: Record<string, unknown>;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface WebFingerprintRule {
  id: number;
  name: string;
  field: "title" | "webserver" | "technology" | "url" | "favicon";
  match_type: "contains" | "equals" | "prefix" | "regex";
  pattern: string;
  technology: string;
  enabled: boolean;
  priority: number;
  created_at: string;
  updated_at: string;
}

export interface WebFingerprintExpressionPackage {
  source: string;
  source_url: string;
  license: string;
  package: string;
  package_version: string;
  count: number;
}

export interface WebFingerprintExpressionRule {
  id: number;
  fingerprint_id: string;
  name: string;
  technology: string;
  category: string;
  parent_category: string;
  company: string;
  summary: string;
  source: string;
  source_url: string;
  license: string;
  package: string;
  package_version: string;
}

export interface PageMonitor {
  id: number;
  company_id: number;
  asset_id?: number;
  url: string;
  enabled: boolean;
  interval_minutes: number;
  last_hash: string;
  last_content?: string;
  previous_hash: string;
  previous_content?: string;
  last_checked_at?: string;
  last_changed_at?: string;
  last_error: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface ScanEnginePack {
  id: number;
  engine: string;
  version: string;
  image: string;
  image_digest: string;
  input_schema?: Record<string, unknown>;
  output_schema?: Record<string, unknown>;
  enabled: boolean;
  created_at: string;
}

export interface ScanDiscoveryProvider {
  name: string;
  enabled: boolean;
  configured: boolean;
  providers: { name: string; count: number }[];
  updated_by: string;
  updated_at: string;
}

export type ScanContentKind = "wordlist" | "nuclei_template";

export type BuiltinScanContentKind = ScanContentKind | "web_fingerprint";

export interface BuiltinScanContent {
  id: string;
  kind: BuiltinScanContentKind;
  name: string;
  profile?: "small" | "balanced";
  engines?: string[];
  entries: number;
  version: string;
  source: string;
  source_url?: string;
  license: string;
  sha256?: string;
  path?: string;
  default: boolean;
}

export interface ScanContent {
  id: number;
  kind: ScanContentKind;
  name: string;
  filename: string;
  sha256: string;
  size_bytes: number;
  created_by: string;
  created_at: string;
}

export interface ScanContentPackageResult {
  name: string;
  version: string;
  kind: ScanContentKind;
  created: number;
  skipped: number;
  failed: number;
  items?: ScanContent[];
  errors?: string[];
}

export interface ScanContentSource {
  id: number;
  name: string;
  index_url: string;
  public_key: string;
  allow_http: boolean;
  enabled: boolean;
  entry_count: number;
  imported_count: number;
  failed_count: number;
  last_synced_at?: string;
  last_error?: string;
  created_by?: string;
  created_at: string;
  updated_at: string;
}

export interface ScanContentSourceEntry {
  id: number;
  source_id: number;
  slug: string;
  name: string;
  kind: ScanContentKind;
  version: string;
  package_url: string;
  package_sha256: string;
  size_bytes: number;
  license: string;
  source_url?: string;
  description?: string;
  status: "imported" | "skipped" | "failed";
  content_created: number;
  content_skipped: number;
  content_failed: number;
  error?: string;
  fetched_at: string;
  imported_at?: string;
}

export interface ScanContentSourceSyncSummary {
  source_id: number;
  entries: number;
  imported: number;
  skipped: number;
  failed: number;
  created: number;
}

export interface ScanSchedule {
  id: number;
  name: string;
  profile_id: number;
  company_id?: number;
  scope: Record<string, unknown>;
  asset_plane?: "external" | "intranet";
  network_scope_id?: number;
  node_placement: ScanNodePlacement;
  pinned_node_id?: number;
  allow_remote_overflow: boolean;
  cron_expr: string;
  timezone: string;
  enabled: boolean;
  next_run_at?: string;
  last_run_at?: string;
  grace_seconds: number;
  missed_policy: "skip" | "catch_up_once";
  overlap_policy: "skip" | "queue_one";
  max_runtime_seconds: number;
  created_by: string;
  updated_by: string;
  created_at: string;
  updated_at: string;
  deleted_at?: string;
}

export interface ScanScheduleRun {
  id: number;
  schedule_id: number;
  scheduled_for: string;
  state: "fired" | "manual" | "skipped_overlap" | "skipped_missed" | "blocked_scope" | "failed";
  job_id?: number;
  reason: string;
  created_at: string;
}

// ── risk calendar ────────────────────────────────────────────────────────────

export interface RiskCalendarDay {
  date: string; // YYYY-MM-DD
  intel: number;
  kev: number;
  affected: number;
  findings: number;
}

export interface RiskCalendarAsset {
  id: number;
  name: string;
  company_id: number;
  company_name: string;
}

export interface RiskCalendarEvent {
  cve_id: string;
  kind: "intel" | "kev";
  title: string;
  vendor: string;
  product: string;
  severity: string;
  cvss: number;
  epss: number;
  epss_percentile: number;
  disclosed_at: string;
  kev_added_at: string;
  kev_due_at: string;
  affected_assets: number;
  assets: RiskCalendarAsset[];
}

export interface RiskCalendarFinding {
  id: number;
  name: string;
  vulnclass: string;
  severity: string;
  status: string;
  task_id: number;
  created_at: string;
  assets: RiskCalendarAsset[];
  asset_refs?: {
    ref_id: number;
    plane: string;
    kind: string;
    name: string;
    owner_scope?: string;
  }[];
}

export interface RiskCalendarUpcoming {
  date: string;
  kev: number;
  affected: number;
}

export interface RiskCalendarResponse {
  month: string;
  day: string;
  days: RiskCalendarDay[];
  distribution: Record<string, number>;
  events: RiskCalendarEvent[];
  findings: RiskCalendarFinding[];
  upcoming: RiskCalendarUpcoming[];
  totals: { intel: number; kev: number; affected: number; findings: number };
  sync: { last_sync_at: string; last_error: string };
}

export interface ScanNode {
  id: number;
  name: string;
  kind: ScanNodeKind;
  managed_by: string;
  deletable: boolean;
  desired_state: ScanNodeDesiredState;
  status: ScanNodeStatus;
  instance_id: string;
  priority: number;
  capabilities?: Record<string, unknown>;
  max_concurrency: number;
  labels?: Record<string, unknown>;
  version: string;
  control_plane_url?: string;
  registered_at: string;
  last_heartbeat?: string;
  last_error: string;
  last_error_at?: string;
  disabled_at?: string;
  drained_at?: string;
  deleted_at?: string;
  created_at: string;
  health?: ScanNodeHealth;
  last_command?: ScanNodeCommand;
}

export interface ScanNodeAutoUpgrade {
  enabled: boolean;
  ready: boolean;
  target_version?: string;
  cooldown_seconds: number;
}

export type ScanNodeResourceState = "unknown" | "ok" | "warning" | "critical";

// ScanInstallContext is the server's view of what a remote node can reach and
// which engine image it would run. The UI must not build an install command
// from window.location alone: a browser origin is not necessarily reachable
// from the node (reverse proxy, split DNS, private IP).
export interface ScanInstallContext {
  base_url: string;
  source: "env" | "request";
  secure: boolean;
  private: boolean;
  insecure_override: boolean;
  engine_image: string;
  engine_digest: string;
  engine_pinned: boolean;
  remote_allowed: boolean;
  warnings: string[];
}

export interface ScanNodeHealth {
  expected_version: string;
  version_drift: boolean;
  expected_control_plane_url?: string;
  control_plane_drift: boolean;
  effective_concurrency: number;
  configured_concurrency: number;
  resource_state: ScanNodeResourceState;
  resource_warnings?: string[];
  cpu_cores?: number;
  load_1?: number;
  memory_available_pct?: number;
  disk_free_pct?: number;
  network_up: number;
}

export type ScanNodeCommandStatus = "pending" | "claimed" | "succeeded" | "failed" | "cancelled";

export interface ScanNodeCommand {
  id: number;
  node_id: number;
  kind: "upgrade";
  target_version: string;
  image?: string;
  image_digest?: string;
  status: ScanNodeCommandStatus;
  requested_by: string;
  error: string;
  created_at: string;
  claimed_at?: string;
  finished_at?: string;
}

export interface ScanNodeEvent {
  id: number;
  node_id: number;
  event: string;
  reason: string;
  payload?: Record<string, unknown>;
  created_at: string;
}

export interface ScanRegistrationToken {
  id: number;
  name_hint: string;
  labels?: Record<string, unknown>;
  max_uses: number;
  used_count: number;
  expires_at: string;
  revoked_at?: string;
  created_by?: number;
  created_at: string;
}

// ---- users and authentication ----

export type UserRole = "viewer" | "operator" | "admin";

export interface User {
  id: number;
  username: string;
  display_name: string;
  email?: string | null;
  source: string;
  is_break_glass: boolean;
  role: UserRole;
  must_change_password: boolean;
  password_changed_at?: string;
  created_by?: number;
  disabled_at?: string | null;
  created_at: string;
  updated_at: string;
  last_login_at?: string;
}

export interface UserSession {
  id: string;
  user_id: number;
  created_at: string;
  expires_at: string;
  last_seen_at: string;
  revoked_at?: string;
  user_agent: string;
  client_ip: string;
  current?: boolean;
}

export interface UserIdentity {
  id: number;
  user_id: number;
  provider_id: string;
  subject: string;
  created_at: string;
}

export interface AuthMe {
  user: User;
  permissions: string[];
  session: UserSession;
  must_change_password: boolean;
}

export interface AdminUserSummary extends User {
  active_sessions: number;
}

export interface UserAuditEvent {
  id: number;
  occurred_at: string;
  actor_user_id?: number;
  actor_id: string;
  action: string;
  target: string;
  before?: unknown;
  after?: unknown;
  remote_addr?: string;
}

export interface AuthAuditSummary {
  sign_ins: number;
  failures: number;
  unique_ips: number;
}

// ---- Access Plane (C2 / WebShell) ----

export interface AccessStatus {
  enabled: boolean;
  c2_enabled: boolean;
  task_egress_enabled: boolean;
}

export interface AccessPlaneConfig extends AccessStatus {
  policy_epoch: number;
}

export interface AccessCounts {
  active_sessions: number;
  awaiting_approval: number;
  degraded_c2_servers: number;
  unattributed_sessions: number;
}

export type AccessSessionKind = "webshell" | "c2";
export type AccessNetworkPath = "direct" | "task_egress" | "provider";

export interface PostexSession {
  id: number;
  kind: AccessSessionKind;
  session_kind: string;
  company_id: number;
  company_name?: string;
  asset_id?: number;
  asset_label?: string;
  attribution_status: "unattributed" | "confirmed" | string;
  attribution_method?: "" | "identity_match" | "operator_attested" | string;
  attribution_note?: string;
  attributed_by?: string;
  attributed_by_user_id?: number;
  attribution_revision: number;
  webshell_connection_id?: number;
  c2_provider_id?: number;
  c2_provider_name?: string;
  external_id?: string;
  listener_name?: string;
  origin_task_id?: number;
  status: "active" | "idle" | "stale" | "offline" | "closing" | "closed" | "killed" | string;
  hostname?: string;
  username?: string;
  os?: string;
  arch?: string;
  pid?: number;
  process_name?: string;
  is_admin: boolean;
  internal_ip?: string;
  external_ip?: string;
  target_host?: string;
  target_port?: number;
  target_host_source?: string;
  sleep_seconds: number;
  jitter_percent: number;
  state?: Record<string, unknown>;
  note?: string;
  owner_user_id?: number;
  first_seen_at: string;
  last_seen_at: string;
  missed_sync_count: number;
  closed_at?: string;
  action_count: number;
  pending_action_count: number;
}

export interface PostexAction {
  id: number;
  session_id: number;
  company_id: number;
  asset_id: number;
  asset_label?: string;
  task_id?: number;
  task_name?: string;
  conversation_id?: number;
  action: string;
  provider_task_type?: string;
  risk_tier: "L1" | "L2" | "L3" | "L4" | "L5" | string;
  risk_reason?: string;
  classifier_version?: string;
  source: string;
  actor_id?: string;
  agent_key?: string;
  status: string;
  command?: string;
  cwd_snapshot?: string;
  target_host?: string;
  target_port?: number;
  network_path: AccessNetworkPath | string;
  egress_reservation_id?: string;
  egress_runner_id?: string;
  egress_scope_revision?: number;
  egress_expires_at?: string;
  approval_id?: number;
  approval_expires_at?: string;
  approved_by_snapshot?: string;
  external_task_id?: string;
  exit_code?: number;
  output_preview?: string;
  output_sha256?: string;
  output_bytes: number;
  output_truncated: boolean;
  error?: string;
  policy_epoch: number;
  request?: Record<string, unknown>;
  next_poll_at?: string;
  started_at?: string;
  finished_at?: string;
  unknown_at?: string;
  resolved_at?: string;
  resolved_by?: string;
  resolution_note?: string;
  duration_ms?: number;
  created_at: string;
  updated_at: string;
}

export interface AccessActionPreview {
  risk_tier: string;
  risk_reason: string;
  requires_approval: boolean;
  target_status: string;
  network_path: AccessNetworkPath | string;
}

export interface AccessActionAccepted {
  action_id: number;
  status: string;
  risk_tier: string;
  network_path: AccessNetworkPath | string;
  approval_id?: number;
}

export interface AccessProbeOutcome {
  session: PostexSession;
  probe: {
    target_os?: string;
    hostname?: string;
    username?: string;
    bytes?: number;
    duration_ms?: number;
  };
}

export interface PostexArtifact {
  id: number;
  company_id: number;
  session_id: number;
  action_id?: number;
  kind: "output" | "upload" | "download" | "other" | string;
  filename: string;
  content_type: string;
  size_bytes: number;
  sha256: string;
  expires_at?: string;
  deleted_at?: string;
  created_at: string;
}

export interface PostexActionFinding {
  finding_id: number;
  role: "primary" | "supporting" | "counter" | string;
  note: string;
  position: number;
  created_at: string;
}

export interface AccessEvent {
  id: number;
  occurred_at: string;
  actor_type: string;
  actor_id?: string;
  company_id?: number;
  asset_id?: number;
  postex_session_id?: number;
  postex_action_id?: number;
  approval_id?: number;
  action: string;
  target?: string;
  before?: unknown;
  after?: unknown;
  network_path?: string;
  risk_tier?: string;
}

export interface WebShellConnection {
  id: number;
  company_id: number;
  company_name?: string;
  asset_id?: number;
  asset_label?: string;
  transport: "direct" | "task_egress" | string;
  name: string;
  url: string;
  shell_type: string;
  auth_param: string;
  cmd_param: string;
  secret_set: boolean;
  encoding: string;
  target_os: string;
  cwd: string;
  tls_mode: "verify" | "pinned" | "insecure" | string;
  tls_fingerprint?: string;
  allow_unlisted_port: boolean;
  status: "unknown" | "online" | "offline" | "revoked" | string;
  last_error: string;
  last_probe_at?: string;
  last_used_at?: string;
  revoked_at?: string;
  revoked_by?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface WebShellConnectionInput {
  company_id?: number;
  asset_id?: number | null;
  transport?: string;
  name?: string;
  url?: string;
  shell_type?: string;
  auth_param?: string;
  cmd_param?: string;
  secret?: { password?: string } | Record<string, unknown>;
  encoding?: string;
  target_os?: string;
  cwd?: string;
  tls_mode?: string;
  tls_fingerprint?: string;
  allow_unlisted_port?: boolean;
}

export interface C2Provider {
  id: number;
  name: string;
  kind: string;
  company_id: number;
  company_name?: string;
  endpoint: string;
  credential_set: boolean;
  tls_mode: string;
  tls_fingerprint?: string;
  status: "unknown" | "healthy" | "degraded" | "disabled" | string;
  last_error: string;
  version: string;
  last_checked_at?: string;
  last_synced_at?: string;
  session_count: number;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface C2ProviderInput {
  name: string;
  company_id: number;
  endpoint: string;
  tls_mode: string;
  tls_fingerprint?: string;
  credential?: { cert?: string; key?: string; ca?: string; token?: string };
}

export interface C2Listener {
  id: number;
  provider_id: number;
  provider_name?: string;
  company_id: number;
  company_name?: string;
  external_job_id: string;
  name: string;
  description?: string;
  protocol: string;
  port?: number;
  domains: string[];
  profile_name?: string;
  host?: string;
  label?: string;
  status: "online" | "stale" | "stopped" | string;
  started_by?: string;
  stopped_by?: string;
  stopped_at?: string;
  spec?: Record<string, unknown>;
  first_seen_at: string;
  last_seen_at: string;
  last_synced_at: string;
}

export interface C2ListenerInput {
  protocol: string;
  host?: string;
  label?: string;
  port?: number;
  domain?: string;
  domains?: string[];
  acme?: boolean;
  disable_otp?: boolean;
  long_poll_timeout_ms?: number;
  long_poll_jitter_ms?: number;
  wg_n_port?: number;
  wg_key_port?: number;
}

export interface C2Payload {
  id: number;
  company_id: number;
  company_name?: string;
  provider_id: number;
  provider_name?: string;
  listener_id?: number;
  listener_label?: string;
  name: string;
  implant_build_id: string;
  filename: string;
  format: string;
  os: string;
  arch: string;
  is_beacon: boolean;
  beacon_interval_seconds: number;
  beacon_jitter_percent: number;
  c2_url: string;
  size_bytes: number;
  sha256: string;
  config?: Record<string, unknown>;
  created_by: string;
  created_by_user_id?: number;
  source: "human" | "ai" | string;
  task_id?: number;
  created_at: string;
  updated_at: string;
}

export interface C2PayloadInput {
  listener_id?: number;
  name: string;
  os: string;
  arch: string;
  format?: string;
  is_beacon: boolean;
  beacon_interval_seconds?: number;
  beacon_jitter_percent?: number;
  c2_url?: string;
  wg_n_port?: number;
  wg_key_port?: number;
  wg_peer_tun_ip?: string;
}

export interface C2SyncSummary {
  seen: number;
  inserted: number;
  updated: number;
  reopened: number;
  target_changed: number;
  closed: number;
  killed_hit: number;
  listeners_seen: number;
  listeners_stale: number;
  listener_error?: string;
}
