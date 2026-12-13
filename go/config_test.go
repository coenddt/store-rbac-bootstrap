package rbacbootstrap

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestValidateDefaultsAndFull(t *testing.T) {
	defaults, err := Validate(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Policy != nil || defaults.UnconfiguredPolicy != UnconfiguredOpen {
		t.Fatalf("缺省策略/姿态错误: %#v", defaults)
	}
	if len(defaults.ExemptRoles) != 0 || len(defaults.DenyWriteRoles) != 0 {
		t.Fatalf("缺省角色应为空切片: %#v", defaults)
	}

	policy := map[string]any{
		"mode": "overlay", "roles": map[string]any{}, "grants": []any{},
		"未知策略键": "原样保留", "condition": map[string]any{"$bad": true},
	}
	full, err := Validate(map[string]any{
		"policy":             policy,
		"exemptRoles":        []string{"super_admin"},
		"denyWriteRoles":     []any{"guest"},
		"unconfiguredPolicy": "closed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if full.UnconfiguredPolicy != "closed" || !reflect.DeepEqual(full.ExemptRoles, []string{"super_admin"}) {
		t.Fatalf("完整配置规范化错误: %#v", full)
	}
	if !reflect.DeepEqual(full.Policy, policy) {
		t.Fatalf("policy 被改写: got %#v want %#v", full.Policy, policy)
	}
}

func TestValidateRejectsInvalidEnvelope(t *testing.T) {
	cases := []struct {
		name     string
		raw      any
		contains []string
	}{
		{"nil", nil, []string{"JSON 对象"}},
		{"array", []any{}, []string{"JSON 对象"}},
		{"string", "{}", []string{"JSON 对象"}},
		{"unknown", map[string]any{"foo": 1, "bar": 2}, []string{"未知键", "bar, foo"}},
		{"policy array", map[string]any{"policy": []any{}}, []string{"policy"}},
		{"policy string", map[string]any{"policy": "x"}, []string{"policy"}},
		{"roles string", map[string]any{"exemptRoles": "a"}, []string{"exemptRoles"}},
		{"roles null", map[string]any{"denyWriteRoles": nil}, []string{"denyWriteRoles"}},
		{"roles mixed", map[string]any{"exemptRoles": []any{"a", 1}}, []string{"exemptRoles"}},
		{"bad policy posture", map[string]any{"unconfiguredPolicy": "OPEN"}, []string{"unconfiguredPolicy"}},
		{"null posture", map[string]any{"unconfiguredPolicy": nil}, []string{"unconfiguredPolicy"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Validate(tc.raw)
			if err == nil {
				t.Fatal("应校验失败")
			}
			var validation *ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("错误类型应为 ValidationError: %T", err)
			}
			for _, text := range tc.contains {
				if !strings.Contains(err.Error(), text) {
					t.Fatalf("错误 %q 不含 %q", err, text)
				}
			}
		})
	}
}

func TestValidateAggregatesAllEnvelopeIssues(t *testing.T) {
	_, err := Validate(map[string]any{
		"foo":                1,
		"exemptRoles":        "bad",
		"denyWriteRoles":     []any{1},
		"unconfiguredPolicy": "invalid",
	})
	if err == nil {
		t.Fatal("应失败")
	}
	for _, text := range []string{"foo", "exemptRoles", "denyWriteRoles", "unconfiguredPolicy"} {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("全量校验错误缺少 %s: %v", text, err)
		}
	}
}

func TestParseConfigRejectsDuplicateTopLevelKeys(t *testing.T) {
	_, err := ParseConfig([]byte(`{"exemptRoles":["a"],"exemptRoles":["b"]}`))
	if err == nil || !strings.Contains(err.Error(), "重复键: exemptRoles") {
		t.Fatalf("顶层重复键应显式失败，实际: %v", err)
	}
}

func TestParseConfigKeepsPolicyContentsOpaque(t *testing.T) {
	raw, err := ParseConfig([]byte(`{"policy":{"grants":[{"condition":{"a":1,"a":2}}],"reserved":true}}`))
	if err != nil {
		t.Fatalf("策略内部键不由引导层解释: %v", err)
	}
	policy := raw["policy"].(map[string]any)
	if policy["reserved"] != true {
		t.Fatalf("策略保留/未知键被丢弃: %#v", policy)
	}
}

func TestParseConfigRejectsMalformedAndTrailingValues(t *testing.T) {
	for _, data := range []string{
		``, `{`, `[]`, `null`, `{} {}`, `{"a":1} trailing`, `{"a":}`,
	} {
		t.Run(data, func(t *testing.T) {
			if _, err := ParseConfig([]byte(data)); err == nil {
				t.Fatalf("非法 JSON 应报错: %q", data)
			}
		})
	}
}

func TestLoadPropagatesSourceErrorVerbatim(t *testing.T) {
	sentinel := errors.New("source boom")
	_, err := Load(context.Background(), func(context.Context) (any, error) {
		return nil, sentinel
	})
	if !errors.Is(err, sentinel) || err != sentinel {
		t.Fatalf("读取错误应原样上抛，实际 %v", err)
	}
	if _, err := Load(context.Background(), nil); err == nil {
		t.Fatal("nil source 应报错")
	}
}
