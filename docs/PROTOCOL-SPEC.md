# ToughRADIUS 协议规范与业务流程手册

> **当前唯一有效的协议规范与业务流程参考文档**
> 更新日期：2026-12-04
> 仓库：`fanchaoping37/toughradius`（上游 `talkincode/toughradius`） · 分支：`develop`（唯一开发分支）
> 建立时代码快照：`ab2175ba77bedf153d4f032064ce57a6fd1b1eea`；架构状态与滚动基准以 `docs/ARCHITECTURE-BASELINE.md` 为准
> 参考范式：用户提供的 Java 版《Radius-Vue-Plus 协议规范与业务流程手册》（Radius-Vue-Plus 商业版，Java 21）
>
> **定位（与架构基线并列，维度不同）**
> - `docs/ARCHITECTURE-BASELINE.md`：**唯一有效**的架构决策、模块状态矩阵、验收口径与变更记录；每次开发前对照、开发后必须更新。
> - 本文：**唯一有效**的线上协议结构、字段语义、交互顺序、安全校验、失败处理与业务事实边界；开发时用于查证"协议应该怎么做 / 现在做到哪 / 哪些不能做"。
> - 本文不是架构基线的 v2，不替代它，也不参与"基准提交"的滚动更新。
> - **禁止**创建 `PROTOCOL-SPEC-v2.md`、`协议规范-2026xxxx.md` 等并存版本。规范演进直接修订本文；历史状态只保留在架构基线第 20 节变更记录与各专项文档中。
>
> **本轮性质（2026-12-03）**：依据用户提供的 Portal V2 完整交互抓包，更新普通 Challenge/Auth/Logout 的 SerialNo/ReqID 关联、Type 8/14/50/52 通知解析与事件分发，并同步本手册与对接指南；按用户要求未运行测试、构建、lint、数据库迁移、UDP 联调、压测或真实 NAS 验收。
> 代码事实以 `develop` 分支源码为准（`dev-freeradius-compare` 已完成工作已全量并入）；文中所有"现状"均按架构基线第 1.2 节状态术语标注。

---

## 0. 效力、证据等级与阅读方式

### 0.1 冲突解释顺序

沿用架构基线第 1.1 节，并补充本文的适用方式：

1. 当前分支代码、`config/config.go`、`internal/domain/tables.go`；
2. 用户在项目讨论中明确确认的业务规则（含 2026-11-27 冻结的 7 条澄清）；
3. `docs/ARCHITECTURE-BASELINE.md` 的状态矩阵与已冻结架构决策；
4. 本文的规范性条文（用于判断**实现是否合规**）；
5. RFC / IANA / FreeRADIUS 3.2.x / 厂商正式资料 / 用户提供的参考手册；
6. 历史专项文档与批处理说明（仅作证据，不作当前口径）。

> 关键：**本文的规范条文不用于判定"功能是否已完成"**。一个字段写在 RFC 里、写在 Java 参考手册里，
> 或本项目有一个同名端口常量，都不等于 ToughRADIUS 已实现该能力。完成度一律以架构基线状态矩阵和源码为准。

### 0.2 证据等级

在参考范式的五级基础上，把 PROJECT 拆成两级——这是本文最容易被误读的地方：

| 标记 | 来源 | 用途 | 约束 |
|---|---|---|---|
| NORMATIVE | IETF RFC、IANA | RADIUS / EAP / CoA 线上规范 | 与实现冲突时优先修正实现，或明确写出兼容策略 |
| FR-3.2 | FreeRADIUS 3.2.x 官方文档与源码 | 请求阶段、重复请求、EAP、Proxy、Accounting 参照 | 不把 FR 内部实现当作 RFC 强制要求 |
| VENDOR | H3C / Huawei / 运营商 / 控制器正式资料 | Portal、MAC-Trigger、VSA 与设备行为 | 必须绑定 Vendor / Model / Version / Profile |
| PROJECT-JAVA | 用户提供的 Java 版 Radius-Vue-Plus 手册与其源码索引 | 参考范式中的产品实现约束（Netty、Request Journal、Grant Gate、Profile 版本化、MySQL/PostgreSQL schema） | **只代表 Java 参考产品，不代表本仓库**；不得照抄为 ToughRADIUS 能力 |
| PROJECT-GO | 本仓库 Go 源码、配置与业务决策 | ToughRADIUS 当前实现事实 | 只代表当前分支；必须带状态标注 |
| CAPTURE | 经确认的设备抓包 / 互通记录 | 补充未公开字段差异 | 记录型号、软件版本、方向、原始报文与验证结论 |

### 0.3 状态术语（与基线 1.2 一致）

`已实现（静态代码）` / `已接线` / `部分实现` / `库已实现未接线` / `未实现` / `待验证` / `暂缓` / `边界外`。
另对厂商协议使用 `UNKNOWN` / `UNVERIFIED`：厂商字段不确定时，**不猜**偏移、字符集、长度、错误码、摘要算法或重试语义。

### 0.4 每个业务流程的统一读法

第 4、5、6 节每节按三段式组织，避免把"规范"读成"已完成"：

- **规范要求**：NORMATIVE / FR-3.2 / VENDOR 的应然描述；
- **ToughRADIUS 现状**：PROJECT-GO，指向具体代码文件与状态；
- **冻结约束 / 待对齐**：用户已确认的业务规则，以及登记在第 8 节的偏差编号。

---

## 1. 目的、范围与重要边界

本手册把开发所需的协议结构、字段语义、交互顺序、安全校验、失败处理和业务边界固定在仓库内。
后续开发先查本文、架构基线和源码；遇到新 RFC、FreeRADIUS 行为变化、新 NAS 型号或抓包证据时再扩展核验。

**四条不可混淆的边界：**

1. RADIUS 是标准 AAA 协议；**NAS Portal Client（UDP 2000）**、**Portal MAC-Trigger（UDP 50100）**、
   **华为/CMCC Portal V2** 是独立的 NAS 厂商协议族，不是 RADIUS，也不是 FreeRADIUS 定义的标准协议。
2. FreeRADIUS 可承载 RADIUS AAA、EAP、Accounting、Proxy 和 Dynamic Authorization；
   它**不定义**本项目的 Portal Web、NAS Portal Client、MAC-Trigger、套餐、钱包或财务协议。
3. 本文是项目摘要与本地索引，**不替代** RFC、IANA 和厂商原始资料。RFC 全文归档于 `docs/rfcs/`，
   精选、面向实现的索引见 `docs-site/src/zh/rfc-index.md` 与 `docs-site/src/en/rfc-index.md`。
4. 参考范式是 Java 产品。其 Netty UDP Listener、Request Journal、Grant Gate、Profile 版本化配置、
   全量安装 SQL 等属于 PROJECT-JAVA；本文只提炼可移植的**协议契约与业务事实边界**，不复制其实现。

---

## 2. 协议族与端口辨析（新增设备支持前先读本节）

端口相同不代表协议相同。三族厂商协议与 RADIUS 共用或相邻端口号，是本项目最容易被误接的地方。

| 协议族 | 端口 | 方向 | 本项目角色 | 状态 | 依据 |
|---|---|---|---|---|---|
| RADIUS Authentication | UDP 1812（历史 1645） | NAS → 本项目 | RADIUS Server | 已接线 | NORMATIVE / RFC 2865 |
| RADIUS Accounting | UDP 1813（历史 1646） | NAS → 本项目 | RADIUS Server | 已接线 | NORMATIVE / RFC 2866 |
| Dynamic Authorization | UDP 3799 | 双向 | CoA/DM Server 与 Client | 已接线（入站默认关闭） | NORMATIVE / RFC 5176 |
| 华为/CMCC Portal V2 | 本项目**单一** UDP 50100（收发共用，源端口也是 50100）；发往 NAS 2000 | 双向 | 独立 Portal V2 UDP 协议服务 | 已接线，待设备验证；不包含浏览器 Portal Web | VENDOR / 华为 S 系列 & iMaster NCE-Campus 文档 + 澄清 5 |
| NAS Portal Client | UDP 2000（NAS 侧） | Portal 应用 → NAS | **未实现该协议族** | UNVERIFIED / 边界外 | PROJECT-JAVA（参考范式 4.x） |
| Portal MAC-Trigger（私有） | UDP 50100（Server 侧） | NAS → Server | **未实现该协议族** | UNVERIFIED / 边界外 | PROJECT-JAVA（参考范式 5.x） |

> **同一编号 48/49 的两套语义**：本项目当前 Portal Type 48/49 按用户提供的抓包命名为 `REQ_MACBINDING_INFO = 0x30(48)` /
> `ACK_MACBINDING_INFO = 0x31(49)` 是当前 Portal 50100 通道的 MAC 绑定信息查询；本次抓包的设备型号 / 软件版本尚未登记，不能将命名推广为所有 Huawei/CMCC 设备的通用规范；
> PROJECT-JAVA 参考范式的 **MAC-Trigger 私有协议** Type 48/49 是另一套 16 字节头 + Profile 扩展的
> 绑定查询（见 5.3），仍为边界外。**编号相同不代表报文头、字段或业务语义相同，禁止跨协议族推断兼容。**

### 2.1 四个高危混淆点

| 混淆点 | 澄清 |
|---|---|
| 同一个 **50100** | 本项目是**华为/CMCC Portal V2 Server** 的单一端口：既收 NAS 的 ACK_CHALLENGE / ACK_AUTH / NTF_LOGOUT / STATUS_NOTIFY / **标准 REQ_MACBINDING_INFO 0x30** / 心跳，也作为主动发 REQ_CHALLENGE / REQ_AUTH 的本地（源）端口。华为设备命令 `port 50100` 配的是「设备向 Portal Server 发报文的目的端口」，**不是按源端口回包**，所以主流商业产品（华为 iMaster NCE-Campus、H3C iMC、火山飞连）都不拆分端口。Java 参考手册中 50100 是**私有 MAC-Trigger Server** 监听端口，收 Type 48 / 52 通知；两者报文头、字段、摘要完全不同，不得按端口号或 Type 编号选解析器。 |
| 同一个 **2000** | 本项目是 **NAS 侧 Portal V2 端口**（本项目把 REQ_CHALLENGE / REQ_AUTH / REQ_LOGOUT 发往 NAS 2000）；Java 参考手册中是 **NAS Portal Client** 端口（Portal 应用主动发 REQ_AUTH）。语义接近但 Profile 不同，不得假定字段与错误码兼容。 |
| 同一个 **Type 52** | RADIUS Attribute 52 = `Acct-Input-Gigawords`（RFC 2869）；EAP Method Type 52 = `EAP-pwd`（RFC 5931，第四批新增）；MAC-Trigger Type 52 = `NTF_MACUSER_LOGOUT`（厂商私有）；Portal V2 属性编号又是另一命名空间。四者协议入口、报文头与处理器完全不同。 |
| 同一个 **Type 80** | RADIUS `Message-Authenticator`（HMAC-MD5）只属于 RADIUS Attribute 命名空间。Portal 报文没有独立 MD5 Authenticator 字段，也不使用 RADIUS Response Authenticator / MA；Portal CHAP 的 MD5 响应值属于 CHAP 认证数据，不是整包签名。 |

