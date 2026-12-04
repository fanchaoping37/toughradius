# Portal V2 与用户 Portal Web 对接指南

> 适用于商业化 AAA 认证计费系统 `develop` 分支。本文描述的是可部署、可配置的交付面；
> 真实设备抓包互通仍由客户按 [`CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md`](./CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md) 验收。

## 1. 角色边界

- **NAS**：负责把未认证用户的浏览器重定向（302）到登录页 URL，并在 URL 上附加终端参数；
  接收本项目发出的 Portal V2 UDP 报文；自行向 ToughRADIUS 1812 发 RADIUS Access-Request；
  根据 RADIUS 结果回 ACK_AUTH 并放行/拒绝网络。
- **本系统**：**托管登录页**（NAS 上配置的 URL 就是本系统的页面地址），组装 Portal 协议报文与 NAS 交互，
  显示最终认证成功/失败，并提供用户自助服务。
- 本系统**不代发 RADIUS**、不做接入网引流（DHCP/DNS/DHCPv6 由 NAS 承担）。
- NAS 只负责「推送 URL」，**不托管登录页**；登录页、账号密码输入、结果回显、自助服务都在本系统。

```text
用户浏览器 → NAS 302 到 http://<server>/indexv1?nasip=...&wlanuserip=...&usermac=...&ssid=...&url=...
           → 本系统托管页面（/index、/indexv1、/indexv2、/indexv3 …）
           → 本系统 Portal V2 单 UDP 50100 ↔ NAS UDP 2000
           → NAS → RADIUS 1812 → ToughRADIUS
           → NAS 回 ACK_AUTH → 页面显示最终成功 / 失败
```

> **协议族辨析**：UDP 2000 / 50100 在华为/CMCC Portal V2、NAS Portal Client、
> Portal MAC-Trigger 三族协议中含义不同；RADIUS Attribute 52（`Acct-Input-Gigawords`）与
> MAC-Trigger Type 52（`NTF_MACUSER_LOGOUT`）完全不同。新增设备前先查
> [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) 第 2 节端口辨析与第 5.4 节 Profile 证据门槛。

## 2. 端口设计（采用主流商业产品，不分离）

**结论：不需要分开端口，本项目只监听一个 UDP 50100，主动发送 REQ_CHALLENGE / REQ_AUTH 也使用这个端口。**

| 方向 | 本地端口 | 对端端口 | 说明 |
|---|---|---|---|
| 接收 NAS→Portal（ACK_CHALLENGE / ACK_AUTH / NTF_LOGOUT / STATUS_NOTIFY / **REQ_MACBINDING_INFO 0x30=48** / 心跳 ACK） | **50100** | — | 单一监听 socket |
| 发送 Portal→NAS（REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT / AFF_ACK_AUTH / **ACK_MACBINDING_INFO 0x31=49**） | **50100**（源端口） | **2000** | 从同一个 socket `WriteTo` 发出 |

依据（主流商业产品事实标准）：

- 华为 `display web-auth-server configuration`：`Listening port : 2000`（设备本地监听），
  `Port / PortFlag : 50100`（Portal Server 端口）。iMaster NCE-Campus 作为 Portal Server 时
  「端口固定为 50100」；交换机/AC 的 Portal 端口默认 2000。
- 华为 `web-auth-server` 模板命令 `port port-number [all]` 的定义是
  **「配置设备向 Portal 服务器发送报文时使用的目的端口号，缺省情况下为 50100」**——
  即设备把**所有**发给 Portal Server 的报文统一发到 50100，**不是按请求源端口回包**。
  这正是必须固定单一本地端口的原因。
- H3C `portal server ... port 50100`（MAC-trigger 典型配置同样写 50100）；
  火山引擎飞连「Portal 协议端口：UDP 50100」。
- 华为 S7700 Portal V2 报文表明确：`REQ_MACBINDING_INFO 0x30`（接入设备→Portal Server，MAC 缓存查询）
  与 `ACK_MACBINDING_INFO 0x31`（Portal Server→接入设备）走同一 Portal 通道，靠 **Type 字段**区分。

因此：**接收 type 48 与主动发起 Challenge/Auth 共用同一个 50100 socket**，靠
`Type + SerialNo / ReqID` 分发，不需要也不应该拆成两个端口。
若个别厂商强制要求独立通知端口（少数资料提到 50200），应单独部署实例适配，不破坏单 socket 不变量。

