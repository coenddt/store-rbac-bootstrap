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
    with pytest.raises(RuntimeError, match="注入失败") as ei:
        run(handle.start())
    err = ei.value
    # 补偿不可能（旧宿主无 unregister）：原错误原样上抛，只附加残留 / 尝试清单
    assert not hasattr(err, "code"), "不得把错误改包成 SCHEMA_REGISTER_FAILED"
    assert err.registered == ["RbacRole", "RbacGrant"]
    assert err.attempted == ["RbacRole", "RbacGrant"]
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
    """批量失败：整份清单补偿后零残留，原错误原样透传，同一 store 可幂等重放成功。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    host_err = RuntimeError("宿主原文案")
    host_err.code = "HOST_REG_X"
    store = MockStore(batch=True, unregister=True, fail_batch=host_err)
    handle = policy.create(
        store,
        make_source({"policy": {"mode": "overlay", "roles": {}, "grants": []}}),
        ref_schemas(),
    )
    with pytest.raises(RuntimeError) as ei:
        run(handle.start())
    err = ei.value
    assert err is host_err, "补偿成功必须原样透传宿主错误对象"
    assert err.code == "HOST_REG_X"                   # 主错误码保持宿主原值
    assert str(err) == "宿主原文案"                     # 主错误文案保持宿主原值
    assert not hasattr(err, "registered") and not hasattr(err, "attempted")
    assert [c[1] for c in store.calls if c[0] == "unregister"] == ["RbacRole", "RbacGrant"]
    assert not store.has("RbacRole") and not store.has("RbacGrant")

    store.unregister("RbacRole")                      # 未知 schema 幂等成功
    result = run(handle.start())
    assert result["registered"] == ["RbacRole", "RbacGrant"]
    assert store.has("RbacRole") and store.has("RbacGrant")


def test_schema_register_rollback_failure_reports_residual():
    """补偿失败：原错误上如实附加残留清单，不改写码值与文案。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore(batch=True, unregister=True, fail_batch=True, fail_unregister=True)
    handle = policy.create(
        store,
        make_source({"policy": {"mode": "overlay", "roles": {}, "grants": []}}),
        ref_schemas(),
    )
    with pytest.raises(RuntimeError, match="注入失败") as ei:
        run(handle.start())
    err = ei.value
    assert not hasattr(err, "code")
    assert err.registered == ["RbacRole", "RbacGrant"]
    assert err.attempted == ["RbacRole", "RbacGrant"]


def test_create_accepts_batch_only_store():
    """构造期放宽：宿主只提供 register_batch 也可创建。"""
    from store_rbac_bootstrap import schemas as ref_schemas

    store = MockStore(batch=True)
    store.register = None
    assert policy.create(store, make_source({}), ref_schemas()) is not None


# ── 策略源 ②：url() 的超时与 scheme 契约（缺陷回归） ─────────────────────

def test_policy_url_rejects_unbounded_or_invalid_timeout():
    """0 / 负数 / 非数值即无超时，必须显式拒绝，不得静默退回。"""
    for bad in (0, -1, -0.5, True, "30000"):
        with pytest.raises(TypeError):
            policy.url("http://127.0.0.1:1/policy", timeout_ms=bad)


def test_policy_url_rejects_non_http_scheme():
    """file:// 等非 HTTP 传输面必须构建期拒绝（bandit B310 的真缺陷面）。"""
    with pytest.raises(ValueError, match="http/https"):
        policy.url("file:///etc/passwd")


def test_policy_url_passes_timeout_to_urlopen(monkeypatch):
    """超时必须真正落到 urlopen（毫秒→秒），缺省 30s。"""
    seen = {}

    class _Resp:
        status = 200

        def read(self):
            return b'{"ok": true}'

        def __enter__(self):
            return self

        def __exit__(self, *exc):
            return False

    def _fake_urlopen(req, timeout=None):
        seen["timeout"] = timeout
        return _Resp()

    monkeypatch.setattr("urllib.request.urlopen", _fake_urlopen)

    assert asyncio.run(policy.url("http://127.0.0.1:1/p")()) == {"ok": True}
    assert seen["timeout"] == 30.0

    assert asyncio.run(policy.url("http://127.0.0.1:1/p", timeout_ms=2500)()) == {"ok": True}
    assert seen["timeout"] == 2.5
