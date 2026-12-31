//go:build windows

package main

import (
	"encoding/json"
	"golang.org/x/sys/windows"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// attachCDPObservers 订阅标签页的 Console、异常、Network 和元素拾取绑定事件。
func (tab *browserTab) attachCDPObservers() {
	if tab.webview == nil {
		return
	}
	wvPtr := uintptr(unsafe.Pointer(tab.webview))
	events := []string{
		"Runtime.consoleAPICalled",
		"Runtime.exceptionThrown",
		"Log.entryAdded",
		"Network.requestWillBeSent",
		"Network.responseReceived",
		"Network.loadingFinished",
		"Network.loadingFailed",
		"Runtime.bindingCalled",
	}
	for _, ev := range events {
		var recv *shellComObj
		r, _, _ := syscall.SyscallN(tab.webview.vtbl[42], wvPtr, uintptr(unsafe.Pointer(u(ev))), uintptr(unsafe.Pointer(&recv)))
		if int32(r) < 0 || recv == nil {
			continue
		}
		tab.receivers = append(tab.receivers, recv)
		h := (&browserComHandler{vtbl: &browserCDPEvtTbl, shell: tab.shell, tab: tab, event: ev}).pin()
		tab.handlers = append(tab.handlers, h)
		var tok uint64
		syscall.SyscallN(recv.vtbl[3], uintptr(unsafe.Pointer(recv)), uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&tok)))
	}
	tab.callCDP("Runtime.enable", "{}", nil)
	tab.callCDP("Log.enable", "{}", nil)
	tab.callCDP("Network.enable", "{}", nil)
	tab.callCDP("Page.enable", "{}", nil)
	tab.callCDP("Runtime.addBinding", `{"name":"__orvixPick"}`, nil)
	// 独立脚本环境监听打印完成和取消，不覆盖网页的 window.print。
	tab.callCDP("Runtime.addBinding", `{"name":"__orvixAfterPrint","executionContextName":"orvix-print"}`, nil)
	tab.callCDP("Page.addScriptToEvaluateOnNewDocument", `{"worldName":"orvix-print","source":"addEventListener('afterprint', () => globalThis.__orvixAfterPrint(''))","runImmediately":true}`, nil)
}

// callCDP 在当前标签页上异步调用 WebView2 原生 Chrome DevTools Protocol 方法。
func (tab *browserTab) callCDP(method, paramsJSON string, done func(hr int32, resultJSON string)) {
	if tab == nil || tab.webview == nil || tab.closing {
		if done != nil {
			done(-1, "")
		}
		return
	}
	if paramsJSON == "" {
		paramsJSON = "{}"
	}
	b := tab.shell
	b.nextCallSeq++
	callID := b.nextCallSeq
	h := (&browserComHandler{vtbl: &browserCDPCallTbl, shell: b, tab: tab, callID: callID}).pin()
	b.cdpCalls[callID] = &browserPendingCDP{handler: h, done: done}
	r, _, _ := syscall.SyscallN(
		tab.webview.vtbl[36], // CallDevToolsProtocolMethod
		uintptr(unsafe.Pointer(tab.webview)),
		uintptr(unsafe.Pointer(u(method))),
		uintptr(unsafe.Pointer(u(paramsJSON))),
		uintptr(unsafe.Pointer(h)),
	)
	if int32(r) < 0 {
		delete(b.cdpCalls, callID)
		h.unpin()
		if done != nil {
			done(int32(r), "")
		}
	}
}

func onBrowserCDPCompleted(this *browserComHandler, hr uintptr, resPtr *uint16) uintptr {
	b := this.shell
	pending := b.cdpCalls[this.callID]
	delete(b.cdpCalls, this.callID)
	this.unpin()
	if pending == nil || pending.done == nil {
		return 0
	}
	res := ""
	if resPtr != nil {
		res = windows.UTF16PtrToString(resPtr)
	}
	pending.done(int32(hr), res)
	return 0
}

