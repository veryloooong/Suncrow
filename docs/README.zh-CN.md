# Suncrow 文档导航

> 文档索引 / Documentation index。先从这里找到合适的文档，避免把已交付行为与设计提案混在一起。

项目提供双语入口：[`README.zh-CN.md`](../README.zh-CN.md) 是中文产品概览，
[`README.md`](../README.md) 是英文产品概览。多数深度设计说明以中文撰写。

English: [Documentation index](README.md)

## 状态标签

| 标签 | 含义 |
| --- | --- |
| **指南** | 如何使用、部署或运维仓库中已经具备的能力。 |
| **参考** | 清单、契约或对比；请留意文档内的基线日期。 |
| **设计 / 路线图** | 架构背景或计划中的工作，可能描述未来行为，不等同于已交付功能承诺。 |
| **历史 / 研究** | 已被替代的背景、评估或研究资料，保留用于追溯。 |

## 从这里开始

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`README.md`](../README.md) · [`README.zh-CN.md`](../README.zh-CN.md) | 产品概览、核心能力与工程亮点、快速开始与维护者入口。 | 指南 |
| [`INSTALL.md`](../INSTALL.md) | Docker、Compose、本地构建、平台注意事项与排障。 | 指南 |
| [`OPS.md`](OPS.md) | 运维、备份/密钥处理、访问面/Sliver 服务与生产注意事项。 | 指南 |
| [`local-systemd-deployment.md`](local-systemd-deployment.md) | 以本地 systemd 服务方式运行 Suncrow。 | 指南 |
| [`CONTRIBUTING.zh-CN.md`](../CONTRIBUTING.zh-CN.md) · [`CONTRIBUTING.md`](../CONTRIBUTING.md) | 贡献方向、本地开发、验证与评审约定。 | 指南 |
| [`SECURITY.md`](../SECURITY.md) | 安全模型与漏洞私下报告方式。 | 指南 |
| [`CHANGELOG.md`](../CHANGELOG.md) | 自 Suncrow 初始导入以来的分组变更。 | 参考 |
| [`UPSTREAM.md`](UPSTREAM.md) · [`NOTICE`](../NOTICE) | 独立维护政策、上游基线与归属声明。 | 参考 |

## 架构与安全

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | 代码级地图：资产/探索图、包职责、执行流程与信任边界。 | 参考 |
| [`ai-guardrails.zh-CN.md`](ai-guardrails.zh-CN.md) | 确定性 AI 护栏、规则优先级、目标门禁、审批与加固基线。 | 指南 / 参考 |
| [`managed-execution-scope-and-audit.md`](managed-execution-scope-and-audit.md) | 托管执行、范围约束与访问审计设计。 | 参考 |
| [`SANDBOX.md`](SANDBOX.md) | Docker worker/runner/egress 隔离、隔离边界与任务网段池行为。 | 指南 |
| [`vulnerability-traffic-evidence.md`](vulnerability-traffic-evidence.md) | 发现如何绑定多请求流量证据与归档。 | 参考 |
| [`task-archive-storage.md`](task-archive-storage.md) | 任务归档/恢复的存储模型与生命周期。 | 参考 |
| [`operator-advisory-review.md`](operator-advisory-review.md) | 已发布漏洞通告的审核清单。 | 参考 |
| [`pentest-graph-evolution.zh-CN.md`](pentest-graph-evolution.zh-CN.md) | 时序世界模型、证据与路径投影提案。 | 设计 / 路线图 |

