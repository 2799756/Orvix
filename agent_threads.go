package main

import (
	"fmt"
	"slices"
	"strings"
)

// nativeOwner 将原生会话限定在同一目录、Agent、账号和实例目录内。
type nativeOwner struct {
	Dir, Lead, Account, Binding string
}

// nativeProgress 记录原生线程已消费的本地消息位置及最近一次窗口用量。
type nativeProgress struct {
	Parts      *contextParts `json:",omitempty"`
	Seen       int
	Size, Used int64
	Model      string
}

// parkedThread 只持久化非活动原生会话，保留各自的累计计费基线。
type parkedThread struct {
	Owner      nativeOwner
	Thread     string
	Baseline   *tokenCount
	ClaudeCost *float64
	Progress   nativeProgress
}

// nativeOwner 返回当前主线程的实际绑定，不使用协作者的账号。
func (s *chatSession) nativeOwner() nativeOwner {
	o := nativeOwner{Dir: s.Dir, Lead: s.Lead}
	switch s.Lead {
	case "Codex":
		o.Account, o.Binding = s.Profile, s.ProfileKey
	case "Claude Code":
		o.Account, o.Binding = s.ClaudeProfile, s.ClaudeKey
	case "Antigravity":
		o.Account = s.AgyProfile
	}
	return o
}

// requestedOwner 使用后端已校验的实例信息定位要恢复的线程。
func requestedOwner(q agentRequest, dir string) nativeOwner {
	o := nativeOwner{Dir: dir, Lead: q.Lead}
	switch q.Lead {
	case "Codex":
		o.Account = q.Profile
		if q.codex.Name != "" {
			o.Binding = q.codex.binding()
		}
	case "Claude Code":
		o.Account = q.ClaudeProfile
		if q.claude.Name != "" {
			o.Binding = q.claude.binding()
		}
	case "Antigravity":
		o.Account = q.agyProfile
	}
	return o
}

// currentNative 兼容旧会话，默认已有原生线程已接收此前全部消息。
func (s *chatSession) currentNative() parkedThread {
	p := nativeProgress{Seen: len(s.Messages)}
	if s.NativeProgress != nil {
		p = *s.NativeProgress
	}
	return parkedThread{s.nativeOwner(), s.Thread, s.Baseline, s.ClaudeCost, p}
}

// selectNative 在入队前检查目标线程归属，避免分支或其他会话并发复用。
func (store *chatStore) selectNative(s *chatSession, q agentRequest, sw switchInfo) (parkedThread, error) {
	t := s.currentNative()
	if sw.switched() {
		o := requestedOwner(q, s.Dir)
		t = parkedThread{Owner: o}
		for _, v := range s.Parked {
			if v.Owner == o && o.Account != "" && v.Progress.Seen >= 0 && v.Progress.Seen <= len(s.Messages) {
				t = v
				break
			}
		}
	}
	if t.Thread != "" {
		for _, other := range store.items {
			if other == s {
				continue
			}
			if other.Lead == q.Lead && (other.Thread == t.Thread || other.PendingSummary == t.Thread) || slices.ContainsFunc(other.Parked, func(v parkedThread) bool { return v.Owner.Lead == q.Lead && v.Thread == t.Thread }) {
				return parkedThread{}, fmt.Errorf("多个会话引用了同一原生线程，请新开会话")
			}
		}
	}
	// 已无增量交接空间时改用有界本地历史，避免用户无法切回目标会话。
	if t.Thread != "" && !q.Compact && t.Progress.Seen >= 0 && t.Progress.Seen < len(s.Messages) &&
		slices.ContainsFunc(s.Messages[t.Progress.Seen:], chatMessage.handoffEligible) && handoffBudget(q, t.Progress) < 2048 {
		t = parkedThread{Owner: t.Owner}
	}
	return t, nil
}

// switchNative 在全部发送校验通过后交换原生线程及其用量，旧账号未绑定时不复用。
func (s *chatSession) switchNative(t parkedThread) {
	old := s.currentNative()
	s.Parked = slices.DeleteFunc(s.Parked, func(v parkedThread) bool { return v.Owner == t.Owner || v.Owner == old.Owner })
	if old.Thread != "" && old.Owner.Account != "" && old.Owner != t.Owner {
		s.Parked = append(s.Parked, old)
	}
	forgetAgent(s.ID)
	s.Lead, s.Thread, s.Baseline, s.ClaudeCost = t.Owner.Lead, t.Thread, t.Baseline, t.ClaudeCost
	s.NativeProgress = nil
	if t.Thread != "" {
		s.NativeProgress = &t.Progress
	}
}

// trimNativeProgress 随历史容量裁剪调整所有游标，包括暂时停用的账号。
func (s *chatSession) trimNativeProgress(n int) {
	if s.NativeProgress != nil {
		s.NativeProgress.Seen = max(0, s.NativeProgress.Seen-n)
	}
	for i := range s.Parked {
		p := &s.Parked[i].Progress
		p.Seen = max(0, p.Seen-n)
	}
}

