# Portal Web 双应用与用户认证 API 契约

> 本文定义两个相互独立的浏览器 Portal：上网认证 Portal（Auth Portal）和用户自助服务 Portal（Self-Service Portal）。两者都通过 HTTP/HTTPS 面向浏览器，但认证路径、前端、后端 API、令牌和会话完全隔离。架构状态以 `docs/ARCHITECTURE-BASELINE.md` 为准，Portal V2 报文细节以 `docs/portal-v2-integration.md` 与 `docs/PROTOCOL-SPEC.md` 为准。

## 1. 产品边界与两条认证链路

### 1.1 上网认证 Portal（Auth Portal）

职责仅限于当前终端的上网认证交互：

- 提供独立的浏览器登录页面。
- 采集用户账号和密码，并将其交给 Auth Portal 后端。
- 后端通过 Portal V2 UDP 与 NAS 进行 Challenge / Auth / Logout 交互。
- NAS 收到 Portal 请求后，独立向 ToughRADIUS RADIUS 服务发起 Access-Request；由 RADIUS 认证管线验证账号密码并返回 Access-Accept / Access-Reject。
- 前端展示 Portal 交互状态，以及基于可信 NAS/RADIUS Accounting 事实得到的网络在线状态。
- 用户主动下线时，由 Auth Portal 后端通过 Portal V2 UDP 向 NAS 发起 Logout 请求；最终网络离线事实以 NAS Accounting Stop / 在线会话状态为准。

认证链路：

```text
浏览器
  └─ HTTP/HTTPS：提交账号密码
       └─ Auth Portal 后端
            └─ Portal V2 UDP：Challenge/Auth → NAS
                 └─ NAS
                      └─ RADIUS Access-Request → ToughRADIUS
                           └─ 认证管线校验账号密码
                      ←─ Access-Accept / Access-Reject
                 ←─ Portal V2 响应 / 状态
       ←─ HTTP/HTTPS：展示认证与在线状态
```

关键边界：

- Auth Portal 只采集和传递凭据，不直接读取用户密码存储、不调用 `credential.Manager.VerifyPassword`。
- Auth Portal 不直接向 RADIUS 发送 Access-Request，不调用 `internal/radiusd` Authentication Pipeline。
- 浏览器不得直接访问 NAS UDP；Portal UDP 由后端服务管理。
- Portal ACK、RADIUS Access-Accept 和 Accounting Start 是不同阶段的事实，不得把其中一个未经确认地等同于另一个。
- 下线使用 Portal V2 Logout，不得用 Web 会话退出替代；也不得擅自改为 RADIUS Disconnect。
- Auth Portal 的令牌和会话不得被 Self-Service Portal 接受。

### 1.2 用户自助服务 Portal（Self-Service Portal）

这是与 Auth Portal 分离的独立用户服务应用，职责包括：

- 独立的用户登录页面、登录态恢复、退出和 Web 会话管理。
- 用户资料、账户余额、套餐、额度和到期时间。
- 在线状态（如产品页面需要展示，只读使用可信会话/Accounting 数据）、上网记录和用量。
- 账单、消费流水、充值卡、订单和支付。
- 用户密码修改。
- 设备 / MAC 绑定管理（仅限已定义的用户授权业务能力）。

认证链路：

```text
浏览器
  └─ HTTP/HTTPS：提交账号密码
       └─ Self-Service Portal 后端
            └─ 服务端到服务端调用：ToughRADIUS 用户认证 API
                 └─ 用户系统调用内部凭据验证服务
                      └─ 返回认证结果 + 最小用户身份
            └─ 创建 Self-Service Portal 自己的 Web 会话
       ←─ HTTP/HTTPS：登录结果
```

关键边界：

