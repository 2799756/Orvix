package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"orvix/internal/notify"
)

func (h *hub) restoreNotice(key string, s *hubSession) {
	raw := h.account.Subscriptions[key]
	if len(raw) == 0 {
		return
	}
	s.push.InitKeys(h.account.PushPublic, h.account.PushPrivate)
	r, _ := http.NewRequest("POST", "/", bytes.NewReader(raw))
	if s.push.Subscribe(s, r) != nil {
		delete(h.account.Subscriptions, key)
	}
}

func (h *hub) notifications(w http.ResponseWriter, r *http.Request, s *hubSession) {
	cookie, _ := r.Cookie(hubCookie)
	digest := sha256.Sum256([]byte(cookie.Value))
	key := hex.EncodeToString(digest[:])
	if r.Method == "POST" {
		if r.Header.Get("X-CSRF-Token") != s.csrf || !isJSONContentType(r) {
			w.WriteHeader(403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.URL.Path == "/connect/push" {
			b := new(bytes.Buffer)
			if _, err := b.ReadFrom(r.Body); err != nil {
				w.WriteHeader(400)
				return
			}
			r.Body = io.NopCloser(b)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if s.Err() != nil || h.sessions[digest] != s {
		w.WriteHeader(401)
		return
	}
	if h.account.PushPublic == "" {
		var generator notify.Push
		if _, err := generator.PublicKey(); err != nil {
			w.WriteHeader(500)
			return
		}
		_, h.account.PushPublic, h.account.PushPrivate = generator.Snapshot()
		if h.saveLocked() != nil {
			h.account.PushPublic = ""
			h.account.PushPrivate = ""
			w.WriteHeader(500)
			return
		}
	}
	if r.Method == "GET" {
		writeJSON(w, 200, map[string]any{"key": h.account.PushPublic, "csrf": s.csrf, "subscribed": s.push.Active()})
		return
	}
	previous := h.account.Subscriptions[key]
	if r.URL.Path == "/connect/unsubscribe" {
		s.push.Clear()
		delete(h.account.Subscriptions, key)
	} else {
		s.push.InitKeys(h.account.PushPublic, h.account.PushPrivate)
		if s.push.Subscribe(s, r) != nil {
			w.WriteHeader(400)
			return
		}
		if h.account.Subscriptions == nil {
			h.account.Subscriptions = map[string]json.RawMessage{}
		}
		h.account.Subscriptions[key], _, _ = s.push.Snapshot()
	}
	if h.saveLocked() != nil {
		s.push.Clear()
		delete(h.account.Subscriptions, key)
		if len(previous) > 0 {
			h.account.Subscriptions[key] = previous
			h.restoreNotice(key, s)
		}
		w.WriteHeader(500)
		return
	}
	h.syncNoticesLocked()
	w.WriteHeader(204)
}

// A single status-only stream per online worker is shared by all subscribed browsers.
func (h *hub) syncNoticesLocked() {
	enabled := false
	for _, s := range h.sessions {
		if s.Err() == nil && s.push.Active() {
			enabled = true
			break
		}
	}
	if h.watchers == nil {
		h.watchers = map[*http.ClientConn]context.CancelFunc{}
	}
	for cc, stop := range h.watchers {
		live := false
		for _, conn := range h.online {
			if cc == conn {
				live = true
				break
			}
		}
		if !enabled || !live {
			stop()
			delete(h.watchers, cc)
		}
	}
	if !enabled {
		return
	}
	for _, cc := range h.online {
		if h.watchers[cc] != nil {
			continue
		}
		ctx, cancel := context.WithCancel(h.remote.shutdownCtx)
		h.watchers[cc] = cancel
		go h.watchNotices(ctx, cc)
	}
}
func (h *hub) watchNotices(ctx context.Context, cc *http.ClientConn) {
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://orvix/internal/notices", nil)
		res, err := cc.RoundTrip(req)
		if err == nil {
			if res.StatusCode != 200 {
				res.Body.Close()
				return
			}
			scanner := bufio.NewScanner(res.Body)
			scanner.Buffer(make([]byte, 128), 128)
			for ctx.Err() == nil && scanner.Scan() {
				var status string
				if json.Unmarshal(scanner.Bytes(), &status) != nil {
					break
				}
				h.mu.Lock()
				if ctx.Err() == nil {
					for _, s := range h.sessions {
						s.push.Enqueue(status)
					}
				}
				h.mu.Unlock()
			}
			res.Body.Close()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}
