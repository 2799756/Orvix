package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	w "github.com/lxn/win"
)

func computerUseTestRequest(home string) agentRequest {
	return agentRequest{Lead: "Codex", Write: true, Permission: "full", codex: agentProfile{Home: home}, computerUse: true}
}

func TestComputerUseScope(t *testing.T) {
	q := computerUseTestRequest(t.TempDir())
	if !q.allowComputerUse() || !computerUseAllowedByConfig(q.codex) {
		t.Fatal("本地完全访问未开启")
	}
	for i, restrict := range []func(*agentRequest){
		func(r *agentRequest) { r.Write = false },
		func(r *agentRequest) { r.Permission = "" },
		func(r *agentRequest) { r.remote = true },
		func(r *agentRequest) { r.Review = true },
		func(r *agentRequest) { r.Plan = true },
		func(r *agentRequest) { r.Helper = "Claude Code" },
		func(r *agentRequest) { r.side = true },
	} {
		r := q
		restrict(&r)
		if r.allowComputerUse() {
			t.Fatal(i)
		}
	}
	for _, cfg := range []string{`[features]
computer_use=false`, `[plugins."unified-computer-use@openai-bundled"]
enabled=false`, `[mcp_servers.cua_repl]
command="custom"`, "invalid config"} {
		if err := os.WriteFile(filepath.Join(q.codex.Home, "config.toml"), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if computerUseAllowedByConfig(q.codex) {
			t.Fatal("覆盖实例设置")
		}
	}
	if computerUseArgs(t.TempDir()) != nil {
		t.Fatal("缺失组件仍加载")
	}
}

func fixtureComputerUseBin(t *testing.T) (string, string) {
	t.Helper()
	local := t.TempDir()
	root := filepath.Join(local, "OpenAI", "Codex", "runtimes", "cua_node")
	bin := filepath.Join(root, "0123456789abcdef", "bin")
	for _, name := range []string{"node.exe", "node_repl.exe", "node_modules/@oai/cua-repl/bin/cua-repl.mjs",
		"node_modules/@oai/cua/package.json", "node_modules/@oai/sky/bin/windows/codex-computer-use.exe"} {
		path := filepath.Join(bin, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "ffffffffffffffff", "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	return local, bin
}

func TestComputerUseRuntimeSelection(t *testing.T) {
	local, bin := fixtureComputerUseBin(t)
	args := computerUseArgs(local)
	if len(args) != 2 || !strings.Contains(args[1], "0123456789abcdef") || strings.Contains(args[1], "CODEX_HOME") {
		t.Fatal("未选择完整的独立运行包")
	}
	if err := os.Remove(filepath.Join(bin, "node_repl.exe")); err != nil {
		t.Fatal(err)
	}
	if computerUseArgs(local) != nil {
		t.Fatal("运行包损坏后仍加载")
	}
}

func TestComputerUseFallback(t *testing.T) {
	q := computerUseTestRequest(t.TempDir())
	q.browserMCP = &browserMCPConfig{Token: "test", URL: "http://localhost"}
	for _, ready := range []bool{false, true} {
		data := `{"id":1,"result":{}}
{"id":8,"result":{"data":[]}}
{"id":2,"result":{"thread":{"id":"t"},"sandbox":{"type":"dangerFullAccess"},"approvalPolicy":"never"}}
`
		if ready {
			data = strings.Replace(data, "[]", `[{"name":"cua_repl","tools":{"js":{}}}]`, 1)
			policy, _ := json.Marshal(computerUsePolicy())
			data = strings.Replace(data, `"never"`, string(policy), 1)
		}
		var out bytes.Buffer
		c, _, err := openCodexThread(strings.NewReader(data), &out, q, t.TempDir())
		if err != nil || c.computerUse != ready || strings.Contains(out.String(), "Computer Use") != ready || !strings.Contains(out.String(), "orvix_browser") {
			t.Fatal(ready, err)
		}
		if ready {
			mismatch := strings.Replace(data, `"mcp_elicitations":true`, `"mcp_elicitations":false`, 1)
			if _, _, err := openCodexThread(strings.NewReader(mismatch), io.Discard, q, t.TempDir()); err == nil {
				t.Fatal("不能接受静默拒绝应用授权的策略")
			}
		} else {
			for _, reply := range []string{
				`"error":{"code":-32601,"message":"Method not found"}`,
				`"result":{"data":[{"name":"cua_repl","tools":{"js_reset":{}}}]}`,
			} {
				out.Reset()
				broken := strings.Replace(data, `"result":{"data":[]}`, reply, 1)
				client, meta, err := openCodexThread(strings.NewReader(broken), &out, q, t.TempDir())
				if err != nil || meta.Thread != "t" || client.computerUse || strings.Contains(out.String(), "Computer Use") || !strings.Contains(out.String(), "orvix_browser") {
					t.Fatal("组件探测失败后未能回退到普通对话", err)
				}
			}
		}
	}
}

func TestComputerUseStopWithPendingConsent(t *testing.T) {
	q := computerUseTestRequest(t.TempDir())
	f := codexFrame{ID: json.RawMessage("7"), Method: "mcpServer/elicitation/request", Params: json.RawMessage(`{"mode":"form","serverName":"cua_repl","message":"Allow test app?","requestedSchema":{"type":"object","properties":{}}}`)}
	for range 32 {
		ctx, stop := context.WithCancel(t.Context())
		var out bytes.Buffer
		c := codexRPC{computerUse: true, out: json.NewEncoder(&out)}
		decisions := make(chan string, 1)
		err := c.interact(ctx, f, q, true, codexApproval{}, decisions, func(e agentEvent) {
			if e.Approval != "" {
				decisions <- "accept"
				stop()
			}
		})
		stop()
		if err != context.Canceled || out.Len() != 0 {
			t.Fatal("任务停止后仍处理了排队的桌面授权")
		}
	}
}

func TestComputerUseConsent(t *testing.T) {
	q := computerUseTestRequest(t.TempDir())
	for _, test := range []struct{ decision, field, expected string }{
		{"accept", "", "accept"},
		{"decline", "", "decline"},
		{"accept", `"approval":{"type":"string","oneOf":[{"const":"once"},{"const":"always"}]}`, "accept"},
		{"accept", `"approval":{"type":"string","enum":["always"]}`, "cancel"},
		{"accept", `"approval":{"type":"string","enum":["always"],"oneOf":[{"const":"once"}]}`, "cancel"},
		{"accept", `"approval":{"type":"string","enum":["once"],"oneOf":[{"const":"always"}]}`, "cancel"},
		{"accept", `"approval":{"type":"string","enum":["once"],"const":"always"}`, "cancel"},
		{"accept", `"approval":{"type":"string","oneOf":[{"const":"once"},{"const":"once"}]}`, "cancel"},
		{"accept", `"approval":{"type":"string","enum":["once","always"],"oneOf":[{"const":"once"}]}`, "accept"},
		{"accept", `"password":{"type":"string"}`, "cancel"},
	} {
		var out bytes.Buffer
		c := codexRPC{computerUse: true, out: json.NewEncoder(&out)}
		f := codexFrame{ID: json.RawMessage("7"), Method: "mcpServer/elicitation/request", Params: json.RawMessage(`{"mode":"form","serverName":"cua_repl","message":"Allow test app?","requestedSchema":{"type":"object","properties":{` + test.field + `}}}`)}
		decisions := make(chan string, 1)
		decisions <- test.decision
		if err := c.interact(t.Context(), f, q, true, codexApproval{}, decisions, func(agentEvent) {}); err != nil || !strings.Contains(out.String(), `"action":"`+test.expected+`"`) || strings.Contains(out.String(), "always") {
			t.Fatal(err, out.String())
		}
		if test.field != "" && test.expected == "accept" && !strings.Contains(out.String(), `"approval":"once"`) {
			t.Fatal(out.String())
		}
	}
}

// 真实 Codex 与官方组件，仅对测试进程的临时窗口请求访问。模型响应全部由本地模拟。
func TestLocalComputerUse(t *testing.T) {
	if os.Getenv("ORVIX_TEST_CUA") != "1" {
		t.Skip("需本机 Codex 桌面运行包")
	}
	for _, decision := range []string{"browser-off", "browser-broken", "browser", "accept", "decline", "stop"} {
		t.Run(decision, func(t *testing.T) { checkLocalComputerUse(t, decision) })
	}
}

func checkLocalComputerUse(t *testing.T, decision string) {
	if decision == "browser-broken" {
		local, _ := fixtureComputerUseBin(t)
		t.Setenv("LOCALAPPDATA", local)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	title := fmt.Sprintf("OrvixCUATest%d", os.Getpid())
	hwnd := w.CreateWindowEx(w.WS_EX_NOACTIVATE, u("STATIC"), u(title), w.WS_OVERLAPPEDWINDOW, 40, 40, 280, 100, 0, 0, 0, nil)
	if hwnd == 0 {
		t.Fatal("创建测试窗口失败")
	}
	defer w.DestroyWindow(hwnd)
	w.ShowWindow(hwnd, w.SW_SHOWNOACTIVATE)
	home, dir := t.TempDir(), t.TempDir()
	var browserCalls atomic.Int32
	exec := &fakeBrowserExec{handler: func(req browserShellReq) (any, error) {
		return rpcFields{"title": fmt.Sprint("BrowserVerified", browserCalls.Add(1))}, nil
	}}
	browser := httptest.NewServer(newBrowserMCPServer(exec, "fixture-token"))
	defer browser.Close()
	bridge := newBrowserBridge("", nil)
	registerBrowserRuntime(bridge, browser.URL, "fixture-token", nil)
	defer unregisterBrowserRuntime(bridge)
	screenshotCode := fmt.Sprintf(`const target = state.apps.flatMap(a => a.windows ?? []).find(x => x.title === "%s");
if (!target) throw Error("missing-target");
const app = await cua.getApp({windowId:target.id});
if ((await app.getScreenshot())?.length > 0) console.log("CUA"+"Verified")`, title)
	var calls atomic.Int32
	var success atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(wr http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/responses" {
			http.NotFound(wr, r)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		n := calls.Add(1)
		wr.Header().Set("Content-Type", "text/event-stream")
		send := func(kind string, v rpcFields) {
			v["type"] = kind
			b, _ := json.Marshal(v)
			fmt.Fprintf(wr, "event: %s\ndata: %s\n\n", kind, b)
		}
		resp := fmt.Sprint("resp_", n)
		send("response.created", rpcFields{"response": rpcFields{"id": resp, "status": "in_progress"}})
		item := rpcFields{"id": "msg_1", "type": "message", "role": "assistant", "phase": "final_answer", "content": []rpcFields{{"type": "output_text", "text": "done"}}}
		desktop := !strings.HasPrefix(decision, "browser")
		if n == 1 {
			enabled := decision != "browser-off" && decision != "browser-broken"
			if bytes.Contains(body, []byte(computerUseGuidance)) != enabled || bytes.Contains(body, []byte("mcp__cua_repl")) != enabled || !bytes.Contains(body, []byte("orvix_browser")) {
				t.Error("工具或提示与本轮权限不符")
			}
			item = rpcFields{"id": "fc_1", "type": "function_call", "call_id": "call_1", "namespace": "mcp__orvix_browser", "name": "browser_tabs", "arguments": "{}"}
		} else if n == 2 && desktop {
			if !bytes.Contains(body, []byte("BrowserVerified")) {
				t.Error("桌面操作前内置浏览器不可用")
			}
			code := "const state = await cua.getState();"
			if decision != "accept" {
				code += "\n" + screenshotCode
			}
			args, _ := json.Marshal(rpcFields{"code": code})
			item = rpcFields{"id": "fc_2", "type": "function_call", "call_id": "call_2", "namespace": "mcp__cua_repl", "name": "js", "arguments": string(args)}
		} else if decision == "stop" {
			// 取消审批并重载工作台后，只允许追加一次普通对话。
			if n != 3 || !bytes.Contains(body, []byte("resume-test")) {
				t.Error("审批取消后出现重复请求")
			}
		} else if !desktop {
			success.Store(bytes.Contains(body, []byte("BrowserVerified")))
		} else if decision == "accept" {
			switch n {
			case 3:
				code := screenshotCode
				args, _ := json.Marshal(rpcFields{"code": code})
				item = rpcFields{"id": "fc_3", "type": "function_call", "call_id": "call_3", "namespace": "mcp__cua_repl", "name": "js", "arguments": string(args)}
			case 4:
				if !bytes.Contains(body, []byte("CUAVerified")) {
					t.Error("分步定位和截图失败")
				}
				item = rpcFields{"id": "fc_4", "type": "function_call", "call_id": "call_4", "namespace": "mcp__orvix_browser", "name": "browser_tabs", "arguments": "{}"}
			case 5:
				success.Store(bytes.Contains(body, []byte("BrowserVerified2")))
			case 6:
				if !bytes.Contains(body, []byte("second-turn-test")) {
					t.Error("未收到第二轮请求")
				}
				code := fmt.Sprintf(`const nextState = await cua.getState();
const nextTarget = nextState.apps.flatMap(a => a.windows ?? []).find(x => x.title === "%s");
const nextApp = await cua.getApp({windowId:nextTarget.id});
console.log("Granted"+"Again")`, title)
				args, _ := json.Marshal(rpcFields{"code": code})
				item = rpcFields{"id": "fc_6", "type": "function_call", "call_id": "call_6", "namespace": "mcp__cua_repl", "name": "js", "arguments": string(args)}
			case 7:
				success.Store(bytes.Contains(body, []byte("not approved")) && !bytes.Contains(body, []byte("GrantedAgain")))
			}
		} else {
			success.Store(bytes.Contains(body, []byte("not approved")) && !bytes.Contains(body, []byte("CUAVerified")))
		}

		send("response.output_item.added", rpcFields{"item": item, "output_index": 0})
		send("response.output_item.done", rpcFields{"item": item, "output_index": 0})
		send("response.completed", rpcFields{"response": rpcFields{"id": resp, "status": "completed", "output": []any{item}}})
	}))
	defer server.Close()
	cfg := fmt.Sprintf(`model="gpt-6.1-sol"
model_provider="loopback"
cli_auth_credentials_store="file"
[model_providers.loopback]
name="loopback"
base_url="%s/v1"
wire_api="responses"
request_max_retries=0
stream_max_retries=0
`, server.URL)
	if decision == "browser-off" {
		cfg += "\n[features]\ncomputer_use=false\n"
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	q := computerUseTestRequest(home)
	q.ID, q.Project, q.Prompt, q.Model = 1, "p", "test", "gpt-6.1-sol"
	q.computerUse = false
	q.codex.Name = "local"
	st := &chatStore{file: filepath.Join(t.TempDir(), "chats.json"), jobs: agentSessions{}}
	sessions := st.jobs
	dirs := map[string]string{"p": dir}
	events := make(chan func(), 128)
	approvals := 0
	var approvalID string
	send := func(sendID int64) {
		t.Helper()
		if err := st.handle(chatCommand{Action: "send", ID: q.ID, SendID: sendID, Request: q}, dirs); err != nil {
			t.Fatal(err)
		}
		st.schedule(dirs, func(req agentRequest, path string) error {
			req.codex = q.codex
			return sessions.start(req, path, func(f func()) { events <- f }, st.update)
		})
	}
	defer func() {
		if st.db != nil {
			defer st.db.Close()
		}
		if job := sessions[q.ID]; job != nil {
			job.cancel()
		}
		if a := takeAgent(q.ID); a != nil {
			a.cancel()
			<-a.done
		}
	}()
	send(1)
	chat := st.find(q.ID)
	timeout := time.After(40 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	run := func(action, staleID string) {
		t.Helper()
		for len(sessions) > 0 {
			select {
			case <-timeout:
				t.Fatal("工作台调用超时")
			case f := <-events:
				f()
				if chat.Status == "待确认" && chat.ApprovalID != approvalID {
					if !strings.Contains(chat.Approval, "Computer Use") || !strings.Contains(chat.Approval, "use test?") || strings.HasPrefix(decision, "browser") {
						t.Fatal("非预期审批")
					}
					approvals++
					approvalID = chat.ApprovalID
					if decision == "stop" {
						st.stop(chat)
						continue
					}
					if staleID != "" && st.handle(chatCommand{ID: q.ID, Action: "accept", ApprovalID: staleID}, dirs) == nil {
						t.Fatal("上一轮授权编号仍可使用")
					}
					cmd := chatCommand{ID: q.ID, Action: action, ApprovalID: approvalID}
					if err := st.handle(cmd, dirs); err != nil {
						t.Fatal(err)
					}
					if st.handle(cmd, dirs) == nil {
						t.Fatal("重复授权生效")
					}
				}
			case <-ticker.C:
				var msg w.MSG
				for w.PeekMessage(&msg, 0, 0, 0, w.PM_REMOVE) {
					w.TranslateMessage(&msg)
					w.DispatchMessage(&msg)
				}
			}
		}
		if chat.Thread == "" || chat.ApprovalID != "" || chat.Interaction != nil {
			t.Fatal("线程丢失或残留授权")
		}
	}
	run(decision, "")
	if decision == "stop" {
		if chat.Status != "已停止" || approvals != 1 || calls.Load() != 2 {
			t.Fatal("停止后继续执行")
		}
		if st.handle(chatCommand{ID: q.ID, Action: "accept", ApprovalID: approvalID}, dirs) == nil {
			t.Fatal("已停止的请求仍可批准")
		}
		if err := st.save(); err != nil {
			t.Fatal(err)
		}
		thread := chat.Thread
		st.db.Close()
		loaded, err := loadChats(st.file)
		if err != nil {
			t.Fatal(err)
		}
		st, sessions = loaded, loaded.jobs
		q.Prompt = "resume-test"
		send(2)
		for len(sessions) > 0 {
			select {
			case <-timeout:
				t.Fatal("恢复对话超时")
			case f := <-events:
				f()
			}
		}
		chat = st.find(q.ID)
		if chat.Thread != thread || chat.Status != "已完成" || chat.ApprovalID != "" || calls.Load() != 3 {
			t.Fatalf("重载续聊失败，状态 %s，调用次数 %d", chat.Status, calls.Load())
		}
		return
	}
	failed := chat.Status != "已完成"
	wantCalls := int32(2)
	if !strings.HasPrefix(decision, "browser") {
		wantCalls = 3
		if decision == "accept" {
			wantCalls = 5
		}
		if approvals == 0 {
			t.Error("缺少应用授权")
		}
	}
	if failed || (decision == "decline" && approvals != 1) || calls.Load() != wantCalls || !success.Load() {
		t.Fatalf("failed=%v approvals=%d calls=%d success=%v", failed, approvals, calls.Load(), success.Load())
	}
	if decision == "accept" {
		thread, firstID, count := chat.Thread, approvalID, approvals
		success.Store(false)
		q.Prompt = "second-turn-test"
		send(2)
		run("decline", firstID)
		if chat.Thread != thread || chat.Status != "已完成" || approvals != count+1 || calls.Load() != 7 || !success.Load() {
			t.Fatalf("跨轮重新授权失败，新增审批 %d，调用 %d，拒绝生效 %v", approvals-count, calls.Load(), success.Load())
		}
	}
}
