package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"orvix/internal/notify"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"orvix/internal/connect"
)

type desktopAccount struct {
	peers *connect.Peers
	savedAccount
	endpoint *remoteEndpoint
	status   atomic.Value
	proof    string
	leases   map[string]directLease
	cancel   context.CancelFunc
}
type savedAccount struct {
	Credential connect.Credential
	User       string
	Projects   []remoteScopeRecord
}
type remoteScopeRecord struct{ ID, Dir string }

func accountFile(d *dashboard) string {
	if d.deviceFile() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(d.deviceFile()), "remote-account.dat")
}

func (a *desktopAccount) stop() {
	a.cancel()
	e := a.endpoint
	if e != nil {
		e.mu.Lock()
		e.closed = true
		e.revokeLocked()
		e.mu.Unlock()
	}
}

func (a *desktopAccount) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/internal/catalog" && r.Method == "GET" {
		a.catalog(w)
		return
	}
	if r.URL.Path == "/internal/notices" && r.Method == "GET" {
		d := a.endpoint.d
		ch := make(chan struct{}, 1)
		d.mu.Lock()
		if d.remoteChanges == nil {
			d.remoteChanges = map[chan struct{}]bool{}
		}
		d.remoteChanges[ch] = true
		d.mu.Unlock()
		defer func() { d.mu.Lock(); delete(d.remoteChanges, ch); d.mu.Unlock() }()
		notify.Stream(w, r, ch, a.endpoint.notificationStates)
		return
	}
	if r.URL.Path == "/remote/v1/rtc" && a.peers != nil {
		e := a.endpoint
		e.mu.Lock()
		csrf := e.csrf
		e.mu.Unlock()
		a.peers.Serve(w, r, e.origin, csrf, http.HandlerFunc(a.serveWorkspace))
		return
	}
	if r.Method == "GET" && r.URL.Path == "/remote/v1/route" {
		a.offerDirect(w, r)
		return
	}
	a.serveWorkspace(w, r)
}

func (a *desktopAccount) serveWorkspace(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if !strings.HasPrefix(path, "/remote/v1/") || path == "/remote/v1/pair" || path == "/remote/v1/logout" || path == "/remote/v1/push" || path == "/remote/v1/unsubscribe" {
		w.WriteHeader(404)
		return
	}
	e := a.endpoint
	if !e.validProjects() {
		a.status.Store("项目已变更，请重新连接")
		w.WriteHeader(403)
		return
	}
	if path == "/remote/v1/ping" && r.Method == "GET" {
		w.WriteHeader(204)
		return
	}
	r.Host = e.host
	r.Header.Del("Cookie")
	r.AddCookie(&http.Cookie{Name: remoteCookie, Value: a.Credential.Token})
	e.ServeHTTP(w, r)
}

func prepareAccount(d *dashboard, origin string, ids []string) (*remoteEndpoint, error) {
	if len(ids) == 0 {
		return nil, errors.New("请先添加项目")
	}
	origin, err := connect.Origin(origin)
	if err != nil {
		return nil, err
	}
	dir, name := remoteProject(d, ids[0])
	e := &remoteEndpoint{d: d, origin: origin, host: strings.TrimPrefix(origin, "https://"), mode: "account", project: ids[0], dir: dir, name: name, grants: remoteGrants{FullAccess: true}}
	if err = e.loadProjects(ids); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *remoteServer) startAccountLocked(saved savedAccount, e *remoteEndpoint) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &desktopAccount{savedAccount: saved, endpoint: e, cancel: cancel, proof: remoteToken(), leases: make(map[string]directLease)}
	s.account = a
	a.peers = connect.NewPeers()
	if e == nil {
		a.status.Store("项目已变更，请重新连接")
		return
	}
	e.displayName = a.Credential.Name
	e.device = sha256.Sum256([]byte(a.Credential.Token))
	e.access, e.cancel = context.WithCancel(ctx)
	e.csrf = remoteToken()
	a.status.Store("正在连接")
	go a.Credential.Run(ctx, http.DefaultClient, a, func(status string) { a.status.Store(status) })
}

func (s *remoteServer) restoreAccount(d *dashboard) {
	if accountFile(d) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.account != nil || s.enrolling {
		return
	}
	b, err := os.ReadFile(accountFile(d))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		b, err = projectCipher(b, false)
	}
	var saved savedAccount
	if err != nil || json.Unmarshal(b, &saved) != nil || len(saved.Credential.Token) < 32 {
		warn(errors.New("无法读取远程账号，请重新登录"))
		return
	}
	var ids []string
	for _, p := range saved.Projects {
		dir, _ := remoteProject(d, p.ID)
		if dir == "" || dir != p.Dir {
			s.startAccountLocked(saved, nil)
			return
		}
		ids = append(ids, p.ID)
	}
	e, err := prepareAccount(d, saved.Credential.Origin, ids)
	if err != nil {
		warn(err)
	}
	s.startAccountLocked(saved, e)
}