- Self-Service Portal 不直接访问 `radius_user.password`、`password_secret_ref`、CredentialSecret、SecretVault 或其他密码存储。
- Self-Service Portal 不调用 NAS、Portal UDP、RADIUS Access-Request 或 RADIUS Authentication Pipeline。
- 账号密码只在本次认证请求中传递；用户系统完成校验后不得返回密码、密码摘要、Secret 引用或可逆凭据。
- 用户系统返回稳定用户 ID、规范化用户名、账号状态和必要的最小身份信息；自助服务后端据此创建自己的会话。
- 修改密码也必须通过用户系统提供的受控凭据更新 API 完成；Self-Service Portal 不自行写密码表或 SecretVault。
- Self-Service Portal 退出只撤销自己的 Web 会话，不触发 Portal Logout 或网络下线。

### 1.3 两个 Portal 的隔离要求

| 维度 | Auth Portal | Self-Service Portal |
|---|---|---|
| 浏览器页面 | 独立认证页面 | 独立自助服务页面 |
| 账号密码用途 | 传递给 NAS | 调用用户系统认证 API 验证 |
| 下游认证 | NAS → RADIUS | ToughRADIUS 用户认证 API |
| Portal UDP | 使用 | 禁止使用 |
| RADIUS 数据面 | 不直接调用；由 NAS 发起 | 不调用 |
| Web 会话 | Auth Portal 专用 | Self-Service Portal 专用 |
| 登录态互认 | 不允许 | 不允许 |
| 网络下线 | Portal UDP Logout | 不提供 |
| 自助服务 | 不提供 | 提供 |

可以共用底层用户、套餐、账务、支付、Accounting 查询等领域服务，但不得共用浏览器页面、登录 API、会话令牌、认证状态机或跨 Portal 的身份授权上下文。

## 2. 用户系统独立认证 API（服务端接口）

本 API 是 Self-Service Portal 与 ToughRADIUS 用户系统之间的服务端接口，不是浏览器登录 API。

### 2.1 认证接口

当前实现路由：`POST /api/v1/internal/subscriber-auth/verify`。该接口只供受信任的 Self-Service Portal 后端调用，不作为浏览器登录接口。

请求：

```json
{
  "username": "subscriber",
  "password": "..."
}
```

成功响应示意：

```json
{
  "authenticated": true,
  "subject": {
    "user_id": "12345",
    "username": "subscriber",
    "status": "enabled"
  }
}
```

失败响应统一为认证失败，不得区分用户不存在、停用、密码错误或凭据不可用等可被用于账号枚举的细节。响应不得包含密码、密码摘要、SecretVault 引用、密文或其他凭据材料。

接口要求：

- 请求头必须包含 `X-TR-Service-Timestamp`（Unix 秒）和 `X-TR-Service-Signature`（十六进制 HMAC-SHA256）。签名密钥为独立配置 `TOUGHRADIUS_WEB_PORTAL_SERVICE_SECRET`，至少 32 字节，不得与 `web.secret` 共用，也不得下发浏览器。
- 签名规范：`HMAC-SHA256(secret, method + "\\n" + path + "\\n" + timestamp + "\\n" + hex(SHA256(raw_body)))`；服务端只接受时间偏差不超过 5 分钟的请求。
- 当前 verify 操作无状态、只返回身份校验结果；接口仍须限流。生产环境必须经 HTTPS 或受控内部网络访问，并限制可访问该接口的服务端来源。
- 仅允许 Self-Service Portal 后端等受信任服务端调用；不得作为匿名公共认证接口开放。
- 使用 HTTPS，并叠加独立服务身份认证（例如服务端 HMAC / mTLS；具体机制在配置与部署设计中确定）。
- 对来源、请求大小、超时、频率和并发进行限制；记录安全审计但不记录密码。
- 认证 API 内部调用用户系统既有凭据验证能力；只有用户系统可以访问密码存储。
- 认证成功后返回稳定用户主键与最小必要属性，不返回任何凭据数据。
- 用户不存在、停用、密码错误均采用相同外部失败语义。

### 2.2 密码修改接口

建议逻辑路由：`POST /api/v1/internal/subscriber-auth/password`。

Self-Service Portal 后端将当前用户身份、当前密码和新密码提交给用户系统。用户系统验证当前密码并执行密码策略检查，再通过统一凭据管理服务更新密码。成功后应撤销或使该用户已有认证会话失效，并要求 Self-Service Portal 重新登录。

