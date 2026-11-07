"""policy 用例（与 02 node/test/policy.test.js 的 T1–T10 逐场景对拍）。"""
import asyncio
import json

import pytest

from store_rbac_bootstrap import policy
from mock_store import MockStore


def run(coro):
    return asyncio.run(coro)


def make_source(cfg):
    async def source():
        return cfg
    return source


def test_T1_full_config_strict_order():
    store = MockStore()
    cfg = {
        "policy": {"mode": "overlay", "roles": {}, "grants": []},
        "exemptRoles": ["a"],
        "denyWriteRoles": ["g"],
        "unconfiguredPolicy": "closed",
    }
    handle = policy.create(store, make_source(cfg))
    run(handle.start())
    assert store.calls == [
        ("set_rbac", cfg["policy"]),
        ("set_exempt_roles", ["a"]),
        ("set_deny_write_roles", ["g"]),
        ("set_unconfigured_policy", "closed"),
    ]


def test_T2_empty_config_defaults():
    store = MockStore()
    handle = policy.create(store, make_source({}))
    run(handle.start())
    assert store.calls == [
        ("set_rbac", None),
        ("set_exempt_roles", []),
        ("set_deny_write_roles", []),
        ("set_unconfigured_policy", "open"),
    ]


def test_T3_unknown_top_key_no_facade_call():
    store = MockStore()
    handle = policy.create(store, make_source({"foo": 1}))
    with pytest.raises(ValueError, match="foo"):
        run(handle.start())
    assert store.calls == []


def test_T4_bad_unconfigured_policy_no_facade_call():
    store = MockStore()
    handle = policy.create(store, make_source({"unconfiguredPolicy": "x"}))
    with pytest.raises(ValueError, match="unconfiguredPolicy"):
        run(handle.start())
    assert store.calls == []


def test_T5_bad_exempt_roles_no_facade_call():
    store = MockStore()
    handle = policy.create(store, make_source({"exemptRoles": "a"}))
    with pytest.raises(ValueError, match="exemptRoles"):
        run(handle.start())
    assert store.calls == []


def test_T6_source_error_propagates_no_facade_call():
    store = MockStore()

    async def boom():
        raise RuntimeError("boom")

    handle = policy.create(store, boom)
    with pytest.raises(RuntimeError, match="boom"):
        run(handle.start())
    assert store.calls == []


def test_T7_policy_file(tmp_path):
    p = tmp_path / "cfg.json"
    p.write_text(json.dumps({"exemptRoles": ["x"]}), encoding="utf-8")
    store = MockStore()
    handle = policy.create(store, policy.file(str(p)))
    run(handle.start())
    assert store.calls == [
        ("set_rbac", None),
        ("set_exempt_roles", ["x"]),
        ("set_deny_write_roles", []),
        ("set_unconfigured_policy", "open"),
    ]
    with pytest.raises(Exception):
        run(policy.file(str(p) + ".nope")())


def test_T8_reload_does_not_clear_first():
    store = MockStore()
    handle = policy.create(store, make_source({"exemptRoles": ["a"]}))
    run(handle.start())
    before = len(store.calls)                    # 4
    run(handle.reload())
    assert [tuple(c) for c in store.calls[before:]] == [
        ("set_rbac", None),
        ("set_exempt_roles", ["a"]),
        ("set_deny_write_roles", []),
        ("set_unconfigured_policy", "open"),
    ], "reload 只重跑 start 四步，不得出现额外的 set_rbac(None) 清除"


def test_T9_missing_facade_raises():
    class S:                                     # 缺 set_deny_write_roles
        def set_rbac(self, v):
            pass

        def set_exempt_roles(self, v):
            pass

        def set_unconfigured_policy(self, v):
            pass

    with pytest.raises(ValueError, match="set_deny_write_roles"):
        policy.create(S(), make_source({}))


def test_T10_source_not_callable_raises():
    with pytest.raises(ValueError, match="source"):
        policy.create(MockStore(), 123)


def test_T11_policy_parse_error_has_no_side_effects():
    """策略解析失败 ⇒ 后续门面与 schema 注册全部未执行（start 失败零副作用）。"""
    store = MockStore()
    def boom(v):
        store.calls.append(("set_rbac", v))
        raise RuntimeError("RBAC 策略非法")
    store.set_rbac = boom
    handle = policy.create(store, make_source({
        "policy": {"mode": "bogus"}, "exemptRoles": ["a"], "denyWriteRoles": ["g"],
    }))
    with pytest.raises(RuntimeError, match="策略非法"):
        run(handle.start())
    assert store.calls == [("set_rbac", {"mode": "bogus"})]
    assert store.registered_schemas == []


