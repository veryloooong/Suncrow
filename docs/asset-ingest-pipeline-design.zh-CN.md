# 统一资产导入管线设计（外网 / 内网 / 云）

> 状态：评审收敛版设计基线（尚未实现）。
> 日期：2026-12-18。基线：`main` / `46af2296`。
> 关联文档：[`asset-resource-planes-design.zh-CN.md`](asset-resource-planes-design.zh-CN.md)、[`scan-plane-roadmap.zh-CN.md`](scan-plane-roadmap.zh-CN.md)、[`asset-ingest-hooks.zh-CN.md`](asset-ingest-hooks.zh-CN.md)。
>
> 本文定义资产写入与导入的目标架构、领域契约、归一规则、权限边界、幂等/快照语义与分阶段落地计划，不包含运行时代码。文中“建议新增”的表、接口和工具均尚未落地。

## 0. 结论速览

- **现象根因不是内网页面缺显示，而是写入链路没有覆盖内网/云。** AI 当前唯一的资产写入工具是 `insert_assets`，它只写外网 `assets`；读取工具只能读内网/云；扫描结果导入和通用导入接口也没有内网/云入口。
- 目前内网扫描 worker 拥有一条专用写链路 `applyIntranetScanObservationTx`，AD/Entra 连接器、本地身份/NAT/DHCP 各自又有独立写入器。它们证明了内网/云读写链路可行，但没有被 AI 工具、通用导入和 HTTP API 复用。
- 目标架构是增加**唯一的领域写入服务** `AssetIngestService`：所有生产者提交统一的 `IngestBatch`，由服务完成归属校验、网络作用域推导、身份归一、字段优先级裁决、证据写入、任务引用、幂等与事务提交；副作用在提交后通过 outbox 触发。
- 归一不是“查一下同名就合并”：新增 `asset_identifiers` 作为受控身份索引，区分稳定标识、可佐证标识和定位符；新增 `asset_ingest_snapshots` 固定每个完整快照的清单与分块边界，避免客户端少报分块数或乱序提交导致提前 stale。
- **外网保持兼容**：`assets` 六类资产、现有 API、DSL、页面、导出和 `insert_assets` 行为不变；`insert_assets` 逐步变为统一服务上的外网兼容适配器。
- AI 新增批量写入工具 `ingest_asset_observations`，支持 `intranet` 和 `cloud`（也支持 `external`，但外网优先继续使用 `insert_assets`）；`ingest_scan_output` 增加 `asset_plane` 参数，AI 自己执行的扫描输出也能按资源域入库。
- 弱证据不直接创建或覆盖规范资产：无稳定标识、无归属、无网络位置的条目进入 `asset_candidates`；同一对象多来源按字段优先级合并，不覆盖高可信来源，不跨企业、跨网段或仅凭 IP/名称自动合并。
- 所有写入在批次、条目、观察、关系、任务引用五个层面可追溯；不保存明文凭据，不记录原始请求体，不把凭据写入日志或返回给模型。
- 落地顺序：先契约与表（Phase 0），再打通 AI/扫描/HTTP 的内网与云闭环（Phase 1），随后迁移连接器与快照语义（Phase 2），再通过兼容适配器统一外网写入（Phase 3），最后清理旧写入器并加 CI 守卫（Phase 4）。每一步都支持按生产者独立开启影子比对和回退，不做一次性切换。

## 1. 现状与问题诊断

### 1.1 用户现象对应的真实链路

当前写入路径按生产者和资源域被切成了多套实现：

| 生产者 | 当前入口 | 实际写入 | 说明 / 缺口 |
| --- | --- | --- | --- |
| AI / Agent 新资产发现 | `agent/tools_insert.go` 的 `insert_assets` | 外网 `assets`，六类：`root_domain`、`ip`、`subdomain`、`app`、`service`、`endpoint` | 只支持外网；写入后执行拦截规则、补全触发、`task_asset_links`、自动 scope。 |
| AI 解析扫描输出 | `agent/scan_ingest_tool.go` 的 `ingest_scan_output` | 解析为 `assetInputItem` 后调用 `insert_assets` | 无 `plane` 参数；AI 在内网执行 nmap/httpx 等得到的输出仍写入外网。 |
| BBOT 输出导入 | `agent/bbot_ingest_tool.go` | 调用 `insert_assets` | 互联网情报场景，天然偏外网；未接入统一观测语义。 |
| 扫描节点 worker（外网） | `db/scan_results.go` → `applyObservationTx` → `upsertObservationAsset` | 外网 `assets` | 有自己的 `scan_observations` 表与去重哈希。 |
| 扫描节点 worker（内网） | `db/scan_results.go` → `applyIntranetScanObservationTx`（`db/intranet_scan_ingest.go`） | `intranet_hosts`、`intranet_host_addresses`、`intranet_services`、`intranet_apps`、`intranet_endpoints`、`host_directory_bindings`、`task_asset_refs`、`asset_observations` | 当前唯一可用的内网批量写入器；只服务扫描作业，AI 工具和 HTTP 导入不能复用。 |
| 外部扫描结果文件导入 | `db/scan_imports.go` 的 `ImportScanOutput` | `assets`（`upsertObservationAsset`） | 只有 `company_id` / `task_id`，没有 `asset_plane` / `network_scope_id`，不能导入内网。 |
| AD 目录连接器 | `server/asset_plane_sync.go` → `AssetPlaneStore.ApplyADSnapshot` | `ad_forests`、`ad_domains`、`intranet_hosts`、`intranet_identities`、ACL/ADCS/OU/GPO 等 | 连接器快照专用，不在统一观测/幂等/字段优先级模型内。 |
| Entra 连接器 | `server/asset_plane_sync.go` → `AssetPlaneStore.ApplyEntraSnapshot` | `cloud_tenants`、`cloud_identities`、`cloud_applications`、`cloud_devices`、PIM/CA/RBAC/授权/联邦/外部租户/Intune 等 | 连接器快照专用；云资产不能由 AI 工具创建或补充。 |
| 本地身份 / NAT / DHCP | `server/asset_plane_intranet_api.go` → `db/asset_plane_intranet_imports.go` | `intranet_identities`（local）、`intranet_nat_views`、`intranet_host_addresses` | 只有单主机、具名接口；没有通用批量观测接口。 |
| 外网资产源与采集 | `db/asset_sources.go`（FOFA/Hunter/ScopeSentry/AppStore/ICP）、`db/asset_traffic_import.go`、`db/collection_plugins.go`、`db/asset_collection.go`、`enrich/` | 外网 `assets` 与采集扩展表 | 全部走 `AssetStore.Upsert*`；没有统一入口，但外网语义成熟，短期不动。 |
| AI 读取内网/云 | `agent/asset_plane_tools.go` 的 `get_asset_plane_overview`、`search_asset_plane`、`get_asset_plane_item` | 只读 | AI 能看见已有内网/云资产并拿 `ref_id`，但**没有任何写入工具**，只能通过 `report_finding.asset_ref_ids` / `record_fact.asset_ref_ids` 关联已有对象。 |

结论：AI 只能读内网/云，只能写外网，所以“AI 收集的资产只导入外网、内网一直导不进去”是当前工具面和写入层的必然结果，不是扫描节点或资产页筛选的问题。

### 1.2 结构性缺陷

1. **没有统一写入口。** `insert_assets`、`applyIntranetScanObservationTx`、`ApplyADSnapshot`、`ApplyEntraSnapshot`、`ApplyLocalIdentitySnapshot`、`ApplyNATViewSnapshot`、`ApplyDHCPLeaseSnapshot`、`importScanOutput` 各自维护归属、去重、证据、时间和错误语义，修复一个场景无法自动覆盖其他场景。
2. **资源域能力不对称。** 外网有 Agent 写工具、HTTP 批量导入、连接器与资产源；内网只有扫描 worker 和若干专用 API；云只有连接器。AI 无法把已经看到的内网主机/身份/云对象落到资产库。
3. **观测、对象、快照边界混杂。** 扫描 worker 使用 `scan_observations`，内网/云使用 `asset_observations`，外网补全/来源使用 `asset_provenance` / `asset_sources`；三者时间、去重、重试和“最近发现/最近同步/最近确认”语义不统一。
4. **幂等与并发缺少统一约束。** 扫描观测有 `record_hash`，连接器有快照 `StartedAt`，AI 与 HTTP 导入没有批次幂等键；内网主机按名称/IP 先查后写，跨并发调用依赖零散唯一键，未形成可验证的事务级幂等契约。
5. **归属与作用域推导分散。** 外网依赖公司 scope rules 自动归属；内网扫描通过任务/作业推导公司并解析网段；`/api/scan/import` 只有 `company_id`；AI 内网/云工具只有“任务已批准企业”只读约束。没有一处统一回答“这批观测属于谁、落在哪个网络作用域”。
6. **字段覆盖没有统一优先级。** 内网 upsert 多处是“新值非空就覆盖旧值”，AI 弱观测一旦被接入，可能覆盖扫描或连接器的高可信字段；多源冲突也没有统一存储和展示。
7. **侧作用范围不统一。** 外网 `insert_assets` 在写入后同步触发拦截、补全、任务来源、自动 scope 和 webhook outbox；内网扫描在事务中写 `task_asset_refs`；连接器在同步结束后写 `asset_plane_source_runs`。新生产者接入时很容易漏掉某一类副作用。
8. **快照/删除/过期语义只存在于连接器内部。** `Full`、`Complete`、`FullResources`、`markUnseenStale` 只在 AD/Entra 实现里；通用导入无法表达“完整快照才允许标 stale”，部分同步失败可能误伤数据的风险无法从契约层排除。
9. **导入能力不对等导致资产缺口。** 内网资产页只能看到扫描节点和连接器写进去的内容；AI 通过 LDAP/SMB/WinRM/云 API 收集到的主机、身份、应用、云对象无法进入资产库，后续补全、任务上下文、企业总览和报告都缺这一段。

### 1.3 本次解决什么、不解决什么

| 纳入本方案 | 不纳入本方案 |
| --- | --- |
| 统一领域写入服务与请求/结果契约 | 把内网/云字段塞进外网 `assets` 表 |
| 外网、内网、云三资源域的类型矩阵与归一规则 | VPC、ECS、OSS 等云基础设施台账 |
| AI 新写入工具、`ingest_scan_output` 资源域参数 | 自动汇总/改写漏洞发现（finding 仍由 `report_finding` 显式提交） |
| 扫描 worker、扫描文件导入、连接器、本地身份/NAT/DHCP 的统一接入 | 凭据采集、口令喷洒、票据采集与明文凭据存储 |
| 归属/网络作用域推导、字段优先级、候选与冲突 | 全量企业成员 ACL 体系（沿用现有全局角色能力） |
| 批次幂等、事务、并发、完整快照 stale 语义 | 第一版跨资源域自动攻击路径编排 |
| 审计、脱敏、可观测性与分阶段迁移 | 重做外网现有页面、DSL、导出和资产源 |

## 2. 目标架构

### 2.1 设计原则

1. **单写入口。** 所有会改变资产域数据的生产者都调用 `AssetIngestService`；除迁移、重新归属、合并、清理等显式维护操作外，其他包不直接写 `assets`、`intranet_*`、`ad_*`、`cloud_*`、`asset_refs`、`asset_observations`、`asset_relations`。
2. **资源域存储分离不变。** 外网用 `assets`，内网用内网表，云用云表；统一的是导入契约、引用 `ref_id`、观察、关系和编排，不是物理表。
3. **对象身份与观测分离。** 一条原始观察进入系统后，可能：创建对象、更新对象、作为候选暂存、被判定为冲突、或仅关联已有对象；不能在解析器里把“看到一个名字”直接等同于“创建一个资产”。
4. **强标识优先，弱证据不升级。** 稳定标识优先；弱证据只补缺或进入 `candidate`，永远不靠名称/IP 跨边界自动合并，不覆盖高优先级来源。
5. **归属由服务端上下文推导。** 模型/请求体不能任意指定企业、任务、来源或作用域；服务端根据任务批准范围、扫描作业、连接器来源或显式操作员参数校验并锁定归属。
6. **批次可重放、可审计、无明文秘密。** 每次导入有批次记录、幂等键和条目结果；请求体不落原始副本，证据在入库前脱敏并限长。
7. **先提交事务，再触发副作用。** 补全、通知、webhook、索引刷新只消费提交后的事件；事务失败不留下半成品、不触发外部请求。
8. **兼容优先。** 外网现有六类资产、`insert_assets`、DSL、页面、资产源和 webhook 行为在迁移期间保持不变。

### 2.2 分层架构

```text
生产者层
  ├─ AI Worker / Chat / Auto
  │    ├─ insert_assets（外网兼容）
  │    ├─ ingest_asset_observations（统一观测写入，intranet/cloud 必选）
  │    └─ ingest_scan_output（解析后按 plane 入库）
  ├─ 扫描节点 worker（external / intranet）
  ├─ HTTP API：/api/asset-planes/*、/api/scan/import、/api/scan/jobs
  ├─ 连接器调度器：AD / Entra / 本地身份 / NAT / DHCP
  └─ 外网资产源：FOFA / Hunter / ScopeSentry / 流量 / 采集插件 / 补全
                    │
                    ▼
领域契约层（纯逻辑，无 DB 依赖）
  assetplane/
    ├─ ingest_types.go      请求、条目、关系、结果、模式
    ├─ normalize*.go        按 plane/kind 规范化与标识提取
    ├─ identity*.go         强/弱标识、网络位置、租户/域/主机判定
    ├─ priority.go          来源优先级与字段级合并策略
    └─ redact.go            脱敏、截断、敏感键过滤
                    │
                    ▼
唯一写入服务（db 包实现）
  db/asset_ingest.go
    ├─ ResolveContext       归属/网络作用域/任务/来源权限推导
    ├─ OpenBatch            幂等键、批次、模式校验
    ├─ ProcessBatch         归一、身份解析/候选、字段裁决、写对象/引用/观察/关系
    ├─ FinalizeSnapshot     完整快照清单齐备后标记未见 stale
    └─ PostCommit           任务引用、outbox、补全/通知触发
                    │
                    ├─► 外网：assets + asset_refs（触发器适配）
                    ├─► 内网：ad_* / intranet_* / network_scopes / host_directory_bindings
                    └─► 云：cloud_tenants / cloud_identities / cloud_applications / cloud_devices / 结构化表
                    │
                    ▼
统一共享层
  asset_owner_scopes · asset_refs · asset_observations · asset_relations
  asset_identifiers · asset_ingest_snapshots/batches/items
  asset_candidates · asset_field_claims · asset_scope_audit
```

