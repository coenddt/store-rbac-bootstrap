package rbacbootstrap

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"strings"
	"time"
)

// JWTOptions 对齐 Node identity.jwt 的选项。零值 Algorithm=HS256、
// Header=authorization、UserIDClaim=sub、RolesClaim=roles。
type JWTOptions struct {
	Secret      string
	Algorithm   string
	Header      string
	UserIDClaim string
	RolesClaim  string
	Now         func() time.Time
}

// JWT 构造 HS 系 JWT 解码器。Secret 必填，Algorithm 仅允许 HS256/384/512。
func JWT(opts JWTOptions) (Decoder, error) {
	if opts.Secret == "" {
		return nil, errors.New("identity.jwt 需要非空 secret")
	}
	if opts.Algorithm == "" {
		opts.Algorithm = "HS256"
	}
	newHash, err := jwtHash(opts.Algorithm)
	if err != nil {
		return nil, err
	}
	if opts.Header == "" {
		opts.Header = "authorization"
	}
	if opts.UserIDClaim == "" {
		opts.UserIDClaim = "sub"
	}
	if opts.RolesClaim == "" {
		opts.RolesClaim = "roles"
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	return func(_ context.Context, bag Bag) (*Identity, error) {
		raw := bag[strings.ToLower(opts.Header)]
		if raw == "" {
			return nil, nil
		}
		token := raw
		if strings.HasPrefix(raw, "Bearer ") {
			token = raw[len("Bearer "):]
		}
		payload, err := verifyJWT(token, opts.Secret, opts.Algorithm, newHash, opts.Now())
		if err != nil {
			return nil, fmt.Errorf("无效的 JWT 凭证: %w", err)
		}
		userID, ok := payload[opts.UserIDClaim].(string)
		if !ok || userID == "" {
			return nil, errors.New("JWT 缺非空 userId 声明")
		}
		return &Identity{UserID: userID, Roles: filterRoles(payload[opts.RolesClaim])}, nil
	}, nil
}

func jwtHash(algorithm string) (func() hash.Hash, error) {
	switch algorithm {
	case "HS256":
		return sha256.New, nil
	case "HS384":
		return sha512.New384, nil
	case "HS512":
		return sha512.New, nil
	default:
		return nil, fmt.Errorf("identity.jwt 首期仅支持 HS 系算法（收到 %s）", algorithm)
	}
}

func verifyJWT(token, secret, algorithm string, newHash func() hash.Hash, now time.Time) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil, errors.New("token 必须是三段紧凑 JWT")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("header 不是合法 base64url")
	}
	var header map[string]any
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, errors.New("header 不是合法 JSON")
	}
	if header["alg"] != algorithm {
		return nil, fmt.Errorf("签名算法不匹配: %v", header["alg"])
	}
	if typ, exists := header["typ"]; exists && typ != "JWT" {
		return nil, fmt.Errorf("不支持的 token 类型: %v", typ)
	}

	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(newHash, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	expected := mac.Sum(nil)
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("signature 不是合法 base64url")
	}
	if !hmac.Equal(signature, expected) {
		return nil, errors.New("签名校验失败")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("payload 不是合法 base64url")
	}
	decoder := json.NewDecoder(strings.NewReader(string(payloadBytes)))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, errors.New("payload 不是合法 JSON")
	}
	if err := validateJWTExpiry(payload["exp"], now); err != nil {
		return nil, err
	}
	return normalizeJWTClaims(payload), nil
}

func validateJWTExpiry(value any, now time.Time) error {
	if value == nil {
		return nil
	}
	number, ok := value.(json.Number)
	if !ok {
		return errors.New("exp 必须是数字")
	}
	seconds, err := number.Float64()
	if err != nil {
		return errors.New("exp 必须是数字")
	}
	if !now.Before(time.Unix(int64(seconds), 0)) {
		return errors.New("token 已过期")
	}
	return nil
}

func normalizeJWTClaims(payload map[string]any) map[string]any {
	for key, value := range payload {
		if number, ok := value.(json.Number); ok {
			if integer, err := number.Int64(); err == nil {
				payload[key] = integer
				continue
			}
			if floating, err := number.Float64(); err == nil {
				payload[key] = floating
				continue
			}
		}
	}
	return payload
}
