package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func (tab *browserTab) finishRequest(id string, now, size int64, failure string) {
	for i := len(tab.networkLogs) - 1; i >= 0; i-- {
		n := &tab.networkLogs[i]
		if n.ID != id || n.Finished {
			continue
		}
		tab.logSeq++
		n.Seq = tab.logSeq
		n.DurationMs = max(0, now-n.At)
		n.Size = size
		n.Finished = true
		if failure != "" {
			n.ErrorText = activityText(failure, 256)
			n.Failed = true
			if tab.shell != nil {
				tab.shell.emitState()
			}
		}
		return
	}
}

func (tab *browserTab) busyRequests(since uint64) bool {
	busy := func(n browserNetworkEntry) bool {
		return !n.Finished && n.Kind != "EventSource" && n.Kind != "WebSocket" && !strings.HasPrefix(n.MimeType, "text/event-stream") && (since == 0 || n.StartSeq > since)
	}
	for _, n := range tab.pendingReq {
		if busy(n) {
			return true
		}
	}
	for _, n := range tab.networkLogs {
		if busy(n) {
			return true
		}
	}
	return false
}

func matchesRequest(n browserNetworkEntry, filter string) bool {
	return strings.Contains(n.URL, filter)
}

func networkSummary(n browserNetworkEntry) string {
	path, _, _ := strings.Cut(n.URL, "?")
	path, _, _ = strings.Cut(path, "#")
	status := fmt.Sprint(n.Status)
	if n.ErrorText != "" {
		status = n.ErrorText
	} else if !n.Finished {
		status += " pending"
	}
	return fmt.Sprintf("%s %s %s %s %dms", n.ID, n.Method, activityText(path, 180), status, n.DurationMs)
}

func (tab *browserTab) compactLogs(since uint64, onlyErrors bool) map[string]any {
	out := map[string]any{"tabId": tab.id, "cursor": tab.logSeq}
	counts := map[string]int{}
	var lines, net []string
	for _, e := range tab.consoleLogs {
		if e.Seq <= since || onlyErrors && e.Level != "error" && e.Level != "warn" && e.Level != "warning" {
			continue
		}
		s := e.Level + " " + activityText(e.Text, 320)
		if u, err := url.Parse(e.URL); err == nil && u.Path != "" {
			s += " " + activityText(u.Path, 96)
		}
		if e.Line > 0 {
			s += fmt.Sprintf(" L%d", e.Line)
		}
		if counts[s] == 0 {
			lines = append(lines, s)
		}
		counts[s]++
	}
	for i, s := range lines {
		if counts[s] > 1 {
			lines[i] += fmt.Sprintf(" ×%d", counts[s])
		}
	}
	for _, n := range tab.networkLogs {
		if n.Seq > since && (!onlyErrors || n.Failed) {
			net = append(net, networkSummary(n))
		}
	}
	for key, list := range map[string][]string{"console": lines, "network": net} {
		if len(list) > 40 {
			out[key+"Omitted"] = len(list) - 40
			list = list[len(list)-40:]
		}
		if len(list) > 0 {
			out[key] = list
		}
	}
	return out
}

// 只在 UI 线程读取标签状态，给异步请求一个有限的反馈窗口。
func (tab *browserTab) actionResult(id, since uint64, desc string, err error) {
	b := tab.shell
	if err != nil {
		b.respond(id, nil, err)
		return
	}
	deadline := time.Now().Add(900 * time.Millisecond)
	var check func()
	check = func() {
		if tab.closing || tab.webview == nil {
			b.respond(id, nil, fmt.Errorf("操作后标签页已关闭"))
			return
		}
		if (tab.loading || tab.busyRequests(since)) && time.Now().Before(deadline) {
			time.AfterFunc(120*time.Millisecond, func() { b.postUI(check) })
			return
		}
		tab.evalJS(browserProbe{Feedback: true}.expression(), func(v any, probeErr error) {
			b.respond(id, tab.actionFeedback(since, desc, v, probeErr), nil)
		})
	}
	time.AfterFunc(150*time.Millisecond, func() { b.postUI(check) })
}

