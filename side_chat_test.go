package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSideChatModel(t *testing.T) {
	p := &workspacePacket{Configs: agentProfiles{{Name: "one"}, {Name: "two"}}, Catalogs: map[string]instanceCatalog{
		"one": {Models: []codexModel{{Model: "gpt-5"}}},
		"two": {Models: []codexModel{{Model: "other"}}},
	}}
	q := agentRequest{Lead: "Codex", Profile: "one", Model: "main", Effort: "high"}
	c := sideRequest{}
	if c.selectModel(p, &q) != nil || q.Model != "main" || q.Effort != "high" {
		t.Fatal("默认应跟随主会话")
	}
	c.Model = "other"
	if c.selectModel(p, &q) == nil || q.Model != "main" {
		t.Fatal("不应跨账号选择")
	}
	c.Model = "gpt-5"
	if err := c.selectModel(p, &q); err != nil || q.Model != c.Model || q.Effort != "" {
		t.Fatalf("侧聊切换模型失败 %v", err)
	}
}

func TestSideChatIsolation(t *testing.T) {
	dir := t.TempDir()
	s := &chatSession{ID: 3, Project: "p", Dir: dir, Lead: "API", Status: "已完成"}
	main := &agentJob{project: "p", dir: dir, cancel: func() { t.Fatal("主任务被取消") }}
	store := &chatStore{items: []*chatSession{s}, jobs: agentSessions{3: main}}
	p := &workspacePacket{State: workspaceState{dirs: map[string]string{"p": dir}}}
	c := &sideRequest{ID: 3, Project: "p", Question: "继续提问", ctx: t.Context()}
	if err := c.start(store, p, "", nil); err == nil || len(store.jobs) != 1 || store.jobs[3] != main {
		t.Fatal("旧会话不应启动侧聊或改变主任务")
	}
}

func TestSideChatContextBound(t *testing.T) {
	long := strings.Repeat("长文本", 30000)
	s := &chatSession{Partial: long, Messages: []chatMessage{{Context: true, Body: long}, {Context: true, User: true, Body: "最新问题"}}}
	c := sideRequest{Question: "我的问题", History: []sideTurn{{long, long}}}
	got := c.prompt(s)
	if !utf8.ValidString(got) || len(got) > 128<<10 || !strings.Contains(got, "最新问题") || !strings.HasSuffix(got, "我的问题") {
		t.Fatal("上下文截断错误")
	}
}
