// Package tailnet exposes an Orvix workspace only to its Tailscale owner.
package tailnet

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
)

const port = "17838"

type State struct {
	Status string `json:"status"`
	Origin string `json:"origin,omitempty"`
	Login  string `json:"login,omitempty"`
}

func personal(p *ipnstate.PeerStatus, owner tailcfg.UserID) bool {
	return owner != 0 && p != nil && p.UserID == owner && !p.IsTagged() && !p.ShareeNode && p.AltSharerUserID == 0
}

func authorized(who *apitype.WhoIsResponse, owner tailcfg.UserID) bool {
	return owner != 0 && who != nil && who.Node != nil && who.Node.User == owner && len(who.Node.Tags) == 0 && who.Node.Sharer == 0 && who.UserProfile != nil && who.UserProfile.ID == owner
}

func checkOwner(dir string, id tailcfg.UserID) error {
	path := filepath.Join(dir, "owner")
	value := strconv.FormatInt(int64(id), 10)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return os.WriteFile(path, []byte(value), 0600)
	}
	if err != nil || string(data) != value {
		return errors.New("Tailscale 身份已变更，请核对原登录账号")
	}
	return nil
}

func tailIP(ips []netip.Addr) string {
	var fallback string
	for _, ip := range ips {
		if !ip.IsValid() || ip.IsUnspecified() {
			continue
		}
		if ip.Is4() {
			return net.JoinHostPort(ip.String(), port)
		}
		fallback = net.JoinHostPort(ip.String(), port)
	}
	return fallback
}

// Keep HTTPS for networks with certificates enabled. Otherwise the transport
// is encrypted by tsnet and the peer identity is verified on each request.
func tailEndpoint(st *ipnstate.Status) (string, string) {
	name := strings.TrimSuffix(st.Self.DNSName, ".")
	if strings.HasSuffix(name, ".ts.net") && slices.Contains(st.CertDomains, name) {
		return "https", net.JoinHostPort(name, port)
	}
	return "http", tailIP(st.TailscaleIPs)
}

func Run(ctx context.Context, dir string, workspace http.Handler, update func(State), browser func(func() (string, error))) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建 Tailscale 状态目录")
	}
	state := State{Status: "正在连接"}
	update(state)
	silent := func(string, ...any) {}
	embedded := &tsnet.Server{Dir: dir, Hostname: "orvix", UserLogf: silent, Logf: silent}
	lc, err := embedded.LocalClient()
	if err != nil {
		return errors.New("内置 Tailscale 启动失败")
	}
	defer embedded.Close()
	var st *ipnstate.Status
	for {
		var err error
		st, err = lc.StatusWithoutPeers(ctx)
		if err != nil {
			return errors.New("无法读取内置 Tailscale 节点状态，请重试")
		}
		if st.BackendState == "Running" && st.Self != nil {
			break
		}
		state.Login = ""
		state.Status = "等待 Tailscale 连接"
		if strings.HasPrefix(st.AuthURL, "https://login.tailscale.com/") {
			state.Login = st.AuthURL
			state.Status = "等待登录授权"
		}
		update(state)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(3 * time.Second):
		}
	}
	self := st.Self
	if !personal(self, self.UserID) {
		return errors.New("请使用未添加标签的个人 Tailscale 设备")
	}
	hostname := strings.TrimSuffix(self.DNSName, ".")
	scheme, host := tailEndpoint(st)
	if host == "" {
		return errors.New("未获取到 Tailscale 私网地址")
	}
	origin := scheme + "://" + host
	if err := checkOwner(dir, self.UserID); err != nil {
		return err
	}
	state.Login = ""
	if scheme == "https" {
		state.Status = "正在准备 HTTPS 证书"
		update(state)
		certCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		cert, key, err := lc.CertPair(certCtx, hostname)
		cancel()
		if err != nil {
			return errors.New("内置节点未能获取 HTTPS 证书，请检查 Tailscale 的 MagicDNS 和证书设置")
		}
		if _, err = tls.X509KeyPair(cert, key); err != nil {
			return errors.New("Tailscale HTTPS 证书无效")
		}
	}
	var listeners []net.Listener
	for _, ip := range st.TailscaleIPs {
		if !ip.IsValid() || ip.IsUnspecified() {
			continue
		}
		addr := net.JoinHostPort(ip.String(), port)
		if scheme == "http" && addr != host {
			continue
		}
		ln, err := embedded.Listen("tcp", addr)
		if err == nil {
			listeners = append(listeners, ln)
			defer ln.Close()
		}
	}
	if len(listeners) == 0 {
		return errors.New("无法监听 Tailscale 私网地址，请检查 17838 端口")
	}
	g := &gateway{client: lc, owner: self.UserID, host: host, scheme: scheme, workspace: workspace, dial: embedded.Dial}
	srv := server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, err := lc.WhoIs(r.Context(), r.RemoteAddr)
		if err != nil || !authorized(who, self.UserID) {
			w.WriteHeader(403)
			return
		}
		g.serve(w, r, origin, false)
	}))
	defer srv.Close()
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hi.ServerName != hostname {
			return nil, errors.New("无效的 Tailscale 主机名")
		}
		return lc.GetCertificate(hi)
	}}
	done := make(chan error, len(listeners))
	for _, ln := range listeners {
		go func() {
			if scheme == "https" {
				ln = tls.NewListener(ln, cfg)
			}
			done <- srv.Serve(ln)
		}()
	}
	state.Login = ""
	state.Origin = origin
	state.Status = "在线"
	if browser != nil {
		open, closeLocal, err := g.localBrowser()
		if err != nil {
			return err
		}
		defer closeLocal()
		browser(open)

	}
	update(state)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return errors.New("Tailscale 私网监听已停止")
		case <-time.After(30 * time.Second):
			now, err := lc.StatusWithoutPeers(ctx)
			if err != nil || now.BackendState != "Running" || !personal(now.Self, self.UserID) || now.Self.ID != self.ID || now.Self.DNSName != self.DNSName || !slices.Equal(now.TailscaleIPs, st.TailscaleIPs) {
				return errors.New("Tailscale 已断开或切换身份，请重新连接")
			}
		}
	}
}

func server(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second, ReadTimeout: 45 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
}
