package main

import (
	"encoding/json"
	"reflect"
)

// 仅在最后一次调用不能代表当前原生线程时，单独下发窗口数据。
type contextReport struct {
	Size, Used int64
	Parts      *contextParts `json:",omitempty"`
}

func (s *chatSession) contextOverride() *contextReport {
	if s.Lead != "Codex" && s.Lead != "Antigravity" {
		return nil
	}
	var last callStat
	if n := len(s.Stats); n > 0 && s.Stats[n-1].Agent == s.Lead {
		last = s.Stats[n-1]
	}
	p := s.NativeProgress
	if s.Thread == "" || p == nil || p.Size <= 0 {
		if last.ContextSize > 0 && (s.Thread == "" || p != nil) {
			return &contextReport{}
		}
		return nil
	}
	if last.ContextSize == p.Size && last.ContextUsed == p.Used && last.Model == p.Model && reflect.DeepEqual(last.ContextParts, p.Parts) {
		return nil
	}
	return &contextReport{Size: p.Size, Used: p.Used, Parts: p.Parts}
}

// 窗口和占用必须来自同一条通知，累计计费仍使用最新通知。
func (stat *callStat) recordCodexContext(m *codexTokens) {
	if m.Last == nil || m.Last.Total <= 0 || m.ModelContextWindow <= 0 || max(m.Last.Total, m.ModelContextWindow) > 1<<53 {
		return
	}
	stat.ContextSize, stat.ContextUsed = m.ModelContextWindow, m.Last.Total
	if stat.ContextParts != nil {
		stat.ContextParts.Last = m.Last
	}
}

// 只保存计数，不保留指令、工具参数或日志原文。
type contextParts struct {
	System, Chat, Tools, Attachments int64
	Instructions                     int64       `json:",omitempty"`
	Rules                            int64       `json:",omitempty"`
	Definitions                      int64       `json:",omitempty"`
	BuiltinTools                     int64       `json:",omitempty"`
	OrvixTools                       int64       `json:",omitempty"`
	OtherMCP                         int64       `json:",omitempty"`
	Calls                            int64       `json:",omitempty"`
	Last                             *tokenCount `json:",omitempty"`
	reset                            bool
}

// 英文按四个 ASCII 字符约一个 Token，中文等按每个字符约一个。
func estimateContextTokens(text string) int64 {
	var units int64
	for _, r := range text {
		if r < 128 {
			units++
		} else {
			units += 4
		}
	}
	return (units + 3) / 4
}

func newContextParts(role, input string, files int64) *contextParts {
	total := estimateContextTokens(input)
	files = min(files, total)
	return &contextParts{System: estimateContextTokens(role), Chat: total - files, Attachments: files}
}

type toolSource int

const (
	unknownTool toolSource = iota
	builtinTool
	orvixTool
	otherMCPTool
	attachmentToolSource
)

func mcpSource(server, tool string) toolSource {
	switch server {
	case "":
		return unknownTool
	case "orvix_browser":
		if tool == "attachment_read" {
			return attachmentToolSource
		}
		return orvixTool
	default:
		return otherMCPTool
	}
}

func (v *contextParts) addMCP(server, tool string, raw json.RawMessage) {
	var result struct{ Content []struct{ Type, Text string } }
	if json.Unmarshal(raw, &result) != nil {
		return
	}
	for _, item := range result.Content {
		if item.Type == "text" {
			v.addToolText(mcpSource(server, tool), item.Text)
		}
	}
}

func (v *contextParts) addToolText(source toolSource, text string) {
	v.addToolTokens(source, estimateContextTokens(text))
}

func (v *contextParts) addToolTokens(source toolSource, n int64) {
	switch source {
	case attachmentToolSource:
		v.Attachments += n
		return
	case builtinTool:
		v.BuiltinTools += n
	case orvixTool:
		v.OrvixTools += n
	case otherMCPTool:
		v.OtherMCP += n
	}
	v.Tools += n
}

// 每个原生线程独立累计。压缩后不猜测摘要保留了多少原始内容。
func (p *nativeProgress) recordContext(stat *callStat) {
	if parts := stat.ContextParts; parts != nil && stat.ContextUsed > 0 {
		v := *parts
		if stat.resumed && !v.reset && p.Parts != nil && stat.ContextUsed >= p.Used {
			v.Chat += p.Parts.Chat
			v.Tools += p.Parts.Tools
			v.Calls += p.Parts.Calls
			v.BuiltinTools += p.Parts.BuiltinTools
			v.OrvixTools += p.Parts.OrvixTools
			v.OtherMCP += p.Parts.OtherMCP
			v.Attachments += p.Parts.Attachments
			if stat.Agent == "Antigravity" {
				v.System += p.Parts.System
			}
		}
		// 缓存包含在输入中。仅保留最近一次请求的推理量，历史推理可能已被移除。
		budget := stat.ContextUsed
		if last := v.Last; last != nil {
			if last.Total != budget || last.Input+last.Output != budget ||
				min(last.Cache, last.Thinking, last.Input-last.Cache, last.Output-last.Thinking) < 0 {
				v.Last = nil
			} else {
				budget -= last.Thinking
			}
		}
		if total := v.System + v.Chat + v.Tools + v.Attachments + v.Calls + v.Instructions + v.Rules + v.Definitions; total > budget {
			scale := func(n int64) int64 {
				return int64(float64(n) * float64(budget) / float64(total))
			}
			v.System, v.Chat, v.Tools, v.Attachments = scale(v.System), scale(v.Chat), scale(v.Tools), scale(v.Attachments)
			v.Calls = scale(v.Calls)
			v.Instructions, v.Rules, v.Definitions = scale(v.Instructions), scale(v.Rules), scale(v.Definitions)
			// 按累计值取整，避免将各来源的舍入差误计为未知来源。
			a, b, c := v.BuiltinTools, v.BuiltinTools+v.OrvixTools, v.BuiltinTools+v.OrvixTools+v.OtherMCP
			v.BuiltinTools, v.OrvixTools, v.OtherMCP = scale(a), scale(b)-scale(a), scale(c)-scale(b)
		}
		stat.ContextParts = &v
	} else {
		stat.ContextParts = nil
	}
	p.Parts = stat.ContextParts
	p.Size, p.Used, p.Model = stat.ContextSize, stat.ContextUsed, stat.Model
}
