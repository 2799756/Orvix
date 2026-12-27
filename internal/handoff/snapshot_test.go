package handoff

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandoffSnapshot(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for name, data := range map[string]string{"main.go": "modified", "nested/新文件": "new", ".env": "secret", "id_rsa": "secret", "node_modules/a": "dependency", Folder + "/other/private": "other"} {
		path := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := Snapshot{Key: strings.Repeat("a", 32), Name: "project", Messages: []Message{{Text: "hello"}}}
	if err := s.Capture(t.Context(), src); err != nil || len(s.Files) != 2 {
		t.Fatal(err, len(s.Files))
	}
	dir, err := s.Materialize(t.Context(), dst)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "nested", "新文件")); err != nil || string(b) != "new" {
		t.Fatal(err)
	}
	if _, err = s.Materialize(t.Context(), dst); err == nil {
		t.Fatal("overwrote existing project")
	}
	for _, p := range []string{"../other", "/root", "C:/test", "x/../../x", "x\\y", ".GIT/hooks/a", "a/.env.local", "main.go:stream"} {
		s.Files = []File{{Path: p}}
		if s.Validate() == nil {
			t.Fatal(p)
		}
	}
	s.Key = strings.Repeat("b", 32)
	s.Files = []File{{Path: "foo"}, {Path: "foo"}}
	if _, err = s.Materialize(t.Context(), dst); err == nil {
		t.Fatal("duplicate path")
	}
	if _, err = os.Stat(filepath.Join(dst, s.Key)); !os.IsNotExist(err) {
		t.Fatal("left partial files")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Materialize(ctx, dst); err == nil {
		t.Fatal("cancel ignored")
	}
}
