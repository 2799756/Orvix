package main

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"
	"orvix/internal/connect"
	"orvix/internal/handoff"
	"orvix/internal/notify"
)

const hubCookie = "__Host-orvix-login"

type hubHost struct {
	Desktop  bool
	ID, Name string
	Digest   [32]byte
}
type hubConfig struct {
	PushPublic, PushPrivate string
	Subscriptions           map[string]json.RawMessage
	User                    string
	Hash                    []byte
	Hosts                   map[string]hubHost
	Logins                  map[string]time.Time
}
type hubSession struct {
	push notify.Push
	context.Context
	cancel context.CancelFunc
	csrf   string
}
type hub struct {
	watchers map[*http.ClientConn]context.CancelFunc
	invites  map[string]phoneInvite
	remote   *remoteHTTPServer
	mu       sync.Mutex
	account  hubConfig
	sessions map[[32]byte]*hubSession
	online   map[string]*http.ClientConn
	reset    time.Time
	attempts int
}
type hubAccess struct{}

func accountPath(dir string) string { return filepath.Join(dir, "account.json") }
func cmdAccount(args []string, in io.Reader, out, stderr io.Writer) int {
	fs := flag.NewFlagSet("account", flag.ContinueOnError)
	fs.SetOutput(stderr)
	user := fs.String("user", "", "个人账号名称")
	dir := fs.String("config-dir", envString("ORVIX_CONFIG_DIR", ""), "配置目录")
	if fs.Parse(args) != nil || fs.NArg() != 0 || strings.TrimSpace(*user) == "" || len(*user) > 128 {
		return 2
	}
	if *dir == "" {
		var err error
		*dir, err = defaultConfigDir()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	path := accountPath(*dir)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "账号配置已存在或无法访问")
		return 1
	}
	raw, err := io.ReadAll(io.LimitReader(in, 128))
	password := strings.TrimRight(string(raw), "\r\n")
	if err != nil || len(password) < 12 || len(password) > 72 || strings.ContainsAny(password, "\r\n") {
		fmt.Fprintln(stderr, "请从标准输入提供 12 至 72 字节的单行密码")
		return 2
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err == nil {
		data, _ := json.Marshal(hubConfig{User: strings.TrimSpace(*user), Hash: hash})
		err = writePrivateFileAtomic(path, data)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(out, "个人账号已创建")
	return 0
}
func newHub(s *remoteHTTPServer) (*hub, error) {
	h := &hub{remote: s, sessions: make(map[[32]byte]*hubSession), online: make(map[string]*http.ClientConn)}
	ok, err := readPrivateJSON(accountPath(s.cfg.ConfigDir), &h.account)
	if err != nil {
		return nil, err
	}
	if !ok || h.account.User == "" {
		return nil, errors.New("请先用 orvix account --user 创建账号")
	}
	if _, err = bcrypt.Cost(h.account.Hash); err != nil {
		return nil, err
	}
	if h.account.Hosts == nil {
		h.account.Hosts = make(map[string]hubHost)
	}
	if h.account.Logins == nil {
		h.account.Logins = make(map[string]time.Time)
	}
	// A restored session may expire while the remaining entries are loading.
	h.mu.Lock()
	defer h.mu.Unlock()
	for key, until := range h.account.Logins {
		digest, err := hex.DecodeString(key)
		if err != nil || len(digest) != 32 || !time.Now().Before(until) {
			delete(h.account.Logins, key)
			delete(h.account.Subscriptions, key)
			continue
		}
		if err := h.addSessionLocked([32]byte(digest), until); err != nil {
			return nil, err
		}
	}
	return h, nil
}

func (h *hub) addSessionLocked(digest [32]byte, until time.Time) error {
	csrf, err := randomOpaqueToken()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(h.remote.shutdownCtx, until)
	h.sessions[digest] = &hubSession{Context: ctx, cancel: cancel, csrf: csrf}
	key := hex.EncodeToString(digest[:])
	h.account.Logins[key] = until
	h.restoreNotice(key, h.sessions[digest])
	context.AfterFunc(ctx, func() {
		h.mu.Lock()
		delete(h.sessions, digest)
		delete(h.account.Subscriptions, key)
		h.syncNoticesLocked()
		delete(h.account.Logins, key)
		h.mu.Unlock()
	})
	return nil
}

func (h *hub) saveLocked() error {
	data, err := json.Marshal(h.account)
	if err != nil {
		return err
	}
	return writePrivateFileAtomic(accountPath(h.remote.cfg.ConfigDir), data)
}

func (h *hub) login(w http.ResponseWriter, r *http.Request, register bool) {
	var q connect.Account
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if register {
		if !isJSONContentType(r) || json.NewDecoder(r.Body).Decode(&q) != nil || strings.TrimSpace(q.Name) == "" || len(q.Name) > 100 {
			w.WriteHeader(400)
			return
		}
	} else {
		if r.ParseForm() != nil {
			w.WriteHeader(400)
			return
		}
		q.User, q.Password = r.PostForm.Get("user"), r.PostForm.Get("password")
	}
	h.mu.Lock()
	if time.Now().After(h.reset) {
		h.reset = time.Now().Add(time.Minute)
		h.attempts = 0
	}
	h.attempts++
	limited := h.attempts > 10
	h.mu.Unlock()
	if limited {
		http.Error(w, "登录尝试过多，请稍后再试", 429)
		return
	}
	if len(q.Password) > 72 || bcrypt.CompareHashAndPassword(h.account.Hash, []byte(q.Password)) != nil || q.User != h.account.User {
		if register {
			w.WriteHeader(401)
		} else {
			h.page(w, r, 401, false, "账号或密码错误")
		}
		return
	}
	token, err := randomOpaqueToken()
	if err != nil {
		w.WriteHeader(500)
		return
	}
	digest := sha256.Sum256([]byte(token))
	h.mu.Lock()
	defer h.mu.Unlock()
	if register {
		if len(h.account.Hosts) >= 32 {
			w.WriteHeader(409)
			return
		}
		var raw [16]byte
		rand.Read(raw[:])
		id := hex.EncodeToString(raw[:])
		h.account.Hosts[id] = hubHost{ID: id, Name: q.Name, Digest: digest, Desktop: q.Desktop}
		if h.saveLocked() != nil {
			delete(h.account.Hosts, id)
			w.WriteHeader(500)
			return
		}
		writeJSON(w, 200, connect.Credential{ID: id, Token: token})
		return
	}
	h.finishLoginLocked(w, r, token)
}
func (h *hub) finishLoginLocked(w http.ResponseWriter, r *http.Request, token string) {
	digest := sha256.Sum256([]byte(token))
	if len(h.sessions) >= 64 {
		w.WriteHeader(429)
		return
	}
	if h.addSessionLocked(digest, time.Now().Add(remoteSessionMaxTTL)) != nil {
		w.WriteHeader(500)
		return
	}
	if h.saveLocked() != nil {
		h.sessions[digest].cancel()
		w.WriteHeader(500)
		return
	}
	setLoginCookie(w, token, int(remoteSessionMaxTTL/time.Second))
	http.Redirect(w, r, h.destinationLocked(r), 303)
}

// Preserve a desktop selection across browser login. Only registered device
// IDs can be used as destinations, never caller-provided redirect URLs.
func (h *hub) destinationLocked(r *http.Request) string {
	id := r.FormValue("device")
	if _, ok := h.account.Hosts[id]; !ok || id == "" {
		return "/"
	}
	args := url.Values{"project": {r.FormValue("project")}, "session": {r.FormValue("session")}}
	return "/h/" + id + "/#" + args.Encode()
}
func setLoginCookie(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: hubCookie, Value: token, Path: "/", Secure: true, HttpOnly: true, MaxAge: age, SameSite: http.SameSiteStrictMode})
}
func (h *hub) session(r *http.Request) *hubSession {
	cookie, err := r.Cookie(hubCookie)
	if err != nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[sha256.Sum256([]byte(cookie.Value))]
	if s != nil && s.Err() == nil {
		return s
	}
	return nil
}

