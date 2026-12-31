package main

import (
	"encoding/json"
	"fmt"
	"time"
)

// observeCommands 记录会话初始化或切换配置时公布的命令，忽略历史消息与普通文本。
func (c *acpClient) observeCommands(params json.RawMessage) {
	var p struct {
		SessionID string
		Update    struct {
			SessionUpdate     string
			AvailableCommands []struct{ Name string }
		}
	}
	if json.Unmarshal(params, &p) != nil || p.Update.SessionUpdate != "available_commands_update" || p.SessionID == "" {
		return
	}
	c.commandsSession, c.commands = p.SessionID, make(map[string]bool)
	for _, cmd := range p.Update.AvailableCommands {
		c.commands[cmd.Name] = true
	}
}

func (c *acpClient) requireCompact(session string) error {
	return c.requireCommand(session, "compact")
}

// 只允许当前会话明确公布的命令，避免降级成普通模型消息。
func (c *acpClient) requireCommand(session, name string) error {
	label := "/" + name
	if name == "compact" {
		label = "原生压缩"
	}
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for c.commandsSession != session {
		select {
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-timeout.C:
			return fmt.Errorf("Antigravity 未确认%s能力，请检查 CLI 版本", label)
		case f, open := <-c.frames:
			if err := f.check(open); err != nil {
				return err
			}
			if len(f.ID) > 0 {
				if f.Method == "" {
					return fmt.Errorf("等待 Antigravity %s能力时收到意外响应", label)
				}
				if err := c.reject(f); err != nil {
					return err
				}
			} else if f.Method == "session/update" {
				c.observeCommands(f.Params)
			}
		}
	}
	if !c.commands[name] {
		return fmt.Errorf("当前 Antigravity 会话未提供%s", label)
	}
	return nil
}
