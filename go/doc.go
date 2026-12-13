// Package rbacbootstrap 是 store-rbac-bootstrap 的 Go 策略引导与身份解码适配库。
//
// 它只校验引导信封并调用宿主既有 RBAC 门面，不解释 policy 内部的策略模式、
// 角色、授权项或字段级约束，也不参与权限判决。调用方负责策略文件监听、定时重载、
// 数据库/配置中心读取以及宿主生命周期；本包不启动 watcher，也不关闭宿主 Store。
package rbacbootstrap
