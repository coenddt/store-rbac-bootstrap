package rbacbootstrap

import (
	"context"
	"net/http"
	"strings"

	gostore "github.com/coenddt/go-store"
)

// Bag 是键已小写归一的平铺凭证集合；同名多值取首个非空字符串。
type Bag map[string]string

// Identity 是宿主权限上下文的别名。只填写 userId/roles，不伪造 internal。
type Identity = gostore.Context

// Decoder 将凭证 bag 解码为身份。无凭证返回 (nil, nil)；无效凭证返回普通错误；
// lookup 的错误由实现原样上抛，不做权限错误分类或包装。
type Decoder func(ctx context.Context, bag Bag) (*Identity, error)

// HeadersBag 将 HTTP 头归一为 Bag。Go 的 http.Header 已按规范处理多值，
// 这里取首个值并跳过空值；非 HTTP map 可直接使用 BagFromValues。
func HeadersBag(headers http.Header) Bag {
	bag := make(Bag)
	for key, values := range headers {
		if len(values) == 0 {
			continue
		}
		putBag(bag, key, values[0])
	}
	return bag
}

// BagFromValues 将任意字符串映射归一为 Bag，数组值取首个。
func BagFromValues(values map[string]any) Bag {
	bag := make(Bag)
	putValue := func(key string, value any) {
		switch typed := value.(type) {
		case []string:
			if len(typed) > 0 {
				putBag(bag, key, typed[0])
			}
		case []any:
			if len(typed) > 0 {
				if text, ok := typed[0].(string); ok {
					putBag(bag, key, text)
				}
			}
		case string:
			putBag(bag, key, typed)
		}
	}
	for key, value := range values {
		putValue(key, value)
	}
	return bag
}

// BagFromStringMap 将普通字符串映射归一为 Bag。
func BagFromStringMap(values map[string]string) Bag {
	bag := make(Bag, len(values))
	for key, value := range values {
		putBag(bag, key, value)
	}
	return bag
}

// BagFromStringSlices 将 http.Header / metadata 风格的多值映射归一为 Bag。
func BagFromStringSlices(values map[string][]string) Bag {
	bag := make(Bag, len(values))
	for key, items := range values {
		if len(items) > 0 {
			putBag(bag, key, items[0])
		}
	}
	return bag
}

// MetadataEntry 是一条 gRPC 风格的平铺元数据。
type MetadataEntry struct {
	Key   string
	Value string
}

// MetadataBag 将元数据条目序列归一为 Bag，同名键保留首个非空值。
func MetadataBag(entries []MetadataEntry) Bag {
	bag := make(Bag)
	for _, entry := range entries {
		putBag(bag, entry.Key, entry.Value)
	}
	return bag
}

func putBag(bag Bag, key, value string) {
	normalized := strings.ToLower(key)
	if _, exists := bag[normalized]; exists || value == "" {
		return
	}
	bag[normalized] = value
}

func filterRoles(value any) []string {
	items, ok := value.([]any)
	if !ok {
		if stringsItems, ok := value.([]string); ok {
			return append([]string{}, stringsItems...)
		}
		return []string{}
	}
	roles := make([]string, 0, len(items))
	for _, item := range items {
		if role, ok := item.(string); ok {
			roles = append(roles, role)
		}
	}
	return roles
}