设备侧配置要点：Portal Server 指向本项目 50100；设备向 Portal Server 发报文的目的端口配 50100；
RADIUS 认证/计费服务器指向本项目 1812 / 1813。

## 3. MAC 绑定信息查询（Type 48 / Type 49）

本节以用户提供的真实 Portal 报文解码结果为当前实现依据；尚未取得完整原始十六进制报文与设备型号/软件版本，因此不推断未提供的 TLV 数值或厂商扩展。

- NAS → Portal UDP 50100：`REQ_MACBINDING_INFO`（Type **48 / 0x30**）。本次原始十六进制确认固定头为 16 字节：Version(1)、Type(1)、Pap/Chap(1)、Reserved(1)、SerialNo(2)、ReqID(2)、UserIP(4)、UserPort(2)、ErrCode(1)、AttrNum(1)，TLV 从偏移 `0x10` 开始；报文开头为 `01 30`，不含 `00 00` 前缀。
- 本次 Type 48 的 TLV 数值已确认：`0x0b` / 长度 8 为六字节二进制终端 MAC；`0x0a` / 长度 6 为四字节二进制 BAS-IP；`0x30` / 长度 12 为 NAS-ID 字符串。示例 MAC 为 `7C:67:A2:C2:8C:AB`，BAS-IP 为 `172.10.3.25`，NAS-ID 为 `SX-QZY-bas`。
- Portal → NAS UDP 2000：`ACK_MACBINDING_INFO`（Type **49 / 0x31**）。**ErrCode=0 表示查询成功；ErrCode=1 表示查询失败或没有有效绑定。无论命中与否都必须返回 Type 49**，不能用“不回复”表示未绑定。
- MAC 查询只读取 RADIUS 用户数据中的 MAC 绑定字段 `radius_user.mac_addr`，并要求 `bind_mac > 0`，与 RADIUS MAC/VLAN 绑定策略共用同一份权威数据；不以独立 `portal_mac_binding` 表作为认证依据。Portal 查询与 RADIUS MacBindChecker 共用 MAC 规范化。
- MAC 绑定查询在服务端内部解析 **RADIUS 用户真实账号 `RadiusUser.Username`**，供 Portal Web bootstrap 写入签名 `binding_token`、预填锁定用户名；用户仍须提交密码，再由 Portal 发 Challenge/Auth 给 NAS。Type 49 线上响应目前只回显失败响应抓包已确认的 MAC/BAS-IP/NAS-ID 上下文 TLV 与 ErrCode；成功响应是否包含用户名 TLV 尚未确认，不能把内部查询结果等同于已确认的线上属性。
- RADIUS 普通账号认证的 `User-Name` 是用户账号；RADIUS MAC 认证则使用小写 MAC 作为 `User-Name`，并携带 `Calling-Station-Id`。MAC 认证检测和绑定比较统一规范化 User-Name 与 Calling-Station-Id，不能将普通账号认证与 MAC 认证混为一类。
- **Type 48 命中后 Portal 不因该查询主动发送 `REQ_CHALLENGE / REQ_AUTH`**。Type 48/49 查询与 Web Portal 登录是不同交换；Web Portal 用户登录仍走独立 Challenge → Auth，NAS 后续向 ToughRADIUS UDP 1812 发起 RADIUS Access-Request。
- `portal_mac_binding` 仍可作为 Portal Web 成功登录后的终端登记/管理记录，但不参与 Type 48 权威查询。旧的专用 MAC 密码配置不再用于该流程。
- **Portal 报文没有独立 MD5 Authenticator 字段**，不对 Portal Challenge/Auth、Type 48/49 或通知报文执行 RADIUS Authenticator / Message-Authenticator 校验；NAS 来源仍须通过已登记的 UDP 源 IP 与设备配置约束。Type 49 的完整原始响应抓包尚未提供，因此响应按已确认的 16 字节固定头关联字段编码，ErrCode 按 0/1 设置，响应属性布局仍需设备抓包最终确认。

## 4. 两种入口与终端信息解析

