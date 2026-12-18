# 内网代理落地状态（2026-12-18）

本稿描述“内网代理 / 远程 Agent”当前实现状态；协议、数据模型和验收细节以
[remote-agent.md](remote-agent.md) 为准。

## 结论

当前已经落地一个可运行的 P1 纵向切片，覆盖 Agent 入网、mTLS link、任务
preflight、worker/tunnel 双绑定、远程执行、TaskFS、受控 egress、审计和
最小 UI。它已经不是只有注册和展示页面的骨架。

但按 `remote-agent.md` 的 P1 退出标准，仍不能称为完整交付：legacy 构建链路
已在 Kali 用真实面板完成 enroll/link 验收，但真实 Windows Server（2008 R2 /
2012 R2）与真实 Docker 端到端验收仍未完成。当前状态适合内部演示和受控
试用，不应直接宣称生产级内网渗透代理。

## 已落地

- **身份与链路**：私有 ECDSA P-256 Agent CA、CSR 校验、客户端/服务端证书、
  CA 指纹固定、TLS 1.3 + mTLS、`suncrow-link/1`、yamux 多路复用。
- **入网生命周期**：一次性 `sc_enroll_` token（只存 SHA-256、15 分钟 TTL、
  单次使用）、`pending → enrolled → approved → online/offline/draining/revoked`
  状态流、心跳、断线重连、批准/拒绝/排水/吊销和审计。
- **数据模型**：`0042_remote_runners.sql` 至 `0047_egress_reservations.sql`、
  `0050_worker_bridge.sql`、`0051_local_worker_reservation.sql`、
  `0053_scope_update_state.sql`；公司授权、任务执行绑定、scope 冻结、
  egress reservation 和运行时计数。
- **任务启动**：`GET/POST /api/tasks/{id}/execution*` preflight；校验公司授权、
  任务 scope、节点能力与容量，并要求所选 tunnel 有 24 小时内新鲜
  `runner_reachability`（CIDR 同宽/更宽覆盖，domain 成功探活且解析地址符合
  12.2），写 `execution_state='assigned'` 并创建带 TTL 的 reservation；节点
  离线或 reservation 过期会把任务暂停为 `paused_runner_offline`。
- **数据面**：tunnel `proxy` 流、worker `egress` 流、panel EgressConnector、
  HTTP CONNECT/明文 HTTP/SOCKS5 TCP、panel 本地 worker `:8790` 前门、Docker
  `internal=true` 任务网络、per-task relay sidecar 和 per-task bridge 凭据。
- **实时 scope 更新**：任务 scope 新增/删除后重算有效 scope、递增 revision，
  向 worker/tunnel 下发 `scope_update`；tunnel 更新策略并关闭越界上游连接，
  worker 关闭该任务 bridge 连接；ack 返回 `applied_revision` 和
  `closed_streams`。任一侧失败时撤销 reservation、保留 runner 绑定并置为
  `paused_scope_update`，不会回退到 panel 本地直连路径。
- **控制 outbox 与快照**：panel 在 `runners.control_seq` 行锁内分配 agent 级单调
  `seq`，先写 `runner_control_outbox` 再发送；agent 持久化
  `last_control_seq`，Hello 上报 ack 水位，跳号返回
  `control_out_of_order` 且不执行，重复序号返回 `duplicate`。断线重连后
  panel 从 outbox 重放未确认消息，并用 ack 水位清理丢失的单条 ack。
  outbox 过期、序号倒挂或残留未完成快照时，panel 发送 48 KiB 分片的
  `state_snapshot`：tunnel 全量恢复活跃 reservation 并关闭越界上游，
  worker 清空不可恢复的 grant/bridge 后由 panel 重新 preflight。最后一片
  才推进 agent 水位；失败不确认，下一次连接重新生成。
- **滚动升级兼容**：新 agent 在 Hello 声明 `control_protocol=1` 并使用
  envelope；旧 agent 继续收扁平消息，panel 兼容 `ack`/`egress_ack` 两种 ack。
- **远程执行**：panel 通过已认证 link 的 `kind=8` HTTP 流调用 worker 现有
  runner API，不新增 worker 入站端口；任务按绑定路由到远程 worker 或 panel
  本地 worker。
- **TaskFS**：worker runner 新增 `fs/stat|list|read|write|mkdir`，根目录固定
  为 `<workspace-root>/<task-id>`；远端任务的 Read/Write/Edit/MultiEdit/
  LS/Glob/Grep 全部走 TaskFS。TaskFS 不可用时文件工具失败关闭，不回退 panel
  工作区；路径穿越、绝对路径、Windows ADS、逃逸符号链接和只读硬链接会被拒绝。
