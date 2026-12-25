# Portal Web 浏览器端与自助服务 API 契约

> 本契约定义第一阶段 Portal Web 的浏览器交互、用户身份认证、Web 会话和订户自助服务。Portal Web 是独立的 HTTP/HTTPS 应用，不承担 NAS 接入协议职责，也不参与 RADIUS 数据面。

## 1. 产品边界

Portal Web 只负责用户与浏览器之间的 Web 交互：

- 登录、退出和 Web 会话管理；
- 用户资料与账户信息；
- 账户余额、资产流水、用量、账单与订单查询；
- 套餐浏览、充值订单创建、充值卡兑换；
- 用户修改自己的登录密码；
- PC 与移动端页面；
- Go Web 服务托管静态页面和 JSON API。

### 明确不属于本阶段

- Portal V2 / Portal UDP 报文、Challenge/Auth/Logout；
- NAS 地址识别、NAS 白名单、NAS 页面映射、NAS 选择或 NAS 信息展示；
- CHAP/PAP 模式选择；
- RADIUS Access / Accounting / CoA / Disconnect；
- 根据 `radius_online` 判断 Web 用户是否登录或在线；
- 用户退出 Web 页面时踢除网络会话；
- 依赖终端 IP、MAC、NAS 或 Accounting Session 绑定 Web 登录身份。

**Web 登录状态与网络接入状态是两种完全不同的状态。** Web 登录成功只表示用户通过了 Portal Web 的身份验证，不表示网络认证成功、终端在线或 NAS 已放行；Web 退出只清除 Portal Web 会话，不影响网络连接。

## 2. 用户身份与认证

- 用户身份沿用平台现有订户账号记录（当前领域实体为 `RadiusUser`），以用户名唯一定位。
- Portal Web 登录由 Web API 直接调用既有 `credential.Manager.VerifyPassword` 校验托管凭据；不调用 `radiusd` 认证管线，不发送 RADIUS 或 Portal 报文。
- 密码继续由现有 SecretVault / SM4-GCM 机制托管；不得读取或回退到数据库明文密码列，不得把密码写入日志或响应。
- 用户不存在、停用、密码错误时统一返回通用登录失败提示，避免枚举账号。
- 登录成功后签发独立 Portal Web 会话令牌。令牌只包含订户身份、随机 nonce 和过期时间；不得包含 NAS、终端 IP/MAC、RadiusOnline ID 或 Acct-Session-Id。
- 所有自助 API 的账号从已验证的 Web 会话取得，不接受客户端传入 username / account_id 来决定访问对象。

## 3. HTTP API

统一前缀：`/api/v1/portal/web`。所有接口使用 JSON 和项目统一响应封装。除登录、会话状态探测外，业务接口要求 `Authorization: Bearer <portal_web_session>`。

### 3.1 POST `/login` — 用户登录

请求：

```json
{ "username": "subscriber", "password": "..." }
```

成功响应数据：

```json
{
  "authenticated": true,
  "token": "<signed-web-session>",
  "expires_in": 43200,
  "profile": {
    "username": "subscriber",
    "realname": "Subscriber",
    "email": "",
    "mobile": "",
    "status": "enabled",
    "expire_time": null
  },
  "account": {}
}
```

失败时返回通用 `LOGIN_FAILED`，不得区分用户不存在、停用或密码不匹配。登录端点必须按服务端解析的客户端 IP 限流。

### 3.2 GET `/session` — Web 会话恢复

- 携带有效令牌时返回 `authenticated=true`、当前用户资料和账户摘要。
- 未登录、令牌过期或撤销时返回 HTTP 401 / `PORTAL_SESSION_REQUIRED`。
- 页面刷新后可从浏览器当前标签页会话存储恢复令牌，再调用本接口。
- 不查询 `radius_online`，不返回网络在线状态。

### 3.3 POST `/logout` — 退出 Web 登录

- 只撤销当前请求携带的 Portal Web 会话令牌。
- 返回 `{ "success": true }`。
- 不发送 Portal REQ_LOGOUT，不发送 RADIUS Disconnect，不修改 Accounting 记录，也不影响 NAS 网络连接。

### 3.4 GET `/account` — 账户与个人资料

返回当前订户的基本资料及账务账户摘要。用户身份只来自会话令牌。

### 3.5 GET `/usage` — 用量、流水、账单和订单

返回当前账务账户最近的资产流水、账单和订单。所有查询均以会话中的订户账号解析 account_id。

### 3.6 GET `/plans` — 可购买套餐

只返回已启用套餐及用户可见的产品信息。

### 3.7 POST `/orders` — 创建充值订单

请求只接受 `plan_id`；金额、账户和支付渠道由服务端配置与套餐数据决定。要求 `Idempotency-Key`。订单创建不等于支付完成；支付结果由现有支付回调闭环确认。

### 3.8 POST `/card` — 充值卡兑换

请求包含卡号与兑换码；账户由当前会话解析。必须限流、审计，日志不得记录兑换码。

### 3.9 POST `/password` — 修改登录密码

请求包含 `current_password` 和 `new_password`。服务端先校验当前密码，再通过 credential.Manager / SecretVault 更新托管凭据；成功后撤销当前 Web 会话并要求重新登录（如当前实现选择不撤销，必须在响应和契约中明确）。

## 4. 安全与会话要求

- Portal Web 签名密钥使用独立配置的 `web.secret`；为空或仍为开发占位值时 fail-closed。
- 令牌使用 HMAC-SHA256 域分离签名，具有随机 nonce 和明确过期时间。
- Web 会话不得绑定网络终端 IP、MAC、NAS 或 RADIUS Accounting 会话；客户端 IP 只用于限流和安全审计。
- 所有公开端点限流；密码、兑换码、完整令牌和密钥不得写入日志。
- 业务 API 只能访问会话所属用户的数据；不接受浏览器传入用户名或账户 ID 覆盖会话身份。
- 令牌撤销当前为进程内状态，多实例部署需要共享会话存储或粘性路由；在共享撤销机制完成前，文档必须如实标记该限制。
- HTTPS 部署应启用安全传输；不得把访问令牌写入 URL、Referer 或普通日志。

## 5. 页面状态机

```text
页面打开
  └─ 从 sessionStorage 恢复 Web token
       ├─ 无 token → 显示用户名 / 密码登录表单
       └─ 有 token → GET /session
            ├─ 有效 → 显示自助服务首页
            └─ 无效 → 清除 token，显示登录表单

登录表单
  └─ POST /login
       ├─ 失败 → 显示通用错误
       └─ 成功 → 保存 Web token，加载自助服务首页

自助服务首页
  ├─ 账户与个人资料
  ├─ 用量、流水、账单、订单
  ├─ 套餐与充值订单
  ├─ 充值卡兑换
  ├─ 修改密码
  └─ 退出 Web 登录 → POST /logout → 清除 token → 返回登录页
```

## 6. 源码边界

- 页面：`web/portal/index.html`，由 Go Web 服务嵌入并托管。
- HTTP Handler：`internal/adminapi/portal_web.go`。
- Web 签名令牌与限流：`internal/portalweb/`。
- 用户凭据：`internal/credential/` 与 `internal/secretvault/`。
- 订户与账务数据：`internal/domain/`、`internal/billing/`。
- 本阶段不得从 Portal Web Handler 调用 `internal/portal` 或 `internal/radiusd`。
