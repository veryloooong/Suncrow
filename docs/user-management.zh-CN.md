# Suncrow 用户管理功能设计方案（v1）

状态：已实施；2026-12-16 更新当前实现说明
日期：2026-12-07  
范围：本地多用户、固定角色、服务端会话、用户管理界面、Microsoft Entra ID OIDC SSO
不包含：SAML / LDAP / SCIM、用户组、按公司数据隔离、个人访问令牌

### 当前实现状态（2026-12-16）

- 实际角色为 `viewer`、`operator`、`admin` 三个固定角色；`viewer` 只读，不能执行任务、扫描、审批或修改配置。
- `/system/users` 已包含用户列表、创建/启用/禁用、角色调整、密码重置、会话撤销、账户变更审计和登录审计。
- 用户列表支持游标分页、搜索和角色/状态过滤；账户变更与登录审计支持服务端分页及筛选。
- 账户变更与登录审计支持按当前筛选导出 CSV：沿用列表筛选条件，单次最多 10,000 条，超出时截断并通过 `X-SUNCROW-Audit-Truncated` 标记；导出单元格会转义表格公式前缀。
- 可选审计保留期由 `SUNCROW_USER_AUDIT_RETENTION_DAYS` 控制：未设置或 `0` 关闭；设置为 1–36,500 天时在启动时及此后每日清理超过该天数的 `auth.*` / `user.*` 审计，不影响任务、代理等其他审计记录。
- `Suncrow` 保留为内置 break-glass 本地账号，不可删除、不可降级，最后一个启用实例不可禁用。
- Microsoft Entra ID OIDC SSO 已作为可选能力实施：单租户、Authorization Code + PKCE、`state`/`nonce`/JWKS 校验、管理员预创建并显式绑定 Microsoft `oid`；不做 JIT 自动开通、邮箱/UPN 自动关联或 Entra 组到角色同步。
- `/login` 在 SSO 启用时显示 Microsoft 登录入口；回调通过 60 秒单次换票进入前端，不把 JWT 放进回调 URL。登录审计记录 `method=oidc` 与 `provider=microsoft`。
- 聊天桥接的 Allow/Block 审批必须绑定启用中的 Suncrow 用户，并在点击时校验 `ApproveTask`；未绑定、关联用户已禁用或无审批权限的聊天身份会被拒绝，且不会消耗审批按钮。`/system/chat-bridge` 可查看、绑定和解绑聊天身份；任务审批与目标锁定会记录审批人的用户 ID、用户名和聊天来源。
- 所有 SSE 长连接在建立、心跳和发送事件前都会重新校验服务端会话、用户启用状态、当前角色权限和强制改密状态；角色降级、禁用或会话撤销后，下一次复检即关闭连接。
- 会话请求节流更新 `last_seen_at`（最多每 5 分钟一次），服务启动时及每小时清理一次已过期会话；用户详情支持撤销该用户的全部活动会话。
- 用户页统计、审计详情和登录页 reducer 已拆分为可单测模块；`npm run test:reducers` 覆盖用户统计、审计视图与登录表单状态转换。
- `rotate-secrets` 在重加密密钥的同一事务内撤销所有活动 `user_sessions`，不再递增旧版 `auth.password_version`。
- 登录除按 IP 限流外，还按规范化用户名做有界渐进退避；连续失败达到阈值后返回 `429` 与 `Retry-After`，成功登录会清除该账号的失败状态。
- 本文中“v1 只有两角色”“v1 不提供 viewer”“SSO 尚未实施”等表述属于原始设计记录，当前行为以上述实现状态为准。

## 方案摘要

- 复用已有的 `users` / `user_sessions` 存储，把登录从 settings 中的单账号迁移到 `users` 表。
- 当前实现保留三个固定角色：`viewer`、`operator`、`admin`，一个用户一个角色；`viewer` 只读，operator 可以处理任务/会话内审批和任务级授权，admin 保留公司/全局策略、系统配置和用户管理。
- JWT 只携带用户 ID 和会话 ID，`user_sessions` 是会话有效性的唯一权威；支持退出、单会话撤销、禁用即踢出。
- 路由权限继续走现有注册表，但从“已登录”升级为能力位，默认拒绝；未完成全部路由标注前不开放非管理员账号。
- 管理端提供 `/system/users`：创建/禁用用户、分配角色、重置密码、查看/撤销会话、认证审计；个人端提供 `/profile`。
- v1 是共享工作区：角色限制“能做什么”，不做“只能看哪个客户”的数据隔离；如需客户只读账号，必须先做公司作用域。
- 迁移现有 `Suncrow` 密码和管理员身份，升级后旧会话失效、重新登录一次；单操作员部署保持可用。
- 本地账号始终可用；Microsoft Entra ID SSO 作为可选扩展，已复用 `users.source`、`user_identities` 和服务端会话实现。

### 本次调整

- 角色最终保留 `viewer`、`operator`、`admin` 三个：`viewer` 只读，operator 负责执行和任务级审批，admin 负责全局策略、系统配置和用户管理；不再引入第四种 `approver` 或 `guest` 角色。
- 用户保持“一个用户一个角色”，当前实现不建 `role_bindings`。
- operator 获得任务/会话作用域内的审批与授权能力；公司作用域、全局规则/豁免、系统配置仍只给 admin。
- 明确“任务作用域”和“公司/全局作用域”的边界：任务内的目标锁定、任务 scope、任务拦截规则归 operator；跨任务或全局的授权变更归 admin。
- 明确聊天桥接审批必须绑定 Suncrow 用户并检查 `ApproveTask`，不能再让任意聊天用户直接点同意。
- 确认 operator 可以拥有任务级持久授权（目标 pin、任务 scope、任务规则），但公司/全局授权仍归 admin。
- Microsoft Entra ID SSO 已作为可选扩展接入：单租户、管理员预创建并显式绑定 `oid`，不做 JIT 自动开通。
- 迁移拆成 `0048` 纯增量迁移和 `0049` 认证切换迁移，避免 PR1 单独部署时破坏旧登录。
- 权限矩阵、API 示例、用户界面和测试用例同步改为两角色、单角色模型。

## 1. 背景与现状

以下为 2026-12-07 设计时的单账号现状（现已完成多用户与 SSO 改造，保留作背景记录）：

- 登录用户名固定为 `Suncrow`，密码哈希保存在 `settings.auth.password_hash`，见 `server/auth.go`。
- 所有 JWT 的 `sub` 都是 `Suncrow`，有效期 7 天；密码修改通过全局 `auth.password_version` 让旧令牌失效。
- 约 270 个 API 路由都只要求“已登录”，没有“谁能做什么”的区别。
- 前端 `web/src/lib/auth.ts` 直接从 JWT 解析用户名，并硬编码 `role: "operator"`。
- 侧边栏和页面不按权限隐藏；`reset-password.sh`、`rotate-secrets` 仍直接操作 settings 中的旧密码字段。

仓库已经完成了两项关键铺垫：

1. `db/migrations/0029_users.sql` 已创建 `users`、`user_identities`、`user_sessions`，并预置 `Suncrow` 为 break-glass 本地账号，但明确说明“暂时没有任何代码读取这些表”。
2. `server/routes.go` 已经有带权限记录的路由注册表，`server/perm` 目前只有 `Public` / `Authenticated` 两档，并带有“未标注权限默认拒绝”的测试约束。

因此本次方案不另起一套账号体系，而是在现有表、存储层和路由注册表上继续实现。

## 2. 目标与非目标

### 2.1 目标

- 支持多个本地账号，用户名大小写不敏感且唯一。
- 管理员可以创建、禁用、启用用户，分配角色，重置密码，查看和撤销会话。
- 登录改为“用户名 + 密码”，使用服务端会话支持单会话撤销、退出登录和禁用即踢出。
- 固定角色 + 路由级权限：operator 负责执行、任务级审批与任务级授权，admin 负责公司/全局策略、系统配置和用户管理。
- 用户可查看自己的资料、角色和会话，修改密码，退出其他设备。
- 关键认证和用户生命周期操作写入现有 `audit_events`。
- 升级现有单账号部署时自动迁移旧密码，不锁死管理员；升级后只需重新登录一次。
- 保持单操作员安装可用：只有一个 `Suncrow` 管理员时，体验与现在基本一致。

### 2.2 非目标（v1 不做）

- SAML、LDAP/AD、SCIM 登录与自动开通；Microsoft Entra ID OIDC SSO 作为可选能力单独实现，不在本地账号路径中隐式启用。
- 用户组、角色继承、按公司/客户的数据隔离。
- 硬删除用户。v1 只禁用，保留审计、审批和历史归属。
- 邮件邀请、找回密码、邮件验证。管理员生成一次性临时密码，线下转交。
- 个人访问令牌（浏览器扩展、脚本）。
- 将 bearer token 迁移到 HttpOnly Cookie。该改造涉及 CSRF 和前后端传输重构，单独评估。
- 每个用户独立的任务工作区。v1 所有用户共享同一套任务、发现、资产和流量数据，角色只限制“能做什么”，不限制“能看到哪条数据”。

> 重要限制：如果“只读用户”需要作为外部客户账号使用，必须先实现按公司作用域的数据隔离；v1 不提供共享工作区的只读账号。

## 3. 关键设计决策

| 编号 | 决策 | 理由 |
| --- | --- | --- |
| D1 | `users` 表成为唯一账号来源，登录不再读取 `settings.auth.password_hash` | 避免同一密码存两份、修改后不一致 |
| D2 | `user_sessions` 是会话是否有效的唯一权威，JWT 只携带用户 ID 和会话 ID | 支持单会话撤销、禁用即踢出，不依赖全局密码版本 |
| D3 | 固定两角色 + 单角色字段，角色映射到能力集合 | operator 覆盖查看、执行、任务级审批与任务级授权；admin 覆盖公司/全局策略、系统与用户。避免多角色绑定和审批人角色带来的复杂度 |
| D4 | 路由权限继续由注册表声明，默认拒绝；取消 `Authenticated` 兜底 | 新增路由不会因为“只要登录”而意外获得高权限 |
| D5 | v1 使用共享工作区，不做按用户或按公司的数据隔离 | 数据隔离是独立的大工程，混入用户管理会让权限语义不完整 |
| D6 | 禁用代替删除 | 审批、审计和历史记录必须保留用户归属 |
| D7 | 升级后所有旧 JWT 失效，强制重新登录一次 | 旧令牌没有 `jti`，无法映射到服务端会话 |
| D8 | 管理员创建/重置用户时生成一次性临时密码，并强制下次登录修改 | 管理员不长期掌握他人密码，也不引入邮件基础设施 |
| D9 | 路由权限全部映射完成前，不开放非管理员账号创建 | 避免出现“已有 operator，但部分路由仍是登录即可访问”的窗口 |
| D10 | Microsoft Entra ID SSO 作为可选扩展，用 OIDC Authorization Code + PKCE 接入；不做 JIT | 本地账号、会话、权限和 break-glass 稳定后再做身份联邦；显式绑定 `oid`，避免邮箱/UPN 自动关联带来接管风险 |

