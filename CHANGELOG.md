# Changelog

## 0.2.4 (2026-11-08)

目标版本 **0.2.4**（全部非破坏）。

### Breaking

无（本版全部为非破坏改动）：成功路径的返回结构仍为 `{ registered, skipped }`，错误码与文案原样透传，
`start()` 的门面调用顺序（`setRbac` → 注册 → `setExemptRoles` → `setDenyWriteRoles` → `setUnconfiguredPolicy`）均未变。

### Changed

- **`start()` 注册阶段优先单次 `registerBatch`**：宿主批量本身原子（构造期先校验，任一失败零副作用），
  一次注册全部待注入 schema；位置仍在 `setRbac` 之后、其余三个清单门面之前。
- **失败按整份 `attempted` 清单补偿**：批量或逐条注册抛错后，对本次尝试的**全部**名字重放 `unregister`
  （未知 schema 幂等成功），不再默认留下半配置。
- **注册失败透传宿主原错误**：补偿干净时**直接透传宿主原错误对象**（`code`、`message`、对象同一性都不变）；
  只有补偿后仍有残留时，才在原错误对象上附加 `attempted`（本次尝试清单）与 `registered`（补偿后残留清单），
  主错误码与文案不动。
- **构造期门面校验放宽**：有 `register` 或 `registerBatch` 之一即可创建，不再强制逐条 `register`。
- **旧宿主自动降级**：宿主没有 `registerBatch` 时回落逐条 `register`，并按同一 `attempted` 清单补偿，
  调用方式与行为不变。

### Added（注册失败取证与补偿用例）

- node：T11（旧宿主逐条残留取证：原错误 + `attempted`/`registered`）、T13（批量顺序/清单）、
  T14（批量失败零残留 + 原错误对象原样透传 + 幂等重放）、T15（补偿失败如实附加残留）、T16（仅 `registerBatch` 可创建）；py 同名用例逐项对应。
- 取证输出（一次性脚本，已删除）：旧逐条实现残留 `["RbacRole"]` 且 `unregister` 调用 0 次；
  新实现残留 `[]` 且整份清单被补偿。

## 0.2.3

### Breaking（start() 固定序列：策略最先；reload() 不再先清空策略）

- **`start()` 门面顺序调整**：`setRbac(policy)` 由最后一步移到**第一步**。四步门面中只有它会因策略内容非法在
  core 解析期抛错（core 先解析、成功才替换，失败保留旧策略）；置前置 ⇒ 失败时 schema 注册与其余三项零执行，
  不留半配置。新序列：校验 → `setRbac` → 注册 `schemas` → `setExemptRoles` → `setDenyWriteRoles` → `setUnconfiguredPolicy`。
- **`reload()` 禁止先 `setRbac(null)`**：旧实现先清空再重设，策略解析失败时会出现「空策略 = 鉴权放开」窗口（安全缺陷）。
  现直接重跑 `start()`，失败时旧策略原样保留、鉴权不放开。
- node / py 两端逐位一致；`spec/00-protocol.md`、`conformance/cases.json`、`README.md` / `README.en.md`、
  `conformance/README.md` 同步改为新序列。

### Fixed（`read: []` 语义对齐宿主 core + 参考定义改 `read: null`）

- 宿主 core 已将 `Some([])` 与 `None` 严格区分：`read: []` = 显式拒读（仅 internal / 豁免直通），
  未配置才走 `unconfiguredPolicy`（缺省 open）。`spec/00-protocol.md` 原写「`read: []` 等价未配置、默认仍可读」已修正。
- **参考定义 `RbacRole` / `RbacGrant` 的 `read: []` 改为 `read: null`**（含 `RbacGrant.relations.roleDef.read`）：
  本意是「读不限制」，旧值在新 core 下会变成「管理面表只允许 internal 读」，属行为回归。
  `write: []` 保留 —— 本意就是**显式拒写**（管理面行只由 internal 管理流程写入）。
- 新增真实宿主语义测试 `node/test/native-read.test.js`（`STORE_NATIVE=1` opt-in，需 MongoDB + 可解析 nodejs-store）：
  `policy.start()` 注册参考 schema 后，普通角色可读两表；对照 `read: []` 仍被拒。
  py 侧补结构断言 `test_reference_schema_read_is_unconfigured`。

### Added

- `node/test/policy.test.js` T11：策略解析失败 ⇒ 只有 `setRbac` 一次调用，schema 零注册（失败零副作用）；
  T12：reload 失败时首个调用是新策略而非 `null`。
- `py/tests/test_policy.py` 对应 T11 / T12（含 `registered_schemas == []` 断言）。
- `conformance` reload 用例由「首调用」断言改为**完整四步序列**断言（node / py）。
