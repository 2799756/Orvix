package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCrashLogProcess(t *testing.T) {
	if mode := os.Getenv("ORVIX_TEST_CRASH_MODE"); mode != "" {
		args := []string{"Orvix.exe"}
		if mode == "fatal" || mode == "exit" {
			args = append(args, uiShellFlag)
		}
		if err := installCrashLog(args); err != nil {
			t.Fatal(err)
		}
		switch mode {
		case "panic":
			go func() { panic("orvix background panic") }()
			select {}
		case "fatal":
			var mu sync.Mutex
			mu.Unlock()
		case "exit":
			os.Exit(37)
		}
		return
	}
	for _, tc := range []struct{ mode, role, marker string }{
		{"panic", "main", "panic: orvix background panic"},
		{"fatal", "shell", "fatal error: sync: unlock of unlocked mutex"},
		{"exit", "shell-exit", "exit_code=37 (0x00000025)"},
		{"normal", "", ""},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Setenv("LOCALAPPDATA", t.TempDir())
			dir, err := crashLogDir()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestCrashLogProcess$")
			cmd.Env = append(os.Environ(), "ORVIX_TEST_CRASH_MODE="+tc.mode, "GOTRACEBACK=single")
			out, err := cmd.CombinedOutput()
			if (err == nil) != (tc.mode == "normal") {
				t.Fatalf("unexpected exit: %v %s", err, out)
			}
			if tc.mode == "exit" || tc.mode == "normal" {
				recordShellExit(cmd.Process.Pid, err)
			}
			pruneCrashLogs(dir)
			files, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.mode == "normal" {
				if len(files) != 0 {
					t.Fatal(files)
				}
				return
			}
			if len(files) != 1 || !strings.Contains(files[0].Name(), fmt.Sprintf("-%s-%d-", tc.role, cmd.Process.Pid)) {
				t.Fatalf("logs %v, output %s", files, out)
			}
			data, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
			if err != nil || !strings.Contains(string(data), tc.marker) ||
				(tc.mode != "exit" && !strings.Contains(string(data), "crash_log_windows_test.go:")) {
				t.Fatalf("unexpected log: %v %s", err, data)
			}
		})
	}
}

func TestCrashLogRetention(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < crashLogLimit+3; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("orvix-%d.log", i)), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(dir, "other.log")
	if err := os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	pruneCrashLogs(dir)
	if files, err := os.ReadDir(dir); err != nil || len(files) != crashLogLimit+1 {
		t.Fatalf("retained %d files: %v", len(files), err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", other)
	if err := installCrashLog(nil); err == nil {
		t.Fatal("expected log directory failure")
	}
}
