package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"time"
)

type phoneInvite struct {
	digest [32]byte
	until  time.Time
}

// Only a password-enrolled desktop can issue a one-use browser login.
// Server workers and older tunnel-only registrations cannot mint sessions.
func (h *hub) invitePhone(w http.ResponseWriter, r *http.Request, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.account.Hosts[id].Desktop {
		w.WriteHeader(403)
		return
	}
	delete(h.invites, id)
	if r.URL.Query().Get("cancel") == "1" {
		w.WriteHeader(204)
		return
	}
	token, err := randomOpaqueToken()
	if err != nil {
		w.WriteHeader(500)
		return
	}
	if h.invites == nil {
		h.invites = make(map[string]phoneInvite)
	}
	h.invites[id] = phoneInvite{sha256.Sum256([]byte(token)), time.Now().Add(2 * time.Minute)}
	writeJSON(w, 200, map[string]string{"token": token})
}

func (h *hub) phone(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	nonce, err := randomOpaqueToken()
	if err != nil {
		w.WriteHeader(500)
		return
	}
	if r.Method == "GET" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Orvix</title><p>正在连接设备…</p><form method="post" action="/connect/phone"><input type="hidden" name="token"></form><script nonce="%s">const t=location.hash.slice(1);history.replaceState(null,'',location.pathname);if(t){document.forms[0].elements.token.value=t;document.forms[0].submit()}else location.replace('/')</script>`, nonce)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if r.ParseForm() != nil {
		w.WriteHeader(400)
		return
	}
	digest := sha256.Sum256([]byte(r.PostForm.Get("token")))
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, grant := range h.invites {
		if !time.Now().Before(grant.until) {
			delete(h.invites, id)
			continue
		}
		if grant.digest == digest && h.account.Hosts[id].Desktop {
			delete(h.invites, id)
			h.finishLoginLocked(w, r, nonce)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(410)
	io.WriteString(w, `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><p>二维码已失效，请在电脑上重新生成，或<a href="/">使用账号登录</a>。</p>`)
}
