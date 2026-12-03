# ToughRADIUS

**面向校园网、企业网络与 ISP 场景的商业化 AAA 认证计费平台。**

ToughRADIUS 使用 Go 构建，提供 RADIUS 认证、授权、计费、会话管理、动态授权、上游代理、财务账务、Portal 用户入口和 Web 管理后台，支持私有化部署。

> **项目主线：** `develop` 是唯一开发分支。商业化 AAA 平台是唯一产品方向。本文档使用中文；产品范围、架构状态和协议事实分别以仓库中的权威文档为准。

## 产品能力

### AAA 与接入认证
- RADIUS Authentication / Authorization（UDP 1812）。
- RADIUS Accounting（UDP 1813）：Start、Interim-Update、Stop、Accounting-On/Off。
- RadSec（TCP/TLS 2083）。
- CoA / Disconnect（UDP 3799），支持 NAS 与上游双来源处理。
- EAP 方法包括 EAP-MD5、EAP-MSCHAPv2、EAP-TLS、PEAPv0、EAP-TTLS；LDAP/AD 当前仅支持可取得明文口令的 PAP 族认证。EAP 相关能力须以架构基线中的当前状态为准。

### 用户、套餐与计费
- 用户、套餐/Profile、节点、NAS、在线会话和计费记录管理。
- 用户状态、有效期、并发数、MAC/VLAN、IPv4/IPv6 等授权策略。
- 会话增量计费、流量/时长计量、赠品优先、幂等扣费。
- 订单、充值、退款、双分录账本、账期结算、发票与信用控制。
- 对账、Stop-Missing 标记、乱序处理、NAS 重启恢复与死信重放。

### 上游代理与运营集成
- Realm 路由、上游池、负载均衡、代理转发与异步抄送。
- 校园账号到运营商账号转换；出站认证统一使用 PAP。
- 通过 RADIUS / CoA 与外部代拨网关、运营商 AAA 对接。
- 微信支付、支付宝、一卡通渠道回调验签与金额校验。
- Redis 幂等快路径、ClickHouse 话单归档（可选）。

### Portal 与管理运营
- React Admin 管理后台、操作员、系统配置、审计与开放 API。
- 华为/CMCC Portal V2 协议对接；托管用户登录页与自助服务。
- Portal MAC_QUERY 标准消息及可选 MAC 优先认证，设备兼容性仍须实机验收。
- License、Webhook、Secret 生命周期、配置发布/回滚、运维探针与租户管理能力。

## 系统边界

- NAS / BRAS / AP 负责 IPoE、PPPoE、无线接入等接入控制，以及 DHCP、DNS、DHCPv6 和网络引流。
- PPPoE 拨号聚合网关是独立外部系统；本项目通过 RADIUS / CoA 与其对接，不实现 PPPoE 拨号协议栈。
- 本项目托管 Portal 用户登录页面，但不替代 NAS 的接入控制与 RADIUS 决策。
- 多租户数据面强制隔离、外部 KMS/HSM、HA/灾备、真实设备和支付商户互通等仍须按架构基线验收，不能因存在接口或数据表就视为完成。

## 权威文档入口

| 文档 | 用途 |
|---|---|
| [架构与开发基线](docs/ARCHITECTURE-BASELINE.md) | 唯一权威架构、模块状态、完成度与验收矩阵 |
| [协议规范与业务流程手册](docs/PROTOCOL-SPEC.md) | RADIUS / CoA / Portal 协议、业务时序、安全要求、FreeRADIUS 对照与偏差清单 |
| [项目架构与业务流转说明](docs/PROJECT-GUIDE.md) | 模块分层、请求流转和源码阅读路线 |
| [功能清单](docs/feature-checklist.md) | 产品范围与功能编号 |
| [中文开发路线图](docs/roadmap.zh.md) | 里程碑、未完成事项与开发顺序 |
| [客户部署与操作手册](docs/CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md) | 安装、配置、初始化、日常操作、备份与排障 |
| [Portal V2 对接指南](docs/portal-v2-integration.md) | Portal 设备协议与登录页对接 |
| [代拨网关对接契约](docs/dial-gateway-integration.md) | 外部代拨网关 / 上游 AAA 对接 |
| [文档地图](docs-site/src/zh/documentation-map.md) | 文档目录与权威关系 |
| [在线中文手册](https://www.toughradius.net/zh/) | 面向使用者的中文手册 |

**文档效力：** 代码与配置是实现事实；用户明确确认的业务规则是产品约束；架构基线负责标注完成状态；协议手册负责定义协议正确性。历史专项文档仅作为实现证据，不得覆盖当前基线。

## 快速开始

### 环境要求
- Go 版本以 `go.mod` 为准。
- PostgreSQL（生产推荐）或 SQLite（轻量部署/开发）。
- Node.js 与 npm（需要重新构建管理前端时）。

### 从源码构建

```bash
git clone https://github.com/fanchaoping37/toughradius.git
cd toughradius

cd web
npm install
npm run build
cd ..

go build -o toughradius main.go
```

### 初始化与启动

```bash
cp toughradius.yml toughradius.prod.yml
# 按生产环境修改数据库、管理 JWT 密钥及其他必需配置
./toughradius -initdb -c toughradius.prod.yml
./toughradius -c toughradius.prod.yml
```

管理界面默认端口为 TCP 1816。首次启动管理员口令由系统生成并写入工作目录下的 `private/admin-bootstrap-password`；也可在首次启动前设置 `TOUGHRADIUS_ADMIN_PASSWORD`。生产环境必须设置强随机 `web.secret` / `TOUGHRADIUS_WEB_SECRET`，并按部署手册配置托管密钥主密钥。

> 具体端口、配置项、部署方式和首次业务开通步骤，以[客户部署与操作手册](docs/CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md)为准。

## 开发约定

- 只在 `develop` 分支开展后续开发。
- 开发前先阅读架构基线、协议手册和对应模块代码。
- 每个需求必须映射到 `TR-Fxxx` 功能编号；超出当前范围先更新功能清单。
- 协议改动引用 RFC / IANA / 厂商正式资料，并提供自动化验收覆盖。
- 代码变更按项目质量门禁执行构建、测试、lint；前端变更还需构建前端。
- 每次完成开发都要更新架构基线和中文路线图；不得保留相互冲突的旧状态。

## 许可证

项目主体使用 [MIT License](LICENSE)。`share/` 中源自 FreeRADIUS 的 RADIUS 字典遵循其对应的 CC BY 4.0 声明，详见 [share/LICENSE](share/LICENSE)。
