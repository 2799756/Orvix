package main

import (
	"context"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/sys/windows"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTerminalWebSocket(t *testing.T) {
	d := testDashboard(t)
	dir := t.TempDir()
	d.app.projects = []Project{{ID: "p", Dir: dir}}
	server := httptest.NewUnstartedServer(d)
	_, d.port, _ = net.SplitHostPort(server.Listener.Addr().String())
	server.Start()
	defer server.Close()

	defer func() { d.extraShells[1].closeAll() }()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dial := func(origin string) (*websocket.Conn, error) {
		h := http.Header{}
		h.Set("Origin", origin)
		h.Set("X-Orvix-Token", d.sessionToken)
		c, _, err := websocket.Dial(ctx, "ws"+server.URL[4:]+"/api/terminal", &websocket.DialOptions{HTTPHeader: h})
		return c, err
	}
	if _, err := dial("http://example.invalid"); err == nil {
		t.Fatal("foreign origin")
	}
	if _, err := d.attachTerminal(terminalFrame{Project: "p", Slot: 5}); err == nil {
		t.Fatal("invalid slot")
	}
	if _, err := d.attachTerminal(terminalFrame{Project: "p", WorktreeDir: t.TempDir()}); err == nil {
		t.Fatal("unregistered tree")
	}
	for i := 0; i < 2; i++ {
		c, err := dial(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		if err = wsjson.Write(ctx, c, terminalFrame{Project: "p", Shell: "cmd", Slot: 2, Cols: 90, Rows: 25}); err != nil {
			t.Fatal(err)
		}
		var hello terminalFrame
		if err = wsjson.Read(ctx, c, &hello); err != nil || hello.Shell != "cmd" {
			t.Fatal("hello", err)
		}
		if i == 0 {
			if err = wsjson.Write(ctx, c, terminalFrame{Data: "echo OK > check.txt\recho WS-^OK\r"}); err != nil {
				t.Fatal(err)
			}
		}
		var out string
		for !strings.Contains(out, "WS-OK") {
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			out += string(data)
		}
		c.CloseNow()
	}
	if _, err := os.Stat(filepath.Join(dir, "check.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestTerminalGitBash(t *testing.T) {
	if _, _, err := resolveShellLaunch("gitbash"); err != nil {
		t.Skip("Git Bash unavailable")
	}
	dir := t.TempDir()
	term, err := startPTY(Project{ID: "p", Dir: dir}, "gitbash", windows.Coord{X: 100, Y: 25})
	if err != nil {
		t.Fatal(err)
	}
	defer term.stop()
	if _, err = term.input.WriteString("printf '中文' > utf8.txt\r"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if data, _ := os.ReadFile(filepath.Join(dir, "utf8.txt")); string(data) == "中文" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("Git Bash did not write UTF-8 in project directory")
}

func TestTerminalVim(t *testing.T) {
	vim := lookupProgram("vim.exe")
	if vim == "" {
		vim = filepath.Join(filepath.Dir(lookupProgram("git.exe")), "..", "usr", "bin", "vim.exe")
		if _, err := os.Stat(vim); err != nil {
			t.Skip("Vim not installed")
		}
	}
	dir := t.TempDir()
	term, err := startPTY(Project{ID: "p", Dir: dir}, "cmd", windows.Coord{X: 90, Y: 25})
	if err != nil {
		t.Fatal(err)
	}
	defer term.stop()
	// 由 Vim 和 cmd 分别确认初始化及退出，避免按固定延时向错误的程序发送输入。
	command := `"` + vim + `" -Nu NONE -i NONE -n` +
		` --cmd "autocmd VimEnter * call writefile(['ready'], 'ready.txt')"` +
		` --cmd "autocmd VimResized * call writefile([string(&columns)], 'resized.txt')"` +
		` sample.txt && echo done>done.txt`
	if _, err = term.input.WriteString(command + "\r"); err != nil {
		t.Fatal(err)
	}
	waitFile := func(name, want string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil && strings.TrimSpace(string(data)) == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("Vim 等待 %s 超时", name)
	}
	waitFile("ready.txt", "ready")
	if err = term.resize(windows.Coord{X: 100, Y: 30}); err != nil {
		t.Fatal(err)
	}
	waitFile("resized.txt", "100")
	if _, err := term.input.WriteString("iOrvix-Vim\x1b:wq\r"); err != nil {
		t.Fatal(err)
	}
	waitFile("done.txt", "done")
	if data, err := os.ReadFile(filepath.Join(dir, "sample.txt")); err != nil || strings.TrimSpace(string(data)) != "Orvix-Vim" {
		t.Fatal("Vim 退出后文件内容不符")
	}
}

func TestInteractiveTerminal(t *testing.T) {
	dir := t.TempDir()
	term, err := startPTY(Project{ID: "p", Dir: dir}, "powershell", windows.Coord{X: 90, Y: 25})
	if err != nil {
		t.Fatal(err)
	}
	defer term.stop()
	send := func(data string) {
		if _, err := term.input.WriteString(data); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(token string) {
		t.Helper()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			term.mu.Lock()
			text := string(term.history)
			changed := term.changed
			term.mu.Unlock()
			if strings.Contains(text, token) {
				return
			}
			select {
			case <-timer.C:
				t.Fatalf("missing %q, bytes %d", token, len(text))
			case <-changed:
			case <-term.done:
				t.Fatal("unexpected exit")
			}
		}
	}
	wait("PS ")
	if err := term.resize(windows.Coord{X: 108, Y: 30}); err != nil {
		t.Fatal(err)
	}
	send("Write-Output ('width='+[Console]::WindowWidth)\r")
	wait("width=108")
	send("Start-Sleep 60\r")
	time.Sleep(400 * time.Millisecond)
	send("\x03")
	time.Sleep(500 * time.Millisecond)
	send("Write-Output ('中文'+123)\r")
	wait("中文123")
	if err := os.WriteFile(filepath.Join(dir, "completion-example.txt"), []byte("tab-success"), 0600); err != nil {
		t.Fatal(err)
	}
	send("Get-Content .\\completion-ex\t\r")
	wait("tab-success")
	if err := term.stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-term.done:
	case <-time.After(5 * time.Second):
		t.Fatal("output pipe leaked")
	}
}
