package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestClearContext(t *testing.T) {
	root := t.TempDir()
	dirs := map[string]string{"p": root}
	tree := filepath.Join(root, "tree")
	s := &chatSession{ID: 1, SendID: 42, Project: "p", ProjectRoot: root, Dir: tree, WorktreeDir: tree,
		Lead: "Codex", Profile: "work", Model: "demo", Thread: "old", PendingSummary: "old-summary",
		Parked: []parkedThread{{Thread: "other"}}, NativeProgress: &nativeProgress{Seen: 1},
		Status: "进行中", Follows: []followEntry{{ID: 43, Prompt: "later"}},
		Messages: []chatMessage{{User: true, Body: "old", Context: true, UploadedFiles: []uploadedFile{{ID: strings.Repeat("a", 64)}}}, {User: true, Body: "unfinished", Unfinished: true}}}
	store := &chatStore{file: filepath.Join(root, "sessions"), items: []*chatSession{s}}
	cmd := chatCommand{Action: "clearContext", ID: 1, SendID: 42}
	if store.handle(cmd, dirs) == nil {
		t.Fatal("运行中不能清空")
	}
	s.Status = "已完成"
	cmd.SendID--
	if store.handle(cmd, dirs) == nil || s.Thread != "old" || !s.Messages[0].Context {
		t.Fatal("过期命令改变了会话")
	}
	cmd.SendID++
	for range 2 {
		if err := store.handle(cmd, dirs); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	store, err := loadChats(store.file)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	s = store.find(1)
	if err := store.ensureBody(s); err != nil {
		t.Fatal(err)
	}
	if len(store.items) != 1 || len(s.Messages) != 3 || s.Messages[0].Body != "old" || s.Messages[2].Role != "clear" || s.Profile != "work" || s.Model != "demo" || s.WorktreeDir != tree || !s.Follows[0].Paused {
		t.Fatal("重载后历史、配置或队列异常")
	}
	if s.Thread != "" || len(s.Parked) > 0 || s.NativeProgress != nil || s.PendingSummary != "" {
		t.Fatal("仍可恢复旧线程")
	}
	q := agentRequest{Lead: "Codex", Prompt: "new"}
	store.includePastFiles(s, &q)
	store.prepareNativePrompt(s, &q, switchInfo{}, parkedThread{})
	if q.resources != nil || q.Prompt != "new" || len(newHandoffHistory(s.Messages).Messages) != 0 {
		t.Fatal("旧附件或消息进入新上下文")
	}
	s.append(chatMessage{User: true, Body: "new", Context: true, UploadedFiles: []uploadedFile{{ID: strings.Repeat("b", 64)}}})
	store.includePastFiles(s, &q)
	if q.resources == nil || q.resources.past != 1 || len(newHandoffHistory(s.Messages).Messages) != 1 {
		t.Fatal("清空后应使用新历史和附件")
	}
}
