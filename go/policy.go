package rbacbootstrap

import (
	"context"
	"errors"
	"reflect"
)

// Options 是 Create/New 的构造参数。Schemas 接受 nil/false（不注册）、
// []map[string]any 或 []any；每一项必须是含非空字符串 name 的对象。
type Options struct {
	Source  Source
	Schemas any
}

// Handle 是已校验门面与 schema 清单的策略引导句柄。
type Handle struct {
	store       RBACStore
	source      Source
	definitions []map[string]any
}

// New 校验宿主必需门面、策略源和 schema 注入清单，但不读取策略、不调用写门面。
func New(store any, opts Options) (*Handle, error) {
	if isNilStore(store) {
		return nil, errors.New("policy.create 需要 store 实例")
	}
	if err := validateRBACFacades(store); err != nil {
		return nil, err
	}
	if opts.Source == nil {
		return nil, errors.New("policy.create 需要 opts.Source（策略源函数）")
	}
	definitions, err := normalizeSchemas(opts.Schemas)
	if err != nil {
		return nil, err
	}
	if err := validateSchemaFacades(store, definitions); err != nil {
		return nil, err
	}
	return &Handle{store: store.(RBACStore), source: opts.Source, definitions: definitions}, nil
}

func isNilStore(store any) bool {
	if store == nil {
		return true
	}
	value := reflect.ValueOf(store)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// Create 是 New 的对齐别名。
func Create(store any, opts Options) (*Handle, error) {
	return New(store, opts)
}

func validateRBACFacades(store any) error {
	// 接口断言在编译期覆盖标准四门面；保留逐方法检查用于说明缺失项。
	type setRbac interface{ SetRbac(map[string]any) error }
	type setExempt interface{ SetExemptRoles([]string) error }
	type setDeny interface{ SetDenyWriteRoles([]string) error }
	type setOpen interface{ SetUnconfiguredPolicy(string) error }
	if _, ok := store.(setRbac); !ok {
		return errors.New("store 缺少门面方法: SetRbac")
	}
	if _, ok := store.(setExempt); !ok {
		return errors.New("store 缺少门面方法: SetExemptRoles")
	}
	if _, ok := store.(setDeny); !ok {
		return errors.New("store 缺少门面方法: SetDenyWriteRoles")
	}
	if _, ok := store.(setOpen); !ok {
		return errors.New("store 缺少门面方法: SetUnconfiguredPolicy")
	}
	return nil
}

// Load 读取并校验一份配置。读取错误原样返回；校验错误为 *ValidationError。
func Load(ctx context.Context, source Source) (Config, error) {
	if source == nil {
		return Config{}, errors.New("policy.load 需要非 nil Source")
	}
	raw, err := source(ctx)
	if err != nil {
		return Config{}, err
	}
	return Validate(raw)
}

// Start 执行固定序列：读取+全量校验 → SetRbac → schema 注册 → 其余三门面。
// 可重复调用；第二轮已有 schema 进入 Skipped。
func (h *Handle) Start(ctx context.Context) (RegistrationResult, error) {
	cfg, err := Load(ctx, h.source)
	if err != nil {
		return RegistrationResult{Registered: []string{}, Skipped: []string{}}, err
	}
	return applyConfig(ctx, h.store, cfg, h.definitions)
}

// Reload 直接重跑 Start；不会先注入 nil 清空旧策略。
func (h *Handle) Reload(ctx context.Context) (RegistrationResult, error) {
	return h.Start(ctx)
}

// Reload 是 Handle.Reload 的包级入口，便于按函数方式装配。
func Reload(ctx context.Context, handle *Handle) (RegistrationResult, error) {
	if handle == nil {
		return RegistrationResult{}, errors.New("policy.reload 需要非 nil Handle")
	}
	return handle.Reload(ctx)
}

// Apply 校验原始配置并执行一次完整引导。definitions 的语义与 Options.Schemas 相同。
func Apply(ctx context.Context, store any, raw any, definitions any) (RegistrationResult, error) {
	if err := validateRBACFacades(store); err != nil {
		return RegistrationResult{}, err
	}
	cfg, err := Validate(raw)
	if err != nil {
		return RegistrationResult{}, err
	}
	schemas, err := normalizeSchemas(definitions)
	if err != nil {
		return RegistrationResult{}, err
	}
	if err := validateSchemaFacades(store, schemas); err != nil {
		return RegistrationResult{}, err
	}
	return applyConfig(ctx, store.(RBACStore), cfg, schemas)
}

func applyConfig(ctx context.Context, store RBACStore, cfg Config, definitions []map[string]any) (RegistrationResult, error) {
	empty := RegistrationResult{Registered: []string{}, Skipped: []string{}}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	// 策略最先应用：宿主解析失败时后续 schema 与清单门面零执行。
	if err := store.SetRbac(cfg.Policy); err != nil {
		return empty, err
	}
	registered, err := registerSchemas(store, definitions)
	if err != nil {
		return registered, err
	}
	if err := store.SetExemptRoles(cfg.ExemptRoles); err != nil {
		return registered, err
	}
	if err := store.SetDenyWriteRoles(cfg.DenyWriteRoles); err != nil {
		return registered, err
	}
	if err := store.SetUnconfiguredPolicy(cfg.UnconfiguredPolicy); err != nil {
		return registered, err
	}
	return registered, nil
}
