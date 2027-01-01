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
		` --cmd "autocmd VimResized * call writefile([string([&columns, &lines])], 'resized.txt')"` +
		` sample.txt && echo done>done.txt`
	send := func(keys string) {
		t.Helper()
		if _, err := term.input.WriteString(keys); err != nil {
			t.Fatal(err)
		}
	}
	waitFile := func(name, want string) {
		t.Helper()
		path := filepath.Join(dir, name)
		deadline := time.Now().Add(10 * time.Second)
		for {
			data, err := os.ReadFile(path)
			got := strings.TrimSpace(string(data))
			if err == nil && got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("Vim 等待 %s 超时，期望 %q，实际 %q，读取错误 %v", name, want, got, err)
			}
			select {
			case <-term.done:
				t.Fatalf("等待 %s 时终端提前退出", name)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	send(command + "\r")
	waitFile("ready.txt", "ready")
	// VimEnter 可能早于输入循环就绪。先通过交互命令确认初始尺寸。
	send(":call writefile([string([&columns, &lines])], 'initial.txt')\r")
	waitFile("initial.txt", "[90, 25]")
	// Git for Windows 的 Vim 写出初始尺寸时可能还在重绘命令行。
	// 避免此时调整窗口丢失通知，等输出连续静默后再发起 resize。
	deadline := time.After(10 * time.Second)
waitIdle:
	for {
		term.mu.Lock()
		changed := term.changed
		term.mu.Unlock()
		select {
		case <-term.done:
			t.Fatal("调整窗口前终端提前退出")
		case <-deadline:
			t.Fatal("调整窗口前等待 Vim 输出稳定超时")
		case <-changed:
		case <-time.After(50 * time.Millisecond):
			break waitIdle
		}
	}
	if err = term.resize(windows.Coord{X: 100, Y: 30}); err != nil {
		t.Fatal(err)
	}
	send("\x0c") // Ctrl-L 唤醒 Vim 重绘，仍由 VimResized 确认实际尺寸。
	waitFile("resized.txt", "[100, 30]")
	send("iOrvix-Vim\x1b:wq\r")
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
