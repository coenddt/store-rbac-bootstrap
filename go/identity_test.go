package rbacbootstrap

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testJWTSecret = "test-secret"

func TestJWTNoCredentialAndValidClaims(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	decode, err := JWT(JWTOptions{Secret: testJWTSecret, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := decode(context.Background(), Bag{})
	if err != nil || identity != nil {
		t.Fatalf("无凭证必须严格 nil,nil: %#v %v", identity, err)
	}
	token := signTestJWT(t, "HS256", testJWTSecret, map[string]any{
		"sub": "u1", "roles": []any{"editor", 1, "auditor"}, "exp": now.Add(time.Hour).Unix(),
	})
	identity, err = decode(context.Background(), Bag{"authorization": "Bearer " + token})
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != "u1" || !reflect.DeepEqual(identity.Roles, []string{"editor", "auditor"}) {
		t.Fatalf("JWT 上下文错误: %#v", identity)
	}

	noRoles := signTestJWT(t, "HS256", testJWTSecret, map[string]any{"sub": "u2"})
	identity, err = decode(context.Background(), Bag{"authorization": noRoles})
	if err != nil || len(identity.Roles) != 0 {
		t.Fatalf("roles 缺省应为空: %#v %v", identity, err)
	}
}

func TestJWTRejectsInvalidTokensAndMissingUser(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	decode, _ := JWT(JWTOptions{Secret: testJWTSecret, Now: func() time.Time { return now }})
	cases := map[string]string{
		"wrong signature": signTestJWT(t, "HS256", "other", map[string]any{"sub": "u"}),
		"expired": signTestJWT(t, "HS256", testJWTSecret, map[string]any{
			"sub": "u", "exp": now.Add(-time.Second).Unix(),
		}),
		"wrong alg":    signTestJWT(t, "HS384", testJWTSecret, map[string]any{"sub": "u"}),
		"malformed":    "not-a-jwt",
		"missing user": signTestJWT(t, "HS256", testJWTSecret, map[string]any{"roles": []string{}}),
		"empty user":   signTestJWT(t, "HS256", testJWTSecret, map[string]any{"sub": ""}),
	}
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			identity, err := decode(context.Background(), Bag{"authorization": token})
			if err == nil || identity != nil {
				t.Fatalf("无效凭证应返回 nil,error: %#v %v", identity, err)
			}
			if strings.Contains(err.Error(), "ERR_") {
				t.Fatalf("不得发明错误前缀: %v", err)
			}
		})
	}
}

func TestJWTAllSupportedAlgorithmsAndOptions(t *testing.T) {
	for _, algorithm := range []string{"HS256", "HS384", "HS512"} {
		t.Run(algorithm, func(t *testing.T) {
			decode, err := JWT(JWTOptions{
				Secret: testJWTSecret, Algorithm: algorithm, Header: "X-Auth",
				UserIDClaim: "uid", RolesClaim: "groups",
			})
			if err != nil {
				t.Fatal(err)
			}
			token := signTestJWT(t, algorithm, testJWTSecret, map[string]any{
				"uid": "u9", "groups": []string{"g1"},
			})
			identity, err := decode(context.Background(), Bag{"x-auth": "Bearer " + token})
			if err != nil || identity.UserID != "u9" || identity.Roles[0] != "g1" {
				t.Fatalf("自定义 claims/header 失败: %#v %v", identity, err)
			}
		})
	}
	if _, err := JWT(JWTOptions{}); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("缺 secret 应报错: %v", err)
	}
	if _, err := JWT(JWTOptions{Secret: "s", Algorithm: "RS256"}); err == nil || !strings.Contains(err.Error(), "HS") {
		t.Fatalf("非 HS 算法应拒绝: %v", err)
	}
}

func TestLookupIdentityRequiresUserAndNormalizesRoles(t *testing.T) {
	identity, err := normalizeLookupIdentity(&Identity{UserID: ""}, nil)
	if err == nil || identity != nil {
		t.Fatalf("empty userId must fail: %#v %v", identity, err)
	}
	original := &Identity{UserID: "u"}
	normalized, err := normalizeLookupIdentity(original, nil)
	if err != nil || normalized.Roles == nil || len(normalized.Roles) != 0 {
		t.Fatalf("roles normalization: %#v %v", normalized, err)
	}
	if original.Roles != nil {
		t.Fatal("不得修改 lookup 返回的原对象")
	}
}