**结论**：新增设备支持前必须绑定 `Vendor / Model / Version / Profile` 与**端口方向**，并按架构基线第 1.3 节走开发前对照；
不得按端口号猜协议，不得把 Java 参考手册的 Profile 定义直接套到本项目 Portal V2 实现上。

---

## 3. RADIUS 基础报文规范

### 3.1 传输和端口

- Authentication/Authorization：UDP 1812；历史兼容 1645。Accounting：UDP 1813；历史兼容 1646。
  Dynamic Authorization（CoA/Disconnect）：UDP 3799（RFC 5176）。
- **端口号不能替代 NAS 身份验证**；必须结合本地监听端点、UDP 源 IP、`net_nas` 配置和 Secret 选择。
- ToughRADIUS 现状：`internal/radiusd/server.go` 按 `radiusd.enabled` 启停；`config/config.go` 管端口；
  NAS 身份与密钥由 `net_nas` 解析。入站 DAS（3799）默认关闭。

### 3.2 通用报文结构

RADIUS 报文由 20-octet 固定头和零个或多个 Attribute 组成，整数使用网络字节序：

| 偏移 | 长度 | 字段 | 语义 |
|---:|---:|---|---|
| 0 | 1 | Code | 报文类型 |
| 1 | 1 | Identifier | 请求/响应关联标识，8 bit |
| 2 | 2 | Length | 整个报文长度，含 20 字节头 |
| 4 | 16 | Authenticator | 请求或响应认证器 |
| 20 | 可变 | Attributes | Type-Length-Value 属性序列 |

RFC 2865 传统 RADIUS UDP 报文最大长度 4096 octets。解析器必须检查实际 Datagram 长度、Length 下限/上限、
截断、尾随字节、Attribute 长度至少为 2 且不越过报文边界；**不得信任未验证的 Length 或数组偏移**。

- ToughRADIUS 现状：报文解析由 `layeh.com/radius` 的 fork 承担；`internal/radiusd/plugins/accounting/packet.go`
  实现 `DedupKey` / `EventTime` / `SanitizedAttributes` / `GigawordOctets` 等边界处理。
  逐项边界用例（尾随字节、超长属性、Length 与 Datagram 不一致）**待验证**。

### 3.3 常用 Code

| Code | 名称 | 方向 / 用途 |
|---:|---|---|
| 1 | Access-Request | NAS → RADIUS |
| 2 | Access-Accept | RADIUS → NAS，认证与授权成功 |
| 3 | Access-Reject | RADIUS → NAS，拒绝 |
| 4 | Accounting-Request | NAS → RADIUS |
| 5 | Accounting-Response | RADIUS → NAS |
| 11 | Access-Challenge | RADIUS → NAS，多轮认证继续 |
| 12 / 13 | Status-Server / Status-Client | 状态探测，需按配置支持 |
| 40 / 41 / 42 | Disconnect-Request / ACK / NAK | RFC 5176 |
| 43 / 44 / 45 | CoA-Request / ACK / NAK | RFC 5176 |

未知 Code 可保留为未知值，但**不能自动进入业务处理**；未支持的 Code 按入口策略拒绝或丢弃。
ToughRADIUS 现状：Status-Server（12/13）未确认有独立业务处理，标 `待验证`。

### 3.4 Attribute 编码与常用属性

传统 Attribute 为 `Type(1) + Length(1) + Value(Length-2)`。Type 26 为 Vendor-Specific，
内部 Vendor-Id 是 IANA Private Enterprise Number，厂商子属性按对应厂商定义解析。

| Type | 名称 | 本项目主要用途 |
|---:|---|---|
| 1 | User-Name | 用户身份；代理/漫游时按 realm 重写 |
| 2 | User-Password | PAP 隐藏后的密码字段 |
| 3 | CHAP-Password | CHAP 标识符与摘要（入站可出现；出站约束见 4.3） |
| 4 / 32 | NAS-IP-Address / NAS-Identifier | NAS 身份线索，**不作为 Secret 选择依据** |
| 5 | NAS-Port | 端口号 |
| 6 | Service-Type | 服务类型 |
| 8 | Framed-IP-Address | IPv4 授权地址 |
| 11 | Filter-Id | 代拨厂商策略引用（见 `dial-gateway-integration.md`） |
| 18 | Reply-Message | 响应文本；上游拒绝原因缓存读取此属性 |
| 24 | State | 多轮认证不透明载体 |
| 25 | Class | 服务端不透明分类数据，按 RFC 语义往返；抄送副本附加 `Class=profile=…` |
| 26 | Vendor-Specific | 厂商扩展 |
| 27 / 28 | Session-Timeout / Idle-Timeout | 会话时长限制 |
| 30 / 31 | Called-Station-Id / Calling-Station-Id | AP / 终端上下文 |
| 33 | Proxy-State | Proxy 链路状态，遵循顺序与回送语义 |
| 40 | Acct-Status-Type | Start=1 / Stop=2 / Interim=3 / Accounting-On=7 / Off=8 |
| 41 | Acct-Delay-Time | NAS 发送延迟 |
| 42 / 43 | Acct-Input-Octets / Acct-Output-Octets | 32 位流量低位计数 |
| 44 | Acct-Session-Id | NAS 会话标识 |
| 46 | Acct-Session-Time | 会话时长 |
| 49 | Acct-Terminate-Cause | 结束原因 |
| 52 / 53 | Acct-Input-Gigawords / Acct-Output-Gigawords | 对应 Octets 的 2^32 回绕计数 |
| 55 | Event-Timestamp | NAS 事件时间（RFC 2869） |
| 61 | NAS-Port-Type | 接入媒介类型 |
| 64 / 65 / 81 等 | Tunnel 属性 | VLAN / 隧道授权，按 RFC 与 NAS Profile |
| 79 | EAP-Message | 承载 EAP 数据 |
| 80 | Message-Authenticator | HMAC-MD5 完整性校验属性 |
| 85 | Acct-Interim-Interval | Interim 周期 |
| 87 | NAS-Port-Id | 端口标识 |
| 89 | Chargeable-User-Identity | CUI |
| 95 / 96 / 97 | NAS-IPv6-Address / Framed-Interface-Id / Framed-IPv6-Prefix | IPv6 身份与授权 |

> 属性编号以 RFC + IANA + 厂商字典为准（仓库 `docs/rfcs/` 收录 50 个 RFC 原文，`share/` 字典来自 FreeRADIUS）。
> 本项目 VSA 解析在 `internal/radiusd/plugins/vendorparsers/`；华为 2011 / H3C 25506 / 锐捷 4881 / Cisco 9 / 中兴 3902。
> 配置驱动字典尚未完成，属 `部分实现`。

### 3.5 Authenticator、Message-Authenticator 与 Secret

必须区分三种认证器：

1. **Request Authenticator**：Access-Request 的 16 字节随机值，用于 PAP User-Password 隐藏等算法输入；
   它本身不是对整个 Access-Request 的通用签名。
2. **Response Authenticator**：响应摘要绑定原请求 Authenticator、Code、Identifier、Length、响应属性和
   Shared Secret；必须使用与请求对应的 Secret 验证。
3. **Message-Authenticator（Type 80）**：RFC 2869 的 HMAC-MD5 完整性保护；
   计算时按规范把该属性 Value 置零后参与 HMAC。严格校验长度、重复属性策略与报文类型要求。

Accounting-Request 的 Request Authenticator 用 RFC 2866 规则，**不能套用** Access-Request 的随机值规则；
CoA / Disconnect 用 RFC 5176 对应规则。响应必须以原始请求上下文校验。

**协议认证算法与数据库静态加密必须分层，不能互相替代：**

- **RADIUS PAP**：User-Password 按 RFC 2865 §5.2 使用 NAS/上游对应的 Shared Secret 与该请求的 Request Authenticator 执行分块 MD5 隐藏/还原。它不是 CHAP 算法，也不是 SM4-GCM，更不等同于 TLS 传输加密。
- **RADIUS CHAP**：按 RFC 1994 计算 MD5(CHAP-Identifier || 原始密码 || Challenge) 并比较 CHAP-Password；不得用 PAP 的 User-Password 隐藏算法代替。
- **MS-CHAPv2**：按 RFC 2759 独立完成 Peer-Challenge、Authenticator-Challenge、ChallengeHash、NT-Response 与 Authenticator Response；需要派生密钥时遵循 RFC 3079。不得把 CHAP-MD5 或 PAP 计算当作 MS-CHAPv2。
- **Portal V2 CHAP**：只按 Portal 规范计算 ChapPassWord = MD5(ChapID || Password || Challenge)；Portal V2 没有独立的 16 字节 MD5 Authenticator。
- **数据库存储**：上述模块需要的原始业务凭据（以及 NAS / 上游 Shared Secret、LDAP Bind 密码、OpenAPI AppSecret、Webhook HMAC）在数据库中通过独立 SecretVault 类型 / SM4-GCM 可逆托管；解密仅发生在对应协议、LDAP Bind 或签名发送操作内。运行时 resolver 无条件拒绝明文，缓存只保留类型化引用；启动前校验所有密文、KeyVersion 与 active 版本唯一性。SM4 / SM3 只属于静态存储或管理后台单向口令派生，**绝不替代 RADIUS / Portal / PPP 协议线上认证计算**。
- **PPPoE**：本项目只把托管的 PPPoE 账号密码交给独立代拨网关；网关内 PPP PAP / CHAP 按 PPP 协议实现，本项目不实现或改写 PPP 认证算法。

