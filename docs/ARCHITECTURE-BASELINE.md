# ToughRADIUS 架构与开发基线

> **当前唯一有效的架构与开发状态文档**
> 更新日期：2026-12-25
> 仓库：`fanchaoping37/toughradius`（上游 `talkincode/toughradius`）
> 开发分支：`develop`（唯一开发分支；`dev-freeradius-compare` 已完成工作已全量快进合并至 develop，不再使用）
> Portal Web 代码基准：`def37c78`（M19.8 订户改密、MAC 绑定管理、在线终端查询与 Portal V2 下线源码及页面，已提交 develop）；M19.5–M19.8 当前源码均待验证，未运行测试、gofmt、编译、构建、Lint、服务启动、浏览器或设备联调。
> 参考范式：用户提供的 Java 版《Radius-Vue-Plus 架构与开发基线》与《协议规范与业务流程手册》。
> 本文合并此前四批二开的设计说明，历史审查证据见 `docs/freeradius-comparison.md`、
> `docs/campus-aaa-second-dev.md`、`docs/campus-aaa-fourth-dev.md`、
> `docs/portal-v2-integration.md`、`docs/dial-gateway-integration.md`（代拨网关对接契约）。
> 协议层另见唯一有效手册 [`docs/PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md)：与本文并列、维度不同，
> 本文管架构状态与验收口径，协议手册管线上规范、业务流程与已知偏差。
>
> **2026-12-01 追加（本轮性质）**：本轮按 `docs/PROTOCOL-SPEC.md` 推进认证来源快照、Accounting Start 精确关联及 3799 双来源入口；本轮未运行测试、编译或联调。EAP 认证按用户要求暂缓，不纳入当前开发任务。此前按偏差表推进
> **D1 / D2 / D3 / D4 / D5 / D6 / D9**：① 对账不再合成 Stop，只写 `STOP_MISSING` 离线候选（D1，`b235bb3…`）；
> ② 出站代理统一 PAP（D2）；③ 正常 Accounting 路径按会话增量计费接线（D3）；
> ④ 上游强制下线按 `disconnect_mode` 选择 DM 或 Accounting-Stop（D4）；
> ⑤ MA 默认 `enforce`、EAP 强制 MA、代理上游响应 MA 核验（D5，`b235bb3…`）；
> ⑥ 认证侧 RFC 5080 精确响应缓存与 Proxy-State 回送（D6，`8f88b9d…`）；
> ⑦ 类型化 Secret 分类、SM4-GCM 密文完整性、版本轮换与审计（D9，`8f88b9d…`）。
> 已完成项均有单元测试；**尚未做真实设备 / 商户联调**，按第 1.3 节仍标"待验证"。
> 2026-11-27 的 7 条业务冻结语义继续有效。
>
> **2026-12-01 追加（本轮性质）**：补齐**账务商业化闭环**——账期结算 `billing_statement`、
> 发票 `billing_invoice`、信用控制 `billing_credit_event`、账单 CSV 导出；欠费自动停机通过
> `SessionTerminator` 注入 `radiusd.AccountSessionTerminator`，经 durable `radius_coa_task` 发
> RFC 5176 Disconnect；周期任务 `SchedCreditControl` 默认 opt-in。账单/发票/信用事件 API 与
> 前端只读列表同步。仍待账单侧金额核对、商户回调联调、并发压测。

---

## 1. 文档效力与状态定义

### 1.1 效力优先级

本文是当前架构与开发状态的唯一权威文档。发生冲突时按以下顺序判断：

1. 当前 `develop` 分支代码、`config/config.go`、`internal/domain/tables.go`；
2. 用户在项目讨论中明确确认的业务规则；
3. 本文的状态矩阵与已冻结架构决策；
4. RFC / IANA / FreeRADIUS 3.2.x / 厂商协议与用户提供的参考资料；
5. 历史专项文档与批处理说明（仅作证据，不与本文冲突解释）。

> **协议层补充（2026-11-27）**：线上协议结构、字段语义、交互顺序、安全校验、失败处理、
> 协议族端口辨析与已知偏差，以唯一有效手册 [`docs/PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) 为查证入口。
> 该手册的规范条文用于判断"实现是否合规"，**不用于判定"功能是否已完成"**；
> 完成度一律以本文状态矩阵与源码为准。两文并列、维度不同，均禁止创建并存版本。

> **冲突解释（2026-11-27 澄清轮）**：`docs/campus-aaa-fourth-dev.md` 等历史专项文档中
> 把 DHCP/DNS/DHCPv6/Captive 写作"本项目二开能力"、把 PPPoE 代拨写作拨号用户专属、
> 或把 CHAP/MSCHAPv2 写作上游转发方式的描述，**一律以本文第 2.1 / 7.2 / 11 节的冻结边界为准**；
> 那些文档仅保留为当时的实现证据，不作为当前架构口径。

### 1.2 状态定义

| 状态 | 含义 |
|---|---|
| **已实现（静态代码）** | 代码存在对应实现且有单元测试；不代表真实设备验收通过 |
| **已接线** | 除实现外，已被 `main.go` / 管线 / 路由实际调用，进入运行路径 |
| **部分实现** | 模型、协议原语或部分业务链存在，但闭环不完整 |
| **库已实现未接线** | 包可编译、有测试，但生产入口无引用（孤儿包），不能视为产品能力 |
| **未实现** | 当前分支未发现可用实现，或仅有常量 / 接口契约 |
| **待验证** | 代码存在，但未完成编译、自动化测试、数据库迁移、压力测试或真实设备联调 |
| **暂缓** | 用户已要求暂不实现，未经重新确认不得擅自推进 |

### 1.3 基线更新规则（强制）

> 这是后续所有开发的对照基准。必须遵守：
>
> 1. **开发前对照**：任何新功能开始前，先读本文第 2、18、19 节，确认目标能力现有状态，禁止重复建设。
> 2. **开发后更新**：每次提交代码后，必须同步更新本文——① 更新头部"基准提交"；② 修改相关功能域状态；
>    ③ 在文末"基线变更记录"追加一行；④ 如新增模块，补入第 2.2 模块职责表与第 14 数据模型表。
> 3. **旧的删除**：本文是唯一有效基线。**禁止**创建 `ARCHITECTURE-BASELINE-v2.md`、
>    `架构基线-2026xxxx.md` 等并存版本；历史状态只保留在文末变更记录中，旧文件一律删除。
> 4. **禁止夸大**：静态源码、接口契约、数据库表、监听端口或设计文档都不能单独证明业务闭环或生产就绪。
>    未执行验证的能力必须标记"待验证"。

---

## 2. 产品定位与总体架构

### 2.1 定位

ToughRADIUS 的最终目标是**可私有化部署、可多租户运营、可扩展集成的商业化校园网 AAA 认证计费平台**，
不是单一 RADIUS daemon，也不把 DHCP/DNS/NAT/DPI/**PPPoE 拨号**/**接入网引流**塞进 RADIUS 实时核心。

**边界冻结（2026-11-27 用户确认，含本轮 7 条澄清）**：

1. 校园认证计费系统只承担用户/套餐/账务/计费/策略/管理台，以及通过
   **RADIUS（1812/1813）与 CoA/DM（3799）对接上游 RADIUS、代拨网关与运营商 AAA**。
2. **PPPoE 代拨聚合网关是独立开发、独立部署的外部系统**——PPPoE Discovery（PADI/PADO/PADR/PADS）、
   LCP/IPCP、拨号会话态与内核转发均**不属于本项目**；据此已删除误置的 `internal/pppoe` 包。
3. **接入层（IPoE / PPPoE / EAP / Portal Web）由 NAS 完成**，内网用户经 NAS 统一把认证请求送到本项目
   RADIUS（1812/1813）。本项目与"用户以何种方式接入"解耦。
4. **代拨不是拨号用户的专利**：所有经 NAS 送到本项目的认证（IPoE、PPPoE、EAP、Portal Web 等）
   均可在 `proxy_dispatch` 中把校园账号转换为运营商账号，转发给**外部代拨网关 / 上游运营商 AAA**，
   使用 **CoA 或 RADIUS 协议**对接。链路为 `NAS → 本项目 RADIUS → 外部代拨网关（外部系统，非本项目实现）`。
5. **出站上游统一 PAP**：本项目 → 上游 RADIUS / 代拨网关 / 运营商 AAA 的认证一律使用
   `User-Name + User-Password`（PAP），**不使用 CHAP / MS-CHAPv2**，也不做有状态 EAP 中继；
   EAP 等入站方式在本地终结后，以 PAP 重新构造上游请求。详见第 7.2 / 11.2 节。
6. **接入网引流属于 NAS**：DHCP/DHCPv6 地址推送、Option 160/243（Portal URL）、Option 82、
   DNS 重定向、Captive 302 均由 NAS 给用户推送并在 NAS 上配置 **Portal Web 登录页 URL**；
   本项目不提供这些 Server，不负责把用户引到登录页。详见第 11.1 节。
7. 代拨网关作为 RADIUS Client 时可登记于 `net_nas`；作为上游 AAA 时登记于 `radius_upstream`，
   两种部署形态都只走 RADIUS/CoA。对接契约见 `docs/dial-gateway-integration.md`。

当前代码是在开源 Go RADIUS 服务器（ants 协程池 + GORM + Echo）基础上，经四批二开扩展而来。

### 2.2 控制面与数据面

- **管理控制面**：`internal/adminapi` + `internal/webserver` + `web/`——用户、租户节点、NAS、身份凭据、
  套餐订阅、权限、审计、配置发布与运维管理。
- **AAA 数据面**：`internal/radiusd`——RADIUS UDP 接入、协议解码、安全验证、认证/授权、Accounting 接收、
  动态授权、RadSec、代理转发。
- 两者在**同一 Go 单二进制进程**中，通过 `main.go` 的 `errgroup` 并行启动；不拆微服务。
- 数据库是配置权威源；`internal/app` 提供动态配置与 TTL 缓存刷新。Redis 仅作可选缓存，
  不得成为唯一可靠事件源或财务真相源。

### 2.3 模块职责

| 包 | 职责 | 接线状态 |
|---|---|---|
| `internal/radiusd` | 认证/计费管线、CoA、DynAuth、RadSec、registry、repository、代理 | 已接线 |
| `internal/radiusd/proxy` | realm 匹配、上游池、凭据转换、转发/抄送客户端 | 已接线 |
| `internal/radiusd/plugins/eap` | 已有 EAP 代码保留；本阶段暂缓，不纳入商业版当前验收范围 | 暂缓 |
| `internal/radiusd/plugins/accounting` | Start/Interim/Stop/NAS-On/Off handler、报文合规 | 已接线 |
| `internal/domain` | 45 个 GORM 实体与迁移清单（含 `portal_mac_binding`） | 已接线 |
| `internal/app` | 应用装配、迁移、动态配置、缓存刷新、cron、metrics | 已接线 |
| `internal/adminapi` | `/api/v1` 管理 REST + 开放 API HMAC 鉴权 | 已接线 |
| `internal/webserver` | Echo HTTP/HTTPS、嵌入式 React UI、JWT、captive 中间件 | 已接线 |
| `internal/portal` | 华为/CMCC Portal V2 **单一 UDP 50100**（收发共用，源端口也是 50100；目标 NAS 2000）、Challenge/Auth/Logout、AFF_ACK_AUTH、Type 8 NTF_LOGOUT + Type 13 ACK_NTF_LOGOUT、Type 14 Portal→NAS 心跳、Type 50/52 NAS 通知、Type 48/49 MAC 绑定查询、auth_ticket | 源码按 16 字节头、逐请求 SerialNo/认证 ReqID 与抓包字段实现；通知只解析分发、不猜 ACK；未测试、待真实设备验收 |
| `internal/portalweb` | Self-Service 专用签名 Web 会话管理器，以及供两个应用分别实例化的客户端 IP 解析 / 限流基础组件 | `Manager` 只由 Self-Service 使用；Auth Portal 不创建浏览器 Token / Cookie / 撤销管理器，协议临时会话与一次性 auth_ticket 由 `internal/portal` 独立承载；两应用限流器实例和 key namespace 分离 |
| `internal/subscriberauth` | 用户系统独立订户凭据验证服务；内部使用 Credential / SecretVault，向调用方只返回最小身份 | 已实现首个验证接口，未测试 / 待验收 |
| `web/portal` | Go Web 服务嵌入式托管的 Auth Portal 与 Self-Service Portal 两套独立浏览器应用 | 已拆分 `auth/index.html` 与 `self-service/index.html`，独立静态入口已接线；未做浏览器验收 |
| `internal/accessnet` | DHCP/DNS/DHCPv6/Captive 统一装配 | **边界外**：NAS 职责；参考实现默认关闭，不纳入商业化交付面（本轮不删代码） |
| `internal/dhcp` / `dnsintercept` / `dhcpv6` | RFC 2131 / 1035 / 3315 接入网服务 | **边界外**：同上，仅保留为实验室/协议参考代码 |
| `internal/captive` | HTTP 302 与内置表单 | **边界外**：托管登录页不依赖它；默认关闭，默认路径改为 `/captive/login` 避免与 `/portal` 冲突；captive 中间件同时放行 `/index` 与 `/indexv*` |
| `internal/billing` | 计费引擎：整数分/秒/字节、赠品优先、乐观锁、幂等、双分录/退款、会话对账、账期结算/发票/信用控制 | 已接线 |
| `internal/payment` | 微信 v3 / 支付宝 RSA2 / 一卡通 HMAC 验签网关 | 已接线（`payment.enabled=true` 时强制渠道验签） |
| `internal/cache` | Redis TTL K/V + 内存实现 | 已接线（支付回调幂等快路径；显式启用 Redis 不可达时失败关闭） |
| `internal/analytics` | ClickHouse 话单归档 | 已接线（会计处理成功后异步批量写入，默认关闭） |
| ~~`internal/pppoe`~~ | **已删除**：PPPoE 拨号属独立代拨网关，非本系统职责（2026-11-27） | 不适用 |
| `internal/ldapauth` | LDAP/AD Bind 口令校验（仅 PAP 族） | 已接线 |
| `internal/benchmark` | RADIUS 压测客户端 | 命令行工具 |
| `pkg/` | certgen / common / excel / metrics / timeutil / validator / validutil / web | 公共库 |
| `cmd/` | benchmark / certgen / config-tool / demo-seed / radtest / reset-password / testdata | 命令行工具 |

> **"边界外"定义（2026-11-27 澄清 6）**：包仍存在于仓库、可编译、默认关闭，但**不是本系统的职责，
> 也不是商业化交付面**。生产部署由 NAS/接入设备承担：给用户推送 DHCP/DHCPv6 地址与 Option
> （含 Portal URL）、做 DNS 重定向与 Captive 302，并在 NAS 上配置 Portal Web 登录页 URL。
> 本轮**暂不开发**，代码不删除、不接线；后续按边界清理时再决定是否移除。

### 2.4 技术基线

| 技术 | 当前代码基线 |
|---|---|
| Go | 1.26.0（`go.mod`） |
| RADIUS 协议库 | `layeh.com/radius` → `replace` 到自维护 fork `github.com/talkincode/radius v0.1.0` |
| Web 框架 | Echo v4.16.0 + echo-jwt v4.4.0 + golang-jwt v5 |
| ORM / DB | GORM v1.31.2 + postgres v1.6.3 + `glebarez/sqlite` v1.11.0（纯 Go） |
| 并发池 | `panjf2000/ants/v2` v2.12.1 |
| 缓存 / 分析 | `redis/go-redis/v9` v9.24.0、`ClickHouse/clickhouse-go/v2` v2.51.0（已接线，默认关闭） |
| 前端 | React 19.3 + react-admin 5.15 + MUI 7（overrides）+ Vite 8 + TypeScript 7 |
| 小程序 | `miniprogram/` 原生微信小程序（登录页 + 后端签名 API 工具） |
| 日志 / 调度 | zap v1.28、robfig/cron v3 |
| 部署 | 单二进制；Dockerfile / docker-compose；`-initdb` 初始化 |

---

## 3. RADIUS 端点与网络边界

