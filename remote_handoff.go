package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"orvix/internal/connect"
	"orvix/internal/handoff"
)

func (a *desktopAccount) catalog(w http.ResponseWriter) {
	e := a.endpoint
	if e == nil || !e.validProjects() {
		w.WriteHeader(403)
		return
	}
	out := handoff.Result{}
	for _, p := range e.scopes() {
		row := handoff.Project{ID: p.ID, Name: p.Name}
		for _, s := range e.d.remoteSessionViews(p.ID, "", remoteGrants{}) {
			row.Chats = append(row.Chats, handoff.Chat{ID: s.ID, Title: s.Title, Status: s.Status, Version: s.Version})
		}
		out.Projects = append(out.Projects, row)
	}
	_ = json.NewEncoder(w).Encode(out)
}

type desktopHandoff struct {
	ctx                           context.Context
	action, project, dir, version string
	id                            int
	sendID                        int64
	snapshot                      *handoff.Snapshot
	reply                         chan error
}

func (c *desktopHandoff) execute(store *chatStore, p *workspacePacket, writable bool) error {
	if !writable || c.ctx.Err() != nil {
		return errors.New("当前工作台无法迁移")
	}
	dirs := p.State.dirs
	if c.action == "import" {
		if c.dir == "" || dirs[c.project] != c.dir {
			return errors.New("目标项目已变更")
		}
		if store.activeCount(dirs) >= currentSettings().Privacy.MaxSessions {
			return errors.New("会话已达上限")
		}
		if err := c.snapshot.Validate(); err != nil {
			return err
		}
		s := &chatSession{ID: store.nextSubtaskID(), Project: c.project, Dir: c.dir, Title: c.snapshot.Title, Status: "已完成", Lead: "Codex"}
		for _, m := range c.snapshot.Messages {
			label := "Codex"
			if m.User {
				label = "我"
			}
			s.Messages = append(s.Messages, chatMessage{Label: label, User: m.User, Body: m.Text, At: m.At, Context: true, Done: true})
			s.LastMessageAt = m.At
		}
		store.items = append([]*chatSession{s}, store.items...)
		if err := store.save(); err != nil {
			store.items = store.items[1:]
			return err
		}
		c.id = s.ID
		p.Selected = s.ID
		return nil
	}
	s := store.find(c.id)
	if s == nil || s.SendID != c.sendID || !s.belongsTo(dirs) || s.Project != c.project || s.Dir != c.dir || s.Project == standaloneChat || s.Detached || s.Status == "已归档" || s.ParentID != 0 || s.Parallel != nil || s.WorktreeDir != "" || s.interrupted() || store.jobs[s.ID] != nil || len(s.Follows) > 0 || len(s.ActiveSubtasks) > 0 {
		return errors.New("会话已变化，请选择已停止的普通项目对话")
	}
	if c.action == "archive" {
		if remoteVersion(s) != c.version || s.Title != c.snapshot.Title {
			return errors.New("源对话已变化")
		}
		if err := store.archiveCascade(s, "archive"); err != nil {
			return err
		}
		if err := store.save(); err != nil {
			_ = store.archiveCascade(s, "restore")
			return err
		}
		return nil
	}
	if err := store.ensureBody(s); err != nil {
		return err
	}
	c.version = remoteVersion(s)
	c.snapshot.Title = s.Title
	for _, m := range s.Messages {
		// 迁移后所有消息都会成为有效上下文，不能带回清空前的用户提问。
		if m.Role == "clear" {
			c.snapshot.Messages = nil
			continue
		}
		if (m.User || m.Context) && m.Body != "" {
			c.snapshot.Messages = append(c.snapshot.Messages, handoff.Message{User: m.User, Text: m.Body, At: m.At})
		}
	}
	return c.snapshot.Validate()
}

