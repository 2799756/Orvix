package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

//go:embed browser_probe.js
var browserProbeScript string

type browserWait struct {
	RequireSuccess bool   `json:"requireSuccess,omitempty"`
	Selector       string `json:"selector,omitempty"`
	Text           string `json:"text,omitempty"`
	URL            string `json:"url_contains,omitempty"`
	Hidden         bool   `json:"hidden,omitempty"`
	Stable         bool   `json:"stable,omitempty"`
	Network        string `json:"network,omitempty"`
	Since          uint64 `json:"since,omitempty"`
	MS             int    `json:"ms,omitempty"`
	Timeout        int    `json:"timeout_ms,omitempty"`
	TabID          string `json:"tab_id,omitempty"`
}
type browserProbe struct {
	browserWait
	Audit    bool   `json:"audit,omitempty"`
	Feedback bool   `json:"feedback,omitempty"`
	Capture  bool   `json:"capture,omitempty"`
	Ref      string `json:"ref,omitempty"`
}

func (p browserProbe) expression() string {
	args, _ := json.Marshal(p)
	return "(" + browserProbeScript + ")(" + string(args) + ")"
}

func (m *browserMCPServer) waitForBrowser(ctx context.Context, raw json.RawMessage) (string, error) {
	var a browserWait
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", err
	}
	return m.waitConditions(ctx, a)
}

func (m *browserMCPServer) waitConditions(ctx context.Context, a browserWait) (string, error) {
	if a.Hidden && a.Selector == "" {
		return "", fmt.Errorf("hidden 需要 selector")
	}
	if a.Since > 0 && a.Network == "" {
		return "", fmt.Errorf("since 需要 network")
	}
	if a.Selector == "" && a.Text == "" && a.URL == "" && !a.Stable && a.Network == "" {
		delay := min(max(a.MS, 100), 15000)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(delay) * time.Millisecond):
			return fmt.Sprintf("Waited %dms", delay), nil
		}
	}
	if a.Timeout <= 0 {
		a.Timeout = 8000
	}
	timeout := min(a.Timeout, 15000)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	previous, reason := "", "页面未响应"
	for {
		data, err := m.exec.call(ctx, browserShellReq{Op: "probe", Wait: &a, TabID: a.TabID})
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			return "", err
		}
		var state struct{ TabID, Layout, Reason, Request string }
		if err = json.Unmarshal(data, &state); err != nil {
			return "", err
		}
		if state.TabID == "" {
			return "", fmt.Errorf("未获得有效的浏览器状态")
		}
		if a.TabID != "" && a.TabID != state.TabID {
			return "", fmt.Errorf("等待期间标签页已切换")
		}
		a.TabID = state.TabID
		reason = state.Reason
		if reason == "" && a.Stable && (state.Layout == "" || state.Layout != previous) {
			reason = "页面布局尚未稳定"
		}
		if reason == "" {
			return "Condition satisfied" + state.Request, nil
		}
		previous = state.Layout
		select {
		case <-ctx.Done():
		case <-time.After(200 * time.Millisecond):
			continue
		}
		break
	}
	if ctx.Err() == context.Canceled {
		return "", ctx.Err()
	}
	return "", fmt.Errorf("等待超时（%dms）：%s", timeout, reason)
}

func (tab *browserTab) diagnose(id uint64, p browserProbe) {
	tab.evalJS(p.expression(), func(v any, err error) {
		if err != nil && tab.loading && !p.Audit {
			tab.shell.respond(id, map[string]any{"tabId": tab.id, "reason": "页面正在导航"}, nil)
			return
		}
		if err != nil || p.Audit {
			tab.shell.respond(id, v, err)
			return
		}
		result, ok := v.(map[string]any)
		if !ok {
			tab.shell.respond(id, nil, fmt.Errorf("页面状态不可用"))
			return
		}
		result["tabId"] = tab.id
		if p.Stable && (tab.loading || tab.busyRequests(0)) {
			result["reason"] = "仍有请求处理中"
			delete(result, "layout")
		}
		if p.Network != "" {
			found := false
			for i := len(tab.networkLogs) - 1; i >= 0; i-- {
				n := tab.networkLogs[i]
				if n.Seq > p.Since && (!p.RequireSuccess || n.StartSeq > p.Since) && n.Finished && matchesRequest(n, p.Network) {
					if p.RequireSuccess && n.Failed {
						tab.shell.respond(id, nil, fmt.Errorf("请求失败：%s", networkSummary(n)))
						return
					}
					result["request"] = " " + networkSummary(n)
					found = true
					break
				}
			}
			if !found {
				result["reason"] = "尚未收到匹配的请求结果"
			}
		}
		tab.shell.respond(id, result, nil)
	})
}

type browserClip struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

func validateBrowserCrop(ref, selector string, c *browserClip, full bool) error {
	modes := 0
	for _, on := range []bool{ref != "", selector != "", c != nil, full} {
		if on {
			modes++
		}
	}
	if modes > 1 {
		return fmt.Errorf("ref、selector、clip 和 full_page 只能选一个")
	}
	if c != nil && (c.X < 0 || c.Y < 0 || c.Width < 1 || c.Height < 1 || c.Width > 8192 || c.Height > 8192 || c.Width*c.Height > 16000000) {
		return fmt.Errorf("截图范围无效或超过 1600 万像素")
	}
	return nil
}

func (tab *browserTab) capture(id uint64, req browserShellReq) {
	capture := func(c *browserClip) {
		params := map[string]any{"format": "png", "captureBeyondViewport": req.FullPage || c != nil}
		if c != nil {
			if err := validateBrowserCrop("", "", c, false); err != nil {
				tab.shell.respond(id, nil, err)
				return
			}
			params["clip"] = map[string]any{"x": c.X, "y": c.Y, "width": c.Width, "height": c.Height, "scale": 1}
		}
		raw, _ := json.Marshal(params)
		tab.callCDP("Page.captureScreenshot", string(raw), func(hr int32, res string) {
			var out struct{ Data string }
			if hr < 0 || json.Unmarshal([]byte(res), &out) != nil || out.Data == "" {
				tab.shell.respond(id, nil, fmt.Errorf("截图未返回图像数据"))
				return
			}
			tab.shell.respond(id, map[string]any{"data": out.Data, "url": tab.url, "title": tab.title}, nil)
		})
	}
	if req.Ref == "" && req.Selector == "" {
		capture(req.Clip)
		return
	}
	p := browserProbe{Capture: true, Ref: req.Ref, browserWait: browserWait{Selector: req.Selector}}
	tab.evalJS(p.expression(), func(val any, err error) {
		if err != nil {
			tab.shell.respond(id, nil, err)
			return
		}
		raw, _ := json.Marshal(val)
		var c browserClip
		if err = json.Unmarshal(raw, &c); err != nil {
			tab.shell.respond(id, nil, err)
			return
		}
		capture(&c)
	})
}
