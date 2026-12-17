# Suncrow 与 ScopeSentry 扫描能力对照

> 核对基线（2026-12-12，复核于 `10dca330`）：
> - Suncrow `main` `10dca330`（2026-12-12，内容包扩充后）。
> - `ScopeSentry` `d770b7a137ec2de15816fea4bd561f49cf486db2`。
> - `ScopeSentry-Scan` `cf9a46e176f0bcba6c7000bcad8b0b72b872dc63`。
>
> 范围：只比较扫描、资产发现、结果沉淀和执行编排，不比较通用 Agent、流量取证、
> C2、报告和权限体系的完整能力。
>
> 口径说明：ScopeSentry 的 `README_CN.md` 仍写着“服务端 Python FastAPI”，但当前
> 主仓代码实际使用 Go + Gin + MongoDB/Redis；本文以当前代码为准。README 声称的
> APP/小程序/ICP“自动收集”，在两个公开仓库中只核验到资产模型、查询接口和目标语法，
> 未核验到对应采集执行器，因此不把它计为已确认的开箱能力。
>
> 本轮复核没有新增扫描引擎或工作流；`10dca330` 相对上一版主要增加指纹包浏览、
> 指纹匹配端到端测试和 Sliver C2 接入，不改变下表的扫描能力判断。
>
> 2026-12-12 后续增量：`0107_scan_content_sources.sql` 增加 Ed25519 签名内容源，
> 只分发字典和 Nuclei 模板 ZIP，并逐包校验 SHA-256。它提升的是内容供应链可信度，
> 不增加扫描引擎数量，因此不改变下表的引擎/插件计数口径。发布与验签规则见
> `docs/scan-content-sources.zh-CN.md`。
>
> 2026-12-13 增量：接入 `rustscan 2.4.1` 作为可选高速 TCP 端口引擎，并新增内置
> `port-surface-rustscan` 工作流（rustscan top-1000 → nmap 服务识别）。默认端口链路
> 仍是 `naabu`，rustscan 只在操作员显式选择时启用，且仅支持 IPv4。引擎/工作流计数
> 更新为 13 / 25。

## 1. 一句话结论

- **ScopeSentry 仍然更“宽”**：17 个内置插件、插件市场、6,843 条 Web 指纹、
  20,024 行子域字典、10,769 行目录字典，以及 ksubdomain / rustscan 这类偏速度组件。
- **Suncrow 明显更“深”**：13 个强类型引擎、25 条 DAG 工作流、结构化资产图谱、
  多源归一与 provenance、作业差异/历史、候选与 finding 去重、AI 原生消费、
  scope/egress/镜像审计、节点生命周期、Ed25519 签名内容源和 active-passive 控制面。
- **字典开箱覆盖已经追平**：Suncrow 保留 **309 / 216 条**的快速默认包，同时把
  **20,000 行子域**和 **20,115 行目录**的 balanced 包固定进扫描镜像；可通过
  `wordlist_profile=small|balanced` 按工作流选择。ScopeSentry 为 20,024 / 10,769 行。
- **Web 指纹覆盖已追平**：Suncrow 保留 **374 条自有规则**，并以独立
  `scopesentry-bundled` 包导入 **6,842 条** ScopeSentry 规则（标题、响应头、
  8KB 正文预览和嵌套 AND/OR）。两套规则独立标记来源、许可证和上游 commit。
- Suncrow 的漏洞模板并不弱：节点镜像固定 ProjectDiscovery `nuclei-templates`
  `v10.1.0`，本次核验为 **9,680 个 YAML**，并支持自定义模板/POC、在线模板 URL 和
  workflow URL。真正需要补的是 Web 指纹与字典，而不是盲目扩大 nuclei 数量。

## 2. 可复验基线