## 4. 角色与权限模型

### 4.1 能力定义

权限在服务端使用位集合；一个用户只有一个角色，角色映射到一个能力集合。位集合让“任务内审批”和“策略/授权变更”可以分开检查。

| 能力 | 含义 |
| --- | --- |
| `Self` | 当前用户自己的资料、密码、会话；所有已登录用户默认拥有 |
| `View` | 只读业务数据：任务、发现、资产、公司、流量摘要、统计、报告 |
| `Operate` | 创建/启动/暂停/控制任务，聊天，浏览器控制，扫描作业，流量重放，归档任务 |
| `ApproveTask` | 任务/会话作用域内的审批与授权：一次性 `ask`、目标门/目标锁定（写入该任务或会话的 active `target_pin`）、任务级 scope、任务级拦截规则；operator 和 admin 持有 |
| `ApprovePolicy` | 跨任务/全局的授权边界：公司 scope、全局 allow/block 规则、全局豁免、资产授权、聊天桥接/通知凭据、系统安全策略；只有 admin 持有 |
| `Workspace` | 读取任务工作区文件 |
| `SystemAdmin` | 系统配置、LLM/密钥、Agent、MCP、技能、工具、命令执行、日志、LLM 录制、工作区写入、基础设施节点 |
| `UserAdmin` | 用户、角色、认证审计 |

### 4.2 固定角色

| 角色 | 能力 | 说明 |
| --- | --- | --- |
| `operator` 操作员 | `View + Operate + Workspace + ApproveTask` | 能运行和操控任务、聊天、使用共享浏览器、重放流量，并处理任务/会话内审批与任务级授权；不能修改公司 scope、全局规则/豁免或系统配置 |
| `admin` 管理员 | 全部，含 `ApproveTask + ApprovePolicy` | 包含策略审批、公司作用域、系统配置、密钥、代码执行面、用户管理 |

补充规则：

- 一个用户只有一个角色；v1 只有 `operator` ⊂ `admin` 两级，不需要多角色绑定。
- `operator` 可以批准当前任务/会话的单次 `ask`、目标锁定和目标门请求，让任务继续运行；这属于“操作确认”，不是双人复核。
- 目标批准会在该任务或会话写入 active `target_pin`，后续同一 `host:port` 不再询问；这是任务级持久授权，不是全局规则。
- `operator` 可以新增/删除当前任务的 scope、维护当前任务的拦截规则；不能新增/删除公司 scope、不能创建跨任务/全局 allow 规则、不能修改全局豁免或系统安全策略。
- `admin` 拥有全部能力，但仍建议在 UI 上明确显示其角色，避免“看不见的管理员”。
- `Suncrow` 是 break-glass 本地账号，必须保留 `admin` 角色；不能删除，不能在其是最后一个 break-glass 账号时禁用，也不能改成非 `admin` 角色。
- 任何时刻至少保留一个启用中的 `admin`，以及一个启用中的 break-glass 本地账号。
- 用户不能禁用自己；最后一个管理员不能把自己改成非 `admin` 角色，交接必须由另一名管理员完成。
- `tasks` 和 `conversations` 没有 owner 字段；共享工作区下任何 operator 都可以查看、控制、审批任何任务。按用户归属任务不是 v1 的能力。
- 如果未来需要“只看不操作”的账号或真正的双人复核，再分别增加 `viewer` 或 `approver`；v1 不提前承担这部分复杂度。

### 4.3 路由权限矩阵

下表是默认策略，落地时按路由族整体标注，再由路由注册表测试保证没有遗漏。

| 路由族 / 示例 | 最低能力 | 说明 |
| --- | --- | --- |
| `GET /api/tasks*`、`GET /api/exploration/*`、`GET /api/findings*`、`GET /api/assets*`、`GET /api/companies*`、`GET /api/stats`、`GET /api/report*` | `View` | 业务只读面 |
| `POST/PATCH/DELETE /api/exploration/findings*`、`POST/PATCH/DELETE /api/assets*` | `Operate` | 发现状态/复测、资产增删改属于执行面 |
| `GET /api/traffic*` 的摘要、列表 | `View` | 原始报文、响应体、重放另算 |
| `GET /api/skill-gaps`、`GET /api/task-categories`、`GET /api/task-templates` | `View` | 任务辅助数据只读 |
| `POST /api/tasks*`、`PATCH /api/tasks/{id}`、任务控制/目标/约束/提示词等普通写操作 | `Operate` | 运行和操控；审批类动作见下一行 |
| `POST/PATCH/DELETE /api/task-categories*`、`/api/task-templates*`、`POST /api/tasks/category/batch` | `Operate` | 任务分类和模板是执行辅助数据 |
| `POST /api/companies`、`DELETE /api/companies/{id}`、`POST /api/companies/reattribute` | `SystemAdmin` | 公司是客户/授权边界的载体，创建、删除和资产重归属不放给 operator |
| `POST /api/companies/{id}/scope` | `ApprovePolicy` | 公司 scope 会扩大跨任务授权，仅 admin |
| `POST/DELETE /api/tasks/{id}/scope*`、`/api/tasks/{id}/intercept-rules*` | `ApproveTask` | 任务级授权：只影响当前任务，operator 可以管理 |
| `GET /api/tasks/{id}/target-pins`、`POST /api/tasks/{id}/target-pins/{pid}/revoke`、会话同族接口 | `ApproveTask` | 目标 pin 是任务级持久授权；operator 可查看和撤销 |
| `/api/chat*`、`/api/conversations*`、`/api/side-questions*`、`/api/triggers*` | `Operate` | 聊天内容和会话可能包含敏感数据，只对 operator/admin 开放 |
| `/api/browser*` | `Operate` | 共享浏览器控制 |
| 流量原文、`/api/traffic/replay*` | `Operate` | 查看/重放原始流量 |
| `POST /api/traffic/ingest`、`POST /api/traffic/import/har`、`GET /api/traffic/export/har` | `Operate` | 采集、导入和导出属于执行面；批量删除见下一行 |
| `DELETE /api/traffic`、`DELETE /api/traffic/hosts` | `Operate` | 删除单条/单主机流量属于日常清理 |
| `DELETE /api/traffic/all` | `SystemAdmin` | 全局清空流量是破坏性操作 |
| 流量改写、篡改钩子、资产拦截规则管理（`/api/asset-intercept/rules*`） | `SystemAdmin` | 会放松流量/资产安全门 |
| `/api/intercept/pending*` 的列表、详情、单次 decide/batch、目标锁定审批、任务级目标门 | `ApproveTask` | operator/admin 可处理，让当前任务继续 |
| `/api/intercept/always-allow`、全局拦截规则 `/api/intercept/rules*`、`/api/intercept/tool-config`、`/api/intercept/judge`、全局豁免、公司 scope、资产授权 | `ApprovePolicy` | 会改变跨任务/全局授权边界，仅 admin |
| 审批历史、审批记录页面 | `ApproveTask` | 共享工作区下 operator 可查看全部任务审批，不只自己处理过的 |
| `/api/scan/jobs*`、`/api/scan/schedules*`、`/api/scan/workflows*` 的创建与控制 | `Operate` | 扫描执行面 |
| `GET /api/scan/jobs*`、`/api/scan/schedules*`、`/api/scan/workflows*` | `View` | 扫描结果和计划只读 |
| `GET /api/scan/nodes*` | `Operate` | 节点信息属于基础设施运行态 |
| 扫描节点注册令牌、节点维护/停用/下线、代理节点注册令牌 | `SystemAdmin` | 基础设施凭据 |
| `/api/proxy/*` 的节点/覆盖查看 | `Operate` | 代理基础设施只读 |
| `/api/proxy/*` 的节点变更、注册/轮换令牌、`/api/proxy/reachability/probe` | `SystemAdmin` | 代理基础设施写入和主动探测 |
| `/api/workspace/list`、`/api/workspace/read` | `Workspace` | 操作员可读任务文件 |
| `/api/workspace/write`、`/api/workspace/upload`、`/api/workspace/delete`、`/api/workspace/download` | `SystemAdmin` | 写入和批量导出属于高敏感操作 |
| `/api/llm*`、`/api/agents*`、`/api/mcp*`、`/api/skills*`、`/api/tools*`、`/api/settings*`、`/api/commands*`、`/api/logs*`、`/api/llm-records*` | `SystemAdmin` | 密钥、代码执行面、系统日志 |
| `/api/asset-sources/*`、`/api/sync/*`、`/api/notify/*`、`/api/chat-bridges/*` | `SystemAdmin` | 外部数据源、通知和桥接凭据 |
| `GET/POST/DELETE /api/tasks/{id}/credentials*` | `Operate` | 任务凭据是执行所需；共享工作区下 operator 能看到任务凭据，见 9.4 |
| `/api/task-archives*` 的列表/详情 | `View` | 归档只读 |
| 归档恢复、归档删除 | `SystemAdmin` | 恢复会写回文件 |
| `/api/admin/users*`、`/api/admin/audit*` | `UserAdmin` | 用户和认证审计 |
| `/api/auth/me`、`PATCH /api/auth/me`、`/api/auth/logout`、`/api/auth/change-password`、`/api/auth/sessions*` | `Self` | 所有已登录用户 |

以下现有路由也必须显式归类，PR3 不能因为当前是 `Authenticated` 就保留“登录即可”：

- `GET /api/audit`、`POST /api/gc`、`/api/visibility/*`、`/api/proxy-pool*`：`SystemAdmin`。
- `GET /api/target-gate/posture`：`View`；`GET/PUT /api/target-gate/exemptions*` 和豁免历史：`ApprovePolicy`。
- `/api/intercept/judge*`：`ApprovePolicy`。
- `/api/traffic/hooks*`、`/api/traffic/rewrite-rules*`、`/api/asset-intercept/rules*`：`SystemAdmin`。
- `GET /api/scan/templates*`、`GET /api/scan/engine-packs*`：`View`；对应写操作：`Operate`。
- `/api/scan/import*`、`GET /api/scan/artifacts/*/download`：`Operate`。
- `/api/llm/profiles*`、`/api/llm/*`、`/api/agents*`、`/api/tools*`、`/api/mcp*`、`/api/skills*`：`SystemAdmin`。

`POST /api/auth/change-password` 必须从当前的 `Public` 改为 `Self`；它仍然在处理器内校验旧密码，但不能再绕过路由权限层。

