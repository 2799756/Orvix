package projectfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Image struct {
	Data    []byte
	Mode    fs.FileMode
	Present bool
}

// Reviewable 只接受项目相对路径，排除元数据、密钥和常见本地凭证。
func Reviewable(name string) bool {
	if !fs.ValidPath(name) || name == "." || !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:\x00\r\n") {
		return false
	}
	for part := range strings.SplitSeq(strings.ToLower(name), "/") {
		switch part {
		case ".git", ".svn", ".hg", ".ssh", ".aws", ".gnupg", ".npmrc", ".netrc", "id_rsa", "id_ed25519", "credentials.json", "auth.json", "node_modules", ".venv", ".tools":
			return false
		}
		if strings.TrimRight(part, " .") != part || strings.HasPrefix(part, ".env") || strings.HasSuffix(part, ".env") {
			return false
		}
		switch filepath.Ext(part) {
		case ".key", ".pem", ".pfx", ".p12", ".jks":
			return false
		}
	}
	return true
}

// Read 读取原始字节，下载与文本预览共用相同的路径和文件身份校验。
func Read(root *os.Root, name string, limit int) (Image, error) {
	var zero Image
	if !Reviewable(name) {
		return zero, fmt.Errorf("路径不在可预览范围")
	}
	path := ""
	for part := range strings.SplitSeq(name, "/") {
		path = filepath.Join(path, part)
		info, err := root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return zero, nil
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return zero, fmt.Errorf("跳过链接或特殊文件")
		}
		if info.IsDir() {
			continue
		}
		if info.Size() > int64(limit) {
			return zero, fmt.Errorf("文件超过 %d MiB", limit>>20)
		}
	}
	f, err := root.Open(path)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return zero, fmt.Errorf("不是普通文件")
	}
	if info.Size() > int64(limit) {
		return zero, fmt.Errorf("文件超过 %d MiB", limit>>20)
	}
	data := make([]byte, int(info.Size()))
	_, err = io.ReadFull(f, data)
	if err != nil {
		return zero, err
	}
	end, err := root.Lstat(path)
	if err != nil || !os.SameFile(info, end) || !info.ModTime().Equal(end.ModTime()) || int64(len(data)) != end.Size() || len(data) > limit {
		return zero, fmt.Errorf("文件读取期间已变化")
	}
	return Image{data, info.Mode().Perm(), true}, nil
}
