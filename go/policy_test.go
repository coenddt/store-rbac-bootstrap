package rbacbootstrap

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func staticSource(cfg any) Source {
	return func(context.Context) (any, error) { return cfg, nil }
}

func newHandle(t *testing.T, store RBACStore, cfg any, schemas any) *Handle {
	t.Helper()
	handle, err := New(store, Options{Source: staticSource(cfg), Schemas: schemas})
	if err != nil {
		t.Fatal(err)
	}
	return handle
}

func TestStartFullConfigStrictOrder(t *testing.T) {
	store := newMockStore()
	policy := map[string]any{"mode": "overlay", "roles": map[string]any{}, "grants": []any{}}
	handle := newHandle(t, store, map[string]any{
		"policy": policy, "exemptRoles": []string{"a"},
		"denyWriteRoles": []any{"g"}, "unconfiguredPolicy": "closed",
	}, nil)
	result, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	assertNames(t, store.snapshotCalls(), []string{
		"setRbac", "setExemptRoles", "setDenyWriteRoles", "setUnconfiguredPolicy",
	})
	if len(result.Registered) != 0 || len(result.Skipped) != 0 {
		t.Fatalf("缺省注册结果应为空: %#v", result)
	}
}

func TestStartDefaults(t *testing.T) {
	store := newMockStore()
	handle := newHandle(t, store, map[string]any{}, false)
	if _, err := handle.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := store.snapshotCalls()
	if !isNilRbacCall(calls[0].value) {
		t.Fatalf("setRbac 缺省应为 nil map（JSON null）: %#v", calls[0].value)
	}
	if !reflect.DeepEqual(calls[1].value, []string{}) || !reflect.DeepEqual(calls[2].value, []string{}) {
		t.Fatalf("角色缺省应为空字符串切片: %#v", calls)
	}
	if calls[3].value != "open" {
		t.Fatalf("姿态缺省应为 open: %#v", calls[3].value)
	}
}

func TestInvalidConfigZeroFacadeCalls(t *testing.T) {
	for _, cfg := range []map[string]any{
		{"foo": 1}, {"unconfiguredPolicy": "x"}, {"exemptRoles": "a"},
	} {
		store := newMockStore()
		handle := newHandle(t, store, cfg, nil)
		if _, err := handle.Start(context.Background()); err == nil {
			t.Fatalf("非法配置应失败: %#v", cfg)
		}
		if calls := store.snapshotCalls(); len(calls) != 0 {
			t.Fatalf("校验失败不得调用门面: %#v", calls)
		}
	}
}

func TestSourceFailureZeroFacadeCalls(t *testing.T) {
	store := newMockStore()
	sentinel := errors.New("boom")
	handle, err := New(store, Options{Source: func(context.Context) (any, error) {
		return nil, sentinel
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handle.Start(context.Background()); err != sentinel {
		t.Fatalf("源错误应原样上抛: %v", err)
	}
	if len(store.snapshotCalls()) != 0 {
		t.Fatal("源失败不得调用门面")
	}
}

func TestRbacFailureStopsBeforeSchemasAndOtherFacades(t *testing.T) {
	store := newMockStore()
	sentinel := errors.New("RBAC 策略非法")
	store.failRbac = sentinel
	handle := newHandle(t, store, map[string]any{
		"policy": map[string]any{"mode": "bogus"}, "exemptRoles": []string{"a"},
	}, Schemas())
	_, err := handle.Start(context.Background())
	if !errors.Is(err, sentinel) {
		t.Fatalf("应保留宿主原错误: %v", err)
	}
	calls := store.snapshotCalls()
	if len(calls) != 1 || calls[0].name != "setRbac" {
		t.Fatalf("setRbac 失败后必须零后续副作用: %#v", calls)
	}
	if store.listCalls != 0 || len(store.order) != 0 {
		t.Fatal("setRbac 失败后不得检查/注册 schema")
	}
}

func TestLaterFacadeFailureStopsSequence(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*mockStore, error)
		want string
	}{
		{"exempt", func(s *mockStore, err error) { s.failExempt = err }, "setExemptRoles"},
		{"deny", func(s *mockStore, err error) { s.failDeny = err }, "setDenyWriteRoles"},
		{"unconfigured", func(s *mockStore, err error) { s.failUnconfigured = err }, "setUnconfiguredPolicy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMockStore()
			sentinel := errors.New(tc.name + " failed")
			tc.set(store, sentinel)
			_, err := Apply(context.Background(), store, map[string]any{}, nil)
			if !errors.Is(err, sentinel) || err != sentinel {
				t.Fatalf("宿主错误应原样返回: %v", err)
			}
			calls := store.snapshotCalls()
			if calls[len(calls)-1].name != tc.want {
				t.Fatalf("最后调用应为 %s: %#v", tc.want, calls)
			}
			if len(calls) != map[string]int{"exempt": 2, "deny": 3, "unconfigured": 4}[tc.name] {
				t.Fatalf("失败后不得继续后续门面: %#v", calls)
			}
		})
	}
}