func (h *hub) deviceRequest(w http.ResponseWriter, r *http.Request) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		w.WriteHeader(401)
		return
	}
	digest := sha256.Sum256([]byte(raw))
	h.mu.Lock()
	var id string
	for _, v := range h.account.Hosts {
		if subtle.ConstantTimeCompare(v.Digest[:], digest[:]) == 1 {
			id = v.ID
		}
	}
	h.mu.Unlock()
	if id == "" {
		w.WriteHeader(401)
		return
	}
	if r.URL.Path == "/connect/devices" || r.URL.Path == "/connect/catalog" || r.URL.Path == "/connect/handoff" {
		h.mu.Lock()
		desktop := h.account.Hosts[id].Desktop
		h.mu.Unlock()
		if !desktop {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/connect/catalog":
			writeJSON(w, 200, h.catalog(r.Context()))
		case "/connect/handoff":
			h.transfer(w, r)
		default:
			writeJSON(w, 200, h.devices())
		}
		return
	}
	if r.Method == "POST" {
		if r.URL.Path == "/connect/invite" {
			h.invitePhone(w, r, id)
			return
		}
		w.WriteHeader(h.forgetHost(id))
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionNoContextTakeover, CompressionThreshold: 1024})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(h.remote.shutdownCtx)
	defer cancel()
	cc, err := connect.Attach(ctx, ws)
	if err != nil {
		return
	}
	defer cc.Close()
	cc.SetStateHook(func(c *http.ClientConn) {
		if c.Err() != nil {
			cancel()
		}
	})
	h.mu.Lock()
	if _, ok := h.account.Hosts[id]; !ok {
		h.mu.Unlock()
		return
	}
	previous := h.online[id]
	h.online[id] = cc
	h.syncNoticesLocked()
	h.mu.Unlock()
	if previous != nil {
		previous.Close()
	}
	<-ctx.Done()
	h.mu.Lock()
	if h.online[id] == cc {
		delete(h.online, id)
		h.syncNoticesLocked()
	}
	h.mu.Unlock()
}
func (h *hub) remove(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if r.ParseForm() != nil {
		w.WriteHeader(400)
		return
	}
	if status := h.forgetHost(r.PostForm.Get("id")); status != 204 {
		w.WriteHeader(status)
		return
	}
	http.Redirect(w, r, "/", 303)
}
func (h *hub) forgetHost(id string) int {
	h.mu.Lock()
	v, ok := h.account.Hosts[id]
	if !ok {
		h.mu.Unlock()
		return 404
	}
	delete(h.account.Hosts, id)
	delete(h.invites, id)
	if h.saveLocked() != nil {
		h.account.Hosts[id] = v
		h.mu.Unlock()
		return 500
	}
	cc := h.online[id]
	delete(h.online, id)
	h.syncNoticesLocked()
	h.mu.Unlock()
	if cc != nil {
		cc.Close()
	}
	return 204
}

