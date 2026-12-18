# ARTEX 三仓库提交评估与 Suncrow 借鉴建议

> 评估日期：2026-12-17
> Suncrow 评估基点：`ce39d040`（`main`；初始上游基线为 BaaRai `8f2fd634`，2026-12-05）；源码核实读取当前工作树，依赖差异同时标注已提交 HEAD 与未提交工作树，避免把其他在途改动误算为本报告成果。
> 外部仓库 HEAD：
> - RuoJi6/ARTEX：`c8a694f1`（2026-12-16）
> - BaaRai/ARTEX：`9c5069c6`（2026-12-17）
> - jiwoochris/artex-global：`06b36d72`（HEAD 日期 2026-11-19）
> 状态：Research / Reference
> 补正记录（2026-12-17）：第一轮追加 Agent SDK（Norma）依赖线核对，详见 4.11；第二轮复核确认上一版仍只补了 SDK，遗漏了多项安全边界与可靠性问题，新增 4.12–4.17，覆盖 StatefulTargetGuard 绕过与 lease、sandbox egress/operator deny、shared browser/CDP、凭据 probe、Python 沙箱、scope attribution、workspace 访问控制、finding retest verification、依赖漂移与 Docker 清理/流隔离。
> 范围：对三个仓库近几个月提交记录做主题归纳，并逐项对照 Suncrow 当前源码核实缺口。本文是静态代码评估，未运行三个上游项目或其测试，也不以 GitHub 热度作为工程结论依据。
> 工作树落地状态（2026-12-18）：第 1–9 节保留为 2026-12-17 的评估快照，不回写为已完成项；finding case 去重/合并、restricted triage 任务模式与前端管理的实施范围、验证结果及环境限制见第 10 节。当前改动位于未提交工作树，不等同于已合入 `main`。
> 专项补正（2026-12-18）：追加第 11 节“RuoJi6/ARTEX 沙箱容器管理”专项评估；原结语顺延为第 12 节。该专项已按 11.1 的 P1/P2 前四项落地，实施明细与验证结果见 11.7。

## 1. 执行摘要

### 1.1 核心判断

这三个仓库不能按“同一个项目的普通 fork”来比较：

| 对象 | Git 关系 | 当前判断 |
| --- | --- | --- |
| RuoJi6/ARTEX vs jiwoochris/artex-global | 共享最早根提交 `0ef85614`（2026-07-26），在 `d0033724`（2026-10-03）之后分叉 | 同源分叉。RuoJi6 持续维护，近期重点是小而准的安全、沙箱、任务控制与目标质量问题；Global 基本停止核心演进，主要是本地化和防御检测资料 |
| BaaRai/ARTEX vs 前两者 | `git merge-base` 为空；BaaRai 的 ref 含多个根提交（最早为 2026-10-12） | 独立代码线，没有共同 Git 祖先。不能按普通 fork 的 ahead/behind 解释，也不能把 RuoJi6 的提交直接当成 BaaRai 的下游版本 |
| Suncrow vs BaaRai | Suncrow `NOTICE` 记录的初始导入基线为 `8f2fd634be17e58995043159813642654e3c22c5`（2026-12-05） | **2026-12-05 以前的大部分 BaaRai 能力已由 Suncrow 继承；真正需要优先筛选的是基线之后的增量，以及 Suncrow 自己尚未实现的能力** |

提交量不是重点，但能解释评估方向：

- **BaaRai/ARTEX 是最大的借鉴源**：从 Suncrow 基线 `8f2fd634` 到 `9c5069c6` 共有 883 个提交（含 merge；非 merge 564 个）。近期集中在被动流量分析、证据完整性、观察范围与信息增益停滞、覆盖前沿、LLM 传输可靠性和沙箱加固。
- **RuoJi6/ARTEX 适合借“小而准的工程修复”**：目标去重与质量约束、首步种子意图、`exhausted_reason`、worker 墙钟预算、LLM/MCP 侧安全加固等，改动集中、收益直接。
- **jiwoochris/artex-global 适合借原则，不适合整体迁移代码**：它在 2026-11 之后没有近期核心 agent 演进；可借的点主要是“输出语言与内部推理分离”和“文档/检测规则可执行、纳入 CI 门禁”。

**补正：Agent SDK（Norma）依赖线此前漏评。** Suncrow 实际生效的 SDK 不是 `go.mod` 的 `require` 行所写的 `v0.4.11`，而是 `replace` 指向的 `BaaRai/Norma v0.4.13`；BaaRai/ARTEX 已在 2026-12-14 升到 `v0.4.14`。虽然只差一个 patch，但包含 hook fail-closed、PreToolUse 顺序与重写输入二次校验、Skill 参数注入防护、LLM 响应体读取上限、NOA 窗口增长节奏修复，应列入 P0。RuoJi6（`v0.4.3`）和 Global（`v0.4.4`）使用的官方 Norma 反而更旧。

**补正：上一版仍有系统性查漏。** 第二轮按“安全检查、命令拦截、sandbox egress、凭据流向、数据归属、证据验证、工作区边界、依赖与清理语义”重新扫描 BaaRai 基线后的修复类提交，确认多项真实缺口：最严重的是 `StatefulTargetGuard` 被 guard 提前返回绕过（4.12）、`target_fingerprint` 未执行 sandbox egress 策略且 operator deny 规则未进入 sandbox（4.13）、shared browser/CDP 跨会话事件暴露与危险工具未过滤（4.14），以及 finding retest 可绕过 S1 证据门直接升级为 verified（4.16）。这些不是“以后再优化”的功能项，而是当前边界语义不一致导致的安全/可靠性缺口。

### 1.2 最值得立即落地的八项

1. **P0：将 Agent SDK 升级到 `BaaRai/Norma v0.4.14`**。Suncrow 当前有效版本是 `v0.4.13`，落后一个 patch；同步按 `86b46173` 调整 `guard/guard_test.go` 对 hook panic 的 fail-closed 期望，并补 OpenAI content chunk 兼容层（见 4.11）。
2. **P0：覆盖账本引用流量 ID 的任务归属校验**。Suncrow 目前只校验路线发现工件，没有校验 `no_issue_found` 证据里引用的 traffic ID 是否真实存在且属于当前任务。
3. **P0：目标/意图卫生 bundle**。包括 `set_goals` 去重、拒绝回显操作员目标、代码固定的目标质量规则、把种子意图改成“起始攻击面盘点”、持久化 `exhausted_reason`、向 worker 注入数值墙钟预算。
4. **P0：平台拒绝/预算语义的防伪造**。Suncrow 已有平台控制横幅和不可信边界，但缺少对这类“平台口吻”的统一规范化引用、harness 签发的拒绝归因，以及等待校验对 `target_response`/未验证事实的拒绝。
5. **P1：LLM 响应头超时与流空闲超时**。避免上游连接在响应头或 SSE 中间静默卡死，拖到整个任务墙钟预算耗尽。
6. **P1：被动流量信号与访问缺口分析**。只读扫描已录制流量，向 planner 提供零额外请求的 lead；随后再做 BOLA/blind diff/AI surface。
7. **P0：补齐 guard 与 sandbox 的真实执行边界**。先修 `StatefulTargetGuard` early-return 绕过、multi-host lease 非原子/取消后获租、`target_fingerprint` 未经 sandbox egress、operator deny 规则未下发到 runner（4.12–4.13）。
8. **P0/P1：收紧浏览器、凭据与证据升级路径**。修 shared browser/CDP 会话隔离与危险工具过滤、web search probe 的 stored-credential route 绑定、finding retest 自动 `verified` 绕过 S1 gate，并补 scope attribution 审批过滤与 workspace 私有目录拒绝（4.14、4.16）。

### 1.3 战略上最匹配 Suncrow 的方向

Suncrow 已经有两条图（资产图、探索图）、`coverage_ledger`、`capability_ledger`、`coldgraph`、`discovery_gate`、`prove_goal`，以及明确的“严格证据来源”约束。最匹配的不是另一个大而全的 agent 平台，而是 BaaRai 正在形成的这组能力：

- **结构化观察范围**：让“没发现”变成带有 host/path/method/actor/状态/未测试维度的证据，而不是一句泛化的否定结论；
- **信息增益停滞判断**：区分“重复方向”“host 连续零增益”“还有未解锁链/盲点”与“可以验证或收口”；
- **确定性被动流量分析**：把已经被动录到的 CORS、JWT、Cookie、secret、错误泄露、访问缺口、blind oracle、对象 ID 流、AI surface 转成 planner lead；
- **覆盖前沿**：把 `coverage_ledger` 从记录表推进为可按 cell 推进、可被 operator waiver 的 coverage mode。

这些方向都能接入 Suncrow 自己的类型、来源和审批体系，不需要引入外部大模型服务。

## 2. 评估方法与边界

- 使用完整 clone 的本地 Git 仓库，通过 `git rev-list`、`git shortlog -sne`、`git log --since/--until`、`git show` 和文件级源码审阅核实。
- 统计口径：表内“提交”为 `git rev-list --count <ref>` 的提交总数；“merge/非 merge”按 parent 数区分；月份按 commit date 所在月份统计；“Git 身份数”按 `git shortlog -sne` 的姓名+邮箱身份计，只用于说明参与面，不代表独立贡献者人数。
- 对 Suncrow 的判断以当前工作树源码为准，不以提交标题或文档声明为准。重点核对：`agent/`、`server/`、`db/`、`traffic/`、`evidence/`、`guard/`、`docs/` 与 `.github/workflows/ci.yml`。
- 本文没有执行三个上游仓库的测试或在线目标测试；没有把上游新增代码直接复制进 Suncrow。实际落地时须按 `docs/UPSTREAM.md` 做手动适配并记录上游 commit。

## 3. 三仓库提交画像

### 3.1 总表

| 仓库 / 跟踪 ref | HEAD | 关系 | 总提交 | merge / 非 merge | 月度提交（2026-07 至 2026-12） | 近期活跃度判断 |
| --- | --- | --- | ---: | ---: | --- | --- |
| RuoJi6/ARTEX `refs/remotes/ruoji6/main` | `c8a694f1` | 共享根 `0ef85614`；在 `d0033724` 后与 Global 分叉 | 870 | 181 / 689 | 7 月 11、8 月 263、9 月 176、10 月 243、11 月 95、12 月 82 | 活跃；近期提交小而集中，测试覆盖和发布节奏稳定，已到 `v0.3.41` 系列 |
| BaaRai/ARTEX `origin/main` | `9c5069c6` | 无共同祖先；含多个根提交 | 2453 | 926 / 1527 | 7–9 月 0、10 月 84、11 月 1145、12 月 1224 | 极高活跃；Suncrow 基线后 12 天新增 883 个提交（564 个非 merge） |
| jiwoochris/artex-global `refs/remotes/global/main` | `06b36d72` | 与 RuoJi6 共享根；分叉基线 `d0033724` | 801 | 64 / 737 | 7 月 11、8 月 263、9 月 176、10 月 343、11 月 8、12 月 0 | 基本停更；11 月后没有新的核心演进，主要是本地化、检测资料与发布工程 |

Git 身份数分别为：RuoJi6 31、BaaRai 191、Global 25。BaaRai 存在多个根提交，因此“总提交”“merge”统计不能用来推断其与另外两个仓库的代码先后关系。

### 3.2 RuoJi6/ARTEX：小步、高信号的任务控制与安全修复

近期重点主题：

| 主题 | 代表提交 | 价值 |
| --- | --- | --- |
| 目标拆解质量 | `471d3131`、`7880e482`、`fb2b525c` | 把目标质量规则固定为代码尾部；拒绝把操作员目标原样回显为目标；`set_goals` 幂等，避免重复目标阻塞完成 |
| 种子意图与预算语义 | `e6f57d77`、`67459a5f`、`19c70119` | 初始种子意图改为“先盘点攻击面”；持久化 intent 耗尽原因；向 worker 说明本次 run 的数值墙钟预算 |
| MCP 访问控制 | `0a0158a4` | 给 MCP server 增加来源 IP/CIDR allowlist、可信代理处理和 fail-closed 配置读取 |
| 沙箱与控制面加固 | `c8a694f1` | 修正 sandbox-to-host 逃逸链并加固控制面；其隔离架构与 Suncrow 不同，适合当作攻击面复核清单，不建议整包移植 |

观察：这一线的提交通常在几十到几百行范围内，说明问题和验收标准写得具体，适合 Suncrow 逐项吸收到现有模块。

### 3.3 BaaRai/ARTEX：从“能跑”走向“证据、规划、覆盖和隔离闭环”

Suncrow 基线 `8f2fd634` 之后，BaaRai 的高价值增量集中在五组：

| 主题组 | 代表提交 | 核心变化 |
| --- | --- | --- |
| 被动流量与证据闭环 | `665f2e38`、`9ffec0b8`、`2dc5dde2`、`f870da0a`、`595f7f6d`、`a84054ad` | 从已录制流量中提取被动信号、访问缺口、BOLA 候选、blind diff、AI surface、压缩 surface 与递归 JSON diff；并给覆盖账本增加 traffic ID 的真实性/任务归属校验 |
| 观察范围与信息增益 | `2269d7ba`、`4e0452a9`、`b315368b` | 结构化的 `observation_scope`、未测试维度、`unlocked_chains`、host 连续零增益、`pivot`/`pivot_surface`/`verify_or_close` 分级提示 |
| 覆盖任务模式与前沿 | `14028942`、`0fe62fc8`、`96005215`、`ff32d3df`、`859af48b` | `task_mode=coverage`、cell 级 coverage frontier、scope-safe seeding、actor 作用域不变量、operator waiver、风险类别别名规范化 |
| 可靠性与安全 | `921bdf9f`、`a05a4a73`、`90401284`、`a1f18af7`、`ee276d07` | LLM 响应头/流空闲超时；平台拒绝与预算横幅的规范化、签发归因和等待校验；Linux worker Landlock 策略 |
| 证据与可观测性 | `6a656487`、`5657ff32`、`b6d2c1b2` | `md-zip` 证据包离线校验与有界读取；可选 OTel GenAI span，默认不导出 prompt |

还有几项明显更大、更偏产品方向的投资：JEPA 世界模型 sidecar（`6d23ef6b`、`9c5069c6`）、异步 DNSLog OOB 归因与 planner 唤醒（`2afa6b3c`、`10b55e9e`）、Android/ADB/APK 能力（如 `786b6af0`、`f51cd1b1`、`42b20e8d`）、finding 状态修改工具（`067f2bb1`）。这些在本文中分别归入“只取架构原则”“有条件借鉴”“暂缓”。

观察：BaaRai 近期的大功能普遍不是只加 prompt，而是“确定性分析器 + 明确的数据边界 + 证据引用 + 上限/预算 + 测试”。这与 Suncrow 的严格 provenance 和运行边界高度契合。

### 3.4 jiwoochris/artex-global：本地化、检测资料和工程门禁

Global 的 `CHANGELOG.en.md` 明确写明它基于上游 0.3.15，核心 agent 功能没有大改。近期提交主要是：

- 认证与首次初始化加固：`bc722321`（setup token、默认 `127.0.0.1`、CORS allowlist、密码变更使旧会话失效等）；
- 默认英文与多语言：`1c0f109c`，以及后续西班牙语、日语支持；
- 测试与国际化一致性：`82eed5ad`（Vitest 单元测试 + i18n key 一致性检查）；
- 防御/检测资料：`detections/` 下的 Sigma、Suricata、ATT&CK Navigator、CSV/MISP indicators，以及对应的规则编译、匹配、一致性测试；
- 工程门禁：`scripts/check-doc-links.py` 校验相对链接和 GitHub 风格标题锚点，规则测试纳入 CI；
- 拦截失败向人工收敛：`6474ad6a`（rules 无法读取时 fail toward human）。

结论：**Global 的核心 agent、调度和图模型没有值得 Suncrow 优先吸收的近期演进**。它的认证加固已与 Suncrow 现有实现高度重合；真正可借的是 i18n 的解耦原则、文档/检测规则可验证并纳入 CI 的方法，而不是复制它的本地化数据和产品特定规则。

## 4. 代码级核实：建议与缺口

### 4.1 优先级总表

