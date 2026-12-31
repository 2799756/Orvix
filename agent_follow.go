package main

import (
	"fmt"
	"slices"
	"strings"
)

// 队列和引导共用原会话归属与权限校验，普通发送仍由 handle 处理。
func (store *chatStore) handleFollow(s *chatSession, cmd chatCommand, dirs map[string]string) error {
	switch cmd.Action {
	case "steer":
		job := store.jobs[s.ID]
		if s.Approval != "" || s.Interaction != nil || s.Helper != "" || cmd.Request.Helper != "" || cmd.Request.Second != "" || cmd.Request.Plan {
			return fmt.Errorf("待确认、协作或规划消息不能立即补充")
		}
		// 从原队列读取消息和附件，避免前端重复上传或误用新草稿。
		if cmd.QueuedID != 0 {
			i := slices.IndexFunc(s.Follows, func(f followEntry) bool { return f.ID == cmd.QueuedID })
			if i < 0 || s.Follows[0].Paused || cmd.SendID != s.SendID {
				return fmt.Errorf("追加队列已更新")
			}
			if s.Follows[i].Helper != "" || s.Follows[i].Second != "" || s.Follows[i].Plan {
				return fmt.Errorf("协作和规划消息需要独立执行，已保留队列")
			}
			cmd.Request = agentRequest{Project: s.Project, Prompt: s.Follows[i].Prompt}
			if err := store.loadFollowAttachments(s, s.Follows[i], &cmd.Request); err != nil {
				return err
			}
		}
		text := strings.TrimSpace(cmd.Request.Prompt)
		// 队列中已是解码后的原文，提升为引导时不能再次剥离斜杠。
		if cmd.QueuedID == 0 && strings.HasPrefix(text, "/") {
			if !strings.HasPrefix(text, "//") {
				return fmt.Errorf("请用双斜杠发送以 / 开头的正文")
			}
			text = text[1:]
		}
		if job == nil || job.stopping || job.steer == nil || !s.CanSteer || s.Status != "进行中" || s.steering != 0 || cmd.SendID != s.SendID || cmd.FollowID <= 0 || cmd.FollowID <= s.SteerID || !s.belongsTo(dirs) || cmd.Request.Project != s.Project || len(text) > maxChatPromptBytes {
			return fmt.Errorf("当前轮次无法引导，请检查会话状态和消息内容")
		}
		q := agentRequest{ID: s.ID, Project: s.Project, Lead: s.Lead, Helper: s.Helper, Prompt: text, ImageURLs: cmd.Request.images(), AttachedFiles: cmd.Request.AttachedFiles, UploadedFiles: cmd.Request.UploadedFiles}
		if err := q.validate(s.Dir); err != nil {
			return err
		}
		if job.resources != nil {
			q.attachmentOffset = len(job.resources.files)
		}
		block, err := store.fileBlock(&q, s.Dir)
		if err != nil {
			return err
		}
		select {
		case job.steer <- steerInput{resources: q.resources, id: cmd.FollowID, text: text, block: block, label: q.fileLabel(), files: q.UploadedFiles, paths: q.AttachedFiles, images: q.images()}:
			s.steering = cmd.FollowID
			s.steeringQueued = cmd.QueuedID
			s.SteerError = ""
			return nil
		default:
			return fmt.Errorf("正在发送上一条引导")
		}
	case "enqueueFollow":
		q := cmd.Request
		q.AllowSwitch = false
		// 新队列逐条保存用户选择，旧客户端只能继承已有的完全访问。
		mode := cmd.NextPermission
		if mode == "" && q.Permission == "full" && s.fullAccess {
			mode = "full"
		}
		switch mode {
		case "", "read":
			if q.Write || q.Review || q.Permission != "" {
				return fmt.Errorf("只读追加任务不能写入")
			}
		case "review":
			if !q.Review || q.Write || q.Permission != "" || q.Plan || (s.Lead != "Codex" && s.Lead != "Antigravity") {
				return fmt.Errorf("当前会话不支持审核")
			}
		case "auto", "full", "accept-edits":
			if !q.Write || q.Permission != mode || q.Review || q.Plan {
				return fmt.Errorf("追加任务写入权限无效")
			}
		default:
			return fmt.Errorf("未知追加任务权限")
		}
		if text := strings.TrimSpace(q.Prompt); strings.HasPrefix(text, "/") {
			if !strings.HasPrefix(text, "//") {
				return fmt.Errorf("请用双斜杠发送以 / 开头的正文")
			}
			q.Prompt = text[1:]
		}
		if !s.interrupted() || s.SendID != cmd.SendID || cmd.FollowID <= 0 || len(s.Follows) >= 3 || len(s.Follows) > 0 && s.Follows[0].Paused || q.Project != s.Project || q.Lead != "" && q.Lead != s.Lead || q.Compact || len(q.Prompt) > maxChatPromptBytes {
			return fmt.Errorf("追加任务已失效、队列已满或请求无效")
		}
		if s.ParentID > 0 && (q.Helper != "" || q.Second != "") {
			return fmt.Errorf("子线程暂不支持继续派生子任务")
		}
		for _, f := range s.Follows {
			if f.ID == cmd.FollowID {
				return fmt.Errorf("重复追加任务")
			}
		}
		// 主 Agent 固定，本条消息单独决定是否协作及其账号。
		q.ID, q.Lead = s.ID, s.Lead
		if err := store.bindInstances(&q, s); err != nil {
			return err
		}
		if err := q.validate(s.Dir); err != nil {
			return err
		}
		entry := followEntry{ID: cmd.FollowID, Mode: mode, Full: mode == "full", granted: q.Write || q.Review, Prompt: q.Prompt, Plan: q.Plan, Model: q.Model, Effort: q.Effort, ClaudeModel: q.ClaudeModel, AgyModel: q.AgyModel, ClaudeEffort: q.ClaudeEffort, AgyEffort: q.AgyEffort}
		if _, err := store.fileBlock(&q, s.Dir); err != nil {
			return err
		}
		entry.AttachedFiles, entry.UploadedFiles = q.AttachedFiles, q.UploadedFiles
		entry.Helper, entry.Second, entry.FastTier = q.Helper, q.Second, q.FastTier
		entry.PeerProfile, entry.PeerModel = q.PeerProfile, q.PeerModel
		entry.Profile, entry.ClaudeProfile = q.codex.Name, q.claude.Name
		entry.AgyProfile = q.agyProfile
		for _, profile := range []agentProfile{q.codex, q.peer, q.claude} {
			if profile.Name != "" {
				if entry.Bindings == nil {
					entry.Bindings = map[string]string{}
				}
				entry.Bindings[profile.Name] = profile.binding()
			}
		}
		entry.setImages(q.images())
		s.Follows = append(s.Follows, entry)
	case "cancelFollow", "resumeFollow":
		if s.steeringQueued != 0 && s.steeringQueued == cmd.FollowID {
			return fmt.Errorf("该消息正在追加到当前任务")
		}
		// 按编号移除任意待发消息，恢复操作仍限定为队首。
		index := slices.IndexFunc(s.Follows, func(f followEntry) bool { return f.ID == cmd.FollowID })
		if index < 0 || (cmd.Action == "resumeFollow" && index != 0) {
			return fmt.Errorf("追加队列已更新")
		}
		if cmd.Action == "resumeFollow" {
			if !s.Follows[0].Paused || s.interrupted() {
				return fmt.Errorf("当前无法恢复追加任务")
			}
			return store.sendFollow(s)
		}
		paused := s.Follows[0].Paused
		s.Follows = slices.Delete(s.Follows, index, index+1)
		if paused && len(s.Follows) > 0 {
			s.Follows[0].Paused = true
		}
	default:
		return fmt.Errorf("未知追加任务操作")
	}
	return nil
}

