package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const crashLogLimit = 20

func crashLogDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "Orvix", "CrashLogs")
	return dir, os.MkdirAll(dir, 0700)
}

func newCrashLog(dir, role string, pid int) (*os.File, error) {
	return os.CreateTemp(dir, fmt.Sprintf("orvix-%s-%s-%d-*.log",
		time.Now().Format("20060102-150405.000"), role, pid))
}

// 保持句柄存活到进程结束。运行时在 main 的 defer 执行完后仍可能写入。
var runtimeCrashFile *os.File

func installCrashLog(args []string) error {
	dir, err := crashLogDir()
	if err != nil {
		return err
	}
	role := "main"
	switch {
	case len(args) == 2 && args[1] == uiShellFlag:
		role = "shell"
	case len(args) == 3 && args[1] == localUpdateFlag:
		role = "update"
	default:
		pruneCrashLogs(dir)
	}
	f, err := newCrashLog(dir, role, os.Getpid())
	if err != nil {
		return err
	}
	// Go 在进入崩溃状态前就可能输出 fatal error 首行，SetCrashOutput
	// 会漏掉这一行。Windows 运行时通过 GetStdHandle 直接写入错误句柄。
	// 保留 os.Stderr 原值，避免将业务日志和子命令输出引入崩溃文件。
	if err := windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd())); err != nil {
		_ = f.Close()
		return err
	}
	runtimeCrashFile = f
	if role != "update" {
		if role == "main" {
			pruneNativeDumps(dir)
		}
		if err := installNativeDump(dir, role); err != nil {
			fmt.Fprintf(f, "native_dump_setup_failed: %v\n", err)
		}
	}
	return nil
}

// Windows 不允许删除仍被运行时打开的文件，遗留空文件留到下次启动清理。
func pruneCrashLogs(dir string) {
	pruneLogs(dir, "orvix-", crashLogLimit)
}

func pruneLogs(dir, prefix string, limit int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var logs []os.FileInfo
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".log") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() == 0 {
			_ = os.Remove(filepath.Join(dir, name))
			continue
		}
		logs = append(logs, info)
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].ModTime().After(logs[j].ModTime()) })
	for _, info := range logs[min(len(logs), limit):] {
		_ = os.Remove(filepath.Join(dir, info.Name()))
	}
}

func recordShellExit(pid int, waitErr error) {
	var exit *exec.ExitError
	if !errors.As(waitErr, &exit) {
		return
	}
	dir, err := crashLogDir()
	if err != nil {
		return
	}
	f, err := newCrashLog(dir, "shell-exit", pid)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s main_pid=%d shell_pid=%d exit_code=%d (0x%08X)\n",
		time.Now().Format(time.RFC3339Nano), os.Getpid(), pid, exit.ExitCode(), uint32(exit.ExitCode()))
}