def test_T12_reload_does_not_clear_before_failing():
    """reload 失败时不得先 set_rbac(None)：首个调用必须是新策略（旧策略由 core 保留）。"""
    store = MockStore()
    handle = policy.create(store, make_source({"policy": {"mode": "bogus"}, "exemptRoles": ["a"]}))
    def boom(v):
        store.calls.append(("set_rbac", v))
        raise RuntimeError("RBAC 策略非法")
    store.set_rbac = boom
    with pytest.raises(RuntimeError, match="策略非法"):
        run(handle.reload())
    assert store.calls == [("set_rbac", {"mode": "bogus"})]


def test_reference_schema_read_is_unconfigured():
    """参考定义：read 未配置（None）= 不限制（走 unconfigured_policy 缺省 open）；
    write 空名单 = 显式拒写；关系读同样未配置。"""
    from store_rbac_bootstrap import schemas
    defs = {d["name"]: d for d in schemas()}
    for name in ("RbacRole", "RbacGrant"):
        assert defs[name]["read"] is None
        assert defs[name]["write"] == []
    assert defs["RbacGrant"]["relations"]["roleDef"]["read"] is None


def test_schema_register_partial_failure_reports_registered():
    """旧宿主（无 register_batch/unregister）：注册非原子，失败时整份清单如实报残留。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore()
    handle = policy.create(
        store,
        make_source({"policy": {"mode": "overlay", "roles": {}, "grants": []}}),
        ref_schemas(),
    )
    original = store.register
    state = {"n": 0}

    def register(defn):
        state["n"] += 1
        if state["n"] == 2:
            raise RuntimeError("注入失败")
        original(defn)

    store.register = register
    with pytest.raises(ValueError, match=r"残留: \[RbacRole, RbacGrant\]"):
        run(handle.start())
    assert store.has("RbacRole") and not store.has("RbacGrant")


def test_schema_register_batch_atomic_and_order():
    """新宿主：单次 register_batch 原子注册，位于策略之后、后续门面之前。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore(batch=True, unregister=True)
    handle = policy.create(
        store,
        make_source({"policy": {"mode": "overlay", "roles": {}, "grants": []}}),
        ref_schemas(),
    )
    result = run(handle.start())
    assert result["registered"] == ["RbacRole", "RbacGrant"]
    assert result["skipped"] == []
    names = [c[0] for c in store.calls]
    assert names.index("set_rbac") < names.index("register_batch") < names.index("set_exempt_roles")
    assert store.has("RbacRole") and store.has("RbacGrant")


def test_schema_register_batch_failure_rolls_back_and_replays():
    """批量失败：整份清单补偿后零残留，同一 store 可直接幂等重放成功。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore(batch=True, unregister=True, fail_batch=True)
    handle = policy.create(
        store,
        make_source({"policy": {"mode": "overlay", "roles": {}, "grants": []}}),
        ref_schemas(),
    )
    with pytest.raises(ValueError) as ei:
        run(handle.start())
    err = ei.value
    assert err.code == "SCHEMA_REGISTER_FAILED"
    assert err.attempted == ["RbacRole", "RbacGrant"]
    assert err.registered == []
    assert "残留: []" in str(err)
    assert [c[1] for c in store.calls if c[0] == "unregister"] == ["RbacRole", "RbacGrant"]
    assert not store.has("RbacRole") and not store.has("RbacGrant")

    store.unregister("RbacRole")                      # 未知 schema 幂等成功
    result = run(handle.start())
    assert result["registered"] == ["RbacRole", "RbacGrant"]
    assert store.has("RbacRole") and store.has("RbacGrant")


def test_schema_register_rollback_failure_reports_residual():
    """补偿失败不伪装成功：残留清单如实返回。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore(batch=True, unregister=True, fail_batch=True, fail_unregister=True)
    handle = policy.create(
        store,
        make_source({"policy": {"mode": "overlay", "roles": {}, "grants": []}}),
        ref_schemas(),
    )
    with pytest.raises(ValueError, match=r"残留: \[RbacRole, RbacGrant\]") as ei:
        run(handle.start())
    assert ei.value.registered == ["RbacRole", "RbacGrant"]


def test_create_accepts_batch_only_store():
    """构造期放宽：宿主只提供 register_batch 也可创建。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore(batch=True)
    store.register = None
    assert policy.create(store, make_source({}), ref_schemas()) is not None
