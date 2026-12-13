package rbacbootstrap

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, []byte(`{"exemptRoles":["x"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := File(path)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Validate(raw)
	if err != nil || len(cfg.ExemptRoles) != 1 || cfg.ExemptRoles[0] != "x" {
		t.Fatalf("文件配置读取错误: %#v, %v", cfg, err)
	}
	if _, err := File(path + ".missing")(context.Background()); err == nil {
		t.Fatal("文件不存在应报错")
	}
	if err := os.WriteFile(path, []byte(`{"a":1,"a":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := File(path)(context.Background()); err == nil {
		t.Fatal("重复顶层键应报错")
	}
}

func TestURLSourceSuccessHeadersAndHTTPError(t *testing.T) {
	var gotAuthorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"denyWriteRoles":["guest"]}`))
	}))
	defer server.Close()

	source, err := URL(server.URL, URLOptions{Headers: map[string]string{"Authorization": "Bearer t"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := source(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Validate(raw)
	if err != nil || cfg.DenyWriteRoles[0] != "guest" || gotAuthorization != "Bearer t" {
		t.Fatalf("URL 源结果错误: %#v %v, header=%q", cfg, err, gotAuthorization)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	source, err = URL(failing.URL, URLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source(context.Background()); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("非 2xx 应显式报错: %v", err)
	}
}

func TestURLSourceRejectsBadJSONSchemeAndTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"a":`))
	}))
	defer server.Close()
	source, err := URL(server.URL, URLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source(context.Background()); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if _, err := URL("file:///tmp/policy.json", URLOptions{}); err == nil || !strings.Contains(err.Error(), "http/https") {
		t.Fatalf("file scheme 应拒绝: %v", err)
	}
	if _, err := URL("http://example.com", URLOptions{Timeout: -time.Second}); err == nil {
		t.Fatal("负超时应拒绝")
	}
}

func TestURLSourceAppliesTimeoutWithInjectedClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	source, err := URL(server.URL, URLOptions{
		Timeout: 20 * time.Millisecond,
		Client:  server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = source(context.Background())
	if err == nil {
		t.Fatal("超时应报错")
	}
	if time.Since(start) > 150*time.Millisecond {
		t.Fatalf("超时未生效，耗时 %s", time.Since(start))
	}
}

func TestDBSourceAndNilLoader(t *testing.T) {
	sentinel := errors.New("db down")
	source := DB(func(context.Context) (any, error) { return nil, sentinel })
	if _, err := source(context.Background()); err != sentinel {
		t.Fatalf("loader 错误应原样返回: %v", err)
	}
	plain := DB(func() (any, error) { return map[string]any{}, nil })
	if raw, err := plain(context.Background()); err != nil {
		t.Fatal(err)
	} else if _, err := Validate(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := DB(nil)(context.Background()); err == nil {
		t.Fatal("nil loader 应显式报错")
	}
	if _, err := DB(func() map[string]any { return nil })(context.Background()); err == nil {
		t.Fatal("错误 loader 签名应显式报错")
	}
}
