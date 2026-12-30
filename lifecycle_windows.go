package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const watchMainFlag = "--watch-main"

// 单实例检查通过后初始化一次。后台任务可写到进程结束，监控进程继承同一文件句柄。
var lifecycleFile *os.File

func lifecycle(format string, args ...any) {
	if lifecycleFile != nil {
		fmt.Fprintf(lifecycleFile, "%s %s\n", time.Now().Format(time.RFC3339Nano), fmt.Sprintf(format, args...))
	}
}

func startLifecycle() {
	dir, err := crashLogDir()
	if err != nil {
		return
	}
	// 独立保留最近 20 次运行，避免正常重启挤掉崩溃堆栈。
	pruneLogs(dir, "lifecycle-", crashLogLimit-1)
	f, err := os.CreateTemp(dir, fmt.Sprintf("lifecycle-%s-%d-*.log", time.Now().Format("20060102-150405.000"), os.Getpid()))
	if err != nil {
		return
	}
	lifecycleFile = f
	lifecycle("main_start main_pid=%d", os.Getpid())
	if err := launchMainWatcher(f); err != nil {
		lifecycle("watch_start_failed error=%v", err)
	}
}

func launchMainWatcher(log *os.File) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// 先取得真实进程句柄，即使主进程立即退出或 PID 被复用也能读取原退出码。
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, true, uint32(os.Getpid()))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	cmd := exec.Command(exe, watchMainFlag, strconv.FormatUint(uint64(h), 10))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:                 true,
		AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(h)},
	}
	cmd.Stdout = log
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// 不加入界面或服务的 Job Object，主进程退出后写完最后一条即结束。
func watchMain(raw string) {
	n, err := strconv.ParseUint(raw, 10, strconv.IntSize)
	if err != nil || n == 0 {
		return
	}
	h := windows.Handle(n)
	pid, err := windows.GetProcessId(h)
	if err != nil || pid == uint32(os.Getpid()) {
		return
	}
	defer windows.CloseHandle(h)
	lifecycleFile = os.Stdout
	lifecycle("watch_ready main_pid=%d watcher_pid=%d", pid, os.Getpid())
	for {
		status, err := windows.WaitForSingleObject(h, uint32((5 * time.Minute).Milliseconds()))
		if err != nil {
			lifecycle("watch_wait_failed error=%v", err)
			return
		}
		if status == uint32(windows.WAIT_TIMEOUT) {
			lifecycle("main_alive")
			continue
		}
		var code uint32
		if err := windows.GetExitCodeProcess(h, &code); err != nil {
			lifecycle("watch_exit_failed error=%v", err)
			return
		}
		lifecycle("main_exit main_pid=%d exit_code=%d (0x%08X)", pid, code, code)
		return
	}
}
