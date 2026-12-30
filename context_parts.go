package main

import "encoding/json"

// 只记录可见文本的估算量。模型内置指令、图片、压缩摘要等归入未归类部分。
type contextParts struct {
	System, Chat, Tools, Attachments int64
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

func (v *contextParts) addMCP(server, tool string, raw json.RawMessage) {
	var result struct{ Content []struct{ Type, Text string } }
	if json.Unmarshal(raw, &result) != nil {
		return
	}
	for _, item := range result.Content {
		if item.Type == "text" {
			v.addToolText(server == "orvix_browser" && tool == "attachment_read", item.Text)
		}
	}
}

func (v *contextParts) addToolText(attachment bool, text string) {
	if attachment {
		v.Attachments += estimateContextTokens(text)
	} else {
		v.Tools += estimateContextTokens(text)
	}
}

// 每个原生线程独立累计。压缩后不猜测摘要保留了多少原始内容。
func (p *nativeProgress) recordContext(stat *callStat) {
	if parts := stat.ContextParts; parts != nil && stat.ContextUsed > 0 {
		v := *parts
		if stat.resumed && !v.reset && p.Parts != nil && stat.ContextUsed >= p.Used {
			v.Chat += p.Parts.Chat
			v.Tools += p.Parts.Tools
			v.Attachments += p.Parts.Attachments
			if stat.Agent == "Antigravity" {
				v.System += p.Parts.System
			}
		}
		// 总量上限始终以协议读数为准，按比例缩小过高的估计。
		if total := v.System + v.Chat + v.Tools + v.Attachments; total > stat.ContextUsed {
			for _, n := range []*int64{&v.System, &v.Chat, &v.Tools, &v.Attachments} {
				*n = int64(float64(*n) * float64(stat.ContextUsed) / float64(total))
			}
		}
		stat.ContextParts = &v
	} else {
		stat.ContextParts = nil
	}
	p.Parts = stat.ContextParts
	p.Size, p.Used, p.Model = stat.ContextSize, stat.ContextUsed, stat.Model
}
