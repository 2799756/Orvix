package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMobileDefaultSubproject(t *testing.T) {
	got := make(chan codexTurnRequest, 1)
	env := newRemoteTestEnv(t, true, &stubTurnRunner{fn: func(_ context.Context, r codexTurnRequest) (codexTurnResult, error) {
		got <- r
		return codexTurnResult{Text: "done"}, nil
	}})
	e := env.engine
	e.cfg.Subprojects = true
	env.srv.cfg.Subprojects = true
	e.cfg.DefaultSubproject = "Orvix"
	dir := filepath.Join(e.project.Dir, "Orvix")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	rec := &sessionRecord{ID: "1", ProjectDir: e.project.Dir, ProjectID: e.project.ID, Version: 1, Status: "已完成", CodexThread: "old", Messages: []storedMessage{{Role: "user", Text: "history"}}}
	e.store.sessions["1"] = rec
	if err := e.initDefaultSubproject(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := newStateStore(env.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved := reloaded.sessions["1"]; saved == nil || saved.Subproject != e.defaultSubproject || saved.CodexThread != "old" || saved.WorkspaceName != "Orvix" {
		t.Fatal("migration not saved")
	}
	cookie, csrf, _ := env.pairAndApprove(t, true)
	var b struct {
		Projects           []projectOption
		ProjectID, Project string
	}
	w := env.call("GET", "/remote/v1/bootstrap?project="+e.project.ID, "", cookie, "")
	if json.Unmarshal(w.Body.Bytes(), &b) != nil || len(b.Projects) != 1 || b.Project != "Orvix" || b.Projects[0].Name != "Orvix" || b.ProjectID != b.Projects[0].ID {
		t.Fatal(b)
	}
	if len(e.projectViews("1", b.ProjectID)) != 1 || rec.Messages[0].Text != "history" {
		t.Fatal("lost history")
	}
	if err := os.Mkdir(filepath.Join(e.project.Dir, "Another"), 0700); err != nil {
		t.Fatal(err)
	}
	w = env.call("GET", "/remote/v1/bootstrap", "", cookie, "")
	if json.Unmarshal(w.Body.Bytes(), &b) != nil || len(b.Projects) != 2 || b.Project != "Orvix" || len(e.projectViews("", b.Projects[0].ID)) != 0 {
		t.Fatal(b)
	}
	w = env.call("POST", "/remote/v1/commands?project="+e.project.ID, `{"requestId":"req-old","action":"send","id":"1","version":"1","text":"continue"}`, cookie, csrf)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	select {
	case req := <-got:
		if req.Project.Dir != dir || req.Thread != "old" {
			t.Fatal(req.Project.Dir, req.Thread)
		}
	case <-time.After(time.Second):
		t.Fatal("no turn")
	}
}

func TestDefaultSubprojectRejectsInvalidDirectory(t *testing.T) {
	env := newRemoteTestEnv(t, true, nil)
	e := env.engine
	e.cfg.Subprojects = true
	if err := os.Symlink(t.TempDir(), filepath.Join(e.project.Dir, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing", "outside", ".."} {
		e.cfg.DefaultSubproject = name
		if e.initDefaultSubproject() == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}