禁止 Self-Service Portal 直接更新 `radius_user` 密码字段或操作 SecretVault。

> 上述内部路由是契约建议；落地时须先检查现有路由与服务装配，避免与现有 `/api/v1/portal/*` Portal V2 管理桥接接口冲突。若在同一 Go 进程内实现，也必须保持清晰的用户系统服务接口边界，不能以直接读库代替认证 API 契约。

## 3. 浏览器 HTTP API 契约

路由以当前源码注册为准。Auth Portal 路由目前是明确未就绪的占位响应；Self-Service 表中标为“已接线”的路由已经注册，标为“后续”的能力仍属于 M19.8，不得误报为已实现。不得覆盖已有 Portal V2 管理 API。

### 3.1 Auth Portal API

当前前缀：`/api/v1/auth-portal`。路由已独立注册；M19.4 阶段所有端点明确返回 `503 AUTH_PORTAL_NOT_READY`，待 M19.5 接入 Portal V2 后实现。

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/login` | 接收账号密码，启动 Portal V2 Challenge/Auth 流程（M19.5 待实现） |
| GET | `/session` | 查询当前 Auth Portal 交互状态与可确认的网络在线状态（M19.5 待实现） |
| POST | `/logout` | 通过 Portal V2 UDP 请求 NAS 下线（M19.5 待实现） |
| GET | `/status` | 查询当前认证事务状态；不得将未知状态误报为认证失败（M19.5 待实现） |

要求：

- 浏览器只与 Auth Portal HTTP API 通信，不能自行拼装 Portal UDP 报文。
- NAS 上配置的重定向 URL 使用路径格式 `https://portal.example.com/portal/auth/indexv1`；`indexv1` 是 `/portal/auth/` 后的路径段，不是 query 参数。Auth Portal 页面从当前请求路径提取 index。浏览器登录表单只采集账号和密码，不展示 NAS 选择，也不提交 NAS IP。登录、状态查询和下线操作均沿用页面 URL 中的同一个 index；浏览器调用 Auth Portal API 时必须把该 index 一并传给后端（由 API 路径参数承载），不能依赖 Referer 推断。
- Auth Portal 后端以 `index` 查询服务端维护的 index→Portal NAS 映射，再取得已登记的 `PortalNas`。一个 index 只能映射一个 NAS IP；同一个 index 不得重复绑定到不同 NAS；不同 index 可以映射到同一个 NAS IP（例如 `indexv1`、`indexv2` 均映射到 `192.168.1.1`）。
- `index` 是 NAS 预配置的定位键，不是 NAS IP，也不是身份凭据。浏览器篡改 index 最多只能选择另一条已配置映射，不能提供任意 UDP 目标地址；后端必须校验映射存在、关联 NAS 已启用，并且只使用数据库登记的 NAS 地址/端口发送 Portal V2 UDP。未知 index、映射冲突、NAS 不存在或已禁用时必须拒绝处理，不得回退到默认 NAS 或猜测目标。
- M19.5 的 NAS 定位决策已由用户确认：采用 NAS 重定向 URL 携带的唯一 index 与服务端映射；不使用用户 IP 推断 NAS，不提供 NAS 选择，也不信任浏览器提交的 `nas_addr`。

- Auth Portal UDP 状态机的业务输入限定为终端 IP、映射得到的 NAS IP、账号和密码。index 仅用于服务端定位 NAS，不进入 Portal V2 报文；浏览器不提供 NAS IP。CHAP 流程由后端维护 Challenge、ReqID、SerialNo 等协议上下文：`REQ_CHALLENGE` → `ACK_CHALLENGE` → `REQ_AUTH` → `ACK_AUTH`，收到成功响应后发送单向 `AFF_ACK_AUTH`（该报文不等待响应）。下线使用同一 index 定位 NAS，再发送 `REQ_LOGOUT` 并等待 `ACK_LOGOUT`。复用现有 `internal/portal` 能力，禁止另建不兼容的协议实现；请求关联、超时、重试、重复报文和未知状态必须有明确语义。
- 账号密码只在当前认证事务中使用，禁止写入日志、审计明细或持久化快照。
- 认证结果状态至少区分提交中、Portal 交互成功/失败、等待网络会话确认、已在线、下线处理中、已离线和未知；具体状态映射必须服从协议证据。
- 网络在线状态以可信 NAS Accounting / 在线会话事实为准。Portal Auth ACK 不得单独证明 Accounting Start 已到达。
- 网络下线请求成功受理不等于已经离线；需以 NAS / Accounting 状态确认结果。