### 2.3 包边界与职责

| 位置 | 职责 | 约束 |
| --- | --- | --- |
| `assetplane/` | 契约类型、按 kind 的字段白名单、规范化、脱敏、来源优先级、错误码；纯 Go，可单测 | 不导入 `db`、`server`、`agent`；不执行 SQL；不保存原始响应 |
| `db/asset_ingest*.go` | 事务实现、身份索引解析、唯一键冲突处理、字段投影、快照结算、批次落库 | 唯一允许直接写资源域表的新代码路径；复用现有底层写入函数 |
| `db/asset_plane_ingest.go`、`db/intranet_scan_ingest.go`、`db/asset_plane_intranet_imports.go` | 现有写入逻辑，先保留，逐步改为调用 `AssetIngestService` 的内部 writer 或沉淀为低层 helper | 不再新增外部调用点；跨包调用只能通过服务 |
| `server/asset_plane*_api.go`、`server/scan_imports_api.go` | 鉴权、HTTP 参数校验、响应脱敏 | 不直接拼 SQL；不私自推导归属 |
| `agent/tools_insert.go`、`agent/asset_plane_tools.go`、`agent/scan_ingest_tool.go` | 工具 schema、上下文注入、结果裁剪 | 只传上下文与领域条目，不传明文秘密、不自行决定归属 |
| `scan/ingest/` | 扫描输出解析为中性结果 | 不绑定数据库表或资源域；由调用方选择 `plane` 和映射器 |

建议增加一条 CI 检查：除 `db/migrations/`、`db/asset_ingest*.go` 以及明确的维护操作外，`db/` 下出现 `INSERT INTO asset_refs`、`INSERT INTO asset_observations`、`INSERT/UPDATE intranet_* / ad_* / cloud_*` 应被静态检查或代码评审拦截。先从新增代码开始执行，不要求一次性清理全部历史代码。

### 2.4 一次导入的生命周期

1. **鉴权与上下文注入。** 服务端确定 actor、source、任务、公司范围、可选网络作用域；模型提供的 `task_id`、`actor`、`source_id` 不被信任。
2. **批次校验。** 校验 `plane`、`mode`、条目上限、负载大小、幂等键；校验 `dry_run`；创建或复用批次记录。
3. **条目规范化。** 按 `(plane, kind)` 规范化 IP/CIDR/域名/URL/对象 ID/端口/租户 ID；拒绝不支持的 kind；脱敏证据并截断。
4. **归属与作用域解析。** 解析真实企业与网络作用域；`intranet` 必须真实企业；`cloud` 新导入也必须真实企业；外部兼容路径保留旧归属语义。
5. **身份匹配。** 先按稳定 ID，再按作用域内强标识/地址位置；无法确定时写候选，命中冲突时写冲突结果，不自动合并。
6. **对象与关系写入。** 在单个事务中写对象、`asset_refs`、`asset_observations`、`asset_field_claims`、关系与批次条目。
7. **任务与发现关联。** 任务上下文内产生的对象写入 `task_asset_refs`；findings 仍由调用方用返回的 `ref_id` 显式绑定。
8. **快照结算。** 完整快照的所有分块成功提交后，才在对应资源类型范围内把未返回对象标为 `stale`；部分失败不结算。
9. **提交后副作用。** 写 outbox/触发补全/刷新任务上下文/发通知；失败不回滚已提交资产，按重试策略处理。
10. **返回结果。** 返回每条目的 `status`、`ref_id`、`candidate_id`、警告和计数；不返回原始证据、凭据或内部错误堆栈。

## 3. 统一导入契约

### 3.1 请求信封 `IngestBatch`

以下为建议契约，实际 Go 类型放在 `assetplane/`：

```go
type IngestBatch struct {
    Plane          string       // external | intranet | cloud
    CompanyID      int64        // 由服务端校验/推导；内网/云必填，外网兼容旧语义
    NetworkScopeID int64        // 仅 intranet；可选，由服务端解析
    Mode           string       // observation | delta | full_snapshot
    Snapshot       *SnapshotRef // 仅 full_snapshot 使用
    IdempotencyKey string       // 同一来源内稳定；重放返回原结果
    OnError        string       // continue（默认 observation/agent）| abort（默认 snapshot/delta）
    DryRun         bool
    Items          []IngestItem
    Relations      []IngestRelation // 可引用本批 ClientID 与已有 TargetRefID
}

type SnapshotRef struct {
    Key        string   // 同一来源内稳定快照 ID
    ChunkIndex int      // 0..ChunkCount-1
    ChunkCount int      // 首块固定，后续分块必须与清单一致
    StaleKinds []string // 首块固定；允许本次快照结算的 kind，空=不结算
    Final      bool     // 最后一块为 true；全部块齐备后才允许结算 stale
}

type IngestItem struct {
    ClientID    string         // 批次内临时 ID，仅用于本批关系引用
    Kind        string         // 见 §5 类型矩阵
    TargetRefID int64          // 可选：只对已有对象追加观察/关系，禁止据此跨企业
    Identifiers map[string]any // 强标识与定位信息；按 kind 白名单校验
    Fields      map[string]any // 规范化后的业务字段；按 kind 白名单校验
    Evidence    map[string]any // 短证据摘要；入库前脱敏与截断
    Confidence  *float64       // 0..1；服务端按来源上限封顶
    ObservedAt  *time.Time     // 客户端观测时间；未来时间在容差外拒绝
}

type IngestRelation struct {
    FromClientID string
    ToClientID   string
    ToRefID      int64
    Kind         string // 如 contains_host / exposes_service / member_of / synced_from
    Direction    string // directed | undirected；默认 directed
    State        string // observed | inferred | candidate
    Confidence   *float64
    Evidence     map[string]any
}
```

约束：

- `Source` 与 `Actor` 不在模型可写的请求体里，而由调用上下文构造：`source_kind`、`source_id`、`actor_kind`、`actor_id`、`task_id`、`job_id`、`run_id`、`import_id`、`request_id`。HTTP 操作员请求从认证主体记录 actor，不能伪造任务归属。
- `owner_scope_id` 不在条目中出现；内网/云必须解析为 `company:<id>`；`unassigned` 不接收内网/云新写入。
- 一个批次只属于一个资源域。跨资源域导入由客户端或上层适配器拆成多个批次；不得在一个事务里静默改变 `plane`。
- `TargetRefID` 必须属于同一 `owner_scope`、同一 `plane`；跨企业或跨资源域的 `ref_id` 一律 `rejected`，不泄露目标是否存在。
- `Fields` 与 `Identifiers` 使用 `assetplane` 注册的按 kind schema，不是任意 JSON 透传；未知键、过长值、错误类型拒绝或归入有限 `warnings`。敏感键不是“脱敏后存进 extra”，而是在入口直接拒绝。
- `ClientID` 只在本批解析期间存在，不写进持久化身份键或 item hash；同一批内重复 `ClientID` 拒绝。
- 关系统一放在批次级 `Relations`，端点二选一引用本批 `ClientID` 或已有 `ref_id`；跨批次/跨企业/跨资源域端点一律拒绝，避免条目内重复表达同一关系。
- `full_snapshot` 必带 `Snapshot`；首块以 `(owner_scope, plane, source_kind, source_id, snapshot_key)` 固定 `ChunkCount`、`StaleKinds`、快照开始时间和负载清单摘要，后续分块不一致返回 `409`。

### 3.2 三种模式语义

| 模式 | 使用方 | 缺失对象处理 | 是否允许标 stale | 典型场景 |
| --- | --- | --- | --- | --- |
| `observation` | AI 工具、临时导入、单条补充 | 只处理出现的条目；不推断其他对象不存在 | 否 | AI 发现一台内网主机、补充一个云应用 |
| `delta` | 增量连接器、增量扫描 | 只 upsert 本次返回的对象和显式 `deleted` 条目 | 否，除非条目显式删除 | Entra delta 游标、AD 增量同步 |
| `full_snapshot` | AD/Entra 全量同步、全量主机清单导入 | 整个快照清单齐全并调用 `FinalizeSnapshot` 后，仅对 `StaleKinds` 标 `stale` | 是 | Entra 全量、AD 完整快照、外部资产全量同步 |

补充规则：

- `full_snapshot` 单块时仍使用显式清单；`ChunkCount=1` 且 `Final=true` 可在同一请求提交后立即结算，但服务必须确认清单已齐备；`Final=false` 或未传 final 时不能因为“当前只收到一块”就假设快照完整。
- `full_snapshot` 必须使用 `on_error=abort`；`continue` 请求直接拒绝，避免带着被拒绝条目进入“清单完整”的歧义状态。失败分块修正后可复用同一幂等键/分块序号重试。
- 多块快照先写入各自批次，全部成功后调用 `FinalizeSnapshot`。服务只按 `snapshot_id` 固定清单判断，不接受后续分块把 `ChunkCount` 改小或改 `StaleKinds`。
- 分块失败或显式 `AbortSnapshot` 时不执行 stale 结算。已经成功提交的分块观测仍然保留，作为待下一份完整快照修正的观测；**已存在对象不会因失败快照被删除或标 stale**。若未来要求跨块“要么全入要么全不入”，需另建 staging 表，本期不把跨块事务伪装成原子。
- 只有所有分块均为 `completed`、无 `rejected`、且清单完整匹配时，finalize 才把本来源在 `started_at` 之前存在、本快照未见的对象标 `stale`；`stale` 只影响状态，不删除对象、证据或关系。
- `observation` 与 `delta` 永不隐式标 stale；显式 `deleted` 条目必须带来源、时间与可解释 evidence，并记审计。AI 工具不允许提交 `deleted`。
- 外部兼容路径（如 `insert_assets`）以 `observation` 接入，不改变其“只增不删”的既有行为。

### 3.3 结果契约 `IngestResult`

```go
type IngestResult struct {
    BatchID int64
    Plane   string
    Counts  map[string]int // created/updated/unchanged/linked/candidate/conflict/stale/deleted/rejected
    Items   []IngestItemResult
}

type IngestItemResult struct {
    Index       int
    ClientID    string
    Kind        string
    Status      string // created|updated|unchanged|linked|candidate|conflict|stale|deleted|rejected
    RefID       int64  // 成功创建/命中时返回稳定引用
    CandidateID int64  // 进入候选时返回
    Warnings    []string // 如 "network_scope_created_provisional"、"conflict:hostname"
}
```

状态语义：

- `created`：新建规范对象并建立 `asset_refs`。
- `updated`：命中已有对象，至少一个字段/证据/关系发生变化。
- `unchanged`：命中已有对象但无字段/证据变化（重复调用常见）。
- `linked`：仅对已有对象追加观察、关系或任务引用，没有创建新对象。
- `candidate`：证据不足或无法定位，写入 `asset_candidates`；不创建规范对象。
- `conflict`：命中不确定/冲突，未覆盖现有对象；写入冲突候选并返回原因。
- `stale` / `deleted`：只在快照结算或显式删除时出现。
- `rejected`：参数不合法、越权、拦截规则拒绝、不支持的 kind 或字段校验失败。

整个调用的 HTTP 状态与 `on_error`：

- `abort` 模式下，任何条目的校验/写入失败都回滚整个批次（尚未写入任何对象），返回错误或 422。
- `continue` 模式下，逐条校验；可写的写入，不可写的以 `rejected` 返回；若数据库出现非预期错误（唯一键竞争、序列化失败重试耗尽等），整个事务回滚并返回 5xx/重试提示。
- 批次级错误（幂等键复用但负载不同、`plane` 不支持、批量超限、无权限）不创建条目，直接拒绝。
- `dry_run=true` 在只读事务中完成规范化、归属/作用域校验、身份匹配与字段裁决，返回“若执行会得到”的状态；不写批次、不创建/更新对象、不消耗幂等键、不触发副作用。新建对象时 `ref_id=0`，命中已有对象时可返回现有 `ref_id`。

### 3.4 默认上限与限流

| 项 | 默认建议 | 说明 |
| --- | --- | --- |
| AI 工具单次条目数 | 200 | 超过时提示模型分批调用；单条证据 ≤ 16 KiB |
| HTTP 导入单批条目数 | 2000 | 超过时使用 `full_snapshot` 分块或拆分批次；请求体 ≤ 8 MiB |
| 单事务建议条目数 | 500 | 服务端按此大小自动分块或要求调用方分块；避免长事务锁表 |
| 证据字符串长度 | 单值 ≤ 2 KiB，总计 ≤ 16 KiB | 超长截断并记录 `truncated` 警告，不保留原始响应 |
| 关系数 | 每条目 ≤ 32，单批 ≤ 2000 | 防止关系爆炸 |
| 并发写同一对象 | 唯一键 + 事务内 advisory lock | 冲突时重试一次，仍失败返回 `conflict`/409 |
| 未来时间 | `observed_at` 超过当前时间 5 分钟拒绝或钳制 | 防止时间乱序破坏 `first_seen`/`last_seen` |
| 快照未完成 TTL | 默认 24 小时，按来源可配置 | 超时标 `expired`，不结算 stale |