| 优先级 | 借鉴点 | 上游证据 | Suncrow 当前核实 | 结论 |
| --- | --- | --- | --- | --- |
| P0 | Agent SDK 升级到 `BaaRai/Norma v0.4.14` | BaaRai `fb9bb2d4`、`86b46173`；Norma `6065ce7`、`716bab4`、`36fb676`、`d6063ab`、`07c57b2`、`c349ca4` | Suncrow `go.mod` 的 `require` 写 `v0.4.11`，但 `replace` 实际指向 `BaaRai/Norma v0.4.13`（`go.sum` 也只有 v0.4.13）；`guard/guard_test.go` 仍期待 hook panic | 一个 patch 的确定性升级；同步调整测试并跑回归 |
| P0 | 覆盖账本校验 traffic ID 真实且属于当前任务 | BaaRai `9ffec0b8`：`agent/coverage_ledger.go`、`agent/finding_recorder.go`、`evidence/store.go` | `agent/coverage_ledger.go` 的 `recordCoverage` 只检查 `discovery_artifact`，没有 traffic 引用检查；`evidence/store.go:206` 只有全局 `TrafficExists`，没有任务归属校验 | 直接落地，成本低、证据完整性强 |
| P0 | 平台拒绝/预算口吻防伪造与等待来源校验 | BaaRai `a05a4a73`、`90401284`；`agent/platform_voice.go`、`db/planner_progress.go` | Suncrow 已有 `[Suncrow platform control, not target defense]` 横幅、`[Budget reached]` 文本和 untrusted boundary，但没有平台口吻规范化引用、签发归因；`db/planner_progress.go:217` 的等待校验仍接受任何 confirmed `blocked` fact，未拒绝 `target_response`/unverified | 高价值适配项；先做等待来源校验，再做完整规范化 |
| P0 | 目标/意图卫生 bundle | RuoJi6 `fb2b525c`、`7880e482`、`471d3131`、`e6f57d77`、`67459a5f`、`19c70119` | Suncrow `agent/tools.go:2367-2453` 只判空后插入，无去重/回显拒绝；`agent/goals.go` 只有 `goalsScopeTail`；`server/server.go:2693` 仍是“完成整个目标”的种子；`server/engine.go` 标记 exhausted 但不保存原因；worker 只有抽象预算描述 | 直接落地，拆成 6 个小提交或 2 个 bundle |
| P1 | OpenAI-compatible content chunk 列表兼容 | BaaRai `8acde562`：`agent/openai_content_compat.go`、`agent/provider.go` | Suncrow `agent/provider.go` 直接使用 Norma provider，无等价传输层；Norma 仍把 `content` 按字符串解码 | 若接入 Mistral 等返回 typed chunk 的 reasoning 模型，必须补流式/非流式归一化 |
| P1 | LLM 响应头超时 + 流空闲超时 | BaaRai `921bdf9f`：`agent/llm_timeout.go` | `agent/provider.go:660` 构造 transport 时未设置显式 response-header/stream-idle 超时；未发现对应 `llm_timeout` 模块 | 直接落地，重试/健康轮换前先把卡死连接分类出来 |
| P1 | 被动流量信号、访问缺口、BOLA/blind diff、AI surface | BaaRai `665f2e38`、`9ffec0b8`、`2dc5dde2`、`f870da0a`、`595f7f6d` | `traffic/` 只有捕获、回放、重写、证据、归档等文件；不存在 `signals.go`、`access_gaps.go`、`blind_diff.go`、`producer_consumer.go`、`ai_surface.go` | 最有战略价值；按“被动信号/访问缺口 → blind/BOLA/AI surface”分阶段落地 |
| P1 | 信息增益停滞、`observation_scope`、链式感知 | BaaRai `2269d7ba`、`4e0452a9`、`b315368b` | `agent/tools.go:51-108` 只有简单文本重复 + finding 的 `detectStagnation`；无 observation scope、unlocked chain、host 连续零增益；`docs/pentest-graph-evolution.zh-CN.md` 仍是设计提案 | 与 Suncrow 双图演进最匹配；先做 typed observation scope + gain-aware stagnation，再做 typed chain rules |
| P1 | coverage task mode + Active-SLAM frontier | BaaRai `14028942`、`ff32d3df`、`0fe62fc8`、`96005215`、`859af48b` | 已有 `coverage_ledger` 和 entry priority，但无 `coverage_frontier`、`task_mode`、waiver 和完成门控 | 做 MVP：只保留 scope-safe seeding、ledger 状态同步、planner 未覆盖 cell、operator waiver；默认 goal mode 不变 |
| P1 | MCP endpoint 来源 IP/CIDR allowlist | RuoJi6 `0a0158a4`：`server/mcp_server_access.go`、`server/mcp_server.go` | `/api/mcp/server` 复用会话 Bearer，具备只读/脱敏/审计，但无来源 allowlist；已有 `clientIP(r, s.trustedProxies)` 和 `SUNCROW_TRUSTED_PROXIES` 解析 | 小改动、直接的网络边界加固 |
| P2 | `traffic_surface` 压缩摘要 + 递归 JSON diff | BaaRai `a84054ad` | 有 traffic_search/traffic_get/evidence，无专用 surface summary 与递归 JSON diff | 与被动信号配合，降低 planner token |
| P2 | Linux worker Landlock 文件系统策略 | BaaRai `a1f18af7`、`ee276d07`：`landlock/`、`sandbox/landlock_policy.go`、`cmd/artex-exec-wrap` | Suncrow 已有只读 rootfs、cap drop、no-new-privileges、workspace-only mount、UID/task network 等更强组合，但没有 Landlock 细粒度策略 | 可选纵深；先评估内核/镜像兼容与降级策略 |
| P2 | 可选 OTel GenAI span | BaaRai `b6d2c1b2`：`llmrec/otel.go`、`telemetry/genai.go` | 有 `llmrec` 本地记录/上下文遥测，但没有 OTLP GenAI exporter | 运维可选；必须默认不导出 prompt/secret |
| P2 | 导出 finding 证据包离线校验 | BaaRai `6a656487`、`5657ff32`：`cmd/artex-evidence-verify`、`evidence/exportverify` | `evidence/store.go` 读写时校验 SHA-256；`cmd/suncrow-archive-check` 只是 S3 上传/下载自检，不是 findings 导出包校验器 | 证据链增强；注意“完整性通过”不等于“未漏报、真实性已证、结论正确” |
| P2 | 可选 finding 状态工具 + 内置审批 | BaaRai `067f2bb1` | finding 状态目前主要由 UI/API 修改，agent 未开放改状态 | 如未来允许自动 triage，必须走不可绕过审批；现在非刚需 |
| P2 | 输出语言与内部推理语言解耦 | Global i18n 提交与 `CHANGELOG.en.md` | 有多语言 UI、`finding_report_zh.go`、i18n 检查，但 `agent/promptcatalog.go:98,139`、`agent/retester.go:15`、`agent/mainagent.go:100` 仍有固定英文回复；未发现统一 code-owned 输出语言指令 | 低风险产品原则；只约束用户可见输出，不改内部推理与证据原文 |
| P2 | 文档相对链接/锚点门禁 | Global `scripts/check-doc-links.py`、docs CI | Suncrow 有 `web/scripts/check-i18n.mjs` 和前端 markdown 单测，但未发现 docs 链接/锚点校验 | 低成本质量项，适合当前中英文文档较多的仓库 |
| P2 / 未来 | 攻防检测规则包（Sigma/Suricata/ATT&CK/IoC） | Global `detections/`、8 套检测测试 | Suncrow 有 `knowledge/` 的 ATT&CK/CWE/WSTG，但没有检测规则包与匹配测试 | 若扩展到紫队/防御交付再做，不复制 Global 的产品特定规则 |
| Research | JEPA 世界模型 sidecar 的设计原则 | BaaRai `6d23ef6b`、`9c5069c6` | 当前无 ML sidecar；不建议现在接入模型 | 只借“off/shadow/active、无秘密、可 fail-open、只做 advisory、隔离 sidecar、模型永不成为证据”的原则 |
| Research | 异步 DNSLog OOB 归因与 planner 唤醒 | BaaRai `2afa6b3c`、`10b55e9e` | 未发现 DNSLog 回调平台子系统 | 若完善 SSRF/RCE/blind OOB 证据链，这是强候选；需独立基础设施与归因信任模型 |
| 暂缓 | Android/ADB/APK 能力 | BaaRai `42b20e8d`、`786b6af0`、`f51cd1b1` 等 | 与当前 web/内网/云渗透主线偏离较大 | 当前不建议吸收，避免把资源摊薄到大工程 |

**第二轮复核新增项（按优先级排序，证据见 4.12–4.17）：**

| 优先级 | 借鉴点 | 上游证据 | Suncrow 当前核实 | 结论 |
| --- | --- | --- | --- | --- |
| P0 | StatefulTargetGuard 不得被 guard 提前返回绕过 | BaaRai `ab0fe4fd` | `guard/guard.go:202` 在无规则/无 target gate/无持久化时直接返回；`CheckStatefulTool` 只在 `guard/guard.go:290` | 启用 stateful guard 但未启用其他 guard 功能时，baseline/lease 完全不执行；先修并补三种 guard 组合回归 |
| P0/P1 | `target_fingerprint` 在 sandbox 模式执行 egress policy | BaaRai `1044606f` | `server/target_fingerprint.go:120-158,327-335` 只过 target gate 和 pinned dialer；没有 `SandboxEgressPolicy`、redirect `CheckURL`、`SandboxScopeDialContext` | panel 侧指纹请求可绕过 worker egress；缺 policy 必须 fail-closed |
| P0/P1 | operator deny rules 进入 sandbox egress | BaaRai `a3f30a6f`、`9534bda7`、`2a0cc374`、`659a2561` | `server/sandbox.go:185-207` 只读 `task_intercept_rules.action='allow'`；`sandbox/types.go:97` 的 `ExecRequest` 无 deny 字段；`sandbox/policy.go` 只有 scope allowlist 和内置 denied prefixes | sandbox 内直连/代理可访问被 operator deny 的已批准 scope；deny 必须优先且无效规则 fail-closed |
| P0/P1 | finding retest 不得仅凭 verdict 升级 `verified` | BaaRai `21572692` | `db/finding_retests.go:279-285` 在 `completed` + `reproduced/fixed` 时直接写 `verification_status='verified'`，绕过 `update_finding_report` 的 traffic binding/POE/逐字引用 S1 gate | 停止自动升级；保留 retest 结论和人工 Fixed 状态，验证仍只走 S1 gate |
| P0/P1 | shared browser / CDP 会话隔离与危险工具过滤 | BaaRai `64b5e5de` | `server/sharedbrowser_cdp_proxy.go:57,89-96,182-250` 接受任意 Origin、撤销不关闭活动 socket、广播全部 raw events；`server/assembly.go:127-153` 未过滤 `browser_run_code_unsafe`、`browser_file_upload`、`browser_drop` | 共享 CDP 连接可能承载多个会话，存在跨运行事件读取和撤销后残留连接；必须做 session 白名单、断连失效和工具 deny |
| P1 | Stateful mutation lease 原子性与取消语义 | BaaRai `ff047f9a`、`bbabd368` | `intercept/stateful_guard.go:579-592` 逐 host 获取，后一个冲突不回滚前一个；`WaitForMutationLease` 在 `ctx.Done` 后仍 `tryOnce()` 并可能获租 | 改为单锁批量校验/获取；取消路径只观察，不获取 lease |
| P1 | curl `-X` 短选项簇与 shell 分类 | BaaRai `e0537576`、`984b46e7` | `intercept/stateful_guard.go:481` 的 `mutatingMethodFlagRe` 要求 `-X`/`--request` 前是开头或空白，漏掉 `curl -sSX POST` 等；分类主要依赖正则，缺少 wrapper/脚本展开 | 补短选项簇和代表性 wrapper 回归，避免漏判写操作及误报只读请求 |
| P1 | credential probe 绑定已配置 route | BaaRai `64b5e5de` | `server/server.go:5112-5164` 从请求取 backend/proxy，空 key 回退 stored key；DeepSeek 直接取当前 profile；未复用 `sameLLMCredentialRoute`/`newModelURLGuard` | stored key 可被发往请求指定的不同 backend/proxy；按 `testLLM` 的 route guard 收紧 |
| P1 | Python 工具防 workspace import shadowing，保留 CA/字节码变量 | BaaRai `54a168b0`、`a048b0f2`、`b4a98f16`、`816f0e38`、`dc1d834d`、`8d38aae3` | `server/customtool.go:690,1216` 未加 `-P`；worker 无 `PYTHONPYCACHEPREFIX`/`PYTHONDONTWRITEBYTECODE`/`PYTHONNOUSERSITE`；`sandbox/validate.go:63-74` 未保留 CA trust 变量 | 防 workspace 同名模块/.pth/pycache 劫持，并防 panel CA 路径污染 worker |
| P1 | scope-derived attribution 只用 operator-approved scope | BaaRai `64b5e5de` | `db/companies.go:526-613` 的 domain/IP/IP/CIDR/ICP 归因和 `780-825` 的解析查询均未过滤 `approved_by_operator`；agent `add_company_scope` 可写未审批行 | 未审批范围不得改变资产归属；与 sandbox egress 的审批边界保持一致 |
| P1 | workspace API 拒绝私有子树并防 hardlink/raced target | BaaRai `21accc3d`、`3c0bdc60` | `server/workspace.go:192` 只拒绝 4 个前缀，数据根下还有 `transcripts`、`noa`、`exec-scripts`（本地 runner 还有 `egress-audit`）；已有 `os.Root`/symlink 防护，但无 Nlink 与 `os.SameFile` 二次校验 | 先补 denied prefixes，再补 hardlink/inode alias 与读写竞态防护 |
| P1 | 依赖漂移与 `x/net` 安全升级 | BaaRai `939bda53`、`7b2a9926`、`7304ec16`、`1c8763cb`、`2ab532ec`、`6217b1cc`、`e573795b` | 已提交 HEAD 的 `x/net` 为 `v0.62.0`、`x/crypto v0.59.0` 等；当前未提交工作树已有 `x/net v0.64.0`/`x/crypto v0.60.0`；`939bda53` 记录 CVE-2026-97044/97047 在 v0.64.0 修复 | 用独立依赖提交升级并跑 govulncheck/build/test；不要把工作树已有改动算作已提交 |
| P1 | Docker exec stream 隔离 | BaaRai `96b7b5d9` | `sandbox/client.go:24-30` 使用 pooled transport；`sandbox/docker.go:1265-1306` 的 create/start 复用 `dockerDo`，未为 exec hijack/stream 使用专用连接 | 大输出、取消或并发 exec 可能污染后续响应；exec start 应禁用 keep-alive/使用独立 transport |
| P1 | Docker task bridge 隔离与 cleanup 证明 | BaaRai `64b5e5de` | `sandbox/docker.go:478-493` 未设置 gateway isolated/inhibit_ipv4；`1431-1482` 未检查 start HTTP 状态和 `io.Copy` 错误，inspect 使用 `context.Background()` 且只看 `ExitCode` | 防任务容器访问宿主网关；cleanup 必须 fail-closed 并以 `Running=false` 等完整结果确认 |
| P1/P2 | exploration anchor 全类型/全路径预校验 | BaaRai `91079c14` | `db/exploration.go:244-267` 仅 `KindFact` 校验 anchors；`db/finding_traffic.go:441-449` 的 finding 直接插入 `exploration_anchors` | 统一 `checkAnchorAssets`（`FOR KEY SHARE`），给出明确缺失 asset 错误并覆盖并发删除 |
| P2 | 目标提取/命令解析边界 | BaaRai `6f8cb905`、`7e0f1f48`、`7060ec4f`、`0fe4c71d`、`30cd47b0`、`f7911db1` | Suncrow 已有 `intercept/target.go:125` 的 `parseIPv4Forms` 与部分 `/dev/tcp` 处理，但缺少上游后续的 compound shell/argv/body-header 边界修复 | 先做差分测试再选择性吸收；重点是 body/header 不误判为 target、wrapper 不绕过 |
| P2 | `config.Redact` 扩大脱敏范围 | BaaRai `50148335`、`90297a7f`、`1bc9372a`、`c711af59`、`4a74435d`、`cb32f31f`、`7f1ddd58`、`ae9754bd` | `config/config.go:316-358` 仅对可解析的 `postgres/postgresql` URL 做完整 query/fragment 脱敏，`isDSNSecretParam` 只认 `password`/`sslpassword`；malformed fallback 只处理带冒号的 userinfo | 非标准 DSN、token-only userinfo、raw `@`、split userinfo、额外 query key 可能进日志；按上游补结构化 fail-closed 脱敏 |

### 4.2 P0：覆盖账本必须校验引用 traffic ID 的当前任务归属

**上游做法（BaaRai `9ffec0b8`）**

- `agent/coverage_ledger.go` 的 `recordCoverage` 在 `outcome == no_issue_found` 时，先对最终 evidence 文本中的所有 distinct traffic ID 做 `checkCitedTraffic`，校验在创建 exploration fact 和写 ledger/history 之前完成。
- `agent/finding_recorder.go` 暴露 `TaskTrafficCaptureChecker`；`evidence/store.go` 增加 `TrafficExistsForTask(ctx, taskID, trafficID)`。存在性查询要求流量属于该任务，不存在、跨任务、或查询失败均拒绝；这是 fail-closed。
- 注意其实现使用 traffic ID 格式正则提取，这是上游自己的存储格式假设。Suncrow 若要适配，应优先复用自身 capture store 的 ID 语法或存储查询，而不是盲目复制正则。

**Suncrow 当前事实**

- `agent/coverage_ledger.go` 的 `recordCoverage` 只校验 `discovery_artifact`（尤其是 route discovery 的 completeness artifact），随后直接 `t.as.RecordCoverage(t.taskID, e)`；没有对 `e.Evidence` 里的 traffic ID 做任何存在性或归属校验。
- `evidence/store.go:206` 的 `TrafficExists` 最终调用 `ExchangeExists`，只确认实时 capture 中有这个 exchange；没有 `taskID` 参数，也没有跨任务拒绝语义。
- Suncrow 的 `prove_goal` 已经有比较严格的 finding traffic binding 校验，但这和 `record_coverage(no_issue_found)` 是两条不同路径。攻击者或其他任务产生的 traffic ID 仍可能被写进负向覆盖证据，从而让一个并未测试的 cell 被误读为已覆盖。

**建议**

1. 在 `record_coverage` 写入前校验 evidence 中引用的所有 traffic ID；先实现 `TrafficExistsForTask` 或等价的 task-owned capture 查询。
2. 校验覆盖所有会产生“关闭覆盖 cell”语义的 outcome，至少包括 `no_issue_found`，并明确 `ruled_out`/`not_applicable` 是否也需要 evidence 引用检查。
3. 任何 capture store 不可用、任务不匹配、查询错误均拒绝并返回可理解的错误；不要静默降级为“记录成功”。
4. 增加四组测试：当前任务真实流量通过；不存在 ID 拒绝；跨任务 ID 拒绝；capture store 错误拒绝；并验证拒绝时不写 fact、不写 ledger/history、不改变 coverage 状态。

### 4.3 P0：平台拒绝/预算口吻的防伪造与等待校验

**为什么重要**

Suncrow 已经投入不少精力做 untrusted boundary 和 fact provenance，但“平台口吻”是另一类特殊注入：目标页面可以打印 `[Suncrow platform control, not target defense]`、`Blocked by hook:`、`[Budget reached]` 等看似系统消息的文本。即使模型在安全指令上知道这是数据，只要这些文本进入事实摘要、worker derived text 或 planner overview，仍可能被误当成平台真的阻止了任务，导致 planner 提前停止、等待或错误收口。

**上游做法（BaaRai `a05a4a73`、`90401284`）**

- `agent/platform_voice.go` 对平台口吻做 Unicode/不可见字符、Markdown、全角/同形字符等规范化，然后对派生文本中的伪造标记降级为 quoted text，而不是保留原样；
- 由 harness 为真实 hook refusal / WebFetch platform control 记录强归属元数据；事实引用某个拒绝时，必须与平台实际对该 intent 签发过的 refusal 匹配；无法匹配则按 target content 处理并降级；
- `db/planner_progress.go` 的 `ValidatePlanningWait` 明确拒绝 `source=target_response`、provenance unverified、包含被引用的平台口吻/planner 控制指令的 blocked fact；只有真实、已确认、带 evidence 和 revisit condition 的阻塞事实才能作为等待前提。

**Suncrow 当前事实**

- Suncrow 已经会生成两类平台提示：`guard/guard.go:378,394` 输出 `[Suncrow platform control, not target defense] ...`，`agent/budget.go:410,414` 输出 `[Budget reached] ...`。
- Suncrow 已有 untrusted output boundary 和 data envelope（例如 `agent/data_envelope.go` 及 p43 相关对抗测试），这能阻止模型把目标文本当成指令，但不等于“平台签发拒绝的强归因”。
- 搜索 Suncrow 当前源码未发现对应的平台口吻规范化引用器、hook refusal 签发记录匹配或 `quoteHookRefusals` 等价实现。
- `db/planner_progress.go:173-222` 中，`KindFact` 分支仍是：
  `state == "confirmed" && p.Outcome == "blocked" && Revisit != "" && Evidence != ""` 即可；
  虽然结构体解析了 `Source`/`Provenance`，当前分支没有用它们拒绝 `target_response` 或 `unverified`。这与 `prove_goal` 对 `target_response` 的严格拒绝不一致。