| 场景 | URL 示例 | 终端 IP 来源 | 目标 NAS 来源 |
|---|---|---|---|
| **NAS 推送**（用户被拦截） | `http://<server>/indexv1?nasip=<NAS-IP>&wlanuserip=<终端-IP>&usermac=<MAC>&ssid=<SSID>&url=<原始URL>` | URL 参数 `wlanuserip` / `uaddress`（默认信任，`trust_redirect_user_ip=true`） | 优先用 `nasip`，并**强制匹配已登记的 Portal NAS** |
| **主动访问**（用户自己输入） | `http://<server>/index` 或 `/indexv1` | 默认使用 **TCP 请求源地址**，忽略 URL IP 参数；仅反向代理 / NAT 部署显式启用 `portal.trust_client_ip_hint=true` 时，才允许受信 URL 提示覆盖 | 页面路径 `profile`（`/indexv1` → 该 `portal_nas.login_path` 对应的设备） |

组装 `REQ_CHALLENGE / REQ_AUTH` 所需的业务输入只有 **终端 IP + 账号 + 密码**；
Challenge 由服务端自动完成（CHAP），MAC / SSID / 原始 URL 只作为可选上下文与回跳，不参与必需校验。

安全约束：

- 主动访问时**忽略**任何 URL 终端 IP 参数；只有 `trust_client_ip_hint=true`（NAT/反代）才允许覆盖。
- NAS 推送时 `nasip` 必须在已启用的 `portal_nas` 白名单内，否则拒绝，避免把认证请求发到任意地址。
- `binding_token`（10 分钟、HMAC 签名）绑定终端 IP、NAS、入口模式；
  登录时若 IP 不是来自可信 NAS 推送，会复核 TCP 源地址与绑定一致。
- 回跳 URL 允许 NAS 推送的 http(s) 绝对地址或站内相对路径，仅用于浏览器端跳转，服务端不跟随；
  拒绝 `javascript:`、`data:` 与带凭据的 URL。

### 常见重定向参数别名（服务端全部兼容）

| 用途 | 接受的参数名 |
|---|---|
| 终端 IP | `user_ip` / `wlanuserip` / `userip` / `client_ip` / `ip` / `uaddress` / `user-ipaddress` / `user_ipaddress` / `wlanuseripv4` |
| NAS 地址 | `nas_addr` / `nasip` / `nas_ip` / `wlanacip` / `ac-ip` / `acip` / `ac_addr` / `basip` / `bas_ip` |
| MAC | `mac` / `usermac` / `user_mac` / `wlanusermac` / `client_mac` / `umac` / `user-mac` / `source-mac` |
| SSID | `ssid` / `wlanssid` / `wlan_ssid` |
| 原始 URL | `url` / `return` / `redirect` / `origurl` / `target_url` / `redirect-url` / `userurl` |
| 页面路径（NAS 选择器） | `profile` / `login_path` / `page` / `entry` |

华为 WAC 常用 `ac-ip` / `uaddress` / `umac` / `redirect-url` / `ssid`；
H3C 常用 `nasip` / `user-ipaddress` / `user-mac`；CMCC/城市热点常用
`wlanuserip` / `wlanacip` / `usermac` / `url`。设备 URL template 里的参数关键字按实际配置填写。

## 5. 多 NAS 页面映射（index / indexv1 / indexv2 / indexv3 …）

用户主动输入登录页时**不知道自己连的是哪台 NAS**，也可能输错成不匹配的页面。
解决办法是把「页面路径」作为 NAS 标识：

1. 在 `portal_nas` 表给每台设备配置唯一的 `login_path`：

   | 设备 | addr | login_path | NAS 上配置的登录页 URL |
   |---|---|---|---|
   | AC-1 | `10.0.0.1` | `/indexv1` | `http://<server>/indexv1?nasip=<nas-ip>&wlanuserip=<client-ip>&usermac=<mac>&ssid=<ssid>&url=<url>` |
   | AC-2 | `10.0.0.2` | `/indexv2` | `http://<server>/indexv2?...` |
   | AC-3 | `10.0.0.3` | `/indexv3` | `http://<server>/indexv3?...` |

   管理 API：`POST /api/v1/portal-nases`，字段 `login_path` 只允许 `/index` 或 `/indexv1` ~ `/indexv999`；
   管理后台「Portal 设备」页面可直接填写「登录页路径」。

2. 页面加载时读取 `location.pathname`，把 `profile=/indexv1` 等附加到
   `GET /api/v1/portal/web/bootstrap`；后端按 `login_path` 精确匹配目标 NAS。
