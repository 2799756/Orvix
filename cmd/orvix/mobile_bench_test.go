package main

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
)

func benchmarkMobileEngine() *workspaceEngine {
	s := &sessionRecord{ID: "1", ProjectDir: "/repo", Status: "进行中"}
	for i := range remoteHistoryLimit {
		s.Messages = append(s.Messages, storedMessage{Role: "assistant", Text: fmt.Sprint(i, strings.Repeat("已检查 /repo/src/example.go，继续运行测试。\n", 16))})
	}
	run := &activeRun{}
	return &workspaceEngine{project: verifiedProject{Dir: s.ProjectDir}, store: &stateStore{sessions: map[string]*sessionRecord{s.ID: s}}, runs: map[string]*activeRun{s.ID: run}}
}

func BenchmarkMobileSessionViews(b *testing.B) {
	e := benchmarkMobileEngine()
	for i := 0; b.Loop(); i++ {
		e.runs["1"].partial = fmt.Sprintf("processing step %d", i)
		e.SessionViews("1")
	}
}

func BenchmarkMobileSnapshot(b *testing.B) {
	e := benchmarkMobileEngine()
	for i := 2; i <= 50; i++ {
		id := fmt.Sprint(i)
		e.store.sessions[id] = &sessionRecord{ID: id, ProjectDir: e.project.Dir, Status: "已完成", Title: "检查构建配置 " + id, Summary: "所有测试已通过"}
	}
	for _, mode := range []string{"Cold", "Streaming"} {
		b.Run(mode, func(b *testing.B) {
			engine := e
			for i := 0; b.Loop(); i++ {
				if mode == "Cold" {
					engine = &workspaceEngine{project: e.project, store: e.store, runs: e.runs}
				}
				engine.runs["1"].partial = fmt.Sprintf("正在检查 /repo/src/example.go 第 %d 步", i)
				sseEventBytes("snapshot", engine.SessionViews("1"))
			}
		})
	}
}

func BenchmarkMobileCompareFiles(b *testing.B) {
	before := map[string]string{}
	for i := range 10000 {
		before[fmt.Sprintf("src/file%05d.go", i)] = "package main"
	}
	after := maps.Clone(before)
	after["src/file00004.go"] = "package foo"
	delete(after, "src/file00321.go")
	after["src/extra.go"] = "package main"
	for b.Loop() {
		compareFiles(before, after)
	}
}

func TestMobileMessageRefresh(t *testing.T) {
	e := workspaceEngine{project: verifiedProject{Dir: "/repo"}}
	msgs := make([]storedMessage, remoteHistoryLimit+1)
	for i := range msgs {
		msgs[i] = storedMessage{Text: fmt.Sprintf("item %d /repo/src/test.go token=private", i)}
	}
	for _, partial := range []string{"first", "second"} {
		page, before := e.buildRemoteMessages(msgs, partial)
		if before != 1 || len(page) != remoteHistoryLimit+1 || page[len(page)-1].Text != partial || strings.Contains(page[0].Text, "private") || strings.Contains(page[0].Text, "/repo/") || !strings.HasPrefix(page[0].Text, "item 1 ") {
			t.Fatal("unexpected live page")
		}
	}
	msgs[0].Text = "earlier message"
	prev, before := e.buildRemoteMessages(msgs[:1], "")
	if len(prev) != 1 || before != 0 || prev[0].Text != "earlier message" {
		t.Fatal(prev, before)
	}
	e.buildRemoteMessages(nil, "PRIVATE KEY"+strings.Repeat("a", 3*remoteMessagesMaxBytes))
	if len(e.messageText) != 0 {
		t.Fatal("oversized text retained")
	}
}

func TestMobileChangesOrder(t *testing.T) {
	before := map[string]string{"old": "", "modified": "old", "same": "x"}
	after := map[string]string{"added": "", "modified": "new", "same": "x", "sk-0123456789abc": "x"}
	got := compareFiles(before, after)
	if len(got) != 3 || got[0].Path != "added" || got[1].Path != "modified" || got[2].Path != "old" || got[1].Patch != "- old\n+ new" {
		t.Fatal(got)
	}
}

func TestMobileCommandRollback(t *testing.T) {
	env := newRemoteTestEnv(t, true, nil)
	c, x, _ := env.pairAndApprove(t, true)
	env.store.opsPath = env.dataDir
	check := func(body string) {
		t.Helper()
		if r := env.call("POST", "/remote/v1/commands", body, c, x); r.Code != 500 || len(env.store.ops) != 0 || env.runner.CallCount() != 0 {
			t.Fatal(r.Code, r.Body.String())
		}
		disk, err := newStateStore(env.dataDir)
		if err != nil || !reflect.DeepEqual(disk.sessions, env.store.sessions) || len(disk.ops) != 0 {
			t.Fatal("persisted state differs after rollback", err)
		}
	}
	check(`{"action":"new","requestId":"fail-new","text":"first"}`)
	if len(env.store.sessions) != 0 {
		t.Fatal("new session retained")
	}
	rec := &sessionRecord{ID: "1", ProjectID: env.project.ID, ProjectDir: env.project.Dir, Version: 2, Status: "已完成", Messages: []storedMessage{{Text: "previous"}}}
	env.store.sessions[rec.ID] = rec
	check(`{"action":"send","requestId":"fail-send","id":"1","version":"2","text":"second"}`)
	if rec.Version != 2 || len(rec.Messages) != 1 || rec.Messages[0].Text != "previous" || rec.Status != "已完成" {
		t.Fatal("send changed session")
	}
}

func TestMobileCommandValidation(t *testing.T) {
	for _, req := range []commandRequest{
		{Action: "new", ID: "1", Text: "unexpected id"},
		{Action: "new", Text: "  "},
		{Action: "send", ID: "1", Text: "missing version"},
		{Action: "send", ID: "1", Version: "2", Text: "bad\x00text"},
		{Action: "stop", ID: "1", Version: "2", Text: "not empty"},
	} {
		req.RequestID = "validate"
		if validateCommandRequest(&req) == "" {
			t.Errorf("accepted invalid command %+v", req)
		}
	}
}
