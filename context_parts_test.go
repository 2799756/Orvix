package main

import (
	"encoding/json"
	"testing"
)

func TestContextPartsACP(t *testing.T) {
	parts := &contextParts{}
	turn := acpTurn{q: agentRequest{contextParts: parts}, tools: map[string]*acpTool{}, emit: func(agentEvent) {}}
	for _, start := range []acpToolCall{
		{Name: "call_mcp_tool", RawInput: json.RawMessage(`{"ServerName":"orvix_browser","ToolName":"browser_eval"}`)},
		{Name: "call_mcp_tool", Args: json.RawMessage(`{"ServerName":"other"}`)},
		{Name: "call_mcp_tool", RawInput: json.RawMessage(`{"ServerName":"orvix_browser","ToolName":"attachment_read"}`)},
		{Name: "call_mcp_tool"},
		{Name: "view_file"},
	} {
		start.ToolCallID = "1"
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
	if *parts != (contextParts{Tools: 4, OrvixTools: 1, OtherMCP: 1, BuiltinTools: 1, Attachments: 1}) {
		t.Fatal(parts)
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
