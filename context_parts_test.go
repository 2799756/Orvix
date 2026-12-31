package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestContextPartsIncompleteUsage(t *testing.T) {
	c := callStat{ContextParts: &contextParts{}}
	c.recordCodexContext(&codexTokens{Last: &tokenCount{Total: 80}, ModelContextWindow: 100})
	c.recordCodexContext(&codexTokens{ModelContextWindow: 200})
	c.recordCodexContext(&codexTokens{Last: &tokenCount{Total: 90}})
	if c.ContextUsed != 80 || c.ContextSize != 100 || c.ContextParts.Last.Total != 80 {
		t.Fatal("不完整通知覆盖了 Codex 窗口")
	}
	stat := &callStat{ContextUsed: 800, ContextSize: 1000}
	turn := acpTurn{stat: stat, session: "s"}
	for _, used := range []string{"", `,"used":null`, `,"used":-1`, `,"used":0`} {
		if err := turn.update(json.RawMessage(`{"sessionId":"s","update":{"sessionUpdate":"usage_update","size":1000` + used + `}}`)); err != nil {
			t.Fatal(err)
		}
		if (stat.ContextUsed == 0) != (used == `,"used":0`) {
			t.Fatalf("used %q: %d", used, stat.ContextUsed)
		}
	}
}

func TestContextPartsReport(t *testing.T) {
	for _, lead := range []string{"Codex", "Antigravity"} {
		t.Run(lead, func(t *testing.T) {
			dir := t.TempDir()
			dirs := map[string]string{"p": dir}
			s := &chatSession{ID: 1, Lead: lead, Project: "p", Dir: dir, Thread: "one", Status: "已完成"}
			store := &chatStore{file: filepath.Join(dir, "sessions"), items: []*chatSession{s}}
			store.update(agentEvent{ID: 1, Agent: lead, Stat: &callStat{Agent: lead, ContextUsed: 80, ContextSize: 100, ContextParts: &contextParts{Chat: 40}}})
			store.update(agentEvent{ID: 1, Agent: lead, Stat: &callStat{Agent: lead, Failed: true}})
			if err := store.save(); err != nil {
				t.Fatal(err)
			}
			store.db.Close()
			store, err := loadChats(store.file)
			if err != nil {
				t.Fatal(err)
			}
			defer store.db.Close()
			v := store.snapshot(dirs, 1)[0]
			if r := v.ContextReport; r == nil || r.Size != 100 || r.Used != 80 || r.Parts == nil || r.Parts.Chat != 40 || len(v.Stats) != 1 || !v.Stats[0].Failed || v.Stats[0].ContextUsed != 0 {
				t.Fatalf("恢复窗口或保留失败记录异常: %+v", r)
			}
			store.update(agentEvent{ID: 1, Agent: lead, Stat: &callStat{Agent: lead, ContextUsed: 90, ContextSize: 100}})
			if store.snapshot(dirs, 1)[0].ContextReport != nil {
				t.Fatal("新上报未生效")
			}
			store.update(agentEvent{ID: 1, Agent: lead, Thread: "two"})
			if r := store.snapshot(dirs, 1)[0].ContextReport; r == nil || r.Size != 0 {
				t.Fatal("跨线程沿用旧记录")
			}
		})
	}
}

