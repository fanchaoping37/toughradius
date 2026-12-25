# Agent 开发指南

> 本章是贡献者快速导读。项目级权威规则见仓库根目录 [`AGENT.md`](https://github.com/fanchaoping37/toughradius/blob/develop/AGENT.md)，技能索引见 [`.agents/README.md`](https://github.com/fanchaoping37/toughradius/blob/develop/.agents/README.md)。

## 产品范围基线

所有开发必须锚定 [功能清单](https://github.com/fanchaoping37/toughradius/blob/develop/docs/feature-checklist.md) 中的 `TR-Fxxx` 编号；当前架构状态以 [架构基线](https://github.com/fanchaoping37/toughradius/blob/develop/docs/ARCHITECTURE-BASELINE.md) 为准，协议行为以 [协议规范与业务流程手册](https://github.com/fanchaoping37/toughradius/blob/develop/docs/PROTOCOL-SPEC.md) 为准。

**商业版范围已包含：** RADIUS 认证与计费、会话增量扣费、套餐 / 订单 / 支付 / 退款 / 账本 / 账期 / 发票 / 信用控制、上游代理、CoA / Disconnect、独立 Auth Portal（Portal V2/NAS 上网认证）与 Self-Service Portal（用户系统认证 API / 自助服务）、运维与 Secret 生命周期、私有化租户管理。通用 ERP / 企业总账、通用 CRM / 工单、公有云 SaaS 托管、独立访客营销 Portal 和替代 NAS 的 DHCP / DNS 引流仍属于非目标或外部边界。具体以功能清单当前版本为准。

## 路线图与技能库

- [中文开发路线图](https://github.com/fanchaoping37/toughradius/blob/develop/docs/roadmap.zh.md)：唯一维护的里程碑和任务队列。
- [功能清单](https://github.com/fanchaoping37/toughradius/blob/develop/docs/feature-checklist.md)：唯一产品范围与功能编号。
- [Agent 技能库](https://github.com/fanchaoping37/toughradius/tree/develop/.agents/skills)：按任务类型提供可复用 SOP。
- [Agent 技能库说明](https://github.com/fanchaoping37/toughradius/blob/develop/.agents/README.md)：开发流程、质量门禁与技能索引。

`docs/roadmap.md` 与 `docs/feature-checklist.en.md` 仅为历史路径兼容入口，不再维护第二套状态副本。

## 开发准则

1. 开始前先读架构基线、协议手册、功能清单和中文路线图。
2. 检索当前源码、配置、数据模型、管理 API、前端与相关测试，追踪完整请求链路。
3. 需求必须关联 `TR-Fxxx`；超出当前范围时先修订功能清单。
4. 优先扩展现有服务与插件接口，交付最小、可审查、可回滚的闭环。
5. 协议改动引用 RFC / IANA / 厂商正式资料；厂商私有行为必须标明型号、版本与证据等级。
6. 后端执行 `gofmt`、`go build ./...`、`go test ./...`、`golangci-lint run`；前端改动执行 `cd web && npm run build`；工作流改动检查 Workflow Lint。
7. 数据库变更同时兼容 PostgreSQL 与 SQLite；敏感值不得硬编码或写入日志。
8. 通过 Pull Request 交付，说明功能编号、协议依据、数据库 / 配置影响、验证结果和剩余风险。
9. 每次完成后更新架构基线、中文路线图和必要的功能清单；未执行的设备 / 商户 / 部署验收必须标为待验收。

## 验收原则

代码、接口、数据库表或静态构建通过，均不能单独证明业务闭环或生产就绪。真实 NAS / 运营商 AAA / 支付商户互通、并发压测、多实例、生产迁移、备份恢复、License / Webhook 部署和正式等保测评，必须有独立证据后才能标记完成。
