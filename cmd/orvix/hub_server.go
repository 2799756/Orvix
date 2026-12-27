package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/pion/stun/v4"
	"golang.org/x/crypto/acme/autocert"
)

// The identity service owns no workspace, runner, task history or admin socket.
func runHub(ctx context.Context, cfg serverConfig, out io.Writer) error {
	if _, err := cfg.normalize(); err != nil {
		return err
	}
	if err := ensurePrivateDir(cfg.ConfigDir); err != nil {
		return err
	}
	if err := ensurePrivateDir(cfg.DataDir); err != nil {
		return err
	}
	lock, err := acquireInstanceLock(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Release()
	assets, err := newRemoteHTTPServer(cfg, nil, nil, nil)
	if err != nil {
		return err
	}
	defer assets.Close()
	h, err := newHub(assets)
	if err != nil {
		return err
	}
	srv := assets.newHTTPServer()
	srv.Handler = h
	ln, err := assets.listenLoopback()
	if err != nil {
		return err
	}
	defer ln.Close()
	if cfg.AutoHTTPS {
		u, _ := url.Parse(cfg.Origin)
		if u.Port() != "" || net.ParseIP(u.Hostname()) != nil || !strings.Contains(u.Hostname(), ".") {
			return errors.New("自动 HTTPS 需要使用独立域名及默认 443 端口")
		}
		manager := &autocert.Manager{Prompt: autocert.AcceptTOS, HostPolicy: autocert.HostWhitelist(u.Hostname()), Cache: autocert.DirCache(filepath.Join(cfg.ConfigDir, "certificates"))}
		srv.TLSConfig = manager.TLSConfig()
		srv.TLSConfig.MinVersion = tls.VersionTLS12
	}
	if cfg.STUN {
		udp, err := net.ListenUDP("udp", &net.UDPAddr{Port: 3478})
		if err != nil {
			return fmt.Errorf("启动 STUN 失败：%w", err)
		}
		defer udp.Close()
		go serveSTUN(udp)
	}
	done := make(chan error, 1)
	go func() {
		if cfg.AutoHTTPS {
			done <- srv.ServeTLS(ln, "", "")
		} else {
			done <- srv.Serve(ln)
		}
	}()
	defer srv.Close()
	sdNotify("READY=1")
	fmt.Fprintln(out, "Orvix 认证与中转服务已启动", cfg.Origin)
	select {
	case <-ctx.Done():
		sdNotify("STOPPING=1")
		return nil
	case err := <-done:
		return err
	}
}

// Only respond to binding requests, with the observed address of their sender.
// Limit both aggregate traffic and the per-address rate without retaining IPs.
func serveSTUN(conn *net.UDPConn) {
	var buf [1501]byte
	counts := map[string]int{}
	reset := time.Now().Add(time.Second)
	total := 0
	for {
		n, src, err := conn.ReadFromUDP(buf[:])
		if err != nil {
			return
		}
		if n < 20 || n > 1500 || !stun.IsMessage(buf[:n]) {
			continue
		}
		if now := time.Now(); now.After(reset) {
			clear(counts)
			total = 0
			reset = now.Add(time.Second)
		}
		key := src.IP.String()
		if total >= 256 || counts[key] >= 24 {
			continue
		}
		counts[key]++
		total++
		var req stun.Message
		if stun.Decode(buf[:n], &req) != nil || req.Type != stun.BindingRequest {
			continue
		}
		res, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess, &stun.XORMappedAddress{IP: src.IP, Port: src.Port}, stun.Fingerprint)
		if err == nil {
			_, _ = conn.WriteToUDP(res.Raw, src)
		}
	}
}
