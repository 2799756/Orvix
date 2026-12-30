package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 只读取当前实例中由主线程直接派发的任务。前端的选择只决定是否返回详情。
func codexChildren(home, parent, selected string) ([]agyChild, error) {
	result := []agyChild{}
	if home == "" || parent == "" {
		return result, nil
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimLeft(filepath.ToSlash(filepath.Join(home, "state_5.sqlite")), "/"), RawQuery: "mode=ro&_pragma=busy_timeout(200)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT t.id,coalesce(t.agent_path,t.agent_nickname,''),coalesce(t.model,''),t.rollout_path,e.status
 FROM thread_spawn_edges e JOIN threads t ON t.id=e.child_thread_id
 WHERE e.parent_thread_id=? ORDER BY t.created_at DESC LIMIT 64`, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c agyChild
		var path, status string
		if err := rows.Scan(&c.ID, &c.Role, &c.Model, &path, &status); err != nil {
			return nil, err
		}
		c.Role = strings.TrimPrefix(c.Role, "/root/")
		if c.Role == "" {
			c.Role = "子线程"
		}
		c.Status = "暂无状态"
		if err := readCodexChild(home, path, &c, c.ID == selected); err != nil {
			c.Unavailable = true
		}
		if status == "closed" && c.Status != "已完成" {
			c.Status = "已关闭"
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

// 原生日志可能包含继承的主线程上下文和大块工具输出。仅提取近期工具名称、公开回复及协作消息。
func readCodexChild(home, path string, c *agyChild, detail bool) error {
	rel, err := filepath.Rel(filepath.Join(home, "sessions"), path)
	if err != nil || !filepath.IsLocal(rel) || !strings.HasSuffix(path, "-"+c.ID+".jsonl") {
		return os.ErrInvalid
	}
	f, err := os.OpenInRoot(filepath.Join(home, "sessions"), rel)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := int64(64 << 10)
	if detail {
		size = 512 << 10
	}
	start := max(0, info.Size()-size)
	data, err := io.ReadAll(io.NewSectionReader(f, start, size))
	if err != nil {
		return err
	}
	if start > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}
	var last time.Time
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		var row struct {
			Timestamp time.Time
			Type      string
			Payload   struct {
				Type, Role, Name, Namespace, Arguments string
				Content                                json.RawMessage
			}
		}
		if json.Unmarshal(line, &row) != nil || row.Timestamp.IsZero() {
			continue
		}
		p := row.Payload
		title, body := "", ""
		switch row.Type {
		case "event_msg":
			switch p.Type {
			case "task_started":
				c.Status = "进行中"
				title = "开始执行"
				c.Steps = nil
			case "task_complete":
				c.Status = "已完成"
				title = c.Status
			case "turn_aborted":
				c.Status = "已停止"
				title = c.Status
			default:
				continue
			}
		case "response_item":
			switch p.Type {
			case "function_call", "custom_tool_call":
				title = "调用工具"
				body = p.Name
				if p.Name == "send_message" && p.Namespace == "collaboration" {
					var args struct{ Message string }
					if json.Unmarshal([]byte(p.Arguments), &args) == nil {
						title = "发送消息"
						body = args.Message
					}
				}
			case "message":
				if p.Role != "assistant" {
					continue
				}
				title = "回复"
				var parts []struct{ Type, Text string }
				if json.Unmarshal(p.Content, &parts) == nil {
					for _, part := range parts {
						if part.Type == "output_text" {
							body += part.Text
						}
					}
				}
			case "function_call_output", "custom_tool_call_output":
				title = "工具返回"
			default:
				continue
			}
		default:
			continue
		}
		last = row.Timestamp
		if detail {
			c.Steps = append(c.Steps, agyChildStep{last, title, activityText(body, 2048)})
		}
	}
	if !last.IsZero() && (c.Status == "进行中" || c.Status == "暂无状态") {
		if time.Since(last) >= 2*time.Minute {
			c.Status = "暂无新进展"
		} else {
			c.Status = "进行中"
		}
	}
	if len(c.Steps) > 40 {
		c.Steps = c.Steps[len(c.Steps)-40:]
	}
	return nil
}