**华为 ME60 / H3C BRAS 互通注意（厂商资料核对）**：华为 ME60 官方产品资料确认 BRAS 支持 RADIUS 认证、计费与授权，但当前已查到的公开 ME60 资料尚不足以确认各软件版本对 MA 的默认发送策略；不得据此推断 ME60 的 MA 默认必带。H3C 官方 AAA 命令手册明确：RADIUS 认证/计费报文的 MA（Type 80）默认可选，非 EAP 认证请求默认不携带；可通过 `auth-attribute message-authenticator force-mode { request | request-reply }` 与 `acct-attribute message-authenticator force-mode { request | request-reply }` 分别控制。`request` 要求请求携带 MA、响应 MA 若存在则验证；`request-reply` 要求请求和响应都携带。H3C RADIUS Server 侧另有 `radius-server message-authenticator force-reply`。因此，RADIUS 的 Response Authenticator 是 20 字节 RADIUS 固定头内的 16 字节字段；MA 是可选/按策略强制的 Type 80 属性，二者均不能套用于 Portal。项目端 MA `enforce` 是本项目策略，不代表 ME60/H3C 默认行为，部署时必须按 NAS 实际 MA 能力与配置匹配。参考：华为 ME60 产品页（https://e.huawei.com/cn/products/routers/me60，仅证明 ME60 BRAS 产品支持 RADIUS，不证明 MA 默认行为）；华为 RADIUS 说明（https://info.support.huawei.com/info-finder/encyclopedia/en/RADIUS.html）；H3C 官方中文 AAA 配置指南（https://www.h3c.com/cn/d_202601/2740734_30005_0.htm）与英文命令参考（https://www.h3c.com/en/d_202609/2934417_294551_0.htm）。Portal 字段依据《中国移动WLAN业务PORTAL协议规范 V2.0.0》（QB-D-026-2008）§6.2.1–6.2.3。

安全要求：

- 配置发布/回滚、批量用户导入、系统备份/恢复不得绕过 SecretVault。配置版本 API 对托管引用脱敏；系统备份 9.1 只携带加密凭据记录与类型化引用，恢复前验证密钥环、GCM 完整性和目标引用，且完整备份/恢复仅限 super operator；恢复成功返回 `restart_required=true`，必须重启清除运行时缓存。旧 9.0 备份缺少 NAS/订户凭据引用时拒绝恢复，避免静默恢复出不可认证设备/用户。
- Webhook HMAC 使用独立 `WEBHOOK_HMAC` 类型，发送与重试时按操作解密；OpenAPI AppSecret 仅从 `OPEN_API` SecretVault 解析，不接受环境配置中的明文旁路。

- Secret 由可信 NAS source identity 解析；**不能只用报文内 NAS-IP-Address / NAS-Identifier 选择 Secret**。
- NAS RADIUS Secret、上游 RADIUS Secret 与 Web JWT Secret 各自独立；`portal_nas.secret` 是历史兼容字段，不参与 Portal V2 报文认证，也不得拿 RADIUS Secret 代替。其他厂商私有协议凭据仅在对应协议证据明确时单独配置。
  ToughRADIUS 现状（D9 / M18 已接线）：NAS / 上游 RADIUS / LDAP Search Bind / 本地订户 / PPPoE 映射 / OpenAPI AppSecret / Webhook HMAC / Portal 历史凭据均按类型使用 secret://TYPE/ref；旧数据库明文在监听前迁移，所有密文与 KeyVersion 在启动时验证。NAS / 上游 / Webhook 管理 API 仅返回 secret_configured，LDAP 设置 API 只返回配置状态，OpenAPI 管理 API 不返回 SecretRef；NAS、代理、LDAP、Webhook 与 OpenAPI 运行缓存只保留引用，协议/签名操作内按需解密。运行时 resolver 无条件拒绝明文；更新凭据复用原引用写入新版本并退役旧 active。Portal 历史列只为清理迁移，不参与 Portal V2 报文认证。
  internal/secretvault 新写入以 SM4-128-GCM 和类型/引用/版本 AAD 保护密文完整性（历史 AES-256-GCM 仅解密兼容），
  credential_secret / credential_secret_audit 记录版本与轮换审计；
  TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=true 时拒绝明文。外部 KMS/HSM 仍属部署期替换点，
  MAC-Trigger 协议族本身仍在边界外。详见偏差 D9。
- Authenticator 使用常量时间比较；日志不得输出 Secret、密码、完整认证器或可重放敏感报文。
- 不支持或未确认的认证器 / 属性组合 **fail closed**。

ToughRADIUS 现状（D5 已收敛）：`internal/radiusd/message_authenticator.go` 提供
`disabled / warn / enforce` 三模式，配置键 `radius.RequireMessageAuthenticator`，**默认 `enforce`**；
缺配置 / 未知值 fail-closed 到 `enforce`，`warn` 仅作显式迁移观察模式。EAP 请求在任何非 disabled 模式下
强制要求 MA；代理上游 Access-Accept/Reject 缺 MA 或验签失败时不再回 NAS（UNKNOWN 不伪造成成功）。
已做 BlastRADIUS 防护与计费认证器置零计算、EAP 请求不代理 → 见偏差 D5。

---

## 4. RADIUS AAA 业务流程

### 4.1 Access-Request

**规范要求（NORMATIVE / FR-3.2）**

1. NAS 发 Access-Request 到 RADIUS。
2. 服务端根据 UDP source IP、接入 endpoint 与可信 NAS Inventory 定位 NAS。
3. 读取有效 NAS Secret 版本，验证报文边界、Request Authenticator、Message-Authenticator（存在时及规范要求时）与属性语义。
4. 执行**重复请求检测**；相同请求命中原处理状态 / 响应缓存，不能并发执行两次外部副作用。
5. 归一化用户、终端 MAC、NAS、端口、SSID、VLAN、IP、接入类型等上下文。
6. 选择 PAP / CHAP / MS-CHAPv2 / MAC / EAP 或明确配置的外部认证源。
7. 执行认证与授权策略：用户状态、终端绑定、订阅、在线限制、套餐额度、位置与 NAS 能力。
8. 生成授权快照与 Grant；只有 Grant Gate 允许时才生成 Access-Accept。
9. 用匹配 NAS Secret 生成响应认证器，持久化重复请求所需的精确响应材料，再经原 UDP endpoint 回包。

**ToughRADIUS 现状（PROJECT-GO）**

- 9 阶段管线（`internal/radiusd/auth_stages.go`）：
  `request_metadata → nas_lookup → message_authenticator → auth_rate_limit → proxy_dispatch → vendor_parsing → load_user → eap_dispatch → plugin_auth`。
  限流在代理之前，保护后端；EAP 请求跳过代理，落本地方法引擎。
- 入口：`internal/radiusd/radius_auth.go`；MA 校验见 3.5；VSA 解析见 `internal/radiusd/plugins/vendorparsers/`；
  响应属性增强（Session-Timeout / Filter-Id / Class / 限速 / VLAN）由响应增强器下发。
- 认证与计费扣费**异步解耦**：认证结果不等待账务事务（架构基线 5.2）。
- 计费侧有 `DedupKey` 去重（`plugins/accounting/packet.go`）；**D6 已接线**：
  `internal/radiusd/auth_response_cache.go` 在 `ServeRADIUS` 统一包装响应写出，
  `radius_auth_dedup` 原子占位后重发直接回送缓存响应，不重跑管线或外部副作用；
  Proxy-State 按请求顺序回送后再重算 MA（见偏差 D6）。多实例共享会话状态仍待验收。
- Java 参考手册中的 Grant Gate、授权快照、Identity Normalization 属于 PROJECT-JAVA，本项目无同名组件，
  不得据其名称推断本项目已实现。

**冻结约束**：上游出站统一 PAP（澄清 2，见 4.3）；全接入类型 IPoE / PPPoE / EAP / Portal 均可转换送上游（澄清 7，见 4.4）。

### 4.2 Access-Challenge / State / EAP

- Access-Challenge 是**继续交互，不是认证成功**。NAS 后续必须原样回送 State；服务端把 State 视为不透明值。
- 每轮 State 关联当前认证对话，按项目策略 single-use 消费 / 轮换；旧 State 不可无限重放。
- EAP-Message 可拆成多个 Attribute，按 RFC 3579 顺序拼接为一个 EAP Packet；
  **不能把多个独立 EAP Packet 塞进同一 RADIUS 报文**。EAP 报文需要 MA 完整性保护。
- **EAP 本地终止**：本项目 PEAP / EAP 本地终止；如本地 EAP 成功后还需上游认证，则另发**普通上游
  Access-Request，不透传 EAP-Message**（与澄清 7 一致：入站 EAP 可落地，出站按 PAP 转换）。
- 跨节点 State Owner 路由必须使用独立安全代理；不能把 TLS Engine、Secret Lease、Request Context
  或本机 UDP 回包资源序列化到 Redis / 网络 envelope。
- ToughRADIUS 现状：`internal/radiusd/plugins/eap/` 方法矩阵见架构基线第 12 节；
  EAP-pwd（Type 52 / RFC 5931）为第四批新增、待验证；多实例 State 共享**未实现**。

### 4.3 PAP / CHAP / MS-CHAP

- PAP：NAS 按 RFC 2865 User-Password 隐藏算法处理密码字段；它不是 TLS，也不是端到端加密。
- CHAP：使用 CHAP-Challenge（或协议规定的替代 challenge）、CHAP-Identifier 与摘要；
  CHAP-Password 不是明文密码。MS-CHAPv2：使用 Microsoft 定义的 challenge/response 与错误响应语义，
  **不能用普通 CHAP 或 PAP 比对替代**。
- 凭据存储格式必须与认证方法兼容；不可从不可逆散列反推出 PAP / CHAP 所需明文或 NT hash。
- 内部原因需区分认证失败、暂时不可用、凭据缺失与配置错误；**对 NAS 的响应不能泄漏用户是否存在或内部细节**。

**入站 / 出站边界（本项目关键约束）**

| 链路 | 允许的认证方式 | 依据 |
|---|---|---|
| NAS → 本项目（Access-Request） | PAP / CHAP / MS-CHAPv2 / MAC / EAP（按 NAS 能力） | 澄清 7 要求全接入类型入站；架构基线第 12 节 |
| 本项目 → 上游 RADIUS / 代拨 / 运营商 AAA | **统一 PAP，不使用 CHAP / MSCHAPv2** | 澄清 2（架构基线 2.1 / 5.2 / 7.2 / 11.2） |
| 本项目 Portal Server → NAS（Portal V2） | Portal 协议自有 CHAP/PAP 属性，与上游 RADIUS 无关 | `docs/portal-v2-integration.md` |

> PAP-only 是**出站代理/代拨链路**的冻结约束，**不限制 NAS 入站**；也不改变 Portal V2 段的认证模式。
> Java 参考手册 3.4「EAP 本地终止后做普通 PAP/CHAP 二次认证时，出站请求不带 EAP-Message」与本项目一致，
> 但本项目进一步收紧为**出站仅 PAP**。

