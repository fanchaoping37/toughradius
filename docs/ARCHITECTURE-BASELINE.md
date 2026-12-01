# ToughRADIUS 架构与开发基线

> **当前唯一有效的架构与开发状态文档**
> 更新日期：2026-12-01
> 仓库：`fanchaoping37/toughradius`（上游 `talkincode/toughradius`）
> 开发分支：`dev-freeradius-compare`
> 基准提交：`c516f1780ee1e6b0b571208b389162dd43a2757c`（新增 `radius_dynauth_dedup` 持久化 RFC 5176 重复请求日志、入站 Event-Timestamp 校验、上游 DM 固定 Event-Timestamp 与管理员踢线同步入队；此前新增 `radius_upstream_dm_task` durable Disconnect Outbox，覆盖 PANABIT DM 与管理端上游踢线；此前 `radius_replicate_task` 逐目的地镜像 Outbox、稳定包标识、租约与重启恢复；此前 CoA 租约 fencing / UNKNOWN 终局 / 重启重投 / 管理端审计导出 / NAS 来源操作事务审计 / 上游 Accounting-Stop durable outbox；前序 `d6c6fa0` 为账务商业化闭环——账期结算 / 发票 / 信用控制 / 欠费自动停机，`b51ea03` 为认证来源快照、Accounting Start 精确绑定、3799 双来源身份隔离与动态授权属性白名单，`8f88b9d` / `f05eec5` 为 D6/D9，`b235bb3` 为 D1/D5，`3f3020a` 为 D2/D3/D4）
> 参考范式：用户提供的 Java 版《Radius-Vue-Plus 架构与开发基线》与《协议规范与业务流程手册》。
> 本文合并此前四批二开的设计说明，历史审查证据见 `docs/freeradius-comparison.md`、
> `docs/campus-aaa-second-dev.md`、`docs/campus-aaa-fourth-dev.md`、
> `docs/portal-v2-integration.md`、`docs/dial-gateway-integration.md`（代拨网关对接契约）。
> 协议层另见唯一有效手册 [`docs/PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md)：与本文并列、维度不同，
> 本文管架构状态与验收口径，协议手册管线上规范、业务流程与已知偏差。
>
> **2026-12-01 追加（本轮性质）**：在上游 Accounting-Stop Outbox 基础上新增 `radius_replicate_task`，实现 Access / Accounting 镜像逐目的地持久化、去重、稳定包标识、租约 fencing、有限重试、启动及周期恢复；新增管理员只读查询 API 与前端列表 / 详情。按用户要求未运行测试、编译、前端构建、迁移或联调。EAP 认证按用户要求暂缓，不纳入当前开发任务。此前按偏差表推进
> **D1 / D2 / D3 / D4 / D5 / D6 / D9**：① 对账不再合成 Stop，只写 `STOP_MISSING` 离线候选（D1，`b235bb3…`）；
> ② 出站代理统一 PAP（D2）；③ 正常 Accounting 路径按会话增量计费接线（D3）；
> ④ 上游强制下线按 `disconnect_mode` 选择 DM 或 Accounting-Stop（D4）；
> ⑤ MA 默认 `enforce`、EAP 强制 MA、代理上游响应 MA 核验（D5，`b235bb3…`）；
> ⑥ 认证侧 RFC 5080 精确响应缓存与 Proxy-State 回送（D6，`8f88b9d…`）；
> ⑦ 五类 Secret 分类、AES-GCM 密文完整性、版本轮换与审计（D9，`8f88b9d…`）。
> 历史代码基准上的自动化测试记录见第 19 节；**本轮新增 Outbox 管理 API / 前端资源及 replicate Outbox 未执行测试、编译或构建**，且真实设备 / 商户联调尚未完成，均按第 1.3 节标记"待验证"。
> 2026-11-27 的 7 条业务冻结语义继续有效。
>
> **2026-12-01 追加（本轮性质）**：补齐**账务商业化闭环**——账期结算 `billing_statement`、
> 发票 `billing_invoice`、信用控制 `billing_credit_event`、账单 CSV 导出；欠费自动停机通过
> `SessionTerminator` 注入 `radiusd.AccountSessionTerminator`，经 durable `radius_coa_task` 发
> RFC 5176 Disconnect；周期任务 `SchedCreditControl` 默认 opt-in。账单/发票/信用事件 API 与
> 前端只读列表同步。仍待账单侧金额核对、商户回调联调、并发压测。
| 2026-12-01 | `4ad453c`（Disconnect Outbox 崩溃恢复收敛） | `UpstreamDMTaskManager` 对过期 sending lease 做保守恢复：attempts=0 的未发任务回 pending；已持久化发送意图的任务转 UNKNOWN，不在进程重启后重新构造报文盲目重发；Pending / Claim 只领取 pending。此举避免跨进程 Request Authenticator 未确认时重复 Disconnect。 |
| 2026-12-01 | `4ff0cac`（上游 Disconnect durable Outbox） | 新增 `radius_upstream_dm_task` 与 `UpstreamDMTaskManager`；PANABIT Stop 的 `disconnect_mode=coa` 在 Accounting-Response 前持久化，管理员主动踢线同步入队；worker 通过托管上游 Secret resolver 发送，单次 CoAService exchange 内同包 / 同 Identifier 重传；崩溃后未发出的任务可恢复，已记录发送意图但租约过期的任务转 UNKNOWN，不跨进程盲目重发；ACK / NAK 记录终态，超时或会话上下文不确定记 UNKNOWN；新增管理员只读 API 与 React Admin 页面。出站 Disconnect-Request 已固定 RFC 2869 Event-Timestamp 与 Identifier；同一 CoAService exchange 重用同一 Packet / Secret。入站 DAS 已按 RFC 5176 §6.3 校验存在的 Event-Timestamp（默认 300 秒窗口），并按源 IP/UDP 端口 + Identifier 缓存响应以抑制重复操作；重复缓存为进程内状态，重启 / 多实例共享仍待持久化收敛。按用户要求未运行测试、编译、前端构建、数据库迁移或设备联调。 |

---

## 1. 文档效力与状态定义

### 1.1 效力优先级

本文是当前架构与开发状态的唯一权威文档。发生冲突时按以下顺序判断：

1. 当前 `dev-freeradius-compare` 分支代码、`config/config.go`、`internal/domain/tables.go`；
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
| `internal/domain` | 41 个 GORM 实体与迁移清单 | 已接线 |
| `internal/app` | 应用装配、迁移、动态配置、缓存刷新、cron、metrics | 已接线 |
| `internal/adminapi` | `/api/v1` 管理 REST + 开放 API HMAC 鉴权 | 已接线 |
| `internal/webserver` | Echo HTTP/HTTPS、嵌入式 React UI、JWT、captive 中间件 | 已接线 |
| `internal/portal` | 华为/CMCC Portal V2 UDP 协议侧（50100 监听 / NAS 2000）、auth_ticket；**不托管登录页** | 已接线（仅协议侧） |
| `internal/accessnet` | DHCP/DNS/DHCPv6/Captive 统一装配 | **边界外**：NAS 职责；参考实现默认关闭，不纳入商业化交付面（本轮不删代码） |
| `internal/dhcp` / `dnsintercept` / `dhcpv6` | RFC 2131 / 1035 / 3315 接入网服务 | **边界外**：同上，仅保留为实验室/协议参考代码 |
| `internal/captive` | HTTP 302 与内置登录页 | **边界外**：Portal Web 登录页 URL 在 NAS 上配置；参考实现默认关闭，不纳入交付面 |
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
| Portal V2（协议侧） | 本项目监听 UDP **50100** 收 NAS 的 ACK/NTF；**NAS 侧 UDP 2000** 为本项目发送目标 | `portal.bind_port=50100` / `portal.nas_port=2000` / `portal_nas.port=2000` | 关闭 |
| Web 管理 | HTTP 1816 / HTTPS 1817 | `web.port` / `web.tls_port` | 启用 |
| DHCPv4 / DNS / DHCPv6 / Captive | 67 / 53 / 547 / 80（**由 NAS 承担**） | 各段 `bind_addr`（仅参考实现） | 全部关闭 / **边界外** |

- UDP 总开关 `radiusd.enabled`；关闭时不监听任何 RADIUS 端点。
- **Portal V2 方向（澄清 5）**：本项目作为 Portal Server 监听 UDP 50100；REQ_CHALLENGE / REQ_AUTH /
  REQ_LOGOUT / ACK 等报文**发往 NAS 的 UDP 2000**（华为/CMCC V2 NAS 端口）。设备侧把 Portal Server
  指向本项目 50100，并在 NAS 上配置 Portal Web 登录页 URL；RADIUS Access-Request 仍由 NAS 发到本项目 1812。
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

以下三类凭据必须分离，各自独立加密与审计：

1. NAS RADIUS Shared Secret（`net_nas.secret`）；
2. 上游 RADIUS Server Shared Secret（`radius_upstream.secret`）；
3. 用户运营商账号密码（`radius_realm_route.mapped_password`）。

另有 Portal NAS Secret（`portal_nas.secret`）、Portal MAC-Trigger Secret 与 Web JWT Secret（`web.secret`），不得混用。

**D9 已接线（代码基准 `8f88b9d`）**：新增五类 Secret 类型枚举、托管引用
`secret://TYPE/ref`、`credential_secret` / `credential_secret_audit` 两张表，以及
`internal/secretvault` 的 AES-256-GCM 加密、AAD 绑定类型/引用/版本、指纹校验、版本化轮换与管理 API。
`TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=true` 时拒绝明文 Secret；主密钥环由
`TOUGHRADIUS_SECRET_MASTER_KEYS` / `TOUGHRADIUS_SECRET_MASTER_KEY` 注入，属于本地 KeyRing 而非外部 KMS/HSM。
外部 KMS/HSM 仍是部署期可替换点，不得据本节宣称已接入 HSM。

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
| 抄送（replicate） | 每个 `role=replicate` 目的地独立写入 `radius_replicate_task`；Access 在 NAS 身份校验后先写 prepared task，管线结束补充 Class 并 ready，崩溃后 30 秒宽限恢复；Accounting 在本地 ACK 前写 ready task。Worker 用托管 Secret 重建并重签报文，固定 Identifier / Access Authenticator，按请求 Code 校验响应类型，逐目标租约与最多 8 次尝试；不参与认证决策与计费 | 已接线，待投递 / 多实例验收（详见 7.3） |
| 负载均衡 | realm=`*` 兜底路由 + round_robin / weight 池，横向分发到后端 RADIUS 节点 | 已接线 |
| 代理转发 | `proxy_dispatch` 阶段命中路由即转发，Accept/Reject 原样回 NAS（重签密钥与 MA） | 已接线 |
| 凭据转换（冻结：出站统一 PAP） | `UserPrefix+本地名+UserSuffix` 重写用户名；出站前剥离 CHAP-Password(3) / CHAP-Challenge(60) / State(24) / EAP-Message(79) 与全部 Microsoft VSA，仅重建 PAP `User-Password`（优先 `MappedPassword`） | 已接线（D2，待设备联调；见下注） |
| 漫游 | `user@realm` 按域匹配（大小写不敏感）到对应上游池 | 已接线 |
| 接入方式无关的账号转换（澄清 7） | IPoE / PPPoE / EAP / Portal Web 经 NAS 送来的认证均可命中 realm 路由，转换后送外部代拨网关 / 上游运营商 AAA | 已接线（EAP 本地终结后以 PAP 重构上游请求） |
| 上游强制下线（按对接模式选择，澄清 4） | `radius_upstream.disconnect_mode=coa` → Disconnect-Request(3799)；`=radius` → Accounting-Stop(2) 到 `acct_port`；用户名按 realm 转换 | 已接线（D4，待设备联调；见 9.3） |
| RADIUS 协议方式中继 | RFC 5176 DAS 入站（3799）校验密钥与 MA 后中继到 NAS | 已接线（默认关闭） |
| 代拨请求侧属性注入 | Filter-Id 默认 `__PAIPPXY__`（PANABIT）/ `__DIALPROXY__`（XuJing）、DRCOM 属性裁剪、原始 VSA 十六进制注入 | 已接线（配置驱动，未硬编码运营商私有 IP） |
| 上游拒绝原因缓存 | 按用户名缓存 5 分钟，仅回显 Reply-Message，不改变认证结果 | 已接线（进程内，多实例不共享） |
| PANABIT Stop 联动 | Stop 计费按上游 disconnect_mode 分发；DM 模式在 NAS ACK 前写入上游 Disconnect Outbox，RADIUS 模式写入 Accounting-Stop Outbox | 已接线，待验证 |
| EAP 代理 | 有状态 EAP 中继未实现，请求落本地管线 | 未实现 |

上游/路由表 30 秒 TTL 缓存；心跳依赖 `radius.Client` 重传与超时，无主动健康检查。

> **PAP 约束落地说明（澄清 2 / D2）**：`internal/radiusd/proxy/pap.go` 在报文构造前解析出站凭据：
> EAP → `ErrEAPNotSupported`；仅有 CHAP / MS-CHAP 且未配置 `MappedPassword` → `ErrUpstreamPAPRequired`
> （fail-closed，由 `proxy_dispatch` 合成 Reject）；配置了 `MappedPassword` → 剥离挑战式属性后以
> 运营商账号 + PAP 密码出站；无凭据请求（如 MAC-only）允许转发但不注入密码。
> `role=replicate` 抄送副本仍逐属性复制，不受此约束（审计镜像，非认证转发）。
> 已通过代理包单测，**真实运营商 AAA 互通待验证**。

### 7.3 `role=replicate` 逐目的地持久化镜像（澄清 1）

| 维度 | 行为（以当前代码为准） |
|---|---|
| **触发点** | Access：`stageNasLookup` 在 NAS 身份校验成功后创建 prepared task，之后管线返回时补充套餐 `Class` 并置 ready；若进程在中途崩溃，worker 在 30 秒宽限后发送无 Class 的原始副本。条件仍为 `Proxy != nil`、NAS 校验成功、非 EAP。Accounting：`dispatchAcctProxy` 在 Accounting-Response 前为每个目标创建 ready task。抄送与 Accept / Reject 结果无关。 |
| **发给谁** | `Service.ReplicateTargets()`：所有 `status=enabled && role=replicate` 的 `radius_upstream`，**每个目标各发一份**；不走 realm 路由、不做负载均衡选择、不含 `role=proxy` 目标。 |
| **复制什么** | `buildReplicaPacket` 逐属性复制原始 Access-Request（含 VSA），跳过 `Message-Authenticator` 后用**该 replicate 上游自己的 Secret** 重新签名；Accounting 副本额外重算 RFC 2866 Request Authenticator。`User-Name` / `User-Password` 保持原值，**不做账号转换**。 |
| **附加信息** | 若本地用户已加载且套餐缓存命中，追加 `Class = profile=<套餐名>`，让镜像/分析服务器识别用户套餐与用户组；计费副本 `enrichClass=""`，不附加。 |
| **怎么发** | `radius_replicate_task` 每个目的地一条记录；worker 启动时立即 drain、之后每 10 秒执行，单轮最多 100 条；租约 45 秒，多实例 CAS claim，发送前持久化 attempts，每轮最多 2 次、总预算 8 次，单次 2 秒，失败 30 秒后重试。目标端口保持现有行为：所有副本均投递 `auth_port`。 |
| **不影响什么** | 不参与认证决策、不改变回 NAS 的 Access-Accept / Reject、不产生计费扣费、不写在线会话；发送结果只影响镜像任务状态。`sent` 表示收到与请求 Code 匹配且经 RADIUS 客户端验证的响应，超预算无响应为 `unknown`，构包失败为 `failed`。 |
| **用途** | 旁路镜像 / 审计 / 数据同步 / 灰度 / 双写，把认证请求副本交给其他 RADIUS、DNS 或分析服务器（对应一期"抄送给其他 radius 或 dns 服务器"需求）。镜像服务器与本项目**不共享状态**。 |
| **与 `role=proxy` 的区别** | `proxy` 同步阻塞、命中 realm 路由、转换凭据、**上游响应决定本项目的认证结果**；`replicate` 异步旁路、不命中路由、不转换凭据，响应仅用于更新投递状态、不回传 NAS、不影响认证决策。 |
| **计费侧同样存在** | `dispatchAcctProxy` 在 Accounting-Response 发出前为每个 replicate 上游持久化一条 ready task；Accounting-Request 仍投递到现有 `auth_port`，端口策略待设备联调确认。 |
| **已知限制** | 任务已持久化且按目的地独立去重，但尚未做数据库迁移、多实例与真实镜像服务器验收；当前不保证同一目的地严格发送顺序，尚无历史任务保留 / 清理策略，`unknown` 暂无人工重投入口。副本仍不是审计真相源或计费依据，目标端口仍需部署侧确认。 |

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

- ~~对账合成 Stop（D1）~~：**D1 已修正**（见 6.2）：只写 `STOP_MISSING` 离线候选标记，不合成 Stop、不关闭会话。
- ~~按会话增量计费的正常 Accounting 路径接线（澄清 3，商业化必需）~~：**D3 已完成**（见 6.3）：
  正常路径已接线并通过单测，待真实设备与账单联调。
- 预付/后付账期结算、发票、欠费停机策略的自动执行（当前账务可扣费但未有完整信用控制周期）。
- ACADEMIC_TERM 学期周期需学校日历配置，不臆造起止时间。
- 真实商户凭证与渠道回调联调；多实例 Redis 共享缓存已可配置，但渠道侧生产证书/密钥需部署时注入。
- 账期对账报表与财务导出尚未形成正式凭证格式。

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

## 10. Portal 与内置登录页

### 10.1 角色边界（冻结）

Portal、NAS、RADIUS 是三个独立角色：Portal 经 NAS 触发认证，NAS 再向 RADIUS 发 Access-Request；
**Portal 不直接作为 NAS 调用 RADIUS**。Portal 认证成功不等于用户上线或计费开始。

**端口与方向（澄清 5，用户确认）**：Portal Web 认证（华为/CMCC V2）报文由本项目**发给 NAS**，
**NAS 使用 UDP 2000 端口**。本项目 Portal Server 监听 UDP **50100**，用于接收 NAS 的
ACK_CHALLENGE / ACK_AUTH / NTF_LOGOUT / 心跳；REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT / ACK
发往 NAS 的 UDP 2000（`portal.nas_port=2000`、`portal_nas.port=2000`）。设备侧把 Portal Server
指向本项目 50100，并在 NAS 上配置 Portal Web 登录页 URL；RADIUS Access-Request 仍由 NAS 发到本项目 1812。
详见 `docs/portal-v2-integration.md`。

### 10.2 已实现（`internal/portal`）

- 华为/CMCC Portal V2：32 字节头、MD5 验证字、CHAP `MD5(ReqID低8位‖密码‖Challenge)` 与 PAP；
  Challenge / Auth / Logout / Info / 心跳、SerialNo 会话状态机、ACK 匹配、重传、NTF_LOGOUT。
- `auth_ticket`：HMAC-SHA256 签名、2 分钟 TTL、绑定用户名/IP/MAC/Challenge、一次性消费、防重放。
- HTTP bridge：`/api/v1/portal/challenge|auth|logout|session`，供外部登录页调用；`RequireTicket=true`。
- **内置登录页与 302（第四批 `internal/captive`）——边界外**：Portal Web 登录页 URL 由 **NAS 配置**
  （澄清 6），本项目 Portal 模块只做 UDP 协议侧、**不托管登录页、不做用户引流**。该参考实现
  默认关闭且不纳入商业化交付面，本轮不删代码、不接线。

### 10.3 待验证 / 未实现

- V3（48 字节头 / SHA256）、H3C 私有方言、MAC-Trigger Type 48/52 业务闭环。
- 真实设备互通与抓包复核（Portal 逐字节格式无厂商公开权威全文；重点复核 NAS 侧 2000 端口方向）。
- Portal 会话状态仅在进程内存，多实例需 sticky 路由。
- **用户引流与登录页托管由 NAS 承担**（DHCP/DNS/DHCPv6 + Captive 302 + NAS 上配置 Portal Web URL），
  本项目不提供这些 Server；见第 11.1 节。

---

## 11. 接入网与代拨设备对接

### 11.1 接入网引流（NAS 职责，本项目边界外；澄清 6）

**冻结边界**：接入网引流**由 NAS 给用户推送**，本项目不提供这些 Server：

- NAS 通过 DHCPv4 / DHCPv6 给用户分配地址，并下发 Option 160 / 243（Portal Web URL）、
  Option 82（电路/远端 ID）、Option 103（DHCPv6 Portal URL）；
- NAS 做未认证用户的 DNS 重定向与 Captive 302，把浏览器带到登录页；
- **Portal Web 登录页 URL 在 NAS 上配置**（指向外部 Portal Web / 独立 Portal 产品）；
- 本项目只接收 NAS 发来的 RADIUS（1812/1813）与 Portal V2 协议报文（50100 ↔ NAS 2000），不参与引流。

| 模块（仓库内） | 依据 | 归属 | 状态 |
|---|---|---|---|
| DHCPv4（Option 53/3/6/51/54、82、160/243） | RFC 2131/2132/3046/7710 | NAS | **边界外**：参考实现默认关闭，不纳入交付面 |
| DNS 引流（A 记录劫持 / 白名单透传） | RFC 1035 | NAS | **边界外**：同上 |
| DHCPv6（Solicit/Advertise/Request/Reply、DUID、Option 103） | RFC 3315/8415/7710 | NAS | **边界外**：同上 |
| Captive 302 / 内置登录页 | 工程实践 | NAS 配置登录页 URL | **边界外**：默认关闭，不托管页面 |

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
| EAP-pwd | 52（**非 103**，RFC 5931） | P-256 PWE/Commit/Confirm、MSK/EMSK | 已实现 |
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
- 前端：react-admin 资源页 16 个（含二开 `proxy.tsx` 的代理/域路由/Portal NAS/账户/订单/CoA 任务，
  以及 `finance.tsx` 的账本与退款审计页；代拨厂商字段已接入域路由表单）。
- 小程序：`miniprogram/pages/login` 走 Portal auth_ticket；API 工具由后端签名，不内嵌 AppSecret。

---

## 14. 数据模型（38 张表）

| 分组 | 表 |
|---|---|
| 系统 | `sys_config`、`sys_opr`、`sys_opr_log`、`sys_cert` |
| 网络 | `net_node`、`net_nas` |
| RADIUS 核心 | `radius_profile`、`radius_user`、`radius_online`、`radius_accounting`、`radius_auth_grant`（认证来源快照）、`radius_session_action_audit` |
| 代理 / Portal | `radius_upstream`、`radius_realm_route`、`portal_nas` |
| 话单 / 去重 | `radius_acct_record`、`radius_acct_dedup`、`radius_auth_dedup`、`radius_session_reconcile_marker` |
| Secret 生命周期 | `credential_secret`、`credential_secret_audit` |
| CoA / 上游 Stop Outbox | `radius_coa_task`、`radius_upstream_stop_task` |
| 计费 | `billing_account`、`billing_asset_flow`、`billing_plan`、`billing_subscription`、
  `billing_session_usage`、`billing_charge`、`billing_order`、`billing_payment`、`billing_card`、`billing_card_batch`、
  `billing_ledger_entry`、`billing_refund`、`billing_statement`、`billing_invoice`、`billing_credit_event` |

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
| EAP-MD5/TLS/TTLS/PEAP/PWD | EAP Method Engine（现有代码保留） | **暂缓，不纳入当前开发与验收** |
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

**必须纳入交付规划**：多租户隔离（当前仅 `node_id` 弱隔离）、策略发布/回滚、会话对账、财务账务闭环、
CoA 租约与审计导出、HA/灾备、License、安装升级回滚、数据迁移、API/Webhook、运维诊断与正式验收。

**不属于本系统（NAS 承担，澄清 6）**：DHCPv4/DHCPv6 地址推送与 Option（含 Portal Web URL）、
DNS 重定向、Captive 302、NAT/DPI/防私接/IPAM/设备配置下发。仓库内对应模块为**边界外参考实现**、
默认关闭、不纳入商业化交付面；**Portal Web 登录页 URL 在 NAS 上配置**，本项目只做 Portal V2 UDP 协议侧。
**需单独立项**：RadSec 生产 PKI、TACACS+、Diameter、云 PKI、跨区域无损会话切换、EAP-SIM/AKA（需 AuC）。

---

## 18. 当前状态矩阵（2026-12-01，基准 6f6b1df）

| 功能域 | 状态 | 已有实现 | 缺失 / 待验证 |
|---|---|---|---|
| RADIUS Access | 已实现，待验收 | 9 阶段管线、PAP/CHAP、策略、限流、MA；**全接入类型统一入站**（澄清 7）；出站代理统一 PAP 收紧（D2）；MA 默认 `enforce` + EAP 强制 / 代理响应核验（D5）；**RFC 5080 精确响应缓存与 Proxy-State 回送（D6）** | 设备互通、属性矩阵、并发压测；出站 PAP 与 MA 策略待运营商 AAA / NAS 互通验证；多实例共享会话状态仍待验收 |
| Accounting / Session | 已实现，待设备联调 | Start/Interim/Stop、RFC 合规、去重、话单、Stop-Missing/乱序/NAS 重启/死信对账；**缺失 Stop 只标 STOP_MISSING、不合成 Stop（D1）**；按会话增量计费正常路径已接线（D3） | 报表导出、多实例并发验收、账单侧联调；离线候选与真实 Stop 的运营处置流程待确认 |
| 代理 / 抄送 / 漫游 | 已实现，待验收 | realm 路由、三种池、**出站仅 PAP** 凭据转换、DAS 中继；replicate 异步旁路语义明确（7.3）；**上游下线按模式选择 DM/Stop（D4）** | 主动健康检查、EAP 代理、多实例会话；设备联调 |
| EAP | **暂缓** | 现有代码保留，不继续开发，不纳入当前商业版验收 | 未经用户重新确认不恢复 EAP 开发 |
| 计费 / 账务 | 已实现，待验收 | 多资产、赠品优先、幂等、订单/卡、双分录账本、退款冲正、账本 API；`ChargeSession` 增量引擎及正常 Accounting 路径已接线（D3）；账期结算、发票、账单 CSV 导出、信用控制与欠费自动停机（可注入 terminator，durable CoA outbox） | 账单侧金额核对、并发压测、真实商户回调 |
| CoA / Disconnect / Upstream Stop Outbox | 已接线，待验收 | RFC 5176、NAS CoA/DM durable task、固定 ID 重投、DAS 双来源隔离与属性白名单、NAS 来源操作事务审计；管理端上游 DM / Accounting-Stop 按模式分发；欠费停机经 `AccountSessionTerminator` 写 durable CoA 任务；新增 `radius_upstream_stop_task` 覆盖管理端与 PANABIT 上游 Accounting-Stop；新增 `radius_upstream_dm_task` 覆盖 PANABIT DM 与管理端上游 Disconnect-Request，均通过托管上游 Secret 解析、租约 fencing、启动 / 周期恢复与只读管理页；出站 DM 固定 Event-Timestamp / Identifier，入站 DAS 校验时间窗并通过 `radius_dynauth_dedup` 持久化重复请求占位 / 原始响应，跨实例共享；管理员踢线在 NAS 操作前同步写入上游 Outbox | 真实数据库并发 / 崩溃窗口验收、真实 NAS / 上游 AAA 联调、上游 Secret 轮换与任务恢复演练；DynAuth processing 占位在进程崩溃时安全阻止重执行但可能造成无响应，需核查；UNKNOWN / NAK / FAILED 仅只读展示，人工重投 / 结案策略待定义；handoff 跨会话重投仍禁用 |
| Portal V2 | 部分实现 | UDP 协议侧、**50100 监听 / NAS 2000 发送方向明确**（澄清 5）、auth_ticket、HTTP bridge | V3/H3C、MAC-Trigger、设备互通、多实例状态；登录页 URL 由 NAS 配置、本项目不托管（澄清 6） |
| 接入网 DHCP/DNS/DHCPv6 | **边界外（NAS 职责）** | 仓库内仅为协议参考实现，默认关闭 | 不纳入商业化交付面；Portal Web 登录页 URL 在 NAS 上配置（11.1），本轮不删代码 |
| 代拨网关对接（RADIUS/CoA） | 已接线，待联调 | 网关/NAS 认证计费受理、**全接入类型（IPoE/PPPoE/EAP/Portal）统一账号转换转发**（澄清 7）、**出站仅 PAP**（D2）、CoA/DM 双向、VSA 注入、拒绝原因缓存、PANABIT Stop 按模式联动（D4） | 真实设备抓包联调、CTCC/CMCC/CUCC 固定 IP 模板、DNS 抄送、上游 Stop / Disconnect Outbox 互通与多实例验收；契约见 `docs/dial-gateway-integration.md` |
| ~~PPPoE 拨号实现~~ | **已移出本系统** | 独立代拨聚合网关项目负责 | 本系统不实现 Discovery/LCP/AF_PACKET；`internal/pppoe` 已删除 |
| 支付渠道 | 已接线，待商户联调 | 微信 v3 / 支付宝 RSA2 / 一卡通验签、金额校验、回调幂等、账本联动 | 真实商户凭证与渠道回调联调 |
| Redis / ClickHouse | 已接线，待部署验证 | Store 接口 + Redis 支付幂等快路径、MergeTree 话单归档、显式启用失败关闭 | DSN 注入、故障演练、多实例共享验收 |
| 管理面 / 开放 API | 已实现 | JWT、HMAC、幂等、审计、财务 API；Secret 列表 / 轮换 / 审计 API（D9）；账单 / 发票 / 信用事件 / 信用策略 API | 配置发布审批、License；托管密钥 API 待真实部署验证 |
| Secret 生命周期 | 已接线，待部署验证 | 五类 Secret、`secret://TYPE/ref`、AES-GCM 完整性、版本轮换、审计表、生产明文拒绝开关（D9） | 外部 KMS/HSM 未接入；主密钥注入、备份与吊销流程待部署验证；Portal MAC-Trigger 仍为边界外 |
| 前端 / 小程序 | 部分实现 | 14 个资源页、小程序登录 | 依赖未安装验证、二开页面设备联调 |
| 等保材料 | 文档模板 | `docs/compliance/README.md` | 正式测评报告、制度落地证据 |

---

## 19. 验收原则

任何能力只有在**代码、数据库、权限、安全、审计、文档与必要验证**均有证据后才能标记"完成"。
静态源码、接口契约、数据库表、监听端口或设计文档都不能单独证明业务闭环或生产就绪。

**历史验证结果（代码基准 `3f3020a`，2026-11-30 复验）**：

1. `go build ./...` 通过；`GOOS=linux GOARCH=amd64 go build ./...` 通过。
2. `go test ./... -count=1` **全量通过**（含 config、EAP SQLite、billing、radiusd、proxy、adminapi 等包）；
   D2 出站 PAP、D3 增量计费、D4 上游下线模式相关单测均已纳入并通过。
   此前 Windows 路径断言与 `path.IsAbs` 问题已修复：配置路径保持 workdir 的分隔符约定，
   配置中的 `/etc/...` 在 Windows 也识别为绝对路径；SQLite 使用 `filepath.IsAbs/Join`。
3. 前端 `web/` 依赖未安装（无 `node_modules`），本轮未运行 `npm run type-check`；
   `proxy.tsx` 的 `disconnect_mode` 字段与既有 `finance.tsx` 需依赖安装后完成构建验证。
4. `coverage.out` 为陈旧产物，不可当全项目覆盖率。
5. **未验收边界**：真实 NAS / 运营商 AAA 抓包互通、支付商户回调、压力测试、生产数据库迁移演练，
   以及上游 Stop Outbox 的真实上游 ACK/NAK 互通、迁移和多实例验收；按第 1.3 节不得把"单测通过"写成"生产就绪"。
6. D1 / D5 增量验证：`domain`、`billing`、`adminapi`、`proxy`、`app` 包全量通过，
   `radiusd` 短模式通过；`radiusd` 非短模式在 10 分钟上限内因 EAP 集成用例的 SQLite 迁移过慢未跑完，
   最终全量验收阶段需单独重跑，不得据此宣称完整套件已通过。
7. **D6 / D9 增量验证（代码基准 `8f88b9d`，集成测试修正 `f05eec5`）**：`go build ./...` 通过；
   `domain`、`secretvault`、`adminapi`、`radiusd/proxy`、`radiusd -short` 相关包测试通过。
   D6 覆盖精确响应字节重放、源端口隔离、Proxy-State 顺序与重签名；D9 覆盖 AES-GCM 防篡改、
   版本轮换、审计链、引用类型校验与生产明文拒绝。
8. **最终全量验证（代码基准 `f05eec5`）**：`go test ./... -count=1` 全量通过，
   `GOOS=linux GOARCH=amd64 go build ./...` 通过。首次非短模式曾因集成测试样本未携带
   Message-Authenticator、在 D5 默认 `enforce` 下被正确丢弃而等待响应超时；已在
   `internal/radiusd/integration_test.go` 为 Access-Request 样本补签 MA 后重跑通过。
   该修复只修正测试夹具，不改变生产 MA 策略。
9. 前端 `web/node_modules` 仍缺失，未执行 `npm run type-check`；此项继续列为待验证。
10. **2026-12-01 前序轮次：按用户要求未执行任何测试、编译、压力测试或设备联调。**
11. **2026-12-01 上游 Stop Outbox：按用户要求未执行测试、编译、压力测试、数据库迁移演练或真实上游联调；新表迁移与 worker 运行状态均待验证。**
12. **2026-12-01 Outbox 运维查询：新增上游 Stop 任务只读 API / React Admin 页面；按用户要求未执行 Go 测试 / 编译、前端 type-check / build、数据库迁移或设备联调。该管理面仅观察任务状态，不提供 UNKNOWN 自动重发。**
14. **2026-12-01 上游 Disconnect Outbox：新增 `radius_upstream_dm_task`，PANABIT Stop 的 `disconnect_mode=coa` 在 Accounting-Response 前入队，管理员主动踢线也入队；后台 worker 通过托管 vault 解析上游 Secret，使用固定 Identifier 并由单次 CoAService exchange 完成一次 RFC 5176 重传，ACK/NAK 分别落终态，超时 / 无法确认落 UNKNOWN 且不跨任务自动重发；新增管理员只读 API 与 React Admin 列表 / 详情。按用户要求未执行测试、编译、前端构建、数据库迁移或上游联调。Event-Timestamp 属性尚未加入，跨进程重传的 Request Authenticator 稳定性也未验证，见第 19 节待办。**
13. **2026-12-01 Replicate Outbox：新增 `radius_replicate_task` 与逐目标 worker，Access 在 NAS 校验后预建任务并在管线后补 Class，Accounting 在本地 ACK 前入队；启动 / 周期 drain、租约 fencing、8 次重试上限、只读管理 API / 前端。按用户要求未执行测试、编译、前端构建、迁移或真实目标联调。**
14. **2026-12-01 上游 Disconnect Outbox 初始实现**：新增 `radius_upstream_dm_task`，PANABIT Stop 的 `disconnect_mode=coa` 在 Accounting-Response 前入队，管理员主动踢线也入队；后台 worker 使用托管上游 Secret、固定 Identifier、ACK/NAK/UNKNOWN 状态、保守崩溃恢复与只读管理页。该阶段的 Event-Timestamp 与管理员入队时序偏差已由本节 15 收敛。
15. **2026-12-01 本轮重放保护与管理员踢线可靠性收敛**：新增 `radius_dynauth_dedup`（共享数据库唯一键、processing 占位、原始响应字节、过期行条件重占位与机会性清理），入站 DAS 对携带的 Event-Timestamp 按 300 秒窗口校验；出站 DM 任务固定 Event-Timestamp 与 NAS-Port；管理员 POST Disconnect 在 NAS UDP 请求前同步写上游 Outbox，DELETE force-offline 在同一 DB 事务内写 Outbox 并删除在线记录。按用户要求未运行测试、编译、前端构建、数据库迁移或设备联调；新增表迁移、真实数据库并发和 processing 崩溃窗口仍待验证。**

**2026-11-27 业务澄清的当前归属**：7 条冻结语义继续有效；其中 ② 出站 PAP、③ 增量计费、
④ 上游下线模式选择已于本轮落地并有自动化验证，详见第 6.3 / 7.2 / 9.3 / 18 节；
其余语义（replicate 旁路、Portal 方向、NAS 引流归属、全接入类型转发）保持原状态。

---

9. **账务商业化与测试基础设施（2026-12-01）**：`go build ./...`、`go test ./... -count=1 -timeout 1200s`（**全量通过**，含 billing 275s / radiusd 100s / adminapi 30s / secretvault 25s）、`GOOS=linux GOARCH=amd64 go build ./...` 均通过。此前一次全量超时是 npm install 与测试并行争抢 CPU 导致 billing 达 600s，串行复跑 275s 通过，非代码回归。新增慢速 UDP 集成测试构建标签 `//go:build integration`：默认 `go test ./...` 跳过，专项运行用 `go test -tags=integration ./internal/radiusd/ -timeout 20m`。共享辅助抽到 `integration_helpers_test.go`（无标签，供 DB 测试复用）；移除 `setupTestEnv` 重复 `InitDb()`（Init 已迁移）。所有集成用例仍在，不得写成"删除了集成测试"。前端 `npm install` 完成（352 包），`npm run type-check` 与 `npm run build` 均通过；修复 `proxy.tsx` 未使用的 `FunctionField` import。

10. **CoA 租约与审计（2026-12-01，基准 `6f6b1df`）**：`go build ./...`、`go test ./... -count=1 -timeout 1200s`（全量通过，billing 270s / radiusd 92s / adminapi 31s）、`GOOS=linux GOARCH=amd64 go build ./...` 均通过；前端 `npm run type-check` 通过。新增 UNKNOWN 语义、租约 CAS、审计导出单测；修复合并远端并行提交后的编译错误与表名断言。**多实例并发与真实设备联调仍未验收。**

## 20. 基线变更记录

| 日期 | 基准提交 | 变更摘要 |
|---|---|---|
| 2026-12-01 | `c516f17`（上游 DM Event-Timestamp / 持久化 DynAuth 重放保护 / 管理动作入队） | `radius_upstream_dm_task` 增加固定 Event-Timestamp（RFC 2869 #55）与 NAS-Port 选择器；`CoAService` 支持在 Disconnect-Request 中写入固定 Event-Timestamp，worker 每次交换使用同一 Identifier / 属性 / Secret。`dynAuthServer` 对携带 Event-Timestamp 的入站请求按 300 秒默认窗口校验，过期 / 多值请求静默丢弃；按 RFC 5176 §2.3 新增 `radius_dynauth_dedup`，以源 IP + 源 UDP 端口 + Identifier 原子占位并持久化原始响应字节，重复请求跨重启 / 多实例重放响应，processing 状态防止重复会话副作用。管理员 POST Disconnect 在本地 NAS 请求前同步写入上游意图；DELETE force-offline 在同一数据库事务中写入上游 Outbox 并删除本地在线记录；入队失败时中止本地动作，不再使用 Echo Context goroutine。按用户要求未执行测试、编译、前端构建、数据库迁移或设备联调。入站去重已使用 `radius_dynauth_dedup` 共享表持久化 processing 占位与原始响应字节，支持跨重启 / 多实例共享；处理中的崩溃任务会在窗口内阻止重复副作用，但可能导致该次请求无响应，需运维核查。真实数据库并发与 peer Event-Timestamp 时间窗待验收。** |

| 2026-12-01 | `b51ea03b53ee285bc3514400a9888644d5496c50` | **认证来源快照与 3799 双来源处理**：新增 `radius_auth_grant`，Access-Accept 前持久化来源；Accounting Start 通过 NAS IP + NAS-Identifier + User-Name + Acct-Session-Id 精确消费，固化 `RadiusOnline` 与 `RadiusAccounting` 的认证来源、上游 ID、Realm、转换后用户名。3799 按源 IP 唯一识别上游或 NAS，分别使用对应 Secret 类型；上游请求仅可作用于其认证过的会话并转发所属 NAS，NAS 主动 Disconnect/CoA 只同步本地会话，不转发上游。全局 DynAuth Secret 不再作为兜底；DynAuth 增加基础属性白名单，未知属性与 VSA fail-closed；认证来源 Grant 持久化失败时 Access-Accept fail-closed。EAP 按用户要求暂缓；本轮未测试、未编译、未联调。 |
| 2026-11-27 | `3e61b9d` | 建立唯一有效基线。汇总四批二开：`064eeec` 代理子系统核心、`db452b7` DynAuth、`21db012` 管理 API、`094b575` Portal V2、`f118a52` 校园 AAA 核心、`3e61b9d` 九大接入网/认证增强模块。 |
| 2026-11-27 | `3e61b9d` | 明确"开发前对照、开发后更新、旧版删除"规则；标注孤儿包（payment/cache/analytics/pppoe）与已知失败。 |
| 2026-11-27 | `8a1966cf1b6271d8acedeb1a969b30ebda6b5822` | **边界冻结**：PPPoE 代拨聚合网关为独立外部系统，本系统只以 RADIUS/CoA 对接代拨设备；删除误置的 `internal/pppoe` 包；新增 `docs/dial-gateway-integration.md` 对接契约（依据 XuJing-Radius `DialProxy.java`）；更新第 2.1/2.3/11/16/18 节。孤儿包标注移除 pppoe。 |
| 2026-11-27 | `ab2175ba77bedf153d4f032064ce57a6fd1b1eea` | **商业化闭环**：微信/支付宝/一卡通渠道验签接线；双分录账本与退款冲正；Stop-Missing/乱序/NAS 重启/死信对账与周期 Worker；代拨 VSA 注入、拒绝原因缓存、PANABIT Stop 联动；Redis/ClickHouse 生产接线；财务 API 与前端审计页；`.env.example` 覆盖全部二开段；修复 Windows 路径测试。更新第 2.3/6.2/7/8/11/13/14/15/16/18/19 节。 |
| 2026-11-27 | 代码基准 `ab2175ba…` **不变**（本次仅文档提交，未改代码） | **业务规则澄清 7 条（用户确认，明确暂不开发）**：① 明确一次 Access-Request 中 `role=replicate` 异步抄送副本的触发点、目标、复制内容、附加 `Class`、`2s` fire-and-forget、不参与认证决策（新增 7.3，并纠正项目说明时序图误写为写 DB）；② 冻结"本项目 → 上游 RADIUS / 代拨 / 运营商 AAA **统一 PAP**、不使用 CHAP/MSCHAPv2"，如实标注代码仍会原样复制非 PAP 属性、待收紧；③ 冻结"**Accounting 按会话增量计费为必需能力（非可选）**"，如实标注 `ChargeSession` 引擎已实现但正常 Accounting 路径未接线、仅死信重放调用（新增 6.3）；④ 冻结"**CoA/强制下线也要给上游发**，按上游对接模式选择：CoA/DM → Disconnect-Request，仅 RADIUS → Accounting-Stop(2)"，标注待开发（新增 9.3）；⑤ 确认 Portal V2 方向：本项目监听 50100、报文**发往 NAS UDP 2000**；⑥ **边界修正**：DHCP/DNS/DHCPv6/Captive 引流由 **NAS 给用户推送**、**Portal Web 登录页 URL 在 NAS 配置**，仓库内模块降级为边界外参考实现、默认关闭、不纳入商业化交付面（本轮不删代码、不接线）；⑦ 明确链路 `NAS → 本项目 RADIUS → 外部代拨网关（外部系统）`，**代拨不限拨号用户**，IPoE/PPPoE/EAP/Portal 全接入类型均可把校园账号转换为运营商账号送上游 AAA，以 CoA 或 RADIUS 协议对接。更新第 2.1/2.3/3/5.2/6.3/7/8/9/10/11/16/17/18/19 节；同步 `docs/PROJECT-GUIDE.md`、`docs/dial-gateway-integration.md`、`docs/portal-v2-integration.md`、`README.md`、文档地图与 `.env.example` 注释。 |
| 2026-11-27 | 代码基准 `ab2175ba…` **不变**（本次仅文档提交，未改代码） | **新增唯一有效协议规范手册** [`docs/PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md)：参考用户提供的 Java 版《Radius-Vue-Plus 协议规范与业务流程手册》，保留证据等级体系并拆分为 `PROJECT-JAVA`（参考范式）与 `PROJECT-GO`（本仓库现状）；新增第 2 节协议族/端口辨析（2000、50100、Type 52、Type 80 四类高危混淆）、第 5 节三族 Portal 协议边界、第 7 节 FreeRADIUS 3.2.x 到 Go 侧阶段映射、第 8 节已知偏差 D1–D9（合成 Stop、出站未收紧 PAP、增量计费未接线、上游下线模式选择、MA 默认 warn、重复请求/可靠投递、Portal 头长度 Profile、MAC-Trigger/NAS Portal Client 未实现、Secret 生命周期）、第 9 节开发审查清单（含本文第 1.3 节基线强制规则）。同步 `PROJECT-GUIDE.md`、`README.md`、双语文档地图与 `portal-v2-integration.md` 索引。**本轮未改动代码、未运行编译/测试/联调**；偏差仅登记，后续开发按第 1.3 节对照推进。 |
| 2026-11-30 | 代码基准 `3f3020a7ed36b255de818f3e14349fd102ef45aa`（本次为文档收口） | **按偏差表推进 D2 / D3 / D4**：① 出站代理统一 PAP（`internal/radiusd/proxy/pap.go`：剥离 CHAP/MS-CHAP/State/EAP 与 Microsoft VSA，仅重建 PAP `User-Password`；EAP / 无映射 CHAP fail-closed；replicate 旁路不受限）；② 正常 Accounting 路径按会话增量计费（`internal/radiusd/acct_charge.go` + `ResolveChargeTarget`，Interim / Stop 按 delta 扣费、累计值持久化、失败不置 `consumed` 由死信重放）；③ 上游强制下线按 `radius_upstream.disconnect_mode` 选择 DM(3799) 或 Accounting-Stop(1813)（`proxy/upstream_disconnect.go` + `adminapi/proxy_relay.go` + PANABIT 联动 + 前端字段，30 秒进程内去重）。新增 / 更新对应单测；更新第 5.2 / 6.3 / 7.2 / 8.1 / 8.2 / 9.3 / 11.2 / 15 / 18 / 19 节及 `docs/PROTOCOL-SPEC.md`、`docs/PROJECT-GUIDE.md`、`docs/dial-gateway-integration.md`。**真实设备 / 运营商 AAA 互通与账单侧联调待验证**，跨重启上游 Stop 重投仍未纳入 `radius_coa_task`。 |
| 2026-11-30 | `b235bb3`（D1 / D5；前序基准 `3f3020a`） | **协议偏差 D1 / D5 收敛**：① D1 对账不再合成 Stop，新增 `radius_session_reconcile_marker`（`STOP_MISSING`）与 `StatusType=0` 原始审计标记，在线会话保留为离线候选，真实 Stop 才关闭；② D5 MA 默认 `enforce`、未知值 fail-closed、EAP 强制 MA、代理上游响应 MA 缺失 / 验签失败即拒绝回 NAS。新增 / 更新 billing、adminapi、domain、radiusd、proxy 单测；更新第 4.2 / 6.2 / 8.2 / 18 节与 `docs/PROTOCOL-SPEC.md` D1 / D5。**D6 / D7 / D8 / D9 及商业化能力仍待实现。** |
| 2026-11-30 | `8f88b9d`（D6 / D9；前序基准 `b235bb3`） | **协议偏差 D6 / D9 收敛**：① D6 新增 `radius_auth_dedup` 与 `internal/radiusd/auth_response_cache.go`，在 `ServeRADIUS` 统一包装响应写出；按源/本地端点 + Code + Identifier + Request Authenticator 原子占位，重发命中直接回送缓存响应，不重跑管线与外部副作用；Proxy-State 按请求顺序回送并在写回前重算 MA。② D9 新增五类 Secret、`secret://TYPE/ref`、`credential_secret` / `credential_secret_audit`、`internal/secretvault`（AES-256-GCM + AAD + 指纹 + 版本轮换 + 明文拒绝开关）与管理 API，并接入 NAS / 上游 / Portal / Web Secret 解析。新增 / 更新 domain、secretvault、adminapi、proxy、radiusd 单测；更新第 4.3 / 5.2 / 14 / 18 / 19 节与 `docs/PROTOCOL-SPEC.md` D6 / D9。**外部 KMS/HSM、多实例共享会话状态、真实设备与商户联调仍未完成。** |
| 2026-11-30 | `f05eec5`（测试夹具修正） | 为 `internal/radiusd/integration_test.go` 的 Access-Request 样本补签 Message-Authenticator，使集成测试与 D5 默认 `enforce` 策略一致；`go test ./... -count=1` 全量通过，`GOOS=linux GOARCH=amd64 go build ./...` 通过。未改动生产 MA 策略。 |
| 2026-12-01 | `d6c6fa0`（账务商业化闭环，rebase 后） | **账务商业化闭环**：新增 `billing_statement` / `billing_invoice` / `billing_credit_event` 三表与 `internal/billing/commercial.go`（账期汇总、结算、开票/冲销、CSV 导出、信用控制）；`ApplyCreditControl` 经可注入 `SessionTerminator` 终止会话，`radiusd.AccountSessionTerminator` 按用户名查在线会话、写 durable `radius_coa_task` 后发 RFC 5176 Disconnect；`app/jobs.go` 新增每小时 `SchedCreditControl`（opt-in 阈值）；`adminapi/commercial.go` 暴露账单/发票/信用事件/信用策略 API；前端 `finance.tsx` + `App.tsx` 注册 3 个只读资源。测试基础设施：慢速 UDP 集成测试加 `//go:build integration` 标签，共享辅助抽到 `integration_helpers_test.go`，移除重复 `InitDb()`。**待账单侧金额核对、商户回调联调、并发压测。** |
| 2026-12-01 | `6f6b1df`（CoA 租约与审计补齐） | **CoA/DAS 租约与审计补齐**：① `CoAResult.Unknown` 标记 ACK+201 / NAK+503 / 超时 / MA 丢弃，`CoATaskManager.Pending` 仅返回 `sending`，`unknown`/`timeout` 终局不自动重发 Disconnect；② `radius_coa_task` 增加 `NasID`/`LeaseOwner`/`LeaseUntil`，`Claim` CAS 防多实例重复下发，`CompleteByOwner` 拒绝过期 owner；③ 发包前固定并持久化 Identifier，重启重投经 `NewNASSecretResolver` 走 D9 托管密钥池重新解析 NAS Secret；④ 审计查询与 CSV/JSON 导出 API + 前端只读资源；⑤ 修复远端并行提交遗留的编译错误（`dynauth_server.go` 字段引用、`sendProxiedAccept` 测试签名、`radius_auth_grant` 表名断言、未用 import）。**多实例并发与真实设备联调待验收；给上游的 Accounting-Stop 仍未纳入 durable outbox。**
| 2026-12-01 | `7b5507a66a4de1ce1efb1e18bd3c0e687abb0e6e`（NAS 来源操作审计） | 扩展 `radius_session_action_audit`，增加来源类型 / 来源 ID / 来源 IP 与请求 Session-Timeout；新增 `DynAuthService.applyNASDynamicAuthorization`，在同一数据库事务内完成 NAS 主动 Disconnect 的本地在线会话删除或 CoA 的 Session-Timeout 更新及审计写入。审计提交失败则回滚会话变更并向 NAS 返回 NAK；NAS 主动操作仍不转发上游、不合成 Accounting-Stop。更新 `docs/PROTOCOL-SPEC.md`。**按用户要求未运行测试、编译、压测或设备联调。**
| 2026-12-01 | `147a4b3b8215875d9f5c46de3bd5bb4b951c6b95`（Replicate durable Outbox） | 新增 `radius_replicate_task`，每个 replicate 目的地独立去重与持久化；Access 在 NAS 校验后预建 prepared task，管线结束补充 Class 并 ready，30 秒宽限负责崩溃恢复；Accounting 在本地 Accounting-Response 前入队。Worker 固定 Identifier / Access Authenticator、托管 Secret 重解析、租约 fencing、每轮最多 2 次、总计最多 8 次，启动与每 10 秒恢复；新增管理员只读 API 与前端列表 / 详情。PANABIT DM 仍为 best-effort。按用户要求未执行测试、编译、前端构建、迁移或联调。 |
| 2026-12-01 | `44156682bcffca78efd4ec18bd36528f82ade68b`（上游 Stop Outbox 运维查询、权限收紧与筛选） | 新增 `GET /api/v1/radius-upstream-stop-tasks`，支持状态、上游 ID、转换后用户名、Acct-Session-Id 过滤及分页；新增任务详情接口，列表 / 详情均限制管理员与超级管理员；响应 DTO 不暴露内部 dedup key / lease owner；前端新增只读列表与详情资源，并提供状态、上游 ID、用户名、Session ID 筛选。UNKNOWN / NAK / FAILED 暂不提供自动重投，避免未核实远端结果时重复发送 Stop。按用户要求未运行测试、编译、前端构建、迁移或联调。 |
| 2026-12-01 | `a58b432b93a3189f925e17a55bc625236be6075d`（上游 Accounting-Stop durable outbox） | 新增 `radius_upstream_stop_task` 与 `UpstreamStopTaskManager`，管理端踢线及 PANABIT Stop 的 RADIUS 模式统一先落库；任务不存 Secret，发送时按 Upstream ID 经托管密钥库解析；固定 Identifier / Event-Timestamp，尝试次数发包前持久化，租约 CAS 与 owner fencing，启动后及周期 Worker 恢复 `pending/sending`，ACK / NAK / UNKNOWN 明确分态；Accounting 入站去重后先写上游 Stop 意图再回 Accounting-Response。同步更新 `docs/PROTOCOL-SPEC.md`。**按用户要求未运行测试、编译、压测或设备联调，待验证。** |
