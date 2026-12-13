package rbacbootstrap

import (
	"context"
	"errors"
	"strings"
)

// APIKeyOptions 对齐 Node identity.apiKey。Header 缺省 x-api-key；Lookup 必填。
type APIKeyOptions struct {
	Header string
	Lookup func(ctx context.Context, key string) (*Identity, error)
}

// APIKey 构造 API Key 解码器。无 key 时返回 (nil,nil)；lookup 的错误原样上抛。
func APIKey(opts APIKeyOptions) (Decoder, error) {
	if opts.Lookup == nil {
		return nil, errors.New("identity.apiKey 需要 lookup 回调")
	}
	header := opts.Header
	if header == "" {
		header = "x-api-key"
	}
	return func(ctx context.Context, bag Bag) (*Identity, error) {
		key := bag[strings.ToLower(header)]
		if key == "" {
			return nil, nil
		}
		identity, err := opts.Lookup(ctx, key)
		return normalizeLookupIdentity(identity, err)
	}, nil
}

// SessionOptions 对齐 Node identity.session。Cookie 是会话 cookie 名，缺省 sid。
type SessionOptions struct {
	Cookie string
	Lookup func(ctx context.Context, sessionID string) (*Identity, error)
}

// Session 从 bag 的 cookie 头解析指定 cookie，再调用 Lookup。
func Session(opts SessionOptions) (Decoder, error) {
	if opts.Lookup == nil {
		return nil, errors.New("identity.session 需要 lookup 回调")
	}
	cookie := opts.Cookie
	if cookie == "" {
		cookie = "sid"
	}
	return func(ctx context.Context, bag Bag) (*Identity, error) {
		sessionID := parseCookie(bag["cookie"], cookie)
		if sessionID == "" {
			return nil, nil
		}
		identity, err := opts.Lookup(ctx, sessionID)
		return normalizeLookupIdentity(identity, err)
	}, nil
}

func normalizeLookupIdentity(identity *Identity, err error) (*Identity, error) {
	if err != nil || identity == nil {
		return identity, err
	}
	if identity.UserID == "" {
		return nil, errors.New("身份 lookup 缺少非空 userId")
	}
	if identity.Roles == nil {
		copyIdentity := *identity
		copyIdentity.Roles = []string{}
		return &copyIdentity, nil
	}
	return identity, nil
}

func parseCookie(header, name string) string {
	for _, part := range strings.Split(header, ";") {
		index := strings.Index(part, "=")
		if index < 0 || strings.TrimSpace(part[:index]) != name {
			continue
		}
		value := strings.TrimSpace(part[index+1:])
		if value != "" {
			return value
		}
	}
	return ""
}