- **覆盖与探活**：`POST /api/proxy/reachability/probe` 通过短生命周期
  `proxy` 流做真实 TCP 探活，`GET /api/proxy/coverage` 基于 24 小时证据计算
  `covered/gap/unverified/overreach`。
- **P3-lite 多跳 pivot**：agent-to-agent TCP 链
  `panel → 入口 agent → 中间 pivot → 最终 pivot → target`。每跳使用独立 token
  文件、独立 scope、TTL 和连接上限；pivot 监听器使用 TLS 1.3 自签名证书，
  上游固定 `sha256` 指纹；协议做双向 HMAC 认证，最终解析 IP 逐跳回传并再次
  校验。非 loopback 监听要求来源 CIDR，绑定全部接口/公网地址需要显式
  `--pivot-allow-public`。入口 agent 默认让 reachability probe 走同一链，
  可用 `--pivot-probe-direct` 强制直连探活。
- **Agent 交付**：Linux/Windows 共用 `suncrow-runner` 单文件；支持
  `enroll`、`link`、`pivot-fingerprint`、`install-service`/`uninstall-service`。
  Windows modern 通道可注册为 `SuncrowAgent` 服务。额外提供独立的
  `legacy/agent` Go 1.20 模块，产物 `suncrow-runner-legacy.exe` 支持
  Server 2008 R2 SP1 / 2012 R2，仅 tunnel、无 Docker/TaskFS/pivot；
  `scripts/build-legacy-agent.sh` 输出 Windows/Linux zip，Release 工作流
  同步发布 `suncrow-legacy-*.zip`。
- **Agent 回连代理**：`enroll` / `link` / `install-service` 支持 `--proxy`
  （或专用环境变量 `SUNCROW_CONNECT_PROXY`）与可选 `--persist-proxy`，覆盖
  `socks5://`、`socks5h://`、`http://`、`https://` 及 `direct`；代理只承载
  Agent→Panel 控制链路的 TCP 隧道，TLS 1.3 + mTLS + CA pin 不变。modern 与
  legacy、Linux 与 Windows 同步实现；默认不落盘，`--persist-proxy` 才写入受
  数据目录 ACL 保护的 `agent.json.connect_proxy`；`install-service` 不把代理
  写进 systemd unit / Windows 服务命令行。面板安装 Dialog 支持可选回连代理，
  命令按 shell/PowerShell 转义；短安装脚本所需代理仅按 token 哈希缓存在
  panel 进程内存（15 分钟 TTL，enroll 成功后删除，不入库/日志/DTO）。
- **Windows 数据目录 ACL**：`enroll`、`link`、`install-service` 和 Service
  启动时自动移除继承权限，只保留 SYSTEM/Administrators 完全控制；私钥、
  pivot 证书和 token 文件不再依赖操作员手工 `icacls`。
- **UI**：侧边栏“内网代理”下提供“代理节点 / 网络覆盖”；节点页支持入网命令、
  批准、排水、吊销、审计；任务详情提供“远程出口”Tab，可执行 preflight、
  查看绑定、释放 reservation，并对已绑定任务运行“链路自检”（exec / TaskFS /
  egress 三项，可选 HTTP 探针地址）。
- **链路自检 API**：`POST /api/tasks/{id}/execution/verify`。这是操作员可见的
  远程执行入口：在绑定位置运行 `id; pwd`，经 TaskFS 写标记并在任务容器
  `/workspace` 读回，再用容器内 curl 走 worker bridge → panel connector →
  tunnel 取回 HTTP 状态；逐项返回结果并写 `proxy.exec.verify` 审计。
- **执行幂等**：`ExecRequest` 新增 `exec_id`，agent 用模型 tool-use id 作为
  稳定键；runner 按 `task + exec_id` 单飞去重，成功结果同时进内存缓存
  （15 分钟/1024 条/32 MiB）和本地 spool（7 天/256 MiB，任务删除时清理）。
  链路抖动或 agent 进程重启后，重试同一 tool call 返回原结果，不会重复执行。
  agent 的 spool 在 `<data-dir>/exec-spool`；panel 本地 runner 挂载
  `./data/exec-spool`，容器重建后仍可回放。
- **worker 重连接管**：agent 的 worker runner 在进程内只构建一次，link 重建
  不再丢弃 Docker backend、已按 label 接管的容器和 exec 缓存。panel 在
  worker attach 时先 fail-closed 暂停任务，再按原 `worker + tunnel` 组合
  异步重跑 preflight，重新校验授权/可达性/容量并签发新 token、重装 tunnel
  reservation 和 worker bridge。成功后任务保持 paused，操作员直接 resume，
  不需要重新 preflight；失败则释放新 reservation 并继续暂停。
