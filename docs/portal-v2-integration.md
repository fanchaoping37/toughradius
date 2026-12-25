# Portal V2 NAS 协议服务对接指南

> 适用于商业化 AAA 认证计费系统 `develop` 分支。本文描述的是可部署、可配置的交付面；
> 真实设备抓包互通仍由客户按 [`CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md`](./CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md) 验收。

## 1. 协议服务边界

本文只描述独立 Portal V2 UDP 协议服务与 NAS 的报文交互，不定义浏览器登录页、用户 Web 会话或用户自助服务。

- **NAS**：接收本系统 Portal V2 UDP 报文；根据 Portal V2 交互结果执行设备侧流程；NAS 自行向 ToughRADIUS RADIUS Server 发起 RADIUS Access-Request，并依据 RADIUS 结果决定网络放行。
- **本系统 Portal V2 服务**：监听 UDP 50100，按协议与已登记 NAS 交互，处理 Challenge/Auth/Logout、通知与 Type 48/49 MAC 绑定查询。
- **RADIUS 服务**：独立监听 RADIUS 认证/计费端口，处理 NAS 发来的 Access / Accounting。Portal V2 服务不代发 RADIUS。
- **上网认证 Portal（Auth Portal）**：通过 HTTP/HTTPS 承接浏览器账号密码采集、状态展示与下线操作；其后端调用本协议服务与 NAS 交互。NAS 再独立向 ToughRADIUS RADIUS Server 发起 Access-Request；Auth Portal 不直接发送 RADIUS 报文。
- **用户自助服务 Portal（Self-Service Portal）**：独立浏览器应用，通过 ToughRADIUS 用户系统独立认证 API 验证账号密码，不直接访问凭据存储；用户主动下线自己名下的在线终端时，由后端依据该 Accounting 会话关联的 NAS 调用本协议服务发送 `REQ_LOGOUT`。浏览器不直接访问 UDP，也不允许提交任意 NAS / IP。两套 Portal 的 API、令牌和会话相互隔离；详细契约见 [Portal Web API 契约](./portal-web-api.md)。

协议族辨析：UDP 2000 / 50100 在华为/CMCC Portal V2、NAS Portal Client、Portal MAC-Trigger 三族协议中含义不同；RADIUS Attribute 52（`Acct-Input-Gigawords`）与 MAC-Trigger Type 52（`NTF_MACUSER_LOGOUT`）完全不同。新增设备前先查 [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) 第 2 节端口辨析与第 5.4 节 Profile 证据门槛。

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
- MAC 查询在服务端内部解析 `RadiusUser` 记录，仅用于判断绑定是否唯一有效；不把用户名放入 Type 49 响应，除非后续原始抓包确认存在对应线上属性。Type 49 目前只回显失败响应抓包已确认的 MAC/BAS-IP/NAS-ID 上下文 TLV 与 ErrCode。
- RADIUS 普通账号认证的 `User-Name` 是用户账号；RADIUS MAC 认证则使用小写 MAC 作为 `User-Name`，并携带 `Calling-Station-Id`。MAC 认证检测和绑定比较统一规范化 User-Name 与 Calling-Station-Id，不能将普通账号认证与 MAC 认证混为一类。
- **Type 48 命中后 Portal 不因该查询主动发送 `REQ_CHALLENGE / REQ_AUTH`**。Type 48/49 是独立 MAC 绑定查询交换；NAS 根据 Type 49 结果自行决定是否发起 RADIUS Access-Request。
- `portal_mac_binding` 不是 Type 48 查询的权威数据源；权威绑定字段为 `radius_user.mac_addr`，并要求 `bind_mac > 0`。
- **Portal 报文没有独立 MD5 Authenticator 字段**，不对 Portal Challenge/Auth、Type 48/49 或通知报文执行 RADIUS Authenticator / Message-Authenticator 校验；NAS 来源仍须通过已登记的 UDP 源 IP 与设备配置约束。Type 49 的完整原始响应抓包尚未提供，因此响应按已确认的 16 字节固定头关联字段编码，ErrCode 按 0/1 设置，响应属性布局仍需设备抓包最终确认。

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
- Portal 协议会话与 MAC 绑定查询并发状态在进程内存；多实例部署需 sticky 路由或共享缓存。
- 订户凭据托管与 Portal Web 自助改密不属于本文协议范围；参见 [Portal Web API 契约](./portal-web-api.md)。
- 按项目要求，本轮未执行测试套件、构建、lint 或真实设备联调。
