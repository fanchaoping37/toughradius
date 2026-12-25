# ToughRADIUS 项目说明：架构与业务流转

> 本文是项目导读，面向首次接触代码的开发者与部署人员。它解释系统分层、主要请求链路和源码入口；**当前完成状态、未完成事项与验收口径只以** [架构与开发基线](./ARCHITECTURE-BASELINE.md) **为准**，协议细节只以 [协议规范与业务流程手册](./PROTOCOL-SPEC.md) 为准。
>
> 上网认证 Portal 与用户自助服务 Portal 的双应用边界、用户系统认证 API 和 HTTP 契约见 [Portal Web API](./portal-web-api.md)。
>
> 适用分支：`develop`（唯一开发分支）。本文按 2026-12-25 的商业版架构收敛；若本文与基线有差异，以基线为准。

## 1. 项目定位

ToughRADIUS 是使用 Go 构建的商业化 AAA 认证计费平台。NAS / BRAS / AP 将认证、计费与动态授权请求发送到 ToughRADIUS；系统负责身份认证、授权策略、在线会话、Accounting 话单、计费扣费、账务、审计、上游代理和运维管理。

系统采用单二进制部署，包含 RADIUS 数据面、Web 管理控制面、计费与商业运营模块。管理前端使用 React Admin。

**职责边界：**

- 接入层由 NAS / BRAS / AP 承担，包括 IPoE、PPPoE、无线接入、DHCP/DHCPv6、DNS 与网络引流。
- PPPoE 拨号聚合网关是独立外部系统；ToughRADIUS 通过 RADIUS / CoA 对接，不实现 PPPoE Discovery、LCP、拨号会话和内核转发。
- Portal 分为两个独立浏览器应用：Auth Portal 采集账号密码，通过 Portal V2 UDP 与 NAS 交互，由 NAS 再向 RADIUS 发起认证；Self-Service Portal 通过 ToughRADIUS 用户系统的独立认证 API 登录，提供账户与自助服务。两个 Portal 的页面、API、令牌和会话隔离。
- 真实设备、运营商 AAA、支付商户、多实例与生产部署的验收状态以架构基线为准。

## 2. 总体架构

```mermaid
flowchart TB
    U[用户终端 / 浏览器] -->|HTTP / HTTPS| AUTHWEB[Auth Portal 前端]
    AUTHWEB --> AUTHAPI[Auth Portal HTTP API]
    AUTHAPI <-->|Portal V2 UDP| NAS[NAS / BRAS / AP]
    NAS -->|RADIUS Access / Accounting| RAD[RADIUS AAA 数据面]
    NAS <-->|CoA / Disconnect 3799| RAD
    RAD <--> PX[代理 / 抄送 / Realm 路由]
    PX <--> UP[上游 RADIUS / 外部代拨网关 / 运营商 AAA]
    RAD --> ACCT[在线会话与 Accounting]
    ACCT --> BILL[计费与账务引擎]
    BILL --> PAY[支付渠道]
    U -->|HTTP / HTTPS| SELFWEB[Self-Service Portal 前端]
    SELFWEB --> SELFAPI[Self-Service Portal HTTP API]
    SELFAPI -->|服务端认证 API| IDAPI[ToughRADIUS 用户系统认证 API]
    IDAPI --> CRED[Credential / SecretVault]
    SELFAPI --> DOMAIN[用户 / 账户 / 套餐 / 账务领域服务]
    AUTHAPI --> DOMAIN
    RAD --> DB[(PostgreSQL / SQLite)]
    BILL --> DB
    DOMAIN --> DB
    APP[应用装配 / 配置 / 缓存 / 定时任务] --> RAD
    APP --> SELFAPI
    APP --> AUTHAPI
```

系统主要分为：

