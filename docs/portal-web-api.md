# Portal Web 登录页与 API 契约

> 本文定义商业版托管 Portal Web 的精简登录体验与 HTTP API 边界。它只约束浏览器页面、ToughRADIUS Portal Web API、Portal V2 与 RADIUS Accounting / CoA 之间的业务衔接；Portal V2 报文字段仍以 `docs/portal-v2-integration.md` 和 `docs/PROTOCOL-SPEC.md` 为准。

## 1. 产品目标与页面范围

Portal Web 是 NAS 重定向到 ToughRADIUS 托管的终端登录页。当前交付页面只解决「当前终端是否已在线、未在线时提交账号密码登录、在线时查看当前终端并主动下线」这一条最短路径。

页面只包含：

- 登录态检查与必要的状态提示。
- 未在线时的用户名、密码输入和登录按钮。
- 已在线时的当前终端信息：账号、终端 IP、Accounting MAC（仅在 NAS Accounting 已报告且匹配时显示）、上线时间、在线时长；可选展示上下行累计流量。
- 当前终端下线按钮及操作结果。
- 桌面和移动浏览器的基础响应式布局。

当前页面明确不包含：

- CHAP / PAP 选择器。Portal Web 固定使用 Portal 服务的默认 CHAP 流程；密码协议细节由后端处理。
- NAS 名称、NAS 地址、NAS 详情或 NAS 选择器。
- 多 NAS 设备下拉切换、Profile 选择提示。
- 账单、充值、套餐、账户资料、密码修改、设备管理等通用自助服务导航。这些能力可作为独立后续功能，不得混入当前登录成功页。

静态页面由 Go Web 服务嵌入并提供访问，现有 `web/portal/index.html` 为页面资源入口；页面路径仍可由 NAS 配置为 `/index` 或 `/indexvN`，路径只用于服务端识别接入设备，不在页面中展示或选择 NAS。

## 2. 核心状态与事实来源

### 2.1 在线状态

- **唯一在线权威：** RADIUS Accounting 维护的 `radius_online`。
- Portal V2 ACK_AUTH 表示 NAS 接受 Portal 认证请求，不代表 RADIUS Accounting Start 已到达，也不代表在线会话已经建立。
- 登录成功后若尚未出现对应 `radius_online`，页面显示「认证已通过，正在等待网络上线确认」，继续短时轮询；不得提前显示「已在线」。
- Portal UDP 内存会话、Portal Web Token、浏览器 sessionStorage 均不能作为在线事实。

### 2.2 当前终端身份

- 终端 IP 必须由服务端从 TCP `RemoteAddr` 解析。只有当 TCP 对端命中 `web.trusted_proxies`（IP / IPv4 CIDR allowlist）时，才读取 `X-Forwarded-For`，并从右向左跳过可信代理，取第一个非可信地址；默认 allowlist 为空，因此默认只使用 `RemoteAddr`。
- 不得直接信任浏览器提交的 `user_ip`、`wlanuserip`、`uaddress`、`X-Forwarded-For` 或其他可伪造值。当前 Bootstrap 强制忽略 URL 终端 IP 提示；NAS 重定向参数不能覆盖服务端解析出的终端 IP。
- NAS 仅由服务端根据已登记且启用的 Portal NAS 白名单解析：NAS 推送入口可用已登记的 NAS 地址提示做 allowlist 匹配；主动访问入口按请求页面路径 `portal_nas.login_path` 映射，`/index` 可使用 `portal.default_profile` 或唯一启用设备回退。
- 页面不得显示 NAS 信息，也不得允许用户选择 NAS。目标 NAS 无法唯一确定时返回明确的 `NAS_AMBIGUOUS` / `NAS_NOT_FOUND` 状态，要求管理员修正 NAS 页面路径或默认映射。
- 浏览器 URL 中的 MAC 只是不可信提示，不能单独用于定位、授权或披露某个账号的在线会话。MAC 只有在匹配到 NAS Accounting 记录后才可展示。
- Bootstrap 先按当前终端 IP 查询所有 NAS 的 `radius_online`。若候选记录为 0 条，才解析离线登录所需 NAS；恰好 1 条才可返回该记录；多条记录必须返回 ambiguous，不得任选最新记录或泄露任一账号信息。NAT、共享出口或同 IP 多终端场景无法唯一确定时，页面显示「无法唯一识别当前终端」，不展示账号和会话详情，也不允许下线。

### 2.3 当前终端下线

- 下线目标必须是 Bootstrap / Session 已唯一定位的当前终端 `radius_online` 记录。
- 使用该记录中的 NAS、User-Name、Acct-Session-Id、Framed-IP-Address、Calling-Station-Id、NAS-Port / NAS-Port-Id 等已有身份属性构造 Disconnect-Request。
- 复用现有 RADIUS CoA / Disconnect 服务、持久化 CoA task 与审计机制；不得用 Portal V2 `REQ_LOGOUT` 替代 RADIUS 网络下线，也不得新建平行的 CoA 实现。
- 不接受浏览器提交 username、RadiusOnline ID、Acct-Session-Id、NAS 地址或其他目标选择字段。目标身份来自签名终端令牌并由服务端重新查询确认。
- Disconnect-ACK 只表示 NAS 确认了下线命令；本地 `radius_online` 仍由真实 Accounting-Stop 关闭。NAK、超时或 UNKNOWN 必须保留为未确认状态，页面不能伪造离线。

