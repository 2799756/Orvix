package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const browserMCPGuidance = "网页预览和调试优先用共享内置浏览器 orvix_browser，复用本对话标签和登录状态，优先用 DOM 定位。能力不足时及时换用合适工具，避免无效重试。验证结束后保留页面，除非用户要求关闭。"

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// browserMCPServer 提供符合 MCP Streamable HTTP 规范的本地内置浏览器调试服务。
type browserMCPServer struct {
	batches sync.Map // tab ID -> active batch
	exec    browserExecutor
	token   string
}

// newBrowserMCPServer 绑定内置浏览器执行器与进程内独立 Bearer 令牌。
func newBrowserMCPServer(exec browserExecutor, token string) *browserMCPServer {
	return &browserMCPServer{exec: exec, token: token}
}

// browserMCPTools 返回内置浏览器 MCP 暴露的全部精简调试工具定义。
func browserMCPTools() []mcpToolDef {
	obj := func(props map[string]any, req ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": props}
		if len(req) > 0 {
			schema["required"] = req
		}
		return schema
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	num := func(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
	target := obj(map[string]any{"name": str("Exact visible label"), "role": str("Optional role, e.g. button or textbox"), "row": str("Containing row text")}, "name")
	return []mcpToolDef{
		{
			Name:        "browser_batch",
			Description: "Run 1-12 steps on one tab. Stops on tool or observed network failure, no rollback. Use wait to verify outcomes.",
			InputSchema: obj(map[string]any{"tab_id": str("Tab ID"), "steps": map[string]any{"type": "array", "minItems": 1, "maxItems": 12, "items": obj(map[string]any{
				"op":         map[string]any{"type": "string", "enum": []string{"click", "type", "select", "key", "wait"}},
				"target":     target,
				"ref":        str("Element ref"),
				"selector":   str("CSS"),
				"text":       str("Input, native option label/value or wait text"),
				"key":        str("Key combo"),
				"clear":      boolean("Replace input"),
				"stable":     boolean("Wait for layout"),
				"hidden":     boolean("Wait for selector to disappear"),
				"network":    str("Wait for URL containing text since preceding action"),
				"timeout_ms": num("Wait up to 15000ms"),
			}, "op")}}, "steps"),
		},
		{
			Name:        "browser_open",
			Description: "Open a URL in this conversation's browser. Background conversations do not take focus. Keep the page available after verification.",
			InputSchema: obj(map[string]any{
				"url":     str("Target http:// or https:// URL (e.g. http://localhost:5173)"),
				"new_tab": boolean("Open in a new tab instead of reusing the active tab"),
				"tab_id":  str("Optional target tab ID"),
			}, "url"),
		},
		{
			Name:        "browser_tabs",
			Description: "List, select or close this conversation's own tabs. Public tabs and tabs from other conversations are excluded.",
			InputSchema: obj(map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"list", "select", "close"}, "description": "Tab action (defaults to list)"},
				"tab_id": str("Tab ID for select or close"),
			}),
		},
		{
			Name:        "browser_snapshot",
			Description: "Read text, feedback and action refs (e1, e2). Focuses the active modal. Prefer delta after actions.",
			InputSchema: obj(map[string]any{
				"selector":  str("Limit to first CSS match, overriding modal focus"),
				"view":      map[string]any{"type": "string", "enum": []string{"auto", "actions", "viewport", "full"}, "description": "Auto limits long pages to viewport. actions keeps controls, feedback and row context."},
				"max_chars": num("Output budget 256-12500"),
				"delta":     boolean("Only changes since last matching snapshot, or full on first read"),
				"audit":     boolean("Return only possible layout, focus and blocked-control issues"),
				"details":   boolean("Include link URLs and page metadata"),
				"tab_id":    str("Optional tab ID (defaults to active tab)"),
			}),
		},
		{
			Name:        "browser_click",
			Description: "Click by ref, selector or viewport x/y. Returns current status, recent requests and new errors.",
			InputSchema: obj(map[string]any{
				"target":       target,
				"ref":          str("Element ref from browser_snapshot (e.g. 'e3')"),
				"selector":     str("CSS selector fallback when ref is omitted"),
				"x":            num("Viewport X coordinate (when clicking by coordinates)"),
				"y":            num("Viewport Y coordinate (when clicking by coordinates)"),
				"double_click": boolean("Perform a double click"),
				"right_click":  boolean("Perform a right click"),
				"tab_id":       str("Optional tab ID"),
			}),
		},
		{
			Name:        "browser_type",
			Description: "Type text into an input/textarea/contenteditable element by ref or CSS selector (or currently focused element).",
			InputSchema: obj(map[string]any{
				"target":   target,
				"text":     str("Text to type"),
				"ref":      str("Element ref from browser_snapshot"),
				"selector": str("CSS selector fallback"),
				"clear":    boolean("Clear existing text before typing"),
				"submit":   boolean("Press Enter after typing"),
				"tab_id":   str("Optional tab ID"),
			}, "text"),
		},
		{
			Name:        "browser_key",
			Description: "Press a keyboard key or shortcut (e.g. 'Enter', 'Escape', 'Tab', 'ArrowDown', 'Control+K').",
			InputSchema: obj(map[string]any{
				"key":    str("Key name or shortcut combo"),
				"tab_id": str("Optional tab ID"),
			}, "key"),
		},
		{
			Name:        "browser_scroll",
			Description: "Scroll the page or a scrollable container element.",
			InputSchema: obj(map[string]any{
				"direction": map[string]any{"type": "string", "enum": []string{"down", "up", "top", "bottom"}, "description": "Scroll direction when delta_y is omitted"},
				"delta_x":   num("Horizontal scroll pixels"),
				"delta_y":   num("Vertical scroll pixels"),
				"ref":       str("Optional scrollable container ref"),
				"selector":  str("Optional scrollable container CSS selector"),
				"tab_id":    str("Optional tab ID"),
			}),
		},
		{
			Name:        "browser_screenshot",
			Description: "Take a PNG screenshot of the built-in browser page. Returns both the image for visual inspection and a local file path you can embed as Markdown.",
			InputSchema: obj(map[string]any{
				"ref":       str("Crop PNG to snapshot ref"),
				"selector":  str("Crop to CSS match"),
				"clip":      obj(map[string]any{"x": num("Page CSS x"), "y": num("Page CSS y"), "width": num("CSS width"), "height": num("CSS height")}, "x", "y", "width", "height"),
				"full_page": boolean("Capture full scrollable page instead of viewport only"),
				"tab_id":    str("Optional tab ID"),
			}),
		},
		{
			Name:        "browser_console",
			Description: "Read deduplicated logs and request IDs. Reuse cursor as since, or pass request_id for redacted JSON.",
			InputSchema: obj(map[string]any{
				"since":       num("Only entries after this tab cursor"),
				"request_id":  str("Get redacted JSON request/response detail by network ID"),
				"only_errors": boolean("Only return warnings/errors and failed network requests (status >= 400 or network error)"),
				"clear":       boolean("Clear captured logs after reading"),
				"tab_id":      str("Optional tab ID"),
			}),
		},
		{
			Name:        "browser_eval",
			Description: "Evaluate a JavaScript expression in the page context (supports Promises) to inspect DOM, computed styles, or app state.",
			InputSchema: obj(map[string]any{
				"expression": str("JavaScript expression to evaluate"),
				"tab_id":     str("Optional tab ID"),
			}, "expression"),
		},
		{
			Name:        "browser_wait",
			Description: "Wait for all supplied conditions, or delay up to 15000ms.",
			InputSchema: obj(map[string]any{
				"text":         str("Wait until this text appears on the page"),
				"selector":     str("Wait until this CSS selector matches a visible element"),
				"hidden":       boolean("Wait until selector disappears"),
				"stable":       boolean("Wait for layout and short requests to settle"),
				"network":      str("Wait for a completed request URL containing this text"),
				"since":        num("Only requests after this tab cursor"),
				"url_contains": str("Wait until location.href contains this substring"),
				"ms":           num("Fixed wait duration in milliseconds (max 15000)"),
				"timeout_ms":   num("Maximum wait timeout in milliseconds (default 8000, max 15000)"),
				"tab_id":       str("Optional tab ID"),
			}),
		},
	}
}

