package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitSelectedLines(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) string {
		b, e := runGit(t.Context(), dir, args...)
		if e != nil {
			t.Fatal(args, e)
		}
		return string(b)
	}
	git("init", "-q")
	git("config", "core.autocrlf", "false")
	name := "部分 [1].txt"
	write := func(body string) {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	gap := strings.Repeat("context\n", 12)
	write("one\n" + gap + "two\n")
	git("add", name)
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "base")
	write("one\n" + gap + "prior\n")
	git("add", name)
	work := "first\nextra\n" + gap + "last\n"
	write(work)
	req := reviewRequest{Mode: "work", Op: "stageLines", Path: name}
	preview := func(wanted ...string) {
		v := inspectReview(t.Context(), dir, req, 1, nil)
		if v.Git == nil || v.Git.Stamp == "" {
			t.Fatal(v.Message)
		}
		req.Stamp = v.Git.Stamp
		req.Lines = nil
		for i, line := range strings.Split(v.Patch, "\n") {
			for _, s := range wanted {
				if line == s {
					req.Lines = append(req.Lines, i)
				}
			}
		}
		if len(req.Lines) != len(wanted) {
			t.Fatal(v.Patch)
		}
	}
	apply := func(msg, want string) {
		if got := applyGit(t.Context(), dir, req, 1); !strings.Contains(got, msg) {
			t.Fatal(got)
		}
		if got := git("show", ":"+name); got != want {
			t.Fatalf("index %q", got)
		}
	}
	preview("+extra")
	write(work + "changed\n")
	apply("过期", "one\n"+gap+"prior\n")
	write(work)
	preview("+extra")
	req.Lines = append(req.Lines, 0)
	apply("无法", "one\n"+gap+"prior\n")
	preview("-one", "+first", "-prior", "+last")
	apply("已暂存", "first\n"+gap+"last\n")
	req.Mode, req.Op = "index", "unstageLines"
	preview("-one", "+first")
	apply("已取消", "one\n"+gap+"last\n")
	req.Mode, req.Op = "work", "stageLines"
	preview("+extra")
	apply("已暂存", "one\nextra\n"+gap+"last\n")
	if body, e := os.ReadFile(filepath.Join(dir, name)); e != nil || string(body) != work {
		t.Fatal("工作区被修改")
	}
}

func TestGitSelectedPatch(t *testing.T) {
	v := reviewView{Path: "a", Files: []reviewFile{{Path: "a", Kind: "M"}}, Patch: "@@ -1,2 +1,3 @@\n a\n+x\n b\n@@ -10,2 +11,3 @@\n c\n+y\n d\n"}
	if p := string(selectedPatch(v, []int{6})); !strings.Contains(p, "@@ -10,2 +10,3 @@") || strings.Contains(p, "+x") {
		t.Fatal(p)
	}
	if p := string(selectedPatch(v, []int{2, 6})); !strings.Contains(p, "@@ -10,2 +11,3 @@") {
		t.Fatal(p)
	}
	for _, s := range [][]int{nil, {-1}, {0}, {1}, {2, 2}, {22}} {
		if p := selectedPatch(v, s); p != nil {
			t.Fatalf("非法选择 %v: %s", s, p)
		}
	}
}

func TestGitLineBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, base, work string }{
		{"CRLF", "before\r\nnext\r\n", "after\r\nnext\r\n"},
		{"NoFinalNewline", "first\nbefore", "first\nafter"},
		{"AddFinalNewline", "first\nbefore", "first\nbefore\n"},
		{"RemoveFinalNewline", "first\nbefore\n", "first\nbefore"},
		{"Empty", "", "first\nsecond\n"},
		{"Repeated", strings.Repeat("same\n", 40), strings.Repeat("same\n", 30) + "after\n" + strings.Repeat("same\n", 9)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) string {
				b, e := runGit(t.Context(), dir, args...)
				if e != nil {
					t.Fatal(e)
				}
				return string(b)
			}
			git("init", "-q")
			git("config", "core.autocrlf", "false")
			git("config", "diff.context", "0")
			path := filepath.Join(dir, "file.txt")
			write := func(s string) {
				if err := os.WriteFile(path, []byte(s), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(tc.base)
			git("add", "file.txt")
			git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "base")
			write(tc.work)
			for _, mode := range []string{"work", "index"} {
				r := reviewRequest{Mode: mode, Path: "file.txt", Op: "stageLines"}
				expected := tc.work
				if mode == "index" {
					r.Op = "unstageLines"
					expected = tc.base
				}
				v := inspectReview(t.Context(), dir, r, 1, nil)
				if v.Git == nil || v.Git.Stamp == "" {
					t.Fatal(v.Message)
				}
				r.Stamp = v.Git.Stamp
				inside := false
				for n, line := range strings.Split(v.Patch, "\n") {
					if strings.HasPrefix(line, "@@ ") {
						inside = true
					}
					if inside && len(line) > 0 && (line[0] == '+' || line[0] == '-') {
						r.Lines = append(r.Lines, n)
					}
				}
				if mode == "work" && tc.name == "Repeated" {
					lock := filepath.Join(dir, ".git", "index.lock")
					if e := os.WriteFile(lock, []byte("other"), 0600); e != nil {
						t.Fatal(e)
					}
					applyGit(t.Context(), dir, r, 1)
					if b, e := os.ReadFile(lock); e != nil || string(b) != "other" || git("show", ":file.txt") != tc.base {
						t.Fatal("覆盖了其他 Git 任务")
					}
					if e := os.Remove(lock); e != nil {
						t.Fatal(e)
					}
					ctx, cancel := context.WithCancel(t.Context())
					cancel()
					applyGit(ctx, dir, r, 1)
					if git("show", ":file.txt") != tc.base {
						t.Fatal("取消后仍写入")
					}
				}
				msg := applyGit(t.Context(), dir, r, 1)
				if got := git("show", ":file.txt"); got != expected {
					t.Fatalf("%s %s: %q, patch %q", mode, msg, got, v.Patch)
				}
				if b, e := os.ReadFile(path); e != nil || string(b) != tc.work {
					t.Fatal("工作区内容改变")
				}
			}
		})
	}
}

