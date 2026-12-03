# ToughRADIUS 项目说明：架构与业务流转

> 本文面向"第一次接触本项目"的读者：用图和文字讲清**项目是什么、代码怎么分层、一次认证/计费/下线请求
> 在代码里怎么流转**。状态与验收口径以 [`ARCHITECTURE-BASELINE.md`](./ARCHITECTURE-BASELINE.md) 为准。
> 基于 `develop` 分支 `bcdb5ca`（2026-12-02；`dev-freeradius-compare` 已完成工作已全量合并至 develop，后续开发只在 develop）。

---

## 1. 一句话认识项目

ToughRADIUS 是一个用 Go 写的 RADIUS/AAA 服务器：设备（NAS/BRAS/AP）把用户的认证、计费请求发过来，
它负责**验明身份、决定授权、记录会话与话单、扣费、并支持强制下线**。同时带一个 React 管理后台，
以及经过四批二开扩展的代理转发/抄送/漫游、Portal V2 协议侧、账务与对账等商业化能力。

它既是一个标准的 RADIUS daemon（1812/1813/2083/3799），也在向"可运营的认证计费平台"演进。
**边界**：接入层（IPoE/PPPoE/EAP/Portal Web）与 DHCP/DNS/DHCPv6 引流由 **NAS** 承担；
**Portal Web 登录页 URL 在 NAS 上配置，但页面由本项目托管**（`/index`、`/indexv1`、`/indexv2`、`/indexv3` …，每台 NAS 一个页面路径），
用户在该页输入账号密码后由本项目经 Portal V2 与 NAS 交互，最终认证结果由 NAS 的 RADIUS 与 ACK_AUTH 决定。
NAS 推送时终端信息取 URL 参数，用户主动访问时终端 IP 取请求源地址、目标 NAS 由页面路径识别。
PPPoE 代拨聚合网关是**外部独立系统**，本项目只以 RADIUS/CoA 对接。

---

## 2. 分层架构

```mermaid
flowchart TB
    subgraph 终端与外部系统
        U[终端用户]
        NAS[NAS / BRAS / AP<br/>接入层: IPoE / PPPoE / EAP / Portal Web<br/>地址推送 / 引流 / Portal URL 配置]
        DIAL[外部代拨网关 / 上游运营商 AAA<br/>外部独立系统, 本项目不实现<br/>全接入类型账号转换目标]
    end

    subgraph ToughRADIUS 单二进制进程
        direction TB
        NET[接入网参考实现(边界外, 默认关闭)<br/>DHCPv4 / DNS / DHCPv6 / Captive<br/>生产由 NAS 承担, 不纳入交付面]
        RAD[AAA 数据面<br/>internal/radiusd]
        PROXY[代理子系统<br/>radiusd/proxy]
        PORTALSRV[Portal V2 协议侧<br/>internal/portal]
        PORTAL[用户 Portal Web /index /indexv1..v3<br/>本项目托管, NAS 每设备配置一个页面 URL]
        BILL[计费引擎<br/>internal/billing]
        CTRL[管理控制面<br/>adminapi + webserver]
        APP[装配与配置<br/>internal/app + config]
    end

    DB[(PostgreSQL / SQLite<br/>45 张表)]
    EXT[上游 RADIUS / 运营商 AAA<br/>镜像抄送 / DNS 服务器]

    U -->|IPoE / PPPoE / EAP / Portal Web| NAS
    U -->|HTTP| PORTAL
    NAS -->|RADIUS 1812/1813| RAD
    NAS -->|地址 / Portal URL / 引流| U
    RAD -->|转发(统一 PAP) / CoA-DM 3799| DIAL
    NAS <-->|Portal V2: 本项目 50100 ↔ NAS 2000| PORTALSRV
    RAD <--> PROXY
    PROXY <-->|转发 / 抄送| EXT
    RAD -->|话单 / 会话| DB
    RAD -->|计费事件| BILL
    BILL <--> DB
    PORTAL -->|binding_token / 登录与自助 API| CTRL
    PORTALSRV -->|auth_ticket / HTTP bridge| CTRL
    CTRL <--> DB
    APP --- RAD & CTRL & BILL & NET
    NAS <-->|CoA/DM 3799| RAD
```

**关键设计**：控制面与数据面同进程、不同职责；数据库是配置与业务事实的权威源；
**接入网引流由 NAS 承担**，仓库内对应模块为边界外参考实现、默认关闭、不纳入商业化交付面；
二开服务（代理 / Portal / DynAuth / 支付 / 缓存 / 归档）均需显式开启。
出站上游统一 PAP；**代拨不限接入类型**，IPoE/PPPoE/EAP/Portal 均可转换后转发上游运营商 AAA。

