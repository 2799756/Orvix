package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestFollowModes 验证运行中选择下轮权限不会改变本轮，每条排队消息独立生效。
func TestFollowModes(t *testing.T) {
	store := &chatStore{file: filepath.Join(t.TempDir(), "sessions.json"), jobs: agentSessions{}}
	dirs := map[string]string{"p": t.TempDir()}
	q := agentRequest{Project: "p", Lead: "Codex", Prompt: "开始"}
	if err := store.handle(chatCommand{Action: "send", ID: 10, SendID: 100, Request: q}, dirs); err != nil {
		t.Fatal(err)
	}
	modes := []string{"review", "full", "auto"}
	for i, mode := range modes {
		q.Review = mode == "review"
		q.Write = !q.Review
		if q.Write {
			q.Permission = mode
		}
		if err := store.handle(chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: int64(i + 101), NextPermission: mode, Request: q}, dirs); err != nil {
			t.Fatal(err)
		}
	}
	if store.find(10).Write || store.queue[0].Write {
		t.Fatal("改变了当前任务权限")
	}
	for _, mode := range modes {
		store.queue = nil
		store.update(agentEvent{ID: 10, Agent: "Codex", Stage: "回答", Body: "完成", Done: true})
		if len(store.queue) != 1 {
			t.Fatal("未调度", mode)
		}
		got := store.queue[0]
		if !got.Write || got.Review != (mode == "review") || !got.Review && got.Permission != mode {
			t.Fatal(mode, got.Permission)
		}
	}
}

// TestFollowFullAccess 验证旧请求只能继承完全访问，计划任务不得提权。
func TestFollowFullAccess(t *testing.T) {
	for _, full := range []bool{false, true} {
		store := &chatStore{file: filepath.Join(t.TempDir(), "agent-sessions.json"), jobs: agentSessions{}}
		dirs := map[string]string{"p": t.TempDir()}
		q := agentRequest{Project: "p", Lead: "Codex", Prompt: "开始", Write: full}
		if full {
			q.Permission = "full"
		}
		if err := store.handle(chatCommand{Action: "send", ID: 10, SendID: 100, Request: q}, dirs); err != nil {
			t.Fatal(err)
		}
		cmd := chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: 101, Request: agentRequest{Project: "p", Prompt: "编译", Write: true, Permission: "full"}}
		if !full {
			if store.handle(cmd, dirs) == nil {
				t.Fatal("只读轮次不得提权")
			}
			continue
		}
		cmd.Request.Plan = true
		if store.handle(cmd, dirs) == nil {
			t.Fatal("计划不得提权")
		}
		cmd.Request.Plan = false
		for i := 0; i < 2; i++ {
			if err := store.handle(cmd, dirs); err != nil {
				t.Fatal(err)
			}
			cmd.FollowID++
		}
		for i := 0; i < 2; i++ {
			store.queue = nil
			store.update(agentEvent{ID: 10, Agent: "Codex", Stage: "回答", Body: "完成", Done: true})
			if len(store.queue) != 1 || !store.queue[0].Write || store.queue[0].Permission != "full" {
				t.Fatal("排队丢失完全访问")
			}
		}
	}
}

// TestSingleChatInterrupted 中断正文独立存储，重载后不进入模型上下文。
func TestSingleChatInterrupted(t *testing.T) {
	for _, lead := range []string{"Codex", "Claude Code", "Antigravity"} {
		dir := t.TempDir()
		s := &chatSession{ID: 10, Lead: lead, Project: "p", Dir: dir, Status: "进行中", SendID: 5}
		store := &chatStore{items: []*chatSession{s}, jobs: agentSessions{}, file: filepath.Join(dir, "agent-sessions.json"), limit: 3}
		store.update(agentEvent{ID: 10, Agent: lead, Delta: "已生成段落"})
		store.update(agentEvent{ID: 10, Agent: lead, Stage: "已停止", Done: true})
		if err := store.save(); err != nil {
			t.Fatal(err)
		}
		store.db.Close()
		loaded, err := loadChats(store.file)
		if err != nil {
			t.Fatal(err)
		}
		rows := loaded.snapshot(map[string]string{"p": dir}, 10)
		loaded.db.Close()
		msg := rows[0].Messages[0]
		if msg.Context || msg.Body != "已停止" || msg.InterruptedText != "已生成段落" {
			t.Errorf("%s 中断正文未独立保留", lead)
		}
	}
}