3. NAS 推送时若 URL 带 `nasip`，以 `nasip` 白名单匹配为准（设备参数权威），页面路径仅作兜底。
4. 主动访问且存在多台 NAS 时，页面显示「选择接入设备」下拉；用户选错页面可手动切换，
   切换会更新地址栏路径并重新签发绑定令牌。
5. `/index` 是主动访问的通用入口：无 `login_path` 匹配时，可用
   `portal.default_profile` 指定默认设备，或由用户在页面上选择；只有一台设备时自动兜底。
6. 旧的 `/portal` 入口保留兼容（无 `profile`，依赖 `nasip` 或单设备兜底）。

## 6. 启用与配置

```yaml
portal:
  enabled: true
  bind_host: 0.0.0.0
  bind_port: 50100        # 单一本地 UDP 端口，收发共用（主流做法，不分离）
  nas_port: 2000          # NAS 的 Portal 监听端口
  timeout: 5
  retry: 2
  session_ttl: 600
  web_session_hours: 12            # 自助服务令牌有效期
  trust_client_ip_hint: false      # 主动访问 + NAT/反代才开启
  trust_redirect_user_ip: true     # NAS 推送时以 URL 的 wlanuserip 为准
  default_profile: ""              # /index 的默认 login_path，留空则页面选择
  mac_auth_enabled: false          # Type 48 MAC 绑定查询开关，查询 radius_user.mac_addr
  mac_binding_ttl_hours: 2         # 仅用于 Portal Web 终端登记记录，不影响 RADIUS MAC 绑定
```

环境变量：`TOUGHRADIUS_PORTAL_ENABLED / BIND_HOST / BIND_PORT / NAS_PORT / TIMEOUT / RETRY /
SESSION_TTL / WEB_SESSION_HOURS / WEB_TRUST_CLIENT_IP_HINT / WEB_TRUST_REDIRECT_USER_IP /
WEB_DEFAULT_PROFILE / MAC_AUTH_ENABLED / MAC_BINDING_TTL_HOURS`。

在 `portal_nas` 表登记设备（管理 API `/api/v1/portal-nases`）。Portal V2 不使用独立共享密钥；历史数据库列 `portal_nas.secret` 仅为迁移兼容保留，不再由管理 API 接收或返回，也不会用于报文签名或校验。NAS 必须通过已登记源地址 / 网络 ACL 限制可信来源：

```json
POST /api/v1/portal-nases
{"name":"AC-1","addr":"10.0.0.1","port":2000,"login_path":"/indexv1","status":"enabled"}
```

## 7. 登录与自助服务 API

页面加载时调用 `GET /api/v1/portal/web/bootstrap?<原查询串>&profile=<页面路径>`，服务端解析
重定向参数 / 请求源 IP、确定目标 NAS；当 MAC 绑定查询启用且终端 MAC 有唯一有效绑定时，服务端把 `RadiusUser.Username` 写入签名 `binding_token` 并返回 `bound_username`，登录页预填且锁定账号字段，用户输入密码后仍由 Portal Challenge/Auth 完成 Web 认证。
无法确定 NAS 时返回 `need_selection=true` 与 `nas_options`，页面让用户选择。
所有 `/api/v1/portal/web/*` 均免管理 JWT，但受绑定令牌 / 会话令牌保护并做限流。 生产环境必须通过 HTTPS 提供登录页和自助 API：浏览器会把账号密码提交给本系统，Portal CHAP 只保护 Portal Auth 属性，不会加密浏览器到本系统的 HTTP 链路。

```text
1. POST /api/v1/portal/web/login
   {"username":"alice@campus","password":"***","binding_token":"...","auth_mode":"chap"}
   → {"data":{"authenticated":true,"token":"...","account":{...}}}
   或 {"data":{"authenticated":false,"message":"rejected","err_code":1}}

2. GET  /api/v1/portal/web/session      Authorization: Bearer <token>   在线状态、账务摘要、在线会话
   POST /api/v1/portal/web/logout       Authorization: Bearer <token>   向 NAS 发送 REQ_LOGOUT，保留自助令牌用于状态轮询
   GET  /api/v1/portal/web/usage        账户资料、资产 / 充值流水、账单与最近订单
   GET  /api/v1/portal/web/plans        可用套餐
   POST /api/v1/portal/web/orders       下单（需 Idempotency-Key；金额取套餐价格）
   POST /api/v1/portal/web/card         充值卡充值
   POST /api/v1/portal/web/password     修改 RADIUS 密码（需当前密码；新密码写入 SM4-GCM SecretVault，不在业务表保存明文）
   GET  /api/v1/portal/web/device       查询当前账号的设备列表、当前会话 MAC 与权威绑定
   POST /api/v1/portal/web/device/unbind 解绑当前会话对应的 MAC（不接收账号或 MAC 参数）
```

