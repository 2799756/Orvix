package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMobileCapabilitiesAndFiles(t *testing.T) {
	e := newRemoteTestEnv(t, true, nil)
	c, x, id := e.pairAndApprove(t, true)
	boot := func() map[string]any {
		var m map[string]any
		r := e.call("GET", "/remote/v1/bootstrap", "", c, "")
		if json.Unmarshal(r.Body.Bytes(), &m) != nil {
			t.Fatal(r.Body.String())
		}
		return m
	}
	if boot()["allowFull"] == true {
		t.Fatal("implicit full access")
	}
	req := `{"action":"new","requestId":"mobile_test_01234567","text":"test","selection":{"id":"` + e.cfg.defaultSelection().ID + `","mode":"full","write":true}}`
	if r := e.call("POST", "/remote/v1/commands", req, c, x); r.Code == 200 {
		t.Fatal("unauthorized full access")
	}
	e.engine.fullDevice = id
	m := boot()
	for _, k := range []string{"allowFull", "images", "fileDownloads", "changes", "respond", "approve"} {
		if m[k] != true {
			t.Fatal(k)
		}
	}
	if err := os.WriteFile(filepath.Join(e.project.Dir, "a.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../secret.txt", ".env", ".git/config", "a.txt"} {
		r := e.call("POST", "/remote/v1/file", `{"path":"`+name+`"}`, c, x)
		if (r.Code == 200) != (name == "a.txt") || r.Code == 200 && r.Body.String() != "content" {
			t.Fatal(name, r.Code)
		}
	}
	if e.call("POST", "/remote/v1/file", `{"path":"a.txt"}`, c, "bad").Code == 200 {
		t.Fatal("csrf")
	}
}
func TestMobileReviewAndChanges(t *testing.T) {
	ch := make(chan codexTurnRequest, 1)
	runner := &stubTurnRunner{fn: func(ctx context.Context, r codexTurnRequest) (codexTurnResult, error) {
		ch <- r
		if !r.Ask("修改文件", nil).allowed {
			return codexTurnResult{}, context.Canceled
		}
		return codexTurnResult{Text: "ok"}, os.WriteFile(filepath.Join(r.Project.Dir, "result.txt"), []byte("hello"), 0600)
	}}
	e := newRemoteTestEnv(t, true, runner)
	c, x, id := e.pairAndApprove(t, true)
	e.engine.fullDevice = id
	call := func(body string) {
		t.Helper()
		r := e.call("POST", "/remote/v1/commands", body, c, x)
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
	call(`{"action":"new","requestId":"mobile_test_01234567","text":"test","selection":{"id":"` + e.cfg.defaultSelection().ID + `","mode":"review","write":true}}`)
	select {
	case r := <-ch:
		if r.Mode != "review" {
			t.Fatal(r.Mode)
		}
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	for range 150 {
		v := e.engine.SessionViews("1")[0]
		if v.ApprovalID != "" {
			call(`{"action":"approve","requestId":"mobile_test_01234568","id":"1","version":"` + v.Version + `","approvalId":"` + v.ApprovalID + `"}`)
		} else if v.HasChanges {
			r := e.call("GET", "/remote/v1/changes?id=1&version="+v.Version, "", c, "")
			if !strings.Contains(r.Body.String(), "hello") {
				t.Fatal(r.Body.String())
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no changes")
}

func TestMobileFullAndReviewWire(t *testing.T) {
	for _, mode := range []string{"full", "review", "auto"} {
		runner, project := newFakeCodexRunner(t, "normal")
		_, err := runner.RunTurn(t.Context(), codexTurnRequest{Project: project, Prompt: "test", Sandbox: "workspace-write", Mode: mode})
		if err != nil {
			t.Fatal(mode, err)
		}
	}
}
func TestMobilePhotosAndPermissions(t *testing.T) {
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	if !validPhotos([]string{png}) || validPhotos([]string{strings.Replace(png, "png", "jpeg", 1)}) || validPhotos([]string{"https://example.org"}) || validPhotos([]string{png, png, png, png, png, png, png}) {
		t.Fatal("image validation")
	}
	e := newRemoteTestEnv(t, true, nil)
	c, x, id := e.pairAndApprove(t, true)
	if err := os.WriteFile(filepath.Join(e.dataDir, "full-device"), []byte(id), 0600); err != nil {
		t.Fatal(err)
	}
	probe := newWorkspaceEngine(e.cfg, e.project, e.store, e.auth, e.audit, e.runner)
	if probe.fullDevice != id {
		t.Fatal("device not restored")
	}
	e.engine.fullDevice = id
	second, y, _ := e.pairAndApprove(t, true)
	req := `{"action":"new","requestId":"full_0123456789","text":"","images":["` + png + `"],"selection":{"id":"` + e.cfg.defaultSelection().ID + `","mode":"full","write":true}}`
	if r := e.call("POST", "/remote/v1/commands", req, second, y); r.Code != 403 {
		t.Fatal("second pairing", r.Code)
	}
	if r := e.call("POST", "/remote/v1/commands", req, c, x); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	for range 150 {
		if v := e.engine.SessionViews("1")[0]; v.Status == "已完成" {
			e.runner.mu.Lock()
			defer e.runner.mu.Unlock()
			if got := e.runner.calls[0]; got.Mode != "full" || got.Prompt != "" || len(got.Images) != 1 || got.Images[0] != png {
				t.Fatal("missing image or mode")
			}
			b, _ := json.Marshal(v)
			if strings.Contains(string(b), png) {
				t.Fatal("photo stored in conversation")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("turn incomplete")
}

func TestMobileAccountGrant(t *testing.T) {
	env := newRemoteTestEnv(t, true, nil)
	for _, mode := range []string{"linked", "tail", "direct"} {
		for _, grant := range []bool{false, true} {
			cfg := env.cfg
			cfg.Linked, cfg.Tailscale, cfg.AccountFull = mode == "linked", mode == "tail", grant
			e := newWorkspaceEngine(cfg, env.project, env.store, env.auth, env.audit, env.runner)
			d := authenticatedDevice{ID: "account", CanWrite: true}
			if e.full(d) != (grant && mode != "direct") || e.full(authenticatedDevice{ID: "account"}) || e.full(authenticatedDevice{ID: "unrelated", CanWrite: true}) {
				t.Fatal(mode, grant)
			}
			e.cfg.CodexSandbox = "read-only"
			if e.full(d) {
				t.Fatal("read-only sandbox")
			}
		}
	}
}

func TestMobileHistoryKeepsWholeMessages(t *testing.T) {
	e := workspaceEngine{project: verifiedProject{Dir: "/repo"}}
	first := strings.Repeat("甲", 14000)
	msgs := []storedMessage{{Text: first}, {Text: strings.Repeat("乙", 14000)}}
	page, before := e.buildRemoteMessages(msgs, "")
	if len(page) != 1 || before != 1 {
		t.Fatal("earlier message truncated")
	}
	page, before = e.buildRemoteMessages(msgs[:before], "")
	if len(page) != 1 || before != 0 || page[0].Text != first {
		t.Fatal("earlier message incomplete")
	}
}
