package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"orvix/internal/handoff"
)

func (h *hub) catalog(ctx context.Context) []handoff.Host {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	devices := h.devices()
	rows := make([]handoff.Host, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		row := &rows[i]
		*row = handoff.Host{ID: d.ID, Name: d.Name, Worker: d.Worker, Online: d.Online}
		if !d.Online {
			continue
		}
		h.mu.Lock()
		cc := h.online[d.ID]
		h.mu.Unlock()
		row.Unavailable = true
		if cc == nil {
			continue
		}
		wg.Go(func() {
			req, _ := http.NewRequestWithContext(ctx, "GET", "http://orvix/internal/catalog", nil)
			res, err := cc.RoundTrip(req)
			if err != nil {
				return
			}
			defer res.Body.Close()
			var data handoff.Result
			if res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&data) == nil {
				row.Projects = data.Projects
				row.Unavailable = false
			}
		})
	}
	wg.Wait()
	return rows
}

// Only desktop registrations may request a transfer, and only workers receive it.
// The bearer credential never crosses the target's tunnel.
func (h *hub) transfer(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("target")
	h.mu.Lock()
	v, ok := h.account.Hosts[id]
	cc := h.online[id]
	h.mu.Unlock()
	if !ok || v.Desktop || cc == nil {
		w.WriteHeader(409)
		return
	}
	// A project snapshot can take longer to upload than an ordinary command.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://orvix/internal/handoff", http.MaxBytesReader(w, r.Body, handoff.Limit))
	req.Header.Set("Content-Type", "application/json")
	res, err := cc.RoundTrip(req)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, handoff.Limit))
}