// matchesToken 使用恒定时间校验 Bearer 令牌，防止令牌泄露。
func (m *browserMCPServer) matchesToken(header string) bool {
	if m.token == "" {
		return false
	}
	got, ok := strings.CutPrefix(strings.TrimSpace(header), "Bearer ")
	if !ok {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(m.token)) == 1
}

// ServeHTTP 处理 MCP Streamable HTTP 协议请求。
func (m *browserMCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	scope, scoped := scopedContext(r)
	if !scoped && !m.matchesToken(r.Header.Get("Authorization")) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(object{"error": "MCP 认证失败"})
		return
	}
	switch r.Method {
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	case http.MethodPost:
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		m.writeRPC(w, mcpRPCResponse{JSONRPC: "2.0", Error: &mcpRPCError{Code: -32700, Message: "读取请求失败"}})
		return
	}
	var req mcpRPCRequest
	if err := json.Unmarshal(body, &req); err != nil || req.Method == "" {
		m.writeRPC(w, mcpRPCResponse{JSONRPC: "2.0", Error: &mcpRPCError{Code: -32600, Message: "无效的 JSON-RPC 请求"}})
		return
	}
	// JSON-RPC 通知不返回响应正文，按 Streamable HTTP 规范返回 202。
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	ctx := r.Context()
	if scoped {
		ctx = context.WithValue(ctx, secretScopeKey{}, scope)
	}
	resp := m.dispatch(ctx, req)
	if req.Method == "initialize" {
		w.Header().Set("Mcp-Session-Id", "orvix-browser-1")
	}
	m.writeRPC(w, resp)
}

