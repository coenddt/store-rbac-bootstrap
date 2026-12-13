package rbacbootstrap

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSchemasReferenceDefinitionAndDeepCopy(t *testing.T) {
	defs := Schemas()
	if len(defs) != 2 || defs[0]["name"] != "RbacRole" || defs[1]["name"] != "RbacGrant" {
		t.Fatalf("参考定义名称错误: %#v", defs)
	}
	if defs[0]["collection"] != "__rbac_roles" || defs[1]["collection"] != "__rbac_grants" {
		t.Fatalf("参考定义集合错误: %#v", defs)
	}
	if defs[0]["read"] != nil || !reflect.DeepEqual(defs[0]["write"], []any{}) {
		t.Fatalf("read/write 空语义错误: %#v", defs[0])
	}
	relation := defs[1]["relations"].(map[string]any)["roleDef"].(map[string]any)
	if relation["read"] != nil {
		t.Fatalf("关系 read 应为 nil: %#v", relation)
	}
	defs[0]["name"] = "Mutated"
	defs[0]["fields"].(map[string]any)["name"].(map[string]any)["type"] = "number"
	again := Schemas()
	if again[0]["name"] != "RbacRole" || again[0]["fields"].(map[string]any)["name"].(map[string]any)["type"] != "string" {
		t.Fatal("Schemas 必须返回深拷贝")
	}
}

func TestRegisterIdempotentWithListSchemas(t *testing.T) {
	store := newMockStore()
	handle := newHandle(t, store, map[string]any{}, Schemas())
	first, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Registered, []string{"RbacRole", "RbacGrant"}) || len(first.Skipped) != 0 {
		t.Fatalf("首轮注册结果错误: %#v", first)
	}
	if store.listCalls != 1 {
		t.Fatalf("每轮应只 ListSchemas 一次，实际 %d", store.listCalls)
	}
	second, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Registered) != 0 || !reflect.DeepEqual(second.Skipped, []string{"RbacRole", "RbacGrant"}) {
		t.Fatalf("次轮应全部 skipped: %#v", second)
	}
	if len(store.order) != 2 {
		t.Fatalf("不得重复注册: %#v", store.order)
	}
}

func TestRegisterPrefersHasAndHasWithError(t *testing.T) {
	store := &hasStore{newMockStore()}
	handle := newHandle(t, store, map[string]any{}, Schemas())
	if _, err := handle.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.listCalls != 0 {
		t.Fatal("有 Has 时不应调用 ListSchemas")
	}

	errorReader := &hasErrorStore{mockStore: newMockStore()}
	handle = newHandle(t, errorReader, map[string]any{}, Schemas()[:1])
	if _, err := handle.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	errorReader.err = errors.New("has failed")
	if _, err := handle.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "has failed") {
		t.Fatalf("Has 错误不得静默当作不存在: %v", err)
	}
}

func TestListSchemasFailureStopsBeforeRegister(t *testing.T) {
	store := newMockStore()
	store.failList = errors.New("list down")
	_, err := Apply(context.Background(), store, map[string]any{}, Schemas())
	if err == nil || !errors.Is(err, store.failList) {
		t.Fatalf("ListSchemas 错误应保留: %v", err)
	}
	if store.registerCalls != 0 {
		t.Fatal("列表失败后不得注册")
	}
}

func TestPerDefinitionFailureRollsBackAttemptedNames(t *testing.T) {
	store := newMockStore()
	store.failRegisterAt = 2
	store.registerErr = errors.New("注入失败")
	_, err := Apply(context.Background(), store, map[string]any{}, Schemas())
	if err == nil || err.Error() != "注入失败" {
		t.Fatalf("主错误文案应保持原样: %v", err)
	}
	if store.has("RbacRole") || store.has("RbacGrant") {
		t.Fatalf("补偿后不得残留: %#v", store.order)
	}
	unregisters := callsNamed(store.snapshotCalls(), "unregister")
	if !reflect.DeepEqual(unregisters, []string{"RbacRole", "RbacGrant"}) {
		t.Fatalf("应按整份 attempted 补偿: %#v", unregisters)
	}
}