---

## 3. 代码目录地图

| 目录 | 作用 | 阅读入口 |
|---|---|---|
| `main.go` | 进程入口，`errgroup` 并行启动各服务 | 从这里看"哪些服务会被拉起" |
| `config/config.go` | 全部配置项 + 默认值 + 环境变量覆盖 | 找开关与端口 |
| `internal/domain/` | 45 个 GORM 实体与迁移清单（含 `portal_mac_binding`） | `tables.go` 看全表 |
| `internal/radiusd/` | RADIUS 核心：`radius_auth.go`、`radius_acct.go`、`auth_stages.go` | 认证管线看 `auth_stages.go` |
| `internal/radiusd/plugins/` | EAP 方法、认证校验器、策略、VSA 解析、计费 handler | `plugins/init.go` 看注册清单 |
| `internal/radiusd/proxy/` | 代理转发、抄送、负载池 | `service.go` 看路由匹配 |
| `internal/radiusd/repository/gorm/` | 数据仓储实现 | `interfaces.go` 看抽象 |
| `internal/portal/` | Portal V2 单 UDP 50100 协议侧、会话状态机、auth_ticket、MAC_QUERY 0x30 / ACK_MAC_QUERY 0x31 | `server.go` 看收发与分发；`service.go` 看业务编排 |
| `internal/portalweb/` | 托管登录页的绑定令牌 / 自助会话令牌 / 限流 / 双入口重定向解析 | `binding.go` 看 NAS 推送与主动访问解析 |
| `internal/billing/` | 计费引擎与规则 | `engine.go` 看扣费主流程 |
| `internal/accessnet/` + `dhcp` / `dnsintercept` / `dhcpv6` / `captive` | **边界外参考实现**：接入网引流由 NAS 承担，默认关闭、不纳入交付面 | `bootstrap.go` 看启停开关（仅实验室用） |
| `internal/adminapi/` | `/api/v1` 管理 API 与开放 API | `adminapi.go` 看路由注册清单 |
| `internal/webserver/` | Echo HTTP 服务、JWT、静态 UI、captive 中间件 | `server.go` 看中间件链 |
| `web/src/` | React Admin 前端（32 个资源页，商业化写操作均接入）+ 独立托管用户 Portal 页面 `web/portal/index.html` | `App.tsx` 看资源页注册；`components/ActionButton.tsx` 看通用操作按钮 |
| `miniprogram/` | 微信小程序登录 | `pages/login` |
| `docs/rfcs/` | 60+ RFC 原文（协议实现依据） | 查协议细节 |

---

## 4. 核心业务流转

### 4.1 一次 RADIUS 认证（Access-Request）

```mermaid
sequenceDiagram
    participant NAS
    participant S as radiusd.AuthService
    participant P as 9 阶段管线
    participant PX as proxy 子系统
    participant UP as 上游 RADIUS / 运营商 AAA
    participant REP as role=replicate 镜像上游
    participant DB as 数据库

    NAS->>S: UDP 1812 Access-Request<br/>(IPoE/PPPoE/EAP/Portal 均经 NAS 送达)
    S->>P: 执行管线
    P->>P: 1 元数据 → 2 NAS 查找 → 3 MA 校验 → 4 限流
    P->>PX: 5 proxy_dispatch（realm 匹配；EAP 跳过）
    alt 命中代理路由
        PX->>UP: 转发（统一 PAP：User-Name + User-Password）
        UP-->>PX: Access-Accept / Reject
        PX-->>S: 结果（重签 NAS 密钥与 MA）
    else 本地认证
        P->>P: 6 VSA 解析 → 7 加载用户 → 8 EAP 分发 → 9 插件认证
        P->>DB: 读取用户 / 套餐 / 策略
    end
    S->>REP: 管线返回后异步抄送副本<br/>（fire-and-forget，不参与决策）
    S-->>NAS: Access-Accept（限速/VLAN/Class）/ Reject
```

要点：
- **限流在代理之前**，保护后端；EAP 请求跳过代理，落本地方法引擎。
- **异步抄送副本（`role=replicate`）具体做什么**：`ServeRADIUS` 在**管线执行返回之后**、
  只要请求通过 NAS 校验且非 EAP，就**无条件**（与本地认证 / 代理分支、Accept / Reject 结果都无关）
  把原始请求逐属性复制一份，用该镜像上游自己的 Secret 重签（本地用户已知时附加
  `Class=profile=套餐名`），异步发给**所有** enabled 的 `role=replicate` 上游，`2s` 超时、
  不等待也不解析响应。它**不是写数据库**，不参与认证决策、不改变回 NAS 的结果、不产生计费扣费；
  失败只记日志与指标。用于旁路镜像 / 审计 / 同步 / 灰度 / 双写给其他 RADIUS、DNS 或分析服务器。
  与同步阻塞、决定认证结果的 `role=proxy` 完全不同。详见基线第 7.3 节。
