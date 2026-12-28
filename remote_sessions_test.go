package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRemoteSessionViewsIsolation(t *testing.T) {
	root := t.TempDir()
	state := workspaceState{dirs: map[string]string{"p": root, "q": root}, Projects: []workspaceProject{{ID: "p", Name: "项目甲", FixedContext: "内部规则"}, {ID: "q", Name: "项目乙"}}}
	d := &dashboard{latest: workspacePacket{State: state, Selected: 2, Chats: []chatSession{
		{ID: 1, Project: "p", Title: "检查 token=hidden", Status: "进行中", LastMessageAt: 123, Approval: "内部审批", Partial: "处理中 Bearer hidden", Messages: []chatMessage{
			{User: true, Body: "查看 C:\\Users\\private\\code"},
			{User: true, Maintenance: true, Body: "内部记录"},
			{Body: "内部审批"},
			{Context: true, Body: "结果 /home/private/data api_key=hidden"},
		}},
		{ID: 2, Project: "q", Title: "项目乙", Messages: []chatMessage{{User: true, Body: "其他项目"}}},
		{ID: 3, Project: "p", Title: "已失联", Detached: true},
		{ID: 4, Project: "p", Title: "归档", Status: "已归档"},
		{ID: 5, Project: "p", Title: "子线程", ParentID: 1},
	}}}
	for _, selected := range []string{"", "2", "1"} {
		got := d.remoteSessionViews("p", selected, remoteGrants{})
		if len(got) != 1 || got[0].ID != "1" || got[0].Project != "项目甲" || got[0].Status != "运行中" {
			t.Fatal(got)
		}
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"hidden", "private", "内部", "项目乙", "其他项目", "已失联", "子线程", "归档"} {
			if strings.Contains(string(raw), bad) {
				t.Fatalf("leaked %q: %s", bad, raw)
			}
		}
		if selected == "1" {
			if len(got[0].Messages) != 3 || got[0].Messages[0].Role != "user" || !strings.Contains(got[0].Messages[2].Text, "处理中") {
				t.Fatal(got)
			}
		} else if len(got[0].Messages) != 0 {
			t.Fatal(got)
		}
	}
	if d.latest.Selected != 2 || !strings.Contains(d.latest.Chats[0].Partial, "hidden") {
		t.Fatal("桌面状态被修改")
	}
	delete(d.latest.State.dirs, "p")
	if len(d.remoteSessionViews("p", "1", remoteGrants{})) != 0 {
		t.Fatal("项目已移除")
	}
}

func TestRemoteSessionViewsSavedHistory(t *testing.T) {
	dir := t.TempDir()
	s := &chatSession{ID: 42, Project: "p", Dir: dir, Status: "已完成"}
	for i := 1; i <= 65; i++ {
		s.append(chatMessage{User: true, Body: "消息", At: int64(i)})
	}
	store := &chatStore{file: filepath.Join(dir, "agent-sessions.json"), items: []*chatSession{s}}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	state := workspaceState{dirs: map[string]string{"p": dir}, Projects: []workspaceProject{{ID: "p", Name: "测试"}}}
	d := &dashboard{history: store.db, latest: workspacePacket{State: state, Chats: store.sessionSummaries(state.dirs, 0, true)}}
	if len(d.latest.Chats[0].Messages) != 0 {
		t.Fatal("未选中会话应按需读取")
	}
	got := d.remoteSessionViews("p", "42", remoteGrants{})
	if len(got) != 1 || len(got[0].Messages) != historyPageSize {
		t.Fatal(got)
	}
	if got[0].Before != 5 || got[0].HistoryKey == "" {
		t.Fatal(got[0].Before)
	}
	read := func(project, root, id, key string, before int) (any, error) {
		return d.remoteHistory(t.Context(), project, root, id, key, before, remoteGrants{})
	}
	key := got[0].HistoryKey
	prev, err := read("p", dir, "42", key, 5)
	if err != nil || len(prev.(remoteHistoryPage).Messages) != 5 || prev.(remoteHistoryPage).Before != 0 {
		t.Fatal(prev, err)
	}
	for _, bad := range []struct {
		project, root, id, key string
		before                 int
	}{
		{"q", dir, "42", key, 5}, {"p", "other", "42", key, 5}, {"p", dir, "043", key, 5}, {"p", dir, "42", "stale", 5}, {"p", dir, "42", key, 66}, {"p", dir, "42", key, 0},
	} {
		if _, err = read(bad.project, bad.root, bad.id, bad.key, bad.before); err == nil {
			t.Fatal("读取越界历史", bad)
		}
	}
	d.latest.Chats[0].HistoryKey = "stale"
	if len(d.remoteSessionViews("p", "42", remoteGrants{})[0].Messages) != 0 {
		t.Fatal("读取了过期历史")
	}
}

