package main

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalUpdateRequest(t *testing.T) {
	d := testDashboard(t)
	starts, exits := 0, 0
	d.startUpdate = func() error {
		starts++
		if starts == 1 {
			return errors.New("没有新的本地编译版本")
		}
		return nil
	}
	d.requestExit = func() bool { exits++; return true }
	origin := "http://127.0.0.1:" + d.port
	call := func(from, token, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest("POST", origin+"/api/local-update", strings.NewReader(body))
		req.Header.Set("Origin", from)
		req.Header.Set("X-Orvix-Token", token)
		rec := httptest.NewRecorder()
		d.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	const yes = `{"confirm":true}`
	call(origin, "", yes, 401)
	call("https://example.org", d.sessionToken, yes, 403)
	call(origin, d.sessionToken, "{}", 400)
	if starts != 0 || exits != 0 {
		t.Fatal("未确认即开始更新")
	}
	if !strings.Contains(call(origin, d.sessionToken, yes, 400), "没有新的本地编译版本") || exits != 0 {
		t.Fatal("更新失败应返回原因并保留旧版")
	}
	if !strings.Contains(call(origin, d.sessionToken, yes, 200), `"started":true`) {
		t.Fatal("缺少启动回执")
	}
	call(origin, d.sessionToken, yes, 409)
	if starts != 2 || exits != 1 {
		t.Fatal("重复请求启动了多个更新程序")
	}
}

func TestDashboardQuit(t *testing.T) {
	d := testDashboard(t)
	origin := "http://127.0.0.1:" + d.port
	count := 0
	d.requestExit = func() bool { count++; return count == 2 }
	call := func(from, token, body string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", origin+"/api/quit", strings.NewReader(body))
		r.Header.Set("Origin", from)
		r.Header.Set("X-Orvix-Token", token)
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
	}
	const yes = `{"confirm":true}`
	call(origin, "", yes, 401)
	call("https://example.org", d.sessionToken, yes, 403)
	call(origin, d.sessionToken, "{}", 400)
	call(origin, d.sessionToken, yes, 503)
	call(origin, d.sessionToken, yes, 200)
	if count != 2 {
		t.Fatal(count)
	}
}

// TestLocalUpdate 验证运行路径、替换失败保留旧版及成功后清理临时文件。
func TestLocalUpdate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "build")
	run := filepath.Join(dir, "run")
	if err := os.MkdirAll(run, 0700); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(run, "Orvix.exe")
	src, err := localBuildPath(dst)
	if err != nil || src != filepath.Join(dir, "Orvix.exe") {
		t.Fatal(src, err)
	}
	if _, err := localBuildPath(src); err == nil {
		t.Fatal("不应从编译目录直接更新")
	}
	if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceLocalExe(src, dst); err == nil {
		t.Fatal("缺少新版时应拒绝替换")
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "old" {
		t.Fatal(string(b), err)
	}
	if err := os.WriteFile(src, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceLocalExe(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "new" {
		t.Fatal(string(b), err)
	}
	if files, err := os.ReadDir(run); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}
