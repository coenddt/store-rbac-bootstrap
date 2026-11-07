'use strict';

/**
 * 内存记录器：记录门面调用序列 [['setRbac', v], ...]；另记 schema 注入点 has/register。
 * opts.batch / opts.unregister 控制是否提供宿主新门面（默认均无 = 旧宿主）；
 * opts.failBatch 注入一次批量注册失败；opts.failUnregister 注入补偿失败。
 */
function mockStore(opts = {}) {
  const calls = [];
  const knownSchemas = new Set();
  let batchFailures = opts.failBatch ? 1 : 0;
  const store = {
    calls,                                              // [['setRbac', v], ...] 记录调用序列
    registeredSchemas: [],                              // 已注册的 schema 名（按序）
    setRbac(v) { calls.push(['setRbac', v]); },
    setExemptRoles(v) { calls.push(['setExemptRoles', v]); },
    setDenyWriteRoles(v) { calls.push(['setDenyWriteRoles', v]); },
    setUnconfiguredPolicy(v) { calls.push(['setUnconfiguredPolicy', v]); },
    has(name) { return knownSchemas.has(name); },
    register(defn) { knownSchemas.add(defn.name); store.registeredSchemas.push(defn.name); },
  };
  if (opts.unregister) {
    store.unregister = (name) => {
      calls.push(['unregister', name]);
      if (opts.failUnregister) throw new Error('补偿失败');
      knownSchemas.delete(name);
    };
  }
  if (opts.batch) {
    store.registerBatch = (items) => {
      calls.push(['registerBatch', items.map((it) => it.defn.name)]);
      if (batchFailures > 0) {
        batchFailures -= 1;
        throw new Error('注入失败');
      }
      for (const { defn } of items) {
        knownSchemas.add(defn.name);
        store.registeredSchemas.push(defn.name);
      }
    };
  }
  return store;
}

module.exports = { mockStore };