// handoffBudget 按窗口余量预留当前请求、图片和生成空间，缺少统计时使用字节上限。
func handoffBudget(q agentRequest, p nativeProgress) int {
	const limit = 64000
	if p.Size <= 0 || p.Used < 0 || p.Model != q.choice(q.Lead) {
		return limit
	}
	reserve := len(q.Prompt) + 8192*len(q.images())
	if q.Helper != "" {
		reserve += 21000
	}
	free := p.Size - p.Used - int64(reserve) - min(int64(16000), p.Size/2)
	return int(max(0, min(int64(limit), free)))
}

// includeHandoffImages 只接续最近一轮用户输入及其引导，当前附件优先。
func (store *chatStore) includeHandoffImages(s *chatSession, q *agentRequest, t parkedThread) {
	if q.Compact || q.remote || s.ParentID != 0 || q.Helper != "" || (q.Lead != "Codex" && q.Lead != "Antigravity") {
		return
	}
	start := 0
	if t.Thread != "" {
		start = t.Progress.Seen
		if start < 0 || start >= len(s.Messages) {
			return
		}
	}
	type source struct{ id, url string }
	var sources []source
	for i := len(s.Messages) - 1; i >= start; i-- {
		m := s.Messages[i]
		if !m.User {
			continue
		}
		if !m.handoffEligible() {
			break
		}
		for j := len(m.ImageIDs) - 1; j >= 0; j-- {
			src := source{id: m.ImageIDs[j]}
			if j < len(m.images) {
				src.url = m.images[j]
			}
			sources = append(sources, src)
		}
		if !m.Steer {
			break
		}
	}
	if len(sources) == 0 {
		return
	}
	current := q.images()
	images := slices.Clone(current)
	remaining, queued := maxMessageImageBytes, 2*maxEncodedImages
	for _, item := range store.queue {
		for _, url := range item.images() {
			queued -= len(url)
		}
	}
	imageSize := func(url string) int {
		_, data, _ := strings.Cut(url, ",")
		return len(data)/4*3 - (len(data) - len(strings.TrimRight(data, "=")))
	}
	for _, url := range current {
		remaining -= imageSize(url)
		queued -= len(url)
	}
	for _, src := range slices.Backward(sources) {
		if len(images)+q.fileCount() >= maxAttachments {
			break
		}
		url := src.url
		if url == "" && store.db != nil {
			if err := store.db.QueryRow("SELECT url FROM chat_images WHERE session_id=? AND id=?", s.ID, src.id).Scan(&url); err != nil {
				continue
			}
		}
		if url == "" || len(url) > queued || imageSize(url) > remaining || slices.Contains(images, url) || checkAttachment(url) != nil {
			continue
		}
		images = append(images, url)
		remaining -= imageSize(url)
		queued -= len(url)
	}
	if len(images) > len(current) {
		candidate := *q
		candidate.ImageURL, candidate.ImageURLs = "", images
		if t.Thread != "" && handoffBudget(candidate, t.Progress) < 2048 {
			return
		}
		q.ImageURL, q.ImageURLs = "", images
	}
}

// prepareNativePrompt 只给原生线程补充未接收的对话；协作分派单独使用本地历史。
func (store *chatStore) prepareNativePrompt(s *chatSession, q *agentRequest, sw switchInfo, t parkedThread) {
	current := len(q.images())
	store.includeHandoffImages(s, q, t)
	var note string
	if n := len(q.images()) - current; n > 0 {
		note = fmt.Sprintf("[末尾 %d 张图片来自上一轮，仅供参考]\n", n)
	}
	if t.Thread == "" {
		q.Prompt = note + store.buildLocalContextPrompt(s, *q, s.Dir, sw)
		return
	}
	if q.history != nil {
		for _, m := range s.Messages[:min(len(s.Messages), max(0, t.Progress.Seen))] {
			if m.handoffEligible() && m.Body != "" {
				q.history.Prior++
			}
		}
	}
	q.baseline = t.Baseline
	prompt := q.Prompt
	if !q.Compact && t.Progress.Seen >= 0 && t.Progress.Seen < len(s.Messages) {
		delta := *s
		delta.Messages = s.Messages[t.Progress.Seen:]
		if slices.ContainsFunc(delta.Messages, chatMessage.handoffEligible) {
			budget := handoffBudget(*q, t.Progress)
			prompt = store.contextPrompt(&delta, *q, s.Dir, sw, budget, true)
		}
	}
	if q.Helper == "" {
		q.Thread, q.Prompt = t.Thread, note+prompt
	} else {
		q.summaryThread, q.summaryPrompt = t.Thread, prompt
		q.Prompt = store.buildLocalContextPrompt(s, *q, s.Dir, sw)
	}
}
