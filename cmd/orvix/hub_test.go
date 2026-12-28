package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/pion/stun/v4"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"orvix/internal/connect"
)

func testHub(t *testing.T) (*hub, *httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	host := srv.Listener.Addr().String()
	cfg := serverConfig{Hub: true, Origin: "https://" + host, Host: host, ConfigDir: t.TempDir(), AssetsDir: t.TempDir(), DataDir: t.TempDir()}
	remote, err := newRemoteHTTPServer(cfg, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remote.Close)
	hash, err := bcrypt.GenerateFromPassword([]byte("test-only-login"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(hubConfig{User: "owner", Hash: hash})
	if err = writePrivateFileAtomic(accountPath(cfg.ConfigDir), b); err != nil {
		t.Fatal(err)
	}
	h, err := newHub(remote)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.StartTLS()
	t.Cleanup(srv.Close)
	client := srv.Client()
	client.Jar, _ = cookiejar.New(nil)
	client.Timeout = 7 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return h, srv, client
}

func TestHubLoginRelay(t *testing.T) {
	h, srv, cl := testHub(t)
	call := func(path string, form url.Values, want int) string {
		t.Helper()
		method := "GET"
		if form != nil {
			method = "POST"
		}
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		if form != nil {
			req.Header.Set("Origin", srv.URL)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s: %d want %d %v", path, res.StatusCode, want, err)
		}
		return string(body)
	}
	call("/h/server/remote/v1/bootstrap", nil, 401)
	call("/connect/login", url.Values{"user": {"owner"}, "password": {"wrong"}}, 401)
	call("/connect/login", url.Values{"user": {"owner"}, "password": {"test-only-login"}}, 303)
	savedRequest := httptest.NewRequest("GET", srv.URL+"/", nil)
	for _, cookie := range cl.Jar.Cookies(savedRequest.URL) {
		savedRequest.AddCookie(cookie)
	}
	checkRestored := func(want bool) {
		t.Helper()
		restored, err := newHub(h.remote)
		if err != nil {
			t.Fatal(err)
		}
		if (restored.session(savedRequest) != nil) != want {
			t.Fatalf("重载账号后的登录状态应为 %v", want)
		}
	}
	checkRestored(true)
	call("/h/server/remote/v1/bootstrap", nil, 404)
	call("/h/server/remote/v1/commands", url.Values{}, 404)
	if !strings.Contains(call("/", nil, 200), "还没有执行设备") {
		t.Fatal("认证服务器不应作为执行节点")
	}
	call("/h/server/remote/v1/pair", url.Values{}, 404)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cred, err := connect.Enroll(ctx, cl, srv.URL, connect.Account{User: "owner", Password: "test-only-login", Name: "Studio PC"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(h.remote.cfg.ConfigDir, "account.json"))
	if strings.Contains(string(raw), cred.Token) || strings.Contains(string(raw), "test-only-login") {
		t.Fatal("明文凭据")
	}
	if !strings.Contains(call("/", nil, 200), "离线") {
		t.Fatal("缺少离线设备")
	}
	history := strings.Repeat("sample chat record\n", 4096)
	ended := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		cred.Run(ctx, cl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Error("泄露登录凭据")
			}
			if r.URL.Path == "/remote/v1/history" {
				_, _ = io.WriteString(w, history)
				return
			}
			if r.URL.Path == "/remote/v1/events" {
				defer close(ended)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: []\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				return
			}
			w.Header().Set("Set-Cookie", "injected=x")
			_, _ = io.WriteString(w, r.URL.RequestURI())
		}), func(string) {})
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("主机未断开")
		}
	}()
	for deadline := time.Now().Add(5 * time.Second); ; {
		h.mu.Lock()
		online := h.online[cred.ID] != nil
		h.mu.Unlock()
		if online {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("主机未上线")
		}
		time.Sleep(20 * time.Millisecond)
	}
	prefix := "/h/" + cred.ID + "/remote/v1/"
	req, _ := http.NewRequest("GET", srv.URL+prefix+"history", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(z)
	z.Close()
	if err != nil || string(got) != history || len(compressed) >= len(history) {
		t.Fatal("history compression failed")
	}
	t.Logf("history fixture: %d -> %d bytes", len(history), len(compressed))
	stream, err := cl.Get(srv.URL + prefix + "events")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.StatusCode != 200 {
		t.Fatal(stream.Status)
	}
	if got := call(prefix+"usage?project=b", nil, 200); got != "/remote/v1/usage?project=b" {
		t.Fatal(got)
	}
	if got := call(prefix+"bootstrap?project=b", nil, 200); got != "/remote/v1/bootstrap?project=b" {
		t.Fatal(got)
	}
	call("/connect/remove", url.Values{"id": {cred.ID}}, 303)
	select {
	case <-ended:
	case <-time.After(4 * time.Second):
		t.Fatal("移除后事件流仍然活跃")
	}
	call(prefix+"bootstrap", nil, 404)
	call("/connect/logout", url.Values{}, 303)
	checkRestored(false)
	call("/h/server/remote/v1/bootstrap", nil, 401)
}