1. **AAA 数据面**：处理 RADIUS 报文、安全验证、认证授权、Accounting、动态授权和代理。
2. **管理控制面**：提供用户、套餐、NAS、节点、在线会话、系统配置、操作员、审计与开放 API。
3. **计费与账务域**：处理套餐额度、会话增量扣费、账本、订单、退款、账期、发票和信用控制。
4. **Auth Portal**：独立浏览器认证入口，负责账号密码采集、认证状态展示和网络下线；后端通过 Portal V2 UDP 与 NAS 交互，由 NAS 向 RADIUS 发起认证。
5. **Self-Service Portal**：独立用户自助服务入口，通过用户系统认证 API 校验账号密码，独立管理 Web 会话并调用用户、套餐、账务和支付领域服务；不调用 NAS、Portal UDP 或 RADIUS 数据面。
6. **应用基础设施**：负责数据库迁移、配置装配、缓存、定时任务、指标、Secret、License 与 Webhook。

## 3. 主要代码目录

| 目录 | 职责 | 建议入口 |
|---|---|---|
| `main.go` | 进程入口、服务装配与并行启动 | 服务启动与退出管理 |
| `config/` | 配置结构、默认值和环境变量 | `config/config.go` |
| `internal/app/` | 应用上下文、数据库、迁移、配置、缓存、任务和指标 | `app.go`、`jobs.go` |
| `internal/radiusd/` | RADIUS 认证、计费、CoA、RadSec、代理接线 | `radius_auth.go`、`radius_acct.go`、`auth_stages.go` |
| `internal/radiusd/plugins/` | 认证校验、策略、增强器、Accounting handler、EAP 和 VSA | `plugins/init.go` |
| `internal/radiusd/proxy/` | Realm 路由、上游池、认证代理、Accounting 代理和凭据转换 | `service.go` |
| `internal/billing/` | 计费引擎、对账、账本、订单和商业账务 | `engine.go`、`reconciliation.go`、`ledger.go` |
| `internal/payment/` | 微信支付、支付宝、一卡通回调验签 | Provider 实现 |
| `internal/portal/` | Portal V2 UDP 协议、会话、Challenge/Auth、MAC_QUERY | `server.go`、`service.go` |
| `internal/portalweb/` | 两个 Portal 各自的 Web 会话、安全令牌与限流组件（实现时必须隔离类型、密钥域和撤销状态） | `token.go` |
| `internal/subscriberauth/` | 用户系统独立订户认证服务与服务端 API 签名规范；只返回最小用户身份 | `service.go`、`signature.go` |
| `internal/adminapi/auth_portal.go` | Auth Portal 独立浏览器 API 路由；当前显式未就绪，后续接入 Portal V2 | `registerAuthPortalRoutes` |
| `internal/adminapi/` | 管理 API、开放 API、财务与运维 API | 路由注册与各资源 handler |
| `internal/webserver/` | Echo HTTP 服务、JWT、中间件和静态资源 | `server.go` |
| `internal/domain/` | GORM 数据模型与迁移清单 | `tables.go` |
| `internal/secretvault/` | 托管 Secret 加密、解析、轮换和审计 | Secret 服务 |
| `internal/webhook/` | Webhook 投递、签名、重试与投递账本 | Webhook 服务 |
| `web/` | React Admin 管理台，以及独立 Auth Portal / Self-Service Portal 浏览器应用 | `src/App.tsx`、`portal/auth/index.html`、`portal/self-service/index.html` |
| `miniprogram/` | 微信小程序前端 | 登录页面与 API 封装 |
| `docs/rfcs/` | RFC 原文归档 | `README.md` |

## 4. 核心业务流程

### 4.1 RADIUS Access 认证

```mermaid
sequenceDiagram
    participant NAS
    participant R as RADIUS 接入层
    participant V as 安全校验与认证管线
    participant P as Realm 代理
    participant U as 上游 AAA
    participant DB as 本地数据库

    NAS->>R: Access-Request / UDP 1812
    R->>V: 解析报文并执行认证管线
    V->>V: NAS 身份、Secret、Authenticator、MA、限流等校验
    alt 命中代理路由
        V->>P: 匹配 Realm 与上游池
        P->>U: 转换账号并以 PAP 发起上游认证
        U-->>P: Access-Accept / Access-Reject
        P-->>V: 验证上游响应并转换为本地响应
    else 本地认证
        V->>DB: 读取用户、套餐、认证来源和策略
        V->>V: 本地凭据校验与授权属性生成
    end
    V->>DB: 持久化认证授权来源与会话关联信息
    V-->>NAS: Access-Accept / Access-Reject / Access-Challenge
```

