# Suncrow 原生扫描面方案

> 状态（2026-12）：核心扫描面已落地并通过构建/测试；`0036_scan_plane.sql`、扫描领域契约、作业/调度/节点/工作流 API、独立调度器、扫描节点与引擎镜像、Egress 强制与节点标签、节点离线告警、AI 工具、扫描控制台、节点/工作流页面、作业级资产差异、资产扫描/服务历史、企业详情和运维恢复演练均已在 `main`。FOFA 资产源（`0041_asset_sources.sql`、控制面查询/预览/导入、资产同步页 FOFA Tab、定时刷新差异与失败 IM 告警）、httpx 截图、外部扫描结果导入 API 和 token 文件权限修复均已落地；`0075_asset_collection.sql` 进一步落地 DNS/证书/HTTP/服务/ASN/关系结构化采集和 Agent `get_asset_context`；`0081_risk_calendar.sql` 落地 CISA KEV + NVD + EPSS 外部情报、资产指纹匹配和风险日历页面；`0082_scan_candidate_dedup.sql` 落地跨作业候选去重；`0083_asset_traffic_source.sql` 与资产同步页落地流量捕获到资产库的批量导入；`0084_hunter_asset_source.sql`、`scan/hunter` 和资产同步页 Hunter Tab 落地第二家外部资产源；`0085_finding_dedup.sql` 落地 Agent 漏洞跨作业去重；nmap/naabu 的 IPv6 目标分组与 `-6` / `-iv 6` 参数链路已补齐；rad 1.0 Chromium 浏览器爬虫与内置 `web-browser` 工作流已落地；rustscan 2.4.1 可选端口引擎与 `port-surface-rustscan` 工作流已落地（IPv4；raw SYN 仅授予 `NET_RAW`，默认仍走 naabu）；只读 MCP Server（`POST /api/mcp/server`，11 个资产/扫描/漏洞工具）已落地；控制面 active-active 仍属后续。
> 更新（2026-12-12）：`0099_asset_ingest_hooks.sql` 已落地资产入库后的异步 webhook outbox：按资产类型/企业过滤、HMAC-SHA256 签名、指数退避重试、SSRF 防护、投递记录和 30 天保留；管理入口在“配置监控 → 资产钩子”。
> 更新（2026-12-12）：httpx 与 fingerprintx 已接入 HTTP 边缘指纹：从响应头和页面标题识别
> Cloudflare、Akamai、CloudFront、Fastly、Imperva、Sucuri、Azure Front Door、DataDome、
> PerimeterX、Kasada、AWS WAF 等边缘/WAF，写入 `cdn_name`、`edge:*`、`waf*`、
> `anycast-likely` 标签和 `extra.edge` 证据；不额外向目标发包。
> 更新（2026-12-12）：DNS 补全新增原生子域接管证据：保存 CNAME 链、托管商指纹以及
> NXDOMAIN/NODATA 候选状态到 `extra.takeover`，并以 `takeover-candidate` /
> `takeover:<provider>` 标签筛选；只作为人工或 nuclei 复核候选，不直接生成漏洞。
> 更新（2026-12-12）：`0107_scan_content_sources.sql` 与 `/api/scan/content/sources`
> 已落地 Ed25519 签名内容源：索引验签、逐包 SHA-256、digest 不可变、HTTPS 默认、
> HTTP/loopback 显式开关和 SSRF 防护；只分发字典与 Nuclei 模板 ZIP，不下载可执行代码。
> 发布/验签格式见 `docs/scan-content-sources.zh-CN.md`。
> 目标：在 Suncrow 现有 AI 运行时、证据链和容器执行边界之上，补一个原生、可分布式扩展的扫描面，而不是把 ScopeSentry、LunaFox 或 ARTEX 再拼成另一套系统。

> 2026-12 增量：扫描内容支持 zip 批量导入（nuclei 模板/字典/Web 指纹 JSON，包名@版本、SHA-256、幂等与解压上限），扫描目标支持 `*.domain` 通配、Unicode 域名转 punycode、企业资产库/ICP/APP 网络目标自动解析；observations 支持 kind/asset_key/engine/q/since_id/category 过滤、分页和 CSV 导出；作业详情提供全部/URL/爬虫/敏感信息/目录视图；Web 指纹带来源/许可证，端口扫描前做 CDN CNAME 预检；多商店采集支持 Apple 内置和授权 HTTP JSON 适配器；声明式签名采集插件协议和管理页已落地。

## 1. 先说结论

### 1.1 Suncrow 现在是什么

Suncrow 已经不是“只有一个 Next.js 前端”的项目。当前代码同时包含：

- Go 控制面和 HTTP API；
- PostgreSQL 事实源；
- AI Planner / Worker / Main Agent；
- 每任务 Worker 容器、Egress Proxy、Docker/Kubernetes 执行后端；
- 流量捕获、请求响应证据、漏洞复核与审批；
- 资产图、探索图、扫描结果导入；
- Next.js 控制台。

因此这次不应该再采用“以 ARTEX 为主壳，再补一个 Go 后端”的旧方案。正确方向是：

```
Suncrow 单一控制面
  + 原生扫描任务模型
  + 常规 / 定时触发
  + 分布式扫描节点
  + 统一资产/观测/证据
  + AI 规划与复核闭环
```

### 1.2 当前扫描能力到底在哪

当前已经具备可运行的常规扫描、定时扫描、多节点执行、作业级资产差异、AI 闭环和 FOFA 资产源。

已有：

- `agent/scan_ingest.go` 能解析 `nmap-xml`、`nuclei-jsonl`、`httpx-jsonl`、`ffuf-json`；
- `agent/scan_ingest_tool.go` 提供 `ingest_scan_output` 工具；
- `agent/bbot_ingest*.go` 能导入 BBOT JSONL；
- `server/sync_scopesentry.go` 能通过 ScopeSentry MCP 拉取资产；
- `db/migrations/0034_asset_provenance.sql` 已落地资产来源明细和主来源冗余，资产详情可以查看来源时间线；
- `db/migrations/0036_scan_plane.sql` 已落地扫描模板、计划、作业、阶段、工作项、节点、引擎包、运行、观测和候选表；
- `db/migrations/0037_asset_enrichment.sql` 已落地 Web Server、CDN、JARM、TLS、标签、首次发现和 artifact 引用等资产增强字段；
- `scan/contracts.go` 已定义作业状态、租约、`ScanObservation` / `ScanResultBatch` / `WorkItem` 等领域契约；
- `scan/ingest` 已抽出可复用的结果解析包，`agent/scan_ingest.go` 保留 Agent 工具适配；
- `server/scan_schedule*.go` 提供独立于 Agent trigger 的扫描计划调度器，支持 cron、时区、错过策略、重叠策略和时间槽审计；
- `cmd/suncrow-scan-node` 与 `Dockerfile.scan-engine` 已落地本机/远程节点执行、租约领取、心跳、自清理和固定版本引擎镜像；
- 扫描节点可用 `egress` 标签声明出口（`direct` / `proxy-a` 等），控制面可通过 `SUNCROW_SCAN_REQUIRE_EGRESS=1` 拒绝无标签节点领取工作项，代理标签会向引擎容器注入 `HTTP(S)_PROXY`；节点页支持编辑标签；
- 节点心跳超时会写入离线事件并投递 `scan_node_offline` 通知，通知渠道可单独开关；
- `GET /api/scan/jobs`、`GET /api/scan/jobs/{id}` 及其阶段/工作项/观测/候选/artifact/差异接口已接入鉴权，列表带真实进度；差异接口按两个作业各自最新的标准化观测比较资产新增、变更和消失，并返回有界的字段级 before/after、变化字段列表，支持按变化类型和字段筛选；
- `GET /api/assets/{id}` 提供受鉴权的资产详情，`GET /api/assets/{id}/scan-history` 按资产 provenance 的 `scan_job:X/run:Y` 关联观测，资产详情可回到对应扫描作业和运行；
- 资产页支持 `unassigned=1` 未归属范围（可与 DSL 组合）、显式标签编辑、服务历史时间表和 HTTP/TLS 页签；企业列表可进入企业详情，查看资产计数、范围规则和最近扫描作业；作业差异支持全部/新增/变更/消失筛选、字段级变化摘要和按变化字段下钻；
- 服务/URL 观测会自动把 DNS 主机提升为子域名资产：FOFA、被动 URL（gau）、katana 和 httpx 发现的新主机不再只出现在服务页，子域名页与资产族计数保持一致；根域名和 IP 字面量不重复建行；
- 资产 DSL 已支持 `first_seen`、`last_seen` 日期比较和 `scan_job_id` 来源过滤，扫描历史查询可复用于资产筛选；
- `0075_asset_collection.sql` 已落地 `asset_dns_records`、`asset_certificates`、`asset_http_details`、`asset_services`、`asset_identities` 和 `asset_relationships`；`GET /api/assets/{id}/collection` 和资产详情“采集详情”页签可查看完整上下文；
- `0126_asset_collection_source_priority.sql` 统一来源冲突优先级：`asset_source_priority` 与 `asset_collection_source_priority` 同时约束 provenance 主来源、HTTP/DNS/证书/服务明细与资产摘要字段，低优先级外部索引（FOFA/Hunter/App Store/ICP/ScopeSentry）不会覆盖手工或直接扫描观测，同优先级保持后写更新；
- 资产健康度补充结构化采集覆盖率（HTTP 明细、DNS、证书、服务、身份归属、关系），HTTP 待探测/退避统计与 `ClaimHTTP` 的 live task 语义一致；结构化回填的 HTTP lane 只对仍关联未删除 task 的资产入队，并继续受 7 天冷却与单次上限约束；
- 资产补全新增 `identity` lane：IP 资产通过 Team Cymru DNS 获取 ASN/组织归属，不产生目标流量；DNS 额外采集 NS/MX/TXT/SOA/SRV/CAA，HTTP 采集跳转链、安全头、TLS 和证书；
- Agent 新增 `get_asset_context`，按 id/ids/DSL 返回资产、结构化 collection、provenance 和缺口，已绑定 planner/worker/mainagent/pentest/auto；
- 资产总览新增“回填结构化采集”：只选取旧摘要补全已完成、但新表为空的历史资产，按企业范围、单次上限 200 和 7 天冷却入队 DNS/HTTP/ASN 补全；
- `0076_asset_relationship_resolution.sql` 和关系解析器把 CNAME/跳转的 `to_key` 回填为真实 `to_asset_id`；目标资产晚于关系创建时，后续补全 tick 会自动补链；
- 域名资产的 `identity` lane 增加 RDAP/WHOIS：通过 rdap.org bootstrap 获取注册商、状态、注册/到期事件和 NS，落 `rdap`/`whois` 身份事实；RDAP 请求串行限速 1 次/秒，不向目标发流量；
- 根域名新增 `discovery` lane：Cert Spotter 证书透明度发现历史子域，HackerTarget 被动 DNS 补充历史解析地址；结果以 `ct` / `passive_dns` 独立来源写入资产库，不向目标发包，自动按周运行；
- 外部发现多源容错：Cert Spotter 失败时回退 crt.sh 证书透明度；配置 `SUNCROW_OTX_API_KEY` 后并行使用 AlienVault OTX 被动 DNS，同一主机可保留多个供应商 provenance；
- 资产入库拒绝 RFC 2544 占位地址（`198.18.0.0/15`，Clash/Surge fake-IP 默认段）：扫描结果不再写入伪 IP，子域和服务遇到占位解析时自动改用 `SUNCROW_DOH_RESOLVER`（默认阿里 DoH）回补真实地址；`0078_fake_resolver_repair.sql` 清理历史污染并重置受影响的 DNS/identity lane；
- 风险日历（`0081_risk_calendar.sql`、`db/risk_calendar.go`、`server/risk_intel.go`）：每 6 小时同步 CISA KEV、NVD 增量 CVE 和 FIRST EPSS，按 CPE/产品/版本指纹匹配资产；`GET /api/scan/risk-calendar` 返回月历聚合、当日情报/内部发现和未来 KEV 截止，`POST /api/scan/risk-calendar/sync` 支持手动同步；扫描分组新增风险日历页面，总览新增 7 日摘要卡。匹配结果仅作提示，不声称已验证利用；
- 作业、计划、模板、引擎包、节点、注册令牌和节点协议 API 已接入；
- 子域接管证据：DNS 补全会保存 CNAME 链、托管商指纹和最终目标 NXDOMAIN/NODATA 状态，
  资产详情可查看，`takeover-candidate` 可直接筛选；nuclei takeover 模板仍负责进一步验证；
- `scan_content` 与 `/scan/content` 已落地：字典和单文件 nuclei 模板可视化管理，
  工作流按 id 引用，节点按需下载并校验 SHA-256，引用中的内容禁止删除；
- 可信内容源已落地：管理员配置签名索引 URL 与 Ed25519 公钥，同步时验证索引签名和
  每个包的 SHA-256；已导入的 `slug@version` 不允许更换 digest，来源、许可证、
  `last_error` 和逐包状态可在“内容库 → 可信内容源”中查看；
- 内置内容包已扩充：Web 指纹 374 条自有规则 + 6,842 条 ScopeSentry 导入规则
  （独立 `scopesentry-bundled` 来源、AGPL-3.0、上游 commit 和许可证说明）；
  httpx 默认携带 8KB `body_preview`，导入规则支持标题/响应头/正文和嵌套 AND/OR；
  快速字典保持 309 / 216 条，另在扫描镜像构建期
  固定 SecLists commit 并校验 SHA-256，内置 20,000 行子域和 20,115 行目录 balanced 包；
  工作流使用 `wordlist_profile=small|balanced` 选择强度，新增 3 条 balanced 工作流；
- `create_scan_job`、`get_scan_status`、`list_scan_results` 三个 AI 工具已落地；
- `/scan/jobs`、`/scan/jobs/detail`、`/scan/schedules`、`/scan/nodes`、`/scan/workflows` 及独立 Scan 菜单已落地；
- `scripts/restore-drill.sh` 可把备份恢复到临时库并校验 migration head 与核心表行数；Compose 提供可选的本地 `registry:2` profile；
- `POST /api/scan/import` 支持 multipart 导入外部扫描结果，记录导入批次、items 和幂等结果，资产来源标记为 `import`；
- 跨作业候选去重：`scan_candidates.fingerprint` 按企业、资产、引擎、模板、类别、严重级别和 URL 路径归一，规范行持有唯一 `dedup_key`，重复行保留各自作业/观测历史并指向 `duplicate_of`；默认候选列表隐藏重复项，作业详情可切换显示；
- Agent 漏洞跨作业去重：`0085_finding_dedup.sql` 为 `findings` 增加 `fingerprint` / `dedup_key` / `duplicate_of`；指纹由漏洞类别、名称、严重级别、归一化资产集合和证据中的目标路径组成，不含 task_id；同一次漏洞在后续作业再次被 Agent 确认时保留自己的 task/node 历史并指向规范行。全局漏洞列表、统计、资产树和导出默认只计规范行，页面可切换到“重复项”；重复项不再重复触发漏洞通知；
- IPv6 扫描链路：`nmap` 对纯 IPv6 工作项自动加 `-6`，`naabu` 加 `-iv 6`；控制面在创建 port 扫描工作项时按 IPv4/IPv6 字面量拆批，避免 nmap 在同一进程里混跑两个地址族，`params.ip_version` 仍可由工作流显式覆盖；
- 流量资产桥：`POST /api/traffic/assets/import` 把录制代理捕获的主机和 HTTP 响应导入资产库，provenance 标记为 `traffic`；操作员显式选择企业，不会反向覆盖已有的显式归属；
- Hunter 资产源：`scan/hunter` 客户端、`/api/asset-sources/hunter/*` 配置/测试/搜索接口和资产同步页 Hunter Tab，复用 FOFA 的预览批次与按 run 导入管线，provenance 标记为 `hunter`；
- App Store 资产源：`scan/appstore` 调用免密钥的 iTunes Search API，按企业导入 iOS 应用并保存平台、开发者、版本、图标和商店链接；Android、小程序和鸿蒙可分别配置独立授权端点、API Key 和优先级（`0104_app_store_connectors.sql`），也可在同一 Tab 手动批量导入，provenance 标记为 `appstore`；
- 独立 ICP 数据源：`scan/icp` 支持运维配置的 HTTP 查询端点（`{domain}` 占位符、可选 Bearer Token），自动解析常见 JSON 字段并回填企业主域名的备案号；未配置供应商时可手动导入 `域名,ICP,单位` 记录；
- 本机扫描节点 token 文件在控制面容器重建后仍保持 `65532:65532 0400`，节点可以继续读取；
- HTTP 边缘指纹：httpx `-irh` 与 fingerprintx `responseHeaders` 复用现有响应，识别 CDN/WAF
  厂商、浏览器 challenge、`anycast-likely` 和触发信号；标签可直接用于资产筛选，完整证据落
  `extra.edge`，CNAME 预检只做厂商和 anycast-likely 补充，不单独推断 challenge；
- 多控制面协调（active-passive，`SUNCROW_CONTROL_PLANE_HA=1` 启用）：触发调度、扫描计划、FOFA 刷新、页面监控、风险情报、通知、LLM 配额、聊天桥、证据 GC、扫描 artifact GC 和截图/探测采集等后台单例角色，统一由一个 PostgreSQL session advisory lock 选出唯一活动实例；其余实例继续提供 HTTP API 并每 5 秒重试，持锁实例崩溃或数据库连接断开时锁自动释放并完成接管。默认不开启时仍由单实例本地运行全部角色。`GET /api/system/control-plane` 返回实例 ID、运行模式、leader 状态、持锁时间和角色列表。任务运行态仍在进程内，因此多实例部署需要粘性会话，这不是 active-active；
- `db/schema.sql` 已有资产、任务范围、漏洞、证据和任务图。

仍未落地（后续或可选）：

- 控制面 active-active（任务运行态外置、SSE 跨实例广播、无粘性会话）；
- 弱口令爆破暂缓（需要单独的授权门禁、限速/锁定保护和容器权限设计）；
- 采集插件分发已落地：管理员配置的签名 HTTPS 注册源、隔离目录、SystemAdmin 审核、撤销列表、
  版本切换和回滚（`0100_collection_plugin_registry.sql`），并支持注册源索引/撤销列表的内置定时同步
  （`0101_collection_plugin_source_sync.sql`）。不提供匿名公共市场，也不下载可执行代码；
- 大规模 DNS/端口 benchmark 已落地（`scripts/benchmark-scan-scale.sh`，本地合成环境；
  rustscan 2.4.1 已接入为可选端口引擎，默认链路仍是 naabu）；
- 内容质量门禁已落地：`scripts/audit-scan-content.sh` 覆盖 30 个指纹正样本、30 个良性页、
  全量合成召回和默认字典可用率/唯一率检查。

README 已同步为当前状态：核心扫描面、资产差异、历史视图、FOFA、截图、外部导入 API、运维演练和多控制面 active-passive 协调已落地，active-active 仍属于路线图。

### 1.3 推荐架构一句话

> **Suncrow 作为唯一控制面，AI 任务继续由 `suncrow-runner` 执行；新增独立的扫描调度器和扫描节点，扫描节点通过数据库租约领取工作项，在隔离容器里运行引擎，把类型化结果回传到 Suncrow 资产库和证据链。**

不要做三件事：

- 不把 ScopeSentry 作为运行时强依赖；
- 不做两套资产库的双向同步；
- 不把扫描调度塞进现有 `suncrow-runner` 的 `exec` 接口里，硬把它改造成分布式调度器。

### 1.4 常规扫描与定时扫描

扫描必须同时支持两种入口，但它们只共享执行模型，不共享两套实现：

- **常规扫描**：操作员立即创建并启动一个 `ScanJob`，只执行一次，`origin = manual`；
- **定时扫描**：操作员创建一个 `ScanSchedule`，调度器到期后生成 `ScanJob`，`origin = schedule`。

定时计划只负责“何时生成作业”，不负责“如何扫描”。作业一旦生成，后续的阶段、工作项、节点、限速、结果和证据链与常规扫描完全相同。这样不会出现两套引擎、两套结果表或两套 UI。

---

## 2. 当前代码基线

### 2.1 已有组件

| 组件 | 当前职责 | 关键代码 |
| --- | --- | --- |
| `cmd/suncrow` | API、认证、调度、Web UI 宿主 | `cmd/suncrow/main.go` |
| `cmd/suncrow-runner` | 带认证的容器执行代理 | `cmd/suncrow-runner/main.go` |
| `sandbox` | Docker/Kubernetes 后端、每任务 Worker、Egress Proxy、租约式执行 | `sandbox/docker.go`、`sandbox/kube.go`、`sandbox/policy.go` |
| `server.Engine` | Planner/Worker 主循环、暂停、恢复、删除屏障、并发队列 | `server/engine.go`、`server/goals.go` |
| `agent` | LLM 工具、扫描结果解析、资产写入、事实记录 | `agent/tools.go`、`agent/scan_ingest*.go` |
| `db` | 资产、任务、探索图、漏洞、证据、租约和迁移 | `db/schema.sql`、`db/migrations/` |
| `web` | Next.js 控制台 | `web/src/app/` |

### 2.2 现有执行链路

当前 AI Agent 的命令执行链路是：

```
Suncrow 控制面
  -> sandbox.Client
  -> POST /v1/tasks/{id}/exec
  -> suncrow-runner
  -> Docker/Kubernetes API
  -> suncrow-worker-<task-id>
  -> 每任务 Egress Proxy
  -> 目标
```

`sandbox/runner.go` 当前只暴露四个端点：

```
GET    /v1/health
POST   /v1/tasks/{id}/exec
POST   /v1/tasks/{id}/kill
DELETE /v1/tasks/{id}
```

这适合“一个 AI 任务执行一条命令”，不适合“一个扫描作业拆成上千个工作项，跨多台机器调度”。

还要区分两种“分布式”：

- **多容器**：一台机器上可以同时运行多个 AI 任务 Worker；当前已经支持；
- **多主机分布式**：多台机器注册为执行节点，由控制面统一调度；当前没有。

当前 `server.Engine` 的运行态（暂停、工作项占用、上下文取消、并发队列）主要保存在进程内，控制面本身仍按单实例设计。扫描节点可以先做成分布式；控制面高可用是另一个独立议题，不应和扫描调度混在一起。

### 2.3 当前扫描导入能做到什么

`ingest_scan_output` 不是扫描器，它只读取扫描器已经生成的文件：

| 格式 | 当前可落库的内容 | 限制 |
| --- | --- | --- |
| `nmap-xml` | IP、开放端口、服务资产、每个主机的 fact | 不负责启动 nmap |
| `httpx-jsonl` | HTTP 服务资产、标题、技术栈、fact | 不负责启动 httpx |
| `ffuf-json` | URL 服务资产、状态码、长度、fact | 不负责启动 ffuf |
| `nuclei-jsonl` | 每个结果的 fact；不自动创建 finding | 需要 AI 或人工复核 |
| BBOT JSONL | 按 `scope_distance` 分流的资产和 fact | 只导入，不调度 BBOT |

这条链路的优点是安全边界认真：

- 有 256 MiB 文件上限；
- 单文件最多 50,000 条资产/事实；
- JSONL 行有大小限制；
- 会拒绝路径穿越、符号链接和硬链接；
- 目标返回的标题、banner、template 名称等只作为引用字符串，不直接当指令；
- nuclei 结果不会被直接当成漏洞。

这些规则应保留，并在原生扫描面里复用。

### 2.4 当前资产同步与 ScopeSentry 的关系

`server/sync_scopesentry.go` 已经实现了 ScopeSentry MCP 资产拉取：

- 通过 MCP 调用 `list_projects_data`、`list_tasks`、`list_assets`；
- 按 project 或 task 拉取；
- 支持 `subdomain`、`app`、`service`；
- 每种类型最多 5,000 条；
- 导入后写入 Suncrow 的 company / asset 表；
- ScopeSentry 导入的 scope 标记为“非操作员批准”，不会自动放开 Worker 出站。

这是一条**可选的数据导入连接器**，不是 Suncrow 原生扫描能力。

目标架构中：

- 它继续作为迁移期和兼容期的数据源；
- 原生扫描结果直接进入 Suncrow 资产库；
- 不做 Suncrow -> ScopeSentry 的反向同步；
- 不把 ScopeSentry 的可用性作为 Suncrow 扫描的前置条件。

### 2.5 FOFA 资产源

FOFA 已作为“外部资产索引”接入，不是扫描引擎，也不是授权来源。当前已落地：

- `0041_asset_sources.sql` 的 `asset_source_configs`、`asset_source_queries`、`asset_source_runs` 和 `asset_source_run_items`；
- 控制面 `scan/fofa` 客户端，支持 `/api/v1/info/my`、`/api/v1/search/all`、服务端 `qbase64`、字段白名单、分页/条数上限和 `full`；
- `db/asset_sources.go` 的加密凭据、查询 CRUD、预览批次、按 `run_id` 导入和累计导入计数；
- `server/asset_sources_api.go` 的 status/config/test/search/import/queries/runs API；
- 资产同步页 FOFA Tab，与 ScopeSentry 并列；导入后可创建 `target_source = fofa` 的 draft ScanJob；
- 导入必须提交 `confirm_authorized=true`，不会自动写企业 scope、不会创建 finding、不会更新既有资产的 `last_seen`；
- provenance 记录 `source_kind = fofa`、`source_ref = fofa:run:<id>`、FOFA 索引时间和查询元数据。

`0071_asset_source_advanced.sql` 进一步补齐了 FOFA 的运营能力：

- **多账户池**：`asset_source_accounts` 保存多个 FOFA 账户，按 `priority` 降序、同优先级按最久未使用选择；旧的单 Key 配置在首次读取时自动迁移为账户；
- **月度预算**：`asset_source_account_usage` 按月累计查询次数与 FOFA 点数。查询次数是硬限制，预算耗尽的账户会被跳过；全部账户耗尽返回 `429`；
- **短 TTL 缓存**：`asset_source_query_cache` 以查询、字段、页码、每页条数和 `full` 为键缓存分页结果，命中缓存不消耗 FOFA API 查询；
- **定时刷新**：`asset_source_refresh_plans` 保存目标企业、查询、间隔、自动导入和授权确认；后台调度器每 30 秒领取到期计划，最多并发 2 个；
- **运行归因**：`asset_source_runs` 记录 `account_id`、`refresh_plan_id`、`api_query_count`、`cached_page_count`、`cache_hit` 和 `origin`；
- **API**：账户、刷新计划和过期缓存清理接口挂在 `/api/asset-sources/fofa/*` 下，资产同步页的 FOFA Tab 已提供账户池、缓存开关和定时刷新管理。

`0072_asset_source_diffs.sql` 增加了按刷新计划保存的跨批次差异：

- 每个成功 run 与同一计划的上一次成功 run 比较，按 FOFA `external_id` 对齐，缺失时回退到 host/IP/port；
- 差异分为 added、removed、changed，`observed_at` 不参与比较，避免 FOFA 每次刷新时间变化导致整批误报；
- 计数精确，样本每个分组最多保存 100 条；`asset_source_refresh_plans` 冗余保存最近一次差异计数，列表页无需展开即可展示；
- `GET /api/asset-sources/fofa/diffs/{id}` 返回差异详情；资产同步页的计划卡片可打开差异弹窗；
- 只有后台定时刷新会在存在非基线变化时写入 `asset_source_diff` 通知事件；手动 `run-now` 只记录差异，不主动推送。通知渠道需显式开启 `on_asset_source_diff`。
- 定时刷新失败会写入 `asset_source_refresh_failed` 事件，按“计划 + 错误摘要 + UTC 日期”去重，避免同一错误每个刷新周期重复轰炸；渠道需显式开启 `on_asset_source_refresh_failed`。

