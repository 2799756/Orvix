package main

import (
	"encoding/json"
	"slices"
	"time"
)

type claudeBlock struct {
	Type, ID, Name, Text string
	ToolID               string `json:"tool_use_id"`
	Failed               bool   `json:"is_error"`
	Input                json.RawMessage
}

type claudeChildEvent struct {
	id, role, model, status, title, detail string
}

// Claude 的 Agent（旧版 Task）以工具调用 ID 关联子消息。只显示公开文本和工具名。
func claudeChildBlocks(parent, model string, blocks []claudeBlock, result json.RawMessage, send func(claudeChildEvent)) {
	for _, b := range blocks {
		if parent != "" {
			switch b.Type {
			case "text":
				if b.Text != "" {
					send(claudeChildEvent{id: parent, model: model, title: "回复", detail: b.Text})
				}
			case "tool_use":
				send(claudeChildEvent{id: parent, model: model, title: "调用工具", detail: b.Name})
			}
			continue
		}
		if b.Type == "tool_use" && (b.Name == "Agent" || b.Name == "Task") {
			var input struct{ Description, SubagentType, Model string }
			_ = json.Unmarshal(b.Input, &input)
			role := input.Description
			if role == "" {
				role = input.SubagentType
			}
			if role == "" {
				role = b.Name
			}
			send(claudeChildEvent{id: b.ID, role: role, model: input.Model, status: "进行中", title: "主代理派发", detail: role})
		}
		if b.Type == "tool_result" {
			var r struct{ Status string }
			_ = json.Unmarshal(result, &r)
			status := "已完成"
			if b.Failed || r.Status == "failed" {
				status = "失败"
			} else if r.Status == "async_launched" || r.Status == "running" {
				status = "进行中"
			}
			send(claudeChildEvent{id: b.ToolID, status: status, title: status})
		}
	}
}

// 快照可由 HTTP 和 SSE 并发读取，更新时只复制变更的子线程及其近期记录。
func (s *chatSession) updateClaudeChild(e claudeChildEvent) {
	if e.id == "" || len(e.id) > 128 {
		return
	}
	rows := s.ClaudeChildren
	i := slices.IndexFunc(rows, func(c agyChild) bool { return c.ID == e.id })
	if i < 0 && e.role == "" {
		return
	}
	rows = slices.Clone(rows)
	if i < 0 {
		if len(rows) >= 32 {
			rows = rows[1:]
		}
		i = len(rows)
		rows = append(rows, agyChild{ID: e.id, Role: activityText(e.role, 128)})
	}
	c := &rows[i]
	if e.model != "" {
		c.Model = activityText(e.model, 96)
	}
	if e.status != "" {
		c.Status = e.status
	}
	start := max(0, len(c.Steps)-19)
	c.Steps = append(slices.Clone(c.Steps[start:]), agyChildStep{At: time.Now(), Title: e.title, Detail: activityText(e.detail, 1024)})
	s.ClaudeChildren = rows
	s.saved = false
}

func (s *chatSession) finishClaudeChildren(status string) {
	for _, c := range s.ClaudeChildren {
		if c.Status == "进行中" {
			s.updateClaudeChild(claudeChildEvent{id: c.ID, status: status, title: status})
		}
	}
}
