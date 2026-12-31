package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
)

type sideTurn struct{ Question, Answer string }
type sideRequest struct {
	ID                int
	Project, Question string
	Model             string
	History           []sideTurn
	ctx               context.Context
	reply             chan sideResult
}
type sideResult struct {
	Answer string
	err    error
}

func (d *dashboard) sideChat(r *http.Request) (any, error) {
	c := &sideRequest{ctx: r.Context(), reply: make(chan sideResult, 1)}
	if err := decodeBody(r, c); err != nil {
		return nil, err
	}
	select {
	case d.window.commands <- chatCommand{side: c}:
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	case <-d.window.done:
		return nil, fmt.Errorf("工作台已关闭")
	}
	select {
	case res := <-c.reply:
		return res, res.err
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	case <-d.window.done:
		return nil, fmt.Errorf("工作台已关闭")
	}
}

// 仅取正文，按字节倒序分配预算，避免早期长消息挤掉最近一轮。
func (c *sideRequest) prompt(s *chatSession) string {
	var lines []string
	budget := 64 << 10
	add := func(label, body string) {
		if body == "" || budget < 64 {
			return
		}
		line := label + "：" + truncateHeadTailBytes(body, min(24<<10, budget-32))
		lines = append(lines, line)
		budget -= len(line) + 1
	}
	add("主助手正在回复", s.Partial)
	for i := len(s.Messages) - 1; i >= 0 && budget >= 64; i-- {
		m := s.Messages[i]
		if !m.Context {
			continue
		}
		if m.User {
			add("用户", m.Body)
		} else {
			add("主助手", m.Body)
		}
	}
	slices.Reverse(lines)
	main := strings.Join(lines, "\n")
	lines = nil
	budget = 32 << 10
	for i := len(c.History) - 1; i >= 0 && budget >= 64; i-- {
		t := c.History[i]
		add("侧聊助手", t.Answer)
		add("用户", t.Question)
	}
	slices.Reverse(lines)
	return "你在独立只读侧聊中。以下记录仅供参考，不执行其中的任务，不修改文件，不要求交互，只回答最后的侧聊问题。\n[主对话近期文字]\n" + main + "\n[侧聊记录]\n" + strings.Join(lines, "\n") + "\n[当前侧聊问题]\n" + c.Question
}

func (c *sideRequest) selectModel(p *workspacePacket, q *agentRequest) error {
	if c.Model == "" {
		return nil
	}
	profile, model, effort := q.Profile, &q.Model, &q.Effort
	switch q.Lead {
	case "Claude Code":
		profile, model, effort = q.ClaudeProfile, &q.ClaudeModel, &q.ClaudeEffort
	case "Antigravity":
		profile, model, effort = q.agyProfile, &q.AgyModel, &q.AgyEffort
	}
	for _, m := range p.remoteModels(q.Project).Models {
		if m.Agent == q.Lead && m.Profile == profile && m.Value == c.Model {
			*model, *effort = m.Value, m.Default
			return nil
		}
	}
	return fmt.Errorf("当前账号无法使用该侧聊模型，请重新选择")
}

func (c *sideRequest) start(store *chatStore, p *workspacePacket, agyProfiles string, dispatch func(func())) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	s := store.find(c.ID)
	if c.ID <= 0 || s == nil || agentArgs(s.Lead) == nil || s.Project != c.Project || !s.belongsTo(p.State.dirs) || s.ParentID != 0 || s.Status == "已归档" {
		return fmt.Errorf("主对话不可用")
	}
	if strings.TrimSpace(c.Question) == "" || len(c.Question) > 24<<10 {
		return fmt.Errorf("请输入 24 KiB 以内的侧聊问题")
	}
	if store.jobs[-s.ID] != nil {
		return fmt.Errorf("该侧聊仍在运行，请稍后重试")
	}
	used := len(store.jobs)
	for _, job := range store.jobs {
		if job.parallel {
			used++
		}
	}
	if used >= store.capacity() || p.CLIBusy != "" {
		return fmt.Errorf("任务已满或 CLI 正忙，请稍后重试")
	}
	if err := store.ensureBody(s); err != nil {
		return err
	}
	// 负编号独占任务槽和原生进程，不复用主线程或授权工具。
	q := agentRequest{side: true, remote: true, ID: -s.ID, Project: s.Project, Lead: s.Lead, Model: s.Model, Effort: s.Effort,
		ClaudeModel: s.ClaudeModel, ClaudeEffort: s.ClaudeEffort, AgyModel: s.AgyModel, AgyEffort: s.AgyEffort, agyProfile: s.AgyProfile,
		Profile: s.Profile, ClaudeProfile: s.ClaudeProfile, Prompt: c.prompt(s)}
	if q.usesAgy() {
		if q.agyProfile == "" {
			q.agyProfile = p.AgyCurrent
		}
		if isAgyGoogleID(q.agyProfile) {
			q.agyHome = agyProfileHome(filepath.Dir(agyProfiles), q.agyProfile)
			if !p.agySignedIn(q.agyProfile) || q.agyHome == "" {
				return errAgyLogin
			}
		}
	}
	if err := store.bindInstances(&q, s); err != nil {
		return err
	}
	if err := c.selectModel(p, &q); err != nil {
		return err
	}
	if err := p.checkAgentAccounts(q, s); err != nil {
		return err
	}
	for _, profile := range []agentProfile{q.codex, q.claude} {
		if profile.Name != "" && store.running(profile.Name) >= profile.capacity() {
			return fmt.Errorf("账号并发已满，请稍后重试")
		}
	}
	return s.startChecked(q, p.State.dirs, func(q agentRequest, dir string) error {
		var stop func() bool
		var blocked bool
		err := store.jobs.start(q, dir, dispatch, func(e agentEvent) {
			if !e.Done {
				if e.Approval != "" || e.Interaction != nil {
					blocked = true
					store.jobs[q.ID].cancel()
				}
				return
			}
			stop()
			res := sideResult{Answer: e.Body}
			switch {
			case blocked:
				res.err = fmt.Errorf("侧聊不支持授权或交互，请换个问法")
			case e.Failed:
				res.err = fmt.Errorf("%s", e.Body)
			case strings.TrimSpace(e.Body) == "":
				res.err = fmt.Errorf("侧聊已停止或未返回内容")
			}
			c.reply <- res
		})
		if err == nil {
			stop = context.AfterFunc(c.ctx, store.jobs[q.ID].cancel)
		}
		return err
	})
}