**现状（D2 已接线，待设备联调）**：`internal/radiusd/proxy/client.go` 的 `buildUpstreamPacket`
在构造出站 Access-Request 前调用 `pap.go::upstreamPAPPassword`：优先用 `MappedPassword`，
其次读取入站 PAP `User-Password`；出站前剥离 `CHAP-Password(3)` / `CHAP-Challenge(60)` /
`State(24)` / `EAP-Message(79)` 与 Microsoft VSA，仅重建 PAP `User-Password`。
EAP 入站返回 `ErrEAPNotSupported`，仅有 CHAP / MS-CHAP 且无 `MappedPassword` 时
返回 `ErrUpstreamPAPRequired`（fail-closed）；无凭据请求（如 MAC-only）允许转发但不注入密码。
`role=replicate` 审计镜像仍逐属性复制，不属于认证出站。详见偏差 D2 与架构基线 7.2。

### 4.4 Proxy / Realm / 上游二次认证

FreeRADIUS 3.2.x Proxy 可参考：`authorize` 识别 realm / 目标 → `pre-proxy` 调整请求 → 发往上游并等待 →
收到响应后 `post-proxy` → 决定本地响应。

本项目约束：

- 上游 RADIUS 是独立 Server 配置与 Secret，**不是 NAS Secret**。
- 上游请求有独立 Identifier、源端口、目标、超时、重试、响应认证与 Proxy-State 管理。
- 同步上游二次认证必须**等待合法 Access-Accept / Reject / Challenge**；UDP 已发送不等于成功。
- EAP 本地终止后做普通上游二次认证时，出站请求不带 EAP-Message。
- **Accounting copy / forward 与认证代理不同**：可按策略异步发送，不阻塞 NAS ACK；
  每个目的地有独立 Outbox、幂等键与重试策略。

ToughRADIUS 现状：

- `internal/radiusd/proxy/service.go`：`MatchRoute(username)` / `SplitUsername` / `SelectUpstreams`
  （single / round_robin / weight）/ `ReplicateTargets`；上游与路由表 30 秒 TTL 缓存，无主动健康检查。
- `internal/radiusd/auth_proxy_stage.go`：`proxy_dispatch` 阶段命中路由即同步转发，
  Accept / Reject 原样回 NAS（重签 NAS 密钥与 MA），上游拒绝原因按用户名缓存 5 分钟仅影响 Reply-Message。
- `internal/radiusd/proxy/client.go`：`ForwardAuth` / `ForwardAcct` / `Replicate`；
  `internal/radiusd/proxy/dial.go`：`ApplyDialProxyProfile`（Filter-Id 厂商默认值、DRCOM 属性裁剪、
  配置驱动的原始 VSA 注入，不硬编码运营商 IP）。
- **一次 Access-Request 中 `role=replicate` 异步抄送副本**的完整语义见架构基线第 7.3 节（澄清 1）：
  `internal/radiusd/radius_auth.go` 在管线返回后无条件触发（通过 NAS 校验、非 EAP 即可），
  与本地/代理分支、Accept/Reject 结果无关；逐属性复制 + 镜像上游 Secret 重签 + 可加 `Class=profile=套餐名`，
  2 秒 fire-and-forget 发给所有 enabled 的 `role=replicate` 上游；**不等待响应、不参与认证决策、不产生计费**。
- Proxy-State 精确回送语义、独立 Outbox 与逐目的地重试策略**待核 / 待验证** → 见偏差 D6。

### 4.5 Accounting

**规范要求（NORMATIVE / FR-3.2）**

1. NAS 发 Accounting-Request（Start / Interim-Update / Stop / Accounting-On / Off）。
2. 校验 NAS 来源、Secret、Request Authenticator、属性边界。
3. 按 RFC 2866 / 2869 生成 Accounting-Response；**response-first 策略必须记录 ACK 与持久化之间的崩溃窗口**。
4. 写入 Inbox / 可靠缓冲并异步处理；未完成可靠持久化前不得宣称"ACK 后绝不丢失"。
5. 只有与成功 Access-Accept / Grant 精确关联的 Accounting Start 才建立计费 Session。
6. 通过 tenant + NAS + Acct-Session-Id + generation 关联 Start / Interim / Stop，
   处理重复、乱序、延迟、NAS 重启与 Session-ID 复用。
7. Usage 只从可信计数器快照生成；不完整方向、计数器重置或不确定回绕进入基线 / 复核状态。
8. **缺失 Stop 只能标记 STOP_MISSING / 离线候选，不合成 Stop；真实 Stop 才关闭 Session**。

计数器注意事项：

- `Acct-Input/Output-Octets` 是 32 位低位；对应 Gigawords 是高位回绕计数。
  **只有同方向低位与高位都存在时**才可组合完整 64 位值。
- 计数器下降不自动等于回绕；缺乏连续 Gigawords 证据时**不得推算流量**。
- RADIUS Type 52 / 53 与 MAC-Trigger Type 52 / 53 无关（见 2.1）。

**ToughRADIUS 现状（PROJECT-GO）**

- `internal/radiusd/radius_acct.go` + `acct_plugin_runner.go` + `plugins/accounting/handlers/`：
  Start / Interim / Stop / Accounting-On(7) / Off(8) 分流；RFC 5080 去重、脱敏原始属性落
  `radius_acct_record`；Event-Timestamp(55) 事件时间；Gigawords 合并；原始报文成功后置 `consumed=true`。
- 会话对账（`internal/billing/reconciliation.go`）：Stop-Missing、`DetectOutOfOrder`、
  `HandleNASReboot`（依据 Accounting-On 事件时间）、`RestoreDeadLetters`；
  5 分钟周期 Worker + 运营 API（架构基线 6.2）。
- **按会话增量计费为必需能力（澄清 3，架构基线 6.3；D3 已接线）**：
  `internal/billing/engine.go` 的 `ChargeSession` 按累计计数器的 delta 扣费、幂等、赠品优先、乐观锁；
  `internal/radiusd/acct_charge.go` 已在正常 Accounting 路径的异步 task（handler 成功之后）接线：
  Interim-Update / Stop 按累计 `Acct-Session-Time` 与 Gigawords 合并后的 64 位流量调用 `ChargeSession`，
  Start / Accounting-On / Off 跳过；无账户或无有效订阅返回 `ErrNoBillableTarget` 不产生死信；
  扣费失败不置 `consumed=true`，由 `RestoreDeadLetters` 以相同幂等键重放。`ResolveChargeTarget`
  为正常路径与死信重放共用。账单侧联调与并发压测待验证 → 见偏差 D3。

**D1 已修正**：对账不再写 synthetic Stop，也不 finalize `radius_accounting`。缺失 Stop 只写
`radius_session_reconcile_marker(status=STOP_MISSING)` 与一条 `StatusType=0` 的原始审计标记；
在线会话保留为离线候选，只有真实 NAS Accounting-Stop 才关闭它与写 Stop 话单。详见偏差 D1。

### 4.6 CoA / Disconnect

RFC 5176 定义 Dynamic Authorization：

- CoA-Request(43) 动态改变已授权会话属性；响应 CoA-ACK(44) / CoA-NAK(45)。
- Disconnect-Request(40) 终止会话；响应 Disconnect-ACK(41) / Disconnect-NAK(42)。
- 请求必须精确定位目标 Session；NAS 按能力应用属性并返回结果。
- 校验 source、Secret、Request Authenticator、Message-Authenticator 与目标 Session；
  **不支持属性或不明确 Session 不能假装成功**。
- NAS 来源与上游来源必须分别绑定来源身份与 Secret。
- 上游 Disconnect 需要转发 NAS 时，**只有收到并验证 NAS ACK/NAK 后才能回复上游**；
  超时 / 未知结果不能伪造 ACK。

ToughRADIUS 现状：

- `internal/radiusd/coa_service.go` + `coa_task_manager.go`：任务先落库后发送、固定 Identifier 重投。
- **认证来源快照（2026-12-01）**：`radius_auth_grant` 在 Access-Accept 前持久化来源；Accounting Start 按 NAS 源 IP + NAS-Identifier + User-Name + Acct-Session-Id 精确关联，固化 `AuthSource`、上游 ID、Realm 与转换后用户名到 `RadiusOnline` / `RadiusAccounting`。没有精确 Grant 时不以用户名猜测。
- **3799 双来源入口（2026-12-01）**：`dynauth_server.go` 按来源 IP 唯一识别上游 `role=proxy` 或 NAS，分别解析上游 / NAS Secret 类型；身份冲突或多条匹配直接丢弃。上游 CoA/DM 只允许操作其认证快照归属的会话，并转发到该会话 NAS；NAS 主动 CoA/Disconnect 只同步本地 Session，不转发上游。当前入站属性白名单只接受会话定位属性与 Session-Timeout；Filter-Id 仅允许上游请求中继，未知标准属性与厂商 VSA fail-closed。全局 DynAuth Secret 不再作为兜底。
- `internal/adminapi/proxy_relay.go` 的 `relayDisconnectUpstream`：管理端踢线时按转换后用户名向上游发 Disconnect；
  `internal/radiusd/acct_proxy.go`：PANABIT Stop 向上游 CoA 端口发 Disconnect。
- **冻结策略（澄清 4，架构基线 9.3；D4 已接线）**：给上游的强制下线按上游对接模式选择
  ——`radius_upstream.disconnect_mode=coa`（默认）→ 发 **Disconnect-Request**；
  `=radius` → 发 **Accounting-Request with Acct-Status-Type=Stop(2)** 到上游 `acct_port`。
  `proxy/upstream_disconnect.go` 构造带 RFC 2866 keyed Authenticator 的 Stop，携带转换后用户名、
  `Acct-Session-Id/Time`、64 位流量与 `Acct-Terminate-Cause=AdminReset(6)`；不携带 PAP / CHAP 凭据，
  也不添加 MA（无 EAP 时 RFC 3579 不要求，且先算 MA 会破坏 keyed Authenticator）。
  `adminapi/proxy_relay.go` 与 PANABIT Stop 联动均按模式分发，连续重复 Stop 由 30 秒进程内去重抑制；
  **给上游的 Accounting-Stop 尚未纳入 durable outbox**（本地 NAS CoA/DM 已经
  `radius_coa_task` 持久化重投，两者不同），真实互通待验证 → 见偏差 D4。
- 冻结语义：上游 Secret 不得用于 NAS 出站动态授权；上游 Disconnect 要真正下线，
  必须用该会话 NAS 自己的 Secret。handoff 后结果未知不得自动重发 Disconnect。
  **实现落地**：`CoAResult.Unknown` 标记 ACK+201 / NAK+503 / 超时 / MA 丢弃；
  `CoATaskManager.Pending` 仅返回 `sending`，`unknown`/`timeout` 为终局不自动重发。
  durable CoA 任务发包前固定并持久化 Identifier，`LeaseOwner`/`LeaseUntil` CAS 防止多实例重复下发，
  重启后经 `NewNASSecretResolver`（D9 托管密钥池）重新解析 NAS Secret 再重投。

