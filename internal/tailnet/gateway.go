package tailnet

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/tailcfg"
)

type gateway struct {
	client    *local.Client
	owner     tailcfg.UserID
	host      string
	scheme    string
	workspace http.Handler
	dial      func(context.Context, string, string) (net.Conn, error)
}

type peer struct{ ID, Host, IP string }

func (g *gateway) peers(ctx context.Context) []peer {
	st, err := g.client.Status(ctx)
	if err != nil || !personal(st.Self, g.owner) {
		return nil
	}
	var list []peer
	for _, p := range st.Peer {
		if !personal(p, g.owner) || !p.Online || len(p.TailscaleIPs) == 0 {
			continue
		}
		name := strings.TrimSuffix(p.DNSName, ".")
		ip := tailIP(p.TailscaleIPs)
		if ip == "" {
			continue
		}
		host := ip
		if g.scheme == "https" {
			if !strings.HasSuffix(name, ".ts.net") || strings.ContainsAny(name, "/:@?#%") {
				continue
			}
			host = net.JoinHostPort(name, port)
		}
		digest := sha256.Sum256([]byte(p.ID))
		list = append(list, peer{hex.EncodeToString(digest[:16]), host, ip})
	}
	return list
}

func (g *gateway) request(ctx context.Context, p peer, r *http.Request) (*http.Response, error) {
	// Pin the connection to the peer's tailnet IP, without system DNS or proxies.
	tr := &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 20 * time.Second, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) { return g.dial(ctx, network, p.IP) }}
	req := r.Clone(ctx)
	req.RequestURI = ""
	req.URL.Scheme = g.scheme
	req.URL.Host = p.Host
	req.Host = p.Host
	req.Header = make(http.Header)
	for _, k := range []string{"Content-Type", "X-CSRF-Token", "Last-Event-ID", "Accept"} {
		if v := r.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	req.Header.Set("Origin", g.scheme+"://"+p.Host)
	return tr.RoundTrip(req)
}

type device struct {
	Title, Name, Link string
	Local             bool
}

func deviceTitle(host string) string {
	name := strings.TrimSuffix(host, ":"+port)
	if net.ParseIP(strings.Trim(name, "[]")) != nil {
		return name
	}
	if head, _, ok := strings.Cut(name, "."); ok && head != "" {
		return head
	}
	return name
}

