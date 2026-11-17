/**
 * store-rbac-bootstrap-node 类型声明（手写，与 src/index.js 的 module.exports 一一对应）。
 *
 * 口径：策略配置与凭据解码结果为开放形状（由宿主 setRbac / 皮上下文契约决定），
 * 用 any 承接；工厂函数与装配结构按实现给出。
 */

/** 策略源函数：调用返回策略配置（读失败原样上抛） */
export type PolicySource = () => Promise<any>

/** 凭据解码器：请求载体 → 上下文对象（由宿主决定形状） */
export type ContextDecoder = (carrier: any) => any

/** policy 段：三种策略源工厂 + 内建 schema + 装配入口 */
export interface PolicySegment {
  /** 策略源 ①：本地 JSON 文件 */
  file: (path: string) => PolicySource
  /** 策略源 ②：远端策略分发服务 */
  url: (u: string, opts?: any) => PolicySource
  /** 策略源 ③：DB / 配置中心 loader 包装 */
  db: (loader: () => any) => PolicySource
  /** 内建 RBAC schema 定义副本 */
  schemas: () => any[]
  /** 装配入口：校验门面 → 注册 schema（若有）→ 应用策略四步 */
  create: (store: any, opts: any) => any
}

/** identity 段：三种凭据工厂 + 皮适配器 */
export interface IdentitySegment {
  /** JWT 凭据工厂 */
  jwt: (opts?: any) => ContextDecoder
  /** API-Key 凭据工厂 */
  apiKey: (opts?: any) => ContextDecoder
  /** Session（Cookie）凭据工厂 */
  session: (opts?: any) => ContextDecoder
  /** 皮适配：把解码器包成该皮的 contextProvider 形态 */
  adapt: (skin: string, decode: ContextDecoder) => (carrier: any) => any
}

export const policy: PolicySegment
export const identity: IdentitySegment
