'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const { policy } = require('../src');
const { mockStore } = require('./mock-store');
const { refPolicy } = require('./helpers/rbac-fixtures');

test('T1 完整配置：四键齐，应用顺序固定（策略最先，失败零副作用）', async () => {
  const store = mockStore();
  const cfg = {
    policy: { mode: 'overlay', roles: {}, grants: [] },
    exemptRoles: ['a'],
    denyWriteRoles: ['g'],
    unconfiguredPolicy: 'closed',
  };
  const handle = policy.create(store, { source: async () => cfg });
  await handle.start();
  assert.deepEqual(store.calls, [
    ['setRbac', cfg.policy],
    ['setExemptRoles', ['a']],
    ['setDenyWriteRoles', ['g']],
    ['setUnconfiguredPolicy', 'closed'],
  ]);
});

test('T2 空配置 {}：走全部缺省值', async () => {
  const store = mockStore();
  const handle = policy.create(store, { source: async () => ({}) });
  await handle.start();
  assert.deepEqual(store.calls, [
    ['setRbac', null],
    ['setExemptRoles', []],
    ['setDenyWriteRoles', []],
    ['setUnconfiguredPolicy', 'open'],
  ]);
});

test('T3 未知顶层键：抛 Error 且零门面调用（校验先于应用）', async () => {
  const store = mockStore();
  const handle = policy.create(store, { source: async () => ({ foo: 1 }) });
  await assert.rejects(() => handle.start(), /foo/);
  assert.equal(store.calls.length, 0);
});

test('T4 非法 unconfiguredPolicy 值：抛 Error 且零门面调用', async () => {
  const store = mockStore();
  const handle = policy.create(store, { source: async () => ({ unconfiguredPolicy: 'x' }) });
  await assert.rejects(() => handle.start(), /unconfiguredPolicy/);
  assert.equal(store.calls.length, 0);
});

test('T5 exemptRoles 非字符串数组：抛 Error 且零门面调用', async () => {
  const store = mockStore();
  const handle = policy.create(store, { source: async () => ({ exemptRoles: 'a' }) });
  await assert.rejects(() => handle.start(), /exemptRoles/);
  assert.equal(store.calls.length, 0);
});

test('T6 策略源读取失败：原样上抛（不吞错）且零门面调用', async () => {
  const store = mockStore();
  const handle = policy.create(store, { source: async () => { throw new Error('boom'); } });
  await assert.rejects(() => handle.start(), /boom/);
  assert.equal(store.calls.length, 0);
});

test('T7 policy.file：读本地 JSON 成功注入；文件不存在抛 Error', async () => {
  const p = path.join(os.tmpdir(), `rbac-${process.pid}-${Date.now()}.json`);
  fs.writeFileSync(p, JSON.stringify({ exemptRoles: ['x'] }));
  try {
    const store = mockStore();
    const handle = policy.create(store, { source: policy.file(p) });
    await handle.start();
    assert.deepEqual(store.calls, [
      ['setRbac', null],
      ['setExemptRoles', ['x']],
      ['setDenyWriteRoles', []],
      ['setUnconfiguredPolicy', 'open'],
    ]);
    await assert.rejects(() => policy.file(`${p}.nope`)());
  } finally {
    fs.rmSync(p, { force: true });
  }
});

test('T8 reload：直接重跑 start（不再先 setRbac(null)），共 4 次调用', async () => {
  const store = mockStore();
  const source = async () => ({ exemptRoles: ['a'] });
  const handle = policy.create(store, { source });
  await handle.start();
  const before = store.calls.length;               // 4
  await handle.reload();
  assert.equal(store.calls.length, before + 4, '不得出现额外的 setRbac(null) 清除调用');
  assert.deepEqual(store.calls.slice(before), [
    ['setRbac', null],
    ['setExemptRoles', ['a']],
    ['setDenyWriteRoles', []],
    ['setUnconfiguredPolicy', 'open'],
  ]);
});

test('T11 策略解析失败：start 抛错且其后三个门面零调用（无半配置）', async () => {
  const store = mockStore();
  store.setRbac = (v) => { store.calls.push(['setRbac', v]); throw new Error('RBAC 策略非法'); };
  const handle = policy.create(store, {
    source: async () => ({ policy: { mode: 'bogus' }, exemptRoles: ['a'], denyWriteRoles: ['g'] }),
  });
  await assert.rejects(() => handle.start(), /策略非法/);
  assert.deepEqual(store.calls, [['setRbac', { mode: 'bogus' }]]);
});

test('T12 reload 策略失败：不清空旧策略（序列中无独立 null 清除）且抛错', async () => {
  const store = mockStore();
  const handle = policy.create(store, {
    source: async () => ({ policy: { mode: 'bogus' }, exemptRoles: ['a'] }),
  });
  store.setRbac = (v) => { store.calls.push(['setRbac', v]); throw new Error('RBAC 策略非法'); };
  await assert.rejects(() => handle.reload(), /策略非法/);
  assert.deepEqual(store.calls, [['setRbac', { mode: 'bogus' }]], '首个调用必须是新策略，而不是 null');
});

test('T9 构造期：store 缺 setDenyWriteRoles → 抛 Error（消息含方法名）', () => {
  const store = mockStore();
  delete store.setDenyWriteRoles;
  assert.throws(() => policy.create(store, { source: async () => ({}) }), /setDenyWriteRoles/);
});

test('T10 构造期：opts.source 非函数 → 抛 Error', () => {
  assert.throws(() => policy.create(mockStore(), { source: 123 }), /source/);
});

