package main

import "encoding/json"

// 只记录可见文本的估算量。模型内置指令、图片、压缩摘要等归入未归类部分。
type contextParts struct {
	System, Chat, Tools, Attachments int64
	BuiltinTools                     int64 `json:",omitempty"`
	OrvixTools                       int64 `json:",omitempty"`
	OtherMCP                         int64 `json:",omitempty"`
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
	n := estimateContextTokens(text)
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
			v.BuiltinTools += p.Parts.BuiltinTools
			v.OrvixTools += p.Parts.OrvixTools
			v.OtherMCP += p.Parts.OtherMCP
			v.Attachments += p.Parts.Attachments
			if stat.Agent == "Antigravity" {
				v.System += p.Parts.System
			}
		}
		// 总量上限始终以协议读数为准，按比例缩小过高的估计。
		if total := v.System + v.Chat + v.Tools + v.Attachments; total > stat.ContextUsed {
			scale := func(n int64) int64 {
				return int64(float64(n) * float64(stat.ContextUsed) / float64(total))
			}
			v.System, v.Chat, v.Tools, v.Attachments = scale(v.System), scale(v.Chat), scale(v.Tools), scale(v.Attachments)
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