func (s *remoteServer) accountStatusLocked() object {
	name, _ := os.Hostname()
	if a := s.account; a != nil {
		return object{"linked": true, "origin": a.Credential.Origin, "user": a.User, "name": a.Credential.Name, "status": a.status.Load()}
	}
	return object{"linked": false, "name": name}
}

func (s *remoteServer) manageAccount(d *dashboard, r *http.Request) (any, error) {
	var q accountRequest
	if r.Method != "POST" || decodeBody(r, &q) != nil {
		return nil, errors.New("账号请求无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("工作台正在退出")
	}
	switch q.Action {
	case "devices", "openDevice":
		if s.account == nil {
			return nil, errors.New("本机未连接")
		}
		cred := s.account.Credential
		if q.Action == "openDevice" {
			if !regexp.MustCompile("^[a-f0-9]{32}$").MatchString(q.Name) {
				return nil, errors.New("设备标识无效")
			}
			return object{}, openURL(cred.Origin + "/h/" + q.Name + "/")
		}
		s.mu.Unlock()
		rows, err := cred.Devices(r.Context(), http.DefaultClient)
		s.mu.Lock()
		if s.account == nil || s.account.Credential.ID != cred.ID {
			return nil, errors.New("账号已断开")
		}
		return object{"devices": rows, "self": cred.ID}, err
	case "phoneInvite", "phoneCancel":
		if s.account == nil {
			return nil, errors.New("请先连接本机")
		}
		cred := s.account.Credential
		s.mu.Unlock()
		link, err := cred.PhoneInvite(r.Context(), http.DefaultClient, q.Action == "phoneCancel")
		s.mu.Lock()
		if s.account == nil || s.account.Credential.ID != cred.ID {
			return nil, errors.New("账号已断开")
		}
		return object{"link": link}, err
	case "tailStart", "tailStop", "tailOpen", "tailLogin", "tailStatus", "tailDNS":
		return s.manageTailLocked(d, q)
	case "status":
		return s.accountStatusLocked(), nil
	case "open":
		origin, err := connect.Origin(q.Origin)
		if err != nil {
			return nil, err
		}
		return s.accountStatusLocked(), openURL(origin + "/")
	case "disconnect":
		if s.enrolling {
			return nil, errors.New("正在连接账号")
		}
		if err := os.Remove(accountFile(d)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if s.account != nil {
			previous := s.account
			previous.stop()
			s.account = nil
			s.mu.Unlock()
			err := previous.Credential.Unregister(r.Context(), http.DefaultClient)
			s.mu.Lock()
			if err != nil {
				out := s.accountStatusLocked()
				out["message"] = "本机已断开，服务器暂不可用，可在设备列表中移除离线记录。"
				return out, nil
			}
		}
		return s.accountStatusLocked(), nil
	case "install", "tailCheck":
		if s.installing {
			return nil, errors.New("正在安装服务器")
		}
		s.installing = true
		s.mu.Unlock()
		message, err := installRemote(r.Context(), q)
		s.mu.Lock()
		s.installing = false
		return object{"message": message}, err
	case "connect":
		if s.account != nil || s.enrolling {
			return nil, errors.New("本机已连接或正在连接")
		}
		if accountFile(d) == "" {
			return nil, errors.New("账号存储不可用")
		}
		e, err := prepareAccount(d, q.Origin, q.Projects)
		if err != nil {
			return nil, err
		}
		s.enrolling = true
		s.mu.Unlock()
		cred, err := connect.Enroll(r.Context(), http.DefaultClient, e.origin, connect.Account{User: strings.TrimSpace(q.User), Password: q.Password, Name: strings.TrimSpace(q.Name), Desktop: true})
		s.mu.Lock()
		s.enrolling = false
		if err != nil {
			return nil, fmt.Errorf("连接账号失败：%w", err)
		}
		if s.closed || !e.validProjects() {
			return nil, errors.New("项目或工作台状态已变更，请重试")
		}
		saved := savedAccount{Credential: cred, User: strings.TrimSpace(q.User)}
		for _, p := range e.projects {
			saved.Projects = append(saved.Projects, remoteScopeRecord{p.ID, p.Dir})
		}
		if err := saved.persist(d); err != nil {
			return nil, fmt.Errorf("记住账号失败：%w", err)
		}
		s.startAccountLocked(saved, e)
		return s.accountStatusLocked(), nil
	default:
		return nil, errors.New("未知账号操作")
	}
}

func (saved savedAccount) persist(d *dashboard) error {
	b, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	b, err = projectCipher(b, true)
	if err != nil {
		return err
	}
	return atomicWrite(accountFile(d), b)
}