### 3.2 Self-Service Portal API

当前前缀：`/api/v1/self-service`。现有自助服务 Handler 已迁移至该命名空间。

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/login` | 已接线；当前仍是临时直接凭据校验，M19.6 必须切换为调用用户系统认证 API |
| GET | `/session` | 恢复并验证自助服务会话 |
| POST | `/logout` | 撤销当前自助服务会话 |
| — | — | 当前资料随 `/session` 与 `/account` 响应返回；独立 `/profile` 路由尚未接线 |
| GET | `/account` | 已接线：账户余额、套餐、额度和有效期 |
| GET | `/usage` | 已接线：资产流水、账单和订单记录；在线会话/用量明细仍需后续完善 |
| GET | `/plans` | 已接线：可选套餐 |
| POST | `/orders` | 已接线：创建订单 |
| — | `/orders` | 后续：订单查询接口尚未接线；当前订单记录由 `/usage` 返回 |
| POST | `/card` | 已接线：充值卡兑换 |
| POST | `/password` | 已接线但仍直接操作凭据存储；M19.8 必须迁移到用户系统受控改密 API |
| — | `/devices` | 后续：查询和管理当前用户授权的设备 / MAC 绑定（M19.8） |

所有业务身份均从 Self-Service Portal 自己的会话取得，不接受客户端传入 username / user_id / account_id 覆盖会话身份。

订单创建不等于支付完成；支付跳转、渠道回调、支付状态查询和账务入账必须复用既有支付与账务闭环。充值卡兑换必须限流、幂等（按既有机制）并审计。

## 4. 会话、令牌与安全要求

- Auth Portal 与 Self-Service Portal 使用不同的签名密钥域、令牌类型、Cookie / Storage 命名空间、会话撤销集合和过期策略。
- 一个 Portal 的 Token 不能在另一个 Portal 的中间件中验证通过；不能通过共享 JWT secret 或相同 issuer / audience 混淆身份。
- 令牌不得包含密码、Secret、密码摘要或可逆凭据。
- Self-Service Portal 所有数据查询和写操作都必须按会话中的稳定用户 ID / 用户身份进行授权。
- Auth Portal 的网络会话与 Self-Service Portal 的 Web 会话是不同对象；Auth Portal 下线网络不会自动注销自助服务会话，Self-Service Portal 退出也不会下线网络。
- 客户端 IP 只按可信代理配置解析，用于限流和安全审计；不得把不可信 URL 参数中的 IP / MAC 当作身份凭据。
- 密码、完整 Token、兑换码、Secret、服务端认证凭据不得写入日志。
- 多实例下令牌撤销、限流和 Portal 事务关联必须有明确一致性方案；进程内状态不能被误标为多实例可靠。
- 生产环境必须使用 HTTPS；内部认证 API 还必须有服务端身份认证和网络访问控制。

## 5. 页面与状态机

### 5.1 Auth Portal

```text
打开 Auth Portal 页面
  └─ 获取当前认证 / 网络状态
       ├─ 已在线 → 展示当前网络在线状态与下线操作
       └─ 未在线 → 展示账号密码表单
            └─ POST /auth-portal/login
                 ├─ 拒绝 / 明确失败 → 展示失败
                 ├─ 处理中 / 未知 → 展示处理中，不伪装为失败
                 └─ Portal 交互成功 → 等待 Accounting / 在线事实确认
                      └─ 已在线 → 展示在线状态
下线
  └─ POST /auth-portal/logout
       └─ Portal UDP 请求 NAS → 展示下线处理中
            └─ Accounting Stop / 在线状态确认 → 展示已离线
