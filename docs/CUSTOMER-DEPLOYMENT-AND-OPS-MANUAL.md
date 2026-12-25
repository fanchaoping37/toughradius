# ToughRADIUS 商业版客户部署与操作手册

> 适用分支：`develop`（唯一开发分支，商业化 AAA 认证计费系统的最终交付形态）
> 适用代码基准：`develop` 分支当前架构基线（2026-12-03，基准提交 `6d6893d`；部署前请再次核对最新发布版本）
> 文档定位：**面向客户的私有化部署、首次开通、日常操作与运维排障入口**。本文是操作手册，不定义功能完成状态；所有已完成 / 待验收结论以架构基线为准。
> 配套权威文档：架构状态见 [`ARCHITECTURE-BASELINE.md`](./ARCHITECTURE-BASELINE.md)，
> 线上协议与业务事实边界见 [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md)，
> 产品/项目导读见 [`PROJECT-GUIDE.md`](./PROJECT-GUIDE.md)。
>
> **重要说明**：本手册描述的是已落地到代码的能力与操作路径。按项目验收原则，
> 真实 NAS / 运营商 AAA / 支付商户联调、压力测试、生产迁移演练、正式等保测评
> 由客户在下载代码后自行执行；静态构建通过不等于生产就绪。详见第 13 节。

---

## 目录