- **出站凭据冻结为统一 PAP**：本项目 → 上游 RADIUS / 代拨网关 / 运营商 AAA 一律用
  `UserPrefix+本地名+UserSuffix` 与 `MappedPassword` 构造 `User-Name + User-Password`，
  **不使用 CHAP / MS-CHAPv2**，也不做有状态 EAP 中继；EAP 在本地终结后以 PAP 重构上游请求。
  代码现状仍会原样复制非 PAP 属性转发，属待收紧项（基线 7.2）。
- **接入方式无关**：IPoE / PPPoE / EAP / Portal Web 送来的认证一律进同一 9 阶段管线，
  均可命中 realm 路由转换后转发上游（澄清 7）。

### 4.2 计费与话单（Accounting）

```mermaid
sequenceDiagram
    participant NAS
    participant A as AcctService
    participant D as RFC 合规层
    participant H as Start/Interim/Stop handler
    participant DB as 数据库
    participant B as billing 引擎

    NAS->>A: UDP 1813 Accounting-Request
    A->>D: 校验来源 + 计算 DedupKey<br/>(源IP+端口+Identifier)
    D->>DB: 查 radius_acct_dedup（RFC 5080 去重）
    alt 重复报文
        D-->>NAS: 重放原响应
    else 新报文
        D->>DB: 落 radius_acct_record（脱敏原始属性）
        A->>H: 按 Acct-Status-Type 分发
        Note over H: 1=Start 建在线会话<br/>3=Interim 刷新累计流量<br/>2=Stop 结算并写话单
        H->>DB: radius_online / radius_accounting
        H->>B: 按会话增量计费（D3 已接线，待账单联调）
        A-->>NAS: Accounting-Response
    end
```

要点：事件时间以 **Event-Timestamp(55)** 为准；流量用 **Gigawords** 合并成 64 位；
计费是"计量事实→扣费指令"的解耦，赠品优先、幂等键防重复扣费。

- **按会话增量计费是必需能力，不是可选开关**：Interim-Update / Stop 携带**累计**计数器，
  引擎以 `本次累计 − 上次累计` 的 delta 扣费，按 `Acct-Session-Id` 幂等，流量用 64 位合并值。
  `billing.ChargeSession` 与 `internal/radiusd/acct_charge.go` 已接入正常 Accounting 路径
  （D3，Interim / Stop）；计费失败不置 `consumed=true`，由死信重放以相同幂等键重试。
  状态为"已接线，待账单侧联调"，详见基线第 6.3 节。

### 4.3 代理转发 / 抄送 / 漫游 / 负载均衡

用户在 `radius_realm_route` 里配一条域路由，就能同时实现四种能力：

| 场景 | 配置方式 | 代码路径 |
|---|---|---|
| 漫游 | `realm=edu.cn` 匹配 `user@edu.cn` | `proxy.Service.MatchRoute` → `SplitUsername` |
| 负载均衡 | `realm=*` 兜底 + `strategy=round_robin/weight` | `proxy.Service.Select` |
| 代理转发 | 上游 `role=proxy`，路由 `acct_mode=both/forward/local` | `auth_proxy_stage.go` / `acct_proxy.go` |
| 抄送 | 上游 `role=replicate` | `replicateAuthRequest` / `acct_proxy.go` |

运营商账号转换：`UserPrefix + 本地用户名 + UserSuffix` 重写用户名，`MappedPassword` 优先，
出站前剥离 CHAP / MS-CHAP / State / EAP 属性与 Microsoft VSA，仅重建 **PAP** `User-Password`
（D2，出站不使用 CHAP / MS-CHAPv2）。**账号转换与接入方式解耦**：IPoE / PPPoE / EAP /
Portal Web 经 NAS 送来的认证均可命中 realm 路由，转换后送外部代拨网关 / 上游运营商 AAA。

