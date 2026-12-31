package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	w "github.com/lxn/win"
)

func TestBrowserPrintLayout(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := w.CreateWindowEx(0, u("STATIC"), nil, w.WS_POPUP, 0, 0, 1200, 800, 0, 0, 0, nil)
	if parent == 0 {
		t.Fatal("测试窗口创建失败")
	}
	defer w.DestroyWindow(parent)
	b := newBrowserShell(&uiShell{hwnd: parent})
	if b.hostHWND == 0 {
		t.Fatal("浏览器宿主创建失败")
	}
	v := b.view(1)
	b.currentChat, v.paneOpen, v.activeTabID = 1, true, "page"
	var visible, moved bool
	var bounds w.RECT
	vt := &[128]uintptr{}
	vt[4] = syscall.NewCallback(func(_, show uintptr) uintptr { visible = show != 0; return 0 })
	vt[6] = syscall.NewCallback(func(_ uintptr, r *w.RECT) uintptr { bounds = *r; return 0 })
	vt[23] = syscall.NewCallback(func(_ uintptr) uintptr { moved = true; return 0 })
	owner := parent
	vt[21] = syscall.NewCallback(func(_ uintptr, h *w.HWND) uintptr { *h = owner; return 0 })
	vt[22] = syscall.NewCallback(func(_ uintptr, h w.HWND) uintptr { owner = h; return 0 })
	tab := &browserTab{shell: b, owner: 1, id: "page", controller: &shellComObj{vtbl: vt}}
	b.tabs = []*browserTab{tab}
	var req browserShellReq
	if err := json.Unmarshal([]byte(`{"op":"layout","chatId":1,"visible":true,"paneOpen":true,"left":700,"top":84,"right":1200,"bottom":800,"clientWidth":1200,"clientHeight":800}`), &req); err != nil {
		t.Fatal(err)
	}
	b.handleOp(0, req)
	if !visible {
		t.Fatal("正常布局未显示")
	}
	w.SetWindowPos(parent, 0, 0, 0, 900, 700, w.SWP_NOACTIVATE|w.SWP_NOZORDER)
	b.handleOp(0, req)
	if visible {
		t.Error("缩放后仍展示过期布局")
	}
	w.SetWindowPos(parent, 0, 0, 0, 1200, 800, w.SWP_NOACTIVATE|w.SWP_NOZORDER)
	b.handleOp(0, req)
	printDone := func() {
		tab.handleCDPEvent("Runtime.bindingCalled", `{"name":"__orvixAfterPrint","payload":""}`)
		b.drainQueue()
	}
	bounds = w.RECT{}
	moved = false
	printDone()
	if !visible || owner != b.hostHWND || !moved || bounds.Right != 500 || bounds.Bottom != 716 {
		t.Error("打印退出后未恢复宿主和页面区域")
	}
	owner = parent
	restore := vt[22]
	vt[22] = syscall.NewCallback(func(_ uintptr, h w.HWND) uintptr { return 0x80004005 })
	printDone()
	if visible || len(tab.consoleLogs) != 1 {
		t.Error("窗口绑定失败时应隐藏并记录错误")
	}
	vt[22] = restore
	printDone()
	if !visible || owner != b.hostHWND {
		t.Error("重新绑定宿主后未恢复")
	}
	v.paneOpen = false
	printDone()
	if visible {
		t.Error("迟到的打印回调重新显示已收起面板")
	}
}

func TestBrowserControllerTimeoutSlowFirst(t *testing.T) {
	var callbacks []*browserComHandler
	vtbl := &[128]uintptr{}
	vtbl[3] = syscall.NewCallback(func(_, _ uintptr, h *browserComHandler) uintptr {
		callbacks = append(callbacks, h)
		return 0
	})
	b := &browserShell{currentChat: 1, env: &shellComObj{vtbl: vtbl}, creating: make(map[*browserComHandler]struct{})}
	results := 0
	b.createTab(1, true, "about:blank", func(_ *browserTab, err error) { results++ })
	tab := b.tabs[0]
	tab.createTimer.Stop()
	b.expireController(tab, true)
	tab.createTimer.Stop()
	onBrowserCtrlCompleted(callbacks[1], 0x80004005, nil)
	if callbacks[0].tab != tab || tab.closing || results != 0 {
		t.Error("重试失败不应丢弃尚未返回的首次创建")
	}
	b.expireController(tab, false)
	if callbacks[0].tab != nil {
		t.Error("总超时后迟到回调不应继续持有标签")
	}
	onBrowserCtrlCompleted(callbacks[0], 0, nil)
	if results != 1 || !tab.closing || len(b.creating) != 0 {
		t.Error("重试回调先返回时仍需按总时限清理")
	}
}

