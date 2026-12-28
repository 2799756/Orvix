package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"orvix/internal/mobilemodel"
	"orvix/internal/mobiletext"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 远程端只接收文本，不序列化原始消息、工具调用、审批参数或项目配置。
type remoteMessage struct {
	Role       string       `json:"role"`
	Text       string       `json:"text"`
	Time       string       `json:"time"`
	Process    []remoteStep `json:"process,omitempty"`
	ProcessKey string       `json:"processKey,omitempty"`
	Live       bool         `json:"live,omitempty"`
}

type remoteStep struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

type remoteSession struct {
	Selection  *mobilemodel.Selection `json:"selection,omitempty"`
	ID         string                 `json:"id"`
	Title      string                 `json:"title"`
	Project    string                 `json:"project"`
	Status     string                 `json:"status"`
	Summary    string                 `json:"summary"`
	Time       string                 `json:"time"`
	Messages   []remoteMessage        `json:"messages"`
	Version    string                 `json:"version"`
	CanControl bool                   `json:"canControl"`
	Writes     bool                   `json:"writes"`
	ApprovalID string                 `json:"approvalId"`
	Approval   string                 `json:"approval"`
	Questions  []string               `json:"questions"`
	HasChanges bool                   `json:"hasChanges"`
	Before     int                    `json:"before"`
	HistoryKey string                 `json:"historyKey"`
}

type remoteHistoryPage struct {
	Messages []remoteMessage `json:"messages"`
	Before   int             `json:"before"`
}

var errRemoteSessionChanged = errors.New("会话已更新或不可访问")

// 对包含空格的路径也隐藏至行尾或引号。先脱敏再截断，避免截断导致凭据规则失效。
var remoteAbsolutePath = regexp.MustCompile(`(?i)(?:[a-z]:[\\/]|\\\\|/[^/\s])[^"'\r\n]*`)

func remoteText(s string) string {
	return remoteAbsolutePath.ReplaceAllString(redactExcerpt(s), "[路径]")
}

func (grants remoteGrants) chatText(text, root string) string {
	if grants.FullAccess {
		return text
	}
	return mobiletext.Paths(redactExcerpt(text), root)
}

func remoteTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("01-02 15:04")
}

