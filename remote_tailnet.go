package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"orvix/internal/connect"
	"orvix/internal/tailbridge"
)

type desktopTail struct {
	state    tailbridge.State
	cancel   context.CancelFunc
	open     func() (string, error)
	finished bool
}

func tailFile(d *dashboard) string {
	if accountFile(d) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(accountFile(d)), "remote-tail.dat")
}

func (s *remoteServer) restoreTail(d *dashboard) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := tailFile(d)
	if s.closed || s.tail != nil || path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	if err == nil {
		b, err = projectCipher(b, false)
	}
	var scopes []remoteScopeRecord
	if err != nil || json.Unmarshal(b, &scopes) != nil || len(scopes) == 0 {
		return
	}
	var ids []string
	for _, p := range scopes {
		dir, _ := remoteProject(d, p.ID)
		if dir != p.Dir || dir == "" {
			s.tail = &desktopTail{state: tailbridge.State{Status: "项目已变更，请关闭后重新开启"}, finished: true}
			return
		}
		ids = append(ids, p.ID)
	}
	if err := s.startTailLocked(d, ids, false); err != nil {
		warn(err)
	}
}

func (s *remoteServer) startTailLocked(d *dashboard, ids []string, save bool) error {
	path := tailFile(d)
	if path == "" {
		return errors.New("无法保存 Tailscale 状态")
	}
	const internal = "https://orvix.internal"
	e, err := prepareAccount(d, internal, ids)
	if err != nil {
		return err
	}
	if save {
		var scopes []remoteScopeRecord
		for _, p := range e.projects {
			scopes = append(scopes, remoteScopeRecord{p.ID, p.Dir})
		}
		b, err := json.Marshal(scopes)
		if err == nil {
			b, err = projectCipher(b, true)
		}
		if err == nil {
			err = atomicWrite(path, b)
		}
		if err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &desktopTail{cancel: cancel, state: tailbridge.State{Status: "正在连接"}}
	s.tail = t
	token := remoteToken()
	a := &desktopAccount{endpoint: e, savedAccount: savedAccount{Credential: connect.Credential{Token: token}}, cancel: cancel}
	e.device = sha256.Sum256([]byte(token))
	e.access, e.cancel = context.WithCancel(ctx)
	e.csrf = remoteToken()
	e.displayName, _ = os.Hostname()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil {
			w.WriteHeader(403)
			return
		}
		if r.Header.Get("Origin") != "" {
			r.Header.Set("Origin", internal)
		}
		if r.URL.Path == "/" || r.URL.Path == "/manifest.webmanifest" || strings.HasPrefix(r.URL.Path, "/mobile") {
			r.Host = e.host
			e.ServeHTTP(w, r)
			return
		}
		a.serveWorkspace(w, r)
	})
	go func() {
		defer a.stop()
		err := runTailComponent(ctx, filepath.Join(filepath.Dir(path), "tailscale"), handler, func(state tailbridge.State) {
			s.mu.Lock()
			t.state = state
			s.mu.Unlock()
		}, func(open func() (string, error)) {
			s.mu.Lock()
			t.open = open
			s.mu.Unlock()
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		t.finished = true
		t.open = nil
		if err != nil {
			t.state = tailbridge.State{Status: err.Error()}
		}
	}()
	return nil
}

func (s *remoteServer) manageTailLocked(d *dashboard, q accountRequest) (any, error) {
	t := s.tail
	switch q.Action {
	case "tailDNS":
		if err := openURL("https://login.tailscale.com/admin/dns"); err != nil {
			return nil, err
		}
	case "tailStart":
		if t != nil && !t.finished {
			return nil, errors.New("Tailscale 已开启")
		}
		if err := s.startTailLocked(d, q.Projects, true); err != nil {
			return nil, err
		}
	case "tailStop":
		if err := os.Remove(tailFile(d)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if t != nil && t.cancel != nil {
			t.cancel()
		}
		s.tail = nil
	case "tailOpen", "tailLogin":
		if t == nil {
			return nil, errors.New("请先开启 Tailscale")
		}
		url := t.state.Login
		if q.Action == "tailOpen" {
			if t.open == nil {
				return nil, errors.New("私网尚未连接")
			}
			var err error
			url, err = t.open()
			if err != nil {
				return nil, err
			}
		}
		if url == "" {
			return nil, errors.New("登录地址已失效")
		}
		if err := openURL(url); err != nil {
			return nil, err
		}
	}
	if s.tail == nil {
		return object{"enabled": false}, nil
	}
	st := s.tail.state
	return object{"enabled": true, "status": st.Status, "origin": st.Origin, "login": st.Login != "", "failed": s.tail.finished}, nil
}