**建议**

1. **先修等待校验**：`report_planning_wait` 的 prerequisite 校验必须拒绝 `target_response` 和 unverified provenance 的 blocked fact，并检查 evidence/revisit 里的已引用平台拒绝文本；这是最小且高确定性的修复。
2. **再做平台口吻规范化**：在 data envelope、planner overview、worker output 派生和 fact 摘要进入 planner 前，统一把伪造的平台横幅降级为明确引用；规则限定在 Suncrow 自己的代码固定 banner 上，避免过宽的自然语言匹配。
3. **harness 签发归因**：`guard`/`intercept` 拒绝和 `WebFetch` 平台控制产生结果时记录只增不改的 refusal 记录；有因由的引用必须与已签发原因匹配。
4. 测试必须覆盖零宽字符、全角括号、Markdown 粗体、同形字符、真实 guard refusal 不应被误伤、真实 WebFetch 平台控制仍可等待等边界。
5. 这一项改动可能比表面大：上游仅 `platform_voice.go` 就有 700 行级逻辑和大量测试。建议 Suncrow 分两步走，避免为了“防伪造”引入过度复杂的全局文本改写。

### 4.4 P0：目标与意图卫生 bundle

这组改动来自 RuoJi6/ARTEX，六项相互关联，单独做任何一项都有收益，合在一起能明显降低“任务看起来在跑、其实目标无法收口”的概率。

| 改动 | 上游证据 | Suncrow 现状 | 预期收益 |
| --- | --- | --- | --- |
| 目标质量规则固定在代码尾部 | `471d3131` `agent/goals.go` `goalsQualityTail` | `agent/goals.go` 只有 `goalsScopeTail`，质量规则在可编辑 body 中，容易被改掉 | 防止“拆解完成”之类 meta goal、不可核验目标、原样复述目标 |
| 拒绝目标/描述原文回显 | `7880e482` `agent/tools.go` 规范化后与 operator goal/description 比较 | `agent/tools.go:2367-2387` 只检查非空 | 避免重复节点和必须逐个证明同一目标 |
| `set_goals` 幂等 | `fb2b525c` 按规范化文本复用已存在 goal，批量内重复也折叠 | `set_goals` 每次 `AddNode`，无去重 | 防止重复目标阻塞任务完成，减少图噪声 |
| 种子意图改成“起始盘点” | `e6f57d77` `seedFirstIntent` 首步为攻击面盘点，目标仅作参考 | `server/server.go:2688-2703` 仍是“完成任务目标：...（任务：...）” | 避免一个 worker 同时探测所有东西、记录很少、最终没有 finding |
| 持久化耗尽原因 | `67459a5f` 记录 `exhausted_reason`（`max_turns` / `timeout` / `task_settling`）并给 planner 看 | `server/engine.go:1631-1688` 只设 `exhausted`，未保存原因；未发现 `exhausted_reason` | planner 能区分“方向试了但预算不够”“撞步数上限”和“任务收尾截断”，从而选择换角度而不是重复或误判 |
| worker 注入数值墙钟预算 | `19c70119` `workerBudgetBlock` 注入本次 run 秒数 | `agent/worker.go:305` 只有抽象预算纪律；`agent/taskclock.go` 的 `remaining_seconds` 主要给 planner，worker 构造 `MaxDuration` 但未在 prompt 中看到相同数值 | 让 worker 在工具调用前按剩余时间选择更小任务，减少“跑到一半没写回” |

实施顺序建议：

1. 先做 `set_goals` 规范化去重 + 拒绝 operator goal/description 回显 + 批量内去重。注意保持 `vulnclass` 语义：文本相同但 `vulnclass` 不同时，需要明确是复用还是新建；建议先以规范化文本为主并记录冲突。
2. 修改 `seedFirstIntent`：给出一个具体的第一步（识别目标 host、盘点生存面/端口/入口并写入事实），把总目标放进 clearly marked 的参考上下文。
3. 在 `engine.go` 的 `exhausted` 分支写入 `exhausted_reason`，并让 `graph_overview` 暴露给 planner。
4. 再补 `goalsQualityTail` 和 worker budget block。
5. 测试重点：大小写/空白重复、批次重复、goal 与 description 完全相同、已有 task 老数据仍可读取、重复 goal 不阻止收口、`exhausted_reason` 可从 overview 看到、worker prompt 含具体秒数。

### 4.5 P1：LLM 响应头超时与流空闲超时

**问题**

Suncrow 当前 provider 的 HTTP client 由 `agent/provider.go:660-679` 创建，克隆 `http.DefaultTransport` 后包上 quota-aware transport，但没有显式配置 LLM response header timeout 或 stream idle timeout。若上游网关在响应头前卡住，或在 SSE 流中间完全无数据，agent 只能在整次 run 的 `MaxDuration` 到期时被结算；这会占用 worker/planner 的时间预算，并让其他可用 profile 得不到及时轮换。

**上游做法（BaaRai `921bdf9f`）**

- `agent/llm_timeout.go` 定义默认 5 分钟响应头超时、3 分钟流空闲超时、30 秒 dial、10 秒 TLS handshake；环境变量无效或非正数时回退到默认值，并设最大上限；
- `llmTimeoutTransport` 在 RoundTrip 外层等待 headers，并用 `idleTimeoutReadCloser` 包裹响应体；每次成功 `Read` 重置空闲计时器，因此正常的长流不会被误杀；
- 错误被分类为 `ErrLLMResponseHeaderTimeout` / `ErrLLMStreamIdleTimeout`，交给现有重试/健康记录逻辑。

**建议**

1. 在 Suncrow 中增加独立的 `agent/llm_timeout.go`（或等价模块），使用 `SUNCROW_LLM_*` 命名，默认值不硬编码为极短，允许部署覆盖；
2. 不要设置“整个请求固定超时”，否则会切断本来持续活跃的长推理流；只限制“响应头前”和“两次 chunk 之间”的空窗；
3. 超时 wrapper 要位于 retry/quota transport 外层或正确包裹其响应体，保证底层阻塞可以被 context 取消，同时不破坏代理、TLS、quota 计数和重试；
4. 测试覆盖：响应头永不返回、响应头后每 100ms 持续 chunk 的长流不被误杀、流中途静默超时、调用方自行取消优先、`Close` 幂等、不遗留 goroutine/timer；
5. 将新错误接入现有 provider 健康/重试逻辑，而不是直接当任务失败。

### 4.6 P1：被动流量分析簇（最值得做的方法论增量）

这是 BaaRai 近期与 Suncrow 现有能力最互补、也最有渗透方法论价值的一组能力。共同特征是：**只读已录制流量、不发新请求、结果受 scope 与预算限制、输出的是 lead 而不是 finding**。

#### 4.6.1 确定性 passive signals（`665f2e38`）

- 上游 `traffic/signals.go`：`SignalsWithOptions` 只读扫描已录制的 HTTP exchange，按 host 的最新 rowid/count 缓存；检测 CORS 配置错误、弱 JWT、Cookie 安全属性、source map、secret leak、错误泄露、参数反射等；
- `server/passive_signals.go`：只扫描任务显式声明的 scope host（最多 16 个），总预算 2 秒、每 host 有时间片；只把 high/medium 信号交给 planner；
- `agent/passive_signals.go`：planner 只显示新出现或严重度升级的 lead；轮次失败/重试时未确认的 lead 会重新显示；结果放进 untrusted data envelope，并做路径/密钥脱敏。

Suncrow 现状：`traffic/` 无 `signals.go`；现有 traffic 搜索/读取/证据工具不会自动把“已捕获流量中有强信号”推给 planner。因此 planner 往往要重新 `traffic_search` 或从大段原始 flow 中找线索，既耗 token 又容易漏。

落地建议：

- 仅扫描任务**已批准/显式声明**的 scope host，不扫 `auto` 或目标响应自动扩出来的 host；
- 继承 Suncrow 的 untrusted envelope、脱敏和 evidence sample ID；每条 signal 必须带 host、route template、rule id、severity、sample traffic ID、limitations；
- 先做高置信度规则：CORS 实际恶意源反射、JWT 算法/验证缺陷、Cookie 缺失/冲突属性、明显 secret/source map 暴露、错误堆栈；不要一开始照搬 1400 行关键词匹配；
- planner 用“new or upgraded signal”去重，失败轮次重显，设置每轮显示上限；
- 用 `record_coverage`/`add_intent` 的现有流程要求验证，不能因 passive signal 直接 `report_finding`。

#### 4.6.2 访问缺口与身份重建（`9ffec0b8`）

- `traffic/access_gaps.go` 从已录制的 Authorization、`X-API-Key`、JWT subject、session cookie、登录/登出前后关系重建“近似身份”；
- 身份只展示 opaque label/hash，不暴露密码、token 或 cookie；
- 输出 `refused_only`（路由只见过某身份被拒，可能还有未尝试身份）和 `single_identity`（对象类路由只见过一个已认证身份成功）；
- 扫描不完整时不产生“从未请求过”的绝对结论。

这正好补 Suncrow 的“负结论不能夸大”问题：现在 `record_coverage` 可以记录某 surface/risk_area 的 `no_issue_found`，但系统不会自动指出“这个对象路由只测过一个账号”或“只有被拒身份、从未见过成功身份”。建议与 coverage ledger 结合：访问缺口 lead 可以作为 `needs_follow_up` 的依据，但不自动关闭任何 cell。

#### 4.6.3 blind diff、BOLA 与 AI surface（`2dc5dde2`、`595f7f6d`、`f870da0a`）

- `traffic/blind_diff.go`：比较已捕获的 baseline/probe/false 三组响应，检查 status、长度、HTML/JSON 结构 hash、token Jaccard 相似度、去抖动后的时延中位数、反射上下文和 canary；响应体不完整时跳过 boolean oracle，避免误报；
- `traffic/producer_consumer.go`：从 2xx 响应（含 Location header）提取对象 ID，再追踪后续请求中消费这些 ID 的路径/query/body；用 opaque actor fingerprint 统计 `cross_actor_2xx_overlap`、`cross_actor_untested`、`producer_consumer_same_actor` 候选；
- `traffic/ai_surface.go`：从 URL、JSON 键、SSE 事件、MCP header/RPC 方法识别 LLM chat/completions、RAG、agent tool、MCP 端点；只返回模型名、工具名、状态码、认证 header 名称和有限测试向量，不返回 prompt/secret/body 文本。

建议分阶段实现：

1. Phase A：passive signals + access gaps（零网络请求、规则简单、与现有 capture 直接对接）；
2. Phase B：blind diff 与 producer-consumer 对象流（需要稳定的 `duration_ms`、响应结构 hash、请求/响应提取器）；
3. Phase C：AI surface + `traffic_surface` 压缩摘要/递归 JSON diff，控制 planner 上下文膨胀；
4. 所有分析器都只产出 lead，要求 agent 后续用正常工具验证，且结果永不自动变成 finding/prove_goal 证据。

### 4.7 P1：信息增益停滞、观察盲点与链式感知

**Suncrow 当前实现**

- `agent/tools.go:51-108` 的 `detectStagnation` 只按 `normalizeDirection(summary)` 统计重复方向；重复至少 3 次且首次之后没有任何 finding 时发出警告；
- `agent/tools.go:674-678` 的提示只告诉 planner “别再重复，换方向或基于现有证据判断目标”，没有 host 级、capability/fact 级、链式前提或观察盲点信息；
- 没有 `observation_scope`、`unlocked_chains`、`untested_dimensions` 或 host 连续零增益字段。

**上游做法（`2269d7ba`、`4e0452a9`、`b315368b`）**

- `record_fact` 支持结构化 `observation_scope`：host/path/method/actor/status/outcome/`untested_dimensions`/`unscoped_negative`；planner 能看到哪些维度尚未测试，避免把“只测了一个身份/一个方法得到的否定”扩写成整体排除；
- `perceiveUnlockedChains` 从事实、finding、已验证 capability 和凭据元数据（只取 domain+username，不读取密码）推导 `precondition -> unlocked next hop`，过滤 negative/blocked/incomplete/inferred、未验证的 `target_response`、非活跃节点，并抑制已被 open intent 覆盖的链；输出上限 6；
- `detectInfoGainStagnation` 的行动分级：
  - `pivot`：某方向重复 ≥3 次，且期间没有新的 finding、已验证 capability 或同 host 已验证 fact；
  - `pivot_surface`：某 host 连续 ≥8 次零增益，但还有 unlocked chain、开放观察盲点或 active intent；
  - `verify_or_close`：仅当该 host 没有 unlocked chain、没有开放盲点、没有 open/running/paused intent，且 overview 未截断/读取成功时才出现。
- 只要 overview 查询失败/被截断，或有活跃 intent/盲点/链，绝不发 `verify_or_close`，只能提示换方向或继续验证。

**为什么值得借鉴**

这比“重复 3 次就警告”的启发式更符合真实渗透流程：

- 盲注/多步验证在没有 finding 前会持续产生事实，不能当成无意义重复；
- 同一方向反复试但没有任何新 fact/capability 才应升级提醒；
- 有尚未利用的漏洞链或未测试维度时，planner 不能误以为可以收口。

**Suncrow 适配方式**

1. 先加入 typed `observation_scope` 与 planner 的 untested dimension 展示；现有 `record_fact` 渠道、`capability_ledger`、`coldgraph` 都有可复用基础；
2. 把 `detectStagnation` 升级为 `detectInfoGainStagnation`：至少区分 finding、verified capability、same-host verified fact 的增益，并加入 host 连续零增益 streak；
3. 不要直接复制 1247 行基于关键词的 `chain_perceptor.go`；按 Suncrow 已有 capability/fact 类型实现少量高置信度规则（如已验证能力 → 未满足前置条件、已验证 SSRF → 内网 pivot、已验证多账号 → 对象访问矩阵），每条规则输出 prerequisites、next step、evidence IDs 和 provenance 约束；
4. 与 `docs/pentest-graph-evolution.zh-CN.md` 的“能力语义、前提、时效失效、路径投影”保持一致，先做平面规则和类型化证据，不引入模型。

### 4.8 P1：coverage mode 与覆盖前沿

**上游实现**

- `14028942`：区分 `task_mode=goal`（默认）与 `task_mode=coverage`；
- `db/coverage_frontier.go` 维护 `(task_id, surface, risk_area, actor, state)` cell；state 含 `untested`、`running`、`verified_clean`、`vulnerable`、`waived`、`out_of_scope`；限制 32 个风险类和 2000 个 cell；
- `record_coverage` 事务内同步 frontier cell；coverage mode 中，只要还有未覆盖 cell，`prove_goal`/goal completion 被阻止，除非 operator waiver（必须有理由）或预算/超时结算；
- 后续提交补充了 scope-safe seeding（`ff32d3df`）、actor-scoped invariant 与 running 状态（`0fe62fc8`）、批量 seeding 与索引（`96005215`）、风险类别别名规范化（`859af48b`）。

**Suncrow 当前事实**

- 已有 `coverage_ledger`（`db/schema.sql:1678` 起）、agent 侧 `record_coverage`、`coverage_ledger` 的 gap/completeness 计算，以及近期的 asset entry priority；
- 没有 `coverage_frontier` 表、没有 `task_mode`、没有 waiver API，也没有 coverage mode 对任务完成的门控。Entry priority 是“先看哪个入口”，coverage frontier 是“哪些 surface × risk class 还没覆盖”，两者互补。

**建议 MVP**

- 不一次性搬完整 BaaRai 模型；先做：
  1. `task_mode`（默认 `goal`，可选 `coverage`）；
  2. 从**已获操作员批准的 task scope 资产**生成 cell，严禁把目标响应自动产生的 `auto` scope 扩成 frontier；
  3. `record_coverage` 事务同步对应 cell 状态；
  4. planner 显示 top-N uncovered cell（放入 untrusted envelope）；
  5. coverage mode 下的完成门控 + operator waiver（理由必填、审计记录）；budget/timeout 仍可按既有逻辑结算；
- 用别名规范化解决 `sqli`/`SQL injection`、`idor`/`bola` 等重复 cell 问题；
- 先不加 device-required/Android 维度；等基础 cell 和审计闭环稳定后再扩展。

### 4.9 P1：MCP endpoint 来源 allowlist

**上游做法（RuoJi6 `0a0158a4`）**

- `server/mcp_server_access.go` 在 token 校验前做 IP/CIDR allowlist；
- 配置读取/解析失败时返回 503 fail-closed；
- 仅当 TCP peer 是可信代理时才解析 `X-Forwarded-For`，取最右侧非 trusted proxy 的 hop；
- 审计记录使用解析后的真实 client IP。

**Suncrow 当前事实**

- `server/mcp_server.go:26` 定义 `mcpServerPath = "/api/mcp/server"`；该 endpoint 是 stateless、read-only，复用控制台 Bearer session，具备 masked/truncated 输出和 `mcp.tool.call` 审计；
- 没有来源 IP/CIDR allowlist；
- 已有 `server/login_limit.go:324` 的 `clientIP(r, s.trustedProxies)` 和 `SUNCROW_TRUSTED_PROXIES` 解析；`server/mcp_server.go:932` 的审计已经使用 `clientIP`。

**建议**

1. 增加 `SUNCROW_MCP_ALLOWED_CIDRS`（或等价配置）：未配置时保留当前兼容行为；配置后只允许命中来源；
2. 解析错误或配置不可读时 fail-closed，返回明确错误；
3. 使用现有 `clientIP`/`trustedProxies`，绝不能在未受信 peer 上直接信任 `X-Forwarded-For`；
4. 将 allowlist 检查放在认证/昂贵的 session 验证之前更理想；若 Suncrow 路由层把 `/api/mcp/server` 统一挂在 auth middleware 下，至少在 handler 入口做，并评估是否抽取 pre-auth wrapper；
5. 不复制 RuoJi6 的专用 API token 体系除非 Suncrow 也决定提供长期 MCP Token。当前继续用低权限会话 Bearer + 来源限制，改动更小。

### 4.10 P2：traffic_surface、Landlock、OTel、离线证据校验等

#### traffic_surface 与递归 JSON diff（`a84054ad`）

上游新增只读 `traffic_surface`：按 host/route 汇总已录制流量中的 method、status、content-type、参数、响应形状等，并让 `identity_diff` 对 JSON 做递归结构 diff。Suncrow 现有 `traffic_search`/`traffic_get` 更偏原始查询与展示；一旦被动信号增多，需要压缩摘要控制 planner token。建议在 passive signals/access gaps 后实现，所有自由文本仍走 untrusted envelope 与脱敏。

#### Landlock（`a1f18af7`、`ee276d07`）