func TestContextPartsCodexPrefix(t *testing.T) {
	home := t.TempDir()
	const id = "018bcfe5-6800-7234-8234-123456789abc"
	root := filepath.Join(home, "sessions", time.UnixMilli(0x018bcfe56800).Format("2006/01/02"))
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "rollout-test-"+id+".jsonl")
	const log = `{"type":"session_meta","payload":{"id":"` + id + `","base_instructions":{"text":"base"}}}
{"type":"response_item","payload":{"type":"additional_tools","role":"developer","tools":[{"name":"tool"}]}}
{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"base"},{"type":"input_text","text":"role"},{"type":"input_text","text":"more"}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions for demo"}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"question"}]}}
{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"later"}]}}`
	if err := os.WriteFile(path, []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	v := newContextParts("role", "question", 0)
	v.readCodexPrefix(home, path, id, "role")
	if v.Instructions != 2 || v.System != 1 || v.Rules != estimateContextTokens("# AGENTS.md instructions for demo") || v.Definitions != estimateContextTokens(`[{"name":"tool"}]`) {
		t.Fatal(v)
	}
	p := nativeProgress{}
	s := callStat{Agent: "Codex", ContextUsed: 100, ContextParts: v}
	p.recordContext(&s)
	s.resumed = true
	s.ContextParts = newContextParts("role", "next", 0)
	s.ContextParts.readCodexPrefix(home, "", id, "role")
	p.recordContext(&s)
	if p.Parts.Instructions != 2 || p.Parts.Rules != v.Rules || p.Parts.Definitions != v.Definitions {
		t.Fatal(p.Parts)
	}
	var other contextParts
	other.readCodexPrefix(t.TempDir(), path, id, "role")
	if other != (contextParts{}) {
		t.Fatal("跨实例读取")
	}
	if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"id":"wrong","base_instructions":{"text":"base"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	other.readCodexPrefix(home, path, id, "role")
	if other != (contextParts{}) {
		t.Fatal("跨线程读取")
	}
}

func TestContextPartsACPInputs(t *testing.T) {
	parts := &contextParts{}
	turn := acpTurn{q: agentRequest{contextParts: parts}, tools: map[string]*acpTool{}, emit: func(agentEvent) {}}
	turn.answer.WriteString("abcd")
	turn.commentary()
	start := acpToolCall{ToolCallID: "a", Name: "run_command", RawInput: json.RawMessage(`{"command":"dir"}`)}
	for _, v := range []acpToolCall{start, start, {ToolCallID: "a", Status: "completed", RawOutput: json.RawMessage(`{"output":"abcd"}`)}} {
		if err := turn.toolUpdate(v); err != nil {
			t.Fatal(err)
		}
	}
	if parts.Chat != 1 || parts.Calls != estimateContextTokens(start.Name)+estimateContextTokens(string(start.RawInput)) || parts.BuiltinTools != 1 || parts.Tools != 1 {
		t.Fatal(parts)
	}
}

func TestContextPartsACP(t *testing.T) {
	parts := &contextParts{}
	turn := acpTurn{q: agentRequest{contextParts: parts}, tools: map[string]*acpTool{}, emit: func(agentEvent) {}}
	var calls int64
	for _, start := range []acpToolCall{
		{Name: "call_mcp_tool", RawInput: json.RawMessage(`{"ServerName":"orvix_browser","ToolName":"browser_eval"}`)},
		{Name: "call_mcp_tool", Args: json.RawMessage(`{"ServerName":"other"}`)},
		{Name: "call_mcp_tool", RawInput: json.RawMessage(`{"ServerName":"orvix_browser","ToolName":"attachment_read"}`)},
		{Name: "call_mcp_tool"},
		{Name: "view_file"},
	} {
		start.ToolCallID = "1"
		calls += estimateContextTokens(start.Name) + estimateContextTokens(string(start.Args)) + estimateContextTokens(string(start.RawInput))
		if err := turn.toolUpdate(start); err != nil {
			t.Fatal(err)
		}
		var end acpToolCall
		if err := json.Unmarshal([]byte(`{"toolCallId":"1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"abcd"}}]}`), &end); err != nil {
			t.Fatal(err)
		}
		if err := turn.toolUpdate(end); err != nil {
			t.Fatal(err)
		}
	}
	if *parts != (contextParts{Calls: calls, Tools: 4, OrvixTools: 1, OtherMCP: 1, BuiltinTools: 1, Attachments: 1}) {
		t.Fatal(parts)
	}
}

func TestContextPartsLastUsage(t *testing.T) {
	p := nativeProgress{}
	stat := callStat{Agent: "Codex", ContextUsed: 100, ContextParts: &contextParts{
		Chat: 80, Calls: 80, Last: &tokenCount{Input: 70, Cache: 50, Output: 30, Thinking: 20, Total: 100},
	}}
	p.recordContext(&stat)
	if p.Parts.Calls != 40 || p.Parts.Chat != 40 || p.Parts.Last == nil {
		t.Fatal(p.Parts)
	}
	data, err := json.Marshal(p)
	var restored nativeProgress
	if err != nil || json.Unmarshal(data, &restored) != nil || restored.Parts.Last.Thinking != 20 {
		t.Fatal(string(data), err)
	}
	stat.resumed = true
	stat.ContextParts = &contextParts{Calls: 5, Last: &tokenCount{Total: 100}}
	restored.recordContext(&stat)
	if restored.Parts.Calls != 45 || restored.Parts.Last != nil {
		t.Fatal(restored.Parts)
	}
	stat.ContextParts = &contextParts{reset: true}
	restored.recordContext(&stat)
	if restored.Parts.Calls != 0 {
		t.Fatal(restored.Parts)
	}
}

func TestContextParts(t *testing.T) {
	v := newContextParts("指令", "附件abcd", 2)
	v.addMCP("orvix_browser", "attachment_read", json.RawMessage(`{"content":[{"type":"text","text":"文件"},{"type":"image","data":"ignored"}]}`))
	v.addMCP("other", "attachment_read", json.RawMessage(`{"content":[{"type":"text","text":"12345678"}]}`))
	if *v != (contextParts{System: 2, Chat: 1, Tools: 2, OtherMCP: 2, Attachments: 4}) {
		t.Fatal(v)
	}
	p := nativeProgress{}
	stat := callStat{Agent: "Codex", ContextUsed: 20, ContextSize: 100, ContextParts: v}
	p.recordContext(&stat)
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var restored nativeProgress
	if err = json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	stat.resumed = true
	stat.ContextParts = newContextParts("指令", "问题", 0)
	stat.ContextParts.addToolText(builtinTool, "abcd")
	stat.ContextParts.addMCP("orvix_browser", "browser_eval", json.RawMessage(`{"content":[{"type":"text","text":"页面"}]}`))
	restored.recordContext(&stat)
	if got := stat.ContextParts; got.Tools != 5 || got.BuiltinTools != 1 || got.OrvixTools != 2 || got.OtherMCP != 2 {
		t.Fatal(got)
	}
	if stat.ContextParts.Chat != 3 || stat.ContextParts.System != 2 || stat.ContextParts.Attachments != 4 || p.Parts.Chat != 1 {
		t.Fatal(stat.ContextParts)
	}
	stat.ContextParts = &contextParts{Chat: 2, reset: true}
	restored.recordContext(&stat)
	if got := stat.ContextParts; got.Chat != 2 || got.Tools != 0 || got.BuiltinTools+got.OrvixTools+got.OtherMCP != 0 {
		t.Fatal(stat.ContextParts)
	}
	stat.ContextUsed = 5
	stat.ContextParts = &contextParts{Chat: 100, Tools: 100, BuiltinTools: 39, OrvixTools: 40, OtherMCP: 21}
	restored.recordContext(&stat)
	if got := stat.ContextParts; got.Chat != 2 || got.Tools != 2 || got.BuiltinTools+got.OrvixTools+got.OtherMCP != 2 {
		t.Fatal(stat.ContextParts)
	}
}