1. [产品边界与交付范围](#1-产品边界与交付范围)
2. [部署规划](#2-部署规划)
3. [获取、构建与安装](#3-获取构建与安装)
4. [配置基线](#4-配置基线)
5. [首次初始化与启动](#5-首次初始化与启动)
6. [启动验证与首次联调](#6-启动验证与首次联调)
7. [首次业务开通顺序](#7-首次业务开通顺序)
8. [管理后台操作手册](#8-管理后台操作手册)
9. [开放 API（北向）接入](#9-开放-api北向接入)
10. [Webhook 接收端接入](#10-webhook-接收端接入)
11. [备份、恢复、升级与回滚](#11-备份恢复升级与回滚)
12. [安全加固与审计](#12-安全加固与审计)
13. [已知边界与验收状态](#13-已知边界与验收状态)
14. [故障排查](#14-故障排查)
15. [附录](#15-附录)

---

## 1. 产品边界与交付范围

### 1.1 本系统负责什么

- **RADIUS 认证与计费核心**：RFC 2865/2866、UDP 1812/1813；RadSec（RFC 6614）TCP 2083。
- **会话与动态授权**：在线会话、Accounting Start/Interim/Stop、RFC 5176 CoA/Disconnect（NAS 侧 3799），
  持久化 CoA 任务、租约防重、审计导出。
- **账务商业化**：余额账户、订单、双分录账本、退款冲正、账期账单、发票、信用控制与欠费自动停机、
  对账与 CSV 导出。
- **运维商业化**：配置快照/发布/回滚、离线 License、Webhook 出站事件与投递账本、探针与指标、
  Secret 托管与轮换、操作审计、租户与 Schema 迁移状态。
- **管理后台**：React Admin 单页应用，32 个资源页，五组业务菜单 + 仪表盘；中英文切换、明暗主题。
- **北向开放 API**：AppKey + HMAC-SHA256 签名、Nonce 防重放、QPS 限流、幂等键、审计。
- **用户 Portal Web**：本系统通过 `/portal` 托管独立浏览器登录与自助服务，提供个人资料、账户、用量、账单、订单、套餐、充值卡和密码修改。Web 登录直接校验订户托管凭据，不调用 Portal V2 UDP 或 RADIUS 认证管线；Web 退出不影响网络会话。

### 1.2 本系统不负责什么（请勿按"已交付"验收）

| 边界 | 说明 |
|---|---|
| PPPoE 拨号 | 代拨聚合网关是**外部独立系统**。本系统只通过 RADIUS/CoA 与其对接，不实现 PADI/PADO/PADR/PADS、LCP/IPCP 或内核转发。 |
| 接入网引流 | DHCP/DHCPv6 地址推送、Option 160/243、DNS 重定向、Captive 302 由 **NAS** 配置与推送。仓库内相关模块默认关闭，仅为边界外参考实现。**Portal 登录页 URL 在 NAS 上配置，但页面由本系统托管在 `/index` / `/indexv1` / `/indexv2` / `/indexv3` …** |
| Portal V2 协议服务 | 已交付 Portal 50100 单端口收发、Type 48 `REQ_MACBINDING_INFO` / Type 49 `ACK_MACBINDING_INFO` 绑定查询。该 UDP 协议服务与第一阶段 Portal Web 浏览器登录、自助服务相互独立。V3、H3C iMC 私有方言、PROJECT-JAVA 私有 MAC-Trigger Type 48/52 仍按 [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) 第 5.4 节证据门槛保持边界外，不得以"端口相同/Type 编号相同"推断兼容。 |
| Portal MAC 绑定查询设备互通 | Type 48/49 查询链属于独立 Portal V2 UDP 协议服务：读取 `radius_user.mac_addr` 且要求 `bind_mac > 0`，返回绑定用户真实账号、Type 49 ErrCode 0/1；NAS 决定后续 RADIUS 认证；与 Portal Web 浏览器登录、自助服务无调用关系。**Type 48 已按原始抓包解析 20 字节 Version=1 头及 TLV 0x0b/0x0a/0x30；Type 49 完整响应属性仍待原始抓包验收**；默认关闭（`portal.mac_auth_enabled`）。 |
| EAP-SIM / AKA / FAST / TEAP / OTP | 需外部 AuC/OTP 服务，保持边界外；不得视为已交付。新部署建议优先 EAP-TLS。 |
| 多租户数据面强制隔离 | 已完成 `sys_tenant`、`tenant_id` 字段与 `TenantScope` helper，但**全部查询点强制 scope 尚未接入验收**。生产请以单租户部署为主，多租户作为后续验收项。 |
| 生产就绪结论 | 真实设备/商户/运营商互通、压力测试、HA/灾备、安装升级回滚演练、正式等保测评均待客户验收。 |

**业务事实边界（禁止替代）**：Portal 登录成功不能替代 RADIUS Access-Accept；
MAC 查询应答（私有 MAC-Trigger Type 49 / Portal V2 标准 `ACK_MACBINDING_INFO 0x31`，两者同编号但不同协议族）
都不能替代 Portal ACK_AUTH 或 Access-Accept；对账生成的 `STOP_MISSING` 标记不是真实
Accounting-Stop；Disconnect-ACK 不代表 Portal 会话或运营商链路全部关闭。
详见 [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) 第 6 节。

---

## 2. 部署规划

### 2.1 端口清单

| 端口 | 协议 | 用途 | 默认 | 配置/说明 |
|---|---|---|---|---|
| 1816 | TCP | 管理界面 + 管理 REST API + Portal Web 浏览器自助页面 | 开启 | `web.port`；`/` 重定向到 `/admin`；Portal Web 用户入口为 `/portal` |
| 1817 | TCP | 内置 HTTPS 管理监听 | 开启 | `web.tls_enabled` / `web.tls_port`；证书加载失败只记日志，不影响 1816 |
| 1812 | UDP | RADIUS Authentication | 开启 | `radiusd.auth_port` |
| 1813 | UDP | RADIUS Accounting | 开启 | `radiusd.acct_port`；支付回调也经 1816 的 API，与此无关 |
| 2083 | TCP | RadSec（RADIUS over TLS） | 开启 | `radiusd.radsec_port` |
| 3799 | UDP | CoA/Disconnect | 按需 | 出站发往 NAS 的 CoA 端口；入站 DAS 由 `radiusd.dynauth_enabled` 控制 |
| 50100 | UDP | Portal V2 单一协议端口（收发共用，主流商业产品不分离） | 关闭 | `portal.enabled`；既接收 NAS 的 ACK/NTF/标准 REQ_MACBINDING_INFO(48)，也作为 REQ_CHALLENGE/REQ_AUTH/ACK_MACBINDING_INFO(49) 的本地源端口；目标为 NAS UDP 2000 |
| 80 / 67 / 53 / 547 | TCP/UDP | Captive / DHCP / DNS 重定向 / DHCPv6 | 关闭 | 边界外参考实现，生产部署不应启用 |

进程模型：**一个静态二进制并发承载全部已启用服务；任一服务失败则进程退出**。
必须交由 systemd、Docker 或 Kubernetes 托管并配置自动重启与告警。

### 2.2 环境要求

- Linux x86_64 / arm64（Windows 仅建议用于本地开发验证）。
- Go 1.25+（源码构建；Docker 构建阶段使用 Go 1.26）。
- Node.js 20+（前端构建；`npm ci`）。
- SQLite（中小规模、单机）或 PostgreSQL（生产规模与高并发计费推荐）。
- 可选 Redis（支付幂等快路径）、ClickHouse（话单归档）；显式启用后不可达会**启动失败**，不会静默降级。
- 服务器时间必须使用 NTP 同步：License 有效期、开放 API 时间窗（±300 秒）、Nonce 去重都依赖时间。

### 2.3 工作目录

默认 `system.workdir = /var/toughradius`，启动时创建：

```text
/var/toughradius/
├── data/        # SQLite 数据库、指标数据
├── logs/
├── private/     # TLS 材料、admin 引导口令（0700/0600）
├── public/
└── backup/      # 系统配置快照的服务端副本
```

**`private/` 与 `data/` 必须纳入机密备份与访问控制。**

---

## 3. 获取、构建与安装

### 3.1 源码构建（交付 develop 分支）

```bash
git clone -b develop https://github.com/fanchaoping37/toughradius.git
cd toughradius

# 前端：产物写入 web/dist/admin，后端会嵌入该目录
cd web && npm ci && npm run build && cd ..

# 后端：单文件静态二进制
go build -o toughradius main.go

# 查看版本信息
./toughradius -v
```

验证前端产物：`test -f web/dist/admin/index.html && echo OK`。

### 3.2 可选命令行工具

```bash
go build -o ./bin/radtest ./cmd/radtest
go build -o ./bin/reset-password ./cmd/reset-password
go build -o ./bin/certgen ./cmd/certgen
go build -o ./bin/genlicense ./cmd/genlicense
```

工具用途：`radtest` 模拟 RADIUS 认证/计费流；`reset-password` 重置控制台口令；
`certgen` 生成 CA/服务器/客户端证书；`genlicense` 由**厂商侧**签发 License（见 8.6）。

### 3.3 Docker 构建与运行

```bash
docker build -t toughradius:develop .
mkdir -p /srv/toughradius/{data,logs,private,public,backup}

docker run -d --name toughradius --restart unless-stopped \
  -p 1816:1816 -p 1817:1817 \
  -p 1812:1812/udp -p 1813:1813/udp -p 2083:2083 \
  -v /srv/toughradius:/var/toughradius \
  -e TOUGHRADIUS_WEB_SECRET='<长随机字符串>' \
  -e TOUGHRADIUS_SYSTEM_DEBUG=false \
  -e TOUGHRADIUS_LOGGER_MODE=production \
  toughradius:develop
```

若启用 DAS 入站，追加 `-p 3799:3799/udp`；若启用 Portal V2，追加 `-p 50100:50100/udp`。
容器首次启动前同样需要执行 `-initdb`（见 5.1），示例：

```bash
docker run --rm \
  -v /srv/toughradius:/var/toughradius \
  -e TOUGHRADIUS_WEB_SECRET='<长随机字符串>' \
  -e TOUGHRADIUS_SYSTEM_DEBUG=false \
  toughradius:develop -initdb
```

`-initdb` 不需要挂载配置文件；未指定 `-c` 时按第 4.1 节顺序查找，找不到即使用内置默认值。

### 3.4 systemd 托管（二进制部署）

```ini
# /etc/systemd/system/toughradius.service
[Unit]
Description=ToughRADIUS Commercial AAA
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=toughradius
Group=toughradius
WorkingDirectory=/var/toughradius
EnvironmentFile=/etc/toughradius.env
ExecStart=/usr/local/bin/toughradius -c /etc/toughradius.yml
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload
systemctl enable --now toughradius
systemctl status toughradius
journalctl -u toughradius -f
```

> 不要在 `ExecStart` 中使用 `-initdb`：它会**删除并重建所有表**。

---

## 4. 配置基线

### 4.1 配置查找顺序与生效规则

1. `-c <文件>` 指定的 YAML（存在时使用）；
2. 当前目录 `./toughradius.yml`；
3. `/etc/toughradius.yml`；
4. 内置默认值。

之后所有 `TOUGHRADIUS_*` 环境变量覆盖 YAML。可用 `./toughradius -printcfg` 打印合并结果。

### 4.2 最小生产 YAML 模板

```yaml
# /etc/toughradius.yml
system:
  appid: ToughRADIUS
  location: Asia/Shanghai
  workdir: /var/toughradius
  debug: false

web:
  host: 0.0.0.0
  port: 1816
  tls_enabled: true          # 不需要内置 HTTPS 时设为 false
  tls_port: 1817
  secret: "<长随机字符串>"    # 或 secret://WEB_JWT/<ref>

database:
  type: sqlite               # sqlite | postgres
  name: toughradius.db       # SQLite: {workdir}/data/<name>；postgres: 库名
  # type: postgres
  # host: 127.0.0.1
  # port: 5432
  # user: toughradius
  # passwd: "<密码>"
  # max_conn: 100
  debug: false

radiusd:
  enabled: true
  host: 0.0.0.0
  auth_port: 1812
  acct_port: 1813
  radsec_port: 2083
  debug: false               # true 会转储完整报文，生产禁止
  radsec_ca_cert: private/ca.crt
  radsec_cert: private/radsec.tls.crt
  radsec_key: private/radsec.tls.key

logger:
  mode: production
  file_enable: true
  filename: /var/toughradius/toughradius.log
```

### 4.3 必须修改的启动参数

```bash
# 1) 管理 API JWT 签名密钥（每个实例唯一，生产禁止占位值）
export TOUGHRADIUS_WEB_SECRET="$(openssl rand -hex 32)"

# 2) 托管密钥主密钥（base64 的 32 字节；建议保留版本号以便轮换）
export TOUGHRADIUS_SECRET_MASTER_KEYS="1:$(openssl rand -base64 32)"
# 此密钥同时保护 RADIUS 订户 CHAP/MS-CHAP 可恢复凭据；必须持久备份，禁止丢失或随意删除旧版本。

# 3) 首个管理员口令（可选；不设置则生成随机口令写入 private/admin-bootstrap-password）
export TOUGHRADIUS_ADMIN_PASSWORD='<仅首次启动使用，随后请立即修改>'
```

生产模式（`system.debug=false` 或 `logger.mode=production`）在检测到占位或空
JWT 密钥时会**拒绝启动**。

### 4.4 订户密码凭据迁移要求

升级已有数据库前先完成数据库备份，并在启动 ToughRADIUS 前配置持久化的 SecretVault 主密钥。启动迁移会把旧 `radius_user.password` 与 `radius_realm_route.mapped_password` 转为 SM4-GCM 托管密文引用，清空旧订户明文列；如果数据库仍有旧密码但未配置主密钥，程序会拒绝启动，不能临时关闭安全检查继续上线。

- 主密钥必须备份到部署主机以外的安全位置；密钥丢失后无法从 SM4-GCM 密文恢复订户或运营商账号密码。
- 使用版本化密钥环轮换时，必须保留仍被历史密文引用的旧密钥版本；不要只保留最新版本。
- 新建、导入、后台改密和 Portal 自助改密都要求主密钥可用；没有密钥时写入会失败关闭。
- 管理员控制台密码使用 PBKDF2-HMAC-SM3 单向派生；历史 bcrypt 哈希在管理员首次成功登录时升级。订户和运营商账户密码使用 SM4-GCM 可逆托管。
- 当前尚未覆盖 LDAP `SearchBindPassword`；EAP 按项目要求暂缓，不得把本轮描述为 LDAP 等所有配置型密码均已密文化。

### 4.4 商业化功能开关（按需启用）

```bash
# 托管密钥严格模式：启用前必须先把 WEB_JWT 等密钥写入托管库并改用 secret:// 引用
TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=false

# License：验签密钥来自厂商；REQUIRED=true 时缺/过期/篡改/撤销均 fail-closed
TOUGHRADIUS_LICENSE_KEY='<厂商提供的验签密钥>'
TOUGHRADIUS_LICENSE_REQUIRED=false

# 北向开放 API
TOUGHRADIUS_OPENAPI_ENABLED=false
TOUGHRADIUS_OPENAPI_CREDENTIALS='AppKey:AppSecret'
TOUGHRADIUS_OPENAPI_QPS=20
TOUGHRADIUS_OPENAPI_NONCE_TTL=300
TOUGHRADIUS_OPENAPI_IDEMPOTENCY_TTL=86400

# 支付渠道（回调地址：POST /api/v1/billing/payments/notify）
TOUGHRADIUS_PAYMENT_ENABLED=false
TOUGHRADIUS_PAYMENT_DEFAULT_CHANNEL=wechat    # wechat | alipay | card

# 可选共享缓存/归档
TOUGHRADIUS_CACHE_ENABLED=false
TOUGHRADIUS_ANALYTICS_ENABLED=false

# RADIUS 代理 / DAS / Portal（按对接需要启用）
TOUGHRADIUS_RADIUS_PROXY_ENABLED=false
TOUGHRADIUS_RADIUS_DYNAUTH_ENABLED=false
TOUGHRADIUS_PORTAL_ENABLED=false
# 单一 UDP 50100：既收 NAS 报文（含 REQ_MACBINDING_INFO type 48），也作为主动发 REQ_* 的源端口
TOUGHRADIUS_PORTAL_BIND_PORT=50100
TOUGHRADIUS_PORTAL_NAS_PORT=2000
TOUGHRADIUS_PORTAL_WEB_SESSION_HOURS=12
# NAS 推送时以 URL 的 wlanuserip 为终端 IP（nasip 必须在已登记 Portal NAS 白名单内）
TOUGHRADIUS_PORTAL_WEB_TRUST_REDIRECT_USER_IP=true
# 主动访问 + NAT/反代才开启：允许 URL 中的 user_ip 覆盖 TCP 源地址
TOUGHRADIUS_PORTAL_WEB_TRUST_CLIENT_IP_HINT=false
# 多台 NAS 时，/index 主动访问使用的默认页面路径；留空则由页面选择
TOUGHRADIUS_PORTAL_WEB_DEFAULT_PROFILE=
# Portal Type 48 MAC 绑定查询：复用 radius_user.mac_addr，Type 49 ErrCode 0/1，默认关闭
TOUGHRADIUS_PORTAL_MAC_AUTH_ENABLED=false
TOUGHRADIUS_PORTAL_MAC_BINDING_TTL_HOURS=2
```

完整变量清单见仓库根目录 `.env.example`；详细分组说明见附录 A。

### 4.5 托管密钥与明文密钥的切换顺序

`secret://TYPE/ref` 可用于 NAS、上游、Portal、Web JWT 与开放 API 凭证字段。
**不要**直接把 `TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=true` 作为第一次启动配置，否则
Web JWT 密钥无法解析，管理面无法登录。正确顺序：

1. 首次启动（明文 JWT secret，strict=false）；
2. 在 **系统 → Secret 管理** 写入 `WEB_JWT` 类型密钥（ref 例如 `admin-jwt`）；
3. 把 `web.secret` 或 `TOUGHRADIUS_WEB_SECRET` 改为 `secret://WEB_JWT/admin-jwt`；
4. 确认可正常登录后，再设置 `TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=true` 并重启；
5. 依次把 NAS/上游/Portal 明文密钥改为对应 `secret://` 引用。

有效类型（与后端 `secretvault` 一致，页面下拉已按此契约修正）：

| 类型 | 用途 |
|---|---|
| `NAS_RADIUS` | NAS RADIUS 共享密钥；在 NAS 设备的"密钥"字段填 `secret://NAS_RADIUS/<ref>` |
| `RADIUS_UPSTREAM` | 上游 AAA / 代拨网关 / RadSec 密钥 |
| `PORTAL_NAS` | Portal V2 设备密钥 |
| `PORTAL_MAC_TRIGGER` | 预留给独立私有 MAC-Trigger 对接；当前 Portal Type 48/49 查询不使用此类凭据，直接查询 `radius_user.mac_addr` 且要求 `bind_mac > 0` |
| `WEB_JWT` | 管理后台 JWT 签名密钥 |
| `OPEN_API` | 北向 AppKey 的 AppSecret（凭证页创建时自动写入） |
| `RADIUS_USER_PASSWORD` | 本地 RADIUS 订户密码（用户创建、改密和启动迁移时自动写入） |
| `PPPOE_ACCOUNT_PASSWORD` | 运营商 PPPoE / 代拨账号密码（Realm 路由配置时自动写入） |

---

## 5. 首次初始化与启动

### 5.1 初始化数据库（仅第一次）

```bash
export TOUGHRADIUS_WEB_SECRET="$(openssl rand -hex 32)"
./toughradius -initdb -c /etc/toughradius.yml
```

> ⚠️ `-initdb` 会**删除并重建全部数据表**。升级、迁移或日常运维严禁使用。
> 正常启动时 GORM `AutoMigrate` 自动迁移结构，并写入 `sys_schema_migration` 记录。

初始化完成后，启动时若未设置 `TOUGHRADIUS_ADMIN_PASSWORD`，随机口令写入：

```bash
cat /var/toughradius/private/admin-bootstrap-password
chmod 600 /var/toughradius/private/admin-bootstrap-password
```

### 5.2 启动服务

```bash
./toughradius -c /etc/toughradius.yml
# 或 systemctl start toughradius
```

启动过程按固定顺序完成：配置加载 → 数据库迁移/默认租户回填 → Secret 解析 →
License 门禁（可选） → Web/Admin API → RADIUS Auth/Acct → RadSec → DAS →
Portal（可选） → 接入网参考服务（默认关闭） → CoA 遗留任务重投。

**单进程失败即退出**；由守护进程负责拉起并告警。

### 5.3 重置控制台口令

```bash
./bin/reset-password -c /etc/toughradius.yml -u admin -p '<新口令>'
```

新口令不得使用历史默认口令；重置后立即使旧会话失效并重新登录。

---

## 6. 启动验证与首次联调

### 6.1 服务与探针

```bash
curl -i http://127.0.0.1:1816/live      # 进程存活：200
curl -i http://127.0.0.1:1816/health    # 数据库 Ping：200；DB 不可用 503
curl -i http://127.0.0.1:1816/ready     # 就绪：200
curl -s http://127.0.0.1:1816/metrics | head
```

探针免 JWT，只返回存活/数据库状态与内存计数器，不暴露业务数据。
`/metrics` 为 Prometheus 文本格式，指标名形如 `toughradius_metric{name="radus_accept"}`。

### 6.2 管理界面

浏览器访问 `http://<服务器>:1816/`（自动跳转到 `/admin`），使用 `admin` 与引导口令登录。
右上角头像 → 账户设置中立即修改口令。

### 6.3 RADIUS 协议自检

先在系统配置中建立**网络节点**与 **NAS 设备**（源 IP 必须匹配），再创建测试用户：

```bash
./bin/radtest auth \
  -server 127.0.0.1 -secret '<NAS 共享密钥>' \
  -username test1 -password '<测试口令>' \
  -nas-ip 127.0.0.1 -nas-identifier radtest

# 认证 + Accounting Start/Stop 全流程
./bin/radtest flow -server 127.0.0.1 -secret '<NAS 共享密钥>' \
  -username test1 -password '<测试口令>'
```

`radtest` 使用默认密钥 `testing123`、默认用户 `test1`，生产验证请显式覆盖全部参数。
在 **在线会话** 与 **计费记录** 页面确认会话与话单落库。

### 6.4 Portal Web 浏览器登录与自助服务

第一阶段 Portal Web 是独立的 HTTP/HTTPS 浏览器应用，由 Go Web 服务嵌入托管，用户直接访问：

- HTTP：`http://<服务器>:1816/portal`
- HTTPS：`https://<服务器>:1817/portal`（以实际 TLS 监听配置为准）

Portal Web 不要求配置 Portal NAS，不使用 NAS 重定向参数，不发起 Portal UDP 报文，也不调用 RADIUS Access / Accounting / CoA。它直接使用平台订户账号记录和 SecretVault 托管凭据完成 Web 身份校验；复用订户凭据不代表调用 RADIUS 数据面。

#### 页面功能

| 页面区域 | 功能 |
|---|---|
| 登录 | 用户名、密码、登录状态与错误提示 |
| 账户总览 | 用户资料、账户状态、现金余额、剩余时长与流量 |
| 用量与账单 | 资产流水、账单与订单记录 |
| 套餐与充值 | 可购买套餐、充值订单创建、充值卡兑换 |
| 账户安全 | 修改当前订户密码；修改成功后当前 Web 会话撤销并要求重新登录 |
| 退出 | 只退出 Portal Web，不会让 NAS 断开网络，也不会修改 RADIUS Accounting |

#### HTTP API

统一前缀为 `/api/v1/portal/web`：

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/login` | 直接验证订户托管凭据并签发 Web 会话 |
| GET | `/session` | 恢复当前浏览器 Web 会话 |
| POST | `/logout` | 撤销当前 Web 会话 |
| GET | `/account` | 查询当前订户资料与账务账户 |
| GET | `/usage` | 查询当前订户用量、流水、账单与订单 |
| GET | `/plans` | 查询启用套餐 |
| POST | `/orders` | 按服务端套餐价格创建充值订单 |
| POST | `/card` | 当前订户充值卡兑换 |
| POST | `/password` | 修改当前订户托管密码 |

所有自助 API 的订户身份均从签名 Web 会话取得，不接受浏览器提交的 username / account_id 作为访问其他用户数据的依据。令牌不绑定 NAS、终端 IP/MAC 或 Accounting Session。客户端 IP 仅用于公开接口限流和审计；只有 TCP 对端命中 `web.trusted_proxies` 配置时才读取 X-Forwarded-For。

#### 部署配置

- `web.secret` 必须设置为长随机值；为空或仍为开发占位值时 Portal Web fail-closed。
- `web.session_hours` / `TOUGHRADIUS_WEB_SESSION_HOURS` 控制 Web 会话有效期，默认 12 小时。
- `web.trusted_proxies` / `TOUGHRADIUS_WEB_TRUSTED_PROXIES` 仅用于限流与审计客户端 IP 解析，不参与用户身份认证。
- 用户密码仍由 credential.Manager / SecretVault 托管，不存明文。

#### 当前功能边界

- Web 登录成功只代表登录自助服务，不代表网络认证成功或终端在线。
- 页面不显示在线终端、NAS、MAC 绑定或网络会话；不提供网络踢下线。
- Web Logout 只撤销当前 Web token，不发送 Portal REQ_LOGOUT 或 RADIUS Disconnect。
- 套餐接口目前完成的是订单创建；用户侧支付跳转/二维码与支付状态交互闭环仍待 M19.8 完成。**创建订单不等于充值成功或支付完成。**
- Portal V2 UDP 50100 与 Type 48/49 是独立协议服务，不是 Portal Web 登录的前置条件。

#### 自检步骤

1. 确认 Web 服务监听端口可达，配置了非占位的 `web.secret`。
2. 浏览器直接打开 `/portal`，应显示用户名和密码登录页。
3. 使用已启用的订户账号登录；登录失败应显示通用错误，不区分账号不存在或密码错误。
4. 登录成功后检查账户总览、资料、用量/流水/账单/订单与套餐是否按当前账号返回。
5. 如已启用支付，创建套餐订单；在支付跳转功能完成前，只能确认订单创建，不得把订单标记为已支付。
6. 使用充值卡时验证兑换结果和流水变化。
7. 修改密码后当前 Web 会话应失效，重新登录后生效。
8. 点击退出登录后返回登录页；该操作不触发 NAS 网络下线。

本手册记录源码契约，不代表已执行浏览器验收。本轮按用户要求未运行测试、构建、lint 或设备联调。

### 6.5 首次开通核对清单

- [ ] 端口可达且防火墙仅放通可信 NAS/管理网段；
- [ ] 探针四项正常，管理界面可登录且口令已修改；
- [ ] 节点、NAS、计费策略、RADIUS 用户已建立；
- [ ] `radtest flow` 产生 Access-Accept、Start/Stop 与话单；
- [ ] 在线会话可执行 CoA/Disconnect（真实 NAS 联调时验证 ACK/NAK 语义）；
- [ ] 如启用 Portal Web：浏览器可直接打开 `/portal`，订户 Web 登录与自助服务可用；无需 NAS Portal 页面映射；
- [ ] 托管密钥、License、Webhook、开放 API、支付按实际启用项逐项验证。

---

## 7. 首次业务开通顺序

按依赖顺序操作，避免"用户建好了却无法认证"：

1. **系统 → 证书管理**：需要 EAP-TLS/PEAP/TTLS 时先导入 PEM（服务器证书含私钥），
   并在 **系统 → 系统配置** 中选择 `EapTlsServerCert` / `EapTlsClientCa`。
   未选择服务器证书时证书型 EAP 会安全拒绝请求。
2. **系统 → 租户**：单租户部署确认默认租户存在；多租户仅作分组管理（隔离待验收）。
3. **网络 → 网络节点**：先建节点，NAS 归属节点。
4. **网络 → NAS 设备**：填写名称、Identifier、源 IP、厂商、共享密钥、CoA 端口（默认 3799）。
   密钥可填 `secret://NAS_RADIUS/<ref>`。未知源地址的请求会被丢弃。
5. **RADIUS → 计费策略**：配置并发数、上下行速率（Kbps）、地址池、`radius_class`、
   绑定 MAC/VLAN、IPv6 参数。
6. **RADIUS → 用户**：创建用户并绑定计费策略、过期时间、静态 IP 等；
   支持 `.xlsx`/`.csv`/`.json` 批量导入。
7. **RADIUS → 在线会话 / 计费记录**：确认会话与话单；必要时执行 CoA/强制下线。
8. **计费 → 计费目录**：创建套餐（`billing/plans`）、订阅、计费项；再建余额账户与订单。
9. **计费 → 财务**：账期生成/结算、发票、信用策略、退款、对账。
10. **运营 → Webhook**：新增订阅并发送探针事件，确认接收端验签与 2xx 响应。
11. **系统 → License**：安装厂商签发的 payload/signature；需要启动时强校验则设置
    `TOUGHRADIUS_LICENSE_REQUIRED=true`。
12. **系统 → 开放 API 凭证**：创建 AppKey，把 AppSecret 交给北向客户端；
    `TOUGHRADIUS_OPENAPI_ENABLED=true` 后联调。
13. **支付渠道**：在商户后台把回调地址设为
    `POST https://<host>:1816/api/v1/billing/payments/notify`，配置渠道凭证并启用支付。

---

## 8. 管理后台操作手册

菜单分为六组：仪表盘、RADIUS、网络、计费、运营、系统。
计费/运营/系统组仅 `admin` 与 `super` 可见；`operator` 仅见日常页面。

### 8.1 RADIUS 组

| 页面 | 可执行操作 |
|---|---|
| RADIUS 用户 | 新建/编辑/删除、批量导入、CSV 导出；列表按用户名/姓名/邮箱/手机/IP 过滤 |
| 计费策略 | 新建/编辑/删除；配置并发、速率、地址池、Class、MAC/VLAN 绑定、IPv6 |
| 在线会话 | 查看实时会话、过滤、详情；行级 **修改授权（CoA）** 与 **强制下线（Disconnect）** |
| 计费记录 | 历史话单只读查询与 CSV 导出 |

**CoA 注意**：`unknown`/`timeout` 是终局状态（ACK+201、NAK+503、超时或 MA 丢弃），
不会自动重发 Disconnect；只有仍处于 `sending` 的任务才由 **CoA 任务** 页的重试按钮处理。
重启时进程会依据租约与托管密钥重投遗留 `sending` 任务。

### 8.2 网络组

| 页面 | 可执行操作 |
|---|---|
| 网络节点 | 新建/编辑/删除逻辑分组 |
| NAS 设备 | 登记设备、厂商、密钥、CoA 端口、节点归属 |
| 上游 AAA | 登记上游 RADIUS / 代拨网关；出站统一 PAP；配置 `disconnect_mode`（DM 或 Accounting-Stop） |
| Realm 路由 | 按 realm 匹配上游池、属性注入与抄送副本 |
| Portal NAS | 登记 Portal V2 设备地址/端口/密钥与**登录页路径 `login_path`**（`/indexv1` 等）；单一本机 UDP 50100 收发共用，REQ_* 目标为 NAS 2000 |
| Portal MAC 绑定 | 查看 / 禁用 / 删除 Portal Web 登录后的终端登记记录（`portal_mac_binding`，非 Type 48 认证数据源） |

### 8.3 计费组

| 页面 | 可执行操作 | 关键字段/约束 |
|---|---|---|
| 余额账户 | 查看账户与余额 | 金额单位：分 |
| 计费套餐 / 订阅 / 计费项 | 新建套餐、订阅套餐 | `price_fen`、`quota_seconds`、`quota_bytes`、`valid_days`；订阅按幂等键只入账一次 |
| 订单 | 查看/创建充值订单 | 支付回调由渠道签名驱动 |
| 账本 | 只读查询双分录流水 | 充值、消费、退款均有对应分录 |
| 退款 | 新建退款 | 提交时生成新的 `Idempotency-Key`，重复点击不会二次入账 |
| 账期账单 | **生成账期账单**、**结算**、**导出 CSV** | 账期格式 `YYYY-MM`；重复生成同一账期幂等；结算后金额锁定 |
| 发票 | **开具发票**、**作废** | 仅未支付发票可作废，作废不可恢复 |
| 信用事件 | **执行信用控制**、设置账户信用策略 | 阈值单位为分：`warn` / `suspend` / `restore`；欠费账户下发 RFC 5176 Disconnect |

**账期日流程建议**：月末核对账本 → 生成账期账单 → 导出 CSV 复核 → 结算 → 开票。

### 8.4 运营组

| 页面 | 可执行操作 |
|---|---|
| CoA 任务 | 查看任务状态；对 `sending` 任务点击重试 |
| 会话操作审计 | 按用户/时间过滤；**导出审计（JSON/CSV）** |
| Webhook 订阅 | 新增/修改/删除订阅；**发送探针事件**（`test.webhook`） |
| Webhook 投递 | 查看投递账本、状态、尝试次数与错误；失败投递可重试 |
| Schema 迁移状态 | 查看当前版本、迁移模式与已应用记录 |
| 操作日志 | 查询操作员、来源 IP、动作与时间 |

### 8.5 系统组

| 页面 | 可执行操作 | 注意 |
|---|---|---|
| 系统配置 | 保存/刷新/重置；RADIUS 运行时参数即时生效，无需重启 | 重置会恢复默认值，需确认 |
| 配置发布 | **创建快照（draft）→ 发布 → 回滚** | 发布为单事务全量写入并 ReloadAll；回滚以新版本号追加，历史不改写 |
| 租户 | 新建/编辑/删除租户 | 单租户部署保留默认租户即可 |
| License | **安装 License**、**吊销** | 签名校验在服务端实时进行；页面展示验证结果 |
| Secret 管理 | 存储/轮换密钥；查看审计抽屉 | 列表只显示元数据与指纹，不返回明文 |
| 开放 API 凭证 | 新建 AppKey、轮换密钥、停用/启用 | AppSecret 写入托管库后不再回显，请离线保存明文 |
| 操作员 | 新建/编辑账号、角色级别与状态 | `super` / `admin` / `operator` |
| 证书管理 | 导入 PEM 证书 | 服务器证书需含私钥；系统配置中按名称选择 |

### 8.6 License 安装流程

**厂商侧签发**（不要在运行客户服务的机器上执行）：

```bash
./bin/genlicense -key "$VENDOR_SIGNING_KEY" \
  -customer "客户名称" -id "CUST-2026-001" \
  -days 365 -max-nodes 5 -features "*"
# 输出 license_key / payload / signature
```

**客户侧**：

1. 在部署环境设置 `TOUGHRADIUS_LICENSE_KEY="$VENDOR_SIGNING_KEY"`（与签发密钥一致，用于验签）；
2. 管理页 **系统 → License → 安装 License**，粘贴 `license_key`、`payload`、`signature`；
3. 核对列表中的 `validation=valid`；
4. 需要启动强校验时设置 `TOUGHRADIUS_LICENSE_REQUIRED=true` 并重启。

License 每次校验都会重查签名、过期、撤销与节点数，不缓存"有效"结论；
未启用 `REQUIRED` 时仅用于查询与告警，不阻断启动。

### 8.7 Webhook 订阅配置

必填项：名称、回调 URL、事件列表（逗号分隔，`*` 表示全部）、HMAC 密钥。
建议先用探针事件验证接收端：

1. 新增订阅，`events` 填 `test.webhook` 或 `*`；
2. 点击 **发送探针事件**；
3. 在接收端按第 10 节验签并返回 2xx；
4. 在 **Webhook 投递** 页面确认 `delivered`。

投递失败按 10s/20s/40s/80s 退避重试，5 次后进入 `dead` 终局；
重试时会重新读取订阅密钥，因此轮换密钥无需重启。
首个业务事件源为支付结算成功 `billing.payment.settled`；**投递失败不得回滚已结算支付**。

---

## 9. 开放 API（北向）接入

### 9.1 启用与凭证

```bash
TOUGHRADIUS_OPENAPI_ENABLED=true
```

凭证有两种来源，**环境变量优先于数据库**：

- 环境变量：`TOUGHRADIUS_OPENAPI_CREDENTIALS=AppKey1:AppSecret1,AppKey2:AppSecret2`
- 管理页：**系统 → 开放 API 凭证 → 新建 AppKey**（AppSecret 写入 `OPEN_API` 托管密钥库）

`/api/v1/open` 前缀跳过管理 JWT，改用请求签名。系统**未提供**公开签名代理端点
（`/api/v1/open/sign` 不存在是有意的安全决策，避免无鉴权的签名 oracle）。

### 9.2 签名规范

请求头：

| 头 | 说明 |
|---|---|
| `X-App-Key` | 凭证标识 |
| `X-Timestamp` | Unix 秒，与服务器时间偏差不得超过 300 秒 |
| `X-Nonce` | 每次请求唯一；同一 AppKey 重复 Nonce 返回 `40102` |
| `X-Signature` | `hex(HMAC-SHA256(AppSecret, canonical))` |
| `Idempotency-Key` | **写操作必填**；24 小时内重复键返回首次成功结果 |

canonical 字符串（Five lines，`\n` 连接，**无结尾换行**）：

```text
HTTP_METHOD
REQUEST_PATH
X-Timestamp
X-Nonce
hex(SHA256(raw_body))
```

GET 请求 body 为空，其 hash 为空串的 SHA256。

### 9.3 端点清单

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/open/accounts` | 开户（需 `Idempotency-Key`）；金额/时长/流量字段以字符串传分/秒/字节 |
| PUT | `/api/v1/open/accounts/:id/status` | 变更账户状态 |
| GET | `/api/v1/open/accounts/:id/quota` | 查询余额 |
| GET | `/api/v1/open/sessions/online` | 查询在线会话 |
| POST | `/api/v1/open/sessions/:id/disconnect` | 强制下线 |
| GET | `/api/v1/open/plans` | 查询套餐 |
| POST | `/api/v1/open/orders` | 创建充值订单（需 `Idempotency-Key`） |

响应信封：`{"code":0,"message":"ok","data":{...},"traceId":"..."}`；
错误码：`40101` 鉴权失败、`40102` 重放、`42901` 限流、`40401` 不存在、
`40001` 缺少幂等键、`40000` 其他错误。`traceId` 可用于关联操作审计。

### 9.4 调用示例

```bash
APP_KEY='your-app-key'
APP_SECRET='your-app-secret'
TS=$(date +%s)
NONCE=$(openssl rand -hex 16)
BODY='{"username":"u1001","cashFen":"10000"}'
BH=$(printf '%s' "$BODY" | sha256sum | cut -d' ' -f1)
CANON=$(printf 'POST\n%s\n%s\n%s\n%s' \
  '/api/v1/open/accounts' "$TS" "$NONCE" "$BH")
SIG=$(printf '%s' "$CANON" | openssl dgst -sha256 -hmac "$APP_SECRET" | awk '{print $2}')

curl -sS -X POST 'https://<host>:1816/api/v1/open/accounts' \
  -H 'Content-Type: application/json' \
  -H "X-App-Key: $APP_KEY" \
  -H "X-Timestamp: $TS" \
  -H "X-Nonce: $NONCE" \
  -H "X-Signature: $SIG" \
  -H "Idempotency-Key: $(openssl rand -hex 16)" \
  --data-raw "$BODY"
```

> 签名必须基于**原始 body 字节**，不要在中间层重新序列化 JSON。
> 生产客户端务必启用 TLS；不要在日志中打印 AppSecret。

---

## 10. Webhook 接收端接入

### 10.1 投递格式

```http
POST /your/callback HTTP/1.1
Content-Type: application/json
X-ToughRADIUS-Event: billing.payment.settled
X-ToughRADIUS-Delivery: 123
X-ToughRADIUS-Signature: sha256=<hex>
```

body 为 JSON 事件信封（含 `id`、`type`、`occurred_at` 等字段）。
`EventID` 在订阅维度去重；**必须以原始 body 验签**。

### 10.2 验签示例（Python/Flask 风格）

```python
import hmac, hashlib

raw = request.get_data()                      # 原始字节，不要 json.dumps 后重算
provided = request.headers.get('X-ToughRADIUS-Signature', '')
expected = 'sha256=' + hmac.new(
    webhook_secret.encode(), raw, hashlib.sha256
).hexdigest()
if not hmac.compare_digest(provided, expected):
    return 'invalid signature', 401

event = request.get_json()
# 必须幂等处理 event['id']；成功返回 2xx
return 'ok', 200
```

接收端注意事项：

- 2xx 才视为成功；非 2xx/超时会进入失败队列并重试；
- 用 `event.id` 做业务幂等键，避免重试导致重复入账；
- `X-ToughRADIUS-Delivery` 是投递账本 ID，排查时提供给运维；
- Webhook 订阅密钥当前以数据库字段保存，数据库备份应按机密数据管理。

---

## 11. 备份、恢复、升级与回滚

### 11.1 备份

**配置快照**：管理页 **系统配置 → 备份** 下载 JSON（schema 9.0），
包含节点、NAS、策略、用户、配置、操作员与托管证书（含私钥）；服务端副本在
`{workdir}/backup/`。快照**不包含**计费历史与在线会话。

**数据库**：

```bash
# SQLite（先停服或确保无写入）
cp /var/toughradius/data/toughradius.db /backup/toughradius-$(date +%F).db

# PostgreSQL
pg_dump -h 127.0.0.1 -U toughradius toughradius > /backup/toughradius-$(date +%F).sql
```

密钥材料单独备份：`TOUGHRADIUS_SECRET_MASTER_KEYS`、`web.secret`、
`TOUGHRADIUS_LICENSE_KEY`、支付渠道凭证、Webhook 订阅密钥。
**主密钥丢失将无法解密托管密钥，必须离线保存。**

### 11.2 恢复

1. 停服；
2. 恢复数据库文件/转储；
3. 恢复 `private/` 与配置；
4. 启动并核对 `/health`、管理登录、RADIUS 自检；
5. 恢复配置快照（**系统配置 → 恢复**）后再次核对。

### 11.3 升级与回滚

```bash
systemctl stop toughradius
cp /usr/local/bin/toughradius /backup/toughradius.<old-version>
cp -a /var/toughradius/data /backup/data-<date>

# 替换二进制（含新前端产物）后启动
install -m 0755 ./toughradius /usr/local/bin/toughradius
systemctl start toughradius
```

升级时 GORM `AutoMigrate` 自动迁移结构并记录到 `sys_schema_migration`。
**严禁在升级中使用 `-initdb`**。
回滚策略：停止服务 → 换回旧二进制 → 按需恢复数据库备份 → 启动；
涉及结构降级时先在测试环境演练，不要直接在生产库上降级。

> 从旧版本升级到证书型 EAP 版本时，旧的 `EapTlsCertFile`/`EapTlsKeyFile`/`EapTlsCaFile`
> 文件配置项已移除。必须在 **证书管理** 重新导入 PEM，并在系统配置中按名称选择，
> 否则证书型 EAP 会安全拒绝所有请求。PAP/CHAP/MSCHAPv2 部署不受影响。

---

## 12. 安全加固与审计

### 12.1 上线前清单

- [ ] `web.secret` / `TOUGHRADIUS_WEB_SECRET` 为每实例唯一的长随机值；
- [ ] admin 引导口令已替换，口令不复用历史默认值；
- [ ] `system.debug=false`、`radiusd.debug=false`、`logger.mode=production`；
- [ ] UDP 1812/1813、TCP 1816/1817 仅对可信 NAS 与管理网段开放；
- [ ] 跨不可信网络使用 RadSec（2083）或可信二层/VPN；
- [ ] 每台 NAS 独立共享密钥，优先改用 `secret://NAS_RADIUS/<ref>`；
- [ ] 托管密钥主密钥已离线备份，`TOUGHRADIUS_REQUIRE_MANAGED_SECRETS=true` 已评估；
- [ ] EAP 优先 `eap-tls`；PEAP/MSCHAPv2 仅用于兼容旧客户端；
- [ ] License 验签密钥只在部署环境注入，签发工具留在厂商侧；
- [ ] 开放 API 仅启用必要端点，客户端使用 TLS 与独立 AppKey；
- [ ] 支付回调路径免 JWT 但保留渠道验签与金额校验（见代码 `JwtSkipPrefix`）；
- [ ] 数据库、配置快照、日志与密钥材料纳入备份与访问权限管理；
- [ ] 进程退出告警、探针与 `/metrics` 已接入监控。

### 12.2 审计入口

| 审计内容 | 页面 |
|---|---|
| 操作员动作 | 运营 → 操作日志 |
| CoA/Disconnect 动作与结果 | 运营 → 会话操作审计（支持 JSON/CSV 导出） |
| 北向 API 调用 | 操作日志中 `opr_name = openapi:<AppKey>`，含 `traceId` |
| Secret 生命周期 | 系统 → Secret 管理 → 审计抽屉 |
| 配置版本历史 | 系统 → 配置发布（append-only 版本号） |
| Webhook 投递账本 | 运营 → Webhook 投递 |
| 用户 Portal 登录 / 下线 / 下单 / 改密 | 操作日志中 `opr_name = portal_web:<账号>` |

---

## 13. 已知边界与验收状态

按架构基线第 19 节，当前状态必须如实告知客户：

1. 本轮交付仅做静态校验：`go build ./...`、`npm run type-check`、`npm run build` 通过；
   **未执行测试套件、压力测试或真实设备联调**。
2. 待客户验收项：真实 NAS / 运营商 AAA / 支付商户互通、支付金额核对、
   生产数据库迁移演练、多实例并发与 HA/灾备、License 部署验证、Webhook 接收端、
   安装升级回滚演练、正式等保测评。
3. 部分实现：EAP-SIM/AKA/FAST/TEAP/OTP（需外部 AuC/OTP）、
   Portal V3/H3C/MAC-Trigger（需厂商抓包与证据门槛）、多租户数据面强制 scope。
4. 管理面安全决策：`/api/v1/open/sign` 不实现；小程序 `openApi()` 为未调用死代码，
   真实 Portal 流程走已有 `auth_ticket`。
5. 基线第 18 节状态矩阵是判断"是否完成"的最终依据；本手册只描述操作路径，
   不把静态实现写成生产验收结论。

---

## 14. 故障排查

| 现象 | 常见原因 | 处理 |
|---|---|---|
| 管理页 401 / JWT 校验失败 | `web.secret` 变更、实例间不一致、Token 过期 | 统一 JWT 密钥；重新登录；确认时间同步 |
| NAS 认证请求被丢弃 | NAS 未登记、源 IP 不匹配、共享密钥错误 | 核对网络节点/NAS 设备；用 `radtest` 复现；查看拒绝计数 |
| Access-Reject 且原因未知 | 用户过期/停用、策略并发限制、EAP 未配置证书 | 在用户/策略页核对；证书型 EAP 检查 `EapTlsServerCert` |
| CoA/Disconnect 返回 NAK 或 503 | NAS CoA 端口错误、Secret 不一致、属性不在白名单 | 核对 NAS 的 CoA 端口/密钥与厂商 VSA；审计页看终局状态 |
| CoA 任务一直 `sending` | 进程异常退出、租约未释放 | 重启后由租约 CAS 与托管密钥解析重投；必要时页面重试 |
| Portal Web 显示 `PORTAL_WEB_UNAVAILABLE` | `web.secret` 为空或仍为开发占位值 | 设置长随机 `web.secret` 并重启 Web 服务 |
| Portal Web 登录 401 | 订户账号停用、密码错误或凭据托管服务不可用 | 检查订户状态、SecretVault 主密钥与 credential 服务；页面统一显示登录失败 |
| Portal Web 自助 API 401 | Web token 过期或已撤销 | 重新登录；核对 `web.session_hours` |
| Portal Web 客户端限流异常 | 反向代理地址未加入可信代理 allowlist，或 X-Forwarded-For 链不完整 | 配置 `web.trusted_proxies`；不得信任任意 forwarded header |
| 套餐订单创建成功但不能支付 | 当前 Portal Web 只创建订单，用户侧支付跳转/二维码尚未接入 | 以订单状态为准；等待 M19.8 支付闭环，不要将 pending 订单视为充值成功 |
| Portal MAC 绑定查询未命中 | `mac_auth_enabled=false`、RADIUS 用户未配置匹配的 `mac_addr`、MAC 重复或状态禁用 | 启用 Type 48 查询；检查 `radius_user.mac_addr`、`bind_mac=1`、用户状态与唯一性；Type 48 MAC 为 TLV 0x0b 六字节；确认 Type 49 ErrCode |
| 自助服务 401 | 自助令牌过期、被下线撤销、终端 IP 变更 | 重新登录；确认 `TOUGHRADIUS_PORTAL_WEB_SESSION_HOURS` 与多实例 sticky 路由 |
| Webhook 一直 `failed`/`dead` | 接收端非 2xx、验签失败、网络不可达 | 用探针事件复现；按原始 body 验签；查看投递账本 `last_error` |
| 支付回调 401 | 渠道签名/金额不匹配、时间窗或证书配置错误 | 核对渠道凭证与回调原文；不得跳过验签 |
| License `invalid` | 验签密钥与签发密钥不一致、过期、撤销、节点数超限 | 核对 `TOUGHRADIUS_LICENSE_KEY` 与 payload；重新安装有效 License |
| OpenAPI 401/429 | 时间偏差 >300s、Nonce 重放、canonical 不一致、QPS 超限 | NTP 同步；每次请求新 Nonce；按原始 body 重算签名 |
| 启动失败并提示 secret/license | 严格模式开启但密钥/License 未就绪 | 按 4.5 与 8.6 顺序补齐配置后重启 |
| 升级后 EAP-TLS 全部拒绝 | 旧证书文件路径配置项已移除 | 在证书管理重新导入 PEM 并选择名称（见 11.3） |

排障证据建议：保存 `traceId`、会话 ID、`X-ToughRADIUS-Delivery`、时间戳与相关审计记录。

---

## 15. 附录

### 附录 A：主要环境变量

| 变量 | 作用 |
|---|---|
| `TOUGHRADIUS_SYSTEM_WORKER_DIR` / `TOUGHRADIUS_SYSTEM_DEBUG` | 工作目录 / 调试模式 |
| `TOUGHRADIUS_WEB_HOST` / `_PORT` / `_TLS_ENABLED` / `_TLS_PORT` / `_SECRET` | 管理面 |
| `TOUGHRADIUS_ADMIN_PASSWORD` | 首次启动管理员口令 |
| `TOUGHRADIUS_DB_TYPE` / `_HOST` / `_PORT` / `_NAME` / `_USER` / `_PWD` / `_DEBUG` | 数据库 |
| `TOUGHRADIUS_RADIUS_ENABLED` / `_HOST` / `_AUTHPORT` / `_ACCTPORT` / `_RADSEC_PORT` / `_DEBUG` | RADIUS |
| `TOUGHRADIUS_RADIUS_PROXY_ENABLED` / `_TIMEOUT` / `_RETRY` | 上游代理 |
| `TOUGHRADIUS_RADIUS_DYNAUTH_ENABLED` / `_PORT` | DAS 入站 |
| `TOUGHRADIUS_PORTAL_ENABLED` / `_BIND_PORT` / `_NAS_PORT` / `_SESSION_TTL` | Portal V2（单一 UDP 50100 收发共用） |
| `TOUGHRADIUS_WEB_SESSION_HOURS` / `TOUGHRADIUS_WEB_TRUSTED_PROXIES` | Portal Web 浏览器会话有效期 / 客户端 IP 限流与审计的可信代理列表 |
| `TOUGHRADIUS_PORTAL_MAC_AUTH_ENABLED` / `_MAC_BINDING_TTL_HOURS` | 独立 Portal V2 Type 48 MAC 绑定查询开关与缓存有效期 |
| `TOUGHRADIUS_SECRET_MASTER_KEYS` / `_MASTER_KEY` / `TOUGHRADIUS_REQUIRE_MANAGED_SECRETS` | 托管密钥 |
| `TOUGHRADIUS_LICENSE_KEY` / `_LICENSE_SIGNING_KEY` / `TOUGHRADIUS_LICENSE_REQUIRED` | License |
| `TOUGHRADIUS_OPENAPI_ENABLED` / `_CREDENTIALS` / `_QPS` / `_NONCE_TTL` / `_IDEMPOTENCY_TTL` | 开放 API |
| `TOUGHRADIUS_PAYMENT_ENABLED` / `_DEFAULT_CHANNEL` / `_WECHAT_*` / `_ALIPAY_*` / `_CARD_SECRET` | 支付渠道 |
| `TOUGHRADIUS_CACHE_ENABLED` / `_ADDR` / `_PASSWORD` / `_DB` / `_TTL_SECONDS` | Redis 快路径 |
| `TOUGHRADIUS_ANALYTICS_ENABLED` / `_DSN` / `_BATCH_SIZE` / `_FLUSH_SECONDS` | ClickHouse 归档 |
| `TOUGHRADIUS_LOGGER_MODE` / `_LOGGER_FILE_ENABLE` | 日志 |

完整模板见仓库根目录 `.env.example`。

### 附录 B：命令速查

```bash
./toughradius -v                       # 版本/构建时间/提交号
./toughradius -h                       # 参数帮助
./toughradius -printcfg -c <cfg>       # 打印合并后配置
./toughradius -initdb -c <cfg>         # 仅首次：删库重建
./toughradius -c <cfg>                 # 正常运行
./bin/radtest auth|acct|flow ...       # RADIUS 自检
./bin/reset-password -c <cfg> -u admin -p '<new>'
./bin/certgen -type all -output /var/toughradius/private -server-cn <CN>
./bin/genlicense -key <vendor-key> -customer <name> -days 365   # 厂商侧
curl http://127.0.0.1:1816/{live,health,ready,metrics}
```

### 附录 C：管理菜单与资源路径

| 菜单组 | 路径 |
|---|---|
| 仪表盘 | `/` |
| RADIUS | `/radius/users`、`/radius/profiles`、`/radius/online`、`/radius/accounting` |
| 网络 | `/network/nodes`、`/network/nas`、`/radius-upstreams`、`/radius-realm-routes`、`/portal-nases`、`/portal-mac-bindings` |
| 计费 | `/billing/accounts`、`/billing/plans`、`/billing/subscriptions`、`/billing/charges`、`/billing/orders`、`/billing/ledger`、`/billing/refunds`、`/billing/statements`、`/billing/invoices`、`/billing/credit-events` |
| 运营 | `/coa-tasks`、`/session-action-audits`、`/system/webhooks`、`/system/webhook-deliveries`、`/system/migrations`、`/system/operation-logs` |
| 系统 | `/system/config`、`/system/config/releases`、`/system/tenants`、`/system/licenses`、`/system/secrets`、`/system/openapi/credentials`、`/system/operators`、`/system/certificate` |

共 32 个 Resource 全部可从侧边栏到达（本轮新增「Portal MAC 绑定」）。

### 附录 D：文档索引

| 文档 | 用途 |
|---|---|
| [`ARCHITECTURE-BASELINE.md`](./ARCHITECTURE-BASELINE.md) | 架构状态与验收口径（唯一有效基线） |
| [`PROTOCOL-SPEC.md`](./PROTOCOL-SPEC.md) | 协议规范、业务流程、事实边界与已知偏差 |
| [`PROJECT-GUIDE.md`](./PROJECT-GUIDE.md) | 分层架构与代码导读 |
| [`dial-gateway-integration.md`](./dial-gateway-integration.md) | 外部代拨网关/上游 AAA 对接契约 |
| [`portal-v2-integration.md`](./portal-v2-integration.md) | 独立 Portal V2 UDP 协议服务（单 50100 不分离）、Type 48/49 MAC 绑定查询 |
| [`compliance/EVIDENCE-FRAMEWORK.md`](./compliance/EVIDENCE-FRAMEWORK.md) | 等保证据框架（初始为未取证） |
| [`docs-site/src/zh/ops-guide.md`](../docs-site/src/zh/ops-guide.md) | 更细的运维配置参考 |
| [`docs-site/src/zh/admin-manual.md`](../docs-site/src/zh/admin-manual.md) | 管理界面逐页说明 |
