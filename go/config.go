package rbacbootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

const (
	// UnconfiguredOpen 是未配置 schema 的缺省姿态。
	UnconfiguredOpen = "open"
	// UnconfiguredClosed 是 fail-secure 的未配置姿态。
	UnconfiguredClosed = "closed"
)

var allowedConfigKeys = map[string]struct{}{
	"policy":             {},
	"exemptRoles":        {},
	"denyWriteRoles":     {},
	"unconfiguredPolicy": {},
}

// Config 是规范化后的引导信封。Policy 原样交给宿主，包内不解释其内部键。
type Config struct {
	Policy             map[string]any
	ExemptRoles        []string
	DenyWriteRoles     []string
	UnconfiguredPolicy string
}

// ValidationError 汇总一次配置校验发现的全部问题；校验失败时不会调用宿主门面。
type ValidationError struct {
	Issues []string
}

func (e *ValidationError) Error() string {
	return "引导配置校验失败: " + strings.Join(e.Issues, "；")
}

// Validate 校验引导信封并填默认值。policy 必须是对象或 null；角色数组必须全为
// 字符串；unconfiguredPolicy 仅接受小写 open/closed。policy 内部字段不校验、
// 不筛选、不改写，非法策略内容由宿主 SetRbac 在解析期 fail-fast。
func Validate(raw any) (Config, error) {
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return Config{}, &ValidationError{Issues: []string{"引导配置必须是 JSON 对象"}}
	}

	cfg := Config{
		ExemptRoles:        []string{},
		DenyWriteRoles:     []string{},
		UnconfiguredPolicy: UnconfiguredOpen,
	}
	issues := make([]string, 0, 4)

	unknown := make([]string, 0)
	for key := range obj {
		if _, allowed := allowedConfigKeys[key]; !allowed {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		issues = append(issues, "引导配置含未知键: "+strings.Join(unknown, ", "))
	}

	if value, exists := obj["policy"]; exists && value != nil {
		policy, ok := value.(map[string]any)
		if !ok {
			issues = append(issues, "引导配置 policy 必须是 JSON 对象或 null")
		} else {
			cfg.Policy = policy
		}
	}

	for _, field := range []struct {
		name string
		dst  *[]string
	}{
		{"exemptRoles", &cfg.ExemptRoles},
		{"denyWriteRoles", &cfg.DenyWriteRoles},
	} {
		value, exists := obj[field.name]
		if !exists {
			continue
		}
		roles, ok := parseStringArray(value)
		if !ok {
			issues = append(issues, fmt.Sprintf("引导配置 %s 必须是字符串数组", field.name))
			continue
		}
		*field.dst = roles
	}

	if value, exists := obj["unconfiguredPolicy"]; exists {
		policy, ok := value.(string)
		if !ok || (policy != UnconfiguredOpen && policy != UnconfiguredClosed) {
			issues = append(issues, `引导配置 unconfiguredPolicy 只能是 "open" 或 "closed"`)
		} else {
			cfg.UnconfiguredPolicy = policy
		}
	}

	if len(issues) > 0 {
		return Config{}, &ValidationError{Issues: issues}
	}
	return cfg, nil
}

func parseStringArray(value any) ([]string, bool) {
	if roles, ok := value.([]string); ok {
		return append([]string{}, roles...), true
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	roles := make([]string, len(items))
	for i, item := range items {
		role, ok := item.(string)
		if !ok {
			return nil, false
		}
		roles[i] = role
	}
	return roles, true
}

// ParseConfig 解析 JSON 配置并拒绝顶层重复键。encoding/json 默认会让后值覆盖
// 前值；这里显式报错，避免拼写/覆盖错误被静默吞掉。策略对象内部的重复键仍由
// 宿主策略解析器负责，本包不读取也不改写其语义。
func ParseConfig(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("解析引导配置 JSON 失败: %w", err)
	}
	delim, ok := token.(json.Delim)
	if !ok || delim != '{' {
		return nil, errors.New("引导配置必须是 JSON 对象")
	}

	obj := make(map[string]any)
	seen := make(map[string]struct{})
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("解析引导配置键失败: %w", err)
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, errors.New("引导配置含非字符串 JSON 键")
		}
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("引导配置含重复键: %s", key)
		}
		seen[key] = struct{}{}
		var value any
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("解析引导配置 %s 失败: %w", key, err)
		}
		obj[key] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("引导配置 JSON 结尾非法: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("引导配置 JSON 含多余的第二个值")
		}
		return nil, fmt.Errorf("引导配置 JSON 含多余内容: %w", err)
	}
	return obj, nil
}