func TestHubBrowser(t *testing.T) {
	checkBrowser(t, false)
}
func TestHubPhonePeerBrowser(t *testing.T) {
	checkBrowser(t, true)
}
func checkBrowser(t *testing.T, rtc bool) {
	if os.Getenv("ORVIX_HUB_BROWSER") != "1" {
		t.Skip("browser preview")
	}
	h, srv, cl := testHub(t)
	root, err := os.OpenRoot("../../workbench/assets")
	if err != nil {
		t.Fatal(err)
	}
	h.remote.assetsRoot.Close()
	h.remote.assetsRoot = root
	h.remote.cfg.ProjectName = "orvix-workspace"
	cred, err := connect.Enroll(t.Context(), cl, srv.URL, connect.Account{User: "owner", Password: "test-only-login", Name: "Studio PC", Desktop: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var direct, fallback atomic.Bool
	const snapshot = "event: snapshot\ndata: [{\"id\":\"7\",\"project\":\"Orvix\",\"title\":\"继续检查登录页\",\"status\":\"已完成\",\"messages\":[]}]\n\n"
	lan := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != srv.URL {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", srv.URL)
		w.Header().Set("Access-Control-Allow-Headers", "Authorization")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/account/remote/v1/ping" {
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/account/probe" {
			writeJSON(w, 200, map[string]string{"proof": "probe"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer ephemeral" || r.URL.Path != "/account/remote/v1/events" {
			w.WriteHeader(403)
			return
		}
		direct.Store(true)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, snapshot)
		w.(http.Flusher).Flush()
		time.Sleep(180 * time.Millisecond)
	}))
	defer lan.Close()
	peers := connect.NewPeers()
	var commands atomic.Int32
	go cred.Run(ctx, cl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/catalog":
			io.WriteString(w, `{"Projects":[{"Name":"Orvix","Chats":[{"ID":"7","Title":"继续检查登录页","Status":"已完成"}]}]}`)
		case "/remote/v1/bootstrap":
			writeJSON(w, 200, map[string]any{"host": "Studio PC", "project": "Orvix", "canWrite": true, "allowWrite": true, "fileDownloads": true, "csrf": "demo"})
		case "/remote/v1/ping":
			time.Sleep(50 * time.Millisecond)
			w.WriteHeader(204)
		case "/remote/v1/route":
			if rtc {
				w.WriteHeader(204)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, `data: {"origin":"`+lan.URL+`","token":"ephemeral","proof":"probe"}`+"\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/remote/v1/rtc":
			if !rtc {
				w.WriteHeader(404)
				return
			}
			if commands.Load() > 0 {
				w.WriteHeader(503)
				return
			}
			signal, drop := context.WithCancel(r.Context())
			defer drop()
			peers.Serve(w, r.WithContext(signal), srv.URL, "demo", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/remote/v1/ping" {
					w.WriteHeader(204)
					return
				}
				if r.URL.Path == "/remote/v1/file" {
					var q struct{ Path string }
					if r.Method != "POST" || r.Header.Get("X-CSRF-Token") != "demo" || json.NewDecoder(r.Body).Decode(&q) != nil || q.Path != "demo.zip" {
						w.WriteHeader(400)
						return
					}
					w.Header().Set("Content-Type", "application/octet-stream")
					_, _ = w.Write([]byte{80, 75, 0, 255, 13, 10})
					return
				}
				if r.URL.Path == "/remote/v1/commands" {
					var q struct{ Text, RequestID, Action string }
					if json.NewDecoder(r.Body).Decode(&q) != nil || q.Text != "browser-test" || q.RequestID == "" || q.Action != "new" || r.Header.Get("X-CSRF-Token") != "demo" || r.Method != "POST" {
						w.WriteHeader(400)
						return
					}
					commands.Add(1)
					writeJSON(w, 200, map[string]string{"id": "created"})
					time.AfterFunc(350*time.Millisecond, drop)
					return
				}
				if r.URL.Path != "/remote/v1/events" {
					w.WriteHeader(404)
					return
				}
				direct.Store(true)
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "event: snapshot\ndata: [{\"id\":\"test\",\"title\":\"Direct\",\"status\":\"已完成\",\"messages\":[{\"role\":\"assistant\",\"text\":\"[项目包](demo.zip) 说明.md 报告.pdf 图片.png 表格.xlsx\"}]}]\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
		case "/remote/v1/events":
			if direct.Load() {
				fallback.Store(true)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if rtc {
				io.WriteString(w, "event: snapshot\ndata: []\n\n")
			} else {
				io.WriteString(w, snapshot)
			}
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			w.WriteHeader(404)
		}
	}), func(string) {})
	spki := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	cmd := exec.Command("node", "../../workbench/mobile/hub.browser.cjs", srv.URL, base64.StdEncoding.EncodeToString(spki[:]))
	if rtc {
		link, err := cred.PhoneInvite(ctx, cl, false)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Env = append(os.Environ(), "ORVIX_TEST_PHONE="+link)
	}
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
	if !direct.Load() || !fallback.Load() {
		t.Fatalf("直连 %v，回退 %v", direct.Load(), fallback.Load())
	}
	if rtc && commands.Load() != 1 {
		t.Fatalf("直连任务执行次数 %d", commands.Load())
	}
}

