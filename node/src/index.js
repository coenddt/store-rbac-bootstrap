// store-rbac-bootstrap/node/src/index.js
'use strict';

const fs = require('fs');
const jwt = require('jsonwebtoken');

const { RBAC_SCHEMAS } = require('./schemas');

const ALLOWED_KEYS = ['policy', 'exemptRoles', 'denyWriteRoles', 'unconfiguredPolicy'];
const FACADES = ['setRbac', 'setExemptRoles', 'setDenyWriteRoles', 'setUnconfiguredPolicy'];

/* ------------------------------------------------------------------ *
 * policy：策略引导（读 bootstrap 配置 → 调 store 既有门面）
 *         + schema 注入点（可选参考定义 → 宿主 register；schema 归属上层业务）
 * ------------------------------------------------------------------ */

/** 策略源 ①：本地文件 → JSON.parse；文件不存在 / JSON 非法 ⇒ 抛 Error */
function file(path) {
  return async () => JSON.parse(fs.readFileSync(path, 'utf8'));
}

/** 策略源 ②：远端策略分发服务（集中下发、判决仍在本进程 core）→ fetch；非 2xx / JSON 非法 ⇒ 抛 Error */
function url(u, opts = {}) {
  return async () => {
    const res = await fetch(u, { headers: opts.headers || {} });
    if (!res.ok) throw new Error(`策略源请求失败: ${res.status} ${u}`);
    return res.json();
  };
}

/** 策略源 ③：DB / 配置中心 → loader 原样包装 */
function db(loader) {
  return async () => loader();
}

/** exemptRoles / denyWriteRoles 校验：可缺省，出现则必须是字符串数组 */
function _validateRoles(config) {
  for (const key of ['exemptRoles', 'denyWriteRoles']) {
    const v = config[key];
    if (v !== undefined && (!Array.isArray(v) || v.some((r) => typeof r !== 'string'))) {
      throw new Error(`引导配置 ${key} 必须是字符串数组`);
    }
  }
}

/** 配置校验（校验先于应用；任一不符即抛 Error，此时零门面调用） */
function validate(config) {
  if (config === null || typeof config !== 'object' || Array.isArray(config)) {
    throw new Error('引导配置必须是 JSON 对象');
  }
  const unknown = Object.keys(config).filter((k) => !ALLOWED_KEYS.includes(k));
  if (unknown.length) throw new Error(`引导配置含未知键: ${unknown.join(', ')}`);
  _validateRoles(config);
  const p = config.unconfiguredPolicy;
  if (p !== undefined && p !== 'open' && p !== 'closed') {
    throw new Error(`引导配置 unconfiguredPolicy 只能是 "open" 或 "closed"`);
  }
}

/** 内置「可选参考」RBAC 管理面定义（两表，深拷贝）——库不据此强制注册，schema 归属上层业务 */
function schemas() {
  return RBAC_SCHEMAS.map((defn) => JSON.parse(JSON.stringify(defn)));
}

/**
 * 注册门面：优先单次 `registerBatch`（宿主批量本身原子，失败零副作用）；
 * 旧宿主无批量门面时回落逐条 `register`，由调用方用 `unregister` 补偿。
 */
function registerAll(store, defns) {
  if (typeof store.registerBatch === 'function') {
    store.registerBatch(defns.map((defn) => ({ defn, location: null })));
    return;
  }
  for (const defn of defns) store.register(defn);
}

/** 回滚补偿：整份清单重放 `unregister`（未知 schema 幂等成功）；返回补偿后仍残留的名字 */
function rollbackRegistered(store, names) {
  if (typeof store.unregister !== 'function') return names.slice();
  const residual = [];
  for (const name of names) {
    try {
      store.unregister(name);
    } catch {
      residual.push(name);
    }
  }
  return residual;
}

/** schemas 选项解析：缺省 / null / false → 不注册任何表；数组 → 逐项校验后深拷贝；其余类型抛错 */
function _resolveSchemas(opts) {
  const schemasOpt = opts.schemas === undefined ? [] : opts.schemas;
  if (schemasOpt === null || schemasOpt === false) return [];
  if (Array.isArray(schemasOpt)) {
    schemasOpt.forEach((defn, i) => {
      if (defn === null || typeof defn !== 'object') {
        throw new Error(`policy.create: schemas[${i}] 须为对象`);
      }
      if (typeof defn.name !== 'string' || defn.name === '') {
        throw new Error(`policy.create: schemas[${i}].name 须为非空字符串`);
      }
    });
    return JSON.parse(JSON.stringify(schemasOpt));
  }
  throw new Error('policy.create: schemas 须为数组、null 或 false');
}

