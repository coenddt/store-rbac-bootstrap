'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const { policy } = require('../src');
const { mockStore } = require('./mock-store');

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

test('T11 start() schema 注册中途失败：错误带已注册清单（非原子取证）', async () => {
  const store = mockStore();
  const handle = policy.create(store, {
    source: async () => ({ policy: { mode: 'overlay', roles: {}, grants: [] } }),
    schemas: policy.schemas(),
  });
  const original = store.register.bind(store);
  let calls = 0;
  store.register = (defn) => {
    calls += 1;
    if (calls === 2) throw new Error('注入失败');
    return original(defn);
  };
  await assert.rejects(() => handle.start(), (e) => {
    assert.equal(e.code, 'SCHEMA_REGISTER_FAILED');
    // 宿主无 unregister：第一张表已注册并保留，错误必须把清单交回调用方
    assert.deepEqual(e.registered, ['RbacRole']);
    assert.match(e.message, /已注册: \[RbacRole\]/);
    return true;
  });
});