func TestReloadReplaysWithoutClearingRbac(t *testing.T) {
	store := newMockStore()
	handle := newHandle(t, store, map[string]any{"exemptRoles": []string{"a"}}, nil)
	if _, err := handle.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := len(store.snapshotCalls())
	if _, err := handle.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := store.snapshotCalls()
	if len(calls) != before+4 {
		t.Fatalf("reload 应只增加四条调用，before=%d got=%d", before, len(calls))
	}
	if calls[before].name != "setRbac" || !isNilRbacCall(calls[before].value) {
		t.Fatalf("reload 首条必须直接注入当前配置，不得额外清空: %#v", calls[before])
	}
}

func TestReloadFailureDoesNotClearFirst(t *testing.T) {
	store := newMockStore()
	sentinel := errors.New("RBAC 策略非法")
	handle := newHandle(t, store, map[string]any{
		"policy": map[string]any{"mode": "bogus"},
	}, nil)
	store.failRbac = sentinel
	if _, err := handle.Reload(context.Background()); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	calls := store.snapshotCalls()
	if len(calls) != 1 || calls[0].name != "setRbac" || isNilRbacCall(calls[0].value) {
		t.Fatalf("失败 reload 首条必须是新策略，不得先 setRbac(nil): %#v", calls)
	}
}

func TestPackageLevelAliases(t *testing.T) {
	store := newMockStore()
	handle, err := Create(store, Options{Source: staticSource(map[string]any{})})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Reload(context.Background(), handle); err != nil {
		t.Fatal(err)
	}
	if _, err := Reload(context.Background(), nil); err == nil {
		t.Fatal("nil handle 应报错")
	}
	if err := Close(nil); err == nil {
		t.Fatal("nil close handle 应报错")
	}
}

func TestNewValidatesStoreSourceAndSchemas(t *testing.T) {
	if _, err := New(nil, Options{}); err == nil || !strings.Contains(err.Error(), "store") {
		t.Fatalf("nil store 应报错: %v", err)
	}
	var nilStore *mockStore
	if _, err := New(nilStore, Options{}); err == nil {
		t.Fatal("typed nil store 应报错")
	}
	if _, err := New(missingDenyStore{}, Options{Source: staticSource(map[string]any{})}); err == nil ||
		!strings.Contains(err.Error(), "SetDenyWriteRoles") {
		t.Fatalf("缺门面错误应含方法名: %v", err)
	}
	if _, err := New(newMockStore(), Options{}); err == nil || !strings.Contains(err.Error(), "Source") {
		t.Fatalf("nil source 应报错: %v", err)
	}
	for _, schemas := range []any{
		"bad", true, []any{nil}, []any{map[string]any{}},
		[]any{map[string]any{"name": ""}},
		[]any{map[string]any{"name": 1}},
	} {
		_, err := New(newMockStore(), Options{Source: staticSource(map[string]any{}), Schemas: schemas})
		if err == nil {
			t.Fatalf("非法 schemas 应报错: %#v", schemas)
		}
	}
}

func TestSchemaFacadesOnlyRequiredWhenEffective(t *testing.T) {
	// 用仅四门面的类型验证条件化校验。
	rbacOnly := &rbacOnlyStore{rbac: newBaseStore()}
	handle, err := New(rbacOnly, Options{Source: staticSource(map[string]any{})})
	if err != nil {
		t.Fatalf("无 schema 时不应要求注册门面: %v", err)
	}
	if _, err := handle.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err = New(rbacOnly, Options{Source: staticSource(map[string]any{}), Schemas: Schemas()})
	if err == nil || !strings.Contains(err.Error(), "ListSchemas") {
		t.Fatalf("有 schema 时应明确缺存在性门面: %v", err)
	}
}

type rbacOnlyStore struct{ rbac RBACStore }

func (s *rbacOnlyStore) SetRbac(policy map[string]any) error {
	return s.rbac.SetRbac(policy)
}

func (s *rbacOnlyStore) SetExemptRoles(roles []string) error {
	return s.rbac.SetExemptRoles(roles)
}

func (s *rbacOnlyStore) SetDenyWriteRoles(roles []string) error {
	return s.rbac.SetDenyWriteRoles(roles)
}

func (s *rbacOnlyStore) SetUnconfiguredPolicy(policy string) error {
	return s.rbac.SetUnconfiguredPolicy(policy)
}

func isNilRbacCall(value any) bool {
	policy, ok := value.(map[string]any)
	return ok && policy == nil
}

func assertNames(t *testing.T, calls []recordedCall, want []string) {
	t.Helper()
	got := make([]string, len(calls))
	for i, call := range calls {
		got[i] = call.name
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("调用序列不符: got %#v want %#v", got, want)
	}
}
