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

### Added

- `node/test/policy.test.js` T11：策略解析失败 ⇒ 只有 `setRbac` 一次调用，schema 零注册（失败零副作用）；
  T12：reload 失败时首个调用是新策略而非 `null`。
- `py/tests/test_policy.py` 对应 T11 / T12（含 `registered_schemas == []` 断言）。
- `conformance` reload 用例由「首调用」断言改为**完整四步序列**断言（node / py）。
