package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orvix/internal/tailbridge"
)

func TestRemoteComponentCache(t *testing.T) {
	data := []byte("verified component")
	c := remoteComponent{"orvix-linux-arm64.gz", fmt.Sprintf("%x", sha256.Sum256(data))}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tag/"+c.name {
			t.Error(r.URL.Path)
		}
		if calls.Add(1) == 1 {
			w.Write([]byte("bad"))
			return
		}
		w.Write(data)
	}))
	defer srv.Close()
	root := t.TempDir()
	load := func(dirs ...string) (string, []byte, error) {
		return c.fetch(t.Context(), root, dirs, srv.URL+"/tag", srv.Client())
	}
	if _, _, err := load(); err == nil {
		t.Fatal("accepted corrupt download")
	}
	path, got, err := load()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal(err)
	}
	if _, _, err = load(); err != nil || calls.Load() != 2 {
		t.Fatal("cache miss", err)
	}
	if err = os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, c.name), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = load(dir); err != nil || calls.Load() != 2 || !bytes.Equal(c.read(path), data) {
		t.Fatal("offline repair failed", err)
	}
}

func TestRemoteComponentArchive(t *testing.T) {
	if _, err := (accountRequest{}).archive(t.Context(), "amd64", nil); err == nil {
		t.Fatal("unsupported architecture")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		if _, err := remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/" + arch + ".gz"); err == nil {
			t.Fatal("embedded", arch)
		}
	}
	for _, name := range []string{"ui.js", "ui.css", "heic.js"} {
		want, err := os.ReadFile("workbench/assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		new(dashboard).serveAsset(w, "/"+name)
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) {
			t.Fatal(name)
		}
	}
}

func TestRemoteTailBridge(t *testing.T) {
	h := tailHandler("secret", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(tailbridge.Header) != "" {
			t.Fatal("leaked token")
		}
		w.WriteHeader(204)
	}))
	for key, want := range map[string]int{"": 403, "invalid": 403, "secret": 204} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set(tailbridge.Header, key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code)
		}
	}
}

func TestRemoteTailProcess(t *testing.T) {
	path := filepath.Join("build", "cache", "orvix-tail-windows-"+runtime.GOARCH+".exe")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("build the optional component first")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c := remoteComponent{filepath.Base(path), fmt.Sprintf("%x", sha256.Sum256(raw))}
	path, _, err = c.fetch(t.Context(), t.TempDir(), []string{filepath.Join("build", "components")}, "invalid", http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(dir, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err = serveTailComponent(ctx, path, dir, http.NotFoundHandler(), func(tailbridge.State) {}, func(func() (string, error)) {})
	if err == nil || !strings.Contains(err.Error(), "无法创建 Tailscale 状态目录") {
		t.Fatal(err)
	}
}
