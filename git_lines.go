package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// selectedPatch 只接受预览中的增删行号。从索引一侧生成正向补丁，
// 未选的删除保留为上下文，未选的新增跳过，并重新计算跨块偏移。
func selectedPatch(v reviewView, selected []int) []byte {
	if len(selected) == 0 || len(selected) > 6000 || !slices.ContainsFunc(v.Files, func(f reviewFile) bool { return f.Path == v.Path && f.Kind == "M" && !f.Binary }) {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(v.Patch, "\n"), "\n")
	want := make(map[int]bool, len(selected))
	for _, n := range selected {
		if n < 0 || n >= len(lines) || want[n] {
			return nil
		}
		want[n] = true
	}
	var patch strings.Builder
	fmt.Fprintf(&patch, "--- %q\n+++ %q\n", "a/"+v.Path, "b/"+v.Path)
	offset := 0
	reverse := v.Mode == "index"
	for i := 0; i < len(lines); {
		m := patchHeader.FindStringSubmatch(lines[i])
		if m == nil {
			i++
			continue
		}
		start, _ := patchRange(m[1], m[2])
		if reverse {
			start, _ = patchRange(m[3], m[4])
		}
		if start < 0 {
			return nil
		}
		i++
		var body strings.Builder
		before, after := 0, 0
		changed := false
		for ; i < len(lines) && !strings.HasPrefix(lines[i], "@@ "); i++ {
			line := lines[i]
			if line == "" {
				return nil
			}
			sign := line[0]
			marker := i+1 < len(lines) && strings.HasPrefix(lines[i+1], "\\ ")
			n := i
			if marker {
				i++
			}
			if reverse {
				if sign == '+' {
					sign = '-'
				} else if sign == '-' {
					sign = '+'
				}
			}
			if sign == '+' || sign == '-' {
				if want[n] {
					delete(want, n)
					changed = true
				} else if sign == '+' {
					continue
				} else {
					sign = ' '
				}
			} else if sign != ' ' {
				return nil
			}
			if sign != '+' {
				before++
			}
			if sign != '-' {
				after++
			}
			body.WriteByte(sign)
			body.WriteString(line[1:])
			body.WriteByte('\n')
			if marker {
				body.WriteString("\\ No newline at end of file\n")
			}
		}
		if !changed {
			continue
		}
		oldStart, newStart := start, start+offset
		if before > 0 {
			oldStart++
		}
		if after > 0 {
			newStart++
		}
		fmt.Fprintf(&patch, "@@ -%d,%d +%d,%d @@\n", oldStart, before, newStart, after)
		patch.WriteString(body.String())
		offset += after - before
	}
	if len(want) != 0 {
		return nil
	}
	return []byte(patch.String())
}

// 在隔离索引预检和应用，再逐字节核对结果。Git 允许偏移匹配，
// 因此退出码成功并不能证明改动落在用户选中的位置。
func applyGitLines(ctx context.Context, snapshot *gitPreviewCache, v reviewView, selected []int) string {
	patch := selectedPatch(v, selected)
	if patch == nil {
		return "无法单独处理所选行，请检查差异或使用整文件操作"
	}
	if snapshot == nil || !snapshot.valid() {
		return "暂存区已变化，请刷新后重选"
	}
	info, err := os.Lstat(snapshot.index)
	if err != nil || !info.Mode().IsRegular() {
		return "当前索引不是常规文件，未写入变更"
	}
	temp, err := os.MkdirTemp("", "orvix-lines-")
	if err != nil {
		return "无法创建临时索引"
	}
	defer os.RemoveAll(temp)
	index := filepath.Join(temp, "index")
	if err := copyGitIndex(snapshot.index, index); err != nil {
		return "无法读取暂存区，未写入变更"
	}
	git := func(input []byte, args ...string) ([]byte, error) {
		return runGitInput(ctx, snapshot.dir, index, input, args...)
	}
	before, err := git(nil, "cat-file", "blob", ":"+v.Path)
	if err != nil || len(before) > maxReviewFile {
		return "无法安全读取暂存内容，请使用整文件操作"
	}
	expected, ok := replayPatch(string(before), string(patch))
	if !ok || expected == string(before) {
		return "所选行不能独立应用，请同时选择被替换的行或选择整块"
	}
	args := []string{"apply", "--cached", "--whitespace=nowarn"}
	if _, err = git(patch, append(args, "--check")...); err != nil {
		return "补丁预检失败，暂存区未修改，请刷新后重选"
	}
	if _, err = git(patch, args...); err != nil {
		return "应用补丁失败，暂存区未修改"
	}
	after, err := git(nil, "cat-file", "blob", ":"+v.Path)
	if err != nil || string(after) != expected {
		return "结果与所选行不一致，暂存区未修改"
	}
	current, err := trackedPatch(ctx, snapshot.dir, v.Mode, v.Path)
	if err != nil || string(current) != v.Patch {
		return "文件已变化，暂存区未修改，请刷新后重选"
	}
	if !snapshot.publishIndex(ctx, index) {
		return "暂存区忙、版本已变化或操作中断，未写入变更，请刷新重试"
	}
	if v.Mode == "index" {
		return fmt.Sprintf("已取消暂存 %d 行，工作区未修改", len(selected))
	}
	return fmt.Sprintf("已暂存 %d 行", len(selected))
}

// 只创建新文件，已有的 Git 锁始终由原持有者管理。
func copyGitIndex(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(dst)
	}
	return err
}

// 与 Git 遵循相同的 index.lock 协议。取得锁后再检查原索引和引用，
// 取消或失败只移除本次创建的锁，提交点是同目录重命名。
func (c *gitPreviewCache) publishIndex(ctx context.Context, index string) bool {
	lock := c.index + ".lock"
	if ctx.Err() != nil || copyGitIndex(index, lock) != nil {
		return false
	}
	if !c.valid() || ctx.Err() != nil || os.Rename(lock, c.index) != nil {
		os.Remove(lock)
		return false
	}
	return true
}