## 4. 数据模型与增量设计

### 4.1 继续复用的现有表

| 表 | 现有作用 | 在本方案中的定位 |
| --- | --- | --- |
| `asset_owner_scopes` | `company:<id>` / `unassigned` 归属范围 | 不变；服务解析并锁定 owner_scope_id |
| `asset_refs` | 跨资源域稳定 `ref_id` | 不变；所有新对象创建时同步建引用；外网仍由触发器维护 |
| `asset_observations` | `(asset_ref_id, source_kind, source_id, method)` 的唯一观测汇总 | 不变；作为**按来源汇总**的证据表，不承担逐条历史 |
| `asset_relations` | 跨资源域/对象关系 | 不变；关系写入仍走 `observed/inferred/candidate` 语义 |
| `asset_scope_audit` | 重归属、合并、清理审计 | 继续用于归属变化与人工合并；批次导入审计由新表承担 |
| `network_scopes` | 企业内网络作用域 | 不变；统一由服务解析/创建临时作用域，生产者不直接写 |
| `finding_asset_refs` / `task_asset_refs` | 发现/任务到跨资源域对象的关联 | 不变；服务写任务引用，发现仍由工具显式提交 |
| `asset_plane_sources` / `asset_plane_capabilities` / `asset_plane_source_runs` | 连接器配置、能力状态与同步运行 | 继续用于连接器；`asset_ingest_batches` 补充通用导入记录 |
| `asset_source_priority()` / `asset_collection_source_priority()`（`0126`） | 外网来源优先级函数 | 外网继续使用；内网/云使用领域层优先级策略 |

### 4.2 建议新增表（建议迁移 `0130_asset_ingest_pipeline.sql`）

> 目标：用最小新增表解决批次幂等、逐条审计、候选生命周期与字段冲突，不改动已有资产表的主键和现有查询。
> 以下按领域逻辑分组，不表示实际 DDL 顺序；实现时先创建被引用的 `asset_candidates` 与 `asset_ingest_snapshots`，再为 `asset_ingest_items` 添加外键。

#### 4.2.1 `asset_ingest_snapshots`

固定完整快照的清单，避免分块乱序、少报块数或并发快照提前结算 stale：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL PK` | 快照 ID；后续批次引用 |
| `owner_scope_id` | `BIGINT NOT NULL` | 归属范围；内网/云必须是真实企业 |
| `plane` / `source_kind` / `source_id` | `TEXT NOT NULL` | 资源域与来源；同一 key 在不同来源互不冲突 |
| `snapshot_key` | `TEXT NOT NULL` | 生产者的稳定快照标识，如 `ad:<source>:<started_at>` |
| `started_at` | `TIMESTAMPTZ NOT NULL` | 生产者的快照截止时间；stale 只比较此时间之前的对象 |
| `chunk_count` | `INTEGER NOT NULL CHECK (chunk_count > 0)` | 首块固定，后续分块不得更改 |
| `stale_kinds` | `TEXT[] NOT NULL DEFAULT '{}'` | 首块固定，仅供本快照声明的 kind 结算 |
| `manifest_hash` | `TEXT NOT NULL` | 规范化的清单摘要（不含原始数据） |
| `status` | `TEXT NOT NULL` | `open / completed / aborted / expired / superseded` |
| `accepted_chunks` | `INTEGER NOT NULL DEFAULT 0` | 已成功完成的分块数，仅用于运维与 finalize 校验 |
| `summary` | `JSONB NOT NULL DEFAULT '{}'` | finalize 后的计数与警告码 |
| `created_at` / `completed_at` | `TIMESTAMPTZ` | 生命周期 |

约束：

- 唯一键：`(owner_scope_id, plane, source_kind, source_id, snapshot_key)`。
- 首块插入时固定 `started_at / chunk_count / stale_kinds / manifest_hash`；后续块携带不同值返回 `409 snapshot_manifest_mismatch`。
- `Snapshot.Final=true` 只允许出现在 `chunk_index = chunk_count - 1` 的最后一块；其他块声明 final 直接拒绝。
- 快照超过 TTL 未完成标 `expired`；同一来源完成更快照后旧快照标 `superseded`。
- `aborted/expired/superseded` 快照永不结算 stale，但已经提交的分块观测保留，由下一份完整快照校正。

#### 4.2.2 `asset_ingest_batches`

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL PK` | 批次 ID |
| `owner_scope_id` | `BIGINT NOT NULL` | 归属范围；内网/云必须是 `company` |
| `plane` | `TEXT` | `external / intranet / cloud` |
| `source_kind` / `source_id` | `TEXT` | 如 `agent` / `internal_scan` / `ad_directory` |
| `actor_kind` / `actor_id` | `TEXT` | `operator / agent / scan_worker / connector / api` |
| `task_id` / `job_id` / `run_id` | `BIGINT NULL` | 可追溯的任务、扫描作业、运行 |
| `snapshot_id` / `chunk_index` | `BIGINT NULL` / `INTEGER NULL` | 仅 `full_snapshot` 分块使用 |
| `mode` | `TEXT` | `observation / delta / full_snapshot` |
| `idempotency_key` | `TEXT` | 来源侧稳定幂等键 |
| `payload_sha256` | `TEXT` | 规范化后请求摘要；不存原文 |
| `on_error` / `item_count` | `TEXT` / `INTEGER` | 批次策略与条目数 |
| `status` | `TEXT` | `processing / completed / partial / failed` |
| `summary` / `result` | `JSONB` | `summary` 为计数与有限错误码；`result` 保存脱敏后的 `IngestResult` 供幂等重放 |
| `error` | `TEXT` | 脱敏后的错误摘要 |
| `started_at` / `committed_at` / `finished_at` | `TIMESTAMPTZ` | 审计与观测 |

索引与约束：

- 唯一索引：`(owner_scope_id, plane, source_kind, source_id, idempotency_key) WHERE idempotency_key <> ''`，用于批次重放直接返回原结果。
- 唯一索引：`(snapshot_id, chunk_index) WHERE snapshot_id IS NOT NULL`，防止同一快照重复分块。
- 索引：`(owner_scope_id, plane, started_at DESC)`，供运维查询最近导入。

#### 4.2.3 `asset_ingest_items`

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL PK` | 条目记录 ID |
| `batch_id` | `BIGINT NOT NULL FK` | 所属批次 |
| `ordinal` | `INTEGER NOT NULL` | 请求内序号，与结果 `items[].index` 对应 |
| `item_hash` | `TEXT NOT NULL` | 幂等载荷摘要（规范化 + 脱敏后的条目内容） |
| `plane` / `kind` | `TEXT NOT NULL` | 资源域与类型 |
| `outcome` | `TEXT NOT NULL` | 同 `IngestItemResult.Status` |
| `asset_ref_id` | `BIGINT NULL FK asset_refs` | 成功创建/命中时 |
| `candidate_id` | `BIGINT NULL FK asset_candidates` | 进入候选时 |
| `warnings` | `JSONB` | 有限警告码，不含原文 |
| `created_at` | `TIMESTAMPTZ` | |

约束：

- 唯一：`(batch_id, ordinal)`；`item_hash` 建普通索引，不强行唯一。同一批重复出现相同条目时仍逐 ordinal 返回结果，但对象/证据写入必须幂等。
- 保留逐条结果以便重放、排障和“为什么这条没入库”的解释。
- **禁止**在 `asset_ingest_items` 保存原始请求体、原始响应体、凭据或完整证据；只保存规范化摘要、结果与警告码。

#### 4.2.4 `asset_identifiers`

统一身份解析与历史别名，解决“按列先查再写”“改名后重复”“定位符升级为稳定 ID”的问题：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL PK` | 标识记录 ID |
| `owner_scope_id` / `asset_ref_id` | `BIGINT NOT NULL` | 必须同归属范围；关联 `asset_refs` |
| `plane` / `kind` | `TEXT NOT NULL` | 该标识属于哪个资源域与对象类型 |
| `namespace` | `TEXT NOT NULL` | `ad_object_guid / ad_sid / hostname / fqdn / mac / ip / tenant_id / object_id / app_id / device_id / url_origin / url_endpoint` 等 |
| `scope_key` | `TEXT NOT NULL DEFAULT ''` | 命名空间作用域，如 `net:<id>`、`tenant:<ref_id>`；防止跨网段/租户误配 |
| `value_key` | `TEXT NOT NULL` | 规范化后的索引值或哈希；不存明文凭据 |
| `strength` | `TEXT NOT NULL` | `stable / corroborated / locator` |
| `source_kind` / `source_id` | `TEXT NOT NULL` | 最近写入/确认该标识的来源 |
| `confidence` | `DOUBLE PRECISION` | 0..1 |
| `valid_from` / `valid_to` | `TIMESTAMPTZ` | 定位符可失效；IP/MAC 租约有时间窗 |
| `first_seen` / `last_seen` | `TIMESTAMPTZ` | 观测时间 |
| `status` | `TEXT NOT NULL` | `active / superseded / conflict / retired` |

约束与解析规则：

- 稳定标识唯一索引：`(owner_scope_id, plane, kind, namespace, scope_key, value_key) WHERE strength='stable' AND status='active'`；冲突时不得自动改绑，返回 `conflict` 和候选。
- `corroborated` 与 `locator` 允许同一查找键对应多条历史记录；匹配必须同时满足 §5 的组合条件与时间窗。至少建立 `(owner_scope_id, plane, namespace, scope_key, value_key) WHERE status='active'` 与 `(asset_ref_id)` 查询索引。
- `host_key / ref_key` 是对象创建时的不可变规范键，不因改名或新增强标识被改写；所有别名、旧名与跨来源 ID 都走 `asset_identifiers`。合并时保留胜者对象与规范键，败者标识改绑并写审计。
- 内网 IP 的 `scope_key` 必须包含网络作用域；云对象必须包含租户作用域；外网不启用该新表，继续使用现有 `assets` 唯一键。
- 企业重新归属必须在一个事务里同步更新 `asset_refs`、对象表、`asset_identifiers`、`asset_field_claims` 和任务/发现引用；先按 §5.6 做目标企业冲突检查，跨企业标识不得合并。

