package tailnet

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"tailscale.com/client/local"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"testing"
	"time"
)

func TestTailOwner(t *testing.T) {
	dir := t.TempDir()
	if checkOwner(dir, 12) != nil || checkOwner(dir, 12) != nil || checkOwner(dir, 13) == nil {
		t.Fatal("identity binding failed")
	}
	who := &apitype.WhoIsResponse{Node: &tailcfg.Node{User: 12}, UserProfile: &tailcfg.UserProfile{ID: 12}}
	if !authorized(who, 12) || authorized(who, 13) || authorized(nil, 12) {
		t.Fatal("owner check failed")
	}
	who.Node.Tags = []string{"tag:server"}
	if authorized(who, 12) {
		t.Fatal("tagged node")
	}
	who.Node.Tags = nil
	who.Node.Sharer = 12
	if authorized(who, 12) {
		t.Fatal("shared node")
	}
}

func TestTailGateway(t *testing.T) {
	const host = "pc.example.ts.net:17838"
	g := gateway{scheme: "https", host: host, workspace: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected credential forwarding")
		}
		w.Write([]byte(r.URL.Path))
	})}
	for _, tt := range []struct {
		method, path, origin string
		code                 int
		body                 string
	}{
		{"GET", "/h/server/", "", 200, "/"},
		{"GET", "/h/server/remote/v1/bootstrap", "", 200, "/remote/v1/bootstrap"},
		{"POST", "/h/server/remote/v1/commands", "https://" + host, 200, "/remote/v1/commands"},
		{"POST", "/h/server/remote/v1/commands", "", 403, ""},
		{"GET", "/h/server/remote/v1/bootstrap", "https://other.example", 403, ""},
		{"POST", "/h/server/remote/v1/pair", "https://" + host, 404, ""},
		{"GET", "/h/server/api/command", "", 404, ""},
		{"GET", "/remote/v1/bootstrap", "", 404, ""},
		{"GET", "/orvix-device", "", 204, ""},
	} {
		req := httptest.NewRequest(tt.method, "https://"+host+tt.path, nil)
		if tt.origin != "" {
			req.Header.Set("Origin", tt.origin)
		}
		req.Header.Set("Cookie", "secret=value")
		req.Header.Set("Authorization", "Bearer secret")
		w := httptest.NewRecorder()
		g.serve(w, req, "https://"+host, false)
		if w.Code != tt.code || w.Body.String() != tt.body {
			t.Errorf("%s %d %s", tt.path, w.Code, w.Body.String())
		}
	}
}

func TestTailLocalBrowser(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"Self":{"UserID":9},"Peer":{}}`)
	}))
	defer fake.Close()
	lc := &local.Client{OmitAuth: true, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", fake.Listener.Addr().String())
	}}
	g := gateway{scheme: "https", client: lc, owner: 9, host: "studio.example.ts.net:17838"}
	g.workspace = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/remote/v1/bootstrap":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"host":"Studio PC","project":"Orvix","canWrite":true,"csrf":"test"}`)
		case "/remote/v1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "event: snapshot\ndata: []\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/":
			http.ServeFile(w, r, "../../workbench/assets/mobile.html")
		case "/mobile.css", "/mobile.js", "/mobile-sw.js", "/mobile-icon.png", "/manifest.webmanifest":
			http.ServeFile(w, r, "../../workbench/assets"+r.URL.Path)
		default:
			w.WriteHeader(404)
		}
	})
	open, closeLocal, err := g.localBrowser()
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocal()
	if os.Getenv("ORVIX_HUB_BROWSER") == "1" {
		link, err := open()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "node", "../../workbench/mobile/hub.browser.cjs", link, "tail")
		output, err := cmd.CombinedOutput()
		t.Log(string(output))
		if err != nil {
			t.Fatal(err)
		}
	}
	login, err := open()
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar, Timeout: 3 * time.Second, Transport: &http.Transport{}}
	base, _, _ := strings.Cut(login, "/start/")
	for _, tt := range []struct {
		url    string
		status int
	}{{base, 403}, {login, 200}, {login, 403}, {base, 200}} {
		res, err := cl.Get(tt.url)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tt.status || tt.status == 200 && !strings.Contains(string(b), "/h/server/") {
			t.Fatal(res.StatusCode)
		}
	}
}

func TestTailIPAccess(t *testing.T) {
	st := &ipnstate.Status{Self: &ipnstate.PeerStatus{}, TailscaleIPs: []netip.Addr{netip.MustParseAddr("fd7a:115c:a1e0::1"), netip.MustParseAddr("100.85.140.37")}}
	scheme, host := tailEndpoint(st)
	if scheme != "http" || host != "100.85.140.37:17838" || deviceTitle(host) != "100.85.140.37" {
		t.Fatal(scheme, host)
	}
	origin := scheme + "://" + host
	g := gateway{scheme: scheme, host: host, workspace: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != origin {
			t.Error("origin mismatch")
		}
		w.WriteHeader(204)
	})}
	for _, tc := range []struct {
		host, from string
		want       int
	}{{host, origin, 204}, {host, "https://" + host, 403}, {"bad.example", origin, 403}, {host, "", 403}} {
		req := httptest.NewRequest("POST", origin+"/h/server/remote/v1/commands", nil)
		req.Host = tc.host
		req.Header.Set("Origin", tc.from)
		w := httptest.NewRecorder()
		g.serve(w, req, origin, false)
		if w.Code != tc.want {
			t.Errorf("%+v: %d", tc, w.Code)
		}
	}
	st.Self.DNSName = "orvix.example.ts.net."
	if s, _ := tailEndpoint(st); s != "http" {
		t.Fatal("MagicDNS without certificate")
	}
	st.CertDomains = []string{"orvix.example.ts.net"}
	if s, h := tailEndpoint(st); s != "https" || h != "orvix.example.ts.net:17838" {
		t.Fatal(s, h)
	}
}