## 3. HTTP API 总则

Base path：`/api/v1/portal/web`。

- Portal Web API 不使用管理端 JWT；公开入口必须限流，错误响应不得泄露其他用户或 NAS 的敏感信息。可信代理通过 `web.trusted_proxies` 配置，支持 IPv4 地址或 CIDR；环境变量为 `TOUGHRADIUS_WEB_TRUSTED_PROXIES`，多个值用逗号分隔。
- Portal Web 签名密钥使用 `web.secret`；为空或仍为 `config.DefaultWebSecret` 开发占位值时，服务端返回 `PORTAL_WEB_UNAVAILABLE` 并 fail-closed，不得使用硬编码默认密钥。
- 统一使用项目现有 `ok(data)` / `fail(...)` 响应封装。
- 服务端签发短时 HMAC 签名令牌：离线 `binding_token` 绑定终端 IP、目标 NAS、入口上下文；在线 `terminal_token` 绑定终端 IP、Accounting NAS、`RadiusOnline.ID` 与 `Acct-Session-Id`。任何 API 都不得把浏览器传来的身份字段当作权威。
- 当前精简页面只调用 `bootstrap`、`login`、`session`、`logout` 四个端点。既有 account / usage / plans / orders / card / password / device 等 API 可暂时保留供独立后续功能使用，但不属于当前页面流程。

### 3.1 GET `/bootstrap` — 页面初始化与在线状态探测

无需 Portal 登录令牌。每次页面加载首先调用此接口。

服务端处理顺序：

1. 依据 `RemoteAddr` 解析终端 IP；只有 TCP 对端命中 `web.trusted_proxies` 时才解析 `X-Forwarded-For`，从右向左跳过可信代理并取第一个非可信地址。
2. **先**按终端 IP 查询所有 NAS 的 `radius_online` 候选记录，不先要求浏览器提供 NAS 或登录令牌。
3. 0 条记录：再依据 NAS allowlist / 页面路径解析登录目标；映射唯一时返回 `offline` 与短时 `binding_token`，允许展示登录表单。
4. 1 条记录：返回 `online`、当前终端安全展示字段和短时 `terminal_token`，页面直接展示在线信息，不显示登录表单；该在线会话的 NAS 来自 Accounting 记录。
5. 多条记录：返回 `ambiguous`，不返回账号、MAC、会话或令牌，避免在 NAT / 共享 IP 场景选择错误终端。
6. 离线时 NAS 映射无法唯一确定：返回稳定错误码 `NAS_AMBIGUOUS` / `NAS_NOT_FOUND`，不显示 NAS 选择器。

成功响应数据结构：

```json
{
  "state": "online | offline | ambiguous",
  "message": "",
  "binding_token": "仅 offline 返回",
  "terminal_token": "仅 online 返回",
  "expires_in": 600,
  "session": {
    "username": "account",
    "terminal_ip": "192.0.2.10",
    "mac": "AA:BB:CC:DD:EE:FF",
    "acct_start_time": "2026-01-01T00:00:00Z",
    "acct_session_time": 3600,
    "acct_input_total": "12345",
    "acct_output_total": "67890"
  }
}
```

`session` 仅在终端 IP 唯一命中时返回；`mac` 仅展示该唯一 `radius_online` 记录中由 NAS Accounting 上报的 MAC。不得返回 RadiusOnline 主键、NAS Secret、NAS 内部配置或其他用户会话。

`expires_in` 对 offline 的 `binding_token` 为 600 秒；online 的 `terminal_token` 使用 `portal.web_session_hours` 配置的有效期。

### 3.2 POST `/login` — Portal 认证

请求体：

```json
{
  "username": "account",
  "password": "secret",
  "binding_token": "signed-terminal-binding"
}
```

- 不接受 `auth_mode`，固定走 Portal Service 默认 CHAP 流程。
- 服务端验证签名、过期时间、终端 IP 与当前请求来源一致，并再次确认当前终端仍未在线；若已在线返回 `ALREADY_ONLINE`，由页面重新执行 Bootstrap。
- NAS 目标只取自签名绑定上下文，不接受客户端覆盖。
- NAS ACK_AUTH 明确接受后，响应 `state=pending_accounting`；不签发可绕过在线检查的用户会话，不把 Portal ACK 当作 Accounting Start。
- 页面收到 pending 后重新调用 Bootstrap / Session 轮询，直到 `radius_online` 唯一出现、超时或返回歧义。

成功响应示例：

```json
{
  "authenticated": true,
  "state": "pending_accounting",
  "message": "认证请求已接受，正在等待网络上线确认"
}
```

### 3.3 GET `/session` — 当前终端在线信息刷新