| 指标 | Suncrow `10dca330` | ScopeSentry 两个仓 | 备注 |
|---|---:|---:|---|
| 扫描执行单元 | 13 个强类型引擎 | 17 个内置插件 | 两者不是同一计数口径 |
| 编排模块 | 25 条内置 DAG 工作流 | 13 个主流水线模块 + PassiveScan/CustomPlugin | Suncrow 可按阶段组合 |
| Web 指纹 | 374 条自有规则 + 6,842 条导入表达式规则 | 6,843 条规则 | 导入包保留 AGPL-3.0 来源和上游 commit |
| 内置子域字典 | 309 条快速包 + 20,000 条 balanced 包 | 20,024 行 | 开箱覆盖已基本对等，Suncrow 默认仍走快速包 |
| 内置目录字典 | 216 条快速包 + 20,115 条 balanced 包 | 10,769 行 | balanced 包更大，但不作为默认扫描强度 |
| 漏洞模板 | nuclei-templates `v10.1.0`，9,680 个 YAML | nuclei + POC 导入 | ScopeSentry 未核验到同规模随仓模板包 |
| MCP 工具 | 11 个，只读 | 17 个，含创建项目/模板/任务 | Suncrow 的只读是刻意边界 |
| 外部资产源 | FOFA、Hunter、App Store、ICP、ScopeSentry、流量、文件导入、签名采集器 | 以平台采集、导入和插件为主 | Suncrow 已验证连接器更多 |
| 资产模型 | 6 类归一资产 + 结构化 collection + provenance | 10+ 结果集合 + 项目分组 | Suncrow 图谱更统一 |

数字复验方式：

- Suncrow：`scan/engines.go`、`db/scan_profiles.go`、`db/web_fingerprint_builtin.go`、
  `scan/wordlists/`、`Dockerfile.scan-engine`、`server/mcp_server.go`。
- ScopeSentry：`ScopeSentry-Scan/internal/plugins/plugins.go`、`modules/manage.go`、
  `ScopeSentry/internal/constants/assets/{fingerprint,domain,dir}`、
  `ScopeSentry/internal/mcp/tools.go`。

## 3. 形态差异

| 维度 | Suncrow | ScopeSentry |
|---|---|---|
| 定位 | Agent 原生渗透平台，扫描是资产生产工具之一 | 分布式资产测绘与漏洞扫描平台 |
| 执行模型 | 固定引擎契约，工作项进入隔离引擎容器 | 插件在扫描节点进程内运行；自定义插件可由 yaegi 加载 |
| 编排 | Stage/Step DAG，依赖、批大小、并行分支、阶段参数覆盖 | 固定模块顺序，每模块选择插件和参数 |
| 扩展 | 强类型引擎 + 声明式、可签名 HTTP JSON 采集插件 | 17 个内置插件 + 插件市场 + Go 自定义插件 |
| 节点 | PostgreSQL 租约、标签、出口、优先级、维护/排空、版本漂移、资源调度 | MongoDB/Redis 队列、节点模块配置、最大任务数 |
| 数据 | PostgreSQL 资产、观测、候选、artifact、finding、证据 | MongoDB 按结果类型分集合 |
| AI | Planner/Worker/Main Agent 原生消费，只读 MCP 11 工具 | MCP 17 工具，可创建扫描对象 |
| 安全边界 | 作业级 scope 快照、Egress、镜像 digest、无 shell 引擎 | 用户/项目权限；公开代码未核验到同级 per-job egress |

## 4. 能力矩阵

图例：✅ 已核验；🟡 部分或需外部配置；— 未核验/未实现。

### 4.1 目标与资产发现

