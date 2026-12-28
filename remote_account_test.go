package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"orvix/internal/connect"
)

func TestRemoteAccountDirect(t *testing.T) {
	d, dir, _ := remoteServiceFixture(t)
	d.latest.State = workspaceState{dirs: map[string]string{"p": dir}, Projects: []workspaceProject{{ID: "p", Name: "Orvix"}}}
	e, err := prepareAccount(d, "https://hub.example", []string{"p"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cred := connect.Credential{Origin: e.origin, Name: "PC", Token: remoteToken()}
	e.device = sha256.Sum256([]byte(cred.Token))
	e.access, e.cancel = context.WithCancel(ctx)
	e.csrf = remoteToken()
	a := &desktopAccount{savedAccount: savedAccount{Credential: cred}, endpoint: e, cancel: cancel, leases: map[string]directLease{}, proof: remoteToken()}
	d.remote.account = a
	local := &remoteEndpoint{d: d, mode: "lan", origin: "https://192.168.1.2:17836", host: "192.168.1.2:17836"}
	d.remote.current = local
	srv := httptest.NewServer(a)
	defer srv.Close()
	c := srv.Client()
	c.Timeout = 4 * time.Second
	req, _ := http.NewRequest("GET", srv.URL+"/remote/v1/bootstrap", nil)
	req.Header.Set("Origin", e.origin)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Contains(b, []byte(e.csrf)) || bytes.Contains(b, []byte(cred.Token)) {
		t.Fatal("账号连接失败", res.Status)
	}
	lease, err := c.Get(srv.URL + "/remote/v1/route")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Body.Close()
	line, err := bufio.NewReader(lease.Body).ReadString('\n')
	var offer struct{ Token, Proof, Origin string }
	if err != nil || json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &offer) != nil || offer.Proof != a.proof || offer.Origin != local.origin || offer.Token == "" {
		t.Fatal("直连协商失败", err)
	}
	check := func(origin, token, path string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", local.origin+"/account/"+path, nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		local.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("direct %s %d want %d", path, w.Code, want)
		}
	}
	check(e.origin, offer.Token, "remote/v1/bootstrap", 200)
	check(e.origin, "bad", "remote/v1/bootstrap", 401)
	check("https://other.example", offer.Token, "remote/v1/bootstrap", 403)
	check(e.origin, offer.Token, "remote/v1/logout", 404)
	check(e.origin, offer.Token, "api/command", 404)
	lease.Body.Close()
	for deadline := time.Now().Add(time.Second); ; {
		d.remote.mu.Lock()
		n := len(a.leases)
		d.remote.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("未释放直连凭据")
		}
		time.Sleep(5 * time.Millisecond)
	}
	check(e.origin, offer.Token, "remote/v1/bootstrap", 401)
}

func TestRemoteInstallPreservesExistingWorkspace(t *testing.T) {
	git, err := exec.LookPath("git.exe")
	if err != nil {
		t.Skip("Git for Windows unavailable")
	}
	bash := filepath.Join(filepath.Dir(git), "..", "bin", "bash.exe")
	if _, err := os.Stat(bash); err != nil {
		t.Skip("Git Bash unavailable")
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "projects", "orvix-workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	script, err := remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	const setup = `export HOME="$PWD"
uname() { echo Linux; }
id() { echo 1000; }
systemctl() { return 0; }
`
	cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", setup+strings.ReplaceAll(string(script), "\r\n", "\n"))
	cmd.Dir = home
	if out, err := cmd.CombinedOutput(); err == nil || strings.TrimSpace(string(out)) != "workspace-exists" {
		t.Fatalf("安装脚本未拒绝已有目录: %s %v", out, err)
	}
}

func TestRemoteInstallArchive(t *testing.T) {
	q := accountRequest{Origin: "https://orvix.example:8443", SSH: "user@server", Port: 22, User: "demo", Password: "temporary-password"}
	for _, bad := range []accountRequest{
		{Join: true, AutoHTTPS: true}, {Join: true, STUN: true}, {Join: true, Tailscale: true}, {Tailscale: true, STUN: true},
	} {
		bad.SSH, bad.Port, bad.Origin, bad.User, bad.Password = q.SSH, q.Port, "https://orvix.example", q.User, q.Password
		if _, err := bad.installArgs(); err == nil {
			t.Fatal("accepted incompatible roles")
		}
	}
	unit, err := remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/orvix-worker.service")
	if err != nil || !bytes.Contains(unit, []byte("serve --linked --project-dir")) || !bytes.Contains(unit, []byte("--can-write")) || bytes.Contains(unit, []byte("--hub")) {
		t.Fatal("invalid worker flags")
	}
	for _, host := range []string{"-oProxyCommand=x", "user@server;echo", "user@server\n", "host id", "@host"} {
		bad := q
		bad.SSH = host
		if _, err := bad.installArgs(); err == nil {
			t.Fatal(host)
		}
	}
	if _, err := q.installArgs(); err != nil {
		t.Fatal(err)
	}
	if _, err := remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/arm64.gz"); err != nil {
		t.Skip("Linux bundle not built")
	}
	buf, err := q.archive(t.Context(), "arm64")
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(buf)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil || h.Mode != 0600 || bytes.Contains(b, []byte(q.Password)) {
			t.Fatal("安装包内容异常", h.Name)
		}
		files[h.Name] = b
	}
	var account struct {
		User string
		Hash []byte
	}
	if json.Unmarshal(files["config/account.json"], &account) != nil || account.User != q.User || bcrypt.CompareHashAndPassword(account.Hash, []byte(q.Password)) != nil {
		t.Fatal("账号配置不匹配")
	}
	if bytes.Contains(files["orvix-hub.service"], []byte("--project-dir")) || bytes.Contains(files["orvix-hub.service"], []byte("--can-write")) || !bytes.Contains(files["orvix-hub.service"], []byte("serve --hub ")) || len(files["assets/mobile.js"]) == 0 || len(files["orvix.gz"]) == 0 {
		t.Fatal("安装包不完整")
	}
}

func TestRemoteTailInstall(t *testing.T) {
	q := accountRequest{Tailscale: true, AccountFull: true, SSH: "user@server", Port: 22}
	if _, err := q.installArgs(); err != nil {
		t.Fatal(err)
	}
	if _, err := remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/arm64.gz"); err != nil {
		t.Skip("Linux bundle not built")
	}
	buf, err := q.archive(t.Context(), "arm64")
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(buf)
	found, authorized := false, false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(h.Name, "config/") {
			t.Fatalf("unexpected account data %s", h.Name)
		}
		if h.Name == "settings.env" {
			settings, err := io.ReadAll(tr)
			authorized = err == nil && bytes.Contains(settings, []byte("ORVIX_ACCOUNT_FULL=true\n")) && bytes.Contains(settings, []byte("ORVIX_SUBPROJECTS=true\n"))
		}
		if h.Name == "orvix-worker.service" {
			unit, err := io.ReadAll(tr)
			if err != nil || !bytes.Contains(unit, []byte("serve --tailscale ")) || bytes.Contains(unit, []byte("--hub ")) {
				t.Fatal("unexpected service mode")
			}
			found = true
		}
	}
	if !found || !authorized {
		t.Fatal("missing systemd unit or account grant")
	}
}