**给上游的强制下线（D4 已接线，待设备联调）**：CoA / 踢线**也要给上游发一份**，按上游对接模式选择：
上游用 CoA/DM → 发 `Disconnect-Request`（DM，3799）；上游只有 RADIUS → 发
`Accounting-Request` with `Acct-Status-Type=Stop(2)`（1813）。`radius_upstream.disconnect_mode`
控制分发，`adminapi/proxy_relay.go` 与 PANABIT Stop 联动均已接线；连续重复 Stop 由 30 秒进程内去重抑制，
跨重启持久化重投尚未纳入 `radius_coa_task`。上游也可通过 3799 DAS 入站反向下发 CoA。详见基线第 9.3 节。

### 4.4 CoA / 强制下线

```mermaid
sequenceDiagram
    participant Admin as 管理后台
    participant API as adminapi
    participant DB as radius_coa_task
    participant CoA as CoAService
    participant NAS

    Admin->>API: POST /sessions/:id/disconnect
    API->>DB: 先落 CoA 任务（状态 pending）
    API->>CoA: Disconnect（固定 Identifier）
    CoA->>NAS: UDP 3799 Disconnect-Request + MA
    NAS-->>CoA: ACK / NAK
    CoA-->>API: 结果
    API->>DB: 回写任务状态与 RTT
    Note over API: 若是被代理会话，也要给上游发一份：<br/>按上游模式选 DM(3799) 或 Accounting-Stop(1813)<br/>D4 已接线，待设备联调
```

任务先落库后发送，Identifier 固定，重启后可用同一 ID 重投；待补租约 fencing 与 UNKNOWN 状态。
**上游下线用上游自己的 Secret，本地 NAS 下线用 NAS 自己的 Secret**，两者不得混用；
按上游对接模式选择 DM / Accounting-Stop 已接线（D4），跨重启持久化重投待补（基线 9.3）。

### 4.5 Portal Web 认证（华为/CMCC V2）

```mermaid
sequenceDiagram
    participant U as 终端浏览器
    participant NAS
    participant W as 本项目托管登录页<br/>/index /indexv1 /indexv2 /indexv3
    participant API as /api/v1/portal/web
    participant PS as portal.Server（单 UDP 50100）
    participant RAD as RADIUS 认证

    alt NAS 推送（拦截 HTTP）
        U->>NAS: 访问网页
        NAS-->>U: 302 到 /indexv1?nasip=&wlanuserip=&usermac=&ssid=&url=
        Note over W,API: 终端信息取 URL；nasip 白名单校验确定目标 NAS
    else 用户主动访问
        U->>W: 直接输入 /index 或 /indexvN（无参数）
        Note over W,API: 终端 IP 取 TCP 源地址；页面路径 profile 选 NAS，可手动切换
    end
    W->>API: GET /bootstrap（...&profile=/indexv1）
    API-->>W: binding_token（绑定终端 IP / NAS / 入口模式）
    U->>W: 输入账号 + 密码
    W->>API: POST /login（binding_token + 账号密码）
    API->>PS: REQ_CHALLENGE → NAS UDP 2000（源端口 50100）
    NAS-->>PS: ACK_CHALLENGE (Challenge + ReqID) → 50100
    PS-->>API: auth_ticket（HMAC 签名，一次性）
    API->>PS: REQ_AUTH（CHAP/PAP，用 Challenge）→ NAS 2000
    NAS->>RAD: 自行发 RADIUS Access-Request
    RAD-->>NAS: Access-Accept / Reject
    NAS-->>PS: ACK_AUTH（最终 ErrCode）→ 50100
    PS-->>API: ACCEPT / REJECT
    API-->>W: authenticated=true/false；成功签发自助令牌
    W-->>U: 显示最终认证结果；成功后展示自助服务
    Note over RAD: RADIUS 由 NAS 发；Portal 服务器不代发、不放行网络
```

`binding_token` 将终端 IP / 目标 NAS / 入口模式在 10 分钟内绑定到登录页；`auth_ticket` 绑定
用户名/IP/MAC/Challenge、2 分钟有效、一次性消费，防重放。自助服务令牌只按令牌中的用户名查数据。
**组装 `REQ_CHALLENGE / REQ_AUTH` 的业务输入只有终端 IP + 账号 + 密码**，Challenge 由服务端自动完成。

**端口设计（采用主流商业产品，不分离）**：**单一 UDP 50100 socket** 既接收 NAS→Portal 全部报文
（ACK_CHALLENGE / ACK_AUTH / NTF_LOGOUT / STATUS_NOTIFY / **标准 MAC_QUERY 0x30=48** / 心跳），
也作为主动发送 REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT / **ACK_MAC_QUERY 0x31=49** 的本地（源）端口；
目标端口是 **NAS UDP 2000**（`portal.nas_port`、`portal_nas.port`）。
华为设备命令 `port 50100` 定义是「设备向 Portal Server 发送报文时使用的**目的端口**」，**不是按源端口回包**，
因此华为 iMaster NCE-Campus、H3C iMC、火山飞连均不拆分端口；接收 type 48 与主动发 Challenge/Auth
共用同一 50100，靠 `Type + SerialNo` 分发。设备侧把 Portal Server 指向本项目 50100，
RADIUS Access-Request 仍由 NAS 发到本项目 1812。

