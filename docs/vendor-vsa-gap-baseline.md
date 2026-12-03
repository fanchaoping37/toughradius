# TR-F005 / M5.1 厂商 VSA 差距基线

> 本文是厂商 VSA 专项库存与待办说明，服务于功能编号 `TR-F005`。它不是整个产品的架构基线；当前功能完成状态以 [架构基线](./ARCHITECTURE-BASELINE.md) 和 [中文路线图](./roadmap.zh.md) 为准。
>
> 本表沿用早期盘点快照 `9882f79e` 的结果，记录 M5.2 请求解析器、M5.3 Aruba 响应增强器、M5.4 Cisco `cisco-avpair` 响应增强器及后续字典清理。若当前源码注册清单与本文不一致，以 `parsers/init.go`、`plugins/init.go` 和当前字典包为准。

## 1. 盘点范围与方法

盘点入口：

- `internal/radiusd/vendors/*`：厂商 VSA 字典包。
- `internal/radiusd/vendors/codes.go`：Vendor ID 常量。
- `internal/radiusd/plugins/vendorparsers/parsers/init.go`：请求侧解析器注册清单，**以注册为准**，不能只看文件是否存在。
- `internal/radiusd/plugins/init.go`：响应增强器注册清单。
- `share/dictionary` 与 `share/dictionary.*`：FreeRADIUS 字典来源。

## 2. 当前盘点快照

- 生成式厂商字典包：11 个（清理了无引用的 `f5`、`hillstone`、`pfSense`、`unix`）。
- 已注册请求解析器：`default + huawei + h3c + zte + radback + alcatel + aruba + juniper`。
- 已注册响应增强器：`default + huawei + h3c + zte + mikrotik + ikuai + aruba + cisco`。
- `share/dictionary` 包含 213 条 `$INCLUDE dictionary.*`；仓库内仅为实际使用的厂商保留字典包。需要时可从对应字典源重新生成。
- CI 使用 `scripts/check-vendor-dict-usage.sh` 检查厂商字典包是否至少有一个外部引用，避免无消费者的生成包重新进入仓库。

## 3. 为什么不是每个厂商都需要请求解析器

`vendorparsers.VendorRequest` 当前只承载 `MacAddr`、`Vlanid1`、`Vlanid2`。只有当厂商在**请求侧**用私有 VSA 编码 MAC / VLAN 时，专用 parser 才有价值；如果设备使用标准 `Calling-Station-Id`，`DefaultParser` 已能处理，增加专用 parser 只是重复逻辑。

响应增强器负责 Access-Accept 中的速率、VLAN、地址池或厂商 `avpair` 属性，是独立的按需工作项，不依赖请求解析器。

## 4. 厂商覆盖矩阵（盘点快照）

| 厂商包 | Vendor ID | Code 常量 | 请求解析器 | 响应增强器 | 字典来源 |
|---|---:|---|---|---|---|
| `alcatel` | 3041 | 有 | 有 | 缺失 | `share/dictionary.alcatel` |
| `aruba` | 14823 | 有 | 有 | 有 | `share/dictionary.aruba` |
| `cisco` | 9 | 有 | 缺失 | 有 | `share/dictionary.cisco` |
| `h3c` | 25506 | 有 | 有 | 有 | `share/dictionary.h3c` |
| `huawei` | 2011 | 有 | 有 | 有 | `share/dictionary.huawei` |
| `ikuai` | 10055 | 有 | 缺失 | 有 | 仓库内无独立字典文件 |
| `juniper` | 2636 | 有 | 有 | 缺失 | `share/dictionary.juniper` |
| `microsoft` | 311 | 有 | 缺失 | 缺失 | `share/dictionary.microsoft`（EAP MS-CHAPv2 使用） |
| `mikrotik` | 14988 | 有 | 缺失 | 有 | `share/dictionary.mikrotik` |
| `radback` | 2352 | 有 | 有 | 缺失 | 手工维护最小字典包（MAC / VLAN 两个访问器） |
| `zte` | 3902 | 有 | 有 | 有 | `share/dictionary.zte` |

清理移除的字典包：`f5`（3375）、`hillstone`（28557）、`pfSense`（13644）、`unix`（4）。已有的 `Code*` 常量按原代码情况保留；只有新增真实消费者时才重新生成包并接入。

## 5. 已交付批次

- **M5.2 请求侧解析器**：radback（MAC + VLAN，#449）、alcatel（MAC，#450）、aruba（VLAN，#451）、juniper（VoIP VLAN，#453）。
- **M5.3 Aruba 响应增强器**：注册 `accept-aruba`，并提供样例报文测试（#456）。
- **M5.4 Cisco 响应增强器**：`CiscoAcceptEnhancer` 输出 `Cisco-AVPair="ip:addr-pool=<pool>"`，从 `GetAddrPool` 读取地址池并追加多值属性；速率仍由 Cisco 设备侧策略承担（#543）。
- **字典清理**：删除 4 个无外部引用的生成包；将 radback 大型生成文件替换为只保留现有解析器所需访问器的最小实现；新增 CI 引用检查脚本。

## 6. 后续按需工作

M5.1–M5.4 的计划批次已交付。剩余工作不应为了矩阵对称而提前实现，按真实部署需求排期：

1. **响应增强器**：alcatel、juniper、radback 当前有请求 parser 但缺响应 enhancer；出现真实设备属性需求后再补。
2. **Microsoft 字典**：虽然没有独立 parser / enhancer，但 EAP MS-CHAPv2 处理器仍使用，不能按“没有 parser”清理。
3. **f5 / hillstone / pfSense**：字典包已清理；有明确设备需求时再从 `share/dictionary.*` 生成并同时提交消费者。
4. **请求 parser**：只有抓包或厂商资料证明请求侧使用私有 MAC / VLAN VSA 时才新增。
5. **MikroTik / iKuai**：已有响应增强器，若请求侧仍使用标准 `Calling-Station-Id`，不增加只做对称形式的 parser。

## 7. 单厂商交付验收

新增厂商支持必须包含：

- 对应请求 parser 和 / 或响应 enhancer，并在注册表中接线。
- 真实属性样例或可追溯的厂商字典依据。
- 样例驱动的解析 / 响应测试，覆盖缺失属性、错误 Vendor ID、空值和多值情况。
- `go test ./internal/radiusd/...` 与 golangci-lint（v2.12.2）通过。
- 更新功能清单、路线图与架构基线中的对应状态。

> **边界：** 不为追求“厂商列表齐全”而批量实现没有真实使用场景的 VSA。以可验证设备需求驱动，避免无消费者代码与错误的私有属性推断。
