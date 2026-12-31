package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellHealthTimeoutStack(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	name := writeShellTimeoutStack()
	data, err := os.ReadFile(filepath.Join(dir, "Orvix", "CrashLogs", name))
	if err != nil || !strings.Contains(string(data), "TestShellHealthTimeoutStack") || strings.Contains(string(data), dir) {
		t.Fatalf("invalid shell stack %q: %v", name, err)
	}
}

func TestShellHealthTransitions(t *testing.T) {
	var history probeHistory
	for i, step := range []struct {
		active       bool
		native, page uint32
		want         string
	}{
		{false, 0, 0, ""}, {true, 1, 1, ""}, {true, 2, 1, ""}, {true, 3, 1, "page_timeout"},
		{true, 4, 1, ""}, {true, 4, 1, ""}, {true, 4, 1, "window_timeout"}, {true, 4, 1, ""},
		{true, 5, 5, "responsive"}, {true, 6, 6, ""}, {false, 6, 6, ""}, {false, 6, 6, ""},
		{true, 6, 6, ""}, {true, 7, 7, ""}, {true, 7, 7, ""}, {true, 7, 7, "window_timeout"},
	} {
		got := ""
		if history.sample(step.active, step.native, step.page) {
			got = history.state
		}
		if got != step.want {
			t.Fatalf("step %d got %q want %q", i, got, step.want)
		}
	}
}

func TestShellHealthLifecycle(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "health")
	if err != nil {
		t.Fatal(err)
	}
	old := lifecycleFile
	lifecycleFile = f
	defer func() { lifecycleFile = old; f.Close() }()
	handleShellOutboundLine([]byte(`{"kind":"shell-health","result":{"State":"page_timeout","LastPage":{"Clicks":4,"Modal":true,"text":"private"}}}`))
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	line := string(data)
	if !strings.Contains(line, "shell_health") || !strings.Contains(line, "page_timeout") || !strings.Contains(line, `"Clicks":4`) || !strings.Contains(line, `"Modal":true`) || strings.Contains(line, "private") {
		t.Fatal(line)
	}
}