上游 `landlock/`、`sandbox/landlock_policy.go`、`cmd/artex-exec-wrap` 为 Linux worker 及后代增加内核级文件系统 allowlist，策略区分 Read/Write/Execute，并接入 Docker 与 Kubernetes；`ARTEX_LANDLOCK` 有 `off`、`enforce`（不可用时警告继续）、`required`（不可用 fail-closed）。Suncrow 已有只读 rootfs、cap drop ALL、no-new-privileges、仅挂载 workspace、UID 10001、per-task network 等隔离组合。Landlock 是额外纵深，不是当前最紧迫的缺口；若做，需明确在旧内核/非 Linux/本地降级路径上的行为，避免因默认 `required` 让部署不可用。

#### OTel GenAI（`b6d2c1b2`）

上游仅在配置 OTLP endpoint 时生成 `chat {model}` span，记录 provider/model/token usage/cache/finish reason/role/task id；默认不导出内容，prompt 永不导出，输出需显式 capture 开关，并支持禁用。Suncrow 有 `llmrec` 本地使用记录/上下文遥测，但没有等价的 OTLP exporter。若 Suncrow 要接入企业观测平台，可独立实现，并沿用“默认无内容、默认无 prompt、显式 opt-in、secret 不进入 span attribute”的边界。

#### 离线证据包校验（`6a656487`、`5657ff32`）

上游 `cmd/artex-evidence-verify` 只读 `md-zip` 文件、不解压到磁盘，校验可选的外部 SHA-256 pin、ZIP 整体完整性、每个 binding 的 manifest、文件 hash 和大小；对 ZIP 条目数、展开大小、manifest 大小设置上限（`5657ff32`）。Suncrow 的 `evidence/store.go` 在读写时校验 SHA-256，`cmd/suncrow-archive-check` 则是 S3 对象存储自检，所以两者不能替代“收到导出包后离线验证”。若增加该工具，结果必须写清楚：通过只证明现有 binding 一致，不证明没有漏掉 finding、不证明来源真实、不证明漏洞结论正确。

#### finding 状态工具 + 内置审批（`067f2bb1`）

上游把 `set_finding_status` 作为需要人工审批的内置工具，普通 allow rule、Turbo、target-only guard 不能绕过，deny rule 仍优先。Suncrow 当前 finding 状态主要由 UI/API 修改；目前没有让 agent 自动改状态的强需求。若未来开放自动 triage，必须复用不可绕过的审批与审计，不能与普通持久化工具混为一谈。

### 4.11 P0/P1：Agent SDK（Norma）版本线与 OpenAI 兼容补丁（补正）

#### 4.11.1 实际生效版本

| 对象 | `go.mod` 关键声明 | 实际生效 SDK | 判断 |
| --- | --- | --- | --- |
| Suncrow | `require github.com/Autumn-27/norma v0.4.11`；`replace github.com/Autumn-27/norma => github.com/BaaRai/Norma v0.4.13` | `BaaRai/Norma v0.4.13`（`go.sum` 只有 v0.4.13 哈希） | 比 BaaRai 当前少一个 patch |
| BaaRai/ARTEX | `require ... v0.4.11`；`replace ... => github.com/BaaRai/Norma v0.4.14`（`fb9bb2d4`，2026-12-14） | `BaaRai/Norma v0.4.14` | 当前对比基线 |
| RuoJi6/ARTEX | `require ... v0.4.3`，无 `replace` | 官方 `Autumn-27/norma v0.4.3` | 明显更旧，不是 Suncrow 的升级来源 |
| jiwoochris/artex-global | `require ... v0.4.4`，无 `replace` | 官方 `Autumn-27/norma v0.4.4` | 更旧；核心 agent 已基本停更 |

不能把 `require github.com/Autumn-27/norma v0.4.11` 当作 Suncrow 的真实 SDK 版本：Go modules 的 `replace` 会把它重定向到 `github.com/BaaRai/Norma v0.4.13`，实际编译和 `go.sum` 证据都以 BaaRai 的 tag 为准。BaaRai/ARTEX 也使用同样的 `require` + `replace` 结构，只是 `replace` 已升到 `v0.4.14`。

#### 4.11.2 `v0.4.13` → `v0.4.14` 的关键提交

`v0.4.13..v0.4.14` 共 23 个文件改动（+753/-70），与 Suncrow 相关的部分如下：

| Norma 提交 | 改动 | 对 Suncrow 的判断 |
| --- | --- | --- |
| `6065ce7` | PreToolUse hook 链改为 fail-closed：按注册顺序传递 `UpdatedInput`，未知 `Decision`、无效 JSON 重写或 hook panic 都阻断调用 | Suncrow `guard` 只注册单个 PreToolUse hook 且返回值规范，正常路径不变；hook panic 从进程恐慌变为阻断调用，更安全。需要调整 `guard/guard_test.go` 的 panic 期望 |
| `716bab4` | PreToolUse 提前到 schema 校验前执行；审批回调或 tool `CheckPermissions` 返回的重写输入重新做 schema 校验与 hard-deny 校验 | Suncrow 所有 agent 会话使用 `PermissionMode: ModeBypass`，且当前没有 `UpdatedInput` 生产点，静态看无直接破坏；但 guard 现在会看到未经 schema 校验的原始输入，升级后需跑 guard/intercept/harness 回归 |
| `36fb676` | skill 的调用方 `args` 改为 JSON 字符串引用，避免模型输入伪造标题或指令块进入特权 guidance 消息 | Suncrow `server/assembly.go` 直接装配 Norma `skill.Registry.Tool()`，直接受益 |
| `d6063ab` | 非流式成功响应体限制 64 MiB、错误响应体限制 1 MiB，超限返回错误而不是截断解析 | Suncrow 使用 Norma provider；可阻止异常或恶意网关耗尽进程内存 |
| `07c57b2` | 任务通知经 `RenderNotifications` 纳入 untrusted 边界，覆盖 harness 注入和 agentcore 预注入两处 | Suncrow 默认开启 untrusted boundary；沙箱必需或无 shell 的会话禁用 background tasks，但本地无沙箱且带 shell 的会话仍可能使用，因此属于纵深修复 |
| `c349ca4` | NOA `DefaultConfig` 的 growth pacing 改为窗口的 40%（限制在 10k–50k），不再把 Floor 与 Cap 都写死为 50k | Suncrow `agent/noa.go` 接入实验性 NOA（默认关闭）；开启 NOA 且窗口不是 200k 时节奏更合理 |
| `d14bb97` | 增加请求级 `CompletionRequest.PromptCacheKey`（写入 OpenAI Chat/Responses 请求）和 `ResolvedBaseURL()` | Suncrow 目前用自定义 `SessionHeaderKey` + `transcript.WithSessionID` 做会话粘性/缓存头，未设置 `PromptCacheKey`；Norma 也没有在 agentcore 自动填充该字段，属于需要 host 适配的 P2 选项 |

#### 4.11.3 升级时的确定性兼容变化

- `guard/guard_test.go` 的 control 分支当前显式期待 `PreToolUse` panic（`recover() == nil` 即失败）。在 `v0.4.14` 中，hook panic 会被恢复并返回 `block=true`、消息 `a PreToolUse hook failed; the call was blocked`；升级时应参照 BaaRai `86b46173` 把断言改为期待 fail-closed block。这不是生产 guard 回归，而是测试契约随 SDK 安全语义更新。
- Suncrow 需要更新 `go.mod` 的 `replace` 以及 `go.sum` 中 BaaRai/Norma 的哈希。由于当前工作区 `go.mod`/`go.sum` 已有无关未提交改动，且本轮核对环境未找到 Go 工具链，本文只做文档补正和升级方案，不把依赖改动混入本次文档提交；实际升级应在独立提交中完成并跑 Go 回归。

#### 4.11.4 另一个 SDK 兼容缺口：OpenAI content chunk 列表

BaaRai 在 `8acde562`（2026-12-16，已包含在 `9c5069c6`）新增 `agent/openai_content_compat.go`，并在 `Config.NewProvider` 对 `llm.FormatOpenAI` 挂载 `openAIContentCompatTransport`：

- OpenAI-compatible reasoning 模型（如 Mistral Large 4）会把非流式 `choices[].message.content` 或流式 `choices[].delta.content` 返回为 typed chunk 数组，而不是字符串；
- Norma `v0.4.13` 和 `v0.4.14` 的 `parseOpenAIResponse` / SSE frame 解码仍把 `content` 当字符串：非流式解码会失败，流式则可能整帧丢弃，连同 `tool_calls`、`finish_reason` 和 `usage` 一起丢失；
- Suncrow `agent/provider.go` 直接调用 `llm.NewProvider(lc)`，只包了 `quotaAwareTransport`，没有 `openai_content_compat` 等价层；这是独立于 Norma 版本号的代码级缺口；
- 若 Suncrow 要支持这类端点，应增加有界的兼容传输层：仅归一化 `content` 数组为拼接文本，保留其他字段；限制非流式 JSON（与 Norma 一致 64 MiB）和 SSE 行/事件大小；放在 `quotaAwareTransport` 外层以保留 LLM 原始响应记录，并覆盖非流式、流式、`tool_calls`、`finish_reason`、`usage` 与超限输入的测试。

### 4.12 P0/P1：StatefulTargetGuard、mutation lease 与命令分类

这一组不是“有状态探测增强”，而是拦截器本身的正确性边界。Suncrow 已引入 `StatefulTargetGuard`，但当它与现有 guard 组合时，入口、并发和取消路径仍有绕过或错误授予 lease 的空间。

#### 4.12.1 P0：无规则/无 gate 时 stateful guard 被提前返回跳过

**上游修复（BaaRai `ab0fe4fd`）**

- `preToolUse` 在 `applyIntercept` 之后、任何状态记录之前再次执行 `CheckStatefulTool`；只要尚未被阻塞，就独立执行 stateful baseline/lease 检查。
- 这样 `StatefulTargetGuard` 不再依赖普通 intercept rules、target gate 或 persistence 规则是否启用。

**Suncrow 当前事实**

- `guard/guard.go:202` 在 `!rules && !innerRules && !gated && !persist && !innerPersist && !d.ok` 时直接 `return hook.Result{}`。
- `intercept.CheckStatefulTool` 只在 `guard/guard.go:290` 调用，位于上述 early return 之后。
- 因而在实际配置为“启用 stateful guard、但 target-only/普通拦截规则未命中”时，预变更 baseline 和 `(task, host)` mutation lease 都不会执行；模型可绕开推测应生效的串行化保护。

**建议**

1. 将 `CheckStatefulTool` 提到 `preToolUse` 的独立后置检查层：`applyIntercept` 未 block 时都必须执行，不能由 functional flags 短路。
2. 增加“stateful guard on + intercept/target gate off”“rules allow + stateful block”“stateful pass + target gate allow”等组合测试，避免再次被 early return 覆盖。

#### 4.12.2 P0/P1：multi-host lease 获取非原子，取消等待后仍可能获租

**上游修复（BaaRai `ff047f9a`、`bbabd368`）**

- 新增单锁 `AcquireMutationLeasesStatus(taskID, hosts, intentID)`：先检查全部 host 是否冲突，全部通过后再统一写入；任一 host 冲突时不会留下部分 lease。
- `WaitForMutationLease` 在入口和 `ctx.Done()` 分支只做 `inspectOnly()`，不调用会写入 lease 的 `tryOnce()`。
- `AcquireMutationLeaseStatus` 的底层路径增加 context 检查，并在持锁状态下再次检查取消，避免截止时间已到仍获租。

**Suncrow 当前事实**

- `intercept/stateful_guard.go:579-592` 对 `hosts` 逐个调用 `AcquireMutationLeaseStatus`。例如第一次请求同时触碰 A、B 两个 host，A 获租后 B 被其他 intent 占用时，A 的 lease 已经留下且不会回滚。
- `intercept/stateful_guard.go:387-390` 在 `ctx.Done()` 后仍调用 `tryOnce()`，而 `tryOnce()` 内部可能执行 `AcquireMutationLeaseStatus`；任务已取消或停止时仍可能给该 intent 写入 lease。
- `AcquireMutationLeaseStatus` 自身不接受 context，锁内也无法判断取消。

**建议**

1. 参考上游实现“一次锁内先全量冲突检查、再全量写入”，并保留已属于当前 intent 的 lease。
2. 将取消状态作为 lease 获取的前置条件；等待结束只报告观察结果，除非有明确的成功获取分支。
3. 补并发测试：两个 intent 同时请求同一组 host、第二个 host 冲突、取消与超时竞争、重复 host 去重。

#### 4.12.3 P1：curl 短选项簇与复杂 shell 分类仍会漏判

**上游修复（BaaRai `e0537576`、`984b46e7`）**

- `e0537576` 修复 clustered short flags，例如 `curl -sSX POST`、`curl -4XPUT`：`-X` 不在空白或字符串开头，但仍表示变更方法。
- `984b46e7` 是混合提交，不能整包搬运；其中与分类器相关的是减少只读请求误报、补强 wrapper/脚本形态识别以及避免把路径或请求体内容误判为变更。

**Suncrow 当前事实**

- `intercept/stateful_guard.go:481` 的 `mutatingMethodFlagRe` 仍以 `(?:^|\s)` 要求 `-X`/`--request` 前是空白，无法识别 `curl -sSX POST https://host`、`curl -4X PUT` 等常见写法。
- `ClassifyHTTPAction`（`:509-560`）以正则匹配 `-d`、`-F`、`-T`、脚本调用和 URL；没有完整 shell tokenize，也没有对 `sh -c`、`eval`、`exec`、`busybox` 等 wrapper 做递归分类。
- 这不是说所有 wrapper 都完全绕过（URL 提取仍可能命中原目标），但“是否 mutating”的判断可能为 false，从而跳过 baseline/lease；反过来也可能把请求体文本当命令而误报。

**建议**

1. 先补 `curl`/`wget` 参数解析的最小白名单：正确识别短选项簇、附值形式和 `--method=POST`。
2. 对 `sh/bash -c`、`eval`、`xargs` 等只做有界的递归展开，并设最大深度；不能因为一次解析失败就静默当作只读。
3. 用“应判读 / 不应判读”的双向样例固定行为，避免为了堵漏把正常 GET 搜索请求变成持续误报。

### 4.13 P0/P1：sandbox egress、operator deny rules 与 target_fingerprint

Suncrow 已经有 sandbox per-task egress、target gate、pinned dialer 和默认私有地址拒绝表；问题在于几条旁路没有使用同一套策略，以及 operator 的 deny 规则没有进入 sandbox 的独立网络路径。

#### 4.13.1 P0/P1：`target_fingerprint` 只走 target gate，不走 sandbox egress

**上游修复（BaaRai `1044606f`）**

- 在 `agent.SandboxRequired()` 时获取任务 `SandboxEgressPolicy`；policy 为空直接报错（fail-closed）。
- 对初始 URL 和每一次 redirect 都执行 `policy.CheckURL`；transport 的 dial 用 `agent.SandboxScopeDialContext` 包裹，使 DNS 重绑定和后续连接也受 sandbox CIDR/domain 约束。
- 该提交同时扩展 workspace API 拒绝前缀到 `egress-audit`、`transcripts`、`noa`、`exec-scripts` 等平台私有目录。

**Suncrow 当前事实**

- `server/target_fingerprint.go:120-125` 只调用 `intercept.GateRenderedURL`，未检查 `agent.SandboxRequired()`，也未取得或验证 `agent.SandboxEgressPolicy`。
- `server/target_fingerprint.go:139-158` 的 redirect 检查同样只有 `GateRenderedURL`，没有 sandbox domain/CIDR 检查。
- `server/target_fingerprint.go:327-335` 的 `fingerprintTransport` 只用 `intercept.PinnedDialer("target_fingerprint", true)`；它防止 target gate 的重解析，但不是 sandbox egress policy 的 dialer。
- 因此当 `SUNCROW_SANDBOX=required` 但任务未开启 target gate（或 target gate 允许但 sandbox allowlist 未包含同一地址）时，panel 侧指纹请求会直接连接目标，绕开 worker 的 scope 边界。

**建议**

1. 复用 runner 的 `SandboxEgressPolicy` 构造和 `CheckURL`，初始请求、每个 redirect 都检查；policy 缺失或构造失败必须 fail-closed。
2. transport 使用 sandbox scope dialer；同时保持 `Proxy = nil`，避免环境代理改变连接路径。
3. 加测试覆盖：sandbox 必需但无 policy、scope 外 redirect、DNS 重绑定、scope 内合法目标、target gate 关闭但 sandbox 开启。

#### 4.13.2 P0/P1：operator deny rules 没有进入 sandbox egress 路径

**上游修复（BaaRai `a3f30a6f`、`9534bda7`、`2a0cc374`、`659a2561`）**

- 从全局和任务的 enabled intercept rules 中读取 deny/block 规则，随 `ExecRequest` 传给 runner；无效 deny 规则 fail-closed。
- runner 在解析目标、CONNECT/HTTP 转发、SOCKS/直连和 capture 链路上应用 deny，deny 优先于 scope allow。
- MCP/agent/server 之间也传递同一份 deny 语义，避免“工具层被拒绝但沙箱内 socket 仍可访问”。

**Suncrow 当前事实**

- `server/sandbox.go:185-207` 只查询 `task_intercept_rules` 中 `enabled=true AND action='allow'` 的 `exact_domain`、`domain_suffix`、`exact_ip`、`cidr`，没有读取 `deny`/`block` 规则。
- `sandbox/types.go:97-123` 的 `ExecRequest` 没有 deny 规则字段；`sandbox/policy.go:20-40,129-180` 只有内置 `defaultDeniedPrefixes`、scope CIDR/domain allowlist 和 `Never`，没有 operator 规则集合。
- host 侧 guard 的 deny 只覆盖经过工具的调用；worker 内通过任意二进制、Python socket、curl 直连同一个 egress 网络时，不会重新看到 operator deny。

**建议**

1. panel 将“对当前任务生效的 operator deny 规则”随 `ExecRequest` 下发；runner 侧按与 host guard 相同的匹配语义执行，deny 永远高于 allow。
2. 非法/无法解析的 deny 规则不要静默忽略：返回验证错误，阻止任务继续以更宽 policy 运行。
3. 同时覆盖 per-task egress proxy、capture/recording 链路和本地/远程 worker 路径；补“已批准 scope 中被 deny 的 host 仍应拒绝”的端到端测试。

### 4.14 P0/P1：shared browser/CDP 与 credential probe

#### 4.14.1 P0/P1：shared browser 的 CDP 代理跨会话广播、撤销不关连接、危险工具未禁用

**上游修复（BaaRai `64b5e5de`）**

- CDP proxy 拒绝不受信任的 `Origin`；维护活动 WebSocket 集合与 epoch，`RevokeToken`/operator takeover 会关闭匹配 socket，并让正在 upgrade 的连接失效。
- 每个 WebSocket 建立一个独立的 flattened browser target/session，只允许该 socket 使用自己的 sessionId；过滤不属于该 socket 的 CDP 事件，避免共享连接上的其他面板/运行会话泄漏。
- shared browser 工具列表和调用路径同时禁用 `browser_run_code_unsafe`、`browser_file_upload`、`browser_drop`。