func TestRemoteMessageMarkdownPaths(t *testing.T) {
	root := `D:\My Project`
	body := "[入口](D:/My Project/workbench/mobile/app.ts:42)，见 `workbench/mobile/view.css` 和 https://example.org/a/b。\n" +
		"| `C:\\Users\\private\\reports\\result.txt:9` | 通过 |\n" +
		"日志 /home/private/dev/debug.log，检查完成。 token=hidden"
	d := &dashboard{latest: workspacePacket{
		State: workspaceState{dirs: map[string]string{"p": root}, Projects: []workspaceProject{{ID: "p", Name: "项目"}}},
		Chats: []chatSession{{ID: 1, Project: "p", Status: "进行中", Partial: body,
			Messages: []chatMessage{{Context: true, Body: body}}, Tasks: []agentTask{{Step: body}}}},
	}}
	rows := d.remoteSessionViews("p", "1", remoteGrants{Changes: true})[0].Messages
	if len(rows) != 2 || len(rows[1].Process) != 1 {
		t.Fatal(rows)
	}
	for _, got := range []string{rows[0].Text, rows[1].Text, rows[1].Process[0].Text} {
		for _, want := range []string{"[入口](workbench/mobile/app.ts:42)，见", "`workbench/mobile/view.css`", "https://example.org/a/b。", "| `result.txt:9` | 通过 |", "debug.log，检查完成。"} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		for _, bad := range []string{"My Project", "private", "hidden", "[路径]"} {
			if strings.Contains(got, bad) {
				t.Fatalf("unexpected %q in %q", bad, got)
			}
		}
	}
}

func TestRemoteProcess(t *testing.T) {
	s := chatSession{Status: "进行中", Started: 123, Partial: "正在检查 token=hidden",
		Tasks: []agentTask{{Step: "验证修改", Status: "inProgress"}},
		Activities: []agentActivity{
			{Kind: "command", Title: "hidden", Detail: "退出码 0\nhidden", Status: "done"},
			{Kind: "edit", Files: []activityFile{{Path: "src/a.go", Patch: "hidden"}, {Path: ".env"}}, Status: "done"},
			{Kind: "commentary", Status: "running"},
		},
		Messages: []chatMessage{{User: true, Body: "检查项目"}},
	}
	for _, files := range []bool{false, true} {
		rows, before := remoteMessages(s, 1, remoteGrants{Changes: files}, "")
		raw, _ := json.Marshal(rows)
		if before != 0 || len(rows) != 2 || !rows[1].Live || rows[1].Text != "" || len(rows[1].Process) != 3 ||
			strings.Contains(string(raw), "hidden") || strings.Contains(string(raw), ".env") || strings.Contains(string(raw), "src/a.go") != files ||
			strings.Contains(string(raw), "正在检查") || !strings.Contains(string(raw), "退出码 0") {
			t.Fatal(string(raw))
		}
	}
	s.Activities[2].Status, s.Activities[2].Detail = "done", s.Partial
	s.Partial = "最终回答"
	rows, _ := remoteMessages(s, 1, remoteGrants{}, "")
	if rows[1].Text != "最终回答" || !rows[1].Live || len(rows[1].Process) != 4 || !strings.Contains(rows[1].Process[3].Text, "正在检查") {
		t.Fatal(rows)
	}
	s.Messages = append(s.Messages, chatMessage{Context: true, Body: s.Partial, Activities: s.Activities, Verification: &testVerification{Status: "passed", Command: "hidden"}})
	s.Status, s.Partial = "已完成", ""
	rows, _ = remoteMessages(s, 2, remoteGrants{}, "")
	if len(rows) != 2 || rows[1].Live || len(rows[1].Process) != 4 || rows[1].Process[3].Text != "测试通过" {
		t.Fatal(rows)
	}
}

