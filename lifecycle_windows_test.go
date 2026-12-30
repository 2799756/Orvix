package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// 测试二进制由 testing 接管 main，监控子进程仍走应用的实际入口。
func init() {
	if len(os.Args) == 3 && os.Args[1] == watchMainFlag {
		main()
		os.Exit(0)
	}
}

func TestLifecycleExit(t *testing.T) {
	if mode := os.Getenv("ORVIX_TEST_LIFECYCLE"); mode != "" {
		startLifecycle()
		switch mode {
		case "immediate":
			os.Exit(37)
		case "silent":
			os.Exit(0)
		case "forced":
			// 只把隔离测试主进程加入临时 Job，监控进程独立等待。
			job := attachKillOnCloseJob(os.Getpid())
			if job == 0 {
				t.Fatal("job")
			}
			if err := windows.TerminateJobObject(job, 0xC0000005); err != nil {
				t.Fatal(err)
			}
		case "return":
			proc(0, 0x0218, 4, 0)
			proc(0, 0x0218, 18, 0)
			proc(0, shellPipeClosedMsg, 123, 0)
			proc(0, shellUserCloseMsg, 1, 0)
			lifecycle("main_return")
		}
		return
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dir, err := crashLogDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, marker string }{
		{"immediate", "exit_code=37 (0x00000025)"},
		{"silent", "exit_code=0 (0x00000000)"},
		{"forced", "exit_code=3221225477 (0xC0000005)"},
		{"return", "exit_code=0 (0x00000000)"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestLifecycleExit$")
			cmd.Env = append(os.Environ(), "ORVIX_TEST_LIFECYCLE="+tc.mode)
			out, err := cmd.CombinedOutput()
			if (err == nil) != (tc.mode == "return" || tc.mode == "silent") || cmd.Process == nil {
				t.Fatalf("%v %s", err, out)
			}
			pid := cmd.Process.Pid
			files, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("lifecycle-*-%d-*.log", pid)))
			if len(files) != 1 {
				t.Fatal(files)
			}
			var log string
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				data, _ := os.ReadFile(files[0])
				log = string(data)
				if strings.Contains(log, "main_exit ") {
					break
				}
			}
			for _, want := range []string{"main_start ", "watch_ready ", fmt.Sprintf("main_exit main_pid=%d %s", pid, tc.marker)} {
				if !strings.Contains(log, want) {
					t.Fatalf("missing %s in %s", want, log)
				}
			}
			for _, event := range []string{"suspend", "resume type=18", "shell_pipe_closed shell_pid=123", "shell_wm_close web_request=true", "main_return"} {
				if strings.Contains(log, event) != (tc.mode == "return") {
					t.Fatalf("unexpected state for %s in %s", event, log)
				}
			}
		})
	}
	pruneCrashLogs(dir)
	files, _ := filepath.Glob(filepath.Join(dir, "lifecycle-*.log"))
	if len(files) != 4 {
		t.Fatal(files)
	}
}

func TestLifecycleRetention(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < crashLogLimit+3; i++ {
		for _, prefix := range []string{"lifecycle-", "orvix-"} {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s%d.log", prefix, i)), []byte("event"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	pruneCrashLogs(dir)
	pruneLogs(dir, "lifecycle-", crashLogLimit-1)
	for prefix, want := range map[string]int{"lifecycle-": crashLogLimit - 1, "orvix-": crashLogLimit} {
		files, err := filepath.Glob(filepath.Join(dir, prefix+"*.log"))
		if err != nil || len(files) != want {
			t.Fatalf("%s: %d %v", prefix, len(files), err)
		}
	}
}