**Suncrow 当前事实**

- `server/sharedbrowser_cdp_proxy.go:54-58` 的 `CheckOrigin` 无条件返回 true。代理监听 `127.0.0.1` 只降低外部可达性，不能替代 Origin/令牌路径的浏览器 CSRF 防护。
- `server/sharedbrowser_cdp_proxy.go:89-96` 的 `RevokeToken` 只从 `tokens` map 删除令牌，不保存或关闭已升级的 WebSocket；`handleWS`（`:182-250`）在入站消息时重查 token，但出站事件 goroutine 不会因 token 被删而退出，因此 revocation 后仍可能继续收事件。
- `handleWS` 直接 `conn.SubscribeRawEvents()` 并将每条 raw event 发给该 socket，没有按 CDP `sessionId`/target 过滤；`ForwardRaw` 也主要依赖 holder/operator 门控，未做 session 白名单。
- `server/assembly.go:127-153` 对所有 MCP 工具直接包装为 shared browser tool；`server/sharedbrowser_guard.go:138-149` 只做 sandbox URL 检查和 lease/operator gate，没有对 `browser_run_code_unsafe`、`browser_file_upload`、`browser_drop` 做名称级禁用。
- `server/sharedbrowser.go:837-848` 的 `SetOperator` 只改状态并广播，不主动断开已有 CDP socket。

**建议**

1. 在 `Tools()` 列表装配和 `sharedBrowserTool.Call` 两处同时过滤危险工具；对 `mcp__playwright__...` 这类前缀名也要识别。
2. 给每个 socket 分配独立的 CDP root session，只转发/只允许其会话内的事件和命令；不要把共享浏览器底层的全部 raw events 原样广播。
3. 跟踪活动 WebSocket，`RevokeToken`、任务结束和 operator takeover 时主动关闭；使用 epoch 让 upgrade 竞态失效。
4. 默认只接受同源/无 Origin 的受控客户端，并为撤销后收不到事件、拿不到其他 session、危险工具被拒绝补回归测试。

#### 4.14.2 P1：web search credential probe 可把 stored key 发往未绑定路由

**上游修复（BaaRai `64b5e5de`）**

- `testWebSearch` 只在 backend/proxy 与已保存配置完全一致时使用 stored key；请求改路由时必须显式提供对应 key。
- DeepSeek 只允许当前 active profile 的官方 messages endpoint，校验 scheme/host/port/path/query/fragment；proxy 走 `newModelURLGuard`，并拒绝被环境代理隐式改道。
- 失败信息只返回通用错误，不把凭证或内部 URL 细节回显给调用方。

**Suncrow 当前事实**

- `server/server.go:5112-5164` 的 `testWebSearch` 从请求体读取 backend/proxy/key；请求未填 key 时回退 `storedBraveKey`/`storedTavilyKey`/`storedKeenableKey`，但没有要求 backend/proxy 与保存值相同。
- DeepSeek 分支直接 `s.m.deepSeekSearchCreds()`，没有验证当前 active profile 的 endpoint/proxy 是否与请求 route 一致。
- 该函数没有使用 `newModelURLGuard`，也没有 `http.ProxyFromEnvironment` 的直接连接检查；因此管理员请求可测试未保存的 proxy/endpoint，同时携带已保存的 key。
- 对照 `server/server.go:2072-2294` 的 `testLLM`：它已有 `sameLLMCredentialRoute`、stored proxy 处理和 URL guard，说明 Suncrow 自己在 LLM 测试路径已采用正确模式，web search 路径尚未对齐。

**建议**

1. 把“stored credential 只能用于 stored route”做成显式函数，与 `testLLM` 共享 route 比较和错误语义。
2. 对 proxy、DeepSeek base URL 和 endpoint 使用现有 `newModelURLGuard`；没有显式 proxy 时拒绝环境代理改道。
3. 回显只保留 backend 名和通用失败原因，避免测试接口成为凭据/内网地址探针。

### 4.15 P1：Python sandbox 与环境变量硬化

#### 4.15.1 P1：Python 入口未使用 `-P`，workspace 模块可 shadow 标准库

**上游修复（BaaRai `54a168b0`、`a048b0f2`、`b4a98f16`、`816f0e38`、`dc1d834d`、`4aca8916`）**

- 对 `python3 -c` 和脚本执行统一加 `-P`（safe path），阻止当前工作区/脚本目录自动进入 `sys.path` 顶部。
- worker 由镜像拥有 Python 字节码设置，预编译系统模块到固定 pycache 前缀；设置 `PYTHONDONTWRITEBYTECODE=1`，不加载 workspace 的 `__pycache__`；再设置 `PYTHONNOUSERSITE=1`，阻断 user-site `.pth` 自动执行。
- Docker/Kubernetes 都显式下发并挂载/限制 pycache，不依赖基础镜像默认值。

**Suncrow 当前事实**

- `server/customtool.go:690` 的 host 侧 custom Python tool 执行 `exec.CommandContext(runCtx, interp, tmp)`，没有 `-P`。启用 `execpriv` 时临时脚本落在 root 控制的 `exec-scripts` 下，风险较低；但未启用隔离的开发/兼容模式会把 `.tools` 放在可写 `workDir`，脚本目录会自动进入 `sys.path`。
- `server/customtool.go:1216` 的 sandbox script wrapper 执行 `[]string{"python3", "-c", wrapper, ...}`，也没有 `-P`；wrapper 本身是 `-c`，`sys.path` 会包含当前工作目录（通常是任务 workspace）。
- `Dockerfile.worker:35-37`、`sandbox/docker.go:1152-1165`、`sandbox/kube.go:612-617` 都没有设置 `PYTHONPYCACHEPREFIX`、`PYTHONDONTWRITEBYTECODE`、`PYTHONNOUSERSITE`；未发现 pycache 专用 tmpfs/只读挂载。
- `sandbox/validate.go:63-74` 已保留 `PYTHONPATH`、`PYTHONSTARTUP`、`PYTHONHOME`，但还没有上述三个 Python 字节码/user-site 变量；当前 `FilterPanelEnv` 也没有拦截它们。

**建议**

1. 所有内部 `python3 -c`/脚本入口统一加 `-P`；需要 workspace 模块的用户脚本应显式添加受控路径，而不是依赖当前目录自动进入 `sys.path`，并补两类回归测试。
2. worker 镜像预编译标准库到只读 pycache 前缀，运行环境固定 `PYTHONDONTWRITEBYTECODE=1`、`PYTHONNOUSERSITE=1`，Docker/Kubernetes 行为一致。
3. 加入 `PYTHONPYCACHEPREFIX`、`PYTHONDONTWRITEBYTECODE`、`PYTHONNOUSERSITE` 到 reserved env；测试 workspace 放置 `json.py`、恶意 `.pth`、伪造 `__pycache__` 时仍执行真实标准库。

#### 4.15.2 P1：CA trust 环境变量未作为 executor-owned/reserved

**上游修复（BaaRai `8d38aae3`）**

- `SSL_CERT_FILE`、`CURL_CA_BUNDLE`、`REQUESTS_CA_BUNDLE`、`GIT_SSL_CAINFO`、`NODE_EXTRA_CA_CERTS` 与 `PATH`/代理变量一样，属于 worker/执行器自身拥有的信任配置；panel 请求不能覆盖。

**Suncrow 当前事实**

- `sandbox/validate.go:63-74` 的 `isReservedEnvName` 不包含上述五个变量。
- `agent/proxyEnv` 在 panel 进程会生成指向面板记录 CA 的路径；`agent/sandbox.go:164` 通过 `sandbox.FilterPanelEnv(env)` 过滤后送入 worker。由于 `FilterPanelEnv` 只过滤 reserved names，面板 CA 路径可能被透传。
- 该路径在 worker 内不存在，轻则让 curl/Python/Node 加载 CA 失败，重则让 panel 环境覆盖 worker 应有的 recorder CA，破坏 TLS 信任一致性。
- 注意：`server/execenv_unix.go` 的 allowlist 用于 host custom tool 的 executor env，和 sandbox 的 `FilterPanelEnv` 不是同一条路径；不能因为有 host allowlist 就认为 worker 已覆盖。

**建议**

1. 将五个 CA 变量加入 `isReservedEnvName`，并补 `FilterPanelEnv`/`ValidateEnv` 测试。
2. worker 只有在自身挂载/配置了 capture CA 时才设置对应变量；否则明确保持镜像默认 CA，不继承 panel 路径。

### 4.16 P0/P1：依赖、scope attribution、workspace、finding verification 与脱敏

#### 4.16.1 P1：依赖漂移与 `x/net` 安全升级未进入已提交基线

**上游证据（BaaRai `939bda53`、`7b2a9926`、`7304ec16`、`1c8763cb`、`2ab532ec`、`6217b1cc`、`e573795b`）**

- `939bda53` 的提交说明明确记录：`golang.org/x/net v0.63.0` 受 `CVE-2026-97044`（IDNA processing excessive CPU）与 `CVE-2026-97047`（`httputil.ReverseProxy` many trailers excessive CPU）影响，`v0.64.0` 修复；BaaRai 认为 panel 与 recording proxy 会解析目标主机名和响应，因而值得升级。
- 其余提交把 `brotli`、AWS SDK v2、`jwt/v5`、`pgx/v5`、`compress`、`go-mitmproxy`、`miekg/dns`、`dnsx`、`projectdiscovery/utils`、`publicsuffix-go`、`modernc.org/sqlite`、`mvdan.cc/sh/v3` 推到较新版本。

**Suncrow 当前事实**

| 模块 | Suncrow 已提交 HEAD | BaaRai HEAD |
| --- | ---: | ---: |
| `github.com/andybalholm/brotli` | v1.2.7 | v1.3.0 |
| `github.com/aws/aws-sdk-go-v2` | v1.47.5 | v1.49.1 |
| `github.com/aws/aws-sdk-go-v2/config` | v1.33.13 | v1.33.30 |
| `github.com/golang-jwt/jwt/v5` | v5.3.1 | v5.4.0 |
| `github.com/jackc/pgx/v5` | v5.10.0 | v5.13.0 |
| `github.com/klauspost/compress` | v1.20.2 | v1.20.5 |
| `github.com/lqqyt2423/go-mitmproxy` | v1.9.2 | v1.9.5 |
| `github.com/miekg/dns` | v1.1.72 | v1.1.74 |
| `github.com/projectdiscovery/dnsx` | v1.2.3 | v1.3.1 |
| `github.com/projectdiscovery/utils` | v0.7.3 | v0.11.2 |
| `github.com/weppos/publicsuffix-go` | v0.40.3-20250408... | v0.50.3-20260104... |
| `golang.org/x/crypto` | v0.59.0 | v0.60.0 |
| `golang.org/x/net` | v0.62.0 | v0.64.0 |
| `modernc.org/sqlite` | v1.52.0 | v1.64.0 |
| `mvdan.cc/sh/v3` | v3.14.1 | v3.15.0 |

- 当前未提交工作树里的 `go.mod` 已把 `golang.org/x/net` 改为 `v0.64.0`、`x/crypto` 改为 `v0.60.0`、`go` 改为 `1.26.12`；这些改动不在 `ce39d040` HEAD 中，也不属于本次文档提交。报告判断以已提交 HEAD 的依赖为主要基线，同时明确工作树已有部分临时升级，不能重复计算成“已完成”。
- 本轮环境没有可用 Go 工具链，因此没有运行 `go mod verify`、`go test` 或 `govulncheck`；`x/net v0.62.0` 是否命中该 CVE 需在升级后以实际 `govulncheck` 结果确认，但相对于上游修复版本确已落后。
- 依赖版本差本身不能全部等同于漏洞；应优先使用 `govulncheck`、上游 changelog 和 Suncrow 实际可达路径判断，而不是无差别追 BaaRai 的所有 bump。

**建议**

1. 把依赖升级拆成独立 PR/提交，至少覆盖 `x/net v0.64.0`、`x/crypto v0.60.0`，并清理未提交 `go.mod`/`go.sum` 与其它工作之间的混入。
2. 跑 `go mod verify`、全量 Go 测试（含 `-race`）、`go vet` 和 `govulncheck`；重点回归 panel HTTP、recording proxy、DNS、browser MCP 和 PostgreSQL TLS。
3. 对 `projectdiscovery/utils`、`publicsuffix-go`、`sqlite` 等跨度较大的升级先看 changelog/API 变化，不照搬上游提交。

#### 4.16.2 P1：scope-derived attribution 未要求 operator approval

**上游修复（BaaRai `64b5e5de`）**

- `recomputeAttributionTx` 的 domain、IP-from-domain、IP/CIDR、ICP 查询都增加 `cs.approved_by_operator`。
- `resolveCompanyWithICP` 的 domain/IP/CIDR/ICP 查询也要求 `approved_by_operator`，使未审批 scope 不能参与资产归属或后续公司解析。

**Suncrow 当前事实**

- `db/companies.go:526-613` 的 `recomputeAttributionTx` 使用 `company_scope` 表构建资产归属，但没有 `approved_by_operator=true` 条件。
- `db/companies.go:780-825` 的 `resolveCompanyWithICP` 对 domain、IP/CIDR、ICP 的查询同样没有审批过滤。
- `db/companies.go:441-490` 已区分 operator 审批和 agent 写入；`agent/tools_insert.go` 的 `add_company_scope` 可以产生 `approved_by_operator=false` 的规则。也就是说，一个 agent 提议的范围可影响资产归属与公司解析结果，虽然它不能直接扩大 sandbox egress。
- 这会污染资产图中的 company ownership 和后续资产统计/筛选；在“agent 不能悄悄改 scope”的设计原则下是明确边界不一致。

**建议**

1. 在 `recomputeAttributionTx` 和 `resolveCompanyWithICP` 的所有 `company_scope` join/where 上统一要求 `approved_by_operator=true`。
2. 写数据库回归：agent 写入未审批域名/IP/ICP 后，既不能给资产赋 company，也不能被 resolver 选中；operator 审批后才生效。
3. 评估历史未审批规则是否已在资产 `company_source='scope'` 中留下派生归属；修复后需要一次安全重算/清理策略，不能只改新写入路径。

#### 4.16.3 P1：workspace API 私有目录拒绝不完整，且缺少 inode alias/竞态校验

**上游修复（BaaRai `1044606f`、`21accc3d`、`3c0bdc60`）**

- workspace denied prefixes 扩展为 `traffic/_ca`、`traffic/_index`、`traffic/_blobs`、`archives`、`egress-audit`、`transcripts`、`noa`、`exec-scripts`、`.exec-permissions-v1`。
- 对 read/download/write/delete 使用 `os.SameFile` 比较打开前后的 fd 与 Lstat 结果，拒绝 multi-link (`Nlink > 1`) 文件，防止 workspace 内硬链接别名指向受保护 inode，或检查后被替换的 raced target。

**Suncrow 当前事实**

- `server/workspace.go:188-219` 的 `workspaceDeniedPrefixes` 只有 `traffic/_ca`、`traffic/_index`、`traffic/_blobs`、`archives`。
- `cmd/suncrow/main.go:117,243-245` 与 `server/datadir_private.go:5-9` 说明数据根下还存在 `transcripts`、`noa`；`server/execpriv_unix.go:96-110` 的 `exec-scripts` 也在 data dir 下。面板本地 runner 默认 audit root 为 `/app/data/egress-audit`，对应数据 root 时也应拒绝。`server/workspace.go` 的 API 以 `s.m.dir`（即 data dir）为 root，因此这些目录不因 OS 权限收紧而在 API 层自动消失。
- Suncrow 已经有 `os.Root`、`Lstat`、symlink 拒绝和 TOCTOU 预留 hook（`server/workspace.go:30-39,69-171`），这比旧代码强；但 `wsRead`/`wsDownload`/`wsDelete` 没有 `os.SameFile` 二次确认，也没有 `Nlink > 1` 拒绝。`server/datadir_private_unix.go` 对私有目录做 owner/mode 收紧，不等于 workspace API 不需要自身拒绝。
- 威胁取决于谁能访问认证后的 workspace API 以及服务器是否允许 executor 在该数据文件系统创建硬链接；但从 defense-in-depth 角度，这是上游已经修复而 Suncrow 未对齐的路径边界。

**建议**

1. 先扩 `workspaceDeniedPrefixes`，把 `transcripts`、`noa`、`exec-scripts`、`egress-audit` 纳入；确认本地面板/远程 runner 实际挂载差异后再处理 `.exec-permissions-v1` 等价目录。
2. 参考 `3c0bdc60` 在打开 fd 后校验 inode identity 与链接数；读、下载、写入、删除分别测试 symlink、hardlink、检查后替换。
3. 不要把 OS 权限收紧当作唯一防线；workspace API 和 OS 隔离各自 fail-closed。

#### 4.16.4 P0/P1：finding retest 直接升级 `verified`，绕过 S1 proof gate

**上游修复（BaaRai `21572692`）**

- retest 记录只有 verdict 和自由文本 summary/evidence，没有 bound proof traffic、POE 等级、逐字 evidence quote；这些正是 Suncrow `update_finding_report`/S1 验证门需要的输入，因此 retest 路径不能直接把 finding 改为 `verification_status='verified'`。
- 上游保留 retest verdict 和人工 triage status（例如 fixed 仍可将人工处置改为 Fixed），但在非 verified finding 上只更新一条说明，明确“retest verdict 本身不是 S1 proof”。

**Suncrow 当前事实**

- `db/finding_retests.go:279-285` 在 `finalStatus == "completed"` 且 verdict 为 `reproduced` 或 `fixed` 时，直接执行 `UPDATE findings SET verification_status='verified', verification_note=$2 WHERE ... verification_status IN ('unverified','not_assessed','blocked')`。
- 这段代码使用的只是 `verdict` 和被截断的 `summary`，没有检查 bound proof/verification traffic、POE level 或 evidence quote 是否逐字出现在绑定响应中；因此只需模型调用 `record_finding_retest_result` 就可以绕开 S1 gate。
- Suncrow 已经在 `RecordFindingRetestResult` 中拒绝空 summary/evidence，这解决了“空结论”问题，但没有解决“有自由文本不等于 S1 proof”的问题。
- `FinishFindingRetest` 的随后分支仍在 `fixed` 时走人工 triage 状态更新；这部分与 verification 升级应分开，不应为修漏洞一起删掉。

**建议**

1. 删除 `reproduced/fixed` 对 `verification_status` 的自动升级，只保留 retest 记录与说明；验证仍只由 `update_finding_report` 的 S1 gate 产生。
2. 为 unverified/not_assessed/blocked/已 verified 四种初始状态写测试：retest 后 verification 不被升级，已有 POE/note 不被覆盖，`fixed` 的人工处置语义保持。
3. 若产品需要“retest 后自动验证”，应先扩展 retest 数据模型使其携带可被 S1 gate 校验的结构化 binding，而不是在 `FinishFindingRetest` 里绕过 gate。