/** 条件化门面校验：仅当有 schema 需要注册时才要求宿主门面（向后兼容旧 store） */
function _assertSchemaFacades(store) {
  if (typeof store.has !== 'function') throw new Error('store 缺少门面方法: has');
  if (typeof store.register !== 'function' && typeof store.registerBatch !== 'function') {
    throw new Error('store 缺少门面方法: register 或 registerBatch');
  }
}

/** 注册未存在 schema；失败按整份清单补偿后透传原错误（unregister 对未知 schema 幂等）。返回 {attempted, skipped} */
function _registerPending(store, effectiveSchemas) {
  const pending = [];
  const skipped = [];
  for (const defn of effectiveSchemas) {
    if (store.has(defn.name)) skipped.push(defn.name);  // has 为同步门面
    else pending.push(defn);
  }
  const attempted = pending.map((defn) => defn.name);
  if (pending.length) {
    try {
      registerAll(store, pending);        // 批量原子；旧宿主逐条（需补偿）
    } catch (e) {
      // 注册失败后按整份清单补偿（unregister 对未知 schema 幂等），不静默留下半配置。
      const residual = rollbackRegistered(store, attempted);
      // 补偿干净：直接透传宿主原错误，错误码与文案保持原样（下游无需适配）。
      // 仍有残留：只在原错误上附加 attempted / registered 字段，不改码值与文案。
      if (residual.length && e && typeof e === 'object') {
        e.registered = residual;
        e.attempted = attempted.slice();
      }
      throw e;
    }
  }
  return { attempted, skipped };
}

/** 构造引导句柄；构造期校验 store 门面齐备 + source 为函数 */
function create(store, opts) {
  if (!store || typeof store !== 'object') throw new Error('policy.create 需要 store 实例');
  for (const name of FACADES) {
    if (typeof store[name] !== 'function') throw new Error(`store 缺少门面方法: ${name}`);
  }
  if (!opts || typeof opts.source !== 'function') throw new Error('policy.create 需要 opts.source（策略源函数）');

  // schemas：要注册进宿主的定义注入点（库不内置权威 RBAC schema）
  const effectiveSchemas = _resolveSchemas(opts);
  if (effectiveSchemas.length > 0) _assertSchemaFacades(store);

  /** 读取策略源并四步应用（setRbac 先行、schema 注册随后、三张清单垫后）；返回 {registered, skipped} */
  async function start() {
    const config = await opts.source();      // 读取失败原样上抛（不吞错）
    validate(config);                        // 校验先于应用（此时零门面调用）
    // 策略最先应用：四步里只有 setRbac 会因「配置内容非法」在 core 解析期抛错
    // （core 先解析、成功才替换，失败保留旧策略）。放在 schema 注册与其余门面之前
    // ⇒ 解析失败时零副作用，不存在「半配置」。
    await store.setRbac(config.policy ?? null);                      // ① 策略（唯一易失败项）
    const { attempted, skipped } = _registerPending(store, effectiveSchemas);
    await store.setExemptRoles(config.exemptRoles ?? []);            // ② 角色清单（纯赋值）
    await store.setDenyWriteRoles(config.denyWriteRoles ?? []);      // ③ 拒写清单（纯赋值）
    await store.setUnconfiguredPolicy(config.unconfiguredPolicy ?? 'open'); // ④ 未配置姿态（纯赋值）
    return { registered: attempted, skipped };
  }

  /** 重载：等价重跑 start（不清旧策略，解析失败时保留旧策略、鉴权不放开） */
  async function reload() {
    // 禁止先 setRbac(null)：新策略解析失败时，空策略会让鉴权在窗口内放开。
    // setRbac 由 core 先解析、成功才替换，失败保留旧策略；直接重跑 start() 即可原子替换。
    return start();
  }

  return { start, reload };
}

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

module.exports = { policy: { file, url, db, schemas, create }, identity };