实施时有两个容易混淆的点：

1. **“打开任务查看”不等于“设为全局活动任务”**。当前 `POST /api/active` 会切换全局活动任务并可能恢复引擎，应归为 `Operate`。只读查看应使用 `GET /api/tasks/{id}` 或客户端本地选择，不应为了浏览调用 `POST /api/active`。
2. **活动任务和全局 LLM 配置在 v1 仍是共享状态**。操作员切换活动任务会影响其他用户看到的默认任务；管理员修改 LLM 配置对所有人生效。UI 需要明确标注“共享”，不要伪装成个人状态。

### 4.4 审批可用性与任务推进

两角色模型下，`operator` 可以处理任务/会话内的审批和任务级授权，所以正常任务不会因为“没人能点同意”而卡死。边界是：

- 未命中 `ask`、目标门也未触发时，`operator` 直接推进任务。
- 命中 `ask` 或任务级目标门时，`operator` 可以批准/拒绝这一次请求，任务继续或改道。这属于操作确认，审批记录仍写入操作者。
- 目标请求批准后会写入 active `target_pin`：同一任务/会话的同一 `host:port` 后续不再询问。pin 可查看、可撤销，作用域仅限当前任务/会话，不是全局豁免。
- 任务级 scope 和任务级拦截规则也属于任务级授权：operator 可以新增/删除，让当前任务在 `SUNCROW_SANDBOX=required` 下继续出网；公司 scope 和全局规则仍归 admin。
- 阻塞仍有超时：目标门默认等待 300 秒；`ask` 规则按规则配置，常见默认是 600 秒。超时后按规则动作执行，通常是拒绝。
- 跨任务/全局的永久 `allow` 规则、公司 scope、全局豁免、资产授权属于 `ApprovePolicy`，只有 admin 能操作；`operator` 点击这些入口返回 403。
- 目标门对有 scope 的任务默认开启，无 scope 的任务默认关闭；关闭目标门不等于安全，沙箱和规则仍然生效。

这样设计的含义：

1. operator 对当前任务有“放行一次”和“任务级持久授权”的能力，任务能连续运行，不必等 admin 在线。
2. operator 不能把一次放行变成跨任务/全局规则，也不能扩大公司授权范围；这些仍由 admin 控制。
3. UI 要区分“本次允许”“当前任务始终允许”和“全局始终允许”：前两者 operator 可见，全局只给 admin；审批记录要显示作用域和是单次批准还是任务级/全局策略变更。
4. 如果合规要求双人复核，operator 的审批不能算独立复核，应再增加 `approver` 角色并恢复多角色绑定。v1 不默认承担这部分复杂度。

### 4.5 服务端执行方式

1. `server/perm/perm.go` 从 `uint8` 枚举扩展为位集合常量，新增 `Self`、`View`、`Operate`、`ApproveTask`、`ApprovePolicy`、`Workspace`、`SystemAdmin`、`UserAdmin`。
2. 新增 `server/principal.go`：
   - `Principal{UserID, Username, DisplayName, Role, Perms, SessionID, MustChangePassword}`。
   - 通过请求 context 传递，处理器不再重复解析 token。
3. `requireAuth` 改为：
   - 解析 JWT，要求 `sub`、`jti` 存在；
   - 用一条 join 查询读取 `user_sessions` + `users`，要求会话未撤销、未过期、用户未禁用，且会话 `user_id` 与 `sub` 一致；
   - 同时取出 `username`、`display_name`、`role`、`must_change_password`，按角色映射计算权限集合，注入 context；
   - 可选地节流更新 `last_seen_at`，最多每 5 分钟写一次。
4. `requirePerm` 只检查 context 中的权限集合；没有 principal 返回 401，权限不足返回 403。
5. 公开路径改为**精确白名单**：
   - `GET /api/auth/status`
   - `POST /api/auth/init`
   - `POST /api/auth/login`
   - `GET /api/health`、`GET /api/ready`
   - `/api/scan-node/v1/*`（沿用节点自己的鉴权）

   不能再按 `/api/auth/` 前缀整体放行，否则以后新增的 `/api/auth/*` 路由会绕过登录。需要增加测试：除精确白名单外，任何 `/api/auth/*` 路由都不得标记为 `Public`。

6. 角色不写进 JWT。JWT 中的角色会在降权后继续有效，破坏“角色修改立即生效”。每次请求按数据库 `users.role` 计算权限。
7. SSE 连接在建立时校验一次，并在心跳/重连检查中重新校验**服务端会话、用户状态和当前路由权限**，不能只验证 JWT 签名。需要覆盖全部长连接：
   - `GET /api/browser/stream`（20 秒 ping）
   - `GET /api/logs/stream`（20 秒 ping）
   - `GET /api/exploration/activity/stream`（20 秒 ping）
   - `GET /api/side-questions/{id}/events`（15 秒 heartbeat，250ms 轮询）

   建议抽一个 `streamPrincipal(r, tok, requiredPerm)` 辅助函数，心跳和每条事件发送前都调用；用户被禁用、会话被撤销或角色被降级后，下一次检查立即关闭流。现有浏览器/日志/活动/旁观问题流都只调用了 `sessionOK`，必须逐一替换。
8. 401 和 403 语义保持区分：
   - 401：会话无效、过期、被撤销或用户被禁用；前端清除本地 token 并跳转登录。
   - 403：会话有效但权限不足；前端保留会话，显示“没有权限”而不是退出登录。
   - 需要强制改密时返回 403 + `code: "password_change_required"`，前端跳转到改密页，不清除 token。现有 `writeErr` 只返回 `{error}`，需要新增 `writeErrCode` 或在错误体里增加 `code` 字段，并让 `apiFetch` 解析它。

9. 审批归属辅助函数 `s.approver(r)`（函数名保留）不再返回 JWT 的固定 subject，而是返回当前 `Principal.Username`；审批写入时同时记录数值用户 ID。`intercept.Decide` 当前只接收 `approver string`，需要扩展为接收 `{UserID, Username, Source}` 或新增 `DecideWithActor`，否则 `decided_by_user_id` 无法落库。

## 5. 数据模型

复用 `0029_users.sql` 已创建的表，不重复建账号表。

### 5.1 `users`

已有字段继续使用：

- `id`、`username`、`display_name`、`email`
- `password_hash`：本地账号的 bcrypt 哈希；SSO-only 账号为 NULL
- `source`：v1 固定 `local`
- `is_break_glass`：只允许本地账号
- `disabled_at`、`created_at`、`updated_at`、`last_login_at`

新增字段：

| 字段 | 类型 | 用途 |
| --- | --- | --- |
| `role` | `TEXT NOT NULL DEFAULT 'operator'` | 唯一角色：`operator`、`admin` |
| `must_change_password` | `BOOLEAN NOT NULL DEFAULT FALSE` | 管理员创建/重置后强制改密 |
| `password_changed_at` | `TIMESTAMPTZ` | 密码变更时间，供 UI 和审计使用 |
| `created_by` | `BIGINT REFERENCES users(id) ON DELETE SET NULL` | 哪个管理员创建了该账号 |

约束：

```sql
ALTER TABLE users ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT 'operator';
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_valid;
ALTER TABLE users ADD CONSTRAINT users_role_valid
    CHECK (role IN ('operator', 'admin'));

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_must_change_has_password;
ALTER TABLE users ADD CONSTRAINT users_must_change_has_password
    CHECK (NOT must_change_password OR password_hash IS NOT NULL);

```

“break-glass 必须是 admin”由 store 的 `SetUserRole` / `DisableUser` 检查，不额外加数据库 CHECK：历史迁移重放时 `0029` 会先以默认角色插入 `Suncrow`，数据库级约束会让旧迁移无法重复执行。

`db/users.go` 同步扩展：`User` 和 `userCols` 增加 `role`，`CreateUser` 接收角色（空值默认 `operator`），并新增 `SetUserRole`、按角色过滤的用户列表查询。

用户名在写入和查询前统一做 `TrimSpace` + Unicode NFC 规范化（`golang.org/x/text/unicode/norm` 已在依赖中），再按 `lower(username)` 做唯一性和登录匹配。`0029_users.sql` 里的 NFC TODO 在本次实现中关闭；更复杂的同形字/易混淆字符检测仍留给 SSO/LDAP 阶段。

### 5.2 为什么 v1 不建 `role_bindings`

- 两个角色已经是层级关系：`operator` ⊂ `admin`，一个用户不需要同时绑定多个角色。
- 单角色字段让创建/编辑用户、最后一个管理员保护、列表过滤和权限测试都更简单。
- 任务/会话级审批 `ApproveTask` 映射给 `operator` 和 `admin`；跨任务/全局策略 `ApprovePolicy` 只映射给 `admin`。未来增加 `approver` 时，可以先扩展角色枚举，再按需引入多角色绑定。
- 未来做公司作用域时，再新增 `role_bindings(user_id, role, company_id)`，并同时实现所有列表/详情接口的过滤；不能只加字段不执行过滤。

角色到能力的映射固定在服务端代码中：

```text
operator -> Self + View + Operate + Workspace + ApproveTask
admin    -> Self + View + Operate + ApproveTask + ApprovePolicy + Workspace + SystemAdmin + UserAdmin
```

### 5.3 审计与审批归属

`audit_events` 已存在，补一个数值用户 ID：

```sql
ALTER TABLE audit_events
    ADD COLUMN IF NOT EXISTS actor_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_audit_events_actor_user
    ON audit_events (actor_user_id, occurred_at DESC, id DESC);
```

写入时保留现有 `actor_id = username` 以兼容已有查询，同时写 `actor_user_id`；`actor_type` 继续用 `user` / `system` / `agent`。

审批记录目前有两套字段，不能混用：

- `intercept_pending.decided_by` 是**决策者类别**（`human` / `rule` / `model` / `system`），不是用户名；现有 `ResolveInterceptBy` 会校验这四个值，审批人文本在 `audit->>'approver'`。
- `target_pins.decided_by` 是**审批人文本**，当前写的是 token subject；新实现改为 Principal 用户名。

补数值归属：

```sql
ALTER TABLE intercept_pending
    ADD COLUMN IF NOT EXISTS decided_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE target_pins
    ADD COLUMN IF NOT EXISTS decided_by_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_intercept_pending_decided_by_user
    ON intercept_pending (decided_by_user_id, decided_at DESC);
CREATE INDEX IF NOT EXISTS idx_target_pins_decided_by_user
    ON target_pins (decided_by_user_id, created_at DESC);
```

新审批的写入规则：