---

## 5. Portal 协议族（厂商协议，非 RADIUS）

### 5.1 Portal V2 NAS 协议与 MAC 绑定查询（本项目 UDP 50100 ↔ NAS UDP 2000）

完整报文算法、启用配置与 API 见 `docs/portal-v2-integration.md`。Portal V2 是 NAS 厂商协议，不属于 RADIUS / FreeRADIUS 标准协议。Auth Portal 浏览器认证由后端通过 Portal V2 Challenge/Auth 与 NAS 交互；Self-Service Portal 的登录 / 改密仍走用户系统 API，只有订户主动选择本人在线终端下线时，后端才调用 Portal V2 `REQ_LOGOUT`。浏览器不直接参与 UDP 交换。

- **协议交互链**：Portal V2 服务与 NAS 交换 `REQ_CHALLENGE / REQ_AUTH / ACK_AUTH / AFF_ACK_AUTH` 等 Portal 报文；NAS 根据自身流程向 RADIUS 1812 发 Access-Request。RADIUS Access-Request **由 NAS 发出**，Portal V2 服务不代发。
- **端口设计**：单一 UDP 50100 socket 收发共用；接收 NAS 的 Challenge/Auth ACK、通知与 Type 48 查询，同时作为 Portal 发往 NAS UDP 2000 的本地源端口。两种业务靠 Type / SerialNo / ReqID 区分；普通 Portal V2 Challenge/Auth/Logout 与 Type 48/49 均使用 16 字节 Version=1 固定头，TLV 从偏移 16 开始，不存在额外 Authenticator 字段，不拆监听端口。
- **本次确认的 Type 48 原始报文（CAPTURE）**：报文开头为 `01 30`，没有 `00 00` 前缀；16 字节固定头按偏移解析：Version(1)、Type(1)、AuthType(1)、Reserved(1)、SerialNo(2)、ReqID(2)、UserIP(4)、UserPort(2)、ErrCode(1)、AttrNum(1)，TLV 从偏移 16 开始。该 Portal 报文没有独立 MD5 Authenticator 字段。
- **Type 48 TLV 数值已确认**：`0x0b` 长度 8 为六字节二进制 MAC；`0x0a` 长度 6 为四字节二进制 BAS-IP；`0x30` 长度 12 为 NAS-ID 字符串。用户给出的样例解析为 MAC `7C:67:A2:C2:8C:AB`、BAS-IP `172.10.3.25`、NAS-ID `SX-QZY-bas`。
- **Type 49 ErrCode**：`ErrCode=0` 表示 MAC 绑定查询成功；`ErrCode=1` 表示查询失败 / 没有有效绑定。无论命中与否都必须回复 Type 49；未命中不能静默丢弃请求。Type 49 原始响应抓包尚未提供，当前按 Type 48 的 16 字节头布局回显关联字段；完整响应属性布局仍待设备证据确认。
- **唯一数据源**：查询 `radius_user.mac_addr` 且要求 `bind_mac > 0`，与 RADIUS 用户 MAC 绑定策略共用同一份数据；只接受状态为 enabled 的唯一匹配用户。内部解析 `RadiusUser.Username` 仅用于判断绑定结果，不把用户名放入 Type 49 响应，除非后续原始抓包确认对应线上属性；重复绑定 fail-closed。
- **认证身份边界**：RADIUS 普通账号认证的 User-Name 是账号；RADIUS MAC 认证的 User-Name 是小写 MAC，且同时携带 Calling-Station-Id。RADIUS MAC 认证检测必须规范化比较这两个 MAC 字段；MAC 格式 User-Name 缺少或不匹配 Calling-Station-Id 时拒绝认证。
- **业务边界**：Type 48/49 查询本身不触发 Portal Challenge/Auth；NAS 根据 Type 49 结果决定后续行为。Auth Portal 登录通过本协议服务完成；Self-Service 登录、改密和 Web 会话不依赖本协议服务，但用户主动下线本人在线终端时会由后端调用 `REQ_LOGOUT`。
- **与 PROJECT-JAVA 私有 MAC-Trigger 的区别**：5.3 节仍描述另一套独立私有协议，不能按相同 Type 48/49 编号推断报文兼容。
- **未验证 / 未实现**：真实设备 Type 49 逐字节互通、未命中后的 NAS 行为、多实例 Portal 协议状态共享、V3 / H3C 私有方言仍待验证。

### 5.1.1 普通 Portal V2 请求、响应与 NAS 通知（CAPTURE）

> 本小节仅描述用户提供的同一组普通 Portal V2 报文，不是 PROJECT-JAVA NAS Portal Client 或私有 MAC-Trigger Profile。

**固定头与关联字段**

- 报文固定头为 16 字节：Version(1) / Type(1) / Pap-Chap(1) / Reserved(1) / SerialNo(2) / ReqID(2) / UserIP(4) / UserPort(2) / ErrCode(1) / AttrNum(1)；TLV 从偏移 16 开始。
- Version 字段为 1。Portal 没有独立 MD5 Authenticator，也没有整包 MD5 + Secret 校验；CHAP 的 MD5 仅用于 Chap-Password。
- **SerialNo 是逐请求报文关联号**：REQ_CHALLENGE/ACK_CHALLENGE 使用 0x0006，REQ_AUTH/ACK_AUTH/AFF_ACK_AUTH 使用 0x0007，REQ_LOGOUT/ACK_LOGOUT 使用 0x0008。请求与响应回显同一 SerialNo，新的请求分配新的 SerialNo。
- **ReqID 是认证关联字段**：REQ_CHALLENGE 初始为 0，ACK_CHALLENGE 返回 0x5150；REQ_AUTH、ACK_AUTH、AFF_ACK_AUTH 沿用 0x5150。本次 REQ_LOGOUT/ACK_LOGOUT 的 ReqID 为 0。不能把 SerialNo 当作 ReqID，也不能把 Challenge SerialNo 复用到后续 Auth/Logout。

**已确认的普通请求 / 响应**

| Type | 名称 | 方向 | 抓包确认内容 |
|---:|---|---|---|
| 1 | REQ_CHALLENGE | Portal → NAS | CHAP，AttrNum=0 |
| 2 | ACK_CHALLENGE | NAS → Portal | ErrCode=0，Challenge TLV 0x03，值 16 字节 |
| 3 | REQ_AUTH | Portal → NAS | User-Name TLV 0x01；CHAP 密码 TLV 0x04 |
| 4 | ACK_AUTH | NAS → Portal | 成功样例 ErrCode=0、AttrNum=0；失败样例 ErrCode=1，带 Session-ID 0x0b 与 Text-Info 0x05（IPOVERFLOW） |
| 7 | AFF_ACK_AUTH | Portal → NAS | ACK_AUTH 成功后发送的单向确认；抓包 AttrNum=0，无响应样本 |
| 5 | REQ_LOGOUT | Portal → NAS | AttrNum=0，ReqID=0 |
| 6 | ACK_LOGOUT | NAS → Portal | 对应 REQ_LOGOUT 的响应，ErrCode=0、AttrNum=0 |

CHAP 密码算法为 MD5(ReqID 低 8 位 || Password || 16-byte Challenge)。本次 Challenge ReqID=0x5150，CHAP ID 取低字节 0x50。

**已确认的 NAS 主动通知**

| Type | 名称 | 方向 | 抓包确认内容 |
|---:|---|---|---|
| 8 | NTF_LOGOUT | NAS → Portal | 用户 IP、SerialNo、ReqID；Text-Info 0x05，样例为 User request |
| 50 (0x32) | NTF_MACUSER_LOGON | NAS → Portal | Session-ID/MAC、BAS-IP、User-Name、NAS-ID、NAS-Port-ID、Session-Start-Time、HTTP-User-Agent |
| 52 (0x34) | NTF_MACUSER_LOGOUT | NAS → Portal | Session-ID/MAC、BAS-IP、User-Name、NAS-ID、Session-Stop-Time、Session-Time、输入/输出 Octets、Packets、Gigawords |

**Type 14 心跳报文（Portal → NAS）**

用户提供的 Type 14 报文方向标签为 aaa-nas → NAS，包含 UserIP、SerialNo、ReqID 和 Text-Info 0x05。其抓包解码名称为 NTF_USER_HEARTBEA；新华三公开资料将 Type 14 命名为 NTF_HEARTBEAT（Portal 服务器周期性发往接入设备）。代码提供显式单向发送方法，不启动未确认的周期任务。新华三官方资料还定义 NTF_USER_HEARTBEAT / ACK_NTF_USER_HEARTBEAT 两个用户同步消息名称；第三方 Wireshark dissector 将其映射为 Type 15/16。本次抓包没有这两个报文，暂不实现。

Type 50 TLV 编号：Session-ID/MAC 0x0b、BAS-IP 0x0a、User-Name 0x01、NAS-ID 0x30、NAS-Port-ID 0x50、Session-Start-Time 0x31、HTTP-User-Agent 0x34。

Type 52 TLV 编号：Session-ID/MAC 0x0b、BAS-IP 0x0a、User-Name 0x01、NAS-ID 0x30、Session-Stop-Time 0x32、Session-Time 0x33、Acct-INPUT-Octets 0x35、Acct-OUTPUT-Octets 0x36、Acct-INPUT-Packets 0x37、Acct-OUTPUT-Packets 0x38、Acct-INPUT-GigaWords 0x39、Acct-OUTPUT-GigaWords 0x3a。样例中的这些计数值均为 4 字节网络序。Session-Start-Time / Session-Stop-Time 的 epoch 规则、Session-Time 的单位与基准尚未由抓包充分确认，解析层保留原始 uint32，不擅自转换为时长或日期。

**通知应答与账务边界**

