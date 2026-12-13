package rbacbootstrap

import (
	"context"
	"os"
	"testing"

	gostore "github.com/coenddt/go-store"
)

// TestGostoreCompilePort 不加载 FFI，始终验证 *gostore.Store 满足完整端口。
func TestGostoreCompilePort(t *testing.T) {
	var _ Store = (*gostore.Store)(nil)
	var _ RBACStore = (*gostore.Store)(nil)
	var _ SchemaReader = (*gostore.Store)(nil)
	var _ SchemaDefinitionReader = (*gostore.Store)(nil)
	var _ Unregisterer = (*gostore.Store)(nil)
}

// TestGostoreNativeBootstrap 默认跳过：需要已构建的 rust core-ffi 动态库。
// 显式设置 STORE_RBAC_GO_NATIVE=1 后才打开内存 SQLite 并跑真实注册/重载。
func TestGostoreNativeBootstrap(t *testing.T) {
	if os.Getenv("STORE_RBAC_GO_NATIVE") != "1" {
		t.Skipf("[环境依赖] 需 STORE_RBAC_GO_NATIVE=1 且 go-store 可加载 rust core-ffi")
	}
	store, err := gostore.Open("sqlite::memory:")
	if err != nil {
		t.Skipf("[环境依赖] go-store 原生初始化失败: %v", err)
	}
	defer store.Close()

	handle, err := New(store, Options{
		Source: staticSource(map[string]any{}), Schemas: Schemas(),
	})
	if err != nil {
		t.Fatalf("真实 gostore 构造失败: %v", err)
	}
	first, err := handle.Start(context.Background())
	if err != nil {
		t.Fatalf("真实 gostore 首次 bootstrap 失败: %v", err)
	}
	if len(first.Registered) != 2 {
		t.Fatalf("真实 gostore 首轮注册结果异常: %#v", first)
	}
	second, err := handle.Reload(context.Background())
	if err != nil {
		t.Fatalf("真实 gostore reload 失败: %v", err)
	}
	if len(second.Skipped) != 2 {
		t.Fatalf("真实 gostore 次轮应全部 skipped: %#v", second)
	}
	defn, err := store.SchemaDefinition("RbacRole")
	if err != nil || defn["name"] != "RbacRole" {
		t.Fatalf("SchemaDefinition 读取失败: %#v %v", defn, err)
	}
	if err := store.SetRbac(map[string]any{"mode": "bogus"}); err == nil {
		t.Fatal("真实 core 应拒绝非法策略内容")
	}
}
