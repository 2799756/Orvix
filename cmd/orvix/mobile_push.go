package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"orvix/internal/notify"
)

type mobileSubscription struct {
	Public, Private string
	Data            json.RawMessage
}

func (d *activeDevice) restorePush() {
	d.push = &notify.Push{}
	if p := d.rec.Push; p != nil {
		d.push.InitKeys(p.Public, p.Private)
		if len(p.Data) > 0 {
			r, _ := http.NewRequest("POST", "/", bytes.NewReader(p.Data))
			_ = d.push.Subscribe(d.ctx, r)
		}
	}
}
func (m *authManager) pushStatus(id string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[id]
	if d == nil {
		return "", false
	}
	if d.push == nil {
		d.restorePush()
	}
	key, _ := d.push.PublicKey()
	return key, d.push.Active()
}
func (m *authManager) notifyMobile(status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if d.push != nil && d.ctx.Err() == nil && d.push.Active() {
			d.push.Enqueue(status)
		}
	}
}
func (m *authManager) mobilePush(w http.ResponseWriter, r *http.Request, id string) {
	b := new(bytes.Buffer)
	if _, err := b.ReadFrom(http.MaxBytesReader(w, r.Body, 4096)); err != nil {
		w.WriteHeader(400)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[id]
	if d == nil || d.ctx.Err() != nil {
		w.WriteHeader(401)
		return
	}
	if d.push == nil {
		d.restorePush()
	}
	old := d.rec.Push
	if r.URL.Path == "/remote/v1/unsubscribe" {
		d.push.Clear()
		d.rec.Push = nil
	} else {
		req, _ := http.NewRequest("POST", "/", b)
		if d.push.Subscribe(d.ctx, req) != nil {
			w.WriteHeader(400)
			return
		}
		data, pub, priv := d.push.Snapshot()
		d.rec.Push = &mobileSubscription{pub, priv, data}
	}
	if err := m.saveLocked(); err != nil {
		d.push.Clear()
		d.rec.Push = old
		d.restorePush()
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(204)
}