//go:embed hub.html
var hubHTML string
var hubPage = template.Must(template.New("account").Parse(hubHTML))

type hostRow struct {
	ID, Name       string
	Online, Worker bool
}

func (h *hub) devices() []hostRow {
	rows := []hostRow{}
	h.mu.Lock()
	for id, v := range h.account.Hosts {
		rows = append(rows, hostRow{id, v.Name, h.online[id] != nil, !v.Desktop})
	}
	h.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}
func (h *hub) page(w http.ResponseWriter, r *http.Request, status int, logged bool, message string) {
	var rows []handoff.Host
	if logged {
		rows = h.catalog(r.Context())
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = hubPage.Execute(w, struct {
		Logged                   bool
		User, Error              string
		Hosts                    []handoff.Host
		Device, Project, Session string
	}{logged, h.account.User, message, rows, r.FormValue("device"), r.FormValue("project"), r.FormValue("session")})
}
func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	cfg := h.remote.cfg
	origins := r.Header.Values("Origin")
	if proto := r.Header.Values("X-Forwarded-Proto"); len(proto) > 1 || len(proto) == 1 && !strings.EqualFold(proto[0], "https") {
		w.WriteHeader(403)
		return
	}
	if r.Host != cfg.Host || len(origins) > 1 || len(origins) == 1 && origins[0] != cfg.Origin || r.Method == "POST" && len(origins) != 1 || r.Method != "GET" && r.Method != "POST" {
		w.WriteHeader(403)
		return
	}
	path := r.URL.Path
	switch r.Method + " " + path {
	case "POST /connect/login":
		h.login(w, r, false)
		return
	case "POST /connect/register":
		h.login(w, r, true)
		return
	case "GET /connect/phone", "POST /connect/phone":
		h.phone(w, r)
		return
	case "GET /connect/catalog", "POST /connect/handoff", "GET /connect/devices", "GET /connect/tunnel", "POST /connect/unregister", "POST /connect/invite":
		h.deviceRequest(w, r)
		return
	}
	if _, ok := mobileAssetsAllowlist[path]; ok && path != "/" && path != "/mobile.html" && r.Method == "GET" {
		h.remote.ServeHTTP(w, r)
		return
	}
	s := h.session(r)
	if path == "/" && r.Method == "GET" {
		if s != nil && r.URL.Query().Has("device") {
			h.mu.Lock()
			dest := h.destinationLocked(r)
			h.mu.Unlock()
			http.Redirect(w, r, dest, 303)
			return
		}
		h.page(w, r, 200, s != nil, "")
		return
	}
	if s == nil {
		if strings.HasSuffix(path, "/") && r.Method == "GET" {
			http.Redirect(w, r, "/", 303)
		} else {
			w.WriteHeader(401)
		}
		return
	}
	switch r.Method + " " + path {
	case "GET /connect/notifications", "POST /connect/push", "POST /connect/unsubscribe":
		h.notifications(w, r, s)
		return
	case "POST /connect/logout":
		cookie, _ := r.Cookie(hubCookie)
		digest := sha256.Sum256([]byte(cookie.Value))
		h.mu.Lock()
		delete(h.account.Logins, hex.EncodeToString(digest[:]))
		delete(h.account.Subscriptions, hex.EncodeToString(digest[:]))
		s.push.Clear()
		h.syncNoticesLocked()
		err := h.saveLocked()
		h.mu.Unlock()
		s.cancel()
		setLoginCookie(w, "", -1)
		if err != nil {
			http.Error(w, "已退出，无法保存注销状态，请检查服务器磁盘", 500)
			return
		}
		http.Redirect(w, r, "/", 303)
		return
	case "POST /connect/remove":
		h.remove(w, r)
		return
	}
	id, tail, found := strings.Cut(strings.TrimPrefix(path, "/h/"), "/")
	if !strings.HasPrefix(path, "/h/") || !found {
		w.WriteHeader(404)
		return
	}
	h.mu.Lock()
	_, known := h.account.Hosts[id]
	cc := h.online[id]
	h.mu.Unlock()
	if !known || id == "server" {
		w.WriteHeader(404)
		return
	}
	if tail == "" && r.Method == "GET" {
		req := r.Clone(r.Context())
		req.URL.Path = "/"
		h.remote.ServeHTTP(w, req)
		return
	}
	if !strings.HasPrefix(tail, "remote/v1/") || tail == "remote/v1/pair" || tail == "remote/v1/logout" || tail == "remote/v1/push" || tail == "remote/v1/unsubscribe" {
		w.WriteHeader(404)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(s, cancel)
	defer stop()
	req := r.Clone(ctx)
	req.URL.Path = "/" + tail
	req.URL.RawPath = ""
	req.RequestURI = ""
	req.Header = make(http.Header)
	for _, k := range []string{"Content-Type", "X-CSRF-Token", "Last-Event-ID"} {
		if v := r.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	if cfg.STUN {
		req.Header.Set("X-Orvix-STUN", "1")
	}
	if tail == "remote/v1/bootstrap" {
		w.Header().Set("X-Orvix-Hub", "1")
		if cfg.STUN {
			w.Header().Set("X-Orvix-STUN", "1")
		}
	}
	req.Header.Set("Origin", cfg.Origin)
	req.Body = http.MaxBytesReader(w, r.Body, 17<<20)
	if cc == nil {
		w.WriteHeader(503)
		return
	}
	req.URL.Scheme, req.URL.Host = "http", "orvix"
	res, err := cc.RoundTrip(req)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer res.Body.Close()
	// Never relay HTML, Set-Cookie, redirects or other host-controlled headers on the account origin.
	sse := (tail == "remote/v1/events" || tail == "remote/v1/route" || tail == "remote/v1/rtc") && res.StatusCode == 200
	if sse {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
	} else if tail == "remote/v1/file" && res.StatusCode == 200 {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	var writer io.Writer = w
	var zip *gzip.Writer
	if res.StatusCode == 200 && (tail == "remote/v1/history" || tail == "remote/v1/changes" || tail == "remote/v1/service-log" || tail == "remote/v1/events") {
		w.Header().Add("Vary", "Accept-Encoding")
		for _, item := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
			if strings.TrimSpace(item) == "gzip" {
				w.Header().Set("Content-Encoding", "gzip")
				zip, _ = gzip.NewWriterLevel(w, gzip.BestSpeed)
				defer zip.Close()
				writer = zip
				break
			}
		}
	}
	w.WriteHeader(res.StatusCode)
	if !sse {
		_, _ = io.Copy(writer, res.Body)
		return
	}
	ctrl := http.NewResponseController(w)
	buf := make([]byte, 16384)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			_ = ctrl.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, e := writer.Write(buf[:n]); e != nil || zip != nil && zip.Flush() != nil || ctrl.Flush() != nil {
				return
			}
			_ = ctrl.SetWriteDeadline(time.Time{})
		}
		if err != nil {
			return
		}
	}
}