- Type 8 NTF_LOGOUT 的响应名称 ACK_NTF_LOGOUT 已由华为/H3C 官方流程资料确认；第三方 Wireshark dissector 将其编号映射为 0x0d。代码发送 16 字节最小 ACK，回显 Version/AuthType/SerialNo/ReqID/UserIP/UserPort，ErrCode=0、AttrNum=0；**该 ACK 的目标设备逐字节响应抓包仍待补充**，不能把最小模板视为所有厂商的最终字段布局。
- Type 14 是 Portal→NAS 心跳，不是 Type 8 的 ACK；本次样例只实现显式单向发送，不启动周期定时器。Type 50/52 是 NAS→Portal 通知，当前没有对应 ACK 抓包，不发送猜测 ACK；只作为事件分发，不自动创建或关闭 RADIUS Accounting Session。
- 华为官方流程还描述了另一种特殊时序：Portal 发 REQ_LOGOUT、NAS 回 ACK_LOGOUT，随后 NAS 向 RADIUS 发 Accounting-Stop；RADIUS 回 Accounting-Response 后，Portal 再发 AFF_ACK_LOGOUT。AFF_ACK_LOGOUT 的本项目 Type 编号、字段与 Accounting-Stop 关联机制尚未由本轮抓包确认，暂不实现。
- Type 52 的流量计数可组合为 Gigawords * 2^32 + Octets，但只作为 Portal 通知提供的计数；不能替代 RADIUS Accounting-Stop、不能合成 Stop，也不能直接作为权威计费事实。
- 本轮提供的 Type 50/52 属于本小节普通 Portal V2 抓包；不得与 5.3 节 PROJECT-JAVA 私有 MAC-Trigger 中同编号消息混为一谈。编号相同不表示协议族、方向、字段或 ACK 语义相同。
- Type 9/10 REQ_INFO / ACK_INFO 当前仅保留代码兼容常量，本次没有对应抓包；Type 0x81/0x82 STATUS_NOTIFY / ACK_STATUS_NOTIFY 也没有本次抓包证据，不能列为已确认消息或发送应答。

### 5.1.2 Self-Service 指定在线终端下线

Self-Service Portal 只允许已登录订户对自己名下的在线 Accounting 会话发起下线。此流程复用本节已实现的 Portal V2 `REQ_LOGOUT`，不新增协议消息，也不改用 RADIUS Disconnect。

1. 浏览器只提交 `radius_online.id`；后端以当前 Self-Service 会话中的规范用户名与该 ID 查询在线记录，不接受浏览器提交 NAS 地址、终端 IP 或 `Acct-Session-Id`。
2. 后端要求在线记录具有 `Acct-Session-Id`、IPv4 `Framed-IP-Address`，并从该记录的 NAS 地址匹配一个 `status=enabled` 的 `portal_nas`。未登记、未启用或地址不兼容 Portal V2 的 NAS 必须拒绝。
3. Portal V2 `REQ_LOGOUT` 的目标标识是 NAS + terminal IPv4，报文不携带 RADIUS `Acct-Session-Id`。因此后端必须检查同一 NAS / terminal IP 只对应一条当前在线会话；存在多条候选时拒绝操作，避免误断其他终端会话。
4. 收到 `ACK_LOGOUT` 只表示 NAS 确认 Portal Logout 请求，接口返回 `logout_pending`；超时返回 `unknown`。两者都不能删除或伪造 `radius_online` / `radius_accounting` 数据。
5. 最终离线事实仍由 NAS 发来的 Accounting Stop 或在线记录消失确认。Portal ACK 不能替代 Accounting Stop，也不能直接视为计费会话已结束。

此功能属于 Self-Service 后端受当前订户会话授权的网络控制动作；它不改变 Self-Service Web Logout 只撤销 Web Token 的语义。

### 5.2 NAS Portal Client 协议（UDP 2000，PROJECT-JAVA 参考语义）

> 本节是**参考范式摘要，不是 ToughRADIUS 实现说明**。本项目未实现该协议族（见 2. 表）。
> 状态：`UNVERIFIED / 边界外`。启用前必须补齐 Profile 与抓包证据。

- 定位：Portal Client 是 NAS/AC/BRAS 与 Portal 认证服务之间的厂商协议。本项目第一阶段 Portal Web 是独立浏览器自助应用，不实现 Portal Client，也不在本协议链路中。链路：NAS Portal Client(UDP 2000) ↔ Portal 协议服务 → NAS → RADIUS(1812)。
- 报文模型：Portal 报文使用协议定义的固定头与可变 TLV 属性；普通 Portal V2 Challenge/Auth 的标准固定头为 16 字节（Ver/Type/Pap-Chap/Rsv/SerialNo/ReqID/UserIP/UserPort/ErrCode/AttrNum）；MAC-Trigger Type 48/49/52 用户抓包同样确认使用 16 字节固定头。**Portal 报文没有独立 MD5 Authenticator 字段，不存在整包 MD5 + Secret 的请求/响应签名校验；不得按 RADIUS 头部 Authenticator 或 MA 的方式处理。** CHAP 的 MD5 仅用于 CHAP 响应数据本身，不是 Portal 报文签名。具体字段布局仍按各消息抓包/Profile 确认。
- 常见 Type：1/2 REQ/ACK_CHALLENGE、3/4 REQ/ACK_AUTH、5/6 REQ/ACK_LOGOUT、7 AFF_ACK_AUTH、
  8 NTF_LOGOUT（NAS → Server）、9/10 REQ/ACK_INFO、11/12 确认类、13–20 心跳/挑战/通知类、
  33/34 NTF_AUTH、35/36 查询状态类。方向表只用于识别已知语义；消息是否启用、属性与应答关系由锁定
  Message Profile 决定。**未知 Type 不得自动应答**。
**Portal 不存在独立 MD5 Authenticator**：不得计算或验证 `MD5(header || attributes || secret)` 形式的 Portal 整包验证字，也不得在 Portal 报文中插入 16 字节 Authenticator。CHAP 模式中用于密码证明的 MD5 响应值属于 CHAP 认证机制，不是包级完整性校验。Portal NAS 来源校验应使用登记设备、可信 UDP 源地址/端口和网络访问控制等机制。
- 主动认证流程：创建短时一次性 Ticket（绑定 tenant / NAS / 终端 IP/MAC / Portal Session / 过期时间）
  → 从可信 NAS Inventory 解析地址、端口、Vendor Profile、Message Profile、Secret 引用与版本
  → 选 Type、分配 SerialNo/RequestID、编码属性
  → 持久化请求关联后发 UDP → 以来源 endpoint / NAS / Version / SerialNo / RequestID / Type / Profile 校验响应
  → 校验属性与 ACK/NAK/ErrCode 后解释结果 → **只有明确成功响应才记为 NAS 认证成功**。
- Logout 流程：创建稳定 operation UUID 并持久化下线意图与固定 Profile/Secret 版本引用 → 发 REQ_LOGOUT
  → 等待精确关联的 ACK/NAK → **ACK 才是 NAS 已确认下线的证据**；
  超时 / 进程崩溃 / 结果未知进入 `UNKNOWN` 或 `RECOVERY_REQUIRED`，禁止盲目重发可能造成重复副作用的
  UDP 命令，也不能伪造 NAS ACK。人工核验是追加证据与受控 reconciliation，不改写原始 NAS outcome。
- 会话事实：Portal Session、RADIUS Grant、RADIUS Accounting Session **分别建模**，通过明确 Link 关联。

### 5.3 Portal MAC-Trigger 协议（UDP 50100，PROJECT-JAVA 参考语义）

> 本节同为**参考范式摘要，不是 ToughRADIUS 实现说明**。本项目未实现 MAC-Trigger
> （架构基线 10.3 明列为未实现）。状态：`UNVERIFIED / 边界外`。
>
> **不要与 5.1 节的 Portal V2 Type 48 `REQ_MACBINDING_INFO` / Type 49 `ACK_MACBINDING_INFO` 混淆**：
> 两者 Type 编号都出现 48/49，但本协议是 16 字节固定头 + TLV 的私有协议；普通 Portal V2 Challenge/Auth 按《中国移动WLAN业务PORTAL协议规范 V2.0.0》使用 16 字节固定头；两类 Portal 报文均不包含独立 MD5 Authenticator 字段。编号相同不构成任何兼容性证据。

- 定位：NAS 发往 MAC 绑定/认证服务的私有 UDP 协议，**不是 RADIUS Access，也不是 Portal Client UDP 2000**。
  NAS 维护 MAC-trigger 条目，流量达到免认证阈值后查询 MAC 与 Portal 账号绑定，命中时由 NAS 发起传统 Portal 认证。
- 端到端链路：终端接入 → NAS 记录 MAC/端口/上下文 → NAS 按阈值向 UDP 50100 查询 →
  服务端按可信源地址与 Profile 验证 NAS 来源及属性 → 查询本租户 MAC Binding 并规范化 MAC →
  命中后通过 **Portal Client UDP 2000** 向同一 NAS 发起传统 Portal Authenticate →
  NAS 向 RADIUS 1812 发起**独立认证** → MAC-Trigger 服务返回 Type 49；Type 52 通知用于下线关联。
- Type 48/49（MAC 绑定查询）：48 为 NAS → Server 查询，49 为 Server → NAS 结果响应。
  Type 48 处理顺序要点：按 UDP source IP + 监听 endpoint 解析唯一可信 NAS（**不能仅凭报文内 NAS-ID/BAS-IP**）
  → 加载固定版本 Vendor/Message/Attribute/ErrorCode Profile；若厂商另有非 Portal 报文用途的凭据配置，单独管理，不用于 Portal 包级 MD5 校验
  → 解码校验版本、方向、Type、长度与属性约束；本协议不校验独立 MD5 Authenticator
  → 计算原始请求 fingerprint 查 Request Journal，已完成请求**直接重放原始 Type 49 报文字节**，不再次执行 Portal 登录副作用
  → Profile 映射 Session-ID / BAS-IP / NAS-ID / MAC / IP，MAC 在边界规范化为小写冒号格式并保留原始值用于审计，
  畸形或歧义 MAC 拒绝 → Portal 登录前固化身份快照 → 命中且用户可用才通过 UDP 2000 执行登录
  → **NAS 登录成功必须由 Portal Client 明确成功响应证明**，成功后建立 Portal Session 与 PENDING Link
  → UDP 超时 / 崩溃 / 结果无法确认记 `RECOVERY_REQUIRED`，不能自动重发登录
  → 构造 Type 49（关联原 Version/AuthType/SerialNo/RequestID/用户 IP/端口；不生成 Portal MD5 Authenticator）
  → **Type 49 响应先持久化再发送**，相同请求重传精确重放原始响应字节。
  **Type 48 不代表用户已认证，Type 49 不是 Access-Accept。**