- `intercept_pending.decided_by` 继续写 `human`，不要改成用户名；`audit.approver` 写 `Principal.Username`，并新增 `decided_by_user_id = Principal.UserID`。
- `target_pins.decided_by` 写 `Principal.Username`，并新增 `decided_by_user_id = Principal.UserID`。
- 历史行保持原样，不回填无法证明的归属。目标请求批准会写 active `target_pins`；审批历史 UI 要显示“任务级持久授权”，不要显示成“一次性”。

### 5.4 聊天桥接审批身份

聊天桥接（Telegram 等）当前的 `allowed_users` 只是聊天平台用户 ID，和 Suncrow 用户没有映射；`bridgeApprovalPress` 只检查聊天 allowlist，任何被允许的聊天用户都能点 Allow/Block，完全不经过 `ApproveTask`。这是多用户化后的审批绕过，必须补映射。

新增映射表：

```sql
CREATE TABLE IF NOT EXISTS chat_bridge_user_links (
    kind         TEXT NOT NULL,
    chat_user_id TEXT NOT NULL,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    linked_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, chat_user_id)
);

CREATE INDEX IF NOT EXISTS idx_chat_bridge_user_links_user
    ON chat_bridge_user_links (user_id);
```

规则：

- `allowed_users` 仍控制“谁能使用 bot”；`chat_bridge_user_links` 控制“谁的审批算数”。两者都满足才能点按钮。
- 审批按下时必须查到映射用户，且该用户启用、拥有 `ApproveTask`；否则拒绝并提示“请在 Suncrow 中让管理员绑定你的聊天账号”。
- 聊天桥接只允许任务/会话级 Allow/Block，不提供 `always-allow`、全局豁免、公司 scope 等 `ApprovePolicy` 操作。
- 通过聊天批准目标请求同样会写 active `target_pin`，因此也必须走上面的用户绑定和 `ApproveTask` 检查。
- `target_pins.decided_by` / `audit.approver` 记录 `username`，同时写 `decided_by_user_id`，审计来源写 `chat:<kind>:<chat_id>`；不要把聊天用户 ID 当成 Suncrow 用户名。
- 升级后已有聊天桥接没有映射，按钮审批会暂停，直到 admin 在 `/system/notify` 的“聊天机器人” Tab 完成绑定（旧 `/system/chat-bridge` 入口仍可用）。这是有意的安全默认值，需写入升级说明。

### 5.5 迁移与回填

迁移拆成两步，保证 PR1 单独部署时行为完全不变：

- `db/migrations/0048_user_management.sql`（PR1，纯增量）：添加上述字段、约束、审计索引和 `chat_bridge_user_links` 表；确保 `Suncrow` 存在；把所有现有用户回填为 `admin`；强制 `Suncrow` 为 `is_break_glass = TRUE`、`role = 'admin'`。**不复制、不删除 `settings.auth.password_hash`。**
- `db/migrations/0049_auth_users_cutover.sql`（PR2，与认证代码同版本）：重新读取当前 `settings.auth.password_hash` 并复制到 `Suncrow.password_hash`，然后删除旧 settings 键。这样即使 PR1 与 PR2 之间改过密码，也不会把旧哈希带到 `users` 表。

当前最新迁移是 `0047_egress_reservations.sql`，因此新迁移从 `0048` 开始，不能再使用 `0046`。

回填示意：

```sql
-- 0048_user_management.sql（PR1）：只加结构、补角色，不改认证数据
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM settings WHERE key = 'auth.roles_backfilled_v1') THEN
    UPDATE users SET role = 'admin', updated_at = now();
    INSERT INTO settings (key, value) VALUES ('auth.roles_backfilled_v1', '1')
    ON CONFLICT (key) DO NOTHING;
  END IF;
END $$;

UPDATE users SET role = 'admin', updated_at = now()
WHERE is_break_glass AND role <> 'admin';

-- 0049_auth_users_cutover.sql（PR2）：与新认证代码同一版本上线
UPDATE users u
SET password_hash = s.value,
    password_changed_at = now(),
    updated_at = now()
FROM settings s
WHERE s.key = 'auth.password_hash'
  AND s.value <> ''
  AND lower(u.username) = 'suncrow';

UPDATE users
SET is_break_glass = TRUE, role = 'admin', updated_at = now()
WHERE lower(username) = 'suncrow';

DELETE FROM settings
WHERE key IN ('auth.password_hash', 'auth.password_version');

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM users WHERE role = 'admin' AND disabled_at IS NULL
  ) THEN
    RAISE EXCEPTION 'auth users cutover: no enabled admin; run reset-password.sh --account Suncrow';
  END IF;
END $$;
```

**原来的 `Suncrow` 管理员账号迁移结果：**

| 字段 | `0048` 后（PR1） | `0049` 后（PR2） |
| --- | --- | --- |
| `username` | 保持 `Suncrow` | 保持 `Suncrow` |
| `role` | `admin` | `admin` |
| `is_break_glass` | `TRUE` | `TRUE` |
| `password_hash` | 不修改；settings 仍是唯一登录来源 | 复制最新的 settings 哈希；无 settings 键但用户行已有值时保留；两者都没有时为 `NULL`，继续走 setup 流程 |
| `password_changed_at` | 不修改 | 复制哈希时设为 `now()` |
| `must_change_password` | `FALSE`（不修改） | `FALSE`（原密码可继续用） |
| `disabled_at` | 不主动修改 | 不主动修改 |

迁移后必须校验：

```sql
-- 0048 后：settings 密码仍在，旧登录行为不变
SELECT key FROM settings WHERE key = 'auth.password_hash';

-- 0049 后：至少一个启用中的 admin，否则升级后无人能管理
SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL;

-- 0049 后：原账号应是 break-glass admin，且密码哈希存在（除非本来就是新库 setup）
SELECT username, role, is_break_glass, password_hash IS NOT NULL
FROM users WHERE lower(username) = 'suncrow';

-- 0049 后：旧 settings 键必须已删除
SELECT key FROM settings WHERE key IN ('auth.password_hash', 'auth.password_version');
```

`0049` 末尾必须加硬性守卫：没有启用的 admin 时直接失败，整个迁移事务回滚，不能带着“无人可登录”的状态启动。

```sql
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM users WHERE role = 'admin' AND disabled_at IS NULL
  ) THEN
    RAISE EXCEPTION 'auth users cutover: no enabled admin; run reset-password.sh --account Suncrow';
  END IF;
END $$;
```

迁移要求：

- `0048` 是纯增量迁移，可单独部署；此时旧二进制继续读 settings，登录行为不变，也可以直接回滚代码。
- `0049` 与新认证代码必须同一版本上线；旧 JWT 没有 `jti`，切换后一律失效，升级说明中明确“需要重新登录一次”。
- `0049` 是前向的。回滚旧二进制时，旧代码找不到 `auth.password_hash` 会进入未初始化流程，因此**不支持原地回滚**；回滚应恢复升级前数据库备份。
- `db/users.go` 增加事务级操作：创建用户并设置角色、修改角色并检查最后一个管理员、禁用用户并撤销会话、重置密码并撤销会话。
- 最后一个管理员和最后一个 break-glass 的检查必须在事务内用行锁完成，避免两个并发请求各移除一个管理员。

## 6. 认证与会话

### 6.1 登录流程

`POST /api/auth/login`：

1. 按 IP 和用户名分别限流；用户名不存在时也用固定 dummy bcrypt 哈希做一次比较，避免通过响应时间枚举账号。
2. 按 `lower(username)` 查询 `users`。
3. 用户不存在、密码错误、无本地密码统一返回 `401 Incorrect username or password`。
4. 密码正确但用户已禁用，返回 `403 Account disabled`；只有已经知道正确密码的人才能看到这个区别。
5. 成功后在同一事务/原子语句中：
   - 重新确认用户未禁用且密码哈希仍是刚才验证的那一个；
   - 创建 `user_sessions` 行，`id` 为随机 `jti`；
   - 更新 `last_login_at`；
   - 签发 JWT。
6. 返回：

```json
{
  "token": "…",
  "expires_at": "2026-12-07T10:00:00Z",
  "user": {
    "id": 1,
    "username": "Suncrow",
    "display_name": "Suncrow",
    "email": "",
    "role": "admin",
    "is_break_glass": true
  },
  "must_change_password": false
}
```

### 6.2 JWT

```json
{
  "iss": "suncrow",
  "aud": ["suncrow-api"],
  "sub": "1",
  "jti": "32-byte-random-hex",
  "iat": 1790000000,
  "exp": 1790086400
}
```

- 只接受 HS256，继续校验 `iss` / `aud`。
- `sub` 是用户 ID 的十进制字符串，不再是固定用户名。
- `jti` 必须存在于 `user_sessions`，且会话有效。
- 不在 token 中放角色、权限、密码版本。

### 6.3 会话有效期

- 默认 24 小时；登录页提供“7 天内保持登录”选项，勾选后 7 天。
- 会话以 `user_sessions.expires_at` 为准；每次请求同时满足 JWT 未过期和会话行有效。
- `last_seen_at` 最多每 5 分钟更新一次，避免每个请求都写库。
- v1 每个已认证请求做一次按主键的 `user_sessions JOIN users` 查询，不做内存会话/权限缓存；这样降权、禁用、撤销立即生效，语义最简单。上线后看 p95；如确实需要缓存，再加短 TTL 并在禁用、撤会话、改角色时显式失效，不能只靠 TTL。
- 后台每小时清理一次过期会话（复用 `DeleteExpiredSessions`），撤销但未过期的行保留到过期，便于审计。
- 删除服务端的 `pwdVersion` / `pwdState` 缓存和 `auth.password_version`。会话查询失败返回 503 并拒绝请求，不能把数据库故障当成“无需密码”或“会话有效”。
- 公共 `/api/health` 目前对带 token 的请求调用 `sessionOK` 返回版本信息；改为服务端会话查询后，未认证请求不应触发额外会话查询，避免用随机 token 打公共端点放大数据库负载。

### 6.4 退出、改密、重置

- `POST /api/auth/logout`：撤销当前 `jti`，返回 204；前端无论请求成功与否都清除本地 token。
- `POST /api/auth/change-password`：
  - 需要当前密码；
  - 更新 `password_hash`、`password_changed_at`，清除 `must_change_password`；
  - 撤销**当前会话以外的所有会话**，当前会话继续有效，保持现有前端契约；
  - 写入审计 `auth.password.change`。
- 管理员重置密码：
  - 生成 20 位随机临时密码，满足现有 12 字符下限和 bcrypt 72 字节上限；
  - 更新哈希，设置 `must_change_password = TRUE`；
  - 撤销该用户全部会话；
  - 临时密码只在响应中返回一次，写入 `Cache-Control: no-store`，绝不写日志或审计 before/after。
