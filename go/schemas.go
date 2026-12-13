package rbacbootstrap

import (
	"encoding/json"
	"fmt"
)

// Schemas 返回附录 A 的两份可选 RBAC 管理面参考定义。每次调用均为深拷贝；
// 缺省不注册任何 schema，是否注入由 Options.Schemas 决定。
func Schemas() []map[string]any {
	return deepCopyMaps(referenceSchemas)
}

var referenceSchemas = []map[string]any{
	{
		"name": "RbacRole", "collection": "__rbac_roles", "idPrefix": "rr", "timestamps": true,
		"read": nil, "write": []any{},
		"fields": map[string]any{
			"_id":         map[string]any{"type": "string"},
			"name":        map[string]any{"type": "string"},
			"description": map[string]any{"type": "string"},
		},
		"relations": map[string]any{},
		"indexes": []any{
			map[string]any{
				"keys":    map[string]any{"name": float64(1)},
				"options": map[string]any{"unique": true},
			},
		},
	},
	{
		"name": "RbacGrant", "collection": "__rbac_grants", "idPrefix": "rg", "timestamps": true,
		"read": nil, "write": []any{},
		"fields": map[string]any{
			"_id":         map[string]any{"type": "string"},
			"role":        map[string]any{"type": "string"},
			"model":       map[string]any{"type": "string"},
			"actions":     map[string]any{"type": "array"},
			"readFields":  map[string]any{"type": "array"},
			"writeFields": map[string]any{"type": "array"},
			"ownerOnly":   map[string]any{"type": "boolean"},
			"condition":   map[string]any{"type": "object"},
		},
		"relations": map[string]any{
			"roleDef": map[string]any{
				"model": "RbacRole", "type": "one", "localField": "role",
				"foreignField": "name", "read": nil,
			},
		},
		"indexes": []any{
			map[string]any{
				"keys":    map[string]any{"role": float64(1), "model": float64(1)},
				"options": map[string]any{"unique": true},
			},
		},
	},
}

func normalizeSchemas(input any) ([]map[string]any, error) {
	if input == nil {
		return nil, nil
	}
	if disabled, ok := input.(bool); ok {
		if !disabled {
			return nil, nil
		}
		return nil, fmt.Errorf("policy.create: schemas 须为数组、nil 或 false")
	}
	var items []any
	switch value := input.(type) {
	case []map[string]any:
		items = make([]any, len(value))
		for i, defn := range value {
			items[i] = defn
		}
	case []any:
		items = value
	default:
		return nil, fmt.Errorf("policy.create: schemas 须为数组、nil 或 false")
	}

	definitions := make([]map[string]any, len(items))
	for i, item := range items {
		defn, ok := item.(map[string]any)
		if !ok || defn == nil {
			return nil, fmt.Errorf("policy.create: schemas[%d] 须为对象", i)
		}
		name, ok := defn["name"].(string)
		if !ok || name == "" {
			return nil, fmt.Errorf("policy.create: schemas[%d].name 须为非空字符串", i)
		}
		copied, err := cloneSchemaDefinition(defn)
		if err != nil {
			return nil, fmt.Errorf("policy.create: schemas[%d] 无法序列化: %w", i, err)
		}
		definitions[i] = copied
	}
	return definitions, nil
}

func cloneSchemaDefinition(defn map[string]any) (map[string]any, error) {
	data, err := json.Marshal(defn)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func deepCopyMaps(input []map[string]any) []map[string]any {
	out := make([]map[string]any, len(input))
	for i, defn := range input {
		out[i] = deepCopyMap(defn)
	}
	return out
}

func deepCopyMap(input map[string]any) map[string]any {
	out, err := cloneSchemaDefinition(input)
	if err != nil {
		// 内置参考定义是固定可序列化 JSON；若此处被程序破坏，立即暴露而非静默缺字段。
		panic(fmt.Sprintf("内置 schema 定义无法深拷贝: %v", err))
	}
	return out
}
