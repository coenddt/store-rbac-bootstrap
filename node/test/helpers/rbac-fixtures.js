'use strict';

/**
 * policy 单测 / 真实宿主冒烟共用的参考两表 handle 工厂：
 * 空 overlay source + 参考 schemas（RbacRole / RbacGrant）。
 * 入参是宿主 store 门面（mock 单测直接传 store，native 冒烟传 host.store）。
 */
const { policy } = require('../../src');

function refPolicy(store) {
  return policy.create(store, {
    source: async () => ({ policy: { mode: 'overlay', roles: {}, grants: [] } }),
    schemas: policy.schemas(),
  });
}

module.exports = { refPolicy };