#### 4.16.5 P2：`config.Redact` 对非标准/非 PostgreSQL URL 的脱敏不完整

**上游修复（BaaRai `50148335`、`90297a7f`、`1bc9372a`、`c711af59`、`4a74435d`、`cb32f31f`、`7f1ddd58`、`ae9754bd`）**

- 扩大 URL userinfo/query/fragment 脱敏；对 malformed URL 中 raw `@`、split userinfo、多个 authority-like 片段、token/api_key/secret/passwd/auth 等参数，以及 Unicode case folding 做 fail-closed 处理。
- 当 URL 无法可靠解析时，宁可把可能携带凭据的部分整体替换，也不保留原始片段。

**Suncrow 当前事实**

- `config/config.go:316-341` 的完整 URL 分支只在 `url.Parse` 成功且 scheme 为 `postgres`/`postgresql` 时执行；`isDSNSecretParam`（`:261-265`）只识别 `password`/`sslpassword`。
- 非 postgres scheme（或格式合法但不是 PostgreSQL 的 URL）走 `:342-357` 的 fallback：只会遮掉有冒号的 `user:pass@`，不会遮 token-only userinfo、query/fragment 中的 `token`/`api_key`/`secret`、raw `@` 后的秘密或 split userinfo。
- Suncrow 当前调用点主要是 PostgreSQL DSN，因此实际暴露面低于通用 URL logger；但错误日志、未来复用的连接串或代理 URL 一旦走此函数，可能泄漏凭据。

**建议**

1. 保留 PostgreSQL DSN 的语义测试，同时把脱敏器拆成通用脱敏与 DSN-specific 解析；对未知/解析失败输入采取更强的整体 redaction。
2. 覆盖 token-only userinfo、query/fragment 常见 secret key、raw `@`、`%` malformed、Unicode case fold、多个 `@` 等样例。
3. 这属于 P2 防御性加固，不应抢占 4.12–4.14 的 P0 修复顺序。

### 4.17 P1/P2：anchor、Docker exec/cleanup、目标解析与待审计边界

#### 4.17.1 P1/P2：exploration anchor 只在 fact 路径校验

**上游修复（BaaRai `91079c14`）**

- `AddNode` 对所有带 anchors 的节点类型先 `checkAnchorAssets`，使用 `FOR KEY SHARE` 防止检查后资产被删除；`RecordFindingTx` 在插入 `exploration_anchors` 前也做同样预校验。

**Suncrow 当前事实**

- `db/exploration.go:244-250` 只有 `kind == KindFact && len(anchors) > 0` 才调用 `checkFactAnchorAssets`；其它节点类型或 finding 路径可能直接走到 `INSERT ... exploration_anchors`。
- `db/finding_traffic.go:441-449` 的 `RecordFindingTx` 直接插入 anchors，没有统一预校验；结果可能依赖数据库 FK 错误，或在并发删除时产生不一致/难诊断的错误。

**建议**

1. 将 `checkFactAnchorAssets` 改为通用的 `checkAnchorAssets`，对 `AddNode` 所有 kind 和 `RecordFindingTx` 统一调用。
2. 去重 missing ID 输出，补“无效 asset ID / 并发删除 / finding anchor”回归测试。

#### 4.17.2 P1：Docker exec 流与池化 HTTP 连接未隔离

**上游修复（BaaRai `96b7b5d9`）**

- `Exec` 的 Docker `/exec/{id}/start` 使用 dedicated transport（关闭 keep-alive、独立连接）；panel→runner 的 exec client 也不跨 exec 复用连接。
- 原因是 Docker exec start 会返回带原始多路复用流的长连接，和普通 JSON API 的池化连接混用可能把残留帧/未读响应带入下一次调用，并发执行时尤其难复现。

**Suncrow 当前事实**

- `sandbox/client.go:24-30` 的 runner client 使用 `MaxIdleConns: 16`、`IdleConnTimeout: 60s` 的默认 keep-alive transport。
- `sandbox/docker.go:1265-1306` 的 exec create 和 start 都调用同一个 `b.dockerDo`（基于 `b.http` 的 pooled transport），没有为 `/exec/.../start` 使用 `DisableKeepAlives` 或独立 hijack/stream transport。
- 因此重复执行/hijack 升级/取消后重试时，存在帧边界或连接状态串扰的可能；即使当前 Docker 版本通常不触发，也应按上游做确定性隔离。

**建议**

1. 为 exec start（包括 kill-uid scan）使用独立、禁用 keep-alive 的 transport；envelope 大小和超时沿用现有上限。
2. 加顺序/并发 exec、取消后重试、二进制大输出、截断输出的回归测试，断言响应不串线和连接不复用。

#### 4.17.3 P1：Docker task bridge 的网关隔离与 cleanup 证明不足

**上游修复（BaaRai `64b5e5de`）**

- 创建 per-task bridge network 时设置 `com.docker.network.bridge.gateway_mode_ipv4=isolated`、`gateway_mode_ipv6=isolated`、`inhibit_ipv4=true`，减少容器经宿主网关逃逸到管理网络的路径。
- Docker cleanup 的 `killWorkerByProcScan` 检查 exec create 的非空 ID、start HTTP 状态、`io.Copy` 错误，使用有界 context inspect，并要求 `Running=false`/完整结果，而不是只看 `ExitCode` 为 0。

**Suncrow 当前事实**

- `sandbox/docker.go:470-493` 的 `postNetworkCreate` payload 只有 `Name/CheckDuplicate/Driver/Internal/Labels/IPAM`，没有 gateway isolated/inhibit_ipv4 选项。`Internal` 能阻断外部转发，但不能替代宿主网关/管理平面的明确隔离。
- `sandbox/docker.go:1431-1482` 的 `killWorkerByProcScan` 未检查 create 返回的空 `Id`，`sresp` 的 HTTP 状态被忽略，`io.Copy` 错误被丢弃，inspect 使用 `context.Background()`，且结构体只解码 `ExitCode`。它可能在命令未真正运行/未完成时返回成功。

**建议**

1. 检查 Suncrow 目标 Docker/Podman 兼容性后，把网关隔离选项加入 per-task network 创建；不支持时明确记录/拒绝，而不是静默降级。
2. 将 cleanup 的每个步骤改成 fail-closed：验证 ID、HTTP 状态、输出 copy 错误、inspect `Running=false` 与 `ExitCode`，并有总超时/取消传播；补“inspect 显示仍在运行”“start 返回非 2xx”“输出读取失败”测试。

#### 4.17.4 P2：target extraction 与复合 shell 解析边界

**上游修复（BaaRai `6f8cb905`、`7e0f1f48`、`7060ec4f`、`0fe4c71d`、`30cd47b0`、`f7911db1`）**

- scheme-less IPv4 在所有 shell 上下文中的规范化；`trap`、`alias`、`xargs`、rcfile 中 argv 的 fail-closed 解析；`watch` 的字符串命令展开。
- 只接受地址字面量出现在 host 的方括号中；避免把请求体数据（`--data`/`--form` 内容）与客户端 header 误判为目标；同时减少对请求体/头文本的误报。

**Suncrow 当前事实**

- `intercept/target.go:125` 已有 `parseIPv4Forms`，`intercept/target_extract.go` 也有部分 `/dev/tcp` 路径处理，不能简单说 Suncrow 完全缺失；但 `intercept/target_extract.go` 仍缺少上游这一系列 compound shell、argv wrapper、watch/rcfile 以及 body/header 边界修复。
- 这里存在双向风险：漏判让 target gate 被 wrapper 绕过，误判会把正常请求 body 或客户端 header 当目标，引发无谓审批/阻塞。不能只追求“抓更多字符串”。

**建议**

1. 对上述六个 commit 逐个建立差分 test case，先只吸收 Suncrow 当前确实失败的输入。
2. 任何提取规则都应区分“真正会被连接/解析的 host”与“仅作为数据发送的文本”；设嵌套解析深度和长度上限，解析失败按 fail-closed 策略处理。

#### 4.17.5 待专项审计：capture-chain 与密钥/权限边界

BaaRai `3244d046`（authenticate capture chain and close side doors）覆盖的不只是“bridge 有 token”：还包括 capture network 隔离、marker 重放、resolver 文件、附加 bind、audit 目录以及 proxy/capture 侧门。Suncrow 已有 `sandbox/bridge_auth.go` 的 `SCB1` 认证、`agent/linkclient/egress_bridge.go` 和 `SUNCROW_EGRESS_UPSTREAM_TOKEN`，因此**不能把上游标题直接当成本项目已确认漏洞**，也不能把“已有 bridge auth”当成等价于完整 capture-chain 安全。建议按 `3244d046` 的改动面做一次专门威胁建模/审计，重点核对 capture net 是否可绕过、token/marker 是否可重放、resolver/audit 路径是否落在任务可写区，以及 operator deny/scope 是否在 capture 转发链路上保持一致。

同样，BaaRai 的 key mode/sealed value 修复（`de53ad82`、`c64a958f`、`78afc273`）应作为 Suncrow `KeyDir`/sealed secret 实现的对照清单单独审计；Suncrow 已有 `LockDownKeyDir`、CA/host env 隔离和自检，但本次没有把未逐条比对的部分列成已确认缺口。

## 5. jiwoochris/artex-global 的可借点与不借点

### 5.1 输出语言与内部推理语言解耦（只借原则）

Global 在 `CHANGELOG.en.md` 中对 i18n 的说明很明确：

- 不翻译 agent 的行为/推理 prompt 本体，避免改变模型表现；
- 用代码固定的 `langDirective` 要求用户可见输出（报告、事实摘要、最终总结、聊天回复）使用用户选择的语言；
- 命令、payload、URL、标识符、原始日志保持原样；UI 文案、错误、Agent 显示名、日期本地化。

Suncrow 当前已有多种 UI locale、`web/scripts/check-i18n.mjs`、`server/finding_report_zh.go` 的报告翻译和近期报告语言同步提交，但 `agent/promptcatalog.go:98,139`、`agent/retester.go:15`、`agent/mainagent.go:100` 仍有固定英文回复；未发现统一 code-owned 的输出语言指令。建议未来做一个小而稳定的模块：只约束“给用户看的自然语言”，不翻译内部推理、证据原文和技术标识符。这个改动风险低，但要和现有 report 翻译逻辑统一，避免两套语言控制互相冲突。

### 5.2 文档与检测规则可验证、纳入 CI

Global 有两项值得直接借的工程质量方法：

1. **文档确定性检查**：`scripts/check-doc-links.py` 校验站内相对链接、图片路径及 GitHub 风格标题锚点，外部链接另设非阻塞定时任务。Suncrow 已有 `web/scripts/check-i18n.mjs` 和 `test:markdown`，但未发现 docs 链接/锚点检查；对当前中英文设计文档较多的仓库，这是低成本、收益稳定的 CI 补充。
2. **检测规则作为可测试资产**：`detections/` 下规则有编译、匹配、正反样例、ATT&CK 层一致性和 MISP/CSV 同步测试，并接入 merge gate。Suncrow 现在有 `knowledge/`，但没有对外的检测包。这不适合当前主线直接复制；如果未来做“验证结果 → 紫队/防御交付”，可以借用“每条规则必须有正样例命中、负样例沉默、纳入 CI”的工程规范。

### 5.3 不需要重复借鉴的部分

Global 的 setup token、默认绑定 `127.0.0.1`、密码变更使旧会话失效、CORS allowlist、认证读取 fail-closed 等，Suncrow 已有等价或更强的实现。不要为了追上游再实现一遍；也不要复制它的 Korean/Global 本地化数据、产品特定检测规则、发布脚本和第三方镜像配置。

## 6. 明确不建议或暂缓的部分

### 6.1 BaaRai 的大工程

- **JEPA 实际模型、训练和部署代码**：工程量大、依赖数据积累，且现有 Suncrow 还不缺“排序建议”；只保留设计原则（见下节）；
- **Android/ADB/APK 全链路**：从 APK 静态面、DEX API 锚点、ADB broker/shim 到设备感知 frontier，均超出当前主线，当前不建议分散资源；
- **Headed shared browser、KVM、Turbo 默认、Dreamer 式背景记忆、大规模 UI/多语言扩张**：属于不同产品或长期研究路线，不应混入近期迭代；
- **完整复制 `chain_perceptor.go` 的关键词规则**：Suncrow 应走 typed fact/capability + strict provenance，避免把自然语言关键词当成权限或证据；
- **按代码行数整体移植 `traffic/signals.go` 的规则**：先做高置信度、可解释、可回归的少量规则，再按真实样本扩展。

### 6.2 RuoJi6 的架构性改动

- TUN/netstack gateway、docker socket proxy 等是 RuoJi6 自己架构下的隔离方案；Suncrow 已有 runner-only Docker socket、egress sidecar、task network pool、exec-wrap 等体系，不应因为“上游用了”就替换；
- `c8a694f1` 的 sandbox-to-host 逃逸修复值得做一次同主题威胁建模复核，但其文件结构和攻击路径不可直接套到 Suncrow。

### 6.3 Suncrow 已经覆盖，不需要重复开发

经当前源码和 `NOTICE` 核对，以下能力已有等价实现或已从上游适配：setup token 与默认本机监听、密码变更使会话失效、CORS allowlist、Docker egress never-list/NAT64 处理、重复 in-flight intent 拒绝、原子 major compaction、LLM 空 `message_start` 故障切换、预算恢复 fail-closed、target loader/install 审批、findings 与 traffic 的 SHA-256 绑定、只读 MCP 的脱敏和审计。后续不要把“上游有同名功能”误判成 Suncrow 缺口。

## 7. 建议路线图

第二轮复核新增的安全项不应排到方法论功能之后。开始 Phase 0 功能工作前，先完成一个独立的“安全边界修复”小批次：先修 `guard` early-return 与 lease 原子性（4.12），再统一 `target_fingerprint`/operator deny 的 sandbox egress（4.13），随后收紧 shared browser/CDP、web search probe 与 finding retest verification（4.14、4.16）。这些改动彼此可作为独立提交，而且能消除最危险的“工具层拒绝、旁路仍然放行”或“仅凭 verdict 变成 verified”的语义漏洞；Norma SDK 升级和依赖升级也保持独立提交，便于回归与回滚。

### Phase 0：1–2 周，高确定性、低返工

| 顺序 | 工作 | 验收要点 |
| --- | --- | --- |
| 0 | Agent SDK 升级到 `BaaRai/Norma v0.4.14`，同步 `guard` 测试并跑回归 | `replace` 与 `go.sum` 更新；按 `86b46173` 把 hook panic 期望改为 fail-closed block；重点包 Go 单测与 `-race` 通过；不混入无关 `go.mod` 改动 |
| 1 | 覆盖账本校验 traffic ID 的存在性与当前任务归属 | 不存在/跨任务/存储失败均拒绝；拒绝不产生 fact/ledger 写入；有正反测试 |
| 2 | 目标/意图卫生 bundle（去重、拒绝回显、quality tail、seed first step、`exhausted_reason`、worker 数值预算） | 重复 goal 不再阻塞完成；seed 只做首步盘点；planner 能看到耗尽原因；worker prompt 有具体秒数 |
| 3 | 平台口吻的等待来源校验，随后补规范化引用和 harness 签发归因 | `target_response`/unverified 不得作为 wait 前提；伪造横幅在派生文本中不再是平台口吻；真实 refusal 仍可用 |
| 4 | LLM response-header + stream-idle 超时 | 响应头卡死/流静默会及时进入错误分类与轮换；活跃长流不误杀；无 goroutine/timer 泄漏 |
| 5 | MCP 来源 allowlist（复用 `clientIP`/trusted proxies） | 默认行为兼容；配置错误 fail-closed；代理头只在可信 peer 上生效；审计记录真实 client IP |

这些工作多数是局部改动，适合各自独立提交。按 `docs/UPSTREAM.md`，落地时在 commit message 记录上游 commit；不要 merge 上游历史。

### Phase 1：2–6 周，方法论与证据链升级

| 顺序 | 工作 | 验收要点 |
| --- | --- | --- |
| 1 | passive signals + access gaps | 零新网络请求；只扫声明/批准的 scope host；host/总时间预算上限；脱敏和 untrusted envelope；lead 去重与失败重显 |
| 2 | `observation_scope` + gain-aware stagnation | 多步盲测不被误判停滞；`target_response` 不计增益；overview 不完整/仍有链/盲点/active intent 时不发 `verify_or_close` |
| 3 | `traffic_surface` + 递归 JSON diff | 摘要可审计、限制大小和字符串；不替代原始证据；planner token 明显下降 |
| 4 | typed unlocked chains | 只基于 Suncrow 的 typed fact/capability 与已记录元数据；不读密码；不把推断当 finding；规则有单测与边界样例 |
| 5 | coverage frontier MVP | 默认 goal mode 行为不变；只从 operator-approved scope seeding；cell 状态与 ledger 同步；未覆盖 cell 阻止 coverage mode 收口；waiver 有理由与审计 |

### Phase 2：按需要 / 研究

- Linux worker Landlock 纵深防护（先在 shadow/enforce 收集兼容数据，再考虑 `required`）；
- 导出 finding 证据包离线校验 CLI；
- 可选 OTel GenAI span（默认不导出 prompt/secret）；
- code-owned 输出语言 directive；
- 文档相对链接与标题锚点 CI；
- DNSLog/OOB 回调平台（需求明确且基础设施可用后）；
- 攻击链/ATT&CK 到 Sigma/Suricata 的紫队交付包；
- JEPA 类 ML sidecar 只作为未来研究，先抽象出“advisory-only、secret-free、fail-open、独立网络、可审计”的接口约束，不引入模型本体。

## 8. 许可证与上游维护约束

- 三个外部仓库均为 AGPL-3.0；Suncrow 也是 AGPL-3.0。
- 按 Suncrow `docs/UPSTREAM.md` 与 `NOTICE`：
  - 不把上游 remote 合并进 Suncrow 的 Git 历史；
  - 上游修复需人工适配，提交信息记录上游 commit；
  - 保留 `LICENSE`、`NOTICE` 和相关版权声明；除 `NOTICE` 外，不引入 ARTEX 品牌、模块路径、服务名、环境变量前缀或默认账号；
  - 本文是评估与设计参考，不构成对外部代码的复制。若后续直接复用代码而非依据公开设计独立实现，应同步检查 AGPL-3.0 的源码提供、归属和网络使用义务，并更新必要的归属记录。

## 9. 关键提交证据附录

### 9.1 RuoJi6/ARTEX

