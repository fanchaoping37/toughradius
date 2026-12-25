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
- 当前交付范围：账号密码修改、当前账号 MAC 绑定 / 解绑、当前在线终端查询、对本人指定在线终端执行 Portal V2 下线。
- 账户资料、余额、套餐、用量、账单、消费流水、充值卡、订单 / 支付及其他自助服务扩展暂不纳入本轮交付；后续按独立需求扩展。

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
- Self-Service Portal 不发起 Portal Challenge/Auth，不直接访问 NAS UDP，不发送 RADIUS Access-Request / Disconnect，也不调用 RADIUS Authentication Pipeline。仅允许已登录订户对本人当前在线 Accounting 会话显式请求网络下线；后端从 `radius_online` 记录解析所属且已登记的 Portal NAS，并发送 Portal V2 `REQ_LOGOUT`。浏览器不得传入 NAS 地址或终端 IP。
- 账号密码只在本次认证请求中传递；用户系统完成校验后不得返回密码、密码摘要、Secret 引用或可逆凭据。
- 用户系统返回稳定用户 ID、规范化用户名、账号状态和必要的最小身份信息；自助服务后端据此创建自己的会话。
- 修改密码也必须通过用户系统提供的受控凭据更新 API 完成；Self-Service Portal 不自行写密码表或 SecretVault。
- Self-Service Portal 退出只撤销自己的 Web 会话，不触发 Portal Logout 或网络下线；用户主动选择在线终端下线时才触发 Portal V2 `REQ_LOGOUT`，且最终离线状态以 Accounting 为准。

### 1.3 两个 Portal 的隔离要求

| 维度 | Auth Portal | Self-Service Portal |
|---|---|---|
| 浏览器页面 | 独立认证页面 | 独立自助服务页面 |
| 账号密码用途 | 传递给 NAS | 调用用户系统认证 API 验证 |
| 下游认证 | NAS → RADIUS | ToughRADIUS 用户认证 API |
| Portal UDP | 使用 | 仅用于本人在线会话的 `REQ_LOGOUT` |
| RADIUS 数据面 | 不直接调用；由 NAS 发起 | 不调用 |
| Web 会话 | Auth Portal 专用 | Self-Service Portal 专用 |
| 登录态互认 | 不允许 | 不允许 |
| 网络下线 | Portal UDP Logout | 仅本人指定在线会话的 Portal V2 Logout |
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

已实现路由：`POST /api/v1/internal/subscriber-auth/password`。该接口只允许 Self-Service Portal 后端使用，与浏览器 API 分离。

请求包含稳定 `user_id`、当前密码和新密码；使用独立 `TOUGHRADIUS_WEB_PORTAL_SERVICE_SECRET` 做 HMAC-SHA256 签名，签名覆盖方法、路径、时间戳和原始请求体，时间窗口为 5 分钟，body 上限 8 KiB。用户系统按 UserID 读取订户、验证当前密码，通过统一 Credential / SecretVault 服务更新托管凭据，并在事务内以旧凭据引用做并发条件更新。接口按来源 IP 和 UserID 分别限流，记录结果审计，不记录密码。

Self-Service 后端只调用该内部 API，不读取密码字段、CredentialSecret 或 SecretVault。成功后撤销当前 Web Token 和当前进程内该 UserID 的其他 Self-Service 会话，并要求重新登录；多实例间撤销一致性仍属于 M19.10。

## 3. 浏览器 HTTP API 契约

路由以当前源码注册为准。Auth Portal 的 M19.5 登录、状态和下线路由，以及 M19.7 两应用登录态隔离源码均已合入 develop，尚未测试 / 联调；Self-Service 表中标为“已接线”的路由已经注册，标为“后续”的能力仍属于 M19.8，不得误报为已实现。M19.6 登录认证切换已随 PR #7 合入 develop，M19.7 隔离改动已直接提交 develop，均尚未验证。不得覆盖已有 Portal V2 管理 API。

### 3.1 Auth Portal API