| 能力 | Suncrow | ScopeSentry | 判断 |
|---|---|---|---|
| 目标解析 | ✅ domain/subdomain/IP/CIDR/URL/wildcard/IDN/IPv6；企业资产库、ICP、APP 网络目标解析 | ✅ domain/URL/IP/CIDR/wildcard/IDN/IPv6；`CMP:`/`ICP:`/`APP:` 前缀 | 网络目标基本对等；Suncrow 与企业资产库结合更紧 |
| 子域枚举 | ✅ subfinder 2.6.6 + dnsx 1.3.1；自动泛解析过滤 | ✅ subfinder 2.6.8 + ksubdomain | 对等；ScopeSentry 在超大字典速度上更强 |
| 内置子域字典 | ✅ 309 条快速包 + 20,000 条 balanced 包 | ✅ 20,024 行 | 已基本对等；Suncrow 可按工作流控制强度 |
| 被动 URL | ✅ gau 2.2.4，合并 Wayback/CommonCrawl/OTX/urlscan | ✅ Wayback 聚合 Wayback/AlienVault/CommonCrawl | Suncrow 多一个 urlscan 源 |
| Web 爬虫 | ✅ katana 1.1.2 + rad 1.0/Chromium | ✅ katana + rad | 对等 |
| 子域接管 | ✅ nuclei takeover + CNAME 链、托管商指纹、NXDOMAIN/NODATA 证据 | ✅ 专用 SubdomainTakeover 插件 | 已对等；Suncrow 保留更多原始证据 |
| 外部资产源 | ✅ FOFA、Hunter、App Store、ICP、ScopeSentry、流量、扫描结果导入 | 🟡 以平台采集、导入和插件为主 | Suncrow 连接器更多 |
| APP / 小程序 / ICP | 🟡 iOS 公共商店、授权 HTTP 商店、ICP 供应商、手工批量导入；统一映射网络目标 | 🟡 有 app/mp/ICP 资产模型、查询接口和目标语法；公开代码未核验自动采集器 | Suncrow 已核验实现更多；双方都缺可审计的官方 Android/小程序采集 |
| 证书透明度/被动 DNS | ✅ Cert Spotter、crt.sh 回退、HackerTarget、可选 OTX | 🟡 以子域枚举插件为主 | Suncrow 的发现来源更细 |

### 4.2 端口与服务

| 能力 | Suncrow | ScopeSentry | 判断 |
|---|---|---|---|
| 端口扫描 | ✅ naabu 2.3.5 + nmap 7.95 | ✅ rustscan | 对等；rustscan 更快，nmap 更深 |
| 服务/协议指纹 | ✅ fingerprintx 1.1.19 + nmap `-sV` + product/version/CPE | ✅ fingerprintx 1.1.9 | 对等；Suncrow 有快速和深度两条路径 |
| NSE / UDP | ✅ nmap NSE、UDP 工作流 | — 未核验到 UDP/NSE 等价能力 | Suncrow 更强 |
| IPv6 | ✅ IPv4/IPv6 分组、naabu `-iv 6`、nmap `-6` | 🟡 目标解析支持 IPv6，扫描链路未核验到同等分组 | Suncrow 更完整 |
| CDN/WAF 预处理 | ✅ CNAME 预检、httpx/fingerprintx 边缘指纹、challenge、anycast-likely | ✅ SkipCdn + httpx/cdncheck | 已对等；Suncrow 保留触发信号和证据 |

### 4.3 Web、内容与漏洞

| 能力 | Suncrow | ScopeSentry | 判断 |
|---|---|---|---|
| HTTP 测绘/截图 | ✅ httpx 全字段；自动截图补全、重试、失效引用清理 | ✅ httpx + screenshot | 对等；Suncrow 自动补全更强 |
| Web 指纹 | ✅ httpx/wappalyzergo + 374 条自有规则 + 6,842 条导入规则；标题/响应头/8KB 正文 | ✅ wappalyzergo + 6,843 条规则 | 规则数量基本对等；Suncrow 仍缺完整正文匹配 |
| 目录扫描 | ✅ ffuf 2.3.0，自动校准、递归、内容管理 | ✅ SentryDir | 引擎能力对等 |
| 内置目录字典 | ✅ 216 条快速包 + 20,115 条 balanced 包 | ✅ 10,769 行 | Suncrow 的 balanced 包已超过对方，默认仍保持轻量 |
| 漏洞扫描 | ✅ nuclei 3.3.7 + 9,680 个固定模板；自定义/在线模板 | ✅ nuclei 3.3.6 + POC 导入 | 对等；Suncrow 随镜像模板更完整 |
| 敏感信息 | ✅ nuclei exposures + 自研模板 + trufflehog；文件/JS/PDF，节点侧掩码 | ✅ sensitive + trufflehog；支持 PDF | 对等；Suncrow 凭据处理更严 |
| 页面监控 | ✅ 周期抓取、快照 diff、变化通知、scope 校验 | ✅ PageMonitoring | 对等 |
| 被动扫描/入库钩子 | ✅ 资产入库 outbox + HMAC webhook + 重试 + 投递记录 | ✅ PassiveScan 插件 + 通用通知 webhook | 模型不同；Suncrow 更可控，ScopeSentry 更贴近进程内旁路插件 |

