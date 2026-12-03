# Portal / Hotspot 对接边界

> English version: [Portal / Hotspot Integration Boundary](../en/portal-hotspot-boundary.md)

本章定义商业化交付中的 Portal / Hotspot 职责边界。

## 商业版边界（2026-12-03 更新）

**商业版由本系统托管用户 Portal 登录页 `/portal`；NAS 只负责把浏览器重定向到该 URL 并执行接入控制。**

这并不改变 RADIUS 链路：Portal 页面把账号密码封装为 Portal V2 报文发给 NAS，NAS 再向本项目 UDP 1812 发
RADIUS Access-Request，最终认证结果由 NAS 的 ACK_AUTH 决定。Portal 页面不直接调用 RADIUS，也不自行放行网络。

```text
用户浏览器 ──HTTPS──> 本项目 /portal（托管登录页 + 自助服务）
                         │ Portal V2 UDP 50100 ↔ NAS UDP 2000
                         ▼
                   NAS / AC / WLAN 控制器 ──RADIUS 1812/1813──> ToughRADIUS
```

## 职责划分

### NAS / WLAN 控制器 / Hotspot 网关负责

- 未认证用户的 HTTP/HTTPS 302、DNS 重定向、DHCP Option 160/243；
- 在设备上配置 Portal Web 登录页 URL，并把终端 IP、NAS IP、SSID 等参数拼到 URL；
- Portal V2 协议交互、RADIUS Access-Request / Accounting；
- 认证前后的网络放行与会话释放。

### 本项目负责

- 托管 `/portal` 登录页与自助服务页面；
- 解析 NAS 重定向参数，用签名绑定令牌固定终端 IP 与 NAS 地址；
- 通过 `internal/portal` 组装 REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT 发给 NAS；
- 根据 NAS 返回的 ErrCode 给出最终“成功 / 失败”，成功后签发自助服务会话令牌；
- 用户只能在自助服务中访问令牌绑定的账号：在线状态、账单用量、套餐、充值卡、修改密码；
- RADIUS 用户、Profile、账务、订单、审计与 CoA/Disconnect 数据。

## 仍属外部的边界

- DHCP / DNS / DHCPv6 / Captive 302 服务器仍由 NAS 提供；仓库内参考实现默认关闭。
- Portal V3、H3C 私有方言、MAC-Trigger、NAS Portal Client 仍按证据门槛保持边界外，除非提供厂商抓包与互通证据。
- 短信、微信、二维码、广告页、访客营销、通用 CRM 不属于本系统；这些能力可在 NAS 前置的独立 Portal 产品中实现，再通过 RADIUS 与本项目对接。
- 认证成功不代表上线或计费开始：仍以 NAS 的 RADIUS Accounting Start 为准。

## 多实例注意

Portal 协议会话与自助服务令牌撤销表目前保存在进程内存。多实例部署需要 sticky 会话路由或共享缓存，否则
Challenge/Auth 报文与令牌撤销状态可能落在不同实例上。
