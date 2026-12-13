package rbacbootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

type conformanceCases struct {
	Config struct {
		Full            conformanceConfigCase  `json:"full"`
		Defaults        conformanceConfigCase  `json:"defaults"`
		UnknownKey      conformanceInvalidCase `json:"unknown_key"`
		BadUnconfigured conformanceInvalidCase `json:"bad_unconfigured_policy"`
		BadExemptRoles  conformanceInvalidCase `json:"bad_exempt_roles"`
	} `json:"config"`
	Reload struct {
		ExpectedCalls map[string][][]any `json:"expected_calls"`
	} `json:"reload"`
	Schemas struct {
		Names       []string `json:"names"`
		Collections []string `json:"collections"`
		FirstStart  struct {
			Registered []string `json:"registered"`
			Skipped    []string `json:"skipped"`
		} `json:"first_start"`
		SecondStart struct {
			Registered []string `json:"registered"`
			Skipped    []string `json:"skipped"`
		} `json:"second_start"`
	} `json:"schemas"`
	Identity struct {
		NullClear []struct {
			Kind string            `json:"kind"`
			Bag  map[string]string `json:"bag"`
		} `json:"null_clear"`
		JWTPayload struct {
			Claims   map[string]any `json:"claims"`
			Expected struct {
				UserID string   `json:"userId"`
				Roles  []string `json:"roles"`
			} `json:"expected"`
		} `json:"jwt_payload"`
		JWTRolesDefault struct {
			Claims   map[string]any `json:"claims"`
			Expected struct {
				UserID string   `json:"userId"`
				Roles  []string `json:"roles"`
			} `json:"expected"`
		} `json:"jwt_roles_default"`
		BagLowercase struct {
			Headers        map[string]string `json:"headers"`
			ExpectedBagKey string            `json:"expected_bag_key"`
		} `json:"bag_lowercase"`
		UnknownSkin struct {
			Skin string `json:"skin"`
		} `json:"unknown_skin"`
	} `json:"identity"`
}

type conformanceConfigCase struct {
	Input         map[string]any `json:"input"`
	ExpectedCalls [][]any        `json:"expected_calls"`
}

type conformanceInvalidCase struct {
	Input             map[string]any `json:"input"`
	ErrorContains     string         `json:"error_contains"`
	ExpectedCallCount int            `json:"expected_call_count"`
}

func loadConformance(t *testing.T) conformanceCases {
	t.Helper()
	data, err := os.ReadFile("../conformance/cases.json")
	if err != nil {
		t.Fatalf("读取共享 conformance 失败: %v", err)
	}
	var cases conformanceCases
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("解析共享 conformance 失败: %v", err)
	}
	return cases
}

func TestConformanceConfigFullAndDefaults(t *testing.T) {
	cases := loadConformance(t)
	for name, tc := range map[string]conformanceConfigCase{
		"full": cases.Config.Full, "defaults": cases.Config.Defaults,
	} {
		t.Run(name, func(t *testing.T) {
			store := newMockStore()
			handle := newHandle(t, store, tc.Input, nil)
			if _, err := handle.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			assertConformanceCalls(t, store.snapshotCalls(), tc.ExpectedCalls)
		})
	}
}

func TestConformanceInvalidConfigsZeroCalls(t *testing.T) {
	cases := loadConformance(t)
	entries := map[string]conformanceInvalidCase{
		"unknown_key":             cases.Config.UnknownKey,
		"bad_unconfigured_policy": cases.Config.BadUnconfigured,
		"bad_exempt_roles":        cases.Config.BadExemptRoles,
	}
	for name, tc := range entries {
		t.Run(name, func(t *testing.T) {
			store := newMockStore()
			handle := newHandle(t, store, tc.Input, nil)
			_, err := handle.Start(context.Background())
			if err == nil {
				t.Fatal("应抛错")
			}
			if tc.ErrorContains != "" && !strings.Contains(err.Error(), tc.ErrorContains) {
				t.Fatalf("错误 %q 不含 %q", err, tc.ErrorContains)
			}
			if len(store.snapshotCalls()) != tc.ExpectedCallCount {
				t.Fatalf("门面调用数 = %d，期望 %d", len(store.snapshotCalls()), tc.ExpectedCallCount)
			}
		})
	}
}

func TestConformanceReloadReplaysStart(t *testing.T) {
	cases := loadConformance(t)
	store := newMockStore()
	handle := newHandle(t, store, map[string]any{}, nil)
	if _, err := handle.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := len(store.snapshotCalls())
	if _, err := handle.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertConformanceCalls(t, store.snapshotCalls()[before:], cases.Reload.ExpectedCalls["node"])
}

