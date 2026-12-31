package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCodexPeerCancel(t *testing.T) {
	dir := t.TempDir()
	p := agentProfile{Name: "Codex", Home: t.TempDir(), Limit: 2}
	job := &agentJob{profile: p.Name, dir: dir}
	q := agentRequest{ID: 1, Lead: "Codex", Project: "p", Profile: p.Name, codex: p, Write: true, Permission: "full"}
	store := &chatStore{items: []*chatSession{{ID: 1, Dir: dir, Project: q.Project}}, profiles: agentProfiles{p}, jobs: agentSessions{1: job}}
	q.peerAccess = func(j *agentJob, in peerInput) peerReply {
		return store.preparePeer(q, j, in, map[string]instanceCatalog{"Codex": {Models: []codexModel{{Model: "ds"}}}}, nil, nil, nil)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := false
	var tools *peerTools
	call := func(child context.Context, _, _, _ string) (string, error) {
		turn := child.Value(peerCallKey{}).(agentRequest).childTurn("Codex")
		if !turn.Write || turn.Permission != "full" || store.running("Codex") != 2 {
			t.Fatal("派单授权或并发计数错误")
		}
		if _, err := tools.invoke(ctx, "orvix_list_agents", nil); err == nil {
			t.Fatal("重复接单")
		}
		cancel()
		return "", child.Err()
	}
	tools = newPeerTools(ctx, q, job, dir, func(f func()) { f() }, call, func(e agentEvent) {
		if e.Done && e.Stage == "已停止" && e.ID != q.ID {
			stopped = true
		}
	}, func(s string) string { return s })
	defer tools.close()
	_, err := tools.invoke(ctx, "orvix_delegate", []byte(`{"profile":"Codex","model":"ds","task":"修复","write":true}`))
	if err == nil || !stopped || store.running("Codex") != 1 || job.parallel || job.delegating {
		t.Fatal("停止时未回收子线程")
	}
}

func TestCodexPeerMCP(t *testing.T) {
	dir := t.TempDir()
	main := agentProfile{Name: "Codex", Home: t.TempDir()}
	peer := agentProfile{Name: "Codex4", Home: t.TempDir(), Model: "gpt"}
	job := &agentJob{profile: main.Name, dir: dir}
	store := &chatStore{file: filepath.Join(t.TempDir(), "test.db"), profiles: agentProfiles{main, peer}, managed: true, jobs: agentSessions{10: job}}
	q := agentRequest{ID: 10, Project: "p", Lead: "Codex", Profile: main.Name, Model: "gpt", Thread: "main", codex: main, Prompt: "你给codex4 deepseek 派个活。"}
	store.items = []*chatSession{{ID: q.ID, Project: q.Project, Dir: dir, Lead: q.Lead, Profile: q.Profile, Model: q.Model, Thread: q.Thread, Status: "进行中"}}
	catalogs := map[string]instanceCatalog{}
	q.peerAccess = func(j *agentJob, in peerInput) peerReply {
		return store.preparePeer(q, j, in, catalogs, nil, func(name string, force bool) {
			catalogs[name] = instanceCatalog{Models: []codexModel{{Model: "gpt"}, {Model: "deepseek-v4.1-flash"}}}
		}, nil)
	}
	mask := &secretMask{}
	mask.add("masked-test-value")
	var cid, calls int
	call := func(ctx context.Context, name, d, prompt string) (string, error) {
		calls++
		cid = subtaskTarget(ctx)
		child := ctx.Value(peerCallKey{}).(agentRequest).childTurn(name)
		if cid == 0 || d != dir || child.Thread != "" || child.Profile != peer.Name || child.codex.Home != peer.Home || child.Model != "deepseek-v4.1-flash" || child.Write || child.peerAccess != nil || !strings.Contains(prompt, "检查入口") {
			t.Fatal("子线程上下文错误")
		}
		if calls == 1 {
			return "", errors.New("模拟失败")
		}
		return "检查完成", nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tools := newPeerTools(ctx, q, job, dir, func(f func()) { f() }, call, func(e agentEvent) { store.update(e) }, mask.clean)
	defer tools.close()
	scope := &secretScope{ctx: ctx, peers: tools, readOnly: true, mask: mask}
	cfg := &browserMCPConfig{URL: "http://localhost", Token: "mock", Peers: true}
	defer bindSecretScope(cfg, q.ID, scope)()
	q.browserMCP = cfg
	m := &browserMCPServer{}
	scoped := context.WithValue(ctx, secretScopeKey{}, scope)
	list := m.dispatch(scoped, mcpRPCRequest{Method: "tools/list"})
	data, _ := json.Marshal(list.Result)
	for _, name := range []string{"orvix_list_agents", "orvix_delegate"} {
		if !strings.Contains(string(data), name) || !strings.Contains(q.codexInstructions(), name) {
			t.Fatalf("未告知主模型 %s", name)
		}
	}
	result, err := m.callTool(scoped, "orvix_list_agents", []byte(`{"profile":"codex4"}`))
	data, _ = json.Marshal(result)
	if err != nil || !strings.Contains(string(data), "deepseek-v4.1-flash") || strings.Contains(string(data), "Home") {
		t.Fatal("模型查询失败", err)
	}
	args := `{"profile":"codex4","model":"deepseek-v4.1-flash","task":"检查入口"}`
	delegate := func(c context.Context, s string) error {
		_, err := m.callTool(c, "orvix_delegate", []byte(s))
		return err
	}
	if delegate(ctx, args) == nil {
		t.Fatal("无作用域派单")
	}
	for _, bad := range []string{strings.ReplaceAll(args, "codex4", "missing"), strings.ReplaceAll(args, "deepseek-v4.1-flash", "deepseek"), strings.ReplaceAll(args, "检查入口", "masked-test-value"), args[:len(args)-1] + `,"write":true}`} {
		if delegate(scoped, bad) == nil || calls != 0 || len(store.items) != 1 {
			t.Fatal("错误派单")
		}
	}
	store.limit = 1
	if delegate(scoped, args) == nil || calls != 0 {
		t.Fatal("超额启动")
	}
	store.limit = 3
	if delegate(scoped, args) == nil || calls != 1 || job.peer != "" || job.parallel {
		t.Fatal("失败未释放名额")
	}
	first := cid
	result, err = m.callTool(scoped, "orvix_delegate", []byte(args))
	data, _ = json.Marshal(result)
	if err != nil || calls != 2 || !strings.Contains(string(data), "检查完成") || store.find(10).Model != "gpt" {
		t.Fatal("未回传执行结果", err)
	}
	cancel()
	if delegate(scoped, args) == nil || calls != 2 {
		t.Fatal("过期会话派单")
	}
	want := []int{first, cid}
	if first == cid || !slices.Equal(store.find(10).ActiveSubtasks, want) {
		t.Fatal("连续派单未保留失败和成功的两张卡片")
	}
	store.update(agentEvent{ID: 10, Agent: q.Lead, Stage: "回答", Body: "已汇总", Done: true})
	defer func() {
		if store.db != nil {
			store.db.Close()
		}
	}()
	if err = store.save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadChats(store.file)
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.db.Close()
	parent := loaded.find(10)
	if parent == nil || loaded.ensureBody(parent) != nil || len(parent.Messages) == 0 ||
		!slices.Equal(parent.Messages[len(parent.Messages)-1].Subtasks, want) || len(parent.ActiveSubtasks) != 0 {
		t.Fatal("重载后汇总消息未按派发顺序保留两张卡片")
	}
	if c := loaded.find(cid); c == nil || c.Profile != peer.Name || c.Model != "deepseek-v4.1-flash" || c.ParentID != 10 || c.Write {
		t.Fatal("重载后子线程丢失")
	}
}

func TestCrossPlatformPeer(t *testing.T) {
	dir := t.TempDir()
	job := &agentJob{dir: dir, profile: "Codex"}
	q := agentRequest{ID: 1, Lead: "Codex", Project: "p", Model: "gpt"}
	store := &chatStore{file: filepath.Join(dir, "test.db"), items: []*chatSession{{ID: 1, Project: "p", Dir: dir}}, jobs: agentSessions{1: job}, limit: 3,
		profiles: agentProfiles{{Name: "Claude", Claude: true, Home: t.TempDir()}}}
	packet := &workspacePacket{AgyCurrent: "gemini", AgyCatalog: &agyCatalog{Models: []string{"gemini-4-hydrogen"}}}
	q.peerAccess = func(j *agentJob, in peerInput) peerReply { return store.preparePeer(q, j, in, nil, nil, nil, packet) }
	for _, tt := range []struct{ profile, agent, model string }{{"Antigravity", "Antigravity", "gemini-4-hydrogen"}, {"Claude", "Claude Code", "sonnet"}} {
		list := q.peerAccess(job, peerInput{})
		models := q.peerAccess(job, peerInput{Profile: tt.profile})
		if !strings.Contains(list.text, tt.profile) || !strings.Contains(models.text, tt.model) {
			t.Fatal(list, models)
		}
		in := peerInput{Profile: tt.profile, Model: "missing", Task: "你好", delegate: true}
		if q.peerAccess(job, in).err == nil {
			t.Fatal("不应回退默认模型")
		}
		in.Model = tt.model
		r := q.peerAccess(job, in)
		if r.err != nil {
			t.Fatal(r.err)
		}
		call := func(ctx context.Context, name, dir, prompt string) (string, error) {
			turn := ctx.Value(peerCallKey{}).(agentRequest).childTurn(name)
			if name != tt.agent || turn.choice(name) != tt.model || turn.Write || turn.Thread != "" || job.agy != (name == "Antigravity") {
				t.Fatal("派发目标或权限错误")
			}
			return "收到", nil
		}
		tools := newPeerTools(t.Context(), q, job, dir, func(f func()) { f() }, call, store.update, func(s string) string { return s })
		reply, err := tools.run(t.Context(), r)
		tools.close()
		c := store.find(r.id)
		if err != nil || !strings.Contains(reply, tt.model) || job.agy || job.peer != "" || job.parallel || c.Lead != tt.agent || c.Messages[0].Body != "你好" || c.Messages[1].Body != "收到" || len(store.find(1).Messages) != 0 {
			t.Fatal("回执或释放错误", reply, err)
		}
	}
}

func TestGeminiPing(t *testing.T) {
	dir := t.TempDir()
	dirs := map[string]string{"p": dir}
	store := &chatStore{file: filepath.Join(dir, "test.db"), jobs: agentSessions{}, limit: 3}
	q := agentRequest{Project: "p", Lead: "Codex", Helper: "Antigravity", AgyModel: "gemini-4-hydrogen", Prompt: "你调用gemini hy模型。随便发个消息", Review: true}
	if err := store.handle(chatCommand{Action: "send", ID: 10, SendID: 1, Request: q}, dirs); err != nil {
		t.Fatal(err)
	}
	store.schedule(dirs, func(req agentRequest, _ string) error { q = req; return nil })
	if !q.simplePing || q.Write || q.createSubtasks == nil {
		t.Fatal("未识别只读测试")
	}
	q.spawnSubtasks = func(_ context.Context, specs []subtaskSpec) []int { return q.createSubtasks(specs) }
	calls := 0
	runAgentFlow(t.Context(), q, dir, func(ctx context.Context, name, dir, prompt string) (string, error) {
		calls++
		if name != "Antigravity" || subtaskTarget(ctx) == 0 || !strings.Contains(prompt, "你好") {
			t.Fatal(name, prompt)
		}
		return "收到", nil
	}, store.update)
	parent := store.find(10)
	if calls != 1 || len(parent.Messages) != 2 || parent.Messages[1].Body != "gemini-4-hydrogen · 收到" || len(parent.Messages[1].Subtasks) != 1 {
		t.Fatal(calls, parent.Messages)
	}
}
