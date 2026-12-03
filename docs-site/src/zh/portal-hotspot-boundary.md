# Portal / Hotspot 对接边界

> English version: [Portal / Hotspot Integration Boundary](../en/portal-hotspot-boundary.md)

本章定义商业化交付中的 Portal / Hotspot 职责边界。

## 商业版边界（2026-12-03 更新）

**商业版由本系统托管用户 Portal 登录页：`/index`（主动访问通用入口）与 `/indexv1` / `/indexv2` / `/indexv3` …（每台 NAS 一个页面路径，`/portal` 仅作兼容）；NAS 只负责把浏览器重定向到该 URL 并执行接入控制。**

每个页面路径通过 `portal_nas.login_path` 映射到具体 NAS 设备，解决用户主动输入 URL 时不知道目标 NAS、或输入了与 NAS 不匹配的页面的问题；页面同时提供「选择接入设备」下拉，允许纠正后重新发起认证。

这并不改变 RADIUS 链路：Portal 页面把账号密码封装为 Portal V2 报文发给 NAS，NAS 再向本项目 UDP 1812 发
RADIUS Access-Request，最终认证结果由 NAS 的 ACK_AUTH 决定。Portal 页面不直接调用 RADIUS，也不自行放行网络。

**端口设计（采用主流商业产品做法，不分离）**：本项目只监听**单一 UDP 50100 socket**——既接收 NAS 发来的
ACK / NTF / STATUS / MAC_QUERY(0x30，type 48)，也作为主动发送 REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT /
AFF_ACK_AUTH / ACK_MAC_QUERY(0x31) 的本地源端口；目标始终是 NAS UDP 2000。华为设备命令 `port 50100` 定义的是
「设备向 Portal Server 发送报文时使用的目的端口」，不是按请求源端口回包；华为 iMaster NCE-Campus（固定 50100）、
H3C iMC、火山飞连均不拆分端口。RADIUS Access-Request 仍由 NAS 发到本项目 1812。

```text
用户浏览器 ──HTTPS──> 本项目 /index | /indexv1…（托管登录页 + 自助服务）
                         │ 单一 UDP 50100 收发共用 ↔ NAS UDP 2000
                         ▼
                   NAS / AC / WLAN 控制器 ──RADIUS 1812/1813──> ToughRADIUS
```

## 两种入口与终端信息

| 入口 | 触发方式 | 终端信息 | 目标 NAS |
|---|---|---|---|
| **NAS 推送** | 用户访问任意外网地址被 NAS 拦截，302 到配置的登录页 URL | 从 URL 参数取 `nasip` / `wlanuserip` / `usermac` / `ssid` / `url`（含华为 `ac-ip`/`uaddress`/`umac`、H3C `user-ipaddress`/`user-mac`、CMCC `wlanacip` 等别名）；`nasip` 必须与 `portal_nas` 白名单匹配 | 由 `nasip` 精确匹配 |
| **主动访问** | 用户直接输入 `http://<服务器>/index` 或 `/indexvN`，NAS 不拦截、不追加参数 | 无 URL 参数；终端 IP **只取 TCP 请求源地址**，忽略 URL 中的 IP 参数（防伪造），仅 NAT/反代场景由 `trust_client_ip_hint` 显式放开 | 由页面路径 `portal_nas.login_path` / `default_profile` 决定，或由页面下拉选择 |

组装 REQ_CHALLENGE / REQ_AUTH 发往 NAS 的业务输入只需**终端 IP + 账号 + 密码**，Challenge 由服务端自动完成。

## 职责划分

### NAS / WLAN 控制器 / Hotspot 网关负责

- 未认证用户的 HTTP/HTTPS 302、DNS 重定向、DHCP Option 160/243；
- 在设备上配置 Portal Web 登录页 URL（每台设备一个 `/indexvN`），推送时把终端 IP、NAS IP、MAC、SSID、原始 URL 等参数拼到 URL；
- Portal V2 协议交互、RADIUS Access-Request / Accounting；
- 认证前后的网络放行与会话释放。

### 本项目负责

- 托管 `/index` 与 `/indexv1`~`/indexv99`（`/portal` 兼容）登录页与自助服务页面；
- 区分两种入口解析终端信息，用签名 `binding_token` 固定终端 IP、目标 NAS、入口模式与 Profile（10 分钟）；
- 通过 `internal/portal` 组装 REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT 发给 NAS；
- 根据 NAS 返回的 ErrCode 给出最终「成功 / 失败」，成功后签发自助服务会话令牌；
- 用户只能在自助服务中访问令牌绑定的账号：在线状态、账单用量、套餐、充值卡、修改密码；
- 可选 **MAC 优先认证**：在同一 50100 socket 处理 Portal V2 标准 `MAC_QUERY 0x30`（type 48），回 `ACK_MAC_QUERY 0x31`；交互登录成功后写入 `portal_mac_binding`，不保存用户明文密码，默认关闭，需 RADIUS 侧专用 MAC 凭据与真实设备抓包验证；
- RADIUS 用户、Profile、账务、订单、审计与 CoA/Disconnect 数据。

## 仍属外部的边界

- DHCP / DNS / DHCPv6 / Captive 302 服务器仍由 NAS 提供；仓库内参考实现默认关闭。
- Portal V3、H3C 私有方言、**PROJECT-JAVA 私有 MAC-Trigger（Type 48/49/52）**、NAS Portal Client 仍按证据门槛保持边界外，除非提供厂商抓包与互通证据。**注意**：编号同为 48/49，但本项目实现的是 Portal V2 标准 `MAC_QUERY` / `ACK_MAC_QUERY`，与私有 MAC-Trigger 不是同一协议族，编号相同不构成兼容证据。
- 短信、微信、二维码、广告页、访客营销、通用 CRM 不属于本系统；这些能力可在 NAS 前置的独立 Portal 产品中实现，再通过 RADIUS 与本项目对接。
- 认证成功不代表上线或计费开始：仍以 NAS 的 RADIUS Accounting Start 为准。

## 多实例注意

Portal 协议会话与自助服务令牌撤销表目前保存在进程内存。多实例部署需要 sticky 会话路由或共享缓存，否则
Challenge/Auth 报文、MAC_QUERY 会话与令牌撤销状态可能落在不同实例上。