// TestSingleChatResumeAfterStop 在同一线程完成两轮，停止第三轮，重载后只发送新的第四轮。
func TestSingleChatResumeAfterStop(t *testing.T) {
	for _, lead := range []string{"Codex", "Antigravity", "Claude Code"} {
		t.Run(lead, func(t *testing.T) {
			dirs := map[string]string{"p": t.TempDir()}
			file := filepath.Join(t.TempDir(), "agent-sessions.json")
			st := &chatStore{file: file, jobs: agentSessions{}}
			const thread = "12345678-1234-4123-9123-123456789012"
			for i, text := range []string{"记住代号", "复述代号", "长文请求", "继续对话"} {
				cmd := chatCommand{Action: "send", ID: 1, SendID: int64(i + 1), Request: agentRequest{Lead: lead, Project: "p", Prompt: text}}
				if err := st.handle(cmd, dirs); err != nil {
					t.Fatal(err)
				}
				if len(st.queue) != 1 || i > 0 && st.queue[0].Thread != thread {
					t.Fatal("未在原线程排入唯一请求")
				}
				q := st.queue[0]
				if i == 3 {
					history, current, ok := strings.Cut(q.Prompt, "\n\n当前请求：\n")
					if !ok || strings.Contains(q.Prompt, "中断片段") || strings.Count(history, "长文请求") != 1 ||
						!strings.Contains(history, "该轮未完成，仅供参考") || current != text {
						t.Fatal("续聊错误拼接中断内容")
					}
					if st.handle(cmd, dirs) == nil || len(st.queue) != 1 {
						t.Fatal("重复请求被再次排队")
					}
					break
				}
				st.queue = nil
				st.find(1).Status = "进行中"
				if i < 2 {
					st.update(agentEvent{ID: 1, Agent: lead, Thread: thread, Stage: "回答", Body: "代号", Done: true})
					continue
				}
				st.update(agentEvent{ID: 1, Agent: lead, Delta: "中断片段"})
				st.update(agentEvent{ID: 1, Agent: lead, Stage: "已停止", Done: true})
				if err := st.save(); err != nil {
					t.Fatal(err)
				}
				st.db.Close()
				loaded, err := loadChats(file)
				if err != nil {
					t.Fatal(err)
				}
				defer loaded.db.Close()
				st = loaded
				rows := st.snapshot(dirs, 1)
				if len(rows) != 1 || !rows[0].Native || rows[0].Thread != "" || st.find(1).Thread != thread || len(st.queue) != 0 {
					t.Fatal("重载后原生线程绑定或界面隔离异常")
				}
				m := rows[0].Messages
				if len(m) != 6 || !m[4].Unfinished || m[4].Context || m[5].Context || m[5].InterruptedText != "中断片段" {
					t.Fatal("中断记录或上下文标记异常")
				}
			}
		})
	}
}

func TestSingleChatStopPendingDelta(t *testing.T) {
	q := agentRequest{ID: 1, Lead: "Antigravity"}
	job := &agentJob{cancel: func() {}}
	s := &chatSession{ID: 1, Lead: q.Lead, Partial: "开始", Status: "进行中"}
	store := chatStore{items: []*chatSession{s}, jobs: agentSessions{1: job}}
	store.stop(s)
	delta := agentEvent{ID: 1, Agent: q.Lead, Delta: "末段"}
	for _, e := range []agentEvent{delta, {ID: 1, Stage: "已停止", Done: true}} {
		if store.jobs.acceptsEvent(q, job, e) {
			store.update(e)
		}
	}
	if len(s.Messages) != 1 || s.Messages[0].InterruptedText != "开始末段" || s.Messages[0].Context {
		t.Fatal("停止前在途正文未保存")
	}
	for _, e := range []agentEvent{{ID: 1, Approval: "请求"}, {ID: 2, Delta: "子线程"}, {ID: 1, Agent: "Codex", Delta: "协作"}} {
		if store.jobs.acceptsEvent(q, job, e) {
			t.Fatal("停止时接受了无关事件")
		}
	}
	store.jobs[1] = &agentJob{}
	if store.jobs.acceptsEvent(q, job, delta) {
		t.Fatal("旧任务正文进入新轮次")
	}
}