### 4.4 资产与结果

| 能力 | Suncrow | ScopeSentry | 判断 |
|---|---|---|---|
| 资产类型 | ✅ root_domain/subdomain/ip/app/service/endpoint | ✅ 10+ 结果集合，含 app/mp/url/crawler/sensitive/dirscan/vuln/page | ScopeSentry 页面更细；Suncrow 图谱更统一 |
| 结构化采集 | ✅ DNS/证书/HTTP/TLS/服务/ASN/RDAP/WHOIS/关系 | 🟡 以各结果集合为主 | Suncrow 明显更深 |
| 多源归一/provenance | ✅ source_count、primary_source、质量分、来源时间线 | 🟡 以集合去重为主 | Suncrow 更强 |
| 扫描差异/历史 | ✅ 作业间 diff、资产扫描历史、观测分页/CSV | 🟡 以资产变化和结果页为主 | Suncrow 更强 |
| 跨作业去重 | ✅ candidate 与 finding 都有 fingerprint/dedup_key | 🟡 任务级 duplicates/ignore | Suncrow 更强 |
| 资产族/关系图 | ✅ 企业/资产族、CNAME/跳转边、关联 IP | 🟡 以项目分组呈现；关系图仍在 TODO | Suncrow 的企业资产模型更贴合现有权限和归一链路，不引入项目层 |
| 风险日历 | ✅ CISA KEV + NVD + EPSS 资产匹配 | — 未核验到等价能力 | Suncrow 领先 |

### 4.5 编排、节点与生态

| 能力 | Suncrow | ScopeSentry | 判断 |
|---|---|---|---|
| 工作流 | ✅ 25 条 DAG；typed stages；按阶段覆盖参数 | ✅ 13 主模块固定流水线 + 插件 | Suncrow 更灵活 |
| 定时调度 | ✅ cron/时区/错过策略/重叠策略/时间槽审计 | ✅ cron | Suncrow 更严格 |
| 多节点 | ✅ 租约、标签、优先级、排空/维护、能力调度、资源健康 | ✅ 队列、节点模块配置、最大任务数 | Suncrow 更细 |
| 版本治理 | ✅ 版本漂移、一键升级、闲时自动升级、维护态 | 🟡 插件安装/检查 | Suncrow 领先 |
| 插件生态 | 🟡 固定 13 引擎；签名声明式采集器 + 注册源/审核/撤销/回滚 | ✅ 17 内置插件 + 插件市场 + 任意 Go 自定义插件 | ScopeSentry 更宽；Suncrow 边界更可控 |
| MCP | ✅ 11 个只读资产/扫描/漏洞工具 | ✅ 17 个工具，可创建项目和扫描任务 | 定位不同，不建议为追平数量开放写权限 |
| 授权/出网/审计 | ✅ scope 快照、Egress、镜像 digest、无 shell 引擎 | 🟡 用户/项目权限；自定义插件可执行进程 | Suncrow 更强 |
| 控制面 HA | ✅ active-passive，角色租约和故障接管 | — 未核验到同级实现 | Suncrow 领先 |
| 弱口令爆破 | — 明确延后 | — README TODO | 双方都未实现 |

## 5. Suncrow 已经对等或领先的部分

