package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"net/http"
	"orvix/internal/projectfile"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (c serverConfig) fullAccount() bool {
	return (c.Linked || c.Tailscale) && c.AccountFull && c.CanWrite && c.CodexSandbox == "workspace-write"
}

// 账号和独立配对都需要主机明确授权。
func (e *workspaceEngine) full(d authenticatedDevice) bool {
	return e.cfg.CanWrite && e.cfg.CodexSandbox == "workspace-write" && d.CanWrite && d.ID != "" && d.ID == e.fullDevice && (d.ID != "account" || e.cfg.fullAccount())
}
func validPhotos(images []string) bool {
	if len(images) > 6 {
		return false
	}
	total := 0
	for _, u := range images {
		h, s, ok := strings.Cut(u, ",")
		if !ok || h != "data:image/jpeg;base64" && h != "data:image/png;base64" {
			return false
		}
		b, err := base64.StdEncoding.Strict().DecodeString(s)
		total += len(b)
		if err != nil || total > 12<<20 || len(b) > 10<<20 {
			return false
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || h != "data:image/"+format+";base64" || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 40000000 {
			return false
		}
	}
	return true
}

func (s *remoteHTTPServer) mobileFile(w http.ResponseWriter, r *http.Request, d authenticatedDevice) {
	var q struct{ Path string }
	if decodeStrictJSON(w, r.Body, 16384, &q) != nil {
		w.WriteHeader(400)
		return
	}
	p, ok := s.engine.subproject(s.engine.projectKey(r))
	if !ok || p.verifyIntact() != nil {
		w.WriteHeader(409)
		return
	}
	name := q.Path
	if filepath.IsAbs(name) {
		var err error
		name, err = filepath.Rel(p.Dir, name)
		if err != nil {
			w.WriteHeader(400)
			return
		}
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		w.WriteHeader(409)
		return
	}
	defer root.Close()
	txt := r.URL.Path == "/remote/v1/text-file"
	limit := 32 << 20
	if txt {
		limit = 1 << 20
	}
	f, err := projectfile.Read(root, filepath.ToSlash(name), limit)
	if err != nil || !f.Present || txt && (!strings.EqualFold(filepath.Ext(name), ".txt") || !utf8.Valid(f.Data) || bytes.IndexByte(f.Data, 0) >= 0) {
		writeJSONError(w, 400, "文件不可读取或超出大小限制")
		return
	}
	if d.Ctx.Err() != nil || p.verifyIntact() != nil {
		w.WriteHeader(401)
		return
	}
	if txt {
		writeJSON(w, 200, map[string]string{"text": string(f.Data)})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Write(f.Data)
}

type mobileChange struct {
	Path  string `json:"path"`
	Patch string `json:"patch"`
}

// A partial directory listing must never turn into a list of apparent deletions.
func snapshot(parent context.Context, p verifiedProject) map[string]string {
	if p.verifyIntact() != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	files := map[string]string{}
	size, count := 0, 0
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		count++
		if ctx.Err() != nil || count > 30000 || size > 32<<20 {
			return fmt.Errorf("snapshot limit")
		}
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if !projectfile.Reviewable(path) || len(path) > 512 || d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		f, err := projectfile.Read(root, path, 1<<20)
		if err != nil || !f.Present || bytes.IndexByte(f.Data, 0) >= 0 || !utf8.Valid(f.Data) {
			files[path] = "\x00"
			return nil
		}
		size += len(f.Data)
		files[path] = string(f.Data)
		return nil
	})
	if err != nil || p.verifyIntact() != nil {
		return nil
	}
	return files
}
func compareFiles(a, b map[string]string) []mobileChange {
	if a == nil || b == nil {
		return nil
	}
	var keys []string
	for k, x := range a {
		if y, ok := b[k]; !ok || x != y {
			keys = append(keys, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []mobileChange
	for _, k := range keys {
		if redactExcerpt(k) != k {
			continue
		}
		x, old := a[k]
		y, newFile := b[k]
		patch := "二进制或大文件"
		if x != "\x00" && y != "\x00" {
			l, r := strings.Split(x, "\n"), strings.Split(y, "\n")
			for len(l) > 0 && len(r) > 0 && l[0] == r[0] {
				l = l[1:]
				r = r[1:]
			}
			for len(l) > 0 && len(r) > 0 && l[len(l)-1] == r[len(r)-1] {
				l = l[:len(l)-1]
				r = r[:len(r)-1]
			}
			var diff strings.Builder
			if old && len(l) > 0 {
				diff.WriteString("- " + strings.Join(l, "\n- ") + "\n")
			}
			if newFile && len(r) > 0 {
				diff.WriteString("+ " + strings.Join(r, "\n+ "))
			}
			patch = truncateRunes(redactExcerpt(diff.String()), 8192)
		}
		out = append(out, mobileChange{k, patch})
		if len(out) == 24 {
			break
		}
	}
	return out
}
func (e *workspaceEngine) getChanges(r *http.Request) ([]mobileChange, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	q := r.URL.Query()
	s := e.store.sessions[q.Get("id")]
	if s == nil || s.Archived || s.ProjectID != e.project.ID || s.ProjectDir != e.project.Dir || s.Subproject != e.projectKey(r) || q.Get("version") != strconv.FormatInt(s.Version, 10) {
		return nil, false
	}
	return e.changes[s.ID], true
}