| 服务 | 协议 / 端口 | 配置字段 | 默认 |
|---|---|---|---|
| Access | UDP 1812 | `radiusd.auth_port` | 启用 |
| Accounting | UDP 1813 | `radiusd.acct_port` | 启用 |
| RadSec | TCP/TLS 2083 | `radiusd.radsec_port` | 启用（证书缺失时安全拒绝） |
| DynAuth / CoA / DM | UDP 3799 | `radiusd.dynauth_port` | 关闭（`dynauth_enabled=false`） |
| Portal V2（协议侧） | **单一 UDP 50100 收发共用**：既收 NAS 的 ACK_*、NTF_LOGOUT(8)、NTF_USER_HEARTBEAT(14)、NTF_MACUSER_LOGON(50)、NTF_MACUSER_LOGOUT(52)、REQ_MACBINDING_INFO(48)，也作为 REQ_* / ACK_MACBINDING_INFO(49) 的本地源端口；目标为 NAS UDP 2000 | `portal.bind_port=50100` / `portal.nas_port=2000` / `portal_nas.port=2000` | 关闭 |
| Web 管理 + Portal Web 自助页面 | HTTP 1816 `/admin`、`/portal` / HTTPS 1817 | `web.port` / `web.tls_port` | 启用 |
| Portal Web 用户 API | `/api/v1/portal/web/*`（订户凭据登录、独立 Web 会话、资料/账户/用量/账单/套餐/充值/订单/改密） | Web 签名密钥与会话 TTL；不依赖 Portal/NAS/RADIUS 配置 | Web 服务启用后可用 |
| DHCPv4 / DNS / DHCPv6 / Captive | 67 / 53 / 547 / 80（**由 NAS 承担**） | 各段 `bind_addr`（仅参考实现） | 全部关闭 / **边界外** |

- UDP 总开关 `radiusd.enabled`；关闭时不监听任何 RADIUS 端点。
- **Portal V2 端口（澄清 5，采用主流商业产品，不分离）**：**单一 UDP 50100 socket** 既接收 NAS→Portal
  全部已确认报文（ACK_* / NTF_LOGOUT(8) / NTF_USER_HEARTBEAT(14) / NTF_MACUSER_LOGON(50) / NTF_MACUSER_LOGOUT(52) / **REQ_MACBINDING_INFO 0x30=48**），也作为主动发送
  REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT / AFF_ACK_AUTH / **ACK_MACBINDING_INFO 0x31=49** 的本地（源）端口；
  目标为 **NAS UDP 2000**。华为设备命令 `port 50100` 定义为「设备向 Portal Server 发送报文时使用的目的端口」，
  **不是按源端口回包**；华为 iMaster NCE-Campus（固定 50100）、H3C iMC、火山飞连均不拆分端口。
  因此接收 type 48 与主动发 Challenge/Auth 共用同一端口，靠 `Type + SerialNo` 分发。
  设备侧把 Portal Server 指向本项目 50100，RADIUS Access-Request 仍由 NAS 发到本项目 1812。
- **Portal Web 浏览器服务**：用户直接通过 `/portal` 访问独立 Web 登录与自助服务页面。Web 身份通过订户凭据服务直接校验，Web 会话不绑定终端 IP/MAC、NAS 或 RADIUS Accounting；客户端 IP 仅用于限流与审计。页面不读取 NAS 重定向参数，不提供 NAS 选择、CHAP/PAP 或网络下线操作。
  `auth_ticket` 防重放，最终成功或失败来自 NAS ACK_AUTH；成功后签发自助服务会话令牌。
- **MAC 绑定查询（type 48/49）**：同一 50100 通道处理 `REQ_MACBINDING_INFO 0x30` /
  `ACK_MACBINDING_INFO 0x31`；Type 48 只查询 `radius_user.mac_addr` 且要求 `bind_mac > 0`，Type 49 始终响应且 ErrCode=0/1 表示成功/失败；
  不主动触发 Challenge/Auth，后续 RADIUS Access-Request 由 NAS 发起。默认由 `portal.mac_auth_enabled` 控制查询开关；
  `portal_mac_binding` 仅保留旧版 Portal Web 终端登记历史数据，第一阶段 Portal Web 不再创建或查询该表，不是认证权威源。Type 48/49 按用户最新原始抓包使用 16 字节 Version=1 固定头（无 `00 00` 前缀，ErrCode/AttrNum 各 1 字节），TLV 从偏移 16 开始，MAC/BAS-IP/NAS-ID TLV 分别为 0x0b/0x0a/0x30；Type 49 完整响应属性仍待原始响应抓包确认。与 PROTOCOL-SPEC 5.3 的 PROJECT-JAVA 私有 MAC-Trigger（同编号 48/49）**不是同一协议族**。
- **接入网引流（澄清 6）**：DHCP/DHCPv6 地址与 Option（含 Portal URL）、DNS 重定向、Captive 302
  由 NAS 给用户推送，本项目不提供这些 Server；仓库内对应服务为边界外参考实现，全部默认关闭，
  不纳入商业化交付面。
- 生产启动前必须设置 `web.secret` / `TOUGHRADIUS_WEB_SECRET`；生产模式拒绝占位或空 JWT 密钥。

---

## 4. RADIUS 协议与安全基线