- **本机彻底清理**：`uninstall-service --purge --yes` 和独立
  `purge --data-dir <dir> --yes` 会清理 runner 标签管理的 Docker
  容器/网络、任务工作区、egress 审计、exec spool、证书和 `agent.json`；
  拒绝删除卷根或过宽路径。

## 仍需后续

- **公司级 scope 传播**：公司 scope 编辑不会自动重写已冻结的
  `task_scope_egress`；运行中任务要由操作员显式编辑任务 scope 或重新 preflight
  才更新。当前保证的是“不静默扩大”，不是“公司一改全量实时传播”。
- **Windows legacy 真机验收**：构建、服务安装代码和 Kali 真实 enroll/link
  已完成；仍需在提权后的 Server 2008 R2 SP1 / 2012 R2 上验证服务自启、
  重启恢复、TLS 1.3 和实际 egress，并决定是否对 exe 做代码签名。
- **真实环境验收**：Docker/Kubernetes 下的 `host.docker.internal`、relay
  双网卡路由、Windows Docker Desktop 和 `socks5h` 兼容性仍需端到端验证。
  P3-lite 已完成 Linux 三跳和 Windows 双进程链路验收，但 Windows 服务安装
  仍需在提权后的真实 Windows Server 上补测。panel → link → 远程 Linux
  worker 的任务级链路已在 Kali 完成端到端验收（见下）。
- **bridge 隔离**：worker 的 per-task bridge 已要求 per-task 凭据。sidecar
  在代理字节前写 `SCB1 <token>\n`，bridge 常量时间校验后才打开 link 流；
  无凭据、错误凭据和旧客户端都会被拒绝。token 由 worker 本地 grant 解析，
  panel 请求不能覆盖，task 容器也读不到。随机宿主端口和任务网络保留为附加
  防线；宿主机 root/Docker socket 权限仍可读取 sidecar 环境变量，属于宿主
  信任边界。
- **调度边界**：一个任务只绑定一个 worker 和一个 tunnel，但 tunnel 可以从
  任务任一经授权的公司中选择；选择时要求它覆盖完整的冻结 scope，worker 再
  跟随 tunnel 公司。`tasks.company_id` 仍是任务主/归属公司，
  `tasks.egress_company_id` 记录实际出口公司，reservation 也归属出口公司。
  跨多个子公司网段时仍要求单个 tunnel 整体可达；按目标拆分多条出口链属于
  后续 pivot 自动选链，pivot 也不进入控制面 outbox。
- **P2/P3**：正文采集、worker 侧 browser/MCP/WebFetch、证书轮换、公司级
  RBAC、pivot 控制面/自动选链。

## 验证状态

- 2026-12-18 完成 Agent 回连代理：新增 `link/proxy.go`（SOCKS5/SOCKS5h +
  HTTP CONNECT Basic，纯标准库）及 legacy 镜像；`DialUpgrade`/`HTTPClient`
  接入统一拨号器；modern/legacy CLI、服务安装、`agent.json.connect_proxy`、
  面板安装命令生成、UI 安装 Dialog 与 i18n 全部接入。Kali 上
  `go test ./link ./agent/linkclient ./cmd/suncrow-runner ./server`、
  `go build ./server ./cmd/...`、Windows amd64 交叉编译、legacy
  `go test ./...` 与 Windows 构建均通过；前端 `test:i18n`、`tsc --noEmit`、
  `biome check` 与 `next build` 通过。补齐协议边界测试（SOCKS5 各 REP
  错误/截断应答/IPv6 目标、HTTP CONNECT 403/502/响应后附着字节、HTTPS 代理
  TLS 校验）、enrollment-token API 的 PG 集成测试（非法代理 400 不创建 token、
  direct/空值不加 `--proxy`、有效代理写入命令与内存缓存且数据库只存哈希）、
  `install-service` 参数校验测试（拒绝未持久化的 `--proxy`、拒绝无代理的
  `--persist-proxy`、非法代理不写 `agent.json`/systemd unit），以及
  `go test -race ./link ./agent/linkclient` 与 `go vet`。Kali 隔离临时面板
  端到端通过：modern Linux 经认证 SOCKS5、legacy Linux 经 HTTP CONNECT
  Basic 完成 enroll → 批准 → online → 重启后经持久化代理重连；不带持久化
  重启回到直连；错误凭据、关闭端口、非法 scheme 明确失败且不直连；代理
  不可达时 `link` 持续重试且不绕过代理上线。真实 Windows 服务与真实企业
  代理/防火墙现场验收待补。
