package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	w "github.com/lxn/win"
)

// 只统计输入事件，不采集按键、坐标、页面内容或网址。
const shellInputScript = `
if (window === top) {
  let downs = 0, clicks = 0
  const captures = new Set()
  addEventListener('pointerdown', () => downs++, true)
  addEventListener('click', () => clicks++, true)
  addEventListener('gotpointercapture', e => captures.add(e.pointerId), true)
  addEventListener('lostpointercapture', e => captures.delete(e.pointerId), true)
  window.__orvixProbe = id => chrome.webview.postMessage(JSON.stringify({
    op: 'shellProbe', probe: {id, downs, clicks, captured: !!captures.size,
      modal: !!document.querySelector(':modal'), focused: document.hasFocus(),
      hidden: document.hidden}
  }))
}
`

type pageProbe struct {
	ID                               uint32
	Downs, Clicks                    uint64
	Captured, Modal, Focused, Hidden bool
}

type shellHealth struct {
	native   atomic.Uint32
	page     atomic.Pointer[pageProbe]
	snapshot atomic.Bool
}

func (s *uiShell) answerProbe(id uint32, nativeOnly bool) {
	s.health.native.Store(id)
	if nativeOnly || s.webview == nil || s.viewHidden {
		return
	}
	script := fmt.Sprintf("window.__orvixProbe?.(%d)", id)
	syscall.SyscallN(s.webview.vtbl[29], uintptr(unsafe.Pointer(s.webview)), uintptr(unsafe.Pointer(u(script))), 0)
}

type shellHealthReport struct {
	StackFile                   string `json:",omitempty"`
	PID                         uint32
	State                       string
	Manual, Enabled, Foreground bool
	NativeMisses, PageMisses    int
	LastPage                    *pageProbe
}

// 仅记录函数和源码位置，不输出调用参数、环境或完整路径。
func writeShellTimeoutStack() string {
	dir, err := crashLogDir()
	if err != nil {
		return ""
	}
	f, err := newCrashLog(dir, "shell-timeout", os.Getpid())
	if err != nil {
		return ""
	}
	defer f.Close()
	n, _ := runtime.GoroutineProfile(nil)
	records := make([]runtime.StackRecord, n+16)
	n, ok := runtime.GoroutineProfile(records)
	if !ok {
		records = make([]runtime.StackRecord, n+64)
		n, ok = runtime.GoroutineProfile(records)
		if !ok {
			return ""
		}
	}
	for i, rec := range records[:n] {
		fmt.Fprintf(f, "goroutine #%d\n", i+1)
		frames := runtime.CallersFrames(rec.Stack())
		for {
			frame, more := frames.Next()
			fmt.Fprintf(f, "%s %s:%d\n", frame.Function, filepath.Base(frame.File), frame.Line)
			if !more {
				break
			}
		}
	}
	return filepath.Base(f.Name())
}

type probeHistory struct {
	native, page             uint32
	nativeMisses, pageMisses int
	state                    string
}

func (p *probeHistory) sample(active bool, native, page uint32) bool {
	if !active {
		*p = probeHistory{native: native, page: page}
		return false
	}
	if native != p.native {
		p.nativeMisses = 0
	} else {
		p.nativeMisses++
	}
	if page != p.page {
		p.pageMisses = 0
	} else {
		p.pageMisses++
	}
	p.native, p.page = native, page
	previous := p.state
	switch {
	case p.nativeMisses >= 2:
		p.state = "window_timeout"
	case p.pageMisses >= 2 && p.nativeMisses == 0:
		p.state = "page_timeout"
	case p.nativeMisses == 0 && p.pageMisses == 0:
		p.state = "responsive"
	}
	return previous != p.state && p.state != "" && !(previous == "" && p.state == "responsive")
}

// 独立于窗口消息循环。可见窗口连续两次未响应才记录，最小化和系统休眠不计入超时。
func (h *shellHealth) watch(hwnd w.HWND, stop <-chan struct{}) {
	const interval = 3 * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var pid uint32
	w.GetWindowThreadProcessId(hwnd, &pid)
	var history probeHistory
	var sent uint32
	var last time.Time
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			now := time.Now()
			manual := h.snapshot.Swap(false)
			active := !w.IsIconic(hwnd) && w.IsWindowVisible(hwnd)
			page := h.page.Load()
			var pageID uint32
			if page != nil {
				pageID = page.ID
			}
			native := h.native.Load()
			changed := history.sample(active && !last.IsZero() && now.Sub(last) < 2*interval, native, pageID)
			if changed || manual {
				report := shellHealthReport{
					PID: pid, State: history.state, Manual: manual,
					Enabled: w.IsWindowEnabled(hwnd), Foreground: w.GetForegroundWindow() == hwnd,
					NativeMisses: history.nativeMisses, PageMisses: history.pageMisses, LastPage: page,
				}
				// 页面失去回执也可能早于原生异常。只在进入超时时记录一次宿主栈。
				if changed && (history.state == "window_timeout" || history.state == "page_timeout") {
					report.StackFile = writeShellTimeoutStack()
				}
				data, _ := json.Marshal(report)
				writeShellOutbound(shellOutbound{Kind: "shell-health", Result: data})
			}
			if !active {
				last = time.Time{}
				continue
			}
			last = now
			// 消息循环阻塞时最多挂起一条消息。
			probe := uintptr(sent+1) << 1
			if history.pageMisses >= 3 && history.pageMisses%10 != 0 && !manual {
				probe |= 1
			}
			if native == sent && w.PostMessage(hwnd, shellProbeMsg, probe, 0) != 0 {
				sent++
			}
		}
	}
}
