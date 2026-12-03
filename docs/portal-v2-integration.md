# Portal V2 与用户 Portal Web 对接指南

## 边界与角色

商业版由本系统**托管用户 Portal 登录页 `/portal`**，NAS 只负责把浏览器重定向到该 URL、执行 Portal 协议交互与网络放行。
RADIUS Access-Request 仍由 NAS 发出，本模块不代发；认证结果以 NAS 的 ACK_AUTH ErrCode 为准。

```text
用户浏览器 → NAS 302（携带 nasip / wlanuserip 等参数）→ 本项目 /portal
           → 本项目 Portal V2 UDP 50100 ↔ NAS UDP 2000
           → NAS → RADIUS 1812 → ToughRADIUS
           → NAS 根据 RADIUS 结果回 ACK_AUTH → 登录页显示最终成功 / 失败
```

> **协议族辨析**：UDP 2000 / 50100 在华为/CMCC Portal V2、NAS Portal Client、
> Portal MAC-Trigger 三族协议中含义不同；RADIUS Attribute 52（`Acct-Input-Gigawords`）与
> MAC-Trigger Type 52（`NTF_MACUSER_LOGOUT`）也完全不同。新增设备前先查
> [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) 第 2 节端口辨析与第 5.4 节 Profile 证据门槛。

**端口方向**：本项目监听 UDP **50100** 接收 NAS 的 ACK/NTF；REQ_CHALLENGE / REQ_AUTH /
REQ_LOGOUT 发往 **NAS UDP 2000**。设备侧把 Portal Server 指向本项目 50100，RADIUS 认证服务器指向 UDP 1812。

## 启用与 NAS 配置

```yaml
portal:
  enabled: true
  bind_host: 0.0.0.0
  bind_port: 50100      # Portal 服务器监听端口（收 NAS 的 ACK/NTF）
  nas_port: 2000        # 向 NAS 发送报文的默认端口
  timeout: 5
  retry: 2
  session_ttl: 600
  web_session_hours: 12          # 自助服务令牌有效期
  trust_client_ip_hint: false    # NAT / 反代场景才开启
```

环境变量：`TOUGHRADIUS_PORTAL_ENABLED / BIND_HOST / BIND_PORT / NAS_PORT / TIMEOUT / RETRY /
SESSION_TTL / WEB_SESSION_HOURS / TRUST_CLIENT_IP_HINT`。

在 `portal_nas` 表登记设备（管理 API `/api/v1/portal-nases`）：

```json
POST /api/v1/portal-nases
{"name":"AC-1","addr":"10.0.0.1","port":2000,"secret":"secret://PORTAL_NAS/ac-1"}
```

在 NAS 上把 Portal Web 登录页 URL 配置为（示例，具体参数名按设备 URL template 填写）：

```text
http://<portal-host>:1816/portal?nasip=<nas-ip>&wlanuserip=<client-ip>&usermac=<client-mac>&ssid=<ssid>&url=<original-url>
```

常见重定向参数别名（服务端全部兼容）：

| 用途 | 接受的参数名 |
|---|---|
| 终端 IP | `user_ip` / `wlanuserip` / `userip` / `client_ip` / `ip` |
| NAS 地址 | `nas_addr` / `nasip` / `nas_ip` / `wlanacip` / `ac-ip` / `acip` / `ac_addr` |
| MAC | `mac` / `usermac` / `user_mac` / `wlanusermac` / `client_mac` |
| SSID | `ssid` / `wlanssid` / `wlan_ssid` |
| 原始 URL | `url` / `return` / `redirect` / `origurl` / `target_url` |

**终端 IP 取值**：默认以浏览器 TCP 源地址为准，重定向参数只做一致性校验；不一致会拒绝登录。
NAT / 反向代理场景可显式设置 `portal.trust_client_ip_hint=true`，此时才以重定向参数中的终端 IP 为准。
原始 URL 只接受本站相对路径，避免开放重定向。

## 登录与自助服务 API

页面加载时调用 `GET /api/v1/portal/web/bootstrap?<原查询串>`，服务端解析重定向参数、校验 NAS 已登记，
并返回 10 分钟有效的签名 `binding_token`。后续所有调用均免管理 JWT，但受绑定令牌 / 会话令牌保护并做限流。

```text
1. POST /api/v1/portal/web/login
   {"username":"alice@campus","password":"***","binding_token":"...","auth_mode":"chap"}
   → {"data":{"authenticated":true,"token":"...","account":{...}}}
   或 {"data":{"authenticated":false,"message":"rejected","err_code":1}}

2. GET  /api/v1/portal/web/session      Authorization: Bearer <token>
   在线状态、账务摘要、RADIUS 在线会话

3. POST /api/v1/portal/web/logout       Authorization: Bearer <token>
   发送 REQ_LOGOUT 并撤销令牌

4. GET  /api/v1/portal/web/usage        资产流水与账单
   GET  /api/v1/portal/web/plans        可用套餐
   POST /api/v1/portal/web/orders       下单（需 Idempotency-Key；金额取套餐价格）
   POST /api/v1/portal/web/card         充值卡充值
   POST /api/v1/portal/web/password     修改 RADIUS 密码（需当前密码）
```

自助服务端点只从令牌读取用户名，不接受请求里的用户名，避免越权查看他人数据。
下单金额由服务端从 `billing_plan.price_fen` 读取；支付渠道使用 `payment.default_channel`，商户回调仍走
`/api/v1/billing/payments/notify` 的渠道验签。

小程序仍使用管理 API 桥 `/api/v1/portal/challenge|auth|logout|session`，并保留 `auth_ticket` 绑定。

## 报文与算法

- 版本：V2（32 字节头，全大端）；请求验证字 = `MD5(包头(Auth 清零) || 属性 || Secret)`，
  响应验证字 = `MD5(包头(Auth 替换为请求 Auth) || 属性 || Secret)`。
- CHAP 密码 = `MD5(ReqID 低 8 位 || 密码 || 16 字节 Challenge)`，放在属性 0x04。
- 消息类型：`0x01` REQ_CHALLENGE / `0x02` ACK_CHALLENGE / `0x03` REQ_AUTH /
  `0x04` ACK_AUTH / `0x05` REQ_LOGOUT / `0x06` ACK_LOGOUT / `0x07` AFF_ACK_AUTH /
  `0x08` NTF_LOGOUT / `0x09` REQ_INFO / `0x0a` ACK_INFO / `0x81` STATUS_NOTIFY。
- 下线：用户主动下线走 Portal REQ_LOGOUT；NAS 强制下线发 NTF_LOGOUT（本模块回
  `0x0e` ACK_NTF_LOGOUT 并清理会话）；管理员在 ToughRADIUS 踢线走 RADIUS CoA/DM。

## 已知限制

- 暂不支持 V3（SHA256 验证字）、H3C iMC 私有方言、IPv6 用户属性 0xf1、USER_SYN 同步。
- Portal 协议会话与自助服务令牌撤销表在进程内存，多实例需 sticky 路由或共享缓存。
- 真实设备互通与抓包复核仍需用户验收（Portal 逐字节格式无厂商公开权威全文）。
- RADIUS 用户密码当前是明文兼容字段，修改密码后仍以明文写回；密码哈希化需要同步改造 RADIUS 认证管线。
