package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// 直连凭据只在账号事件流存活时有效。复用已开启的本地 HTTPS 入口，不额外监听端口。
type directLease struct {
	listener *remoteEndpoint
	ctx      context.Context
}

func (a *desktopAccount) offerDirect(w http.ResponseWriter, r *http.Request) {
	s := &a.endpoint.d.remote
	s.mu.Lock()
	local := s.current
	if local == nil || s.account != a || local.mode != "lan" || len(a.leases) >= 16 {
		s.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	token := remoteToken()
	a.leases[token] = directLease{local, r.Context()}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(a.leases, token); s.mu.Unlock() }()
	payload, _ := json.Marshal(object{"origin": local.origin, "proof": a.proof, "token": token})
	w.Header().Set("Content-Type", "text/event-stream")
	send := eventSender(w)
	if !send(append(append([]byte("data: "), payload...), '\n', '\n')) {
		return
	}
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			s.mu.Lock()
			live := s.current == local && s.account == a
			s.mu.Unlock()
			if !live || !send([]byte(": ping\n\n")) {
				return
			}
		}
	}
}

func (e *remoteEndpoint) serveDirect(w http.ResponseWriter, r *http.Request) {
	s := &e.d.remote
	s.mu.Lock()
	a := s.account
	if s.current != e || a == nil || a.endpoint == nil || r.Host != e.host || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != a.Credential.Origin {
		s.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	auth, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	lease, ok := a.leases[auth]
	s.mu.Unlock()
	w.Header().Set("Access-Control-Allow-Origin", a.Credential.Origin)
	w.Header().Set("Vary", "Origin")
	if r.Method == "OPTIONS" {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF-Token")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.WriteHeader(204)
		return
	}
	if r.URL.Path == "/account/probe" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(object{"proof": a.proof})
		return
	}
	if !bearer || !ok || lease.listener != e || lease.ctx.Err() != nil {
		w.WriteHeader(401)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(lease.ctx, cancel)
	defer stop()
	req := r.Clone(ctx)
	req.URL.Path = strings.TrimPrefix(r.URL.Path, "/account")
	req.Header.Del("Authorization")
	a.serveWorkspace(w, req)
}