关键约束：

- 认证请求必须经过统一安全校验和认证流水线，不允许从旁路绕过 NAS 身份、Secret 或 Message-Authenticator 验证。
- 本地认证与上游代理由 Realm 路由决定；出站代理认证统一使用 PAP，不将入站 CHAP / MS-CHAP / EAP 直接透传为上游认证方式。
- 认证成功时记录认证来源快照，为后续 Accounting Start 精确关联会话提供依据。
- RADIUS 的 Access-Accept 只是 NAS 获得授权结果；最终接入放行由 NAS 执行。

### 4.2 Accounting 与会话计费

```mermaid
sequenceDiagram
    participant NAS
    participant A as Accounting 接入层
    participant H as Accounting Handler
    participant DB as 会话 / 话单存储
    participant B as 计费引擎

    NAS->>A: Accounting-Request / UDP 1813
    A->>A: 校验报文并执行去重与合规处理
    A->>H: 按 Acct-Status-Type 分发
    alt Start
        H->>DB: 精确匹配认证来源并创建在线会话
    else Interim-Update
        H->>DB: 更新累计时长与流量
        H->>B: 计算本次累计值与上次累计值的差额
        B->>DB: 幂等扣费并保存消费游标
    else Stop
        H->>DB: 结算会话并关闭在线记录
        H->>B: 结算最后一段增量
        B->>DB: 写入账务流水
    end
    A-->>NAS: Accounting-Response
```

- Start、Interim-Update、Stop 分别负责建立、更新和结算会话。
- Interim / Stop 报文通常携带累计计数器；计费引擎按增量扣费，不能把累计值重复当作本次用量。
- Accounting 的用户和会话必须能关联到此前 Access 授权快照；不能允许绕过 Access 的无来源话单直接形成有效计费会话。
- 缺失 Stop、乱序、NAS 重启和死信重放必须遵守架构基线中的状态语义；不得把对账候选伪造成真实 Stop。

### 4.3 上游代理、抄送与代拨网关

- `role=proxy` 用于同步代理认证与按配置转发 Accounting；认证结果参与 NAS 的最终响应。
- `role=replicate` 用于异步旁路抄送，不参与本地认证决策，也不能被误认为同步代理。
- Realm 路由支持域匹配、上游池与负载策略；账号映射将本地校园账号转换为运营商账号。
- 本项目向上游发起认证时统一使用 PAP；上游凭据与 NAS 凭据必须分别管理。
- 外部 PPPoE 代拨网关独立部署。无论用户通过 IPoE、PPPoE、EAP 还是 Portal 接入，只要请求经 NAS 到达本项目，都可按 Realm 规则转换后与上游 AAA / 代拨网关对接。
- 上游 Disconnect 的具体发送方式按上游配置选择 CoA/DM 或 Accounting-Stop；跨重启可靠重投等缺口以架构基线为准。

### 4.4 CoA / Disconnect

```mermaid
sequenceDiagram
    participant O as 管理员 / 上游 AAA
    participant API as 管理 API / DAS 入口
    participant T as 持久化 CoA 任务
    participant C as CoA 服务
    participant NAS

    O->>API: 强制下线 / CoA 请求
    API->>T: 校验来源并创建或关联任务
    T->>C: 领取任务并固定 Identifier
    C->>NAS: UDP 3799 Disconnect-Request / CoA-Request
    NAS-->>C: ACK / NAK / 超时
    C->>T: 按租约归属回写结果与审计
    T-->>API: 返回可确认结果或 UNKNOWN
    API-->>O: ACK / NAK / 对应错误结果
```