#### 4.2.5 `asset_candidates`

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGSERIAL PK` | 候选 ID |
| `owner_scope_id` | `BIGINT NOT NULL` | 归属范围 |
| `plane` / `kind` | `TEXT NOT NULL` | 资源域与类型 |
| `candidate_key` | `TEXT NOT NULL` | 规范化后的候选键（不含强企业隔离前缀，由唯一约束合并 scope） |
| `payload` | `JSONB` | 脱敏、限长后的候选字段与标识 |
| `evidence` | `JSONB` | 脱敏证据摘要 |
| `confidence` | `DOUBLE PRECISION` | 有效置信度 |
| `source_kind` / `source_id` | `TEXT` | 首个/最近来源 |
| `state` | `TEXT` | `pending / promoted / merged / rejected / superseded` |
| `resolved_ref_id` | `BIGINT NULL` | 升级/合并后的规范对象引用 |
| `created_at` / `updated_at` | `TIMESTAMPTZ` | |

唯一约束：`(owner_scope_id, plane, kind, candidate_key, source_kind, source_id)`。同一候选被多个来源观察时保留多条来源记录；候选只作为“待确认/无法定位”的显式状态，不参与资产计数和资产表格主查询。直接 `promote` 必须提供满足 §5.1 的最低证据并写审计；AI 无权自动 promote。

#### 4.2.6 `asset_field_claims`

用于解决多来源覆盖冲突，避免“最后写入者获胜”：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `owner_scope_id` | `BIGINT NOT NULL` | |
| `asset_ref_id` | `BIGINT NOT NULL FK asset_refs` | |
| `field_key` | `TEXT NOT NULL` | 规范化字段名，如 `fqdn`、`join_state`、`roles`、`object_guid` |
| `source_kind` / `source_id` | `TEXT NOT NULL` | 来源 |
| `method` | `TEXT` | 最近一次写入方法 |
| `priority` | `SMALLINT NOT NULL` | 来源优先级（0-100） |
| `field_policy` | `TEXT NOT NULL` | `scalar / set_union / snapshot_set / immutable`，决定合并方式 |
| `confidence` | `DOUBLE PRECISION` | |
| `value` | `JSONB` | 该来源对该字段的声明值 |
| `observed_at` / `updated_at` | `TIMESTAMPTZ` | |

主键：`(asset_ref_id, field_key, source_kind, source_id)`。索引：`(owner_scope_id, asset_ref_id)`、`(asset_ref_id, field_key)`。

只有需要优先级裁决的**标量/集合字段**进入该表；标签、技术栈等天然累加的字段可直接按合并规则写入对象 `extra`/数组，不强制逐项 claim。字段投影规则见 §5.7。

某个生产者的写入一旦切到统一服务，就不能在同一个字段上继续绕过 claim 直接覆盖规范列；切换按“生产者 + 对象类型”整组进行，不做同字段双写。迁移前已存在的规范值按 §13.2 的回填规则建立基线 claim。

#### 4.2.7 （Phase 2，可选）`asset_ingest_effects`

若 Phase 1 发现进程内补全/通知在崩溃后需要可靠补偿，再增加持久化效果表，字段类似：

`id, batch_id, asset_ref_id, effect_kind, payload, state(pending/sending/done/failed), attempts, available_at, last_error, created_at`。

由现有单例后台角色消费，重试与 `asset_ingest_deliveries` 保持一致。外网 `asset_ingest_hooks` 的现有 outbox 与契约不变，避免破坏已文档化的外部 webhook 行为。若某个副作用不要求崩溃后必达，必须明确标为 best-effort，不能暗示与 outbox 同级可靠。

### 4.3 对现有表的约束/索引建议

- `asset_refs` 可增加 `identity_level TEXT NOT NULL DEFAULT 'corroborated'`（`stable / corroborated / locator`），用于筛选“仅定位”的内网主机和后续升级；不放入候选状态。若暂不增加列，则暂存在 `extra.identity_level`，但推荐显式列与索引。
- `asset_observations` 保持现有唯一约束`(asset_ref_id, source_kind, source_id, method)`不变；它表示同一来源/方法的证据汇总。逐条历史由 `asset_ingest_items` 承担，避免破坏现有查询。
- `asset_relations` 的关系写入统一经服务，继续使用 `state=observed/inferred/candidate`；禁止把跨资源域关系写进外网 `asset_relationships`。
- 外网 `0124` 的内网企业触发器继续生效；`cloud_*` 表在只读预检确认无 `unassigned` 存量后，增加与内网同形的数据库触发器，排除 `unassigned` 新写入（见 §6.3）。
- 为 `asset_scope_audit` 补充索引仅当合并/重归属 API 上线后按查询需求添加；本方案不改其列。

## 5. 三资源域归一与冲突规则

### 5.1 标识符强度分级

| 等级 | 含义 | 示例 | 行为 |
| --- | --- | --- | --- |
| **stable** | 全局/租户/目录内稳定 ID | AD `objectGUID`/SID、Entra `tenant_id + object_id`、设备 ID、租户 ID | 可直接命中/创建规范对象；跨来源同 ID 合并 |
| **corroborated** | 作用域内可复现的组合标识 | 企业 + 网络作用域 + FQDN + MAC、AD 域 SID + FQDN、租户 + App ID | 可命中/创建，但需保留冲突检查；不得跨企业复用 |
| **locator** | 仅说明位置或访问入口 | 企业 + 网络作用域 + IP、规范化 URL、主机 + 端口 + transport | 可作为临时定位/创建“仅定位”对象；后续强证据到来时合并或升级，不得仅凭 IP 跨作用域合并 |
| **candidate** | 不足以定位规范对象 | 仅主机名、仅显示名、仅私有 IP 无作用域、仅应用标题、无租户的 UPN | 只写 `asset_candidates`，不创建规范资产 |

所有等级都通过 §4.2.4 的 `asset_identifiers` 落索引；等级不是对象永久属性，而是**每条标识**的属性。一个主机可以同时拥有 `locator` 的 IP、`corroborated` 的 FQDN 和 `stable` 的 AD GUID，后续强标识到来时只升级/补充标识，不改写已创建对象的稳定规范键。

### 5.2 外网兼容适配规则

- 类型保持六类：`root_domain`、`ip`、`subdomain`、`app`、`service`、`endpoint`。
- 外网仍写 `assets`，`asset_refs` 继续由现有触发器同步（`0109`、`0112`）；统一服务在写入后读取对应 `asset_refs.id` 供任务关系/返回使用。
- `insert_assets` 入参、返回、公司自动归属、拦截规则、`SetTaskAssetSource`、`AddAutoScope`、补全触发与 webhook outbox 语义全部保持。
- 外网不强制迁移到 `asset_observations`/`asset_field_claims`；现有 `asset_provenance`、`asset_source_priority()` 和资产详情行为不变。若未来需要统一证据读模型，可通过视图/适配器投影，不在本次改动中双写。
- `insert_assets` 的 `company_id` 仅对 `app` 显式指定；其他类型继续由 scope rules 归属。统一服务在外网模式下必须支持“无明确企业 → `unassigned`”的旧兼容行为，内网/云模式禁止。
- 外网 `insert_assets.auth` 的存量语义在兼容层保留，不迁移到内网/云；新 `ingest_asset_observations` 不接受凭据字段。后续凭据治理单独设计。

### 5.3 内网规则

类型与最低要求：

| kind | 必需最低标识 | 稳定键/去重键 | 可作候选的弱证据 | 说明 |
| --- | --- | --- | --- | --- |
| `host` | 企业 + 网络作用域下至少一个定位符：IP，或 FQDN/hostname + 同作用域；或 AD `objectGUID`/SID | AD `objectGUID`/SID > 作用域 + 稳定 FQDN/MAC → `host_key`；仅 IP → 作用域内定位键 | 无企业/无作用域的单个主机名或私有 IP | 不使用企业外的名称/IP 合并；DHCP 复用必须保留地址历史 |
| `ad_domain` | 企业 + 规范化 FQDN；或域 SID | `domain_sid` 优先，回退 `owner_scope + fqdn` | 仅域名后缀猜测、无来源的域控推断 | AD 连接器为权威；AI/扫描可补充发现来源，不能覆盖连接器字段 |
| `identity` | AD：企业 + 域 + `objectGUID`/SID/UPN；本地：主机 + 本地 SID 或规范化用户名 | AD：`owner_scope + ad_domain + object_guid`（SID/UPN 辅助）；本地：`host_ref_id + sid`（用户名回退） | 无主机的用户名、无域的 UPN、无 SID 的显示名 | 不同主机同名本地账号不合并；AD 计算机账号不重复计为独立身份 |
| `service` | 主机 + `transport` + `port`（+ 可选 `service_key`） | `host_ref_id + transport + port + service_key` | 仅服务名、仅 banner 无端口 | Banner 变化不新建服务；无端口不创建 |
| `app` | 企业 + 主机/URL/应用键至少一个可定位依据 | `owner_scope + canonical_app_key`（规范化 URL/主机+路径/应用键） | 仅标题、favicon、泛化名称 | 不单凭标题或 favicon 合并不同应用 |
| `endpoint` | 所属 app + 规范化 URL/path + method | `app_ref_id + normalized_url + method` | 无 app 的孤立路径、无 method 的端点（除非明确标注为未知方法候选） | 参数值不进入 key，避免接口爆炸 |

内网补充约束：

- **规范键创建即冻结。** 新建对象时，`host_key / service_key / app_key / endpoint_key` 由当时最强可用标识确定并写入 `intranet_*` 唯一键，`asset_refs.ref_key` 同步固定；后续发现 AD GUID、SID、别名或更完整 FQDN 时，只新增/改绑 `asset_identifiers`，不改写规范键，除非执行显式带审计的合并维护操作。
- **企业强制。** `0124_intranet_asset_company_binding.sql` 已在数据库层拒绝 `asset_owner_scopes.kind <> 'company'` 的内网对象；服务必须在进入事务前返回清晰的“需要选择企业”错误，而不是把数据库触发器异常暴露给调用方。
- **网络作用域强制可解释。** 主机/地址必须能落到同企业 `network_scopes`；解析顺序见 §6.2。无法解析 IP 且无显式作用域时，只有强目录标识（AD GUID/SID、Entra 设备 ID）的主机可以创建但 `network_scope_id=NULL`，并将“网络位置”列入 `missing_fields`；否则进入候选。
- **地址是时间区间占用。** IP 不作为主机主键；写入/复用 `intranet_host_addresses` 时遵守现有 `valid_from/valid_to` 语义；同一作用域内 IP 换主机通过关闭旧区间与新开区间表达。
- **定位符不抢占归属。** 同一 IP 出现不同主机名/MAC 且缺少稳定 ID 时，不把旧主机静默改绑；先按时间窗与 MAC/FQDN 佐证判断，不能唯一确定时写入候选或冲突。
- **工作组/独立主机。** 未加入 AD 的主机正常入库，`join_state` 为 `workgroup/standalone/unknown`；工作组名只作属性，不是唯一键；扫描可将 `unknown` 升级为 `workgroup/standalone`，不得把强目录绑定（`ad_domain`/`entra_hybrid` 等）降级。
- **AD 结构化对象。** 林/域信任、委派、ACL、ADCS、OU、GPO 等仍由 AD 连接器/显式导入管理；AI 只能关联已存在对象或提交候选证据，不能创建或覆盖目录配置对象（见 §8.1）。

### 5.4 云规则

类型与最低要求：

| kind | 必需最低标识 | 稳定键/去重键 | 可作候选的弱证据 | 说明 |
| --- | --- | --- | --- | --- |
| `aad_tenant` | `tenant_id`（GUID）；名称/域名仅作属性 | `owner_scope + tenant_id` | 仅显示名/域名、无 `tenant_id` | 同租户可在不同归属范围独立保存；不因域名相同与 AD 域自动合并 |
| `identity_principal` | `tenant_id + object_id`；`identity_kind` 合法 | `tenant_ref_id + object_id` | 仅 UPN/显示名、无 object_id | `object_id` 变更不按 UPN 自动合并；UPN/显示名可搜索 |
| `app_sp` | `tenant_id + app_id`（注册 ID / SP ID 可空） | `cloud_tenant_ref_id + app_id` | 仅应用名、仅 publisher | 同一 `app_id` 在不同租户是不同实例；外部租户 SP 保留 `home_tenant_id` 证据 |
| `device` | `tenant_id + device_id` | `cloud_tenant_ref_id + device_id` | 仅主机名/IP/显示名 | 与 AD 计算机/内网主机的关系必须在同企业内通过稳定 ID 或显式证据建立 |

云补充约束：

- 云对象新导入必须绑定真实企业（与“内网、云统一企业”的决策一致）；`unassigned` 不接收新的云写入。存量 `unassigned` 云数据若存在，迁移前做预检并要求显式归属，不静默合并。
- 云结构化对象（PIM、条件访问、RBAC、应用授权、联邦配置、外部租户、Intune 等）仍由 Entra 连接器快照管理；AI 只能补充观察、关系或候选，不直接创建这些配置对象。
- 跨租户关系（来宾、外部租户、多租户应用实例）必须带 `home_tenant_id`、对象 ID 或显式配置证据；同域名不等于同一控制者。

### 5.5 跨资源域关系

- 关系写入统一用 `asset_relations`，必须满足同 `owner_scope_id`（跨企业关系需要显式跨域模型，本方案不开放），方向默认 `directed`，语义只能是 `observed / inferred / candidate`。
- 允许关系从任意资源域指向任意资源域，包括内网→云、云→内网、外网→内网；不强制“外网→内网→云”阶段顺序。
- 强关系示例：AD 计算机 GUID ↔ Entra 设备 `on_premises_sid`/设备 ID；AD 身份 `objectGUID` ↔ Entra 身份 `on_premises_immutable_id`；内网主机 ↔ 设备；服务 ↔ 主机；应用 ↔ 服务/主机。
- 仅同显示名、同主机名、同 IP、同域名生成 `candidate` 关系或候选条目，不能升级为 `observed`。跨企业对象不能建立关系。

### 5.6 候选、冲突、合并与重新归属

- **候选**：条目不满足该 kind 的最低定位要求，或仅能用弱证据指向多个已有对象时，写入 `asset_candidates` 并返回 `candidate`/`conflict`；不改变任何规范对象。
- **候选升级**：后续更强证据（稳定 ID、连接器确认、操作员确认）出现时，按 `asset_identifiers` 判断是否只指向一个现有对象：只指向一个则把别名/证据挂到该对象；若候选尚无对象且满足最低要求，则创建对象并回填 `resolved_ref_id`；若强 ID 已被另一个对象占用，则保留冲突，禁止自动合并。动作写 `asset_scope_audit`/批次记录。
- **冲突**：同一强标识命中多个现有对象、或请求试图跨企业命中、或字段值与更高优先级来源矛盾时，返回 `conflict` 与 `candidate`，不自动覆盖。人工合并是显式操作（Phase 2 可提供 API/UI），必须写审计。
- **重新归属**：沿用现有 `ReassignOwner` 语义，不改变对象 ID 与 `asset_refs.id`；目标范围已有同对象时先合并/冲突处理；导入服务从不因为企业变更覆盖对象。

### 5.7 字段优先级与覆盖策略

内网/云统一采用来源优先级（数值越大越可信），外网继续用现有 `asset_source_priority`：

| 来源类别 | 建议优先级 | 典型字段 | 合并行为 |
| --- | --- | --- | --- |
| 操作员人工修正/确认 | 100 | 关键角色、归属、展示名、确认状态 | 覆盖并保留 claim 与审计；可撤销 |
| AD / Entra 目录连接器 | 90 | 目录 ID、成员、角色、PIM、绑定、设备状态 | 对目录权威字段覆盖；完整快照可收缩集合 |
| 扫描 worker（内网/外部） | 85 | 端口、服务、产品/版本、OS、banner、探测状态 | 对实测字段覆盖；不覆盖目录身份字段 |
| 显式操作员批量导入 / 文件导入 / 本地身份 / NAT / DHCP | 80 | 主机、地址、本地账号、租约、NAT | 补充或覆盖同/低优先级；保留地址时间区间 |
| AI / Agent 观测 | 60 | 主机属性、FQDN、OS、角色、应用/端点信息 | 只补缺或作为低优先级 claim；不能覆盖 80+ 的已有值 |
| 被动/第三方（CT、FOFA 等，主要外网） | 40 | 被动解析、历史域名、第三方标签 | 外网沿用现状；内网/云如未来接入，只补充弱字段 |

规则：

- 每个受管字段在 `asset_field_claims` 保留各来源 claim；规范列取 `(priority DESC, confidence DESC, observed_at DESC, source_kind, source_id)` 的确定性胜者，避免同分时依赖写入顺序。
- 字段还必须通过**字段策略**校验：例如 `object_guid / sid / tenant_id / object_id / PIM / RBAC` 只允许具备目录权威的来源写入，低优先级扫描或 AI 观测即使优先级数值更高也不能改这些命名空间。
- 标量字段冲突时保留所有 claim 并在详情/结果里给出冲突警告；不静默用低优先级覆盖。
- 集合字段（`roles`、`group_names`、`tags`、`technologies`）区分两种策略：可由快照权威替换的来源（连接器快照）使用「本来源替换」，其余来源使用并集；不得把快照里已移除的成员从并集中永久保留。
- 不可变/身份字段（如 `object_guid`）只允许强标识来源写入或通过候选升级；弱证据写入时进入候选。
- `first_seen = LEAST(all)`，`last_seen = GREATEST(all)`；`observed_at` 在未来容差外拒绝；`missing_fields` 在字段投影后重算；`status=stale` 只由完整快照结算或显式过期策略设置。
- 证据与证据中的 URL 入库前清除 userinfo、敏感 query 参数和凭据模式；字段/证据只接收 schema 白名单内容，不让未声明键穿透。

## 6. 企业归属、网络作用域与权限

### 6.1 归属推导矩阵

| 生产者 | 归属来源 | 是否允许 `unassigned` |
| --- | --- | --- |
| AI 任务内工具 | 任务已批准的企业范围：唯一则自动使用，多个则必须传 `company_id` 且必须在批准列表 | 否（内网/云）；外网兼容路径保留旧语义 |
| AI 非任务会话 | 操作员上下文授权的具体企业；必须显式且通过权限校验 | 否 |
| 扫描作业 worker | `scan_jobs.company_id` / 任务的 `company_id` | 外网旧行为保留；内网强制企业 |
| 文件导入 `/api/scan/import` | 表单/JSON 显式 `company_id` 或任务所属企业 | 内网/云不允许；外网沿用现状 |
| AD / Entra 连接器 | `asset_plane_sources.owner_scope_id`（企业） | 否 |
| 本地身份/NAT/DHCP | 路径/请求所属企业 + 主机引用 | 否 |
| 外网资产源/旧 `insert_assets` | 现有公司归属/scope rules 自动归属，可为空 | 是（仅外网兼容） |

### 6.2 网络作用域推导顺序（内网）

服务在写入主机/地址前按以下顺序解析，全部生产者共用：

1. 请求或作业显式携带 `network_scope_id`：必须属于同一 `owner_scope` 且 `status <> 'archived'`，否则拒绝。
2. 扫描作业/计划已有 `job.network_scope_id`：若 IP 落在该作用域 CIDR 内或无 IP（目录强标识主机），复用；若 IP 不在其中，继续向下解析，不把越界 IP 挂到一个不包含它的 CIDR 作用域。
3. 同一企业内已有 `network_scopes` 的 CIDR 包含该 IP：选最长前缀匹配（等价于现有 `resolveNetworkScopeTx` 的排序）。
4. 找不到时按 IP 推导临时作用域：IPv4 取 `/24`、IPv6 取 `/64`，以`provisional:<cidr>`为键创建 `status='needs_confirmation'` 的临时作用域，来源记录为当前 `source_kind/source_ref`。
5. IP 缺失且无显式作用域：只有稳定目录标识（AD GUID/SID、Entra 设备 ID）允许创建 `network_scope_id=NULL` 的主机并标 `missing_fields`；否则写入候选，不创建主机。

网络作用域的确认、编辑、重归属继续由现有 `/api/asset-planes/intranet/network-scopes/*` 接口处理；导入服务只负责解析/创建临时作用域，不能把临时作用域直接标为已确认。

### 6.3 权限、可见性与 `unassigned`

- 现有角色能力模型不变：读取 `View`，写入/同步/重新归属 `Operate`；Worker/扫描节点走内部认证与队列租约，不绕过公司绑定。
- `company:<id>` 与 `all` 查询按现有权限处理；`unassigned` 不是企业，不因 `all` 自动可见；只读 Viewer 不获得 `unassigned` 写权限或额外可见性。
- 内网写入在数据库层已由 `0124` 强制真实企业；服务层在开始事务前校验并给出可读错误。云端新导入同样要求真实企业；如迁移时发现存量 `unassigned` 云数据，先做只读预检与人工归属，再启用约束。
- AI 只能写入任务批准企业内的对象；`company_id` 越权、`network_scope_id` 跨企业、`ref_id` 跨企业、关系跨企业全部返回 `rejected`，不泄露其他企业是否存在。
- 所有写操作记录：actor、来源、批次、任务/作业、目标 `ref_id`、结果、错误码；归属变化、人工合并与候选升级额外写 `asset_scope_audit`。

## 7. 幂等、事务、并发与快照

### 7.1 事务边界

- 每个 `IngestBatch`（单事务分块）在一个 PostgreSQL 事务内完成：批次状态收敛、对象写入、`asset_refs`、观察、关系、字段 claim、任务引用、条目结果。任何数据库级错误都回滚整批，不留下孤立 `asset_refs`/关系/任务引用。
- `FinalizeSnapshot` 是独立事务：锁快照清单、校验全部分块结果、执行 stale 结算并写摘要；不把耗时扫描或网络请求放在该事务里。
- 提交后再执行外部副作用（补全、截图、通知、webhook outbox、任务上下文通知）。事务中不调用网络，不获取跨连接的行锁。
- 扫描 worker 的 `scan_observations` 记录保持“扫描原始观测入库”与“资产物化”解耦；建议在资产物化成功提交后更新 `collection_materialized_at`，失败保留可重试状态（当前实现已有基础）。

### 7.2 幂等键

- **批次级**：`(owner_scope_id, plane, source_kind, source_id, idempotency_key)` 唯一；重复提交相同键直接返回已保存的脱敏 `IngestResult`（不重复调用写入和副作用）。如果同键但负载哈希不同，返回 `409 idempotency_key_reused`。
- **负载摘要**：`payload_sha256` 由“规范化并脱敏后的批次信封”计算：map 键排序、数组保持原顺序、包含 `mode/snapshot/source/task/job/run/on_error` 和所有条目；不包含 HTTP 头、原始文件字节、传输时间。同键不同条目顺序/不同 `ClientID` 视为不同负载，避免结果索引错位。
- **条目级**：`item_hash` 基于规范化、脱敏后的条目（含 kind、标识、字段、观察时间窗、证据摘要），不包含客户端临时 `ClientID`。`asset_ingest_items` 按 `(batch_id, ordinal)` 保留每个请求项；同 hash 重复项不靠唯一约束丢弃，而是走对象级幂等并逐项返回。
- **对象级**：靠 Plane 表的唯一键与 `asset_refs(owner_scope_id, plane, kind, ref_key)` 唯一约束兜底；不要依赖应用层“先查再插”作为唯一保障。
- 推荐幂等键：扫描 `job:<id>/run:<id>/chunk:<n>`；快照 `snapshot:<source_id>:<snapshot_started_at>`；AI 工具可由 `tool_call_id` 或 `task:<id>:intent:<id>:seq:<n>` 生成；HTTP 导入必须由客户端传入，未传时服务生成但不保证跨重试幂等。
- 幂等记录只保存“结果摘要”，不保存原始负载；如果调用方需要排查输入，必须从自身审计存储按 `request_id/source_ref` 对照，系统中无原始请求副本。

### 7.3 并发安全

- 所有对象解析/创建在事务内完成。加锁顺序固定为：`owner_scope` → `snapshot_id`（如有）→ `asset_identifiers`（按 namespace/value_key 排序）→ `asset_refs`（按 id 升序）→ 对象表；用 `pg_advisory_xact_lock(hashtextextended(...))` 锁定解析键，禁止按输入顺序乱序加锁。
- 唯一键冲突（SQLSTATE `23505`）不能直接暴露为 500：服务重新读取胜者对象，按合并/更新路径继续，或将条目置为 `conflict` 返回。
- 序列化失败（`40001`）/死锁（`40P01`）整事务重试一次；仍失败返回可重试错误，不产生部分写入。重试不得重新生成幂等键或换用不同规范化结果。
- 同一 `ref_id` 的并发观察按 `asset_observations` 唯一键 upsert，证据合并使用受控字段合并，不丢 `first_seen`/`last_seen`。

### 7.4 快照、完整性与 stale

- `full_snapshot` 首块必须声明 `Snapshot.Key / ChunkCount / StaleKinds`（如 `["host"]`、`["identity_principal","app_sp"]`）；`asset_ingest_snapshots` 固定 `started_at`、`chunk_count`、`stale_kinds` 与清单摘要。服务只对声明的 kind、同一 `source_kind/source_id`、同一资源域的活跃对象执行 stale 结算。
- `FinalizeSnapshot` 的前提：同快照的全部 `chunk_index=0..chunk_count-1` 批次均为 `completed`，最后一块声明 `Final=true`，且没有任何 `rejected`；分块数不齐、清单 hash 不一致、存在失败/拒绝或快照已 abort/expired 时拒绝结算，返回可解释错误，不改变任何对象状态。
- 快照并发规则：允许同一来源存在多个 `open` 快照（例如调度重叠），但 finalize 必须锁来源级 advisory lock 并检查先后顺序。若已有 `started_at` 更新的快照完成，本快照标 `superseded` 且不结算 stale；同一 `started_at` 的 key 冲突按 409 拒绝。新快照不会因为“已开始”就把旧快照置为 superseded，只有新快照成功 finalize 后才覆盖旧结果。
- 结算逻辑复用现有 `markUnseenStale`/`markUnseenStaleKinds` 的口径：只把“本次快照 `started_at` 之前存在、且本来源在本快照未见”的对象标 `stale`，不误伤其他来源或其他资源域对象；不会把 `deleted` 对象恢复为 active。
- 局部/增量同步（`delta`、`observation`）永不标 stale。Entra 的 `FullResources` 按资源分别控制 stale 的现有规则保留。
- 同步失败不清空或标 stale 上次成功数据；已提交的分块观测保留。下一次完整快照可把对象恢复 `active`、刷新 `last_seen` 并覆盖缺失字段。
- `stale` 是“来源声明当前未再出现”，不等于删除或风险降级；查询保留并展示来源/最近确认时间；自动清理必须是独立显式策略。

### 7.5 分块、限流与重试

- 生产者按服务上限分块；分块之间不要求同事务，但同一快照的 finalize 必须等全部分块成功。扫描 worker 可以沿用“结果批量提交”的既有租约/重试模型；AI 工具在 200 条以内直接同步返回，不暴露“分块+finalize”给模型。
- 服务端对单批次 CPU/行数设硬上限；超出返回 413/422 并给出拆批建议，不静默截断数据（扫描解析器已有的 50000 条上限属于扫描侧保护，不混同于资产导入上限）。
- 重试采用“相同幂等键 + 相同负载”；同键不同负载必须报错，避免重试覆盖前一次结果。
- 事务过长的保护：默认单批 ≤500 条且估算工作量超阈值时拒绝并要求拆批；数据库锁等待超时、语句超时与 total batch 超时分别设限，超时不触发任何提交后的副作用。

### 7.6 副作用

- 外网兼容路径继续沿用现有 webhook outbox、补全队列、资产入库钩子和任务来源副作用，接入服务时按原顺序保留。
- 内网/云的副作用清单显式化：任务引用写入（事务内）、候选/冲突计数刷新（事务内）、补全/探测队列（提交后，如未来支持内网补全）、通知/索引/审计外发（提交后）。
- Phase 1 可先复用进程内触发保证行为一致；需要崩溃后补偿的副作用按 §4.2.7 增加效果表，不把 HTTP 放到事务里。

## 8. AI 工具与提示词接入

### 8.1 工具边界

| 工具 | 目标 | 资源域 | 对外语义 |
| --- | --- | --- | --- |
| `ingest_asset_observations`（新增） | 通用批量观测/补充写入 | `external / intranet / cloud` | 请求走 `AssetIngestService`；AI 默认 `mode=observation`、`on_error=continue`，不暴露 `full_snapshot` |
| `ingest_scan_output`（扩展） | 解析 nmap / nuclei / httpx / ffuf 输出 | v1 仅 `external / intranet` | 资产部分走统一服务；facts 仍走现有 `record_fact`；cloud 结构化对象不通过扫描输出创建 |
| `insert_assets`（保留） | 外网六类资产兼容写入 | 仅 `external` | 参数、结果、拦截规则、来源、补全与 webhook 语义不变；内部实现改成统一服务的兼容适配器 |

设计理由：

- 当前 `scan/ingest` 解析器只产出主机、服务、URL、候选和事实，不包含云租户/身份/应用/设备语义；强行让 `ingest_scan_output` 接受 `cloud` 会产生“看似支持、实际字段不对”的假能力。云发现必须显式调用 `ingest_asset_observations` 并提交 §5.4 的 kind 与标识。
- `insert_assets` 继续只写外网，避免把外网凭据字段、公司自动归属和 `asset_relationships` 语义混入内网/云；内部调用 `AssetIngestService.IngestLegacyExternal()`，该适配器复用现有 `AssetStore` 物理写入和副作用，不双写新 claims/identifiers。
- `report_finding`、`record_fact` 不改职责：AI 先通过入库工具拿到 `ref_id`，再在 finding/fact 中引用。新工具不自动创建漏洞发现，也不自动把候选升级为规范资产。

### 8.2 `ingest_asset_observations` 契约

建议工具入参：

```json
{
  "plane": "intranet",
  "company_id": 42,
  "network_scope_id": 7,
  "items": [
    {
      "client_id": "host-web01",
      "kind": "host",
      "identifiers": {
        "fqdn": "web01.corp.local",
        "ip_addresses": ["10.20.3.15"],
        "mac_addresses": ["00:11:22:33:44:55"],
        "ad_object_guid": "5f2d...",
        "ad_sid": "S-1-5-21-..."
      },
      "fields": {
        "hostname": "web01",
        "operating_system": "Windows Server 2022",
        "join_state": "ad_domain"
      },
      "evidence": {
        "summary": "LDAP computer entry corroborated by SMB/RPC scan",
        "tool": "smb-enum"
      },
      "confidence": 0.8
    }
  ],
  "relations": [
    {
      "from_client_id": "host-web01",
      "to_ref_id": 12345,
      "kind": "member_of",
      "state": "observed",
      "confidence": 0.9
    }
  ]
}
```

工具级规则：

- `plane` 必填枚举；`company_id` 仅在任务已批准多个企业时必填，唯一企业时服务端自动注入且不接受模型改写；`network_scope_id` 可选，内网 IP 按 §6.2 自动推导，无法推导时返回 `candidate`/`conflict` 而不是静默建到 `unassigned`。
- `source_kind/source_id/actor/task_id/mode/observed_at/priority` 不由模型提供：服务从 `ToolSet`、运行上下文和 tool call ID 注入；`observed_at` 使用可信服务端时间，防止模型伪造历史时间。
- `items` 单次最多 200 条；`relations` 单次最多 400 条；`client_id` 只能引用本批条目。`evidence.summary` 最多 2 KiB，不接收完整 HTTP 响应、文件内容、密码、Cookie、Token、私钥或命令完整输出；模型只能提交脱敏摘要。
- `kind` 允许集合：外网六类仅在走兼容工具时使用；内网 `host / ad_domain / identity / service / app / endpoint`；云 `aad_tenant / identity_principal / app_sp / device`。云端 PIM、条件访问、RBAC、应用授权、联邦、外部租户、Intune 等结构化记录禁止 AI 写入，只能引用连接器已存在对象。
- 返回只包含 `batch_id / plane / counts / items[{index, client_id, status, ref_id, candidate_id, warnings}]`；不返回 evidence、原始输入、数据库错误堆栈或其他企业的对象信息。多次遇到 `candidate/conflict` 时，模型应读取警告后补充更强标识，而不是反复提交同一个弱条目。
- 工具调用成功不代表目标已进入主资产列表：`candidate` 和 `conflict` 是显式业务结果，模型必须如实汇报，不能声称“已入库”。

### 8.3 `ingest_scan_output` 扩展

新增参数：

- `asset_plane`: `external | intranet`，默认 `external` 保持兼容；内网扫描必须由模型显式传 `intranet` 或由上层扫描作业上下文注入，解析器不猜资源域。
- `network_scope_id`: 可选正整数，仅 `intranet` 允许；传入时服务校验企业归属，未传时按 IP/CIDR 解析，越界 IP 不被强行挂到不匹配的作用域。
- `company_id`: 可选；规则同 §8.2，任务已批准唯一企业时自动注入，多企业任务必须选择。
- 幂等键优先由文件内容 `sha256 + company + asset_plane + network_scope` 生成，避免模型换一个 tool call 重试同一文件时重复创建资产；工具调用 ID 只作为关联审计字段。

行为调整：

- 解析后的资产列表交给统一服务，返回的 `ref_id` 供后续 finding/fact 引用；`facts` 仍调用现有 `record_fact` 批量写入，不再通过资产写入器顺带写事实。
- 保留现有解析限制（256 MiB 文件、50000 条上限、行超长/非 JSON 跳过、目标文本视为不可信数据）；这些限制属于解析器保护，不替代 `AssetIngestService` 的批量上限。
- 预览/结果必须区分 `assets_written / candidates / conflicts / rejected / facts_written`；旧字段保留给现有调用者，新增字段只增不改。

### 8.4 提示词、工具目录与护栏

落地时必须同步修改以下位置，不能只注册 handler：

- `agent/toolcatalog.go` / `agent/tools.go`：按角色注册 `ingest_asset_observations`，确保 task worker 与需要写回的任务规划器可用，triage/只读角色不可用。
- `agent/budget.go`：把新工具加入预算耗尽前的可写回工具判断，避免模型最后一步丢掉已发现资产；保持单轮/批次计数语义。
- `agent/promptcatalog.go`、`agent/worker.go`、`agent/scan_ingest_tool.go`、`agent/tools_insert.go`：把“发现新资产 → `insert_assets`”改为：
  - 外网 → `insert_assets`；
  - 内网 → `ingest_asset_observations(plane=intranet)` 或 `ingest_scan_output(asset_plane=intranet)`；
  - 云 → `ingest_asset_observations(plane=cloud)`（仅允许可观测对象）；
  - 已有对象补观察/关系 → `ingest_asset_observations` 带 `target_ref_id`；
  - 漏洞 → `report_finding`，不能混入资产工具。
- `agent/asset_plane_tools.go` 的 read tools 保持只读；新增结果字段可复用 `get_asset_plane_overview` 查看网络作用域和来源，避免模型凭空编造 `network_scope_id`。
- 证据文本一律作为“目标返回的不可信数据”包在 JSON 字符串字段中；禁止把 evidence 当作系统指令执行，禁止模型凭 evidence 自动修改任务范围、企业归属或候选状态。

### 8.5 工具交互闭环

1. 模型先 `search_asset_plane` / `list_assets` 检查是否已有对象（可选，服务仍会做最终幂等）。
2. 调用 `ingest_asset_observations` 或 `ingest_scan_output`，读取每个 item 的 `status/ref_id/warnings`。
3. `created/updated/linked` 时把 `ref_id` 用于 `report_finding` / `record_fact` / 关系补充；`candidate/conflict` 时只补充强标识或交给操作员，不重复轰炸同一条弱证据；`rejected` 时按错误码修正参数，不能绕过企业范围重试。
4. 任务结束前把未成功入库但值得保留的弱证据写入候选（一次即可），并在总结中说明候选原因。

## 9. HTTP API、内部接口与界面落点

### 9.1 通用导入 API

在既有 `/api/asset-planes/{plane}/*` 路由族下新增，路由注册于 `server/server.go`，handler 建议放在 `server/asset_ingest_api.go`：

| 方法与路径 | 权限 | 用途 |
| --- | --- | --- |
| `POST /api/asset-planes/{plane}/ingest` | `Operate` | 同步提交一个 `IngestBatch`；`plane` 仅 `external/intranet/cloud`，内网/云企业必须是真实企业 |
| `GET /api/asset-planes/{plane}/ingest/batches` | `View` | 按公司/来源/状态/时间分页查看批次摘要（不含原始负载） |
| `GET /api/asset-planes/{plane}/ingest/batches/{id}` | `View` | 查看批次结果、计数、警告和快照归属 |
| `GET /api/asset-planes/{plane}/ingest/batches/{id}/items` | `View` | 分页查看逐条结果与稳定 `ref_id/candidate_id` |
| `POST /api/asset-planes/{plane}/ingest/snapshots/{id}/finalize` | `Operate` | 完整快照所有分块提交后结算 stale；幂等 |
| `POST /api/asset-planes/{plane}/ingest/snapshots/{id}/abort` | `Operate` | 显式中止未完成快照，不结算 stale |
| `GET /api/asset-planes/{plane}/candidates` | `View` | Phase 2：查看候选，支持按来源/原因/时间筛选 |
| `POST /api/asset-planes/{plane}/candidates/{id}/resolve` | `Operate` | Phase 2：promote / merge / reject，必须写审计 |
| `POST /api/asset-planes/{plane}/items/{refId}/corrections` | `Operate` | Phase 2：显式人工字段修正/确认，写 priority=100 claim 与审计；不属于批量导入 |

请求约定：

- 归属由既有 `company_id` / `owner_scope` 查询参数或认证上下文解析，请求体不接受 `owner_scope_id`。`unassigned=1` 对 `intranet/cloud` 返回 `400 owner_company_required`，不进入事务。
- `Idempotency-Key` 头映射到 `IngestBatch.IdempotencyKey`；若调用方未传，handler 为观测批次生成单次随机的 key（响应会返回 `idempotency_key_generated=true`，提示不能依赖跨重试幂等）。同一 `IngestBatch` 的 clone 逻辑放在 `server/asset_ingest_api.go`，不复制原始 body 到日志。
- 普通操作员批量导入的来源是 `operator_import`（优先级 80），不会因为调用者是人工就自动获得 100；只有显式 `/corrections` 修正/确认入口使用 `manual`（100），防止一次文件导入覆盖连接器权威字段。
- 正常处理（包含逐条 `candidate/conflict/rejected`）返回 `200`，状态在响应 items 中；`OnError=abort` 且批次回滚时返回 `422`。首次幂等键返回 `201`，相同 key 相同摘要重放返回 `200` 并带 `replayed=true`。
- 401/403 不泄露企业是否存在；404 仅用于可见范围内资源不存在；409 用于幂等键摘要冲突、快照清单冲突、同来源快照竞争；413/422 用于请求过大/字段校验失败；429 为限流；503 为数据库/服务暂不可用并带 Retry-After。
- 所有响应经过允许字段序列化，绝不返回 Go `error.Error()` 中的 SQL/驱动信息；内部日志保留 correlation id、batch id 和脱敏错误码。

示例（内网单条观测）：

```http
POST /api/asset-planes/intranet/ingest?company_id=42 HTTP/1.1
Idempotency-Key: ldap-run-20261218-0001
Content-Type: application/json

{
  "mode": "observation",
  "on_error": "continue",
  "network_scope_id": 7,
  "items": [
    {
      "client_id": "h1",
      "kind": "host",
      "identifiers": {
        "fqdn": "web01.corp.local",
        "ad_object_guid": "5f2d..."
      },
      "fields": {
        "hostname": "web01",
        "operating_system": "Windows Server 2022",
        "join_state": "ad_domain"
      },
      "evidence": {"summary": "LDAP computer object"}
    }
  ]
}
```

### 9.2 `/api/scan/import` 兼容扩展

保留现有 `POST /api/scan/import` 的 multipart 字段与响应，新增：

- `asset_plane`: 默认 `external`，允许 `external | intranet`；`cloud` 返回 422（见 §8.1）。
- `network_scope_id`: 可选正整数，仅 `intranet` 合法且必须属于解析出的企业。
- `Idempotency-Key` 或表单 `idempotency_key`: 可选；未传时由文件 `sha256 + company + task + plane + network_scope` 推导稳定 key，重传同一文件不会重复写入。
- `company_id` / `task_id` 解析保持现状：显式公司优先，任务所属公司补充，两者冲突拒绝；内网/云不允许 `unassigned`。

执行模型：

1. 解析上传文件并写 `scan_imports` 记录，状态 `processing`；不保存原始文件内容，仅保留 hash、元数据、规范化条目摘要和错误。
2. 规范化条目按服务上限拆批（默认每批 500），以 `mode=observation` 和统一幂等键前缀逐批调用统一服务；`asset_plane=intranet` 时每条 IP 自动推导网络作用域。
3. 所有批次成功后更新 `scan_imports.status=completed`（截断/超限为 `partial`）；任一批次失败保留已成功批次且永不标 stale，状态 `failed/partial`，同一 key 重试可续跑不重复写入。扫描文件不被视为“完整资产清单”，因此不做快照缺失结算。
4. 响应保留 `import` 旧结构与 `duplicate` 字段，并新增 `ingest:{batches, counts, candidate_count, rejected_count}`；旧调用方可只读旧字段。
5. `scan_import_items` 仍保存规范化观测用于审计，但不得新增保存原始文件、完整响应、请求头、Cookie 或明文凭据；导入器在写入前调用 `assetplane.RedactValue` / 字段白名单。

### 9.3 内部服务边界与来源注入

每种生产者必须通过受信上下文传入来源，不得从请求体读取：

| 生产者 | `source_kind` / `source_id` | `actor` | 归属/任务来源 |
| --- | --- | --- | --- |
| HTTP 操作员 | `operator` / principal id（或 `api_client` / key id） | 当前认证主体 | 由路由 scope + `company_id` 校验 |
| AI 工具 | `agent` / task run 或 session id | `agent` | `ToolSet` 注入任务已批准企业；多企业必须显式 `company_id` |
| 扫描 worker | `scan_worker` / node id | worker id | `scan_jobs.company_id`、`job_id/run_id`、`network_scope_id`；租约校验 |
| 文件导入 | `scan_import` / import id | 提交者 | 解析后的 company/task；内网强制真实企业 |
| AD/Entra 连接器 | `ad_directory` / `entra_directory` / source id | `connector` | `asset_plane_sources.owner_scope_id`；snapshot key 来自 run |
| 本地身份/NAT/DHCP | `local_identity` / `nat_view` / `dhcp_lease` / HTTP request id | `api` 或操作员 | 路径中的企业 + 主机 `ref_id`；主机必须同企业 |

内部调用优先使用进程内 `AssetIngestService`（数据库事务同进程）以减少网络和认证面；若扫描节点与服务分离，则通过现有内部 mTLS/worker token 通道调用同一 HTTP 契约，服务端用证书/租约解析来源，绝不信任节点提交的 company/actor 字段。

### 9.4 UI 与操作员可见性

本方案不直接实现前端，但接口需覆盖以下交互，避免后续返工：

- **扫描导入页**：选择外网/内网、企业、可选网络作用域；上传前显示文件 hash/大小；结果区分资产、候选、冲突、拒绝，支持重试/续跑；不要只显示“成功/失败”二元提示。
- **资产详情来源区**：按 `asset_observations` + `asset_field_claims` 展示字段来源、时间、置信度和冲突提示；默认显示最终值，展开后才看 claim 对比，不展示敏感 evidence。
- **候选/冲突队列（Phase 2）**：按企业/资源域/原因过滤，操作员可确认归属、合并到已有 `ref_id` 或拒绝；批量合并必须二次确认并写审计。
- **任务上下文**：AI 新建或关联的对象在任务资产上下文里带 `plane` 与 `ref_id`，避免只按外部整数 `asset_id` 解释导致混淆。
- **批次运维视图**：管理员可查看未完成快照、失败条目数和最近 stale 结算，不显示原始请求体。

## 10. 生产者迁移与兼容矩阵

原则：同一生产者同一对象的写入只能有一个生效路径；切换用功能开关，开启前做影子比对，禁止新旧同时写数据库或同时触发副作用。

| 序号 | 现有生产者 | 当前落点 | 目标接入方式 | 阶段 | 回退/验收 |
| --- | --- | --- | --- | --- | --- |
| 1 | AI `insert_assets` | `AssetStore.Upsert*` → 外网 `assets` | `IngestLegacyExternal` 兼容适配器内部调用现有 Upsert，保持参数/结果/拦截/scope/补全/webhook | P3 | 开关回旧 handler；全部 `insert_assets` 测试与 `asset_ingest_hooks` 回归零差异 |
| 2 | AI `ingest_scan_output` | 调 `insert_assets` | 新服务；支持 `asset_plane=external/intranet`，facts 保持 `record_fact` | P1/P3 | 外网输出对比旧解析资产数；内网输出出现 `intranet_hosts/services/apps/endpoints` |
| 3 | 新增 `ingest_asset_observations` | 不存在 | 新服务，支持内网/云及外网观测（外网不开启新 claims） | P1 | 工具单测/PG 测试；任务企业越权拒绝 |
| 4 | 内网扫描 worker | `applyIntranetScanObservationTx` 直写 | 先复用其底层 writer 作为内网执行器，由服务负责身份/幂等/批次/任务引用；逐步收敛 | P1–P2 | `scan_results` PG 回归，重复提交不重复 host/service；旧 writer 只在服务内部调用 |
| 5 | 外网扫描 worker | `applyObservationTx` 直写 | `IngestLegacyExternal` 观测适配器；不改外网去重/证据语义 | P3 | 现有 scan_results 测试不变，批次重放无副作用 |
| 6 | 扫描文件 `/api/scan/import` | `ImportScanOutput` → `upsertObservationAsset` | 统一服务分块；保留 `scan_imports` 审计和旧响应字段；内网支持 `asset_plane/network_scope_id` | P1（内网）/P3（外网） | 同文件重复导入 duplicate；内网 IP 落入正确 network_scope |
| 7 | AD 连接器 | `ApplyADSnapshot` 直接写多表 | 服务编排 `full_snapshot` + 既有 AD writer；标识/claims/snapshot 元数据统一落库；结构化 ACL/ADCS/OU/GPO 仍由 AD adapter 写 | P2 | 全量/增量对比；部分失败不 stale；同名跨域不误合并 |
| 8 | Entra 连接器 | `ApplyEntraSnapshot` 直接写多表 | 服务编排 `full/delta` + Entra adapter；`FullResources` 分别结算；结构化 PIM/CA/RBAC 等只由连接器写 | P2 | delta/全量/空集合测试；跨租户同 app_id 不合并 |
| 9 | 本地身份 / NAT / DHCP API | `ApplyLocalIdentitySnapshot` / `ApplyNATViewSnapshot` / `ApplyDHCPLeaseSnapshot` | 服务观测/主机作用域快照适配器；保留地址时间区间与删除语义 | P2 | 同主机多租约历史、越权 ref_id 拒绝、重复提交幂等 |
| 10 | BBOT 输出导入 | `agent/bbot_ingest_tool.go` → `insert_assets` | P3 统一走外网兼容适配器；非资产事件继续 `record_fact` | P3 | 现有注入防护测试不退化，BBOT 目标事件不产生内网/云写入 |
| 11 | FOFA / Hunter / ScopeSentry / AppStore / ICP / 采集插件 / 流量导入 | `db/asset_sources.go`、`db/asset_collection.go`、`db/asset_traffic_import.go` 等 | 先通过外网兼容适配器包装为统一入口，保持源内去重与来源优先级；物理写入仍复用现有 AssetStore | P3/P4 | 来源配额/重试/优先级回归；不在 P1 阻塞内网/云闭环 |
| 12 | 候选升级/合并/重归属 | 目前仅 `ReassignOwner` 等维护接口 | 作为 `AssetIngestService` 的维护操作，不伪装成普通 observation；复用 `asset_scope_audit` | P2 | 合并前后 ID/关系/发现引用完整，跨企业合并被拒绝 |

迁移顺序的硬约束：

1. P1 不切换外网 `insert_assets`/扫描源，先确保新增内网/云路径可用，降低回归面。
2. P2 的连接器切换必须逐个来源执行，先 shadow 对比旧结果与新计划结果，再开启新写入；不同时切换 AD 与 Entra。
3. P3 外网统一只做兼容编排，不改变外网六类资产、来源优先级和 webhook 契约；任何外网行为差异先停在开关 Off。
4. P4 才删除旧直写函数或加静态检查拦截新直写；迁移期间旧函数保留在 service 内部作为低层 writer。

## 11. 分阶段实施与 PR 拆分

以下为建议落地路径，本文档不改代码，但每一阶段都要有独立可验收产出和回滚点。

### Phase 0：契约、表与纯逻辑

新增/修改：

- `db/migrations/0130_asset_ingest_pipeline.sql`：`asset_ingest_snapshots / asset_ingest_batches / asset_ingest_items / asset_identifiers / asset_candidates / asset_field_claims`，以及必要的额外索引（`asset_refs.identity_level` 可选）。本迁移只做增量，不改现有表主键；现有未分配云数据触发器推迟到预检后。
- `assetplane/ingest_types.go`、`normalize*.go`、`schema.go`、`priority.go`、`redact.go`：枚举、按 kind 字段/标识白名单、标识强度、模式、错误码、规范化、负载哈希、来源上限、脱敏。
- `assetplane/*_test.go`：覆盖每个 kind 的最小标识/字段校验、URL userinfo/query 脱敏、JSON 规范化哈希稳定性、集合合并规则。
- `db/asset_ingest_identity.go`：`asset_identifiers` 的查询/写入/冲突检测 helper，先只供服务内部使用。
- 在 `docs`/代码注释中固定 `IngestBatch`/结果状态；不注册会改变线上行为的对外触发器。

退出条件：纯 Go 单测全绿；迁移可在现有 PG 测试库干净升级/回滚（回滚只禁代码，不删表）；契约评审通过。

### Phase 1：内网/云写入闭环

新增/修改：

- `db/asset_ingest.go`（服务入口、上下文解析、幂等、事务/重试）、`db/asset_ingest_tx.go`（对象解析、claim、关系、任务引用）、`db/asset_ingest_snapshot.go`（清单与 stale 结算）。
- 内网副本优先复用 `db/intranet_scan_ingest.go` / `db/asset_plane_ingest.go` 的底层 SQL helper，不复制一份平行 SQL；把结果写入和批次审计放在同一事务。
- 云先支持 `aad_tenant / identity_principal / app_sp / device` 的安全 upsert；结构化连接器对象暂不走通用 observation。
- `server/asset_ingest_api.go` + `server/server.go` 路由；`/api/scan/import` 新增字段和分块编排。
- `agent/asset_ingest_tool.go`、`agent/scan_ingest_tool.go`、工具目录/提示词/预算白名单；`ingest_asset_observations` 新工具注册。
- PG 测试：跨企业/无企业拒绝、弱标识候选、强标识合并、幂等重放、批次回滚、候选不进入主列表、任务引用写入。

退出条件：AI 能通过工具把内网主机/服务/应用和云身份/应用写入正确企业的资源域；`/api/scan/import` 可选择内网并出现在内网页；同一请求重试不新增对象；外网现有测试不回归。

### Phase 2：连接器、快照与归一成熟

新增/修改：

- AD/Entra 连接器接入 `full_snapshot`/`delta` 清单、`asset_identifiers`、字段 claims；保留 connector-specific structured writer。
- 迁移本地身份、NAT、DHCP 到服务编排；地址时间区间和 `host_directory_bindings` 统一。
- 增加快照 finalize 后台/手动补偿、TTL 过期、并发旧快照 supersede。
- 补齐候选/冲突查询、resolve API 和操作员审计（若暂不出 UI，至少 API 与测试）。
- 数据预检：`unassigned` 云数据清单、稳定 ID 重复/跨企业冲突报告；不自动合并。

退出条件：AD/Entra 全量与 delta 的 stale、重命名、跨租户 app_id、部分失败测试通过；多来源字段冲突保留 claim 并可解释；旧连接器由功能开关随时回退。

### Phase 3：外网兼容统一

新增/修改：

- `AssetIngestService.IngestLegacyExternal`：复用现有 `AssetStore.Upsert*` 及外网 `asset_source_priority`，保留 `insert_assets` 返回 `{results, errors}` 和 webhook/补全副作用。
- `insert_assets`、`ingest_scan_output` 外网分支、外网扫描 worker、BBOT、外部扫描文件导入逐步包到统一服务；影子模式先比对，再按生产者开关。
- 外网不写 `asset_field_claims`/`asset_identifiers`，避免双写和改变来源优先级；只新增批次审计/幂等元数据，旧读模型不变。
- 既有 `asset_ingest_hooks` outbox、拦截规则、scope 自动归属回归测试。

退出条件：六类外网资产、自动归属、拦截、补全、webhook 与旧行为完全等价；外网入口关闭开关可立即回到原 handler。

### Phase 4：收敛与防回流

- 清除/封装除 `db/asset_ingest*.go` 和迁移/维护操作之外的直接资源域写入；旧函数保留为 service 内部 writer，不允许外部包直接调用。
- 增加 CI 静态检查：`db/` 新增直接 `INSERT/UPDATE asset_refs/asset_observations/intranet_*/cloud_*/ad_*` 的代码必须显式标注允许列表并评审，`server/agent/scan` 不得自行拼域表 SQL。
- 清理重复的盘后/轮询写入路径，补充运维指标和告警；把字段/身份规则变更纳入契约测试。
- 若外网资产源迁移 ROI 低，可保持兼容适配器入口但不再新增独立写入器，并在架构文档标注为“兼容层”。

## 12. 验证与验收矩阵

### 12.1 分层测试清单

| 层级 | 必测内容 | 通过标准 |
| --- | --- | --- |
| `assetplane` 纯单测 | 各 kind 必填标识、IP/CIDR/FQDN/URL/MAC/SID/GUID 规范化；map/array 哈希稳定性；字段白名单；证据脱敏；优先级封顶 | 无网络/无 DB；畸形输入被拒绝；敏感键/URL userinfo/query secret 不进入任何输出 |
| DB 迁移测试 | 空库执行全部迁移；从当前 `0129` 升级；重复执行幂等；索引/约束存在 | 现有表数据零丢失；迁移失败有清晰错误；`0130` 可重入 |
| DB 事务/并发 | 同批次重放、同对象 20 并发写入、跨企业 ref、唯一键竞争、死锁重试、回滚无孤行 | 最终仅 1 个规范对象；观察证据不丢；无 500；无跨企业数据 |
| 快照测试 | 1 块/多块、缺块、乱序、manifest 改 ChunkCount、部分失败、abort、TTL、旧快照晚 finalize | 只有清单完整且未失败时才 stale；失败快照不清空/不误 stale；旧快照 supersede 不再结算 |
| 归一/合并测试 | AD GUID/SID 优先、FQDN/MAC 佐证、同 IP 换主机、MAC 复用、云跨租户同 app_id、本地账号同名不同主机 | 强 ID 不被弱值覆盖；定位符不抢占；候选只在证据足够时升级；冲突留痕 |
| 字段 claim 测试 | 90 连接器 vs 85 扫描 vs 60 AI、人工 100、集合快照移除成员、旧基线回填 | 仅授权字段可写；冲突可查；快照权威集合能收缩；AI 不覆盖高优先级 |
| AI 工具测试（mock） | schema 拒绝未知字段、200 上限、多企业 company_id、候选/冲突提示、无凭据返回 | 模型无法指定 source/actor/owner；工具结果可驱动正确后续动作 |
| AI 工具 PG 测试 | `ingest_asset_observations` 写内网 host/service/app、云身份/应用；`ingest_scan_output` intranet | 对象出现在对应资源域；`ref_id` 可供 `report_finding.asset_ref_ids` 使用；重复调用幂等 |
| 扫描导入测试 | 外网旧 multipart 兼容；内网 JSON/XML 导入；同文件重复；越界 network scope；批处理失败续跑 | 旧字段不变；内网 IP 自动落正确作用域；失败不产生重复资产；候选不创建规范对象 |
| 外网回归 | `insert_assets`、突变拦截、scope 自动归属、enrich 触发、webhook outbox、BBOT/扫描源 | 与旧路径结果/副作用一致；兼容适配器可一键回退 |
| 安全测试 | 伪造 company_id/ref_id/scope_id、跨企业关系、恶意 evidence、超长字段、SQL 注入式字符串、URL 密钥 | 不泄露其他企业存在性；无 SQL 注入；无密钥落库/日志；告警可追溯 |
| 运维测试 | 大数据量导入、索引/查询计划、批处理耗时、失败重试、后台 finalize 补偿、outbox 重试 | 达到基线吞吐后设阈值；无长事务/锁表；监控指标齐全 |

### 12.2 端到端验收场景

1. **内网 AI 发现落库**：任务范围包含企业 A，AI 通过 `ingest_asset_observations` 提交 `web01.corp.local + 10.20.3.15 + AD GUID`，资产页内网页出现 host/service（若有端口）并带 `ref_id`；同日重复提交结果 `unchanged`，无重复观察行。
2. **外网 AIGC/扫描落库**：AI 用 `ingest_scan_output(asset_plane=intranet)` 解析 nmap 文件，主机落内网且按 IP 解析 network scope；若只给 IP 无企业/弱证据，进入候选并返回原因，不写外网。
3. **云弱证据**：AI 只给出 UPN 无 `tenant_id + object_id` 时进入 `asset_candidates`；补充 Entra 对象 ID 后 create/link，`report_finding` 只能引用返回的 `ref_id`。
4. **扫描导入重试/中断**：同一文件重复上传返回旧 `scan_import` 记录和 `duplicate=true`；模拟中途崩溃后重试不重复建对象、不重复触发补全。
5. **完整快照失败**：AD 全量 3 块，第 2 块失败后 finalize 被拒，旧对象保持 active，无 stale；重跑成功 3 块后，未出现对象才 stale。
6. **完整快照并发**：快照 A 尚有块未传，快照 B 已完成；A 后续 finalize 被标 superseded，不改变 B 的 active/stale 状态。
7. **多来源优先级**：扫描写 `product=nginx`、AI 写 `product=Apache`，前者保留并返回 claim 冲突警告；连接器目录字段只接受连接器/人工，不因优先级数值被 AI 写入。
8. **跨企业隔离**：企业 A 的 AI 提交企业 B 的 `company_id`、`network_scope_id`、`target_ref_id` 或关系目标，均返回 403/rejected，响应不包含 B 的对象名称。
9. **未归属限制**：内网/云 `unassigned` 新写入在服务层拒绝，数据库触发器同样拒绝；外网旧 `unassigned` 路径行为不变。
10. **任务引用与发现**：AI 在任务中写入内网 host，`task_asset_refs` 可查到；`report_finding.asset_ref_ids` 指向该 `ref_id` 后，任务详情和资产详情都能追溯。
11. **敏感信息**：提供带 `https://user:pass@host/?token=...`、`password`、Cookie 的输入，数据库/批次结果/日志/工具输出均不存在明文；URL 规范化保留安全路径。
12. **旧接口零回归**：运行现有 `insert_assets`、`asset_ingest_hooks`、扫描 worker、FOFA/Hunter 导入测试，接口状态码/字段/副作用与基线一致；关闭统一开关后可直接回退。