**设备 MAC 自助管理（第二阶段）**：

- `GET /api/v1/portal/web/device` 从签名会话令牌取得账号，再读取该账号的 `radius_user.mac_addr` / `bind_mac`；同时返回令牌内的当前会话 MAC，并以 `radius_online` 中相同账号、终端 IP、NAS 地址的 NAS Accounting 记录交叉核验 MAC；页面只有在核验成功后才允许解绑。
- `POST /api/v1/portal/web/device/unbind` 请求体不接受 username、MAC 或用户 ID。服务端只使用令牌账号和令牌内当前会话 MAC；当前会话 MAC 必须非空，必须能在对应账号 / 终端 IP / NAS 地址的 `radius_online` 在线记录中找到相同的 NAS 上报 MAC，并且规范化后与数据库实际绑定 MAC 一致，同时 `bind_mac > 0`。仅凭浏览器重定向 URL 中的 MAC 参数不能证明物理终端身份。
- 解绑在一个数据库事务中以账号、绑定标志和规范化 MAC 做条件更新，清空 `radius_user.mac_addr`、设置 `bind_mac=0`、更新 `updated_at`，并写入 `sys_opr_log`；同时把对应 `portal_mac_binding` 终端登记记录标为 disabled。该登记表不是认证权威源。
- Type 48 查询只读取 `radius_user.mac_addr` 且要求 `bind_mac > 0`；RADIUS 的 `MacBindChecker` 读取同一 `RadiusUser` 字段。因此事务提交后 Type 48 不再命中该 MAC，RADIUS MAC 绑定校验也不再按旧 MAC 执行绑定比较。当前已有在线会话不会因此自动下线，也不会伪造 RADIUS Accounting 事件。
- 若当前会话没有 MAC、NAS Accounting 尚未确认该 MAC，或会话 MAC 与账号当前绑定 MAC 不一致，服务端拒绝解绑；页面不会允许提交该操作。并发更新导致条件更新不再命中时同样失败关闭。

**第四阶段：用户自助服务与管理端闭环**：

- `GET /api/v1/portal/web/device` 除当前绑定信息外，返回由 `portal_mac_binding` 终端登记记录与 `radius_online` 在线会话合并的设备列表；设备记录仅用于展示，不作为 Type 48 / RADIUS 绑定权威源。用户解绑入口仍只允许解绑当前签名会话 MAC，并且必须经 NAS Accounting 在线记录核验。
- 管理后台「Portal MAC绑定」详情页的「解绑用户 MAC」动作调用 `PUT /api/v1/portal-mac-bindings/:id`，在事务内核对登记 MAC 与同账号 `radius_user.mac_addr` / `bind_mac`，成功后清空 `mac_addr`、置 `bind_mac=0`、禁用终端登记并写管理员审计日志。该动作仅管理员 / 超级管理员可用。详情页「删除记录」只删除非权威的 Portal 登记历史，不等同于解绑。 管理后台「RADIUS 用户详情」另提供 `POST /api/v1/users/:id/unbind-mac`，无需依赖 Portal 登记行即可按用户权威记录解绑；同样仅管理员 / 超级管理员可用并写入管理员审计。
- `GET /api/v1/portal/web/usage` 返回当前账号的资产流水、账单、订单和账户资料；充值记录由 `recharge` 与 `card_redeem` 类型资产流水展示。下单仍只创建待支付订单；支付发起 / 支付完成闭环不由本阶段宣称完成。
- 修改密码需输入当前密码、新密码和确认密码；服务端采用当前密码条件更新，拒绝相同新旧密码，成功与失败均记录不含口令内容的审计事件。**当前 RadiusUser.Password 仍是明文兼容字段**，密码哈希化必须与 RADIUS PAP / CHAP 认证管线整体迁移，不能只在 Portal 页面单独哈希。
- 用户主动下线只向 NAS 发送 Portal `REQ_LOGOUT`；自助服务令牌继续有效，以便页面轮询状态。**网络在线状态只以 NAS 发来的 RADIUS Accounting 在线记录为准**，Portal 进程内会话仅作为辅助元数据，不能覆盖 Accounting Stop 后的离线状态。下线请求成功不等于 Accounting 已确认离线；Portal 下线不合成 RADIUS Stop。

