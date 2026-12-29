package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoRegression(t *testing.T) {
	for _, tc := range []struct {
		name  string
		codes []int
		want  string
	}{
		{"pass", []int{0}, "passed"}, {"reviewFix", []int{0, 0}, "passed"}, {"repair", []int{1, 0}, "passed"}, {"stillFails", []int{1, 1}, "failed"}, {"missing", []int{2}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := agentRequest{ID: 3, Lead: "Codex", Write: true, Prompt: "修改界面"}
			var seen []string
			var final agentEvent
			var verification *testVerification
			emit := func(e agentEvent) {
				if e.verification != nil {
					verification = e.verification
				}
				if e.Done {
					final = e
				}
			}
			a := &roundRegression{thread: "test-thread"}
			a.check = func(ctx context.Context, dir string, paths []string) (int, string) {
				seen = append(seen, strings.Join(paths, ","))
				return tc.codes[len(seen)-1], "模拟结果"
			}
			var changes *roundChanges
			call := func(ctx context.Context, name, dir, prompt string) (string, error) {
				path := "workbench/chat.ts"
				if a.repair {
					if final.Done || !strings.Contains(prompt, "自动回归") {
						t.Fatal("提前完成或缺少修复指令")
					}
					path = "workbench/composer.html"
					if tc.name == "pass" {
						path = "workbench/chat.ts"
					}
				}
				changes = &roundChanges{files: map[string]*filePair{path: {}}}
				return path, nil
			}
			runAgentFlow(context.Background(), q, ".", a.wrap(q, call, &changes, emit), emit)
			if len(seen) != len(tc.codes) || verification == nil || verification.Status != tc.want || !final.Done {
				t.Fatalf("%v %+v %+v", seen, verification, final)
			}
			if len(seen) == 2 && seen[1] != "workbench/chat.ts,workbench/composer.html" {
				t.Fatal(seen)
			}
		})
	}
}

func TestAutoRegressionReviewScope(t *testing.T) {
	old := currentSettings()
	t.Cleanup(func() { storeSettings(old) })
	settings := old
	settings.Agent.UIReview = true
	storeSettings(settings)
	for _, p := range []string{"chat.go", "workbench/chatStream.browser.test.cjs", "workbench/setup.test.ts", "workbench/inspectUI.cjs", "AGENTS.md"} {
		if uiRound([]string{p}) {
			t.Fatalf("不应追加体验复核 %s", p)
		}
	}
	for _, p := range []string{"workbench/styles/sidebar.css", "workbench/panel.html", "workbench/chat.ts"} {
		if !uiRound([]string{"agents.go", p}) {
			t.Fatal(p)
		}
	}
	for _, changed := range []bool{true, false} {
		q := agentRequest{Lead: "Codex", ID: 1, Write: true}
		calls, checks := 0, 0
		a := &roundRegression{thread: "original", check: func(context.Context, string, []string) (int, string) { checks++; return 0, "narrow.png" }}
		var r *roundChanges
		call := func(ctx context.Context, name, dir, prompt string) (string, error) {
			calls++
			if calls > 1 && (!strings.Contains(prompt, "narrow.png") || !strings.Contains(prompt, "未覆盖")) {
				t.Fatal(prompt)
			}
			data := "UI"
			if changed && calls == 2 {
				data = "fixed"
			}
			r = &roundChanges{files: map[string]*filePair{"workbench/panel.html": {after: fileImage{present: true, data: []byte(data)}}}}
			return "已复核", nil
		}
		emit := func(agentEvent) {}
		runAgentFlow(t.Context(), q, ".", a.wrap(q, call, &r, emit), emit)
		if calls != 2 || checks != map[bool]int{true: 2, false: 1}[changed] {
			t.Fatal(changed, calls, checks)
		}
	}
}

func TestAutoRegressionReviewDisabled(t *testing.T) {
	old := currentSettings()
	t.Cleanup(func() { storeSettings(old) })
	settings := old
	settings.Agent.UIReview = false
	storeSettings(settings)
	for _, fail := range []bool{false, true} {
		q := agentRequest{Lead: "Codex", ID: 1, Write: true}
		calls, checks := 0, 0
		a := &roundRegression{thread: "original", check: func(context.Context, string, []string) (int, string) {
			checks++
			if fail && checks == 1 {
				return 1, "测试失败"
			}
			return 0, "narrow.png"
		}}
		r := &roundChanges{files: map[string]*filePair{"workbench/panel.html": {}}}
		call := func(ctx context.Context, name, dir, prompt string) (string, error) {
			calls++
			if calls > 1 && !strings.Contains(prompt, "自动回归未通过") {
				t.Fatal("关闭后仍调用了体验复核")
			}
			return "完成", nil
		}
		emit := func(agentEvent) {}
		runAgentFlow(t.Context(), q, ".", a.wrap(q, call, &r, emit), emit)
		want := 1
		if fail {
			want = 2
		}
		if calls != want || checks != want {
			t.Fatal(calls, checks)
		}
	}
}

