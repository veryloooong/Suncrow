<p align="center">
  <picture>
    <source srcset="web/public/logo.svg" type="image/svg+xml">
    <img src="web/public/logo.png" alt="Suncrow" width="128" height="128">
  </picture>
</p>

<h1 align="center">Suncrow</h1>

<p align="center">
  <strong>带证据链的自主渗透测试，覆盖外网、内网与云资源域。</strong>
</p>

<p align="center">
  自托管的攻击面情报、AI 驱动测试、原生扫描面、受控访问操作与可追溯证据链，<br>
  全部收敛在一个操作员控制台中。
</p>

<p align="center">
  <a href="LICENSE"><img alt="许可证：AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-0284c7?style=flat-square"></a>
  <a href="https://github.com/LCUstiEcho/Suncrow/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/LCUstiEcho/Suncrow/ci.yml?branch=main&style=flat-square"></a>
  <a href="https://suncrow.vercel.app"><img alt="Vercel 在线预览" src="https://img.shields.io/badge/%E5%9C%A8%E7%BA%BF%E9%A2%84%E8%A7%88-Vercel-000000?style=flat-square&logo=vercel&logoColor=white"></a>
  <img alt="状态：持续开发" src="https://img.shields.io/badge/status-active%20development-06b6d4?style=flat-square">
  <img alt="Go 1.26.12" src="https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat-square&logo=go&logoColor=white">
  <img alt="PostgreSQL 16" src="https://img.shields.io/badge/PostgreSQL-16-4169E1?style=flat-square&logo=postgresql&logoColor=white">
</p>

<p align="center">
  <a href="https://suncrow.vercel.app">在线预览</a> ·
  <a href="#quick-start">快速开始</a> ·
  <a href="#why-suncrow">为什么选择 Suncrow</a> ·
  <a href="#highlights">工程亮点</a> ·
  <a href="#product-map">产品地图</a> ·
  <a href="#architecture">架构</a> ·
  <a href="#themes">界面主题</a> ·
  <a href="#contribute">参与贡献</a> ·
  <a href="#security">安全</a> ·
  <a href="#disclaimer">免责声明</a> ·
  <a href="docs/README.zh-CN.md">文档导航</a>
</p>

<p align="center">
  <a href="README.md">English</a> | <a href="README.zh-CN.md"><strong>简体中文</strong></a>
</p>

![Suncrow 总览](screenshots/v2/overview.zh-CN.png)

Suncrow 是一个独立维护的开源授权安全测试平台。它把完整的工作闭环放进同一个产品：看清攻击面，
决定测什么，在明确护栏下运行固定版本工具，保留原始请求与响应证据，复核发现，并用同一套范围、
审批和审计模型管理访问动作。

> [!NOTE]
> Suncrow 正在持续开发。AI 运行时、外网资产工作流、原生扫描面、访问面、代理/远程 Agent
> 栈和控制台均已在 `main` 落地；内网/云数据源覆盖、active-active 任务运行时和部分长尾集成仍在
> 演进。设计基线与路线图已在[文档导航](docs/README.zh-CN.md)中单独标注，避免与已交付能力混淆。