func (tab *browserTab) actionFeedback(since uint64, desc string, v any, probeErr error) map[string]any {
	out := tab.compactLogs(since, true)
	out["dispatched"] = true
	out["since"] = since
	if desc != "" {
		out["target"] = activityText(desc, 96)
	}
	if msg, ok := v.(string); ok && msg != "" {
		out["visibleStatus"] = activityText(msg, 320)
	}
	if probeErr != nil {
		out["feedbackUnavailable"] = true
	}
	if tab.loading || tab.busyRequests(since) {
		out["pending"] = true
	}
	var requests []string
	for _, n := range tab.networkLogs {
		if n.StartSeq > since && !n.Failed && (n.Kind == "Fetch" || n.Kind == "XHR" || n.Kind == "Document") {
			requests = append(requests, networkSummary(n))
		}
	}
	if len(requests) > 0 {
		out["requests"] = requests[max(0, len(requests)-4):]
	}
	return out
}

var browserPrivateField = regexp.MustCompile("(?i)pass(word|wd|phrase)?|pwd|token|secret|cookie|auth|key|session|signature|credential|csrf|xsrf|bearer|jwt|otp|pin|验证码|密码|密钥")

func browserSafeJSON(raw string) string {
	if len(raw) > 256<<10 {
		return "正文过大"
	}
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return "仅显示 JSON 对象或数组"
	}
	switch value.(type) {
	case map[string]any, []any:
	default:
		return "仅显示 JSON 对象或数组"
	}
	var clean func(any, int) any
	clean = func(v any, depth int) any {
		if depth > 10 {
			return "…"
		}
		switch a := v.(type) {
		case map[string]any:
			for k, x := range a {
				if label, ok := x.(string); ok && (strings.EqualFold(k, "name") || strings.EqualFold(k, "key")) && browserPrivateField.MatchString(label) {
					return "[已脱敏]"
				}
			}
			for k, x := range a {
				if browserPrivateField.MatchString(k) {
					a[k] = "[已脱敏]"
				} else {
					a[k] = clean(x, depth+1)
				}
			}
		case []any:
			if len(a) == 2 {
				if label, ok := a[0].(string); ok && browserPrivateField.MatchString(label) {
					return "[已脱敏]"
				}
			}
			for i, x := range a {
				a[i] = clean(x, depth+1)
			}
		case string:
			if strings.HasPrefix(strings.TrimSpace(a), "{") || strings.HasPrefix(strings.TrimSpace(a), "[") {
				return "[嵌套文本已隐藏]"
			}
			return activityText(a, 512)
		}
		return v
	}
	data, _ := json.Marshal(clean(value, 0))
	return truncateHeadTailBytes(string(data), 4096)
}

func (tab *browserTab) networkDetail(id uint64, requestID string) {
	var n browserNetworkEntry
	for i := len(tab.networkLogs) - 1; i >= 0; i-- {
		if tab.networkLogs[i].ID == requestID {
			n = tab.networkLogs[i]
			break
		}
	}
	if n.ID == "" {
		tab.shell.respond(id, nil, fmt.Errorf("当前标签页没有该请求或记录已过期"))
		return
	}
	out := map[string]any{"request": networkSummary(n), "mime": n.MimeType, "bytes": n.Size}
	if u, err := url.Parse(n.URL); err == nil && u.RawQuery != "" {
		data, _ := json.Marshal(u.Query())
		out["query"] = browserSafeJSON(string(data))
	}
	params, _ := json.Marshal(map[string]string{"requestId": requestID})
	done := func() { tab.shell.respond(id, out, nil) }
	response := func() {
		if !n.Finished || !strings.Contains(strings.ToLower(n.MimeType), "json") || n.Size > 256<<10 {
			out["response"] = "仅显示已完成且不超过 256 KiB 的 JSON"
			done()
			return
		}
		tab.callCDP("Network.getResponseBody", string(params), func(hr int32, res string) {
			var data struct {
				Body          string
				Base64Encoded bool
			}
			if hr < 0 || json.Unmarshal([]byte(res), &data) != nil || data.Base64Encoded || data.Body == "" {
				out["response"] = "正文不可用"
			} else {
				out["response"] = browserSafeJSON(data.Body)
			}
			done()
		})
	}
	if !n.HasPost {
		response()
		return
	}
	tab.callCDP("Network.getRequestPostData", string(params), func(hr int32, res string) {
		var data struct{ PostData string }
		if hr < 0 || json.Unmarshal([]byte(res), &data) != nil || data.PostData == "" {
			out["post"] = "请求正文不可用"
		} else {
			out["post"] = browserSafeJSON(data.PostData)
		}
		response()
	})
}
