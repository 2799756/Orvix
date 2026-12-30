package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeChildren(t *testing.T) {
	const frames = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Agent","id":"a","input":{"description":"检查粘贴","model":"sonnet","prompt":"hidden"}},{"type":"tool_use","name":"Task","id":"b","input":{"subagent_type":"Explore"}},{"type":"tool_use","name":"Bash","id":"c"}]}}
{"type":"assistant","parent_tool_use_id":"a","message":{"model":"actual","content":[{"type":"thinking","text":"hidden"},{"type":"tool_use","name":"Read","input":{"path":"hidden"}},{"type":"text","text":"token=private"}]}}
{"type":"assistant","parent_tool_use_id":"unknown","message":{"content":[{"type":"text","text":"hidden"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a"}]},"tool_use_result":{"status":"async_launched"}}
{"type":"system","subtype":"task_started","tool_use_id":"a","task_id":"worker"}
{"type":"system","subtype":"task_progress","task_id":"worker","description":"检查测试"}
{"type":"system","subtype":"task_notification","task_id":"worker","status":"completed"}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","is_error":true},{"type":"tool_result","tool_use_id":"c"}]}}
{"type":"result","result":"ok","session_id":"s"}
`
	dir := t.TempDir()
	s := &chatSession{ID: 1, Lead: "Claude Code", Project: "p", Dir: dir, Status: "进行中"}
	store := chatStore{file: filepath.Join(dir, "agent-sessions.json"), items: []*chatSession{s}}
	var first []agyChild
	body, err := claudeTaskStream(strings.NewReader(frames), agentRequest{ID: 1, Lead: s.Lead}, &callStat{}, func(e agentEvent) {
		store.update(e)
		if len(s.ClaudeChildren) == 2 && first == nil {
			first = s.ClaudeChildren
			s.LastActivityAt = 42
		}
	})
	rows := s.ClaudeChildren
	if err != nil || body != "ok" || len(rows) != 2 || s.LastActivityAt != 42 {
		t.Fatal(err, body, rows)
	}
	if first[0].Status != "进行中" || len(first[0].Steps) != 1 || rows[0].Status != "已完成" || rows[1].Status != "失败" || rows[0].Model != "actual" {
		t.Fatal(first, rows)
	}
	steps := rows[0].Steps
	if len(steps) != 6 || steps[4].Detail != "检查测试" || steps[1].Detail != "Read" || steps[2].Detail != "token=[已脱敏]" || steps[3].Title != "进行中" {
		t.Fatal(steps)
	}
	s.updateClaudeChild(claudeChildEvent{id: "open", role: "pending", status: "进行中"})
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	recovered, err := loadChats(store.file)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.db.Close()
	got := recovered.find(1).ClaudeChildren
	if len(got) != 3 || got[0].Status != "已完成" || got[2].Status != "已中断" {
		t.Fatal(got)
	}
}
