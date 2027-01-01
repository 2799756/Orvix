package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestChatLocalPath 验证独立聊天中的本机文件和非法路径。
func TestChatLocalPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "长图 (1).png")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := chatLocalPath(filepath.ToSlash(path)); err != nil || got != path {
		t.Fatalf("%q: %v", got, err)
	}
	for _, bad := range []string{dir, path + ".missing", "//server/share/x.png", "C:/../x.png", "x.png", path + ":stream"} {
		if _, err := chatLocalPath(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestChatDemo(t *testing.T) {
	dir := t.TempDir()
	name := "交互 演示.HTML"
	body := "<!doctype html><button onclick='this.textContent=1'>运行</button>"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	root := chatDir(dir, 3)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.htm"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	d := dashboard{app: &App{projects: []Project{{ID: "p", Dir: dir}}}, port: "8080", sessionToken: "test",
		latest: workspacePacket{Selected: 1, State: workspaceState{dirs: map[string]string{standaloneChat: dir}}, Chats: []chatSession{
			{ID: 1, Project: "p"}, {ID: 2, Project: "p"},
			{ID: 3, Project: standaloneChat, deskObserved: true}, {ID: 4, Project: "p", ParentID: 1, WorktreeDir: root},
			{ID: 5, Project: "p", Detached: true, deskObserved: true},
		}}}
	for _, tc := range []struct {
		id, path, dest string
		code           int
	}{
		{"1", name, "iframe", 200}, {"1", filepath.ToSlash(filepath.Join(dir, name)), "iframe", 200},
		{"3", "index.htm", "iframe", 200}, {"4", "index.htm", "iframe", 200},
		{"5", name, "iframe", 404}, {"1", "index.htm", "iframe", 404},
		{"2", name, "iframe", 404}, {"1", name, "script", 404}, {"1", "../demo.htm", "iframe", 404}, {"1", "missing.html", "iframe", 404},
	} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/chat-demo?session="+tc.id+"&path="+url.QueryEscape(tc.path), nil)
		req.Header.Set("X-Orvix-Token", "test")
		req.Header.Set("Sec-Fetch-Dest", tc.dest)
		out := httptest.NewRecorder()
		d.ServeHTTP(out, req)
		if out.Code != tc.code {
			t.Errorf("%s %s: %d", tc.path, tc.dest, out.Code)
			continue
		}
		if tc.code != 200 {
			continue
		}
		csp := out.Header().Get("Content-Security-Policy")
		if out.Body.String() != body || !strings.HasPrefix(out.Header().Get("Content-Type"), "text/html") || !strings.Contains(csp, "sandbox allow-scripts;") || !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "allow-same-origin") {
			t.Fatal("预览内容或脚本隔离异常", out.Header())
		}
	}
}

// TestChatPreview 验证项目图片、临时截图、会话隔离和无效文件处理。
func TestChatPreview(t *testing.T) {
	dir := t.TempDir()
	pic, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l7sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "demo.png")
	for name, data := range map[string][]byte{tmp: pic, filepath.Join(dir, "图 1.png"): pic, filepath.Join(dir, "fake.png"): []byte("text")} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := dashboard{app: &App{projects: []Project{{ID: "p", Dir: dir}}}, port: "8080", sessionToken: "test", latest: workspacePacket{Selected: 1, Chats: []chatSession{{ID: 1, Project: "p"}}}}
	for _, tc := range []struct {
		session, path string
		code          int
	}{
		{"1", "图 1.png", 200}, {"1", filepath.ToSlash(tmp), 200}, {"2", tmp, 404}, {"1", "../demo.png", 404}, {"1", "fake.png", 404}, {"1", "missing.png", 404}, {"1", ".git/test.png", 404},
	} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/chat-preview?session="+tc.session+"&path="+url.QueryEscape(tc.path), nil)
		req.Header.Set("X-Orvix-Token", "test")
		out := httptest.NewRecorder()
		d.ServeHTTP(out, req)
		if out.Code != tc.code || tc.code == 200 && (!bytes.Equal(out.Body.Bytes(), pic) || out.Header().Get("Content-Type") != "image/png") {
			t.Errorf("%s: %d", tc.path, out.Code)
		}
	}
}

func TestOpenChatDocument(t *testing.T) {
	for _, tc := range []struct {
		openErr, revealErr error
		wantCalls          string
	}{
		{nil, nil, "open"},
		{os.ErrInvalid, nil, "open reveal"},
		{os.ErrInvalid, os.ErrPermission, "open reveal"},
	} {
		const path = "D:/输出/技术 汇报.pptx"
		var calls []string
		action := func(name string, err error) func(string) error {
			return func(got string) error {
				if got != path {
					t.Fatalf("unexpected path %q", got)
				}
				calls = append(calls, name)
				return err
			}
		}
		err := openChatDocument(path, action("open", tc.openErr), action("reveal", tc.revealErr))
		if strings.Join(calls, " ") != tc.wantCalls || !errors.Is(err, tc.revealErr) || err != nil && !errors.Is(err, tc.openErr) {
			t.Errorf("calls=%v err=%v", calls, err)
		}
	}
}