| Commit | 日期 | 摘要 | 关联文件 / 主题 |
| --- | --- | --- | --- |
| `0a0158a4` | 2026-11-14 | MCP server source allowlist | `server/mcp_server_access.go`、`server/mcp_server.go` |
| `e6f57d77` | 2026-12-08 | seed intent 改为起始盘点 | `server/server.go` |
| `fb2b525c` | 2026-12-08 | `set_goals` 幂等 | `agent/tools.go` |
| `7880e482` | 2026-12-08 | 拒绝 operator objective 回显 | `agent/tools.go` |
| `67459a5f` | 2026-12-08 | 持久化 intent `exhausted_reason` | `server/engine.go`、`db/task_context.go` |
| `471d3131` | 2026-12-09 | goal quality rules 固定在代码尾部 | `agent/goals.go` |
| `19c70119` | 2026-12-09 | worker 获得数值 wall-clock 预算 | `agent/worker.go` |
| `c8a694f1` | 2026-12-16 | sandbox-to-host 逃逸链/控制面加固 | 安全复核参考；不整体移植 |

### 9.2 BaaRai/ARTEX

| Commit | 日期 | 摘要 | 关联文件 / 主题 |
| --- | --- | --- | --- |
| `6a656487` | 2026-12-05 | 导出 findings 证据包离线校验 | `cmd/artex-evidence-verify`、`evidence/exportverify` |
| `5657ff32` | 2026-12-06 | 证据校验器有界 ZIP/JSON 读取 | `evidence/exportverify` |
| `10b55e9e` | 2026-12-07 | 私有 DNSLog 回调平台 | `server/dnslog.go` |
| `2269d7ba` | 2026-12-09 | 结构化 `observation_scope` 与 unscoped-negative 警告 | `agent/fact_scope.go`、`agent/fact_input.go` |
| `14028942` | 2026-12-09 | coverage task mode 与 Active-SLAM frontier | `db/coverage_frontier.go`、`agent/coverage_frontier.go`、migration `0030` |
| `a84054ad` | 2026-12-11 | `traffic_surface` 与递归 JSON diff | `traffic/surface.go`、`traffic/identity_diff.go` |
| `0fe62fc8` | 2026-12-11 | frontier actor-scoped 不变量、running 状态、stage priority | `db/coverage_frontier.go`、`server/engine.go` |
| `96005215` | 2026-12-12 | frontier 批量 seeding、向量化插入与索引 | `db/coverage_frontier.go`、migration `0033` |
| `a1f18af7` | 2026-12-13 | Landlock 文件系统策略与继承权限 | `landlock/` |
| `ff32d3df` | 2026-12-14 | entry vector、device-required cell、scope-safe frontier seeding | `db/coverage_frontier.go`、`agent/coverage_frontier.go` |
| `2dc5dde2` | 2026-12-15 | producer-consumer BOLA、blind diff、duration capture | `traffic/blind_diff.go`、`traffic/producer_consumer.go` |
| `f870da0a` | 2026-12-15 | LLM/RAG/MCP/agent tool 被动 AI surface | `traffic/ai_surface.go` |
| `665f2e38` | 2026-12-16 | 确定性 passive signal analyzer 与 planner leads | `traffic/signals.go`、`server/passive_signals.go`、`agent/passive_signals.go` |
| `9ffec0b8` | 2026-12-16 | passive access gaps 与 checked traffic citations | `traffic/access_gaps.go`、`agent/coverage_ledger.go`、`evidence/store.go` |
| `4e0452a9` | 2026-12-16 | symbolic chain perceptor 与 information-gain stagnation | `agent/chain_perceptor.go`、`agent/tools.go` |
| `b315368b` | 2026-12-16 | scoped observation blind spots 给 planner | `agent/observation_blindspots.go`、`agent/fact_scope.go` |
| `921bdf9f` | 2026-12-16 | LLM header/stream idle timeout | `agent/llm_timeout.go`、`llmpool/` |
| `a05a4a73` | 2026-12-16 | refusal 规范化、banner 匹配、fact provenance、wait 校验 | `agent/platform_voice.go`、`db/planner_progress.go` |
| `90401284` | 2026-12-16 | 防止 target text 冒充 hook refusal | `agent/platform_voice.go` 相关测试/逻辑 |
| `859af48b` | 2026-12-16 | risk-area alias 跨 frontier/ledger 规范化 | `db/coverage_risk_alias.go`、`db/coverage_ledger.go` |
| `2afa6b3c` | 2026-12-16 | 异步 DNSLog OOB 归因与 planner 唤醒 | `server/dnslog_oob.go`、`db/exploration.go` |
| `067f2bb1` | 2026-12-16 | finding status update tool + 内置审批 | `intercept/finding_status.go`、`server/platform_tools.go` |
| `6d23ef6b` | 2026-12-16 | 可选 JEPA world-model sidecar | `jepa/`、`jepa_service/`、`docs/jepa.md` |
| `595f7f6d` | 2026-12-17 | 不完整响应体跳过 blind boolean oracle | `traffic/blind_diff.go` |
| `ee276d07` | 2026-12-17 | Docker/Kubernetes 应用 Landlock policy | `sandbox/landlock_policy.go`、`sandbox/docker.go`、`sandbox/kube.go` |
| `b6d2c1b2` | 2026-12-17 | 可选 OTel GenAI spans | `llmrec/otel.go`、`telemetry/genai.go` |
| `9c5069c6` | 2026-12-17 | JEPA trainer baselines / action sensitivity | `jepa_service/` |
| `ab0fe4fd` | 2026-12-07 | StatefulTargetGuard 不被 guard early-return 绕过 | `guard/guard.go` |
| `ff047f9a` | 2026-12-13 | 多 host mutation lease 原子化、取消等待不获租 | `intercept/stateful_guard.go` |
| `bbabd368` | 2026-12-12 | lease mutex 内复查 context 取消 | `intercept/stateful_guard.go` |
| `e0537576` | 2026-12-07 | 识别 clustered curl `-X` 为 mutating | `intercept/stateful_guard.go` |
| `984b46e7` | 2026-12-16 | 混合提交：其中含 guard 只读误报与分类边界修复 | `guard/`、`intercept/`、`traffic/`、skills；只适配相关部分 |
| `1044606f` | 2026-12-14 | target_fingerprint 执行 sandbox egress；扩充 workspace deny | `server/target_fingerprint.go`、`server/workspace.go` |
| `21accc3d` | 2026-12-11 | workspace API 拒绝 egress-audit 等私有子树 | `server/workspace.go`、`sandbox/` |
| `a3f30a6f` | 2026-12-06 | sandbox egress 强制 operator deny rules | `sandbox/policy.go`、`server/` |
| `9534bda7` | 2026-12-12 | operator deny rules 随 ExecRequest 传入 sandbox | `sandbox/types.go`、`server/sandbox.go` |
| `2a0cc374` | 2026-12-12 | 无效 deny rules fail-closed | `sandbox/`、`server/` |
| `659a2561` | 2026-12-11 | MCP/agent/server 统一传递 deny rules | `sandbox/`、`agent/`、`server/` |
| `64b5e5de` | 2026-12-15 | 加固 shared browser/CDP、credential probe、scope attribution、Docker task bridge | `server/sharedbrowser*`、`server/server.go`、`db/companies.go`、`sandbox/docker.go` |
| `54a168b0` | 2026-12-06 | custom Python wrapper 使用 `-P` 防 workspace import shadowing | `server/customtool.go`、相关测试 |
| `a048b0f2` | 2026-12-01 | worker 不加载 workspace `__pycache__` | `Dockerfile.worker`、`sandbox/` |
| `b4a98f16` | 2026-12-01 | worker 设置 `PYTHONNOUSERSITE` | worker 镜像/环境 |
| `816f0e38` | 2026-12-01 | Python 字节码变量加入 panel env reserved | `sandbox/validate.go` |
| `dc1d834d` | 2026-12-03 | Kubernetes worker 设置 Python bytecode env 与 pycache 挂载 | `sandbox/kube.go`、deploy |
| `4aca8916` | 2026-12-06 | deploy 接纳 pycache volume 并固定 worker env | deploy/compose |
| `8d38aae3` | 2026-12-09 | CA trust 五个变量作为 executor-owned/reserved | `sandbox/validate.go` |
| `50148335` | 2026-12-11 | Redact malformed URL fallback 两处缺口 | `config/config.go` |
| `90297a7f` | 2026-12-07 | malformed URL 的 query/fragment secret 脱敏 | `config/config.go` |
| `1bc9372a` | 2026-12-11 | malformed URL post-authority `@` fail-closed | `config/config.go` |
| `c711af59` | 2026-12-06 | extraction/redaction 保留 Unicode case folding | `config/config.go`、`intercept/` |
| `4a74435d` | 2026-12-05 | 脱敏 userinfo 之外的 raw `@` | `config/config.go` |
| `cb32f31f` | 2026-12-06 | 扩大 token/api_key/secret query 参数脱敏 | `config/config.go` |
| `7f1ddd58` | 2026-12-06 | token-only userinfo、fragment secret 等脱敏 | `config/config.go` |
| `ae9754bd` | 2026-12-06 | split userinfo/malformed query fail-closed | `config/config.go` |
| `21572692` | 2026-12-17 | retest verdict 不再自动把 finding 升为 verified | `db/finding_retests.go`、测试 |
| `91079c14` | 2026-12-13 | 所有 exploration node/finding 统一校验 asset anchor | `db/exploration.go`、`db/finding_traffic.go` |
| `3c0bdc60` | 2026-12-12 | workspace 拒绝 hardlink/inode alias 与 raced target | `server/workspace.go`、链接数 helper |
| `96b7b5d9` | 2026-12-16 | Docker/panel exec stream 与 pooled HTTP 连接隔离 | `sandbox/client.go`、`sandbox/docker.go` |
| `6f8cb905` | 2026-12-06 | 每个 shell context 识别 scheme-less IPv4 | `intercept/target_extract.go`、`intercept/target.go` |
| `7e0f1f48` | 2026-12-06 | trap/alias/xargs/rcfile argv fail-closed | `intercept/argv_compound.go` |
| `7060ec4f` | 2026-12-07 | host 方括号中只接受地址字面量 | `intercept/target.go` |
| `0fe4c71d` | 2026-12-07 | `watch` 字符串命令进入 argv 规则解析 | `intercept/argv_compound.go` |
| `30cd47b0` | 2026-12-16 | target extraction 跳过请求体数据 | `intercept/target_command.go`、`intercept/target_extract.go` |
| `f7911db1` | 2026-12-16 | 不把客户端 header 当 target | `intercept/target_header.go` |
| `939bda53` | 2026-12-11 | `golang.org/x/net` 升到 v0.64.0（记录 CVE-2026-97044/97047） | `go.mod`、`go.sum` |
| `7b2a9926` | 2026-12-06 | 批量依赖 bump（x/crypto、x/net、jwt、pgx、dns、compress、brotli） | `go.mod`、`go.sum` |
| `7304ec16` | 2026-12-08 | `modernc.org/sqlite` 升到 v1.64.0 | `go.mod`、`go.sum` |
| `1c8763cb` | 2026-12-08 | `mvdan.cc/sh/v3` 升到 v3.15.0 | `go.mod`、`go.sum` |
| `2ab532ec` | 2026-12-08 | `projectdiscovery/dnsx` 升到 v1.3.1 | `go.mod`、`go.sum` |
| `6217b1cc` | 2026-12-08 | `go-mitmproxy` 升到 v1.9.5 | `go.mod`、`go.sum` |
| `e573795b` | 2026-12-11 | archive upload 迁 transfermanager、AWS SDK v2 bump | `archivestore/`、`go.mod` |
| `3244d046` | 2026-12-11 | capture chain 认证与侧门关闭；待专项对照审计 | `traffic/`、`sandbox/`、`agent/` |
| `de53ad82` | 2026-12-16 | key file mode 收紧与 sealed value 验证；待对照审计 | security/key 相关路径 |
| `c64a958f` | 2026-12-17 | 仅 chmod 实际暴露 key 的文件；待对照审计 | security/key 相关路径 |
| `78afc273` | 2026-12-15 | 无 DB config 时拒绝轮换现有 `secret.key`；待对照审计 | scripts/secret rotation |

### 9.3 jiwoochris/artex-global

| Commit | 日期 | 摘要 | 评估 |
| --- | --- | --- | --- |
| `bc722321` | 2026-10-11 | 上游认证加固移植 | Suncrow 已有等价实现，不重复 |
| `1c0f109c` | 2026-10-13 | 默认英文切换、截图/日期/演示数据英文化 | 借“输出语言解耦”原则，不复制本地化数据 |
| `82eed5ad` | 2026-10-14 | Vitest + i18n key 一致性 guard | Suncrow 已有 i18n 检查，可补充文档/检测门禁思路 |
| `6474ad6a` | 2026-11-09 | intercept 规则读取失败时向人工收敛 | 安全原则可参考；Suncrow 以现有审批/拦截 fail-closed 语义为准 |
| `06b36d72` | 2026-11-19 | selfupdate 指向实际存在的 release 仓库 | 发布维护参考，核心 agent 无新增 |

### 9.4 Norma SDK 版本与兼容补丁证据

| 对象 / Commit | 日期 | 内容 |
| --- | --- | --- |
| Norma `v0.4.13`（`ab72477c`） | 2026-11-30 | Suncrow `go.mod` 当前 `replace` 指向的版本；Suncrow 于 `395f3b89` 升级到该版本 |
| Norma `v0.4.14`（`d582d87d`） | 2026-12-14 | 23 files, +753/-70；包含 C3/C4 hook 修复、Skill args 引用、LLM 响应体上限、任务通知 untrusted 化、NOA pacing、PromptCacheKey |
| BaaRai `fb9bb2d4` | 2026-12-14 | 将 BaaRai/ARTEX 的 Norma `replace` 从 `v0.4.13` 升到 `v0.4.14` |
| BaaRai `86b46173` | 2026-12-14 | 调整 guard 测试，期待 hook panic 被 `v0.4.14` fail-closed 阻断 |
| BaaRai `8acde562` | 2026-12-16 | 新增 OpenAI-compatible content chunk 列表兼容；不是 Norma 版本本身，但属于 Suncrow 当前缺失的 SDK 适配缺口 |

## 10. 实施状态复核（2026-12-18）

> 本节只记录当前未提交工作树相对于第 1–9 节评估快照的落地状态；未验证或受环境限制的项目会明确标注。

### 10.1 任务模式与 restricted triage

- `db/migrations/0127_task_mode_coverage_frontier.sql`、`0129_task_mode_triage.sql` 将 `tasks.task_mode` 扩展为 `goal | coverage | triage`，默认仍为 `goal`，旧任务保持 goal 语义。
- `triage` 是独立的 finding 整理模式：`server/goals.go` 在 `launchTask` / `startTaskEngine` / `startAdmittedTask` 中跳过目标种子、target fingerprint、goal decomposition 与 seed intent；`server/engine.go` 不启动 planner/worker loops；`server/engine_timeout.go` 在超时结算时跳过最终 planner wrap-up。
- `server/server.go` 的每任务就绪判断在 `triage` 下改为检查 `mainagent` provider，而非 planner/worker；`server/triage.go` 通过单次受限 run 执行 triage，并沿用既有并发准入、暂停/恢复、超时和删除等待生命周期。
- 前端任务创建页提供 Standard task / Coverage task / Finding triage 选择；选择 triage 时要求至少一个 linked source task，强制关闭 seed intent、asset coverage 与 target gate，隐藏 linked company、intercept rules 和 test accounts，高级设置只保留 timeout。任务列表与任务概览展示任务模式 badge。

### 10.2 Finding case 语义去重与合并

- `db/migrations/0128_finding_cases.sql` 新增 `finding_cases`、`finding_case_members`、`finding_case_blocks`、`finding_case_events`、`finding_case_reviews`。
- 原始 finding 记录不被修改、删除或扁平化；finding 的严重级别、状态、证据、traffic 绑定和报告保持原样。`finding_case_members.finding_id` 全局唯一，一条 finding 最多属于一个 case。
- `report_version` 采用乐观锁：更新统一报告时客户端必须提交读取到的 `expected_version`，版本冲突返回 HTTP 409，前端提示冲突后重新加载最新版本。
- 手工 detach 必须填写 reason；detach 会为被移出 finding 与其余每个成员写入永久 pair blocker，之后同一任务内不允许再次合并。成员少于两个时 case 自动 `dissolved`，释放剩余成员关系但保留事件和复核历史。
- `review_finding_case` 记录逐成员语义结论。`decision=merged` 但缺少 `reason` 或 `root_cause_evidence` 时，服务端将其降级为 `independent` 并在事件中记录降级。
- REST 路由提供 case 列表、创建、详情、merge、detach、review 与统一报告更新；finding 列表、详情、JSON 导出和 MCP DTO 均暴露 `finding_case_id`。

### 10.3 Agent 工具隔离与权限面

- `agent/finding_case_tools.go` 提供 6 个 case 工具：`list_finding_cases`、`get_finding_case`、`merge_findings_into_case`、`update_finding_case_report`、`review_finding_case`、`detach_finding_case_member`。
- `TriageTools()` 仅包含只读 finding/graph/asset/knowledge 工具与上述 case 工具，不包含 shell、文件、网络扫描、intent、fact、finding 写入或 goal 工具。
- `agent/assembly.go` 对 triage run 跳过 `ToolAugment`、`ToolResolve` 和 Tool RAG，随后执行 `TriageAllowedToolNames()` 的 fail-closed allowlist，并清空 deferred/skill 元数据；`agent/tools.go` 在 exploration/evidence 写工具 handler 内保留 `refuseInTriage` 二次拦截。

### 10.4 前端与国际化

- finding 详情页新增 `FindingCasePanel`：展示 case 状态、统一报告、成员、复核与事件历史；支持创建、添加、编辑统一报告、逐成员 review、reason 必填的 detach，以及 409 冲突重载。
- inherited finding 和非 `operate` 角色不显示写操作；finding 详情右侧状态栏与 finding 列表展示 `Case #id`。
- `tr.json`、`fr.json`、`pt-BR.json`、`vi.json`、`zh-CN.json` 已同步新增文案；`node web/scripts/check-i18n.mjs` 通过。

### 10.5 验证范围与环境限制

- 本轮相关 Go 编译与非 PostgreSQL 定向测试通过；PostgreSQL 相关的 finding-case API / DB 集成测试在当前环境因无 PostgreSQL 自动 SKIP，只确认了编译通过，未声称运行通过。
- 当前 `web/node_modules` 不存在，未运行 Biome / Next.js 构建检查及依赖 npm 包的前端测试（例如 `i18n.test.mjs` 因缺少 `typescript` 无法启动）；不通过重新安装依赖来改动 `package-lock.json`。
- 全包测试仍受既有环境用例影响：Windows symlink 权限（`TestOpenScanOutputConfinement`、`TestChatUploadRejectsSymlinkedUploadsDir`、`TestPrepareSharedBrowserProfileDirRefusesSymlink`、`TestWorkspaceWritePathTOCTOUSymlinkSwap`）、缺少 Python（`TestExecPython`）和 Windows 路径分隔符（`TestSkillRelPath`）；这些失败与本轮 finding-case / triage 改动无关。

