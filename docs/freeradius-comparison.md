# ToughRADIUS 与 FreeRADIUS 对照说明

> **本文件已合并收敛，不再作为独立功能对比基线。**
>
> 原文基于历史分支 `dev-freeradius-compare` 的早期代码快照，包含过期结论，例如“没有代理转发 / Realm 路由”“没有完整商业计费”“不支持 Portal 托管”等。相关能力已在后续 `develop` 迭代中发生变化，继续引用原表格会误导开发与选型。

## 当前唯一对照入口

- [协议规范与业务流程手册](./PROTOCOL-SPEC.md)：FreeRADIUS 3.2.x 的请求处理阶段、认证 / Accounting / Proxy / CoA 行为对照，以及 ToughRADIUS 当前协议实现和已知偏差。
- [架构与开发基线](./ARCHITECTURE-BASELINE.md)：ToughRADIUS 当前模块、功能状态、产品边界和未完成验收项。
- [中文开发路线图](./roadmap.zh.md)：后续开发计划。

## 对照原则

1. FreeRADIUS 是通用 RADIUS 协议引擎与模块平台；ToughRADIUS 是 Go 单体部署的 AAA 认证计费与运营管理产品。二者定位不同，不以模块数量简单判断优劣。
2. 协议行为按 RFC / IANA 和 FreeRADIUS 3.2.x 官方资料核验；FreeRADIUS 内部实现细节不是 RFC 强制要求。
3. 当前 ToughRADIUS 能力必须由 `develop` 源码、配置、数据模型、实际接线和测试证据确认。
4. 设计文档、端口常量、接口定义或历史分支实现都不能单独证明商业业务闭环或生产就绪。
5. 新增或修正对照结论时，直接更新 `PROTOCOL-SPEC.md` 对应章节与偏差清单，不在本文件复制维护第二套矩阵。

## 历史用途

原始对比内容仅作为早期选型和开发决策的历史记录保留在 Git 历史中。需要追溯当时判断时，可查看本文件之前的提交；当前开发不得依据旧表格安排任务。