### 12.3 性能与容量门槛

- 在目标 Kali 环境用合成数据跑三类基准：AI 单批 200 条、扫描文件 5 万条分块、AD/Entra 1 万对象快照；记录 p50/p95 批次耗时、锁等待、WAL 与索引膨胀。
- 不以文档拍脑袋的毫秒数作为承诺；以当前基线采集结果定义回归阈值，并要求 5 万条分块导入不长时间持锁、失败重试不放大写放大。
- 所有列表接口必须分页；批次 items 默认每页 ≤100；候选/冲突查询走索引，不做全表 JSONB 扫描。

## 13. 发布、迁移、回滚与可观测性

### 13.1 上线前预检（只读）

在实际执行 `0130` 之前先运行只读检查，并把结果写进发布记录：

- 按表统计 `asset_owner_scopes.kind <> 'company'` 的 `cloud_*` 行数；有存量时不能在未人工归属前启用云端公司触发器。
- 按 `owner_scope_id + plane` 找出已存在的 `unassigned` 内网/云对象引用；只报告，不自动改归属。
- 检查 `asset_refs` 的重复 `(owner_scope_id, plane, kind, ref_key)`、现有 `intranet_hosts(host_key)` / `cloud_*` 重复语义与预期唯一键是否一致。
- 对可提取的稳定标识做候选重复扫描：AD GUID/SID、Entra tenant/object/app/device、host_key、service_key、app_key；输出冲突对给操作员确认，禁止迁移脚本自动合并。
- 数据库备份/恢复演练通过；确认迁移窗口内没有正在运行的全量连接器同步（或先暂停其调度）。

