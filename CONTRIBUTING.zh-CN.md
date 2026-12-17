# 参与贡献 Suncrow

Suncrow 是一个独立维护、持续演进的安全平台。我们欢迎维护者和首次贡献者提交聚焦的缺陷报告、
文档修订、测试、翻译、设计改进和实现变更。

如果不确定从哪里开始，请先阅读[最需要帮助的方向](#最需要帮助的方向)，然后开 issue 或 draft PR
讨论范围。小而完整、带测试的改进通常不需要预先讨论设计。

请不要在公开 issue 中报告安全漏洞，请按
[`SECURITY.md`](SECURITY.md#reporting-a-vulnerability) 私下报告。

## 最需要帮助的方向

- **内网与云资产面：** AD/Entra 采集覆盖、网络作用域、身份与权限关系、快照可靠性，以及统一资产
  引用层。
- **扫描内容与引擎：** 摘要锁定的引擎适配器、版本化工作流、指纹包、字典、发布质量门禁和可复现
  基准。
- **访问面：** WebShell 与 Sliver 工作流、安全动作模板、审批语义、产物处理、可审计性，
  以及有明确使用场景的新 Provider 适配器。
- **远程 Agent 与代理：** Windows 兼容性验证、跨平台稳定性、可达性探测、出站策略、pivot 链、
  范围更新和恢复测试。
- **AI 运行时与集成：** 服务商兼容性、服务商池与故障转移、MCP 工具与客户端、自定义智能体/技能、
  知识包、聊天桥和评测工具。
- **前端与无障碍：** 主题定义、信息密度、大表格体验、弹窗、键盘导航、响应式布局和全部 6 种界面
  语言。
- **文档与可复现性：** 可运行示例、部署方案、脱敏截图、迁移说明、排障经验和测试基础设施。

适合首次贡献的任务包括：补一个回归测试、记录一个不明显的故障模式、修正翻译、改进工作流描述、
补充测试夹具，或简化一个小型界面交互。

## 项目地图

| 领域 | 主要路径 |
| --- | --- |
| 控制面与 HTTP API | `cmd/suncrow/`、`server/` |
| 数据库与迁移 | `db/`、`db/migrations/` |
| AI Planner/Worker 运行时与工具 | `agent/`、`skills/` |
| 资产与资源域 | `db/`、`server/`、`assetplane/`、`scan/assetsource/` |
| 扫描面与内容 | `scan/`、`cmd/suncrow-scan-node/`、`db/scan_*` |
| 流量捕获、重放与拦截 | `traffic/`、`evidence/`、`intercept/` |
| 访问面 | `postex/`、`server/access*`、`web/src/app/(main)/access/` |
| Docker 运行时与内网代理 | `sandbox/`、`link/`、`egress/`、`agent/linkclient/`、`cmd/suncrow-runner/` |
| 操作员控制台 | `web/` |
| 文档与截图 | `docs/`、`screenshots/`、`README*.md` |

代码级架构请先读 [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)，文档入口见
[文档导航](docs/README.zh-CN.md)。

## Issue 与缺陷报告

- 每个 issue 只描述一个问题或提案。
- 提供 Suncrow 版本或 commit、部署方式、执行步骤和预期结果。
- 删除初始化令牌、密码、API Key、目标数据和其他敏感信息。
- 界面问题可附脱敏截图和浏览器版本。
- 安装问题请遵循 `.github/ISSUE_TEMPLATE/installation.yml` 中的模板。

## Pull Request

- 每个 PR 只做一个完整的逻辑变更；存储、API、界面和安全改动能独立评审时请拆分。
- 说明问题、行为变化、对操作员的影响，以及你执行过的检查。
- 行为变化要新增或更新测试；迁移、并发和安全敏感代码应保持隔离，便于审查。
- 用户可见文案变化要同步更新文档和全部受支持语言。界面语言包括 English、简体中文、Français、
  Português、Türkçe 和 Tiếng Việt。
- 不要提交凭据、客户数据、私有目标数据或构建产物。
- 优先保持 PR 聚焦。仓库模板建议控制在约 2,500 行改动和 15 个文件以内；文档、本地化、生成代码
  或测试夹具等低风险改动可说明例外。更大的改动请按子系统拆分。

### 数据库迁移

- 已发布的迁移不可修改；修复请向前新增编号迁移。
- 同时测试升级路径和全新 schema 构建。
- 破坏性变更必须显式说明，并在 PR 中记录运维风险。
- 密钥必须走现有的加密字段路径，不要把明文 Key 或 Token 写入数据库。

### 安全敏感代码

安全行为应默认失败关闭（fail closed）。目标门禁、范围校验、审批、SSRF 防护、密钥脱敏和审计事件
都要有覆盖允许与拒绝路径的测试。不要为了让测试通过而关闭护栏。

## 开发环境

完整本地构建需要：

- Go `1.26.12`（最低版本以 `go.mod` 为准）
- Node.js `22`
- PostgreSQL 16，用于依赖数据库的测试
- Docker 与 Compose v2，用于容器和沙箱检查
- 仅在修改独立的 `legacy/agent` 模块时需要 Go `1.20.14`

先安装一次 Web 依赖：

```bash
cd web
npm ci
```

可复用现有 `./dev.sh` 启动 API 与控制台，或分别运行 Go 与 Next.js 命令。Docker Compose 仍是受支持
的端到端部署方式，详见 [`INSTALL.md`](INSTALL.md)。

## 验证

按改动范围运行对应检查。运行标准套件最快的方式是：

```bash
./scripts/verify.sh          # Go、Web、Shell 与 Python 检查
./scripts/verify.sh --full   # 追加竞态测试与 Web 静态构建
./scripts/verify.sh --security  # 已安装 govulncheck 时执行
```

### Go 与数据库检查

```bash
gofmt -l $(git ls-files '*.go' | grep -v '^legacy/')
go build ./...
go vet ./...
go test -p 1 ./...
```

依赖数据库的测试需要设置 `SUNCROW_PG_DSN`，未设置时会自动跳过。测试套件共用 PostgreSQL 测试实例，
因此请用 `-p 1` 串行运行包。竞态测试的包列表见 `.github/workflows/ci.yml`。

兼容 Agent 是独立的 Go 模块：

```bash
cd legacy/agent
go build ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
go test ./...
```

### Web 与 UI 检查

```bash
cd web
npm run test:i18n
npm run test:navigation
npm run test:reducers
npx tsc --noEmit
npx biome check <changed-files>
npm run build:static
```

界面改动要检查亮色与暗色模式，并至少验证多套主题预设；同时检查折叠侧边栏、长值表格、弹窗和受影响
语言的显示。

### Docker 与部署检查

修改 Compose 文件或 Dockerfile 后，至少执行：

```bash
docker compose config
```

并完成一次干净构建，检查 `/api/health` 与相关冒烟流程。更新镜像固定版本时，使用
`docker buildx imagetools inspect <image>:<tag>` 查看顶层 index digest，确认支持的架构，并在 PR 中
记录新旧摘要。

### 文档检查

- 校验相对链接、图片路径和锚点。
- 行为变化时保持中英文 README 章节同步。
- 明确标注设计基线与路线图，不要把计划中的能力写成已交付行为。
- 只使用脱敏截图或合成演示数据。

## Provider 与扩展策略

任何 OpenAI 或 Anthropic 兼容端点都应通过模型配置档案接入。服务商便利性应放在中性的预设、
文档配方或配置导入中，而不是写死的厂商 Logo、推广代码、端点或厂商专属环境变量。

采集插件是声明式清单，不是任意可执行代码。插件必须使用已声明的 HTTP JSON 动作、出站白名单、
速率和响应限制、字段映射以及密钥引用模型。不要添加执行未签名或未经审查代码的路径。

## 许可证与归属

提交贡献即表示你同意贡献内容以 AGPL-3.0 授权。请保留 [`LICENSE`](LICENSE)、[`NOTICE`](NOTICE)、
[`docs/UPSTREAM.md`](docs/UPSTREAM.md) 以及现有版权头。不要重新引入上游品牌、模块路径、服务名或
账户默认值，并遵循 `docs/UPSTREAM.md` 中的维护政策。