- Type 52/53（MAC 用户下线）：52 为 NAS → Server 通知，53 为 Server → NAS 响应。
  处理要点：验证可信 NAS / 固定 Profile / Type 与方向 / 属性；不执行独立 MD5 Authenticator 校验
  → 从 Profile 读 MAC 与 NAS 签发的 Portal Session-ID（**不能仅按用户名或 IP 猜 Session**）
  → 按 tenant + NAS + canonical MAC + Portal Session-ID 精确关联 Portal Session/Link
  → 同一事务关闭精确 Session/Link 并追加唯一离线通知事件
  → 同一请求 fingerprint 幂等，持久化结果与 Type 53 响应后再发送
  → 若同一 MAC/Session-ID 有历史 CLOSED Session 且协议无 generation/事件时间可区分迟到通知，
  标记 `REVIEW`，**不关闭当前 Session**
  → **Type 52 不生成 RADIUS Accounting-Stop，不关闭 RADIUS Accounting Session，不生成 Usage**；
  RADIUS Session 只由真实 Accounting 与 Grant 控制。
- 其他消息：PROJECT-JAVA 私有 MAC-Trigger 的 Type 50/51（MAC 用户上线通知及 ACK）、Type 52/53（MAC 用户下线通知及 ACK）与本项目普通 Portal V2 本次抓包的 Type 50/52 **不是同一协议 Profile**。当前 Portal V2 Type 50/52 的方向均为 NAS → Portal，分别是 NTF_MACUSER_LOGON / NTF_MACUSER_LOGOUT；其 ACK 尚无抓包证据。**不能因编号相同就套用私有 MAC-Trigger 的 ACK、属性或业务处理**。H3C 不同文档版本可能使用 REQ_MACBIND / ACK_MACBIND / NTF_MTUSER_LOGON / NTF_MTUSER_LOGOUT 等名称，CMCC/iMC 服务器类型也影响 Profile；名称相似不等于 Type、字段或摘要算法相同。

### 5.4 启用新 Profile 的证据门槛

启用任一厂商 Portal / MAC-Trigger Profile 前，必须同时具备：厂商正式资料或可信抓包、
设备型号与软件版本、字段定义（字节序 / 字符集 / 长度）、请求响应样本、字段边界与属性编码、
可信 NAS 来源约束、错误码映射、重试与幂等语义。

**证据不完整则保持 disabled / unverified**，不得通过"枚举里有这个 Type""两边都叫 Portal"
或"端口一样"推断兼容。新增支持时按架构基线第 1.3 节走开发前对照与开发后基线更新。

---

## 6. 协议与业务事实边界

| 事实 / 协议 | 权威产生方 | 不可替代的事实 |
|---|---|---|
| Portal Web Session | Portal Web 应用 | 浏览器自助服务登录状态（独立于 Portal V2 / RADIUS 会话） |
| Portal Client ACK_AUTH | NAS | NAS 接受 / 拒绝 Portal 登录 |
| MAC-Trigger Type 49 | MAC-Trigger 服务 | MAC 查询请求响应 |
| RADIUS Access-Accept | RADIUS 服务 | AAA 授权并签发 Grant |
| Accounting Start / Interim / Stop | NAS | NAS 报告的计费会话事实 |
| CoA / Disconnect ACK / NAK | NAS | NAS 对动态授权 / 下线命令的结果 |
| Portal Session | Portal 域 | Portal 层会话 |
| RADIUS Session | Session / Accounting 域 | 与 Grant 关联的 RADIUS 接入会话 |
| Usage Fact | Accounting / Usage 域 | 可验证的用量事实 |

**禁止：**

- 用 Portal 登录成功替代 RADIUS Access-Accept；
- 用 MAC-Trigger Type 49 替代 Portal ACK_AUTH；
- 用 Portal Logout ACK 替代 RADIUS Accounting-Stop；
- 用 MAC-Trigger Type 52 替代 Accounting-Stop；
- 用 Disconnect-ACK 推断 Portal Web Session、ISP Dial Session 或所有网络链路均已关闭；
- **用对账生成的 synthetic Stop 替代 NAS 真实 Accounting-Stop**（D1 已修正为 `STOP_MISSING` 离线候选标记，仍禁止）；
- 混用上游 RADIUS、NAS RADIUS、Portal Client、MAC-Trigger 与 Web JWT Secret。

### 6.1 商业化运维事件与签名（PROJECT-GO，2026-12-02）

- **出站 Webhook**：投递 `POST` JSON，头 `X-ToughRADIUS-Event`、`X-ToughRADIUS-Delivery`，
  `X-ToughRADIUS-Signature = sha256 + HMAC-SHA256(subscription_secret, raw_body)`；接收方须按
  原始 body 验签后处理，禁止以重序列化结果验签。`EventID` 在订阅维度去重，失败按 10s/20s/40s/80s
  指数退避重试，5 次后进入 `dead` 终局；重试时重新读取订阅 secret，使轮换立即生效。
  首个事件源为支付结算成功 `billing.payment.settled`；投递失败**不得回滚**已结算支付。
- **License**：离线 HMAC-SHA256 签名，规范化 payload（customer/features/max_nodes/issued_at/expires_at）
  由 `cmd/genlicense` 签发；验签、过期、撤销与节点数检查每次实时执行，不缓存"有效"结论。
  `TOUGHRADIUS_LICENSE_REQUIRED=true` 时启动 fail-closed；未启用时 License 仅供查询与告警，不阻断。
- **配置发布/回滚**：draft 快照先经 schema 校验，发布在单个事务内写全量 `sys_config` 并 ReloadAll；
  回滚以新版本号追加而非改写历史。禁止绕过发布流程直接改库后声称"已审批"。
- **运维探针**：`/live` 仅进程存活；`/health` 执行数据库 Ping；`/ready` 就绪；`/metrics` 输出内存
  计数器/仪表的 Prometheus 文本。这些端点不暴露业务数据，均免 JWT。

---

## 7. FreeRADIUS 3.2.x 流程对照（Go 侧映射）

| FreeRADIUS 概念 / 阶段 | 作用 | ToughRADIUS 对应边界 |
|---|---|---|
| listen | 接收 RADIUS 并选虚拟服务器 | `internal/radiusd/server.go` + `net_nas` 源 IP / Secret 解析 |
| recv Access-Request | 初始校验、属性解析 | `radius_auth.go` + `message_authenticator.go` + fork 解析器 |
| authorize | 识别用户 / Realm、加载属性、策略前置 | `request_metadata` / `nas_lookup` / `vendor_parsing` / `load_user` + `proxy_dispatch`（realm） |
| authenticate | PAP / CHAP / MS-CHAP / EAP | `plugin_auth` + `eap_dispatch`（`internal/radiusd/plugins/eap/`） |
| post-auth | 最终策略与响应属性 | 响应增强器（`vendorparsers`）+ Class / Session-Timeout / Filter-Id / 限速 VLAN |
| pre-proxy / post-proxy | 上游请求与响应处理 | `internal/radiusd/proxy/client.go`（`ForwardAuth` / `ForwardAcct` / `Replicate`）、独立 Secret 与响应验证 |
| preacct / accounting | Accounting 预处理与计费事件 | `radius_acct.go` + `acct_plugin_runner.go` + `plugins/accounting/handlers/` + `radius_acct_record` |
| CoA / Disconnect virtual server | Dynamic Authorization | `dynauth_server.go`（3799 双来源 ingress）+ `coa_service.go` / `coa_task_manager.go` |

FreeRADIUS 使用模块化阶段与 request/reply/control 属性列表组织处理。项目借鉴阶段职责与协议行为，
但**不复制** unlang、模块执行器或 C 内存模型。
**Portal UDP 2000、MAC-Trigger UDP 50100、华为/CMCC Portal V2 都不映射为 FreeRADIUS 虚拟服务器阶段**。

> 参照版本锁定 FreeRADIUS 3.2.x（以 3.2.9 文档与 v3.2.x stable 分支为主）。
> **不得用 4.0.x 新行为未经核验地反推 3.2.x。**

---

## 8. 已知偏差与待对齐清单（开发前必读）

本表把"规范应然 / 冻结约束"与"代码实然"的差距显式登记，供后续开发排期。
**D1 / D2 / D3 / D4 / D5 / D6 / D9 已于 2026-11-30 收敛并接线，仍待设备 / 账单 / 部署侧联调；
D7 / D8 状态不变。** 状态与验收口径以架构基线第 18/19 节为准。

