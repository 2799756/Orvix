package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAgyGoCaches(t *testing.T) {
	env := append(os.Environ(), "GOENV=off", "GOPATH=", "GOMODCACHE=", "GOCACHE=", "UserProfile="+t.TempDir())
	paths := func(e []string) string {
		cmd := exec.Command(filepath.Join(".tools", "go", "bin", "go.exe"), "env", "GOPATH", "GOMODCACHE", "GOCACHE")
		cmd.Env = e
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	config := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(config, []byte("GOPATH="+t.TempDir()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{
		nil,
		{"GOENV=" + config},
		{"GoPath=" + t.TempDir(), "GOMODCACHE=" + t.TempDir(), "GOCACHE=" + t.TempDir()},
	} {
		base := append(env, extra...)
		want := paths(base)
		for range 2 {
			if paths(agyProfileEnv(base, t.TempDir())) != want {
				t.Error("Go cache paths changed after account isolation")
			}
		}
	}
}
