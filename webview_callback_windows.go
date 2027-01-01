package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// WebView2 可能在标签关闭后继续持有回调，按原生引用单独固定到最后一次 Release。
type callbackRef struct {
	count uintptr
	pin   runtime.Pinner
}

var callbackMu sync.Mutex
var callbackRefs = make(map[unsafe.Pointer]*callbackRef)

func retainCallback(this unsafe.Pointer) uintptr {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	ref := callbackRefs[this]
	if ref == nil {
		ref = &callbackRef{}
		ref.pin.Pin(this)
		callbackRefs[this] = ref
	}
	ref.count++
	return ref.count
}

func releaseCallback(this unsafe.Pointer) uintptr {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	ref := callbackRefs[this]
	if ref == nil {
		return 0
	}
	ref.count--
	if ref.count == 0 {
		delete(callbackRefs, this)
		ref.pin.Unpin()
	}
	return ref.count
}

// 只支持 IUnknown 和 WebView2.h 指定的接口，避免调用方按其他签名访问四项虚表。
func webViewCallback(id string, invoke any) [4]uintptr {
	iid, err := windows.GUIDFromString("{" + id + "}")
	if err != nil {
		panic(err)
	}
	unknown := windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	query := func(this unsafe.Pointer, requested *windows.GUID, out *unsafe.Pointer) uintptr {
		if out == nil {
			return 0x80004003
		}
		*out = nil
		if requested == nil || (*requested != unknown && *requested != iid) {
			return 0x80004002
		}
		retainCallback(this)
		*out = this
		return 0
	}
	return [4]uintptr{syscall.NewCallback(query), syscall.NewCallback(retainCallback), syscall.NewCallback(releaseCallback), syscall.NewCallback(invoke)}
}
