package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

type mobileReply struct {
	allowed bool
	answers []string
}
type mobilePrompt struct {
	id, title string
	questions []string
	result    chan mobileReply
}

func (e *workspaceEngine) ask(ctx context.Context, run *activeRun, title string, q []string) mobileReply {
	id, err := randomOpaqueToken()
	if err != nil || len(q) > 12 || run.device == "" || run.device != e.fullDevice {
		return mobileReply{}
	}
	p := &mobilePrompt{id, truncateRunes(redactExcerpt(title), 4096), q, make(chan mobileReply, 1)}
	e.mu.Lock()
	if e.runs[run.sessionID] != run || run.stopping || run.pending != nil {
		e.mu.Unlock()
		return mobileReply{}
	}
	run.pending = p
	e.notifyLocked()
	e.mu.Unlock()
	e.auth.notifyMobile("待回复")
	select {
	case reply := <-p.result:
		return reply
	case <-ctx.Done():
		return mobileReply{}
	}
}
func (e *workspaceEngine) reply(d authenticatedDevice, r commandRequest) (string, int, string) {
	if !e.full(d) || !e.auth.AllowCommand(d.ID) {
		return "", 403, "设备未授权"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	run := e.runs[r.ID]
	if run == nil || run.device != d.ID || run.stopping || run.pending == nil || run.pending.id != r.ApprovalID || e.store.sessions[r.ID].Subproject != r.Subproject || r.Version != strconv.FormatInt(run.version, 10) || d.Ctx.Err() != nil {
		return "", 409, "请求已处理或会话已变化"
	}
	p := run.pending
	if (len(p.questions) > 0) != (r.Action == "answer" || r.Action == "deny") || r.Action == "answer" && len(r.Answers) != len(p.questions) {
		return "", 400, "回复类型不匹配"
	}
	for _, a := range r.Answers {
		if len(a) > 8192 || strings.TrimSpace(a) == "" {
			return "", 400, "请检查回复内容"
		}
	}
	run.pending = nil
	p.result <- mobileReply{r.Action == "approve" || r.Action == "answer", r.Answers}
	e.audit.Log(d.ID, e.project.Name, r.Action, r.ID, "accepted", r.RequestID)
	e.notifyLocked()
	return r.ID, 200, ""
}

func (req codexTurnRequest) respond(c *codexConn, f codexFrame, thread, turn string) error {
	var p struct {
		ThreadID, TurnID, Command, Reason, GrantRoot string
		Questions                                    []struct {
			ID, Question string
			Options      []struct{ Label string }
		}
	}
	if req.Ask == nil || json.Unmarshal(f.Params, &p) != nil || p.ThreadID != thread || p.TurnID != turn {
		return c.reject(f.ID)
	}
	result := rpcObject{}
	switch f.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		title := "允许本次文件修改？"
		if f.Method == "item/commandExecution/requestApproval" {
			title = "允许执行以下命令？\n" + p.Command
		}
		if p.GrantRoot != "" {
			title += "\n" + p.GrantRoot
		}
		title += "\n" + p.Reason
		result["decision"] = "decline"
		if req.Mode == "review" && len(title) < 4096 && req.Ask(title, nil).allowed {
			result["decision"] = "accept"
		}
	case "item/tool/requestUserInput":
		if len(p.Questions) == 0 || len(p.Questions) > 12 {
			return c.reject(f.ID)
		}
		var q []string
		for _, v := range p.Questions {
			label := v.Question
			for _, opt := range v.Options {
				label += "\n• " + opt.Label
			}
			q = append(q, truncateRunes(remoteText(label), 2048))
		}
		reply := req.Ask("请回答问题", q)
		answers := rpcObject{}
		if reply.allowed && len(reply.answers) == len(q) {
			for i, v := range p.Questions {
				answers[v.ID] = rpcObject{"answers": []string{reply.answers[i]}}
			}
		}
		result["answers"] = answers
	default:
		return c.reject(f.ID)
	}
	return c.write(rpcObject{"id": f.ID, "result": result})
}
func (req codexTurnRequest) agyApproval(f codexFrame, session string) rpcObject {
	var p struct {
		SessionID string
		ToolCall  struct{ Title string }
		Options   []struct{ OptionID, Kind string }
	}
	if (req.Mode == "review" || req.Mode == "accept-edits" || req.Mode == "full") && req.Sandbox == "workspace-write" && req.Ask != nil && json.Unmarshal(f.Params, &p) == nil && p.SessionID == session && session != "" && p.ToolCall.Title != "" && len(p.ToolCall.Title) < 4096 {
		for _, o := range p.Options {
			if o.Kind == "allow_once" && o.OptionID != "" && (req.Mode == "full" || req.Ask(p.ToolCall.Title, nil).allowed) {
				return rpcObject{"outcome": "selected", "optionId": o.OptionID}
			}
		}
	}
	return rpcObject{"outcome": "cancelled"}
}
