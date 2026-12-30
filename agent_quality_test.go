package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompletionCheckRound(t *testing.T) {
	for _, tc := range []struct {
		name              string
		replies           []string
		fresh, incomplete bool
	}{
		{"complete", []string{"done"}, false, false},
		{"strict", []string{"plain"}, false, false},
		{"repair", []string{"retry", "done"}, false, false},
		{"asset", []string{"retry", "done"}, false, false},
		{"changedAsset", []string{"retry"}, false, true},
		{"tasks", []string{"done", "done"}, false, false},
		{"fresh", []string{"retry", "retry", "done"}, true, false},
		{"test", []string{"done", "done", "done"}, true, false},
		{"stale", []string{"done", "done", "done"}, false, false},
		{"different", []string{"retry", "retry", "done"}, false, false},
		{"limit", []string{"retry", "retry", "retry"}, true, true},
		{"external", []string{"retry"}, false, true},
		{"secret", []string{"retry"}, false, true},
		{"blocked", []string{"blocked"}, false, true},
		{"malformed", []string{"retry", "plain"}, false, true},
		{"nochange", []string{"retry"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			q := agentRequest{ID: 5, Lead: "Codex", Write: true, Project: "demo", Prompt: "修复保存", history: &handoffHistory{Prior: 1, Messages: []string{"前置约束"}}}
			file := filepath.Join(dir, "a.go")
			write := func(v string) {
				if err := os.WriteFile(file, []byte(v), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("initial")
			asset := filepath.Join(dir, "icon.png")
			if tc.name == "asset" || tc.name == "changedAsset" {
				if err := os.WriteFile(asset, []byte{0, 1}, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := boundedTree(t.Context(), dir)
			var changes *roundChanges
			c := &completionCheck{}
			s := &chatSession{ID: 5, Project: "demo", Dir: dir, Lead: q.Lead, Status: "进行中"}
			store := &chatStore{file: filepath.Join(t.TempDir(), "agent-sessions.json"), items: []*chatSession{s}}
			calls := 0
			emit := func(e agentEvent) { c.observe(e); e.incomplete = c.incomplete; store.update(e) }
			call := func(ctx context.Context, name, dir, prompt string) (string, error) {
				i := calls
				calls++
				if i >= len(tc.replies) || len(s.Messages) != 0 {
					t.Fatal("unexpected call or intermediate reply", i)
				}
				if !strings.Contains(prompt, completionInstruction) {
					t.Fatal(prompt)
				}
				if i > 0 {
					if (c.thread == "") != (i == 2 && tc.fresh) {
						t.Fatal("wrong thread", c.thread)
					}
					if c.thread == "" {
						for _, v := range []string{"修复保存", "保留草稿", "前置约束", "a.go", "第一次尝试"} {
							if !strings.Contains(prompt, v) {
								t.Fatal(prompt)
							}
						}
						if strings.Contains(prompt, "旧回复") {
							t.Fatal("copied failed reply")
						}
					}
				} else {
					c.observe(agentEvent{steering: &steerResult{steerInput: steerInput{id: 1, text: "保留草稿"}}})
				}
				thread := "old"
				if i == 2 && tc.fresh {
					thread = "new"
				}
				emit(agentEvent{ID: 5, Agent: q.Lead, Thread: thread})
				if tc.name == "tasks" {
					status := "pending"
					if i > 0 {
						status = "completed"
					}
					emit(agentEvent{ID: 5, Agent: q.Lead, tasks: []agentTask{{Step: "验证", Status: status}}})
				}
				if tc.name == "test" || tc.name == "stale" && i != 1 {
					code := 1
					if i == 2 {
						code = 0
					}
					item := beginActivity(id(), "command", "test")
					e := agentEvent{ID: 5, Agent: q.Lead, ActivityItem: item.finish(nil)}
					c.tests.verify(&e, dir, dir, "go test ./...", "completed", "", &code)
					emit(e)
				}
				if tc.name != "nochange" {
					write(fmt.Sprint(i))
				}
				if tc.name == "changedAsset" {
					if err := os.WriteFile(asset, []byte{0, 2}, 0600); err != nil {
						t.Fatal(err)
					}
				}
				changes = compareRound(dir, q, before, boundedTree(ctx, dir))
				if tc.name == "external" {
					write("external")
				}
				status := tc.replies[i]
				if status == "plain" {
					return "strict", nil
				}
				remaining := ""
				if status != "done" {
					remaining = "保存失败"
					if tc.name == "different" && i > 0 {
						remaining = "读取失败"
					}
				}
				return fmt.Sprintf("旧回复%d\n"+hintMarker+`{"check":"%s","remaining":"%s","attempt":"第一次尝试"}-->`, i, status, remaining), nil
			}
			runAgentFlow(t.Context(), q, dir, func(ctx context.Context, _, _, _ string) (string, error) {
				return c.run(ctx, q, dir, call, &changes, emit, func() bool { return tc.name == "secret" })
			}, emit)
			if calls != len(tc.replies) || c.incomplete != tc.incomplete || len(s.Messages) != 1 || (s.Status == "失败") != tc.incomplete || strings.Contains(s.Messages[0].Body, hintMarker) {
				t.Fatalf("calls %d status %s %+v", calls, s.Status, s.Messages)
			}
			if tc.name == "fresh" {
				if err := store.save(); err != nil {
					t.Fatal(err)
				}
				store.db.Close()
				reloaded, err := loadChats(store.file)
				if err != nil {
					t.Fatal(err)
				}
				defer reloaded.db.Close()
				got := reloaded.find(5)
				if got == nil || got.Thread != "new" || reloaded.ensureBody(got) != nil || len(got.Messages) != 1 || len(got.Messages[0].Activities) != 2 {
					t.Fatalf("bad restore %+v", got)
				}
			}
		})
	}
}

func TestCompletionCheckStopsQueue(t *testing.T) {
	for _, queued := range []bool{false, true} {
		s := &chatSession{ID: 3, Project: "demo", Dir: t.TempDir(), Lead: "Codex", Thread: "thread", Status: "进行中", Parallel: &parallelTree{Auto: true}}
		if queued {
			s.Follows = []followEntry{{ID: 4, Prompt: "继续"}}
		}
		store := &chatStore{items: []*chatSession{s}}
		store.update(agentEvent{ID: 3, Agent: s.Lead, Stage: "回答", Body: "验收受阻", Done: true, incomplete: true, changes: &roundChanges{session: 3, project: s.Project, dir: s.Dir}})
		if s.Status != "失败" || len(store.treeQueue) != 0 || len(store.queue) != 0 || queued && (len(s.Follows) != 1 || !s.Follows[0].Paused) {
			t.Fatal(s.Status, s.Follows)
		}
	}
}

func TestCompletionCheckScope(t *testing.T) {
	q := agentRequest{Lead: "Claude Code", Write: true, Project: "demo"}
	for _, req := range []agentRequest{q, {Lead: "Codex", remote: true, Write: true}, {Lead: "Antigravity", Write: true, Helper: "Codex"}, {Lead: "API", Project: standaloneChat}, {Lead: "future", Write: true}, {Lead: "future"}} {
		if !req.checkCompletion() {
			t.Fatal("missing coverage", req.Lead)
		}
	}
	for _, disable := range []func(*agentRequest){
		func(r *agentRequest) { r.Plan = true }, func(r *agentRequest) { r.side = true }, func(r *agentRequest) { r.Compact = true },
	} {
		r := q
		disable(&r)
		if r.checkCompletion() {
			t.Fatal("scope")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	c := &completionCheck{}
	var r *roundChanges
	_, err := c.run(ctx, q, "", func(context.Context, string, string, string) (string, error) { cancel(); return "partial", nil }, &r, func(agentEvent) { t.Fatal("retry after stop") }, nil)
	if err != context.Canceled {
		t.Fatal(err)
	}
}