- `reset-password.sh` 增加 `--account <username>`，默认仍为 `Suncrow`；直接更新 `users` 表并撤销会话。注意现有 `-U/--user` 已经是数据库用户参数，不能复用；目标账号必须用 `--account`。脚本重置时更新 `password_hash` 和 `password_changed_at`，默认设置 `must_change_password = FALSE`，便于 break-glass 恢复；提供 `--force-change` 选项置为 `TRUE`。更新 users 表后不需要重启进程，下一次请求即按新哈希/撤销状态生效。
- `scripts/rotate-secrets.sh` 和 `cmd/suncrow -rotate-secrets` 不再递增 settings 版本，改为撤销所有 `user_sessions`；JWT 签名密钥轮换本身也会让旧 token 失效。

### 6.5 首次初始化

- `GET /api/auth/status` 返回 `initialized`：只要任意本地账号已有密码即为 true；数据库错误仍返回 503，不能把故障当成“未初始化”。
- `POST /api/auth/init` 仅在没有任何本地密码、且 `Suncrow` 是启用中的 break-glass 本地账号时可用，仍需一次性 setup token；它原子地给 `Suncrow` 写入密码、清除 `must_change_password`，创建管理员会话并返回 token。禁用或非 break-glass 的 `Suncrow` 返回 403/409，不能通过初始化重新启用。
- 并发初始化用 `UPDATE ... WHERE password_hash IS NULL RETURNING` 决定唯一赢家，避免两个请求都设置密码。
- 初始化成功后清除内存中的 setup token。

### 6.6 强制改密拦截

`must_change_password = TRUE` 的会话只能访问：

- `GET /api/auth/me`
- `POST /api/auth/logout`
- `POST /api/auth/change-password`
- `GET/DELETE /api/auth/sessions*`

其他 API 返回 403 + `code: "password_change_required"`。前端登录后看到该状态直接进入改密页；即使有人直接调用 API 也无法绕过。

## 7. API 设计

### 7.1 认证与自助接口

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/auth/status` | Public | 是否已初始化；不返回用户名列表 |
| `POST` | `/api/auth/init` | Public | 首次设置密码，要求 setup token |
| `POST` | `/api/auth/login` | Public | 用户名 + 密码 + 可选 remember |
| `GET` | `/api/auth/me` | Self | 当前用户、角色、能力、会话、是否需改密 |
| `PATCH` | `/api/auth/me` | Self | 修改自己的显示名、邮箱；不能改用户名或角色 |
| `POST` | `/api/auth/logout` | Self | 撤销当前会话 |
| `POST` | `/api/auth/change-password` | Self | 校验旧密码，撤销其他会话 |
| `GET` | `/api/auth/sessions` | Self | 自己的活动会话 |
| `DELETE` | `/api/auth/sessions/{id}` | Self | 撤销自己的指定会话 |
| `POST` | `/api/auth/sessions/revoke-others` | Self | 退出其他设备 |
| `POST` | `/api/auth/sessions/revoke-all` | Self | 退出所有设备，包括当前会话；前端随后清除 token |

`/api/auth/me` 示例：

```json
{
  "user": {
    "id": 2,
    "username": "alice",
    "display_name": "Alice",
    "email": "alice@example.com",
    "role": "operator",
    "is_break_glass": false
  },
  "permissions": ["self", "view", "operate", "workspace", "approve_task"],
  "session": {
    "id": "…",
    "created_at": "2026-12-06T02:00:00Z",
    "expires_at": "2026-12-07T02:00:00Z",
    "current": true
  },
  "must_change_password": false
}
```

### 7.2 管理接口

全部要求 `UserAdmin`，并写入用户审计。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/admin/users?query=&role=&status=&limit=&cursor=` | 分页列表，含角色、状态、最后登录、活动会话数 |
| `POST` | `/api/admin/users` | 创建本地用户，返回一次性临时密码 |
| `GET` | `/api/admin/users/{id}` | 用户详情：角色、状态、创建者、最后登录、活动会话数 |
| `PATCH` | `/api/admin/users/{id}` | 修改显示名、邮箱、角色；不能改用户名 |
| `POST` | `/api/admin/users/{id}/disable` | 禁用并撤销其全部会话 |
| `POST` | `/api/admin/users/{id}/enable` | 启用，不自动恢复会话 |
| `POST` | `/api/admin/users/{id}/reset-password` | 生成临时密码，强制改密并撤销会话 |
| `GET` | `/api/admin/users/{id}/sessions` | 查看该用户活动会话 |
| `DELETE` | `/api/admin/users/{id}/sessions/{sid}` | 撤销该用户的指定会话 |
| `POST` | `/api/admin/users/{id}/sessions/revoke-all` | 撤销该用户全部会话 |
| `GET` | `/api/admin/audit?action=&actor=&target=&before=&limit=` | 认证/用户生命周期审计 |
| `GET` | `/api/admin/audit/export?scope=&action=&actor=&target=&query=&before=&cursor=` | 按筛选导出账户变更/认证审计 CSV，最多 10,000 条 |
| `GET` | `/api/admin/auth-audit/export?query=&ip=&result=&since=&before=&cursor=` | 按筛选导出登录审计 CSV，最多 10,000 条 |

### 7.3 聊天桥接身份映射接口

这些接口要求 `SystemAdmin`（不是 `UserAdmin`），因为会改变外部聊天身份和审批归属：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/chat-bridges/{kind}/links` | 列出当前 allowlist 中的聊天用户、绑定状态和绑定的 Suncrow 用户 |
| `PUT` | `/api/chat-bridges/{kind}/links/{chat_user_id}` | 绑定到指定 `user_id`；目标用户必须启用 |
| `DELETE` | `/api/chat-bridges/{kind}/links/{chat_user_id}` | 解除绑定；之后的审批按钮一律拒绝 |

创建用户示例：

```http
POST /api/admin/users
Content-Type: application/json