func (m *browserMCPServer) writeRPC(w http.ResponseWriter, resp mcpRPCResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func (m *browserMCPServer) dispatch(ctx context.Context, req mcpRPCRequest) mcpRPCResponse {
	resp := mcpRPCResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		version := "2025-03-26"
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &p) == nil && p.ProtocolVersion != "" {
			version = p.ProtocolVersion
		}
		resp.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "orvix_browser", "version": "1.0.0"},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "resources/list":
		resp.Result = map[string]any{"resources": []any{}}
	case "resources/templates/list":
		resp.Result = map[string]any{"resourceTemplates": []any{}}
	case "prompts/list":
		resp.Result = map[string]any{"prompts": []any{}}
	case "tools/list":
		tools := browserMCPTools()
		if scope, ok := ctx.Value(secretScopeKey{}).(*secretScope); ok {
			if scope.readOnly {
				tools = nil
			}
			if scope.peers != nil && !scope.historyOnly && scope.ctx.Err() == nil {
				tools = append(tools, peerToolDefs()...)
			}
			if !scope.historyOnly {
				tools = append(tools, secretTool())
			}
			if scope.resources != nil {
				tools = append(tools, attachmentTool(), frameTool())
			}
			if scope.history != nil {
				tools = append(tools, handoffReadTool())
			}
		}
		resp.Result = map[string]any{"tools": tools}
	case "tools/call":
		var call struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &call) != nil || call.Name == "" {
			resp.Error = &mcpRPCError{Code: -32602, Message: "缺少工具名称"}
			return resp
		}
		result, err := m.callTool(ctx, call.Name, call.Arguments)
		if err != nil {
			resp.Result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			}
			return resp
		}
		resp.Result = result
	default:
		resp.Error = &mcpRPCError{Code: -32601, Message: "不支持的方法: " + req.Method}
	}
	return resp
}