func TestAutoRegressionProcess(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "regression.cjs")
	if err := os.WriteFile(script, []byte("console.log('ORVIX_RESULT '+process.argv.slice(2).join('|')); process.exitCode=1"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out := runRoundRegression(context.Background(), dir, []string{"workbench/a b.ts"})
	if code != 1 || !strings.Contains(out, "workbench/a b.ts") {
		t.Fatal(code, out)
	}
	if err := os.WriteFile(script, []byte("process.exit(0)"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, _ := runRoundRegression(t.Context(), dir, []string{"x.go"}); code != 2 {
		t.Fatal("脚本没有执行测试却返回成功")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code, _ := runRoundRegression(ctx, dir, []string{"a.go"}); code == 0 {
		t.Fatal("取消被判定为通过")
	}
}

func TestAutoRegressionScope(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "build", "run", "Orvix.exe")
	q := agentRequest{Lead: "Codex", Project: "p", Write: true}
	if developmentRegression(q, dir, exe) == nil || developmentRegression(q, t.TempDir(), exe) != nil {
		t.Fatal("仓库归属校验错误")
	}
	q.Write = false
	if developmentRegression(q, dir, exe) != nil {
		t.Fatal("只读任务不应自动执行脚本")
	}
	q.Write = true
	q.remote = true
	if developmentRegression(q, dir, exe) != nil {
		t.Fatal("远程任务不应自动执行脚本")
	}
}

func TestAutoRegressionNoChanges(t *testing.T) {
	q := agentRequest{Lead: "Codex", ID: 1, Write: true}
	a := &roundRegression{}
	r := &roundChanges{files: map[string]*filePair{"notes.md": {}}}
	call := func(context.Context, string, string, string) (string, error) { return "回答", nil }
	runAgentFlow(t.Context(), q, ".", a.wrap(q, call, &r, func(agentEvent) { t.Fatal("无源码变化不应启动测试") }), func(agentEvent) {})
}

// 使用真正的子进程、快照与会话事件，仅用本地函数替代模型。
func TestAutoRegressionEndToEnd(t *testing.T) {
	dir := t.TempDir()
	write := func(path, data string) {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("regression.cjs", `const fs=require("node:fs")
 if(process.argv.slice(3).join(",")!=="view.ts")process.exit(3)
 if(fs.readFileSync("view.ts","utf8")==="fixed")console.log("ORVIX_RESULT passed")
 else{ console.log("ORVIX_RESULT not ok 1 - 选区改变");process.exitCode=1 }`)
	write("view.ts", "initial")
	write("other.ts", "other")
	q := agentRequest{Lead: "Codex", Thread: "thread", Project: "p", ID: 1, Write: true, Prompt: "开发"}
	before := boundedTree(t.Context(), dir)
	s := &chatSession{ID: 1, Lead: q.Lead, Status: "进行中", Project: q.Project, Dir: dir}
	store := &chatStore{items: []*chatSession{s}}
	a := developmentRegression(q, dir, filepath.Join(dir, "build", "run", "Orvix.exe"))
	var r *roundChanges
	call := func(ctx context.Context, name, dir, prompt string) (string, error) {
		if a.repair {
			if !s.testsFailed() || s.Status != "进行中" || !strings.Contains(prompt, "选区改变") {
				t.Fatal("未将真实失败反馈给原任务", s.Status, prompt)
			}
			write("view.ts", "fixed")
		} else {
			write("view.ts", "broken")
		}
		r = compareRound(dir, q, before, boundedTree(ctx, dir))
		return "交付", nil
	}
	runAgentFlow(t.Context(), q, dir, a.wrap(q, call, &r, store.update), store.update)
	if !a.repair || !s.testsPassed || s.Status != "已完成" || len(s.Messages) != 1 || string(r.files["view.ts"].before.data) != "initial" {
		t.Fatal(s.Status, s.Verification, len(s.Messages))
	}
}