- 2026-12-11 完成 legacy 通道：新增独立 `legacy/agent` Go 1.20 模块，
  `go build ./...`、`go test ./...`（含 wire 兼容、reservation 校验和
  CONNECT 转发）通过；Windows amd64 产物为 PE32+ Windows 6.1。使用 Kali
  真实面板创建 `build_channel=legacy`、`execution_mode=tunnel` 节点，旧版
  二进制完成 enroll、审批和 link，面板显示 `online`，能力为
  `["proxy","connect"]`，心跳正常。
- 2026-12-11 完成 exec 幂等与 worker 重连接管：sandbox race 测试覆盖同
  `exec_id` 单飞、成功回放、失败不缓存、TTL/容量淘汰、spool 跨进程回放与
  路径穿越拒绝；真实 PostgreSQL 测试覆盖 paused worker 任务扫描和 assigned
  过滤。`go build ./db ./server ./agent/... ./sandbox/... ./cmd/...`、
  Windows amd64 交叉编译、`go vet` 均通过。
- 2026-12-11 完成跨公司自动选链（Kali + 真实 PostgreSQL）。新增
  `db/task_execution_cross_company_test.go`：主公司无出口、子公司在授权集合内
  且 tunnel 覆盖 scope 时，preflight 选中子公司 tunnel 和同公司 worker，
  reservation 归属子公司；显式主公司 worker 不会借用子公司 tunnel；显式
  worker/tunnel 跨公司被拒绝；探活缺失时 fail closed。迁移
  `0090_task_egress_company.sql` 已通过 0023 重放测试。验证命令：
  `go test ./db -run 'TaskExecution|TaskPreflight|TaskScope|Migrations|TaskEgress' -count=1`、
  `go vet ./db ./server`。
- TaskFS 提交 `6cd4f052` 已合入 `origin/main`，包含 runner TaskFS、agent
  文件工具路由、远程 ingest 和 256 MiB/32 MiB 读写上限。
- 本轮的 reachability 硬门禁、`scope_update` 和控制 outbox 已通过 Kali 上的
  `go build ./db ./link ./agent/linkclient ./server`、目标包 `go vet`、
  `agent/linkclient` 全量测试，以及真实 PostgreSQL 上的
  `TestControlOutboxReplayAckAndExpiry` /
  `TestControlOutboxConcurrentSequenceIsUnique` /
  `TestAdvanceControlSeqOnlyMovesForward`。`state_snapshot` 的分片打包、
  缺片拒绝、原子替换和跨序号应用由
  `TestBuildSnapshotChunks*` / `TestStateSnapshot*` 覆盖，
  `go test -race ./agent/linkclient` 通过；尚未做真实 Docker tunnel +
  worker 的 60 秒越界连接验收。
- 2026-12-09 在 Kali 上做了真实 agent 往返验收：用一次性 token 完成
  enroll，离线时写入 `egress_release`，agent 上线后 panel 重放并由 agent
  ack；随后写入一条已过期的未确认控制消息并重启 agent，panel 生成
  `state_snapshot`，agent 应用 1 条 tunnel reservation（`worker_runner_id`
  为空，即 panel 本地 worker 绑定）并推进 `control.seq`，所有 outbox 行
  转为已确认。测试节点和 reservation 已清理。
- 2026-12-10 在 Kali 的隔离 Docker 网络（`172.31.0.0/24`）上完成真实三跳
  验收：入口 agent → 中间 pivot → 最终 pivot → 目标 HTTP 服务。panel
  reachability probe 返回 `reachable=true`；随后通过 panel 本地 egress 前门
  建立任务出口，HTTP 返回 200、877 字节，三跳审计均记录
  `decision=allow`、`bytes=1113` 和完整 `chain`，入口日志为
  `task egress ok route=pivot`。测试任务、节点、scope、授权和会话已清理。
- 2026-12-10 在真实 Windows 主机上用同一 `suncrow-runner.exe` 跑通双进程
  pivot：Windows 最终跳监听 `127.0.0.1:19443`，Windows 入口 agent 连接该
  监听器；panel probe 返回 `reachable=true`，任务出口返回 200、25 字节，
  两跳审计记录完整 chain 和 `bytes=290`。当前 shell 未提权，因此
  `install-service` 的服务注册/重启恢复仍需在管理员 Windows Server 上补测。
