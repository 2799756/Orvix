package main

import (
	"syscall"
	"testing"
	"unsafe"
)

func TestShellReleaseReentry(t *testing.T) {
	for _, browser := range []bool{false, true} {
		var closes, releases int
		table := &[128]uintptr{}
		obj := &shellComObj{vtbl: table}
		shell := &uiShell{controller: obj, webview: obj}
		tab := &browserTab{controller: obj, webview: obj}
		closeView := shell.releaseCOM
		if browser {
			closeView = tab.closeCOM
		}
		table[24] = syscall.NewCallback(func(_ uintptr) uintptr {
			closes++
			if (!browser && (shell.controller != nil || shell.webview != nil)) || (browser && (tab.controller != nil || tab.webview != nil)) {
				t.Error("published COM objects still accessible during Close")
			} else if closes == 1 {
				closeView()
			}
			return 0
		})
		table[2] = syscall.NewCallback(func(_ uintptr) uintptr { releases++; return 0 })
		closeView()
		closeView()
		if closes != 1 || releases != 2 {
			t.Errorf("browser=%v close=%d release=%d", browser, closes, releases)
		}
	}
}

func TestShellLateEnvironment(t *testing.T) {
	s := &uiShell{}
	s.releaseCOM()
	calls := 0
	table := &[128]uintptr{}
	table[3] = syscall.NewCallback(func(_ uintptr, _ uintptr, _ uintptr) uintptr { calls++; return 0 })
	onEnvCompleted(&shellHandler{shell: s}, 0, &shellComObj{vtbl: table})
	if calls != 0 {
		t.Error("started controller after release")
	}
}

func TestBrowserLateEnvironment(t *testing.T) {
	b := &browserShell{ui: &uiShell{hwnd: 1}}
	h := (&browserComHandler{shell: b}).pin()
	b.envHandler = h
	b.release()
	b.postUI(func() { t.Error("queued callback after release") })
	b.drainQueue()
	table := &[128]uintptr{}
	table[1] = syscall.NewCallback(func(_ unsafe.Pointer) uintptr { return 1 })
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "isolated")
	onBrowserEnvCompleted(h, 0, &shellComObj{vtbl: table})
	if b.env != nil {
		t.Error("adopted stale environment")
	}
}
