package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"orvix/internal/tailnet"
	"os"
	"path/filepath"
)

func (rt *daemonRuntime) runTail(ctx context.Context, out io.Writer) error {
	token, err := randomOpaqueToken()
	if err != nil {
		return err
	}
	session := &hubSession{Context: ctx, csrf: token}
	rt.remote.displayName, _ = os.Hostname()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = rt.cfg.Host
		if r.Header.Get("Origin") != "" {
			r.Header.Set("Origin", rt.cfg.Origin)
		}
		rt.remote.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hubAccess{}, session)))
	})
	status := filepath.Join(rt.cfg.ConfigDir, "tail-status.json")
	_ = os.Remove(status)
	var last tailnet.State
	publish := func(state tailnet.State) {
		if last == state {
			return
		}
		last = state
		b, _ := json.Marshal(state)
		if err := writePrivateFileAtomic(status, b); err != nil {
			fmt.Fprintln(out, "无法保存 Tailscale 状态")
		}
		fmt.Fprintln(out, state.Status, state.Origin)
	}
	err = tailnet.Run(ctx, filepath.Join(rt.cfg.ConfigDir, "tailscale"), handler, publish, nil)
	if err != nil {
		publish(tailnet.State{Status: err.Error()})
	} else {
		_ = os.Remove(status)
	}
	return err
}