func onBrowserCDPEvent(this *browserComHandler, sender uintptr, args *shellComObj) uintptr {
	tab := this.tab
	if tab == nil || tab.closing || args == nil {
		return 0
	}
	var jsonPtr *uint16
	syscall.SyscallN(args.vtbl[3], uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&jsonPtr)))
	if jsonPtr == nil {
		return 0
	}
	raw := windows.UTF16PtrToString(jsonPtr)
	windows.CoTaskMemFree(unsafe.Pointer(jsonPtr))
	tab.handleCDPEvent(this.event, raw)
	return 0
}

// handleCDPEvent 解析控制台日志、网络状态和用户元素拾取回调，保持有界队列。
func (tab *browserTab) handleCDPEvent(event, raw string) {
	now := time.Now().UnixMilli()
	switch event {
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string `json:"type"`
			Args []struct {
				Type        string `json:"type"`
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil {
			return
		}
		parts := make([]string, 0, len(p.Args))
		for _, a := range p.Args {
			switch {
			case a.Value != nil:
				if s, ok := a.Value.(string); ok {
					parts = append(parts, s)
				} else if b, err := json.Marshal(a.Value); err == nil {
					parts = append(parts, string(b))
				}
			case a.Description != "":
				parts = append(parts, a.Description)
			default:
				parts = append(parts, a.Type)
			}
		}
		level := strings.ToLower(p.Type)
		if level == "warning" {
			level = "warn"
		} else if level == "assert" {
			level = "error"
		}
		entry := browserConsoleEntry{Level: level, Text: activityText(strings.Join(parts, " "), 1024), At: now}
		if p.StackTrace != nil && len(p.StackTrace.CallFrames) > 0 {
			entry.URL = p.StackTrace.CallFrames[0].URL
			entry.Line = p.StackTrace.CallFrames[0].LineNumber + 1
		}
		tab.appendConsole(entry)
		if level == "error" && tab.id == tab.shell.view(tab.shell.currentChat).activeTabID {
			tab.shell.emitState()
		}
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
				Exception  *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil {
			return
		}
		msg := p.ExceptionDetails.Text
		if p.ExceptionDetails.Exception != nil && p.ExceptionDetails.Exception.Description != "" {
			msg = p.ExceptionDetails.Exception.Description
		}
		tab.appendConsole(browserConsoleEntry{
			Level: "error",
			Text:  activityText(msg, 1024),
			URL:   p.ExceptionDetails.URL,
			Line:  p.ExceptionDetails.LineNumber + 1,
			At:    now,
		})
		if tab.id == tab.shell.view(tab.shell.currentChat).activeTabID {
			tab.shell.emitState()
		}
	case "Log.entryAdded":
		var p struct {
			Entry struct {
				Level      string `json:"level"`
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
			} `json:"entry"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil {
			return
		}
		level := strings.ToLower(p.Entry.Level)
		if level == "warning" {
			level = "warn"
		}
		tab.appendConsole(browserConsoleEntry{
			Level: level,
			Text:  activityText(p.Entry.Text, 1024),
			URL:   p.Entry.URL,
			Line:  p.Entry.LineNumber,
			At:    now,
		})
		if level == "error" && tab.id == tab.shell.view(tab.shell.currentChat).activeTabID {
			tab.shell.emitState()
		}
	case "Network.requestWillBeSent":
		var p struct {
			RequestID string `json:"requestId"`
			Kind      string `json:"type"`
			Request   struct {
				URL     string `json:"url"`
				HasPost bool   `json:"hasPostData"`
				Method  string `json:"method"`
			} `json:"request"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil || p.RequestID == "" {
			return
		}
		if strings.HasPrefix(p.Request.URL, "data:") {
			return
		}
		if len(tab.pendingReq) > 256 {
			clear(tab.pendingReq)
		}
		tab.logSeq++
		tab.pendingReq[p.RequestID] = browserNetworkEntry{
			StartSeq: tab.logSeq,
			ID:       p.RequestID,
			Kind:     p.Kind,
			HasPost:  p.Request.HasPost,
			Method:   p.Request.Method,
			URL:      activityText(p.Request.URL, 512),
			At:       now,
		}
	case "Network.responseReceived":
		var p struct {
			RequestID string `json:"requestId"`
			Response  struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
				MimeType   string `json:"mimeType"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil || p.RequestID == "" {
			return
		}
		entry, ok := tab.pendingReq[p.RequestID]
		delete(tab.pendingReq, p.RequestID)
		if !ok {
			if strings.HasPrefix(p.Response.URL, "data:") {
				return
			}
			entry = browserNetworkEntry{StartSeq: tab.logSeq + 1, ID: p.RequestID, Method: "GET", URL: activityText(p.Response.URL, 512), At: now}
		} else {
			entry.DurationMs = max(0, now-entry.At)
		}
		entry.Status = p.Response.Status
		entry.StatusText = p.Response.StatusText
		entry.MimeType = p.Response.MimeType
		entry.Failed = p.Response.Status >= 400
		tab.appendNetwork(entry)
		if entry.Failed && tab.id == tab.shell.view(tab.shell.currentChat).activeTabID {
			tab.shell.emitState()
		}
	case "Network.loadingFinished":
		var p struct {
			RequestID string  `json:"requestId"`
			Size      float64 `json:"encodedDataLength"`
		}
		if json.Unmarshal([]byte(raw), &p) == nil && p.RequestID != "" {
			tab.finishRequest(p.RequestID, now, int64(p.Size), "")
		}
	case "Network.loadingFailed":
		var p struct {
			RequestID string `json:"requestId"`
			ErrorText string `json:"errorText"`
			Canceled  bool   `json:"canceled"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil || p.RequestID == "" {
			return
		}
		entry, ok := tab.pendingReq[p.RequestID]
		delete(tab.pendingReq, p.RequestID)
		if !ok {
			tab.finishRequest(p.RequestID, now, 0, p.ErrorText)
			return
		}
		entry.Finished = true
		entry.DurationMs = max(0, now-entry.At)
		entry.ErrorText = activityText(p.ErrorText, 256)
		entry.Failed = true
		tab.appendNetwork(entry)
		if tab.id == tab.shell.view(tab.shell.currentChat).activeTabID {
			tab.shell.emitState()
		}
	case "Runtime.bindingCalled":
		var p struct {
			Name    string `json:"name"`
			Payload string `json:"payload"`
		}
		if json.Unmarshal([]byte(raw), &p) != nil {
			return
		}
		if p.Name == "__orvixAfterPrint" {
			tab.shell.postUI(tab.restoreAfterPrint)
			return
		}
		if p.Name != "__orvixPick" || !tab.shell.pickerActive || tab.id != tab.shell.view(tab.shell.currentChat).activeTabID {
			return
		}
		var el browserPickedElement
		if json.Unmarshal([]byte(p.Payload), &el) != nil {
			return
		}
		el.ChatID = tab.shell.currentChat
		tab.shell.pickerActive = false
		if el.URL == "" {
			el.URL = tab.url
		}
		tab.shell.emitState()
		if !el.Cancelled {
			tab.shell.emitPicked(el)
		}
	}
}

func (tab *browserTab) appendConsole(e browserConsoleEntry) {
	tab.logSeq++
	e.Seq = tab.logSeq
	if len(tab.consoleLogs) >= maxBrowserLogs {
		copy(tab.consoleLogs, tab.consoleLogs[1:])
		tab.consoleLogs[len(tab.consoleLogs)-1] = e
		return
	}
	tab.consoleLogs = append(tab.consoleLogs, e)
}

func (tab *browserTab) appendNetwork(e browserNetworkEntry) {
	tab.logSeq++
	e.Seq = tab.logSeq
	if len(tab.networkLogs) >= maxBrowserLogs {
		copy(tab.networkLogs, tab.networkLogs[1:])
		tab.networkLogs[len(tab.networkLogs)-1] = e
		return
	}
	tab.networkLogs = append(tab.networkLogs, e)
}