**登录页归属与两种入口（2026-12-03 商业化边界更新）**：登录页 URL 在 NAS 上配置，页面由本项目托管。
① **NAS 推送**：URL 带 `nasip / wlanuserip / usermac / ssid / url`，终端信息取 URL，
`nasip` 必须匹配已登记的 `portal_nas`；② **主动访问**：用户直接输入 `/index` 或 `/indexvN`，
无参数，终端 IP **只取 TCP 请求源地址**，忽略 URL 中的 IP 参数。
DHCP/DNS/DHCPv6 引流仍由 NAS 给用户推送；本项目不做用户引流，也不做 Captive 302。

**多 NAS 页面映射**：`portal_nas.login_path` 把 `/indexv1`、`/indexv2`、`/indexv3` … 分别映射到具体设备；
主动访问时以页面路径作为 NAS 标识，页面提供「选择接入设备」下拉纠正输错的不匹配页面，
`/index` 可用 `portal.default_profile` 指定默认设备。旧的 `/portal` 入口保留兼容。

**MAC 优先认证**：Portal V2 标准 `MAC_QUERY 0x30`（type 48）/`ACK_MAC_QUERY 0x31` 在同一 50100 通道处理，
命中 `portal_mac_binding` 时可选用**专用 MAC 凭据**异步完成无感知 Challenge/Auth；默认关闭，
需 RADIUS 侧配套与真实设备抓包验收。与 `PROTOCOL-SPEC.md` 5.3 的私有 MAC-Trigger 不是同一协议族。
`internal/captive` 内置表单仅为边界外参考实现，默认关闭；托管登录页不依赖它。

### 4.6 接入网引流（DHCP/DNS/DHCPv6）—— **NAS 职责，本项目边界外**

**边界修正（用户确认）**：接入网引流**是 NAS 给用户推送**的，不是本项目的职责。
**Portal Web 登录页 URL 在 NAS 上配置，页面由本项目托管在 `/index` / `/indexv1` / `/indexv2` / `/indexv3` …**；
每台 NAS 配一个页面路径，用于识别该把 Portal 报文发给哪台设备。本项目接收 NAS 送来的 RADIUS（1812/1813）
与 Portal V2 协议报文（单一 UDP 50100 ↔ NAS 2000），不负责把用户引到登录页。

| 能力 | 依据 | 由谁承担 |
|---|---|---|
| DHCPv4 地址分配 + Option 160/243（Portal URL）、Option 82（电路/远端 ID） | RFC 2131/2132/3046/7710 | **NAS** |
| 未认证用户 DNS 重定向（A 记录指向 Portal IP）+ 白名单透传 | RFC 1035 | **NAS** |
| DHCPv6 地址/前缀 + Option 103（Portal URL）、DUID/地址→用户绑定 | RFC 3315/8415/7710 | **NAS** |
| 未授权浏览器 Captive 302 + 登录页 URL 配置 | 工程实践 | **NAS** |

仓库内 `internal/dhcp`、`internal/dnsintercept`、`internal/dhcpv6`、`internal/captive`、
`internal/accessnet/bootstrap.go` 是第四批留下的**协议参考实现**，全部默认关闭、
**不纳入商业化交付面**；`TOUGHRADIUS_DHCP_*` / `DNSREDIRECT_*` / `IPV6_*` 等开关仅供实验室联调，
生产部署不应启用。本轮**暂不开发**：代码保留、不删除、不接线；后续按边界清理时再决定移除。
见基线第 11.1 节。

### 4.7 NAS → 本项目 RADIUS → 外部代拨网关（全接入类型，非本项目实现）

**链路（用户确认）**：内网用户经 NAS（IPoE / PPPoE / EAP / Portal Web 均可）把认证送到本项目
RADIUS，本项目按需把校园账号转换为运营商账号，用 **CoA 或 RADIUS 协议**对接**外部代拨网关 /
上游运营商 AAA**。代拨网关是独立开发 / 独立部署的外部系统，本项目**不实现拨号本身**
（PPPoE Discovery、LCP、会话态与内核转发）。

> **不是只有拨号用户才代拨**：所有内网通过 NAS 送来的认证均可转换转发给上游运营商 AAA；
> 账号转换与接入方式解耦。