当前前缀：`/api/v1/auth-portal/:index`。`:index` 来自浏览器页面 URL 路径，例如 `/portal/auth/indexv1` 中的 `indexv1`；它不是查询参数。后端通过 `portal_nas_index` 将其解析为唯一的已启用 Portal NAS，再使用该 NAS 的登记 IP / Portal UDP 端口。

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/:index/login` | 浏览器只提交 username / password；后端执行 Challenge → Auth → AFF_ACK_AUTH |
| GET | `/:index/session` | 查询该入口与当前终端 IP 的 Portal / Accounting 状态 |
| GET | `/:index/status` | 与 session 相同的状态查询别名 |
| POST | `/:index/logout` | 通过同一 index 定位 NAS，执行 Portal Logout |

NAS 路由映射由管理员通过 `/api/v1/portal-nas-indexes` 管理。一个 index 全局唯一且只映射一个 NAS；多个不同 index 可以映射同一个 NAS。浏览器不得选择 NAS，也不得提交任意 `nas_addr` 或 `user_ip`。终端 IPv4 必须由后端依据 `RemoteAddr` 与明确配置的可信代理链解析；无法得到可信 IPv4 时拒绝请求。

登录由后端在一次 HTTP 请求内完成 CHAP Challenge 与 Authenticate，浏览器不接触 Challenge、ReqID、SerialNo 或 auth_ticket。成功收到 ACK_AUTH 后发送单向 AFF_ACK_AUTH，不等待其响应。Portal ACK 只表示 NAS 接受 Portal 交互，不代表 RADIUS Access-Accept 或 Accounting Start。

状态语义：

- `portal_accepted`：Portal 交互成功，但尚无 Accounting 在线事实。
- `online`：由匹配 NAS 与终端 IP 的 `radius_online` Accounting 在线记录确认。
- `offline`：由匹配 NAS 与终端 IP 的 Accounting Stop 记录确认。
- `rejected`：NAS 明确拒绝 Portal 交互。
- `logout_pending`：NAS 已 ACK Portal Logout；仍等待 Accounting Stop。
- `unknown`：超时、状态缺失或无法建立事实关联；不得伪装为成功或失败。

Auth Portal 的 Portal 会话关联键必须是 `(NAS IP, terminal IP)`，不能只用终端 IP；不同 NAS 网络可能重复使用相同 RFC1918 地址。Authenticate、状态查询、Logout 和 NAS 通知清理均须校验同一 NAS 关联。

### 3.2 Self-Service Portal API

当前前缀：`/api/v1/self-service`。本轮交付重点为改密、MAC 绑定管理、在线终端查询和 Portal V2 下线；购买订单 / 支付及其他自助扩展暂缓。

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/login` | M19.6 已合入 develop，登录通过 HMAC 服务身份调用 `/api/v1/internal/subscriber-auth/verify`；认证成功后以稳定 UserID 创建 Self-Service 会话。该变更已合入 develop / 未验证 |
| GET | `/session` | 恢复并验证自助服务会话 |
| POST | `/logout` | 撤销当前自助服务会话 |
| — | — | 当前资料随 `/session` 与 `/account` 响应返回；独立 `/profile` 路由尚未接线 |
| GET | `/account` | 已接线：账户余额、套餐、额度和有效期 |
| GET | `/usage` | 已接线：资产流水、账单、订单、支付记录、当前在线会话和历史 Accounting 记录（各最多 20 条） |
| GET | `/plans` | 已接线：可选套餐 |
| POST | `/orders` | 已接线：创建订单 |
| — | `/orders` | 后续：订单查询接口尚未接线；当前订单记录由 `/usage` 返回 |
| POST | `/card` | 已接线：充值卡兑换 |
| POST | `/password` | 已接线：后端调用内部受控改密 API；成功后撤销该 UserID 当前进程内 Self-Service 会话并要求重新登录 |
| GET | `/devices` | 查询当前订户自己的 MAC 绑定 |
| POST | `/devices/unbind` | 清除当前订户自己的 `radius_user.mac_addr` / `bind_mac` 并审计；不主动断开在线 NAS 会话 |
| POST | `/devices/bind` | 绑定当前订户的 MAC；规范化格式、检查其他启用账号是否已绑定，并只更新当前会话对应的 `radius_user.mac_addr` / `bind_mac` |
| GET | `/sessions` | 查询当前订户的在线 Accounting 会话（最多 100 条），返回 NAS、终端 IP、MAC、端口、流量和在线时长 |
| POST | `/sessions/:id/logout` | 对当前订户名下指定 `radius_online.id` 发起 Portal V2 `REQ_LOGOUT`；`:id` 是在线记录 ID，不接受浏览器提交 NAS IP / terminal IP |

所有业务身份均从 Self-Service Portal 自己的会话取得，不接受客户端传入 username / user_id / account_id 覆盖会话身份。

