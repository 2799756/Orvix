package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var errAttachmentToolsUnavailable = errors.New("当前 API 不支持附件工具")

// 附件读取和项目操作独立计数，密钥代调后停止提供所有工具。
func (a relayAccount) callWithSecret(ctx context.Context, path string, payload rpcFields, out any) (tokenCount, error) {
	var usage tokenCount
	if a.grant == nil && a.resources == nil && a.project == nil {
		return usage, a.call(ctx, path, payload, out)
	}
	var tools []rpcFields
	add := func(tool mcpToolDef) {
		fn := rpcFields{"name": tool.Name, "description": tool.Description, "parameters": tool.InputSchema}
		switch a.Protocol {
		case "messages":
			tools = append(tools, rpcFields{"name": tool.Name, "description": tool.Description, "input_schema": tool.InputSchema})
		case "responses":
			fn["type"] = "function"
			fn["strict"] = false
			tools = append(tools, fn)
		default:
			tools = append(tools, rpcFields{"type": "function", "function": fn})
		}
	}
	if a.project != nil {
		add(relayProjectTool())
	}
	if a.resources != nil {
		add(attachmentTool())
	}
	if a.grant != nil {
		tool := secretTool()
		tool.InputSchema["properties"].(map[string]any)["mode"] = rpcFields{"type": "string", "enum": []string{"https"}}
		tool.Description = "通过 Orvix 保险箱请求用户授权一次 HTTPS 代调，严禁要求用户在聊天中填写密钥。每次仅能调用一次。"
		add(tool)
	}
	payload["tools"] = tools
	remaining := 6
	operations := 24
	for round := 0; ; round++ {
		var raw json.RawMessage
		if err := a.call(ctx, path, payload, &raw); err != nil {
			if err == errAttachmentToolsUnavailable && a.project != nil {
				return usage, errors.New("当前 API 不支持项目工具，请切换支持工具调用的模型或使用仅聊天模式")
			}
			if round == 0 && err == errAttachmentToolsUnavailable && a.grant == nil && len(a.images) == 0 {
				delete(payload, "tools")
				if a.resources.current > 0 {
					var excerpt strings.Builder
					excerpt.WriteString("\n[当前接口不支持读取工具，仅提供附件的有限摘录。超出范围的内容未读取。]\n")
					for i := 1; i <= a.resources.current; i++ {
						v, e := a.resources.read(ctx, []byte(fmt.Sprintf(`{"item":%d}`, i)))
						if e != nil {
							return usage, fmt.Errorf("接口不支持附件工具，无法提供第 %d 个附件的摘录：%w", i, e)
						}
						text := []rune(v)
						fmt.Fprintf(&excerpt, "附件 %d：%s\n", i, string(text[:min(len(text), 4000/a.resources.current)]))
					}
					if a.Protocol == "responses" {
						payload["input"] = payload["input"].(string) + excerpt.String()
					} else {
						msgs := payload["messages"].([]rpcFields)
						last := msgs[len(msgs)-1]
						last["content"] = last["content"].(string) + excerpt.String()
					}
				}
				return usage, a.call(ctx, path, payload, out)
			}

			return usage, err
		}
		var reply struct {
			Choices []struct {
				Message struct {
					Calls []struct {
						ID       string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
			}
			Content []struct {
				Type, ID, Name string
				Input          json.RawMessage
			}
			Output []struct {
				Type, Name, Arguments string
				CallID                string `json:"call_id"`
			}
			Usage struct {
				Input      int64 `json:"input_tokens"`
				Output     int64 `json:"output_tokens"`
				Prompt     int64 `json:"prompt_tokens"`
				Completion int64 `json:"completion_tokens"`
				Total      int64 `json:"total_tokens"`
			}
		}
		invalid := errors.New("API 工具请求格式无效或一次请求了多个操作")
		if json.Unmarshal(raw, &reply) != nil {
			return usage, invalid
		}
		type toolCall struct {
			id, name string
			args     json.RawMessage
		}
		var calls []toolCall
		switch a.Protocol {
		case "messages":
			for _, b := range reply.Content {
				if b.Type == "tool_use" {
					calls = append(calls, toolCall{b.ID, b.Name, b.Input})
				}
			}
		case "responses":
			for _, b := range reply.Output {
				if b.Type == "function_call" {
					calls = append(calls, toolCall{b.CallID, b.Name, json.RawMessage(b.Arguments)})
				}
			}
		default:
			if len(reply.Choices) > 0 {
				for _, b := range reply.Choices[0].Message.Calls {
					calls = append(calls, toolCall{b.ID, b.Function.Name, json.RawMessage(b.Function.Arguments)})
				}
			}
		}
		if len(calls) == 0 {
			return usage, json.Unmarshal(raw, out)
		}
		if len(calls) > maxAttachments {
			return usage, invalid
		}
		isRead := calls[0].name == "attachment_read" && a.resources != nil
		project := calls[0].name == "project" && a.project != nil && len(calls) == 1
		if !project && !isRead && (len(calls) != 1 || calls[0].name != "request_secret" || a.grant == nil) {
			return usage, invalid
		}
		seen := map[string]bool{}
		for _, c := range calls {
			if c.id == "" || len(c.id) > 256 || seen[c.id] || c.name != calls[0].name || !json.Valid(c.args) {
				return usage, invalid
			}
			seen[c.id] = true
		}
		u := reply.Usage
		usage.Input += max(u.Input, u.Prompt)
		usage.Output += max(u.Output, u.Completion)
		usage.Total += max(u.Total, max(u.Input, u.Prompt)+max(u.Output, u.Completion))
		var requests, results, images []rpcFields
		for _, c := range calls {
			var result string
			var err error
			if project {
				operations--
				result, err = a.project.run(ctx, c.args)
				result = strings.ReplaceAll(result, a.Key, "[已隐藏]")
			} else if !isRead {
				result, err = a.grant(ctx, c.args)
			} else if remaining > 0 {
				remaining--
				var url string
				url, err = a.resources.referenceImage(ctx, c.args)
				if err == nil && url != "" {
					images = append(images, relayImage(a.Protocol, url))
					result = fmt.Sprintf("引用图片 %d 见随附图片", len(images))
				} else if err == nil {
					result, err = a.resources.read(ctx, c.args)
				}
				if err != nil {
					result = err.Error()
					err = nil
				}
			} else {
				result = "本轮读取已达上限，该部分未读取。"
			}
			if err != nil {
				return usage, err
			}
			switch a.Protocol {
			case "responses":
				results = append(results, rpcFields{"type": "function_call_output", "call_id": c.id, "output": result})
			case "messages":
				requests = append(requests, rpcFields{"type": "tool_use", "name": c.name, "id": c.id, "input": c.args})
				results = append(results, rpcFields{"type": "tool_result", "tool_use_id": c.id, "content": result})
			default:
				requests = append(requests, rpcFields{"id": c.id, "type": "function", "function": rpcFields{"name": c.name, "arguments": string(c.args)}})
				results = append(results, rpcFields{"role": "tool", "tool_call_id": c.id, "content": result})
			}
		}
		switch a.Protocol {
		case "responses":
			var original struct{ Output []json.RawMessage }
			if json.Unmarshal(raw, &original) != nil {
				return usage, invalid
			}
			input, ok := payload["input"].([]any)
			if !ok {
				input = []any{rpcFields{"role": "user", "content": payload["input"]}}
			}
			for _, item := range original.Output {
				input = append(input, item)
			}
			for _, item := range results {
				input = append(input, item)
			}
			if len(images) > 0 {
				input = append(input, rpcFields{"role": "user", "content": images})
			}
			payload["input"] = input
		case "messages":
			payload["messages"] = append(payload["messages"].([]rpcFields), rpcFields{"role": "assistant", "content": requests}, rpcFields{"role": "user", "content": append(results, images...)})
		default:
			msgs := append(payload["messages"].([]rpcFields), rpcFields{"role": "assistant", "tool_calls": requests})
			msgs = append(msgs, results...)
			if len(images) > 0 {
				msgs = append(msgs, rpcFields{"role": "user", "content": images})
			}
			payload["messages"] = msgs
		}
		if isRead && remaining > 0 || project && operations > 0 {
			continue
		}
		delete(payload, "tools")
		if err := a.call(ctx, path, payload, out); err != nil {
			if isRead || project {
				return usage, err
			}
			return usage, errors.New("接口已调用，原模型未能处理结果。请勿重复执行写操作")
		}
		return usage, nil
	}
}
