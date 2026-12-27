package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orvix/internal/connect"
	"orvix/internal/handoff"
)

func TestHandoffTunnel(t *testing.T) {
	h, srv, cl := testHub(t)
	worker := newRemoteTestEnv(t, true, nil)
	worker.srv.cfg.Origin = srv.URL
	worker.srv.cfg.Host = h.remote.cfg.Host
	worker.srv.cfg.Linked = true
	enroll := func(name string, desktop bool) connect.Credential {
		cred, err := connect.Enroll(t.Context(), cl, srv.URL, connect.Account{User: "owner", Password: "test-only-login", Name: name, Desktop: desktop})
		if err != nil {
			t.Fatal(err)
		}
		return cred
	}
	desktop := enroll("PC", true)
	cred := enroll("Linux", false)
	raw, _ := json.Marshal(cred)
	if err := writePrivateFileAtomic(filepath.Join(worker.configDir, "link.json"), raw); err != nil {
		t.Fatal(err)
	}
	if err := worker.srv.linkHost(cl); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		h.mu.Lock()
		online := h.online[cred.ID] != nil
		h.mu.Unlock()
		if online {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker offline")
		}
		time.Sleep(10 * time.Millisecond)
	}
	call := func(token string, q handoff.Request, want int) handoff.Result {
		t.Helper()
		data, _ := json.Marshal(q)
		req, _ := http.NewRequest("POST", srv.URL+"/connect/handoff?target="+cred.ID, bytes.NewReader(data))
		req.Header.Set("Origin", srv.URL)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out handoff.Result
		_ = json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode != want {
			t.Fatalf("got %d want %d: %s", res.StatusCode, want, out.Error)
		}
		return out
	}
	snap := &handoff.Snapshot{Key: strings.Repeat("b", 32), Name: "demo-blog", Title: "接续", Messages: []handoff.Message{{User: true, Text: "之前的问题"}, {Text: "之前的回答"}}, Files: []handoff.File{{Path: "src/editor.ts", Data: []byte("uncommitted")}}}
	q := handoff.Request{Action: "import", Snapshot: snap}
	call(cred.Token, q, 403)
	id := call(desktop.Token, q, 200).ID
	call(desktop.Token, q, 409)
	if id == "" {
		t.Fatal("missing receipt")
	}
	form := url.Values{"user": {"owner"}, "password": {"test-only-login"}, "device": {cred.ID}, "session": {id}}
	login, _ := http.NewRequest("POST", srv.URL+"/connect/login", strings.NewReader(form.Encode()))
	login.Header.Set("Origin", srv.URL)
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := cl.Do(login)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Location") != "/h/"+cred.ID+"/#project=&session="+id {
		t.Fatal("login lost destination", res.Header.Get("Location"))
	}
	hosts := h.catalog(t.Context())
	if len(hosts) != 2 || hosts[0].Unavailable || len(hosts[0].Projects) != 2 || hosts[0].Projects[1].Chats[0].ID != id {
		t.Fatal(hosts)
	}
	st, err := newStateStore(worker.dataDir)
	if err != nil || st.sessions[id].Workspace != snap.Key {
		t.Fatal("not persisted", err)
	}
	_, code, reason := worker.engine.ExecuteCommand(authenticatedDevice{ID: "account", CanWrite: true}, commandRequest{Action: "send", RequestID: "handoff-test", ID: id, Version: "1", Text: "继续"})
	if code != 200 {
		t.Fatal(code, reason)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		if worker.engine.SessionViews("")[0].Status == "已完成" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("turn did not complete")
		}
		time.Sleep(10 * time.Millisecond)
	}
	worker.runner.mu.Lock()
	turn := worker.runner.calls[0]
	worker.runner.mu.Unlock()
	if turn.Project.Dir != filepath.Join(worker.project.Dir, handoff.Folder, snap.Key) || !strings.Contains(turn.Prompt, "之前的回答") || turn.Thread != "" {
		t.Fatal("wrong workspace or context")
	}
	q = handoff.Request{Action: "archive", ID: id, Version: "1"}
	call(desktop.Token, q, 409)
	q.Version = worker.engine.SessionViews("")[0].Version
	q.Action = "export"
	out := call(desktop.Token, q, 200)
	if out.Snapshot == nil || len(out.Snapshot.Files) != 1 || string(out.Snapshot.Files[0].Data) != "uncommitted" || len(out.Snapshot.Messages) != 4 {
		t.Fatal("round trip failed")
	}
	q.Action = "archive"
	call(desktop.Token, q, 409)
	q.Digest = out.Snapshot.Digest()
	call(desktop.Token, q, 200)
	if len(worker.engine.SessionViews("")) != 0 {
		t.Fatal("source still active")
	}
}