test('T11 旧宿主（无 registerBatch/unregister）：中途失败整份残留（改前失败取证）', async () => {
  const store = mockStore();
  const handle = refPolicy(store);
  const original = store.register.bind(store);
  let calls = 0;
  store.register = (defn) => {
    calls += 1;
    if (calls === 2) throw new Error('注入失败');
    return original(defn);
  };
  await assert.rejects(() => handle.start(), (e) => {
    // 补偿不可能（旧宿主无 unregister）：原错误原样上抛，只附加残留 / 尝试清单
    assert.equal(e.message, '注入失败');
    assert.equal(e.code, undefined, '不得把错误改包成 SCHEMA_REGISTER_FAILED');
    assert.deepEqual(e.attempted, ['RbacRole', 'RbacGrant']);
    assert.deepEqual(e.registered, ['RbacRole', 'RbacGrant']);
    return true;
  });
  assert.deepEqual([store.has('RbacRole'), store.has('RbacGrant')], [true, false]);
});

test('T13 新宿主：单次 registerBatch 原子注册，顺序在策略之后、清单与预期一致', async () => {
  const store = mockStore({ batch: true, unregister: true });
  const handle = refPolicy(store);
  const result = await handle.start();
  assert.deepEqual(result, { registered: ['RbacRole', 'RbacGrant'], skipped: [] });
  const batchCalls = store.calls.filter((c) => c[0] === 'registerBatch');
  assert.deepEqual(batchCalls, [['registerBatch', ['RbacRole', 'RbacGrant']]]);
  const batchAt = store.calls.findIndex((c) => c[0] === 'registerBatch');
  const exemptAt = store.calls.findIndex((c) => c[0] === 'setExemptRoles');
  assert.ok(batchAt > 0 && batchAt < exemptAt, '批量注册必须在策略之后、后续门面之前');
  assert.deepEqual([store.has('RbacRole'), store.has('RbacGrant')], [true, true]);
});

test('T14 批量失败：整份清单补偿后零残留，原错误原样透传，同一 store 可直接重放成功', async () => {
  const store = mockStore({ batch: true, unregister: true });
  const hostErr = Object.assign(new Error('宿主原文案'), { code: 'HOST_REG_X' });
  const originalBatch = store.registerBatch;
  let failures = 1;
  store.registerBatch = (items) => {
    if (failures-- > 0) {
      store.calls.push(['registerBatch', items.map((it) => it.defn.name)]);
      throw hostErr;
    }
    return originalBatch(items);
  };
  const handle = refPolicy(store);
  await assert.rejects(() => handle.start(), (e) => {
    assert.equal(e, hostErr, '补偿成功必须原样透传宿主错误对象');
    assert.equal(e.code, 'HOST_REG_X', '主错误码保持宿主原值');
    assert.equal(e.message, '宿主原文案', '主错误文案保持宿主原值');
    assert.equal(e.registered, undefined, '补偿干净时不附加字段');
    assert.equal(e.attempted, undefined, '补偿干净时不附加字段');
    return true;
  });
  assert.deepEqual(
    store.calls.filter((c) => c[0] === 'unregister').map((c) => c[1]),
    ['RbacRole', 'RbacGrant'],
  );
  assert.deepEqual([store.has('RbacRole'), store.has('RbacGrant')], [false, false]);

  // 幂等重放：已补偿的名字再次注销不报错；同一 store 再 start 成功
  assert.doesNotThrow(() => store.unregister('RbacRole'));
  const result = await handle.start();
  assert.deepEqual(result, { registered: ['RbacRole', 'RbacGrant'], skipped: [] });
  assert.deepEqual([store.has('RbacRole'), store.has('RbacGrant')], [true, true]);
});

test('T15 补偿失败：原错误上如实附加残留清单，不改写码值与文案', async () => {
  const store = mockStore({ batch: true, unregister: true, failBatch: true, failUnregister: true });
  const handle = refPolicy(store);
  await assert.rejects(() => handle.start(), (e) => {
    assert.equal(e.message, '注入失败', '主文案不被改写');
    assert.equal(e.code, undefined, '不加包装码');
    assert.deepEqual(e.registered, ['RbacRole', 'RbacGrant']);
    assert.deepEqual(e.attempted, ['RbacRole', 'RbacGrant']);
    return true;
  });
});

test('T16 构造期：宿主只提供 registerBatch 也可创建（门面放宽）', () => {
  const store = mockStore({ batch: true });
  delete store.register;
  assert.doesNotThrow(() => policy.create(store, {
    source: async () => ({}),
    schemas: policy.schemas(),
  }));
});

// ── 策略源 ②：url() 的超时契约（缺陷回归） ─────────────────────────────

test('policy.url: 0 / 负数 / 非数值 ⇒ 构造期抛 TypeError（禁静默退回无超时）', () => {
  for (const bad of [0, -1, -0.5, '30000', NaN, Infinity, null, true]) {
    assert.throws(
      () => policy.url('http://127.0.0.1:1/policy', { timeoutMs: bad }),
      TypeError,
      `timeoutMs=${String(bad)} 应抛 TypeError`,
    );
  }
});

test('policy.url: 请求带 AbortSignal 超时；非 2xx 抛 Error 且不吞错', async (t) => {
  const seen = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (u, init) => {
    seen.push(init.signal);
    return { ok: false, status: 503, json: async () => ({}) };
  };
  t.after(() => { globalThis.fetch = realFetch; });

  await assert.rejects(
    () => policy.url('http://127.0.0.1:1/policy')(),
    /策略源请求失败: 503/,
  );
  assert.ok(seen[0] instanceof AbortSignal, '必须挂超时信号（此前无 signal）');
});