// remoteSessionViews 从一个已发布版本取数，不修改桌面选择。只为当前手机会话读取正文。
func (d *dashboard) remoteSessionViews(project, selected string, grants remoteGrants) []remoteSession {
	out := []remoteSession{}
	d.mu.Lock()
	state := d.latest.State
	var chats []chatSession
	if project != "" && state.dirs[project] != "" {
		for i := range d.latest.Chats {
			s := &d.latest.Chats[i]
			// sessionSummaries 已校验工作树归属并清空 Dir；失联项由 workspaceList 另行标记。
			if s.Project != project || s.ParentID != 0 || s.Detached || s.ID <= 0 || s.Status == "已归档" {
				continue
			}
			chats = append(chats, *s)
		}
	}
	db := d.history
	d.mu.Unlock()
	root, label := state.remoteConversation(project)
	if root == "" {
		return out
	}
	name := truncateRunes(remoteText(label), 64)
	slices.SortStableFunc(chats, func(a, b chatSession) int {
		if (a.Status == "待确认") != (b.Status == "待确认") {
			if a.Status == "待确认" {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.LastMessageAt, a.LastMessageAt)
	})
	for _, s := range chats[:min(300, len(chats))] {
		v := remoteSession{
			ID: strconv.Itoa(s.ID), Project: name, Title: truncateRunes(grants.chatText(s.Title, root), 80),
			Time: remoteTime(s.LastMessageAt), Messages: []remoteMessage{}, Questions: []string{},
			Version: remoteVersion(&s), HasChanges: s.HasReview && s.ReviewCount > 0 && s.remoteRoundID != "",
			CanControl: remoteSafeSession(&s), Writes: remoteWrites(&s),
		}
		switch s.Status {
		case "待确认":
			v.Status = "待回复"
		case "进行中", "等待中":
			v.Status = "运行中"
		case "已完成", "已停止":
			v.Status = s.Status
		default:
			v.Status = "失败"
		}
		v.Summary = v.Status
		switch s.Status {
		case "等待中", "已停止", "超时":
			v.Summary = s.Status
		}
		if v.ID == selected {
			if v.CanControl {
				pick := remotePick(&s)
				v.Selection = &pick
			}
			if remoteApproval(&s) {
				v.ApprovalID, v.Approval = s.ApprovalID, s.Approval
			} else if remoteQuestion(&s) {
				v.ApprovalID, v.Approval = s.ApprovalID, "等待回答"
				for _, q := range s.Interaction.Questions {
					v.Questions = append(v.Questions, truncateRunes(grants.chatText(q.Question, root), 2048))
				}
			}
			v.HistoryKey = remoteHistoryKey(&s)
			end := max(s.HistoryCount, len(s.Messages))
			if len(s.Messages) == 0 && s.HistoryCount > 0 && s.HistoryKey != "" {
				page, err := remoteSavedMessages(context.Background(), db, s, end)
				if err == nil {
					s.Messages = page
				} else {
					v.Summary = "历史暂不可用"
					end = 0
				}
			}
			v.Messages, v.Before = remoteMessages(s, end, grants, root)
			if n := len(v.Messages); n > 0 && v.Summary == v.Status && v.Messages[n-1].Text != "" {
				v.Summary = truncateRunes(strings.Join(strings.Fields(v.Messages[n-1].Text), " "), 80)
			}
		}
		out = append(out, v)
	}
	return out
}

// remoteSavedMessages 仅将已核对的会话交给已有历史分页逻辑，不再从实时列表按编号查找。
func remoteSavedMessages(ctx context.Context, db *sql.DB, s chatSession, before int) ([]chatMessage, error) {
	snapshot := &dashboard{history: db, latest: workspacePacket{Chats: []chatSession{s}}}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	q := url.Values{"id": {strconv.Itoa(s.ID)}, "key": {s.HistoryKey}, "before": {strconv.Itoa(before)}}
	req := (&http.Request{URL: &url.URL{RawQuery: q.Encode()}}).WithContext(ctx)
	page, err := snapshot.historyPage(req)
	return page.Messages, err
}

func remoteHistoryKey(s *chatSession) string {
	if s.HistoryKey != "" {
		return s.HistoryKey
	}
	return remoteVersion(s)
}

func (d *dashboard) remoteSnapshot(project, dir, id string) (chatSession, *sql.DB, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if current, _ := d.latest.State.remoteConversation(project); dir != "" && current == dir {
		for i := range d.latest.Chats {
			s := &d.latest.Chats[i]
			if s.ID > 0 && strconv.Itoa(s.ID) == id && s.Project == project && s.ParentID == 0 && !s.Detached && s.Status != "已归档" {
				return *s, d.history, nil
			}
		}
	}
	return chatSession{}, nil, errRemoteSessionChanged
}

func (d *dashboard) remoteHistory(ctx context.Context, project, dir, id, key string, before int, grants remoteGrants) (any, error) {
	s, db, err := d.remoteSnapshot(project, dir, id)
	if err != nil || key == "" || remoteHistoryKey(&s) != key || before < 1 {
		return nil, errRemoteSessionChanged
	}
	if s.HistoryKey != "" {
		s.Messages, err = remoteSavedMessages(ctx, db, s, before)
		if err != nil {
			return nil, errRemoteSessionChanged
		}
	} else if before <= len(s.Messages) {
		s.Messages = s.Messages[:before]
	} else {
		return nil, errRemoteSessionChanged
	}
	s.Partial, s.Activities, s.Tasks, s.Verification = "", nil, nil, nil
	messages, next := remoteMessages(s, before, grants, dir)
	current, _, err := d.remoteSnapshot(project, dir, id)
	if err != nil || remoteHistoryKey(&current) != key || ctx.Err() != nil {
		return nil, errRemoteSessionChanged
	}
	return remoteHistoryPage{Messages: messages, Before: next}, nil
}

// 工具活动只投影已知类型和结果，不传命令参数、日志、审批内容或补丁。
var remoteActivityLabels = map[string]string{
	"read": "读取文件", "edit": "修改文件", "image": "查看图片", "command": "执行命令",
	"tool": "调用工具", "search": "搜索", "approval": "请求确认", "stage": "处理任务",
}

func remoteProcess(tasks []agentTask, activities []agentActivity, verification *testVerification, partial *string, grants remoteGrants, root string) []remoteStep {
	var steps []remoteStep
	add := func(text, status string) {
		switch status {
		case "completed":
			status = "done"
		case "inProgress":
			status = "running"
		case "running", "done", "waiting", "failed", "skipped":
		default:
			status = "pending"
		}
		if text != "" {
			steps = append(steps, remoteStep{truncateHeadTailBytes(text, maxCommentaryBytes), status})
		}
	}
	for _, task := range tasks {
		add(truncateHeadTailBytes(grants.chatText(task.Step, root), 2048), task.Status)
	}
	for _, a := range activities {
		label := remoteActivityLabels[a.Kind]
		switch a.Kind {
		case "commentary":
			if a.Status == "running" {
				if partial != nil {
					*partial = ""
				}
				continue
			}
			add(grants.chatText(a.Detail, root), a.Status)
			continue
		case "stage":
			if a.Title == "模型推理处理" {
				if a.Status == "done" {
					continue
				}
				label = a.Title
			}
		case "command":
			line, _, _ := strings.Cut(a.Detail, "\n")
			if code, ok := strings.CutPrefix(line, "退出码 "); ok {
				if n, err := strconv.Atoi(code); err == nil {
					label += " · 退出码 " + strconv.Itoa(n)
				}
			}
		case "edit", "read":
			if grants.Changes {
				for _, f := range a.Files[:min(6, len(a.Files))] {
					if reviewable(f.Path) {
						label += "\n" + redactExcerpt(f.Path)
					}
				}
			}
		}
		add(label, a.Status)
	}
	if verification != nil {
		switch verification.Status {
		case "passed":
			add("测试通过", "done")
		case "failed":
			add("测试失败", "failed")
		}
	}
	return steps
}

func remoteMessages(s chatSession, end int, grants remoteGrants, root string) ([]remoteMessage, int) {
	out := []remoteMessage{}
	remaining := 64 << 10
	const maxProcessBytes = 32 << 10
	processBudget := maxProcessBytes
	appendText := func(role, body string, at int64, steps []remoteStep, live bool) bool {
		text := grants.chatText(body, root)
		// 单条过长可截断，整页装不下的下一条留给前页。
		if len(text) > remaining && len(out) > 0 {
			return false
		}
		text = truncateHeadTailBytes(text, remaining)
		msg := remoteMessage{Role: role, Text: text, Time: remoteTime(at)}
		// 步骤单独限额，超长记录优先保留最近进展。
		available := processBudget
		start := len(steps)
		for start > 0 && len(steps[start-1].Text)+48 <= processBudget {
			start--
			processBudget -= len(steps[start].Text) + 48
		}
		// 本页已包含其他轮次时，把整条记录留给前页，避免丢掉前半段。
		if start > 0 && available < maxProcessBytes {
			return false
		}
		if start < len(steps) {
			msg.Process, msg.Live = steps[start:], live
			msg.ProcessKey = strconv.Itoa(end)
			if live {
				msg.ProcessKey = "live-" + strconv.FormatInt(s.Started, 10)
			}
		}
		if text != "" || len(msg.Process) > 0 {
			out = append(out, msg)
			remaining -= len(text)
		}
		return true
	}
	var live []remoteStep
	if s.Status == "进行中" || s.Status == "等待中" || s.Status == "待确认" {
		live = remoteProcess(s.Tasks, s.Activities, s.Verification, &s.Partial, grants, root)
	}
	appendText("assistant", s.Partial, 0, live, true)
	for i := len(s.Messages) - 1; i >= max(0, len(s.Messages)-historyPageSize) && remaining > 0; i-- {
		m := s.Messages[i]
		if m.Role != "" || m.Maintenance {
			end--
			continue
		}
		role := "assistant"
		if m.User {
			role = "user"
		}
		body := m.Body
		var steps []remoteStep
		if !m.User {
			steps = remoteProcess(m.Tasks, m.Activities, m.Verification, nil, grants, root)
			if !m.Context {
				body = ""
			}
		}
		if m.User && len(m.ImageIDs) > 0 {
			body = "〔附图 " + strconv.Itoa(len(m.ImageIDs)) + " 张〕\n" + body
		}
		if !appendText(role, body, m.At, steps, false) {
			break
		}
		end--
	}
	slices.Reverse(out)
	return out, end
}
