package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/sys/windows"
)

type terminalFrame struct {
	Project, WorktreeDir, Shell, Data string
	Slot                              uint8
	Cols, Rows                        int
	Restart                           bool
}

func (f terminalFrame) size() windows.Coord {
	return windows.Coord{X: int16(min(600, max(2, f.Cols))), Y: int16(min(300, max(2, f.Rows)))}
}

// 读取输出与关闭 ConPTY 必须在不同线程上，避免缓冲区写满时互相等待。
type pseudoTerminal struct {
	mu           sync.Mutex
	processMu    sync.Mutex
	console, job windows.Handle
	input        *os.File
	history      []byte
	offset       int64
	changed      chan struct{}
	done         chan struct{}
}

// ConPTY 需要同步管道，Go 标准库的 os.Pipe 可能使用重叠 I/O。
func consolePipe() (*os.File, *os.File, error) {
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, nil, 0); err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(r), "conpty-read"), os.NewFile(uintptr(w), "conpty-write"), nil
}

func startPTY(p Project, kind string, size windows.Coord) (*pseudoTerminal, error) {
	if windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find() != nil {
		return nil, fmt.Errorf("交互终端需要 Windows 10 1809 或更新版本")
	}
	exe, line, err := resolveShellLaunch(kind)
	if err != nil {
		return nil, err
	}
	if kind == "cmd" {
		line = "cmd.exe /d /k"
	}
	if kind == "powershell" {
		line = strings.Split(line, " -NoLogo")[0] + " -NoLogo -NoProfile"
	}
	env, _, err := childEnvironment(p)
	if err != nil {
		return nil, err
	}
	ir, iw, err := consolePipe()
	if err != nil {
		return nil, err
	}
	defer ir.Close()
	or, ow, err := consolePipe()
	if err != nil {
		iw.Close()
		return nil, err
	}
	defer ow.Close()
	t := &pseudoTerminal{input: iw, changed: make(chan struct{}), done: make(chan struct{})}
	if err = windows.CreatePseudoConsole(size, windows.Handle(ir.Fd()), windows.Handle(ow.Fd()), 0, &t.console); err != nil {
		iw.Close()
		or.Close()
		return nil, err
	}
	go t.readOutput(or)
	job, pi, err := launchWithConsole(exe, line, p.Dir, nil, env, nil, nil, nil, t.console)
	if err != nil {
		windows.ClosePseudoConsole(t.console)
		iw.Close()
		return nil, err
	}
	t.job = job
	go func() {
		windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		windows.CloseHandle(pi.Process)
		t.processMu.Lock()
		windows.CloseHandle(t.job)
		t.job = 0
		h := t.console
		t.console = 0
		t.processMu.Unlock()
		windows.ClosePseudoConsole(h)
		iw.Close()
	}()
	return t, nil
}

func (t *pseudoTerminal) readOutput(r *os.File) {
	defer r.Close()
	defer close(t.done)
	b := make([]byte, 32768)
	for {
		n, err := r.Read(b)
		if n > 0 {
			t.mu.Lock()
			t.history = append(t.history, b[:n]...)
			if len(t.history) > 2<<20 {
				skip := len(t.history) - (1 << 20)
				t.offset += int64(skip)
				t.history = append([]byte(nil), t.history[skip:]...)
			}
			close(t.changed)
			t.changed = make(chan struct{})
			t.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}
func (t *pseudoTerminal) clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.offset += int64(len(t.history))
	t.history = nil
}
func (t *pseudoTerminal) running() bool {
	t.processMu.Lock()
	defer t.processMu.Unlock()
	return t.job != 0
}
func (t *pseudoTerminal) stop() error {
	t.processMu.Lock()
	defer t.processMu.Unlock()
	if t.job == 0 {
		return nil
	}
	return windows.TerminateJobObject(t.job, 1)
}
func (t *pseudoTerminal) resize(size windows.Coord) error {
	t.processMu.Lock()
	defer t.processMu.Unlock()
	if t.console == 0 {
		return os.ErrClosed
	}
	return windows.ResizePseudoConsole(t.console, size)
}

func (d *dashboard) attachTerminal(f terminalFrame) (*projectShell, error) {
	if f.Shell == "" {
		f.Shell = "cmd"
	}
	if f.Project == "" || strings.ContainsRune(f.Project+f.WorktreeDir, 0) || int(f.Slot) > len(d.extraShells) {
		return nil, fmt.Errorf("无效终端")
	}
	d.shellMu.Lock()
	defer d.shellMu.Unlock()
	d.app.mu.Lock()
	var p Project
	for _, item := range d.app.projects {
		if item.ID == f.Project {
			p = item
			break
		}
	}
	d.app.mu.Unlock()
	if p.ID == "" || !validDir(p.Dir) {
		return nil, fmt.Errorf("项目目录不可用")
	}
	root := p.Dir
	if f.WorktreeDir != "" {
		tree, err := registeredWorktree(root, f.WorktreeDir)
		if err != nil {
			return nil, err
		}
		p.Dir = tree
	}
	group := d.shells
	if f.Slot != 0 {
		i := f.Slot - 1
		if d.extraShells[i] == nil {
			d.extraShells[i] = terminalSet{}
		}
		group = d.extraShells[i]
	}
	key := terminalKey(p.ID, f.WorktreeDir)
	old := group[key]
	if old != nil {
		if old.root != root || old.dir != p.Dir {
			return nil, fmt.Errorf("项目路径已更改，请重新打开终端")
		}
		if old.running(p.ID) || (!f.Restart && old.pty != nil) {
			if old.pty == nil {
				return nil, fmt.Errorf("当前标签使用单行模式")
			}
			return old, nil
		}
	}
	t, err := startPTY(p, f.Shell, f.size())
	if err != nil {
		return nil, err
	}
	if old != nil {
		old.release()
	}
	s := &projectShell{pty: t, root: root, dir: p.Dir, shellKind: f.Shell, worktreeDir: f.WorktreeDir}
	group[key] = s
	return s, nil
}

func (d *dashboard) serveTerminal(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(256 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	hello, stop := context.WithTimeout(ctx, 10*time.Second)
	var f terminalFrame
	err = wsjson.Read(hello, c, &f)
	stop()
	if err != nil {
		return
	}
	s, err := d.attachTerminal(f)
	if err != nil {
		_ = wsjson.Write(ctx, c, object{"error": err.Error()})
		return
	}
	t := s.pty
	if err = wsjson.Write(ctx, c, object{"shell": s.shellKind, "running": t.running()}); err != nil {
		return
	}
	go func() {
		defer cancel()
		for {
			var in terminalFrame
			if wsjson.Read(ctx, c, &in) != nil {
				return
			}
			if in.Data != "" {
				if _, err := t.input.WriteString(in.Data); err != nil {
					return
				}
			} else if in.Cols > 0 && in.Rows > 0 {
				if t.running() && t.resize(in.size()) != nil {
					return
				}
			}
		}
	}()
	var pos int64
	for {
		t.mu.Lock()
		pos = max(pos, t.offset)
		start := int(pos - t.offset)
		data := append([]byte(nil), t.history[start:min(len(t.history), start+32768)]...)
		pos += int64(len(data))
		changed := t.changed
		t.mu.Unlock()
		if len(data) > 0 {
			send, finish := context.WithTimeout(ctx, 10*time.Second)
			err = c.Write(send, websocket.MessageBinary, data)
			finish()
			if err != nil {
				return
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-t.done:
			select {
			case <-changed:
				continue
			default:
			}
			_ = wsjson.Write(ctx, c, object{"ended": true})
			return
		}
	}
}