> [!CAUTION]
> Suncrow 是面向合法、已获授权安全测试的攻防安全平台。未经明确授权，不得用于扫描、访问或测试任何
> 系统、账号、网络、云租户、目录服务或数据。部署前请完整阅读[免责声明与禁止使用](#disclaimer)。

## 名字的含义

**Suncrow** 由 Sun 与 Crow 组成，取意“金乌”——中国神话中的太阳之鸟。太阳代表清晰与证据，
乌鸦代表警觉、适应并依靠群体协作的安全研究者。标识延续了这层含义：四只鸟围绕同一个日核飞行。

<a id="why-suncrow"></a>

## 为什么选择 Suncrow

1. **证据优先，而不是只给结论。** 每条发现都能持续绑定资产、请求、响应、流量捕获和命令输出，
   并保留复测历史与中英文详细报告。
2. **三个资源域，一套归属模型。** 外网、内网、云是彼此独立的观测平面，通过统一资产引用与
   `owner_scope` 关联，而不是硬塞进一张扁平表。
3. **真正可运营的扫描面。** 作业、计划、版本化工作流、本地/远程节点、固定版本引擎、内容包、
   页面监控和字段级差异共享同一套持久化执行模型。
4. **访问动作同样受护栏约束。** WebShell 与 Sliver C2 动作统一经过范围校验、风险分级、异步审批、
   append-only 动作账本、产物登记、脱敏和审计，而不是绕开平台直接执行。
5. **隔离和网络控制写进架构。** 默认强制的 Docker 沙箱、独立任务网段池、范围感知出站代理、
   mTLS 远程 Agent、TaskFS、资源预留和实时范围更新不是外围插件。
6. **不靠分叉做扩展。** Anthropic/OpenAI 兼容服务商池、自定义智能体/技能/工具、MCP 客户端与
   只读 MCP Server、声明式签名采集插件、持久化资产入库钩子共享同一控制面。
7. **按日常运营来打磨。** Entra ID OIDC SSO、只读 Viewer 角色、按用户审计、审批记录、风险日历、
   备份和主备控制面协同，与 11 套亮/暗主题、6 种界面语言放在同一个控制台里。

<a id="highlights"></a>

## 核心能力与工程亮点

Suncrow 基于 [`NOTICE`](NOTICE) 与 [`docs/UPSTREAM.md`](docs/UPSTREAM.md) 记录的 ARTEX 基线
独立演进。它不是换壳或换肤：产品模型、存储、执行链路、集成和控制台都在当前仓库持续迭代。

以下是在当前 `main` 中已经落地的核心能力与工程实现。

| 方向 | 当前 `main` 的落地成果 |
| --- | --- |
| **产品与体验** | Suncrow 品牌、标识与 favicon；11 套亮/暗主题；6 种界面语言；重构后的导航、表格、弹窗、筛选器和资产导出流程。 |
| **资产情报** | 外网 / 内网 / 云三资源域与统一引用、统一归属；外网六类资产；AD、Entra ID 与内网扫描数据源接入框架；FOFA、Hunter、App Store、ICP、ScopeSentry、流量和 Agent 来源；DNS/HTTP/TLS/RDAP/ASN 结构化补全；favicon 与企业 Logo；资产族、质量复核、健康报告、CSV/JSON/XLSX 导出；CISA KEV / NVD / EPSS 风险日历。 |
| **扫描面** | 13 个摘要锁定的引擎与 25 条内置工作流；即时作业与计划作业；本地/远程节点心跳、排水、维护、吊销与升级；内容库、签名内容源与发布质量门禁；Web 指纹、页面监控、字段级差异、候选去重和可复现基准。 |
| **访问面** | WebShell 连接与工作区；独立容器部署的 Sliver server 与 adapter；Provider、Listener、Payload、Session 与任务视图；异步后渗透动作账本、审批桥、产物、密钥脱敏和审计；由任务范围与发起人权限约束的 AI 访问工具。 |
| **远程执行与代理** | Docker runner、每任务独立 worker 与出站代理；专属任务子网池与回收；内网代理一键入网；mTLS 链路；执行预检、TaskFS、出站预留、实时范围更新、可达性探测和多跳 pivot；面向 Windows Server 2008 R2/2012 R2 的 Go 1.20 兼容隧道 Agent。 |
| **AI 与集成** | 服务商目录、配置档、凭据池、健康检查、额度感知故障转移与重试策略；自定义智能体、技能和工具；MCP 客户端与包含 11 个资产/扫描/发现工具的只读 MCP Server；入站聊天桥；人工 side-question 工作流；ATT&CK、CWE、WSTG 知识库；带签名注册源和撤销机制的声明式采集插件。 |
| **治理与运维** | Microsoft Entra ID OIDC SSO、本地应急登录、Viewer 只读角色、按用户会话与审计视图；AES-256-GCM 密钥字段；目标门禁与固定拨号；审批记录；任务归档/恢复；active-passive 控制面 leader lock；一键安装、更新、重装、备份与 GeoIP 流程。 |

<a id="product-map"></a>

## 产品地图

控制台按操作员的工作路径组织，而不是按后端包名堆叠。截图使用合成演示数据，不含真实目标信息。

<p align="center">
  <img src="screenshots/v2/assets-overview.zh-CN.png" alt="资产总览" width="49%">
  <img src="screenshots/v2/assets-families.zh-CN.png" alt="资产族" width="49%">
</p>

![资产族详情](screenshots/v2/asset-family-detail.zh-CN.png)

| 导航分组 | 包含内容 |
| --- | --- |
| **功能** | 总览、对话、任务，以及包含证据与报告的发现。 |
| **资产** | 风险日历、外网/内网/云资产、资产族，以及带授权范围的企业。 |
| **扫描** | 即时作业、计划作业、扫描节点、配置监控（内容库、页面监控、采集插件、资产钩子）和工作流。 |
| **访问** | 访问面总览、WebShell 工作区与 C2 服务器/会话控制。 |
| **代理** | 代理节点（入网、执行/出口角色与可达性）和网络覆盖。 |
| **运行** | 工作空间、流量捕获、工具执行、LLM 录制与浏览器。 |
| **系统** | 模型、智能体、MCP、技能、工具、拦截、消息中心、审批记录、用户管理、系统日志与设置。 |

<details>
<summary><strong>展开查看扫描面截图</strong></summary>

<br>

<p align="center">
  <img src="screenshots/v2/scan-jobs.zh-CN.png" alt="扫描作业" width="49%">
  <img src="screenshots/v2/scan-nodes.zh-CN.png" alt="扫描节点" width="49%">
</p>

<p align="center">
  <img src="screenshots/v2/scan-workflows.zh-CN.png" alt="扫描工作流" width="49%">
  <img src="screenshots/v2/scan-schedules.zh-CN.png" alt="扫描计划" width="49%">
</p>

<p align="center">
  <img src="screenshots/v2/scan-fingerprints.zh-CN.png" alt="Web 指纹" width="49%">
  <img src="screenshots/v2/scan-page-monitors.zh-CN.png" alt="页面监控" width="49%">
</p>

</details>

<details>
<summary><strong>展开查看发现、运营与资产来源截图</strong></summary>

<br>

![发现](screenshots/v2/findings.zh-CN.png)

<p align="center">
  <img src="screenshots/v2/tasks.zh-CN.png" alt="任务" width="49%">
  <img src="screenshots/v2/companies.zh-CN.png" alt="企业" width="49%">
</p>

<p align="center">
  <img src="screenshots/v2/fofa-sync.zh-CN.png" alt="FOFA 资产同步" width="49%">
  <img src="screenshots/v2/fofa-preview.zh-CN.png" alt="FOFA 预览" width="49%">
</p>

![消息中心](screenshots/v2/message-center.zh-CN.png)

</details>

<a id="architecture"></a>

## 架构

```text
操作员 · API 客户端 · MCP 客户端 · 聊天桥
                       │
                       ▼
        Next.js 控制台 + Go 控制面
   （认证、API、SSE、审批、编排、HA leader lock）
        │                 │                       │
        ▼                 ▼                       ▼
  PostgreSQL 16     运行时与代理通道           扫描面
  资产（三资源域）   runner ──► worker +   本地 / 远程扫描节点
  任务 / 证据             出站代理          13 个固定版本引擎
  发现 / 审计              │                观测 / 产物
                          ▼
                    mTLS 远程 Agent
                    tunnel + worker + pivot
        │
        └──► 访问面：WebShell + Sliver server/adapter
```

| 组件 | 职责 |
| --- | --- |
| `web/` | Next.js 16 / React 19 操作台；静态导出后在打包构建中嵌入 Go 二进制。 |
| `cmd/suncrow`、`server/` | Go 控制面：HTTP API、认证与 SSO、SSE、编排、审批、后台单例和 HA leader lock。 |
| `db/` | PostgreSQL 16 schema、只向前迁移、加密密钥字段、三资源域资产存储、证据与审计持久化。 |
| `agent/`、`sandbox/`、`cmd/suncrow-runner` | 规划器/Worker 运行时、每任务 Docker worker 与范围感知出站代理，以及专属任务网段地址池。 |
| `scan/`、`cmd/suncrow-scan-node` | 扫描作业/工作流调度、签名租约、引擎适配器、内容包、节点生命周期与产物。 |
| `link/`、`egress/`、`agent/linkclient`、`legacy/agent` | 内网代理入网、mTLS 多路复用链路、TaskFS、资源预留、可达性、pivot 链与 legacy 隧道 Agent。 |
| `postex/`、`server/access*`、`sliver-*` | 访问面服务、WebShell 传输、动作账本、审批分发与 Sliver server/adapter 集成。 |
| `traffic/`、`evidence/`、`intercept/`、`report/` | 录制/重放/改写代理、证据归档、确定性目标护栏与发现报告。 |
| `mcphttp/`、`notify/`、`scan/collector`、`scan/assetsource`、`knowledge/` | MCP 客户端/服务端、通知渠道、声明式采集插件、外部资产连接器和 ATT&CK/CWE/WSTG 知识库。 |

默认 Compose 栈把控制台发布在 `8787`、录制代理发布在 `8788`、代理 Agent 注册监听发布在
`8443`。Runner API 只在 Compose 网络内监听 `8789`，不发布到宿主机。

<a id="quick-start"></a>

## 快速开始

> **在线预览：** 可直接体验控制台：<https://suncrow.vercel.app>。Vercel 部署运行在 Mock 演示模式，
> 使用合成数据，不连接后端，也不包含真实目标；完整部署请使用下方自托管安装方式。

### 一键安装

```bash
git clone https://github.com/LCUstiEcho/Suncrow.git
cd Suncrow
./install.sh
```

脚本会检查 Docker、Compose v2 和 buildx，创建 `.env`，准备可选的本地扫描节点，下载 GeoIP
国家库，构建镜像并等待 `/api/health`。

### Docker Compose

```bash
git clone https://github.com/LCUstiEcho/Suncrow.git
cd Suncrow
cp .env.example .env
```

至少设置：

```dotenv
POSTGRES_PASSWORD=replace-with-a-strong-password
SUNCROW_RUNNER_TOKEN=replace-with-openssl-rand-hex-32
```

启动：

```bash
docker compose up -d --build
```

打开 <http://localhost:8787>。首次访问时获取一次性初始化令牌：

```bash
docker compose logs suncrow | grep "Setup token"
```

控制台默认绑定 `0.0.0.0` 以支持局域网访问；只在本机使用可设置
`SUNCROW_BIND_ADDR=127.0.0.1`。Docker Desktop、rootless Podman、本地构建和排障见
[`INSTALL.md`](INSTALL.md)。

<a id="themes"></a>

## 界面主题

Suncrow 内置 11 套主题，每套都有亮色和暗色 token。可在 **偏好设置 → 主题预设** 切换；顶部按钮
在亮色、暗色和跟随系统之间循环。主题只改变颜色、表面、圆角和图表配色，不改变路由、数据或
权限。选择保存在 Cookie 中，并在首次绘制前应用。

| 主题 | `theme_preset` | 风格 |
| --- | --- | --- |
| Suncrow Mono | `default` | 中性黑白灰 |
| Suncrow Aurora | `suncrow-aurora` | 青色高光与冷调光晕 |
| Suncrow Citrus | `suncrow-citrus` | 明亮橙色与轻柔对比 |
| Suncrow Cyan | `suncrow-cyan` | 中性表面上的冷青 |
| Suncrow Dawn | `suncrow-dawn` | 暖象牙底上的玫瑰与蜜桃 |
| Suncrow Dusk | `suncrow-dusk` | 靛蓝与紫罗兰暮色 |
| Suncrow Ember | `suncrow-ember` | 陶土与余烬橙 |
| Suncrow Gold | `suncrow-gold` | 暖铜与鎏金，本文截图所用主题 |
| Suncrow Iris | `suncrow-iris` | 柔和紫与圆润表面 |
| Suncrow Jade | `suncrow-jade` | 茶绿与松针 |
| Suncrow Signal | `suncrow-signal` | 高对比红橙与硬边 |

<details>
<summary><strong>展开查看全部 11 套主题的亮/暗对比</strong></summary>

<br>

**Suncrow Gold** — 本文截图所用主题

![Suncrow Gold 亮暗对比](screenshots/v2/themes/suncrow-gold.zh-CN.png)

**Suncrow Aurora**

![Suncrow Aurora 亮暗对比](screenshots/v2/themes/suncrow-aurora.zh-CN.png)

**Suncrow Dusk**

![Suncrow Dusk 亮暗对比](screenshots/v2/themes/suncrow-dusk.zh-CN.png)

**Suncrow Jade**

![Suncrow Jade 亮暗对比](screenshots/v2/themes/suncrow-jade.zh-CN.png)

**Suncrow Dawn**

![Suncrow Dawn 亮暗对比](screenshots/v2/themes/suncrow-dawn.zh-CN.png)

**Suncrow Ember**

![Suncrow Ember 亮暗对比](screenshots/v2/themes/suncrow-ember.zh-CN.png)

**Suncrow Iris**

![Suncrow Iris 亮暗对比](screenshots/v2/themes/suncrow-iris.zh-CN.png)

**Suncrow Cyan**

![Suncrow Cyan 亮暗对比](screenshots/v2/themes/suncrow-cyan.zh-CN.png)

**Suncrow Citrus**

![Suncrow Citrus 亮暗对比](screenshots/v2/themes/suncrow-citrus.zh-CN.png)

**Suncrow Signal**

![Suncrow Signal 亮暗对比](screenshots/v2/themes/suncrow-signal.zh-CN.png)

**Suncrow Mono**

![Suncrow Mono 亮暗对比](screenshots/v2/themes/default.zh-CN.png)

</details>

## 运维

### 环境要求

- Docker Engine 24+ 或 Docker Desktop、Compose v2、buildx
- 首次构建建议 4 GiB 内存加 swap
- 默认需要宿主机端口 `8787` 和 `8788`
- 用于 AI 探索的 Anthropic 或 OpenAI 兼容 Key，可在首次登录后添加
- 本地构建：Go `1.26.12`、Node.js `22`、PostgreSQL 16

### 脚本

| 脚本 | 用途 | 关键行为 |
| --- | --- | --- |
| `./install.sh` | 首次安装 | 检查 Docker/buildx，创建 `.env`，准备可选扫描节点，下载 GeoIP，构建并等待 `/api/health` |
| `./update.sh` | 保留数据升级 | 可选 fast-forward 拉取，重建服务，重建扫描节点并验证心跳和构建版本 |
| `./reinstall.sh` | 完全重置 | 默认先备份，输入 `RESET` 后移除栈与运行状态，再执行安装 |
| `./scripts/deploy-kali.ps1` | 远程 Kali 部署 | 校验工作区与 `origin/main`，重建并启动栈和扫描节点，等待健康和心跳 |

### 配置

所有应用配置使用 `SUNCROW_*` 命名空间。

| 变量 | 用途 |
| --- | --- |
| `SUNCROW_BIND_ADDR` | 控制台绑定地址，默认 `0.0.0.0` |
| `SUNCROW_RUNNER_TOKEN` | 控制面与 Runner 的共享密钥 |
| `POSTGRES_PASSWORD` | Compose 栈使用的 PostgreSQL 密码 |
| `SUNCROW_SECRET_KEY` | 可选加密密钥；为空时在 `keys/` 下生成 |
| `SUNCROW_SANDBOX` | 默认 `required`；`off` 是显式降级模式 |
| `SUNCROW_ASSET_AUTO_ENRICH` | 后台 DNS/HTTP 补全，默认开启 |
| `SUNCROW_TASK_SUBNET_POOL` | 每任务独立网络的专属 IPv4 地址池，默认 `10.200.0.0/16` |
| `SUNCROW_CONTROL_PLANE_HA` | 启用 PostgreSQL leader lock 的主备控制面协同 |
| `SUNCROW_NOISE_PROFILE` | 目标请求节奏：`off`、`quiet`、`balanced`、`aggressive` |
| `SUNCROW_GEOIP_DB` | 可选 MaxMind 兼容 MMDB；否则每周自动下载 DB-IP Lite |

完整列表见 [`.env.example`](.env.example)，生产运维见 [`docs/OPS.md`](docs/OPS.md)。

### Windows 与 macOS 的 Docker Desktop

Docker Desktop 的 bind mount 会影响 Agent 隔离自检。叠加命名卷配置：

```bash
docker compose -f docker-compose.yml -f docker-compose.desktop.yml up -d --build
```

查看日志、更新和停止时都要带上同一组 `-f` 参数。WSL2 中的 Docker Engine 在代码位于 `/mnt/c`
下时也有同样限制，应把仓库移到 WSL2 原生文件系统。迁移已有部署前请备份 `./keys` 和 `./data`。
详见 [`INSTALL.md`](INSTALL.md)。

<a id="backups"></a>

### 备份与重置

```bash
./scripts/backup.sh          # PostgreSQL、./data 和 ./keys
./scripts/backup.sh --with-data
./reinstall.sh               # 备份、输入 RESET、重新安装
```

丢失 `keys/` 会导致数据库中的加密密钥无法恢复。

## 开发与验证

仓库提供了与 CI 对应的本地验证脚本：

```bash
./scripts/verify.sh          # Go、Web 和脚本快速检查
./scripts/verify.sh --full   # 追加竞态测试与 Web 静态构建
```

手动检查：

```bash
go build ./...
go test -p 1 ./...

cd web
npm ci
npm run test:i18n
npx tsc --noEmit
npm run build:static
```

依赖数据库的 Go 测试通过 `SUNCROW_PG_DSN` 指定实例，未设置时会跳过。Docker、迁移、安全和发布
打包还有额外 CI 任务，详见 [`.github/workflows/ci.yml`](.github/workflows/ci.yml) 和
[`CONTRIBUTING.zh-CN.md`](CONTRIBUTING.zh-CN.md)。

<a id="contribute"></a>

## 参与贡献

**Suncrow 正在寻找维护者和长期贡献者。** 项目按领域拆分，大多数有价值的工作都可以独立完成，
不必理解整个代码库才能开始。

### 最需要帮助的方向

- **内网与云资产面：** AD/Entra 采集覆盖、网络作用域、身份与权限关系、快照可靠性。
- **扫描内容与引擎：** 新增摘要锁定引擎适配器、工作流、指纹包、字典、质量门禁和可复现基准。
- **访问面：** WebShell/Sliver 工作流、安全动作模板、可审计性，以及有真实需求后的新 Provider。
- **远程 Agent 与代理：** 跨平台稳定性、Windows 兼容性验证、可达性、出站策略、pivot 链和恢复测试。
- **AI 运行时与集成：** 服务商兼容性、MCP 工具/客户端、Agent/技能编写、知识包、聊天桥和评测工具。
- **前端与无障碍：** 主题细节、信息密度、大表格体验、弹窗、键盘导航、移动端适配和 6 种语言翻译。
- **文档与可复现性：** 可运行示例、部署方案、脱敏截图、迁移说明、排障和测试基础设施。

### 什么样的贡献更容易合入

- 每个 PR 只做一件完整的事，说明问题、行为变化和验证结果。
- 行为变化要带测试；迁移、并发和安全改动尽量隔离，方便仔细审查。
- 用户可见文案变化要同步文档和全部受支持语言。
- 优先小步、可审查的改进；较大的工作先开 issue 或 draft PR 讨论设计。
- 不要提交凭据、客户数据、私有目标数据或构建产物。

开发环境、验证命令和评审约定见 [`CONTRIBUTING.zh-CN.md`](CONTRIBUTING.zh-CN.md) 或
[`CONTRIBUTING.md`](CONTRIBUTING.md)。安全问题请按 [`SECURITY.md`](SECURITY.md) 私下报告。

## 文档

从[文档导航](docs/README.zh-CN.md)开始，它把已落地指南与设计基线、路线图分开列出。

- [安装与排障](INSTALL.md)
- [运维指南](docs/OPS.md)
- [架构说明](docs/ARCHITECTURE.md)
- [AI 执行护栏](docs/ai-guardrails.zh-CN.md)
- [资产资源域设计](docs/asset-resource-planes-design.zh-CN.md)
- [声明式采集插件](docs/collection-plugins.zh-CN.md)
- [只读 MCP Server](docs/mcp-server.zh-CN.md)
- [内网代理与远程 Agent 状态](docs/remote-agent-status.md)
- [访问面设计 v2](docs/c2-webshell-design-v2.zh-CN.md)
- [扫描面路线图](docs/scan-plane-roadmap.zh-CN.md)
- [贡献指南](CONTRIBUTING.zh-CN.md)
- [安全策略](SECURITY.md)
- [更新日志](CHANGELOG.md)
- [项目来源](docs/UPSTREAM.md)

## 项目结构

```text
cmd/                 控制面、Runner、扫描节点、出站代理和辅助二进制
agent/               规划器、Worker、工具目录、MCP 与远程 Agent 客户端
assetplane/          内网/云资产采集器与标准化模型
postex/              访问面账本、审批、产物、WebShell 与 Sliver 适配
scan/                扫描契约、引擎、工作流、内容源与入库
server/              HTTP API、编排、认证/SSO、审批与 SSE
db/                  PostgreSQL schema、迁移与存储
traffic/             录制/重放/改写代理与流量归档
sandbox/             Docker 隔离与范围感知出站控制
web/                 Next.js 操作台
docs/                指南、设计、路线图与参考资料
screenshots/         演示截图与主题对比
skills/              内置智能体技能
```

<a id="security"></a>

## 安全

- 仅对你拥有或获得明确授权的系统使用 Suncrow。
- 控制台保持私有，不要直接暴露到公网。
- 把初始化令牌、`SUNCROW_RUNNER_TOKEN`、数据库密码、Operator Bundle 和模型 Key 当作机密。
- 对不可信目标保持 Docker 沙箱和出站策略开启。
- 在报告或处置前复核发现、抓取到的证据与审批请求。
- 安全问题请按 [`SECURITY.md`](SECURITY.md) 私下报告。

本节只是部署与漏洞报告摘要；完整的使用边界、法律声明和禁止事项见
[免责声明与禁止使用](#disclaimer)。

## 许可证与归属

Suncrow 使用 **GNU Affero General Public License v3.0 (AGPL-3.0)** 发布，详见
[`LICENSE`](LICENSE)。版权归属与上游基线记录在 [`NOTICE`](NOTICE)。Suncrow 独立维护，
与上游维护者没有隶属或背书关系。

<a id="disclaimer"></a>

## 免责声明与禁止使用

> [!CAUTION]
> **Suncrow 是攻防安全平台，仅可用于合法且已获授权的安全测试。** 持有本软件、文档、API Key、
> 扫描结果或凭据，不代表获得访问、扫描或测试任何第三方系统、账号、网络、应用、云租户、目录
> 服务或数据的许可。若你不拥有目标系统，或没有明确、可核验的授权，请勿使用 Suncrow 对该目标
> 执行任何操作。

### 授权使用与用户责任

- 仅对你拥有或已获得明确授权的系统使用 Suncrow。测试前取得必要的书面授权，并严格遵守约定的
  范围、时间窗口、测试方式、速率限制、数据处理要求、授权规则和披露条款。
- 你应自行确认部署与使用行为在所有相关司法辖区均合法，并遵守适用的法律法规、监管要求、合同、
  服务条款、行业规则及内部政策。
- 在执行或对外披露前，你应自行核验每个目标、范围规则、审批、凭据、资产来源、AI 生成动作和
  输出结果。对具有实质影响的操作保留人工复核和可追溯的审批记录。
- 项目维护者不会核验你的授权，也无法代表你向任何目标授予测试许可。

### 无保证声明

- Suncrow 按 **“现状”与“现有可用状态”** 提供，不作任何明示、默示、法定或其他形式的保证，
  包括但不限于权属、可商用性、适用于特定目的、不侵权、准确性、完整性、可用性、安全性、
  兼容性，以及不间断或无错误运行的保证。
- 不保证 Suncrow 能发现全部漏洞、资产、错误配置、权限问题、关系和暴露面，也不保证结果、
  指纹、报告、风险评分、AI 建议或第三方数据准确、及时、完整，或不存在误报和漏报。
- 扫描与利用行为可能导致服务降级、速率限制、账号锁定、数据被修改或丢失、非预期的第三方影响，
  以及法律或合同责任。请先在受控环境验证，备份重要数据，从保守配置开始，并持续监控目标与
  自身部署。
- 部分功能依赖第三方引擎、模板、字典、数据源、AI 服务商、API 和服务，其可用性、行为、条款、
  许可证与准确性不在本项目控制范围内。

### 责任限制

- 在适用法律允许的最大范围内，Suncrow 的作者、维护者、贡献者、版权持有人和分发者不对任何
  直接、间接、偶然、特殊、后果性、示范性或惩罚性损害承担责任，也不对利润、收入、数据、商誉、
  业务或机会损失承担责任，无论其是否因使用、误用、无法使用、执行或依赖 Suncrow、其输出或
  第三方组件而产生。
- 上述限制包括但不限于因未经授权或非法测试、未授权访问、数据泄露或丢失、服务中断、系统损坏、
  监管处罚、第三方索赔，或基于自动化结果及 AI 输出作出的决定而产生的责任。
- 本免责声明不排除或限制适用法律不允许排除或限制的责任。

### 禁止使用

**严禁**将 Suncrow 用于以下活动，本项目不支持也不认可任何此类用途：

- 对任何系统、网络、应用、设备、账号、云租户、身份目录或数据实施未经授权的扫描、探测、枚举、
  模糊测试、漏洞利用、凭据攻击、口令破解、会话劫持、权限提升、横向移动、持久化、防御规避、
  数据访问、外传、篡改、删除或破坏。
- 超出授权范围、时间窗口、测试方式、速率限制或授权规则；隐藏、伪造或销毁审计日志和证据；
  冒充他人或其他组织；或利用 Suncrow 掩盖未经授权的活动。
- 在授权范围之外的系统上部署访问 Agent、代理节点、WebShell、C2 会话或其他持久化机制。
- 制作、传播或运营恶意软件、勒索软件、僵尸网络、钓鱼、垃圾信息、拒绝服务攻击、挖矿、流量劫持，
  或从事其他危害公共安全、国家安全、公共利益及他人合法权益的活动。
- 在缺乏完整法律依据和书面授权的情况下，攻击关键信息基础设施、政府、金融、医疗、能源、交通、
  通信等高影响系统。
- 违反隐私、数据保护、商业秘密、保密、出口管制或其他适用法律；在缺乏合法权限的情况下处理
  个人数据、敏感数据或国家秘密；或侵犯任何组织的知识产权、合同权利。
- 删除、隐藏或篡改版权、许可证、署名或 `NOTICE` 声明；滥用 Suncrow 或第三方的名称、Logo 和
  商标；虚假宣称关联、赞助或背书；或以违反 `LICENSE` 或第三方许可证的方式分发 Suncrow。
- 在缺乏有效授权、违反条款，或绕过配额、计费、访问控制与速率限制的情况下使用第三方 API、
  数据源、模型或服务，包括 FOFA、Hunter、App Store、ICP、ScopeSentry、LLM 服务商、GeoIP
  和漏洞数据源。
- 未经独立人工复核，将自动化发现、截图、AI 输出或报告作为归因、指控、法律行动或披露的唯一
  证据。
- 任何其他违法、未经授权、欺骗性或有害用途。

### 第三方服务、内容与商标

- 可选集成以及随项目提供或下载的内容，仍受其各自许可证、服务条款、可接受使用政策和隐私政策
  约束。在连接账号、上传数据或使用集成前，你应自行审阅相关条款。
- Suncrow 独立维护，与上游项目、集成服务商、工具作者或商标持有人不存在隶属、赞助或背书关系。
  所有第三方名称、Logo 和品牌归其各自权利人所有。
- 第三方扫描器、模板、指纹、字典、技能、内容包及导入数据可能不完整、过时或带有额外使用限制。
  在使用或再分发前，请核验权利、许可证与安全性。

### AI、自动化与敏感数据

- AI 功能可能出错、执行非预期路径、向已配置的服务商披露数据、消耗额度或采取不安全操作。不要
  授予超出你可监控、可解释范围的访问权限或自主性。请复核提示词、服务商配置、工具权限、审批
  记录和日志。
- 未经合法授权和适当保护，不得将真实凭据、API Key、客户数据、目标机密或未脱敏证据提交到公开
  issue、Pull Request、截图、共享日志或外部服务。
- 保护好你的部署：不要直接暴露到公网，限制访问，遵循最小权限，轮换密钥与凭据，维护备份，并
  关注 [`SECURITY.md`](SECURITY.md) 中的安全公告与报告流程。

### 与许可证的关系及法律声明

- 本免责声明说明使用本项目时的运营与法律边界，不替代也不修改 **GNU Affero General Public
  License v3.0 (AGPL-3.0)** 或任何第三方许可证。如本文档与适用许可证或强制性法律冲突，以
  许可证和适用法律为准。
- 本文档不构成法律意见。在部署或使用 Suncrow 前，请就所在司法辖区的授权、数据处理和合规义务
  咨询具备资质的法律专业人士。