var devices = template.Must(template.New("devices").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<meta name="color-scheme" content="light dark">
<title>我的设备 · Orvix</title>
<style>
:root{
  color-scheme:light dark;
  --outer:#f2f3f6;--bg:#ffffff;--bg-subtle:#f5f5f7;--surface:#ffffff;--surface-hover:rgb(0 0 0 / 4.5%);
  --header-glass:rgb(255 255 255 / 88%);--line:rgb(0 0 0 / 7.5%);--line-strong:rgb(0 0 0 / 12%);
  --ink:#1d1d1f;--ink-2:#44444a;--muted:#606671;--muted-soft:#757b86;
  --blue:#195ec6;--blue-soft:rgb(0 122 255 / 11%);--blue-border:rgb(25 94 198 / 22%);
  --accent-grad:linear-gradient(180deg,#216be0,#1964d6);--accent-border:rgb(0 92 214 / 22%);
  --green:#1a7f37;--green-dot:#22a750;--green-soft:rgb(40 199 89 / 14%);
  --ctrl-grad:linear-gradient(#ffffff,#f8f8fa);--rim:rgb(255 255 255 / 92%);
  --shadow-sm:0 1px 2px rgb(0 0 0 / 4.5%),inset 0 1px 0 var(--rim);
  --shadow-card:0 2px 8px rgb(0 0 0 / 5%),0 6px 18px rgb(0 0 0 / 4.5%),inset 0 1px 0 var(--rim);
  --shadow-primary:0 1px 3px rgb(15 60 130 / 18%),inset 0 1px 0 rgb(255 255 255 / 18%);
  --shadow-shell:0 0 36px rgb(15 23 42 / 7%);--focus-outline:rgb(25 100 214 / 82%);
  --font-sans:"SF Pro Text","Inter","Segoe UI Variable Text","PingFang SC","HarmonyOS Sans SC","Noto Sans SC","Segoe UI","Microsoft YaHei UI",system-ui,sans-serif;
  --font-display:"SF Pro Display","Inter","Segoe UI Variable Display","PingFang SC","HarmonyOS Sans SC","Noto Sans SC","Segoe UI","Microsoft YaHei UI",system-ui,sans-serif;
  --font-mono:"SF Mono","JetBrains Mono","Cascadia Mono","Consolas",ui-monospace,monospace;
  --gutter:clamp(16px,4.8vw,24px);
}
@media (prefers-color-scheme:dark){
  :root{
    --outer:#16171a;--bg:#202125;--bg-subtle:#24252a;--surface:#27282d;--surface-hover:rgb(255 255 255 / 6.5%);
    --header-glass:rgb(32 33 37 / 88%);--line:rgb(255 255 255 / 8%);--line-strong:rgb(255 255 255 / 13.5%);
    --ink:#eff1f5;--ink-2:rgb(238 240 246 / 78%);--muted:#afb4bf;--muted-soft:#979ca8;
    --blue:#78b6ff;--blue-soft:rgb(10 132 255 / 20%);--blue-border:rgb(120 182 255 / 26%);
    --accent-grad:linear-gradient(180deg,#2e74e4,#2567d4);--accent-border:rgb(120 190 255 / 26%);
    --green:#32d74b;--green-dot:#32d74b;--green-soft:rgb(50 215 75 / 16%);
    --ctrl-grad:linear-gradient(#33343b,#2c2d33);--rim:rgb(255 255 255 / 8%);
    --shadow-sm:0 1px 2px rgb(0 0 0 / 26%),inset 0 1px 0 var(--rim);
    --shadow-card:0 2px 8px rgb(0 0 0 / 26%),0 8px 22px rgb(0 0 0 / 22%),inset 0 1px 0 var(--rim);
    --shadow-primary:0 1px 4px rgb(0 0 0 / 34%),inset 0 1px 0 rgb(255 255 255 / 18%);
    --shadow-shell:0 0 48px rgb(0 0 0 / 42%);--focus-outline:rgb(120 182 255 / 86%);
  }
}
*,*::before,*::after{box-sizing:border-box;-webkit-tap-highlight-color:transparent}
html,body{margin:0;min-height:100%;background:var(--outer);color:var(--ink);font:15px/1.55 var(--font-sans);-webkit-font-smoothing:antialiased}
a:focus-visible{outline:2px solid var(--focus-outline);outline-offset:2px}
.shell{min-height:100vh;min-height:100dvh;max-width:560px;margin:0 auto;display:flex;flex-direction:column;background:var(--bg);padding-top:env(safe-area-inset-top);padding-bottom:env(safe-area-inset-bottom)}
@media (min-width:561px){.shell{border-inline:1px solid var(--line);box-shadow:var(--shadow-shell)}}
.topbar{position:sticky;top:0;z-index:10;display:flex;align-items:center;justify-content:space-between;gap:10px;height:56px;padding-inline:var(--gutter);background:var(--bg);border-bottom:1px solid var(--line)}
@supports (backdrop-filter:blur(1px)){.topbar{background:var(--header-glass);backdrop-filter:blur(18px) saturate(165%)}}
.brand{display:flex;align-items:center;gap:9px;min-width:0}
.brand-badge{width:28px;height:28px;flex:none;border-radius:8px;display:inline-flex;align-items:center;justify-content:center;background:var(--accent-grad);color:#fff;border:1px solid var(--accent-border);box-shadow:var(--shadow-primary)}
.brand-badge svg{width:17px;height:17px;stroke:currentColor;fill:none;stroke-width:4.4;stroke-linecap:round;stroke-linejoin:round}
.brand b{font-family:var(--font-display);font-size:16px;font-weight:600;letter-spacing:-.012em;white-space:nowrap}
.net-tag{padding:2px 8px;border-radius:999px;font-size:11.5px;font-weight:500;color:var(--blue);background:var(--blue-soft);border:1px solid var(--blue-border);white-space:nowrap}
.pill-btn{display:inline-flex;align-items:center;gap:5px;min-height:32px;padding:0 12px;border-radius:999px;font-size:13px;font-weight:500;color:var(--ink-2);text-decoration:none;background:var(--surface);background-image:var(--ctrl-grad);border:1px solid var(--line-strong);box-shadow:var(--shadow-sm);white-space:nowrap;flex:none;transition:border-color .15s ease,color .15s ease,background-color .15s ease}
.pill-btn:hover,.pill-btn:active{color:var(--ink);border-color:var(--blue-border)}
.pill-btn svg{width:14px;height:14px;stroke:currentColor;fill:none;stroke-width:1.9;stroke-linecap:round;stroke-linejoin:round}
main{flex:1;padding:20px var(--gutter) 28px;display:flex;flex-direction:column;gap:14px}
.section-head{display:flex;align-items:baseline;justify-content:space-between;gap:10px}
h1{margin:0;font-family:var(--font-display);font-size:20px;font-weight:600;letter-spacing:-.018em;color:var(--ink)}
.count{font-size:12.5px;font-weight:500;color:var(--muted);font-variant-numeric:tabular-nums;white-space:nowrap}
.list{display:flex;flex-direction:column;gap:10px}
.device{display:flex;align-items:center;gap:12px;padding:13px 14px;border-radius:14px;text-decoration:none;color:inherit;background:var(--surface);border:1px solid var(--line-strong);box-shadow:var(--shadow-sm);transition:border-color .15s ease,box-shadow .18s ease,background-color .15s ease,transform .14s ease}
.device:hover{border-color:var(--blue-border);box-shadow:var(--shadow-card)}
.device:active{background:var(--surface-hover);transform:scale(.992)}
.device-icon{width:38px;height:38px;flex:none;border-radius:11px;display:inline-flex;align-items:center;justify-content:center;background:var(--green-soft);color:var(--green)}
.device-icon svg{width:19px;height:19px;stroke:currentColor;fill:none;stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round}
.device-main{flex:1;min-width:0;display:flex;flex-direction:column;gap:2px}
.device-top{display:flex;align-items:center;gap:7px;flex-wrap:wrap;min-width:0}
.device-title{font-size:15.5px;font-weight:600;line-height:1.35;color:var(--ink);overflow-wrap:anywhere}
.badge{padding:1px 7px;border-radius:999px;font-size:11px;font-weight:500;line-height:17px;color:var(--blue);background:var(--blue-soft);border:1px solid var(--blue-border);white-space:nowrap;flex:none}
.device-meta{display:flex;align-items:center;gap:6px;font-size:12.5px;line-height:1.4;color:var(--muted)}
.dot{width:7px;height:7px;border-radius:50%;flex:none;background:var(--green-dot);box-shadow:0 0 0 3px var(--green-soft)}
.state{color:var(--green);font-weight:500;white-space:nowrap;flex:none}
.host{font-family:var(--font-mono);font-size:11.5px;line-height:1.45;color:var(--muted);overflow-wrap:anywhere;margin-top:1px}
.chev{width:16px;height:16px;flex:none;color:var(--muted-soft);stroke:currentColor;fill:none;stroke-width:2;stroke-linecap:round;stroke-linejoin:round;transition:transform .16s ease,color .16s ease}
.device:hover .chev{color:var(--blue);transform:translateX(2px)}
.footnote{margin:auto 0 0;padding-top:14px;text-align:center;font-size:12px;color:var(--muted-soft)}
</style>
</head>
<body>
<div class="shell">
  <header class="topbar">
    <div class="brand">
      <span class="brand-badge" aria-hidden="true"><svg viewBox="0 0 40 40"><ellipse cx="20" cy="20" rx="15.5" ry="9.6" transform="rotate(-48 20 20)"/><ellipse cx="20" cy="20" rx="15.5" ry="9.6" transform="rotate(48 20 20)"/></svg></span>
      <b>Orvix</b>
      <span class="net-tag">Tailscale</span>
    </div>
    <a class="pill-btn" href="/"><svg aria-hidden="true" viewBox="0 0 24 24"><path d="M19.5 10.5a7.5 7.5 0 1 0-1.1 5.6M19.5 5v5.5H14"/></svg>刷新</a>
  </header>
  <main>
    <div class="section-head">
      <h1>我的设备</h1>
      <span class="count">{{len .}} 台在线</span>
    </div>
    <div class="list">
      {{range .}}<a class="device" href="{{.Link}}">
        <span class="device-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><rect x="2.5" y="4.5" width="19" height="12.5" rx="2.2"/><path d="M12 17v3.5m-4 0h8"/></svg></span>
        <span class="device-main">
          <span class="device-top"><span class="device-title">{{.Title}}</span>{{if .Local}}<span class="badge">本机</span>{{end}}</span>
          <span class="device-meta"><i class="dot" aria-hidden="true"></i><span class="state">在线</span></span>
          {{if ne .Title .Name}}<span class="host">{{.Name}}</span>{{end}}
        </span>
        <svg class="chev" aria-hidden="true" viewBox="0 0 24 24"><path d="m9.5 6.5 5.5 5.5-5.5 5.5"/></svg>
      </a>{{end}}
    </div>
    <p class="footnote">仅限同一 Tailscale 个人账号下的设备访问</p>
  </main>
</div>
</body>
</html>`))

func (g *gateway) list(w http.ResponseWriter, r *http.Request, local bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	ch := make(chan device, 8)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, p := range g.peers(ctx) {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			req, _ := http.NewRequest("GET", "/orvix-device", nil)
			res, err := g.request(ctx, p, req)
			if err != nil {
				return
			}
			defer res.Body.Close()
			if res.StatusCode != 204 || res.Header.Get("Orvix-Device") != "1" {
				return
			}
			link := g.scheme + "://" + p.Host + "/h/server/"
			if local {
				link = "/h/" + p.ID + "/"
			}
			name := strings.TrimSuffix(p.Host, ":"+port)
			ch <- device{Title: deviceTitle(p.Host), Name: name, Link: link}
		})
	}
	go func() { wg.Wait(); close(ch) }()
	selfName := strings.TrimSuffix(g.host, ":"+port)
	list := []device{{Title: deviceTitle(g.host), Name: selfName, Link: "/h/server/", Local: true}}
	for d := range ch {
		list = append(list, d)
	}
	sort.Slice(list[1:], func(i, j int) bool { return list[i+1].Name < list[j+1].Name })
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	_ = devices.Execute(w, list)
}

func (g *gateway) serve(w http.ResponseWriter, r *http.Request, origin string, local bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !strings.HasSuffix(origin, "://"+r.Host) || len(r.Header.Values("Origin")) > 1 || (r.Method == "POST" || r.Header.Get("Origin") != "") && r.Header.Get("Origin") != origin || (r.Method != "GET" && r.Method != "POST") {
		w.WriteHeader(403)
		return
	}
	path := r.URL.Path
	if path == "/" && r.Method == "GET" {
		g.list(w, r, local)
		return
	}
	if path == "/orvix-device" && r.Method == "GET" {
		w.Header().Set("Orvix-Device", "1")
		w.WriteHeader(204)
		return
	}
	req := r.Clone(r.Context())
	req.Header.Del("Cookie")
	req.Header.Del("Authorization")
	req.Header.Del("X-Forwarded-Proto")
	req.Host = g.host
	if r.Header.Get("Origin") != "" {
		req.Header.Set("Origin", g.scheme+"://"+g.host)
	}
	if strings.HasPrefix(path, "/h/") {
		id, tail, ok := strings.Cut(path[3:], "/")
		if !ok || (id != "server" && (!local || len(id) != 32)) {
			w.WriteHeader(404)
			return
		}
		if tail == "" && r.Method == "GET" {
			req.URL.Path = "/"
		} else {
			if !strings.HasPrefix(tail, "remote/v1/") || strings.Contains(tail, "..") {
				w.WriteHeader(404)
				return
			}
			switch tail {
			case "remote/v1/route":
				w.WriteHeader(204)
				return
			case "remote/v1/pair", "remote/v1/logout", "remote/v1/push", "remote/v1/unsubscribe":
				w.WriteHeader(404)
				return
			}
			if id != "server" {
				for _, p := range g.peers(r.Context()) {
					if p.ID != id {
						continue
					}
					req.URL.Path = "/h/server/" + tail
					req.URL.RawPath = ""
					res, err := g.request(r.Context(), p, req)
					if err != nil {
						w.WriteHeader(502)
						return
					}
					defer res.Body.Close()
					w.Header().Set("Content-Type", "application/json")
					if tail == "remote/v1/events" {
						w.Header().Set("Content-Type", "text/event-stream")
					}
					w.WriteHeader(res.StatusCode)
					_, _ = io.Copy(flushWriter{w}, res.Body)
					return
				}
				w.WriteHeader(503)
				return
			}
			req.URL.Path = "/" + tail
		}
	} else if !strings.HasPrefix(path, "/mobile") && path != "/manifest.webmanifest" {
		w.WriteHeader(404)
		return
	}
	req.URL.RawPath = ""
	g.workspace.ServeHTTP(w, req)
}

type flushWriter struct{ http.ResponseWriter }

func (w flushWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	if err == nil {
		err = http.NewResponseController(w.ResponseWriter).Flush()
	}
	return n, err
}

// A browser without a system VPN reaches tsnet via a single-use loopback login.
func (g *gateway) localBrowser() (func() (string, error), func() error, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, nil, errors.New("无法创建本机浏览器入口")
	}
	host := ln.Addr().String()
	var mu sync.Mutex
	var ticket string
	var until time.Time
	token := rand.Text()
	cookieName := "orvix-ts-" + rand.Text()
	srv := server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/start/") {
			mu.Lock()
			ok := ticket != "" && r.URL.Path == "/start/"+ticket && time.Now().Before(until)
			if ok {
				ticket = ""
			}
			mu.Unlock()
			if !ok {
				w.WriteHeader(403)
				return
			}
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Cache-Control", "no-store")
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", 303)
			return
		}
		c, err := r.Cookie(cookieName)
		if err != nil || c.Value != token {
			w.WriteHeader(403)
			return
		}
		g.serve(w, r, "http://"+host, true)
	}))
	go srv.Serve(ln)
	return func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		ticket = rand.Text()
		until = time.Now().Add(time.Minute)
		return fmt.Sprintf("http://%s/start/%s", host, ticket), nil
	}, srv.Close, nil
}
