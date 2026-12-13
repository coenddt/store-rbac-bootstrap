package rbacbootstrap

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

// Source 读取一份原始引导配置。读取错误必须原样返回，Handle 不会吞错。
type Source func(ctx context.Context) (any, error)

// File 返回本地 JSON 策略源。文件不存在、读取失败或 JSON 非法都显式返回错误。
func File(path string) Source {
	return func(ctx context.Context) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ParseConfig(data)
	}
}

// URLOptions 是远端策略源选项。零值使用 30 秒超时和 http.DefaultClient；
// Headers 原样附加，Client 可由接入方替换。
type URLOptions struct {
	Headers map[string]string
	Timeout time.Duration
	Client  *http.Client
}

// URL 返回 HTTP(S) JSON 策略源。非 2xx、传输失败、非法 JSON 与顶层重复键均报错。
// 仅允许 http/https；超时必须为正数，避免静默退化为无界请求。
func URL(rawURL string, opts URLOptions) (Source, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("策略源 URL 非法: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("策略源仅支持 http/https scheme，收到：%q", rawURL)
	}
	if opts.Timeout == 0 {
		opts.Timeout = 30 * time.Second
	}
	if opts.Timeout < 0 {
		return nil, fmt.Errorf("timeout 必须是正数，收到：%s", opts.Timeout)
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: opts.Timeout}
	}
	return func(ctx context.Context) (any, error) {
		requestCtx := ctx
		if opts.Timeout > 0 {
			var cancel context.CancelFunc
			requestCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
			defer cancel()
		}
		req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		for key, value := range opts.Headers {
			req.Header.Set(key, value)
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
			return nil, fmt.Errorf("策略源请求失败: %d %s", res.StatusCode, rawURL)
		}
		data, err := io.ReadAll(res.Body)
		if err != nil {
			return nil, err
		}
		return ParseConfig(data)
	}, nil
}

// DB 包装数据库或配置中心 loader，支持 func() (any, error) 与
// func(context.Context) (any, error) 两种形态。nil/错误函数签名在读取时显式报错，
// 不返回空配置；loader 的原始错误不包装。
func DB(loader any) Source {
	return func(ctx context.Context) (any, error) {
		switch fn := loader.(type) {
		case func() (any, error):
			if fn == nil {
				return nil, fmt.Errorf("policy.db 需要非 nil loader")
			}
			return fn()
		case func(context.Context) (any, error):
			if fn == nil {
				return nil, fmt.Errorf("policy.db 需要非 nil loader")
			}
			return fn(ctx)
		default:
			return nil, fmt.Errorf("policy.db loader 须为 func() (any, error) 或 func(context.Context) (any, error)，实际 %T", loader)
		}
	}
}