func (d *dashboard) dispatchHandoff(c *desktopHandoff) error {
	w := d.window
	if w == nil {
		return errors.New("工作台尚未就绪")
	}
	c.reply = make(chan error, 1)
	select {
	case <-w.done:
		return errors.New("工作台已退出")
	case <-c.ctx.Done():
		return c.ctx.Err()
	case w.commands <- chatCommand{handoff: c}:
	}
	select {
	case <-w.done:
		return errors.New("工作台已退出，请检查迁移结果")
	case err := <-c.reply:
		return err
	}
}

func callHub(ctx context.Context, cred connect.Credential, target string, q handoff.Request, out any) error {
	method, path := "GET", "/connect/catalog"
	var body io.Reader
	limit := int64(8 << 20)
	if target != "" {
		method, path = "POST", "/connect/handoff?target="+target
		raw, err := json.Marshal(q)
		if err != nil {
			return err
		}
		if len(raw) > handoff.Limit {
			return errors.New("迁移数据过大")
		}
		body = bytes.NewReader(raw)
		limit = handoff.Limit
	}
	req, err := http.NewRequestWithContext(ctx, method, cred.Origin+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cred.Token)
	req.Header.Set("Origin", cred.Origin)
	req.Header.Set("Content-Type", "application/json")
	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接个人服务器: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var failure handoff.Result
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return errors.New("请确认设备在线，认证和执行服务器均已更新且已允许操作")
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, limit)).Decode(out); err != nil {
		return errors.New("服务器响应不完整，请刷新核对迁移结果")
	}
	return nil
}

var deviceIDPattern = regexp.MustCompile("^[a-f0-9]{32}$")

