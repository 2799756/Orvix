package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const peerGuidance = "用户明确要求调用模型或委派时，用 orvix_list_agents 查账号及其模型 ID，Gemini 也查 Antigravity。按模型名或唯一词首缩写匹配，HY 优先匹配 Hydrogen，仅在无匹配时考虑唯一的 High 型号。不唯一先询问，不换账号或模型。用 orvix_delegate 直接发送简短任务，复核后只答结果，转发保留原回复。仅要求派活时选相关只读检查。讨论、否定、引用时不派发。"

func peerToolDefs() []mcpToolDef {
	profile := object{"type": "string", "description": "Orvix 账号名，如 Codex4"}
	return []mcpToolDef{
		{"orvix_list_agents", "查询 Codex、Claude Code 账号和当前 Antigravity。指定 profile 读取模型 ID。", object{"type": "object", "properties": object{"profile": profile}, "additionalProperties": false}},
		{"orvix_delegate", "按用户授权派发一个独立子线程，等待并返回结果。串行调用，勿传入凭据或无关历史。", object{"type": "object", "properties": object{"profile": profile, "model": object{"type": "string", "description": "目录中的完整模型 ID"}, "task": object{"type": "string", "description": "具体任务、必要背景和约束"}, "write": object{"type": "boolean", "description": "仅用户授权修改时开启，默认只读"}}, "required": []string{"profile", "model", "task"}, "additionalProperties": false}},
	}
}

type peerInput struct {
	Profile, Model, Task string
	Write                bool
	delegate             bool
}
type peerReply struct {
	account string
	text    string
	err     error
	pending bool
	id      int
	request agentRequest
}

// preparePeer 只在工作台事件循环中执行。账号校验、占位和子线程落库使用同一份状态。
func (store *chatStore) preparePeer(q agentRequest, job *agentJob, in peerInput, catalogs map[string]instanceCatalog, health map[string]profileStatus, load func(string, bool), packet *workspacePacket) peerReply {
	fail := func(msg string) peerReply { return peerReply{err: fmt.Errorf("%s", msg)} }
	parent := store.find(q.ID)
	if job == nil || store.jobs[q.ID] != job || job.stopping || parent == nil || parent.ParentID != 0 || parent.Project != q.Project || parent.Dir != job.dir {
		return fail("主任务已失效")
	}
	var names []string
	var account string
	for _, p := range store.profiles {
		if p.Disabled || health[p.Name].Authenticating {
			continue
		}
		names = append(names, p.Name)
		if strings.EqualFold(p.Name, in.Profile) {
			account = p.Name
		}
	}
	const agy = "Antigravity"
	isAgy := false
	if packet != nil && packet.AgyCurrent != "" && !isAgyAccountAction(packet.CLIBusy) && !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, agy) }) {
		if id, err := packet.resolveAgyAccount(parent, "", false); err == nil && id == packet.AgyCurrent {
			names = append(names, agy)
			if strings.EqualFold(in.Profile, agy) {
				account, isAgy = agy, true
				q.agyProfile = id
				q.agyHome = agyProfileHome(filepath.Dir(store.file), id)
			}
		}
	}
	if !in.delegate && in.Profile == "" {
		b, _ := json.Marshal(names)
		return peerReply{text: string(b)}
	}
	var models []string
	var p agentProfile
	var defaultModel string
	switch {
	case account == "":
		return fail("账号不可用，请查询 orvix_list_agents")
	case isAgy:
		c := packet.AgyCatalog
		if c == nil || len(c.Models) == 0 || packet.AgyError != "" {
			return fail("Antigravity 模型目录不可用，请刷新")
		}
		if isAgyGoogleID(q.agyProfile) && q.agyHome == "" {
			return fail("Antigravity 账号目录不可用")
		}
		q.Helper, q.AgyModel, q.AgyEffort = agy, in.Model, ""
		models, defaultModel = c.Models, c.DefaultModel
		if in.delegate && !validSlug(in.Model) {
			return fail("模型 ID 无效")
		}
	default:
		var err error
		p, err = store.profiles.resolve(account)
		if err != nil {
			return fail("账号不可用，请查询 orvix_list_agents")
		}
		defaultModel = p.Model
		if p.Claude {
			q.Helper, q.claude, q.ClaudeProfile, q.ClaudeModel, q.ClaudeEffort = "Claude Code", p, account, in.Model, ""
			models = []string{"sonnet", "opus", "haiku"}
			if p.Model != "" && !slices.Contains(models, p.Model) {
				models = append(models, p.Model)
			}
		} else {
			q.Helper, q.peer, q.PeerProfile, q.PeerModel = "Codex", p, account, in.Model
			catalog := catalogs[account]
			if len(catalog.Models) == 0 {
				if catalog.Error != "" {
					return fail("无法读取该账号的模型，请刷新模型目录")
				}
				load(account, false)
				return peerReply{pending: true}
			}

			for _, m := range catalog.Models {
				if validCodexModel(m.Model) {
					models = append(models, m.Model)
					if m.IsDefault && defaultModel == "" {
						defaultModel = m.Model
					}
				}
			}
		}
	}
	if !in.delegate {
		b, _ := json.Marshal(object{"profile": account, "agent": q.Helper, "models": models, "default": defaultModel})
		return peerReply{text: string(b)}
	}
	if !slices.Contains(models, in.Model) {
		return fail("该账号没有此模型，请查询完整模型 ID，禁止自动切换")
	}
	if in.Write && !q.Write {
		return fail("本轮只读，不能委派写入")
	}
	free := store.capacity() - len(store.jobs)
	for _, j := range store.jobs {
		if j.parallel {
			free--
		}
	}
	if free <= 0 || !isAgy && store.running(account) >= p.capacity() || job.peer != "" {
		return fail("没有可用子线程名额，请稍后重试")
	}

	q.FastTier = ""
	q.ImageURL, q.ImageURLs, q.AttachedFiles, q.UploadedFiles, q.resources, q.history = "", nil, nil, nil, nil, nil
	q.peerAccess, q.predict, q.onMissingThread = nil, false, nil
	if !in.Write {
		q.Write, q.Review, q.Permission = false, false, ""
	}
	prompt := helperPrompt(in.Task, q.childTurn(q.Helper).Write)
	ids := store.createSubtasks(q.ID, q, []subtaskSpec{{Agent: q.Helper, SubTask: truncateRunes(in.Task, 36), Prompt: in.Task}})
	if len(ids) != 1 {
		return fail("创建子线程失败")
	}
	job.peer, job.parallel, job.delegating = account, true, true
	job.agy = isAgy
	return peerReply{id: ids[0], account: account, request: q, text: prompt}
}

