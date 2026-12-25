# ToughRADIUS 项目说明：架构与业务流转

> 本文是项目导读，面向首次接触代码的开发者与部署人员。它解释系统分层、主要请求链路和源码入口；**当前完成状态、未完成事项与验收口径只以** [架构与开发基线](./ARCHITECTURE-BASELINE.md) **为准**，协议细节只以 [协议规范与业务流程手册](./PROTOCOL-SPEC.md) 为准。
>
> 托管 Portal Web 登录页与终端会话 HTTP API 契约见 [Portal Web API](./portal-web-api.md)。
>
> 适用分支：`develop`（唯一开发分支）。本文按 2026-12-25 的商业版架构收敛；若本文与基线有差异，以基线为准。

## 1. 项目定位

ToughRADIUS 是使用 Go 构建的商业化 AAA 认证计费平台。NAS / BRAS / AP 将认证、计费与动态授权请求发送到 ToughRADIUS；系统负责身份认证、授权策略、在线会话、Accounting 话单、计费扣费、账务、审计、上游代理和运维管理。

系统采用单二进制部署，包含 RADIUS 数据面、Web 管理控制面、计费与商业运营模块。管理前端使用 React Admin。

**职责边界：**

- 接入层由 NAS / BRAS / AP 承担，包括 IPoE、PPPoE、无线接入、DHCP/DHCPv6、DNS 与网络引流。
- PPPoE 拨号聚合网关是独立外部系统；ToughRADIUS 通过 RADIUS / CoA 对接，不实现 PPPoE Discovery、LCP、拨号会话和内核转发。
- Portal 用户登录页由 ToughRADIUS 托管；NAS 负责重定向浏览器、Portal V2 / RADIUS 交互和最终接入控制。
- 真实设备、运营商 AAA、支付商户、多实例与生产部署的验收状态以架构基线为准。

## 2. 总体架构

```mermaid
flowchart TB
    U[用户终端] --> NAS[NAS / BRAS / AP]
    NAS -->|RADIUS 1812 / 1813| RAD[RADIUS AAA 数据面]
    NAS <-->|CoA / Disconnect 3799| RAD
    RAD <--> PX[代理 / 抄送 / Realm 路由]
    PX <--> UP[上游 RADIUS / 外部代拨网关 / 运营商 AAA]
    RAD --> ACCT[在线会话与 Accounting]
    ACCT --> BILL[计费与账务引擎]
    BILL --> PAY[支付渠道]
    U --> WEBPORTAL[托管用户 Portal 页面]
    WEBPORTAL <-->|签名令牌 / Portal API| ADMIN[管理 API 与 Web 服务]
    NAS <-->|Portal V2：本机 UDP 50100 ↔ NAS UDP 2000| PORTAL[Portal 协议服务]
    PORTAL <--> ADMIN
    RAD --> DB[(PostgreSQL / SQLite)]
    BILL --> DB
    ADMIN --> DB
    APP[应用装配 / 配置 / 缓存 / 定时任务] --> RAD
    APP --> ADMIN
    APP --> BILL
```

系统主要分为：

1. **AAA 数据面**：处理 RADIUS 报文、安全验证、认证授权、Accounting、动态授权和代理。
2. **管理控制面**：提供用户、套餐、NAS、节点、在线会话、系统配置、操作员、审计与开放 API。
3. **计费与账务域**：处理套餐额度、会话增量扣费、账本、订单、退款、账期、发票和信用控制。
4. **Portal 域**：提供 Portal V2 协议交互、托管登录页面和用户自助服务。
5. **应用基础设施**：负责数据库迁移、配置装配、缓存、定时任务、指标、Secret、License 与 Webhook。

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
| `internal/portalweb/` | Portal Web 绑定令牌、自助会话令牌、入口解析和限流 | `binding.go` |
| `internal/adminapi/` | 管理 API、开放 API、财务与运维 API | 路由注册与各资源 handler |
| `internal/webserver/` | Echo HTTP 服务、JWT、中间件和静态资源 | `server.go` |
| `internal/domain/` | GORM 数据模型与迁移清单 | `tables.go` |
| `internal/secretvault/` | 托管 Secret 加密、解析、轮换和审计 | Secret 服务 |
| `internal/webhook/` | Webhook 投递、签名、重试与投递账本 | Webhook 服务 |
| `web/` | React Admin 管理台与托管用户 Portal 页面 | `src/App.tsx`、`portal/` |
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

### 4.5 Portal Web 与 Portal V2

- NAS 将浏览器重定向到本系统托管的用户登录页面；页面首先调用 Bootstrap 检查当前终端状态。
- Bootstrap 以服务端解析的终端 IP 查询所有 NAS 的 `radius_online`：唯一命中时直接展示当前终端信息，不显示登录表单；多条候选时返回歧义且不披露账号 / 会话；零命中时才根据 NAS allowlist 与页面路径映射解析登录目标并展示用户名 / 密码表单。
- 当前终端 IP 使用 TCP `RemoteAddr`；浏览器 URL 中的 `wlanuserip/uaddress/user_ip` 不作为身份依据。默认 `web.trusted_proxies` 为空，只使用 `RemoteAddr`；显式配置 IPv4 / CIDR allowlist 后，才从可信代理的 X-Forwarded-For 链解析客户端地址。NAS 地址提示只用于匹配已登记 NAS，不展示给用户，也不提供 NAS 选择器。
- 页面不提供 CHAP/PAP 选择；Login 固定使用 Portal Service 默认 CHAP。Portal ACK_AUTH 只表示 NAS 接受认证请求；页面继续等待 RADIUS Accounting Start，只有 `radius_online` 唯一出现才显示已在线。
- 当前终端下线通过现有 RADIUS CoA / Disconnect task 对精确会话发送 Disconnect-Request；不使用 Portal `REQ_LOGOUT` 代替网络下线，且等待真实 Accounting-Stop 后才显示离线。
- Portal 服务使用单一 UDP 50100 socket 与 NAS UDP 2000 交互；Portal V2 使用 16 字节固定头 + TLV，不含独立 MD5 Authenticator，也不执行整包 MD5 + Secret 校验；CHAP 的 MD5 仅用于 `ChapPassWord`。
- NAS 自行向 RADIUS 1812 发起 Access-Request；Portal 服务不代替 NAS 发 RADIUS，也不直接放行网络。
- 当前页面只包含登录表单、登录状态提示、当前终端信息和当前终端下线按钮。账单、充值、套餐、账户资料、密码修改和设备管理可作为独立后续自助功能，不属于当前精简成功页。
- HTTP API 的状态、请求 / 响应字段和错误码以 [Portal Web API 契约](./portal-web-api.md) 为准。
- Portal MAC_QUERY 标准消息与 PROJECT-JAVA 私有 MAC-Trigger 是不同协议族，不得因 Type 编号相同而混用。
- 设备逐字节兼容、可信代理部署和多实例 sticky 路由仍须按架构基线验收。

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
