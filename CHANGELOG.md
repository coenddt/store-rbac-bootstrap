# Changelog

## Unreleased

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

### Added（schema 注册失败可恢复信息）

- **`start()` 的 schema 注册循环加失败包装（node / py 两端）**：宿主无 `unregister`，注册非原子，
  中途失败时前面已注册的表会留在宿主里。现在抛出的错误带 `code = 'SCHEMA_REGISTER_FAILED'`（node）
  与「已注册: [...]」清单（两端消息一致），调用方可据清单清理或重建，不再只看到一句原始错误。
  py 端以 `ValueError` 包装并 `raise ... from e` 保留原始 cause。
- 新增用例：node `policy.test.js` T11（已注册清单 + 错误码）、`capability.test.js` C21；py 对应
  `test_schema_register_partial_failure_reports_registered`。

### Added

- `node/test/policy.test.js` T11：策略解析失败 ⇒ 只有 `setRbac` 一次调用，schema 零注册（失败零副作用）；
  T12：reload 失败时首个调用是新策略而非 `null`。
- `py/tests/test_policy.py` 对应 T11 / T12（含 `registered_schemas == []` 断言）。
- `conformance` reload 用例由「首调用」断言改为**完整四步序列**断言（node / py）。