```mermaid
sequenceDiagram
    participant U as 内网用户
    participant N as NAS / BRAS(接入层)
    participant A as 本项目 AAA
    participant D as 外部代拨网关 / 上游运营商 AAA(外部系统)

    U->>N: IPoE / PPPoE / EAP / Portal Web 接入
    N->>A: RADIUS Access-Request (1812)
    A->>A: NAS 查找 → MA 校验 → 限流 → 9 阶段管线
    opt 命中 realm 路由，需转换运营商账号
        A->>D: 转发(统一 PAP: 转换后 User-Name + User-Password, 1812)
        D-->>A: Access-Accept / Reject
    end
    A-->>N: Access-Accept/Reject (限速/VLAN/Class VSA)
    N->>A: Accounting-Request Start/Interim/Stop (1813)
    A->>A: RFC 合规话单 + 按会话增量计费(D3 已接线) + 去重
    A->>D: CoA / DM (3799) 或 RADIUS(认证/计费/Stop) 对接
    A->>N: CoA-Request / Disconnect (3799, 到期/踢线/改速)
```

- **接入侧**：NAS 承担接入方式与引流；所有接入类型统一进 9 阶段管线。
- **出站侧统一 PAP**：本项目 → 上游 RADIUS / 代拨网关 / 运营商 AAA 一律
  `User-Name + User-Password`，**不使用 CHAP / MS-CHAPv2**；EAP 在本地终结后以 PAP 重构上游请求。
- **认证**：需要运营商账号时用 `proxy_dispatch` 转换后转发（`radius_realm_route` 配置）。
- **计费**：Start/Interim/Stop 落话单，`acct_mode` 决定本地/转发/两者；
  按会话增量计费为**必需**能力，正常路径已接线（D3，见 4.2）。
- **控制与下线**：管理端或策略到期通过 `CoAService` 下发 CoA/DM（3799），任务先落库后发送；
  **给上游的下线按对接模式选择 DM 或 Accounting-Stop**（D4 已接线，待设备联调，见基线 9.3）。
- 对接属性清单、厂商差异（锐捷/Drcom/Panabit/电信/移动/联通/XuJing）见
  `docs/dial-gateway-integration.md`；代拨网关作为 RADIUS Client 时登记于 `net_nas`，
  作为上游 AAA 时登记于 `radius_upstream`。
- 已补齐三类适配：① 上游请求侧 Filter-Id/VSA 注入与 DRCOM 属性裁剪（配置驱动，不硬编码运营商 IP）；
  ② 上游拒绝原因按用户名缓存 5 分钟，只回显文案；③ PANABIT Stop 按 `disconnect_mode` 向上游发 DM 或 Accounting-Stop。

### 4.8 支付、财务账本与运营对账

```mermaid
sequenceDiagram
    participant U as 用户
    participant P as 支付渠道
    participant API as adminapi
    participant B as billing 引擎
    participant DB as 数据库
    participant CK as ClickHouse(可选)

    U->>API: 创建订单（Idempotency-Key）
    P->>API: 渠道回调（微信 v3 / 支付宝 RSA2 / 一卡通 HMAC）
    API->>API: 按渠道验签 → 校验订单金额 → 支付幂等快路径(Redis 可选)
    API->>B: MarkOrderPaid
    B->>DB: 同事务写支付单 + 资产入账 + 借贷平衡分录 + 订单状态
    Note over B,DB: 消费时按会话增量扣费并写 REVENUE_SERVICE 分录
    U->>API: 申请退款（Idempotency-Key）
    B->>DB: 校验可退金额 → CAS 扣回现金 → 反向分录 → 退款单/订单状态
    Note over B: 周期 Worker 每 5 分钟对账 Stop-Missing 与死信
    DB-->>CK: 会计报文成功后异步批量归档
```

运营对账入口：`POST /api/v1/billing/reconciliation`、`/reconciliation/nas-reboot`、
`/reconciliation/dead-letters`；账本查询：`GET /api/v1/billing/ledger`；退款：`POST /api/v1/billing/refunds`。
退款与账本均为幂等操作，重复回调不会二次入账或二次扣回。

账务商业化闭环：`POST /api/v1/billing/statements/generate`（账期账单，幂等）、
`POST /api/v1/billing/statements/:id/settle`、`GET /api/v1/billing/statements/export?period=YYYY-MM`、
`POST /api/v1/billing/invoices`、 `POST /api/v1/billing/invoices/:id/void`、
`GET /api/v1/billing/credit-events`、`POST /api/v1/billing/credit-control/run`、
`POST /api/v1/billing/accounts/:id/credit-policy`。
账期账单金额来自双分录账本求和；信用控制写不可变审计事件，欠费停机经 durable `radius_coa_task`
发 RFC 5176 Disconnect。周期任务 `SchedCreditControl` 默认关闭，需显式配置余额阈值才启用。