func TestSingleChatFinish(t *testing.T) {
	for _, stage := range []string{"超时", "失败", "回答", "进展中止"} {
		s := &chatSession{ID: 1, Lead: "Codex", Status: "进行中"}
		store := &chatStore{items: []*chatSession{s}}
		if stage == "进展中止" {
			a := beginActivity("note", "commentary", "进展")
			store.update(agentEvent{ID: 1, Agent: s.Lead, ActivityItem: &a})
		}
		store.update(agentEvent{ID: 1, Agent: s.Lead, Delta: "片段"})
		store.update(agentEvent{ID: 1, Agent: s.Lead, Stage: stage, Body: "结果", Failed: stage != "回答", Done: true})
		msg := s.Messages[0]
		want := ""
		if stage == "超时" || stage == "失败" {
			want = "片段"
		}
		if msg.Body != "结果" || msg.InterruptedText != want || msg.Context != (stage == "回答") {
			t.Errorf("%s 中断和完成内容混用", stage)
		}
	}
}

func TestSingleChatSlash(t *testing.T) {
	dir := t.TempDir()
	s := &chatSession{ID: 10, Lead: "Codex", Project: "p", Dir: dir, Status: "进行中", SendID: 5, CanSteer: true}
	job := &agentJob{steer: make(chan steerInput, 1)}
	store := &chatStore{items: []*chatSession{s}, jobs: agentSessions{10: job}}
	dirs := map[string]string{"p": dir}
	cmd := chatCommand{Action: "enqueueFollow", ID: 10, SendID: 5, FollowID: 6, Request: agentRequest{Project: "p", Prompt: "//usr/local/bin"}}
	if err := store.handle(cmd, dirs); err != nil {
		t.Fatal(err)
	}
	if s.Follows[0].Prompt != "/usr/local/bin" {
		t.Fatal("转义失败")
	}
	cmd.Action, cmd.FollowID, cmd.QueuedID = "steer", 7, 6
	if err := store.handle(cmd, dirs); err != nil {
		t.Fatal(err)
	}
	if (<-job.steer).text != "/usr/local/bin" {
		t.Fatal("队列重复转义")
	}
}

func TestSingleChatClaudeProgress(t *testing.T) {
	frames := `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"先检查"}}}
{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use"}}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"最终回答"}}}
{"type":"result","result":"最终回答"}`
	s := &chatSession{ID: 1, Lead: "Claude Code", Status: "进行中"}
	store := &chatStore{items: []*chatSession{s}}
	_, err := readClaudeTurn(&claudeStream{Scanner: bufio.NewScanner(strings.NewReader(frames))}, agentRequest{ID: 1}, &callStat{}, store.update, true)
	if err != nil || s.Partial != "最终回答" || len(s.Activities) != 1 || s.Activities[0].Detail != "先检查" {
		t.Fatalf("进展未分段 %v %q", err, s.Partial)
	}
}

