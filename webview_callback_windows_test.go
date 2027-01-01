package main

import (
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWebViewCallbackInterfaces(t *testing.T) {
	initShellVtbls()
	initBrowserVtbls()
	for _, tc := range []struct {
		table *[4]uintptr
		obj   unsafe.Pointer
		iid   string
	}{
		{&shellMsgVtbl, unsafe.Pointer(&shellHandler{vtbl: &shellMsgVtbl}), "{57213f19-00e6-49fa-8e07-898ea01ecbd2}"},
		{&browserCDPCallTbl, unsafe.Pointer(&browserComHandler{vtbl: &browserCDPCallTbl}), "{5c4889f0-5ef6-4c5a-952c-d8f1b92d0574}"},
	} {
		for _, id := range []string{"{00000003-0000-0000-C000-000000000046}", tc.iid, "{00000000-0000-0000-C000-000000000046}"} {
			iid, err := windows.GUIDFromString(id)
			if err != nil {
				t.Fatal(err)
			}
			out := tc.obj
			hr, _, _ := syscall.SyscallN(tc.table[0], uintptr(tc.obj), uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&out)))
			if iid.Data1 == 3 {
				if uint32(hr) != 0x80004002 || out != nil {
					t.Errorf("%s incorrectly supports IMarshal", tc.iid)
				}
				continue
			}
			if hr != 0 || out != tc.obj {
				t.Fatalf("QueryInterface %s", id)
			}
			count, _, _ := syscall.SyscallN(tc.table[1], uintptr(tc.obj))
			runtime.GC()
			after, _, _ := syscall.SyscallN(tc.table[2], uintptr(tc.obj))
			if count < 2 || after != count-1 {
				t.Errorf("AddRef/Release %d -> %d", count, after)
			}
			syscall.SyscallN(tc.table[2], uintptr(tc.obj))
		}
		runtime.KeepAlive(tc.obj)
	}
}

func TestWindowMessageIntegerParam(t *testing.T) {
	for _, fn := range []any{shellWndProc, browserHostWndProc} {
		if reflect.TypeOf(fn).In(3).Kind() != reflect.Uintptr {
			t.Error("LPARAM can contain coordinates or flags, must not be scanned as a pointer")
		}
	}
}