func TestRemoteCommentaryLength(t *testing.T) {
	for _, n := range []int{800, 4000} {
		note := strings.Repeat("段", n) + "。完整结尾"
		steps := remoteProcess(nil, []agentActivity{{Kind: "commentary", Status: "done", Detail: commentaryText(note)}}, nil, nil, remoteGrants{}, "")
		if len(steps) != 1 || !strings.HasSuffix(steps[0].Text, "。完整结尾") || len(steps[0].Text) > maxCommentaryBytes || (len(note) <= maxCommentaryBytes && steps[0].Text != note) || (len(note) > maxCommentaryBytes && !strings.Contains(steps[0].Text, bridgeTruncateMarker)) {
			t.Fatal("进展截断或缺少标记", n)
		}
	}
}

func TestRemoteProcessPaging(t *testing.T) {
	steps := make([]agentActivity, 12)
	for i := range steps {
		steps[i] = agentActivity{Kind: "commentary", Status: "done", Detail: strings.Repeat("进展", 300)}
	}
	msg := chatMessage{Context: true, Body: "结果", Activities: steps}
	s := chatSession{Messages: []chatMessage{msg, msg}}
	for end := 2; end > 0; end-- {
		s.Messages = s.Messages[:end]
		rows, before := remoteMessages(s, end, remoteGrants{}, "")
		if before != end-1 || len(rows) != 1 || len(rows[0].Process) != len(steps) {
			t.Fatal("分页截断了上轮的执行过程")
		}
	}
}

func TestRemoteLivePages(t *testing.T) {
	s := chatSession{ID: 1, Project: "p", Status: "进行中", Partial: "当前输出", Tasks: []agentTask{{Step: "当前任务"}}, Messages: []chatMessage{
		{User: true, Body: "第一条"},
		{Body: "内部记录"},
		{Context: true, Body: strings.Repeat("A", 40<<10)},
		{User: true, Body: strings.Repeat("B", 40<<10)},
	}}
	d := &dashboard{latest: workspacePacket{State: workspaceState{dirs: map[string]string{"p": "dir"}, Projects: []workspaceProject{{ID: "p", Name: "测试"}}}, Chats: []chatSession{s}}}
	row := d.remoteSessionViews("p", "1", remoteGrants{})[0]
	if row.Before != 3 || len(row.Messages) != 2 || row.Messages[1].Text != "当前输出" {
		t.Fatal(row.Before, len(row.Messages))
	}
	page, err := d.remoteHistory(t.Context(), "p", "dir", "1", row.HistoryKey, row.Before, remoteGrants{})
	if err != nil {
		t.Fatal(err)
	}
	p := page.(remoteHistoryPage)
	if p.Before != 0 || len(p.Messages) != 2 || p.Messages[0].Text != "第一条" || len(p.Messages[1].Text) != 40<<10 {
		t.Fatal("分页丢失消息")
	}
	d.latest.Chats[0].LastMessageAt++
	if _, err = d.remoteHistory(t.Context(), "p", "dir", "1", row.HistoryKey, row.Before, remoteGrants{}); err == nil {
		t.Fatal("重用了旧版本历史")
	}
}