---

## 5. 数据模型关系（主干）

```mermaid
erDiagram
    NET_NAS ||--o{ RADIUS_ONLINE : "承载会话"
    RADIUS_USER ||--o{ RADIUS_ONLINE : "上线"
    RADIUS_PROFILE ||--o{ RADIUS_USER : "套餐策略"
    RADIUS_ONLINE ||--|| RADIUS_ACCOUNTING : "Start/Stop 话单"
    RADIUS_ACCOUNTING ||--o{ RADIUS_ACCT_RECORD : "原始属性审计"
    RADIUS_REALM_ROUTE }o--|| RADIUS_UPSTREAM : "引用上游池"
    BILLING_PLAN ||--o{ BILLING_SUBSCRIPTION : "订阅"
    RADIUS_USER ||--|| BILLING_ACCOUNT : "计费账户"
    BILLING_ACCOUNT ||--o{ BILLING_ASSET_FLOW : "幂等流水"
    BILLING_ORDER ||--o{ BILLING_PAYMENT : "支付回调"
    BILLING_ORDER ||--o{ BILLING_REFUND : "退款单"
    BILLING_ACCOUNT ||--o{ BILLING_LEDGER_ENTRY : "双分录"
    BILLING_REFUND ||--o{ BILLING_LEDGER_ENTRY : "反向分录"
    RADIUS_ONLINE ||--o{ RADIUS_COA_TASK : "强制下线任务"
```

- **认证侧**：`radius_user`（凭据/属性）→ `radius_online`（在线会话）→ `radius_accounting`（话单）。
- **运营侧**：`radius_upstream` + `radius_realm_route`（代理/漫游）；`portal_nas`（Portal 设备）。
- **计费侧**：`billing_*` 十二张表，覆盖账户、资产流水、套餐、订阅、用量、扣费、订单、支付、充值卡、
  双分录账本与退款单。
- 完整 45 张表见基线文档第 14 节。

---

## 6. 配置与端口速查

| 想做什么 | 配置项 / 环境变量 |
|---|---|
| 基本启动 | `toughradius.yml`；`-initdb` 初始化；`./toughradius -c toughradius.yml` |
| Web 管理端口 | `web.port=1816` / `TOUGHRADIUS_WEB_PORT` |
| JWT 密钥 | `web.secret` / `TOUGHRADIUS_WEB_SECRET`（生产必设） |
| RADIUS 端口 | `radiusd.auth_port=1812`、`acct_port=1813`、`radsec_port=2083` |
| 开启代理 | `radiusd.proxy_enabled=true` + `TOUGHRADIUS_RADIUS_PROXY_*` |
| 开启 CoA / Disconnect 入站 | `radiusd.dynauth_enabled=true` + `dynauth_port=3799`；来源必须登记为 `net_nas` 或 `radius_upstream(role=proxy)`，分别使用各自 Secret，不配置共享兜底密钥 |
| 开启 Portal V2 协议侧 | `portal.enabled=true` + `TOUGHRADIUS_PORTAL_*`（单一 UDP 50100，收发共用，不分离） |
| Portal NAS 端口 | `portal.nas_port=2000` / `TOUGHRADIUS_PORTAL_NAS_PORT=2000` / `portal_nas.port=2000`；REQ_* **发往 NAS UDP 2000**，源端口 50100 |
| 多 NAS 登录页 | `portal_nas.login_path` = `/indexv1` / `/indexv2` / `/indexv3` …；NAS 上把该路径配置为 Portal Web URL |
| 双入口 / MAC 认证 | `trust_redirect_user_ip` / `trust_client_ip_hint` / `default_profile` / `mac_auth_enabled` / `mac_auth_password`；见 `docs/portal-v2-integration.md` |
| 对接上游 / 代拨网关 | `radiusd.proxy_enabled=true` + `radius_upstream` / `radius_realm_route`（出站**统一 PAP**，全接入类型可转换） |
| 接入网引流（DHCP/DNS/DHCPv6） | **由 NAS 承担**；`dhcp.enabled` / `dns_redirect.enabled` / `ipv6.enabled` / `captive.enabled` 仅为边界外参考实现，生产不启用 |
| 开启开放 API | `openapi.enabled=true` + `TOUGHRADIUS_OPENAPI_CREDENTIALS=key:secret,...` |
| 开启支付渠道验签 | `payment.enabled=true` + `TOUGHRADIUS_PAYMENT_*`（生产必设，否则仅兼容裸 HMAC） |
| 开启 Redis 共享状态 | `cache.enabled=true` + `TOUGHRADIUS_CACHE_ADDR`（不可达时启动失败关闭） |
| 开启 ClickHouse 归档 | `analytics.enabled=true` + `TOUGHRADIUS_ANALYTICS_DSN` |