// TestBackendFollowQueue 验证后台追加队列在切换会话后继续自动执行，并在失败时暂停。
func TestBackendFollowQueue(t *testing.T) {
	dir := t.TempDir()
	store := &chatStore{file: filepath.Join(t.TempDir(), "agent-sessions.json"), jobs: agentSessions{}}
	dirs := map[string]string{"p1": dir}

	if err := store.handle(chatCommand{Action: "send", ID: 10, SendID: 100, Request: agentRequest{Project: "p1", Lead: "Codex", Prompt: "第一轮"}}, dirs); err != nil {
		t.Fatal(err)
	}
	const pic = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l7sAAAAASUVORK5CYII="
	if err := store.handle(chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: 101, Request: agentRequest{Project: "p1", Prompt: "追加一", ImageURLs: []string{pic, pic}}}, dirs); err != nil {
		t.Fatal(err)
	}
	if err := store.handle(chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: 102, Request: agentRequest{Project: "p1", Prompt: "追加二"}}, dirs); err != nil {
		t.Fatal(err)
	}
	if err := store.handle(chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: 103, Request: agentRequest{Project: "p1", Prompt: "追加三"}}, dirs); err != nil {
		t.Fatal(err)
	}
	if err := store.handle(chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: 104, Request: agentRequest{Project: "p1", Prompt: "超过上限"}}, dirs); err == nil {
		t.Fatal("队列超过 3 条未被拒绝")
	}
	if err := store.handle(chatCommand{Action: "enqueueFollow", ID: 10, SendID: 100, FollowID: 105, Request: agentRequest{Project: "p1", Prompt: "写任务", Write: true}}, dirs); err == nil {
		t.Fatal("可写追加未被拒绝")
	}

	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	// 模拟第一轮执行完成后（即使前台已切到其他会话），后台自动入队第一条追加任务。
	store.queue = nil
	store.update(agentEvent{ID: 10, Agent: "Codex", Stage: "回答", Body: "完成一", Done: true})
	s := store.find(10)
	if s.Status != "等待中" || len(s.Follows) != 2 || len(store.queue) != 1 || store.queue[0].Write || len(store.queue[0].images()) != 2 || store.queue[0].images()[0] != pic {
		t.Fatalf("自动推进追加失败: status=%s follows=%d queue=%d", s.Status, len(s.Follows), len(store.queue))
	}

	// 模拟第二轮失败后，剩余队首应自动暂停。
	store.queue = nil
	store.update(agentEvent{ID: 10, Agent: "Codex", Stage: "回答", Body: "错误", Done: true, Failed: true})
	if len(s.Follows) != 2 || !s.Follows[0].Paused || len(store.queue) != 0 {
		t.Fatalf("失败后未暂停追加队列: follows=%+v queue=%d", s.Follows, len(store.queue))
	}

	// 手动恢复队首应重新入队。
	if err := store.handle(chatCommand{Action: "resumeFollow", ID: 10, FollowID: 102}, dirs); err != nil {
		t.Fatal(err)
	}
	if len(s.Follows) != 1 || len(store.queue) != 1 {
		t.Fatalf("手动恢复失败: follows=%d queue=%d", len(s.Follows), len(store.queue))
	}
}

// TestDailyUsageStoreRollup 验证长期日桶在超过 256 条会话明细后依然完整累计并记录压缩节省量。
func TestDailyUsageStoreRollup(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "agent-sessions.json")
	store := &chatStore{file: file, jobs: agentSessions{}}
	projDir := t.TempDir()
	dirs := map[string]string{"p1": projDir}
	if err := store.handle(chatCommand{Action: "send", ID: 20, SendID: 1, Request: agentRequest{Project: "p1", Lead: "Codex", Prompt: "hello"}}, dirs); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	for i := 0; i < 270; i++ {
		store.update(agentEvent{ID: 20, Agent: "Codex", Stat: &callStat{
			Agent: "Codex", Model: "gpt-5", Stage: "回答", At: now, Millis: 100,
			ContextSize: 100000, ContextUsed: 40000,
			Tokens: &tokenCount{Input: 10, Output: 5, Total: 15},
		}})
	}
	// 压缩上下文节省 25000 token
	store.update(agentEvent{ID: 20, Agent: "Codex", Stat: &callStat{
		Agent: "Codex", Model: "gpt-5", Stage: "压缩上下文", At: now, Millis: 200,
		ContextSize: 100000, ContextUsed: 15000,
		Tokens: &tokenCount{Input: 2, Output: 1, Total: 3},
	}})
	s := store.find(20)
	if len(s.Stats) != 256 {
		t.Fatalf("会话明细未保持 256 上限: %d", len(s.Stats))
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadChats(file)
	if err != nil {
		t.Fatal(err)
	}
	buckets := reloaded.dailyBuckets()
	if len(buckets) != 1 || buckets[0].Calls != 271 || buckets[0].Total != 270*15+3 || buckets[0].CompactSaved != 25000 {
		t.Fatalf("长期日桶累计异常: %+v", buckets)
	}
}

