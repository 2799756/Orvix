package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"orvix/internal/mobilemodel"
	"orvix/internal/mobiletext"
	"orvix/internal/mobileusage"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	remoteHistoryLimit     = 60
	remoteMessagesMaxBytes = 64 << 10
	remoteSessionsMaxCount = 300
	maxCommandTextBytes    = 64 << 10
)

// remoteMessage and remoteSession match remote_sessions.go, with Version added per M4 contract.
type mobileStep struct {
	id     string
	Text   string `json:"text"`
	Status string `json:"status"`
}
type remoteMessage struct {
	Process []mobileStep `json:"process,omitempty"`
	Live    bool         `json:"live,omitempty"`
	Role    string       `json:"role"`
	Text    string       `json:"text"`
	Time    string       `json:"time"`
}

type remoteSession struct {
	ApprovalID string   `json:"approvalId,omitempty"`
	Approval   string   `json:"approval,omitempty"`
	Questions  []string `json:"questions,omitempty"`
	HasChanges bool     `json:"hasChanges,omitempty"`

	Selection  *mobilemodel.Selection `json:"selection,omitempty"`
	Writes     bool                   `json:"writes,omitempty"`
	ID         string                 `json:"id"`
	Title      string                 `json:"title"`
	Project    string                 `json:"project"`
	Status     string                 `json:"status"`
	Summary    string                 `json:"summary"`
	Time       string                 `json:"time"`
	Version    string                 `json:"version"`
	Messages   []remoteMessage        `json:"messages"`
	Before     int                    `json:"before"`
	HistoryKey string                 `json:"historyKey"`
}

type commandRequest struct {
	Images     []string
	ApprovalID string
	Answers    []string

	Subproject string                 `json:"-"`
	Selection  *mobilemodel.Selection `json:"selection,omitempty"`
	RequestID  string                 `json:"requestId"`
	Action     string                 `json:"action"`
	ID         string                 `json:"id"`
	Version    string                 `json:"version"`
	Text       string                 `json:"text"`
}

type activeRun struct {
	steps   []mobileStep
	device  string
	images  []string
	pending *mobilePrompt

	project    verifiedProject
	selection  mobilemodel.Selection
	model      string
	runID      uint64
	sessionID  string
	version    int64
	opKey      string
	stopOpKeys []string
	partial    string
	stopping   bool
	cancel     context.CancelFunc
	done       chan struct{}
}

type engineStats struct {
	SessionCount int `json:"sessionCount"`
	RunningCount int `json:"runningCount"`
}

type workspaceEngine struct {
	quotaMu     sync.Mutex
	quotaAt     time.Time
	limits      []mobileusage.Limit
	fullDevice  string
	changes     map[string][]mobileChange
	messageText map[string]string

	defaultSubproject string
	cfg               serverConfig
	project           verifiedProject
	store             *stateStore
	auth              *authManager
	audit             *auditLogger
	runner            turnRunner
	now               func() time.Time

	mu          sync.Mutex
	closing     bool
	nextRunID   uint64
	runs        map[string]*activeRun
	subscribers map[chan struct{}]struct{}
}

func newWorkspaceEngine(cfg serverConfig, project verifiedProject, store *stateStore, auth *authManager, audit *auditLogger, runner turnRunner) *workspaceEngine {
	var device []byte
	if cfg.fullAccount() {
		device = []byte("account")
	} else if filepath.IsAbs(cfg.DataDir) {
		path := filepath.Join(cfg.DataDir, "full-device")
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() <= 128 && checkPrivateFilePermissions(path) == nil {
			device, _ = os.ReadFile(path)
		}
	}
	return &workspaceEngine{fullDevice: strings.TrimSpace(string(device)), changes: make(map[string][]mobileChange),
		cfg:         cfg,
		project:     project,
		store:       store,
		auth:        auth,
		audit:       audit,
		runner:      runner,
		now:         time.Now,
		runs:        make(map[string]*activeRun),
		subscribers: make(map[chan struct{}]struct{}),
	}
}

func (e *workspaceEngine) Subscribe() (ch chan struct{}, unsubscribe func()) {
	ch = make(chan struct{}, 1)
	e.mu.Lock()
	e.subscribers[ch] = struct{}{}
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		delete(e.subscribers, ch)
		e.mu.Unlock()
	}
}