配置加载顺序：`-c` 指定 → 工作目录 → `/etc` → 默认值 → 环境变量覆盖。详见 `config/config.go`。

---

## 7. 开发与验证入口

```bash
# 后端构建与测试
go build ./...
go test -short ./internal/...        # -short 跳过依赖 sqlite 的 EAP 集成用例
go test ./internal/radiusd -bench=.  # 压测

# 前端
cd web && npm install && npm run build && cd ..

# 命令行工具
go run ./cmd/radtest ...        # 协议自测
go run ./cmd/certgen ...        # RadSec 证书
go run ./cmd/benchmark ...      # 压力测试

# 初始化与启动
./toughradius -initdb -c toughradius.yml
./toughradius -c toughradius.yml
```

**验证现状**（以基线第 19 节为准）：`go build ./...`、Linux 交叉编译与
`go test ./... -count=1` 全量通过（此前 Windows 路径/SQLite 路径问题已修复）。
前端依赖未安装，未执行 `npm run type-check`；真实设备互通、支付商户联调、压力测试与
生产数据库迁移演练仍**未验收**。

**2026-11-27 业务澄清的当前归属**：7 条冻结语义继续有效；其中出站统一 PAP（D2）、
按会话增量计费正常路径（D3）、给上游强制下线按模式选择 DM / Accounting-Stop（D4）
已于 2026-11-30 接线并通过 `go build ./...`、`go test ./... -count=1` 与 Linux 交叉编译；
真实设备 / 商户联调仍未验收，详见基线第 19 节。

---

## 8. 如何读源码（建议路线）

1. **启动**：`main.go` →看 errgroup 拉起哪些服务 → `internal/app` 装配。
2. **认证主线**：`radius_auth.go` → `auth_stages.go`（9 阶段）→ 各 stage 函数 → `plugins/init.go`（注册清单）。
3. **计费主线**：`radius_acct.go` → `acct_plugin_runner.go` → `plugins/accounting/handlers/*`。
4. **二开能力**：代理看 `radiusd/proxy`；Portal 看 `internal/portal`；计费/对账/账本看 `internal/billing`；
   支付看 `internal/payment`；缓存与归档看 `internal/cache`、`internal/analytics`；
   `internal/accessnet` 等接入网包为**边界外参考实现**（生产由 NAS 承担），仅供协议参考。
5. **协议细节**：查 `docs/rfcs/` 对应 RFC 原文 + `docs/rfcs/README.md`。
6. **状态与边界**：随时对照 `ARCHITECTURE-BASELINE.md`，避免重复建设或夸大完成度。

---

## 9. 与其他文档的关系

| 文档 | 定位 |
|---|---|
| [`ARCHITECTURE-BASELINE.md`](./ARCHITECTURE-BASELINE.md) | **唯一有效**的架构与开发状态基线（状态矩阵、验收口径） |
| 本文（`PROJECT-GUIDE.md`） | 面向读者的架构与业务流转说明（怎么跑起来、请求怎么流转） |
| [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) | **唯一有效**的协议规范与业务流程手册（报文结构、协议族端口辨析、交互顺序、安全校验、FreeRADIUS 对照、已知偏差清单） |
| `dial-gateway-integration.md` | 代拨/上游 AAA 对接契约（外部系统；全接入类型账号转换、RADIUS/CoA、属性清单与厂商差异） |
| `freeradius-comparison.md` | ToughRADIUS 与 FreeRADIUS 的功能模块对照证据 |
| `campus-aaa-second-dev.md` | 第三批二开（话单合规/计费/CoA/Portal 票据/开放 API）实现说明 |
| `campus-aaa-fourth-dev.md` | 第四批二开（九大模块）实现说明与权威协议依据 |
| `portal-v2-integration.md` | Portal V2 对接指南（报文算法、边界、限制） |
| `compliance/README.md` | 等保 2.0 三级技术措施说明模板（非测评报告） |
| `docs-site/` | 面向用户的双语 mdbook 手册（概述、运维、厂商对接等） |

> 本文与基线文档由同一开发流程维护：每次开发后同步更新，不新建并存版本。