- 2026-12-11 在 Kali 上完成远程 Linux worker 执行后端验收：standalone
  `suncrow-runner` 通过宿主机 Docker socket 使用 `suncrow-worker:local`
  启动任务容器，`exec` 返回 `uid=10001(exec)`、工作目录 `/workspace` 和
  `remote-worker-ok`；TaskFS 写入的文件在同一任务容器的 `/workspace` 内可读，
  TaskFS 读回内容一致。该验收覆盖 worker 执行与 TaskFS 数据面；panel 通过
  link 调度远程 worker 的任务级端到端验收当时仍需补一轮。
- 2026-12-11 完成 panel → link → 远程 worker 的任务级端到端验收（Kali，
  `suncrow:e2e` 资源已清理）。任务 388 绑定 worker `afa1d9f5…` 与 tunnel
  `5b5c95f7…`，scope `192.168.204.131/32`；`POST
  /api/tasks/388/execution/verify` 返回 `ok=true`：
  `exec` 为 `uid=10001(exec)` + `/workspace`（278 ms），`taskfs` 写入标记并在
  容器 `/workspace` 读回（33 ms），`egress` 经隧道取回 `HTTP:200` +
  `e2e-egress-ok`（66 ms）。审计同时记录 tunnel 的
  `proxy.connect`（`purpose=task_egress`、`requested_by=worker:afa1d9f5…`），
  证明流量确实经过 worker → panel connector → tunnel，而不是容器直连。
- 2026-12-11 完成 worker bridge per-task 凭据验收（Kali，临时公司/任务/节点/
  会话已清理）。任务 654 绑定 worker `25c263f6…` 与 tunnel `551fb1f0…`，
  scope `192.168.204.131/32`；`POST /api/tasks/654/execution/verify` 返回
  `ok=true`：`exec` 为 `uid=10001(exec)` + `/workspace`（532 ms），
  `taskfs` 写入并在容器 `/workspace` 读回（49 ms），`egress` 经隧道取回
  `HTTP:200` + `{"ok":true}`（96 ms）。sidecar 环境包含
  `SUNCROW_EGRESS_UPSTREAM_TOKEN`。从另一个同宿主机容器直连 bridge 端口、
  不发送 prelude 时连接被关闭（worker 日志
  `bridge credential rejected`）；带 `SCB1 <token>` prelude 时返回
  `HTTP/1.1 200 Connection Established`。审计记录 `requested_by=worker:25c263f6…`
  和 `purpose=task_egress`。验证命令：`go test ./sandbox -run
  'UpstreamRelay|Bridge'`、`go test ./agent/linkclient -count=1`、
  `go vet ./sandbox ./agent/linkclient ./server ./cmd/suncrow-egress-proxy`。
- 本轮修复了三个阻断该验收的问题：`tasks.company_id` 为空导致 preflight
  拒绝（现从 `task_scope` 解析并回填，迁移 0087）；`required_capabilities`
  TEXT[] 被按 JSON 解码导致绑定信息始终为空；worker 重连后旧 reservation
  仍显示 active（现 attach 即暂停任务并撤销 reservation）。验证：
  `go test ./db -run 'Task|Scope|ScanImport'`（新增主公司解析用例）、
  `go test ./server -run TestTaskExecutionVerifyReportsAllPlanesPG`、
  `go build ./db ./server ./cmd/... ./agent/... ./link/...`。
- 远程 worker 验收同时确认：worker agent 自身在容器里、通过宿主机 Docker
  socket 创建任务容器时，必须设置 `SUNCROW_HOST_WORKSPACE_ROOT` 和
  `SUNCROW_HOST_AUDIT_ROOT` 为宿主机路径，否则 TaskFS 与任务容器的
  `/workspace` bind mount 会指向不同目录。
- 上述 Windows 验收发现任务出口 deadline 边界缺陷：panel 把 deadline 卡在
  agent 允许的 5 分钟上限，任何时钟偏差都会被拒绝。已改为预留 30 秒余量，
  并新增 `TestTaskTunnelDeadline*` 覆盖；修复已随 `7732f3a` 部署到 Kali，
  panel health 和 scan node 心跳正常。
- 2026-12-10 在 Kali 上通过 `go test -run Pivot ./agent/linkclient`、
  `go test -race -run Pivot ./agent/linkclient` 和 Windows amd64 单文件交叉
  编译。P3-lite 单跳、拒绝错误 token、越界目标、来源限制、过期监听器、环路
  和三跳链均由本地 TLS 端到端测试覆盖。
- 提交前已通过 link/agent/db/server/sandbox 相关测试和 `web` 构建。
- 本机没有 Go 工具链；全量 `go test ./...` 仍受 Windows symlink 权限、无真实
  Docker/Python、PG 集成测试跳过等环境因素影响，不能等同于 P1 验收通过。