## 11. 专项评估（2026-12-18）：RuoJi6/ARTEX 沙箱容器管理

> 评估对象：RuoJi6/ARTEX `c8a694f1`（2026-12-16）的 `internal/sandbox/`、`server/sandbox_api.go` 与沙箱管理前端；对照 Suncrow 当前工作树的 `sandbox/`、`server/`、`web/`。本节只评估“容器管理”功能面，不重复 4.17.2/4.17.3 的 Docker exec/cleanup 加固与 6.2 的架构取舍。结论来自静态代码核实，未运行 ARTEX。

### 11.1 结论

**不借它的隔离架构与单进程管理器，借它的管理控制面。** ARTEX 的沙箱容器管理（状态总览、统计、任务级控制、批量清理、运行时设置）较成熟；Suncrow 的隔离模型更强（runner-only Docker socket、per-task 独立网络、egress sidecar、fail-closed `required`），但运维可见性与控制入口几乎为空白。直接移植 ARTEX 的共享网络/单进程 Manager 会降低隔离，不可取。

可借鉴项按优先级：

1. **P1**：runner 只读观测 API + panel 聚合 + 管理页（当前最大缺口）。
2. **P1**：任务级沙箱状态与受控操作（重建/清理，`pause_task` + 409 保护）。
3. **P1/P2**：管理员批量 prune 遗留 worker/proxy/孤儿网络。
4. **P2**：runner 实例标签隔离（借 ARTEX 的容器做法，并补上它没有的网络标签）。
5. **P2（谨慎）**：运行时资源配额覆盖，仅限资源类参数，安全属性不可从 UI 降级。

### 11.2 ARTEX 这块的实际实现

- **进程内 Manager**：`internal/sandbox/manager.go`（1575 行）提供 `Ensure` / `Stop` / `Remove` / `Recreate` / `PruneStopped` / `Inspect` / `StatusWithStats` / `Exec` / `ExecStream`，以及启动清理 `ReconcileOnStartup`、关停 `Shutdown`。
- **作用域与空闲回收**：`Target{Scope, OwnerID}` 的 `Scope` 为 `task | session | ephemeral`（`internal/sandbox/types.go`）。`Acquire`/`Release` 配合 `RequestIdleStop`/`ClearIdleStop` 跟踪活跃执行；`StartBackgroundReaper` 周期停止空闲 session 容器。
- **观测与 stats 缓存**：`StatusWithStats(ctx, withStats)` 支持渐进加载，`Inspect` 同样支持 `withStats`；`statsCacheTTL = 10 * time.Second`，避免每次刷新都直接查询 Docker。
- **HTTP 控制面**（`server/sandbox_api.go`，674 行）：
  - `GET /api/sandbox/status`（`?stats=1`）、`PUT /api/sandbox/settings`、`POST /api/sandbox/prune`；
  - `GET/DELETE /api/sandbox/containers/{scope}/{id}`、`POST .../start|stop|recreate`；
  - `GET /api/tasks/{id}/sandbox`、`POST .../start|stop|recreate`；
  - 任务运行保护：任务级 stop/recreate 与容器级 recreate 在任务 running 时要求 `pause_task=true`，否则返回 409；容器级 stop/remove 会先调用 `applyTaskControlWithCause(..., "pause", ...)` 暂停任务；
  - `blockSandboxAdminAccess` 拒绝来自沙箱网段的 `:8787` 管理请求。
- **资源覆盖**：`RuntimeOverrides` 支持覆盖 image / memory_mb / cpus / pids_limit / shm_size_mb / runtime / auto_stop_on_complete / session_idle_minutes，并持久化。
- **实例隔离**：`Config.InstanceID` 缺省由 `sha256(hostDataDir)` 前 4 字节生成；容器名为 `artex-sbx-<instance>-<scope>-<id>` 并带 `artex.instance` 标签；`ReconcileOnStartup` / `PruneStopped` / `StatusWithStats` 按 `artex.instance` 过滤。**但网络没有实例标签**：`EnsureNetwork` 只写 `artex.managed=true`，默认网络名固定为 `artex-sandbox`，多实例共享同一网络，这是它的遗留缺口。
- **前端**：`web/src/app/(main)/system/sandbox/page.tsx`（1141 行：总览卡片、容器表格与筛选、CPU/内存/PIDs 进度、生命周期操作、全局设置）；`system/settings/_components/sandbox-card.tsx`；`function/tasks/detail/_components/task-sandbox-control.tsx`（477 行：任务详情角标/弹层）。
- **隔离边界（本报告不借的部分）**：单共享 `artex-sandbox` 网络（`enable_icc=false`）、`CapDrop ALL`、`Init`、tmpfs、内存/CPU/PIDs/SHM 限额；但 `ARTEX_SANDBOX_ALLOW_NET_RAW` 默认 `true`，开启时 `CapAdd NET_RAW` 且不设置 `no-new-privileges`（仅在 `AllowNetRaw=false` 时设置）；`ARTEX_SANDBOX_MODE` 未设时默认 `local`；Docker 访问走单进程内嵌 client（Unix socket 或带可选 token 的 TCP proxy）。

### 11.3 Suncrow 现状（代码核实）

- **隔离基线（更强，保留）**：panel 不挂 `docker.sock`，仅 runner 访问 Docker；每任务独立 internal 网络，子网来自可配置池（`sandbox/task_network_pool.go`，默认 `10.200.0.0/16`、`/29`，安全上限 65536）；worker 只读 rootfs、`CapDrop ALL`、`no-new-privileges`、UID/GID 10001、PidsLimit 512、Memory 2GiB、NanoCpus 2；egress sidecar 只读 rootfs、`CapDrop ALL`、`no-new-privileges`、UID 10001、PidsLimit 128、Memory 256MiB、NanoCpus 0.5；默认 `SUNCROW_SANDBOX=required` fail-closed。
- **生命周期与清理（已有，不重做）**：`sandbox/docker.go` 的 `Ensure` / `Kill` / `Delete` / `Recover` / `Purge`，以及 `sandbox/docker_gc.go` 的 `SweepOrphanNetworks`（周期清扫仅处理无容器且标签匹配的遗留任务网络）；`Kill` 走 exec-wrap `/proc` 扫描，失败则强删；exec 有幂等缓存与 spool。
- **已有但未接入面板的观测数据**：runner `GET /v1/health` 已返回 `workers` 数量与 `task_network_pool{cidr, subnet_bits, capacity, used}`（`sandbox/types.go:166-187`、`sandbox/docker_gc.go:15`，15s 缓存）；但 panel 没有把容器级信息和管理入口暴露给前端。
- **缺口**：
  - runner 路由只有 `GET /v1/health`、`POST /v1/tasks/{id}/exec|kill`、`DELETE /v1/tasks/{id}`、`GET/PUT/POST /v1/tasks/{id}/fs/...`（`sandbox/runner.go:54-62`）；没有容器列表、inspect、stats、重建或批量 prune 的 runner API。
  - `sandbox/` 中没有任何 Docker stats 采集代码。
  - `server/` 中没有沙箱管理 HTTP 路由；`web/src/app/(main)/system/` 下没有 `sandbox` 页面；前端仅在 `system/tools/environment-tab.tsx:125` 显示一行 `Sandbox {sandbox_mode}`。
  - **多 runner 资源归属缺口**：容器/网络只带 `suncrow.managed_by=suncrow-runner`、`suncrow.task`、`suncrow.component`（`sandbox/types.go:59-65`），`Purge` / `Recover` / `SweepOrphanNetworks` 只按这些标签和名称前缀过滤。若同一 Docker daemon 上运行多个 runner，它们会互相看见、恢复、清理对方的资源。

### 11.4 值得借鉴的点

1. **P1：runner 只读观测 API + panel 聚合 + 管理页**
   - runner 新增只读接口：仅列出/检查带本 runner 标识（见第 4 点）的资源，返回 worker/proxy 状态、任务归属、创建时间、镜像与异常状态；stats 可独立接口或 `?stats=1` 渐进加载。
   - 借 ARTEX 的两点工程经验：stats **10s TTL 缓存** 与 `?stats=1` 渐进返回，避免刷新时反复打 Docker API。
   - panel 通过 `routingSandboxClient` 聚合本地 runner 与远程 worker/tunnel，新增管理员接口；前端参照 ARTEX `system/sandbox/page.tsx` 增加总览（worker 数、运行/停止、CPU/内存/PIDs、网络池 `used/capacity`）与容器表格，归属链接到任务页。
   - 端点只返回本 runner 拥有的资源，不暴露宿主机任意 Docker 对象；若面板端口可能被沙箱网段访问，补类似 `blockSandboxAdminAccess` 的来源拒绝。

2. **P1：任务级沙箱状态与受控操作**
   - 任务详情页显示 worker/egress 状态与基本参数；提供“重建 worker（可选清空 workspace）”与“删除/清理任务沙箱资源”。
   - 运行中的任务必须像 ARTEX 一样要求显式 `pause_task=true`，否则返回 409 并提示先暂停；随后与现有 pause / `cleanupMu` / exec 幂等清理串行，不能绕过 `Kill` / `Delete` 的清理证明。
   - 注意语义映射：Suncrow worker 是任务级短生命周期、`Ensure` 时懒创建；ARTEX 的“停止容器后保留、稍后 start”在 Suncrow 中要么明确只对已暂停任务开放，要么映射为现有 `Kill` / `Delete`，不要引入与任务暂停语义混淆的“半停止”状态。

3. **P1/P2：管理员批量清理（prune）**
   - 清理已结束/已删除任务遗留的 worker、proxy，以及无容器的孤儿网络。现有 `SweepOrphanNetworks` 只覆盖后者，且没有管理入口。
   - 前置校验任务非运行、无活跃 exec；复用 fail-closed 清理逻辑并回报删除数量与失败原因，不能简单按 label 批量强删。

4. **P2：runner 实例标签隔离（借 ARTEX 容器做法，并补上它的网络缺口）**
   - 借 `InstanceID` 思路：显式环境变量（如 `SUNCROW_RUNNER_ID`）优先，否则由稳定配置派生（ARTEX 取 `sha256(hostDataDir)` 前 4 字节）；同时写入容器与网络标签，并在 `Recover` / `Purge` / 孤儿网络扫描 / 后续 prune 中参与过滤。
   - 不要复制 ARTEX 只在容器标签、网络仍共享的做法；需为存量资源设计兼容/迁移（旧标签资源如何认领或清理），并补多 runner 同 daemon 的回归测试。

5. **P2（谨慎）：运行时资源配额覆盖**
   - ARTEX 在 UI 调整 image/memory/cpus/pids/shm 并持久化的体验可借鉴，但只应对**资源配额类**参数开放（内存/CPU/PIDs/tmpfs 上限等），并做上下限与类型校验、审计与回滚。
   - 任何安全属性不得从 UI 降级：只读 rootfs、`CapDrop ALL`、`no-new-privileges`、非 root UID、任务独立网络、egress sidecar/白名单、fail-closed `required`。ARTEX 的 `AllowNetRaw=true` 默认值及 `no-new-privileges` 条件设置正是应避免的反例。

### 11.5 不建议借鉴

- **共享 `artex-sandbox` 单网络 + 单进程内嵌 Manager**：Suncrow 已有 runner-only socket、per-task 网络与 egress sidecar，替换会降低隔离。
- **`ModeLocal` 自动降级**：Suncrow 默认 `required` fail-closed 是正确方向。
- **默认开启 `NET_RAW`、仅在其关闭时启用 `no-new-privileges`**：不要把 capability 便利性置于安全基线之上。
- **TCP docker-socket-proxy 模式**：Suncrow 的 runner-only Unix socket 隔离更强。
- **session 级长生命周期容器与 `Acquire`/`Release` 空闲停容器模型**：ARTEX 为交互式 session 设计；Suncrow 是任务级短生命周期 worker，生命周期不同，强套会引入并发与清理竞争。
- **直接移植 `server/sandbox_api.go`**：它依赖 panel 进程内的 `sandbox.Default()` 单例并直接控制 Docker；Suncrow panel 不掌握 Docker socket，所有能力必须经 runner API 与 `routingSandboxClient`。

### 11.6 建议实施顺序

1. 先做只读观测（runner list/inspect/stats + panel 聚合接口 + 管理页），无写操作、风险最低。
2. 再补 runner 实例标签与过滤（多 runner 安全前提），带存量兼容与回归测试。
3. 然后做任务级状态/重建/清理，接入 `pause_task` 409 与现有清理锁。
4. 最后做管理员 prune 与（可选）资源配额覆盖。
5. 验证需在 Linux + Docker 环境完成 Go 测试与 runner API 测试；前端走 `tsc` / Biome / `next build`。

### 11.7 实施状态（2026-12-18）

按 11.1/11.6 的前四项（资源配额覆盖除外）落地，改动位于未提交工作树：

1. **runner 实例标签隔离（P2）**
   - `sandbox/types.go` 新增 `EnvRunnerID`（`SUNCROW_RUNNER_ID`）与 `LabelRunnerID`（`suncrow.runner_id`）。
   - `sandbox/docker.go`：`DockerConfig.RunnerID` 缺省由 `deriveRunnerID`（主机名 + workspace/audit 根 + 任务网段前缀）派生；worker、egress sidecar 和任务网络都写入该标签。
   - `ownsManaged` / `ownsRunner` 统一到 `Purge`、`Recover`、`SweepOrphanNetworks`、`PruneSandboxes` 和 `validateExistingNetwork`；空标签的存量资源保持可回收，其他 runner 的资源被拒绝或忽略。`cmd/suncrow-runner` 读取 `SUNCROW_RUNNER_ID`。
2. **只读观测 API + panel 聚合 + 管理页（P1）**
   - runner：`GET /v1/sandbox`、`GET /v1/tasks/{id}/sandbox`（`?stats=1` 可选，10s 统计缓存，4 并发抓 Docker stats 并扣除 `inactive_file`）；返回 runner id/version、running/stopped 计数、任务网络池 `used/capacity` 与受管容器清单（含 `tracked` 标记）。
   - panel：`server/sandbox_admin.go` + `server/sandbox_router.go` 通过 `routingSandboxClient` 聚合本地 runner 与在线 worker runner，新增 `GET /api/sandbox/status`（system_admin）。
   - 前端：新增 `/system/sandbox` 管理页（总览卡、按 runner 分组、CPU/内存/PIDs 进度、筛选、8s 可见性轮询、重建/移除/Prune 与 409 暂停确认），并在 System 侧边栏加入口。
3. **任务级状态与受控操作（P1）**
   - runner：`POST /v1/tasks/{id}/sandbox/recreate` 经 `cleanupMu` 与 `killCaptured` 后移除 worker；可选清空 workspace（删除并重建任务目录并 `chown 10001`），默认保留 proxy、任务网络和 workspace。
   - panel：`GET /api/sandbox/tasks/{id}`（view，含 `mode`/`task_status`）、`POST .../recreate` 与 `DELETE /api/sandbox/tasks/{id}`（operate）。running 且无 `pause_task=true` 时返回 409；带 `pause_task=true` 时先走 `applyTaskControlWithCause(..., "pause", AbortPausedByUser)` 再执行，任务保持暂停需人工恢复。删除在路由 worker 离线时返回错误而不是假成功；无资源时幂等成功。
   - 前端：任务详情“执行”标签页底部新增 **Task sandbox** 卡片（按 `operate` 权限显示操作；`SUNCROW_SANDBOX=off` 时隐藏）。
4. **管理员批量清理（P1/P2）**
   - `POST /v1/sandbox/prune`（runner）与 `POST /api/sandbox/prune`（panel，system_admin，90s 超时）：panel 先按清单删除缺失/终态/非活跃任务的资源（显式跳过 running/queued/paused），再让每个 runner 清理 untracked、stopped 容器和容器孤儿网络；返回 `containers`/`networks`/`errors`，部分失败不吞错。
5. **未做/延后**
   - 运行时资源配额覆盖（11.4 第 5 项，P2）未实现，避免在缺少审计/回滚设计时开放安全或配额调整入口。
   - 未新增类似 ARTEX `blockSandboxAdminAccess` 的来源 IP 拒绝：Suncrow panel 不接入 per-task 内网/出口网络，且所有 `/api/sandbox/*` 仍要求登录会话与权限；如后续把 panel 暴露给沙箱网段，应再补来源拒绝。

**验证记录**

- Go：Linux（Go 1.26，`/tmp/suncrow-verify` 独立 worktree）上 `go build ./sandbox ./server ./cmd/suncrow-runner`、`go vet ./sandbox ./server ./cmd/suncrow-runner`、`go test ./sandbox -count=1`、`go test ./server -run TestRouting -count=1` 全部通过。新增 `sandbox/admin_test.go`（runner 管理接口、runner 标签过滤、stats 缓存、重建/清空 workspace、prune）与 `server/sandbox_admin_router_test.go`（panel 聚合、按任务过滤、重建/删除幂等、prune 跳过活跃/暂停任务）。
- 前端：`npx tsc --noEmit`、Biome 检查（新增/修改文件）、`node scripts/check-i18n.mjs`（5 套字典）、`NEXT_EXPORT=1 npx next build`（含 `/system/sandbox` 静态页）全部通过。
- 限制：当前环境没有真实 Docker daemon 与 PostgreSQL，未做 panel↔runner↔Docker 的端到端联调；Docker 行为由 `httptest` fake Docker API 覆盖，上线前建议在带 Docker 的环境跑一遍实际重建/清理回归。

## 12. 结语

对 Suncrow 而言，最划算的借鉴路线不是追随某个上游的全量功能，而是吸收它已经验证过的**工程约束**：

1. 让每条负向覆盖结论都绑定真实、任务内的证据；
2. 让 planner 的停滞/收口建议能看见信息增益、未测试维度和剩余工作；
3. 让已捕获流量产生确定性 lead，而不是让模型反复读原始流量；
4. 让模型/传输层的卡死、目标内容的平台口吻伪造、目标重复和预算耗尽都有确定性的边界；
5. 让大规模能力以 shadow/read-only/lead 的方式接入，永远不取代 Suncrow 现有的严格 provenance 和人工审批。
6. 先修正代码可控的 SDK 版本差：从 `BaaRai/Norma v0.4.13` 升到 `v0.4.14`，获得 hook fail-closed、PreToolUse 顺序安全、Skill 参数隔离和有界响应读取，再按实际模型接入 OpenAI content chunk 兼容层。

按 Phase 0 先落地小修复，再推进 passive traffic 和 typed observation/gain 模型，风险最低，也最能形成 Suncrow 自己的渗透方法论增量。

