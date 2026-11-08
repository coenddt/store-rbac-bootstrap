"""内存记录器：记录门面调用序列 [("set_rbac", v), ...]（snake_case 门面）；另记 schema 注入点 has/register。

关键字参数控制宿主能力（默认均无 = 旧宿主）：batch / unregister / fail_batch（只失败一次）/ fail_unregister。
"""


class MockStore:
    def __init__(self, *, batch=False, unregister=False, fail_batch=False, fail_unregister=False):
        self.calls = []                                     # [("set_rbac", v), ...]
        self.known_schemas = set()
        self.registered_schemas = []                        # 已注册的 schema 名（按序）
        self._batch_failures = 1 if fail_batch else 0
        self._batch_error = fail_batch if isinstance(fail_batch, BaseException) else RuntimeError("注入失败")
        self._fail_unregister = fail_unregister
        if unregister:
            self.unregister = self._unregister
        if batch:
            self.register_batch = self._register_batch

    def set_rbac(self, v):
        self.calls.append(("set_rbac", v))

    def set_exempt_roles(self, v):
        self.calls.append(("set_exempt_roles", v))

    def set_deny_write_roles(self, v):
        self.calls.append(("set_deny_write_roles", v))

    def set_unconfigured_policy(self, v):
        self.calls.append(("set_unconfigured_policy", v))

    def has(self, name):
        return name in self.known_schemas

    def register(self, defn):
        self.known_schemas.add(defn["name"])
        self.registered_schemas.append(defn["name"])

    def _unregister(self, name):
        self.calls.append(("unregister", name))
        if self._fail_unregister:
            raise RuntimeError("补偿失败")
        self.known_schemas.discard(name)

    def _register_batch(self, items, ctx=None):
        self.calls.append(("register_batch", [it["defn"]["name"] for it in items]))
        if self._batch_failures > 0:
            self._batch_failures -= 1
            raise self._batch_error
        for it in items:
            self.known_schemas.add(it["defn"]["name"])
            self.registered_schemas.append(it["defn"]["name"])
