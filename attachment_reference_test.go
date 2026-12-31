package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

const referencePNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l7sAAAAASUVORK5CYII="

func TestAttachmentThreadReference(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-sessions.json")
	f, err := saveResource(resourceRoot(path), "example.txt", strings.NewReader("file result"))
	if err != nil {
		t.Fatal(err)
	}
	src := &chatSession{ID: 4, Dir: dir, Project: "other", Lead: "Codex", Status: "已完成"}
	src.append(chatMessage{User: true, Body: "earliest"})
	for range 5 {
		src.append(chatMessage{Body: strings.Repeat("中", 1500)})
	}
	src.append(chatMessage{Maintenance: true, Body: "hidden"})
	src.append(chatMessage{Label: "权限审批", Body: "hidden"})
	m := chatMessage{At: 123, User: true, Body: "check DEMO_PASSWORD=test-only", UploadedFiles: []uploadedFile{f, {Source: 7, ID: f.ID}}}
	m.setImages([]string{referencePNG})
	src.append(m)
	dst := &chatSession{ID: 5, Project: "p", Dir: dir, Lead: "Codex", Status: "已完成"}
	store := &chatStore{file: path, items: []*chatSession{src, dst}}
	draft := uploadedFile{Source: 4, Name: "会话-4", ID: "thread:4", Until: 9, LastAt: 123}
	q := agentRequest{ID: 5, Lead: "Codex", UploadedFiles: []uploadedFile{draft}}
	block, err := store.fileBlock(&q, dir)
	if err != nil || !strings.Contains(block, "message") || strings.Contains(block, "test-only") {
		t.Fatal(err, block)
	}
	dst.append(chatMessage{User: true, UploadedFiles: q.UploadedFiles})
	src.append(chatMessage{Body: "future"})
	if err = store.save(); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	loaded, err := loadChats(path)
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.db.Close()
	dst = loaded.find(5)
	if err = loaded.ensureBody(dst); err != nil {
		t.Fatal(err)
	}
	next := agentRequest{ID: 5}
	loaded.includePastFiles(dst, &next)
	for _, set := range []*attachmentSet{q.resources, next.resources} {
		if set == nil || len(set.files) != 1 {
			t.Fatal("missing reference")
		}
		server := browserMCPServer{}
		ctx, cancel := context.WithCancel(t.Context())
		scope := &secretScope{readOnly: true, ctx: ctx, resources: set}
		call := func(args string) (map[string]any, error) {
			res, err := server.callTool(context.WithValue(ctx, secretScopeKey{}, scope), "attachment_read", json.RawMessage(args))
			if err != nil {
				return nil, err
			}
			return res["content"].([]map[string]any)[0], nil
		}
		result, err := call(`{"item":1}`)
		if err != nil {
			t.Fatal(err)
		}
		body := result["text"].(string)
		for _, s := range []string{"message=9", "image=1", "file=1", "before=3"} {
			if !strings.Contains(body, s) {
				t.Fatal(s, truncateUTF8Bytes(body, 160))
			}
		}
		for _, s := range []string{"hidden", "future", "test-only", "earliest", "file=2", f.ID} {
			if strings.Contains(body, s) {
				t.Fatal(s)
			}
		}
		for args, want := range map[string]string{`{"item":1,"before":3}`: "earliest", `{"item":1,"message":9,"file":1}`: "file result"} {
			res, e := call(args)
			if e != nil || !strings.Contains(res["text"].(string), want) {
				t.Fatal(args, e, res)
			}
		}
		const imageArgs = `{"item":1,"message":9,"image":1}`
		pic, err := call(imageArgs)
		if err != nil || pic["mimeType"] != "image/png" || pic["data"] != strings.Split(referencePNG, ",")[1] {
			t.Fatal(err, pic)
		}
		for _, args := range []string{`{"item":1,"message":9,"file":2}`, `{"item":1,"message":8}`, `{"item":1,"message":10}`, `{"item":1,"message":9,"image":2}`, `{"item":2,"message":9,"image":1}`} {
			if _, err := call(args); err == nil {
				t.Fatal(args)
			}
		}
		cancel()
		if _, err := call(imageArgs); err == nil {
			t.Fatal("expired")
		}
	}
	if err = loaded.ensureBody(loaded.find(4)); err != nil {
		t.Fatal(err)
	}
	loaded.find(4).Messages[0].Body = "changed"
	stale := dst.Messages[0].UploadedFiles[0]
	if loaded.bindReference(&stale) == nil {
		t.Fatal("changed history")
	}
	loaded.items = []*chatSession{dst}
	if loaded.bindReference(&draft) == nil {
		t.Fatal("deleted source")
	}
}
