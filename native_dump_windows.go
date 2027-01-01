package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeDumpLimit = 5

var (
	writeMiniDump  = windows.NewLazySystemDLL("dbghelp.dll").NewProc("MiniDumpWriteDump")
	nativeDumpName = regexp.MustCompile(`^orvix-native-\d{8}-\d{6}\.\d{3}-(main|shell)-\d+-\d+\.dmp(\.partial)?$`)
)

// 顶层异常筛选器覆盖原生线程。Go 运行时提前结束进程的路径另由继续处理器覆盖。
func installNativeDump(dir, role string) error {
	if err := writeMiniDump.Find(); err != nil {
		return err
	}
	filter := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetUnhandledExceptionFilter")
	if err := filter.Find(); err != nil {
		return err
	}
	var busy atomic.Bool
	capture := func(pointers uintptr) uintptr {
		if pointers != 0 && busy.CompareAndSwap(false, true) {
			tid := windows.GetCurrentThreadId()
			// 保持故障线程及 EXCEPTION_POINTERS 存活，交给另一线程调用 DbgHelp。
			// 异常现场可能有锁未释放，超时后让系统继续退出及恢复。
			done := make(chan error, 1)
			go func() { done <- saveNativeDump(dir, role, tid, pointers) }()
			select {
			case err := <-done:
				if err != nil {
					fmt.Fprintf(runtimeCrashFile, "native_dump_failed thread=%d\n", tid)
				}
			case <-time.After(5 * time.Second):
				fmt.Fprintf(runtimeCrashFile, "native_dump_timeout thread=%d\n", tid)
			}
		}
		return 0
	}
	var previous atomic.Uintptr
	callback := syscall.NewCallback(func(pointers uintptr) uintptr {
		capture(pointers)
		if previous := previous.Load(); previous != 0 {
			result, _, _ := syscall.SyscallN(previous, pointers)
			return result
		}
		return 0 // EXCEPTION_CONTINUE_SEARCH
	})
	old, _, _ := filter.Call(callback)
	previous.Store(old)
	return installDumpContinueHandler(syscall.NewCallback(capture))
}

func saveNativeDump(dir, role string, tid uint32, pointers uintptr) error {
	pid := os.Getpid()
	f, err := os.CreateTemp(dir, fmt.Sprintf("orvix-native-%s-%s-%d-*.dmp.partial",
		time.Now().Format("20060102-150405.000"), role, pid))
	if err != nil {
		return err
	}
	path := f.Name()
	// MINIDUMP_EXCEPTION_INFORMATION 在 Windows SDK 中按 4 字节打包。
	// ClientPointers 为 FALSE，异常上下文在本进程。MiniDumpNormal 不包含完整堆。
	var info [2 + unsafe.Sizeof(pointers)/4]uint32
	info[0] = tid
	info[1] = uint32(pointers)
	info[2] = uint32(uint64(pointers) >> 32)
	ok, _, callErr := writeMiniDump.Call(uintptr(windows.CurrentProcess()), uintptr(pid),
		f.Fd(), 0, uintptr(unsafe.Pointer(&info)), 0, 0)
	closeErr := f.Close()
	if ok == 0 || closeErr != nil {
		os.Remove(path)
		if ok == 0 {
			return callErr
		}
		return closeErr
	}
	if err := os.Rename(path, strings.TrimSuffix(path, ".partial")); err != nil {
		os.Remove(path)
		return err
	}
	pruneNativeDumps(dir)
	return nil
}

func pruneNativeDumps(dir string) {
	entries, _ := os.ReadDir(dir)
	var dumps []os.FileInfo
	for _, entry := range entries {
		if !nativeDumpName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".partial") {
			if time.Since(info.ModTime()) > time.Minute {
				os.Remove(filepath.Join(dir, entry.Name()))
			}
			continue
		}
		dumps = append(dumps, info)
	}
	sort.SliceStable(dumps, func(i, j int) bool { return dumps[i].ModTime().After(dumps[j].ModTime()) })
	for _, info := range dumps[min(len(dumps), nativeDumpLimit):] {
		os.Remove(filepath.Join(dir, info.Name()))
	}
}
