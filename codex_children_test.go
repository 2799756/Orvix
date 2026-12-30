package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexChildren(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "sessions", "rollout-test-worker.jsonl")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE threads(id,agent_path,agent_nickname,model,rollout_path,created_at);
 CREATE TABLE thread_spawn_edges(parent_thread_id,child_thread_id,status);
 INSERT INTO thread_spawn_edges VALUES('main','worker','open');
 INSERT INTO threads VALUES('worker','/root/paste',null,null,?,1)`, path); err != nil {
		t.Fatal(err)
	}
	write := func(kind string) {
		stamp := time.Now().UTC().Format(time.RFC3339)
		log := fmt.Sprintf(`{"timestamp":"%[1]s","type":"event_msg","payload":{"type":"task_started"}}
{"timestamp":"%[1]s","type":"response_item","payload":{"type":"function_call","namespace":"collaboration","name":"send_message","arguments":"{\"message\":\"checked\"}"}}
{"timestamp":"%[1]s","type":"event_msg","payload":{"type":"%[2]s"}}
`, stamp, kind)
		if err := os.WriteFile(path, []byte(log), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("token_count")
	if rows, err := codexChildren(home, "other", "worker"); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if rows, err := codexChildren(home, "main", ""); err != nil || len(rows) != 1 || rows[0].Steps != nil || rows[0].Status != "进行中" {
		t.Fatal(rows, err)
	}
	write("task_complete")
	if rows, err := codexChildren(home, "main", "worker"); err != nil || len(rows) != 1 || len(rows[0].Steps) != 3 || rows[0].Steps[1].Detail != "checked" || rows[0].Status != "已完成" {
		t.Fatal(rows, err)
	}
	if err := readCodexChild(home, filepath.Join(home, "rollout-test-worker.jsonl"), &agyChild{ID: "worker"}, true); err == nil {
		t.Fatal("outside sessions")
	}
}

func TestCodexChildSnapshot(t *testing.T) {
	profile := agentProfile{Name: "local", Home: t.TempDir()}
	s := &chatSession{ID: 1, Lead: "Codex", Project: "p", Dir: "dir", Profile: profile.Name, ProfileKey: profile.binding(), Thread: "main", Status: "进行中"}
	store := chatStore{items: []*chatSession{s}, profiles: agentProfiles{profile}}
	dirs := map[string]string{"p": "dir"}
	store.update(agentEvent{ID: 1, Agent: "other", Activity: "helper"})
	if s.LastActivityAt != 0 {
		t.Fatal("helper reset main clock")
	}
	store.update(agentEvent{ID: 1, Agent: "Codex", Activity: "progress"})
	rows := store.snapshot(dirs, 1)
	if len(rows) != 1 || rows[0].LastActivityAt == 0 || rows[0].codexSession != "main" || rows[0].codexHome != profile.Home || rows[0].Thread != "" {
		t.Fatal("missing or exposed native thread")
	}
	s.ProfileKey = "changed"
	if store.snapshot(dirs, 1)[0].codexHome != "" {
		t.Fatal("profile changed")
	}
}