func TestRollbackWithoutUnregisterReportsResidual(t *testing.T) {
	store := struct {
		*baseStore
		noUnregister
	}{newBaseStore(), noUnregister{}}
	store.failRegisterAt = 2
	store.registerErr = errors.New("注入失败")
	_, err := Apply(context.Background(), store, map[string]any{}, Schemas())
	var registrationErr *SchemaRegistrationError
	if !errors.As(err, &registrationErr) {
		t.Fatalf("应有残留诊断类型: %T %v", err, err)
	}
	if !reflect.DeepEqual(registrationErr.Attempted, []string{"RbacRole", "RbacGrant"}) ||
		!reflect.DeepEqual(registrationErr.Registered, []string{"RbacRole", "RbacGrant"}) {
		t.Fatalf("attempted/registered 错误: %#v", registrationErr)
	}
	if registrationErr.Error() != "注入失败" || !errors.Is(err, store.registerErr) {
		t.Fatalf("原错误链/文案不得改写: %v", err)
	}
}

type noUnregister struct{}

func TestRollbackFailureKeepsCauseAndRollbackErrors(t *testing.T) {
	store := newMockStore()
	store.failRegisterAt = 1
	store.registerErr = errors.New("注入失败")
	store.failUnregister = true
	_, err := Apply(context.Background(), store, map[string]any{}, Schemas())
	var registrationErr *SchemaRegistrationError
	if !errors.As(err, &registrationErr) {
		t.Fatal(err)
	}
	if len(registrationErr.Registered) != 2 || len(registrationErr.RollbackErrors) != 2 {
		t.Fatalf("补偿失败必须如实报告: %#v", registrationErr)
	}
	if len(registrationErr.Unwrap()) != 3 {
		t.Fatalf("Unwrap 应含主错误和两个补偿错误: %#v", registrationErr.Unwrap())
	}
}

func TestBatchRegisterSuccessFailureAndReplay(t *testing.T) {
	store := &batchStore{mockStore: newMockStore()}
	handle := newHandle(t, store, map[string]any{}, Schemas())
	result, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Registered, []string{"RbacRole", "RbacGrant"}) || len(store.batchCalls) != 1 {
		t.Fatalf("应单次批量注册: %#v, batches=%#v", result, store.batchCalls)
	}
	calls := store.snapshotCalls()
	if names := callNames(calls); !reflect.DeepEqual(names[:2], []string{"setRbac", "registerBatch"}) {
		t.Fatalf("批量注册应紧跟 setRbac: %#v", names)
	}

	failing := &batchStore{mockStore: newMockStore(), batchErr: errors.New("宿主原文案")}
	_, err = failing.StartWithSchemasForTest()
	if err == nil {
		t.Fatal("批量失败应报错")
	}
	if !errors.Is(err, failing.batchErr) {
		t.Fatalf("应保留批量主错误: %v", err)
	}
	if failing.has("RbacRole") || failing.has("RbacGrant") {
		t.Fatal("批量失败后不应有注册残留")
	}
}

func TestApplyRejectsInvalidSchemaBeforeRbac(t *testing.T) {
	store := newMockStore()
	_, err := Apply(context.Background(), store, map[string]any{}, []any{map[string]any{}})
	if err == nil {
		t.Fatal("非法 schema 应失败")
	}
	if len(store.snapshotCalls()) != 0 {
		t.Fatal("schema 构造期错误不得触发任何写门面")
	}
}

func callsNamed(calls []recordedCall, name string) []string {
	var out []string
	for _, call := range calls {
		if call.name == name {
			out = append(out, call.value.(string))
		}
	}
	return out
}

func callNames(calls []recordedCall) []string {
	out := make([]string, len(calls))
	for i, call := range calls {
		out[i] = call.name
	}
	return out
}

// StartWithSchemasForTest 仅供批量失败测试构造完整 handle。
func (s *batchStore) StartWithSchemasForTest() (RegistrationResult, error) {
	h, err := New(s, Options{Source: staticSource(map[string]any{}), Schemas: Schemas()})
	if err != nil {
		return RegistrationResult{}, err
	}
	return h.Start(context.Background())
}