func TestBrowserControllerTimeout(t *testing.T) {
	var callbacks []*browserComHandler
	vtbl := &[128]uintptr{}
	vtbl[3] = syscall.NewCallback(func(_, _ uintptr, h *browserComHandler) uintptr {
		callbacks = append(callbacks, h)
		return 0
	})
	b := &browserShell{currentChat: 1, env: &shellComObj{vtbl: vtbl}, creating: make(map[*browserComHandler]struct{})}
	var results []error
	b.createTab(1, true, "about:blank", func(_ *browserTab, err error) { results = append(results, err) })
	tab := b.tabs[0]
	if len(callbacks) != 1 || tab.createTimer == nil {
		t.Fatal("控制器创建未设置超时")
	}
	tab.createTimer.Stop()
	b.expireController(tab, true)
	if len(callbacks) != 2 || len(b.tabs) != 1 || b.tabs[0] != tab || tab.createTimer == nil {
		t.Fatal("重试应复用原标签并重新计时")
	}
	onBrowserCtrlCompleted(callbacks[0], 1, nil)
	if len(results) != 0 || len(b.tabs) != 1 || tab.closing {
		t.Fatal("旧回调干扰重试")
	}
	tab.createTimer.Stop()
	b.expireController(tab, false)
	onBrowserCtrlCompleted(callbacks[1], 1, nil)
	if len(results) != 1 || results[0] == nil || len(b.creating) != 0 || len(b.tabs) != 0 || !tab.closing || !b.view(1).paneOpen || b.view(1).agentTab != "" {
		t.Fatal("超时后应清除标签、保留提示面板并只报告一次失败")
	}
	b.createTab(1, true, "about:blank", func(_ *browserTab, err error) { results = append(results, err) })
	next := b.tabs[0]
	b.deleteChat(1)
	b.expireController(next, true)
	onBrowserCtrlCompleted(callbacks[2], 1, nil)
	if next.createTimer != nil || len(callbacks) != 3 || len(results) != 2 || len(b.tabs) != 0 {
		t.Fatal("删除后不得重试或恢复标签")
	}
	b.createTab(2, true, "about:blank", func(_ *browserTab, err error) { results = append(results, err) })
	background := b.tabs[0]
	onBrowserCtrlCompleted(callbacks[3], 1, nil)
	b.expireController(background, true)
	if len(callbacks) != 4 || len(results) != 3 || results[2] == nil || background.createTimer != nil || b.view(2).paneOpen || len(b.tabs) != 0 {
		t.Fatal("后台创建失败应停止计时并清除标签")
	}
}

func TestBrowserChatDeleteDuringCreation(t *testing.T) {
	b := &browserShell{currentChat: 2}
	a := &browserTab{id: "pending", owner: 1, shell: b}
	idle := &browserTab{id: "idle", owner: 1, shell: b, idle: time.NewTimer(time.Hour)}
	b.tabs = []*browserTab{a, idle}
	b.view(1).selectTab(a, true)
	h := (&browserComHandler{shell: b, tab: a}).pin()
	b.creating = map[*browserComHandler]struct{}{h: {}}
	var cancelled bool
	a.readyWaiters = append(a.readyWaiters, func(err error) { cancelled = err != nil })
	b.deleteChat(1)
	if !cancelled || idle.idle != nil || len(b.tabs) != 0 || len(b.creating) != 1 {
		t.Fatal("删除对话应取消等待并停止休眠计时，保留未返回的 COM 回调")
	}
	onBrowserCtrlCompleted(h, 0, nil)
	if len(b.creating) != 0 || b.views[1] != nil {
		t.Fatal("迟到的回调未清理或恢复了已删除对话")
	}
}

func TestBrowserChatFocusHTTP(t *testing.T) {
	bridge := newBrowserBridge("", nil)
	d := dashboard{browser: bridge}
	bridge.sendFn = func(cmd shellDirective) error {
		var req browserShellReq
		if err := json.Unmarshal(cmd.Payload, &req); err != nil {
			return err
		}
		if req.Op != "focusChat" || req.ChatID != 1798691204592 || req.FocusSeq != 1798691204592001 || req.Agent {
			t.Fatalf("聚焦请求归属或顺序错误: %+v", req)
		}
		raw, _ := json.Marshal(shellOutbound{Kind: "resp", ID: cmd.ID, Result: json.RawMessage(`{"chatId":1798691204592}`)})
		bridge.handleShellFrame(raw)
		return nil
	}
	r := httptest.NewRequest("POST", "/api/browser/action", strings.NewReader(`{"op":"focusChat","chatId":1798691204592,"focusSeq":1798691204592001}`))
	res, err := d.handleBrowserAction(r)
	raw, _ := json.Marshal(res)
	if err != nil || string(raw) != `{"chatId":1798691204592}` {
		t.Fatalf("未收到直接确认: %s %v", raw, err)
	}
}