func TestGitIndexPublishConflict(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		b, e := runGit(t.Context(), dir, args...)
		if e != nil {
			t.Fatal(args, e)
		}
		return string(b)
	}
	git("init", "-q")
	path := filepath.Join(dir, "a.txt")
	write := func(text string) {
		if e := os.WriteFile(path, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
		git("add", "a.txt")
	}
	write("initial\n")
	snap := newGitPreviewCache(t.Context(), dir)
	if snap == nil {
		t.Fatal("缺少快照")
	}
	candidate := filepath.Join(t.TempDir(), "candidate")
	if err := copyGitIndex(snap.index, candidate); err != nil {
		t.Fatal(err)
	}
	write("external\n")
	if snap.publishIndex(t.Context(), candidate) {
		t.Fatal("并发修改后仍替换索引")
	}
	snap = newGitPreviewCache(t.Context(), dir)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if snap.publishIndex(ctx, candidate) {
		t.Fatal("取消后仍替换索引")
	}
	if _, e := os.Stat(snap.index + ".lock"); !os.IsNotExist(e) {
		t.Fatal("残留锁")
	}
	if git("show", ":a.txt") != "external\n" {
		t.Fatal("其他任务的暂存内容丢失")
	}
}

func TestGitLinesLinkedWorktree(t *testing.T) {
	root := t.TempDir()
	mainDir, work := filepath.Join(root, "repo"), filepath.Join(root, "linked")
	if err := os.Mkdir(mainDir, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		out, err := runGit(t.Context(), dir, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return string(out)
	}
	write := func(dir, path, body string) {
		if e := os.WriteFile(filepath.Join(dir, path), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	git(mainDir, "init", "-q")
	git(mainDir, "config", "core.autocrlf", "false")
	write(mainDir, "a.txt", "before\n")
	git(mainDir, "add", "a.txt")
	git(mainDir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "base")
	git(mainDir, "worktree", "add", "-q", "--detach", work, "HEAD")
	write(mainDir, "a.txt", "main staged\n")
	git(mainDir, "add", "a.txt")
	write(work, "other.txt", "prior staged\n")
	git(work, "add", "other.txt")
	write(work, "other.txt", "unstaged\n")
	write(work, "a.txt", "after\n")
	git(work, "update-index", "--split-index")
	req := reviewRequest{Op: "stageLines", Mode: "work", Path: "a.txt"}
	v := inspectReview(t.Context(), work, req, 1, nil)
	if v.Git == nil || v.Git.Stamp == "" {
		t.Fatal(v.Message)
	}
	req.Stamp = v.Git.Stamp
	for i, s := range strings.Split(v.Patch, "\n") {
		if s == "-before" || s == "+after" {
			req.Lines = append(req.Lines, i)
		}
	}
	msg := applyGit(t.Context(), work, req, 1)
	if git(work, "show", ":a.txt") != "after\n" || git(mainDir, "show", ":a.txt") != "main staged\n" || git(work, "show", ":other.txt") != "prior staged\n" {
		t.Fatal(msg)
	}
	if b, e := os.ReadFile(filepath.Join(work, "other.txt")); e != nil || string(b) != "unstaged\n" {
		t.Fatal("覆盖其他文件")
	}
}