func TestHubSecondServer(t *testing.T) {
	h, srv, client := testHub(t)
	second := newRemoteTestEnv(t, true, nil)
	second.srv.cfg.Origin = srv.URL
	second.srv.cfg.Host = h.remote.cfg.Host
	second.srv.cfg.Linked = true
	second.srv.cfg.AccountFull = true
	second.engine.cfg = second.srv.cfg
	second.engine.fullDevice = "account"
	if err := os.WriteFile(filepath.Join(second.project.Dir, "report.txt"), []byte("linked file"), 0600); err != nil {
		t.Fatal(err)
	}
	cred, err := connect.Enroll(t.Context(), client, srv.URL, connect.Account{User: "owner", Password: "test-only-login", Name: "Linux 2"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cred)
	if err := writePrivateFileAtomic(filepath.Join(second.configDir, "link.json"), raw); err != nil {
		t.Fatal(err)
	}
	if err := second.srv.linkHost(client); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/connect/login", strings.NewReader("user=owner&password=test-only-login"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", srv.URL)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 303 {
		t.Fatal(res.Status)
	}
	path := srv.URL + "/h/" + cred.ID + "/remote/v1/"
	for deadline := time.Now().Add(4 * time.Second); ; {
		res, err := client.Get(path + "bootstrap")
		if err != nil {
			t.Fatal(err)
		}
		var boot struct {
			Host, CSRF                                                      string
			AllowWrite, AllowFull, FileDownloads, Changes, Respond, Approve bool
		}
		err = json.NewDecoder(res.Body).Decode(&boot)
		res.Body.Close()
		if res.StatusCode == 503 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if err != nil || boot.Host != "Linux 2" || !boot.AllowWrite || !boot.AllowFull || !boot.FileDownloads || !boot.Changes || !boot.Respond || !boot.Approve || boot.CSRF == "" {
			t.Fatalf("bootstrap %d %v", res.StatusCode, err)
		}
		for _, endpoint := range []string{"file", "text-file"} {
			fileReq, _ := http.NewRequest("POST", path+endpoint, strings.NewReader(`{"path":"report.txt"}`))
			fileReq.Header.Set("Content-Type", "application/json")
			fileReq.Header.Set("Origin", srv.URL)
			fileReq.Header.Set("X-CSRF-Token", boot.CSRF)
			resp, err := client.Do(fileReq)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || !strings.Contains(string(data), "linked file") {
				t.Fatal(endpoint, resp.Status)
			}
		}
		req, _ := http.NewRequest("POST", path+"commands", strings.NewReader(`{"requestId":"test-second","action":"new","text":"test"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", srv.URL)
		req.Header.Set("X-CSRF-Token", boot.CSRF)
		res, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatal(res.Status)
		}
		break
	}
	for deadline := time.Now().Add(time.Second); second.runner.CallCount() == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if second.runner.CallCount() != 1 {
		t.Fatal("未在选定主机执行任务")
	}
	if h.remote.engine != nil {
		t.Fatal("任务误发到主服务器")
	}
}

func TestHubRoleIsolation(t *testing.T) {
	h, _, _ := testHub(t)
	cfg := h.remote.cfg
	if p, err := cfg.normalize(); err != nil || p.Dir != "" || cfg.SocketPath != "" {
		t.Fatalf("unexpected workspace %v: %v", p, err)
	}
	if _, err := startDaemon(cfg, nil); err == nil {
		t.Fatal("hub accepted by worker runtime")
	}
	for _, change := range []func(*serverConfig){
		func(c *serverConfig) { c.CanWrite = true }, func(c *serverConfig) { c.ProjectDir = t.TempDir() }, func(c *serverConfig) { c.Linked = true }, func(c *serverConfig) { c.Tailscale = true },
	} {
		bad := cfg
		change(&bad)
		if _, err := bad.normalize(); err == nil {
			t.Fatal("conflicting hub flags accepted")
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port = ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out bytes.Buffer
	if err := runDaemon(ctx, cfg, nil, &out, io.Discard); err != nil || out.Len() == 0 {
		t.Fatalf("hub startup: %v", err)
	}
}

func TestSTUNLoopback(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	go serveSTUN(conn)
	cl, err := net.DialUDP("udp4", nil, conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	cl.SetDeadline(time.Now().Add(2 * time.Second))
	req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
	cl.Write([]byte("invalid"))
	if _, err := cl.Write(req.Raw); err != nil {
		t.Fatal(err)
	}
	var buf [512]byte
	n, err := cl.Read(buf[:])
	if err != nil {
		t.Fatal(err)
	}
	var res stun.Message
	var addr stun.XORMappedAddress
	if stun.Decode(buf[:n], &res) != nil || res.Type != stun.BindingSuccess || res.TransactionID != req.TransactionID || addr.GetFrom(&res) != nil || !addr.IP.IsLoopback() || addr.Port != cl.LocalAddr().(*net.UDPAddr).Port {
		t.Fatal("invalid STUN reply")
	}
}

func TestHubNoticeSession(t *testing.T) {
	h, srv, cl := testHub(t)
	var csrf string
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+"/connect/"+path, strings.NewReader(body))
		r.Header.Set("Origin", srv.URL)
		r.Header.Set("X-CSRF-Token", csrf)
		if path == "login" || path == "logout" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r.Header.Set("Content-Type", "application/json")
		}
		res, err := cl.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s got %d want %d", path, res.StatusCode, want)
		}
		b, _ := io.ReadAll(res.Body)
		return b
	}
	call("GET", "notifications", "", 401)
	call("POST", "login", "user=owner&password=test-only-login", 303)
	var info struct{ Key, CSRF string }
	if json.Unmarshal(call("GET", "notifications", "", 200), &info) != nil || info.Key == "" || info.CSRF == "" {
		t.Fatal("missing keys")
	}
	call("POST", "push", "{}", 403)
	csrf = info.CSRF
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"endpoint":"https://fcm.googleapis.com/fcm/send/test","keys":{"auth":"` + base64.RawURLEncoding.EncodeToString(make([]byte, 16)) + `","p256dh":"` + base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()) + `"}}`
	call("POST", "push", strings.Replace(body, "fcm.googleapis.com", "127.0.0.1", 1), 400)
	call("POST", "push", body, 204)
	check := func(active bool) {
		restored, err := newHub(h.remote)
		if err != nil {
			t.Fatal(err)
		}
		if (len(restored.account.Subscriptions) > 0) != active {
			t.Fatal("subscription persistence mismatch")
		}
		for _, s := range restored.sessions {
			if s.push.Active() != active {
				t.Fatal("incorrect subscription state")
			}
		}
	}
	check(true)
	call("POST", "unsubscribe", "{}", 204)
	check(false)
	call("POST", "push", body, 204)
	call("POST", "logout", "", 303)
	check(false)
}
