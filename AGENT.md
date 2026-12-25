# ToughRADIUS Agent 开发规范

> **权威文件。** 本文件是仓库内 AI Agent / 自动化开发的最高级开发规范。中文手册中的 [Agent 开发指南](docs-site/src/zh/agent-guide.md) 仅作摘要；如有冲突，以本文件、当前 `develop` 代码和用户明确确认的业务规则为准。

## 1. 产品范围与唯一基线

- 唯一开发分支：`develop`。后续开发、文档更新和修复均在该分支进行；不得恢复使用已合并的 `dev-freeradius-compare`。
- 唯一产品方向：商业化、可私有化部署的 AAA 认证计费与运营平台。
- 产品范围以 [功能清单](docs/feature-checklist.md) 为准；每项任务必须关联一个或多个 `TR-Fxxx` 编号。
- 架构状态、模块接线情况、已完成/未完成事项及验收状态，以 [架构与开发基线](docs/ARCHITECTURE-BASELINE.md) 为准。
- 线上协议结构、字段语义、业务时序、安全校验和 FreeRADIUS 对照，以 [协议规范与业务流程手册](docs/PROTOCOL-SPEC.md) 为准。
- 开发顺序以 [中文路线图](docs/roadmap.zh.md) 为准。
- 新需求无法映射到现有功能编号时，必须先更新功能清单，写清范围、状态、验收边界和理由，再开始实现。
- 禁止根据旧专项文档、历史分支记录或设计草案推断当前能力。历史文档只作为实现证据；与当前基线冲突时，以当前基线为准。

## 2. 动手前必须完成的检查

1. 阅读架构基线中产品边界、模块职责、相关功能状态和验收原则。
2. 阅读协议手册中对应 RFC、报文结构、交互时序、错误处理和已知偏差。
3. 定位当前实现、调用入口、配置 Schema、数据模型、迁移、管理 API、前端资源及相关测试。
4. 检查相关历史提交 / PR，确认不是重复实现，也没有未合并的并行改动。
5. 明确本次任务的功能编号、修改范围、兼容约束和验收方式。

禁止只看文档就改代码；必须核对当前源码。禁止只看单个函数就重构；必须追踪完整请求链路和副作用。

## 3. 架构与业务边界

- RADIUS 实时核心负责认证、授权、Accounting、会话、动态授权、代理与协议安全。
- 用户、套餐、账务、支付、审计、运营配置和管理界面属于商业化平台能力，必须通过既有领域服务与管理 API 闭环。
- NAS / BRAS / AP 承担用户接入控制及 DHCP、DNS、DHCPv6、网络引流；不得把边界外接入网服务误当作本产品的默认交付能力。
- PPPoE 拨号聚合网关是独立外部系统；本项目通过 RADIUS / CoA 对接，不实现 PPPoE 拨号协议栈。
- Portal 必须拆分为两个独立浏览器应用：①上网认证 Portal（Auth Portal）负责浏览器账号密码采集、登录状态展示和认证交互，通过 Portal V2 UDP 与 NAS 交互；NAS 再独立向 RADIUS 数据面发起认证，Portal Web 不直接发送 RADIUS 报文、不直接调用 RADIUS Authentication Pipeline。②用户自助服务 Portal（Self-Service Portal）拥有独立前端、HTTP API 和 Web 会话，通过 ToughRADIUS 用户系统提供的独立服务端认证 API 校验账号密码；不得直接读取数据库密码字段、CredentialSecret 或 SecretVault。Self-Service 仅允许对当前登录账号拥有的 `radius_online` 在线会话发起显式网络下线：后端从 Accounting 会话解析所属 NAS 并调用既有 Portal V2 `REQ_LOGOUT`；不得接受浏览器提交的 NAS IP / 终端 IP，不得改用 RADIUS Disconnect。Self-Service 退出仍只撤销自己的 Web 会话，不下线网络。两者认证入口、会话、路由和职责必须隔离；Portal V2 与 RADIUS 是 NAS 侧两个不同协议链路，不能混用报文或认证结果。
- 上游 Secret 与 NAS Secret、不同协议族的 Secret 必须严格隔离；不得用全局 Secret 兜底。
- 不得将设计、数据表、接口、端口监听或静态代码存在等同于完整业务闭环或生产就绪。
- M19 双 Portal 必须严格按 `docs/roadmap.zh.md` 的 M19.3 → M19.10 顺序推进；每次开始前重新读取整个 M19 任务段和 `docs/portal-web-api.md`，完成一个子任务后立即更新任务勾选、当前代码审查结论、架构基线与功能状态。不得跳过 M19.5 的 Portal V2 证据/时序工作，不得把 M19.4 静态页面拆分误报为认证闭环完成，也不得把 Self-Service 登录直接凭据校验留作最终实现。

## 4. 实现原则

