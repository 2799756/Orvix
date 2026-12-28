package main

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// 构建时固定版本和摘要，下载源不能自行替换可执行文件。
var componentTag, linuxHash, tailHash string

const componentLimit = 64 << 20

type remoteComponent struct {
	name, digest string
}

func (c remoteComponent) valid(data []byte) bool {
	sum := sha256.Sum256(data)
	return len(data) > 0 && hex.EncodeToString(sum[:]) == c.digest
}

// Linux 压缩包由安装脚本解压，Windows 组件需先解压再校验可执行文件。
func (c remoteComponent) asset() string {
	if strings.HasSuffix(c.name, ".exe") {
		return c.name + ".gz"
	}
	return c.name
}

func (c remoteComponent) decode(r io.Reader, packed bool) []byte {
	if packed && c.asset() != c.name {
		z, err := gzip.NewReader(io.LimitReader(r, componentLimit+1))
		if err != nil {
			return nil
		}
		defer z.Close()
		r = z
	}
	data, err := io.ReadAll(io.LimitReader(r, componentLimit+1))
	if err != nil || len(data) > componentLimit || !c.valid(data) {
		return nil
	}
	return data
}

func (c remoteComponent) read(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > componentLimit {
		return nil
	}
	return c.decode(f, filepath.Base(path) != c.name)
}

func (c remoteComponent) resolve(ctx context.Context) (string, []byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Dir(exe)
	dirs := []string{filepath.Join(dir, "components"), dir}
	if filepath.Base(dir) == "run" {
		dirs = append(dirs, filepath.Join(filepath.Dir(dir), "components"))
	}
	return c.fetch(ctx, filepath.Join(root, "Orvix", "components"), dirs, "https://github.com/2799756/Orvix/releases/download/"+componentTag, http.DefaultClient)
}

func (c remoteComponent) fetch(ctx context.Context, root string, dirs []string, base string, client *http.Client) (string, []byte, error) {
	if digest, err := hex.DecodeString(c.digest); err != nil || len(digest) != sha256.Size {
		return "", nil, errors.New("缺少组件版本信息，请使用项目构建脚本")
	}
	dir := filepath.Join(root, c.digest)
	path := filepath.Join(dir, c.name)
	if data := c.read(path); data != nil {
		return path, data, nil
	}
	var data []byte
	for _, d := range dirs {
		if data = c.read(filepath.Join(d, c.asset())); data != nil {
			break
		}
	}
	if data == nil {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+c.asset(), nil)
		if err != nil {
			return "", nil, err
		}
		req.Header.Set("Accept-Encoding", "identity")
		res, err := client.Do(req)
		if err != nil {
			return "", nil, fmt.Errorf("无法下载 %s，请检查网络或将配套组件放入程序旁的 components 目录", c.asset())
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || res.ContentLength > componentLimit {
			return "", nil, fmt.Errorf("下载 %s 失败（HTTP %d），请检查 Release 或离线放入 components 目录", c.asset(), res.StatusCode)
		}
		data = c.decode(res.Body, true)
		if data == nil {
			return "", nil, fmt.Errorf("%s 下载不完整或校验失败，已停止使用", c.asset())
		}
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", nil, err
	}
	if err := atomicWrite(path, data); err != nil && c.read(path) == nil {
		return "", nil, fmt.Errorf("缓存组件失败：%w", err)
	}
	return path, data, nil
}

func linuxRuntime(ctx context.Context) ([]byte, error) {
	_, data, err := (remoteComponent{"orvix-linux-arm64.gz", linuxHash}).resolve(ctx)
	return data, err
}

func tailRuntime(ctx context.Context) (string, error) {
	path, _, err := (remoteComponent{"orvix-tail-windows-" + runtime.GOARCH + ".exe", tailHash}).resolve(ctx)
	return path, err
}