func TestRemoteQuestionProjection(t *testing.T) {
	s := chatSession{ID: 1, Lead: "Codex", Project: "p", Status: "待确认", ApprovalID: "request", Approval: "主机原始审批", Interaction: &codexInteraction{Agent: "Codex", Questions: []inputQuestion{{ID: "q", Question: "颜色？"}}}}
	d := &dashboard{latest: workspacePacket{State: workspaceState{dirs: map[string]string{"p": "dir"}, Projects: []workspaceProject{{ID: "p", Name: "测试"}}}, Chats: []chatSession{s}}}
	view := func() remoteSession { return d.remoteSessionViews("p", "1", remoteGrants{})[0] }
	got := view()
	if got.Version != remoteVersion(&s) || !got.CanControl || got.Writes || got.ApprovalID != "request" || got.Approval == s.Approval || len(got.Questions) != 1 || got.Questions[0] != "颜色？" {
		t.Fatal(got)
	}
	d.latest.Chats[0].Status = "已停止"
	if view().Status != "已停止" {
		t.Fatal("停止不能显示为失败")
	}
	d.latest.Chats[0].Status = "待确认"
	for _, bad := range []*codexInteraction{
		nil, {Agent: "Codex", Questions: []inputQuestion{{ID: "q", Question: "密钥", IsSecret: true}}},
		{Agent: "Codex", TurnPermission: true, Questions: s.Interaction.Questions},
		{Agent: "Codex", FileChange: &fileApproval{}, Questions: s.Interaction.Questions},
	} {
		d.latest.Chats[0].Interaction = bad
		got = view()
		if got.ApprovalID != "" || got.Approval != "" || len(got.Questions) != 0 {
			t.Fatal("泄露不安全审批", got)
		}
	}
}

func TestRemoteSessionViewsBounds(t *testing.T) {
	s := chatSession{ID: 1, Project: "p", Status: "待确认", Partial: strings.Repeat("测", 50000)}
	d := &dashboard{latest: workspacePacket{State: workspaceState{dirs: map[string]string{"p": "root"}, Projects: []workspaceProject{{ID: "p", Name: "项目"}}}, Chats: []chatSession{s}}}
	got := d.remoteSessionViews("p", "1", remoteGrants{})[0]
	if got.Status != "待回复" || len(got.Messages) != 1 || !utf8.ValidString(got.Messages[0].Text) || len(got.Messages[0].Text) > 64<<10 {
		t.Fatal("消息上限或状态异常")
	}
}

func TestRemoteOriginalChatAndTextFile(t *testing.T) {
	root := t.TempDir()
	const body = "vless://sample@127.0.0.1:443?token=example&path=/abc#demo\r\n"
	name := filepath.Join(root, "nodes.txt")
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	s := chatSession{ID: 1, Project: "p", Status: "进行中", Partial: body, Messages: []chatMessage{{User: true, Body: body}, {Context: true, Body: body}}}
	d := &dashboard{latest: workspacePacket{State: workspaceState{dirs: map[string]string{"p": root}, Projects: []workspaceProject{{ID: "p", Name: "项目"}}}, Chats: []chatSession{s}}}
	g := remoteGrants{FullAccess: true}
	view := d.remoteSessionViews("p", "1", g)[0]
	if len(view.Messages) != 3 {
		t.Fatal("消息不完整")
	}
	for _, m := range view.Messages {
		if m.Text != body {
			t.Fatal("正文被改写")
		}
	}
	page, err := d.remoteHistory(t.Context(), "p", root, "1", view.HistoryKey, 2, g)
	if err != nil || page.(remoteHistoryPage).Messages[1].Text != body {
		t.Fatal("历史被改写", err)
	}
	for _, path := range []string{"nodes.txt", filepath.ToSlash(name)} {
		got, err := remoteTextFile(root, path)
		if err != nil || got["text"] != body {
			t.Fatal("下载内容不一致", err)
		}
	}
	for _, path := range []string{"../nodes.txt", filepath.Join(t.TempDir(), "other.txt"), "nodes.go", ".git/config.txt"} {
		if _, err := remoteTextFile(root, path); err == nil {
			t.Fatal("未拒绝越界或非文本文件")
		}
	}
}
