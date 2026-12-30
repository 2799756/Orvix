package main

import (
	"encoding/json"
	"testing"
)

func TestContextParts(t *testing.T) {
	v := newContextParts("指令", "附件abcd", 2)
	v.addMCP("orvix_browser", "attachment_read", json.RawMessage(`{"content":[{"type":"text","text":"文件"},{"type":"image","data":"ignored"}]}`))
	v.addMCP("other", "attachment_read", json.RawMessage(`{"content":[{"type":"text","text":"12345678"}]}`))
	if *v != (contextParts{System: 2, Chat: 1, Tools: 2, Attachments: 4}) {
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
	restored.recordContext(&stat)
	if stat.ContextParts.Chat != 3 || stat.ContextParts.System != 2 || stat.ContextParts.Attachments != 4 || p.Parts.Chat != 1 {
		t.Fatal(stat.ContextParts)
	}
	stat.ContextParts = &contextParts{Chat: 2, reset: true}
	restored.recordContext(&stat)
	if stat.ContextParts.Chat != 2 || stat.ContextParts.Tools != 0 {
		t.Fatal(stat.ContextParts)
	}
	stat.ContextUsed = 5
	stat.ContextParts = &contextParts{Chat: 100, Tools: 100}
	restored.recordContext(&stat)
	if stat.ContextParts.Chat != 2 || stat.ContextParts.Tools != 2 {
		t.Fatal(stat.ContextParts)
	}
}