点数预算按 FOFA 实际返回的 `consumed_fpoint` 累计，无法在查询前精确预知单页消耗，因此点数预算可能出现一页级误差；查询次数预算不受此影响。自动范围批准仍未实现：导入不会自动写企业 scope、不会创建 finding，也不会更新既有资产的 `last_seen`。FOFA 的 API Key、查询额度和商业条款由部署方自行提供和承担，不能内置公共 Key。

### 2.5.1 结构化资产采集与 Agent 上下文

`0075_asset_collection.sql` 把“资产摘要”扩展为可被 Agent 直接消费的结构化上下文：

- **DNS**：A/AAAA/CNAME/NS/MX/TXT/SOA/SRV/CAA，保留 TTL、来源、首次/最后发现；CNAME 同时落 `cname_to` 关系；
- **证书**：SHA-256 指纹、Subject、Issuer、SAN、有效期和证书链，可按指纹/签发者查询；
- **HTTP**：请求 URL、最终 URL、状态码、Content-Type、Server、完整响应头、跳转链、安全响应头、TLS 和响应体 SHA-256；
- **服务**：IP、端口、协议、服务名、产品、版本、CPE、banner、OS，和资产行上的端口摘要并存；
- **归属与关系**：ASN、RDAP/WHOIS、云和组织的身份事实，以及 `cname_to` / `redirects_to` 等资产边；
- **补全 lane**：`dns` / `http` / `identity` / `discovery` / `screenshot` 分别记录状态、重试和错误，支持手动补全和后台自动补全；
- **Agent 读取**：`get_asset_context` 支持 `id` / `ids` / `dsl`，返回资产、collection、provenance 和 gaps，默认限制 5 个资产、最多 20 个，避免一次把整库塞进上下文。

TLS 与证书只在直连 pinned dialer（`intercept.GateOn`）时采集。经过 recording proxy 时 TLS 会被重签，落库的将是代理 CA 证书而不是目标证书，因此该路径只记录 HTTP 明细，不写证书和 TLS 字段。ASN 查询使用 Team Cymru 的 DNS 接口，不需要 API Key，也不向目标发送流量。根域名的 `discovery` lane 只访问 Cert Spotter 证书透明度和 HackerTarget 被动 DNS，结果以 `ct` / `passive_dns` 独立 provenance 写入，不向目标发包；`SUNCROW_CERTSPOTTER_TOKEN` 可选，用于提高 Cert Spotter 配额。

### 2.5.2 Hunter 资产源

`0084_hunter_asset_source.sql` 把 `asset_source_configs` / `asset_source_queries` / `asset_source_runs` 的 `source` 约束扩到 `('fofa','hunter')`，允许第二个搜索型连接器复用同一套预览批次和按 `run_id` 导入管线。

- **客户端**：`scan/hunter` 调用 `/openApi/search`，查询语句按 Hunter 要求做 base64，返回行归一为 `fofa.Item`（host/domain/ip/port/protocol/title/server/observed_at），因此不需要第二套资产行契约；
- **控制面 API**：`GET /api/asset-sources/hunter/status`、`PUT .../config`、`POST .../test`、`POST .../search`；搜索接口一次返回预览批次（run + items），可带 `import=true` 直接导入，导入仍要求 `confirm_authorized=true`；
- **provenance**：`source_kind = hunter`、`source_ref = hunter:run:<id>`，优先级低于 FOFA、高于 ScopeSentry，不会把外部索引时间当成 Suncrow 的直接观测时间；
- **边界**：与 FOFA 一样，不自动写企业 scope、不创建 finding、不更新既有资产的 `last_seen`；API Key 由部署方自行提供。

### 2.5.3 流量资产桥、端点参数抽取、候选去重与漏洞去重

录制代理已经保存了主机、URL 和状态码，但此前这些数据不会进入资产库。`POST /api/traffic/assets/import` 把它们桥接进来：

- **主机**：IP 走 `UpsertIP`，域名先补根域再走 `UpsertSubdomain`；RFC 2544 占位地址直接跳过；
- **服务**：每条捕获 URL 走 `UpsertHTTPService`，保留状态码；单次导入默认最多 500 个主机、每主机 50 条服务，响应里的 `truncated` 会提示被截断；
- **端点**：`include_endpoints`（默认开启）把捕获 URL 按「方法 + 路径模板」归并，`/users/42` 与 `/users/43` 合并为 `/users/{id}`，查询串不进入端点主键；
- **参数**：查询参数从 URL 提取，表单、JSON 和多部分表单从请求体提取；同名参数按 `(location, name)` 合并，疑似口令、Token、Cookie、签名等值写为 `***`，单端点最多保留 200 个参数；
- **分析入口**：端点与参数直接进入资产库，资产页按 `endpoint` 过滤即可得到带参数的入口清单，并可复制到扫描作业目标；把资产库端点自动展开为作业范围仍属后续项，当前不额外维护一张脱离作业的候选表；
- **归属**：操作员显式选择企业，导入后在同一事务里写 `company_source = 'explicit'`；已有其他显式归属不会被覆盖；
- **provenance**：`source_kind = traffic`、`source_ref = traffic:capture`、`engine = mitmproxy`，优先级 70，低于原生扫描、高于 Agent。

跨作业去重解决同一模板在每个作业重复出现的问题：`0082_scan_candidate_dedup.sql` 增加 `fingerprint`、`dedup_key` 和 `duplicate_of`。指纹由企业、资产、引擎、模板、类别、严重级别、URL 路径和标题归一后哈希；查询参数和 fragment 会被丢弃，避免同一问题因参数不同被拆成多条。规范行持有唯一 `dedup_key`，重复行保留自己的 `job_id` / `observation_id` 并指向规范行。默认候选列表只显示规范行，API 传 `include_duplicates=1` 或作业详情打开“重复项”后可见全部。

Agent 确认的漏洞也按同一原则去重：`0085_finding_dedup.sql` 让 `findings` 拥有 `fingerprint`、唯一的 `dedup_key` 和 `duplicate_of`。指纹不包含 task_id，而是由 `vulnclass + name + severity + 归一化 asset_ids + 证据中的 URL host/path` 组成；无资产锚点的 finding 才把 task_id 纳入指纹，避免把无关任务合并。重复 finding 仍保留自己的 task/node 行，列表和统计默认不重复计数；API 传 `include_duplicates=1` 或页面打开“重复项”后可见，重复项不会再触发一次漏洞通知。

### 2.5.4 UDP 扫描与 NSE 安全脚本

naabu 2.3.5 只支持 SYN/CONNECT TCP，没有 UDP 模式，因此 UDP 端口发现直接由 nmap 承担：

- 新增内置工作流 `udp-surface`：`nmap -sU --top-ports 50 -sV`，并把常用的 `dns-nsid`、`ntp-info`、`snmp-info` 作为安全 NSE 脚本；
- 新增内置工作流 `port-nse`：naabu 扫描 TCP top-1000 后，nmap 做服务识别并运行 HTTP/TLS 安全脚本；
- nmap 阶段参数支持 `protocol: tcp | udp | both`、`ports`、`top_ports`、`version_intensity`、`nse_safe`、`nse_scripts`、`nse_timeout`；
- `open_ports` 条目增加 `protocol`，合并键从 `port` 改为 `(port, protocol)`，TCP 53 和 UDP 53 不再互相覆盖；nmap 的端口提示也按当前阶段协议过滤；
- NSE 只允许非侵入式脚本：内置 safe 预设之外，`nse_scripts` 必须是合法的脚本名，`brute`、`exploit`、`dos`、`fuzzer`、`intrusive`、`malware`、`vuln`、`auth`、`external` 等类别直接拒绝；脚本默认 60 秒超时；
- UDP 扫描需要读取 ICMP 错误，因此只有 nmap UDP 工作项会单独获得 `NET_RAW` 并以 uid 0 运行；容器仍然是只读根文件系统、其余 capability 全部丢弃，并保留内存/CPU/PID 限制。其余引擎继续使用无特权配置。
- UDP 不经过只支持 TCP 的 egress/tunnel；UDP 作业要求扫描节点具备到目标的直连网络路径，现有远程出口代理不会转发 UDP。

### 2.6 当前容器镜像的真实差异

这里有一个必须说清楚的问题：

- 主 `Dockerfile` 安装了 `subfinder`、`httpx`、`katana`、`ffuf`、`nuclei`、BBOT 等侦察工具；
- `Dockerfile.worker` 当前只安装了 Bash、curl、DNS 工具、Git、jq、Nmap、Python 等；
- 在 `SUNCROW_SANDBOX=required` 时，Agent 的 Bash 实际运行在 Worker 容器里；
- 所以不能把“主镜像里有这些工具”直接等同于“沙箱 Worker 里能运行这些工具”。

原生扫描面上线前必须解决这个镜像契约问题，否则 LLM 让 Worker 执行 `subfinder`、`httpx`、`nuclei` 时会失败。

建议把两类镜像分开：

- `suncrow-worker`：保留为交互式验证环境，提供 Bash、curl、nmap、Python 等基础能力；
- `suncrow-scan-engine`：提供固定版本的批量扫描工具链，只由扫描节点启动。

AI 需要批量侦察时调用 `create_scan_job`，不要在 Worker 里让模型自由拼扫描命令。这样既减少镜像攻击面，也避免把扫描调度责任交给 LLM。

### 2.7 现有调度器不能直接承载扫描计划

当前 `server/scheduler.go` 是 Agent 触发器调度器：

- 每 5 秒 tick 一次；
- `step()` 在 `len(triggers) == 0` 时提前返回；
- `fireIntervals()` 只有秒级 `interval_sec`，没有 cron、时区、错过策略和重叠策略；
- `agent_triggers` 是 Agent 会话触发模型，不是扫描作业模型。

因此扫描计划必须使用独立的 `ScanScheduleScheduler`。如果直接在现有 tick 里追加逻辑，至少会踩到两个问题：没有 Agent trigger 时扫描计划被提前返回跳过；以及两种触发语义混在同一张表里，后续无法正确审计。

---

## 3. 缺口拆解

| 能力 | 当前状态 | 需要新增 |
| --- | --- | --- |
| 扫描结果解析 | 已有 | 抽成可复用的 `scan/ingest` 包 |
| 扫描任务 | 无 | `ScanJob`、`ScanStep`、`ScanWorkItem` |
| 定时扫描 | 无 | `ScanSchedule`、cron 调度、错过和重叠策略 |
| 扫描模板 | 无 | `scan_profiles`，按阶段和引擎参数组织 |
| 引擎版本 | 无 | `scan_engine_packs`，镜像 digest 和输出契约 |
| 单机执行 | 有 AI 任务 Worker | 扫描引擎容器和扫描节点 |
| 多主机执行 | 无 | 节点注册、心跳、租约、回收 |
| 结果幂等 | 部分有 | 批次 ID、结果 hash、`lease_epoch` |
| 资产观测历史 | 只有资产当前态和 `last_seen` | `scan_observations` |
| 扫描到 AI 回流 | 只有工具调用和手工导入 | 扫描摘要、候选、任务 hint |
| 扫描到漏洞 | 只有 `report_finding` | 验证队列，不自动把扫描命中当漏洞 |
| 分布式限速 | 无 | 作业级/目标级令牌桶和节点配额 |
| FOFA 资产搜索 | 无 | 数据源配置、查询预览、导入、来源追踪和目标授权确认 |

---

## 4. 目标架构

### 4.1 总体图

```
                         ┌────────────────────────────────────┐
                         │      External Asset Sources        │
                         │      FOFA / ScopeSentry            │
                         └───────────────┬────────────────────┘
                                         │ search / import
                         ┌───────────────▼────────────────────┐
                         │            Suncrow Panel           │
                         │  UI / Auth / API / Policy / AI     │
                         │  Tasks / Assets / Findings / Audit │
                         └───────────────┬────────────────────┘
                                         │
                         ┌───────────────▼────────────────────┐
                         │        Scan Coordinator            │
                         │  ScanSchedule → ScanJob / Step     │
                         │  ScanWorkItem / lease / result     │
                         │  retry / rate / artifact / result  │
                         └───────────────┬────────────────────┘
                                         │
                         ┌───────────────▼────────────────────┐
                         │           PostgreSQL 16            │
                         │  business truth + lease queue      │
                         └───────▲───────────────────▲────────┘
                                 │                   │
                    outbound     │                   │  outbound
                    HTTPS        │                   │  HTTPS
                         ┌───────┴───────┐   ┌───────┴───────┐
                         │ Scan Node A   │   │ Scan Node B   │
                         │ Docker/K8s    │   │ Docker/K8s    │
                         └───────┬───────┘   └───────┬───────┘
                                 │                   │
                         ┌───────▼───────┐   ┌───────▼───────┐
                         │ Engine Pod /  │   │ Engine Pod /  │
                         │ Container     │   │ Container     │
                         └───────┬───────┘   └───────┬───────┘
                                 │                   │
                         ┌───────▼───────┐   ┌───────▼───────┐
                         │ Egress Proxy  │   │ Egress Proxy  │
                         └───────┬───────┘   └───────┬───────┘
                                 └─────────┬─────────┘
                                           ▼
                                         Target
```

### 4.2 为什么不直接把扫描塞进现有 Runner

现有 `suncrow-runner` 的设计目标很窄，优势是安全：

- 只有它有 Docker Socket；
- 控制面只通过 Runner 下发 `exec`；
- 每任务一个 Worker 容器；
- 每任务一个 Egress Proxy；
- 命令有超时、进程组清理和内核级 kill。

如果直接把它改成扫描调度器，会混淆两套生命周期：

- AI 任务生命周期：一个任务、一个工作目录、一个对话、多个意图；
- 扫描作业生命周期：一个作业、多个阶段、大量工作项、多个节点、租约和重试。

推荐做法：

- 保留 `suncrow-runner` 服务 AI 命令执行；
- 新增 `cmd/suncrow-scan-node`；
- 复用 `sandbox` 里的容器安全参数、网络策略、Egress Proxy 和 kill 逻辑；
- 扫描节点不接触 PostgreSQL 凭据，只通过控制面 API 领取任务和回传结果。

### 4.3 单机 MVP 也走同一套模型

第一阶段不要求用户先部署远程节点。控制面所在主机自带一个“本机默认扫描节点”：

- 它和远程节点使用同一套 `ScanWorkItem`、租约、心跳和结果协议；
- 它在控制面启动时自动注册节点记录和 token，不需要用户生成注册令牌；默认 Compose 已提供
  `suncrow-scan-node` 服务（`scan` profile），启用时需设置扫描引擎镜像变量和 Docker Socket 的 GID；
- 它在节点列表里固定排第一，标记为“本机”；
- 默认扫描优先走本机节点，远程节点是后续扩容，不是前置条件；
- 单机默认作业放置策略是 `local_only`；只有操作员显式开启后，远程节点才可能领取工作项；
- 本机节点可以禁用或重启，但不能像远程节点一样删除；
- 本机节点和控制面共享主机资源，因此默认并发要保守，避免扫描把 UI、数据库和 AI 任务拖死。

```text
单机默认部署
┌──────────────────────────────────────────────┐
│ 控制面主机                                    │
│  Suncrow API / Scheduler / Assets / AI       │
│  └─ Local Scan Node（builtin，不可删除）       │
│       └─ Engine Containers                   │
└──────────────────────────────────────────────┘

需要扩容时，再显式接入远程扩展节点
┌──────────────────────────────────────────────┐
│ Remote Scan Node A ─┐                        │
│ Remote Scan Node B ─┼─▶ 同一工作项队列/租约   │
│ Remote Scan Node C ─┘                        │
└──────────────────────────────────────────────┘
```

这样单机部署不需要“远程节点接入流程”；在启动本机节点进程/容器后即可扫描，后续加节点不需要重写协议，只是多注册几个远程 Node。

本机节点应是控制面同机的独立服务或独立容器，不是把扫描循环塞进 API 进程。单机 Compose 中不把容器运行时 Socket 挂给主控制面容器，只挂给 `suncrow-scan-node`；优先使用 rootless Podman，使用 Docker Socket 时必须把本机节点视为高权限组件。

---

## 5. 扫描领域模型

### 5.1 核心实体

已落地迁移 `db/migrations/0036_scan_plane.sql`，包含以下表。

#### `scan_profiles`

```sql
CREATE TABLE scan_profiles (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    version         INTEGER NOT NULL DEFAULT 1,
    description     TEXT NOT NULL DEFAULT '',
    definition      JSONB NOT NULL,
    enabled         BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (name, version)
);
```

`definition` 保存结构化的阶段、引擎、依赖和限制，不保存可执行的任意 shell。模板更新应产生新版本，不要让正在运行的作业读取变化中的定义。

#### `scan_schedules`

```sql
CREATE TABLE scan_schedules (
    id                  BIGSERIAL PRIMARY KEY,
    name                TEXT NOT NULL,
    profile_id          BIGINT NOT NULL REFERENCES scan_profiles(id) ON DELETE RESTRICT,
    company_id          BIGINT REFERENCES companies(id) ON DELETE SET NULL,
    scope               JSONB NOT NULL DEFAULT '{}',
    node_placement      TEXT NOT NULL DEFAULT 'local_only'
                        CHECK (node_placement IN ('local_only','local_first','auto','pinned')),
    pinned_node_id      BIGINT,
    allow_remote_overflow BOOLEAN NOT NULL DEFAULT false,
    cron_expr           TEXT NOT NULL,
    timezone            TEXT NOT NULL DEFAULT 'Asia/Shanghai',
    enabled             BOOLEAN NOT NULL DEFAULT true,
    next_run_at         TIMESTAMPTZ,
    last_run_at         TIMESTAMPTZ,
    grace_seconds       INTEGER NOT NULL DEFAULT 120
                        CHECK (grace_seconds >= 0),
    missed_policy       TEXT NOT NULL DEFAULT 'skip'
                        CHECK (missed_policy IN ('skip','catch_up_once')),
    overlap_policy      TEXT NOT NULL DEFAULT 'skip'
                        CHECK (overlap_policy IN ('skip','queue_one')),
    max_runtime_seconds INTEGER NOT NULL DEFAULT 0,
    created_by          TEXT NOT NULL DEFAULT '',
    updated_by          TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at          TIMESTAMPTZ,
    CHECK ((node_placement = 'pinned') = (pinned_node_id IS NOT NULL)),
    CHECK (allow_remote_overflow = false OR node_placement = 'local_first')
);

CREATE INDEX idx_scan_schedules_due
    ON scan_schedules (next_run_at)
    WHERE enabled AND deleted_at IS NULL;
```

`scope` 是计划的目标定义，不是永久授权。每次生成作业时仍要校验它是否落在当前 operator-approved scope 内，并把解析后的范围写入 `scan_jobs.scope_snapshot`。

计划也保存自己的放置策略。生成作业时复制 `node_placement`、`pinned_node_id` 和 `allow_remote_overflow`；修改计划只影响后续生成的作业，不改变已经创建的作业。

计划使用软删除。`DELETE /api/scan/schedules/{id}` 设置 `deleted_at` 并停止调度，保留执行历史；只有运维清理任务才允许硬删除。

`last_run_at` 表示最近一次成功生成作业的实际时间；计划中的“计划时间”以 `scan_schedule_runs.scheduled_for` 为准，两者不要混用。

#### `scan_jobs`

```sql
CREATE TABLE scan_jobs (
    id              BIGSERIAL PRIMARY KEY,
    task_id         BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
    company_id      BIGINT REFERENCES companies(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    profile_id      BIGINT REFERENCES scan_profiles(id) ON DELETE SET NULL,
    status          TEXT NOT NULL DEFAULT 'draft',
    origin          TEXT NOT NULL DEFAULT 'manual'
                    CHECK (origin IN ('manual','schedule')),
    target_source   TEXT NOT NULL DEFAULT 'manual'
                    CHECK (target_source IN ('manual','asset_library','fofa','scopesentry','ai')),
    target_source_ref JSONB NOT NULL DEFAULT '{}',
    schedule_id     BIGINT REFERENCES scan_schedules(id) ON DELETE SET NULL,
    scheduled_for   TIMESTAMPTZ,
    scope_snapshot  JSONB NOT NULL DEFAULT '{}',
    node_placement  TEXT NOT NULL DEFAULT 'local_only'
                    CHECK (node_placement IN ('local_only','local_first','auto','pinned')),
    pinned_node_id  BIGINT,
    allow_remote_overflow BOOLEAN NOT NULL DEFAULT false,
    options         JSONB NOT NULL DEFAULT '{}',
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at      TIMESTAMPTZ,
    finished_at     TIMESTAMPTZ,
    error           TEXT NOT NULL DEFAULT '',
    CHECK (origin = 'manual' OR (schedule_id IS NOT NULL AND scheduled_for IS NOT NULL)),
    CHECK ((node_placement = 'pinned') = (pinned_node_id IS NOT NULL)),
    CHECK (allow_remote_overflow = false OR node_placement = 'local_first')
);

CREATE UNIQUE INDEX uq_scan_job_schedule_slot
    ON scan_jobs (schedule_id, scheduled_for)
    WHERE schedule_id IS NOT NULL AND scheduled_for IS NOT NULL;
```

关键点：

- `task_id` 可为空：支持独立扫描作业；
- `origin = manual` 表示常规扫描；“立即运行计划”仍然生成常规扫描，但可带 `schedule_id` 作为审计来源；
- `origin = schedule` 必须带 `schedule_id` 和 `scheduled_for`，时间槽表示计划真正到期的时间，不是实际创建时间；
- `target_source` 表示目标从哪里来，和 `origin` 的触发方式分开；从 FOFA 选择目标后创建的手动作业仍是 `origin = manual`，但 `target_source = fofa`；
- `target_source_ref` 只保存查询 ID、查询摘要和导入批次等引用，不保存 FOFA Key 或完整原始响应；
- `scope_snapshot` 是作业启动时的授权范围快照，后续公司范围变化不能悄悄扩大已启动作业；
- `node_placement` 在创建作业时显式落库，默认 `local_only`；不能靠“哪个节点先领取”临时决定；
- `pinned_node_id` 只在 `node_placement = 'pinned'` 时填写，服务端还要校验节点存在、在线且具备所需能力；
- `allow_remote_overflow` 只对 `local_first` 有意义，默认关闭；开启后也必须经过能力、Egress、租约和并发检查；
- `profile_id` 指向扫描模板，不在作业里保存任意 shell；
- `status` 由服务端白名单校验，不用无约束文本。

唯一索引 `uq_scan_job_schedule_slot` 解决的是调度器崩溃重启后的重复生成问题。即使两个控制面实例同时处理同一个计划，数据库也只会允许一个作业占用该时间槽。

#### `scan_schedule_runs`

```sql
CREATE TABLE scan_schedule_runs (
    id            BIGSERIAL PRIMARY KEY,
    schedule_id   BIGINT NOT NULL REFERENCES scan_schedules(id) ON DELETE CASCADE,
    scheduled_for TIMESTAMPTZ NOT NULL,
    state         TEXT NOT NULL
                  CHECK (state IN ('fired','skipped_overlap','skipped_missed','blocked_scope','failed')),
    job_id        BIGINT REFERENCES scan_jobs(id) ON DELETE SET NULL,
    reason        TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (schedule_id, scheduled_for)
);
```

这张表是“计划发生过什么”的审计事实源：

- `fired`：生成了作业；
- `skipped_overlap`：上一轮仍活跃，按重叠策略跳过；
- `skipped_missed`：服务停机或调度延迟超过宽限，按错过策略跳过；
- `blocked_scope`：目标已不在当前授权范围内，拒绝生成作业；
- `failed`：计划本身或作业生成失败。

删除计划不删除历史 `scan_jobs`。`scan_schedule_runs` 随计划硬删除，但已生成作业的 `schedule_id` 会被置空，作业本身和证据仍保留；正常业务删除走软删除，因此审计历史仍可查询。

#### `scan_steps`