func TestBrowserChatFocusOrder(t *testing.T) {
	b := &browserShell{}
	const chat = 1798691204592
	for _, req := range []browserShellReq{
		{ChatID: chat, FocusSeq: 12},
		{ChatID: chat, FocusSeq: 12},
		{ChatID: 1, FocusSeq: 11},
		{ChatID: 2, FocusSeq: 12},
		{ChatID: 3, FocusSeq: 13, Agent: true},
	} {
		req.Op = "focusChat"
		b.handleOp(0, req)
		if b.currentChat != chat || b.focusSeq != 12 {
			t.Fatalf("旧请求切回了对话 %d", b.currentChat)
		}
	}
}

func TestBrowserChatRouting(t *testing.T) {
	bridge := newBrowserBridge("", nil)
	var request browserShellReq
	bridge.sendFn = func(d shellDirective) error {
		if err := json.Unmarshal(d.Payload, &request); err != nil {
			return err
		}
		data, _ := json.Marshal(shellOutbound{Kind: "resp", ID: d.ID, Result: json.RawMessage("{}")})
		bridge.handleShellFrame(data)
		return nil
	}
	scope := &secretScope{ctx: t.Context()}
	defer bindSecretScope(&browserMCPConfig{}, 42, scope)()
	ctx := context.WithValue(t.Context(), secretScopeKey{}, scope)
	if _, err := bridge.call(ctx, browserShellReq{Op: "status", ChatID: 99}); err != nil || !request.Agent || request.ChatID != 42 {
		t.Fatalf("错误的会话归属: %+v %v", request, err)
	}
}

func TestBrowserChatIsolation(t *testing.T) {
	public := &browserTab{id: "shared"}
	a := &browserTab{id: "A", owner: 1}
	other := &browserTab{id: "B", owner: 2}
	b := &browserShell{tabs: []*browserTab{public, a, other}, currentChat: 1}
	b.view(1).selectTab(a, true)
	b.view(2).selectTab(other, true)
	b.handleOp(0, browserShellReq{Op: "setAgentState", Active: true, ChatID: 2, Agent: true})
	if s := b.snapshot(); s.AgentBusy || s.ActiveTabID != "A" || len(s.Tabs) != 2 {
		t.Fatalf("后台对话抢占前台: %+v", s)
	}
	if s := b.chatSnapshot(2, true); len(s.Tabs) != 1 || s.Tabs[0].ID != "B" || !s.AgentBusy {
		t.Fatalf("工具列表越界: %+v", s)
	}
	for _, id := range []string{"shared", "A", "missing"} {
		if _, err := b.requestTab(browserShellReq{ChatID: 2, Agent: true, TabID: id}); err == nil {
			t.Fatalf("跨对话访问 %s", id)
		}
	}
	b.handleOp(0, browserShellReq{Op: "selectTab", ChatID: 1, TabID: "shared"})
	if tab, err := b.requestTab(browserShellReq{ChatID: 1, Agent: true}); err != nil || tab != a {
		t.Fatal("用户选择公共页后 Agent 目标改变")
	}
	b.handleOp(0, browserShellReq{Op: "closePane", ChatID: 1})
	b.focusChat(2)
	b.handleOp(0, browserShellReq{Op: "setAgentState", ChatID: 2, Agent: true})
	if s := b.snapshot(); s.ActiveTabID != "B" || !s.Open || s.AgentBusy {
		t.Fatalf("执行完成后应保留页面: %+v", s)
	}
	b.handleOp(0, browserShellReq{Op: "selectTab", ChatID: 1, Agent: true, TabID: "A"})
	b.focusChat(1)
	if b.snapshot().Open {
		t.Fatal("后台操作不应重新展开已收起的面板")
	}
	b.deleteChat(2)
	if !other.closing || a.closing || public.closing || len(b.tabs) != 2 {
		t.Fatal("删除会话清理了错误的标签")
	}
	b.handleOp(0, browserShellReq{Op: "closeTab", ChatID: 1, Agent: true, TabID: "A"})
	if tab, err := b.requestTab(browserShellReq{ChatID: 1, Agent: true}); err != nil || tab != nil {
		t.Fatal("无所属标签时不可回退到公共页")
	}
}