func TestChatPreviewDocuments(t *testing.T) {
	dir := t.TempDir()
	d := dashboard{latest: workspacePacket{Selected: 1, State: workspaceState{dirs: map[string]string{standaloneChat: dir}}, Chats: []chatSession{{ID: 1, Project: standaloneChat}, {ID: 2, Project: standaloneChat}}}}
	root := chatDir(dir, 1)
	if err := os.MkdirAll(filepath.Join(root, "输出"), 0700); err != nil {
		t.Fatal(err)
	}
	check := func(id, name, resolve string, want bool) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/chat-preview?session="+id+"&path="+url.QueryEscape(name)+"&resolve="+resolve, nil)
		out := httptest.NewRecorder()
		var result struct{ Path string }
		if ok := d.serveChatPreview(out, req); ok != want || ok && (json.Unmarshal(out.Body.Bytes(), &result) != nil || result.Path != filepath.Join(root, name)) {
			t.Errorf("session %s path %q resolve %s: ok=%v path=%q", id, name, resolve, ok, result.Path)
		}
	}
	for _, name := range []string{"输出/技术 汇报.PPTX", "输出/技术 汇报.pdf", "数据.xlsx", "报告.docx", "材料.zip"} {
		check("1", name, "1", false)
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(filepath.Join(root, name), 13<<20); err != nil {
			t.Fatal(err)
		}
		check("1", name, "1", true)
		check("1", name, "", false)
		check("1", "../1/"+name, "1", false)
	}
	check("1", "输出", "1", false)
	d.latest.Chats[0].Detached = true
	check("1", "报告.docx", "1", false)
	d.latest.Chats[0].Detached = false
	d.latest.Selected = 2
	check("1", "报告.docx", "1", false)
	check("2", "报告.docx", "1", false)
}

func TestChatSVGPreview(t *testing.T) {
	dir := t.TempDir()
	d := dashboard{latest: workspacePacket{Selected: 1, State: workspaceState{dirs: map[string]string{standaloneChat: dir}}, Chats: []chatSession{{ID: 1, Project: standaloneChat}}}}
	root := chatDir(dir, 1)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`<?xml version="1.0"?><!--图--><svg xmlns="http://www.w3.org/2000/svg"><path/></svg>`, true},
		{`<html/>`, false},
		{`<svg xmlns="http://www.w3.org/2000/svg"><path></svg>`, false},
		{`<svg xmlns="http://www.w3.org/2000/svg"/><html/>`, false},
	} {
		if err := os.WriteFile(filepath.Join(root, "drawing.SVG"), []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		out := httptest.NewRecorder()
		ok := d.serveChatPreview(out, httptest.NewRequest("GET", "/api/chat-preview?session=1&path=drawing.SVG", nil))
		if ok != tc.ok || ok && (out.Body.String() != tc.body || out.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(out.Header().Get("Content-Security-Policy"), "default-src 'none'") || out.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Errorf("%q: %v %v", tc.body, ok, out.Header())
		}
	}
	out := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/chat-preview?session=1&path=drawing.SVG&resolve=1", nil)
	var result struct{ Path string }
	if !d.serveChatPreview(out, req) || json.Unmarshal(out.Body.Bytes(), &result) != nil || result.Path != filepath.Join(root, "drawing.SVG") {
		t.Fatalf("resolve: %s", out.Body)
	}
}

func TestChatPreviewAgyScratch(t *testing.T) {
	base := t.TempDir()
	temp := t.TempDir()
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	profile := strings.Repeat("a", 64)
	thread := "96ce0832-057c-47c3-a332-33f1772924f4"
	scratch := func(account, id string) string {
		return filepath.Join(agyProfileHome(base, account), ".gemini", "antigravity-cli", "brain", id, "scratch")
	}
	dir := scratch(profile, thread)
	d := dashboard{app: &App{file: filepath.Join(base, "config.json")}, latest: workspacePacket{Selected: 1, Chats: []chatSession{{ID: 1, Project: standaloneChat, Lead: "Antigravity", AgyProfile: profile, agySession: thread}}}}
	pic, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l7sAAAAASUVORK5CYII=")
	for _, tc := range []struct {
		folder  string
		allowed bool
	}{
		{dir, true}, {filepath.Dir(dir), false}, {scratch(strings.Repeat("b", 64), thread), false}, {scratch(profile, "06ce0832-057c-47c3-a332-33f1772924f4"), false},
	} {
		path := filepath.Join(tc.folder, "shot.png")
		if err := os.MkdirAll(tc.folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, pic, 0600); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/api/chat-preview?session=1&path="+url.QueryEscape(filepath.ToSlash(path)), nil)
		out := httptest.NewRecorder()
		if d.serveChatPreview(out, req) != tc.allowed || tc.allowed && !bytes.Equal(out.Body.Bytes(), pic) {
			t.Errorf("unexpected preview for %s", tc.folder)
		}
		req.URL.RawQuery += "&resolve=1"
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		out = httptest.NewRecorder()
		if d.serveChatPreview(out, req) || (out.Header().Get("X-Preview-Error") == "missing") != tc.allowed {
			t.Errorf("incorrect missing file disclosure for %s", tc.folder)
		}
	}
}
