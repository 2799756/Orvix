package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRemoteOperations(t *testing.T) {
	s, e := testRemoteEndpoint(t)
	store, p, _ := remoteCommandFixture(t)
	e.d.latest = *p
	e.dir = p.State.dirs["p"]
	db, err := openHistory(filepath.Join(t.TempDir(), "test.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e.d.history = db
	win := &workbenchWindow{commands: make(chan chatCommand, 4), done: make(chan struct{})}
	e.d.window = win
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	go func() {
		for {
			select {
			case <-win.done:
				return
			case cmd := <-win.commands:
				if calls.Add(1) == 1 {
					close(started)
					<-release
				}
				id, err := cmd.remoteCommand.execute(store, p, true)
				cmd.remoteCommand.reply <- remoteCommandResult{id, err}
			}
		}
	}()
	defer close(win.done)
	pair := func() *http.Cookie {
		invitation := remoteManageTest(t, s, e, "invite", "")["invite"].(string)
		r := remoteCallTest(e, "POST", "pair", `{"invite":"`+invitation+`"}`, nil, "")
		return r.Result().Cookies()[0]
	}
	cookie := pair()
	const key = "m2-request-0123456789"
	const pic = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l7sAAAAASUVORK5CYII="
	const body = `{"requestId":"` + key + `","action":"new","text":"check project","images":["` + pic + `"]}`
	post := func(raw string) int { return remoteCallTest(e, "POST", "commands", raw, cookie, e.csrf).Code }
	if post(body) != 403 || remoteCallTest(e, "POST", "commands", body, cookie, "wrong").Code != 403 {
		t.Fatal("只读设备或跨站请求被放行")
	}
	if post(strings.Replace(body, "new", "start", 1)) != 403 || remoteCallTest(e, "GET", "changes?id=1", "", cookie, "").Code != 403 {
		t.Fatal("未授权的服务或变更")
	}
	e.grants.Execute = true
	if post(strings.Replace(body, `"text"`, `"allowWrite":true,"text"`, 1)) != 400 {
		t.Fatal("客户端伪造文件写入权限")
	}
	for _, bad := range []string{"https://example.com/a.jpg", "file:///a.png", "data:image/png;base64,AA=="} {
		if post(strings.Replace(body, pic, bad, 1)) != 400 {
			t.Fatal("接受了无效图片")
		}
	}
	if post(strings.Replace(body, pic, strings.Repeat(pic+`","`, 6)+pic, 1)) != 400 {
		t.Fatal("未限制图片数量")
	}
	result := make(chan int, 1)
	go func() { result <- post(body) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("未交付")
	}
	if post(body) != 202 {
		t.Error("重复提交应等待首个请求")
	}
	close(release)
	if <-result != 200 || post(body) != 200 || calls.Load() != 1 || len(store.queue) != 1 || p.Selected != 88 {
		t.Fatal("重复执行或改变桌面选择")
	}
	if post(strings.Replace(body, "check project", "changed", 1)) != 409 {
		t.Fatal("冲突请求未拒绝")
	}
	if len(store.queue[0].images()) != 1 || store.queue[0].images()[0] != pic {
		t.Fatal("手机图片未交付模型")
	}
	get := func() int {
		r := remoteCallTest(e, "GET", "operations/"+key, "", cookie, "")
		if r.Code == 200 {
			var data struct{ ID string }
			if json.Unmarshal(r.Body.Bytes(), &data) != nil || data.ID == "" || strings.Contains(r.Body.String(), "check project") {
				t.Fatal("回执无效")
			}
		}
		return r.Code
	}
	if get() != 200 {
		t.Fatal("回执未保存")
	}
	remoteManageTest(t, s, e, "revoke", "")
	cookie = pair()
	if get() != 404 || post(body) == 200 || calls.Load() != 1 {
		t.Fatal("其他设备访问或重放了操作")
	}
}

func TestRemoteMobileAssets(t *testing.T) {
	_, e := testRemoteEndpoint(t)
	for _, path := range []string{"/", "/mobile.js", "/mobile.css", "/mobile-icon.png", "/mobile-sw.js", "/manifest.webmanifest"} {
		req := httptest.NewRequest("GET", e.origin+path, nil)
		w := httptest.NewRecorder()
		e.ServeHTTP(w, req)
		if w.Code != 200 || w.Body.Len() == 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("资源 %s 不可用", path)
		}
		if path == "/" && !strings.Contains(w.Header().Get("Content-Security-Policy"), "img-src 'self' data: blob:") {
			t.Fatal("本地图片预览被安全策略阻止")
		}
		if path == "/manifest.webmanifest" && !json.Valid(w.Body.Bytes()) {
			t.Fatal("安装清单不是标准 JSON")
		}
	}
}

func TestRemoteFileDownload(t *testing.T) {
	server, e := testRemoteEndpoint(t)
	e.dir = t.TempDir()
	e.d.latest.State.dirs["p"] = e.dir
	const content = "vless://sample@example.org:443?token=demo&path=/abc\r\n"
	if err := os.WriteFile(filepath.Join(e.dir, "nodes.txt"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	invitation := remoteManageTest(t, server, e, "invite", "")["invite"].(string)
	cookie := remoteCallTest(e, "POST", "pair", `{"invite":"`+invitation+`"}`, nil, "").Result().Cookies()[0]
	request := func(project, csrf string) *httptest.ResponseRecorder {
		return remoteCallTest(e, "POST", "text-file?project="+project, `{"path":"nodes.txt"}`, cookie, csrf)
	}
	download := func(name string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(object{"path": name})
		return remoteCallTest(e, "POST", "file?project=p", string(raw), cookie, e.csrf)
	}
	if request("p", e.csrf).Code != 403 || download("nodes.txt").Code != 403 {
		t.Fatal("未授权下载")
	}
	e.grants.FullAccess = true
	if request("p", "wrong").Code != 403 || request("q", e.csrf).Code != 403 {
		t.Fatal("未验证请求归属")
	}
	large := filepath.Join(e.dir, "large.zip")
	if err := os.WriteFile(large, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, 32<<20+1); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"large.zip", "../nodes.txt", ".git/config", "missing.png", ".env", filepath.Join(t.TempDir(), "nodes.txt")} {
		if download(path).Code != 409 {
			t.Fatalf("未拦截 %s", path)
		}
	}
	for _, name := range []string{"说明.md", "config.yaml", "main.go", "报告.pdf", "图.png", "table.xlsx", "archive.zip", "sound.mp3", "demo.mp4", "raw.bin"} {
		payload := []byte{0, 255, 13, 10, 1, 2}
		if err := os.WriteFile(filepath.Join(e.dir, name), payload, 0600); err != nil {
			t.Fatal(err)
		}
		r := download(name)
		if r.Code != 200 || r.Body.String() != string(payload) || r.Header().Get("Content-Type") != "application/octet-stream" {
			t.Fatalf("%s 下载结果错误 %d", name, r.Code)
		}
	}
	resp := request("p", e.csrf)
	var result struct{ Text string }
	if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &result) != nil || result.Text != content {
		t.Fatal("下载原文失败", resp.Code)
	}
}