func (e *workspaceEngine) notifyLocked() {
	for ch := range e.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (e *workspaceEngine) VerifyProject() error {
	if err := e.project.verifyIntact(); err != nil {
		_, _ = e.auth.Revoke("all")
		e.audit.Log("", e.project.Name, "project_check", e.project.ID, "revoked_dir_changed", "")
		return err
	}
	return nil
}

func (e *workspaceEngine) Stats() engineStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	return engineStats{
		SessionCount: len(e.store.sessions),
		RunningCount: len(e.runs),
	}
}

func (e *workspaceEngine) SessionViews(selected string) []remoteSession {
	return e.projectViews(selected, e.defaultSubproject)
}
func (e *workspaceEngine) projectViews(selected, sub string) []remoteSession {
	e.mu.Lock()
	defer e.mu.Unlock()

	projectName := truncateRunes(remoteText(e.project.Name), 64)
	list := make([]*sessionRecord, 0, len(e.store.sessions))
	for _, s := range e.store.sessions {
		if s.Subproject != sub || s.ProjectID != e.project.ID || s.ProjectDir != e.project.Dir || s.Archived || s.ID == "" {
			continue
		}
		list = append(list, s)
	}

	slices.SortStableFunc(list, func(a, b *sessionRecord) int {
		if (a.Status == "待确认") != (b.Status == "待确认") {
			if a.Status == "待确认" {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.UpdatedAt, a.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(b.ID, a.ID)
	})

	limit := min(remoteSessionsMaxCount, len(list))
	out := make([]remoteSession, 0, limit)
	for _, s := range list[:limit] {
		v := remoteSession{
			ID:       s.ID,
			Title:    truncateRunes(mobiletext.Paths(redactExcerpt(s.Title), s.ProjectDir), 80),
			Project:  projectName,
			Time:     remoteTime(s.UpdatedAt),
			Version:  strconv.FormatInt(s.Version, 10),
			Messages: []remoteMessage{},
		}
		if s.Workspace != "" || s.Subproject != "" {
			v.Project = truncateRunes(remoteText(s.WorkspaceName), 64)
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
		if s.Summary != "" {
			v.Summary = truncateRunes(mobiletext.Paths(redactExcerpt(s.Summary), s.ProjectDir), 80)
		} else {
			switch s.Status {
			case "等待中", "已停止", "超时":
				v.Summary = s.Status
			}
		}

		run := e.runs[s.ID]
		if run != nil && run.pending != nil {
			v.Status = "待回复"
			v.Summary = run.pending.title
		}
		if v.ID == selected {
			v.HasChanges = len(e.changes[s.ID]) > 0
			v.Selection = s.Selection
			if v.Selection == nil {
				pick := e.cfg.defaultSelection()
				v.Selection = &pick
			}
			v.Writes = v.Selection.Write
			partial := ""
			if run != nil {
				partial = run.partial
				if p := run.pending; p != nil {
					v.ApprovalID = p.id
					v.Approval = p.title
					v.Questions = p.questions
				}
			}
			v.Messages, v.Before = e.buildRemoteMessages(s.Messages, partial)
			if run != nil && len(run.steps) > 0 {
				if partial == "" || len(v.Messages) == 0 || v.Messages[len(v.Messages)-1].Role != "assistant" {
					v.Messages = append(v.Messages, remoteMessage{Role: "assistant"})
				}
				last := &v.Messages[len(v.Messages)-1]
				last.Process = slices.Clone(run.steps)
				last.Live = true
			}
			v.HistoryKey = v.Version
			if n := len(v.Messages); n > 0 && v.Status != "已停止" && v.Summary == v.Status {
				v.Summary = truncateRunes(strings.Join(strings.Fields(v.Messages[n-1].Text), " "), 80)
			}
		}
		out = append(out, v)
	}
	return out
}

// Called under e.mu after matching ProjectDir. Keep only the last page of
// redacted text. Live deltas and the byte budget change on each refresh.
func (e *workspaceEngine) buildRemoteMessages(msgs []storedMessage, partial string) ([]remoteMessage, int) {
	n := min(len(msgs), remoteHistoryLimit)
	page := make(map[string]string, n+1)
	out := make([]remoteMessage, 0, n+1)
	remaining := remoteMessagesMaxBytes
	cacheBytes := 2 * remoteMessagesMaxBytes
	appendText := func(m storedMessage) bool {
		text, ok := e.messageText[m.Text]
		if !ok {
			text = mobiletext.Paths(redactExcerpt(m.Text), e.project.Dir)
		}
		if size := len(m.Text) + len(text); size <= cacheBytes {
			page[m.Text] = text
			cacheBytes -= size
		}
		if len(text) > remaining && len(out) > 0 {
			return false
		}
		if text = truncateHeadTailBytes(text, remaining); text != "" {
			role := "assistant"
			if m.Role == "user" {
				role = "user"
			}
			out = append(out, remoteMessage{Role: role, Text: text, Time: remoteTime(m.At), Process: m.Process})
			remaining -= len(text)
		}
		return true
	}
	if partial != "" {
		appendText(storedMessage{Text: partial})
	}
	before := len(msgs)
	for before > len(msgs)-n && remaining > 0 {
		if !appendText(msgs[before-1]) {
			break
		}
		before--
	}
	e.messageText = page
	slices.Reverse(out)
	return out, before
}

func (e *workspaceEngine) history(id, key string, before int, sub string) (map[string]any, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.store.sessions[id]
	if s == nil || s.Subproject != sub || s.ProjectID != e.project.ID || s.ProjectDir != e.project.Dir || s.Archived || key != strconv.FormatInt(s.Version, 10) || before < 1 || before > len(s.Messages) {
		return nil, false
	}
	messages, next := e.buildRemoteMessages(s.Messages[:before], "")
	return map[string]any{"messages": messages, "before": next}, true
}

func (e *workspaceEngine) GetOperation(deviceID, requestID string) (operationView, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	op, ok := e.store.ops[opKey(deviceID, requestID)]
	if !ok {
		return operationView{}, false
	}
	if e.now().Sub(op.CreatedAt) > operationRetention {
		delete(e.store.ops, opKey(deviceID, requestID))
		return operationView{}, false
	}
	return op.view(), true
}

func validateCommandRequest(req *commandRequest) string {
	req.RequestID = strings.TrimSpace(req.RequestID)
	req.Action = strings.TrimSpace(req.Action)
	req.ID = strings.TrimSpace(req.ID)
	req.Version = strings.TrimSpace(req.Version)
	req.Text = strings.TrimSpace(req.Text)

	if !validRequestID(req.RequestID) {
		return "缺少或无效的 requestId"
	}
	switch req.Action {
	case "new":
		if req.ID != "" || req.Version != "" {
			return "新建任务不能指定会话 id 或 version"
		}
	case "send", "stop":
		if !isPositiveIntID(req.ID) {
			return "无效的会话 id"
		}
		if req.Version == "" {
			return "缺少会话 version"
		}
		if req.Action == "stop" && req.Text != "" {
			return "停止命令不能包含正文"
		}
	default:
		return "不支持的操作类型"
	}
	if req.Action != "stop" && ((req.Text == "" && len(req.Images) == 0) || len(req.Text) > maxCommandTextBytes || strings.ContainsRune(req.Text, 0)) {
		return "消息内容为空或超过长度限制"
	}
	return ""
}

func isPositiveIntID(s string) bool {
	if s == "" {
		return false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == s
}

func (e *workspaceEngine) ExecuteCommand(dev authenticatedDevice, req commandRequest) (sessionID string, status int, errMsg string) {
	if err := e.VerifyProject(); err != nil {
		return "", http.StatusUnauthorized, "授权项目目录已失效，请重新检查"
	}
	if !dev.CanWrite {
		e.audit.Log(dev.ID, e.project.Name, "cmd_"+req.Action, req.ID, "forbidden_readonly", req.RequestID)
		return "", http.StatusForbidden, "当前设备仅允许只读查看"
	}
	if !validRequestID(req.RequestID) {
		return "", 400, "无效请求编号"
	}
	if len(req.Images) > 0 && (req.Action != "new" && req.Action != "send" || !validPhotos(req.Images)) {
		return "", 400, "图片格式或大小无效"
	}
	if req.Action == "answer" || req.Action == "deny" || req.Action == "approve" || req.Action == "reject" {
		return e.reply(dev, req)
	}
	if req.Action == "start" || req.Action == "restart" || req.Action == "stopService" {
		return e.controlService(dev, req)
	}
	if msg := validateCommandRequest(&req); msg != "" {
		return "", http.StatusBadRequest, msg
	}
	if !e.auth.AllowCommand(dev.ID) {
		e.audit.Log(dev.ID, e.project.Name, "cmd_"+req.Action, req.ID, "rate_limited", req.RequestID)
		return "", http.StatusTooManyRequests, "请求过于频繁，请稍后重试"
	}

	payload := req.Text
	for _, img := range req.Images {
		payload += "\x00image:" + img
	}
	if req.Subproject != "" {
		payload += "\x00project:" + req.Subproject
	}
	if req.Selection != nil {
		if req.Action == "stop" {
			return "", 400, "停止不能指定模型"
		}
		payload += fmt.Sprintf("\x00%s:%s:%t", req.Selection.ID, req.Selection.Effort, req.Selection.Write)
		if req.Selection.Mode != "" {
			payload += "\x00mode:" + req.Selection.Mode
		}
	}
	digest := commandDigest(req.Action, req.ID, req.Version, payload)
	key := opKey(dev.ID, req.RequestID)

	e.mu.Lock()
	if dev.Ctx != nil && dev.Ctx.Err() != nil {
		e.mu.Unlock()
		return "", 401, "授权已失效"
	}
	if e.closing {
		e.mu.Unlock()
		return "", http.StatusServiceUnavailable, "服务正在停止"
	}

	now := e.now()
	if existing, ok := e.store.ops[key]; ok {
		if now.Sub(existing.CreatedAt) <= operationRetention {
			if existing.Digest != digest {
				e.mu.Unlock()
				e.audit.Log(dev.ID, e.project.Name, "cmd_"+req.Action, req.ID, "conflict_request_id", req.RequestID)
				return "", http.StatusConflict, "重复的 requestId 与原请求内容不一致"
			}
			sid := existing.SessionID
			e.mu.Unlock()
			e.audit.Log(dev.ID, e.project.Name, "cmd_"+req.Action, sid, "idempotent_replay", req.RequestID)
			return sid, http.StatusOK, ""
		}
		delete(e.store.ops, key)
	}

	var model string
	if req.Action != "stop" {
		pick := e.cfg.defaultSelection()
		prior := e.store.sessions[req.ID]
		if prior != nil && prior.Selection != nil {
			pick = *prior.Selection
		}
		if req.Selection != nil {
			if prior != nil && pick.Write != req.Selection.Write && !e.full(dev) {
				e.mu.Unlock()
				return "", 403, "不能更改已有会话的写入权限"
			}
			pick = *req.Selection
		}
		if prior != nil && prior.Selection != nil && prior.Selection.Mode != "" && !e.full(dev) {
			e.mu.Unlock()
			return "", 403, "此会话需要原设备授权"
		}
		m, ok := e.cfg.modelCatalog().Resolve(pick)
		if ok && m.Agent == "Claude Code" && (!e.full(dev) || len(req.Images) != 0 || pick.Write && pick.Mode != "full") {
			e.mu.Unlock()
			return "", 403, "Claude Code 需要已授权设备和支持的权限"
		}
		if pick.Mode != "" {
			if !ok || !e.full(dev) || !slices.Contains(m.Modes, pick.Mode) || pick.Write != (pick.Mode != "read") {
				e.mu.Unlock()
				return "", 403, "访问权限未授权"
			}
		}
		var err error
		model, err = e.cfg.modelFor(pick)
		if err != nil {
			e.mu.Unlock()
			return "", 400, err.Error()
		}
		req.Selection = &pick
	}
	rec := e.store.sessions[req.ID]
	if req.Action != "new" {
		if rec == nil || rec.Subproject != req.Subproject || rec.ProjectID != e.project.ID || rec.ProjectDir != e.project.Dir || rec.Archived {
			e.mu.Unlock()
			return "", http.StatusNotFound, "会话不存在"
		}
		if req.Action == "send" && (e.runs[rec.ID] != nil || rec.Status == "进行中" || rec.Status == "等待中") {
			e.mu.Unlock()
			return "", http.StatusConflict, "会话正在运行，请等待完成或先停止"
		}
		if strconv.FormatInt(rec.Version, 10) != req.Version {
			e.mu.Unlock()
			if req.Action == "stop" {
				return "", http.StatusConflict, "会话轮次已变化，请刷新"
			}
			return "", http.StatusConflict, "会话状态已更新，请刷新后重试"
		}
	}
	op := &operationRecord{
		DeviceID: dev.ID, RequestID: req.RequestID, Action: req.Action, Digest: digest,
		SessionID: req.ID, Version: req.Version, Status: "stopping",
		CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	if req.Action == "stop" {
		run := e.runs[rec.ID]
		if run == nil || run.version != rec.Version {
			e.mu.Unlock()
			return "", http.StatusConflict, "当前会话未在运行"
		}
		if run.selection.Mode != "" && !e.full(dev) {
			e.mu.Unlock()
			return "", 403, "此会话需要原设备授权"
		}
		e.store.ops[key] = op
		if err := e.store.saveOperations(); err != nil {
			delete(e.store.ops, key)
			e.mu.Unlock()
			return "", http.StatusInternalServerError, "记录停止操作失败"
		}
		run.stopping = true
		rec.Summary = "正在停止"
		run.stopOpKeys = append(run.stopOpKeys, key)
		cancel := run.cancel
		e.notifyLocked()
		e.mu.Unlock()

		cancel()
	} else {
		if len(e.runs) >= e.cfg.MaxConcurrentRuns {
			e.mu.Unlock()
			return "", http.StatusTooManyRequests, "当前运行任务已达上限，请稍后再试"
		}
		var project verifiedProject
		var prev sessionRecord
		nowMs := now.UnixMilli()
		if req.Action == "new" {
			var ok bool
			project, ok = e.subproject(req.Subproject)
			if !ok {
				e.mu.Unlock()
				return "", 409, "项目已变更，请刷新后重试"
			}
			rec = &sessionRecord{
				ID: e.store.nextSessionID(), ProjectID: e.project.ID, ProjectDir: e.project.Dir,
				Title: sessionTitleFromPrompt(req.Text), CreatedAt: nowMs, Subproject: req.Subproject,
			}
			if req.Subproject != "" {
				rec.WorkspaceName = project.Name
			}
			e.store.sessions[rec.ID] = rec
		} else {
			var err error
			project, err = e.sessionProject(rec)
			if err != nil || (rec.Workspace != "" && project.verifyIntact() != nil) {
				e.mu.Unlock()
				return "", http.StatusConflict, "迁移项目目录已变更，请核对后重试"
			}
			prev = *rec
			if !e.cfg.sameRunner(rec.Selection, *req.Selection) {
				rec.CodexThread = ""
				rec.LastTokens = nil
			}
		}
		rec.Selection = req.Selection
		rec.Version++
		rec.Status = "进行中"
		rec.Summary = ""
		rec.UpdatedAt = nowMs
		e.store.appendMessage(rec, "user", req.Text, nowMs)
		op.SessionID, op.Version, op.Status = rec.ID, strconv.FormatInt(rec.Version, 10), "running"
		e.store.ops[key] = op
		rollback := func() {
			delete(e.store.ops, key)
			if req.Action == "new" {
				delete(e.store.sessions, rec.ID)
			} else {
				*rec = prev
			}
		}
		if err := e.store.saveSessions(); err != nil {
			rollback()
			e.mu.Unlock()
			return "", http.StatusInternalServerError, "保存会话失败"
		}
		if err := e.store.saveOperations(); err != nil {
			rollback()
			_ = e.store.saveSessions()
			e.mu.Unlock()
			return "", http.StatusInternalServerError, "记录操作失败"
		}
		prompt := req.Text
		if rec.CodexThread == "" && len(prev.Messages) > 0 {
			prompt = continuation(prev.Messages, prompt)
		}
		e.startRunLocked(rec, project, dev.ID, req.Images, key, prompt, rec.CodexThread, model)
		e.notifyLocked()
		e.mu.Unlock()
	}
	e.audit.Log(dev.ID, e.project.Name, req.Action, op.SessionID, "accepted", req.RequestID)
	return op.SessionID, http.StatusOK, ""
}

func (e *workspaceEngine) startRunLocked(rec *sessionRecord, project verifiedProject, device string, images []string, opKey, prompt, threadID, model string) {
	e.nextRunID++
	var runCtx context.Context
	var cancel context.CancelFunc
	if e.cfg.TurnTimeout > 0 {
		runCtx, cancel = context.WithTimeout(context.Background(), e.cfg.TurnTimeout)
	} else {
		runCtx, cancel = context.WithCancel(context.Background())
	}
	delete(e.changes, rec.ID)
	run := &activeRun{
		device: device, images: images,
		project:   project,
		selection: *rec.Selection, model: model,
		runID:     e.nextRunID,
		sessionID: rec.ID,
		version:   rec.Version,
		opKey:     opKey,
		cancel:    cancel,
		done:      make(chan struct{}),
	}
	e.runs[rec.ID] = run
	go e.runTurn(runCtx, run, prompt, threadID)
}

func (e *workspaceEngine) runTurn(ctx context.Context, run *activeRun, prompt, threadID string) {
	defer func() {
		run.cancel()
		close(run.done)
	}()

	sandbox := "read-only"
	if run.selection.Write {
		sandbox = "workspace-write"
	}
	runner := e.runner
	selected, _ := e.cfg.modelCatalog().Resolve(run.selection)
	if selected.Agent == "Claude Code" {
		runner = claudeRunner{bin: e.cfg.ClaudeBin}
	}
	if selected.Agent == "Antigravity" {
		runner = agyRunner{home: selected.Profile, bin: "agy"}
	}
	var before map[string]string
	if run.selection.Write && e.fullDevice == run.device {
		before = snapshot(ctx, run.project)
	}
	res, err := runner.RunTurn(ctx, codexTurnRequest{
		Step: func(id, title, status string) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.runs[run.sessionID] != run {
				return
			}
			for i := range run.steps {
				if id != "" && run.steps[i].id == id {
					run.steps[i].Status = status
					e.notifyLocked()
					return
				}
			}
			if len(run.steps) >= 32 {
				run.steps = run.steps[1:]
			}
			if title == "" {
				title = "调用工具"
			}
			run.steps = append(run.steps, mobileStep{id, truncateHeadTailBytes(mobiletext.Paths(redactExcerpt(title), run.project.Dir), 2048), status})
			e.notifyLocked()
		},
		Mode: run.selection.Mode, Images: run.images, Ask: func(title string, q []string) mobileReply { return e.ask(ctx, run, title, q) },
		Project: run.project,
		Prompt:  prompt,
		Thread:  threadID,
		Sandbox: sandbox,
		Model:   run.model,
		Effort:  run.selection.Effort,
		OnThread: func(tid string) {
			if tid == "" {
				return
			}
			e.mu.Lock()
			if cur := e.runs[run.sessionID]; cur == run {
				if rec := e.store.sessions[run.sessionID]; rec != nil {
					rec.CodexThread = tid
				}
			}
			e.mu.Unlock()
		},
		OnDelta: func(partial string) {
			e.mu.Lock()
			if cur := e.runs[run.sessionID]; cur == run {
				run.partial = partial
				e.notifyLocked()
			}
			e.mu.Unlock()
		},
	})
	turnTimedOut := ctx.Err() == context.DeadlineExceeded

	var changes []mobileChange
	if before != nil {
		changes = compareFiles(before, snapshot(ctx, run.project))
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.runs[run.sessionID] != run {
		return
	}
	delete(e.runs, run.sessionID)
	if len(changes) > 0 {
		if len(e.changes) >= 16 {
			oldest := ""
			for id := range e.changes {
				if e.store.sessions[id] == nil {
					oldest = id
					break
				}
				if oldest == "" || e.store.sessions[id].UpdatedAt < e.store.sessions[oldest].UpdatedAt {
					oldest = id
				}
			}
			delete(e.changes, oldest)
		}
		e.changes[run.sessionID] = changes
	}

	rec := e.store.sessions[run.sessionID]
	now := e.now()
	nowMs := now.UnixMilli()

	var opStatus, opErr, auditResult string
	if rec != nil {
		rec.recordUsage(now, res)
		if err == nil {
			if res.ThreadID != "" {
				rec.CodexThread = res.ThreadID
			}
			e.store.appendMessage(rec, "assistant", res.Text, nowMs)
			rec.Status = "已完成"
			rec.Summary = ""
			rec.Version++
			rec.UpdatedAt = nowMs
			opStatus = "completed"
			auditResult = "completed"
		} else if run.stopping || (!turnTimedOut && errors.Is(err, context.Canceled)) {
			if strings.TrimSpace(run.partial) != "" {
				e.store.appendMessage(rec, "assistant", run.partial, nowMs)
			}
			rec.Status = "已停止"
			rec.Summary = "已停止"
			rec.Version++
			rec.UpdatedAt = nowMs
			opStatus = "stopped"
			auditResult = "stopped"
		} else if turnTimedOut || errors.Is(err, context.DeadlineExceeded) {
			if strings.TrimSpace(run.partial) != "" {
				e.store.appendMessage(rec, "assistant", run.partial, nowMs)
			}
			rec.Status = "超时"
			rec.Summary = "超时"
			rec.Version++
			rec.UpdatedAt = nowMs
			opStatus = "failed"
			opErr = "执行超时"
			if turnTimedOut {
				rec.Summary = "已达单轮超时上限"
				opErr = rec.Summary
			}
			auditResult = "timeout"
		} else {
			if strings.TrimSpace(run.partial) != "" {
				e.store.appendMessage(rec, "assistant", run.partial, nowMs)
			}
			errText := truncateRunes(remoteText(err.Error()), 200)
			if errText == "" {
				errText = "执行失败"
			}
			rec.Status = "失败"
			rec.Summary = errText
			rec.Version++
			rec.UpdatedAt = nowMs
			opStatus = "failed"
			opErr = errText
			auditResult = "failed"
		}
		if n := len(rec.Messages); n > 0 && rec.Messages[n-1].Role == "assistant" {
			for i := range run.steps {
				if run.steps[i].Status == "running" {
					run.steps[i].Status = "skipped"
				}
			}
			rec.Messages[n-1].Process = run.steps
		}
		verStr := strconv.FormatInt(rec.Version, 10)
		if op, ok := e.store.ops[run.opKey]; ok {
			op.Status = opStatus
			op.Error = opErr
			op.Version = verStr
			op.UpdatedAt = now.UTC()
		}
		for _, sk := range run.stopOpKeys {
			if stopOp, ok := e.store.ops[sk]; ok {
				stopOp.Status = opStatus
				stopOp.Error = opErr
				stopOp.Version = verStr
				stopOp.UpdatedAt = now.UTC()
			}
		}
		if err := e.store.saveSessions(); err != nil {
			rec.Status, rec.Summary = "失败", "主机未能保存本轮记录，请检查数据目录"
			auditResult = "session_save_failed"
			if op := e.store.ops[run.opKey]; op != nil {
				op.Status = "unknown"
				op.Error = rec.Summary
			}
		}
		if err := e.store.saveOperations(); err != nil {
			auditResult = "operation_save_failed"
		}
		e.auth.notifyMobile(rec.Status)
		e.audit.Log("", e.project.Name, "turn_end", rec.ID, auditResult, "")
	}
	e.notifyLocked()
}

// Shutdown cancels all running Codex turns and waits for child process groups to exit cleanly.
func (e *workspaceEngine) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	e.closing = true
	active := make([]*activeRun, 0, len(e.runs))
	for _, run := range e.runs {
		run.stopping = true
		active = append(active, run)
	}
	e.mu.Unlock()

	for _, run := range active {
		run.cancel()
	}
	for _, run := range active {
		select {
		case <-run.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	e.mu.Lock()
	_ = e.store.saveSessions()
	_ = e.store.saveOperations()
	e.mu.Unlock()
	return nil
}