// TestCLIDiagnosticHelpers 验证版本号提取和鉴权失败归类不回显原始输出。
func TestCLIDiagnosticHelpers(t *testing.T) {
	if got := parseCLIVersion("codex-cli v0.42.1-beta.2 (win32)"); got != "0.42.1-beta.2" {
		t.Fatalf("版本解析错误: %q", got)
	}
	if got := parseCLIVersion("invalid output"); got != "" {
		t.Fatalf("非法版本应为空: %q", got)
	}
	d := cliDiagnostic{Agent: "Codex", LoginStatus: "unknown"}
	diagnosticFailure(&d, errors.New("401 Unauthorized: secret-token-value"))
	if d.LoginStatus != "unauthenticated" || d.Error == "" || d.Advice == "" {
		t.Fatalf("鉴权诊断归类异常: %+v", d)
	}
}

// TestCodexServiceHost 验证仅展示选中的主机且不会泄露路径和凭证。
func TestCodexServiceHost(t *testing.T) {
	for _, tt := range []struct{ config, want string }{
		{`{"model_provider":"relay","model_providers":{"relay":{"base_url":"https://user:password@relay.example:443/private?key=hidden"},"other":{"base_url":"https://other.example"}}}`, "relay.example"},
		{`{"model_provider":"local","model_providers":{"local":{"base_url":"file:///private"}}}`, ""},
		{`{"model_provider":"openai","openai_base_url":"https://proxy.example/v1"}`, "proxy.example"},
		{`{"model_provider":"openai"}`, "Codex 默认服务"},
		{`{"model_provider":"unknown"}`, ""},
	} {
		c := &codexRPC{scan: bufio.NewScanner(strings.NewReader(`{"id":21,"result":{"config":` + tt.config + `}}`)), out: json.NewEncoder(io.Discard)}
		if got := codexServiceHost(c); got != tt.want {
			t.Errorf("服务主机不匹配，期望 %q", tt.want)
		}
	}
}

// TestFollowTeam 每条待发消息单独绑定团队，协作不应污染下一条独立任务。
func TestFollowTeam(t *testing.T) {
	for _, lead := range []string{"Codex", "Antigravity"} {
		helper := "Antigravity"
		if lead == helper {
			helper = "Codex"
		}
		dir := t.TempDir()
		s := &chatSession{ID: 7, Project: "p", Dir: dir, Lead: lead, Thread: "original", Status: "进行中", SendID: 41, CanSteer: true}
		store := chatStore{items: []*chatSession{s}, jobs: agentSessions{7: {steer: make(chan steerInput, 1)}}}
		dirs := map[string]string{"p": dir}
		q := agentRequest{Lead: lead, Project: "p", Prompt: "合作", Helper: helper, Second: "Claude Code"}
		cmd := chatCommand{Action: "enqueueFollow", ID: 7, SendID: 41, FollowID: 42, Request: q}
		if err := store.handle(cmd, dirs); err != nil {
			t.Fatal(err)
		}
		if err := store.handle(chatCommand{Action: "steer", ID: 7, SendID: 41, FollowID: 43, QueuedID: 42}, dirs); err == nil {
			t.Fatal("协作消息误入原轮次")
		}
		cmd.FollowID = 44
		cmd.Request.Helper, cmd.Request.Second, cmd.Request.Prompt = "", "", "独立回答"
		if err := store.handle(cmd, dirs); err != nil {
			t.Fatal(err)
		}
		delete(store.jobs, 7)
		store.update(agentEvent{ID: 7, Done: true, Agent: lead, Body: "已回答", Stage: "回答"})
		if len(store.queue) != 1 || store.queue[0].Helper != helper || store.queue[0].Second != "Claude Code" || store.queue[0].Thread != "" || s.Thread != "" {
			t.Fatal("排队没有切换团队")
		}
		store.queue = nil
		s.Status = "进行中"
		store.update(agentEvent{ID: 7, Done: true, Agent: lead, Body: "已协作", Stage: "汇总"})
		if len(store.queue) != 1 || store.queue[0].Helper != "" || store.queue[0].Second != "" || s.Helper != "" || s.Thread != "" {
			t.Fatal("未恢复独立对话")
		}
	}
}