// A linked server only accepts workspace requests from its outbound authenticated tunnel.
func (s *remoteHTTPServer) linkHost(client *http.Client) error {
	var cred connect.Credential
	ok, err := readPrivateJSON(filepath.Join(s.cfg.ConfigDir, "link.json"), &cred)
	if err != nil {
		return err
	}
	if !ok || cred.Origin != s.cfg.Origin || len(cred.Token) < 32 {
		return errors.New("账号服务器地址或设备凭据无效")
	}
	csrf, err := randomOpaqueToken()
	if err != nil {
		return err
	}
	session := &hubSession{Context: s.shutdownCtx, csrf: csrf}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/remote/v1/route", "/remote/v1/ping":
			w.WriteHeader(204)
			return
		case "/remote/v1/bootstrap", "/remote/v1/events", "/remote/v1/history", "/remote/v1/usage", "/remote/v1/commands",
			"/remote/v1/changes", "/remote/v1/file", "/remote/v1/text-file", "/remote/v1/services", "/remote/v1/service-log":
		default:
			if !strings.HasPrefix(r.URL.Path, "/remote/v1/operations/") {
				w.WriteHeader(404)
				return
			}
		}
		r.Host = s.cfg.Host
		s.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hubAccess{}, session)))
	})
	s.displayName = cred.Name
	peers := connect.NewPeers()
	go cred.Run(s.shutdownCtx, client, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/catalog" && r.Method == "GET" {
			writeJSON(w, 200, s.engine.catalog())
			return
		}
		if r.URL.Path == "/internal/handoff" && r.Method == "POST" {
			s.engine.handoffHTTP(w, r)
			return
		}
		if r.URL.Path == "/internal/notices" && r.Method == "GET" {
			ch, unsub := s.engine.Subscribe()
			defer unsub()
			notify.Stream(w, r, ch, func() []notify.State {
				var states []notify.State
				for _, row := range s.engine.SessionViews("") {
					states = append(states, notify.State{ID: row.ID, Status: row.Status})
				}
				return states
			})
			return
		}
		if r.URL.Path == "/remote/v1/rtc" {
			peers.Serve(w, r, s.cfg.Origin, csrf, handler)
			return
		}
		handler.ServeHTTP(w, r)
	}), func(status string) { s.audit.Log("account", s.cfg.ProjectName, "link", "", status, "") })
	return nil
}