## 资产

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`asset-resource-planes-design.zh-CN.md`](asset-resource-planes-design.zh-CN.md) | 外网/内网/云资源域、对象模型、归属与页面设计。 | 设计 / 实现说明 |
| [`asset-ingest-pipeline-design.zh-CN.md`](asset-ingest-pipeline-design.zh-CN.md) | 外网/内网/云统一导入契约、身份归一、幂等、快照与分阶段落地。 | 设计 / 路线图 |
| [`collection-plugins.zh-CN.md`](collection-plugins.zh-CN.md) | 声明式 HTTP JSON 采集清单、Ed25519 签名、注册源、隔离与撤销。 | 指南 |
| [`asset-ingest-hooks.zh-CN.md`](asset-ingest-hooks.zh-CN.md) | 持久化 outbox 投递、HMAC 签名、过滤、SSRF 防护与重试语义。 | 指南 |
| [`scan-content-sources.zh-CN.md`](scan-content-sources.zh-CN.md) | 签名扫描内容源、更新流程与校验规则。 | 指南 |
| [`scan-vs-scopesentry.zh-CN.md`](scan-vs-scopesentry.zh-CN.md) | 与 ScopeSentry 的能力对比及 Suncrow 模型取舍。 | 研究 |
| [`scan-p0-design.zh-CN.md`](scan-p0-design.zh-CN.md) | 接管、被动 URL、密钥与服务指纹的设计背景。 | 设计 |

## 扫描面

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`scan-plane-roadmap.zh-CN.md`](scan-plane-roadmap.zh-CN.md) | 原生扫描面架构、里程碑、当前状态与剩余工作。 | 路线图 / 参考 |
| [`tool-inventory.zh-CN.md`](tool-inventory.zh-CN.md) | Agent 工具、执行层、固定版本扫描引擎、工作流与镜像差异。 | 参考 |
| [`scan-content-quality.zh-CN.md`](scan-content-quality.zh-CN.md) | 内置指纹与字典的发布门禁，包括可复现指标。 | 指南 |
| [`scan-content-sources.zh-CN.md`](scan-content-sources.zh-CN.md) | 经过校验的内容源生命周期与发布方式。 | 指南 |
| [`scan-benchmark.zh-CN.md`](scan-benchmark.zh-CN.md) | 可复现的扫描节点吞吐与规模基准。 | 指南 |
| [`scanner-user-agent.md`](scanner-user-agent.md) | 扫描器 User-Agent 约定与归属行为。 | 参考 |

## 访问面、代理与远程执行

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`remote-agent-status.md`](remote-agent-status.md) | 已实现的内网代理/远程 Agent 切片、验证状态与剩余边界。 | 状态 / 指南 |
| [`remote-agent.md`](remote-agent.md) | 完整远程 Agent 协议、数据模型、安全模型与交付契约。 | 设计 / 参考 |
| [`c2-webshell-design-v2.zh-CN.md`](c2-webshell-design-v2.zh-CN.md) | 访问面 v2：WebShell 与 Sliver 范围、动作账本、审批、证据和风险模型。 | 设计 / 实现说明 |
| [`OPS.md`](OPS.md) | Sliver server/adapter 与操作员凭据处理的运行时拓扑。 | 指南 |
| [`c2-webshell-design-v1.zh-CN.md`](c2-webshell-design-v1.zh-CN.md) | 早期访问面设计，保留作设计历史。 | 历史 / 设计 |
| [`c2-webshell-design.zh-CN.md`](c2-webshell-design.zh-CN.md) | WebShell/C2 长文档调研与组合设计说明。 | 研究 / 设计 |

## 流量捕获与拦截

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`traffic-har.md`](traffic-har.md) | HAR 1.2 导入与导出行为。 | 指南 |
| [`traffic-rewrite-rules.md`](traffic-rewrite-rules.md) | 捕获代理的请求/响应改写规则。 | 指南 |
| [`traffic-tamper-hooks.md`](traffic-tamper-hooks.md) | 受限 Go 篡改钩子、API 与追踪模型。 | 指南 |
| [`traffic-socks5.md`](traffic-socks5.md) | 可选的 SOCKS5 入站代理与原始 TCP 录制。 | 指南 |
| [`traffic-socks5-udp.md`](traffic-socks5-udp.md) | 可选的 SOCKS5 UDP ASSOCIATE 与原始 UDP 录制。 | 指南 |
| [`traffic-transparent.md`](traffic-transparent.md) | 可选的 Linux 透明 TCP 捕获。 | 指南 |