- NAS Secret 和上游 Secret 严格分离。
- 上游请求只能作用于其认证来源所拥有的会话；需要下发给 NAS 时，必须转发给该会话所属 NAS。
- NAS 主动发来的动态授权只按当前冻结规则更新本地会话，不得擅自反向转发给上游。
- ACK、NAK、超时、Message-Authenticator 丢弃和 UNKNOWN 必须按协议与任务状态机分别处理。具体完成度以架构基线第 9 节为准。

### 4.5 Portal Web 浏览器自助服务与 Portal V2 协议服务

- Portal Web 是浏览器 HTTP/HTTPS 应用，提供用户名/密码登录、Web 会话恢复、个人资料、账户余额、用量、流水、账单、套餐、充值订单、充值卡兑换、密码修改和 Web 退出。
- Portal Web 直接使用现有订户账号与 SecretVault 凭据服务完成 Web 身份验证；不调用 RADIUS 认证管线，不发起 Portal V2 UDP，不依赖 NAS 或 Accounting 在线记录。
- Web 会话状态只代表用户登录了自助服务，不代表网络接入在线；Web Logout 只退出 Web，不踢除网络用户。
- Portal V2 UDP 是独立协议服务，NAS / Portal 的协议交互与 RADIUS Access / Accounting 属于其他业务链路，不是 Portal Web 的前置步骤。
- Portal Web API 请求字段、会话语义与错误码以 [Portal Web API 契约](./portal-web-api.md) 为准。
- Portal Web 页面由 Go Web 服务嵌入托管，桌面与移动浏览器共用一套响应式页面。

## 5. 数据与配置

- 数据库以 PostgreSQL 为生产推荐，SQLite 用于开发或轻量部署；Schema 变更必须兼容两者。
- 数据库是配置和业务事实的持久化来源；缓存用于性能与共享状态，不得成为财务真相源。
- 认证、计费、支付、CoA、Secret、License、Webhook 和租户相关配置应通过既有配置 Schema / 管理 API 管理。
- 生产环境必须使用强随机管理 JWT 密钥与托管密钥主密钥；不得使用示例占位值。
- Redis、ClickHouse、支付、Portal、DAS 等按部署需要显式启用；未启用的可选组件不得被描述为已完成部署验收。

## 6. 源码阅读顺序

1. **启动与装配**：`main.go` → `internal/app` → 各服务启动函数。
2. **认证**：`internal/radiusd/radius_auth.go` → `auth_stages.go` → 认证插件与增强器。
3. **计费**：`radius_acct.go` → Accounting handler → `internal/billing`。
4. **代理与动态授权**：`internal/radiusd/proxy`、`coa_service.go`、`coa_task_manager.go`、`dynauth_server.go`。
5. **Portal**：`internal/portal`、`internal/portalweb`、`web/portal`。
6. **管理面**：`internal/adminapi`、`internal/webserver`、`web/src`。
7. **协议核验**：先读 [协议规范手册](./PROTOCOL-SPEC.md)，再查 `docs/rfcs/` 对应 RFC / 厂商资料。
8. **完成状态**：最后对照 [架构基线](./ARCHITECTURE-BASELINE.md)，不要根据本导读推断生产就绪程度。

## 7. 相关文档的职责

| 文档 | 定位 |
|---|---|
| [架构与开发基线](./ARCHITECTURE-BASELINE.md) | 唯一架构状态、完成度与验收基线 |
| [协议规范与业务流程手册](./PROTOCOL-SPEC.md) | 唯一协议规范、业务时序与 FreeRADIUS 对照 |
| [功能清单](./feature-checklist.md) | 产品范围和功能编号 |
| [中文路线图](./roadmap.zh.md) | 里程碑与未完成任务 |
| [客户部署与操作手册](./CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md) | 客户部署、操作、升级与排障 |
| [Portal V2 对接指南](./portal-v2-integration.md) | Portal 设备与页面对接细节 |
| [代拨网关对接契约](./dial-gateway-integration.md) | 外部代拨 / 上游 AAA 对接 |

> 历史专项开发记录仅作为当时的实现证据，不作为当前功能状态或产品边界依据。
