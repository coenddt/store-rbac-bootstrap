'use strict';

/**
 * 真实宿主语义验证（opt-in）：参考 schema 经 policy.start() 注册后，
 * 普通角色对 RbacRole / RbacGrant 可读（read: null = 未配置 → unconfiguredPolicy 缺省 open）。
 *
 * 需外部环境：STORE_NATIVE=1 + MongoDB + 可解析 nodejs-store
 * （NODE_PATH 指向 monorepo 根与 nodejs-store/node_modules）。
 * 未设 STORE_NATIVE 时整组跳过（默认 npm test 仍走 mock 单测）。
 */

const test = require('node:test');
const assert = require('node:assert/strict');

const { policy } = require('../src');

const ENABLED = process.env.STORE_NATIVE === '1';
const MONGO_URI = process.env.MONGO_URI || 'mongodb://127.0.0.1:27017';

test('参考 schema bootstrap 后对普通角色可读（真实 core）', { skip: ENABLED ? false : '[环境依赖] 需 STORE_NATIVE=1（真实 rust core 原生执行）', timeout: 60000 }, async () => {
  const { MongoClient } = require('mongodb');
  const host = require('nodejs-store');
  const client = new MongoClient(MONGO_URI);
  await client.connect();
  try {
    const db = client.db('rbac_native_read');
    await db.dropDatabase();
    await host.init(db);

    const handle = policy.create(host.store, {
      source: async () => ({ policy: { mode: 'overlay', roles: {}, grants: [] } }),
      schemas: policy.schemas(),
    });
    const started = await handle.start();
    assert.deepEqual(started.registered, ['RbacRole', 'RbacGrant']);

    // 普通角色（非 internal、非豁免）：read: null ⇒ 不限制
    host.store.setContext({ userId: 'u1', role: 'member' });
    assert.deepEqual(await host.store.query('RbacRole', '{ _id name }', {}), []);
    assert.deepEqual(await host.store.query('RbacGrant', '{ _id role }', {}), []);

    // 对照：显式空名单仍是拒读（防回退为「空数组 = 不限制」）
    host.store.register({
      name: 'P_Empty', collection: 'p_empty', read: [], write: [],
      fields: { _id: { type: 'string' } }, relations: {}, indexes: [],
    });
    await assert.rejects(() => host.store.query('P_Empty', '{ _id }', {}), /无访问权限/);
  } finally {
    await client.close();
  }
});

test('write: [] 拒写 + closed 姿态下 read: null 整表不可见（真实 core）', { skip: ENABLED ? false : '[环境依赖] 需 STORE_NATIVE=1（真实 rust core 原生执行）', timeout: 60000 }, async () => {
  const { MongoClient } = require('mongodb');
  const host = require('nodejs-store');
  const client = new MongoClient(MONGO_URI);
  await client.connect();
  try {
    const db = client.db('rbac_native_scope');
    await db.dropDatabase();
    await host.init(db);
    const handle = policy.create(host.store, {
      source: async () => ({ policy: { mode: 'overlay', roles: {}, grants: [] } }),
      schemas: policy.schemas(),
    });
    await handle.start();

    host.store.setContext({ userId: 'u1', role: 'member' });
    // 参考 schema 的 write: [] = 显式拒写（读不限制不代表可写）
    await assert.rejects(
      () => host.store.insert('RbacRole', { _id: 'r1', name: 'admin' }),
      /无写入权限/,
    );
    // 对照：read/write 均未配置 ⇒ 普通角色可写
    host.store.register({
      name: 'W_Open', collection: 'w_open', read: null, write: null,
      fields: { _id: { type: 'string' } }, relations: {}, indexes: [],
    });
    const inserted = await host.store.insert('W_Open', { _id: 'w1' });
    assert.equal(inserted._id, 'w1');

    // 新 core 收紧姿态：read: null 在 closed 下对非内部上下文整表不可见（fail-secure）
    host.store.setUnconfiguredPolicy('closed');
    await assert.rejects(() => host.store.query('RbacRole', '{ _id }', {}), /无访问权限/);
    // internal 不受姿态影响（宿主可信调用直通）
    // HEAD 宿主已禁止 setContext 注入 internal（_TRUSTED_KEYS），内部调用必须走 runAsInternal
    const internalRows = await host.store.runAsInternal(() => host.store.query('RbacRole', '{ _id }', {}));
    assert.deepEqual(internalRows, []);
    // 豁免清单先于姿态（显式信任声明）
    host.store.setExemptRoles(['auditor']);
    host.store.setContext({ userId: 'u2', role: 'auditor' });
    assert.deepEqual(await host.store.query('RbacRole', '{ _id }', {}), []);
  } finally {
    // 恢复全局策略，避免姿态/豁免穿透到后续用例
    host.store.setContext(null);
    host.store.setExemptRoles([]);
    host.store.setUnconfiguredPolicy('open');
    await client.close();
  }
});

test('start() 中途注册失败 ⇒ 已注册表残留（真实门面，非原子）', { skip: ENABLED ? false : '[环境依赖] 需 STORE_NATIVE=1（真实 rust core 原生执行）', timeout: 60000 }, async () => {
  const { MongoClient } = require('mongodb');
  const host = require('nodejs-store');
  const client = new MongoClient(MONGO_URI);
  await client.connect();
  try {
    const db = client.db('rbac_native_partial');
    await db.dropDatabase();
    await host.init(db);
    const handle = policy.create(host.store, {
      source: async () => ({ policy: { mode: 'overlay', roles: {}, grants: [] } }),
      // 自定义两表：参考表可能已被上述用例注册进宿主，无法再次触发 register 路径
      schemas: [
        { name: 'PartialA', collection: 'partial_a', read: null, write: [], fields: { _id: { type: 'string' } }, relations: {}, indexes: [] },
        { name: 'PartialB', collection: 'partial_b', read: null, write: [], fields: { _id: { type: 'string' } }, relations: {}, indexes: [] },
      ],
    });
    const original = host.store.register.bind(host.store);
    let calls = 0;
    host.store.register = (defn) => {
      calls += 1;
      if (calls === 2) throw new Error('注入失败：第二张表注册失败');
      return original(defn);
    };
    await assert.rejects(() => handle.start(), /注入失败/);
    // 取证实际后果（是否非原子）：第一张表已进入宿主注册表
    assert.equal(host.store.has('PartialA'), true);
    assert.equal(host.store.has('PartialB'), false);
  } finally {
    await client.close();
  }
});