// TestSteerQueuedFollow 验证追加失败保留原队列，成功只移除对应消息。
func TestSteerQueuedFollow(t *testing.T) {
	dir := t.TempDir()
	s := &chatSession{ID: 10, Lead: "Codex", Project: "p", Dir: dir, Status: "进行中", CanSteer: true, SendID: 5, Follows: []followEntry{{ID: 6, Prompt: "之前"}, {ID: 7, Prompt: "刚排队"}}}
	job := &agentJob{steer: make(chan steerInput, 1)}
	store := &chatStore{items: []*chatSession{s}, jobs: agentSessions{10: job}}
	dirs := map[string]string{"p": dir}
	cmd := chatCommand{Action: "steer", ID: 10, SendID: 5, FollowID: 8, QueuedID: 7}
	first := beginActivity("a", "reply", "生成回复")
	store.update(agentEvent{ID: 10, Agent: "Codex", ActivityItem: &first})
	store.update(agentEvent{ID: 10, Delta: "旧回复"})
	for _, problem := range []string{"失败", ""} {
		if err := store.handle(cmd, dirs); err != nil {
			t.Fatal(err)
		}
		input := <-job.steer
		if input.text != "刚排队" || len(s.Follows) != 2 {
			t.Fatal("追加内容或队列异常")
		}
		store.update(agentEvent{ID: 10, steering: &steerResult{steerInput: input, ready: true, problem: problem}})
		if problem != "" && (s.Partial != "旧回复" || len(s.Messages) != 0) {
			t.Fatal("引导失败不应改动原回复")
		}
		cmd.FollowID++
	}
	if s.Partial != "旧回复" || s.PartialBefore != 1 {
		t.Fatal("引导回执不能丢弃已生成的正文")
	}
	store.update(agentEvent{ID: 10, Delta: "续写"})
	if s.Partial != "旧回复续写" {
		t.Fatal("同一条回复应继续接收增量")
	}
	second := beginActivity("b", "reply", "生成回复")
	store.update(agentEvent{ID: 10, Agent: "Codex", ActivityItem: &second})
	store.update(agentEvent{ID: 10, Delta: "新回复"})
	view := store.snapshot(dirs, 10)[0]
	if view.Partial != "新回复" || view.PartialBefore != 0 || len(view.Messages) != 1 || !view.Messages[0].Steer || view.Messages[0].Body != "刚排队" || view.Messages[0].BeforeReply != "旧回复续写" {
		t.Fatal("运行中应立即看到引导及独立的新回复", view.Partial)
	}
	if len(s.Follows) != 1 || s.Follows[0].ID != 6 || store.handle(cmd, dirs) == nil {
		t.Fatal("追加成功后未正确移除或仍能重复追加")
	}
	store.update(agentEvent{ID: 10, Agent: "Codex", Stage: "回答", Done: true, Body: "新回复"})
	store.file, store.limit = filepath.Join(dir, "agent-sessions.json"), 3
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	loaded, err := loadChats(store.file)
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.db.Close()
	rows := loaded.snapshot(dirs, 10)
	if len(rows) != 1 || len(rows[0].Messages) != 2 || rows[0].Messages[0].BeforeReply != "旧回复续写" || rows[0].Messages[0].Body != "刚排队" || rows[0].Messages[1].Body != "新回复" {
		t.Fatal("重载后引导前后的正文应分别保留")
	}
}

// TestRemoveQueuedFollow 验证移除中间消息不影响队首暂停状态和其余消息顺序。
func TestRemoveQueuedFollow(t *testing.T) {
	dir := t.TempDir()
	s := &chatSession{ID: 10, Project: "p", Dir: dir, Status: "失败", Follows: []followEntry{{ID: 1, Paused: true}, {ID: 2}, {ID: 3}}}
	store := &chatStore{file: filepath.Join(dir, "sessions.json"), items: []*chatSession{s}}
	cmd := chatCommand{Action: "cancelFollow", ID: 10, FollowID: 2}
	dirs := map[string]string{"p": dir}
	if err := store.handle(cmd, dirs); err != nil {
		t.Fatal(err)
	}
	if err := store.handle(cmd, dirs); err == nil {
		t.Fatal("重复移除未被拒绝")
	}
	if len(s.Follows) != 2 || !s.Follows[0].Paused || s.Follows[0].ID != 1 || s.Follows[1].ID != 3 {
		t.Fatal("剩余队列异常")
	}
}
