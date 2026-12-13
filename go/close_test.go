package rbacbootstrap

import (
	"errors"
	"testing"
)

func TestHandleCloseForwardsOnlyWhenHostSupportsIt(t *testing.T) {
	base := newMockStore()
	handle := &Handle{store: base}
	if err := handle.Close(); !errors.Is(err, ErrCloseUnsupported) {
		t.Fatalf("无 Close 应显式返回不支持: %v", err)
	}

	closer := &closerStore{mockStore: base}
	sentinel := errors.New("close failed")
	closer.err = sentinel
	handle = &Handle{store: closer}
	if err := handle.Close(); !errors.Is(err, sentinel) || err != sentinel {
		t.Fatalf("Close 错误应原样转发: %v", err)
	}
	if closer.closed != 1 {
		t.Fatalf("宿主 Close 应调用一次，实际 %d", closer.closed)
	}
}
