// store-rbac-bootstrap/node/src/identity.js
'use strict';

/**
 * D4-4 零语义拆分：自 ./index.js 原样下沉 identity 契约面（函数体逐字未改）。
 * 公开面不变：index.js 仍以 `identity` 键导出同一对象。
 */

const jwt = require('jsonwebtoken');

/* ------------------------------------------------------------------ *
 * identity：身份源适配（凭证 → {userId, roles} → 各皮 contextProvider 接缝）
 * ------------------------------------------------------------------ */

/** bag 提取：HTTP 头（普通对象）→ 统一小写键、取首个、非字符串丢弃 */
function normalizeHeaders(raw) {
  const bag = {};
  putEntry(bag, (cb) => {
    if (!raw || typeof raw !== 'object') return;
    for (const [k, v] of Object.entries(raw)) cb(k, v);
  });
  return bag;
}

/** bag 提取：gRPC Metadata（`.getMap()` / `forEach` / 可遍历 / 普通对象）→ 小写平铺 bag */
function metadataToBag(metadata) {
  const bag = {};
  if (!metadata || typeof metadata !== 'object') return bag;
  if (typeof metadata.getMap === 'function') {
    const map = metadata.getMap();
    for (const [k, v] of Object.entries(map)) putKey(bag, k, v);
    return bag;
  }
  putEntry(bag, (cb) => {
    if (typeof metadata.forEach === 'function') {
      metadata.forEach((v, k) => cb(k, v));
    } else if (typeof metadata[Symbol.iterator] === 'function') {
      for (const entry of metadata) cb(entry[0], entry[1]);
    } else if (typeof metadata.entries === 'function') {
      for (const entry of metadata.entries()) cb(entry[0], entry[1]);
    } else {
      for (const [k, v] of Object.entries(metadata)) cb(k, v);
    }
  });
  return bag;
}

/** 单键写入：键小写、同名取首个、数组取首元素、非字符串丢弃 */
function putKey(bag, key, value) {
  const k = String(key).toLowerCase();
  if (k in bag) return;
  const v = Array.isArray(value) ? value[0] : value;
  if (typeof v === 'string' && v) bag[k] = v;
}

/** 遍历适配：把「取键值对」的差异回调统一接到 putKey（小写归一 + 取首） */
function putEntry(bag, iterate) {
  iterate((k, v) => putKey(bag, k, v));
}

/** 极简 cookie 解析：`k=v; k2=v2`，返回首个匹配 `name` 的非空值（不引 cookie 库） */
function parseCookie(cookieHeader, name) {
  if (typeof cookieHeader !== 'string') return null;
  for (const part of cookieHeader.split(';')) {
    const idx = part.indexOf('=');
    if (idx === -1) continue;
    if (part.slice(0, idx).trim() !== name) continue;
    const v = part.slice(idx + 1).trim();
    return v || null;
  }
  return null;
}

/** ① JWT：验签 + exp 到期判定；无凭证 → null；无效 / 过期 / 解不出 userId → 抛普通 Error */
function jwtFactory(opts = {}) {
  const {
    secret, algorithm = 'HS256', header = 'authorization',
    userIdClaim = 'sub', rolesClaim = 'roles',
  } = opts;
  if (typeof secret !== 'string' || !secret) throw new Error('identity.jwt 需要非空 secret');
  if (!['HS256', 'HS384', 'HS512'].includes(algorithm)) {
    throw new Error(`identity.jwt 首期仅支持 HS 系算法（收到 ${algorithm}）`);
  }
  return async (bag) => {
    const raw = bag[header.toLowerCase()];
    if (!raw) return null;                                   // 无凭证 → null（显式清除）
    const token = raw.startsWith('Bearer ') ? raw.slice(7) : raw;
    let payload;
    try { payload = jwt.verify(token, secret, { algorithms: [algorithm] }); }
    catch (e) { throw new Error(`无效的 JWT 凭证: ${e.message}`); }   // 普通 Error，无 ERR_ 前缀
    const userId = payload[userIdClaim];
    if (typeof userId !== 'string' || !userId) throw new Error('JWT 缺非空 userId 声明');
    const roles = payload[rolesClaim];
    return { userId, roles: Array.isArray(roles) ? roles.filter((r) => typeof r === 'string') : [] };
  };
}

/** ② API-Key：lookup 命中 → ctx；lookup 返回 null / 缺头 → null */
function apiKeyFactory(opts = {}) {
  const { header = 'x-api-key', lookup } = opts;
  if (typeof lookup !== 'function') throw new Error('identity.apiKey 需要 lookup 回调');
  return async (bag) => {
    const key = bag[header.toLowerCase()];
    if (!key) return null;
    const ctx = await lookup(key);                            // 回调抛错（含宿主 PermissionError）→ 原样上抛
    return ctx == null ? null : ctx;
  };
}

/** ③ Session：cookie 解析 → lookup */
function sessionFactory(opts = {}) {
  const { cookie = 'sid', lookup } = opts;
  if (typeof lookup !== 'function') throw new Error('identity.session 需要 lookup 回调');
  return async (bag) => {
    const sid = parseCookie(bag['cookie'] || '', cookie);
    if (!sid) return null;
    const ctx = await lookup(sid);
    return ctx == null ? null : ctx;
  };
}

/** 逐皮适配：把解码器装到该皮 node 钩子签名（恒返回 ctx | null） */
function adapt(skin, decode) {
  if (typeof decode !== 'function') throw new Error('identity.adapt 需要解码器函数');
  if (skin === 'store-api') return async (req) => decode(normalizeHeaders(req && req.headers));
  if (skin === 'store-grpc') return async (metadata) => decode(metadataToBag(metadata));
  if (skin === 'store-graphql') {
    return async (input) => decode(normalizeHeaders(input && input.request && input.request.headers));
  }
  throw new Error(`identity.adapt 未知皮名: ${skin}`);
}

const identity = {
  jwt: jwtFactory, apiKey: apiKeyFactory, session: sessionFactory, adapt,
};

module.exports = identity;