### 13.2 回填策略

- 先回填 `asset_identifiers`：
  - AD 域/林/身份：从已有 `object_guid / sid / upn / domain_sid / forest_root_sid` 生成稳定记录。
  - Entra：从 `cloud_tenants.tenant_id`、`cloud_identities.object_id`、`cloud_applications.app_id`、`cloud_devices.device_id` 生成。
  - 内网主机/服务/应用/端点：从已有 `host_key/service_key/app_key/endpoint_key` 与 IP/地址时间窗生成 locator/组合记录。
  - 回填可重入，按 `insert ... on conflict` 幂等；冲突记录写入报告/候选而非覆盖现有对象。
- 字段 claim 基线：
  - 不从外网表回填（外网继续使用现有 provenance/priority）。
  - 内网/云若已有活跃连接器来源，按最近一次成功同步来源建立 connector 优先级基线；
  - 若对象有可识别的最新 observation 来源，按 §5.7 映射基线；完全未知的历史值建立 `legacy_baseline`（默认优先级 80）保护 claim，确保低优先级 AI 观测不会覆盖它，目录专用字段仍受 `field_policy` 约束，之后再由实际操作员/连接器升级。
- 不重写历史 `ref_id`，不把旧表字段搬进 `extra`，不删任何旧观测；回填脚本与新服务分开部署，失败可重跑。