// loadFollowAttachments 为排队发送和立即追加加载原消息附件。
func (store *chatStore) loadFollowAttachments(s *chatSession, f followEntry, q *agentRequest) error {
	q.AttachedFiles, q.UploadedFiles = f.AttachedFiles, f.UploadedFiles
	q.ImageURLs = f.images
	if len(f.ImageIDs) > 0 && len(q.ImageURLs) == 0 {
		if store.db == nil || len(f.ImageIDs)+q.fileCount() > maxAttachments {
			return fmt.Errorf("追加图片不可用")
		}
		for _, id := range f.ImageIDs {
			var url string
			if err := store.db.QueryRow("SELECT url FROM chat_images WHERE session_id=? AND id=?", s.ID, id).Scan(&url); err != nil {
				return fmt.Errorf("读取追加图片失败：%w", err)
			}
			q.ImageURLs = append(q.ImageURLs, url)
		}
	}
	return nil
}

// sendFollow 按入队时的权限发送，复用普通发送的上下文与归属校验。
func (store *chatStore) sendFollow(s *chatSession) error {
	f := s.Follows[0]
	dirs := store.roots
	if dirs == nil {
		dirs = map[string]string{s.Project: s.Dir}
		if s.WorktreeDir != "" {
			dirs[s.Project] = s.ProjectRoot
		}
	}
	q := agentRequest{Project: s.Project, Lead: s.Lead, Helper: f.Helper, Second: f.Second, Prompt: f.Prompt, Plan: f.Plan, Model: f.Model, Effort: f.Effort, ClaudeModel: f.ClaudeModel, AgyModel: f.AgyModel, ClaudeEffort: f.ClaudeEffort, AgyEffort: f.AgyEffort,
		PeerProfile: f.PeerProfile, PeerModel: f.PeerModel, Profile: f.Profile, ClaudeProfile: f.ClaudeProfile, agyProfile: f.AgyProfile, FastTier: f.FastTier}
	for name, key := range f.Bindings {
		profile, err := store.profiles.resolve(name)
		if err != nil || profile.binding() != key {
			return fmt.Errorf("排队时选择的实例不可用或已换目录，请编辑后重新发送")
		}
	}
	if err := store.loadFollowAttachments(s, f, &q); err != nil {
		return err
	}
	// 重启后不从磁盘恢复临时写入授权。
	if (f.Full || f.Mode == "auto" || f.Mode == "full" || f.Mode == "review" || f.Mode == "accept-edits") && !f.granted {
		return fmt.Errorf("排队授权已失效，请编辑后重新发送")
	}
	if f.Mode == "auto" || f.Mode == "full" || f.Mode == "accept-edits" {
		q.Write, q.Permission = true, f.Mode
	}
	q.Review = f.Mode == "review"
	if err := store.handle(chatCommand{Action: "send", ID: s.ID, SendID: max(s.SendID+1, f.ID), Request: q}, dirs); err != nil {
		return err
	}
	s.Follows = slices.Delete(s.Follows, 0, 1)
	return nil
}
