package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestNativeDump(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("Go vectored continue integration is amd64-specific")
	}
	if role := os.Getenv("ORVIX_TEST_NATIVE_DUMP"); role != "" {
		args := []string{"Orvix.exe"}
		if role == "shell" {
			args = append(args, uiShellFlag)
		}
		if role == "blocked" {
			runtimeCrashFile = os.Stderr
			if err := installNativeDump(filepath.Join(os.Getenv("LOCALAPPDATA"), "missing"), "shell"); err != nil {
				t.Fatal(err)
			}
		} else if err := installCrashLog(args); err != nil {
			t.Fatal(err)
		}
		// Go 可以在自己的异常栈上恢复，不能在该栈上回调或生成转储。
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("expected recoverable nil dereference")
				}
			}()
			var n *int
			*n = 1
		}()
		if role == "recover" {
			return
		}
		if role == "shell" {
			// 只在隔离子进程内触发原生空地址读取。
			windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlCompareMemory").Call(0, 1, 1)
			t.Fatal("expected native read fault")
		}
		windows.NewLazySystemDLL("kernel32.dll").NewProc("RaiseException").Call(0xc0000005, 1, 0, 0)
		t.Fatal("unexpected continuation")
	}
	for _, role := range []string{"main", "shell", "recover", "blocked"} {
		t.Run(role, func(t *testing.T) {
			t.Setenv("LOCALAPPDATA", t.TempDir())
			dir, err := crashLogDir()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestNativeDump$")
			cmd.Env = append(os.Environ(), "ORVIX_TEST_NATIVE_DUMP="+role)
			out, err := cmd.CombinedOutput()
			if role == "recover" {
				files, _ := filepath.Glob(filepath.Join(dir, "*.dmp*"))
				if err != nil || len(files) != 0 {
					t.Fatalf("recover: %v dumps=%d", err, len(files))
				}
				return
			}
			if err == nil || cmd.ProcessState == nil {
				t.Fatal("expected native exception", err)
			}
			if role == "blocked" {
				if !strings.Contains(string(out), "native_dump_failed") {
					t.Fatal("missing dump failure marker")
				}
				return
			}
			files, _ := filepath.Glob(filepath.Join(dir, "*.dmp"))
			if len(files) != 1 || !strings.Contains(filepath.Base(files[0]), fmt.Sprintf("-%s-%d-", role, cmd.Process.Pid)) {
				entries, _ := os.ReadDir(dir)
				t.Fatalf("exit=%x files=%v", uint32(cmd.ProcessState.ExitCode()), entries)
			}
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			checkMiniDump(t, data)
		})
	}
}

func checkMiniDump(t *testing.T, b []byte) {
	t.Helper()
	u := func(i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
	q := func(i int) uint64 { return binary.LittleEndian.Uint64(b[i:]) }
	if len(b) < 32 || string(b[:4]) != "MDMP" || q(24)&2 != 0 {
		t.Fatal("unexpected dump header or full memory")
	}
	streams := map[int]int{}
	for i := 0; i < u(8); i++ {
		p := u(12) + 12*i
		streams[u(p)] = u(p + 8)
	}
	threads, modules, exception := streams[3], streams[4], streams[6]
	if threads == 0 || modules == 0 || exception == 0 || uint32(u(exception+8)) != 0xc0000005 || u(exception+160) == 0 {
		t.Fatal("missing thread, module or exception context")
	}
	pc := q(exception + 24)
	var module, stack bool
	for i := 0; i < u(modules); i++ {
		p := modules + 4 + i*108
		base := q(p)
		if pc >= base && pc < base+uint64(u(p+8)) && u(u(p+20)) > 0 {
			module = true
		}
	}
	for i := 0; i < u(threads); i++ {
		p := threads + 4 + i*48
		if u(p) == u(exception) && u(p+32) > 0 && u(p+36)+u(p+32) <= len(b) {
			stack = true
		}
	}
	if !module || !stack {
		t.Fatalf("fault module=%t stack=%t", module, stack)
	}
}

func TestNativeDumpRetention(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := 0; i < 8; i++ {
		path := filepath.Join(dir, fmt.Sprintf("orvix-native-20270101-193745.386-%s-10-%d.dmp", []string{"main", "shell"}[i%2], i))
		if err := os.WriteFile(path, []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
		stamp := now.Add(time.Duration(i-10) * time.Minute)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"other.dmp", "orvix-native-other.dmp", "orvix-native-20270101-193745.386-main-10-9.dmp.partial"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	stale := filepath.Join(dir, "orvix-native-20270101-193745.386-main-10-8.dmp.partial")
	if err := os.WriteFile(stale, []byte{1}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stale, now, now.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	pruneNativeDumps(dir)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 8 {
		t.Fatal(entries)
	}
	for i := 3; i < 8; i++ {
		name := fmt.Sprintf("orvix-native-20270101-193745.386-%s-10-%d.dmp", []string{"main", "shell"}[i%2], i)
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale partial dump was not removed")
	}
}
