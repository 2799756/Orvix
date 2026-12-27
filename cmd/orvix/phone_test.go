package main

import (
	"net/http"
	"net/url"
	"orvix/internal/connect"
	"strings"
	"testing"
	"time"
)

func TestHubPhoneGrant(t *testing.T) {
	h, srv, cl := testHub(t)
	ctx := t.Context()
	enroll := func(desktop bool) connect.Credential {
		cred, err := connect.Enroll(ctx, cl, srv.URL, connect.Account{User: "owner", Password: "test-only-login", Name: "host", Desktop: desktop})
		if err != nil {
			t.Fatal(err)
		}
		return cred
	}
	worker := enroll(false)
	if _, err := worker.PhoneInvite(ctx, cl, false); err == nil {
		t.Fatal("worker issued phone grant")
	}
	if _, err := worker.Devices(ctx, cl); err == nil {
		t.Fatal("worker listed devices")
	}
	desktop := enroll(true)
	if rows, err := desktop.Devices(ctx, cl); err != nil || len(rows) != 2 || rows[0].ID == "server" || rows[1].ID == "server" {
		t.Fatal("devices", err)
	}
	issue := func() string {
		link, err := desktop.PhoneInvite(ctx, cl, false)
		if err != nil {
			t.Fatal(err)
		}
		token, ok := strings.CutPrefix(link, srv.URL+"/connect/phone#")
		if !ok || len(token) < 32 {
			t.Fatal("invalid grant")
		}
		return token
	}
	use := func(token string, status int) {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+"/connect/phone", strings.NewReader(url.Values{"token": {token}}.Encode()))
		req.Header.Set("Origin", srv.URL)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != status {
			t.Fatal(res.Status)
		}
		if status == 303 && (len(res.Cookies()) != 1 || res.Cookies()[0].MaxAge != int(remoteSessionMaxTTL/time.Second)) {
			t.Fatal("missing persistent session")
		}
	}
	first := issue()
	second := issue()
	use(first, 410)
	use(second, 303)
	use(second, 410)
	cancelled := issue()
	if _, err := desktop.PhoneInvite(ctx, cl, true); err != nil {
		t.Fatal(err)
	}
	use(cancelled, 410)
	expired := issue()
	h.mu.Lock()
	grant := h.invites[desktop.ID]
	grant.until = time.Now().Add(-time.Second)
	h.invites[desktop.ID] = grant
	h.mu.Unlock()
	use(expired, 410)
	revoked := issue()
	if err := desktop.Unregister(ctx, cl); err != nil {
		t.Fatal(err)
	}
	use(revoked, 410)
}