func TestAPIKeyAndSessionLookupSemantics(t *testing.T) {
	permissionErr := errors.New("host permission error")
	apiKey, err := APIKey(APIKeyOptions{Lookup: func(_ context.Context, key string) (*Identity, error) {
		if key == "good" {
			return &Identity{UserID: "u", Roles: []string{"r"}}, nil
		}
		if key == "denied" {
			return nil, permissionErr
		}
		return nil, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if identity, err := apiKey(ctx, Bag{}); err != nil || identity != nil {
		t.Fatalf("无 key 应 null: %#v %v", identity, err)
	}
	if identity, _ := apiKey(ctx, Bag{"x-api-key": "bad"}); identity != nil {
		t.Fatal("lookup nil 应返回 nil")
	}
	if identity, _ := apiKey(ctx, Bag{"x-api-key": "good"}); identity.UserID != "u" {
		t.Fatalf("API key 命中失败: %#v", identity)
	}
	if _, err := apiKey(ctx, Bag{"x-api-key": "denied"}); err != permissionErr {
		t.Fatalf("lookup 错误必须原样上抛: %v", err)
	}

	session, err := Session(SessionOptions{Lookup: func(_ context.Context, sid string) (*Identity, error) {
		if sid == "s1" {
			return &Identity{UserID: "session-user"}, nil
		}
		return nil, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if identity, err := session(ctx, Bag{}); err != nil || identity != nil {
		t.Fatalf("无 cookie 应 null: %#v %v", identity, err)
	}
	identity, err := session(ctx, Bag{"cookie": "other=1; sid=s1; z=2"})
	if err != nil || identity.UserID != "session-user" {
		t.Fatalf("多 cookie 解析失败: %#v %v", identity, err)
	}
	if identity, _ := session(ctx, Bag{"cookie": "sid=nope"}); identity != nil {
		t.Fatal("未知 session 应 null")
	}
	if _, err := APIKey(APIKeyOptions{}); err == nil {
		t.Fatal("缺 lookup 应报错")
	}
	if _, err := Session(SessionOptions{}); err == nil {
		t.Fatal("缺 lookup 应报错")
	}
}

func TestBagExtractionAndAdapt(t *testing.T) {
	header := http.Header{}
	header.Add("Authorization", "Bearer first")
	header.Add("Authorization", "Bearer second")
	bag := HeadersBag(header)
	if bag["authorization"] != "Bearer first" {
		t.Fatalf("HTTP 头应小写并取首值: %#v", bag)
	}
	metadata := MetadataBag([]MetadataEntry{{Key: "X-API-Key", Value: "k"}, {Key: "x-api-key", Value: "second"}})
	if metadata["x-api-key"] != "k" {
		t.Fatalf("metadata 应小写并取首值: %#v", metadata)
	}

	var captured Bag
	decode := func(_ context.Context, bag Bag) (*Identity, error) {
		captured = bag
		return nil, nil
	}
	provider, err := Adapt("store-api", decode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider(context.Background(), &http.Request{Header: header}); err != nil {
		t.Fatal(err)
	}
	if captured["authorization"] != "Bearer first" {
		t.Fatalf("store-api 适配失败: %#v", captured)
	}

	provider, _ = Adapt("store-grpc", decode)
	if _, err := provider(context.Background(), []MetadataEntry{{Key: "authorization", Value: "t"}}); err != nil {
		t.Fatal(err)
	}
	if captured["authorization"] != "t" {
		t.Fatalf("store-grpc 适配失败: %#v", captured)
	}

	provider, _ = Adapt("store-graphql", decode)
	carrier := GraphQLCarrier{Request: &http.Request{Header: header}, ServerContext: struct{}{}}
	if _, err := provider(context.Background(), carrier); err != nil {
		t.Fatal(err)
	}
	if captured["authorization"] != "Bearer first" {
		t.Fatalf("store-graphql 适配失败: %#v", captured)
	}
	if _, err := provider(context.Background(), map[string]any{
		"request": map[string]any{"headers": map[string]any{"X-API-Key": []any{"nested"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if captured["x-api-key"] != "nested" {
		t.Fatalf("GraphQL map request.headers 适配失败: %#v", captured)
	}

	metadataProvider, _ := Adapt("store-grpc", decode)
	if _, err := metadataProvider(context.Background(), map[string]string{"Authorization": "map-token"}); err != nil {
		t.Fatal(err)
	}
	if captured["authorization"] != "map-token" {
		t.Fatalf("map[string]string metadata 适配失败: %#v", captured)
	}

	if _, err := Adapt("unknown", decode); err == nil || !strings.Contains(err.Error(), "未知皮名") {
		t.Fatalf("未知皮名应构造期报错: %v", err)
	}
	if _, err := Adapt("store-api", nil); err == nil {
		t.Fatal("nil decoder 应报错")
	}
}

func TestAdaptAlwaysClearsWithoutCredential(t *testing.T) {
	decode, _ := JWT(JWTOptions{Secret: testJWTSecret})
	provider, _ := Adapt("store-api", decode)
	for _, carrier := range []any{nil, &http.Request{}, http.Header{}, map[string]any{}} {
		identity, err := provider(context.Background(), carrier)
		if err != nil || identity != nil {
			t.Fatalf("无凭证必须返回 nil,nil: carrier=%T identity=%#v err=%v", carrier, identity, err)
		}
	}
}