1. 13 个固定版本引擎覆盖子域、DNS、HTTP、端口、服务、爬虫、目录、漏洞、敏感信息和被动 URL。
2. 25 条可组合 DAG 工作流，覆盖 Web 基线、SPA、API、浏览器、目录、全端口、UDP、NSE、截图和秘密扫描。
3. nuclei-templates `v10.1.0` 固定进镜像，9,680 个 YAML，另有自定义/在线模板和 workflow。
4. wildcard、IDN、IPv6、UDP、nmap NSE、自动泛解析过滤。
5. 多源资产归一、provenance、质量分、资产族、CNAME/跳转关系。
6. DNS/证书/HTTP/TLS/服务/ASN/RDAP/WHOIS 结构化采集，以及 CT/passive DNS 发现。
7. 作业间资产 diff、资产扫描历史、observations 分页和 CSV 导出。
8. 自动截图补全、页面监控和截图失效清理。
9. CDN/WAF challenge、anycast-likely 和原生子域接管候选证据。
10. candidate/finding 跨作业去重。
11. FOFA、Hunter、App Store、ICP、ScopeSentry、流量和扫描结果导入。
12. 签名声明式采集器、注册源、隔离审核、撤销、回滚和被动入库 webhook。
13. 节点资源调度、版本漂移、一键升级、闲时自动升级和维护态。
14. active-passive 控制面，以及作业级 scope/egress/镜像 digest 边界。

## 6. 当前真实差距

### P0：直接影响资产发现完整度

| # | 差距 | 现状 | 影响 | 建议 |
|---|---|---|---|---|
| 1 | 内置 Web 指纹库 | Suncrow 374 条自有规则 + 6,842 条 ScopeSentry 导入规则；ScopeSentry 6,843 条 | 长尾产品覆盖已接近，但导入包只使用标题、响应头和 8KB 正文预览 | 已增加全量合成回归、30 个正样本、30 个良性页、命中率/误报率/精确率门槛；无锚点规则已隔离，有效规则 6,841 条。正文预览暂保持 8KB，按真实漏检再评估提高到 16KB 或做正文摘要 |
| 2 | Android/小程序官方采集 | Suncrow 有 iOS、授权商店适配器、手工导入；ScopeSentry 公开代码未核验自动采集器 | 移动端资产覆盖依赖运营方接口，无法稳定自动化 | 只接有正式授权的 Google/华为/小米/OPPO/vivo/应用宝及微信/支付宝/百度小程序接口，并保留来源和授权凭据 |

### P1：影响规模、生态和长期运营

| # | 差距 | 说明 | 建议 |
|---|---|---|---|
| 4 | 大规模扫描速度 | 已完成本地合成基准：dnsx 100k 约 1.1 秒（91,074 条/秒），naabu full 65,535 端口约 133 秒，rustscan full 约 3.2 秒；rustscan 在 loopback 上快约 41 倍但仅支持 IPv4。ksubdomain 在超大字典场景仍更快，但依赖 libpcap/cgo 且无 linux/arm64 发布件，暂不接入 | 公网目标仍需按授权和相同资源规格复测；rustscan 保持可选，不替换默认 naabu 链路；ksubdomain 只在解决 cgo/arm64 分发后评估 |
| 5 | 内容包/插件分发规模 | Suncrow 已有签名采集器、注册源、撤销和回滚，但没有 ScopeSentry 那样的成熟公共插件市场 | 做“可信内容源”而不是任意 shell 市场：指纹包、字典包、POC 包和声明式采集器统一版本、签名、许可证和回滚 |
| 6 | 内容质量评测 | 已落地发布前门禁：指纹 30 正/30 良性样本，字典检查可用率、唯一率和非法项；当前基线为召回 100%、良性误报 1/30、精确率 96.77% | 持续扩充真实脱敏样本；已知 `OBSERVA` 标题子串误报留给上游规则治理，不写产品特判 |

### P2：平台增强，不阻塞当前资产收集