> 完整的线上协议规范（报文结构、Code / Attribute 表、三类 Authenticator、AAA 交互顺序、
> 失败与 UNKNOWN 处理）、FreeRADIUS 3.2.x 阶段对照及**已知偏差清单 D1–D9** 见
> [`docs/PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md)。本节只保留本项目的架构状态口径，
> 避免把 RFC 条文或 Java 参考范式误读为已实现能力。

### 4.1 报文与字典

- 属性编号 / 枚举以 RFC + IANA + 厂商字典为准（仓库 `docs/rfcs/` 收录 60+ RFC 原文，`share/` 字典来自 FreeRADIUS）。
- Vendor-Id 使用 IANA PEN（华为 2011、H3C 25506、锐捷 4881、Cisco 9、中兴 3902）。
- 厂商解析在 `internal/radiusd/plugins/vendorparsers/`，8 个 VSA 解析器 + 8 个响应增强器（华为/H3C/中兴/
  MikroTik/爱快/Aruba/Cisco/default）。VSA 目前以代码为主，配置驱动字典尚未完成。

### 4.2 Authenticator 与 Message-Authenticator

- Access / Accounting / CoA/Disconnect 及响应按各自 RFC 规则校验 Authenticator。
- `message_authenticator.go` 三种模式：`disabled` / `warn` / `enforce`，配置键 `radius.RequireMessageAuthenticator`，
  **默认 `enforce`（D5）**；缺配置 / 未知值 fail-closed 到 `enforce`，`warn` 仅作迁移观察模式。
  含 `verifyMessageAuthenticator` / `verifyResponseMessageAuthenticator` / `addResponseMessageAuthenticator`。
- EAP-Message 报文必须遵守 RFC 3579 的 MA 要求；即使显式 `warn`，EAP 请求也强制要求 MA。
- 已做 BlastRADIUS 防护（MA 校验）；代理上游响应缺少 / 错误 MA 时 fail-closed，不把 UNKNOWN 响应当成功回 NAS；
  已纠正计费认证器计算（置零）、EAP 请求不代理。

### 4.3 Secret 分类与生命周期（冻结决策）

以下需要可逆使用的外部对接凭据与业务密码必须按用途分离，各自独立加密与审计：

1. NAS RADIUS Shared Secret（`net_nas.secret`，`NAS_RADIUS`）；
2. 上游 RADIUS Server Shared Secret（`radius_upstream.secret`，`RADIUS_UPSTREAM`）；
3. LDAP/AD Search Bind 服务账号密码（`ldap.SearchBindPassword`，`LDAP_BIND_PASSWORD`）；
4. 本地订户账号密码（`radius_user.password`，`RADIUS_USER_PASSWORD`）；
5. 运营商 PPPoE / 代拨账号密码（`radius_realm_route.mapped_password`，`PPPOE_ACCOUNT_PASSWORD`）；
6. Portal NAS 历史 Secret 列（`portal_nas.secret`，`PORTAL_NAS`）仅为兼容清理并迁入托管库；普通 Portal V2 没有共享密钥认证，不会读取它参与报文认证；
7. OpenAPI AppSecret（`sys_openapi_credential.secret_ref`，`OPEN_API`）；
8. 出站 Webhook HMAC Secret（`sys_webhook_subscription.secret`，`WEBHOOK_HMAC`）。

NAS、上游、LDAP、订户、PPPoE、Portal 历史、OpenAPI、Webhook 字段均不得互换 Secret 类型。Web JWT 等其他类型继续独立管理。

**D9 基础能力已接线（代码基准 `8f88b9d`）**：新增类型化 Secret 枚举、托管引用
`secret://TYPE/ref`、`credential_secret` / `credential_secret_audit` 两张表，以及
`internal/secretvault` 的 SM4-128-GCM 加密、AAD 绑定类型/引用/版本、SM3-HMAC 指纹、版本化轮换与管理 API；历史 AES-256-GCM 记录只允许解密并在迁移/轮换时升级。
运行时 resolver 无条件拒绝明文 Secret；`TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=true` 额外要求启动时必须配置主密钥；主密钥环由
`TOUGHRADIUS_SECRET_MASTER_KEYS` / `TOUGHRADIUS_SECRET_MASTER_KEY` 注入，属于本地 KeyRing 而非外部 KMS/HSM。
外部 KMS/HSM 仍是部署期可替换点，不得据本节宣称已接入 HSM。

**M18 外部凭据收敛（代码基准 `2b36bf50`）**：本地订户、PPPoE 映射、NAS、上游 RADIUS、LDAP Search Bind、OpenAPI AppSecret、Webhook HMAC 均使用独立 SecretVault 类型；启动监听前迁移旧明文并验证所有密文、KeyVersion 与每个类型/引用的唯一 active 版本。运行时 Secret resolver 无条件拒绝明文；NAS、上游、Realm、LDAP、Webhook、OpenAPI 路径仅在单次协议/签名操作内解密；更新凭据复用原引用写入新版本，旧 active 版本自动退役，避免每次轮换留下孤立 active Secret。NAS / 上游 / Webhook / OpenAPI 管理 API 只返回配置状态或非敏感元数据，不返回密码、密文或托管引用；配置发布/回滚必须验证 LDAP 引用；批量用户导入使用统一凭据管理器。系统备份 9.1 导出完整 NAS / Upstream / Realm / Portal / OpenAPI / Webhook 记录、Secret 引用、加密密文与审计记录；密文导入前用配置的 KeyRing 验证，目标端冲突 active 版本先退役；完整备份/恢复仅限 super operator，恢复成功明确返回 `restart_required=true`，要求重启以清除运行时配置缓存。Portal 历史 `portal_nas.secret` 迁入 `PORTAL_NAS` 以清理旧明文，但 Portal V2 不使用该字段做报文认证。RADIUS PAP（RFC 2865）、CHAP（RFC 1994）、MS-CHAPv2（RFC 2759 / RFC 3079）与 Portal CHAP 各自按协议算法执行，SM4 / SM3 仅用于数据库静态保护或管理员密码派生，不替代线上算法。

### 4.4 AAA 全局密码凭据与外部对接 Secret 安全策略（M18）

凭据按用途分为两类，不得混用存储方案：

1. **必须可逆的业务凭据**：
   - `radius_user.password`：本地订户认证账号密码，PAP / CHAP / MS-CHAP 需要原始密码参与协议验证，数据库只保存 `RADIUS_USER_PASSWORD` 类型的 `secret://` 引用，密文由 SM4-GCM 托管。
   - `radius_realm_route.mapped_password`：运营商 PPPoE / 上游代拨账号密码，数据库只保存 `PPPOE_ACCOUNT_PASSWORD` 类型的托管引用；代理运行时通过限定类型的 resolver 解析，API 不返回密文或明文。
   - NAS RADIUS、上游 RADIUS、LDAP Search Bind、OpenAPI AppSecret、Webhook HMAC、Portal 历史列分别使用 `NAS_RADIUS` / `RADIUS_UPSTREAM` / `LDAP_BIND_PASSWORD` / `OPEN_API` / `WEBHOOK_HMAC` / `PORTAL_NAS` 类型。数据库业务表只保存托管引用，实际密文位于 `credential_secret`。Webhook / OpenAPI 发送端在操作内解密；系统备份 9.1 仅导出密文和引用。
2. **不可逆的管理员凭据**：
   - `sys_opr.password` 使用 PBKDF2-HMAC-SM3（每条记录独立随机盐、迭代派生、固定长度输出）保存，不提供解密能力。
   - 历史 bcrypt 管理员哈希无法离线转换；用户首次成功登录后立即重新派生为 SM3-PBKDF2。管理员新建、改密、`cmd/reset-password` 与 bootstrap 初始化全部写入新格式。
3. **密码库算法与密钥管理**：
   - 新托管密文使用 `SM4-128-GCM`；SM3 对外部主密钥做域分离派生，得到 SM4 数据密钥；AAD 绑定 Secret 类型、引用与版本。
   - Secret 指纹采用主密钥派生的 HMAC-SM3，数据库泄漏不能形成密码离线猜测 oracle；审计日志不记录明文、密文或可逆密码。
   - `TOUGHRADIUS_SECRET_MASTER_KEY` / `TOUGHRADIUS_SECRET_MASTER_KEYS` 通过进程环境注入，数据库只保存密文；密钥环必须独立备份并保留所有仍被引用的历史 KeyVersion。
   - 历史 AES-256-GCM 记录仍可按 Algorithm 解密，后续凭据更新或迁移写入 SM4-GCM + HMAC-SM3。
4. **迁移与运行时边界**：
   - 启动时、监听服务前迁移 `radius_user.password`、`radius_realm_route.mapped_password`、NAS、上游 RADIUS、LDAP、Portal 历史与 Webhook 旧明文；对现存订户/PPPoE/OpenAPI 等引用执行真实解密校验，对全部 `credential_secret` 记录校验 GCM 完整性、KeyVersion 与 active 版本唯一性。
   - 迁移需要可用主密钥；旧明文存在而主密钥缺失、密文无法解密、引用类型错误或历史中间态无法恢复时，启动失败关闭，必须先备份并按提示重置不可恢复账号。
   - 启动监听前迁移旧 NAS / 上游 RADIUS / LDAP Search Bind / Portal 历史 Secret 明文；迁移失败（缺少主密钥、引用类型错误、密文损坏或 KeyVersion 缺失）即启动失败关闭。
   - RADIUS PAP、CHAP、MS-CHAPv2 分别严格使用各自协议算法：PAP 的 User-Password 隐藏遵循 RFC 2865（共享密钥 + Request Authenticator）；CHAP 使用 RFC 1994 挑战响应；MS-CHAPv2 使用 RFC 2759 / RFC 3079 算法。三者不可混用，SM4 / SM3 绝不替代这些线上协议计算。
   - Portal Challenge/Auth 只执行 Portal 协议定义的 PAP / CHAP 计算；Portal V2 无独立包级 MD5 Authenticator。PPPoE 凭据由外部代拨网关在 PPP PAP / CHAP 模块中按 PPP 规范处理。
   - 解密后的值只传给对应协议处理模块，生命周期限于当前认证 / 报文操作；NAS、上游、Realm 与配置缓存只保存 SecretVault 引用，不缓存解密明文。不得写入日志、API 响应、持久化缓存或诊断报文。
   - 系统设置 API 对 LDAP 密码只返回是否已配置；NAS / 上游 / Webhook API 只返回 `secret_configured`；OpenAPI 凭据 API 不返回 SecretRef；配置版本查询脱敏 SecretVault 引用。配置更新日志不输出配置值。
   - EAP 按用户要求暂缓，未来恢复时必须接入统一凭据解析服务。
   - 当前未纳入本轮的独立高敏材料：`sys_cert.private_key` 仍以 PEM 形式存储并随 super operator 备份导出；支付渠道配置凭据仍由 YAML / 环境变量提供。两者需作为证书与支付集成 SecretVault 专项继续审查，不应误认为已纳入 M18。
5. **运维要求**：升级前完整备份数据库与密钥环；不得在数据库恢复后丢失对应 KeyVersion；密钥轮换先配置新旧双 Key，再逐步重加密并确认无旧版本引用后才能退役旧 Key。生产部署还需结合密码模块合规认证要求评估商用密码产品与密钥托管设施，不能仅凭使用 SM 算法宣称已通过商密认证。
---

## 5. Access 认证与授权

### 5.1 处理阶段（9 阶段管线，`auth_stages.go`）

| # | Stage | 职责 |
|---|---|---|
| 1 | `request_metadata` | 请求元数据、远程 IP |
| 2 | `nas_lookup` | NAS 查找与 Secret 绑定 |
| 3 | `message_authenticator` | MA 校验（warn/enforce） |
| 4 | `auth_rate_limit` | 认证限流 |
| 5 | `proxy_dispatch` | **二开**：realm 匹配，命中即转发上游（EAP 跳过） |
| 6 | `vendor_parsing` | 厂商 VSA 解析 |
| 7 | `load_user` | 本地用户加载 |
| 8 | `eap_dispatch` | 暂缓：本阶段不继续实现或扩展 EAP |
| 9 | `plugin_auth` | 密码校验 / 策略检查 / 响应增强 / 认证守卫 |

管线支持 `Use/InsertBefore/InsertAfter/Replace/Remove`，`AuthPipelineContext.Stop` 可短路。

### 5.2 当前实现

- PAP/CHAP 本地认证、用户组/套餐策略、并发数、MAC/VLAN 绑定、有效期检查已实现。
- 授权采用 fail-closed：未匹配策略或凭据缺失不得隐式放行。
- **D6 重复请求精确响应缓存已接线**：`internal/radiusd/auth_response_cache.go` 在 `ServeRADIUS`
  入口统一包装所有响应写出；key = 源/本地端点 + Code + Identifier + Request Authenticator，
  以 `radius_auth_dedup` 原子占位；重发命中即回送字节一致的缓存响应，不重跑管线、不重复代理/限流/replicate。
- Proxy-State 按 RFC 2865 §5.33 在响应写出前按请求顺序回送，随后重算 Message-Authenticator；
  DAS 入站与代理路径继续遵循各自 Secret 边界。
- 计费侧 RFC 5080 去重见第 6 节；会话状态与进程内 EAP State 尚非多实例共享。
- Access-Accept 的限速/VLAN/Class 属性通过响应增强器下发。
- 未实现：财务扣费与认证结果的事务联动（当前认证与计费扣费异步解耦）。
- **凭据分层（澄清 2 / 7）**：入站 `NAS → 本项目` 可为 PAP / CHAP / EAP / Portal Web，由本地管线终结；
  出站 `本项目 → 上游 RADIUS / 代拨网关 / 运营商 AAA` **冻结为统一 PAP**，不使用 CHAP / MS-CHAPv2。
  **接入方式无关**：IPoE、PPPoE、EAP、Portal 送来的认证一律进同一 9 阶段管线，均可在
  `proxy_dispatch` 做账号转换转发（EAP 在本地终结后以 PAP 重构上游请求，不做有状态 EAP 中继）。
  出站收紧已于本轮实现（`internal/radiusd/proxy/pap.go`，见 7.2），仍待设备联调。

---

## 6. Accounting、Session 与话单

### 6.1 可靠接收与合规（第三批修正）

- 入口 `AcctService.ServeRADIUS` → `HandleAccountingWithPlugins` → Start/Interim/Stop/NAS-On/Off handler。
- **Acct-Status-Type**：1=Start、2=Stop、3=Interim-Update（纠正早期文档错误）。
- **Event-Timestamp(55)** 属 RFC 2869，优先于本地时间归属事件。
- **Acct-Delay-Time(41)** 落库；**Gigawords(52/53)** 按 `gigawords*2^32 + octets` 合并为 64 位。
- **RFC 5080 去重**：`DedupKey` = 源 IP + 源端口 + Identifier，缓存窗口内重发原响应；落 `radius_acct_dedup`。
- 原始属性脱敏后落 `radius_acct_record.raw_attrs`，供审计与对账。
- 用户属性 Class 携带 `profile=<套餐名>` 供下游抄送识别。

### 6.2 Session 与对账

- `RadiusOnline` 为在线会话，`RadiusAccounting` 为话单；Start/Stop 由 handler 写入。
- `RadiusOnline` 保存 `AuthSource`、`ProxyUpstreamID`、`ProxyUpstream`、`ProxyRealm`、`ProxyUsername`；认证成功时先写 `radius_auth_grant`，Accounting Start 按 NAS 源 IP + NAS-Identifier + User-Name + Acct-Session-Id 精确读取并固化到在线会话，随后清理待消费 Grant。历史话单同步保留来源快照。无 Access 阶段 Acct-Session-Id 或无匹配 Grant 时标记 `AuthSource=unknown`，不按用户名猜测。
- **Stop-Missing / 乱序 / NAS 重启对账已实现**（`internal/billing/reconciliation.go`；D1 修正）：
  周期任务每 5 分钟运行；无 Stop 的在线会话用三处累计计数器的最大值写入
  `radius_session_reconcile_marker`（状态 `STOP_MISSING`），同时落一条 `StatusType=0` 的原始审计标记，
  **不再合成 Stop 话单、不再改写 `radius_accounting`、不删除在线行**——该会话保留为离线候选，
  只有真实 NAS Accounting-Stop 才能关闭。Accounting-On 的 RFC 2869 Event-Timestamp 触发 NAS 范围对账；
  死信按 10 分钟静默窗口重放。写操作在事务内，以 marker 唯一键与 `recon-stop:<session>` 幂等。
- 原始报文在正常 handler 成功后标记 `consumed=true`；失败/遗留由死信恢复处理。
- Usage 是计量事实，不是扣费指令；计费扣减见第 8 节。

### 6.3 按会话增量计费（澄清 3：**必需，非可选**）

**冻结需求**：Accounting 必须按会话增量计费。Interim-Update / Stop 携带**累计**计数器，
计费引擎以 `本次累计 − 上次累计` 的 delta 扣费，按 `Acct-Session-Id` 做幂等，
结合 `BillingSessionUsage` 与 `BillingAssetFlow` 防重复扣费；流量使用 Gigawords 合并后的 64 位值。
这是商业化计费的**必需能力，不是可选开关**，验收时必须逐会话核对扣费金额与累计用量。

**代码现状（D3，2026-11-30）**：`billing.Engine.ChargeSession` 实现 delta 计费、累计用量持久化与会话级幂等；
`internal/radiusd/acct_charge.go` 已在正常 Accounting 路径（`radius_acct.go` 异步 task，handler 成功之后）接线：
Interim-Update / Stop 按累计 `Acct-Session-Time` 与 Gigawords 合并后的 64 位流量调用 `ChargeSession`；
Start 计数为零故跳过；无计费账户 / 有效订阅返回 `ErrNoBillableTarget`，不视为失败、不产生死信；
扣费失败则不标记 `consumed=true`，交由 `RestoreDeadLetters` 以相同幂等键重放。
`ResolveChargeTarget` 由正常路径与死信重放共用，避免同一会话选到不同套餐。
已通过单测（100s→200s 累计增量、乱序重放不重复扣费、Stop 补齐），
**账单/设备侧联调与并发压测待验证**，不得据此宣称生产就绪。

---

## 7. 代理、抄送、漫游与负载均衡

### 7.1 数据模型

- `radius_upstream`：`Addr/AuthPort/AcctPort/CoaPort/Secret/Role/Weight/Status`；
  `Role = proxy | replicate`。**两者语义不同**：`proxy` 是同步参与认证决策的转发目标；
  `replicate` 是**旁路镜像目标**，只收异步副本，不决定 Accept/Reject（详见第 7.3 节）。
- `radius_realm_route`：`Realm/Strategy/UpstreamIds/UserPrefix/UserSuffix/MappedPassword/AcctMode/Status`；
  `Strategy = single | round_robin | weight`；`AcctMode = both | forward | local`。
  代拨适配字段：`DialVendor / DialFilterID / DialVendorAttrsJSON`，由管理 API 与运行时双重校验。

### 7.2 能力

| 能力 | 实现 | 状态 |
|---|---|---|
| 抄送（replicate） | 管线执行后把原始 Access-Request / Accounting-Request 逐属性复制、用该上游 Secret 重签，异步发往所有 `role=replicate` 上游；不等待响应、不参与认证决策（**详见 7.3**） | 已接线（旁路） |
| 负载均衡 | realm=`*` 兜底路由 + round_robin / weight 池，横向分发到后端 RADIUS 节点 | 已接线 |
| 代理转发 | `proxy_dispatch` 阶段命中路由即转发，Accept/Reject 原样回 NAS（重签密钥与 MA） | 已接线 |
| 凭据转换（冻结：出站统一 PAP） | `UserPrefix+本地名+UserSuffix` 重写用户名；出站前剥离 CHAP-Password(3) / CHAP-Challenge(60) / State(24) / EAP-Message(79) 与全部 Microsoft VSA，仅重建 PAP `User-Password`（优先 `MappedPassword`） | 已接线（D2，待设备联调；见下注） |
| 漫游 | `user@realm` 按域匹配（大小写不敏感）到对应上游池 | 已接线 |
| 接入方式无关的账号转换（澄清 7） | IPoE / PPPoE / EAP / Portal Web 经 NAS 送来的认证均可命中 realm 路由，转换后送外部代拨网关 / 上游运营商 AAA | 已接线（EAP 本地终结后以 PAP 重构上游请求） |
| 上游强制下线（按对接模式选择，澄清 4） | `radius_upstream.disconnect_mode=coa` → Disconnect-Request(3799)；`=radius` → Accounting-Stop(2) 到 `acct_port`；用户名按 realm 转换 | 已接线（D4，待设备联调；见 9.3） |
| RADIUS 协议方式中继 | RFC 5176 DAS 入站（3799）校验密钥与 MA 后中继到 NAS | 已接线（默认关闭） |
| 代拨请求侧属性注入 | Filter-Id 默认 `__PAIPPXY__`（PANABIT）/ `__DIALPROXY__`（XuJing）、DRCOM 属性裁剪、原始 VSA 十六进制注入 | 已接线（配置驱动，未硬编码运营商私有 IP） |
| 上游拒绝原因缓存 | 按用户名缓存 5 分钟，仅回显 Reply-Message，不改变认证结果 | 已接线（进程内，多实例不共享） |
| PANABIT Stop 联动 | Stop 计费向上游 CoA 端口发 Disconnect | 已接线（依赖入口 dedup，复用 dynauth 指标） |
| EAP 代理 | 有状态 EAP 中继未实现，请求落本地管线 | 未实现 |

上游/路由表 30 秒 TTL 缓存；心跳依赖 `radius.Client` 重传与超时，无主动健康检查。

> **PAP 约束落地说明（澄清 2 / D2）**：`internal/radiusd/proxy/pap.go` 在报文构造前解析出站凭据：
> EAP → `ErrEAPNotSupported`；仅有 CHAP / MS-CHAP 且未配置 `MappedPassword` → `ErrUpstreamPAPRequired`
> （fail-closed，由 `proxy_dispatch` 合成 Reject）；配置了 `MappedPassword` → 剥离挑战式属性后以
> 运营商账号 + PAP 密码出站；无凭据请求（如 MAC-only）允许转发但不注入密码。
> `role=replicate` 抄送副本仍逐属性复制，不受此约束（审计镜像，非认证转发）。
> 已通过代理包单测，**真实运营商 AAA 互通待验证**。

### 7.3 一次 Access-Request 中的异步抄送副本（`role=replicate`）具体做什么（澄清 1）

| 维度 | 行为（以当前代码为准） |
|---|---|
| **触发点** | `radius_auth.go` 的 `ServeRADIUS` 在 9 阶段管线 `Execute` **返回之后**调用 `replicateAuthRequest`；条件为 `Proxy != nil`、`ctx.NAS != nil`（已通过 NAS 查找）、`!ctx.IsEAP`。**与本地认证 / 代理转发分支无关，也与 Accept / Reject 结果无关**——只要请求通过 NAS 校验就抄送。 |
| **发给谁** | `Service.ReplicateTargets()`：所有 `status=enabled && role=replicate` 的 `radius_upstream`，**每个目标各发一份**；不走 realm 路由、不做负载均衡选择、不含 `role=proxy` 目标。 |
| **复制什么** | `buildReplicaPacket` 逐属性复制原始 Access-Request（含 VSA），跳过 `Message-Authenticator` 后用**该 replicate 上游自己的 Secret** 重新签名；Accounting 副本额外重算 RFC 2866 Request Authenticator。`User-Name` / `User-Password` 保持原值，**不做账号转换**。 |
| **附加信息** | 若本地用户已加载且套餐缓存命中，追加 `Class = profile=<套餐名>`，让镜像/分析服务器识别用户套餐与用户组；计费副本 `enrichClass=""`，不附加。 |
| **怎么发** | 每个目标起一个 goroutine fire-and-forget，`2s` 超时，投递到该上游的 `auth_port`（`authPortOf`）。**不等待、不解析上游响应**，响应直接丢弃。 |
| **不影响什么** | 不参与认证决策、不改变回 NAS 的 Access-Accept / Reject、不产生计费扣费、不写在线会话、不重试；失败只记 Warn 日志与 `MetricsRadiusProxyReplicateFail` 指标。 |
| **用途** | 旁路镜像 / 审计 / 数据同步 / 灰度 / 双写，把认证请求副本交给其他 RADIUS、DNS 或分析服务器（对应一期"抄送给其他 radius 或 dns 服务器"需求）。镜像服务器与本项目**不共享状态**。 |
| **与 `role=proxy` 的区别** | `proxy` 同步阻塞、命中 realm 路由、转换凭据、**上游响应决定本项目的认证结果**；`replicate` 异步旁路、不命中路由、不转换凭据、**结果被丢弃**。 |
| **计费侧同样存在** | `dispatchAcctProxy` 在 Accounting-Response 发出后无条件 `ReplicatePacket(r.Packet, "")`，把 Accounting-Request 副本发给所有 replicate 上游（当前实现同样投递到 `auth_port`，计费副本端口策略待设备联调确认）。 |
| **已知限制** | 进程内无队列 / 持久化，进程退出或网络抖动会丢副本；**best-effort**，不保证送达与顺序，多实例不共享。不得把它当审计真相源或计费依据。 |

---

## 8. 计费与账务

### 8.1 已实现（`internal/billing`）

- 多资产账户：`CashFen / TimeSeconds / GiftTimeSeconds / BytesQuota / GiftBytes / FrozenFen` + `Version` 乐观锁。
- 扣费：赠品优先、5 次乐观锁重试、`IdempotentKey` 唯一键幂等；`ChargeSession` 实现
  **按会话累计增量（delta）计费**，并已在正常 Accounting 路径接线（Interim-Update / Stop，见第 6.3 节 D3）；
  该项为商业化**必需**能力，单测已覆盖增量、重放幂等与 Stop 补齐，待真实设备 / 账单侧联调。
- 规则：包月 `monthly`、包天 `daily`、时长 `time`、流量 `traffic`、阶梯 `tiered`、封顶 `capped`、组合 `combo`；
  支持优惠时段与累计阶梯（左闭右开、末档延用）。
- 订单 / 支付回调 / 充值卡兑换 / 账单：`BillingOrder`、`BillingPayment`、`BillingCard`、`BillingCardBatch`。
- **财务双分录账本与退款**：`billing_ledger_entry` / `billing_refund`；充值、会话消费、退款均在同一事务内写平衡分录；
  退款校验剩余可退金额、CAS 扣回现金、更新支付单/订单状态，重复 Idempotency-Key 幂等。
- **支付渠道验签已接线**：`payment.enabled=true` 时微信 v3（RSA-SHA256 + AES-256-GCM）、支付宝 RSA2、
  一卡通 HMAC 按渠道配置验签；验签后才校验订单金额并结算。裸 HMAC 仅作为 `payment.enabled=false` 的兼容回退，
  不得用于生产。
- **账期结算与发票**：`billing_statement`（account_id + period 唯一，账本求和生成期初/充值/消费/退款/期末）、
  `billing_invoice`（按账单或手工金额开票、冲销未支付发票）、`ExportStatementsCSV` 确定性 CSV 导出；
  账单可结算（`settled`），重复生成幂等。
- **信用控制与欠费自动停机**：`ApplyCreditControl` 按 warn / suspend / restore 阈值比较余额、写不可变
  `billing_credit_event`（幂等键 `credit:<user>:<action>:<date>`）；suspend 经可注入 `SessionTerminator`
  终止会话——`radiusd.AccountSessionTerminator` 按用户名查在线会话、写 durable `radius_coa_task` 后发
  RFC 5176 Disconnect。周期任务 `SchedCreditControl` 每小时运行且 **opt-in**：未配置
  `billing.CreditWarnFen` / `CreditSuspendFen` 时新安装不会自动停机。
- 管理 API：`/api/v1/billing/*`（账户、套餐、订阅、流水、订单、支付回调、对账、账本、退款、
  账单生成/结算/导出、发票开具/冲销、信用事件、信用控制执行、账户信用策略）。

### 8.2 未完成

- ACADEMIC_TERM 学期周期需学校日历配置，不臆造起止时间。
- 真实商户凭证与渠道回调联调；渠道侧生产证书/密钥需部署时注入。
- 账单侧金额核对、并发压测与正式财务凭证格式（账期结算 / 发票 / 账单 CSV 导出与信用控制已实现，见 8.1）。

---

## 9. CoA / Disconnect / 动态授权

### 9.1 已实现

- `CoAService`：RFC 5176 报文、Message-Authenticator、`Disconnect/CoA`、`WithSessionTimeout/WithFilterID`、
  按 `User-Name / NAS-IP / NAS-Port / Calling-Station-Id / Acct-Session-Id` 定位会话。
- **持久化任务**：`radius_coa_task` 表，`CoATaskManager.Create/MarkSending/Complete/Pending/Execute/RetryPending`，
  先落库后发送；固定 Identifier 支持重启后同 ID 重投。
- 管理 API：`/api/v1/coa-tasks`（列表 / 重试）；会话动作 `POST /sessions/:id/coa`、`/disconnect` 同步落任务与审计。
- DynAuth 入站（双来源）：来源 IP 必须唯一匹配 `radius_upstream(role=proxy)` 或 `net_nas`；分别解析 `SecretTypeUpstreamRADIUS` / `SecretTypeNASRADIUS`，来源重叠或多条匹配均静默丢弃，不再使用全局 `DynAuthSecret` 兜底。上游 CoA/DM 仅允许命中认证来源快照中同一 `ProxyUpstreamID` 的会话，并校验转换后用户名，再用所属 NAS Secret 中继；NAS 主动发起的 Disconnect/CoA 只同步本地 Session，不转发上游。

### 9.2 冻结语义与缺口

- 上游 Secret 只用于验证上游入站请求及向上游签名；NAS Secret 只用于验证 NAS 入站请求及向 NAS 出站签名，二者不得混用。上游 Disconnect 如需 NAS 实际下线，必须使用所属 NAS 自己的 Secret。
- CoA 任务 outbox 已补齐：`unknown` 终局语义（ACK+201 / NAK+503 / 超时 / MA 丢弃）、发包前固定并持久化 Identifier、租约 fencing（`lease_owner` / `lease_until` CAS，防多实例重复下发）、重启后 `sending` 任务重投（经 `NewNASSecretResolver` 走 D9 托管密钥池重新解析 NAS Secret，不再用空密钥签名）。`Pending` 只包含 `sending`：`unknown` 与 `timeout` 为终局，**不得自动重发 Disconnect**。`CompleteByOwner` 拒绝过期 owner 覆盖新结果。审计查询与 CSV/JSON 导出已接线。**多实例并发验收仍待真实环境验证**。
- NAS 主动 Disconnect 当前删除本地在线行但不合成 Accounting-Stop；NAS 主动 CoA 当前只支持 Session-Timeout 本地同步，Filter-Id 等未支持属性返回 NAK。
- DynAuth 入站已建立基础属性白名单：身份定位属性 + Session-Timeout；Filter-Id 仅允许上游请求中继。未知属性及厂商 VSA 均返回 NAK，不做任意透传。NAS 来源 CoA 当前仅支持 Session-Timeout。DAS 已实现 NAS / 上游双来源身份隔离与认证来源绑定（见第 7 节）。
- handoff 后结果未知不得自动重发 Disconnect：**已实现**（`CoAResult.Unknown` + `CoATaskManager.Pending` 排除 `unknown`/`timeout`）。

### 9.3 给上游的强制下线：按上游对接模式选择（澄清 4；D4 已接线，待联调）

**冻结需求**：CoA / 强制下线**不只是对本地 NAS 下发**，还必须**给上游发一份**。
发什么由**上游使用的对接模式**决定：

| 上游对接模式 | 本项目 → 上游的下线报文 | 目标端口 | 关键属性 |
|---|---|---|---|
| **CoA / DM（RFC 5176）** | `Disconnect-Request`（DM；改速场景用 `CoA-Request`） | 上游 `coa_port`（默认 3799） | 转换后的 `User-Name`、`Acct-Session-Id`、`NAS-IP-Address`、`Calling-Station-Id`、`NAS-Port-Id`、`Message-Authenticator` |
| **仅 RADIUS（认证/计费，无 DAS）** | `Accounting-Request`，`Acct-Status-Type = Stop(2)` | 上游 `acct_port`（默认 1813） | 同上，外加 `Acct-Session-Time`、`Acct-Input/Output-Octets`、`Acct-Terminate-Cause`、RFC 2866 Request Authenticator |

- 上游侧报文一律用**上游自己的 Secret** 签名；本地 NAS 侧下线仍用 **NAS 自己的 Secret**，
  遵守第 9.2 节"上游 Secret 不得用于 NAS 出站动态授权"的冻结语义。
- 用户名按 realm 路由 `UserPrefix/UserSuffix` 转换为运营商账号，上游才能匹配自己的会话。
- 模式判定必须来自 `radius_upstream` 配置（是否配置 `coa_port` / 显式对接模式字段），
  **不得运行时猜测**；无可用模式时 fail-closed 记日志与任务失败，不静默跳过。
- 复用 `radius_coa_task` 落库后发送、固定 Identifier 重投；Stop 模式同样要幂等，
  避免重复 Stop 触发上游重复结算。

**代码现状（D4，2026-11-30）**：
- `radius_upstream.disconnect_mode`（`coa` 默认 / `radius`）+ 管理 API CRUD、前端字段已落地；
  `proxy.NormalizeDisconnectMode` 统一判定，未知值回退 `coa`，配置写入时 `oneof=coa radius` 校验。
- `adminapi/proxy_relay.go:relayDisconnectUpstream` 按模式分发：`coa` 沿用 RFC 5176 Disconnect；
  `radius` 经 `proxy.BuildUpstreamAcctStop` 构造带 RFC 2866 keyed Authenticator 的 Accounting-Stop，
  发往上游 `acct_port`，携带转换后用户名、Acct-Session-Id/Time、流量、Terminate-Cause(6)。
- PANABIT Stop 联动同样按模式选择 DM / Accounting-Stop。
- 连续重复 Stop 由 30 秒进程内去重键抑制；**给上游的 Accounting-Stop 尚未纳入 durable outbox**
  （本地 NAS CoA/DM 已经 `radius_coa_task` 持久化重投，两者不同）：上游真实互通与 NAK/超时语义待验证。
  Accounting-Stop 不携带 Message-Authenticator（无 EAP 时 RFC 3579 不要求，且与 keyed Authenticator 存在循环依赖）。

---

## 10. 双 Portal Web 应用与认证边界（用户确认）

ToughRADIUS 的 Portal Web 产品由两个**相互独立**的浏览器应用组成。二者都由 ToughRADIUS 提供 HTTP/HTTPS 服务，但不能合并成一个页面、一个登录入口或一套会话。

### 10.1 上网认证 Portal（Auth Portal）

Auth Portal 面向正在接入网络的终端，负责：

- 浏览器登录页面、账号密码采集、认证状态展示。
- 后端通过 `internal/portal` 的 Portal V2 UDP 能力与 NAS 进行 Challenge / Auth / Logout 交互。
- NAS 收到 Portal 认证请求后，独立向 ToughRADIUS RADIUS 服务发送 Access-Request；由 RADIUS Authentication Pipeline 验证账号密码并返回 Access-Accept / Access-Reject。
- 展示 Portal 交互状态与基于可信 NAS/RADIUS Accounting 数据确认的网络在线状态。
- 用户主动下线时，通过 Portal V2 UDP 向 NAS 请求 Logout；下线是否完成以 NAS / Accounting 状态确认，不把“请求已发送”当作离线事实。

**强制边界：**

1. Auth Portal 只采集并传递账号密码，不自行验证用户密码，不直接访问 Credential / SecretVault。
2. Auth Portal 不直接发送 RADIUS Access-Request，不调用 `internal/radiusd` Authentication Pipeline。RADIUS 认证请求由 NAS 发起。
3. 浏览器不直接与 NAS UDP 通信；Portal UDP 只能由后端服务执行。
4. Portal ACK、RADIUS Access-Accept 和 Accounting Start 是不同阶段的事实，不能混为同一个“认证成功”状态。
5. Auth Portal 的网络下线通过 Portal V2 Logout；不得把 Web 会话退出当作网络下线，也不得未经需求确认改成 RADIUS Disconnect。
6. Auth Portal 不签发浏览器登录 Token，不使用 Cookie / localStorage / sessionStorage；其短时协议上下文由 `internal/portal.Server` 按 `(NAS IP, terminal IP)` 维护，Challenge 的一次性 `auth_ticket` 仅在后端同一认证编排内使用，不作为浏览器会话凭据。
7. Auth Portal 限流仅使用独立实例和 `auth-portal:*` 键空间；不得复用 Self-Service 会话管理器、撤销集合或限流器实例。

### 10.2 用户自助服务 Portal（Self-Service Portal）

Self-Service Portal 是独立的订户服务应用，拥有自己的页面、HTTP API、登录流程和 Web 会话。当前交付范围仅包括：

- 账号密码修改（经用户系统受控改密 API）。
- 当前账号 MAC 绑定 / 解绑。
- 当前账号在线终端查询，以及对本人指定在线 Accounting 会话发起 Portal V2 `REQ_LOGOUT` 网络下线。

用户资料编辑、套餐购买、充值卡、订单 / 支付和其他自助扩展暂缓，后续按独立需求排期。

**身份认证采用用户确认的方案 B：**

1. 浏览器将账号密码提交给 Self-Service Portal 后端。
2. Self-Service Portal 后端调用 ToughRADIUS 用户系统提供的独立服务端认证 API（当前实现为 HMAC-SHA256 签名的 `POST /api/v1/internal/subscriber-auth/verify`）。
3. 用户系统内部调用统一 Credential / SecretVault 能力验证账号密码；接口密钥使用独立 `web.portal_service_secret` 配置。
4. 用户系统只返回认证结果与最小必要的稳定用户身份信息，不返回密码、密码摘要、Secret 引用或密文。
5. Self-Service Portal 根据认证结果签发并管理自己的 Web 会话。

**强制边界：**

- Self-Service Portal 不直接读取 `radius_user.password`、`password_secret_ref`、CredentialSecret 或 SecretVault；不自行验证密码。
- 密码修改也必须通过用户系统受控凭据更新 API 完成。
- Self-Service Portal 不发起 Portal Challenge/Auth，不直接访问 NAS UDP，不发送 RADIUS Access-Request / Disconnect，也不调用 RADIUS Authentication Pipeline。唯一允许的网络控制操作是：已登录订户对自己当前在线 Accounting 会话显式发起下线；后端从该会话的 NAS 地址解析已登记且启用的 Portal NAS，并调用现有 Portal V2 `REQ_LOGOUT`。NAS 地址和终端 IP 不接受浏览器传入。
- Self-Service Portal 的签名 Web Token 由 `internal/portalweb.Manager` 管理，使用与 Auth Portal `auth_ticket` 不同的 HMAC 派生域；Self-Service 浏览器仅使用 `sessionStorage` 的 `selfServicePortalToken`，不使用 Cookie。
- Self-Service 的限流器实例与键空间 `self-service:*` 独立，不与 Auth Portal 共用计数状态。
- Self-Service Portal 退出只撤销自身 Web 会话，不触发 Portal Logout，不下线网络；只有用户在在线终端列表中主动选择指定终端下线时，才通过 Portal V2 `REQ_LOGOUT` 请求 NAS。
- Auth Portal 的 `auth_ticket` 是后端一次性 Challenge 关联票据，不是浏览器登录 Token；Auth Portal 不需要另造 Web 登录态。

### 10.3 两个 Portal 与 NAS / RADIUS 的整体关系

```text
Auth Portal 浏览器
  └─ HTTP/HTTPS → Auth Portal 后端
       └─ Portal V2 UDP → NAS
            └─ RADIUS Access-Request → ToughRADIUS RADIUS 服务
                 └─ Authentication Pipeline 验证账号密码

Self-Service Portal 浏览器
  └─ HTTP/HTTPS → Self-Service Portal 后端
       ├─ 独立用户认证 API → ToughRADIUS 用户系统
       │    └─ Credential / SecretVault 验证账号密码
       └─ 用户主动下线自己的在线终端 → Portal V2 UDP → 该 Accounting 会话所属 NAS
```

- Portal V2 UDP 是 Auth Portal 后端与 NAS 之间的接入协议链路。
- RADIUS 是 NAS 与 ToughRADIUS AAA 数据面之间的认证 / Accounting 协议链路。
- 用户认证 API 是 Self-Service Portal 后端与 ToughRADIUS 用户系统之间的服务端身份验证接口。
- 三条链路各自独立；Portal Web 不直接将 Portal UDP 报文转换成 RADIUS 报文。
- 两个 Portal 可以复用用户、套餐、账户、计费、支付、Accounting 等领域服务，但不得共享登录状态或互相调用对方的认证流程。

### 10.4 现有代码盘点与重构状态

截至当前代码基线（develop 已提交 M19.5–M19.8 当前范围源码，待验证）：

- `internal/portal` 已有 Portal V2 UDP 协议服务；后续 Auth Portal 应复用该服务及其请求关联、超时和协议校验能力，不重复实现协议栈。
- M19.5 NAS 定位规则已由用户确认：Auth Portal 页面使用 `/portal/auth/{index}` 路径段；后端查询全局唯一 `portal_nas_index.index` 映射到一个已启用 `PortalNas`，多个不同 index 可指向同一 NAS。浏览器不选择 NAS、不提交 NAS IP；终端 IPv4 由可信客户端地址解析取得。Portal 内存会话键为 `NAS IP + terminal IP`，防止不同 NAS 下重复私网 IP 串会话。相关源码已随 PR #6 合入 develop（合并提交 `6ad622b`）；未测试/未联调。
- `internal/adminapi/portal.go` 保留管理端 Portal NAS / 协议桥接 API；`internal/adminapi/portal_nas_index.go` 提供受管理员保护的 path index 映射 CRUD；`web/src/resources/proxy.tsx` 已增加 Portal 入口映射管理页；`internal/adminapi/auth_portal.go` 实现浏览器登录、状态和下线 API。
- `internal/adminapi/portal_web.go` 是 Self-Service Portal Handler，路由前缀为 `/api/v1/self-service/*`；登录与改密均通过 `internal/subscriberauth` 用户系统 HMAC API 完成，浏览器 Handler 不直接调用 Credential / SecretVault。M19.8 当前范围包括稳定 UserID 改密、当前用户 MAC 绑定 / 解绑、在线终端查询，以及按 `radius_online.id + username` 精确定位会话、由 `nas_addr` / `nas_paddr` 解析已登记 Portal NAS 并调用 `internal/portal.Service.Logout` 的 Portal V2 下线。下线请求不修改 `radius_online` 或历史 Accounting；Portal ACK 返回 `logout_pending`，最终离线仍由 Accounting Stop / 在线记录消失确认。订单/支付、充值卡、资料编辑及其他自助扩展暂缓。源码已提交 develop，未验证。
- `web/portal/self-service/index.html` 是迁移后的自助服务页面，`web/portal/auth/index.html` 是独立上网认证页面；分别由 `/portal/self-service` 与 `/portal/auth/{index}` 托管；Auth Portal path index 用于服务端 NAS 映射。旧 `/portal` 只重定向至自助服务页面。
- `internal/portal.Server` 的临时 Portal 会话按 NAS IP + 终端 IP 关联，并保存 Challenge/Auth 完成状态；Auth Portal API 由后端执行 CHAP Challenge → Auth → 单向 AFF_ACK_AUTH。Portal ACK 不代表 RADIUS 在线；状态优先查询匹配 NAS IP + Framed-IP 的 `radius_online`，离线须有 Accounting Stop 事实。M19.7 已确认 Auth Portal 不需要浏览器 Token / Cookie / Web 撤销域；协议态和一次性 auth_ticket 与 Self-Service Web 会话隔离。
- 新增 `internal/subscriberauth` 用户系统认证服务与 `POST /api/v1/internal/subscriber-auth/verify` / `POST /api/v1/internal/subscriber-auth/password` 服务端 API；通过独立 `web.portal_service_secret` / `TOUGHRADIUS_WEB_PORTAL_SERVICE_SECRET`（至少 32 字节）做 HMAC-SHA256 时间戳签名验证，返回最小用户身份，不返回凭据。该 API 已有源码实现；新增 `internal/subscriberauth/client.go` 通过本机 HTTP listener、5 秒超时和 HMAC-SHA256 签名调用该 API；Self-Service 登录仅消费最小身份响应。M19.6 已合入 develop，但未运行测试或安全验收。
- 以上是当前代码审查与首个 API 实现状态，不代表双 Portal 重构已经完成；旧 M19 的“单一 Portal Web 直接验证订户凭据且不调用 Portal UDP”方案已被本节用户最新决策取代，不得继续作为实现目标。

### 10.5 验收边界

- Auth Portal：浏览器只与其 HTTP API 通信；凭据经 Portal V2 到 NAS；NAS 独立向 RADIUS 发起认证；状态展示能区分 Portal 交互结果与 Accounting 在线事实；下线经 Portal V2 Logout 并有最终状态反馈。
- Self-Service Portal：没有 NAS 配置或 Portal UDP 服务时，仍可通过用户系统认证 API 登录并使用改密、MAC 绑定等非网络控制功能；不直接访问凭据存储；自己的 Web 会话独立可撤销。在线终端下线仅对当前账号的精确在线会话执行 Portal V2 `REQ_LOGOUT`，且 NAS 必须存在启用的 Portal NAS 登记；Portal ACK 不得显示为已离线，须等待 Accounting 事实。
- 两个 Portal 的令牌不能互相验证；一个 Portal 的退出、过期或下线动作不得意外改变另一个 Portal 的登录态。
- 测试、构建、浏览器和真实 NAS 联调状态必须按实际执行情况记录；设计或静态代码存在不等于业务验收完成。

## 11. 接入网与代拨设备对接

### 11.1 接入网引流（NAS 职责，本项目边界外；澄清 6）

**冻结边界**：接入网引流**由 NAS 给用户推送**，本项目不提供这些 Server：

- NAS 通过 DHCPv4 / DHCPv6 给用户分配地址，并下发 Option 160 / 243（Portal Web URL）、
  Option 82（电路/远端 ID）、Option 103（DHCPv6 Portal URL）；
- NAS 做未认证用户的 DNS 重定向与 Captive 302，把浏览器带到登录页；
- NAS 将浏览器重定向到配置的 Auth Portal URL，例如 `/portal/auth/indexv1`；`indexv1` 是路径段，后端通过 `portal_nas_index` 映射到 NAS。不同 index 可映射同一 NAS，一个 index 只能映射一个 NAS；旧 `/portal` 仅重定向至 Self-Service Portal；
- RADIUS（UDP 1812/1813）与 Portal V2（本项目 UDP 50100 ↔ NAS UDP 2000）是两条独立协议链路：Auth Portal 后端通过 Portal V2 与 NAS 交互，NAS 再独立向 ToughRADIUS 发起 RADIUS 认证；Self-Service Portal 通过用户系统认证 API 验证身份；仅在订户明确选择本人在线终端下线时，由后端依据 Accounting 会话关联 NAS 并调用 Portal V2 `REQ_LOGOUT`。浏览器不接触 NAS UDP。两个浏览器页面分别托管在 `/portal/auth/{index}` 与 `/portal/self-service`；Auth Portal 只解析 path index，不从浏览器接受 NAS IP。

| 模块（仓库内） | 依据 | 归属 | 状态 |
|---|---|---|---|
| DHCPv4（Option 53/3/6/51/54、82、160/243） | RFC 2131/2132/3046/7710 | NAS | **边界外**：参考实现默认关闭，不纳入交付面 |
| DNS 引流（A 记录劫持 / 白名单透传） | RFC 1035 | NAS | **边界外**：同上 |
| DHCPv6（Solicit/Advertise/Request/Reply、DUID、Option 103） | RFC 3315/8415/7710 | NAS | **边界外**：同上 |
| Captive 302 / 内置登录页（仓库内参考实现） | 工程实践 | NAS 配置登录页 URL | **边界外**：默认关闭；商业版登录页由 `web/portal` 托管，与此模块无关 |

本轮**暂不开发**：代码保留但不接线、不删除；后续按边界清理时再决定移除。
`internal/accessnet/bootstrap.go` 相关开关（`TOUGHRADIUS_DHCP_*` / `DNSREDIRECT_*` / `IPV6_*`）
仅用于实验室联调，**生产部署不应启用**。

### 11.2 代拨 / 上游运营商 AAA 对接（全接入类型，外部系统；澄清 7）

**冻结链路**：

```text
内网用户 ──IPoE / PPPoE / EAP / Portal Web──> [ NAS（接入层，负责引流与 Portal URL） ]
      └─ RADIUS Access/Accounting (1812/1813) ─> [ 本项目 AAA：认证 / 计费 / 账号转换 / 策略 ]
            └─ 转换后账号（PAP）─ RADIUS 或 CoA/DM ─> [ 外部代拨网关 / 上游运营商 AAA（外部系统） ]
```

- **代拨网关是独立开发 / 独立部署的外部系统，本项目不实现**（不实现 PPPoE Discovery、LCP、
  拨号会话态与内核转发；已删除 `internal/pppoe`）。
- **不是只有拨号用户才代拨**：所有内网用户经 NAS 以 IPoE / PPPoE / EAP / Portal Web 等方式送到
  本项目 RADIUS 的认证，**均可**在 `proxy_dispatch` 中把校园账号转换成运营商账号，转发给上游
  运营商 AAA / 外部代拨网关；**账号转换与接入方式解耦**。
- **入站方式不限，出站统一 PAP**（澄清 2）：EAP 等在本地终结后，以 `User-Name + User-Password`
  重构上游请求；不使用 CHAP / MS-CHAPv2，不做有状态 EAP 中继。
- **对接协议二选一**：RADIUS（1812/1813，认证 + 计费）或 CoA/DM（3799，动态授权 / 强制下线）；
  给上游的强制下线按模式选择 DM 或 Accounting-Stop，见第 9.3 节。
- 代拨网关作为 RADIUS Client 时登记于 `net_nas`（它送请求给本项目）；作为上游 AAA 时登记于
  `radius_upstream`（本项目转发给它）。两种形态均只走 RADIUS/CoA。
- 契约、属性清单与厂商差异（锐捷 / Drcom / Panabit / CTCC / CMCC / CUCC / XuJing）见
  `docs/dial-gateway-integration.md`（依据 `fanchaoping37/XuJing-Radius` 的 `DialProxy.java`）。

| 对接面 | 方向 / 端口 | 本项目实现 | 状态 |
|---|---|---|---|
| 接入侧认证受理 | NAS → 本项目 1812（**全接入类型**） | NAS / 代拨网关作为 RADIUS Client，标准 9 阶段管线；账号转换走 `proxy_dispatch` | 已接线，待设备联调 |
| 计费受理 | NAS → 本项目 1813 | Start/Interim/Stop、RFC 合规、去重、话单；`acct_mode` 控制转发 | 已接线，待设备联调 |
| 转发上游运营商 AAA | 本项目 → 外部代拨网关 1812/1813 | realm 路由 + **出站仅 PAP**（剥离 CHAP/MS-CHAP/EAP）+ Filter-Id/VSA 注入 | 已接线（D2，待设备联调） |
| CoA/DM 下发 | 本项目 → 代拨网关 3799 | `CoAService` + `radius_coa_task` 落库重投 | 已接线 |
| 上游强制下线 | 本项目 → 上游 3799 或 1813 | `disconnect_mode=coa` → DM；`=radius` → Accounting-Stop(2) | 已接线（D4，待设备联调） |
| 反向 DAS | 网关/上游 → 本项目 3799 | `dynauth_server.go` 校验后中继到 NAS | 已接线（默认关闭） |
| 上游请求侧 VSA 注入 | 本项目 → 运营商 AAA | `Filter-Id` 厂商默认值、DRCOM 属性裁剪、`dial_vendor_attrs_json` 原始 VSA 字节注入；锐捷 4881/156 等私有值由路由配置提供，不硬编码 | 已接线，待设备联调 |
| 运营商拒绝原因短时缓存 | 本项目内部 | 按用户名缓存上游 Reply-Message 5 分钟，仅影响回显文案 | 已接线（进程内，多实例不共享） |
| PANABIT Stop 联动 | 本项目 → 上游 3799 或 1813 | Stop 计费复用选中上游，按 `disconnect_mode` 发 DM 或 Accounting-Stop | 已接线（D4，待设备联调） |
| **全接入类型统一转发** | 本项目内部 | 与接入方式无关的 realm 路由与账号转换 | 已接线（澄清 7） |

**已删除**：`internal/pppoe`（Discovery/LCP/AF_PACKET）——属于独立代拨网关，不在本系统范围。
IPoE 是事实标准组合（DHCP Option 82 + Portal + RADIUS CoA），非独立 RFC，且由 NAS 承担。

---

## 12. EAP 方法矩阵

| 方法 | Type | 实现 | 状态 |
|---|---|---|---|
| EAP-MD5 | 4 | 挑战响应校验 | 已实现 |
| EAP-MSCHAPv2 | 26（历史）/ 29（IANA） | RFC 2759 NT-Response | 已实现；29 类型请求落 unsupported |
| EAP-TLS | 13 | 完整 TLS 握手、CA 链校验、身份映射、分片、MPPE | 已实现 |
| PEAPv0 | 25 | TLS 隧道 + 内层 EAP-MSCHAPv2 + MPPE | 已实现（注释滞后称未实现） |
| EAP-TTLS | 21 | TLS 隧道 + 内层 PAP / MS-CHAPv2 | 已实现；其他内层方法未实现 |
| EAP-pwd | 52（**非 103**，RFC 5931） | handler 与 registry 代码已存在；`EapMethod` 配置枚举尚未开放，M12 完整配置 / 互通验收未完成 | 部分实现（不可宣称已交付） |
| EAP-OTP | 5 | `HandleResponse` 恒返回 `ErrOTPNotConfigured` | 未实现（未注册，避免绕过） |
| EAP-SIM / AKA / AKA' / FAST / TEAP | 18/23/50/43/55 | 仅常量 | 未实现（SIM/AKA 需 AuC） |

`radius.EapMethod` 选择首选方法，`radius.EapEnabledHandlers` 白名单控制启停（`*` 全开）。

---

## 13. 管理面、开放 API 与前端

- 20 组路由注册函数，统一前缀 `/api/v1`；角色 `LevelSuper / LevelAdmin / LevelOperator`。
  新增财务端点：对账、NAS 重启对账、死信重放、账本查询、退款、退款列表。
- JWT：HS256，`web.secret` 签名，12h；跳过前缀含 `/auth/login`、`/auth/refresh`、`/open`。
- 开放 API `POST /open/*`：AppKey + Timestamp + Nonce + HMAC-SHA256，5 分钟窗口、Nonce 防重放、
  QPS 限流、Idempotency-Key 24h、`SysOprLog` 审计、traceId；**默认关闭（fail-closed）**。
- 前端：react-admin 资源页 32 个（含二开 `proxy.tsx` 的代理/域路由/Portal NAS/账户/订单/CoA 任务与「Portal MAC 绑定」，以及 `finance.tsx` 的账本与退款审计页；代拨厂商字段已接入域路由表单，Portal NAS 表单仅维护 Portal V2 协议端点与状态）。
- 小程序：`miniprogram/pages/login` 走 Portal auth_ticket；API 工具由后端签名，不内嵌 AppSecret。

---

## 14. 数据模型（45 张表）

| 分组 | 表 |
|---|---|
| 系统 | `sys_config`、`sys_opr`、`sys_opr_log`、`sys_cert` |
| 网络 | `net_node`、`net_nas` |
| RADIUS 核心 | `radius_profile`、`radius_user`、`radius_online`、`radius_accounting`、`radius_auth_grant`（认证来源快照）、`radius_session_action_audit` |
| 代理 / Portal | `radius_upstream`、`radius_realm_route`、`portal_nas`（Portal V2 NAS 地址/端口/状态；旧 `login_path` 列不再使用）、`portal_mac_binding`（旧 Portal Web 终端登记历史记录；Type 48 不以此表为认证依据） |
| 话单 / 去重 | `radius_acct_record`、`radius_acct_dedup`、`radius_auth_dedup`、`radius_session_reconcile_marker` |
| Secret 生命周期 | `credential_secret`、`credential_secret_audit` |
| CoA | `radius_coa_task` |
| 运维商业化 | `sys_tenant`、`sys_config_release`、`sys_license`、`sys_webhook_subscription`、`sys_webhook_delivery`、`sys_schema_migration`、`sys_openapi_credential`（北向 AppKey 元数据，密钥存 `credential_secret`） |
| 计费 | `billing_account`、`billing_asset_flow`、`billing_plan`、`billing_subscription`、
  `billing_session_usage`、`billing_charge`、`billing_order`、`billing_payment`、`billing_card`、`billing_card_batch`、
  `billing_ledger_entry`、`billing_refund`、`billing_statement`、`billing_invoice`、`billing_credit_event` |

`radius_user` / `radius_online` 增加 `tenant_id`（默认 1）。
迁移清单 `internal/domain/tables.go` 与实体一一对应；测试夹具 `internal/adminapi/test_helpers_test.go` 单独列出迁移表。

---

## 15. 配置基线

`AppConfig` 14 个顶层段：`System / Web / Database / Radiusd / Portal / Captive / DHCP / DNSRedirect / IPv6 / OpenAPI / Payment / Cache / Analytics / Logger`。
`radiusd` 内嵌 `proxy_*` / `dynauth_*` 字段。环境变量统一前缀 `TOUGHRADIUS_`，覆盖顺序：
`-c` 指定 YAML → `./toughradius.yml` → `/etc/toughradius.yml` → 默认值 → 环境变量覆盖。

全部 `Enabled` 开关：`system.debug`、`web.tls_enabled`、`database.debug`、`radiusd.enabled/debug`、
`radiusd.proxy_enabled`、`radiusd.dynauth_enabled`、`portal.enabled`、`captive.enabled`、`dhcp.enabled`、
`dns_redirect.enabled`、`ipv6.enabled`、`openapi.enabled`、`payment.enabled`、`cache.enabled`、
`analytics.enabled`、`logger.file_enable`。
二开环境变量（代理/Portal/引流/开放 API/支付/缓存/分析）已完整写入 `.env.example`。
显式启用 Redis 或 ClickHouse 但连接失败时启动失败关闭，避免静默降级为单机状态。

`radius_upstream.disconnect_mode`（`coa` / `radius`，默认 `coa`）是**数据库字段而非环境变量**：
决定管理端踢被代理会话时给上游发 Disconnect-Request 还是 Accounting-Stop（见 9.3）。

欠费自动停机的阈值 `billing.CreditWarnFen` / `billing.CreditSuspendFen` / `billing.CreditRestoreFen`
通过 ConfigMgr 配置（单位：分），三者均为 0 时周期任务不动作（opt-in）。账户级
`billing_account.credit_limit_fen` / `billing_cycle_day` / `auto_suspend` 决定单账户是否允许自动停机。

---

## 16. FreeRADIUS 3.2.x 功能对照

FreeRADIUS 是协议与 AAA 成熟度参照，不要求复制其 C 模块架构或 unlang。

| FreeRADIUS 能力 | 项目对应 | 状态 |
|---|---|---|
| PAP / CHAP | 认证管线 validator | 已实现，待设备验收 |
| EAP-MD5/TLS/TTLS/PEAP/PWD | EAP Method Engine | 已实现，待设备验收 |
| MS-CHAPv2 | handler + LDAP/AD | 已实现 |
| EAP-SIM/AKA/FAST/TEAP | 常量占位 | 未实现 |
| authorize/authenticate/post-auth | 9 阶段管线 | 已实现 |
| SQL / LDAP 后端 | GORM + `ldapauth` | 已实现（PostgreSQL/SQLite） |
| detail / SQL 话单 | `radius_accounting` + raw_attrs + 对账 Worker | 已实现，待设备联调与报表导出 |
| SQL Counter / Quota | `billing` 引擎 + 双分录账本 + 账期结算 / 发票 / 信用控制 | 已实现闭环，待账单侧金额核对 |
| Proxy / Home Server / Realm | `radiusd/proxy` | 已实现（四批二开） |
| Dynamic Authorization | CoAService + DynAuth + task | 部分实现，租约/审计待补 |
| Virtual Servers / unlang | 版本化策略 + registry | 项目采用类型安全注册，非复制 unlang |
| HA / Load Balance / Observability | 代理池 + `pkg/metrics` + Redis 可选共享状态 + ClickHouse 归档 | 部分实现，Prometheus/多实例租约待补 |
| DHCP / DNS / DHCPv6 等非 RADIUS 模块 | **NAS 职责**；仓库内 `accessnet` 仅参考实现 | **边界外**：默认关闭，不纳入交付面（澄清 6，见 11.1） |
| PPPoE / IPoE / EAP / Portal 接入层 | NAS 承担；代拨网关为外部系统 | **非本系统职责**：本系统统一受理 NAS 送来的 RADIUS，并以 RADIUS/CoA 对接外部代拨网关（全接入类型，见 11.2） |

权威参考：[FreeRADIUS Features](https://wiki.freeradius.org/features/) ·
[3.2 AAA 流程](https://www.freeradius.org/documentation/freeradius-server/3.2.11/concepts/aaa.html) ·
[源码模块](https://github.com/FreeRADIUS/freeradius-server/tree/v3.2.x/src/modules)。
协议权威依据见 `docs/rfcs/` 与 `docs/campus-aaa-fourth-dev.md`。

---

## 17. 商业化交付目标与非目标

**已落地（代码层，待部署/联调验收）**：会话对账、财务账务闭环（账期结算/发票/信用控制/欠费停机）、
CoA 租约与审计导出、配置发布/回滚（draft/publish/rollback 事务化）、License 离线验签与签发工具、
Webhook 出站事件（HMAC 签名 + 投递账本 + 重试）、运维诊断（`/live`、`/health`、`/metrics`）、
Schema 版本记录与默认租户回填、等保证据框架、开放 API 凭证可管理化（AppKey + 托管密钥 + 轮换 + 双源鉴权）。

**前后端闭合（本轮）**：后端 135 个管理 API 的商业化写端点已全部接入前端确认式操作——
账期生成/结算/CSV 导出、发票开具/作废、信用控制执行/策略设置、退款（带 Idempotency-Key）、
三类对账、会话审计导出；配置发布/回滚、License 安装/吊销、Webhook CRUD/重试/探针、
租户增删改、CoA 任务重试；新建 Secret 生命周期（含审计抽屉）、操作日志、迁移状态、
计费目录（套餐/订阅/计费项）、开放 API 凭证 5 个此前完全缺失的资源页。
本轮新增「Portal MAC 绑定」资源页与多 NAS 登录页服务端路径映射配置（页面不提供设备选择）；侧边栏按
RADIUS/网络/计费/运营/系统 五组重写，全部 32 个 Resource 均可达。

**部分落地 / 待验证**：多租户隔离仅完成 `sys_tenant` + 核心表 `tenant_id` 字段 + `TenantScope` helper，
数据面强制 scope 尚未接入全部查询点；HA/灾备依赖多实例共享会话状态验收；安装升级回滚待演练；
真实设备 / 商户 / 运营商 AAA 联调与正式测评仍未完成。
---

## 18. 当前状态矩阵（2026-12-03，基准 6d6893d）

| 功能域 | 状态 | 已有实现 | 缺失 / 待验证 |
|---|---|---|---|
| RADIUS Access | 已实现，待验收 | 9 阶段管线、PAP/CHAP、策略、限流、MA；全接入类型统一入站；出站代理统一 PAP（D2）；MA 默认 `enforce` + EAP 强制 / 代理响应核验（D5）；RFC 5080 精确响应缓存与 Proxy-State 回送（D6） | 设备互通、属性矩阵、并发压测；出站 PAP 与 MA 策略待运营商 AAA / NAS 互通验证；多实例共享会话状态 |
| Accounting / Session | 已实现，待设备联调 | Start/Interim/Stop、RFC 合规、去重、话单、Stop-Missing/乱序/NAS 重启/死信对账；缺失 Stop 只标 `STOP_MISSING`（D1）；按会话增量计费正常路径已接线（D3） | 账单侧金额核对、报表导出、多实例并发、离线候选处置流程 |
| 代理 / 抄送 / 漫游 | 已实现，待验收 | realm 路由、三种池、出站仅 PAP 凭据转换、DAS 中继；replicate 异步旁路（7.3）；上游下线按模式 DM/Stop（D4） | 主动健康检查、EAP 代理、多实例会话、设备联调 |
| EAP | 部分实现 | MD5/MSCHAPv2/TLS/PEAP/TTLS 已接线；PWD handler 与 registry 存在但配置枚举和 M12 验收未完成 | PWD 完整配置与真实客户端互通；SIM/AKA 需外部 AuC，FAST/TEAP/OTP 尚未交付 |
| 计费 / 账务 | 已实现，待验收 | 多资产、赠品优先、幂等、订单/卡、双分录账本、退款冲正、账本 API；`ChargeSession` 增量引擎与正常路径接线（D3）；账期结算、发票、CSV 导出、信用控制与欠费自动停机 | 账单侧金额核对、并发压测、真实商户回调 |
| CoA / Disconnect | 已实现，待验收 | RFC 5176、任务持久化、固定 ID 重投、DAS 双来源隔离与属性白名单；上游下线 DM/Stop（D4）；欠费停机 durable outbox；`unknown` 终局语义、租约 fencing、重启重投（托管密钥解析）、审计查询/CSV/JSON 导出 | 多实例并发与真实设备联调；给上游的 Accounting-Stop 未纳入 durable outbox |
| Portal V2 协议服务 | 源码已实现，待设备验收 | 单一 UDP 50100 收发共用；Challenge/Auth/Logout、通知与 Type 48/49 MAC 查询 | 真实设备报文与厂商兼容待验收；与浏览器 Portal Web 分离 |
| Portal Web 浏览器自助服务 | 源码已重构，待 Web 验收 | `/portal` 页面；订户凭据直接校验；独立签名 Web 会话；账户资料、账务、用量/流水/账单/订单、套餐、充值卡、改密和 Web 退出 | 未运行测试/构建/浏览器交互；支付订单尚无用户侧支付跳转闭环；多实例令牌撤销共享化待完成 |
| 接入网 DHCP/DNS/DHCPv6 | **边界外（NAS 职责）** | 仓库内仅协议参考实现，默认关闭 | 不纳入商业化交付面 |
| 代拨网关对接（RADIUS/CoA） | 已接线，待联调 | 全接入类型统一账号转换转发、出站仅 PAP（D2）、CoA/DM 双向、VSA 注入、拒绝原因缓存、PANABIT Stop 按模式联动（D4） | 真实设备抓包联调、运营商固定 IP 模板、跨重启上游 Stop 重投 |
| 支付渠道 | 已接线，待商户联调 | 微信 v3 / 支付宝 RSA2 / 一卡通验签、金额校验、回调幂等、账本联动、支付成功后 Webhook 事件 | 真实商户凭证与回调联调 |
| Redis / ClickHouse | 已接线，待部署验证 | Store 接口 + Redis 支付幂等快路径、MergeTree 话单归档、显式启用失败关闭 | DSN 注入、故障演练、多实例共享验收 |
| 管理面 / 开放 API | 已实现，待部署验证 | JWT、HMAC、幂等、审计、财务 API；Secret 列表/轮换/审计；账单/发票/信用事件/信用策略 API；配置发布/回滚、License、Webhook、租户、迁移状态、运维日志 API；开放 API 凭证 CRUD + 托管密钥轮换 + 环境变量/DB 双源鉴权 | 配置发布审批流程落地、License 部署验证、开放 API 凭证生产注入 |
| Secret 生命周期 | 已接线，待部署验证 | 类型化 Secret、`secret://TYPE/ref`、SM4-GCM 完整性、版本轮换、审计表、生产明文拒绝开关（D9） | 外部 KMS/HSM、主密钥注入/备份/吊销流程 |
| 运维商业化（新增） | 已实现，待部署验收 | `/live`、`/health`（DB Ping）、`/ready`、`/metrics`；`sys_config_release` draft/publish/rollback 事务化 + 校验；License 离线签名验签 + `cmd/genlicense` 签发工具 + opt-in 启动 fail-closed；Webhook 出站（HMAC-SHA256 + 投递账本 + 指数退避重试 + 支付事件源）；`sys_schema_migration` 版本记录 + 默认租户回填 | License 密钥注入与轮换、Webhook 接收端联调、多租户数据面强制 scope 接入、安装升级回滚演练 |
| 租户隔离 | 部分实现 | `sys_tenant`、`radius_user`/`radius_online` 的 `tenant_id` 字段、`TenantScope` helper、租户管理 API | 数据面全部查询点强制 scope 尚未接入；跨租户唯一键语义待评估 |
| 前端 / 小程序 / 用户 Portal | 源码已实现，待验收 | react-admin 管理资源与小程序；独立 Portal Web 浏览器页面提供登录、资料、账户、用量、账单、订单、套餐、充值卡、改密和 Web 退出 | Portal Web 未运行浏览器交互或 API 验收；支付订单用户侧支付跳转闭环、多实例会话撤销共享化待完善；管理台 Portal MAC 绑定资源属于独立协议管理面 |
| 等保材料 | 文档模板 + 证据框架 | `docs/compliance/README.md` 模板 + `EVIDENCE-FRAMEWORK.md` 可填写取证工作表（初始均 `未取证`） | 正式测评报告、制度落地证据、取证工件填写 |
---

## 19. 验收原则

任何能力只有在**代码、数据库、权限、安全、审计、文档与必要验证**均有证据后才能标记"完成"。
静态源码、接口契约、数据库表、监听端口或设计文档都不能单独证明业务闭环或生产就绪。

**当前验证状态（2026-12-03，基准 6d6893d）**：

1. **本轮 Portal 用户设备管理按用户要求未执行测试、构建、lint、压力测试、浏览器交互或真实设备联调**。新增事务解绑代码、页面交互、数据库 MAC 规范化 SQL 与 RADIUS 策略联动均未验证；不得宣称本轮编译或测试通过。
2. `dev-freeradius-compare` 的历史验证结果（全量 `go test ./...`、交叉编译、前端构建）
   属于该分支已合并工作，其证据随 46 个提交一并进入 develop，但针对本轮新增代码
   尚未重新做全量测试；不得把历史通过记录直接套用到新代码。
3. 新增单测覆盖点（待后续测试轮执行）：配置发布/回滚事务一致性、License 篡改/过期/撤销 fail-closed、
   Webhook HMAC 签名与重试退避、租户 scope 隔离、UNKNOWN 终局与租约 CAS、
   Portal Web 会话令牌的签名、过期、撤销与不包含 NAS / 终端 / Accounting 声明。
4. **未验收边界**：真实 NAS / 运营商 AAA / 支付商户互通、支付金额核对、压力测试、
   生产数据库迁移演练、外部 KMS/HSM、多实例并发、License 部署、Webhook 接收端、
   安装升级回滚演练、正式等保测评；Portal 登录页与真实设备的 50100↔2000 抓包复核，
   **Type 8 Type 13 ACK_NTF_LOGOUT 目标设备响应字段、Type 14 心跳后续交互、Type 49 完整响应属性、Type 48 查询与 NAS 后续 RADIUS 认证端到端、
   双入口在 NAT/反代下的浏览器交互、多实例 sticky 路由**，均由客户下载代码后联调验收。
5. 管理前端 32 个 Resource 与侧边栏五组菜单一一对应（新增「Portal MAC 绑定」）；商业化写端点均有确认式操作入口；
   `ActionButton` 对 `,string` 金额/ID 以字符串提交、对 bool 字段以 JSON 布尔提交。该核对为源码级，未做浏览器交互测试。
6. 7 条业务冻结语义继续有效；EAP-SIM/AKA/FAST/TEAP、Portal V3/H3C 私有方言、**PROJECT-JAVA 私有 MAC-Trigger**
   与 Captive/DHCP/DNS 引流按证据门槛或 NAS 职责保持边界外。**Portal V2 标准 REQ_MACBINDING_INFO 0x30 / ACK_MACBINDING_INFO 0x31
   （type 48/49）已实现**，与私有 MAC-Trigger 编号相同但协议族不同，编号相同不构成兼容证据。
7. Portal Web 当前用户入口为 `/portal`，通过 Web HTTP/HTTPS 独立提供登录与自助服务；不再使用 `/index` / `/indexvN` NAS 页面映射，也不读取 NAS 推送 URL 参数。部署时配置 `web.secret` 与 `web.session_hours`；可信代理列表只影响限流与审计客户端 IP 解析。
8. 第一阶段 Portal Web 已与 Portal V2 / RADIUS 数据面拆分：登录直接调用订户 credential.Manager 校验托管凭据；签名令牌只包含订户身份、nonce、过期时间；会话恢复与自助 API 不查询 `radius_online`；退出只撤销 Web 会话，不发送 Portal UDP 或 RADIUS Disconnect。Handler、页面与配置已源码调整；未运行测试、构建或浏览器交互，仍待验收。
   9. **端口与普通 Portal V2 交互结论**：本项目 `internal/portal` 的 `Listen()` 与 `sendAndWait()` 共用同一 `net.PacketConn`，
   单一 UDP 50100 既收 NAS 的 ACK_*、Type 8 NTF_LOGOUT、Type 13 ACK_NTF_LOGOUT、Type 14 Portal→NAS 心跳、Type 50/52 通知与 Type 48 查询，也作为 Portal 发往 NAS UDP 2000 的本地源端口。
   用户抓包确认 SerialNo 按请求分别分配，ReqID 在 Challenge 响应后用于认证关联；AFF_ACK_AUTH 沿用 Auth 请求编号。
   Type 8 已按官方流程回 ACK_NTF_LOGOUT(13)，但目标设备字段布局待抓包；Type 14 为 Portal→NAS 心跳；Type 50/52 无 ACK 抓包，代码不发送推测 ACK。
10. **本轮 Portal 协议修正**：新增 Type 8/50/52 NAS→Portal 通知解析与事件分发，Type 8 回复 ACK_NTF_LOGOUT(13) 最小 16 字节头；Type 14 改为 Portal→NAS 心跳单向发送；补齐 Type 50/52 属性编号及 Type 52 64 位流量计数合成；删除无抓包证据的 0x81/0x82 STATUS_NOTIFY 假设；修正 Challenge/Auth/Logout 的逐请求 SerialNo 与 ReqID 关联。按用户要求未运行测试、构建或 lint；真实设备互通仍待验收。
---



## 20. 基线变更记录

| 2026-12-25 | `d7cbb443`（M19.6 Self-Service 登录认证 API 接入，PR #7 已合入 develop，未验证） | Self-Service 登录改为调用 M19.3 `POST /api/v1/internal/subscriber-auth/verify`，使用 HMAC-SHA256 服务身份签名；浏览器请求体限制 8 KiB，内部客户端设置 5 秒超时、禁止重定向并限制响应体；成功后将稳定 UserID 与规范用户名写入签名 Self-Service 会话，后续按 UserID 解析当前用户名；保留旧 username-only 会话兼容；修正 Portal Web Handler 说明，明确登录已切换而改密仍待 M19.8；同步 TR-F028、路线图与 API 契约。**未运行测试、gofmt、编译、构建、Lint、服务启动、浏览器或设备联调；已合入但不能视为验收完成。** |
| 2026-12-25 | `1fedb30b`（M19.7 Portal Web 登录态隔离，未验证） | 明确 Auth Portal 不建立浏览器登录 Token / Cookie / Storage：其协议临时会话由 `internal/portal.Server` 按 NAS IP + 终端 IP 维护，短时一次性 `auth_ticket` 只在后端 Challenge/Auth 编排中使用；Self-Service 继续独占 `internal/portalweb.Manager` 签名会话、`selfServicePortalToken` sessionStorage 与撤销集合。Auth Portal / Self-Service 使用独立限流器实例及 `auth-portal:*` / `self-service:*` key namespace；移除 Auth Portal 前端无实际用途的 Bearer Token 代码；注释与架构契约明确两类 Session / Ticket 不可混用。**未运行测试、编译、构建、Lint、浏览器或设备联调；源码已提交 develop，待验证。** |
| 2026-12-25 | `b969a36e`（M19.8 Self-Service 阶段性业务接线，未验证） | 增加受 HMAC 服务身份保护的 `POST /api/v1/internal/subscriber-auth/password`，用户系统按稳定 UserID 校验当前密码并通过 Credential / SecretVault 事务更新托管凭据；Self-Service 改密只调用内部 API，并撤销当前进程内该用户的会话。`/usage` 增加在线会话、历史 Accounting 与支付记录；新增仅作用于当前订户自身 `radius_user.mac_addr` / `bind_mac` 的设备查询与解绑，并补齐页面入口。支付仍停留在待支付订单创建和记录查询，支付跳转 / 收银台与资料编辑尚未完成，M19.8 整体进行中。**未运行测试、gofmt、编译、构建、Lint、服务启动、浏览器或设备联调；待验证。** |
| 2026-12-25 | `def37c78`（M19.8 Self-Service 终端管理与 Portal V2 下线，未验证） | 新增当前订户 MAC 绑定 API（MAC 规范化、启用账号冲突检查、事务条件更新与审计）；新增在线 Accounting 会话查询 API 与指定会话 Portal V2 Logout API，按 `radius_online.id + username` 授权，使用 Accounting NAS 地址匹配已启用 `portal_nas`，只发送 `REQ_LOGOUT`，不伪造离线记录；由于 Portal V2 Logout 仅按 NAS + terminal IP 定位，增加同一 NAS / terminal IP 在线会话唯一性检查，目标不唯一时拒绝下线；Self-Service 页面增加 MAC 绑定和逐终端下线操作。同步更新 Agent 规则、M19.8 范围、功能清单、Portal API 契约与 Portal V2 集成边界。**未运行测试、gofmt、编译、构建、Lint、服务启动、浏览器或真实 NAS 联调；待验证。**

| 日期 | 基准提交 | 变更摘要 |
|---|---|---|
| 2026-12-25 | `ff89d538`（M19.4 双 Portal 静态页面与 API 路由拆分，未测试） | 新增 `internal/subscriberauth` 用户系统认证服务与 HMAC-SHA256 服务端认证 API `POST /api/v1/internal/subscriber-auth/verify`，使用独立 `TOUGHRADIUS_WEB_PORTAL_SERVICE_SECRET` 并只返回最小身份数据。新增 `web/portal/auth/index.html` 与 `web/portal/self-service/index.html` 两个独立页面，删除旧共享 `web/portal/index.html`；静态入口分别为 `/portal/auth`、`/portal/self-service`，旧 `/portal` 仅重定向至自助服务。Self-Service Handler / 前端 API 迁移至 `/api/v1/self-service/*`；Auth Portal 独立 API 命名空间 `/api/v1/auth-portal/*` 已注册并在 M19.5 前显式返回 `503 AUTH_PORTAL_NOT_READY`；`internal/webserver`、`web/static.go` 分别挂载独立文件系统。同步更新 Agent 顺序约束、路线图、功能清单、API 契约、项目导读和中英文边界手册。Self-Service 登录仍临时直接访问 credential.Manager，必须由 M19.6 改为调用 M19.3 用户系统认证 API；改密仍待 M19.8。未运行测试、编译、构建、lint、浏览器或 NAS 联调。 |
| 2026-12-25 | `5e12c97`（Portal Web 浏览器端独立登录与自助服务；未测试） | Portal Web 第一阶段只面向浏览器 HTTP/HTTPS；登录直接校验订户托管凭据；Handler 不调用 `internal/portal` / `internal/radiusd`，不查询 `radius_online`，Web Logout 只撤销 Web 会话；令牌仅包含订户身份、nonce、过期时间；移除 NAS 绑定/终端绑定 helper 与 `/indexvN` 静态路径，统一 `/portal`；页面提供账户总览、资料、用量/流水/账单/订单、套餐、充值卡、改密与退出；同步 Web SessionHours 配置、API 契约、项目手册与协议边界文档。订单创建尚无用户侧支付跳转闭环；未运行测试、构建、lint、浏览器交互或设备联调。 |
| 2026-12-25 | `c71a460b`（旧 Portal Web 当前终端流程方案，已被 `5e12c97` 的浏览器独立自助服务边界取代） | 新增 `docs/portal-web-api.md` 定义 Bootstrap / Login / Session / Logout 契约；Bootstrap 先按服务端终端 IP 查询所有 NAS 的 `radius_online`，在线只展示唯一当前终端，离线才解析登录 NAS；Login 固定默认 CHAP 并等待 Accounting Start；Session / Logout 绑定 `RadiusOnline.ID + Acct-Session-Id`，下线复用现有 CoA task / Disconnect / 审计，不再使用 Portal `REQ_LOGOUT`。重写 `web/portal/index.html` 为精简登录 / 在线状态页，移除 CHAP/PAP 选择、NAS 展示、多 NAS picker 和通用自助导航；同步项目导读、功能清单和 M19 路线图。**按用户要求未运行测试、构建、lint、浏览器或真实设备联调，待验收。** |
| 2026-12-03 | `bd5b9485`（Portal V2 通知与请求关联代码；未测试） | **按用户提供的完整 Portal 交互抓包与厂商资料补齐普通交互**：普通 Challenge/Auth/Logout 每个请求独立分配 SerialNo，ACK 回显请求编号，Challenge 返回 ReqID 供 Auth/AFF_ACK_AUTH 沿用，Logout 按抓包使用 ReqID=0；Type 8 NTF_LOGOUT 入站后回复 ACK_NTF_LOGOUT(0x0d)（名称/流程有华为与 H3C 资料依据，Type 编号由第三方 dissector 映射，目标 NAS 响应字段待抓包）；Type 14 是 Portal→NAS 心跳，提供显式单向发送；Type 50/52 入站通知解析与事件回调，补齐 TLV 编号和 32 位计数解析/64 位 Octets 组合；Type 50/52 无 ACK 抓包，不猜测应答；Type 52 不合成 RADIUS Accounting-Stop。同步更新 Portal 对接指南与协议规范。**按用户要求未运行测试、构建或 lint，真实 NAS 互通待验收。** |
| 2026-12-03 | `f769e10f`（Portal 源码修正；未测试） | **Portal V2 协议与 NAS 凭据边界修正**：普通 Challenge/Auth/Logout 与 Type 48/49 统一使用 Ver=1 的 16 字节固定头，TLV 从偏移 16 开始；删除 Portal 包级 MD5 Authenticator 字段、编码、验证及旧 20/32 字节解析；仅保留 CHAP `ChapPassWord = MD5(ChapID || Password || Challenge)`；入站 NAS 采用登记源地址 / allow-list 约束，ACK 关联增加精确 NAS endpoint + UserIP + SerialNo + 预期响应 Type；Type 48/49 测试夹具使用用户真实 16 字节抓包，Type 49 响应回显已确认的 MAC/BAS-IP/NAS-ID TLV，不臆造成功响应用户名属性。Portal NAS 启动注册不再解析 Secret，管理 API 不再接收或返回 Portal Secret，`portal_nas.secret` 仅作为隐藏的历史数据库兼容列保留。同步更新 Portal 协议规范、对接指南、项目指南与 M15 路线图。**未运行测试、构建或真实设备联调；Type 49 成功响应属性布局与通知 ACK 语义仍需设备抓包确认。** |
| 2026-12-03 | `a925504`（历史 Portal Web 与 Portal V2 绑定方案；Web binding token / bootstrap 已由 2026-12-25 独立浏览器方案取代） | **按用户提供的原始 Type 48 十六进制修正协议与账号链路**：① Portal V2 与 Type 48/49 均使用 16 字节固定头，字段包括 Ver/Type/Pap-Chap/Rsv/SerialNo/ReqID/UserIP/UserPort/ErrCode/AttrNum，TLV 从偏移 16 开始，不含独立 MD5 Authenticator；② Type 49 始终响应，ErrCode=0/1，按请求头结构回显，完整响应属性仍待原始 Type 49 抓包；③ MAC 绑定查询 `radius_user.mac_addr` + `bind_mac > 0`，返回真实账号 `RadiusUser.Username`，重复绑定 fail-closed；④ Portal Web bootstrap 复用同一查询，将绑定账号写入签名 binding token 并预填锁定用户名，仍由用户输入密码并走 Portal Challenge/Auth；⑤ 普通 RADIUS User-Name 为账号，MAC 认证 User-Name 为小写 MAC 且携带 Calling-Station-Id，认证识别/绑定校验使用统一 MAC 规范化；⑥ 增加原始 Type 48 解析/应答测试、RADIUS MAC 身份测试、Portal Web token 账号绑定测试及 PostgreSQL UDP 集成用例。未执行 gofmt/build/test/lint；Type 49 响应完整布局、设备放行行为和真实设备联调仍待验收。 |
| 2026-12-03 | `6d6893d`（代码基准不变，文档整理） | **中文文档体系收敛**：README / AGENT / Agent 技能库说明与厂商 VSA 差距基线改为中文；`docs/roadmap.md` 与 `docs/feature-checklist.en.md` 收敛为中文唯一权威文件的兼容入口；项目导读按当前商业版架构重写；FreeRADIUS 早期对比与第三、第四批二开说明标记为历史证据；文档地图补齐权威层级、客户部署手册和归档资料；功能清单收窄 TR-N001–TR-N004，明确商业版计费支付、订户 Portal 与私有化租户管理属于产品范围；纠正 EAP-PWD 状态为“handler / registry 已存在，但配置枚举与 M12 互通验收未完成”。另澄清 Portal 主动访问终端 IP：默认取 TCP 源地址，只有显式启用 `portal.trust_client_ip_hint` 的反向代理 / NAT 部署才允许受信 URL 提示覆盖。**本轮仅文档整理，未执行构建、测试、设备联调或部署验收。** |
| 2026-12-03 | `8b62c7b`（旧版 NAS 重定向 + Portal V2 驱动的 Portal Web 实现；已被 2026-12-25 浏览器独立自助服务方案取代） | **商业化用户 Portal 落地**：新增独立托管页面 `web/portal/index.html`（`/portal`），由 NAS 配置登录页 URL 并推送浏览器，本系统负责页面与 Portal V2 交互；新增 `internal/portalweb`（绑定令牌、自助会话令牌、重定向参数别名解析、限流）与 `internal/adminapi/portal_web.go` 10 个公开端点（`bootstrap/login/session/logout/account/usage/plans/orders/card/password`），JWT 白名单仅放 `/api/v1/portal/web`，所有端点由签名令牌保护；登录经 Challenge → Auth 把账号密码封装为 Portal V2 报文发往 NAS UDP 2000，最终成功/失败取自 NAS ACK_AUTH；成功后签发自助令牌，用户仅能查看令牌绑定账号的状态、账单、套餐、充值卡与改密；下单金额取套餐价格、渠道取配置默认值；`portal.web_session_hours` 与 `portal.trust_client_ip_hint` 进入配置/环境变量；captive 参考实现默认路径改为 `/captive/login` 并显式放行 `/portal`。**边界更新**：原“本项目不托管登录页”口径废止，DHCP/DNS/DHCPv6/Captive 引流与 V3/H3C/MAC-Trigger 仍保持边界外。**仅做 `go build ./...` / `npm run type-check` / `npm run build` 静态校验，未执行测试、浏览器交互或真实设备联调。** |
| 2026-12-02 | `01b4795`（客户部署与操作手册 + 交付契约修复） | **新增客户交付文档并修正两处会导致客户操作失败的问题**：① 新增 `docs/CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md`，覆盖产品边界、端口/环境规划、源码与容器构建、配置基线、首次初始化、探针自检、业务开通顺序、31 个 Resource 的日常操作、开放 API 签名规范、Webhook 验签、备份升级回滚、安全加固、已知边界与故障排查；② `web/src/resources/commercialOps.tsx` 的 Secret 类型下拉改为后端 `secretvault` 实际接受的六类（`NAS_RADIUS`/`RADIUS_UPSTREAM`/`PORTAL_NAS`/`PORTAL_MAC_TRIGGER`/`WEB_JWT`/`OPEN_API`），原 `NAS`/`UPSTREAM`/`RADSEC`/`PORTAL`/`WEBHOOK` 会被 `Reference()` 拒绝；③ `internal/webserver/server.go` 将 `/api/v1/billing/payments/notify` 加入 `JwtSkipPrefix`——商户回调依赖渠道 HMAC/RSA2 验签、无法携带管理 JWT，签名与金额校验保持 fail-closed。**仅做 `go build ./...` / `npm run type-check` 静态校验，未执行测试、商户回调联调或部署演练。** |
| 2026-12-02 | `bcdb5ca`（商业化前后端闭合） | **商业化 AAA 系统前后端完成闭合**：新增通用 `ActionButton`（参数表单 + 确认弹窗 + API 调用 + 通知 + 刷新），把后端约 24 个商业化写端点全部接入前端——① 财务：账期生成/结算/CSV 导出、发票开具/作废、信用控制执行/信用策略、退款（Idempotency-Key）、会话/NAS重启/死信三类对账、会话审计导出；② 运维：配置发布/回滚/快照、License 安装/吊销、Webhook CRUD/重试/探针、租户增删改、CoA 任务重试；③ 新建 5 个此前完全缺失的资源页：Secret 生命周期（含审计抽屉）、操作日志、迁移状态（自定义对象端点）、计费目录（套餐/订阅/计费项）、开放 API 凭证；④ 侧边栏 `CustomMenu` 按 RADIUS/网络/计费/运营/系统五组重写，31 个 Resource 全部可达，双语 i18n 键补齐；⑤ 开放 API 凭证可管理化：新增 `sys_openapi_credential`（44 张表）+ `OPEN_API` 密钥类，AppSecret 存 `credential_secret` 托管密钥库，`openAPIAuth` 改为环境变量/DB 双源解析，管理 CRUD + 轮换 + 状态变更。**安全决策**：不实现 `/api/v1/open/sign`（该前缀跳过 JWT，无鉴权实现会成签名 oracle；小程序 `openApi()` 为未调用死代码，真实 Portal 流程走已有 auth_ticket）。**本轮未执行测试，仅 `go build ./...` / `npm run type-check` / `npm run build` 静态校验通过；设备/商户/运营商联调、压力测试、生产迁移演练、正式等保测评仍未验收。** |
| 2026-12-02 | `23502c2`（develop 唯一开发分支基线） | **分支迁移 + 商业化运维能力补齐**：`dev-freeradius-compare` 的 46 个提交（D1–D6/D9、账务商业化、CoA 租约/审计）全量快进合并至 `develop`，其后开发只在 develop。新增 6 张表（`sys_tenant` / `sys_config_release` / `sys_license` / `sys_webhook_subscription` / `sys_webhook_delivery` / `sys_schema_migration`）；① 配置发布/回滚（`sys_config_release` draft→publish→rollback，事务化 + schema 校验 + ReloadAll）；② License 离线 HMAC-SHA256 验签 + `cmd/genlicense` 签发工具 + opt-in 启动 fail-closed + API（元数据只读）；③ Webhook 出站（`internal/webhook`：HMAC 签名、投递账本、指数退避重试，支付结算成功为首个事件源）；④ 运维诊断（`/live` `/health` DB Ping `/ready` `/metrics` Prometheus 文本）；⑤ `sys_schema_migration` 版本记录 + 默认租户回填 + `TenantScope` helper + `radius_user`/`radius_online` 的 `tenant_id` 字段；⑥ 等保证据框架 `docs/compliance/EVIDENCE-FRAMEWORK.md`（初始 `未取证`）；⑦ 前端运维/租户/License/Webhook 只读资源页；测试夹具改为 `domain.Tables` 消除漂移。**本轮按用户要求未执行测试/联调，仅 `go build ./...` 与 `npm run type-check` 通过；多租户数据面强制 scope、HA/灾备、安装升级回滚、真实设备/商户联调仍未验收；EAP-SIM/AKA 与 MAC-Trigger 按证据门槛保持边界外。** |
| 2026-12-01 | `b51ea03b53ee285bc3514400a9888644d5496c50` | **认证来源快照与 3799 双来源处理**：新增 `radius_auth_grant`，Access-Accept 前持久化来源；Accounting Start 通过 NAS IP + NAS-Identifier + User-Name + Acct-Session-Id 精确消费，固化 `RadiusOnline` 与 `RadiusAccounting` 的认证来源、上游 ID、Realm、转换后用户名。3799 按源 IP 唯一识别上游或 NAS，分别使用对应 Secret 类型；上游请求仅可作用于其认证过的会话并转发所属 NAS，NAS 主动 Disconnect/CoA 只同步本地会话，不转发上游。全局 DynAuth Secret 不再作为兜底；DynAuth 增加基础属性白名单，未知属性与 VSA fail-closed；认证来源 Grant 持久化失败时 Access-Accept fail-closed。EAP 按用户要求暂缓；本轮未测试、未编译、未联调。 |
| 2026-11-27 | `3e61b9d` | 建立唯一有效基线。汇总四批二开：`064eeec` 代理子系统核心、`db452b7` DynAuth、`21db012` 管理 API、`094b575` Portal V2、`f118a52` 校园 AAA 核心、`3e61b9d` 九大接入网/认证增强模块。 |
| 2026-11-27 | `3e61b9d` | 明确"开发前对照、开发后更新、旧版删除"规则；标注孤儿包（payment/cache/analytics/pppoe）与已知失败。 |
| 2026-11-27 | `8a1966cf1b6271d8acedeb1a969b30ebda6b5822` | **边界冻结**：PPPoE 代拨聚合网关为独立外部系统，本系统只以 RADIUS/CoA 对接代拨设备；删除误置的 `internal/pppoe` 包；新增 `docs/dial-gateway-integration.md` 对接契约（依据 XuJing-Radius `DialProxy.java`）；更新第 2.1/2.3/11/16/18 节。孤儿包标注移除 pppoe。 |
| 2026-11-27 | `ab2175ba77bedf153d4f032064ce57a6fd1b1eea` | **商业化闭环**：微信/支付宝/一卡通渠道验签接线；双分录账本与退款冲正；Stop-Missing/乱序/NAS 重启/死信对账与周期 Worker；代拨 VSA 注入、拒绝原因缓存、PANABIT Stop 联动；Redis/ClickHouse 生产接线；财务 API 与前端审计页；`.env.example` 覆盖全部二开段；修复 Windows 路径测试。更新第 2.3/6.2/7/8/11/13/14/15/16/18/19 节。 |
| 2026-11-27 | 代码基准 `ab2175ba…` **不变**（本次仅文档提交，未改代码） | **业务规则澄清 7 条（用户确认，明确暂不开发）**：① 明确一次 Access-Request 中 `role=replicate` 异步抄送副本的触发点、目标、复制内容、附加 `Class`、`2s` fire-and-forget、不参与认证决策（新增 7.3，并纠正项目说明时序图误写为写 DB）；② 冻结"本项目 → 上游 RADIUS / 代拨 / 运营商 AAA **统一 PAP**、不使用 CHAP/MSCHAPv2"，如实标注代码仍会原样复制非 PAP 属性、待收紧；③ 冻结"**Accounting 按会话增量计费为必需能力（非可选）**"，如实标注 `ChargeSession` 引擎已实现但正常 Accounting 路径未接线、仅死信重放调用（新增 6.3）；④ 冻结"**CoA/强制下线也要给上游发**，按上游对接模式选择：CoA/DM → Disconnect-Request，仅 RADIUS → Accounting-Stop(2)"，标注待开发（新增 9.3）；⑤ 确认 Portal V2 方向：本项目监听 50100、报文**发往 NAS UDP 2000**；⑥ **边界修正**：DHCP/DNS/DHCPv6/Captive 引流由 **NAS 给用户推送**、**Portal Web 登录页 URL 在 NAS 配置**，仓库内模块降级为边界外参考实现、默认关闭、不纳入商业化交付面（本轮不删代码、不接线）；⑦ 明确链路 `NAS → 本项目 RADIUS → 外部代拨网关（外部系统）`，**代拨不限拨号用户**，IPoE/PPPoE/EAP/Portal 全接入类型均可把校园账号转换为运营商账号送上游 AAA，以 CoA 或 RADIUS 协议对接。更新第 2.1/2.3/3/5.2/6.3/7/8/9/10/11/16/17/18/19 节；同步 `docs/PROJECT-GUIDE.md`、`docs/dial-gateway-integration.md`、`docs/portal-v2-integration.md`、`README.md`、文档地图与 `.env.example` 注释。 |
| 2026-11-27 | 代码基准 `ab2175ba…` **不变**（本次仅文档提交，未改代码） | **新增唯一有效协议规范手册** [`docs/PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md)：参考用户提供的 Java 版《Radius-Vue-Plus 协议规范与业务流程手册》，保留证据等级体系并拆分为 `PROJECT-JAVA`（参考范式）与 `PROJECT-GO`（本仓库现状）；新增第 2 节协议族/端口辨析（2000、50100、Type 52、Type 80 四类高危混淆）、第 5 节三族 Portal 协议边界、第 7 节 FreeRADIUS 3.2.x 到 Go 侧阶段映射、第 8 节已知偏差 D1–D9（合成 Stop、出站未收紧 PAP、增量计费未接线、上游下线模式选择、MA 默认 warn、重复请求/可靠投递、Portal 头长度 Profile、MAC-Trigger/NAS Portal Client 未实现、Secret 生命周期）、第 9 节开发审查清单（含本文第 1.3 节基线强制规则）。同步 `PROJECT-GUIDE.md`、`README.md`、双语文档地图与 `portal-v2-integration.md` 索引。**本轮未改动代码、未运行编译/测试/联调**；偏差仅登记，后续开发按第 1.3 节对照推进。 |
| 2026-11-30 | 代码基准 `3f3020a7ed36b255de818f3e14349fd102ef45aa`（本次为文档收口） | **按偏差表推进 D2 / D3 / D4**：① 出站代理统一 PAP（`internal/radiusd/proxy/pap.go`：剥离 CHAP/MS-CHAP/State/EAP 与 Microsoft VSA，仅重建 PAP `User-Password`；EAP / 无映射 CHAP fail-closed；replicate 旁路不受限）；② 正常 Accounting 路径按会话增量计费（`internal/radiusd/acct_charge.go` + `ResolveChargeTarget`，Interim / Stop 按 delta 扣费、累计值持久化、失败不置 `consumed` 由死信重放）；③ 上游强制下线按 `radius_upstream.disconnect_mode` 选择 DM(3799) 或 Accounting-Stop(1813)（`proxy/upstream_disconnect.go` + `adminapi/proxy_relay.go` + PANABIT 联动 + 前端字段，30 秒进程内去重）。新增 / 更新对应单测；更新第 5.2 / 6.3 / 7.2 / 8.1 / 8.2 / 9.3 / 11.2 / 15 / 18 / 19 节及 `docs/PROTOCOL-SPEC.md`、`docs/PROJECT-GUIDE.md`、`docs/dial-gateway-integration.md`。**真实设备 / 运营商 AAA 互通与账单侧联调待验证**，跨重启上游 Stop 重投仍未纳入 `radius_coa_task`。 |
| 2026-11-30 | `b235bb3`（D1 / D5；前序基准 `3f3020a`） | **协议偏差 D1 / D5 收敛**：① D1 对账不再合成 Stop，新增 `radius_session_reconcile_marker`（`STOP_MISSING`）与 `StatusType=0` 原始审计标记，在线会话保留为离线候选，真实 Stop 才关闭；② D5 MA 默认 `enforce`、未知值 fail-closed、EAP 强制 MA、代理上游响应 MA 缺失 / 验签失败即拒绝回 NAS。新增 / 更新 billing、adminapi、domain、radiusd、proxy 单测；更新第 4.2 / 6.2 / 8.2 / 18 节与 `docs/PROTOCOL-SPEC.md` D1 / D5。**D6 / D7 / D8 / D9 及商业化能力仍待实现。** |
| 2026-12-03 | `a925504`（代码基准未变；文档修订） | **纠正 Portal / RADIUS 安全字段边界**：依据《中国移动WLAN业务PORTAL协议规范 V2.0.0》§6.2 与用户 Type 48/49/52 抓包，Portal V2 固定头为 16 字节 + TLV，不存在独立 MD5 Authenticator，也不存在 Portal 整包 MD5+Secret 校验；CHAP MD5 仅用于 ChapPassWord。RADIUS 则区分 16 字节头部 Request/Response Authenticator 与可选/按策略强制的 Type 80 Message-Authenticator（HMAC-MD5）。H3C 官方资料确认 MA 默认可选、非 EAP 请求默认不携带，可配置 request / request-reply；ME60 已确认支持 RADIUS，但当前公开资料不足以确定其各版本 MA 默认策略。**文档已纠正；源码 `internal/portal/protocol.go` 仍保留旧 32 字节头、独立 MD5 与 20 字节 Type48/49 解析，待后续修复；本轮未改代码、未测试。** |
| 2026-11-30 | `8f88b9d`（D6 / D9；前序基准 `b235bb3`） | **协议偏差 D6 / D9 收敛**：① D6 新增 `radius_auth_dedup` 与 `internal/radiusd/auth_response_cache.go`，在 `ServeRADIUS` 统一包装响应写出；按源/本地端点 + Code + Identifier + Request Authenticator 原子占位，重发命中直接回送缓存响应，不重跑管线与外部副作用；Proxy-State 按请求顺序回送并在写回前重算 MA。② D9 新增五类 Secret、`secret://TYPE/ref`、`credential_secret` / `credential_secret_audit`、`internal/secretvault`（AES-256-GCM + AAD + 指纹 + 版本轮换 + 明文拒绝开关）与管理 API，并接入 NAS / 上游 / Portal / Web Secret 解析。新增 / 更新 domain、secretvault、adminapi、proxy、radiusd 单测；更新第 4.3 / 5.2 / 14 / 18 / 19 节与 `docs/PROTOCOL-SPEC.md` D6 / D9。**外部 KMS/HSM、多实例共享会话状态、真实设备与商户联调仍未完成。** |
| 2026-11-30 | `f05eec5`（测试夹具修正） | 为 `internal/radiusd/integration_test.go` 的 Access-Request 样本补签 Message-Authenticator，使集成测试与 D5 默认 `enforce` 策略一致；`go test ./... -count=1` 全量通过，`GOOS=linux GOARCH=amd64 go build ./...` 通过。未改动生产 MA 策略。 |
| 2026-12-01 | `d6c6fa0`（账务商业化闭环，rebase 后） | **账务商业化闭环**：新增 `billing_statement` / `billing_invoice` / `billing_credit_event` 三表与 `internal/billing/commercial.go`（账期汇总、结算、开票/冲销、CSV 导出、信用控制）；`ApplyCreditControl` 经可注入 `SessionTerminator` 终止会话，`radiusd.AccountSessionTerminator` 按用户名查在线会话、写 durable `radius_coa_task` 后发 RFC 5176 Disconnect；`app/jobs.go` 新增每小时 `SchedCreditControl`（opt-in 阈值）；`adminapi/commercial.go` 暴露账单/发票/信用事件/信用策略 API；前端 `finance.tsx` + `App.tsx` 注册 3 个只读资源。测试基础设施：慢速 UDP 集成测试加 `//go:build integration` 标签，共享辅助抽到 `integration_helpers_test.go`，移除重复 `InitDb()`。**待账单侧金额核对、商户回调联调、并发压测。** |
| 2026-12-01 | `6f6b1df`（CoA 租约与审计补齐） | **CoA/DAS 租约与审计补齐**：① `CoAResult.Unknown` 标记 ACK+201 / NAK+503 / 超时 / MA 丢弃，`CoATaskManager.Pending` 仅返回 `sending`，`unknown`/`timeout` 终局不自动重发 Disconnect；② `radius_coa_task` 增加 `NasID`/`LeaseOwner`/`LeaseUntil`，`Claim` CAS 防多实例重复下发，`CompleteByOwner` 拒绝过期 owner；③ 发包前固定并持久化 Identifier，重启重投经 `NewNASSecretResolver` 走 D9 托管密钥池重新解析 NAS Secret；④ 审计查询与 CSV/JSON 导出 API + 前端只读资源；⑤ 修复远端并行提交遗留的编译错误（`dynauth_server.go` 字段引用、`sendProxiedAccept` 测试签名、`radius_auth_grant` 表名断言、未用 import）。**多实例并发与真实设备联调待验收；给上游的 Accounting-Stop 仍未纳入 durable outbox。** |

| 2026-12-04 | `7ae35b0b`（M18 外部对接凭据收敛，未测试） | NAS / 上游 RADIUS / LDAP Search Bind / Portal 历史 Secret 纳入 SecretVault 独立类型；启动监听前迁移旧明文，引用类型校验并验证现存密文；NAS / 上游管理 API 只返回配置状态；NAS 与代理缓存只保存引用，协议操作内按需解密；ConfigManager 不缓存 LDAP 明文，系统设置 API 对敏感配置脱敏且不再记录配置值。新增 LDAP Search Bind 凭据解密入口；Portal V2 不使用历史 Portal Secret。同步前端密码字段留空保持现有凭据、Secret 类型选项与协议算法边界说明。RADIUS PAP / CHAP / MS-CHAPv2 与 Portal CHAP 严格分开，SM4/SM3 不参与线上协议计算。**按用户要求未运行测试、构建、lint、数据库迁移演练或真实设备联调；不得视为生产验收。** |
| 2026-12-04 | `d3f39255`（M18 AAA 全局凭据国密迁移，未测试） | `internal/secretvault` 新写入改为 SM4-128-GCM，SM3 派生数据密钥，AAD 绑定类型/引用/版本，指纹统一改为主密钥派生 HMAC-SM3；保留旧 AES-256-GCM 解密和旧指纹校验。`radius_user.password` 与 `radius_realm_route.mapped_password` 分别迁移为 `RADIUS_USER_PASSWORD` / `PPPOE_ACCOUNT_PASSWORD` 类型 SM4-GCM 引用，启动时幂等迁移并清空订户明文列；旧中间态缺少可恢复密文时启动失败关闭，代理只通过类型限定 resolver 获取运营商密码，API 不回显。RADIUS 本地 PAP/CHAP/MS-CHAP 统一使用解密后的订户口令完成协议校验。`sys_opr.password` 新格式改为 PBKDF2-HMAC-SM3（600000 次迭代、独立随机盐）；历史 bcrypt 在成功登录后以条件更新方式升级，防止并发改密覆盖；重置工具与管理端创建/改密共用新格式。demo-seed 已改为只写 SM4 Secret 引用，不再写旧 hash 字段。**LDAP SearchBindPassword 仍待迁移；EAP 按用户要求暂缓；未运行测试/构建/lint/数据库迁移演练/设备联调。**
| 2026-12-04 | `2b36bf50`（全链路 SecretVault 入口审查与运维恢复加固；未测试） | 运行时统一拒绝明文 Secret fallback；LDAP ConfigManager 与配置发布/回滚验证引用；OpenAPI 去除环境明文凭据旁路；Webhook HMAC 纳入 `WEBHOOK_HMAC` 并在发送/重试时按操作解密；启动前验证所有 Vault 记录与 active 版本唯一性；系统备份 9.1 加入 NAS / 上游 / Realm / Portal / OpenAPI / Webhook 引用、密文与审计记录，恢复前校验 KeyRing、GCM 与目标引用，冲突 active 版本先退役；完整备份/恢复限 super operator；拒绝无法携带凭据的旧 9.0 NAS/用户备份。用户批量导入继续走统一 credential.Manager；NAS / 上游 / PPPoE / 用户 / Webhook 凭据轮换复用同一类型化引用写入新版本并自动退役旧 active；Webhook 类型注册与 managed-key 启动保护已纳入 SecretVault。另记录 `sys_cert.private_key` 与支付渠道配置仍需独立 SecretVault 专项。按要求未运行测试/构建/lint/数据库演练/联调。 |
