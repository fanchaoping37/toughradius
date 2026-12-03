# 文档地图

> 本页是 ToughRADIUS 中文文档总入口。仓库工程文档以中文为主维护；mdBook 站点继续保留中英文镜像，RFC 原文、协议字段、代码符号和配置键保留标准原文。

## 一、先读这四份权威文档

| 顺序 | 文档 | 唯一职责 |
|---|---|---|
| 1 | [架构与开发基线](https://github.com/fanchaoping37/toughradius/blob/develop/docs/ARCHITECTURE-BASELINE.md) | 当前产品边界、架构决策、模块状态、已完成 / 未完成事项、验收状态和变更记录 |
| 2 | [协议规范与业务流程手册](https://github.com/fanchaoping37/toughradius/blob/develop/docs/PROTOCOL-SPEC.md) | RADIUS / CoA / Portal 协议、字段语义、业务时序、安全规则、FreeRADIUS 3.2.x 对照和偏差清单 |
| 3 | [功能清单](https://github.com/fanchaoping37/toughradius/blob/develop/docs/feature-checklist.md) | 产品范围、功能编号和验收边界 |
| 4 | [中文开发路线图](https://github.com/fanchaoping37/toughradius/blob/develop/docs/roadmap.zh.md) | 里程碑、开发顺序、待办任务和交付证据 |

> **效力规则：** 代码、配置和数据模型反映当前实现事实；用户明确确认的业务规则是产品约束；架构基线决定完成状态；协议手册决定协议正确性。历史专项文档不能覆盖当前基线。

## 二、面向开发者的项目文档

| 文档 | 用途 |
|---|---|
| [项目架构与业务流转说明](https://github.com/fanchaoping37/toughradius/blob/develop/docs/PROJECT-GUIDE.md) | 分层架构、认证 / 计费 / CoA / Portal 请求链路、源码阅读路线 |
| [Agent 开发规范](https://github.com/fanchaoping37/toughradius/blob/develop/AGENT.md) | AI Agent 开发护栏、质量门禁、GitHub 协作和文档维护规则（权威） |
| [Agent 技能库说明](https://github.com/fanchaoping37/toughradius/blob/develop/.agents/README.md) | 技能 SOP 索引、开发流程和工具链 |
| [Vendor VSA 缺口基线](https://github.com/fanchaoping37/toughradius/blob/develop/docs/vendor-vsa-gap-baseline.md) | 厂商 VSA 字典、解析器与响应增强器的专项差距清单 |

## 三、面向部署与对接人员的文档

| 文档 | 用途 |
|---|---|
| [商业版客户部署与操作手册](https://github.com/fanchaoping37/toughradius/blob/develop/docs/CUSTOMER-DEPLOYMENT-AND-OPS-MANUAL.md) | 安装、端口、配置、首次初始化、业务开通、管理后台、备份升级和排障 |
| [Portal V2 与用户 Portal Web 对接指南](https://github.com/fanchaoping37/toughradius/blob/develop/docs/portal-v2-integration.md) | Portal V2 UDP 50100 / NAS UDP 2000、MAC_QUERY、双入口和多 NAS 页面映射 |
| [代拨网关对接契约](https://github.com/fanchaoping37/toughradius/blob/develop/docs/dial-gateway-integration.md) | 外部代拨网关 / 上游运营商 AAA 的 RADIUS、PAP、Accounting 和 CoA 对接 |
| [等保技术措施说明](https://github.com/fanchaoping37/toughradius/blob/develop/docs/compliance/README.md) | 等保 2.0 技术措施对应说明模板，不是正式测评报告 |
| [等保证据框架](https://github.com/fanchaoping37/toughradius/blob/develop/docs/compliance/EVIDENCE-FRAMEWORK.md) | 取证项目、证据路径和复核状态工作表 |

## 四、mdBook 中文使用手册

| 章节 | 内容 |
|---|---|
| [概述](./overview.md) | 产品定位、核心能力与服务模型 |
| [核心术语与概念](./concepts.md) | AAA 术语、认证请求流转与密码协议 |
| [快速开始](./quickstart.md) | 安装、初始化、首个用户与调试 |
| [厂商对接指南](./vendor-guide.md) | MikroTik、华为、Cisco、H3C、中兴、爱快等设备对接 |
| [Portal / Hotspot 对接边界](./portal-hotspot-boundary.md) | 托管用户 Portal 页面、NAS 职责、双入口与多 NAS 映射 |
| [场景实战手册](./cookbook.md) | PPPoE / Hotspot / CoA、华为 BRAS 套餐与厂商差异 |
| [管理系统用户手册](./admin-manual.md) | 管理控制台各页面说明 |
| [运维指南](./ops-guide.md) | 配置、证书、监控、备份和命令行工具 |
| [LDAP / AD 认证后端](./auth-ldap.md) | LDAP Bind、PAP 族边界、TLS 和错误指标 |
| [常见问题解答](./faq.md) | 常见配置与故障排查 |
| [协议与 RFC 索引](./rfc-index.md) | 协议标准与代码实现的对应关系 |
| [安全策略](./security-policy.md) | 安全公告与升级指引 |
| [Agent 开发指南](./agent-guide.md) | 开发流程摘要与质量门禁 |
| [文档地图](./documentation-map.md) | 当前页面 |
| [mdBook 与 GitBook 并存](./gitbook-coexistence.md) | 文档单一事实来源与发布关系 |

## 五、历史资料与归档证据

以下文件保留用于追溯早期实现和决策，不再承担当前架构或产品状态的定义职责：

- [FreeRADIUS 早期对比说明](https://github.com/fanchaoping37/toughradius/blob/develop/docs/freeradius-comparison.md)：已收敛为当前协议手册的入口说明，旧分支对比结论不再有效。
- [第三批二开记录](https://github.com/fanchaoping37/toughradius/blob/develop/docs/campus-aaa-second-dev.md)：历史实现记录。
- [第四批二开记录](https://github.com/fanchaoping37/toughradius/blob/develop/docs/campus-aaa-fourth-dev.md)：历史实现记录，部分产品边界已被后续决策修订。
- [RFC 原文目录](https://github.com/fanchaoping37/toughradius/blob/develop/docs/rfcs/README.md)：协议标准原文归档；实现结论仍以协议手册和当前源码为准。

## 六、仓库首页与在线站点

- [项目首页 README](https://github.com/fanchaoping37/toughradius/blob/develop/README.md)
- [中文在线手册](https://www.toughradius.net/)
- [GitHub develop 分支](https://github.com/fanchaoping37/toughradius/tree/develop)

## 七、文档维护约定

1. 不新建第二份架构基线、协议手册、功能清单或路线图。
2. 新的架构状态只更新 `docs/ARCHITECTURE-BASELINE.md`；新的协议行为只更新 `docs/PROTOCOL-SPEC.md`。
3. 新增功能先登记 `TR-Fxxx)，再排入 `docs/roadmap.zh.md`。
4. 部署手册和设备对接契约可以独立存在，但不得自行声明与架构基线冲突的完成状态。
5. 每次代码交付后同步更新相关文档；未执行的测试、设备联调、商户联调或生产演练必须如实标为待验收。