```

### 5.2 Self-Service Portal

```text
打开 Self-Service Portal 页面
  └─ 恢复独立 Web Token
       ├─ 无 Token → 显示自助服务登录页
       └─ 有 Token → GET /self-service/session
            ├─ 有效 → 显示自助服务首页
            └─ 无效 → 清除 Token，显示登录页
登录
  └─ POST /self-service/login
       └─ Self-Service Portal 后端调用用户系统认证 API
            ├─ 失败 → 显示通用认证失败
            └─ 成功 → 创建自助服务 Web 会话
                 └─ 账户 / 资料 / 用量 / 账单 / 套餐 / 充值 / 设备
退出
  └─ POST /self-service/logout
       └─ 撤销自助服务 Web 会话；不触发 Portal UDP / 网络下线
```

## 6. 源码边界与迁移原则

当前仓库已有 Portal V2 协议服务、Self-Service Handler、令牌组件和两个独立静态页面。浏览器入口为 `/portal/auth` 与 `/portal/self-service`；旧 `/portal` 仅重定向到 Self-Service Portal。API 分别使用 `/api/v1/auth-portal/*` 与 `/api/v1/self-service/*`，旧 `/api/v1/portal/web/*` 路由已迁移，不再作为当前契约。

目标职责建议：

- Auth Portal 页面：独立静态资源目录 `web/portal/auth/`，浏览器入口 `/portal/auth`。
- Self-Service Portal 页面：独立静态资源目录 `web/portal/self-service/`，浏览器入口 `/portal/self-service`；原 `web/portal/index.html` 已迁移，不再作为共享入口。
- Auth Portal Handler：负责浏览器 API 与 `internal/portal` 的协议服务编排，不直接调用 `internal/radiusd` 认证管线。
- Self-Service Portal Handler：负责浏览器 API、独立会话与业务服务调用；登录通过用户系统认证 API，不直接访问凭据存储。
- 用户系统认证 API：由用户系统拥有和实现，内部调用统一 Credential / SecretVault 能力；只返回认证结果和最小用户身份。
- `internal/portal`：继续作为 NAS Portal V2 UDP 协议实现，不把它与 RADIUS 报文处理混为一体。
- `internal/radiusd`：继续只处理 NAS 发来的 RADIUS 请求；Portal Web 不直接调用其 Authentication Pipeline。

迁移必须先盘点当前路由、静态资源映射、`internal/adminapi/portal_web.go` 的直接凭据访问、`internal/adminapi/portal.go` 的 Portal V2 管理桥接、现有令牌结构与限流状态，再拆分 Handler / 前端。不得在没有核对路由和副作用前直接重写。

### 6.1 当前静态入口与 API 接线状态（M19.4）

- `/portal/auth`：独立 Auth Portal 页面；`/api/v1/auth-portal/login|session|status|logout` 已注册，但当前统一返回 `503 AUTH_PORTAL_NOT_READY`，不会伪造 NAS / RADIUS 认证状态。
- `/portal/self-service`：独立 Self-Service Portal 页面；现有自助 API 已迁移至 `/api/v1/self-service/*`。
- `/portal` 与 `/portal/login`：仅作兼容重定向至 `/portal/self-service`，不再托管共享页面。
- Self-Service Portal 当前登录 Handler 仍是迁移中的旧直接凭据验证实现；M19.6 必须改为调用 M19.3 用户系统认证 API 后才能符合最终架构。当前页面与 API 路由拆分不代表认证迁移完成。

## 7. 明确禁止

- 不得让 Auth Portal 直接连接 RADIUS UDP 1812 / 1813。
- 不得让 Self-Service Portal 访问 NAS 或调用 Portal UDP。
- 不得让 Self-Service Portal 直接查询密码表、凭据表或 SecretVault。
- 不得让两个 Portal 共用登录 Token、Cookie、Session Manager 或登录状态。
- 不得把 Portal UDP ACK、RADIUS Access-Accept、Accounting Start 混成一个成功状态。
- 不得把 Auth Portal 的网络下线和 Self-Service Portal 的 Web 退出混为一谈。
- 不得因为两个 Portal 共用同一个 Go 进程或数据库，就将其设计为一个 Portal 产品入口。
