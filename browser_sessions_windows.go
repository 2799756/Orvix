package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 所有视图共用 WebView2 环境。用户选中的公共页不会改变 Agent 的默认目标。
type browserView struct {
	activeTabID, agentTab string
	paneOpen, collapsed   bool
	agentBusy             bool
	agentLabel            string
}

func (b *browserShell) view(chat int) *browserView {
	if b.views == nil {
		b.views = make(map[int]*browserView)
	}
	if b.views[chat] == nil {
		b.views[chat] = &browserView{}
	}
	return b.views[chat]
}

func (t *browserTab) accessible(chat int, agent bool) bool {
	return !t.closing && (t.owner == chat || (!agent && t.owner == 0))
}

func (b *browserShell) tabLimit(owner int) error {
	if len(b.tabs) >= maxBrowserTabs {
		return fmt.Errorf("浏览器共有 %d 个标签页，请先关闭闲置标签", maxBrowserTabs)
	}
	n := 0
	for _, t := range b.tabs {
		if t.owner == owner {
			n++
		}
	}
	if n >= maxOwnerTabs {
		return fmt.Errorf("公共标签和每个对话分别最多打开 %d 个标签页", maxOwnerTabs)
	}
	return nil
}

func (b *browserShell) lastTab(chat int, agent bool) string {
	for i := len(b.tabs) - 1; i >= 0; i-- {
		if t := b.tabs[i]; t.accessible(chat, agent) {
			return t.id
		}
	}
	return ""
}

func (v *browserView) selectTab(t *browserTab, agent bool) {
	v.activeTabID = t.id
	if t.owner != 0 {
		v.agentTab = t.id
	}
	if !agent {
		v.collapsed = false
	}
	v.paneOpen = !v.collapsed
}

func (b *browserShell) requestTab(req browserShellReq) (*browserTab, error) {
	id := req.TabID
	if id == "" {
		v := b.view(req.ChatID)
		id = v.activeTabID
		if req.Agent {
			id = v.agentTab
		}
		if id == "" {
			return nil, nil
		}
	}
	t := b.findTab(id)
	if t == nil || !t.accessible(req.ChatID, req.Agent) {
		return nil, fmt.Errorf("当前会话没有此标签页")
	}
	return t, nil
}

func (b *browserShell) focusChat(chat int) {
	if chat != b.currentChat {
		if b.pickerActive {
			if tab := b.findTab(""); tab != nil {
				tab.evalJS(browserPickerStopScript, nil)
			}
		}
		b.currentChat = chat
		b.layoutVisible = false
		b.pickerActive = false
	}
	v := b.view(chat)
	if v.activeTabID == "" {
		v.activeTabID = b.lastTab(chat, false)
	}
	b.syncLayout()
	b.emitState()
}

func (b *browserShell) deleteChat(chat int) {
	if chat <= 0 || b.views[chat] == nil {
		return
	}
	delete(b.views, chat)
	for _, t := range b.tabs {
		if t.owner == chat {
			t.closeCOM()
			b.removeTabRef(t.id)
		}
	}
	if b.currentChat == chat {
		b.layoutVisible = false
		b.pickerActive = false
	}
	b.syncLayout()
	b.emitState()
}

// 先降低内存目标，再由 WebView2 判断能否挂起，保留表单和会话。
const browserIdleDelay = time.Minute
const browserSuspendDelay = 5 * time.Minute

var iidWebView3 = windows.GUID{Data1: 0xa0d6df20, Data2: 0x3b92, Data3: 0x416d, Data4: [8]byte{0xaa, 0x0c, 0x43, 0x7a, 0x9c, 0x72, 0x78, 0x57}}

func (t *browserTab) wake() {
	if t.idle != nil {
		t.idle.Stop()
		t.idle = nil
	}
	if t.lowMemory {
		t.lowMemory = false
		setWebViewLowMemory(t.webview, false)
	}
	if t.frozen {
		t.frozen = false
		t.resume()
	}
}

func (t *browserTab) resume() {
	if obj := webViewInterface(t.webview, &iidWebView3); obj != nil {
		syscall.SyscallN(obj.vtbl[69], uintptr(unsafe.Pointer(obj))) // Resume
		syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

func (t *browserTab) updateIdle(used bool) {
	if used {
		t.wake()
		return
	}
	if t.idle != nil || t.frozen || t.closing || t.webview == nil {
		return
	}
	delay := browserIdleDelay
	if t.lowMemory {
		delay = browserSuspendDelay - browserIdleDelay
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		t.shell.postUI(func() {
			if t.closing || t.idle != timer {
				return
			}
			t.idle = nil
			if !t.lowMemory {
				setWebViewLowMemory(t.webview, true)
				t.lowMemory = true
				t.updateIdle(false)
				return
			}
			if t.loading || t.suspending {
				t.updateIdle(false)
				return
			}
			t.trySuspend()
		})
	})
	t.idle = timer
}

func (t *browserTab) trySuspend() {
	obj := webViewInterface(t.webview, &iidWebView3)
	if obj == nil {
		return
	}
	defer syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	h := (&browserComHandler{vtbl: &browserSuspendVtbl, shell: t.shell, tab: t}).pin()
	t.shell.suspends[h] = struct{}{}
	t.frozen = true
	t.suspending = true
	hr, _, _ := syscall.SyscallN(obj.vtbl[68], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(h))) // TrySuspend
	if int32(hr) < 0 {
		onBrowserSuspend(h, hr, 0)
	}
}

func onBrowserSuspend(h *browserComHandler, hr, success uintptr) uintptr {
	delete(h.shell.suspends, h)
	defer h.unpin()
	t := h.tab
	t.suspending = false
	if t.closing {
		return 0
	}
	if int32(hr) < 0 || success == 0 {
		t.frozen = false
		if t.lowMemory {
			t.updateIdle(false)
		}
	} else if !t.frozen {
		// 等待异步结果时用户或 Agent 已唤醒页面。
		t.resume()
	}
	return 0
}