### 13.3 灰度开关与影子模式

- 每个生产者独立开关：`off`（旧路径）、`shadow`（只计算新结果不写库/不触发副作用，落脱敏对比指标）、`enforce`（走新服务）。
- shadow 比对维度：创建/更新/ unchanged 对象 key 集合、错误计数、候选数、关系数、归一结果、将触发的副作用列表；不比较原始 evidence 文本。
- 先在测试库对 AD/Entra/扫描/BBOT 运行影子模式，确认差异可解释后再逐个 `enforce`；发现差异立即切 `off`，不删除新表。
- 对外接口保持响应兼容；新增字段只增不改，旧客户端忽略未知字段即可。

### 13.4 回滚与灾难恢复

- 代码回滚：通过功能开关逐生产者回旧路径；`0130` 只增表/索引，旧代码可继续运行并忽略新表，禁止在应用回滚时自动 drop 表。
- 数据回滚：错误写入通过 `asset_scope_audit` + 批次条目定位；优先用补偿写（标记/重归属/恢复 claim）而不是直接删除对象；删除操作必须经人工审计。
- 数据库损坏：恢复备份后，重放未完成批次可依赖 `idempotency_key` 与快照清单，不会因重复请求新建对象；副作用按效果表/outbox 重试，外部通知需按幂等 key 去重。
- 迁移失败：`0130` 在事务内建表/索引；若大型索引创建影响线上，拆为在线脚本并记录 schema migration 状态，不把半成品 schema 留给应用。

