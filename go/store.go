package rbacbootstrap

import gostore "github.com/coenddt/go-store"

// RBACStore 是策略引导必需的四个宿主门面。*gostore.Store 已全部实现。
type RBACStore interface {
	SetRbac(policy map[string]any) error
	SetExemptRoles(roles []string) error
	SetDenyWriteRoles(roles []string) error
	SetUnconfiguredPolicy(policy string) error
}

// SchemaReader 读取宿主已注册 schema 名。go-store 通过 ListSchemas 提供该能力。
type SchemaReader interface {
	ListSchemas() ([]string, error)
}

// SchemaDefinitionReader 读取单个 schema 定义。它属于完整 Store 端口，
// 但注册流程本身不调用该方法。
type SchemaDefinitionReader interface {
	SchemaDefinition(name string) (map[string]any, error)
}

// SchemaRegisterer 注册一个 schema 定义；只写注册表，不触发 DDL。
type SchemaRegisterer interface {
	Register(defn map[string]any) error
}

// Store 是完整宿主端口。*gostore.Store 满足该接口，无需适配层或修改 go-store。
type Store interface {
	RBACStore
	SchemaReader
	SchemaDefinitionReader
	SchemaRegisterer
}

// HasSchemas 是旧宿主可选的同步存在性查询门面。
type HasSchemas interface {
	Has(name string) bool
}

// HasSchemasWithError 是带错误的存在性查询变体；优先于 ListSchemas 使用。
type HasSchemasWithError interface {
	Has(name string) (bool, error)
}

// BatchItem 对齐 Node/Python registerBatch 的单项载荷。
type BatchItem struct {
	Defn     map[string]any `json:"defn"`
	Location any            `json:"location"`
}

// BatchRegisterer 是宿主可选的原子批量注册门面。
type BatchRegisterer interface {
	RegisterBatch(items []BatchItem) error
}

// Unregisterer 是可选的补偿门面；go-store 的同名方法对未知名字幂等成功。
type Unregisterer interface {
	Unregister(name string) error
}

var _ Store = (*gostore.Store)(nil)
var _ RBACStore = (*gostore.Store)(nil)
var _ SchemaRegisterer = (*gostore.Store)(nil)
var _ Unregisterer = (*gostore.Store)(nil)