- 优先扩展既有服务、流水线、Handler、Registry、Repository 和领域服务；不得绕过统一入口另建平行业务路径。
- 每次交付一个可独立审查、回滚和验收的最小闭环（MVP）。
- 数据库 Schema 变更必须同时考虑 PostgreSQL 与 SQLite，更新 GORM 模型、迁移、查询、管理 API、前端和备份恢复路径。
- 配置项必须进入配置 Schema，具备类型、默认值、范围、说明和管理端编辑能力；生产敏感值不得硬编码或写入普通日志。
- 导出 Go 标识符必须有准确、完整的 godoc；复杂逻辑注释解释设计原因、协议依据和并发语义。
- 协议实现必须引用 RFC / IANA / 厂商正式资料；厂商私有字段必须标注 Vendor、Model、Version、Profile。证据不足时标为 UNKNOWN / UNVERIFIED，不得猜测。
- 计费金额使用整数最小货币单位；扣费、退款、支付回调和对账必须有幂等键、事务边界及可审计记录。
- 外部系统失败、超时、重复请求、乱序报文和进程重启都必须有明确状态语义；财务与会话操作不得静默丢失。

## 5. 安全要求

- 认证与动态授权必须按入口来源、源地址、NAS / 上游身份和各自 Secret 完成校验。
- RADIUS Message-Authenticator、Request / Response Authenticator、CoA / Disconnect 校验必须遵守对应 RFC；不得为了兼容而静默降低默认安全等级。
- 管理 API、开放 API、Portal 用户 API 和支付回调使用各自独立的认证 / 签名机制。
- 对用户输入、SQL 排序字段、过滤表达式、回调 URL、文件路径和协议长度进行白名单或边界校验。
- 日志不得输出明文密码、Secret、支付凭证、私钥或完整敏感身份数据。
- 多租户能力只有在所有数据面查询、唯一键、缓存、异步任务和审计路径均强制 tenant scope 后，才可标记为完整隔离。

## 6. 验证与质量门禁

每次代码变更必须按影响范围执行质量门禁，并在 PR / 交付记录中报告真实结果：

- 后端：`gofmt`、`go build ./...`、`go test ./...`、`golangci-lint run`（版本与 CI 保持一致）。
- 前端：`cd web && npm run build`；如项目配置了独立类型检查或 lint，也必须执行对应命令。
- 数据库：覆盖 PostgreSQL 与 SQLite 的迁移、读写和事务行为。
- 协议 / 端到端改动：在 `test/integration/` 增加 CI 可执行验收用例，并引用对应 RFC 或厂商协议依据。
- 工作流文件变更：检查 Workflow Lint。
- 文档站点变更：执行 `mdbook build docs-site` 与仓库 CI 使用的链接检查。
- 不得声称未执行的测试、联调或部署验收已经通过；静态构建通过不等于生产就绪。

## 7. GitHub 协作与交付

- `develop` 是唯一开发与集成分支，日常代码和文档修改均直接在 `develop` 上完成；不创建或继续使用功能分支。`main` 仅作为主分支，不在 `main` 开发；如仓库中存在其他分支，其变更必须合并回 `develop`，合并后不再作为开发基线。
- 提交信息使用约定式格式：`<type>(<scope>): <subject>`。
- PR 必须说明功能编号、背景、实现范围、协议依据、数据库 / 配置影响、安全影响、验证结果和剩余风险。
- 外部 Fork PR 按仓库外部贡献者门禁处理，不得进入内部 Agent 自动批准 / 自动合并通道。
- 每次完成开发后同步更新架构基线、中文路线图和必要的功能清单；更新基准提交、模块状态、验收状态和变更记录。
- 一次任务只认领一个最小子任务；完成后重新读取路线图，选择下一个未完成且无阻塞的任务。

## 8. 文档维护规则

文档职责不得重叠：

| 文档 | 唯一职责 |
|---|---|
| `README.md` | 中文项目首页、产品范围和入口导航 |
| `docs/ARCHITECTURE-BASELINE.md` | 架构决策、模块状态、完成度、验收和变更记录 |
| `docs/PROTOCOL-SPEC.md` | 协议规范、业务时序、安全规则、FreeRADIUS 对照和偏差 |
| `docs/PROJECT-GUIDE.md` | 项目导读、分层架构、请求链路和源码阅读路线 |
| `docs/feature-checklist.md` | 产品范围与功能编号 |
| `docs/roadmap.zh.md` | 里程碑、开发队列和交付证据 |
| `docs/CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md` | 客户部署、配置、操作、升级和排障 |
| `docs-site/src/zh/` | 面向用户的中文手册与导航 |
| `docs/portal-v2-integration.md`、`docs/dial-gateway-integration.md` | 独立设备 / 外部系统对接契约 |
| `docs/portal-web-api.md` | Auth Portal 与 Self-Service Portal 的浏览器 HTTP API、用户系统内部认证 API、会话和职责边界契约 |

- 不创建第二份架构基线、协议手册或路线图；更新现有权威文件。
- 只有具有独立使用价值的操作手册、协议对接契约、合规取证材料才保留为独立文档。
- 历史开发说明应明确标记为历史证据，并链接到当前权威文档；不得继续作为开发状态依据。
- 中文为仓库工程文档的主维护语言。代码符号、协议字段、RFC 标题和必要的标准原文保持原文；mdBook 的英文镜像按其双语站点规则维护。

## 9. Agent 技能库

具体任务先读取对应 SOP：`.agents/skills/<name>/SKILL.md`。技能目录索引见 [`.agents/README.md`](.agents/README.md)。技能 SOP 是执行方法，不得覆盖本文件、功能清单、架构基线或用户明确确认的业务规则。
