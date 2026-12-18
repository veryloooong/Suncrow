# 内网代理（Remote Agent）设计

状态：设计稿 v2.8（P1 远程执行、TaskFS、reachability 硬门禁、实时
`scope_update`、控制 outbox 和 `state_snapshot` 已接线）。更新：2026-12-09。
本文统一描述单租户、多公司、多网段场景下的内网代理与远程执行能力。

v2.8 补齐 outbox 过期后的全量对齐。`state_snapshot` 按 48 KiB 分片，agent
按 `snapshot_id + chunk_index` 顺序缓冲，只有最后一片到达才原子替换
reservation 状态并推进 `last_control_seq`；中间片 ack `applying` 不落水位。
断线或重启会从第 0 片重放，panel 发现 outbox 里残留旧快照时直接生成新快照
覆盖，避免用已过期的 reservation 继续执行。panel 的序号落后于 agent
（数据库从旧备份恢复）时也会先抬高 `control_seq` 再强制快照，而不是拒绝连接
或错误确认中间消息。控制帧新增 `control_protocol`：新 agent 用持久化
envelope，旧 agent 继续收扁平消息并由 panel 接受 `egress_ack` 别名，支持滚动
升级。

v2.7 补齐控制消息的持久化投递语义。panel 用 `runners.control_seq` 在事务内
分配 agent 级单调 `seq`，先写 `runner_control_outbox` 再发送；agent 将
`last_control_seq` 落盘并在 Hello 上报，收到跳号返回 `control_out_of_order`
且不执行，重复序号幂等 ack，panel 重连后从 outbox 重放未确认消息。outbox
超过 7 天且未确认时由 v2.8 的 `state_snapshot` 对齐。

v2.6 补齐两处 P1 安全语义。preflight 在创建 reservation 前要求所选 tunnel
有 24 小时内新鲜的 `runner_reachability`：CIDR scope 必须被同宽或更宽的探活
网段覆盖，domain scope 必须有成功的域名探活且解析地址满足 12.2。任务 scope
新增/删除会重算有效 scope、递增 revision，并向 worker/tunnel 下发
`scope_update`；agent 在 ack 前更新策略并关闭越界活跃连接。v2.7 起控制消息
同时携带 `seq` 并进入持久化 outbox，`request_id` 只用于定位当前等待的调用。

v2.5 接通 TaskFS。worker 的 runner HTTP API 新增受限于
`<workspace-root>/<task-id>` 的 `fs/stat|list|read|write|mkdir` 接口；panel
通过现有 `kind=8` link 调用，不新增入站端口。远端任务的文件工具必须走
TaskFS，TaskFS 不可用时失败关闭，绝不回退 panel 本地工作区；只读文件拒绝
硬链接，路径穿越、绝对路径、Windows ADS 和逃逸符号链接由 `os.Root` 拒绝。

v2.4 接通 P1 执行面。Panel 通过已认证 link 的 `kind=8` 流直接调用 worker 现有
runner HTTP API，不新增 worker 入站端口；`runner_id=NULL` 的 panel 本地 worker
任务通过 panel 内部前门和每任务 relay sidecar 走同一条 tunnel 出口。Docker
任务网络始终 `internal=true`，relay 只接受任务子网来源。Panel 重启会作废本地
reservation（明文 token 只在前门内存中），必须重新 preflight。

v2.3 对齐仓库现有迁移编号：`0048_user_management.sql` 与
`0049_auth_users_cutover.sql` 已被用户管理占用，worker bridge 使用
`0050_worker_bridge.sql`，panel 本地 reservation 使用
`0051_local_worker_reservation.sql`。

v2.2 收紧控制面与 bridge 配置：reservation 安装做 revision 单调保护，低
revision 不能覆盖高 revision，同 revision 只允许完全相同的幂等重放；token hash
必须是 64 位十六进制，`max_streams` 必须在 1–64。worker bridge 新增
`--egress-advertise`，用于声明任务容器可达的宿主机 hostname/IP，避免把
`127.0.0.1` 写进容器永远连不上的映射；配置非法时 preflight 回滚而不是假成功。
bridge 在 reservation 释放、过期或 link 关闭时删除对应 mapping 文件，避免诊断
信息残留；任务注入不以该文件为准。

v2.1 补齐 P1 任务级数据面的安全边界：preflight 把任务 scope 与 active 授权
快照求交，授权只能收窄、不能扩大；worker 未配置 `--egress-listen` 时拒绝
reservation ack；EgressConnector 拒绝重复 `Content-Length`、`Content-Length`
与 `Transfer-Encoding` 冲突、未请求的 `101` 和未知 Upgrade。

v2.0 补齐 P1 任务级数据面：公司授权 CRUD、execution preflight、scope 冻结与
revision、egress reservation、panel EgressConnector、worker egress 流、
tunnel 任务级 proxy 校验、Linux systemd 安装。v2.0 时真实任务执行器仍需读取 worker
写入的 bridge mapping 文件并把 `HTTP_PROXY`/`HTTPS_PROXY`/`SOCKS5` 注入任务容器。
v2.2 起该注入改由 `ack` 返回 bridge URL（当时称 `egress_ack`），mapping
文件降级为诊断/兼容用途。

v1.9 记录了 reachability 数据面切片：SCRL 流、tunnel `proxy` 流、公司绑定、
真实覆盖矩阵与探活 API。

v1.8 同步了入网闭环与数据面之间的边界。

v1.7 明确“内网代理”只保留两个一级菜单，并把跨节点访问审计收进“代理节点”
页的页内 Tab，补齐按公司/任务/目标/时间查询连接与拒绝记录的能力。

v1.6 修正迁移基线为仓库当前的 `0041_asset_sources.sql`，并补齐明文 HTTP 代理
连接边界、任务 DNS 隔离、低 revision 控制消息不回滚和任务删除/证据保留语义。

v1.5 补齐了证据 blob 多位置、prepare/scope 竞态、迁移编号与重复控制路径等
评审问题。

v1.4 将用户可见的一级能力统一为“内网代理”：导航是“代理节点 / 网络覆盖”，
`worker/tunnel` 只作为节点类型，不再上升为菜单。`runner` 继续作为内部持久化、
调度和 agent 二进制术语，不直接出现在导航和页面标题中。

本文中的代码标识保持英文；业务术语使用中文。文中“公司”指资产图里已有的
`companies` 行，不引入“子公司”实体。

## 当前落地状态（2026-12-09）

本仓库已经落地“代理节点入网闭环 + 任务级 egress + 远程执行 + TaskFS”，
但仍不是完整的内网代理产品：

**已落地**

- `link` 包：私有 ECDSA P-256 Agent CA、CSR 校验、客户端/服务端证书签发、
  CA 指纹固定、TLS 1.3 + mTLS、HTTP/1.1 `101 Switching Protocols`、
  `suncrow-link/1`、yamux 多路复用。
- 一次性 enrollment token：`sc_enroll_` 前缀、32 字节随机、数据库只存
  SHA-256、15 分钟 TTL、单次使用。
- 数据库：`0042_remote_runners.sql`、`0043_company_authorizations.sql`、
  `0044_runner_company_binding.sql`、`0045_runner_enrollment_integrity.sql`、
  `0046_runner_runtime.sql`、`0047_egress_reservations.sql`；
  `pending → enrolled → approved → online/offline/draining/revoked` 状态流。
- 面板 Agent 入口：独立 mTLS 监听（默认 `:8443`），
  `POST /v1/agent/enroll`、`GET /v1/agent/link`、`GET /v1/agent/health`。
- Agent 单文件 CLI：`suncrow-runner enroll`、`suncrow-runner link`；本地身份
  目录保存 `agent.key`、`agent.crt`、`ca.crt`、`agent.json`、`epoch`；只出站，
  断线 1s–60s 指数退避，5 秒心跳。
- Windows 同一 exe 可注册为 `SuncrowAgent` 服务（`install-service` /
  `uninstall-service`），服务日志写入 `<data-dir>\agent.log`。
- Hello/心跳按模式上报能力集：tunnel 为 `proxy/connect`，worker 为
  `exec/taskfs/egress`；`exec`、`taskfs`、`egress` 三条数据面均已接线。
- 面板 API：`POST /api/proxy/nodes/{id}/enrollment-token` 返回 Linux/Windows
  单行安装命令、完整一键安装脚本、分步下载/配置命令、固定安装路径、CA 指纹、
  面板 URL、过期时间；`GET /api/proxy/agent/install/{os}?token=...` 按待入网
  令牌返回对应的完整安装脚本，供单行命令直接执行。
- Web：代理节点列表、详情、批准/拒绝/排水/吊销、极简安装 Dialog（Linux/Windows
  分段切换，一次只展示一条回连命令和主复制按钮，隐藏内部参数；4 秒轮询节点
  状态，回连后可在 Dialog 内直接批准；手动下载与分步命令收纳在二级视图）、
  10 秒自动刷新；
  网络覆盖页展示真实覆盖矩阵，并提供“探活”Dialog。
- 数据面切片：`SCRL` 流头（`link/stream.go`）、tunnel 侧
  `proxy` 流（`agent/linkclient/proxy.go`）、HTTP CONNECT / SOCKS5
  单流服务（`sandbox/proxy_stream.go`）；tunnel 不监听任何代理端口。
- 探活闭环：`POST /api/proxy/reachability/probe` 校验公司授权与冻结 scope，
  通过既有 mTLS/yamux 打开一条短生命周期 `proxy` 流，成功/拒绝写入
  `runner_reachability` 与 `audit_events`；`GET /api/proxy/coverage`
  基于 24 小时新鲜证据计算 `covered/gap/unverified/overreach`。
- Agent 公司绑定：enrollment 返回 `company_id`，Hello 与本地
  `agent.json` 都保存该值；tunnel 拒绝公司不匹配的 `proxy` 前导。
  旧版 `agent.json` 没有该字段，升级后需要重新生成一次性 token 并 enroll。
- 心跳持久化 `running_tasks`、`active_proxy_streams`、`proxy_rejected_total`
  （迁移 `0046_runner_runtime.sql`）；节点离线/吊销时活跃计数归零。
- 控制 outbox：`runner_control_outbox` + `runners.control_seq` 提供 agent 级
  单调 `seq`、ack 水位和断线重放；agent 落盘 `control.seq`，Hello 上报
  `last_control_seq`，跳号不执行、重复幂等。outbox 过期、序号倒挂或残留
  未完成快照时，panel 下发分片 `state_snapshot`；agent 全量替换 tunnel
  reservation、清空不可恢复的 worker grant，再推进水位。新 agent 使用
  `control_protocol=1` envelope，旧 agent 保持扁平消息兼容。
- 审计：token 生成、入网、批准、上线、排水、吊销、心跳超时离线写入
  `audit_events`。

**v2.0 / v2.1 新增落地**

- 公司授权 CRUD：`GET/POST /api/companies/{id}/authorizations`、
  `POST .../{authorization_id}/revoke`；时间窗口、引用唯一性、scope 快照
  归一化、创建/撤销审计。覆盖页提供“Authorizations”管理 Dialog。
- 任务 execution preflight：`GET/POST /api/tasks/{id}/execution*`。
  从任务授权公司集合中选择 online worker/tunnel、能力与容量、冻结
  `task_scope`/`task_scope_egress`/allow 拦截规则的并集。任务主公司和
  `task_scope` 明确引用的每个公司都必须有 active 授权；随后把所有 active
  授权快照取并集，再与任务 scope 求交，空交集直接拒绝。选链时先选出口：
  tunnel 可来自任一授权公司，但必须覆盖完整的冻结 scope；随后 worker 从
  tunnel 所属公司选择，保证执行点和出口同公司。显式 worker 会把 tunnel
  限定在该 worker 的公司，显式 worker/tunnel 跨公司直接拒绝。成功后递增
  `scope_revision`、写 `execution_state='assigned'`，并在
  `tasks.egress_company_id` 记录实际出口公司。创建 reservation 前还要求
  所选 tunnel 有 24 小时内新鲜的 `runner_reachability`；CIDR 必须被同宽或更宽
  的探活网段覆盖，domain 必须有成功解析并满足 12.2 的探活记录，否则 preflight
  阻断。
- 链路自检：`POST /api/tasks/{id}/execution/verify`（Operate 权限）。一次调用
  验证三条数据面：在绑定执行位置运行 `id; pwd`；经 TaskFS 写入随机标记并从
  任务容器 `/workspace` 读回；可选 `probe_url`，在任务容器内用 curl 经
  worker bridge → panel connector → tunnel 取回 HTTP 状态和响应片段。返回每项
  `ok/skipped/detail/duration_ms`，失败项以 200 + `ok=false` 返回而不是 HTTP
  错误，并写 `proxy.exec.verify` 审计。用于 preflight 之后、启动任务之前快速
  确认执行、TaskFS 与出口三条链路。
- egress reservation：`0047_egress_reservations.sql`；token 只存 SHA-256，
  绑定 task + worker + tunnel + revision + scope + expiry；panel 侧
  `active_streams` 计数并与 tunnel 双重限流。reservation 归属出口节点公司，
  与任务主公司解耦；`0090_task_egress_company.sql` 增加
  `tasks.egress_company_id`，并用数据库触发器保证 worker/tunnel 都属于该
  出口公司。
- control 消息：`egress_prepare` / `egress_release` / `egress_reservation` /
  `scope_update` / `ack`，统一封装为 `v/seq/id/type/sent_at/body` envelope。
  panel 先持久化后发送，tunnel 重连后 panel 从 outbox 重放未确认消息；
  worker 断线暂停绑定任务并撤销 reservation（token 明文不落库，重连必须重新
  preflight）。
- 实时 scope 更新：任务 scope 新增/删除成功后重算有效 scope，写新
  `scope_revision` 和 reservation 快照，再向 worker/tunnel 发 `scope_update`。
  tunnel 更新内存 reservation、按新策略遍历已建立的上游连接并关闭越界；worker
  更新 grant 并关闭该任务所有 bridge 连接，让后续连接重新经过 panel 的 scope
  检查。agent 在 ack 中返回 `status=applied`、`applied_revision` 和
  `closed_streams`；任一侧失败时 panel 撤销 reservation、保留 runner 绑定并
  把任务置为 `paused_scope_update`，避免回退到 panel 本地直连路径。
- panel EgressConnector：接收 worker `kind=7` egress 流，校验 token/worker/
  revision，支持 HTTP CONNECT、明文 HTTP、SOCKS5，逐目标写连接/拒绝审计；
  明文 HTTP 在 panel 改写为 origin-form 后转换到 tunnel `proxy` 流。连接在
  同一时刻只允许一个 origin；拒绝重复 `Content-Length`、CL/TE 冲突、未请求的
  `101` 和未知 Upgrade，正文不缓存、不写审计。
- worker egress bridge：每个 grant 在 worker 上启动 per-task listener，盲转发
  到 panel。worker 在 `ack` 中返回实际可用的 `proxy_url`/`socks5_url`，
  panel 把二者写入 reservation（`worker_proxy_url`/`worker_socks5_url`），再在
  创建任务容器时注入 `HTTP_PROXY`/`HTTPS_PROXY`/`SOCKS5`。bridge 同时把映射
  写入 `<data-dir>/egress/<task_id>.json`（0600），仅用于本机诊断和兼容旧执行
  器；它不是 panel 注入代理配置的唯一来源，也不作为授权依据。需要远程 tunnel
  任务时必须用 `--egress-listen` 启动；未配置时 panel 的 `egress_reservation`
  会收到失败 ack，preflight 随即回滚绑定和 reservation。只做远程执行、不需要
  tunnel 的 worker 可以不配置该监听。
- bridge 映射默认只写 `127.0.0.1`。任务容器不在宿主机网络时，必须用
  `--egress-advertise`（或 `SUNCROW_EGRESS_BRIDGE_ADVERTISE`）声明容器可达的
  hostname/IP，例如 `host.docker.internal`、Docker bridge gateway 或宿主机业务
  IP；该值只允许 host，端口始终取实际 listener 端口。配置非法时 bridge 启动
  失败并让 panel 回滚，而不是写出一条容器永远连不上的映射。
- reservation 安装做 revision 单调保护：低 revision 不能覆盖高 revision，
  同 revision 只允许完全相同的幂等重放；token hash 必须是 64 位十六进制，
  `max_streams` 必须在 1–64，worker grant 也必须有非空 scope。
- tunnel 任务级 `proxy` 流：校验 reservation、revision、token hash、请求
  `request_id` 去重、scope、TTL 与每任务并发上限；reachability 与 task egress
  共用 SCRL，但 purpose 严格分离。
- Linux `install-service` / `uninstall-service`：写 systemd unit、daemon-reload、
  enable --now；Windows 服务支持 `--egress-listen`。
- 远程执行：panel 通过已经认证的 link 打开 `kind=8` 流，把标准 HTTP/1.1
  请求交给 worker 现有的 runner handler；`sandbox.Client` 的自定义
  `DialContext` 只替换传输层，Health/Exec/Kill/Delete 的请求形状不变。worker
  不增加第二个入站 TCP 端口，也不把 runner API 暴露到公司网络。
- TaskFS：worker 在同一个 runner handler 上提供 `fs/stat|list|read|write|mkdir`，
  根目录固定为 `<workspace-root>/<task-id>`；panel 的 Read/Write/Edit/MultiEdit/
  LS/Glob/Grep 在远端任务上一律走 TaskFS。远端任务拿不到 TaskFS 时失败关闭，
  不允许把文件写到 panel 工作区；只读文件拒绝硬链接，路径穿越、绝对路径、
  Windows ADS 和逃逸符号链接由 worker 的 `os.Root` 拒绝。
- panel 本地 worker：preflight 可显式选择 `local_worker=true`，此时
  `tasks.runner_id` 写 NULL，reservation 的 `worker_runner_id` 也为 NULL；
  tunnel 仍是必选。panel 内部前门（默认 `:8790`）用 reservation token 做
  HTTP Basic userinfo 或 SOCKS5 用户名认证，再复用 EgressConnector 和 tunnel
  `proxy` 流。前门只加入内部 runner 网络，不发布宿主端口。
- Docker 任务出口：任务网络始终 `internal=true`。远程 worker 和 panel 本地
  worker 都在任务网络内启动 relay sidecar，sidecar 原样转发代理协议到 worker
  bridge 或 panel 前门；relay 本身只接受所在任务子网的来源，避免共享网络上的
  其他容器把它当开放代理。worker 的 SOCKS 环境变量使用 `socks5h://`，让目标
  DNS 经 tunnel 解析，避免在 Docker DNS 泄漏内网域名。
- panel 重启：本地 reservation 的明文 token 只在前门内存中，进程重启后无法
  重建。启动时会把 `worker_runner_id IS NULL` 的活动 reservation 标记为
  revoked，释放 tunnel 容量；任务需要重新 preflight，不能静默回退到 panel
  直连网络。
- reservation 到期：agent reaper 每 10 秒检查绑定节点和 reservation。节点离线
  或 reservation 已过期时，任务置为 `paused_runner_offline`、撤销 reservation
  并写审计，避免 UI 继续显示 running 而实际已经无法出网；恢复前必须重新
  preflight。

**仍需后续**

- Docker/Kubernetes 的剩余端到端验收范围已缩小：Linux Docker worker 的
  `host.docker.internal`、双网卡 relay、TaskFS UID/GID 和 bridge 凭据已在
  Kali 真实容器环境验证；Kubernetes、Windows Docker Desktop 的 host-gateway
  行为、`socks5h` 客户端兼容性和 Windows 服务恢复仍需补测。没有真实 Docker
  的 CI 不能替代这项验收。
- worker egress bridge 已加 per-task 客户端凭据：relay sidecar 在代理字节前写
  一行 `SCB1 <token>\n`，bridge 用常量时间比较校验后才打开 link 流。token
  由 worker 从本地 grant 解析，panel 请求不能覆盖；task 容器也拿不到该值。
  随机宿主端口和任务网络仍作为附加防线，但不再是唯一隔离。无凭据直连、错误
  凭据和旧客户端都会在 5 秒内被拒绝。
- 远程 evidence、browser/MCP/WebFetch 工具流仍按后续切片落地；当前
  `kind=8` 已接线 TaskFS 和 runner 的 exec/kill/delete/health。
- 控制消息已有 `seq`、持久化 outbox、ack 水位、跳号检测、断线重放和分片
  `state_snapshot`；tunnel 快照会恢复活跃 reservation，worker 授权因明文
  token 不落盘而统一收敛为“清空后重新 preflight”。快照不携带任务执行结果或
  TaskFS 数据，那些仍以任务账本和 worker 工作区为事实源。
- 公司级 scope 编辑不会自动重写已冻结的 `task_scope_egress`；运行中任务要在
  操作员显式编辑任务 scope 或重新 preflight 后才更新。P1 的安全边界是
  “不允许静默扩大”，不是“公司 scope 一改就自动传播”。
- 多公司任务要求所有被引用公司都有 active 授权；自动选链按“先出口、后执行”
  进行：主公司优先、负载次之，逐个检查授权公司内 tunnel 的 24 小时探活是否
  覆盖完整 scope，首个覆盖者胜出，再从其公司选择 worker。一个任务仍只绑定
  一个出口；跨多个子公司网段时，该 tunnel 必须整体可达这些网段。按目标拆分
  多条出口链属于后续 pivot 自动选链，不在当前 preflight 中隐式创建。
- 探活只证明“单次 TCP 建连成功”；不扫描网段、不持久化正文。
- P2 正文采集、证书轮换、公司级 RBAC。
- legacy 通道的真机验收与可选代码签名；构建链路已落地。

因此当前 `modern` exe 的实际最低版本是 Windows Server 2016+ / Windows 10
21H2+。Server 2012 R2、2008 R2 使用独立的 `legacy` 构建
（`suncrow-runner-legacy.exe`，Go 1.20，仅 tunnel），不能把 modern exe
直接装上去。

**部署参数**

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `SUNCROW_AGENT_ADDR` | `:8443` | Agent 入网/link mTLS 监听地址；空值关闭 |
| `SUNCROW_AGENT_URL` | 空 | 写入安装命令的公网/内网基址；为空时按请求 Host 推导 |
| `SUNCROW_AGENT_BINARY_DIR` | `<exe>/bin/agents` | 可下载代理程序目录；镜像内默认 `/app/bin/agents`，支持 linux/amd64、linux/arm64、windows/amd64 |
| `SUNCROW_AGENT_SERVER_NAMES` | 空 | 追加到服务端证书的 DNS 名，逗号分隔 |
| `SUNCROW_AGENT_SERVER_IPS` | 空 | 追加到服务端证书的 IP，逗号分隔 |
| `SUNCROW_EGRESS_BRIDGE_ADDR` | 空 | worker egress bridge 监听地址，例如 `0.0.0.0:0`；空值禁用 |
| `SUNCROW_EGRESS_BRIDGE_ADVERTISE` | 空 | 任务容器访问 bridge 的 host，例如 `host.docker.internal`；不能带端口 |
| `SUNCROW_LOCAL_EGRESS_ADDR` | 空 | panel 本地 worker 前门监听地址，例如 `0.0.0.0:8790`；仅 `SUNCROW_SANDBOX=required` 时启用 |
| `SUNCROW_LOCAL_EGRESS_ADVERTISE` | 空 | relay sidecar 访问前门的 `host:port`，例如 `suncrow:8790`；启用前门时必填 |
| `SUNCROW_LOCAL_EGRESS_DOCKER_NET` | `suncrow-runner-net` | panel 与本地 runner 共享的内部 Docker 网络名 |
| `SUNCROW_RUNNER_NET` | `suncrow-runner-net` | Compose 中 runner-net 的固定名称；必须与上一项一致 |

Agent CA 与 JWT/secret key 同在 `SUNCROW_JWT_KEY_DIR`（默认 `/app/keys`）：

```text
<keyDir>/agent-ca/ca.crt
<keyDir>/agent-ca/ca.key
```

Docker Compose 已把 `keys/` 挂载到 `/app/keys`，并新增
`${SUNCROW_AGENT_PUBLISH_ADDR:-0.0.0.0}:${SUNCROW_AGENT_PUBLISH_PORT:-8443}:8443`。
使用该映射时保持 `SUNCROW_AGENT_ADDR=:8443`；若前面有 L4 反向代理，必须保留
客户端证书，或另开独立入口。

**HTTP/HTTPS 与地址迁移**

代理 agent 的 link 通道没有明文 HTTP 模式：它固定使用 TLS 1.3 + mTLS，并由
agent 固定面板的私有 Agent CA 指纹。因此“前期没有域名/公网证书”并不是问题，
直接用 `https://<内网IP>:8443` 即可，不需要先去申请证书或域名。不要把
agent-link 端口交给会终止 TLS 的七层反向代理；需要域名时使用 L4 透传，
或让 DNS 直接指向 `8443`。

后期换成域名或新端口时，面板会在 `welcome.endpoint` 中下发显式配置的
`SUNCROW_AGENT_URL`。agent 只接受合法的 `https://` 基址，把新地址写成
`agent.json` 的 `panel_candidate`，当前连接和旧地址继续使用。下一次自然重连
时优先尝试候选地址；mTLS 升级成功才把 `panel_url` 提升为新地址并清空候选，
失败则自动回退旧地址并保留候选，避免一次全局配置变更把内网 agent 切死。
切换期间旧地址必须保持可达；如果直接用 DNS 改解析、主机名不变，则不需要改
配置。证书仍由私有 CA 签发并按指纹校验，所以换域名不要求重新签发包含该域名
的公网证书。

`8790` 前门不要加到 Compose `ports`。它只通过 `suncrow-runner-net` 到达本地
runner，每个连接都必须带 reservation token；把它发布到宿主或公司网络会让
token 暴露在更大的攻击面上。

**实际 CLI（当前实现）**

```bash
sudo ./suncrow-runner enroll \
  --panel https://panel.example:8443 \
  --token "<one-time-token>" \
  --ca-fingerprint sha256:... \
  --data-dir /var/lib/suncrow/agent \
  --execution-mode tunnel \
  --build-channel modern
```

```powershell
.\suncrow-runner.exe enroll `
  --panel https://panel.example:8443 `
  --token "<one-time-token>" `
  --ca-fingerprint sha256:... `
  --data-dir C:\ProgramData\Suncrow\agent `
  --execution-mode tunnel `
  --build-channel modern
```

`enroll` 默认在入网后继续运行 link；`--run=false` 只写入身份。后续启动用
`suncrow-runner link --data-dir <dir>`。`--labels` 是逗号分隔的 `k=v`，
节点记录已有标签时必须与其完全一致，记录为空时才允许代理首次自报（仍需人工
批准）；`--capacity` 为 0 时使用节点记录值。当前二进制提供
`pivot-fingerprint`、`install-service` / `uninstall-service`；尚未提供
`doctor`、`rotate-cert` 子命令。回连默认直连；内网出站受限时可使用
`--proxy` / `--persist-proxy`（SOCKS5 / HTTP CONNECT，见 51 节），无需再
手搭 SSH 隧道。

面板生成安装命令时提供两种形态：

- **一键脚本**（兼容字段 `command_linux` / `command_windows`，新字段
  `one_click_linux` / `one_click_windows`）：从
  `GET /api/proxy/agent/{channel}/{os}/{arch}?token=...` 下载匹配当前架构的
  二进制到临时文件，校验 SHA-256 后安装到固定路径并清理临时文件，然后从固定
  路径执行 `enroll --run=false`，再用 `install-service` 注册并启动服务。
- **分步命令**（UI“分步命令”使用 `direct_download_command_linux` /
  `direct_download_command_windows`、`direct_run_command_linux` /
  `direct_run_command_windows` 与 `direct_binary_linux` /
  `direct_binary_windows`）：第 1 步只把匹配架构的二进制下载到当前目录，不要求
  固定安装路径；第 2 步用相对 `--data-dir`（`./suncrow-agent` /
  `.\suncrow-agent`）执行前台 `enroll`（默认 `--run=true`），不注册系统服务，
  关闭终端即停止；回连后在节点页批准即可。Linux 无需 root；Windows 受数据目录
  ACL 约束仍需管理员 PowerShell。两步可分别复制、分开执行；token 过期后重新
  生成命令即可复用已下载的二进制。未内置二进制的通道会提示把发布文件放到当前
  目录并保持文件名。
- **固定路径分步安装**（兼容字段 `download_command_linux` /
  `download_command_windows` 与 `setup_command_linux` /
  `setup_command_windows`）：保留原有“下载/校验并安装到固定路径 → enroll
  `--run=false` → install-service → 启动服务”的两步持久化流程，供旧 API 调用方
  使用。

一键脚本和固定路径分步安装使用的固定路径为：

- Linux：`/usr/local/bin/suncrow-runner`（legacy 为
  `/usr/local/bin/suncrow-runner-legacy`）；
- Windows：`C:\Program Files\Suncrow\suncrow-runner.exe`（legacy 为
  `C:\Program Files\Suncrow\suncrow-runner-legacy.exe`）。

systemd unit 和 Windows 服务镜像路径都指向固定安装路径，脚本不会把服务注册到
`/tmp` 或 `%TEMP%` 中的临时文件。Linux 支持 amd64/arm64，Windows 支持 amd64；
只有当镜像内置对应二进制且 SHA-256 计算成功时 `auto_download_*` 才为 `true`。
未内置二进制时（例如默认未打包的 legacy 通道），第 1 步会从当前目录的发布包
文件安装到同一固定路径，再执行第 2 步。legacy Linux 仅支持前台 `enroll`，
不提供 `install-service`；legacy Windows 与 modern Windows 都注册为
`SuncrowAgent` 服务。

安装命令内联了一次性 token。它 15 分钟内有效且只能使用一次，但仍应避免把
命令写进脚本、工单或 shell 历史；需要自动化时用 `--token-file` 从临时文件或
stdin 读取。

Windows Server 用同一个 exe 注册为服务：

```powershell
.\suncrow-runner.exe enroll `
  --panel https://panel.example:8443 `
  --token "<one-time-token>" `
  --ca-fingerprint sha256:... `
  --data-dir C:\ProgramData\Suncrow\agent `
  --execution-mode tunnel `
  --build-channel modern `
  --run=false

.\suncrow-runner.exe install-service --data-dir C:\ProgramData\Suncrow\agent
sc.exe start SuncrowAgent
```

服务固定名为 `SuncrowAgent`，默认以 LocalSystem 启动，日志追加到
`<data-dir>\agent.log`；卸载用
`.\suncrow-runner.exe uninstall-service`。服务启动参数只保存 data-dir 和
server-name，enrollment token 不写入服务配置。

**Windows compatibility 通道（Server 2008 R2 SP1 / 2012 R2）**

Go 1.20 是最后支持 Windows 6.1/6.3 的工具链，而主模块要求 Go 1.26 并使用
`os.Root` 等新 API。因此 legacy 是独立模块 `legacy/agent`，复制同一份
`link` wire 协议和 egress 策略，只保留 tunnel 能力；它不能执行任务、读写
TaskFS、启动 pivot 或注册 worker。

```bash
./scripts/build-legacy-agent.sh
# 产物：dist/suncrow-legacy-windows-amd64.zip
#       dist/suncrow-legacy-linux-amd64.zip
```

```powershell
.\suncrow-runner-legacy.exe enroll `
  --panel https://panel.example:8443 `
  --token "<one-time-token>" `
  --ca-fingerprint sha256:... `
  --data-dir C:\ProgramData\Suncrow\agent `
  --execution-mode tunnel `
  --build-channel legacy `
  --run=false

.\suncrow-runner-legacy.exe install-service --data-dir C:\ProgramData\Suncrow\agent
sc.exe start SuncrowAgent
```

面板在 `build_channel=legacy` 节点的安装命令中自动使用
`suncrow-runner-legacy.exe`。enroll 会拒绝 `worker` 或 `modern` 参数，避免
把兼容二进制接到错误的节点记录上。legacy 的 `uninstall-service --purge`
只删除 data-dir（没有 Docker 状态可清理）。

## 0. 范围与非目标

### 0.1 范围

- 一套 Suncrow 控制面，单租户，内部团队使用。
- 多个目标公司，每个公司可以有一个或多个内网网段。
- 任务（task）是唯一工作单元，不引入项目（project）或评估（engagement）。
- 操作员可以手动把 agent 放进目标公司网络。agent 有两种模式：
  `worker` 负责执行任务，`tunnel` 只提供受控出站通道。
- 用户可见的产品能力叫“内网代理”，部署后的 agent 记录叫“代理节点”；代理节点
  按用途分为“执行节点（worker）”和“出口节点（tunnel）”。
- agent 只出站连接控制面，不开入站编排端口。
- Linux 和 Windows 都支持单文件 agent。P1 的 Windows 只做 `tunnel`；
  Windows Server 2016+ 使用 `suncrow-runner.exe`（modern），Server 2008 R2
  SP1 / 2012 R2 使用 `suncrow-runner-legacy.exe`（Go 1.20，tunnel-only）。
  两者都只安装一个文件就能接入，不需要 Docker、WSL2、Python、.NET 运行时或
  本地工具链。

### 0.2 非目标

- 多租户 SaaS、计费、自助注册。
- 把 Web 控制台暴露到公网的内网穿透。
- 通用 C2 / implant 框架。
- 自动跨 agent 迁移任务。
- 默认提供 agent 上的任意交互式 shell。
- 独立的“子公司”“网段”“项目”数据模型。

## 1. 背景与现状差距

Suncrow 现有的执行链是“面板拨 runner”：

- 单一 runner 地址：`SUNCROW_RUNNER_URL` 在启动时读取一次
  （`cmd/suncrow/main.go:275`、`sandbox/types.go:117`）。
- 面板通过 HTTP 直接调用 runner 的 `:8789`
  （`sandbox/client.go`），runner 必须对面板可达。
- 面板和 runner 默认共享 `./data/tasks`
  （`docker-compose.yml:131`），远端部署后文件管理、上传、截图会失效。
- 录制代理在面板侧，sandbox worker 只走 egress proxy；
  远端执行点的 HTTP 流量不会进入现有录制链路。
- scope 随每次 exec 下发，由 runner 侧 egress proxy 执行
  （`agent/sandbox.go:126`、`sandbox/policy.go:311`），这部分设计是正确的，应保留。

因此，远程执行不是“加一个隧道”就结束，而是要把执行点、证据、工作区、身份和
调度一起补齐。

## 2. 需求

### 2.1 功能需求

1. 操作员可以为一个公司创建一个 agent，并手动部署到该公司网络；创建时选择
   `worker` 或 `tunnel`。
2. agent 只出站连接控制面，不需要在目标网络开放入站端口。
3. 每个 agent 有独立身份，可批准、排水、吊销，不使用全局共享密钥。
4. 任务只能使用同公司的在线 agent，并在启动后粘住执行节点（worker）和
   出口节点（tunnel）。
5. 一个公司可以有多个 agent，用标签区分办公网、工厂网、云上 VPC 等。
6. scope 在执行点强制，agent 不能扩大 scope。
7. 证据按执行模式采集：`worker` 模式下在 worker 执行点采集；`tunnel`
   模式下由 panel 侧 egress connector 采集 HTTP(S) 正文，tunnel agent 只记录
   连接元数据。面板只接收可校验的对象。
8. 任务工作区在远端可用，文件管理、上传、截图不因远端部署失效。
9. 断线、agent 崩溃、面板重启后，任务状态可恢复且不产生重复执行。
10. 操作员能看到“哪些公司的哪些网段现在可测、哪些缺口、哪些越界”。

### 2.2 非功能需求

- **失败关闭**：没有本地降级，没有 best-effort 执行。
- **可审计**：注册、批准、连接、分配、排水、升级、吊销都有记录。
- **可扩展**：几十个公司、上百个 agent、每个 agent 多个并发任务。
- **可运维**：版本、容量、证书、磁盘、时钟偏差、采集积压都可见。
- **可测试**：有 fake agent、断线注入、重复 exec、scope 收窄等测试。
- **跨平台**：Linux 和 Windows 共享 link、身份、scope 和审计语义；平台差异集中在
  构建、服务、密钥存储和升级。P1 的 Windows 不承担工具执行。

### 2.3 硬约束

- 一个 agent 只属于一个公司。
- 一个任务只属于一个公司。
- 任务启动后绑定至多一个 worker 和至多一个 tunnel，不自动迁移。启动前改绑必须
  显式操作并审计。
- 不引入 `sites`、`projects`、`engagements`、`subsidiaries`、`tenant_id`。

## 3. 术语与实体

| 术语 | 含义 |
| --- | --- |
| Panel | Suncrow 控制面。持有 PostgreSQL、UI、LLM 密钥和任务状态。 |
| Agent | 长期节点，复用 `suncrow-runner`，增加 link 模式；分为 `worker` 或 `tunnel`。 |
| 内网代理 | 用户可见的产品能力名称；把代理节点放进目标公司内网，为任务提供执行环境和出口链路。 |
| 代理节点 | 用户可见的节点名称；对应 `runners` 表的一行，类型为 `worker` 或 `tunnel`。 |
| 执行节点 | 代理节点类型；`execution_mode=worker`，负责执行任务和 TaskFS。 |
| 出口节点 | 代理节点类型；`execution_mode=tunnel`，只提供受控 HTTP CONNECT / SOCKS5 TCP egress。 |
| 网络覆盖 | 用户可见的派生视图；展示授权 scope 与可达代理节点的覆盖、缺口、越界和未验证状态。 |
| Runner | 内部持久化、调度和 agent 二进制术语；不是 UI 菜单名，不直接暴露给最终用户。 |
| Worker | 执行节点；P1 是 Linux 容器运行时，也可以是 panel 本地 worker。 |
| Tunnel | 只提供受控 HTTP CONNECT / SOCKS5 TCP egress 的 agent；不执行命令、不建工作区。 |
| Task | 唯一工作单元，属于一个公司，运行期间绑定执行路径和可选出口节点。 |
| Company | 资产图里的 `companies` 行，是唯一组织实体。 |
| Label | agent 的调度标签，例如 `network=office`、`region=cn-east`。 |
| Link | agent 主动发起的、双向认证的控制连接。 |

### 3.1 实体关系

```text
Company (companies)
  ├── Assets (company_id)
  ├── Scope (company_id)
  ├── Agents (company_id)
  │     └── Reachability (runner_id, cidr)
  └── Tasks (company_id, runner_id?, egress_runner_id?)
        └── Evidence (task_id, company_id)
```

### 3.2 公司层级

公司默认是扁平列表。如果需要集团汇总，只在 `companies` 上加可选
`parent_id`，不引入新表。执行、调度、scope 仍然只看 `company_id`。

## 4. 设计不变量

以下规则不可协商，任何实现变更都必须保持：

1. agent 只出站，不向控制面或目标网络暴露编排端口。`tunnel` 也不在本机开
   SOCKS5/HTTP 代理监听端口，代理流只能由 panel 在既有 mTLS link 上打开。
2. 一个 agent 只属于一个公司；A 公司的任务不能跑在 B 公司的 agent 上。
3. 每个 agent 独立证书，不使用跨主机共享的 agent 密钥。
4. 注册必须显式：token → `pending` → 操作员批准 → `online`。
5. `execution_mode` 在创建时确定，`worker` 与 `tunnel` 不互换。任务启动时绑定
   执行 worker 和出口 tunnel，不静默迁移。
6. `tunnel` 不能执行 `exec`、不能读写 TaskFS、不能启动 browser/MCP；收到这些请求
   必须拒绝，而不是本地降级。
7. scope 按任务冻结，并在 worker egress proxy、panel EgressConnector 和 tunnel
   egress policy 多重执行；任务容器默认没有到目标或 panel 的直连路径，只能经
   任务代理出站。
8. 证据在流量发生地采集；tunnel agent 只记录连接元数据，不冒充正文证据的采集点。
9. 面板不伪造、不推断未收到的证据。
10. agent 不创建任意隧道；tunnel 只为已绑定任务、已冻结 scope 提供会过期的
    TCP egress。P1 不做 UDP、BIND、raw SYN 或 PCAP。
11. 所有状态变化可审计。
12. 失败关闭，不本地降级。

## 5. 总体架构

```text
┌──────────────────────── Panel ────────────────────────┐
                    │ RunnerHub  Router  Scheduler                  │
                    │ TaskFS     Evidence  EgressConnector          │
                    │ Local Linux Worker（现有 compose runner）     │
                    └──────▲────────────────────────┬───────────────┘
                           │ mTLS 反连              │ proxy 流 / 受控 egress
        ┌──────────────────┴──┐           ┌─────────▼──────────────────┐
        │ Worker A（公司甲）    │           │ Tunnel A（公司甲 Windows）  │
        │ execution_mode=worker│  egress   │ execution_mode=tunnel      │
        │ docker / k8s         │──stream──▶│ 单 exe，无 Docker          │
        │ ├ task worker        │           │ ├ proxy stream             │
        │ ├ TaskFS             │           │ ├ scope/DNS/audit          │
        │ └ capture proxy      │           │ └ 无 task workspace        │
        └──────────────────────┘           └────────────────────────────┘

        当前：Panel local worker --sandbox egress proxy--> 目标网段
        当前：网络覆盖探活 ------proxy 流------> Tunnel A --> 目标网段
        目标：Worker A task --egress 流--> EgressConnector --proxy 流--> Tunnel A --> 目标网段
```

五个平面分开：

| 平面 | 职责 |
| --- | --- |
| 控制面 | 注册、心跳、任务下发、scope 更新、吊销、调度 |
| 数据面 | exec RPC、文件、日志、大对象传输、worker `egress` 流、tunnel proxy 流 |
| 采集面 | worker 模式在 worker 侧 MITM/PCAP；tunnel 模式正文在 panel EgressConnector 采集，tunnel 只记连接审计 |
| pivot 面 | P1 只有任务绑定的受控 egress；P3 才做多跳 pivot |
| 工具面 | 决定每个工具在 panel、Linux worker 还是 worker agent 执行；tunnel 不执行工具 |

### 5.1 工具执行位置

远端 agent 上线后，最大的风险不是链路，而是“工具还在 panel 上跑”。必须显式规定：

| 工具/能力 | 执行位置 | 原因 |
| --- | --- | --- |
| Bash | worker（Linux agent 或 panel 本地 worker） | `tunnel` 不执行命令 |
| Read / Write / Edit / List | worker 工作区（经 TaskFS） | 必须和 Bash 读写同一份工作区；tunnel 无工作区 |
| WebFetch | worker 侧 fetch；tunnel 模式下由 panel 侧 fetch 或 worker 的 `egress` 流汇入 panel connector | 取决于执行模式；tunnel 模式正文只在 panel 侧采集 |
| custom HTTP tool | 同 WebFetch | 不允许绕过 tunnel scope |
| Browser / Playwright MCP | worker agent 侧浏览器，P2 | tunnel 模式不支持，preflight 拒绝 |
| stdio MCP | worker agent 侧 MCP supervisor，P2 | tunnel 模式不支持 |
| HTTP MCP | 按 server 配置：panel 或 worker agent | 内网 MCP 不能落到 tunnel agent |
| planner / LLM / DB / report / notify | panel | 不需要目标网络 |
| OSINT enrichment | panel | 访问的是公网数据源 |

`tunnel` 不是执行点。它没有 Bash、TaskFS、browser、MCP 或 PCAP 能力；任何需要
这些能力的任务必须绑定 `worker`，或者使用 panel 本地 worker。P1 必须先落
Bash + TaskFS；WebFetch / browser / MCP 的 worker agent 侧执行可以分阶段，但在
它们完成前，远端任务不能声称具备这些能力，UI 要明确降级。

远端 worker 绑定 tunnel 时，task 容器不直接访问目标，也不直接连接 panel。
worker agent 在任务网络内提供 `egress` 桥接（见 13.2 和 41.5.2），由它经既有
mTLS link 打开 `egress` 流；panel EgressConnector 再打开 `proxy` 流到 tunnel。
这样既不要求公司网络放通第二个入站端口，也不允许 worker 绕过 connector 直连。

同一规则适用于 panel 本地 worker 和直接 egress 的 worker：每个任务容器使用独立
internal network / NetworkPolicy，默认路由只指向任务 egress/capture 代理，不能
直连目标或 panel。否则 `HTTP_PROXY` 只是提示，不是安全边界。

## 6. 公司与 agent 模型

### 6.1 公司

- 复用 `companies`，不新增组织表。
- `company_scope` 继续作为授权范围。
- 可选 `parent_id` 用于集团汇总。

### 6.2 agent

- 必须绑定 `company_id`。
- `execution_mode` 只能是 `worker` 或 `tunnel`，创建后不可修改。
- `worker`：执行任务，`backend` 为 `docker` 或 `kubernetes`，能力至少包含
  `exec`；P1 远端 worker 还必须上报 `egress`，用于把 task 流量经 link 送到
  panel EgressConnector。可选 `taskfs/fetch/browser/mcp/pcap`。
- `tunnel`：只提供 `proxy` 和 `connect`，不设置 worker image，不要求 Docker，
  不创建任务工作区。P1 的 Windows Server 全部走这个模式。
- 用 `labels` 表达网段和位置，例如：
  `{"network":"office","region":"cn-east"}`。
- 一个公司可以有多个 agent；一个 agent 只服务一个公司。
- agent 是一个持续运行的进程，不是每个任务启动一个；但部署可以是一次测试窗口的
  临时节点，不必长期常驻。
- 同一公司的多个 agent 通过 `capacity` 和标签参与调度。

### 6.3 任务

- `tasks.company_id` 已存在。
- 新增 `tasks.runner_id`（执行 worker，可为空）和 `tasks.egress_runner_id`
  （出口 tunnel，可为空）。`runner_id` 为空且 `egress_runner_id` 非空时，工具在
  panel 本地 worker 执行，流量经 tunnel 出国。
- 派生字段 `execution_plane`：`runner_id` 为空为 `panel`，非空为 `runner`。
  secret lease、capture CA 注入和证据归属都按这个字段分流，不再靠“猜 runner_id
  是否为空”。
- 调度器写入两个字段都是候选绑定；worker `prepare` 和 tunnel `egress prepare`
  接受并进入 `dispatched` 后粘住。若两者都存在，必须属于同一 `company_id`。
- P1 不允许已 dispatch/running 的任务改派；`prepare` 在创建容器前被拒绝时，
  才允许清绑定重新排队并审计。tunnel 断线按任务暂停处理，不自动换 tunnel。
- 跨公司任务不允许；需要集团级测试时拆成多个任务，在报告层汇总。

## 7. agent 生命周期

```text
pending ──approve──▶ approved ──link──▶ online ──drain──▶ draining ──▶ offline
   │                     │                  │                              │
   └────reject───────────┴──revoke──────────┴──────────revoke──────────────┘
                                                   revoked (terminal)
```

| 状态 | 含义 | 允许操作 |
| --- | --- | --- |
| `pending` | 记录已创建；可能尚未 enroll，或证书请求已提交等待批准。 | 生成 token、批准（仅已 enroll）、拒绝 |
| `approved` | 证书已签发，允许连接。 | 连接、吊销 |
| `online` | link 正常，心跳新鲜。 | 运行任务、排水、吊销、升级 |
| `draining` | 不接受新任务，已有任务完成或取消。 | 取消任务、升级、吊销 |
| `offline` | 心跳超时。 | 重连、吊销 |
| `revoked` | 证书和会话失效，身份终止。 | 无；重新注册新 agent |

批准只能由面板侧操作员完成，agent 不能把自己从 `pending` 变成 `approved`。

`status` 是运行时/链路状态，`desired_state` 是操作员意图（active/
draining/revoked）。掉线只改 `status=offline`，不改 `desired_state`；重连后按
`desired_state` 恢复为 `online` 或 `draining`，避免排水意图被一次断线抹掉。

## 8. 身份与注册

### 8.1 创建 agent 记录

操作员在面板创建：

```text
name       = "company-a-office"
company_id = 101
labels     = {"network":"office","region":"cn-east"}
capacity   = 2
```

面板生成一次性 enrollment token：

- 256 位随机值，只存 SHA-256 哈希，校验用常量时间比较；
- TTL 15 分钟，单次使用；
- 绑定 agent 记录和 `company_id`；
- 使用、过期或吊销后立即失效。

### 8.2 Bootstrap

操作员把命令复制到目标公司主机：

```bash
sudo ./suncrow-runner enroll \
  --panel https://suncrow.hq.example:8443 \
  --ca-fingerprint sha256:... \
  --token "<one-time-token>" \
  --data-dir /var/lib/suncrow/agent \
  --execution-mode worker
```

agent 本地生成密钥对，私钥不出主机；发送 CSR 和 token。面板校验 token，
签发客户端证书：

- URI SAN `urn:suncrow:agent:<uuid>`；
- 90 天有效期；
- 面板 CA 签发；
- 不允许代表其他 agent。

证书、私钥、CA 存放在 `--data-dir`，权限 `0600`。

目标主机不能直连 panel agent-link 时，可在 enroll 命令追加 `--proxy`（或设置
专用环境变量 `SUNCROW_CONNECT_PROXY`），enroll 与后续 link 共用同一出口；
默认不落盘，显式加 `--persist-proxy` 才写入 `agent.json`。无需操作员手搭
SSH 隧道；代理协议、持久化和安装流程见 51 节。

### 8.3 轮换与吊销

- 到期前 30 天开始续期，使用当前证书做 mTLS 认证。
- 续期时签发新 serial，旧 serial 保留短暂重叠窗口。
- 吊销写入 `revoked_at`，作废 serial，并关闭活动 link。
- 每次连接都检查数据库中的 serial；CRL 作为纵深防御，不是权威来源。
- 吊销不删除任务历史和证据。

## 9. 链路协议

### 9.1 传输

- TLS 1.3 + mTLS。
- agent 到面板一条出站 TCP，默认 8443。
- 支持经 SOCKS5/SOCKS5h 或 HTTP CONNECT 出站代理到达 panel（可选，见 51 节），
  以及定制 CA、SNI。
- agent 必须校验证书或 bootstrap 时固定的 CA 指纹。

### 9.2 握手

```text
Agent → Panel: Hello {
  agent_id, epoch, version, labels, capacity, execution_mode, backend
}
Panel → Agent: Welcome {
  session_id, heartbeat_seconds, max_streams, protocol_version
}
```

- `epoch` 是单调递增的启动计数；新 epoch 取代旧会话。
- `protocol_version` 协商；主版本不匹配拒绝连接。
- `execution_mode` 为 `worker` 或 `tunnel`；`backend` 对 worker 为 `docker`/
  `kubernetes`，对 tunnel 为空。模式必须与 enroll 时一致。

### 9.3 多路复用与流类型

握手后使用 yamux 多路复用。下表的“流类型”是逻辑分类；`rpc`、`file`、`tool`
都承载标准 HTTP/1.1 请求，因此现有 runner HTTP API 和 `sandbox.Client` 的
请求形状不变。协议细节见 41 节。

| 流类型 | 数值 | 用途 |
| --- | --- | --- |
| `control` | 1 | 控制消息与 ack |
| `log` | 2 | 执行输出、采集状态流 |
| `proxy` | 6 | tunnel 输出的受控 HTTP CONNECT/SOCKS5 TCP 流 |
| `egress` | 7 | worker 发起的任务级上行流：把 task 的 HTTP CONNECT、明文 HTTP 代理或 SOCKS5 字节送到 panel EgressConnector |
| `http` | 8 | panel 打开的 runner HTTP 请求：`/v1/health`、`/v1/tasks/{id}/exec` 等；一个流承载一个 HTTP/1.1 请求 |
| `pivot` | 5 | 保留给控制面批准的多跳流；P3-lite 的 agent-to-agent TCP pivot 不复用此编号 |
| `file` / `tool` | — | 工作区、fetch/browser/MCP 的后续 HTTP/原始流切片；P1 尚未分配 kind |

现有 runner HTTP API 保持向后兼容，只做增量字段和新增命名空间。面板替换传输层：
`routingSandboxClient` 为每个 worker 构造一个 `http.Transport`，其
`DialContext` 忽略 URL host 并打开该 agent 的 yamux `kind=8` 流；
`sandbox.Client` 的 `Health/Exec/Kill/Delete` 签名不变，只增加可选构造器。
P1 实际使用 `kind=8`（不是另起一个 RPC 协议）；worker 侧把该流交给现有
`http.Server` + runner handler，`sandbox.Client` 只替换 `DialContext`。

### 9.4 心跳与重连

- 应用层心跳每 5 秒，携带健康、容量、版本。
- 连续 2 次丢失标记 `offline`，5 秒宽限期后暂停任务（总计约 15 秒）。
- 重连指数退避：1 秒到 60 秒，带 jitter。
- 重连后 worker 按 label 接管容器。agent 在进程生命周期内只构建一次 worker
  runner，link 重建不会丢弃 Docker backend、已接管容器或 exec 幂等缓存。
- worker 每次重新 attach 时 panel 先暂停其绑定任务，然后按原
  `worker + tunnel` 组合异步重跑一次 preflight：重新校验授权、24 小时可达性
  和容量，签发新 token，并重新安装 tunnel reservation 与 worker bridge。
  明文 token 不落库/落盘，因此不复用旧 token。恢复成功后任务仍是 paused，
  操作员 resume 即可，不再需要重新 preflight；任一步失败则保持 paused 并
  释放新 reservation，等待人工处理。
- 在途 exec 结果写本地 spool，agent 重启后同一 `exec_id` 仍可回放。

### 9.5 幂等

每个 `ExecRequest` 带 `exec_id`。当前实现由模型 tool-use id 生成，限制为
1–200 字节的 `[A-Za-z0-9_.-]`，按 `task_id + exec_id` 去重。agent：

- 内存缓存 15 分钟、最多 1024 条/32 MiB，并发同 `exec_id` 只允许一个
  leader 执行，其余等待同一结果；
- 成功结果原子写入本地 spool（默认 7 天/256 MiB，0600），进程重启后仍可
  回放；任务删除时一并清理；
- 失败/超时不写 spool，允许重试；
- 同一个 `exec_id` 不启动第二个进程。

这样面板重试不会造成重复副作用。

### 9.6 控制消息

链路不只承载请求/响应。以下控制消息必须能由 panel 主动下发，并有 ack：

| 消息 | 作用 |
| --- | --- |
| `scope_update` | 任务 scope 变更；agent 立即更新 policy，扫一遍活跃流并关闭越界连接后再 ack |
| `egress_release` | 任务结束、取消或暂停时释放 tunnel 出口 |
| `drain` | 停止接收新任务，已有任务继续 |
| `revoke` | 立即关闭链路并拒绝重连 |
| `kill_task` / `delete_task` | 终止或清理指定任务容器 |
| `rotate_cert` | 触发证书轮换 |
| `reachability_probe` | 请求重新上报或探活可达网段/域名 |
| `revoke_secrets` | 立即清除 agent 内存中的指定 secret lease |
| `evidence_ack` | panel 已验签入库，agent 可 GC 对应 manifest/blob |
| `reconcile` | 断线后对齐容器、exec、reservation 和活跃 egress/proxy 流 |
| `state_snapshot` | outbox 过期后的全量状态对齐；按 48 KiB 分片 |

控制消息带单调序号；agent 断线重连后从最后 ack 序号继续。不能依赖“下一次 exec”
才生效，否则 scope 收窄和吊销会留下窗口。新 agent 在 Hello 里声明
`control_protocol=1`，panel 用 `{v,seq,id,type,sent_at,body}` envelope 写入
outbox；未声明的旧 agent 继续收扁平消息，panel 同时接受 `ack` 和
`egress_ack` 两种 ack 类型，避免升级窗口内失联。

`state_snapshot` 只在无法证明增量连续时发送：outbox 有已过期未确认消息、
agent 的 `last_control_seq` 高于 panel、或待重放队列头部是未完成快照。
消息固定小于 48 KiB，按 `snapshot_id/chunk_index/chunk_total` 分片；中间片
ack `applying` 且不推进水位，最后一片才应用并 ack 自己的 `seq`。agent 全量
替换 tunnel reservation 后关闭不再允许的活跃上游；worker 快照清空 grant 和
bridge，panel 对暂停任务重新 preflight 后再发放新 token。快照失败不推进
ack 水位，panel 关闭 link 并在下一次连接重新生成，绝不以半套状态继续执行。

`egress_prepare` / `egress_reservation` 是带 `request_id` 的控制消息，panel 只有在
收到对应 `ack` 后才认为安装成功；tunnel 出口的预留、token hash、revision
和 scope 都走这条同步确认。`egress_release` 不需要 ack，失败由 reservation 过期
和 `reconcile` 兜底。避免同一语义同时存在 HTTP 与 control 两条写入路径。

## 10. 任务调度

### 10.1 资格

调度器把“执行节点”和“出口节点”分开选择。执行节点可以是 panel 本地 worker，
也可以是 `execution_mode=worker` 的远程 agent；出口节点只能是
`execution_mode=tunnel` 的 agent。

执行节点可用，必须同时满足：

- `tasks.company_id` 非空（远程任务不允许无公司任务）；
- 如果使用 panel 本地 worker：本地 worker 已启用且健康，任务工作区可写；
- 如果使用远程 worker：`runners.company_id = tasks.company_id` 且
  `execution_mode='worker'`；
- 状态 `online`（或允许收尾的 `draining`）；
- 标签匹配；
- 任务的 `required_capabilities` 被 worker 的 `capabilities` 覆盖；
- 任务绑定 tunnel 且使用远程 worker 时，worker 必须上报 `egress` 能力；没有
  `egress` 的旧 worker 只能执行本机直连任务，不能伪装成 tunnel 任务；
- 运行中任务数小于 `capacity`；
- 证书有效且未吊销。

出口节点可用，必须同时满足：

- `execution_mode='tunnel'` 且 `company_id = tasks.company_id`；
- 状态 `online`，证书有效且未吊销；
- 任务的 CIDR/IP scope 被该 tunnel 的新鲜 `runner_reachability` 覆盖；domain
  scope 有 24 小时内成功的域名探活，且解析地址满足 12.2 的规则。无法确认时进入
  preflight 阻断，不静默调度；
- tunnel 已预留出口流数加上本次 preflight 请求的 `max_streams` 不超过
  `capacity`（tunnel 的 `capacity` 单位是并发 proxy 流，不是任务数）；
- 任务需要的协议/端口能力被 tunnel 支持；P1 只支持 TCP。

如果任务不需要目标网络出口，`egress_runner_id` 为空。需要内网出口的任务如果
既没有可用 tunnel，也没有能直接到达目标的 worker，则 preflight 失败。

### 10.2 绑定

- 调度器在 `prepare` 前写入 `tasks.runner_id` 和 `tasks.egress_runner_id`，作为
  候选绑定。`runner_id` 为空表示 panel 本地 worker。
- 远程 worker 的 `prepare`、panel 本地 worker 的本地 admission 和 tunnel 的
  `egress_prepare` 都接受并进入 `dispatched` 后绑定生效；任务留在该执行路径，
  直到完成或取消。
- agent 掉线只暂停任务，不迁移。
- P1 不支持已 dispatch/running 的改派；P2 才支持显式改派 + 工作区快照，并明确
  提示容器状态丢失。
- 如果任一 `prepare` 在创建容器/连接前被拒绝（容量/能力/授权/目标不可达），可以
  清除两个绑定并重新排队，必须写审计；一旦 dispatch 或容器已创建，就不再自动改派。
- tunnel 断线 15 秒内任务暂停，保留 worker 容器和工作区；tunnel 重连后重新校验
  scope/revision 再恢复，不自动换 tunnel。

### 10.3 无可用 agent

任务进入队列或暂停，并带明确原因：

```text
no_worker: no eligible execution worker for company=101 labels={"network":"factory"}
no_tunnel: no eligible egress tunnel for company=101
```

UI 必须展示原因和 bootstrap 入口，不能静默等待。

### 10.4 容量与并发

- `capacity` 的单位由 `execution_mode` 决定：
  - `worker`：最大并发任务/容器数；
  - `tunnel`：最大并发 `proxy` 流数，不是最大任务数。
- `runner_quotas.max_tasks` 只约束 worker；tunnel 使用
  `runner_quotas.max_proxy_streams` 和 `max_streams_per_task`。`capacity` 必须
  不大于对应的硬上限；调度器以更小值为准。
- 一个 tunnel 任务在 preflight 时按请求的 `max_streams` 预留出口容量，
  不是按 1 个任务预留。预留失败返回 `egress_capacity`，任务不启动，不能先跑
  再撞上限。
- 调度器按公司、标签、容量过滤，再按负载最低选择。
- 一个公司的任务不能占满其他公司的 agent，因为 agent 本身就按公司隔离。

## 11. 网络模型

### 11.1 三层连通性

| 层 | 路径 | 归属 |
| --- | --- | --- |
| 控制层 | agent → 面板，出站 TLS | 本文设计 |
| worker 执行层 | worker → 目标网段 | 公司路由、ACL、worker 放置 |
| tunnel 出口层 | panel egress connector → tunnel → 目标网段 | tunnel 放置、公司路由、ACL |
| 操作层 | 操作员 → 面板 | 总部内网/VPN |

link 只解决控制层。tunnel 只把已绑定任务的 TCP 流量送到它能路由的网段，不会
让 agent 凭空到达所有网段，也不提供 UDP/raw 转发。

### 11.2 可达性

`worker` 或 `tunnel` 启动时上报：

- 接口地址；
- 路由表；
- 操作员声明的网段；
- 对少量关键目标的探活结果。

写入 `runner_reachability`。一条记录要么是 CIDR/IP，要么是一个具体域名的
探活结果；域名策略本身仍由冻结的 scope 判定，这张表只回答“某个节点最近是否
真的解析并到达过它”：

```sql
runner_reachability(
  runner_id UUID,
  kind TEXT,                -- cidr | domain
  value TEXT,               -- cidr 文本或具体域名；不是通配符
  cidr CIDR,                -- kind=cidr 时非空
  resolved_ips INET[],      -- kind=domain 时记录本次探活结果
  source TEXT,              -- reported | declared | probe
  port INT,                 -- cidr 为 0；domain 为本次 TCP 探活端口
  last_verified_at TIMESTAMPTZ,
  latency_ms INT,
  PRIMARY KEY (runner_id, kind, value, source, port)
)
```

不要上报默认路由、loopback、link-local、multicast 作为“可达网段”；默认路由不是
覆盖声明。`declared` 只是声明，不等于已验证；调度和 preflight 只使用未过期
（默认 24 小时）的 `probe`/`reported` 记录。

域名覆盖不能从路由表推导。`worker`/`tunnel` 的 `doctor`、preflight 或
`reachability_probe` 对具体域名和端口做一次解析和 TCP 探活，成功后才写
`kind=domain` 的记录；记录 `value` 是实际探测的 hostname（例如
`www.example.com`），不是 `example.com` 这个后缀。覆盖 API 用 12.2 的后缀匹配
把具体 host 归到授权域名下，但不会把一次 `www` 探活扩展成“所有子域已验证”。
`resolved_ips` 必须同时满足 12.2 的私网/CIDR 和禁止地址规则；只解析到禁止地址
不算覆盖。

域名探活用 `port` 记录本次 TCP 探测端口，默认 443；coverage 的
`covered` 只表示该端口至少探活成功，不表示任务要求的 80/445/3389 等端口都可用。
preflight 必须按任务端口再次判定，不能把一次 443 探活扩展成“域名全端口可达”。

`overreach` 只对 CIDR/IP 有意义：节点上报的可达网段没有被授权 CIDR 完全覆盖时
才产生越界行。域名不做“越界发现”，因为节点不会主动枚举未授权域名；未授权域名
只会在 egress 时被拒绝并记审计。

不要对整段做 aggressive 扫描来“证明可达”。用路由信息、少量探活和任务失败反馈
维护可信度。

### 11.3 pivot

如果 agent 到不了某个网段：

1. 把 agent 放到能路由的主机；或
2. 从能到达的 agent 建一个已批准的 pivot（P3）。

P1 的任务级 tunnel egress 不是 pivot：它只有一跳、只服务一个绑定任务、只支持
TCP、不能链式转发。

P3-lite 已落地一条 agent-to-agent 的 TCP pivot 链：

```text
panel → tunnel/agent B（入口）→ pivot agent C → pivot agent D → target
```

流量不再绕回 panel：每个下游 agent 在自己的内网地址上监听一个 pivot 端口，
上游 agent 用独立 token 连接下一跳。入口 agent 仍然只通过 panel 下发的
`proxy` 流接收任务，pivot 端口只承载已经过入口 scope 校验的 TCP 连接。

#### 11.3.1 每跳安全边界

- **默认关闭**：只有显式配置 `SUNCROW_PIVOT_LISTEN` 才监听；只有显式配置
  `SUNCROW_PIVOT_NEXT` 才把本 agent 的任务 egress 交给下一跳。
- **TLS 1.3 + 指纹固定**：pivot 监听器首次启动生成自签名证书，上游必须配置
  `SUNCROW_PIVOT_NEXT_FINGERPRINT=sha256:<hex>`。指纹不匹配直接断开，不降级到
  明文 TCP。
- **双向 HMAC 认证**：token 不放在首包，也不写日志。服务端先证明自己持有
  token，客户端再证明自己持有 token；请求 JSON 参与 HMAC，重放和中间人无法
  伪造下一跳。
- **独立 token**：每一跳一个 token 文件，不复用 panel 的 enrollment token、
  egress token 或 agent 私钥。
- **独立 scope**：每一跳用自己的 `SUNCROW_PIVOT_SCOPE_DOMAINS/CIDRS` 再做一次
  `sandbox.EgressPolicy` 校验；入口 scope 和下游 scope 是交集，任何一跳都不能
  扩大范围。
- **目标二次校验**：最终跳返回实际解析到的 IP；每一级上游都用
  `AllowsResolvedTarget` 再检查一次。字面 IP 如果被下游改写成另一个地址，
  直接拒绝。
- **来源限制**：非 loopback 监听必须配置
  `SUNCROW_PIVOT_ALLOWED_SOURCES`；绑定 `0.0.0.0`/公网地址必须显式
  `--pivot-allow-public`，否则拒绝启动。
- **生命周期**：每次 link 在线会话的监听器有 `SUNCROW_PIVOT_TTL`（默认 1h，
  最长 168h），每连接还受请求 deadline 和 24h 上限约束；
  `SUNCROW_PIVOT_MAX_CONNS` 限制并发。pivot 监听器随 panel link 断开而关闭，
  不会在 agent 离线时继续转发。
- **环路与跳数**：请求携带节点链，重复节点返回 `chain_loop`，超过 8 跳返回
  `hop_limit`。
- **失败关闭**：下一跳不可达、认证失败、scope 拒绝或 TTL 过期时，当前连接失败；
  不自动回退到直连，也不把目标改由 panel 直连。

#### 11.3.2 配置

下游/最终跳：

```bash
openssl rand -base64 32 > /var/lib/suncrow/agent/pivot.token
chmod 600 /var/lib/suncrow/agent/pivot.token

SUNCROW_PIVOT_LISTEN=10.20.1.15:9443
SUNCROW_PIVOT_TOKEN_FILE=/var/lib/suncrow/agent/pivot.token
SUNCROW_PIVOT_SCOPE_CIDRS=10.30.0.0/16
SUNCROW_PIVOT_ALLOWED_SOURCES=10.20.1.0/24
SUNCROW_PIVOT_TTL=2h

suncrow-runner pivot-fingerprint --data-dir /var/lib/suncrow/agent
```

入口/中间跳：

```bash
SUNCROW_PIVOT_NEXT=10.20.1.15:9443
SUNCROW_PIVOT_NEXT_TOKEN_FILE=/var/lib/suncrow/agent/next-pivot.token
SUNCROW_PIVOT_NEXT_FINGERPRINT=sha256:<下游 pivot-fingerprint 输出>
```

中间跳同时配置 `PIVOT_LISTEN`（供更上游连接）和 `PIVOT_NEXT`（连接更下游）。
Windows 单 exe 使用同样的参数；`install-service` 只把 token 文件路径写入
服务命令行，不把 token 本身写进 SCM/systemd。

pivot TLS 证书默认有效 365 天，保存在 agent 数据目录的 `pivot/` 下。删除证书、
证书过期或更换数据目录都会生成新指纹；上游必须同步更新
`SUNCROW_PIVOT_NEXT_FINGERPRINT`，不会自动信任新证书。
Windows 上 `enroll`、`link`、`install-service` 和 Windows Service 启动时会
自动把 agent 数据目录（含 `pivot/` 和 token 文件）的 ACL 收紧为只允许
SYSTEM/Administrators，并移除继承权限；因此手动 `enroll`/`link` 也需要在
管理员终端执行。Service 以 LocalSystem 运行时自动具备访问权限。

入口 agent 默认让 reachability probe 也走同一 pivot 链，否则 panel 永远拿不到
可调度证据；需要直连证据时显式设置 `--pivot-probe-direct`。直连和链式探活
结果在当前 P3-lite 中仍写入同一个 `runner_reachability` 记录，正式控制面
版本会增加 `chain_id/hop` 维度。

#### 11.3.3 当前边界

P3-lite 的 pivot 配置来自本地参数/环境变量，尚未接入
`pivot_prepare`/`pivot_release` 控制消息，也没有 `pivot_chains` 表。它适合
“一个任务窗口内由 IT 放置并配置好一条专用链”的场景；正式版本需要把
token hash、scope、TTL、max connections 和链状态放进 outbox/`state_snapshot`，
并在任务详情页显示完整路由。P3-lite 只支持 TCP，不支持 UDP、BIND、raw SYN。
配置了 `PIVOT_NEXT` 的 agent 会把**所有**任务 egress（以及默认的 reachability
probe）交给同一条下一跳，没有按目标自动选路；需要多条链时使用多个专用入口
agent，等待控制面版本再合并调度。

## 12. 授权范围与出站控制

### 12.1 三个概念

| 概念 | 含义 | 来源 |
| --- | --- | --- |
| 授权范围 scope | 允许测哪些域名/CIDR | `company_scope` |
| 可达性 reachability | 当前 agent 实际能到哪些网段 | agent 上报 + 探活 |
| 覆盖缺口 gap | 授权了但没有 agent 能到 | scope − reachability |

### 12.2 执行规则

- 面板在任务开始时冻结 scope。
- 冻结时取 `company_scope` 与授权 `scope_snapshot`（非空时）的交集，写入现有
  `task_scope_egress`，并递增 `tasks.scope_revision`。交集规则必须固定：
  - CIDR/IP：逐对做前缀交集，保留非空、更小的网段；单 IP 必须先归一化为
    `/32`，`scope_snapshot` 本身只接受 CIDR，裸 IP 直接拒绝；
  - 域名：按后缀包含关系取更具体的一个。授权写 `example.com`、公司范围写
    `www.example.com`，交集是 `www.example.com`；反过来则交集仍是
    `www.example.com`；没有包含关系就丢弃；
  - 域名统一小写、去掉末尾点、IDN 转 punycode。`scope_snapshot` 不接受 `*`
    通配符；历史 `company_scope` 中的 `*.example.com` 在冻结生成
    `task_scope_egress` 时去掉 `*.` 并规范化为 `example.com`，运行时只按后缀
    语义匹配，不再把通配符传进任务 scope；
  - 交集为空时返回 `scope_empty`，任务不启动，不允许“空 scope 等于全放行”。
- 冻结后公司 scope 的变化不自动影响运行中的任务；只有操作员显式改 scope 时才
  更新快照、递增 revision，并通过控制消息下发。
- 授权快照为空时按当前 `company_scope` 执行；快照非空时只能缩小，不能借任务扩大。
- `scope_snapshot` 的规范形状只有 `domains` 和 `cidrs`，不接受单独的 `ips` 字段；
  单 IP 写成 `/32`。`company_scope.kind=ip` 在冻结时归一化为 CIDR，不另造一套
  IP 判定。
- 每次 worker exec 都携带 `scope_domains`、`scope_cidrs` 和 `scope_revision`。
- tunnel 在 `egress_prepare` 中接收同一份冻结 scope，agent 不信任 proxy 流里
  自报的 scope。
- worker egress proxy、panel EgressConnector 和 tunnel egress policy 都做 DNS
  pinning，并阻止默认路由、metadata、loopback、link-local、multicast 和未授权
  CIDR。域名按后缀匹配（`example.com` 匹配 `a.example.com`，不匹配
  `notexample.com`）；解析到私网地址时必须落在冻结 CIDR 内，解析到公网地址时
  只受域名白名单和禁止地址约束。每次新连接、每次重定向都重新判定并重新 pin，
  不允许用一次解析结果覆盖后续请求。
- scope 收窄时，新连接立即拒绝；agent/tunnel 收到 `scope_update` 后必须遍历该
  任务所有活跃连接，重新判定目标，关闭不再允许的连接，完成后再 ack
  `status=applied`。ack 带 `closed_streams` 数量；不能把“下一次策略检查”当成
  验收口径。扫描有上限（默认 2 秒），超时则 ack `status=applying` 并继续扫描，
  panel 在 `applied` 前不得把新 revision 标记为已生效。
- worker 或 tunnel 都不能扩大 scope，只有面板能改，且每次修改都审计。

### 12.3 授权记录

scope 是“允许打哪里”，授权是“谁允许打、什么时候有效”。两者不能混为一谈。
去掉项目层，不代表不需要授权记录：

```sql
CREATE TABLE company_authorizations (
    id                BIGSERIAL PRIMARY KEY,
    company_id        BIGINT NOT NULL REFERENCES companies(id) ON DELETE RESTRICT,
    authorized_by     TEXT NOT NULL,
    authorization_ref TEXT NOT NULL,
    starts_at         TIMESTAMPTZ NOT NULL,
    ends_at           TIMESTAMPTZ NOT NULL,
    status            TEXT NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active','expired','revoked')),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

以上只示意授权时间窗；完整字段以 19 节和 45 节为准。任务冻结 scope 时按 12.2
取交集，`scope_snapshot` 是上限，不是展示字段。其形状为：

```json
{"domains": ["example.com"], "cidrs": ["10.10.0.0/16"]}
```

空对象表示不额外限制，只受当前 `company_scope` 约束。
`scope_snapshot.cidrs` 可以包含 `/32`，但不能再出现裸 IP；服务端对裸 IP 返回
400 `invalid_scope_snapshot`，不做静默补齐。现有 `company_scope.kind=ip` 在冻结
时转为 `/32`；`task_scope_egress.kind='cidr'` 的值必须是合法 CIDR，现有迁移里
裸 IP 的写入要先规范化，否则新 `netpolicy` 会拒绝任务。

任务启动时检查：该公司存在 `active` 且在时间窗内的授权。过期、撤销或缺失时，
任务拒绝启动或暂停，并记录审计。授权不是项目，不引入 engagement。

## 13. 采集与证据

采集点由执行模式决定，不能用一个笼统的“agent 采集”描述：

```text
worker 模式：
  worker → capture proxy（MITM/记录） → egress proxy（scope/pin/audit） → 目标

tunnel 模式（panel 本地 worker）：
  panel local task → panel capture proxy（MITM/记录）
                   → EgressConnector → proxy 流 → tunnel（scope/pin/audit） → 目标

tunnel 模式（远程 worker）：
  worker task → worker egress 桥（不终止 TLS）
              → egress 流 → panel capture proxy / EgressConnector
              → proxy 流 → tunnel（scope/pin/audit） → 目标
```

- `worker` 模式：capture proxy 复用 `traffic` 的 MITM 能力，按任务下发 CA；
  HTTP(S) 正文归档，raw TCP 可选 PCAP，BPF 限制在任务 scope。证据由 worker
  签名 manifest，panel 校验入库。
- 直连 worker 的 task-facing capture proxy 也必须接受 HTTP CONNECT、明文
  absolute-form HTTP 和 SOCKS5。明文 HTTP 由 worker capture proxy 直接解析并
  改写为 origin-form 后转发目标，不经过 panel connector；P1 只做 scope 和连接
  审计，P2 再做正文。自带网络栈、忽略系统代理的工具无法保证经过 egress，
  preflight 必须拒绝或标为不支持，不能默认它会走代理。
- `tunnel` 模式（P2）：HTTP(S) 正文由 **panel 侧 EgressConnector/capture proxy**
  采集，
  无论工具在 panel 本地 worker 还是远程 worker 执行，正文都不在 tunnel agent
  解密。远程 worker 的 task 通过 `egress` 流把 HTTP CONNECT、明文 HTTP 代理或
  SOCKS5 字节送到
  panel，由 panel 做 CONNECT 应答、TLS MITM 和正文记录；worker 桥只转发字节，
  不持有 capture CA 私钥。tunnel agent 只记录连接元数据（时间、任务、目标、结果、
  拒绝原因、字节数），不采正文、不持有 capture CA。
- SOCKS5 只转发 TCP，不能解析 TLS 正文；使用 SOCKS5 的任务只能获得连接元数据
  和流量摘要，UI 必须标注“无正文证据”，不能伪造 HTTP exchange。
- 证据按 SHA-256 内容寻址。blob 上传可断点续传、去重；panel 校验哈希后，finding
  才能引用。内容表和物理位置表分离，同一 blob 在多个 agent 上留存时不能只记
  一个 `runner_id + path`。
- 数据不出网模式：worker 模式的 blob 留在 worker；tunnel 模式默认 blob 已在
  panel，若要求正文不出网，则只能保留连接元数据，不能同时承诺正文采集。

### 13.1 与现有 traffic/evidence 的衔接

现有 `traffic` 录制代理和 `traffic_evidence_snapshots`、`finding_traffic_bindings`
仍在 panel 侧。两种模式都不能另起一套孤立证据库，必须复用同一套表和 UI：

- worker capture 产生与 `traffic` 兼容的请求/响应记录；tunnel 模式的正文记录
  由 panel EgressConnector 产生；
- 本地存 blob，manifest 带 `task_id`、`sequence`、`sha256`、`size`、
  `content_type`、`captured_at`、`capture_source`（`worker` 或 `panel`）；
- worker manifest 带 `agent_id`、`agent_cert_serial`；tunnel 模式的连接审计带
  `egress_runner_id`、`egress_cert_serial`，与正文 manifest 分开；
- panel 按 manifest 校验并写入现有 evidence/traffic 表；
- finding 绑定只接受已校验的 snapshot id；
- panel 侧 recording proxy 继续服务 panel 本地工具（LLM、enrichment、本地任务）；
- worker 侧 WebFetch/browser 走 worker capture；tunnel 模式的 WebFetch 走 panel
  capture，不得声称由 tunnel agent 采集正文。

worker 模式每个任务一个 capture CA，worker 信任它；worker 保存 CA 私钥，任务结束
销毁。manifest 由 worker agent 证书签名，panel 记录 agent serial 和序号，防止重放。
tunnel 模式不签发 capture CA 给 Windows tunnel agent，正文证据签名由 panel 的
EgressConnector 完成；tunnel 证书只签连接审计，不冒充正文来源。

### 13.2 capture CA 的签发、注入与撤销

只在开启正文采集时执行；P1 只落连接审计，P2 才启用。CA 的信任分发必须和执行
路径一起设计，不能只在文档里写“worker 信任它”：

- 每个任务一份短期 capture CA，有效期不超过任务 TTL + 10 分钟；任务结束、
  取消、失败或 agent 被吊销后立即撤销，私钥销毁，不复用。
- `worker` 模式：CA 私钥留在 worker agent，task 容器只拿 CA 证书；worker
  capture proxy 用该 CA 签发 MITM 叶子证书，manifest 由 worker 证书签名。
- `tunnel` 模式：CA 私钥只留在 panel；panel 通过 `prepare` 把 CA 证书
  （`capture_ca_pem`）发给执行 worker，worker 只负责把它注入 task 容器的信任
  库。panel EgressConnector 用私钥做 MITM 和正文签名，tunnel agent 永远拿不到
  CA 私钥或证书。panel 本地 worker 不需要 `prepare`，由 panel 直接注入。
- 注入方式：worker 生成“系统 CA bundle + 任务 CA”的只读合并文件，挂到容器的
  `/etc/ssl/certs/ca-certificates.crt`（Debian/Ubuntu）和
  `/etc/pki/tls/certs/ca-bundle.crt`（RHEL 系）；同时设置
  `SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE`、`CURL_CA_BUNDLE`、
  `NODE_EXTRA_CA_CERTS`、`GIT_SSL_CAINFO`。不能覆盖宿主机证书库，也不能把
  CA 写进镜像。
- 注入后先跑 canary：worker/panel 用任务 CA 签发一个临时 HTTPS 端点，task
  容器必须能通过系统信任完成一次请求。canary 失败时该任务降级为“仅连接元数据”，
  UI 必须显示降级原因，不能继续声称有正文证据。
- 使用自带 trust store、证书固定或非 HTTP 协议的工具无法保证 MITM；这类工具
  按“无正文证据”标记，不能把缺失证据当成采集成功。
- 任务结束删除注入文件、环境变量和临时 trust store；agent 启动时扫描并清理
  上次崩溃残留的 CA 文件和临时目录。

### 13.3 worker `egress` 桥

远程 worker 绑定 tunnel 时，task 容器不能直接访问目标，也不能直接连 panel：

- 每个任务容器（panel 本地 worker、worker 直连、worker+tunnel）都由执行点创建
  隔离网络（Docker 每任务一个 internal network；Kubernetes 用 NetworkPolicy），
  task 容器只允许访问同网络的 egress/capture 代理和任务必需的 DNS，不能直连
  目标或 panel。不能只设置 `HTTP_PROXY` 而不做网络隔离。
- egress 桥是 agent 管理的 sidecar/进程，和 task 共享网络命名空间或在同一
  隔离网络内监听；task 的 `HTTP_PROXY`/`HTTPS_PROXY` 指向桥的 loopback 地址。
  桥只接受本任务网络里的连接，不接受宿主其他容器或外部连接。
- egress 桥只监听代理端口；agent 管理 API 不能暴露在任务共享网络里，必须用
  Unix socket、独立 listener 或 named pipe + token 隔离。task 只能连代理端口，
  不能调用 prepare/exec/control 等管理接口。
- 桥不终止 TLS、不响应 CONNECT、不解析正文；它把字节原样送到 worker agent，
  由 worker agent 用任务绑定打开 `egress` 流。panel EgressConnector 才是
  HTTP CONNECT、明文 HTTP 代理和 SOCKS5 的服务端和 capture 点。
- worker agent 只能在 `task_id` 已绑定到本 runner 且 `egress_runner_id` 非空时
  打开 `egress` 流；panel 再按证书、任务绑定、company 和 revision 校验一次。
  桥和 agent 都做一次 scope 预检，但最终判定在 panel connector 和 tunnel。
- task 网络没有到目标的默认路由，只有到代理的本地路由；如果工具绕过
  `HTTP_PROXY` 直连目标，连接在 worker 网络层就被丢弃，不依赖工具自觉。
- 代理环境同时设置 `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY`（含小写别名）；
  `NO_PROXY` 只能包含 loopback 和任务代理地址，不能包含目标网段。是否设置
  环境变量不是安全边界，网络策略才是。
- 任务 DNS 只能指向执行点提供的任务内解析器；解析器只回答授权域名，并遵循
  12.2 的私网 CIDR/禁止地址规则。不能把宿主 DNS 或任意上游 DNS 直接暴露给
  task，否则 DNS 查询本身会成为绕过 scope 的通道。

## 14. 工作区与文件

当前面板直接读 `data/tasks`，远端 agent 会打破这个假设。引入 `TaskFS`：

- local backend：保持现有行为；
- remote backend：通过 HTTP over stream 的 `/v1/tasks/{id}/fs/...` 接口操作；
- 任务运行时以 agent 为源，面板保留只读镜像/缓存；
- 文件浏览、上传、下载、截图都走 `TaskFS`；
- 任务结束归档工作区和证据，或在数据不出网模式保留本地 + manifest。

**TaskFS 是 P1 前置，不是 P2 优化。** 现有 `agent/filetools.go` 直接对 panel 的
`TaskDir` 做 `os.OpenRoot`；远端 agent 下，Read/Write/Edit 会写到 panel，Bash 却
写到 agent，工作区会分裂。P1 必须实现 `TaskFS` 远端后端，不能以“远端禁用文件
工具”作为 P1 完成标准。不能静默让文件工具写 panel。上传、下载、截图、
`ask_operator` 附件都要走 TaskFS。

## 15. 失败语义

| 事件 | 行为 |
| --- | --- |
| link 断开 | 在途 exec 继续到超时；结果本地 spool；15 秒后暂停任务；tunnel 断线同样暂停，不迁移 |
| agent 崩溃 | 容器按 label 保留；重启后接管；孤儿清理显式执行 |
| agent 被吊销 | 活动 link 关闭；worker 或 tunnel 绑定任务暂停或 `needs_attention`；不迁移、不本地执行 |
| 面板重启 | agent 重连；会话重建；exec 重试使用 `exec_id` |
| 重复 exec | 返回缓存结果，不启动第二个进程 |
| 证书过期 | 新连接拒绝；在途任务不杀；提前 30 天告警 |
| 磁盘满 | 任务失败并给出明确原因；保护 agent 状态和审计日志 |
| 时钟偏差 | 证书操作超过 5 分钟拒绝；任务时间戳使用面板时间 |

## 16. 运维

- **标签**：`network=office|factory|vpc`、`region=...`、`tier=...`。
- **容量**：最大并发任务/容器数，调度器遵守。
- **排水**：停止接收新任务，等已有任务结束，再升级。
- **升级**：签名 manifest、固定镜像 digest、失败回滚；任务运行中不静默自升级。
- **健康**：版本、后端健康、磁盘、时钟偏差、采集积压、link RTT。
- **熔断**：吊销 agent，关闭 link，必要时终止其容器。

## 17. 安全

- agent 优先使用 rootless Docker 或 Kubernetes。
- P1 的 Windows `tunnel` 不运行容器；它是低权限单进程，只做受控 TCP egress。
- agent 主机是高价值目标：专用用户、无 host network、worker 只读根文件系统、
  seccomp/AppArmor，防火墙只允许面板 link。
- 任务密钥每次 exec 下发，短期有效，不在 agent 持久化。
- 一个任务不能读另一个任务的工作区或网络；tunnel 只能处理已绑定 `task_id` 的
  代理流。
- 审计日志追加写，并回传面板。
- agent 镜像和二进制签名，按 digest 固定。

## 18. 跨平台支持（Linux / Windows）

Linux 和 Windows 都必须支持，但“支持平台”不等于“在 Windows 上跑 Linux worker”。
P1 明确分成两种执行模式：

| 模式 | 平台 | 作用 | 外部运行时 |
| --- | --- | --- | --- |
| `worker` | Linux | 执行 Bash、脚本、TaskFS、fetch、browser/MCP | Docker Engine；Kubernetes 代码路径保留但不进 P1 验收 |
| `tunnel` | Linux / Windows | 只提供受控 HTTP CONNECT / SOCKS5 TCP egress | 无；单 exe 即可运行 |

**交付形态：单文件。** Windows 为 `suncrow-runner.exe`，Linux 为
`suncrow-runner`；`CGO_ENABLED=0`，不依赖 Go/Python/Node/.NET 运行时，不需要
DLL、脚本或用户编辑的配置文件。首次 `enroll` 在数据目录生成证书、密钥、状态和
日志；bootstrap 通过命令行参数或一次性 token 完成。

### 18.1 支持矩阵

Windows 采用“同一代码库、两个构建通道、每台主机一个 exe”的交付方式：

| 平台 | 架构 | P1 模式 | 构建通道 | 说明 |
| --- | --- | --- | --- | --- |
| Linux | amd64 / arm64 | `worker` / `tunnel` | modern | 默认 worker 形态，Docker Engine 24+ |
| Windows Server 2025/2022/2019/2016 | amd64 | `tunnel` | modern | 含 Server Core；单 exe，无 Docker/WSL2/Python |
| Windows Server 2012 R2 / 2012 | amd64 | `tunnel` | legacy | 含 Server Core；建议装最终累计更新 |
| Windows Server 2008 R2 SP1 | amd64 | `tunnel` | legacy | 需 KB4474419；仅维护存量环境，不推荐新部署 |
| Windows 10/11 21H2+ | amd64 | `tunnel` | modern | 单 exe；不要求 Docker Desktop |
| Windows Server 2019+ | arm64 | 后续 | modern | 先出构建和真机验收，再声明支持 |
| Windows 7/8.1、Server 2008 x86、Server 2003 及更早 | — | 不支持 | — | 运行时或签名链不满足，且已 EOL |
| macOS | — | 不支持 agent | — | 仅开发调试 |

Windows 的 P1 验收标准是“复制一个 exe、enroll、装服务、上线、提供 egress”，
不是“Windows 上能跑 Linux 容器”。

“任意 Windows Server 只装一个 exe”在本设计里有精确含义：

1. 每台主机只部署一个 `suncrow-runner.exe`，不装 Docker Desktop、WSL2、
   Python、.NET 运行时、PowerShell 模块或任务工作区。
2. 覆盖 Server 2008 R2 SP1 及以上的 x64 版本，包含 Standard/Datacenter/Core
   和任意服务器角色。
3. Server 2016 及以上使用 `modern` 通道；Server 2012 R2/2012/2008 R2 使用
   `legacy` 通道。下载文件名分别为 `suncrow-runner.exe` 和
   `suncrow-runner-legacy.exe`，面板分别安装到
   `C:\Program Files\Suncrow\suncrow-runner.exe` /
   `C:\Program Files\Suncrow\suncrow-runner-legacy.exe`；CLI、配置、协议版本、
   服务名和审计格式完全一致。
4. 同一主机不能叠加两个通道；升级只能同通道升级，`legacy` 主机不得被自动
   升级到 `modern`。
5. 不支持 x86 和 Server 2003/Server 2008（非 R2）。这不是漏编译：`legacy`
   运行库只承诺到 Go 1.20 支持的 Windows 版本，x86 与 2003 已超出可维护边界；
   现场确有这类主机时单独立项评估，不纳入 P1。

Server 2016 属于 `modern` 通道；P1 要求 2016 完成基础 egress 验收，2019+ 做
主验收矩阵，2016 不单独承诺 Server Core 全角色组合。

`legacy` 通道使用 Go 1.20.x 的最后一个补丁版本构建（Go 1.21 起最低要求
Windows 10/Server 2016），只保留 `tunnel` 模式，不提供 worker/native。它进入
维护模式：只修安全与互通问题，不随主线增加功能；仓库内固定补丁集，发布前跑
标准库和依赖 CVE 扫描。如果团队不能持续维护这个补丁集，就不对外承诺
`legacy`，而是把它列为 P1 阻塞项，由项目负责人决定是否投入维护人；不能直接
拿官方已 EOL 的 Go 1.20 二进制上生产。`modern` 通道使用当前受支持的 Go 版本，
是默认下载。

### 18.2 构建与发布

- 单一代码库，两个 Windows 构建通道：
  - `modern`：当前受支持 Go 版本，`windows/amd64`，Server 2016+、Win10/11；
  - `legacy`：Go 1.20.x 最后补丁 + 仓库内安全补丁，`windows/amd64`，
    Server 2008 R2 SP1+。
- 两个通道共用同一协议版本、同一 CLI、同一服务名和同一组业务 build tags；
  差异只在 toolchain 和少量运行库兼容封装。兼容降级集中在
  `internal/wincompat`，不允许在业务代码里散落 `if legacy`。
- `CGO_ENABLED=0`，静态二进制。`modern` 产物为 `suncrow-runner.exe`，
  `legacy` 产物为 `suncrow-runner-legacy.exe`；安装到主机后同名。
- 二进制内嵌 `build_channel`、`go_version` 和最低 OS 版本；`version --json`
  与 link Hello 都上报，panel 据此阻止跨通道升级和错误分发。
- 平台代码用 build tags 隔离：`//go:build windows` / `//go:build !windows`。
- 发布矩阵与现有 release workflow 对齐：`linux/amd64`、`linux/arm64`、
  `windows/amd64(modern)`、`windows/amd64(legacy)`。
- Windows 二进制做 Authenticode SHA-256 签名；`legacy` 在 Server 2008 R2 上
  依赖 KB4474419 才能识别 SHA-2 签名。Linux 提供校验和与签名 manifest。
- 单文件交付：不附带 DLL、脚本或运行库；服务安装/卸载用同一个二进制的
  `service install` / `service uninstall` 子命令完成。
- 默认不生成“每 agent 定制二进制”。bootstrap 用一次性 token，保持二进制可复用、
  可签名、可升级。确有需要时再加可选的嵌入式 bootstrap，但不作为默认路径。
- CI：`modern` 在 `windows-2022` 跑单元、路径、服务、proxy；`legacy` 用固定
  toolchain 构建，并在自建的 Server 2012 R2、Server 2008 R2 SP1 虚拟机上做
  安装、上线、proxy、升级冒烟。GitHub 托管 runner 不提供这些系统，不能只用
  “编译通过”声明支持。

`worker` 镜像（worker/egress/capture）仍是外部依赖，不编进二进制：镜像体积大、
更新频繁，混在一起会让签名和回滚变复杂。离线环境用 `docker load` 导入镜像 tar
包。`tunnel` 模式不需要任何镜像。

### 18.3 执行模式与能力

| 字段 | `worker` | `tunnel` |
| --- | --- | --- |
| `execution_mode` | `worker` | `tunnel` |
| `backend` | `docker`（P1）/ `kubernetes`（不验收） | 空 |
| `capabilities` | `exec,taskfs,fetch,...` | `proxy,connect` |
| 任务工作区 | 有，TaskFS 管理 | 无 |
| 执行 `exec` | 是 | 否，返回 `runner_mode_mismatch` |
| 执行 PowerShell/cmd | 否；P3 native 模式 | 否 |
| 对外监听 | 无；本地 API 只 loopback/Unix socket | 无；本地 API 只 named pipe/loopback |
| 目标网络流量 | worker/capture/egress 本机出站 | 由 panel 打开 `proxy` 流，agent 拨号 |

模式在创建时固定，不能把已有 `worker` 改成 `tunnel`，也不能反向修改。模式变更
等同于新建一个 runner，重新 enroll、重新审批。

`legacy` 通道在 enroll 和 run 两处硬拒绝 `worker`，不只依赖 panel 校验；防止
把老系统误配成执行节点后才发现 Docker/运行库不存在。

### 18.4 Windows tunnel 运行契约

- 只部署 `suncrow-runner.exe`，不安装 Docker Desktop、WSL2、Python、Node、
  PowerShell 模块或任务工作区。
- `legacy` 通道与 `modern` 通道运行同一个 tunnel 状态机；Server 2012 R2 及
  更早系统不要求 PowerShell、.NET 或用户登录会话，`sc.exe` 和二进制自带的
  `service` 子命令即可完成安装。
- Server 2008 R2 要求 SP1 和 KB4474419（SHA-2 代码签名支持）；Server 2012 R2
  建议安装最终累计更新。link 的 TLS 由 Go 自带实现，不依赖 Schannel 的
  TLS 1.2 注册表开关；不要为了 agent 去改系统级 TLS 协议开关。
- `enroll` 后由 Windows Service 运行；服务进程只做 link、心跳、控制消息、
  `proxy` 流、scope/DNS 校验和连接审计。
- 不监听 TCP 端口；不提供 SOCKS5/HTTP 代理端口给目标网络或本机其他进程。
- `proxy` 流由 panel 在既有 mTLS yamux 会话中打开；agent 不接受任意外部客户端。
- 不执行 `exec`，不创建 `tasks/`，不读写 TaskFS，不启动 browser/MCP/PCAP。
- 安装服务需要管理员权限；运行时使用专用低权限服务账户或 `NetworkService`，
  不需要 `LocalSystem`，不需要 `docker-users` 组。
- 支持 PowerShell/.NET/AD 本机工具属于 P3 native 模式；P1 不能把这些能力伪装成
  tunnel 能力。
- raw SYN、UDP、BIND、任意 ICMP、PCAP 不属于 tunnel 模式；需要这些能力的任务
  在 preflight 阶段拒绝，不能先跑再报错。

### 18.5 Linux worker 运行时

- Linux `worker` 使用 Docker Engine 24+，只接受本地
  `unix:///var/run/docker.sock`；`tcp://` Docker 端点直接拒绝，避免把宿主机
  Docker 暴露成远程控制面。
- 优先 rootless Docker；worker 容器只读根文件系统、无 host network、
  seccomp/AppArmor 按发行版启用。
- Kubernetes 后端代码路径可保留，但不进入 P1 验收；没有真实集群测试前不能宣称
  支持。
- panel 本地 worker 继续使用现有 compose runner 和本地 `TaskFS`。tunnel 模式
  可以不创建远端 worker，直接用 panel 本地 worker + tunnel egress 跑任务。
- panel 本地 worker 不是单独开关，而是三个条件同时满足：
  `SUNCROW_SANDBOX=required`、compose `suncrow-runner` 健康，以及
  `SUNCROW_LOCAL_EGRESS_ADDR`/`SUNCROW_LOCAL_EGRESS_ADVERTISE` 已配置。
  未满足时，preflight 选择 `local_worker=true` 会返回 409，不能假装“exe 已上线
  就能执行”。
- 如果 worker agent 本身运行在容器中、只挂载宿主机的 Docker socket 来创建任务
  容器，必须把 `SUNCROW_HOST_WORKSPACE_ROOT` 和 `SUNCROW_HOST_AUDIT_ROOT` 设为
  宿主机上的真实路径。否则 agent 容器内的 TaskFS 路径与任务容器的 bind mount
  会指向不同目录：TaskFS 能读写文件，但任务容器里的 `/workspace` 看不到。
  直接运行在宿主机上的 worker 不需要这两个变量。
- Windows 不再要求 Docker Desktop、WSL2 或 npipe；相关代码和验收项从 P1 删除。

### 18.6 服务集成

- Linux：systemd unit，`Restart=always`，`KillSignal=SIGTERM`。
- Windows：Windows Service（`golang.org/x/sys/windows/svc`），提供
  `install / start / stop / uninstall` 子命令；不要求额外 MSI/安装器。
- 优雅退出：Linux 用 `SIGTERM`，Windows 用 `SERVICE_CONTROL_STOP`；两者都先停止
  接收新任务、排水、关闭 link。
- Windows tunnel 服务可用专用低权限账户；若使用本地 named pipe，ACL 只允许
  `Administrators` 和该服务 SID 读取，普通用户不能调用 `drain/reload`。
- `doctor` 失败不能只显示“服务已启动”；必须逐项显示 link、证书、时钟、路由和
  egress 的实际结果。

### 18.7 路径与文件

- 容器内路径保持 POSIX（`/workspace`），主机路径用 `filepath`。
- `TaskFS` 必须防穿越：根目录约束、拒绝 UNC 逃逸、ADS（`file:stream`）、保留设备名、
  reparse point / 符号链接。
- `tunnel` 不创建 `tasks/`、`mcp/`、`browser/`；只保留身份、状态、proxy 审计和
  日志。卸载时不能留下证书或连接审计。
- Windows 安装目录和数据目录都使用绝对路径；升级时不能改 `data-dir`。

### 18.8 证书与密钥

- Linux：文件 `0600`，目录 `0700`。
- Windows：用 ACL 限制到服务 SID；私钥可选 DPAPI 保护；不能依赖 `chmod`。
- 默认目录：Linux `/var/lib/suncrow/agent`；Windows `%ProgramData%\Suncrow\agent`。
- 私钥永远不离开 agent；panel 只保存证书、serial 和 fingerprint。

### 18.9 网络与安全

- 只出站；Windows Firewall 只需出站规则，不开入站。
- 支持经 SOCKS5/SOCKS5h（无认证或用户名密码）或 HTTP CONNECT（Basic 认证）
  企业代理连接 panel，覆盖 enroll、link 与断线重连；代理只承载 TCP，
  mTLS 和 CA pin 不变；`--persist-proxy` 可选落盘，默认只在当前进程内生效；
  NTLM/Kerberos 代理暂不支持。详见 51 节。
- `tunnel` 的 egress 只服务已绑定的 `task_id`，不是通用代理；scope 由 panel 的
  control stream `egress_prepare` 消息下发，agent 回 `ack`，并在每次
  `proxy` 流上再次校验 task/revision/scope 后记录拒绝原因。
- 目标地址解析使用 DNS pinning；metadata、loopback、link-local、multicast 和
  未授权 CIDR 永远拒绝。
- 二进制签名以减少 AV/EDR 误报；仍可能被拦截，提供 allowlist 指引。
- agent 不是通用 C2；link 只服务 Suncrow 的注册、任务和已批准 egress。

### 18.10 升级

- Linux：下载临时文件、校验签名、原子 rename、重启 systemd。
- Windows：停止服务 → 替换二进制 → 启动服务；保留上一版本用于回滚。
- 升级包按 `build_channel` 分发；panel 只向 `legacy` runner 下发 `legacy`
  产物，只向 `modern` runner 下发 `modern` 产物。跨通道升级必须重新 enroll，
  不能靠替换 exe 完成。
- 任务运行中不升级；先排水。

### 18.11 测试矩阵

- Linux：Docker e2e、link 重连、证书轮换、scope 收窄。
- Windows `modern`：单 exe enroll、Service 安装/重启、ACL、link 重连、
  `proxy` 流、scope 拒绝、无 Docker/WSL2。
- Windows `legacy`：Server 2012 R2 与 Server 2008 R2 SP1 各一台真机/虚拟机，
  验证 enroll、Service、ACL、link、`proxy`、scope 拒绝、同通道升级；至少一台
  是 Server Core，不登录桌面。
- 跨平台：Windows tunnel + panel worker 访问目标；Linux worker + tunnel 的
  scope 和审计一致。
- CI：`windows-latest` 跑 `modern` 的单元、路径、服务、proxy 测试；Docker e2e
  仍在 Linux runner；`legacy` 冒烟只在自建老系统 runner 上跑，不用“编译通过”
  代替真机验收。

### 18.12 多 agent 同机共存

允许一台主机放多个 agent（例如同一跳板机服务两个公司），但必须命名空间隔离：

- 容器名、网络名、volume 名加 agent UUID 前缀；
- 工作区根目录按 agent UUID 分开；
- tunnel 的临时连接、审计、证书和本地 named pipe 互不共享；
- worker 的 capture CA、browser profile、MCP 进程、临时端口互不共享；
- 任一 agent 的吊销或删除不得影响另一个；
- 调度器仍按 `company_id` 隔离，不能因为同机就跨公司调度。

如果做不到这些隔离，就明确禁止同机多 agent，而不是“理论上可以”。

## 19. 数据模型

```sql
CREATE TABLE runners (
    id                UUID PRIMARY KEY,
    name              TEXT NOT NULL,
    company_id        BIGINT NOT NULL REFERENCES companies(id) ON DELETE RESTRICT,
    labels            JSONB NOT NULL DEFAULT '{}',
    status            TEXT NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending','approved','online','draining','offline','revoked')),
    desired_state     TEXT NOT NULL DEFAULT 'active'
                        CHECK (desired_state IN ('active','draining','revoked')),
    version           TEXT,
    platform          TEXT NOT NULL DEFAULT '',
    build_channel     TEXT NOT NULL DEFAULT 'modern'
                        CHECK (build_channel IN ('modern','legacy')),
    os_build          TEXT NOT NULL DEFAULT '',
    execution_mode    TEXT NOT NULL DEFAULT 'worker'
                        CHECK (execution_mode IN ('worker','tunnel')),
    backend           TEXT NOT NULL DEFAULT ''
                        CHECK (backend IN ('','docker','kubernetes')),
    capabilities      JSONB NOT NULL DEFAULT '[]'::jsonb,
    capacity          INT NOT NULL DEFAULT 1,
    cert_fingerprint  TEXT,
    cert_serial       TEXT,
    cert_not_after    TIMESTAMPTZ,
    secret_public_key TEXT NOT NULL DEFAULT '',
    last_epoch        BIGINT NOT NULL DEFAULT 0 CHECK (last_epoch >= 0),
    control_seq       BIGINT NOT NULL DEFAULT 0 CHECK (control_seq >= 0),
    drain_reason      TEXT NOT NULL DEFAULT '',
    revoked_reason    TEXT NOT NULL DEFAULT '',
    created_by        TEXT NOT NULL DEFAULT '',
    last_error        TEXT NOT NULL DEFAULT '',
    last_error_at     TIMESTAMPTZ,
    last_seen_at      TIMESTAMPTZ,
    enrolled_at       TIMESTAMPTZ,
    approved_at       TIMESTAMPTZ,
    revoked_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT runners_legacy_tunnel_ck
        CHECK (build_channel = 'modern' OR execution_mode = 'tunnel')
);

CREATE TABLE runner_enrollments (
    id          BIGSERIAL PRIMARY KEY,
    runner_id   UUID NOT NULL REFERENCES runners(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    used_at     TIMESTAMPTZ,
    used_from   TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Every issued certificate, including rotated ones. serial是吊销和审计的权威键。
CREATE TABLE runner_certificates (
    serial       TEXT PRIMARY KEY,
    runner_id    UUID NOT NULL REFERENCES runners(id) ON DELETE CASCADE,
    fingerprint  TEXT NOT NULL,
    not_before   TIMESTAMPTZ NOT NULL,
    not_after    TIMESTAMPTZ NOT NULL,
    revoked_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_runner_certificates_runner ON runner_certificates(runner_id, not_after DESC);
CREATE INDEX idx_runner_certificates_expiry ON runner_certificates(not_after)
    WHERE revoked_at IS NULL;

CREATE TABLE runner_reachability (
    runner_id        UUID NOT NULL REFERENCES runners(id) ON DELETE CASCADE,
    kind             TEXT NOT NULL CHECK (kind IN ('cidr','domain')),
    value            TEXT NOT NULL,
    cidr             CIDR,
    resolved_ips     INET[] NOT NULL DEFAULT '{}',
    source           TEXT NOT NULL CHECK (source IN ('reported','declared','probe')),
    port             INT NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    last_verified_at TIMESTAMPTZ,
    latency_ms       INT,
    detail           JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (runner_id, kind, value, source, port),
    CHECK (
        (kind = 'cidr' AND cidr IS NOT NULL AND value = cidr::text AND port = 0)
        OR (kind = 'domain' AND cidr IS NULL AND source = 'probe' AND port BETWEEN 1 AND 65535)
    )
);
CREATE INDEX idx_runner_reachability_cidr
    ON runner_reachability USING GIST (cidr inet_ops)
    WHERE kind = 'cidr';
CREATE INDEX idx_runner_reachability_domain
    ON runner_reachability (runner_id, value, port, last_verified_at DESC)
    WHERE kind = 'domain';

CREATE TABLE company_authorizations (
    id                BIGSERIAL PRIMARY KEY,
    company_id        BIGINT NOT NULL REFERENCES companies(id) ON DELETE RESTRICT,
    authorized_by     TEXT NOT NULL,
    authorization_ref TEXT NOT NULL,
    starts_at         TIMESTAMPTZ NOT NULL,
    ends_at           TIMESTAMPTZ NOT NULL,
    status            TEXT NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active','expired','revoked')),
    document_url      TEXT NOT NULL DEFAULT '',
    scope_snapshot    JSONB NOT NULL DEFAULT '{}',
    revoked_by        TEXT NOT NULL DEFAULT '',
    revoked_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    UNIQUE (company_id, authorization_ref)
);
CREATE INDEX idx_company_authorizations_active
    ON company_authorizations (company_id, ends_at DESC)
    WHERE status = 'active';

CREATE TABLE runner_quotas (
    runner_id        UUID PRIMARY KEY REFERENCES runners(id) ON DELETE CASCADE,
    max_tasks        INT CHECK (max_tasks >= 1),
    max_proxy_streams INT CHECK (max_proxy_streams >= 1),
    max_streams_per_task INT NOT NULL DEFAULT 16
                            CHECK (max_streams_per_task BETWEEN 1 AND 64),
    max_cpu_millis   INT CHECK (max_cpu_millis >= 0),
    max_memory_bytes BIGINT CHECK (max_memory_bytes >= 0),
    max_disk_bytes   BIGINT CHECK (max_disk_bytes >= 0),
    max_network_mbps INT CHECK (max_network_mbps >= 0)
);

-- 控制消息的持久化 outbox：seq 在 agent 维度单调递增，重连后按 agent 上报的
-- last_control_seq 重放。
CREATE TABLE runner_control_outbox (
    id          BIGSERIAL PRIMARY KEY,
    runner_id   UUID NOT NULL REFERENCES runners(id) ON DELETE CASCADE,
    seq         BIGINT NOT NULL CHECK (seq > 0),
    kind        TEXT NOT NULL,
    payload     JSONB NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    acked_at    TIMESTAMPTZ,
    expires_at  TIMESTAMPTZ NOT NULL DEFAULT now() + interval '7 days',
    UNIQUE (runner_id, seq)
);
CREATE INDEX idx_runner_control_pending ON runner_control_outbox(runner_id, seq)
    WHERE acked_at IS NULL;

-- 通用审计。server_logs 是运行日志，不是审计，不能拿它替代。
CREATE TABLE audit_events (
    id          BIGSERIAL PRIMARY KEY,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor_type  TEXT NOT NULL CHECK (actor_type IN ('user','agent','system')),
    actor_id    TEXT NOT NULL DEFAULT '',
    company_id  BIGINT REFERENCES companies(id) ON DELETE SET NULL,
    runner_id   UUID REFERENCES runners(id) ON DELETE SET NULL,
    task_id     BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
    action      TEXT NOT NULL,
    target      TEXT NOT NULL DEFAULT '',
    before      JSONB,
    after       JSONB,
    request_id  TEXT NOT NULL DEFAULT '',
    remote_addr TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_audit_events_time ON audit_events(occurred_at DESC);
CREATE INDEX idx_audit_events_company ON audit_events(company_id, occurred_at DESC);
CREATE INDEX idx_audit_events_runner ON audit_events(runner_id, occurred_at DESC);
CREATE INDEX idx_audit_events_task ON audit_events(task_id, occurred_at DESC);

CREATE TABLE user_company_access (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    company_id BIGINT NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('admin','operator','reviewer','viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, company_id)
);

ALTER TABLE tasks ADD COLUMN runner_id UUID REFERENCES runners(id) ON DELETE RESTRICT;
ALTER TABLE tasks ADD COLUMN runner_bound_at TIMESTAMPTZ;
ALTER TABLE tasks ADD COLUMN egress_runner_id UUID REFERENCES runners(id) ON DELETE RESTRICT;
ALTER TABLE tasks ADD COLUMN egress_runner_bound_at TIMESTAMPTZ;
ALTER TABLE tasks ADD COLUMN scope_revision BIGINT NOT NULL DEFAULT 0
    CHECK (scope_revision >= 0);
ALTER TABLE tasks ADD COLUMN scope_frozen_at TIMESTAMPTZ;
ALTER TABLE tasks ADD COLUMN execution_state TEXT NOT NULL DEFAULT 'unbound'
    CHECK (execution_state IN (
        'unbound','queued','assigned','dispatched','running',
        'paused_runner_offline','needs_attention','done'
    ));
ALTER TABLE tasks ADD COLUMN required_capabilities TEXT[] NOT NULL DEFAULT '{}';
CREATE INDEX idx_tasks_runner ON tasks(runner_id) WHERE runner_id IS NOT NULL;
CREATE INDEX idx_tasks_egress_runner ON tasks(egress_runner_id)
    WHERE egress_runner_id IS NOT NULL;
CREATE INDEX idx_tasks_execution_state ON tasks(execution_state)
    WHERE deleted_at IS NULL AND execution_state IN ('queued','assigned','dispatched','running','paused_runner_offline','needs_attention');

```

`tasks.status` 继续表示用户可见的生命周期（created/running/paused/done/failed/
timeout）；`tasks.execution_state` 只表示执行编排位置（unbound/queued/assigned/
dispatched/running/paused_runner_offline/needs_attention/done）。两者不要互相覆盖，
UI 组合展示，调度器只写 `execution_state`、`runner_id` 和 `egress_runner_id`。

`tasks.runner_id` 只能指向 `execution_mode=worker` 的 runner；为空表示在 panel
本地 worker 执行。`tasks.egress_runner_id` 只能指向 `execution_mode=tunnel` 的
runner；为空表示本机直连。两者同时存在时必须属于同一 `company_id`。tunnel 可以
单独存在（panel worker + tunnel），但 worker 和 tunnel 不能是同一个 runner。
复合外键保证公司一致，`tasks_runner_not_egress_ck` 保证两者不同，触发器
`tasks_validate_runner_modes()` 保证 worker/tunnel 模式正确；服务层仍要在
`assigned` 前做同样的预检，不能只靠 UI 或数据库报错。

上面的 DDL 是最终形态；大表落地时按 45.4 的 nullable → 回填 → `NOT VALID` →
`VALIDATE` 分步执行，不要在一个事务里直接给百万行 `tasks` 加带 CHECK 的列。
远端任务的冻结 egress 继续复用现有 `task_scope_egress`，不新建第二套 scope 表。

可选：`ALTER TABLE companies ADD COLUMN parent_id BIGINT REFERENCES companies(id);`

不引入 `sites`、`projects`、`engagements`、`subsidiaries`、`tenant_id`。

## 20. API

面板：

```text
POST   /api/proxy/nodes
POST   /api/proxy/nodes/{id}/enrollment-token
GET    /api/proxy/nodes
GET    /api/proxy/nodes/{id}
PATCH  /api/proxy/nodes/{id}
POST   /api/proxy/nodes/{id}/approve
POST   /api/proxy/nodes/{id}/reject
POST   /api/proxy/nodes/{id}/drain
POST   /api/proxy/nodes/{id}/revoke
POST   /api/proxy/nodes/{id}/rotate-cert
GET    /api/proxy/nodes/{id}/audit
GET    /api/proxy/summary
GET    /api/proxy/coverage
POST   /api/proxy/reachability/probe

GET    /api/companies/{id}/summary
GET    /api/companies/{id}/authorizations
POST   /api/companies/{id}/authorizations
POST   /api/companies/{id}/authorizations/{authorization_id}/revoke

GET    /api/tasks/{id}/execution
POST   /api/tasks/{id}/execution/preflight
POST   /api/tasks/{id}/execution/release
```

agent：

```text
POST   /v1/agent/enroll        (one-time token, TLS)
POST   /v1/agent/renew         (mTLS)
GET    /v1/agent/link          (mTLS upgrade, then yamux)
```

link 内部：现有 runner HTTP API 保持兼容，并增加：

```text
POST   /v1/tasks/{id}/prepare
POST   /v1/tasks/{id}/release
GET    /v1/tasks/{id}/fs/...
POST   /v1/tasks/{id}/fetch
GET    /v1/tasks/{id}/evidence/manifests
GET    /v1/tasks/{id}/evidence/blobs/{sha256}
```

字段级契约、错误码和幂等规则见 43 节。

## 21. UI 设计

### 21.1 信息架构

现有 `资产 → 企业`（`/function/companies`）是唯一组织入口，不再新增
“子公司”或“独立网段管理”菜单。`内网代理` 是跨公司运维入口，不替代企业页。

```text
功能
├── 总览 /overview
├── 对话 /chat
├── 任务 /function/tasks
├── 发现 /function/findings
└── ...（现有功能）

资产
├── 资产 /function/assets
└── 企业 /function/companies      ← 唯一组织入口
    ├── 列表（卡片带代理覆盖徽标）
    └── 详情 /function/companies/[id]
        ├── 概览
        ├── 资产
        ├── 授权范围
        ├── 代理节点
        ├── 网络覆盖
        └── 任务

扫描
├── 作业 /scan/jobs
├── 计划 /scan/schedules
├── 节点 /scan/nodes
└── 工作流 /scan/workflows

运行时
├── 工作空间 /function/workspace
├── 浏览器 /function/browser
├── 流量 /function/traffic
├── 工具执行 /function/commands
└── LLM 录制 /function/llm-records

内网代理
├── 代理节点 /proxy/nodes（跨公司运维）
└── 网络覆盖 /proxy/coverage（跨公司覆盖矩阵）

系统
```

### 21.2 企业列表页

每张公司卡片增加只读代理摘要：

```text
公司 A
12 资产 · 3 项范围
代理：2 在线 / 3 节点 · 覆盖 3/4 范围 · 1 个缺口
[打开] [管理代理]
```

现有企业切换器继续选择当前公司；全局代理页和任务创建都遵循该选择。

### 21.3 企业详情

| Tab | 内容 | 复用 |
| --- | --- | --- |
| 概览 | 资产数、范围数、在线代理节点、覆盖率、运行任务、证书告警 | 新 summary |
| 资产 | 按 `company_id` 过滤的资产 | 现有资产组件 |
| 授权范围 | 域名/IP/CIDR/ICP/关键词 | 现有授权范围编辑器 |
| 代理节点 | 该公司的执行/出口节点、类型、标签、容量、可达 CIDR、心跳、证书、bootstrap、批准/排水/吊销 | 新增 |
| 网络覆盖 | 授权 vs 可达，缺口和越界 | 新增，派生 |
| 任务 | 该公司任务；创建时预填公司 | 现有任务列表 |

“代理节点” tab 的新增代理向导：

1. 公司已由页面固定；
2. 选择节点类型：执行节点（`worker`，Linux）或出口节点（`tunnel`，Windows
   单 exe）；类型创建后不可改；出口节点再选择安装通道：标准版（`modern`，
   Server 2016+）或兼容版（`legacy`，2012 R2/2012/2008 R2），决定下载哪个 exe；
3. 填名称、标签、容量；
4. 复制带一次性 token 的 bootstrap 命令；
5. 等 agent 出现 `pending` 后批准。

### 21.4 网络覆盖

```text
网段              授权   可达代理节点      状态
10.10.0.0/16      是     a-office          ● 已覆盖
10.20.0.0/16      是     —                 ▲ 缺口：无在线代理节点
172.16.0.0/16     否     a-cloud           ! 超出授权，egress 会拒绝
```

缺口行动作“生成安装命令”；越界行跳转企业授权范围 tab。网络覆盖是派生视图，
不是网段 CRUD。

### 21.5 全局代理节点页与网络覆盖

`/proxy/nodes`：跨公司运维视图，展示所有代理节点的类型、安装通道、link 健康、
版本、证书到期、容量、proxy 流、排水、吊销、升级；页内 `访问审计` Tab 提供
跨节点的连接、拒绝、DNS 和握手记录，不新增第三个一级菜单。

`/proxy/coverage`：跨公司只读覆盖矩阵，展示授权范围、可达节点、最近验证、
缺口/越界/未验证。它不创建公司、不改 scope，也不替代企业页。

### 21.6 落地方式

阶段 1：在企业列表卡片上打开 `Sheet`，放代理节点和网络覆盖，不新增企业详情路由；
全局运维页使用 `/proxy/nodes`（节点列表 + 访问审计）和 `/proxy/coverage`。
阶段 2：规模上来后迁移到 `/function/companies/[id]` 详情页；API 形状不变。
字段、状态和交互契约见 44 节。

## 22. 代码落点

| 模块 | 改动 |
| --- | --- |
| `link/`（新增） | TLS 握手、HTTP upgrade、yamux 会话、帧编解码、控制消息、版本协商、golden fixtures |
| `cmd/suncrow-runner` | `enroll/run/service/status/doctor/version` 子命令；link 模式下本地 API 只监听 loopback 或 named pipe |
| `agent/link`（新增） | 连接循环、epoch、心跳、控制流、重连退避、spool 回放 |
| `agent/tunnel`（新增） | `proxy` 流、HTTP CONNECT/SOCKS5 解析、DNS pinning、scope/端口校验、连接审计；共用 `netpolicy` |
| `netpolicy/`（新增） | 从 `sandbox/policy.go` 抽出 CIDR/域名/禁止地址判定，供 worker 和 tunnel 共用 |
| `agent/taskfs`（新增） | 远端工作区 HTTP 服务、根目录约束、配额、Windows 路径规则 |
| `agent/fetch`（新增） | agent 侧 WebFetch/custom HTTP，复用 pinned dialer 和 capture |
| `agent/browser`、`agent/mcp`（新增） | per-task browser/MCP supervisor，P2 落地 |
| `sandbox/client.go` | 增加 `NewClientWithDialer`；`ExecRequest` 增加 `exec_id/retry_safe/secret_lease_id/scope_revision` |
| `sandbox/runner.go` | 增加 `TokenVerifier` 接口和 `prepare/release/fs/fetch/evidence` 路由；旧静态 token 路径保留 |
| `server/sandbox.go` | 保留 `SandboxClient` 四个方法；新增 `TaskPreparer/TaskFSClient/FetchClient` 可选接口，由 Router 实现 |
| `server/runnerhub.go`（新增） | 在线会话注册表、epoch 接管、心跳、控制 outbox、证书状态 |
| `server/proxy_api.go`（新增） | 对外 `/api/proxy/*`：代理节点管理、enrollment、approve/drain/revoke、摘要与覆盖 API；内部复用 runnerhub/router |
| `server/runner_router.go`（新增） | 按 task 绑定选择 client，缓存每 agent 连接，聚合健康状态 |
| `server/egress_connector.go`（新增） | panel egress 代理：按任务鉴权、接收本地代理或 worker `egress` 流、解析 HTTP CONNECT/明文 HTTP/SOCKS5、打开 `proxy` 流；正文采集在 P2 接入 |
| `server/engine.go` | 任务启动前绑定 worker/tunnel、检查授权和能力；健康检查按公司/agent 聚合 |
| `server/manager.go` | 任务创建/排队/启动/暂停/删除写 `execution_state`，并校验 `company_id`/授权 |
| `cmd/suncrow/main.go` | 远程模式启动独立 link listener（默认 `:8443`），与 8787 管理端口分离 |
| `server/server.go` | 注册 `/api/proxy/nodes`、`/api/proxy/summary`、`/api/proxy/coverage`、公司 summary/authorizations、task execution 路由 |
| `agent/filetools.go` | 从直接 `os.OpenRoot(TaskDir)` 改为 `TaskFS` 接口；远端任务禁止本地写 |
| `agent/webfetch.go` | P2 把 WebFetch/custom HTTP 路由到 agent fetch，不再走 panel dialer |
| `server/sharedbrowser.go` | P2 把 browser 任务路由到 agent browser/CDP，panel 只保留本地工具 |
| `server/assembly.go` | P2 在 agent 侧启动 stdio MCP supervisor，panel 不再跳过远端 MCP |
| `sandbox/docker.go` | 只支持 Linux unix socket；拒绝 tcp Docker 端点；删除 Windows npipe 作为 P1 路径 |
| `sandbox/policy.go` | 保留兼容入口，内部改为调用 `netpolicy`；增加 panel EgressConnector upstream，tunnel 模式不本机直连 |
| `traffic` | P2 抽出可复用的 MITM/采集组件，供 worker capture 和 panel EgressConnector 使用 |
| `db` | 迁移 0042–0046：runner、授权、证据、secret lease、RBAC、审计；见 45 节 |
| `web` | 企业卡片代理摘要、代理节点 Sheet/详情 tab、网络覆盖、`/proxy/nodes`、`/proxy/coverage`、任务 preflight |

新增 Go 依赖至少包括 `github.com/hashicorp/yamux`（多路复用），它必须进入 SBOM
和许可证评审。P1 不再为了 Windows npipe 引入 `go-winio`。

## 23. 实施路线

### P0：验证（约 1 周）

- 用 chisel/gost 手工打通 panel → agent → 内网目标。
- 验证 Windows 单 exe 等价路径：panel → 反连节点 → 内网目标，确认 8443 出站、
  HTTP CONNECT、明文 HTTP 代理、SOCKS5 和 DNS 行为。
- 不进入产品主链路。

### P1：远程执行底座（8–9 周，3 人并行；2 人约 12–13 周）

- link 协议、mTLS、enroll/approve/revoke。
- `runners.execution_mode`、`tasks.runner_id`、`tasks.egress_runner_id`、Router。
- worker/tunnel 双绑定、断线暂停、重连恢复、exec 幂等。
- 控制消息：`scope_update`、`egress_prepare`、`egress_reservation`、`ack`、
  `egress_release`、`drain`、`revoke`、`kill_task`、`delete_task`、`reconcile`、
  `revoke_secrets`。
- 任务级 secret lease：短期有效、env/文件注入、任务结束/吊销即清除。
- `TaskFS` 远端后端；不能以“远端禁用文件工具”作为 P1 替代。
- Bash 与 Read/Write/Edit 共用 worker 工作区。
- 任务启动时检查 `company_authorizations`。
- `proxy` 流、HTTP CONNECT/明文 HTTP/SOCKS5 TCP、scope/DNS/端口校验、连接审计。
- panel EgressConnector：panel 本地 worker 的本地代理入口 + 远程 worker 的
  `egress` 流入口；P1 只做数据面和连接审计，不做正文 MITM。
- Windows：单 exe、无 Docker/WSL2、Service 安装、ACL、doctor tunnel 模式。
- 公司列表代理摘要 + 代理节点 Sheet + “内网代理”菜单下的代理节点页和网络覆盖页
  （最小 UI）。

验收：

- 两个公司、两个 agent，任务不串。
- agent 掉线 15 秒内任务暂停，无本地执行。
- 重连后同一容器被接管，重试 exec 返回同一结果。
- agent 无面板侧入站监听端口。
- Windows Server 只装一个 exe 完成 enroll、上线、提供 egress、断线重连和服务重启。
- panel worker 通过 Windows tunnel 访问目标；越界目标被拒绝并审计。
- 文件工具和 Bash 看到同一份工作区。
- 授权过期/撤销后任务拒绝启动。
- `scope_update` 后 agent/tunnel 在 ack 前关闭活跃越界连接；验收用一个持续
  60 秒的越界 TCP 连接证明 ack 后连接已断开，而不是“下一轮 exec 才生效”。

任务拆解、依赖顺序和逐项完成标准见 46 节。

### P2：采集与远端工具（3–4 周）

- worker 侧 capture proxy、证据内容寻址、manifest 回传。
- panel EgressConnector 的 capture CA 注入、TLS MITM 和正文证据（含远程 worker
  的 `egress` 流路径）。
- worker 侧 WebFetch / custom HTTP / browser / MCP supervisor。
- 证据接入现有 `traffic`/`evidence` 表，finding 绑定只接受校验过的 snapshot。
- 企业详情页（阶段 2）和覆盖历史；P1 已有最小网络覆盖 Sheet。

验收：

- 远端 Bash 的 HTTP 流量可在 UI 看到并绑定 finding。
- 证据哈希校验通过；报告只引用已校验对象。
- 远端 WebFetch/browser 能访问内网目标，且仍受 scope 约束。
- 远端文件上传/下载/截图可用（依赖 P1 的 TaskFS）。

### P3：pivot 与多站点运维（3–4 周）

- P3-lite：agent-to-agent TCP pivot 链（TLS 1.3 + 指纹固定、双向 HMAC、
  每跳独立 scope/TTL/来源限制/连接上限、环路与跳数限制），入口 egress 链式
  上游，scope 不绕过。
- 正式控制面：`pivot_prepare`/`pivot_release`/`pivot_scope_update`，pivot
  链状态进入 outbox 和 `state_snapshot`，任务详情展示完整路由。
- 后续增强：按目标自动选链、每跳健康状态/告警、Windows pivot 服务模板、
  SOCKS5/端口转发入口和 UDP 的显式边界。
- Windows native 模式：PowerShell/cmd、AD/.NET 工具、Job Object 和本地 ACL 隔离。
- 全局代理节点页的容量趋势、升级编排、告警收敛；多站点调度增强。

验收：

- 越界 pivot 目标被拒绝。
- 审计能看到完整路由。
- 一个公司多个 agent 可并行调度。

## 24. P1 验收测试清单（18 条）

1. 两个公司、两个 worker/tunnel：A 的任务不会落到 B。
2. agent 离线：15 秒内暂停，不发生本地执行。
3. 重连：同一容器被接管，重复 exec 幂等。
4. 吊销：活动 link 关闭，新连接拒绝。
5. scope 收窄：新连接立即拒绝；`scope_update` ack 后，活跃越界连接已关闭。
6. 无入站端口：worker 只有 loopback/Unix socket；tunnel 只有 named pipe/loopback
   本地 API，没有 TCP 代理监听。
7. 未 dispatch 的改派：必须显式操作并审计；P1 禁止运行中改派。
8. 证书：提前 30 天续期；过期拒绝新连接。
9. 网络覆盖：已覆盖、缺口、越界、未验证四种状态正确；CIDR 和域名各有一组
   正例/反例，域名解析到私网但不在 CIDR 内必须拒绝；任务容器绕过代理直连
   目标必须被网络层阻断。
10. 文件工具与 Bash 共用同一工作区（TaskFS 为 P1 前置）。
11. 授权缺失/过期/撤销时任务拒绝启动；空 scope 交集返回 `scope_empty`。
12. Windows Server 2016+（`modern`）：单 exe、无 Docker/WSL2/Python，Service
    生命周期、ACL、link 重连、`proxy` 流和 scope 拒绝通过。
13. 控制消息：scope_update/drain/revoke 不依赖下一次 exec；重复投递幂等，
    跳号重放后状态一致。
14. 多 agent 同机：容器、网络、工作区、CA、named pipe、proxy 连接互不冲突。
15. tunnel 断线 15 秒内任务暂停，重连后恢复；不自动改派 tunnel。
16. HTTP CONNECT、明文 HTTP 代理请求和 SOCKS5 都能访问 scope 内 TCP 目标；
    UDP、raw SYN、BIND 在 preflight 或 agent 侧被拒绝。
17. Windows Server 2012 R2（`legacy`）：单 exe、无 PowerShell/.NET 依赖、Server
    Core 可安装，enroll/上线/`proxy`/scope 拒绝/同通道升级通过。
18. Windows Server 2008 R2 SP1（`legacy`）：安装 KB4474419 后，单 exe 能通过
    Authenticode 校验、装为服务并完成一次 `proxy` 流；不要求 Schannel TLS
    注册表改动。

证据（报告只引用哈希校验通过的 blob）是 P2 门禁，不在 P1 的 18 条里；P1 只
保证 tunnel 连接审计可查。不要把 P2 的采集能力写成 P1 已交付。

## 25. 待确认与已确认前提

1. **已确认**：IT 能在测试窗口提供一台受支持主机并部署 agent；能部署即视为
   允许 agent 出站连接 panel 的 `8443`。实际连通仍由 `doctor` 实测，但不再
   作为业务待确认项。
2. 公司接口人是否会登录平台；决定 RBAC 是否在 P1 就做。
3. 是否存在完全隔离的网段，需要离线 store-and-forward？
4. Windows 最低版本（已确认）：Windows Server 2008 R2 SP1 及以上的 x64 版本
   （含 Core）/ Windows 10/11 21H2+；P1 只做 tunnel，不要求
   Docker Desktop/WSL2。Server 2016+ 用 `modern`，2012 R2/2012/2008 R2 用
   `legacy`；x86 和 Server 2003/2008（非 R2）不支持。
5. 是否需要 Windows worker（PowerShell/.NET/AD 工具）：P1 不需要；需要时走 P3
   native 模式，不复用 tunnel 作为执行点。
6. 证据是否允许集中到总部，还是必须“数据不出公司网络”？

第 1、4 项已确认；其余四项在 47 节给出了默认假设和“假设不成立时改哪一节”。
默认假设不阻塞 P1 主干；如果业务答案相反，只改对应边界，不推翻 link、
任务绑定和 scope 模型。

## 26. 决策记录

| 编号 | 决策 | 理由 |
| --- | --- | --- |
| ADR-001 | 复用 `companies`，不引入子公司实体 | 资产、scope、任务、agent 共用一个 `company_id` |
| ADR-002 | agent 只出站，不开入站 | 降低攻击面，适配 NAT/防火墙 |
| ADR-003 | 一个 agent 一个公司，一个任务一个公司 | 防止 scope 和证据串环境 |
| ADR-004 | 任务粘住 worker/tunnel，不自动迁移 | 容器、工作区和出口路径会丢状态 |
| ADR-005 | 证据按模式采集 | worker 在 worker 采集；tunnel 的正文在 panel connector 采集，agent 只记连接元数据 |
| ADR-006 | scope 在 worker、panel connector 和 tunnel 强制执行 | 面板不是唯一信任边界，tunnel 也不能信任 proxy 流自报 |
| ADR-007 | 不做项目/评估层 | 当前场景以任务为唯一工作单元 |
| ADR-008 | 原生 link，不用 chisel/gost/Stowaway 做底座 | 它们是隧道工具，不含注册、调度、证据语义 |
| ADR-009 | 企业页是唯一组织入口 | 避免两套组织模型和两套权限 |
| ADR-010 | Windows P1 只做 tunnel；modern/legacy 双通道，每台一个 exe | Server 2008 R2 SP1+ 不装 Docker/WSL2 也能接入；EOL 系统与新版隔离，避免把旧工具链带进主线 |
| ADR-011 | 工具执行位置显式化 | tunnel 不执行工具；需要工具时绑定 worker 或 panel 本地 worker |
| ADR-012 | TaskFS 是 P1 前置 | 否则文件工具写 panel、Bash 写 agent，工作区分裂 |
| ADR-013 | 授权与 scope 分离 | scope 是“能打哪”，授权是“谁允许、何时有效” |
| ADR-014 | P1 不支持任务改派 | 容器和工作区在远端，静默迁移会丢状态 |
| ADR-015 | tunnel 只做 TCP egress | 避免通用代理/C2；UDP、raw SYN、BIND、PCAP 显式不支持 |
| ADR-016 | Windows native 模式放 P3 | PowerShell/AD 工具需要独立沙箱、ACL、Job Object 和证据模型 |
| ADR-017 | Agent 内置回连代理，持久化显式可选 | 内网常被 FortiGate 等拦截出站，手搭 SSH 隧道不可交付；SOCKS5/SOCKS5h + HTTP CONNECT 覆盖现场代理，仅作用于 Agent→Panel 控制链路，默认不落盘，`--persist-proxy` 才写入受 ACL 保护的 `agent.json`；详见 51 节 |

## 27. 设计审查：缺口与处理

### 27.1 审查方法

按代码路径逐项对照，而不是只看文档：

- 执行入口：`agent/sandbox.go`、`sandbox/client.go`、`sandbox/policy.go`
- 工具位置：`agent/webfetch.go`、`agent/filetools.go`、`server/sharedbrowser.go`、
  `server/assembly.go`、`server/customtool.go`
- 平台差异：`sandbox/docker.go`（只 dial `unix`）、`build.sh`、`release.yml`
- 证据链路：`traffic`、`traffic_evidence_snapshots`、`finding_traffic_bindings`
- 部署假设：`docker-compose.yml` 的共享 `./data/tasks`

### 27.2 P0：不补就无法上线

| # | 缺口 | 影响 | 处理 |
| --- | --- | --- | --- |
| 1 | 面板侧 WebFetch / browser / custom HTTP / stdio MCP 到不了公司内网 | 远端任务只剩 Bash，浏览器和 HTTP 证据能力缺失 | 5.1 工具执行位置；P2 落 agent 侧工具 |
| 2 | 文件工具直接写 panel 的 `TaskDir` | Bash 写 agent、Read/Write 写 panel，工作区分裂 | 14 节：TaskFS 进 P1，不以禁用文件工具作为完成标准 |
| 3 | 远端证据没有接入现有 `traffic`/`evidence` 表 | 证据进不了 UI、报告、finding 绑定 | 13.1 节：兼容记录 + manifest + 校验入库 |
| 4 | 去掉项目层后没有授权记录 | 内网测试缺少合规依据，scope 被误当成授权 | 12.3 节 + `company_authorizations` |
| 5 | Windows 只有文字承诺 | 单 exe、Service、ACL、proxy 流未验证，agent 可能跑不起来 | 18 节 + P1 验收 |
| 6 | scope 收窄/吊销依赖下一次 exec | 存在越界窗口 | 9.6 控制消息 + ack |
| 7 | panel 录制代理 CA 与 agent capture CA 未区分 | 信任链和证据归属不清 | 13.1 节：每任务 CA，任务结束销毁 |
| 8 | 面板可能仍在本地执行工具 | `SUNCROW_SANDBOX=required` 被绕过 | 5.1 节 + 保持 fail closed |

### 27.3 P1：上线前应补齐

| # | 缺口 | 影响 | 处理 |
| --- | --- | --- | --- |
| 9 | 任务凭据如何下发到 agent 未定义 | 远端 exec 拿不到 API key/密码 | 设计 per-exec secret bundle，短期有效、不落盘 |
| 10 | MCP / browser 在 agent 侧的生命周期 | 子进程、配置、健康、清理 | P2；先禁用并明确报错 |
| 11 | 多 agent 同机命名冲突 | 容器/网络/CA/端口互相踩 | 18.11 命名空间规则；做不到就禁止同机 |
| 12 | 只有任务数容量，没有 CPU/内存/磁盘配额 | 一个任务可占满 agent | `runner_quotas` + admission control |
| 13 | 任务改派没有机制 | 工作区/容器状态会丢 | P1 明确不支持；P2 再做快照/恢复 |
| 14 | Windows 升级/回滚细节 | 文件锁、服务停止、签名校验 | 18.10 + 签名 manifest + 保留上一版本 |
| 15 | RBAC 未定义 | 谁能批准 agent、改 scope、看证据 | P1 最小 admin/operator/viewer；子公司登录再扩展 |
| 16 | 数据生命周期未定义 | 保留、删除、备份、法务保留 | 按 `company_id` 的保留策略；agent 工作区备份 |
| 17 | 被攻陷 agent 的威胁模型 | 可伪造结果/证据 | 残余风险；签名、序号、交叉验证、审计告警 |
| 18 | 现有单 runner 部署的兼容 | 升级后旧部署不可用 | feature flag；保留 `SUNCROW_RUNNER_URL` 路径 |
| 19 | 完全隔离网段 | 无法实时连接 | 待确认；P3 做 store-and-forward |
| 20 | 协议版本兼容 | 混合版本 panel/agent | 主版本不匹配拒绝；发布支持矩阵 |
| 21 | 任务取消/删除的远端收尾 | 容器、证据、spool 残留 | 15 节 + `kill_task`/`delete_task` |
| 22 | 内网 DNS / NTLM 代理 | 解析失败或认证失败 | 文档化：split DNS、HTTP Basic；NTLM 暂不支持 |
| 23 | Windows native 执行 | PowerShell/.NET/AD 工具跑不了 | P3 native 模式；P1 tunnel 明确不冒充执行点 |
| 24 | 观测与告警 | agent 离线、采集积压无人知 | P1 最小指标/审计/离线告警；P3 做完整每公司视图和容量趋势 |
| 25 | 证据 manifest 签名与重放 | 证据可被替换/重放 | 13.1：agent 证书签名 + 单调序号 + panel 记录 |
| 26 | 面板单点 | 面板挂了全部停 | 明确非目标；先做备份/恢复 |
| 27 | tunnel 绕过 scope | Windows tunnel 被攻陷后成为通用代理 | agent 二次校验 task/scope/revision/DNS；连接审计；只允许 panel 会话建流 |
| 28 | tunnel 证据边界不清 | 把连接元数据冒充 HTTP 正文 | 13 节：正文由 panel connector 采集；SOCKS5 任务明确标注“无正文证据” |
| 29 | worker 与 tunnel 双绑定不一致 | 任务跑到错误公司或错误网段 | 复合外键 + 服务层模式校验 + 双公司测试 |

### 27.4 残余风险

这些不是靠设计文档能消除的，必须写进部署和运营要求：

- **被攻陷的 agent 可以撒谎。** 哈希只证明“收到的是这份内容”，不证明“内容是真的”。
  需要签名、序号、交叉验证和异常审计，不能把 agent 当完全可信。
- **agent 主机是高价值目标。** rootless Docker 降低影响，但不是完整沙箱；主机被控
  等于该公司的执行点被控。
- **tunnel 是受控代理，不是无风险通道。** 被攻陷的 tunnel 可以转发或记录它能看到
  的流量；必须把 scope、短 TTL、并发限制和拒绝审计一起上线。
- **tunnel 不支持所有渗透工具。** 需要 raw SYN、UDP、PCAP 或必须在本机执行
  PowerShell/AD 的任务不能声称支持；preflight 必须显式阻断。
- **网络可达性会漂移。** 路由、ACL、VPN 变化会让“昨天能打”今天不能打；网络覆盖
  必须持续更新，不能当成静态配置。
- **AV/EDR 可能拦截。** 签名降低误报，但不能保证；需要 allowlist 和人工介入路径。
- **Windows 路径/权限边界多。** ADS、UNC、reparse point、长路径、ACL 都要测试，
  不能只靠 `filepath.Clean`。

### 27.5 结论

方案的主干是成立的：反连 agent、worker/tunnel 双模式、任务绑定、scope 双重执行、
按模式采集证据、企业页统一组织模型。但“tunnel 不等于执行点”和“TaskFS”是原方案
里最容易导致上线后不可用的两个缺口，已经前置到 P1；授权记录、控制消息、Windows
单 exe（modern/legacy 双通道）验收和证据管线也已补齐。

25 节的第 1、4 个问题已确认：能部署 agent 即视为允许出站到 panel；Windows
覆盖 Server 2008 R2 SP1+ x64。其余四项已在
47 节转成默认假设和变更边界，不再阻塞协议与 P1 拆解。进入实现前只需业务方
确认剩余默认假设；不确认的项按默认值执行，并在验收记录中标注。

## 28. 工具执行平面（详细）

### 28.1 路由模型

每个工具声明一个执行位置，panel 不猜测：

| 位置 | 含义 | 例子 |
| --- | --- | --- |
| `panel` | 不需要目标网络，访问公网或本地 DB | LLM、planner、report、notify、OSINT |
| `worker-agent` | 需要目标网络，但不能进任务容器 | fetch、browser、stdio MCP、PCAP |
| `worker` | 必须在任务容器里执行 | Bash、脚本工具、Python |

工具注册表增加 `execution` 字段；任务创建时做 preflight：

- 任务需要的工具集合 → 需要的 worker/tunnel 能力集合；
- worker 上报 `capabilities`（`exec`、`taskfs`、`fetch`、`browser`、`mcp`、`pcap`）；
- tunnel 只上报 `proxy`、`connect`，不能声明任何工具执行能力；
- 能力不匹配时，任务在开始前失败或排队，不能跑到一半才发现。

### 28.2 fetch

`fetch` 有两种合法路径：

1. `worker` 模式：worker agent 侧 fetch 服务提供 WebFetch/custom HTTP；
2. `tunnel` 模式：panel 侧 fetch 使用任务绑定的 EgressConnector，正文由 panel
   capture 采集。不能把 fetch 请求发到 tunnel agent 的 `/v1/tasks/{id}/fetch`。

两种路径都必须：

- 复用 `intercept.PinnedDialer` 的语义：解析、scope 校验、连接固定 IP；
- 走对应任务的 egress policy，不用无约束的 panel 代理；
- 重定向逐跳检查；
- 请求/响应交给实际执行点的 capture，写入证据链路；
- 支持 `HTTP_PROXY` / `HTTPS_PROXY`（Basic 认证），NTLM 暂不支持；
- worker 模式通过 `/v1/tasks/{id}/fetch` 调用；tunnel 模式由 panel 本地调用
  connector，不经过 tunnel 的 HTTP API。

### 28.3 browser

worker agent 侧浏览器是 per-agent 服务，不是 panel 的共享 Chromium，也不是
tunnel 能力：

- 每个任务独立 profile，任务结束归档或销毁；
- 只信任该任务的 capture CA；
- 通过 CDP 代理把截图、DOM、控制台、网络事件回传 panel；
- 操作员接管通过 `cdp` 流，一次只允许一个持锁者；
- 浏览器进程绑定任务生命周期，任务取消/删除时强制结束；
- 浏览器进程只能通过任务 egress/capture 代理出站，不能直接使用 worker 主机的
  默认路由；自带网络栈或忽略系统代理的浏览器模式不支持；
- 没有浏览能力的 worker 必须在 preflight 阶段拒绝 browser 任务；只有 tunnel
  绑定的任务直接标记 `missing_capability`。

### 28.4 MCP

worker agent 侧 MCP supervisor：

- stdio MCP 在 agent 上以子进程运行，per-task 或 per-agent 作用域；
- HTTP MCP 按 server 配置选择 panel 或 worker agent；内网地址只能走 worker
  agent 或 panel EgressConnector，不能落到 tunnel；
- worker agent 侧 MCP 进程只能通过任务 egress/capture 代理访问目标，不能直接
  使用主机默认路由；
- MCP 配置和凭据按任务下发，不写入 agent 全局配置；
- 工具列表在连接时缓存并带版本；panel 合并到任务工具目录；
- 子进程崩溃、超时、输出超限都要有明确错误，不能静默重连循环；
- 任务结束时终止所有子进程，清理临时目录和端口。

### 28.5 custom tools

- `script` / `python` 类型继续在 worker 内运行；
- `http` 类型走 worker `fetch`，或 tunnel 模式的 panel fetch + EgressConnector；
- 面板本地执行只允许 `panel` 类型工具；
- 任何工具都不允许在 panel 上“兜底”执行目标网络请求。

### 28.6 降级规则

- worker 能力不足：任务开始前失败，错误写 `missing_capability`。
- 浏览器/MCP 不可用：UI 明确标记“该 agent 不支持”，不自动换到 panel。
- fetch/egress 不可用：WebFetch 工具在该任务中隐藏，而不是调用失败后才提示。
- tunnel 模式遇到 UDP/raw SYN/BIND/PCAP：preflight 直接拒绝，不降级到本机直连。

## 29. 凭据下发

### 29.1 原则

- 面板只下发任务级凭据，不下发面板全局密钥。
- 凭据只下发到实际执行工具 worker：远程 worker 走加密 bundle，panel 本地
  worker 在进程内注入；tunnel 不接收任务 secret，也不参与 secret lease。
- `execution_plane=runner` 的 `runner_id` 必须指向 `execution_mode=worker`；
  tunnel 不能创建 secret lease，服务层和数据库约束都应拒绝。
- `secret_leases.runner_id` 允许为空，只有 `execution_plane=panel` 时为空；
  `execution_plane=runner` 时 runner_id 必填，不能用一个“空 runner”同时表示
  panel 本地和未绑定。
- 凭据不写 agent 磁盘、不进命令行、不进日志、不进证据。
- 每次 exec 一个短期 lease；任务结束、超时、吊销时立即失效。

### 29.2 Bundle

agent 在 enroll 时额外生成一对 X25519 密钥，专门用于 secret 加密；公钥登记到
`runners.secret_public_key`，私钥存 `<data-dir>/identity/secret.key`，不出主机。
证书密钥只用于 mTLS 签名，**不能拿 ECDSA 公钥当 X25519 用**。

panel 用该 X25519 公钥做混合加密（X25519 + HKDF + AES-256-GCM），bundle 包含：

```json
{
  "lease_id": "uuid",
  "task_id": "42",
  "runner_id": "uuid",
  "execution_plane": "runner",
  "issued_at": "...",
  "expires_at": "...",
  "items": [
    {"name": "API_TOKEN", "kind": "env", "value": "..."},
    {"name": "client.pfx", "kind": "file", "value": "base64..."}
  ]
}
```

agent 在内存中解密；`env` 注入 exec 环境，`file` 写入 tmpfs/临时目录并在 exec 后删除。

### 29.3 生命周期

- 面板记录 `secret_leases`：谁、哪个任务、哪个执行面（panel/runner）、哪些
  secret、何时过期；远程 lease 带 runner_id，panel 本地 lease 为 null。
- 任务暂停超过 TTL 时，lease 失效；恢复时重新签发。
- 吊销 agent 或任务取消时，发送 `revoke_secrets` 控制消息，agent 立即清除内存中的值。
- secret 密钥轮换与证书轮换分开：换 X25519 密钥后必须重新登记公钥，旧 lease
  立即失效并重新签发。
- agent 启动时扫描并删除上次崩溃残留的 secret 临时文件；Linux 优先 tmpfs，
  Windows 用受 ACL 保护的临时目录。
- 审计只记录 `lease_id` / `secret_id`，不记录值。

### 29.4 注入与脱敏

- 优先 env；不要把 secret 拼进 shell 命令行。
- env 对同主机 root/调试工具可见；高敏感凭据优先 file 型注入，并限制容器权限。
- 文件型 secret 用 `0600`（Linux）或 ACL（Windows），exec 后删除。
- agent 日志、exec 输出、证据采集都要对已知 secret 值做脱敏。
- 模型可见的工具输出必须经过脱敏，不能把 secret 回显给 LLM。

### 29.5 数据模型

```sql
CREATE TABLE secret_leases (
    id          UUID PRIMARY KEY,
    task_id     BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    runner_id   UUID REFERENCES runners(id) ON DELETE RESTRICT,
    execution_plane TEXT NOT NULL CHECK (execution_plane IN ('panel','runner')),
    secret_ids  JSONB NOT NULL,
    issued_at   TIMESTAMPTZ NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    CHECK (
        (execution_plane = 'panel' AND runner_id IS NULL)
        OR (execution_plane = 'runner' AND runner_id IS NOT NULL)
    )
);

CREATE OR REPLACE FUNCTION secret_leases_validate_runner() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    mode text;
    runner_company BIGINT;
    task_company BIGINT;
BEGIN
    IF NEW.runner_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT execution_mode, company_id INTO mode, runner_company
      FROM runners WHERE id = NEW.runner_id;
    SELECT company_id INTO task_company FROM tasks WHERE id = NEW.task_id;
    IF mode IS DISTINCT FROM 'worker' THEN
        RAISE EXCEPTION 'secret lease runner must be a worker'
            USING ERRCODE = '23514';
    END IF;
    IF runner_company IS DISTINCT FROM task_company THEN
        RAISE EXCEPTION 'secret lease runner is not in task company'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER secret_leases_runner_trg
    BEFORE INSERT OR UPDATE OF task_id, runner_id
    ON secret_leases
    FOR EACH ROW EXECUTE FUNCTION secret_leases_validate_runner();

CREATE INDEX idx_secret_leases_task ON secret_leases (task_id, expires_at DESC);
CREATE INDEX idx_secret_leases_live ON secret_leases (expires_at)
    WHERE revoked_at IS NULL;
```

panel 本地 worker 的 lease 只记录 `execution_plane='panel'`，secret 在 panel
进程内注入，不生成 X25519 bundle，也不经过 link；远程 worker 必须使用 bundle
并校验 `execution_plane='runner'`。两种 lease 共用同一张表，吊销/审计/过期
语义一致。

## 30. TaskFS 详细设计

P1 的 TaskFS 只服务 Linux worker 和 panel 本地 worker。Windows `tunnel` 没有
TaskFS；如果以后做 P3 Windows native worker，再按同一根目录/ACL 规则实现，
不能把 tunnel 的数据目录当任务工作区。

### 30.1 目录布局

```text
Linux:   <data-dir>/tasks/<task_id>/     # 默认 /var/lib/suncrow/agent/tasks/<task_id>/
Windows: <data-dir>\tasks\<task_id>\     # 默认 %ProgramData%\Suncrow\agent\tasks\<task_id>\

<task_id>/
├── main/            # 默认工作目录
├── i<run_id>/       # 每次 intent 的运行目录
├── uploads/         # 操作员上传
├── evidence/        # 采集 blob / manifest
└── tmp/             # 临时文件，任务结束清理
```

worker 只挂载 `<task_id>` 到 `/workspace`，容器内路径保持 POSIX。

Kubernetes backend：agent 必须挂载与 worker 相同的 data PVC 到
`<data-dir>/tasks`，TaskFS 直接操作该 PVC；worker pod 用 `subPath=<task_id>`
挂载 `/workspace`。如果 agent 无法挂载该 PVC，就不要声称支持远端文件工具，
preflight 直接拒绝 `taskfs` 能力。

远端模式下，panel 只把“任务相对路径”发给 agent；`SandboxRunInfo.TaskDir` 仅用于
在 panel 侧计算相对路径，不把 panel 主机路径写进 `ExecRequest.Workdir`。

### 30.2 操作

HTTP over stream 上的 `/v1/tasks/{id}/fs/...` 接口提供：

- `Stat`、`List`、`Walk`、`OpenRead`、`OpenWrite`、`Rename`、`Remove`、`Mkdir`；
- 分块 1 MiB，带 offset 和 sha256，可断点续传；
- 读支持 `Range`，写支持 `atomic`（临时文件 + fsync + rename）；
- 大文件设置上限；超过上限直接拒绝，不静默截断。

### 30.3 一致性

- 任务运行时 agent 是唯一源；panel 只读镜像。
- 面板写入（上传、文件工具）通过 TaskFS，带 per-path advisory lock。
- Bash 不受 TaskFS 锁控制，可能和文件工具并发写；panel 检测 mtime/size/hash 变化，
  冲突时提示而不是覆盖。
- 任务暂停时允许操作员写入；任务运行时写操作必须显式确认。

### 30.4 安全

- 根目录约束，拒绝 `..`、绝对路径逃逸、UNC、ADS、设备名、reparse point、符号链接；
- Windows 长路径使用 `\\?\`；
- 文件权限：Linux `0640/0660` 按执行组；Windows ACL 限制到服务账户；
- 工作区不可执行（`noexec` 或等价策略），脚本通过解释器运行。

### 30.5 配额与性能

- 每任务最大字节数、最大文件数、最大单文件；
- agent 磁盘水位低于阈值时拒绝新任务；
- 列表分页、批量 stat、压缩传输；
- 多个文件流并发有上限，避免占满 link。

## 31. 证据完整性与链

### 31.1 Manifest

```json
{
  "task_id": "42",
  "capture_source": "worker",
  "source_id": "0f4f7d9e-...",
  "agent_id": "uuid",
  "agent_cert_serial": "...",
  "sequence": 17,
  "prev_manifest_hash": "...",
  "manifest_hash": "...",
  "captured_at": "...",
  "items": [
    {"sha256": "...", "size": 1234, "kind": "http_exchange", "content_type": "..."}
  ],
  "signature_alg": "ECDSA-P256-SHA256",
  "signature": "..."
}
```

`manifest_hash` 是对“去掉 `signature` 字段后的 JSON”做 RFC 8785/JCS 规范化再
SHA-256；worker agent 用证书私钥对 `manifest_hash` 签名。tunnel 模式的正文
manifest 由 panel EgressConnector 签名，`capture_source='panel'`，不能借用
tunnel 证书冒充“agent 采集”。panel 用已登记证书验签，检查 serial 未吊销，并把
`manifest_hash` 与原序写入数据库。

证据由 panel 拉取：`GET /v1/tasks/{id}/evidence/manifests?after_seq=N` 和
`GET /v1/tasks/{id}/evidence/blobs/{sha256}`。panel 验签/验哈希/入库后，通过
`evidence_ack` 控制消息回执；agent 收到回执才允许删除本地 manifest。

### 31.2 防重放

- `sequence` 单调递增，`prev_manifest_hash` 形成哈希链；
- agent 持久化每个任务的最后 sequence；重启后继续递增，不重置；
- panel 记录每个任务最后接受的 sequence；
- 重复、跳号超出窗口、链断裂都拒绝并告警；
- panel 收到后回执并记录 receipt hash，agent 才能删除本地 manifest。
- blob 在 panel 校验并落盘后才允许 agent GC；未 ack 的 blob 不能因为任务结束就删。
- 数据不出网模式下，`evidence_ack` 只确认 manifest 摘要和 agent location 已登记，
  不代表 blob 可以删除；是否删除由该公司的本地保留策略决定。
- tunnel 的连接审计单独单调编号，只证明“发生过哪条连接”，不能与正文 manifest
  混为同一条证据链。

### 31.3 入库映射

- `evidence_blobs(sha256 PK, size, media_type, created_at, deleted_at)`：只描述内容，
  不把“当前在哪台 agent 上”塞进主键；
- `evidence_blob_locations(sha256, location_kind, company_id, runner_id, path,
  verified_at, last_seen_at, deleted_at)`：同一 blob 可以同时有多份物理副本；
- `evidence_manifests(id, task_id, source_id, capture_source, runner_id, sequence,
  prev_hash, signature, created_at)`
- `evidence_snapshot_map(manifest_id, item_sha256, snapshot_id)`
- 现有 `traffic_evidence_snapshots` 和 `finding_traffic_bindings` 继续作为 UI/报告入口；
  通过 mapping 表把远端 item 绑定到 snapshot。

`evidence_snapshot_map` 写入时必须校验 `evidence_manifests.task_id` 与
`traffic_evidence_snapshots.task_id` 相同；历史 snapshot 的 `task_id` 为空时
只允许 panel legacy 路径。`finding_traffic_bindings` 绑定前还要校验 finding
的 task/company 与 snapshot 一致。数据库约束或服务层事务必须至少有一处强制，
不能只靠 UI。panel location 没有 company 只表示内容副本可复用，不是跨公司
引用证据的许可。
- 证据列表、详情和导出都必须按 task/finding 的 `company_id` 过滤；不能只按
  `sha256` 查 location 后把结果返回给任意公司。panel location 是内容层，
  不是权限层。

P1 默认每个 blob 至少有一条 `location_kind='panel'` 的 location，落在 panel 的
`<data-dir>/evidence/blobs/<sha[:2]>/<sha256>`；对象存储接入后只改 location 的
`path` 和 blob store 实现，不改 manifest/mapping。`location_kind='agent'` 只用于
“数据不出网”模式：同一 sha256 可以在多个 agent 上存在，必须分别登记 company、
runner 和 path；panel 只有摘要时，finding 绑定必须带“证据未集中”状态，不能
把任意一个 agent 的副本当作 panel 已入库。agent-only 绑定只能选
`company_id = task.company_id` 的 location；panel location 的 company 为空，
可服务所有公司，但必须经过同一个哈希校验。

### 31.4 完整性与真实性

- 哈希和签名证明“内容没被替换”，不证明“内容是真的”；
- 被攻陷 agent 可以伪造请求/响应；panel 需要交叉验证（目标侧日志、独立探针、人工复核）；
- 报告中标注证据来源 agent 和采集方式，不把远端证据当成绝对真相。

### 31.5 保留与导出

- 按公司配置保留期；
- 导出包含 manifest + 验签结果 + 每个 blob 的可用 location；panel 无副本时导出
  清单和摘要，并标明“需从指定 agent 取回”；
- 法务保留阻止 GC；
- 删除采用 tombstone + 引用计数，不物理删除仍被 finding 引用的 blob。

## 32. 调度、队列与配额

### 32.1 队列状态

```text
unbound → queued → assigned → dispatched → running → done
                        │          │
                        │          ├── paused_runner_offline
                        │          └── needs_attention
                        └── （prepare 失败且未 dispatch 可清绑定重新排队）
```

`finishing` 是请求内瞬态，不单独持久化；如果要展示“收尾中”，由 `running` +
前端派生，不新增枚举。每次状态变化写审计；`queued` 必须带原因
（无 worker、无 tunnel、容量不足、授权无效、能力/协议不匹配）。

### 32.2 容量向量

agent 不只按任务数：

- `max_tasks`（worker）
- `max_proxy_streams`（tunnel；并发 `proxy` 流上限）
- `max_streams_per_task`（tunnel；单个任务可预留的上限）
- `max_cpu_millis`
- `max_memory_bytes`
- `max_disk_bytes`
- `max_network_mbps`（可选）

任务声明资源需求；调度器做向量加法，放不下就排队。

`runners.capacity` 是调度器看到的并发上限，但单位随模式变化：worker 是任务数，
tunnel 是并发 `proxy` 流数。worker 必须满足 `capacity <= max_tasks`；tunnel
必须满足 `capacity <= max_proxy_streams`，且单次 `egress_prepare` 的
`max_streams <= max_streams_per_task`。两者不一致时以更小值为准。tunnel 的
`max_tasks` 不参与调度，避免把“1 个任务 = 1 条流”当成事实。

### 32.3 公平性

- 每公司最大并发；
- 每 agent 最大并发；
- 全局最大并发；
- 队列按等待时间 aging，避免小公司饿死；
- 不支持抢占；资源在任务创建时预留。

### 32.4 排水与改派

- `draining` agent 不再接新任务；
- 已排队但未 dispatch 的任务，可改派到同公司兼容 agent，必须显式操作并审计；
- 已 dispatch/running 的任务不改派，等完成或操作员取消；
- P1 不支持运行中任务改派；P2 再做工作区快照和容器状态恢复。
- 任务暂停时释放调度 reservation，但保留容器和工作区；恢复时重新 `prepare`，
  重新做容量/能力检查，避免暂停任务长期占用容量。

## 33. 任务生命周期与控制

### 33.1 消息

| 消息 | 方向 | 作用 |
| --- | --- | --- |
| `prepare` / `release` | panel → agent（HTTP） | 预留/释放任务容量，下发 scope/capabilities |
| `egress_prepare` | panel → tunnel（control + ack） | 安装 tunnel 侧 reservation，下发 token hash、scope、revision、TTL 和并发上限 |
| `egress_reservation` | panel → worker（control + ack） | 安装 worker 侧 grant，下发明文 token；worker 启动 per-task bridge 后才 ack |
| `egress_release` | panel → tunnel（control） | 任务结束、取消、暂停或重连超时后释放出口 |
| `accepted` / `rejected` | agent → panel（HTTP） | 接受或拒绝（容量/能力/授权） |
| `exec` | panel → agent（HTTP） | 执行一次命令，带 `exec_id` |
| `exec_result` | agent → panel（HTTP） | 结果、退出码、耗时、截断标志 |
| `delete_task` | panel → agent（control） | 删除任务容器/网络/临时文件 |
| `reconcile` | panel → agent（control） | 断线后对齐容器、exec、reservation 和活跃流 |
| `heartbeat` | agent → panel（control） | 健康、容量、版本 |
| `scope_update` / `drain` / `revoke` / `rotate_cert` | panel → agent（control） | 策略、排水、吊销、证书轮换 |
| `revoke_secrets` / `evidence_ack` | panel → agent（control） | 清除 secret / 确认证据可 GC |
| `state_snapshot` | panel → agent（control） | outbox 过期后的全量对齐 |

控制消息的权威清单、ack 和重放语义以 41.8 为准；本表只列任务生命周期里会用到
的消息，不另造一套 `control` 泛化类型。

### 33.2 幂等与重试

- `exec_id` 在任务生命周期内唯一；agent 持久化结果索引，重启后仍可查。
- 标记 `retry_safe`：
  - 读操作、扫描、查询：可重试；
  - 写操作、利用、反弹 shell：不可自动重试。
- 不可重试的 exec 在 `dispatched` 后断线，panel 标记 `needs_attention`，不自动重跑。
- 重连后先 `reconcile`，再决定返回缓存结果还是人工确认。

### 33.3 取消与清理

- 取消先发送 `kill_task`，agent 终止进程树/容器并释放 reservation；需要清理
  工作区时再发送 `delete_task`；
- Linux 用进程组 + SIGTERM/SIGKILL；Windows 用 Job Object；
- 等待宽限期后强制清理；
- 清理容器、网络、临时文件、secret lease、浏览器进程、MCP 子进程；
- 证据先 finalize，再清理工作区（按保留策略）。

### 33.4 孤儿回收

- agent 启动时按 label 扫描自己的容器/网络；
- 有对应任务且未删除 → 接管；
- 无对应任务 → 进入 `orphaned`，等待 panel 确认；
- 超过宽限期且 panel 不可达 → 本地记录并停止，不自动删除证据。

## 34. 主机准备与多 agent

### 34.1 主机基线

| 项 | Linux worker | Windows tunnel |
| --- | --- | --- |
| 版本 | 主流 x86_64/arm64 发行版 | Windows Server 2008 R2 SP1+ x64（含 Core）/ Windows 10/11 21H2+；2016+ 用 modern，2012 R2/2012/2008 R2 用 legacy |
| 资源 | 4 vCPU / 8 GB / 100 GB SSD 起 | 1 vCPU / 512 MB / 1 GB 可用空间起；只做代理时无需 worker 资源 |
| 运行时 | Docker Engine 24+（P1）；Kubernetes 不进入 P1 验收 | 无；单 exe，无 Docker/WSL2/Python/.NET 运行时；legacy 仅需系统补丁 |
| 时间 | NTP/chrony 同步 | w32time 同步 |
| 网络 | 出站 8443 到 panel，无入站 | 出站 8443 到 panel，无入站；能路由到目标网段 |
| 账户 | 专用用户 + docker 组；优先 rootless | 安装时管理员；运行时专用低权限账户/NetworkService |

### 34.2 多 agent 同机

- 所有容器/网络/volume 名称加 `<agent_uuid>` 前缀；
- 工作区、CA、browser profile、MCP 端口按 agent 隔离；
- tunnel 的 named pipe、临时连接、连接审计和证书按 agent 隔离；
- 一个 agent 的吊销/删除不影响另一个；
- 同机 agent 必须属于不同公司时，额外验证工作区和证据不可互读；
- 做不到隔离就禁止同机，不做“理论支持”。

### 34.3 Windows tunnel 注意事项

- 不要求用户登录会话；Service 在会话 0 运行，注销不影响 egress。
- 不要求 Docker Desktop、WSL2 或本地管理员；安装服务用管理员，运行用低权限账户。
- Server 2012 R2/2012/2008 R2 使用 `legacy` 通道。Server 2008 R2 要求 SP1 和
  KB4474419；Server 2012 R2 建议装最终累计更新。Server Core 不要求 PowerShell
  或 .NET，`suncrow-runner.exe service install` 和 `sc.exe` 足够。
- link 的 mTLS 使用 Go 自带 TLS 栈，不依赖 Schannel；不要为了 agent 修改
  `HKLM\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL`。但宿主机的
  `w32time`、DNS 和到 panel 的 8443 出站必须正常。
- Windows Firewall 只需放行出站 `8443`；目标网段放行由公司 ACL 决定。
- 不支持 UDP、raw SYN、BIND、ICMP 隧道和 PCAP；需要这些能力的任务在 preflight
  直接失败。
- 若主机启用了出站代理，只支持 HTTP CONNECT Basic；NTLM 代理需公司侧转换。
- `doctor --mode tunnel` 必须验证 link、证书、时钟、route、proxy 和
  `build_channel`/OS 构建号；不能检查 Docker。`legacy` 通道对 EOL 系统给出
  告警，但不改变授权或 scope。

### 34.4 临时测试窗口 Agent

默认不要求每个子公司常驻 agent。测试开始前由 IT 提供一台受支持的主机或跳板机，
在测试窗口内临时安装 agent；测试结束后排空、吊销并卸载。这样不需要默认建设
DMZ relay，也不需要长期维护每家公司到总部的通道。

前提只有一条：IT 能在这台主机上部署 agent。能部署就视为已经允许 agent 出站
连接 panel 的 `8443`，不再单独论证 VPN、SD-WAN 或 DMZ。

运行前仍要实测两件事，确认的是事实，不是重新讨论“要不要”：

- agent 到 panel `8443` 实际可达；
- agent 到本次 scope 的目标网段实际可达。

panel 实测失败时，按部署/网络故障处理，不启动任务，不回退本地执行；目标不可达
时，preflight 直接拒绝，必须缩小 scope 或更换主机位置后才能启动。

#### 34.4.1 测试前准备

IT 在测试窗口开始前完成：

| 项 | 要求 |
| --- | --- |
| 主机 | 受支持的 Linux worker 或 Windows tunnel，x86_64/arm64 |
| 运行时 | Linux worker：Docker Engine 24+；Windows tunnel：无，单 exe |
| 时间 | 已同步 NTP，偏差在允许范围内 |
| 出站 | 能访问 panel 的 `8443`；能部署 agent 即视为已开通，实际连通由 `doctor` 校验 |
| 路由 | 能到达本次 scope 的目标网段 |
| 入站 | 不开放任何编排端口；agent 只出站 |
| 账户 | Linux worker：专用账户 + 最小 Docker 权限；Windows tunnel：安装管理员，运行低权限 |

主机准备好后，用 `doctor` 实测并把结果上报 panel，不靠口头确认：

```text
suncrow-runner doctor --mode tunnel --check panel,egress,clock,route,proxy
suncrow-runner doctor --mode tunnel --check route --to 10.20.0.0/16
```

`route` 检查只做连通性探测，不代表该网段已授权；授权仍由任务的
`company_authorization` 和 scope 决定。

#### 34.4.2 安装与接入

1. 在企业页为该 `company_id` 创建 runner，选择 `execution_mode=tunnel`（Windows）
   或 `worker`（Linux）；`tunnel` 再按系统版本选择 `build_channel`。标签写明
   临时属性，例如
   `deployment=ephemeral`、`site=company-a-office`、`network=10.20.0.0/16`。
2. 生成一次性 enrollment token；token 绑定该 runner 和公司，短 TTL。
3. 把 `suncrow-runner` / `suncrow-runner.exe`（legacy 为
   `suncrow-runner-legacy.exe`）单文件复制到主机，按面板给出的固定安装路径
   安装后执行 `enroll`。
4. 操作员在 panel 批准；agent 建立 mTLS link 并进入 `online`。
5. 创建任务前跑 preflight：执行 worker 可用（panel 本地或 Linux worker）、
   tunnel 在线、证书有效、目标可达、scope 非空。
6. 任务启动后粘住 worker/tunnel；任一侧断线时任务暂停，不自动迁移，不降级到
   未授权直连。

临时节点同样必须有 `company_id`，不能做成“无公司归属的公共跳板”。同一台机器
如果要在另一个测试窗口服务另一家公司，必须重新 enroll 一个新的 agent 身份，
不能复用旧证书、`data-dir` 或任务工作区。

#### 34.4.3 测试结束与清理

测试结束后按固定顺序收尾，不能直接关机：

1. panel 将该 runner 置为 `draining`，不再接受新任务。
2. 等待运行中的任务结束或由操作员取消；确认证据/连接审计已 finalize 并上传。
3. `revoke` 该 runner，证书和会话立即失效。
4. 停止并卸载服务；如果本次是临时节点且不再保留数据，在卸载时直接加
   `--purge --yes`（`--yes` 是第二次确认，缺少时命令会在停服务前拒绝执行）：
   - Linux：`suncrow-runner uninstall-service --purge --yes`；
   - Windows：`suncrow-runner.exe uninstall-service --purge --yes`。
   `--purge` 会删除 runner 标签管理的容器/网络、任务工作区、egress 审计目录
   和 `data-dir`（证书、`agent.json`、spool、日志）。
5. 服务已先行卸载时，可单独执行清理：
   - `suncrow-runner purge --data-dir <dir> --yes`；
   - Windows 使用同一个 exe。
6. 如果卸载时没有 purge，则手动清理数据目录：
   - 需要保留本地审计时，先导出再清理；
    - 不需要保留时删除整个 `data-dir`，并确认任务工作区、证据缓存、proxy 连接
      审计、证书和 `agent.json` 都已删除；
   - 不能只删二进制而留下证书和任务数据。
6. 在 panel 保留 runner 的吊销记录和审计，不删除历史任务与证据引用。

复用主机前必须确认：旧 `data-dir` 已清理、旧容器/网络/volume 已删除、旧 proxy
连接和证据没有残留。做不到隔离就换一台机器，不做“理论上清理干净”。

## 35. 威胁模型与 RBAC

### 35.1 信任边界

| 对象 | 信任级别 | 说明 |
| --- | --- | --- |
| panel | 高 | 持有 DB、CA、LLM 密钥 |
| agent | 中 | 执行点，可能被攻陷；证书可吊销 |
| worker | 低 | 运行不可信工具/目标交互 |
| target | 不可信 | 输出按不可信数据处理 |

### 35.2 威胁与缓解

| 威胁 | 缓解 | 残余风险 |
| --- | --- | --- |
| token 被盗/重放 | 一次性、短 TTL、绑定公司、TLS | 主机被控后可抢用 |
| 恶意 agent 注册 | 操作员批准、证书、审计 | 内部人员风险 |
| agent 被攻陷 | 最小权限、rootless、吊销、证据签名 | 可伪造结果 |
| tunnel 被攻陷 | 任务绑定、scope/DNS/端口校验、TTL、并发限制、连接审计 | 可转发其可见流量、可伪造连接结果 |
| MITM | mTLS、TLS 1.3、证书固定 | CA 泄漏 |
| 跨公司访问 | company_id 隔离、标签、测试 | 代码缺陷 |
| SSRF 到 panel | link 只允许注册/任务/受控 egress，不做任意代理 | 协议漏洞 |
| 供应链 | 签名镜像/二进制、SBOM、digest | 上游被投毒 |
| DoS | 流上限、配额、背压、限速 | 大规模洪泛 |

### 35.3 RBAC

| 角色 | 权限 |
| --- | --- |
| `admin` | agent 批准/吊销、证书、系统设置、所有公司 |
| `operator` | 在授权公司创建任务、改 scope、创建/排水代理节点、生成 token、批准 pivot、查看证据 |
| `reviewer` | 在授权公司只读 findings/证据/报告 |
| `viewer` | 在授权公司只读任务和资产 |

公司级访问用 `user_company_access(user_id, company_id, role)`。没有授权记录的公司，
operator 不能启动任务。所有特权操作写审计。

角色合成规则必须写死，避免“全局 operator 是否等于所有公司 operator”这种歧义：

- `user_roles.role='admin'` 是全局 admin，可访问所有公司；
- 非 admin 的 `user_roles` 只是默认角色，不自动授予任何公司访问；实际访问仍需
  `user_company_access` 行；
- 公司级有效角色 = `max(global_role, company_role)`，其中
  `admin > operator > reviewer > viewer`；
- 只有全局 admin 能批准/吊销代理节点、轮换证书、修改系统设置；公司 operator
  只能在已授权公司内创建节点、生成 enrollment token、排水和改 scope；
- 没有 `user_company_access` 的公司，除全局 admin 外一律 403，不按“全局角色”
  放行。

现状注意：现有登录仍只认 `auth.password_hash` 和 subject `Suncrow`，
`users` 表尚未接入登录。P1 先把当前登录账户映射为全局 `admin`，并落
`user_roles/user_company_access` 表；公司接口人登录后再启用 per-user 角色。
不要在没有登录迁移的情况下假装已经有多用户 RBAC。

`user_roles` 为空时，现有单账户登录按 admin 处理；一旦写入第一条 `user_roles`，
就必须显式授权，不能再靠“空表即 admin”兜底。

审计写入与状态变更必须在同一数据库事务内；不能先改状态再异步补审计，否则
回滚或崩溃会留下“改了但没记录”的窗口。agent 侧审计追加写本地文件，重连后
回传 panel，失败时保留本地并告警。

`audit_events.before/after` 只存脱敏后的字段；token、secret、请求正文、证书私钥
不得进入审计。

## 36. 数据生命周期与备份

### 36.1 保留

- 任务工作区：默认 30 天；
- 证据 blob：默认 180 天；
- 审计：默认 1 年；
- 公司可配置；法务保留优先。

### 36.2 删除与 GC

- 任务删除 → tombstone；面板和 agent 分别清理；
- P1 的任务删除只写 tombstone，不物理删除 `tasks` 行；`evidence_manifests.task_id`
  是 `ON DELETE RESTRICT`，物理 purge 必须先完成证据归档/法务保留审批，不能
  靠级联删除；
- evidence blob 按 content + location 分别回收；仍被 finding 引用的 content 只
  tombstone，不物理删除。panel 副本清掉但 agent 仍有副本时，UI 显示
  `agent_only`，不能显示成“已归档”；
- agent 工作区删除前确认证据已上传或本地保留策略允许；
- `runner_control_outbox` 只 GC 已 ack 且超过 7 天的行；未 ack 的保留到重放或人工处理；
- 删除操作审计，支持按公司批量清理。
- 有 runner、授权或证据历史的公司不能硬删除；先归档公司，保留 runner、审计和
  证据链引用，避免外键约束把“删公司”变成不可解释的失败。

### 36.3 备份与恢复

- 面板：PostgreSQL + `keys/` + evidence manifest + 对象存储；
- worker agent：证书/私钥、CA、未上传证据、任务工作区（可选）；
- tunnel agent：证书/私钥、状态、连接审计；不备份任务工作区或 capture CA；
- 恢复后 agent 重连，panel 校验 epoch/serial，重新 `reconcile`；
- CA 私钥丢失视为灾难：已签发 agent 需要重新注册。

## 37. 兼容、离线与发布

### 37.1 兼容

- 功能开关 `SUNCROW_REMOTE_AGENTS=1`；
- 现有 `SUNCROW_RUNNER_URL` 单 runner 路径保持可用；
- 远端模式下健康检查从“全局单 runner”改为“按任务绑定 worker/tunnel”；
  `runner_id` 为空表示 panel 本地 worker；`egress_runner_id` 为空表示本机直连；
- tunnel 模式必须有 `egress_runner_id`；没有可用 tunnel 时任务拒绝启动，不直连；
- 新表迁移可回滚；旧任务 `runner_id` 为空时走本地 runner；
- 面板和 agent 协议主版本必须一致，次版本支持 N-1；
- 发布支持矩阵，禁止未测试组合。

### 37.2 离线/隔离网络

如果公司网络完全不能实时连总部：

- agent 本地队列保存任务和结果；
- 结果打包为签名 bundle（manifest + blob + 审计）；
- 通过人工介质导入 panel；
- 限制：不能实时控制、scope 变更延迟、证据时间窗需人工确认。

这是 P3 选项，不是默认路径。

tunnel 模式依赖实时 mTLS link 打开 `proxy` 流；完全隔离网络不能用“离线 tunnel”
替代，P1 直接标记不可调度。

### 37.3 发布

- 二进制：Linux/Windows 签名，校验和，SBOM；
- 镜像：digest 固定，签名，离线 tar；
- 回滚：保留上一版本；Windows 先停服务再替换；
- 升级前必须 drain。

## 38. 可观测性

### 38.1 指标

- link：up/down、RTT、心跳年龄、重连次数；
- 任务：running/queued、exec 延迟、失败率、取消率；
- 采集：capture 积压、上传延迟、blob 大小；
- tunnel：活跃 proxy 流、连接数、拒绝数、解析失败、RTT、重连、字节数；
- 资源：CPU/内存/磁盘、容器数、镜像占用；
- 安全：scope 拒绝、认证失败、证书到期、manifest 验签失败。

### 38.2 日志与追踪

- 结构化 JSON，带 `task_id` / `agent_id` / `exec_id`；
- tunnel 连接日志带 `task_id`、`egress_runner_id`、目标、结果、拒绝原因；
- agent 本地环形缓冲，重连后补传；
- secret 值脱敏；
- 审计日志追加写，独立于普通日志。

### 38.3 告警

- agent 离线 > 5 分钟；
- 证书 < 30 天；
- 磁盘 > 85%；
- capture 积压 > 阈值；
- manifest 验签失败/链断裂；
- 同一公司连续 scope 拒绝。
- tunnel 连续 `egress_target_denied` 或 `egress_upstream_failed`。

## 39. 测试矩阵

| 类型 | 内容 |
| --- | --- |
| 单元 | 路径校验、manifest 验签、调度器、控制消息、secret 解密 |
| 集成 | 两公司两 agent、panel/remote worker 经 tunnel、断线重连、重复 exec、scope 收窄、文件工具、域名/CIDR reachability、preflight |
| Windows tunnel | modern/legacy 双通道、单 exe、Service、ACL、named pipe、proxy 流、scope/DNS、无 Docker/WSL2 |
| Tunnel | HTTP CONNECT/SOCKS5、双绑定、worker `egress` 流、断线暂停、越界拒绝、连接审计、并发/TTL |
| 混沌 | agent 中途崩溃、网络分区、时钟偏差、磁盘满、证书过期 |
| 负载 | 50 agent / 500 任务 / GB 级证据 / link 吞吐 |
| 安全 | token 重放、恶意 agent、跨公司访问、路径穿越、UNC/ADS、域名解析到私网越界、manifest 篡改、capture CA 注入/canary |
| CI | Linux Docker e2e；windows-latest 跑 modern 单元/路径/服务测试；自建 2012 R2/2008 R2 VM 跑 legacy 冒烟；跨平台构建 |

## 40. 需求追踪矩阵

| 需求 | 设计 | 验收 |
| --- | --- | --- |
| 手动放置 agent | 8、18、34 | agent 注册/批准/上线 |
| 只出站 | 4、9、11 | 无入站端口 |
| 每 agent 独立身份 | 8 | 证书轮换/吊销 |
| 任务不串公司 | 6、10、32 | 两公司两 agent 测试 |
| 任务粘住 worker/tunnel | 10、33 | 断线暂停/重连恢复 |
| scope 执行点强制 | 12、29 | scope 收窄测试 |
| 证据按模式采集 | 13、31 | P1：tunnel 连接元数据；P2：worker/panel 正文与哈希校验 |
| 远端文件可用 | 30 | TaskFS 测试 |
| 远端工具可用 | 28 | fetch/browser/MCP 测试 |
| Linux/Windows 单文件 | 18、34、39 | Windows modern/legacy 均无 Docker tunnel 验收 |
| 网络覆盖 | 21、11 | 缺口/越界/已覆盖 |
| 授权与审计 | 12、35、36 | 过期拒绝/审计查询 |
| link 线格式与握手 | 41 | golden fixture、101/relay、重连 |
| agent 单文件与 CLI | 42 | enroll/service/doctor/ACL |
| API 字段与错误码 | 43 | 契约测试、幂等、错误码 |
| UI 状态与权限 | 44 | 卡片/Sheet/覆盖/preflight |
| 迁移与回滚 | 45 | 0041→0046、旧二进制兼容 |
| P1 依赖与工期 | 46 | 退出标准逐项验收 |
| 默认假设 | 47 | 业务确认记录 |
| 隧道选型 | 48 | 不引入 chisel/gost/Stowaway 的评审记录 |

## 41. 链路协议与线格式

本节是 link 的实现契约。目标不是发明一个新隧道，而是把“mTLS + yamux + HTTP”
固定下来，使现有 runner API、`sandbox.Client` 和错误语义可以原样复用。

### 41.1 传输模式

只允许两种传输，二者承载相同的 yamux 会话：

| 模式 | 用途 | 要求 |
| --- | --- | --- |
| `https-upgrade` | 默认；穿过公司防火墙、Nginx/Envoy 等 L7 代理 | 代理必须支持 HTTP/1.1 `101 Switching Protocols`，关闭响应缓冲，空闲超时大于 1 小时 |
| `tls-yamux` | DMZ relay 只做 L4 转发，或代理不支持 101 | relay 只做 TCP/SNI 透传，不终止 mTLS |

ALPN：`https-upgrade` 使用 `http/1.1`，`tls-yamux` 使用 `suncrow-link/1`；
两者都不启用 HTTP/2。

这里的“代理/relay”指 agent-link 路径上的反向代理或 TCP relay；agent 本地经
企业正向代理（SOCKS5 / HTTP CONNECT）出站是另一层能力，见 51 节。

禁止在 DMZ relay 终止 mTLS 后用自定义头“声明”agent 身份。relay 必须是 L4
透传；否则 panel 看到的不是 agent 证书，身份链就断了。

link 入口是独立监听（默认 `:8443`）或反向代理，不复用 `cmd/suncrow` 默认的
`127.0.0.1:8787` 管理端口；不要把管理端口暴露给公司网络。

P1 假定 panel 单实例：在线会话和 link_token 在进程内。多 panel 副本需要共享
会话路由或粘性连接，不在 P1 范围；不要在没有会话路由时水平扩容。

### 41.2 TLS 与证书

- 默认 TLS 1.3；仅兼容旧代理时显式降到 TLS 1.2，TLS 1.1 及以下禁止。
- 双向认证：agent 出示客户端证书，panel 出示服务端证书。
- 同一个 `:8443` 监听同时承载 `enroll` 和 `link` 时，TLS 层使用
  `VerifyClientCertIfGiven`，由 handler 区分：
  - `/v1/agent/link` 必须存在且校验通过的客户端证书，否则 401；
  - `/v1/agent/enroll` 只允许无客户端证书或 `pending` 证书，且仍需一次性 token；
  - 不要在 TLS 层对整端口强制 `RequireAndVerifyClientCert`，否则首次 enroll
    无法完成；也不要为了 enroll 关闭整个端口的校验。若反向代理无法保留客户端
    证书，必须另开独立 L4 入口，不能伪造头。
- agent 校验证书链，并固定 bootstrap 时记录的信任锚指纹
  `sha256:<hex>`；默认是内部 panel CA 证书，若 panel 使用公开证书则固定
  服务端 SPKI。不允许 `--insecure-skip-verify`。
- agent 证书：
  - 密钥：ECDSA P-256；
  - URI SAN：`urn:suncrow:agent:<uuid>`；
  - CN：agent 名称，仅用于展示；
  - 有效期 90 天；
  - 由 panel 的 runner CA 签发。
- panel 校验 URI SAN、serial、`runner_certificates` 状态和 `runners.status`；
  任一不匹配都拒绝，不依赖 CN。
- 证书轮换使用当前 mTLS 连接发起；旧证书保留 24 小时重叠窗口。

### 41.3 握手

`https-upgrade` 握手：

```http
GET /v1/agent/link HTTP/1.1
Host: suncrow.hq.example:8443
Connection: Upgrade
Upgrade: suncrow-link/1
X-Suncrow-Agent: 0f4f7d9e-...
X-Suncrow-Epoch: 7
X-Suncrow-Protocol: 1.0
```

panel 返回：

```http
HTTP/1.1 101 Switching Protocols
Connection: Upgrade
Upgrade: suncrow-link/1
X-Suncrow-Session: 5b2c...
X-Suncrow-Protocol: 1.0
X-Suncrow-Heartbeat: 5
X-Suncrow-Max-Streams: 64
```

101 之后立即进入 yamux，不再发送 HTTP 报文。`tls-yamux` 模式跳过 HTTP 报文，
TLS 握手后直接进入 yamux；它只适用于 panel 明确开启的 L4 入口。

`X-Suncrow-Agent/Epoch` 只用于日志和早期拒绝；身份以客户端证书和 Hello 为准，
代理删掉这两个头不影响协议正确性。

握手超时 10 秒。panel 在 101 之前完成证书和 runner 状态检查；epoch 在 Hello
之后检查。101 之前的任何失败都返回普通 HTTP 错误，不建立 yamux。

### 41.4 Hello / Welcome

agent 建立 yamux 后，先开一条 `control` 原始流，发送 Hello：

```json
{
  "type": "hello",
  "protocol": "1.0",
  "agent_id": "0f4f7d9e-...",
  "epoch": 7,
  "boot_id": "2d1a...",
  "version": "1.8.0",
  "build_channel": "modern",
  "go_version": "go1.25.x",
  "os_build": "10.0.20348",
  "execution_mode": "worker",
  "backend": "docker",
  "labels": {"network": "office", "region": "cn-east"},
  "capacity": 2,
  "capabilities": ["exec", "taskfs", "egress", "fetch"],
  "last_control_seq": 412,
  "started_at": "2026-12-06T10:00:00Z"
}
```

panel 返回 Welcome：

```json
{
  "type": "welcome",
  "protocol": "1.0",
  "session_id": "5b2c...",
  "link_token": "<256-bit-base64url>",
  "heartbeat_seconds": 5,
  "max_streams": 64,
  "max_frame_bytes": 1048576,
  "server_time": "2026-12-06T10:00:01Z"
}
```

规则：

- `agent_id` 必须与证书 URI SAN 一致，否则 `cert_identity_mismatch`。
- 每个会话只允许一条 `control` 流；重复打开按协议错误关闭，不并行处理控制消息。
- `epoch` 单调递增；新 epoch 接管旧会话，旧会话收到 `session_superseded` 后关闭。
- `epoch` 在 `<data-dir>/state/epoch` 持久化并 fsync；克隆数据目录会造成
  epoch 冲突，必须重新 enroll，不能靠复制身份“多开”。
- `last_control_seq` 让 panel 从 outbox 重放未确认控制消息。
- `build_channel` 只能是 `modern` 或 `legacy`，必须与 runner 记录和 enrollment
  token 一致，否则 `runner_channel_mismatch`；`os_build` 是 Windows 的
  `major.minor.build`（Linux 上报内核版本）。panel 记录二者，用于按通道分发
  升级、生成兼容性告警；它们不改变协议，也不允许因通道不同放宽 scope。
- `execution_mode` 必须与 enroll 时一致；worker 的 `backend` 为 `docker` 或
  `kubernetes`，tunnel 的 `backend` 为空。
- `capabilities` 是能力协商的唯一来源。worker 必须上报 `exec`；P1 远程 worker
  还必须上报 `egress`，否则不能接 tunnel 任务。tunnel 只能上报
  `proxy`/`connect`；上报 `exec/taskfs/egress/browser/mcp/pcap` 视为协议错误。
- `link_token` 只存在于本次会话内存中，用于 HTTP-over-stream 的
  `Authorization: Bearer`；重连后换新值；不写日志、不写审计、不落盘。

### 41.5 会话与流

yamux 参数：

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `MaxStreamWindowSize` | 1 MiB | 大文件/证据传输吞吐 |
| `KeepAliveInterval` | 30s | 链路级保活 |
| `ConnectionWriteTimeout` | 10s | 防止写阻塞拖死会话 |
| `AcceptBacklog` | 256 | 允许突发建流 |
| `EnableKeepAlive` | true | 与业务心跳分开 |

流的逻辑类型：

| 类型 | 发起方 | 内容 |
| --- | --- | --- |
| `http` | panel | 标准 HTTP/1.1：health、exec、prepare、fs、fetch、evidence |
| `control` | agent 建立，双向 | Hello/Welcome、控制消息、ack、心跳 |
| `log` | agent 或 panel | 执行输出尾部、采集状态 |
| `cdp` | panel | 浏览器 CDP 双向流，P2 |
| `egress` | worker | 远程 worker 把 task 的 HTTP CONNECT/明文 HTTP/SOCKS5 字节送到 panel EgressConnector，P1 |
| `proxy` | panel | tunnel 的受控 HTTP CONNECT/SOCKS5 TCP 流，P1 |
| `pivot` | panel | 已批准 SOCKS5/端口转发，P3 |

`http` 流不写自定义前导；agent 侧用 `bufio.Reader.Peek(4)` 判断：

- 前 4 字节为 `SCRL`：按 41.6 的原始流处理；
- 否则按 HTTP/1.1 交给 `http.ServeConn`。

实现时用 `bufferedConn` 包装 yamux 流，保证 `Peek` 过的字节仍能被
`http.ServeConn` 读到；不要先 `Read` 掉前 4 字节再直接把裸流交出去。

这样 panel 的 `sandbox.Client` 只需要替换 `DialContext`，请求和响应仍是标准
HTTP，现有路由、状态码、JSON 解析和测试都可以复用。

#### 41.5.1 proxy 流

`proxy` 是 P1 panel→tunnel 的唯一数据面，不是通用代理：

- 只能由 panel 的 EgressConnector 在已认证的 mTLS/yamux 会话中打开；
  tunnel agent 不接受本机或其他网络的代理连接。
- EgressConnector 有两个入口：panel 本地 worker 的 token 前门（默认
  `0.0.0.0:8790`，只加入内部 runner Docker 网络，不发布宿主端口），以及远程
  worker 的 `egress` 流（41.5.2）。前者每个连接都校验 reservation token；后者
  只能由已认证的 worker 会话打开，不能从公司网络直接拨入。
- tunnel 任务的 task 只拿到本任务 egress 桥的 `HTTP_PROXY`/`HTTPS_PROXY`/SOCKS5
  地址；桥再经 `egress` 流到 panel connector。task 网络策略必须阻断直连目标，
  否则工具可以绕过 connector 和 scope。
- 任务侧的 `HTTP_PROXY` 会收到明文的 HTTP 代理请求（absolute-form），
  `HTTPS_PROXY` 主要产生 `CONNECT`。panel EgressConnector 两种都要接受：明文
  HTTP 在 panel 解析并记录，剥离 `Proxy-*` 头、改写为 origin-form，再转换成到
  tunnel 的 `http-connect` 流；不要求 tunnel 实现一个新的明文代理协议，也不把
  task 的 `Proxy-Authorization` 透传。
- 明文 HTTP 代理连接在首个 absolute-form 请求时绑定目标 `host:port`；同一连接
  后续请求必须保持同一 origin，切换目标一律关闭并记拒绝。解析必须按 HTTP/1.1
  请求行处理，拒绝 absolute-form 缺失、`Content-Length`/`Transfer-Encoding`
  冲突和未知 `Upgrade`。P1 只允许 `Upgrade: websocket`（`Connection: Upgrade`），
  101 后转为原始双向字节流，仍受 TTL/并发/scope 约束，不做帧解析或正文采集；
  其他 Upgrade 拒绝。只转发剥离 hop-by-hop 和 `Proxy-*` 后的请求，WebSocket
  握手保留 `Upgrade`/`Connection`。`Host` 必须与 absolute-form authority
  一致（大小写和默认端口归一化后），否则 400 拒绝，避免请求走私和跨目标复用。
- 明文 HTTP 的请求/响应正文必须流式转发，P1 不缓存、不落盘；只有 P2 capture
  才按证据策略落盘。WebSocket 101 之后同理，按原始字节双向转发。请求行和
  请求头上限与 41.6 一致（URL 4 KiB、headers 16 KiB），超限直接拒绝。
- 打开前必须先通过 `egress_prepare` 为该 `task_id` 建立策略和容量 reservation；
  没有 reservation 的 proxy 流一律拒绝。
- 流前导使用 `SCRL`，`kind=6`，JSON 至少包含：

```json
{
  "v": 1,
  "task_id": "42",
  "egress_token": "<reservation-scoped-base64url>",
  "scope_revision": 17,
  "scheme": "http-connect",
  "deadline": "2026-12-06T10:05:00Z",
  "request_id": "req-..."
}
```

- `scheme` 只能为 `http-connect` 或 `socks5`。前导之后：
  - `http-connect`：标准 HTTP/1.1 `CONNECT host:port` 请求和响应；
  - `socks5`：标准 SOCKS5 greeting/CONNECT；只支持 `CONNECT`，拒绝 `BIND`/
    `UDP ASSOCIATE`，不做用户名密码认证（认证由 `egress_token` 完成）。
- `egress_token` 由 `egress_prepare` 返回，绑定
  `task_id + reservation_id + scope_revision`，在 reservation 有效期内可用；
  它不是一次性 token。每个 proxy 流必须带全局唯一 `request_id`，tunnel 在
  token 有效期内缓存最近 `request_id`，重复即拒绝并记审计。
- `egress_prepare` 收到高于本地已应用值的 `scope_revision` 时，必须在同一
  reservation 事务内安装该 revision 和新 scope；低于本地值才返回
  `egress_policy_stale`。后到的同 revision `scope_update` 是幂等的，不能因为
  控制消息到达顺序不同而拒绝一个已经合法的 prepare。
- 反过来，如果本地已经应用了更高 revision，后到的 `scope_update` 只能回
  ack，不能把 scope 回滚到旧值；低于已应用值标 `stale`，等于已应用值按幂等
  处理。
- tunnel 先校验 `task_id` 已绑定本 runner、`egress_token` 与 reservation 匹配且
  未过期、
  `scope_revision` 等于 reservation 和本地已应用 revision、`deadline` 未到，
  再从请求中解析目标。三者不一致时返回 `egress_policy_stale`，不允许用旧
  revision 的 token 打开新流。目标必须是域名或 IP + TCP 端口。
- DNS 解析固定到本次连接；域名解析到私网地址时必须落在冻结 CIDR 内，解析到
  公网地址时才只受域名白名单和禁止地址约束。拒绝 metadata、loopback、
  link-local、multicast、unspecified 和未授权 CIDR；不允许用“域名在 scope 里”
  把私网地址带出授权网段。
- 每次连接写一条连接审计；拒绝时同时记录 `task_id`、目标、原因和 policy
  revision，不记录应用层正文。
- 默认连接 TTL 300 秒、单流空闲 60 秒、每任务最大并发 16、每 tunnel 最大并发
  由 `capacity`（并发 proxy 流）限制；超限返回 429 或 SOCKS5 通用失败。
- tunnel 不缓存请求正文，不做透明 MITM；HTTP(S) 正文采集在 panel 侧完成。

#### 41.5.2 worker `egress` 流

这是远程 worker 绑定 tunnel 时的唯一上行路径，不是第二个通用代理：

- 只能由 worker agent 在已认证的 mTLS/yamux 会话中打开；task 容器不能直接
  打开 yamux 流，也不能直接访问 panel。
- panel 的 session accept loop 按 `SCRL` 前导分流：`kind=7` 交给
  EgressConnector，不能交给 `http.ServeConn`；其他 worker 发起的未知流关闭并
  记协议错误。
- 流前导使用 `SCRL`，`kind=7`，JSON 至少包含：

```json
{
  "v": 1,
  "task_id": "42",
  "scope_revision": 17,
  "request_id": "req-...",
  "bridge_id": "task-42-egress"
}
```

- panel 在接收流时校验：worker 证书对应 `runner_id`、`task_id` 已绑定该
  worker、`egress_runner_id` 指向同公司 tunnel、reservation 存在、revision
  匹配。任一不匹配返回 `egress_binding_mismatch`，不建立到 tunnel 的 `proxy`。
- 前导之后 panel 只接受三类字节流：首个字节为 `0x05` 时按 SOCKS5 解析；否则
  必须是 HTTP/1.1 `CONNECT`，或任意 HTTP 方法的 absolute-form HTTP 代理请求
  （例如 `GET http://...`）；其他协议关闭流并返回 `egress_protocol_invalid`。
  不能靠“看起来像 HTTP”去猜测目标。
- 前导之后是 task 发出的原始 HTTP CONNECT/HTTP 代理或 SOCKS5 字节；worker 桥
  不响应 CONNECT、不终止 TLS、不解析正文。panel EgressConnector 是实际代理
  服务端：解析目标、做 capture（P2）、再打开 `proxy` 流到 tunnel。
- worker 桥可以在转发前做一次 scope 预检，但最终判定在 panel connector 和
  tunnel；三层共用 `netpolicy`，不能各写一套。
- 一个 `egress` 流对应一个 task 连接；连接结束、task 结束或 tunnel 断线时关闭。
  `reconcile` 要能列出 worker 侧仍存活的 `bridge_id`，panel 对无法对应的桥
  发送 `egress_release` 并关闭。

### 41.6 HTTP over stream

panel 侧每个 runner 一个 `sandbox.Client`：

```text
baseURL = http://<runner_uuid>.agent.invalid
transport.DialContext -> session.OpenStream()
transport.DisableKeepAlives = true
```

- 一个 HTTP 请求占一条 yamux 流，响应结束即关闭；不做跨请求 keep-alive。
- panel 必须等 Welcome 后再发 HTTP；Welcome 之前的流一律拒绝。
- `Host` 固定为 `<runner_uuid>.agent.invalid`，agent 不解析该域名。
- 只使用 HTTP/1.1；link 入口关闭 HTTP/2，避免 `101` 与 h2 的歧义。
- 请求头上限 16 KiB，URL 上限 4 KiB。
- JSON 请求体上限 8 MiB；文件/证据走流式 body，不受此限制。
- 每个请求带 `X-Suncrow-Request-ID`，用于 panel、agent 日志关联。
- `Authorization: Bearer <link_token>` 由 panel 注入；agent 用常量时间比较。
- agent 返回 `429` 时带 `Retry-After`，panel 不立即重试。

agent 侧的 HTTP 路由：

```text
GET    /v1/health
POST   /v1/tasks/{id}/prepare
POST   /v1/tasks/{id}/release
POST   /v1/tasks/{id}/exec
POST   /v1/tasks/{id}/kill
DELETE /v1/tasks/{id}
GET    /v1/sandbox
POST   /v1/sandbox/prune
GET    /v1/tasks/{id}/sandbox
POST   /v1/tasks/{id}/sandbox/recreate
GET    /v1/tasks/{id}/fs/stat
GET    /v1/tasks/{id}/fs/list
GET    /v1/tasks/{id}/fs/walk
GET    /v1/tasks/{id}/fs/read
PUT    /v1/tasks/{id}/fs/write
POST   /v1/tasks/{id}/fs/mkdir
POST   /v1/tasks/{id}/fs/rename
DELETE /v1/tasks/{id}/fs
POST   /v1/tasks/{id}/fetch
GET    /v1/tasks/{id}/evidence/manifests
GET    /v1/tasks/{id}/evidence/blobs/{sha256}
```

`POST /v1/tasks/{id}/kill` 和 `DELETE /v1/tasks/{id}` 保留给本机/旧客户端兼容；
panel 对远程任务只发送 `kill_task` / `delete_task` 控制消息，不能两条路径同时
写，二者在 agent 内调用同一个幂等清理函数。

### 41.7 原始流前导与帧

原始流（control/log/cdp/pivot/proxy/egress）先发送前导：

```text
magic[4]   = "SCRL"
version    = u8 (1)
kind       = u8 (1=control, 2=log, 3=cdp, 4=pcap, 5=pivot, 6=proxy, 7=egress)
flags      = u16
json_len   = u32
json       = UTF-8 JSON，最大 64 KiB
```

之后是帧；Hello 是 control 流前导后的第一帧 `DATA`（JSON）。所有整数使用大端：

```text
length     = u32  // payload 长度，最大 1 MiB
type       = u8   // 1=DATA, 2=ACK, 3=ERROR, 4=PING, 5=PONG, 6=CLOSE
flags      = u8
reserved   = u16
payload    = length bytes
```

- `DATA`：上层协议字节；control 流里是 JSON 控制消息。
- `ACK`：确认收到某个控制 `seq` 或流级消息。
- `ERROR`：JSON `{code,message,retryable,details}`。
- `PING/PONG`：原始流级保活，不替代业务心跳。
- `CLOSE`：优雅关闭；随后关闭 yamux 流。
- TLS 已提供完整性，不额外做 CRC；但文件/证据仍用 SHA-256 内容寻址。

#### 41.7.1 已落地的 reachability proxy 前导

P1 只开放 `purpose=reachability_probe`，不允许任务凭据搭车：

```json
{
  "v": 1,
  "purpose": "reachability_probe",
  "company_id": 101,
  "scheme": "http-connect",
  "host": "10.10.1.5",
  "port": 443,
  "scope_domains": [],
  "scope_cidrs": ["10.10.0.0/16"],
  "deadline": "2026-12-06T10:02:10Z",
  "request_id": "req-..."
}
```

- `task_id`、`egress_token` 必须为空；agent 的 `DecodeProxyRequest` 直接拒绝，
  防止探活流被复用成无 reservation 的通用代理。
- 只有 `execution_mode=tunnel` 的 agent 接受 `proxy` 流；`company_id` 必须与
  enrollment 写入 `agent.json` 的公司一致，Hello 也会校验公司绑定。
- `scope_domains` / `scope_cidrs` 至少有一个；`deadline` 必须在 30 秒内。
- 前导之后只接受一条 HTTP/1.1 `CONNECT` 或一条 SOCKS5 `CONNECT`，正文目标
  必须与前导的 `host:port` 完全一致；不支持 BIND、UDP ASSOCIATE、明文 HTTP
  代理或 keep-alive 多请求。
- agent 用 `sandbox.EgressPolicy` 重新校验 scope、解析并固定 IP，再直连目标；
  不监听端口，不把流转给任意第三方。
- 成功响应带 `X-Suncrow-Resolved-IP`（HTTP CONNECT）或真实 `BND.ADDR`
  （SOCKS5），panel 用它写入 `runner_reachability` 的 `resolved_ips`。
- 探活是 handshake-only：成功响应写出后 agent 立即关闭上游，不等待目标
  关闭连接，也不让空闲 TCP 会话占住并发槽位。
- panel 无论成功失败都写 `audit_events`（`proxy.connect` / `proxy.deny`），
  `after` 记录 `requested_by`、`resolved_ip`、协议和 purpose；不记录正文、
  请求头或凭据。

### 41.8 控制消息

`control` 流上的每条消息：

```json
{
  "v": 1,
  "seq": 413,
  "id": "9f2a...",
  "type": "scope_update",
  "sent_at": "2026-12-06T10:02:00Z",
  "body": {}
}
```

agent 回 ack：

```json
{
  "v": 1,
  "seq": 413,
  "id": "9f2a...",
  "type": "ack",
  "status": "applied",
  "applied_seq": 413,
  "error": null
}
```

投递语义：

- `seq` 从 1 开始，0 表示“尚未收到任何控制消息”。
- **at-least-once**，按 `seq` 严格递增处理。
- panel 在数据库事务内 `SELECT ... FOR UPDATE` 锁 `runners` 行，递增
  `runners.control_seq`，再写 `runner_control_outbox`；并发请求不会拿到同一个 seq。
- agent 记录 `last_control_seq`；重连 Hello 带上它，panel 重放未 ack 的消息。
- agent 收到跳号时返回 `control_out_of_order`，不执行后续消息；panel 重放缺口。
- 同一 `id` 重复投递按幂等处理，返回 `duplicate` 并 ack。
- outbox 保留 7 天；agent 的 `last_control_seq` 早于保留窗口时，panel 先发
  `state_snapshot`，再恢复正常增量。

控制类型：

| `type` | body | 说明 |
| --- | --- | --- |
| `scope_update` | `task_id, scope_domains, scope_cidrs, revision` | 立即更新 worker/tunnel policy；扫活跃流并关闭越界连接后再 ack |
| `egress_release` | `task_id, reason` | 任务结束、取消或暂停时释放 tunnel 出口 |
| `drain` | `reason` | 停止接新任务，已有任务继续 |
| `revoke` | `reason` | 立即关闭链路并拒绝重连 |
| `kill_task` | `task_id, reason` | 终止进程树/容器 |
| `delete_task` | `task_id, purge_workspace` | 清理容器、工作区、临时文件 |
| `rotate_cert` | `not_after` | 触发证书轮换 |
| `reachability_probe` | `targets[{kind,value,port}], timeout_ms` | 重新探活并上报；CIDR 的 port=0，域名必须给 TCP 端口 |
| `revoke_secrets` | `lease_ids` | 清除内存中的 secret |
| `evidence_ack` | `task_id, sequence, manifest_hash` | panel 已验签入库，agent 可 GC |
| `reconcile` | `task_ids, exec_ids, reservations, egress_reservations, bridge_ids` | 断线后对齐容器、exec、egress reservation 和 worker 桥 |
| `state_snapshot` | `snapshot_id, chunk_index, chunk_total, worker_reset, tunnel_reservations` | outbox 过期后的全量对齐 |

`scope_update.revision` 每个任务单调递增。`ExecRequest` 带 `scope_revision`；
worker 拒绝低于已应用 revision 的 exec；tunnel 拒绝低于已应用 revision 的
`egress_token`，防止旧请求把 scope 改回去。

收到 revision 小于等于本地已应用值的 `scope_update` 时，只校验并回 ack，
不重新应用、不回滚：等于已应用值按幂等处理，小于则标 `stale`。只有更高
revision 才能替换本地 scope。

`scope_update` 的 ack：

```json
{
  "type": "ack",
  "seq": 413,
  "status": "applied",
  "applied_seq": 413,
  "closed_streams": 3,
  "error": null
}
```

`status=applied` 表示新 revision 已生效且活跃流扫描完成；`status=applying`
表示扫描超过 2 秒上限，panel 必须继续等待后续 ack，不能把 revision 标成已生效。
新连接从收到消息的第一刻起就按新 revision 拒绝，不等待扫描结束。

`status` 还可以是 `duplicate`（同一 revision 已应用）和 `stale`（低于已应用
revision）；两种都只回 ack，不改变本地 scope，也不触发重新扫描。

`state_snapshot` 每片上限 48 KiB，按 `snapshot_id + chunk_index/chunk_total`
分片。中间片 ack `applying` 且不推进 `last_control_seq`；agent 收齐后才原子
替换状态并推进到最后一片的 seq，避免半截状态。tunnel 快照恢复活跃
reservation；worker 的明文 token 不落盘，因此快照只清空 grant/bridge，
暂停任务必须重新 preflight。

### 41.9 心跳、超时与重连

| 项 | 值 | 行为 |
| --- | --- | --- |
| 业务心跳 | 5s | 带版本、容量、负载、磁盘、采集积压 |
| 失联判定 | 连续 2 次 | 标记 `offline`（约 10s） |
| 暂停宽限 | 5s | 之后暂停任务，不迁移（总计约 15s） |
| yamux keepalive | 30s | 只判断 TCP 会话 |
| 握手 | 10s | 超时关闭 |
| enroll | 15s | 超时重试，token 不重复使用 |
| HTTP 空闲 | 60s | 单请求超时由任务决定 |
| 重连退避 | 1s–60s | 指数退避 + 20% jitter |
| 时钟偏差 | 5 分钟 | 超过拒绝证书操作 |

心跳 body 至少包含：

```json
{
  "execution_mode": "tunnel",
  "running_tasks": 1,
  "capacity": 2,
  "active_proxy_streams": 1,
  "proxy_rejected_total": 1,
  "cpu_millis": 30,
  "memory_bytes": 52428800,
  "disk_free_bytes": 1073741824,
  "capture_backlog": 0,
  "clock_skew_ms": 42,
  "version": "1.8.0",
  "capabilities": ["proxy", "connect"]
}
```

重连顺序：

1. TLS + 101；
2. Hello（含 `epoch`、`last_control_seq`）；
3. panel 校验证书/状态/epoch；
4. Welcome；
5. 重放控制消息；
6. `reconcile`：worker 对齐容器、reservation、exec 缓存和 `bridge_id`；tunnel
   对齐 control stream 上已应用的 `egress_prepare` reservation 和活跃 proxy
   流；缺失的 reservation 由 panel 重新下发 `egress_prepare`，不复用过期 token；
7. 恢复暂停任务；tunnel 重连后必须先重新应用 scope/revision，再允许新 proxy 流。

### 41.10 限额与背压

- 每会话最大流数默认 64；每任务最大并发流 16；tunnel 每任务最大 proxy 流 16。
- 每 agent 最大并发 exec 由 `capacity` 和 `runner_quotas` 共同决定。
- tunnel 的最大并发 proxy 流由 `capacity`/`runner_quotas.max_proxy_streams`
  决定；单任务预留由 `max_streams_per_task` 限制。超过时返回 `egress_capacity`
  （HTTP 429），不排队到无界内存。
- agent 磁盘水位低于 10% 时拒绝 `prepare`，返回 `runner_disk_low`。
- panel 在 `prepare` 阶段做 admission，不在 exec 阶段才发现容量不足。
- 大文件按 1 MiB 分块；HTTP body 流式传输，不整包进内存。
- 超过上限直接拒绝，不静默截断；截断只允许出现在明确的日志字段并带
  `truncated=true`。

### 41.11 版本协商

- `protocol` 使用 `major.minor`；panel 和 agent 主版本必须一致。
- 次版本支持 N-1：panel 可以接受低一个次版本的 agent，但能力以 agent 上报为准。
- 主版本不匹配：HTTP `426 Upgrade Required`，body 带
  `{code:"protocol_major_mismatch", min_supported, max_supported}`。
- 未知的 `capabilities` 条目忽略；任务要求的未知能力在 `prepare` 阶段拒绝。
- 所有帧、Hello、Welcome、控制消息都有 golden fixture；协议改动必须更新
  fixture 和 39 节测试矩阵。

### 41.12 最小握手时序

```text
Agent                         Panel
  |---- TLS 1.3 mTLS ----------->|
  |---- GET /v1/agent/link ------>|
  |<--- 101 + session headers ----|
  |==== yamux session ============|
  |---- control stream ---------->|
  |---- Hello ------------------->|
  |<--- Welcome + link_token -----|
  |<--- HTTP /v1/health ----------|
  |---- 200 OK ------------------>|
  |<--- control scope_update -----|
  |---- ack --------------------->|
  |<--- control egress_prepare --|
  |---- ack --------------------->|
  |<=== proxy stream (SCRL/HTTP CONNECT or SOCKS5) ===>|
```

## 42. Agent 单文件交付契约

### 42.1 产物边界

agent 是**单个可执行文件**。`tunnel` 模式确实只有一个 exe；`worker` 模式还需要
外部 Docker/Kubernetes 和镜像，但二进制本身仍是单文件：

| 内容 | 是否在二进制内 | 说明 |
| --- | --- | --- |
| link、TLS、yamux、控制循环 | 是 | Go 静态链接 |
| tunnel proxy、scope/DNS/审计 | 是 | `tunnel` 的完整数据面 |
| TaskFS、fetch、本地 API | 是 | 仅 `worker` 实际启用 |
| Docker/Kubernetes 客户端 | 是 | 仅 `worker` 通过 socket/API 调用 |
| worker / egress / capture 镜像 | 否 | 仅 `worker`，外部镜像按 digest 固定 |
| 浏览器、MCP server | 否 | 外部镜像或宿主机进程，P2 |
| CA 证书、agent 证书、私钥 | 否 | 首次 enroll 生成，存数据目录 |

构建参数：

```text
CGO_ENABLED=0
GOOS=linux   GOARCH=amd64|arm64  -> suncrow-runner
GOOS=windows GOARCH=amd64 (modern) -> suncrow-runner.exe
GOOS=windows GOARCH=amd64 (legacy, Go 1.20) -> suncrow-runner-legacy.exe
```

不依赖 Go/Python/Node/.NET 运行时，不需要 DLL、脚本或用户编辑的配置文件。
`tunnel` 没有任何外部运行时依赖；`worker` 才依赖 Docker（或 Kubernetes）和
worker/egress 镜像。

发布时 worker/egress 镜像必须写 digest（`image@sha256:...`）；`latest` 或可变 tag
只允许开发环境，否则 agent 升级后行为和证据不可复现。

P1 的 `worker` 以**主机服务/进程**运行，直接访问主机 Docker socket；`tunnel`
以 Windows Service/进程运行，不访问 Docker。现有 `docker-compose.yml` 里的
`suncrow-runner` 容器继续服务 panel 本地 worker。三者可以共用代码，但不要把
Windows tunnel 塞进需要共享 `./data/tasks` 的 compose 容器里。

### 42.2 数据目录

`--data-dir` 是**该 agent 自己的根目录**。同机多 agent 必须使用不同目录；
不要靠同一个目录里的子目录区分，否则 ACL、锁和清理会互相影响。

Linux 默认：`/var/lib/suncrow/agent`
Windows 默认：`%ProgramData%\Suncrow\agent`

`worker` 数据目录：

```text
<data-dir>/
├── agent.json
├── identity/{agent.crt,agent.key,secret.key,panel-ca.pem}
├── epoch
├── control.seq
├── state/{reservations.json,local.token}
├── tasks/<task_id>/{main,i<run_id>/,uploads/,evidence/,tmp/}
├── evidence/{manifests/,blobs/<sha256[:2]>/<sha256>}
├── spool/exec/
├── logs/
├── browser/                    # P2
└── mcp/                        # P2
```

`tunnel` 数据目录：

```text
<data-dir>/
├── agent.json
├── identity/{agent.crt,agent.key,secret.key,panel-ca.pem}
├── epoch
├── control.seq
├── state/{egress_reservations.json,local.token}
├── audit/proxy-connections.jsonl
└── logs/
```

`tunnel` 不创建 `tasks/`、`evidence/`、`spool/exec/`、`browser/` 或 `mcp/`。

`agent.json` 只存非敏感状态，示例：

```json
{
  "schema": 1,
  "agent_id": "0f4f7d9e-...",
  "panel_url": "https://suncrow.hq.example:8443",
  "ca_fingerprint": "sha256:...",
  "transport": "https-upgrade",
  "build_channel": "legacy",
  "os_build": "6.1.7601",
  "execution_mode": "tunnel",
  "runtime": {
    "backend": "",
    "proxy": {"max_streams": 16, "idle_timeout_seconds": 60, "ttl_seconds": 300}
  },
  "labels": {"network": "office"},
  "capacity": 2,
  "epoch": 7,
  "enrolled_at": "2026-12-06T10:00:00Z",
  "cert_not_after": "2027-03-06T10:00:00Z"
}
```

enrollment token 不写入 `agent.json`，不写入服务参数，不写入日志。私钥永远
不离开主机；panel 只保存证书、serial 和 fingerprint。

### 42.3 子命令

```text
suncrow-runner enroll    # 一次性注册，写证书和 agent.json
suncrow-runner run       # 前台运行 link（默认）
suncrow-runner service   # install|uninstall|start|stop|status
suncrow-runner status    # 本机状态，--json 供支持使用
suncrow-runner doctor    # 按 execution_mode 自检
suncrow-runner version
```

兼容性：不带子命令时等价于 `run`，保持现有 `cmd/suncrow-runner` 的启动方式。
`run` 在 `agent.json` 不存在时失败，不自动 enroll，避免误把未注册节点接入。

`version --json` 至少输出：

```json
{
  "version": "1.8.0",
  "build_channel": "legacy",
  "go_version": "go1.20.x",
  "os": "windows",
  "arch": "amd64",
  "os_build": "6.3.9600",
  "execution_mode": "tunnel"
}
```

支持人员用它判断该主机应走哪个升级通道；`doctor` 在 `legacy` 通道上额外提示
系统 EOL 风险，但不会因为 EOL 拒绝启动已授权的 tunnel。

`doctor` 的检查项按模式区分，不能对 tunnel 检查 Docker：

```text
suncrow-runner doctor --mode worker  --check panel,egress,docker,clock,disk
suncrow-runner doctor --mode worker  --check route --to 10.20.0.0/16
suncrow-runner doctor --mode worker  --check dns --to www.example.com --port 443
suncrow-runner doctor --mode tunnel  --check panel,egress,clock,route,proxy,os
suncrow-runner doctor --mode tunnel  --check route --to 10.20.0.0/16
suncrow-runner doctor --mode tunnel  --check dns --to www.example.com --port 443
```

`route`/`dns` 检查只验证到目标网段或域名的连通性，并把结果写入
`runner_reachability`（CIDR，或具体 hostname + 探测端口），不改变授权；没有
`company_authorization` 的任务仍然不能启动。`doctor` 退出码非 0 时，UI 的
preflight 必须显示对应阻断原因，不能只显示“agent 在线”。

### 42.4 参数与环境变量

优先级：命令行 > 环境变量 > `agent.json` > 默认值。

下表是目标态参数。当前已实现：`--panel`、`--token`、`--token-file`、
`--ca-fingerprint`、`--data-dir`、`--execution-mode`、`--build-channel`、
`--server-name`、`--labels`、`--capacity`、`--backend`、`--egress-listen`、
`--egress-advertise`、`--run`、`--proxy`、`--persist-proxy`；其余参数随对应
数据面切片落地。当前 CLI 不支持用 `--name` 改节点名，名称在面板创建节点时
确定；也不支持 `--insecure` 或关闭证书校验。`--proxy` / `--persist-proxy`
的语义与持久化规则见 51 节，modern 与 legacy 通道均已支持。

| 参数 | 环境变量 | 用于 | 说明 |
| --- | --- | --- | --- |
| `--panel` | `SUNCROW_PANEL_URL` | enroll | 例如 `https://panel:8443` |
| `--ca-fingerprint` | `SUNCROW_PANEL_CA_FINGERPRINT` | enroll | `sha256:<hex>`，必填 |
| `--token` | `SUNCROW_ENROLL_TOKEN` | enroll | 一次性 token；不落盘 |
| `--token-file` | `SUNCROW_ENROLL_TOKEN_FILE` | enroll | 推荐，避免 shell history |
| `--token-file -` | — | enroll | 从 stdin 读，适合自动化 |
| `--data-dir` | `SUNCROW_AGENT_DATA_DIR` | 全部 | agent 根目录 |
| `--name` | `SUNCROW_AGENT_NAME` | enroll | 展示名，3–64 字符 |
| `--labels` | `SUNCROW_AGENT_LABELS` | enroll | 逗号分隔的 `k=v`；节点记录非空时必须一致 |
| `--capacity` | `SUNCROW_AGENT_CAPACITY` | enroll | 1–64，默认 1；worker 是任务数，tunnel 是并发 proxy 流数 |
| `--execution-mode` | `SUNCROW_EXECUTION_MODE` | enroll | `worker` / `tunnel`，创建后不可改；`legacy` 通道只接受 `tunnel` |
| `--transport` | `SUNCROW_LINK_TRANSPORT` | run | `https-upgrade`/`tls-yamux` |
| `--proxy` | `SUNCROW_CONNECT_PROXY` | enroll / link / run / install-service | `socks5://`、`socks5h://`、`http://`、`https://` 或 `direct`；只作用于回连控制链路，不读通用 `HTTPS_PROXY`/`ALL_PROXY`，见 51 节 |
| `--persist-proxy` | — | enroll / link / run / install-service | 可选；把生效代理写入 `agent.json.connect_proxy`，`--proxy direct` 时清除；不传则不落盘，见 51 节 |
| `--backend` | `SUNCROW_RUNNER_BACKEND` | worker run | `docker`（P1）/ `kubernetes`（不验收） |
| `--docker-endpoint` | `DOCKER_HOST` / `SUNCROW_DOCKER_SOCK` | worker run | 只接受 `unix://`；不接受 `npipe://`/`tcp://` |
| `--worker-image` | `SUNCROW_WORKER_IMAGE` | worker run | 默认固定 digest，不以 `latest` 部署 |
| `--egress-image` | `SUNCROW_EGRESS_PROXY_IMAGE` | worker run | 默认固定 digest |
| `--workspace-root` | `SUNCROW_WORKSPACE_ROOT` | worker run | 默认 `<data-dir>/tasks`；K8s PVC 挂载点 |
| `--audit-root` | `SUNCROW_AUDIT_ROOT` | run | 默认 `<data-dir>/audit` |
| `--task-dns` | `SUNCROW_TASK_DNS` | worker run | worker DNS，逗号分隔；不是安全边界 |
| `--egress-listen` | `SUNCROW_EGRESS_BRIDGE_ADDR` | worker run | per-task egress bridge 监听地址，例如 `0.0.0.0:0`；空值禁用远程 tunnel 出口 |
| `--egress-advertise` | `SUNCROW_EGRESS_BRIDGE_ADVERTISE` | worker run | 任务容器访问 bridge 的 host（不带端口），例如 `host.docker.internal` |
| `--http-addr` | `SUNCROW_AGENT_HTTP_ADDR` | run | 目标态；P1 的 worker runner API 只走 link `kind=8`，不额外开 TCP 监听 |
| `--log-level` | `SUNCROW_LOG_LEVEL` | run | `debug` / `info` / `warn` / `error` |
| `--log-format` | `SUNCROW_LOG_FORMAT` | run | `json` / `text` |
| `--service-name` | `SUNCROW_SERVICE_NAME` | service | 目标态；当前固定服务名 `SuncrowAgent` |
| `--mode` | — | doctor | `worker` / `tunnel`；默认读 `agent.json` |
| `--check` | — | doctor | `panel,egress,docker,clock,disk,route,dns,proxy,os` |
| `--to` | — | doctor | `route` 的 CIDR/IP 或 `dns` 的具体域名 |
| `--port` | — | doctor | `dns` 探活的 TCP 端口，默认 443 |

不支持 `--insecure` / `--skip-verify`。需要内网自签 CA 时，用
`--ca-fingerprint` 固定，而不是关闭校验。

`enroll` 缺少 `--ca-fingerprint` 直接失败；`run` 从 `agent.json` 读取，缺失也
失败。没有“先连上再补信任”的路径。

### 42.5 enroll 流程

```bash
sudo ./suncrow-runner enroll \
  --panel https://suncrow.hq.example:8443 \
  --ca-fingerprint sha256:... \
  --token "<one-time-token>" \
  --data-dir /var/lib/suncrow/agent \
  --execution-mode worker \
  --labels network=office \
  --capacity 2
```

步骤：

1. 生成本地 ECDSA P-256 密钥和 CSR，另生成 X25519 secret 密钥对；两个私钥都
   不离开主机。
2. 通过 TLS 调用 `POST /v1/agent/enroll`，提交 token、CSR、secret 公钥、版本、
   `build_channel`、`platform`、`execution_mode`、labels、capacity。
3. panel 校验 token 哈希、TTL、单次使用、绑定的 `runner_id` 和
   `execution_mode` 是否一致；`build_channel=legacy` 只允许 `tunnel` 和
   `platform=windows/amd64`。模式不一致返回 409 `runner_mode_mismatch`，通道或
   平台不一致返回 409 `runner_channel_mismatch`。
4. panel 签发证书，写入 `runner_certificates`，标记 token 已用；runner 仍为
   `pending`，不能建立 link。
5. agent 写入 `agent.crt`、`agent.key`、`panel-ca.pem`、`agent.json`，退出码 0，
   提示“等待操作员批准”。
6. 操作员批准后，agent 的 `run` 循环从 403 变为 101，状态进入 `online`。

若配置了回连代理，第 2 步的 HTTPS 请求与后续 link 都经同一代理发出（51 节），
证书、token 和其余校验不变。

token 已用、过期或不匹配时，enroll 失败且不覆盖已有身份。已存在 `agent.json`
时 enroll 默认拒绝；轮换用 `POST /v1/agent/renew`，不要重新 enroll。

### 42.6 服务安装

先完成 `enroll` 并确认 `agent.json` 存在，再安装服务；服务启动只读状态，不接受
token 参数。worker 的 `service install` 可以接收
`--backend/--docker-endpoint/--worker-image` 等运行参数，并写入
`agent.json.runtime`；tunnel 不接受这些参数。服务命令行只保留
`run --data-dir ...`，避免 Windows 服务命令行过长和敏感参数泄漏。

服务运行只读 `agent.json` 和自身命令行，不依赖操作员 shell 的环境变量。
回连代理不写入 unit 或服务参数：需要服务经代理回连时，在 enroll 或
`install-service` 时显式传 `--proxy <url> --persist-proxy` 写入
`agent.json.connect_proxy`，服务启动和重启后自动读取；未持久化则按直连运行。
`install-service` 只传 `--proxy` 不带 `--persist-proxy` 时直接报错，避免误以为
服务重启后仍走代理（见 51.4）。

Linux：

```bash
sudo ./suncrow-runner service install \
  --data-dir /var/lib/suncrow/agent
sudo systemctl status suncrow-runner
```

生成的 unit 关键项：

```ini
[Service]
ExecStart=/usr/local/bin/suncrow-runner run --data-dir /var/lib/suncrow/agent
Restart=always
RestartSec=5
KillSignal=SIGTERM
TimeoutStopSec=45
NoNewPrivileges=true
```

Windows：

```powershell
.\suncrow-runner.exe service install --data-dir "C:\ProgramData\Suncrow\agent"
.\suncrow-runner.exe service start
```

Windows Service 关键点：

- 服务名默认 `SuncrowRunner`，显示名 `Suncrow Remote Runner`。
- 可执行路径使用当前二进制的绝对路径（不硬编码 `/usr/local/bin`），和
  `--data-dir` 一起写入服务配置；token 绝不写入服务参数。
- tunnel 运行账户使用专用低权限账户或 `NetworkService`，不需要
  `LocalSystem`、`docker-users` 或用户桌面会话；安装服务时才需要管理员。
- 本地 named pipe 只允许管理员和服务 SID 访问；不默认开启 loopback TCP API。
- 停止时先 drain 30 秒，再关闭 link；超时后强制退出。
- `service uninstall` 不删除数据目录；`--purge` 才删除，且二次确认。

### 42.7 本地管理面

worker 的本地 HTTP API 只监听 loopback（默认 `127.0.0.1:8789`）；tunnel 默认
关闭 HTTP API，只使用 named pipe。它不用于 panel 调用，只用于本机运维：

```text
GET  /v1/health
GET  /v1/status
POST /v1/drain
POST /v1/reload
```

本地 API 使用 `<data-dir>/state/local.token`，权限 0600/ACL；每次启动可轮换。
Windows 可选 named pipe `\\.\pipe\suncrow-runner-<uuid>`，不开放 TCP。

### 42.8 日志与退出码

日志为结构化 JSON，默认写 `<data-dir>/logs/agent.log` 和 stderr；secret 值、
token、私钥、请求正文中的凭据必须脱敏。审计事件独立追加写，不混在普通日志。

| 退出码 | 含义 |
| --- | --- |
| 0 | 正常 |
| 2 | 参数/配置错误 |
| 3 | enroll 失败（token 过期/已用/不匹配） |
| 4 | 认证失败（证书/CA/serial） |
| 5 | worker 运行时不可用（Docker/Kubernetes）；tunnel 不返回此码 |
| 6 | 磁盘不足或数据目录不可写 |
| 7 | 协议版本不兼容 |
| 8 | 服务安装/启动失败 |
| 9 | modern/legacy 通道、平台或 execution_mode 与 runner 记录不一致 |

### 42.9 升级与回滚

- 发布物：二进制 + sha256 + 签名 manifest + SBOM。
- 升级 manifest 由 release key 签名；agent 内置对应公钥，不能接受“panel 说
  这个包可信”但不验签的包。
- 升级前必须 `drain`，任务运行中不静默替换。
- Linux：下载到临时文件，校验签名，原子 rename，重启 systemd。
- Windows：停止服务，替换 `suncrow-runner.exe`，保留 `.old`，启动并 `doctor`；
  失败则回滚 `.old`。升级包必须与当前 `build_channel` 相同；`legacy` 只能换
  `legacy` 产物，跨通道必须重新 enroll。
- P1 只做手动/脚本升级；自动更新是 P3，且必须签名、固定版本、可回滚。

## 43. API 契约

### 43.1 通用约定

- 面板 API 沿用现有登录态/Token 中间件；新增接口只增加角色检查，不另建认证体系。
- 公司级接口按 35.3 计算有效角色：全局 admin 放行全部公司；非 admin 必须同时
  有 `user_company_access`，不能只看 `user_roles`。
- agent 接口只接受 mTLS；`/v1/agent/enroll` 是唯一允许“有 token、无客户端证书”的入口。
- 时间统一 RFC 3339 UTC；ID 统一字符串，UUID 不暴露数据库自增细节。
- JSON 请求体上限 8 MiB；文件/证据走流式 body。
- 列表分页：`limit` 默认 50、最大 200；`cursor` 为不透明字符串；响应返回
  `next_cursor`，没有更多时为 `null`。
- 条件更新：`GET` 返回 `ETag`；`PATCH`/`approve` 可带 `If-Match`，不匹配返回 409。
- 幂等：
  - `approve`、`drain`、`revoke` 对已处于目标状态的 runner 返回 200，不报错；
  - `enrollment-token` 每次生成新 token，并使旧 token 失效；
  - `exec` 用 body 内的 `exec_id` 去重，见 43.5。
- 错误体：

```json
{
  "error": "human readable",
  "code": "runner_offline",
  "retryable": true,
  "details": {},
  "request_id": "req-..."
}
```

现有 `{"error": "..."}` 客户端仍可读取 `error` 字段；`code` 是新增的机器可读字段。

### 43.2 ProxyNode DTO

```json
{
  "id": "0f4f7d9e-...",
  "name": "company-a-office",
  "company_id": 101,
  "status": "online",
  "desired_state": "active",
  "labels": {"network": "office", "region": "cn-east"},
  "capacity": 2,
  "running_tasks": 1,
  "active_proxy_streams": 1,
  "quota": {"max_tasks": null, "max_proxy_streams": 32, "max_streams_per_task": 16, "max_cpu_millis": 4000, "max_memory_bytes": 8589934592, "max_disk_bytes": 107374182400},
  "version": "1.8.0",
  "execution_mode": "tunnel",
  "backend": "",
  "platform": "windows/amd64",
  "build_channel": "modern",
  "os_build": "10.0.20348",
  "capabilities": ["proxy", "connect"],
  "tunnel": {"protocols": ["http-connect", "socks5"]},
  "cert_serial": "3a:...",
  "cert_fingerprint": "sha256:...",
  "cert_not_after": "2027-03-06T10:00:00Z",
  "last_seen_at": "2026-12-06T10:02:00Z",
  "last_error": "",
  "last_epoch": 7,
  "reachability": [
    {"kind": "cidr", "value": "10.10.0.0/16", "cidr": "10.10.0.0/16", "resolved_ips": [], "source": "declared", "port": 0, "last_verified_at": "...", "latency_ms": 12},
    {"kind": "domain", "value": "www.example.com", "cidr": null, "resolved_ips": ["203.0.113.10"], "source": "probe", "port": 443, "last_verified_at": "...", "latency_ms": 18}
  ],
  "created_at": "2026-12-06T09:00:00Z"
}
```

创建请求：

```json
{
  "company_id": 101,
  "name": "company-a-office",
  "execution_mode": "tunnel",
  "build_channel": "modern",
  "labels": {"network": "office"},
  "capacity": 2
}
```

校验：

- `company_id` 必须存在；
- `name` 3–64 字符，同一公司内唯一；
- `execution_mode` 必须显式给出，创建后不可修改；
- `build_channel` 默认 `modern`，创建后不可修改；`execution_mode=worker` 只允许
  `modern`，`legacy` 必须显式选择且只允许 `tunnel`；
- `execution_mode=worker` 的 `backend` 由 enroll 上报为 `docker`/`kubernetes`；
  `execution_mode=tunnel` 的 `backend` 必须为空，不能配置 worker image；
- `labels` 最多 16 个键值，键/值各 1–64 字符；
- `capacity` 1–64；worker 的单位是任务数，tunnel 的单位是并发 proxy 流数；
- 未给 `quota` 时，worker 的 `quota.max_tasks` 默认等于 `capacity`，tunnel 的
  `quota.max_proxy_streams` 默认等于 `capacity`；`max_streams_per_task` 默认
  16。其余资源上限为空表示不额外限制；
- worker 的 `max_tasks` 必须非空且 `>= capacity`；tunnel 的 `max_tasks` 必须
  为空，不能同时用两套任务上限。
- 创建后状态为 `pending`，不自动生成 token；token 由单独接口生成。

### 43.3 面板接口

| 方法/路径 | 请求 | 响应 | 说明 |
| --- | --- | --- | --- |
| `POST /api/proxy/nodes` | 创建请求 | 201 ProxyNode DTO | admin 或该公司 operator |
| `GET /api/proxy/nodes` | `q,company_id,status,label,mode,channel,cert,abnormal,sort,limit,cursor` | `{items,next_cursor}` | 跨公司运维；按权限过滤 |
| `GET /api/proxy/summary` | `company_id?` | 代理汇总 | 菜单徽标、顶部 KPI；按权限过滤 |
| `GET /api/proxy/coverage` | `company_id?` | `{summary,items,authorizations}` | 真实覆盖矩阵；只认 24 小时内的探活/上报证据 |
| `POST /api/proxy/reachability/probe` | `{company_id,node_id?,target,port,scheme?}` | `{request_id,reachable,latency_ms,resolved_ip,error?}` | 单目标 TCP 建连探活；必须已有 active 授权与 approved scope |
| `GET /api/proxy/nodes/{id}` | — | ProxyNode DTO + `audit_tail` | 详情 |
| `PATCH /api/proxy/nodes/{id}` | `{name?,labels?,capacity?,quota?}` | ProxyNode DTO | admin 或该公司 operator；运行中改容量只影响新任务 |
| `POST /api/proxy/nodes/{id}/enrollment-token` | `{}` | `{token,expires_at,ca_fingerprint,panel_url,execution_mode,build_channel,command_linux,command_windows,one_click_linux,one_click_windows,install_command_linux,install_command_windows,download_command_linux,setup_command_linux,download_command_windows,setup_command_windows,binary_path_linux,binary_path_windows,direct_download_command_linux,direct_run_command_linux,direct_download_command_windows,direct_run_command_windows,direct_binary_linux,direct_binary_windows,auto_download_linux,auto_download_windows}` | admin 或该公司 operator；token 只显示一次 |
| `POST /api/proxy/nodes/{id}/approve` | `{expected_cert_serial?,note?}` | ProxyNode DTO | admin；pending；approved/online 幂等 |
| `POST /api/proxy/nodes/{id}/reject` | `{reason}` | ProxyNode DTO | admin；终态，作废 token/证书 |
| `POST /api/proxy/nodes/{id}/drain` | `{reason}` | ProxyNode DTO | admin/该公司 operator；立即停止接新任务 |
| `POST /api/proxy/nodes/{id}/revoke` | `{reason}` | ProxyNode DTO | admin；关闭 link，吊销证书 |
| `POST /api/proxy/nodes/{id}/rotate-cert` | `{}` | `{queued:true}` | admin；通过控制消息触发 |
| `GET /api/proxy/nodes/{id}/audit` | `limit,cursor` | `{items,next_cursor}` | 单节点生命周期审计 |
| `GET /api/proxy/audit` | `q,company_id,node_id,task_id,kind,decision,from,to,limit,cursor` | `{items,next_cursor}` | 跨节点访问审计；只读 |

`PATCH` 不允许改 `company_id`、`execution_mode`、`build_channel`；`capacity` 不能低于当前运行
任务数/活跃 proxy 流数；labels 变更只影响新调度，已绑定任务不重算；worker
要求 `quota.max_tasks >= capacity`，tunnel 要求
`quota.max_proxy_streams >= capacity` 且
`quota.max_streams_per_task <= quota.max_proxy_streams`。

`GET /api/proxy/nodes` 的过滤语义：`q` 匹配名称/公司名/标签键值，
`mode=worker|tunnel`、`channel=modern|legacy`、
`cert=expiring|expired`、`abnormal=true`（离线、证书过期、`last_error` 非空或
出口流打满）、`status` 可重复；`sort=company|name|status|heartbeat|cert`，
默认 `status`。未知值返回 400，不静默忽略。无论 `sort` 选什么，都用
`(company_id, lower(name), id)` 作为 tie-breaker，避免翻页时节点跳动。

`GET /api/proxy/audit` 只查连接元数据，不返回请求/响应正文、请求头、凭据或
DNS 查询内容；返回 `requested_by` 与 `resolved_ip`，用于回答“谁发起的、实际
连到了哪个 IP”。它和 `GET /api/proxy/nodes/{id}/audit` 不是同一类数据：前者回答
“这个公司/任务访问了哪些目标、哪些被拒绝”，后者回答“这个节点何时注册、批准、
排水、吊销、轮换”。两者都从 `audit_events` 读取，但必须用 `action` 前缀和
`runner_id/task_id` 分开查询，不能把生命周期事件混进访问审计表。

过滤语义：

- `company_id`、`node_id`、`task_id`：按用户可见公司过滤后再叠加，不能只按
  URL 参数过滤；
- `kind=connect|dns|handshake`：连接、DNS 校验、协议握手三类事件；
- `decision=allow|deny`：由 `action` 映射，不存独立列；拒绝必须带
  `after.reason` 和 `after.scope_revision`；
- `q`：匹配 `target` 或 `request_id`，不做正则；
- `from/to`：默认最近 24 小时；单次查询跨度不得超过 31 天，超出返回 400，
  要求缩小时间范围。分页只翻页，不改变时间窗；
- `limit` 默认 100、最大 500；排序固定 `occurred_at DESC, id DESC`，不提供
  任意排序，避免大表排序。

响应项：

```json
{
  "id": "91501",
  "occurred_at": "2026-12-06T10:02:31+08:00",
  "company_id": 101,
  "task_id": 42,
  "runner_id": "6f1c...",
  "node_name": "a-office",
  "kind": "connect",
  "protocol": "tcp",
  "target": "10.10.1.5:443",
  "decision": "deny",
  "reason": "scope_mismatch",
  "scope_revision": 7,
  "request_id": "req-01J..."
}
```

`target` 只保留规范化的主机和端口，不保留 URL 查询串；域名只保留解析前的主机名，
不把解析结果当成新的授权对象。没有 `task_id` 的事件（例如未绑定任务的探测）
必须显式返回 `null`，不能伪造任务号。

代理访问审计的 `action` 只允许 `proxy.connect`、`proxy.deny`、`proxy.dns`、
`proxy.dns_deny`、`proxy.handshake` 五类；`kind` 和 `decision` 都由它派生。
生命周期事件（批准、排水、吊销、轮换等）使用各自独立的 action，不使用
`proxy.*` 访问前缀，避免两个查询互相污染。

`GET /api/proxy/summary`：

```json
{
  "nodes": {"online": 2, "total": 3, "pending": 1, "offline": 1, "draining": 0},
  "cert_expiring": 0,
  "active_proxy_streams": 3,
  "coverage": {"covered": 3, "gaps": 1, "overreach": 1, "unverified": 2},
  "alerts": ["pending_approval:1"]
}
```

`GET /api/proxy/coverage` 返回跨公司 scope 行；`status` 只能是
`covered/gap/overreach/unverified`：

```json
{
  "summary": {"covered": 3, "gaps": 1, "overreach": 1, "unverified": 2},
  "items": [
    {
      "company_id": 101,
      "company_name": "A",
      "scope": "10.10.0.0/16",
      "kind": "cidr",
      "authorized": true,
      "node_ids": ["0f4f7d9e-..."],
      "modes": ["tunnel"],
      "status": "covered",
      "probe_port": null,
      "last_verified_at": "2026-12-06T10:00:00Z"
    }
  ],
  "next_cursor": null
}
```

该接口只读，不提供 scope 写入；越界修复仍走企业授权 API。`items` 由两类行组成：

- 授权 scope 行：`authorized=true`，状态为 `covered/gap/unverified`；
- 越界可达 CIDR 行：`authorized=false`，状态只能是 `overreach`，`scope` 是
  节点上报的可达网段，不是授权网段。

`kind` 为 `cidr/domain/ip`，与现有 scope 类型一致；`ip` 在策略和匹配时按 `/32`
处理，不新增“网段资产”。域名行只来自授权 scope，不做越界发现；域名的
`covered` 必须有 24 小时内成功解析、对应端口探活且满足 12.2 的记录，否则是
`gap`/`unverified`，不能因为“域名写了”就算覆盖。公司级无任务上下文时按默认
443 展示并标注探测端口；任务 preflight 按任务端口再次判定，未探测的任务端口
最多显示 `unverified`。`probe_port` 为空表示 CIDR/IP 行，域名行必须返回实际
探测端口。`q` 匹配 scope 文本或公司名；
`status` 与页面一致，未知值返回 400；`sort=company|status|last_verified` 默认
`status`，tie-breaker 为 `(company_id, kind, scope)`。

域名匹配规则固定为：`scope` 等于 `runner_reachability.value`，或
`runner_reachability.value` 以 `.<scope>` 结尾；前者是精确域名，后者是后缀
scope。匹配到多条时取 `last_verified_at` 最新的一条作为该行证据，不回传
其他公司或未授权域名的探活记录。

`drain` 写 `desired_state=draining` 并停止新任务；`revoke` 写
`desired_state=revoked`，是终态，重连也不恢复。

`approve` 对 `approved/online` 幂等返回 200；对 `pending` 要求已有
`cert_serial`，否则返回 409 `runner_not_enrolled`；对 `draining/revoked`
返回 409。`approve` 不会把已吊销节点复活。

`reject` 只用于 `pending`；作废 token、吊销已签发的证书并进入 `revoked`，不删除
审计和已产生的 enrollment 记录。

`enrollment-token` 的安装字段：

- `command_linux` / `command_windows` 是向后兼容别名，值等于
  `one_click_linux` / `one_click_windows`；
- `one_click_linux` / `one_click_windows` 是一键脚本，包含下载、校验、安装到
  固定路径、入网、注册服务和启动；
- `direct_download_command_linux` / `direct_download_command_windows` 是 UI
  “分步命令”的第 1 步，只把可执行文件下载到当前目录，不安装到固定路径；
  Linux 自动识别 amd64/arm64，Windows 为 amd64；未内置对应二进制时为空字符串；
- `direct_run_command_linux` / `direct_run_command_windows` 是“分步命令”的
  第 2 步，用相对 `--data-dir` 前台执行 `enroll`（默认 `--run=true`），不注册
  systemd / Windows 服务，关闭终端即停止；Linux 无需 root，Windows 因数据目录
  ACL 仍需管理员 PowerShell；
- `direct_binary_linux` / `direct_binary_windows` 是第 1 步应落盘的文件名
  （`./suncrow-runner` / `./suncrow-runner-legacy` 与
  `.\suncrow-runner.exe` / `.\suncrow-runner-legacy.exe`）；
- `download_command_linux` / `download_command_windows` 与
  `setup_command_linux` / `setup_command_windows` 是兼容保留的固定路径持久化
  分步安装：第 1 步下载/准备并安装到固定路径，第 2 步从固定路径入网并注册/
  启动服务。UI 已改用 `direct_*`，旧调用方无需改动；
- `binary_path_linux` / `binary_path_windows` 是固定安装路径；
- `auto_download_linux` / `auto_download_windows` 表示面板是否已内置对应通道
  和平台的二进制并通过 SHA-256 计算；为 `false` 时第 1 步从当前目录读取发布包
  文件安装到固定路径。

Linux 分步命令（`direct_run_command_linux`）的 modern 示例（不持久化）：

```bash
chmod +x ./suncrow-runner && ./suncrow-runner enroll --panel https://panel:8443 \
  --ca-fingerprint sha256:... --token "<one-time-token>" \
  --data-dir ./suncrow-agent \
  --execution-mode tunnel --build-channel modern
```

Windows 对应命令为
`.\suncrow-runner.exe enroll --panel https://panel:8443 --ca-fingerprint sha256:... --token "<one-time-token>" --data-dir .\suncrow-agent --execution-mode tunnel --build-channel modern`。

Linux 固定路径分步第 2 步（`setup_command_linux`）的 modern 示例：

```bash
BIN=/usr/local/bin/suncrow-runner
sudo "$BIN" enroll --panel https://panel:8443 \
  --ca-fingerprint sha256:... --token "<one-time-token>" \
  --data-dir /var/lib/suncrow/agent \
  --execution-mode worker --build-channel modern --run=false
sudo "$BIN" install-service --data-dir /var/lib/suncrow/agent
sudo systemctl restart suncrow-agent
```

`setup_command_windows` 使用 `C:\Program Files\Suncrow\suncrow-runner.exe`
（legacy 为 `suncrow-runner-legacy.exe`）和 `C:\ProgramData\Suncrow\agent`，
依次执行 `enroll --run=false`、移除已存在的旧 `SuncrowAgent` 服务（若存在）、
`install-service` 和 `Start-Service`。legacy Linux 的 setup 不包含
`--run=false`、`install-service` 或 systemctl 重启，而是保持前台 `enroll`。
token 只在响应中出现一次，不写入审计、日志或浏览器本地存储。

### 43.4 公司与授权接口

```text
GET  /api/companies/{id}/summary
GET  /api/companies/{id}/authorizations
POST /api/companies/{id}/authorizations
POST /api/companies/{id}/authorizations/{authorization_id}/revoke
```

节点列表和网络覆盖不再提供公司专属副本，统一用
`GET /api/proxy/nodes?company_id={id}` 和 `GET /api/proxy/coverage?company_id={id}`；
公司接口只保留汇总和授权记录，避免两套查询产生状态漂移。

`summary`：

```json
{
  "company_id": 101,
  "assets": 12,
  "scope_rules": 3,
  "nodes": {"online": 2, "total": 3, "pending": 1},
  "coverage": {"covered": 3, "gaps": 1, "overreach": 0, "unverified": 0},
  "tasks": {"running": 2, "queued": 1, "paused": 0},
  "authorization": {"status": "active", "ends_at": "2026-12-31T00:00:00Z"},
  "alerts": ["cert_expiring:0f4f7d9e"]
}
```

公司范围的网络覆盖直接调用 `GET /api/proxy/coverage?company_id={id}`，响应形状与
43.3 一致，不另造公司专属接口。`unverified` 表示有授权且有节点，但
`last_verified_at` 为空或超过 24 小时；它不等同于 `gap`，不能把“没验证”当成
“不可达”。

公司 summary 里的 `nodes` 和 `coverage` 由 proxy summary/coverage 同一套查询聚合，
不单独存储计数，避免企业卡片和全局页出现两套数字。

授权创建请求：

```json
{
  "authorized_by": "张三",
  "authorization_ref": "SEC-2026-0123",
  "starts_at": "2026-12-01T00:00:00Z",
  "ends_at": "2026-12-31T23:59:59Z",
  "document_url": "https://...",
  "scope_snapshot": {}
}
```

校验：

- `ends_at > starts_at`；
- 同一公司 `authorization_ref` 唯一；
- `scope_snapshot` 只接受 `domains`/`cidrs`；`cidrs` 必须是 CIDR，裸 IP 不接受，
  必须显式写 `/32`；域名不接受通配符，非法值返回 400 `invalid_scope_snapshot`；
- 创建/撤销需要 admin 或该公司 operator；
- 任务启动时只认 `active` 且 `now()` 在窗口内的记录；
- 撤销写 `revoked_at/revoked_by`，不删除历史。

### 43.5 任务执行接口

```text
GET  /api/tasks/{id}/execution
POST /api/tasks/{id}/execution/preflight
POST /api/tasks/{id}/execution/release
```

`GET` 响应：

```json
{
  "task_id": 42,
  "company_id": 101,
  "worker_runner_id": "0f4f7d9e-...",
  "egress_runner_id": "8a1c...",
  "execution_state": "assigned",
  "scope_revision": 17,
  "scope_frozen_at": "2026-12-07T10:00:00Z",
  "required_capabilities": ["exec", "egress"],
  "scope": {"domains": ["corp.example"], "cidrs": ["10.10.0.0/16"]},
  "reservation": {
    "reservation_id": "0b4d...",
    "status": "active",
    "max_streams": 16,
    "active_streams": 0,
    "expires_at": "2026-12-07T11:00:00Z"
  }
}
```

`GET` 只返回当前绑定、冻结 scope 和 reservation 摘要，不返回 token。

当前落地版本把 preflight 和绑定合并为一次事务。`POST preflight` 会选择或校验
同公司 worker/tunnel、检查能力与容量、冻结 `task_scope` + `task_scope_egress` +
allow 拦截规则的并集。任务主公司和 scope 中明确引用的每个公司都必须有 active
授权，所有 active 快照取并集后与任务 scope 求交；空交集返回 403。tunnel 的
`max_streams` 会计入容量预留，避免并发 preflight 超卖。成功后递增
`scope_revision`、写 `runner_id/egress_runner_id` 和
`execution_state='assigned'`，并通过 control 消息把 reservation 安装到两个
agent。成功响应只在这一次返回 `egress_token`：

请求体（字段均可选）：

```json
{
  "worker_runner_id": "0f4f7d9e-...",
  "local_worker": false,
  "egress_runner_id": "8a1c...",
  "required_capabilities": ["exec", "egress"],
  "ttl_seconds": 3600,
  "max_streams": 16
}
```

`local_worker=true` 与 `worker_runner_id` 互斥：前者让任务在 panel 本地 worker
执行，`tasks.runner_id` 和 reservation 的 `worker_runner_id` 都写 NULL；tunnel
仍然必选。成功响应中的 `worker.id`/`worker.name` 是合成的
`Panel local worker`，不表示一个可 enroll 的代理节点。

成功响应：

```json
{
  "binding": {
    "task_id": 42,
    "company_id": 101,
    "worker_runner_id": "0f4f7d9e-...",
    "egress_runner_id": "8a1c...",
    "scope_revision": 18,
    "scope_frozen_at": "2026-12-07T10:00:00Z",
    "execution_state": "assigned",
    "required_capabilities": ["exec", "egress"],
    "scope": {"domains": ["corp.example"], "cidrs": ["10.10.0.0/16"]},
    "reservation": {
      "reservation_id": "0b4d...",
      "status": "active",
      "max_streams": 16,
      "active_streams": 0,
      "expires_at": "2026-12-07T11:00:00Z"
    }
  },
  "worker": {"id": "0f4f7d9e-...", "name": "worker-a", "execution_mode": "worker"},
  "tunnel": {"id": "8a1c...", "name": "a-office", "execution_mode": "tunnel"},
  "egress_token": "sc_egress_..."
}
```

失败时 preflight 回滚绑定，返回 400（参数非法）、403（无授权/scope 越界）、
404（任务不存在）或 409（无可用节点/容量不足/任务已终态）：

```json
{
  "error": "task execution binding is not ready: no online worker node is available on this company"
}
```

`POST /api/tasks/{id}/execution/release` 撤销 active reservation、清空
`runner_id/egress_runner_id`、把 `execution_state` 置为 `unbound`，并向两个
agent 发送 `egress_release`。`scope_revision` 和 `scope_frozen_at` 保留为历史。

以下旧草案字段不再使用：preflight 不是只读检查，成功结果就是绑定和容量预留；
token 只在本响应出现，前端不能把它写入任务日志或证据。

### 43.6 Agent 接口

`POST /v1/agent/enroll`：

```json
{
  "token": "...",
  "csr_pem": "-----BEGIN CERTIFICATE REQUEST-----...",
  "secret_pubkey": "<base64-x25519-public-key>",
  "version": "1.8.0",
  "build_channel": "legacy",
  "go_version": "go1.20.x",
  "os_build": "6.1.7601",
  "execution_mode": "tunnel",
  "labels": {"network": "office"},
  "capacity": 2,
  "platform": "linux/amd64"
}
```

响应：

```json
{
  "runner_id": "0f4f7d9e-...",
  "cert_pem": "-----BEGIN CERTIFICATE-----...",
  "ca_pem": "-----BEGIN CERTIFICATE-----...",
  "cert_not_after": "2027-03-06T10:00:00Z",
  "status": "pending"
}
```

`POST /v1/agent/renew`：mTLS + 新 CSR，响应同 enroll，但不返回 token，不改
`runner_id`。`GET /v1/agent/link`：见 41.3。

### 43.7 Runner 内部接口

`POST /v1/tasks/{id}/prepare`：

```json
{
  "company_id": 101,
  "scope_domains": ["example.com"],
  "scope_cidrs": ["10.10.0.0/16"],
  "scope_revision": 17,
  "required_capabilities": ["exec", "taskfs"],
  "resources": {"cpu_millis": 1000, "memory_bytes": 1073741824, "disk_bytes": 5368709120},
  "ttl_seconds": 300
}
```

响应：

```json
{
  "accepted": true,
  "reservation_id": "uuid",
  "expires_at": "...",
  "capabilities": ["exec", "taskfs"],
  "capture_mode": "metadata",
  "capture_ca_pem": "",
  "reason": ""
}
```

P1 的 `capture_mode` 恒为 `metadata`，`capture_ca_pem` 为空；P2 才允许
`body`，且只下发 CA 证书，绝不下发私钥。

拒绝时按错误码返回 HTTP 400/409/429/507：`runner_scope_invalid`=400、
`runner_busy`=429、`runner_disk_low`=507，其余=409。`release` 释放 reservation；
过期 reservation 自动回收。同一 `task_id + scope_revision` 重复 `prepare` 返回
同一个 reservation，不重复占容量。第一次 `exec` 把 reservation 转为 running；
任务结束/取消/暂停时释放，暂停恢复需重新 `prepare`。

`prepare` 收到高于 worker 本地已应用值的 `scope_revision` 时，必须在返回
reservation 前原子安装该 revision 和新 scope；低于本地值返回
`stale_scope_revision`。后到的同 revision `scope_update` 是幂等的，避免
`scope_update` 与 HTTP prepare 到达顺序不同造成误拒。

任务级出口不经过 runner HTTP API，而是 panel 在已认证 control 流上下发两条
带 `request_id` 的控制消息，并等待对应 `ack`：

- tunnel：`egress_prepare`，只携带 token 的 SHA-256、reservation、task、
  company、revision、scope、expiry 和 `max_streams`；
- worker：`egress_reservation`，携带明文 token；worker 只有在 per-task bridge
  listener 已成功启动后才 ack，否则返回错误，panel 回滚绑定和 reservation。

```json
{
  "type": "egress_prepare",
  "request_id": "uuid",
  "reservation_id": "uuid",
  "task_id": "42",
  "company_id": 101,
  "scope_revision": 17,
  "scope_domains": ["example.com"],
  "scope_cidrs": ["10.10.0.0/16"],
  "token_hash": "sha256-hex",
  "expires_at": "2026-12-07T12:00:00Z",
  "max_streams": 16
}
```

`ack` 包含 `type/seq/request_id/error`；worker 安装成功时还会返回
`proxy_url` / `socks5_url`，指向已经启动的 per-task bridge。空 `error` 表示安装
成功；worker 没有返回 HTTP bridge URL 时 panel 同样回滚，不能把“listener 已
启动但地址不可达”当成成功。

规则：

- tunnel 只接受 TCP。任务侧的明文 HTTP 代理请求由 panel EgressConnector 转换
  成 `http-connect` 后再进入 tunnel，不把 `http` 写进 tunnel reservation；
  SOCKS5 BIND / UDP ASSOCIATE 直接拒绝。
- P1 的 scope 只包含 domain/CIDR，不含端口白名单；端口策略是 P2。任何端口都
  必须命中冻结 scope，且由 panel 与 tunnel 双重校验。
- 同一 task 的新 preflight 会先撤销旧 reservation，再创建新 reservation，并
  递增 `scope_revision`；旧 token 立即失效。
- `egress_token` 不是任务凭据，而是 reservation 级能力：绑定
  `task_id + worker + tunnel + scope_revision`，在 reservation 到期前可打开
  多条 proxy 流；每条流用唯一 `request_id` 防重放。默认有效期与 reservation
  一致，不单独设 60 秒。
- 已经通过鉴权的在途流不会因新 preflight 立即中断，但最长只到 task deadline /
  reservation expiry；新流必须使用新 token 和 revision。
- `max_streams` 不能超过 tunnel 的 `quota.max_streams_per_task`，也不能超过
  当前剩余出口容量；否则返回 `egress_capacity`，不创建半成品 reservation。
- tunnel 拒绝 `exec/fs/fetch/evidence` 路由，返回 409 `runner_mode_mismatch`。
- tunnel 断线后 reservation 保留 15 秒用于重连；超时释放，任务进入
  `paused_runner_offline`。

`POST /v1/tasks/{id}/exec` 在现有 `ExecRequest` 上增量：

```json
{
  "argv": ["bash", "-c", "..."],
  "workdir": "/workspace",
  "timeout_ms": 60000,
  "env": {},
  "scope_domains": ["example.com"],
  "scope_cidrs": ["10.10.0.0/16"],
  "exec_id": "uuid",
  "retry_safe": false,
  "secret_lease_id": "uuid",
  "scope_revision": 17
}
```

规则：

- `exec_id` 必填；同一任务生命周期内去重，结果索引持久化到任务删除；重试返回
  缓存结果并带 `"replayed": true`。
- `retry_safe=false` 的 exec 在 dispatch 后断线，panel 标 `needs_attention`，
  不自动重跑。
- `scope_revision` 低于 agent 已应用值时返回 409 `stale_scope_revision`。
- `secret_lease_id` 只引用 panel 已下发的 lease，agent 不接受明文 secret 扩展。

`GET /v1/tasks/{id}/fs/...`：

- 路径一律是任务相对路径，例如 `main/report.txt`；
- 返回 `ETag`（sha256 + size + mtime）、`X-Suncrow-Sha256`、`X-Suncrow-Size`；
- 写入必须带 `X-Suncrow-Sha256`，支持 `If-Match`；冲突返回 409；
- `Range` 读取、1 MiB 分块、原子写（临时文件 + fsync + rename）；
- 超出配额返回 413 `taskfs_quota_exceeded`，不截断。

`POST /v1/tasks/{id}/fetch`：

```json
{
  "method": "GET",
  "url": "https://intranet.example/api",
  "headers": {"Accept": "application/json"},
  "body_base64": "",
  "timeout_ms": 30000,
  "follow_redirects": true
}
```

响应包含 `status`、`headers`、`body_base64`、`truncated`、`capture_id`。超过
8 MiB 的响应应改用文件下载接口，不把大 body 塞进 JSON。

证据接口是 panel 拉取，不是 agent 推送：

```text
GET /v1/tasks/{id}/evidence/manifests?after_seq=17
GET /v1/tasks/{id}/evidence/blobs/{sha256}
```

panel 验签、验哈希、写库后，通过 `evidence_ack` 控制消息告诉 agent 可以 GC。

### 43.8 错误码

| `code` | HTTP | 含义 | 可重试 |
| --- | --- | --- | --- |
| `runner_not_found` | 404 | runner 不存在 | 否 |
| `runner_not_enrolled` | 409 | 尚无证书，不能批准 | 否 |
| `runner_offline` | 409 | 无活动 link | 是 |
| `runner_busy` | 429 | 容量不足 | 是 |
| `runner_disk_low` | 507 | 磁盘不足 | 是 |
| `runner_capability_missing` | 409 | 能力不匹配 | 否 |
| `runner_scope_invalid` | 400 | scope 格式/范围非法 | 否 |
| `runner_target_unreachable` | 409 | agent 无法到达 scope 目标或缺少新鲜可达性 | 否 |
| `runner_scope_violation` | 403 | 出站被 scope 拒绝 | 否 |
| `runner_protocol_mismatch` | 426 | 协议主版本不兼容 | 否 |
| `runner_mode_mismatch` | 409 | worker/tunnel 不支持该路由或能力 | 否 |
| `runner_channel_mismatch` | 409 | modern/legacy 与 runner、token 或平台不一致 | 否 |
| `runner_cert_revoked` | 403 | 证书已吊销 | 否 |
| `cert_identity_mismatch` | 403 | Hello 与证书 SAN 不一致 | 否 |
| `control_out_of_order` | 409 | 控制消息跳号 | 是 |
| `task_unbound` | 409 | 任务未绑定 runner | 否 |
| `task_already_bound` | 409 | 已绑定其他 runner | 否 |
| `company_required` | 409 | 远程任务缺少 `company_id` | 否 |
| `authorization_missing` | 403 | 无有效授权 | 否 |
| `authorization_expired` | 403 | 授权过期/撤销 | 否 |
| `invalid_scope_snapshot` | 400 | 授权快照含裸 IP、通配符或非法域名/CIDR | 否 |
| `taskfs_path_invalid` | 400 | 路径穿越/非法路径 | 否 |
| `taskfs_not_found` | 404 | 文件不存在 | 否 |
| `taskfs_conflict` | 409 | ETag/并发写冲突 | 否 |
| `taskfs_quota_exceeded` | 413 | 超出配额 | 否 |
| `exec_not_retry_safe` | 409 | 不可安全重试 | 否 |
| `exec_in_progress` | 409 | 同 exec_id 正在执行 | 是 |
| `stale_scope_revision` | 409 | scope revision 过期 | 否 |
| `egress_target_denied` | 403 | tunnel 目标不在 scope 或属于禁止地址 | 否 |
| `egress_policy_stale` | 409 | tunnel policy revision 落后 | 否 |
| `egress_token_invalid` | 403 | token 与 reservation/task/revision 不匹配或已过期 | 否 |
| `egress_binding_mismatch` | 409 | worker `egress` 流与 task/runner/tunnel 绑定不一致 | 否 |
| `egress_protocol_invalid` | 400 | worker `egress` 流不是 HTTP CONNECT、明文 HTTP 代理或 SOCKS5 | 否 |
| `egress_request_replay` | 409 | 同一 `request_id` 重复打开 proxy 流 | 否 |
| `egress_upstream_failed` | 502 | tunnel 拨号目标失败 | 是 |
| `egress_capacity` | 429 | tunnel 并发 proxy 流已满 | 是 |
| `manifest_replay` | 409 | 证据序号重放 | 否 |
| `manifest_broken_chain` | 409 | 哈希链断裂 | 否 |

`no_worker`、`no_tunnel`、`no_local_worker`、`no_matching_runner`、
`authorization_invalid`、`scope_empty`、`target_unreachable`、
`tunnel_protocol_unsupported` 只出现在任务 preflight 的结构化 `reason` 中，
用于告诉操作员“缺什么、去哪里补”，不是 link/agent HTTP 路由的错误码。
`runner_busy`、`missing_capability` 既可能出现在 preflight，也有对应的 HTTP
错误码；UI 要按场景展示，不要把所有 reason 都当成可重试的传输错误。

### 43.9 一次任务启动的调用顺序

```text
UI/API: create task
  -> UI: POST /api/tasks/{id}/execution/preflight（会写绑定和 reservation，可重复）
  -> panel: lock authorizations for every referenced company, then intersect
  -> panel: freeze scope, compute required_capabilities
  -> scheduler: choose execution worker (panel local or worker runner)
  -> scheduler: choose tunnel by company/reachability/capacity, if needed
  -> panel: write tasks.runner_id/egress_runner_id, execution_state=assigned
  -> worker（远程时）: POST /v1/tasks/{id}/prepare
  -> panel: panel local worker admission（runner_id 为空时）
  -> tunnel: egress_prepare（control）-> ack
  -> worker: egress_reservation（control）-> ack after bridge listen
  -> panel: execution_state=dispatched
  -> worker: POST /v1/tasks/{id}/exec (exec_id)
  -> panel local worker: local proxy -> EgressConnector
     or remote worker: task -> egress bridge -> egress stream -> EgressConnector
  -> EgressConnector -> proxy stream -> tunnel -> target
  -> panel: execution_state=running
  -> worker: result（P2 时再加 evidence）；tunnel: connection audit
  -> panel: execution_state=done / paused_runner_offline / needs_attention
```

preflight 不是只读检查：它会冻结 scope、递增 revision、写 runner 绑定并创建
reservation。重复 preflight 会先撤销同一 task 的旧 reservation，再创建新的。
真正启动时仍要从 `check company_authorizations` 开始重新检查一遍，不能复用
preflight 的瞬时结果。

任何一步失败都不回退到 panel 本地执行；错误进入 `last_error`，UI 展示原因和
可执行动作（重试、补授权、装 agent；仅未 dispatch 时可重新选 runner，已 dispatch
不换）。

## 44. UI 契约

### 44.1 路由与导航

内网代理是一级产品能力，不是“任务执行”的内部设置。导航要让用户一眼知道：
这是把代理节点放进目标公司内网，为任务提供执行环境和网络出口。

```text
/function/companies                       企业列表 + 代理摘要
/function/companies?company=101&tab=proxy
                                          打开某公司的代理 Sheet（阶段 1）
/function/companies/[id]                  企业详情（阶段 2，API 不变）
/proxy/nodes                              跨公司代理节点运维
/proxy/nodes?tab=audit                    跨节点访问审计（页内 Tab）
/proxy/coverage                           跨公司网络覆盖矩阵
```

新增一级分组“内网代理”，放在“运行时”之后、“系统”之前：

| 菜单 | 路由 | 图标 | 作用 |
| --- | --- | --- | --- |
| 代理节点 | `/proxy/nodes` | `ServerCog` | 全局节点、待批准、证书、容量、出口流、访问审计 |
| 网络覆盖 | `/proxy/coverage` | `Radar` | 授权 vs 可达、缺口、越界、未验证 |

```text
内网代理
├── 代理节点   [3]      ← 待批准数量徽标
└── 网络覆盖
```

两个一级菜单足够承载 P1 导航，但不等于只有两个页面。子能力按“用户要操作的
对象”归入页内 Tab 或已有页面，不能让任何能力没有明确落点：

| 子能力 | 落点 | 说明 |
| --- | --- | --- |
| 节点清单、待批准、证书、容量、出口流、节点生命周期审计 | `代理节点 → 节点列表` + 详情 Sheet | 单节点运维 |
| 跨节点的连接、拒绝、DNS 和协议审计 | `代理节点 → 访问审计` Tab | 按公司/任务/目标/时间检索，不新增一级菜单 |
| 授权范围（scope） | 企业页 `授权范围` Tab | 组织归属仍在企业，不复制“网段管理”入口 |
| 任务执行路径、preflight、阻断原因 | 任务创建页和任务详情页 | 任务上下文内解决，不强迫用户跳全局运维页 |
| 覆盖、缺口、越界、未验证 | `网络覆盖` | 只读派生视图，不提供网段 CRUD |

不新增“隧道管理”“访问审计”“子公司”“网段管理”等一级入口；它们要么是节点
页的页内视图，要么是企业页/任务页的一部分。访问审计必须是独立 Tab，而不是只
塞进节点详情，否则合规人员无法回答“某公司/某任务在某个时间段访问了哪些目标、
哪些被拒绝”。

为什么叫“内网代理”，而不是“执行”或“隧道”：

- 用户部署到目标网络的是代理节点；`worker/tunnel` 只是节点的两种用途，不应
  上升成一级菜单，否则会把一个功能拆成“执行节点管理”和“隧道管理”两套心智；
- “执行”只描述任务运行，无法覆盖“把网络接通”这个更重要的产品价值；
- “隧道”只是 `tunnel` 的实现形态，不是整个功能；用“隧道管理”会让用户误以为
  这里可以配置任意端口转发或入站穿透；
- “内网代理”与系统里已有的 `System → Agent`（LLM Agent）明确区分。页面副标题
  固定写“管理部署在目标公司内网的出站代理，为任务提供执行环境和网络出口”。

为什么单独分组，而不是塞进“系统”：

- “系统”已经有 LLM、Agent、MCP、Skills、Tools、Notify、Logs 等 12 项，代理节点是
  日常高频操作，待批准队列不应埋在设置区；
- 代理节点和网络覆盖是跨公司运维页，不是系统设置；
- 仍不新增“子公司”“网段”“隧道管理”入口，企业页仍是唯一组织入口。

命名边界必须一致，避免 UI 和内部术语互相污染：

| 层 | 采用名称 | 说明 |
| --- | --- | --- |
| UI 一级菜单 | 内网代理 | 产品能力名，不叫“执行”或“隧道管理” |
| UI 节点页 | 代理节点 | 所有已部署代理节点的统一清单 |
| UI 节点类型 | 执行节点 / 出口节点 | 分别映射 `execution_mode=worker/tunnel` |
| UI 覆盖页 | 网络覆盖 | 不叫“出口覆盖”“覆盖视图”或“网段管理” |
| 面板 API | `/api/proxy/*` | 对外资源名；任务 preflight 仍用 `/api/tasks/{id}/execution/*` |
| 内部持久化/调度 | `runners`、`runner_id`、`egress_runner_id` | P1 不改，避免无收益迁移 |
| Agent/线协议 | `suncrow-runner`、`execution_mode=worker/tunnel` | 二进制和线协议术语 |

内网代理相关界面不得在导航、页面标题和按钮里出现裸 `Agent`、`runner`、
`tunnel`、`worker`；内部枚举只在 tooltip、审计详情和开发文档中出现。执行节点和
出口节点是节点类型，不是两个新菜单。

命名统一：侧边栏、全局页和企业 Sheet 统一叫“网络覆盖”；前者跨公司，后者锁定
`company_id`，不出现第三套叫法。

导航规则：

- `代理节点` 对所有登录用户可见，数据按公司权限过滤；`新增/批准/吊销/轮换`
  按 44.10 的角色隐藏，不显示灰色按钮伪装可用。
- `代理节点` 菜单徽标显示当前用户可见的 `pending` 数量，0 时隐藏；每 15 秒
  轮询一次，只在页面可见时请求，不在标题栏重复播报。
- `网络覆盖` 不显示红点；缺口/越界数量在页面内展示，避免侧边栏长期报警疲劳。
- 过滤条件写入 URL：`?company=101&status=pending&mode=tunnel&node=<uuid>`，
  刷新、分享、从任务 preflight 跳转都能还原。
- 公司过滤与侧边栏 `CompanySwitcher` 共用 `useCompanyStore`：URL 有 `company`
  时优先用于本页，但深链加载不反向改 store；用户在本页手动切换时才同时写 URL
  和 store。“全部公司”对应 `companyId=null`，不要另造 sentinel。
- 企业页的“管理代理”打开 Sheet；Sheet 的“在全局页打开”跳到
  `/proxy/nodes?company=101`，不复制一套组织编辑逻辑。
- 动态徽标复用 `nav-main.tsx` 里 `InterceptPendingBadge` 的模式：新增
  `ProxyPendingBadge`，只对 `proxy-nodes` 渲染，调用 `/api/proxy/summary`，
  `setVisibleInterval(..., 15000)`，0 时返回 `null`。

代码落点：

- `web/src/navigation/sidebar/sidebar-items.ts`：新增 `Internal proxy` 分组和两项；
- `web/src/app/(main)/proxy/nodes/page.tsx`；
- `web/src/app/(main)/proxy/coverage/page.tsx`；
- `web/src/app/(main)/proxy/_components/`：节点表、详情 Sheet、创建向导、
  网络覆盖矩阵；
- `web/src/lib/api.ts` / `types.ts`：proxy node/coverage/summary 类型；
- `web/src/i18n/locales/*`：`Internal proxy`、`Proxy nodes`、`Network coverage`
  等文案，不在组件里硬编码。

`sidebar-items.ts` 的目标形状：

```ts
{
  id: 4,
  label: t("Internal proxy"),
  items: [
    { id: "proxy-nodes", title: t("Proxy nodes"), url: "/proxy/nodes", icon: ServerCog },
    { id: "proxy-coverage", title: t("Network coverage"), url: "/proxy/coverage", icon: Radar },
  ],
}
```

放在 `Runtime` 之后、`System` 之前。

组件拆分：

| 组件 | 责任 | 复用位置 |
| --- | --- | --- |
| `ProxyNodeSummaryCards` | 在线/待批准/证书/缺口 KPI | 全局节点页、企业 Sheet |
| `ProxyNodeTable` | 表格列、排序、行选择、窄屏卡片 | 全局节点页、企业代理 tab |
| `ProxyNodeFilters` | 公司/类型/状态/通道/证书筛选，写 URL | 全局节点页 |
| `ProxyNodeDetailSheet` | 节点详情、证书、可达、出口流、节点生命周期审计 | 全局页和企业 Sheet 共用 |
| `ProxyNodeCreateWizard` | 公司/类型/通道/安装命令/等待批准 | 全局页和企业 Sheet 共用 |
| `ProxyAccessAuditTable` | 跨节点连接/拒绝审计、筛选、事件详情 | 全局节点页“访问审计”Tab |
| `NetworkCoverageMatrix` | scope vs 可达矩阵、状态和 CTA | 企业网络覆盖 tab、全局网络覆盖页 |
| `NetworkCoverageDetailSheet` | 缺口/越界/未验证原因和动作 | 两处网络覆盖共用 |
| `TaskExecutionPath` | 任务执行路径展示和节点/覆盖链接 | 任务创建、任务详情、preflight |

组件只做展示和交互，不在前端重算 scope/可达性；状态和原因以 API 返回为准。

视觉沿用现有 Suncrow 控制台，不引入第三套设计语言：

- 页面外壳、间距、Card、Table、Sheet、Tabs、Badge、Progress 直接用
  `web/src/components/ui/*`；
- 状态色沿用现有 success/warning/destructive token，且必须同时有文字/图标；
- 表格行高与现有 Assets/Tasks 表一致，默认紧凑密度；
- 页面宽度继承 `(main)` layout，不新开全屏布局；Sheet 宽度 560–720px。

### 44.2 企业列表卡片

每张卡片保留现有名称/Logo/资产数/范围数，并增加只读代理摘要：

```text
公司 A
12 资产 · 3 项范围
代理：2 在线 / 3 节点 · 覆盖 3/4 范围 · 1 个缺口
[打开] [管理代理]
```

字段与状态：

| 字段 | 来源 | 空值/异常 |
| --- | --- | --- |
| 在线/总节点 | `summary.nodes` | 0/0 显示“未配置代理节点” |
| 覆盖 | `summary.coverage.covered / (covered+gaps+unverified)` | 无授权范围显示“未设置范围” |
| 缺口 | `summary.coverage.gaps` | >0 用警示色，可点进网络覆盖 |
| 越界 | `summary.coverage.overreach` | >0 用危险色，跳企业授权范围 tab |
| 未验证 | `summary.coverage.unverified` | >0 显示“N 未验证”，不并入缺口 |
| 授权 | `summary.authorization` | 缺失/过期显示“授权无效”，禁止新建任务 |

卡片不显示 token、证书指纹、内网 IP 明细；这些只在 Sheet/详情和全局运维页。

### 44.3 企业代理 Sheet

阶段 1 使用 `Sheet`，宽度不小于 720px；三个 tab：

| Tab | 内容 | 空状态 |
| --- | --- | --- |
| 代理节点 | 该公司代理节点列表、创建向导、批准/排水/吊销 | “还没有代理节点” + 创建按钮 |
| 网络覆盖 | 授权 vs 可达矩阵 | “先添加 scope 或代理节点” |
| 授权范围 | `company_authorizations` 列表、新建、撤销 | “没有有效授权，任务不能启动” |

Sheet 的节点和覆盖数据统一取 `GET /api/proxy/nodes?company_id={id}` 与
`GET /api/proxy/coverage?company_id={id}`，不维护公司专属的列表接口。

阶段 2 迁移到企业详情页时，tab 名称和字段不变。

### 44.4 代理节点表

| 列 | 内容 | 交互 |
| --- | --- | --- |
| 名称 | `name` | 点开详情 |
| 状态 | `pending/approved/online/draining/offline/revoked` | 颜色 + tooltip 原因 |
| 意图 | `active/draining/revoked` | 与状态分开展示，避免“离线=没排水” |
| 标签 | `network=office` 等 chips | 过滤 |
| 类型 | 执行节点（`worker`）/ 出口节点（`tunnel`） | 只读；创建后不可改；tooltip 显示内部枚举 |
| 安装通道 | 标准版（`modern`）/ 兼容版（`legacy`） | 只读；Windows 显示，Linux 恒为标准版 |
| 后端 | 执行节点为 `docker/kubernetes`；出口节点显示 `—` | 只读 |
| 平台 | `platform` + `os_build` | 只读；悬停显示 OS 构建号 |
| 版本 | `version` | 低于最低版本标黄 |
| 容量 | 执行节点 `running_tasks/capacity`；出口节点 `active_proxy_streams/capacity` | 进度条；单位随类型变化，不能混用 |
| 心跳 | `last_seen_at` | 超过 15s 标黄，超过 60s 标红 |
| 证书 | `cert_not_after` | <30 天标黄，过期标红 |
| 可达 | `reachability` 数量 | 点开 CIDR/域名列表；域名显示最近解析地址、探测端口和验证时间 |
| 出口流 | 出口节点的 `active_proxy_streams/capacity` | 只对出口节点显示；tooltip 显示 `max_streams_per_task` |
| 操作 | 批准/排水/吊销/轮换 | 按状态和权限显示 |

表格和筛选显示“执行/出口”“标准版/兼容版”，内部枚举放在 tooltip 和 API 文档里；
不要把 `worker/tunnel`、`modern/legacy` 当作唯一文案。

panel 本地 worker 不是已部署代理节点，不出现在代理节点表和网络覆盖的“可达代理
节点”列；它只在任务的执行路径中显示。

操作规则：

- `pending`：批准、拒绝；批准前展示证书 fingerprint 和 serial。
- `online`：排水、吊销、轮换；排水需填原因。
- `draining`：取消任务、吊销；不显示“批准”。
- `offline`：吊销、查看原因；不显示“运行任务”。
- `revoked`：只读；重新接入必须新建代理节点。

所有破坏性操作二次确认；吊销确认框必须显示公司名和“将立即断开该节点”。

### 44.5 新增代理节点向导

步骤 0（仅全局页）：选择公司

- 从当前用户有权限的公司中选择；operator 只看到授权公司；
- 从企业页进入时公司固定，跳过本步；
- 公司选择后展示该公司的授权状态和已有节点数，避免建到错误公司。

步骤 1：节点类型与基本信息

- 节点类型：执行节点（`worker`，Linux）或出口节点（`tunnel`，Windows）；创建后不可改；
- 出口节点再选安装通道：标准版（`modern`，Server 2016+）或兼容版（`legacy`，
  Server 2012 R2/2012/2008 R2）；Linux 执行节点自动标准版；
- 名称（必填，3–64）；
- 标签键值（最多 16 个，预置 `network=office|factory|vpc` 建议）；
- 容量（1–64，默认 1；执行节点是并发任务数，出口节点是并发出口流数）；
- 显示“该类型能做什么/不能做什么”的只读说明，避免把出口节点当执行点。

步骤 2：安装命令

- 安装包按节点类型显示：执行节点给 Linux 命令，出口节点给 Windows 命令；出口节点
  根据 `build_channel` 显示 `suncrow-runner.exe` 或 `suncrow-runner-legacy.exe`；
- 提供“一键脚本 / 分步命令”切换；分步模式展示第 1 步下载/准备二进制到固定
  路径和第 2 步从固定路径入网、注册并启动服务；
- 每个命令块独立复制，并显示固定安装路径以及未内置二进制时的手动准备提示；
- 可选“回连代理”输入（默认留空=直连）：支持 `socks5://`、`socks5h://`、
  `http://`、`https://`；填写后安装命令追加 `--proxy`，服务安装类命令同时追加
  `--persist-proxy`；空值时命令与现状完全一致；凭据不回显在日志/审计，输入不
  写入浏览器本地存储（详见 51.8）；
- token 过期倒计时（15 分钟），只显示一次；
- 复制按钮；复制后仍可再次复制，但关闭 Sheet 后不再显示；
- 提示“命令包含一次性 token，不要发到群聊/工单”。

步骤 3：等待并批准

- 轮询 `GET /api/proxy/nodes?company_id={id}`，出现 `pending` 后展示；
- 展示代理节点上报的版本、平台、labels、证书 fingerprint；
- 操作员点“批准”后状态变为 `approved`，代理节点重连后 `online`；
- 失败/超时展示 `doctor` 命令和常见原因（8443 不通、CA 指纹错、worker 运行时
  未启动、tunnel route/proxy 检查失败）。

### 44.6 网络覆盖

```text
范围              授权   可达代理节点      探测端口   最近验证       状态
10.10.0.0/16      是     a-office         —          2 分钟前       ● 已覆盖
10.20.0.0/16      是     —                —          —              ▲ 缺口
172.16.0.0/16     否     a-cloud          —          5 分钟前       ! 超出授权
10.30.0.0/16      是     a-tunnel         —          26 小时前      ◐ 未验证
www.example.com   是     b-tunnel         443        1 小时前       ● 已覆盖（域名）
```

规则：

- 网络覆盖是派生视图，不提供“网段 CRUD”；行可以是 CIDR/IP，也可以是授权
  域名，域名显示最近解析地址和实际探测端口；CIDR/IP 行的探测端口显示 `—`；
- 缺口行操作“生成安装命令”，跳到新增向导并预填标签；
- 越界行操作“去授权范围”，跳到企业授权范围 tab；
- `unverified`：有授权且有节点，但 `last_verified_at` 为空或超过 24 小时；标灰，
  提示“可达性可能已变化”，不并入 `gap`；
- `status` 与全局网络覆盖页共用 `covered/gap/overreach/unverified` 四态；
  `overreach` 只出现在未授权的可达 CIDR 行，域名行不做越界发现；
- 不把“路由表里有”当成“已验证可达”，两者分开显示。

### 44.7 全局代理节点页

`/proxy/nodes`，目标是让运维在一屏回答五个问题：谁在线、谁待批准、谁快过期、
谁的出口满了、哪个公司有缺口。

#### 44.7.1 页面布局

页面标题“代理节点”，面包屑“内网代理 / 代理节点”，副标题固定为“管理部署在
目标公司内网的出站代理，为任务提供执行环境和网络出口”。

```text
┌ 代理节点 ──────────────────────────────────────────── [刷新] [新增代理节点] ┐
│ 跨公司代理节点、证书和出口状态。                                           │
│ [节点列表] [访问审计]                                    最后更新 10:02:31 │
├─────────────────────────────────────────────────────────────────────────────┤
│ 在线 2/3 │ 待批准 1 │ 证书<30d 2 │ 离线 1 │ 活跃出口流 3 │ 覆盖缺口 1      │
├─────────────────────────────────────────────────────────────────────────────┤
│ ⚠ 1 个节点等待批准  [去批准]                                               │
├─────────────────────────────────────────────────────────────────────────────┤
│ [搜索名称/公司/标签] [公司▾] [类型: 全部|执行|出口] [状态▾] [安装通道▾]   │
│ [证书: 全部|30天内|已过期] [仅异常]                          清空筛选      │
├─────────────────────────────────────────────────────────────────────────────┤
│ 公司  名称          类型/通道   状态    平台/版本   容量  心跳  证书  可达  │
│ A     a-office      出口/标准   online  win/1.8   0/2   3s   28d   3    │
│ A     a-legacy      出口/兼容   pending win/1.8   -     -    27d   2    │
│ B     b-worker      执行/标准   offline linux/1.8 1/2   2m   80d   1    │
└─────────────────────────────────────────────────────────────────────────────┘
```

页面只有两个页内 Tab：

- `节点列表`（默认）：节点、待批准、证书、容量和出口流；
- `访问审计`：跨节点的连接、拒绝、DNS 和握手记录。

Tab 写入 URL：`?tab=nodes|audit`，默认 `nodes` 时省略。切换 Tab 不清空公司过滤，
但各自的筛选参数加前缀（`node_q`/`audit_q`），避免从节点搜索切到审计时把
“a-office”当成目标搜索。待批准徽标只属于节点列表，不跟随到访问审计。

断点：

- `≥1280px`：完整表格，操作列固定在右侧；
- `768–1279px`：隐藏版本、可达列，表格横向滚动；
- `<768px`：改为卡片列表，只保留名称、公司、状态、类型/通道、心跳和“更多”菜单。

#### 44.7.2 顶部汇总

| 指标 | 来源 | 点击行为 |
| --- | --- | --- |
| 在线/总数 | `summary.nodes` | 过滤 `status=online` |
| 待批准 | `summary.nodes.pending` | 过滤 `status=pending`，展开待批准队列 |
| 证书 <30 天 | `summary.cert_expiring` | 过滤 `cert=expiring` |
| 离线 | `summary.nodes.offline` | 过滤 `status=offline` |
| 活跃出口流 | `sum(active_proxy_streams)` | 过滤 `mode=tunnel` |
| 覆盖缺口 | `summary.coverage.gaps` | 跳 `/proxy/coverage?status=gap` |

汇总数字不是“全库统计”，必须按当前用户可见公司过滤。

#### 44.7.3 过滤器

- 搜索：名称、公司名、标签键值；输入 300ms 防抖；
- 公司：单选，按用户权限列出；
- 类型：全部 / 执行节点 / 出口节点；URL 写 `mode=worker|tunnel`；
- 状态：`pending/approved/online/draining/offline/revoked` 多选；
- 安装通道：全部 / 标准版 / 兼容版；URL 写 `channel=modern|legacy`；
- 证书：全部 / 30 天内 / 已过期；
- 仅异常：离线、证书过期、`last_error` 非空、出口流打满；
- 所有过滤写入 URL；刷新后保持；“清空筛选”只清 URL 参数，不改默认排序。
- 可排序列：公司、名称、状态、心跳、证书到期；点击切换升/降序并写 `sort`，
  默认按状态（待批准/在线/异常优先）而不是字母序。

#### 44.7.4 表格与行操作

列与 44.4 相同，增加“公司”列；名称列显示标签 chips，状态列同时显示
`status` 和 `desired_state`，避免把“离线”误认为“没排水”。

行操作：

- 行点击打开右侧详情 Sheet，URL 写 `?node=<uuid>`，可分享/刷新；
- `pending`：批准、拒绝；
- `online`：排水、轮换、吊销；
- `offline/draining`：查看原因、吊销；
- `revoked`：只读，提供“重新接入=新建节点”说明；
- 批量选择只允许“排水”，不提供批量吊销；吊销必须逐个确认公司名。
- 行内操作按钮必须 `stopPropagation`，避免点“批准/排水”时又触发行点击打开 Sheet。

#### 44.7.5 代理节点详情 Sheet

宽度 560–720px；移动端全屏。头部：

```text
a-office  [online] [出口节点] [兼容版]
公司 A · windows/amd64 · 1.8.0 · 最后心跳 3 秒前
[排水] [轮换证书] [吊销]
```

Tab：

| Tab | 内容 |
| --- | --- |
| 概览 | 类型、安装通道、平台、`os_build`、版本、容量、`last_error`、创建/批准时间 |
| 可达网络 | `reachability` 的 CIDR/域名列表、来源、最近验证、延迟、域名解析地址和探测端口；`doctor route` / `doctor dns --port` 入口 |
| 证书 | serial、fingerprint、签发/到期、轮换历史；<30 天黄色提示 |
| 出口流 | 出口节点活跃流、协议、目标、拒绝原因、并发/TTL；执行节点显示“不适用” |
| 节点审计 | 注册、批准、排水、吊销、轮换、配置变更等生命周期事件 |
| 安装/升级 | `pending`：生成安装命令；`online`：同通道升级；`revoked`：只读，重新接入必须新建代理节点；token 只显示一次，绝不回显旧 token；兼容版明确提示 EOL |

`pending` 状态打开时，头部换成“证书指纹 + serial + 批准/拒绝”，并提示
“批准前确认这是你刚刚安装的节点”。

`节点审计` 只显示这个节点的生命周期事件；连接、拒绝和 DNS 记录去页面的
`访问审计` Tab，并提供 `node=<uuid>` 预筛选链接。不要把两类数据塞进同一个
时间线，否则“谁批准了节点”和“任务访问了什么”会混在一起。

#### 44.7.6 空/错/加载态

- 加载：表格骨架 8 行，汇总数字显示 `—`，不显示 0；
- 空：无任何代理节点时显示“还没有代理节点”+“选择公司并创建”；筛选为空时显示
  “没有匹配的节点”+“清空筛选”；
- 错误：显示错误码、请求 ID、重试按钮；不能把 500 显示成“0 个代理节点”；
- 过期：顶部显示“数据是 2 分钟前的”+刷新按钮，超过 60 秒心跳按离线渲染。

#### 44.7.7 访问审计 Tab

`?tab=audit`，只读。目标是让合规和运维按公司、任务、节点、目标、时间回答：
谁在什么时候访问了什么、结果是允许还是拒绝、拒绝原因和 scope revision 是什么。
它不替代单节点生命周期审计，也不展示请求正文、请求头、凭据或 DNS 查询内容。

```text
┌ 访问审计 ───────────────────────────────────────────────────── [刷新] ┐
│ 公司 A · 最近 24 小时 · 拒绝优先                                       │
├─────────────────────────────────────────────────────────────────────────┤
│ [公司▾] [任务/节点▾] [结果: 全部|允许|拒绝] [类型: 连接|DNS|握手]     │
│ [搜索目标/request_id] [最近 1h|24h|7d|自定义]              清空筛选    │
├─────────────────────────────────────────────────────────────────────────┤
│ 时间       公司  任务   节点       类型/协议  目标            结果 原因 │
│ 10:02:31   A     #42    a-office  连接/TCP   10.10.1.5:443   拒绝 越界 │
│ 10:02:18   A     #42    a-office  连接/TCP   10.10.1.6:443   允许 —    │
│ 10:01:52   A     #42    a-office  DNS/—      db.internal     允许 —    │
└─────────────────────────────────────────────────────────────────────────┘
```

列定义：

| 列 | 内容 | 交互 |
| --- | --- | --- |
| 时间 | `occurred_at`，本地时区，精确到秒 | 排序固定倒序，不可改 |
| 公司 | `company_id` 对应的公司名 | 点击过滤该公司 |
| 任务 | `task_id` + 任务名；无任务显示 `—` | 点击打开任务详情 |
| 节点 | 代理节点名；已吊销节点保留名称和“已吊销”标记 | 点击打开节点详情 |
| 类型/协议 | 连接（TCP）/ DNS / 握手 | tooltip 显示内部 action |
| 目标 | 规范化后的 `host:port` 或域名；域名不显示 URL 查询串 | 点击复制，不自动打开 |
| 结果 | 允许 / 拒绝 | 拒绝行用警示色，同时有文字和图标 |
| 原因 | `reason` 的人类可读文案；允许为 `—` | 点击打开事件详情 |

筛选规则：

- 公司单选，按用户权限列出；`admin` 可选“全部公司”；
- 任务和节点支持搜索选择，选中后分别写 `task=<id>`、`node=<uuid>`；
- 结果：全部 / 允许 / 拒绝，写 `decision=allow|deny`；
- 类型：连接 / DNS / 握手，写 `kind=connect|dns|handshake`；
- 目标搜索写 `audit_q`，匹配 `target` 或 `request_id`，不做正则；
- 时间默认最近 24 小时，提供 1 小时 / 24 小时 / 7 天 / 自定义；自定义跨度
  不得超过 31 天，超出时前端直接提示，不把请求发到后端；
- 所有筛选写 URL，刷新和分享可还原；`tab=audit` 必须保留，不能因为刷新掉回
  节点列表；
- 从节点详情进入时预填 `node=<uuid>`；从任务详情进入时预填 `task=<id>`；
  两者同时存在时取交集，清空其中一个即可扩大范围。

详情抽屉：

- 显示 `request_id`、`occurred_at`、公司、任务、节点、action、目标、解析后 IP、
  `decision`、`reason`、`scope_revision`、策略版本；
- 域名目标显示“解析后 IP”，但该 IP 是审计时快照，不重新解析；
- 拒绝原因必须映射到可读文案：越界、未授权端口、DNS 解析越界、协议不支持、
  证书过期、节点离线、任务未绑定；未知原因显示原始 code，不能显示“未知错误”
  把可排查信息吞掉；
- 不显示 HTTP 方法、路径、Host 头、请求正文、Cookie、Authorization 或 DNS
  查询名以外的内容；WS 只记录握手和连接元数据，不记录帧；
- 提供“在节点审计中查看该节点”和“打开任务”两个链接，不复制节点/任务详情。

性能与保留：

- 查询必须至少带一个高选择性条件：`company_id`、`task_id`、`node_id` 或
  不超过 31 天的时间窗；默认时间窗保证不会全表扫描；
- 排序固定 `occurred_at DESC, id DESC`；游标分页每页 100，最大 500，不做
  无限滚动；
- 审计默认保留 1 年；P1 不提供删除入口，清理只能走保留策略；
- P1 不提供 CSV 导出，避免在审计字段稳定前固化格式；P2 再加服务端导出，
  导出动作必须写一条 `proxy.audit_export` 审计。

权限与空态：

- `admin/operator/reviewer/viewer` 都可读其可见公司的访问审计；reviewer/viewer
  只读，不显示任何写操作；
- 无数据时显示“最近 24 小时没有访问记录”，并给“扩大时间范围/清空筛选”；
- 查询超时显示错误码和 request ID，不显示“0 条记录”；
- 访问审计本身不写“查看审计”事件，避免自激；只有导出才写审计。

### 44.8 网络覆盖页

`/proxy/coverage`，只读派生视图，不提供网段 CRUD。

页面标题“网络覆盖”，面包屑“内网代理 / 网络覆盖”，副标题“查看授权范围与可达
代理节点的覆盖、缺口、越界和未验证状态”。

```text
┌ 网络覆盖 ───────────────────────────────────────────────────── [刷新] ┐
│ 覆盖 3 │ 缺口 1 │ 越界 1 │ 未验证 2                                     │
├─────────────────────────────────────────────────────────────────────────┤
│ [公司▾] [状态: 全部|已覆盖|缺口|越界|未验证] [搜索 CIDR/域名]          │
├─────────────────────────────────────────────────────────────────────────┤
│ 公司  授权范围          探测端口  可达节点      最近验证   状态      动作          │
│ A     10.10.0.0/16      —         a-office      2 分钟前   ● 已覆盖  查看          │
│ A     10.20.0.0/16      —         —             —          ▲ 缺口    生成安装命令  │
│ A     172.16.0.0/16     —         a-cloud       5 分钟前   ! 越界    去授权范围    │
│ B     www.example.com   443       b-tunnel      1 小时前   ● 已覆盖  查看          │
└─────────────────────────────────────────────────────────────────────────┘
```

规则：

- 每行是一个授权 scope 项（CIDR/IP/域名），或一条未授权的可达 CIDR 越界行；
  不是“网段资产”；
- 域名行必须显示实际探测端口；CIDR/IP 行显示 `—`。公司 Sheet 与全局页使用
  同一列定义，不能一个显示端口、另一个只显示域名；
- panel 本地 worker 不是代理节点，不写入 `runner_reachability`，也不进入覆盖
  矩阵；它的可达性由任务 preflight 现场探测，不能把一次成功当成公司长期覆盖；
- `已覆盖`：有在线出口节点或可达执行节点，且最近验证在 24 小时内；
- `缺口`：有授权但无在线可达节点；CTA 打开新增向导并预填公司/标签；
- `越界`：有节点可达的 CIDR 没有被授权 scope 完全覆盖；域名不做越界发现；
  CTA 跳企业授权范围 tab，不允许直接加白名单；
- `未验证`：有节点但 `last_verified_at` 为空或超过 24 小时；CTA 跑
  `doctor route`（CIDR）或 `doctor dns --port <探测端口>`（域名；无任务上下文
  时默认 443）；
- 抽屉展示“为什么不可达”：无节点、节点离线、证书过期、路由失败、DNS 失败、
  授权过期；每条都给可执行 CTA；
- CTA 按 44.10 权限隐藏：reviewer/viewer 只看原因，不显示“生成安装命令/去授权”
  的可写按钮；
- 公司 Sheet 复用同一个 `NetworkCoverageMatrix` 组件，只锁定 `company_id`；全局页多一列
  “公司”，不复制两套状态判定；
- P1 不做拓扑图/地图；先保证矩阵可扫描、可行动，P2 再加公司内拓扑。

### 44.9 任务创建 preflight

任务创建/启动前展示“执行预检”：

数据来自 `POST /api/tasks/{id}/execution/preflight`；它只检查、不绑定，刷新/重试
可以重复调用。

```text
公司：A
范围：3 个域名 / 1 个 CIDR
执行路径：panel 本地执行 → a-office（出口节点）→ 10.10.0.0/16
执行位置：panel 本地 worker
出口节点：a-office
需要能力：worker exec, taskfs；出口节点 proxy
结果：可启动（HTTP CONNECT / 明文 HTTP / SOCKS5）
```

如果执行位置是远程 worker，需要能力要显示“worker `exec, taskfs, egress`；出口
节点 `proxy`”，并明确“任务流量经 worker `egress` 流到 panel connector，再进
tunnel”。不能只写 `proxy`，否则会误导用户以为 worker 直接连 tunnel。

阻断状态：

| 条件 | 展示 | 动作 |
| --- | --- | --- |
| 无可用执行节点 | `no_worker` + 原因 | 打开企业代理 Sheet / 生成安装命令 |
| panel 本地执行未启用 | `no_local_worker` | 启用本地执行或部署执行节点 |
| 无可用出口节点 | `no_tunnel` + 原因 | 安装 Windows 出口节点或改用能直达的执行节点 |
| 没有匹配的代理节点 | `no_matching_runner` | 显示可用标签 |
| 代理节点繁忙 | `runner_busy` | 排队或稍后重试 |
| 能力缺失 | `missing_capability` | 列出缺什么，禁止启动 |
| 授权无效 | `authorization_invalid` | 跳授权范围 tab |
| scope 为空 | `scope_empty` | 跳企业授权范围 tab |
| 目标不可达 | `target_unreachable` | 显示不可达 CIDR/域名，换节点或补路由 |
| 出口节点不支持协议 | `tunnel_protocol_unsupported` | 明确提示 UDP/raw/BIND 不支持 |

禁止“先启动再报错”。preflight 通过后才写 `tasks.runner_id` /
`tasks.egress_runner_id`。

“执行路径”只展示已冻结的选择，不允许在启动弹窗里随手改公司或 scope；要换节点，
先取消本次 preflight，回到任务配置或企业代理 Sheet。

任务详情页复用同一个“执行路径”组件：节点名链接到
`/proxy/nodes?node=<uuid>`，公司覆盖链接到
`/proxy/coverage?company=<id>`。这样从任务能直接回答“为什么走这条路径/为什么
被阻断”，不需要回企业页重新找节点。

### 44.10 状态与权限

页面必须覆盖：

- loading：骨架屏，不显示 0 作为真实值；
- empty：说明为什么空、下一步做什么；
- error：错误码、可重试按钮、请求 ID；
- stale：数据时间戳和刷新按钮；
- forbidden：说明需要 admin/operator，不显示灰色按钮伪装可用。

权限：

| 角色 | 企业页 | 节点/审计读取 | 创建/生成 token | 排水 | 批准/吊销/轮换 | 任务 |
| --- | --- | --- | --- | --- | --- | --- |
| `admin` | 全部公司 | 全部 | 是 | 是 | 是 | 全部 |
| `operator` | 授权公司 | 授权公司 | 是 | 是 | 否 | 创建/控制 |
| `reviewer` | 授权公司 | 授权公司，只读 | 否 | 否 | 否 | 只读 |
| `viewer` | 授权公司 | 授权公司，只读 | 否 | 否 | 否 | 只读 |

`admin` 是全局角色；`operator/reviewer/viewer` 的“授权公司”必须来自
`user_company_access`，不能因为 `user_roles` 写了 operator 就默认所有公司可见。
公司级有效角色按 35.3 的 `max(global_role, company_role)` 计算。

访问审计与代理节点读取同权限：能看节点就能看该公司的连接/拒绝记录；
reviewer/viewer 只读，不能导出、删除或修改审计。任何公司过滤都必须先经过
`user_company_access`，不能信任前端传入的 `company_id`。

### 44.11 文案与可访问性

- 统一使用“内网代理”“代理节点”“执行节点/出口节点”“网络覆盖”“授权范围”
  “访问审计”“覆盖缺口”“可达性”；不要在导航、页面标题和按钮里使用裸
  `Agent`、`runner`、`tunnel`、`worker`。
- `系统 → Agent` 仍指 LLM Agent；内网代理页面不得复用这个称呼，必要时写
  “内网代理节点”。
- 状态颜色不能是唯一信息，必须同时有文字/图标。
- token 倒计时用 `aria-live="polite"`，但不要每秒播报。
- 复制命令、批准、吊销都可用键盘完成；焦点在 Sheet 内闭环。
- 侧边栏徽标必须有 `aria-label`（例如“1 个节点待批准”），不能只靠数字。
- 表格行支持 Enter/Space 打开 Sheet；Sheet 关闭后焦点回到原行。
- 窄屏卡片把次要操作收进“更多”菜单，吊销仍要二次确认。
- 新增文案进入 `web/src/i18n/locales`，不在组件里硬编码中文/英文。

### 44.12 UI 验收

1. 两个公司、三个代理节点时，卡片摘要与全局页数字一致。
2. 待批准代理节点批准后 5 秒内变为 online，无需刷新整页。
3. token 关闭 Sheet 后不可再次获取；复制内容可直接执行。
4. 无执行节点或无出口节点的任务被阻断，并分别给出“装节点/开本地 worker/换出口”
   的可执行入口。
5. 已覆盖/缺口/越界/未验证四种状态颜色和文字同时可辨。
6. operator 看不到批准/吊销/轮换按钮，但可以排水；直接调用批准 API 返回 403。
7. 断线后节点 15 秒内变黄/红，任务显示 `paused_runner_offline`。
8. Windows Server 创建出口节点向导不出现 Docker 选项，并能选择标准版/兼容版；
   兼容版命令下载 `suncrow-runner-legacy.exe`；preflight 不要求 Docker。
9. 出口节点连接被拒绝时能看到目标、原因和 `scope_revision`，不泄露正文。
10. 侧边栏出现“内网代理”分组；待批准徽标数量与 `/proxy/nodes?status=pending`
    一致，0 时隐藏，键盘可读。
11. `/proxy/nodes?company=101&status=pending&mode=tunnel` 刷新后过滤条件
    不丢；从任务 preflight 跳转能落到对应公司和阻塞原因。
12. `/proxy/coverage` 的已覆盖/缺口/越界/未验证与公司 Sheet 的数字、状态一致；
    缺口 CTA 能预填公司打开新增向导，越界 CTA 能打开企业授权范围 tab。
13. 窄屏下表格变卡片，主要状态、心跳、操作仍可用；Sheet 全屏且焦点闭环。
14. 500/超时显示错误码、请求 ID 和重试，不把失败渲染成“0 个代理节点”。
15. `/proxy/nodes?tab=audit&company=101&decision=deny&from=...&to=...` 刷新后
    仍停在访问审计；拒绝记录可看到目标、原因和 `scope_revision`，允许记录不带
    原因；任何行都不出现请求正文、请求头或凭据；reviewer 只能读，不能导出。

## 45. 数据库迁移与回滚

### 45.1 现有迁移机制

必须按现有 `db` 包的规则落地，不引入第二套迁移工具：

- 文件：`db/migrations/NNNN_slug.sql`，`NNNN` 连续、只追加；
- `db.Open` 在 schema advisory lock 下按版本顺序执行；
- 每个文件在**独立事务**中执行，并写 `schema_migrations(version,name,checksum)`；
- 已应用文件的 checksum 不可变；改动会被启动检查拒绝；
- 没有 down migration；回滚靠“向前修复 + 旧版本兼容 + 功能开关”，不是删列。

当前最新版本是 `0052_asset_geoip.sql`；远程执行相关迁移到
`0051_local_worker_reservation.sql`。远程执行从 `0042` 开始，`0048`/`0049`
已被用户管理和账号迁移占用。迁移编号只表示顺序，不预占；实施前如果仓库又
新增迁移，从当时的 `max(version)+1` 整体顺延，禁止插入已用编号。

### 45.2 迁移文件顺序

| 文件 | 内容 | 是否阻塞旧版本 |
| --- | --- | --- |
| `0042_remote_runners.sql` | 19 节的 `runners`（含 `execution_mode/build_channel/os_build`）、`runner_enrollments`、`runner_certificates`、`runner_reachability`、`runner_quotas`、`runner_control_outbox`、`audit_events`；`tasks.runner_id/runner_bound_at/egress_runner_id/egress_runner_bound_at/scope_revision/scope_frozen_at/execution_state/required_capabilities` | 否，全部新增/nullable |
| `0043_company_authorizations.sql` | `company_authorizations` 及索引 | 否 |
| `0044_runner_company_binding.sql` | `tasks.runner_id/egress_runner_id` 与 `runners(id,company_id)` 的复合外键，强制任务只能绑定同公司节点 | 否 |
| `0045_runner_enrollment_integrity.sql` | enrollment token hash 唯一/格式校验、证书 fingerprint 唯一、证书有效期约束、入网必须有证书元数据 | 否 |
| `0046_runner_runtime.sql` | runner 运行时状态、心跳/容量字段及对应索引 | 否 |
| `0047_egress_reservations.sql` | `runner_egress_reservations`：token hash、scope 快照、revision、TTL、并发上限、状态 | 否 |
| `0048_user_management.sql` | 用户管理（仓库既有迁移，不属于远程执行） | 否 |
| `0049_auth_users_cutover.sql` | 账号体系切换（仓库既有迁移，不属于远程执行） | 否 |
| `0050_worker_bridge.sql` | reservation 上的 `worker_proxy_url` / `worker_socks5_url`，保存 worker 返回的 per-task bridge 端点 | 否 |
| `0051_local_worker_reservation.sql` | `worker_runner_id` 允许 NULL，表示 panel 本地 worker；刷新 worker/tunnel 不能相同的约束 | 否 |
| `0052_asset_geoip.sql` | 资产 GeoIP 国家字段与索引（与远程执行无关） | 否 |

后续迁移从 `0053` 开始。设计稿中曾经规划的 `0044_remote_evidence.sql`、
`0045_secret_leases.sql`、`0046_runner_rbac.sql` 尚未创建，编号已被上述实际
迁移占用，落地时必须重新排号，不能复用。

`0042` 先建 `runners`，再 `ALTER TABLE tasks`，保证外键可解析。不要把这些表拆到
多个互相依赖的文件里；一个事务失败时只回滚该文件，前面的版本保留。

### 45.3 关键 DDL

`0042` 的 `runners/enrollments/certificates/reachability/quotas/control_outbox/
audit_events/tasks` 以 19 节为准。补充约束：

```sql
ALTER TABLE runners
    ADD CONSTRAINT runners_capacity_ck CHECK (capacity BETWEEN 1 AND 64);
ALTER TABLE runners
    ADD CONSTRAINT runners_labels_object_ck CHECK (jsonb_typeof(labels) = 'object');
ALTER TABLE runners
    ADD CONSTRAINT runners_capabilities_array_ck CHECK (jsonb_typeof(capabilities) = 'array');
ALTER TABLE runners
    ADD CONSTRAINT runners_mode_backend_ck CHECK (
        (execution_mode = 'tunnel' AND backend = '')
        OR (execution_mode = 'worker' AND backend IN ('', 'docker', 'kubernetes'))
    );
ALTER TABLE runners
    ADD CONSTRAINT runners_legacy_tunnel_ck
    CHECK (build_channel = 'modern' OR execution_mode = 'tunnel');
ALTER TABLE runners
    ADD CONSTRAINT runners_id_company_uq UNIQUE (id, company_id);

-- capacity 的单位随 execution_mode 变化；配额表必须能表达 tunnel 的流上限。
ALTER TABLE runner_quotas
    ADD CONSTRAINT runner_quotas_tunnel_ck CHECK (
        max_proxy_streams IS NULL OR max_proxy_streams >= 1
    );
ALTER TABLE runner_quotas
    ADD CONSTRAINT runner_quotas_stream_task_ck CHECK (
        max_streams_per_task BETWEEN 1 AND 64
    );

CREATE UNIQUE INDEX uq_runners_company_name
    ON runners (company_id, lower(name))
    WHERE status <> 'revoked';

CREATE UNIQUE INDEX uq_runner_enrollments_token
    ON runner_enrollments (token_hash);

CREATE INDEX idx_runner_enrollments_live
    ON runner_enrollments (expires_at)
    WHERE used_at IS NULL;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_remote_company_ck
    CHECK ((runner_id IS NULL AND egress_runner_id IS NULL) OR company_id IS NOT NULL);
ALTER TABLE tasks
    ADD CONSTRAINT tasks_runner_company_fk
    FOREIGN KEY (runner_id, company_id) REFERENCES runners(id, company_id);
ALTER TABLE tasks
    ADD CONSTRAINT tasks_egress_runner_company_fk
    FOREIGN KEY (egress_runner_id, company_id) REFERENCES runners(id, company_id);
ALTER TABLE tasks
    ADD CONSTRAINT tasks_runner_not_egress_ck
    CHECK (runner_id IS NULL OR egress_runner_id IS NULL OR runner_id <> egress_runner_id);

CREATE OR REPLACE FUNCTION tasks_validate_runner_modes() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    mode text;
BEGIN
    IF NEW.runner_id IS NOT NULL THEN
        SELECT execution_mode INTO mode FROM runners WHERE id = NEW.runner_id;
        IF mode IS DISTINCT FROM 'worker' THEN
            RAISE EXCEPTION 'tasks.runner_id must reference a worker runner'
                USING ERRCODE = '23514';
        END IF;
    END IF;
    IF NEW.egress_runner_id IS NOT NULL THEN
        SELECT execution_mode INTO mode FROM runners WHERE id = NEW.egress_runner_id;
        IF mode IS DISTINCT FROM 'tunnel' THEN
            RAISE EXCEPTION 'tasks.egress_runner_id must reference a tunnel runner'
                USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER tasks_runner_modes_trg
BEFORE INSERT OR UPDATE OF runner_id, egress_runner_id ON tasks
FOR EACH ROW EXECUTE FUNCTION tasks_validate_runner_modes();
```

`tasks_runner_company_fk` 和 `tasks_egress_runner_company_fk` 保证公司一致；
触发器保证 `runner_id` 只能是 worker、`egress_runner_id` 只能是 tunnel。服务层
仍要在 `assigned` 前检查，但数据库不会接受绕过服务层的错误绑定。

`0044_remote_evidence.sql`：

```sql
CREATE TABLE evidence_blobs (
    sha256      TEXT PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    size        BIGINT NOT NULL CHECK (size >= 0),
    media_type  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);

CREATE TABLE evidence_blob_locations (
    sha256        TEXT NOT NULL REFERENCES evidence_blobs(sha256) ON DELETE CASCADE,
    location_kind TEXT NOT NULL CHECK (location_kind IN ('panel','agent')),
    company_id    BIGINT REFERENCES companies(id) ON DELETE RESTRICT,
    runner_id     UUID REFERENCES runners(id) ON DELETE RESTRICT,
    path          TEXT NOT NULL CHECK (path <> ''),
    verified_at   TIMESTAMPTZ,
    last_seen_at  TIMESTAMPTZ,
    deleted_at    TIMESTAMPTZ,
    CHECK (
        (location_kind = 'panel' AND company_id IS NULL AND runner_id IS NULL)
        OR (location_kind = 'agent' AND company_id IS NOT NULL AND runner_id IS NOT NULL)
    ),
    FOREIGN KEY (runner_id, company_id) REFERENCES runners(id, company_id)
);
CREATE UNIQUE INDEX uq_evidence_blob_location
    ON evidence_blob_locations (
        sha256, location_kind, COALESCE(company_id, 0),
        COALESCE(runner_id, '00000000-0000-0000-0000-000000000000'::uuid), path
    );
CREATE INDEX idx_evidence_blob_locations_sha
    ON evidence_blob_locations (sha256, last_seen_at DESC)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_evidence_blob_locations_company
    ON evidence_blob_locations (company_id, last_seen_at DESC)
    WHERE company_id IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE evidence_manifests (
    id             UUID PRIMARY KEY,
    task_id        BIGINT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    source_id      TEXT NOT NULL,
    capture_source TEXT NOT NULL CHECK (capture_source IN ('worker','panel')),
    runner_id      UUID REFERENCES runners(id) ON DELETE RESTRICT,
    sequence       BIGINT NOT NULL CHECK (sequence > 0),
    prev_hash      TEXT NOT NULL DEFAULT '',
    manifest_hash  TEXT NOT NULL,
    signature      TEXT NOT NULL,
    signature_alg  TEXT NOT NULL DEFAULT 'ECDSA-P256-SHA256',
    received_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (task_id, source_id, sequence),
    CHECK (
        (capture_source = 'worker' AND runner_id IS NOT NULL)
        OR (capture_source = 'panel' AND runner_id IS NULL)
    )
);
CREATE INDEX idx_evidence_manifests_task
    ON evidence_manifests (task_id, sequence DESC);

CREATE OR REPLACE FUNCTION evidence_manifests_validate_runner() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    task_runner UUID;
    task_company BIGINT;
BEGIN
    SELECT t.runner_id, t.company_id INTO task_runner, task_company
      FROM tasks t WHERE t.id = NEW.task_id;
    IF NEW.capture_source = 'worker' THEN
        IF NEW.runner_id IS NULL OR NEW.runner_id IS DISTINCT FROM task_runner THEN
            RAISE EXCEPTION 'worker evidence runner must match task.runner_id'
                USING ERRCODE = '23514';
        END IF;
        IF NOT EXISTS (
            SELECT 1 FROM runners r
             WHERE r.id = NEW.runner_id AND r.company_id = task_company
        ) THEN
            RAISE EXCEPTION 'worker evidence runner is not in task company'
                USING ERRCODE = '23514';
        END IF;
    ELSIF NEW.runner_id IS NOT NULL THEN
        RAISE EXCEPTION 'panel evidence must not set runner_id'
            USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER evidence_manifests_runner_trg
    BEFORE INSERT OR UPDATE OF task_id, capture_source, runner_id
    ON evidence_manifests
    FOR EACH ROW EXECUTE FUNCTION evidence_manifests_validate_runner();

CREATE TABLE evidence_snapshot_map (
    manifest_id   UUID NOT NULL REFERENCES evidence_manifests(id) ON DELETE RESTRICT,
    item_sha256   TEXT NOT NULL REFERENCES evidence_blobs(sha256),
    snapshot_id   TEXT NOT NULL REFERENCES traffic_evidence_snapshots(id),
    PRIMARY KEY (manifest_id, item_sha256)
);

ALTER TABLE traffic_evidence_snapshots
    ADD COLUMN task_id BIGINT REFERENCES tasks(id) ON DELETE SET NULL;
ALTER TABLE traffic_evidence_snapshots
    ADD COLUMN runner_id UUID REFERENCES runners(id) ON DELETE SET NULL;
ALTER TABLE traffic_evidence_snapshots
    ADD COLUMN origin TEXT NOT NULL DEFAULT 'panel';
ALTER TABLE traffic_evidence_snapshots
    ADD CONSTRAINT traffic_evidence_origin_ck CHECK (origin IN ('panel','agent'));
ALTER TABLE traffic_evidence_snapshots
    ADD COLUMN manifest_id UUID REFERENCES evidence_manifests(id) ON DELETE SET NULL;
CREATE INDEX idx_traffic_evidence_task
    ON traffic_evidence_snapshots (task_id, captured_at DESC)
    WHERE task_id IS NOT NULL;
```

`0045_secret_leases.sql`：

```sql
CREATE TABLE secret_leases (
    id          UUID PRIMARY KEY,
    task_id     BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    runner_id   UUID REFERENCES runners(id) ON DELETE RESTRICT,
    execution_plane TEXT NOT NULL CHECK (execution_plane IN ('panel','runner')),
    secret_ids  JSONB NOT NULL,
    issued_at   TIMESTAMPTZ NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    CHECK (expires_at > issued_at),
    CHECK (
        (execution_plane = 'panel' AND runner_id IS NULL)
        OR (execution_plane = 'runner' AND runner_id IS NOT NULL)
    )
);

-- secret_leases_validate_runner() 和 secret_leases_runner_trg 见 29.5；
-- 0045 迁移必须一并创建，不能只建表。

CREATE INDEX idx_secret_leases_task ON secret_leases (task_id, expires_at DESC);
CREATE INDEX idx_secret_leases_live ON secret_leases (expires_at)
    WHERE revoked_at IS NULL;
```

`0046_runner_rbac.sql`：

```sql
CREATE TABLE user_roles (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    role    TEXT NOT NULL CHECK (role IN ('admin','operator','reviewer','viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_company_access (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    company_id BIGINT NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('admin','operator','reviewer','viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, company_id)
);

-- 首个本地用户/break-glass 账户成为 admin；已有部署由运维显式补角色。
INSERT INTO user_roles (user_id, role)
SELECT id, 'admin' FROM users
WHERE is_break_glass = true
ON CONFLICT (user_id) DO NOTHING;
```

19 节里的 `user_company_access` 与本段一致；以本段为迁移落地版本。

### 45.4 约束、索引与锁

- `tasks` 可能很大。`ADD COLUMN ... DEFAULT` 在 PostgreSQL 11+ 是元数据操作，
  但带 `CHECK` 的 `ALTER TABLE` 会扫描全表。对 `execution_state`：
  1. 先加 nullable 列；
  2. 分批回填 `unbound`；
  3. 加 `CHECK ... NOT VALID`；
  4. `VALIDATE CONSTRAINT` 放到低峰期。
- `CREATE INDEX` 在迁移事务内会持写锁。`tasks` 超过约 50 万行时，把索引放到
  维护窗口；不要在本项目里直接写 `CREATE INDEX CONCURRENTLY`，因为当前
  migration runner 每文件包事务，`CONCURRENTLY` 会失败。
- `traffic_evidence_snapshots` 只加 nullable 列，不重写表；旧查询不受影响。
- `evidence_*`、`secret_leases`、`runner_*` 都是新表，不阻塞现有业务。
- 所有新增外键都明确 `ON DELETE` 行为：审计/证据不因删任务而丢历史，工作区/临时
  数据才允许级联；需要保留历史的用 `SET NULL`/`RESTRICT`，不要依赖默认行为。

### 45.5 回填与兼容

- 旧任务 `runner_id` 保持 `NULL`，`execution_state='unbound'`；执行时走现有
  单 runner/本地路径。`egress_runner_id` 为新列，旧任务保持 `NULL`。
- 旧 `traffic_evidence_snapshots` 的 `origin` 回填为 `panel`；`task_id/runner_id`
  允许为空，UI 按“历史证据”展示。
- `runner_certificates` 从空开始；已存在的单 runner 部署不需要伪造证书。
- `audit_events` 从空开始，不尝试从 `server_logs` 反向生成审计。
- `user_company_access` 为空时，P1 只有全局 admin 可操作；不要默认把所有用户
  变成 admin。
- `runners.execution_mode` 对旧部署默认 `worker`；旧 runner 没有 enroll 记录时
  不自动变成 tunnel。
- `runners.build_channel` 对旧部署和现有 Linux runner 默认 `modern`，
  `os_build` 为空；不根据 `platform` 猜测通道。`legacy` 只允许 `tunnel`，
  回填时若发现 `legacy + worker` 直接迁移失败，不做静默降级。
- `task_scope_egress.kind='cidr'` 的现有数据必须先校验为合法 CIDR；`0024` 里有
  把裸 `asset.ip` 直接写成 `cidr` 的路径，升级时要规范化为 `/32`，否则新
  `netpolicy` 会把任务判为 `scope_empty`/非法。
- 现有 `DB.DeleteTask` 和归档清理路径是硬删除；有 `evidence_manifests` 的远程
  任务会被 `ON DELETE RESTRICT` 拒绝。P1 必须增加软删除/归档路径，或先显式
  归档证据再 purge；不能把现有硬删除直接用到远程任务。
- `runner_reachability` 是新表，不需要回填；旧 runner 没有域名探活记录时按
  `unverified` 展示，不能拿 `declared` 网段冒充已覆盖。

### 45.6 回滚策略

采用 expand/contract，而不是 down migration：

1. **发布前**：迁移只加表、加 nullable 列、加索引；旧二进制仍可启动。
2. **功能开关**：`SUNCROW_REMOTE_AGENTS=0` 时读写路径不碰新表；旧
   `SUNCROW_RUNNER_URL` 路径保留。
3. **回滚**：部署上一版二进制即可；新表/新列留着不用的成本可接受。
4. **修复**：迁移失败时不要手改 `schema_migrations`；新增 `0047_...` 向前修复。
5. **收缩**：至少跨一个发布周期后，才允许删除废弃列/表；删除前确认没有
   finding、报告、审计引用。

禁止的操作：

- 修改已发布的 migration 文件；
- 在回滚脚本里 `DROP TABLE runners` / `DROP COLUMN runner_id`；
- 用 `TRUNCATE` 清理 evidence/audit 来“回滚”；
- 让旧二进制因为新列 `NOT NULL` 而无法插入。

### 45.7 迁移后验证

```sql
SELECT version, name, checksum FROM schema_migrations ORDER BY version;

SELECT count(*) FROM tasks WHERE execution_state = 'unbound';
SELECT count(*) FROM tasks WHERE runner_id IS NOT NULL AND runner_id NOT IN (SELECT id FROM runners);
SELECT count(*) FROM tasks WHERE egress_runner_id IS NOT NULL AND egress_runner_id NOT IN (SELECT id FROM runners);
SELECT count(*) FROM tasks t
JOIN runners r ON r.id = t.runner_id
WHERE t.runner_id IS NOT NULL AND r.execution_mode <> 'worker';
SELECT count(*) FROM tasks t
JOIN runners r ON r.id = t.egress_runner_id
WHERE t.egress_runner_id IS NOT NULL AND r.execution_mode <> 'tunnel';
SELECT count(*) FROM tasks
WHERE runner_id IS NOT NULL AND egress_runner_id IS NOT NULL
  AND runner_id = egress_runner_id;
SELECT count(*) FROM runners
WHERE build_channel NOT IN ('modern','legacy');
SELECT count(*) FROM runners
WHERE build_channel = 'legacy' AND execution_mode <> 'tunnel';
SELECT count(*) FROM runner_quotas q
JOIN runners r ON r.id = q.runner_id
WHERE (r.execution_mode = 'worker' AND (q.max_tasks IS NULL OR q.max_tasks < r.capacity))
   OR (r.execution_mode = 'tunnel' AND (q.max_proxy_streams IS NULL OR q.max_proxy_streams < r.capacity))
   OR q.max_streams_per_task > q.max_proxy_streams;
SELECT count(*) FROM runner_reachability
WHERE kind NOT IN ('cidr','domain')
   OR (kind = 'cidr' AND (cidr IS NULL OR port <> 0))
   OR (kind = 'domain' AND (cidr IS NOT NULL OR source <> 'probe' OR port NOT BETWEEN 1 AND 65535));

SELECT runner_id, seq, count(*)
FROM runner_control_outbox
GROUP BY runner_id, seq
HAVING count(*) > 1;

SELECT count(*) FROM evidence_snapshot_map m
LEFT JOIN evidence_blobs b ON b.sha256 = m.item_sha256
WHERE b.sha256 IS NULL;

SELECT count(*) FROM evidence_snapshot_map m
JOIN evidence_manifests em ON em.id = m.manifest_id
JOIN traffic_evidence_snapshots s ON s.id = m.snapshot_id
WHERE s.task_id IS NOT NULL AND em.task_id <> s.task_id;

SELECT count(*) FROM evidence_blob_locations l
LEFT JOIN evidence_blobs b ON b.sha256 = l.sha256
WHERE b.sha256 IS NULL;

SELECT count(*) FROM evidence_blobs b
WHERE b.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM evidence_blob_locations l
       WHERE l.sha256 = b.sha256 AND l.deleted_at IS NULL
  );

SELECT count(*) FROM evidence_manifests m
JOIN tasks t ON t.id = m.task_id
WHERE (m.capture_source = 'worker' AND m.runner_id IS DISTINCT FROM t.runner_id)
   OR (m.capture_source = 'panel' AND m.runner_id IS NOT NULL);

SELECT sha256, location_kind, COALESCE(company_id, 0), COALESCE(runner_id, '00000000-0000-0000-0000-000000000000'::uuid), path, count(*)
FROM evidence_blob_locations
GROUP BY 1,2,3,4,5
HAVING count(*) > 1;

SELECT count(*) FROM traffic_evidence_snapshots WHERE origin NOT IN ('panel','agent');
SELECT count(*) FROM task_scope_egress
WHERE kind = 'cidr' AND value !~ '^[0-9a-fA-F:.]+/[0-9]{1,3}$';
```

预期：无孤儿外键、无 worker/tunnel 错绑、无同一 runner 双绑、无 legacy
worker、无重复 `(runner_id,seq)`、无悬空或跨任务 evidence mapping、无缺失
location 的 blob、无 worker/panel 证据归属错配、`origin` 只有 `panel/agent`，
且没有裸 IP 冒充 CIDR。正则只是筛查，最终以 `inet` 解析为准。

### 45.8 迁移测试

- 从 `0041` 的数据库快照升级到 `0052`，再重复 `Open` 两次，确认幂等。
- 用旧二进制连接新库，确认启动、任务、证据查询不受影响。
- 故意改一个已应用 migration 的 checksum，确认启动拒绝且不继续执行。
- 在 `0042` 中途注入失败，确认只回滚该文件，`0041` 仍在。
- 在 `tasks` 50 万行、`traffic_evidence_snapshots` 100 万行的数据集上测锁时间。
- Windows PostgreSQL 客户端不是目标；迁移只在 panel 侧执行。
- 插入 panel 本地 secret lease（`runner_id NULL`）和 remote lease（`runner_id`
  非空）各一条，确认 check 约束、GC 和吊销都工作。
- 插入 `runner_reachability` 的 cidr（port=0）和同域名不同端口的两条 domain
  记录，确认 GIST/域名索引和 coverage 查询都能命中，443 探活不会被 445 探活
  覆盖；`declared` 域名和 `port=0` 的 domain 必须被约束拒绝。
- 同一个 sha256 在 panel 和两个 agent 上各插一条 `evidence_blob_locations`，
  确认三条 location 共存、不会互相覆盖；删除其中一个 agent location 不影响
  其他副本和 finding 绑定。
- 插入 worker manifest 时 runner 与 `tasks.runner_id` 不一致必须失败；panel
  manifest 带 runner_id 也必须失败；删除仍被 evidence 引用的 task 必须被
  `ON DELETE RESTRICT` 拒绝，不能级联丢证据。

## 46. P1 实施拆解与依赖顺序

### 46.1 假设与产能

- 3 名后端/全栈 + 1 名前端 + 1 名测试/安全，按 8–9 周排（含缓冲）；
- 2 人投入约 12–13 周；1 人投入不建议，P1 会被 TaskFS、tunnel 和 Windows
  验收拖成串行；
- P1 含 worker/tunnel 双模式、Windows 单 exe tunnel（modern/legacy 双通道）、
  TaskFS；不含
  capture/browser/MCP/pivot；
- 每个任务以“可演示 + 可测试 + 有审计”为完成，不以“代码合并”为完成。

### 46.2 依赖图

```text
P1-01 协议 spike
  └─ P1-02 link 包/帧
       └─ P1-03 身份/CA/enroll
            └─ P1-04 link server
                 └─ P1-05 link client
                      └─ P1-06 HTTP-over-stream
                           ├─ P1-09 router
                           │    └─ P1-10 绑定/prepare
                           │         └─ P1-11 exec 幂等
                           │              └─ P1-13 重连/reconcile
                           ├─ P1-14 TaskFS agent
                           │    └─ P1-15 TaskFS panel
                           ├─ P1-12 控制 outbox
                           └─ P1-18 tunnel proxy 流
                                └─ P1-19 EgressConnector
                                     ├─ P1-20 双绑定/egress 生命周期
                                     └─ P1-21 Windows 单 exe

P1-07 DB 迁移
  └─ P1-08 proxy API
       ├─ P1-16 授权
       ├─ P1-17 RBAC
       ├─ P1-22 企业 UI
       └─ P1-23 全局 UI

全部 -> P1-24 preflight -> P1-25 观测/P1-26 secret -> P1-27 测试 -> P1-28 发布
```

### 46.3 任务清单

| ID | 工作项 | 依赖 | 人日 | 完成标准 |
| --- | --- | --- | --- | --- |
| P1-01 | link 协议 spike：mTLS + 101 + yamux + HTTP-over-stream（不 fork chisel） | — | 3 | 两进程传 1 GB 文件不 OOM；Nginx 101 通过；断线可重连 |
| P1-02 | `link` 包：帧、前导、版本、golden fixture、fuzz | P1-01 | 3 | 截断/超长/跳号测试通过；协议 fixture 入库 |
| P1-03 | 身份：CA、CSR、enroll、证书表、token 哈希 | P1-02 | 5 | token 重放/过期/错配拒绝；证书可轮换/吊销 |
| P1-04 | link server：upgrade、会话表、epoch、心跳、限额 | P1-03 | 5 | 新 epoch 接管旧会话；max streams 生效 |
| P1-05 | link client：enroll 后连接、退避、控制流、状态文件 | P1-03 | 5 | 断网 5 分钟恢复；重启 epoch 递增 |
| P1-06 | HTTP-over-stream：listener/dialer、session token、超时 | P1-04/05 | 4 | `sandbox.Client` 无改动调用 health/exec |
| P1-07 | 迁移 0042–0046 + 迁移测试 | — | 3 | 0041→0046 幂等；旧二进制可启动 |
| P1-08 | proxy API：创建/token/approve/drain/revoke/audit | P1-07 | 4 | API 测试覆盖状态机；token 只显示一次 |
| P1-09 | Router：按 `tasks.runner_id` 选 client、缓存、健康/可达性聚合 | P1-06/08 | 4 | 两公司两 agent 不串；离线/目标不可达原因可见 |
| P1-10 | 绑定/prepare：调度、容量、reachability、`execution_state`、错误原因 | P1-09 | 5 | 无 runner/目标不可达不启动；prepare 拒绝有 code |
| P1-11 | exec 幂等：`exec_id`、结果缓存、spool、重放 | P1-10 | 4 | 同 exec_id 不跑第二次；断线结果可回传 |
| P1-12 | 控制 outbox：seq、ack、重放、snapshot、scope_update/drain/revoke/kill/delete | P1-08/10 | 4 | 已实现 seq/ack/重放/分片 snapshot 与旧 agent 兼容 |
| P1-13 | 重连/reconcile：接管容器、暂停/恢复、needs_attention | P1-11/12 | 5 | agent 崩溃重启接管；不可重试不自动重跑 |
| P1-14 | TaskFS agent：根约束、stat/list/read/write/rename/delete、配额 | P1-06 | 6 | 路径穿越/UNC/ADS/符号链接测试通过 |
| P1-15 | TaskFS panel：接口、远端 adapter、filetools/上传/下载/截图 | P1-14 | 5 | Bash 与文件工具同一工作区；不再写 panel |
| P1-16 | 授权：`company_authorizations`、检查、API、审计 | P1-08 | 3 | 缺失/过期/撤销拒绝启动 |
| P1-17 | 最小 RBAC：当前登录账户映射 admin；落 `user_roles/user_company_access` | P1-08 | 4 | 特权 API 需 admin；公司级登录未启用时明确降级 |
| P1-18 | tunnel `proxy` 流：HTTP CONNECT/SOCKS5 解析、`netpolicy` 抽取、scope/DNS/端口校验、审计、TTL/并发 | P1-06/12 | 5 | 越界/loopback/metadata 被拒绝；HTTP CONNECT 与 SOCKS5 通过；worker/tunnel 共用同一 `netpolicy`；capacity 按流计数 |
| P1-19 | panel EgressConnector + worker upstream：任务鉴权、worker `egress` 流、HTTP CONNECT/明文 HTTP（含 WebSocket 握手）/SOCKS5 解析、proxy 流、连接审计（正文采集留 P2） | P1-18 | 6 | panel 本地 worker 和远程 worker 都能经 tunnel 访问目标；明文 HTTP 代理请求和 WebSocket 握手可用；task 直连被 worker 网络策略阻断；不经 connector 的直连被阻断 |
| P1-20 | 双绑定与 egress 生命周期：`egress_runner_id`、prepare/release、断线暂停 | P1-10/19 | 3 | worker/tunnel 同公司；断线 15 秒暂停；重连恢复 |
| P1-21 | Windows 单 exe：Service/ACL/status/doctor tunnel、modern/legacy 双通道、无 Docker、升级回滚 | P1-05/19 | 6 | Server 2016+（modern）和 2012 R2/2008 R2 SP1（legacy）只装 exe 可上线；doctor 不检查 Docker；legacy 补丁集有明确维护人 |
| P1-22 | 企业代理 UI：卡片摘要、代理节点 Sheet、类型向导、网络覆盖 | P1-08/16/18 | 6 | 44.12 的 1–5 通过 |
| P1-23 | 全局代理 UI：侧边栏“内网代理”分组、`/proxy/nodes` 节点列表与访问审计 Tab、`/proxy/coverage`、过滤/排水/审计入口 | P1-08/22 | 3 | 跨公司视图、网络覆盖矩阵与卡片数字一致；44.12 的 6–15 通过 |
| P1-24 | 任务 preflight：worker/tunnel 可用性、能力、授权、协议、目标可达 | P1-10/21/22 | 3 | 无 tunnel/协议不支持/目标不可达不启动 |
| P1-25 | 审计/观测/最小保留：audit_events、跨节点访问审计、proxy 指标、日志、告警、GC | P1-08/17 | 4 | 注册/批准/连接/分配/排水/吊销可查；访问审计可按公司/任务/时间/结果查询，代理拒绝可追踪 |
| P1-26 | secret lease：panel 本地直注 / 远程混合加密、env/文件注入、吊销、脱敏 | P1-08/10 | 4 | panel 本地和 remote lease 都能签发/吊销；值不落 agent 磁盘/日志/证据；任务结束即失效 |
| P1-27 | 测试矩阵：两公司、worker/tunnel、断线、重复 exec、scope、Windows 双通道、安全 | 全部 | 6 | 24 节 18 条全部通过或有明确豁免 |
| P1-28 | 发布/文档：feature flag、迁移指南、临时节点 runbook、签名产物 | P1-27 | 3 | 可回滚发布；值班能完成安装、排空、吊销和清理 |

合计约 121 人日；3 人并行约 8 周，含评审和缓冲约 8–9 周。Windows 双通道和
reachability 现场验证若需要独立环境，按 +3–5 人日重估。

P1-23 的 3 人日按“复用 P1-22 的 `NetworkCoverageMatrix` 和节点表组件”估算；如果实现时
没有先抽组件、两个页面各写一套，按 +2–3 人日重估。

### 46.4 周排期

| 周 | 主线 | 并行 |
| --- | --- | --- |
| W1 | P1-01/02/03/07 | 迁移评审、UI 线框 |
| W2 | P1-04/05/06/08 | Windows tunnel 预研、legacy toolchain 与老系统 VM |
| W3 | P1-09/10/11/16 | 企业 UI 骨架 |
| W4 | P1-12/13/14/17/18 | Windows Service/ACL 预研、legacy proxy 冒烟 |
| W5 | P1-15/19/20/21/26 | preflight、审计 |
| W6 | P1-22/23/24/25 | 安全测试、混沌测试 |
| W7 | P1-27/28 | 发布演练、回滚演练 |
| W8–9 | 缓冲 | 只修 P1 阻塞缺陷，不加新功能 |

### 46.5 P1 退出标准

必须同时满足：

1. 两公司、worker/tunnel，任务不串公司；A 的任务不会落到 B。
2. worker 或 tunnel 断线 15 秒内任务暂停，panel 不发生未授权本地执行。
3. 重连后 worker 接管同一容器，tunnel 恢复 egress reservation；重复 `exec_id`
   返回同一结果。
4. scope 收窄通过控制消息生效，不依赖下一次 exec。
5. 文件工具与 Bash 看到同一工作区；远端不再写 panel 的 `TaskDir`。
6. 授权缺失/过期/撤销时任务拒绝启动。
7. Windows Server 2016+（modern）和 Server 2012 R2/2008 R2 SP1（legacy）都只装
   一个 exe，无 Docker/WSL2/Python，完成 enroll、上线、egress、断线重连和
   服务重启。
8. panel 本地 worker 和远程 Linux worker 都能通过 Windows tunnel 访问目标；
   远程 worker 经 `egress` 流到 panel connector，HTTP CONNECT、明文 HTTP 代理
   请求和 SOCKS5 生效，越界目标被拒绝并审计。
9. 面板和 agent 都没有向目标网络新增入站编排端口。
10. 审计能回答“谁在什么时候批准/分配/收窄/吊销了什么”，以及 tunnel 拒绝了
    哪条目标连接。
11. 回滚到上一版二进制后，旧任务和旧证据仍可读。
12. 临时节点完成一次 `enroll → approve → drain → revoke → purge`，主机上不残留
    证书、任务数据、proxy 连接或容器。
13. UDP/raw SYN/BIND/PCAP 任务在 preflight 或 tunnel 侧被拒绝，不静默降级。

### 46.6 P1 明确不做

- 运行中任务迁移/改派（P1 仅允许 prepare 失败且未 dispatch 的重新排队）；
- Kubernetes backend 的 P1 验收（代码路径可保留，但不进入 P1 退出标准）；
- 浏览器、MCP、PCAP、pivot；
- Windows native worker / PowerShell/AD 本机执行；
- 完全隔离网络的 store-and-forward；
- 多租户、子公司、项目/评估实体；
- 自动升级和自动扩缩容；
- 公网暴露面板。

这些不是“以后顺手做”，而是有独立前置条件的 P2/P3，不能混进 P1 验收。

## 47. 待确认项的默认假设与变更边界

25 节的问题中，第 1、4 项已确认；其余四项不阻塞 P1 开工。以下是默认假设；业务方
确认相反时，只改对应边界，不推翻 link、任务绑定、scope 和执行点证据模型。

### 47.0 这一节到底在说什么

47 节不是让你现在做六个技术选型，而是把六个“如果不知道答案，设计就会卡住”
的业务问题逐个收敛成可执行边界。第 1、4 项已经确认，其余四项先写成**默认答案**：

- 先按默认答案把 P1 设计完，不因为等答案停工；
- 以后业务方说“不是这样”，只改对应的边界，不推翻整个方案；
- 每个默认答案都写清楚“答反了要改哪里”，避免实现到一半才发现前提不成立。

六个问题可以归成四类：

| 类别 | 问题 | 本质 |
| --- | --- | --- |
| 总部连通 | 1（已确认） | 能部署 agent，即允许出站到 panel |
| 目标可达 | 3 | agent 所在主机能否路由到目标网段 |
| 谁来用 | 2 | 只有总部操作，还是子公司的人也要登录 |
| 执行环境与证据 | 4、5、6 | Windows 上跑什么、证据能不能出公司网络 |

默认假设不是事实，也不是替业务方做决定；它只是“没有新信息时，工程上先按这个做”。

| # | 问题 | 结论/默认假设 | 如果相反，改哪里 |
| --- | --- | --- | --- |
| 1 | 测试窗口主机与总部连通（已确认） | IT 能在这台主机上部署 agent，即视为允许出站连接 panel 的 `8443`。不要求常驻 agent，不默认使用 DMZ relay | 无需改；若 `doctor` 实测失败，按部署/网络故障处理，不新增产品分支 |
| 2 | 公司接口人是否登录 | 默认不登录；P1 只有总部单账户 admin | 35/43/44 的 RBAC；启用 `user_company_access` 和公司级登录 |
| 3 | 是否有完全隔离网段 | 默认没有“连 IT 提供的机器都无法到达”的网段；P1 要求实时 link | 37.2 store-and-forward 升级为 P1 阻塞项；完全隔离的公司在 UI 标为“仅离线导入”，不进入实时调度 |
| 4 | Windows 最低版本/运行方式（已确认） | Windows Server 2008 R2 SP1+ x64（含 Core）/ Windows 10/11 21H2+，P1 只做 `tunnel`；每台一个 exe，无 Docker/WSL2/Python；2016+ 用 modern，2012 R2/2012/2008 R2 用 legacy；x86 不支持 | 18.1/18.4/34.3；若要求 Windows 本机执行，走 P3 native，不是改 tunnel；若现场出现 x86 或 2003，单独立项，不塞进 legacy |
| 5 | 是否需要 Windows worker | 默认不需要；Linux worker/panel local worker 执行工具，Windows 只提供 egress | 18.7/28；需要 PowerShell/.NET/AD 时新增 P3 native 模式，独立沙箱/ACL/验收 |
| 6 | 证据是否集中总部 | 默认集中到 panel，按公司保留期；支持后续“数据不出网” | 13/31/36；若默认不集中，P1 只能存 manifest+摘要，证据 UI 需单独降级 |

### 47.1 默认假设的验收含义

- 假设 1 已确认：能部署 agent 即视为 panel 出站已开通；实际连通由 `doctor`
  校验。失败时按部署/网络故障处理，不启动任务，不退回本地执行。
- 假设 2 不成立：P1 的 RBAC 不能只做全局角色，必须把公司级授权和登录一起验收；
  P1-17 从 4 人日增加到约 8 人日。
- 假设 3 不成立：该公司的任务不能进入 P1 实时调度；UI 必须显示“离线导入”
  而不是一直排队。
- 假设 4 已确认到 Server 2008 R2 SP1；若现场出现 x86、Server 2003 或
  Server 2008（非 R2），不纳入 P1 支持矩阵，必须单独立项评估运行库、签名和
  安全边界。如果业务要求 Windows 本机执行 PowerShell/AD，不能只改验收，必须
  增加 P3 native 模式；P1 的 tunnel 仍只做 egress。
- `legacy` 不是“交叉编译通过就算支持”。Go 1.20 已 EOL，2008 R2/2012 R2 的
  真机/VM、SHA-2 签名和补丁维护人必须作为独立发布门禁；如果拿不到环境或没有
  维护人，P1 只能对外声明 `modern`，`legacy` 单独立项，不能把未验收的 exe
  发给客户。这也意味着“任意 Windows Server”在产品文案里必须写成“受支持矩阵
  内的 Windows Server”，不能无限承诺。
- 假设 5 不成立：Windows native 执行是独立沙箱、独立工具链、独立证据模型，
  不得复用 Linux worker 的验收结论。
- 假设 6 不成立：证据链仍可验签，但 blob 留在 agent；同一 blob 可以在多个
  agent 上有副本，panel 只能展示摘要和 location，finding 绑定需要
  “证据可用性”状态，不能假装 blob 已入库。

### 47.2 现在只剩两个业务问题

第 1、4 项已确认，不再占用决策；下面两项直接决定 P1 边界：

- **2. 子公司的人要不要自己登录 Suncrow？**
   - A. 不要，只有总部操作（默认）；
   - B. 要，子公司接口人也要看任务/证据。

- **6. 证据能不能集中到总部？**
   - A. 能，HTTP 正文、截图、PCAP 存 panel（默认）；
   - B. 不能，原始证据必须留在公司网络，只允许摘要/哈希出网。

如果 2、6 都选 A，P1 按当前设计直接开工。选 B 时，按 47 节表格改对应章节，
不需要重写 link、任务绑定和 scope 模型。

默认答案对应约 121 人日；2 选 B 时 P1-17 约 +4 人日；6 选 B 时证据集中相关的
存储、保留和回取 UI 需单独估算，121 人日不再是最终承诺。

### 47.3 设计冻结检查表

开工前逐项打勾：

- [ ] 单租户、复用 `companies`、任务为唯一工作单元；
- [ ] 一个 agent 一个公司；一个任务绑定至多一个 worker 和至多一个 tunnel；
- [ ] 能部署 agent 即视为 panel 出站已开通；`doctor` 实测失败按部署故障处理；
- [ ] 测试窗口 agent 有 enroll → approve → drain → revoke → purge 流程；
- [ ] agent 只出站，mTLS + yamux，不开入站；
- [ ] Linux/Windows 都是一等公民；Windows P1 是单 exe tunnel，modern/legacy
      每台只装一个，无 Docker；legacy 有真机/VM 和补丁维护人，否则不对外声明；
- [ ] scope 在 worker、panel connector 和 tunnel 多层强制；证据按执行模式设计，
      P1 只验连接审计，P2 再验正文；
- [ ] TaskFS 是 P1 前置，不允许文件工具静默写 panel；
- [ ] 授权与 scope 分离，任务启动检查授权；
- [ ] 企业页唯一组织入口，`/proxy/nodes` 和 `/proxy/coverage` 只做跨公司运维；
- [ ] 迁移可回滚，旧二进制可启动；
- [ ] P1 退出标准可测试、可演示、可审计。

## 48. 隧道项目借鉴与不采用理由

`chisel`、`gost`、`Stowaway` 都解决“把流量从 A 送到 B”，但都不解决 Suncrow
需要的身份、公司隔离、任务绑定、scope、证据和审计。结论：**P0 可以用它们做
连通性验证，产品底座不引入。**

### 48.1 评估维度

| 维度 | 要求 |
| --- | --- |
| 反连/NAT | agent 主动出站，目标网络不开入站 |
| 多路复用 | 一条连接承载 exec、文件、日志、证据、tunnel proxy，不建大量端口 |
| 身份 | 每 agent 独立证书，可批准/吊销/轮换 |
| 调度语义 | 任务绑定公司/worker/tunnel，断线暂停不迁移 |
| scope | 执行点强制，目标 CIDR/域名白名单 |
| 证据 | 采集点、哈希、签名、重放保护 |
| 运维 | Linux/Windows 单文件、服务化、可观测 |
| 合规 | 许可证与 AGPL-3.0 分发方式兼容 |

### 48.2 chisel

**优点**

- Go 单文件，部署简单；
- HTTP/WebSocket 反连、连接重试和单文件部署成熟；但内部用 SSH 做会话和
  通道复用，不是 yamux，不能把它的复用层直接搬过来；
- 反向隧道/端口转发成熟，适合 P0 快速验证 panel → agent → 内网目标；
- 代码量相对小，容易读懂。

**不足**

- 它是通用隧道，不含 agent 注册、批准、吊销、证书生命周期；
- 没有公司/任务/scope 语义，无法阻止 A 公司任务打到 B 公司；
- 没有证据采集、manifest、finding 绑定；
- 没有任务粘住、断线暂停、exec 幂等、控制 outbox。

**用法**：只在 P0 手工验证“公司防火墙是否允许反连、HTTP `101`/代理穿透是否
可用”。chisel 内部不是 yamux，不能用它证明 yamux 能过代理；yamux 和
HTTP-over-stream 由 P1-01 的两进程 spike 验证。不把 chisel 二进制、配置或
管理面带进产品。

### 48.3 gost

**优点**

- 协议和代理形态非常全（HTTP/SOCKS/端口转发/链式代理等）；
- 适合做网络路径和代理能力的参考实现；
- 运维人员熟悉，排障资料多。

**不足**

- 功能面太大，配置和攻击面都大；
- 不是为“受控执行节点”设计，缺少 agent 身份和任务语义；
- 把 gost 当底座会把“任意代理”能力暴露给模型/操作员，违背最小权限；
- 版本/插件/配置组合多，难以做固定安全基线。

**用法**：借鉴链式代理、上游代理、健康检查的思路；不把 gost 作为默认
agent 运行时或对外功能。

### 48.4 Stowaway

**优点**

- 明确为渗透场景设计，多级节点、管理端/代理端模型值得参考；
- 对“操作员如何管理多个跳板/节点”有产品化启发；
- 反连和节点拓扑的思路和本方案一致。

**不足**

- 项目较老，维护活跃度、依赖安全、Windows 支持都需要重新验证；
- 它的目标偏“通用渗透 C2/隧道”，不是“公司隔离 + 任务 + 证据”；
- 直接嵌入会把它的协议、权限模型和 UI 带进来，和 Suncrow 的企业/任务模型冲突；
- 许可证是 MIT，和 AGPL-3.0 分发方式兼容；但仍不直接复用其协议/UI，因为权限
  和任务模型不匹配，且老代码的依赖安全需要重新验证。

**用法**：借鉴节点树、层级管理和操作员视图；不直接复用代码或协议。

### 48.5 本方案实际借鉴了什么

| 借鉴点 | 来源 | 在 Suncrow 的落地 |
| --- | --- | --- |
| yamux 多路复用 | HashiCorp yamux，不来自 chisel | `link` 包直接使用 yamux |
| HTTP/1.1 `101` 升级与代理穿透 | chisel | `https-upgrade` 传输，关闭响应缓冲，明确超时 |
| 反连 + 重连退避 | chisel/Stowaway | agent 只出站，1s–60s 退避 |
| 单文件 agent | chisel | Linux/Windows 静态二进制 |
| 多级节点/拓扑 | Stowaway | 多 agent、标签、pivot（P3） |
| 链式/上游代理、SOCKS5 边界 | gost | P1 单跳 HTTP CONNECT/明文 HTTP/SOCKS5；P3 才做链式上游 |

没有借鉴的：任意端口转发、任意协议代理、通用 C2 指令、节点自升级、无审计的
交互式 shell。这些都不符合“任务范围内执行”的边界。

### 48.6 如果一定要接 chisel/gost

只允许两种方式：

1. **P0 验证**：临时手工启动，不进入发布物，不接面板 API；
2. **外部运维工具**：由网络/运维团队在公司侧维护，Suncrow 只把它当成一条
   已存在的 L4 路径，不读取其配置、不依赖其 API。

禁止：把 chisel/gost 作为 `suncrow-runner` 的子进程、把它的监听端口暴露给
任务容器、让模型通过工具启动任意隧道。那会把 scope 和审计绕过去。

### 48.7 实施基座与模块边界

结论：**基座是 Suncrow 现有 runner，不是 chisel/gost/Stowaway。**

| 层 | 基座/新包 | 处理方式 |
| --- | --- | --- |
| CLI 与服务 | `cmd/suncrow-runner` | 在现有 `main.go` 增加 `link`/`tunnel` 分支；保留现有 HTTP runner 启动方式 |
| 面板客户端 | `sandbox/client.go` | 增加 `NewClientWithDialer`，把 `http.Transport.DialContext` 指向 link stream；现有 `Exec/FS/Fetch` 调用不改 |
| runner HTTP API | `sandbox/runner.go` | 业务 handler 原样保留；link 只替换传输，不复制一套 exec/fs 协议 |
| link 协议 | 新 `link/` | mTLS、`101` 升级、yamux、control/http/proxy 流、golden fixture、fuzz |
| agent 连接循环 | 新 `agent/link/` | 连接、epoch、心跳、重连退避、spool 回放；只依赖 `link/`，不依赖 Docker |
| tunnel 数据面 | 新 `agent/tunnel/` | HTTP CONNECT/SOCKS5 解析、DNS pin、端口/scope 校验、连接审计；不 import `agent` 工具层 |
| panel 出口 | `server/egress_connector.go`（package server） | EgressConnector、任务鉴权、worker `egress` 流、proxy 流；HTTP(S) 正文采集在 P2 |
| scope 判定 | `sandbox/policy.go` → 新 `netpolicy/` | 抽出 CIDR/域名/禁止地址判定，worker 和 tunnel 共用一份，禁止复制两套规则 |
| Windows 兼容 | 新 `internal/wincompat/` | Service、ACL、named pipe、legacy 降级；业务代码不感知通道 |
| 迁移 | `db/migrations/0042...` | 复用现有迁移机制，不引入第二套 schema 工具 |

依赖边界：

- 只新增 `github.com/hashicorp/yamux`（MPL-2.0，作为 Go module 依赖，不 vendor）；
- TLS、HTTP、证书、DNS 用标准库和已有 `golang.org/x/crypto`；
- 不引入 SSH 传输、不引入 gost 的配置/插件引擎、不引入 Stowaway 的协议或 UI；
- `link` 不 import `sandbox` 的 Docker/Kubernetes 实现；`agent/tunnel` 只 import
  `link`、`netpolicy` 和标准库，保证 Windows legacy 构建不带 Docker 依赖。

代码归属原则：**能复用现有 handler 就不重写；能抽公共判定就不复制；只有传输、
身份、scope、证据这四类语义必须新写。**

### 48.8 为什么不直接 fork chisel

| 维度 | chisel | 本方案 |
| --- | --- | --- |
| 传输 | HTTP/WebSocket + SSH | mTLS + HTTP/1.1 `101` + yamux |
| 身份 | SSH key/password/fingerprint | 每 agent 独立 X.509、CSR、CA、吊销 |
| 多路复用 | `x/crypto/ssh` channel | yamux stream |
| 控制面 | CLI/server 配置 | 面板注册、批准、调度、control outbox |
| scope | 端口转发规则 | 任务绑定 CIDR/域名/端口，worker/tunnel 双层执行 |
| 证据 | 无 | manifest、正文采集、连接审计 |
| 改造代价 | 要么保留 SSH 再叠一套身份，要么拆掉 SSH 重写复用层 | P1-01..06 约 25 人日，复用现有 HTTP handler |

chisel 的 SSH 层是它的核心，不是可替换的小模块。直接 fork 后要么保留 SSH
身份体系（和我们的 CA/吊销/任务绑定冲突），要么拆掉 SSH（等于重写 link），
两条路都不比自研省。gost 的代理/配置面更大，Stowaway 的协议和 UI 与任务模型
更远。因此三者都只做参考，不做底座。

### 48.9 最终决策

- 基座是 Suncrow 现有 `suncrow-runner`、`sandbox.Client` 和 runner HTTP API；
- 传输层使用 `hashicorp/yamux`，协议、身份、调度、scope、证据由 Suncrow 自己实现；
- tunnel 数据面使用自有 `proxy` 流和 panel `EgressConnector`，不把 chisel/gost
  的配置面或监听面暴露给任务；
- 不 fork、不 vendor chisel/gost/Stowaway；
- P0 只用手工 chisel 验证网络路径，P1 直接落 41 节的 link；
- 任何引入第三方隧道代码的提议，都必须重新过 48.1 的评估和许可证评审。

## 49. 结论与下一步

### 49.1 结论

方案可行，且不需要引入“项目/子公司/租户”模型：

- 公司继续用 `companies`，任务用 `company_id + runner_id + egress_runner_id`；
- 任务增加 `egress_runner_id`；`runner_id` 是执行 worker，`egress_runner_id`
  是 tunnel；
- 实施基座是 Suncrow 现有 runner + `hashicorp/yamux`；chisel/gost/Stowaway
  只做 P0 验证和设计参考，不 fork、不作为产品底座；
- agent 只出站，mTLS + yamux；Linux/Windows 都是单文件，Windows P1 只做 tunnel；
- 任务启动后粘住 worker/tunnel，断线暂停、不迁移、不本地降级；
- scope 在 worker、panel EgressConnector 和 tunnel policy 多层执行；远程 worker
  经 `egress` 流到 panel connector，不要求公司网络再开一个入站端口；
- worker 模式正文在 worker 采集；tunnel 模式正文在 panel EgressConnector 采集
  （P2），tunnel agent 只记连接元数据；P1 只验收连接审计；
- 企业页是唯一组织入口，`/proxy/nodes` 和 `/proxy/coverage` 只做跨公司运维；
- TaskFS 是 P1 前置，不能允许文件工具写 panel、Bash 写 agent。

### 49.2 最大的五个风险

1. **TaskFS 工作量被低估。** 它不是一个文件下载接口，而是文件工具、Bash、上传、
   下载、截图共用的工作区语义；P1 必须留足测试时间。
2. **Windows 不是“编译通过”就算支持。** 单 exe、Service、ACL、named pipe、
   `proxy` 流、scope 拒绝和断线重连都要在真实 Windows Server 验收。
3. **scope 更新链路不能只靠下一次 exec。** 控制 outbox/ack 是 P0 级语义，不是优化。
4. **授权记录不能省。** 去掉项目层后，`company_authorizations` 是合规依据；
   没有它，scope 会被误当成授权。
5. **tunnel 不是执行点，能力必须显式降级。** Windows tunnel 没有 Bash、TaskFS、
   browser/MCP、raw SYN/UDP/PCAP；UI 要隐藏或报 `missing_capability`，不能偷偷
   回 panel 执行。

### 49.3 下一步

1. 业务方确认 47.2 的两个开放问题（第 2、6 项）；第 1、4 项已确认，其余默认
   假设无异议即可。
2. 冻结 41 节协议和 43 节 API；先写 golden fixture 和 fake agent。
3. 按 46 节启动 P1-01/02/03/07 四条并行线：
   - link spike；
   - link 包/帧；
   - 身份/CA/enroll；
   - 迁移与 runner 注册表。
4. P1-01 通过后再写生产 link server/client；不要先写 UI。
5. P1-27 的 18 条验收全部通过后，才允许把远端 agent 接入真实公司网络。

## 50. 实施难度评估

### 50.1 总评

**整体难度：7/10（中高），不是算法难题，是集成和安全正确性难题。**

这套方案没有需要研究的新算法，绝大多数组件都有成熟做法；真正难的是把
“身份、任务绑定、scope、证据、Windows 单文件、断线恢复”同时做对，并且任何
一个环节都不能绕过。工作量约 121 人日，3 人并行 8–9 周；2 人约 12–13 周；
1 人不建议。

### 50.2 分项难度

| 模块 | 难度 | 人日 | 难点 | 能否换人 |
| --- | --- | --- | --- | --- |
| `link` + 身份 + Router/绑定/exec/控制/重连 | 8/10 | 51 | 101 后切换、半关闭、背压、流上限、重连/epoch、证书生命周期、调度一致性 | 难，需 1 名主程 |
| TaskFS 与文件工具改造 | 8/10 | 11 | 路径穿越、UNC/ADS、符号链接、配额、并发写、Windows 路径 | 难，必须专人 |
| tunnel proxy + EgressConnector + egress 流 + 双绑定 | 7/10 | 14 | 协议边界、DNS pin、禁止地址、TTL/并发、远程 worker 桥、直连阻断、证据来源不混用 | 可，但需网络基础 |
| Windows 单 exe / Service / ACL / legacy | 7/10 | 6 | 无 PowerShell、服务账户、named pipe、2008 R2 真机 | 难，需 Windows 经验 |
| DB 迁移/触发器/回滚 | 4/10 | 3 | expand/contract、复合外键、模式触发器 | 可 |
| 授权/RBAC/UI/网络覆盖 | 4/10 | 19 | 状态多、错误原因要可执行，但不涉及底层协议 | 可并行 |
| 观测/审计/secret/安全测试 | 6/10 | 8 | 证据链、脱敏、拒绝可追踪、绕过测试 | 可 |
| 测试矩阵与发布/回滚 | 5/10 | 9 | 18 条 P1 验收、双通道、临时节点清理 | 可 |

人日与 46.3 的 28 个任务一一对应，合计 121 人日；没有把同一任务重复计入
多个模块。

### 50.3 真正的五个高风险

1. **TaskFS 是最大不确定性。** 现有 `sandbox.Client` 只有 Health/Exec/Kill/Delete，
   没有 FS/Fetch；`agent/filetools.go` 仍是本地 `fs.FS` 语义。把文件工具、Bash、
   上传下载、截图统一到远端工作区，既要改接口，又要保留现有安全测试，最容易
   低估。
2. **Windows legacy 不是“交叉编译通过”。** 2008 R2/2012 R2 需要真机或虚拟机，
   验证 Service、ACL、named pipe、SHA-2 签名和 proxy；GitHub 托管 runner 不提供
   这些系统。Go 1.20 补丁集还需要明确维护人。
3. **证据来源容易混。** tunnel 的连接审计不能冒充 HTTP 正文证据；SOCKS5 任务
   只能标“无正文证据”。这条如果实现时图省事，报告可信度会直接崩。
4. **link 的边界条件比正常路径难。** Nginx/Envoy 的 101、缓冲、空闲超时、半关闭、
   yamux 流上限、重连后的 epoch 和 exec 幂等，都是“demo 能跑、生产会坏”的点。
5. **scope 多层执行容易做成多套规则。** worker、panel EgressConnector 和 tunnel
   必须共用 `netpolicy`；否则一处修了 CIDR/域名判定，另一处仍有漏洞。worker
   网络策略还必须阻断 task 直连，不能只靠 `HTTP_PROXY` 环境变量。

### 50.4 工期置信度

| 范围 | 估计 | 波动 | 说明 |
| --- | --- | --- | --- |
| link + 身份 + Router/控制/重连 | 51 人日 | ±20% | 成熟技术，但边界条件多，主程不可替换 |
| TaskFS + 文件工具改造 | 11 人日 | ±30% | 取决于现有文件工具耦合程度 |
| tunnel + connector + egress 流 + 双绑定 | 14 人日 | ±25% | 协议边界、远程 worker 桥和直连阻断是重点 |
| Windows modern + legacy | 6 人日 | ±50% | modern 较稳，legacy 取决于老系统环境 |
| DB/API/UI/授权/观测 | 30 人日 | ±25% | 可并行，但 UI 状态多 |
| 测试矩阵/发布/回滚 | 9 人日 | ±25% | 双通道会拉长验收 |
| 总计 | 121 人日 | 111–136 | 46.3 的 121 人日落在中位 |

“3 人 8–9 周”成立的前提是：1 名主程长期投入 link/tunnel，1 名后端负责 TaskFS/
DB/API，1 名全栈/测试负责 UI、Windows 验收和安全测试；不是 3 个人都能随时互换。

### 50.5 什么时候应该停下来

以下任一条件不成立，就不应该继续加功能，而是先解决它：

1. P1-01 不能在 Nginx/Envoy 后稳定完成 101、1 GB 传输、半关闭和断线重连；
2. P1-14 的路径穿越、UNC/ADS、符号链接、并发写测试不能全绿；
3. P1-19 不能证明“worker 不经 connector 就无法直连目标”；
4. P1-21 没有 2012 R2/2008 R2 真机或虚拟机，且没有 legacy 补丁维护人；
5. 授权、scope、审计三者仍有一处只靠 UI 或“约定”而不是代码强制。

这五条是 P1 的“不可降级项”。功能可以砍，scope 和审计不能降级；证据能力在 P2
单独验收。Windows 老系统
可以单独立项，但不能假装支持。

## 51. Agent 回连代理（SOCKS5 / HTTP CONNECT）

状态：已实现（2026-12-18）。本节约束 `enroll`、`link`/`run` 和
`install-service` 的出站链路；不改变 tunnel/egress 数据面。modern/legacy、
Linux/Windows 与面板安装命令/UI 已接入；真实 Windows 服务经企业代理的端到端
验收仍按 51.9 待补。

### 51.1 背景与目标

内网/子公司主机的出站常被 FortiGate 等设备拦截：只允许经企业代理出网、只放行
80/443，或对未知目的地址直接拒绝。现有 agent 的 `enroll` 与 `link` 都直连
panel agent-link 地址（默认 `:8443`），此前只能由操作员在目标主机旁手搭 SSH
隧道临时把端口转出去，存在以下问题：

- 每台主机/每次重装都要人工隧道，无法形成标准安装流程；
- SSH 进程、登录凭据和端口转发需要额外保活与清理，重启后失效；
- enroll 与长期 link 重连的出口不一致，难以排查；
- 多子公司、多台主机时没有可审计的统一配置入口。

本设计让 agent 自己在建连前完成企业代理握手，enroll 和 link 复用同一份代理
配置，目标主机无需任何入站端口，也无需操作员搭 SSH 隧道。

### 51.2 目标与非目标

目标：

- modern 与 legacy 通道、Linux 与 Windows、`enroll` 与 `link`（含自动重连）
  一致支持；
- 支持现场最常见的两类出站代理：SOCKS5（无认证/用户名密码）与 HTTP CONNECT
  （Basic 认证，明文 HTTP 代理或 HTTPS 代理）；
- 代理配置可只对当前命令生效，也可显式持久化供服务重启后使用；
- 配置错误、认证失败、代理拒绝、TLS pin 失败等错误可诊断且不泄露凭据。

非目标（v1）：

- NTLM / Kerberos / Negotiate 认证代理、WPAD/PAC 自动发现；
- 多级代理链、按目标分流（NO_PROXY 规则）、UDP/ICMP；
- 用代理承载任务数据面。task 的 HTTP CONNECT / SOCKS5 出站继续走既有
  `sandbox` / `egress` 策略，不读取本节的回连代理；
- 绕过 TLS 透明解密（SSL Inspection）。代理只建立 TCP 隧道，不终止 TLS。

### 51.3 与 SSH 隧道及部署方式的比较

| 现场条件 | 推荐方式 | 说明 |
| --- | --- | --- |
| 有 SOCKS5 或 HTTP 代理出口 | 本节的 Agent 回连代理 | 无需跳板机和隧道进程；enroll 与 link 一致；服务场景显式持久化 |
| 只放行 80/443，无代理 | Panel agent-link 以 L4 TLS 透传方式暴露在 443 | Nginx `stream`/HAProxy/负载均衡只转发 TCP，不终止 TLS；mTLS 与 CA pin 原样生效 |
| 无代理且不能开 443，但有 DMZ 跳板机 | gost/chisel 等轻量 relay | 仅备选；多一跳和一份运维组件 |
| 临时排障 | SSH 隧道 | 仅应急；不作为标准交付路径 |

补充：

- 回连的 TLS 信任锚是私有 Agent CA + `--ca-fingerprint`，不依赖公网域名或证书。
  Panel 网页自身的 HTTPS/ACME 证书是另一套：如因 HTTP-01 需要隧道，改用
  DNS-01 更简单。
- 若 FortiGate 启用了 SSL Inspection（透明解密），mTLS 会在中间被终止，任何
  代理/隧道都无效；必须把 agent-link 目的地址/证书加入 bypass 白名单，或改走
  不经解密的路径。这是网络策略问题，不是 agent 能绕过的。
- 代理只用于 Agent → Panel 的控制链路。若目标主机连 Panel 网页下载入口也不可达，
  应使用分步方式由操作员复制可执行文件；agent 的 `--proxy` 不代理 curl /
  Invoke-WebRequest 的二进制下载步骤。

### 51.4 配置项、优先级与持久化

| 项 | 取值 | 说明 |
| --- | --- | --- |
| `--proxy <url>` | `socks5://`、`socks5h://`、`http://`、`https://` 或 `direct` | 作用于当前命令的 enroll/link |
| `SUNCROW_CONNECT_PROXY` | 同上 | 专用环境变量；不读取 `HTTPS_PROXY` / `ALL_PROXY` |
| `agent.json.connect_proxy` | 规范化后的 URL，省略表示直连 | 持久化值，仅由 `--persist-proxy` 写入 |
| `--persist-proxy` | 布尔开关 | 显式把生效值写入 `agent.json`，或配合 `--proxy direct` 清除 |

优先级（从高到低）：`--proxy` → `SUNCROW_CONNECT_PROXY` →
`agent.json.connect_proxy` → 直连。不自动读取通用 `HTTPS_PROXY` / `ALL_PROXY` /
`NO_PROXY`，避免主机上为其他工具设置的环境变量在升级后意外改变现有 agent 的
回连路径（回归风险）。

`--proxy direct` 仅本次强制直连，即使存在环境变量或持久化值；
`--proxy direct --persist-proxy` 同时删除持久化的 `connect_proxy`。只有
`--persist-proxy` 出现在命令行时才写盘；否则任何命令都不修改 `agent.json`
的代理字段。`--persist-proxy` 必须伴随生效的 `--proxy` 或
`SUNCROW_CONNECT_PROXY` 值（含 `direct`）；两者都为空时直接报参数错误，不能
理解为“清除”。

持久化是显式可选项：

- 前台 `enroll --run`（或 `link`）带 `--proxy URL` 但不带 `--persist-proxy`
  时，代理只用于当前进程的 enroll 和同一进程启动的 link；退出/重启后恢复直连；
- 加 `--persist-proxy` 后，把规范化 URL 写入 `<data-dir>/agent.json` 的
  `connect_proxy`，之后不带参数的 `link`/服务启动会自动读取；
- 服务安装（systemd unit / Windows 服务）不把代理 URL 写入 `ExecStart` 或服务
  命令行：Linux unit 可能全局可读，Windows 服务参数也可见。`install-service`
  需要服务使用代理时，要求代理已持久化或同时传 `--proxy ... --persist-proxy`
  写入 `agent.json`；只传 `--proxy` 而未持久化时直接报错，避免运维误以为服务
  重启后仍走代理；
- 持久化的代理 URL 明文存放在 `agent.json`，依赖既有数据目录权限（Linux 目录
  `0700`/文件 `0600`；Windows ACL 仅 SYSTEM/Administrators）。不能接受明文
  落盘时使用环境变量或前台 `--proxy`，或改用无认证代理/IP 白名单；
- panel 的数据库、节点 DTO、审计、Hello/Welcome/心跳均不保存或上报该 URL。

### 51.5 支持的代理协议与 URL 语法

| scheme | 代理握手 | 认证 | 默认端口 | DNS |
| --- | --- | --- | --- | --- |
| `socks5://`、`socks5h://` | SOCKS5 `CONNECT`（命令 `0x01`） | 无认证或 RFC 1929 用户名/密码 | 1080 | 域名在代理解析（等价 socks5h） |
| `http://` | `CONNECT host:port HTTP/1.1` | 可选 Basic（`Proxy-Authorization`） | 80 | 域名在代理解析 |
| `https://` | 先与代理做 TLS，再发 `CONNECT` | 可选 Basic | 443 | 域名在代理解析 |
| `direct`（及 `none`/`off`） | 无 | — | — | 本地解析 |

URL 语法：`scheme://[user[:password]@]host[:port]`；`host` 为域名或带方括号的
IPv6。拒绝 path、query、fragment；userinfo 中特殊字符必须 URL 编码（如 `@`、
`:`、`/`、`#`）。用户名/密码经 URL 解码后用于代理认证；长度须满足对应协议上限
（RFC 1929 各 1–255 字节；Basic 拒绝控制字符）。不支持 SOCKS5 GSSAPI、`BIND`、
`UDP ASSOCIATE`，不支持 SOCKS4、NTLM/Kerberos、PAC/WPAD；未识别的 scheme 或
格式在配置解析阶段直接失败，绝不回退直连。
`https://` 代理使用主机系统信任库校验证书，不支持单独 pin 代理证书；企业自签
代理需先把其根证书安装到主机信任库。

凭据处理：

- 日志、错误信息、审计只输出脱敏形式（如 `socks5://user:***@host:1080` 或
  `http://host:8080`），不输出密码原文，也不输出 `Proxy-Authorization`；
- 命令行里的 `--proxy` 可能进入 shell history 或进程列表；能用环境变量或
  持久化文件时优先用它们，操作员需按敏感信息处理含凭据的 URL；
- 失败时按阶段报错并停止本次网络初始化：代理地址 DNS/TCP 连接失败、SOCKS5/
  CONNECT 认证失败、SOCKS5 应答码拒绝、HTTP 407、代理返回非 200、代理协议
  格式错误、到 panel 的 TLS 证书/CA pin 校验失败。不在代理失败后静默直连。

### 51.6 拨号层次与实现契约

```text
Agent
  → TCP 连接代理 host:port
  → [https 代理时：与代理做 TLS]
  → SOCKS5 CONNECT / HTTP CONNECT 到 panelHost:panelPort
  → 与 panel 做 TLS 1.3 + mTLS + CA pin（原有逻辑不变）
  → HTTP/1.1 101 Switching Protocols + suncrow-link/1 + yamux（原有逻辑不变）
```

- 在 `link` 包新增统一出站拨号器（`link/proxy.go`）：解析/规范化 URL、返回
  `DialContext(ctx, network, addr)`；仅用 Go 标准库实现，保证 legacy 的
  Go 1.20 模块无需新增 `golang.org/x/net` 依赖。`legacy/agent/link/` 保留
  逐字节镜像副本（既有 compat 测试约束）。
- `link.DialUpgradeWithDialer` / `link.HTTPClientWithDialer` 接收该拨号器；
  原 `link.DialUpgrade` / `link.HTTPClient` 保留并委托为直连。
  `DialUpgradeWithDialer` 在 TLS 握手前用拨号器建立到 `u.Host` 的 TCP 连接；
  `HTTPClientWithDialer` 的 `http.Transport` 设置 `DialContext`（`Proxy` 保持
  nil，不读取环境代理）以覆盖 enroll 请求。其余 TLS 配置、CA pin 与 HTTP
  协议不变。
- 拨号与代理握手受 `ctx` 和 `link.DefaultHandshakeTimeout`（10s）约束；握手
  完成后清除 deadline，进入原有长连接逻辑。
- SOCKS5：greeting 声明 `0x00`（无认证）及在提供 userinfo 时的 `0x02`
  （用户名/密码）；校验服务端选中的方法必须是已声明项；CONNECT 目标地址按
  目标类型发送 IPv4/IPv6/域名（长度 1–255），并读取完整应答地址后返回连接；
  非 0 应答码映射为可读错误。
- HTTP CONNECT：请求行 `CONNECT host:port HTTP/1.1`、`Host: host:port`；有
  userinfo 时发送 Basic `Proxy-Authorization`；只接受 2xx（通常 200），407
  明确提示代理认证失败；响应头后若有已缓冲字节须交还连接，不能丢数据。
- 失败不重试不同路径；`Run` 的既有指数退避只对同一生效配置重连。持久化配置
  本身非法属于配置错误，不应无限重连掩盖。

### 51.7 安全与权限边界

- 代理只是 TCP 载体，看不到明文；panel 仍按 41.2 校验客户端证书/URI SAN/
  serial/状态，agent 仍校验私有 CA 指纹；同一代理上的其他租户无法冒充。
- 新配置不改变 scope、授权、egress 策略或 `proxy` 流校验；回连代理不开放任何
  入站端口，Windows 仍只需出站规则。
- 代理 URL（含凭据）不进入 `agent.json` 之外的服务配置，不进入 panel DB、
  审计、心跳、节点 DTO、列表或导出；`agent.json` 受数据目录 ACL 保护。前台
  临时值只存在进程内存。
- UI 安装时填写的代理只用于生成安装命令：API 响应直接返回带代理的完整命令，
  服务端同时按 enrollment token 的 SHA-256 哈希把规范化后的代理 URL 暂存在
  panel 进程内存，TTL 与 token 相同（15 分钟），不入库、不写日志/审计。token
  成功 enroll 后删除条目；过期条目在后续读取/写入时清理。`/api/proxy/agent/install/{os}`
  短命令在二次渲染安装脚本时读取该缓存。由于缓存是单进程内存态，panel 在
  token 有效期内重启（或请求落到另一 panel 实例）会使尚未消费的短命令按直连
  渲染，此时应重新生成 token；API 响应中已返回的一键/分步完整命令不受影响。

### 51.8 CLI、安装流程与 UI 契约

```bash
# 前台临时使用 SOCKS5，不写盘
sudo ./suncrow-runner enroll \
  --panel https://suncrow.hq.example:8443 \
  --ca-fingerprint sha256:... --token "<token>" \
  --proxy 'socks5://ops:secret@10.0.0.10:1080'

# HTTP CONNECT，并显式持久化供服务重启后自动重连
sudo ./suncrow-runner enroll ... \
  --proxy 'http://ops:secret@proxy.corp.example:8080' --persist-proxy --run=false
sudo ./suncrow-runner install-service --data-dir /var/lib/suncrow/agent
sudo systemctl restart suncrow-agent
```

- `enroll`、`link`/`run`、`install-service` 都接受 `--proxy` 与
  `--persist-proxy`；`install-service` 的规则见 51.4。legacy agent 参数与语义
  完全一致（`execution-mode=tunnel`、`build-channel=legacy`）。
- 面板安装命令生成器（`server/proxy_enrollment_commands.go`）把代理作为可选
  输入：
  - 未填代理：所有命令与现状完全一致（直连），保持向后兼容；
  - 填写代理：前台分步命令的 enroll/run 步骤追加 `--proxy '<url>'`（不持久化）；
    服务安装类命令（一键脚本/分步安装 enroll 步骤）追加
    `--proxy '<url>' --persist-proxy`，保证服务重启后仍可回连；
  - 代理 URL 分别按 POSIX shell / PowerShell 规则转义，防止命令注入；不在
    日志、审计或错误中回显凭据；
  - 命令里的代理只对 agent 的 enroll/link 生效，脚本中的二进制下载命令不自动
    带代理；下载也不可达时使用分步/手工复制二进制。
- UI 安装 Dialog 增加可选“回连代理”输入（默认留空=直连），带格式提示与
  支持协议说明；点击 Apply 后重新请求 token API 并刷新命令；空值时命令不追加
  任何代理参数，与现状完全一致。输入框内容不回填、不持久化到浏览器本地存储，
  关闭 Dialog 即清除。
- API（已实现）：`POST /api/proxy/nodes/{id}/enrollment-token` 可选 JSON
  `{"proxy_url":"..."}`；服务端先校验/规范化，再生成 token 和命令；非法值
  400，不能签发半成品 token；空值或 `direct`/`none`/`off` 表示直连。响应保持
  `Cache-Control: no-store`。

### 51.9 验收与测试矩阵

单测：

- URL 解析/规范化/脱敏：各 scheme、默认端口、IPv6、userinfo 转义、非法
  path/query/fragment、未知 scheme、控制字符；
- 假 SOCKS5 服务：无认证、用户名密码成功/失败、服务端选择未提供方法、IPv4/
  IPv6/域名目标、各 REP 错误、应答截断；
- 假 HTTP/HTTPS CONNECT 服务：200、407、403/502、Basic 头正确、响应后附着
  字节不丢、代理 TLS 校验；
- 经代理的 `DialUpgrade` + mTLS/CA pin：正确 CA 成功，错误 pin 失败；错误 pin
  不得被误报成代理错误；
- 优先级：CLI > `SUNCROW_CONNECT_PROXY` > `agent.json.connect_proxy` > 直连；
  `direct` 覆盖；`--persist-proxy` 写入/清除；不带 `--persist-proxy` 不改文件；
  `install-service --proxy` 未持久化时报错；已持久化后服务 `link` 自动读取；
- 安全：日志/错误不含密码和 `Proxy-Authorization`；未配置代理时行为与原实现
  完全一致（回归测试）。

当前自动化已覆盖：URL 解析/规范化/脱敏（含 IPv6、非法 path/query/fragment、
未知 scheme、控制字符）、SOCKS5 无认证/用户名密码成功与失败/服务端选择未提供
方法、SOCKS5 各 REP 错误/截断应答/IPv6 目标、HTTP CONNECT 无认证/Basic 成功与
407/403/502/响应后附着字节、HTTPS 代理 TLS 校验（测试注入 CA，生产使用系统
信任库）、经代理的 `DialUpgrade` + mTLS/CA pin 与错误 pin、经代理的完整
`Enroll`（含 HTTP CONNECT 与持久化开关）、错误信息不泄露凭据、CLI/持久化
优先级与 `agent.json` 写入/清除、安装命令生成与 shell/PowerShell 转义、panel
内存缓存 TTL/并发、`POST /api/proxy/nodes/{id}/enrollment-token` 的非法代理
返回 400 且不创建 token / direct 与空值不加 `--proxy` / 有效代理写入命令与
内存缓存且数据库只存 token 哈希、`install-service` 拒绝未持久化的 `--proxy`、
拒绝无代理的 `--persist-proxy`、非法代理不写 `agent.json` 或 systemd unit。

真实面板端到端（2026-12-18，Kali 隔离临时面板与临时数据库）：modern Linux
agent 经带认证 SOCKS5 完成 enroll → 批准 → online → 重启后经持久化代理重连；
legacy Linux agent 经 HTTP CONNECT Basic 完成同流程；未加 `--persist-proxy` 时
enroll 后重启 `link` 回到直连；错误凭据、关闭的代理端口、非法 scheme 均明确
失败且不直连；代理端口不可达时 `link` 持续重试且不绕过代理上线。仍待现场
验收：真实 Windows Server 服务经企业代理上线，以及真实企业代理/防火墙（如
FortiGate 强制代理、自签 HTTPS 代理 CA 装入系统信任库）场景。

集成/验收（Kali 真 panel，后续补真实 Windows）：

- 分别经 SOCKS5（含认证）与 HTTP CONNECT（Basic）完成 modern Linux agent 的
  enroll → 批准 → online → 断线自动重连；legacy 构建同流程通过；已完成
  （2026-12-18）；
- 错误凭据、错误代理端口、错误 scheme 分别得到明确错误且不直连；断开代理
  后 agent 不绕过代理直连；已完成（2026-12-18，以关闭端口模拟代理不可达）；
- `--persist-proxy` 后重启服务（systemd/Windows Service）仍经代理上线；不带
  持久化时重启后回到直连；Linux 进程级重启已完成，真实 systemd/Windows
  Service 待现场验收；
- 现有不经代理的 enroll/link/egress 测试全部保持通过；已通过。

### 51.10 代码落点与实施状态

1. `link/proxy.go` + 单测；复制到 `legacy/agent/link/proxy.go`；`link/tls.go`
   接入 `DialUpgradeWithDialer` / `HTTPClientWithDialer`（原函数保持兼容）；
2. `agent/linkclient`（Identity `connect_proxy`、Enroll/Run 配置解析与持久化）
   与 `cmd/suncrow-runner` CLI/服务安装；`legacy/agent` 同步；已完成；
3. `server/proxy_enrollment_commands.go` / `proxy_api.go` 可选代理参数与转义；
   已采用 panel 进程内存缓存（按 token 哈希、15 分钟 TTL、enroll 成功后删除、
   不入库），用于 `/api/proxy/agent/install/{os}` 短命令二次渲染；已完成；
4. UI 安装 Dialog 可选“回连代理”输入与重新生成命令；已完成；
5. 文档同步：42.4 参数表、44.5 安装步骤、状态文档与本节；已完成。协议边界、
   API、服务安装参数校验、Kali 真实面板端到端均已通过；真实 Windows 服务与
   真实企业代理/防火墙现场验收待补。



