package rbacbootstrap

import (
	"errors"
	"fmt"
)

// RegistrationResult 是一轮 schema 存在性过滤后的可观测结果。
type RegistrationResult struct {
	Registered []string `json:"registered"`
	Skipped    []string `json:"skipped"`
}

// SchemaRegistrationError 描述注册失败及补偿后仍残留的 schema。
// Attempted 是本轮尝试的完整名单，Registered 是补偿后仍存在的名单。
// errors.Is/As 可经 Unwrap 访问宿主原错误与补偿错误。
type SchemaRegistrationError struct {
	Attempted      []string
	Registered     []string
	Cause          error
	RollbackErrors []error
}

func (e *SchemaRegistrationError) Error() string {
	if e.Cause == nil {
		return "schema 注册失败"
	}
	return e.Cause.Error()
}

// Unwrap 同时暴露主错误和补偿错误，避免补偿异常被静默吞掉。
func (e *SchemaRegistrationError) Unwrap() []error {
	errs := make([]error, 0, 1+len(e.RollbackErrors))
	if e.Cause != nil {
		errs = append(errs, e.Cause)
	}
	errs = append(errs, e.RollbackErrors...)
	return errs
}

func registerSchemas(store RBACStore, definitions []map[string]any) (RegistrationResult, error) {
	result := RegistrationResult{Registered: []string{}, Skipped: []string{}}
	if len(definitions) == 0 {
		return result, nil
	}

	listed, useList, err := listIfNeeded(store)
	if err != nil {
		return result, err
	}
	pending := make([]map[string]any, 0, len(definitions))
	for _, defn := range definitions {
		name := defn["name"].(string)
		exists := false
		if !useList {
			exists, err = schemaExists(store, name)
			if err != nil {
				return result, fmt.Errorf("检查 schema %s 是否存在失败: %w", name, err)
			}
		} else {
			_, exists = listed[name]
		}
		if exists {
			result.Skipped = append(result.Skipped, name)
		} else {
			pending = append(pending, defn)
		}
	}
	if len(pending) == 0 {
		return result, nil
	}

	attempted := schemaNames(pending)
	if err := registerAll(store, pending); err != nil {
		residual, rollbackErrors := rollbackRegistered(store, attempted)
		if len(residual) == 0 {
			return result, err
		}
		return result, &SchemaRegistrationError{
			Attempted: attempted, Registered: residual,
			Cause: err, RollbackErrors: rollbackErrors,
		}
	}
	result.Registered = attempted
	return result, nil
}

func listIfNeeded(store RBACStore) (map[string]struct{}, bool, error) {
	if _, ok := store.(HasSchemas); ok {
		return nil, false, nil
	}
	if _, ok := store.(HasSchemasWithError); ok {
		return nil, false, nil
	}
	reader, ok := store.(SchemaReader)
	if !ok {
		return nil, false, errors.New("store 缺少门面方法: Has 或 ListSchemas")
	}
	names, err := reader.ListSchemas()
	if err != nil {
		return nil, false, fmt.Errorf("读取 schema 列表失败: %w", err)
	}
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set, true, nil
}

func schemaExists(store RBACStore, name string) (bool, error) {
	if reader, ok := store.(HasSchemasWithError); ok {
		return reader.Has(name)
	}
	if reader, ok := store.(HasSchemas); ok {
		return reader.Has(name), nil
	}
	return false, errors.New("store 缺少门面方法: Has 或 ListSchemas")
}

func registerAll(store RBACStore, pending []map[string]any) error {
	if batcher, ok := store.(BatchRegisterer); ok {
		items := make([]BatchItem, len(pending))
		for i, defn := range pending {
			items[i] = BatchItem{Defn: defn, Location: nil}
		}
		return batcher.RegisterBatch(items)
	}
	registrar, ok := store.(SchemaRegisterer)
	if !ok {
		return errors.New("store 缺少门面方法: Register 或 RegisterBatch")
	}
	for _, defn := range pending {
		if err := registrar.Register(defn); err != nil {
			return err
		}
	}
	return nil
}

func rollbackRegistered(store RBACStore, names []string) ([]string, []error) {
	unregister, ok := store.(Unregisterer)
	if !ok {
		return append([]string(nil), names...), nil
	}
	residual := make([]string, 0, len(names))
	rollbackErrors := make([]error, 0)
	for _, name := range names {
		if err := unregister.Unregister(name); err != nil {
			residual = append(residual, name)
			rollbackErrors = append(rollbackErrors, fmt.Errorf("注销补偿 schema %s 失败: %w", name, err))
		}
	}
	return residual, rollbackErrors
}

func schemaNames(definitions []map[string]any) []string {
	names := make([]string, len(definitions))
	for i, defn := range definitions {
		names[i] = defn["name"].(string)
	}
	return names
}

func validateSchemaFacades(store any, definitions []map[string]any) error {
	if len(definitions) == 0 {
		return nil
	}
	if _, ok := store.(HasSchemas); !ok {
		if _, ok := store.(HasSchemasWithError); !ok {
			if _, ok := store.(SchemaReader); !ok {
				return errors.New("store 缺少门面方法: Has 或 ListSchemas")
			}
		}
	}
	if _, ok := store.(BatchRegisterer); ok {
		return nil
	}
	if _, ok := store.(SchemaRegisterer); !ok {
		return errors.New("store 缺少门面方法: Register 或 RegisterBatch")
	}
	return nil
}