| 编号 | 偏差 | 规范 / 冻结依据 | 代码现状（PROJECT-GO） | 建议处理 | 基线章节 |
|---|---|---|---|---|---|
| D1 | 对账会**合成 Stop** | Java 参考手册 3.5、本文 4.5：缺失 Stop 只标 STOP_MISSING / 离线候选，真实 Stop 才关闭 Session | **已修正（2026-11-30）**：`markStopMissing` 写 `radius_session_reconcile_marker(status=STOP_MISSING)` + `StatusType=0` 原始审计标记；不改写 `radius_accounting`、不删在线行、不创建 Stop CDR | 运营侧确认离线候选处置流程；真实 Stop 到达后清理 marker 的策略待定 | 6.2 / 6.3 |
| D2 | 出站未收紧为 PAP | 澄清 2：本项目 → 上游 / 代拨 / 运营商 AAA 统一 PAP，不用 CHAP / MSCHAPv2 | **已接线，待设备联调（2026-11-30）**：`proxy/pap.go` 在出站前解析凭据，剥离 CHAP-Password(3) / CHAP-Challenge(60) / State(24) / EAP-Message(79) 与 Microsoft VSA，仅重建 PAP `User-Password`；EAP 或无映射 CHAP fail-closed | 真实运营商 AAA 抓包验证；确认无挑战式属性残留 | 2.1 / 5.2 / 7.2 / 11.2 |
| D3 | 会话增量计费未接线 | 澄清 3：Accounting 按会话增量计费**必需** | **已接线，待账单联调（2026-11-30）**：`acct_charge.go` 在正常 Accounting 路径 Interim / Stop 调用 `ChargeSession`；累计值持久化、幂等键复用、失败不置 consumed 由死信重放；单测覆盖 100s→200s 增量、重放不重复扣费与 Stop 补齐 | 账单侧金额核对与并发压测 | 6.3 / 8.1 |
| D4 | 上游下线模式选择未实现 | 澄清 4：上游用 CoA → 发 DM；上游仅 RADIUS → 发 Accounting-Stop(2) | **已接线，待设备联调（2026-11-30）**：`radius_upstream.disconnect_mode` + 管理 API / 前端字段；`proxy/upstream_disconnect.go` 构造 RFC 2866 keyed Authenticator 的 Accounting-Stop；`adminapi/proxy_relay.go` 与 PANABIT 按模式分发，30 秒进程内去重 | 跨重启持久化重投纳入 `radius_coa_task`；运营商 AAA 实测 NAK / 超时语义 | 9.3 / 11.2 |
| D5 | MA 默认非 fail-closed | 本文 3.5：不支持 / 未确认组合 fail closed | **已收敛（2026-11-30）**：默认 `enforce`、未知值 fail-closed；EAP 强制 MA；代理上游响应 MA 缺失 / 验签失败即拒绝回 NAS | 存量不发 MA 的 NAS 需显式改 `warn` 或升级；设备侧验证 | 4.2 |
| D6 | 重复请求与可靠投递语义待验证 | 本文 4.1 / 4.4 / 4.5：精确响应缓存、外部副作用一次性、Inbox、Proxy-State、Outbox 与逐目的地重试 | **已接线（2026-11-30，代码基准 `8f88b9d`）**：`auth_response_cache.go` 统一包装所有认证响应；`radius_auth_dedup` 原子占位 + 精确响应材料，重发不重跑管线/代理/replicate；Proxy-State 按请求顺序回送并重算 MA。计费 raw record + dead letter 保留 ACK 后崩溃恢复路径；代理 replicate / PANABIT 仍为 best-effort，不宣称逐目的地 durable outbox | 多实例共享会话状态、代理逐目的地 Outbox 与跨重启上游 Stop 重投仍待实现/联调；不得序列化本机 UDP/TLS 资源 | 5.1 / 6.1 / 7.2 |
| D7 | Portal 线上格式与源码实现不一致 | 中国移动 WLAN Portal V2.0.0 §6.2 定义 16 字节固定头 + TLV，无独立 MD5 Authenticator；用户 Type 48/49/52 抓包也为 16 字节头 | `internal/portal/protocol.go` 与 `server.go` 已统一 16 字节固定头、TLV 偏移 16、无 Portal 包级 MD5；旧 20/32 字节布局已删除 | **源码修正完成**；未运行测试/构建，真实设备互通、Type 49 成功响应属性与通知 ACK 语义待抓包验收 | 10.2 / 10.3 |
| D8 | MAC-Trigger / NAS Portal Client 未实现 | 本文 5.2 / 5.3、架构基线 10.3 | 仓库无对应实现；`internal/portal` 仅为华为/CMCC Portal V2 Server | 保持 `UNVERIFIED / 边界外`；如立项，另建独立协议包并按 5.4 证据门槛启用 | 10.3 / 11.1 |
| D9 | Secret 生命周期与分类未完备 | 本文 3.5 / 6：按用途分类的 Secret 独立、KMS/HSM、密文完整性、轮换审计 | **已接线（2026-12-04，M18 外部凭据与恢复审查）**：NAS RADIUS、上游 RADIUS、LDAP Search Bind、订户、PPPoE 映射、Portal 历史、OpenAPI AppSecret、Webhook HMAC 均纳入独立 Secret 类型；启动监听前迁移旧明文并校验所有 SecretVault 密文、KeyVersion 与 active 版本唯一性。运行时 resolver 无条件拒绝明文；NAS / 上游 / Realm / LDAP / Webhook / OpenAPI 运行路径按操作解析；更新凭据复用原引用轮换并自动退役旧 active。配置发布/回滚验证 LDAP 引用；批量用户导入使用 credential.Manager；系统备份 9.1 导出加密 Secret 记录与类型化引用，恢复前验证密钥环与密文，且仅 super operator 可执行。RADIUS PAP、CHAP、MS-CHAPv2 与 Portal CHAP 各自遵循独立协议算法，SM4 / SM3 不进入线上认证计算。 | 外部 KMS/HSM、主密钥备份/吊销流程和真实部署验证未完成；MAC-Trigger 协议族仍在边界外 | 4.3 |

---

## 9. 开发审查清单（Go 侧）

新增协议字段、消息或设备支持时，必须同时更新：

1. 本文对应章节与来源 / 证据等级链接；
2. 协议模型、编解码器与 Validator（含边界校验、脱敏与常量时间比较）；
3. Vendor Profile / Message Profile / Attribute Profile / ErrorCode Profile 的**版本化配置**（若启用）；
4. 安全校验、重复请求检测、响应签名与失败 / UNKNOWN 结果处理；
5. 应用流程、Journal / 幂等键、恢复流程与审计字段；
6. `internal/domain/tables.go` 迁移清单、迁移脚本与全量安装 SQL（若持久化结构变化）；
7. **`docs/ARCHITECTURE-BASELINE.md`**：按第 1.3 节强制规则——开发前对照第 2/18/19 节，
   开发后更新基准提交、相关功能域状态、模块职责表 / 数据模型表，并在第 20 节追加变更记录；
   **禁止创建并存版本，禁止夸大，未验证能力标"待验证"**；
8. 本文第 8 节偏差表：若某条偏差被修复，更新状态并在架构基线变更记录中同步说明。

启用新 Profile 前必须有厂商资料或可信抓包、设备型号与软件版本、字段定义 / 字节序 / 字符集 / 长度、
请求响应样本、字段布局、属性编码、可信 NAS 来源约束与错误码映射、重试与幂等语义。
证据不完整则保持 `disabled / unverified`。

**本手册不代表代码已通过互通测试。** 用户未授权前，不运行编译、测试、应用启动、数据库迁移、
UDP 联调、压测或真实 NAS 验收。本轮严格遵守：仅新增文档，代码零改动。

---

## 10. 权威资料与源码索引

### 10.1 IETF / IANA（NORMATIVE）

- [RFC 2865 RADIUS](https://www.rfc-editor.org/rfc/rfc2865) · [RFC 2866 Accounting](https://www.rfc-editor.org/rfc/rfc2866)
- [RFC 2869 Extensions（MA、Gigawords、Event-Timestamp）](https://www.rfc-editor.org/rfc/rfc2869)
- [RFC 3579 RADIUS Support for EAP](https://www.rfc-editor.org/rfc/rfc3579) · [RFC 3748 EAP](https://www.rfc-editor.org/rfc/rfc3748)
- [RFC 5080 Common RADIUS Implementation Issues](https://www.rfc-editor.org/rfc/rfc5080)
- [RFC 5176 Dynamic Authorization (CoA/Disconnect)](https://www.rfc-editor.org/rfc/rfc5176)
- [RFC 6929 RADIUS Extensions](https://www.rfc-editor.org/rfc/rfc6929) · [RFC 5216 EAP-TLS](https://www.rfc-editor.org/rfc/rfc5216) · [RFC 5281 EAP-TTLS](https://www.rfc-editor.org/rfc/rfc5281)
- [IANA RADIUS Types](https://www.iana.org/assignments/radius-types/radius-types.xhtml) · [IANA Private Enterprise Numbers](https://www.iana.org/assignments/enterprise-numbers/enterprise-numbers)
- 本地归档：`docs/rfcs/`（50 个 RFC 原文）；精选索引：`docs-site/src/zh/rfc-index.md`、`docs-site/src/en/rfc-index.md`。

### 10.2 FreeRADIUS 官方资料（锁定 3.2.x）

- [FreeRADIUS Documentation Portal](https://www.freeradius.org/documentation/)
- [3.2.9 RADIUS Protocol](https://www.freeradius.org/documentation/freeradius-server/3.2.9/concepts/protocol/authproto.html)
- [3.2.9 Request Processing](https://www.freeradius.org/documentation/freeradius-server/3.2.9/concepts/session/processing.html)
- [3.2.6 AAA request handling](https://www.freeradius.org/documentation/freeradius-server/3.2.6/concepts/aaa.html)
- [v3.2.x stable source](https://github.com/FreeRADIUS/freeradius-server/tree/v3.2.x)

### 10.3 厂商 Portal / MAC-Trigger 资料（VENDOR）

- [H3C Portal 命令参考：MAC-Trigger Server 信息](https://www.h3c.com/cn/d_202111/1486910_30005_0.htm)
- [H3C Portal 配置：MAC 绑定服务器及默认 UDP 端口](https://www.h3c.com/en/d_202304/1822598_294551_0.htm)
- [H3C MAC 快速 Portal 认证流程说明](https://www.h3c.com/en/d_202202/1553314_294551_0.htm)
- [H3C Portal 命令参考：MAC binding 消息名称](https://www.h3c.com/en/d_202208/1657749_294551_0.htm)

这些资料证明 H3C MAC binding / MAC-trigger 的**产品功能与部分消息语义**；
不自动证明 CMCC Profile、其他厂商或本项目所有设备字段完全一致。具体部署仍需对应型号 / 版本资料与抓包确认。

### 10.4 本项目源码入口（PROJECT-GO）

| 领域 | 入口 |
|---|---|
| RADIUS 认证 / 管线 | `internal/radiusd/radius_auth.go`、`auth_stages.go`、`message_authenticator.go` |
| RADIUS 计费 / 话单 | `internal/radiusd/radius_acct.go`、`acct_plugin_runner.go`、`plugins/accounting/` |
| 代理 / 抄送 / 漫游 / 代拨适配 | `internal/radiusd/auth_proxy_stage.go`、`proxy/`、`acct_proxy.go`、`dynauth_server.go` |
| Portal V2 协议侧 | `internal/portal/`（`protocol.go` / `server.go` / `service.go` / `ticket.go`） |
| CoA / Disconnect | `internal/radiusd/coa_service.go`、`coa_task_manager.go`、`internal/adminapi/proxy_relay.go` |
| 计费 / 对账 / 账本 | `internal/billing/`（`engine.go` / `reconciliation.go` / `ledger.go` / `orders.go`） |
| 数据模型与迁移 | `internal/domain/tables.go`、`internal/domain/*.go` |
| 配置与端口 | `config/config.go`、`.env.example` |
| 单一对接契约 | `docs/portal-v2-integration.md`、`docs/dial-gateway-integration.md` |
| 状态与验收 | `docs/ARCHITECTURE-BASELINE.md` |

> 源码是当前实现事实，本文是开发协议摘要。二者冲突时先确认 RFC / 厂商资料，再修正代码与文档，
> **不得通过改文档掩盖实现偏差**。

### 10.5 参考范式的关系

用户提供的 Java 版《Radius-Vue-Plus 协议规范与业务流程手册》是 **PROJECT-JAVA** 参考范式。
本文保留其证据等级体系、业务事实边界表与 FreeRADIUS 阶段对照的可移植部分，但：

- 不复制 Netty Listener、Request Journal、Grant Gate、Profile 版本化配置、MySQL/PostgreSQL schema 等 Java 实现；
- 不把 Java 手册里的"项目约束"写成 ToughRADIUS 现状；
- 所有 ToughRADIUS 结论必须能落到本仓库源码或架构基线状态矩阵。

---

> **维护规则**：本文是唯一有效的协议规范手册。规范演进直接修订本文，并在
> `docs/ARCHITECTURE-BASELINE.md` 第 20 节变更记录中登记；不新建并存版本。