请求头：

```http
Authorization: Bearer <terminal_token>
```

- 令牌来自 Bootstrap 的唯一在线响应；绑定当前终端 IP、NAS 和精确在线会话标识。
- 服务端重新读取 `radius_online`，确认该会话仍属于当前终端上下文。
- 在线记录已消失时返回 `state=offline`；候选变成多条时返回 `state=ambiguous`；不得按令牌中的用户名查询该账号的其他设备。
- 只返回当前终端字段，不返回同账号其他在线会话列表。

### 3.4 POST `/logout` — 当前终端下线

请求头：

```http
Authorization: Bearer <terminal_token>
```

请求体为空。不得接受用户、会话、NAS 或 IP 目标字段。

- 服务端验证终端令牌与当前请求来源，重新读取并确认令牌绑定的唯一 `radius_online` 记录仍存在。
- 通过现有 CoA task / `CoAService.Disconnect` / 审计路径向该记录所属 NAS 发送 Disconnect-Request。
- 响应返回 `success`、`error_code`（`DISCONNECT_NAK` / `DISCONNECT_TIMEOUT` / `DISCONNECT_UNKNOWN`）、`response_code`、`timed_out` 等实际交换结果；不删除 `radius_online`，等待 Accounting-Stop。
- 若记录已离线，返回 `state=offline`；若无法唯一定位，拒绝执行；若 NAS NAK / 超时，返回明确未确认状态。

## 4. 稳定状态与错误码

| 状态 / 错误码 | 含义 | 页面行为 |
|---|---|---|
| `online` | 当前终端唯一匹配一条 Accounting 在线记录 | 直接显示当前终端信息，不显示登录表单 |
| `offline` | 当前终端无在线记录，NAS 映射明确 | 显示用户名、密码登录表单 |
| `ambiguous` | 当前终端匹配多条在线记录 | 不显示账号/会话详情，不允许登录或下线；提示联系管理员 |
| `pending_accounting` | NAS 已接受 Portal 认证，但 Accounting Start 尚未确认 | 显示等待提示并轮询 |
| `ALREADY_ONLINE` | 登录前复查发现终端已在线 | 重新 Bootstrap 并显示在线页 |
| `NAS_AMBIGUOUS` | 服务端无法唯一解析目标 NAS | 不展示设备列表；提示管理员检查映射 |
| `NAS_NOT_FOUND` | NAS 不存在、未启用或不在 allowlist | 显示服务不可用提示 |
| `CLIENT_IDENTITY_UNRESOLVED` | 服务端无法可靠解析当前终端 IP | 不显示登录表单，不允许操作 |
| `DISCONNECT_NAK` / `DISCONNECT_TIMEOUT` / `DISCONNECT_UNKNOWN` | NAS NAK、超时或结果不确定 | 保持待确认 / 在线状态，不伪造离线 |

## 5. 页面交互状态机

```text
页面打开
  └─ GET bootstrap
       ├─ online     → 显示当前终端信息 + 下线按钮
       ├─ offline    → 显示用户名 / 密码登录表单
       ├─ ambiguous  → 显示无法唯一识别提示（无账号信息）
       └─ unavailable→ 显示服务暂不可用提示

offline
  └─ POST login
       ├─ 拒绝 / 失败 → 留在登录页并显示错误
       └─ pending_accounting → 显示等待提示，轮询 bootstrap / session
                                  ├─ online → 切换当前终端信息页
                                  ├─ ambiguous → 显示歧义提示
                                  └─ 超时 → 提示稍后刷新，不宣称在线

online
  └─ POST logout
       ├─ Disconnect-ACK → 提示 NAS 已确认，轮询 Accounting Stop
       ├─ NAK / timeout  → 显示未确认，继续按 Accounting 状态刷新
       └─ Accounting Stop → Bootstrap 返回 offline，切换登录页
```

## 6. 明确不在当前页面改造范围内

- Portal V2 UDP 协议报文格式、Challenge/Auth 状态机与 NAS 端配置协议。
- Portal Type 48/49 MAC 绑定查询及管理员 MAC 绑定管理页面。
- 通用订户自助服务（账单、充值、套餐、密码、设备列表）。
- RADIUS Accounting 数据模型与 CoA 核心服务本身；本任务只复用既有实现。
- Portal Web 多实例令牌撤销共享化等独立安全专项；本任务不得因此引入新的并行会话系统。

## 7. 关联功能与源码入口

- `TR-F006`：用户在线状态与 MAC 绑定权威数据。
- `TR-F010`：在线会话与 RADIUS Disconnect。
- `TR-F018`：Go Web 服务、嵌入式静态页面与 Portal Web API。
- 页面：`web/portal/index.html`。
- API 当前入口：`internal/adminapi/portal_web.go`。
- 终端上下文签名与入口解析：`internal/portalweb/`。
- CoA / Disconnect：`internal/radiusd/coa_service.go`、`internal/adminapi/session_actions.go`。
- 在线会话权威：`internal/domain/radius.go` 的 `RadiusOnline`。
