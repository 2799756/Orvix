package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// emitTasks 校验完整快照并脱敏，空清单表示主动清除。
func emitTasks(id int, agent string, tasks []agentTask, emit func(agentEvent)) {
	if len(tasks) > 60 {
		return
	}
	snapshot := make([]agentTask, len(tasks))
	for i, t := range tasks {
		t.Step = activityText(t.Step, 512)
		if strings.TrimSpace(t.Step) == "" {
			return
		}
		switch t.Status {
		case "in_progress":
			t.Status = "inProgress"
		case "pending", "inProgress", "completed":
		case "skipped", "failed":
			if agent != "Antigravity" {
				return
			}
		default:
			return
		}
		snapshot[i] = t
	}
	emit(agentEvent{ID: id, Agent: agent, tasks: snapshot})
}

// claudeTaskStream 只采纳主会话成功的任务工具回执，最终回复与用量沿用原解析器。
func claudeTaskStream(r io.Reader, q agentRequest, stat *callStat, emit func(agentEvent)) (string, error) {
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 65536), 4<<20)
	return readClaudeTurn(&claudeStream{Scanner: scan}, q, stat, emit, false)
}

// readClaudeTurn 保留流式连接的预读数据，在本轮顶层结果处结束。
func readClaudeTurn(scan *claudeStream, q agentRequest, stat *callStat, emit func(agentEvent), persistent bool) (string, error) {
	var ids []string
	var tasks []agentTask
	var result string
	var pending strings.Builder
	var started int64
	var last time.Time
	children := make(map[string]bool)
	background := make(map[string]string)
	sendChild := func(e claudeChildEvent) {
		if e.id == "" || len(e.id) > 128 {
			return
		}
		if e.role != "" && len(children) < 256 {
			children[e.id] = true
		}
		if children[e.id] {
			emit(agentEvent{ID: q.ID, Agent: "Claude Code", claudeChild: &e})
		}
	}
	flush := func() {
		if pending.Len() > 0 {
			emit(agentEvent{ID: q.ID, Agent: "Claude Code", Delta: pending.String()})
			pending.Reset()
			last = time.Now()
		}
	}
	for scan.Scan() {
		var f struct {
			Type  string
			Event struct {
				Type  string
				Delta struct{ Type, Text string }
				Block struct{ Type string } `json:"content_block"`
			}
			Session string `json:"session_id"`
			Message struct {
				Content json.RawMessage
				Model   string
			}
			Subtype, Status, Description string
			TaskID                       string          `json:"task_id"`
			ToolID                       string          `json:"tool_use_id"`
			Parent                       string          `json:"parent_tool_use_id"`
			Result                       json.RawMessage `json:"tool_use_result"`
		}
		if json.Unmarshal(scan.Bytes(), &f) != nil {
			return "", fmt.Errorf("Claude Code 消息格式异常")
		}
		if f.Type == "assistant" || f.Type == "user" || f.Type == "stream_event" {
			q.idle.activity("", false)
			var parts []claudeBlock
			if json.Unmarshal(f.Message.Content, &parts) == nil {
				if f.Parent != "" || q.Thread == "" || f.Session == "" || f.Session == q.Thread {
					claudeChildBlocks(f.Parent, f.Message.Model, parts, f.Result, sendChild)
				}
				for _, part := range parts {
					if part.Type == "tool_use" && part.Name == "Bash" && part.ID != "" {
						q.idle.activity("Claude Code:bash:"+part.ID, true)
					} else if part.Type == "tool_result" && part.ToolID != "" {
						q.idle.activity("Claude Code:bash:"+part.ToolID, false)
					}
				}
			}
		}
		if f.Parent != "" {
			continue
		}
		if q.Thread != "" && f.Session != "" && f.Session != q.Thread {
			return "", fmt.Errorf("Claude Code 会话不匹配")
		}
		if f.Type == "system" {
			// 后台通知可能只携带 task_id，仅关联已确认的 Agent 调用，忽略后台命令。
			id := f.ToolID
			if id == "" {
				id = background[f.TaskID]
			}
			if children[id] {
				switch f.Subtype {
				case "task_started":
					if f.TaskID != "" && len(f.TaskID) <= 128 && len(background) < 256 {
						background[f.TaskID] = id
					}
				case "task_progress":
					if f.Description != "" {
						sendChild(claudeChildEvent{id: id, title: "进展", detail: f.Description})
					}
				case "task_notification":
					status := map[string]string{"completed": "已完成", "failed": "失败", "stopped": "已停止"}[f.Status]
					if status != "" {
						sendChild(claudeChildEvent{id: id, status: status, title: status})
					}
				}
			}
		}
		if persistent && f.Type == "stream_event" && f.Event.Type == "content_block_delta" && f.Event.Delta.Type == "text_delta" {
			if started == 0 && f.Event.Delta.Text != "" {
				started = time.Now().UnixMilli()
			}
			pending.WriteString(f.Event.Delta.Text)
			if time.Since(last) >= 80*time.Millisecond || pending.Len() >= 65536 {
				flush()
			}
		}
		// 只在主会话实际开始调用工具时，将前一段说明移入进展。
		if persistent && f.Type == "stream_event" && f.Event.Type == "content_block_start" && f.Event.Block.Type == "tool_use" && started != 0 {
			flush()
			a := beginActivity(id(), "commentary", "进展")
			a.StartedAt = started
			emit(agentEvent{ID: q.ID, Agent: "Claude Code", ActivityItem: a.finish(nil)})
			started = 0
		}
		if f.Type == "result" {
			flush()
			if len(scan.Bytes()) > maxLogBytes {
				return "", fmt.Errorf("Claude Code 回复超出容量限制")
			}
			result = scan.Text()
			if persistent {
				return parseClaude(result, stat)
			}
			continue
		}
		if f.Type != "user" || len(f.Result) == 0 {
			continue
		}
		var data struct {
			Task         struct{ ID, Subject string }
			TaskID       string
			Success      bool
			StatusChange struct{ To string }
			NewTodos     []struct{ Content, Status string }
		}
		if json.Unmarshal(f.Result, &data) != nil {
			continue
		}
		switch {
		case data.NewTodos != nil:
			if len(data.NewTodos) > 60 {
				continue
			}
			list := make([]agentTask, len(data.NewTodos))
			for i, t := range data.NewTodos {
				list[i] = agentTask{t.Content, t.Status}
			}
			emitTasks(q.ID, "Claude Code", list, emit)
			continue
		case data.Task.ID != "" && len(data.Task.ID) <= 128 && strings.TrimSpace(data.Task.Subject) != "" && len(ids) < 60 && !slices.Contains(ids, data.Task.ID):
			ids = append(ids, data.Task.ID)
			tasks = append(tasks, agentTask{activityText(data.Task.Subject, 512), "pending"})
		case data.Success && data.TaskID != "":
			i := slices.Index(ids, data.TaskID)
			if i < 0 {
				continue
			}
			switch data.StatusChange.To {
			case "pending", "in_progress", "completed":
				tasks[i].Status = data.StatusChange.To
			case "deleted":
				ids = slices.Delete(ids, i, i+1)
				tasks = slices.Delete(tasks, i, i+1)
			default:
				continue
			}
		default:
			continue
		}
		emitTasks(q.ID, "Claude Code", tasks, emit)
	}
	if err := scan.Err(); err != nil {
		return "", fmt.Errorf("读取 Claude Code 事件失败：%w", err)
	}
	return parseClaude(result, stat)
}
