package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os/exec"
	"time"

	"golang.org/x/sys/windows"
	"orvix/internal/tailbridge"
)

// 管道传递一次性凭证，只有当前私网组件可访问这个临时回环入口。
func tailHandler(token string, workspace http.Handler) http.Handler {
	digest := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !remoteMatches(r.Header.Get(tailbridge.Header), digest) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		r.Header.Del(tailbridge.Header)
		workspace.ServeHTTP(w, r)
	})
}

func runTailComponent(ctx context.Context, dir string, workspace http.Handler, update func(tailbridge.State), browser func(func() (string, error))) error {
	update(tailbridge.State{Status: "正在准备 Tailscale 组件"})
	path, err := tailRuntime(ctx)
	if err != nil {
		return err
	}
	return serveTailComponent(ctx, path, dir, workspace, update, browser)
}

func serveTailComponent(ctx context.Context, path, dir string, workspace http.Handler, update func(tailbridge.State), browser func(func() (string, error))) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	cfg := tailbridge.Config{Dir: dir, Address: ln.Addr().String(), Token: remoteToken()}
	srv := &http.Server{Handler: tailHandler(cfg.Token, workspace), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go srv.Serve(ln)
	defer srv.Close()
	cmd := exec.Command(path)
	hideGit(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	job := attachKillOnCloseJob(cmd.Process.Pid)
	if job == 0 {
		in.Close()
		return errors.New("无法托管 Tailscale 组件")
	}
	child, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() { <-child.Done(); windows.CloseHandle(job); close(done) }()
	defer func() { stop(); <-done }()
	enc := json.NewEncoder(in)
	if err = enc.Encode(cfg); err != nil {
		return err
	}
	dec := json.NewDecoder(out)
	links := make(chan string, 1)
	ready := false
	for {
		var ev tailbridge.Event
		if err = dec.Decode(&ev); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("Tailscale 组件已退出，请重新连接")
		}
		switch {
		case ev.Error != "":
			return errors.New(ev.Error)
		case ev.Ready:
			ready = true
		case ev.State != nil:
			update(*ev.State)
			if ready && ev.State.Origin != "" {
				ready = false
				browser(func() (string, error) {
					if err := enc.Encode("open"); err != nil {
						return "", err
					}
					select {
					case url := <-links:
						return url, nil
					case <-child.Done():
						return "", errors.New("私网连接已关闭")
					case <-time.After(3 * time.Second):
						stop()
						return "", errors.New("私网入口响应超时")
					}
				})
			}
		case ev.URL != "":
			select {
			case links <- ev.URL:
			case <-child.Done():
				return nil
			}
		}
	}
}