func TestBrowserClosePaneDuringTabRelease(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := w.CreateWindowEx(0, u("STATIC"), nil, w.WS_POPUP, 0, 0, 1200, 800, 0, 0, 0, nil)
	if parent == 0 {
		t.Fatal("测试窗口创建失败")
	}
	defer w.DestroyWindow(parent)
	b := newBrowserShell(&uiShell{hwnd: parent})
	b.currentChat = 1
	v := b.view(1)
	tab := &browserTab{shell: b, owner: 1, id: "page"}
	b.tabs = []*browserTab{tab}
	v.selectTab(tab, false)
	layout := browserShellReq{Op: "layout", ChatID: 1, Visible: true, PaneOpen: true, ClientWidth: 1200, ClientHeight: 800, Left: 700, Right: 1200, Bottom: 800}
	b.handleOp(0, layout)
	shown := func() bool { return w.GetWindowLong(b.hostHWND, w.GWL_STYLE)&w.WS_VISIBLE != 0 }
	if !shown() {
		t.Fatal("网页宿主未显示")
	}
	b.handleOp(0, browserShellReq{Op: "closePane", ChatID: 2})
	if !shown() || !v.paneOpen {
		t.Fatal("其他对话误关当前面板")
	}
	tab.closing = true
	b.handleOp(0, browserShellReq{Op: "layout", ChatID: 1})
	if shown() || b.layoutVisible {
		t.Error("标签释放期间未隐藏网页宿主")
	}
	b.pickerActive = true
	closePane := browserShellReq{Op: "closePane", ChatID: 1}
	b.handleOp(0, closePane)
	if shown() || v.paneOpen || !v.collapsed || b.pickerActive {
		t.Error("首次关闭未收起面板或未退出点选")
	}
	b.removeTabRef(tab.id)
	next := &browserTab{shell: b, owner: 1, id: "next"}
	b.tabs = []*browserTab{next}
	v.selectTab(next, true)
	b.handleOp(0, layout)
	if shown() {
		t.Error("迟到布局重新显示已收起的网页")
	}
	b.handleOp(0, browserShellReq{Op: "openPane", ChatID: 1})
	if !shown() {
		t.Error("重新展开未恢复网页")
	}
	b.handleOp(0, closePane)
	if shown() || v.paneOpen {
		t.Error("再次收起后网页残留")
	}
}

func TestBrowserCloseLastTabHidesPane(t *testing.T) {
	b := &browserShell{
		tabs:          []*browserTab{{id: "first"}, {id: "preview"}},
		layoutVisible: true, views: map[int]*browserView{0: {activeTabID: "preview", paneOpen: true}},
	}
	b.handleOp(0, browserShellReq{Op: "closeTab", TabID: "preview"})
	if !b.view(0).paneOpen || !b.layoutVisible || b.view(0).activeTabID != "first" {
		t.Fatal("关闭预览标签应保留原页面")
	}
	b.handleOp(0, browserShellReq{Op: "closeTab", TabID: "first"})
	if b.view(0).paneOpen || b.layoutVisible || b.view(0).activeTabID != "" || len(b.tabs) != 0 {
		t.Fatal("关闭最后一个标签应收起面板")
	}
}

func TestBrowserBackgroundBudget(t *testing.T) {
	if browserIdleDelay > time.Minute {
		t.Fatal(browserIdleDelay)
	}
	tab := &browserTab{webview: &shellComObj{}}
	tab.updateIdle(false)
	timer := tab.idle
	tab.updateIdle(false)
	if timer == nil || tab.idle != timer {
		t.Fatal("layout restarted idle timer")
	}
	tab.updateIdle(true)
	if tab.idle != nil {
		t.Fatal("active tab still has an idle timer")
	}
}

func TestBrowserSuspendCompletion(t *testing.T) {
	for _, closed := range []bool{false, true} {
		b := &browserShell{suspends: make(map[*browserComHandler]struct{})}
		tab := &browserTab{shell: b, webview: &shellComObj{}, lowMemory: true, frozen: true, suspending: true}
		h := (&browserComHandler{shell: b, tab: tab}).pin()
		b.suspends[h] = struct{}{}
		if closed {
			tab.webview = nil
			tab.closeCOM()
			onBrowserSuspend(h, 0, 1)
			if tab.idle != nil {
				t.Fatal("closed tab scheduled retry")
			}
		} else {
			onBrowserSuspend(h, 0, 0)
			if tab.frozen || tab.idle == nil {
				t.Fatal("refused suspension must leave the page running and retry later")
			}
			tab.idle.Stop()
		}
		if len(b.suspends) != 0 || tab.suspending {
			t.Fatal("pending callback leaked")
		}
	}
}