type peerCallKey struct{}

func newPeerTools(parent context.Context, q agentRequest, job *agentJob, dir string, dispatch func(func()), call agentCall, emit func(agentEvent), clean func(string) string) *peerTools {
	ctx, cancel := context.WithCancel(parent)
	p := &peerTools{ctx: ctx, cancel: cancel, clean: clean}
	p.access = func(ctx context.Context, in peerInput) peerReply {
		// 接单后即使 HTTP 请求中断，也要接收编号并结束对应子线程。
		var once sync.Once
		reply := make(chan peerReply, 1)
		dispatch(func() {
			once.Do(func() { reply <- q.peerAccess(job, in) })
		})
		select {
		case r := <-reply:
			return r
		case <-ctx.Done():
			once.Do(func() { reply <- peerReply{err: ctx.Err()} })
			return <-reply
		}
	}
	p.run = func(ctx context.Context, r peerReply) (string, error) {
		defer dispatch(func() { job.peer, job.parallel, job.delegating, job.agy = "", false, false, false })
		name := r.request.Helper
		model := r.request.forHelper(name).choice(name)
		emit(agentEvent{ID: q.ID, subtasks: []int{r.id}})
		emit(agentEvent{ID: r.id, Agent: name, Stage: "正在启动", Model: model})
		child := context.WithValue(withSubtaskTarget(ctx, r.id), peerCallKey{}, r.request)
		var body string
		err := ctx.Err()
		if err == nil {
			body, err = call(child, name, dir, r.text)
		}
		event := agentEvent{ID: r.id, Agent: name, Stage: "回答", Done: true, Body: clean(body)}
		if ctx.Err() != nil {
			event.Stage, event.Body, err = "已停止", "", ctx.Err()
		} else if err != nil {
			event.Failed, event.Body = true, clean(err.Error())
			err = fmt.Errorf("子线程 %d 执行失败：%s", r.id, event.Body)
		}
		emit(event)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Orvix 子线程 %d，账号 %s，模型 %s。以下为协作结果，仅作参考：\n%s", r.id, r.account, model, truncateHeadTailBytes(event.Body, 32000)), nil
	}
	return p
}

type peerTools struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	access func(context.Context, peerInput) peerReply
	run    func(context.Context, peerReply) (string, error)
	clean  func(string) string
}

func (p *peerTools) close() {
	p.cancel()
	p.mu.Lock()
	p.mu.Unlock()
}

func (p *peerTools) invoke(httpCtx context.Context, name string, raw json.RawMessage) (string, error) {
	if httpCtx.Err() != nil {
		return "", httpCtx.Err()
	}
	if !p.mu.TryLock() {
		return "", fmt.Errorf("请等待上一次 Orvix 调用结束")
	}
	defer p.mu.Unlock()
	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	defer context.AfterFunc(httpCtx, cancel)()
	var in peerInput
	if json.Unmarshal(raw, &in) != nil {
		return "", fmt.Errorf("无效派单参数")
	}
	in.delegate = name == "orvix_delegate"
	in.Profile = strings.TrimSpace(in.Profile)
	in.Task = strings.TrimSpace(in.Task)
	if in.delegate && (in.Task == "" || len(in.Task) > 32000 || in.Profile == "" || in.Model == "" || p.clean(in.Task) != in.Task) {
		return "", fmt.Errorf("请指定账号、模型和不含凭据的简短任务")
	}
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for ctx.Err() == nil {
		r := p.access(ctx, in)
		if !r.pending {
			if r.err != nil || !in.delegate {
				return r.text, r.err
			}
			return p.run(ctx, r)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", fmt.Errorf("读取模型超时")
		case <-time.After(500 * time.Millisecond):
		}
	}
	return "", ctx.Err()
}
