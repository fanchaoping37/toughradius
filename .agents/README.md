# ToughRADIUS Agent 技能库（.agents/skills）

本目录存放可复用的开发标准作业流程（SOP）。每个技能位于 `.agents/skills/<name>/SKILL.md`，描述一类任务从上下文检索、实现、验证到交付的流程。

## 一、与权威规范的关系

| 文档 | 职责 |
|---|---|
| [`AGENT.md`](../AGENT.md) | Agent 开发总规范、安全护栏与质量门禁 |
| [架构与开发基线](../docs/ARCHITECTURE-BASELINE.md) | 当前架构、实现状态和验收状态 |
| [协议规范与业务流程手册](../docs/PROTOCOL-SPEC.md) | 协议标准、业务时序与 FreeRADIUS 对照 |
| [功能清单](../docs/feature-checklist.md) | 唯一产品范围基线与 `TR-F` 功能编号 |
| [中文开发路线图](../docs/roadmap.zh.md) | 里程碑、优先级与开发任务队列 |
| [技能 SOP](skills/) | 具体任务的执行步骤 |

发生冲突时，遵循 `AGENT.md`、架构基线、协议手册、功能清单及用户明确确认的业务规则；技能 SOP 不得自行扩大产品范围。

## 二、所有技能共享的前置约束

1. **先检索再实现**：定位当前源码、调用链、配置、数据模型、前端和测试，不凭旧文档猜测。
2. **锚定功能编号**：任务必须关联 `TR-Fxxx`；无匹配编号时先更新功能清单。
3. **最小闭环**：一次只交付可独立审查、回滚和验收的 MVP。
4. **质量门禁**：后端执行 `gofmt`、`go build ./...`、`go test ./...`、`golangci-lint run`（v2.12.2）；前端改动执行 `cd web && npm run build`；工作流改动检查 Workflow Lint。
5. **数据库双兼容**：Schema 变更同时兼容 PostgreSQL 与 SQLite。
6. **Pull Request 交付**：遵守 `develop` 分支策略与仓库保护规则，不直接推送受保护分支。
7. **协议合规**：协议改动引用 `docs/rfcs/` 中对应 RFC / IANA 资料；厂商协议绑定 Vendor / Model / Version / Profile。
8. **CI 验收测试**：协议和端到端改动必须有 CI 可执行验收用例，优先放在 `test/integration/`。
9. **上游依赖**：`layeh.com/radius` 通过 `go.mod` replace 使用 `github.com/talkincode/radius` fork；重要上游修复按对应 SOP 评估。

## 三、技能索引

| 技能 | 适用场景 | 关联编号 |
|---|---|---|
| [release-version](skills/release-version/SKILL.md) | 发布审查、版本级别判断与 tag 创建 | TR-F022 / 发布运维 |
| [add-radius-vendor](skills/add-radius-vendor/SKILL.md) | 新增厂商 VSA 解析器或响应增强器 | TR-F005 |
| [add-eap-method](skills/add-eap-method/SKILL.md) | 新增 EAP 认证方法 | TR-F004 |
| [add-adminapi-endpoint](skills/add-adminapi-endpoint/SKILL.md) | 新增管理 REST API | TR-F012 |
| [add-react-admin-resource](skills/add-react-admin-resource/SKILL.md) | 新增管理前端资源或页面 | TR-F013 |
| [add-config-schema](skills/add-config-schema/SKILL.md) | 新增动态配置项 | TR-F014 |
| [add-acceptance-test](skills/add-acceptance-test/SKILL.md) | 新增 CI 自动化验收 / 集成测试 | TR-F022 |
| [sync-upstream-radius](skills/sync-upstream-radius/SKILL.md) | 跟踪或同步上游 RADIUS 库 | TR-F021 / TR-F022 |
| [reference-rfc](skills/reference-rfc/SKILL.md) | 检索与引用国际标准协议 | TR-F021 |
| [align-feature-checklist](skills/align-feature-checklist/SKILL.md) | 需求范围对齐与功能清单维护 | 全部 |
| [write-go-tests](skills/write-go-tests/SKILL.md) | Go 单元测试与集成测试 | TR-F022 |
| [document-go-apis](skills/document-go-apis/SKILL.md) | Go 标准库风格 API 文档和注释 | TR-F024 |

## 四、标准开发流程

1. 读取 `AGENT.md`、本文件、架构基线、协议手册、功能清单和中文路线图。
2. 从路线图选择优先级最高、未勾选且无阻塞的子任务。
3. 选择匹配的技能 SOP，检索现有代码、配置、模型和测试。
4. 实现最小闭环，并按任务范围补充单元 / 集成测试。
5. 执行对应质量门禁，记录真实结果和未验收风险。
6. 创建 Pull Request，填写功能编号、里程碑、协议依据、验收结果和剩余风险。
7. 合并后更新架构基线、中文路线图和必要的功能清单。

Agent 由维护者在自己的主机和执行环境中运行；本仓库的技能文件提供知识与护栏，不代表 CI 会自动执行 Agent。

## 五、发布审查

准备发版或决定是否创建 tag 时，使用 [`release-version`](skills/release-version/SKILL.md)。该 SOP 会核对最近 tag 之后的已合并 PR / commit，并给出不发布、补丁、小版本或大版本的判断。只有满足发布门禁后，才在确认的提交上创建 annotated tag。

推送 `v*` tag 会触发仓库配置的发布与镜像工作流。发布前必须确认 Docker Hub / GHCR 对应凭据具备写权限，并检查工作流结果；不要重复创建错误版本 tag 来绕过发布失败。

## 六、工具链与本地集成测试

工具链版本以当前 CI 和 `go.mod` 为准。当前 Agent 门禁使用 Go（CGO 关闭）、Node.js、golangci-lint v2.12.2。

涉及真实 PostgreSQL 或 OpenLDAP 的集成测试，可使用：

```bash
make test-integration-pg
```

该命令通过 `docker-compose.test.yml` 启动 PostgreSQL 与 OpenLDAP 依赖，运行 `//go:build integration` 测试后清理容器。

## 七、上游 RADIUS 库跟踪

核心库 `layeh.com/radius` 经 `go.mod` replace 指向 `github.com/talkincode/radius`。目前通过 [`sync-upstream-radius`](skills/sync-upstream-radius/SKILL.md) 定期人工评估上游安全与协议修复；是否同步必须基于差异审查，不得盲目升级。
