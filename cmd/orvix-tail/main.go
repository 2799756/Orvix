// 独立承载 Tailscale，控制消息只走父进程的匿名管道。
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"

	"orvix/internal/tailbridge"
	"orvix/internal/tailnet"
)

func main() {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	var output sync.Mutex
	send := func(ev tailbridge.Event) error {
		output.Lock()
		defer output.Unlock()
		return out.Encode(ev)
	}
	var cfg tailbridge.Config
	if in.Decode(&cfg) != nil || cfg.Token == "" || !strings.HasPrefix(cfg.Address, "127.0.0.1:") {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	target := &url.URL{Scheme: "http", Host: cfg.Address}
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(target)
		p.Out.Header.Set(tailbridge.Header, cfg.Token)
	}, Transport: &http.Transport{DisableCompression: true}, FlushInterval: -1}
	var mu sync.Mutex
	var open func() (string, error)
	go func() {
		defer cancel()
		for {
			var action string
			if in.Decode(&action) != nil || action != "open" {
				return
			}
			mu.Lock()
			f := open
			mu.Unlock()
			if f == nil {
				return
			}
			link, err := f()
			if err != nil || send(tailbridge.Event{URL: link}) != nil {
				return
			}
		}
	}()
	err := tailnet.Run(ctx, cfg.Dir, proxy, func(st tailnet.State) {
		if send(tailbridge.Event{State: &st}) != nil {
			cancel()
		}
	}, func(f func() (string, error)) {
		mu.Lock()
		open = f
		mu.Unlock()
		if send(tailbridge.Event{Ready: true}) != nil {
			cancel()
		}
	})
	if err != nil {
		_ = send(tailbridge.Event{Error: err.Error()})
	}
}
