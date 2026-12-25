# Portal / Hotspot 对接边界

> English version: [Portal / Hotspot Integration Boundary](../en/portal-hotspot-boundary.md)

本章定义商业化交付中的 Portal / Hotspot 职责边界。

## 商业版边界（双 Portal 架构，2026-12-25 用户确认）

商业版托管两个独立浏览器 Portal，页面、HTTP API、身份认证和 Web 会话严格分离。

### 上网认证 Portal（Auth Portal）

- 独立浏览器页面负责账号密码采集、认证状态展示和网络下线。
- 浏览器通过 HTTP/HTTPS 将账号密码提交给 Auth Portal 后端。
- Auth Portal 后端通过 Portal V2 UDP（本项目 UDP 50100 ↔ NAS UDP 2000）与 NAS 进行 Challenge/Auth/Logout 交互。
- NAS 独立向 ToughRADIUS RADIUS 服务发送 Access-Request，由 RADIUS Authentication Pipeline 验证账号密码并返回 Access-Accept / Access-Reject。
- Auth Portal 不直接访问密码存储，不直接发送 RADIUS 报文，不调用 RADIUS Authentication Pipeline。
- 网络在线状态以可信 NAS/RADIUS Accounting 事实为准；Portal ACK 不等于 Accounting Start。下线通过 Portal V2 Logout 请求 NAS，最终离线状态仍以 Accounting / 在线会话事实确认为准。

### 用户自助服务 Portal（Self-Service Portal）

- 独立浏览器页面负责用户登录、个人资料、账户、套餐、用量、上网记录、账单、消费流水、充值卡、订单/支付、密码修改和设备/MAC 管理。
- 浏览器账号密码由 Self-Service Portal 后端提交给 ToughRADIUS 用户系统的独立服务端认证 API。
- 用户系统内部调用 Credential / SecretVault 验证凭据，只返回认证结果和最小用户身份；Self-Service Portal 不直接访问密码字段、CredentialSecret 或 SecretVault。
- Self-Service Portal 不调用 NAS、Portal UDP 或 RADIUS 网络认证链路。
- 两个 Portal 使用不同的 Token、Cookie、Session Manager、签名密钥域和撤销状态；不能互认登录态。Self-Service Portal 退出只清除自己的 Web 会话，不下线网络。

### 端到端关系

```text
Auth Portal 浏览器 ─HTTP/HTTPS→ Auth Portal 后端
    └─ Portal V2 UDP → NAS ─RADIUS Access/Accounting→ ToughRADIUS

Self-Service Portal 浏览器 ─HTTP/HTTPS→ Self-Service Portal 后端
    └─ 用户系统独立认证 API → Credential / SecretVault
```

当前静态页面入口分别为 `/portal/auth` 与 `/portal/self-service`，API 命名空间分别为 `/api/v1/auth-portal/*` 与 `/api/v1/self-service/*`；旧 `/portal` 仅重定向到自助服务页面。Auth Portal API 已注册但在 Portal V2 编排完成前显式返回 `503 AUTH_PORTAL_NOT_READY`。Self-Service 页面与 API 已拆分，但登录仍待切换为用户系统认证 API，改密接口也待迁移；本阶段代码未经过浏览器或设备验收。详细设计以 [架构基线](../../../docs/ARCHITECTURE-BASELINE.md) 和 [Portal Web API 契约](../../../docs/portal-web-api.md) 为准。

## 仍属外部的边界

- DHCP / DNS / DHCPv6 / Captive 302 服务器仍由 NAS 提供；仓库内参考实现默认关闭。
- Portal V3、H3C 私有方言、**PROJECT-JAVA 私有 MAC-Trigger（Type 48/49/52）**、NAS Portal Client 仍按证据门槛保持边界外，除非提供厂商抓包与互通证据。**注意**：编号同为 48/49，但本项目实现的是 Portal V2 标准 `MAC_QUERY` / `ACK_MAC_QUERY`，与私有 MAC-Trigger 不是同一协议族，编号相同不构成兼容证据。
- 短信、微信、二维码、广告页、访客营销、通用 CRM 不属于本系统；这些能力可在 NAS 前置的独立 Portal 产品中实现，再通过 RADIUS 与本项目对接。
- 认证成功不代表上线或计费开始：仍以 NAS 的 RADIUS Accounting Start 为准。

## 多实例注意

Portal V2 请求关联状态、Auth Portal 会话状态、Self-Service Portal 令牌撤销状态与限流状态必须分别评估多实例一致性。若仍使用进程内状态，多实例部署必须采用可靠的粘性路由或改为共享状态存储；不得假定两个 Portal 的会话可以共用同一状态表。