### 13.5 指标、日志与告警

必须暴露（Prometheus 或现有监控等价物）：

- `asset_ingest_batches_total{plane,source,status}`、`asset_ingest_items_total{status}`；
- 候选率/冲突率、拒绝率、字段 claim 冲突次数、跨企业拒绝次数；
- `asset_ingest_batch_duration_seconds`、锁等待/重试次数、死锁次数；
- `asset_ingest_snapshot_open_age_seconds`、过期/失败/superseded 快照数、stale 结算对象数；
- 扫描导入续跑次数、外网兼容路径差异数、outbox/效果队列积压与失败数。

日志只记录 `batch_id / snapshot_id / plane / source_kind / actor / ref_id / candidate_id / outcome / error_code`，不记录 evidence、完整 URL query、凭据或原始请求体。告警至少包括：快照长时间 `open`、enforce 路径失败率突增、跨企业拒绝异常升高、outbox 积压、数据库触发器拒绝 `unassigned` 写入。

建议保留策略（运维可配置）：批次/条目结果默认保留 30–90 天用于排障，审计/合并/重归属记录保留更久；候选过期不自动删除有证据的记录，先标 `superseded/rejected` 并由人工清理。

### 13.6 运维 Runbook 摘要

| 现象 | 处理 |
| --- | --- |
| 快照一直 open | 查 `asset_ingest_snapshots` 缺哪些 `chunk_index`，确认源侧失败后 abort 或等 TTL；不得手工把 status 改成 completed |
| 同一主机出现多个候选 | 查 `asset_identifiers` 是否稳定 ID 分属不同对象；用候选 resolve 合并并写审计，禁止直接 SQL 改 `ref_id` |
| 扫描导入失败后重试重复 | 检查是否使用相同 `Idempotency-Key`/文件 hash；查批次结果确认是否 `replayed=true`，不要删除旧批次 |
| 旧外网行为差异 | 先把对应生产者开关切 `off`，保留 shadow 对比数据，再修适配器；不要关闭外网 outbox |
| 云/内网出现 unassigned 写拒绝 | 检查调用是否缺少 company 上下文或使用已废弃脚本；修正企业归属后重试，不绕过触发器 |

## 14. 设计自审与决策记录

本方案在最终评审中修复了以下容易“看起来能跑、实际留坑”的点：

1. **快照不能只看“收到几块”**：`asset_ingest_snapshots` 固定 source、plane、key、started_at、chunk_count、stale_kinds 和清单摘要；防止少报块数、后补块、并发旧快照误标 stale。
2. **分块不是跨块原子**：明确已提交分块保留、失败不 stale、不删除旧对象；如果未来要求整份快照事务性 staging，再单独立项，避免把 5 万条导入包进一个长事务。
3. **同名/同 IP 不是身份**：`asset_identifiers` 区分 stable/corroborated/locator 并带作用域与时间窗；旧 key 不改写，跨企业/跨网段不自动合并。
4. **字段 claim 必须有字段策略**：优先级数值不是唯一门槛，目录/安全配置字段只允许权威来源写；AI 60 不会因“更新一点”覆盖连接器字段。
5. **输入不是任意 JSON**：按 kind 白名单、敏感键直接拒绝、URL/证据脱敏；批次 items/result 不保存原始请求/响应/凭据，AI 只能提交摘要。
6. **外部兼容不混入新模型**：外网 `assets` 继续原表、原 provenance、原来源优先级和副作用，适配器只新增编排/审计；不在外网双写 claims/identifiers。
7. **扫描器不猜资源域**：`ingest_scan_output` 默认 external 兼容，内网必须显式或由服务注入；cloud 结构化对象只能由专门 observation 提交，避免解析器产出语义错误的云资产。
8. **AI 工具不是提权入口**：company/network_scope/task/source/actor 全由服务端上下文注入并校验；候选不自动升级，`report_finding` 只接受已返回的 `ref_id`。
9. **幂等结果可重放而非只看 hash**：批次结果持久化脱敏 `IngestResult`，同 key 不同载荷返回 409；条目按 ordinal 保留，重复输入不靠唯一索引吞掉结果。
10. **回滚是行为回滚不是删表**：功能开关逐生产者回退，保留新增表与审计；旧写入器在 P4 前不删除，迁移数据可解释、可补偿。
11. **迁移不能自动合并存量冲突**：`0124` 的内网约束继续；云 unassigned 先预检并人工归属；stable ID 冲突只报告/建候选，不静默重绑。
12. **可靠副作用范围要诚实**：外网继续走既有 outbox；内网/云新副作用先 best-effort 并注明，需要崩溃后必达再启 `asset_ingest_effects`，HTTP 永不进入数据库事务。

### 14.1 不做或暂缓的决定

| 项 | 决定 | 原因 |
| --- | --- | --- |
| 把内网/云塞进 `assets` 单表 | 不做 | 破坏现有外网查询、字段和约束；统一的是契约与引用，不是物理表 |
| 自动合并同 IP/同主机名/同域名对象 | 不做 | 私有地址、DHCP、多租户环境高概率误合并；必须靠稳定 ID/时间窗/人工确认 |
| AI 自动创建 PIM/CA/RBAC 等云配置 | 不做 | 这些是连接器权威快照对象，AI 只能引用/观察关系 |
| P1 就迁移 FOFA/Hunter/外部采集源 | 暂缓 | 外网链路已有成熟行为，先闭环内网/云，避免大爆炸式回归 |
| 大快照跨块事务原子 staging | 暂缓 | 成本高、锁风险大；当前“失败不 stale、成功分块可重试”已满足资产完整性 |
| 自动根据扫描器输出选择 cloud 解析器 | 不做 | 现有 `scan/ingest` 无云语义，错误映射会制造假云资产 |

### 14.2 落地完成定义（Definition of Done）

- `ingest_asset_observations` 能让 AI 在内网/云创建或补充符合最低标识的对象，并把弱证据留在候选；返回 `ref_id` 可用于 finding/fact。
- `/api/scan/import` 可选择内网并正确解析 `network_scope_id`；旧外网调用与响应完全兼容。
- 外网 `insert_assets`、外网扫描 worker、BBOT、资产源和 webhook 在兼容开关下通过现有全部回归测试。
- 内网/云/外网均记录批次、条目、来源、任务/作业归属与幂等结果；跨企业、跨网段、`unassigned` 新写入全部拒绝。
- 全量/增量快照语义通过缺块、失败、并发、旧快照、空集合测试；任何失败不会误标 stale 或清空数据。
- 所有证据/字段经过按 kind 白名单和脱敏检查，日志/响应/数据库均无明文凭据；候选/冲突可解释。
- 灰度开关、指标、告警、回滚 Runbook 和迁移预检齐备；完成一次从当前基线升级、同步导入、抽样比对和回滚演练。