```sql
CREATE TABLE scan_steps (
    id          BIGSERIAL PRIMARY KEY,
    job_id      BIGINT NOT NULL REFERENCES scan_jobs(id) ON DELETE CASCADE,
    stage       TEXT NOT NULL,
    ordinal     INTEGER NOT NULL,
    state       TEXT NOT NULL DEFAULT 'pending',
    depends_on  BIGINT[] NOT NULL DEFAULT '{}',
    config      JSONB NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

`stage` 只是展示和统计维度，真正的依赖关系以 `depends_on` 为准。不要把阶段顺序写死在代码里，否则以后无法调整流水线。

#### `scan_work_items`

```sql
CREATE TABLE scan_work_items (
    id              BIGSERIAL PRIMARY KEY,
    job_id          BIGINT NOT NULL REFERENCES scan_jobs(id) ON DELETE CASCADE,
    step_id         BIGINT NOT NULL REFERENCES scan_steps(id) ON DELETE CASCADE,
    engine          TEXT NOT NULL,
    input_key       TEXT NOT NULL,
    inputs          JSONB NOT NULL DEFAULT '{}',
    params          JSONB NOT NULL DEFAULT '{}',
    state           TEXT NOT NULL DEFAULT 'pending',
    priority        INTEGER NOT NULL DEFAULT 0,
    attempt         INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 3,
    not_before      TIMESTAMPTZ,
    lease_node_id   BIGINT,
    lease_instance_id TEXT NOT NULL DEFAULT '',
    lease_epoch     BIGINT NOT NULL DEFAULT 0,
    lease_expires_at TIMESTAMPTZ,
    heartbeat_at    TIMESTAMPTZ,
    result_summary  JSONB NOT NULL DEFAULT '{}',
    error           TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

建议索引：

```sql
CREATE INDEX idx_scan_work_claim
    ON scan_work_items (state, not_before, priority DESC, id)
    WHERE state = 'pending';

CREATE INDEX idx_scan_work_lease
    ON scan_work_items (lease_expires_at)
    WHERE state IN ('leased', 'running');

CREATE UNIQUE INDEX uq_scan_work_input
    ON scan_work_items (job_id, step_id, engine, input_key);
```

#### `scan_nodes`

```sql
CREATE TABLE scan_nodes (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    kind            TEXT NOT NULL DEFAULT 'remote'
                    CHECK (kind IN ('local','remote')),
    managed_by      TEXT NOT NULL DEFAULT 'token'
                    CHECK (managed_by IN ('builtin','token')),
    deletable       BOOLEAN NOT NULL DEFAULT true,
    desired_state   TEXT NOT NULL DEFAULT 'active'
                    CHECK (desired_state IN ('active','draining','maintenance','disabled')),
    status          TEXT NOT NULL DEFAULT 'unknown'
                    CHECK (status IN ('unknown','online','degraded','offline')),
    instance_id     TEXT NOT NULL DEFAULT '',
    priority        INTEGER NOT NULL DEFAULT 100,
    token_hash      TEXT NOT NULL,
    token_revoked_at TIMESTAMPTZ,
    capabilities    JSONB NOT NULL DEFAULT '{}',
    max_concurrency INTEGER NOT NULL DEFAULT 1,
    labels          JSONB NOT NULL DEFAULT '{}',
    version         TEXT NOT NULL DEFAULT '',
    registered_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_heartbeat  TIMESTAMPTZ,
    last_error      TEXT NOT NULL DEFAULT '',
    last_error_at   TIMESTAMPTZ,
    disabled_at     TIMESTAMPTZ,
    drained_at      TIMESTAMPTZ,
    deleted_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (kind = 'local' AND managed_by = 'builtin' AND deletable = false)
        OR (kind = 'remote' AND managed_by = 'token')
    ),
    CHECK (kind = 'remote' OR deleted_at IS NULL)
);

CREATE UNIQUE INDEX uq_scan_nodes_local
    ON scan_nodes (kind)
    WHERE kind = 'local';

-- scan_jobs 先于 scan_nodes 创建，因此外键在这里补齐。
ALTER TABLE scan_jobs
    ADD CONSTRAINT fk_scan_jobs_pinned_node
    FOREIGN KEY (pinned_node_id) REFERENCES scan_nodes(id) ON DELETE RESTRICT;

ALTER TABLE scan_schedules
    ADD CONSTRAINT fk_scan_schedules_pinned_node
    FOREIGN KEY (pinned_node_id) REFERENCES scan_nodes(id) ON DELETE RESTRICT;

ALTER TABLE scan_work_items
    ADD CONSTRAINT fk_scan_work_lease_node
    FOREIGN KEY (lease_node_id) REFERENCES scan_nodes(id) ON DELETE SET NULL;
```

`kind = local` 的是控制面自带的本机节点，`managed_by = builtin`、`deletable = false`；远程扩展节点使用 `kind = remote`、`managed_by = token`。`priority` 只用于默认放置策略的排序，不替代租约和并发检查。

节点生命周期事件是追加写入的审计记录，不靠覆盖 `status` 字段来猜历史：

```sql
CREATE TABLE scan_node_events (
    id          BIGSERIAL PRIMARY KEY,
    node_id     BIGINT NOT NULL REFERENCES scan_nodes(id) ON DELETE CASCADE,
    event       TEXT NOT NULL
                CHECK (event IN (
                    'registered','heartbeat_timeout','recovered','self_fenced','instance_superseded',
                    'drain_started','drained','maintenance_started','maintenance_finished',
                    'disabled','enabled','lease_expired','orphan_cleaned',
                    'stale_result_rejected','token_rotated','decommissioned'
                )),
    reason      TEXT NOT NULL DEFAULT '',
    payload     JSONB NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_scan_node_events_node_time
    ON scan_node_events (node_id, created_at DESC);
```

事件表只追加，不覆盖历史；节点当前状态由 `scan_nodes` 维护，但离线原因、回收和清理过程必须从事件表可追溯。

节点能力至少包括（下例是一台远程专用节点，本机节点默认并发更低）：

```json
{
  "arch": "amd64",
  "runtime": "docker",
  "engines": ["subfinder", "httpx", "naabu", "nuclei", "ffuf", "katana"],
  "cpu": 8,
  "memory_mb": 16384,
  "max_concurrency": 4
}
```

#### `scan_node_registration_tokens`

快速部署不使用长期共享密钥，而是由操作员生成短时、单次使用的注册令牌：

```sql
CREATE TABLE scan_node_registration_tokens (
    id              BIGSERIAL PRIMARY KEY,
    token_hash      TEXT NOT NULL UNIQUE,
    name_hint       TEXT NOT NULL DEFAULT '',
    labels          JSONB NOT NULL DEFAULT '{}',
    max_uses        INTEGER NOT NULL DEFAULT 1,
    used_count      INTEGER NOT NULL DEFAULT 0,
    expires_at      TIMESTAMPTZ NOT NULL,
    revoked_at      TIMESTAMPTZ,
    created_by      BIGINT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

约束：

- 只保存 `token_hash`，明文令牌只在创建响应里返回一次；
- 默认 `max_uses = 1`、有效期 15 分钟；
- 令牌可以绑定 `name_hint`、`labels` 和允许的引擎包，节点注册时不能任意扩大能力；
- 已使用、已过期、已撤销的令牌都不能再次注册；
- 注册成功后签发独立的 node token，注册令牌立即失效。

`created_by` 是审计引用，不设硬外键：升级测试会临时删除并重建 `users`，硬外键会让这条历史路径无法回放；用户删除后的展示按“未知用户”处理。

#### `scan_engine_packs`

```sql
CREATE TABLE scan_engine_packs (
    id              BIGSERIAL PRIMARY KEY,
    engine          TEXT NOT NULL,
    version         TEXT NOT NULL,
    image           TEXT NOT NULL,
    image_digest    TEXT NOT NULL,
    input_schema    JSONB NOT NULL DEFAULT '{}',
    output_schema   JSONB NOT NULL DEFAULT '{}',
    enabled         BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (engine, version, image_digest)
);
```

镜像必须锁定 digest，不能在运行时拉 `latest`。

#### `scan_runs`

```sql
CREATE TABLE scan_runs (
    id              BIGSERIAL PRIMARY KEY,
    work_item_id    BIGINT NOT NULL REFERENCES scan_work_items(id) ON DELETE CASCADE,
    node_id         BIGINT REFERENCES scan_nodes(id) ON DELETE SET NULL,
    node_instance_id TEXT NOT NULL DEFAULT '',
    lease_epoch     BIGINT NOT NULL DEFAULT 0,
    egress_label    TEXT NOT NULL DEFAULT '',
    engine          TEXT NOT NULL,
    engine_version  TEXT NOT NULL DEFAULT '',
    image_digest    TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'running'
                    CHECK (status IN ('running','succeeded','failed','lost','cancelled')),
    exit_code       INTEGER,
    started_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at     TIMESTAMPTZ,
    lost_at         TIMESTAMPTZ,
    stats           JSONB NOT NULL DEFAULT '{}',
    artifact_uri    TEXT NOT NULL DEFAULT '',
    error           TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX uq_scan_runs_active_work_item
    ON scan_runs (work_item_id)
    WHERE status = 'running';
```

`scan_runs` 在启动时快照 `node_id`、`node_instance_id`、`lease_epoch` 和 `egress_label`。之后修改节点标签或切换代理，不会重写历史作业的实际出口记录。`uq_scan_runs_active_work_item` 保证同一个工作项最多只有一个活动的引擎运行。

#### `scan_observations`

```sql
CREATE TABLE scan_observations (
    id              BIGSERIAL PRIMARY KEY,
    job_id          BIGINT NOT NULL REFERENCES scan_jobs(id) ON DELETE CASCADE,
    run_id          BIGINT NOT NULL REFERENCES scan_runs(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL,
    asset_key       TEXT NOT NULL,
    observed_at     TIMESTAMPTZ NOT NULL,
    data            JSONB NOT NULL DEFAULT '{}',
    record_hash     TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (job_id, run_id, record_hash)
);
```

`scan_observations` 是扫描历史，`assets` 是当前态。两者不要混成一张表。

#### `scan_candidates`

```sql
CREATE TABLE scan_candidates (
    id              BIGSERIAL PRIMARY KEY,
    job_id          BIGINT NOT NULL REFERENCES scan_jobs(id) ON DELETE CASCADE,
    run_id          BIGINT NOT NULL REFERENCES scan_runs(id) ON DELETE CASCADE,
    observation_id  BIGINT REFERENCES scan_observations(id) ON DELETE SET NULL,
    finding_id      BIGINT REFERENCES findings(id) ON DELETE SET NULL,
    engine          TEXT NOT NULL,
    severity        TEXT NOT NULL DEFAULT '',
    title           TEXT NOT NULL DEFAULT '',
    asset_key       TEXT NOT NULL,
    state           TEXT NOT NULL DEFAULT 'new',
    data            JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

`state` 建议使用 `new / triaged / verifying / confirmed / rejected`。`finding_id` 为空表示还没有通过证据链确认；不要把 nuclei 命中直接写成 `findings`。

### 5.2 状态机

作业状态：

```
draft -> queued -> running -> completed
                        ├──> partial
                        ├──> failed
                        ├──> paused -> running
                        └──> cancelling -> cancelled
```

步骤状态：

```
pending -> ready -> running -> done
                        ├──> failed
                        └──> skipped
```

工作项状态：

```
pending -> leased -> running -> succeeded
                        ├──> failed
                        ├──> expired
                        └──> cancelled
```

### 5.3 租约和防迟到写入

工作项领取必须在 PostgreSQL 事务中完成：

```sql
SELECT id
FROM scan_work_items
WHERE state = 'pending'
  AND priority >= 0
  AND (not_before IS NULL OR not_before <= now())
ORDER BY priority DESC, id
FOR UPDATE SKIP LOCKED
LIMIT $1;
```

领取后写入：

- `state = 'leased'`；
- `lease_node_id = node_id`；
- `lease_instance_id = node 本次启动的 instance_id`；
- `lease_epoch = lease_epoch + 1`；
- `lease_expires_at = now() + lease_ttl`；
- `heartbeat_at = now()`。
- `not_before = NULL`。

节点执行期间定时心跳。节点失联后，协调器把过期工作项重新置为 `pending`，或者超过 `max_attempts` 后置为 `failed`。

结果回传必须带 `lease_epoch` 和 `node_instance_id`。服务端只接受当前 epoch、当前实例的写入：

```
if result.lease_epoch != current.lease_epoch
   or result.node_instance_id != current.node.instance_id:
    reject as stale
```

结果写入和租约回收都要先锁住同一行 `scan_work_items`，在同一个事务里检查 `state`、`lease_epoch`、`lease_expires_at` 和实例 id。不能先写 observation 再检查租约，否则回收和结果上传会产生竞态。

这条规则解决的是分布式系统里最难处理的问题之一：节点失联后任务被重新分配，旧节点又带着迟到结果回来。没有 fencing token，就会产生重复资产、重复事实和错误状态。

### 5.4 常规扫描与定时扫描调度

#### 两种入口，一个执行模型

| 维度 | 常规扫描 | 定时扫描 |
| --- | --- | --- |
| 操作对象 | `ScanJob` | `ScanSchedule` |
| 触发方式 | 操作员点击“开始扫描” | cron 到期后由调度器生成作业 |
| 执行次数 | 一次 | 每次到期一次 |
| 作业来源 | `origin = manual` | `origin = schedule` |
| 复用的数据 | profile、scope、engine pack | profile、scope、engine pack |
| 结果落点 | observation、asset、candidate、evidence | 完全相同 |

不要为定时扫描单独做 `ScheduledScanJob`、另一套结果表或另一套引擎调度逻辑。定时扫描只是在 `ScanJob` 前面增加了一个“时间槽生成器”。

#### 计划状态

```
enabled=false (paused)
        │ resume
        ▼
enabled=true, next_run_at != NULL
        │ cron 到期
        ├──> fired ────────────────> ScanJob
        ├──> skipped_overlap
        ├──> skipped_missed
        ├──> blocked_scope
        └──> failed
```

暂停计划后不再生成新作业，并把 `next_run_at` 置空；已经在运行的作业不会被自动取消。恢复计划时从当前时间重新计算 `next_run_at`，不补跑暂停期间的槽。

#### cron 和时区

- 表达式使用 5 段标准 cron：`分 时 日 月 周`，最小粒度是分钟；
- 创建和修改时都要拒绝 6 段带秒表达式、非法时区和无法计算下一次运行的表达式；
- 时区使用 IANA 名称，例如 `Asia/Shanghai`、`UTC`、`America/New_York`；
- 不依赖服务器本地时区，所有计算都显式传入计划时区；
- `next_run_at`、`scheduled_for` 在数据库中统一存 UTC；
- API 返回 UTC，前端按用户时区展示；
- 夏令时由 cron 解析库按时区计算，不能手写固定 UTC 偏移；
- Go 侧建议显式引入 `github.com/robfig/cron/v3`，用 `cron.ParseStandard` 解析 5 段表达式，配合 `time.LoadLocation` 计算下一次运行时间。

#### 调度语义

默认策略必须保守，避免一次故障恢复后突然打出大量扫描：

- `grace_seconds` 默认 120 秒：正常 tick 抖动允许在宽限内补触发；
- `missed_policy = skip`：服务停机期间错过的槽不补跑；
- `missed_policy = catch_up_once`：只针对持久化的 `next_run_at` 补生成一个作业，随后直接跳到未来最近的时间槽，绝不枚举全部历史槽；
- `overlap_policy = skip`：同一计划已有活跃作业时跳过本轮，并记录 `skipped_overlap`；
- `overlap_policy = queue_one`：最多排队一个作业，后续到期槽继续跳过，禁止无限堆积；
- “活跃作业”包括 `draft / queued / running / paused / cancelling`，不仅是 `running`；
- `run now` 立即创建一个 `origin = manual` 的作业，可记录 `schedule_id` 作为来源，但 `scheduled_for` 为空，不消耗计划时间槽，也不改变 `next_run_at`；
- `run now` 不受该计划的重叠策略阻断，但仍然受全局扫描并发配额、目标限速和范围校验约束；
- 删除计划不删除已经生成的作业；
- 每次生成作业前都要重新校验目标范围，范围失效时写 `blocked_scope`，不能因为“计划曾经合法”就继续扫描。

#### 调度器实现

不要复用 `agent_triggers`。它服务于 AI Agent 会话触发，字段只有 `interval_sec`，没有 cron、时区、错过策略和重叠策略。把扫描计划塞进去会让两种完全不同的生命周期互相污染。

建议新增独立的 `ScanScheduleScheduler`，和现有 `Scheduler` 并列启动，每 5 秒或 10 秒执行一次：

```text
1. SELECT enabled = true AND next_run_at <= now() 的计划
   ORDER BY next_run_at
   FOR UPDATE SKIP LOCKED
   LIMIT 10;
2. 对每个计划判断宽限、重叠和范围授权；
3. 创建 scan_schedule_runs 审计记录；
4. fired 时创建 scan_jobs；
5. 计算并更新下一次 next_run_at；
6. 同一事务提交。
```

核心 SQL 形态：

```sql
BEGIN;

SELECT id, profile_id, company_id, scope, cron_expr, timezone,
       next_run_at, grace_seconds, missed_policy, overlap_policy
FROM scan_schedules
WHERE enabled
  AND deleted_at IS NULL
  AND next_run_at IS NOT NULL
  AND next_run_at <= now()
ORDER BY next_run_at
FOR UPDATE SKIP LOCKED
LIMIT 10;

-- 对每个计划：写 scan_schedule_runs，必要时写 scan_jobs，
-- 然后更新 scan_schedules.next_run_at 和 last_run_at。

COMMIT;
```

必须注意现有代码的一个细节：`server/scheduler.go` 的 `step()` 在 `len(triggers) == 0` 时会直接返回。扫描计划调度不能挂在这个提前返回之后。推荐做法是使用独立 goroutine 和独立 tick；如果一定要共用 tick，必须把扫描计划调度放在该判断之前，并补测试证明“没有任何 Agent trigger 时，定时扫描仍会运行”。

#### 幂等和并发

- `scan_schedule_runs (schedule_id, scheduled_for)` 唯一；
- `scan_jobs (schedule_id, scheduled_for)` 唯一，且只对 `scheduled_for IS NOT NULL` 生效；
- 处理一个时间槽时先 `INSERT ... ON CONFLICT DO NOTHING` 写 `scan_schedule_runs`；未插入说明该槽已处理，只推进 `next_run_at`，不重复创建作业；
- 调度器先锁定计划行，再创建作业；
- 多控制面实例同时运行时，`FOR UPDATE SKIP LOCKED` 保证同一计划同一时间只有一个实例处理；
- 作业创建和 `next_run_at` 更新必须在同一事务内；
- 调度器重启后从数据库中的 `next_run_at` 恢复，不依赖内存定时器。

#### 权限和边界

- 第一版仍沿用 `Authenticated`，但定时计划应在权限模型落地后限制为操作员或管理员；
- AI 第一版只能创建一次性扫描，不能自动创建或修改定时计划；
- 计划不能绕过 operator-approved scope，也不能把“历史扫描过”当作永久授权；
- 计划生成的作业仍然经过扫描并发配额、目标限速和 Egress Proxy 校验。

---

## 6. 扫描流水线

### 6.1 推荐阶段

| 阶段 | 引擎示例 | 输入 | 输出 |
| --- | --- | --- | --- |
| `discovery` | `subfinder`、`puredns`、`massdns` | root domain | 子域名、DNS 记录 |
| `ports` | `naabu`、`nmap` | IP/CIDR/host | 开放端口、服务 |
| `websites` | `httpx` | host/port | HTTP 服务、标题、技术栈 |
| `url_collection` | `katana`、fingerprint | HTTP 服务 | URL、endpoint、参数、技术 |
| `screenshot` | Chromium | URL | 截图 artifact |
| `directory_scan` | `ffuf` | URL + wordlist | 路径、状态码、长度 |
| `vulnerability` | `nuclei`、`dalfox`、`sqlmap` | URL/服务 | 候选和事实，不直接成 finding |
| `recursive_recon` | BBOT | seed | 事件图、资产、候选 |

这组阶段是“默认模板”，不是写死的唯一流程。模板可以只启用其中几步。

截至当前 `main` 分支，这 8 个阶段仍然只是设计，没有扫描作业、调度器和节点实现；当前实际可用的是扫描结果导入。逐项状态见 6.5。

### 6.2 作业模板示例

```yaml
name: web-baseline
stages:
  - id: discovery
    engine: subfinder
    inputs: { domain: "${target.root_domain}" }
    limits: { timeout_seconds: 600, max_rps: 20 }
  - id: websites
    engine: httpx
    depends_on: [discovery]
    inputs: { hosts: "${discovery.subdomains}" }
    limits: { timeout_seconds: 900, concurrency: 50 }
  - id: urls
    engine: katana
    depends_on: [websites]
    inputs: { urls: "${websites.http_urls}" }
    limits: { timeout_seconds: 900, max_depth: 2 }
  - id: nuclei
    engine: nuclei
    depends_on: [urls]
    inputs: { urls: "${urls.urls}" }
    limits: { timeout_seconds: 1800, max_rps: 10 }
```

注意：YAML 只是模板的可读表达，服务端应把它解析为结构化数据，并做 schema 校验。不要让模板直接变成任意容器命令。

### 6.3 工作项拆分

建议按“可重试的最小单元”拆：

- discovery：一个 root domain 一个工作项；
- ports：一个 /24 或一个 host 列表分片；
- websites：每 100 个 host 一个工作项；
- url_collection：每 500 个 URL 一个工作项；
- nuclei：按 URL 分片，或按模板组 + URL 分片；
- ffuf：一个目标 + 一个字典一个工作项。

不要“一个目标一个容器”地无限起容器，否则调度开销会超过扫描本身。

### 6.4 引擎镜像策略

第一阶段建议做一个 `suncrow-scan-engine` 工具箱镜像，固定包含：

- `subfinder`
- `httpx`
- `naabu`
- `rustscan`（可选高速 TCP 端口发现；raw SYN，IPv4 only）
- `katana`
- `ffuf`
- `nuclei`
- `nmap`
- 必要的 DNS 工具
- `chromium`（如果做截图）
- 对应的输出适配器

原因：

- 一个镜像更容易固定版本、做 SBOM、做 CI；
- 引擎之间共享基础层；
- 不需要为每个小工具维护一套构建流水线；
- 出问题时排查路径短。

后续如果镜像过大，再拆成 `discovery`、`web`、`vuln` 三个引擎包。拆分依据应该是构建体积、更新频率和权限差异，而不是“一个工具一个镜像”的形式。

#### 6.4.1 nuclei 模板集与速率

引擎镜像里的 `nuclei-templates` 是完整模板库（约 8000+ 个模板，含 CVE、指纹、面板、
fuzzing、headless、DAST、OSINT、token-spray 等）。默认全量扫描会让一个 3 目标的基础
作业跑上接近一小时，看起来像卡死。因此扫描节点默认只加载基础 Web 漏洞面目录：

- `http/cves`、`http/cnvd`：已知漏洞
- `http/exposures`、`http/misconfiguration`：暴露面与配置缺陷
- `http/takeovers`、`http/vulnerabilities`：接管与通用漏洞

指纹、面板枚举、fuzzing、headless、DAST、OSINT、口令喷洒等属于深度扫描内容，需要时
在工作项 `params.templates` 中显式指定，或用 `NUCLEI_TEMPLATES` 覆盖整个节点的模板集。

速率方面，通用噪声档位（balanced = 5 req/s）对几千个模板来说过慢，nuclei 单独使用
`SUNCROW_SCAN_NUCLEI_RATE`，默认 25 req/s；工作项 `params.rate` 优先级最高。

镜像要求：

- 非 root 用户运行；
- 只读根文件系统；
- `cap_drop: ALL`；
- `no-new-privileges`；
- 不挂 Docker Socket；
- 只挂载本次工作目录；
- 只连接每工作项的 Egress Proxy；
- CPU、内存、PID、临时盘都有上限；
- 镜像 digest 在 `scan_engine_packs` 中锁定；
- 引擎参数由模板和 schema 生成，不接受模型直接拼 shell。

引擎镜像和交互式 Worker 不需要合并。合并会让每个 AI 会话都携带大量扫描工具，扩大攻击面，也让工具升级和扫描任务耦合。

### 6.5 与 ScopeSentry 的能力对标

这里必须先区分四种状态，避免把“写了引擎名字”误当成“已经具备能力”：

- **已落地**：当前 `main` 分支已经能构建、运行并有测试覆盖；
- **引擎已接入但默认工作流未启用**：节点能执行该引擎，但内置 `web-baseline` 没有默认编排；
- **设计覆盖但未实现**：本文档已经给出阶段、数据模型和执行契约，但代码中还没有对应能力；
- **设计缺口**：当前流水线和数据模型都没有对应能力，需要补设计。

当前 Suncrow 已经有扫描结果导入、扫描平面 schema、领域契约、完整作业 API、独立调度器、扫描节点执行器、引擎镜像和扫描控制台。`scan/ingest` 能解析 `nmap-xml`、`nuclei-jsonl`、`httpx-jsonl`、`ffuf-json`、`katana-jsonl`、`rad-text`、`naabu-jsonl`、`rustscan-greppable`、`fingerprintx-jsonl`、`trufflehog-jsonl` 等格式，ScopeSentry 仍作为可选的资产导入源。默认 `web-baseline` 工作流是 `subfinder -> httpx -> nuclei`；`naabu`、`rustscan`、`nmap`、`katana`、`rad`、`ffuf` 均已接入节点命令契约，并分别由 `port-surface`、`port-surface-rustscan`、`port-deep`、`web-deep`、`web-browser`、`web-dir` 等工作流使用。FOFA 资产源、作业级资产差异、httpx 截图和外部扫描结果导入 API 已落地；声明式签名采集插件和管理页已落地，开放插件市场仍未做。

> 2026-12-13：新增 `rustscan 2.4.1` 可选端口引擎与内置 `port-surface-rustscan` 工作流。节点把目标写入 `input.txt`，以 `-g` greppable 输出捕获到 `output.txt`；`scan/ingest` 按 host 合并多行端口，避免重复资产。rustscan 使用 raw SYN，只有该引擎会以 uid 0 运行并仅补回 `NET_RAW`，容器仍是只读根文件系统、其余 capability 全部丢弃。rustscan 不支持 IPv6，控制面和节点都会拒绝 IPv6 目标并提示改用 naabu/nmap；默认端口链路仍是 `naabu`，rustscan 由操作员按工作流显式选择。

> 2026-12-11：`0091_scan_discovery_providers.sql` 已落地 subfinder provider 密钥表。控制面以 AES-256-GCM 密封存储 provider YAML，面板仅回显 provider 名与密钥数量；启用后扫描节点通过 `GET /api/scan-node/v1/discovery-providers` 按需拉取，写入作业目录并作为 `-pc` 参数交给 subfinder，密钥不进入前端、不写入作业参数。

> 2026-12-11：新增 `trufflehog 3.100.1` 引擎与内置 `web-secrets` 工作流。节点在引擎容器内抓取作业分配到的 http(s) URL（默认单文件 5 MiB），交给 trufflehog 扫描文件/JS/PDF；`suncrow-secret-fetch` 在写 JSONL 前删除 `Raw`/`RawV2`/`ExtraData`，只保留 SHA-256 前缀与掩码预览，原始密钥不落盘、不进入结果批次。验证型探测默认关闭（`verify=false`），需要时显式开启。

> 2026-12-11：新增 `fingerprintx 1.1.19` 引擎与内置 `service-fast` 工作流。控制面把前序 naabu 发现到的端口按目标下发给节点，节点展开为 `HOST:PORT` 输入，fingerprintx 以连接式探测识别 HTTP/HTTPS、SSH、RDP、数据库、消息队列等协议及产品/版本；结果并入服务资产的 product/version/CPE 与 IP 资产的 open_ports。它不需要 raw socket，适合远程节点；深度版本识别仍由 `port-deep` 的 nmap 承担。

> 2026-12-11：新增 `rad 1.0` Chromium 浏览器爬虫与内置 `web-browser` 工作流。节点使用 rad 的 `--text-output`（每行 `METHOD URL`），只解析方法与 URL，不使用会包含 base64 请求/响应正文的 `--json-output`；结果在节点侧先按目标作用域、静态后缀和 `max_urls` 过滤，再写入资产与观测。proxy 标签作业会显式把 `HTTP_PROXY` 传给 rad，避免浏览器绕过节点出网策略。

#### ScopeSentry 的真实执行模型

ScopeSentry 由控制面和扫描节点两部分组成，二者通过 Redis 和 MongoDB 协作：

1. 控制面保存 `ScanTemplate`。模板不是任意 DAG，而是固定的模块字段（13 个主链模块 + `PassiveScan` 旁路），每个字段保存“插件 hash 数组 + 参数映射”；
2. 创建任务时，控制面把模板推入 `NodeTask:<node>`，把目标放入 `TaskInfo:<task-id>`；
3. 扫描节点轮询 Redis，领取任务和目标；
4. 节点内的 `modules.CreateScanProcess` 按固定顺序把模块串成 Go channel 管道：

```text
TargetHandler
  → SubdomainScan
  → SubdomainSecurity
  → PortScanPreparation
  → PortScan
  → PortFingerprint
  → AssetMapping
  → AssetHandle
  → URLScan
  → WebCrawler
  → URLSecurity
  → DirScan
  → VulnerabilityScan
  → PassiveScan（旁路）
```

5. 每个模块按插件 hash 找到实现，插件把结果写入 channel，交给下一个模块；
6. 模块没有启用插件时通常只做透传，不改变流水线顺序；
7. 结果由扫描节点直接写入 MongoDB 的 `asset`、`subdomain`、`vulnerability`、`UrlScan`、`crawler`、`DirScanResult`、`SensitiveResult`、`PageMonitoring`、`SubdomainTakerResult`、`app`、`mp` 等集合；
8. 自定义插件通过 Go 解释器加载，插件市场用 hash 做版本和完整性标识。

它不是“一个引擎一个容器”。扫描节点本身是一个常驻容器，镜像内安装 Chromium、`ksubdomain`、`rustscan`、`rad`、`katana` 等二进制；`subfinder`、`nuclei` 等则直接以 Go SDK 的形式编译进扫描端。容器负责节点级隔离，模块负责进程内编排。

#### 能力矩阵

逐项对照已迁移到 `docs/scan-vs-scopesentry.zh-CN.md`（2026-12-12 基线，Suncrow `1d46d1e9`，
ScopeSentry server `1.9.4` + scan `1.9.1`）。本节只保留结论，避免两份文档漂移。

- **核心链路**：13 个固定引擎、25 条内置工作流，覆盖子域、被动 URL、端口、服务指纹、
  Web 测绘、爬虫、目录、漏洞、敏感信息和页面监控。
- **已补齐**：子域接管、被动 URL、敏感信息、fingerprintx、ffuf、rad、页面监控、
  自定义指纹、通知、ICP、App Store、截图补全、风险日历、IPv6/UDP、候选/finding 去重、
  节点生命周期、active-passive 控制面、WAF challenge 和 anycast-likely 识别。
- **仍落后**：授权商店/小程序覆盖面、公共插件市场的运营规模、ksubdomain 级超大字典吞吐；
  指纹规则数量已基本对等，但导入包只使用 8KB 正文预览。
- **仍领先**：资产图谱与多源归一、作业间差异与历史、AI 原生消费、授权/出网/审计、
  节点生命周期、调度严格性和 active-passive 控制面。

规则/插件/资产源的分层不变：FOFA、Wayback 等是连接器，不是 `scan_engine_packs` 里的容器
引擎；扫描结果必须归一化为 `ScanObservation`，不能把原始 JSON 直接写进资产表。

下一步优先级按“资产收集全和细”排序，而不是按“再装几个漏洞工具”排序：

1. [已完成] 为导入指纹包增加全量合成回归、30 个正样本、30 个良性页和命中率/误报率/精确率门槛；无锚点规则隔离后有效规则 6,841 条，正文预览暂保持 8KB；
2. 授权商店和小程序采集覆盖面（Apple + 授权 HTTP 适配器已完成）；
3. [已完成] WAF challenge/anycast-likely 识别（响应头指纹 + CNAME 预检）；
4. 采集插件签名分发、撤销列表、版本回滚和定时同步（已完成，`0100` / `0101` migration）；
5. [已完成] 内容质量发布门禁：`scripts/audit-scan-content.sh` 和 `scripts/verify.sh` 已接入；
6. [已完成] 大规模 DNS/端口扫描 benchmark：`scripts/benchmark-scan-scale.sh` 在本地合成环境复测
   1k/20k/100k DNS 与 top:1000/full 端口；dnsx 100k 中位 1,098 ms（91,074 条/秒），
   naabu full 中位 133,042 ms，rustscan full 中位 3,235 ms（loopback，约快 41 倍，仅 IPv4）。

---

## 7. 资产、观测和证据

### 7.1 资产当前态与历史观测分离

当前 `assets` 表已经是资产当前态，继续保留。新增 `scan_observations` 记录“哪次扫描在什么时候看到了什么”。

建议写入顺序：

1. 写入 `scan_runs`；
2. 批量写入 `scan_observations`；
3. 通过现有 `AssetStore` 的 upsert 方法更新 `assets` 当前态；
4. 写入 fact；
5. 把候选放到复核队列，不直接写 `findings`。

这样可以回答：

- 这个子域名是哪次扫描发现的；
- 这个端口上次开放是什么时候；
- 这次扫描和上次相比新增/消失了什么；
- 某个漏洞结论引用了哪次扫描的哪个 artifact。

### 7.2 统一资产类型

继续使用现有类型：

- `root_domain`
- `ip`
- `subdomain`
- `app`
- `service`
- `endpoint`

不要为了扫描器方便再加一套 `scan_asset` 表。扫描结果应该映射到现有资产模型。

几个约束：

- URL 必须保留原始形态，但去掉 userinfo；
- endpoint 的方法未知时使用 `UNKNOWN`，不要默认成 `GET`；
- 扫描器返回的标题、banner、template 名称只作为数据保存；
- 资产唯一键继续由现有 `db/schema.sql` 中的唯一索引约束；
- `last_seen` 由成功观测更新，不能用“扫描开始时间”冒充。

### 7.3 漏洞候选不等于漏洞

nuclei、BBOT、dalfox 等引擎的结果只能进入“候选”状态：

```
scan result -> observation -> candidate -> AI/人工复核 -> evidence -> finding
```

复核必须经过现有的证据链：

- 请求/响应流量；
- 命令输出；
- 资产引用；
- 必要的复现步骤；
- `report_finding`；
- `verification_status` / `poe_level`。

这条规则是 Suncrow 相对普通扫描器的核心差异，不能为了“扫描结果更多”而破坏。

### 7.4 吸收 ScopeSentry 的资产字段，而不是复制它的存储模型

ScopeSentry 的强项不是某个单独引擎，而是“采集结果够细”：一个 HTTP 服务不仅有 URL、状态码和标题，还能带出技术栈、Web Server、CDN、JARM、TLS、favicon、截图、响应体 hash、原始 Header 和变更历史。Suncrow 应该吸收这些字段和展示方式，但不能把 ScopeSentry 的 MongoDB 文档原样搬进 `assets`。

原则如下：

- 当前态放进 `assets`，历史观测放进 `scan_observations`；
- 大对象放进 artifact，数据库只存 ID、URI、hash 和摘要；
- 只在需要筛选、排序、聚合的字段上升为一等列，其余放 `extra`；
- ScopeSentry 的 `project` 映射为 Suncrow 的 `company_id`，不新增平行归属字段；
- ScopeSentry 的 `taskName` 映射为 `task_ids` 和 ScanJob 来源，不新增第二套任务命名；
- 漏洞、敏感信息、页面监控、子域接管只能进入 candidate/finding 或独立结果流，不能因为“字段能塞”就写进 `assets`。

引擎输出先经过 `scan/ingest` 归一化，再决定落点：

| 引擎输出 | 归一化对象 |
| --- | --- |
| subfinder / puredns | `subdomain`，解析结果补 `record_value` 和 IP 关系 |
| naabu | `ip` 的 `open_ports`，必要时补 `service` |
| httpx | `service`，带状态码、标题、技术栈、Web Server、CDN、TLS、JARM |
| katana | `endpoint`，带 method、URL、参数和来源 |
| ffuf | `endpoint` 或 observation，按状态码/长度判定是否保留 |
| Chromium | `scan_artifacts`，资产只保存截图引用 |
| nuclei | `scan_candidates`，通过复核后才进入 findings |

#### 字段映射

| ScopeSentry 字段 | Suncrow 落点 | 说明 |
| --- | --- | --- |
| `domain` / `host` | `assets.domain` | 按资产类型写入根域名、子域名或服务域名 |
| `rootDomain` | `assets.root_domain` | 保留根域归属，便于按公司/根域聚合 |
| `ip` | `assets.ip` | IP 资产或服务绑定 IP |
| `port` | `assets.port` | 服务端口，端口资产同时保留在 IP 的 `open_ports` |
| `service` | `assets.service_name` + `service_type` | 需要区分 `http` 和其他协议 |
| `url` | `assets.url` | 去掉 userinfo，保留原始 path/query |
| `title` | `assets.page_title` | 只作为页面标题，不作为漏洞结论 |
| `status` / `statuscode` | `assets.status_code` | HTTP 状态码 |
| `contentlength` | `assets.content_length` | 字节数，不存正文 |
| `products` / `technologies` | `assets.technologies` | 已有字段，增加 GIN 索引 |
| `webServer` | `assets.web_server` | 新增一等字段，支持筛选 |
| `cdnname` | `assets.cdn_name` | 新增一等字段，支持筛选 |
| `jarm` | `assets.jarm` | 新增一等字段，用于 TLS 指纹聚类 |
| `tlsdata` | `assets.tls` | 结构化 JSONB；证书链等大对象放 artifact |
| `faviconmmh3` | `assets.favicon_mmh3` | 已有字段；favicon 原图放 artifact |
| `faviconpath` / `icon` | `assets.favicon_artifact_id` | 只存 artifact 引用，不存 data URI |
| `screenshot` | `assets.screenshot_artifact_id` | 只存 artifact 引用，不存 base64 |
| `bodyhash` | `assets.response_body_hash` | 用于判断页面变化；正文不进入当前态 |
| `banner` / `rawheaders` | `assets.extra.raw_headers` | Header 可能很大，必要时只保留截断副本，完整内容进 artifact |
| `metadata` | `assets.extra.banner_metadata` | 引擎特有元数据，不提升为通用列 |
| `hashes` | `assets.extra.hashes` | 低频字段，避免污染主表 |
| `tags` | `assets.tags` | 新增 `TEXT[]`，支持人工标签和规则标签 |
| `time` | `assets.first_seen` | 首次发现时间，不再用 `created_at` 代替 |
| `lastScanTime` | `assets.last_seen` | 最近一次成功观测时间 |
| `error` | `scan_observations.data.error` | 失败原因属于观测，不属于资产当前态 |
| `AssetChangeLog` | 由 `scan_observations` 计算 | 第一版不双写变更表 |
| 子域名 `value[]` / `ip[]` | `record_value` + `extra.resolved_ips` | IP 关系同时在 IP 资产的 `bound_domains` 中维护 |
| URL 结果 `output` | `endpoint.url` 或 observation | `output` 不是资产字段，按 URL 归一化后再入库 |
| Crawler `method` / `getParameter` / `postParameter` | `assets.method` + `assets.params` | 映射到 endpoint |
| DirScan `url` / `title` / `status` / `length` | endpoint 或 observation | 目录扫描命中首先是一次 HTTP 观测，不重复新建服务资产 |
| App `package_name` / `version` / `platform` / `size` / `developer` | `bundle_id` + `extra.app_meta` | 现有 App 字段优先，低频元数据放 `extra` |

#### 迁移建议

不要把资产字段继续塞进 `0036_scan_plane.sql`。扫描平面和资产增强是两个变更面；该拆分已经按 `0037_asset_enrichment.sql` 落地。下面是该迁移采用的字段形状（示意）：

```sql
ALTER TABLE assets ADD COLUMN web_server TEXT;
ALTER TABLE assets ADD COLUMN cdn_name TEXT;
ALTER TABLE assets ADD COLUMN jarm TEXT;
ALTER TABLE assets ADD COLUMN response_body_hash TEXT;
ALTER TABLE assets ADD COLUMN tags TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE assets ADD COLUMN tls JSONB NOT NULL DEFAULT '{}';
ALTER TABLE assets ADD COLUMN screenshot_artifact_id BIGINT;
ALTER TABLE assets ADD COLUMN favicon_artifact_id BIGINT;
ALTER TABLE assets ADD COLUMN first_seen TIMESTAMPTZ;

UPDATE assets SET first_seen = created_at WHERE first_seen IS NULL;
ALTER TABLE assets ALTER COLUMN first_seen SET DEFAULT now();
ALTER TABLE assets ALTER COLUMN first_seen SET NOT NULL;

CREATE INDEX idx_assets_technologies ON assets USING GIN(technologies);
CREATE INDEX idx_assets_tags ON assets USING GIN(tags);
CREATE INDEX idx_assets_cdn ON assets(cdn_name) WHERE cdn_name IS NOT NULL;
CREATE INDEX idx_assets_web_server ON assets(web_server) WHERE web_server IS NOT NULL;
CREATE INDEX idx_assets_jarm ON assets(jarm) WHERE jarm IS NOT NULL;
CREATE INDEX idx_assets_favicon_mmh3 ON assets(favicon_mmh3) WHERE favicon_mmh3 IS NOT NULL;
CREATE INDEX idx_assets_first_seen ON assets(first_seen);

ALTER TABLE scan_observations ADD COLUMN asset_id BIGINT REFERENCES assets(id) ON DELETE SET NULL;
CREATE INDEX idx_scan_observations_asset ON scan_observations(asset_id, observed_at DESC);
```

`screenshot_artifact_id` 和 `favicon_artifact_id` 只做逻辑引用，等 artifact 表落地后再补外键，避免 `assets` 与 `scan_artifacts` 互相依赖导致写入顺序复杂。

以下字段不要进 `assets`：

- 完整响应 Body；
- 截图二进制；
- favicon 原始内容；
- 完整证书链；
- 完整的 URL/爬虫语料；
- 敏感信息命中的原始上下文；
- 子域接管结果；
- nuclei 的原始请求/响应。

这些内容应该进入 `scan_artifacts`、`scan_observations`、`scan_candidates` 或 findings 证据链。

`extra` 也不是新的垃圾场：每个引擎的 `extra` key 必须有白名单和 schema，单个资产的 `extra` 建议限制在 32 KB 以内，超过上限的字段转入 artifact。列表查询不应默认返回 `extra`。

字段实施优先级：

| 优先级 | 字段 | 原因 |
| --- | --- | --- |
| P0 | `web_server`、`cdn_name`、`jarm`、`tags`、`first_seen`、`response_body_hash`、`screenshot_artifact_id` | 直接提升列表筛选和详情可信度 |
| P1 | `tls`、`favicon_artifact_id`、`extra.raw_headers`、`extra.banner_metadata` | 详情页需要，但不影响第一版扫描闭环 |
| P2 | `extra.hashes`、完整证书链、facet 分页与更多维度、页面监控差异 | 价值明确但成本更高，等 P0/P1 稳定后再做 |

#### artifact 元数据

扫描平面需要一个显式的 artifact 表，而不是把文件路径散落在 `scan_runs.artifact_uri` 里：

```sql
CREATE TABLE scan_artifacts (
    id              BIGSERIAL PRIMARY KEY,
    job_id          BIGINT NOT NULL REFERENCES scan_jobs(id) ON DELETE CASCADE,
    run_id          BIGINT REFERENCES scan_runs(id) ON DELETE SET NULL,
    observation_id  BIGINT REFERENCES scan_observations(id) ON DELETE SET NULL,
    kind            TEXT NOT NULL CHECK (kind IN (
                        'screenshot','favicon','response_body',
                        'tls_certificate','raw_output','download'
                    )),
    uri             TEXT NOT NULL,
    content_hash    TEXT NOT NULL,
    mime_type       TEXT NOT NULL DEFAULT '',
    byte_size       BIGINT NOT NULL DEFAULT 0,
    width           INTEGER,
    height          INTEGER,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX uq_scan_artifacts_hash
    ON scan_artifacts(job_id, COALESCE(run_id, 0), kind, content_hash);
```

artifact 读取必须经过鉴权，截图只允许以图片响应返回；HTML/JS 正文只能下载或纯文本预览，不能直接在同源 iframe 中执行。

### 7.5 Assets 页面的信息架构

现有 `/function/assets` 的七个 Tab 中，“公司”不是资产类型，而是资产归属和范围的管理对象。建议把企业列表从资产页抽离到独立的 `/function/companies`，资产页只保留资产类型 Tab，并增加企业筛选。增强方式仍然是在原页面上加字段、筛选、详情和来源，而不是复制一套表。

#### 实现状态（2026-12）

已落地：

- 6 个资产 Tab：`root_domain`、`ip`、`subdomain`、`app`、`service`、`endpoint`；
- 企业独立页 `/function/companies`，资产页保留企业筛选；`?company_id=` 进入时优先，侧边栏与 URL 双向同步；
- 快捷筛选 facet（`GET /api/assets/facets`），同维度多选为 OR、跨维度为 AND；
- 资产页左侧 FOFA 风格排名筛选栏：桌面常驻、可折叠为窄条，移动端通过“排名”按钮打开右侧抽屉；按端口、协议、技术栈等维度展示 top-N 计数，点击即筛选；
- 资产质量门禁（`quality=ok|suspicious`），普通列表默认隐藏可疑行，并提供复核抽屉；
- 资产来源徽章和 `GET /api/assets/{id}/provenance` 来源时间线；
- 旧入口 `/function/assets?tab=company` 重定向到企业页。

已补齐：

- “未归属”筛选 `unassigned=1`，并与 `company_id` 互斥；
- 企业详情页 `/function/companies/detail`，展示资产计数、范围规则和最近扫描；
- 资产详情、来源时间线、扫描历史、截图缩略图；
- DSL 扩展字段 `web_server`、`cdn`、`tag`、`jarm`、`first_seen`、`last_seen`、`scan_job_id`。

仍可完善：

- 表格可选列和自定义列持久化；
- DSL 已支持 `favicon_mmh3`（别名 `favicon` / `icon` / `icon_hash`）和布尔字段 `has_screenshot`；
- 全量观测/artifact 的分页详情接口；当前资产详情只返回摘要，artifact 通过扫描 artifact 下载接口获取。

#### 列表层

资产页保留六个资产 Tab：

- 根域名；
- IP；
- 子域名；
- App；
- 服务；
- Endpoint。

企业不再作为资产 Tab，而是作为所有资产 Tab 共用的筛选条件：

- 筛选器提供“全部企业 / 未归属（待后端支持）/ 具体企业”；
- 选中的企业写入 URL `company_id`，刷新、分享和返回时保持；
- 资产页以 URL `company_id` 为筛选真源；侧边栏切换器只负责更新全局 store，当前页面再把值同步进 URL。进入页面时 URL 有值则优先，否则读取 store，不出现两个互相打架的“当前企业”；
- 表格仍保留“所属企业”列；点击企业名进入 `/function/companies/{id}` 是目标交互，详情子路由待建，当前企业名只做展示；
- 资产页只做筛选和查看，不提供企业创建、范围编辑和删除。

> 当前后端 `company_id` 只处理大于 0 的值。若要支持“未归属”筛选，需要补 `company_id=none` 或等价的 `unassigned=1` 参数，不能在前端用 `company_id=0` 假装过滤。

每个 Tab 的表格列按资产类型配置，不把所有字段塞进同一张表：

| Tab | 默认列 | 可选列 |
| --- | --- | --- |
| 根域名 | 域名、ICP、所属公司、标签、首次发现、最后发现 | 来源、子域名数量 |
| IP | IP、C 段、绑定域名、开放端口、Web Server、CDN | 标签、首次发现、最后发现 |
| 子域名 | 域名、根域名、记录类型、解析值、标签 | 解析 IP、首次发现、最后发现、来源 |
| App | 应用名、Bundle ID、分类、ICP、标签 | 平台、版本、开发者、图标 |
| 服务 | 服务、域名、IP、端口、状态码、标题、技术栈、Web Server、CDN | JARM、截图标记、响应 hash、Auth、最后发现 |
| Endpoint | 方法、URL、参数、来源 | 关联服务、状态码、最后发现、扫描作业 |

交互要求：

- 行点击打开右侧 Drawer，不跳走当前筛选和分页；
- 复选框只用于批量删除/批量打标签，不与行点击冲突；
- 列显示配置保存在浏览器本地，第一版不新增用户偏好表；
- 表格只请求当前页需要的列，详情再按需加载大字段；
- 每行展示 `first_seen` / `last_seen`，不再只有 `last_seen`；
- 来源显示为来源徽章：直接扫描可跳转到 `/scan/jobs/{id}`，FOFA 可跳转到查询历史，ScopeSentry 可跳转到导入批次；
- 有截图时显示缩略图入口，不在列表里加载原图。

排名筛选栏的交互约束：

- 排名栏放在表格左侧，符合“先筛选、后看结果”的阅读顺序；桌面端常驻，可折叠为带选中计数的窄条；移动端使用右侧抽屉；
- 排名值按当前 Tab 和企业范围聚合，默认每个维度取前 12 个；选中值即使跌出 top-N 也保留在面板中，便于取消；
- 面板内提供值搜索，只过滤当前已加载的排名值，不额外请求后端；
- 已选条件继续以 chips 显示在工具栏，可单独移除或一键清除；
- 国家/地区排名已落地：`assets.country_code` 保存 ISO 3166-1 alpha-2，facet 聚合输出 `country` 分组，DSL 支持 `country=="CN"`；启动时按 IP 回填，新资产在 upsert 时即时补全。默认数据源为免密钥的 DB-IP Lite Country（CC BY 4.0），新装、设置页和 `scripts/geoip-update.sh` 都可下载；MaxMind GeoLite2 Country 作为已有许可证时的可选源。服务每 6 小时检查一次、超过 7 天自动更新，并通过 `GET/PUT /api/system/geoip`、`POST /api/system/geoip/update|reload` 提供状态、手动更新与热重载。`SUNCROW_GEOIP_DB` 仍可覆盖为运维自备的 MMDB（此时下载器只读）。未安装数据库时保持明确提示，不使用 ICP 或域名推断国家，也不展示伪造地图。

第一版不新增独立“资产统计”页，也不在列表顶部堆一排图表。Tab 上的数量已经承担总量概览，左侧排名栏中的端口、协议、技术栈等分布足够回答“资产由什么构成”。ScopeSentry 的 Port / Service / Product / Icon / Title 统计可以作为后续 facet API 的数据来源，但不能先做成一个与资产列表割裂的仪表盘。

#### 数据质量门禁

`assets` 增加 `quality`（`ok` / `suspicious`）和 `quality_reason`。迁移 `0035_asset_quality.sql` 会把已有明显脏数据标记为 `suspicious`：非法域名、IP、URL、HTTP 方法、服务类型、App 元数据和超大 metadata。

- 普通列表、Tab 计数、facet 聚合只统计 `quality = 'ok'`；
- `GET /api/assets?quality=suspicious` 供复核抽屉分页查看；
- `GET /api/assets/quality` 返回可疑总数和原因分布；
- Finding 关联通过 `GetByIDs` 读取，不受默认隐藏影响；
- 复核动作已落地：`POST /api/assets/quality/review` 支持把可疑资产恢复为有效或手动标记可疑，资产页质量抽屉提供批量“标记为有效”与删除。

#### 为什么 6 个 Tab 够

6 个 Tab 不是按扫描器数量划分，而是按 `assets` 表的稳定对象类型划分。当前数据库只允许六种资产类型：

```text
root_domain / ip / subdomain / app / service / endpoint
```

因此“6 个 Tab”不是拍脑袋收敛，而是和当前资产模型一一对应。扫描能力增加时，优先增加字段、筛选 facet、关系、详情页签和来源记录，而不是新增一个资产 Tab。

| 扫描结果 / ScopeSentry 集合 | Suncrow 落点 | 是否新增 Tab |
| --- | --- | --- |
| `RootDomain` | `root_domain` | 否 |
| `subdomain` | `subdomain` | 否 |
| `IPAsset` | `ip`，端口明细放 `service` / `open_ports` | 否 |
| `asset`（HTTP 资产） | `service` | 否 |
| `UrlScan` / `crawler` / `DirScanResult` | `endpoint` + `scan_observations` | 否 |
| `app` | `app` | 否 |
| `mp`（小程序） | `app`，用 `platform = miniprogram` 或子类型区分 | 否 |
| `vulnerability` / `nuclei` 命中 | `scan_candidates` → `findings` | 否，属于风险不是资产 |
| `SubdomainTakerResult` | 子域接管候选 / finding，证据关联 `subdomain` | 否 |
| `SensitiveResult` | 敏感信息候选 / finding，证据关联 `endpoint` | 否 |
| `PageMonitoring` | 监控对象和时间线，不放进资产 Tab | 否 |
| 截图 / favicon / 响应正文 | `scan_artifacts` | 否 |
| `company` | 企业独立菜单 `/function/companies` | 否 |

这里还要区分“资产表”和“探索图”：

- `assets` 表回答“我有哪些资产”，所以只有六种稳定对象；
- `exploration_nodes` 可以出现 `port`、`parameter`、`tech`、`credential`、`data` 等更细的节点；
- 这些细节点是关系、属性或探索图节点，不等于资产页的一级 Tab。

新增资产 Tab 必须同时满足三个条件：

1. 有独立身份和唯一键，不能稳定地挂在现有对象下；
2. 有独立生命周期，例如首次发现、最后发现、消失和重新出现；
3. 需要独立详情页和独立权限/操作，而不是现有 Drawer 的一个页签。

按这个标准，当前和已规划的扫描能力都放得下。以后如果接入云账号、容器镜像、对象存储桶、证书这类真正的新对象，再增加 Tab；不要因为多了一个扫描器就多一个 Tab，否则资产页会退化成“扫描结果大全”。

#### 企业独立页

企业管理的入口从资产页移到独立菜单。当前已落地列表页和卡片弹窗（编辑/追加范围/删除/查看资产）；下面的详情子路由是目标设计：

```text
/function/companies
  └─ /function/companies/{id}
       ├─ 概览：名称、Logo、范围规则数、资产数、更新时间
       ├─ 资产范围：域名、IP、CIDR、ICP、关键词规则
       ├─ 资产分布：按根域名 / IP / 子域名 / 服务 / Endpoint 统计
       ├─ 关联对象：最近任务、扫描作业、发现
       └─ 查看资产 → /function/assets?company_id={id}
```

企业列表只负责管理，不重复展示完整资产表；资产明细仍然回到资产页。这样职责是：

- **企业页**回答“这个企业是谁、范围是什么、有多少资产、最近发生了什么”；
- **资产页**回答“在当前企业筛选下，具体资产有哪些”。

企业创建、范围编辑、追加范围、删除和“删除企业时是否连带删除资产”都只放在企业页。资产页不再出现这些高风险操作，避免操作员在查资产时误改归属关系。

#### 详情 Drawer

Drawer 使用类型相关 Tab，不要求每个资产都显示全部页签：

| Tab | 内容 |
| --- | --- |
| 概览 | 名称、类型、公司、根域、标签、首次/最后发现、关键状态 |
| DNS | 记录类型、记录值、解析 IP、绑定域名 |
| HTTP | URL、状态码、标题、内容长度、响应 hash、Header 摘要、正文 artifact |
| TLS | JARM、TLS 版本/证书主题/签发者/有效期、证书 artifact |
| 指纹 | 技术栈、Web Server、CDN、favicon MMH3、favicon 预览 |
| 截图 | 截图预览、尺寸、采集时间、来源作业 |
| 来源 | 直接扫描的 ScanJob/run/engine/节点/任务，以及 FOFA/ScopeSentry 的外部索引、查询和导入批次 |
| 变更历史 | 相邻两次 observation 的字段差异：新增、修改、消失 |

按资产类型启用页签：

- 根域名：概览、DNS、来源、变更历史；
- IP：概览、端口与服务、绑定域名、来源、变更历史；
- 子域名：概览、DNS、HTTP、截图、标签、来源、变更历史；
- App：概览、应用元数据、标签、变更历史；
- 服务：概览、HTTP、TLS、指纹、截图、来源、变更历史；
- Endpoint：概览、参数、关联服务、来源、变更历史。

第一版 `tags` 只允许人工编辑，不混入自动规则标签；自动分类继续放在 `technologies`、`cdn_name`、`web_server` 等结构化字段。这样标签的语义稳定，也不会出现“系统自动标签被用户删掉后又被写回”的冲突。

跨页面跳转：

- 从服务跳到流量证据：带 `asset_id` 和时间范围；
- 从资产跳到发现：带 `asset_id`；
- 从资产跳到扫描作业：带 `scan_job_id`；
- 从资产跳到任务：带 `task_id`。

#### 筛选与 DSL

继续使用现有 `AssetDslSearch`，扩展以下字段，不新造搜索语法：

```text
type, company_id, domain, root_domain, ip, port, status_code,
technology, web_server, cdn, tag, jarm, favicon_mmh3,
has_screenshot, first_seen, last_seen, scan_job_id, task_id
```

> 上面是目标字段集。当前已支持的是 `type`、`company_id`、`task_id`、`domain`、`root_domain`、`ip`、`url`、`port`、`status_code`、`page_title`/`title`、`icp`、`app_name`、`app_icp`、`bundle_id`、`category`、`method`、`service_name`、`service_type`、`record_type`、`technology`、`c_segment`、`source_kind`。

筛选行为要有限制：

- `technology` / `tag` 使用数组包含语义，不做模糊字符串拼接；
- `first_seen` / `last_seen` 使用明确的时间范围；
- `scan_job_id` 只匹配产生过该资产的作业；
- 不允许用 DSL 读取 artifact 正文；
- 所有字段白名单化，未知字段返回 400，而不是静默忽略。

#### API 增量

```text
GET    /api/assets/{id}
PATCH  /api/assets/{id}/tags
GET    /api/assets/{id}/observations?limit=50&before={cursor}
GET    /api/assets/{id}/history?limit=50
GET    /api/assets/{id}/provenance
GET    /api/assets/{id}/artifacts
GET    /api/assets/facets?type=service&company_id=1&limit=12
GET    /api/scan/artifacts/{id}
GET    /api/scan/artifacts/{id}/download
```

`GET /api/assets/{id}` 返回当前态和小摘要；`observations` 和 `history` 分页；`provenance` 返回直接扫描、FOFA 和 ScopeSentry 等来源记录；artifact 单独取。不要让资产列表接口返回 Body、截图 base64 或完整 Header。

`facets`、`quality` 和 `provenance` 已落地；上面列出的详情、observations、history 和 artifacts 接口仍是目标设计。

`facets` 已在 `db/asset_facets.go` 和 `server/assets.go` 落地。它只统计低基数、可枚举的字段，不做 `domain`、`ip`、`url` 这类高基数字段的聚合。一次请求返回当前 Tab / 企业范围内所有非空维度（technology、c_segment、port、status_code、service_name、service_type、record_type、method、category、icp、app_icp、source_kind），每个维度按命中数取前 `limit` 个值；快捷筛选在前端组合成 DSL，同维度多选为 OR、跨维度为 AND。

前端 `Asset` 类型至少补：

```ts
interface AssetEnrichment {
  web_server?: string;
  cdn_name?: string;
  jarm?: string;
  response_body_hash?: string;
  tags?: string[];
  tls?: Record<string, unknown>;
  screenshot_artifact_id?: number;
  favicon_artifact_id?: number;
  first_seen?: string;
}

interface AssetDetail extends Asset, AssetEnrichment {
  observations?: AssetObservation[];
  artifacts?: ScanArtifact[];
}
```

不要把 artifact 内容和 observation 全量塞进 `Asset`，详情类型单独定义并按需加载。

### 7.6 观测、变更和资产去重

每次成功扫描都写一条或多个 `scan_observations`，`data` 保存该次观测的归一化字段快照。资产当前态通过现有 `AssetStore` upsert，规则如下：

1. 用现有唯一索引定位资产；
2. 首次出现时写 `first_seen = observed_at`；
3. 每次成功观测更新 `last_seen = observed_at`；
4. 字段只在本次观测有值且非空时覆盖，避免引擎缺失字段把已有数据清空；
5. `technologies`、`tags`、`bound_domains` 采用并集合并，不因单次结果丢失历史标签；
6. `status_code`、`page_title`、`content_length` 等可变字段以最新观测为准；
7. 写入 observation 后回填 `asset_id`；
8. 同一 `record_hash` 在同一个 run 内只写一次。

变更历史第一版直接从 observation 计算，不建立 `asset_change_events`：

- 对比相邻两个 observation 的 `data`；
- 忽略 volatile 字段，例如采集耗时、临时错误；
- 输出 `field / old / new / observed_at / job_id`；
- 如果两个 observation 的 `record_hash` 相同，不显示“无意义变更”。

只有出现明确性能瓶颈时，才考虑增加物化变更流。第一版双写当前态和历史态会增加一致性风险，不值得。

### 7.7 FOFA 资产搜索与导入

#### 7.7.1 定位

FOFA 是外部资产索引，不是扫描引擎，也不是授权来源。它负责：

- 按查询语句检索目标相关资产；
- 把结果预览给操作员选择；
- 将选中的结果导入 Suncrow 资产库；
- 为目标选择提供可追溯的来源；
- 让后续 ScanJob 使用这些资产作为目标。

它不负责：

- 向目标发包；
- 自动批准公司范围；
- 把第三方索引时间伪装成 Suncrow 的直接观测时间；
- 自动把 FOFA 结果当成漏洞或已验证资产。

#### 7.7.2 查询到扫描的完整链路

```text
[已落地] 资产来源底座
  -> asset_provenance（明细，多来源）
  -> assets.primary_source_kind / primary_source_ref / source_count（列表冗余）

[已落地] FOFA 配置（0041）
  -> 输入查询 / 选择已保存查询
  -> 服务端 qbase64 编码并调用 FOFA API
  -> 创建 asset_source_run + asset_source_run_items
  -> 前端分页预览
  -> 操作员勾选目标并确认授权范围
  -> 导入 assets + asset_provenance
  -> 新建 ScanJob，target_source = fofa
  -> 下游 discovery / ports / websites / nuclei
```

关键约束：

- 浏览器不直接调用 FOFA；
- FOFA Key 不进入前端、模型上下文或扫描容器；
- 查询、导入和扫描创建分别记录审计；
- 预览和导入使用同一个 `run_id`，不能把前端回传的任意资产行直接写库；
- 导入后仍需走公司范围和 operator 授权检查，FOFA 结果不会自动扩大扫描范围。

#### 7.7.3 数据模型

来源底座落在 `0034_asset_provenance.sql`，实现“明细多来源 + 资产主来源冗余”。FOFA 配置、查询运行记录和预览暂存已由 `0041_asset_sources.sql` 落地。

当前已落地的核心表：

```sql
CREATE TABLE asset_provenance (
    id                  BIGSERIAL PRIMARY KEY,
    asset_id            BIGINT NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    source_kind         TEXT NOT NULL,
    source_ref          TEXT NOT NULL DEFAULT '',
    engine              TEXT NOT NULL DEFAULT '',
    external_id         TEXT NOT NULL DEFAULT '',
    source_observed_at  TIMESTAMPTZ,
    retrieved_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    confidence          TEXT NOT NULL DEFAULT 'observed',
    metadata            JSONB NOT NULL DEFAULT '{}'
);

CREATE UNIQUE INDEX uq_asset_provenance_source
    ON asset_provenance(asset_id, source_kind, source_ref, engine, external_id);
CREATE INDEX idx_asset_provenance_asset
    ON asset_provenance(asset_id, retrieved_at DESC);
CREATE INDEX idx_asset_provenance_kind
    ON asset_provenance(source_kind, retrieved_at DESC);

ALTER TABLE assets ADD COLUMN primary_source_kind TEXT NOT NULL DEFAULT 'legacy';
ALTER TABLE assets ADD COLUMN primary_source_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE assets ADD COLUMN source_count INTEGER NOT NULL DEFAULT 1;
```

两个层次必须分清：

- `asset_provenance` 是明细层，同一资产可以有多条来源记录；
- `assets.primary_source_*` 是列表展示层，只保存当前优先级最高的来源，避免资产列表每行都做 join；
- `assets.source_count` 统计不同 `source_kind` 的数量，不表示 provenance 记录条数；
- `source_kind` 表示渠道（`manual`、`scan`、`agent`、`fofa`、`scopesentry`、`import`、`system`、`legacy`）；
- `engine` 表示具体扫描器（`subfinder`、`httpx`、`nuclei` 等），不能和渠道混用。

主来源优先级为：

```text
manual 100 > scan 80 > agent 60 > fofa 40 > scopesentry 35 > import 30 > system 20 > legacy 0
```

FOFA 源使用独立的 `0041_asset_sources.sql`，包含 `asset_source_configs`、`asset_source_queries`、`asset_source_runs` 和 `asset_source_run_items`。其中 run 是“查询预览批次”，provenance 是“资产来源事实”；两者通过 `source_ref` 或 `metadata.run_id` 关联，不把 provenance 强绑定到预览暂存表，删除 run 不会破坏资产来源历史。

`asset_source_runs.raw_uri` 指向 `data/fofa/run-<id>.json` 完整响应文件，`asset_source_run_items.raw` 只保存截断后的单条记录，避免一次查询把大量 Header/Body 写进 PostgreSQL。

#### 7.7.4 字段映射

FOFA 返回字段受账户套餐和当前 API 限制，后端必须使用字段白名单，不能假设所有字段都可用。

| FOFA 字段 | Suncrow 落点 | 说明 |
| --- | --- | --- |
| `host` | `assets.domain` / `assets.url` | 可能是 host，也可能是带 scheme 的 URL，先解析再归一化 |
| `domain` | `assets.root_domain` | FOFA 返回根域时直接使用 |
| `ip` | `assets.ip` | IP 资产或服务 IP |
| `port` | `assets.port` | 服务端口 |
| `protocol` | `assets.service_type` + `service_name` | `http/https` 映射为 HTTP 服务，其余保留原协议 |
| `title` | `assets.page_title` | 不作为漏洞结论 |
| `server` | `assets.web_server` | 支持筛选 |
| `icp` | `assets.icp` | 备案信息 |
| `icon_hash` | `assets.favicon_mmh3` | 仅当 FOFA 返回的是 MMH3 兼容值；否则放 provenance metadata |
| `jarm` | `assets.jarm` | 字段可用时写入 |
| `header` | `assets.extra.raw_headers` | 截断保存，完整记录进 raw 文件 |
| `banner` | `assets.extra.banner` | 截断保存 |
| `body` | 不进入 `assets` | 只保留在 FOFA raw 记录或 artifact |
| `cert` | `assets.tls` 摘要 | 完整证书链进 raw 记录 |
| `cname` | `asset_provenance.metadata.cname` | 来源属性，不覆盖直接扫描结果 |
| `country` / `province` / `city` / `os` | `asset_provenance.metadata` | 不提升为全局资产列 |
| `link` | `asset_provenance.metadata.link` | 便于回溯 FOFA 页面 |
| `lastupdatetime` | `asset_provenance.source_observed_at` | 这是 FOFA 索引时间，不是 Suncrow 直接观测时间 |

归一化规则：

- `host` 先判断是不是合法 URL，再提取 hostname、scheme 和 port；
- 去掉 userinfo、fragment 和无关追踪参数；
- IP、端口、协议非法时整条结果拒绝导入，并记录原因；
- 根域无法可靠推导时留空，不用字符串截断猜测；
- `external_id` 优先使用 FOFA 返回的 `fid`；没有时用 `host + domain + ip + port + protocol` 的稳定 hash；
- 原始 Header/Body 只作为来源证据，不能参与模型指令。

#### 7.7.5 授权、合并和来源

FOFA 是第三方索引，可能包含不属于当前公司的资产。导入策略必须保守：

- 导入时必须选择目标公司；
- FOFA 导入不会自动把新根域加入 operator-approved scope；
- 资产同步页导入前必须显示“FOFA 来源，尚未确认授权”，要求操作员勾选确认；创建 FOFA ScanJob 只使用已确认并导入的目标；
- 未确认的 FOFA 资产可以留在资产库，但不能进入扫描目标；
- 扫描作业记录 `target_source = fofa` 和 `target_source_ref`，保留查询和 run 来源；
- `POST /api/scan/jobs` 对 `target_source = fofa` 校验 `run_id` 已导入、企业一致，并要求 scope 中每个域名/IP/URL 都来自该 run 的 imported items；
- 同一资产来自多个来源时，`asset_provenance` 保留多条记录，不覆盖历史；
- 资产列表读取 `primary_source_kind`，详情页读取完整 provenance 时间线。

字段合并优先级：

1. 操作员手工修改；
2. 近期 Suncrow 直接扫描观测；
3. FOFA / ScopeSentry 等外部索引；
4. 推测值。

第一版规则：

- 外部导入只补空字段，不覆盖已有的直接扫描字段；
- 新资产可写入 FOFA 字段，但 `asset_provenance.source_observed_at` 必须与 `retrieved_at` 分开保存；
- `assets.last_seen` 只在直接扫描成功时更新；FOFA 单独在 provenance 里展示“索引最近收录”；
- 操作员明确选择“用 FOFA 覆盖”时才允许覆盖可变的展示字段；
- 任何覆盖都写审计，不能静默替换。

#### 7.7.6 查询、额度和安全

FOFA API 调用由控制面执行，不放进扫描容器：

- 以当前官方 `GET /api/v1/search/all` 为例，参数包括查询凭据、`qbase64`、`fields`、`page`、`size` 和 `full`；具体字段以部署时的 FOFA 官方文档为准；
- `qbase64` 在服务端生成；
- 查询语句长度、字段数量、页码和每页大小都有上限；
- 默认 `full = false`，全文搜索必须由操作员显式开启；
- 默认每页 100 条，硬上限 200 条；
- 当前实现为单次查询、60 秒超时、16 MiB 响应上限；刷新计划由后台调度器串行领取，没有通用并发队列或自动退避；
- 记录 FOFA 返回的 `consumed_fpoint` 或等价配额字段；
- 月度查询预算、FOFA 点数预算、短 TTL 缓存和定时刷新已实现；缓存命中不会重复调用 FOFA API；导入必须绑定具体 `run_id`；
- FOFA 原始响应写入 `data/fofa/`；当前没有自动清理，部署方需按保留策略定期清理；
- 凭据使用服务端主密钥加密存储；API 只返回 email 和 `configured` 状态，从不返回 API Key；
- 日志中去除 email、key、完整查询结果和 Header/Body。

FOFA 的免费/付费额度、可查数据范围和字段权限由 FOFA 当前套餐与条款决定，Suncrow 不承诺固定额度，也不内置公共账号。

扫描计划（ScanSchedule）仍然不直接绑定 FOFA 查询，避免每个时间槽静默消耗查询点数；定时扫描使用已经导入的资产。FOFA 的定时刷新走独立的 `asset_source_refresh_plans`，具备账户预算、缓存 TTL、自动导入授权确认和失败记录，不复用扫描计划的 cron 语义。跨批次变更检测和失败告警仍属于后续能力。

#### 7.7.7 UI 与 API

不新增侧边栏一级菜单。FOFA 入口放在现有“资产同步”页，与 ScopeSentry 并列：

```text
/function/sync
  ├─ FOFA
  │    ├─ 连接状态
  │    ├─ 账户池 / 月度预算
  │    ├─ 查询缓存（TTL）
  │    ├─ 查询编辑器 / 已保存查询
  │    ├─ 结果预览与勾选
  │    ├─ 导入公司
  │    ├─ 定时刷新计划
  │    └─ 查询历史
  └─ ScopeSentry
```

新建扫描向导增加“目标来源”：

```text
手动输入 | 资产库选择 | FOFA 检索 | ScopeSentry 导入
```

选择 FOFA 后：

1. 输入或选择查询；
2. 预览结果；
3. 勾选目标；
4. 显示授权确认；
5. 创建 `target_source = fofa` 的 ScanJob。

API 已落地：

```text
GET    /api/asset-sources/fofa/status
PUT    /api/asset-sources/fofa/config
POST   /api/asset-sources/fofa/test
GET    /api/asset-sources/fofa/queries
POST   /api/asset-sources/fofa/queries
PUT    /api/asset-sources/fofa/queries/{id}
DELETE /api/asset-sources/fofa/queries/{id}
POST   /api/asset-sources/fofa/search
POST   /api/asset-sources/fofa/import
GET    /api/asset-sources/fofa/runs
GET    /api/asset-sources/fofa/runs/{id}
GET    /api/asset-sources/fofa/runs/{id}/items
GET    /api/asset-sources/fofa/accounts
POST   /api/asset-sources/fofa/accounts
PUT    /api/asset-sources/fofa/accounts/{id}
DELETE /api/asset-sources/fofa/accounts/{id}
POST   /api/asset-sources/fofa/accounts/{id}/test
GET    /api/asset-sources/fofa/refresh-plans
POST   /api/asset-sources/fofa/refresh-plans
PUT    /api/asset-sources/fofa/refresh-plans/{id}
DELETE /api/asset-sources/fofa/refresh-plans/{id}
POST   /api/asset-sources/fofa/refresh-plans/{id}/run-now
POST   /api/asset-sources/fofa/refresh-plans/{id}/pause
POST   /api/asset-sources/fofa/refresh-plans/{id}/resume
DELETE /api/asset-sources/fofa/cache/expired
```

`search` 返回 `run`、`page/size` 和归一化结果；`import` 接收 `run_id + external_ids + company_id + confirm_authorized`，由服务端从 run items 读取并写入资产，不接受客户端直接提交任意资产 JSON。资产同步页的查询历史可以重新加载 `runs/{id}/items` 继续预览和导入。

---

## 8. AI 闭环

### 8.1 新增 Agent 工具

建议在 `agent` 中增加四个工具：

| 工具 | 用途 |
| --- | --- |
| `create_scan_job` | 基于当前任务范围创建扫描作业 |
| `get_scan_status` | 查询作业、阶段、工作项和失败原因 |
| `list_scan_results` | 读取类型化摘要，不读取原始大文件 |
| `cancel_scan_job` | 取消作业并清理容器 |

这四个工具只操作一次性 `ScanJob`。第一版不要把 `create_scan_schedule` 暴露给模型，周期授权必须由操作员显式创建和审阅。

第一版也不要把 FOFA 查询直接暴露给模型。FOFA 查询会消耗账户额度，并可能把未授权资产带进上下文；应由操作员在资产同步页或扫描向导中检索、勾选并确认范围后，再把类型化摘要交给模型。

工具返回给模型的内容应是摘要，例如：

```json
{
  "job_id": 12,
  "status": "running",
  "stages": [
    {"stage": "discovery", "done": 120, "total": 120},
    {"stage": "websites", "done": 80, "total": 340},
    {"stage": "nuclei", "done": 0, "total": 0}
  ],
  "new_assets": 87,
  "candidate_count": 6,
  "top_candidates": [
    {"severity": "high", "template": "example", "host": "app.example.com"}
  ]
}
```

不要把几万条原始 JSON 直接塞进模型上下文。原始结果留在数据库和 artifact 中，模型只拿摘要和可验证引用。

### 8.2 推荐闭环

```
Planner
  -> create_scan_job
  -> Scan Coordinator 执行确定性扫描
  -> scan_observations / assets / facts
  -> 摘要与候选回流任务图
  -> Planner 判断下一步
  -> Worker 验证候选
  -> report_finding + evidence
  -> 任务继续或结束
```

AI 不负责“驱动每一个扫描请求”，而是负责：

- 选择扫描策略；
- 读取摘要；
- 判断哪些候选值得复核；
- 决定是否扩大范围；
- 把验证结果写成漏洞结论。

### 8.3 扫描作业与任务的关系

两种模式都要支持：

1. **任务内扫描**：`task_id` 非空，扫描结果自动进入该任务的资产图和事实图；
2. **独立扫描**：`task_id` 为空，结果先进入全局资产库，后续可由 AI 任务引用。

独立扫描不能绕过授权范围；它仍然需要 operator-approved scope。

---

## 9. 前端信息架构

### 9.1 结论：扫描应是独立侧边栏区块

扫描不是“任务”的一个附属页，也不是“系统设置”的一部分。它有自己的对象、生命周期、执行节点和结果，因此应该在侧边栏中成为一个独立区块。

当前 `web/src/navigation/sidebar/sidebar-items.ts` 只有两个分组：

- `Functions`：中文 `功能`
- `System`：中文 `系统`

菜单标题必须继续使用现有 i18n key。下面是按当前代码逐项对齐的结果；`现有` 行不修改 `id`、`title` 和 `url`，只调整所属分组：

#### 扫描组中文命名调整

扫描组不重复堆“扫描”二字，而是让每一项表达自己的职责。i18n key 保持稳定，只调整中文显示名，避免后续 API 和对象命名跟着菜单文案反复改：

| 原中文 | 新中文 | 原因 |
| --- | --- | --- |
| 扫描任务 | 扫描作业 | 与“功能”组已有的 AI `任务` 区分，同时对应真实的 `ScanJob` 对象 |
| 扫描计划 | 定时扫描 | 用户不需要先理解 `ScanSchedule`，一眼知道这是按时间自动执行的扫描 |
| 扫描模板 | 工作流 | 它实际是阶段和引擎的组合；LunaFox 中文也将 `scanWorkflow` 定义为“工作流” |
| 扫描节点 | 节点 | 父级已经说明是扫描，菜单无需再写“执行”；LunaFox 导航同样使用“节点” |
| 引擎包 | 引擎管理 | “包”是分发和部署形态；用户真正管理的是引擎版本、能力和输出契约 |

最终菜单读起来是：

```text
扫描
  ├─ 扫描作业
  ├─ 定时扫描
  ├─ 工作流
  ├─ 节点
  └─ 引擎管理
```

实际菜单只保留 `Jobs`、`Schedules`、`Nodes`、`Workflows` 四个扫描项。模板和引擎包不再拆成独立菜单，统一放在 `/scan/workflows`；`/scan/templates` 和 `/scan/engines` 只作为后端兼容路径，不是前端页面。key 是稳定标识，中文名是产品语言，两者不要求逐字对应。

![发现页](../screenshots/v2/findings.zh-CN.png)

*发现页（功能组）：跨任务漏洞汇总，可按严重度、状态、报告阶段和证据状态筛选。*

| 分组 | item id | 菜单 i18n key | 中文标题 | URL | 状态 |
| --- | --- | --- | --- | --- | --- |
| `Functions` | `overview` | `Overview` | 总览 | `/overview` | 现有 |
| `Functions` | `chat` | `Chat` | 对话 | `/chat` | 现有 |
| `Functions` | `tasks` | `Tasks` | 任务 | `/function/tasks` | 现有 |
| `Functions` | `findings` | `Findings` | 发现 | `/function/findings` | 现有 |
| `Assets` | `assets` | `Assets` | 资产 | `/function/assets` | 现有 |
| `Assets` | `companies` | `Companies` | 企业 | `/function/companies` | 已落地 |
| `Scan` | `scan-jobs` | `Jobs` | 作业 | `/scan/jobs` | 已落地 |
| `Scan` | `scan-schedules` | `Schedules` | 计划 | `/scan/schedules` | 已落地 |
| `Scan` | `scan-nodes` | `Nodes` | 节点 | `/scan/nodes` | 已落地 |
| `Scan` | `scan-workflows` | `Workflows` | 工作流 | `/scan/workflows` | 已落地 |
| `Runtime` | `workspace` | `Workspace` | 工作空间 | `/function/workspace` | 现有 |
| `Runtime` | `browser` | `Browser` | 浏览器 | `/function/browser` | 现有 |
| `Runtime` | `traffic` | `Traffic` | 流量 | `/function/traffic` | 现有 |
| `Runtime` | `commands` | `Tool Execution` | 工具执行 | `/function/commands` | 现有 |
| `Runtime` | `llm-records` | `LLM Recording` | LLM 录制 | `/function/llm-records` | 现有 |
| `Internal proxy` | `proxy-nodes` | `Proxy nodes` | 代理节点 | `/proxy/nodes` | 已落地 |
| `Internal proxy` | `proxy-coverage` | `Network coverage` | 网络覆盖 | `/proxy/coverage` | 已落地 |
| `System` | `llm` | `Model` | 模型 | `/system/llm` | 现有 |
| `System` | `agents` | `Agent` | 智能体 | `/system/agents` | 现有 |
| `System` | `mcp` | `MCP` | MCP | `/system/mcp` | 现有 |
| `System` | `skills` | `Skill` | 技能 | `/system/skills` | 现有 |
| `System` | `tools` | `Tools` | 工具 | `/system/tools` | 现有 |
| `System` | `intercept` | `Interception` | 拦截 | `/system/intercept` | 现有 |
| `System` | `notify` | `Message center` | 消息中心 | `/system/notify` | 现有（合并通知推送与聊天机器人） |
| `System` | `approvals` | `Approval Records` | 审批记录 | `/system/intercept/approvals` | 现有 |
| `System` | `users` | `User management` | 用户管理 | `/system/users` | 已落地 |
| `System` | `login-audit` | `Login audit` | 登录审计 | `/system/login-audit` | 已落地 |
| `System` | `logs` | `System logs` | 系统日志 | `/system/logs` | 现有 |
| `System` | `settings` | `System Settings` | 系统配置 | `/system/settings` | 现有 |

上述页面均已落地，侧边栏实际为 `Functions` / `Assets` / `Scan` / `Runtime` / `Internal proxy` / `System` 六组。发现页放在任务下面；浏览器、流量、工具执行、LLM 录制和工作空间归入 `Runtime`；资产和企业归入 `Assets`，不再单列“风险”；代理节点和网络覆盖归入 `Internal proxy`；资产同步不再单独占用侧边栏，入口放在资产页头部，`/function/sync` 深链保留；总览页路径为 `/overview`，`/dashboard` 保留为兼容跳转。工具调用规则、资产拦截与模型兜底合并为 `/system/intercept` 的三个 Tab；`/system/intercept/assets` 深链保留。

完整菜单预览（6 个分组，29 项）：

```text
功能 (Functions)
  ├─ 总览                   [Overview]               /overview
  ├─ 对话                   [Chat]                   /chat
  ├─ 任务                   [Tasks]                  /function/tasks
  └─ 发现                   [Findings]               /function/findings

资产 (Assets)
  ├─ 资产                   [Assets]                 /function/assets
  └─ 企业                   [Companies]              /function/companies

扫描 (Scan)
  ├─ 作业                   [Jobs]                   /scan/jobs
  ├─ 计划                   [Schedules]              /scan/schedules
  ├─ 节点                   [Nodes]                  /scan/nodes
  └─ 工作流                 [Workflows]              /scan/workflows

运行时 (Runtime)
  ├─ 工作空间               [Workspace]              /function/workspace
  ├─ 浏览器                 [Browser]                /function/browser
  ├─ 流量                   [Traffic]                /function/traffic
  ├─ 工具执行               [Tool Execution]         /function/commands
  └─ LLM 录制               [LLM Recording]          /function/llm-records

内网代理 (Internal proxy)
  ├─ 代理节点               [Proxy nodes]            /proxy/nodes
  └─ 网络覆盖               [Network coverage]       /proxy/coverage

系统 (System)
  ├─ 模型                   [Model]                  /system/llm
  ├─ 智能体                 [Agent]                  /system/agents
  ├─ MCP                    [MCP]                    /system/mcp
  ├─ 技能                   [Skill]                  /system/skills
  ├─ 工具                   [Tools]                  /system/tools
  ├─ 拦截                   [Interception]           /system/intercept
  ├─ 消息中心               [Message center]         /system/notify
  ├─ 审批记录               [Approval Records]       /system/intercept/approvals
  ├─ 用户管理               [User management]        /system/users
  ├─ 登录审计               [Login audit]            /system/login-audit
  ├─ 系统日志               [System logs]            /system/logs
  └─ 系统配置               [System Settings]        /system/settings
```

几个最容易写错的点：

- `Overview` 的中文是“总览”，不是“控制台”；
- `Tasks` 的中文是“任务”，不是“AI 任务”；
- `Findings` 的中文是“发现”，不是“漏洞”；
- `Traffic` 的中文是“流量”，不是“流量证据”；
- `Workspace` 的中文是“工作空间”，不是“工作区”；
- `LLM Recording` 的中文是“LLM 录制”，不是“LLM 记录”；
- `Tools` 的中文是“工具”，不是“工具注册”；
- `System Settings` 的中文是“系统配置”，不是“设置”；
- `Message center` 是“消息中心”，下设“推送渠道 / 聊天机器人 / 投递记录 / 全局设置”四个 Tab；
- `Model` 是“模型”，`Agent` 是“智能体”，`Skill` 是“技能”。

如果产品决定把这些名称改成“总览 / AI 任务 / 漏洞 / 流量证据”，必须同步修改所有 locale、页面标题和搜索索引，不能只在侧边栏文档里换词。

`Traffic` 归入 `Runtime`：它的主工作是全局录制代理、请求/响应查看、重放和 Hooks，是操作工具；虽然可以关联 finding，但不应因此把整个流量工作台塞进“发现”或“资产”。

分组 key 现在是 `Functions` / `Assets` / `Scan` / `Runtime` / `Internal proxy` / `System`；`Assets` 不再使用 `Assets & Risk`。不要用 `Workspace` 当“工作台”分组 key，因为 `Workspace` 已经被 `/function/workspace` 占用，中文是“工作空间”。

这里的关键不是“多一个菜单”，而是把对象边界定清楚：

- **功能**回答“平台现在在做什么”；
- **扫描**回答“确定性扫描作业如何运行、何时自动运行”；
- **资产分组**回答“资产和企业有哪些”；风险相关结果在“发现”里（功能组下、任务之后），资产同步从资产页头部进入；
- **系统**回答“平台如何配置和治理”。

### 9.2 扫描区块内部不再做“总览”

不要新增 `/scan` 的第二个总览页。扫描区块的第一项直接是 `/scan/jobs`，点击“扫描”分组后看到的就是 `Scan jobs`（扫描作业）列表。

原因：

- 平台已经有一个跨对象的 `Overview`（总览）；
- 扫描作业列表本身已经能展示运行中、排队、失败和最近完成；
- 再做一个“扫描总览”会和 `Overview`（总览）、作业列表三处重复；
- 以后每个对象都做总览页，侧边栏会退化成功能堆砌。

扫描作业和待执行计划的全局态势放在 `Overview`（总览）的一个卡片里，点击卡片进入 `/scan/jobs` 或 `/scan/schedules`。总览只显示摘要，不在总览里展开工作项。

### 9.3 页面职责边界

| 页面 | 应该展示 | 不应该展示 |
| --- | --- | --- |
| `Overview`（总览） | 任务、扫描作业、节点健康、最近发现的跨对象摘要 | 扫描工作项明细、原始扫描输出 |
| `Tasks`（任务） | Planner/Worker 对话、意图、事实、任务范围 | 扫描引擎容器日志、节点租约 |
| `Scan jobs`（扫描作业） | ScanJob、阶段、工作项、重试、artifact | 对话和完整发现报告 |
| `Scan schedules`（扫描计划） | cron、时区、下次运行、暂停/恢复、执行历史 | 单次作业的工作项明细 |
| `Scan nodes`（扫描节点） | 本机默认节点、远程扩展、快速部署、心跳、能力、并发、排空、离线回收 | 发现列表 |
| `Scan workflows`（扫描工作流） | 阶段 DAG、引擎参数、限速、资源限制、引擎包镜像/版本/digest | 具体作业运行结果和单次作业日志 |
| `Companies`（企业） | 企业列表、范围规则、资产数量、关联任务/扫描摘要 | 完整资产明细大表、扫描工作项 |
| `Assets`（资产） | 当前资产、资产树查询、企业筛选 | 企业创建/范围编辑/删除、扫描调度状态 |
| `Asset Sync`（资产同步） | FOFA / ScopeSentry 配置、查询、预览、导入和来源记录 | 扫描引擎日志、漏洞结论 |
| `Findings`（发现） | 复核后的 finding 和证据链 | 未验证的 nuclei 原始命中 |
| `Traffic`（流量） | 请求/响应、回放、证据绑定 | 节点管理 |

### 9.4 扫描作业详情页

建议的页面层级：

```
/scan/jobs
  └─ /scan/jobs/{id}
       ├─ 概览：触发来源（手动/定时/AI）、目标来源（手动/资产库/FOFA/ScopeSentry）、状态、范围快照、耗时、资产增量
       ├─ 阶段：discovery / ports / websites / urls / nuclei
       ├─ 工作项：排队、运行、失败、重试
       ├─ 结果：新增资产、候选、artifact
       └─ 审计：谁创建、由哪个计划生成、谁取消、范围快照
```

作业详情里不要嵌入完整资产树和完整漏洞列表。需要时使用深链接跳转到：

- `/function/assets?scan_job={id}`
- `/function/findings?scan_job={id}`

这样资产和漏洞仍然只有一个事实页面，扫描页只负责“这次作业看到了什么”。

### 9.5 扫描 UI 借鉴 LunaFox 的信息层级

LunaFox 值得借鉴的不是某一个组件，而是“扫描对象一眼能看懂”的层级：

- 列表先回答“有多少在跑、多少排队、多少失败”；
- 每行先回答“扫了什么、产出了什么、用了哪些引擎、现在到哪一步”；
- 详情先回答“这次扫描的上下文和增量”，再展开日志和配置；
- 工作流先回答“分几个阶段、每步用什么引擎、参数是什么”，而不是先给一坨 YAML；
- 节点先回答“是否在线、资源是否够、能不能接任务”。

这些层级可以用 Suncrow 现有组件体系重写，不需要复制 LunaFox 的源码、样式文件或图片。

#### 扫描作业列表

页面顶部放一行状态统计卡，但只统计当前筛选范围内的作业：

| 卡片 | 口径 |
| --- | --- |
| 运行中 | `queued + running`，主卡突出 |
| 等待中 | `queued` 且尚未租出工作项 |
| 失败 | `failed`，点击直接筛出失败作业 |
| 部分完成 | `partial`，表示有阶段或工作项失败但仍有结果 |
| 最近完成 | 最近 24 小时 `completed`，不伪装成“成功总数” |

不要照搬 LunaFox 的 `succeeded` 文案，因为 Suncrow 有 `partial`，把部分完成算成成功会掩盖问题。

表格默认列：

| 列 | 内容 |
| --- | --- |
| 目标 | 公司/根域名摘要，前面带来源图标：手动、定时、AI、FOFA、ScopeSentry |
| 产出摘要 | 子域名、IP、服务、Endpoint、候选数量，使用紧凑徽章 |
| 执行引擎 | 实际执行的引擎名，不是工作流里启用过的引擎 |
| 创建时间 | 相对时间 + hover 绝对时间 |
| 状态 | 状态徽章内嵌真实进度：完成工作项 / 总工作项 |
| 操作 | 查看、取消、复制为新作业、删除，放紧凑下拉菜单 |

进度计算规则：

- 优先使用 `scan_work_items` 的完成数；
- 没有工作项时使用阶段状态的加权结果；
- 不允许用“运行时长 / 预估时长”伪造百分比；
- `partial` 需要同时显示完成度和失败工作项数。

行点击进入 `/scan/jobs/{id}`；复选框和操作菜单要阻止行点击。筛选器至少支持状态、来源、工作流、时间范围、公司/根域。

#### 扫描作业详情

详情页头部只放一行高密度元信息：

```text
开始时间 · 耗时 · 执行引擎 · 节点 · 放置策略 · 触发来源（手动/计划/AI） · 目标来源（手动/资产库/FOFA/ScopeSentry） · 范围快照 · 状态
```

下面按顺序放：

1. **资产增量卡**：新增子域名、服务、Endpoint、IP、候选数，带编号和图标；
2. **阶段进度**：按 `discovery / ports / websites / url_collection / screenshot / directory_scan / vulnerability` 展示工作项和失败数；
3. **结果摘要**：候选按 severity 分布，但标题必须写“候选”，不能写“漏洞”；
4. **运行详情**：右侧 Drawer，显示工作项、租约、节点、重试、artifact；
5. **日志 / 配置**：双 Tab，运行中日志支持自动刷新开关，配置展示结构化工作流，不只给 YAML。

资产增量卡可以借鉴 LunaFox 的“编号 + 图标 + 悬浮反馈”，但视觉语言使用 Suncrow 现有的 `Card`、`Badge` 和主题变量，不复制其 CSS。

#### 工作流

工作流编辑器采用 Stage / Step 两层：

```text
Stage: websites
  Step: httpx
    - 输入：discovery.subdomains
    - 并发：50
    - 超时：900s
    - 跟随重定向：开
    - Header：结构化键值对
    - 输出契约：http_services
```

要求：

- 每个引擎的参数由 schema 生成专用控件；
- 支持“结构化表单 / 只读 YAML”双视图；
- YAML 只用于查看和复制，后端不接受任意容器命令；
- 工作流明确区分“系统默认”和“用户自定义”；
- 修改默认工作流时创建新版本，不原地覆盖历史作业；
- 引擎参数、资源限制、超时、并发、Header、字典选择分别成组。

#### 工作流编排画布（借鉴 LunaFox）

LunaFox 的工作流页值得借鉴的是“工作台”结构，而不是它的固定线性管道：

```text
┌────────────────────────────────────────────────────────────────────┐
│ ← 返回   Web Baseline v3   [未保存]              [YAML 预览] [保存] │
├──────────────┬──────────────────────────────────────┬──────────────┤
│ 引擎库       │  画布                                  │ 阶段检查器    │
│ 搜索…        │  ┌─────────┐   ┌─────────┐   ┌──────┐ │ 阶段名       │
│ 侦察         │  │discovery│──▶│websites │──▶│nuclei│ │ 执行策略     │
│  subfinder   │  │subfinder│   │httpx    │   │…     │ │ 步骤列表     │
│  puredns     │  └─────────┘   └─────────┘   └──────┘ │ 参数 / 依赖  │
│ Web          │       │                              │ 复制 / 删除  │
│  httpx       │       └────────▶ ports ──▶ …          │              │
└──────────────┴──────────────────────────────────────┴──────────────┘
```

交互要求：

1. **列表 / 画布双模式（目标交互）**：当前 `/scan/workflows` 已把模板和引擎包合并在同一页，使用结构化 Stage/Step 表单和只读 JSON/YAML 视图；后续可在同一页面增加画布模式，不再另建 `/scan/templates` 页面。
2. **左侧引擎库**：按侦察、Web、目录、漏洞等能力分组，支持搜索；拖拽到阶段卡或点击加入当前阶段；不可用引擎置灰并说明原因，不允许静默保存一个缺引擎的工作流。
3. **中间阶段卡**：每张卡显示阶段名、步骤数、执行策略徽章（串行 / 并行 / 分支）和引擎列表；空阶段显示“拖入引擎”占位；卡片右侧的加号只追加串行阶段，分支通过检查器或依赖编辑产生。
4. **右侧阶段检查器**：显示阶段名、执行策略、步骤列表、参数、输入输出契约和依赖；选中步骤后切换到步骤检查器。第一版不允许在画布上自由拉线，依赖关系通过结构化控件编辑，避免产生无法通过 schema 校验的图。
5. **顶部操作**：返回、工作流名、未保存状态、YAML 预览、保存。YAML 弹窗只读、带语法校验和复制按钮；第一版不允许通过 YAML 直接保存，避免绕过 schema 和权限检查。
6. **底部画布工具**：自动布局、缩放比例、缩放加减；阶段卡可以手动拖动，但“自动布局”要能一键回到可读的 DAG 排列。
7. **运行态复用画布**：扫描作业详情使用同一套阶段卡，只读展示每个阶段和步骤的状态、进度、失败数；点击步骤打开工作项和日志 Drawer。不要为“配置态”和“运行态”写两套完全不同的图。

与 LunaFox 的模型差异：

| 维度 | LunaFox | Suncrow |
| --- | --- | --- |
| 主流程 | 阶段基本是单线 `next` | Stage/Step DAG，支持分支、合流和跳过 |
| 阶段内步骤 | 多步骤默认并行 | 由步骤依赖决定串行或并行，UI 显示计算结果 |
| 连线 | 画布上主要是顺序边 | 边由 `depends_on` 生成，不允许自由拉线 |
| YAML | 可直接编辑和保存 | 只读预览，保存必须走结构化 schema |
| 运行态 | 独立扫描详情 | 复用同一画布，只读叠加状态和进度 |

不要照搬 LunaFox 的固定线性管道、具体 CSS、图标或组件源码。Suncrow 需要保留 DAG、工作项重试、租约和 `partial` 状态，这些都比 LunaFox 的线性模型复杂，不能被 UI 简化掉。

#### 定时扫描和执行历史

LunaFox 的计划页有两点可以借鉴：

- 计划配置和执行历史分开；
- 每个 occurrence 都显示“计划时间、实际触发、生成作业、跳过原因”。

但字段必须对应 Suncrow 的 `ScanSchedule` 和 `scan_schedule_runs`，不要把 LunaFox 的目标对象、Agent 授权或工作流字段直接搬过来。

#### 节点

`/scan/nodes` 是独立节点管理页，不只是新建扫描时的节点选择器。页面结构可以借鉴 LunaFox 的“集群摘要 + 节点卡 + 安装向导”，但字段必须对应 Suncrow 的 `scan_nodes`、租约和工作项。

本机默认节点固定排在第一位，带“本机 / 内建”徽章：

- 它随控制面自动注册记录和 token，但本机节点进程/容器仍需由部署启动，不需要远程节点安装命令；
- 它不能删除，只能禁用、重启或调整并发；
- 它的资源条要提示“与 Suncrow 控制面共享主机”；
- 远程节点排在它后面，标记为“扩展节点”；
- 部署按钮在有本机节点时写“部署扩展节点”，避免用户误以为本机节点也要安装。

页面顶部放集群摘要：

- 节点总数、在线、降级、离线、已禁用；
- 可用执行槽、已占用、不可用；
- 引擎版本漂移；
- 最近一次心跳时间。

工具栏：

- 搜索节点名、hostname、连接 IP；
- 按健康状态筛选；
- 按能力、引擎包、标签筛选；
- “部署节点”主按钮；
- 刷新和自动刷新开关。

节点卡默认展示：

- 状态徽章：等待首次心跳 / 在线 / 降级 / 离线 / 排空中 / 维护中 / 已禁用；
- 节点名、连接 IP、hostname；
- 节点版本和运行时（docker / podman）；
- CPU、内存、磁盘分段条；
- 当前运行工作项 / 最大并发；
- 最近心跳和 uptime；
- 标签、支持的引擎包；
- 操作菜单：配置、日志、禁用/启用、排空（drain）、维护、升级、删除（仅远程节点）。

本机节点的操作菜单不渲染“删除”，只提供禁用、重启、调整并发、查看日志和资源；远程扩展节点才允许排空后删除。

节点数量较多时提供表格视图；卡片视图负责“看健康”，表格视图负责“批量管理”。离线节点显示最后一次心跳和最后已知资源，不用 0 冒充实时数据。

节点详情页或 Drawer 至少包含：

- 概览：版本、运行时、连接 IP、注册时间、最后心跳、`desired_state`、`status`、`instance_id`；
- 能力：CPU、内存、磁盘、并发、引擎包和版本；
- 活跃工作项：job / step / engine / lease 到期时间；
- 最近作业：成功、失败、重试、`partial`；
- 生命周期事件：注册、实例替换、离线、恢复、禁用、排空、维护、迟到结果拒绝和孤儿容器清理；
- 回收记录：哪些工作项因节点失联被回收、重试次数和最终状态；
- 日志和升级记录；
- 操作：禁用、启用、排空、维护、恢复领取；
- 远程节点注销：排空后设置 `deleted_at`，保留历史；本机节点不提供该操作。

节点选择器在单机部署默认显示“本机（内建）”，对应 `local_only`；只有启用远程节点后，才提供“本机优先（`local_first`）/ 自动分配（`auto`）/ 指定节点（`pinned`）”。不要把 `auto` 设为单机默认，也不要在用户没有确认时把本机作业改成远程。手动指定时展示：

- 在线/离线；
- CPU、内存、磁盘；
- 当前并发 / 最大并发；
- 最近心跳；
- 支持的引擎和版本；
- 是否满足本次工作流的能力要求。

资源条只用于选择参考，不能替代调度器的并发配额和租约检查。离线、降级、排空中、维护中和已禁用节点不可选，但历史作业仍要显示它当时使用的节点。

##### 快速部署节点

第一版做“一键生成安装命令”，不直接做“控制面 SSH 到目标机”。这两件事的风险和实现成本完全不同：

- **快速部署（v1）**：控制面生成短时注册令牌和安装命令，操作员复制到目标主机执行；节点自行拉取镜像、注册、心跳。
- **远程部署（v2）**：控制面通过 SSH 或云 API 直接安装到目标主机；需要保存短期凭据、校验 host key、审计和失败回滚，第一版不做。

部署向导建议分四步：

1. **运行环境**：Docker（默认）、Docker Compose；二进制安装后续再评估。
2. **节点信息**：名称、标签（region / egress / owner）、最大并发、允许的引擎包、Egress Proxy。
3. **生成令牌**：单次使用、15 分钟有效、可撤销；令牌只在创建响应里显示一次。
4. **执行并等待**：展示安装命令、复制按钮和“等待首次心跳”状态；节点注册成功后自动跳转节点详情。

安装命令示例（令牌用短时单次令牌，不使用 `-k`）：

```bash
curl -fsSL -H "X-Scan-Registration-Token: $SUNCROW_SCAN_REGISTRATION_TOKEN" \
  https://suncrow.example.com/api/scan-node/v1/install.sh \
  -o /tmp/suncrow-scan-node-install.sh

sudo SUNCROW_SCAN_CONTROL_PLANE='https://suncrow.example.com' \
  SUNCROW_SCAN_REGISTRATION_TOKEN='<one-time-token>' \
  SUNCROW_SCAN_ENGINE_IMAGE='ghcr.io/<org>/suncrow-scan-engine:<version>' \
  SUNCROW_SCAN_ENGINE_DIGEST='sha256:<digest>' \
  sh /tmp/suncrow-scan-node-install.sh
```

安装脚本必须做这些事：

- 校验 TLS 证书，不允许 `-k`；
- 检查 Docker/Podman CLI、容器运行时 Socket（可用 `SUNCROW_SCAN_DOCKER_SOCKET` 覆盖）、架构和必需环境变量；
- 拉取固定 digest 的 `suncrow-scan-node` 镜像；
- 把宿主状态目录（默认 `/var/lib/suncrow`）原路径挂入节点容器，保证 token 可持久化、引擎容器的 bind mount 路径在宿主机上可见；
- 只把 Docker Socket 挂给扫描节点，不挂给控制面；
- 使用节点环境变量完成注册和首轮心跳，不把长期 node token 打进命令；
- 重复执行时替换同名节点容器，但保留已有 token 文件。

节点注册后只拿到工作项、范围快照、引擎镜像/参数和结果上传地址，不拿数据库凭据。扫描节点需要容器运行时来启动引擎容器，优先使用 rootless Podman 或独立主机；如果挂 Docker Socket，必须把它视为高权限节点，不能和控制面数据库共用凭据。安装脚本通过 `--group-add` 授予节点容器访问 Socket 的补充组，不要用 root 运行整个节点进程。

UI 的“等待首次心跳”要给出可读失败原因：

- 目标机无法访问控制面；
- Docker 未安装或权限不足；
- 架构没有对应镜像；
- 令牌过期、已使用或已撤销；
- 镜像拉取失败；
- Egress Proxy 不可达。

#### 借鉴边界

| 借鉴 | 不照搬 |
| --- | --- |
| 状态统计卡、真实进度、紧凑摘要徽章 | LunaFox 的具体组件源码、CSS、图标和图片 |
| 顶部元信息、资产增量卡、日志/配置双 Tab | 把 `succeeded` 当成唯一成功状态 |
| Stage / Step 分层工作流和参数表单 | 任意命令式工作流或固定线性流水线 |
| 左引擎库 + 中阶段卡 + 右检查器的画布工作台 | 画布自由连线、YAML 直接保存 |
| 配置态和运行态复用同一套阶段卡 | 为了视觉效果隐藏失败、重试和 `partial` |
| 计划的 occurrence 历史 | LunaFox 的 Agent 授权和许可证限制模型 |
| 节点资源分段条和自动分配 | 用资源条代替真实调度约束 |

### 9.6 定时扫描页和执行历史

定时扫描是独立对象，不应混进“扫描作业”列表里做成一个筛选器。建议页面层级：

```
/scan/schedules
  └─ /scan/schedules/{id}
       ├─ 计划配置：名称、工作流、目标范围、cron、时区
       ├─ 运行策略：下次运行、上次触发、错过策略、重叠策略
       ├─ 执行历史：计划时间、生成作业、状态、跳过原因
       └─ 审计：创建人、最后修改人、更新时间
```

`/scan/jobs` 的“新建扫描”只创建立即执行的一次性作业；`/scan/schedules` 的“新建计划”只创建周期计划。不要做成一个“可选填 cron”的混合表单，否则用户无法判断自己创建的是作业还是计划。

列表页展示：

- 名称；
- 工作流；
- 目标范围摘要；
- cron 和时区；
- 下次运行时间；
- 上次触发时间；
- `启用 / 暂停` 状态；
- 最近一次执行结果。

操作按钮：

- 立即运行；
- 暂停；
- 恢复；
- 编辑；
- 删除。

“立即运行”只创建一次手动作业，不改变计划的下次运行时间。执行历史中的每条记录都应能跳转到对应的 `/scan/jobs/{id}`；被跳过的槽也要展示 `skipped_overlap / skipped_missed / blocked_scope` 的原因，而不是静默消失。

创建、编辑、暂停、恢复和删除动作写入现有系统日志；第一版不新增独立审计表。

### 9.7 扫描、任务与外部目标的入口关系

两种入口都保留，但不要互相复制页面：

1. **从扫描进入 AI 复核**：扫描详情页提供“交给 AI 复核”按钮，创建一个引用该作业的任务，跳转到 `Tasks`（任务）详情；
2. **从任务进入扫描**：任务详情展示关联的 ScanJob 卡片，点击进入扫描作业详情；
3. **独立扫描**：不创建 AI 任务，只把结果写入资产库和候选队列。
4. **从 FOFA 进入扫描**：在资产同步页或新建扫描向导中检索、勾选并确认范围，创建 `target_source = fofa` 的 ScanJob；不把 FOFA 检索伪装成 AI 任务。

任务详情只显示“关联扫描”的摘要，不嵌入扫描阶段和工作项；扫描详情只显示“关联任务”的链接，不嵌入对话。

### 9.8 侧边栏实现建议

当前 `NavGroup` 已经支持多个分组，因此不需要重写导航组件，只需要调整 `sidebarItems`：

> `/scan/*` 页面已落地。下面是扫描分组刚落地时的记录；当前实际结构是 9.1 里的六组（`Functions` / `Assets` / `Scan` / `Runtime` / `Internal proxy` / `System`）。

```ts
export const sidebarItems: NavGroup[] = [
  { id: 1, label: t("Functions"), items: [...] },
  { id: 6, label: t("Runtime"), items: [...] },
  { id: 2, label: t("Scan"), items: [...] },
  { id: 3, label: t("Assets"), items: [...] },
  { id: 4, label: t("Internal proxy"), items: [...] },
  { id: 5, label: t("System"), items: [...] },
];
```

新增扫描项沿用现有 `NavMainLinkItem` 结构，不要另造字段：

```ts
{ id: "scan-jobs", title: t("Scan jobs"), url: "/scan/jobs", icon: ScanLine },
{ id: "scan-schedules", title: t("Scan schedules"), url: "/scan/schedules", icon: CalendarClock },
{ id: "scan-nodes", title: t("Scan nodes"), url: "/scan/nodes", icon: Server },
{ id: "scan-workflows", title: t("Scan workflows"), url: "/scan/workflows", icon: Workflow },
```

以下 key 已随 `/scan/*` 页面补齐到 `web/src/i18n/locales/{zh-CN,fr,pt-BR,tr,vi}.json`：

```json
{
  "Scan": "扫描",
  "Jobs": "作业",
  "Schedules": "计划",
  "Nodes": "节点",
  "Workflows": "工作流"
}
```

`npm run test:i18n` 已通过，新增页面没有缺失 key 或损坏占位符。

建议图标：

- `Scan jobs`（扫描作业）：`ScanLine`
- `Scan schedules`（扫描计划）：`CalendarClock`
- `Scan nodes`（扫描节点）：`Server`
- `Scan workflows`（扫描工作流）：`Workflow`

注意：

- 当前分组标签不是可点击的父菜单，扫描区块使用 `SidebarGroupLabel` 即可，不需要再套一层可折叠父项；
- 现有页面路由不改，避免书签、深链接和已有测试失效；只新增 `/scan/*` 和 `/function/companies`；
- `/function/assets?tab=company` 作为旧入口保留兼容，服务端或页面层重定向到 `/function/companies`，不要让旧书签直接 404；
- 折叠侧边栏时，分组标签会隐藏，四个扫描项仍需要有清晰图标和 tooltip；
- 搜索对话框已经根据 `sidebarItems` 的 group label 建索引，新增分组后要同步检查 `search-dialog.tsx` 的搜索结果分组；
- 不要为了“扫描”再复制一套 `Assets` 和 `Findings` 页面。

### 9.9 权限现状

当前 `server/perm/perm.go` 只有两级权限：

- `Public`
- `Authenticated`

第一版扫描 API 沿用 `Authenticated`，不要在权限模型尚未落地时伪造一套按钮级 RBAC。后续要做“只读用户不能启动扫描”“只有管理员能创建定时计划或注册节点”时，应先扩展用户角色和权限模型，再把权限映射到扫描 API 和菜单可见性。

扫描节点 API 是例外：节点不使用用户 JWT，而使用独立的 node token；它不能复用浏览器登录态。

---

## 10. API 设计

### 10.1 操作员 API

当前已落地的操作员接口：

```text
POST   /api/scan/jobs
GET    /api/scan/jobs?status={status}&origin=manual|schedule&target_source={source}&node_placement={placement}&schedule_id={id}&limit={n}&offset={n}
GET    /api/scan/jobs/{id}
POST   /api/scan/jobs/{id}/start
POST   /api/scan/jobs/{id}/pause
POST   /api/scan/jobs/{id}/resume
POST   /api/scan/jobs/{id}/cancel
GET    /api/scan/jobs/{id}/steps
GET    /api/scan/jobs/{id}/work-items
GET    /api/scan/jobs/{id}/observations
GET    /api/scan/jobs/{id}/candidates
GET    /api/scan/jobs/{id}/artifacts
GET    /api/scan/artifacts/{id}/download
GET    /api/scan/templates
POST   /api/scan/templates
GET    /api/scan/engine-packs
GET    /api/scan/schedules
POST   /api/scan/schedules
GET    /api/scan/schedules/{id}
PATCH  /api/scan/schedules/{id}
DELETE /api/scan/schedules/{id}
POST   /api/scan/schedules/{id}/run-now
POST   /api/scan/schedules/{id}/pause
POST   /api/scan/schedules/{id}/resume
GET    /api/scan/schedules/{id}/runs
GET    /api/scan/nodes
GET    /api/scan/nodes/{id}
GET    /api/scan/nodes/{id}/events
POST   /api/scan/nodes/{id}/disable
POST   /api/scan/nodes/{id}/enable
POST   /api/scan/nodes/{id}/drain
POST   /api/scan/nodes/{id}/maintenance
POST   /api/scan/nodes/{id}/resume
POST   /api/scan/nodes/{id}/decommission
POST   /api/scan/node-registration-tokens
GET    /api/scan/node-registration-tokens
GET    /api/scan/node-registration-tokens/{id}
POST   /api/scan/node-registration-tokens/{id}/revoke
DELETE /api/scan/node-registration-tokens/{id}
POST   /api/scan/node-registration-tokens/purge
```

列表返回 `{jobs,count,total}`，每个作业带 `progress`；详情返回 `{job,steps,work_items}`。`POST /api/scan/jobs` 只创建常规扫描，定时扫描必须创建 `ScanSchedule`。

节点协议接口也已落地，使用独立 node token，不使用浏览器登录态：

```text
GET    /api/scan-node/v1/install.sh
POST   /api/scan-node/v1/register
POST   /api/scan-node/v1/heartbeat
POST   /api/scan-node/v1/claim
POST   /api/scan-node/v1/work/{id}/heartbeat
POST   /api/scan-node/v1/work/{id}/result
POST   /api/scan-node/v1/work/{id}/artifact
```

节点生命周期操作的边界：

- `disable`：立即停止领取新工作项，保留节点记录；本机节点也可以禁用，但不能删除；
- `drain`：停止领取，等待当前工作项完成；超过排空超时后取消或让租约自然过期；
- `maintenance`：停止领取，允许诊断、升级引擎包和轮换镜像；升级完成后用 `resume` 回到 `active`；
- `decommission`：只允许远程节点，且必须已排空；先撤销 node token，再设置 `deleted_at`，保留历史事件和 run；
- 已确认不会再恢复的离线远程节点允许 `force decommission`，但要二次确认、撤销 token 并写审计；活动租约仍由回收器处理，不能直接删除被 pinned 作业引用的节点；
- 本机节点调用 `DELETE` 或 `decommission` 必须返回明确的 `409 local_node_protected`，不能物理删除。

这些操作必须幂等并写 `scan_node_events`；`disable` 记录 `disabled_at`，`enable` 清空它但要求 token 仍然有效；`drain` 写 `drain_started` 事件，完成后写 `drained_at`，`resume` 清空排空标记。

FOFA 的配置、查询和导入 API 见 7.7.7，已经落地。创建 FOFA 目标的扫描作业时调用 `POST /api/scan/jobs`，设置 `target_source = fofa` 和 `target_source_ref`；默认创建 draft 作业，由操作员复核后再启动。

创建作业的最小请求体：

```json
{
  "name": "生产域名基线扫描",
  "profile_id": 3,
  "company_id": 1,
  "target_source": "manual",
  "scope": {
    "root_domains": ["example.com"]
  },
  "node_placement": "local_only",
  "allow_remote_overflow": false
}
```

`node_placement = "pinned"` 时必须同时提供 `pinned_node_id`，且不能开启 `allow_remote_overflow`。单机部署的服务端默认返回 `local_only`；即使已经注册了远程节点，也不能在没有操作员显式选择的情况下把作业改成 `local_first` 或 `auto`。

创建计划的最小请求体：

```json
{
  "name": "生产域名每日基线扫描",
  "profile_id": 3,
  "company_id": 1,
  "scope": {
    "root_domains": ["example.com"]
  },
  "node_placement": "local_only",
  "allow_remote_overflow": false,
  "cron_expr": "0 2 * * *",
  "timezone": "Asia/Shanghai",
  "missed_policy": "skip",
  "overlap_policy": "skip",
  "max_runtime_seconds": 7200
}
```

`PATCH` 修改 cron 或时区时，必须在同一事务中重新计算 `next_run_at`；修改目标范围时，必须重新做 operator-approved scope 校验。

`DELETE` 默认执行软删除并立即停止调度；已生成作业和对应证据不删除。

### 10.2 节点 API

节点 API 和用户 JWT 分开，使用独立的 node token：

```text
POST   /api/scan/node-registration-tokens
GET    /api/scan/node-registration-tokens/{id}
POST   /api/scan/node-registration-tokens/{id}/revoke
DELETE /api/scan/node-registration-tokens/{id}
POST   /api/scan/node-registration-tokens/purge
GET    /api/scan-node/v1/install.sh
POST   /api/scan-node/v1/register
POST   /api/scan-node/v1/heartbeat
POST   /api/scan-node/v1/claim
POST   /api/scan-node/v1/work/{id}/heartbeat
POST   /api/scan-node/v1/work/{id}/result
POST   /api/scan-node/v1/work/{id}/artifact
```

`install.sh` 只接受单次注册令牌，不接受用户 JWT；令牌校验后返回固定版本的安装脚本。脚本和镜像 digest 由控制面版本锁定，不能从任意 URL 下载。

`register` 只用于远程扩展节点。本机默认节点由控制面启动时预创建，直接使用本地 secret 文件里的 node token 调用 `heartbeat` / `claim`，不走注册令牌流程。

每次节点进程启动都生成新的 `instance_id`，`register`、`heartbeat` 和 `claim` 都携带它。`claim` 返回工作项时必须同时返回 `lease_epoch`、`lease_expires_at` 和绑定该租约的短期 Egress 凭证；`result` 和 `artifact` 必须回传 `lease_epoch + node_instance_id`，不匹配时返回 `409 stale_lease`，不能把旧结果写进资产库。

工作项的 `heartbeat` 同时续租并刷新 Egress 凭证；续租失败时节点必须停止对应引擎，不能只重试上传结果。

同一个 node token 出现新的 `instance_id` 时，控制面把旧实例标记为 `superseded`，旧实例的 heartbeat/claim 返回 `409 instance_superseded`，旧租约立即不可续租、不可写入。旧进程收到这个错误后必须停止领取并清理容器；工作项等租约回收器或 Egress 撤销后再重新排队，避免旧容器还在发包时立刻重叠。

`scan_nodes.token_revoked_at` 不为空时，heartbeat、claim 和结果上传一律返回 `403 node_revoked`；远程节点注销必须先撤销 token，不能只把 UI 状态改成“已删除”。

节点不需要数据库凭据。它只拿到：

- 自己的工作项；
- 已签发的范围快照；
- 引擎镜像和参数；
- 结果上传地址。

注册令牌是“把节点接进来”的短期凭证；node token 是“节点长期领取工作项”的凭证。两者不能混用，也不能把 node token 打进安装命令。

---

## 11. 分布式执行细节

### 11.1 拉取还是推送

推荐“节点主动拉取”：

- 节点在 NAT/防火墙后也能工作；
- 控制面不需要保存每台节点的可达地址；
- 节点重启后生成新的 `instance_id`，重新注册并只领取新工作项，旧租约由回收器处理；
- 控制面只负责租约和状态机。

### 11.2 节点心跳

节点每 10-15 秒上报：

- 本次进程启动生成的 `instance_id`；
- 当前观测状态 `online / degraded`；
- 当前运行工作项；
- 可用并发槽；
- 引擎版本；
- 磁盘、内存、负载；
- 最近错误。

超过 3 个心跳周期未上报，控制面把节点标记为 `offline`。节点本地也要有反向看门狗：连续 30 秒没有成功心跳就自我隔离（self-fence），停止领取新工作项并终止当前引擎，避免网络分区时新旧节点同时扫描。离线节点的租约到期后由协调器回收。

### 11.3 分片和重试

- 工作项必须可重试；
- 重试使用指数退避；
- 同一 `(job_id, step_id, engine, input_key)` 幂等；
- 结果批次使用 `run_id + lease_epoch + batch_seq` 作为幂等键；节点上传成功但没收到 ACK 时重试，服务端返回同一结果，不重复写 observation；
- 节点崩溃或租约过期时，旧 `scan_runs` 标记为 `lost`，不删除历史；
- 同一工作项最多只有一个 `running` 的 `scan_runs`；重试是新增一次 run，不覆盖失败记录；
- 迟到的旧 run 结果只记录拒绝事件，不写 observation、asset 或 finding；
- 超过 `max_attempts` 后标记失败，作业可以进入 `partial`，而不是整体失败。

### 11.4 限速

至少三层：

1. 作业级 `max_rps`；
2. 目标级 `max_rps`；
3. 节点级并发和连接数。

第一版可以用 PostgreSQL 的令牌桶表或租约配额实现，不必引入 Redis。等并发规模上来后再评估独立限速服务。

### 11.5 结果和 artifact

结果分两层：

- 小结果：直接 JSON 批次回传，服务端校验后入库；
- 大结果：原始输出作为 artifact 存储，数据库只存 URI、hash、大小和摘要。

artifact 目录建议使用现有的数据目录体系，例如：

```text
data/scan/<job-id>/<run-id>/output.jsonl
data/scan/<job-id>/<run-id>/screenshot.png
```

必须记录 content hash，便于幂等和审计。

### 11.6 节点快速部署和安全边界

节点部署分成三个能力等级，不要混成一个“神奇按钮”：

| 等级 | 能力 | 第一版 |
| --- | --- | --- |
| L1 快速部署 | 生成短时单次令牌和安装命令，操作员复制到目标机执行 | 做 |
| L2 远程部署 | 控制面通过 SSH 连接目标机，执行安装并回传日志 | 暂不做 |
| L3 云部署 | 调用云厂商 API 创建主机并自动加入节点池 | 后续评估 |

第一版只做 L1，因为：

- 不需要控制面保存目标机的 SSH 私钥；
- 不需要假设控制面能访问目标机；
- 节点在 NAT/防火墙后也能主动注册；
- 失败时操作员能看到完整安装输出，排查路径短。

安全约束：

- 注册令牌单次使用、默认 15 分钟有效、可撤销；
- 注册令牌只保存 hash，创建响应只返回一次明文；
- 安装脚本必须走 HTTPS 并校验证书，文档和脚本都不能出现 `curl -k`；
- 安装脚本和扫描节点镜像都锁定版本和 digest；
- 节点注册后获得独立 node token，不能复用注册令牌；
- 节点不接触 PostgreSQL、控制面 JWT、LLM Key 或其他节点凭据；
- 节点只能领取已授权 job 的工作项，不能自行扩大范围；
- 节点排空时停止领取新工作项，但必须允许当前工作项完成或超时回收；
- 删除节点前必须先排空；离线节点删除只删除注册关系，不删除历史作业和 artifact。

如果后续做 L2 远程部署，必须单独设计：

- SSH host key 校验，不能 `StrictHostKeyChecking=no`；
- 凭据只用于一次部署任务，任务结束立即失效；
- 部署日志作为 artifact 保存并脱敏；
- 目标机白名单和网络可达性检查；
- 失败回滚：停止服务、删除临时文件、保留诊断日志；
- 禁止把控制面数据库密码、LLM Key 或长期 node token 写进远程脚本。

### 11.7 本机默认节点与扩展节点

放置策略必须是显式字段，不能靠“节点列表里谁先返回”决定：

| 策略 | 行为 | 默认场景 |
| --- | --- | --- |
| `local_only` | 只使用本机节点；本机不可用就排队或明确失败 | 单机默认 |
| `local_first` | 优先本机；只有显式允许溢出时，本机离线或满载才考虑远程节点 | 开启扩展节点后的默认 |
| `auto` | 按能力、标签、Egress、并发和健康度选择节点 | 多节点显式选择 |
| `pinned` | 固定到指定节点 | 调试、特定出口、合规要求 |

字段落点和语义：

| 字段 | 语义 |
| --- | --- |
| `scan_jobs.node_placement` | 作业创建时确定的放置策略，运行中不因节点上下线而改变 |
| `scan_jobs.pinned_node_id` | `pinned` 的固定节点；节点删除使用 `RESTRICT`，历史作业不会悄悄改指别人 |
| `scan_jobs.allow_remote_overflow` | 只有 `local_first` 可以开启，表示本机离线或满载时允许远程接管 |
| `scan_runs.node_id` | 每次引擎运行实际使用的节点，是审计事实 |
| `scan_runs.egress_label` | 启动时快照的出口标签，用来回答“扫描从哪里发出的” |

约束：

- 单机部署默认 `local_only`，不会因为后来注册了一个远程节点就偷偷把扫描发到别处；
- 开启远程节点后，默认从 `local_only` 切到 `local_first`，但必须由操作员确认；
- `auto` 允许本机和远程共同参与，但它是显式策略，不是单机默认；
- `local_first` 在本机离线或满载时，是排队还是溢出到远程节点，要按作业配置决定，不能隐式溢出；
- `pinned` 是严格绑定；节点离线时作业等待、排队或明确失败，不能自动换节点，必须由操作员修改放置策略；
- 远程节点可能有不同的出口 IP、网络可达性和合规边界，作业必须记录实际 `node_id` 和 egress；
- 本机节点禁用或离线时，手动作业要给出“本机节点不可用”的明确错误；定时作业按策略排队并记录 `blocked_node` 原因，不能静默当成成功；
- 本机节点默认并发要低于远程专用节点，避免扫描抢占控制面资源；
- 本机节点不参与“删除节点”批量操作，远程节点删除前必须排空。

`local_first` 的实现可以给本机节点更高 `priority`，但最终仍然要过能力匹配、Egress 校验、租约和并发配额；不能因为“本机”两个字绕过安全检查。

本机节点的资源基线建议：

- 默认 `max_concurrency = 2`，检测到控制面 CPU 或可用内存低于安全阈值时降为 `1`；
- 每个引擎容器仍要有独立的 CPU、内存、进程数和临时目录上限；
- 扫描 artifact 使用独立配额和生命周期，避免截图、响应正文占满控制面数据盘；
- 本机节点满载时默认“排队”，不自动溢出到远程；需要溢出必须由作业显式开启；
- 本机节点被禁用或离线时，`local_only` 作业保持在 `queued` 并给出可读原因，或按策略明确失败，不能静默改派。

本机节点的 token 由控制面自动管理，不走注册令牌：

1. 控制面启动时用唯一索引 upsert `kind = local` 的节点行，并写入默认 `max_concurrency = 2`；
2. 生成随机 node token，数据库只存 hash；
3. 明文 token 写入仅本机节点可读的运行时 secret 文件，例如 `/run/suncrow/scan-node-token`；
4. 本地节点容器或子进程启动时读取该文件，调用同一套 `/api/scan-node/v1/heartbeat` 和 `claim`；
5. token 轮换时只更新本机节点行和 secret 文件，然后重启本机节点；
6. 如果本机节点行丢失，控制面重新创建，但不能产生第二条 `local` 节点。

token 文件只挂载给本机节点，不挂载给主控制面容器；主控制面也不需要容器运行时 Socket。单机 Compose 中应把 API、本机扫描节点和引擎运行时权限拆成不同服务。

这样本机节点和远程节点共用协议，但本机节点不需要用户参与注册，也不会把长期 token 暴露在安装命令或日志里。

### 11.8 节点生命周期与崩溃恢复

节点不能只有一个 `status` 字段。运维意图和实际健康必须分开：

| 字段 | 取值 | 含义 |
| --- | --- | --- |
| `desired_state` | `active` | 正常参与工作池 |
| `desired_state` | `draining` | 不再领取新工作，等待当前工作结束 |
| `desired_state` | `maintenance` | 停止领取，允许在当前工作结束后升级或检修 |
| `desired_state` | `disabled` | 禁止领取工作项；本机节点仍保留，远程节点可进一步注销 |
| `status` | `unknown` | 已注册但还没有有效心跳 |
| `status` | `online` | 心跳正常，能力和资源满足要求 |
| `status` | `degraded` | 心跳存在，但资源不足、引擎版本漂移或配置异常；只完成当前工作，不再领取新工作 |
| `status` | `offline` | 连续超过心跳阈值未上报；由控制面判定，不由节点自己声称 |

UI 展示时保留两层：`desired_state` 是主状态，`status` 是健康徽章。例如“排空中 · 在线”“维护中 · 离线”“已禁用”。不能用一个状态覆盖另一个；“已禁用但最后一次心跳还是 online”必须显示为“已禁用”，不能只显示绿色在线。

#### 状态机

```text
register
   │
   ▼
active + unknown
   │ heartbeat
   ▼
active + online ──resource/engine drift──▶ active + degraded
   │                                              │
   │ 3 次心跳超时                                  │ heartbeat + 能力恢复
   ▼                                              ▼
active + offline ───────────recover──────────▶ active + online
   │
   ├─ operator drain ──▶ draining ──current work done──▶ drained_at（仍不领取）
   │                                                   ├─ resume ──▶ active + unknown
   │                                                   └─ disable/decommission
   ├─ operator maintenance ──▶ maintenance ──upgrade done──▶ active + unknown
   ├─ operator disable ──▶ disabled ──enable + token rotate──▶ active + unknown
   └─ remote node decommission ──▶ deleted_at（保留历史，不硬删除）
```

关键规则：

- 节点进程每次启动生成新的 `instance_id`；重启后不能沿用上一实例的租约。
- node token 是单实例凭证；同一个 token 不应同时运行两个节点进程。出现新 `instance_id` 时按重启处理，旧实例被 fence。
- `register` 成功只代表节点记录已建立，`status` 仍是 `unknown`；第一次有效 heartbeat 后才能变成 `online`。
- `draining`、`maintenance`、`disabled` 是操作员意图，不会因为一次心跳就被覆盖。
- `offline` 是控制面根据最后心跳和服务端时间计算出来的，节点不能自己上报“我还活着”来避免回收。
- 节点 self-fence 使用单调时钟和最后一次成功心跳，不依赖本机墙钟，避免时钟漂移导致隔离失效。
- `unknown`、`degraded`、`offline` 和所有非 `active` 的 `desired_state` 都不能领取新的工作项。
- 节点恢复后必须重新注册 `instance_id`，重新领取工作项；不能自动恢复旧租约。
- 同一个 node token 出现新 `instance_id` 时，旧实例立即被 supersede：旧租约不能续租、epoch 递增，旧实例的后续写入全部拒绝；工作项等租约 TTL 或 Egress 撤销后再回收。

#### 超时和回收

第一版建议使用以下默认值，全部可配置：

| 参数 | 默认值 | 作用 |
| --- | --- | --- |
| 节点心跳间隔 | 10s | 节点上报实例、资源、工作项和最近错误 |
| 节点离线阈值 | 30s | 连续 3 个心跳周期未上报，标记 `offline` |
| 工作项租约 TTL | 90s | 工作项心跳每次续租到 90s |
| 工作项心跳间隔 | 15s | 节点报告当前引擎仍在运行 |
| Egress 租约凭证 TTL | 60s | 不超过工作项租约 TTL，防止旧容器继续发包 |
| 回收器扫描间隔 | 5s | 处理离线节点和过期租约 |
| 节点本地 self-fence | 30s | 节点连不上控制面时停止领取并终止引擎 |
| 优雅排空超时 | 5m | 超时后取消或让租约自然过期 |
| 引擎单次运行上限 | 由引擎包定义 | 即使节点失联也不能无限发包 |

回收器使用 `FOR UPDATE SKIP LOCKED` 领取过期的 `scan_work_items`，处理顺序是：

1. 锁定工作项，确认 `lease_expires_at < now()`；
2. 把该工作项当前 `running` 的 `scan_runs` 标记为 `lost`，写入 `lost_at`；
3. 立即递增 `lease_epoch`，清空 `lease_node_id` 和 `lease_instance_id`，让旧实例的结果无法再通过 fencing 校验；
4. 如果作业已取消，置为 `cancelled`；如果还有重试次数，置为 `pending` 并设置 `not_before = now() + backoff`；
5. 超过 `max_attempts` 置为 `failed`，作业可以进入 `partial`；
6. 写入 `scan_node_events.lease_expired`，并在作业详情展示“工作项已回收/重试”。

不要在回收器里直接删除工作项或历史 run。重试是新增一次运行，不是覆盖旧运行。

#### 节点崩了会怎样

| 故障场景 | 系统行为 | 恢复结果 |
| --- | --- | --- |
| 节点进程崩溃，主机仍在 | 心跳停止；30s 后 `offline`；活动租约到期后回收 | 节点服务重启，生成新 `instance_id`，清理旧容器，重新领取工作项 |
| 节点主机崩溃 | 心跳和所有容器一起消失 | 租约到期回收；主机恢复后节点重新注册 |
| 网络分区，节点仍能发包 | 控制面标记 `offline`；节点本地 watchdog 在 30s 后 self-fence，停止领取并终止引擎 | 网络恢复后以新实例重新进入，不延续旧租约 |
| 控制面重启 | 节点无法心跳，进入 self-fence | 控制面恢复后重新心跳/注册，回收器处理过期租约 |
| 单个引擎容器崩溃 | 节点仍在，上报退出码和错误 | 只重试该工作项，不把整个节点标记离线 |
| 节点正常升级/重启 | 先 `draining`，停止领取并等待当前工作 | 新实例启动后重新注册，旧租约由 epoch 隔离 |
| 节点 token 失效 | claim/heartbeat 返回 401/403 | 节点停止领取并记录可读错误；需要重新注册或轮换 token |

#### 孤儿容器和双执行

节点崩溃时，Docker 子容器不一定会跟着节点进程退出。必须把它当作“可能仍在扫描”处理：

- 每个引擎容器写入标签：`suncrow.job_id`、`suncrow.work_item_id`、`suncrow.lease_epoch`、`suncrow.node_instance_id`、`suncrow.engine`；
- 节点启动后先做 reconcile，不先 claim：清理所有 `suncrow.node_instance_id != 当前 instance_id` 的容器；
- 第一版不自动接管孤儿容器。即使容器里还有结果，也不合并；对应工作项走重试；
- 节点本地 watchdog 在 self-fence 时主动停止当前引擎；容器运行时也设置单次最大运行时间；
- 如果本地 kill 失败，Egress 凭证过期和引擎最大运行时间是最后两道防线；
- 引擎容器的 Egress 凭证绑定 `work_item_id + lease_epoch + node_instance_id`，由控制面签发短 TTL 凭证，代理可离线校验签名和过期时间；凭证 TTL 不得超过工作项租约 TTL，租约被回收或实例被替换后不再续签；
- 服务端结果接口同时校验 `lease_epoch` 和 `node_instance_id`；旧结果返回 `409 stale_lease`，写入 `stale_result_rejected` 事件，不写资产。

这样即使“节点 A 已经离线，但其容器还在运行”，也不会出现旧节点结果覆盖新节点结果；即使“节点 B 已经接管”，旧容器的出口也会被租约凭证挡住。

#### 本机节点崩溃

本机节点和远程节点使用同一套规则，但有两个额外约定：

- 本机节点服务使用 `restart: unless-stopped` 或 systemd 自动拉起；控制面本身不因本机节点崩溃而退出；
- 本机节点离线时，`local_only` 作业保持排队并显示“本机节点不可用”，不会自动改派远程；`local_first` 只有 `allow_remote_overflow = true` 才允许远程接管。

如果控制面和本机节点在同一台主机上同时崩溃，恢复顺序应是：数据库先恢复，控制面启动，本机节点启动，租约回收器清理过期工作项，最后才允许新的扫描领取。

#### 运维可见性

节点详情和事件时间线至少展示：

- 最近一次心跳、离线判定时间和原因；
- 当前实例 `instance_id`、活动工作项和租约到期时间；
- 最近被回收的工作项和重试次数；
- 孤儿容器清理数量；
- 被拒绝的迟到结果数量；
- 禁用、排空、维护、升级和 token 轮换记录。

节点页不要只显示“在线/离线”两个点。运维需要看到“为什么离线、哪些工作项被回收、是否发生过双执行风险”，否则节点崩溃时只能靠数据库和日志猜。

---

## 12. 与 ScopeSentry、LunaFox、ARTEX 的关系

### 12.1 ScopeSentry

可以借鉴：

- 扫描作业、工作流、资产、节点的领域划分；
- 多引擎编排的经验；
- 固定模块管道的可预测性，以及“模块 + 插件 hash + 参数”的配置体验；
- 插件市场、规则库、字典和节点配置的运营方式；
- 资产类型和结果展示方式；
- 资产字段分类：当前态、历史观测、artifact、候选；
- 资产详情、标签、列配置和变更历史的交互目标。

不要直接做：

- 不把 ScopeSentry 的数据库当作 Suncrow 的运行时数据库；
- 不复制其代码、模板包或前端资源；
- 不复制它的 MongoDB 文档结构和 `project` / `taskName` 字段；
- 不做双向资产同步；
- 不把 ScopeSentry 的可用性作为 Suncrow 扫描的前置条件。

ScopeSentry 以 AGPL-3.0 为基础，并在 README 中增加了商业使用需单独授权的附加条款。Suncrow 只做字段与产品能力层面的研究，具体字段映射在 7.4 独立实现；任何代码复用都必须先完成许可证审查。

现有 `server/sync_scopesentry.go` 保留为可选导入连接器。它的定位是“迁移和兼容”，不是目标架构的核心。

逐项能力差异、ScopeSentry 的真实执行模型和对标补强清单见 6.5。结论是“核心链路设计可对标，专项模块和插件生态仍落后”，不是“整体扫描能力已经对标”。

### 12.2 LunaFox

可以借鉴：

- 阶段化流水线的可读性；
- 引擎适配器的分层；
- 扫描结果的资产化展示；
- 任务列表的状态卡、真实进度和产出摘要；
- 详情页的顶部元信息、资产增量卡、日志/配置双 Tab；
- 工作流的 Stage / Step 配置层级；
- 节点页的集群摘要、节点卡健康/资源展示；
- 节点选择器的状态、资源条和自动分配；
- “生成短时令牌 + 复制安装命令 + 等待首次心跳”的节点接入流程。

不建议照搬：

- 固定线性流水线；
- 把调度逻辑和单个引擎强绑定；
- 为了 UI 好看而增加没有数据模型支撑的页面；
- 其 `succeeded` 单状态模型，因为没有覆盖 Suncrow 的 `partial`；
- 其私有 Agent 安装器和许可证限制逻辑；
- 其具体组件源码、CSS、图标、图片和文案。

LunaFox 的公开仓库标注为 `GPL-3.0-only`，且其许可证说明并不覆盖所有私有 Agent/安装器组件。这里只做只读的产品与交互研究，不复制代码或资源；如果未来确需复用，必须单独做许可证兼容性审查。

### 12.3 ARTEX

Suncrow 与 ARTEX 的派生关系已经在 `NOTICE` 和 `docs/UPSTREAM.md` 中记录。继续沿用 Suncrow 的品牌、模块路径和环境变量，不重新引入上游命名。

---

## 13. 实施阶段

以下按“可独立验收”的顺序拆分，不按页面数量拆分。

### M0：基础契约（约 2 周）

目标：把“扫描结果解析”和“扫描调度”解耦。

- [已完成] 把 `agent/scan_ingest.go` 中纯解析逻辑抽到 `scan/ingest`；
- [已完成] 定义 `ScanObservation`、`ScanResultBatch`、`WorkItem` 结构；
- [已完成] 新增 `0036_scan_plane.sql`，包含方案 5.1 的扫描平面表（`scan_profiles`、`scan_schedules`、`scan_schedule_runs`、`scan_jobs`、`scan_steps`、`scan_work_items`、`scan_nodes` 等）；
- [已完成] 增加 `/api/scan/jobs` 的只读骨架和权限；
- [已完成] 明确 Worker/Engine 镜像契约（`Dockerfile.worker` 与 `Dockerfile.scan-engine` 分离）；
- 不改现有 AI 任务行为。

验收：

- 新旧解析器输出一致；
- 现有 `ingest_scan_output` 测试全部通过；
- 新表可由 `db.Open` 自动迁移；
- 不影响现有鉴权和证据链。

当前进度（2026-12）：本阶段全部完成。解析器抽离、领域契约、迁移、作业 API 和镜像契约均已落地。

### M1：常规扫描和单机执行（约 3 周）

状态（2026-12）：核心链路已落地。本机节点记录、节点二进制、引擎镜像、`discovery -> websites -> nuclei`、作业创建/启动/取消、观测/候选/artifact 和扫描页面均可构建运行。默认 `docker-compose.yml` 已提供 `suncrow-scan-node` 服务（`scan` profile），单机部署需设置引擎镜像变量与 `SUNCROW_SCAN_DOCKER_GID`，并让 `SUNCROW_SCAN_WORK_ROOT` 在宿主机和节点容器中是同一个绝对路径（引擎容器会按该路径 bind mount）。节点容器以 uid `65532` 运行，`./data/scan-node-token` 和 `SUNCROW_SCAN_WORK_ROOT` 必须对该 uid 可读/可写；token 轮换后要重新授权。Web Server、CDN、JARM、TLS、httpx 截图和资产列表筛选已接入；后续仍需按引擎实际输出逐项校验字段覆盖。

目标：不依赖外部平台，完成一条真实扫描链路，并支持操作员立即发起常规扫描。

- 新增 `cmd/suncrow-scan-node`；
- 新增 `Dockerfile.scan-engine`；
- 控制面启动时自动注册一个本机默认节点（`kind = local`、`managed_by = builtin`）；
- 本机节点不需要注册令牌，不能删除，只能禁用、重启和调整并发；
- 默认扫描放置策略为 `local_only`；
- 支持 `discovery -> websites -> nuclei` 最小流水线；
- 结果写入 `scan_observations` 和现有 `assets`；
- 新增 `0037_asset_enrichment.sql`，先落地 `web_server`、`cdn_name`、`jarm`、`tags`、`tls`、`first_seen`、`response_body_hash`；
- 新增 `scan_artifacts`，截图和 favicon 只写引用；
- ingestion 至少采集 `web_server`、`cdn_name`、`technologies`、`status_code`、`page_title`、`jarm` 和截图；
- 侧边栏新增独立的“扫描”分组和 `/scan/jobs` 列表；
- 作业详情页展示阶段、工作项和 `手动` 来源标签。

验收：

- 对一个已授权域名创建扫描；
- subfinder、httpx、nuclei 在引擎容器中运行；
- `/scan/nodes` 默认能看到本机节点，且不需要用户执行安装命令；
- 首次扫描不需要生成注册令牌，作业默认 `node_placement = local_only`；
- 在未启用远程节点的工作池中，本机节点可以独立完成扫描；
- 杀掉本机节点进程后，旧引擎容器被清理，未完成工作项按策略重试，`local_only` 不会改派远程；
- 本机节点不能删除，禁用后创建或启动 `local_only` 扫描会给出明确错误，不会静默改派；
- 资产可查询，结果有 job/run 来源；
- 同一服务重复扫描不产生重复资产，`first_seen` 不变、`last_seen` 更新；
- 截图不存进 `assets`，资产只保存 artifact 引用；
- Web Server、CDN、JARM、技术栈可在资产列表筛选；
- nuclei 命中只生成候选，不自动生成 finding；
- “扫描”是独立侧边栏分组，不再挂在“功能”列表里；
- 作业取消后容器被清理。

### M1.5：FOFA 资产源（约 1 周）

状态（2026-12）：已落地。`0041_asset_sources.sql`、FOFA 客户端、加密凭据、查询 CRUD、分页预览、按 run_id 导入、资产同步页 FOFA Tab 和 `target_source = fofa` 的 draft ScanJob 均已实现。

目标：FOFA 可以作为扫描目标来源，但不会被误当成扫描引擎或授权来源。

- 来源底座已由 `0034_asset_provenance.sql` 落地；`0041_asset_sources.sql` 补 FOFA 配置、查询和预览批次；
- 实现 `FofaClient`：配置、连通性测试、查询、分页、结果归一化；
- 凭据加密存储，接口只返回 email 和 `configured` 状态，不返回 API Key；
- 查询创建 `asset_source_run` 和 `asset_source_run_items`；
- 导入写入 `assets` 和 `asset_provenance`；
- “资产同步”页新增 FOFA Tab；
- 新建扫描向导新增“目标来源 = FOFA”；
- FOFA 目标必须经过范围确认，才能创建 ScanJob；
- 记录 `target_source = fofa` 和 `target_source_ref`；
- 记录查询次数、consumed_fpoint、错误和导入数量。

验收：

- 能配置并测试 FOFA 连接；
- 能预览和分页浏览查询结果；
- 能选择结果导入指定公司；
- 同一 `run_id + external_id` 重复导入不产生重复资产；
- FOFA Key 不出现在浏览器网络响应、日志或模型上下文；
- 未确认授权的 FOFA 资产不能进入扫描；
- 确认后可以创建 `target_source = fofa` 的 ScanJob；
- FOFA 配额不足、Key 失效和 API 超时都有明确错误；
- 资产详情能看到 FOFA 查询来源、索引时间和导入批次。

### M2：定时扫描（约 2 周）

状态（2026-12）：已落地。独立调度器、cron/时区、`skip / catch_up_once`、`skip / queue_one`、`scan_schedule_runs` 审计、`run-now`、暂停/恢复和 `/scan/schedules` 页面均有实现和测试。

目标：操作员可以创建、暂停、恢复和立即运行定时计划，调度器可靠生成作业。

- 新增 `server/scan_schedule.go` 或独立 `ScanScheduleScheduler`；
- 引入 cron 解析依赖并锁定时区语义；
- 新增计划 CRUD、`run-now`、`pause`、`resume`、`runs` API；
- 侧边栏新增 `/scan/schedules` 和计划详情页；
- 补齐所有 locale 的扫描菜单 key，并验证 `search-dialog.tsx` 的分组标题；
- 实现 `skip / catch_up_once` 错过策略；
- 实现 `skip / queue_one` 重叠策略；
- 写 `scan_schedule_runs` 审计记录；
- 作业列表支持 `origin` 和 `schedule_id` 筛选。

验收：

- 操作员可以立即创建并执行常规扫描；
- 创建每分钟或每天的计划后，调度器自动生成作业；
- 计划生成的作业复制计划的 `node_placement`、`pinned_node_id` 和 `allow_remote_overflow`，不会重新猜一个默认值；
- `run now` 不改变下一次计划时间；
- 暂停后不再生成新作业，恢复后重新计算下次运行时间；
- 服务停机后默认不补跑历史槽；
- `catch_up_once` 最多补生成一个作业；
- 上一轮未结束时默认跳过新一轮；
- 同一 `(schedule_id, scheduled_for)` 不会重复创建作业；
- 时区切换后页面展示正确；
- 没有任何 Agent trigger 时，定时扫描仍然执行；
- 目标范围失效时记录 `blocked_scope`，不生成作业。

### M3：分布式节点与快速部署（约 4 周）

状态（2026-12）：核心已落地。节点注册、心跳、能力上报、注册令牌、`FOR UPDATE SKIP LOCKED` 租约、`lease_epoch`、实例 supersede、过期回收、远程注销、安装脚本和 `/scan/nodes` 页面均已实现。多机故障演练和生产级容量验证仍需在真实部署中完成。

目标：多台机器可以同时领取工作项。

- 节点注册、心跳、能力上报；
- 节点 `desired_state` / `status` 分离，记录 `instance_id`、最后心跳和节点事件；
- 本机节点继续作为默认节点，远程节点作为扩展节点加入同一工作池；
- 放置策略支持 `local_only / local_first / auto / pinned`；
- `FOR UPDATE SKIP LOCKED` 租约队列；
- `lease_epoch` 迟到写入拒绝；
- 节点离线回收、过期租约回收、`lost` run 和重试退避；
- 节点本地 self-fence、孤儿引擎容器清理和租约绑定 Egress；
- 失败重试和 `partial` 状态；
- 节点管理页：集群摘要、节点卡、状态/能力筛选、事件时间线、禁用/排空/维护/恢复和远程注销；
- 节点快速部署：短时单次注册令牌、安装脚本、部署向导和“等待首次心跳”；
- 注册令牌只存 hash，默认 15 分钟有效、单次使用、可撤销；
- 安装脚本校验 TLS、检查 Docker/架构/资源、拉取固定 digest 镜像、启动服务并注册；
- 新建作业默认本机节点，支持“本机优先 / 自动分配 / 指定节点”，并展示在线、CPU、内存、磁盘和并发占用。

验收：

- 两个节点同时运行，工作项不重复执行；
- `local_first` 时本机可用则优先本机，本机离线或满载时不隐式溢出，按作业配置排队或溢出；
- 远程节点使用不同出口时，作业详情能看到实际节点和 egress；
- 杀掉节点进程后，30s 内标记 `offline`，过期租约被回收并重新分配，旧 run 标记 `lost`；
- 节点重启生成新的 `instance_id`，启动时清理旧实例的孤儿容器，旧租约不会被继承；
- 网络分区时节点在 30s 内 self-fence，停止领取并终止引擎；恢复后不会和新节点同时执行同一工作项；
- 控制面重启后节点重新注册，过期租约只回收一次，不产生重复活动 run；
- 单个引擎容器崩溃只重试该工作项，节点仍保持在线；
- 旧节点迟到结果因 `lease_epoch` 或 `instance_id` 不匹配被拒绝，不产生资产；
- `uq_scan_runs_active_work_item` 保证同一工作项不会出现两个 `running` run；
- 节点事件时间线能看到离线原因、回收数量、孤儿清理和迟到结果拒绝；
- 手动指定离线节点时创建失败并给出可读原因；
- `pinned` 作业运行中节点崩溃时不会自动换节点；作业进入排队/阻塞并给出可读原因，修改放置策略后才允许改派；
- 自动分配不会把任务发给缺少目标引擎包的节点；
- 作业完成状态准确；
- 注册令牌第二次使用、过期或撤销后注册失败；
- 在干净主机执行安装命令后，节点能出现在 `/scan/nodes` 并开始心跳；
- 安装命令不包含 `-k`，节点配置不包含数据库凭据；
- 节点排空后不再领取新工作项，当前工作项可以完成或被租约回收；
- 部署失败能显示“无法访问控制面 / Docker 未安装 / 令牌失效 / 镜像拉取失败”等可读原因。

### M4：AI 闭环（约 2 周）

状态（2026-12）：已落地。`create_scan_job`、`get_scan_status`、`list_scan_results`、任务归属校验、扫描摘要 fact 幂等写入和候选只读返回均已实现；候选仍必须经过证据链复核后才能写 finding。

目标：扫描结果真正进入 Suncrow 的 AI 任务。

- 增加 `create_scan_job`、`get_scan_status`、`list_scan_results`；
- AI 只能创建一次性扫描，不能创建或修改定时计划；
- 扫描摘要进入任务图；
- 候选进入复核提示；
- 验证通过后走现有 `report_finding` 和证据链。

验收：

- Planner 能创建扫描并等待结果；
- 扫描完成后 Planner 能继续规划；
- 候选不会被直接写成漏洞；
- 任务详情能看到扫描来源。

### M5：资产观测和 UI 完善（约 3 周）

状态（2026-12）：大部分落地。扫描作业/计划/节点/工作流页面、真实进度、artifact 下载、来源徽章、provenance 时间线、资产扫描历史和作业级资产差异已完成；Web Server、CDN、JARM、TLS、Tags 和 first_seen 已暴露到资产详情，并支持 facet/DSL 筛选。端口/服务历史、标签编辑、完整资产详情 Drawer 已完成；作业差异已支持字段级变化、变化类型筛选和字段下钻。剩余重点是跨作业趋势聚合与运营报表。

目标：从“能扫”变成“能长期运营”。

- 资产快照和差异视图；
- 新增/消失资产；
- 端口和服务历史；
- 扫描 artifact 下载与审计；
- 节点、工作流、引擎管理页面；
- 差异筛选、失败分析和跨作业趋势；
- Assets 页面行点击打开详情 Drawer，补齐 DNS / HTTP / TLS / 指纹 / 截图 / 来源 / 历史页签；
- 支持标签编辑、标签/技术栈/CDN/Web Server/JARM 筛选和列显示配置；
- 扫描作业列表采用状态卡、真实进度、来源图标、产出摘要和引擎徽章；
- 扫描详情采用顶部元信息、资产增量卡、日志/配置双 Tab 和运行详情 Drawer；
- 工作流采用 Stage / Step 结构化表单，并提供只读 YAML 视图；
- 定时扫描展示 occurrence 历史和下次运行时间。

验收：

- 两次扫描之间能看出资产差异；
- 每个资产能追溯到来源作业和 run；
- 资产详情能追溯到源 ScanJob、Task、engine 和节点；
- 标签可编辑、可检索，并在刷新后保留；
- 技术栈、CDN、Web Server、TLS/JARM 可筛选；
- 截图、favicon 和响应正文只通过 artifact 加载；
- 列表接口不返回 Body、截图 base64 或完整 Header；
- artifact 不进入模型上下文，但可人工审计；
- 扫描作业、定时扫描、工作流、节点页面没有与 Overview 重复的“总览”职责。

### M6：外部兼容（可选，约 2 周）

状态（2026-12）：ScopeSentry 导入和 provenance 已落地；外部扫描结果导入 API 已落地（`POST /api/scan/import`），保持可选。系统不支持 Suncrow -> ScopeSentry 双向同步。

目标：保留迁移期兼容，不形成依赖。

- 保留 ScopeSentry 资产导入；
- 可选增加“外部扫描结果导入”API；
- 不支持双向同步；
- 所有外部来源标记 provenance。

---

## 14. 验收指标

不要只用“页面做完了”验收。建议用以下指标：

### 功能指标

- 扫描作业创建到首个资产的端到端耗时；
- 扫描阶段成功率；
- 工作项重试率；
- 节点离线后的恢复时间；
- 结果重复写入率；
- 扫描候选的复核转化率；
- 计划到期后生成作业的延迟；
- 重复时间槽生成率；
- 错过槽、重叠跳过和范围阻断的数量。

### 节点与放置指标

- 首次启动到 `/scan/nodes` 出现本机节点的时间；
- 不执行任何安装命令即可完成首次扫描的比例；
- 远程节点未启用时领取到工作项的数量必须为 0；
- `local_first` 且 `allow_remote_overflow = false` 时，本机离线或满载后工作项留在队列或被明确标记，不能自动出现在远程节点；
- 本机节点禁用、离线、资源不足时的可读错误覆盖率；
- 本机节点扫描期间控制面 P95 延迟和 OOM / 重启次数；
- 每个作业可追溯到实际 `node_id` 和 `egress_label` 的比例；
- 本机节点 token 不出现在日志、前端响应和安装命令中的检查通过率；
- 节点掉线检测时间、租约回收时间和工作项恢复时间；
- 同一工作项的并发 `running` run 数量必须为 0；
- 旧实例结果被接受的数量必须为 0；
- 节点重启后残留孤儿引擎容器数量必须为 0；
- 网络分区后 self-fence 到停止发包的时间；
- 节点事件时间线对离线、回收、重试和迟到拒绝的覆盖率。

### 安全指标

- 越界目标被 Egress Proxy 拒绝的比例；
- 未经 operator 批准的 scope 是否可能进入扫描；
- 节点 token 泄露后的影响范围；
- 引擎镜像 digest 是否全部锁定；
- 迟到结果是否可能覆盖新租约；
- 注册令牌是否单次使用、短时有效、可撤销；
- 安装脚本是否强制校验 TLS，是否出现 `-k`；
- 主控制面容器是否未挂载容器运行时 Socket，运行时权限是否只在扫描节点；
- 节点配置中是否出现数据库凭据、控制面 JWT 或 LLM Key。

### 质量指标

- 同一目标重复扫描的资产幂等率；
- 资产误报/漏报抽样；
- nuclei 候选的人工确认率；
- 扫描结果进入证据链的比例。

### 资产与 UI 指标

- 资产列表首屏 P95 响应时间，以及默认页大小下的渲染时间；
- 资产详情 Drawer 打开到关键字段可见的时间；
- 列表接口响应中 Body、截图 base64、完整 Header 的占比必须为 0；
- 服务资产中 `web_server`、`cdn_name`、`technologies`、`status_code`、`page_title` 的字段完整率；
- 有截图的服务中，截图 artifact 可访问率和缩略图加载成功率；
- 标签编辑后检索命中率；
- `first_seen` / `last_seen` 正确率；
- 资产详情能追溯到 ScanJob、Task、engine、node 的比例；
- 扫描列表状态卡与真实工作项状态的一致率；
- 扫描进度与实际完成工作项的一致率，禁止出现“进度 90% 但工作项全部完成”；
- 资产详情页因大字段导致的超时率和内存告警次数。

### 外部数据源指标

- FOFA 查询成功率、平均响应时间和超时率；
- 每次查询消耗的 `consumed_fpoint`，以及每次成功导入的平均点数；
- 查询结果预览到导入的转化率；
- 同一 `run_id + external_id` 的重复导入率必须为 0；
- FOFA 来源资产进入扫描前未确认授权的数量必须为 0；
- Key 泄露告警次数必须为 0；
- 因配额、套餐限制或字段权限导致的部分结果比例；
- FOFA 来源资产与直接扫描资产在字段上的冲突率。

只有这些指标稳定后，才能说“扫描能力比肩 ScopeSentry”。在此之前，准确表述应是：

> Suncrow 已有更好的 AI、证据和审批基础；原生扫描面仍在建设中。

---

## 15. 许可证和镜像成本

### 15.1 许可证边界

- Suncrow 当前使用 AGPL-3.0；
- 如果对外提供修改后的网络服务，需要按 AGPL 履行相应源码提供义务；
- ScopeSentry 以 AGPL-3.0 为基础，并附加“商业使用需单独授权”的条款，使用前必须单独核对；
- LunaFox 标注为 `GPL-3.0-only`，且许可证不覆盖其全部私有组件，不能直接复制其前端代码或资源；
- 不直接复制 ScopeSentry 的代码、模板包、前端资源或品牌资源；
- 不直接复制 LunaFox 的组件、CSS、图标、图片、字体或文案；
- 只借鉴公开的架构思想和工作流，独立实现；
- 任何第三方引擎镜像都要核对它的许可证和再分发条件。
- FOFA 的查询额度、可查数据范围、字段权限和结果再分发条件以部署方与 FOFA 的当前协议为准；
- Suncrow 不内置公共 FOFA Key，也不把 FOFA 查询结果作为可自由再分发的数据包导出。

“借鉴 UI”在这里的定义是：研究信息层级、交互顺序和状态表达，再用 Suncrow 自己的组件和设计 token 重新实现。设计稿相似不等于可以复制源代码；GPL/AGPL 代码进入 Suncrow 前必须走许可证审查，不能仅凭“只是几个组件”判断。

### 15.2 工具镜像由谁维护

“官方镜像”并不等于“可以直接当平台依赖”：

- 上游镜像的 CLI 参数、输出格式和默认行为会变；
- `latest` 标签不可复现；
- 不同引擎的退出码和错误语义不同；
- 上游镜像不一定满足 Suncrow 的非 root、只读根文件系统、无 Socket 等要求。

推荐：

- 上游二进制作为构建输入；
- Suncrow 自己构建并发布 `suncrow-scan-engine`；
- 版本和 digest 写入 `scan_engine_packs`；
- CI 做 SBOM、漏洞扫描和 smoke test；
- 运行时只允许已登记的 digest。

### 15.3 镜像上传是否免费

这取决于镜像仓库和账户类型：

- GitHub Container Registry 对公开包通常提供免费额度和公平使用限制；
- 私有包、存储、带宽和超额拉取可能计费；
- Docker Hub 对匿名/免费账户有拉取速率限制；
- 具体额度以你使用的 registry 当前条款为准。

技术上可以自建 registry，但生产环境仍要考虑存储、带宽、签名和高可用。

---

## 16. 主要风险和对策

| 风险 | 后果 | 对策 |
| --- | --- | --- |
| 范围漂移 | 扫描到未授权目标 | 作业启动时快照 scope；Egress Proxy 二次校验；节点不信任本地配置 |
| 扫描输出注入 | 模型被目标文本影响 | 继续使用现有 quoted fact 规则；原始结果不进模型上下文 |
| 镜像供应链 | 运行被替换的引擎 | 锁定 digest；SBOM；CI 校验；运行时只允许登记镜像 |
| 节点失联 | 工作项悬挂 | 心跳、租约、epoch、重试 |
| 节点崩溃后孤儿引擎继续扫描 | 节点已离线但容器仍在发包 | 容器标签；新实例启动清理；租约绑定 Egress；单次最大运行时间 |
| 网络分区导致双执行 | 旧节点和新节点同时扫描同一目标 | 节点 self-fence；`instance_id`；`lease_epoch`；活动 run 唯一索引 |
| 旧节点迟到结果 | 覆盖新状态或重复写资产 | `lease_epoch + node_instance_id` 校验；`409 stale_lease`；只记录拒绝事件 |
| 本机节点抢占控制面资源 | UI、数据库和 AI 任务变慢或不可用 | 默认保守并发；CPU/内存阈值自动降并发；资源上限、背压和 artifact 配额 |
| 本机节点运行时权限过高 | 节点被攻破后影响控制面主机 | 独立服务；优先 rootless Podman；最小挂载；不使用 host network；不共享数据库凭据 |
| 远程节点出口漂移 | 扫描从非预期 IP 或合规区域发出 | 节点绑定 Egress 标签；作业记录 `node_id` 和 `egress_label`；出口变化时暂停领取并要求重新确认 |
| `local_first` 隐式溢出 | 目标被远程节点意外扫描 | `allow_remote_overflow` 默认关闭；只允许 `local_first` 显式开启；本机离线或满载时展示实际候选节点 |
| 结果重复 | 资产和事实膨胀 | 幂等键、hash、批次去重 |
| 扫描噪声过大 | 触发目标封禁或误伤 | 作业级/目标级限速；默认被动优先；高危模块显式开启 |
| PostgreSQL 队列热点 | 高并发领取变慢 | 初始用 `SKIP LOCKED`；后续按 job/priority 分区或引入专用队列 |
| artifact 膨胀 | 磁盘占满 | 大小上限、生命周期策略、对象存储 |
| 误把扫描命中当漏洞 | 证据链失真 | 候选与 finding 分离，必须复核 |
| 停机后补跑风暴 | 恢复瞬间启动大量扫描 | 默认 `skip`；`catch_up_once` 最多补一个；宽限窗口有限 |
| 计划重复触发 | 同一时间槽生成多个作业 | 计划行锁 + 时间槽唯一索引 + 同事务更新 `next_run_at` |
| 时区或夏令时错误 | 扫描提前、延后或重复 | cron 使用 IANA 时区；数据库存 UTC；覆盖 DST 测试 |
| 目标授权失效后继续扫 | 扫描到已撤销范围 | 每次生成作业前重新校验 scope；失败写 `blocked_scope` |
| FOFA 结果被当成授权资产 | 扫描第三方资产 | 导入标记来源；进入扫描前必须 operator 确认范围 |
| FOFA 索引过期或错误 | 误判资产存活/归属 | 保留 `source_observed_at`；直接扫描优先；UI 显示来源时间 |
| FOFA Key 泄露 | 查询额度被盗用 | 服务端加密存储；日志脱敏；不下发前端和模型 |
| FOFA 配额耗尽 | 扫描目标无法准备 | 账户池按预算切换；查询次数硬限制；缓存命中免计费；全部耗尽返回 `429` 和明确错误 |
| FOFA API 变更 | 查询或字段映射失效 | 客户端隔离、字段白名单、契约测试和可停用开关 |

---

## 17. 最终建议

### 17.1 现在就应该做

1. [已完成] 把扫描结果解析从 Agent 工具层抽出来；
2. [已完成] 新增 `ScanJob` / `ScanStep` / `ScanWorkItem` / `ScanSchedule` 数据模型；
3. [已完成] 做 `suncrow-scan-engine` 镜像；
4. [已完成] 做单机 `suncrow-scan-node`；控制面自动注册本机节点记录和 token，节点进程/容器由部署启动；
5. [已完成] 打通一条最小流水线：discovery -> httpx -> nuclei；
6. [已完成] 支持常规扫描立即执行；
7. [已完成] 支持定时计划生成常规扫描作业；
8. [已完成] 让扫描结果进入现有资产、fact 和证据链；
9. [已完成] 新增 `0037_asset_enrichment.sql` 和 `scan_artifacts`，先补齐 Web Server、CDN、JARM、TLS、标签、首次发现和截图引用；
10. [已完成] 在现有 Assets 页面上做详情 Drawer、标签和筛选，不另建第二套资产页；
11. [已完成] 扫描列表和详情按 9.5 的信息层级实现，先保证状态、进度、产出和来源准确，再做视觉润色；
12. [已完成] 来源底座 `0034_asset_provenance.sql`、`0041_asset_sources.sql` 和资产同步页 FOFA Tab 已落地；
13. [已完成] 支持用 FOFA 导入目标创建 `target_source = fofa` 的 draft ScanJob，进入扫描前必须由操作员确认授权；
14. [已完成] 保留 ScopeSentry 导入作为过渡，不作为核心依赖。
15. [已完成] 本机节点稳定后再做远程扩展节点的快速部署，不要让单机用户先配置注册令牌。
16. [已完成] 资产页新增“资产族”关系视图：按根域聚合根域、子域、服务、端点和关联 IP，展示精确类型计数、来源矩阵，并支持从族节点跳转到对应资产 Tab 和打开单资产详情。“关联 IP”合并两类来源：族内成员资产解析出的 IP，以及 `bound_domains` 指向该族的 IP 资产；IP 是共享节点，不并入资产总数。
17. [已完成] 指纹来源/许可证和内置起始规则包（`0093_fingerprint_provenance.sql`）。
18. [已完成] APP → 域名/IP/URL 网络目标映射（`0094_app_network_targets.sql`），并接入企业资产扫描范围。
19. [已完成] naabu 前 CDN CNAME 预检和跳过证据（`0095_cdn_preflight.sql`）。
20. [已完成] 作业观测分页和 CSV 导出。
21. [已完成] 多商店采集适配器：Apple iTunes 内置，授权商店通过 HTTP JSON 端点接入。
22. [已完成] 声明式可签名采集插件（`0096_collection_plugins.sql`）、运行 API 和管理页。
23. [已完成] 采集插件加密 Header 凭据（`0097_collection_plugin_credentials.sql`）：清单只声明逻辑密钥名，服务端加密保存并在运行时注入。
24. [已完成] 只读 MCP Server（`POST /api/mcp/server`）：复用会话 Bearer Token，暴露企业、资产、资产族、扫描作业、作业差异和漏洞共 11 个只读工具；敏感键脱敏、超大响应拒绝、调用写审计。详见 `docs/mcp-server.zh-CN.md`。
25. [已完成] 采集插件签名分发（`0100_collection_plugin_registry.sql`）：管理员配置 HTTPS 注册源，
    索引和条目 Ed25519 签名，目录隔离审核，安装后单 Slug 单启用版本，支持摘要/版本/Slug 撤销和回滚。
26. [已完成] 采集注册源定时同步（`0101_collection_plugin_source_sync.sql`）：每个注册源可配置同步周期，
    active-passive 调度器原子领取到期源并同时刷新索引和撤销列表，管理页展示下次同步和最近结果。
27. [已完成] 移动应用多连接器（`0104_app_store_connectors.sql`）：iOS、Android、小程序、鸿蒙分别保存授权端点、加密 API Key、启用状态和优先级；搜索时按显式连接器或平台最高优先级解析，iOS 无连接器时回退公开 iTunes API。

### 17.2 暂时不要做

- 不要先做复杂 UI 再补数据模型；
- 不要先接十个引擎再验证调度；
- 不要把 ScopeSentry 当运行时后端；
- 不要做两套资产库双向同步；
- 不要把响应 Body、截图 base64、完整证书链塞进 `assets`；
- 不要复制 LunaFox 或 ScopeSentry 的前端代码、CSS、图标和文案；
- 不要把 FOFA 当成扫描引擎或授权来源；
- 不要内置公共 FOFA Key，也不要把完整 FOFA 响应写进 `assets`；
- 不要把扫描调度塞进 `suncrow-runner` 的 `exec` 接口；
- 不要把扫描计划塞进 `agent_triggers`；
- 不要在服务恢复后默认补跑所有历史时间槽；
- 不要在没有 benchmark 的情况下宣称“已经比肩 ScopeSentry”。

### 17.3 判断标准

当以下条件同时满足时，才能认为 Suncrow 的原生扫描面成立：

- 不依赖任何外部扫描平台也能完成一次授权扫描；
- 首次启动就有一个内建本机节点，用户不需要先部署远程节点；
- 单机作业默认 `local_only`，远程节点只有在操作员显式启用后才能领取工作项；
- 常规扫描可以立即执行，定时扫描可以按 cron 和时区稳定生成作业；
- 同一计划同一时间槽不会重复生成作业；
- 停机、重叠、范围失效都有明确的跳过记录，而不是静默丢失；
- 扫描结果有作业、阶段、run、artifact 的可追溯来源；
- 多节点执行时不会重复领取、不会接受迟到写入；
- 节点崩溃或网络分区后，旧租约会被回收，旧实例结果会被拒绝，孤儿容器会被清理；
- 越界目标会在协调层和 Egress Proxy 两层被拒绝；
- 扫描候选不会绕过证据链直接变成漏洞；
- AI 能创建扫描、读取摘要、继续规划；
- 同一目标重复扫描的资产写入是幂等的；
- 服务资产能带出技术栈、Web Server、CDN、JARM、TLS、截图和扫描来源；
- 资产详情能追溯首次发现、最后发现、变更历史和 artifact；
- 资产列表和详情不会一次性加载 Body、截图或完整 Header；
- FOFA 能配置、查询、预览和导入，来源与索引时间可追溯；
- 未确认授权的 FOFA 目标无法进入 ScanJob；
- 从 FOFA 创建的扫描作业能显示 `target_source = fofa` 和查询来源。
- 同一根域下的子域、服务、端点和 IP 能以“资产族”一次看清，不再依赖逐类翻页拼关系；
- 资产族详情能显示每个来源贡献的资产数和观测数，点击成员可直接进入既有资产详情，不新增第二套资产数据模型。

这比“把三个项目的页面拼在一起”更重要，也更符合 Suncrow 当前代码的真实基础。