在线终端下线流程：后端先以当前会话用户名和 `radius_online.id` 查询精确在线记录；要求记录具有 `Acct-Session-Id` 和 IPv4 `Framed-IP-Address`，再从该记录的 `NAS-IP-Address`（缺失时才回退 `NAS-Packet-Src-IP-Address`）解析 NAS IPv4，并匹配数据库中 `status=enabled` 的 `portal_nas` 登记。只有该 NAS 已注册到 Portal V2 服务时才调用 `internal/portal.Service.Logout` 发送 `REQ_LOGOUT`。浏览器不得指定 NAS / IP / Acct-Session-Id；未登记 Portal NAS、地址不完整或会话不属于当前用户时拒绝下线。Portal V2 `REQ_LOGOUT` 只能按 NAS + terminal IP 定位，协议本身不携带 RADIUS `Acct-Session-Id`；因此后端还会检查同一 NAS / terminal IP 是否只对应一条当前在线会话，存在歧义时拒绝下线，避免误断其他会话。成功 ACK 返回 `logout_pending`，超时返回 `unknown`；两者都不删除或伪造 `radius_online` / Accounting 数据，页面必须继续以 Accounting 在线事实刷新状态。此操作是 Self-Service 对自身会话的授权网络控制，不是 RADIUS Disconnect，也不改变 Self-Service Logout 只撤销 Web Token 的语义。

订单创建不等于支付完成；Self-Service 当前只读取已有支付记录并创建待支付订单，不自行模拟支付成功。支付跳转 / 收银台入口仍须接入既有支付渠道能力，渠道回调和账务入账继续由既有支付闭环处理。充值卡兑换必须限流、幂等（按既有机制）并审计。

## 4. 会话、令牌与安全要求

- Auth Portal 不签发浏览器登录 Token，不使用 Cookie / localStorage / sessionStorage；其协议临时会话由 `internal/portal.Server` 按 `(NAS IP, terminal IP)` 维护，`auth_ticket` 是后端 Challenge/Auth 编排内部使用的一次性短时票据，不下发给浏览器。
- Self-Service Portal 独占 `internal/portalweb.Manager` 签发的签名 Web Token，并只存放在 `sessionStorage.selfServicePortalToken`；它不使用 Cookie。
- Auth Portal `auth_ticket` 与 Self-Service Web Token 使用不同 HMAC 派生域、不同载荷与不同验证器；两者不能互相验证。管理 JWT 也不作为任一 Portal 的浏览器会话凭据。
- 两应用限流器实例独立，限流 key 分别使用 `auth-portal:*` 与 `self-service:*` 命名空间；不得共享计数状态。
- 令牌不得包含密码、Secret、密码摘要或可逆凭据。
- Self-Service Portal 所有数据查询和写操作都必须按会话中的稳定用户 ID / 用户身份进行授权。
- 改密由用户系统内部 HMAC API 执行；Self-Service 浏览器 Handler 不得直接调用 Credential / SecretVault。
- 用户 MAC 绑定 / 解绑只操作当前用户自身 `radius_user.mac_addr` / `bind_mac`，并检查 MAC 唯一占用；解绑不代表 NAS 在线会话已断开。
- Self-Service 在线终端下线使用 Portal V2 `REQ_LOGOUT`，不是 RADIUS Disconnect；NAS 必须由所选 `radius_online` 记录解析并匹配已启用 `portal_nas`。Portal ACK 只代表 NAS 接受 Logout 请求，在线事实仍以 Accounting 为准。
- Auth Portal 的 NAS 协议会话与 Self-Service Portal 的 Web 身份会话是不同对象；Auth Portal 下线网络不会自动注销自助服务会话，Self-Service Portal 退出也不会下线网络。
- Auth Portal Logout 只执行 Portal V2 Logout；Self-Service Logout 只将当前 Web Token 加入自身撤销集合。Auth Portal 的一次性 auth_ticket 消费记录不是 Web 会话撤销集合。
- 客户端 IP 只按可信代理配置解析，用于限流和安全审计；不得把不可信 URL 参数中的 IP / MAC 当作身份凭据。
- 密码、完整 Token、兑换码、Secret、服务端认证凭据不得写入日志。
- 当前 Self-Service Token 撤销集合、两应用限流器、Auth Portal 协议临时会话与 auth_ticket 一次性消费记录均为进程内状态；不得宣称多实例共享一致。跨实例共享 / 持久化一致性属于 M19.10 验收范围。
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
                 └─ 密码 / MAC 绑定 / 在线终端 / 指定终端 Portal V2 下线
退出
  └─ POST /self-service/logout
       └─ 撤销自助服务 Web 会话；不触发 Portal UDP / 网络下线