自助服务端点只从令牌读取用户名，不接受请求里的用户名，避免越权查看他人数据。
下单金额由服务端从 `billing_plan.price_fen` 读取；支付渠道使用 `payment.default_channel`，
商户回调走 `/api/v1/billing/payments/notify` 的渠道验签（免 JWT）。

小程序仍使用管理 API 桥 `/api/v1/portal/challenge|auth|logout|session`，并保留 `auth_ticket` 绑定。

## 8. 报文与算法

- 普通 Portal V2 报文使用 16 字节固定头，全大端：`Ver(1) | Type(1) | Pap/Chap(1) | Rsv(1) | SerialNo(2) | ReqID(2) | UserIP(4) | UserPort(2) | ErrCode(1) | AttrNum(1)`，TLV 从偏移 16 开始。**Portal 协议没有独立 MD5 Authenticator 字段，也没有整包 MD5/MD5-Secret 校验流程**；不得在 Portal 头部插入 Authenticator、计算 Portal 请求/响应摘要或复用 RADIUS 的校验逻辑。
- **SerialNo / ReqID 分工（由完整交互抓包确认）**：SerialNo 按每个请求报文递增/分配，响应回显该请求的 SerialNo；REQ_CHALLENGE 的 ACK_CHALLENGE 返回 NAS 分配的 ReqID，后续 REQ_AUTH / ACK_AUTH / AFF_ACK_AUTH 沿用该 ReqID。抓包样例依次为 Challenge SerialNo=6、Auth SerialNo=7、Logout SerialNo=8；REQ_LOGOUT 的 ReqID 为 0。不得把 Challenge 的 SerialNo 复用到 Auth 和 Logout。
- CHAP 密码 = `MD5(ReqID 低 8 位 || 密码 || 16 字节 Challenge)`，放在属性 `0x04`。Challenge 属性为 `0x03`，样例长度 16 字节。
- 已由用户抓包确认的普通交互：`0x01` REQ_CHALLENGE / `0x02` ACK_CHALLENGE；`0x03` REQ_AUTH / `0x04` ACK_AUTH；`0x05` REQ_LOGOUT / `0x06` ACK_LOGOUT；`0x07` AFF_ACK_AUTH（认证成功后 Portal→NAS 的单向确认，不等待响应）；`0x08` NTF_LOGOUT（NAS→Portal）；`0x0d` ACK_NTF_LOGOUT（Portal→NAS，H3C 文档定义的强制下线通知响应）；`0x0e` Portal→NAS 心跳报文（本次抓包解码名称为 NTF_USER_HEARTBEA，H3C 资料将 Type 14 命名为 NTF_HEARTBEAT）；`0x30/0x31` REQ/ACK_MACBINDING_INFO；`0x32` NTF_MACUSER_LOGON；`0x34` NTF_MACUSER_LOGOUT。
- `0x09/0x0a` REQ_INFO / ACK_INFO 在当前代码中保留兼容常量，但本轮提供的交互抓包未包含它们；`0x81/0x82` STATUS_NOTIFY / ACK_STATUS_NOTIFY 也没有本轮抓包证据，不作为已确认消息实现或应答。
- ACK_CHALLENGE 的 Challenge 为 TLV `0x03`；REQ_AUTH 的 User-Name 为 `0x01`、CHAP 密码为 `0x04`；ACK_AUTH 失败样例携带 Session-ID `0x0b` 和 Text-Info `0x05`（如 `IPOVERFLOW`）。成功 ACK_AUTH 样例 ErrCode=0、AttrNum=0。
- Type 48 的终端 MAC 使用 `0x0b` 六字节二进制；BAS-IP 使用 `0x0a` 四字节二进制，NAS-ID 使用 `0x30` 字符串；Type 49 ErrCode=0/1，响应回显已由失败响应抓包确认的上下文 TLV。
- Type 50 上线通知 TLV：Session-ID/MAC `0x0b`、BAS-IP `0x0a`、User-Name `0x01`、NAS-ID `0x30`、NAS-Port-ID `0x50`、Session-Start-Time `0x31`、HTTP-User-Agent `0x34`。
- Type 52 下线通知 TLV：Session-ID/MAC `0x0b`、BAS-IP `0x0a`、User-Name `0x01`、NAS-ID `0x30`、Session-Stop-Time `0x32`、Session-Time `0x33`、输入/输出 Octets `0x35/0x36`、输入/输出 Packets `0x37/0x38`、输入/输出 Gigawords `0x39/0x3a`。这些数值字段在样例中均为 4 字节网络序；时间字段的 epoch/单位以及 Session-Time 的真实语义仍待厂商资料或更多样本确认，代码保留原始数值。
- **通知应答证据边界**：Type 8 NTF_LOGOUT 的响应名称 ACK_NTF_LOGOUT 已由华为/H3C 官方流程资料确认；第三方 Wireshark dissector 将其编号映射为 0x0d。当前代码发送 16 字节最小 ACK（回显 Version/AuthType/SerialNo/ReqID/UserIP/UserPort，ErrCode=0、AttrNum=0），但该目标设备的 ACK 原始抓包仍待确认。Type 14 是 Portal→NAS 心跳，不是 Type 8 的 ACK；本次样例只实现显式单向发送，不启动未确认的周期定时器。Type 50/52 只上报 Portal 通知事件，不直接改变 RADIUS Accounting 会话或用量账本。Type 52 的 Portal 计数器可用于展示/辅助对账，不能未经规则确认替代 RADIUS Accounting。
- Type 50/52 是本次用户提供的当前 Portal V2 报文证据；不要与 PROJECT-JAVA 私有 MAC-Trigger 中相同编号的另一套消息语义混淆。
- 下线：用户主动下线走 Portal REQ_LOGOUT/ACK_LOGOUT；NAS 强制下线发 NTF_LOGOUT；管理员在 ToughRADIUS 踢线走 RADIUS CoA/DM。三种操作不互相伪造对方协议的 ACK 或 Accounting 事实。

