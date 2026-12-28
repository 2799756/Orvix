package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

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