```

## 6. 源码边界与迁移原则

当前仓库已有 Portal V2 协议服务、Self-Service Handler、令牌组件和两个独立静态页面。浏览器入口为 `/portal/auth/{index}` 与 `/portal/self-service`；Auth Portal 的 `{index}` 是 NAS 配置 URL 中的路径段，旧 `/portal` 仅重定向到 Self-Service Portal。API 分别使用 `/api/v1/auth-portal/*` 与 `/api/v1/self-service/*`，旧 `/api/v1/portal/web/*` 路由已迁移，不再作为当前契约。

目标职责建议：

- Auth Portal 页面：独立静态资源目录 `web/portal/auth/`，浏览器入口 `/portal/auth/{index}`；`{index}` 由 NAS 配置并由服务端映射到唯一 NAS。
- Self-Service Portal 页面：独立静态资源目录 `web/portal/self-service/`，浏览器入口 `/portal/self-service`；原 `web/portal/index.html` 已迁移，不再作为共享入口。
- Auth Portal Handler：负责浏览器 API 与 `internal/portal` 的协议服务编排，不直接调用 `internal/radiusd` 认证管线。
- Self-Service Portal Handler：负责浏览器 API、独立会话与业务服务调用；登录通过用户系统认证 API，不直接访问凭据存储。
- 用户系统认证 API：由用户系统拥有和实现，内部调用统一 Credential / SecretVault 能力；只返回认证结果和最小用户身份。
- `internal/portal`：继续作为 NAS Portal V2 UDP 协议实现，不把它与 RADIUS 报文处理混为一体。
- `internal/radiusd`：继续只处理 NAS 发来的 RADIUS 请求；Portal Web 不直接调用其 Authentication Pipeline。

迁移必须先盘点当前路由、静态资源映射、`internal/adminapi/portal_web.go` 的直接凭据访问、`internal/adminapi/portal.go` 的 Portal V2 管理桥接、现有令牌结构与限流状态，再拆分 Handler / 前端。不得在没有核对路由和副作用前直接重写。

### 6.1 当前静态入口与 API 接线状态（M19.5 / M19.6 / M19.7 已合入；均待验证）

- `/portal/auth/{index}`：独立 Auth Portal 页面；浏览器 API 为 `/api/v1/auth-portal/{index}/login|session|status|logout`。后端通过 NAS index 映射定位已启用 NAS，并以可信客户端 IPv4 执行 CHAP Challenge/Auth/AFF_ACK_AUTH；超时返回 unknown。Portal ACK 不作为在线事实，在线/离线由匹配 NAS 与终端 IP 的 Accounting 记录确认。
- `/portal/self-service`：独立 Self-Service Portal 页面；现有自助 API 已迁移至 `/api/v1/self-service/*`。
- `/portal` 与 `/portal/login`：仅作兼容重定向至 `/portal/self-service`，不再托管共享页面。
- Self-Service Portal 的 M19.6 已新增 `subscriberauth.APIClient`：后端向本机 HTTP listener 发起带 HMAC-SHA256 时间戳签名的服务端请求，调用 M19.3 `/api/v1/internal/subscriber-auth/verify`；只接受最小身份响应，并将稳定 `UserID` 与规范用户名写入 Self-Service 会话。登录 Handler 不再直接读取密码字段或调用 Credential / SecretVault。
- M19.7 已明确隔离策略：Auth Portal 不建立浏览器 Token / Cookie，只保留 NAS+终端 IP 协议会话和后端一次性 auth_ticket；Self-Service 独占签名 Web Token、sessionStorage 与撤销管理器。限流器实例和 key namespace 分开，Auth Portal 前端已移除无效 Bearer Token 处理。源码已合入 develop，未测试 / 未验证；密码修改仍待 M19.8，多实例一致性待 M19.10。

## 7. 明确禁止

- 不得让 Auth Portal 直接连接 RADIUS UDP 1812 / 1813。
- 不得让 Self-Service Portal 发起 Portal Challenge/Auth、直接访问 NAS UDP 或发送 RADIUS Access-Request / Disconnect；唯一允许的网络控制动作是由后端对当前订户本人在线 Accounting 会话调用 Portal V2 `REQ_LOGOUT`，且 NAS 必须从该会话记录解析并匹配已启用 `portal_nas`。
- 不得让 Self-Service Portal 直接查询密码表、凭据表或 SecretVault。
- 不得让两个 Portal 共用登录 Token、Cookie、Session Manager 或登录状态。
- 不得把 Portal UDP ACK、RADIUS Access-Accept、Accounting Start 混成一个成功状态。
- 不得把 Auth Portal 的网络下线和 Self-Service Portal 的 Web 退出混为一谈。
- 不得因为两个 Portal 共用同一个 Go 进程或数据库，就将其设计为一个 Portal 产品入口。
