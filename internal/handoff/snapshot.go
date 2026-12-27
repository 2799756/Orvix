// Package handoff exchanges project snapshots and visible chat history between hosts.
package handoff

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const Limit = 96 << 20
const maxFiles = 20000
const maxBytes = 64 << 20
const Folder = ".orvix-handoffs"

type Message struct {
	User bool
	Text string
	At   int64
}
type File struct {
	Path       string
	Data       []byte
	Executable bool
}
type Snapshot struct {
	Key, Name, Title string
	Messages         []Message
	Files            []File
}
type Chat struct{ ID, Title, Status, Version string }
type Project struct {
	ID, Name string
	Chats    []Chat
}
type Host struct {
	ID, Name                    string
	Worker, Online, Unavailable bool
	Projects                    []Project
}
type Request struct {
	Digest              string
	Action, ID, Version string
	Snapshot            *Snapshot
}

func NewKey() string {
	var key [16]byte
	rand.Read(key[:])
	return fmt.Sprintf("%x", key)
}

// Digest excludes the destination directory, which is unique to each capture.
func (s *Snapshot) Digest() string {
	h := sha256.New()
	for _, f := range s.Files {
		fmt.Fprintf(h, "%d:%s:%t:%d:", len(f.Path), f.Path, f.Executable, len(f.Data))
		h.Write(f.Data)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

type Result struct {
	ID, Error string
	Snapshot  *Snapshot
	Projects  []Project
}

func excluded(name string) bool {
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		switch part {
		case ".git", ".svn", ".hg", Folder, ".ssh", ".aws", ".gnupg", ".tools", "node_modules", ".venv", "__pycache__", ".npmrc", ".netrc", "id_rsa", "id_ed25519", "credentials.json":
			return true
		}
		if part == ".env" || strings.HasPrefix(part, ".env.") || strings.HasSuffix(part, ".key") || strings.HasSuffix(part, ".pem") || strings.HasSuffix(part, ".pfx") {
			return true
		}
	}
	return false
}

func valid(name string) bool {
	if len(name) > 1024 || !utf8.ValidString(name) || !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || excluded(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

func (s *Snapshot) Validate() error {
	if s == nil || len(s.Key) != 32 || strings.Trim(s.Key, "0123456789abcdef") != "" || len(s.Name) > 512 || strings.TrimSpace(s.Name) == "" || len(s.Title) > 2048 || len(s.Messages) == 0 || len(s.Messages) > 500 || len(s.Files) > maxFiles {
		return errors.New("迁移数据无效或超过限制（500 条消息、2 万个文件）")
	}
	n := 0
	for _, m := range s.Messages {
		n += len(m.Text)
	}
	if n > 4<<20 {
		return errors.New("对话正文超过 4 MiB")
	}
	for _, f := range s.Files {
		if !valid(f.Path) {
			return fmt.Errorf("不支持迁移的路径 %q", f.Path)
		}
		n += len(f.Data)
	}
	if n > maxBytes {
		return errors.New("项目与对话超过 64 MiB")
	}
	return nil
}

// Capture includes the current contents of tracked and non-ignored untracked files.
// Deleted paths stay absent because the destination is always a new directory.
func (s *Snapshot) Capture(ctx context.Context, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	n := 0
	add := func(name string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if excluded(name) {
			return nil
		}
		if !valid(name) {
			return fmt.Errorf("不支持的文件名 %q", name)
		}
		p := filepath.FromSlash(name)
		st, err := root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("无法迁移链接、子模块或特殊文件 %q", name)
		}
		if len(s.Files) >= maxFiles || st.Size() > int64(maxBytes-n) {
			return errors.New("迁移上限为 2 万个文件、64 MiB")
		}
		f, err := root.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, st.Size()+1))
		if err != nil {
			return err
		}
		after, err := f.Stat()
		if err != nil || !os.SameFile(st, after) || !after.ModTime().Equal(st.ModTime()) || int64(len(data)) != st.Size() {
			return fmt.Errorf("读取时文件有变动 %q", name)
		}
		n += len(data)
		s.Files = append(s.Files, File{name, data, st.Mode()&0111 != 0})
		return nil
	}
	git := func(args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = dir
		hideGit(c)
		return c
	}
	if git("rev-parse", "--is-inside-work-tree").Run() == nil {
		raw, err := git("ls-files", "-z", "--cached", "--others", "--exclude-standard", "--deduplicate", "--", ".").Output()
		if err != nil {
			return errors.New("读取 Git 文件列表失败")
		}
		for name := range bytes.SplitSeq(raw, []byte{0}) {
			if len(name) > 0 {
				if err := add(string(name)); err != nil {
					return err
				}
			}
		}
	} else {
		for p := dir; ; p = filepath.Dir(p) {
			if _, err := os.Lstat(filepath.Join(p, ".git")); !errors.Is(err, fs.ErrNotExist) {
				return errors.New("无法验证 Git 忽略规则，请检查 Git 和项目目录")
			}
			if filepath.Dir(p) == p {
				break
			}
		}
		err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if excluded(name) {
					return fs.SkipDir
				}
				return ctx.Err()
			}
			return add(name)
		})
		if err != nil {
			return err
		}
	}
	return s.Validate()
}

// Materialize never overwrites an existing destination, even after a retry.
func (s *Snapshot) Materialize(ctx context.Context, parent string) (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err = root.Mkdir(s.Key, 0700); err != nil {
		return "", fmt.Errorf("创建独立项目失败: %w", err)
	}
	done := false
	defer func() {
		if !done {
			_ = root.RemoveAll(s.Key)
		}
	}()
	dst, err := root.OpenRoot(s.Key)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	for _, f := range s.Files {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		p, err := filepath.Localize(f.Path)
		if err != nil {
			return "", err
		}
		if err = dst.MkdirAll(filepath.Dir(p), 0700); err != nil {
			return "", err
		}
		mode := fs.FileMode(0600)
		if f.Executable {
			mode = 0700
		}
		out, err := dst.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return "", err
		}
		_, err = out.Write(f.Data)
		closeErr := out.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	done = true
	return filepath.Join(parent, s.Key), nil
}