{
  "username": "alice",
  "display_name": "Alice",
  "email": "alice@example.com",
  "role": "operator"
}
```

```json
{
  "user": {
    "id": 2,
    "username": "alice",
    "display_name": "Alice",
    "role": "operator",
    "disabled_at": null
  },
  "temporary_password": "K7m...",
  "must_change_password": true
}
```

错误语义：

| 状态码 | 场景 |
| --- | --- |
| 400 | 字段非法、角色为空、密码不符合策略 |
| 401 | 未登录、会话过期/撤销、密码错误 |
| 403 | 权限不足、账号禁用、强制改密 |
| 404 | 用户或会话不存在 |
| 409 | 用户名冲突、最后一个管理员、break-glass 保护、并发修改冲突 |
| 429 | 登录或改密限流 |
| 503 | 数据库不可用；前端显示服务异常，不按退出登录处理 |

## 8. 前端设计

### 8.1 登录与身份上下文

- 登录页从“只输入密码”改为“用户名 + 密码”，保留密码显隐、回车提交、条款确认。
- 记住上次用户名（仅用户名），不记住密码。
- 增加“7 天内保持登录”复选框，默认不勾选。
- `auth.setToken` 写路由守卫 cookie `suncrow_token` 时，`max-age` 要与本次会话有效期一致（24 小时或 7 天），不要固定 7 天；否则会话过期后 cookie 还在，页面会先进入主界面再被 API 401 弹回登录。
- 登录失败时区分两类提示：普通失败统一显示“用户名或密码错误”；密码正确但账号禁用时显示“账号已被管理员禁用”，不要显示成密码错误。
- 登录成功后根据 `must_change_password` 跳转：
  - false：`/function/tasks`
  - true：`/profile?required=1`
- 新增 `AuthProvider`（React context）：
  - 启动时调用 `/api/auth/me`；
  - 提供 `user`、`role`、`permissions`、`can(permission)`、`refreshMe()`；
  - 不再从 JWT 明文解析角色，也不再硬编码 `operator`；
  - 401 由现有 `apiFetch` 统一清理会话；403 保留会话。
- `useCurrentUser` 改为读取 context，保留现有调用方兼容。

### 8.2 侧边栏与页面守卫

- `sidebarItems` 增加可选 `permission` 字段，按 `can()` 过滤；父组没有可见子项时整组隐藏。
- 新增“用户”入口：`/system/users`，仅 `UserAdmin` 可见。
- 新增个人页 `/profile`，所有登录用户可见；入口放在左下角用户菜单。
- 审批 UI 拆分：待审批和审批历史 `/system/intercept/approvals` 对 `ApproveTask` 开放；规则、全局豁免、资产拦截规则 `/system/intercept` 仍只对 `SystemAdmin` 开放。operator 的审批卡片只显示“允许本次/拒绝”；目标批准后由后端生成“当前任务” pin，UI 要标注其作用域，不显示全局“始终允许”按钮。
- 页面级使用 `<RequirePermission permission="…">`；直接访问无权限 URL 时显示明确的 403 卡片：
  - “你没有执行此操作的权限。”
  - 显示当前角色和所需角色；
  - 提供“返回任务”按钮；
  - 不自动退出登录。
- 操作按钮按权限隐藏；服务端仍然是最终裁决，不能只靠隐藏。

### 8.3 用户管理页 `/system/users`

页面结构：

```text
┌ 用户 ──────────────────────────────────────────────────────────┐
│ [搜索用户名/显示名/邮箱] [角色 ▾] [状态 ▾]      [+ 新建用户]  │
├────────────────────────────────────────────────────────────────┤
│ 用户                 角色              状态     最后登录       │
│ ● Alice              Operator          启用     2 分钟前       │
│   alice@example.com                                            │
│ ● Suncrow [Break-glass] Admin          启用     刚刚           │
│ ● Bob                Operator          已禁用   3 天前         │
└────────────────────────────────────────────────────────────────┘
```

- 支持按用户名/显示名/邮箱搜索，按角色和状态过滤。
- 行内显示角色徽标、`Break-glass` 徽标、禁用状态。
- 点击行打开右侧详情 Sheet：
  - 基本信息：用户名（只读）、显示名、邮箱；详情数据来自 `GET /api/admin/users/{id}`；
  - 角色编辑：单选 `Operator` / `Admin`，保存前显示能力变化；
  - 会话：设备、IP、最后活跃、创建时间、撤销；
  - 最近活动：该用户的认证/管理审计；
  - 危险操作：禁用、重置密码。
- “新建用户”Dialog：
  - 用户名、显示名、邮箱（可选）；
  - 角色单选，默认 `Operator`；
  - 说明会生成一次性临时密码；
  - 成功后显示临时密码和复制按钮，明确“只显示一次”。
- 重置密码 Dialog：
  - 显示目标用户名；
  - 确认后显示一次性临时密码；
  - 说明会立即撤销该用户所有会话并要求下次登录改密。
- 禁用确认：
  - 说明会立即踢出所有会话；
  - 最后一个管理员、break-glass 账号、自己，均禁止操作并给出原因。

### 8.4 个人页 `/profile`

包含三个区块：

1. **资料**：显示名、邮箱可改；用户名只读；角色只读。
2. **安全**：修改密码；显示“上次修改时间”；强制改密时只显示此区块且不可关闭。
3. **会话**：当前会话标记、设备/IP、最后活跃、撤销单个、退出其他设备、退出所有设备。

资料修改走 `PATCH /api/auth/me`，只允许改显示名和邮箱；“退出所有设备”走 `POST /api/auth/sessions/revoke-all`，成功后清除本地 token。

改密成功后：

- 清除 `must_change_password`；
- 刷新 `/api/auth/me`；
- 如果从强制改密流程进入，跳转任务页。

### 8.5 多语言与 Mock

- 所有新增文案以英文源字符串加入 `web/src/i18n/locales/*.json` 的五个 locale（`fr`、`pt-BR`、`tr`、`vi`、`zh-CN`），并跑 `npm run test:i18n`。
- 角色名、能力描述、错误提示、确认文案、审计动作名都要翻译。
- `web/src/lib/mock/handler.ts` 增加 `/api/auth/me`、`PATCH /api/auth/me`、`/api/admin/users`、`/api/admin/users/{id}` 的 mock，默认 mock 用户为管理员，保证 `NEXT_PUBLIC_MOCK=1` 演示页可进入；再提供一个 operator mock 便于演示 403。
- 新增用户页遵循现有 `_state/*.reducer.ts` + reducer 测试模式。

## 9. 安全与审计

### 9.1 账号与密码

- 沿用现有密码策略：至少 12 个字符，最多 72 字节。
- 临时密码使用 `crypto/rand` 生成，字符集排除易混淆字符；只在创建/重置响应中出现一次。
- 登录失败统一提示；未知用户也执行 bcrypt 比较。
- 用户名写入/查询前做 `TrimSpace` + NFC 规范化；大小写不敏感唯一。v1 只允许 admin 创建本地账号，暂不做完整的同形字/易混淆字符检测。
- 按 IP 的现有登录限流保留；增加按用户名的渐进退避（例如连续失败后延迟递增，不清空失败计数直到成功或时间窗口结束），避免修改用户名绕过。按用户名的限流表必须有上限/LRU，不能因随机用户名无限增长。
- 管理员不能读取现有密码，只能重置。
- 不在日志、审计 before/after、错误信息中记录密码、临时密码、JWT 或会话 ID 之外的可复用凭据。
- `auth.login.failed` 会写入审计；未认证请求可以触发它，必须靠登录限流/按用户名聚合限制写入速率，避免暴力尝试把 `audit_events` 打爆。

### 9.2 权限边界

- 所有管理接口统一要求 `UserAdmin`；普通用户不能修改自己的角色。
- `ApprovePolicy` 只给 admin；operator 可以处理任务/会话级审批与任务级授权，不能创建跨任务/全局规则或扩大公司授权范围。
- 不能禁用/降权最后一个启用管理员。
- 不能禁用/降权最后一个 break-glass 管理员。
- 不能禁用自己，也不能把自己从 `admin` 改为其他角色；最后一个管理员的交接必须由另一名管理员完成。
- 角色修改在事务中完成，并与审计写入同一事务。
- 角色变更不撤销会话，但下一次请求立即按新角色计算权限；SSE 在下次心跳时重新校验服务端会话和权限。
- 管理员创建/重置用户、禁用/启用、角色变更、撤销会话都写 `audit_events`，`actor_type='user'`，`actor_user_id` 为操作者 ID。
- 禁用用户/降权不会停止其已经启动的任务；任务属于共享工作区，继续运行。需要“禁用即停任务”时应单独设计任务所有权和取消策略。

### 9.3 审计动作

| action | 触发 |
| --- | --- |
| `auth.setup` | 首次设置密码 |
| `auth.login` | 登录成功 |
| `auth.login.failed` | 登录失败；`actor_type='system'`，`actor_user_id` 为空，`target` 为尝试的用户名 |
| `auth.logout` | 退出登录 |
| `auth.password.change` | 用户自己改密 |
| `auth.session.revoke` | 撤销会话 |
| `auth.session.revoke_all` | 用户退出所有设备 |
| `user.create` | 创建用户 |
| `user.update` | 修改显示名/邮箱 |
| `user.profile.update` | 用户修改自己的显示名/邮箱 |
| `user.role.change` | 角色变更，记录 before/after |
| `user.disable` / `user.enable` | 禁用/启用 |
| `user.password.reset` | 管理员重置密码 |
| `chat_bridge.link` / `chat_bridge.unlink` | 绑定/解绑聊天平台用户与 Suncrow 用户 |

审批相关：

- `intercept_pending.decided_by` 继续保存决策者类别（`human`），审批人用户名在 `audit.approver`；新增 `decided_by_user_id`。
- `target_pins.decided_by` 保存审批人用户名，并新增 `decided_by_user_id`。
- 聊天桥接审批在 `target_pins.decided_by` / `audit.approver` 记录 `username`，同时写 `decided_by_user_id`，来源写 `chat:<kind>:<chat_id>`；不得把聊天平台用户 ID 当作用户名。
- 旧审批历史不回填；UI 对没有用户 ID 的历史显示原文本。

### 9.4 已知限制

- v1 仍是共享工作区；没有按用户或按公司的数据隔离。
- `tasks` / `conversations` 没有 owner；任何 operator 都能查看、控制、审批任何任务，审批历史也是共享的。按用户归属任务是独立工程。
- 目标 pin、任务 scope、任务级拦截规则都是任务级持久授权；operator 可以在当前任务内创建，但不能跨任务/全局生效。
- 任务凭据对 operator 可见（`Operate`）；如果凭据需要只给 admin，必须把任务凭据接口改成 `SystemAdmin`，并接受 operator 无法运行需要凭据的任务。
- 聊天桥接审批必须先绑定 Suncrow 用户；未绑定的聊天用户只能使用 bot 的非审批命令。
- 禁用用户或改角色不会停止其已启动的任务；任务继续在共享工作区运行。
- 每个已认证请求一次会话查询；v1 不做权限缓存，降权/禁用立即生效，代价是数据库读放大。
- operator 的审批是操作确认，不是独立双人复核；需要双人复核时应增加 `approver` 角色。
- bearer token 仍保存在 localStorage。XSS 可窃取会话；服务端撤销只能降低窗口，不能消除。迁移到 HttpOnly Cookie + CSRF 应作为独立安全项。
- 登录限流是单进程内存限流；多实例部署需要外部限流或数据库计数。
- 没有 MFA；SSO/MFA 在后续身份层中实现。

## 10. 升级、兼容与运维

### 10.1 升级步骤

1. 备份数据库（至少 `users`、`settings`、`audit_events`、审批相关表）。
2. PR1：部署包含 `0048_user_management.sql` 的版本。迁移只增加结构、回填角色和建绑定表，不复制/删除 settings 密码；旧登录行为不变。
3. PR2：部署包含 `0049_auth_users_cutover.sql` 和新认证代码的版本。启动时复制当前 settings 密码到 `Suncrow`，删除旧 settings 键，并校验至少一个启用 admin。
4. 所有旧 JWT 失效，用户用原用户名 `Suncrow` 和原密码重新登录一次。
5. 登录后 `Suncrow` 是管理员，可创建其他用户并分配角色。
6. 如果启用了聊天桥接，进入 `/system/notify` 的“聊天机器人” Tab 为允许的聊天用户绑定 Suncrow 账号；未绑定前审批按钮会被拒绝。

PR1 可以单独部署和回滚。PR2 升级期间必须停机或确保旧二进制不再写入 settings 密码字段；不要在新旧二进制之间滚动切换。

升级前至少确认：存在一个启用的 admin、`Suncrow` 是 admin、备份包含 `users` / `user_sessions` / `settings` / `audit_events` / `intercept_pending` / `target_pins` / `chat_bridges`。

### 10.2 单操作员兼容

- 只有一个 `Suncrow` 管理员时，登录、初始化、改密、重置脚本都继续可用。
- 登录页用户名可预填上次用户名；默认仍是 `Suncrow`，减少升级后的操作变化。
- `reset-password.sh` 默认目标仍为 `Suncrow`；新增 `--account <username>`，旧命令不需要改参数即可恢复。
- 现有 API 路径不变；`login` 响应新增字段，`change-password` 仍返回 `{ok:true}`。
- 审批人文本（`target_pins.decided_by` / `audit.approver`）从固定 `Suncrow` 变为实际用户名；单用户时值不变。`intercept_pending.decided_by` 仍是 `human` 类别，语义不变。
- 单用户升级后聊天桥接审批需要先绑定 `Suncrow` 自己，否则按钮不再生效。

### 10.3 文档更新

- `docs/OPS.md`：用户恢复、`reset-password.sh --account`、会话撤销、升级强制重新登录、聊天桥接重新绑定、备份要求。
- `docs/ARCHITECTURE.md`：认证从 settings/JWT 过渡到 users + user_sessions；新增 Principal 和路由能力模型；审批归属从 `jwtSubject` 改为 Principal。
- `INSTALL.md` / `README`：首次设置仍使用 setup token；登录改为用户名 + 密码。
- `CHANGELOG.md`：在 Unreleased 中记录多用户、角色、会话和升级行为。

## 11. 测试与验收

### 11.1 数据库测试

- PR1 `0048`：settings 密码保持不变，旧登录仍可用；所有现有用户回填 admin，`Suncrow` 为 break-glass admin；重复执行幂等。
- PR1 到 PR2 之间修改密码：`0049` 必须复制最新 settings 哈希，而不是 `0048` 时可能已过期的副本。
- PR2 `0049`：密码进入 `Suncrow`，角色为 admin，settings 键删除；重复执行迁移幂等；没有启用 admin 时迁移失败并回滚。
- 新库初始化：`Suncrow` 无密码，setup 流程可用。
- 用户名大小写不敏感唯一；NFC 规范化后唯一；空白、控制字符、超长用户名拒绝。
- `users.role` 只接受 `operator` / `admin`；最后一个管理员不能被禁用/降权；最后一个 break-glass 不能被禁用或改成非 `admin`。
- 禁用用户在同一事务撤销全部会话；重置密码撤销全部会话。
- 会话过期、撤销、禁用用户后 `Active` 为 false；过期清理只删过期行。
- 审计和审批记录写入 `actor_user_id` / `decided_by_user_id`，且不包含密码。
- `chat_bridge_user_links` 的唯一约束、级联删除和按用户查询索引正确；未绑定用户不能通过审批。
- 目标请求批准写入 active `target_pin`；同一任务/会话的后续请求不再询问；撤销 pin 后重新询问。

### 11.2 服务端测试

- 登录成功创建 `user_sessions`，JWT 含 `sub` + `jti`，不含角色。
- 未知用户、错误密码、无本地密码返回同一 401；禁用用户在密码正确后返回 403。
- 旧格式 JWT、无 `jti`、`sub` 与会话用户不一致、会话撤销/过期/用户禁用均返回 401。
- 角色修改后下一次请求立即生效；四类 SSE 流在心跳后关闭失权/被撤销的流。
- operator 可以批准任务级 ask/目标门、管理任务 scope 和任务拦截规则；调用 `always-allow`、公司 scope、全局规则/豁免等策略接口返回 403；admin 可以完成策略变更。
- 聊天桥接：未绑定用户、绑定到禁用用户、绑定到无 `ApproveTask` 用户都拒绝；绑定用户批准后 `decided_by_user_id` 正确；聊天不提供 `always-allow`/策略操作。
- 路由权限矩阵：每个角色对代表性路由的正向/反向用例；公开白名单之外没有 `Public` 的 `/api/auth/*`。
- 最后一个管理员并发降权：两个请求只能成功一个，最终至少一个管理员。
- `must_change_password` 只允许自助接口；其他接口返回 403 + 错误码。
- 登录、改密、重置、禁用、角色变更审计行完整且无敏感值。
- `PATCH /api/auth/me` 只能改显示名/邮箱；`GET /api/admin/users/{id}` 返回详情；`revoke-all` 撤销当前会话并让前端清 token。
- 现有 `auth_epoch_test.go`、`auth_jwt_test.go`、`auth_transport_test.go`、`login_limit_test.go`、`change_password_limit_test.go`、`csrf_test.go` 中依赖单账号/`auth.password_version` 的断言同步改写。
- `reset-password.sh --account <username>` 更新 `users` 并撤销会话；`--user` 仍是数据库用户参数，不能冲突。

### 11.3 前端测试

已落地（2026-12-16）：

- `user-management-view.test.mjs`：用户统计、登录审计时间范围、登录方式与详情、账户变更详情、角色名称。
- `login-page.reducer.test.mjs`：登录表单 patch、提交状态、错误清理、初始化状态检查结束。

既定目标：

- `apiFetch`：401 清会话；403 保留会话并抛 `ForbiddenError`；`password_change_required` 跳转改密。
- `AuthProvider`：`/me` 成功、401、503 三种状态；`can()` 与侧边栏过滤。
- 用户页 reducer：搜索/过滤/分页/创建/重置/禁用状态转换。
- 登录页：用户名必填、remember 选项、强制改密跳转。
- 个人页：`PATCH /api/auth/me` 成功/403；`revoke-all` 后清 token；会话列表当前标记。
- 聊天桥接页：绑定/解绑状态、未绑定提示、operator 不显示策略审批入口。
- `npm run test:i18n`、`npm run test:auth`、`npx tsc --noEmit`、`npx biome check`、`NEXT_EXPORT=1 npx next build`。

### 11.4 手工验收

1. 全新部署：setup token 设置密码，直接进入管理员界面。
2. 已有部署升级：旧密码可登录，旧会话全部失效。
3. 创建 operator / admin 各一个，验证：
   - operator 能运行任务，并能批准任务级 ask/目标门、管理任务 scope/拦截规则；
   - operator 调用全局 allow、公司 scope、全局豁免等策略接口返回 403；
   - admin 既能执行，也能处理策略审批、系统管理和用户管理。
4. 禁用用户后，其已打开页面下一次请求/心跳被踢出。
5. 管理员重置密码后，目标用户旧会话立即失效，临时密码登录后必须改密。
6. 最后一个管理员不可禁用/降权；break-glass 不可移除。
7. 直接访问无权限 URL 显示 403，不退出登录。
8. 审计页能看到登录、失败、角色变更、禁用、重置和审批归属。
9. 聊天桥接：未绑定用户点按钮被拒绝；绑定 operator 后可审批；绑定后禁用该用户，按钮立即拒绝。
10. 目标 pin：operator 批准一次目标后，同一任务同一目标不再询问；撤销 pin 后重新询问。
11. 个人页改显示名/邮箱成功；退出所有设备后当前页面下一次请求被踢出。

Go 验证按仓库 `AGENTS.md` 在 Kali 上执行 `gofmt`、`go build ./...` 和相关测试；本机没有 Go 工具链时不要伪造通过结论。

## 12. 实施拆分

按“每一步都保持单操作员可用”拆成小 PR：

| 阶段 | 内容 | 行为变化 |
| --- | --- | --- |
| PR1 | `0048` 纯增量迁移、`users.role`、`chat_bridge_user_links`、store 扩展、数据库测试 | 无；settings 仍是登录密码来源，可单独部署/回滚 |
| PR2 | `0049` 认证切换迁移、登录改读 `users`、JWT + 服务端会话、`me`/`PATCH me`/`logout`/改密/会话撤销、旧 token 失效、CLI/脚本适配 | 单账号重新登录一次；仍只有 Suncrow 能登录；与 `0049` 同版本上线 |
| PR3 | Principal、权限位、精确公开白名单、全部路由能力标注、测试 | 所有现有用户仍是 admin，行为不变；完成非管理员角色的前置条件 |
| PR4 | 用户管理 API（含详情）+ `/system/users` + `/profile` + 登录用户名 + 导航/403 | 开放多用户和非管理员角色 |
| PR5 | 聊天桥接身份绑定 + 审批权限、SSE 权限复查、审计页、登录/改密限流、文档、CHANGELOG、i18n 收尾 | 安全与可运维性收尾 |
| PR6（可选扩展，已实施） | Microsoft Entra ID OIDC SSO、身份绑定/解绑、登录按钮、回调换票、审计、测试 | 默认关闭；不影响 PR1–PR5 的本地登录，见第 15 节 |

PR3 是风险最高的阶段：路由权限标注必须完整。建议用测试强制：

- 生产路由不允许再使用 `perm.Authenticated`；
- 每个权限常量至少被一个路由使用；
- 每个角色的代表性允许/拒绝用例通过。

## 13. 已确认事项（2026-12-07）

以下决策已按评审建议确认：

1. **数据范围**：接受团队共享工作区，所有 operator/admin 能看到全部任务、发现和资产；按用户/公司隔离留到后续。
2. **审批自主度**：operator 可以处理任务级 ask/目标门，并管理任务级 scope、任务级拦截规则和目标 pin；公司 scope、全局规则/豁免仍归 admin。
3. **聊天桥接**：必须由 admin 显式绑定聊天用户与 Suncrow 用户；未绑定用户不能审批，不能保留“任何 allowlist 聊天用户都能审批”的现状。
4. **任务凭据**：`/api/tasks/{id}/credentials*` 归 `Operate`，operator 可以管理；共享工作区下 operator 能看到任务凭据，这是已接受的风险。
5. **登录方式**：本地账号始终保留；Microsoft Entra ID SSO 已作为可选扩展实现，默认关闭，不改变本地登录和 break-glass 路径。
6. **会话策略**：默认 24 小时、可勾选 7 天；v1 继续使用 localStorage bearer token，HttpOnly Cookie + CSRF 作为独立安全改造。

v2/PR6 仍需在开工前确认两点：Microsoft 账号是“管理员预创建并绑定”还是允许 JIT 自动开通；是否只允许单一租户（推荐）还是配置租户 allowlist。

## 14. 评审发现与修订记录（2026-12-07）

本轮按代码现状复核了审批、目标 pin、任务作用域、聊天桥接、SSE、迁移顺序、脚本和前端认证链路。设计方向（两角色、单角色字段、服务端会话、共享工作区）成立，但有四处必须在实现前解决，否则会留下审批绕过、登录中断或“看起来生效、实际仍卡住”的问题。

### 14.1 P0：实现前必须解决

| 编号 | 发现 | 代码证据 | 修订 |
| --- | --- | --- | --- |
| P0-1 | 聊天桥接审批绕过 `ApproveTask`：任何聊天 allowlist 用户都能点 Allow/Block，审批人只记录 `kind:userID`，没有 Suncrow 用户和权限检查 | `server/chatbridge_approvals.go` 的 `bridgeApprovalPress` 只调用 `stillAllowed`；`bridgeApprover` 返回聊天平台 ID；`db/chat_bridge_approvals.go` 没有 Suncrow 用户字段 | 新增 `chat_bridge_user_links`；按下时要求绑定、用户启用、拥有 `ApproveTask`；聊天不提供策略审批；记录 `decided_by_user_id`。见 5.4、7.3 |
| P0-2 | 目标锁定不是“一次性”：批准目标请求会写入 active `target_pin`，同一任务/会话后续同目标不再询问 | `db/target_pins.go` 的 `ResolveTargetRequestWith` 调用 `writeTargetPin`；`intercept/target_gate.go` 的 `ScopePins` 读取 active pin 后直接放行 | 把目标 pin 定义为“任务/会话级持久授权”，归 `ApproveTask`；UI 明确显示“当前任务始终允许”，不要宣传成一次性。见 4.4、5.3 |
| P0-3 | SSE 心跳只校验 JWT，不校验服务端会话/用户状态/权限；会话撤销或降权后长连接仍可能继续 | `server/sharedbrowser_api.go`、`server/server.go` 的 `streamLogs`/`streamActivity`、`server/side_questions.go` 的 `sideEvents` 都只调用 `sessionOK` | 抽 `streamPrincipal(r, tok, requiredPerm)`，四类流心跳和每条事件发送前重新查服务端会话、用户状态和权限。见 4.5 |
| P0-4 | PR1 的迁移会删除 settings 密码，但 PR2 之前旧登录仍只读 settings；PR1 到 PR2 之间改密还会让提前复制的 users 哈希过期 | `server/auth.go` 的登录/`sessionOK` 仍读 `settings.auth.password_hash` 和 `auth.password_version`；最新迁移实际是 `0047` | 拆成 `0048` 纯增量迁移（保留 settings）和 `0049` 认证切换迁移（重新复制最新 settings 哈希、删除旧键、校验 admin），见 5.5、10.1、12 |

### 14.2 P1：功能/一致性缺口

| 编号 | 发现 | 修订 |
| --- | --- | --- |
| P1-1 | 任务 scope 在代码里本来就是 operator 授权：`db/task_scope.go` 的 `AddOperatorScope` 明确写 `approved_by_operator=true`；而 `SUNCROW_SANDBOX=required` 下出网需要任务 scope。原设计把“任务/公司作用域”一起归 admin，operator 仍会被卡住 | 拆分为任务 scope（`ApproveTask`/operator）和公司 scope（`ApprovePolicy`/admin）。见 4.3、4.4 |
| P1-2 | `tasks` / `conversations` 没有 owner 字段；原设计只说“共享工作区”，没有说明审批归属 | 明确任何 operator 都能操作/审批任何任务，审批历史共享；按用户归属任务是独立工程。见 4.2、9.4 |
| P1-3 | API 表缺少个人资料修改、用户详情、退出所有设备 | 增加 `PATCH /api/auth/me`、`GET /api/admin/users/{id}`、`POST /api/auth/sessions/revoke-all`。见 7.1、7.2 |
| P1-4 | `reset-password.sh` 的 `-U/--user` 已经是数据库用户参数，原设计新增 `--user <username>` 会冲突；脚本也未说明 `must_change_password` 的处理 | 目标账号改用 `--account <username>`；默认更新 `password_changed_at` 并清除 `must_change_password`，`--force-change` 才置为 true。见 6.4、10.2 |
| P1-5 | 路由矩阵漏了公司 CRUD、任务凭据、流量删除、目标 pin、任务 scope/规则、归档，以及 `/api/audit`、`/api/gc`、`/api/visibility/*`、`/api/target-gate/*`、`/api/intercept/judge*`、`/api/traffic/hooks*`、`/api/proxy-pool*`、`/api/scan/*` 等全局路由 | 已补入 4.3；PR3 必须逐条标注全部生产路由，不能只覆盖示例；`/api/audit`、`/api/gc` 至少 `SystemAdmin` |
| P1-6 | 每个已认证请求新增一次会话查询，原设计没有说明性能取舍 | v1 不做缓存，按主键 join 一次；`last_seen_at` 节流；公共 health 不对随机 token 做额外查询。见 6.3 |
| P1-7 | `0029_users.sql` 的 Unicode NFC TODO 仍未关闭 | 写入/查询前 `TrimSpace` + NFC；大小写不敏感唯一。见 5.1、9.1 |
| P1-8 | 登录失败审计可被未认证请求放大 | 依赖登录限流/按用户名聚合，限制 `auth.login.failed` 写入速率。见 9.1 |
| P1-9 | 路由守卫 cookie 固定 7 天，与会话 24 小时不一致 | `auth.setToken` 的 cookie `max-age` 与本次会话有效期一致。见 8.1 |
| P1-10 | 禁用/降权不会停止已启动的任务 | 明确写入已知限制；需要“禁用即停任务”时单独设计任务所有权和取消策略。见 9.2、9.4 |
| P1-11 | 现有认证测试依赖单账号、`auth.password_version`、固定 `Suncrow` subject | 列出需要同步改写的测试文件；PR2/PR3 必须更新。见 11.2 |
| P1-12 | 原稿把 `intercept_pending.decided_by` 当成用户名；实际它是 `human`/`rule`/`model`/`system` 类别，用户名在 `audit.approver` | 修正 5.3、9.3：类别字段不变，新增 `decided_by_user_id`；`target_pins.decided_by` 才保存用户名 |
| P1-13 | `/api/auth/me` 示例的 `permissions` 漏了 `self`，但自助路由要求 `Self` | 明确 `Self` 也作为能力返回，见 7.1 |
| P1-14 | `auth/init` 没有说明 `Suncrow` 被禁用或不是 break-glass 时如何处理 | 只允许启用中的 break-glass `Suncrow` 初始化，见 6.5 |

### 14.3 P2：收尾项

- `docs/OPS.md` 中 `rotate-secrets` 仍描述递增 `auth.password_version`；需改为撤销 `user_sessions`。
- `docs/ARCHITECTURE.md`、`README`、`INSTALL.md`、`CHANGELOG.md` 需要同步登录方式、会话、角色和升级行为。
- 登录页目前硬编码 `api.login("Suncrow", password)`；前端 PR4 必须改成用户名输入。
- `useCurrentUser` 目前从 JWT 的 `sub` 解析用户名并硬编码 `role: "operator"`；PR4 必须改为 `/api/auth/me` + `AuthProvider`。
- i18n 五个 locale、mock handler、用户页 reducer 测试按 8.5、11.3 执行。

## 15. Microsoft Entra ID SSO（已实施的可选能力）

### 15.1 结论

- **已实现为可选能力，默认关闭。** 配置 Entra 应用注册和环境变量后，`/login` 才显示 Microsoft 登录入口；本地 `Suncrow` break-glass 始终保留。
- **难度中等，不需要重写账号/会话模型。** `users.source`、`user_identities`、`user_sessions`、`Principal` 和路由权限已经与登录方式解耦；主要工作是 OIDC 客户端、身份绑定策略和前端换票。
- **适用场景**：团队已经在用 Microsoft 365 / Entra ID，希望统一登录、集中禁用、减少共享密码。2–5 人的小团队本地账号足够；10 人以上或企业环境，SSO 的价值明显。
- **不做 JIT 自动开通**：管理员必须先创建 Suncrow 用户并显式绑定 Microsoft `oid`，未绑定账号一律拒绝登录。

### 15.2 现有基础

- `users.source` 已允许 `oidc`，v1 只写 `local`。
- `user_identities(provider_id, subject)` 已存在且有 `(provider_id, subject)` 唯一约束。
- `user_sessions`、JWT 的 `sub` + `jti`、`Principal` 与登录提供方无关。
- `disabled_at`、`is_break_glass`、`must_change_password` 对本地和 SSO 账号使用同一套生命周期规则。
- `Suncrow` break-glass 本地管理员始终保留，SSO 故障时仍可恢复。

### 15.3 v2 范围

| 项目 | 决定 |
| --- | --- |
| 协议 | Microsoft Entra ID v2 OIDC，Authorization Code Flow + PKCE |
| 租户 | 单租户优先；可选配置租户 allowlist，默认拒绝其他 `tid` |
| 账号来源 | 管理员预创建并显式绑定 Microsoft `oid`；不做 JIT 自动开通，不按邮箱/UPN 自动关联 |
| 角色 | 首版仍由 Suncrow 本地分配；不做 Entra 组到角色的自动同步 |
| 本地登录 | 保留；`Suncrow` break-glass 始终可用 |
| 不做 | SCIM、组同步、访客/多租户自助、JIT、按邮箱自动关联、MFA 策略托管 |

### 15.4 登录流程

1. 用户点击“使用 Microsoft 登录”，前端跳转 `GET /api/auth/oidc/microsoft/start`。
2. 服务端生成 `state`、`nonce`、PKCE `code_verifier`，写入短期 HttpOnly、SameSite=Lax、Secure cookie，跳转 Microsoft 授权端点。
3. Microsoft 回调 `GET /api/auth/oidc/microsoft/callback`，服务端校验 `state`，用 `code` 换 token。
4. 校验 ID Token 的签名（JWKS）、`iss`、`aud`、`exp`、`nonce`、`tid`；`oid` 作为稳定身份，`sub` 只作为该应用的成对标识，不用邮箱/UPN 关联。
5. 按 `provider_id = microsoft:<tenant>`、`subject = oid` 查询 `user_identities`。未绑定时拒绝，除非显式开启 JIT 且租户/域名在 allowlist。
6. 检查 `users.disabled_at`；通过后创建 `user_sessions`，签发与本地登录相同的 JWT。
7. 回调不把 JWT 放 URL。服务端生成 60 秒、单次使用的换票 code，重定向到 `/login/sso?code=...`；前端 `POST /api/auth/sso/exchange` 换取 JWT，服务端删除 code。
8. 写 `auth.login` 审计，记录 `method=oidc`、`provider=microsoft`、`actor_user_id`；失败写 `auth.login.failed`，不记录 token。

### 15.5 安全规则

- 绝不按 `email`、`preferred_username` 或 UPN 自动关联已有账号；只认 `(provider_id, subject)`。
- 校验 `tid` 和 `iss`；单租户应用固定 tenant，不做“任何 Microsoft 账号都能登录”。
- `state`、`nonce`、PKCE 缺一不可；回调 cookie 短期有效且单次使用。
- JWKS 按 `kid` 缓存并支持轮换；允许少量时钟偏差，但不能放宽 `exp`/`nbf` 校验。
- SSO 账号禁用走同一个 `disabled_at`；禁用后下一次请求/心跳即失效。
- `Suncrow` break-glass 不能被 SSO 配置移除或降权；SSO 配置错误不能锁死本地管理员。
- 首版不做组到角色映射；如果以后做，必须明确“组变更下一次登录生效”还是“实时生效”，不能隐式缓存。
- JIT 开通必须默认 operator、限制租户、写审计；默认关闭，推荐管理员预创建。

### 15.6 配置项

| 变量 | 用途 |
| --- | --- |
| `SUNCROW_OIDC_MICROSOFT_ENABLED` | 是否显示 Microsoft 登录入口 |
| `SUNCROW_OIDC_MICROSOFT_TENANT_ID` | 单租户 GUID；拒绝 `organizations` 等多租户占位符 |
| `SUNCROW_OIDC_MICROSOFT_CLIENT_ID` | Entra 应用注册的 Application ID |
| `SUNCROW_OIDC_MICROSOFT_CLIENT_SECRET` | 客户端密钥；当前通过环境变量注入，生产环境应使用 Docker/K8s Secret 或受控 `.env` |
| `SUNCROW_OIDC_MICROSOFT_REDIRECT_URL` | 回调地址，必须与 Entra 配置完全一致 |
| `SUNCROW_OIDC_MICROSOFT_ALLOWED_TENANTS` | 可选租户 allowlist；必须包含 `TENANT_ID`，默认拒绝其他 `tid` |
| `SUNCROW_OIDC_MICROSOFT_JIT_ENABLED` | 必须为空或 false；设为 true 会拒绝启动 SSO，避免隐式开通 |

### 15.7 工作量估算

| 工作 | 估算 |
| --- | --- |
| OIDC 客户端、回调、state/nonce/PKCE、JWKS 校验 | 1.5–2 人日 |
| 身份绑定/解绑、管理员界面、JIT 策略 | 1–2 人日 |
| 前端登录按钮、换票页、错误处理、i18n | 0.5–1 人日 |
| 配置、审计、文档、单元/集成测试 | 1–1.5 人日 |
| **首版合计** | **约 4–6 人日** |

额外选项：Entra 组到角色同步约 +2–4 人日；多租户/访客支持约 +2–3 人日；SCIM 自动开通约 +5 人日以上。

### 15.8 建议路线

1. 本地账号、服务端会话、权限矩阵和 break-glass 保持默认可用。
2. 需要统一登录时，创建单租户 Entra 应用注册，配置回调 URL 和相关 `SUNCROW_OIDC_MICROSOFT_*` 变量，再在用户详情页绑定 `oid`。
3. 首版只做单租户、管理员预创建 + 显式绑定、OIDC 登录、本地角色分配；不做组同步和 JIT。
4. 若团队规模很小且没有统一身份源，可继续只使用本地账号；SSO 不影响现有账号/会话/权限设计。