## 9. 已知限制与验收边界

- 暂不支持 V3（字段布局与安全机制需单独依据设备资料确认，不预设 SHA256 验证字）、H3C iMC 私有方言、IPv6 用户属性 0xf1、USER_SYN 同步。
- 普通 Portal V2 Challenge/Auth/Logout、Type 14 心跳通知、Type 50/52 MAC 用户通知与 Type 48/49 MAC 绑定查询均按本轮抓包使用 16 字节 Version=1 固定头，TLV 从偏移 16 开始；Portal 整包 MD5 Authenticator 的计算与校验已删除，仅保留 CHAP `ChapPassWord` 的 MD5。普通请求按每请求独立 SerialNo，认证 ReqID 从 ACK_CHALLENGE 返回并由 Auth 流程沿用。
- Type 8/50/52 的 NAS→Portal 通知字段已接入解析与事件分发；Type 8 按 H3C 官方流程回 ACK_NTF_LOGOUT(0x0d)，但目标设备 ACK 字段布局待抓包确认。Type 14 为 Portal→NAS 心跳，提供显式单向发送方法；H3C 官方文档还列出 NTF_USER_HEARTBEAT/ACK_NTF_USER_HEARTBEAT 名称，第三方 dissector 映射为 Type 15/16；本次没有抓包，不实现。Type 52 的 Session-Time 单位/基准未确认，保留原始 32 位值；Portal 计数器不替代 RADIUS Accounting。
- Type 48/49 查询 `radius_user.mac_addr` 且要求 `bind_mac > 0`，内部结果使用真实账号判定唯一绑定；Type 49 ErrCode=0/1 并回显已确认的上下文 TLV，成功响应用户名属性待抓包确认。**本轮未运行测试、构建或 lint，尚未进行真实设备互通验收**；Type 49 成功响应属性布局和 NAS 放行行为仍需设备抓包确认。
- Portal 协议会话、自助服务令牌撤销表、MAC 绑定查询并发状态在进程内存，多实例需 sticky 路由或共享缓存。
- RADIUS 用户密码当前是明文兼容字段，修改密码后仍以明文写回；密码哈希化需要同步改造 RADIUS 认证管线。
- 按项目要求，本轮未执行测试套件、构建、浏览器交互或真实设备联调。