1. active-active 控制面：当前 active-passive 已可用，active-active 需要外置任务运行态、跨实例广播和无粘性会话。
2. MCP 写操作：Suncrow 当前只读 11 工具；是否开放受控创建扫描任务应单独做授权设计，不建议直接追平 ScopeSentry 的 17 工具。
3. 弱口令爆破：双方都未实现，继续延后；需要单独授权门禁、锁定保护和容器权限设计。

## 7. 建议路线

**第一阶段：内容覆盖（最高优先级）**

1. 已落地第一版 curated 包：374 条自有 Web 指纹、6,842 条 ScopeSentry 导入规则，固定 commit + SHA-256 的 20k 子域/20k 目录 balanced 字典。
2. 建立签名内容包格式，统一承载 Web 指纹、子域字典、目录字典、nuclei 模板/POC 和采集器清单。
3. 继续扩充高价值国产系统、安全设备、BMC、视频设备和行业系统指纹，并保留来源、许可证和版本。
4. [已完成] 增加包级回归样例，评测命中率、误报率和去重效果；内容包支持按节点能力按需下载与回滚。

**第二阶段：移动端与授权数据源**

5. 接有正式授权的 Android 商店和小程序接口，统一进 `app` 资产并保留平台、开发者、版本、商店链接和授权来源。
6. 保持 app 到域名/IP/URL 的网络目标映射，扫描前继续走企业/任务授权检查。

**第三阶段：速度与生态**

7. [已完成] rustscan 已作为可选引擎接入，并完成 1k/20k/100k DNS 与 top:1000/full 端口的本地可复现 benchmark；ksubdomain 在解决 libpcap/cgo 与 linux/arm64 分发前暂缓。
8. 扩展可信采集器目录，但不引入任意 shell 插件；只导入经许可证审查的指纹数据，不复制其 POC、字典或前端资源。

## 8. 不建议照搬

- 指纹库按 AGPL-3.0 导入并保留上游 commit、来源 URL 和商业使用附加条款提示；
  POC、字典和前端资源仍不直接复制，避免许可证和供应链边界失控。
- 不把固定 13 引擎改成任意进程内插件。ScopeSentry 的 yaegi 自定义插件可使用标准库和
  `os/exec`，灵活但安全边界明显弱于 Suncrow 的强类型引擎 + 签名声明式采集器。
- 不为追平 MCP 工具数量开放写接口。Suncrow 的只读 MCP 更适合作为 Agent 资产上下文入口。
- 不做两套资产库双向同步。Suncrow 资产图谱是唯一事实源，外部平台只做导入连接器。
- 不引入 ScopeSentry 的“项目”概念。Suncrow 继续以企业、资产族、资产和任务范围组织数据；
  再叠一层项目会造成重复归属，并与企业权限、跨任务去重和资产归一冲突。
- 不把 rustscan 当作默认端口链路，也不为了追平而强行接入 ksubdomain：rustscan 保持操作员可选，
  naabu 仍是默认；ksubdomain 需要先解决 libpcap/cgo 与 linux/arm64 分发问题。

## 9. 复验命令

```powershell
# Suncrow 引擎、工作流、内置指纹和字典
rg -n 'Engine:' scan/engines.go
rg -n 'name:\s+"[a-z0-9-]+"' db/scan_profiles.go
(Select-String -Path db/web_fingerprint_builtin.go -Pattern '^\s*\{"[^"]+",').Matches.Count
python -c "import gzip,json; p=json.load(gzip.open('db/fingerprints/scopesentry_fingerprints.json.gz')); print(p['rule_count'])"
go test ./db -run "TestBundledFingerprintPack" -count=1 -v
Get-Content scan/wordlists/subdomains.txt | Measure-Object -Line
Get-Content scan/wordlists/common.txt | Measure-Object -Line
Get-Content scan/wordlists/SOURCES.md

# ScopeSentry 指纹和字典
$f = Get-Content internal/constants/assets/fingerprint -Raw | ConvertFrom-Json
$f.Count
Get-Content internal/constants/assets/domain | Measure-Object -Line
Get-Content internal/constants/assets/dir | Measure-Object -Line
```