func TestConformanceSchemas(t *testing.T) {
	cases := loadConformance(t)
	defs := Schemas()
	names := make([]string, len(defs))
	collections := make([]string, len(defs))
	for i, defn := range defs {
		names[i] = defn["name"].(string)
		collections[i] = defn["collection"].(string)
	}
	if !reflect.DeepEqual(names, cases.Schemas.Names) || !reflect.DeepEqual(collections, cases.Schemas.Collections) {
		t.Fatalf("参考定义不符: names=%#v collections=%#v", names, collections)
	}
	defs[0]["name"] = "Mutated"
	if Schemas()[0]["name"] != cases.Schemas.Names[0] {
		t.Fatal("参考定义必须深拷贝")
	}

	store := newMockStore()
	handle := newHandle(t, store, map[string]any{}, nil)
	result, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Registered) != 0 || len(result.Skipped) != 0 || len(store.order) != 0 {
		t.Fatalf("缺省不得注册: %#v %#v", result, store.order)
	}

	store = newMockStore()
	handle = newHandle(t, store, map[string]any{}, Schemas())
	first, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Registered, cases.Schemas.FirstStart.Registered) ||
		!reflect.DeepEqual(first.Skipped, cases.Schemas.FirstStart.Skipped) {
		t.Fatalf("首轮结果不符: %#v", first)
	}
	second, err := handle.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(second.Registered, cases.Schemas.SecondStart.Registered) ||
		!reflect.DeepEqual(second.Skipped, cases.Schemas.SecondStart.Skipped) {
		t.Fatalf("次轮结果不符: %#v", second)
	}
}

func TestConformanceIdentity(t *testing.T) {
	cases := loadConformance(t)
	ctx := context.Background()
	nullLookup := func(context.Context, string) (*Identity, error) { return nil, nil }
	jwtDecoder, err := JWT(JWTOptions{Secret: "conformance-secret"})
	if err != nil {
		t.Fatal(err)
	}
	decoders := map[string]Decoder{}
	decoders["jwt"] = jwtDecoder
	decoders["api_key"], _ = APIKey(APIKeyOptions{Lookup: nullLookup})
	decoders["session"], _ = Session(SessionOptions{Lookup: nullLookup})
	for _, entry := range cases.Identity.NullClear {
		identity, err := decoders[entry.Kind](ctx, Bag(entry.Bag))
		if err != nil || identity != nil {
			t.Fatalf("%s 空 bag 必须 nil,nil: %#v %v", entry.Kind, identity, err)
		}
	}

	for name, tc := range map[string]struct {
		claims   map[string]any
		expected struct {
			UserID string   `json:"userId"`
			Roles  []string `json:"roles"`
		}
	}{
		"payload":      {cases.Identity.JWTPayload.Claims, cases.Identity.JWTPayload.Expected},
		"rolesDefault": {cases.Identity.JWTRolesDefault.Claims, cases.Identity.JWTRolesDefault.Expected},
	} {
		t.Run(name, func(t *testing.T) {
			token := signTestJWT(t, "HS256", "conformance-secret", tc.claims)
			identity, err := jwtDecoder(ctx, Bag{"authorization": "Bearer " + token})
			if err != nil {
				t.Fatal(err)
			}
			if identity.UserID != tc.expected.UserID || !reflect.DeepEqual(identity.Roles, tc.expected.Roles) {
				t.Fatalf("JWT 上下文不符: %#v want %s/%#v", identity, tc.expected.UserID, tc.expected.Roles)
			}
		})
	}

	badToken := signTestJWT(t, "HS256", "other-secret", map[string]any{"sub": "u"})
	if _, err := jwtDecoder(ctx, Bag{"authorization": badToken}); err == nil {
		t.Fatal("错误签名应报普通错误")
	}

	var captured Bag
	spy := func(_ context.Context, bag Bag) (*Identity, error) { captured = bag; return nil, nil }
	provider, err := Adapt("store-api", spy)
	if err != nil {
		t.Fatal(err)
	}
	headers := make(http.Header)
	for key, value := range cases.Identity.BagLowercase.Headers {
		headers[key] = []string{value}
	}
	if _, err := provider(ctx, headers); err != nil {
		t.Fatal(err)
	}
	if _, ok := captured[cases.Identity.BagLowercase.ExpectedBagKey]; !ok {
		t.Fatalf("bag 缺小写键 %s: %#v", cases.Identity.BagLowercase.ExpectedBagKey, captured)
	}
	if _, err := Adapt(cases.Identity.UnknownSkin.Skin, spy); err == nil {
		t.Fatal("未知皮名应报错")
	}
}

func assertConformanceCalls(t *testing.T, calls []recordedCall, expected [][]any) {
	t.Helper()
	if len(calls) != len(expected) {
		t.Fatalf("调用数 %d，期望 %d: %#v", len(calls), len(expected), calls)
	}
	for i, expectedCall := range expected {
		name := expectedCall[0].(string)
		if calls[i].name != name {
			t.Fatalf("第 %d 个门面 = %s，期望 %s", i, calls[i].name, name)
		}
		actualJSON, _ := json.Marshal(calls[i].value)
		expectedJSON, _ := json.Marshal(expectedCall[1])
		var actualValue, expectedValue any
		_ = json.Unmarshal(actualJSON, &actualValue)
		_ = json.Unmarshal(expectedJSON, &expectedValue)
		if !reflect.DeepEqual(actualValue, expectedValue) {
			t.Fatalf("第 %d 次 %s 参数不符: got %s want %s", i, name, actualJSON, expectedJSON)
		}
	}
}