## AI、知识与集成

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`llm-providers.md`](llm-providers.md) · [`llm-providers.zh-CN.md`](llm-providers.zh-CN.md) | 服务商配置档案、连接检查、凭据池与额度行为。 | 指南 |
| [`mcp-server.zh-CN.md`](mcp-server.zh-CN.md) | 只读 MCP Streamable HTTP 端点、11 个工具、脱敏与审计语义。 | 指南 |
| [`chat-bridge.md`](chat-bridge.md) | 入站聊天机器人桥架构与操作员工作流。 | 指南 |
| [`../sidequestion/README.md`](../sidequestion/README.md) | 在运行中向人工提问，而不中止或破坏当前意图。 | 指南 |
| [`../knowledge/README.md`](../knowledge/README.md) | 内置 ATT&CK、CWE 与 WSTG 知识来源及许可证。 | 参考 |
| [`context-telemetry.md`](context-telemetry.md) | LLM 上下文大小遥测与预算阶段说明。 | 参考 |
| [`rsi-lessons.md`](rsi-lessons.md) | 影子模式经验提取与保护措施。 | 设计 / 研究 |
| [`ghidra.md`](ghidra.md) | Ghidra sidecar 集成与静态分析工具。 | 指南 |

## 界面、身份与运维

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`branding.md`](branding.md) · [`branding.zh-CN.md`](branding.zh-CN.md) | Suncrow 标识、favicon 规范与主题预设架构。 | 指南 |
| [`theme-audit.zh-CN.md`](theme-audit.zh-CN.md) | 11 套主题审查：现状差异、运行时接入缺口、可访问性风险与分阶段优化方案。 | 设计 / 路线图 |
| [`user-management.zh-CN.md`](user-management.zh-CN.md) | 用户、角色、会话、审计、OIDC 身份绑定与安全规则。 | 设计 / 参考 |
| [`browser-navigation.md`](browser-navigation.md) | 本地开发与嵌入/静态构建的浏览器导航规则。 | 参考 |
| [`install-video-script.md`](install-video-script.md) | 安装/演示录屏脚本。 | 参考 |
| [`operator-advisory-review.md`](operator-advisory-review.md) | 外部漏洞通告的操作员审核流程。 | 参考 |

## 历史与探索资料

| 文档 | 内容 | 状态 |
| --- | --- | --- |
| [`bubblewrap-backend-plan.md`](bubblewrap-backend-plan.md) | Bubblewrap 执行后端计划，已由 Docker 沙箱取代。 | 历史 |
| [`sandbox-runtime-evaluation.md`](sandbox-runtime-evaluation.md) | 沙箱运行时对比与决策依据。 | 历史 / 研究 |
| [`ai-pr-review-technology.md`](ai-pr-review-technology.md) | REA 分析与 AI PR 审核集成提案。 | 提案 |

## 组件 README

| 路径 | 范围 |
| --- | --- |
| [`egress-guard/README.md`](../egress-guard/README.md) | 范围感知出站防护行为与测试。 |
| [`hardening/README.md`](../hardening/README.md) | 安全加固规则与资产。 |
| [`scripts/benchmark/README.md`](../scripts/benchmark/README.md) | 扫描基准测试工具。 |
| [`scripts/sql/README.md`](../scripts/sql/README.md) | 在线 SQL 索引迁移与回滚脚本。 |
| [`scripts/submission_review/README.md`](../scripts/submission_review/README.md) | 提交审核辅助流程。 |
| [`web/src/i18n/README.md`](../web/src/i18n/README.md) | 添加与校验界面翻译。 |
| [`web/public/icons/providers/README.md`](../web/public/icons/providers/README.md) | 服务商图标来源与许可。 |

## 新增或修改文档

- 把已交付行为、设计基线和未来提案放在清楚标注的章节中。
- 除非明确写出不同工作目录，命令都应能从仓库根目录直接执行。
- 使用相对路径链接，不要写本地绝对路径，并校验图片与锚点。
- 用户可见行为变化时，同步更新两种 README 语言和全部界面语言。
- 不要粘贴初始化令牌、凭据、客户数据或未脱敏的目标截图。
