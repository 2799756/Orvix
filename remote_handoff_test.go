package main

import (
	"net/http/httptest"
	"orvix/internal/handoff"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteHandoffDesktop(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "history.json")
	store, err := loadChats(file)
	if err != nil {
		t.Fatal(err)
	}
	p := workspacePacket{State: workspaceState{dirs: map[string]string{"p": dir}, Projects: []workspaceProject{{ID: "p", Name: "blog"}}}}
	c := &desktopHandoff{ctx: t.Context(), action: "import", project: "p", dir: dir, snapshot: &handoff.Snapshot{Key: strings.Repeat("a", 32), Name: "blog", Title: "迁移", Messages: []handoff.Message{{User: true, Text: "上一轮", At: 100}, {Text: "已处理", At: 101}}}}
	if err = c.execute(store, &p, true); err != nil {
		t.Fatal(err)
	}
	if p.Selected == 0 || p.Selected != c.id {
		t.Fatal("selection")
	}
	store.db.Close()
	store, err = loadChats(file)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	s := store.find(c.id)
	if s == nil || s.Thread != "" || !s.belongsTo(p.State.dirs) {
		t.Fatal("lost session")
	}
	c.action = "export"
	c.snapshot.Messages = nil
	if err = c.execute(store, &p, true); err != nil {
		t.Fatal(err)
	}
	if len(c.snapshot.Messages) != 2 || c.snapshot.Messages[1].Text != "已处理" || !s.Messages[1].Context {
		t.Fatal("lost history")
	}
	s.append(chatMessage{Role: "clear", Label: "上下文已清空"})
	s.append(chatMessage{User: true, Context: true, Body: "新问题", At: 103})
	c.snapshot.Messages = nil
	if err = c.execute(store, &p, true); err != nil || len(c.snapshot.Messages) != 1 || c.snapshot.Messages[0].Text != "新问题" {
		t.Fatalf("迁移跨越清空分隔线: %v", err)
	}
	s.Status = "进行中"
	if c.execute(store, &p, true) == nil {
		t.Fatal("running transfer")
	}
	s.Status = "已完成"
	c.action = "archive"
	s.SendID++
	if c.execute(store, &p, true) == nil || s.Status == "已归档" {
		t.Fatal("archived changed session")
	}
	s.SendID--
	if err = c.execute(store, &p, true); err != nil || s.Status != "已归档" {
		t.Fatal(err)
	}
}
func TestRemoteHandoffCatalog(t *testing.T) {
	d := &dashboard{latest: workspacePacket{State: workspaceState{dirs: map[string]string{"p": "dir"}, Projects: []workspaceProject{{ID: "p", Name: "blog"}}}, Chats: []chatSession{{ID: 1, Project: "p", Title: "hello", Status: "已完成", Messages: []chatMessage{{Body: "private body"}}}, {ID: 2, Project: "other", Title: "hidden"}}}}
	a := desktopAccount{endpoint: &remoteEndpoint{d: d, projects: []remoteScope{{"p", "blog", "dir"}}}}
	w := httptest.NewRecorder()
	a.catalog(w)
	b := w.Body.String()
	if w.Code != 200 || !strings.Contains(b, "hello") || strings.Contains(b, "private body") || strings.Contains(b, "hidden") {
		t.Fatal(b)
	}
}
