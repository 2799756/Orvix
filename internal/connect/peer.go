package connect

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

// The authenticated signaling request owns the peer connection. Logout,
// revocation or a lost tunnel tears down all streams, including direct ones.
type Peers struct{ slots chan struct{} }

func NewPeers() *Peers { return &Peers{slots: make(chan struct{}, 8)} }

func (p *Peers) Serve(w http.ResponseWriter, r *http.Request, origin, csrf string, workspace http.Handler) {
	if r.Method != "POST" || r.Header.Get("Origin") != origin || csrf == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf)) != 1 {
		w.WriteHeader(403)
		return
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	var offer webrtc.SessionDescription
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&offer) != nil || offer.Type != webrtc.SDPTypeOffer {
		w.WriteHeader(400)
		return
	}
	cfg := webrtc.Configuration{}
	var settings webrtc.SettingEngine
	if u, _ := url.Parse(origin); u != nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1") {
		settings.SetIncludeLoopbackCandidate(true)
	} else if u != nil && r.Header.Get("X-Orvix-STUN") == "1" {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{"stun:" + u.Hostname() + ":3478"}}}
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(cfg)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer pc.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		switch s {
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed, webrtc.PeerConnectionStateDisconnected:
			cancel()
		}
	})
	streams := make(chan struct{}, 12)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() == "control" {
			dc.OnClose(cancel)
			return
		}
		if dc.Label() != "request" {
			_ = dc.Close()
			return
		}
		select {
		case streams <- struct{}{}:
		default:
			_ = dc.Close()
			return
		}
		serveChannel(ctx, dc, origin, workspace, func() { <-streams })
	})
	if pc.SetRemoteDescription(offer) != nil {
		w.WriteHeader(400)
		return
	}
	answer, err := pc.CreateAnswer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	if err != nil || pc.SetLocalDescription(answer) != nil {
		w.WriteHeader(503)
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-gathered:
	case <-time.After(3200 * time.Millisecond):
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	data, _ := json.Marshal(pc.LocalDescription())
	if _, err = w.Write(append(append([]byte("data: "), data...), '\n', '\n')); err != nil || http.NewResponseController(w).Flush() != nil {
		return
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
				return
			}
			if _, err = w.Write([]byte(": ping\n\n")); err != nil || http.NewResponseController(w).Flush() != nil {
				return
			}
		}
	}
}

// One ordered channel per request. Text frames carry headers and end-of-body;
// binary frames carry bounded chunks of UTF-8 JSON, images or SSE data.
func serveChannel(parent context.Context, dc *webrtc.DataChannel, origin string, h http.Handler, release func()) {
	ctx, cancel := context.WithCancel(parent)
	dc.OnClose(cancel)
	context.AfterFunc(ctx, func() { release(); _ = dc.Close() })
	deadline := time.AfterFunc(15*time.Second, cancel)
	var body bytes.Buffer
	var meta struct{ Method, Path, CSRF string }
	started, sent := false, false
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if ctx.Err() != nil || sent {
			return
		}
		if !started {
			started = true
			if !m.IsString || len(m.Data) > 8192 || json.Unmarshal(m.Data, &meta) != nil {
				cancel()
				return
			}
			u, err := url.ParseRequestURI(meta.Path)
			if err != nil || u.IsAbs() || !strings.HasPrefix(u.Path, "/remote/v1/") || strings.Contains(u.Path, "..") || !(meta.Method == "GET" || meta.Method == "POST" && (u.Path == "/remote/v1/commands" || u.Path == "/remote/v1/file" || u.Path == "/remote/v1/text-file")) {
				cancel()
				return
			}
			return
		}
		if !m.IsString {
			if body.Len()+len(m.Data) > 17<<20 {
				cancel()
				return
			}
			body.Write(m.Data)
			return
		}
		sent = true
		deadline.Stop()
		req, err := http.NewRequestWithContext(ctx, meta.Method, origin+meta.Path, &body)
		if err != nil {
			cancel()
			return
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", meta.CSRF)
		req.Header.Set("Content-Type", "application/json")
		go func() {
			w := &channelWriter{ctx: ctx, dc: dc, header: make(http.Header)}
			h.ServeHTTP(w, req)
			if !w.started {
				w.WriteHeader(200)
			}
			_ = dc.SendText("end")
			time.AfterFunc(5*time.Second, cancel)
		}()
	})
}

type channelWriter struct {
	ctx     context.Context
	dc      *webrtc.DataChannel
	header  http.Header
	started bool
}

func (w *channelWriter) Header() http.Header { return w.header }
func (w *channelWriter) WriteHeader(code int) {
	if w.started {
		return
	}
	w.started = true
	b, _ := json.Marshal(map[string]any{"status": code, "type": w.header.Get("Content-Type")})
	_ = w.dc.SendText(string(b))
}
func (w *channelWriter) Flush() {
	if !w.started {
		w.WriteHeader(200)
	}
}
func (w *channelWriter) Write(data []byte) (int, error) {
	w.Flush()
	n := 0
	for len(data) > 0 {
		for w.dc.BufferedAmount() > 512<<10 {
			select {
			case <-w.ctx.Done():
				return n, io.ErrClosedPipe
			case <-time.After(10 * time.Millisecond):
			}
		}
		size := min(len(data), 16<<10)
		if err := w.dc.Send(data[:size]); err != nil {
			return n, err
		}
		n += size
		data = data[size:]
	}
	return n, nil
}
