package rbacbootstrap

import (
	"errors"
	"fmt"
	"io"
)

// ErrCloseUnsupported 表示宿主没有 Close 方法。此时本库没有后台资源可关闭，
// 但仍显式返回错误，避免调用方误以为宿主连接已释放。
var ErrCloseUnsupported = errors.New("store 不支持 Close；宿主生命周期由调用方管理")

// Close 转发宿主的 Close。它不是 watcher/timer 停止器：本库不启动后台任务。
// 宿主不支持 io.Closer 时返回 ErrCloseUnsupported，不静默成功。
func (h *Handle) Close() error {
	closer, ok := h.store.(io.Closer)
	if !ok {
		return fmt.Errorf("%w: %T", ErrCloseUnsupported, h.store)
	}
	return closer.Close()
}

// Close 是 Handle.Close 的包级入口。
func Close(handle *Handle) error {
	if handle == nil {
		return errors.New("policy.close 需要非 nil Handle")
	}
	return handle.Close()
}