func (s *remoteServer) workspaces(d *dashboard, r *http.Request) (any, error) {
	var q struct {
		Action, Target, Project, Session, Version string
		SendID                                    int64
	}
	if r.Method != "POST" || decodeBody(r, &q) != nil {
		return nil, errors.New("请求无效")
	}
	s.mu.Lock()
	a := s.account
	if a == nil || s.closed || a.endpoint == nil {
		s.mu.Unlock()
		if q.Action == "list" {
			return object{"linked": false}, nil
		}
		return nil, errors.New("本机尚未连接")
	}
	moving := q.Action == "push" || q.Action == "pull"
	if moving {
		if s.transferring {
			s.mu.Unlock()
			return nil, errors.New("有对话正在迁移")
		}
		s.transferring = true
		defer func() { s.mu.Lock(); s.transferring = false; s.mu.Unlock() }()
	}
	cred := a.Credential
	a.endpoint.mu.Lock()
	access := a.endpoint.access
	a.endpoint.mu.Unlock()
	s.mu.Unlock()
	if access == nil {
		return nil, errors.New("项目授权已变更，请重新连接个人服务器")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	stop := context.AfterFunc(access, cancel)
	defer stop()
	if q.Action == "list" {
		ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
		defer cancel()
		var hosts []handoff.Host
		if err := callHub(ctx, cred, "", handoff.Request{}, &hosts); err != nil {
			return nil, err
		}
		return object{"linked": true, "hosts": hosts, "self": cred.ID}, nil
	}
	if !deviceIDPattern.MatchString(q.Target) || q.Target == cred.ID {
		return nil, errors.New("设备无效")
	}
	if q.Action == "open" {
		args := url.Values{"device": {q.Target}, "project": {q.Project}, "session": {q.Session}}
		return object{}, openURL(cred.Origin + "/?" + args.Encode())
	}
	if !moving {
		return nil, errors.New("未知操作")
	}
	var result handoff.Result
	if q.Action == "push" {
		sid, err := strconv.Atoi(q.Session)
		if err != nil {
			return nil, err
		}
		dir, name := remoteProject(d, q.Project)
		if dir == "" {
			return nil, errors.New("项目不存在")
		}
		c := &desktopHandoff{ctx: ctx, action: "export", project: q.Project, dir: dir, id: sid, sendID: q.SendID, snapshot: &handoff.Snapshot{Name: name, Key: handoff.NewKey()}}
		if err := d.dispatchHandoff(c); err != nil {
			return nil, err
		}
		if err := c.snapshot.Capture(ctx, dir); err != nil {
			return nil, err
		}
		if err := callHub(ctx, cred, q.Target, handoff.Request{Action: "import", Snapshot: c.snapshot}, &result); err != nil {
			return nil, err
		}
		if id, err := strconv.Atoi(result.ID); err != nil || id <= 0 {
			return nil, errors.New("目标未确认接收，已保留源对话")
		}
		digest := c.snapshot.Digest()
		c.snapshot.Files = nil
		if err := c.snapshot.Capture(ctx, dir); err != nil || digest != c.snapshot.Digest() {
			return object{"message": "服务器已接收，但本机文件有变动或无法复核，已保留源对话"}, nil
		}
		c.action = "archive"
		if err := d.dispatchHandoff(c); err != nil {
			return object{"message": "服务器已接收，源对话未归档，请核对两端"}, nil
		}
		return object{"message": "已移至服务器，原对话已归档", "id": result.ID}, nil
	}
	req := handoff.Request{Action: "export", ID: q.Session, Version: q.Version}
	if err := callHub(ctx, cred, q.Target, req, &result); err != nil {
		return nil, err
	}
	snap := result.Snapshot
	if err := snap.Validate(); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	parent := filepath.Join(home, "OrvixProjects")
	if err = os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	dir, err := snap.Materialize(ctx, parent)
	if err != nil {
		return nil, err
	}
	p := Project{ID: id(), Name: snap.Name, Dir: dir}
	if err = d.app.SaveProject(p); err != nil {
		return nil, fmt.Errorf("项目保留在 %s，添加失败: %w", dir, err)
	}
	d.refresh(true)
	if err = d.waitForProject(ctx, p); err != nil {
		return nil, err
	}
	c := &desktopHandoff{ctx: ctx, action: "import", project: p.ID, dir: dir, snapshot: snap}
	if err = d.dispatchHandoff(c); err != nil {
		return nil, fmt.Errorf("已创建本机项目，原对话仍在服务器: %w", err)
	}
	req.Action = "archive"
	req.Digest = snap.Digest()
	var ack handoff.Result
	err = callHub(ctx, cred, q.Target, req, &ack)
	if updateErr := s.includeHandoff(d, a, p); updateErr != nil {
		return object{"message": "已移至本机，请核对服务器归档状态并重新连接本机以更新手机权限", "id": c.id}, nil
	}
	if err != nil || ack.ID != q.Session {
		return object{"message": "已移至本机，服务器归档结果待核对", "id": c.id}, nil
	}
	return object{"message": "已移至本机独立项目，服务器对话已归档", "id": c.id}, nil
}

// Wait for the workspace loop to publish the new project before attaching history.
func (d *dashboard) waitForProject(ctx context.Context, p Project) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ch := make(chan struct{}, 1)
	d.mu.Lock()
	if d.remoteChanges == nil {
		d.remoteChanges = map[chan struct{}]bool{}
	}
	d.remoteChanges[ch] = true
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.remoteChanges, ch); d.mu.Unlock() }()
	for {
		if dir, _ := remoteProject(d, p.ID); dir == p.Dir {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("本机项目尚未就绪，原会话仍在服务器")
		case <-ch:
		}
	}
}

// Replace the immutable project grant instead of changing live streams in place.
func (s *remoteServer) includeHandoff(d *dashboard, a *desktopAccount, p Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.account != a || !a.endpoint.validProjects() {
		return errors.New("个人服务器已断开或项目已变更")
	}
	saved := a.savedAccount
	saved.Projects = append(saved.Projects, remoteScopeRecord{p.ID, p.Dir})
	e, err := prepareAccount(d, saved.Credential.Origin, append(a.endpoint.projectIDs(), p.ID))
	if err != nil {
		return err
	}
	if err = saved.persist(d); err != nil {
		return err
	}
	a.stop()
	s.startAccountLocked(saved, e)
	return nil
}