func (m *browserMCPServer) setOverlay(ctx context.Context, label string) {
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	_, _ = m.exec.call(c, browserShellReq{Op: "setAgentState", Active: true, Label: label})
}

// callTool 执行单个内置浏览器 MCP 工具并格式化文本或图片返回块。
func (m *browserMCPServer) callTool(ctx context.Context, name string, argsRaw json.RawMessage) (map[string]any, error) {
	if len(argsRaw) == 0 {
		argsRaw = []byte("{}")
	}
	textResult := func(s string) map[string]any {
		return map[string]any{"content": []map[string]any{{"type": "text", "text": s}}, "isError": false}
	}
	if name == "orvix_list_agents" || name == "orvix_delegate" {
		scope, ok := ctx.Value(secretScopeKey{}).(*secretScope)
		if !ok || scope.historyOnly || scope.peers == nil || scope.ctx.Err() != nil {
			return nil, fmt.Errorf("当前会话不可派单")
		}
		body, err := scope.peers.invoke(ctx, name, argsRaw)
		if err != nil {
			return nil, err
		}
		return textResult(body), nil
	}
	if name == "attachment_read" || name == "attachment_frame" {
		scope, ok := ctx.Value(secretScopeKey{}).(*secretScope)
		if !ok || scope.resources == nil || scope.ctx.Err() != nil {
			return nil, fmt.Errorf("当前任务没有附件访问权限")
		}
		if name == "attachment_frame" {
			return scope.resources.frame(scope.ctx, argsRaw)
		}
		url, err := scope.resources.referenceImage(scope.ctx, argsRaw)
		if err != nil {
			return nil, err
		}
		if url != "" {
			head, data, _ := strings.Cut(url, ",")
			return map[string]any{"content": []map[string]any{{"type": "image", "mimeType": strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64"), "data": data}}}, nil
		}
		body, err := scope.resources.readMCP(scope.ctx, argsRaw)
		if err != nil {
			return nil, err
		}
		return textResult(body), nil
	}
	if name == "handoff_read" {
		scope, ok := ctx.Value(secretScopeKey{}).(*secretScope)
		if !ok || scope.history == nil || scope.ctx.Err() != nil {
			return nil, fmt.Errorf("当前任务无法读取交接记录")
		}
		body, err := scope.history.read(argsRaw)
		if err != nil {
			return nil, err
		}
		return textResult(body), nil
	}
	if name == "request_secret" {
		s, ok := ctx.Value(secretScopeKey{}).(*secretScope)
		if !ok || s.historyOnly {
			return nil, fmt.Errorf("当前会话不支持密钥授权")
		}
		result, err := s.request(ctx, argsRaw)
		if err != nil {
			return nil, err
		}
		return textResult(result), nil
	}
	if s, ok := ctx.Value(secretScopeKey{}).(*secretScope); ok && s.readOnly {
		return nil, fmt.Errorf("只读授权连接不能操作浏览器")
	}
	jsonText := func(raw json.RawMessage) map[string]any {
		return textResult(string(raw))
	}

	switch name {
	case "browser_batch":
		result, err := m.runBatch(ctx, argsRaw)
		if err != nil {
			return nil, err
		}
		return textResult(result), nil
	case "browser_open":
		var a struct {
			URL    string `json:"url"`
			NewTab bool   `json:"new_tab"`
			TabID  string `json:"tab_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil {
			return nil, fmt.Errorf("参数格式无效：%w", err)
		}
		clean, err := validateBrowserURL(a.URL, m.exec.forbiddenOrigin())
		if err != nil {
			return nil, err
		}
		m.setOverlay(ctx, "Navigating...")
		raw, err := m.exec.call(ctx, browserShellReq{Op: "open", URL: clean, NewTab: a.NewTab, TabID: a.TabID})
		if err != nil {
			return nil, err
		}
		m.setOverlay(ctx, "Thinking...")
		return jsonText(raw), nil

	case "browser_tabs":
		var a struct {
			Action string `json:"action"`
			TabID  string `json:"tab_id"`
		}
		_ = json.Unmarshal(argsRaw, &a)
		op := "status"
		switch a.Action {
		case "", "list":
			op = "status"
		case "select":
			op = "selectTab"
		case "close":
			op = "closeTab"
		default:
			return nil, fmt.Errorf("不支持的标签操作: %s", a.Action)
		}
		raw, err := m.exec.call(ctx, browserShellReq{Op: op, TabID: a.TabID})
		if err != nil {
			return nil, err
		}
		return jsonText(raw), nil

	case "browser_snapshot":
		var a struct {
			View     string `json:"view"`
			MaxChars int    `json:"max_chars"`
			TabID    string `json:"tab_id"`
			Selector string `json:"selector"`
			Delta    bool   `json:"delta"`
			Audit    bool   `json:"audit"`
			Details  bool   `json:"details"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil {
			return nil, fmt.Errorf("快照参数无效: %w", err)
		}
		if a.View == "" {
			a.View = "auto"
		}
		if a.View != "auto" && a.View != "actions" && a.View != "viewport" && a.View != "full" || a.MaxChars != 0 && (a.MaxChars < 256 || a.MaxChars > 12500) {
			return nil, fmt.Errorf("快照模式或字符预算无效")
		}
		m.setOverlay(ctx, "Inspecting...")
		defer m.setOverlay(ctx, "Thinking...")
		raw, err := m.exec.call(ctx, browserShellReq{Op: "snapshot", TabID: a.TabID,
			Selector: a.Selector, View: a.View, MaxChars: a.MaxChars, SnapshotDelta: a.Delta, SnapshotDetails: a.Details, Audit: a.Audit})
		if err != nil {
			return nil, err
		}

		var snap struct {
			Tree string `json:"tree"`
		}
		if json.Unmarshal(raw, &snap) == nil && snap.Tree != "" {
			return textResult(snap.Tree), nil
		}
		return jsonText(raw), nil

	case "browser_click":
		var a struct {
			Target      *browserTarget `json:"target"`
			Ref         string         `json:"ref"`
			Selector    string         `json:"selector"`
			X           *float64       `json:"x"`
			Y           *float64       `json:"y"`
			DoubleClick bool           `json:"double_click"`
			RightClick  bool           `json:"right_click"`
			TabID       string         `json:"tab_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil {
			return nil, fmt.Errorf("参数格式无效：%w", err)
		}
		req := browserShellReq{
			Op:          "click",
			Target:      a.Target,
			TabID:       a.TabID,
			Ref:         strings.TrimSpace(a.Ref),
			Selector:    strings.TrimSpace(a.Selector),
			DoubleClick: a.DoubleClick,
			RightClick:  a.RightClick,
		}
		if a.X != nil && a.Y != nil {
			req.X, req.Y, req.HasXY = *a.X, *a.Y, true
		}
		if err := a.Target.validate(a.Ref, a.Selector, a.X != nil || a.Y != nil); err != nil {
			return nil, err
		}
		if req.Target == nil && req.Ref == "" && req.Selector == "" && !req.HasXY {
			return nil, fmt.Errorf("请提供 ref、selector 或 x/y 坐标")
		}
		m.setOverlay(ctx, "Clicking...")
		defer m.setOverlay(ctx, "Thinking...")
		raw, err := m.exec.call(ctx, req)
		if err != nil {
			return nil, err
		}

		return jsonText(raw), nil

	case "browser_type":
		var a struct {
			Target   *browserTarget `json:"target"`
			Text     string         `json:"text"`
			Ref      string         `json:"ref"`
			Selector string         `json:"selector"`
			Clear    bool           `json:"clear"`
			Submit   bool           `json:"submit"`
			TabID    string         `json:"tab_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil {
			return nil, fmt.Errorf("参数格式无效：%w", err)
		}
		if err := a.Target.validate(a.Ref, a.Selector, false); err != nil {
			return nil, err
		}
		m.setOverlay(ctx, "Typing...")
		defer m.setOverlay(ctx, "Thinking...")
		raw, err := m.exec.call(ctx, browserShellReq{
			Op:       "type",
			Target:   a.Target,
			TabID:    a.TabID,
			Text:     a.Text,
			Ref:      strings.TrimSpace(a.Ref),
			Selector: strings.TrimSpace(a.Selector),
			Clear:    a.Clear,
			Submit:   a.Submit,
		})
		if err != nil {
			return nil, err
		}

		return jsonText(raw), nil

	case "browser_key":
		var a struct {
			Key   string `json:"key"`
			TabID string `json:"tab_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil || strings.TrimSpace(a.Key) == "" {
			return nil, fmt.Errorf("请提供有效的按键名称")
		}
		m.setOverlay(ctx, "Pressing "+a.Key+"...")
		defer m.setOverlay(ctx, "Thinking...")
		raw, err := m.exec.call(ctx, browserShellReq{Op: "key", Key: a.Key, TabID: a.TabID})
		if err != nil {
			return nil, err
		}

		return jsonText(raw), nil

	case "browser_scroll":
		var a struct {
			Direction string  `json:"direction"`
			DeltaX    float64 `json:"delta_x"`
			DeltaY    float64 `json:"delta_y"`
			Ref       string  `json:"ref"`
			Selector  string  `json:"selector"`
			TabID     string  `json:"tab_id"`
		}
		_ = json.Unmarshal(argsRaw, &a)
		raw, err := m.exec.call(ctx, browserShellReq{
			Op:        "scroll",
			TabID:     a.TabID,
			Direction: a.Direction,
			DeltaX:    a.DeltaX,
			DeltaY:    a.DeltaY,
			Ref:       strings.TrimSpace(a.Ref),
			Selector:  strings.TrimSpace(a.Selector),
		})
		if err != nil {
			return nil, err
		}
		return jsonText(raw), nil

	case "browser_screenshot":
		var a struct {
			Ref      string       `json:"ref"`
			Selector string       `json:"selector"`
			Clip     *browserClip `json:"clip"`
			FullPage bool         `json:"full_page"`
			TabID    string       `json:"tab_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil {
			return nil, err
		}
		if err := validateBrowserCrop(a.Ref, a.Selector, a.Clip, a.FullPage); err != nil {
			return nil, err
		}
		m.setOverlay(ctx, "Capturing...")
		defer m.setOverlay(ctx, "Thinking...")
		raw, err := m.exec.call(ctx, browserShellReq{Op: "screenshot", Ref: a.Ref, Selector: a.Selector, Clip: a.Clip, FullPage: a.FullPage, TabID: a.TabID})
		if err != nil {
			return nil, err
		}
		var shot struct {
			Data  string `json:"data"`
			URL   string `json:"url"`
			Title string `json:"title"`
		}
		if err := json.Unmarshal(raw, &shot); err != nil || shot.Data == "" {
			return nil, fmt.Errorf("未获取到有效截图数据")
		}
		savedPath, err := m.exec.saveScreenshot(shot.Data)
		if err != nil {
			return nil, err
		}
		note := fmt.Sprintf("Screenshot captured for %s (%s)\nSaved path: %s", shot.Title, shot.URL, savedPath)
		return map[string]any{
			"content": []map[string]any{
				{"type": "image", "mimeType": "image/png", "data": shot.Data},
				{"type": "text", "text": note},
			},
			"isError": false,
		}, nil

	case "browser_console":
		var a struct {
			OnlyErrors bool   `json:"only_errors"`
			Clear      bool   `json:"clear"`
			TabID      string `json:"tab_id"`
			Since      uint64 `json:"since"`
			RequestID  string `json:"request_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil {
			return nil, err
		}
		req := browserShellReq{Op: "logs", OnlyErrors: a.OnlyErrors, Clear: a.Clear, TabID: a.TabID, Since: a.Since, Compact: true}
		if a.RequestID != "" {
			if a.Clear || a.OnlyErrors || a.Since != 0 {
				return nil, fmt.Errorf("请求详情不能同时筛选或清空日志")
			}
			req.Op = "networkDetail"
			req.RequestID = a.RequestID
		}
		raw, err := m.exec.call(ctx, req)
		if err != nil {
			return nil, err
		}
		return jsonText(raw), nil

	case "browser_eval":
		var a struct {
			Expression string `json:"expression"`
			TabID      string `json:"tab_id"`
		}
		if err := json.Unmarshal(argsRaw, &a); err != nil || strings.TrimSpace(a.Expression) == "" {
			return nil, fmt.Errorf("请提供待执行的 JavaScript 表达式")
		}
		if len(a.Expression) > 32768 {
			return nil, fmt.Errorf("表达式过长（上限 32 KiB）")
		}
		raw, err := m.exec.call(ctx, browserShellReq{Op: "eval", Expression: a.Expression, TabID: a.TabID})
		if err != nil {
			return nil, err
		}
		return jsonText(raw), nil

	case "browser_wait":
		result, err := m.waitForBrowser(ctx, argsRaw)
		if err != nil {
			return nil, err
		}
		return textResult(result), nil

	default:
		return nil, fmt.Errorf("未知工具: %s", name)
	}
}

// codexBrowserMCPArgs 为 Codex app-server 生成单次会话有效的内置浏览器 MCP 命令行覆盖参数。
func codexBrowserMCPArgs(cfg *browserMCPConfig, resources *attachmentSet) ([]string, []string) {
	if cfg == nil || cfg.URL == "" || cfg.Token == "" {
		return nil, nil
	}
	args := []string{
		"-c", "mcp_servers.orvix_browser.url=" + tomlString(cfg.URL),
		"-c", `mcp_servers.orvix_browser.bearer_token_env_var="ORVIX_BROWSER_MCP_TOKEN"`,
	}
	if cfg.Peers {
		args = append(args, "-c", "mcp_servers.orvix_browser.tool_timeout_sec=14400")
	}
	// 仅免除本轮内置只读附件工具的二次审批。调用时仍校验 scope 和附件编号。
	if resources != nil {
		for _, tool := range []string{attachmentTool().Name, frameTool().Name} {
			args = append(args, "-c", "mcp_servers.orvix_browser.tools."+tool+".approval_mode="+tomlString("approve"))
		}
	}
	env := []string{"ORVIX_BROWSER_MCP_TOKEN=" + cfg.Token}
	return args, env
}

// writeClaudeBrowserMCPConfig 为单次 Claude Code 调用写入临时 MCP 配置文件并返回清理函数。
func writeClaudeBrowserMCPConfig(cfg *browserMCPConfig) (string, func(), error) {
	if cfg == nil || cfg.URL == "" || cfg.Token == "" {
		return "", func() {}, nil
	}
	payload := map[string]any{
		"mcpServers": map[string]any{
			"orvix_browser": map[string]any{
				"type": "http",
				"url":  cfg.URL,
				"headers": map[string]string{
					"Authorization": "Bearer " + cfg.Token,
				},
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	f, err := os.CreateTemp("", "orvix-claude-mcp-*.json")
	if err != nil {
		return "", nil, fmt.Errorf("创建 Claude MCP 临时配置失败：%w", err)
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }
	if err := os.Chmod(path, 0600); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}
